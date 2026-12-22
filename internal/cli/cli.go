// Package cli — консольный интерфейс ARES: headless run, справка, версия.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"ares/integrations"
	"ares/internal/agent"
	"ares/internal/buildinfo"
	"ares/internal/config"
	"ares/internal/fsutil"
	"ares/internal/i18n"
	"ares/internal/roles"
	"ares/internal/security"
	"ares/internal/setup"
	"ares/internal/storage"
	"ares/internal/tools"
	"ares/internal/tools/builtin"
)

func helpText() string {
	return i18n.T(i18n.Lang(), "cli.help")
}

func t(key string, args ...any) string {
	return i18n.T(i18n.Lang(), key, args...)
}

// Run выполняет CLI-команду и возвращает код выхода.
func Run(args []string) int {
	// .env загружается до обработки команд (включая --help и запуск без аргументов),
	// чтобы ARES_LANG из .env влиял и на справку/подсказки.
	rootDir := config.FindRootDir()
	if err := config.LoadDotEnv(rootDir); err != nil {
		fmt.Fprintf(os.Stderr, i18n.T(i18n.Lang(), "cli.warn.prefix")+"\n", security.Redact(err.Error()))
	}
	if len(args) == 0 {
		return defaultInterface()
	}
	switch args[0] {
	case "--help", "-h", "help":
		fmt.Println(helpText())
		return 0
	case "--version", "-v", "version":
		fmt.Println(versionText())
		return 0
	case "run":
		return runHeadless(args[1:])
	case "roles":
		return runRoles(args[1:])
	case "setup":
		return runSetup(args[1:])
	case "projects":
		return runProjects(args[1:])
	case "web":
		fmt.Println(t("cli.web.next"))
		return 0
	default:
		fmt.Fprintf(os.Stderr, t("cli.error.unknownCommand")+"\n\n", args[0])
		fmt.Println(helpText())
		return 1
	}
}

func versionText() string {
	info := buildinfo.Resolve(context.Background(), config.FindRootDir())
	orDash := func(s string) string {
		if strings.TrimSpace(s) == "" {
			return "—"
		}
		return s
	}
	return strings.Join([]string{
		"Version: " + orDash(info.Version),
		"Commit: " + orDash(info.Commit),
		"Repository: " + orDash(security.MaskURL(info.Repository)),
		"Upstream: " + orDash(security.MaskURL(info.Upstream)),
	}, "\n")
}

func defaultInterface() int {
	version := buildinfo.Resolve(context.Background(), config.FindRootDir()).Version
	fmt.Println("ARES " + version)
	fmt.Println(t("cli.default.tui"))
	fmt.Println(t("cli.default.runHint"))
	fmt.Println(t("cli.default.helpHint"))
	return 0
}

