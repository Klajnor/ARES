package tui

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/agent"
	"ares/internal/llm"
	"ares/internal/providers"
	"ares/internal/storage"
)

type fakeLLM struct {
	reply string
	err   error
	calls int
}

func (f *fakeLLM) Chat(_ context.Context, _ []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return &llm.ChatResponse{
		Message:      llm.Message{Role: "assistant", Content: f.reply},
		FinishReason: "stop",
		Usage:        &llm.Usage{PromptTokens: 3, CompletionTokens: 2, TotalTokens: 5},
	}, nil
}

func TestParseCommand(t *testing.T) {
	cases := []struct {
		line  string
		want  Command
		isCmd bool
	}{
		{"/quit", Command{Name: "quit"}, true},
		{"  /help  ", Command{Name: "help"}, true},
		{"/sessions abc123", Command{Name: "sessions", Arg: "abc123"}, true},
		{"/sessions   abc123  ", Command{Name: "sessions", Arg: "abc123"}, true},
		{"/knowledge go build", Command{Name: "knowledge", Arg: "go build"}, true},
		{"/NEW", Command{Name: "new"}, true},
		{"/sessions", Command{Name: "sessions"}, true},
		{"/projects", Command{Name: "projects"}, true},
		{"/", Command{Name: ""}, true},
		{"hello /quit", Command{}, false},
		{"", Command{}, false},
		{"   ", Command{}, false},
	}
	for _, tc := range cases {
		got, isCmd := ParseCommand(tc.line)
		if isCmd != tc.isCmd || got != tc.want {
			t.Errorf("ParseCommand(%q) = %+v, %v; want %+v, %v", tc.line, got, isCmd, tc.want, tc.isCmd)
		}
	}
}

func TestColorEnabled(t *testing.T) {
	if ColorEnabled(false, nil) {
		t.Error("не-TTY должен выключать цвет")
	}
	if !ColorEnabled(true, nil) {
		t.Error("TTY без NO_COLOR — цвет включён")
	}
	if ColorEnabled(true, map[string]string{"NO_COLOR": "1"}) {
		t.Error("NO_COLOR должен выключать цвет")
	}
	if !ColorEnabled(true, map[string]string{"NO_COLOR": ""}) {
		t.Error("пустой NO_COLOR не выключает цвет")
	}
}

func TestFormatEvent(t *testing.T) {
	ev := agent.AgentEvent{Type: agent.EventAssistantText, Role: agent.RoleOrchestrator, Text: "привет"}
	got := FormatEvent(ev, "en", false)
	if !strings.Contains(got, "[orchestrator]") || !strings.Contains(got, "привет") {
		t.Errorf("assistant_text = %q", got)
	}
	if strings.Contains(got, "\x1b[") {
		t.Errorf("без цвета не должно быть ANSI: %q", got)
	}
	colored := FormatEvent(ev, "en", true)
	if !strings.Contains(colored, "\x1b[") {
		t.Errorf("с цветом ожидались ANSI-коды: %q", colored)
	}

	start := FormatEvent(agent.AgentEvent{Type: agent.EventToolStart, Role: agent.RoleWorker, Name: "self_read", Arguments: map[string]any{"path": "a.go"}}, "en", false)
	if !strings.Contains(start, "[worker]") || !strings.Contains(start, "self_read") || !strings.Contains(start, "a.go") {
		t.Errorf("tool_start = %q", start)
	}
	result := FormatEvent(agent.AgentEvent{Type: agent.EventToolResult, Role: agent.RoleWorker, Result: strings.Repeat("x", 1000)}, "en", false)
	if !strings.Contains(result, "truncated") || len(result) > 700 {
		t.Errorf("tool_result не усечён: len=%d %q", len(result), result)
	}
	subStart := FormatEvent(agent.AgentEvent{Type: agent.EventSubagentStart, Role: agent.RoleOrchestrator, Agent: agent.RoleWorker, Description: "task", SessionID: "s1"}, "en", false)
	if !strings.Contains(subStart, "delegate") || !strings.Contains(subStart, "worker") || !strings.Contains(subStart, "s1") {
		t.Errorf("subagent_start = %q", subStart)
	}
	subEnd := FormatEvent(agent.AgentEvent{Type: agent.EventSubagentEnd, Role: agent.RoleOrchestrator, Agent: agent.RoleReviewer, OK: true, StopReason: agent.StopFinal, SessionID: "s2"}, "en", false)
	if !strings.Contains(subEnd, "reviewer") || !strings.Contains(subEnd, "done") {
		t.Errorf("subagent_end = %q", subEnd)
	}
	done := FormatEvent(agent.AgentEvent{Type: agent.EventDone, Role: agent.RoleWorker, Steps: 3, StopReason: agent.StopMaxSteps}, "en", false)
	if !strings.Contains(done, "step limit") || !strings.Contains(done, "3") {
		t.Errorf("done = %q", done)
	}
	errEv := FormatEvent(agent.AgentEvent{Type: agent.EventError, Role: agent.RoleWorker, Message: "boom"}, "en", false)
	if !strings.Contains(errEv, "boom") || !strings.Contains(errEv, "Error") {
		t.Errorf("error = %q", errEv)
	}
	// Потоковые дельты в line-режиме не печатаются (итог даёт assistant_text).
	if delta := FormatEvent(agent.AgentEvent{Type: agent.EventAssistantDelta, Role: agent.RoleOrchestrator, Text: "при"}, "en", false); delta != "" {
		t.Errorf("assistant_delta = %q, ожидалось пусто", delta)
	}
}

