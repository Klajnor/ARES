package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"ares/internal/app"
	"ares/internal/buildinfo"
	"ares/internal/config"
	"ares/internal/i18n"
	"ares/internal/interfaces/tui"
	"ares/internal/interfaces/web"
	"ares/internal/restart"
	"ares/internal/roles"
	"ares/internal/sdk"
	"ares/internal/security"
	"ares/internal/selfupdate"
	"ares/internal/setup"
	"ares/internal/srcfetch"
	"ares/internal/trial"
)

func printErr(err error) {
	fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", security.Redact(err.Error()))
}

func parseWorkspaceProjectFlags(args []string, usage string) (workspace string, projects []string, help bool, err error) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--help" || arg == "-h":
			return "", nil, true, nil
		case arg == "--workspace":
			if i+1 >= len(args) || strings.TrimSpace(args[i+1]) == "" {
				return "", nil, false, fmt.Errorf("%s", t("cli.error.flagValue", "--workspace"))
			}
			i++
			workspace = args[i]
		case strings.HasPrefix(arg, "--workspace="):
			workspace = strings.TrimSpace(strings.TrimPrefix(arg, "--workspace="))
			if workspace == "" {
				return "", nil, false, fmt.Errorf("%s", t("cli.error.flagValue", "--workspace"))
			}
		case arg == "--project":
			if i+1 >= len(args) || strings.TrimSpace(args[i+1]) == "" {
				return "", nil, false, fmt.Errorf("%s", t("cli.error.flagValue", "--project"))
			}
			i++
			projects = append(projects, strings.TrimSpace(args[i]))
		case strings.HasPrefix(arg, "--project="):
			v := strings.TrimSpace(strings.TrimPrefix(arg, "--project="))
			if v == "" {
				return "", nil, false, fmt.Errorf("%s", t("cli.error.flagValue", "--project"))
			}
			projects = append(projects, v)
		default:
			return "", nil, false, fmt.Errorf("%s", t("cli.error.unknownArg", arg, usage))
		}
	}
	return workspace, projects, false, nil
}

func runTUI(args []string, rootDir, settingsDir string) int {
	usage := t("cli.tui.usage")
	// Режим и тема TUI: --line (построчный), --theme dark|light|mono;
	// остальные аргументы разбираются как --workspace/--project.
	opts := tui.Options{RootDir: rootDir, SettingsDir: settingsDir}
	var toolsFlag, modelsFlag []string
	var sessionDirFlag string
	rest := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--line":
			opts.TUI = "line"
		case arg == "--resume":
			opts.Resume = true
		case arg == "--tools" || strings.HasPrefix(arg, "--tools="):
			val, ok := flagInlineOrNext(arg, args, &i)
			if !ok || strings.TrimSpace(val) == "" {
				printErr(fmt.Errorf("%s", t("cli.error.flagValue", "--tools")))
				return 1
			}
			list, err := parseToolsList(val)
			if err != nil {
				printErr(err)
				return 1
			}
			toolsFlag = list
		case arg == "--models" || strings.HasPrefix(arg, "--models="):
			val, ok := flagInlineOrNext(arg, args, &i)
			if !ok || strings.TrimSpace(val) == "" {
				printErr(fmt.Errorf("%s", t("cli.error.flagValue", "--models")))
				return 1
			}
			list, err := parseModelsList(val)
			if err != nil {
				printErr(err)
				return 1
			}
			modelsFlag = list
		case arg == "--session-dir" || strings.HasPrefix(arg, "--session-dir="):
			val, ok := flagInlineOrNext(arg, args, &i)
			if !ok || strings.TrimSpace(val) == "" {
				printErr(fmt.Errorf("%s", t("cli.error.flagValue", "--session-dir")))
				return 1
			}
			sessionDirFlag = val
		case arg == "--theme" || strings.HasPrefix(arg, "--theme="):
			val, ok := flagInlineOrNext(arg, args, &i)
			if !ok || val == "" {
				printErr(fmt.Errorf("%s", t("cli.error.flagValue", "--theme")))
				return 1
			}
			theme := strings.ToLower(strings.TrimSpace(val))
			switch theme {
			case "dark", "light", "mono":
				opts.Theme = theme
			default:
				printErr(fmt.Errorf("%s", t("cli.error.theme", val)))
				return 1
			}
		default:
			rest = append(rest, arg)
		}
	}
	workspace, projects, help, err := parseWorkspaceProjectFlags(rest, usage)
	if err != nil {
		printErr(err)
		return 1
	}
	if help {
		fmt.Println(helpText())
		return 0
	}
	rootDir, settingsDir = ensureSettings(rootDir, settingsDir)
	opts.RootDir, opts.SettingsDir = rootDir, settingsDir
	opts.Workspace, opts.Projects = workspace, projects
	opts.Tools, opts.ScopedModels, opts.SessionsDir = toolsFlag, modelsFlag, sessionDirFlag
	startupCleanup(rootDir)
	return finishTUI(tui.Run(opts))
}

