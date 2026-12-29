// Package buildinfo хранит происхождение сборки ARES (репозиторий, upstream, версия, коммит).
// Значения Repository/Upstream/Version/Commit можно задать на сборке:
//
//	go build -ldflags "-X ares/internal/buildinfo.Repository=owner/repo ..."
//
// Если ldflags не задавали, Repository/Upstream/Version/Commit выводятся из git (remote origin/upstream,
// describe, rev-parse); env ARES_GITHUB_REPO / ARES_UPSTREAM_REPO переопределяют репозитории.
package buildinfo

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"ares/internal/i18n"
	"ares/internal/security"
)

// Переменные задаются через -ldflags "-X ares/internal/buildinfo.<Имя>=<значение>".
var (
	// Repository — GitHub owner/repo, из какого репозитория собран бинарь.
	Repository = ""
	// Upstream — исходный дистрибутив (owner/repo), если собирали из форка.
	Upstream = ""
	// Version — версия сборки; пусто = fallback на git describe → "dev".
	Version = ""
	// Commit — короткий хеш коммита сборки.
	Commit = ""
)

var allowedPartChars = func(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '.' || r == '-'
}

func validRepoPart(part string) bool {
	if part == "" || part == "." || part == ".." || strings.Contains(part, "..") {
		return false
	}
	for _, r := range part {
		if !allowedPartChars(r) {
			return false
		}
	}
	return true
}

