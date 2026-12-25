package tui

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/agent"
	"ares/internal/selfupdate"
	"ares/internal/storage"
)

func TestFormatShellResult(t *testing.T) {
	if got := formatShellResult("  hello \n", nil, "en"); got != "hello" {
		t.Errorf("успех с выводом: %q", got)
	}
	if got := formatShellResult("  ", nil, "en"); got != "(no output)" {
		t.Errorf("пустой вывод en: %q", got)
	}
	if got := formatShellResult("", nil, "ru"); got != "(нет вывода)" {
		t.Errorf("пустой вывод ru: %q", got)
	}
	exit := &selfupdate.ExitError{Code: 2, Stderr: "boom"}
	if got := formatShellResult("boom", exit, "en"); got != "exit code: 2\nboom" {
		t.Errorf("ExitError с выводом: %q", got)
	}
	if got := formatShellResult("", exit, "en"); got != "exit code: 2" {
		t.Errorf("ExitError без вывода en: %q", got)
	}
	if got := formatShellResult("", exit, "en"); strings.Contains(got, "кодом") {
		t.Errorf("ExitError без вывода en содержит русский текст: %q", got)
	}
	if got := formatShellResult("", exit, "ru"); got != "код выхода: 2" {
		t.Errorf("ExitError без вывода ru: %q", got)
	}
	if got := formatShellResult("", errors.New("timeout"), "en"); got != "exit code: none (timeout or start error)\ntimeout" {
		t.Errorf("общая ошибка: %q", got)
	}
	if got := formatShellResult("", errors.New("timeout"), "ru"); !strings.Contains(got, "таймаут") {
		t.Errorf("общая ошибка ru: %q", got)
	}
	if got := formatShellResult("", context.Canceled, "en"); got != "exit code: none (timeout or start error)\ncanceled" {
		t.Errorf("отмена en: %q", got)
	}
	if got := formatShellResult("", context.Canceled, "ru"); !strings.Contains(got, "отменено") || strings.Contains(got, "context canceled") {
		t.Errorf("отмена ru: %q", got)
	}
	t.Setenv("AI_API_KEY", "sk-test-secret-12345")
	if got := formatShellResult("key=sk-test-secret-12345", nil, "en"); strings.Contains(got, "sk-test-secret-12345") || !strings.Contains(got, "***") {
		t.Errorf("секрет не скрыт: %q", got)
	}
	big := strings.Repeat("a", shellBangMaxOutput+2000)
	if got := formatShellResult(big, nil, "en"); len(got) >= len(big) || len(got) > shellBangMaxOutput+200 {
		t.Errorf("вывод не усечён: len=%d", len(got))
	}
}

