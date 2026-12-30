package roles

import (
	"strings"
	"testing"

	"ares/internal/tools"
)

// plugin-тулы (plugin_*) доступны не-строгим ролям, кроме explore (никогда), а в строгом
// agents.json tools поддерживаются точные plugin_* и префиксные plugin_<prefix>* (как mcp_*).
func TestPluginsToolsForRole(t *testing.T) {
	all := []tools.Tool{
		stubTool("self_read"),
		stubTool("shell_exec"),
		stubTool("mcp_github_search"),
		stubTool("plugin_ponytail_ping"),
		stubTool("plugin_ponytail_echo"),
		stubTool("plugin_other_x"),
	}

	// Не-строгий режим (без agents.json): plugin_* получают все роли, кроме explore.
	rcDefault := load(t, t.TempDir(), map[string]string{})
	for _, role := range []string{"worker", "reviewer", "orchestrator", "orchestrator_smart", "build", "plan"} {
		got := toolNameSet(rcDefault.ToolsForRole(role, all))
		for _, want := range []string{"plugin_ponytail_ping", "plugin_ponytail_echo", "plugin_other_x"} {
			if !got[want] {
				t.Errorf("роль %s (не-строгий) не получила %s: %v", role, want, got)
			}
		}
		// Контроль: mcp_* по-прежнему доступен в не-строгом режиме.
		if !got["mcp_github_search"] {
			t.Errorf("роль %s (не-строгий) потеряла mcp_github_search: %v", role, got)
		}
	}

	// explore НЕ получает ни одного plugin_* тула.
	exploreGot := toolNameSet(rcDefault.ToolsForRole("explore", all))
	for name := range exploreGot {
		if strings.HasPrefix(name, "plugin_") {
			t.Errorf("explore must never get plugin tool %q: %v", name, exploreGot)
		}
	}

	// explore с явным plugin_* в agents.json — тоже не получает.
	dir := t.TempDir()
	writeAgents(t, dir, `{"agents": {"explore": {"tools": ["self_read", "plugin_ponytail_ping"]}}}`)
	rcExploreExplicit := load(t, dir, map[string]string{})
	got := toolNameSet(rcExploreExplicit.ToolsForRole("explore", all))
	if got["plugin_ponytail_ping"] || !got["self_read"] {
		t.Errorf("explore explicit plugin tool must be dropped: %v", got)
	}

	// Строгий agents.json: точный plugin_* и self_read.
	dir2 := t.TempDir()
	writeAgents(t, dir2, `{"agents": {"worker": {"tools": ["self_read", "plugin_ponytail_ping"]}}}`)
	rcStrict := load(t, dir2, map[string]string{})
	got = toolNameSet(rcStrict.ToolsForRole("worker", all))
	if !got["self_read"] || !got["plugin_ponytail_ping"] || got["plugin_ponytail_echo"] || got["plugin_other_x"] || got["mcp_github_search"] || got["shell_exec"] {
		t.Errorf("strict exact plugin: %v", got)
	}

	// Префиксный шаблон plugin_ponytail_*.
	dir3 := t.TempDir()
	writeAgents(t, dir3, `{"agents": {"worker": {"tools": ["self_read", "plugin_ponytail_*"]}}}`)
	rcPrefix := load(t, dir3, map[string]string{})
	got = toolNameSet(rcPrefix.ToolsForRole("worker", all))
	if !got["plugin_ponytail_ping"] || !got["plugin_ponytail_echo"] || got["plugin_other_x"] || !got["self_read"] {
		t.Errorf("strict plugin prefix: %v", got)
	}

	// Шаблон plugin_* — все plugin-тулы.
	dir4 := t.TempDir()
	writeAgents(t, dir4, `{"agents": {"worker": {"tools": ["plugin_*"]}}}`)
	rcAll := load(t, dir4, map[string]string{})
	got = toolNameSet(rcAll.ToolsForRole("worker", all))
	for _, want := range []string{"plugin_ponytail_ping", "plugin_ponytail_echo", "plugin_other_x"} {
		if !got[want] {
			t.Errorf("strict plugin_* missing %s: %v", want, got)
		}
	}
	if got["self_read"] || got["mcp_github_search"] {
		t.Errorf("strict plugin_* must not include others: %v", got)
	}
}

// Валидация Load/ValidateAgentsContent терпит неизвестные plugin_* имена (как mcp_*).
func TestPluginsValidationToleratesUnknownNames(t *testing.T) {
	dir := t.TempDir()
	writeAgents(t, dir, `{"agents": {"worker": {"tools": ["self_read", "plugin_nonexistent_tool", "plugin_some_*"]}}}`)
	if _, err := Load(testCfg(dir, map[string]string{}), dir, map[string]string{}, allToolNames()); err != nil {
		t.Fatalf("Load with unknown plugin_* tools must succeed: %v", err)
	}

	content := []byte(`{"agents": {"worker": {"tools": ["self_read", "plugin_missing_x"]}}}`)
	if _, err := ValidateAgentsContent(testCfg(dir, map[string]string{}), dir, map[string]string{}, allToolNames(), content); err != nil {
		t.Fatalf("ValidateAgentsContent with unknown plugin_* tool must succeed: %v", err)
	}
}
