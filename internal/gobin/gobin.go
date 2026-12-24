// Package gobin — единый поиск бинарника go: PATH, GOROOT и стандартные каталоги установки SDK.
// Листовой пакет (только stdlib), чтобы им могли пользоваться sdk, selfupdate, trial и builtin
// без циклических импортов.
package gobin

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// ExeName — имя бинарника go для текущей ОС: "go.exe" на Windows, "go" иначе.
func ExeName() string {
	if runtime.GOOS == "windows" {
		return "go.exe"
	}
	return "go"
}

// InstallDir — каталог установки по умолчанию (родитель каталога go/), одинаковый на всех ОС:
//   - ARES_GO_SDK_DIR (если задан; приводится к абсолютному пути) — «родитель go/»;
//   - ARES_HOME (если задан; приводится к абсолютному пути) — каталог настроек;
//   - <домашний каталог>/.ares → бинарник ~/.ares/go/bin/go(.exe);
//   - при отсутствии домашнего каталога — .ares (бинарник .ares/go/bin/go(.exe)).
//
// Старые расположения (%USERPROFILE%\sdk\go\bin\go.exe на Windows, ~/.ares/sdk/go/bin/go)
// по-прежнему обнаруживаются в Candidates(), но по умолчанию SDK ставится в ~/.ares/go.
func InstallDir() string {
	if env := strings.TrimSpace(os.Getenv("ARES_GO_SDK_DIR")); env != "" {
		if abs, err := filepath.Abs(env); err == nil {
			return abs
		}
		return env
	}
	if env := strings.TrimSpace(os.Getenv("ARES_HOME")); env != "" {
		if abs, err := filepath.Abs(env); err == nil {
			return abs
		}
		return env
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ".ares"
	}
	return filepath.Join(home, ".ares")
}

// BinaryIn возвращает путь к go(.exe) внутри каталога установки dir (архив содержит верхний каталог go/):
// <dir>/go/bin/go(.exe). Для InstallDir() это ~/.ares/go/bin/go(.exe).
func BinaryIn(dir string) string {
	return filepath.Join(dir, "go", "bin", ExeName())
}

// NormalizePathEntry приводит запись пути к ключу сравнения: обрезает пробелы и завершающие слэши,
// на Windows — нижний регистр (сравнение путей без учёта регистра).
func NormalizePathEntry(entry string) string {
	e := strings.TrimSpace(entry)
	e = strings.TrimRight(e, `\/`)
	if runtime.GOOS == "windows" {
		e = strings.ToLower(e)
	}
	return e
}

// Candidates — стандартные места установки go (без дублей).
// Первым всегда идёт BinaryIn(InstallDir()) — каталог установки ARES (ARES_GO_SDK_DIR, ARES_HOME
// или ~/.ares), затем прежние (legacy) места установки ARES и общесистемные места.
func Candidates() []string {
	candidates := make([]string, 0, 10)
	seen := make(map[string]bool, 10)
	add := func(path string) {
		if strings.TrimSpace(path) == "" {
			return
		}
		clean := filepath.Clean(path)
		key := NormalizePathEntry(clean)
		if seen[key] {
			return
		}
		seen[key] = true
		candidates = append(candidates, clean)
	}
	add(BinaryIn(InstallDir()))
	home, homeErr := os.UserHomeDir()
	if runtime.GOOS == "windows" {
		// legacy-расположение ARES до перехода на ~/.ares/go
		if homeErr == nil && home != "" {
			add(filepath.Join(home, "sdk", "go", "bin", "go.exe"))
		}
		if pf := os.Getenv("ProgramFiles"); pf != "" {
			add(filepath.Join(pf, "Go", "bin", "go.exe"))
		}
		add(`C:\Program Files\Go\bin\go.exe`)
		if lad := os.Getenv("LOCALAPPDATA"); lad != "" {
			add(filepath.Join(lad, "Programs", "Go", "bin", "go.exe"))
		}
		if homeErr == nil && home != "" {
			add(filepath.Join(home, "go", "bin", "go.exe"))
			add(filepath.Join(home, ".ares", "sdk", "go", "bin", "go.exe"))
		}
		// исторический путь установки Go
		add(`C:\Go\bin\go.exe`)
		return candidates
	}
	// legacy-расположение ARES до перехода на ~/.ares/go
	if homeErr == nil && home != "" {
		add(filepath.Join(home, ".ares", "sdk", "go", "bin", "go"))
	}
	add("/usr/local/go/bin/go")
	if homeErr == nil && home != "" {
		add(filepath.Join(home, "go", "bin", "go"))
	}
	// исторический путь пакетной установки
	add("/usr/bin/go")
	return candidates
}

// isFile сообщает, что путь существует и не является каталогом.
func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// Find ищет бинарник go: PATH → GOROOT/bin → первый существующий из Candidates().
// Пустая строка означает, что Go не найден.
func Find() string {
	for _, name := range []string{ExeName(), "go"} {
		if p, err := exec.LookPath(name); err == nil && strings.TrimSpace(p) != "" {
			return p
		}
	}
	if goroot := strings.TrimSpace(os.Getenv("GOROOT")); goroot != "" {
		for _, candidate := range []string{filepath.Join(goroot, "bin", ExeName()), filepath.Join(goroot, "bin", "go")} {
			if isFile(candidate) {
				return candidate
			}
		}
	}
	for _, candidate := range Candidates() {
		if isFile(candidate) {
			return candidate
		}
	}
	return ""
}
