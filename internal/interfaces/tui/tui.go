package tui

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"ares/internal/agent"
	"ares/internal/app"
	"ares/internal/buildinfo"
	"ares/internal/config"
	"ares/internal/i18n"
	"ares/internal/knowledge"
	"ares/internal/llm"
	"ares/internal/prompttpl"
	"ares/internal/security"
	"ares/internal/setup"
	"ares/internal/storage"
	"ares/internal/updater"
)

// Options — параметры запуска TUI.
type Options struct {
	RootDir   string
	Workspace string
	Projects  []string
	In        io.Reader
	Out       io.Writer
	Err       io.Writer
	// Env — окружение (nil = config.OSEnv()); для тестов можно передать свой map.
	Env map[string]string
	// LLMFactory — переопределение LLM по ролям (тесты).
	LLMFactory func(role agent.RoleName, model string) agent.LlmLike
	// SettingsDir — каталог настроек (обычно ~/.ares); пусто = config.SettingsDir(rootDir, env).
	SettingsDir string
	// TUI — режим интерфейса: "" | "auto" (полноэкранный на настоящем терминале),
	// "line" (построчный) или "full" (полноэкранный; на не-TTY остаётся line).
	TUI string
	// Theme — тема полноэкранного TUI: "" (ARES_THEME или dark) | dark | light | mono.
	Theme string
	// Terminal — инъекция терминала (тесты). Не nil — включает полноэкранный режим.
	Terminal Terminal
	// ShellRunner — переопределение запуска !команды (тесты).
	ShellRunner func(ctx context.Context, command, cwd string) (string, error)
	// Resume — открыть выбор сессии (resume) сразу при старте: в полноэкранном
	// режиме — диалог /resume, в построчном — список сессий как /resume.
	Resume bool
	// Tools — ограничение набора инструментов primary-роли (--tools); пусто = без ограничений.
	Tools []string
	// ScopedModels — фильтр предлагаемых моделей (--models); пусто = ARES_SCOPED_MODELS из env.
	ScopedModels []string
	// SessionsDir — отдельный каталог сессий (--session-dir); пусто = <dataDir>/sessions.
	SessionsDir string
	// UpdateReplace — замена бинарника при самообновлении (nil — updater.ReplaceExecutable); тесты.
	UpdateReplace func([]byte) error
}

// fullscreenEnabled выбирает полноэкранный режим: явный Terminal (тесты) или
// настоящий терминал на вводе и выводе при разрешающем режиме.
// На не-TTY (пайпы, файлы, NUL) полноэкранный режим не включается никогда.
func fullscreenEnabled(opts Options, in io.Reader, out io.Writer, env map[string]string) bool {
	if opts.Terminal != nil {
		return true
	}
	mode := strings.ToLower(strings.TrimSpace(opts.TUI))
	if mode == "" && env != nil {
		mode = strings.ToLower(strings.TrimSpace(env["ARES_TUI"]))
	}
	if mode == "line" {
		return false
	}
	// Режим "auto"/"full"/"fullscreen" и неизвестное значение ведут себя
	// одинаково: полноэкранный режим только на настоящем терминале.
	return isTerminalReader(in) && IsTerminal(out)
}

// Run запускает TUI-чат (полноэкранный на терминале, line-based иначе).
// Возвращает код выхода.
func Run(opts Options) int {
	updater.CleanupOldBackups()
	in := opts.In
	if in == nil {
		in = os.Stdin
	}
	out := opts.Out
	if out == nil {
		out = os.Stdout
	}
	errOut := opts.Err
	if errOut == nil {
		errOut = os.Stderr
	}
	env := opts.Env
	if env == nil {
		env = config.OSEnv()
	}
	rootDir := strings.TrimSpace(opts.RootDir)
	if rootDir == "" {
		rootDir = config.ResolveRootDir(env)
	}
	// Каталог настроек (обычно ~/.ares): перенос старых настроек из корня ARES и загрузка ares.db.
	// ARES_HOME читается только из окружения процесса (не из .env).
	res := config.ApplySettings(rootDir, env, opts.SettingsDir)
	settingsDir := res.SettingsDir
	if res.AdoptErr != nil {
		fmt.Fprintf(errOut, "%s\n", i18n.T(i18n.Lang(), "cli.warn.settingsAdopt", security.Redact(res.Target), security.Redact(res.AdoptErr.Error())))
	} else if len(res.Adopted) > 0 {
		fmt.Fprintf(errOut, "%s\n", i18n.T(i18n.Lang(), "cli.notice.settingsAdopted", security.Redact(settingsDir), security.Redact(rootDir), strings.Join(res.Adopted, ", ")))
	}
	if res.SettingsErr != nil {
		fmt.Fprintf(errOut, "%s\n", i18n.T(i18n.Lang(), "tui.error", security.Redact(res.SettingsErr.Error())))
	}
	// Ни один провайдер не подключён — предложить подключить (шаг необязательный, отказ допустим).
	if err := setup.OfferProviderConnect(settingsDir, in, out, isTerminalReader(in)); err != nil {
		fmt.Fprintf(errOut, "%s\n", i18n.T(i18n.Lang(), "tui.error", security.Redact(err.Error())))
		return 1
	}
	// Настройки из ares.db экспортированы в окружение процесса — обновляем снимок,
	// чтобы app.New увидел их (например, ARES_QUEUE_MODE). Свой opts.Env (тесты) не трогаем.
	if opts.Env == nil {
		env = config.OSEnv()
	}
	rt, err := app.New(app.Options{
		RootDir:      rootDir,
		SettingsDir:  settingsDir,
		Workspace:    opts.Workspace,
		Projects:     opts.Projects,
		Env:          env,
		LLMFactory:   opts.LLMFactory,
		Tools:        opts.Tools,
		ScopedModels: opts.ScopedModels,
		SessionsDir:  opts.SessionsDir,
	})
	if err != nil {
		fmt.Fprintf(errOut, "%s\n", i18n.T(i18n.Lang(), "tui.error", security.Redact(err.Error())))
		return 1
	}
	for _, w := range rt.Warnings {
		fmt.Fprintln(errOut, w)
	}
	defer rt.Close()
	lang := i18n.Normalize(rt.Config.Lang)
	if fullscreenEnabled(opts, in, out, env) {
		return runFullscreen(opts, rt, lang, env, errOut)
	}
	return runLine(rt, lang, env, in, out, errOut, opts.ShellRunner, opts.Resume, opts.UpdateReplace)
}

