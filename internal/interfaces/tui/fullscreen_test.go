package tui

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ares/internal/agent"
	"ares/internal/i18n"
	"ares/internal/llm"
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
	waitOutput(t, tr, "ARES v", 3*time.Second)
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
	feed(t, pw, "hello world")
	feed(t, pw, "\r")
	waitOutput(t, tr, "pong from assistant", 5*time.Second)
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
		"/help",               // попап подсказок
		"pong from assistant", // ответ модели
		"[orchestrator]",      // метка роли
		"hello world",         // эхо пользователя
		"Usage:",              // сводка usage после хода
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
	if len(sessions) != 1 || sessions[0].Role != "orchestrator" {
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
	waitOutput(t, tr, "ARES v", 3*time.Second)
	// Попап подсказок показывает шаблон с его описанием.
	feed(t, pw, "/rev")
	waitOutput(t, tr, "Review changes", 3*time.Second)
	feed(t, pw, "\x15") // Ctrl+U — очистить ввод
	// Пустой шаблон: ошибка в транскрипте, ход не запускается.
	feed(t, pw, "/empty\r")
	waitOutput(t, tr, "empty message", 3*time.Second)
	// Аргументы шаблона подставляются и уходят агенту как обычное сообщение.
	feed(t, pw, "/review \"API compatibility\"")
	feed(t, pw, "\r")
	waitOutput(t, tr, "pong from assistant", 5*time.Second)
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

// TestFullscreenEnterAppliesSuggestion: Enter при открытом попапе применяет
// подсказку, а не отправляет сообщение.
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
	waitOutput(t, tr, "ARES v", 3*time.Second)
	feed(t, pw, "/us")
	waitOutput(t, tr, "switch to a session", 3*time.Second)
	feed(t, pw, "\r") // Enter применяет подсказку «/use »
	waitOutput(t, tr, "› /use ", 3*time.Second)
	// Сообщение не отправлено: сессий и сообщений нет.
	if store := storage.New(dataDir); func() bool {
		sessions, _ := store.ListSessions()
		return len(sessions) == 0
	}() == false {
		t.Error("Enter при открытом попапе не должен отправлять сообщение")
	}
	// Esc действительно закрывает попап: с открытым попапом Enter подставил бы
	// подсказку («/help »), а после Esc Enter отправляет набранный текст как
	// команду — «/he» неизвестна и попадает в транскрипт.
	feed(t, pw, "\x15") // Ctrl+U — очистить ввод
	feed(t, pw, "/he")
	waitOutput(t, tr, "show this help", 3*time.Second)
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
	waitOutput(t, tr, "ARES v", 3*time.Second)
	feed(t, pw, "hello\r")
	select {
	case <-llmBlock.started:
	case <-time.After(5 * time.Second):
		t.Fatal("ход не начался")
	}
	// Спиннер во время хода.
	waitOutput(t, tr, "working", 3*time.Second)
	// Отправка сообщения во время хода не запускает второй ход: в футере
	// появляется подсказка tui.fs.busy, а ввод остаётся в редакторе.
	feed(t, pw, "ещё\r")
	waitOutput(t, tr, "a turn is running", 3*time.Second)
	feed(t, pw, "\x15") // Ctrl+U — очистить ввод
	// Ctrl+C во время хода — отмена, не выход.
	feed(t, pw, "\x03")
	waitOutput(t, tr, "turn cancelled", 5*time.Second)
	select {
	case code := <-codeCh:
		t.Fatalf("приложение завершилось при отмене хода: код %d", code)
	default:
	}
	// Приложение продолжает работать: команда /projects выполняется.
	feed(t, pw, "/projects\r")
	waitOutput(t, tr, "No projects registered", 5*time.Second)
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
	waitOutput(t, tr, "ARES v", 3*time.Second)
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
	feed(t, pw, "/projects\r")
	waitOutput(t, tr, "No projects registered", 3*time.Second)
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
	waitOutput(t, tr, "ARES v", 3*time.Second)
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
	feed(t, pw, "stream me\r")
	waitOutput(t, tr, "Hello stream final", 5*time.Second)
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
	orig, err := store.CreateSession("origin", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []llm.Message{{Role: "user", Content: "q1"}, {Role: "assistant", Content: "a1"}} {
		if err := store.AddMessage(orig.ID, m); err != nil {
			t.Fatal(err)
		}
	}
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 100, 30, &fakeLLM{reply: "x"})
	feed(t, pw, "/use "+orig.ID)
	feedEsc(t, pw) // закрыть попап подсказки аргумента, иначе Enter применит его
	feed(t, pw, "\r")
	waitOutput(t, tr, "Using session "+orig.ID, 3*time.Second)
	feed(t, pw, "/clone\r")
	waitOutput(t, tr, "Cloned session", 3*time.Second)
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)

	sessions, _ := store.ListSessions()
	if len(sessions) != 2 {
		t.Fatalf("sessions = %+v", sessions)
	}
	var cloned *storage.Session
	for i := range sessions {
		if sessions[i].ID != orig.ID {
			cloned = &sessions[i]
		}
	}
	if cloned == nil || cloned.Title != "origin (clone)" {
		t.Fatalf("clone = %+v", cloned)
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
	orig, err := store.CreateSession("origin", "orchestrator", "")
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
	feed(t, pw, "/use "+orig.ID)
	feedEsc(t, pw)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Using session "+orig.ID, 3*time.Second)
	feed(t, pw, "/fork\r")
	waitOutput(t, tr, "╭─ Fork from message", 3*time.Second)
	waitOutput(t, tr, "first question", 3*time.Second)
	waitOutput(t, tr, "second question", 3*time.Second)
	feed(t, pw, "\r") // выбираем первое сообщение пользователя
	waitOutput(t, tr, "Forked session", 3*time.Second)
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)

	sessions, _ := store.ListSessions()
	if len(sessions) != 2 {
		t.Fatalf("sessions = %+v", sessions)
	}
	var forked *storage.Session
	for i := range sessions {
		if sessions[i].ID != orig.ID {
			forked = &sessions[i]
		}
	}
	if forked == nil || forked.Title != "origin (fork)" {
		t.Fatalf("fork = %+v", forked)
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
	s, err := store.CreateSession("long", "orchestrator", "")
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
	feed(t, pw, "/use "+s.ID)
	feedEsc(t, pw)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Using session "+s.ID, 3*time.Second)
	feed(t, pw, "/compact\r")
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
	s, err := store.CreateSession("long", "orchestrator", "")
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
	feed(t, pw, "/use "+s.ID)
	feedEsc(t, pw)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Using session "+s.ID, 3*time.Second)
	feed(t, pw, "/compact\r")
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
	if entries, _ := store.GetEntries(s.ID); countCompactions(entries) != 0 {
		t.Errorf("после отмены появилась compaction-запись: %+v", entries)
	}
	// Приложение снова готово к вводу/командам.
	feed(t, pw, "/projects\r")
	waitOutput(t, tr, "No projects registered", 5*time.Second)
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
	short, err := store.CreateSession("short", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AddMessage(short.ID, llm.Message{Role: "user", Content: "only"}); err != nil {
		t.Fatal(err)
	}
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 100, 30, &fakeLLM{reply: "summary"})
	feed(t, pw, "/compact\r")
	waitOutput(t, tr, "No active session to compact", 3*time.Second)
	feed(t, pw, "/use "+short.ID)
	feedEsc(t, pw)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Using session "+short.ID, 3*time.Second)
	feed(t, pw, "/compact\r")
	waitOutput(t, tr, "Error:", 3*time.Second)
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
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