func buildTools() []tools.Tool {
	list := make([]tools.Tool, 0, 16)
	list = append(list, builtin.KnowledgeTools()...)
	list = append(list, builtin.SelfTools()...)
	list = append(list, builtin.ShellTool())
	list = append(list, builtin.WorkspaceTools()...)
	list = append(list, builtin.UsageStatsTool())
	list = append(list, builtin.WebFetchTool())
	list = append(list, builtin.ProjectsTools()...)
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

func printEvent(event agent.AgentEvent) {
	tag := "[" + string(event.Role) + "]"
	switch event.Type {
	case agent.EventAssistantText:
		fmt.Printf("\n%s %s\n", tag, event.Text)
	case agent.EventToolStart:
		argsJSON, err := json.Marshal(event.Arguments)
		if err != nil {
			argsJSON = []byte(fmt.Sprint(event.Arguments))
		}
		fmt.Printf("\n%s → %s %s\n", tag, event.Name, fsutil.Truncate(string(argsJSON), 300))
	case agent.EventToolResult:
		fmt.Printf("  %s ↳ %s\n", tag, strings.ReplaceAll(fsutil.Truncate(event.Result, 400), "\n", "\n    "))
	case agent.EventSubagentStart:
		fmt.Println(t("event.subagentStart", tag, event.Agent, event.Description, event.SessionID))
	case agent.EventSubagentEnd:
		if event.OK {
			if event.StopReason == agent.StopMaxSteps {
				fmt.Println(t("event.subagentEndLimit", tag, event.Agent, event.SessionID))
			} else {
				fmt.Println(t("event.subagentEndDone", tag, event.Agent, event.SessionID))
			}
		} else {
			msg := event.Error
			if msg == "" {
				msg = "unknown"
			}
			fmt.Println(t("event.subagentEndError", tag, event.Agent, msg, event.SessionID))
		}
	case agent.EventDone:
		if event.StopReason == agent.StopMaxSteps {
			fmt.Printf(t("event.doneLimit")+"\n", tag, event.Steps)
		} else {
			fmt.Printf(t("event.doneFinal")+"\n", tag, event.Steps)
		}
	case agent.EventError:
		fmt.Fprintf(os.Stderr, t("event.error")+"\n", tag, event.Message)
	}
}

func runHeadless(rest []string) int {
	var sessionID, modelFlag, providerFlag, workspaceFlag, taskFileFlag string
	projectFlags := []string{}
	taskParts := []string{}
	for i := 0; i < len(rest); i++ {
		arg := rest[i]
		needValue := func(name string) (string, bool) {
			if i+1 >= len(rest) || rest[i+1] == "" {
				fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", t("cli.error.flagValue", name))
				return "", false
			}
			i++
			return rest[i], true
		}
		switch {
		case arg == "--session":
			v, ok := needValue("--session")
			if !ok {
				return 1
			}
			sessionID = v
		case strings.HasPrefix(arg, "--session="):
			sessionID = strings.TrimPrefix(arg, "--session=")
			if sessionID == "" {
				fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", t("cli.error.sessionMissing"))
				return 1
			}
		case arg == "--model":
			v, ok := needValue("--model")
			if !ok {
				return 1
			}
			modelFlag = v
		case strings.HasPrefix(arg, "--model="):
			modelFlag = strings.TrimPrefix(arg, "--model=")
			if strings.TrimSpace(modelFlag) == "" {
				fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", t("cli.error.emptyModel"))
				return 1
			}
		case arg == "--provider":
			v, ok := needValue("--provider")
			if !ok {
				return 1
			}
			providerFlag = v
		case strings.HasPrefix(arg, "--provider="):
			providerFlag = strings.TrimSpace(strings.TrimPrefix(arg, "--provider="))
			if providerFlag == "" {
				fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", t("cli.error.flagValue", "--provider"))
				return 1
			}
		case arg == "--workspace":
			v, ok := needValue("--workspace")
			if !ok {
				return 1
			}
			workspaceFlag = v
		case strings.HasPrefix(arg, "--workspace="):
			workspaceFlag = strings.TrimSpace(strings.TrimPrefix(arg, "--workspace="))
			if workspaceFlag == "" {
				fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", t("cli.error.flagValue", "--workspace"))
				return 1
			}
		case arg == "--task-file":
			v, ok := needValue("--task-file")
			if !ok {
				return 1
			}
			taskFileFlag = v
		case strings.HasPrefix(arg, "--task-file="):
			taskFileFlag = strings.TrimSpace(strings.TrimPrefix(arg, "--task-file="))
			if taskFileFlag == "" {
				fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", t("cli.error.flagValue", "--task-file"))
				return 1
			}
		case arg == "--project":
			v, ok := needValue("--project")
			if !ok {
				return 1
			}
			projectFlags = append(projectFlags, v)
		case strings.HasPrefix(arg, "--project="):
			v := strings.TrimPrefix(arg, "--project=")
			if strings.TrimSpace(v) == "" {
				fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", t("cli.error.flagValue", "--project"))
				return 1
			}
			projectFlags = append(projectFlags, v)
		case arg == "--help" || arg == "-h":
			fmt.Println(helpText())
			return 0
		default:
			taskParts = append(taskParts, arg)
		}
	}
	positionalTask := strings.TrimSpace(strings.Join(taskParts, " "))
	if positionalTask == "" && taskFileFlag == "" {
		fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", t("cli.error.taskRequired"))
		return 1
	}

	rootDir := config.FindRootDir()
	// Если .env отсутствует/пуст — мастер подключения (в терминале) или ошибка с подсказкой ares setup.
	if err := setup.EnsureConfigured(rootDir, os.Stdin, os.Stdout, isTerminal(os.Stdin)); err != nil {
		fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", security.Redact(err.Error()))
		return 1
	}
	if err := config.LoadDotEnv(rootDir); err != nil {
		fmt.Fprintf(os.Stderr, t("cli.warn.prefix")+"\n", security.Redact(err.Error()))
	}
	env := config.OSEnv()
	cfg := config.LoadConfig(env, rootDir)
	toolList := buildTools()
	rolesCfg, err := roles.Load(&cfg, rootDir, env, roles.ToolNames(toolList))
	if err != nil {
		fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", security.Redact(err.Error()))
		return 1
	}
	primary := rolesCfg.Primary
	primaryRole := rolesCfg.Role(primary)
	if modelFlag != "" || providerFlag != "" {
		if err := applyPrimaryOverrides(primaryRole, modelFlag, providerFlag); err != nil {
			fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", security.Redact(err.Error()))
			return 1
		}
	}
	store := storage.New(cfg.DataDir)

	// Проекты из --project (валидируются на существование).
	projectList := make([]storage.Project, 0, len(projectFlags))
	for _, name := range projectFlags {
		name = strings.TrimSpace(name)
		project, err := store.GetProject(name)
		if err != nil {
			fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", security.Redact(err.Error()))
			return 1
		}
		if project == nil {
			fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", t("projects.notFound", name))
			return 1
		}
		projectList = append(projectList, *project)
	}

	// Workspace: явный --workspace/ARES_WORKSPACE > первая папка первого проекта > cwd.
	workspaceRaw := strings.TrimSpace(workspaceFlag)
	if workspaceRaw == "" {
		workspaceRaw = strings.TrimSpace(env["ARES_WORKSPACE"])
	}
	var workspace string
	if workspaceRaw != "" {
		ws, err := resolveWorkspace(workspaceRaw, nil)
		if err != nil {
			fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", security.Redact(err.Error()))
			return 1
		}
		workspace = ws
	} else if len(projectList) > 0 {
		// Путь проекта проверяется той же resolveWorkspace-логикой (существует и является каталогом).
		ws, err := resolveWorkspace(projectList[0].Paths[0], nil)
		if err != nil {
			fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", security.Redact(err.Error()))
			return 1
		}
		workspace = ws
	} else {
		ws, err := resolveWorkspace("", env)
		if err != nil {
			fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", security.Redact(err.Error()))
			return 1
		}
		workspace = ws
	}
	// Если --project не задан, но workspace совпадает с путём зарегистрированного проекта — привязываем его.
	if len(projectList) == 0 {
		allProjects, err := store.ListProjects()
		if err != nil {
			fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", security.Redact(err.Error()))
			return 1
		}
		for _, project := range allProjects {
			for _, path := range project.Paths {
				if samePath(path, workspace) {
					projectList = append(projectList, project)
					break
				}
			}
		}
	}
	projectNames := make([]string, 0, len(projectList))
	for _, project := range projectList {
		projectNames = append(projectNames, project.Name)
	}

	// Текст задачи: --task-file (+ позиционный <task> как уточнение) или позиционный <task>.
	taskText := positionalTask
	source := "manual"
	sourceRef := ""
	if taskFileFlag != "" {
		taskPath, err := resolveTaskFile(taskFileFlag, workspace)
		if err != nil {
			fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", security.Redact(err.Error()))
			return 1
		}
		data, err := os.ReadFile(taskPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", security.Redact(err.Error()))
			return 1
		}
		taskText = string(data)
		if positionalTask != "" {
			taskText = strings.TrimRight(taskText, "\r\n") + "\n\n" + positionalTask
		}
		source = "file"
		sourceRef = taskPath
	}
	safeTaskText := security.Redact(taskText)
	title := agent.MakeSessionTitle(safeTaskText, 60)

	var session *storage.Session
	if sessionID != "" {
		found, err := store.GetSession(sessionID)
		if err != nil {
			fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", security.Redact(err.Error()))
			return 1
		}
		if found == nil {
			fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", t("cli.error.sessionNotFound", sessionID))
			return 1
		}
		if found.Role != primary {
			fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", t("cli.error.sessionRole", found.ID, found.Role, primary))
			return 1
		}
		session = found
	}

	// Задача: при --session продолжаем задачу сессии; иначе создаём новую и связываем с сессией.
	var task *storage.Task
	if session != nil && session.TaskID != "" {
		existing, err := store.GetTask(session.TaskID)
		if err != nil {
			fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", security.Redact(err.Error()))
			return 1
		}
		task = existing
	}
	if task == nil {
		if strings.TrimSpace(safeTaskText) == "" {
			fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", t("cli.error.taskRequired"))
			return 1
		}
		createdTask, err := store.CreateTask(storage.Task{Title: title, Description: safeTaskText, Source: source, SourceRef: sourceRef, Projects: projectNames})
		if err != nil {
			fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", security.Redact(err.Error()))
			return 1
		}
		task = &createdTask
	} else if len(projectFlags) > 0 {
		updated, err := store.SetTaskProjects(task.ID, projectFlags)
		if err != nil {
			fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", security.Redact(err.Error()))
			return 1
		}
		task = updated
	}

	if session == nil {
		created, err := store.CreateSessionWithTask(title, primary, "", task.ID)
		if err != nil {
			fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", security.Redact(err.Error()))
			return 1
		}
		session = &created
	} else if session.TaskID != task.ID {
		// Привязываем задачу и при пустом TaskID, и при устаревшем/битом (файл задачи не найден).
		session.TaskID = task.ID
		if err := store.UpdateSession(*session); err != nil {
			fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", security.Redact(err.Error()))
			return 1
		}
	}
	if err := store.AddTaskSession(task.ID, session.ID); err != nil {
		fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", security.Redact(err.Error()))
		return 1
	}

	tctx := tools.ToolContext{RootDir: rootDir, DataDir: cfg.DataDir, KnowledgeDir: cfg.KnowledgeDir, WorkspaceDir: workspace}
	runInput := safeTaskText
	if strings.TrimSpace(runInput) == "" {
		runInput = security.Redact(task.Description)
	}

	system, err := agent.NewAgentSystem(agent.AgentSystemOptions{
		Config:       &cfg,
		Ctx:          tctx,
		Storage:      store,
		Tools:        toolList,
		Roles:        rolesCfg,
		Env:          env,
		ExtraPrompts: integrations.Prompts(),
		OnEvent:      printEvent,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", security.Redact(err.Error()))
		return 1
	}

	modelParts := make([]string, 0, len(rolesCfg.Order))
	for _, name := range rolesCfg.Order {
		modelParts = append(modelParts, fmt.Sprintf("%s=%s", name, rolesCfg.Role(name).Model))
	}
	fmt.Printf(t("cli.banner")+"\n",
		session.ID, session.Title, primary, primaryRole.Provider, primaryRole.Model, workspace, strings.Join(modelParts, ", "),
	)

	outcome, err := system.Run(context.Background(), agent.RoleName(primary), runInput, agent.RunOptions{SessionID: session.ID})
	if err == nil && outcome != nil {
		if stats, statsErr := store.UsageStats(session.ID); statsErr == nil {
			fmt.Println(formatUsageSummary(stats))
		}
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", security.Redact(err.Error()))
		return 1
	}
	if outcome.StopReason == agent.StopFinal {
		return 0
	}
	return 2
}

func isTerminal(f *os.File) bool {
	if f == nil {
		return false
	}
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func defaultModelForProvider(provider string) string {
	if provider == config.ProviderAnthropic {
		return roles.DefaultAnthropicModel
	}
	return setup.DefaultOpenAIModel
}

func defaultBaseURLForProvider(provider string) string {
	if provider == config.ProviderAnthropic {
		return roles.DefaultAnthropicBaseURL
	}
	return setup.DefaultOpenAIBaseURL
}

// applyPrimaryOverrides применяет --model/--provider к primary-роли на один запуск.
func applyPrimaryOverrides(rc *roles.RoleConfig, model, provider string) error {
	if rc == nil {
		return errors.New("primary-роль не найдена")
	}
	if strings.TrimSpace(provider) != "" {
		p := strings.ToLower(strings.TrimSpace(provider))
		if !config.ValidProvider(p) {
			return fmt.Errorf("%s", t("setup.error.provider", provider))
		}
		if p != rc.Provider {
			// Если base_url/модель были дефолтами старого провайдера — переключаем на дефолты нового.
			if rc.BaseURL == "" || rc.BaseURL == defaultBaseURLForProvider(rc.Provider) {
				rc.BaseURL = defaultBaseURLForProvider(p)
			}
			if rc.Model == "" || rc.Model == defaultModelForProvider(rc.Provider) {
				rc.Model = defaultModelForProvider(p)
			}
		}
		rc.Provider = p
	}
	if m := strings.TrimSpace(model); m != "" {
		rc.Model = m
	}
	return nil
}

// resolveWorkspace определяет рабочую папку задания: --workspace → ARES_WORKSPACE → cwd.
// Относительный путь нормализуется от cwd; несуществующий/не-каталог — ошибка.
func resolveWorkspace(flagValue string, env map[string]string) (string, error) {
	raw := strings.TrimSpace(flagValue)
	if raw == "" {
		raw = strings.TrimSpace(env["ARES_WORKSPACE"])
	}
	if raw == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return "", errors.New(t("workspace.error.cwd", err))
		}
		raw = cwd
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		return "", errors.New(t("workspace.error.abs", raw, err))
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", errors.New(t("workspace.error.notFound", abs, err))
	}
	if !info.IsDir() {
		return "", errors.New(t("workspace.error.notDir", abs))
	}
	return abs, nil
}

func samePath(a, b string) bool {
	ca, cb := filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}

// resolveTaskFile находит файл задачи: абсолютный путь или относительный от cwd (затем от workspace).
func resolveTaskFile(raw, workspace string) (string, error) {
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
			return "", errors.New(t("taskfile.error.dir", raw))
		}
		return filepath.Clean(candidate), nil
	}
	return "", errors.New(t("taskfile.error.notFound", raw))
}

