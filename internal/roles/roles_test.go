package roles

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/config"
	"ares/internal/security"
	"ares/internal/tools"
)

func stubTool(name string) tools.Tool {
	return tools.Tool{
		Name:    name,
		Execute: func(context.Context, map[string]any, tools.ToolContext) (string, error) { return "", nil },
	}
}

func allToolNames() []string {
	names := []string{}
	for name := range BuiltinToolNames {
		names = append(names, name)
	}
	names = append(names, "redmine_issues")
	return names
}

func testCfg(dir string, env map[string]string) *config.Config {
	base := map[string]string{"AI_API_KEY": "sk-global", "ARES_DATA_DIR": "./data", "ARES_MAX_STEPS": "25"}
	for k, v := range env {
		base[k] = v
	}
	cfg := config.LoadConfig(base, dir)
	return &cfg
}

func load(t *testing.T, dir string, env map[string]string) *Config {
	t.Helper()
	cfg := testCfg(dir, env)
	rc, err := Load(cfg, dir, env, allToolNames())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return rc
}

func TestLoadDefaultsNoFile(t *testing.T) {
	dir := t.TempDir()
	rc := load(t, dir, map[string]string{})
	if rc.Source != "" {
		t.Errorf("Source = %q, want пусто", rc.Source)
	}
	if rc.Primary != "orchestrator_smart" || rc.MaxDelegationDepth != 1 {
		t.Errorf("primary/depth = %q/%d", rc.Primary, rc.MaxDelegationDepth)
	}
	if strings.Join(rc.Order, ",") != "orchestrator_smart,orchestrator,build,plan,worker,reviewer,worker-very-smart,explore" {
		t.Errorf("Order = %v", rc.Order)
	}
	smart := rc.Role("orchestrator_smart")
	if !smart.CanDelegate || strings.Join(smart.DelegateTo, ",") != "worker,reviewer,worker-very-smart,explore" || smart.Mode != ModePrimary {
		t.Errorf("orchestrator_smart = %+v", smart)
	}
	if orch := rc.Role("orchestrator"); !orch.CanDelegate || strings.Join(orch.DelegateTo, ",") != "worker,reviewer" || orch.Mode != ModePrimary {
		t.Errorf("orchestrator delegate = %+v", orch)
	}
	if smart.Model != "deepseek-flash" || smart.BaseURL != "https://api.deepseek.com" || smart.APIKey != "sk-global" || smart.MaxSteps != 25 {
		t.Errorf("orchestrator_smart resolved = %+v", smart)
	}
	for _, name := range []string{"build", "plan", "worker", "reviewer", "worker-very-smart", "explore"} {
		if rc.Role(name).CanDelegate {
			t.Errorf("%s can_delegate по умолчанию должен быть false", name)
		}
	}
	for _, name := range []string{"build", "plan"} {
		if rc.Role(name).Mode != ModePrimary {
			t.Errorf("%s mode = %q, want primary", name, rc.Role(name).Mode)
		}
	}
	for _, name := range []string{"worker", "reviewer", "worker-very-smart", "explore"} {
		if rc.Role(name).Mode != ModeSubagent {
			t.Errorf("%s mode = %q, want subagent", name, rc.Role(name).Mode)
		}
	}
	if rc.IsPrimaryRole("explore") {
		t.Error("explore must not be a primary role")
	}
	if rc.Role("worker").SystemPrompt != "" || rc.Role("orchestrator_smart").SystemPrompt != "" {
		t.Error("у дефолтных ролей не должно быть пользовательского system_prompt")
	}
	primaries := rc.PrimaryAgents()
	gotPrimaries := make([]string, 0, len(primaries))
	for _, rc := range primaries {
		gotPrimaries = append(gotPrimaries, rc.Name)
	}
	if strings.Join(gotPrimaries, ",") != "orchestrator_smart,orchestrator,build,plan" {
		t.Errorf("PrimaryAgents = %v", gotPrimaries)
	}
}

func writeRoles(t *testing.T, dir, content string) string {
	t.Helper()
	path := filepath.Join(dir, "roles.json")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestMergePartialOverride(t *testing.T) {
	dir := t.TempDir()
	writeRoles(t, dir, `{
		"roles": {
			"worker": {
				"model": "file-model",
				"system_prompt": "Ты — свой worker.",
				"tools": ["self_read", "self_list"],
				"max_steps": 7,
				"delegate_to": ["reviewer"]
			}
		}
	}`)
	rc := load(t, dir, map[string]string{})
	if rc.Source != filepath.Join(dir, "roles.json") {
		t.Errorf("Source = %q", rc.Source)
	}
	if rc.Primary != "orchestrator_smart" || len(rc.Order) != 8 {
		t.Errorf("merge не должен менять primary/набор ролей: %q %v", rc.Primary, rc.Order)
	}
	worker := rc.Role("worker")
	if worker.Model != "file-model" || worker.MaxSteps != 7 || worker.SystemPrompt != "Ты — свой worker." {
		t.Errorf("worker = %+v", worker)
	}
	if strings.Join(worker.Tools, ",") != "self_read,self_list" || worker.ToolsWildcard {
		t.Errorf("worker tools = %v", worker.Tools)
	}
	if worker.CanDelegate || strings.Join(worker.DelegateTo, ",") != "reviewer" {
		t.Errorf("worker delegate = %v / %v", worker.CanDelegate, worker.DelegateTo)
	}
	if worker.BaseURL != "https://api.deepseek.com" || worker.APIKey != "sk-global" {
		t.Errorf("worker fallback base/key = %+v", worker)
	}
	// встроенные роли не затронуты
	if rc.Role("reviewer").Model != "deepseek-flash" || rc.Role("orchestrator_smart").Model != "deepseek-flash" {
		t.Error("другие роли не должны меняться")
	}

	// кастомный промпт + runtime-блок
	prompt := BuildSystemPrompt(rc, "worker", PromptOptions{RootDir: "/root", KnowledgeDir: "/kb", RepoInfo: "ARES собран из GitHub-репозитория fork/ares", Lang: "ru"})
	for _, want := range []string{"Ты — свой worker.", "Контекст АРЭС:", "Корень АРЭС (его собственный код): /root", "Хранилище знаний: /kb", "ARES собран из GitHub-репозитория fork/ares", "Доступные роли: worker", "Делегирование: недоступно"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("промпт не содержит %q:\n%s", want, prompt)
		}
	}

	// тулы: только указанные встроенные + интеграционные
	all := []tools.Tool{}
	for _, name := range allToolNames() {
		all = append(all, stubTool(name))
	}
	got := map[string]bool{}
	for _, tool := range rc.ToolsForRole("worker", all) {
		got[tool.Name] = true
	}
	if !got["self_read"] || !got["self_list"] || !got["redmine_issues"] {
		t.Errorf("ожидались self_read/self_list/redmine_issues: %v", got)
	}
	for _, forbidden := range []string{"self_write", "self_commit", "delegate", "shell_exec"} {
		if got[forbidden] {
			t.Errorf("не должно быть %s", forbidden)
		}
	}
}

