package config

import (
	"os"
	"path/filepath"
	"strings"
)

const moduleName = "ares"

// FindRootDir находит корень репозитория ARES: поднимается от текущего каталога до go.mod
// с module ares; если не нашёл — от каталога исполняемого файла (собранный бинарь в bin/);
// если и там нет — возвращает текущий каталог (бинарь вне репозитория).
func FindRootDir() string {
	cwd, err := os.Getwd()
	if err != nil {
		cwd = "."
	}
	if root, ok := FindRootUp(cwd); ok {
		return root
	}
	if exe, err := os.Executable(); err == nil {
		if root, ok := FindRootUp(filepath.Dir(exe)); ok {
			return root
		}
	}
	if abs, err := filepath.Abs(cwd); err == nil {
		return abs
	}
	return cwd
}

// FindRootUp ищет вверх от start каталог с go.mod, в котором module ares.
func FindRootUp(start string) (string, bool) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", false
	}
	for {
		data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
		if err == nil && moduleOf(string(data)) == moduleName {
			return dir, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

func moduleOf(goMod string) string {
	for _, line := range strings.Split(strings.ReplaceAll(goMod, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(line, "module "); ok {
			fields := strings.Fields(rest)
			if len(fields) > 0 {
				return strings.Trim(fields[0], `"`)
			}
		}
	}
	return ""
}
