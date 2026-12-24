package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveWorkspaceAndTaskFileUseEnvLang(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	missing := filepath.Join(t.TempDir(), "nope")
	_, err := ResolveWorkspace(missing, map[string]string{"ARES_LANG": "ru"})
	if err == nil || !strings.Contains(err.Error(), "не найден") {
		t.Errorf("ResolveWorkspace с env ARES_LANG=ru: %v", err)
	}
	_, err = ResolveTaskFile(missing, "", "ru")
	if err == nil || !strings.Contains(err.Error(), "не найден") {
		t.Errorf("ResolveTaskFile с lang=ru: %v", err)
	}
	// пустой lang — язык процесса
	_, err = ResolveTaskFile(missing, "", "")
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("ResolveTaskFile с ARES_LANG=en: %v", err)
	}
}

func TestBuildToolsIncludesSkillReadAndTctxSettingsDir(t *testing.T) {
	found := false
	for _, tool := range BuildTools() {
		if tool.Name == "skill_read" {
			found = true
		}
	}
	if !found {
		t.Error("BuildTools должен включать skill_read")
	}
	root := t.TempDir()
	settings := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rt, err := New(Options{
		RootDir:     root,
		Workspace:   root,
		SettingsDir: settings,
		Env: map[string]string{
			"ARES_LANG":     "en",
			"ARES_DATA_DIR": filepath.Join(t.TempDir(), "data"),
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if rt.Tctx.SettingsDir != settings {
		t.Errorf("Tctx.SettingsDir = %q, want %q", rt.Tctx.SettingsDir, settings)
	}
}

func TestPrepareRunPersistsInitialWorkspace(t *testing.T) {
	root := t.TempDir()
	ws := t.TempDir()
	other := t.TempDir()
	settings := t.TempDir()
	rt, err := New(Options{
		RootDir:     root,
		Workspace:   ws,
		SettingsDir: settings,
		Env: map[string]string{
			"ARES_LANG":     "en",
			"ARES_DATA_DIR": filepath.Join(t.TempDir(), "data"),
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	prepared, err := rt.PrepareRun("", "hello", "manual", "", "", nil)
	if err != nil {
		t.Fatalf("PrepareRun new: %v", err)
	}
	if len(prepared.Session.Workspaces) != 1 || !SamePath(prepared.Session.Workspaces[0], ws) {
		t.Errorf("prepared.Session.Workspaces = %v, want [%s]", prepared.Session.Workspaces, ws)
	}
	stored, err := rt.Storage.GetSession(prepared.Session.ID)
	if err != nil || stored == nil {
		t.Fatalf("GetSession: %v, %v", stored, err)
	}
	if len(stored.Workspaces) != 1 || !SamePath(stored.Workspaces[0], ws) {
		t.Errorf("stored.Workspaces = %v, want [%s]", stored.Workspaces, ws)
	}

	// существующая сессия сохраняет свои ссылки на workspace
	if _, err := rt.Storage.SetSessionWorkspaces(prepared.Session.ID, []string{other}); err != nil {
		t.Fatalf("SetSessionWorkspaces: %v", err)
	}
	again, err := rt.PrepareRun(prepared.Session.ID, "more", "manual", "", "", nil)
	if err != nil {
		t.Fatalf("PrepareRun existing: %v", err)
	}
	if len(again.Session.Workspaces) != 1 || !SamePath(again.Session.Workspaces[0], other) {
		t.Errorf("existing session Workspaces = %v, want [%s]", again.Session.Workspaces, other)
	}
	stored, _ = rt.Storage.GetSession(prepared.Session.ID)
	if stored == nil || len(stored.Workspaces) != 1 || !SamePath(stored.Workspaces[0], other) {
		t.Errorf("existing stored.Workspaces = %+v, want [%s]", stored, other)
	}
}

func TestNewWorkspaceExplicitFlag(t *testing.T) {
	root := t.TempDir()
	wsFlag := t.TempDir()
	wsEnv := t.TempDir()
	baseEnv := func(extra map[string]string) map[string]string {
		env := map[string]string{
			"ARES_LANG":     "en",
			"ARES_DATA_DIR": filepath.Join(t.TempDir(), "data"),
		}
		for k, v := range extra {
			env[k] = v
		}
		return env
	}
	// явный --workspace
	rt, err := New(Options{RootDir: root, Workspace: wsFlag, SettingsDir: t.TempDir(), Env: baseEnv(nil)})
	if err != nil {
		t.Fatalf("New(--workspace): %v", err)
	}
	if !rt.Tctx.WorkspaceExplicit {
		t.Error("Tctx.WorkspaceExplicit должен быть true при явном Options.Workspace")
	}
	if !SamePath(rt.Workspace, wsFlag) {
		t.Errorf("rt.Workspace = %q, want %q", rt.Workspace, wsFlag)
	}
	// явный ARES_WORKSPACE из env
	rt, err = New(Options{RootDir: root, SettingsDir: t.TempDir(), Env: baseEnv(map[string]string{"ARES_WORKSPACE": wsEnv})})
	if err != nil {
		t.Fatalf("New(ARES_WORKSPACE): %v", err)
	}
	if !rt.Tctx.WorkspaceExplicit {
		t.Error("Tctx.WorkspaceExplicit должен быть true при ARES_WORKSPACE в env")
	}
	if !SamePath(rt.Workspace, wsEnv) {
		t.Errorf("rt.Workspace = %q, want %q", rt.Workspace, wsEnv)
	}
	// неявный workspace (cwd)
	rt, err = New(Options{RootDir: root, SettingsDir: t.TempDir(), Env: baseEnv(nil)})
	if err != nil {
		t.Fatalf("New(default): %v", err)
	}
	if rt.Tctx.WorkspaceExplicit {
		t.Error("Tctx.WorkspaceExplicit должен быть false без --workspace/ARES_WORKSPACE")
	}
}

func TestNewLocalizedErrorsUseConfigLang(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARES_LANG", "en")
	env := map[string]string{
		"ARES_LANG":     "ru",
		"ARES_DATA_DIR": filepath.Join(t.TempDir(), "data"),
	}
	_, err := New(Options{RootDir: root, Workspace: filepath.Join(t.TempDir(), "nope"), Env: env})
	if err == nil || !strings.Contains(err.Error(), "не найден") {
		t.Errorf("app.New должен использовать ARES_LANG из Env (ru): %v", err)
	}
}
