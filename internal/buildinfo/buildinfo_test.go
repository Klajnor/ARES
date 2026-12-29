package buildinfo

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestNormalizeGitHubRepo(t *testing.T) {
	cases := map[string]string{
		"git@github.com:owner/repo.git":                "owner/repo",
		"git@github.com:owner/repo":                    "owner/repo",
		"https://github.com/owner/repo.git":            "owner/repo",
		"https://github.com/owner/repo":                "owner/repo",
		"https://github.com/owner/repo/":               "owner/repo",
		"https://user:token@github.com/owner/repo.git": "owner/repo",
		"ssh://git@github.com/owner/repo.git":          "owner/repo",
		"ssh://git@github.com:22/owner/repo.git":       "owner/repo",
		"git://github.com/owner/repo.git":              "owner/repo",
		"github.com/owner/repo":                        "owner/repo",
		"owner/repo":                                   "owner/repo",
		"  owner/repo.git  ":                           "owner/repo",
		"https://gitlab.com/owner/repo.git":            "",
		"git@gitlab.com:owner/repo.git":                "",
		"https://github.com/owner/repo/tree/main":      "",
		"https://github.com/owner":                     "",
		"C:\\repos\\ares":                              "",
		"/home/user/ares":                              "",
		"../local/repo":                                "",
		"owner/..":                                     "",
		"":                                             "",
		"owner/repo/extra":                             "",
	}
	for in, want := range cases {
		if got := NormalizeGitHubRepo(in); got != want {
			t.Errorf("NormalizeGitHubRepo(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestGitHubURL(t *testing.T) {
	if got := GitHubURL("fork/ares"); got != "https://github.com/fork/ares.git" {
		t.Errorf("GitHubURL(owner/repo) = %q", got)
	}
	if got := GitHubURL("https://gitlab.com/o/r.git"); got != "https://gitlab.com/o/r.git" {
		t.Errorf("не-GitHub URL должен остаться как есть: %q", got)
	}
	if got := GitHubURL(`C:\tmp\bare.git`); got != `C:\tmp\bare.git` {
		t.Errorf("локальный путь должен остаться как есть: %q", got)
	}
	if got := GitHubURL("  "); got != "" {
		t.Errorf("пусто → %q", got)
	}
}

// rawGit — git-команда для теста БЕЗ сброса кэша buildinfo (чтобы проверять сам кэш).
func rawGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// runGit — git-команда фикстуры; после неё сбрасывает кэш git-данных Resolve.
func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out := rawGit(t, dir, args...)
	ResetCache()
	return out
}

func initRepoWithGithubRemotes(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git не найден в PATH")
	}
	dir := t.TempDir()
	runGit(t, dir, "init", "-b", "main")
	runGit(t, dir, "config", "user.name", "ARES Test")
	runGit(t, dir, "config", "user.email", "ares-test@localhost")
	runGit(t, dir, "remote", "add", "origin", "git@github.com:fork-owner/ares.git")
	runGit(t, dir, "remote", "add", "upstream", "https://github.com/acme/ares")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-m", "init")
	return dir
}

func TestResolveFallbackFromGit(t *testing.T) {
	dir := initRepoWithGithubRemotes(t)
	t.Setenv("ARES_GITHUB_REPO", "")
	t.Setenv("ARES_UPSTREAM_REPO", "")
	oldRepo, oldUp, oldVersion, oldCommit := Repository, Upstream, Version, Commit
	t.Cleanup(func() { Repository, Upstream, Version, Commit = oldRepo, oldUp, oldVersion, oldCommit })
	Repository, Upstream, Version, Commit = "", "", "0.1.0", ""

	info := Resolve(context.Background(), dir)
	if info.Repository != "fork-owner/ares" {
		t.Errorf("Repository = %q", info.Repository)
	}
	if info.Upstream != "acme/ares" {
		t.Errorf("Upstream = %q", info.Upstream)
	}
	if info.Distribution != "fork-owner/ares" {
		t.Errorf("Distribution = %q", info.Distribution)
	}
	if info.OriginURL != "git@github.com:fork-owner/ares.git" {
		t.Errorf("OriginURL = %q", info.OriginURL)
	}
	if info.UpstreamURL != "https://github.com/acme/ares" {
		t.Errorf("UpstreamURL = %q", info.UpstreamURL)
	}
	if info.Branch != "main" {
		t.Errorf("Branch = %q", info.Branch)
	}
	if info.Version != "0.1.0" {
		t.Errorf("Version = %q", info.Version)
	}
	if len(info.Commit) < 4 {
		t.Errorf("Commit fallback из git = %q", info.Commit)
	}
	line := info.PromptLine("ru")
	for _, want := range []string{"АРЭС собран из GitHub-репозитория fork-owner/ares", "origin: git@github.com:fork-owner/ares.git", "upstream: acme/ares", "ветка: main"} {
		if !strings.Contains(line, want) {
			t.Errorf("PromptLine(ru) не содержит %q: %s", want, line)
		}
	}
	enLine := info.PromptLine("en")
	for _, want := range []string{"ARES was built from GitHub repository fork-owner/ares", "origin: git@github.com:fork-owner/ares.git", "upstream: acme/ares", "branch: main"} {
		if !strings.Contains(enLine, want) {
			t.Errorf("PromptLine(en) не содержит %q: %s", want, enLine)
		}
	}
}

func TestResolveEnvOverridesBuildinfo(t *testing.T) {
	dir := initRepoWithGithubRemotes(t)
	oldRepo, oldUp, oldVersion, oldCommit := Repository, Upstream, Version, Commit
	t.Cleanup(func() { Repository, Upstream, Version, Commit = oldRepo, oldUp, oldVersion, oldCommit })
	Repository, Upstream, Version, Commit = "built/dist", "built/up", "2.0.0", "abc1234"

	// env пуст → buildinfo важнее origin
	t.Setenv("ARES_GITHUB_REPO", "")
	t.Setenv("ARES_UPSTREAM_REPO", "")
	info := Resolve(context.Background(), dir)
	if info.Repository != "built/dist" || info.Upstream != "built/up" || info.Version != "2.0.0" || info.Commit != "abc1234" {
		t.Fatalf("buildinfo не применён: %+v", info)
	}

	// env переопределяет buildinfo
	t.Setenv("ARES_GITHUB_REPO", "https://github.com/env-fork/ares.git")
	t.Setenv("ARES_UPSTREAM_REPO", "env-up/ares")
	info = Resolve(context.Background(), dir)
	if info.Repository != "env-fork/ares" || info.Upstream != "env-up/ares" {
		t.Fatalf("env override не сработал: %+v", info)
	}
	if info.Distribution != "env-fork/ares" {
		t.Errorf("Distribution = %q", info.Distribution)
	}
}

func TestPromptLineMasksUserInfo(t *testing.T) {
	info := Info{
		Distribution: "https://ghp_TOKEN123@github.com/o/r.git",
		OriginURL:    "https://user:pass@github.com/o/r.git",
		UpstreamURL:  "https://tok-xyz@github.com/up/r.git",
		Upstream:     "https://tok-up@github.com/up/r.git",
		Branch:       "main",
		Version:      "dev",
	}
	for _, lang := range []string{"en", "ru"} {
		line := info.PromptLine(lang)
		for _, secret := range []string{"ghp_TOKEN123", "user:pass", "tok-xyz", "tok-up"} {
			if strings.Contains(line, secret) {
				t.Errorf("PromptLine(%s) содержит секрет %q: %s", lang, secret, line)
			}
		}
		for _, want := range []string{"https://***@github.com/o/r.git", "upstream: https://***@github.com/up/r.git", "origin: https://***@github.com/o/r.git"} {
			if !strings.Contains(line, want) {
				t.Errorf("PromptLine(%s) не содержит %q: %s", lang, want, line)
			}
		}
	}
	// Distribution/OriginURL в структуре не портятся (нужны self_push)
	if info.Distribution != "https://ghp_TOKEN123@github.com/o/r.git" || info.OriginURL != "https://user:pass@github.com/o/r.git" {
		t.Error("маскирование не должно менять поля Info")
	}
}

func TestResolveVersionFallbackFromGitWhenEmpty(t *testing.T) {
	dir := initRepoWithGithubRemotes(t)
	t.Setenv("ARES_GITHUB_REPO", "")
	t.Setenv("ARES_UPSTREAM_REPO", "")
	oldRepo, oldUp, oldVersion, oldCommit := Repository, Upstream, Version, Commit
	t.Cleanup(func() { Repository, Upstream, Version, Commit = oldRepo, oldUp, oldVersion, oldCommit })
	Repository, Upstream, Version, Commit = "", "", "", ""

	info := Resolve(context.Background(), dir)
	if info.Version == "" || info.Version == "dev" || info.Version == "0.1.0" {
		t.Errorf("Version без ldflags должен браться из git describe --always, получено %q", info.Version)
	}
	if info.Commit == "" {
		t.Error("Commit без ldflags должен браться из git rev-parse")
	}
}

// TestResolveCacheHit: кэш реально отдаёт прежние git-данные после изменения
// репозитория (до ResetCache), ключ нормализуется, env/buildinfo читаются заново,
// а после ResetCache Resolve видит новый коммит и remote.
func TestResolveCacheHit(t *testing.T) {
	dir := initRepoWithGithubRemotes(t)
	t.Cleanup(ResetCache)
	t.Setenv("ARES_GITHUB_REPO", "")
	t.Setenv("ARES_UPSTREAM_REPO", "")
	oldRepo, oldUp, oldVersion, oldCommit := Repository, Upstream, Version, Commit
	t.Cleanup(func() { Repository, Upstream, Version, Commit = oldRepo, oldUp, oldVersion, oldCommit })
	Repository, Upstream, Version, Commit = "", "", "", ""

	first := Resolve(context.Background(), dir)
	if first.Repository != "fork-owner/ares" || first.Branch != "main" || first.Commit == "" {
		t.Fatalf("первый Resolve = %+v", first)
	}

	// Меняем сам репозиторий БЕЗ ResetCache: новый origin и новый коммит.
	rawGit(t, dir, "remote", "set-url", "origin", "https://github.com/new-owner/ares.git")
	if err := os.WriteFile(filepath.Join(dir, "next.txt"), []byte("next\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rawGit(t, dir, "add", "-A")
	rawGit(t, dir, "commit", "-m", "second")
	newHead := rawGit(t, dir, "rev-parse", "--short", "HEAD")
	if newHead == first.Commit {
		t.Fatalf("коммит не изменился: %s", newHead)
	}

	// Кэш отдаёт прежние git-данные, хотя env/buildinfo читаются на каждый вызов.
	if cached := Resolve(context.Background(), dir); cached != first {
		t.Fatalf("кэш не сработал: %+v != %+v", cached, first)
	}
	// Другой spelling того же каталога попадает в тот же ключ кэша.
	alias := dir + string(filepath.Separator) + "."
	if cached := Resolve(context.Background(), alias); cached != first {
		t.Fatalf("ключ кэша не нормализован: %+v != %+v", cached, first)
	}
	// env и buildinfo читаются заново, а не берутся из кэша git-данных.
	Repository = "cached/override"
	if got := Resolve(context.Background(), dir); got.Repository != "cached/override" {
		t.Errorf("Repository после смены buildinfo = %q, want cached/override", got.Repository)
	}
	t.Setenv("ARES_GITHUB_REPO", "env-fork/ares")
	if got := Resolve(context.Background(), dir); got.Repository != "env-fork/ares" {
		t.Errorf("Repository после смены env = %q, want env-fork/ares", got.Repository)
	}
	Repository = ""
	t.Setenv("ARES_GITHUB_REPO", "")

	// После ResetCache Resolve читает репозиторий заново: новый remote и коммит.
	ResetCache()
	fresh := Resolve(context.Background(), dir)
	if fresh.Repository != "new-owner/ares" || fresh.OriginURL != "https://github.com/new-owner/ares.git" ||
		fresh.Commit != newHead || fresh.Branch != "main" {
		t.Fatalf("Resolve после ResetCache = %+v, want repo new-owner/ares, commit %s, branch main", fresh, newHead)
	}
}

// TestHasGitDir: .git (каталог/файл worktree), bare-репозиторий (HEAD + objects)
// и обычный каталог без репозитория (в т.ч. подкаталог).
// TestResolveCanceledContextDoesNotPoisonCache: Resolve с отменённым ctx не кэширует
// пустой результат git-вызовов — последующий живой Resolve должен прочитать репозиторий.
func TestResolveCanceledContextDoesNotPoisonCache(t *testing.T) {
	dir := initRepoWithGithubRemotes(t)
	ResetCache()
	t.Cleanup(ResetCache)
	t.Setenv("ARES_GITHUB_REPO", "")
	t.Setenv("ARES_UPSTREAM_REPO", "")
	oldRepo, oldUp, oldVersion, oldCommit := Repository, Upstream, Version, Commit
	t.Cleanup(func() { Repository, Upstream, Version, Commit = oldRepo, oldUp, oldVersion, oldCommit })
	Repository, Upstream, Version, Commit = "", "", "", ""

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	_ = Resolve(canceled, dir)

	info := Resolve(context.Background(), dir)
	if info.Branch != "main" {
		t.Errorf("Branch = %q, want main (кэш отравлен отменённым ctx)", info.Branch)
	}
	if len(info.Commit) < 4 {
		t.Errorf("Commit = %q, want непустой (кэш отравлен отменённым ctx)", info.Commit)
	}
}

func TestHasGitDir(t *testing.T) {
	plain := t.TempDir()
	if hasGitDir(plain) {
		t.Fatalf("обычный каталог %s не должен считаться git-репозиторием", plain)
	}
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(repo, "sub", "dir")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if !hasGitDir(repo) || !hasGitDir(sub) {
		t.Error(".git в каталоге/родителе должен считаться git-репозиторием")
	}
	wt := t.TempDir()
	if err := os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: /somewhere\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !hasGitDir(wt) {
		t.Error(".git-файл (worktree/submodule) должен считаться git-репозиторием")
	}
	bare := t.TempDir()
	if err := os.WriteFile(filepath.Join(bare, "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(bare, "objects"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !hasGitDir(bare) {
		t.Error("bare-репозиторий (HEAD + objects) должен считаться git-каталогом")
	}
	// HEAD без objects — не bare-репозиторий.
	notBare := t.TempDir()
	if err := os.WriteFile(filepath.Join(notBare, "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if hasGitDir(notBare) {
		t.Error("HEAD без objects не должен считаться git-репозиторием")
	}
}

func TestResolveNonGitDirAndDefaults(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ARES_GITHUB_REPO", "")
	t.Setenv("ARES_UPSTREAM_REPO", "")
	oldRepo, oldUp, oldVersion, oldCommit := Repository, Upstream, Version, Commit
	t.Cleanup(func() { Repository, Upstream, Version, Commit = oldRepo, oldUp, oldVersion, oldCommit })
	Repository, Upstream, Version, Commit = "", "", "", ""

	info := Resolve(context.Background(), dir)
	if info.Repository != "" || info.Upstream != "" || info.OriginURL != "" || info.Branch != "" {
		t.Errorf("в не-git каталоге не должно быть git-данных: %+v", info)
	}
	if info.Version != "dev" {
		t.Errorf("Version без buildinfo и git = %q, want dev", info.Version)
	}
	if info.Commit != "" {
		t.Errorf("Commit = %q", info.Commit)
	}
	enLine := info.PromptLine("en")
	if !strings.Contains(enLine, "not determined") || !strings.Contains(enLine, "origin: —") {
		t.Errorf("PromptLine(en) = %s", enLine)
	}
	ruLine := info.PromptLine("ru")
	if !strings.Contains(ruLine, "АРЭС собран") || !strings.Contains(ruLine, "не определён") || !strings.Contains(ruLine, "origin: —") {
		t.Errorf("PromptLine(ru) = %s", ruLine)
	}
}
