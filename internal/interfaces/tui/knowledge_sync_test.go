package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ares/internal/knowledge"
	"ares/internal/term"
)

// isolateKnowledgeSyncGitConfig изолирует тест от пользовательского git config
// (core.hooksPath/идентичность не должны влиять на git-вызовы синхронизации).
func isolateKnowledgeSyncGitConfig(t *testing.T) {
	t.Helper()
	empty := filepath.Join(t.TempDir(), "gitconfig-empty")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", empty)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

// TestKnowledgeSyncSubmenuAndStatus: /settings → Knowledge sync: подменю с пунктами
// status/pull/push/sync/back; Status открывает info-диалог с офлайн-состоянием.
func TestKnowledgeSyncSubmenuAndStatus(t *testing.T) {
	a, _ := newMenuApp(t)
	a.runCommand(Command{Name: "settings"})
	pickValue(t, a, "knowledgesync")
	d := openSelectDialog(t, a)
	if d.Title() != "Knowledge sync" {
		t.Fatalf("submenu title = %q", d.Title())
	}
	wantValues := []string{"status", "pull", "push", "sync", "back"}
	if len(d.items) != len(wantValues) {
		t.Fatalf("submenu items = %v, want %v", matchedValues(d), wantValues)
	}
	for i, want := range wantValues {
		if d.items[i].Value != want {
			t.Errorf("submenu[%d].Value = %q, want %q", i, d.items[i].Value, want)
		}
		if strings.Contains(d.items[i].Label, "%!") || strings.Contains(d.items[i].Desc, "%!") {
			t.Errorf("submenu[%d] has format error: %+v", i, d.items[i])
		}
	}
	pickValue(t, a, "status")
	info, ok := a.dlg.(*infoDialog)
	if !ok {
		t.Fatalf("status: expected infoDialog, got %T", a.dlg)
	}
	c := info.content
	for _, want := range []string{"Git repository: no", "Remote: not configured", "Branch: main", "GitHub token: not configured"} {
		if !strings.Contains(c, want) {
			t.Errorf("status info missing %q:\n%s", want, c)
		}
	}
	a.handleKey(kKind(term.KeyEsc))
	if a.dlg != nil {
		t.Fatalf("Esc must close info dialog, got %T", a.dlg)
	}
}

// TestKnowledgeSyncInTUI: pick sync с локальным bare-remote доводит фоновую операцию до
// info-диалога с результатом; заметка появляется в bare-репозитории.
func TestKnowledgeSyncInTUI(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	isolateKnowledgeSyncGitConfig(t)
	a, _ := newMenuApp(t)
	bare := filepath.Join(t.TempDir(), "vault.git")
	if out, err := exec.Command("git", "init", "--bare", "--quiet", bare).CombinedOutput(); err != nil {
		t.Fatalf("git init --bare: %v: %s", err, out)
	}
	dir := a.rt.Config.KnowledgeDir
	if _, err := knowledge.New(dir).Write(knowledge.WriteInput{ID: "note-one", Title: "Note One", Content: "body"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv(knowledge.EnvSyncRemote, bare)
	t.Setenv(knowledge.EnvSyncBranch, "")
	t.Setenv(knowledge.EnvSyncToken, "")

	a.runCommand(Command{Name: "settings"})
	pickValue(t, a, "knowledgesync")
	pickValue(t, a, "sync")
	// Пока идёт операция, открыт модальный диалог отмены.
	if _, ok := a.dlg.(*selectDialog); !ok {
		t.Fatalf("running sync must show cancel dialog, got %T", a.dlg)
	}
	deadline := time.Now().Add(10 * time.Second)
	var info *infoDialog
	for {
		a.pollKnowledgeSync()
		if a.knowledgeSyncCh == nil {
			if d, ok := a.dlg.(*infoDialog); ok {
				info = d
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("knowledge sync did not finish within 10s, dlg=%T", a.dlg)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if info == nil {
		t.Fatalf("sync result must open infoDialog, got %T", a.dlg)
	}
	c := info.content
	if !strings.Contains(c, "committed") || !strings.Contains(c, "Pushed") {
		t.Errorf("sync info content = %q, want committed + pushed", c)
	}
	if !strings.Contains(a.status, "finished") {
		t.Errorf("status = %q, want finished", a.status)
	}
	out, err := exec.Command("git", "--git-dir", bare, "ls-tree", "-r", "--name-only", "refs/heads/main").CombinedOutput()
	if err != nil {
		t.Fatalf("git ls-tree: %v: %s", err, out)
	}
	if !strings.Contains(string(out), "note-one.md") {
		t.Errorf("bare repo missing note-one.md: %s", out)
	}
}

// TestKnowledgeSyncCancelAddsNoError: отмена pull (Esc в диалоге ожидания) не добавляет
// ошибку в транскрипт и возвращает в меню настроек.
func TestKnowledgeSyncCancelAddsNoError(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	isolateKnowledgeSyncGitConfig(t)
	a, _ := newMenuApp(t)
	a.runCommand(Command{Name: "settings"})
	pickValue(t, a, "knowledgesync")
	pickValue(t, a, "pull")
	if _, ok := a.dlg.(*selectDialog); !ok {
		t.Fatalf("running pull must show cancel dialog, got %T", a.dlg)
	}
	ch := a.knowledgeSyncCh
	if ch == nil {
		t.Fatal("knowledgeSyncCh must be set while pull is running")
	}
	a.handleKey(kKind(term.KeyEsc)) // отмена: cancel + back в меню настроек
	if d := openSelectDialog(t, a); d.Title() != "Settings" {
		t.Fatalf("after cancel expected Settings, got %q", d.Title())
	}
	if a.knowledgeSyncCh != nil {
		t.Error("knowledgeSyncCh must be cleared after cancel")
	}
	if a.status != "Knowledge sync canceled" {
		t.Errorf("status after cancel = %q, want canceled status", a.status)
	}
	// Дожидаемся завершения горутины (контекст отменён, результат уходит в буферизованный канал,
	// который уже отвязан от fsApp) — иначе TempDir cleanup гоняется с git-процессом.
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal("canceled sync goroutine did not finish within 5s")
	}
	a.pollKnowledgeSync()
	for _, b := range a.blocks {
		if b.kind == blockError {
			t.Errorf("canceled sync added error block: %q", b.text)
		}
	}
	if _, err := os.Stat(a.rt.Config.KnowledgeDir); err != nil && !os.IsNotExist(err) {
		t.Errorf("unexpected knowledge dir stat error: %v", err)
	}
}
