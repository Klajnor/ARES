package roles

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/config"
)

func writeAgents(t *testing.T, dir, content string) string {
	t.Helper()
	path := filepath.Join(dir, "agents.json")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAgentsJSONModelStringPresetAndEffort(t *testing.T) {
	dir := t.TempDir()
	src := writeAgents(t, dir, `{
		"default_agent": "orchestrator_smart",
		"agents": {
			"orchestrator_smart": {"model": "opencode-go/kimi-k3#high"},
			"worker": {"model": "opencode-go/glm-5.3", "thinking": "low"}
		}
	}`)
	rc := load(t, dir, map[string]string{})
	if rc.Source != src {
		t.Errorf("Source = %q, want %q", rc.Source, src)
	}
	if rc.Primary != "orchestrator_smart" {
		t.Errorf("Primary = %q", rc.Primary)
	}
	smart := rc.Role("orchestrator_smart")
	if smart.Provider != "openai" || smart.Model != "kimi-k3" || smart.BaseURL != "https://opencode.ai/inference/go/openai/v1" || smart.ReasoningEffort != "high" {
		t.Errorf("smart model resolution = %+v", smart)
	}
	// thinking без #effort
	worker := rc.Role("worker")
	if worker.Provider != "openai" || worker.Model != "glm-5.3" || worker.BaseURL != "https://opencode.ai/inference/go/openai/v1" || worker.ReasoningEffort != "low" {
		t.Errorf("worker model resolution = %+v", worker)
	}
	// thinking перекрывает #variant
	writeAgents(t, dir, `{"agents": {"orchestrator_smart": {"model": "opencode-go/kimi-k3#high", "thinking": "minimal"}}}`)
	rc = load(t, dir, map[string]string{})
	if got := rc.Role("orchestrator_smart").ReasoningEffort; got != "minimal" {
		t.Errorf("thinking field must override #variant: %q", got)
	}
	// модель без "/" — только имя модели, провайдер/URL по умолчанию
	writeAgents(t, dir, `{"agents": {"worker": {"model": "plain-model"}}}`)
	rc = load(t, dir, map[string]string{})
	if w := rc.Role("worker"); w.Model != "plain-model" || w.Provider != "openai" || w.BaseURL != "https://api.deepseek.com" {
		t.Errorf("plain model = %+v", w)
	}
	// явный provider без base_url: preset-derived URL сбрасывается, применяется дефолт провайдера
	writeAgents(t, dir, `{"agents": {"orchestrator_smart": {"model": "opencode-go/kimi-k3", "provider": "anthropic"}}}`)
	rc = load(t, dir, map[string]string{})
	smart = rc.Role("orchestrator_smart")
	if smart.Provider != "anthropic" || smart.Model != "kimi-k3" || smart.BaseURL != "https://api.anthropic.com" {
		t.Errorf("explicit provider without base_url = %+v", smart)
	}
	// явный base_url по-прежнему выигрывает
	writeAgents(t, dir, `{"agents": {"orchestrator_smart": {"model": "opencode-go/kimi-k3", "provider": "anthropic", "base_url": "https://explicit.example/v1"}}}`)
	rc = load(t, dir, map[string]string{})
	if smart := rc.Role("orchestrator_smart"); smart.BaseURL != "https://explicit.example/v1" {
		t.Errorf("explicit base_url must win: %+v", smart)
	}
}

func TestAgentsJSONModelObjectAndExplicitOverrides(t *testing.T) {
	dir := t.TempDir()
	writeAgents(t, dir, `{
		"agents": {
			"orchestrator_smart": {
				"model": {"preset": "opencode-go", "model": "kimi-k3", "thinking": "medium"},
				"provider": "anthropic",
				"base_url": "https://override.example/v1/"
			},
			"worker": {"model": {"model": "gpt-4.1", "thinking": "high"}},
			"reviewer": {"model": null},
			"build": {"model": {"preset": "anthropic", "model": "claude-sonnet-4-5", "thinking": "low"}}
		}
	}`)
	rc := load(t, dir, map[string]string{})
	smart := rc.Role("orchestrator_smart")
	if smart.Provider != "anthropic" || smart.BaseURL != "https://override.example/v1" || smart.Model != "kimi-k3" || smart.ReasoningEffort != "medium" {
		t.Errorf("explicit provider/base_url must override preset: %+v", smart)
	}
	worker := rc.Role("worker")
	if worker.Model != "gpt-4.1" || worker.Provider != "openai" || worker.BaseURL != "https://api.deepseek.com" || worker.ReasoningEffort != "high" {
		t.Errorf("object without preset = %+v", worker)
	}
	if rev := rc.Role("reviewer"); rev.Model != "deepseek-flash" {
		t.Errorf("null model should keep default: %+v", rev)
	}
	// object model + thinking overrides #max
	if b := rc.Role("build"); b.Provider != "anthropic" || b.Model != "claude-sonnet-4-5" || b.ReasoningEffort != "low" {
		t.Errorf("object thinking override = %+v", b)
	}
}

func TestAgentsJSONCustomProviderFromModelsJSON(t *testing.T) {
	dir := t.TempDir()
	models := `{"providers": {"myprov": {"name": "My", "api": "openai", "baseUrl": "https://my.example/v1", "models": [{"id": "m1"}]}}}`
	if err := os.WriteFile(filepath.Join(dir, "models.json"), []byte(models), 0o644); err != nil {
		t.Fatal(err)
	}
	writeAgents(t, dir, `{"agents": {"worker": {"model": "myprov/m1#low"}}}`)
	rc := load(t, dir, map[string]string{})
	w := rc.Role("worker")
	if w.Provider != "openai" || w.BaseURL != "https://my.example/v1" || w.Model != "m1" || w.ReasoningEffort != "low" {
		t.Errorf("custom models.json preset = %+v", w)
	}
}

func TestAgentsJSONCustomAgentDefaultsAndDisable(t *testing.T) {
	dir := t.TempDir()
	writeAgents(t, dir, `{
		"default_agent": "researcher",
		"agents": {
			"researcher": {
				"description": "Researcher",
				"system": "You are researcher.",
				"tools": ["self_read", "knowledge_search"],
				"can_delegate": true
			},
			"hidden_helper": {
				"system": "You are helper.",
				"tools": ["self_list"],
				"hidden": true
			},
			"build": {"disabled": true},
			"temporary": {"disabled": true, "system": "x", "tools": ["*"]}
		}
	}`)
	rc := load(t, dir, map[string]string{})
	if rc.Role("build") != nil {
		t.Error("disabled builtin build must be removed")
	}
	if rc.Role("temporary") != nil {
		t.Error("disabled custom agent must be removed")
	}
	if strings.Contains(strings.Join(rc.Order, ","), "build") || strings.Contains(strings.Join(rc.Order, ","), "temporary") {
		t.Errorf("disabled agents leaked into Order: %v", rc.Order)
	}
	res := rc.Role("researcher")
	if res == nil || res.Mode != ModePrimary || res.SystemPrompt != "You are researcher." {
		t.Fatalf("researcher = %+v", res)
	}
	if strings.Join(res.Tools, ",") != "self_read,knowledge_search" {
		t.Errorf("researcher tools = %v", res.Tools)
	}
	// can_delegate без delegate_to → все остальные агенты с mode subagent|all
	if strings.Join(res.DelegateTo, ",") != "worker,reviewer,worker-very-smart,explore" {
		t.Errorf("researcher default delegate_to = %v", res.DelegateTo)
	}
	// hidden остаётся в Roles, но не в PrimaryAgents
	if rc.Role("hidden_helper") == nil || !rc.Role("hidden_helper").Hidden {
		t.Errorf("hidden_helper = %+v", rc.Role("hidden_helper"))
	}
	if rc.Primary != "researcher" {
		t.Errorf("Primary = %q", rc.Primary)
	}
	primaries := rc.PrimaryAgents()
	for _, p := range primaries {
		if p.Name == "hidden_helper" {
			t.Error("hidden agent must not be in PrimaryAgents")
		}
	}
	wantOrder := []string{"orchestrator_smart", "orchestrator", "plan", "worker", "reviewer", "worker-very-smart", "explore", "hidden_helper", "researcher"}
	if strings.Join(rc.Order, ",") != strings.Join(wantOrder, ",") {
		t.Errorf("Order = %v, want %v", rc.Order, wantOrder)
	}
	// PrimaryAgents упорядочен и содержит только primary|all и не hidden
	got := make([]string, 0, len(primaries))
	for _, p := range primaries {
		got = append(got, p.Name)
	}
	if strings.Join(got, ",") != "orchestrator_smart,orchestrator,plan,researcher" {
		t.Errorf("PrimaryAgents = %v", got)
	}
}

func TestAgentsJSONValidationErrors(t *testing.T) {
	dir := t.TempDir()
	cfg := testCfg(dir, map[string]string{})
	cases := []struct {
		name    string
		body    string
		wantSub string
	}{
		{"invalid json", `{not json`, "invalid JSON"},
		{"unknown field", `{"agents": {"worker": {"nope": 1}}}`, "invalid JSON"},
		{"invalid model type", `{"agents": {"worker": {"model": 123}}}`, "invalid model"},
		{"empty model string", `{"agents": {"worker": {"model": "  "}}}`, "invalid model"},
		{"invalid mode", `{"agents": {"worker": {"mode": "wat"}}}`, "invalid mode"},
		{"unknown preset", `{"agents": {"worker": {"model": "ghost/model"}}}`, "unknown model preset"},
		{"invalid thinking", `{"agents": {"worker": {"thinking": "turbo"}}}`, "invalid thinking"},
		{"invalid model effort", `{"agents": {"worker": {"model": "opencode-go/kimi-k3#turbo"}}}`, "invalid thinking"},
		{"custom without system", `{"agents": {"newone": {"tools": ["*"]}}}`, "system is required"},
		{"custom without tools", `{"agents": {"newone": {"system": "x"}}}`, "tools is required"},
		{"invalid name slash", `{"agents": {"bad/name": {"system": "x", "tools": ["*"]}}}`, "invalid agent name"},
		{"invalid name space", `{"agents": {"bad name": {"system": "x", "tools": ["*"]}}}`, "invalid agent name"},
		{"delegate to primary", `{"agents": {"orchestrator_smart": {"delegate_to": ["build"]}}}`, "must be subagent or all"},
		{"delegate to unknown", `{"agents": {"orchestrator_smart": {"delegate_to": ["ghost"]}}}`, "unknown role"},
		{"delegate to disabled", `{"agents": {"orchestrator_smart": {"delegate_to": ["worker"]}, "worker": {"disabled": true}}}`, "disabled"},
		{"default agent missing", `{"default_agent": "ghost", "agents": {}}`, "not found"},
		{"default agent disabled", `{"default_agent": "worker", "agents": {"worker": {"disabled": true}}}`, "disabled"},
		{"default agent hidden", `{"default_agent": "build", "agents": {"build": {"hidden": true}}}`, "hidden"},
		{"default agent subagent", `{"default_agent": "worker", "agents": {}}`, "must be primary or all"},
		{"new agent unknown tool", `{"agents": {"newone": {"system": "x", "tools": ["no_such"]}}}`, "unknown tool"},
		{"delegate in tools", `{"agents": {"newone": {"system": "x", "tools": ["delegate"]}}}`, "can_delegate"},
		{"max steps negative", `{"agents": {"worker": {"max_steps": -1}}}`, "max_steps"},
		{"steps alias negative", `{"agents": {"worker": {"steps": -1}}}`, "max_steps"},
		{"invalid provider", `{"agents": {"worker": {"provider": "bad"}}}`, "invalid provider"},
	}
	for _, tc := range cases {
		writeAgents(t, dir, tc.body)
		if _, err := Load(cfg, dir, map[string]string{}, allToolNames()); err == nil || !strings.Contains(err.Error(), tc.wantSub) {
			t.Errorf("%s: want error containing %q, got %v", tc.name, tc.wantSub, err)
		}
	}
	// русская локализация
	writeAgents(t, dir, `{"agents": {"worker": {"mode": "wat"}}}`)
	if _, err := Load(cfg, dir, map[string]string{"ARES_LANG": "ru"}, allToolNames()); err == nil || !strings.Contains(err.Error(), "некорректный режим") {
		t.Errorf("ru mode error = %v", err)
	}
}

func TestAgentsJSONStepsAlias(t *testing.T) {
	dir := t.TempDir()
	writeAgents(t, dir, `{"agents": {"worker": {"steps": 9}}}`)
	rc := load(t, dir, map[string]string{})
	if got := rc.Role("worker").MaxSteps; got != 9 {
		t.Errorf("steps alias MaxSteps = %d, want 9", got)
	}
}

func TestAgentsJSONStepsZeroUnlimited(t *testing.T) {
	dir := t.TempDir()
	writeAgents(t, dir, `{"agents": {"worker": {"max_steps": 0}}}`)
	rc := load(t, dir, map[string]string{})
	if got := rc.Role("worker").MaxSteps; got != 0 {
		t.Errorf("max_steps=0 MaxSteps = %d, want 0 (без ограничения)", got)
	}
	if got := rc.Role("reviewer").MaxSteps; got != 25 {
		t.Errorf("reviewer MaxSteps = %d, want 25 (наследует глобальный)", got)
	}
	writeAgents(t, dir, `{"agents": {"worker": {"steps": 0}}}`)
	if got := load(t, dir, map[string]string{}).Role("worker").MaxSteps; got != 0 {
		t.Errorf("steps alias 0 MaxSteps = %d, want 0", got)
	}
}

func TestAgentsJSONEnvOverridesAndLegacyRolesPrecedence(t *testing.T) {
	dir := t.TempDir()
	writeAgents(t, dir, `{
		"agents": {
			"orchestrator_smart": {"model": "opencode-go/kimi-k3#high", "thinking": "high"},
			"code-reviewer": {"system": "Reviewer.", "tools": ["self_read"], "model": "file-cr-model"}
		}
	}`)
	// roles.json legacy: переопределяет встроенного (ниже agents.json), но не добавляет новых
	writeRoles(t, dir, `{
		"primary": "orchestrator_smart",
		"max_delegation_depth": 2,
		"replace_defaults": true,
		"roles": {
			"worker": {"model": "legacy-worker-model", "max_steps": 5},
			"orchestrator_smart": {"model": "legacy-smart-model"},
			"legacy_only": {"system_prompt": "x", "tools": ["self_read"]}
		}
	}`)
	rc := load(t, dir, map[string]string{
		"ARES_ORCHESTRATOR_SMART_MODEL":            "env-smart-model",
		"ARES_ORCHESTRATOR_SMART_REASONING_EFFORT": "low",
		"ARES_CODE_REVIEWER_MODEL":                 "env-cr-model",
	})
	if rc.Role("legacy_only") != nil {
		t.Error("roles.json must not add agents when agents.json exists")
	}
	if rc.MaxDelegationDepth != 2 {
		t.Errorf("max_delegation_depth from roles.json = %d", rc.MaxDelegationDepth)
	}
	smart := rc.Role("orchestrator_smart")
	if smart.Model != "env-smart-model" || smart.ReasoningEffort != "low" {
		t.Errorf("env must beat agents.json: %+v", smart)
	}
	// без env: agents.json model (пресет) важнее roles.json legacy model
	rc = load(t, dir, map[string]string{})
	smart = rc.Role("orchestrator_smart")
	if smart.Model != "kimi-k3" || smart.Provider != "openai" || smart.BaseURL != "https://opencode.ai/inference/go/openai/v1" || smart.ReasoningEffort != "high" {
		t.Errorf("agents.json must beat roles.json: %+v", smart)
	}
	worker := rc.Role("worker")
	if worker.Model != "legacy-worker-model" || worker.MaxSteps != 5 {
		t.Errorf("roles.json should override builtin fields when agents.json does not set them: %+v", worker)
	}
	cr := rc.Role("code-reviewer")
	if cr == nil || cr.Model != "file-cr-model" {
		t.Errorf("custom agent = %+v", cr)
	}
	// env для кастомного агента по generic-префиксу
	rc = load(t, dir, map[string]string{"ARES_CODE_REVIEWER_MODEL": "env-cr-model"})
	if got := rc.Role("code-reviewer").Model; got != "env-cr-model" {
		t.Errorf("custom agent env override = %q, want env-cr-model", got)
	}
}

func TestAgentsFileLookup(t *testing.T) {
	dir := t.TempDir()
	cfg := testCfg(dir, map[string]string{})
	// ARES_AGENTS_FILE отсутствует → ошибка
	if _, err := Load(cfg, dir, map[string]string{"ARES_AGENTS_FILE": "missing.json"}, allToolNames()); err == nil || !strings.Contains(err.Error(), "ARES_AGENTS_FILE") {
		t.Errorf("missing ARES_AGENTS_FILE: %v", err)
	}
	// относительный ARES_AGENTS_FILE от settingsDir
	sub := filepath.Join(dir, "configs")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "my-agents.json"), []byte(`{"agents": {"worker": {"model": "rel-model"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	rc, err := Load(cfg, dir, map[string]string{"ARES_AGENTS_FILE": filepath.Join("configs", "my-agents.json")}, allToolNames())
	if err != nil {
		t.Fatalf("relative ARES_AGENTS_FILE: %v", err)
	}
	wantSource := filepath.Join(dir, "configs", "my-agents.json")
	if rc.Source != wantSource || rc.Role("worker").Model != "rel-model" {
		t.Errorf("Source=%q model=%q", rc.Source, rc.Role("worker").Model)
	}
	// dataDir/agents.json fallback
	dir2 := t.TempDir()
	cfg2 := testCfg(dir2, map[string]string{})
	dataDir := filepath.Join(dir2, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dataFile := filepath.Join(dataDir, "agents.json")
	if err := os.WriteFile(dataFile, []byte(`{"agents": {"worker": {"model": "data-model"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	rc2 := load(t, dir2, map[string]string{})
	_ = cfg2
	if rc2.Source != dataFile || rc2.Role("worker").Model != "data-model" {
		t.Errorf("dataDir agents.json: source=%q model=%q", rc2.Source, rc2.Role("worker").Model)
	}
	// settingsDir/agents.json важнее dataDir
	rootFile := writeAgents(t, dir2, `{"agents": {"worker": {"model": "root-model"}}}`)
	rc2 = load(t, dir2, map[string]string{})
	if rc2.Source != rootFile || rc2.Role("worker").Model != "root-model" {
		t.Errorf("settingsDir agents.json: source=%q model=%q", rc2.Source, rc2.Role("worker").Model)
	}
}

func TestAgentsLegacyPrimaryModeValidation(t *testing.T) {
	dir := t.TempDir()
	writeRoles(t, dir, `{"primary": "worker", "roles": {"worker": {"max_steps": 3}}}`)
	cfg := testCfg(dir, map[string]string{})
	if _, err := Load(cfg, dir, map[string]string{}, allToolNames()); err == nil || !strings.Contains(err.Error(), "mode") {
		t.Errorf("legacy primary in subagent mode must fail: %v", err)
	}
}

func TestAgentPromptEscalationAndSimpleOrchestrator(t *testing.T) {
	dir := t.TempDir()
	rc := load(t, dir, map[string]string{"ARES_LANG": "ru"})
	opts := PromptOptions{RootDir: "/r", KnowledgeDir: "/k", Lang: "ru"}

	smart := BuildSystemPrompt(rc, "orchestrator_smart", opts)
	for _, want := range []string{"Ты — умный помощник-программист внутри ARES (АРЭС)", "Твоя роль — orchestrator_smart,", "не более 2 раундов", "worker-very-smart", "reviewer", "delegate", "точный файл и строку", "Контекст АРЭС:", "Доступные роли: orchestrator_smart, worker, reviewer, worker-very-smart"} {
		if !strings.Contains(smart, want) {
			t.Errorf("smart prompt не содержит %q:\n%s", want, smart)
		}
	}
	// Evolution=false: эволюционных инструкций в промпте нет.
	for _, bad := range []string{"self_branch", "self_push", "self_merge", "self_trial", "evolution_setup", "Пересборка", "Эволюция АРЭС"} {
		if strings.Contains(strings.ToLower(smart), strings.ToLower(bad)) {
			t.Errorf("prompt без Evolution не должен содержать %q:\n%s", bad, smart)
		}
	}
	simple := BuildSystemPrompt(rc, "orchestrator", opts)
	if strings.Contains(simple, "worker-very-smart") {
		t.Errorf("simple orchestrator prompt must not mention worker-very-smart:\n%s", simple)
	}
	for _, want := range []string{"Твоя роль — orchestrator,", "не более 2 раундов", "остановись", "точный файл и строку", "reviewer", "worker", "Контекст АРЭС:", "Доступные роли: orchestrator, worker, reviewer", "Делегирование: через delegate можно поручать ролям: worker, reviewer."} {
		if !strings.Contains(simple, want) {
			t.Errorf("simple orchestrator prompt не содержит %q:\n%s", want, simple)
		}
	}
	evoOpts := opts
	evoOpts.Evolution = true
	smartEvo := BuildSystemPrompt(rc, "orchestrator_smart", evoOpts)
	for _, want := range []string{"self_branch", "self_push", "self_merge", "self_trial", "evolution_setup", "Пересборка", "orchestrator_smart, orchestrator, plan, reviewer и explore self_branch только для current/list", "эволюция позволяет АРЭС быстрее развиваться"} {
		if !strings.Contains(smartEvo, want) {
			t.Errorf("smart prompt с Evolution не содержит %q:\n%s", want, smartEvo)
		}
	}
	if simpleEvo := BuildSystemPrompt(rc, "orchestrator", evoOpts); strings.Contains(simpleEvo, "worker-very-smart") {
		t.Errorf("simple orchestrator prompt с Evolution не должен упоминать worker-very-smart:\n%s", simpleEvo)
	}
	if rc.Role("orchestrator").CanDelegate != true || strings.Join(rc.Role("orchestrator").DelegateTo, ",") != "worker,reviewer" {
		t.Errorf("simple orchestrator delegate config = %+v", rc.Role("orchestrator"))
	}
	enSimple := BuildSystemPrompt(rc, "orchestrator", PromptOptions{RootDir: "/r", KnowledgeDir: "/k", Lang: "en"})
	if strings.Contains(enSimple, "worker-very-smart") || !strings.Contains(enSimple, "Your role is orchestrator,") || !strings.Contains(enSimple, "stop and return") || !strings.Contains(enSimple, "You are a coding assistant running inside ARES, a coding agent harness.") {
		t.Errorf("simple orchestrator EN prompt:\n%s", enSimple)
	}
	// Новые правила оркестраторов: точечные правки и тесты разрешены, но основную работу
	// делегируют воркеру; старые запреты на редактирование убраны.
	if !strings.Contains(smart, "точечно править") || !strings.Contains(smart, "отдавай задачу на реализацию воркеру через delegate") {
		t.Errorf("smart prompt должен разрешать точечные правки и требовать делегировать реализацию:\n%s", smart)
	}
	if strings.Contains(smart, "не создавать, менять и удалять файлы") {
		t.Errorf("smart prompt не должен содержать старый запрет редактирования:\n%s", smart)
	}
	if !strings.Contains(simple, "точечно править") || !strings.Contains(simple, "отдавай задачу") {
		t.Errorf("simple prompt должен разрешать точечные правки и требовать делегировать реализацию:\n%s", simple)
	}
	if strings.Contains(simple, "worker-very-smart") || strings.Contains(simple, "не создавать, менять и удалять файлы") {
		t.Errorf("simple prompt содержит запрещённые фразы:\n%s", simple)
	}
	enSmart := BuildSystemPrompt(rc, "orchestrator_smart", PromptOptions{RootDir: "/r", KnowledgeDir: "/k", Lang: "en"})
	if !strings.Contains(enSmart, "make targeted edits (edit)") || !strings.Contains(enSmart, "delegate implementation to the worker via delegate") {
		t.Errorf("smart EN prompt должен разрешать точечные правки и требовать делегировать:\n%s", enSmart)
	}
	if strings.Contains(enSmart, "must not create, modify or delete files") {
		t.Errorf("smart EN prompt не должен содержать старый запрет редактирования:\n%s", enSmart)
	}
	if !strings.Contains(enSimple, "targeted edits") || !strings.Contains(enSimple, "delegate implementation to the worker") {
		t.Errorf("simple EN prompt должен разрешать точечные правки и требовать делегировать:\n%s", enSimple)
	}
	if strings.Contains(enSimple, "must not create, modify or delete") {
		t.Errorf("simple EN prompt не должен содержать старый запрет редактирования:\n%s", enSimple)
	}
}

func TestBuildAndPlanAgents(t *testing.T) {
	dir := t.TempDir()
	rc := load(t, dir, map[string]string{})
	opts := PromptOptions{RootDir: "/r", KnowledgeDir: "/k", WorkspaceDir: "/ws", Lang: "en", Evolution: true}

	build := rc.Role("build")
	if build == nil || build.CanDelegate || build.Mode != ModePrimary || len(build.DelegateTo) != 0 {
		t.Fatalf("build config = %+v", build)
	}
	for _, tool := range []string{"self_read", "self_write", "self_checks", "self_commit", "self_push", "self_merge", "self_trial", "workspace_write", "knowledge_write", "task_set_projects", "task_set_status", "ask_user"} {
		if !containsString(build.Tools, tool) {
			t.Errorf("build tools missing %s", tool)
		}
	}
	if containsString(build.Tools, "delegate") {
		t.Error("build must not list delegate")
	}
	buildPrompt := BuildSystemPrompt(rc, "build", opts)
	for _, want := range []string{"Your role is build,", "AGENTS.md", "workspace_write", "self_write", "self_checks", "secrets", "ARES context:", "/ws", "/k", "evolution branch", "explicit user request/consent", "Never commit broken code", "Direct commits to main/master for evolution are forbidden", "Before push/merge the working tree must be clean", "changelog.md"} {
		if !strings.Contains(buildPrompt, want) {
			t.Errorf("build prompt missing %q:\n%s", want, buildPrompt)
		}
	}
	if strings.Contains(buildPrompt, "Your role is orchestrator") {
		t.Error("build prompt must be its own")
	}
	if rc.Role("build").CanDelegate {
		t.Error("build cannot delegate")
	}
	ruBuild := BuildSystemPrompt(rc, "build", PromptOptions{RootDir: "/r", KnowledgeDir: "/k", Lang: "ru", Evolution: true})
	for _, want := range []string{"Твоя роль — build,", "AGENTS.md", "секреты", "ветку эволюции", "Прямые коммиты в main/master для эволюции запрещены", "только по явной просьбе/согласию пользователя", "Никогда не коммить сломанный код", "changelog.md"} {
		if !strings.Contains(ruBuild, want) {
			t.Errorf("build RU prompt missing %q:\n%s", want, ruBuild)
		}
	}

	plan := rc.Role("plan")
	if plan == nil || plan.CanDelegate || plan.Mode != ModePrimary || len(plan.DelegateTo) != 0 {
		t.Fatalf("plan config = %+v", plan)
	}
	for _, forbidden := range []string{"self_write", "workspace_write", "edit", "self_commit", "self_push", "self_merge", "self_trial", "task_set_projects", "task_set_status", "knowledge_write", "delegate"} {
		if containsString(plan.Tools, forbidden) {
			t.Errorf("plan must not have %s (tools=%v)", forbidden, plan.Tools)
		}
	}
	planPrompt := BuildSystemPrompt(rc, "plan", opts)
	for _, want := range []string{"Your role is plan,", "read-only", "NEVER modify files", "ARES context:", "/ws"} {
		if !strings.Contains(planPrompt, want) {
			t.Errorf("plan prompt missing %q:\n%s", want, planPrompt)
		}
	}
	ruPlan := BuildSystemPrompt(rc, "plan", PromptOptions{RootDir: "/r", KnowledgeDir: "/k", Lang: "ru"})
	if !strings.Contains(ruPlan, "Твоя роль — plan,") || !strings.Contains(ruPlan, "НИКОГДА не изменяй") {
		t.Errorf("plan RU prompt:\n%s", ruPlan)
	}
	// tools matrix: plan uses read-only reviewer set + ask_user
	for _, tool := range []string{"self_read", "self_list", "self_checks", "shell_exec", "knowledge_read", "workspace_read", "ask_user"} {
		if !containsString(plan.Tools, tool) {
			t.Errorf("plan tools missing %s", tool)
		}
	}
	// ask_user — только у основных агентов
	for _, role := range []string{"orchestrator_smart", "orchestrator", "build", "plan"} {
		if !containsString(rc.Role(role).Tools, "ask_user") {
			t.Errorf("%s tools missing ask_user", role)
		}
	}
	for _, role := range []string{"worker", "reviewer", "worker-very-smart", "explore"} {
		if containsString(rc.Role(role).Tools, "ask_user") {
			t.Errorf("%s must not have ask_user", role)
		}
	}
	if !BuiltinToolNames["ask_user"] {
		t.Error("ask_user должен быть в BuiltinToolNames")
	}
}

func containsString(list []string, item string) bool {
	for _, v := range list {
		if v == item {
			return true
		}
	}
	return false
}

func TestAgentsJSONWithOnlyRolesLegacyReplaceStillWorks(t *testing.T) {
	dir := t.TempDir()
	// roles.json без agents.json: replace_defaults по-прежнему работает
	writeRoles(t, dir, `{"replace_defaults": true, "primary": "solo", "roles": {"solo": {"system_prompt": "solo", "tools": ["self_read"]}}}`)
	rc := load(t, dir, map[string]string{})
	if len(rc.Order) != 1 || rc.Order[0] != "solo" || rc.Primary != "solo" {
		t.Errorf("legacy replace_defaults = %v / %q", rc.Order, rc.Primary)
	}
	if rc.Role("orchestrator_smart") != nil {
		t.Error("builtins must be replaced")
	}
}

func TestHiddenSubagentExcludedFromDefaultDelegateTo(t *testing.T) {
	dir := t.TempDir()
	writeAgents(t, dir, `{
		"agents": {
			"hidden_worker": {"system": "hidden", "tools": ["self_read"], "mode": "subagent", "hidden": true},
			"lead": {"system": "lead", "tools": ["self_read"], "can_delegate": true},
			"explicit_lead": {"system": "lead2", "tools": ["self_read"], "can_delegate": true, "delegate_to": ["hidden_worker"]}
		}
	}`)
	rc := load(t, dir, map[string]string{})
	lead := rc.Role("lead")
	if containsString(lead.DelegateTo, "hidden_worker") {
		t.Errorf("hidden agent must not be in default delegate_to: %v", lead.DelegateTo)
	}
	if !containsString(lead.DelegateTo, "worker") {
		t.Errorf("lead default delegate_to = %v", lead.DelegateTo)
	}
	if !containsString(rc.Role("explicit_lead").DelegateTo, "hidden_worker") {
		t.Errorf("explicit delegate_to to hidden agent must be allowed: %v", rc.Role("explicit_lead").DelegateTo)
	}
}

func TestAgentsJSONCustomAgentLegacyRolesOverridePrecedence(t *testing.T) {
	dir := t.TempDir()
	writeAgents(t, dir, `{
		"agents": {
			"researcher": {
				"description": "from agents",
				"system": "Researcher system.",
				"tools": ["self_read"],
				"model": "agents-model"
			},
			"helper": {
				"system": "Helper system.",
				"tools": ["self_list"]
			}
		}
	}`)
	writeRoles(t, dir, `{
		"roles": {
			"researcher": {"description": "from roles", "model": "roles-model", "max_steps": 7},
			"helper": {"description": "helper from roles", "model": "helper-roles-model"},
			"unknown_legacy": {"system_prompt": "x", "tools": ["self_read"]}
		}
	}`)
	rc := load(t, dir, map[string]string{})
	if rc.Role("unknown_legacy") != nil {
		t.Error("roles.json must not add agents when agents.json exists")
	}
	res := rc.Role("researcher")
	if res.Model != "agents-model" || res.Description != "from agents" || res.MaxSteps != 7 {
		t.Errorf("agents.json fields must win over roles.json, roles fills others: %+v", res)
	}
	helper := rc.Role("helper")
	if helper.Model != "helper-roles-model" || helper.Description != "helper from roles" || helper.SystemPrompt != "Helper system." {
		t.Errorf("roles.json should fill fields not set by agents.json: %+v", helper)
	}
}

func TestAgentsDefaultPrimaryIsSmart(t *testing.T) {
	rc := load(t, t.TempDir(), map[string]string{})
	if rc.Primary != string(config.RoleOrchestratorSmart) {
		t.Errorf("default primary = %q", rc.Primary)
	}
	if got := rc.PrimaryRole(); got == nil || got.Name != "orchestrator_smart" || got.Mode != ModePrimary {
		t.Errorf("PrimaryRole = %+v", got)
	}
}
