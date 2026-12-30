package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/knowledge"
)

// isolateKnowledgeEnv изолирует окружение CLI-тестов синхронизации знаний: временный
// ARES_HOME, английский язык, пустые ключи синхронизации.
func isolateKnowledgeEnv(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	home := filepath.Join(t.TempDir(), "ares-home")
	t.Setenv("ARES_HOME", home)
	t.Setenv("ARES_LANG", "en")
	t.Setenv(knowledge.EnvSyncRemote, "")
	t.Setenv(knowledge.EnvSyncBranch, "")
	t.Setenv(knowledge.EnvSyncToken, "")
	t.Setenv("ARES_KNOWLEDGE_DIR", "")
	empty := filepath.Join(t.TempDir(), "gitconfig-empty")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", empty)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

// TestKnowledgeCLIStatusWithoutRemote: status без remote — exit 0, вывод содержит
// подсказку про ARES_KNOWLEDGE_SYNC_REMOTE и "not configured".
func TestKnowledgeCLIStatusWithoutRemote(t *testing.T) {
	isolateKnowledgeEnv(t)
	var code int
	out := captureStdout(t, func() { code = Run([]string{"knowledge", "status"}) })
	if code != 0 {
		t.Fatalf("status exit = %d, want 0 (out=%q)", code, out)
	}
	if !strings.Contains(out, "not configured") || !strings.Contains(out, knowledge.EnvSyncRemote) {
		t.Errorf("status output = %q", out)
	}
	if !strings.Contains(out, "Git repository: no") {
		t.Errorf("status output must report no git repository: %q", out)
	}
}

// TestKnowledgeCLISyncWithoutRemoteFails: sync без remote — exit 1, stderr с подсказкой.
func TestKnowledgeCLISyncWithoutRemoteFails(t *testing.T) {
	isolateKnowledgeEnv(t)
	var code int
	errOut := captureStderr(t, func() { code = Run([]string{"knowledge", "sync"}) })
	if code != 1 {
		t.Fatalf("sync without remote exit = %d, want 1", code)
	}
	if !strings.Contains(errOut, knowledge.EnvSyncRemote) {
		t.Errorf("stderr = %q, want hint about %s", errOut, knowledge.EnvSyncRemote)
	}
}

// TestKnowledgeCLISyncWithLocalBareRemote: status/sync/pull/push с локальным bare-remote.
func TestKnowledgeCLISyncWithLocalBareRemote(t *testing.T) {
	isolateKnowledgeEnv(t)
	home := os.Getenv("ARES_HOME")
	bare := filepath.Join(t.TempDir(), "vault.git")
	if out, err := exec.Command("git", "init", "--bare", "--quiet", bare).CombinedOutput(); err != nil {
		t.Fatalf("git init --bare: %v: %s", err, out)
	}
	t.Setenv(knowledge.EnvSyncRemote, bare)
	// Заметка в каталоге знаний по умолчанию (<ARES_HOME>/data/knowledge).
	knowledgeDir := filepath.Join(home, "data", "knowledge")
	if _, err := knowledge.New(knowledgeDir).Write(knowledge.WriteInput{ID: "note-one", Title: "Note One", Content: "body"}); err != nil {
		t.Fatal(err)
	}

	var code int
	out := captureStdout(t, func() { code = Run([]string{"knowledge", "sync"}) })
	if code != 0 {
		t.Fatalf("sync exit = %d (out=%q)", code, out)
	}
	if !strings.Contains(out, "committed") || !strings.Contains(out, "Pushed") {
		t.Errorf("sync output = %q", out)
	}

	code = 0
	out = captureStdout(t, func() { code = Run([]string{"knowledge", "status"}) })
	if code != 0 {
		t.Fatalf("status exit = %d (out=%q)", code, out)
	}
	for _, want := range []string{"Branch: main", "Git repository: yes", "Uncommitted changes: 0"} {
		if !strings.Contains(out, want) {
			t.Errorf("status output missing %q:\n%s", want, out)
		}
	}
	if !strings.Contains(out, bare) {
		t.Errorf("status output must show remote: %q", out)
	}

	code = 0
	out = captureStdout(t, func() { code = Run([]string{"knowledge", "pull"}) })
	if code != 0 {
		t.Fatalf("pull exit = %d (out=%q)", code, out)
	}
	if !strings.Contains(out, "up to date") {
		t.Errorf("pull output = %q", out)
	}
	code = 0
	out = captureStdout(t, func() { code = Run([]string{"knowledge", "push"}) })
	if code != 0 {
		t.Fatalf("push exit = %d (out=%q)", code, out)
	}
	if !strings.Contains(out, "Nothing to push") && !strings.Contains(out, "up to date") {
		t.Errorf("push output = %q", out)
	}

	// status --json — валидный JSON с состоянием.
	code = 0
	out = captureStdout(t, func() { code = Run([]string{"knowledge", "status", "--json"}) })
	if code != 0 {
		t.Fatalf("status --json exit = %d (out=%q)", code, out)
	}
	if !strings.Contains(out, `"Repo": true`) || !strings.Contains(out, `"Branch": "main"`) {
		t.Errorf("status --json output = %q", out)
	}
}

// TestKnowledgeCLIMasksTokenAndUserinfo: status маскирует учётные данные remote и не
// выводит токен.
func TestKnowledgeCLIMasksTokenAndUserinfo(t *testing.T) {
	isolateKnowledgeEnv(t)
	const token = "ghp_CliSecretToken123456"
	remote := "https://user:secretpass@github.com/o/r.git"
	t.Setenv(knowledge.EnvSyncRemote, remote)
	t.Setenv(knowledge.EnvSyncToken, token)

	var code int
	out := captureStdout(t, func() { code = Run([]string{"knowledge", "status"}) })
	if code != 0 {
		t.Fatalf("status exit = %d (out=%q)", code, out)
	}
	if strings.Contains(out, "secretpass") {
		t.Errorf("status output leaked password: %q", out)
	}
	if strings.Contains(out, token) {
		t.Errorf("status output leaked token: %q", out)
	}
	if !strings.Contains(out, "***@github.com/o/r.git") {
		t.Errorf("status output must show masked remote: %q", out)
	}
	if !strings.Contains(out, "GitHub token: configured") {
		t.Errorf("status output must report configured token: %q", out)
	}
}

// TestKnowledgeCLIUsageAndUnknown: usage без/с --help и неизвестная подкоманда.
func TestKnowledgeCLIUsageAndUnknown(t *testing.T) {
	isolateKnowledgeEnv(t)
	var code int
	out := captureStdout(t, func() { code = Run([]string{"knowledge", "--help"}) })
	if code != 0 {
		t.Errorf("knowledge --help exit = %d, want 0", code)
	}
	if !strings.Contains(out, "ares knowledge status|pull|push|sync") {
		t.Errorf("usage output = %q", out)
	}
	code = 0
	_ = captureStdout(t, func() { code = Run([]string{"knowledge"}) })
	if code != 1 {
		t.Errorf("knowledge without args exit = %d, want 1", code)
	}
	code = 0
	errOut := captureStderr(t, func() { code = Run([]string{"knowledge", "bogus"}) })
	if code != 1 {
		t.Errorf("unknown subcommand exit = %d, want 1", code)
	}
	if !strings.Contains(errOut, "bogus") {
		t.Errorf("unknown subcommand stderr = %q", errOut)
	}
}
