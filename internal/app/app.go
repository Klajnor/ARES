// Package app — общая сборка рантайма ARES (конфиг, роли, тулы, хранилище, workspace, задача/сессия)
// для CLI, TUI и веб-интерфейса.
package app

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"ares/integrations"
	"ares/internal/agent"
	"ares/internal/buildinfo"
	"ares/internal/config"
	"ares/internal/i18n"
	"ares/internal/llm"
	"ares/internal/mcp"
	"ares/internal/permissions"
	"ares/internal/plugins"
	"ares/internal/providers"
	"ares/internal/roles"
	"ares/internal/security"
	"ares/internal/selfupdate"
	"ares/internal/settings"
	"ares/internal/storage"
	"ares/internal/tools"
	"ares/internal/tools/builtin"
)

// BuildTools собирает список тулов: встроенные + интеграционные (без дублей, delegate зарезервирован).
func BuildTools() []tools.Tool {
	list := make([]tools.Tool, 0, 24)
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
	// self_config is runtime-bound; New replaces this placeholder with the live runtime closure.
	list = append(list, selfConfigTool(func() *Runtime { return nil }))
	list = append(list, integrations.ListTool())
	seen := map[string]bool{"delegate": true}
	for _, tool := range list {
		seen[tool.Name] = true
	}
	for _, tool := range integrations.Tools() {
		if seen[tool.Name] {
			continue
		}
		seen[tool.Name] = true
		list = append(list, tool)
	}
	return list
}

// SamePath сравнивает пути с учётом регистра на Windows.
func SamePath(a, b string) bool {
	ca, cb := filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}

// envLang выбирает язык локализации: ARES_LANG из переданного env, иначе process env (i18n.Lang).
func envLang(env map[string]string) string {
	if raw := strings.TrimSpace(env["ARES_LANG"]); raw != "" {
		return i18n.Normalize(raw)
	}
	return i18n.Lang()
}

// ResolveWorkspace определяет рабочую папку задания: явный аргумент → ARES_WORKSPACE → cwd.
// Относительный путь нормализуется от cwd; несуществующий/не-каталог — ошибка
// (язык: ARES_LANG из env, иначе process env).
func ResolveWorkspace(flagValue string, env map[string]string) (string, error) {
	return resolveWorkspace(flagValue, env, envLang(env))
}

func resolveWorkspace(flagValue string, env map[string]string, lang string) (string, error) {
	raw := strings.TrimSpace(flagValue)
	if raw == "" {
		raw = strings.TrimSpace(env["ARES_WORKSPACE"])
	}
	if raw == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return "", errors.New(i18n.T(lang, "workspace.error.cwd", err))
		}
		raw = cwd
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		return "", errors.New(i18n.T(lang, "workspace.error.abs", raw, err))
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", errors.New(i18n.T(lang, "workspace.error.notFound", abs, err))
	}
	if !info.IsDir() {
		return "", errors.New(i18n.T(lang, "workspace.error.notDir", abs))
	}
	return abs, nil
}

// ResolveTaskFile находит файл задачи: абсолютный путь или относительный от cwd (затем от workspace).
// lang — язык ошибок (пусто = ARES_LANG процесса).
func ResolveTaskFile(raw, workspace, lang string) (string, error) {
	if strings.TrimSpace(lang) == "" {
		lang = i18n.Lang()
	}
	return resolveTaskFile(raw, workspace, i18n.Normalize(lang))
}

// providerKeyStore — доступ к именованным ключам провайдеров в ares.db.
// База открывается только если файл уже существует (New не создаёт БД настроек).
type providerKeyStore struct {
	db *settings.DB
}

func openProviderKeyStore(settingsDir string) (*providerKeyStore, error) {
	store := &providerKeyStore{}
	if strings.TrimSpace(settingsDir) == "" {
		return store, nil
	}
	path := config.SettingsDBPath(settingsDir)
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return store, nil
		}
		return nil, err
	}
	db, err := settings.Open(path)
	if err != nil {
		return nil, err
	}
	store.db = db
	return store, nil
}

func (s *providerKeyStore) close() {
	if s != nil && s.db != nil {
		_ = s.db.Close()
		s.db = nil
	}
}

func (s *providerKeyStore) active(provider, lang string) (string, bool, error) {
	if s == nil || s.db == nil {
		return "", false, nil
	}
	secret, _, ok, err := s.db.ActiveProviderKeyLang(provider, lang)
	if err != nil {
		return "", false, err
	}
	return secret, ok, nil
}

// providerKeyID возвращает корзину provider_keys для endpoint: ID совпавшего пресета
// (providers.MatchIn) либо "custom" для произвольных/неизвестных URL.
func providerKeyID(list []providers.Provider, api, baseURL string) string {
	if p, ok := providers.MatchIn(list, api, baseURL); ok {
		return p.ID
	}
	return "custom"
}

// rolePreset возвращает провайдера каталога для роли: сначала по ProviderID
// (ID пресета/models.json), иначе по endpoint (providers.MatchIn).
func rolePreset(list []providers.Provider, rc *roles.RoleConfig) (providers.Provider, bool) {
	if rc == nil {
		return providers.Provider{}, false
	}
	if id := strings.TrimSpace(rc.ProviderID); id != "" {
		for _, p := range list {
			if strings.EqualFold(p.ID, id) {
				return p, true
			}
		}
	}
	return providers.MatchIn(list, rc.Provider, rc.BaseURL)
}

// roleKeyBucket возвращает корзину provider_keys для роли: канонический ID провайдера
// по ProviderID (если найден в каталоге), иначе MatchIn по (api, baseURL) или "custom".
func roleKeyBucket(list []providers.Provider, rc *roles.RoleConfig) string {
	if p, ok := rolePreset(list, rc); ok {
		return p.ID
	}
	return "custom"
}

