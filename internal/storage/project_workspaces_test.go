package storage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProjectWithWorkspacesValidationAndVCS(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	dataDir := filepath.Join(t.TempDir(), "data")
	store := New(dataDir)
	dir1, dir2, dir3, dir4 := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(dir1, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkspace(Workspace{Name: "ws1", Path: dir1}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkspace(Workspace{Name: "ws2", Path: dir2}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkspace(Workspace{Name: "wsArch", Path: dir3}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetWorkspaceArchived("wsArch", true); err != nil {
		t.Fatal(err)
	}

	created, err := store.AddProject(Project{Name: "WS Only", Workspaces: []string{" WS1 ", "ws2", "WS1"}})
	if err != nil {
		t.Fatalf("AddProject workspace-only: %v", err)
	}
	if len(created.Paths) != 0 {
		t.Errorf("paths = %v, want empty", created.Paths)
	}
	if len(created.Workspaces) != 2 || created.Workspaces[0] != "ws1" || created.Workspaces[1] != "ws2" {
		t.Errorf("workspaces = %v, want [ws1 ws2]", created.Workspaces)
	}
	if created.VCS != "git" {
		t.Errorf("VCS = %q, want git (from workspace path)", created.VCS)
	}
	got, err := store.GetProject("ws only")
	if err != nil || got == nil || len(got.Workspaces) != 2 {
		t.Fatalf("GetProject case-insensitive = %+v, %v", got, err)
	}
	raw, err := os.ReadFile(filepath.Join(dataDir, "projects.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"workspaces"`) {
		t.Errorf("raw projects.json missing workspaces:\n%s", raw)
	}

	both, err := store.AddProject(Project{Name: "both", Paths: []string{dir4}, Workspaces: []string{"ws1"}})
	if err != nil {
		t.Fatalf("AddProject both: %v", err)
	}
	if len(both.Paths) != 1 || !sameProjectPath(both.Paths[0], dir4) || len(both.Workspaces) != 1 || both.Workspaces[0] != "ws1" {
		t.Errorf("both = %+v", both)
	}
	if _, err := store.SetProjectWorkspaces("both", nil); err != nil {
		t.Fatalf("SetProjectWorkspaces(nil): %v", err)
	}
	raw, err = os.ReadFile(filepath.Join(dataDir, "projects.json"))
	if err != nil {
		t.Fatal(err)
	}
	var records []map[string]any
	if err := json.Unmarshal(raw, &records); err != nil {
		t.Fatalf("projects.json: %v", err)
	}
	foundBoth := false
	for _, rec := range records {
		if rec["name"] == "both" {
			foundBoth = true
			if _, has := rec["workspaces"]; has {
				t.Errorf("both record must omit empty workspaces: %v", rec)
			}
			if paths, _ := rec["paths"].([]any); len(paths) != 1 {
				t.Errorf("both paths must be kept: %v", rec)
			}
		}
	}
	if !foundBoth {
		t.Fatal("both record not found")
	}

	// Ошибки валидации.
	if _, err := store.AddProject(Project{Name: "empty"}); err == nil || !strings.Contains(err.Error(), "at least one --path or --workspace") {
		t.Errorf("empty sources err = %v", err)
	}
	if _, err := store.AddProject(Project{Name: "badws", Workspaces: []string{"nope"}}); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("unknown workspace err = %v", err)
	}
	if _, err := store.AddProject(Project{Name: "archws", Workspaces: []string{"wsArch"}}); err == nil || !strings.Contains(err.Error(), "archived") {
		t.Errorf("archived workspace err = %v", err)
	}
	for _, dup := range []string{"WS only", "ws only"} {
		if _, err := store.AddProject(Project{Name: dup, Workspaces: []string{"ws1"}}); err == nil || !strings.Contains(err.Error(), "already exists") {
			t.Errorf("duplicate name %q err = %v", dup, err)
		}
	}
}

func TestProjectWorkspacesEffectivePathsAndArchived(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	dataDir := filepath.Join(t.TempDir(), "data")
	store := New(dataDir)
	dir1, dir2, dir3, pdir, rawDir := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	for name, dir := range map[string]string{"ws1": dir1, "ws2": dir2, "named": dir3} {
		if _, err := store.AddWorkspace(Workspace{Name: name, Path: dir}); err != nil {
			t.Fatalf("AddWorkspace %s: %v", name, err)
		}
	}
	if _, err := store.AddProject(Project{Name: "W", Workspaces: []string{"ws2", "ws1"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddProject(Project{Name: "P", Paths: []string{pdir}, Workspaces: []string{"ws1"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddProject(Project{Name: "D", Paths: []string{dir2}, Workspaces: []string{"ws2"}}); err != nil {
		t.Fatal(err)
	}

	w, _ := store.GetProject("W")
	paths, err := store.ProjectPaths(*w)
	if err != nil || len(paths) != 2 || !sameProjectPath(paths[0], dir2) || !sameProjectPath(paths[1], dir1) {
		t.Fatalf("ProjectPaths(W) = %v, %v", paths, err)
	}
	p, _ := store.GetProject("P")
	paths, err = store.ProjectPaths(*p)
	if err != nil || len(paths) != 2 || !sameProjectPath(paths[0], pdir) || !sameProjectPath(paths[1], dir1) {
		t.Fatalf("ProjectPaths(P) = %v, %v", paths, err)
	}

	s1, err := store.CreateSession("t1", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionProjects(s1.ID, []string{"W"}); err != nil {
		t.Fatal(err)
	}
	eff, err := store.EffectiveWorkspaces(s1.ID)
	if err != nil || len(eff) != 2 || !sameProjectPath(eff[0], dir2) || !sameProjectPath(eff[1], dir1) {
		t.Fatalf("EffectiveWorkspaces(W) = %v, %v", eff, err)
	}

	s2, err := store.CreateSession("t2", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddSessionWorkspace(s2.ID, rawDir); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddSessionWorkspaceName(s2.ID, "named"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionProjects(s2.ID, []string{"P"}); err != nil {
		t.Fatal(err)
	}
	eff, err = store.EffectiveWorkspaces(s2.ID)
	want := []string{rawDir, dir3, pdir, dir1}
	if err != nil || len(eff) != len(want) {
		t.Fatalf("EffectiveWorkspaces(s2) = %v, %v; want %v", eff, err, want)
	}
	for i := range want {
		if !sameProjectPath(eff[i], want[i]) {
			t.Errorf("EffectiveWorkspaces(s2)[%d] = %q, want %q", i, eff[i], want[i])
		}
	}

	s3, err := store.CreateSession("t3", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionProjects(s3.ID, []string{"D"}); err != nil {
		t.Fatal(err)
	}
	eff, err = store.EffectiveWorkspaces(s3.ID)
	if err != nil || len(eff) != 1 || !sameProjectPath(eff[0], dir2) {
		t.Fatalf("EffectiveWorkspaces(D) = %v, %v (dedup)", eff, err)
	}

	// Архивный workspace: существующая привязка резолвится, новая отклоняется.
	if _, err := store.SetWorkspaceArchived("ws2", true); err != nil {
		t.Fatal(err)
	}
	eff, err = store.EffectiveWorkspaces(s1.ID)
	if err != nil || len(eff) != 2 || !sameProjectPath(eff[0], dir2) {
		t.Fatalf("EffectiveWorkspaces after archive = %v, %v", eff, err)
	}
	if _, err := store.SetProjectWorkspaces("W", []string{"ws2", "ws1"}); err != nil {
		t.Fatalf("existing archived link must stay valid: %v", err)
	}
	if _, err := store.SetProjectWorkspaces("P", []string{"ws2"}); err == nil || !strings.Contains(err.Error(), "archived") {
		t.Errorf("new archived link err = %v", err)
	}
	if _, err := store.SetProjectWorkspaces("W", nil); err == nil || !strings.Contains(err.Error(), "at least one") {
		t.Errorf("W without sources err = %v", err)
	}
	if _, err := store.SetProjectWorkspaces("W", []string{"ws1"}); err != nil {
		t.Errorf("SetProjectWorkspaces(W,[ws1]) = %v", err)
	}
	if _, err := store.SetProjectWorkspaces("P", nil); err != nil {
		t.Errorf("SetProjectWorkspaces(P,nil) = %v", err)
	}
	if _, err := store.SetProjectPaths("P", nil); err == nil || !strings.Contains(err.Error(), "at least one") {
		t.Errorf("P SetProjectPaths(nil) err = %v", err)
	}
	if _, err := store.SetProjectPaths("W", nil); err != nil {
		t.Errorf("W SetProjectPaths(nil) = %v", err)
	}
	// W остался с привязкой ws1, поэтому повторная очистка путей допустима,
	// а отвязка последнего workspace без путей — нет.
	if _, err := store.SetProjectPaths("W", nil); err != nil {
		t.Errorf("W SetProjectPaths(nil) again = %v", err)
	}
	if _, err := store.SetProjectWorkspaces("W", nil); err == nil || !strings.Contains(err.Error(), "at least one") {
		t.Errorf("W SetProjectWorkspaces(nil) after path clear err = %v", err)
	}
}

func TestRenameWorkspaceUpdatesProjectRefs(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	store := New(dataDir)
	dir1, dir2 := t.TempDir(), t.TempDir()
	if _, err := store.AddWorkspace(Workspace{Name: "ws1", Path: dir1}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkspace(Workspace{Name: "ws2", Path: dir2}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddProject(Project{Name: "proj", Workspaces: []string{"ws1", "ws2"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RenameWorkspace("ws1", "Renamed WS"); err != nil {
		t.Fatal(err)
	}
	proj, _ := store.GetProject("proj")
	if proj == nil || len(proj.Workspaces) != 2 || proj.Workspaces[0] != "Renamed WS" || proj.Workspaces[1] != "ws2" {
		t.Fatalf("project workspaces after rename = %+v", proj)
	}
	paths, err := store.ProjectPaths(*proj)
	if err != nil || len(paths) != 2 || !sameProjectPath(paths[0], dir1) {
		t.Fatalf("ProjectPaths after rename = %v, %v", paths, err)
	}
	if _, err := store.RenameWorkspace("renamed ws", "WS 3"); err != nil {
		t.Fatal(err)
	}
	proj, _ = store.GetProject("proj")
	if proj == nil || len(proj.Workspaces) != 2 || proj.Workspaces[0] != "WS 3" || proj.Workspaces[1] != "ws2" {
		t.Fatalf("project workspaces after case-insensitive rename = %+v", proj)
	}
}

func TestRemoveWorkspaceInUseByProject(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	dataDir := filepath.Join(t.TempDir(), "data")
	store := New(dataDir)
	dir1, dir2, dir3 := t.TempDir(), t.TempDir(), t.TempDir()
	if _, err := store.AddWorkspace(Workspace{Name: "ws1", Path: dir1}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkspace(Workspace{Name: "ws2", Path: dir2}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkspace(Workspace{Name: "ws3", Path: dir3}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddProject(Project{Name: "proj", Workspaces: []string{"ws1", "ws2"}}); err != nil {
		t.Fatal(err)
	}
	removed, err := store.RemoveWorkspace("ws1")
	if err == nil || removed || !strings.Contains(err.Error(), "projects") || !strings.Contains(err.Error(), "archive") {
		t.Fatalf("RemoveWorkspace(in use by project) = %v, %v", removed, err)
	}
	if _, err := store.SetProjectWorkspaces("proj", []string{"ws2"}); err != nil {
		t.Fatal(err)
	}
	if removed, err := store.RemoveWorkspace("ws1"); err != nil || !removed {
		t.Fatalf("RemoveWorkspace after detach = %v, %v", removed, err)
	}
	// Сессия по-прежнему блокирует удаление.
	sess, err := store.CreateSession("s", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddSessionWorkspaceName(sess.ID, "ws3"); err != nil {
		t.Fatal(err)
	}
	if removed, err := store.RemoveWorkspace("ws3"); err == nil || removed || !strings.Contains(err.Error(), "in use") && !strings.Contains(err.Error(), "used") {
		t.Fatalf("RemoveWorkspace(in use by session) = %v, %v", removed, err)
	}
}

func TestProjectsJSONBackwardCompatible(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pdir := t.TempDir()
	raw := `[{"name":"old","paths":["` + strings.ReplaceAll(pdir, `\`, `\\`) + `"],"vcs":"unknown","created_at":"x","updated_at":"x"}]`
	if err := os.WriteFile(filepath.Join(dataDir, "projects.json"), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	store := New(dataDir)
	proj, err := store.GetProject("old")
	if err != nil || proj == nil || len(proj.Workspaces) != 0 || len(proj.Paths) != 1 {
		t.Fatalf("old project = %+v, %v", proj, err)
	}
	sess, err := store.CreateSession("legacy", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionProjects(sess.ID, []string{"old"}); err != nil {
		t.Fatal(err)
	}
	eff, err := store.EffectiveWorkspaces(sess.ID)
	if err != nil || len(eff) != 1 || !sameProjectPath(eff[0], pdir) {
		t.Fatalf("EffectiveWorkspaces = %v, %v", eff, err)
	}
}

func TestProjectWorkspacesSkipMissingRegistryEntry(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pdir := t.TempDir()
	raw := `[{"name":"ghostproj","paths":["` + strings.ReplaceAll(pdir, `\`, `\\`) + `"],"workspaces":["ghost"],"vcs":"unknown","created_at":"x","updated_at":"x"}]`
	if err := os.WriteFile(filepath.Join(dataDir, "projects.json"), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	store := New(dataDir)
	proj, err := store.GetProject("ghostproj")
	if err != nil || proj == nil {
		t.Fatalf("GetProject = %+v, %v", proj, err)
	}
	paths, err := store.ProjectPaths(*proj)
	if err != nil || len(paths) != 1 || !sameProjectPath(paths[0], pdir) {
		t.Fatalf("ProjectPaths = %v, %v", paths, err)
	}
	sess, err := store.CreateSession("ghost", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionProjects(sess.ID, []string{"ghostproj"}); err != nil {
		t.Fatal(err)
	}
	eff, err := store.EffectiveWorkspaces(sess.ID)
	if err != nil || len(eff) != 1 || !sameProjectPath(eff[0], pdir) {
		t.Fatalf("EffectiveWorkspaces = %v, %v", eff, err)
	}
}
