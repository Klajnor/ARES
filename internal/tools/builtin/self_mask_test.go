package builtin

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestSelfLogAndDiffMaskQuerySecrets: self_log/self_diff маскируют секреты в
// query-параметрах URL (MaskURLSecrets), а не только userinfo.
func TestSelfLogAndDiffMaskQuerySecrets(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git не найден в PATH")
	}
	repo := t.TempDir()
	runGitCmd(t, repo, "init", "-b", "main")
	runGitCmd(t, repo, "config", "user.name", "ares")
	runGitCmd(t, repo, "config", "user.email", "ares@example.com")
	runGitCmd(t, repo, "config", "core.autocrlf", "false")
	writeTestFile(t, filepath.Join(repo, "a.txt"), "v1\n")
	runGitCmd(t, repo, "add", "-A")
	runGitCmd(t, repo, "commit", "-m", "add https://api.example.com/x?token=commitsecret456")
	// Незакоммиченное изменение, чтобы git diff HEAD был непустым.
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("https://api.example.com/v1?api_key=diffsecret123\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	tctx := defaultCtx(repo)
	ctx := context.Background()

	logTool := findTool(t, SelfTools(), "self_log")
	logOut, err := logTool.Execute(ctx, map[string]any{}, tctx)
	if err != nil {
		t.Fatalf("self_log: %v", err)
	}
	if strings.Contains(logOut, "commitsecret456") {
		t.Errorf("self_log: query-секрет не замаскирован: %q", logOut)
	}
	if !strings.Contains(logOut, "token=***") {
		t.Errorf("self_log: ожидался token=***: %q", logOut)
	}

	diffTool := findTool(t, SelfTools(), "self_diff")
	diffOut, err := diffTool.Execute(ctx, map[string]any{}, tctx)
	if err != nil {
		t.Fatalf("self_diff: %v", err)
	}
	if strings.Contains(diffOut, "diffsecret123") {
		t.Errorf("self_diff: query-секрет не замаскирован: %q", diffOut)
	}
	if !strings.Contains(diffOut, "api_key=***") {
		t.Errorf("self_diff: ожидался api_key=***: %q", diffOut)
	}
}
