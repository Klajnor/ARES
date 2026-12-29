package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/tools"
)

// TestExploreExpandedToolsStillDeniedMutatingActions: даже если пользователь явно
// расширит tools explore в agents.json, инструменты с isReadOnlyRole-гардом
// отказывают explore в изменяющих действиях (защита в глубину).
func TestExploreExpandedToolsStillDeniedMutatingActions(t *testing.T) {
	t.Setenv("ARES_LANG", "en") // язык сообщений тулов берётся из окружения процесса
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	settingsDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(settingsDir, "agents.json"), []byte(`{
		"agents": {"explore": {"tools": ["edit", "self_branch", "self_config", "task_set_status", "grep"]}}
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{
		"ARES_LANG":     "en",
		"ARES_HOME":     settingsDir,
		"ARES_DATA_DIR": filepath.Join(t.TempDir(), "data"),
	}
	rt, err := New(Options{RootDir: root, Workspace: root, SettingsDir: settingsDir, Env: env})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(rt.Close)
	ex := rt.Roles.Role("explore")
	if ex == nil {
		t.Fatal("explore role missing")
	}
	if ex.CanDelegate {
		t.Error("explore must not gain can_delegate")
	}
	byRole := map[string]bool{}
	for _, tl := range rt.Roles.ToolsForRole("explore", rt.Tools) {
		byRole[tl.Name] = true
	}
	for _, want := range []string{"edit", "self_branch", "self_config", "task_set_status", "grep"} {
		if !byRole[want] {
			t.Errorf("expanded ToolsForRole missing %s: %v", want, byRole)
		}
	}
	find := func(name string) tools.Tool {
		for _, tl := range rt.Tools {
			if tl.Name == name {
				return tl
			}
		}
		t.Fatalf("tool %s not found in runtime tools", name)
		return tools.Tool{}
	}
	tctx := rt.Tctx
	tctx.Role = "explore"
	tctx.RootDir = root
	tctx.WorkspaceDir = root
	tctx.WorkspaceDirs = []string{root}
	tctx.DataDir = rt.Config.DataDir
	tctx.KnowledgeDir = rt.Config.KnowledgeDir

	target := filepath.Join(root, "a.txt")
	if err := os.WriteFile(target, []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := find("edit").Execute(context.Background(), map[string]any{"path": "a.txt", "old_string": "hello", "new_string": "bye"}, tctx); err == nil || !strings.Contains(err.Error(), "только для чтения") {
		t.Errorf("edit must be denied for explore: %v", err)
	}
	if got, _ := os.ReadFile(target); string(got) != "hello\n" {
		t.Errorf("file changed by explore edit: %q", got)
	}
	if _, err := find("self_branch").Execute(context.Background(), map[string]any{"action": "create", "name": "x"}, tctx); err == nil || !strings.Contains(err.Error(), "недоступно") {
		t.Errorf("self_branch create must be denied for explore: %v", err)
	}
	if _, err := find("self_config").Execute(context.Background(), map[string]any{"action": "apply", "config": map[string]any{}}, tctx); err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Errorf("self_config apply must be denied for explore: %v", err)
	}
	if _, err := find("task_set_status").Execute(context.Background(), map[string]any{"status": "done"}, tctx); err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Errorf("task_set_status must be denied for explore: %v", err)
	}
}
