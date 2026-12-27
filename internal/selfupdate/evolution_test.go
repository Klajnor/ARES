package selfupdate

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/buildinfo"
)

func initRepoBranch(t *testing.T, branch string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git не найден в PATH")
	}
	dir := t.TempDir()
	runGit(t, dir, "init", "-b", branch)
	runGit(t, dir, "config", "user.name", "ARES Test")
	runGit(t, dir, "config", "user.email", "ares-test@localhost")
	runGit(t, dir, "config", "core.autocrlf", "false")
	writeFile(t, filepath.Join(dir, "a.txt"), "base\n")
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-m", "init")
	return dir
}

func initBare(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runGit(t, dir, "init", "--bare")
	return dir
}

func bareRef(t *testing.T, bare, ref string) string {
	t.Helper()
	cmd := exec.Command("git", "--git-dir", bare, "rev-parse", ref)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git --git-dir %s rev-parse %s: %v", bare, ref, err)
	}
	return strings.TrimSpace(string(out))
}

func TestValidateBranchName(t *testing.T) {
	t.Parallel()
	valid := []string{"main", "master", "evolution/tree-navigation", "feature/x-1.2", "fix_bug", "release/v1.0.0"}
	for _, name := range valid {
		if err := ValidateBranchName(name); err != nil {
			t.Errorf("ValidateBranchName(%q) = %v, want nil", name, err)
		}
	}
	invalid := []string{"", "a b", "a..b", "-lead", "/lead", "trail/", "a//b", "a:b", `a\b`, "a.lock", "x.lock/y", "refs/heads/x", "@", ".hidden", "x.", "a~b", "a^b", "a?b", "a*b"}
	for _, name := range invalid {
		if err := ValidateBranchName(name); err == nil {
			t.Errorf("ValidateBranchName(%q) = nil, want error", name)
		}
	}
}

func TestDefaultBranchDetection(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	mainRepo := initRepoBranch(t, "main")
	if branch, err := New(mainRepo).DefaultBranch(ctx); err != nil || branch != "main" {
		t.Errorf("репо с main: %q, %v", branch, err)
	}
	masterRepo := initRepoBranch(t, "master")
	if branch, err := New(masterRepo).DefaultBranch(ctx); err != nil || branch != "master" {
		t.Errorf("репо с master: %q, %v", branch, err)
	}
	otherRepo := initRepoBranch(t, "trunk")
	if _, err := New(otherRepo).DefaultBranch(ctx); err == nil {
		t.Error("репо без main/master должно давать ошибку")
	}
}

