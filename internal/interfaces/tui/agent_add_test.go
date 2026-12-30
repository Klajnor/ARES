package tui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/roles"
	"ares/internal/term"
)

// openAddAgentWizard открывает /agent → Agent settings… → «+ Add agent…».
func openAddAgentWizard(t *testing.T, a *fsApp) *inputDialog {
	t.Helper()
	a.runCommand(Command{Name: "agent"})
	pickValue(t, a, "settings")
	pickValue(t, a, "add")
	return openInputDialog(t, a)
}

// submitTypedInput очищает поле ввода, печатает value и жмёт Enter.
func submitTypedInput(t *testing.T, a *fsApp, value string) {
	t.Helper()
	in := openInputDialog(t, a)
	in.HandleKey(kKind(term.KeyCtrlU))
	if value != "" {
		typeKeys(in, value)
	}
	a.handleKey(kKind(term.KeyEnter))
}

// dialogValues возвращает значения элементов открытого select-диалога.
func dialogValues(t *testing.T, a *fsApp) []string {
	t.Helper()
	d := openSelectDialog(t, a)
	out := make([]string, 0, len(d.items))
	for _, it := range d.items {
		out = append(out, it.Value)
	}
	return out
}

// TestAddAgentWizardPrimaryFullFlow: полный мастер для primary-агента: валидация id
// (ошибки и сохранение введённого значения), описание, режим, модель из connected+visible,
// системный промпт через внешний редактор, пресет tools «как worker», can_delegate,
// подтверждение и сохранение; новый агент сразу в списке /agent и в runtime-ролях.
func TestAddAgentWizardPrimaryFullFlow(t *testing.T) {
	t.Setenv("ARES_AGENTS_FILE", "")
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	if _, err := a.rt.SaveProviderKey("deepseek", "", "sk-add-deep-1111"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "agents.json")

	a.runCommand(Command{Name: "agent"})
	pickValue(t, a, "settings")
	d := openSelectDialog(t, a)
	if d.Title() != "Agent settings" {
		t.Fatalf("settings list title = %q", d.Title())
	}
	if len(d.items) < 2 {
		t.Fatalf("settings list too short: %v", dialogValues(t, a))
	}
	if d.items[len(d.items)-1].Value != "back" || d.items[len(d.items)-2].Value != "add" {
		t.Errorf("add item must be last before back: %v", dialogValues(t, a))
	}
	addItem := selectItemByValue(t, a, "add")
	if addItem.Label != "+ Add agent…" || strings.TrimSpace(addItem.Desc) == "" {
		t.Errorf("add item = %+v", addItem)
	}

	pickValue(t, a, "add")
	in := openInputDialog(t, a)
	if in.Title() != "New agent: id" {
		t.Fatalf("id dialog title = %q", in.Title())
	}
	typeKeys(in, "bad id")
	a.handleKey(kKind(term.KeyEnter))
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "invalid agent name") {
		t.Errorf("bad id error = %v %q", kind, text)
	}
	in = openInputDialog(t, a)
	if in.Title() != "New agent: id" || in.Value() != "bad id" {
		t.Errorf("id prefill after error = %q (%q)", in.Title(), in.Value())
	}
	in.HandleKey(kKind(term.KeyCtrlU))
	typeKeys(in, "worker")
	a.handleKey(kKind(term.KeyEnter))
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "built-in") {
		t.Errorf("builtin id error = %v %q", kind, text)
	}
	openInputDialog(t, a)
	submitTypedInput(t, a, "my-agent")
	in = openInputDialog(t, a)
	if in.Title() != "New agent: description" {
		t.Fatalf("description dialog title = %q", in.Title())
	}
	typeKeys(in, "My custom agent")
	a.handleKey(kKind(term.KeyEnter))

	d = openSelectDialog(t, a)
	if d.Title() != "New agent: mode" {
		t.Fatalf("mode dialog title = %q", d.Title())
	}
	for _, v := range []string{"primary", "subagent", "all", "back"} {
		selectItemByValue(t, a, v)
	}
	if it := selectItemByValue(t, a, "primary"); !strings.Contains(it.Desc, "current") {
		t.Errorf("primary mode current mark missing: %q", it.Desc)
	}
	pickValue(t, a, "primary")

	d = openSelectDialog(t, a)
	if d.Title() != "New agent: model" {
		t.Fatalf("model dialog title = %q", d.Title())
	}
	values := dialogValues(t, a)
	if len(values) < 3 || values[0] != "inherit" {
		t.Errorf("model items = %v", values)
	}
	selectItemByValue(t, a, "preset/deepseek/deepseek-flash")
	selectItemByValue(t, a, "preset/deepseek/deepseek-v4-pro")
	for _, v := range values {
		if strings.HasPrefix(v, "preset/openai/") {
			t.Errorf("unconnected provider model offered: %q", v)
		}
	}
	pickValue(t, a, "preset/deepseek/deepseek-v4-pro")

	d = openSelectDialog(t, a)
	if d.Title() != "New agent: system prompt" {
		t.Fatalf("system dialog title = %q", d.Title())
	}
	if it := selectItemByValue(t, a, "edit"); it.Desc != "(not set)" {
		t.Errorf("system edit desc = %q", it.Desc)
	}
	selectItemByValue(t, a, "back")
	if len(d.bodyLines) == 0 {
		t.Errorf("system hint bodyLines empty")
	}
	var gotInitial string
	a.externalEditor = func(initial string) (string, error) {
		gotInitial = initial
		return "You are my-agent.\r\nBe brief.", nil
	}
	pickValue(t, a, "edit")
	if gotInitial != "" {
		t.Errorf("editor initial = %q, want empty", gotInitial)
	}

	d = openSelectDialog(t, a)
	if d.Title() != "New agent: tools" {
		t.Fatalf("tools dialog title = %q", d.Title())
	}
	for _, v := range []string{"preset:worker", "preset:reviewer", "preset:explore", "preset:all", "custom", "back"} {
		selectItemByValue(t, a, v)
	}
	pickValue(t, a, "preset:worker")

	d = openSelectDialog(t, a)
	if d.Title() != "New agent: delegation" {
		t.Fatalf("delegate dialog title = %q", d.Title())
	}
	for _, v := range []string{"no", "yes", "back"} {
		selectItemByValue(t, a, v)
	}
	pickValue(t, a, "no")

	d = openSelectDialog(t, a)
	if d.Title() != "New agent: my-agent" {
		t.Fatalf("confirm dialog title = %q", d.Title())
	}
	body := strings.Join(d.bodyLines, "\n")
	for _, want := range []string{"id: my-agent", "mode: primary", "model: deepseek/deepseek-v4-pro", "can delegate: no"} {
		if !strings.Contains(body, want) {
			t.Errorf("confirm summary missing %q:\n%s", want, body)
		}
	}
	selectItemByValue(t, a, "back")
	selectItemByValue(t, a, "save")
	pickValue(t, a, "save")

	if kind, text := lastBlockText(a); kind != blockPlain || text != "Agent my-agent created" {
		t.Errorf("created block = %v %q", kind, text)
	}
	d = openSelectDialog(t, a)
	if d.Title() != "Agent settings" {
		t.Fatalf("after save dialog = %q", d.Title())
	}
	selectItemByValue(t, a, "agent:my-agent")

	entry := readAgentEntry(t, path, "my-agent")
	if entry["mode"] != "primary" || entry["description"] != "My custom agent" || entry["model"] != "deepseek/deepseek-v4-pro" {
		t.Errorf("agents.json entry = %v", entry)
	}
	if entry["system"] != "You are my-agent.\nBe brief." {
		t.Errorf("agents.json system = %q", entry["system"])
	}
	if _, ok := entry["can_delegate"]; ok {
		t.Errorf("can_delegate must be absent when false: %v", entry)
	}
	toolsRaw, ok := entry["tools"].([]any)
	if !ok {
		t.Fatalf("tools is not an array: %v", entry["tools"])
	}
	hasEdit, hasShell := false, false
	for _, tl := range toolsRaw {
		if tl == "edit" {
			hasEdit = true
		}
		if tl == "shell_exec" {
			hasShell = true
		}
	}
	if !hasEdit || !hasShell {
		t.Errorf("worker preset tools missing edit/shell_exec: %v", toolsRaw)
	}

	rc := a.rt.Roles.Role("my-agent")
	if rc == nil {
		t.Fatalf("runtime role my-agent missing: %v", a.rt.Roles.Order)
	}
	if rc.Mode != roles.ModePrimary || rc.Builtin || rc.Model != "deepseek-v4-pro" || rc.SystemPrompt != "You are my-agent.\nBe brief." || rc.ReasoningEffort != "" {
		t.Errorf("runtime my-agent = %+v", rc)
	}
	if !a.rt.Roles.IsPrimaryRole("my-agent") {
		t.Error("IsPrimaryRole(my-agent) = false")
	}
	found := false
	for _, p := range a.rt.Roles.PrimaryAgents() {
		if p.Name == "my-agent" {
			found = true
		}
	}
	if !found {
		t.Errorf("PrimaryAgents missing my-agent: %v", a.rt.Roles.Order)
	}

	a.cmdAgent("")
	items := agentDialogItems(t, a)
	if _, ok := findSelectItem(items, "agent:my-agent"); !ok {
		t.Errorf("/agent dialog missing my-agent")
	}
	a.handleKey(kKind(term.KeyEsc))
}

