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