func TestNewCustomRolePrimaryAndDelegation(t *testing.T) {
	dir := t.TempDir()
	writeRoles(t, dir, `{
		"primary": "researcher",
		"roles": {
			"researcher": {
				"description": "Исследователь",
				"model": "res-model",
				"system_prompt": "Ты — researcher.",
				"tools": ["self_read", "self_checks", "knowledge_search"],
				"can_delegate": true,
				"delegate_to": ["worker"]
			},
			"helper": {
				"system_prompt": "Ты — helper.",
				"tools": ["self_list"]
			}
		}
	}`)
	rc := load(t, dir, map[string]string{})
	if rc.Primary != "researcher" {
		t.Errorf("Primary = %q", rc.Primary)
	}
	res := rc.Role("researcher")
	if res == nil || res.Model != "res-model" || !res.CanDelegate || strings.Join(res.DelegateTo, ",") != "worker" {
		t.Fatalf("researcher = %+v", res)
	}
	if res.MaxSteps != 25 || res.APIKey != "sk-global" {
		t.Errorf("researcher defaults = %+v", res)
	}
	// новая роль без can_delegate → пустой delegate_to; mode по умолчанию primary
	if helper := rc.Role("helper"); helper == nil || len(helper.DelegateTo) != 0 || helper.Mode != ModePrimary {
		t.Fatalf("helper = %+v", helper)
	}
	if strings.Join(rc.Order, ",") != "orchestrator_smart,orchestrator,build,plan,worker,reviewer,worker-very-smart,explore,helper,researcher" {
		t.Errorf("Order = %v", rc.Order)
	}
	prompt := BuildSystemPrompt(rc, "researcher", PromptOptions{RootDir: "/r", KnowledgeDir: "/k", Lang: "ru"})
	if !strings.HasPrefix(prompt, "Ты — researcher.") || !strings.Contains(prompt, "Делегирование: через delegate можно поручать ролям: worker.") {
		t.Errorf("prompt = %s", prompt)
	}
	enPrompt := BuildSystemPrompt(rc, "researcher", PromptOptions{RootDir: "/r", KnowledgeDir: "/k", Lang: "en"})
	if !strings.HasPrefix(enPrompt, "Ты — researcher.") || !strings.Contains(enPrompt, "Delegation: via delegate you can assign work to roles: worker.") {
		t.Errorf("пользовательский промпт не должен переводиться, а runtime-блок — на en: %s", enPrompt)
	}
}

func TestReplaceDefaults(t *testing.T) {
	dir := t.TempDir()
	writeRoles(t, dir, `{
		"replace_defaults": true,
		"primary": "alpha",
		"max_delegation_depth": 3,
		"roles": {
			"alpha": {"system_prompt": "Ты — alpha.", "tools": ["self_read"], "can_delegate": true},
			"beta": {"system_prompt": "Ты — beta.", "tools": ["*"], "mode": "subagent"}
		}
	}`)
	rc := load(t, dir, map[string]string{})
	if strings.Join(rc.Order, ",") != "alpha,beta" {
		t.Fatalf("Order = %v", rc.Order)
	}
	if rc.Role("orchestrator_smart") != nil || rc.Role("orchestrator") != nil || rc.Role("worker") != nil {
		t.Error("при replace_defaults встроенных ролей быть не должно")
	}
	if rc.Primary != "alpha" || rc.MaxDelegationDepth != 3 {
		t.Errorf("primary/depth = %q/%d", rc.Primary, rc.MaxDelegationDepth)
	}
	if strings.Join(rc.Role("alpha").DelegateTo, ",") != "beta" || !rc.Role("alpha").CanDelegate {
		t.Errorf("alpha delegate = %+v", rc.Role("alpha"))
	}
	if !rc.Role("beta").ToolsWildcard || rc.Role("beta").CanDelegate {
		t.Errorf("beta = %+v", rc.Role("beta"))
	}

	// replace_defaults без primary
	writeRoles(t, dir, `{"replace_defaults": true, "roles": {"only": {"system_prompt": "x", "tools": ["*"]}}}`)
	cfg := testCfg(dir, map[string]string{})
	if _, err := Load(cfg, dir, nil, allToolNames()); err == nil || !strings.Contains(err.Error(), "primary") {
		t.Errorf("ожидалась ошибка про primary: %v", err)
	}

	// новая роль без system_prompt/tools
	for name, body := range map[string]string{
		"без system_prompt":    `{"roles": {"newrole": {"tools": ["self_read"]}}}`,
		"без tools":            `{"roles": {"newrole": {"system_prompt": "x"}}}`,
		"пустой system_prompt": `{"roles": {"newrole": {"system_prompt": "  ", "tools": ["self_read"]}}}`,
	} {
		writeRoles(t, dir, body)
		if _, err := Load(cfg, dir, nil, allToolNames()); err == nil {
			t.Errorf("%s: ожидалась ошибка", name)
		}
	}
}