func TestBranchCreateSwitchList(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := initRepoBranch(t, "main")
	m := New(dir)

	if cur, err := m.CurrentBranch(ctx); err != nil || cur != "main" {
		t.Fatalf("CurrentBranch = %q, %v", cur, err)
	}
	if err := m.CreateBranch(ctx, "evolution/feature-1"); err != nil {
		t.Fatalf("CreateBranch: %v", err)
	}
	if cur, _ := m.CurrentBranch(ctx); cur != "evolution/feature-1" {
		t.Errorf("после create текущая ветка = %q", cur)
	}
	if !m.BranchExists(ctx, "evolution/feature-1") || !m.BranchExists(ctx, "main") || m.BranchExists(ctx, "nope") {
		t.Error("BranchExists вернул неверно")
	}
	list, err := m.ListBranches(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(list, "* evolution/feature-1") || !strings.Contains(list, "  main") {
		t.Errorf("ListBranches = %q", list)
	}
	if err := m.CreateBranch(ctx, "main"); err == nil {
		t.Error("создание существующей ветки должно быть ошибкой")
	}
	if err := m.CreateBranch(ctx, "bad name"); err == nil {
		t.Error("некорректное имя должно быть ошибкой")
	}

	if err := m.SwitchBranch(ctx, "main"); err != nil {
		t.Fatalf("SwitchBranch: %v", err)
	}
	if cur, _ := m.CurrentBranch(ctx); cur != "main" {
		t.Errorf("после switch текущая ветка = %q", cur)
	}
	if err := m.SwitchBranch(ctx, "missing"); err == nil || !strings.Contains(err.Error(), "не найдена") {
		t.Errorf("switch в несуществующую: %v", err)
	}
	if err := m.SwitchBranch(ctx, "../bad"); err == nil {
		t.Error("switch с опасным именем должен быть ошибкой")
	}

	// грязное дерево: switch запрещён
	writeFile(t, filepath.Join(dir, "dirty.txt"), "dirty\n")
	if err := m.SwitchBranch(ctx, "evolution/feature-1"); err == nil || !strings.Contains(err.Error(), "грязн") {
		t.Errorf("switch с грязным деревом: %v", err)
	}
}

func TestPushSuccessToBareAndFileURL(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	work := initRepoBranch(t, "main")
	bare := initBare(t)

	out, err := Push(ctx, work, bare, "")
	if err != nil {
		t.Fatalf("Push main в bare: %v", err)
	}
	if !strings.Contains(out, "Запушено: main") {
		t.Errorf("вывод push = %q", out)
	}
	localHead := runGit(t, work, "rev-parse", "HEAD")
	if got := bareRef(t, bare, "refs/heads/main"); got != localHead {
		t.Errorf("main в bare = %q, want %q", got, localHead)
	}

	// ветка эволюции + push по file:// URL и явному branch
	runGit(t, work, "checkout", "-b", "evolution/one")
	writeFile(t, filepath.Join(work, "b.txt"), "new\n")
	runGit(t, work, "add", "-A")
	runGit(t, work, "commit", "-m", "evolution change")
	featureHead := runGit(t, work, "rev-parse", "HEAD")
	fileURL := "file:///" + strings.TrimPrefix(filepath.ToSlash(bare), "/")
	out, err = Push(ctx, work, fileURL, "evolution/one")
	if err != nil {
		t.Fatalf("Push ветки по file://: %v", err)
	}
	if !strings.Contains(out, "evolution/one") {
		t.Errorf("вывод = %q", out)
	}
	if got := bareRef(t, bare, "refs/heads/evolution/one"); got != featureHead {
		t.Errorf("ветка в bare = %q, want %q", got, featureHead)
	}

	// push main, находясь на другой ветке (branch param)
	if _, err := Push(ctx, work, bare, "main"); err != nil {
		t.Fatalf("Push main с feature-ветки: %v", err)
	}

	// origin как remote
	runGit(t, work, "remote", "add", "origin", bare)
	if _, err := Push(ctx, work, "origin", "main"); err != nil {
		t.Fatalf("Push origin: %v", err)
	}
}

func TestPushDirtyTreeRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	work := initRepoBranch(t, "main")
	bare := initBare(t)
	writeFile(t, filepath.Join(work, "a.txt"), "dirty\n")
	_, err := Push(ctx, work, bare, "")
	if err == nil || !strings.Contains(err.Error(), "грязн") {
		t.Fatalf("push с грязным деревом должен быть отклонён: %v", err)
	}
	if _, statErr := exec.Command("git", "--git-dir", bare, "rev-parse", "--verify", "refs/heads/main").Output(); statErr == nil {
		t.Error("ветка не должна была запушиться")
	}
}

