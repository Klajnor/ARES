package roles

import (
	"strings"
	"testing"

	"ares/internal/tools"
)

func toolNameSet(list []tools.Tool) map[string]bool {
	out := make(map[string]bool, len(list))
	for _, tool := range list {
		out[tool.Name] = true
	}
	return out
}

// Явный tools в agents.json — строгий allowlist: MCP/интеграционные тулы не
// добавляются автоматически; поддержаны точные mcp_* и префиксные mcp_<prefix>*.
func TestToolsForRoleStrictExplicitTools(t *testing.T) {
	all := []tools.Tool{
		stubTool("self_read"),
		stubTool("shell_exec"),
		stubTool("delegate"),
		stubTool("mcp_github_create_issue"),
		stubTool("mcp_github_get_issue"),
		stubTool("mcp_other_ping"),
		stubTool("redmine_create_issue"),
	}
	dir := t.TempDir()
	writeAgents(t, dir, `{"agents": {"worker": {"tools": ["self_read"]}}}`)
	rc := load(t, dir, map[string]string{})
	w := rc.Role("worker")
	if !w.ToolsStrict || w.ToolsWildcard {
		t.Fatalf("worker: strict=%v wildcard=%v, want true/false", w.ToolsStrict, w.ToolsWildcard)
	}
	got := toolNameSet(rc.ToolsForRole("worker", all))
	if len(got) != 1 || !got["self_read"] {
		t.Errorf("строгий список: %v, want только self_read", got)
	}

	// Точные mcp_* и префиксный шаблон mcp_github_*.
	writeAgents(t, dir, `{"agents": {"worker": {"tools": ["self_read", "mcp_github_*", "mcp_other_ping"]}}}`)
	rc = load(t, dir, map[string]string{})
	got = toolNameSet(rc.ToolsForRole("worker", all))
	for _, name := range []string{"self_read", "mcp_github_create_issue", "mcp_github_get_issue", "mcp_other_ping"} {
		if !got[name] {
			t.Errorf("нет %q: %v", name, got)
		}
	}
	for _, name := range []string{"redmine_create_issue", "shell_exec", "delegate"} {
		if got[name] {
			t.Errorf("лишний %q в строгом списке: %v", name, got)
		}
	}

	// Без явного tools (встроенный worker / legacy roles.json) — прежнее поведение:
	// MCP и интеграционные тулы доступны всем ролям.
	dir2 := t.TempDir()
	rcLegacy := load(t, dir2, map[string]string{})
	if w := rcLegacy.Role("worker"); w.ToolsStrict {
		t.Error("без agents.json ToolsStrict должен быть false")
	}
	got = toolNameSet(rcLegacy.ToolsForRole("worker", all))
	for _, name := range []string{"mcp_github_create_issue", "mcp_other_ping", "redmine_create_issue"} {
		if !got[name] {
			t.Errorf("дефолт: нет %q: %v", name, got)
		}
	}
	// legacy roles.json также не включает строгий режим
	writeRoles(t, dir2, `{"roles": {"worker": {"tools": ["self_read"]}}}`)
	rcRoles := load(t, dir2, map[string]string{})
	if w := rcRoles.Role("worker"); w.ToolsStrict {
		t.Error("legacy roles.json не должен выставлять ToolsStrict")
	}
	got = toolNameSet(rcRoles.ToolsForRole("worker", all))
	if !got["mcp_other_ping"] || !got["redmine_create_issue"] || !got["self_read"] {
		t.Errorf("legacy roles.json: %v", got)
	}

	// "*" → все тулы кроме delegate (ToolsStrict=false, ToolsWildcard=true).
	dir3 := t.TempDir()
	writeAgents(t, dir3, `{"agents": {"worker": {"tools": ["*"]}}}`)
	rcAll := load(t, dir3, map[string]string{})
	wild := rcAll.Role("worker")
	if !wild.ToolsWildcard || wild.ToolsStrict {
		t.Errorf("wildcard: wildcard=%v strict=%v", wild.ToolsWildcard, wild.ToolsStrict)
	}
	got = toolNameSet(rcAll.ToolsForRole("worker", all))
	if got["delegate"] {
		t.Error("delegate не должен включаться")
	}
	if len(got) != len(all)-1 {
		t.Errorf("wildcard: %d тулов, want %d: %v", len(got), len(all)-1, got)
	}
}

// Точный интеграционный тул в строгом списке доступен, необъявленные — нет.
func TestToolsForRoleStrictExactIntegrationTool(t *testing.T) {
	all := []tools.Tool{stubTool("self_read"), stubTool("redmine_create_issue"), stubTool("evil_integration")}
	rc := &Config{Roles: map[string]*RoleConfig{
		"auditor": {Name: "auditor", Tools: []string{"self_read", "redmine_create_issue"}, ToolsStrict: true},
	}}
	got := toolNameSet(rc.ToolsForRole("auditor", all))
	if !got["self_read"] || !got["redmine_create_issue"] || got["evil_integration"] || len(got) != 2 {
		t.Errorf("exact integration: %v", got)
	}
}

// Приоритет agents.json над legacy roles.json: явный tools остаётся строгим,
// даже если roles.json пытается задать свой список.
func TestToolsStrictSurvivesLegacyMask(t *testing.T) {
	dir := t.TempDir()
	writeAgents(t, dir, `{"agents": {"worker": {"tools": ["self_read"]}}}`)
	writeRoles(t, dir, `{"roles": {"worker": {"tools": ["shell_exec", "self_read"]}}}`)
	rc := load(t, dir, map[string]string{})
	w := rc.Role("worker")
	if !w.ToolsStrict {
		t.Fatal("ToolsStrict затерялся при слиянии с roles.json")
	}
	if strings.Join(w.Tools, ",") != "self_read" {
		t.Errorf("Tools = %v, want [self_read] (agents.json важнее roles.json)", w.Tools)
	}
	all := []tools.Tool{stubTool("self_read"), stubTool("shell_exec"), stubTool("mcp_other_ping"), stubTool("redmine_create_issue")}
	got := toolNameSet(rc.ToolsForRole("worker", all))
	if len(got) != 1 || !got["self_read"] {
		t.Errorf("строгий список после слияния: %v", got)
	}
}
