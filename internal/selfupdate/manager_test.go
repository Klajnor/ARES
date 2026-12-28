package selfupdate

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ares/internal/buildinfo"
)

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	buildinfo.ResetCache()
	return strings.TrimSpace(string(out))
}

func initRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git не найден в PATH")
	}
	dir := t.TempDir()
	runGit(t, dir, "init", "-b", "main")
	runGit(t, dir, "config", "user.name", "ARES Test")
	runGit(t, dir, "config", "user.email", "ares-test@localhost")
	runGit(t, dir, "config", "core.autocrlf", "false")
	return dir
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestManagerRepoDetection(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := initRepo(t)
	m := New(dir)
	if !m.IsRepo(ctx) {
		t.Fatal("IsRepo = false для корня репозитория")
	}
	if err := m.EnsureRepo(ctx); err != nil {
		t.Fatalf("EnsureRepo: %v", err)
	}
	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if New(sub).IsRepo(ctx) {
		t.Error("подкаталог не должен считаться корнем репозитория")
	}
	if New(t.TempDir()).IsRepo(ctx) {
		t.Error("временный каталог вне git не должен считаться репозиторием")
	}
}

func TestManagerCommitLogDiffReset(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := initRepo(t)
	m := New(dir)
	writeFile(t, filepath.Join(dir, ".gitignore"), "data/\n*.log\n")
	writeFile(t, filepath.Join(dir, "a.txt"), "one\n")
	writeFile(t, filepath.Join(dir, "ignored.log"), "keep me\n")

	// unborn HEAD: diff не падает
	if diff, err := m.Diff(ctx); err != nil || strings.TrimSpace(diff) != "" {
		t.Fatalf("Diff на пустом репо = %q, %v", diff, err)
	}
	if logOut, err := m.Log(ctx, 5); err != nil || logOut != "Коммитов ещё нет" {
		t.Fatalf("Log на пустом репо = %q, %v", logOut, err)
	}

	// прямой коммит в main запрещён (enforced in code)
	if _, err := m.Commit(ctx, "initial commit"); err == nil || !strings.Contains(err.Error(), "запрещён") {
		t.Fatalf("Commit в main должен быть запрещён: %v", err)
	}
	if _, err := m.Commit(ctx, "   "); err == nil {
		t.Error("пустое сообщение коммита должно быть ошибкой")
	}
	runGit(t, dir, "checkout", "-b", "evolution/test")
	out, err := m.Commit(ctx, "initial commit")
	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if out == "" {
		t.Error("пустой вывод коммита")
	}
	logOut, err := m.Log(ctx, 5)
	if err != nil || !strings.Contains(logOut, "initial commit") {
		t.Fatalf("Log = %q, %v", logOut, err)
	}
	if again, err := m.Commit(ctx, "nothing"); err != nil || !strings.Contains(again, "Нечего коммитить") {
		t.Fatalf("повторный Commit = %q, %v", again, err)
	}

	// изменения: tracked + untracked
	writeFile(t, filepath.Join(dir, "a.txt"), "two\n")
	writeFile(t, filepath.Join(dir, "b.txt"), "new\n")
	status, err := m.Status(ctx)
	if err != nil || !strings.Contains(status, "M a.txt") || !strings.Contains(status, "?? b.txt") {
		t.Fatalf("Status = %q, %v", status, err)
	}
	diff, err := m.Diff(ctx)
	if err != nil || !strings.Contains(diff, "-one") || !strings.Contains(diff, "+two") {
		t.Fatalf("Diff = %q, %v", diff, err)
	}

	// reset (на ветке эволюции): правки откатываются, untracked удаляется, ignored остаётся.
	if _, err := m.Reset(ctx); err != nil {
		t.Fatalf("Reset: %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "a.txt")); strings.TrimSpace(string(data)) != "one" {
		t.Errorf("a.txt не откатан: %q", data)
	}
	if _, err := os.Stat(filepath.Join(dir, "b.txt")); !os.IsNotExist(err) {
		t.Error("untracked b.txt не удалён")
	}
	if _, err := os.Stat(filepath.Join(dir, "ignored.log")); err != nil {
		t.Error("ignored-файл не должен удаляться")
	}
	status, _ = m.Status(ctx)
	if status != "Рабочее дерево чистое" {
		t.Errorf("Status после reset = %q", status)
	}
}

func TestManagerResetDeniedOnMain(t *testing.T) {
	ctx := context.Background()
	dir := initRepo(t)
	writeFile(t, filepath.Join(dir, "a.txt"), "one\n")
	runGit(t, dir, "add", "a.txt")
	runGit(t, dir, "commit", "-m", "init")
	writeFile(t, filepath.Join(dir, "a.txt"), "dirty\n")
	writeFile(t, filepath.Join(dir, "b.txt"), "new\n")
	m := New(dir)
	if _, err := m.Reset(ctx); err == nil || !strings.Contains(err.Error(), "запрещён") || !strings.Contains(err.Error(), "main") {
		t.Fatalf("Reset на main должен быть запрещён: %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "a.txt")); strings.TrimSpace(string(data)) != "dirty" {
		t.Errorf("отказ Reset на main не должен трогать a.txt: %q", data)
	}
	if _, err := os.Stat(filepath.Join(dir, "b.txt")); err != nil {
		t.Error("отказ Reset на main не должен удалять untracked b.txt")
	}
}

func TestManagerResetDeniedOnMaster(t *testing.T) {
	ctx := context.Background()
	dir := initRepo(t)
	runGit(t, dir, "branch", "-m", "main", "master")
	writeFile(t, filepath.Join(dir, "a.txt"), "one\n")
	runGit(t, dir, "add", "a.txt")
	runGit(t, dir, "commit", "-m", "init")
	writeFile(t, filepath.Join(dir, "a.txt"), "dirty\n")
	m := New(dir)
	if _, err := m.Reset(ctx); err == nil || !strings.Contains(err.Error(), "master") {
		t.Fatalf("Reset на master должен быть запрещён: %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "a.txt")); strings.TrimSpace(string(data)) != "dirty" {
		t.Errorf("отказ Reset на master изменил файл: %q", data)
	}
}

func TestManagerDiffUnbornHeadStaged(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := initRepo(t)
	writeFile(t, filepath.Join(dir, "a.txt"), "hello\n")
	runGit(t, dir, "add", "a.txt")
	diff, err := New(dir).Diff(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(diff, "+hello") {
		t.Errorf("Diff(--cached) на unborn HEAD = %q", diff)
	}
}

func TestRunProcessTimeoutAndKillTree(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	begin := time.Now()
	// Процесс спит 15 с — заведомо дольше порога 10 с ниже. Если kill-дерево
	// работает, RunProcess возвращается после таймаута 600 мс за ~1–3 с; если нет —
	// дождётся конца сна (~15 с) и тест упадёт на пороге.
	res, err := RunProcess(ctx, "powershell", []string{"-NoProfile", "-NonInteractive", "-Command", "Start-Sleep -Seconds 15"}, t.TempDir(), 600*time.Millisecond)
	if runtimeIsWindows() {
		if !errors.Is(err, ErrTimeout) {
			t.Fatalf("err = %v, res = %+v", err, res)
		}
		if !res.TimedOut {
			t.Error("TimedOut = false")
		}
		if elapsed := time.Since(begin); elapsed > 10*time.Second {
			t.Fatalf("убийство процесса заняло слишком много (сон 15 с не прерван): %v", elapsed)
		}
	}
}

func runtimeIsWindows() bool {
	return filepath.Separator == '\\'
}

func TestRunProcessExitCodeAndOutput(t *testing.T) {
	t.Parallel()
	if !runtimeIsWindows() {
		t.Skip("тест для Windows PowerShell")
	}
	res, err := RunProcess(context.Background(), "powershell", []string{"-NoProfile", "-NonInteractive", "-Command", "Write-Output 'out'; [Console]::Error.WriteLine('err'); exit 3"}, t.TempDir(), 30*time.Second)
	var exitErr *ExitError
	if !errors.As(err, &exitErr) || exitErr.Code != 3 {
		t.Fatalf("err = %v", err)
	}
	if res.ExitCode != 3 || !strings.Contains(res.Stdout, "out") || !strings.Contains(res.Stderr, "err") {
		t.Fatalf("res = %+v", res)
	}
}
