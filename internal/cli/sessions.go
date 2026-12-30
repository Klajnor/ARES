package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"ares/internal/config"
	"ares/internal/roles"
	"ares/internal/security"
	"ares/internal/sessionimport"
	"ares/internal/storage"
)

type sessionTaskSummary struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Source    string `json:"source"`
	SourceRef string `json:"source_ref,omitempty"`
	Status    string `json:"status"`
}

type sessionView struct {
	ID                  string              `json:"id"`
	Title               string              `json:"title"`
	Role                string              `json:"role"`
	Project             string              `json:"project"`
	Projects            []string            `json:"projects"`
	Workspaces          []string            `json:"workspaces"`
	WorkspaceNames      []string            `json:"workspace_names"`
	TaskID              string              `json:"task_id"`
	CreatedAt           string              `json:"created_at"`
	UpdatedAt           string              `json:"updated_at"`
	Task                *sessionTaskSummary `json:"task,omitempty"`
	EffectiveProjects   []string            `json:"effective_projects"`
	EffectiveWorkspaces []string            `json:"effective_workspaces"`
}

func buildSessionView(store *storage.Store, session storage.Session) (sessionView, error) {
	view := sessionView{
		ID:                  session.ID,
		Title:               session.Title,
		Role:                session.Role,
		Project:             session.Project,
		Projects:            append([]string{}, session.Projects...),
		Workspaces:          append([]string{}, session.Workspaces...),
		WorkspaceNames:      append([]string{}, session.WorkspaceNames...),
		TaskID:              session.TaskID,
		CreatedAt:           session.CreatedAt,
		UpdatedAt:           session.UpdatedAt,
		EffectiveProjects:   []string{},
		EffectiveWorkspaces: []string{},
	}
	if session.TaskID != "" {
		task, err := store.GetTask(session.TaskID)
		if err != nil {
			return sessionView{}, err
		}
		if task != nil {
			view.Task = &sessionTaskSummary{
				ID: task.ID, Title: task.Title, Source: task.Source, SourceRef: task.SourceRef, Status: task.Status,
			}
		}
	}
	projects, err := store.EffectiveProjects(session.ID)
	if err != nil {
		return sessionView{}, err
	}
	if projects != nil {
		view.EffectiveProjects = projects
	}
	workspaces, err := store.EffectiveWorkspaces(session.ID)
	if err != nil {
		return sessionView{}, err
	}
	if workspaces != nil {
		view.EffectiveWorkspaces = workspaces
	}
	return view, nil
}

func formatSessionLineCLI(v sessionView) string {
	orNone := func(s string) string {
		if strings.TrimSpace(s) == "" {
			return t("sessions.none")
		}
		return s
	}
	return t("sessions.line", v.ID, v.Title, v.Role, orNone(strings.Join(v.Projects, ", ")), orNone(v.TaskID), len(v.Workspaces))
}

func formatSessionDetailsCLI(v sessionView) string {
	orNone := func(s string) string {
		if strings.TrimSpace(s) == "" {
			return t("sessions.none")
		}
		return s
	}
	taskText := t("sessions.none")
	if v.Task != nil {
		src := v.Task.Source
		if v.Task.SourceRef != "" {
			src += ":" + v.Task.SourceRef
		}
		taskText = fmt.Sprintf("%s — %s (%s, %s)", v.Task.ID, v.Task.Title, src, v.Task.Status)
	}
	projects := t("sessions.none")
	if len(v.EffectiveProjects) > 0 {
		projects = strings.Join(v.EffectiveProjects, ", ")
	}
	lines := []string{
		t("sessions.details.title", v.ID, v.Title),
		t("sessions.field.role", v.Role),
		t("sessions.field.project", orNone(strings.Join(v.Projects, ", "))),
		t("sessions.field.task", taskText),
		t("sessions.field.workspaces", len(v.Workspaces)),
	}
	for _, ws := range v.Workspaces {
		lines = append(lines, "  - "+ws)
	}
	if len(v.WorkspaceNames) > 0 {
		lines = append(lines, t("sessions.field.workspaceNames", strings.Join(v.WorkspaceNames, ", ")))
	}
	lines = append(lines, t("sessions.field.effectiveProjects", projects))
	lines = append(lines, t("sessions.field.effectiveWorkspaces", len(v.EffectiveWorkspaces)))
	for _, ws := range v.EffectiveWorkspaces {
		lines = append(lines, "  - "+ws)
	}
	return strings.Join(lines, "\n")
}

