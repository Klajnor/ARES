// Package roles — конфигурируемые агенты/роли ARES: встроенные агенты (orchestrator_smart,
// orchestrator, build, plan, worker, reviewer, worker-very-smart), загрузка agents.json и legacy
// roles.json, слияние с дефолтами, валидация тулов/делегирования, выбор провайдера/модели/endpoint/ключа.
package roles

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"ares/internal/config"
	"ares/internal/i18n"
	"ares/internal/providers"
	"ares/internal/security"
	"ares/internal/tools"
)

// DelegateToolName — зарезервированное имя инструмента делегирования.
const DelegateToolName = "delegate"

// WildcardTools — "*" в списке tools: все зарегистрированные тулы, кроме delegate.
const WildcardTools = "*"

// Режимы агента (agents.json mode).
const (
	ModePrimary  = "primary"
	ModeSubagent = "subagent"
	ModeAll      = "all"
)

// ValidMode сообщает, что режим агента поддерживается (пусто — допустимо только для legacy).
func ValidMode(mode string) bool {
	switch mode {
	case ModePrimary, ModeSubagent, ModeAll:
		return true
	}
	return false
}

// DefaultAnthropicBaseURL и DefaultAnthropicModel — дефолты для провайдера anthropic,
// если base_url/model не заданы явно (env/agents.json/roles.json).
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
	"self_config":       true,
	"workspace_list":    true,
	"workspace_read":    true,
	"workspace_write":   true,
	"edit":              true,
	"grep":              true,
	"glob":              true,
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
	"shell_process":     true,
	"knowledge_write":   true,
	"knowledge_read":    true,
	"knowledge_search":  true,
	"knowledge_list":    true,
	"knowledge_sync":    true,
	"integrations_list": true,
	"skill_read":        true,
	"ask_user":          true,
	"delegate":          true,
}

// RoleConfig — итоговая конфигурация агента/роли (после слияния файлов, env и дефолтов).
type RoleConfig struct {
	Name        string
	Description string
	Mode        string // primary | subagent | all
	Hidden      bool   // скрыт из пикеров/списков субагентов, но запускаем по имени
	Provider    string // тип API: "openai" | "anthropic"
	// ProviderID — ID провайдера в каталоге пресетов/models.json (например "deepseek",
	// "alibaba"); по нему выбирается корзина ключа в provider_keys.
	ProviderID string
	Model      string
	// FallbackModels — сырые строки fallback из agents.json ("preset/model#effort" или
	// "model"); порядок попыток резервных моделей при сбое провайдера, пусто = без fallback.
	FallbackModels  []string
	BaseURL         string
	APIKey          string
	APIKeyEnv       string // имя env-переменной с ключом из конфига (если задано)
	ReasoningEffort string // minimal|low|medium|high|xhigh|max|"" (не задан)
	LLMTimeout      int    // таймаут LLM-запроса, секунды (роль → global → 120)
	SystemPrompt    string // пользовательский промпт; "" = встроенный дефолт
	Tools           []string
	ToolsWildcard   bool
	// ToolsStrict — поле tools задано явно в agents.json (без "*"): точный allowlist,
	// не пополняется автоматически MCP/плагинными/интеграционными тулами (поддерживаются
	// точные имена mcp_*/plugin_* и префиксные шаблоны mcp_<prefix>*/plugin_<prefix>*;
	// префикс до "*" сравнивается буквально — для конкретного сервера указывайте
	// разделитель "_": mcp_github_*).
	ToolsStrict bool
	// ToolsRestricted — in-memory признак CLI --tools (не из файла): ToolsForRole возвращает
	// только перечисленные в Tools инструменты в их порядке, без автодобавления не-встроенных.
	ToolsRestricted bool
	CanDelegate     bool
	DelegateTo      []string
	MaxSteps        int
	// MaxCostUSD — лимит суммарной стоимости корневого хода в USD включая делегированных
	// субагентов (agents.json max_cost_usd); 0 — без лимита (по умолчанию).
	MaxCostUSD float64
	Builtin    bool
}

// Config — итоговая конфигурация агентов/ролей.
type Config struct {
	Primary            string
	MaxDelegationDepth int
	Roles              map[string]*RoleConfig
	Order              []string
	// Source — путь к загруженному agents.json, иначе roles.json; "" = только встроенные дефолты.
	Source string
}

// Role возвращает конфигурацию роли/агента или nil.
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

// PrimaryRole возвращает конфигурацию основной роли/агента.
func (c *Config) PrimaryRole() *RoleConfig {
	if c == nil {
		return nil
	}
	return c.Roles[c.Primary]
}

// IsPrimaryRole сообщает, что роль существует и может быть основной (mode primary|all).
// Hidden не мешает: скрытость влияет только на пикеры; subagent-only роли не подходят.
func (c *Config) IsPrimaryRole(name string) bool {
	if c == nil {
		return false
	}
	rc := c.Roles[name]
	if rc == nil {
		return false
	}
	return rc.Mode == ModePrimary || rc.Mode == ModeAll
}

// PrimaryAgents возвращает упорядоченный список агентов, доступных как основной
// (mode primary|all, не hidden) — для будущего переключателя /agent.
func (c *Config) PrimaryAgents() []*RoleConfig {
	if c == nil {
		return nil
	}
	out := make([]*RoleConfig, 0, len(c.Order))
	for _, name := range c.Order {
		rc := c.Roles[name]
		if rc == nil || rc.Hidden {
			continue
		}
		if rc.Mode == ModePrimary || rc.Mode == ModeAll {
			out = append(out, rc)
		}
	}
	return out
}

// ToolNames возвращает имена инструментов из списка.
func ToolNames(all []tools.Tool) []string {
	names := make([]string, 0, len(all))
	for _, tool := range all {
		names = append(names, tool.Name)
	}
	return names
}