func TestWildcardAndToolsValidation(t *testing.T) {
	dir := t.TempDir()
	rc := load(t, dir, map[string]string{})
	cfg := testCfg(dir, map[string]string{})
	writeRoles(t, dir, `{"roles": {"worker": {"tools": ["*"]}}}`)
	rc = load(t, dir, map[string]string{})
	all := []tools.Tool{}
	for _, name := range allToolNames() {
		all = append(all, stubTool(name))
	}
	// "*" → все зарегистрированные, кроме delegate (при этом интеграционные тоже)
	got := map[string]bool{}
	for _, tool := range rc.ToolsForRole("worker", all) {
		got[tool.Name] = true
	}
	if !got["self_write"] || !got["self_checks"] || !got["redmine_issues"] || !got["self_branch"] {
		t.Errorf("wildcard не включил всё: %v", got)
	}
	if got["delegate"] {
		t.Error("delegate не должен включаться через '*'")
	}

	// неизвестный тул
	writeRoles(t, dir, `{"roles": {"worker": {"tools": ["self_read", "no_such_tool"]}}}`)
	if _, err := Load(cfg, dir, nil, allToolNames()); err == nil || !strings.Contains(err.Error(), "unknown tool") || !strings.Contains(err.Error(), "no_such_tool") {
		t.Errorf("ожидалась ошибка неизвестного тула: %v", err)
	}
	// русская локализация ошибок при ARES_LANG=ru
	if _, err := Load(cfg, dir, map[string]string{"ARES_LANG": "ru"}, allToolNames()); err == nil || !strings.Contains(err.Error(), "неизвестный тул") || !strings.Contains(err.Error(), "no_such_tool") {
		t.Errorf("ожидалась русская ошибка неизвестного тула: %v", err)
	}
	// MCP-тул в списке валиден даже без зарегистрированного сервера
	writeRoles(t, dir, `{"roles": {"worker": {"tools": ["self_read", "mcp_foo_bar"]}}}`)
	if rc = load(t, dir, map[string]string{}); strings.Join(rc.Role("worker").Tools, ",") != "self_read,mcp_foo_bar" {
		t.Errorf("worker tools с mcp_ = %v", rc.Role("worker").Tools)
	}
	// та же проверка для replace_defaults/новой роли
	writeRoles(t, dir, `{"replace_defaults": true, "primary": "custom", "roles": {"custom": {"system_prompt": "x", "tools": ["self_read", "mcp_foo_bar"]}}}`)
	if _, err := Load(cfg, dir, nil, allToolNames()); err != nil {
		t.Errorf("новая роль с mcp_-тулом должна загружаться: %v", err)
	}
	// неизвестный не-mcp тул по-прежнему ошибка
	writeRoles(t, dir, `{"roles": {"worker": {"tools": ["self_read", "nope_tool"]}}}`)
	if _, err := Load(cfg, dir, nil, allToolNames()); err == nil || !strings.Contains(err.Error(), "nope_tool") {
		t.Errorf("ожидалась ошибка неизвестного тула nope_tool: %v", err)
	}
	// delegate в tools запрещён
	writeRoles(t, dir, `{"roles": {"worker": {"tools": ["delegate"]}}}`)
	if _, err := Load(cfg, dir, nil, allToolNames()); err == nil || !strings.Contains(err.Error(), "can_delegate") {
		t.Errorf("delegate в tools должен быть ошибкой: %v", err)
	}
	// интеграционный тул в списке валиден
	writeRoles(t, dir, `{"roles": {"reviewer": {"tools": ["self_read", "redmine_issues"]}}}`)
	if rc = load(t, dir, map[string]string{}); strings.Join(rc.Role("reviewer").Tools, ",") != "self_read,redmine_issues" {
		t.Errorf("reviewer tools = %v", rc.Role("reviewer").Tools)
	}
	// пустая строка в tools
	writeRoles(t, dir, `{"roles": {"reviewer": {"tools": [""]}}}`)
	if _, err := Load(cfg, dir, nil, allToolNames()); err == nil {
		t.Error("пустое имя тула должно быть ошибкой")
	}
}

func TestDelegateToValidationAndMaxSteps(t *testing.T) {
	dir := t.TempDir()
	cfg := testCfg(dir, map[string]string{})
	writeRoles(t, dir, `{"roles": {"orchestrator": {"delegate_to": ["ghost"]}}}`)
	if _, err := Load(cfg, dir, nil, allToolNames()); err == nil || !strings.Contains(err.Error(), "unknown role") || !strings.Contains(err.Error(), "ghost") {
		t.Errorf("delegate_to на несуществующую роль: %v", err)
	}
	writeRoles(t, dir, `{"primary": "ghost"}`)
	if _, err := Load(cfg, dir, nil, allToolNames()); err == nil || !strings.Contains(err.Error(), "primary") {
		t.Errorf("primary не найдена: %v", err)
	}
	writeRoles(t, dir, `{"roles": {"worker": {"max_steps": -1}}}`)
	if _, err := Load(cfg, dir, nil, allToolNames()); err == nil || !strings.Contains(err.Error(), "max_steps") {
		t.Errorf("max_steps=-1: %v", err)
	}
	writeRoles(t, dir, `{"roles": {"worker": {"max_steps": 0}}}`)
	rc, err := Load(cfg, dir, nil, allToolNames())
	if err != nil {
		t.Fatalf("max_steps=0 должно быть валидно (0 = без ограничения): %v", err)
	}
	if got := rc.Role("worker").MaxSteps; got != 0 {
		t.Errorf("worker MaxSteps = %d, want 0 (явный 0 важнее глобального)", got)
	}
	if got := rc.Role("reviewer").MaxSteps; got != 25 {
		t.Errorf("reviewer MaxSteps = %d, want 25 (наследует ARES_MAX_STEPS)", got)
	}
	writeRoles(t, dir, `{"max_delegation_depth": -1}`)
	if _, err := Load(cfg, dir, nil, allToolNames()); err == nil {
		t.Error("отрицательная глубина должна быть ошибкой")
	}
}