// restartLaunch — запуск нового процесса при плавном перезапуске (подменяется в тестах).
var restartLaunch = restart.Launch

// startupCleanup удаляет устаревший тестовый бинарник и состояние завершённого
// пробного запуска при старте рабочего ARES (best-effort, без вывода ошибок).
func startupCleanup(rootDir string) {
	trial.Cleanup(rootDir)
}

// finishTUI: если TUI запросил плавный перезапуск, запускает новый процесс
// (терминал к этому моменту уже восстановлен) и возвращает код выхода.
func finishTUI(code int) int {
	req := tui.ConsumeRestart()
	if req == nil {
		return code
	}
	if err := restartLaunch(*req); err != nil {
		printErr(fmt.Errorf("%s", t("cli.error.restart", security.Redact(err.Error()))))
		return 1
	}
	return 0
}

type webArgs struct {
	host       string
	port       int // -1 = не задан (взять из конфига)
	workspace  string
	projects   []string
	tools      []string
	models     []string
	sessionDir string
	help       bool
}

func parseWebArgs(args []string) (webArgs, error) {
	res := webArgs{port: -1}
	usage := "ares web [--port <n>] [--host <h>] [--workspace <dir>] [--project <name>]... [--session-dir <dir>] [--tools <list>] [--models <list>]"
	parsePort := func(raw string) error {
		n, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || n < 0 || n > 65535 {
			return fmt.Errorf("%s", t("cli.error.port", raw))
		}
		res.port = n
		return nil
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--help" || arg == "-h":
			res.help = true
			return res, nil
		case arg == "--port":
			if i+1 >= len(args) || strings.TrimSpace(args[i+1]) == "" {
				return res, fmt.Errorf("%s", t("cli.error.flagValue", "--port"))
			}
			i++
			if err := parsePort(args[i]); err != nil {
				return res, err
			}
		case strings.HasPrefix(arg, "--port="):
			if err := parsePort(strings.TrimPrefix(arg, "--port=")); err != nil {
				return res, err
			}
		case arg == "--host":
			if i+1 >= len(args) || strings.TrimSpace(args[i+1]) == "" {
				return res, fmt.Errorf("%s", t("cli.error.flagValue", "--host"))
			}
			i++
			res.host = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--host="):
			res.host = strings.TrimSpace(strings.TrimPrefix(arg, "--host="))
			if res.host == "" {
				return res, fmt.Errorf("%s", t("cli.error.flagValue", "--host"))
			}
		case arg == "--workspace" || strings.HasPrefix(arg, "--workspace="):
			val, ok := flagInlineOrNext(arg, args, &i)
			if !ok || val == "" {
				return res, fmt.Errorf("%s", t("cli.error.flagValue", "--workspace"))
			}
			res.workspace = val
		case arg == "--project" || strings.HasPrefix(arg, "--project="):
			val, ok := flagInlineOrNext(arg, args, &i)
			if !ok || val == "" {
				return res, fmt.Errorf("%s", t("cli.error.flagValue", "--project"))
			}
			res.projects = append(res.projects, val)
		case arg == "--tools" || strings.HasPrefix(arg, "--tools="):
			val, ok := flagInlineOrNext(arg, args, &i)
			if !ok || strings.TrimSpace(val) == "" {
				return res, fmt.Errorf("%s", t("cli.error.flagValue", "--tools"))
			}
			list, err := parseToolsList(val)
			if err != nil {
				return res, err
			}
			res.tools = list
		case arg == "--models" || strings.HasPrefix(arg, "--models="):
			val, ok := flagInlineOrNext(arg, args, &i)
			if !ok || strings.TrimSpace(val) == "" {
				return res, fmt.Errorf("%s", t("cli.error.flagValue", "--models"))
			}
			list, err := parseModelsList(val)
			if err != nil {
				return res, err
			}
			res.models = list
		case arg == "--session-dir" || strings.HasPrefix(arg, "--session-dir="):
			val, ok := flagInlineOrNext(arg, args, &i)
			if !ok || strings.TrimSpace(val) == "" {
				return res, fmt.Errorf("%s", t("cli.error.flagValue", "--session-dir"))
			}
			res.sessionDir = val
		default:
			return res, fmt.Errorf("%s", t("cli.error.unknownArg", arg, usage))
		}
	}
	return res, nil
}