func TestFullscreenShellBang(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	llmFake := &fakeLLM{reply: "x"}
	a := newTestFSApp(t, root, ws, env, llmFake)
	var gotCmd, gotCwd string
	calls := 0
	a.shellRunner = func(_ context.Context, command, cwd string) (string, error) {
		calls++
		gotCmd, gotCwd = command, cwd
		return "hi", nil
	}
	store := storage.New(dataDir)
	s, err := store.CreateSession("s", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &s

	a.ed.SetText("!echo hi")
	a.submit()
	a.finishTurn(awaitTurnDone(t, a))

	if calls != 1 || llmFake.calls != 0 {
		t.Fatalf("calls=%d llm=%d", calls, llmFake.calls)
	}
	if gotCmd != "echo hi" {
		t.Errorf("команда = %q", gotCmd)
	}
	if filepath.Clean(gotCwd) != filepath.Clean(ws) {
		t.Errorf("cwd = %q, want %q", gotCwd, ws)
	}
	r := newRenderer(a.th, a.lang, 100)
	joined := strings.Join(a.transcriptLines(r), "\n")
	if !strings.Contains(joined, "$ echo hi") || !strings.Contains(joined, "hi") {
		t.Errorf("транскрипт не содержит команду/вывод:\n%s", joined)
	}
	msgs, _ := store.GetMessages(s.ID)
	if len(msgs) != 1 || msgs[0].Role != "user" || msgs[0].Content != "$ echo hi\n\nhi" {
		t.Errorf("messages = %+v", msgs)
	}
}

func TestFullscreenShellBangNoSession(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	llmFake := &fakeLLM{reply: "x"}
	a := newTestFSApp(t, root, ws, env, llmFake)
	a.shellRunner = func(context.Context, string, string) (string, error) { return "hi", nil }

	a.ed.SetText("!echo hi")
	a.submit()
	a.finishTurn(awaitTurnDone(t, a))

	if kind, text := lastBlockText(a); kind != blockToolResult || text != "hi" {
		t.Errorf("результат: %v %q", kind, text)
	}
	sessions, _ := storage.New(dataDir).ListSessions()
	if len(sessions) != 0 || llmFake.calls != 0 {
		t.Errorf("сессия не должна создаваться: sessions=%d llm=%d", len(sessions), llmFake.calls)
	}
}

func TestFullscreenShellBangErrors(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	store := storage.New(dataDir)
	s, err := store.CreateSession("s", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &s

	// Ненулевой код выхода, пришедший уже форматированным.
	a.shellRunner = func(context.Context, string, string) (string, error) {
		return "exit code: 1\nboom", nil
	}
	a.ed.SetText("!false")
	a.submit()
	a.finishTurn(awaitTurnDone(t, a))
	if kind, text := lastBlockText(a); kind != blockToolResult || text != "exit code: 1\nboom" {
		t.Errorf("exit code блок: %v %q", kind, text)
	}
	msgs, _ := store.GetMessages(s.ID)
	if len(msgs) != 1 || msgs[0].Content != "$ false\n\nexit code: 1\nboom" {
		t.Errorf("messages = %+v", msgs)
	}

	// Ошибка запуска/таймаут без вывода — блок ошибки с локализованным кодом.
	a.shellRunner = func(context.Context, string, string) (string, error) {
		return "", errors.New("timeout")
	}
	a.ed.SetText("!sleep 99")
	a.submit()
	a.finishTurn(awaitTurnDone(t, a))
	kind, text := lastBlockText(a)
	if kind != blockError || !strings.Contains(text, "timeout") || !strings.Contains(text, "exit code: none") {
		t.Errorf("ошибка запуска: %v %q", kind, text)
	}
}

func TestFullscreenShellBangBusyAndUsage(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	calls := 0
	a.shellRunner = func(context.Context, string, string) (string, error) {
		calls++
		return "hi", nil
	}

	// Во время хода !команда не запускается, ввод остаётся в редакторе.
	a.running = true
	a.ed.SetText("!echo hi")
	a.submit()
	if calls != 0 || a.status != "a turn is running — Esc/Ctrl+C to cancel" || a.ed.Text() != "!echo hi" {
		t.Errorf("busy: calls=%d status=%q text=%q", calls, a.status, a.ed.Text())
	}
	a.running = false

	// «!» без команды — ошибка использования, runner не вызывается.
	a.ed.SetText("!")
	a.submit()
	if kind, text := lastBlockText(a); kind != blockError || text != "usage: !<command>" {
		t.Errorf("usage: %v %q", kind, text)
	}
	if calls != 0 || a.ed.Text() != "" {
		t.Errorf("usage: calls=%d text=%q", calls, a.ed.Text())
	}
}

func TestFullscreenShellBangEscape(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	llmFake := &fakeLLM{reply: "pong"}
	a := newTestFSApp(t, root, ws, env, llmFake)
	a.shellRunner = func(context.Context, string, string) (string, error) {
		t.Error("runner не должен вызываться для \\!")
		return "", nil
	}
	a.ed.SetText(`\!hello`)
	a.submit()
	a.finishTurn(awaitTurnDone(t, a))

	if llmFake.calls != 1 {
		t.Fatalf("llm calls = %d", llmFake.calls)
	}
	sessions, _ := storage.New(dataDir).ListSessions()
	if len(sessions) != 1 {
		t.Fatalf("sessions = %+v", sessions)
	}
	msgs, _ := storage.New(dataDir).GetMessages(sessions[0].ID)
	if len(msgs) != 2 || msgs[0].Content != "!hello" {
		t.Errorf("messages = %+v", msgs)
	}
}

func TestLineModeShellBang(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	s, err := store.CreateSession("s", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	llmFake := &fakeLLM{reply: "pong"}
	var gotCmd, gotCwd string
	calls := 0
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader("/sessions " + s.ID + "\n!echo hi\n/quit\n"),
		Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return llmFake },
		ShellRunner: func(_ context.Context, command, cwd string) (string, error) {
			calls++
			gotCmd, gotCwd = command, cwd
			return "hi", nil
		},
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, err=%s", code, errOut.String())
	}
	if calls != 1 || llmFake.calls != 0 || gotCmd != "echo hi" || filepath.Clean(gotCwd) != filepath.Clean(ws) {
		t.Fatalf("calls=%d llm=%d cmd=%q cwd=%q", calls, llmFake.calls, gotCmd, gotCwd)
	}
	text := out.String()
	if !strings.Contains(text, "$ echo hi") || !strings.Contains(text, "hi") {
		t.Errorf("вывод без команды/результата:\n%s", text)
	}
	msgs, _ := store.GetMessages(s.ID)
	if len(msgs) != 1 || msgs[0].Role != "user" || msgs[0].Content != "$ echo hi\n\nhi" {
		t.Errorf("messages = %+v", msgs)
	}
}

func TestLineModeShellBangStartsActiveSession(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader("!echo hi\n/quit\n"),
		Out: &out, Err: &errOut, Env: env,
		LLMFactory:  func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
		ShellRunner: func(context.Context, string, string) (string, error) { return "hi", nil },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "hi") {
		t.Errorf("вывод без результата:\n%s", out.String())
	}
	// Сессия активна с самого старта: результат !команды попадает в неё.
	sessions, _ := storage.New(dataDir).ListSessions()
	if len(sessions) != 1 {
		t.Fatalf("sessions = %+v", sessions)
	}
	msgs, _ := storage.New(dataDir).GetMessages(sessions[0].ID)
	if len(msgs) != 1 || msgs[0].Content != "$ echo hi\n\nhi" {
		t.Errorf("messages = %+v", msgs)
	}
}

