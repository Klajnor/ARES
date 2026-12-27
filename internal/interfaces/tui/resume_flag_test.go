package tui

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"time"

	"ares/internal/agent"
	"ares/internal/storage"
)

// startFullscreenResume запускает полноэкранный TUI с Options.Resume на memTerminal.
func startFullscreenResume(t *testing.T, root, ws string, env map[string]string, llm agent.LlmLike) (*memTerminal, *io.PipeWriter, chan int, *bytes.Buffer) {
	t.Helper()
	pr, pw := io.Pipe()
	tr := &memTerminal{in: pr, w: 100, h: 30}
	codeCh := make(chan int, 1)
	errOut := &bytes.Buffer{}
	go func() {
		codeCh <- Run(Options{
			RootDir: root, Workspace: ws, Out: io.Discard, Err: errOut, Env: env,
			LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return llm },
			Terminal:   tr, Theme: "mono", TUI: "full", Resume: true,
		})
	}()
	waitOutput(t, tr, "ARES dev", 3*time.Second)
	return tr, pw, codeCh, errOut
}

// TestFullscreenResumeFlagOpensPicker: --resume сразу открывает пикер /resume,
// ход агента при этом не запускается; выбор сессии и ввод работают как обычно.
func TestFullscreenResumeFlagOpensPicker(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	older, err := store.CreateSession("older", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	newer, err := store.CreateSession("newer", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	llmFake := &scriptLLM{}
	tr, pw, codeCh, errOut := startFullscreenResume(t, root, ws, env, llmFake)
	waitOutput(t, tr, "╭─ Sessions", 3*time.Second)
	waitOutput(t, tr, older.ID, 3*time.Second)
	waitOutput(t, tr, newer.ID, 3*time.Second)
	if n := llmFake.callCount(); n != 0 {
		t.Fatalf("LLM вызовов после открытия пикера = %d, want 0", n)
	}
	// Первая строка — «＋ New session…»; фильтр по названию оставляет newer.
	waitOutput(t, tr, "New session", 3*time.Second)
	feed(t, pw, "newer")
	waitOutput(t, tr, "1/1", 3*time.Second)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Session: newer ("+newer.ID+")", 3*time.Second)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Using session "+newer.ID, 3*time.Second)
	if n := llmFake.callCount(); n != 0 {
		t.Fatalf("LLM вызовов после выбора сессии = %d, want 0", n)
	}
	mark := outputMark(tr)
	feed(t, pw, "hello\r")
	waitOutputAfter(t, tr, mark, "reply-1", 5*time.Second)
	waitTurnDoneAfter(t, tr, mark, 1)
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
}

// TestFullscreenResumeFlagEscClosesPicker: Esc закрывает пикер, после чего
// ввод снова уходит в редактор и агенту.
func TestFullscreenResumeFlagEscClosesPicker(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	older, err := store.CreateSession("older", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	llmFake := &fakeLLM{reply: "pong"}
	tr, pw, codeCh, errOut := startFullscreenResume(t, root, ws, env, llmFake)
	waitOutput(t, tr, "╭─ Sessions", 3*time.Second)
	waitOutput(t, tr, older.ID, 3*time.Second)
	feedEsc(t, pw)
	mark := outputMark(tr)
	feed(t, pw, "hello\r")
	waitOutputAfter(t, tr, mark, "pong", 5*time.Second)
	waitTurnDoneAfter(t, tr, mark, 1)
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
	if llmFake.calls != 1 {
		t.Errorf("LLM вызовов = %d, want 1", llmFake.calls)
	}
}

// TestFullscreenResumeFlagNoSessions: без сессий --resume показывает тот же
// пустой пикер, что и /resume; приложение остаётся рабочим.
func TestFullscreenResumeFlagNoSessions(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	llmFake := &fakeLLM{reply: "pong"}
	tr, pw, codeCh, errOut := startFullscreenResume(t, root, ws, env, llmFake)
	waitOutput(t, tr, "╭─ Sessions", 3*time.Second)
	// Пустой список: в пикере только строка «＋ New session…».
	waitOutput(t, tr, "New session", 3*time.Second)
	feedEsc(t, pw)
	mark := outputMark(tr)
	feed(t, pw, "hello\r")
	waitOutputAfter(t, tr, mark, "pong", 5*time.Second)
	waitTurnDoneAfter(t, tr, mark, 1)
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
	if llmFake.calls != 1 {
		t.Errorf("LLM вызовов = %d, want 1", llmFake.calls)
	}
}

// TestLineResumeFlagPrintsSessionList: в line-режиме --resume печатает список
// сессий как /resume до первого приглашения ввода.
func TestLineResumeFlagPrintsSessionList(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	older, err := store.CreateSession("older", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	newer, err := store.CreateSession("newer", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	run := func(resume bool, input string) string {
		var out, errOut bytes.Buffer
		code := Run(Options{
			RootDir: root, Workspace: ws, In: strings.NewReader(input), Out: &out, Err: &errOut, Env: env,
			LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
			Resume:     resume,
		})
		if code != 0 {
			t.Fatalf("Run exit = %d, errOut=%s", code, errOut.String())
		}
		return out.String()
	}
	resumed := run(true, "/quit\n")
	for _, want := range []string{"Sessions (2):", older.ID + " — older", newer.ID + " — newer", "Use /sessions in the fullscreen TUI"} {
		if !strings.Contains(resumed, want) {
			t.Errorf("вывод с Resume без %q:\n%s", want, resumed)
		}
	}
	if listAt, promptAt := strings.Index(resumed, "Sessions (2):"), strings.Index(resumed, "you> "); listAt < 0 || promptAt < 0 || listAt > promptAt {
		t.Errorf("список сессий должен печататься до приглашения ввода:\n%s", resumed)
	}
	// То же самое печатает /resume, набранный в line-режиме: стартовые сессии
	// обоих запусков уже в хранилище, итого 4.
	typed := run(false, "/sessions\n/quit\n")
	for _, want := range []string{"Sessions (4):", older.ID + " — older", newer.ID + " — newer"} {
		if !strings.Contains(typed, want) {
			t.Errorf("вывод /resume без %q:\n%s", want, typed)
		}
	}
}

// TestLineResumeFlagNoSessions: без сессий --resume печатает то же, что /resume.
func TestLineResumeFlagNoSessions(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader("/quit\n"), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
		Resume:     true,
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, errOut=%s", code, errOut.String())
	}
	text := out.String()
	for _, want := range []string{"No sessions yet.", "Use /sessions in the fullscreen TUI"} {
		if !strings.Contains(text, want) {
			t.Errorf("вывод с Resume без %q:\n%s", want, text)
		}
	}
}