func printJSONCLI(v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(data))
	return nil
}

func loadLinkStore(rootDir, settingsDir string) *storage.Store {
	rootDir, settingsDir = ensureSettings(rootDir, settingsDir)
	if err := config.LoadSettings(settingsDir, rootDir); err != nil {
		fmt.Fprintf(os.Stderr, t("cli.warn.prefix")+"\n", security.Redact(err.Error()))
	}
	cfg := config.LoadConfig(config.OSEnv(), settingsDir)
	return storage.New(cfg.DataDir)
}

func normalizeCLIPath(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New(t("storage.project.pathEmpty"))
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		return "", err
	}
	return filepath.Clean(abs), nil
}

func sameCLIPath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if a == b || (runtime.GOOS == "windows" && strings.EqualFold(a, b)) {
		return true
	}
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(ia, ib)
}

// validateDirArg проверяет, что аргумент — существующий каталог, и возвращает абсолютный путь.
func validateDirArg(raw string) (string, error) {
	info, err := os.Stat(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("%s", t("workspace.error.notFound", raw, err))
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s", t("workspace.error.notDir", raw))
	}
	return normalizeCLIPath(raw)
}

func runSessions(args []string, rootDir, settingsDir string) int {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		fmt.Println(t("sessions.usage"))
		if len(args) == 0 {
			return 1
		}
		return 0
	}
	store := loadLinkStore(rootDir, settingsDir)
	sub := args[0]
	rest := args[1:]
	fail := func(err error) int {
		fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", security.Redact(err.Error()))
		return 1
	}
	unknown := func(arg string) int {
		return fail(fmt.Errorf("%s", t("cli.error.unknownArg", arg, t("sessions.usage"))))
	}
	switch sub {
	case "list":
		filter := storage.SessionFilter{}
		asJSON := false
		for i := 0; i < len(rest); i++ {
			arg := rest[i]
			name, value, hasValue := strings.Cut(arg, "=")
			take := func() (string, bool) {
				if hasValue {
					if strings.TrimSpace(value) == "" {
						return "", false
					}
					return value, true
				}
				if i+1 >= len(rest) {
					return "", false
				}
				next := rest[i+1]
				if strings.TrimSpace(next) == "" || strings.HasPrefix(next, "--") {
					return "", false
				}
				i++
				return rest[i], true
			}
			switch name {
			case "--json":
				if hasValue {
					return unknown(arg)
				}
				asJSON = true
			case "--workspace", "--project", "--task":
				v, ok := take()
				if !ok || strings.TrimSpace(v) == "" {
					return fail(fmt.Errorf("%s", t("cli.error.flagValue", name)))
				}
				switch name {
				case "--workspace":
					filter.Workspace = v
				case "--project":
					filter.Project = v
				case "--task":
					filter.Task = v
				}
			default:
				return unknown(arg)
			}
		}
		sessions, err := store.SearchSessions(filter)
		if err != nil {
			return fail(err)
		}
		views := make([]sessionView, 0, len(sessions))
		for _, s := range sessions {
			view, err := buildSessionView(store, s)
			if err != nil {
				return fail(err)
			}
			views = append(views, view)
		}
		if asJSON {
			if err := printJSONCLI(views); err != nil {
				return fail(err)
			}
			return 0
		}
		if len(views) == 0 {
			fmt.Println(t("sessions.empty"))
			return 0
		}
		lines := make([]string, 0, len(views))
		for _, v := range views {
			lines = append(lines, formatSessionLineCLI(v))
		}
		fmt.Println(strings.Join(lines, "\n"))
		return 0
	case "show":
		asJSON := false
		id := ""
		for _, arg := range rest {
			switch {
			case arg == "--json":
				asJSON = true
			case strings.HasPrefix(arg, "--"):
				return unknown(arg)
			case id == "":
				id = strings.TrimSpace(arg)
			default:
				return fail(errors.New(t("sessions.usage")))
			}
		}
		if id == "" {
			return fail(errors.New(t("sessions.usage")))
		}
		session, err := store.GetSession(id)
		if err != nil {
			return fail(err)
		}
		if session == nil {
			return fail(fmt.Errorf("%s", t("cli.error.sessionNotFound", id)))
		}
		view, err := buildSessionView(store, *session)
		if err != nil {
			return fail(err)
		}
		if asJSON {
			if err := printJSONCLI(view); err != nil {
				return fail(err)
			}
			return 0
		}
		fmt.Println(formatSessionDetailsCLI(view))
		return 0
	case "attach":
		return runSessionsAttach(store, rest, fail, unknown)
	case "detach":
		return runSessionsDetach(store, rest, fail, unknown)
	case "import":
		return runSessionsImport(store, rest, rootDir, settingsDir, fail, unknown)
	default:
		return unknown(sub)
	}
}

