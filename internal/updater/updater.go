// Package updater реализует самообновление ARES из GitHub Releases:
// проверку новой версии (с кэшем), скачивание ассета и checksums.txt,
// проверку sha256 и атомарную замену бинарника.
package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"ares/internal/buildinfo"
	"ares/internal/security"
)

// validUpdateURL проверяет схему URL обновления: https, либо http только для loopback-хостов.
// В ошибке указываются только схема и хост (без пути/query).
func validUpdateURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Hostname() == "" {
		return fmt.Errorf("updater: invalid URL")
	}
	scheme := strings.ToLower(u.Scheme)
	host := u.Hostname()
	if scheme == "https" {
		return nil
	}
	if scheme == "http" {
		if strings.EqualFold(host, "localhost") {
			return nil
		}
		if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
			return nil
		}
	}
	return fmt.Errorf("updater: insecure URL (https required): %s://%s", scheme, host)
}

// DefaultAPIBase — базовый адрес GitHub API по умолчанию.
const DefaultAPIBase = "https://api.github.com"

const (
	defaultCacheTTL = 12 * time.Hour

	maxReleaseJSONSize int64 = 4 << 20
	maxChecksumsSize   int64 = 1 << 20
	maxAssetSize       int64 = 256 << 20

	checksumsAssetName = "checksums.txt"
	userAgent          = "ares"

	// maxUpdateRedirects — предел редиректов для запросов обновления.
	maxUpdateRedirects = 10
	// updateCheckTimeout — таймаут запросов метаданных (LatestRelease и т.п.).
	updateCheckTimeout = 30 * time.Second
	// updateDownloadTimeout — таймаут скачивания ассета/контрольных сумм.
	updateDownloadTimeout = 5 * time.Minute
)

// updateHTTPClient возвращает копию клиента с таймаутом по умолчанию (если у
// клиента своего нет) и CheckRedirect, который валидирует каждый редирект через
// validUpdateURL (лимит maxUpdateRedirects) и затем вызывает прежний CheckRedirect.
// Исходный клиент не мутируется; Transport переиспользуется.
func updateHTTPClient(client *http.Client, timeout time.Duration) *http.Client {
	if client == nil {
		client = http.DefaultClient
	}
	c := *client
	if c.Timeout <= 0 {
		c.Timeout = timeout
	}
	prev := c.CheckRedirect
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > maxUpdateRedirects {
			return fmt.Errorf("updater: too many redirects (max %d)", maxUpdateRedirects)
		}
		if err := validUpdateURL(req.URL.String()); err != nil {
			return err
		}
		if prev != nil {
			return prev(req, via)
		}
		return nil
	}
	return &c
}

// maskURLError маскирует URL в *url.Error (userinfo и query/fragment-секреты),
// сохраняя тип ошибки и цепочку Unwrap (errors.Is(context.Canceled/DeadlineExceeded)).
func maskURLError(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		masked := *ue
		masked.URL = security.MaskURLSecrets(masked.URL)
		return &masked
	}
	return err
}

// Update — доступное обновление для текущей платформы.
type Update struct {
	Current      string // текущая версия (как передана)
	Latest       string // тег последнего релиза (например, "v0.0.0.21")
	Repo         string // owner/repo
	AssetName    string
	AssetURL     string
	ChecksumsURL string
	Size         int64 // размер ассета из API (0, если неизвестен)
}

// Options — параметры проверки обновлений.
type Options struct {
	SettingsDir    string        // каталог кэша (<settingsDir>/update-check.json)
	CurrentVersion string        // buildinfo.Version; "" или "dev" → обновление не предлагается
	Repo           string        // owner/repo; "" → Check* возвращают nil, nil
	GOOS, GOARCH   string        // "" → runtime.GOOS / runtime.GOARCH
	APIBase        string        // "" → env ARES_UPDATE_API_URL, иначе DefaultAPIBase
	HTTPClient     *http.Client  // nil → http.DefaultClient (без общего таймаута)
	CacheTTL       time.Duration // 0 → 12h
}

// Release — последний релиз GitHub с ассетами.
type Release struct {
	Tag    string
	Assets []Asset
}

// Asset — ассет релиза.
type Asset struct {
	Name string
	URL  string
	Size int64
}

// CheckEnabled сообщает, разрешена ли проверка обновлений (ARES_UPDATE_CHECK).
// Отключена при "0", "false", "off", "no" (без учёта регистра и пробелов); по умолчанию включена.
func CheckEnabled(getenv func(string) string) bool {
	if getenv == nil {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(getenv("ARES_UPDATE_CHECK"))) {
	case "0", "false", "off", "no":
		return false
	}
	return true
}

