package tui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/term"
)

// TestAgentSystemPromptViewEditReset: /agent → Agent settings → worker → System prompt:
// просмотр эффективного промпта (read-only info-диалог, свой промпт + runtime-контекст
// или встроенный дефолт), редактирование своего промпта во внешнем редакторе
// (CRLF→LF, пустой/пробельный текст = сброс), сброс кнопкой Reset; запись в agents.json
// с сохранением прочих полей; действия агента показывают custom/default описание.
func TestAgentSystemPromptViewEditReset(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	t.Setenv("ARES_AGENTS_FILE", "")
	a, env := newMenuApp(t)
	path := filepath.Join(env["ARES_HOME"], "agents.json")
	writeTUIAgents(t, env["ARES_HOME"], `{"agents":{"worker":{"description":"keep me","model":"openai/gpt-4o-mini","thinking":"high"}}}`)
	if err := a.rt.PersistSettings(nil, nil); err != nil {
		t.Fatalf("PersistSettings: %v", err)
	}

	a.runCommand(Command{Name: "agent"})
	pickValue(t, a, "settings")
	pickValue(t, a, "agent:worker")
	if d := openSelectDialog(t, a); d.Title() != "Agent: worker" {
		t.Fatalf("actions title = %q", d.Title())
	}
	sysItem := selectItemByValue(t, a, "system")
	if sysItem.Label != "System prompt…" || sysItem.Desc != "default (built-in)" {
		t.Errorf("system item = %+v, want System prompt… / default (built-in)", sysItem)
	}

	pickValue(t, a, "system")
	menu := openSelectDialog(t, a)
	if menu.Title() != "System prompt: worker" {
		t.Fatalf("system menu title = %q", menu.Title())
	}
	for _, v := range []string{"view", "edit", "back"} {
		selectItemByValue(t, a, v)
	}
	if _, ok := findSelectItem(menu.items, "reset"); ok {
		t.Error("reset must not be offered without a custom prompt")
	}
	if len(menu.bodyLines) == 0 {
		t.Error("system menu bodyLines empty (hint missing)")
	}

	// Просмотр эффективного промпта по умолчанию: встроенный текст worker + runtime-блок.
	pickValue(t, a, "view")
	info, ok := a.dlg.(*infoDialog)
	if !ok {
		t.Fatalf("view: ожидался infoDialog, получено %T", a.dlg)
	}
	if info.Title() != "System prompt: worker" {
		t.Errorf("info title = %q", info.Title())
	}
	if !strings.Contains(info.content, "Your role is worker,") || !strings.Contains(info.content, "You are a coding assistant running inside ARES") {
		t.Errorf("default prompt missing built-in worker text:\n%s", info.content)
	}
	if !strings.Contains(info.content, "ARES context:") {
		t.Errorf("default prompt missing runtime context:\n%s", info.content)
	}
	a.handleKey(kKind(term.KeyEsc))
	if d := openSelectDialog(t, a); d.Title() != "System prompt: worker" {
		t.Fatalf("Esc из просмотра: ожидалось меню System prompt, получено %q", d.Title())
	}

	// Редактирование: своего промпта ещё нет (initial пустой), CRLF нормализуется.
	var gotInitial string
	a.externalEditor = func(initial string) (string, error) {
		gotInitial = initial
		return "You are a custom worker.\r\nBe brief.", nil
	}
	pickValue(t, a, "edit")
	if gotInitial != "" {
		t.Errorf("editor initial = %q, want empty", gotInitial)
	}
	entry := readAgentEntry(t, path, "worker")
	if entry["system"] != "You are a custom worker.\nBe brief." {
		t.Errorf("agents.json worker system = %v", entry["system"])
	}
	if got := a.rt.Roles.Role("worker").SystemPrompt; got != "You are a custom worker.\nBe brief." {
		t.Errorf("runtime worker SystemPrompt = %q", got)
	}
	if kind, text := lastBlockText(a); kind != blockPlain || text != "System prompt of worker saved" {
		t.Errorf("saved status = %v %q", kind, text)
	}
	if d := openSelectDialog(t, a); d.Title() != "Agent: worker" {
		t.Fatalf("после сохранения ожидались действия агента, получено %q", d.Title())
	}
	if it := selectItemByValue(t, a, "system"); it.Desc != "custom (agents.json)" {
		t.Errorf("system desc after save = %q, want custom (agents.json)", it.Desc)
	}
	if entry["description"] != "keep me" || entry["model"] != "openai/gpt-4o-mini" || entry["thinking"] != "high" {
		t.Errorf("agents.json other fields lost: %v", entry)
	}

	// Просмотр своего промпта: свой текст + runtime-блок; Reset теперь доступен.
	pickValue(t, a, "system")
	menu = openSelectDialog(t, a)
	if _, ok := findSelectItem(menu.items, "reset"); !ok {
		t.Error("reset missing for custom prompt")
	}
	pickValue(t, a, "view")
	info, ok = a.dlg.(*infoDialog)
	if !ok {
		t.Fatalf("view custom: ожидался infoDialog, получено %T", a.dlg)
	}
	if !strings.Contains(info.content, "You are a custom worker.\nBe brief.") {
		t.Errorf("custom prompt missing from view:\n%s", info.content)
	}
	if !strings.Contains(info.content, "ARES context:") {
		t.Errorf("custom prompt view missing runtime context:\n%s", info.content)
	}
	a.handleKey(kKind(term.KeyEsc))
	openSelectDialog(t, a)

	// Пустой/пробельный результат редактора сбрасывает override; редактор стартует с
	// текущего своего промпта.
	a.externalEditor = func(initial string) (string, error) {
		gotInitial = initial
		return "   \n\t ", nil
	}
	pickValue(t, a, "edit")
	if gotInitial != "You are a custom worker.\nBe brief." {
		t.Errorf("editor initial on second edit = %q, want current custom prompt", gotInitial)
	}
	if d := openSelectDialog(t, a); d.Title() != "Agent: worker" {
		t.Fatalf("после сброса ожидались действия агента, получено %q", d.Title())
	}
	entry = readAgentEntry(t, path, "worker")
	if _, ok := entry["system"]; ok {
		t.Errorf("system not removed on whitespace edit: %v", entry)
	}
	if entry["description"] != "keep me" || entry["model"] != "openai/gpt-4o-mini" || entry["thinking"] != "high" {
		t.Errorf("whitespace reset lost fields: %v", entry)
	}
	if got := a.rt.Roles.Role("worker").SystemPrompt; got != "" {
		t.Errorf("runtime worker SystemPrompt after whitespace reset = %q", got)
	}
	if kind, text := lastBlockText(a); kind != blockPlain || text != "System prompt of worker reset to default" {
		t.Errorf("reset status = %v %q", kind, text)
	}
	if it := selectItemByValue(t, a, "system"); it.Desc != "default (built-in)" {
		t.Errorf("system desc after reset = %q, want default (built-in)", it.Desc)
	}

	// Явный Reset: задать промпт и сбросить пунктом reset.
	pickValue(t, a, "system")
	a.externalEditor = func(string) (string, error) { return "Second custom prompt", nil }
	pickValue(t, a, "edit")
	if d := openSelectDialog(t, a); d.Title() != "Agent: worker" {
		t.Fatalf("after second save dialog = %q", d.Title())
	}
	if got := readAgentEntry(t, path, "worker")["system"]; got != "Second custom prompt" {
		t.Errorf("second saved system = %v", got)
	}
	pickValue(t, a, "system")
	pickValue(t, a, "reset")
	if d := openSelectDialog(t, a); d.Title() != "Agent: worker" {
		t.Fatalf("after reset dialog = %q", d.Title())
	}
	entry = readAgentEntry(t, path, "worker")
	if _, ok := entry["system"]; ok {
		t.Errorf("system not removed by reset: %v", entry)
	}
	if got := a.rt.Roles.Role("worker").SystemPrompt; got != "" {
		t.Errorf("runtime worker SystemPrompt after reset = %q", got)
	}
	if kind, text := lastBlockText(a); kind != blockPlain || text != "System prompt of worker reset to default" {
		t.Errorf("explicit reset status = %v %q", kind, text)
	}
	if it := selectItemByValue(t, a, "system"); it.Desc != "default (built-in)" {
		t.Errorf("system desc after explicit reset = %q", it.Desc)
	}
}

