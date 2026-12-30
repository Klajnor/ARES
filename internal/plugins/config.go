// Package plugins реализует систему плагинов ARES: отдельные исполняемые файлы,
// общающиеся с ARES по JSON-RPC 2.0 через stdio (построчный JSON без Content-Length).
// Инструменты плагина экспортируются как tools.Tool с именами plugin_<id>_<tool>.
package plugins

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"ares/internal/fsutil"
	"ares/internal/security"
)

// DirName — имя каталога плагинов внутри каталога настроек (<settingsDir>/plugins).
const DirName = "plugins"

// Dir возвращает каталог плагинов для settingsDir; пустой settingsDir → "".
func Dir(settingsDir string) string {
	if strings.TrimSpace(settingsDir) == "" {
		return ""
	}
	return filepath.Join(settingsDir, DirName)
}

// Manifest — содержимое <plugin dir>/plugin.json.
type Manifest struct {
	Name        string            `json:"name,omitempty"`
	Description string            `json:"description,omitempty"`
	Version     string            `json:"version,omitempty"`
	Command     string            `json:"command"`
	Args        []string          `json:"args,omitempty"`
	Env         map[string]string `json:"env,omitempty"`
	TimeoutMS   int               `json:"timeout_ms,omitempty"`
	Enabled     *bool             `json:"enabled,omitempty"`
}

const (
	// DefaultTimeoutMS — таймаут tools/call по умолчанию (60 секунд).
	DefaultTimeoutMS = 60000
	// MinTimeoutMS — минимальный таймаут tools/call.
	MinTimeoutMS = 1000
	// MaxTimeoutMS — максимальный таймаут tools/call.
	MaxTimeoutMS = 600000
	// MaxToolsPerPlugin — предел числа инструментов одного плагина.
	MaxToolsPerPlugin = 100
	// MaxPromptRunes — предел длины фрагмента промпта плагина (в рунах).
	MaxPromptRunes = 4000
)

var validPluginID = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// discovered — проверенный плагин, готовый к запуску.
type discovered struct {
	ID        string
	Dir       string
	ExePath   string
	Manifest  Manifest
	TimeoutMS int
}

// isLink — symlink или Windows junction (как в internal/skills): Lstat не всегда
// выставляет ModeSymlink для junction, а os.Readlink его читает.
func isLink(path string) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return true
	}
	if _, err := os.Readlink(path); err == nil {
		return true
	}
	return false
}

// isSecretEnvKey — ключи env из манифеста, значения которых регистрируются для Redact.
func isSecretEnvKey(key string) bool {
	upper := strings.ToUpper(key)
	for _, marker := range []string{"API_KEY", "TOKEN", "SECRET", "PASSWORD"} {
		if strings.Contains(upper, marker) {
			return true
		}
	}
	return false
}

func normalizeTimeoutMS(ms int) int {
	switch {
	case ms <= 0:
		return DefaultTimeoutMS
	case ms < MinTimeoutMS:
		return MinTimeoutMS
	case ms > MaxTimeoutMS:
		return MaxTimeoutMS
	default:
		return ms
	}
}

// warnf собирает предупреждение обнаружения (redacted, ≤200 рун).
func warnf(format string, args ...any) string {
	return fsutil.CutRunes(security.Redact(fmt.Sprintf(format, args...)), 200)
}

// hasDrivePrefix — команда начинается с буквы диска Windows ("C:...").
func hasDrivePrefix(command string) bool {
	if len(command) < 2 {
		return false
	}
	c := command[0]
	return ((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')) && command[1] == ':'
}

// resolveCommand проверяет, что command — относительный путь внутри каталога плагина
// (абсолютные пути и выход через .. запрещены). Возвращает абсолютный путь к exe.
func resolveCommand(pluginDir, command string) (string, bool) {
	command = strings.TrimSpace(command)
	if command == "" {
		return "", false
	}
	if filepath.IsAbs(command) || strings.HasPrefix(command, "/") || strings.HasPrefix(command, "\\") || hasDrivePrefix(command) {
		return "", false
	}
	rel := filepath.Clean(filepath.FromSlash(command))
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) || filepath.VolumeName(rel) != "" {
		return "", false
	}
	exe := filepath.Join(pluginDir, rel)
	if abs, err := filepath.Abs(exe); err == nil {
		exe = abs
	}
	return exe, true
}

// discover сканирует <settingsDir>/plugins и возвращает валидные плагины (в порядке id)
// и предупреждения (в порядке id). Пустой settingsDir, отсутствующий/нечитаемый каталог —
// пустой результат без предупреждений. Symlink/junction-каталоги пропускаются без
// предупреждения; enabled:false пропускается без предупреждения.
func discover(settingsDir string) ([]discovered, []string) {
	root := Dir(settingsDir)
	if root == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, nil
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	sort.Strings(names)

	var out []discovered
	var warnings []string
	for _, id := range names {
		pluginDir := filepath.Join(root, id)
		info, err := os.Lstat(pluginDir)
		if err != nil || !info.IsDir() {
			continue
		}
		if isLink(pluginDir) {
			continue
		}
		manifestPath := filepath.Join(pluginDir, "plugin.json")
		if !validPluginID.MatchString(id) {
			if _, statErr := os.Stat(manifestPath); statErr == nil {
				warnings = append(warnings, warnf("plugin %s: invalid plugin id (allowed: a-z, 0-9, _, -)", id))
			}
			continue
		}
		data, rerr := os.ReadFile(manifestPath)
		if rerr != nil {
			if errors.Is(rerr, os.ErrNotExist) {
				warnings = append(warnings, warnf("plugin %s: plugin.json not found", id))
			} else {
				warnings = append(warnings, warnf("plugin %s: invalid plugin.json: %v", id, rerr))
			}
			continue
		}
		var m Manifest
		if uerr := json.Unmarshal(data, &m); uerr != nil {
			warnings = append(warnings, warnf("plugin %s: invalid plugin.json: %v", id, uerr))
			continue
		}
		if m.Enabled != nil && !*m.Enabled {
			continue
		}
		command := strings.TrimSpace(m.Command)
		if command == "" {
			warnings = append(warnings, warnf("plugin %s: command is required", id))
			continue
		}
		exe, ok := resolveCommand(pluginDir, command)
		if !ok {
			warnings = append(warnings, warnf("plugin %s: command must be relative to the plugin directory", id))
			continue
		}
		st, serr := os.Stat(exe)
		if serr != nil || st.IsDir() {
			warnings = append(warnings, warnf("plugin %s: command not found: %s", id, command))
			continue
		}
		for k, v := range m.Env {
			if isSecretEnvKey(k) {
				security.RegisterSecret(strings.TrimSpace(v))
			}
		}
		out = append(out, discovered{
			ID:        id,
			Dir:       pluginDir,
			ExePath:   exe,
			Manifest:  m,
			TimeoutMS: normalizeTimeoutMS(m.TimeoutMS),
		})
	}
	return out, warnings
}