// matchesStrictExternalTool сообщает, что внешний (mcp_* или plugin_*) тул покрыт
// префиксным шаблоном <prefix>* из Tools роли.
func matchesStrictExternalTool(patterns []string, toolName string) bool {
	for _, pattern := range patterns {
		if !strings.HasSuffix(pattern, "*") {
			continue
		}
		if !strings.HasPrefix(pattern, "mcp_") && !strings.HasPrefix(pattern, "plugin_") {
			continue
		}
		if strings.HasPrefix(toolName, strings.TrimSuffix(pattern, "*")) {
			return true
		}
	}
	return false
}

// ToolsForRole возвращает тулы, доступные роли: встроенные по списку роли (или все при "*"),
// а также (если tools задан не строго) все MCP/плагинные/интеграционные тулы кроме delegate.
// При ToolsStrict (явный tools в agents.json) не-builtin тулы попадают только по точному
// имени или префиксному шаблону mcp_<prefix>*/plugin_<prefix>*. delegate добавляется отдельно
// по can_delegate. Роль explore НИКОГДА не получает plugin_*-тулы.
func (c *Config) ToolsForRole(role string, all []tools.Tool) []tools.Tool {
	rc := c.Role(role)
	if rc == nil {
		return nil
	}
	isExplore := role == "explore"
	if rc.ToolsRestricted {
		byName := make(map[string]tools.Tool, len(all))
		for _, tool := range all {
			if tool.Name == DelegateToolName {
				continue
			}
			if isExplore && strings.HasPrefix(tool.Name, "plugin_") {
				continue
			}
			byName[tool.Name] = tool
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
		if isExplore && strings.HasPrefix(tool.Name, "plugin_") {
			continue
		}
		if rc.ToolsWildcard || allowed[tool.Name] {
			out = append(out, tool)
			continue
		}
		if rc.ToolsStrict {
			if (strings.HasPrefix(tool.Name, "mcp_") || strings.HasPrefix(tool.Name, "plugin_")) && matchesStrictExternalTool(rc.Tools, tool.Name) {
				out = append(out, tool)
			}
			continue
		}
		if !BuiltinToolNames[tool.Name] {
			out = append(out, tool)
		}
	}
	return out
}

// ---------- встроенные дефолты ----------

var readTools = []string{"self_list", "self_read", "self_log", "self_diff", "self_checks", "self_branch", "self_config", "workspace_list", "workspace_read", "grep", "glob", "usage_stats", "web_fetch", "projects_list", "project_get", "task_current", "go_sdk", "evolution_setup", "shell_exec", "integrations_list", "skill_read", "shell_process"}
var knowReadTools = []string{"knowledge_read", "knowledge_search", "knowledge_list", "knowledge_sync"}
var pushTools = []string{"self_push", "self_merge"}
var trialTools = []string{"self_trial"}

// exploreTools — строгий read-only набор субагента explore: только параллельные тулы
// чтения/поиска, без shell_exec/self_config/self_branch/go_sdk и любых write-тулов.
var exploreTools = []string{"grep", "glob", "self_list", "self_read", "workspace_list", "workspace_read", "self_log", "self_diff"}

func concat(parts ...[]string) []string {
	out := []string{}
	for _, part := range parts {
		out = append(out, part...)
	}
	return out
}

var (
	workerTools       = concat(readTools, knowReadTools, pushTools, trialTools, []string{"self_write", "self_commit", "self_reset", "knowledge_write", "workspace_write", "edit", "task_set_projects", "task_set_status"})
	reviewerTools     = concat(readTools, knowReadTools)
	orchestratorTools = concat(readTools, knowReadTools, pushTools, trialTools, []string{"knowledge_write", "task_set_projects", "task_set_status", "ask_user", "edit"})
	// ask_user — только у основных агентов (build/plan — их вариации worker/reviewer + ask_user).
	buildTools = concat(workerTools, []string{"ask_user"})
	planTools  = concat(reviewerTools, []string{"ask_user"})
)

type builtinDef struct {
	name          string
	description   string // English (default)
	descriptionRU string
	mode          string
	tools         []string
	canDelegate   bool
	delegateTo    []string
	prompt        func(c *Config, role string, opts PromptOptions) string
}

var builtinOrder = []string{"orchestrator_smart", "orchestrator", "build", "plan", "worker", "reviewer", "worker-very-smart", "explore"}

func builtinDefs() map[string]builtinDef {
	return map[string]builtinDef{
		"orchestrator_smart": {
			name:          "orchestrator_smart",
			description:   "Smart orchestrator: plans, delegates and escalates to worker-very-smart",
			descriptionRU: "Умный оркестратор: планирует, делегирует и эскалирует на worker-very-smart",
			mode:          ModePrimary,
			tools:         orchestratorTools,
			canDelegate:   true,
			delegateTo:    []string{"worker", "reviewer", "worker-very-smart", "explore"},
			prompt:        orchestratorPrompt,
		},
		"orchestrator": {
			name:          "orchestrator",
			description:   "Simple orchestrator: plans and delegates to worker and reviewer",
			descriptionRU: "Простой оркестратор: планирует и делегирует worker и reviewer",
			mode:          ModePrimary,
			tools:         orchestratorTools,
			canDelegate:   true,
			delegateTo:    []string{"worker", "reviewer"},
			prompt:        simpleOrchestratorPrompt,
		},
		"build": {
			name:          "build",
			description:   "Coding agent: edits code and runs commands",
			descriptionRU: "Агент разработки: меняет код и запускает команды",
			mode:          ModePrimary,
			tools:         buildTools,
			prompt:        buildPrompt,
		},
		"plan": {
			name:          "plan",
			description:   "Read-only planner: studies the task and produces a step-by-step plan",
			descriptionRU: "Планировщик только для чтения: изучает задачу и составляет пошаговый план",
			mode:          ModePrimary,
			tools:         planTools,
			prompt:        planPrompt,
		},
		"worker": {
			name:          "worker",
			description:   "Executor: implements the assigned task and runs checks",
			descriptionRU: "Исполнитель: реализует порученную задачу и запускает проверки",
			mode:          ModeSubagent,
			tools:         workerTools,
			prompt:        workerPrompt,
		},
		"reviewer": {
			name:          "reviewer",
			description:   "Critic: reviews changes without modifying the repository",
			descriptionRU: "Критик: проверяет изменения, не меняя репозиторий",
			mode:          ModeSubagent,
			tools:         reviewerTools,
			prompt:        reviewerPrompt,
		},
		"worker-very-smart": {
			name:          "worker-very-smart",
			description:   "Stronger executor for tasks not accepted after worker",
			descriptionRU: "Усиленный исполнитель для задач, не прошедших приёмку после worker",
			mode:          ModeSubagent,
			tools:         workerTools,
			prompt:        verySmartPrompt,
		},
		"explore": {
			name:          "explore",
			description:   "Fast read-only code search: finds relevant files, symbols and line ranges and returns a compact summary",
			descriptionRU: "Быстрый поиск по коду (только чтение): находит нужные файлы, символы и строки и возвращает краткую выжимку",
			mode:          ModeSubagent,
			tools:         exploreTools,
			canDelegate:   false,
			prompt:        explorePrompt,
		},
	}
}

// ---------- загрузка roles.json (legacy) ----------

type fileRole struct {
	Description     *string   `json:"description"`
	Mode            *string   `json:"mode"`
	Hidden          *bool     `json:"hidden"`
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

// ---------- загрузка agents.json ----------

type fileAgent struct {
	Description *string         `json:"description"`
	Mode        *string         `json:"mode"`
	Model       json.RawMessage `json:"model"`
	Fallback    *[]string       `json:"fallback,omitempty"`
	Thinking    *string         `json:"thinking"`
	System      *string         `json:"system"`
	Tools       *[]string       `json:"tools"`
	CanDelegate *bool           `json:"can_delegate"`
	DelegateTo  *[]string       `json:"delegate_to"`
	MaxSteps    *int            `json:"max_steps"`
	Steps       *int            `json:"steps"`
	MaxCostUSD  *float64        `json:"max_cost_usd,omitempty"`
	Provider    *string         `json:"provider"`
	BaseURL     *string         `json:"base_url"`
	APIKeyEnv   *string         `json:"api_key_env"`
	Hidden      *bool           `json:"hidden"`
	Disabled    *bool           `json:"disabled"`
}

type agentsFileConfig struct {
	DefaultAgent *string              `json:"default_agent"`
	Agents       map[string]fileAgent `json:"agents"`
}

type modelFileObject struct {
	Preset   *string `json:"preset"`
	Model    *string `json:"model"`
	Thinking *string `json:"thinking"`
}

func decodeStrictJSON(data []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("unexpected trailing JSON")
		}
		return err
	}
	return nil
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

// findAgentsFile ищет agents.json: ARES_AGENTS_FILE (обязан существовать; относительный путь — от
// каталога настроек) → <settingsDir>/agents.json → <dataDir>/agents.json. "" = файла нет.
func findAgentsFile(cfg *config.Config, settingsDir string, env map[string]string) (string, error) {
	if raw := strings.TrimSpace(env["ARES_AGENTS_FILE"]); raw != "" {
		path := raw
		if !filepath.IsAbs(path) && strings.TrimSpace(settingsDir) != "" {
			path = filepath.Join(settingsDir, path)
		}
		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
			return "", errors.New(i18n.T(i18n.FromEnv(env), "roles.error.agentsFileMissing", raw, path))
		}
		return path, nil
	}
	candidates := []string{}
	if strings.TrimSpace(settingsDir) != "" {
		candidates = append(candidates, filepath.Join(settingsDir, "agents.json"))
	}
	if cfg != nil && strings.TrimSpace(cfg.DataDir) != "" {
		candidates = append(candidates, filepath.Join(cfg.DataDir, "agents.json"))
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	return "", nil
}

// Load загружает конфигурацию агентов/ролей: встроенные дефолты + agents.json (если есть) +
// legacy roles.json (если есть) + env-переопределения. settingsDir — каталог настроек (обычно ~/.ares).
// availableTools — имена всех зарегистрированных тулов (встроенные + интеграционные) для валидации tools.
func Load(cfg *config.Config, settingsDir string, env map[string]string, availableTools []string) (*Config, error) {
	if env == nil {
		env = map[string]string{}
	}
	lang := i18n.FromEnv(env)
	if cfg == nil {
		return nil, errors.New(i18n.T(lang, "roles.error.noConfig"))
	}
	agentsPath, err := findAgentsFile(cfg, settingsDir, env)
	if err != nil {
		return nil, err
	}
	var rawAgents *agentsFileConfig
	if agentsPath != "" {
		data, err := os.ReadFile(agentsPath)
		if err != nil {
			return nil, errors.New(i18n.T(lang, "roles.error.agentsRead", agentsPath, err))
		}
		parsed, err := parseAgentsContent(data, agentsPath, lang)
		if err != nil {
			return nil, err
		}
		rawAgents = parsed
	}
	path, err := findRolesFile(cfg, settingsDir, env)
	if err != nil {
		return nil, err
	}
	raw, err := loadRolesFile(path, lang)
	if err != nil {
		return nil, err
	}
	result, err := buildConfig(cfg, env, raw, rawAgents, availableToolSet(availableTools), path != "" || agentsPath != "", loadPresets(settingsDir))
	if err != nil {
		return nil, err
	}
	result.Source = path
	if agentsPath != "" {
		result.Source = agentsPath
	}
	return result, nil
}

func parseAgentsContent(data []byte, source, lang string) (*agentsFileConfig, error) {
	var parsed agentsFileConfig
	if err := decodeStrictJSON(data, &parsed); err != nil {
		return nil, errors.New(i18n.T(lang, "roles.error.agentsJSON", source, err))
	}
	return &parsed, nil
}

func loadRolesFile(path, lang string) (*fileConfig, error) {
	if path == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New(i18n.T(lang, "roles.error.read", path, err))
	}
	var parsed fileConfig
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, errors.New(i18n.T(lang, "roles.error.json", path, err))
	}
	return &parsed, nil
}