// flagInlineOrNext возвращает значение флага "--name=value" или "--name value" (сдвигая i).
func flagInlineOrNext(arg string, args []string, i *int) (string, bool) {
	if _, val, ok := strings.Cut(arg, "="); ok {
		return strings.TrimSpace(val), true
	}
	if *i+1 >= len(args) {
		return "", false
	}
	*i++
	return strings.TrimSpace(args[*i]), true
}

func runWeb(args []string, rootDir, settingsDir string) int {
	parsed, err := parseWebArgs(args)
	if err != nil {
		printErr(err)
		return 1
	}
	if parsed.help {
		fmt.Println(helpText())
		return 0
	}
	rootDir, settingsDir = ensureSettings(rootDir, settingsDir)
	if err := setup.OfferProviderConnect(settingsDir, os.Stdin, os.Stdout, isTerminal(os.Stdin)); err != nil {
		printErr(err)
		return 1
	}
	if err := config.LoadSettings(settingsDir, rootDir); err != nil {
		fmt.Fprintf(os.Stderr, t("cli.warn.prefix")+"\n", security.Redact(err.Error()))
	}
	rt, err := app.New(app.Options{RootDir: rootDir, SettingsDir: settingsDir, Workspace: parsed.workspace, Projects: parsed.projects, Env: config.OSEnv(), Tools: parsed.tools, ScopedModels: parsed.models, SessionsDir: parsed.sessionDir})
	if err != nil {
		printErr(err)
		return 1
	}
	for _, w := range rt.Warnings {
		fmt.Fprintln(os.Stderr, w)
	}
	defer rt.Close()
	host := parsed.host
	if host == "" {
		host = rt.Config.Host
	}
	port := parsed.port
	if port < 0 {
		port = rt.Config.Port
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := web.Serve(ctx, rt, web.ListenOptions{Host: host, Port: port, Out: os.Stdout}); err != nil {
		printErr(err)
		return 1
	}
	return 0
}

// ---------- doctor ----------

type doctorGitInfo struct {
	Found   bool   `json:"found"`
	Path    string `json:"path,omitempty"`
	Version string `json:"version,omitempty"`
}

type doctorConfigInfo struct {
	Provider        string `json:"provider"`
	Model           string `json:"model"`
	BaseURL         string `json:"base_url"`
	HasAPIKey       bool   `json:"has_api_key"`
	ReasoningEffort string `json:"reasoning_effort"`
	Lang            string `json:"lang"`
	SettingsDB      string `json:"settings_db"`
}

type doctorRolesInfo struct {
	OK      bool   `json:"ok"`
	Source  string `json:"source,omitempty"`
	Primary string `json:"primary,omitempty"`
	Count   int    `json:"count"`
	Error   string `json:"error,omitempty"`
}

type doctorSourcesInfo struct {
	Dir     string `json:"dir"`
	Present bool   `json:"present"`
	IsRepo  bool   `json:"is_repo"`
}

type doctorReport struct {
	OK                bool              `json:"ok"`
	Version           string            `json:"version"`
	Commit            string            `json:"commit"`
	Repository        string            `json:"repository"`
	Upstream          string            `json:"upstream"`
	Lang              string            `json:"lang"`
	GoSDK             sdk.SDKStatus     `json:"go_sdk"`
	GoSDKExpectedDir  string            `json:"go_sdk_expected_dir"`
	Sources           doctorSourcesInfo `json:"sources"`
	Git               doctorGitInfo     `json:"git"`
	Config            doctorConfigInfo  `json:"config"`
	Roles             doctorRolesInfo   `json:"roles"`
	Workspace         string            `json:"workspace"`
	SettingsDir       string            `json:"settings_dir"`
	DataDir           string            `json:"data_dir"`
	DataDirExists     bool              `json:"data_dir_exists"`
	KnowledgeDir      string            `json:"knowledge_dir"`
	KnowledgeDirExist bool              `json:"knowledge_dir_exists"`
	IntegrationTools  int               `json:"integration_tools"`
	Issues            []string          `json:"issues"`
	Hints             []string          `json:"hints"`
	Critical          bool              `json:"critical"`
}

// Инъекции для тестов (симуляция отсутствия/неподходящей версии Go и git).
// doctorDetectGo — та же логика, что у evolve.Check/go_sdk/evolution_setup: sdk.DetectFor(rootDir)
// ищет ПЕРВЫЙ ПОДХОДЯЩИЙ Go (PATH → стандартные места, включая ~/.ares/go), а не первый из PATH.
var (
	doctorDetectGo  = func(rootDir string) sdk.Detection { return sdk.DetectFor(rootDir) }
	doctorDetectGit = detectGit
)

func detectGit() doctorGitInfo {
	path, err := exec.LookPath("git")
	if err != nil {
		return doctorGitInfo{}
	}
	version := ""
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if res, runErr := selfupdate.RunProcess(ctx, "git", []string{"--version"}, "", 5*time.Second); runErr == nil {
		version = strings.TrimSpace(res.Stdout)
	}
	return doctorGitInfo{Found: true, Path: path, Version: version}
}

// doctorGoMissingText — сообщение «Go SDK не найден»: при неизвестном требовании (Required == "")
// используется отдельная формулировка без «Go >= not determined».
func doctorGoMissingText(lang, required string) string {
	if strings.TrimSpace(required) == "" {
		return i18n.T(lang, "doctor.goMissingNoReq")
	}
	return i18n.T(lang, "doctor.goMissing", required)
}

// doctorGoUnsuitableText — сообщение «найденный Go не подходит» с учётом пустого требования.
func doctorGoUnsuitableText(lang, version, required string) string {
	if strings.TrimSpace(required) == "" {
		return i18n.T(lang, "doctor.goUnsuitableNoReq", version)
	}
	return i18n.T(lang, "doctor.goUnsuitable", version, required)
}

// doctorGoRequiredText — строка о требуемой версии Go и каталоге установки SDK.
func doctorGoRequiredText(lang, required, sdkDir string) string {
	if strings.TrimSpace(required) == "" {
		return i18n.T(lang, "doctor.goRequiredNoReq", sdkDir)
	}
	return i18n.T(lang, "doctor.goRequired", required, sdkDir)
}

// doctorSDKStatus дополняет найденный Go SDK требованием из go.mod корня ARES (или каталога
// исходников ARES, если АРЭС запущен вне репозитория), каталогом установки по умолчанию (~/.ares)
// и ожидаемым бинарником (~/.ares/go/bin/go(.exe)).
func doctorSDKStatus(det sdk.Detection, rootDir string) sdk.SDKStatus {
	installDir := sdk.DefaultInstallDir()
	required := sdk.RequiredVersionFor(rootDir)
	if required == "" {
		required = det.Required
	}
	st := sdk.SDKStatus{
		Found:          det.Found,
		Path:           det.Path,
		Version:        det.Version,
		Source:         det.Source,
		Required:       required,
		InstallDir:     installDir,
		SDKDir:         filepath.Join(installDir, "go"),
		ExpectedBinary: sdk.BinaryPath(installDir),
	}
	st.Suitable = st.Found && sdk.VersionAtLeast(st.Version, required)
	return st
}

// doctorSourcesStatus — состояние исходников ARES (каталог исходников и текущий корень).
func doctorSourcesStatus(ctx context.Context, rootDir string) doctorSourcesInfo {
	srcDir := config.SrcDir(config.OSEnv())
	info := srcfetch.Status(ctx, srcDir)
	return doctorSourcesInfo{
		Dir:     srcDir,
		Present: config.IsRepoDir(rootDir) || info.ModuleOK,
		IsRepo:  info.IsRepo,
	}
}

func buildDoctorReport(rootDir, settingsDir string, env map[string]string, cfg config.Config) doctorReport {
	lang := i18n.Normalize(cfg.Lang)
	tr := func(key string, args ...any) string { return i18n.T(lang, key, args...) }
	info := buildinfo.Resolve(context.Background(), rootDir)
	rep := doctorReport{
		Version:          info.Version,
		Commit:           info.Commit,
		Repository:       security.MaskURL(info.Repository),
		Upstream:         security.MaskURL(info.Upstream),
		Lang:             lang,
		GoSDK:            doctorSDKStatus(doctorDetectGo(rootDir), rootDir),
		GoSDKExpectedDir: sdk.DefaultInstallDir(),
		Sources:          doctorSourcesStatus(context.Background(), rootDir),
		Git:              doctorDetectGit(),
		Config: doctorConfigInfo{
			Provider:        cfg.Provider,
			Model:           cfg.Model,
			BaseURL:         security.MaskURL(cfg.BaseURL),
			HasAPIKey:       app.HasProviderAPIKey(&cfg, env, settingsDir),
			ReasoningEffort: cfg.ReasoningEffort,
			Lang:            lang,
			SettingsDB:      config.SettingsDBPath(cfg.SettingsDir),
		},
		SettingsDir:  cfg.SettingsDir,
		DataDir:      cfg.DataDir,
		KnowledgeDir: cfg.KnowledgeDir,
		Issues:       []string{},
		Hints:        []string{},
	}
	isDir := func(path string) bool {
		st, err := os.Stat(path)
		return err == nil && st.IsDir()
	}
	rep.DataDirExists = isDir(cfg.DataDir)
	rep.KnowledgeDirExist = isDir(cfg.KnowledgeDir)

	workspace, wsErr := app.ResolveWorkspace("", env)
	if wsErr != nil {
		rep.Issues = append(rep.Issues, security.Redact(wsErr.Error()))
	} else {
		rep.Workspace = workspace
	}

	toolList := buildTools()
	rolesCfg, rolesErr := roles.Load(&cfg, settingsDir, env, roles.ToolNames(toolList))
	if rolesErr != nil {
		rep.Roles = doctorRolesInfo{OK: false, Error: security.Redact(rolesErr.Error())}
		rep.Critical = true
		rep.Issues = append(rep.Issues, tr("doctor.rolesError", security.Redact(rolesErr.Error())))
	} else {
		rep.Roles = doctorRolesInfo{OK: true, Source: rolesCfg.Source, Primary: rolesCfg.Primary, Count: len(rolesCfg.Order)}
	}
	for _, tool := range toolList {
		if !roles.BuiltinToolNames[tool.Name] {
			rep.IntegrationTools++
		}
	}
	if !rep.GoSDK.Suitable {
		rep.Critical = true
		if rep.GoSDK.Found {
			rep.Issues = append(rep.Issues, doctorGoUnsuitableText(lang, rep.GoSDK.Version, rep.GoSDK.Required))
		} else {
			rep.Issues = append(rep.Issues, doctorGoMissingText(lang, rep.GoSDK.Required))
		}
		rep.Hints = append(rep.Hints, tr("doctor.hint.setupGo"))
	}
	if !rep.Sources.Present {
		// Отсутствие исходников не критично: АРЭС может работать из бинарника вне репозитория.
		rep.Hints = append(rep.Hints, tr("doctor.hint.setupSrc"))
	}
	if !rep.Git.Found {
		rep.Critical = true
		rep.Issues = append(rep.Issues, tr("doctor.gitMissing"))
	}
	rep.OK = !rep.Critical
	return rep
}

func formatDoctorText(rep doctorReport, lang string) string {
	tr := func(key string, args ...any) string { return i18n.T(lang, key, args...) }
	mark := func(ok bool) string {
		if ok {
			return "[" + tr("doctor.ok") + "]"
		}
		return "[" + tr("doctor.problem") + "]"
	}
	lines := []string{tr("doctor.title")}
	switch {
	case rep.GoSDK.Found && rep.GoSDK.Suitable:
		lines = append(lines, fmt.Sprintf("%s %s: %s", mark(true), tr("doctor.goSdk"), tr("doctor.goFound", rep.GoSDK.Path, rep.GoSDK.Version, rep.GoSDK.Source)))
	case rep.GoSDK.Found:
		lines = append(lines, fmt.Sprintf("%s %s: %s", mark(false), tr("doctor.goSdk"), doctorGoUnsuitableText(lang, rep.GoSDK.Version, rep.GoSDK.Required)))
	default:
		lines = append(lines, fmt.Sprintf("%s %s: %s", mark(false), tr("doctor.goSdk"), doctorGoMissingText(lang, rep.GoSDK.Required)))
	}
	lines = append(lines, "  "+doctorGoRequiredText(lang, rep.GoSDK.Required, rep.GoSDK.SDKDir))
	sourcesLabel := tr("doctor.sourcesMissing")
	if rep.Sources.Present {
		sourcesLabel = tr("doctor.sourcesFound")
	}
	lines = append(lines, "  "+tr("doctor.sources", rep.Sources.Dir, sourcesLabel))
	if rep.Git.Found {
		lines = append(lines, fmt.Sprintf("%s git: %s", mark(true), tr("doctor.gitFound", rep.Git.Path, rep.Git.Version)))
	} else {
		lines = append(lines, fmt.Sprintf("%s git: %s", mark(false), tr("doctor.gitMissing")))
	}
	key := tr("doctor.keyUnset")
	if rep.Config.HasAPIKey {
		key = tr("doctor.keySet")
	}
	effort := rep.Config.ReasoningEffort
	if effort == "" {
		effort = tr("doctor.effortUnset")
	}
	lines = append(lines, "  "+tr("doctor.config", rep.Config.Provider, rep.Config.Model, rep.Config.BaseURL, key, effort, rep.Config.Lang))
	if rep.Roles.OK {
		source := rep.Roles.Source
		if source == "" {
			source = tr("roles.source.builtin")
		}
		lines = append(lines, fmt.Sprintf("%s %s", mark(true), tr("doctor.roles", rep.Roles.Primary, rep.Roles.Count, source)))
	} else {
		lines = append(lines, fmt.Sprintf("%s %s", mark(false), tr("doctor.rolesError", rep.Roles.Error)))
	}
	lines = append(lines, "  "+tr("doctor.settingsDir", rep.SettingsDir))
	lines = append(lines, "  "+tr("doctor.settingsDB", rep.Config.SettingsDB))
	lines = append(lines, "  "+tr("doctor.workspace", rep.Workspace))
	existsLabel := func(ok bool) string {
		if ok {
			return tr("doctor.exists")
		}
		return tr("doctor.missing")
	}
	lines = append(lines, "  "+tr("doctor.dataDir", rep.DataDir, existsLabel(rep.DataDirExists)))
	lines = append(lines, "  "+tr("doctor.knowledgeDir", rep.KnowledgeDir, existsLabel(rep.KnowledgeDirExist)))
	lines = append(lines, "  "+tr("doctor.integrations", rep.IntegrationTools))
	lines = append(lines, "  "+tr("doctor.version", rep.Version, rep.Commit, rep.Repository, rep.Upstream))
	if len(rep.Issues) > 0 {
		lines = append(lines, tr("doctor.issues"))
		for _, issue := range rep.Issues {
			lines = append(lines, "  - "+issue)
		}
	}
	if len(rep.Hints) > 0 {
		lines = append(lines, tr("doctor.hints"))
		for _, hint := range rep.Hints {
			lines = append(lines, "  - "+hint)
		}
	}
	return strings.Join(lines, "\n")
}

func runDoctor(args []string, rootDir, settingsDir string) int {
	asJSON := false
	for _, arg := range args {
		switch arg {
		case "--json":
			asJSON = true
		case "--help", "-h":
			fmt.Println(helpText())
			return 0
		default:
			printErr(fmt.Errorf("%s", t("cli.error.unknownArg", arg, "ares doctor [--json]")))
			return 1
		}
	}
	rootDir, settingsDir = ensureSettings(rootDir, settingsDir)
	if err := config.LoadSettings(settingsDir, rootDir); err != nil {
		fmt.Fprintf(os.Stderr, t("cli.warn.prefix")+"\n", security.Redact(err.Error()))
	}
	env := config.OSEnv()
	cfg := config.LoadConfig(env, settingsDir)
	rep := buildDoctorReport(rootDir, settingsDir, env, cfg)
	if asJSON {
		data, err := json.MarshalIndent(rep, "", "  ")
		if err != nil {
			printErr(err)
			return 1
		}
		fmt.Println(string(data))
	} else {
		fmt.Println(formatDoctorText(rep, rep.Lang))
	}
	if !rep.OK {
		return 1
	}
	return 0
}

// ---------- setup-src ----------

// runSetupSrc скачивает исходники ARES в каталог исходников (~/.ares/src или --dir).
func runSetupSrc(args []string, rootDir string) int {
	var dir string
	help := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--help" || arg == "-h":
			help = true
		case arg == "--dir" || strings.HasPrefix(arg, "--dir="):
			val, ok := flagInlineOrNext(arg, args, &i)
			if !ok || val == "" {
				printErr(fmt.Errorf("%s", t("cli.error.flagValue", "--dir")))
				return 1
			}
			dir = val
		default:
			printErr(fmt.Errorf("%s", t("setupsrc.usage")))
			return 1
		}
	}
	if help {
		fmt.Println(helpText())
		return 0
	}
	installDir := strings.TrimSpace(dir)
	if installDir == "" {
		installDir = config.SrcDir(config.OSEnv())
	}
	res, err := srcfetch.Install(context.Background(), srcfetch.InstallOptions{
		Dir:     installDir,
		RootDir: rootDir,
	})
	if err != nil {
		printErr(err)
		return 1
	}
	if res.Status == srcfetch.StatusAlreadyPresent {
		fmt.Println(t("setupsrc.alreadyPresent", res.Dir))
		return 0
	}
	fmt.Println(t("setupsrc.installed", res.Dir, res.URL))
	fmt.Println(t("setupsrc.noteRestart", res.Dir))
	return 0
}

