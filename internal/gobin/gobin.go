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

// InstallDir — каталог установки по умолчанию (родитель каталога go/):
//   - ARES_GO_SDK_DIR (если задан; приводится к абсолютному пути);
//   - %USERPROFILE%\sdk на Windows → бинарник %USERPROFILE%\sdk\go\bin\go.exe;
//   - ~/.ares/sdk на Unix → бинарник ~/.ares/sdk/go/bin/go;
//   - при отсутствии домашнего каталога — .ares/sdk.
func InstallDir() string {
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

// BinaryIn возвращает путь к go(.exe) внутри каталога установки dir (архив содержит верхний каталог go/):
// <dir>/go/bin/go(.exe).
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
// Первым всегда идёт BinaryIn(InstallDir()) — каталог установки ARES (ARES_GO_SDK_DIR или
// %USERPROFILE%\sdk / ~/.ares/sdk), затем общесистемные места.
func Candidates() []string {
	candidates := make([]string, 0, 8)
	seen := make(map[string]bool, 8)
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
		// исторический путь установки Go
		add(`C:\Go\bin\go.exe`)
		return candidates
	}
	add("/usr/local/go/bin/go")
	if home, err := os.UserHomeDir(); err == nil && home != "" {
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
