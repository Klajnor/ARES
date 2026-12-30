// Git-синхронизация каталога знаний (vault = <dataDir>/knowledge) с удалённым
// репозиторием (обычно приватным GitHub-репозиторием по HTTPS-токену).
// Vault — обычный git-репозиторий с Obsidian-совместимыми markdown-заметками:
// .obsidian/ отслеживается, workspace/cache/trash и lock-файлы ARES — нет.
package knowledge

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"ares/internal/fsutil"
	"ares/internal/i18n"
	"ares/internal/security"
	"ares/internal/selfupdate"
)

// Env-переменные синхронизации хранилища знаний.
const (
	// EnvSyncRemote — remote: owner/repo (→ https://github.com/owner/repo.git),
	// git URL (https://, ssh://, git@github.com:owner/repo.git, file:///...) или локальный путь.
	EnvSyncRemote = "ARES_KNOWLEDGE_SYNC_REMOTE"
	// EnvSyncBranch — ветка синхронизации (по умолчанию текущая ветка vault-репозитория или main).
	EnvSyncBranch = "ARES_KNOWLEDGE_SYNC_BRANCH"
	// EnvSyncToken — токен GitHub для HTTPS (секрет: маскируется, в конфиг/логи не пишется).
	EnvSyncToken = "ARES_KNOWLEDGE_SYNC_TOKEN"
)

// defaultSyncTimeout — таймаут одной git-команды по умолчанию.
const defaultSyncTimeout = 60 * time.Second

// defaultGitignore — стандартный .gitignore нового vault-репозитория.
// .obsidian/ конфиг отслеживается, рабочее состояние Obsidian, мусор ОС и lock-каталог ARES — нет.
const defaultGitignore = ".obsidian/workspace*.json\n.obsidian/cache\n.trash/\n.DS_Store\nThumbs.db\nlocks/\n"

// Тестовые хуки синхронизации (в продакшене nil): детерминированно отменяют
// контекст в конкретной точке сценария (после stash push / перед rebase).
var (
	syncAfterStashHook   func()
	syncBeforeRebaseHook func()
)

// recoveryTimeout — таймаут восстановительных/диагностических git-вызовов
// (rebase --abort, status, stash pop), которые выполняются независимо от
// отмены пользовательского контекста.
const recoveryTimeout = 30 * time.Second

// SyncOptions — параметры синхронизации (из env или заданные явно).
type SyncOptions struct {
	Remote string
	Branch string
	Token  string
}

// SyncOptionsFromEnv читает три ключа синхронизации из окружения процесса.
func SyncOptionsFromEnv() SyncOptions {
	return SyncOptions{
		Remote: strings.TrimSpace(os.Getenv(EnvSyncRemote)),
		Branch: strings.TrimSpace(os.Getenv(EnvSyncBranch)),
		Token:  strings.TrimSpace(os.Getenv(EnvSyncToken)),
	}
}

// Syncer выполняет git-операции над каталогом знаний.
type Syncer struct {
	Dir     string
	Options SyncOptions
	// Timeout — таймаут одной git-команды (0 → 60s).
	Timeout time.Duration
	// Now — часы для сообщения коммита (nil → time.Now).
	Now func() time.Time
}

// NewSyncer создаёт синхер для каталога dir и регистрирует токен как секрет
// (чтобы Redact/маскировка никогда не выводили его в логах/ошибках).
func NewSyncer(dir string, opts SyncOptions) *Syncer {
	opts.Remote = strings.TrimSpace(opts.Remote)
	opts.Branch = strings.TrimSpace(opts.Branch)
	opts.Token = strings.TrimSpace(opts.Token)
	if opts.Token != "" {
		security.RegisterSecret(opts.Token)
	}
	return &Syncer{Dir: dir, Options: opts}
}

// SyncState — состояние хранилища и его git-репозитория (офлайн, без сети).
type SyncState struct {
	Dir        string
	Repo       bool
	Branch     string
	Remote     string // МАСКИРОВАННЫЙ (никогда не токен)
	RemoteFrom string // "env" | "origin" | ""
	TokenSet   bool
	Changes    int
	Tracking   bool
	Ahead      int
	Behind     int
}

// SyncResult — итог pull/push/sync.
type SyncResult struct {
	Branch    string
	Remote    string // МАСКИРОВАННЫЙ (никогда не токен)
	Committed bool
	Commit    string // короткий SHA
	Pulled    int
	Pushed    bool
	UpToDate  bool
}

func (s *Syncer) timeout() time.Duration {
	if s.Timeout > 0 {
		return s.Timeout
	}
	return defaultSyncTimeout
}

