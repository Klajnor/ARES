// Package cli — консольный интерфейс ARES: headless run, справка, версия.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"ares/internal/agent"
	"ares/internal/app"
	"ares/internal/buildinfo"
	"ares/internal/config"
	"ares/internal/fsutil"
	"ares/internal/i18n"
	"ares/internal/llm"
	"ares/internal/providers"
	"ares/internal/roles"
	"ares/internal/security"
	"ares/internal/setup"
	"ares/internal/storage"
	"ares/internal/term"
	"ares/internal/tools"
)

func helpText() string {
	return i18n.T(i18n.Lang(), "cli.help")
}

func t(key string, args ...any) string {
	return i18n.T(i18n.Lang(), key, args...)
}

// maxStdinTaskBytes — лимит размера задачи из stdin (`ares run -`): защита от случайного
// многогигабайтного дампа в pipe.
const maxStdinTaskBytes = 16 << 20

// errStdinTaskTooLarge — ввод в stdin превысил лимит maxStdinTaskBytes.
var errStdinTaskTooLarge = errors.New("stdin task too large")

// runStdinReader подменяется в тестах `ares run -` (nil → os.Stdin); тесты с подменой
// не параллельны и сбрасывают переменную в t.Cleanup.
var runStdinReader io.Reader

// readTaskFromStdin читает задачу из r целиком с лимитом maxBytes (≤0 → maxStdinTaskBytes).
// Пустой/пробельный ввод возвращает "" и nil (дальше штатная ошибка cli.error.taskRequired);
// превышение лимита → errStdinTaskTooLarge; ошибка чтения пробрасывается.
func readTaskFromStdin(r io.Reader, maxBytes int64) (string, error) {
	if r == nil {
		return "", nil
	}
	if maxBytes <= 0 {
		maxBytes = maxStdinTaskBytes
	}
	data, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return "", err
	}
	if int64(len(data)) > maxBytes {
		return "", errStdinTaskTooLarge
	}
	return strings.TrimSpace(string(data)), nil
}

// resolveSettings определяет каталог настроек (обычно ~/.ares), переносит туда старые настройки
// из корня репозитория ARES и загружает базу настроек ares.db (legacy .env импортируется при
// пустой базе). ARES_HOME читается только из окружения процесса.
// При ошибке переноса возвращает rootDir (фолбэк по-старому, чтобы не потерять данные).
func resolveSettings(rootDir string, env map[string]string) string {
	res := config.ApplySettings(rootDir, env, "")
	if res.AdoptErr != nil {
		fmt.Fprintf(os.Stderr, t("cli.warn.settingsAdopt")+"\n", security.Redact(res.Target), security.Redact(res.AdoptErr.Error()))
	} else if len(res.Adopted) > 0 {
		fmt.Fprintf(os.Stderr, t("cli.notice.settingsAdopted")+"\n", security.Redact(res.SettingsDir), security.Redact(rootDir), strings.Join(res.Adopted, ", "))
	}
	if res.SettingsErr != nil {
		fmt.Fprintf(os.Stderr, t("cli.warn.prefix")+"\n", security.Redact(res.SettingsErr.Error()))
	}
	return res.SettingsDir
}

// ensureSettings возвращает rootDir и каталог настроек, вычисляя их, если они не переданы.
func ensureSettings(rootDir, settingsDir string) (string, string) {
	if strings.TrimSpace(rootDir) == "" {
		rootDir = config.ResolveRootDir(config.OSEnv())
	}
	if strings.TrimSpace(settingsDir) == "" {
		settingsDir = resolveSettings(rootDir, config.OSEnv())
	}
	return rootDir, settingsDir
}

