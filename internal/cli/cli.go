// Package cli — консольный интерфейс ARES: headless run, справка, версия.
package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"ares/integrations"
	"ares/internal/agent"
	"ares/internal/buildinfo"
	"ares/internal/config"
	"ares/internal/fsutil"
	"ares/internal/roles"
	"ares/internal/security"
	"ares/internal/storage"
	"ares/internal/tools"
	"ares/internal/tools/builtin"
)

const helpText = `ARES — саморазвивающийся агентский помощник

Использование:
  ares run "<задача>" [--session <id>]   автономный headless-прогон (оркестрация по ролям)
  ares roles [--json]                    показать роли: primary, модели, тулы, делегирование, источник
  ares web                               веб-интерфейс (следующий этап)
  ares version                           версия, коммит, Repository, Upstream
  ares --help                            эта справка
  ares --version                         то же, что version

Разработка (из корня репозитория):
  go run ./cmd/ares run "<задача>"       headless-прогон без сборки
  go build ./...                         сборка всех пакетов
  go vet ./...                           статический анализ
  go test ./...                          тесты
  go build -o bin/ares.exe ./cmd/ares    собрать бинарь

Окружение (см. .env.example): DEEPSEEK_API_KEY (или ARES_API_KEY), ARES_MODEL,
ARES_BASE_URL, ARES_WORKER_MODEL, ARES_REVIEWER_MODEL, ARES_VERY_SMART_MODEL,
ARES_<ROLE>_BASE_URL / ARES_<ROLE>_API_KEY, ARES_DATA_DIR, ARES_KNOWLEDGE_DIR,
ARES_MAX_STEPS, ARES_PORT, ARES_HOST, ARES_ROLES_FILE, ARES_GITHUB_REPO,
ARES_UPSTREAM_REPO. .env из корня ARES загружается автоматически.

Роли настраиваются файлом roles.json (ARES_ROLES_FILE → <корень>/roles.json →
<dataDir>/roles.json; пример — roles.example.json); без файла — встроенные роли.`

// Run выполняет CLI-команду и возвращает код выхода.
func Run(args []string) int {
	if len(args) == 0 {
		return defaultInterface()
	}
	switch args[0] {
	case "--help", "-h", "help":
		fmt.Println(helpText)
		return 0
	case "--version", "-v", "version":
		fmt.Println(versionText())
		return 0
	case "run":
		return runHeadless(args[1:])
	case "roles":
		return runRoles(args[1:])
	case "web":
		fmt.Println("Веб-интерфейс ещё не реализован — это следующий этап.")
		return 0
	default:
		fmt.Fprintf(os.Stderr, "Неизвестная команда: %s\n\n", args[0])
		fmt.Println(helpText)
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
		"Repository: " + orDash(info.Repository),
		"Upstream: " + orDash(info.Upstream),
	}, "\n")
}

func defaultInterface() int {
	fmt.Println("ARES " + buildinfo.Version)
	fmt.Println("Интерактивный интерфейс (TUI) ещё не реализован — это следующий этап.")
	fmt.Println(`Автономный запуск: ares run "<задача>"`)
	fmt.Println("Справка: ares --help")
	return 0
}

func buildTools() []tools.Tool {
	list := make([]tools.Tool, 0, 16)
	list = append(list, builtin.KnowledgeTools()...)
	list = append(list, builtin.SelfTools()...)
	list = append(list, builtin.ShellTool())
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
		fmt.Printf("\n%s ⇢ delegate → %s: %s (сессия %s)\n", tag, event.Agent, event.Description, event.SessionID)
	case agent.EventSubagentEnd:
		var status string
		if event.OK {
			if event.StopReason == agent.StopMaxSteps {
				status = "остановлен по лимиту шагов"
			} else {
				status = "готово"
			}
		} else {
			status = "ошибка: " + event.Error
			if event.Error == "" {
				status = "ошибка: неизвестно"
			}
		}
		fmt.Printf("%s ⇠ %s: %s (сессия %s)\n", tag, event.Agent, status, event.SessionID)
	case agent.EventDone:
		note := "финальный ответ"
		if event.StopReason == agent.StopMaxSteps {
			note = "достигнут лимит шагов"
		}
		fmt.Printf("\n%s [готово: %s, шагов: %d]\n", tag, note, event.Steps)
	case agent.EventError:
		fmt.Fprintf(os.Stderr, "\n%s Ошибка: %s\n", tag, event.Message)
	}
}