func TestEnvPriorityAndKeys(t *testing.T) {
	dir := t.TempDir()
	writeRoles(t, dir, `{
		"roles": {
			"worker": {"model": "file-model", "base_url": "https://file.example/v1/"},
			"orchestrator": {"api_key_env": "MY_ORCH_KEY", "model": "orch-file"},
			"researcher": {"system_prompt": "Ты — researcher.", "tools": ["*"], "model": "res-file", "base_url": "https://res-file.example"}
		}
	}`)
	// env переопределяет файл
	rc := load(t, dir, map[string]string{
		"ARES_WORKER_MODEL":       "env-worker-model",
		"ARES_WORKER_BASE_URL":    "https://env-worker.example/v1///",
		"ARES_RESEARCHER_MODEL":   "env-res-model",
		"ARES_RESEARCHER_API_KEY": "sk-researcher",
		"MY_ORCH_KEY":             "sk-my-orch",
		"ARES_REVIEWER_MODEL":     "env-reviewer-model",
		"ARES_REVIEWER_API_KEY":   "sk-reviewer",
		"ARES_MODEL":              "global-model",
	})
	worker := rc.Role("worker")
	if worker.Model != "env-worker-model" || worker.BaseURL != "https://env-worker.example/v1" {
		t.Errorf("env должен переопределять файл: %+v", worker)
	}
	orch := rc.Role("orchestrator")
	if orch.Model != "orch-file" || orch.APIKey != "sk-my-orch" {
		t.Errorf("orchestrator: файл + api_key_env: %+v", orch)
	}
	res := rc.Role("researcher")
	if res.Model != "env-res-model" || res.APIKey != "sk-researcher" || res.BaseURL != "https://res-file.example" {
		t.Errorf("кастомная роль: %+v", res)
	}
	reviewer := rc.Role("reviewer")
	if reviewer.Model != "env-reviewer-model" || reviewer.APIKey != "sk-reviewer" || reviewer.BaseURL != "https://api.deepseek.com" {
		t.Errorf("legacy env reviewer: %+v", reviewer)
	}

	// без env-переопределений: файл важнее встроенных/глобальных
	rc = load(t, dir, map[string]string{"ARES_MODEL": "global-model"})
	if w := rc.Role("worker"); w.Model != "file-model" || w.BaseURL != "https://file.example/v1" || w.APIKey != "sk-global" {
		t.Errorf("файл должен быть важнее глобальных: %+v", w)
	}
	if r := rc.Role("reviewer"); r.Model != "global-model" {
		t.Errorf("встроенная роль без файла/роль-env берёт ARES_MODEL: %q", r.Model)
	}
	if r := rc.Role("researcher"); r.Model != "res-file" || r.BaseURL != "https://res-file.example" || r.APIKey != "sk-global" {
		t.Errorf("researcher без env: %+v", r)
	}

	// api_key_env не задан в env → fallback ARES_<ROLE>_API_KEY → глобальный ключ
	rc = load(t, dir, map[string]string{"ARES_ORCHESTRATOR_API_KEY": "sk-orch-env"})
	if o := rc.Role("orchestrator"); o.APIKey != "sk-orch-env" {
		t.Errorf("fallback api key = %q", o.APIKey)
	}
	rc = load(t, dir, map[string]string{})
	if o := rc.Role("orchestrator"); o.APIKey != "sk-global" {
		t.Errorf("глобальный fallback ключа = %q", o.APIKey)
	}
}

func TestAPIKeyEnvRegisteredForRedaction(t *testing.T) {
	dir := t.TempDir()
	writeRoles(t, dir, `{"roles": {"orchestrator": {"api_key_env": "ARES_UNIQUE_ROLE_KEY_ENV"}}}`)
	const secret = "role-reg-secret-9c4e1a"
	rc := load(t, dir, map[string]string{"ARES_UNIQUE_ROLE_KEY_ENV": secret})
	if o := rc.Role("orchestrator"); o == nil || o.APIKey != secret {
		t.Fatalf("orchestrator APIKey = %+v", o)
	}
	if got := security.Redact("key=" + secret); got != "key=***" {
		t.Errorf("api_key_env не зарегистрирован для Redact: %q", got)
	}
}