// cliImportRoles возвращает primary-роль по умолчанию и проверку primary-роли для
// подсказок RoleHint внешних сессий (ошибка загрузки ролей → встроенный дефолт).
func cliImportRoles(rootDir, settingsDir string) (string, func(string) bool) {
	rootDir, settingsDir = ensureSettings(rootDir, settingsDir)
	if err := config.LoadSettings(settingsDir, rootDir); err != nil {
		fmt.Fprintf(os.Stderr, t("cli.warn.prefix")+"\n", security.Redact(err.Error()))
	}
	env := config.OSEnv()
	cfg := config.LoadConfig(env, settingsDir)
	rolesCfg, err := roles.Load(&cfg, settingsDir, env, roles.ToolNames(buildTools()))
	if err == nil && rolesCfg != nil {
		return rolesCfg.Primary, rolesCfg.IsPrimaryRole
	}
	return "orchestrator_smart", func(name string) bool {
		switch strings.TrimSpace(name) {
		case "orchestrator_smart", "orchestrator", "build", "plan":
			return true
		}
		return false
	}
}

// runSessionsImport — `ares sessions import <path>`: ARES JSONL (прежний импорт) либо
// внешняя сессия (Pi JSONL/каталог Pi-сессий, OpenCode SQLite только чтение). Роль —
// default primary (или подсказка RoleHint, если это primary-роль ARES).
func runSessionsImport(store *storage.Store, rest []string, rootDir, settingsDir string, fail func(error) int, unknown func(string) int) int {
	if len(rest) != 1 {
		return fail(errors.New(t("sessions.usage")))
	}
	path := strings.TrimSpace(rest[0])
	if path == "" || strings.HasPrefix(path, "--") {
		return fail(errors.New(t("sessions.usage")))
	}
	_, sessions, perr := sessionimport.ParseFile(path)
	if perr != nil {
		if !errors.Is(perr, sessionimport.ErrNotExternal) && !errors.Is(perr, os.ErrNotExist) {
			return fail(perr)
		}
		s, err := store.ImportSessionFromJSONL(path)
		if err != nil {
			return fail(err)
		}
		count := 0
		if msgs, err := store.GetMessages(s.ID); err == nil {
			count = len(msgs)
		}
		fmt.Println(t("sessions.imported", s.ID, s.Title, s.Role, count))
		return 0
	}
	if len(sessions) == 0 {
		return fail(errors.New(t("sessions.importEmpty")))
	}
	defaultRole, isPrimary := cliImportRoles(rootDir, settingsDir)
	for _, sess := range sessions {
		role := defaultRole
		if hint := strings.TrimSpace(sess.RoleHint); hint != "" && isPrimary(hint) {
			role = hint
		}
		header := storage.ImportHeader{Title: sess.Title, Role: role, Workspaces: sess.Workspaces}
		if !sess.CreatedAt.IsZero() {
			header.CreatedAt = sess.CreatedAt.UTC().Format(time.RFC3339Nano)
		}
		s, err := store.ImportSessionData(header, sess.Messages)
		if err != nil {
			return fail(err)
		}
		fmt.Println(t("sessions.imported", s.ID, s.Title, s.Role, len(sess.Messages)))
	}
	return 0
}