func availableToolSet(availableTools []string) map[string]bool {
	available := make(map[string]bool, len(availableTools))
	for _, name := range availableTools {
		available[name] = true
	}
	return available
}

func loadPresets(settingsDir string) []providers.Provider {
	presets, err := providers.Load(settingsDir)
	if err != nil {
		return providers.Presets()
	}
	return presets
}

// ValidateAgentsContent проверяет кандидат содержимого agents.json без записи файлов:
// строгий разбор JSON + слияние со встроенными агентами и legacy roles.json + валидации
// (тот же путь, что у Load, но content используется вместо файла agents.json).
func ValidateAgentsContent(cfg *config.Config, settingsDir string, env map[string]string, availableTools []string, content []byte) (*Config, error) {
	if env == nil {
		env = map[string]string{}
	}
	lang := i18n.FromEnv(env)
	if cfg == nil {
		return nil, errors.New(i18n.T(lang, "roles.error.noConfig"))
	}
	source, _, err := AgentsFilePath(settingsDir, cfg.DataDir, env)
	if err != nil {
		return nil, err
	}
	if source == "" {
		source = "agents.json"
	}
	rawAgents, err := parseAgentsContent(content, source, lang)
	if err != nil {
		return nil, err
	}
	path, err := findRolesFile(cfg, settingsDir, env)
	if err != nil {
		return nil, err
	}
	raw, err := loadRolesFile(path, lang)
	if err != nil {
		return nil, err
	}
	result, err := buildConfig(cfg, env, raw, rawAgents, availableToolSet(availableTools), true, loadPresets(settingsDir))
	if err != nil {
		return nil, err
	}
	result.Source = source
	return result, nil
}