func TestDelegateToExplicitEmptyMeansNobody(t *testing.T) {
	dir := t.TempDir()
	writeRoles(t, dir, `{
		"roles": {
			"orchestrator": {"delegate_to": []},
			"worker": {"can_delegate": true, "delegate_to": []},
			"loner": {"system_prompt": "Ты — loner.", "tools": ["*"], "can_delegate": true, "delegate_to": []}
		}
	}`)
	rc := load(t, dir, map[string]string{})
	for _, name := range []string{"orchestrator", "worker", "loner"} {
		r := rc.Role(name)
		if r == nil || r.DelegateTo == nil || len(r.DelegateTo) != 0 {
			t.Errorf("%s: явный delegate_to: [] должен остаться пустым (non-nil): %#v", name, r.DelegateTo)
		}
	}
	// без delegate_to: встроенный orchestrator сохраняет свой дефолтный список,
	// новая роль с can_delegate получает всех остальных агентов с mode subagent|all
	writeRoles(t, dir, `{
		"roles": {
			"orchestrator": {"max_steps": 5},
			"helper": {"system_prompt": "Ты — helper.", "tools": ["*"], "can_delegate": true}
		}
	}`)
	rc = load(t, dir, map[string]string{})
	if strings.Join(rc.Role("orchestrator").DelegateTo, ",") != "worker,reviewer" {
		t.Errorf("orchestrator delegate_to по умолчанию = %v", rc.Role("orchestrator").DelegateTo)
	}
	if smart := rc.Role("orchestrator_smart"); strings.Join(smart.DelegateTo, ",") != "worker,reviewer,worker-very-smart,explore" {
		t.Errorf("orchestrator_smart delegate_to по умолчанию = %v", smart.DelegateTo)
	}
	helper := rc.Role("helper")
	if strings.Join(helper.DelegateTo, ",") != "worker,reviewer,worker-very-smart,explore" {
		t.Errorf("helper delegate_to по умолчанию = %v", helper.DelegateTo)
	}

	// replace_defaults: явный [] и дефолт «все subagent|all, кроме себя» работают так же
	writeRoles(t, dir, `{
		"replace_defaults": true,
		"primary": "a",
		"roles": {
			"a": {"system_prompt": "Ты — a.", "tools": ["*"], "mode": "all", "can_delegate": true, "delegate_to": []},
			"b": {"system_prompt": "Ты — b.", "tools": ["*"], "mode": "subagent", "can_delegate": true}
		}
	}`)
	rc = load(t, dir, map[string]string{})
	if a := rc.Role("a"); a.DelegateTo == nil || len(a.DelegateTo) != 0 {
		t.Errorf("replace_defaults a.delegate_to = %#v", a.DelegateTo)
	}
	if b := rc.Role("b"); strings.Join(b.DelegateTo, ",") != "a" {
		t.Errorf("replace_defaults b.delegate_to = %v", b.DelegateTo)
	}
}