func TestFormatEventRussian(t *testing.T) {
	cases := []struct {
		name string
		ev   agent.AgentEvent
		want []string
	}{
		{"assistant", agent.AgentEvent{Type: agent.EventAssistantText, Role: agent.RoleOrchestrator, Text: "привет"}, []string{"[orchestrator]", "привет"}},
		{"tool_start", agent.AgentEvent{Type: agent.EventToolStart, Role: agent.RoleWorker, Name: "self_read", Arguments: map[string]any{"path": "a.go"}}, []string{"[worker]", "self_read", "a.go"}},
		{"tool_result", agent.AgentEvent{Type: agent.EventToolResult, Role: agent.RoleWorker, Result: strings.Repeat("x", 1000)}, []string{"[worker]", "усечено"}},
		{"subagent_start", agent.AgentEvent{Type: agent.EventSubagentStart, Role: agent.RoleOrchestrator, Agent: agent.RoleWorker, Description: "task", SessionID: "s1"}, []string{"delegate", "worker", "s1"}},
		{"subagent_done", agent.AgentEvent{Type: agent.EventSubagentEnd, Role: agent.RoleOrchestrator, Agent: agent.RoleWorker, OK: true, StopReason: agent.StopFinal, SessionID: "s2"}, []string{"готово", "сессия s2"}},
		{"subagent_limit", agent.AgentEvent{Type: agent.EventSubagentEnd, Role: agent.RoleOrchestrator, Agent: agent.RoleWorker, OK: true, StopReason: agent.StopMaxSteps, SessionID: "s2"}, []string{"лимиту шагов", "сессия s2"}},
		{"subagent_error", agent.AgentEvent{Type: agent.EventSubagentEnd, Role: agent.RoleOrchestrator, Agent: agent.RoleWorker, OK: false, SessionID: "s2"}, []string{"ошибка", "неизвестно", "сессия s2"}},
		{"done_final", agent.AgentEvent{Type: agent.EventDone, Role: agent.RoleOrchestrator, Steps: 2, StopReason: agent.StopFinal}, []string{"готово", "финальный ответ", "2"}},
		{"done_limit", agent.AgentEvent{Type: agent.EventDone, Role: agent.RoleOrchestrator, Steps: 3, StopReason: agent.StopMaxSteps}, []string{"готово", "лимит шагов", "3"}},
		{"error", agent.AgentEvent{Type: agent.EventError, Role: agent.RoleOrchestrator, Message: "boom"}, []string{"[orchestrator]", "Ошибка", "boom"}},
	}
	for _, tc := range cases {
		got := FormatEvent(tc.ev, "ru", false)
		for _, w := range tc.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: %q не содержит %q", tc.name, got, w)
			}
		}
		if strings.Contains(got, "\x1b[") {
			t.Errorf("%s: не ожидались ANSI-коды без цвета: %q", tc.name, got)
		}
	}
	if strings.Contains(FormatEvent(agent.AgentEvent{Type: agent.EventDone, Role: agent.RoleOrchestrator, Steps: 1, StopReason: agent.StopFinal}, "ru", false), "done:") {
		t.Error("done-событие в ru должно быть локализовано")
	}
}