// ---------- разбор model-спецификации agents.json ----------

type modelSelection struct {
	present   bool
	presetID  string
	model     string
	effort    string
	hasEffort bool
}

func parseModelString(raw, agent, lang string) (modelSelection, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return modelSelection{}, errors.New(i18n.T(lang, "roles.error.modelSpec", agent))
	}
	sel := modelSelection{present: true}
	if i := strings.LastIndex(s, "#"); i >= 0 {
		effort := strings.ToLower(strings.TrimSpace(s[i+1:]))
		if effort == "" || !config.ValidReasoningEffort(effort) {
			return modelSelection{}, errors.New(i18n.T(lang, "roles.error.agentThinking", agent, s[i+1:]))
		}
		sel.effort, sel.hasEffort = effort, true
		s = strings.TrimSpace(s[:i])
	}
	if s == "" {
		return modelSelection{}, errors.New(i18n.T(lang, "roles.error.modelSpec", agent))
	}
	if i := strings.Index(s, "/"); i >= 0 {
		preset := strings.TrimSpace(s[:i])
		model := strings.TrimSpace(s[i+1:])
		if preset == "" || model == "" {
			return modelSelection{}, errors.New(i18n.T(lang, "roles.error.modelSpec", agent))
		}
		sel.presetID, sel.model = preset, model
		return sel, nil
	}
	sel.model = s
	return sel, nil
}

func parseAgentModel(raw json.RawMessage, agent, lang string) (modelSelection, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return modelSelection{}, nil
	}
	switch trimmed[0] {
	case '"':
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return modelSelection{}, errors.New(i18n.T(lang, "roles.error.modelSpec", agent))
		}
		return parseModelString(s, agent, lang)
	case '{':
		var obj modelFileObject
		if err := decodeStrictJSON(trimmed, &obj); err != nil {
			return modelSelection{}, errors.New(i18n.T(lang, "roles.error.modelObject", agent, err))
		}
		if obj.Model == nil || strings.TrimSpace(*obj.Model) == "" {
			return modelSelection{}, errors.New(i18n.T(lang, "roles.error.modelSpec", agent))
		}
		sel := modelSelection{present: true, model: strings.TrimSpace(*obj.Model)}
		if obj.Preset != nil && strings.TrimSpace(*obj.Preset) != "" {
			sel.presetID = strings.TrimSpace(*obj.Preset)
		}
		if obj.Thinking != nil {
			effort := strings.ToLower(strings.TrimSpace(*obj.Thinking))
			if effort != "" && !config.ValidReasoningEffort(effort) {
				return modelSelection{}, errors.New(i18n.T(lang, "roles.error.agentThinking", agent, *obj.Thinking))
			}
			sel.effort, sel.hasEffort = effort, effort != ""
		}
		return sel, nil
	default:
		return modelSelection{}, errors.New(i18n.T(lang, "roles.error.modelSpec", agent))
	}
}

func findPreset(list []providers.Provider, id string) (providers.Provider, bool) {
	for _, preset := range list {
		if strings.EqualFold(preset.ID, strings.TrimSpace(id)) {
			return preset, true
		}
	}
	return providers.Provider{}, false
}

func presetIDs(list []providers.Provider) string {
	ids := make([]string, 0, len(list))
	for _, preset := range list {
		ids = append(ids, preset.ID)
	}
	return strings.Join(ids, ", ")
}