// HasProviderAPIKey сообщает, есть ли действующий API-ключ для cfg: явный cfg.APIKey,
// сохранённый ключ провайдера в ares.db (файл только читается, не создаётся) или
// непустая env-переменная KeyEnv/KeyEnvs совпавшего пресета.
func HasProviderAPIKey(cfg *config.Config, env map[string]string, settingsDir string) bool {
	if cfg == nil {
		return false
	}
	if strings.TrimSpace(cfg.APIKey) != "" {
		return true
	}
	if env == nil {
		env = config.OSEnv()
	}
	list, err := providers.Load(settingsDir)
	if err != nil {
		list = providers.Presets()
	}
	id := providerKeyID(list, cfg.Provider, cfg.BaseURL)
	store, err := openProviderKeyStore(settingsDir)
	if err == nil {
		if store.db != nil {
			if has, err := store.db.HasProviderKeys(id); err == nil && has {
				store.close()
				return true
			}
		}
		store.close()
	}
	if p, ok := providers.MatchIn(list, cfg.Provider, cfg.BaseURL); ok {
		for _, name := range p.KeyEnvList() {
			if strings.TrimSpace(env[name]) != "" {
				return true
			}
		}
	}
	return false
}

// providerKeyResolver разрешает API-ключи: явный env-ключ > сохранённый именованный ключ
// провайдера (совпавший пресет или "custom") > env-переменная KeyEnv/KeyEnvs совпавшего пресета.
type providerKeyResolver struct {
	list           []providers.Provider
	store          *providerKeyStore
	cfgExplicitKey bool
}

func newProviderKeyResolver(settingsDir string) (*providerKeyResolver, error) {
	list, err := providers.Load(settingsDir)
	if err != nil {
		list = providers.Presets()
	}
	store, err := openProviderKeyStore(settingsDir)
	if err != nil {
		return nil, err
	}
	return &providerKeyResolver{list: list, store: store}, nil
}

func (pr *providerKeyResolver) close() { pr.store.close() }

func (pr *providerKeyResolver) applyConfigKey(cfg *config.Config, env map[string]string) error {
	if cfg == nil {
		return nil
	}
	if strings.TrimSpace(cfg.APIKey) != "" {
		pr.cfgExplicitKey = true
		return nil
	}
	id := providerKeyID(pr.list, cfg.Provider, cfg.BaseURL)
	secret, found, err := pr.store.active(id, i18n.FromEnv(env))
	if err != nil {
		return err
	}
	if found && strings.TrimSpace(secret) != "" {
		cfg.APIKey = secret
		security.RegisterSecret(secret)
		return nil
	}
	if p, ok := providers.MatchIn(pr.list, cfg.Provider, cfg.BaseURL); ok {
		for _, name := range p.KeyEnvList() {
			if key := strings.TrimSpace(env[name]); key != "" {
				cfg.APIKey = key
				security.RegisterSecret(key)
				break
			}
		}
	}
	return nil
}

func normalizeEndpointURL(raw string) string {
	return strings.TrimRight(strings.ToLower(strings.TrimSpace(raw)), "/")
}

func sameProviderEndpoint(rc *roles.RoleConfig, cfg *config.Config) bool {
	return strings.EqualFold(strings.TrimSpace(rc.Provider), strings.TrimSpace(cfg.Provider)) &&
		normalizeEndpointURL(rc.BaseURL) == normalizeEndpointURL(cfg.BaseURL)
}

func roleHasExplicitKeyEnv(env map[string]string, role string, rc *roles.RoleConfig) bool {
	if rc.APIKeyEnv != "" && strings.TrimSpace(env[rc.APIKeyEnv]) != "" {
		return true
	}
	prefixes := []string{config.RoleEnvPrefix(config.RoleName(role))}
	if generic := config.GenericEnvPrefix(role); generic != prefixes[0] {
		prefixes = append(prefixes, generic)
	}
	for _, prefix := range prefixes {
		if strings.TrimSpace(env["ARES_"+prefix+"_API_KEY"]) != "" {
			return true
		}
	}
	return false
}

func (pr *providerKeyResolver) applyRoleKeys(cfg *config.Config, rolesCfg *roles.Config, env map[string]string) error {
	if rolesCfg == nil {
		return nil
	}
	for _, name := range rolesCfg.Order {
		rc := rolesCfg.Role(name)
		if rc == nil {
			continue
		}
		if err := pr.resolveRoleKey(rc, name, cfg, env); err != nil {
			return err
		}
	}
	return nil
}

// resolveRoleKey разрешает API-ключ одной роли в rc.APIKey. Приоритет: явный ключ роли
// (api_key_env/ARES_<ROLE>_API_KEY — уже применён roles.Load) и ключ того же endpoint,
// что глобальный конфиг > явный глобальный env-ключ > активный сохранённый ключ корзины
// roleKeyBucket > KeyEnvList() провайдера роли > "" (чужой сохранённый ключ другого
// провайдера/endpoint не наследуется).
func (pr *providerKeyResolver) resolveRoleKey(rc *roles.RoleConfig, role string, cfg *config.Config, env map[string]string) error {
	return pr.resolveRoleKeyOpts(rc, role, cfg, env, true)
}

// resolveRoleKeyOpts — тело resolveRoleKey; useRoleKeyEnv=false игнорирует ролевые
// привязки ключа (api_key_env и ARES_<ROLE>_API_KEY) и используется для fallback-
// кандидата на другом провайдере/endpoint (ключ роли принадлежит её основному серверу).
func (pr *providerKeyResolver) resolveRoleKeyOpts(rc *roles.RoleConfig, role string, cfg *config.Config, env map[string]string, useRoleKeyEnv bool) error {
	if rc == nil || (useRoleKeyEnv && roleHasExplicitKeyEnv(env, role, rc)) {
		return nil
	}
	if sameProviderEndpoint(rc, cfg) {
		rc.APIKey = cfg.APIKey // роль наследует разрешённый ключ глобального провайдера
		return nil
	}
	if pr.cfgExplicitKey {
		// Явный глобальный env-ключ важнее сохранённого ключа другого провайдера.
		rc.APIKey = cfg.APIKey
		return nil
	}
	lang := i18n.FromEnv(env)
	id := roleKeyBucket(pr.list, rc)
	secret, found, err := pr.store.active(id, lang)
	if err != nil {
		return err
	}
	if found && strings.TrimSpace(secret) != "" {
		rc.APIKey = secret
		security.RegisterSecret(secret)
		return nil
	}
	if p, ok := rolePreset(pr.list, rc); ok {
		for _, envName := range p.KeyEnvList() {
			if key := strings.TrimSpace(env[envName]); key != "" {
				rc.APIKey = key
				security.RegisterSecret(key)
				return nil
			}
		}
	}
	// Своего ключа (БД/KeyEnv) нет — чужой сохранённый ключ глобального провайдера не подставляем.
	rc.APIKey = ""
	return nil
}