// TestAgentSystemPromptEditorErrors: отсутствие $VISUAL/$EDITOR и ошибка редактора
// показывают локализованную ошибку (URL-секреты маскируются), меню переоткрывается,
// agents.json не создаётся; следующий успешный вызов сохраняет промпт.
func TestAgentSystemPromptEditorErrors(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	t.Setenv("ARES_AGENTS_FILE", "")
	a, env := newMenuApp(t)
	path := filepath.Join(env["ARES_HOME"], "agents.json")

	a.runCommand(Command{Name: "agent"})
	pickValue(t, a, "settings")
	pickValue(t, a, "agent:worker")
	pickValue(t, a, "system")
	if d := openSelectDialog(t, a); d.Title() != "System prompt: worker" {
		t.Fatalf("system menu title = %q", d.Title())
	}

	a.externalEditor = func(string) (string, error) { return "", errNoExternalEditor }
	pickValue(t, a, "edit")
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "set $VISUAL or $EDITOR") {
		t.Errorf("no editor error = %v %q", kind, text)
	}
	if d := openSelectDialog(t, a); d.Title() != "System prompt: worker" {
		t.Fatalf("after missing editor dialog = %q, want system menu", d.Title())
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("agents.json created on editor error: %v", err)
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
	if d := openSelectDialog(t, a); d.Title() != "System prompt: worker" {
		t.Fatalf("after editor error dialog = %q, want system menu", d.Title())
	}

	a.externalEditor = func(string) (string, error) { return "custom from editor", nil }
	pickValue(t, a, "edit")
	if d := openSelectDialog(t, a); d.Title() != "Agent: worker" {
		t.Fatalf("after successful edit dialog = %q, want actions", d.Title())
	}
	if got := readAgentEntry(t, path, "worker")["system"]; got != "custom from editor" {
		t.Errorf("saved system = %v", got)
	}
}

// TestAgentSystemPromptSaveRollbackOnReloadFailure: ошибка перезагрузки ролей после
// записи system откатывает agents.json к исходному содержимому.
func TestAgentSystemPromptSaveRollbackOnReloadFailure(t *testing.T) {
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
	if err := os.WriteFile(filepath.Join(dir, "roles.json"), []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.saveAgentSystemPrompt("worker", "custom", func() {})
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
	if got := a.rt.Roles.Role("worker").SystemPrompt; got != "" {
		t.Errorf("runtime worker SystemPrompt after failed reload = %q", got)
	}
}

// TestAgentSystemPromptLostRoleRollback: создание agents.json при правке system
// убирает кастомного primary-агента из legacy roles.json — сохранение откатывается,
// ошибка локализована, статус успеха не ставится.
func TestAgentSystemPromptLostRoleRollback(t *testing.T) {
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

	a.saveAgentSystemPrompt("worker", "custom", func() {})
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