func TestResolvePushTarget(t *testing.T) {
	ctx := context.Background()
	work := initRepoBranch(t, "main")
	bare := initBare(t)
	t.Setenv("ARES_GITHUB_REPO", "")
	t.Setenv("ARES_UPSTREAM_REPO", "")

	cases := []struct {
		target string
		want   string
	}{
		{"origin", "origin"},
		{"owner/repo", "https://github.com/owner/repo.git"},
		{"owner/repo.git", "https://github.com/owner/repo.git"},
		{"https://gitlab.com/o/r.git", "https://gitlab.com/o/r.git"},
		{"git@github.com:o/r.git", "git@github.com:o/r.git"},
		{"file:///tmp/repo.git", "file:///tmp/repo.git"},
		{bare, bare},
	}
	for _, c := range cases {
		got, err := ResolvePushTarget(ctx, work, c.target)
		if err != nil {
			t.Errorf("ResolvePushTarget(%q) error: %v", c.target, err)
			continue
		}
		if got != c.want {
			t.Errorf("ResolvePushTarget(%q) = %q, want %q", c.target, got, c.want)
		}
	}

	for _, bad := range []string{"", "unknown-target", filepath.Join(t.TempDir(), "missing")} {
		if _, err := ResolvePushTarget(ctx, work, bad); err == nil {
			t.Errorf("ResolvePushTarget(%q) должен вернуть ошибку", bad)
		}
	}

	// distribution: env → buildinfo.Repository
	t.Setenv("ARES_GITHUB_REPO", "fork/ares")
	if got, err := ResolvePushTarget(ctx, work, "distribution"); err != nil || got != "https://github.com/fork/ares.git" {
		t.Errorf("distribution из env = %q, %v", got, err)
	}
	t.Setenv("ARES_GITHUB_REPO", "")
	oldRepo := buildinfo.Repository
	t.Cleanup(func() { buildinfo.Repository = oldRepo })
	buildinfo.Repository = "dist/ares"
	if got, err := ResolvePushTarget(ctx, work, "distribution"); err != nil || got != "https://github.com/dist/ares.git" {
		t.Errorf("distribution из buildinfo = %q, %v", got, err)
	}
	buildinfo.Repository = ""
	if _, err := ResolvePushTarget(ctx, work, "distribution"); err == nil {
		t.Error("distribution без buildinfo/env/origin должен быть ошибкой")
	}

	// маскирование userinfo в сообщении об ошибке
	if _, err := ResolvePushTarget(ctx, work, "https://user:secret@github.com/o/r.git extra"); err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("userinfo не замаскирован: %v", err)
	}
}

func TestPushFailureMasksUserinfo(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	work := initRepoBranch(t, "main")
	_, err := Push(ctx, work, "https://user:secret@127.0.0.1:1/repo.git", "")
	if err == nil {
		t.Fatal("ожидалась ошибка push")
	}
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("userinfo утёк в ошибку: %v", err)
	}
	if !strings.Contains(err.Error(), "https://***@127.0.0.1:1/repo.git") {
		t.Errorf("в ошибке нет замаскированного remote: %v", err)
	}
	if !strings.Contains(err.Error(), "self_push") {
		t.Errorf("ошибка без префикса self_push: %v", err)
	}
}

func TestResolvePushTargetDistributionFallsBackToOrigin(t *testing.T) {
	ctx := context.Background()
	work := initRepoBranch(t, "main")
	runGit(t, work, "remote", "add", "origin", "git@github.com:origin-owner/ares.git")
	t.Setenv("ARES_GITHUB_REPO", "")
	t.Setenv("ARES_UPSTREAM_REPO", "")
	oldRepo := buildinfo.Repository
	t.Cleanup(func() { buildinfo.Repository = oldRepo })
	buildinfo.Repository = ""

	got, err := ResolvePushTarget(ctx, work, "distribution")
	if err != nil {
		t.Fatal(err)
	}
	if got != "https://github.com/origin-owner/ares.git" {
		t.Errorf("distribution fallback origin = %q", got)
	}
}

func TestPushIntoNonRepoFails(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	work := initRepoBranch(t, "main")
	notRepo := t.TempDir()
	if err := os.WriteFile(filepath.Join(notRepo, "x.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Push(ctx, work, notRepo, "")
	if err == nil || !strings.Contains(err.Error(), "self_push") {
		t.Fatalf("push в не-репозиторий должен вернуть понятную ошибку: %v", err)
	}
}