// TestAddAgentWizardSubagentManualTools: мастер для subagent без подключённых провайдеров
// (в пикере модели только inherit + back), пустое описание, ручной выбор tools
// ([ ]/[x], «done» без выбора — ошибка), делегирование не спрашивается, сохранение.
func TestAddAgentWizardSubagentManualTools(t *testing.T) {
	t.Setenv("ARES_AGENTS_FILE", "")
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	path := filepath.Join(dir, "agents.json")

	openAddAgentWizard(t, a)
	submitTypedInput(t, a, "helper")
	if d := openInputDialog(t, a); d.Title() != "New agent: description" {
		t.Fatalf("description dialog = %q", d.Title())
	}
	uiAcceptInput(t, a) // пустое описание допустимо
	d := openSelectDialog(t, a)
	if d.Title() != "New agent: mode" {
		t.Fatalf("mode dialog = %q", d.Title())
	}
	pickValue(t, a, "subagent")

	d = openSelectDialog(t, a)
	if d.Title() != "New agent: model" {
		t.Fatalf("model dialog = %q", d.Title())
	}
	if got := dialogValues(t, a); strings.Join(got, ",") != "inherit,back" {
		t.Errorf("model items without connected providers = %v, want [inherit back]", got)
	}
	pickValue(t, a, "inherit")

	if d := openSelectDialog(t, a); d.Title() != "New agent: system prompt" {
		t.Fatalf("system dialog = %q", d.Title())
	}
	a.externalEditor = func(string) (string, error) { return "You are helper.", nil }
	pickValue(t, a, "edit")

	d = openSelectDialog(t, a)
	if d.Title() != "New agent: tools" {
		t.Fatalf("tools dialog = %q", d.Title())
	}
	pickValue(t, a, "custom")

	d = openSelectDialog(t, a)
	if d.Title() != "Tools: helper" {
		t.Fatalf("tools picker title = %q", d.Title())
	}
	if it := selectItemByValue(t, a, "tool:grep"); it.Label != "[ ] grep" {
		t.Errorf("grep label = %q", it.Label)
	}
	if it := selectItemByValue(t, a, "tool:glob"); it.Label != "[ ] glob" {
		t.Errorf("glob label = %q", it.Label)
	}
	selectItemByValue(t, a, "done")
	selectItemByValue(t, a, "back")

	pickValue(t, a, "done")
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "select at least one tool") {
		t.Errorf("empty tools error = %v %q", kind, text)
	}
	d = openSelectDialog(t, a)
	if d.Title() != "Tools: helper" {
		t.Fatalf("picker after error = %q", d.Title())
	}

	pickValue(t, a, "tool:grep")
	if it := selectItemByValue(t, a, "tool:grep"); it.Label != "[x] grep" {
		t.Errorf("grep label after toggle = %q", it.Label)
	}
	pickValue(t, a, "tool:glob")
	if it := selectItemByValue(t, a, "tool:glob"); it.Label != "[x] glob" {
		t.Errorf("glob label after toggle = %q", it.Label)
	}
	pickValue(t, a, "done")

	d = openSelectDialog(t, a)
	if d.Title() != "New agent: helper" {
		t.Fatalf("confirm dialog (subagent skips delegation) = %q", d.Title())
	}
	body := strings.Join(d.bodyLines, "\n")
	for _, want := range []string{"mode: subagent", "can delegate: no", "model: Default (inherit)"} {
		if !strings.Contains(body, want) {
			t.Errorf("confirm summary missing %q:\n%s", want, body)
		}
	}
	pickValue(t, a, "save")
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Agent helper created" {
		t.Errorf("created block = %v %q", kind, text)
	}

	entry := readAgentEntry(t, path, "helper")
	if entry["mode"] != "subagent" || entry["system"] != "You are helper." {
		t.Errorf("agents.json helper = %v", entry)
	}
	if _, ok := entry["model"]; ok {
		t.Errorf("model must be absent when inherited: %v", entry)
	}
	if _, ok := entry["can_delegate"]; ok {
		t.Errorf("can_delegate must be absent for subagent: %v", entry)
	}
	toolsRaw, _ := entry["tools"].([]any)
	if len(toolsRaw) != 2 || toolsRaw[0] != "glob" || toolsRaw[1] != "grep" {
		t.Errorf("helper tools = %v, want [glob grep]", entry["tools"])
	}

	rc := a.rt.Roles.Role("helper")
	if rc == nil || rc.Mode != roles.ModeSubagent || rc.Builtin {
		t.Errorf("runtime helper = %+v", rc)
	}
	if a.rt.Roles.IsPrimaryRole("helper") {
		t.Error("subagent helper must not be primary")
	}
	a.cmdAgent("")
	if _, ok := findSelectItem(agentDialogItems(t, a), "agent:helper"); ok {
		t.Error("subagent helper must not appear in /agent dialog")
	}
	a.handleKey(kKind(term.KeyEsc))
}