// runLine — построчный (line-based) TUI-чат.
func runLine(rt *app.Runtime, lang string, env map[string]string, in io.Reader, out, errOut io.Writer, shellRunner func(ctx context.Context, command, cwd string) (string, error), resume bool, updateReplace func([]byte) error) int {
	color := ColorEnabled(IsTerminal(out), env)
	tr := func(key string, args ...any) string { return i18n.T(lang, key, args...) }
	templates := loadTemplates(rt)
	startedAt := trialNowFn()
	lastOfferedTrial := ""

	var current *storage.Session
	autoTitle := false
	// ARES_OPEN_SESSION — открыть указанную сессию (плавный перезапуск): как /sessions <id>.
	// Выполняется до приветствия/списка --resume, чтобы они показали её текущей.
	opened := false
	if id := strings.TrimSpace(env[OpenSessionEnv]); id != "" {
		if found := lookupPrimarySession(rt, id); found != nil {
			current = found
			autoTitle = false
			opened = true
		}
	}
	printWelcome := func() {
		sessionLabel := tr("tui.noSession")
		if current != nil {
			sessionLabel = current.ID
		}
		for _, ln := range asciiLogo {
			fmt.Fprintln(out, paint(ln, ansiCyan+ansiBold, color))
		}
		fmt.Fprintln(out, paint(tr("tui.logo.tagline")+" · "+displayVersion(buildinfo.Version), ansiBold, color))
		fmt.Fprintln(out, paint("═══ "+tr("tui.welcome", rt.Primary, rt.Workspace, sessionLabel)+" ═══", ansiBold, color))
	}
	printResume := func() {
		sessions, err := rt.Storage.ListSessions()
		if err != nil {
			fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
			return
		}
		currentID := ""
		if current != nil {
			currentID = current.ID
		}
		fmt.Fprintln(out, FormatSessions(sessions, currentID, lang, rt.Storage))
		fmt.Fprintln(out, tr("tui.resume.lineHint"))
	}
	printWelcome()
	fmt.Fprintln(out, tr("tui.help.startupHintLine"))
	// Предложение обновления — до списка --resume и до цикла ввода: ответ y/N
	// читается из того же reader и не должен съедать первую введённую строку.
	reader := bufio.NewReader(in)
	if u, repo := checkStartupUpdate(rt, env, 5*time.Second); u != nil {
		if isTerminalReader(in) {
			fmt.Fprint(out, tr("tui.update.available", u.Latest, u.Current)+" [y/N] ")
			line, _ := reader.ReadString('\n')
			if updateAccepted(line) {
				installCtx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
				err := updater.Install(installCtx, u, nil, updateReplace)
				cancel()
				if err != nil {
					fmt.Fprintln(errOut, tr("tui.update.failed", security.MaskURLs(security.Redact(err.Error()))))
				} else {
					fmt.Fprintln(out, tr("tui.update.done", u.Latest))
				}
			} else {
				_ = updater.MarkSkipped(rt.SettingsDir, repo, u.Latest)
				fmt.Fprintln(out, tr("tui.update.declined"))
			}
		} else {
			fmt.Fprintln(out, tr("tui.update.notice", u.Latest, u.Current))
		}
	}
	if resume {
		printResume()
	}
	if opened {
		fmt.Fprintln(out, tr("tui.sessionLoaded", cleanSingleLine(current.ID), cleanSingleLine(current.Title)))
	}
	// Активная сессия создаётся сразу при старте (после списка --resume) — до
	// первого сообщения, чтобы /session, /name, /clone и другие команды
	// работали сразу; приветствие показывает её id.
	if !opened {
		if s, err := createActiveSession(rt, lang); err != nil {
			fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
		} else {
			current = s
			autoTitle = true
			fmt.Fprintln(out, tr("tui.session.startLine", cleanSingleLine(s.ID), cleanSingleLine(s.Title)))
		}
	}
	if lineTrialStartupChoice(rt, lang, tr, reader, out, errOut, current, trialLineInteractiveFn(in)) {
		return 0
	}
	sawError := false
	emit := func(event agent.AgentEvent) {
		// Ошибки субагентов не отменяют отчёт об ошибке собственного прогона.
		runRole := agent.RoleName(rt.Primary)
		if current != nil && current.Role != "" {
			runRole = agent.RoleName(current.Role)
		}
		if event.Type == agent.EventError && (event.Role == "" || event.Role == runRole) {
			sawError = true
		}
		if text := FormatEvent(event, lang, color); text != "" {
			fmt.Fprint(out, text)
		}
	}

	for {
		fmt.Fprint(out, tr("tui.prompt"))
		line, readErr := reader.ReadString('\n')
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			if strings.HasPrefix(trimmed, `\!`) {
				// Экранированный «!» — обычное сообщение без обратного слэша.
				trimmed = trimmed[1:]
			} else if strings.HasPrefix(trimmed, "!") {
				command := strings.TrimSpace(trimmed[1:])
				if command == "" {
					fmt.Fprintln(out, tr("tui.error", tr("tui.shell.usage")))
					continue
				}
				runner := shellRunner
				if runner == nil {
					runner = runShellCommand
				}
				fmt.Fprintln(out, sanitizeText("$ "+command))
				raw, runErr := runner(context.Background(), command, shellWorkingDir(rt.Workspace, rt.RootDir))
				text := formatShellResult(raw, runErr, lang)
				fmt.Fprintln(out, sanitizeText(text))
				if current != nil {
					content := "$ " + command + "\n\n" + text
					if addErr := rt.Storage.AddMessage(current.ID, llm.Message{Role: "user", Content: content}); addErr != nil {
						fmt.Fprintln(out, tr("tui.error", security.Redact(addErr.Error())))
					}
				}
				continue
			}
			cmd, isCmd := ParseCommand(trimmed)
			if isCmd {
				if _, builtin := FindCommand(cmd.Name); !builtin {
					if tpl, ok := findTemplate(templates, cmd.Name); ok {
						expanded := prompttpl.Expand(tpl.Body, prompttpl.ParseArgs(cmd.Arg))
						if strings.TrimSpace(expanded) == "" {
							fmt.Fprintln(out, tr("tui.error", tr("tui.template.empty", tpl.Name)))
							continue
						}
						trimmed = expanded
						isCmd = false
					}
				}
			}
			if isCmd {
				switch cmd.Name {
				case "quit", "exit":
					fmt.Fprintln(out, tr("tui.goodbye"))
					return 0
				case "help":
					fmt.Fprintln(out, tr("tui.help"))
					if tplLines := helpLines(templateSpecs(templates), lang); len(tplLines) > 0 {
						fmt.Fprintln(out, strings.Join(tplLines, "\n"))
					}
					fmt.Fprintln(out, tr("tui.help.keys"))
				case "sessions":
					arg := strings.TrimSpace(cmd.Arg)
					first, rest, _ := strings.Cut(arg, " ")
					rest = strings.TrimSpace(rest)
					switch strings.ToLower(first) {
					case "new":
						if rest != "" {
							fmt.Fprintln(out, tr("tui.error", tr("tui.sessions.newUsage")))
							continue
						}
						s, err := createActiveSession(rt, lang)
						if err != nil {
							fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
							continue
						}
						current = s
						autoTitle = true
						fmt.Fprintln(out, tr("tui.session.newInfo", cleanSingleLine(s.ID), cleanSingleLine(s.Title)))
						continue
					case "import":
						imported, text, err := importSessionFile(rt, current, rest, lang)
						if err != nil {
							fmt.Fprintln(out, tr("tui.error", security.MaskURLs(security.Redact(err.Error()))))
							continue
						}
						if imported != nil {
							current = imported
							autoTitle = false
						}
						fmt.Fprintln(out, text)
						continue
					}
					if arg != "" && !strings.HasPrefix(arg, "--") && !strings.ContainsAny(arg, " \t") {
						// Голый одиночный id — переключиться на сессию (бывший /use <id>).
						found, err := rt.Storage.GetSession(arg)
						if err != nil {
							fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
							continue
						}
						if found == nil || !rt.Roles.IsPrimaryRole(found.Role) {
							fmt.Fprintln(out, tr("tui.error", tr("tui.sessionNotFound", arg, rt.Primary)))
							continue
						}
						current = found
						autoTitle = false
						fmt.Fprintln(out, tr("tui.sessionLoaded", cleanSingleLine(found.ID), cleanSingleLine(found.Title)))
						continue
					}
					var sessions []storage.Session
					var err error
					filtered := arg != ""
					if filtered {
						filter, perr := parseSessionFilter(arg)
						if perr != nil {
							fmt.Fprintln(out, tr("tui.error", formatSessionFilterError(perr, lang)))
							continue
						}
						sessions, err = rt.Storage.SearchSessions(filter)
					} else {
						sessions, err = rt.Storage.ListSessions()
					}
					if err != nil {
						fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
						continue
					}
					if filtered && len(sessions) == 0 {
						fmt.Fprintln(out, tr("tui.sessionsNotFound"))
						continue
					}
					currentID := ""
					if current != nil {
						currentID = current.ID
					}
					fmt.Fprintln(out, FormatSessions(sessions, currentID, lang, rt.Storage))
				case "knowledge":
					store := knowledge.New(rt.Config.KnowledgeDir)
					if cmd.Arg == "" {
						notes, err := store.List()
						if err != nil {
							fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
							continue
						}
						fmt.Fprintln(out, FormatKnowledgeList(notes, lang))
					} else {
						found, err := store.Search(cmd.Arg, 10)
						if err != nil {
							fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
							continue
						}
						fmt.Fprintln(out, FormatKnowledgeSearch(found, lang))
					}
				case "project":
					arg := strings.TrimSpace(cmd.Arg)
					if arg == "" {
						// Активные проекты + привязанные архивные с маркерами [x]/[ ].
						if current != nil {
							fmt.Fprintln(out, FormatProjectToggles(sessionProjectChoices(rt.Storage, *current), sessionLinkedProjects(*current), lang))
						} else {
							all, err := rt.Storage.ListProjects()
							if err != nil {
								fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
								continue
							}
							active := make([]storage.Project, 0, len(all))
							for _, p := range all {
								if !p.Archived {
									active = append(active, p)
								}
							}
							fmt.Fprintln(out, FormatProjectToggles(active, nil, lang))
						}
						fmt.Fprintln(out, tr("tui.project.usage"))
						continue
					}
					if current == nil {
						fmt.Fprintln(out, tr("tui.error", tr("tui.project.noSession")))
						continue
					}
					sub, rest, _ := strings.Cut(arg, " ")
					rest = strings.TrimSpace(rest)
					switch {
					case strings.EqualFold(arg, "list"):
						fmt.Fprintln(out, FormatProjectLinks(rt.Storage, *current, lang))
					case strings.EqualFold(arg, "none") || arg == "-":
						updated, err := rt.Storage.SetSessionProjects(current.ID, nil)
						if err != nil {
							fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
							continue
						}
						if updated != nil {
							current = updated
						}
						fmt.Fprintln(out, tr("tui.project.detachedAll"))
					case strings.EqualFold(sub, "rm"):
						if rest == "" {
							fmt.Fprintln(out, tr("tui.error", tr("tui.project.usage")))
							continue
						}
						updated, removed, err := rt.Storage.RemoveSessionProject(current.ID, rest)
						if err != nil {
							fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
							continue
						}
						if updated != nil {
							current = updated
						}
						if !removed {
							fmt.Fprintln(out, tr("tui.error", tr("tui.project.notLinked", rest)))
							continue
						}
						fmt.Fprintln(out, tr("tui.project.removed", rest))
					default:
						updated, err := rt.Storage.AddSessionProject(current.ID, arg)
						if err != nil {
							fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
							continue
						}
						if updated != nil {
							current = updated
						}
						linked := []string{arg}
						if current != nil {
							linked = sessionLinkedProjects(*current)
						}
						fmt.Fprintln(out, tr("tui.project.selected", strings.Join(linked, ", ")))
					}
				case "workspace":
					arg := strings.TrimSpace(cmd.Arg)
					if arg != "" && !strings.EqualFold(arg, "list") {
						sub, rest, _ := strings.Cut(arg, " ")
						if strings.EqualFold(sub, "favorite") || strings.EqualFold(sub, "favorites") {
							// Бывший /favorite: add/rm/list (сессия не нужна).
							farg := strings.TrimSpace(rest)
							if farg == "" || strings.EqualFold(farg, "list") {
								favs, err := rt.Storage.ListFavorites()
								if err != nil {
									fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
									continue
								}
								fmt.Fprintln(out, FormatFavorites(favs, lang))
								continue
							}
							fsub, fpath, _ := strings.Cut(farg, " ")
							fpath = strings.TrimSpace(fpath)
							switch strings.ToLower(fsub) {
							case "add":
								if fpath == "" {
									fmt.Fprintln(out, tr("tui.error", tr("tui.favorite.usage")))
									continue
								}
								added, err := rt.Storage.AddFavorite(fpath)
								if err != nil {
									fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
									continue
								}
								fmt.Fprintln(out, tr("tui.favorite.added", added))
							case "rm":
								if fpath == "" {
									fmt.Fprintln(out, tr("tui.error", tr("tui.favorite.usage")))
									continue
								}
								removed, err := rt.Storage.RemoveFavorite(fpath)
								if err != nil {
									fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
									continue
								}
								if !removed {
									fmt.Fprintln(out, tr("tui.error", tr("tui.favorite.notFound", fpath)))
									continue
								}
								fmt.Fprintln(out, tr("tui.favorite.removed", fpath))
							default:
								fmt.Fprintln(out, tr("tui.error", tr("tui.favorite.usage")))
							}
							continue
						}
					}
					if current == nil {
						fmt.Fprintln(out, tr("tui.error", tr("tui.workspace.noSession")))
						continue
					}
					if arg == "" || strings.EqualFold(arg, "list") {
						effective, err := rt.Storage.EffectiveWorkspaces(current.ID)
						if err != nil {
							fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
							continue
						}
						named := linkedWorkspaceEntries(rt.Storage, current.WorkspaceNames)
						fmt.Fprintln(out, FormatWorkspaces(current.Workspaces, named, effective, lang))
						if favs, ferr := rt.Storage.ListFavorites(); ferr == nil {
							fmt.Fprintln(out, FormatFavorites(favs, lang))
						}
						continue
					}
					sub, rest, _ := strings.Cut(arg, " ")
					rest = strings.TrimSpace(rest)
					switch strings.ToLower(sub) {
					case "add":
						if rest == "" {
							fmt.Fprintln(out, tr("tui.error", tr("tui.workspace.usage")))
							continue
						}
						ws, err := rt.Storage.GetWorkspace(rest)
						if err != nil {
							fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
							continue
						}
						if ws != nil {
							updated, err := rt.Storage.AddSessionWorkspaceName(current.ID, rest)
							if err != nil {
								fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
								continue
							}
							if updated != nil {
								current = updated
							}
							fmt.Fprintln(out, tr("tui.workspace.nameAdded", rest))
							continue
						}
						updated, err := rt.Storage.AddSessionWorkspace(current.ID, rest)
						if err != nil {
							fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
							continue
						}
						if updated != nil {
							current = updated
						}
						fmt.Fprintln(out, tr("tui.workspace.added", normalizeWorkspaceDisplay(rest)))
					case "rm":
						if rest == "" {
							fmt.Fprintln(out, tr("tui.error", tr("tui.workspace.usage")))
							continue
						}
						if containsName(current.WorkspaceNames, rest) {
							updated, removed, err := rt.Storage.RemoveSessionWorkspaceName(current.ID, rest)
							if err != nil {
								fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
								continue
							}
							if updated != nil {
								current = updated
							}
							if !removed {
								fmt.Fprintln(out, tr("tui.error", tr("tui.workspace.notAttached", rest)))
								continue
							}
							fmt.Fprintln(out, tr("tui.workspace.nameRemoved", rest))
							continue
						}
						updated, removed, err := rt.Storage.RemoveSessionWorkspace(current.ID, rest)
						if err != nil {
							fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
							continue
						}
						if updated != nil {
							current = updated
						}
						if !removed {
							fmt.Fprintln(out, tr("tui.error", tr("tui.workspace.notAttached", rest)))
							continue
						}
						fmt.Fprintln(out, tr("tui.workspace.removed", rest))
					default:
						fmt.Fprintln(out, tr("tui.error", tr("tui.workspace.usage")))
					}
				case "agent":
					arg := strings.TrimSpace(cmd.Arg)
					if arg == "" || strings.EqualFold(arg, "list") {
						fmt.Fprintln(out, agentListTextFor(rt, current, lang))
						if arg == "" {
							fmt.Fprintln(out, tr("tui.agent.usage"))
						}
						continue
					}
					if current == nil {
						fmt.Fprintln(out, tr("tui.error", tr("tui.session.noSession")))
						continue
					}
					name, _, ok := resolveAgentRole(rt.Roles, arg)
					if !ok {
						fmt.Fprintln(out, tr("tui.error", tr("tui.agent.notFound", arg, primaryAgentNames(rt.Roles))))
						continue
					}
					if !rt.Roles.IsPrimaryRole(name) {
						fmt.Fprintln(out, tr("tui.error", tr("tui.agent.notPrimary", name, primaryAgentNames(rt.Roles))))
						continue
					}
					if current.Role != name {
						updated, err := rt.SwitchSessionAgent(current.ID, name)
						if err != nil {
							fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
							continue
						}
						current = updated
					}
					fmt.Fprintln(out, tr("tui.agent.switched", name))
				case "evolution":
					rep := trialStatusFn(rt.RootDir)
					if rep.RunningFrom == "trial" {
						found := lookupPrimarySession(rt, rep.State.SessionID)
						if found == nil {
							fmt.Fprintln(out, tr("tui.error", tr("tui.evolution.noSession")))
							continue
						}
						current = found
						autoTitle = false
						fmt.Fprintln(out, tr("tui.evolution.opened", cleanSingleLine(found.ID)))
						continue
					}
					created, err := rt.Storage.CreateSession(tr("tui.evolution.sessionTitle"), rt.Primary, "")
					if err != nil {
						fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
						continue
					}
					current = &created
					autoTitle = false
					fmt.Fprintln(out, tr("tui.evolution.created", cleanSingleLine(created.ID)))
				case "settings":
					fmt.Fprintln(out, tr("tui.fullscreenOnly", cmd.Name))
				case "model":
					arg := strings.TrimSpace(cmd.Arg)
					list, lerr := loadProviderList(rt)
					if lerr != nil {
						fmt.Fprintln(out, tr("tui.error", providerLoadErrorText(lang, lerr)))
					}
					if arg == "" {
						// Эффективная модель выбранного агента текущей сессии (не глобальный конфиг).
						_, model := sessionEffectiveModelFor(rt, current)
						if strings.TrimSpace(model) == "" {
							model = rt.Config.Model
						}
						fmt.Fprintln(out, tr("tui.model.currentLine", sessionProviderDisplayFor(rt, current), model))
						continue
					}
					provider, model, err := persistModelArg(rt, list, arg, lang)
					if err != nil {
						fmt.Fprintln(out, tr("tui.error", security.MaskURLs(security.Redact(err.Error()))))
						continue
					}
					if current != nil {
						mProvider, mModel, mBaseURL := rt.Config.Provider, rt.Config.Model, rt.Config.BaseURL
						if pc := rt.Roles.PrimaryRole(); pc != nil {
							mProvider, mModel, mBaseURL = pc.Provider, pc.Model, pc.BaseURL
						}
						if err := appendModelChangeEntry(rt.Storage, current.ID, mProvider, mModel, mBaseURL); err != nil {
							fmt.Fprintln(out, tr("tui.error", security.MaskURLs(security.Redact(err.Error()))))
						}
					}
					fmt.Fprintln(out, withRoleWarningText(rt, lang, tr("tui.model.selected", provider, model), "model", "provider", "base_url"))
				case "thinking":
					arg := strings.TrimSpace(cmd.Arg)
					if arg == "" {
						fmt.Fprintln(out, tr("tui.thinking.status", thinkingLabel(rt.Config.ReasoningEffort, lang)))
						continue
					}
					value, set, ok := normalizeThinkingArg(arg)
					if !ok {
						fmt.Fprintln(out, tr("tui.error", tr("tui.thinking.invalid", arg)))
						continue
					}
					if err := persistThinking(rt, value, set); err != nil {
						fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
						continue
					}
					if current != nil {
						if err := appendThinkingChangeEntry(rt.Storage, current.ID, value); err != nil {
							fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
						}
					}
					fmt.Fprintln(out, withRoleWarningText(rt, lang, tr("tui.thinking.status", thinkingLabel(value, lang)), "reasoning_effort"))
				case "session":
					arg := strings.TrimSpace(cmd.Arg)
					if arg == "" {
						if current == nil {
							fmt.Fprintln(out, tr("tui.error", tr("tui.session.noSession")))
							continue
						}
						fmt.Fprintln(out, FormatSessionDetails(rt.Storage, *current, lang, sessionDetailsProviders(rt)))
						fmt.Fprintln(out, tr("tui.session.usage"))
						continue
					}
					sub, rest, _ := strings.Cut(arg, " ")
					rest = strings.TrimSpace(rest)
					subLower := strings.ToLower(sub)
					if current == nil {
						key := "tui.session.noSession"
						switch subLower {
						case "clone":
							key = "tui.clone.noSession"
						case "fork":
							key = "tui.fork.noSession"
						case "compact":
							key = "tui.compact.noSession"
						case "copy":
							key = "tui.copy.noSession"
						case "task":
							key = "tui.task.noSession"
						}
						fmt.Fprintln(out, tr("tui.error", tr(key)))
						continue
					}
					switch subLower {
					case "details":
						fmt.Fprintln(out, FormatSessionDetails(rt.Storage, *current, lang, sessionDetailsProviders(rt)))
					case "name":
						if rest == "" {
							fmt.Fprintln(out, tr("tui.name.current", cleanSingleLine(current.Title)))
							continue
						}
						title := sanitizeSessionTitle(rest)
						if title == "" {
							fmt.Fprintln(out, tr("tui.error", tr("tui.name.empty")))
							continue
						}
						if _, err := rt.Storage.AddSessionInfo(current.ID, title); err != nil {
							fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
							continue
						}
						if updated, err := rt.Storage.GetSession(current.ID); err == nil && updated != nil {
							current = updated
						} else {
							current.Title = title
						}
						autoTitle = false
						fmt.Fprintln(out, tr("tui.name.renamed", cleanSingleLine(current.Title)))
					case "project":
						if rest == "" {
							fmt.Fprintln(out, FormatProjectLinks(rt.Storage, *current, lang))
							continue
						}
						psub, prest, _ := strings.Cut(rest, " ")
						prest = strings.TrimSpace(prest)
						switch {
						case strings.EqualFold(rest, "list"):
							fmt.Fprintln(out, FormatProjectLinks(rt.Storage, *current, lang))
						case strings.EqualFold(rest, "none") || rest == "-":
							updated, err := rt.Storage.SetSessionProjects(current.ID, nil)
							if err != nil {
								fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
								continue
							}
							if updated != nil {
								current = updated
							}
							fmt.Fprintln(out, tr("tui.project.detachedAll"))
						case strings.EqualFold(psub, "rm"):
							if prest == "" {
								fmt.Fprintln(out, tr("tui.error", tr("tui.session.usage")))
								continue
							}
							updated, removed, err := rt.Storage.RemoveSessionProject(current.ID, prest)
							if err != nil {
								fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
								continue
							}
							if updated != nil {
								current = updated
							}
							if !removed {
								fmt.Fprintln(out, tr("tui.error", tr("tui.project.notLinked", prest)))
								continue
							}
							fmt.Fprintln(out, tr("tui.project.removed", prest))
						default:
							updated, err := rt.Storage.AddSessionProject(current.ID, rest)
							if err != nil {
								fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
								continue
							}
							if updated != nil {
								current = updated
							}
							linked := []string{rest}
							if current != nil {
								linked = sessionLinkedProjects(*current)
							}
							fmt.Fprintln(out, tr("tui.project.selected", strings.Join(linked, ", ")))
						}
					case "workspace":
						wsub, warg, _ := strings.Cut(rest, " ")
						warg = strings.TrimSpace(warg)
						switch strings.ToLower(wsub) {
						case "add":
							if warg == "" {
								fmt.Fprintln(out, tr("tui.error", tr("tui.session.usage")))
								continue
							}
							ws, err := rt.Storage.GetWorkspace(warg)
							if err != nil {
								fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
								continue
							}
							if ws != nil {
								updated, err := rt.Storage.AddSessionWorkspaceName(current.ID, warg)
								if err != nil {
									fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
									continue
								}
								if updated != nil {
									current = updated
								}
								fmt.Fprintln(out, tr("tui.workspace.nameAdded", warg))
								continue
							}
							updated, err := rt.Storage.AddSessionWorkspace(current.ID, warg)
							if err != nil {
								fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
								continue
							}
							if updated != nil {
								current = updated
							}
							fmt.Fprintln(out, tr("tui.workspace.added", normalizeWorkspaceDisplay(warg)))
						case "rm":
							if warg == "" {
								fmt.Fprintln(out, tr("tui.error", tr("tui.session.usage")))
								continue
							}
							if containsName(current.WorkspaceNames, warg) {
								updated, removed, err := rt.Storage.RemoveSessionWorkspaceName(current.ID, warg)
								if err != nil {
									fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
									continue
								}
								if updated != nil {
									current = updated
								}
								if !removed {
									fmt.Fprintln(out, tr("tui.error", tr("tui.workspace.notAttached", warg)))
									continue
								}
								fmt.Fprintln(out, tr("tui.workspace.nameRemoved", warg))
								continue
							}
							updated, removed, err := rt.Storage.RemoveSessionWorkspace(current.ID, warg)
							if err != nil {
								fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
								continue
							}
							if updated != nil {
								current = updated
							}
							if !removed {
								fmt.Fprintln(out, tr("tui.error", tr("tui.workspace.notAttached", warg)))
								continue
							}
							fmt.Fprintln(out, tr("tui.workspace.removed", warg))
						default:
							fmt.Fprintln(out, tr("tui.error", tr("tui.session.usage")))
						}
					case "task":
						if rest == "" {
							fmt.Fprintln(out, tr("tui.error", tr("tui.task.usage")))
							continue
						}
						if strings.EqualFold(rest, "none") {
							updated, err := rt.Storage.SetSessionTask(current.ID, "")
							if err != nil {
								fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
								continue
							}
							if updated != nil {
								current = updated
							}
							fmt.Fprintln(out, tr("tui.task.detached"))
							continue
						}
						fields := strings.Fields(rest)
						if len(fields) < 2 {
							fmt.Fprintln(out, tr("tui.error", tr("tui.task.usage")))
							continue
						}
						task, err := rt.Storage.SetSessionTrackerTask(current.ID, fields[0], fields[1], strings.Join(fields[2:], " "), "")
						if err != nil {
							fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
							continue
						}
						if updated, getErr := rt.Storage.GetSession(current.ID); getErr == nil && updated != nil {
							current = updated
						}
						fmt.Fprintln(out, tr("tui.task.linked", task.Source, task.SourceRef, task.Title))
					case "clone":
						hasMessages, err := sessionHasMessages(rt.Storage, current.ID)
						if err != nil {
							fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
							continue
						}
						if !hasMessages {
							fmt.Fprintln(out, tr("tui.error", tr("tui.clone.empty")))
							continue
						}
						cloned, err := rt.Storage.CloneSession(current.ID, "")
						if err != nil {
							fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
							continue
						}
						current = cloned
						autoTitle = false
						fmt.Fprintln(out, tr("tui.sessionCloned", cleanSingleLine(cloned.ID), cleanSingleLine(cloned.Title)))
					case "fork":
						fmt.Fprintln(out, tr("tui.fork.fullscreenOnly"))
					case "compact":
						system, err := rt.NewAgentSystem(nil)
						if err != nil {
							fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
							continue
						}
						res, err := system.CompactSession(context.Background(), current.ID, rest)
						if err != nil {
							fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
							continue
						}
						fmt.Fprintln(out, tr("tui.compact.done", res.TokensBefore, res.TokensAfter, res.KeptMessages, res.RemovedMessages))
					case "export":
						path, err := ExportSession(rt.Storage, *current, rt.Workspace, rt.Tctx.WorkspaceExplicit,
							rt.RootDir, rt.Config.DataDir, rt.Config.KnowledgeDir, rest, lang)
						if err != nil {
							fmt.Fprintln(out, tr("tui.error", security.MaskURLs(security.Redact(err.Error()))))
							continue
						}
						fmt.Fprintln(out, tr("tui.export.done", path))
					case "copy":
						msgs, err := rt.Storage.GetMessages(current.ID)
						if err != nil {
							fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
							continue
						}
						content := lastAssistantMessage(msgs)
						if content == "" {
							fmt.Fprintln(out, tr("tui.error", tr("tui.copy.empty")))
							continue
						}
						if err := clipboardWrite(content); err != nil {
							fmt.Fprintln(out, tr("tui.error", security.MaskURLs(security.Redact(clipboardError(err, lang).Error()))))
							continue
						}
						fmt.Fprintln(out, tr("tui.copy.done"))
					default:
						fmt.Fprintln(out, tr("tui.error", tr("tui.session.usage")))
					}
				case "detail":
					if current == nil {
						fmt.Fprintln(out, tr("tui.error", tr("tui.session.noSession")))
						continue
					}
					stats, err := rt.Storage.UsageStats(current.ID)
					if err != nil {
						fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
						continue
					}
					fmt.Fprintln(out, FormatUsageDetails(stats, current.Role, lang))
				case "tree":
					if current == nil {
						fmt.Fprintln(out, tr("tui.error", tr("tui.tree.noSession")))
						continue
					}
					entries, err := rt.Storage.GetEntries(current.ID)
					if err != nil {
						fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
						continue
					}
					branch, err := rt.Storage.GetBranchEntries(current.ID)
					if err != nil {
						fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
						continue
					}
					active := make(map[string]bool, len(branch))
					for _, e := range branch {
						active[e.ID] = true
					}
					fmt.Fprintln(out, FormatSessionTree(entries, active, current.Labels, current.LeafID, lang))
				default:
					if usage, moved := movedCommandUsage(cmd.Name); moved {
						fmt.Fprintln(out, tr("tui.cmdMoved", cmd.Name, usage))
						continue
					}
					fmt.Fprintln(out, tr("tui.unknownCommand", cmd.Name))
				}
			} else {
				images, imageNames, err := scanImages(rt, current, trimmed, lang)
				if err != nil {
					fmt.Fprintln(out, tr("tui.error", security.MaskURLs(security.Redact(err.Error()))))
					continue
				}
				sessionID := ""
				if current != nil {
					sessionID = current.ID
				}
				hadTask := current != nil && strings.TrimSpace(current.TaskID) != ""
				prep, err := rt.PrepareRun(sessionID, trimmed, "manual", "", "", nil)
				if err != nil {
					fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
					continue
				}
				if sessionID == "" {
					current = prep.Session
					fmt.Fprintln(out, paint(tr("tui.sessionCreated", prep.Session.ID, prep.Session.Title, prep.Task.ID), ansiGreen, color))
				} else {
					current = prep.Session
				}
				// Автосозданная сессия получает название из первой задачи (первого сообщения).
				if autoTitle {
					if !hadTask && prep.Task != nil {
						if title := strings.TrimSpace(prep.Task.Title); title != "" {
							if renameErr := rt.Storage.RenameSession(prep.Session.ID, title); renameErr != nil {
								fmt.Fprintln(out, tr("tui.error", security.Redact(renameErr.Error())))
							} else {
								current.Title = title
							}
						}
					}
					autoTitle = false
				}
				fmt.Fprintln(out, paint(tr("tui.thinking"), ansiDim, color))
				system, err := rt.NewAgentSystem(emit)
				if err != nil {
					fmt.Fprintln(out, tr("tui.error", security.Redact(err.Error())))
					continue
				}
				// Маркеры изображений печатаем только после успешной подготовки хода.
				for _, name := range imageNames {
					fmt.Fprintln(out, sanitizeText(tr("tui.image.block", name)))
				}
				sawError = false
				runRole := agent.RoleName(rt.Primary)
				if current != nil && current.Role != "" {
					runRole = agent.RoleName(current.Role)
				}
				var outcome *agent.RunOutcome
				runErr := runTurnWithSignals(context.Background(), func(turnCtx context.Context) error {
					var err error
					outcome, err = system.Run(turnCtx, runRole, prep.Input, agent.RunOptions{SessionID: current.ID, Images: images})
					return err
				})
				if runErr != nil && !sawError {
					// Событие error обычно уже напечатано циклом (emit); TUI продолжает работу.
					fmt.Fprintln(errOut, paint(tr("tui.error", security.Redact(runErr.Error())), ansiRed, color))
				}
				if outcome != nil {
					if stats, statsErr := rt.Storage.UsageStats(current.ID); statsErr == nil {
						if summary := FormatUsageSummary(stats, lang); summary != "" {
							fmt.Fprintln(out, paint(summary, ansiDim, color))
						}
					}
				}
				if st, ok := takeNewTrialBuild(trialStatusFn(rt.RootDir), startedAt, &lastOfferedTrial); ok {
					fmt.Fprintln(out, trialLineNotice(lang, st))
				}
			}
		}
		if readErr != nil {
			if readErr == io.EOF {
				fmt.Fprintln(out, tr("tui.goodbye"))
				return 0
			}
			fmt.Fprintln(errOut, tr("tui.error", security.Redact(readErr.Error())))
			return 1
		}
	}
}
