package tui

import (
	"os"
	"strings"
	"testing"

	"ares/internal/config"
	"ares/internal/i18n"
	"ares/internal/permissions"
	"ares/internal/term"
)

// TestAgentPermissionsViewNoPolicyWorker: /settings → Agents → worker → Permissions…:
// read-only info-диалог (сводка, тулы роли, недоступные тулы, эффективные решения без
// правил), Esc возвращает к действиям агента, ares.db не создаётся.
func TestAgentPermissionsViewNoPolicyWorker(t *testing.T) {
	t.Setenv("ARES_AGENTS_FILE", "")
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	if _, err := os.Stat(config.SettingsDBPath(dir)); !os.IsNotExist(err) {
		t.Fatalf("precondition: ares.db already exists: %v", err)
	}

	a.runCommand(Command{Name: "agent"})
	pickValue(t, a, "settings")
	pickValue(t, a, "agent:worker")
	actions := openSelectDialog(t, a)
	if actions.Title() != "Agent: worker" {
		t.Fatalf("actions title = %q", actions.Title())
	}
	wantOrder := []string{"model", "system", "permissions", "reset", "back"}
	if len(actions.items) != len(wantOrder) {
		t.Fatalf("actions items = %v, want %v", matchedValues(actions), wantOrder)
	}
	for i, v := range wantOrder {
		if actions.items[i].Value != v {
			t.Errorf("actions items[%d].Value = %q, want %q", i, actions.items[i].Value, v)
		}
	}
	permItem := selectItemByValue(t, a, "permissions")
	if permItem.Label != "Permissions…" {
		t.Errorf("permissions label = %q, want Permissions…", permItem.Label)
	}
	if !strings.Contains(permItem.Desc, "tools") {
		t.Errorf("permissions desc = %q, want to mention tools", permItem.Desc)
	}

	pickValue(t, a, "permissions")
	info, ok := a.dlg.(*infoDialog)
	if !ok {
		t.Fatalf("permissions: ожидался infoDialog, получено %T", a.dlg)
	}
	if info.Title() != "Permissions: worker" {
		t.Errorf("info title = %q, want Permissions: worker", info.Title())
	}
	c := info.content
	for _, want := range []string{
		"Agent: worker · mode: subagent · read-only: no",
		"Can delegate: no · delegate to: — · max delegation depth:",
		"Tools (",
		"  - self_list",
		"  - shell_exec",
		"Not in the role's tools (2): ask_user, delegate",
		"No rules: everything is allowed",
		"Effective decisions:",
		"shell_exec: Allow",
		"self_list: Allow",
	} {
		if !strings.Contains(c, want) {
			t.Errorf("content missing %q:\n%s", want, c)
		}
	}
	for _, unwanted := range []string{"- delegate (", "Restrictions:"} {
		if strings.Contains(c, unwanted) {
			t.Errorf("content must not contain %q:\n%s", unwanted, c)
		}
	}

	a.handleKey(kKind(term.KeyEsc))
	if d := openSelectDialog(t, a); d.Title() != "Agent: worker" {
		t.Fatalf("Esc из просмотра: ожидались действия агента, получено %q", d.Title())
	}
	if _, err := os.Stat(config.SettingsDBPath(dir)); !os.IsNotExist(err) {
		t.Errorf("просмотр прав создал ares.db: %v", err)
	}
	if p, err := a.rt.LoadPermissionsPolicy(); err != nil || len(p.Rules) != 0 {
		t.Errorf("политика после просмотра = %+v, err=%v; want пустая, nil", p, err)
	}
}

