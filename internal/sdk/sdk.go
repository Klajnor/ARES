// Package sdk — обнаружение и установка Go SDK для самоэволюции ARES.
package sdk

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"ares/internal/config"
	"ares/internal/gobin"
	"ares/internal/selfupdate"
)

// Detection — результат поиска Go SDK.
type Detection struct {
	Found    bool   `json:"found"`
	Suitable bool   `json:"suitable"`
	Path     string `json:"path,omitempty"`
	Version  string `json:"version,omitempty"`
	Source   string `json:"source,omitempty"`
	// Required — требуемая версия Go из go.mod корня ARES (например "1.27"); пусто — требование неизвестно.
	Required string `json:"required,omitempty"`
}

// SDKStatus — сводка пригодности Go SDK для пересборки ARES (evolve.Check / doctor / тулы).
type SDKStatus struct {
	Found    bool   `json:"found"`
	Suitable bool   `json:"suitable"`
	Path     string `json:"path,omitempty"`
	Version  string `json:"version,omitempty"`
	Source   string `json:"source,omitempty"`
	// Required — требуемая версия Go из go.mod (например "1.27"). Пусто — требование не определено.
	Required string `json:"required,omitempty"`
	// InstallDir — родитель каталога go/ (куда распаковывается архив): по умолчанию ~/.ares.
	InstallDir string `json:"install_dir"`
	// SDKDir — GOROOT установленного/ожидаемого SDK: по умолчанию ~/.ares/go.
	SDKDir string `json:"sdk_dir"`
	// ExpectedBinary — ожидаемый бинарник go(.exe): ~/.ares/go/bin/go(.exe).
	ExpectedBinary string `json:"expected_binary"`
}

// goExeName — имя бинарника go для текущей ОС (тонкая обёртка над gobin.ExeName).
func goExeName() string {
	return gobin.ExeName()
}

// DefaultInstallDir — каталог установки по умолчанию (родитель каталога go/):
// ARES_GO_SDK_DIR → ARES_HOME → ~/.ares на всех ОС → бинарник ~/.ares/go/bin/go(.exe).
// Env ARES_GO_SDK_DIR переопределяет этот каталог (BinaryPath(ARES_GO_SDK_DIR) = <dir>/go/bin/go(.exe));
// он же учитывается в Detect/standardCandidates.
func DefaultInstallDir() string {
	return gobin.InstallDir()
}

// DefaultSDKDir — GOROOT установки по умолчанию: DefaultInstallDir()/go (~/.ares/go).
func DefaultSDKDir() string {
	return filepath.Join(DefaultInstallDir(), "go")
}

// BinaryPath возвращает путь к go(.exe) после распаковки архива в dir (архив содержит верхний каталог go/):
// <dir>/go/bin/go(.exe).
func BinaryPath(dir string) string {
	return gobin.BinaryIn(dir)
}

// BinaryVersion запускает `go version` и возвращает токен вида "go1.27.5".
func BinaryVersion(ctx context.Context, goPath string) (string, error) {
	res, err := selfupdate.RunProcess(ctx, goPath, []string{"version"}, "", 10*time.Second)
	if err != nil {
		return "", err
	}
	out := strings.TrimSpace(res.Stdout + res.Stderr)
	fields := strings.Fields(out)
	if len(fields) >= 3 && fields[0] == "go" && fields[1] == "version" {
		return fields[2], nil
	}
	if out == "" {
		return "", os.ErrNotExist
	}
	return out, nil
}

// versionOfCtx запускает `go version` с таймаутом 10 с, унаследованным от ctx (отмена хода
// прерывает процесс); ошибка/отмена → "".
func versionOfCtx(ctx context.Context, goPath string) string {
	if ctx == nil {
		ctx = context.Background()
	}
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	version, err := BinaryVersion(cctx, goPath)
	if err != nil {
		return ""
	}
	return version
}

// standardCandidates — стандартные места установки go (тонкая обёртка над gobin.Candidates):
// первым идёт каталог установки ARES — BinaryPath(DefaultInstallDir()).
func standardCandidates() []string {
	return gobin.Candidates()
}

// standardCandidatesFn — инъекция для тестов (подмена списка стандартных мест установки Go).
var standardCandidatesFn = standardCandidates

// versionOfFn — инъекция для тестов (подмена определения версии go по пути бинарника).
var versionOfFn func(context.Context, string) string = versionOfCtx

// rootDirDetect — корень ARES для Detect() (инъекция для тестов).
var rootDirDetect = config.FindRootDir

// RequiredVersion читает <rootDir>/go.mod и возвращает требуемую версию Go из директивы `go X.Y[.Z]`
// в нормализованном виде ("1.27" или "1.27.5"). "" — если go.mod нет или директивы нет.
func RequiredVersion(rootDir string) string {
	root := strings.TrimSpace(rootDir)
	if root == "" {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(line, "go "); ok {
			if v := normalizeVersion(rest); v != "" {
				return v
			}
		}
	}
	return ""
}

// RequiredVersionFor — требуемая версия Go для пересборки: из go.mod rootDir, а если там
// требования нет (АРЭС запущен бинарником вне репозитория) — из go.mod каталога
// исходников ARES (config.SrcDir: ARES_SRC_DIR → ~/.ares/src). "" — требование неизвестно.
func RequiredVersionFor(rootDir string) string {
	if v := RequiredVersion(rootDir); v != "" {
		return v
	}
	if srcDir := strings.TrimSpace(config.SrcDir(config.OSEnv())); srcDir != "" {
		return RequiredVersion(srcDir)
	}
	return ""
}