func formatProjectCLI(p storage.Project, full bool) string {
	ru := i18n.Normalize(i18n.Lang()) == i18n.LangRU
	desc := strings.TrimSpace(p.Description)
	if !full {
		parts := []string{}
		if desc != "" {
			parts = append(parts, desc)
		}
		if ru {
			parts = append(parts, "пути: "+strings.Join(p.Paths, "; "))
		} else {
			parts = append(parts, "paths: "+strings.Join(p.Paths, "; "))
		}
		vcs := p.VCS
		if vcs == "" {
			vcs = "unknown"
		}
		parts = append(parts, "vcs: "+vcs)
		return fmt.Sprintf("- %s: %s", p.Name, strings.Join(parts, " | "))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n", p.Name)
	if ru {
		if desc != "" {
			fmt.Fprintf(&b, "описание: %s\n", desc)
		}
		b.WriteString("пути:\n")
	} else {
		if desc != "" {
			fmt.Fprintf(&b, "description: %s\n", desc)
		}
		b.WriteString("paths:\n")
	}
	for _, path := range p.Paths {
		fmt.Fprintf(&b, "  - %s\n", path)
	}
	fmt.Fprintf(&b, "vcs: %s\ncreated_at: %s\nupdated_at: %s", p.VCS, p.CreatedAt, p.UpdatedAt)
	return b.String()
}

func runProjects(args []string) int {
	rootDir := config.FindRootDir()
	if err := config.LoadDotEnv(rootDir); err != nil {
		fmt.Fprintf(os.Stderr, t("cli.warn.prefix")+"\n", security.Redact(err.Error()))
	}
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		fmt.Println(t("projects.usage"))
		if len(args) == 0 {
			return 1
		}
		return 0
	}
	cfg := config.LoadConfig(config.OSEnv(), rootDir)
	store := storage.New(cfg.DataDir)
	sub := args[0]
	rest := args[1:]
	fail := func(err error) int {
		fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", security.Redact(err.Error()))
		return 1
	}
	switch sub {
	case "add":
		name := ""
		paths := []string{}
		description := ""
		for i := 0; i < len(rest); i++ {
			arg := rest[i]
			key, value, hasValue := strings.Cut(arg, "=")
			takeValue := func() (string, bool) {
				if hasValue {
					return value, true
				}
				if i+1 >= len(rest) {
					return "", false
				}
				i++
				return rest[i], true
			}
			switch {
			case arg == "--path" || strings.HasPrefix(arg, "--path="):
				v, ok := takeValue()
				if !ok {
					return fail(fmt.Errorf("%s", t("cli.error.flagValue", "--path")))
				}
				paths = append(paths, v)
			case arg == "--description" || strings.HasPrefix(arg, "--description="):
				v, ok := takeValue()
				if !ok {
					return fail(fmt.Errorf("%s", t("cli.error.flagValue", "--description")))
				}
				description = v
			case strings.HasPrefix(arg, "--"):
				return fail(fmt.Errorf("%s", t("cli.error.unknownArg", arg, t("projects.usage"))))
			default:
				if name != "" {
					return fail(fmt.Errorf("%s", t("cli.error.unknownArg", arg, t("projects.usage"))))
				}
				name = strings.TrimSpace(arg)
			}
			_ = key
		}
		if name == "" {
			return fail(errors.New(t("projects.usage")))
		}
		project, err := store.AddProject(storage.Project{Name: name, Description: description, Paths: paths})
		if err != nil {
			return fail(err)
		}
		fmt.Println(t("projects.added", project.Name+" ("+strings.Join(project.Paths, "; ")+")"))
		return 0
	case "list":
		asJSON := false
		for _, arg := range rest {
			if arg == "--json" {
				asJSON = true
			} else {
				return fail(fmt.Errorf("%s", t("cli.error.unknownArg", arg, t("projects.usage"))))
			}
		}
		projects, err := store.ListProjects()
		if err != nil {
			return fail(err)
		}
		if asJSON {
			data, err := json.MarshalIndent(projects, "", "  ")
			if err != nil {
				return fail(err)
			}
			fmt.Println(string(data))
			return 0
		}
		if len(projects) == 0 {
			fmt.Println(t("projects.empty"))
			return 0
		}
		lines := make([]string, 0, len(projects))
		for _, project := range projects {
			lines = append(lines, formatProjectCLI(project, false))
		}
		fmt.Println(strings.Join(lines, "\n"))
		return 0
	case "show":
		if len(rest) != 1 {
			return fail(errors.New(t("projects.usage")))
		}
		project, err := store.GetProject(strings.TrimSpace(rest[0]))
		if err != nil {
			return fail(err)
		}
		if project == nil {
			return fail(fmt.Errorf("%s", t("projects.notFound", rest[0])))
		}
		fmt.Println(formatProjectCLI(*project, true))
		return 0
	case "remove":
		if len(rest) != 1 {
			return fail(errors.New(t("projects.usage")))
		}
		removed, err := store.RemoveProject(strings.TrimSpace(rest[0]))
		if err != nil {
			return fail(err)
		}
		if !removed {
			return fail(fmt.Errorf("%s", t("projects.notFound", rest[0])))
		}
		fmt.Println(t("projects.removed", rest[0]))
		return 0
	default:
		return fail(fmt.Errorf("%s", t("cli.error.unknownArg", sub, t("projects.usage"))))
	}
}