// NormalizeGitHubRepo приводит GitHub-адрес репозитория к виду "owner/repo".
// Понимает git@github.com:o/r.git, https://github.com/o/r(.git), ssh://git@github.com/o/r.git,
// github.com/o/r и просто owner/repo. Не-GitHub URL и локальные пути возвращают "".
func NormalizeGitHubRepo(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "git@github.com:") {
		return normalizeOwnerRepo(s[len("git@github.com:"):])
	}
	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil || !strings.EqualFold(u.Hostname(), "github.com") {
			return ""
		}
		return normalizeOwnerRepo(strings.TrimPrefix(u.Path, "/"))
	}
	if strings.HasPrefix(lower, "github.com/") {
		return normalizeOwnerRepo(s[len("github.com/"):])
	}
	if strings.Contains(s, `\`) || strings.Contains(s, ":") || strings.Count(s, "/") != 1 {
		return ""
	}
	return normalizeOwnerRepo(s)
}

func normalizeOwnerRepo(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimRight(s, "/")
	s = strings.TrimPrefix(s, "/")
	if len(s) > 4 && strings.EqualFold(s[len(s)-4:], ".git") {
		s = s[:len(s)-4]
	}
	parts := strings.Split(s, "/")
	if len(parts) != 2 || !validRepoPart(parts[0]) || !validRepoPart(parts[1]) {
		return ""
	}
	return parts[0] + "/" + parts[1]
}

// GitHubURL превращает owner/repo в https://github.com/owner/repo.git;
// не-GitHub URL/локальный путь возвращает как есть.
func GitHubURL(repo string) string {
	s := strings.TrimSpace(repo)
	if s == "" {
		return ""
	}
	if normalized := NormalizeGitHubRepo(s); normalized != "" {
		return "https://github.com/" + normalized + ".git"
	}
	return s
}

// Info — происхождение сборки и git-контекст репозитория.
type Info struct {
	Repository   string // откуда собран (buildinfo/ARES_GITHUB_REPO → origin)
	Upstream     string // исходный дистрибутив (buildinfo/ARES_UPSTREAM_REPO → remote upstream)
	Version      string
	Commit       string
	OriginURL    string // git remote get-url origin
	UpstreamURL  string // git remote get-url upstream
	Branch       string
	Distribution string // откуда собран: Repository → fallback origin
}

func gitOut(ctx context.Context, dir string, args ...string) string {
	runCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, "git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func normalizeOrRaw(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if normalized := NormalizeGitHubRepo(s); normalized != "" {
		return normalized
	}
	return s
}

func pickRepo(values ...string) string {
	for _, value := range values {
		if s := normalizeOrRaw(value); s != "" {
			return s
		}
	}
	return ""
}

// gitData — git-данные Resolve для одного rootDir (кэш на время жизни процесса).
type gitData struct {
	originURL   string
	upstreamURL string
	branch      string
	describe    string
	commit      string
}

// gitCache кэширует git-данные Resolve по rootDir: Resolve зовётся на каждом
// AgentSystem/Run, а каждый вызов — до 5 процессов git. env/buildinfo читаются
// на каждый вызов и в кэш не входят.
var gitCache sync.Map // rootDir -> gitData

// ResetCache сбрасывает кэш git-данных Resolve; нужен тестам (и коду, который
// меняет репозиторий в том же каталоге при живом процессе).
func ResetCache() {
	gitCache.Range(func(key, _ any) bool {
		gitCache.Delete(key)
		return true
	})
}

// hasGitDir ищет .git в rootDir или его родителях (так же, как git при поиске
// репозитория), а также bare-репозиторий (HEAD-файл + каталог objects).
// Без них git-команды заведомо пусты, и пять процессов git на каждый Resolve
// (в т.ч. в каталогах без репозитория) не запускаются.
func hasGitDir(dir string) bool {
	for {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return true
		}
		if info, err := os.Stat(filepath.Join(dir, "HEAD")); err == nil && !info.IsDir() {
			if obj, err := os.Stat(filepath.Join(dir, "objects")); err == nil && obj.IsDir() {
				return true
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}

// cacheKey нормализует rootDir для ключа кэша (Abs + Clean; на Windows без учёта регистра).
func cacheKey(rootDir string) string {
	key := rootDir
	if abs, err := filepath.Abs(rootDir); err == nil {
		key = abs
	}
	key = filepath.Clean(key)
	if runtime.GOOS == "windows" {
		key = strings.ToLower(key)
	}
	return key
}

func resolveGit(ctx context.Context, rootDir string) gitData {
	key := cacheKey(rootDir)
	if cached, ok := gitCache.Load(key); ok {
		return cached.(gitData)
	}
	d := gitData{}
	if !hasGitDir(key) {
		actual, _ := gitCache.LoadOrStore(key, d)
		return actual.(gitData)
	}
	d = gitData{
		originURL:   gitOut(ctx, rootDir, "remote", "get-url", "origin"),
		upstreamURL: gitOut(ctx, rootDir, "remote", "get-url", "upstream"),
		branch:      gitOut(ctx, rootDir, "rev-parse", "--abbrev-ref", "HEAD"),
		describe:    gitOut(ctx, rootDir, "describe", "--tags", "--always"),
		commit:      gitOut(ctx, rootDir, "rev-parse", "--short", "HEAD"),
	}
	if d.branch == "HEAD" {
		d.branch = ""
	}
	// Отменённый ctx обрывает git-вызовы (пустые поля): не кэшируем недостоверный
	// результат, иначе кэш процесса останется отравленным.
	if ctx.Err() != nil {
		return d
	}
	actual, _ := gitCache.LoadOrStore(key, d)
	return actual.(gitData)
}

// Resolve собирает происхождение сборки: buildinfo/env имеют приоритет, иначе — git в rootDir.
func Resolve(ctx context.Context, rootDir string) Info {
	if ctx == nil {
		ctx = context.Background()
	}
	git := resolveGit(ctx, rootDir)
	originURL := git.originURL
	upstreamURL := git.upstreamURL
	branch := git.branch

	repo := pickRepo(os.Getenv("ARES_GITHUB_REPO"), Repository, originURL)
	upstream := pickRepo(os.Getenv("ARES_UPSTREAM_REPO"), Upstream, upstreamURL)

	version := strings.TrimSpace(Version)
	if version == "" {
		version = git.describe
		if version == "" {
			version = "dev"
		}
	}
	commit := strings.TrimSpace(Commit)
	if commit == "" {
		commit = git.commit
	}

	distribution := repo
	if distribution == "" {
		distribution = strings.TrimSpace(originURL)
	}
	return Info{
		Repository:   repo,
		Upstream:     upstream,
		Version:      version,
		Commit:       commit,
		OriginURL:    originURL,
		UpstreamURL:  upstreamURL,
		Branch:       branch,
		Distribution: distribution,
	}
}

// PromptLine — строка о происхождении сборки для системного промпта агента (en/ru по ARES_LANG).
// URL маскируются от userinfo (токенов/паролей), чтобы секреты не попали в промпт.
func (i Info) PromptLine(lang string) string {
	dist := security.MaskURL(i.Distribution)
	if dist == "" {
		if i18n.Normalize(lang) == i18n.LangRU {
			dist = "не определён"
		} else {
			dist = "not determined"
		}
	}
	origin := security.MaskURL(i.OriginURL)
	if origin == "" {
		origin = "—"
	}
	upstream := security.MaskURL(i.Upstream)
	if upstream == "" {
		upstream = security.MaskURL(i.UpstreamURL)
	}
	if upstream == "" {
		upstream = "—"
	}
	branch := i.Branch
	if branch == "" {
		branch = "—"
	}
	commit := i.Commit
	if commit == "" {
		commit = "—"
	}
	if i18n.Normalize(lang) == i18n.LangRU {
		return fmt.Sprintf("АРЭС собран из GitHub-репозитория %s; origin: %s; upstream: %s; ветка: %s; версия: %s; коммит: %s.", dist, origin, upstream, branch, i.Version, commit)
	}
	return fmt.Sprintf("ARES was built from GitHub repository %s; origin: %s; upstream: %s; branch: %s; version: %s; commit: %s.", dist, origin, upstream, branch, i.Version, commit)
}