// CurrentRepoAndVersion возвращает (owner/repo, версия) для запущенного бинарника:
// version = buildinfo.Version (может быть "" или "dev"); repo = buildinfo.Repository,
// иначе buildinfo.Resolve(ctx, rootDir).Repository.
func CurrentRepoAndVersion(ctx context.Context, rootDir string) (repo, version string) {
	version = buildinfo.Version
	repo = strings.TrimSpace(buildinfo.Repository)
	if repo == "" {
		repo = buildinfo.Resolve(ctx, rootDir).Repository
	}
	return repo, version
}

type releasePayload struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
		Size               int64  `json:"size"`
	} `json:"assets"`
}

// LatestRelease запрашивает GET <apiBase>/repos/<owner>/<repo>/releases/latest.
func LatestRelease(ctx context.Context, httpClient *http.Client, apiBase, repo string) (*Release, error) {
	repo = strings.Trim(strings.TrimSpace(repo), "/")
	if repo == "" {
		return nil, fmt.Errorf("updater: empty repository")
	}
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	httpClient = updateHTTPClient(httpClient, updateCheckTimeout)
	base := strings.TrimRight(strings.TrimSpace(apiBase), "/")
	if base == "" {
		base = DefaultAPIBase
	}
	if err := validUpdateURL(base); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/repos/"+repo+"/releases/latest", nil)
	if err != nil {
		return nil, fmt.Errorf("updater: latest release request: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("updater: latest release request: %w", maskURLError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("updater: latest release: HTTP %s", resp.Status)
	}
	body, err := readLimited(resp.Body, maxReleaseJSONSize)
	if err != nil {
		return nil, fmt.Errorf("updater: latest release response: %w", err)
	}
	var payload releasePayload
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("updater: invalid latest release JSON: %w", err)
	}
	rel := &Release{Tag: payload.TagName, Assets: make([]Asset, 0, len(payload.Assets))}
	for _, a := range payload.Assets {
		rel.Assets = append(rel.Assets, Asset{Name: a.Name, URL: a.BrowserDownloadURL, Size: a.Size})
	}
	return rel, nil
}

type resolvedOptions struct {
	settingsDir string
	current     string
	repo        string
	goos        string
	goarch      string
	apiBase     string
	client      *http.Client
	ttl         time.Duration
}

func resolveOptions(opts Options) resolvedOptions {
	r := resolvedOptions{
		settingsDir: strings.TrimSpace(opts.SettingsDir),
		current:     opts.CurrentVersion,
		repo:        strings.TrimSpace(opts.Repo),
		goos:        opts.GOOS,
		goarch:      opts.GOARCH,
		apiBase:     resolveAPIBase(opts.APIBase),
		client:      opts.HTTPClient,
		ttl:         opts.CacheTTL,
	}
	if r.goos == "" {
		r.goos = runtime.GOOS
	}
	if r.goarch == "" {
		r.goarch = runtime.GOARCH
	}
	if r.client == nil {
		r.client = http.DefaultClient
	}
	if r.ttl <= 0 {
		r.ttl = defaultCacheTTL
	}
	return r
}

func resolveAPIBase(apiBase string) string {
	if s := strings.TrimSpace(apiBase); s != "" {
		return strings.TrimRight(s, "/")
	}
	if s := strings.TrimSpace(os.Getenv("ARES_UPDATE_API_URL")); s != "" {
		return strings.TrimRight(s, "/")
	}
	return DefaultAPIBase
}

// eligible: есть репозиторий и текущая версия разбирается как версия.
func (o resolvedOptions) eligible() bool {
	if o.repo == "" || isDevVersion(o.current) {
		return false
	}
	_, ok := ParseVersion(o.current)
	return ok
}