// formatUsageSummary — итоговая сводка headless-запуска (модели/провайдеры/усилия/токены/время).
func formatUsageSummary(stats *storage.UsageStats) string {
	if stats == nil {
		return t("cli.summary.none")
	}
	orDash := func(s string) string {
		if strings.TrimSpace(s) == "" {
			return "—"
		}
		return s
	}
	joinOrDash := func(values []string) string {
		if len(values) == 0 {
			return "—"
		}
		return strings.Join(values, ", ")
	}
	seconds := float64(stats.Totals.DurationMs) / 1000.0
	return fmt.Sprintf(t("cli.summary"),
		stats.SessionID, stats.Totals.Calls,
		joinOrDash(stats.Models), joinOrDash(stats.Providers), joinOrDash(stats.ReasoningEfforts),
		stats.Totals.PromptTokens, stats.Totals.CompletionTokens, stats.Totals.ReasoningTokens, stats.Totals.TotalTokens,
		seconds, orDash(stats.StartedAt), orDash(stats.EndedAt), stats.Sessions)
}

func runSetup(args []string) int {
	opts := setup.Options{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--help" || arg == "-h" {
			fmt.Println(helpText())
			return 0
		}
		if arg == "--yes" {
			opts.Yes = true
			continue
		}
		name, value, hasValue := strings.Cut(arg, "=")
		if !hasValue {
			switch name {
			case "--provider", "--base-url", "--model", "--api-key", "--reasoning-effort", "--lang":
				if i+1 >= len(args) {
					fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", t("cli.error.flagValue", name))
					return 1
				}
				i++
				value = args[i]
			default:
				fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", t("cli.error.unknownArg", arg, "ares setup [--provider openai|anthropic] [--base-url URL] [--model M] [--api-key K] [--reasoning-effort low|medium|high] [--lang en|ru] [--yes]"))
				return 1
			}
		}
		switch name {
		case "--provider":
			opts.Provider = value
		case "--base-url":
			opts.BaseURL = value
		case "--model":
			opts.Model = value
		case "--api-key":
			opts.APIKey = value
			opts.HasAPIKey = true
		case "--reasoning-effort":
			opts.ReasoningEffort = value
			opts.HasReasoningEffort = true
		case "--lang":
			opts.Lang = value
		default:
			fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", t("cli.error.unknownArg", name, "ares setup [--provider ...] [--yes]"))
			return 1
		}
	}
	rootDir := config.FindRootDir()
	interactive := isTerminal(os.Stdin) && !opts.Yes
	answers, err := setup.Run(rootDir, os.Stdin, os.Stdout, interactive, opts)
	if err != nil {
		fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", security.Redact(err.Error()))
		return 1
	}
	lang := i18n.Normalize(answers.Lang)
	keyState := i18n.T(lang, "cli.setup.keyUnset")
	if answers.APIKey != "" {
		keyState = i18n.T(lang, "cli.setup.keySet")
	}
	effort := answers.ReasoningEffort
	if effort == "" {
		effort = i18n.T(lang, "cli.setup.effortUnset")
	}
	fmt.Println(i18n.T(lang, "cli.setup.saved", filepath.Join(rootDir, ".env")))
	fmt.Println(i18n.T(lang, "cli.setup.savedLine", answers.Provider, security.MaskURL(answers.BaseURL), answers.Model, keyState, effort))
	return 0
}

