// Package srcfetch — скачивание исходников ARES в каталог исходников (~/.ares/src) через git clone.
// Нужен для самоэволюции: ARES может работать из собранного бинарника вне репозитория, а для
// self_write/self_checks/self_commit нужен корень репозитория ARES.
package srcfetch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"ares/internal/buildinfo"
	"ares/internal/config"
	"ares/internal/i18n"
	"ares/internal/security"
	"ares/internal/selfupdate"
)

// Статусы результата Install.
const (
	StatusInstalled      = "installed"
	StatusAlreadyPresent = "already_present"
)

// cloneTimeout — таймаут git clone (исходники ARES + история).
const cloneTimeout = 600 * time.Second

// cloneEnv — окружение git clone: GIT_TERMINAL_PROMPT=0 запрещает git спрашивать логин/пароль
// с консоли, иначе приватный или недоступный URL подвесил бы клон до таймаута.
var cloneEnv = []string{"GIT_TERMINAL_PROMPT=0"}

func srcErr(key string, args ...any) error {
	return errors.New(i18n.T(i18n.Lang(), key, args...))
}

// Info — состояние каталога исходников ARES (результат Status).
type Info struct {
	// Dir — проверенный каталог исходников.
	Dir string `json:"dir"`
	// Present — каталог существует и не пуст.
	Present bool `json:"present"`
	// IsRepo — каталог является корнем git-репозитория.
	IsRepo bool `json:"is_repo"`
	// ModuleOK — в каталоге есть go.mod с module ares (это исходники ARES).
	ModuleOK bool `json:"module_ok"`
}

// Status проверяет каталог исходников dir.
func Status(ctx context.Context, dir string) Info {
	if ctx == nil {
		ctx = context.Background()
	}
	clean := strings.TrimSpace(dir)
	if clean != "" {
		if abs, err := filepath.Abs(clean); err == nil {
			clean = abs
		}
	}
	info := Info{Dir: clean, ModuleOK: config.IsRepoDir(clean), IsRepo: selfupdate.New(clean).IsRepo(ctx)}
	if entries, err := os.ReadDir(clean); err == nil && len(entries) > 0 {
		info.Present = true
	}
	return info
}