// Run выполняет CLI-команду и возвращает код выхода.
func Run(args []string) int {
	// Настройки (ares.db, data, roles.json) живут в каталоге настроек (обычно ~/.ares), поэтому
	// бинарник можно запускать из любой папки. База настроек загружается до обработки команд
	// (включая --help и запуск без аргументов), чтобы ARES_LANG из неё влиял на справку.
	env := config.OSEnv()
	rootDir := config.ResolveRootDir(env)
	settingsDir := resolveSettings(rootDir, env)
	if len(args) == 0 {
		return runTUI(nil, rootDir, settingsDir)
	}
	switch args[0] {
	case "--help", "-h", "help":
		fmt.Println(helpText())
		return 0
	case "--version", "-v", "version":
		fmt.Println(versionText())
		return 0
	case "tui":
		return runTUI(args[1:], rootDir, settingsDir)
	case "run":
		return runHeadless(args[1:], rootDir, settingsDir)
	case "rpc":
		return runRPC(args[1:], rootDir, settingsDir)
	case "web":
		return runWeb(args[1:], rootDir, settingsDir)
	case "doctor":
		return runDoctor(args[1:], rootDir, settingsDir)
	case "eval":
		return runEval(args[1:], rootDir, settingsDir)
	case "setup-go":
		return runSetupGo(args[1:], rootDir)
	case "setup-src":
		return runSetupSrc(args[1:], rootDir)
	case "roles":
		return runRoles(args[1:], rootDir, settingsDir)
	case "setup":
		return runSetup(args[1:], rootDir, settingsDir)
	case "projects":
		return runProjects(args[1:], rootDir, settingsDir)
	case "sessions":
		return runSessions(args[1:], rootDir, settingsDir)
	case "favorites":
		return runFavorites(args[1:], rootDir, settingsDir)
	case "knowledge":
		return runKnowledge(args[1:], rootDir, settingsDir)
	case "plugins":
		return runPlugins(args[1:], rootDir, settingsDir)
	case "trial":
		return runTrial(args[1:])
	case "update":
		return runUpdate(args[1:], rootDir, settingsDir)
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

// buildTools оставлен обёрткой для тестов/roles; сборка живёт в internal/app.
func buildTools() []tools.Tool {
	return app.BuildTools()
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
			switch event.StopReason {
			case agent.StopMaxSteps:
				fmt.Println(t("event.subagentEndLimit", tag, event.Agent, event.SessionID))
			case agent.StopBudget:
				fmt.Println(t("event.subagentEndBudget", tag, event.Agent, event.SessionID))
			default:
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
		switch event.StopReason {
		case agent.StopMaxSteps:
			fmt.Printf(t("event.doneLimit")+"\n", tag, event.Steps)
		case agent.StopBudget:
			fmt.Printf(t("event.doneBudget")+"\n", tag, event.Steps)
		default:
			fmt.Printf(t("event.doneFinal")+"\n", tag, event.Steps)
		}
	case agent.EventRetry:
		fmt.Printf(t("event.retry")+"\n", tag, event.Attempt, event.Message)
	case agent.EventFallback:
		fmt.Printf(t("event.fallback")+"\n", tag, event.Message)
	case agent.EventFileDiff:
		// text-режим ares run сохраняет прежний краткий вывод; diff-событие видно
		// в JSON-потоке (--mode json / RPC) и в полноэкранном TUI.
	case agent.EventError:
		fmt.Fprintf(os.Stderr, t("event.error")+"\n", tag, event.Message)
	}
}

func runHeadless(rest []string, rootDir, settingsDir string) int {
	var sessionID, modelFlag, providerFlag, workspaceFlag, taskFileFlag string
	var nameFlag, forkID, sessionDirFlag string
	var continueFlag, noSessionFlag, nameSet bool
	var toolsFlag, modelsFlag, imagesFlag []string
	mode := "text"
	projectFlags := []string{}
	taskParts := []string{}
	// Режим определяем заранее по последнему --mode (как и основной цикл разбора):
	// в JSON-режиме любая ранняя ошибка тоже даёт одну JSON-запись в stdout (плюс
	// диагностика в stderr), stdout остаётся строгим JSONL; неизвестный режим — stderr-only.
	lastMode := ""
	for i := 0; i < len(rest); i++ {
		switch {
		case rest[i] == "--mode" && i+1 < len(rest):
			i++
			lastMode = strings.ToLower(strings.TrimSpace(rest[i]))
		case strings.HasPrefix(rest[i], "--mode="):
			lastMode = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(rest[i], "--mode=")))
		}
	}
	jsonMode := lastMode == "json"
	emitJSONError := func(role agent.RoleName, msg string) {
		if jsonMode {
			writeJSONLine(nil, os.Stdout, agent.AgentEvent{Type: agent.EventError, Role: role, Message: security.Redact(msg)})
		}
	}
	fail := func(msg string) int {
		fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", msg)
		emitJSONError("", msg)
		return 1
	}
	for i := 0; i < len(rest); i++ {
		arg := rest[i]
		needValue := func(name string) (string, bool) {
			if i+1 >= len(rest) || rest[i+1] == "" {
				fail(t("cli.error.flagValue", name))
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
				return fail(t("cli.error.sessionMissing"))
			}
		case arg == "--continue":
			continueFlag = true
		case arg == "--no-session":
			noSessionFlag = true
		case arg == "--name":
			// Пустое значение проверяется после конфликтных флагов (--name + --session даёт конфликт).
			if i+1 >= len(rest) {
				return fail(t("cli.error.flagValue", "--name"))
			}
			i++
			nameFlag = rest[i]
			nameSet = true
		case strings.HasPrefix(arg, "--name="):
			nameFlag = strings.TrimPrefix(arg, "--name=")
			nameSet = true
		case arg == "--fork":
			v, ok := needValue("--fork")
			if !ok {
				return 1
			}
			forkID = strings.TrimSpace(v)
			if forkID == "" {
				return fail(t("cli.error.flagValue", "--fork"))
			}
		case strings.HasPrefix(arg, "--fork="):
			forkID = strings.TrimSpace(strings.TrimPrefix(arg, "--fork="))
			if forkID == "" {
				return fail(t("cli.error.flagValue", "--fork"))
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
				return fail(t("cli.error.emptyModel"))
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
				return fail(t("cli.error.flagValue", "--provider"))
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
				return fail(t("cli.error.flagValue", "--workspace"))
			}
		case arg == "--tools":
			v, ok := needValue("--tools")
			if !ok {
				return 1
			}
			list, err := parseToolsList(v)
			if err != nil {
				return fail(err.Error())
			}
			toolsFlag = list
		case strings.HasPrefix(arg, "--tools="):
			list, err := parseToolsList(strings.TrimPrefix(arg, "--tools="))
			if err != nil {
				return fail(err.Error())
			}
			toolsFlag = list
		case arg == "--models":
			v, ok := needValue("--models")
			if !ok {
				return 1
			}
			list, err := parseModelsList(v)
			if err != nil {
				return fail(err.Error())
			}
			modelsFlag = list
		case strings.HasPrefix(arg, "--models="):
			list, err := parseModelsList(strings.TrimPrefix(arg, "--models="))
			if err != nil {
				return fail(err.Error())
			}
			modelsFlag = list
		case arg == "--session-dir":
			v, ok := needValue("--session-dir")
			if !ok {
				return 1
			}
			sessionDirFlag = strings.TrimSpace(v)
			if sessionDirFlag == "" {
				return fail(t("cli.error.flagValue", "--session-dir"))
			}
		case strings.HasPrefix(arg, "--session-dir="):
			sessionDirFlag = strings.TrimSpace(strings.TrimPrefix(arg, "--session-dir="))
			if sessionDirFlag == "" {
				return fail(t("cli.error.flagValue", "--session-dir"))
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
				return fail(t("cli.error.flagValue", "--task-file"))
			}
		case arg == "--image":
			v, ok := needValue("--image")
			if !ok {
				return 1
			}
			imagesFlag = append(imagesFlag, v)
		case strings.HasPrefix(arg, "--image="):
			v := strings.TrimSpace(strings.TrimPrefix(arg, "--image="))
			if v == "" {
				return fail(t("cli.error.flagValue", "--image"))
			}
			imagesFlag = append(imagesFlag, v)
		case arg == "--mode" || strings.HasPrefix(arg, "--mode="):
			var v string
			if strings.HasPrefix(arg, "--mode=") {
				v = strings.TrimPrefix(arg, "--mode=")
			} else {
				var ok bool
				v, ok = needValue("--mode")
				if !ok {
					return 1
				}
			}
			mode = strings.ToLower(strings.TrimSpace(v))
			if mode != "text" && mode != "json" {
				return fail(t("cli.error.mode", v))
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
				return fail(t("cli.error.flagValue", "--project"))
			}
			projectFlags = append(projectFlags, v)
		case arg == "--help" || arg == "-h":
			fmt.Println(helpText())
			return 0
		default:
			taskParts = append(taskParts, arg)
		}
	}
	conflict := func(a, b string) int {
		return fail(t("cli.error.conflict", a, b))
	}
	if continueFlag && sessionID != "" {
		return conflict("--continue", "--session")
	}
	if forkID != "" && sessionID != "" {
		return conflict("--fork", "--session")
	}
	if forkID != "" && continueFlag {
		return conflict("--fork", "--continue")
	}
	if nameSet {
		if sessionID != "" {
			return conflict("--name", "--session")
		}
		if continueFlag {
			return conflict("--name", "--continue")
		}
	}
	if noSessionFlag {
		switch {
		case sessionID != "":
			return conflict("--no-session", "--session")
		case continueFlag:
			return conflict("--no-session", "--continue")
		case forkID != "":
			return conflict("--no-session", "--fork")
		case nameSet:
			return conflict("--no-session", "--name")
		}
	}
	nameTitle := ""
	if nameSet {
		nameFlag = strings.TrimSpace(nameFlag)
		if nameFlag == "" {
			return fail(t("cli.error.flagValue", "--name"))
		}
		nameTitle = fsutil.CutRunes(security.Redact(nameFlag), maxSessionTitleLen)
	}
	positionalTask := strings.TrimSpace(strings.Join(taskParts, " "))
	// `ares run -`: задача читается из stdin (для пайпов вида `git diff | ares run -`).
	// Только при отсутствии --task-file и ровно одном позиционном аргументе "-".
	if taskFileFlag == "" && len(taskParts) == 1 && taskParts[0] == "-" {
		stdin := runStdinReader
		if stdin == nil {
			stdin = os.Stdin
		}
		stdinTask, err := readTaskFromStdin(stdin, maxStdinTaskBytes)
		if err != nil {
			if errors.Is(err, errStdinTaskTooLarge) {
				return fail(t("cli.error.stdinTooLarge", maxStdinTaskBytes>>20))
			}
			return fail(t("cli.error.stdinRead", security.Redact(err.Error())))
		}
		positionalTask = stdinTask
	}
	if positionalTask == "" && taskFileFlag == "" {
		return fail(t("cli.error.taskRequired"))
	}
	var images []llm.Image
	for _, path := range imagesFlag {
		img, err := llm.ImageFromFile(path)
		if err != nil {
			return fail(t("cli.error.imageLoad", path, security.Redact(err.Error())))
		}
		images = append(images, img)
	}
	if len(images) > llm.MaxImagesPerMessage {
		return fail(t("cli.error.imageTooMany", llm.MaxImagesPerMessage))
	}

	// Если база настроек пуста (и нет legacy .env) — ARES предлагает подключить провайдера (шаг необязательный):
	// отказ допустим, а в неинтерактивном режиме печатается подсказка (не ошибка).
	// В JSON-режиме stdout зарезервирован под JSONL, поэтому мастер пишет в stderr.
	wizardOut := os.Stdout
	if jsonMode {
		wizardOut = os.Stderr
	}
	rt, primaryRole, err := buildRuntime(rootDir, settingsDir, runtimeParams{
		Workspace: workspaceFlag, Projects: projectFlags, Model: modelFlag, Provider: providerFlag,
		Tools: toolsFlag, ScopedModels: modelsFlag, SessionsDir: sessionDirFlag,
		Stdin: os.Stdin, Stdout: wizardOut, Stderr: os.Stderr, Interactive: isTerminal(os.Stdin),
	})
	if err != nil {
		return fail(security.Redact(err.Error()))
	}
	defer rt.Close()
	primaryRoleName := agent.RoleName(rt.Primary)
	failRole := func(msg string) int {
		fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", msg)
		emitJSONError(primaryRoleName, msg)
		return 1
	}

	// --continue: последняя обновлённая сессия основной роли (ListSessions уже новые первыми).
	if continueFlag {
		sessions, err := rt.Storage.ListSessions()
		if err != nil {
			return failRole(security.Redact(err.Error()))
		}
		found := ""
		for _, sess := range sessions {
			if rt.Roles.IsPrimaryRole(sess.Role) {
				found = sess.ID
				break
			}
		}
		if found == "" {
			return failRole(t("cli.error.continueNone", rt.Primary))
		}
		sessionID = found
	}
	// Текст задачи: --task-file (+ позиционный <task> как уточнение) или позиционный <task>.
	taskText := positionalTask
	source := "manual"
	sourceRef := ""
	if taskFileFlag != "" {
		taskPath, err := app.ResolveTaskFile(taskFileFlag, rt.Workspace, rt.Config.Lang)
		if err != nil {
			return failRole(security.Redact(err.Error()))
		}
		data, err := os.ReadFile(taskPath)
		if err != nil {
			return failRole(security.Redact(err.Error()))
		}
		taskText = string(data)
		if positionalTask != "" {
			taskText = strings.TrimRight(taskText, "\r\n") + "\n\n" + positionalTask
		}
		source = "file"
		sourceRef = taskPath
	}
	safeTaskText := security.Redact(taskText)
	if noSessionFlag && strings.TrimSpace(safeTaskText) == "" {
		return fail(t("cli.error.taskRequired"))
	}
	// --fork: клон исходной сессии становится новой сессией запуска (своя задача, --project работают).
	// Клонируем только после чтения задачи, чтобы ошибка чтения/пустая задача не оставила orphan-клон.
	if forkID != "" {
		if strings.TrimSpace(safeTaskText) == "" {
			return failRole(t("cli.error.taskRequired"))
		}
		src, err := rt.Storage.GetSession(forkID)
		if err != nil {
			return failRole(security.Redact(err.Error()))
		}
		if src == nil {
			return failRole(t("cli.error.sessionNotFound", forkID))
		}
		if !rt.Roles.IsPrimaryRole(src.Role) {
			return failRole(t("cli.error.sessionRole", src.ID, src.Role, rt.Primary))
		}
		branch, err := rt.Storage.GetBranchEntries(forkID)
		if err != nil {
			return failRole(security.Redact(err.Error()))
		}
		if len(branch) == 0 {
			return failRole(t("cli.error.emptySession"))
		}
		cloned, err := rt.Storage.CloneSession(forkID, nameTitle)
		if err != nil {
			return failRole(security.Redact(err.Error()))
		}
		sessionID = cloned.ID
	}
	title := ""
	if nameTitle != "" {
		title = nameTitle
	} else if strings.TrimSpace(safeTaskText) != "" {
		title = agent.MakeSessionTitle(safeTaskText, 60)
	}
	var projectOverride []string
	if len(projectFlags) > 0 {
		projectOverride = projectFlags
	}
	var session *storage.Session
	input := safeTaskText
	if noSessionFlag {
		// Эфемерный прогон: ни сессии, ни задачи в хранилище не создаём.
		session = &storage.Session{Role: rt.Primary}
	} else {
		prep, err := rt.PrepareRun(sessionID, safeTaskText, source, sourceRef, title, projectOverride)
		if err != nil {
			return failRole(security.Redact(err.Error()))
		}
		session = prep.Session
		input = prep.Input
	}

	runRole := agent.RoleName(session.Role)
	if runRole == "" {
		runRole = primaryRoleName
	}
	// --model/--provider и --tools должны действовать на фактически исполняемую роль сессии.
	runRoleCfg := rt.Roles.Role(string(runRole))
	if modelFlag != "" || providerFlag != "" {
		if err := applyPrimaryOverrides(rt, string(runRole), runRoleCfg, modelFlag, providerFlag); err != nil {
			return failRole(security.Redact(err.Error()))
		}
	}
	if err := rt.RestrictRoleTools(string(runRole)); err != nil {
		return failRole(security.Redact(err.Error()))
	}
	bannerRole := cliBannerRole(rt, runRole, runRoleCfg, session, noSessionFlag)
	if bannerRole == nil {
		bannerRole = primaryRole
	}
	eventHandler := printEvent
	sawPrimaryError := false
	if jsonMode {
		eventHandler = func(event agent.AgentEvent) {
			if event.Type == agent.EventError && event.Role == runRole {
				sawPrimaryError = true
			}
			writeJSONLine(nil, os.Stdout, event)
		}
	}
	system, err := rt.NewAgentSystem(eventHandler)
	if err != nil {
		return failRole(security.Redact(err.Error()))
	}

	if jsonMode {
		writeJSONLine(nil, os.Stdout, sessionHeader{
			Type: "session", ID: session.ID, Title: session.Title, Role: session.Role, Timestamp: session.CreatedAt,
		})
	} else {
		displayID, displayTitle := session.ID, session.Title
		if noSessionFlag {
			displayID, displayTitle = "-", "-"
		}
		modelParts := make([]string, 0, len(rt.Roles.Order))
		for _, name := range rt.Roles.Order {
			modelParts = append(modelParts, fmt.Sprintf("%s=%s", name, rt.Roles.Role(name).Model))
		}
		bannerProvider := bannerRole.ProviderID
		if strings.TrimSpace(bannerProvider) == "" {
			bannerProvider = cliProviderRef(rt, bannerRole.Provider, bannerRole.BaseURL)
		}
		fmt.Printf(t("cli.banner")+"\n",
			displayID, displayTitle, session.Role, bannerProvider, bannerRole.Model, rt.Workspace, strings.Join(modelParts, ", "),
		)
	}

	// Ctrl+C/SIGTERM штатно отменяют контекст хода: цикл сохраняет частичный ответ
	// (кроме --no-session) и возвращает exit code 1, не убивая процесс посреди записи.
	runCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	outcome, err := system.Run(runCtx, runRole, input, agent.RunOptions{SessionID: session.ID, Ephemeral: noSessionFlag, Images: images})
	if !jsonMode && !noSessionFlag && err == nil && outcome != nil {
		if stats, statsErr := rt.Storage.UsageStats(session.ID); statsErr == nil {
			fmt.Println(formatUsageSummary(stats))
		}
	}
	if err != nil {
		msg := security.Redact(err.Error())
		fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", msg)
		if jsonMode && !sawPrimaryError {
			// Единая схема ошибки — как у agent.AgentEvent; если цикл уже испустил
			// ошибку primary-роли, дубликат не пишем.
			emitJSONError(runRole, msg)
		}
		return 1
	}
	if outcome.StopReason == agent.StopFinal {
		return 0
	}
	return 2
}
func isTerminal(f *os.File) bool {
	return term.IsTerminal(f)
}