func runHeadless(rest []string) int {
	var sessionID string
	taskParts := []string{}
	for i := 0; i < len(rest); i++ {
		arg := rest[i]
		switch {
		case arg == "--session":
			if i+1 >= len(rest) || rest[i+1] == "" {
				fmt.Fprintln(os.Stderr, "Ошибка: после --session нужен id сессии")
				return 1
			}
			i++
			sessionID = rest[i]
		case strings.HasPrefix(arg, "--session="):
			sessionID = strings.TrimPrefix(arg, "--session=")
			if sessionID == "" {
				fmt.Fprintln(os.Stderr, "Ошибка: после --session= нужен id сессии")
				return 1
			}
		case arg == "--help" || arg == "-h":
			fmt.Println(helpText)
			return 0
		default:
			taskParts = append(taskParts, arg)
		}
	}
	task := strings.TrimSpace(strings.Join(taskParts, " "))
	if task == "" {
		fmt.Fprintln(os.Stderr, `Ошибка: не указана задача. Пример: ares run "Проверь статус проекта"`)
		return 1
	}

	rootDir := config.FindRootDir()
	if err := config.LoadDotEnv(rootDir); err != nil {
		fmt.Fprintf(os.Stderr, "Предупреждение: %s\n", security.Redact(err.Error()))
	}
	env := config.OSEnv()
	cfg := config.LoadConfig(env, rootDir)
	toolList := buildTools()
	rolesCfg, err := roles.Load(&cfg, rootDir, env, roles.ToolNames(toolList))
	if err != nil {
		fmt.Fprintf(os.Stderr, "Ошибка: %s\n", security.Redact(err.Error()))
		return 1
	}
	primary := rolesCfg.Primary
	primaryRole := rolesCfg.Role(primary)
	if primaryRole.APIKey == "" {
		fmt.Fprintln(os.Stderr, "Ошибка: не задан API-ключ DeepSeek. Укажите DEEPSEEK_API_KEY (или ARES_API_KEY) в окружении или в файле .env (см. .env.example).")
		return 1
	}

	tctx := tools.ToolContext{RootDir: rootDir, DataDir: cfg.DataDir, KnowledgeDir: cfg.KnowledgeDir}
	store := storage.New(cfg.DataDir)

	var session *storage.Session
	if sessionID != "" {
		found, err := store.GetSession(sessionID)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Ошибка: %s\n", security.Redact(err.Error()))
			return 1
		}
		if found == nil {
			fmt.Fprintf(os.Stderr, "Ошибка: сессия %q не найдена\n", sessionID)
			return 1
		}
		if found.Role != primary {
			fmt.Fprintf(os.Stderr, "Ошибка: сессия %q принадлежит роли %q; продолжать через run можно только сессии роли %q\n", found.ID, found.Role, primary)
			return 1
		}
		session = found
	} else {
		title := agent.MakeSessionTitle(security.Redact(task), 60)
		created, err := store.CreateSession(title, primary, "")
		if err != nil {
			fmt.Fprintf(os.Stderr, "Ошибка: %s\n", security.Redact(err.Error()))
			return 1
		}
		session = &created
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
		fmt.Fprintf(os.Stderr, "Ошибка: %s\n", security.Redact(err.Error()))
		return 1
	}

	modelParts := make([]string, 0, len(rolesCfg.Order))
	for _, name := range rolesCfg.Order {
		modelParts = append(modelParts, fmt.Sprintf("%s=%s", name, rolesCfg.Role(name).Model))
	}
	fmt.Printf("ARES · сессия %s · «%s» · роль %s (%s) · модели: %s\n",
		session.ID, session.Title, primary, primaryRole.Model, strings.Join(modelParts, ", "),
	)

	outcome, err := system.Run(context.Background(), agent.RoleName(primary), task, agent.RunOptions{SessionID: session.ID})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Ошибка: %s\n", security.Redact(err.Error()))
		return 1
	}
	if outcome.StopReason == agent.StopFinal {
		return 0
	}
	return 2
}

func runRoles(args []string) int {
	asJSON := false
	for _, arg := range args {
		switch arg {
		case "--json":
			asJSON = true
		case "--help", "-h":
			fmt.Println(helpText)
			return 0
		default:
			fmt.Fprintf(os.Stderr, "Ошибка: неизвестный аргумент %q (использование: ares roles [--json])\n", arg)
			return 1
		}
	}
	rootDir := config.FindRootDir()
	if err := config.LoadDotEnv(rootDir); err != nil {
		fmt.Fprintf(os.Stderr, "Предупреждение: %s\n", security.Redact(err.Error()))
	}
	env := config.OSEnv()
	cfg := config.LoadConfig(env, rootDir)
	toolList := buildTools()
	rolesCfg, err := roles.Load(&cfg, rootDir, env, roles.ToolNames(toolList))
	if err != nil {
		fmt.Fprintf(os.Stderr, "Ошибка: %s\n", security.Redact(err.Error()))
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
	Model              string   `json:"model"`
	BaseURL            string   `json:"base_url"`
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
			Model:              r.Model,
			BaseURL:            r.BaseURL,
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
	source := rc.Source
	if source == "" {
		source = "встроенные роли по умолчанию (roles.json не найден)"
	}
	lines := []string{
		"Источник: " + source,
		"Primary: " + rc.Primary,
		fmt.Sprintf("Max delegation depth: %d", rc.MaxDelegationDepth),
		fmt.Sprintf("Роли (%d):", len(rc.Order)),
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
			primaryMark = " [primary]"
		}
		lines = append(lines, fmt.Sprintf("- %s%s", name, primaryMark))
		if r.Description != "" {
			lines = append(lines, "  описание: "+r.Description)
		}
		lines = append(lines, fmt.Sprintf("  модель: %s | base_url: %s | max_steps: %d", r.Model, r.BaseURL, r.MaxSteps))
		toolsText := strings.Join(r.Tools, ", ")
		if r.ToolsWildcard {
			toolsText = "*"
		}
		if toolsText == "" {
			toolsText = "—"
		}
		if len(integrationNames) > 0 {
			toolsText += " (+ интеграционные: " + strings.Join(integrationNames, ", ") + ")"
		}
		lines = append(lines, "  тулы: "+toolsText)
		if r.CanDelegate {
			delegateTo := strings.Join(r.DelegateTo, ", ")
			if delegateTo == "" {
				delegateTo = "—"
			}
			lines = append(lines, "  can_delegate: да → "+delegateTo)
		} else {
			lines = append(lines, "  can_delegate: нет")
		}
	}
	return strings.Join(lines, "\n")
}
