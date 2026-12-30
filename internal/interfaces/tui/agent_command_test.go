package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ares/internal/agent"
	"ares/internal/i18n"
	"ares/internal/llm"
	"ares/internal/storage"
	"ares/internal/term"
)

type agentCaptureLLM struct {
	mu   sync.Mutex
	msgs [][]llm.Message
}

func (c *agentCaptureLLM) Chat(_ context.Context, msgs []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	c.mu.Lock()
	c.msgs = append(c.msgs, append([]llm.Message(nil), msgs...))
	c.mu.Unlock()
	return &llm.ChatResponse{
		Message:      llm.Message{Role: "assistant", Content: "ok"},
		FinishReason: "stop",
		Usage:        &llm.Usage{PromptTokens: 1, CompletionTokens: 1, TotalTokens: 2},
	}, nil
}

func (c *agentCaptureLLM) firstSystem() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.msgs) == 0 || len(c.msgs[0]) == 0 {
		return ""
	}
	return c.msgs[0][0].Content
}

func agentDialogItems(t *testing.T, a *fsApp) []selectItem {
	t.Helper()
	d := openSelectDialog(t, a)
	if d.Title() != "Agent" {
		t.Fatalf("agent dialog title = %q", d.Title())
	}
	return d.items
}

func itemLabels(items []selectItem) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, it.Label)
	}
	return out
}

// TestFullscreenAgentDialog: /agent открывает диалог основных агентов с
// маркером текущего, выбор переключает Session.Role и сохраняет в хранилище;
// следующий ход идёт под новым агентом (build).
func TestFullscreenAgentDialog(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	t.Setenv("ARES_AGENTS_FILE", "")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	for _, k := range menuEnvKeys {
		t.Setenv(k, env[k])
	}
	llmCap := &agentCaptureLLM{}
	a := newTestFSApp(t, root, ws, env, llmCap)
	store := storage.New(dataDir)
	s, err := store.CreateSession("work", a.rt.Primary, "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &s

	a.runCommand(Command{Name: "agent"})
	items := agentDialogItems(t, a)
	labels := itemLabels(items)
	wantPrimary := []string{"orchestrator_smart", "orchestrator", "build", "plan"}
	for _, name := range wantPrimary {
		found := false
		for _, it := range items {
			if it.Value == "agent:"+name {
				found = true
				wantLabel := name
				if name == a.rt.Primary {
					wantLabel = "✓ " + name
				}
				if it.Label != wantLabel {
					t.Errorf("item %s label = %q, want %q", name, it.Label, wantLabel)
				}
				if !strings.Contains(it.Desc, "/") {
					t.Errorf("item %s desc missing model/effort summary: %q", name, it.Desc)
				}
			}
		}
		if !found {
			t.Errorf("primary agent %s missing from dialog: %v", name, labels)
		}
	}
	for _, v := range []string{"settings", ""} {
		found := false
		for _, it := range items {
			if it.Value == v {
				found = true
			}
		}
		if !found {
			t.Errorf("agent dialog missing item value %q: %v", v, labels)
		}
	}
	// Текущий агент отмечен ✓.
	curFound := false
	for _, l := range labels {
		if l == "✓ "+a.rt.Primary {
			curFound = true
		}
	}
	if !curFound {
		t.Errorf("no current marker in %v", labels)
	}

	pickValue(t, a, "agent:build")
	if a.dlg != nil {
		t.Fatalf("после выбора агента диалог не закрыт: %T", a.dlg)
	}
	if a.current == nil || a.current.Role != "build" {
		t.Fatalf("current role after switch = %+v", a.current)
	}
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Session agent: build" {
		t.Errorf("switch block = %v %q", kind, text)
	}
	if stored, _ := store.GetSession(s.ID); stored == nil || stored.Role != "build" {
		t.Errorf("stored session role = %+v", stored)
	}

	// Следующий ход выполняется под ролью build (системный промпт build).
	a.ed.SetText("hello")
	a.submit()
	res := awaitTurnDone(t, a)
	a.finishTurn(res)
	if sys := llmCap.firstSystem(); !strings.Contains(sys, "Your role is build,") {
		t.Errorf("next turn system prompt is not build:\n%s", sys)
	}
}