// TestEventTextBudgetDone: EventDone/EventSubagentEnd с StopReason=budget дают локализованную
// строку лимита бюджета (не обычный финал и не сырой ключ).
func TestEventTextBudgetDone(t *testing.T) {
	doneEn := FormatEvent(agent.AgentEvent{Type: agent.EventDone, Role: agent.RoleWorker, Steps: 3, StopReason: agent.StopBudget}, "en", false)
	if !strings.Contains(doneEn, "cost budget limit") || !strings.Contains(doneEn, "3") {
		t.Errorf("done(budget, en) = %q", doneEn)
	}
	if strings.Contains(doneEn, "tui.doneBudget") || strings.Contains(doneEn, "final answer") {
		t.Errorf("done(budget, en) содержит сырой ключ или финал: %q", doneEn)
	}
	doneRu := FormatEvent(agent.AgentEvent{Type: agent.EventDone, Role: agent.RoleWorker, Steps: 3, StopReason: agent.StopBudget}, "ru", false)
	if !strings.Contains(doneRu, "лимит бюджета") || !strings.Contains(doneRu, "3") || strings.Contains(doneRu, "tui.doneBudget") {
		t.Errorf("done(budget, ru) = %q", doneRu)
	}
	subEn := FormatEvent(agent.AgentEvent{Type: agent.EventSubagentEnd, Role: agent.RoleOrchestrator, Agent: agent.RoleWorker, OK: true, StopReason: agent.StopBudget, SessionID: "s2"}, "en", false)
	if !strings.Contains(subEn, "cost budget limit") || !strings.Contains(subEn, "s2") || strings.Contains(subEn, "tui.subagentEndBudget") {
		t.Errorf("subagent_end(budget, en) = %q", subEn)
	}
}

