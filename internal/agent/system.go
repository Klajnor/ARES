package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"ares/internal/buildinfo"
	"ares/internal/config"
	"ares/internal/evolve"
	"ares/internal/fsutil"
	"ares/internal/i18n"
	"ares/internal/knowledge"
	"ares/internal/llm"
	"ares/internal/permissions"
	"ares/internal/providers"
	"ares/internal/roles"
	"ares/internal/security"
	"ares/internal/skills"
	"ares/internal/storage"
	"ares/internal/tools"
)

// AgentSystemOptions — параметры сборки оркестратора.
type AgentSystemOptions struct {
	Config  *config.Config
	Ctx     tools.ToolContext
	Storage *storage.Store
	// Tools — базовые тулы: встроенные + интеграционные (delegate добавляется системой по can_delegate).
	Tools []tools.Tool
	// Roles — конфигурация ролей; если nil, загружается из roles.json/env (Env) со встроенными дефолтами.
	Roles *roles.Config
	// Env — окружение для загрузки ролей (если Roles == nil) и env-переопределений моделей.
	Env map[string]string
	// ExtraPrompts — дополнительные системные промпты (например, от интеграций).
	ExtraPrompts []string
	OnEvent      func(AgentEvent)
	// HTTPClient — инъекция http-клиента для LLM (тесты).
	HTTPClient *http.Client
	// LLMFactory — переопределение LLM по ролям (тесты): вызывается один раз на роль для
	// кэшируемого базового клиента и ещё раз на каждый ход/LLM-вызов, когда сессия
	// переопределяет модель (model_change/thinking_level_change в активной ветке).
	// Фабрика получает имя роли и итоговую модель; переопределения provider/base URL/
	// reasoning_effort действуют только на путь реального клиента (llm.NewClient).
	LLMFactory func(role RoleName, model string) LlmLike
	// BeforeToolCall / AfterToolCall — необязательные хуки цикла вокруг вызова тула.
	BeforeToolCall BeforeToolCallFunc
	AfterToolCall  AfterToolCallFunc
	// PrepareRequest / FinishTurn — необязательные хуки цикла вокруг LLM-запроса и завершения хода.
	PrepareRequest PrepareRequestFunc
	FinishTurn     FinishTurnFunc
	// ContextWindowLookup — необязательный детект окна контекста модели у провайдера
	// (например, GET <base>/models). Вызывается в Run, когда ARES_MODEL_CONTEXT_DETECT включён.
	ContextWindowLookup func(ctx context.Context, provider, baseURL, apiKey, model string) (int, bool)
	// ContextWindowFallback — окно контекста без опроса провайдера (явный ARES_CONTEXT_WINDOW
	// или окно модели из справочника); nil → Config.ContextWindow.
	ContextWindowFallback func(provider, baseURL, model string) int
	// Providers — список провайдеров (пресеты + models.json) для рантайм-настроек LLM
	// (headers, max_tokens, prompt caching, reasoning effort, цены); пусто → providers.Presets().
	Providers []providers.Provider
	// ResolveAPIKey — пересчёт API-ключа роли после session model_change на другого
	// провайдера/endpoint (nil — не пересчитывать, прежнее поведение).
	ResolveAPIKey func(role string, rc roles.RoleConfig) string
	// ResolveFallbackKey — ключ fallback-кандидата роли с учётом endpoint базовой роли
	// (nil — старый путь через ResolveAPIKey/тот же endpoint).
	ResolveFallbackKey func(role string, fb roles.RoleConfig, baseAPIKey, baseProvider, baseBaseURL string) string
	// Permissions — общий потокобезопасный менеджер политики разрешений инструментов
	// (обычно один на Runtime); nil — политика выключена (allow all, как раньше).
	Permissions *permissions.Manager
}

// turnGroup — группа снапшотов файлов корневого хода сессии: все инструменты
// этого хода (включая делегированных субагентов) пишут в один чекпоинт.
type turnGroup struct {
	rootSessionID string
	turnID        string
	baseLeafID    string
	enabled       bool
}

// RunOptions - параметры запуска роли.
type RunOptions struct {
	// SessionID — существующая сессия (история подхватывается из хранилища); иначе создаётся новая.
	SessionID string
	// Title — заголовок новой сессии.
	Title string
	// Depth — глубина делегирования: 0 — корневой агент, >0 — субагент.
	Depth int
	// WorkspaceDirs — рабочие корни родителя (делегирование); пусто = эффективные workspace'ы сессии из хранилища.
	WorkspaceDirs []string
	// RootDir — явный корень инструментов (ToolContext.RootDir) только для этого хода:
	// не подменяется upgradeRootDir и не мутирует s.Ctx. Пусто — прежнее поведение.
	// Используется изолированными прогонами (ares eval).
	RootDir string
	OnEvent func(AgentEvent)
	// Queue — необязательная очередь steering/follow-up сообщений активного хода.
	Queue *MessageQueue
	// Ephemeral — ход без сессии в хранилище (--no-session): история пуста, сообщения и usage
	// не пишутся, SessionID результата пуст. Delegation по-прежнему создаёт дочерние сессии
	// в хранилище (с пустым parent_session_id).
	Ephemeral bool
	// Images — изображения, приложенные к первому сообщению пользователя в этом запуске.
	Images []llm.Image
	// AskUser — колбэк вопроса интерактивному пользователю (тул ask_user); nil — неинтерактивный запуск.
	// Субагентам не передаётся (у них нет ask_user).
	AskUser func(ctx context.Context, req tools.AskUserRequest) (string, error)
	// AskPermission — колбэк подтверждения инструмента (политика ask); передаёт только
	// primary-ход из полноэкранного TUI. Субагентам/headless не передаётся (ask → deny).
	AskPermission func(ctx context.Context, req tools.PermissionRequest) (tools.PermissionDecision, error)
	// turnGroup — неэкспортируемая группа снапшотов родительского хода: передаётся
	// только из delegateTool, чтобы субагенты писали файлы в тот же чекпоинт.
	turnGroup *turnGroup
}

// RunOutcome — результат запуска роли.
type RunOutcome struct {
	SessionID  string
	StopReason StopReason
	Steps      int
	// Text — последний непустой текстовый ответ ассистента роли.
	Text string
}

// AgentSystem — оркестрация ARES по ролям: роли и их тулы/делегирование задаются конфигурацией ролей
// (встроенные дефолты + roles.json), delegate доступен роли с can_delegate на глубине < max_delegation_depth.
type AgentSystem struct {
	Config  *config.Config
	Ctx     tools.ToolContext
	Storage *storage.Store
	Tools   []tools.Tool
	Roles   *roles.Config

	env                 map[string]string
	extraPrompts        []string
	onEvent             func(AgentEvent)
	httpClient          *http.Client
	llmFactory          func(role RoleName, model string) LlmLike
	beforeToolCall      BeforeToolCallFunc
	afterToolCall       AfterToolCallFunc
	prepareRequest      PrepareRequestFunc
	finishTurn          FinishTurnFunc
	contextWindowLookup func(ctx context.Context, provider, baseURL, apiKey, model string) (int, bool)
	// contextWindowFallback — окно контекста без опроса провайдера (явный ARES_CONTEXT_WINDOW
	// или окно модели из справочника); nil → Config.ContextWindow.
	contextWindowFallback func(provider, baseURL, model string) int
	// providers — пресеты + models.json для рантайм-настроек LLM (пусто → providers.Presets()).
	providers []providers.Provider
	// resolveAPIKey — пересчёт API-ключа роли после session model_change (nil — не пересчитывать).
	resolveAPIKey func(role string, rc roles.RoleConfig) string
	// resolveFallbackKey — ключ fallback-кандидата (nil — старый путь).
	resolveFallbackKey func(role string, fb roles.RoleConfig, baseAPIKey, baseProvider, baseBaseURL string) string
	// permissions — политика разрешений инструментов (nil — выключена, allow all).
	permissions *permissions.Manager
	// eventMu сериализует все вызовы OnEvent: события цикла, delegate и субагентов идут в одном потоке.
	eventMu sync.Mutex
	// subSem — семафор одновременно работающих субагентов (ёмкость maxConcurrentSubagents);
	// слот берётся до Storage.CreateSession дочерней сессии и держится весь дочерний Run.
	subSem     chan struct{}
	mu         sync.Mutex
	llms       map[RoleName]LlmLike
	repoDone   bool
	repoInfo   string
	evolveDone bool
	evolveLine string
}