func (s *Syncer) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// sanitize — единая санитизация текста ошибок синкера: сначала маскируется сам токен,
// затем URL-секреты/учётные данные и зарегистрированные секреты окружения.
func (s *Syncer) sanitize(text string) string {
	if s.Options.Token != "" {
		text = security.RedactWith(text, []string{s.Options.Token})
	}
	return security.MaskURLSecrets(text)
}

// gitEnv — окружение git-команд: без интерактивных запросов и с C-локалью для стабильного stderr.
var gitEnv = []string{"GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never", "LC_ALL=C", "LANG=C"}

// git запускает git без shell в каталоге vault. При token != "" отключает credential
// helper'ы (-c credential.helper=), чтобы токен не сохранялся во внешних хранилищах.
func (s *Syncer) git(ctx context.Context, args ...string) (selfupdate.CmdResult, error) {
	if s.Options.Token != "" {
		args = append([]string{"-c", "credential.helper="}, args...)
	}
	return selfupdate.RunProcessEnv(ctx, "git", args, s.Dir, s.timeout(), gitEnv)
}

// cmdDetail — санитизированные детали неуспешной git-команды (stderr → stdout → ошибка).
func (s *Syncer) cmdDetail(res selfupdate.CmdResult, err error) string {
	detail := strings.TrimSpace(res.Stderr)
	if detail == "" {
		detail = strings.TrimSpace(res.Stdout)
	}
	if detail == "" && err != nil {
		detail = err.Error()
	}
	return fsutil.CutRunes(s.sanitize(detail), 500)
}

// gitError превращает ошибку git-команды в локализованную ошибку без секретов.
// Отмена контекста и таймаут сохраняются распознаваемыми для вызывающего.
func (s *Syncer) gitError(sub string, res selfupdate.CmdResult, err error) error {
	if err == nil {
		return nil
	}
	lang := i18n.Lang()
	if errors.Is(err, selfupdate.ErrTimeout) {
		return fmt.Errorf("%s", i18n.T(lang, "knowledge.sync.error.timeout", sub))
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return fmt.Errorf("%s", i18n.T(lang, "knowledge.sync.error.git", sub, s.cmdDetail(res, err)))
}

func noDirError() error {
	return fmt.Errorf("%s", i18n.T(i18n.Lang(), "knowledge.sync.error.noDir"))
}

func branchError(branch string) error {
	return fmt.Errorf("%s", i18n.T(i18n.Lang(), "knowledge.sync.error.branch", branch))
}

func remoteMissingError() error {
	return fmt.Errorf("%s", i18n.T(i18n.Lang(), "knowledge.sync.error.remoteMissing", EnvSyncRemote))
}

// normalizeRemote превращает "owner/repo" в https-URL GitHub; git URL и локальные
// пути возвращаются как есть (с обрезкой пробелов).
func normalizeRemote(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.Contains(raw, "://") || strings.HasPrefix(raw, "git@") ||
		strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, ".") || strings.HasPrefix(raw, "~") ||
		strings.ContainsAny(raw, "\\:") || filepath.IsAbs(raw) {
		return raw
	}
	parts := strings.Split(raw, "/")
	if len(parts) == 2 && parts[0] != "" && parts[1] != "" &&
		!strings.HasPrefix(parts[0], ".") && !strings.HasPrefix(parts[1], ".") {
		return "https://github.com/" + parts[0] + "/" + parts[1] + ".git"
	}
	return raw
}