// TestFullscreenAgentShiftTab: Shift+Tab (CSI Z и modifyOtherKeys) открывает
// тот же диалог Agent; Esc закрывает.
func TestFullscreenAgentShiftTab(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	t.Setenv("ARES_AGENTS_FILE", "")
	root, _, ws, env := setupTUIEnv(t, "en")
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 120, 30, &fakeLLM{reply: "x"})

	feed(t, pw, "\x1b[Z")
	waitOutput(t, tr, "╭─ Agent", 3*time.Second)
	waitOutput(t, tr, "✓ ", 3*time.Second)
	feedEsc(t, pw)

	mark := len(tr.out.String())
	feed(t, pw, "\x1b[27;2;9~")
	waitUntil(t, "второй диалог Agent по Shift+Tab", 3*time.Second, func() bool {
		out := tr.out.String()
		return len(out) > mark && strings.Contains(out[mark:], "╭─ Agent")
	})
	feedEsc(t, pw)
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
}

// TestAgentBusyAndErrors: во время хода /agent и Shift+Tab не переключают и
// не открывают диалог (busy, ввод сохранён); неверные агенты дают ошибки.
func TestAgentBusyAndErrors(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	t.Setenv("ARES_AGENTS_FILE", "")
	a, _ := newMenuApp(t)
	s, err := a.rt.Storage.CreateSession("busy", a.rt.Primary, "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &s
	a.running = true
	a.ed.SetText("draft text")
	a.cmdAgent("")
	if a.dlg != nil {
		t.Errorf("running /agent opened dialog: %T", a.dlg)
	}
	if a.status != i18n.T("en", "tui.fs.busy") {
		t.Errorf("busy status = %q", a.status)
	}
	if a.ed.Text() != "draft text" {
		t.Errorf("editor changed: %q", a.ed.Text())
	}
	a.cmdAgent("build")
	a.handleKey(term.Key{Kind: term.KeyTab, Shift: true})
	if a.dlg != nil || a.current.Role != a.rt.Primary {
		t.Errorf("running switch changed state: dlg=%T role=%q", a.dlg, a.current.Role)
	}
	if a.ed.Text() != "draft text" {
		t.Errorf("editor changed after Shift+Tab: %q", a.ed.Text())
	}
	a.running = false

	a.cmdAgent("bogus")
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "not found") || !strings.Contains(text, "build") {
		t.Errorf("/agent bogus = %v %q", kind, text)
	}
	a.cmdAgent("worker")
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "cannot run a session") {
		t.Errorf("/agent worker = %v %q", kind, text)
	}
	if a.current.Role != a.rt.Primary {
		t.Errorf("invalid switch changed role: %q", a.current.Role)
	}

	// /agent list — info-диалог со списком и маркером текущего.
	a.cmdAgent("list")
	info, ok := a.dlg.(*infoDialog)
	if !ok || info.Title() != "Agent" {
		t.Fatalf("/agent list: ожидался info-диалог, получили %T", a.dlg)
	}
	for _, want := range []string{"Agents (4):", "* " + a.rt.Primary, "build", "plan"} {
		if !strings.Contains(info.content, want) {
			t.Errorf("/agent list missing %q:\n%s", want, info.content)
		}
	}
	a.handleKey(kKind(term.KeyEsc))

	// /agent build аргументом.
	a.runCommand(Command{Name: "agent", Arg: "build"})
	if a.current.Role != "build" {
		t.Errorf("/agent build role = %q", a.current.Role)
	}
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Session agent: build" {
		t.Errorf("/agent build block = %v %q", kind, text)
	}
}

func readAgentEntry(t *testing.T, path, id string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read agents.json: %v", err)
	}
	var root struct {
		Agents map[string]map[string]any `json:"agents"`
	}
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatalf("agents.json invalid: %v\n%s", err, data)
	}
	return root.Agents[id]
}