// ---------- setup-go ----------

func runSetupGo(args []string, rootDir string) int {
	var version, dir string
	noPath, yes, force, help := false, false, false, false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--help" || arg == "-h":
			help = true
		case arg == "--no-path":
			noPath = true
		case arg == "--yes":
			yes = true
		case arg == "--force":
			force = true
		case arg == "--version" || strings.HasPrefix(arg, "--version="):
			val, ok := flagInlineOrNext(arg, args, &i)
			if !ok || val == "" {
				printErr(fmt.Errorf("%s", t("cli.error.flagValue", "--version")))
				return 1
			}
			version = val
		case arg == "--dir" || strings.HasPrefix(arg, "--dir="):
			val, ok := flagInlineOrNext(arg, args, &i)
			if !ok || val == "" {
				printErr(fmt.Errorf("%s", t("cli.error.flagValue", "--dir")))
				return 1
			}
			dir = val
		default:
			printErr(fmt.Errorf("%s", t("setupgo.usage")))
			return 1
		}
	}
	if help {
		fmt.Println(helpText())
		return 0
	}
	det := sdk.DetectFor(rootDir)
	if det.Found && det.Suitable && !force {
		fmt.Println(t("setupgo.found", det.Path, det.Version, det.Source))
		return 0
	}
	if det.Found && !det.Suitable && !force {
		fmt.Println(t("setupgo.unsuitable", det.Version, det.Required, sdk.DefaultSDKDir()))
	}
	installDir := strings.TrimSpace(dir)
	if installDir == "" {
		installDir = sdk.DefaultInstallDir()
	}
	installVersion := strings.TrimSpace(version)
	if installVersion == "" {
		installVersion = sdk.RequiredVersion(rootDir)
	}
	versionLabel := installVersion
	if versionLabel == "" {
		versionLabel = "latest"
	}
	if !yes {
		if !isTerminal(os.Stdin) {
			printErr(fmt.Errorf("%s", t("setupgo.needYes")))
			return 1
		}
		fmt.Fprint(os.Stdout, t("setupgo.confirm", versionLabel, installDir))
		reader := bufio.NewReader(os.Stdin)
		line, _ := reader.ReadString('\n')
		ans := strings.ToLower(strings.TrimSpace(line))
		if ans != "y" && ans != "yes" && ans != "д" && ans != "да" {
			fmt.Println(t("setupgo.cancelled"))
			return 0
		}
	}
	res, err := sdk.Install(context.Background(), sdk.InstallOptions{
		Version: installVersion,
		Dir:     installDir,
		RootDir: rootDir,
		AddPath: !noPath,
		BaseURL: os.Getenv("ARES_GO_DL_URL"),
	})
	if err != nil {
		printErr(err)
		return 1
	}
	if ver, verr := sdk.BinaryVersion(context.Background(), res.GoPath); verr == nil {
		fmt.Println(t("setupgo.verifying", ver))
	} else {
		fmt.Println(t("setupgo.verifyFailed", security.Redact(verr.Error())))
	}
	fmt.Println(t("setupgo.installed", res.GoPath, res.Version))
	if noPath {
		fmt.Println(t("setupgo.pathSkipped"))
		if res.PathInstruction != "" {
			fmt.Println(t("setupgo.pathInstruction", res.PathInstruction))
		}
	} else if res.AddedPath {
		fmt.Println(t("setupgo.pathAdded", res.PathInstruction))
	} else if res.PathInstruction != "" {
		fmt.Println(t("setupgo.pathInstruction", res.PathInstruction))
	}
	return 0
}
