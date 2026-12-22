// Package sdk — обнаружение и установка Go SDK для самоэволюции ARES.
package sdk

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"ares/internal/selfupdate"
)

// Detection — результат поиска Go SDK.
type Detection struct {
	Found   bool   `json:"found"`
	Path    string `json:"path,omitempty"`
	Version string `json:"version,omitempty"`
	Source  string `json:"source,omitempty"`
}

func goExeName() string {
	if runtime.GOOS == "windows" {
		return "go.exe"
	}
	return "go"
}

// DefaultInstallDir — каталог установки по умолчанию (родитель каталога go/):
// %USERPROFILE%\sdk на Windows → бинарник %USERPROFILE%\sdk\go\bin\go.exe;
// ~/.ares/sdk на Unix → бинарник ~/.ares/sdk/go/bin/go.
// Env ARES_GO_SDK_DIR переопределяет этот каталог (BinaryPath(ARES_GO_SDK_DIR) = <dir>/go/bin/go(.exe));
// он же учитывается в Detect/standardCandidates.
func DefaultInstallDir() string {
	if env := strings.TrimSpace(os.Getenv("ARES_GO_SDK_DIR")); env != "" {
		if abs, err := filepath.Abs(env); err == nil {
			return abs
		}
		return env
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return filepath.Join(".ares", "sdk")
	}
	if runtime.GOOS == "windows" {
		return filepath.Join(home, "sdk")
	}
	return filepath.Join(home, ".ares", "sdk")
}

// BinaryPath возвращает путь к go(.exe) после распаковки архива в dir (архив содержит верхний каталог go/):
// <dir>/go/bin/go(.exe).
func BinaryPath(dir string) string {
	return filepath.Join(dir, "go", "bin", goExeName())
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

func standardCandidates() []string {
	candidates := []string{}
	add := func(path string) {
		if strings.TrimSpace(path) == "" {
			return
		}
		clean := filepath.Clean(path)
		key := normalizePathEntry(clean)
		for _, existing := range candidates {
			if normalizePathEntry(existing) == key {
				return
			}
		}
		candidates = append(candidates, clean)
	}
	// Каталог установки ARES (ARES_GO_SDK_DIR или %USERPROFILE%\sdk / ~/.ares/sdk):
	// BinaryPath(DefaultInstallDir()) = .../go/bin/go(.exe).
	add(BinaryPath(DefaultInstallDir()))
	if runtime.GOOS == "windows" {
		if pf := os.Getenv("ProgramFiles"); pf != "" {
			add(filepath.Join(pf, "Go", "bin", "go.exe"))
		}
		add(`C:\Program Files\Go\bin\go.exe`)
		if lad := os.Getenv("LOCALAPPDATA"); lad != "" {
			add(filepath.Join(lad, "Programs", "Go", "bin", "go.exe"))
		}
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			add(filepath.Join(home, "go", "bin", "go.exe"))
		}
		return candidates
	}
	add("/usr/local/go/bin/go")
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		add(filepath.Join(home, "go", "bin", "go"))
	}
	return candidates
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