// applyModelSelection задаёт модель и (если preset указан) provider/base URL из пресета.
// Явные поля provider/base_url/thinking применяются вызывающим кодом после этого.
func applyModelSelection(rc *RoleConfig, sel modelSelection, presets []providers.Provider, lang string) error {
	if !sel.present {
		return nil
	}
	rc.Model = sel.model
	if sel.presetID != "" {
		preset, ok := findPreset(presets, sel.presetID)
		if !ok {
			return errors.New(i18n.T(lang, "roles.error.presetNotFound", rc.Name, sel.presetID, presetIDs(presets)))
		}
		rc.ProviderID = preset.ID
		if preset.API != "" {
			rc.Provider = preset.API
		}
		if preset.BaseURL != "" {
			rc.BaseURL = preset.BaseURL
		}
	}
	if sel.hasEffort {
		rc.ReasoningEffort = sel.effort
	}
	return nil
}

// ResolveModelSpec резолвит один модельный спек ("preset/model#effort", "model#effort",
// "preset/model" или "model") поверх базовой роли: "preset/model" берёт Provider/BaseURL/
// ProviderID пресета, "model" без '/' сохраняет провайдера/базу базовой роли; APIKey,
// APIKeyEnv и FallbackModels очищаются (ключ резолвит вызывающий рантайм).
func ResolveModelSpec(presets []providers.Provider, base RoleConfig, spec, lang string) (RoleConfig, error) {
	if strings.TrimSpace(lang) == "" {
		lang = i18n.Lang()
	}
	sel, err := parseModelString(strings.TrimSpace(spec), base.Name, lang)
	if err != nil {
		return RoleConfig{}, err
	}
	out := base
	out.FallbackModels = nil
	out.APIKey = ""
	// Ролевой api_key_env привязан к основному провайдеру роли; кандидату
	// другого endpoint его ключ не подходит (тот же endpoint наследует ключ
	// базовой роли отдельно через ResolveFallbackKey).
	out.APIKeyEnv = ""
	if err := applyModelSelection(&out, sel, presets, lang); err != nil {
		return RoleConfig{}, err
	}
	return out, nil
}

// ResolveFallbackModels резолвит FallbackModels базовой роли в список RoleConfig
// (порядок сохраняется): "preset/model" берёт Provider/BaseURL/ProviderID пресета,
// "model" без '/' сохраняет провайдера/базу базовой роли; APIKey очищается (ключ
// каждого кандидата резолвит вызывающий рантайм).
func ResolveFallbackModels(list []providers.Provider, base RoleConfig, lang string) ([]RoleConfig, error) {
	if strings.TrimSpace(lang) == "" {
		lang = i18n.Lang()
	}
	out := make([]RoleConfig, 0, len(base.FallbackModels))
	for _, raw := range base.FallbackModels {
		fb, err := ResolveModelSpec(list, base, raw, lang)
		if err != nil {
			return nil, err
		}
		out = append(out, fb)
	}
	return out, nil
}

func applyTools(rc *RoleConfig, raw []string, lang string) error {
	list := append([]string(nil), raw...)
	wildcard := false
	for _, toolName := range list {
		switch {
		case toolName == WildcardTools:
			wildcard = true
		case toolName == DelegateToolName:
			return errors.New(i18n.T(lang, "roles.error.delegateInTools", rc.Name, DelegateToolName))
		case strings.TrimSpace(toolName) == "":
			return errors.New(i18n.T(lang, "roles.error.emptyTool", rc.Name))
		}
	}
	rc.Tools = list
	rc.ToolsWildcard = wildcard
	return nil
}

// agentFieldMask — какие поля явно задал agents.json (они имеют приоритет над legacy roles.json).
type agentFieldMask struct {
	description bool
	mode        bool
	hidden      bool
	provider    bool
	model       bool
	baseURL     bool
	apiKeyEnv   bool
	effort      bool
	system      bool
	tools       bool
	canDelegate bool
	delegateTo  bool
	maxSteps    bool
	maxCostUSD  bool
}

