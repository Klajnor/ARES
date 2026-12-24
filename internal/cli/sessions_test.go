package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/storage"
)

func TestCLISessionsAndFavorites(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("AI_API_KEY=\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dataDir := filepath.Join(t.TempDir(), "data")
	ws1, ws2, projectDir, favDir := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	t.Chdir(root)
	t.Setenv("ARES_DATA_DIR", dataDir)
	t.Setenv("ARES_LANG", "en")
	t.Setenv("ARES_ROLES_FILE", "")
	t.Setenv("ARES_WORKSPACE", "")
	t.Setenv("AI_API_KEY", "")
	isolateSettings(t)

	store := storage.New(dataDir)
	s1, err := store.CreateSession("alpha", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateSession("beta", "orchestrator", ""); err != nil {
		t.Fatal(err)
	}
	if code := Run([]string{"projects", "add", "demo", "--path", projectDir}); code != 0 {
		t.Fatalf("projects add exit = %d", code)
	}

	run := func(args ...string) (int, string) {
		code := 0
		out := captureStdout(t, func() { code = Run(args) })
		return code, out
	}

	// Favorites: add/list/remove + errors.
	if code, out := run("favorites", "add", favDir); code != 0 || !strings.Contains(out, "Favorite added") {
		t.Fatalf("favorites add: code=%d out=%q", code, out)
	}
	favs, err := store.ListFavorites()
	if err != nil || len(favs) != 1 || !sameCLIPath(favs[0], favDir) {
		t.Fatalf("favorites = %v, %v", favs, err)
	}
	if code, out := run("favorites", "list", "--json"); code != 0 {
		t.Fatalf("favorites list --json exit=%d out=%q", code, out)
	} else {
		var got []string
		if err := json.Unmarshal([]byte(out), &got); err != nil || len(got) != 1 || !sameCLIPath(got[0], favDir) {
			t.Fatalf("favorites json = %q, %v", out, err)
		}
	}
	if code, out := run("favorites", "list"); code != 0 || !strings.Contains(out, favs[0]) {
		t.Fatalf("favorites list: code=%d out=%q", code, out)
	}
	if code, _ := run("favorites", "add", filepath.Join(t.TempDir(), "missing")); code == 0 {
		t.Error("favorites add missing dir must fail")
	}
	if code, _ := run("favorites", "remove", filepath.Join(t.TempDir(), "other")); code == 0 {
		t.Error("favorites remove non-favorite must fail")
	}

	// Sessions errors.
	if code, _ := run("sessions", "show", "nope"); code == 0 {
		t.Error("show missing session must fail")
	}
	if code, _ := run("sessions", "attach", s1.ID); code == 0 {
		t.Error("attach without flags must fail")
	}
	if code, _ := run("sessions", "attach", s1.ID, "--project", "ghost"); code == 0 {
		t.Error("attach unknown project must fail")
	}
	if code, _ := run("sessions", "attach", s1.ID, "--favorite", t.TempDir()); code == 0 {
		t.Error("attach dir not in favorites must fail")
	}
	if code, _ := run("sessions", "attach", s1.ID, "--task-source", "redmine"); code == 0 {
		t.Error("attach task-source without ref must fail")
	}
	if code, _ := run("sessions", "attach", "missing", "--project", "demo"); code == 0 {
		t.Error("attach missing session must fail")
	}
	if code, _ := run("sessions", "detach", s1.ID); code == 0 {
		t.Error("detach without flags must fail")
	}
	// Missing flag values must not swallow the next flag.
	if code, _ := run("sessions", "list", "--workspace", "--project"); code == 0 {
		t.Error("list --workspace --project must fail")
	}
	if code, _ := run("sessions", "list", "--workspace", "--project", "foo"); code == 0 {
		t.Error("list --workspace --project foo must fail on missing workspace value")
	}
	if code, _ := run("sessions", "list", "--workspace=", "--json"); code == 0 {
		t.Error("list --workspace= must fail")
	}
	// Failed attach must validate everything before mutating session links.
	notFavorite := t.TempDir()
	if code, _ := run("sessions", "attach", s1.ID, "--workspace", ws1, "--favorite", notFavorite); code == 0 {
		t.Error("attach with non-favorite dir must fail")
	}
	if code, _ := run("sessions", "attach", s1.ID, "--workspace", ws1, "--project", "ghost"); code == 0 {
		t.Error("attach with unknown project must fail")
	}
	if code, _ := run("sessions", "attach", s1.ID, "--workspace", filepath.Join(t.TempDir(), "missing")); code == 0 {
		t.Error("attach with missing workspace dir must fail")
	}
	if code, _ := run("sessions", "attach", s1.ID, "--task-title", "only title"); code == 0 {
		t.Error("attach with task-title only must fail")
	}
	if failed, _ := store.GetSession(s1.ID); failed == nil || len(failed.Workspaces) != 0 || failed.Project != "" || failed.TaskID != "" {
		t.Fatalf("failed attach must leave links unchanged: %+v", failed)
	}

	// Attach: workspaces, favorite, project, tracker task.
	code, out := run("sessions", "attach", s1.ID,
		"--workspace", ws1, "--favorite", favDir, "--project", "demo",
		"--task-source", "redmine", "--task-ref", "#42", "--task-title", "Fix bug", "--task-desc", "details")
	if code != 0 {
		t.Fatalf("attach exit=%d out=%q", code, out)
	}
	if !strings.Contains(out, "Session "+s1.ID) || !strings.Contains(out, "demo") || !strings.Contains(out, "#42") {
		t.Errorf("attach output missing summary: %q", out)
	}
	attached, err := store.GetSession(s1.ID)
	if err != nil || attached == nil {
		t.Fatalf("GetSession: %v", err)
	}
	if attached.Project != "demo" || attached.TaskID == "" {
		t.Fatalf("session links = %+v", attached)
	}
	if len(attached.Workspaces) != 2 || !sameCLIPath(attached.Workspaces[0], ws1) || !sameCLIPath(attached.Workspaces[1], favDir) {
		t.Fatalf("workspaces = %v", attached.Workspaces)
	}
	task, err := store.GetTask(attached.TaskID)
	if err != nil || task == nil {
		t.Fatalf("GetTask: %v", err)
	}
	if task.Source != "redmine" || task.SourceRef != "#42" || task.Title != "Fix bug" || task.Description != "details" {
		t.Fatalf("task = %+v", task)
	}
	// Repeat with the same tracker source/ref reuses the task and is idempotent.
	if code, out := run("sessions", "attach", s1.ID, "--workspace", ws1, "--task-source", "redmine", "--task-ref", "#42", "--task-title", "Renamed"); code != 0 {
		t.Fatalf("repeat attach exit=%d out=%q", code, out)
	}
	tasks, err := store.ListTasks()
	if err != nil || len(tasks) != 1 || tasks[0].ID != task.ID || tasks[0].Title != "Renamed" {
		t.Fatalf("tasks after repeat = %+v, %v", tasks, err)
	}
	attached, _ = store.GetSession(s1.ID)
	if len(attached.Workspaces) != 2 {
		t.Errorf("duplicate workspace added: %v", attached.Workspaces)
	}

	// sessions list: filters and JSON.
	code, out = run("sessions", "list", "--json")
	if code != 0 {
		t.Fatalf("list --json exit=%d out=%q", code, out)
	}
	var views []sessionView
	if err := json.Unmarshal([]byte(out), &views); err != nil || len(views) != 2 {
		t.Fatalf("list json = %q, %v", out, err)
	}
	for _, v := range views {
		if v.Workspaces == nil || v.EffectiveWorkspaces == nil || v.EffectiveProjects == nil {
			t.Errorf("nil slices in view: %+v", v)
		}
		if v.ID == s1.ID {
			if v.Project != "demo" || v.Task == nil || v.Task.Source != "redmine" || v.Task.SourceRef != "#42" {
				t.Errorf("view = %+v", v)
			}
			if len(v.EffectiveProjects) != 1 || v.EffectiveProjects[0] != "demo" {
				t.Errorf("effective_projects = %v", v.EffectiveProjects)
			}
			if len(v.EffectiveWorkspaces) != 3 {
				t.Errorf("effective_workspaces = %v", v.EffectiveWorkspaces)
			}
		}
	}
	filterCases := [][]string{
		{"list", "--workspace", ws1},
		{"list", "--workspace=" + ws1},
		{"list", "--project", "demo"},
		{"list", "--task", "redmine"},
		{"list", "--project", "DEMO", "--task", "#42", "--workspace", ws1},
	}
	for _, args := range filterCases {
		code, out := run(append([]string{"sessions"}, args...)...)
		if code != 0 || !strings.Contains(out, s1.ID) || strings.Contains(out, "beta") {
			t.Errorf("sessions %v: code=%d out=%q", args, code, out)
		}
	}
	if code, out := run("sessions", "list", "--project", "nomatch"); code != 0 || !strings.Contains(out, "No sessions found.") {
		t.Errorf("empty filter: code=%d out=%q", code, out)
	}

	// sessions show --json.
	code, out = run("sessions", "show", s1.ID, "--json")
	if code != 0 {
		t.Fatalf("show --json exit=%d out=%q", code, out)
	}
	var shown sessionView
	if err := json.Unmarshal([]byte(out), &shown); err != nil {
		t.Fatalf("show json: %v (%q)", err, out)
	}
	if shown.ID != s1.ID || shown.Project != "demo" || shown.Task == nil || shown.Task.ID != task.ID {
		t.Errorf("shown = %+v", shown)
	}
	if code, out := run("sessions", "show", s1.ID); code != 0 || !strings.Contains(out, "Session "+s1.ID) || !strings.Contains(out, projectDir) {
		t.Errorf("show text: code=%d out=%q", code, out)
	}

	// detach: workspace, project, task.
	if code, out := run("sessions", "detach", s1.ID, "--workspace", ws1); code != 0 || !strings.Contains(out, "detached") {
		t.Fatalf("detach workspace: code=%d out=%q", code, out)
	}
	after, _ := store.GetSession(s1.ID)
	if len(after.Workspaces) != 1 || !sameCLIPath(after.Workspaces[0], favDir) {
		t.Errorf("workspaces after detach = %v", after.Workspaces)
	}
	if code, _ := run("sessions", "detach", s1.ID, "--project", "--task"); code != 0 {
		t.Fatalf("detach project+task exit=%d", code)
	}
	after, _ = store.GetSession(s1.ID)
	if after.Project != "" || after.TaskID != "" {
		t.Errorf("links after detach = %+v", after)
	}
	if kept, _ := store.GetTask(task.ID); kept == nil {
		t.Error("detach task must keep the task itself")
	}
	// detach workspace that does not exist is a no-op
	if code, _ := run("sessions", "detach", s1.ID, "--workspace", ws2); code != 0 {
		t.Error("detach unrelated workspace should succeed")
	}

	// Favorites remove.
	if code, out := run("favorites", "remove", favDir); code != 0 || !strings.Contains(out, "Favorite removed") {
		t.Fatalf("favorites remove: code=%d out=%q", code, out)
	}
	favs, _ = store.ListFavorites()
	if len(favs) != 0 {
		t.Errorf("favorites after remove = %v", favs)
	}
	if code, out := run("favorites", "list"); code != 0 || !strings.Contains(out, "No favorite directories") {
		t.Errorf("empty favorites list: code=%d out=%q", code, out)
	}
}
