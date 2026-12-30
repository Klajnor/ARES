package tui

import (
	"strings"
	"testing"
	"time"

	"ares/internal/agent"
	"ares/internal/storage"
)

func TestParseSessionFilter(t *testing.T) {
	f, err := parseSessionFilter("--project demo --task login --workspace=/tmp/ws")
	if err != nil {
		t.Fatal(err)
	}
	if f.Project != "demo" || f.Task != "login" || f.Workspace != "/tmp/ws" {
		t.Errorf("filter = %+v", f)
	}
	if _, err := parseSessionFilter("--bogus x"); err == nil {
		t.Error("unknown flag must fail")
	}
	if _, err := parseSessionFilter("--project"); err == nil {
		t.Error("missing value must fail")
	}
	if _, err := parseSessionFilter("positional"); err == nil {
		t.Error("positional token must fail")
	}
	// Следующий флаг не должен приниматься за значение.
	for _, arg := range []string{"--workspace --project", "--workspace --project foo", "--workspace=", "--project --task x"} {
		_, err := parseSessionFilter(arg)
		if err == nil {
			t.Errorf("%q: missing value must fail", arg)
			continue
		}
		if msg := formatSessionFilterError(err, "en"); !strings.Contains(msg, "missing value") {
			t.Errorf("%q: error %q should be missing value", arg, msg)
		}
	}
}

