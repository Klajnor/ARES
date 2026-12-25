// Package roles — конфигурируемые роли агента ARES: встроенные дефолты, загрузка roles.json,
// слияние с дефолтами, валидация тулов/делегирования, выбор провайдера/модели/endpoint/ключа по роли.
package roles

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"ares/internal/config"
	"ares/internal/i18n"
	"ares/internal/tools"
)

// DelegateToolName — зарезервированное имя инструмента делегирования.
const DelegateToolName = "delegate"

// WildcardTools — "*" в списке tools: все зарегистрированные тулы, кроме delegate.
const WildcardTools = "*"

// DefaultAnthropicBaseURL и DefaultAnthropicModel — дефолты для провайдера anthropic,
// если base_url/model не заданы явно (env/roles.json).
const (
	DefaultAnthropicBaseURL = "https://api.anthropic.com"
	DefaultAnthropicModel   = "claude-sonnet-4-5"
)

// BuiltinToolNames — имена встроенных тулов (всё остальное — интеграционные тулы).
var BuiltinToolNames = map[string]bool{
	"self_list":         true,
	"self_read":         true,
	"self_write":        true,
	"self_checks":       true,
	"self_commit":       true,
	"self_reset":        true,
	"self_log":          true,
	"self_diff":         true,
	"self_branch":       true,
	"self_push":         true,
	"self_merge":        true,
	"self_trial":        true,
	"workspace_list":    true,
	"workspace_read":    true,
	"workspace_write":   true,
	"usage_stats":       true,
	"web_fetch":         true,
	"projects_list":     true,
	"project_get":       true,
	"task_current":      true,
	"task_set_projects": true,
	"task_set_status":   true,
	"go_sdk":            true,
	"evolution_setup":   true,
	"shell_exec":        true,
	"knowledge_write":   true,
	"knowledge_read":    true,
	"knowledge_search":  true,
	"knowledge_list":    true,
	"integrations_list": true,
	"skill_read":        true,
	"delegate":          true,
}

// RoleConfig — итоговая конфигурация роли (после слияния файла, env и дефолтов).
type RoleConfig struct {
	Name            string
	Description     string
	Provider        string
	Model           string
	BaseURL         string
	APIKey          string
	APIKeyEnv       string // имя env-переменной с ключом из roles.json (если задано)
	ReasoningEffort string // minimal|low|medium|high|xhigh|max|"" (не задан)
	LLMTimeout      int    // таймаут LLM-запроса, секунды (роль → global → 120)
	SystemPrompt    string // пользовательский промпт; "" = встроенный дефолт
	Tools           []string
	ToolsWildcard   bool
	// ToolsRestricted — in-memory признак CLI --tools (не из roles.json): ToolsForRole возвращает
	// только перечисленные в Tools инструменты в их порядке, без автодобавления не-встроенных.
	ToolsRestricted bool
	CanDelegate     bool
	DelegateTo      []string
	MaxSteps        int
	Builtin         bool
}

// Config — итоговая конфигурация ролей.
type Config struct {
	Primary            string
	MaxDelegationDepth int
	Roles              map[string]*RoleConfig
	Order              []string
	// Source — путь к загруженному roles.json; "" = используются только встроенные дефолты.
	Source string
}

// Role возвращает конфигурацию роли или nil.
func (c *Config) Role(name string) *RoleConfig {
	if c == nil {
		return nil
	}
	return c.Roles[name]
}

// RoleNames возвращает имена ролей в стабильном порядке.
func (c *Config) RoleNames() []string {
	if c == nil {
		return nil
	}
	return append([]string(nil), c.Order...)
}

// PrimaryRole возвращает конфигурацию основной роли.
func (c *Config) PrimaryRole() *RoleConfig {
	if c == nil {
		return nil
	}
	return c.Roles[c.Primary]
}