// applyFileAgent применяет поля записи agents.json к RoleConfig (модель резолвится по пресетам)
// и отмечает явно заданные поля в mask.
func applyFileAgent(rc *RoleConfig, fa fileAgent, presets []providers.Provider, lang string, mask *agentFieldMask) error {
	if mask == nil {
		mask = &agentFieldMask{}
	}
	sel, err := parseAgentModel(fa.Model, rc.Name, lang)
	if err != nil {
		return err
	}
	if sel.present {
		mask.model = true
	}
	if err := applyModelSelection(rc, sel, presets, lang); err != nil {
		return err
	}
	if sel.hasEffort {
		mask.effort = true
	}
	if sel.presetID != "" {
		mask.provider = true
		if rc.BaseURL != "" {
			mask.baseURL = true
		}
	}
	if fa.Provider != nil {
		v := strings.TrimSpace(*fa.Provider)
		lower := strings.ToLower(v)
		mask.provider = true
		if lower == "openai" || lower == "anthropic" {
			// Явный API-тип: перекрывает ProviderID пресета модели; без base_url сбрасываем
			// preset-derived URL, чтобы применился дефолт провайдера.
			rc.Provider = lower
			rc.ProviderID = ""
			if fa.BaseURL == nil {
				rc.BaseURL = ""
				mask.baseURL = false
			}
		} else {
			p, ok := findPreset(presets, v)
			if !ok {
				return errors.New(i18n.T(lang, "roles.error.agentProviderIDUnknown", rc.Name, v))
			}
			rc.ProviderID = p.ID
			rc.Provider = p.API
			if fa.BaseURL == nil {
				rc.BaseURL = p.BaseURL
				mask.baseURL = true
			}
		}
	}
	if fa.BaseURL != nil {
		rc.BaseURL = strings.TrimSpace(*fa.BaseURL)
		mask.baseURL = true
	}
	if fa.Fallback != nil {
		if len(*fa.Fallback) > 8 {
			return errors.New(i18n.T(lang, "roles.error.agentFallbackTooLong", rc.Name, len(*fa.Fallback)))
		}
		clean := make([]string, 0, len(*fa.Fallback))
		for _, raw := range *fa.Fallback {
			spec := strings.TrimSpace(raw)
			sel, err := parseModelString(spec, rc.Name, lang)
			if err != nil {
				return err
			}
			tmp := *rc
			if err := applyModelSelection(&tmp, sel, presets, lang); err != nil {
				return err
			}
			clean = append(clean, spec)
		}
		rc.FallbackModels = clean
	}
	if fa.Thinking != nil {
		effort := strings.ToLower(strings.TrimSpace(*fa.Thinking))
		if effort != "" && !config.ValidReasoningEffort(effort) {
			return errors.New(i18n.T(lang, "roles.error.agentThinking", rc.Name, *fa.Thinking))
		}
		rc.ReasoningEffort = effort
		mask.effort = true
	}
	if fa.Description != nil {
		rc.Description = strings.TrimSpace(*fa.Description)
		mask.description = true
	}
	if fa.Mode != nil {
		mode := strings.ToLower(strings.TrimSpace(*fa.Mode))
		if !ValidMode(mode) {
			return errors.New(i18n.T(lang, "roles.error.agentMode", rc.Name, *fa.Mode))
		}
		rc.Mode = mode
		mask.mode = true
	}
	if fa.System != nil {
		rc.SystemPrompt = *fa.System
		mask.system = true
	}
	if fa.Tools != nil {
		if err := applyTools(rc, *fa.Tools, lang); err != nil {
			return err
		}
		// Явный tools в agents.json (без "*") — строгий allowlist: MCP/интеграции
		// не добавляются автоматически; "*" остаётся «все тулы» (ToolsWildcard).
		rc.ToolsStrict = !rc.ToolsWildcard
		mask.tools = true
	}
	if fa.APIKeyEnv != nil {
		rc.APIKeyEnv = strings.TrimSpace(*fa.APIKeyEnv)
		mask.apiKeyEnv = true
	}
	if fa.CanDelegate != nil {
		rc.CanDelegate = *fa.CanDelegate
		mask.canDelegate = true
	}
	if fa.DelegateTo != nil {
		explicit := make([]string, len(*fa.DelegateTo))
		copy(explicit, *fa.DelegateTo)
		rc.DelegateTo = explicit
		mask.delegateTo = true
	}
	steps := fa.MaxSteps
	if steps == nil {
		steps = fa.Steps
	}
	if steps != nil {
		if *steps < 0 {
			return errors.New(i18n.T(lang, "roles.error.maxSteps", rc.Name))
		}
		rc.MaxSteps = *steps
		mask.maxSteps = true
	}
	if fa.MaxCostUSD != nil {
		if *fa.MaxCostUSD < 0 || math.IsNaN(*fa.MaxCostUSD) || math.IsInf(*fa.MaxCostUSD, 0) {
			return errors.New(i18n.T(lang, "roles.error.maxCostUSD", rc.Name))
		}
		rc.MaxCostUSD = *fa.MaxCostUSD
		mask.maxCostUSD = true
	}
	if fa.Hidden != nil {
		rc.Hidden = *fa.Hidden
		mask.hidden = true
	}
	return nil
}

// applyLegacyRole применяет запись legacy roles.json к RoleConfig (model — обычное имя без пресетов).
// mask != nil ограничивает применение полями, которые agents.json явно не задавал.
func applyLegacyRole(rc *RoleConfig, fr fileRole, mask *agentFieldMask, lang string) error {
	set := func(flag bool) bool {
		return mask == nil || !flag
	}
	if fr.Description != nil && set(mask != nil && mask.description) {
		rc.Description = strings.TrimSpace(*fr.Description)
	}
	if fr.Mode != nil && set(mask != nil && mask.mode) {
		mode := strings.ToLower(strings.TrimSpace(*fr.Mode))
		if !ValidMode(mode) {
			return errors.New(i18n.T(lang, "roles.error.agentMode", rc.Name, *fr.Mode))
		}
		rc.Mode = mode
	}
	if fr.Hidden != nil && set(mask != nil && mask.hidden) {
		rc.Hidden = *fr.Hidden
	}
	if fr.Provider != nil && set(mask != nil && mask.provider) {
		rc.Provider = *fr.Provider
		rc.ProviderID = ""
	}
	if fr.Model != nil && set(mask != nil && mask.model) {
		rc.Model = strings.TrimSpace(*fr.Model)
	}
	if fr.BaseURL != nil && set(mask != nil && mask.baseURL) {
		rc.BaseURL = strings.TrimSpace(*fr.BaseURL)
		rc.ProviderID = ""
	}
	if fr.APIKeyEnv != nil && set(mask != nil && mask.apiKeyEnv) {
		rc.APIKeyEnv = strings.TrimSpace(*fr.APIKeyEnv)
	}
	if fr.ReasoningEffort != nil && set(mask != nil && mask.effort) {
		rc.ReasoningEffort = *fr.ReasoningEffort
	}
	if fr.LLMTimeout != nil {
		if *fr.LLMTimeout <= 0 {
			return errors.New(i18n.T(lang, "roles.error.llmTimeout", rc.Name))
		}
		rc.LLMTimeout = *fr.LLMTimeout
	}
	if fr.SystemPrompt != nil && set(mask != nil && mask.system) {
		rc.SystemPrompt = *fr.SystemPrompt
	}
	if fr.Tools != nil && set(mask != nil && mask.tools) {
		if err := applyTools(rc, *fr.Tools, lang); err != nil {
			return err
		}
	}
	if fr.CanDelegate != nil && set(mask != nil && mask.canDelegate) {
		rc.CanDelegate = *fr.CanDelegate
	}
	if fr.DelegateTo != nil && set(mask != nil && mask.delegateTo) {
		// Явный список (в т.ч. пустой []) сохраняем как есть: [] = «никому нельзя».
		explicit := make([]string, len(*fr.DelegateTo))
		copy(explicit, *fr.DelegateTo)
		rc.DelegateTo = explicit
	}
	if fr.MaxSteps != nil && set(mask != nil && mask.maxSteps) {
		if *fr.MaxSteps < 0 {
			return errors.New(i18n.T(lang, "roles.error.maxSteps", rc.Name))
		}
		rc.MaxSteps = *fr.MaxSteps
	}
	return nil
}