// CheckNow выполняет сетевую проверку (кэш не читает).
// Если есть более новый релиз с ассетом текущей платформы и checksums.txt,
// сохраняет кэш и возвращает *Update; иначе nil, nil. Ошибки сети/API возвращаются
// без изменения кэша.
func CheckNow(ctx context.Context, opts Options) (*Update, error) {
	o := resolveOptions(opts)
	if !o.eligible() {
		return nil, nil
	}
	rel, err := LatestRelease(ctx, o.client, o.apiBase, o.repo)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	if rel == nil || rel.Tag == "" || !IsNewer(rel.Tag, o.current) {
		if rel != nil && rel.Tag != "" {
			// Кэшируем факт "актуально", чтобы не ходить в сеть на каждом старте.
			_ = saveCache(o.settingsDir, &cache{CheckedAt: now, Repo: o.repo, LatestTag: rel.Tag})
		}
		return nil, nil
	}
	asset, assetOK := findAsset(rel.Assets, AssetName(rel.Tag, o.goos, o.goarch))
	checksums, checksumsOK := findAsset(rel.Assets, checksumsAssetName)
	if !assetOK || !checksumsOK {
		// Кэшируем тег, чтобы не ходить в сеть на каждом старте, даже если ассета для платформы нет.
		_ = saveCache(o.settingsDir, &cache{CheckedAt: now, Repo: o.repo, LatestTag: rel.Tag})
		return nil, nil
	}
	if err := validUpdateURL(asset.URL); err != nil {
		return nil, fmt.Errorf("updater: asset URL: %w", err)
	}
	if err := validUpdateURL(checksums.URL); err != nil {
		return nil, fmt.Errorf("updater: checksums URL: %w", err)
	}
	u := &Update{
		Current:      o.current,
		Latest:       rel.Tag,
		Repo:         o.repo,
		AssetName:    asset.Name,
		AssetURL:     asset.URL,
		ChecksumsURL: checksums.URL,
		Size:         asset.Size,
	}
	_ = saveCache(o.settingsDir, &cache{
		CheckedAt:    now,
		Repo:         o.repo,
		LatestTag:    rel.Tag,
		AssetName:    u.AssetName,
		AssetURL:     u.AssetURL,
		ChecksumsURL: u.ChecksumsURL,
		Size:         u.Size,
	})
	return u, nil
}

func findAsset(assets []Asset, name string) (Asset, bool) {
	for _, a := range assets {
		if a.Name == name {
			return a, true
		}
	}
	return Asset{}, false
}

// CheckStartup — проверка обновлений на старте с учётом кэша.
// Свежий кэш того же репозитория используется без сети; отсутствующий/просроченный/
// чужой/битый кэш → CheckNow.
func CheckStartup(ctx context.Context, opts Options) (*Update, error) {
	o := resolveOptions(opts)
	if !o.eligible() {
		return nil, nil
	}
	c := loadCache(o.settingsDir)
	if isCacheFresh(c, o.repo, o.ttl, time.Now()) {
		// Пустые URL — закэшированный релиз без подходящего ассета: не предлагаем.
		if !IsNewer(c.LatestTag, o.current) || c.SkippedTag == c.LatestTag || c.AssetURL == "" || c.ChecksumsURL == "" {
			return nil, nil
		}
		return &Update{
			Current:      o.current,
			Latest:       c.LatestTag,
			Repo:         c.Repo,
			AssetName:    c.AssetName,
			AssetURL:     c.AssetURL,
			ChecksumsURL: c.ChecksumsURL,
			Size:         c.Size,
		}, nil
	}
	return CheckNow(ctx, opts)
}

// MarkSkipped запоминает, что пользователь отклонил данный тег релиза.
func MarkSkipped(settingsDir, repo, tag string) error {
	dir := strings.TrimSpace(settingsDir)
	if dir == "" {
		return nil
	}
	repo = strings.TrimSpace(repo)
	c := loadCache(dir)
	if c == nil || !strings.EqualFold(strings.TrimSpace(c.Repo), repo) {
		c = &cache{}
	}
	c.Repo = repo
	c.SkippedTag = tag
	return saveCache(dir, c)
}

// DownloadAndVerify скачивает checksums.txt (не более 1 MiB), находит строку для
// u.AssetName, скачивает ассет (не более 256 MiB) и проверяет sha256.
func DownloadAndVerify(ctx context.Context, u *Update, httpClient *http.Client) ([]byte, error) {
	if u == nil {
		return nil, fmt.Errorf("updater: nil update")
	}
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	if err := validUpdateURL(u.ChecksumsURL); err != nil {
		return nil, fmt.Errorf("updater: checksums URL: %w", err)
	}
	if err := validUpdateURL(u.AssetURL); err != nil {
		return nil, fmt.Errorf("updater: asset URL: %w", err)
	}
	checksums, err := fetchLimited(ctx, httpClient, u.ChecksumsURL, maxChecksumsSize)
	if err != nil {
		return nil, fmt.Errorf("updater: download checksums.txt: %w", err)
	}
	want, ok := parseChecksum(checksums, u.AssetName)
	if !ok {
		return nil, fmt.Errorf("updater: checksums.txt has no entry for %s", u.AssetName)
	}
	data, err := fetchLimited(ctx, httpClient, u.AssetURL, maxAssetSize)
	if err != nil {
		return nil, fmt.Errorf("updater: download %s: %w", u.AssetName, err)
	}
	got := sha256.Sum256(data)
	if !strings.EqualFold(hex.EncodeToString(got[:]), want) {
		return nil, fmt.Errorf("updater: checksum mismatch for %s", u.AssetName)
	}
	return data, nil
}

