package builtin

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"ares/internal/tools"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func findTool(t *testing.T, list []tools.Tool, name string) tools.Tool {
	t.Helper()
	for _, tool := range list {
		if tool.Name == name {
			return tool
		}
	}
	t.Fatalf("тул %q не найден", name)
	return tools.Tool{}
}

// makeJunction создаёт junction (Windows) или symlink на каталог (не-Windows) link → target.
func makeJunction(t *testing.T, target, link string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput()
		if err != nil {
			t.Skipf("не удалось создать junction %s → %s: %v: %s", link, target, err, out)
		}
		return
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("не удалось создать symlink: %v", err)
	}
}

// makeSymlink создаёт symlink на файл; возвращает false, если ОС не разрешает (Windows без привилегии).
func makeSymlink(t *testing.T, target, link string) bool {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Logf("symlink %s → %s недоступен: %v", link, target, err)
		return false
	}
	return true
}

func runGitCmd(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func newGoRepo(t *testing.T, branch string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git не найден в PATH")
	}
	dir := t.TempDir()
	runGitCmd(t, dir, "init", "-b", branch)
	runGitCmd(t, dir, "config", "user.name", "ARES Test")
	runGitCmd(t, dir, "config", "user.email", "ares-test@localhost")
	runGitCmd(t, dir, "config", "core.autocrlf", "false")
	writeTestFile(t, filepath.Join(dir, "go.mod"), "module example\n\ngo 1.27\n")
	writeTestFile(t, filepath.Join(dir, "main.go"), "package main\n\nfunc main() {}\n")
	writeTestFile(t, filepath.Join(dir, "main_test.go"), "package main\n\nimport \"testing\"\n\nfunc TestOK(t *testing.T) {}\n")
	writeTestFile(t, filepath.Join(dir, ".gitignore"), "bin/\ndata/\n*.exe\nexample\n")
	runGitCmd(t, dir, "add", "-A")
	runGitCmd(t, dir, "commit", "-m", "init")
	return dir
}

// stubProjectChecks подменяет projectChecks на время теста; по умолчанию — зелёные проверки.
// Настоящий go build/vet/test в тестах запускается только в TestSelfChecksGoModule.
func stubProjectChecks(t *testing.T, fn func(ctx context.Context, rootDir string) (bool, string, error)) {
	t.Helper()
	if fn == nil {
		fn = func(context.Context, string) (bool, string, error) {
			return true, "РЕЗУЛЬТАТ: ВСЁ ЗЕЛЁНОЕ\n\n[build: OK]\n\n[vet: OK]\n\n[test: OK]", nil
		}
	}
	old := projectChecks
	projectChecks = fn
	t.Cleanup(func() { projectChecks = old })
}

func newBareRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runGitCmd(t, dir, "init", "--bare")
	return dir
}

func commitAll(t *testing.T, dir, message string) {
	t.Helper()
	runGitCmd(t, dir, "add", "-A")
	runGitCmd(t, dir, "commit", "-m", message)
}
