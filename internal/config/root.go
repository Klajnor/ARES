package config

import (
	"os"
	"path/filepath"
	"strings"
)

const moduleName = "ares"

// SrcDir — каталог исходников ARES:
//   - ARES_SRC_DIR из env (приводится к абсолютному пути);
//   - иначе <каталог настроек>/src, т.е. ~/.ares/src (ARES_HOME учитывается через DefaultSettingsDir);
//   - если каталог настроек не определить — .ares/src.
//
// Каталог не создаётся: функция чистая.
func SrcDir(env map[string]string) string {
	if raw := strings.TrimSpace(env["ARES_SRC_DIR"]); raw != "" {
		if abs, err := filepath.Abs(raw); err == nil {
			return abs
		}
		return filepath.Clean(raw)
	}
	if settings := DefaultSettingsDir(env); strings.TrimSpace(settings) != "" {
		return filepath.Join(settings, "src")
	}
	return filepath.Join(".ares", "src")
}

// ResolveRootDir находит корень репозитория ARES:
//  1. поднимается от текущего каталога до go.mod с module ares;
//  2. поднимается от каталога исполняемого файла (собранный бинарь в bin/);
//  3. каталог исходников ARES (SrcDir: ARES_SRC_DIR → ~/.ares/src), если там репозиторий ARES;
//  4. иначе — абсолютный путь текущего каталога (бинарь вне репозитория, исходников нет).
func ResolveRootDir(env map[string]string) string {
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
	if src := SrcDir(env); strings.TrimSpace(src) != "" && IsRepoDir(src) {
		return src
	}
	if abs, err := filepath.Abs(cwd); err == nil {
		return abs
	}
	return cwd
}

// FindRootDir — ResolveRootDir с окружением процесса (ARES_HOME, ARES_SRC_DIR).
func FindRootDir() string {
	return ResolveRootDir(OSEnv())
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