// ToolNames возвращает имена инструментов из списка.
func ToolNames(all []tools.Tool) []string {
	names := make([]string, 0, len(all))
	for _, tool := range all {
		names = append(names, tool.Name)
	}
	return names
}

// ToolsForRole возвращает тулы, доступные роли: встроенные по списку роли (или все при "*")
// + все интеграционные тулы (кроме delegate). delegate добавляется отдельно по can_delegate.
func (c *Config) ToolsForRole(role string, all []tools.Tool) []tools.Tool {
	rc := c.Role(role)
	if rc == nil {
		return nil
	}
	if rc.ToolsRestricted {
		byName := make(map[string]tools.Tool, len(all))
		for _, tool := range all {
			if tool.Name != DelegateToolName {
				byName[tool.Name] = tool
			}
		}
		out := make([]tools.Tool, 0, len(rc.Tools))
		for _, name := range rc.Tools {
			if tool, ok := byName[name]; ok {
				out = append(out, tool)
			}
		}
		return out
	}
	allowed := make(map[string]bool, len(rc.Tools))
	for _, name := range rc.Tools {
		allowed[name] = true
	}
	out := make([]tools.Tool, 0, len(all))
	for _, tool := range all {
		if tool.Name == DelegateToolName {
			continue
		}
		if rc.ToolsWildcard || allowed[tool.Name] || !BuiltinToolNames[tool.Name] {
			out = append(out, tool)
		}
	}
	return out
}

// ---------- встроенные дефолты ----------

var readTools = []string{"self_list", "self_read", "self_log", "self_diff", "self_checks", "self_branch", "workspace_list", "workspace_read", "usage_stats", "web_fetch", "projects_list", "project_get", "task_current", "go_sdk", "evolution_setup", "shell_exec", "integrations_list", "skill_read"}
var knowReadTools = []string{"knowledge_read", "knowledge_search", "knowledge_list"}
var pushTools = []string{"self_push", "self_merge"}
var trialTools = []string{"self_trial"}

func concat(parts ...[]string) []string {
	out := []string{}
	for _, part := range parts {
		out = append(out, part...)
	}
	return out
}

var (
	workerTools       = concat(readTools, knowReadTools, pushTools, trialTools, []string{"self_write", "self_commit", "self_reset", "knowledge_write", "workspace_write", "task_set_projects", "task_set_status"})
	reviewerTools     = concat(readTools, knowReadTools)
	orchestratorTools = concat(readTools, knowReadTools, pushTools, trialTools, []string{"knowledge_write", "task_set_projects", "task_set_status"})
)

type builtinDef struct {
	name          string
	description   string // English (default)
	descriptionRU string
	tools         []string
	canDelegate   bool
	delegateTo    []string
	prompt        func(c *Config, role string, opts PromptOptions) string
}

var builtinOrder = []string{"orchestrator", "worker", "reviewer", "worker-very-smart"}

func builtinDefs() map[string]builtinDef {
	return map[string]builtinDef{
		"orchestrator": {
			name:          "orchestrator",
			description:   "Main agent: plans and coordinates work, does not edit files",
			descriptionRU: "Главный агент: планирует и координирует работу, не редактирует файлы",
			tools:         orchestratorTools,
			canDelegate:   true,
			delegateTo:    []string{"worker", "reviewer", "worker-very-smart"},
			prompt:        orchestratorPrompt,
		},
		"worker": {
			name:          "worker",
			description:   "Executor: implements the assigned task and runs checks",
			descriptionRU: "Исполнитель: реализует порученную задачу и запускает проверки",
			tools:         workerTools,
			prompt:        workerPrompt,
		},
		"reviewer": {
			name:          "reviewer",
			description:   "Critic: reviews changes without modifying the repository",
			descriptionRU: "Критик: проверяет изменения, не меняя репозиторий",
			tools:         reviewerTools,
			prompt:        reviewerPrompt,
		},
		"worker-very-smart": {
			name:          "worker-very-smart",
			description:   "Stronger executor for tasks not accepted after worker",
			descriptionRU: "Усиленный исполнитель для задач, не прошедших приёмку после worker",
			tools:         workerTools,
			prompt:        verySmartPrompt,
		},
	}
}