func setupTUIEnv(t *testing.T, lang string) (root, dataDir, ws string, env map[string]string) {
	t.Helper()
	root = t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("AI_API_KEY=\nARES_LANG="+lang+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dataDir = filepath.Join(t.TempDir(), "data")
	ws = t.TempDir()
	env = map[string]string{
		"AI_API_KEY":    "",
		"ARES_DATA_DIR": dataDir,
		// ARES_HOME изолирует каталог настроек от реального ~/.ares: иначе перенос старых
		// настроек читал бы .env разработчика и писал в его домашний каталог.
		"ARES_HOME":         filepath.Join(t.TempDir(), "ares-home"),
		"ARES_LANG":         lang,
		"ARES_MODEL":        "test-model",
		"ARES_BASE_URL":     "http://127.0.0.1:1", // LLM только через LLMFactory
		"ARES_UPDATE_CHECK": "0",                  // тесты офлайн; тесты обновлений включают явно
	}
	return root, dataDir, ws, env
}

func TestTUIInputMessageAndQuit(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	var out, errOut bytes.Buffer
	llmFake := &fakeLLM{reply: "pong from assistant"}
	input := "hello world\n/project\n/knowledge\n/knowledge missing\n/sessions\n/help\n/unknown\n/quit\n"
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader(input), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return llmFake },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, errOut=%s", code, errOut.String())
	}
	if llmFake.calls != 1 {
		t.Errorf("LLM вызовов = %d, want 1", llmFake.calls)
	}
	text := out.String()
	for _, want := range []string{
		"ARES TUI", "pong from assistant", "No projects registered", "Knowledge store is empty",
		"Nothing found", "Sessions (", "Commands:", "Unknown command: /unknown", "Usage:", "Bye.",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("вывод TUI не содержит %q:\n%s", want, text)
		}
	}
	// Перенос старых настроек идёт в изолированный ARES_HOME, а не в реальный ~/.ares.
	if _, err := os.Stat(filepath.Join(env["ARES_HOME"], ".env")); err != nil {
		t.Errorf(".env должен переноситься в ARES_HOME: %v", err)
	}
	// сессия и задача созданы и связаны
	store := storage.New(dataDir)
	sessions, _ := store.ListSessions()
	if len(sessions) != 1 || sessions[0].Role != "orchestrator_smart" || sessions[0].Title != "hello world" {
		t.Fatalf("sessions = %+v", sessions)
	}
	tasks, _ := store.ListTasks()
	if len(tasks) != 1 || tasks[0].Source != "manual" || tasks[0].Description != "hello world" || len(tasks[0].Projects) != 0 {
		t.Fatalf("tasks = %+v", tasks)
	}
	if sessions[0].TaskID != tasks[0].ID || len(tasks[0].SessionIDs) != 1 || tasks[0].SessionIDs[0] != sessions[0].ID {
		t.Errorf("связь задача-сессия не установлена: session=%+v task=%+v", sessions[0], tasks[0])
	}
	msgs, _ := store.GetMessages(sessions[0].ID)
	if len(msgs) != 2 || msgs[0].Role != "user" || msgs[0].Content != "hello world" || msgs[1].Role != "assistant" || msgs[1].Content != "pong from assistant" {
		t.Errorf("messages = %+v", msgs)
	}
	usage, _ := store.GetUsage(sessions[0].ID)
	if len(usage) != 1 || usage[0].PromptTokens != 3 || usage[0].TotalTokens != 5 {
		t.Errorf("usage = %+v", usage)
	}
}

func TestTUINewSessionAndContinue(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	old, err := store.CreateSession("Old session", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	llmFake := &fakeLLM{reply: "ok"}
	var out, errOut bytes.Buffer
	input := "first message\n/sessions new\nsecond message\n/sessions " + old.ID + "\ncontinued message\n/quit\n"
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader(input), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return llmFake },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, err=%s", code, errOut.String())
	}
	if llmFake.calls != 3 {
		t.Errorf("LLM вызовов = %d, want 3", llmFake.calls)
	}
	if !strings.Contains(out.String(), "Using session "+old.ID) {
		t.Errorf("вывод без sessionLoaded: %s", out.String())
	}
	sessions, _ := store.ListSessions()
	if len(sessions) != 3 { // old + 2 новые
		t.Fatalf("sessions = %d: %+v", len(sessions), sessions)
	}
	tasks, _ := store.ListTasks()
	if len(tasks) != 3 {
		t.Fatalf("tasks = %d", len(tasks))
	}
	oldReloaded, _ := store.GetSession(old.ID)
	if oldReloaded.TaskID == "" {
		t.Error("старая сессия не связана с задачей после первого сообщения")
	}
	oldTask, _ := store.GetTask(oldReloaded.TaskID)
	if oldTask == nil || oldTask.Description != "continued message" || oldTask.Title != "continued message" {
		t.Errorf("задача старой сессии = %+v", oldTask)
	}
	msgs, _ := store.GetMessages(old.ID)
	if len(msgs) != 2 || msgs[0].Content != "continued message" {
		t.Errorf("сообщения старой сессии = %+v", msgs)
	}
}

func TestTUILLMErrorDoesNotCrash(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	llmFake := &fakeLLM{err: errors.New("llm boom")}
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader("hello\n/project\n/quit\n"), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return llmFake },
	})
	if code != 0 {
		t.Fatalf("TUI не должен падать при ошибке LLM: exit=%d", code)
	}
	combined := out.String() + errOut.String()
	if !strings.Contains(combined, "llm boom") {
		t.Errorf("нет понятного сообщения об ошибке LLM:\n%s", combined)
	}
	if !strings.Contains(out.String(), "Bye.") {
		t.Errorf("TUI не дошёл до /quit после ошибки:\n%s", out.String())
	}
}