func TestLineModeShellBangEscapeAndUsage(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	llmFake := &fakeLLM{reply: "pong"}
	calls := 0
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader("\\!hi\n!\n/quit\n"),
		Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return llmFake },
		ShellRunner: func(context.Context, string, string) (string, error) {
			calls++
			return "hi", nil
		},
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, err=%s", code, errOut.String())
	}
	if calls != 0 || llmFake.calls != 1 {
		t.Errorf("calls=%d llm=%d", calls, llmFake.calls)
	}
	if !strings.Contains(out.String(), "usage: !<command>") {
		t.Errorf("нет ошибки использования:\n%s", out.String())
	}
	sessions, _ := storage.New(dataDir).ListSessions()
	if len(sessions) != 1 {
		t.Fatalf("sessions = %+v", sessions)
	}
	msgs, _ := storage.New(dataDir).GetMessages(sessions[0].ID)
	if len(msgs) != 2 || msgs[0].Content != "!hi" {
		t.Errorf("messages = %+v", msgs)
	}
}

func TestFullscreenShellBangExitErrorLocale(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	store := storage.New(dataDir)
	s, err := store.CreateSession("s", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &s
	a.shellRunner = func(context.Context, string, string) (string, error) {
		return "boom", &selfupdate.ExitError{Code: 1}
	}
	a.ed.SetText("!fail")
	a.submit()
	a.finishTurn(awaitTurnDone(t, a))

	r := newRenderer(a.th, a.lang, 100)
	joined := strings.Join(a.transcriptLines(r), "\n")
	if !strings.Contains(joined, "exit code: 1") || !strings.Contains(joined, "boom") || strings.Contains(joined, "код") {
		t.Errorf("транскрипт:\n%s", joined)
	}
	msgs, _ := store.GetMessages(s.ID)
	if len(msgs) != 1 || !strings.Contains(msgs[0].Content, "exit code: 1") || !strings.Contains(msgs[0].Content, "boom") || strings.Contains(msgs[0].Content, "код") {
		t.Errorf("messages = %+v", msgs)
	}
}

func TestFullscreenShellBangCancel(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	store := storage.New(dataDir)
	s, err := store.CreateSession("s", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &s
	started := make(chan struct{})
	a.shellRunner = func(ctx context.Context, command, cwd string) (string, error) {
		close(started)
		<-ctx.Done()
		return "", ctx.Err()
	}
	a.ed.SetText("!sleep 99")
	a.submit()
	<-started
	a.cancelTurn()
	a.finishTurn(awaitTurnDone(t, a))

	if a.running {
		t.Error("после отмены команда не должна оставаться активной")
	}
	kind, text := lastBlockText(a)
	if kind != blockError || !strings.Contains(text, "canceled") || !strings.Contains(text, "exit code: none") || strings.Contains(text, "context canceled") {
		t.Errorf("отмена: %v %q", kind, text)
	}
	msgs, _ := store.GetMessages(s.ID)
	if len(msgs) != 1 || !strings.Contains(msgs[0].Content, "$ sleep 99") || !strings.Contains(msgs[0].Content, "canceled") {
		t.Errorf("messages = %+v", msgs)
	}
}

func TestLineModeShellBangExitError(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	s, err := store.CreateSession("s", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader("/sessions " + s.ID + "\n!fail\n/quit\n"),
		Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
		ShellRunner: func(context.Context, string, string) (string, error) {
			return "", &selfupdate.ExitError{Code: 2}
		},
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, err=%s", code, errOut.String())
	}
	text := out.String()
	if !strings.Contains(text, "exit code: 2") || strings.Contains(text, "код") {
		t.Errorf("вывод line-TUI:\n%s", text)
	}
	msgs, _ := store.GetMessages(s.ID)
	if len(msgs) != 1 || msgs[0].Content != "$ fail\n\nexit code: 2" {
		t.Errorf("messages = %+v", msgs)
	}
}