// DistributionURL возвращает git-URL дистрибутива ARES:
//   - ARES_SRC_URL (полный git URL, file:// или локальный путь) — override;
//   - иначе buildinfo.Resolve(ctx, rootDir).Distribution (buildinfo.Repository, ARES_GITHUB_REPO, remote origin);
//   - "owner/repo" превращается в https://github.com/owner/repo.git (buildinfo.GitHubURL),
//     git URL/file:///локальный путь используется как есть.
//
// Пустое значение — ошибка с подсказкой задать ARES_GITHUB_REPO или ARES_SRC_URL.
func DistributionURL(ctx context.Context, rootDir string) (string, error) {
	if override := strings.TrimSpace(os.Getenv("ARES_SRC_URL")); override != "" {
		return override, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	info := buildinfo.Resolve(ctx, rootDir)
	dist := strings.TrimSpace(info.Distribution)
	if dist == "" {
		return "", srcErr("srcfetch.error.url")
	}
	return buildinfo.GitHubURL(dist), nil
}

// InstallOptions — параметры скачивания исходников ARES.
type InstallOptions struct {
	// Dir — каталог исходников (пусто = config.SrcDir: ARES_SRC_DIR → ~/.ares/src).
	Dir string
	// URL — git URL/локальный путь (пусто = DistributionURL(ctx, RootDir)).
	URL string
	// RootDir — корень ARES для определения URL дистрибутива, если URL не задан.
	RootDir string
	// Timeout — таймаут git clone (default 600 с).
	Timeout time.Duration
}

// Result — результат скачивания исходников.
type Result struct {
	// Status — "installed" или "already_present".
	Status string `json:"status"`
	Dir    string `json:"dir"`
	// URL — git-URL дистрибутива (userinfo замаскирован).
	URL string `json:"url,omitempty"`
}

// Install скачивает исходники ARES в каталог opts.Dir (по умолчанию ~/.ares/src) через git clone.
//
// Если каталог уже содержит исходники ARES (go.mod с module ares) — ничего не делает
// (status already_present). Непустой чужой каталог — ошибка. Клон идёт во временный каталог-сосед
// <dir>.tmp-<pid>-<nano> и переименовывается в dir только после проверки module ares: при ошибке
// удаляется только этот временный каталог, поэтому чужой/параллельно созданный dir не задевается.
// git clone запускается с GIT_TERMINAL_PROMPT=0, чтобы не ждать ввода учётных данных с консоли.
func Install(ctx context.Context, opts InstallOptions) (Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	dir := strings.TrimSpace(opts.Dir)
	if dir == "" {
		dir = config.SrcDir(config.OSEnv())
	}
	if dir != "" {
		if abs, err := filepath.Abs(dir); err == nil {
			dir = abs
		}
	}
	if strings.TrimSpace(dir) == "" {
		return Result{}, srcErr("srcfetch.error.dir")
	}
	url := strings.TrimSpace(opts.URL)
	if url == "" {
		resolved, err := DistributionURL(ctx, opts.RootDir)
		if err != nil {
			return Result{}, err
		}
		url = resolved
	}
	masked := security.MaskURL(url)
	if config.IsRepoDir(dir) {
		return Result{Status: StatusAlreadyPresent, Dir: dir, URL: masked}, nil
	}
	if info, err := os.Stat(dir); err == nil {
		if !info.IsDir() {
			return Result{}, srcErr("srcfetch.error.notDir", dir)
		}
		entries, rerr := os.ReadDir(dir)
		if rerr != nil {
			return Result{}, srcErr("srcfetch.error.dirRead", dir, rerr)
		}
		if len(entries) > 0 {
			return Result{}, srcErr("srcfetch.error.dirNotEmpty", dir)
		}
	}
	if _, err := exec.LookPath("git"); err != nil {
		return Result{}, srcErr("srcfetch.error.gitMissing")
	}
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return Result{}, srcErr("srcfetch.error.mkdir", parent, err)
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = cloneTimeout
	}
	// Клонируем во временный каталог-сосед: он точно наш, его и убираем при ошибке.
	tmpDir := fmt.Sprintf("%s.tmp-%d-%d", dir, os.Getpid(), time.Now().UnixNano())
	cleanup := func() { _ = os.RemoveAll(tmpDir) }
	res, err := selfupdate.RunProcessEnv(ctx, "git", []string{"clone", "--", url, tmpDir}, parent, timeout, cloneEnv)
	if err != nil {
		detail := strings.TrimSpace(res.Stderr)
		if detail == "" {
			detail = strings.TrimSpace(res.Stdout)
		}
		if detail == "" {
			detail = err.Error()
		}
		cleanup()
		return Result{}, srcErr("srcfetch.error.clone", masked, security.Redact(security.MaskURLs(detail)))
	}
	if !config.IsRepoDir(tmpDir) {
		cleanup()
		return Result{}, srcErr("srcfetch.error.notRepo", dir)
	}
	// dir к этому моменту либо не существует, либо пуст (проверено выше); если он всё же появился
	// и не пуст — это чужой/параллельный каталог, его не трогаем.
	if info, statErr := os.Stat(dir); statErr == nil {
		if !info.IsDir() {
			cleanup()
			return Result{}, srcErr("srcfetch.error.notDir", dir)
		}
		if removeErr := os.Remove(dir); removeErr != nil {
			cleanup()
			return Result{}, srcErr("srcfetch.error.dirNotEmpty", dir)
		}
	}
	if err := os.Rename(tmpDir, dir); err != nil {
		cleanup()
		return Result{}, srcErr("srcfetch.error.move", dir, security.Redact(err.Error()))
	}
	return Result{Status: StatusInstalled, Dir: dir, URL: masked}, nil
}