func TestARESRolesFileRelativeToRoot(t *testing.T) {
	root := t.TempDir()
	other := t.TempDir() // cwd, отличный от корня ARES
	if err := os.MkdirAll(filepath.Join(root, "configs"), 0o755); err != nil {
		t.Fatal(err)
	}
	relFile := filepath.Join("configs", "my-roles.json")
	if err := os.WriteFile(filepath.Join(root, relFile), []byte(`{"roles": {"worker": {"model": "rel-model"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(other)
	cfg := testCfg(root, map[string]string{})
	rc, err := Load(cfg, root, map[string]string{"ARES_ROLES_FILE": relFile}, allToolNames())
	if err != nil {
		t.Fatalf("относительный ARES_ROLES_FILE должен резолвиться от корня ARES: %v", err)
	}
	wantSource := filepath.Join(root, relFile)
	if rc.Source != wantSource || rc.Role("worker").Model != "rel-model" {
		t.Errorf("Source = %q (want %q), model = %q", rc.Source, wantSource, rc.Role("worker").Model)
	}
	if _, err := Load(cfg, root, map[string]string{"ARES_ROLES_FILE": filepath.Join("configs", "missing.json")}, allToolNames()); err == nil {
		t.Error("отсутствующий относительный ARES_ROLES_FILE должен быть ошибкой")
	}
}

func TestProviderAndReasoningEffort(t *testing.T) {
	dir := t.TempDir()

	// anthropic без ARES_MODEL/ARES_BASE_URL → дефолты провайдера
	rc := load(t, dir, map[string]string{"ARES_PROVIDER": "anthropic"})
	orch := rc.Role("orchestrator")
	if orch.Provider != "anthropic" || orch.BaseURL != "https://api.anthropic.com" || orch.Model != "claude-sonnet-4-5" {
		t.Errorf("anthropic defaults = %+v", orch)
	}
	// явный ARES_MODEL/ARES_BASE_URL не перетираются дефолтами провайдера
	rc = load(t, dir, map[string]string{"ARES_PROVIDER": "anthropic", "ARES_MODEL": "my-claude", "ARES_BASE_URL": "https://proxy.example"})
	if r := rc.Role("worker"); r.Provider != "anthropic" || r.Model != "my-claude" || r.BaseURL != "https://proxy.example" {
		t.Errorf("anthropic c явными env = %+v", r)
	}

	// файл + env-переопределения по роли; reasoning effort
	writeRoles(t, dir, `{
		"roles": {
			"worker": {"provider": "anthropic", "reasoning_effort": "medium", "model": "file-worker"},
			"reviewer": {"provider": "openai", "reasoning_effort": "low"}
		}
	}`)
	rc = load(t, dir, map[string]string{
		"ARES_PROVIDER":                  "anthropic",
		"ARES_WORKER_PROVIDER":           "openai",
		"ARES_WORKER_MODEL":              "env-worker",
		"ARES_WORKER_REASONING_EFFORT":   "high",
		"ARES_REVIEWER_REASONING_EFFORT": "high",
	})
	worker := rc.Role("worker")
	if worker.Provider != "openai" || worker.Model != "env-worker" || worker.ReasoningEffort != "high" {
		t.Errorf("worker env > file: %+v", worker)
	}
	reviewer := rc.Role("reviewer")
	if reviewer.Provider != "openai" || reviewer.ReasoningEffort != "high" {
		t.Errorf("reviewer = %+v", reviewer)
	}
	// глобальный ARES_REASONING_EFFORT применяется, если роль/файл не задали
	rc = load(t, dir, map[string]string{"ARES_REASONING_EFFORT": "low"})
	if w := rc.Role("worker"); w.ReasoningEffort != "medium" {
		t.Errorf("файл reasoning medium должен важнее глобального low: %q", w.ReasoningEffort)
	}
	for _, level := range []string{"minimal", "xhigh", "max"} {
		rc = load(t, dir, map[string]string{"ARES_REASONING_EFFORT": level})
		if o := rc.Role("orchestrator"); o.ReasoningEffort != level {
			t.Errorf("orchestrator reasoning из глобального env = %q, want %q", o.ReasoningEffort, level)
		}
	}

	// валидация значений
	cfg := testCfg(dir, map[string]string{})
	if _, err := Load(cfg, dir, map[string]string{"ARES_PROVIDER": "gemini"}, allToolNames()); err == nil || !strings.Contains(err.Error(), "provider") {
		t.Errorf("некорректный ARES_PROVIDER: %v", err)
	}
	if _, err := Load(cfg, dir, map[string]string{"ARES_REASONING_EFFORT": "extreme"}, allToolNames()); err == nil || !strings.Contains(err.Error(), "reasoning_effort") {
		t.Errorf("некорректный ARES_REASONING_EFFORT: %v", err)
	}
	fresh := filepath.Join(t.TempDir(), "r.json")
	if err := os.WriteFile(fresh, []byte(`{"roles": {"worker": {"provider": "bad"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(cfg, dir, map[string]string{"ARES_ROLES_FILE": fresh}, allToolNames()); err == nil || !strings.Contains(err.Error(), "provider") {
		t.Errorf("некорректный provider в файле: %v", err)
	}
	if err := os.WriteFile(fresh, []byte(`{"roles": {"worker": {"reasoning_effort": "turbo"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(cfg, dir, map[string]string{"ARES_ROLES_FILE": fresh}, allToolNames()); err == nil || !strings.Contains(err.Error(), "reasoning_effort") {
		t.Errorf("некорректный reasoning_effort в файле: %v", err)
	}
	for _, level := range []string{"minimal", "xhigh", "max"} {
		if err := os.WriteFile(fresh, []byte(`{"roles": {"worker": {"reasoning_effort": "`+level+`"}}}`), 0o644); err != nil {
			t.Fatal(err)
		}
		rc, err := Load(cfg, dir, map[string]string{"ARES_ROLES_FILE": fresh}, allToolNames())
		if err != nil {
			t.Fatalf("reasoning_effort %q в файле должен приниматься: %v", level, err)
		}
		if w := rc.Role("worker"); w.ReasoningEffort != level {
			t.Errorf("worker reasoning_effort = %q, want %q", w.ReasoningEffort, level)
		}
	}
}

func TestLLMTimeoutResolutionAndValidation(t *testing.T) {
	dir := t.TempDir()
	// default 120
	rc := load(t, dir, map[string]string{})
	for _, name := range rc.Order {
		if got := rc.Role(name).LLMTimeout; got != config.DefaultLLMTimeoutSeconds {
			t.Errorf("default %s timeout = %d, want %d", name, got, config.DefaultLLMTimeoutSeconds)
		}
	}
	// global env
	rc = load(t, dir, map[string]string{"ARES_LLM_TIMEOUT": "300"})
	for _, name := range rc.Order {
		if got := rc.Role(name).LLMTimeout; got != 300 {
			t.Errorf("global %s timeout = %d, want 300", name, got)
		}
	}
	// per-role env > global
	rc = load(t, dir, map[string]string{"ARES_LLM_TIMEOUT": "300", "ARES_WORKER_LLM_TIMEOUT": "45"})
	if w, o := rc.Role("worker").LLMTimeout, rc.Role("orchestrator").LLMTimeout; w != 45 || o != 300 {
		t.Errorf("per-role env: worker=%d orchestrator=%d", w, o)
	}

	// roles.json > global, env > roles.json
	fileDir := t.TempDir()
	writeRoles(t, fileDir, `{"roles": {"reviewer": {"llm_timeout": 90}}}`)
	rc = load(t, fileDir, map[string]string{"ARES_LLM_TIMEOUT": "300"})
	if r, w := rc.Role("reviewer").LLMTimeout, rc.Role("worker").LLMTimeout; r != 90 || w != 300 {
		t.Errorf("roles.json: reviewer=%d worker=%d", r, w)
	}
	rc = load(t, fileDir, map[string]string{"ARES_LLM_TIMEOUT": "300", "ARES_REVIEWER_LLM_TIMEOUT": "10"})
	if got := rc.Role("reviewer").LLMTimeout; got != 10 {
		t.Errorf("role env > roles.json: reviewer=%d, want 10", got)
	}

	// custom role: generic env prefix
	customDir := t.TempDir()
	writeRoles(t, customDir, `{"roles": {"code-reviewer": {"system_prompt": "x", "tools": ["self_read"], "llm_timeout": 77}}}`)
	rc = load(t, customDir, map[string]string{"ARES_CODE_REVIEWER_LLM_TIMEOUT": "55"})
	if got := rc.Role("code-reviewer").LLMTimeout; got != 55 {
		t.Errorf("custom role env timeout = %d, want 55", got)
	}
	rc = load(t, customDir, map[string]string{})
	if got := rc.Role("code-reviewer").LLMTimeout; got != 77 {
		t.Errorf("custom role file timeout = %d, want 77", got)
	}

	// validation: roles.json llm_timeout <= 0
	for _, bad := range []string{`{"roles": {"worker": {"llm_timeout": 0}}}`, `{"roles": {"worker": {"llm_timeout": -5}}}`} {
		badDir := t.TempDir()
		writeRoles(t, badDir, bad)
		cfg := testCfg(badDir, map[string]string{})
		if _, err := Load(cfg, badDir, map[string]string{}, allToolNames()); err == nil || !strings.Contains(err.Error(), "llm_timeout") {
			t.Errorf("%s: ожидалась ошибка llm_timeout: %v", bad, err)
		}
	}
	// validation: env
	cfg := testCfg(dir, map[string]string{})
	for _, bad := range []string{"abc", "0", "-1", "1.5"} {
		if _, err := Load(cfg, dir, map[string]string{"ARES_LLM_TIMEOUT": bad}, allToolNames()); err == nil || !strings.Contains(err.Error(), "ARES_LLM_TIMEOUT") {
			t.Errorf("ARES_LLM_TIMEOUT=%q: ожидалась ошибка: %v", bad, err)
		}
		if _, err := Load(cfg, dir, map[string]string{"ARES_WORKER_LLM_TIMEOUT": bad}, allToolNames()); err == nil || !strings.Contains(err.Error(), "ARES_<ROLE>_LLM_TIMEOUT") {
			t.Errorf("ARES_WORKER_LLM_TIMEOUT=%q: ожидалась ошибка: %v", bad, err)
		}
	}
}

func TestRolesFileLookupAndErrors(t *testing.T) {
	dir := t.TempDir()
	cfg := testCfg(dir, map[string]string{})

	// ARES_ROLES_FILE отсутствует → ошибка
	missing := filepath.Join(dir, "missing.json")
	if _, err := Load(cfg, dir, map[string]string{"ARES_ROLES_FILE": missing}, allToolNames()); err == nil || !strings.Contains(err.Error(), "ARES_ROLES_FILE") {
		t.Errorf("отсутствующий ARES_ROLES_FILE: %v", err)
	}
	// невалидный JSON
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(cfg, dir, map[string]string{"ARES_ROLES_FILE": bad}, allToolNames()); err == nil || !strings.Contains(err.Error(), "invalid JSON") {
		t.Errorf("невалидный JSON: %v", err)
	}
	if _, err := Load(cfg, dir, map[string]string{"ARES_ROLES_FILE": bad, "ARES_LANG": "ru"}, allToolNames()); err == nil || !strings.Contains(err.Error(), "некорректный JSON") {
		t.Errorf("невалидный JSON (ru): %v", err)
	}

	// dataDir/roles.json
	dataDir := filepath.Join(dir, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dataFile := filepath.Join(dataDir, "roles.json")
	if err := os.WriteFile(dataFile, []byte(`{"roles": {"worker": {"model": "data-model"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	rc := load(t, dir, map[string]string{})
	if rc.Source != dataFile || rc.Role("worker").Model != "data-model" {
		t.Errorf("dataDir roles.json: source=%q model=%q", rc.Source, rc.Role("worker").Model)
	}

	// root roles.json важнее dataDir
	rootFile := writeRoles(t, dir, `{"roles": {"worker": {"model": "root-model"}}}`)
	rc = load(t, dir, map[string]string{})
	if rc.Source != rootFile || rc.Role("worker").Model != "root-model" {
		t.Errorf("root roles.json: source=%q model=%q", rc.Source, rc.Role("worker").Model)
	}

	// ARES_ROLES_FILE важнее root
	explicit := filepath.Join(dir, "explicit.json")
	if err := os.WriteFile(explicit, []byte(`{"roles": {"worker": {"model": "explicit-model"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	rc = load(t, dir, map[string]string{"ARES_ROLES_FILE": explicit})
	if rc.Source != explicit || rc.Role("worker").Model != "explicit-model" {
		t.Errorf("ARES_ROLES_FILE: source=%q model=%q", rc.Source, rc.Role("worker").Model)
	}
}

func TestTrialToolInRoleMatrix(t *testing.T) {
	if !BuiltinToolNames["self_trial"] {
		t.Error("self_trial должен быть в BuiltinToolNames (иначе считается интеграционным тулом и попадёт всем ролям)")
	}
	rc := load(t, t.TempDir(), map[string]string{})
	has := func(role, tool string) bool {
		for _, name := range rc.Role(role).Tools {
			if name == tool {
				return true
			}
		}
		return false
	}
	for _, role := range []string{"orchestrator_smart", "orchestrator", "build", "worker", "worker-very-smart"} {
		if !has(role, "self_trial") {
			t.Errorf("%s: нет self_trial (tools=%v)", role, rc.Role(role).Tools)
		}
	}
	for _, role := range []string{"reviewer", "plan", "explore"} {
		if has(role, "self_trial") {
			t.Errorf("%s не должен иметь self_trial (tools=%v)", role, rc.Role(role).Tools)
		}
	}
}

func TestNewEditAndSearchToolsInRoleMatrix(t *testing.T) {
	for _, name := range []string{"edit", "grep", "glob"} {
		if !BuiltinToolNames[name] {
			t.Errorf("%s должен быть в BuiltinToolNames (иначе считается интеграционным тулом и попадёт всем ролям)", name)
		}
	}
	rc := load(t, t.TempDir(), map[string]string{})
	has := func(role, tool string) bool {
		for _, name := range rc.Role(role).Tools {
			if name == tool {
				return true
			}
		}
		return false
	}
	for _, role := range []string{"worker", "worker-very-smart", "build", "orchestrator_smart", "orchestrator"} {
		for _, tool := range []string{"edit", "grep", "glob"} {
			if !has(role, tool) {
				t.Errorf("%s: нет %s (tools=%v)", role, tool, rc.Role(role).Tools)
			}
		}
	}
	for _, role := range []string{"reviewer", "plan"} {
		for _, tool := range []string{"grep", "glob"} {
			if !has(role, tool) {
				t.Errorf("%s: нет %s (tools=%v)", role, tool, rc.Role(role).Tools)
			}
		}
		if has(role, "edit") {
			t.Errorf("%s не должен иметь edit по умолчанию (tools=%v)", role, rc.Role(role).Tools)
		}
	}
	// ToolsForRole с полным списком тулов: edit не утекает read-only ролям как «интеграционный».
	all := []tools.Tool{}
	for _, name := range allToolNames() {
		all = append(all, stubTool(name))
	}
	for _, role := range []string{"reviewer", "plan"} {
		got := toolNameSet(rc.ToolsForRole(role, all))
		if got["edit"] {
			t.Errorf("%s: edit не должен попадать в ToolsForRole (got=%v)", role, got)
		}
		if !got["grep"] || !got["glob"] {
			t.Errorf("%s: grep/glob должны быть в ToolsForRole (got=%v)", role, got)
		}
	}
	for _, role := range []string{"worker", "worker-very-smart", "build", "orchestrator_smart", "orchestrator"} {
		got := toolNameSet(rc.ToolsForRole(role, all))
		if !got["edit"] || !got["grep"] || !got["glob"] {
			t.Errorf("%s: edit/grep/glob должны быть в ToolsForRole (got=%v)", role, got)
		}
	}
	// Явный strict allowlist в agents.json: только перечисленные новые тулы, без интеграционных хвостов.
	dir := t.TempDir()
	writeAgents(t, dir, `{"agents": {"worker": {"tools": ["grep", "glob"]}}}`)
	rcStrict := load(t, dir, map[string]string{})
	got := toolNameSet(rcStrict.ToolsForRole("worker", all))
	if len(got) != 2 || !got["grep"] || !got["glob"] {
		t.Errorf("strict tools [grep, glob] дал %v", got)
	}
}

func TestOrchestratorsHaveEditWithoutSelfMutators(t *testing.T) {
	rc := load(t, t.TempDir(), map[string]string{})
	has := func(role, tool string) bool {
		for _, name := range rc.Role(role).Tools {
			if name == tool {
				return true
			}
		}
		return false
	}
	all := []tools.Tool{}
	for _, name := range allToolNames() {
		all = append(all, stubTool(name))
	}
	for _, role := range []string{"orchestrator_smart", "orchestrator"} {
		for _, want := range []string{"edit", "shell_exec", "self_checks", "grep", "glob"} {
			if !has(role, want) {
				t.Errorf("%s: нет %s (tools=%v)", role, want, rc.Role(role).Tools)
			}
		}
		// delegate не входит в список тулов роли, а выдаётся по can_delegate.
		if r := rc.Role(role); r == nil || !r.CanDelegate || len(r.DelegateTo) == 0 {
			t.Errorf("%s: delegate должен быть доступен (can_delegate/delegate_to)", role)
		}
		for _, forbidden := range []string{"self_write", "self_commit", "self_reset", "workspace_write"} {
			if has(role, forbidden) {
				t.Errorf("%s не должен иметь %s (tools=%v)", role, forbidden, rc.Role(role).Tools)
			}
		}
		got := toolNameSet(rc.ToolsForRole(role, all))
		if !got["edit"] || !got["shell_exec"] || !got["self_checks"] || !got["grep"] || !got["glob"] {
			t.Errorf("%s: ToolsForRole должен содержать edit/shell_exec/self_checks/grep/glob (got=%v)", role, got)
		}
		for _, forbidden := range []string{"self_write", "self_commit", "self_reset", "workspace_write", "delegate"} {
			if got[forbidden] {
				t.Errorf("%s: ToolsForRole не должен содержать %s (got=%v)", role, forbidden, got)
			}
		}
	}
	for _, role := range []string{"reviewer", "plan", "explore"} {
		if has(role, "edit") {
			t.Errorf("%s не должен иметь edit (tools=%v)", role, rc.Role(role).Tools)
		}
		if got := toolNameSet(rc.ToolsForRole(role, all)); got["edit"] {
			t.Errorf("%s: ToolsForRole не должен содержать edit (got=%v)", role, got)
		}
	}
	// Промпты обоих оркестраторов (RU+EN): точечные правки и тесты разрешены, основная
	// работа делегируется воркеру; старые запреты на редактирование убраны.
	for _, lang := range []string{"ru", "en"} {
		opts := PromptOptions{RootDir: "/r", KnowledgeDir: "/k", Lang: lang}
		for _, role := range []string{"orchestrator_smart", "orchestrator"} {
			p := BuildSystemPrompt(rc, role, opts)
			if lang == "ru" {
				for _, want := range []string{"точечно править", "отдавай задачу на реализацию воркеру через delegate", "edit и shell_exec", "у тебя нет self_write/self_commit/self_reset"} {
					if !strings.Contains(p, want) {
						t.Errorf("%s RU prompt не содержит %q:\n%s", role, want, p)
					}
				}
				for _, bad := range []string{"не создавать, менять и удалять файлы", "shell_exec используй только для команд чтения", "Меняющие состояние команды и файлы АРЭС меняют только"} {
					if strings.Contains(p, bad) {
						t.Errorf("%s RU prompt не должен содержать %q:\n%s", role, bad, p)
					}
				}
			} else {
				for _, want := range []string{"make targeted edits (edit)", "delegate implementation to the worker via delegate", "Use edit and shell_exec", "no self_write/self_commit/self_reset"} {
					if !strings.Contains(p, want) {
						t.Errorf("%s EN prompt не содержит %q:\n%s", role, want, p)
					}
				}
				for _, bad := range []string{"must not create, modify or delete files", "Use shell_exec only for read-only commands", "State-changing commands and ARES files are changed only by"} {
					if strings.Contains(p, bad) {
						t.Errorf("%s EN prompt не должен содержать %q:\n%s", role, bad, p)
					}
				}
			}
		}
	}
}

func TestSkillReadToolInRoleMatrix(t *testing.T) {
	if !BuiltinToolNames["skill_read"] {
		t.Error("skill_read должен быть в BuiltinToolNames (иначе считается интеграционным тулом и попадёт всем ролям)")
	}
	rc := load(t, t.TempDir(), map[string]string{})
	// explore намеренно ограничен exploreTools (без skill_read).
	if rc.Role("explore") == nil {
		t.Fatal("explore role missing")
	}
	for _, role := range []string{"orchestrator_smart", "orchestrator", "build", "plan", "worker", "reviewer", "worker-very-smart"} {
		found := false
		for _, name := range rc.Role(role).Tools {
			if name == "skill_read" {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%s: нет skill_read (tools=%v)", role, rc.Role(role).Tools)
		}
	}
}
