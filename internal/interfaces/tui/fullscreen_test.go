package tui

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ares/internal/agent"
	"ares/internal/app"
	"ares/internal/config"
	"ares/internal/i18n"
	"ares/internal/llm"
	"ares/internal/settings"
	"ares/internal/storage"
)

// waitOutput ждёт, пока в выводе тестового терминала появится подстрока.
func waitOutput(t *testing.T, tr *memTerminal, want string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if strings.Contains(tr.out.String(), want) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("вывод терминала не содержит %q за %v\n--- вывод ---\n%s", want, timeout, tr.out.String())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// feed отправляет кусок скрипта в pipe ввода.
func feed(t *testing.T, pw *io.PipeWriter, s string) {
	t.Helper()
	if _, err := pw.Write([]byte(s)); err != nil {
		t.Fatalf("запись ввода %q: %v", s, err)
	}
	time.Sleep(20 * time.Millisecond)
}

// TestFullscreenSmoke: полноэкранный режим — попап подсказок, /help, сообщение
// пользователю и ответ модели, выход по Ctrl+D.
func TestFullscreenSmoke(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	pr, pw := io.Pipe()
	tr := &memTerminal{in: pr, w: 100, h: 30}
	llmFake := &fakeLLM{reply: "pong from assistant"}
	codeCh := make(chan int, 1)
	errOut := &bytes.Buffer{}
	go func() {
		codeCh <- Run(Options{
			RootDir: root, Workspace: ws, Out: io.Discard, Err: errOut, Env: env,
			LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return llmFake },
			Terminal:   tr, Theme: "mono", TUI: "full",
		})
	}()

	// Шапка кадра.
	waitOutput(t, tr, "ARES dev", 3*time.Second)
	// 1) «/hel» → попап подсказок с описанием команды.
	feed(t, pw, "/hel")
	waitOutput(t, tr, "show this help", 3*time.Second)
	// Tab применяет подсказку в редактор.
	feed(t, pw, "\t")
	waitOutput(t, tr, "› /help ", 3*time.Second)
	// 2) Enter выполняет команду /help — открывается модальный info-диалог.
	feed(t, pw, "\r")
	waitOutput(t, tr, "Commands:", 3*time.Second)
	// Диалог закрывается Esc (этап 2b: /help — модальный диалог, а не печать
	// в транскрипт); пауза после Esc — иначе декодер склеит его со следующим
	// вводом в Alt+клавишу.
	feedEsc(t, pw)
	// 3) обычное сообщение + Enter → ответ модели.
	mark := outputMark(tr)
	feed(t, pw, "hello world")
	feed(t, pw, "\r")
	waitOutputAfter(t, tr, mark, "pong from assistant", 5*time.Second)
	// Барьер: usage-сводка печатается после finishTurn; без ожидания Ctrl+D
	// обгоняет её под нагрузкой и «Usage:» не успевает попасть в вывод.
	waitTurnDoneAfter(t, tr, mark, 1)
	// 4) Ctrl+D — выход.
	feed(t, pw, "\x04")
	select {
	case code := <-codeCh:
		if code != 0 {
			t.Fatalf("код выхода = %d, errOut=%s", code, errOut.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("приложение не завершилось по Ctrl+D")
	}

	out := tr.out.String()
	for _, want := range []string{
		seqAltScreenOn, seqCursorHide, seqBracketedOn, // вход в полноэкранный режим
		seqAltScreenOff, seqBracketedOff, // выход из него
		"\x1b[?2026h", "\x1b[?2026l", // синхронный вывод кадров
		"/help",                // попап подсказок
		"pong from assistant",  // ответ модели
		"[orchestrator_smart]", // метка роли
		"hello world",          // эхо пользователя
		"Usage:",               // сводка usage после хода
	} {
		if !strings.Contains(out, want) {
			t.Errorf("вывод не содержит %q", want)
		}
	}
	if !tr.entered || !tr.left {
		t.Errorf("Terminal.Enter/Leave не вызваны: entered=%v left=%v", tr.entered, tr.left)
	}
	if strings.Contains(errOut.String(), "Error") {
		t.Errorf("ошибки в stderr: %s", errOut.String())
	}
	// Сессия и сообщения сохранены как в line-режиме.
	store := storage.New(dataDir)
	sessions, _ := store.ListSessions()
	if len(sessions) != 1 || sessions[0].Role != "orchestrator_smart" {
		t.Fatalf("sessions = %+v", sessions)
	}
	msgs, _ := store.GetMessages(sessions[0].ID)
	if len(msgs) != 2 || msgs[0].Content != "hello world" || msgs[1].Content != "pong from assistant" {
		t.Errorf("messages = %+v", msgs)
	}
}

// TestFullscreenPromptTemplate: шаблон из settingsDir/prompts становится
// слеш-командой — попап, /help, подстановка аргументов и отправка агенту.
func TestFullscreenPromptTemplate(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	promptsDir := filepath.Join(env["ARES_HOME"], "prompts")
	if err := os.MkdirAll(promptsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(promptsDir, "review.md"),
		[]byte("---\ndescription: Review changes\nargument-hint: [scope]\n---\nReview: $1 (${2:-general})\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Встроенная команда имеет приоритет над шаблоном с тем же именем.
	if err := os.WriteFile(filepath.Join(promptsDir, "help.md"), []byte("TEMPLATE_HELP_BODY\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Алиас /exit тоже зарезервирован.
	if err := os.WriteFile(filepath.Join(promptsDir, "exit.md"), []byte("EXIT_TEMPLATE_BODY\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Пустой шаблон не должен отправлять ход.
	if err := os.WriteFile(filepath.Join(promptsDir, "empty.md"), []byte("   \n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pr, pw := io.Pipe()
	tr := &memTerminal{in: pr, w: 100, h: 30}
	llmFake := &fakeLLM{reply: "pong from assistant"}
	codeCh := make(chan int, 1)
	errOut := &bytes.Buffer{}
	go func() {
		codeCh <- Run(Options{
			RootDir: root, Workspace: ws, Out: io.Discard, Err: errOut, Env: env,
			LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return llmFake },
			Terminal:   tr, Theme: "mono", TUI: "full",
		})
	}()
	waitOutput(t, tr, "ARES dev", 3*time.Second)
	// Попап подсказок показывает шаблон с его описанием.
	feed(t, pw, "/rev")
	waitOutput(t, tr, "Review changes", 3*time.Second)
	feed(t, pw, "\x15") // Ctrl+U — очистить ввод
	// Пустой шаблон: ошибка в транскрипте, ход не запускается.
	feed(t, pw, "/empty\r")
	waitOutput(t, tr, "empty message", 3*time.Second)
	// Аргументы шаблона подставляются и уходят агенту как обычное сообщение.
	mark := outputMark(tr)
	feed(t, pw, "/review \"API compatibility\"")
	feed(t, pw, "\r")
	waitOutputAfter(t, tr, mark, "pong from assistant", 5*time.Second)
	waitTurnDoneAfter(t, tr, mark, 1)
	// /help открывает встроенную справку (шаблон help.md проигнорирован) и
	// упоминает шаблон /review.
	feed(t, pw, "/help\r")
	waitOutput(t, tr, "Commands:", 3*time.Second)
	waitOutput(t, tr, "/review", 3*time.Second)
	feedEsc(t, pw)
	feed(t, pw, "/exit\r")
	select {
	case code := <-codeCh:
		if code != 0 {
			t.Fatalf("код выхода = %d, errOut=%s", code, errOut.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("приложение не завершилось по /exit")
	}
	for _, unwanted := range []string{"TEMPLATE_HELP_BODY", "EXIT_TEMPLATE_BODY"} {
		if strings.Contains(tr.out.String(), unwanted) {
			t.Errorf("шаблон %q не должен перекрывать встроенную команду", unwanted)
		}
	}
	store := storage.New(dataDir)
	sessions, _ := store.ListSessions()
	if len(sessions) != 1 {
		t.Fatalf("sessions = %+v", sessions)
	}
	msgs, _ := store.GetMessages(sessions[0].ID)
	if len(msgs) != 2 || msgs[0].Content != "Review: API compatibility (general)" {
		t.Errorf("messages = %+v", msgs)
	}
}

// TestFullscreenEnterAppliesSuggestion: Enter при открытом попапе с командой,
// требующей аргумент (/task, Immediate=false), подставляет текст, а не
// отправляет сообщение и не выполняет команду; Esc закрывает попап, и Enter
// отправляет набранный текст как команду.
func TestFullscreenEnterAppliesSuggestion(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	pr, pw := io.Pipe()
	tr := &memTerminal{in: pr, w: 100, h: 30}
	codeCh := make(chan int, 1)
	errOut := &bytes.Buffer{}
	go func() {
		codeCh <- Run(Options{
			RootDir: root, Workspace: ws, Out: io.Discard, Err: errOut, Env: env,
			LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
			Terminal:   tr, Theme: "mono", TUI: "full",
		})
	}()
	waitOutput(t, tr, "ARES dev", 3*time.Second)
	// /qu — единственная видимая не-Immediate команда (выход): Enter по
	// подсказке только подставляет текст «/quit », не завершая приложение.
	feed(t, pw, "/qu")
	waitUntil(t, "подсказка /quit", 3*time.Second, func() bool {
		return strings.Contains(tr.out.String(), "/quit")
	})
	feed(t, pw, "\r")
	waitOutput(t, tr, "› /quit ", 3*time.Second)
	time.Sleep(80 * time.Millisecond)
	// Сообщение не отправлено: сессия только стартовая, сообщений нет.
	store := storage.New(dataDir)
	sessions, _ := store.ListSessions()
	if len(sessions) != 1 {
		t.Errorf("Enter при открытом попапе не должен создавать сессии/отправлять сообщение: %+v", sessions)
	}
	if len(sessions) == 1 {
		if msgs, _ := store.GetMessages(sessions[0].ID); len(msgs) != 0 {
			t.Errorf("Enter при открытом попапе отправил сообщение: %+v", msgs)
		}
	}
	// Esc действительно закрывает попап: с открытым попапом Enter подставил бы
	// подсказку («/help »), а после Esc Enter отправляет набранный текст как
	// команду — «/he» неизвестна и попадает в транскрипт.
	feed(t, pw, "\x15") // Ctrl+U — очистить ввод
	feed(t, pw, "/he")
	waitUntil(t, "подсказка /help", 3*time.Second, func() bool {
		return strings.Contains(tr.out.String(), "show this help")
	})
	feedEsc(t, pw) // Esc — закрыть попап (пауза против склейки с Alt)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Unknown command: /he", 3*time.Second)
	feed(t, pw, "/quit\r") // выход командой
	select {
	case code := <-codeCh:
		if code != 0 {
			t.Fatalf("код выхода = %d, errOut=%s", code, errOut.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("приложение не завершилось по /quit")
	}
	if !tr.left {
		t.Error("Leave не вызван")
	}
}

// blockingLLM висит в Chat до отмены контекста — для проверки отмены хода.
type blockingLLM struct {
	started chan struct{}
	calls   int
}

func (b *blockingLLM) Chat(ctx context.Context, _ []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	b.calls++
	select {
	case b.started <- struct{}{}:
	default:
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

// TestFullscreenCtrlCCancelsTurn: Ctrl+C во время хода отменяет ход, приложение живо.
func TestFullscreenCtrlCCancelsTurn(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	pr, pw := io.Pipe()
	tr := &memTerminal{in: pr, w: 100, h: 30}
	llmBlock := &blockingLLM{started: make(chan struct{}, 1)}
	codeCh := make(chan int, 1)
	errOut := &bytes.Buffer{}
	go func() {
		codeCh <- Run(Options{
			RootDir: root, Workspace: ws, Out: io.Discard, Err: errOut, Env: env,
			LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return llmBlock },
			Terminal:   tr, Theme: "mono", TUI: "full",
		})
	}()
	waitOutput(t, tr, "ARES dev", 3*time.Second)
	feed(t, pw, "hello\r")
	select {
	case <-llmBlock.started:
	case <-time.After(5 * time.Second):
		t.Fatal("ход не начался")
	}
	// Спиннер во время хода.
	waitOutput(t, tr, "working", 3*time.Second)
	// Набор текста во время хода не мешает агенту и не отправляется без Enter.
	feed(t, pw, "ещё")
	waitOutput(t, tr, "› ещё", 3*time.Second)
	feed(t, pw, "\x15") // Ctrl+U — очистить ввод
	// Ctrl+C во время хода — отмена, не выход.
	feed(t, pw, "\x03")
	waitOutput(t, tr, "turn cancelled", 5*time.Second)
	waitIdleAfterCancel(t, tr)
	select {
	case code := <-codeCh:
		t.Fatalf("приложение завершилось при отмене хода: код %d", code)
	default:
	}
	// Приложение продолжает работать: команда /projects выполняется.
	feed(t, pw, "/knowledge\r")
	waitOutput(t, tr, "Knowledge store is empty.", 5*time.Second)
	// Ctrl+D — выход.
	feed(t, pw, "\x04")
	select {
	case code := <-codeCh:
		if code != 0 {
			t.Fatalf("код выхода = %d, errOut=%s", code, errOut.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("приложение не завершилось после отмены хода")
	}
	if !tr.left {
		t.Error("Leave не вызван после отмены хода")
	}
}

// TestFullscreenCtrlCClearsAndExits: Ctrl+C с непустым вводом очищает его,
// с пустым — спрашивает подтверждение выхода (этап 2b).
func TestFullscreenCtrlCClearsAndExits(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	pr, pw := io.Pipe()
	tr := &memTerminal{in: pr, w: 100, h: 30}
	codeCh := make(chan int, 1)
	errOut := &bytes.Buffer{}
	go func() {
		codeCh <- Run(Options{
			RootDir: root, Workspace: ws, Out: io.Discard, Err: errOut, Env: env,
			LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
			Terminal:   tr, Theme: "mono", TUI: "full",
		})
	}()
	waitOutput(t, tr, "ARES dev", 3*time.Second)
	feed(t, pw, "черновик")
	waitOutput(t, tr, "› черновик", 3*time.Second)
	feed(t, pw, "\x03") // очистить ввод
	// После очистки приложение живо и не вышло.
	time.Sleep(50 * time.Millisecond)
	select {
	case code := <-codeCh:
		t.Fatalf("Ctrl+C с непустым вводом привёл к выходу (код %d)", code)
	default:
	}
	feed(t, pw, "/knowledge\r")
	waitOutput(t, tr, "Knowledge store is empty.", 3*time.Second)
	feed(t, pw, "\x03") // пустой ввод — подтверждение выхода
	waitOutput(t, tr, "Exit ARES?", 3*time.Second)
	feed(t, pw, "y") // «Да» — выход
	select {
	case code := <-codeCh:
		if code != 0 {
			t.Fatalf("код выхода = %d, errOut=%s", code, errOut.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Ctrl+C с пустым вводом не завершил приложение")
	}
}

// TestFullscreenCtrlDInDialog: Ctrl+D выходит из приложения и при открытом
// диалоге (диалог закрывается без применения результата).
func TestFullscreenCtrlDInDialog(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 100, 30, &fakeLLM{reply: "x"})
	feed(t, pw, "/help\r")
	waitOutput(t, tr, "╭─ Help", 3*time.Second)
	feed(t, pw, "\x04") // Ctrl+D
	waitExit(t, codeCh, errOut)
	if !tr.left {
		t.Error("Leave не вызван при выходе по Ctrl+D из диалога")
	}
}

// TestFullscreenResizeRedraw: смена размера окна — полная перерисовка.
func TestFullscreenResizeRedraw(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	pr, pw := io.Pipe()
	tr := &memTerminal{in: pr, w: 100, h: 30}
	codeCh := make(chan int, 1)
	errOut := &bytes.Buffer{}
	go func() {
		codeCh <- Run(Options{
			RootDir: root, Workspace: ws, Out: io.Discard, Err: errOut, Env: env,
			LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
			Terminal:   tr, Theme: "dark", TUI: "full",
		})
	}()
	waitOutput(t, tr, "ARES dev", 3*time.Second)
	// Wider=true: кадр содержит цвет (тема dark).
	if !strings.Contains(tr.out.String(), "\x1b[38;5;") {
		t.Error("в кадре нет цветов тёмной темы")
	}
	feed(t, pw, "a") // любое событие вызывает перерисовку
	time.Sleep(50 * time.Millisecond)
	feed(t, pw, "\x04")
	select {
	case <-codeCh:
	case <-time.After(5 * time.Second):
		t.Fatal("приложение не завершилось")
	}
}

// TestTUILineModeOnNonTTY: на не-TTY полноэкранный режим не включается,
// даже если он запрошен через ARES_TUI/full.
func TestTUILineModeOnNonTTY(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	for _, envTUI := range []string{"", "line", "full"} {
		root, _, ws, env := setupTUIEnv(t, "en")
		env["ARES_TUI"] = envTUI
		var out, errOut bytes.Buffer
		code := Run(Options{
			RootDir: root, Workspace: ws, In: strings.NewReader("hello\n/quit\n"), Out: &out, Err: &errOut, Env: env,
			LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "pong"} },
			TUI:        envTUI,
		})
		if code != 0 {
			t.Fatalf("ARES_TUI=%q: код выхода = %d, err=%s", envTUI, code, errOut.String())
		}
		text := out.String()
		if !strings.Contains(text, "ARES TUI") {
			t.Errorf("ARES_TUI=%q: line-режим не поздоровался: %q", envTUI, text)
		}
		for _, seq := range []string{seqAltScreenOn, "\x1b[?2026h", "\x1b[2J"} {
			if strings.Contains(text, seq) {
				t.Errorf("ARES_TUI=%q: на не-TTY попала полноэкранная последовательность %q", envTUI, seq)
			}
		}
	}
}

// streamingFakeLLM отдаёт текст дельтами через ChatStream и финальный ответ.
type streamingFakeLLM struct {
	deltas []string
	reply  string
	calls  int
}

func (f *streamingFakeLLM) Chat(_ context.Context, _ []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	f.calls++
	return &llm.ChatResponse{
		Message:      llm.Message{Role: "assistant", Content: f.reply},
		FinishReason: "stop",
		Usage:        &llm.Usage{PromptTokens: 3, CompletionTokens: 2, TotalTokens: 5},
	}, nil
}

func (f *streamingFakeLLM) ChatStream(_ context.Context, _ []llm.Message, _ llm.ChatOptions, onDelta func(llm.StreamDelta)) (*llm.ChatResponse, error) {
	for _, d := range f.deltas {
		onDelta(llm.StreamDelta{Type: "text_delta", Text: d})
	}
	return f.Chat(context.Background(), nil, llm.ChatOptions{})
}

// TestFullscreenStreaming: потоковый LLM показывает ответ в транскрипте, но
// сохраняет одно сообщение (финальный assistant_text, а не дубли).
func TestFullscreenStreaming(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	stream := &streamingFakeLLM{deltas: []string{"Hel", "lo ", "stream"}, reply: "Hello stream final"}
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 100, 30, stream)
	mark := outputMark(tr)
	feed(t, pw, "stream me\r")
	waitOutputAfter(t, tr, mark, "Hello stream final", 5*time.Second)
	waitTurnDoneAfter(t, tr, mark, 1)
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
	store := storage.New(dataDir)
	sessions, _ := store.ListSessions()
	if len(sessions) != 1 {
		t.Fatalf("sessions = %+v", sessions)
	}
	msgs, _ := store.GetMessages(sessions[0].ID)
	if len(msgs) != 2 || msgs[0].Content != "stream me" || msgs[1].Role != "assistant" || msgs[1].Content != "Hello stream final" {
		t.Errorf("messages = %+v", msgs)
	}
}

// TestFSAssistantStreamingBlocks: дельты дописываются в один блок, финальный
// assistant_text заменяет его текст, а не добавляет второй блок.
func TestFSAssistantStreamingBlocks(t *testing.T) {
	th := NewTheme("mono", nil)
	a := &fsApp{
		th: th, lang: "en",
		tr: func(key string, args ...any) string { return i18n.T("en", key, args...) },
	}
	r := newRenderer(th, "en", 60)
	a.handleEvent(agent.AgentEvent{Type: agent.EventAssistantDelta, Role: agent.RoleOrchestrator, Text: "Hel"})
	if len(a.blocks) != 1 || a.blocks[0].kind != blockAssistant || a.blocks[0].text != "Hel" {
		t.Fatalf("после первой дельты blocks = %+v", a.blocks)
	}
	if got := strings.Join(a.transcriptLines(r), "\n"); !strings.Contains(got, "Hel") {
		t.Fatalf("кэш транскрипта без дельты:\n%s", got)
	}
	a.handleEvent(agent.AgentEvent{Type: agent.EventAssistantDelta, Role: agent.RoleOrchestrator, Text: "lo"})
	if len(a.blocks) != 1 || a.blocks[0].text != "Hello" {
		t.Fatalf("после второй дельты blocks = %+v", a.blocks)
	}
	if got := strings.Join(a.transcriptLines(r), "\n"); !strings.Contains(got, "Hello") {
		t.Fatalf("кэш транскрипта не обновился:\n%s", got)
	}
	a.handleEvent(agent.AgentEvent{Type: agent.EventAssistantText, Role: agent.RoleOrchestrator, Text: "Hello final"})
	if len(a.blocks) != 1 || a.blocks[0].text != "Hello final" {
		t.Fatalf("финал должен заменить потоковый блок: %+v", a.blocks)
	}
	if got := strings.Join(a.transcriptLines(r), "\n"); !strings.Contains(got, "Hello final") {
		t.Fatalf("кэш транскрипта после финала:\n%s", got)
	}
	// Без активного потока assistant_text по-прежнему добавляет новый блок.
	a.handleEvent(agent.AgentEvent{Type: agent.EventAssistantText, Role: agent.RoleOrchestrator, Text: "second"})
	if len(a.blocks) != 2 || a.blocks[1].text != "second" {
		t.Fatalf("non-streaming assistant_text: %+v", a.blocks)
	}
}

// TestFullscreenClone: /clone копирует историю в новую сессию и переключается на неё.
func TestFullscreenClone(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	orig, err := store.CreateSession("origin", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []llm.Message{{Role: "user", Content: "q1"}, {Role: "assistant", Content: "a1"}} {
		if err := store.AddMessage(orig.ID, m); err != nil {
			t.Fatal(err)
		}
	}
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 100, 30, &fakeLLM{reply: "x"})
	feed(t, pw, "/sessions "+orig.ID)
	feedEsc(t, pw) // закрыть попап подсказки аргумента, иначе Enter применит его
	feed(t, pw, "\r")
	waitOutput(t, tr, "Using session "+orig.ID, 3*time.Second)
	feed(t, pw, "/session clone\r")
	waitOutput(t, tr, "Cloned session", 3*time.Second)
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)

	sessions, _ := store.ListSessions()
	if len(sessions) != 3 { // стартовая + origin + клон
		t.Fatalf("sessions = %+v", sessions)
	}
	var cloned *storage.Session
	for i := range sessions {
		if sessions[i].Title == "origin (clone)" {
			cloned = &sessions[i]
		}
	}
	if cloned == nil {
		t.Fatalf("клон не найден: %+v", sessions)
	}
	if !strings.Contains(tr.out.String(), cloned.ID) {
		t.Errorf("в транскрипте нет id клона %s", cloned.ID)
	}
	gotMsgs, _ := store.GetMessages(cloned.ID)
	if len(gotMsgs) != 2 || gotMsgs[0].Content != "q1" || gotMsgs[1].Content != "a1" {
		t.Errorf("сообщения клона = %+v", gotMsgs)
	}
	origMsgs, _ := store.GetMessages(orig.ID)
	if len(origMsgs) != 2 {
		t.Errorf("оригинал изменён: %+v", origMsgs)
	}
}

// TestFullscreenFork: /fork открывает выбор сообщения пользователя и ветвит сессию.
func TestFullscreenFork(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	orig, err := store.CreateSession("origin", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []llm.Message{
		{Role: "user", Content: "first question"},
		{Role: "assistant", Content: "first reply"},
		{Role: "user", Content: "second question"},
		{Role: "assistant", Content: "second reply"},
	} {
		if err := store.AddMessage(orig.ID, m); err != nil {
			t.Fatal(err)
		}
	}
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 100, 30, &fakeLLM{reply: "x"})
	feed(t, pw, "/sessions "+orig.ID)
	feedEsc(t, pw)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Using session "+orig.ID, 3*time.Second)
	feed(t, pw, "/session fork\r")
	waitOutput(t, tr, "╭─ Fork from message", 3*time.Second)
	waitOutput(t, tr, "first question", 3*time.Second)
	waitOutput(t, tr, "second question", 3*time.Second)
	feed(t, pw, "\r") // выбираем первое сообщение пользователя
	waitOutput(t, tr, "Forked session", 3*time.Second)
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)

	sessions, _ := store.ListSessions()
	if len(sessions) != 3 { // стартовая + origin + ответвление
		t.Fatalf("sessions = %+v", sessions)
	}
	var forked *storage.Session
	for i := range sessions {
		if sessions[i].Title == "origin (fork)" {
			forked = &sessions[i]
		}
	}
	if forked == nil {
		t.Fatalf("ответвление не найдено: %+v", sessions)
	}
	gotMsgs, _ := store.GetMessages(forked.ID)
	if len(gotMsgs) != 1 || gotMsgs[0].Content != "first question" {
		t.Errorf("сообщения ответвления = %+v", gotMsgs)
	}
	origMsgs, _ := store.GetMessages(orig.ID)
	if len(origMsgs) != 4 {
		t.Errorf("оригинал изменён: %+v", origMsgs)
	}
}

// TestFullscreenCompact: /compact асинхронно сжимает историю и показывает итог.
func TestFullscreenCompact(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	env["ARES_COMPACT_KEEP_TOKENS"] = "1"
	store := storage.New(dataDir)
	s, err := store.CreateSession("long", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []llm.Message{
		{Role: "user", Content: "u1"},
		{Role: "assistant", Content: "a1"},
		{Role: "user", Content: "u2"},
		{Role: "assistant", Content: "a2"},
	} {
		if err := store.AddMessage(s.ID, m); err != nil {
			t.Fatal(err)
		}
	}
	llmFake := &fakeLLM{reply: "summary of chat"}
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 100, 30, llmFake)
	feed(t, pw, "/sessions "+s.ID)
	feedEsc(t, pw)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Using session "+s.ID, 3*time.Second)
	feed(t, pw, "/session compact\r")
	waitOutput(t, tr, "Context compacted", 5*time.Second)
	waitOutput(t, tr, "tokens", 3*time.Second)
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)

	if llmFake.calls != 1 {
		t.Errorf("LLM вызовов = %d, want 1", llmFake.calls)
	}
	entries, _ := store.GetEntries(s.ID)
	compactions := 0
	for _, e := range entries {
		if e.Kind == "compaction" {
			compactions++
		}
	}
	if compactions != 1 {
		t.Errorf("compaction-записей = %d, want 1 (%+v)", compactions, entries)
	}
	msgs, _ := store.GetMessages(s.ID)
	if len(msgs) == 0 || !strings.HasPrefix(msgs[0].Content, storage.CompactionSummaryPrefix+"summary of chat") {
		t.Errorf("сводка сжатия не проецируется: %+v", msgs)
	}
}

// TestFullscreenCompactCancel: Esc во время /compact отменяет сжатие (LLM
// получает отмену контекста), запись compaction не создаётся, TUI снова готов к вводу.
func TestFullscreenCompactCancel(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	env["ARES_COMPACT_KEEP_TOKENS"] = "1"
	store := storage.New(dataDir)
	s, err := store.CreateSession("long", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []llm.Message{
		{Role: "user", Content: "u1"},
		{Role: "assistant", Content: "a1"},
		{Role: "user", Content: "u2"},
		{Role: "assistant", Content: "a2"},
	} {
		if err := store.AddMessage(s.ID, m); err != nil {
			t.Fatal(err)
		}
	}
	block := &blockingLLM{started: make(chan struct{}, 1)}
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 100, 30, block)
	feed(t, pw, "/sessions "+s.ID)
	feedEsc(t, pw)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Using session "+s.ID, 3*time.Second)
	feed(t, pw, "/session compact\r")
	select {
	case <-block.started:
	case <-time.After(5 * time.Second):
		t.Fatal("сжатие не дошло до вызова LLM")
	}
	// Идёт сжатие: спиннер в кадре, compaction-записи ещё нет.
	waitOutput(t, tr, "working", 3*time.Second)
	if entries, _ := store.GetEntries(s.ID); countCompactions(entries) != 0 {
		t.Fatalf("compaction-запись появилась до завершения LLM: %+v", entries)
	}
	// Esc отменяет сжатие как обычный ход.
	feedEsc(t, pw)
	waitOutput(t, tr, "turn cancelled", 5*time.Second)
	waitIdleAfterCancel(t, tr)
	if entries, _ := store.GetEntries(s.ID); countCompactions(entries) != 0 {
		t.Errorf("после отмены появилась compaction-запись: %+v", entries)
	}
	// Приложение снова готово к вводу/командам.
	feed(t, pw, "/knowledge\r")
	waitOutput(t, tr, "Knowledge store is empty.", 5*time.Second)
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
	if !tr.left {
		t.Error("Leave не вызван после отмены сжатия")
	}
}

func countCompactions(entries []storage.Entry) int {
	n := 0
	for _, e := range entries {
		if e.Kind == "compaction" {
			n++
		}
	}
	return n
}

// TestFullscreenCompactErrors: /compact без сессии и на слишком короткой истории
// показывает локализованное сообщение/ошибку и не роняет TUI.
func TestFullscreenCompactErrors(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	env["ARES_COMPACT_KEEP_TOKENS"] = "1"
	store := storage.New(dataDir)
	short, err := store.CreateSession("short", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AddMessage(short.ID, llm.Message{Role: "user", Content: "only"}); err != nil {
		t.Fatal(err)
	}
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 100, 30, &fakeLLM{reply: "summary"})
	// Стартовая сессия активна и пуста: /compact показывает ошибку, TUI живёт.
	feed(t, pw, "/session compact\r")
	waitOutput(t, tr, "Error:", 3*time.Second)
	// Переключение прямым id: точное совпадение скрывает попап, Enter сразу
	// выполняет /sessions <id> (без Esc между вводом и Enter).
	feed(t, pw, "/sessions "+short.ID+"\r")
	waitOutput(t, tr, "Using session "+short.ID, 3*time.Second)
	// Ждём именно новую ошибку после переключения: счётчик в общем выводе
	// ненадёжен (перерисовка кадра может повторить прежний текст «Error:»).
	mark := len(tr.out.String())
	feed(t, pw, "/session compact\r")
	waitUntil(t, "ошибка /compact на короткой истории", 5*time.Second, func() bool {
		out := tr.out.String()
		return len(out) > mark && strings.Contains(out[mark:], "Error:")
	})
	feed(t, pw, "/quit\r")
	waitExitTimeout(t, codeCh, errOut, 10*time.Second)
}

// scriptLLM — управляемый fake LLM: первый вызов может блокироваться до release,
// ответ содержит номер вызова (reply-N), сохраняются все входные сообщения.
type scriptLLM struct {
	mu      sync.Mutex
	calls   int
	seen    [][]llm.Message
	started chan struct{}
	release chan struct{}
}

func (s *scriptLLM) Chat(ctx context.Context, messages []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	s.mu.Lock()
	s.calls++
	call := s.calls
	cp := make([]llm.Message, len(messages))
	copy(cp, messages)
	s.seen = append(s.seen, cp)
	s.mu.Unlock()
	if call == 1 && s.release != nil {
		if s.started != nil {
			select {
			case s.started <- struct{}{}:
			default:
			}
		}
		select {
		case <-s.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return &llm.ChatResponse{
		Message:      llm.Message{Role: "assistant", Content: fmt.Sprintf("reply-%d", call)},
		FinishReason: "stop",
		Usage:        &llm.Usage{PromptTokens: 3, CompletionTokens: 2, TotalTokens: 5},
	}, nil
}

func (s *scriptLLM) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

func (s *scriptLLM) messagesAt(i int) []llm.Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i < 0 || i >= len(s.seen) {
		return nil
	}
	return s.seen[i]
}

func waitUntil(t *testing.T, what string, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("не дождались за %v: %s", timeout, what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// outputMark — длина накопленного вывода терминала на текущий момент.
// memTerminal.out накопительный: старые ответы и «Usage: calls=N» остаются в буфере,
// поэтому перед новым ходом запоминаем mark и ждём совпадение только после него.
func outputMark(tr *memTerminal) int {
	return len(tr.out.String())
}

// waitOutputAfter ждёт появления want в выводе терминала после позиции mark.
func waitOutputAfter(t *testing.T, tr *memTerminal, mark int, want string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		out := tr.out.String()
		if mark < 0 || mark > len(out) {
			mark = 0
		}
		if strings.Contains(out[mark:], want) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("вывод терминала не содержит %q после позиции %d за %v\n--- новый вывод ---\n%s", want, mark, timeout, out[mark:])
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// waitTurnDoneAfter ждёт завершения хода по строке usage: «calls=N» появляется
// только после finishTurn. Нужен перед вводом, который во время хода
// отклоняется как busy (/help, /quit, /sessions new) или встаёт в очередь.
// mark — outputMark до отправки сообщения: старый usage в выводе не в счёт.
func waitTurnDoneAfter(t *testing.T, tr *memTerminal, mark, calls int) {
	t.Helper()
	waitOutputAfter(t, tr, mark, fmt.Sprintf("Usage: calls=%d ", calls), 5*time.Second)
}

// waitIdleAfterCancel ждёт возврата TUI в простой после отмены хода. Статус
// «turn cancelled» ставится синхронно в cancelTurn ещё до обработки done, поэтому
// барьер — последний футер (agent: …) без статуса отмены/busy: после него ввод
// снова принимается, а не отклоняется как busy.
func waitIdleAfterCancel(t *testing.T, tr *memTerminal) {
	t.Helper()
	waitUntil(t, "ход отменён и TUI снова в простое", 5*time.Second, func() bool {
		out := tr.out.String()
		i := strings.LastIndex(out, "agent: orchestrator_smart")
		if i < 0 {
			return false
		}
		line := out[i:]
		if j := strings.Index(line, "\x1b[?2026l"); j >= 0 {
			line = line[:j]
		}
		return !strings.Contains(line, "turn cancelled") && !strings.Contains(line, "a turn is running")
	})
}

func waitOutputCount(t *testing.T, tr *memTerminal, want string, n int, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if strings.Count(tr.out.String(), want) >= n {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("вывод терминала содержит %q меньше %d раз за %v\n--- вывод ---\n%s", want, n, timeout, tr.out.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func readQueueModeSetting(t *testing.T, settingsDir string) (string, bool) {
	t.Helper()
	db, err := settings.Open(config.SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatalf("открыть ares.db: %v", err)
	}
	defer db.Close()
	v, ok, err := db.Get("ARES_QUEUE_MODE")
	if err != nil {
		t.Fatalf("чтение ARES_QUEUE_MODE: %v", err)
	}
	return v, ok
}

func messagesContain(msgs []llm.Message, role, content string) bool {
	for _, m := range msgs {
		if m.Role == role && m.Content == content {
			return true
		}
	}
	return false
}

func countUserBlocks(a *fsApp, text string) int {
	n := 0
	for _, b := range a.blocks {
		if b.kind == blockUser && b.text == text {
			n++
		}
	}
	return n
}

func newTestFSApp(t *testing.T, root, ws string, env map[string]string, llmFake agent.LlmLike) *fsApp {
	t.Helper()
	rt, err := app.New(app.Options{
		RootDir: root, Workspace: ws, Env: env, SettingsDir: env["ARES_HOME"],
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return llmFake },
	})
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	th := NewTheme("mono", nil)
	a := &fsApp{
		rt: rt, term: &memTerminal{w: 100, h: 30}, th: th, lang: "en",
		tr:           func(key string, args ...any) string { return i18n.T("en", key, args...) },
		sg:           NewSuggest(),
		queueMode:    config.NormalizeQueueMode(rt.Config.QueueMode),
		nowFn:        time.Now,
		startedAt:    time.Now(),
		runs:         make(map[string]*sessionRuntime),
		questions:    make(chan questionEvent, 64),
		permRequests: make(chan permissionEvent, 32),
		keys:         make(chan keyMsg, 64),
		events:       make(chan sessionEvent, 1024),
		done:         make(chan sessionDone, 4),
		quitCh:       make(chan struct{}),
	}
	a.ed = NewEditor(th)
	a.scr = NewScreen(100, 30)
	return a
}

func awaitTurnDone(t *testing.T, a *fsApp) turnResult {
	t.Helper()
	select {
	case sd := <-a.done:
		a.flushEvents()
		return sd.res
	case <-time.After(5 * time.Second):
		t.Fatal("ход не завершился")
		return turnResult{}
	}
}

func TestFullscreenNewlineKeys(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	llmFake := &scriptLLM{}
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 100, 30, llmFake)

	// Shift+Enter — перенос строки, Enter отправляет многострочное сообщение.
	mark := outputMark(tr)
	feed(t, pw, "line1")
	feed(t, pw, "\x1b[13;2u") // kitty Shift+Enter
	feed(t, pw, "line2")
	time.Sleep(40 * time.Millisecond)
	if llmFake.callCount() != 0 {
		t.Fatal("Shift+Enter не должен отправлять сообщение")
	}
	feed(t, pw, "\r")
	// «calls=N» в итоге usage растёт только после завершения хода: так ждём именно
	// конец хода, а не повтор строки «Usage:» в перерисовках кадров.
	waitOutputAfter(t, tr, mark, "reply-1", 5*time.Second)
	waitTurnDoneAfter(t, tr, mark, 1)

	// Alt+Enter игнорируется: ни переноса, ни отправки.
	mark = outputMark(tr)
	feed(t, pw, "alt-a")
	feed(t, pw, "\x1b[13;3u") // kitty Alt+Enter
	time.Sleep(40 * time.Millisecond)
	if llmFake.callCount() != 1 {
		t.Fatal("Alt+Enter не должен отправлять сообщение")
	}
	feed(t, pw, "alt-b\r")
	waitOutputAfter(t, tr, mark, "reply-2", 5*time.Second)
	waitTurnDoneAfter(t, tr, mark, 2)

	// Legacy Ctrl+J (LF) — перенос строки.
	mark = outputMark(tr)
	feed(t, pw, "j1")
	feed(t, pw, "\n")
	feed(t, pw, "j2\r")
	waitOutputAfter(t, tr, mark, "reply-3", 5*time.Second)
	waitTurnDoneAfter(t, tr, mark, 3)

	// Kitty Ctrl+J (KeyRune 'j' с Ctrl) — тоже перенос строки.
	mark = outputMark(tr)
	feed(t, pw, "k1")
	feed(t, pw, "\x1b[106;5u")
	feed(t, pw, "k2\r")
	waitOutputAfter(t, tr, mark, "reply-4", 5*time.Second)
	waitTurnDoneAfter(t, tr, mark, 4)

	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
	if strings.Contains(tr.out.String(), "Alt+Enter") {
		t.Error("в выводе не должно быть упоминания Alt+Enter")
	}
	store := storage.New(dataDir)
	sessions, _ := store.ListSessions()
	if len(sessions) != 1 {
		t.Fatalf("sessions = %+v", sessions)
	}
	msgs, _ := store.GetMessages(sessions[0].ID)
	want := []string{"line1\nline2", "reply-1", "alt-aalt-b", "reply-2", "j1\nj2", "reply-3", "k1\nk2", "reply-4"}
	if len(msgs) != len(want) {
		t.Fatalf("messages = %d: %+v", len(msgs), msgs)
	}
	for i, w := range want {
		if msgs[i].Content != w {
			t.Errorf("messages[%d].Content = %q, want %q", i, msgs[i].Content, w)
		}
	}
}

func TestFullscreenCtrlEnterTogglesQueueMode(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	settingsDir := env["ARES_HOME"]
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 100, 30, &fakeLLM{reply: "x"})
	// В футере — выбранный агент и краткая подсказка (постоянной метки режима нет);
	// подсказка может быть обрезана статусом старта на ширине 100, поэтому ждём агента.
	waitOutput(t, tr, "agent: orchestrator_smart", 3*time.Second)

	// Ctrl+Enter переключает в steer и сохраняет ARES_QUEUE_MODE в ares.db.
	feed(t, pw, "\x1b[13;5u")
	// Новый режим показывается в статусе футера.
	waitOutput(t, tr, "mode: steer", 3*time.Second)
	if strings.Contains(tr.out.String(), "mode: steer · mode: steer") {
		t.Error("метка режима не должна дублироваться в футере")
	}
	if v, ok := readQueueModeSetting(t, settingsDir); !ok || v != config.QueueModeSteer {
		t.Fatalf("ARES_QUEUE_MODE в БД = %q (ok=%v), want steer", v, ok)
	}

	// Повторный Ctrl+Enter возвращает queue и снова сохраняет настройку.
	before := len(tr.out.String())
	feed(t, pw, "\x1b[13;5u")
	waitUntil(t, "футер снова показывает mode: queue", 3*time.Second, func() bool {
		out := tr.out.String()
		return len(out) > before && strings.Contains(out[before:], "mode: queue")
	})
	if strings.Contains(tr.out.String()[before:], "mode: queue · mode: queue") {
		t.Error("метка режима не должна дублироваться в футере")
	}
	if v, ok := readQueueModeSetting(t, settingsDir); !ok || v != config.QueueModeQueue {
		t.Fatalf("ARES_QUEUE_MODE в БД = %q (ok=%v), want queue", v, ok)
	}

	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
}

func TestFullscreenQueueMode(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en") // без ARES_QUEUE_MODE = queue
	llmFake := &scriptLLM{started: make(chan struct{}, 1), release: make(chan struct{})}
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 100, 30, llmFake)
	waitOutput(t, tr, "agent: orchestrator_smart", 3*time.Second)

	mark := outputMark(tr)
	feed(t, pw, "first\r")
	select {
	case <-llmFake.started:
	case <-time.After(5 * time.Second):
		t.Fatal("первый ход не дошёл до LLM")
	}
	waitOutput(t, tr, "working", 3*time.Second)

	// Второе сообщение во время хода в queue-режиме ставится в очередь, а не отклоняется.
	feed(t, pw, "second\r")
	waitOutput(t, tr, "queued: 1", 3*time.Second)
	if llmFake.callCount() != 1 {
		t.Fatalf("LLM вызовов = %d, want 1 (второй ход ещё не начат)", llmFake.callCount())
	}
	if strings.Contains(tr.out.String(), "a turn is running") {
		t.Error("в queue-режиме сообщение не должно отклоняться как busy")
	}

	// Завершаем первый ход: второй запускается автоматически.
	close(llmFake.release)
	waitOutputAfter(t, tr, mark, "reply-1", 5*time.Second)
	waitOutputAfter(t, tr, mark, "reply-2", 5*time.Second)
	// Второй ход завершён: в usage два вызова (подсчёт «Usage:» в кадрах мог
	// сработать на перерисовке первого блока до конца второго хода).
	waitTurnDoneAfter(t, tr, mark, 2)
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)

	store := storage.New(dataDir)
	sessions, _ := store.ListSessions()
	if len(sessions) != 1 {
		t.Fatalf("sessions = %+v", sessions)
	}
	msgs, _ := store.GetMessages(sessions[0].ID)
	want := []string{"first", "reply-1", "second", "reply-2"}
	if len(msgs) != len(want) {
		t.Fatalf("messages = %+v", msgs)
	}
	for i, w := range want {
		if msgs[i].Content != w {
			t.Errorf("messages[%d].Content = %q, want %q", i, msgs[i].Content, w)
		}
	}
}

func TestFullscreenSteerMode(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	env["ARES_QUEUE_MODE"] = "steer"
	llmFake := &scriptLLM{started: make(chan struct{}, 1), release: make(chan struct{})}
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 100, 30, llmFake)
	// Начальный режим берётся из ARES_QUEUE_MODE=steer (в футере — агент и краткая подсказка).
	waitOutput(t, tr, "agent: orchestrator_smart", 3*time.Second)

	mark := outputMark(tr)
	feed(t, pw, "first\r")
	select {
	case <-llmFake.started:
	case <-time.After(5 * time.Second):
		t.Fatal("первый ход не дошёл до LLM")
	}
	waitOutput(t, tr, "working", 3*time.Second)

	feed(t, pw, "addition\r")
	waitOutput(t, tr, "sent to agent", 3*time.Second)
	if llmFake.callCount() != 1 {
		t.Fatalf("LLM вызовов = %d, want 1", llmFake.callCount())
	}

	close(llmFake.release)
	waitOutputAfter(t, tr, mark, "reply-1", 5*time.Second)
	waitOutputAfter(t, tr, mark, "reply-2", 5*time.Second)
	waitTurnDoneAfter(t, tr, mark, 2)
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)

	if !messagesContain(llmFake.messagesAt(1), "user", "addition") {
		t.Error("второй вызов LLM не содержит steering-сообщение")
	}
	store := storage.New(dataDir)
	sessions, _ := store.ListSessions()
	if len(sessions) != 1 {
		t.Fatalf("sessions = %+v", sessions)
	}
	msgs, _ := store.GetMessages(sessions[0].ID)
	want := []string{"first", "reply-1", "addition", "reply-2"}
	if len(msgs) != len(want) {
		t.Fatalf("messages = %+v", msgs)
	}
	for i, w := range want {
		if msgs[i].Content != w {
			t.Errorf("messages[%d].Content = %q, want %q", i, msgs[i].Content, w)
		}
	}
}

// TestFSQueueBlocksOnce: в queue-режиме блок пользователя показывается один раз,
// а второй ход стартует с тем же текстом без второго блока.
func TestFSQueueBlocksOnce(t *testing.T) {
	root, _, ws, env := setupTUIEnv(t, "en")
	llmFake := &scriptLLM{started: make(chan struct{}, 1), release: make(chan struct{})}
	a := newTestFSApp(t, root, ws, env, llmFake)
	a.ed.SetText("first")
	a.submit()
	select {
	case <-llmFake.started:
	case <-time.After(5 * time.Second):
		t.Fatal("первый ход не дошёл до LLM")
	}
	a.ed.SetText("second")
	a.submit()
	if len(a.pendingQueue) != 1 || a.pendingQueue[0] != "second" {
		t.Fatalf("pendingQueue = %+v", a.pendingQueue)
	}
	if countUserBlocks(a, "first") != 1 || countUserBlocks(a, "second") != 1 {
		t.Fatalf("блоки до завершения: %+v", a.blocks)
	}
	close(llmFake.release)
	a.finishTurn(awaitTurnDone(t, a))
	a.finishTurn(awaitTurnDone(t, a))
	if a.running {
		t.Error("после очереди ход не должен оставаться активным")
	}
	if countUserBlocks(a, "first") != 1 || countUserBlocks(a, "second") != 1 {
		t.Fatalf("блоки после завершения: %+v", a.blocks)
	}
	msgs, _ := a.rt.Storage.GetMessages(a.current.ID)
	if len(msgs) != 4 || msgs[0].Content != "first" || msgs[2].Content != "second" {
		t.Errorf("messages = %+v", msgs)
	}
}

// TestFSQueueRecoverLeftover: сообщения, оставшиеся в очереди агента к концу хода,
// не теряются — drain делает их следующими ходами без дублей блоков.
func TestFSQueueRecoverLeftover(t *testing.T) {
	root, _, ws, env := setupTUIEnv(t, "en")
	llmFake := &scriptLLM{}
	a := newTestFSApp(t, root, ws, env, llmFake)
	s, err := a.rt.Storage.CreateSession("s", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &s
	a.blocks = append(a.blocks, block{kind: blockUser, text: "late"})
	a.running = true
	a.runQueue = agent.NewMessageQueue()
	a.runQueue.Steer("late")
	a.runQueue.FollowUp("extra") // без блока — блок должен добавиться при drain

	a.finishTurn(turnResult{})
	a.finishTurn(awaitTurnDone(t, a))
	a.finishTurn(awaitTurnDone(t, a))

	if a.running || len(a.pendingQueue) != 0 || a.runQueue != nil {
		t.Fatalf("состояние после очереди: running=%v pending=%+v", a.running, a.pendingQueue)
	}
	if countUserBlocks(a, "late") != 1 || countUserBlocks(a, "extra") != 1 {
		t.Fatalf("блоки: %+v", a.blocks)
	}
	msgs, _ := a.rt.Storage.GetMessages(s.ID)
	want := []string{"late", "reply-1", "extra", "reply-2"}
	if len(msgs) != len(want) {
		t.Fatalf("messages = %+v", msgs)
	}
	for i, w := range want {
		if msgs[i].Content != w {
			t.Errorf("messages[%d].Content = %q, want %q", i, msgs[i].Content, w)
		}
	}
}

// TestFullscreenEnhancedKeyCtrlCAndD: в режиме расширенного ввода (kitty CSI u /
// xterm modifyOtherKeys) Ctrl+C отменяет ход и закрывает диалог как Esc, Ctrl+D выходит.
func TestFullscreenEnhancedKeyCtrlCAndD(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	llmBlock := &blockingLLM{started: make(chan struct{}, 1)}
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 100, 30, llmBlock)
	feed(t, pw, "hello\r")
	select {
	case <-llmBlock.started:
	case <-time.After(5 * time.Second):
		t.Fatal("ход не начался")
	}
	waitOutput(t, tr, "working", 3*time.Second)
	// kitty CSI u Ctrl+C (99;5u) отменяет идущий ход.
	feed(t, pw, "\x1b[99;5u")
	waitOutput(t, tr, "turn cancelled", 5*time.Second)
	// Блок отмены в транскрипте + возврат в простой (статус «turn cancelled»
	// ставится синхронно до done, поэтому ждём именно простой футера).
	waitIdleAfterCancel(t, tr)
	select {
	case code := <-codeCh:
		t.Fatalf("приложение завершилось при отмене хода: код %d", code)
	default:
	}
	// Ctrl+C в диалоге ведёт себя как Esc: закрывает /help.
	feed(t, pw, "/help\r")
	waitOutput(t, tr, "╭─ Help", 3*time.Second)
	feed(t, pw, "\x1b[27;5;99~") // xterm modifyOtherKeys Ctrl+C
	feed(t, pw, "/knowledge\r")
	waitOutput(t, tr, "Knowledge store is empty.", 5*time.Second)
	// kitty CSI u Ctrl+D (100;5u) — выход.
	feed(t, pw, "\x1b[100;5u")
	waitExit(t, codeCh, errOut)
	if !tr.left {
		t.Error("Leave не вызван при выходе по Ctrl+D")
	}
}

// TestFullscreenQueueModeFromSettingsDB: при Env==nil tui.Run обновляет снимок
// окружения после загрузки ares.db — начальный режим берётся из БД.
func TestFullscreenQueueModeFromSettingsDB(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(t.TempDir(), "ares-home")
	db, err := settings.Open(config.SettingsDBPath(home))
	if err != nil {
		t.Fatalf("создать ares.db: %v", err)
	}
	if err := db.Set("ARES_QUEUE_MODE", config.QueueModeSteer); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	ws := t.TempDir()
	t.Setenv("ARES_HOME", home)
	t.Setenv("ARES_DATA_DIR", filepath.Join(t.TempDir(), "data"))
	t.Setenv("ARES_LANG", "en")
	t.Setenv("ARES_MODEL", "test-model")
	t.Setenv("ARES_BASE_URL", "http://127.0.0.1:1")
	t.Setenv("AI_API_KEY", "")
	// ARES_QUEUE_MODE не должен быть в окружении процесса: значение приходит из БД.
	old, existed := os.LookupEnv("ARES_QUEUE_MODE")
	t.Cleanup(func() {
		if existed {
			_ = os.Setenv("ARES_QUEUE_MODE", old)
		} else {
			_ = os.Unsetenv("ARES_QUEUE_MODE")
		}
	})
	_ = os.Unsetenv("ARES_QUEUE_MODE")

	pr, pw := io.Pipe()
	tr := &memTerminal{in: pr, w: 100, h: 30}
	codeCh := make(chan int, 1)
	errOut := &bytes.Buffer{}
	go func() {
		codeCh <- Run(Options{
			RootDir: root, Workspace: ws, Out: io.Discard, Err: errOut,
			LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
			Terminal:   tr, Theme: "mono", TUI: "full",
		})
	}()
	waitOutput(t, tr, "agent: orchestrator_smart", 3*time.Second)
	// Режим из БД виден в меню настроек: пункт Queue mode показывает текущий режим.
	feed(t, pw, "/settings\r")
	waitOutput(t, tr, "mode: steer", 3*time.Second)
	feedEsc(t, pw)
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
}

// TestFSBuiltinCommandWhileRunning: встроенные команды во время хода не уходят
// агенту как текст (ввод остаётся в редакторе), а шаблоны/обычный текст — уходят.
func TestFSBuiltinCommandWhileRunning(t *testing.T) {
	root, _, ws, env := setupTUIEnv(t, "en")
	llmFake := &scriptLLM{started: make(chan struct{}, 1), release: make(chan struct{})}
	a := newTestFSApp(t, root, ws, env, llmFake)
	a.ed.SetText("first")
	a.submit()
	select {
	case <-llmFake.started:
	case <-time.After(5 * time.Second):
		t.Fatal("первый ход не дошёл до LLM")
	}
	for _, builtin := range []string{"/quit", "/exit"} {
		a.ed.SetText(builtin)
		a.submit()
		if len(a.pendingQueue) != 0 {
			t.Fatalf("%s: встроенная команда не должна ставиться в очередь: %+v", builtin, a.pendingQueue)
		}
		if got := a.ed.Text(); got != builtin {
			t.Errorf("%s: ввод встроенной команды должен остаться в редакторе: %q", builtin, got)
		}
		if a.status != i18n.T("en", "tui.fs.busy") {
			t.Errorf("%s: статус = %q, want busy", builtin, a.status)
		}
		if steering, followUp := a.runQueue.Pending(); steering != 0 || followUp != 0 {
			t.Errorf("%s: встроенная команда попала в очередь агента: steering=%d followUp=%d", builtin, steering, followUp)
		}
		if countUserBlocks(a, builtin) != 0 {
			t.Errorf("%s: блок встроенной команды не должен попадать в транскрипт", builtin)
		}
	}
	// Не-встроенная /команда (шаблон или обычный текст) по-прежнему ставится в очередь.
	a.ed.SetText("/note hi")
	a.submit()
	if len(a.pendingQueue) != 1 || a.pendingQueue[0] != "/note hi" {
		t.Fatalf("не-встроенная команда должна встать в очередь: %+v", a.pendingQueue)
	}
	if !a.ed.Empty() {
		t.Errorf("редактор должен очиститься после постановки в очередь: %q", a.ed.Text())
	}
	if countUserBlocks(a, "/note hi") != 1 {
		t.Errorf("блок очередного сообщения не показан: %+v", a.blocks)
	}
	close(llmFake.release)
	a.finishTurn(awaitTurnDone(t, a))
	a.finishTurn(awaitTurnDone(t, a))
	msgs, _ := a.rt.Storage.GetMessages(a.current.ID)
	want := []string{"first", "reply-1", "/note hi", "reply-2"}
	if len(msgs) != len(want) {
		t.Fatalf("messages = %+v", msgs)
	}
	for i, w := range want {
		if msgs[i].Content != w {
			t.Errorf("messages[%d].Content = %q, want %q", i, msgs[i].Content, w)
		}
	}
}

// TestFSQueuedTurnStartFailureNoLoss: если очередной ход не удалось запустить
// (ошибка PrepareRun), ошибка видна, очередь дренируется до конца без зависания.
func TestFSQueuedTurnStartFailureNoLoss(t *testing.T) {
	root, _, ws, env := setupTUIEnv(t, "en")
	llmFake := &scriptLLM{}
	a := newTestFSApp(t, root, ws, env, llmFake)
	a.current = &storage.Session{ID: "missing-session", Role: "orchestrator_smart"}
	a.blocks = append(a.blocks, block{kind: blockUser, text: "m1"}, block{kind: blockUser, text: "m2"})
	a.pendingQueue = []string{"m1", "m2"}
	a.finishTurn(turnResult{})
	if a.running || len(a.pendingQueue) != 0 || a.runQueue != nil {
		t.Fatalf("очередь должна быть обработана до конца: running=%v pending=%+v", a.running, a.pendingQueue)
	}
	errBlocks := 0
	for _, b := range a.blocks {
		if b.kind == blockError {
			errBlocks++
		}
	}
	if errBlocks != 2 {
		t.Errorf("ошибок запуска = %d, want 2", errBlocks)
	}
	if countUserBlocks(a, "m1") != 1 || countUserBlocks(a, "m2") != 1 {
		t.Errorf("блоки сообщений потеряны/задвоены: %+v", a.blocks)
	}
	if llmFake.callCount() != 0 {
		t.Errorf("LLM не должен вызываться при ошибке запуска: %d", llmFake.callCount())
	}
}

// TestFullscreenEnabled проверяет выбор режима.
func TestFullscreenEnabled(t *testing.T) {
	tr := &memTerminal{w: 80, h: 24}
	cases := []struct {
		name string
		opts Options
		env  map[string]string
		want bool
	}{
		{"терминал-инъекция", Options{Terminal: tr}, nil, true},
		{"не-TTY", Options{}, nil, false},
		{"ARES_TUI=line", Options{}, map[string]string{"ARES_TUI": "line"}, false},
		{"TUI=line", Options{TUI: "line"}, nil, false},
	}
	for _, tc := range cases {
		got := fullscreenEnabled(tc.opts, strings.NewReader(""), &bytes.Buffer{}, tc.env)
		if got != tc.want {
			t.Errorf("%s: fullscreenEnabled = %v, want %v", tc.name, got, tc.want)
		}
	}
}
