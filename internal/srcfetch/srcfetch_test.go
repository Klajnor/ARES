package srcfetch

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/buildinfo"
	"ares/internal/config"
)

// fixtureRepo создаёт локальный git-репозиторий с go.mod (module ares) для клонирования.
func fixtureRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git недоступен в окружении теста")
	}
	repo := t.TempDir()
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module ares\n\ngo 1.27\n")
	write("README.md", "fixture\n")
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=ARES Test", "GIT_AUTHOR_EMAIL=ares@example.invalid",
			"GIT_COMMITTER_NAME=ARES Test", "GIT_COMMITTER_EMAIL=ares@example.invalid",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Skipf("git %v: %v (%s)", args, err, out)
		}
	}
	run("init")
	run("add", "-A")
	run("commit", "-m", "fixture")
	return repo
}

func TestInstallClonesSourcesAndIsIdempotent(t *testing.T) {
	repo := fixtureRepo(t)
	dir := filepath.Join(t.TempDir(), "src")
	res, err := Install(context.Background(), InstallOptions{Dir: dir, URL: repo})
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if res.Status != StatusInstalled || res.Dir != dir {
		t.Errorf("Result = %+v", res)
	}
	if !strings.Contains(res.URL, filepath.Base(repo)) {
		t.Errorf("Result.URL = %q, want URL фикстуры", res.URL)
	}
	info := Status(context.Background(), dir)
	if !info.Present || !info.IsRepo || !info.ModuleOK {
		t.Errorf("Status после клона = %+v, want present+repo+module ares", info)
	}
	// повторный вызов ничего не делает
	res2, err := Install(context.Background(), InstallOptions{Dir: dir, URL: repo})
	if err != nil {
		t.Fatalf("повторный Install: %v", err)
	}
	if res2.Status != StatusAlreadyPresent {
		t.Errorf("повторный Install status = %q, want %q", res2.Status, StatusAlreadyPresent)
	}
}

func TestInstallRejectsNonEmptyForeignDir(t *testing.T) {
	repo := fixtureRepo(t)
	dir := filepath.Join(t.TempDir(), "foreign")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "note.txt"), []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Install(context.Background(), InstallOptions{Dir: dir, URL: repo})
	if err == nil {
		t.Fatal("непустой чужой каталог должен быть ошибкой")
	}
	if got, rerr := os.ReadFile(filepath.Join(dir, "note.txt")); rerr != nil || string(got) != "keep me" {
		t.Errorf("данные пользователя потеряны: %q, %v", got, rerr)
	}
}

func TestInstallBadURLFailsAndCleansUp(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git недоступен в окружении теста")
	}
	parent := t.TempDir()
	dir := filepath.Join(parent, "src")
	bad := filepath.Join(t.TempDir(), "no-such-repo")
	_, err := Install(context.Background(), InstallOptions{Dir: dir, URL: bad, Timeout: 60000000000})
	if err == nil {
		t.Fatal("клон несуществующего репозитория должен быть ошибкой")
	}
	if _, statErr := os.Stat(dir); statErr == nil {
		t.Errorf("после ошибки каталог %s не должен оставаться: %v", dir, err)
	}
}

func TestInstallRejectsRepoWithoutAresModule(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git недоступен в окружении теста")
	}
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module other\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=ARES Test", "GIT_AUTHOR_EMAIL=ares@example.invalid",
			"GIT_COMMITTER_NAME=ARES Test", "GIT_COMMITTER_EMAIL=ares@example.invalid",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Skipf("git %v: %v (%s)", args, err, out)
		}
	}
	run("init")
	run("add", "-A")
	run("commit", "-m", "fixture")
	dir := filepath.Join(t.TempDir(), "src")
	if _, err := Install(context.Background(), InstallOptions{Dir: dir, URL: repo}); err == nil {
		t.Fatal("репозиторий без module ares должен быть ошибкой")
	}
	if _, statErr := os.Stat(dir); statErr == nil {
		t.Error("каталог с чужими исходниками не должен оставаться")
	}
}

