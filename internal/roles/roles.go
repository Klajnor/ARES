// Package roles — конфигурируемые роли агента ARES: встроенные дефолты, загрузка roles.json,
// слияние с дефолтами, валидация тулов/делегирования, выбор модели/endpoint/ключа по роли.
package roles

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"ares/internal/config"
	"ares/internal/tools"
)

// DelegateToolName — зарезервированное имя инструмента делегирования.
const DelegateToolName = "delegate"

// WildcardTools — "*" в списке tools: все зарегистрированные тулы, кроме delegate.
const WildcardTools = "*"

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
	"shell_exec":        true,
	"knowledge_write":   true,
	"knowledge_read":    true,
	"knowledge_search":  true,
	"knowledge_list":    true,
	"integrations_list": true,
	"delegate":          true,
}

// RoleConfig — итоговая конфигурация роли (после слияния файла, env и дефолтов).
type RoleConfig struct {
	Name          string
	Description   string
	Model         string
	BaseURL       string
	APIKey        string
	APIKeyEnv     string // имя env-переменной с ключом из roles.json (если задано)
	SystemPrompt  string // пользовательский промпт; "" = встроенный дефолт
	Tools         []string
	ToolsWildcard bool
	CanDelegate   bool
	DelegateTo    []string
	MaxSteps      int
	Builtin       bool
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

var readTools = []string{"self_list", "self_read", "self_log", "self_diff", "self_checks", "self_branch", "shell_exec", "integrations_list"}
var knowReadTools = []string{"knowledge_read", "knowledge_search", "knowledge_list"}
var pushTools = []string{"self_push", "self_merge"}

func concat(parts ...[]string) []string {
	out := []string{}
	for _, part := range parts {
		out = append(out, part...)
	}
	return out
}

var (
	workerTools       = concat(readTools, knowReadTools, pushTools, []string{"self_write", "self_commit", "self_reset", "knowledge_write"})
	reviewerTools     = concat(readTools, knowReadTools)
	orchestratorTools = concat(readTools, knowReadTools, pushTools, []string{"knowledge_write"})
)

type builtinDef struct {
	name        string
	description string
	tools       []string
	canDelegate bool
	delegateTo  []string
	prompt      func(c *Config, role, rootDir, knowledgeDir, repoInfo string) string
}

var builtinOrder = []string{"orchestrator", "worker", "reviewer", "worker-very-smart"}

func builtinDefs() map[string]builtinDef {
	return map[string]builtinDef{
		"orchestrator": {
			name:        "orchestrator",
			description: "Главный агент: планирует и координирует работу, не редактирует файлы",
			tools:       orchestratorTools,
			canDelegate: true,
			delegateTo:  []string{"worker", "reviewer", "worker-very-smart"},
			prompt:      orchestratorPrompt,
		},
		"worker": {
			name:        "worker",
			description: "Исполнитель: реализует порученную задачу и запускает проверки",
			tools:       workerTools,
			prompt:      workerPrompt,
		},
		"reviewer": {
			name:        "reviewer",
			description: "Критик: проверяет изменения, не меняя репозиторий",
			tools:       reviewerTools,
			prompt:      reviewerPrompt,
		},
		"worker-very-smart": {
			name:        "worker-very-smart",
			description: "Усиленный исполнитель для задач, не прошедших приёмку после worker",
			tools:       workerTools,
			prompt:      verySmartPrompt,
		},
	}
}

// ---------- загрузка roles.json ----------

type fileRole struct {
	Description  *string   `json:"description"`
	Model        *string   `json:"model"`
	BaseURL      *string   `json:"base_url"`
	APIKeyEnv    *string   `json:"api_key_env"`
	SystemPrompt *string   `json:"system_prompt"`
	Tools        *[]string `json:"tools"`
	CanDelegate  *bool     `json:"can_delegate"`
	DelegateTo   *[]string `json:"delegate_to"`
	MaxSteps     *int      `json:"max_steps"`
}

type fileConfig struct {
	Primary            *string             `json:"primary"`
	MaxDelegationDepth *int                `json:"max_delegation_depth"`
	ReplaceDefaults    bool                `json:"replace_defaults"`
	Roles              map[string]fileRole `json:"roles"`
}

// findRolesFile ищет файл ролей: ARES_ROLES_FILE (обязан существовать) → <root>/roles.json
// → <dataDir>/roles.json. Возвращает "" если файла нет.
func findRolesFile(cfg *config.Config, rootDir string, env map[string]string) (string, error) {
	if raw := strings.TrimSpace(env["ARES_ROLES_FILE"]); raw != "" {
		info, err := os.Stat(raw)
		if err != nil || info.IsDir() {
			return "", fmt.Errorf("roles: ARES_ROLES_FILE=%q: файл не найден или недоступен", raw)
		}
		return raw, nil
	}
	candidates := []string{}
	if strings.TrimSpace(rootDir) != "" {
		candidates = append(candidates, filepath.Join(rootDir, "roles.json"))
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
// availableTools — имена всех зарегистрированных тулов (встроенные + интеграционные) для валидации tools.
func Load(cfg *config.Config, rootDir string, env map[string]string, availableTools []string) (*Config, error) {
	if cfg == nil {
		return nil, errors.New("roles: не передан конфиг")
	}
	if env == nil {
		env = map[string]string{}
	}
	path, err := findRolesFile(cfg, rootDir, env)
	if err != nil {
		return nil, err
	}
	var raw *fileConfig
	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("roles: не удалось прочитать %s: %w", path, err)
		}
		var parsed fileConfig
		if err := json.Unmarshal(data, &parsed); err != nil {
			return nil, fmt.Errorf("roles: некорректный JSON в %s: %w", path, err)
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
				return nil, errors.New("roles: max_delegation_depth не может быть отрицательным")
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
			out.Roles[name] = &RoleConfig{
				Name:        name,
				Description: def.description,
				Tools:       append([]string(nil), def.tools...),
				CanDelegate: def.canDelegate,
				DelegateTo:  append([]string(nil), def.delegateTo...),
				MaxSteps:    cfg.MaxSteps,
				Builtin:     true,
			}
			order = append(order, name)
		}
	} else {
		if raw == nil || raw.Primary == nil || strings.TrimSpace(*raw.Primary) == "" {
			return nil, errors.New("roles: при replace_defaults: true необходимо указать primary")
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
				return nil, fmt.Errorf("roles: некорректное имя роли %q", name)
			}
			fr := raw.Roles[name]
			rc, exists := out.Roles[name]
			if !exists {
				if fr.SystemPrompt == nil || strings.TrimSpace(*fr.SystemPrompt) == "" {
					return nil, fmt.Errorf("roles: новая роль %q: требуется system_prompt", name)
				}
				if fr.Tools == nil {
					return nil, fmt.Errorf("roles: новая роль %q: требуется tools (список имён тулов или [\"*\"])", name)
				}
				rc = &RoleConfig{Name: name, MaxSteps: cfg.MaxSteps}
				out.Roles[name] = rc
				order = append(order, name)
			}
			if fr.Description != nil {
				rc.Description = strings.TrimSpace(*fr.Description)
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
						return nil, fmt.Errorf("roles: роль %q: %q не указывается в tools (управляется полем can_delegate)", name, DelegateToolName)
					case strings.TrimSpace(toolName) == "":
						return nil, fmt.Errorf("roles: роль %q: пустое имя тула в tools", name)
					}
				}
				rc.Tools = list
				rc.ToolsWildcard = wildcard
			}
			if fr.CanDelegate != nil {
				rc.CanDelegate = *fr.CanDelegate
			}
			if fr.DelegateTo != nil {
				rc.DelegateTo = append([]string(nil), (*fr.DelegateTo)...)
			} else if !rc.Builtin {
				rc.DelegateTo = nil // новая роль без delegate_to → дефолт «все остальные роли» ниже
			}
			if fr.MaxSteps != nil {
				if *fr.MaxSteps < 1 {
					return nil, fmt.Errorf("roles: роль %q: max_steps должен быть > 0", name)
				}
				rc.MaxSteps = *fr.MaxSteps
			}
		}
	}

	// delegate_to по умолчанию для новых ролей — все остальные роли.
	for _, name := range order {
		rc := out.Roles[name]
		if rc.DelegateTo == nil {
			targets := make([]string, 0, len(order)-1)
			for _, other := range order {
				if other != name {
					targets = append(targets, other)
				}
			}
			rc.DelegateTo = targets
			continue
		}
		// для встроенного orchestrator без явного delegate_to оставляем его дефолтный список
		if rc.Builtin && len(rc.DelegateTo) == 0 && name == string(config.RoleOrchestrator) {
			rc.DelegateTo = append([]string(nil), defs[name].delegateTo...)
		}
	}

	for _, name := range order {
		rc := out.Roles[name]
		for _, target := range rc.DelegateTo {
			if _, ok := out.Roles[target]; !ok {
				return nil, fmt.Errorf("roles: роль %q: delegate_to указывает на несуществующую роль %q", name, target)
			}
		}
	}

	if _, ok := out.Roles[out.Primary]; !ok {
		return nil, fmt.Errorf("roles: primary роль %q не найдена (доступны: %s)", out.Primary, strings.Join(order, ", "))
	}

	if hasFile {
		for _, name := range order {
			rc := out.Roles[name]
			if rc.ToolsWildcard {
				continue
			}
			for _, toolName := range rc.Tools {
				if !available[toolName] {
					return nil, fmt.Errorf("roles: роль %q: неизвестный тул %q (доступны: %s)", name, toolName, strings.Join(sortedKeys(available), ", "))
				}
			}
		}
	}

	for _, name := range order {
		rc := out.Roles[name]
		resolveModel(cfg, env, rc)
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

// resolveModel применяет приоритет: env-переопределения роли > файл ролей > встроенные дефолты > глобальные.
func resolveModel(cfg *config.Config, env map[string]string, rc *RoleConfig) {
	builtin, isBuiltin := cfg.Roles[config.RoleName(rc.Name)]

	model := roleEnvLookup(env, rc.Name, "MODEL")
	if model == "" {
		model = rc.Model
	}
	if model == "" && isBuiltin {
		model = builtin.Model
	}
	if model == "" {
		model = cfg.Model
	}
	rc.Model = model

	baseURL := roleEnvLookup(env, rc.Name, "BASE_URL")
	if baseURL == "" {
		baseURL = rc.BaseURL
	}
	if baseURL == "" && isBuiltin {
		baseURL = builtin.BaseURL
	}
	if baseURL == "" {
		baseURL = cfg.BaseURL
	}
	rc.BaseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")

	apiKey := ""
	if rc.APIKeyEnv != "" {
		apiKey = strings.TrimSpace(env[rc.APIKeyEnv])
	}
	if apiKey == "" {
		apiKey = roleEnvLookup(env, rc.Name, "API_KEY")
	}
	if apiKey == "" && isBuiltin {
		apiKey = builtin.APIKey
	}
	if apiKey == "" {
		apiKey = cfg.APIKey
	}
	rc.APIKey = apiKey
}