// maxConcurrentSubagents — предел одновременно выполняемых субагентов на один AgentSystem.
const maxConcurrentSubagents = 4

// parallelSafeDelegateToolNames — строгий белый список read-only тулов, при котором
// делегация считается parallel-safe. Намеренно НЕ включает shell_exec, self_branch,
// self_config, self_checks, go_sdk, evolution_setup, mcp_*/plugin_* и любые write/commit/push-тулы:
// поэтому встроенный reviewer (в его ToolsForRole есть shell_exec) остаётся последовательным.
var parallelSafeDelegateToolNames = map[string]bool{
	"grep":              true,
	"glob":              true,
	"self_list":         true,
	"self_read":         true,
	"workspace_list":    true,
	"workspace_read":    true,
	"self_log":          true,
	"self_diff":         true,
	"knowledge_read":    true,
	"knowledge_search":  true,
	"knowledge_list":    true,
	"usage_stats":       true,
	"web_fetch":         true,
	"projects_list":     true,
	"project_get":       true,
	"task_current":      true,
	"skill_read":        true,
	"integrations_list": true,
}

// subSemHeldKey — маркер контекста: delegate уже исполняется внутри задачи,
// удерживающей слот subSem этого AgentSystem.
type subSemHeldKey struct{}

// acquireSubagentSem занимает слот субагента. Проверка ctx.Err() ДО select делает
// отмену детерминированной даже при свободном семафоре. s.mu берётся до select и
// сразу отпускается — ожидания семафора под s.mu нет (порядок subSem → s.mu без вложенности).
func (s *AgentSystem) acquireSubagentSem(ctx context.Context) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	if s.subSem == nil {
		s.subSem = make(chan struct{}, maxConcurrentSubagents)
	}
	sem := s.subSem
	s.mu.Unlock()
	select {
	case sem <- struct{}{}:
		return func() { <-sem }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// isParallelSafeDelegateTarget сообщает, можно ли делегировать этой роли параллельно:
// роль включена, входит в delegate_to caller'а, subagent|all, не делегирует сама и ВСЕ
// её эффективные инструменты входят в strict read-only белый список.
func isParallelSafeDelegateTarget(target string, callerCfg *roles.RoleConfig, rolesCfg *roles.Config, allTools []tools.Tool) bool {
	if callerCfg == nil || !callerCfg.CanDelegate || target == callerCfg.Name {
		return false
	}
	allowed := false
	for _, name := range callerCfg.DelegateTo {
		if name == target {
			allowed = true
			break
		}
	}
	if !allowed {
		return false
	}
	targetCfg := rolesCfg.Role(target)
	if targetCfg == nil || targetCfg.CanDelegate {
		return false
	}
	if targetCfg.Mode != roles.ModeSubagent && targetCfg.Mode != roles.ModeAll {
		return false
	}
	for _, tl := range rolesCfg.ToolsForRole(target, allTools) {
		if !parallelSafeDelegateToolNames[tl.Name] {
			return false
		}
	}
	return true
}

// buildParallelSafeDelegatePredicate предвычисляет неизменяемую map допустимых для
// параллельной делегации целей и возвращает предикат для RunAgentOptions.ParallelSafeCall.
// Замыкание читает только локальную map и не обращается к мутируемым полям AgentSystem.
func buildParallelSafeDelegatePredicate(caller RoleName, rolesCfg *roles.Config, allTools []tools.Tool) func(call llm.ToolCall) bool {
	targets := map[string]bool{}
	if rolesCfg == nil {
		return func(llm.ToolCall) bool { return false }
	}
	callerCfg := rolesCfg.Role(string(caller))
	if callerCfg != nil && callerCfg.CanDelegate {
		for _, target := range callerCfg.DelegateTo {
			if isParallelSafeDelegateTarget(target, callerCfg, rolesCfg, allTools) {
				targets[target] = true
			}
		}
	}
	return func(call llm.ToolCall) bool {
		if call.Function.Name != roles.DelegateToolName || len(targets) == 0 {
			return false
		}
		var args struct {
			Agent string `json:"agent"`
		}
		if err := json.Unmarshal([]byte(call.Function.Arguments), &args); err != nil {
			return false
		}
		return args.Agent != "" && targets[args.Agent]
	}
}

// resolveRootDir ищет корень репозитория ARES заново (например, после установки
// исходников в ~/.ares/src текущей сессией) в окружении системы (env пуст →
// окружение процесса); в тестах подменяется.
var resolveRootDir = func(env map[string]string) string {
	if len(env) == 0 {
		env = config.OSEnv()
	}
	return config.ResolveRootDir(env)
}

// toolContextSnapshot возвращает согласованную копию ToolContext под s.mu:
// upgradeRootDir может менять RootDir/WorkspaceDir параллельно с ходами других сессий.
func (s *AgentSystem) toolContextSnapshot() tools.ToolContext {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Ctx
}

// upgradeRootDir переключает RootDir с не-repo каталога на репозиторий ARES,
// если он появился (evolution_setup install sources), и сбрасывает ленивые
// кэши промпта. Явный repo-root и не-repo → не-repo не меняются.
// Весь доступ к s.Ctx и кэшам — под одним s.mu (IsRepoDir/resolveRootDir — локальные
// FS-проверки и s.mu не берут); параллельные Run видят согласованный снимок.
func (s *AgentSystem) upgradeRootDir() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if config.IsRepoDir(s.Ctx.RootDir) {
		return
	}
	root := resolveRootDir(s.env)
	if root == "" || !config.IsRepoDir(root) {
		return
	}
	old := s.Ctx.RootDir
	s.Ctx.RootDir = root
	if s.Ctx.WorkspaceDir == "" && old != "" {
		// Неявный workspace по умолчанию (cwd) не должен переезжать в каталог исходников.
		s.Ctx.WorkspaceDir = old
	}
	s.repoDone, s.repoInfo = false, ""
	s.evolveDone, s.evolveLine = false, ""
}