func resolveTaskFile(raw, workspace, lang string) (string, error) {
	candidates := []string{}
	if filepath.IsAbs(raw) {
		candidates = append(candidates, raw)
	} else {
		if abs, err := filepath.Abs(raw); err == nil {
			candidates = append(candidates, abs)
		}
		if workspace != "" {
			candidates = append(candidates, filepath.Join(workspace, raw))
		}
	}
	for _, candidate := range candidates {
		info, err := os.Stat(candidate)
		if err != nil {
			continue
		}
		if info.IsDir() {
			return "", errors.New(i18n.T(lang, "taskfile.error.dir", raw))
		}
		return filepath.Clean(candidate), nil
	}
	return "", errors.New(i18n.T(lang, "taskfile.error.notFound", raw))
}

// Options — параметры сборки рантайма.
type Options struct {
	RootDir   string
	Workspace string
	Projects  []string
	// Env — окружение для конфига/ролей; nil = config.OSEnv().
	Env map[string]string
	// LLMFactory — переопределение LLM по ролям (тесты).
	LLMFactory func(role agent.RoleName, model string) agent.LlmLike
	// HTTPClient — инъекция http-клиента для LLM (тесты).
	HTTPClient *http.Client
	// SettingsDir — каталог настроек (обычно ~/.ares); пусто = config.SettingsDir(rootDir, env).
	SettingsDir string
	// Tools — ограничение набора инструментов primary-роли (CLI --tools); пусто = без ограничений.
	Tools []string
	// ScopedModels — ограничение списка моделей (CLI --models); пусто = ARES_SCOPED_MODELS из env.
	ScopedModels []string
	// SessionsDir — отдельный каталог сессий (CLI --session-dir); пусто = <dataDir>/sessions.
	SessionsDir string
	// DisableMCP отключает подключение MCP-серверов из mcp.json при создании Runtime:
	// не запускает MCP-процессы, оставляет Runtime.MCP == nil и не добавляет mcp_* в Tools.
	// По умолчанию false — прежнее поведение; используется изолированными прогонами ares eval.
	DisableMCP bool
	// DisablePlugins отключает обнаружение и запуск плагинов из <settingsDir>/plugins:
	// Runtime.Plugins остаётся nil, plugin_* не добавляются в Tools, предупреждения
	// плагинов не собираются. По умолчанию false; используется изолированными прогонами ares eval.
	DisablePlugins bool
}

// Runtime — собранное ядро для интерфейсов (CLI/TUI/web).
type Runtime struct {
	RootDir     string
	SettingsDir string
	Config      config.Config
	Env         map[string]string
	Roles       *roles.Config
	Storage     *storage.Store
	Tools       []tools.Tool
	Workspace   string
	ProjectList []storage.Project
	Tctx        tools.ToolContext
	Primary     string
	MCP         *mcp.Manager
	Plugins     *plugins.Manager
	Warnings    []string
	// ToolFilter — нормализованный --tools (применяется к primary-роли и после PersistSettings).
	ToolFilter []string
	// ScopedModelsOverride — нормализованный --models (перекрывает ARES_SCOPED_MODELS и после PersistSettings).
	ScopedModelsOverride []string

	llmFactory     func(role agent.RoleName, model string) agent.LlmLike
	httpClient     *http.Client
	extraPrompts   []string
	selfConfigHook func(stage string) error

	// Кэш UI-скрытых моделей (settings "ui_hidden_models"): "providerID/modelID".
	hiddenMu     sync.Mutex
	hiddenLoaded bool
	hiddenModels map[string]bool

	// Политика разрешений инструментов (settings "permissions_policy"): общий Manager
	// для всех AgentSystem рантайма; гранты сессий живут только в памяти.
	permMu     sync.Mutex
	permLoaded bool
	permMgr    *permissions.Manager

	// bgShells — общий менеджер фоновых shell-процессов (shell_exec background:true /
	// shell_process); закрывается в Close (идемпотентный CloseAll убивает живые процессы).
	bgShells *selfupdate.BgManager

	// settingsMu защищает поля настроек, которые меняют PersistSettings/RefreshProviderKeys/
	// self_config apply (Env, Config, Roles, Primary). Захватывается только на короткие
	// in-memory чтения/копии/присваивания; внутри лока нельзя вызывать методы Runtime,
	// которые сами берут settingsMu (runtimeEnv/SnapshotSettings/RefreshProviderKeys/...).
	// Порядок с web: web.settingsMu → r.settingsMu (внутри SnapshotSettings); обратного пути нет.
	settingsMu sync.Mutex
}

// Close закрывает MCP-подключения и плагины рантайма; безопасно вызывать повторно и на nil.
func (r *Runtime) Close() {
	if r == nil {
		return
	}
	if r.MCP != nil {
		_ = r.MCP.Close()
		r.MCP = nil
	}
	if r.Plugins != nil {
		_ = r.Plugins.Close()
		r.Plugins = nil
	}
	if r.bgShells != nil {
		r.bgShells.CloseAll()
	}
}