// TestAddAgentSystemPromptRequiredDelegateAndAllTools: ошибки редактора промпта
// (пустой текст, нет $VISUAL/$EDITOR, ошибка с секретами — маскируется), затем успешный
// промпт; mode all спрашивает can_delegate, пресет «All tools (*)».
func TestAddAgentSystemPromptRequiredDelegateAndAllTools(t *testing.T) {
	t.Setenv("ARES_AGENTS_FILE", "")
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	path := filepath.Join(dir, "agents.json")

	openAddAgentWizard(t, a)
	submitTypedInput(t, a, "p1")
	uiAcceptInput(t, a) // пустое описание
	if d := openSelectDialog(t, a); d.Title() != "New agent: mode" {
		t.Fatalf("mode dialog = %q", d.Title())
	}
	pickValue(t, a, "all")
	if d := openSelectDialog(t, a); d.Title() != "New agent: model" {
		t.Fatalf("model dialog = %q", d.Title())
	}
	pickValue(t, a, "inherit")

	if d := openSelectDialog(t, a); d.Title() != "New agent: system prompt" {
		t.Fatalf("system dialog = %q", d.Title())
	}
	a.externalEditor = func(string) (string, error) { return "  \n\t ", nil }
	pickValue(t, a, "edit")
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "system prompt is required") {
		t.Errorf("empty system error = %v %q", kind, text)
	}
	if d := openSelectDialog(t, a); d.Title() != "New agent: system prompt" {
		t.Fatalf("after empty system dialog = %q", d.Title())
	}

	a.externalEditor = func(string) (string, error) { return "", errNoExternalEditor }
	pickValue(t, a, "edit")
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "set $VISUAL or $EDITOR") {
		t.Errorf("no editor error = %v %q", kind, text)
	}
	if d := openSelectDialog(t, a); d.Title() != "New agent: system prompt" {
		t.Fatalf("after missing editor dialog = %q", d.Title())
	}

	a.externalEditor = func(string) (string, error) {
		return "", errors.New("boom https://user:pass@example.com/x?token=SECRETTOKEN123")
	}
	pickValue(t, a, "edit")
	kind, text := lastBlockText(a)
	if kind != blockError || !strings.Contains(text, "external editor:") || !strings.Contains(text, "boom") {
		t.Errorf("editor error = %v %q", kind, text)
	}
	if strings.Contains(text, "pass") || strings.Contains(text, "SECRETTOKEN123") {
		t.Errorf("editor error leaks secret: %q", text)
	}
	if d := openSelectDialog(t, a); d.Title() != "New agent: system prompt" {
		t.Fatalf("after editor error dialog = %q", d.Title())
	}

	a.externalEditor = func(string) (string, error) { return "You are p1.", nil }
	pickValue(t, a, "edit")
	if d := openSelectDialog(t, a); d.Title() != "New agent: tools" {
		t.Fatalf("tools dialog = %q", d.Title())
	}
	pickValue(t, a, "preset:all")
	if d := openSelectDialog(t, a); d.Title() != "New agent: delegation" {
		t.Fatalf("delegation dialog = %q", d.Title())
	}
	pickValue(t, a, "yes")
	if d := openSelectDialog(t, a); d.Title() != "New agent: p1" {
		t.Fatalf("confirm dialog = %q", d.Title())
	}
	if body := strings.Join(openSelectDialog(t, a).bodyLines, "\n"); !strings.Contains(body, "tools: all (*)") || !strings.Contains(body, "can delegate: yes") {
		t.Errorf("confirm summary = %q", body)
	}
	pickValue(t, a, "save")
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Agent p1 created" {
		t.Errorf("created block = %v %q", kind, text)
	}

	entry := readAgentEntry(t, path, "p1")
	if entry["mode"] != "all" || entry["can_delegate"] != true {
		t.Errorf("agents.json p1 = %v", entry)
	}
	if _, ok := entry["model"]; ok {
		t.Errorf("model must be absent when inherited: %v", entry)
	}
	toolsRaw, _ := entry["tools"].([]any)
	if len(toolsRaw) != 1 || toolsRaw[0] != "*" {
		t.Errorf("p1 tools = %v, want [*]", entry["tools"])
	}
	rc := a.rt.Roles.Role("p1")
	if rc == nil || !rc.CanDelegate || !rc.ToolsWildcard {
		t.Fatalf("runtime p1 = %+v", rc)
	}
	foundWorker := false
	for _, name := range rc.DelegateTo {
		if name == "worker" {
			foundWorker = true
		}
	}
	if !foundWorker {
		t.Errorf("p1 DelegateTo = %v, want worker", rc.DelegateTo)
	}
	found := false
	for _, p := range a.rt.Roles.PrimaryAgents() {
		if p.Name == "p1" {
			found = true
		}
	}
	if !found {
		t.Errorf("PrimaryAgents missing p1")
	}
}