func runRoles(args []string) int {
	asJSON := false
	for _, arg := range args {
		switch arg {
		case "--json":
			asJSON = true
		case "--help", "-h":
			fmt.Println(helpText())
			return 0
		default:
			fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", t("cli.error.unknownArg", arg, "ares roles [--json]"))
			return 1
		}
	}
	rootDir := config.FindRootDir()
	if err := config.LoadDotEnv(rootDir); err != nil {
		fmt.Fprintf(os.Stderr, t("cli.warn.prefix")+"\n", security.Redact(err.Error()))
	}
	env := config.OSEnv()
	cfg := config.LoadConfig(env, rootDir)
	toolList := buildTools()
	rolesCfg, err := roles.Load(&cfg, rootDir, env, roles.ToolNames(toolList))
	if err != nil {
		fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", security.Redact(err.Error()))
		return 1
	}
	if asJSON {
		fmt.Println(rolesJSON(rolesCfg))
		return 0
	}
	fmt.Println(rolesText(rolesCfg, toolList))
	return 0
}

// rolesView — представление роли для `ares roles --json` (без секретов: ключи не выводятся).
type rolesView struct {
	Description        string   `json:"description,omitempty"`
	Provider           string   `json:"provider"`
	Model              string   `json:"model"`
	BaseURL            string   `json:"base_url"`
	ReasoningEffort    string   `json:"reasoning_effort,omitempty"`
	APIKeyEnv          string   `json:"api_key_env,omitempty"`
	CustomSystemPrompt bool     `json:"custom_system_prompt"`
	Tools              []string `json:"tools"`
	ToolsWildcard      bool     `json:"tools_wildcard,omitempty"`
	CanDelegate        bool     `json:"can_delegate"`
	DelegateTo         []string `json:"delegate_to"`
	MaxSteps           int      `json:"max_steps"`
}