// TestAgentSettingsModelEffort: /agent → Agent settings… → worker → модель
// пресета → high → agents.json и runtime roles обновлены; Reset убирает
// model/thinking; Esc отменяет без записи; inherit сбрасывает модель.
func TestAgentSettingsModelEffort(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	t.Setenv("ARES_AGENTS_FILE", "")
	a, env := newMenuApp(t)
	if _, err := a.rt.SaveProviderKey("openai", "", "sk-agent-openai-1234"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(env["ARES_HOME"], "agents.json")

	a.runCommand(Command{Name: "agent"})
	pickValue(t, a, "settings")
	if d := openSelectDialog(t, a); d.Title() != "Agent settings" {
		t.Fatalf("settings list title = %q", d.Title())
	}
	// Все настроенные агенты (включая subagent/hidden-порядок) в списке.
	for _, name := range []string{"orchestrator_smart", "orchestrator", "build", "plan", "worker", "reviewer", "worker-very-smart", "explore"} {
		it := selectItemByValue(t, a, "agent:"+name)
		if it.Label != name {
			t.Errorf("settings item %s label = %q", name, it.Label)
		}
	}
	if it := selectItemByValue(t, a, "agent:worker"); !strings.Contains(it.Desc, "subagent") || !strings.Contains(it.Desc, "/") {
		t.Errorf("worker settings desc = %q", it.Desc)
	}
	pickValue(t, a, "agent:worker")
	if d := openSelectDialog(t, a); d.Title() != "Agent: worker" {
		t.Fatalf("actions title = %q", d.Title())
	}
	selectItemByValue(t, a, "model")
	selectItemByValue(t, a, "system")
	selectItemByValue(t, a, "reset")
	selectItemByValue(t, a, "back")

	// Esc в пикере модели — без записи.
	pickValue(t, a, "model")
	if d := openSelectDialog(t, a); d.Title() != "Model: worker" {
		t.Fatalf("model picker title = %q", d.Title())
	}
	if it := selectItemByValue(t, a, "inherit"); it.Label != "Default (inherit)" {
		t.Errorf("inherit item = %+v", it)
	}
	a.handleKey(kKind(term.KeyEsc))
	if d := openSelectDialog(t, a); d.Title() != "Agent: worker" {
		t.Fatalf("Esc в модели: ожидались actions, получено %q", d.Title())
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("Esc в модели создал agents.json: %v", err)
	}

	// Выбор модели → отмена на шаге effort — без записи.
	pickValue(t, a, "model")
	pickValue(t, a, "preset/openai/gpt-4o-mini")
	if d := openSelectDialog(t, a); d.Title() != "Reasoning effort" {
		t.Fatalf("effort picker title = %q", d.Title())
	}
	for _, v := range []string{"default", "minimal", "low", "medium", "high", "xhigh", "max"} {
		selectItemByValue(t, a, v)
	}
	if it := selectItemByValue(t, a, "default"); !strings.Contains(it.Desc, "current") {
		t.Errorf("default effort current marker = %q", it.Desc)
	}
	a.handleKey(kKind(term.KeyEsc))
	if d := openSelectDialog(t, a); d.Title() != "Agent: worker" {
		t.Fatalf("Esc в effort: ожидались actions, получено %q", d.Title())
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("Esc в effort создал agents.json: %v", err)
	}

	// Сохранение: openai/gpt-4o-mini + high.
	pickValue(t, a, "model")
	pickValue(t, a, "preset/openai/gpt-4o-mini")
	pickValue(t, a, "high")
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Agent worker saved: openai/gpt-4o-mini · high" {
		t.Errorf("saved status = %v %q", kind, text)
	}
	if d := openSelectDialog(t, a); d.Title() != "Agent: worker" {
		t.Fatalf("после сохранения ожидались actions, получено %q", d.Title())
	}
	entry := readAgentEntry(t, path, "worker")
	if entry["model"] != "openai/gpt-4o-mini" || entry["thinking"] != "high" {
		t.Errorf("agents.json worker = %v", entry)
	}
	rc := a.rt.Roles.Role("worker")
	if rc == nil || rc.Provider != "openai" || rc.Model != "gpt-4o-mini" || rc.ReasoningEffort != "high" {
		t.Errorf("runtime worker after save = %+v", rc)
	}

	// Повторное открытие agent dialog показывает обновлённую сводку (модель/effort).
	pickValue(t, a, "back")
	if d := openSelectDialog(t, a); d.Title() != "Agent settings" {
		t.Fatalf("Back из actions: ожидался список, получено %q", d.Title())
	}
	if it := selectItemByValue(t, a, "agent:worker"); !strings.Contains(it.Desc, "gpt-4o-mini") || !strings.Contains(it.Desc, "high") {
		t.Errorf("worker settings desc after reopen missing model/effort: %q", it.Desc)
	}
	pickValue(t, a, "back")
	if d := openSelectDialog(t, a); d.Title() != "Agent" {
		t.Fatalf("Back из settings: ожидался Agent, получено %q", d.Title())
	}
	a.handleKey(kKind(term.KeyEsc))
}