// ---------- загрузка roles.json ----------

type fileRole struct {
	Description     *string   `json:"description"`
	Provider        *string   `json:"provider"`
	Model           *string   `json:"model"`
	BaseURL         *string   `json:"base_url"`
	APIKeyEnv       *string   `json:"api_key_env"`
	ReasoningEffort *string   `json:"reasoning_effort"`
	LLMTimeout      *int      `json:"llm_timeout"`
	SystemPrompt    *string   `json:"system_prompt"`
	Tools           *[]string `json:"tools"`
	CanDelegate     *bool     `json:"can_delegate"`
	DelegateTo      *[]string `json:"delegate_to"`
	MaxSteps        *int      `json:"max_steps"`
}

type fileConfig struct {
	Primary            *string             `json:"primary"`
	MaxDelegationDepth *int                `json:"max_delegation_depth"`
	ReplaceDefaults    bool                `json:"replace_defaults"`
	Roles              map[string]fileRole `json:"roles"`
}

// findRolesFile ищет файл ролей: ARES_ROLES_FILE (обязан существовать; относительный путь — от каталога настроек)
// → <settingsDir>/roles.json → <dataDir>/roles.json. Возвращает "" если файла нет.
func findRolesFile(cfg *config.Config, settingsDir string, env map[string]string) (string, error) {
	if raw := strings.TrimSpace(env["ARES_ROLES_FILE"]); raw != "" {
		path := raw
		if !filepath.IsAbs(path) && strings.TrimSpace(settingsDir) != "" {
			path = filepath.Join(settingsDir, path)
		}
		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
			return "", errors.New(i18n.T(i18n.FromEnv(env), "roles.error.fileMissing", raw, path))
		}
		return path, nil
	}
	candidates := []string{}
	if strings.TrimSpace(settingsDir) != "" {
		candidates = append(candidates, filepath.Join(settingsDir, "roles.json"))
	}
	if cfg != nil && strings.TrimSpace(cfg.DataDir) != "" {
		candidates = append(candidates, filepath.Join(cfg.DataDir, "roles.json"))
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	return "", nil
}

// Load загружает конфигурацию ролей: встроенные дефолты + (если есть) roles.json + env-переопределения.
// settingsDir — каталог настроек (обычно ~/.ares), от него ищется roles.json.
// availableTools — имена всех зарегистрированных тулов (встроенные + интеграционные) для валидации tools.
func Load(cfg *config.Config, settingsDir string, env map[string]string, availableTools []string) (*Config, error) {
	if env == nil {
		env = map[string]string{}
	}
	lang := i18n.FromEnv(env)
	if cfg == nil {
		return nil, errors.New(i18n.T(lang, "roles.error.noConfig"))
	}
	path, err := findRolesFile(cfg, settingsDir, env)
	if err != nil {
		return nil, err
	}
	var raw *fileConfig
	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, errors.New(i18n.T(lang, "roles.error.read", path, err))
		}
		var parsed fileConfig
		if err := json.Unmarshal(data, &parsed); err != nil {
			return nil, errors.New(i18n.T(lang, "roles.error.json", path, err))
		}
		raw = &parsed
	}
	available := make(map[string]bool, len(availableTools))
	for _, name := range availableTools {
		available[name] = true
	}
	result, err := buildConfig(cfg, env, raw, available, path != "")
	if err != nil {
		return nil, err
	}
	result.Source = path
	return result, nil
}

