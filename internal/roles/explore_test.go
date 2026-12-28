package roles

import (
	"context"
	"strings"
	"testing"

	"ares/internal/tools"
	"ares/internal/tools/builtin"
)

func builtinAllToolsForTest() []tools.Tool {
	list := []tools.Tool{}
	list = append(list, builtin.KnowledgeTools()...)
	list = append(list, builtin.SelfTools()...)
	list = append(list, builtin.EditTool())
	list = append(list, builtin.SearchTools()...)
	list = append(list, builtin.ShellTool())
	list = append(list, builtin.ShellProcessTool())
	list = append(list, builtin.WorkspaceTools()...)
	list = append(list, builtin.UsageStatsTool())
	list = append(list, builtin.WebFetchTool())
	list = append(list, builtin.ProjectsTools()...)
	list = append(list, builtin.GoSDKTool())
	list = append(list, builtin.EvolutionSetupTool())
	list = append(list, builtin.SkillsTools()...)
	list = append(list, builtin.AskUserTool())
	list = append(list, tools.Tool{Name: "self_config", Description: "runtime tool", Parameters: []byte(`{"type":"object"}`), ExecutionMode: "sequential", Execute: func(context.Context, map[string]any, tools.ToolContext) (string, error) { return "", nil }})
	return list
}

// TestExploreBuiltinRole: 8-й встроенный агент explore — read-only субагент поиска.
func TestExploreBuiltinRole(t *testing.T) {
	rc := load(t, t.TempDir(), map[string]string{})
	ex := rc.Role("explore")
	if ex == nil {
		t.Fatal("explore role missing")
	}
	if ex.Mode != ModeSubagent || ex.CanDelegate || len(ex.DelegateTo) != 0 {
		t.Errorf("explore config = %+v", ex)
	}
	if !ex.Builtin {
		t.Error("explore must be builtin")
	}
	if rc.IsPrimaryRole("explore") {
		t.Error("explore must not be primary-capable")
	}
	for _, p := range rc.PrimaryAgents() {
		if p.Name == "explore" {
			t.Error("explore must not be in PrimaryAgents")
		}
	}
	count := 0
	for _, name := range builtinOrder {
		if name == "explore" {
			count++
		}
	}
	if count != 1 {
		t.Errorf("builtinOrder has explore %d times", count)
	}
	if got := strings.Join(ex.Tools, ","); got != strings.Join(exploreTools, ",") {
		t.Errorf("explore tools = %v, want %v", ex.Tools, exploreTools)
	}
	smart := rc.Role("orchestrator_smart")
	found := false
	for _, target := range smart.DelegateTo {
		if target == "explore" {
			found = true
		}
	}
	if !found || smart.DelegateTo[len(smart.DelegateTo)-1] != "explore" {
		t.Errorf("orchestrator_smart delegate_to = %v, want explore last", smart.DelegateTo)
	}
	if strings.Join(rc.Role("orchestrator").DelegateTo, ",") != "worker,reviewer" {
		t.Errorf("orchestrator delegate_to = %v, want worker,reviewer only", rc.Role("orchestrator").DelegateTo)
	}
}

// TestExploreToolsForRoleStrictReadOnly: с реальными builtin-тулами explore получает ровно
// 8 параллельных read-only тулов и ни одного write/sequential/служебного.
func TestExploreToolsForRoleStrictReadOnly(t *testing.T) {
	rc := load(t, t.TempDir(), map[string]string{})
	all := builtinAllToolsForTest()
	got := rc.ToolsForRole("explore", all)
	names := map[string]bool{}
	for _, tl := range got {
		names[tl.Name] = true
		if BuiltinToolNames[tl.Name] && !strings.HasPrefix(tl.Name, "mcp_") {
			if tl.ExecutionMode == "sequential" {
				t.Errorf("explore tool %s is sequential", tl.Name)
			}
		}
	}
	if len(names) != len(exploreTools) {
		t.Errorf("explore builtin tools = %v, want exactly %v", names, exploreTools)
	}
	for _, want := range exploreTools {
		if !names[want] {
			t.Errorf("explore missing tool %s", want)
		}
	}
	for _, forbidden := range []string{"shell_exec", "shell_process", "edit", "self_write", "workspace_write", "delegate", "ask_user", "self_config", "self_branch", "go_sdk", "evolution_setup", "usage_stats", "web_fetch", "skill_read"} {
		if names[forbidden] {
			t.Errorf("explore must not have %s", forbidden)
		}
	}
}