// New собирает рантайм: конфиг, роли, тулы, хранилище, проекты/workspace.
// Настройки должны быть уже загружены вызывающим из каталога настроек (config.LoadSettings); мастер настройки запускают интерфейсы.
func New(opts Options) (*Runtime, error) {
	env := opts.Env
	if env == nil {
		env = config.OSEnv()
	}
	rootDir := strings.TrimSpace(opts.RootDir)
	if rootDir == "" {
		rootDir = config.ResolveRootDir(env)
	}
	settingsDir := strings.TrimSpace(opts.SettingsDir)
	if settingsDir == "" {
		settingsDir = config.SettingsDir(rootDir, env)
	}
	cfg := config.LoadConfig(env, settingsDir)
	keyResolver, err := newProviderKeyResolver(settingsDir)
	if err != nil {
		return nil, err
	}
	defer keyResolver.close()
	if err := keyResolver.applyConfigKey(&cfg, env); err != nil {
		return nil, err
	}
	var scopedOverride []string
	if len(opts.ScopedModels) > 0 {
		scopedOverride = config.ParseScopedModels(strings.Join(opts.ScopedModels, ","))
		if len(scopedOverride) > 0 {
			cfg.ScopedModels = scopedOverride
		}
	}
	lang := cfg.Lang
	if strings.TrimSpace(lang) == "" {
		lang = i18n.Lang()
	}
	toolList := BuildTools()
	var rt *Runtime
	for i := range toolList {
		if toolList[i].Name == "self_config" {
			toolList[i] = selfConfigTool(func() *Runtime { return rt })
			break
		}
	}
	var mcpMgr *mcp.Manager
	var warnings []string
	// При Options.DisableMCP MCP-серверы из mcp.json не запускаются и не подключаются:
	// mcpMgr остаётся nil, mcp_* не попадают в toolList, warnings без MCP-записей.
	if !opts.DisableMCP {
		mgr, mcpWarnings, mcpErr := mcp.ConnectAll(context.Background(), settingsDir, buildinfo.Version)
		if mcpErr != nil {
			warnings = append(warnings, i18n.T(lang, "mcp.warn.config", security.Redact(security.MaskURLs(mcpErr.Error()))))
		} else if mgr != nil {
			mcpMgr = mgr
			for _, w := range mcpWarnings {
				warnings = append(warnings, i18n.T(lang, "mcp.warn.server", security.Redact(security.MaskURLs(w))))
			}
			toolList = append(toolList, mgr.Tools()...)
		}
	}
	// При Options.DisablePlugins плагины из <settingsDir>/plugins не обнаруживаются и не
	// запускаются: pluginMgr остаётся nil, plugin_* не попадают в toolList, warnings без них.
	var pluginMgr *plugins.Manager
	var pluginPrompts []string
	if !opts.DisablePlugins {
		mgr, pluginWarnings := plugins.ConnectAll(context.Background(), settingsDir, buildinfo.Version)
		pluginMgr = mgr
		for _, w := range pluginWarnings {
			warnings = append(warnings, i18n.T(lang, "plugin.warn.plugin", security.Redact(security.MaskURLSecrets(w))))
		}
		if pm := mgr.Prompts(); len(pm) > 0 {
			pluginPrompts = pm
		}
		toolList = append(toolList, mgr.Tools()...)
	}
	ok := false
	defer func() {
		if !ok {
			if mcpMgr != nil {
				_ = mcpMgr.Close()
			}
			if pluginMgr != nil {
				_ = pluginMgr.Close()
			}
		}
	}()
	rolesCfg, err := roles.Load(&cfg, settingsDir, env, roles.ToolNames(toolList))
	if err != nil {
		return nil, err
	}
	if err := keyResolver.applyRoleKeys(&cfg, rolesCfg, env); err != nil {
		return nil, err
	}
	toolFilter := normalizeToolFilter(opts.Tools)
	if err := applyToolFilter(rolesCfg, toolFilter, roles.ToolNames(toolList), lang); err != nil {
		return nil, err
	}
	sessionsDir := filepath.Join(cfg.DataDir, "sessions")
	var store *storage.Store
	if dir := strings.TrimSpace(opts.SessionsDir); dir != "" {
		abs, err := filepath.Abs(dir)
		if err != nil {
			return nil, err
		}
		sessionsDir = abs
		store = storage.NewWithSessionsDir(cfg.DataDir, abs)
	} else {
		store = storage.New(cfg.DataDir)
	}

	projectList := make([]storage.Project, 0, len(opts.Projects))
	for _, name := range opts.Projects {
		name = strings.TrimSpace(name)
		project, err := store.GetProject(name)
		if err != nil {
			return nil, err
		}
		if project == nil {
			return nil, errors.New(i18n.T(lang, "projects.notFound", name))
		}
		projectList = append(projectList, *project)
	}

	// Workspace: явный --workspace/ARES_WORKSPACE > первая папка первого проекта
	// (явные пути, затем пути привязанных workspace) > cwd.
	workspaceRaw := strings.TrimSpace(opts.Workspace)
	explicitWorkspace := workspaceRaw != ""
	if workspaceRaw == "" {
		workspaceRaw = strings.TrimSpace(env["ARES_WORKSPACE"])
		explicitWorkspace = workspaceRaw != ""
	}
	var firstProjectPath string
	if len(projectList) > 0 {
		paths, perr := store.ProjectPaths(projectList[0])
		if perr != nil {
			return nil, perr
		}
		if len(paths) > 0 {
			firstProjectPath = paths[0]
		}
	}
	var workspace string
	if workspaceRaw != "" {
		ws, err := resolveWorkspace(workspaceRaw, nil, lang)
		if err != nil {
			return nil, err
		}
		workspace = ws
	} else if firstProjectPath != "" {
		ws, err := resolveWorkspace(firstProjectPath, nil, lang)
		if err != nil {
			return nil, err
		}
		workspace = ws
	} else {
		ws, err := resolveWorkspace("", env, lang)
		if err != nil {
			return nil, err
		}
		workspace = ws
	}
	// Если --project не задан, но workspace совпадает с путём зарегистрированного проекта
	// (явным или из привязанного workspace) — привязываем его.
	if len(projectList) == 0 {
		allProjects, err := store.ListProjects()
		if err != nil {
			return nil, err
		}
		for _, project := range allProjects {
			paths, perr := store.ProjectPaths(project)
			if perr != nil {
				return nil, perr
			}
			matched := false
			for _, path := range paths {
				if SamePath(path, workspace) {
					matched = true
					break
				}
			}
			if matched {
				projectList = append(projectList, project)
			}
		}
	}

	bgMgr := selfupdate.NewBgManager(16)
	tctx := tools.ToolContext{
		RootDir:           rootDir,
		DataDir:           cfg.DataDir,
		SessionsDir:       sessionsDir,
		KnowledgeDir:      cfg.KnowledgeDir,
		WorkspaceDir:      workspace,
		WorkspaceExplicit: explicitWorkspace,
		SettingsDir:       settingsDir,
		BgShells:          bgMgr,
	}
	rt = &Runtime{
		RootDir:              rootDir,
		SettingsDir:          settingsDir,
		Config:               cfg,
		Env:                  env,
		Roles:                rolesCfg,
		Storage:              store,
		Tools:                toolList,
		Workspace:            workspace,
		ProjectList:          projectList,
		Tctx:                 tctx,
		Primary:              rolesCfg.Primary,
		MCP:                  mcpMgr,
		Plugins:              pluginMgr,
		bgShells:             bgMgr,
		Warnings:             warnings,
		ToolFilter:           toolFilter,
		ScopedModelsOverride: scopedOverride,
		llmFactory:           opts.LLMFactory,
		httpClient:           opts.HTTPClient,
		extraPrompts:         append(append([]string(nil), integrations.Prompts()...), pluginPrompts...),
	}
	// Загружаем политику разрешений сразу (битый JSON/ошибка чтения → пустая политика,
	// не ломаем старт; LoadPermissionsPolicy вернёт ошибку вызывающему).
	rt.permissionManager()
	ok = true
	return rt, nil
}