// authURL подставляет токен GitHub в HTTPS-URL github.com (только в памяти, в .git/config
// не пишется). Для ssh, file://, локальных путей и других хостов токен игнорируется.
func (s *Syncer) authURL(raw string) string {
	if s.Options.Token == "" {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || !strings.EqualFold(u.Hostname(), "github.com") {
		return raw
	}
	u.User = url.UserPassword("x-access-token", s.Options.Token)
	return u.String()
}

// maskRemote — безопасное для показа представление remote (без учётных данных/токена).
func (s *Syncer) maskRemote(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	return s.sanitize(raw)
}

// isRepo: каталог существует и является корнем git-репозитория (не подкаталог чужого).
func (s *Syncer) isRepo(ctx context.Context) bool {
	if strings.TrimSpace(s.Dir) == "" {
		return false
	}
	fi, err := os.Stat(s.Dir)
	if err != nil || !fi.IsDir() {
		return false
	}
	res, err := s.git(ctx, "rev-parse", "--is-inside-work-tree")
	if err != nil || strings.TrimSpace(res.Stdout) != "true" {
		return false
	}
	top, err := s.git(ctx, "rev-parse", "--show-toplevel")
	if err != nil {
		return false
	}
	return fsutil.SamePath(strings.TrimSpace(top.Stdout), s.Dir)
}

// resolveRemote возвращает нормализованный remote и его источник ("env" | "origin" | "").
func (s *Syncer) resolveRemote(ctx context.Context, repo bool) (string, string) {
	if s.Options.Remote != "" {
		return normalizeRemote(s.Options.Remote), "env"
	}
	if repo {
		if res, err := s.git(ctx, "remote", "get-url", "origin"); err == nil {
			if u := strings.TrimSpace(res.Stdout); u != "" {
				return normalizeRemote(u), "origin"
			}
		}
	}
	return "", ""
}

// symbolicBranch возвращает ветку по symbolic-ref (работает и на unborn-ветке).
func (s *Syncer) symbolicBranch(ctx context.Context) (string, bool) {
	res, err := s.git(ctx, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return "", false
	}
	b := strings.TrimSpace(res.Stdout)
	if b == "" {
		return "", false
	}
	return b, true
}

func (s *Syncer) hasHead(ctx context.Context) bool {
	_, err := s.git(ctx, "rev-parse", "--verify", "--quiet", "HEAD")
	return err == nil
}

// resolveBranch определяет ветку для мутирующих операций: явная (с валидацией),
// затем текущая ветка репозитория; detached HEAD — ошибка; иначе main.
func (s *Syncer) resolveBranch(ctx context.Context, repo bool) (string, error) {
	if s.Options.Branch != "" {
		if err := selfupdate.ValidateBranchName(s.Options.Branch); err != nil {
			return "", branchError(s.Options.Branch)
		}
		return s.Options.Branch, nil
	}
	if repo {
		if b, ok := s.symbolicBranch(ctx); ok {
			return b, nil
		}
		if s.hasHead(ctx) {
			return "", fmt.Errorf("%s", i18n.T(i18n.Lang(), "knowledge.sync.error.detached", EnvSyncBranch))
		}
	}
	return "main", nil
}

// inProgress проверяет незавершённую git-операцию (rebase/merge) до мутаций.
func (s *Syncer) inProgress(ctx context.Context) error {
	for _, ref := range []string{"REBASE_HEAD", "MERGE_HEAD"} {
		if _, err := s.git(ctx, "rev-parse", "--verify", "--quiet", ref); err == nil {
			return fmt.Errorf("%s", i18n.T(i18n.Lang(), "knowledge.sync.error.inProgress", s.Dir))
		}
	}
	gitDir := filepath.Join(s.Dir, ".git")
	for _, name := range []string{"rebase-merge", "rebase-apply", "MERGE_HEAD"} {
		if _, err := os.Stat(filepath.Join(gitDir, name)); err == nil {
			return fmt.Errorf("%s", i18n.T(i18n.Lang(), "knowledge.sync.error.inProgress", s.Dir))
		}
	}
	// Незавершённый конфликт (unmerged index после stash pop): коммитить и пушить
	// маркеры конфликта нельзя — требуем ручного разрешения.
	if res, err := s.git(ctx, "ls-files", "-u"); err == nil && strings.TrimSpace(res.Stdout) != "" {
		return fmt.Errorf("%s", i18n.T(i18n.Lang(), "knowledge.sync.error.unmerged"))
	}
	return nil
}

// isLocksPath сообщает, что путь относится к служебному каталогу блокировок ARES
// (locks/): такие файлы не считаются изменениями и не коммитятся.
func isLocksPath(p string) bool {
	p = strings.Trim(strings.TrimSpace(p), "\"")
	p = strings.TrimPrefix(p, "./")
	return p == "locks" || strings.HasPrefix(p, "locks/") || strings.HasPrefix(p, "locks\\")
}

// porcelainChanges считает строки git status --porcelain, исключая пути locks/.
func (s *Syncer) porcelainChanges(ctx context.Context) (int, error) {
	res, err := s.git(ctx, "status", "--porcelain")
	if err != nil {
		return 0, s.gitError("status", res, err)
	}
	count := 0
	for _, line := range strings.Split(res.Stdout, "\n") {
		line = strings.TrimRight(line, "\r")
		if len(line) < 4 {
			continue
		}
		pathPart := line[3:]
		skip := false
		for _, p := range strings.Split(pathPart, " -> ") {
			if isLocksPath(p) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		count++
	}
	return count, nil
}

// statusBranch — ветка для Status: opts.Branch, иначе symbolic-ref, иначе main;
// detached HEAD (repo с HEAD, но без symbolic-ref) → "".
func (s *Syncer) statusBranch(ctx context.Context, repo bool) string {
	if s.Options.Branch != "" {
		return s.Options.Branch
	}
	if repo {
		if b, ok := s.symbolicBranch(ctx); ok {
			return b
		}
		if s.hasHead(ctx) {
			return ""
		}
	}
	return "main"
}

// trackingInfo возвращает ahead/behind относительно refs/remotes/origin/<branch>
// (по последнему fetch; сеть не используется).
func (s *Syncer) trackingInfo(ctx context.Context, branch string) (tracking bool, ahead, behind int) {
	if branch == "" {
		return false, 0, 0
	}
	ref := "refs/remotes/origin/" + branch
	if _, err := s.git(ctx, "rev-parse", "--verify", "--quiet", ref+"^{commit}"); err != nil {
		return false, 0, 0
	}
	if !s.hasHead(ctx) {
		res, err := s.git(ctx, "rev-list", "--count", ref)
		if err != nil {
			return true, 0, 0
		}
		n, _ := strconv.Atoi(strings.TrimSpace(res.Stdout))
		return true, 0, n
	}
	res, err := s.git(ctx, "rev-list", "--left-right", "--count", "HEAD..."+ref)
	if err != nil {
		return true, 0, 0
	}
	fields := strings.Fields(res.Stdout)
	if len(fields) < 2 {
		return true, 0, 0
	}
	a, _ := strconv.Atoi(fields[0])
	b, _ := strconv.Atoi(fields[1])
	return true, a, b
}

// Status возвращает состояние хранилища без сети и без блокировок.
func (s *Syncer) Status(ctx context.Context) (SyncState, error) {
	if strings.TrimSpace(s.Dir) == "" {
		return SyncState{}, noDirError()
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if s.Options.Branch != "" {
		if err := selfupdate.ValidateBranchName(s.Options.Branch); err != nil {
			return SyncState{}, branchError(s.Options.Branch)
		}
	}
	st := SyncState{Dir: s.Dir, TokenSet: s.Options.Token != ""}
	repo := s.isRepo(ctx)
	st.Repo = repo
	rawRemote, from := s.resolveRemote(ctx, repo)
	st.Remote = s.maskRemote(rawRemote)
	st.RemoteFrom = from
	st.Branch = s.statusBranch(ctx, repo)
	if repo {
		if changes, err := s.porcelainChanges(ctx); err == nil {
			st.Changes = changes
		}
		st.Tracking, st.Ahead, st.Behind = s.trackingInfo(ctx, st.Branch)
	}
	return st, nil
}

// lockDir — порядок захвата как у Store.Write: процессный мьютекс каталога → OS-лок каталога.
// Синхронизация атомарна относительно Store.Write (и наоборот).
func (s *Syncer) lockDir() (func(), error) {
	if strings.TrimSpace(s.Dir) == "" {
		return nil, noDirError()
	}
	if s.Options.Branch != "" {
		if err := selfupdate.ValidateBranchName(s.Options.Branch); err != nil {
			return nil, branchError(s.Options.Branch)
		}
	}
	mu := mutexForDir(s.Dir)
	mu.Lock()
	release, err := acquireDirWriteLock(s.Dir)
	if err != nil {
		mu.Unlock()
		return nil, knowledgeLockError(s.Dir, err)
	}
	return func() {
		release()
		mu.Unlock()
	}, nil
}

// ensureRepo инициализирует git-репозиторий в каталоге vault (если его ещё нет):
// git init + symbolic-ref HEAD refs/heads/<branch> (не полагаемся на init.defaultBranch).
// .gitignore создаётся отдельно в ensureGitignore (после первого fetch, чтобы не
// конфликтовать с .gitignore удалённого репозитория).
func (s *Syncer) ensureRepo(ctx context.Context, branch string) error {
	if s.isRepo(ctx) {
		return nil
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	res, err := s.git(ctx, "init", "--quiet")
	if err != nil {
		return s.gitError("init", res, err)
	}
	res, err = s.git(ctx, "symbolic-ref", "HEAD", "refs/heads/"+branch)
	if err != nil {
		return s.gitError("symbolic-ref", res, err)
	}
	return nil
}

// ensureGitignore создаёт дефолтный .gitignore, только если файла ещё нет:
// существующий (пользовательский или полученный из remote) не перезаписывается.
func (s *Syncer) ensureGitignore() error {
	gi := filepath.Join(s.Dir, ".gitignore")
	if _, statErr := os.Stat(gi); errors.Is(statErr, os.ErrNotExist) {
		if werr := fsutil.WriteFileAtomic(gi, []byte(defaultGitignore), 0o644); werr != nil {
			return werr
		}
	}
	return nil
}

// ensureLocksIgnored (best-effort) гарантирует, что locks/ не попадёт в индекс и не
// помешает git stash: если check-ignore не считает locks/knowledge.lock игнорируемым,
// дописывает "locks/" в <vault>/.git/info/exclude (без дубля, ошибки записи игнорируются).
func (s *Syncer) ensureLocksIgnored(ctx context.Context) {
	if res, err := s.git(ctx, "check-ignore", "-q", "--", "locks/knowledge.lock"); err == nil && res.ExitCode == 0 {
		return
	}
	gitDir := filepath.Join(s.Dir, ".git")
	if fi, err := os.Stat(gitDir); err != nil || !fi.IsDir() {
		return
	}
	infoDir := filepath.Join(gitDir, "info")
	if err := os.MkdirAll(infoDir, 0o755); err != nil {
		return
	}
	exclude := filepath.Join(infoDir, "exclude")
	content := ""
	if data, err := os.ReadFile(exclude); err == nil {
		content = string(data)
	}
	for _, line := range strings.Split(content, "\n") {
		if strings.TrimSpace(line) == "locks/" {
			return
		}
	}
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	content += "locks/\n"
	_ = fsutil.WriteFileAtomic(exclude, []byte(content), 0o644)
}

// gitConfigSet сообщает, задано ли значение git config (локально/глобально).
func (s *Syncer) gitConfigSet(ctx context.Context, key string) bool {
	res, err := s.git(ctx, "config", "--get", key)
	return err == nil && strings.TrimSpace(res.Stdout) != ""
}

// identityArgs возвращает -c user.name/user.email для фолбэка идентичности, если
// она не задана в git config (передаются перед подкомандой).
func (s *Syncer) identityArgs(ctx context.Context) []string {
	var out []string
	if !s.gitConfigSet(ctx, "user.name") {
		out = append(out, "-c", "user.name=ARES")
	}
	if !s.gitConfigSet(ctx, "user.email") {
		out = append(out, "-c", "user.email=ares@localhost")
	}
	return out
}

// commitLocal коммитит локальные изменения (если есть), исключая locks/.
// Идентичность по умолчанию: -c user.name=ARES / -c user.email=ares@localhost,
// если в git config она не задана.
func (s *Syncer) commitLocal(ctx context.Context) (committed bool, sha string, err error) {
	changes, err := s.porcelainChanges(ctx)
	if err != nil {
		return false, "", err
	}
	if changes == 0 {
		return false, "", nil
	}
	var idArgs []string
	idArgs = append(idArgs, s.identityArgs(ctx)...)
	// locks/ исключён через .gitignore/info/exclude (ensureLocksIgnored); дополнительная
	// страховка — снять locks/ с индекса после add (не удаляя файлы с диска).
	addArgs := append(append([]string{}, idArgs...), "add", "-A", "--", ".")
	if res, gerr := s.git(ctx, addArgs...); gerr != nil {
		return false, "", s.gitError("add", res, gerr)
	}
	_, _ = s.git(ctx, "reset", "--quiet", "--", "locks")
	msg := "knowledge: sync " + s.now().UTC().Format(time.RFC3339)
	commitArgs := append(append([]string{}, idArgs...), "commit", "-m", msg)
	if res, gerr := s.git(ctx, commitArgs...); gerr != nil {
		return false, "", s.gitError("commit", res, gerr)
	}
	shaRes, shaErr := s.git(ctx, "rev-parse", "--short", "HEAD")
	if shaErr == nil {
		sha = strings.TrimSpace(shaRes.Stdout)
	}
	return true, sha, nil
}

// dropFetchHead (best-effort) удаляет .git/FETCH_HEAD после fetch с токен-URL:
// FETCH_HEAD хранит URL с токеном, а мы его не используем (fetch идёт явным refspec).
func (s *Syncer) dropFetchHead() {
	if s.Options.Token == "" {
		return
	}
	_ = os.Remove(filepath.Join(s.Dir, ".git", "FETCH_HEAD"))
}

// fetchAndRebase — общий помощник Pull/Push/Sync: ls-remote → fetch → rebase на
// refs/remotes/origin/<branch>. Возвращает число полученных коммитов.
// Никаких reset --hard / clean / force: при конфликте rebase отменяется (abort),
// локальные коммиты и файлы сохраняются.
func (s *Syncer) fetchAndRebase(ctx context.Context, url, branch string) (int, error) {
	lang := i18n.Lang()
	res, err := s.git(ctx, "ls-remote", "--heads", url, "refs/heads/"+branch)
	if err != nil {
		return 0, s.gitError("ls-remote", res, err)
	}
	if strings.TrimSpace(res.Stdout) == "" {
		// Удалённой ветки ещё нет — получать нечего.
		return 0, nil
	}
	res, err = s.git(ctx, "fetch", "--no-tags", url, "+refs/heads/"+branch+":refs/remotes/origin/"+branch)
	s.dropFetchHead()
	if err != nil {
		return 0, s.gitError("fetch", res, err)
	}
	trackingRef := "refs/remotes/origin/" + branch
	if !s.hasHead(ctx) {
		// Локального HEAD ещё нет (свежий репозиторий): переключаемся на ветку remote.
		if res, err := s.git(ctx, "checkout", "-B", branch, trackingRef); err != nil {
			return 0, s.gitError("checkout", res, err)
		}
		cntRes, cerr := s.git(ctx, "rev-list", "--count", trackingRef)
		if cerr != nil {
			return 0, nil
		}
		n, _ := strconv.Atoi(strings.TrimSpace(cntRes.Stdout))
		return n, nil
	}
	res, err = s.git(ctx, "rev-list", "--left-right", "--count", "HEAD..."+trackingRef)
	if err != nil {
		return 0, s.gitError("rev-list", res, err)
	}
	fields := strings.Fields(res.Stdout)
	if len(fields) < 2 {
		return 0, nil
	}
	behind, _ := strconv.Atoi(fields[1])
	if behind == 0 {
		return 0, nil
	}
	rebaseArgs := append(s.identityArgs(ctx), "rebase", trackingRef)
	if syncBeforeRebaseHook != nil {
		syncBeforeRebaseHook()
	}
	rebaseRes, rebaseErr := s.git(ctx, rebaseArgs...)
	if rebaseErr != nil {
		detail := s.cmdDetail(rebaseRes, rebaseErr)
		// Восстановление и диагностика — отдельным контекстом: даже если
		// пользовательский ctx уже отменён, rebase должен быть прерван, иначе
		// репозиторий останется в состоянии rebase-merge / unmerged index.
		rctx, rcancel := context.WithTimeout(context.WithoutCancel(ctx), recoveryTimeout)
		_, _ = s.git(rctx, "rebase", "--abort")
		// После abort дерево должно вернуться к исходному состоянию; если что-то осталось — сообщим.
		if st, serr := s.git(rctx, "status", "--porcelain"); serr == nil {
			if dirty := strings.TrimSpace(st.Stdout); dirty != "" {
				detail += "; " + fsutil.CutRunes(s.sanitize(dirty), 300)
			}
		}
		rcancel()
		if errors.Is(rebaseErr, context.Canceled) || errors.Is(rebaseErr, context.DeadlineExceeded) {
			return 0, rebaseErr
		}
		msg := i18n.T(lang, "knowledge.sync.error.conflict")
		return 0, fmt.Errorf("%s\n%s", msg, i18n.T(lang, "knowledge.sync.error.detail", detail))
	}
	return behind, nil
}

// stashRef возвращает SHA текущего stash (или "").
func (s *Syncer) stashRef(ctx context.Context) string {
	res, err := s.git(ctx, "rev-parse", "--verify", "--quiet", "refs/stash")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(res.Stdout)
}

// pullLocked — Pull под уже взятой блокировкой каталога.
func (s *Syncer) pullLocked(ctx context.Context) (SyncResult, error) {
	lang := i18n.Lang()
	repo := s.isRepo(ctx)
	if !repo {
		return SyncResult{}, fmt.Errorf("%s", i18n.T(lang, "knowledge.sync.error.notRepo", s.Dir))
	}
	if err := s.inProgress(ctx); err != nil {
		return SyncResult{}, err
	}
	branch, err := s.resolveBranch(ctx, true)
	if err != nil {
		return SyncResult{}, err
	}
	rawRemote, _ := s.resolveRemote(ctx, true)
	if rawRemote == "" {
		return SyncResult{}, remoteMissingError()
	}
	// Best-effort: locks/ не должен попадать в stash (если .gitignore/info/exclude его не исключают).
	s.ensureLocksIgnored(ctx)
	changes, err := s.porcelainChanges(ctx)
	if err != nil {
		return SyncResult{}, err
	}
	stashed := false
	if changes > 0 {
		before := s.stashRef(ctx)
		stashArgs := append(s.identityArgs(ctx), "stash", "push", "--include-untracked", "--quiet", "-m", "ares-knowledge-autostash")
		if res, serr := s.git(ctx, stashArgs...); serr != nil {
			return SyncResult{}, fmt.Errorf("%s", i18n.T(lang, "knowledge.sync.error.stash", s.cmdDetail(res, serr)))
		}
		if syncAfterStashHook != nil {
			syncAfterStashHook()
		}
		// Проверка созданного stash — восстановительным контекстом: пользовательский
		// ctx мог быть отменён сразу после stash push, и тогда stash потерялся бы.
		rctx, rcancel := context.WithTimeout(context.WithoutCancel(ctx), recoveryTimeout)
		after := s.stashRef(rctx)
		rcancel()
		stashed = after != "" && after != before
	}
	pulled, err := s.fetchAndRebase(ctx, s.authURL(rawRemote), branch)
	if err != nil {
		if stashed {
			// Возврат stash — отдельным контекстом: при отмене операции (Esc/таймаут)
			// s.git(ctx, ...) не запустил бы процесс, и правки остались бы только в stash.
			rctx, rcancel := context.WithTimeout(context.WithoutCancel(ctx), recoveryTimeout)
			res, popErr := s.git(rctx, "stash", "pop", "--quiet")
			rcancel()
			if popErr != nil {
				msg := i18n.T(lang, "knowledge.sync.error.stashKept")
				if detail := s.cmdDetail(res, popErr); detail != "" {
					msg += "\n" + i18n.T(lang, "knowledge.sync.error.detail", detail)
				}
				err = fmt.Errorf("%w; %s", err, msg)
			}
		}
		return SyncResult{}, err
	}
	if stashed {
		if res, popErr := s.git(ctx, "stash", "pop", "--quiet"); popErr != nil {
			detail := s.cmdDetail(res, popErr)
			msg := i18n.T(lang, "knowledge.sync.error.stashConflict")
			if detail != "" {
				msg += "\n" + i18n.T(lang, "knowledge.sync.error.detail", detail)
			}
			return SyncResult{Branch: branch, Remote: s.maskRemote(rawRemote), Pulled: pulled, UpToDate: pulled == 0}, fmt.Errorf("%s", msg)
		}
	}
	return SyncResult{
		Branch:   branch,
		Remote:   s.maskRemote(rawRemote),
		Pulled:   pulled,
		UpToDate: pulled == 0,
	}, nil
}

// Pull получает изменения из удалённого репозитория (fetch + rebase, autostash локальных правок).
func (s *Syncer) Pull(ctx context.Context) (SyncResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	unlock, err := s.lockDir()
	if err != nil {
		return SyncResult{}, err
	}
	defer unlock()
	return s.pullLocked(ctx)
}

// pushLocked — общая логика Push/Sync под уже взятой блокировкой.
func (s *Syncer) pushLocked(ctx context.Context, action string) (SyncResult, error) {
	repo := s.isRepo(ctx)
	if repo {
		if err := s.inProgress(ctx); err != nil {
			return SyncResult{}, err
		}
	}
	branch, err := s.resolveBranch(ctx, repo)
	if err != nil {
		return SyncResult{}, err
	}
	rawRemote, _ := s.resolveRemote(ctx, repo)
	if rawRemote == "" {
		// Ошибка remoteMissing — до любых изменений на диске (репозиторий не создаётся).
		return SyncResult{}, remoteMissingError()
	}
	if err := s.ensureRepo(ctx, branch); err != nil {
		return SyncResult{}, err
	}
	s.ensureLocksIgnored(ctx)
	url := s.authURL(rawRemote)
	var committed bool
	var commitSHA string
	var pulled int
	if !s.hasHead(ctx) {
		// Свежий vault: сначала получаем удалённую ветку (checkout -B), чтобы не
		// коммитить дефолтный .gitignore поверх удалённого и не ловить add/add-конфликт.
		if pulled, err = s.fetchAndRebase(ctx, url, branch); err != nil {
			return SyncResult{}, err
		}
		if err = s.ensureGitignore(); err != nil {
			return SyncResult{}, err
		}
		if committed, commitSHA, err = s.commitLocal(ctx); err != nil {
			return SyncResult{}, err
		}
	} else {
		if err = s.ensureGitignore(); err != nil {
			return SyncResult{}, err
		}
		if committed, commitSHA, err = s.commitLocal(ctx); err != nil {
			return SyncResult{}, err
		}
		if pulled, err = s.fetchAndRebase(ctx, url, branch); err != nil {
			return SyncResult{}, err
		}
		if committed {
			// Rebase мог переписать локальный коммит — показываем актуальный SHA HEAD.
			if shaRes, shaErr := s.git(ctx, "rev-parse", "--short", "HEAD"); shaErr == nil {
				commitSHA = strings.TrimSpace(shaRes.Stdout)
			}
		}
	}
	res := SyncResult{
		Branch:    branch,
		Remote:    s.maskRemote(rawRemote),
		Committed: committed,
		Commit:    commitSHA,
		Pulled:    pulled,
	}
	trackingRef := "refs/remotes/origin/" + branch
	if s.hasHead(ctx) {
		localHead, herr := s.git(ctx, "rev-parse", "--verify", "--quiet", "HEAD")
		trackingHead, terr := s.git(ctx, "rev-parse", "--verify", "--quiet", trackingRef)
		localSHA := strings.TrimSpace(localHead.Stdout)
		same := herr == nil && terr == nil && localSHA == strings.TrimSpace(trackingHead.Stdout)
		if !same {
			// Push без force и без -u: только fast-forward; при отказе локальный коммит остаётся.
			if pres, perr := s.git(ctx, "push", url, "HEAD:refs/heads/"+branch); perr != nil {
				return SyncResult{}, s.gitError("push", pres, perr)
			}
			res.Pushed = true
			// Обновляем remote-tracking ссылку (в .git/config ничего не пишется), чтобы
			// Status и следующие fetch/rebase видели актуальное состояние origin/<branch>.
			if herr == nil && localSHA != "" {
				_, _ = s.git(ctx, "update-ref", trackingRef, localSHA)
			}
		}
	}
	res.UpToDate = !res.Committed && res.Pulled == 0 && !res.Pushed
	return res, nil
}

// Push коммитит локальные изменения (если есть) и отправляет их в удалённый репозиторий.
func (s *Syncer) Push(ctx context.Context) (SyncResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	unlock, err := s.lockDir()
	if err != nil {
		return SyncResult{}, err
	}
	defer unlock()
	return s.pushLocked(ctx, "push")
}

// Sync выполняет полный цикл: commit + pull --rebase + push.
func (s *Syncer) Sync(ctx context.Context) (SyncResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	unlock, err := s.lockDir()
	if err != nil {
		return SyncResult{}, err
	}
	defer unlock()
	return s.pushLocked(ctx, "sync")
}

// FormatSyncState форматирует состояние хранилища (многострочно, локализованно).
func FormatSyncState(st SyncState, lang string) string {
	lines := []string{i18n.T(lang, "knowledge.sync.status.vault", st.Dir)}
	if st.Branch == "" {
		lines = append(lines, i18n.T(lang, "knowledge.sync.status.detached"))
	} else {
		lines = append(lines, i18n.T(lang, "knowledge.sync.status.branch", st.Branch))
	}
	if st.Repo {
		lines = append(lines, i18n.T(lang, "knowledge.sync.status.repoYes"))
	} else {
		lines = append(lines, i18n.T(lang, "knowledge.sync.status.repoNo"))
	}
	if st.Remote == "" {
		lines = append(lines, i18n.T(lang, "knowledge.sync.status.remoteNone"))
	} else {
		fromKey := "knowledge.sync.status.remoteFromOrigin"
		if st.RemoteFrom == "env" {
			fromKey = "knowledge.sync.status.remoteFromEnv"
		}
		lines = append(lines, i18n.T(lang, "knowledge.sync.status.remote", st.Remote, i18n.T(lang, fromKey)))
	}
	if st.TokenSet {
		lines = append(lines, i18n.T(lang, "knowledge.sync.status.tokenSet"))
	} else {
		lines = append(lines, i18n.T(lang, "knowledge.sync.status.tokenNotSet"))
	}
	if st.Repo {
		lines = append(lines, i18n.T(lang, "knowledge.sync.status.changes", st.Changes))
		if st.Branch != "" && st.Tracking {
			lines = append(lines, i18n.T(lang, "knowledge.sync.status.tracking", st.Branch, st.Ahead, st.Behind))
		} else {
			lines = append(lines, i18n.T(lang, "knowledge.sync.status.noTracking"))
		}
	}
	return strings.Join(lines, "\n")
}

// FormatSyncResult форматирует итог pull/push/sync.
func FormatSyncResult(action string, res SyncResult, lang string) string {
	lines := make([]string, 0, 3)
	if res.Committed {
		lines = append(lines, i18n.T(lang, "knowledge.sync.result.committed", res.Commit))
	}
	if res.Pulled > 0 {
		lines = append(lines, i18n.T(lang, "knowledge.sync.result.pulled", res.Pulled))
	}
	if res.Pushed {
		lines = append(lines, i18n.T(lang, "knowledge.sync.result.pushed", res.Remote, res.Branch))
	}
	if len(lines) == 0 {
		if action == "pull" || res.UpToDate {
			lines = append(lines, i18n.T(lang, "knowledge.sync.result.upToDate", res.Branch, res.Remote))
		} else {
			lines = append(lines, i18n.T(lang, "knowledge.sync.result.nothingToPush", res.Branch, res.Remote))
		}
	}
	return strings.Join(lines, "\n")
}