// TestDeleteCustomAgentAndBuiltinNotOffered: «Delete agent» только для не-builtin;
// отмена подтверждения возвращает к действиям, подтверждение удаляет запись и
// перечитывает роли.
func TestDeleteCustomAgentAndBuiltinNotOffered(t *testing.T) {
	t.Setenv("ARES_AGENTS_FILE", "")
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	path := writeTUIAgents(t, dir, `{"agents":{"helper":{"mode":"subagent","system":"You are helper.","tools":["grep","glob"]}}}`)
	if err := a.rt.PersistSettings(nil, nil); err != nil {
		t.Fatalf("PersistSettings: %v", err)
	}
	if a.rt.Roles.Role("helper") == nil {
		t.Fatalf("precondition: helper not loaded")
	}

	a.runCommand(Command{Name: "agent"})
	pickValue(t, a, "settings")
	pickValue(t, a, "agent:helper")
	d := openSelectDialog(t, a)
	if d.Title() != "Agent: helper" {
		t.Fatalf("actions title = %q", d.Title())
	}
	if got := dialogValues(t, a); strings.Join(got, ",") != "model,system,permissions,reset,delete,back" {
		t.Errorf("custom agent actions = %v", got)
	}
	pickValue(t, a, "delete")
	if _, ok := a.dlg.(*confirmDialog); !ok {
		t.Fatalf("expected confirm dialog, got %T", a.dlg)
	}
	a.handleKey(kRune('n'))
	if d := openSelectDialog(t, a); d.Title() != "Agent: helper" {
		t.Fatalf("cancel delete dialog = %q", d.Title())
	}
	if a.rt.Roles.Role("helper") == nil {
		t.Fatal("cancel deleted helper role")
	}
	pickValue(t, a, "delete")
	a.handleKey(kRune('y'))
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Agent helper deleted" {
		t.Errorf("deleted block = %v %q", kind, text)
	}
	d = openSelectDialog(t, a)
	if d.Title() != "Agent settings" {
		t.Fatalf("after delete dialog = %q", d.Title())
	}
	if _, ok := findSelectItem(d.items, "agent:helper"); ok {
		t.Error("deleted agent still in settings list")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "helper") {
		t.Errorf("agents.json still has helper:\n%s", data)
	}
	if a.rt.Roles.Role("helper") != nil {
		t.Error("runtime still has helper")
	}

	// Builtin: пункта delete нет.
	pickValue(t, a, "agent:worker")
	if d := openSelectDialog(t, a); d.Title() != "Agent: worker" {
		t.Fatalf("worker actions title = %q", d.Title())
	}
	if _, ok := findSelectItem(openSelectDialog(t, a).items, "delete"); ok {
		t.Error("builtin worker must not offer delete")
	}
	a.handleKey(kKind(term.KeyEsc))
}

