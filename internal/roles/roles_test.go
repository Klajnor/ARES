package roles

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/config"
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
	base := map[string]string{"DEEPSEEK_API_KEY": "sk-global", "ARES_DATA_DIR": "./data", "ARES_MAX_STEPS": "25"}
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
	if rc.Primary != "orchestrator" || rc.MaxDelegationDepth != 1 {
		t.Errorf("primary/depth = %q/%d", rc.Primary, rc.MaxDelegationDepth)
	}
	if strings.Join(rc.Order, ",") != "orchestrator,worker,reviewer,worker-very-smart" {
		t.Errorf("Order = %v", rc.Order)
	}
	orch := rc.Role("orchestrator")
	if !orch.CanDelegate || strings.Join(orch.DelegateTo, ",") != "worker,reviewer,worker-very-smart" {
		t.Errorf("orchestrator delegate = %+v", orch)
	}
	if orch.Model != "deepseek-chat" || orch.BaseURL != "https://api.deepseek.com" || orch.APIKey != "sk-global" || orch.MaxSteps != 25 {
		t.Errorf("orchestrator resolved = %+v", orch)
	}
	for _, name := range []string{"worker", "reviewer", "worker-very-smart"} {
		if rc.Role(name).CanDelegate {
			t.Errorf("%s can_delegate по умолчанию должен быть false", name)
		}
	}
	if rc.Role("worker").SystemPrompt != "" || rc.Role("orchestrator").SystemPrompt != "" {
		t.Error("у дефолтных ролей не должно быть пользовательского system_prompt")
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
	if rc.Primary != "orchestrator" || len(rc.Order) != 4 {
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
	if rc.Role("reviewer").Model != "deepseek-chat" || rc.Role("orchestrator").Model != "deepseek-chat" {
		t.Error("другие роли не должны меняться")
	}

	// кастомный промпт + runtime-блок
	prompt := BuildSystemPrompt(rc, "worker", PromptOptions{RootDir: "/root", KnowledgeDir: "/kb", RepoInfo: "ARES собран из GitHub-репозитория fork/ares"})
	for _, want := range []string{"Ты — свой worker.", "Контекст ARES:", "Корень ARES (его собственный код): /root", "Хранилище знаний: /kb", "ARES собран из GitHub-репозитория fork/ares", "Доступные роли: orchestrator, worker, reviewer, worker-very-smart", "Делегирование: недоступно"} {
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
	// новая роль без delegate_to → все остальные роли
	helper := rc.Role("helper")
	if helper == nil || len(helper.DelegateTo) != len(rc.Order)-1 {
		t.Fatalf("helper delegate_to = %+v", helper)
	}
	for _, target := range helper.DelegateTo {
		if target == "helper" {
			t.Error("helper не должен делегировать сам себе по умолчанию")
		}
	}
	if strings.Join(rc.Order, ",") != "orchestrator,worker,reviewer,worker-very-smart,helper,researcher" {
		t.Errorf("Order = %v", rc.Order)
	}
	prompt := BuildSystemPrompt(rc, "researcher", PromptOptions{RootDir: "/r", KnowledgeDir: "/k"})
	if !strings.HasPrefix(prompt, "Ты — researcher.") || !strings.Contains(prompt, "Делегирование: через delegate можно поручать ролям: worker.") {
		t.Errorf("prompt = %s", prompt)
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
			"beta": {"system_prompt": "Ты — beta.", "tools": ["*"]}
		}
	}`)
	rc := load(t, dir, map[string]string{})
	if strings.Join(rc.Order, ",") != "alpha,beta" {
		t.Fatalf("Order = %v", rc.Order)
	}
	if rc.Role("orchestrator") != nil || rc.Role("worker") != nil {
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
	if _, err := Load(cfg, dir, nil, allToolNames()); err == nil || !strings.Contains(err.Error(), "неизвестный тул") || !strings.Contains(err.Error(), "no_such_tool") {
		t.Errorf("ожидалась ошибка неизвестного тула: %v", err)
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
	if _, err := Load(cfg, dir, nil, allToolNames()); err == nil || !strings.Contains(err.Error(), "несуществующую роль") || !strings.Contains(err.Error(), "ghost") {
		t.Errorf("delegate_to на несуществующую роль: %v", err)
	}
	writeRoles(t, dir, `{"primary": "ghost"}`)
	if _, err := Load(cfg, dir, nil, allToolNames()); err == nil || !strings.Contains(err.Error(), "primary") {
		t.Errorf("primary не найдена: %v", err)
	}
	writeRoles(t, dir, `{"roles": {"worker": {"max_steps": 0}}}`)
	if _, err := Load(cfg, dir, nil, allToolNames()); err == nil || !strings.Contains(err.Error(), "max_steps") {
		t.Errorf("max_steps=0: %v", err)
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
	if _, err := Load(cfg, dir, map[string]string{"ARES_ROLES_FILE": bad}, allToolNames()); err == nil || !strings.Contains(err.Error(), "некорректный JSON") {
		t.Errorf("невалидный JSON: %v", err)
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