// TestAgentPermissionsViewPolicyRules: применимые правила политики (role == агент или * /
// wildcard, tool покрывает тул агента), порядок last-match-wins, итоговые решения по тулам
// с номерами условных правил (match/simple_only), различие worker/reviewer/orchestrator_smart.
func TestAgentPermissionsViewPolicyRules(t *testing.T) {
	t.Setenv("ARES_AGENTS_FILE", "")
	a, _ := newMenuApp(t)
	if err := a.rt.SavePermissionsPolicy(permissions.Policy{
		Rules: []permissions.Rule{
			{Tool: "shell_exec", Action: permissions.ActionAsk},
			{Tool: "shell_exec", Match: "go test*", Action: permissions.ActionAllow, SimpleOnly: true},
			{Tool: "edit", Action: permissions.ActionDeny},
			{Tool: "self_write", Role: "worker", Action: permissions.ActionAsk},
			{Tool: "shell_exec", Role: "reviewer", Action: permissions.ActionDeny},
			{Tool: "shell_exec", Role: "worker", Match: "rm *", Action: permissions.ActionDeny},
		},
		ReadOnlyShell: permissions.ActionAsk,
	}); err != nil {
		t.Fatal(err)
	}

	// --- worker ---
	a.openAgentPermissionsView("worker", func() {})
	info, ok := a.dlg.(*infoDialog)
	if !ok {
		t.Fatalf("worker: ожидался infoDialog, получено %T", a.dlg)
	}
	if info.Title() != "Permissions: worker" {
		t.Errorf("worker info title = %q", info.Title())
	}
	wc := info.content
	for _, want := range []string{
		"Policy: 6 rules · read-only shell: ask",
		"Applicable rules (last match wins):",
		"#1 shell_exec · role=* · match=* · → Ask",
		"#2 shell_exec · role=* · match=go test* · → Allow · simple_only",
		"#3 edit · role=* · match=* · → Deny",
		"#4 self_write · role=worker · match=* · → Ask",
		"#6 shell_exec · role=worker · match=rm * · → Deny",
		"shell_exec: Ask · conditional rules: #2 Allow (match go test*, simple_only), #6 Deny (match rm *)",
		"self_write: Ask",
		"self_list: Allow",
	} {
		if !strings.Contains(wc, want) {
			t.Errorf("worker content missing %q:\n%s", want, wc)
		}
	}
	if strings.Contains(wc, "#5 ") {
		t.Errorf("worker content must not include reviewer-only rule #5:\n%s", wc)
	}

	// --- reviewer ---
	a.openAgentPermissionsView("reviewer", func() {})
	info, ok = a.dlg.(*infoDialog)
	if !ok {
		t.Fatalf("reviewer: ожидался infoDialog, получено %T", a.dlg)
	}
	if info.Title() != "Permissions: reviewer" {
		t.Errorf("reviewer info title = %q", info.Title())
	}
	rc := info.content
	for _, want := range []string{
		"read-only: yes",
		"Restrictions:",
		"edit: denied for a read-only role",
		"self_config: apply denied for a read-only role",
		"go_sdk: install denied for a read-only role",
		"evolution_setup: install denied for a read-only role",
		"task_set_projects, task_set_status: denied for a read-only role",
		"self_branch: create/switch denied",
		"#1 shell_exec · role=* · match=* · → Ask",
		"#2 shell_exec · role=* · match=go test* · → Allow · simple_only",
		"#5 shell_exec · role=reviewer · match=* · → Deny",
		"shell_exec: Deny · conditional rules: #2 Allow (match go test*, simple_only)",
		"self_list: Allow",
	} {
		if !strings.Contains(rc, want) {
			t.Errorf("reviewer content missing %q:\n%s", want, rc)
		}
	}
	for _, unwanted := range []string{"#4 ", "#6 "} {
		if strings.Contains(rc, unwanted) {
			t.Errorf("reviewer content must not include worker-only rule %q:\n%s", unwanted, rc)
		}
	}

	// --- orchestrator_smart ---
	a.openAgentPermissionsView("orchestrator_smart", func() {})
	info, ok = a.dlg.(*infoDialog)
	if !ok {
		t.Fatalf("orchestrator_smart: ожидался infoDialog, получено %T", a.dlg)
	}
	oc := info.content
	for _, want := range []string{
		"Can delegate: yes",
		"delegate to: worker",
		"delegate (available at depth <",
		"Restrictions:",
		"self_branch: create/switch denied",
		"delegate: Allow",
		"#3 edit · role=* · match=* · → Deny",
		"edit: Deny",
		"shell_exec: Ask · conditional rules: #2 Allow (match go test*, simple_only)",
	} {
		if !strings.Contains(oc, want) {
			t.Errorf("orchestrator_smart content missing %q:\n%s", want, oc)
		}
	}
	if strings.Contains(oc, "edit: denied for a read-only role") {
		t.Errorf("orchestrator_smart is not read-only: edit must not be reported as denied for a read-only role:\n%s", oc)
	}
}