// appendUniqueCLI добавляет значения в список без дублей, сохраняя порядок.
func appendUniqueCLI(list []string, values ...string) []string {
	for _, value := range values {
		seen := false
		for _, existing := range list {
			if existing == value {
				seen = true
				break
			}
		}
		if !seen {
			list = append(list, value)
		}
	}
	return list
}

// containsCLI ищет имя проекта/workspace в списке без учёта регистра и с нормализацией
// пробелов (как storage.normalizeDisplayName): так предпроверки archival совпадают с поиском в реестре.
func containsCLI(list []string, value string) bool {
	norm := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	want := norm(value)
	for _, existing := range list {
		if strings.EqualFold(norm(existing), want) {
			return true
		}
	}
	return false
}

func runSessionsAttach(store *storage.Store, rest []string, fail func(error) int, unknown func(string) int) int {
	id := ""
	workspaces := []string{}
	favorites := []string{}
	projects := []string{}
	workspaceNames := []string{}
	taskSource, taskRef, taskTitle, taskDesc := "", "", "", ""
	taskGiven := false
	for i := 0; i < len(rest); i++ {
		arg := rest[i]
		name, value, hasValue := strings.Cut(arg, "=")
		take := func() (string, bool) {
			if hasValue {
				if strings.TrimSpace(value) == "" {
					return "", false
				}
				return value, true
			}
			if i+1 >= len(rest) {
				return "", false
			}
			next := rest[i+1]
			if strings.TrimSpace(next) == "" || strings.HasPrefix(next, "--") {
				return "", false
			}
			i++
			return rest[i], true
		}
		switch name {
		case "--workspace", "--favorite", "--project", "--workspace-name", "--task-source", "--task-ref", "--task-title", "--task-desc":
			v, ok := take()
			if !ok {
				return fail(fmt.Errorf("%s", t("cli.error.flagValue", name)))
			}
			switch name {
			case "--workspace":
				if strings.TrimSpace(v) == "" {
					return fail(fmt.Errorf("%s", t("cli.error.flagValue", name)))
				}
				workspaces = append(workspaces, v)
			case "--favorite":
				if strings.TrimSpace(v) == "" {
					return fail(fmt.Errorf("%s", t("cli.error.flagValue", name)))
				}
				favorites = append(favorites, v)
			case "--project":
				if strings.TrimSpace(v) == "" {
					return fail(fmt.Errorf("%s", t("cli.error.flagValue", name)))
				}
				projects = append(projects, strings.TrimSpace(v))
			case "--workspace-name":
				if strings.TrimSpace(v) == "" {
					return fail(fmt.Errorf("%s", t("cli.error.flagValue", name)))
				}
				workspaceNames = append(workspaceNames, strings.TrimSpace(v))
			case "--task-source":
				taskSource = v
				taskGiven = true
			case "--task-ref":
				taskRef = v
				taskGiven = true
			case "--task-title":
				taskTitle = v
				taskGiven = true
			case "--task-desc":
				taskDesc = v
				taskGiven = true
			}
		case "--":
			return unknown(arg)
		default:
			if strings.HasPrefix(arg, "--") {
				return unknown(arg)
			}
			if id != "" {
				return fail(errors.New(t("sessions.usage")))
			}
			id = strings.TrimSpace(arg)
		}
	}
	if id == "" {
		return fail(errors.New(t("sessions.usage")))
	}
	anyFlag := len(workspaces) > 0 || len(favorites) > 0 || len(projects) > 0 || len(workspaceNames) > 0 || taskGiven
	if !anyFlag {
		return fail(fmt.Errorf("%s", t("sessions.error.noFlags", t("sessions.usage"))))
	}
	if taskGiven && (strings.TrimSpace(taskSource) == "" || strings.TrimSpace(taskRef) == "") {
		return fail(errors.New(t("sessions.error.taskPair")))
	}
	session, err := store.GetSession(id)
	if err != nil {
		return fail(err)
	}
	if session == nil {
		return fail(fmt.Errorf("%s", t("cli.error.sessionNotFound", id)))
	}
	// Validate everything before applying anything: a failed attach must leave links unchanged.
	normalizedWorkspaces := make([]string, 0, len(workspaces))
	for _, ws := range workspaces {
		abs, err := validateDirArg(ws)
		if err != nil {
			return fail(err)
		}
		normalizedWorkspaces = append(normalizedWorkspaces, abs)
	}
	matchedFavorites := make([]string, 0, len(favorites))
	if len(favorites) > 0 {
		favs, err := store.ListFavorites()
		if err != nil {
			return fail(err)
		}
		for _, raw := range favorites {
			abs, err := validateDirArg(raw)
			if err != nil {
				return fail(err)
			}
			matched := ""
			for _, fav := range favs {
				if sameCLIPath(fav, abs) {
					matched = fav
					break
				}
			}
			if matched == "" {
				return fail(fmt.Errorf("%s", t("sessions.error.notFavorite", raw)))
			}
			matchedFavorites = append(matchedFavorites, matched)
		}
	}
	for _, name := range projects {
		found, err := store.GetProject(name)
		if err != nil {
			return fail(err)
		}
		if found == nil {
			return fail(fmt.Errorf("%s", t("projects.notFound", name)))
		}
		if found.Archived && !containsCLI(session.Projects, name) {
			return fail(fmt.Errorf("%s", t("storage.project.archived", name)))
		}
	}
	for _, name := range workspaceNames {
		found, err := store.GetWorkspace(name)
		if err != nil {
			return fail(err)
		}
		if found == nil {
			return fail(fmt.Errorf("%s", t("storage.workspace.notFound", name)))
		}
		if found.Archived && !containsCLI(session.WorkspaceNames, name) {
			return fail(fmt.Errorf("%s", t("storage.workspace.archived", name)))
		}
	}
	for _, ws := range normalizedWorkspaces {
		if _, err := store.AddSessionWorkspace(id, ws); err != nil {
			return fail(err)
		}
	}
	for _, fav := range matchedFavorites {
		if _, err := store.AddSessionWorkspace(id, fav); err != nil {
			return fail(err)
		}
	}
	if len(projects) > 0 {
		if _, err := store.SetSessionProjects(id, appendUniqueCLI(append([]string{}, session.Projects...), projects...)); err != nil {
			return fail(err)
		}
	}
	if len(workspaceNames) > 0 {
		if _, err := store.SetSessionWorkspaceNames(id, appendUniqueCLI(append([]string{}, session.WorkspaceNames...), workspaceNames...)); err != nil {
			return fail(err)
		}
	}
	if taskGiven {
		if _, err := store.SetSessionTrackerTask(id, taskSource, taskRef, taskTitle, taskDesc); err != nil {
			return fail(err)
		}
	}
	updated, err := store.GetSession(id)
	if err != nil {
		return fail(err)
	}
	if updated == nil {
		return fail(fmt.Errorf("%s", t("cli.error.sessionNotFound", id)))
	}
	view, err := buildSessionView(store, *updated)
	if err != nil {
		return fail(err)
	}
	fmt.Println(formatSessionDetailsCLI(view))
	return 0
}