type rolesDoc struct {
	Source             string               `json:"source"`
	Primary            string               `json:"primary"`
	MaxDelegationDepth int                  `json:"max_delegation_depth"`
	Order              []string             `json:"order"`
	Roles              map[string]rolesView `json:"roles"`
}

func rolesJSON(rc *roles.Config) string {
	doc := rolesDoc{
		Source:             rc.Source,
		Primary:            rc.Primary,
		MaxDelegationDepth: rc.MaxDelegationDepth,
		Order:              rc.Order,
		Roles:              map[string]rolesView{},
	}
	for _, name := range rc.Order {
		r := rc.Role(name)
		toolList := append([]string(nil), r.Tools...)
		if toolList == nil {
			toolList = []string{}
		}
		delegateTo := append([]string(nil), r.DelegateTo...)
		if delegateTo == nil {
			delegateTo = []string{}
		}
		doc.Roles[name] = rolesView{
			Description:        r.Description,
			Provider:           r.Provider,
			Model:              r.Model,
			BaseURL:            security.MaskURL(r.BaseURL),
			ReasoningEffort:    r.ReasoningEffort,
			APIKeyEnv:          r.APIKeyEnv,
			CustomSystemPrompt: strings.TrimSpace(r.SystemPrompt) != "",
			Tools:              toolList,
			ToolsWildcard:      r.ToolsWildcard,
			CanDelegate:        r.CanDelegate,
			DelegateTo:         delegateTo,
			MaxSteps:           r.MaxSteps,
		}
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return "{}"
	}
	return string(data)
}