func TestSessionLinksInDescriptions(t *testing.T) {
	_, dataDir, ws, _ := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	projectDir := t.TempDir()
	if _, err := store.AddProject(storage.Project{Name: "demo", Paths: []string{projectDir}}); err != nil {
		t.Fatal(err)
	}
	sess, err := store.CreateSession("alpha", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddSessionWorkspace(sess.ID, ws); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionProject(sess.ID, "demo"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionTrackerTask(sess.ID, "redmine", "#1", "Fix login", ""); err != nil {
		t.Fatal(err)
	}
	updated, _ := store.GetSession(sess.ID)
	if updated == nil {
		t.Fatal("session not found")
	}
	item := sessionItem(store, *updated)
	for _, want := range []string{"project: demo", "redmine:#1 Fix login", ws, projectDir} {
		if !strings.Contains(itemText(item), want) {
			t.Errorf("sessionItem text missing %q: %q", want, itemText(item))
		}
	}
	// Fuzzy-фильтр диалога находит сессию по заголовку задачи и по проекту.
	for _, query := range []string{"login", "redmine", "demo"} {
		d := newSelectDialog("Sessions", []selectItem{item}, nil, "en")
		typeKeys(d, query)
		if d.ItemCount() != 1 {
			t.Errorf("dialog filter %q matched %d items, want 1", query, d.ItemCount())
		}
	}
	text := FormatSessions([]storage.Session{*updated}, updated.ID, "en", store)
	for _, want := range []string{"project: demo", "redmine:#1 Fix login", projectDir} {
		if !strings.Contains(text, want) {
			t.Errorf("FormatSessions missing %q:\n%s", want, text)
		}
	}
}

func TestFullscreenSessionLinksAndFavorites(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	if _, err := store.AddProject(storage.Project{Name: "demo", Paths: []string{ws}}); err != nil {
		t.Fatal(err)
	}
	sess, err := store.CreateSession("work", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	extraDir := t.TempDir()
	favDir := t.TempDir()
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 100, 40, &fakeLLM{reply: "x"})
	feed(t, pw, "/sessions "+sess.ID)
	feedEsc(t, pw)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Using session "+sess.ID+" — work", 3*time.Second)

	// /project with an argument, then detach.
	feed(t, pw, "/project demo\r")
	waitOutput(t, tr, "Session projects: demo", 3*time.Second)
	if got, _ := store.GetSession(sess.ID); got == nil || len(got.Projects) != 1 || got.Projects[0] != "demo" {
		t.Fatalf("project after /project demo = %+v", got)
	}
	feed(t, pw, "/project none\r")
	waitOutput(t, tr, "All session projects detached", 3*time.Second)
	if got, _ := store.GetSession(sess.ID); got == nil || got.Project != "" || len(got.Projects) != 0 {
		t.Fatalf("project after /project none = %+v", got)
	}
	// /project dialog: toggle project -> [x], then Detach all.
	feed(t, pw, "/project\r")
	waitOutput(t, tr, "╭─ Session projects", 3*time.Second)
	waitOutput(t, tr, "[ ] demo", 3*time.Second)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Session projects: demo", 3*time.Second)
	waitOutput(t, tr, "[x] demo", 3*time.Second)
	feed(t, pw, "\x1b[B") // Detach all
	feed(t, pw, "\r")
	waitOutput(t, tr, "All session projects detached", 3*time.Second)
	if got, _ := store.GetSession(sess.ID); got == nil || len(got.Projects) != 0 {
		t.Fatalf("projects after detach all = %+v", got)
	}
	feedEsc(t, pw)

	// /workspace add, list (info), rm.
	feed(t, pw, "/workspace add "+extraDir+"\r")
	waitOutput(t, tr, "Workspace added:", 3*time.Second)
	if got, _ := store.GetSession(sess.ID); got == nil || len(got.Workspaces) != 1 {
		t.Fatalf("workspaces after /workspace add = %+v", got)
	}
	feed(t, pw, "/workspace\r")
	waitOutput(t, tr, "╭─ Workspaces", 3*time.Second)
	waitOutput(t, tr, "Add directory…", 3*time.Second)
	feedEsc(t, pw)
	feed(t, pw, "/workspace list\r")
	waitOutput(t, tr, "╭─ Workspace details", 3*time.Second)
	waitOutput(t, tr, "Session workspaces (1):", 3*time.Second)
	waitOutput(t, tr, "Linked workspaces (0):", 3*time.Second)
	waitOutput(t, tr, "Effective workspaces (", 3*time.Second)
	feedEsc(t, pw)
	feed(t, pw, "/workspace rm "+extraDir+"\r")
	waitOutput(t, tr, "Workspace removed:", 3*time.Second)
	if got, _ := store.GetSession(sess.ID); got == nil || len(got.Workspaces) != 0 {
		t.Fatalf("workspaces after /workspace rm = %+v", got)
	}
	// Повторное rm того же пути сообщает, что он не привязан.
	feed(t, pw, "/workspace rm "+extraDir+"\r")
	waitOutput(t, tr, "Workspace not attached:", 3*time.Second)

	// /task link + detach.
	feed(t, pw, "/session task redmine #9 Fix login bug\r")
	waitOutput(t, tr, "Tracker task linked: redmine:#9 — Fix login bug", 3*time.Second)
	got, _ := store.GetSession(sess.ID)
	if got == nil || got.TaskID == "" {
		t.Fatalf("task after /task = %+v", got)
	}
	task, _ := store.GetTask(got.TaskID)
	if task == nil || task.Source != "redmine" || task.SourceRef != "#9" || task.Title != "Fix login bug" {
		t.Fatalf("tracker task = %+v", task)
	}
	feed(t, pw, "/session task none\r")
	waitOutput(t, tr, "Tracker task detached", 3*time.Second)
	if got, _ := store.GetSession(sess.ID); got == nil || got.TaskID != "" {
		t.Fatalf("task after /task none = %+v", got)
	}

	// /favorite works without a session and lists favorites in an info dialog.
	feed(t, pw, "/workspace favorite add "+favDir+"\r")
	waitOutput(t, tr, "Favorite added:", 3*time.Second)
	favs, _ := store.ListFavorites()
	if len(favs) != 1 {
		t.Fatalf("favorites = %v", favs)
	}
	feed(t, pw, "/workspace favorite\r")
	waitOutput(t, tr, "╭─ Favorites", 3*time.Second)
	waitOutput(t, tr, "Favorites (1):", 3*time.Second)
	feedEsc(t, pw)
	feed(t, pw, "/workspace favorite rm "+favDir+"\r")
	waitOutput(t, tr, "Favorite removed:", 3*time.Second)
	favs, _ = store.ListFavorites()
	if len(favs) != 0 {
		t.Fatalf("favorites after rm = %v", favs)
	}
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
}

func TestFullscreenSessionsFilter(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	d1, d2 := t.TempDir(), t.TempDir()
	if _, err := store.AddProject(storage.Project{Name: "demo", Paths: []string{d1}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddProject(storage.Project{Name: "other", Paths: []string{d2}}); err != nil {
		t.Fatal(err)
	}
	alpha, err := store.CreateSession("alpha", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionProject(alpha.ID, "demo"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionTrackerTask(alpha.ID, "redmine", "#1", "Fix login", ""); err != nil {
		t.Fatal(err)
	}
	beta, err := store.CreateSession("beta", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionProject(beta.ID, "other"); err != nil {
		t.Fatal(err)
	}
	gamma, err := store.CreateSession("gamma", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddSessionWorkspace(gamma.ID, d2); err != nil {
		t.Fatal(err)
	}

	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 100, 40, &fakeLLM{reply: "x"})
	// Combined --project and --task filter: only alpha matches.
	feed(t, pw, "/sessions --project demo --task login\r")
	waitOutput(t, tr, "╭─ Sessions", 3*time.Second)
	waitOutput(t, tr, "1/1", 3*time.Second)
	waitOutput(t, tr, alpha.ID, 3*time.Second)
	time.Sleep(80 * time.Millisecond)
	out := tr.out.String()
	// Смотрим кадры после открытия пикера (до него попап подсказок /sessions
	// мог мелькнуть со всеми сессиями при наборе пробела).
	idx := strings.LastIndex(out, "╭─ Sessions")
	tail := out
	if idx >= 0 {
		tail = out[idx:]
	}
	if strings.Contains(tail, beta.ID) || strings.Contains(tail, gamma.ID) {
		t.Error("filtered /sessions shows non-matching sessions")
	}
	// Выбор из отфильтрованного списка открывает меню действий; Use переключает.
	feed(t, pw, "\r")
	waitOutput(t, tr, "Session: alpha ("+alpha.ID+")", 3*time.Second)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Using session "+alpha.ID+" — alpha", 3*time.Second)

	// --workspace filter: d2 matches beta and gamma (project workspace) → 2 items.
	feed(t, pw, "/sessions --workspace "+d2+"\r")
	waitOutput(t, tr, "1/2", 3*time.Second)
	waitOutput(t, tr, beta.ID, 3*time.Second)
	waitOutput(t, tr, gamma.ID, 3*time.Second)
	feedEsc(t, pw)

	// Empty filtered result → localized message.
	feed(t, pw, "/sessions --project nomatch\r")
	waitOutput(t, tr, "No sessions match the filter.", 3*time.Second)
	// Unknown flag → localized error with usage.
	feed(t, pw, "/sessions --bogus x\r")
	waitOutput(t, tr, "unknown argument", 3*time.Second)
	waitOutput(t, tr, "usage: /sessions", 3*time.Second)
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
}

func TestLineModeSessionLinks(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	if _, err := store.AddProject(storage.Project{Name: "demo", Paths: []string{ws}}); err != nil {
		t.Fatal(err)
	}
	extraDir := t.TempDir()
	otherDir := t.TempDir()
	favDir := t.TempDir()
	input := strings.Join([]string{
		"hello",
		"/project demo",
		"/sessions --project demo",
		"/sessions --project nomatch",
		"/sessions --bogus x",
		"/sessions --workspace --project",
		"/workspace add " + extraDir,
		"/workspace",
		"/workspace rm " + otherDir,
		"/session task redmine #5 Issue title",
		"/session task none",
		"/workspace favorite add " + favDir,
		"/workspace favorite",
		"/workspace favorite rm " + favDir,
		"/project none",
		"/quit",
	}, "\n") + "\n"
	var out, errOut strings.Builder
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader(input), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "pong"} },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, errOut=%s", code, errOut.String())
	}
	text := out.String()
	for _, want := range []string{
		"Session projects: demo", "Sessions (1):", "No sessions match the filter.", "unknown argument",
		"missing value for \"--workspace\"", "Workspace added:", "Session workspaces (",
		"Workspace not attached:", "Tracker task linked: redmine:#5 — Issue title",
		"Tracker task detached", "Favorite added:", "Favorites (1):", "Favorite removed",
		"All session projects detached",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("line output missing %q:\n%s", want, text)
		}
	}
	sessions, _ := store.ListSessions()
	if len(sessions) != 1 {
		t.Fatalf("sessions = %d", len(sessions))
	}
	if sessions[0].Project != "" || sessions[0].TaskID != "" {
		t.Errorf("session links after detach = %+v", sessions[0])
	}
	foundWorkspace := false
	for _, wsPath := range sessions[0].Workspaces {
		if wsPath == extraDir {
			foundWorkspace = true
		}
	}
	if !foundWorkspace {
		t.Errorf("workspaces = %v, want %s", sessions[0].Workspaces, extraDir)
	}
	tasks, _ := store.ListTasks()
	foundTracker := false
	for _, task := range tasks {
		if task.Source == "redmine" && task.SourceRef == "#5" {
			foundTracker = true
		}
	}
	if !foundTracker {
		t.Errorf("tracker task must stay after detach: %+v", tasks)
	}
}