func buildConfig(cfg *config.Config, env map[string]string, raw *fileConfig, available map[string]bool, hasFile bool) (*Config, error) {
	lang := i18n.FromEnv(env)
	if rawEnv := strings.TrimSpace(env["ARES_LLM_TIMEOUT"]); rawEnv != "" {
		n, err := strconv.Atoi(rawEnv)
		if err != nil || n <= 0 {
			return nil, errors.New(i18n.T(lang, "roles.error.llmTimeoutGlobal", rawEnv))
		}
	}
	defaultLLMTimeout := cfg.LLMTimeout
	if defaultLLMTimeout <= 0 {
		defaultLLMTimeout = config.DefaultLLMTimeoutSeconds
	}
	defs := builtinDefs()
	out := &Config{
		Primary:            string(config.RoleOrchestrator),
		MaxDelegationDepth: 1,
		Roles:              map[string]*RoleConfig{},
	}
	replace := false
	if raw != nil {
		replace = raw.ReplaceDefaults
		if raw.MaxDelegationDepth != nil {
			if *raw.MaxDelegationDepth < 0 {
				return nil, errors.New(i18n.T(lang, "roles.error.maxDepth"))
			}
			out.MaxDelegationDepth = *raw.MaxDelegationDepth
		}
		if raw.Primary != nil {
			out.Primary = strings.TrimSpace(*raw.Primary)
		}
	}

	order := []string{}
	if !replace {
		for _, name := range builtinOrder {
			def := defs[name]
			description := def.description
			if lang == i18n.LangRU {
				description = def.descriptionRU
			}
			out.Roles[name] = &RoleConfig{
				Name:        name,
				Description: description,
				Tools:       append([]string(nil), def.tools...),
				CanDelegate: def.canDelegate,
				DelegateTo:  append([]string(nil), def.delegateTo...),
				MaxSteps:    cfg.MaxSteps,
				LLMTimeout:  defaultLLMTimeout,
				Builtin:     true,
			}
			order = append(order, name)
		}
	} else {
		if raw == nil || raw.Primary == nil || strings.TrimSpace(*raw.Primary) == "" {
			return nil, errors.New(i18n.T(lang, "roles.error.replacePrimary"))
		}
		out.Primary = strings.TrimSpace(*raw.Primary)
	}

	if raw != nil {
		names := make([]string, 0, len(raw.Roles))
		for name := range raw.Roles {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			if strings.TrimSpace(name) == "" || strings.ContainsAny(name, " \t\r\n/\\") {
				return nil, errors.New(i18n.T(lang, "roles.error.roleName", name))
			}
			fr := raw.Roles[name]
			rc, exists := out.Roles[name]
			if !exists {
				if fr.SystemPrompt == nil || strings.TrimSpace(*fr.SystemPrompt) == "" {
					return nil, errors.New(i18n.T(lang, "roles.error.newSystemPrompt", name))
				}
				if fr.Tools == nil {
					return nil, errors.New(i18n.T(lang, "roles.error.newTools", name))
				}
				rc = &RoleConfig{Name: name, MaxSteps: cfg.MaxSteps, LLMTimeout: defaultLLMTimeout}
				out.Roles[name] = rc
				order = append(order, name)
			}
			if fr.Description != nil {
				rc.Description = strings.TrimSpace(*fr.Description)
			}
			if fr.Provider != nil {
				rc.Provider = *fr.Provider
			}
			if fr.Model != nil {
				rc.Model = strings.TrimSpace(*fr.Model)
			}
			if fr.BaseURL != nil {
				rc.BaseURL = strings.TrimSpace(*fr.BaseURL)
			}
			if fr.APIKeyEnv != nil {
				rc.APIKeyEnv = strings.TrimSpace(*fr.APIKeyEnv)
			}
			if fr.ReasoningEffort != nil {
				rc.ReasoningEffort = *fr.ReasoningEffort
			}
			if fr.LLMTimeout != nil {
				if *fr.LLMTimeout <= 0 {
					return nil, errors.New(i18n.T(lang, "roles.error.llmTimeout", name))
				}
				rc.LLMTimeout = *fr.LLMTimeout
			}
			if fr.SystemPrompt != nil {
				rc.SystemPrompt = *fr.SystemPrompt
			}
			if fr.Tools != nil {
				list := append([]string(nil), (*fr.Tools)...)
				wildcard := false
				for _, toolName := range list {
					switch {
					case toolName == WildcardTools:
						wildcard = true
					case toolName == DelegateToolName:
						return nil, errors.New(i18n.T(lang, "roles.error.delegateInTools", name, DelegateToolName))
					case strings.TrimSpace(toolName) == "":
						return nil, errors.New(i18n.T(lang, "roles.error.emptyTool", name))
					}
				}
				rc.Tools = list
				rc.ToolsWildcard = wildcard
			}
			if fr.CanDelegate != nil {
				rc.CanDelegate = *fr.CanDelegate
			}
			if fr.DelegateTo != nil {
				// Явный список (в т.ч. пустой []) сохраняем как есть: [] = «никому нельзя».
				explicit := make([]string, len(*fr.DelegateTo))
				copy(explicit, *fr.DelegateTo)
				rc.DelegateTo = explicit
			}
			if fr.MaxSteps != nil {
				if *fr.MaxSteps < 1 {
					return nil, errors.New(i18n.T(lang, "roles.error.maxSteps", name))
				}
				rc.MaxSteps = *fr.MaxSteps
			}
		}
	}

	// delegate_to по умолчанию (nil — поле не задано): все остальные роли.
	// У встроенных ролей дефолт уже проставлен (orchestrator → worker/reviewer/worker-very-smart).
	for _, name := range order {
		rc := out.Roles[name]
		if rc.DelegateTo != nil {
			continue
		}
		targets := make([]string, 0, len(order)-1)
		for _, other := range order {
			if other != name {
				targets = append(targets, other)
			}
		}
		rc.DelegateTo = targets
	}

	for _, name := range order {
		rc := out.Roles[name]
		for _, target := range rc.DelegateTo {
			if _, ok := out.Roles[target]; !ok {
				return nil, errors.New(i18n.T(lang, "roles.error.unknownDelegateTo", name, target))
			}
		}
	}

	if _, ok := out.Roles[out.Primary]; !ok {
		return nil, errors.New(i18n.T(lang, "roles.error.primaryNotFound", out.Primary, strings.Join(order, ", ")))
	}

	if hasFile {
		for _, name := range order {
			rc := out.Roles[name]
			if rc.ToolsWildcard {
				continue
			}
			for _, toolName := range rc.Tools {
				// MCP-серверы опциональны (mcp.json может отсутствовать/быть недоступен):
				// отсутствующий mcp_*-тул просто не попадёт в ToolsForRole.
				if strings.HasPrefix(toolName, "mcp_") {
					continue
				}
				if !available[toolName] {
					return nil, errors.New(i18n.T(lang, "roles.error.unknownTool", name, toolName, strings.Join(sortedKeys(available), ", ")))
				}
			}
		}
	}

	for _, name := range order {
		rc := out.Roles[name]
		if err := resolveRole(cfg, env, rc, lang); err != nil {
			return nil, err
		}
		if rc.MaxSteps < 1 {
			rc.MaxSteps = cfg.MaxSteps
		}
	}
	out.Order = order
	return out, nil
}

