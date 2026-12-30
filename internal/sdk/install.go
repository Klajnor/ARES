package sdk

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"ares/internal/gobin"
	"ares/internal/i18n"
	"ares/internal/security"
	"ares/internal/selfupdate"
)

const (
	// DefaultDownloadBase — базовый URL индекса загрузок Go (dl/?mode=json и архивы).
	DefaultDownloadBase = "https://go.dev/dl"
	defaultTimeout      = 5 * time.Minute
	maxIndexSize        = 4 << 20
	maxArchiveSize      = 512 << 20
)

// maxExtractSize — лимит суммарного размера распакованных файлов (переменная для тестов).
var maxExtractSize int64 = 2 << 30

// InstallOptions — параметры установки Go SDK.
type InstallOptions struct {
	// Version — версия ("1.27.5", "go1.27.5" или префикс "1.27"/"go1.27" — самый старший
	// стабильный релиз ветки); пусто = последний стабильный релиз.
	Version string
	// Dir — каталог установки (внутри появится go/bin/go); пусто = DefaultInstallDir().
	Dir string
	// RootDir — корень ARES для определения требуемой версии из go.mod (Ensure/подстановка Version).
	RootDir string
	// AddPath — добавить <dir>/go/bin в пользовательский PATH (Windows: PowerShell SetEnvironmentVariable; Unix: только инструкция).
	AddPath bool
	// BaseURL — базовый URL загрузок (default https://go.dev/dl); инъекция для тестов/зеркал.
	BaseURL string
	// HTTPClient — инъекция HTTP-клиента (тесты).
	HTTPClient *http.Client
	// Timeout — таймаут всей операции (default 5 минут).
	Timeout time.Duration
}

// InstallResult — результат установки.
type InstallResult struct {
	Version          string `json:"version"`
	Dir              string `json:"dir"`
	GoPath           string `json:"go_path"`
	AddedPath        bool   `json:"added_path"`
	PathInstruction  string `json:"path_instruction,omitempty"`
	AlreadyInstalled bool   `json:"already_installed,omitempty"`
}

type downloadFile struct {
	Filename string `json:"filename"`
	OS       string `json:"os"`
	Arch     string `json:"arch"`
	Version  string `json:"version"`
	SHA256   string `json:"sha256"`
	Kind     string `json:"kind"`
}

type downloadRelease struct {
	Version string         `json:"version"`
	Stable  bool           `json:"stable"`
	Files   []downloadFile `json:"files"`
}

// sdkErr строит локализованную ошибку; итоговый текст прогоняется через
// security.MaskURLSecrets (userinfo и query/fragment-секреты в URL из
// ARES_GO_DL_URL/%v *url.Error, а также зарегистрированные секреты не утекают).
func sdkErr(key string, args ...any) error {
	return errors.New(security.MaskURLSecrets(i18n.T(i18n.Lang(), key, args...)))
}

func (o InstallOptions) timeout() time.Duration {
	if o.Timeout > 0 {
		return o.Timeout
	}
	return defaultTimeout
}

func (o InstallOptions) client() *http.Client {
	if o.HTTPClient != nil {
		return o.HTTPClient
	}
	return &http.Client{}
}

func (o InstallOptions) baseURL() string {
	base := strings.TrimRight(strings.TrimSpace(o.BaseURL), "/")
	if base == "" {
		base = DefaultDownloadBase
	}
	return base
}

func (o InstallOptions) dir() string {
	if strings.TrimSpace(o.Dir) != "" {
		if abs, err := filepath.Abs(o.Dir); err == nil {
			return abs
		}
		return o.Dir
	}
	return DefaultInstallDir()
}

// HTTPClientFromEnv — не нужен; BaseURL из env ARES_GO_DL_URL читают CLI/тул.

func fetchIndex(ctx context.Context, opts InstallOptions) ([]downloadRelease, error) {
	url := opts.baseURL() + "/?mode=json"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, sdkErr("sdk.error.index", url, err)
	}
	resp, err := opts.client().Do(req)
	if err != nil {
		return nil, sdkErr("sdk.error.index", url, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxIndexSize))
	if err != nil {
		return nil, sdkErr("sdk.error.index", url, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, sdkErr("sdk.error.index", url, fmt.Sprintf("HTTP %d", resp.StatusCode))
	}
	var releases []downloadRelease
	if err := json.Unmarshal(data, &releases); err != nil {
		return nil, sdkErr("sdk.error.indexParse", err)
	}
	return releases, nil
}

func (r downloadRelease) fileFor(osName, arch string) *downloadFile {
	// Основной критерий — поля os/arch/kind из индекса; fallback — имя файла.
	for i := range r.Files {
		f := &r.Files[i]
		if f.Kind != "archive" {
			continue
		}
		if strings.EqualFold(f.OS, osName) && strings.EqualFold(f.Arch, arch) {
			return f
		}
	}
	ext := ".tar.gz"
	if osName == "windows" {
		ext = ".zip"
	}
	want := fmt.Sprintf("%s.%s-%s%s", r.Version, osName, arch, ext)
	for i := range r.Files {
		if strings.EqualFold(r.Files[i].Filename, want) {
			return &r.Files[i]
		}
	}
	return nil
}