// TestAddAgentSaveRollbackOnReloadFailure: при ошибке перезагрузки ролей (битый legacy
// roles.json) agents.json возвращается к исходному содержимому, роль не появляется.
func TestAddAgentSaveRollbackOnReloadFailure(t *testing.T) {
	t.Setenv("ARES_AGENTS_FILE", "")
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	path := writeTUIAgents(t, dir, `{"agents": {"keep": {"mode": "subagent", "system": "S", "tools": ["*"]}}}`+"\n")
	if err := os.WriteFile(filepath.Join(dir, "roles.json"), []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	a.saveNewAgent(newAgentFlow{ID: "new-a", Mode: roles.ModeSubagent, System: "You are new-a.", Tools: []string{"grep"}}, func() {})
	if kind, text := lastBlockText(a); kind != blockError || text == "" {
		t.Errorf("reload failure block = %v %q", kind, text)
	}
	if d := openSelectDialog(t, a); d.Title() != "New agent: new-a" {
		t.Errorf("wizard not reopened at confirm step: %q", d.Title())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(original) {
		t.Errorf("agents.json not rolled back:\n%s", data)
	}
	if a.rt.Roles.Role("new-a") != nil {
		t.Error("new-a role appeared after failed reload")
	}
}

// TestAddAgentLostRoleRollback: legacy roles.json — единственный источник кастомного
// primary «mycode»; создание agents.json убирает его, поэтому сохранение откатывается.
func TestAddAgentLostRoleRollback(t *testing.T) {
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

	a.saveNewAgent(newAgentFlow{ID: "new-a", Mode: roles.ModeSubagent, System: "You are new-a.", Tools: []string{"grep"}}, func() {})
	kind, text := lastBlockText(a)
	if kind != blockError || !strings.Contains(text, "mycode") || !strings.Contains(text, "no longer available") {
		t.Errorf("lost role error = %v %q", kind, text)
	}
	if d := openSelectDialog(t, a); d.Title() != "New agent: new-a" {
		t.Errorf("wizard not reopened at confirm step: %q", d.Title())
	}
	if _, err := os.Stat(filepath.Join(dir, "agents.json")); !os.IsNotExist(err) {
		t.Errorf("agents.json created and not removed on rollback: %v", err)
	}
	if !a.rt.Roles.IsPrimaryRole("mycode") {
		t.Errorf("custom primary role not restored: %+v", a.rt.Roles.Order)
	}
}

// TestDeleteLegacyAgentReportsError: роль задана только в legacy roles.json (agents.json
// отсутствует) — «Удалить агента» НЕ показывает ложный успех: ошибка с подсказкой
// удалить роль из roles.json, agents.json не создаётся, роль остаётся, действия
// агента переоткрываются, статуса «deleted» нет.
func TestDeleteLegacyAgentReportsError(t *testing.T) {
	t.Setenv("ARES_AGENTS_FILE", "")
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	rolesJSON := `{"roles":{"mycode":{"description":"Custom legacy primary","system_prompt":"You are mycode.","tools":["*"],"model":"deepseek-chat"}}}`
	if err := os.WriteFile(filepath.Join(dir, "roles.json"), []byte(rolesJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := a.rt.PersistSettings(nil, nil); err != nil {
		t.Fatalf("PersistSettings: %v", err)
	}
	if a.rt.Roles.Role("mycode") == nil {
		t.Fatalf("precondition: legacy role mycode not loaded: %+v", a.rt.Roles.Order)
	}

	a.runCommand(Command{Name: "agent"})
	pickValue(t, a, "settings")
	pickValue(t, a, "agent:mycode")
	if d := openSelectDialog(t, a); d.Title() != "Agent: mycode" {
		t.Fatalf("actions title = %q", d.Title())
	}
	if _, ok := findSelectItem(openSelectDialog(t, a).items, "delete"); !ok {
		t.Fatal("legacy non-builtin agent must offer delete")
	}
	pickValue(t, a, "delete")
	if _, ok := a.dlg.(*confirmDialog); !ok {
		t.Fatalf("expected confirm dialog, got %T", a.dlg)
	}
	a.handleKey(kRune('y'))
	kind, text := lastBlockText(a)
	if kind != blockError || !strings.Contains(text, "not defined in agents.json") || !strings.Contains(text, "roles.json") {
		t.Errorf("legacy delete error = %v %q", kind, text)
	}
	for _, b := range a.blocks {
		if b.kind == blockPlain && strings.Contains(b.text, "Agent mycode deleted") {
			t.Errorf("false success status shown: %q", b.text)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "agents.json")); !os.IsNotExist(err) {
		t.Errorf("agents.json created by legacy delete: %v", err)
	}
	if a.rt.Roles.Role("mycode") == nil {
		t.Error("legacy role mycode disappeared after refused delete")
	}
	if d := openSelectDialog(t, a); d.Title() != "Agent: mycode" {
		t.Errorf("agent actions not reopened after refused delete: %q", d.Title())
	}
}

// TestDeleteAgentRollbackOnReloadFailure: при ошибке перезагрузки ролей (битый legacy
// roles.json) agents.json восстанавливается с удаляемой записью, роль остаётся в runtime,
// показывается ошибка и действия агента переоткрываются.
func TestDeleteAgentRollbackOnReloadFailure(t *testing.T) {
	t.Setenv("ARES_AGENTS_FILE", "")
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	path := writeTUIAgents(t, dir, `{"agents":{"helper":{"mode":"subagent","system":"You are helper.","tools":["grep","glob"]},"keep":{"mode":"subagent","system":"S","tools":["*"]}}}`+"\n")
	if err := a.rt.PersistSettings(nil, nil); err != nil {
		t.Fatalf("PersistSettings: %v", err)
	}
	if a.rt.Roles.Role("helper") == nil {
		t.Fatalf("precondition: helper not loaded")
	}
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "roles.json"), []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}

	a.runCommand(Command{Name: "agent"})
	pickValue(t, a, "settings")
	pickValue(t, a, "agent:helper")
	pickValue(t, a, "delete")
	if _, ok := a.dlg.(*confirmDialog); !ok {
		t.Fatalf("expected confirm dialog, got %T", a.dlg)
	}
	a.handleKey(kRune('y'))
	kind, text := lastBlockText(a)
	if kind != blockError || text == "" {
		t.Errorf("reload failure block = %v %q", kind, text)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(original) {
		t.Errorf("agents.json not rolled back:\n%s", data)
	}
	if a.rt.Roles.Role("helper") == nil {
		t.Error("helper role disappeared after failed reload (rollback)")
	}
	if d := openSelectDialog(t, a); d.Title() != "Agent: helper" {
		t.Errorf("agent actions not reopened after failed delete: %q", d.Title())
	}
}

// TestDeleteAgentLostRoleRollback: agents.json содержит primary-агента mycode (при
// наличии legacy roles.json его запись — переопределение); текущая сессия работает под
// mycode. Удаление записи убирает роль целиком → lost-role guard откатывает agents.json,
// перезагружает роли и показывает ошибку; mycode снова primary.
func TestDeleteAgentLostRoleRollback(t *testing.T) {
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
	rolesJSON := `{"roles":{"mycode":{"description":"Custom legacy primary","system_prompt":"Legacy prompt.","tools":["*"],"model":"deepseek-chat"}}}`
	if err := os.WriteFile(filepath.Join(dir, "roles.json"), []byte(rolesJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	path := writeTUIAgents(t, dir, `{"agents":{"mycode":{"mode":"primary","system":"You are mycode.","tools":["*"]},"keep":{"mode":"subagent","system":"S","tools":["*"]}}}`+"\n")
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	if !a.rt.Roles.IsPrimaryRole("mycode") {
		t.Fatalf("precondition: custom primary mycode not loaded: %+v", a.rt.Roles.Order)
	}
	s, err := a.rt.Storage.CreateSession("mycode-sess", "mycode", "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &s

	a.runCommand(Command{Name: "agent"})
	pickValue(t, a, "settings")
	pickValue(t, a, "agent:mycode")
	pickValue(t, a, "delete")
	if _, ok := a.dlg.(*confirmDialog); !ok {
		t.Fatalf("expected confirm dialog, got %T", a.dlg)
	}
	a.handleKey(kRune('y'))
	kind, text := lastBlockText(a)
	if kind != blockError || !strings.Contains(text, "mycode") || !strings.Contains(text, "no longer available") {
		t.Errorf("lost role error = %v %q", kind, text)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(original) {
		t.Errorf("agents.json not rolled back:\n%s", data)
	}
	if !a.rt.Roles.IsPrimaryRole("mycode") {
		t.Errorf("custom primary role not restored: %+v", a.rt.Roles.Order)
	}
	for _, b := range a.blocks {
		if b.kind == blockPlain && strings.Contains(b.text, "Agent mycode deleted") {
			t.Errorf("false success status shown: %q", b.text)
		}
	}
	if d := openSelectDialog(t, a); d.Title() != "Agent: mycode" {
		t.Errorf("agent actions not reopened after lost-role rollback: %q", d.Title())
	}
}