// parseChecksum ищет в checksums.txt строку "<hex>  <name>" (допускаются лишние
// пробелы, CRLF и бинарный маркер "*" перед именем) и возвращает hex для name.
func parseChecksum(data []byte, name string) (string, bool) {
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		file := strings.TrimSpace(strings.TrimPrefix(strings.Join(fields[1:], " "), "*"))
		if file == name {
			return fields[0], true
		}
	}
	return "", false
}

func fetchLimited(ctx context.Context, client *http.Client, rawURL string, max int64) ([]byte, error) {
	client = updateHTTPClient(client, updateDownloadTimeout)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("request: %w", maskURLError(err))
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request: %w", maskURLError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %s", resp.Status)
	}
	return readLimited(resp.Body, max)
}

func readLimited(r io.Reader, max int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, fmt.Errorf("response exceeds %d bytes", max)
	}
	return data, nil
}

// ReplaceFile заменяет target содержимым newBytes. Temp-файл создаётся в том же
// каталоге; на Unix замена атомарна через rename, на Windows старый файл
// переименовывается в target.old-<pid>, затем temp переименовывается в target.
func ReplaceFile(target string, newBytes []byte) error {
	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, ".ares-update-*")
	if err != nil {
		return fmt.Errorf("updater: create temp file in %s: %w", dir, err)
	}
	tmpPath := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpPath) }
	if _, err := tmp.Write(newBytes); err != nil {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("updater: write temp file: %w", err)
	}
	if err := tmp.Chmod(0755); err != nil {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("updater: chmod temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return fmt.Errorf("updater: close temp file: %w", err)
	}
	if runtime.GOOS == "windows" {
		backup := fmt.Sprintf("%s.old-%d", target, os.Getpid())
		if err := os.Rename(target, backup); err != nil && !errors.Is(err, os.ErrNotExist) {
			cleanup()
			return fmt.Errorf("updater: replace %s: move old file: %w", target, err)
		}
		if err := os.Rename(tmpPath, target); err != nil {
			_ = os.Rename(backup, target)
			cleanup()
			return fmt.Errorf("updater: replace %s: %w", target, err)
		}
		// best-effort: у запущенного exe удаление может не сработать.
		_ = os.Remove(backup)
		return nil
	}
	if err := os.Rename(tmpPath, target); err != nil {
		cleanup()
		return fmt.Errorf("updater: replace %s: %w", target, err)
	}
	return nil
}

// ReplaceExecutable заменяет запущенный бинарник (после разрешения симлинков).
func ReplaceExecutable(newBytes []byte) error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("updater: locate executable: %w", err)
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil && real != "" {
		exe = real
	}
	return ReplaceFile(exe, newBytes)
}

// CleanupOldBackups best-effort удаляет рядом с запущенным бинарником устаревшие
// temp-файлы .ares-update-* и бэкапы <exe>.old-* (кроме текущего процесса).
func CleanupOldBackups() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil && real != "" {
		exe = real
	}
	cleanupDir(filepath.Dir(exe), filepath.Base(exe), os.Getpid())
}

func cleanupDir(dir, base string, currentPid int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	backupPrefix := base + ".old-"
	currentSuffix := ".old-" + strconv.Itoa(currentPid)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		switch {
		case strings.HasPrefix(name, ".ares-update-"):
			_ = os.Remove(filepath.Join(dir, name))
		case strings.HasPrefix(name, backupPrefix):
			if strings.TrimPrefix(name, base) == currentSuffix {
				continue
			}
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
}

// Install скачивает и проверяет обновление, затем заменяет бинарник
// (replace == nil → ReplaceExecutable).
func Install(ctx context.Context, u *Update, httpClient *http.Client, replace func([]byte) error) error {
	data, err := DownloadAndVerify(ctx, u, httpClient)
	if err != nil {
		return err
	}
	if replace != nil {
		return replace(data)
	}
	return ReplaceExecutable(data)
}
