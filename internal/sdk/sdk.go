// Package sdk — обнаружение и установка Go SDK для самоэволюции ARES.
package sdk

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"time"

	"ares/internal/gobin"
	"ares/internal/selfupdate"
)

// Detection — результат поиска Go SDK.
type Detection struct {
	Found   bool   `json:"found"`
	Path    string `json:"path,omitempty"`
	Version string `json:"version,omitempty"`
	Source  string `json:"source,omitempty"`
}

// goExeName — имя бинарника go для текущей ОС (тонкая обёртка над gobin.ExeName).
func goExeName() string {
	return gobin.ExeName()
}

// DefaultInstallDir — каталог установки по умолчанию (родитель каталога go/):
// %USERPROFILE%\sdk на Windows → бинарник %USERPROFILE%\sdk\go\bin\go.exe;
// ~/.ares/sdk на Unix → бинарник ~/.ares/sdk/go/bin/go.
// Env ARES_GO_SDK_DIR переопределяет этот каталог (BinaryPath(ARES_GO_SDK_DIR) = <dir>/go/bin/go(.exe));
// он же учитывается в Detect/standardCandidates.
func DefaultInstallDir() string {
	return gobin.InstallDir()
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

func versionOf(goPath string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	version, err := BinaryVersion(ctx, goPath)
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

// Detect ищет go в PATH, затем в стандартных местах установки.
func Detect() Detection {
	if path, err := exec.LookPath(goExeName()); err == nil {
		return Detection{Found: true, Path: path, Version: versionOf(path), Source: "PATH"}
	}
	for _, candidate := range standardCandidates() {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return Detection{Found: true, Path: candidate, Version: versionOf(candidate), Source: "standard"}
		}
	}
	return Detection{}
}