// evolutionPromptLine — строка о готовности к пересборке (исходники ARES в ~/.ares/src и Go SDK
// в ~/.ares/go с версией из go.mod) для runtime-блока промптов (резолвится один раз на RootDir).
// Долгий evolve.Check (git-подпроцессы) выполняется ВНЕ s.mu; кэш обновляется под s.mu только
// если s.Ctx.RootDir не сменился (upgradeRootDir) за время вычисления.
// Отмена ctx хода: проверка не запускается/не кэшируется (недостоверная строка «не найдены»),
// возвращается "".
func (s *AgentSystem) evolutionPromptLine(ctx context.Context) string {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Lock()
	if s.evolveDone {
		line := s.evolveLine
		s.mu.Unlock()
		return line
	}
	rootDir := s.Ctx.RootDir
	lang := s.Config.Lang
	s.mu.Unlock()

	// Вне эволюции (RootDir — не репозиторий ARES) строку пересборки не показываем и не считаем.
	if !config.IsRepoDir(rootDir) {
		return ""
	}
	if ctx.Err() != nil {
		return ""
	}
	line := evolve.Check(ctx, rootDir).PromptLine(lang)
	if ctx.Err() != nil {
		return ""
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Ctx.RootDir != rootDir {
		// Корень сменился, пока шёл Check: не кэшируем устаревшую строку.
		return line
	}
	if !s.evolveDone {
		s.evolveLine = line
		s.evolveDone = true
	}
	return s.evolveLine
}

// NewAgentSystem создаёт оркестратор ролей. Если Roles не переданы, они загружаются из roles.json
// (ARES_ROLES_FILE → <settingsDir>/roles.json → <dataDir>/roles.json) со встроенными дефолтами.
func NewAgentSystem(opts AgentSystemOptions) (*AgentSystem, error) {
	if opts.Config == nil {
		return nil, errors.New("AgentSystem: не передан Config")
	}
	rolesCfg := opts.Roles
	if rolesCfg == nil {
		// roles.json ищется в каталоге настроек (<settingsDir>/roles.json); если он не задан,
		// поведение прежнее — поиск от корня репозитория ARES.
		settingsDir := strings.TrimSpace(opts.Config.SettingsDir)
		if settingsDir == "" {
			settingsDir = opts.Ctx.RootDir
		}
		loaded, err := roles.Load(opts.Config, settingsDir, opts.Env, roles.ToolNames(opts.Tools))
		if err != nil {
			return nil, err
		}
		rolesCfg = loaded
	}
	// Собственная копия карты Env: напрямую переданная вызывающим map может мутироваться
	// (например Runtime.PersistSettings) и не должна менять окружение этого AgentSystem.
	envCopy := make(map[string]string, len(opts.Env))
	for k, v := range opts.Env {
		envCopy[k] = v
	}
	return &AgentSystem{
		Config:                opts.Config,
		Ctx:                   opts.Ctx,
		Storage:               opts.Storage,
		Tools:                 opts.Tools,
		Roles:                 rolesCfg,
		env:                   envCopy,
		extraPrompts:          opts.ExtraPrompts,
		onEvent:               opts.OnEvent,
		httpClient:            opts.HTTPClient,
		llmFactory:            opts.LLMFactory,
		beforeToolCall:        opts.BeforeToolCall,
		afterToolCall:         opts.AfterToolCall,
		prepareRequest:        opts.PrepareRequest,
		finishTurn:            opts.FinishTurn,
		contextWindowLookup:   opts.ContextWindowLookup,
		contextWindowFallback: opts.ContextWindowFallback,
		providers:             opts.Providers,
		resolveAPIKey:         opts.ResolveAPIKey,
		resolveFallbackKey:    opts.ResolveFallbackKey,
		permissions:           opts.Permissions,
		subSem:                make(chan struct{}, maxConcurrentSubagents),
		llms:                  map[RoleName]LlmLike{},
	}, nil
}

// taskPromptInfo — строки о текущей задаче сессии (или корневой сессии для субагента) и её проектах.
func (s *AgentSystem) taskPromptInfo(sessionID string) string {
	task, _, err := s.Storage.TaskForSession(sessionID)
	if err != nil || task == nil {
		return ""
	}
	projects := make([]storage.Project, 0, len(task.Projects))
	for _, name := range task.Projects {
		if project, err := s.Storage.GetProject(name); err == nil && project != nil {
			projects = append(projects, *project)
		}
	}
	ru := i18n.Normalize(s.Config.Lang) == i18n.LangRU
	var b strings.Builder
	if ru {
		fmt.Fprintf(&b, "- Текущая задача: %s — %s (источник: %s, статус: %s", task.ID, task.Title, task.Source, task.Status)
	} else {
		fmt.Fprintf(&b, "- Current task: %s — %s (source: %s, status: %s", task.ID, task.Title, task.Source, task.Status)
	}
	if task.SourceRef != "" {
		fmt.Fprintf(&b, ", ref: %s", task.SourceRef)
	}
	b.WriteString(")\n")
	if desc := strings.TrimSpace(task.Description); desc != "" {
		if ru {
			b.WriteString("- Описание задачи:\n")
		} else {
			b.WriteString("- Task description:\n")
		}
		b.WriteString(fsutil.CutRunes(desc, 2000))
		b.WriteString("\n")
	}
	if len(task.Projects) == 0 {
		if ru {
			b.WriteString("- Привязанные проекты: (нет)\n")
		} else {
			b.WriteString("- Attached projects: (none)\n")
		}
	} else {
		if ru {
			b.WriteString("- Привязанные проекты: " + strings.Join(task.Projects, ", ") + "\n")
		} else {
			b.WriteString("- Attached projects: " + strings.Join(task.Projects, ", ") + "\n")
		}
		for _, project := range projects {
			desc := ""
			if strings.TrimSpace(project.Description) != "" {
				desc = " — " + project.Description
			}
			pathsText := strings.Join(project.Paths, "; ")
			wsText := strings.Join(project.Workspaces, ", ")
			detail := ""
			if ru {
				if pathsText != "" {
					detail = "пути: " + pathsText
				}
				if wsText != "" {
					if detail != "" {
						detail += "; "
					}
					detail += "воркспейсы: " + wsText
				}
				fmt.Fprintf(&b, "  - %s: %s (vcs: %s)%s\n", project.Name, detail, project.VCS, desc)
			} else {
				if pathsText != "" {
					detail = "paths: " + pathsText
				}
				if wsText != "" {
					if detail != "" {
						detail += "; "
					}
					detail += "workspaces: " + wsText
				}
				fmt.Fprintf(&b, "  - %s: %s (vcs: %s)%s\n", project.Name, detail, project.VCS, desc)
			}
		}
	}
	if ru {
		b.WriteString("- В первую очередь работай в контексте привязанных проектов (их исходники — основной контекст анализа). После анализа при необходимости можешь через task_set_projects привязать несколько проектов или переназначить задачу. Не меняй исходники проектов без явной необходимости/просьбы. Результат задачи — в workspace.\n")
	} else {
		b.WriteString("- Work primarily in the context of the attached projects (their sources are the main context for analysis). After analysis you may attach several projects or reassign the task via task_set_projects. Do not modify project sources without explicit need/request. Put the task result in the workspace.\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// skillsPromptLine — строка о доступных навыках (skills) для runtime-блока промпта.
// Поиск выполняется на каждый запуск (навыки зависят от workspace).
func (s *AgentSystem) skillsPromptLine(workspace string) string {
	s.mu.Lock()
	settingsDir := strings.TrimSpace(s.Ctx.SettingsDir)
	rootDir := s.Ctx.RootDir
	s.mu.Unlock()
	if settingsDir == "" {
		settingsDir = strings.TrimSpace(s.Config.SettingsDir)
	}
	if settingsDir == "" {
		settingsDir = rootDir
	}
	found := skills.Discover(settingsDir, workspace)
	if len(found) == 0 {
		return ""
	}
	ru := i18n.Normalize(s.Config.Lang) == i18n.LangRU
	var b strings.Builder
	if ru {
		b.WriteString("- Доступные навыки (skills):")
	} else {
		b.WriteString("- Available skills:")
	}
	for _, skill := range found {
		desc := fsutil.CutRunes(skill.Description, 300)
		if ru {
			if desc != "" {
				fmt.Fprintf(&b, "\n  - %s: %s (файл: %s)", skill.Name, desc, skill.Path)
			} else {
				fmt.Fprintf(&b, "\n  - %s (файл: %s)", skill.Name, skill.Path)
			}
		} else {
			if desc != "" {
				fmt.Fprintf(&b, "\n  - %s: %s (file: %s)", skill.Name, desc, skill.Path)
			} else {
				fmt.Fprintf(&b, "\n  - %s (file: %s)", skill.Name, skill.Path)
			}
		}
	}
	if ru {
		b.WriteString("\n  При необходимости загрузи инструкции навыка тулом skill_read(name).")
	} else {
		b.WriteString("\n  When a task matches a skill, load its instructions with skill_read(name).")
	}
	return b.String()
}

// repoPromptLine — строка о происхождении сборки для системного промпта (резолвится один раз
// на RootDir). Долгий buildinfo.Resolve (git-подпроцессы) идёт ВНЕ s.mu; кэш обновляется под
// s.mu только если s.Ctx.RootDir не сменился (upgradeRootDir) за время вычисления.
// Отмена ctx хода: Resolve не запускается/не кэшируется (пустые поля при отменённом ctx),
// возвращается "".
func (s *AgentSystem) repoPromptLine(ctx context.Context) string {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Lock()
	if s.repoDone {
		line := s.repoInfo
		s.mu.Unlock()
		return line
	}
	rootDir := s.Ctx.RootDir
	lang := s.Config.Lang
	s.mu.Unlock()

	if ctx.Err() != nil {
		return ""
	}
	line := buildinfo.Resolve(ctx, rootDir).PromptLine(lang)
	if ctx.Err() != nil {
		return ""
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Ctx.RootDir != rootDir {
		// Корень сменился, пока шёл Resolve: не кэшируем устаревшую строку.
		return line
	}
	if !s.repoDone {
		s.repoInfo = line
		s.repoDone = true
	}
	return s.repoInfo
}

// applySessionSettings применяет к копии rc session-level переопределения (последние
// model_change / thinking_level_change активной ветки). Второе значение — были ли они.
func (s *AgentSystem) applySessionSettings(role RoleName, rc roles.RoleConfig, sessionID string) (roles.RoleConfig, bool) {
	if s.Storage == nil || sessionID == "" {
		return rc, false
	}
	settings, err := s.Storage.ActiveSessionSettings(sessionID)
	if err != nil || (!settings.HasModel && !settings.HasThinking) {
		return rc, false
	}
	overridden := applySessionOverrides(rc, settings)
	if settings.HasModel && s.resolveAPIKey != nil {
		// Модель сессии сменила провайдера/endpoint — ключ должен быть этого провайдера.
		overridden.APIKey = s.resolveAPIKey(string(role), overridden)
	}
	return overridden, true
}

// SameEndpointURL сравнивает base URL endpoint'ов без учёта регистра и хвостовых '/'
// (пустые значения равны только пустым).
func SameEndpointURL(a, b string) bool {
	return strings.EqualFold(strings.TrimRight(strings.TrimSpace(a), "/"), strings.TrimRight(strings.TrimSpace(b), "/"))
}

// applySessionOverrides применяет session-level переопределения к копии rc.
func applySessionOverrides(rc roles.RoleConfig, settings storage.SessionSettings) roles.RoleConfig {
	if settings.HasModel {
		origProvider, origBase := rc.Provider, rc.BaseURL
		if settings.Provider != "" {
			rc.Provider = settings.Provider
		}
		if settings.Model != "" {
			rc.Model = settings.Model
		}
		if settings.BaseURL != "" {
			rc.BaseURL = settings.BaseURL
		}
		providerChanged := !strings.EqualFold(strings.TrimSpace(rc.Provider), strings.TrimSpace(origProvider))
		baseChanged := !SameEndpointURL(rc.BaseURL, origBase)
		if providerChanged || baseChanged {
			// Endpoint реально сменился — ключ ищется по итоговым api/baseURL, не по пресету роли.
			// Переопределение на тот же endpoint сохраняет ProviderID (прокси к известному провайдеру).
			rc.ProviderID = ""
		}
	}
	if settings.HasThinking {
		rc.ReasoningEffort = settings.ReasoningEffort
	}
	return rc
}

// EffectiveRoleConfig возвращает конфигурацию роли с session-level переопределениями
// активной ветки (model_change / thinking_level_change) без AgentSystem — для TUI/рантайма.
func EffectiveRoleConfig(rolesCfg *roles.Config, st *storage.Store, roleName RoleName, sessionID string) roles.RoleConfig {
	base := roles.RoleConfig{}
	if rolesCfg != nil {
		if rc := rolesCfg.Role(string(roleName)); rc != nil {
			base = *rc
		}
	}
	if st == nil || sessionID == "" {
		return base
	}
	settings, err := st.ActiveSessionSettings(sessionID)
	if err != nil || (!settings.HasModel && !settings.HasThinking) {
		return base
	}
	return applySessionOverrides(base, settings)
}

// effectiveRoleConfig returns a copy of the role config with session-level overrides
// (latest model_change / thinking_level_change on the active branch) applied.
// An empty session provider/model/base URL keeps the role's value; an empty
// reasoning effort from thinking_level_change means "unset". Missing settings or
// errors leave the role config unchanged.
func (s *AgentSystem) effectiveRoleConfig(role RoleName, sessionID string) roles.RoleConfig {
	base := roles.RoleConfig{}
	if rc := s.Roles.Role(string(role)); rc != nil {
		base = *rc
	}
	rc, _ := s.applySessionSettings(role, base, sessionID)
	return rc
}

// defaultOpenAIMaxTokens — лимит ответа по умолчанию для OpenAI-совместимых провайдеров
// (не 8192 и не 0: серверный дефолт у ряда провайдеров, например DeepSeek 4096, обрезает
// длинные записи файлов; 16384 — рабочий потолок, клампится лимитом вывода модели).
const defaultOpenAIMaxTokens = 16384

// reasoningEchoEnabled решает, эхом ли возвращать reasoning_content в assistant-сообщениях
// (DeepSeek thinking mode требует обратной передачи, иначе HTTP 400). Явная опция провайдера
// (reasoningContentEcho в models.json) force-ит значение; иначе авто-детект: DeepSeek endpoint
// (host содержит api.deepseek.com) для non-anthropic провайдеров.
func reasoningEchoEnabled(provider, baseURL string, explicit *bool) bool {
	if explicit != nil {
		return *explicit
	}
	if strings.EqualFold(strings.TrimSpace(provider), "anthropic") {
		return false
	}
	host := baseURL
	if u, err := url.Parse(baseURL); err == nil && u.Host != "" {
		host = u.Host
	}
	return strings.Contains(strings.ToLower(host), "api.deepseek.com")
}

func (s *AgentSystem) buildLLM(role RoleName, roleConfig roles.RoleConfig) LlmLike {
	if s.llmFactory != nil {
		return s.llmFactory(role, roleConfig.Model)
	}
	c := llm.NewClient(roleConfig.APIKey, roleConfig.BaseURL, roleConfig.Model)
	c.Provider = roleConfig.Provider
	c.ReasoningEffort = roleConfig.ReasoningEffort
	if roleConfig.LLMTimeout > 0 {
		c.Timeout = time.Duration(roleConfig.LLMTimeout) * time.Second
	}
	if s.Config.MaxTokens > 0 {
		c.MaxTokens = s.Config.MaxTokens
	}
	if s.httpClient != nil {
		c.HTTPClient = s.httpClient
	}
	list := s.providers
	if len(list) == 0 {
		list = providers.Presets()
	}
	rs := providers.ResolveModelRuntimeSettings(list, roleConfig.Provider, roleConfig.BaseURL, roleConfig.Model)
	// Лимит вывода: каталог (models.json/пресеты), а при включённом детекте — закэшированный
	// провайдерский limit.output (главнее каталога, как и окно контекста). Сети здесь нет:
	// кэш заполняет contextWindowLookup в Run до вызова buildLLM.
	limit := rs.MaxTokens
	if s.Config.ModelContextDetect {
		if m, ok := llm.CachedModelLimits(roleConfig.Provider, roleConfig.BaseURL, roleConfig.Model); ok && m.MaxOutput > 0 {
			limit = m.MaxOutput
		}
	}
	c.Headers = rs.Headers
	c.BearerAuth = rs.AnthropicBearerAuth
	c.MaxTokensField = rs.MaxTokensField
	c.MaxTokensLimit = limit
	c.DisableReasoningEffort = rs.DisableReasoningEffort
	c.ReasoningEffortMap = rs.ThinkingLevelMap
	c.CostRates = llm.CostRates{Input: rs.Cost.Input, Output: rs.Cost.Output, CacheRead: rs.Cost.CacheRead, CacheWrite: rs.Cost.CacheWrite}
	c.PromptCaching = rs.PromptCachingEnabled
	c.EchoReasoningContent = reasoningEchoEnabled(roleConfig.Provider, roleConfig.BaseURL, rs.ReasoningContentEcho)
	if !strings.EqualFold(strings.TrimSpace(roleConfig.Provider), "anthropic") {
		want := defaultOpenAIMaxTokens
		if s.Config.MaxTokensExplicit && s.Config.MaxTokens > 0 {
			want = s.Config.MaxTokens
		}
		if limit > 0 && want > limit {
			want = limit
		}
		c.OpenAIMaxTokens = want
	}
	return c
}

// buildFallbackLLMs собирает запасные LLM-клиенты роли (FallbackModels) в порядке попыток:
// дубликат основной модели пропускается; ключ кандидата — ResolveFallbackKey (тот же endpoint
// наследует ключ роли, другой — свой бакет без ролевого env; без него — ResolveAPIKey / тот же
// endpoint, иначе ""); кандидат с NeedsKey без ключа пропускается (когда нет LLMFactory).
func (s *AgentSystem) buildFallbackLLMs(role RoleName, runCfg roles.RoleConfig) []FallbackLLM {
	if len(runCfg.FallbackModels) == 0 {
		return nil
	}
	list := s.providers
	if len(list) == 0 {
		list = providers.Presets()
	}
	resolved, err := roles.ResolveFallbackModels(list, runCfg, s.Config.Lang)
	if err != nil {
		return nil
	}
	out := make([]FallbackLLM, 0, len(resolved))
	for _, fb := range resolved {
		if strings.EqualFold(strings.TrimSpace(fb.Provider), strings.TrimSpace(runCfg.Provider)) &&
			SameEndpointURL(fb.BaseURL, runCfg.BaseURL) &&
			strings.TrimSpace(fb.Model) == strings.TrimSpace(runCfg.Model) {
			continue
		}
		switch {
		case s.resolveFallbackKey != nil:
			fb.APIKey = s.resolveFallbackKey(string(role), fb, runCfg.APIKey, runCfg.Provider, runCfg.BaseURL)
		case s.resolveAPIKey != nil:
			fb.APIKey = s.resolveAPIKey(string(role), fb)
		case strings.EqualFold(fb.Provider, runCfg.Provider) && SameEndpointURL(fb.BaseURL, runCfg.BaseURL):
			fb.APIKey = runCfg.APIKey
		default:
			fb.APIKey = ""
		}
		if strings.TrimSpace(fb.APIKey) != "" {
			security.RegisterSecret(fb.APIKey)
		}
		var preset providers.Provider
		hasPreset := false
		if id := strings.TrimSpace(fb.ProviderID); id != "" {
			for _, p := range list {
				if strings.EqualFold(p.ID, id) {
					preset, hasPreset = p, true
					break
				}
			}
		}
		if !hasPreset {
			preset, hasPreset = providers.MatchIn(list, fb.Provider, fb.BaseURL)
		}
		if hasPreset && preset.NeedsKey && strings.TrimSpace(fb.APIKey) == "" && s.llmFactory == nil {
			continue
		}
		var client LlmLike
		if s.llmFactory != nil {
			client = s.llmFactory(role, fb.Model)
		} else {
			client = s.buildLLM(role, fb)
		}
		if client == nil {
			continue
		}
		ref := strings.TrimSpace(fb.ProviderID)
		if ref == "" {
			ref = providers.Ref(list, fb.Provider, fb.BaseURL)
		}
		label := strings.TrimSpace(fb.Model)
		if ref != "" {
			label = ref + "/" + label
		}
		out = append(out, FallbackLLM{
			Provider:        fb.Provider,
			Model:           fb.Model,
			ReasoningEffort: fb.ReasoningEffort,
			Label:           security.Redact(label),
			LLM:             client,
		})
	}
	return out
}

func (s *AgentSystem) llmFor(role RoleName) LlmLike {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cached, ok := s.llms[role]; ok {
		return cached
	}
	base := roles.RoleConfig{}
	if rc := s.Roles.Role(string(role)); rc != nil {
		base = *rc
	}
	client := s.buildLLM(role, base)
	s.llms[role] = client
	return client
}

// llmForSession возвращает LLM роли с учётом session-level переопределений активной ветки.
func (s *AgentSystem) llmForSession(role RoleName, sessionID string) LlmLike {
	base := roles.RoleConfig{}
	if rc := s.Roles.Role(string(role)); rc != nil {
		base = *rc
	}
	cfg, overridden := s.applySessionSettings(role, base, sessionID)
	if !overridden {
		return s.llmFor(role)
	}
	return s.buildLLM(role, cfg)
}

// emitEvent отправляет событие в s.onEvent под общим мьютером событий AgentSystem.
func (s *AgentSystem) emitEvent(ev AgentEvent) {
	if s.onEvent == nil {
		return
	}
	s.eventMu.Lock()
	defer s.eventMu.Unlock()
	s.onEvent(ev)
}

func (s *AgentSystem) delegateTool(parentSessionID string, depth int, caller RoleName, workspaces []string) tools.Tool {
	callerCfg := s.Roles.Role(string(caller))
	delegateTo := []string{}
	if callerCfg != nil {
		delegateTo = append(delegateTo, callerCfg.DelegateTo...)
	}
	enumJSON, err := json.Marshal(delegateTo)
	if err != nil {
		enumJSON = []byte("[]")
	}
	parameters := fmt.Sprintf(`{"type":"object","properties":{"agent":{"type":"string","enum":%s,"description":"Роль субагента"},"description":{"type":"string","description":"Краткое описание поручения (заголовок сессии субагента)"},"prompt":{"type":"string","description":"Полное поручение субагенту"}},"required":["agent","description","prompt"]}`, enumJSON)
	allowedText := strings.Join(delegateTo, ", ")
	if allowedText == "" {
		allowedText = "нет"
	}
	return tools.Tool{
		Name:          roles.DelegateToolName,
		ExecutionMode: "sequential",
		Description: fmt.Sprintf("Запустить субагента с чистым контекстом и вернуть его финальный отчёт. Доступные роли: %s. "+
			"В prompt передай полное самодостаточное поручение: цель, файлы, ограничения, ожидаемый результат. "+
			"Независимые поручения read-only субагентам без shell_exec (например explore) можно вызывать несколькими вызовами delegate в одном ответе — они выполняются параллельно (не более 4 одновременно).", allowedText),
		Parameters: []byte(parameters),
		Execute: func(ctx context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
			agentArg, _ := tools.StringArg(args, "agent")
			description, _ := tools.StringArg(args, "description")
			prompt, _ := tools.StringArg(args, "prompt")
			description = strings.TrimSpace(description)
			prompt = strings.TrimSpace(prompt)
			agentArg = strings.TrimSpace(agentArg)

			if callerCfg == nil || !callerCfg.CanDelegate {
				return "", fmt.Errorf("delegate: роль %q не может делегировать", caller)
			}
			targetCfg := s.Roles.Role(agentArg)
			if targetCfg == nil {
				return "", fmt.Errorf("delegate: недопустимая роль %q (доступны: %s)", agentArg, allowedText)
			}
			allowed := false
			for _, name := range delegateTo {
				if name == agentArg {
					allowed = true
					break
				}
			}
			if !allowed {
				return "", fmt.Errorf("delegate: роль %q недоступна для делегирования из %q (доступны: %s)", agentArg, caller, allowedText)
			}
			if description == "" || prompt == "" {
				return "", errors.New("delegate: требуются непустые description и prompt")
			}
			if depth >= s.Roles.MaxDelegationDepth {
				return "", fmt.Errorf("delegate: превышена максимальная глубина делегирования (%d)", s.Roles.MaxDelegationDepth)
			}
			// Слот субагента занимается ДО CreateSession: при отмене ctx ожидание не
			// оставляет пустых дочерних сессий в Storage.
			// Вложенный delegate из уже занятого слота subSem не берёт второй слот того же
			// пула: иначе при большой глубине/параллельных ветках держатели всех слотов ждут
			// слоты друг у друга (pool starvation deadlock). Вся ветвь учитывается слотом предка.
			releaseSem := func() {}
			if ctx.Value(subSemHeldKey{}) != s {
				rel, semErr := s.acquireSubagentSem(ctx)
				if semErr != nil {
					return "", semErr
				}
				releaseSem = rel
				ctx = context.WithValue(ctx, subSemHeldKey{}, s)
			}
			defer releaseSem()

			childRole := RoleName(agentArg)
			safeDescription := security.Redact(description)
			child, err := s.Storage.CreateSession(fsutil.CutRunes(safeDescription, 80), agentArg, parentSessionID)
			if err != nil {
				return "", err
			}
			base := AgentEvent{
				Role:            caller,
				Agent:           childRole,
				Description:     safeDescription,
				SessionID:       child.ID,
				ParentSessionID: parentSessionID,
			}
			emitStart := base
			emitStart.Type = EventSubagentStart
			s.emitEvent(emitStart)

			outcome, runErr := s.Run(ctx, childRole, prompt, RunOptions{
				SessionID:     child.ID,
				Depth:         depth + 1,
				WorkspaceDirs: append([]string(nil), workspaces...),
				// Снапшоты субагента идут в чекпоинт корневого хода родителя; у
				// ephemeral-хода (--no-session) группа выключена (пустые поля tctx).
				turnGroup: &turnGroup{
					rootSessionID: tctx.RootSessionID,
					turnID:        tctx.TurnID,
					baseLeafID:    tctx.TurnBaseLeafID,
					enabled:       tctx.RootSessionID != "" && tctx.TurnID != "",
				},
			})
			if runErr != nil {
				message := security.Redact(runErr.Error())
				emitEnd := base
				emitEnd.Type = EventSubagentEnd
				emitEnd.OK = false
				emitEnd.Error = message
				s.emitEvent(emitEnd)
				return fmt.Sprintf("Error: субагент %s завершился с ошибкой: %s", childRole, message), nil
			}
			emitEnd := base
			emitEnd.Type = EventSubagentEnd
			emitEnd.OK = true
			emitEnd.StopReason = outcome.StopReason
			s.emitEvent(emitEnd)
			if outcome.StopReason == StopMaxSteps {
				note := fmt.Sprintf("[субагент %s: достигнут лимит шагов (%d)]", childRole, targetCfg.MaxSteps)
				if outcome.Text != "" {
					return note + "\n" + outcome.Text, nil
				}
				return note, nil
			}
			if outcome.StopReason == StopBudget {
				note := i18n.T(i18n.Normalize(s.Config.Lang), "agent.subagentBudgetNote", string(childRole))
				if outcome.Text != "" {
					return note + "\n" + outcome.Text, nil
				}
				return note, nil
			}
			if outcome.Text == "" {
				return fmt.Sprintf("(субагент %s не вернул текстовый ответ)", childRole), nil
			}
			return outcome.Text, nil
		},
	}
}

// dedupeWorkspaces очищает и дедуплицирует пути рабочих корней.
func dedupeWorkspaces(list []string) []string {
	out := make([]string, 0, len(list))
	seen := map[string]bool{}
	for _, raw := range list {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		key := filepath.Clean(raw)
		if runtime.GOOS == "windows" {
			key = strings.ToLower(key)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, raw)
	}
	return out
}

// effectiveWorkspaces определяет рабочие корни хода: RunOptions.WorkspaceDirs (список родителя при
// делегировании) → иначе EffectiveWorkspaces сессии, причём явный workspace (--workspace/ARES_WORKSPACE)
// ставится первым и хранилище дополняет его → fallback (WorkspaceDir/RootDir).
func (s *AgentSystem) effectiveWorkspaces(optsDirs []string, sessionID, fallback string, workspaceExplicit bool) []string {
	if list := dedupeWorkspaces(optsDirs); len(list) > 0 {
		return list
	}
	stored := []string{}
	if s.Storage != nil && sessionID != "" {
		if effective, err := s.Storage.EffectiveWorkspaces(sessionID); err == nil {
			stored = dedupeWorkspaces(effective)
		}
	}
	var list []string
	switch {
	case workspaceExplicit:
		list = dedupeWorkspaces(append([]string{fallback}, stored...))
	case len(stored) > 0:
		list = stored
	default:
		list = dedupeWorkspaces([]string{fallback})
	}
	if len(list) == 0 {
		list = []string{fallback}
	}
	return list
}

// extraWorkspacesPromptLine — локализованная строка о дополнительных workspace'ах сессии.
func extraWorkspacesPromptLine(workspaces []string, lang string) string {
	if len(workspaces) <= 1 {
		return ""
	}
	extra := strings.Join(workspaces[1:], "; ")
	if i18n.Normalize(lang) == i18n.LangRU {
		return "- Дополнительные workspaces сессии: " + extra
	}
	return "- Additional session workspaces: " + extra
}

const (
	contextFileName        = "AGENTS.md"
	contextFileMaxBytes    = 32 * 1024
	contextTotalMaxBytes   = 96 * 1024
	contextTruncatedMarker = "\n…(truncated)"
)

// cutUTF8 обрезает s до maxBytes, не разрывая UTF-8 руну.
func cutUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

// readContextFile читает не более maxBytes+1 байт обычного (не symlink) файла; иначе пустая строка.
func readContextFile(path string, maxBytes int) string {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, int64(maxBytes)+1))
	if err != nil {
		return ""
	}
	return string(data)
}

// contextFilePromptBlocks собирает секции системного промпта из <workspace>/AGENTS.md
// (в порядке workspaces, с общей квотой contextTotalMaxBytes).
func contextFilePromptBlocks(workspaces []string, lang string) []string {
	if len(workspaces) == 0 {
		return nil
	}
	ru := i18n.Normalize(lang) == i18n.LangRU
	remaining := contextTotalMaxBytes
	seen := map[string]bool{}
	var blocks []string
	for _, ws := range workspaces {
		ws = strings.TrimSpace(ws)
		if ws == "" {
			continue
		}
		path := filepath.Join(ws, contextFileName)
		key := filepath.Clean(path)
		if runtime.GOOS == "windows" {
			key = strings.ToLower(key)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		header := "# Workspace instructions: " + path
		if ru {
			header = "# Инструкции из workspace: " + path
		}
		// Минимум для блока — заголовок, перевод строки и хотя бы один байт контента; иначе не читаем файл.
		if remaining <= len(header)+2 {
			continue
		}
		content := strings.TrimSpace(readContextFile(path, contextFileMaxBytes))
		if content == "" {
			continue
		}
		truncated := false
		if len(content) > contextFileMaxBytes {
			content = cutUTF8(content, contextFileMaxBytes)
			truncated = true
		}
		budgetContent := remaining - len(header) - 1
		if len(content) > budgetContent {
			if budgetContent <= len(contextTruncatedMarker) {
				continue // этот файл не влезает даже с маркером — пробуем следующие
			}
			content = cutUTF8(content, budgetContent-len(contextTruncatedMarker))
			if content == "" {
				continue
			}
			truncated = true
		} else if truncated && len(content)+len(contextTruncatedMarker) > budgetContent {
			if budgetContent <= len(contextTruncatedMarker) {
				continue
			}
			content = cutUTF8(content, budgetContent-len(contextTruncatedMarker))
			if content == "" {
				continue
			}
		}
		block := header + "\n" + content
		if truncated {
			block += contextTruncatedMarker
		}
		if len(block) > remaining {
			continue
		}
		remaining -= len(block)
		blocks = append(blocks, block)
	}
	return blocks
}

// overflowRecoveryInstructions — инструкция для сжатия контекста при переполнении окна модели.
func overflowRecoveryInstructions(lang string) string {
	if i18n.Normalize(lang) == i18n.LangRU {
		return "Восстановление после переполнения контекста: сожми старую часть истории, сохрани последние сообщения и текущее состояние задачи."
	}
	return "Context overflow recovery: summarize older context, keep recent messages and the current task state."
}

// Run запускает роль в сессии (существующей или новой) до финального ответа или лимита шагов.
func (s *AgentSystem) Run(ctx context.Context, role RoleName, input string, opts RunOptions) (*RunOutcome, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if s.Config == nil || s.Storage == nil || s.Roles == nil {
		return nil, errors.New("AgentSystem не инициализирован (нужны Config, Roles и Storage)")
	}
	// Отменённый ход не создаёт сессию, не берёт turn lock и не собирает промпт.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// ~/.ares/src могли установить в этой же сессии (evolution_setup install sources):
	// подхватываем repo-root со следующего хода без перезапуска ARES.
	// Явный opts.RootDir (изолированный прогон) запрещает подмену корня.
	if strings.TrimSpace(opts.RootDir) == "" {
		s.upgradeRootDir()
	}
	roleCfg := s.Roles.Role(string(role))
	if roleCfg == nil {
		return nil, fmt.Errorf("неизвестная роль %q (доступны: %s)", role, strings.Join(s.Roles.Order, ", "))
	}
	depth := opts.Depth

	// Секреты не должны попасть в хранилище ни через заголовок, ни через текст поручения/пользователя.
	safeInput := security.Redact(input)

	var session *storage.Session
	if opts.Ephemeral {
		title := opts.Title
		if strings.TrimSpace(title) == "" {
			title = MakeSessionTitle(safeInput, 60)
		}
		// Только в памяти: никаких записей в хранилище (session.ID пуст).
		session = &storage.Session{Title: security.Redact(title), Role: string(role)}
	} else if opts.SessionID != "" {
		found, err := s.Storage.GetSession(opts.SessionID)
		if err != nil {
			return nil, err
		}
		if found == nil {
			return nil, fmt.Errorf("Сессия %q не найдена", opts.SessionID)
		}
		if found.Role != string(role) {
			return nil, fmt.Errorf("Сессия %q принадлежит роли %q, её нельзя запустить как %q", found.ID, found.Role, role)
		}
		session = found
	} else {
		title := opts.Title
		if strings.TrimSpace(title) == "" {
			title = MakeSessionTitle(safeInput, 60)
		}
		title = security.Redact(title)
		created, err := s.Storage.CreateSession(title, string(role), "")
		if err != nil {
			return nil, err
		}
		session = &created
	}

	// Межпроцессный лок хода: второй процесс не перезапишет activity-метку и LeafID сессии.
	// release зарегистрирован ПЕРВЫМ — по LIFO сработает ПОСЛЕДНИМ, после снятия метки активности.
	// ephemeral-сессии в хранилище не пишутся и лок не берут.
	if !opts.Ephemeral && session.ID != "" {
		releaseTurnLock, lockErr := s.Storage.AcquireSessionTurnLock(session.ID)
		if lockErr != nil {
			return nil, lockErr
		}
		defer releaseTurnLock()
		defer s.startSessionActivity(session.ID)()
	}

	// Стабильный x-opencode-session на весь запуск (включая авто-сжатие и субагентов).
	ctx = withLLMSession(ctx, session.ID)

	emit := func(event AgentEvent) {
		// Субагенты не шлют потоковые дельты в общий UI-поток родителя: в TUI один streamIdx
		// на сессию, и параллельные субагенты склеили бы дельты в чужие блоки. Полный текст
		// каждого ответа субагента доставляется атомарным EventAssistantText (loop.go).
		if depth > 0 && event.Type == EventAssistantDelta {
			return
		}
		s.eventMu.Lock()
		defer s.eventMu.Unlock()
		if s.onEvent != nil {
			s.onEvent(event)
		}
		if opts.OnEvent != nil {
			opts.OnEvent(event)
		}
	}

	// Один согласованный снимок ToolContext на весь ход: upgradeRootDir() следующего
	// параллельного Run не меняет RootDir/WorkspaceDir под руками текущего хода.
	ctxSnap := s.toolContextSnapshot()
	if strings.TrimSpace(opts.RootDir) != "" {
		// Явный корень хода: инструменты, промпт и workspace-фолбэк видят один RootDir.
		ctxSnap.RootDir = opts.RootDir
	}
	fallbackWorkspace := ctxSnap.WorkspaceDir
	if strings.TrimSpace(fallbackWorkspace) == "" {
		fallbackWorkspace = ctxSnap.RootDir
	}
	workspaces := s.effectiveWorkspaces(opts.WorkspaceDirs, session.ID, fallbackWorkspace, ctxSnap.WorkspaceExplicit)
	effectiveWorkspace := workspaces[0]

	// Группа снапшотов файлов хода: у корневого хода — один чекпоинт
	// (turnID + BaseLeafID до user-сообщения хода); субагенты наследуют turnGroup
	// родителя. Ephemeral (--no-session), пустой DataDir — снапшоты выключены.
	var group *turnGroup
	if opts.turnGroup != nil {
		g := *opts.turnGroup
		g.enabled = g.enabled && !opts.Ephemeral
		group = &g
	} else {
		baseLeaf := ""
		enabled := false
		if !opts.Ephemeral && session != nil && strings.TrimSpace(session.ID) != "" && s.Storage != nil && strings.TrimSpace(ctxSnap.DataDir) != "" {
			enabled = true
			baseLeaf = session.LeafID
			// Свежий LeafID под уже взятым turn lock (до user-сообщения хода).
			if fresh, err := s.Storage.GetSession(session.ID); err == nil && fresh != nil {
				baseLeaf = fresh.LeafID
			}
		}
		group = &turnGroup{rootSessionID: session.ID, turnID: fsutil.RandomHex(8), baseLeafID: baseLeaf, enabled: enabled}
	}

	registry := tools.NewRegistry()
	for _, tool := range s.Roles.ToolsForRole(string(role), s.Tools) {
		_ = registry.Register(tool) // дубликаты имён не должны ронять запуск
	}
	// delegate — только роли с can_delegate и только на глубине < max_delegation_depth.
	if roleCfg.CanDelegate && depth < s.Roles.MaxDelegationDepth {
		_ = registry.Register(s.delegateTool(session.ID, depth, role, workspaces))
	}
	// Токены JSON-схем инструментов, реально отправляемых модели (учитываются в авто-компакции).
	toolsTokens := estimateToolDefsTokens(registry.Definitions())

	extraLines := []string{}
	if line := extraWorkspacesPromptLine(workspaces, s.Config.Lang); line != "" {
		extraLines = append(extraLines, line)
	}
	if line := s.skillsPromptLine(effectiveWorkspace); line != "" {
		extraLines = append(extraLines, line)
	}
	extraPrompts := append([]string(nil), s.extraPrompts...)
	extraPrompts = append(extraPrompts, contextFilePromptBlocks(workspaces, s.Config.Lang)...)
	systemPrompt := roles.BuildSystemPrompt(s.Roles, string(role), roles.PromptOptions{
		RootDir:       ctxSnap.RootDir,
		WorkspaceDir:  effectiveWorkspace,
		KnowledgeDir:  ctxSnap.KnowledgeDir,
		RepoInfo:      s.repoPromptLine(ctx),
		TaskInfo:      s.taskPromptInfo(session.ID),
		ExtraLines:    extraLines,
		VolatileLines: []string{s.evolutionPromptLine(ctx)},
		Lang:          s.Config.Lang,
		Evolution:     config.IsRepoDir(ctxSnap.RootDir),
		ExtraPrompts:  extraPrompts,
	})
	// Авто-память knowledge: только корневой не-ephemeral ход (субагенты и --no-session — без
	// блока); best-effort — ошибки чтения базы знаний не валят ход. Блок идёт последним в
	// системном промпте, в историю сообщений Storage не пишется.
	if s.Config.KnowledgeAutoContext && depth == 0 && !opts.Ephemeral && strings.TrimSpace(ctxSnap.KnowledgeDir) != "" && strings.TrimSpace(input) != "" {
		if notes, kerr := knowledge.New(ctxSnap.KnowledgeDir).SearchRelevantCtx(ctx, input, knowledgeContextMaxNotes); kerr == nil && len(notes) > 0 {
			if kb := buildKnowledgeContextBlock(notes, s.Config.Lang, knowledgeContextMaxRunes); kb != "" {
				systemPrompt = strings.TrimRight(systemPrompt, "\n") + "\n\n" + kb
			}
		}
	}
	// Отмена во время сборки промпта → быстрый возврат ctx-ошибки без вызова LLM.
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	runCfg, overridden := s.applySessionSettings(role, *roleCfg, session.ID)

	// Эффективное окно контекста: окно модели у провайдера (ContextWindowLookup) главнее всего;
	// без него — ContextWindowFallback (явный ARES_CONTEXT_WINDOW или окно модели из справочника:
	// встроенные пресеты + models.json), иначе Config.ContextWindow (явное или 128000).
	// Провайдера не опрашиваем при выключенном ARES_MODEL_CONTEXT_DETECT, LLMFactory (тесты)
	// и ephemeral-ходе. Детект идёт ДО buildLLM: он заполняет кэш лимитов (context+output),
	// которым buildLLM клампит maxTokens.
	contextWindow := s.Config.ContextWindow
	if s.contextWindowFallback != nil {
		if w := s.contextWindowFallback(runCfg.Provider, runCfg.BaseURL, runCfg.Model); w > 0 {
			contextWindow = w
		}
	}
	if s.Config.ModelContextDetect && s.llmFactory == nil && !opts.Ephemeral && s.contextWindowLookup != nil && strings.TrimSpace(runCfg.Model) != "" {
		if w, ok := s.contextWindowLookup(ctx, runCfg.Provider, runCfg.BaseURL, runCfg.APIKey, runCfg.Model); ok && w > 0 {
			contextWindow = w
		}
	}

	llmClient := s.llmFor(role)
	if overridden {
		llmClient = s.buildLLM(role, runCfg)
	}

	var history []llm.Message
	if !opts.Ephemeral {
		var err error
		history, err = s.Storage.GetMessages(session.ID)
		if err != nil {
			return nil, err
		}
		history, err = s.maybeAutoCompact(ctx, session.ID, systemPrompt, history, contextWindow, toolsTokens)
		if err != nil {
			return nil, err
		}
	}

	runCtx := ctxSnap
	runCtx.Role = string(role)
	runCtx.SessionID = session.ID
	runCtx.WorkspaceDir = effectiveWorkspace
	runCtx.WorkspaceDirs = append([]string(nil), workspaces...)
	runCtx.AskUser = opts.AskUser
	runCtx.AskPermission = opts.AskPermission
	// Поля группы снапшотов всегда перезаписываются (наследованный ctxSnap не
	// должен протаскивать чужой TurnID в ход без группы).
	runCtx.RootSessionID = ""
	runCtx.TurnID = ""
	runCtx.TurnBaseLeafID = ""
	if group != nil && group.enabled {
		runCtx.RootSessionID = group.rootSessionID
		runCtx.TurnID = group.turnID
		runCtx.TurnBaseLeafID = group.baseLeafID
	}
	// Diff-событие идёт только в UI-события (модель получает прежний краткий
	// результат тула; в Storage.AddMessage file_diff не пишется).
	runCtx.ReportDiff = func(rep tools.FileDiffReport) {
		emit(AgentEvent{
			Type:   EventFileDiff,
			Role:   role,
			Name:   security.Redact(rep.Path),
			Result: security.Redact(rep.Diff),
			OK:     true,
		})
	}
	onMessage := func(message llm.Message) error {
		return s.Storage.AddMessage(session.ID, message)
	}
	onUsage := func(rec llm.UsageRecord) {
		_ = s.Storage.AddUsage(session.ID, rec)
	}
	if opts.Ephemeral {
		onMessage = func(llm.Message) error { return nil }
		onUsage = func(llm.UsageRecord) {}
	}
	// Межшаговая авто-компакция: PrepareRequest вызывается loop.go перед каждым LLM-запросом
	// (в т.ч. между шагами одного хода). Счётчики локальны для Run (не поля AgentSystem —
	// параллельные сессии не пересекаются). Не больше 3 попыток сжатия за ход в сумме,
	// включая неудачные (сбой сводки тоже тратит попытку, иначе сломанная модель сводки
	// вызывалась бы на каждом шаге); повторная попытка — только когда контекст снова вырос
	// относительно оценки после прошлого успешного сжатия (used > lastCompactTokens) и снова
	// выше порога. Best-effort: ошибки сжатия/перечитывания истории не валят ход.
	measure := func(ms []llm.Message) int { return estimateHistoryTokens(ms) + toolsTokens }
	lastCompactTokens := 0
	midTurnCompacts := 0
	midTurnAttempts := 0
	prepRequests := 0
	midTurnPrepare := func(prepCtx context.Context, messages []llm.Message) ([]llm.Message, error) {
		baseMsgs := messages
		prepRequests++
		// Первый запрос хода уже прошёл предшаговую компакцию — межшаговая только после шага.
		if prepRequests > 1 && !opts.Ephemeral && strings.TrimSpace(session.ID) != "" && s.Storage != nil && midTurnCompacts < 3 && midTurnAttempts < 3 && contextWindow > 0 {
			threshold := autoCompactThreshold(contextWindow, s.Config.CompactReserve)
			used := measure(messages)
			if threshold > 0 && used > threshold && (lastCompactTokens == 0 || used > lastCompactTokens) {
				if hist, histErr := s.Storage.GetMessages(session.ID); histErr == nil {
					midTurnAttempts++
					newHist, compactErr := s.maybeAutoCompact(prepCtx, session.ID, systemPrompt, hist, contextWindow, toolsTokens)
					compacted := compactErr == nil && (len(newHist) != len(hist) ||
						(len(newHist) > 0 && len(hist) > 0 && newHist[0].Content != hist[0].Content))
					if compacted {
						midTurnCompacts++
						baseMsgs = append([]llm.Message{{Role: "system", Content: systemPrompt}}, sanitizeHistory(newHist)...)
						lastCompactTokens = measure(baseMsgs)
					}
				}
			}
		}
		if s.prepareRequest != nil {
			next, err := s.prepareRequest(prepCtx, baseMsgs)
			if err != nil {
				return nil, err
			}
			if next != nil {
				return next, nil
			}
		}
		return baseMsgs, nil
	}
	// Лимит стоимости корневого хода: max_cost_usd роли > глобальный ARES_MAX_COST_USD (0 — без лимита).
	// Вложенный субагент получает уже созданный трекер родителя из ctx — его лимит не переопределяется.
	maxCostUSD := roleCfg.MaxCostUSD
	if maxCostUSD <= 0 {
		maxCostUSD = s.Config.MaxCostUSD
	}
	result, err := RunAgent(ctx, RunAgentOptions{
		Role:             role,
		Lang:             s.Config.Lang,
		LLM:              llmClient,
		Fallbacks:        s.buildFallbackLLMs(role, runCfg),
		Registry:         registry,
		Ctx:              runCtx,
		SystemPrompt:     systemPrompt,
		MaxSteps:         roleCfg.MaxSteps,
		MaxCostUSD:       maxCostUSD,
		History:          history,
		Images:           opts.Images,
		SessionID:        session.ID,
		Provider:         runCfg.Provider,
		Model:            runCfg.Model,
		ReasoningEffort:  runCfg.ReasoningEffort,
		OnEvent:          emit,
		OnMessage:        onMessage,
		OnUsage:          onUsage,
		Queue:            opts.Queue,
		SteeringMode:     config.NormalizeQueuePollMode(s.Config.SteeringMode),
		FollowUpMode:     config.NormalizeQueuePollMode(s.Config.FollowUpMode),
		ToolExecution:    config.NormalizeToolExecution(s.Config.ToolExecution),
		ParallelSafeCall: buildParallelSafeDelegatePredicate(role, s.Roles, s.Tools),
		BeforeToolCall:   s.composePermissionHook(role, roleCfg),
		AfterToolCall:    s.afterToolCall,
		PrepareRequest:   midTurnPrepare,
		FinishTurn:       s.finishTurn,
		MaxRetries:       s.Config.LLMRetries,
		RecoverOverflow: func(ctx context.Context) ([]llm.Message, error) {
			if strings.TrimSpace(session.ID) == "" {
				return nil, errors.New(i18n.T(i18n.Normalize(s.Config.Lang), "agent.recovery.noSession"))
			}
			if _, err := s.CompactSession(ctx, session.ID, overflowRecoveryInstructions(s.Config.Lang)); err != nil {
				return nil, err
			}
			return s.Storage.GetMessages(session.ID)
		},
	}, safeInput)
	if err != nil {
		return nil, err
	}

	text := ""
	for _, message := range result.Messages {
		if message.Role == "assistant" && strings.TrimSpace(message.Content) != "" {
			text = message.Content
		}
	}
	return &RunOutcome{
		SessionID:  session.ID,
		StopReason: result.StopReason,
		Steps:      result.Steps,
		Text:       text,
	}, nil
}