func removeOrder(order []string, name string) []string {
	out := order[:0]
	for _, item := range order {
		if item != name {
			out = append(out, item)
		}
	}
	return out
}

func copyStrings(list []string) []string {
	if list == nil {
		return nil
	}
	return append([]string(nil), list...)
}

// buildConfig собирает итоговую конфигурацию.
// Приоритет полей: env-переопределения роли > agents.json > legacy roles.json > встроенные дефолты.
// Набор агентов:
//   - agents.json есть: встроенные агенты + агенты из agents.json; disabled: true удаляет агента
//     (встроенного или кастомного) из конфигурации; legacy roles.json может переопределять поля
//     только уже существующих (встроенных) агентов и не добавляет новых;
//   - agents.json нет: прежняя семантика roles.json (включая replace_defaults: true).
func buildConfig(cfg *config.Config, env map[string]string, raw *fileConfig, rawAgents *agentsFileConfig, available map[string]bool, hasFile bool, presets []providers.Provider) (*Config, error) {
	lang := i18n.FromEnv(env)
	hasAgents := rawAgents != nil
	hasRoles := raw != nil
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
		Primary:            string(config.RoleOrchestratorSmart),
		MaxDelegationDepth: 1,
		Roles:              map[string]*RoleConfig{},
	}
	replace := false
	if !hasAgents && hasRoles {
		replace = raw.ReplaceDefaults
		if replace && (raw.Primary == nil || strings.TrimSpace(*raw.Primary) == "") {
			return nil, errors.New(i18n.T(lang, "roles.error.replacePrimary"))
		}
	}
	if hasRoles {
		if raw.MaxDelegationDepth != nil {
			if *raw.MaxDelegationDepth < 0 {
				return nil, errors.New(i18n.T(lang, "roles.error.maxDepth"))
			}
			out.MaxDelegationDepth = *raw.MaxDelegationDepth
		}
		if raw.Primary != nil && strings.TrimSpace(*raw.Primary) != "" {
			out.Primary = strings.TrimSpace(*raw.Primary)
		}
	}

	order := []string{}
	addBuiltin := func(name string) {
		def := defs[name]
		description := def.description
		if lang == i18n.LangRU {
			description = def.descriptionRU
		}
		mode := def.mode
		if mode == "" {
			mode = ModePrimary
		}
		out.Roles[name] = &RoleConfig{
			Name:        name,
			Description: description,
			Mode:        mode,
			Tools:       append([]string(nil), def.tools...),
			CanDelegate: def.canDelegate,
			DelegateTo:  copyStrings(def.delegateTo),
			MaxSteps:    cfg.MaxSteps,
			LLMTimeout:  defaultLLMTimeout,
			Builtin:     true,
		}
		order = append(order, name)
	}
	if !replace {
		for _, name := range builtinOrder {
			addBuiltin(name)
		}
	}

	// agents.json: набор агентов (встроенные + файл, disabled удаляет). Явно заданные поля
	// запоминаются в mask — они имеют приоритет над legacy roles.json.
	disabled := map[string]bool{}
	masks := map[string]*agentFieldMask{}
	// explicitDelegateTo: delegate_to задан пользователем явно (agents.json/roles.json).
	// Дефолтный список (встроенный или собранный из subagent-ролей) фильтруется от
	// disabled-целей; явный delegate_to на disabled роль остаётся ошибкой валидации.
	explicitDelegateTo := map[string]bool{}
	if hasAgents {
		names := make([]string, 0, len(rawAgents.Agents))
		for name := range rawAgents.Agents {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			if strings.TrimSpace(name) == "" || strings.ContainsAny(name, " \t\r\n/\\") {
				return nil, errors.New(i18n.T(lang, "roles.error.agentName", name))
			}
			fa := rawAgents.Agents[name]
			if fa.Disabled != nil && *fa.Disabled {
				disabled[name] = true
				if _, exists := out.Roles[name]; exists {
					delete(out.Roles, name)
					order = removeOrder(order, name)
				}
				continue
			}
			rc, exists := out.Roles[name]
			if !exists {
				if fa.System == nil || strings.TrimSpace(*fa.System) == "" {
					return nil, errors.New(i18n.T(lang, "roles.error.agentSystem", name))
				}
				if fa.Tools == nil {
					return nil, errors.New(i18n.T(lang, "roles.error.agentTools", name))
				}
				rc = &RoleConfig{Name: name, Mode: ModePrimary, MaxSteps: cfg.MaxSteps, LLMTimeout: defaultLLMTimeout}
				out.Roles[name] = rc
				order = append(order, name)
			}
			mask := &agentFieldMask{}
			if fa.DelegateTo != nil {
				explicitDelegateTo[name] = true
			}
			if err := applyFileAgent(rc, fa, presets, lang, mask); err != nil {
				return nil, err
			}
			masks[name] = mask
			rc.Builtin = defs[name].name == name
		}
	}

	// legacy roles.json: per-field precedence env > agents.json > roles.json > builtin.
	// При наличии agents.json roles.json применяется последним только к существующим агентам
	// и только к полям, которые agents.json явно не задавал (новые имена игнорируются).
	if hasRoles {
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
			if hasAgents {
				if disabled[name] {
					continue
				}
				rc, exists := out.Roles[name]
				if !exists {
					continue
				}
				if fr.DelegateTo != nil && (masks[name] == nil || !masks[name].delegateTo) {
					explicitDelegateTo[name] = true
				}
				if err := applyLegacyRole(rc, fr, masks[name], lang); err != nil {
					return nil, err
				}
				continue
			}
			rc, exists := out.Roles[name]
			if !exists {
				if fr.SystemPrompt == nil || strings.TrimSpace(*fr.SystemPrompt) == "" {
					return nil, errors.New(i18n.T(lang, "roles.error.newSystemPrompt", name))
				}
				if fr.Tools == nil {
					return nil, errors.New(i18n.T(lang, "roles.error.newTools", name))
				}
				rc = &RoleConfig{Name: name, Mode: ModePrimary, MaxSteps: cfg.MaxSteps, LLMTimeout: defaultLLMTimeout}
				out.Roles[name] = rc
				order = append(order, name)
			}
			if fr.DelegateTo != nil {
				explicitDelegateTo[name] = true
			}
			if err := applyLegacyRole(rc, fr, nil, lang); err != nil {
				return nil, err
			}
		}
	}

	defaultFromAgents := false
	if hasAgents && rawAgents.DefaultAgent != nil && strings.TrimSpace(*rawAgents.DefaultAgent) != "" {
		out.Primary = strings.TrimSpace(*rawAgents.DefaultAgent)
		defaultFromAgents = true
	}

	// delegate_to по умолчанию: только для can_delegate — все остальные агенты с mode subagent|all.
	for _, name := range order {
		rc := out.Roles[name]
		if rc.DelegateTo != nil {
			continue
		}
		if !rc.CanDelegate {
			rc.DelegateTo = []string{}
			continue
		}
		targets := make([]string, 0, len(order))
		for _, other := range order {
			if other == name {
				continue
			}
			orc := out.Roles[other]
			if orc != nil && !orc.Hidden && (orc.Mode == ModeSubagent || orc.Mode == ModeAll) {
				targets = append(targets, other)
			}
		}
		rc.DelegateTo = targets
	}

	// Унаследованный дефолтный delegate_to не должен ломать загрузку при disabled-цели.
	for _, name := range order {
		if explicitDelegateTo[name] {
			continue
		}
		rc := out.Roles[name]
		if len(rc.DelegateTo) == 0 {
			continue
		}
		kept := make([]string, 0, len(rc.DelegateTo))
		for _, target := range rc.DelegateTo {
			if disabled[target] {
				continue
			}
			kept = append(kept, target)
		}
		rc.DelegateTo = kept
	}

	for _, name := range order {
		rc := out.Roles[name]
		for _, target := range rc.DelegateTo {
			targetCfg, ok := out.Roles[target]
			if !ok {
				if disabled[target] {
					return nil, errors.New(i18n.T(lang, "roles.error.delegateToDisabled", name, target))
				}
				return nil, errors.New(i18n.T(lang, "roles.error.unknownDelegateTo", name, target))
			}
			if targetCfg.Mode != ModeSubagent && targetCfg.Mode != ModeAll {
				return nil, errors.New(i18n.T(lang, "roles.error.delegateToMode", name, target, targetCfg.Mode))
			}
		}
	}

	primaryCfg, ok := out.Roles[out.Primary]
	if !ok {
		if defaultFromAgents && disabled[out.Primary] {
			return nil, errors.New(i18n.T(lang, "roles.error.defaultAgentDisabled", out.Primary))
		}
		return nil, errors.New(i18n.T(lang, "roles.error.primaryNotFound", out.Primary, strings.Join(order, ", ")))
	}
	if primaryCfg.Hidden {
		if defaultFromAgents {
			return nil, errors.New(i18n.T(lang, "roles.error.defaultAgentHidden", out.Primary))
		}
		return nil, errors.New(i18n.T(lang, "roles.error.primaryHidden", out.Primary))
	}
	if primaryCfg.Mode != ModePrimary && primaryCfg.Mode != ModeAll {
		if defaultFromAgents {
			return nil, errors.New(i18n.T(lang, "roles.error.defaultAgentMode", out.Primary, primaryCfg.Mode))
		}
		return nil, errors.New(i18n.T(lang, "roles.error.primaryMode", out.Primary, primaryCfg.Mode))
	}

	if hasFile {
		for _, name := range order {
			rc := out.Roles[name]
			if rc.ToolsWildcard {
				continue
			}
			for _, toolName := range rc.Tools {
				// MCP-серверы и плагины опциональны (mcp.json/плагин может отсутствовать
				// или быть недоступен): отсутствующий mcp_*/plugin_*-тул просто не попадёт
				// в ToolsForRole.
				if strings.HasPrefix(toolName, "mcp_") || strings.HasPrefix(toolName, "plugin_") {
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
		// MaxSteps уже инициализирован cfg.MaxSteps (наследование глобального ARES_MAX_STEPS)
		// и мог быть явно переопределён файлом, в т.ч. 0 = без ограничения.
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

// resolveRole применяет приоритет: env-переопределения роли > конфиг (agents.json/roles.json) > глобальные env > дефолты провайдера.
func resolveRole(cfg *config.Config, env map[string]string, rc *RoleConfig, lang string) error {
	// provider
	envProvider := strings.ToLower(strings.TrimSpace(roleEnvLookup(env, rc.Name, "PROVIDER")))
	provider := envProvider
	if provider == "" {
		provider = strings.ToLower(strings.TrimSpace(rc.Provider))
	} else {
		// Явный ARES_<ROLE>_PROVIDER (API-тип) перекрывает ProviderID из agents.json/models.json.
		rc.ProviderID = ""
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

	// llm timeout (секунды): role env > файл > global env/cfg > 120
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

	// api key: api_key_env → ARES_<ROLE>_API_KEY → глобальный APIKey (cfg)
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
	if apiKey != "" {
		security.RegisterSecret(apiKey)
	}
	return nil
}
