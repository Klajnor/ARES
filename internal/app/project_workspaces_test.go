package app

import (
	"path/filepath"
	"testing"

	"ares/internal/storage"
)

func TestNewProjectWorkspaceOnlyResolvesWorkspace(t *testing.T) {
	isolateProcessEnv(t, "ARES_DATA_DIR", "ARES_WORKSPACE", "ARES_LANG", "ARES_ROLES_FILE")
	root := t.TempDir()
	dataDir := filepath.Join(t.TempDir(), "data")
	dir1 := t.TempDir()
	store := storage.New(dataDir)
	if _, err := store.AddWorkspace(storage.Workspace{Name: "ws1", Path: dir1}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddProject(storage.Project{Name: "WS Proj", Workspaces: []string{"ws1"}}); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"ARES_LANG": "en", "ARES_DATA_DIR": dataDir}
	rt, err := New(Options{RootDir: root, Projects: []string{"WS Proj"}, SettingsDir: t.TempDir(), Env: env})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if !SamePath(rt.Workspace, dir1) {
		t.Errorf("rt.Workspace = %q, want %q", rt.Workspace, dir1)
	}
	if rt.Tctx.WorkspaceExplicit {
		t.Error("WorkspaceExplicit must be false when derived from a project")
	}
	if len(rt.ProjectList) != 1 || rt.ProjectList[0].Name != "WS Proj" {
		t.Fatalf("ProjectList = %+v", rt.ProjectList)
	}
	sess, err := rt.Storage.CreateSession("ws-proj", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rt.Storage.SetSessionProjects(sess.ID, []string{"WS Proj"}); err != nil {
		t.Fatal(err)
	}
	eff, err := rt.Storage.EffectiveWorkspaces(sess.ID)
	if err != nil || len(eff) != 1 || !SamePath(eff[0], dir1) {
		t.Fatalf("EffectiveWorkspaces = %v, %v", eff, err)
	}
}

func TestNewAutoAttachesProjectByWorkspacePath(t *testing.T) {
	isolateProcessEnv(t, "ARES_DATA_DIR", "ARES_WORKSPACE", "ARES_LANG", "ARES_ROLES_FILE")
	root := t.TempDir()
	dataDir := filepath.Join(t.TempDir(), "data")
	dir1, dir2, dir4 := t.TempDir(), t.TempDir(), t.TempDir()
	store := storage.New(dataDir)
	if _, err := store.AddWorkspace(storage.Workspace{Name: "ws1", Path: dir1}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkspace(storage.Workspace{Name: "ws2", Path: dir2}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddProject(storage.Project{Name: "WS Proj", Workspaces: []string{"ws1", "ws2"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddProject(storage.Project{Name: "Path Proj", Paths: []string{dir4}}); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"ARES_LANG": "en", "ARES_DATA_DIR": dataDir}

	rt, err := New(Options{RootDir: root, Workspace: dir2, SettingsDir: t.TempDir(), Env: env})
	if err != nil {
		t.Fatalf("New(workspace path): %v", err)
	}
	if len(rt.ProjectList) != 1 || rt.ProjectList[0].Name != "WS Proj" {
		t.Errorf("ProjectList for workspace path = %+v, want [WS Proj]", rt.ProjectList)
	}

	rt, err = New(Options{RootDir: root, Workspace: dir4, SettingsDir: t.TempDir(), Env: env})
	if err != nil {
		t.Fatalf("New(path project): %v", err)
	}
	if len(rt.ProjectList) != 1 || rt.ProjectList[0].Name != "Path Proj" {
		t.Errorf("ProjectList for explicit path = %+v, want [Path Proj]", rt.ProjectList)
	}
}