// TestAgentPermissionsViewNoApplicableRules: правила есть, но ask_user не входит в тулы
// worker → «No rules apply to this agent», итоговые решения всё ещё показаны.
func TestAgentPermissionsViewNoApplicableRules(t *testing.T) {
	t.Setenv("ARES_AGENTS_FILE", "")
	a, _ := newMenuApp(t)
	if err := a.rt.SavePermissionsPolicy(permissions.Policy{
		Rules: []permissions.Rule{{Tool: "ask_user", Action: permissions.ActionDeny}},
	}); err != nil {
		t.Fatal(err)
	}
	a.openAgentPermissionsView("worker", func() {})
	info, ok := a.dlg.(*infoDialog)
	if !ok {
		t.Fatalf("ожидался infoDialog, получено %T", a.dlg)
	}
	c := info.content
	if !strings.Contains(c, "No rules apply to this agent: everything is allowed") {
		t.Errorf("content missing no-applicable-rules line:\n%s", c)
	}
	if !strings.Contains(c, "Effective decisions:") || !strings.Contains(c, "shell_exec: Allow") {
		t.Errorf("effective decisions missing:\n%s", c)
	}
	if strings.Contains(c, "Applicable rules") {
		t.Errorf("content must not have Applicable rules header:\n%s", c)
	}
}

// TestAgentPermissionsRussian: RU-локализация пункта и экрана прав агента (паритет ключей).
func TestAgentPermissionsRussian(t *testing.T) {
	t.Setenv("ARES_LANG", "ru")
	t.Setenv("ARES_AGENTS_FILE", "")
	root, _, ws, env := setupTUIEnv(t, "ru")
	for _, k := range menuEnvKeys {
		t.Setenv(k, env[k])
	}
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	a.lang = "ru"
	a.tr = func(key string, args ...any) string { return i18n.T("ru", key, args...) }

	a.runCommand(Command{Name: "agent"})
	pickValue(t, a, "settings")
	pickValue(t, a, "agent:worker")
	item := selectItemByValue(t, a, "permissions")
	if item.Label != "Права…" {
		t.Errorf("RU permissions label = %q, want Права…", item.Label)
	}
	if !strings.Contains(item.Desc, "инструментов") {
		t.Errorf("RU permissions desc = %q, want to mention инструментов", item.Desc)
	}
	pickValue(t, a, "permissions")
	info, ok := a.dlg.(*infoDialog)
	if !ok {
		t.Fatalf("RU: ожидался infoDialog, получено %T", a.dlg)
	}
	if info.Title() != "Права: worker" {
		t.Errorf("RU info title = %q, want Права: worker", info.Title())
	}
	c := info.content
	for _, want := range []string{
		"Агент: worker · режим: subagent · только чтение: нет",
		"Правил нет: разрешено всё (с учётом роли только для чтения)",
		"Итоговые решения:",
	} {
		if !strings.Contains(c, want) {
			t.Errorf("RU content missing %q:\n%s", want, c)
		}
	}
	for _, bad := range []string{"tui.", "%!"} {
		if strings.Contains(c, bad) {
			t.Errorf("RU content contains %q:\n%s", bad, c)
		}
	}
}