// TestAgentSettingsResetAndInherit: Reset и Default (inherit) удаляют
// model/thinking; Esc в model picker не пишет.
func TestAgentSettingsResetAndInherit(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	t.Setenv("ARES_AGENTS_FILE", "")
	a, env := newMenuApp(t)
	if _, err := a.rt.SaveProviderKey("openai", "", "sk-agent-openai-5678"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(env["ARES_HOME"], "agents.json")

	openWorkerActions := func() {
		a.runCommand(Command{Name: "agent"})
		pickValue(t, a, "settings")
		pickValue(t, a, "agent:worker")
		if d := openSelectDialog(t, a); d.Title() != "Agent: worker" {
			t.Fatalf("actions title = %q", d.Title())
		}
	}

	// Модель + effort, затем Reset.
	openWorkerActions()
	pickValue(t, a, "model")
	pickValue(t, a, "preset/openai/gpt-4o-mini")
	pickValue(t, a, "high")
	pickValue(t, a, "reset")
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Agent worker: model reset to default" {
		t.Errorf("reset status = %v %q", kind, text)
	}
	entry := readAgentEntry(t, path, "worker")
	if _, ok := entry["model"]; ok {
		t.Errorf("reset left model: %v", entry)
	}
	if _, ok := entry["thinking"]; ok {
		t.Errorf("reset left thinking: %v", entry)
	}
	if rc := a.rt.Roles.Role("worker"); rc == nil || rc.Model == "gpt-4o-mini" || rc.ReasoningEffort != "" {
		t.Errorf("runtime worker after reset = %+v", rc)
	}

	// Снова задать, затем выбрать Default (inherit) в пикере модели.
	pickValue(t, a, "model")
	pickValue(t, a, "preset/openai/gpt-4o-mini")
	pickValue(t, a, "medium")
	pickValue(t, a, "model")
	pickValue(t, a, "inherit")
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Agent worker: model reset to default" {
		t.Errorf("inherit status = %v %q", kind, text)
	}
	entry = readAgentEntry(t, path, "worker")
	if _, ok := entry["model"]; ok {
		t.Errorf("inherit left model: %v", entry)
	}
	if _, ok := entry["thinking"]; ok {
		t.Errorf("inherit left thinking: %v", entry)
	}
}