// cliBannerRole — эффективная роль для баннера запуска: конфиг исполняемой роли
// (+ --model/--provider) с session-level переопределениями активной ветки сессии.
func cliBannerRole(rt *app.Runtime, runRole agent.RoleName, runRoleCfg *roles.RoleConfig, session *storage.Session, noSession bool) *roles.RoleConfig {
	if rt == nil || rt.Roles == nil {
		return runRoleCfg
	}
	if !noSession && session != nil && session.ID != "" {
		eff := agent.EffectiveRoleConfig(rt.Roles, rt.Storage, runRole, session.ID)
		return &eff
	}
	if runRoleCfg == nil {
		return rt.Roles.PrimaryRole()
	}
	return runRoleCfg
}

// cliProviderRef — идентификатор провайдера для баннера: id пресета по (api, baseURL)
// из models.json/пресетов, иначе сам api. Ошибка загрузки models.json → пресеты.
func cliProviderRef(rt *app.Runtime, api, baseURL string) string {
	list := providers.Presets()
	if rt != nil {
		if loaded, err := providers.Load(rt.SettingsDir); err == nil {
			list = loaded
		}
	}
	return providers.Ref(list, api, baseURL)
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

// applyPrimaryOverrides применяет --model/--provider к роли rc на один запуск и
// пересчитывает API-ключ под фактический endpoint (ResolveRoleAPIKey уважает
// api_key_env/ARES_<ROLE>_API_KEY роли). Единая точка для run/rpc/buildRuntime.
func applyPrimaryOverrides(rt *app.Runtime, role string, rc *roles.RoleConfig, model, provider string) error {
	if rc == nil {
		return errors.New("primary-роль не найдена")
	}
	origProvider, origBase := rc.Provider, rc.BaseURL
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
	// Реальная смена провайдера/endpoint сбрасывает ProviderID: ключ ищется по новому endpoint,
	// а не в корзине пресета исходной роли.
	if !strings.EqualFold(strings.TrimSpace(rc.Provider), strings.TrimSpace(origProvider)) || !agent.SameEndpointURL(rc.BaseURL, origBase) {
		rc.ProviderID = ""
	}
	if rt == nil {
		rc.APIKey = ""
	} else {
		rc.APIKey = rt.ResolveRoleAPIKey(role, *rc)
	}
	return nil
}

// resolveWorkspace — обёртка над app.ResolveWorkspace (оставлена для тестов CLI).
func resolveWorkspace(flagValue string, env map[string]string) (string, error) {
	return app.ResolveWorkspace(flagValue, env)
}
func formatProjectCLI(p storage.Project, full bool) string {
	ru := i18n.Normalize(i18n.Lang()) == i18n.LangRU
	name := p.Name
	if p.Archived {
		name = i18n.T(i18n.Lang(), "projects.archivedTag", p.Name)
	}
	desc := strings.TrimSpace(p.Description)
	if !full {
		parts := []string{}
		if desc != "" {
			parts = append(parts, desc)
		}
		if len(p.Paths) > 0 {
			if ru {
				parts = append(parts, "пути: "+strings.Join(p.Paths, "; "))
			} else {
				parts = append(parts, "paths: "+strings.Join(p.Paths, "; "))
			}
		}
		if len(p.Workspaces) > 0 {
			if ru {
				parts = append(parts, "воркспейсы: "+strings.Join(p.Workspaces, ", "))
			} else {
				parts = append(parts, "workspaces: "+strings.Join(p.Workspaces, ", "))
			}
		}
		vcs := p.VCS
		if vcs == "" {
			vcs = "unknown"
		}
		parts = append(parts, "vcs: "+vcs)
		return fmt.Sprintf("- %s: %s", name, strings.Join(parts, " | "))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n", name)
	if ru {
		if desc != "" {
			fmt.Fprintf(&b, "описание: %s\n", desc)
		}
		if len(p.Paths) > 0 {
			b.WriteString("пути:\n")
		} else {
			b.WriteString("пути: —\n")
		}
	} else {
		if desc != "" {
			fmt.Fprintf(&b, "description: %s\n", desc)
		}
		if len(p.Paths) > 0 {
			b.WriteString("paths:\n")
		} else {
			b.WriteString("paths: —\n")
		}
	}
	for _, path := range p.Paths {
		fmt.Fprintf(&b, "  - %s\n", path)
	}
	if len(p.Workspaces) > 0 {
		if ru {
			b.WriteString("воркспейсы:\n")
		} else {
			b.WriteString("workspaces:\n")
		}
		for _, ws := range p.Workspaces {
			fmt.Fprintf(&b, "  - %s\n", ws)
		}
	}
	fmt.Fprintf(&b, "vcs: %s\ncreated_at: %s\nupdated_at: %s", p.VCS, p.CreatedAt, p.UpdatedAt)
	return b.String()
}

func runProjects(args []string, rootDir, settingsDir string) int {
	rootDir, settingsDir = ensureSettings(rootDir, settingsDir)
	if err := config.LoadSettings(settingsDir, rootDir); err != nil {
		fmt.Fprintf(os.Stderr, t("cli.warn.prefix")+"\n", security.Redact(err.Error()))
	}
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		fmt.Println(t("projects.usage"))
		if len(args) == 0 {
			return 1
		}
		return 0
	}
	cfg := config.LoadConfig(config.OSEnv(), settingsDir)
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
		workspaces := []string{}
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
			case arg == "--workspace" || strings.HasPrefix(arg, "--workspace="):
				v, ok := takeValue()
				if !ok {
					return fail(fmt.Errorf("%s", t("cli.error.flagValue", "--workspace")))
				}
				workspaces = append(workspaces, v)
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
		project, err := store.AddProject(storage.Project{Name: name, Description: description, Paths: paths, Workspaces: workspaces})
		if err != nil {
			return fail(err)
		}
		detail := strings.Join(project.Paths, "; ")
		if len(project.Workspaces) > 0 {
			wsText := "workspaces: " + strings.Join(project.Workspaces, ", ")
			if i18n.Normalize(i18n.Lang()) == i18n.LangRU {
				wsText = "воркспейсы: " + strings.Join(project.Workspaces, ", ")
			}
			if detail == "" {
				detail = wsText
			} else {
				detail += "; " + wsText
			}
		}
		fmt.Println(t("projects.added", project.Name+" ("+detail+")"))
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
	case "rename":
		if len(rest) != 2 {
			return fail(errors.New(t("projects.usage")))
		}
		oldName := strings.TrimSpace(rest[0])
		before, err := store.GetProject(oldName)
		if err != nil {
			return fail(err)
		}
		if before == nil {
			return fail(fmt.Errorf("%s", t("projects.notFound", oldName)))
		}
		renamed, err := store.RenameProject(oldName, rest[1])
		if err != nil {
			return fail(err)
		}
		fmt.Println(t("projects.renamed", before.Name, renamed.Name))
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
	line := fmt.Sprintf(t("cli.summary"),
		stats.SessionID, stats.Totals.Calls,
		joinOrDash(stats.Models), joinOrDash(stats.Providers), joinOrDash(stats.ReasoningEfforts),
		stats.Totals.PromptTokens, stats.Totals.CompletionTokens, stats.Totals.ReasoningTokens, stats.Totals.TotalTokens,
		seconds, orDash(stats.StartedAt), orDash(stats.EndedAt), stats.Sessions)
	extra := make([]string, 0, 3)
	if stats.Totals.CacheReadTokens > 0 || stats.Totals.CacheCreationTokens > 0 {
		extra = append(extra, t("cli.summary.cache", stats.Totals.CacheReadTokens, stats.Totals.CacheCreationTokens))
	}
	if stats.ToolCalls > 0 {
		extra = append(extra, t("cli.summary.tools", stats.ToolCalls, float64(stats.ToolDurationMs)/1000.0))
	}
	if stats.Totals.CostUSD > 0 {
		extra = append(extra, t("cli.summary.cost", fsutil.FormatCostUSD(stats.Totals.CostUSD)))
	}
	if len(extra) > 0 {
		line += " · " + strings.Join(extra, " · ")
	}
	return line
}

func runSetup(args []string, rootDir, settingsDir string) int {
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
				fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", t("cli.error.unknownArg", arg, "ares setup [--provider openai|anthropic] [--base-url URL] [--model M] [--api-key K] [--reasoning-effort minimal|low|medium|high|xhigh|max] [--lang en|ru] [--yes]"))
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
	rootDir, settingsDir = ensureSettings(rootDir, settingsDir)
	interactive := isTerminal(os.Stdin) && !opts.Yes
	answers, err := setup.Run(settingsDir, os.Stdin, os.Stdout, interactive, opts)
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
	fmt.Println(i18n.T(lang, "cli.setup.saved", config.SettingsDBPath(settingsDir)))
	fmt.Println(i18n.T(lang, "cli.setup.savedLine", answers.Provider, security.MaskURL(answers.BaseURL), answers.Model, keyState, effort))
	return 0
}

func runRoles(args []string, rootDir, settingsDir string) int {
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
	rootDir, settingsDir = ensureSettings(rootDir, settingsDir)
	if err := config.LoadSettings(settingsDir, rootDir); err != nil {
		fmt.Fprintf(os.Stderr, t("cli.warn.prefix")+"\n", security.Redact(err.Error()))
	}
	env := config.OSEnv()
	cfg := config.LoadConfig(env, settingsDir)
	toolList := buildTools()
	rolesCfg, err := roles.Load(&cfg, settingsDir, env, roles.ToolNames(toolList))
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
	Mode               string   `json:"mode,omitempty"`
	Hidden             bool     `json:"hidden,omitempty"`
	Provider           string   `json:"provider"`
	ProviderID         string   `json:"provider_id,omitempty"`
	Model              string   `json:"model"`
	BaseURL            string   `json:"base_url"`
	ReasoningEffort    string   `json:"reasoning_effort,omitempty"`
	LLMTimeout         int      `json:"llm_timeout"`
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
			Mode:               r.Mode,
			Hidden:             r.Hidden,
			Provider:           r.Provider,
			ProviderID:         r.ProviderID,
			Model:              r.Model,
			BaseURL:            security.MaskURL(r.BaseURL),
			ReasoningEffort:    r.ReasoningEffort,
			LLMTimeout:         r.LLMTimeout,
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
		maxSteps := tr("roles.maxStepsUnlimited")
		if r.MaxSteps != 0 {
			maxSteps = strconv.Itoa(r.MaxSteps)
		}
		lines = append(lines, tr("roles.modelLine", r.Model, security.MaskURL(r.BaseURL), maxSteps, r.LLMTimeout))
		effort := r.ReasoningEffort
		if effort == "" {
			effort = tr("roles.none")
		}
		mode := r.Mode
		if mode == "" {
			mode = tr("roles.none")
		}
		lines = append(lines, tr("roles.providerLine", mode, r.Provider, effort))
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