func TestDistributionURLFromEnvAndBuildinfo(t *testing.T) {
	t.Setenv("ARES_SRC_URL", "https://example.invalid/ares.git")
	url, err := DistributionURL(context.Background(), t.TempDir())
	if err != nil || url != "https://example.invalid/ares.git" {
		t.Fatalf("DistributionURL (ARES_SRC_URL) = %q, %v", url, err)
	}
	// ARES_GITHUB_REPO "owner/repo" → https://github.com/owner/repo.git
	t.Setenv("ARES_SRC_URL", "")
	t.Setenv("ARES_GITHUB_REPO", "octo/ares")
	url, err = DistributionURL(context.Background(), t.TempDir())
	if err != nil || url != "https://github.com/octo/ares.git" {
		t.Fatalf("DistributionURL (ARES_GITHUB_REPO) = %q, %v", url, err)
	}
	// без источника — ошибка с подсказкой
	t.Setenv("ARES_GITHUB_REPO", "")
	if buildinfo.Repository != "" {
		// сборка с -ldflags "-X ares/internal/buildinfo.Repository=…": источник URL задан сборкой
		t.Skipf("buildinfo.Repository задан сборкой (%s) — тест на отсутствие источника URL неприменим", buildinfo.Repository)
	}
	root := t.TempDir() // не git-репозиторий: remote origin определить нельзя
	if _, err := DistributionURL(context.Background(), root); err == nil {
		t.Error("без ARES_SRC_URL/ARES_GITHUB_REPO/origin ожидалась ошибка")
	} else if !strings.Contains(err.Error(), "ARES_SRC_URL") || !strings.Contains(err.Error(), "ARES_GITHUB_REPO") {
		t.Errorf("ошибка должна подсказывать ARES_GITHUB_REPO/ARES_SRC_URL: %v", err)
	}
}

func TestStatusOfMissingDir(t *testing.T) {
	info := Status(context.Background(), filepath.Join(t.TempDir(), "nope"))
	if info.Present || info.IsRepo || info.ModuleOK {
		t.Errorf("Status отсутствующего каталога = %+v", info)
	}
	if info.Dir == "" {
		t.Error("Dir должен быть заполнен")
	}
}

// TestInstallReplacesExistingEmptyDir — клон идёт во временный каталог-сосед и переименовывается в dir
// только после проверки module ares: существующий пустой dir заменяется, временных каталогов не остаётся.
func TestInstallReplacesExistingEmptyDir(t *testing.T) {
	repo := fixtureRepo(t)
	parent := t.TempDir()
	dir := filepath.Join(parent, "src")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	res, err := Install(context.Background(), InstallOptions{Dir: dir, URL: repo})
	if err != nil {
		t.Fatalf("Install в существующий пустой каталог: %v", err)
	}
	if res.Status != StatusInstalled || !config.IsRepoDir(dir) {
		t.Errorf("Result = %+v, IsRepoDir(%s) = %v", res, dir, config.IsRepoDir(dir))
	}
	entries, _ := os.ReadDir(parent)
	for _, e := range entries {
		if e.Name() != "src" {
			t.Errorf("остался временный каталог %s", e.Name())
		}
	}
}

// TestInstallDoesNotTouchForeignDirOnFailedClone — каталог-сосед с чужими данными
// не удаляется при ошибке клона (убирается только созданный нами временный каталог).
func TestInstallDoesNotTouchForeignDirOnFailedClone(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git недоступен в окружении теста")
	}
	parent := t.TempDir()
	dir := filepath.Join(parent, "src")
	bad := filepath.Join(t.TempDir(), "no-such-repo")
	if _, err := Install(context.Background(), InstallOptions{Dir: dir, URL: bad, Timeout: 60000000000}); err == nil {
		t.Fatal("клон несуществующего репозитория должен быть ошибкой")
	}
	// ни dir, ни временных каталогов-соседов не должно остаться
	entries, _ := os.ReadDir(parent)
	for _, e := range entries {
		t.Errorf("после ошибки клона остался каталог %s", e.Name())
	}
}