// TestAgentSaveRollbackOnReloadFailure: если перезагрузка ролей после записи
// agents.json не удалась, файл откатывается к исходному содержимому, а роли
// рантайма не меняются.
func TestAgentSaveRollbackOnReloadFailure(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	t.Setenv("ARES_AGENTS_FILE", "")
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "agents.json")
	original := []byte("{\"agents\": {\"worker\": {\"description\": \"keep\"}}}\n")
	if err := os.WriteFile(path, original, 0o644); err != nil {
		t.Fatal(err)
	}
	// Битый legacy roles.json ломает roles.Load при перезагрузке.
	if err := os.WriteFile(filepath.Join(dir, "roles.json"), []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := *a.rt.Roles.Role("worker")
	a.saveAgentModel("worker", "openai/gpt-4o-mini", "high")
	if kind, text := lastBlockText(a); kind != blockError || text == "" {
		t.Errorf("reload failure block = %v %q", kind, text)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(original) {
		t.Errorf("agents.json not rolled back:\n%s", data)
	}
	after := *a.rt.Roles.Role("worker")
	if after.Model != before.Model || after.ReasoningEffort != before.ReasoningEffort || after.Provider != before.Provider {
		t.Errorf("runtime roles changed after failed reload: %+v -> %+v", before, after)
	}
}

// TestAgentSaveRollbackLostSessionRole: единственный источник кастомного
// primary-агента — legacy roles.json; создание agents.json убирает его, поэтому
// сохранение откатывается, ошибка локализована, статус успеха не ставится.
func TestAgentSaveRollbackLostSessionRole(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	t.Setenv("ARES_AGENTS_FILE", "")
	root, _, ws, env := setupTUIEnv(t, "en")
	for _, k := range menuEnvKeys {
		t.Setenv(k, env[k])
	}
	dir := env["ARES_HOME"]
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	rolesJSON := `{"roles":{"mycode":{"description":"Custom legacy primary","system_prompt":"You are mycode.","tools":["*"],"model":"deepseek-chat"}}}`
	if err := os.WriteFile(filepath.Join(dir, "roles.json"), []byte(rolesJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	if !a.rt.Roles.IsPrimaryRole("mycode") {
		t.Fatalf("precondition: legacy roles.json custom primary not loaded: %+v", a.rt.Roles.Order)
	}
	s, err := a.rt.Storage.CreateSession("legacy-custom", "mycode", "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &s

	a.saveAgentModel("worker", "openai/gpt-4o-mini", "high")
	kind, text := lastBlockText(a)
	if kind != blockError || !strings.Contains(text, "mycode") || !strings.Contains(text, "no longer available") {
		t.Errorf("lost role error = %v %q", kind, text)
	}
	if strings.Contains(a.status, "saved") {
		t.Errorf("success status set after rollback: %q", a.status)
	}
	if _, err := os.Stat(filepath.Join(dir, "agents.json")); !os.IsNotExist(err) {
		t.Errorf("agents.json created and not removed on rollback: %v", err)
	}
	if !a.rt.Roles.IsPrimaryRole("mycode") {
		t.Errorf("custom primary role not restored after rollback: %+v", a.rt.Roles.Order)
	}
}

// TestAgentBackupReadErrorAborts: если agents.json не читается (например, это
// каталог), сохранение прерывается до записи, каталог не удаляется.
func TestAgentBackupReadErrorAborts(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	t.Setenv("ARES_AGENTS_FILE", "")
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	agentsDir := filepath.Join(dir, "agents.json")
	if err := os.MkdirAll(agentsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	a.saveAgentModel("worker", "openai/gpt-4o-mini", "high")
	if kind, text := lastBlockText(a); kind != blockError || text == "" {
		t.Errorf("backup read error block = %v %q", kind, text)
	}
	if info, err := os.Stat(agentsDir); err != nil || !info.IsDir() {
		t.Errorf("agents.json directory was removed/replaced: %v", err)
	}
}

// TestAgentRussianAndLineMode: RU локализация диалога/статуса, line-режим
// /agent (list/switch/errors).
func TestAgentRussianAndLineMode(t *testing.T) {
	t.Setenv("ARES_LANG", "ru")
	t.Setenv("ARES_AGENTS_FILE", "")
	root, dataDir, ws, env := setupTUIEnv(t, "ru")
	for _, k := range menuEnvKeys {
		t.Setenv(k, env[k])
	}
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	a.lang = "ru"
	a.tr = func(key string, args ...any) string { return i18n.T("ru", key, args...) }
	s, err := a.rt.Storage.CreateSession("ru", a.rt.Primary, "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &s
	a.runCommand(Command{Name: "agent"})
	if d := openSelectDialog(t, a); d.Title() != "Агент" {
		t.Fatalf("RU dialog title = %q", d.Title())
	}
	pickValue(t, a, "agent:build")
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Агент сессии: build" {
		t.Errorf("RU switched block = %v %q", kind, text)
	}

	// Line-режим: list/switch/ошибки.
	t.Setenv("ARES_LANG", "en")
	root2, dataDir2, ws2, env2 := setupTUIEnv(t, "en")
	input := strings.Join([]string{
		"/agent",
		"/agent list",
		"/agent build",
		"/agent worker",
		"/agent bogus",
		"/quit",
	}, "\n") + "\n"
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root2, Workspace: ws2, In: strings.NewReader(input), Out: &out, Err: &errOut, Env: env2,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, err=%s", code, errOut.String())
	}
	text := out.String()
	for _, want := range []string{
		"Agents (4):",
		"* orchestrator_smart — ",
		"build — ",
		"usage: /agent [list | <name>]",
		"Session agent: build",
		`Agent "worker" cannot run a session (primary agents: orchestrator_smart, orchestrator, build, plan)`,
		`Agent "bogus" not found (primary agents: orchestrator_smart, orchestrator, build, plan)`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("line /agent output missing %q:\n%s", want, text)
		}
	}
	sessions, _ := storage.New(dataDir2).ListSessions()
	if len(sessions) != 1 || sessions[0].Role != "build" {
		t.Errorf("line session role = %+v", sessions)
	}
	_ = dataDir
}
