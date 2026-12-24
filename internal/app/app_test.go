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