func sortedKeys(set map[string]bool) []string {
	keys := make([]string, 0, len(set))
	for key := range set {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func roleEnvLookup(env map[string]string, role, suffix string) string {
	prefixes := []string{config.RoleEnvPrefix(config.RoleName(role))}
	if generic := config.GenericEnvPrefix(role); generic != prefixes[0] {
		prefixes = append(prefixes, generic)
	}
	for _, prefix := range prefixes {
		if value := strings.TrimSpace(env["ARES_"+prefix+"_"+suffix]); value != "" {
			return value
		}
	}
	return ""
}

func defaultModelForProvider(provider string) string {
	if provider == config.ProviderAnthropic {
		return DefaultAnthropicModel
	}
	return "deepseek-flash"
}

func defaultBaseURLForProvider(provider string) string {
	if provider == config.ProviderAnthropic {
		return DefaultAnthropicBaseURL
	}
	return "https://api.deepseek.com"
}

// resolveRole применяет приоритет: env-переопределения роли > файл ролей > глобальные env > дефолты провайдера.
func resolveRole(cfg *config.Config, env map[string]string, rc *RoleConfig, lang string) error {
	// provider
	provider := strings.ToLower(strings.TrimSpace(roleEnvLookup(env, rc.Name, "PROVIDER")))
	if provider == "" {
		provider = strings.ToLower(strings.TrimSpace(rc.Provider))
	}
	if provider == "" {
		provider = strings.ToLower(strings.TrimSpace(env["ARES_PROVIDER"]))
	}
	if provider == "" {
		provider = strings.ToLower(strings.TrimSpace(cfg.Provider))
	}
	if provider == "" {
		provider = config.ProviderOpenAI
	}
	if !config.ValidProvider(provider) {
		return errors.New(i18n.T(lang, "roles.error.provider", rc.Name, provider))
	}
	rc.Provider = provider

	// reasoning effort
	effort := strings.ToLower(strings.TrimSpace(roleEnvLookup(env, rc.Name, "REASONING_EFFORT")))
	if effort == "" {
		effort = strings.ToLower(strings.TrimSpace(rc.ReasoningEffort))
	}
	if effort == "" {
		effort = strings.ToLower(strings.TrimSpace(env["ARES_REASONING_EFFORT"]))
	}
	if effort == "" {
		effort = strings.ToLower(strings.TrimSpace(cfg.ReasoningEffort))
	}
	if !config.ValidReasoningEffort(effort) {
		return errors.New(i18n.T(lang, "roles.error.effort", rc.Name, effort))
	}
	rc.ReasoningEffort = effort

	// llm timeout (секунды): role env > roles.json > global env/cfg > 120
	if raw := roleEnvLookup(env, rc.Name, "LLM_TIMEOUT"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			return errors.New(i18n.T(lang, "roles.error.llmTimeoutEnv", rc.Name, raw))
		}
		rc.LLMTimeout = n
	}
	if rc.LLMTimeout <= 0 {
		rc.LLMTimeout = cfg.LLMTimeout
	}
	if rc.LLMTimeout <= 0 {
		rc.LLMTimeout = config.DefaultLLMTimeoutSeconds
	}

	// model
	model := roleEnvLookup(env, rc.Name, "MODEL")
	if model == "" {
		model = rc.Model
	}
	if model == "" {
		model = strings.TrimSpace(env["ARES_MODEL"])
	}
	if model == "" {
		model = defaultModelForProvider(provider)
	}
	rc.Model = model

	// base_url
	baseURL := roleEnvLookup(env, rc.Name, "BASE_URL")
	if baseURL == "" {
		baseURL = rc.BaseURL
	}
	if baseURL == "" {
		baseURL = strings.TrimSpace(env["ARES_BASE_URL"])
	}
	if baseURL == "" {
		baseURL = defaultBaseURLForProvider(provider)
	}
	rc.BaseURL = strings.TrimRight(baseURL, "/")

	// api key: api_key_env → ARES_<ROLE>_API_KEY → глобальный AI_API_KEY/ARES_API_KEY
	apiKey := ""
	if rc.APIKeyEnv != "" {
		apiKey = strings.TrimSpace(env[rc.APIKeyEnv])
	}
	if apiKey == "" {
		apiKey = roleEnvLookup(env, rc.Name, "API_KEY")
	}
	if apiKey == "" {
		apiKey = cfg.APIKey
	}
	rc.APIKey = apiKey
	return nil
}