// normalizeToolFilter обрезает пробелы и убирает пустые элементы и дубли, сохраняя порядок.
func normalizeToolFilter(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	out := make([]string, 0, len(raw))
	seen := make(map[string]bool, len(raw))
	for _, item := range raw {
		name := strings.TrimSpace(item)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// applyToolFilter ограничивает набор инструментов роли (--tools): только перечисленные
// имена в заданном порядке; delegate доступен, только если указан в списке. Имена mcp_*
// и plugin_* не проверяются (сервер/плагин может быть недоступен).
func applyToolFilterTo(rc *roles.RoleConfig, filter, available []string, lang string) error {
	if len(filter) == 0 || rc == nil {
		return nil
	}
	known := map[string]bool{roles.DelegateToolName: true}
	for _, name := range available {
		known[name] = true
	}
	allowed := make([]string, 0, len(filter))
	delegate := false
	for _, name := range filter {
		if name == roles.DelegateToolName {
			delegate = true
			continue
		}
		if !known[name] && !strings.HasPrefix(name, "mcp_") && !strings.HasPrefix(name, "plugin_") {
			return errors.New(i18n.T(lang, "app.tools.unknown", name))
		}
		allowed = append(allowed, name)
	}
	rc.ToolsWildcard = false
	rc.Tools = allowed
	rc.ToolsRestricted = true
	rc.CanDelegate = delegate
	return nil
}

// applyToolFilter ограничивает набор инструментов primary-роли (--tools).
func applyToolFilter(rolesCfg *roles.Config, filter, available []string, lang string) error {
	if len(filter) == 0 || rolesCfg == nil {
		return nil
	}
	primary := rolesCfg.PrimaryRole()
	if primary == nil {
		return errors.New(i18n.T(lang, "app.tools.unknown", filter[0]))
	}
	return applyToolFilterTo(primary, filter, available, lang)
}

// RestrictRoleTools применяет --tools (r.ToolFilter) к указанной роли — нужно, когда
// сессия выполняется под собственной primary-capable ролью, отличной от rt.Primary.
// Вызывается только на старте до создания AgentSystem/параллельных читателей: мутирует
// r.Roles in-place (под r.settingsMu).
func (r *Runtime) RestrictRoleTools(role string) error {
	if r == nil || len(r.ToolFilter) == 0 {
		return nil
	}
	r.settingsMu.Lock()
	defer r.settingsMu.Unlock()
	if r.Roles == nil {
		return nil
	}
	rc := r.Roles.Role(role)
	if rc == nil {
		return nil
	}
	lang := i18n.Normalize(r.Config.Lang)
	if lang == "" {
		lang = i18n.Lang()
	}
	return applyToolFilterTo(rc, r.ToolFilter, roles.ToolNames(r.Tools), lang)
}

// PersistSettings записывает изменения настроек в SQLite-базу настроек (config.SettingsDBPath(r.SettingsDir))
// одной транзакцией (updates/delete), применяет их к окружению процесса (os.Setenv/os.Unsetenv и r.Env),
// затем перечитывает Config и Roles (roles.json + env) — новые настройки действуют со следующего хода.
// Config/Roles сначала валидируются на объединённом env (процесс env важнее r.Env; r.Env заполняет
// пробелы); БД и env меняются только после успешной валидации, ошибка откатывает env и не оставляет
// частичных изменений.
// runtimeEnv собирает окружение для перезагрузки Config/Roles: process env важнее r.Env,
// r.Env — важнее строк таблицы settings в ares.db (если файл базы есть).
func (r *Runtime) runtimeEnv() map[string]string {
	env := config.OSEnv()
	// Копия r.Env под коротким r.settingsMu: дальше работаем только с локальной map,
	// не удерживая лок во время os.LookupEnv и SQLite I/O ниже.
	for k, v := range r.envCopy() {
		if _, exists := os.LookupEnv(k); !exists {
			env[k] = v
		}
	}
	if strings.TrimSpace(r.SettingsDir) == "" {
		return env
	}
	dbPath := config.SettingsDBPath(r.SettingsDir)
	if _, err := os.Stat(dbPath); err != nil {
		return env
	}
	db, err := settings.Open(dbPath)
	if err != nil {
		return env
	}
	defer func() { _ = db.Close() }()
	all, err := db.All()
	if err != nil {
		return env
	}
	for k, v := range all {
		if _, exists := env[k]; !exists {
			env[k] = v
		}
	}
	return env
}

// ResolveRoleAPIKey разрешает API-ключ роли по эффективному RoleConfig (например после
// session model_change на другого провайдера/endpoint): без сети и без мутации БД.
// Возвращает "" при отсутствии своего ключа (чужой сохранённый ключ не подставляется) и
// на любой ошибке резолвера (fail-closed: старый ключ исходного провайдера не возвращается).
func (r *Runtime) ResolveRoleAPIKey(role string, rc roles.RoleConfig) string {
	if r == nil {
		return ""
	}
	env := r.runtimeEnv()
	cfg := config.LoadConfig(env, r.SettingsDir)
	if len(r.ScopedModelsOverride) > 0 {
		cfg.ScopedModels = append([]string(nil), r.ScopedModelsOverride...)
	}
	pr, err := newProviderKeyResolver(r.SettingsDir)
	if err != nil {
		return ""
	}
	defer pr.close()
	if err := pr.applyConfigKey(&cfg, env); err != nil {
		return ""
	}
	if err := pr.resolveRoleKey(&rc, role, &cfg, env); err != nil {
		return ""
	}
	return rc.APIKey
}

// ResolveFallbackKey разрешает API-ключ fallback-кандидата роли. Ролевые привязки
// ключа (api_key_env/ARES_<ROLE>_API_KEY) принадлежат основному провайдеру роли, поэтому:
//   - кандидат на ТОМ ЖЕ провайдере и endpoint, что базовая роль, наследует baseAPIKey
//     (включая ключ из ролевого api_key_env, уже разрешённый в runCfg.APIKey);
//   - кандидат на ДРУГОМ endpoint получает ключ только из глобального env (AI_API_KEY/
//     ARES_API_KEY), активного ключа бакета кандидата (ProviderID/MatchIn) или его
//     KeyEnvList() — без ролевых api_key_env/ARES_<ROLE>_API_KEY.
//
// На любой ошибке резолвера — fail-closed "" (ключ другого провайдера не возвращается).
func (r *Runtime) ResolveFallbackKey(role string, fb roles.RoleConfig, baseAPIKey, baseProvider, baseBaseURL string) string {
	if r == nil {
		return ""
	}
	env := r.runtimeEnv()
	cfg := config.LoadConfig(env, r.SettingsDir)
	if len(r.ScopedModelsOverride) > 0 {
		cfg.ScopedModels = append([]string(nil), r.ScopedModelsOverride...)
	}
	pr, err := newProviderKeyResolver(r.SettingsDir)
	if err != nil {
		return ""
	}
	defer pr.close()
	if err := pr.applyConfigKey(&cfg, env); err != nil {
		return ""
	}
	if strings.EqualFold(strings.TrimSpace(fb.Provider), strings.TrimSpace(baseProvider)) &&
		normalizeEndpointURL(fb.BaseURL) == normalizeEndpointURL(baseBaseURL) {
		if key := strings.TrimSpace(baseAPIKey); key != "" {
			security.RegisterSecret(key)
			return key
		}
	}
	fbCopy := fb
	fbCopy.APIKeyEnv = ""
	if err := pr.resolveRoleKeyOpts(&fbCopy, role, &cfg, env, false); err != nil {
		return ""
	}
	if key := strings.TrimSpace(fbCopy.APIKey); key != "" {
		security.RegisterSecret(key)
		return key
	}
	return ""
}

// RefreshProviderKeys перечитывает Config/Roles из env и ares.db (без записи настроек и env),
// заново разрешает API-ключи (явный env > именованный ключ провайдера в БД > KeyEnv) и
// применяет фильтр инструментов. Нужен после изменения provider_keys в БД напрямую.
func (r *Runtime) RefreshProviderKeys() error {
	if strings.TrimSpace(r.SettingsDir) == "" {
		return errors.New("app: пустой каталог настроек")
	}
	env := r.runtimeEnv()
	cfg := config.LoadConfig(env, r.SettingsDir)
	keyResolver, err := newProviderKeyResolver(r.SettingsDir)
	if err != nil {
		return err
	}
	defer keyResolver.close()
	if err := keyResolver.applyConfigKey(&cfg, env); err != nil {
		return err
	}
	if len(r.ScopedModelsOverride) > 0 {
		cfg.ScopedModels = append([]string(nil), r.ScopedModelsOverride...)
	}
	rolesCfg, err := roles.Load(&cfg, r.SettingsDir, env, roles.ToolNames(r.Tools))
	if err != nil {
		return err
	}
	if err := keyResolver.applyRoleKeys(&cfg, rolesCfg, env); err != nil {
		return err
	}
	lang := cfg.Lang
	if strings.TrimSpace(lang) == "" {
		lang = i18n.Lang()
	}
	if err := applyToolFilter(rolesCfg, r.ToolFilter, roles.ToolNames(r.Tools), lang); err != nil {
		return err
	}
	// Короткий коммит in-memory полей: под r.settingsMu только присваивания (без вызовов методов Runtime).
	r.settingsMu.Lock()
	r.Config = cfg
	r.Roles = rolesCfg
	r.Primary = rolesCfg.Primary
	r.settingsMu.Unlock()
	return nil
}

func (r *Runtime) PersistSettings(updates map[string]string, deletes []string) error {
	if strings.TrimSpace(r.SettingsDir) == "" {
		return errors.New("app: пустой каталог настроек")
	}
	env := r.runtimeEnv()
	// Как и в settings.DB.Apply: сначала deletes, затем updates (при совпадении ключа побеждает update).
	for _, k := range deletes {
		delete(env, k)
	}
	for k, v := range updates {
		env[k] = v
	}
	cfg := config.LoadConfig(env, r.SettingsDir)
	keyResolver, err := newProviderKeyResolver(r.SettingsDir)
	if err != nil {
		return err
	}
	defer keyResolver.close()
	if err := keyResolver.applyConfigKey(&cfg, env); err != nil {
		return err
	}
	// --models перекрывает ARES_SCOPED_MODELS и после перезагрузки настроек (override живёт в процессе).
	if len(r.ScopedModelsOverride) > 0 {
		cfg.ScopedModels = append([]string(nil), r.ScopedModelsOverride...)
	}
	rolesCfg, err := roles.Load(&cfg, r.SettingsDir, env, roles.ToolNames(r.Tools))
	if err != nil {
		return err
	}
	if err := keyResolver.applyRoleKeys(&cfg, rolesCfg, env); err != nil {
		return err
	}
	lang := cfg.Lang
	if strings.TrimSpace(lang) == "" {
		lang = i18n.Lang()
	}
	if err := applyToolFilter(rolesCfg, r.ToolFilter, roles.ToolNames(r.Tools), lang); err != nil {
		return err
	}

	// Короткий коммит под r.settingsMu: внутри только os.LookupEnv/Setenv/Unsetenv,
	// settings.Open/db.Apply/db.Close и запись r.Env/Config/Roles/Primary — никаких вызовов
	// методов Runtime, которые могли бы повторно взять r.settingsMu.
	if err := func() error {
		r.settingsMu.Lock()
		defer r.settingsMu.Unlock()
		type oldVal struct {
			value   string
			existed bool
		}
		affected := make([]string, 0, len(deletes)+len(updates))
		seen := make(map[string]bool, len(deletes)+len(updates))
		for _, k := range deletes {
			if !seen[k] {
				seen[k] = true
				affected = append(affected, k)
			}
		}
		for k := range updates {
			if !seen[k] {
				seen[k] = true
				affected = append(affected, k)
			}
		}
		oldProc := make(map[string]oldVal, len(affected))
		oldRuntime := make(map[string]oldVal, len(affected))
		for _, k := range affected {
			v, ok := os.LookupEnv(k)
			oldProc[k] = oldVal{v, ok}
			if r.Env != nil {
				v, ok := r.Env[k]
				oldRuntime[k] = oldVal{v, ok}
			}
		}
		restore := func() {
			for _, k := range affected {
				if o := oldProc[k]; o.existed {
					_ = os.Setenv(k, o.value)
				} else {
					_ = os.Unsetenv(k)
				}
				if r.Env == nil {
					continue
				}
				if o := oldRuntime[k]; o.existed {
					r.Env[k] = o.value
				} else {
					delete(r.Env, k)
				}
			}
		}

		for _, k := range deletes {
			if err := os.Unsetenv(k); err != nil {
				restore()
				return err
			}
			if r.Env != nil {
				delete(r.Env, k)
			}
		}
		for k, v := range updates {
			if err := os.Setenv(k, v); err != nil {
				restore()
				return err
			}
			if r.Env != nil {
				r.Env[k] = v
			}
		}
		db, err := settings.Open(config.SettingsDBPath(r.SettingsDir))
		if err != nil {
			restore()
			return err
		}
		if err := db.Apply(updates, deletes); err != nil {
			_ = db.Close()
			restore()
			return err
		}
		_ = db.Close()

		r.Config = cfg
		r.Roles = rolesCfg
		r.Primary = rolesCfg.Primary
		return nil
	}(); err != nil {
		return err
	}
	return nil
}

// ProjectNames возвращает имена привязанных к запуску проектов (--project или авто по workspace).
func (r *Runtime) ProjectNames() []string {
	names := make([]string, 0, len(r.ProjectList))
	for _, project := range r.ProjectList {
		names = append(names, project.Name)
	}
	return names
}

// contextWindowDetectTimeout — таймаут запроса списка моделей провайдера.
const contextWindowDetectTimeout = 2 * time.Second

// contextWindowLookup запрашивает лимиты модели у провайдера (GET <base>/models: окно
// контекста и лимит вывода за один запрос); результат кэшируется в пакете llm
// (положительный — 12 ч, отрицательный — 5 мин). Колбэк отдаёт только окно контекста.
func (r *Runtime) contextWindowLookup(ctx context.Context, provider, baseURL, apiKey, model string) (int, bool) {
	if r == nil || strings.TrimSpace(model) == "" {
		return 0, false
	}
	lim, ok := llm.DetectModelLimits(ctx, r.httpClient, provider, baseURL, apiKey, model, contextWindowDetectTimeout)
	if !ok || lim.ContextWindow <= 0 {
		return 0, false
	}
	return lim.ContextWindow, true
}

// PresetContextWindow возвращает окно контекста модели из справочника моделей
// (встроенные пресеты + models.json) без обращения к сети; ошибка загрузки → (0, false).
func (r *Runtime) PresetContextWindow(provider, baseURL, model string) (int, bool) {
	if r == nil || strings.TrimSpace(model) == "" {
		return 0, false
	}
	list, err := providers.Load(r.SettingsDir)
	if err != nil {
		return 0, false
	}
	return providers.ModelContextWindow(list, provider, baseURL, model)
}

// contextWindowFallback возвращает окно контекста без опроса провайдера: явный
// ARES_CONTEXT_WINDOW главнее окна модели из справочника (пресеты + models.json),
// иначе — Config.ContextWindow (дефолт 128000).
func (r *Runtime) contextWindowFallback(provider, baseURL, model string) int {
	if r == nil {
		return 0
	}
	cfg := r.SnapshotSettings().Config
	if cfg.ContextWindowExplicit && cfg.ContextWindow > 0 {
		return cfg.ContextWindow
	}
	if w, ok := r.PresetContextWindow(provider, baseURL, model); ok && w > 0 {
		return w
	}
	if cfg.ContextWindow > 0 {
		return cfg.ContextWindow
	}
	return config.DefaultContextWindow
}

// ContextWindowFor возвращает окно контекста для роли и сессии (только кэш, без сети):
// закэшированное окно модели провайдера главнее, иначе — явный ARES_CONTEXT_WINDOW,
// иначе — окно модели из справочника (встроенные пресеты + models.json), иначе
// Config.ContextWindow (дефолт 128000). При ARES_MODEL_CONTEXT_DETECT=0 провайдерский
// детект не используется, но справочник моделей работает.
func (r *Runtime) ContextWindowFor(roleName, sessionID string) (int, bool) {
	if r == nil {
		return 0, false
	}
	snap := r.SnapshotSettings()
	rc := agent.EffectiveRoleConfig(snap.Roles, r.Storage, agent.RoleName(roleName), sessionID)
	if snap.Config.ModelContextDetect {
		if model := strings.TrimSpace(rc.Model); model != "" {
			if w, ok := llm.CachedModelContextWindow(rc.Provider, rc.BaseURL, model); ok && w > 0 {
				return w, true
			}
		}
	}
	return r.contextWindowFallback(rc.Provider, rc.BaseURL, rc.Model), true
}

// NewAgentSystem создаёт AgentSystem с колбэком событий для данного интерфейса.
// Настройки берутся согласованным снимком под r.settingsMu: Config — собственная копия
// (не &r.Config), Env — копия map. Последующие PersistSettings/RefreshProviderKeys/
// self_config apply (в т.ч. из параллельного хода) не мутируют конфиг этого AgentSystem.
func (r *Runtime) NewAgentSystem(onEvent func(agent.AgentEvent)) (*agent.AgentSystem, error) {
	list, err := providers.Load(r.SettingsDir)
	if err != nil {
		list = providers.Presets()
	}
	snap := r.SnapshotSettings()
	cfgCopy := snap.Config
	return agent.NewAgentSystem(agent.AgentSystemOptions{
		Config:              &cfgCopy,
		Ctx:                 r.Tctx,
		Storage:             r.Storage,
		Tools:               r.Tools,
		Roles:               snap.Roles,
		Env:                 snap.Env,
		ExtraPrompts:        r.extraPrompts,
		OnEvent:             onEvent,
		HTTPClient:          r.httpClient,
		LLMFactory:          r.llmFactory,
		ContextWindowLookup: r.contextWindowLookup,
		// Окно без опроса провайдера: явный ARES_CONTEXT_WINDOW или справочник моделей.
		ContextWindowFallback: r.contextWindowFallback,
		// Рантайм-настройки провайдеров/моделей (headers, max_tokens, кэш, цены).
		Providers: list,
		// Пересчёт ключа роли при session model_change на другого провайдера/endpoint.
		ResolveAPIKey: r.ResolveRoleAPIKey,
		// Ключ fallback-кандидата: тот же endpoint — ключ роли, другой — бакет кандидата.
		ResolveFallbackKey: r.ResolveFallbackKey,
		// Общий на Runtime менеджер политики разрешений инструментов.
		Permissions: r.permissionManager(),
	})
}

// Prepared — результат подготовки хода: сессия, задача и текст для агента.
type Prepared struct {
	Session *storage.Session
	Task    *storage.Task
	Input   string
}

// PrepareRun общая логика run/TUI/web: продолжает сессию/задачу или создаёт новую задачу (source,
// sourceRef, title из текста), привязывает проекты (projectOverride — явные --project), связывает
// сессию с задачей (session.task_id, task.session_ids) и возвращает текст хода.
func (r *Runtime) PrepareRun(sessionID, text, source, sourceRef, title string, projectOverride []string) (*Prepared, error) {
	// Согласованный снимок настроечных полей на весь PrepareRun (без удержания лока
	// во время storage-операций ниже).
	snap := r.SnapshotSettings()
	lang := i18n.Normalize(snap.Config.Lang)
	if lang == "" {
		lang = i18n.Lang()
	}
	primary := snap.Primary
	safeText := security.Redact(text)
	if strings.TrimSpace(title) == "" && strings.TrimSpace(safeText) != "" {
		title = agent.MakeSessionTitle(safeText, 60)
	}

	var session *storage.Session
	if sessionID != "" {
		found, err := r.Storage.GetSession(sessionID)
		if err != nil {
			return nil, err
		}
		if found == nil {
			return nil, errors.New(i18n.T(lang, "cli.error.sessionNotFound", sessionID))
		}
		if !snap.Roles.IsPrimaryRole(found.Role) {
			return nil, errors.New(i18n.T(lang, "cli.error.sessionRole", found.ID, found.Role, primary))
		}
		session = found
	}

	var task *storage.Task
	if session != nil && session.TaskID != "" {
		existing, err := r.Storage.GetTask(session.TaskID)
		if err != nil {
			return nil, err
		}
		task = existing
	}
	if task == nil {
		if strings.TrimSpace(safeText) == "" {
			return nil, errors.New(i18n.T(lang, "cli.error.taskRequired"))
		}
		if source == "" {
			source = "manual"
		}
		created, err := r.Storage.CreateTask(storage.Task{
			Title:       title,
			Description: safeText,
			Source:      source,
			SourceRef:   sourceRef,
			Projects:    r.ProjectNames(),
		})
		if err != nil {
			return nil, err
		}
		task = &created
	} else if len(projectOverride) > 0 {
		updated, err := r.Storage.SetTaskProjects(task.ID, projectOverride)
		if err != nil {
			return nil, err
		}
		task = updated
	}

	if session == nil {
		created, err := r.Storage.CreateSessionWithTask(title, primary, "", task.ID)
		if err != nil {
			return nil, err
		}
		// Новая сессия запоминает рабочую папку запуска; у существующих сессий её ссылки не трогаем.
		if strings.TrimSpace(snap.Workspace) != "" {
			linked, linkErr := r.Storage.SetSessionWorkspaces(created.ID, []string{snap.Workspace})
			if linkErr != nil {
				return nil, linkErr
			}
			created = *linked
		}
		session = &created
	} else if session.TaskID != task.ID {
		session.TaskID = task.ID
		if err := r.Storage.UpdateSession(*session); err != nil {
			return nil, err
		}
	}
	if err := r.Storage.AddTaskSession(task.ID, session.ID); err != nil {
		return nil, err
	}

	input := safeText
	if strings.TrimSpace(input) == "" {
		input = security.Redact(task.Description)
	}
	return &Prepared{Session: session, Task: task, Input: input}, nil
}
