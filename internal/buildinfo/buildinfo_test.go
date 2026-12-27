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

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	ResetCache()
	return strings.TrimSpace(string(out))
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

// TestResolveCacheHit: повторный Resolve в том же каталоге не запускает git;
// env/buildinfo по-прежнему применяются на каждый вызов; ResetCache сбрасывает кэш.
func TestResolveCacheHit(t *testing.T) {
	dir := initRepoWithGithubRemotes(t)
	t.Cleanup(ResetCache)
	t.Setenv("ARES_GITHUB_REPO", "")
	t.Setenv("ARES_UPSTREAM_REPO", "")
	oldRepo, oldUp, oldVersion, oldCommit := Repository, Upstream, Version, Commit
	t.Cleanup(func() { Repository, Upstream, Version, Commit = oldRepo, oldUp, oldVersion, oldCommit })
	Repository, Upstream, Version, Commit = "", "", "1.0.0", "deadbee"

	first := Resolve(context.Background(), dir)
	second := Resolve(context.Background(), dir)
	if first != second {
		t.Fatalf("повторный Resolve отличается: %+v != %+v", first, second)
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
	// Без кэша (после ResetCache) данные снова читаются из репозитория.
	ResetCache()
	Repository, Upstream, Version, Commit = "", "", "1.0.0", "deadbee"
	t.Setenv("ARES_GITHUB_REPO", "")
	if got := Resolve(context.Background(), dir); got.Repository != "fork-owner/ares" || got.Branch != "main" {
		t.Errorf("Resolve после ResetCache = %+v", got)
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