func runSessionsDetach(store *storage.Store, rest []string, fail func(error) int, unknown func(string) int) int {
	id := ""
	workspaces := []string{}
	detachProject := false
	detachTask := false
	for i := 0; i < len(rest); i++ {
		arg := rest[i]
		name, value, hasValue := strings.Cut(arg, "=")
		take := func() (string, bool) {
			if hasValue {
				if strings.TrimSpace(value) == "" {
					return "", false
				}
				return value, true
			}
			if i+1 >= len(rest) {
				return "", false
			}
			next := rest[i+1]
			if strings.TrimSpace(next) == "" || strings.HasPrefix(next, "--") {
				return "", false
			}
			i++
			return rest[i], true
		}
		switch name {
		case "--workspace":
			v, ok := take()
			if !ok || strings.TrimSpace(v) == "" {
				return fail(fmt.Errorf("%s", t("cli.error.flagValue", name)))
			}
			workspaces = append(workspaces, v)
		case "--project":
			if hasValue {
				return unknown(arg)
			}
			detachProject = true
		case "--task":
			if hasValue {
				return unknown(arg)
			}
			detachTask = true
		default:
			if strings.HasPrefix(arg, "--") {
				return unknown(arg)
			}
			if id != "" {
				return fail(errors.New(t("sessions.usage")))
			}
			id = strings.TrimSpace(arg)
		}
	}
	if id == "" {
		return fail(errors.New(t("sessions.usage")))
	}
	if len(workspaces) == 0 && !detachProject && !detachTask {
		return fail(fmt.Errorf("%s", t("sessions.error.noFlags", t("sessions.usage"))))
	}
	session, err := store.GetSession(id)
	if err != nil {
		return fail(err)
	}
	if session == nil {
		return fail(fmt.Errorf("%s", t("cli.error.sessionNotFound", id)))
	}
	for _, ws := range workspaces {
		if _, _, err := store.RemoveSessionWorkspace(id, ws); err != nil {
			return fail(err)
		}
	}
	if detachProject {
		if _, err := store.SetSessionProject(id, ""); err != nil {
			return fail(err)
		}
	}
	if detachTask {
		if _, err := store.SetSessionTask(id, ""); err != nil {
			return fail(err)
		}
	}
	fmt.Println(t("sessions.detached", id))
	return 0
}