func TestTUIEmptyDotEnvNonInteractive(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	// Изоляция от машины: без ключей провайдеров подсказка про подключение обязательна.
	t.Setenv("AI_API_KEY", "")
	t.Setenv("ARES_API_KEY", "")
	for _, preset := range providers.Presets() {
		for _, name := range preset.KeyEnvList() {
			t.Setenv(name, "")
		}
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	// ARES_HOME изолирует каталог настроек от реального ~/.ares (иначе тест зависит от машины).
	code := Run(Options{RootDir: root, In: strings.NewReader("hi\n"), Out: &out, Err: &errOut, Env: map[string]string{
		"ARES_HOME":     filepath.Join(t.TempDir(), "ares-home"),
		"ARES_DATA_DIR": filepath.Join(t.TempDir(), "data"),
	}})
	// Неинтерактивный запуск без подключённого провайдера — не ошибка: TUI печатает
	// подсказку «ares setup» в out и продолжает обычный запуск.
	if code != 0 {
		t.Fatalf("TUI не должен падать из-за отсутствия настроек: exit=%d\nstdout:\n%s\nstderr:\n%s", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "ares setup") {
		t.Errorf("в out ожидалась подсказка про подключение провайдера (ares setup):\n%s\nstderr:\n%s", out.String(), errOut.String())
	}
	if strings.Contains(out.String()+errOut.String(), "Settings are not configured") {
		t.Errorf("не должно быть старой жёсткой ошибки setup.error.dotEnvEmpty:\n%s\n%s", out.String(), errOut.String())
	}
}

func TestTUIPromptTemplatesLine(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	promptsDir := filepath.Join(env["ARES_HOME"], "prompts")
	if err := os.MkdirAll(promptsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"review.md": "---\ndescription: Review changes\nargument-hint: [scope]\n---\nReview: $1 (${2:-general})\n",
		"empty.md":  "   \n",
		"exit.md":   "EXIT_TEMPLATE_BODY\n",
	} {
		if err := os.WriteFile(filepath.Join(promptsDir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	llmFake := &fakeLLM{reply: "pong from assistant"}
	var out, errOut bytes.Buffer
	input := "/help\n/review \"API compatibility\"\n/empty\n/exit\n"
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader(input), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return llmFake },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, err=%s", code, errOut.String())
	}
	if llmFake.calls != 1 {
		t.Errorf("LLM вызовов = %d, want 1", llmFake.calls)
	}
	text := out.String()
	for _, want := range []string{"/review", "Review changes", "empty message", "pong from assistant", "Bye."} {
		if !strings.Contains(text, want) {
			t.Errorf("вывод line-TUI не содержит %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "EXIT_TEMPLATE_BODY") {
		t.Error("шаблон exit.md не должен перекрывать /exit")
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

func TestTUIPromptTemplateEmptyRussian(t *testing.T) {
	t.Setenv("ARES_LANG", "ru")
	root, _, ws, env := setupTUIEnv(t, "ru")
	promptsDir := filepath.Join(env["ARES_HOME"], "prompts")
	if err := os.MkdirAll(promptsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(promptsDir, "empty.md"), []byte("   \n"), 0o644); err != nil {
		t.Fatal(err)
	}
	llmFake := &fakeLLM{reply: "ok"}
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader("/empty\n/quit\n"), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return llmFake },
	})
	if code != 0 {
		t.Fatalf("exit=%d", code)
	}
	if llmFake.calls != 0 {
		t.Errorf("LLM вызовов = %d, want 0", llmFake.calls)
	}
	if !strings.Contains(out.String(), "шаблон раскрылся в пустое сообщение") {
		t.Errorf("нет локализованной ошибки пустого шаблона:\n%s", out.String())
	}
}

func TestTUILineCloneCompactFork(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	env["ARES_COMPACT_KEEP_TOKENS"] = "1"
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
	llmFake := &fakeLLM{reply: "compact summary"}
	var out, errOut bytes.Buffer
	input := "/sessions " + orig.ID + "\n/session clone\n/session compact\n/session fork\n/quit\n"
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader(input), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return llmFake },
	})
	if code != 0 {
		t.Fatalf("exit=%d, err=%s", code, errOut.String())
	}
	text := out.String()
	for _, want := range []string{"Cloned session", "Context compacted", "/fork is available only in the fullscreen TUI", "Bye."} {
		if !strings.Contains(text, want) {
			t.Errorf("вывод line-TUI не содержит %q:\n%s", want, text)
		}
	}
	if llmFake.calls != 1 {
		t.Errorf("LLM вызовов = %d, want 1 (только сжатие)", llmFake.calls)
	}
	sessions, _ := store.ListSessions()
	if len(sessions) != 3 { // стартовая + origin + клон
		t.Fatalf("sessions = %+v", sessions)
	}
	var clone *storage.Session
	for i := range sessions {
		if sessions[i].Title == "origin (clone)" {
			clone = &sessions[i]
		}
	}
	if clone == nil {
		t.Fatalf("клон не найден: %+v", sessions)
	}
	// Оригинал не тронут: 4 сообщения, без compaction-записей.
	origEntries, _ := store.GetEntries(orig.ID)
	if len(origEntries) != 4 {
		t.Errorf("оригинал изменён: entries = %d", len(origEntries))
	}
	for _, e := range origEntries {
		if e.Kind != "message" {
			t.Errorf("в оригинале появилась запись %q", e.Kind)
		}
	}
	// В клоне — compaction-запись и спроецированная сводка.
	cloneEntries, _ := store.GetEntries(clone.ID)
	compactions := 0
	for _, e := range cloneEntries {
		if e.Kind == "compaction" {
			compactions++
		}
	}
	if compactions != 1 {
		t.Errorf("compaction-записей в клоне = %d, want 1 (%+v)", compactions, cloneEntries)
	}
	cloneMsgs, _ := store.GetMessages(clone.ID)
	if len(cloneMsgs) == 0 || !strings.HasPrefix(cloneMsgs[0].Content, storage.CompactionSummaryPrefix+"compact summary") {
		t.Errorf("в клоне нет сводки сжатия: %+v", cloneMsgs)
	}
}

func TestTUILineCompactErrors(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	env["ARES_COMPACT_KEEP_TOKENS"] = "1"
	store := storage.New(dataDir)
	short, err := store.CreateSession("short", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AddMessage(short.ID, llm.Message{Role: "user", Content: "only one"}); err != nil {
		t.Fatal(err)
	}
	llmFake := &fakeLLM{reply: "summary"}
	var out, errOut bytes.Buffer
	input := "/session compact\n/sessions " + short.ID + "\n/session compact\n/quit\n"
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader(input), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return llmFake },
	})
	if code != 0 {
		t.Fatalf("exit=%d, err=%s", code, errOut.String())
	}
	text := out.String()
	// Стартовая сессия активна и пуста, short слишком коротка: обе ошибки сжатия показаны.
	if strings.Count(text, "Error:") < 2 || !strings.Contains(text, "Bye.") {
		t.Errorf("ошибки сжатия не показаны или TUI упал:\n%s", text)
	}
	if llmFake.calls != 0 {
		t.Errorf("LLM вызовов = %d, want 0", llmFake.calls)
	}
}

func TestTUILocalizationRussian(t *testing.T) {
	t.Setenv("ARES_LANG", "ru")
	root, _, ws, env := setupTUIEnv(t, "ru")
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader("/help\n/quit\n"), Out: &out, Err: &errOut, Env: env,
	})
	if code != 0 {
		t.Fatalf("exit=%d", code)
	}
	text := out.String()
	if !strings.Contains(text, "АРЭС TUI") || !strings.Contains(text, "Команды:") || !strings.Contains(text, "вы>") {
		t.Errorf("TUI не на русском:\n%s", text)
	}
}