// normalizeVersion приводит версию к числовым компонентам через точку: "go1.27.5" → "1.27.5",
// "1.27rc1" → "1.27", "go1.27" → "1.27". "" — если числовых компонентов нет.
func normalizeVersion(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimSpace(strings.TrimPrefix(strings.ToLower(s), "go"))
	parts := make([]string, 0, 3)
	var cur strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			cur.WriteRune(r)
			continue
		}
		if r == '.' {
			if cur.Len() == 0 {
				break
			}
			parts = append(parts, cur.String())
			cur.Reset()
			continue
		}
		// нечисловой суффикс (rc1, beta, devel) обрывает разбор
		break
	}
	if cur.Len() > 0 {
		parts = append(parts, cur.String())
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, ".")
}

// versionNumbers — числовые компоненты версии ("go1.27.5" → [1 27 5]); nil — версия нечисловая.
func versionNumbers(raw string) []int {
	norm := normalizeVersion(raw)
	if norm == "" {
		return nil
	}
	parts := strings.Split(norm, ".")
	nums := make([]int, 0, len(parts))
	for _, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil {
			return nil
		}
		nums = append(nums, n)
	}
	return nums
}

// VersionAtLeast сообщает, что версия have не меньше требуемой want: "go1.27.5" >= "1.27".
// Пустое want — требования нет (true). Пустое/нечисловое have при непустом want — false.
// Нечисловые суффиксы (rc1, beta, devel) отбрасываются: сравнение идёт по числовым компонентам.
func VersionAtLeast(have, want string) bool {
	wantNums := versionNumbers(want)
	if len(wantNums) == 0 {
		return true
	}
	haveNums := versionNumbers(have)
	if len(haveNums) == 0 {
		return false
	}
	for i := 0; i < len(wantNums) || i < len(haveNums); i++ {
		var h, w int
		if i < len(haveNums) {
			h = haveNums[i]
		}
		if i < len(wantNums) {
			w = wantNums[i]
		}
		if h != w {
			return h > w
		}
	}
	return true
}

// Detect ищет go в PATH, затем в стандартных местах установки (первый найденный, без учёта
// требуемой версии). Suitable/Required заполняются по go.mod корня ARES (config.FindRootDir).
// Для новой логики пересборки используйте DetectFor(rootDir).
func Detect() Detection {
	det := detectFirstCtx(context.Background())
	det.fillRequirement(RequiredVersionFor(rootDirDetect()))
	return det
}

// DetectFor ищет Go SDK с учётом требования из <rootDir>/go.mod: сначала PATH, затем стандартные
// места установки; выбирается ПЕРВЫЙ ПОДХОДЯЩИЙ (версия >= требуемой). Если подходящего нет,
// но какой-то Go найден — возвращается он с Suitable=false; если Go нет вовсе — Found=false.
func DetectFor(rootDir string) Detection {
	return detectForCtx(context.Background(), rootDir)
}

// detectForCtx — DetectFor с контекстом (отмена прерывает запуск `go version`).
func detectForCtx(ctx context.Context, rootDir string) Detection {
	if ctx == nil {
		ctx = context.Background()
	}
	required := RequiredVersionFor(rootDir)
	var first Detection
	consider := func(det Detection) (Detection, bool) {
		det.fillRequirement(required)
		if !det.Found {
			return Detection{}, false
		}
		if !first.Found {
			first = det
		}
		return det, det.Suitable
	}
	if path, err := exec.LookPath(goExeName()); err == nil && strings.TrimSpace(path) != "" {
		if det, ok := consider(Detection{Found: true, Path: path, Version: versionOfFn(ctx, path), Source: "PATH"}); ok {
			return det
		}
	}
	for _, candidate := range standardCandidatesFn() {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			if det, ok := consider(Detection{Found: true, Path: candidate, Version: versionOfFn(ctx, candidate), Source: "standard"}); ok {
				return det
			}
		}
	}
	if first.Found {
		return first
	}
	empty := Detection{}
	empty.fillRequirement(required)
	return empty
}

// detectFirstCtx — первый найденный Go (PATH → стандартные места), без учёта версии.
func detectFirstCtx(ctx context.Context) Detection {
	if ctx == nil {
		ctx = context.Background()
	}
	if path, err := exec.LookPath(goExeName()); err == nil && strings.TrimSpace(path) != "" {
		return Detection{Found: true, Path: path, Version: versionOfFn(ctx, path), Source: "PATH"}
	}
	for _, candidate := range standardCandidatesFn() {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return Detection{Found: true, Path: candidate, Version: versionOfFn(ctx, candidate), Source: "standard"}
		}
	}
	return Detection{}
}

// fillRequirement заполняет Required/Suitable по требуемой версии.
func (d *Detection) fillRequirement(required string) {
	d.Required = required
	d.Suitable = d.Found && VersionAtLeast(d.Version, required)
}

// Status — сводка готовности Go SDK для пересборки ARES: найденный Go, требование из go.mod,
// каталог установки по умолчанию (~/.ares) и ожидаемый бинарник (~/.ares/go/bin/go(.exe)).
func Status(rootDir string) SDKStatus {
	return StatusCtx(context.Background(), rootDir)
}

// StatusCtx — Status с контекстом: отмена прерывает запуск `go version` (detect).
func StatusCtx(ctx context.Context, rootDir string) SDKStatus {
	det := detectForCtx(ctx, rootDir)
	installDir := DefaultInstallDir()
	return SDKStatus{
		Found:          det.Found,
		Suitable:       det.Suitable,
		Path:           det.Path,
		Version:        det.Version,
		Source:         det.Source,
		Required:       det.Required,
		InstallDir:     installDir,
		SDKDir:         filepath.Join(installDir, "go"),
		ExpectedBinary: BinaryPath(installDir),
	}
}