// compareVersions сравнивает версии по числовым компонентам: >0 — a старше b.
func compareVersions(a, b string) int {
	an, bn := versionNumbers(a), versionNumbers(b)
	for i := 0; i < len(an) || i < len(bn); i++ {
		var av, bv int
		if i < len(an) {
			av = an[i]
		}
		if i < len(bn) {
			bv = bn[i]
		}
		if av != bv {
			if av > bv {
				return 1
			}
			return -1
		}
	}
	return 0
}

// bestPrefixRelease выбирает самый старший релиз ветки prefix ("go1.27" → go1.27.5, go1.27.4, ...)
// с архивом для os/arch; стабильные релизы предпочтительнее нестабильных.
func bestPrefixRelease(releases []downloadRelease, prefix, osName, arch string) (*downloadRelease, *downloadFile) {
	lower := strings.ToLower(prefix)
	var best *downloadRelease
	var bestFile *downloadFile
	for i := range releases {
		r := &releases[i]
		v := strings.ToLower(strings.TrimSpace(r.Version))
		if v != lower && !strings.HasPrefix(v, lower+".") {
			continue
		}
		file := r.fileFor(osName, arch)
		if file == nil {
			continue
		}
		if best == nil {
			best, bestFile = r, file
			continue
		}
		if r.Stable != best.Stable {
			if r.Stable {
				best, bestFile = r, file
			}
			continue
		}
		if compareVersions(r.Version, best.Version) > 0 {
			best, bestFile = r, file
		}
	}
	return best, bestFile
}

func selectRelease(releases []downloadRelease, wantVersion, osName, arch string) (*downloadRelease, *downloadFile, error) {
	want := strings.TrimSpace(wantVersion)
	if want != "" && !strings.HasPrefix(strings.ToLower(want), "go") {
		want = "go" + want
	}
	if want != "" {
		// точное совпадение версии
		for i := range releases {
			if releases[i].Version == want {
				file := releases[i].fileFor(osName, arch)
				if file == nil {
					return nil, nil, sdkErr("sdk.error.fileNotFound", osName, arch, releases[i].Version)
				}
				return &releases[i], file, nil
			}
		}
		// префиксная версия ("1.27" / "go1.27"): самый старший стабильный релиз этой ветки
		if rel, file := bestPrefixRelease(releases, want, osName, arch); rel != nil {
			return rel, file, nil
		}
		return nil, nil, sdkErr("sdk.error.versionNotFound", wantVersion)
	}
	// последний стабильный релиз с подходящим архивом; иначе первый подходящий
	for i := range releases {
		if !releases[i].Stable {
			continue
		}
		if file := releases[i].fileFor(osName, arch); file != nil {
			return &releases[i], file, nil
		}
	}
	for i := range releases {
		if file := releases[i].fileFor(osName, arch); file != nil {
			return &releases[i], file, nil
		}
	}
	return nil, nil, sdkErr("sdk.error.fileNotFound", osName, arch, "(any)")
}

func downloadAndVerify(ctx context.Context, opts InstallOptions, file *downloadFile) (string, error) {
	url := opts.baseURL() + "/" + file.Filename
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", sdkErr("sdk.error.download", url, err)
	}
	resp, err := opts.client().Do(req)
	if err != nil {
		return "", sdkErr("sdk.error.download", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", sdkErr("sdk.error.download", url, fmt.Sprintf("HTTP %d", resp.StatusCode))
	}
	tmp, err := os.CreateTemp("", "ares-go-*.archive")
	if err != nil {
		return "", sdkErr("sdk.error.download", url, err)
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}
	hash := sha256.New()
	limited := io.LimitReader(resp.Body, maxArchiveSize+1)
	written, err := io.Copy(io.MultiWriter(tmp, hash), limited)
	if err != nil {
		cleanup()
		return "", sdkErr("sdk.error.download", url, err)
	}
	if written > maxArchiveSize {
		cleanup()
		return "", sdkErr("sdk.error.tooBig")
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return "", sdkErr("sdk.error.download", url, err)
	}
	got := hex.EncodeToString(hash.Sum(nil))
	expected := strings.ToLower(strings.TrimSpace(file.SHA256))
	if expected == "" || got != expected {
		_ = os.Remove(tmpPath)
		return "", sdkErr("sdk.error.sha", file.Filename, expected, got)
	}
	return tmpPath, nil
}