func runFavorites(args []string, rootDir, settingsDir string) int {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		fmt.Println(t("favorites.usage"))
		if len(args) == 0 {
			return 1
		}
		return 0
	}
	store := loadLinkStore(rootDir, settingsDir)
	sub := args[0]
	rest := args[1:]
	fail := func(err error) int {
		fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", security.Redact(err.Error()))
		return 1
	}
	unknown := func(arg string) int {
		return fail(fmt.Errorf("%s", t("cli.error.unknownArg", arg, t("favorites.usage"))))
	}
	switch sub {
	case "add":
		if len(rest) != 1 {
			return fail(errors.New(t("favorites.usage")))
		}
		abs, err := store.AddFavorite(rest[0])
		if err != nil {
			return fail(err)
		}
		fmt.Println(t("favorites.added", abs))
		return 0
	case "remove":
		if len(rest) != 1 {
			return fail(errors.New(t("favorites.usage")))
		}
		removed, err := store.RemoveFavorite(rest[0])
		if err != nil {
			return fail(err)
		}
		if !removed {
			return fail(fmt.Errorf("%s", t("favorites.notFound", rest[0])))
		}
		fmt.Println(t("favorites.removed", rest[0]))
		return 0
	case "list":
		asJSON := false
		for _, arg := range rest {
			if arg == "--json" {
				asJSON = true
				continue
			}
			return unknown(arg)
		}
		favs, err := store.ListFavorites()
		if err != nil {
			return fail(err)
		}
		if favs == nil {
			favs = []string{}
		}
		if asJSON {
			if err := printJSONCLI(favs); err != nil {
				return fail(err)
			}
			return 0
		}
		if len(favs) == 0 {
			fmt.Println(t("favorites.empty"))
			return 0
		}
		lines := make([]string, 0, len(favs))
		for _, f := range favs {
			lines = append(lines, "- "+f)
		}
		fmt.Println(strings.Join(lines, "\n"))
		return 0
	default:
		return unknown(sub)
	}
}