func rolesText(rc *roles.Config, allTools []tools.Tool) string {
	lang := i18n.Lang()
	tr := func(key string, args ...any) string { return i18n.T(lang, key, args...) }
	source := rc.Source
	if source == "" {
		source = tr("roles.source.builtin")
	}
	lines := []string{
		tr("roles.source.label", source),
		tr("roles.primary.label", rc.Primary),
		tr("roles.depth.label", rc.MaxDelegationDepth),
		tr("roles.list.header", len(rc.Order)),
	}
	integrationNames := make([]string, 0)
	for _, tool := range allTools {
		if !roles.BuiltinToolNames[tool.Name] {
			integrationNames = append(integrationNames, tool.Name)
		}
	}
	for _, name := range rc.Order {
		r := rc.Role(name)
		primaryMark := ""
		if name == rc.Primary {
			primaryMark = tr("roles.primary.mark")
		}
		lines = append(lines, fmt.Sprintf("- %s%s", name, primaryMark))
		if r.Description != "" {
			lines = append(lines, tr("roles.description", r.Description))
		}
		lines = append(lines, tr("roles.modelLine", r.Model, security.MaskURL(r.BaseURL), r.MaxSteps))
		effort := r.ReasoningEffort
		if effort == "" {
			effort = tr("roles.none")
		}
		lines = append(lines, tr("roles.providerLine", r.Provider, effort))
		toolsText := strings.Join(r.Tools, ", ")
		if r.ToolsWildcard {
			toolsText = "*"
		}
		if toolsText == "" {
			toolsText = tr("roles.none")
		}
		if len(integrationNames) > 0 {
			toolsText += tr("roles.integrations", strings.Join(integrationNames, ", "))
		}
		lines = append(lines, tr("roles.tools", toolsText))
		if r.CanDelegate {
			delegateTo := strings.Join(r.DelegateTo, ", ")
			if delegateTo == "" {
				delegateTo = tr("roles.none")
			}
			lines = append(lines, tr("roles.delegateYes", delegateTo))
		} else {
			lines = append(lines, tr("roles.delegateNo"))
		}
	}
	return strings.Join(lines, "\n")
}