// Install скачивает и распаковывает Go SDK по индексу загрузок, проверяя SHA256.
func Install(ctx context.Context, opts InstallOptions) (InstallResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx, cancel := context.WithTimeout(ctx, opts.timeout())
	defer cancel()

	releases, err := fetchIndex(runCtx, opts)
	if err != nil {
		return InstallResult{}, err
	}
	release, file, err := selectRelease(releases, opts.Version, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return InstallResult{}, err
	}
	archive, err := downloadAndVerify(runCtx, opts, file)
	if err != nil {
		return InstallResult{}, err
	}
	defer os.Remove(archive)

	dir := opts.dir()
	if err := extractArchive(archive, dir, file.Filename); err != nil {
		return InstallResult{}, err
	}
	goPath := BinaryPath(dir)
	if info, err := os.Stat(goPath); err != nil || info.IsDir() {
		return InstallResult{}, sdkErr("sdk.error.extract", file.Filename, "go binary not found after extraction")
	}
	result := InstallResult{
		Version: release.Version,
		Dir:     dir,
		GoPath:  goPath,
	}
	binDir := filepath.Dir(goPath)
	if opts.AddPath {
		if runtime.GOOS == "windows" {
			if err := addUserPath(runCtx, binDir); err != nil {
				// SDK уже установлен и работоспособен; сообщаем отдельно о проблеме только с PATH.
				return InstallResult{}, sdkErr("sdk.error.pathAfterInstall", goPath, binDir, err)
			}
			result.AddedPath = true
			result.PathInstruction = binDir
		} else {
			result.PathInstruction = fmt.Sprintf(`export PATH="%s:$PATH"`, binDir)
		}
	} else {
		result.PathInstruction = binDir
	}
	return result, nil
}

// Ensure: без force — если найден ПОДХОДЯЩИЙ Go (версия >= требования из go.mod корня opts.RootDir),
// возвращает его (AlreadyInstalled=true); если найден неподходящий Go или Go нет — устанавливает
// подходящую версию в opts.Dir (по умолчанию DefaultInstallDir() = ~/.ares → ~/.ares/go).
// Если opts.Version не задана, а требование из go.mod известно, ставится версия ветки требования
// (например "1.27" → самый старший стабильный go1.27.x). force=true — установка как раньше.
func Ensure(ctx context.Context, opts InstallOptions, force bool) (InstallResult, Detection, error) {
	required := RequiredVersionFor(opts.RootDir)
	if !force {
		if det := DetectFor(opts.RootDir); det.Found && det.Suitable {
			dir := filepath.Dir(filepath.Dir(filepath.Dir(det.Path)))
			return InstallResult{
				Version:          det.Version,
				Dir:              dir,
				GoPath:           det.Path,
				AlreadyInstalled: true,
				PathInstruction:  filepath.Dir(det.Path),
			}, det, nil
		}
	}
	if strings.TrimSpace(opts.Version) == "" && required != "" {
		opts.Version = required
	}
	res, err := Install(ctx, opts)
	if err != nil {
		return InstallResult{}, Detection{}, err
	}
	det := Detection{Found: true, Path: res.GoPath, Version: res.Version, Source: "installed"}
	det.fillRequirement(required)
	return res, det, nil
}

// normalizePathEntry приводит запись пути к ключу сравнения (тонкая обёртка над gobin.NormalizePathEntry).
func normalizePathEntry(entry string) string {
	return gobin.NormalizePathEntry(entry)
}

// MergePathEntries добавляет binDir в список записей PATH, если его там ещё нет.
// Сравнение — без учёта регистра и завершающих слэшей на Windows; существующие непустые записи
// сохраняются как есть (не теряются и не дублируются); added=false — запись уже была.
func MergePathEntries(existing []string, binDir string) (entries []string, added bool) {
	target := normalizePathEntry(binDir)
	entries = make([]string, 0, len(existing)+1)
	for _, entry := range existing {
		trimmed := strings.TrimSpace(entry)
		if trimmed == "" {
			continue
		}
		entries = append(entries, trimmed)
	}
	for _, entry := range entries {
		if normalizePathEntry(entry) == target {
			return entries, false
		}
	}
	return append(entries, strings.TrimSpace(binDir)), true
}

// runProcessEnv — инъекция для тестов addUserPath.
var runProcessEnv = selfupdate.RunProcessEnv

// addUserPath добавляет binDir в пользовательский PATH (Windows) через PowerShell:
// чтение текущего PATH, слияние в Go (MergePathEntries), запись только при изменении.
func addUserPath(ctx context.Context, binDir string) error {
	getScript := `[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; $v = [Environment]::GetEnvironmentVariable('Path','User'); if ($null -ne $v) { [Console]::Out.Write($v) }`
	res, err := runProcessEnv(ctx, "powershell", []string{"-NoProfile", "-NonInteractive", "-Command", getScript}, "", 60*time.Second, nil)
	if err != nil {
		detail := strings.TrimSpace(res.Stderr + res.Stdout)
		if detail == "" {
			detail = err.Error()
		}
		return sdkErr("sdk.error.path", detail)
	}
	merged, added := MergePathEntries(strings.Split(res.Stdout, ";"), binDir)
	if !added {
		return nil
	}
	setScript := `[Environment]::SetEnvironmentVariable('Path', $env:ARES_SDK_NEW_PATH, 'User')`
	setRes, err := runProcessEnv(ctx, "powershell", []string{"-NoProfile", "-NonInteractive", "-Command", setScript}, "", 60*time.Second, []string{"ARES_SDK_NEW_PATH=" + strings.Join(merged, ";")})
	if err != nil {
		detail := strings.TrimSpace(setRes.Stderr + setRes.Stdout)
		if detail == "" {
			detail = err.Error()
		}
		return sdkErr("sdk.error.path", detail)
	}
	return nil
}