// TestExplorePromptsRUEN: промпты explore/en и правило explore у orchestrator_smart.
func TestExplorePromptsRUEN(t *testing.T) {
	rc := load(t, t.TempDir(), map[string]string{})
	ru := BuildSystemPrompt(rc, "explore", PromptOptions{RootDir: "/r", KnowledgeDir: "/k", Lang: "ru"})
	en := BuildSystemPrompt(rc, "explore", PromptOptions{RootDir: "/r", KnowledgeDir: "/k", Lang: "en"})
	if strings.TrimSpace(ru) == "" || strings.TrimSpace(en) == "" || ru == en {
		t.Fatalf("explore prompts empty or not localized")
	}
	for _, want := range []string{"explore", "строго на чтение", "grep", "glob", "путь:строка", "Делегирование: недоступно", "Доступные роли: explore.", "shell_exec", "delegate"} {
		if !strings.Contains(ru, want) {
			t.Errorf("explore RU prompt missing %q:\n%s", want, ru)
		}
	}
	for _, forbid := range []string{"Доступные роли: explore, worker", "Доступные роли: explore, reviewer"} {
		if strings.Contains(ru, forbid) {
			t.Errorf("explore RU prompt must not list delegate roles: %q", forbid)
		}
	}
	for _, want := range []string{"explore", "read-only", "grep", "glob", "path:line", "Delegation: unavailable", "Available roles: explore.", "shell_exec", "delegate"} {
		if !strings.Contains(en, want) {
			t.Errorf("explore EN prompt missing %q:\n%s", want, en)
		}
	}
	smartRU := BuildSystemPrompt(rc, "orchestrator_smart", PromptOptions{RootDir: "/r", KnowledgeDir: "/k", Lang: "ru"})
	smartEN := BuildSystemPrompt(rc, "orchestrator_smart", PromptOptions{RootDir: "/r", KnowledgeDir: "/k", Lang: "en"})
	for _, want := range []string{"explore", "не более 2 раундов", "worker-very-smart", "точный файл и строку", "Доступные роли: orchestrator_smart, worker, reviewer, worker-very-smart, explore"} {
		if !strings.Contains(smartRU, want) {
			t.Errorf("smart RU prompt missing %q", want)
		}
	}
	for _, want := range []string{"explore", "at most 2 rounds", "worker-very-smart", "exact file and line", "Available roles: orchestrator_smart, worker, reviewer, worker-very-smart, explore"} {
		if !strings.Contains(smartEN, want) {
			t.Errorf("smart EN prompt missing %q", want)
		}
	}
	simple := BuildSystemPrompt(rc, "orchestrator", PromptOptions{RootDir: "/r", KnowledgeDir: "/k", Lang: "ru"})
	if strings.Contains(simple, "explore") {
		t.Errorf("simple orchestrator prompt must not mention explore:\n%s", simple)
	}
}

// TestExploreAgentsJSONIntegration: кастомная модель, disabled и delegate_to в agents.json.
func TestExploreAgentsJSONIntegration(t *testing.T) {
	dir := t.TempDir()
	writeAgents(t, dir, `{"agents": {"explore": {"model": "custom-explore-model"}}}`)
	rc := load(t, dir, map[string]string{})
	if rc.Role("explore") == nil || rc.Role("explore").Model != "custom-explore-model" {
		t.Fatalf("explore custom model = %+v", rc.Role("explore"))
	}
	if rc.Role("explore").Mode != ModeSubagent || rc.Role("explore").CanDelegate {
		t.Errorf("explore overridden config = %+v", rc.Role("explore"))
	}

	// disabled builtin explore не ломает старт из-за дефолтного delegate_to orchestrator_smart.
	dir2 := t.TempDir()
	writeAgents(t, dir2, `{"agents": {"explore": {"disabled": true}}}`)
	rc2, err := Load(testCfg(dir2, map[string]string{}), dir2, map[string]string{"ARES_LANG": "en"}, allToolNames())
	if err != nil {
		t.Fatalf("disabled explore must load: %v", err)
	}
	if rc2.Role("explore") != nil {
		t.Error("disabled explore must be removed")
	}
	for _, name := range rc2.Order {
		if name == "explore" {
			t.Errorf("Order still has explore: %v", rc2.Order)
		}
	}
	if got := strings.Join(rc2.Role("orchestrator_smart").DelegateTo, ","); got != "worker,reviewer,worker-very-smart" {
		t.Errorf("orchestrator_smart default delegate_to after explore disabled = %s", got)
	}
	if rc2.Role("orchestrator_smart") == nil || !rc2.Role("orchestrator_smart").CanDelegate {
		t.Error("orchestrator_smart must remain functional")
	}

	// Явный delegate_to на disabled роль — по-прежнему ошибка валидации.
	dir3 := t.TempDir()
	writeAgents(t, dir3, `{"agents": {"orchestrator_smart": {"delegate_to": ["explore"]}, "explore": {"disabled": true}}}`)
	if _, err := Load(testCfg(dir3, map[string]string{}), dir3, map[string]string{"ARES_LANG": "en"}, allToolNames()); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Errorf("explicit delegate_to disabled explore must fail with disabled error: %v", err)
	}

	// Явный delegate_to на активный explore проходит.
	dir4 := t.TempDir()
	writeAgents(t, dir4, `{"agents": {"orchestrator_smart": {"delegate_to": ["explore"]}}}`)
	rc4, err := Load(testCfg(dir4, map[string]string{}), dir4, map[string]string{"ARES_LANG": "en"}, allToolNames())
	if err != nil {
		t.Fatalf("explicit delegate_to explore must load: %v", err)
	}
	if got := strings.Join(rc4.Role("orchestrator_smart").DelegateTo, ","); got != "explore" {
		t.Errorf("explicit delegate_to = %s, want explore", got)
	}
}
