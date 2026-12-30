package builtin

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/knowledge"
	"ares/internal/tools"
)

func findKnowledgeTool(t *testing.T, name string) tools.Tool {
	t.Helper()
	for _, tl := range KnowledgeTools() {
		if tl.Name == name {
			return tl
		}
	}
	t.Fatalf("tool %q not found in KnowledgeTools()", name)
	return tools.Tool{}
}

// TestKnowledgeSyncActionValidation: пустое/неизвестное действие — ошибка со списком действий.
func TestKnowledgeSyncActionValidation(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	tool := findKnowledgeTool(t, "knowledge_sync")
	tctx := tools.ToolContext{KnowledgeDir: t.TempDir(), Role: "worker"}

	if _, err := tool.Execute(context.Background(), map[string]any{}, tctx); err == nil {
		t.Fatal("empty action must fail")
	} else if !strings.Contains(err.Error(), "action is required") {
		t.Errorf("empty action error = %v", err)
	}
	if _, err := tool.Execute(context.Background(), map[string]any{"action": "bogus"}, tctx); err == nil {
		t.Fatal("unknown action must fail")
	} else if !strings.Contains(err.Error(), "unknown action") {
		t.Errorf("unknown action error = %v", err)
	}
}

// TestKnowledgeSyncReadOnlyRoles: status разрешён read-only роли, pull/push/sync — запрещены.
func TestKnowledgeSyncReadOnlyRoles(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	tool := findKnowledgeTool(t, "knowledge_sync")
	tctx := tools.ToolContext{KnowledgeDir: t.TempDir(), Role: "reviewer"}

	out, err := tool.Execute(context.Background(), map[string]any{"action": "status"}, tctx)
	if err != nil {
		t.Fatalf("status must be allowed for read-only role: %v", err)
	}
	if !strings.Contains(out, "Git repository: no") || !strings.Contains(out, "Remote: not configured") {
		t.Errorf("status output = %q", out)
	}
	for _, action := range []string{"pull", "push", "sync"} {
		_, err := tool.Execute(context.Background(), map[string]any{"action": action}, tctx)
		if err == nil {
			t.Fatalf("%s must be denied for read-only role", action)
		}
		if !strings.Contains(err.Error(), "read-only") {
			t.Errorf("%s error = %v, want read-only", action, err)
		}
	}
}

// TestKnowledgeSyncWorkerSyncsToLocalBareRemote: worker синхронизирует временный vault
// с локальным bare-репозиторием; заметка появляется в bare, status показывает состояние.
func TestKnowledgeSyncWorkerSyncsToLocalBareRemote(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	empty := filepath.Join(t.TempDir(), "gitconfig-empty")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", empty)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	bare := filepath.Join(t.TempDir(), "vault.git")
	initCmd := exec.Command("git", "init", "--bare", "--quiet", bare)
	if out, err := initCmd.CombinedOutput(); err != nil {
		t.Fatalf("git init --bare: %v: %s", err, out)
	}
	dir := filepath.Join(t.TempDir(), "knowledge")
	if _, err := knowledge.New(dir).Write(knowledge.WriteInput{ID: "note-one", Title: "Note One", Content: "body"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv(knowledge.EnvSyncRemote, bare)
	t.Setenv(knowledge.EnvSyncBranch, "")
	t.Setenv(knowledge.EnvSyncToken, "")

	tool := findKnowledgeTool(t, "knowledge_sync")
	tctx := tools.ToolContext{KnowledgeDir: dir, Role: "worker"}
	out, err := tool.Execute(context.Background(), map[string]any{"action": "sync"}, tctx)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if !strings.Contains(out, "committed") || !strings.Contains(out, "Pushed") {
		t.Errorf("sync output = %q, want committed + pushed", out)
	}
	statusOut, err := tool.Execute(context.Background(), map[string]any{"action": "status"}, tctx)
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	for _, want := range []string{"Git repository: yes", "Branch: main", "Uncommitted changes: 0"} {
		if !strings.Contains(statusOut, want) {
			t.Errorf("status missing %q:\n%s", want, statusOut)
		}
	}
	lsCmd := exec.Command("git", "--git-dir", bare, "ls-tree", "-r", "--name-only", "refs/heads/main")
	lsOut, err := lsCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git ls-tree: %v: %s", err, lsOut)
	}
	if !strings.Contains(string(lsOut), "note-one.md") {
		t.Errorf("bare repo missing note-one.md: %s", lsOut)
	}
}
