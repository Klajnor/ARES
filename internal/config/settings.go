package config

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// SettingsDirName — имя каталога настроек пользователя (~/.ares).
const SettingsDirName = ".ares"

// SettingsDBName — имя SQLite-файла настроек в каталоге настроек.
const SettingsDBName = "ares.db"

// SettingsDBPath возвращает путь к SQLite-базе настроек в settingsDir.
func SettingsDBPath(settingsDir string) string {
	return filepath.Join(settingsDir, SettingsDBName)
}

// legacySettings — элементы старых настроек, которые лежали в корне репозитория ARES.
// Порядок важен: .env, roles.json, data.
var legacySettings = []string{".env", "roles.json", "data"}

// DefaultSettingsDir возвращает каталог настроек пользователя: ARES_HOME из окружения
// процесса (не из .env!) → абсолютный путь; иначе <домашний каталог>/.ares.
// Функция чистая: на диск ничего не пишет. "" — если домашний каталог определить не удалось.
func DefaultSettingsDir(env map[string]string) string {
	if raw := strings.TrimSpace(env["ARES_HOME"]); raw != "" {
		if abs, err := filepath.Abs(raw); err == nil {
			return abs
		}
		return filepath.Clean(raw)
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ""
	}
	return filepath.Join(home, SettingsDirName)
}

// SettingsDir — каталог настроек с фолбэком на rootDir, если домашний каталог недоступен.
func SettingsDir(rootDir string, env map[string]string) string {
	if dir := DefaultSettingsDir(env); dir != "" {
		return dir
	}
	return rootDir
}

// IsRepoDir сообщает, что dir — корень репозитория ARES (go.mod с module ares).
func IsRepoDir(dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return false
	}
	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return false
	}
	return moduleOf(string(data)) == moduleName
}

// AdoptLegacySettings копирует старые настройки из корня репозитория ARES (rootDir)
// в каталог настроек (settingsDir): .env, roles.json, data (рекурсивно).
//
// Правила: копируются только отсутствующие в приёмнике элементы; источник не изменяется
// и не удаляется; повторный вызов ничего не делает. Возвращает имена скопированных элементов.
// Каждый элемент переносится атомарно: при ошибке в каталоге настроек не остаётся его частной
// копии, поэтому следующий запуск повторит перенос. No-op, если каталоги совпадают или rootDir
// не является репозиторием ARES.
func AdoptLegacySettings(settingsDir, rootDir string) ([]string, error) {
	if strings.TrimSpace(settingsDir) == "" || strings.TrimSpace(rootDir) == "" {
		return nil, nil
	}
	if filepath.Clean(settingsDir) == filepath.Clean(rootDir) {
		return nil, nil
	}
	if !IsRepoDir(rootDir) {
		return nil, nil
	}
	var adopted []string
	for _, name := range legacySettings {
		src := filepath.Join(rootDir, name)
		dst := filepath.Join(settingsDir, name)
		info, err := os.Stat(src)
		if err != nil {
			continue // в корне репозитория такого элемента нет
		}
		// Lstat, а не Stat: битая симлинк-ссылка в приёмнике — это тоже «уже есть»,
		// иначе перенос каждый раз падал бы на занятом пути.
		if _, err := os.Lstat(dst); err == nil {
			continue // в каталоге настроек уже есть — не перезаписываем
		}
		if err := adoptLegacyElement(src, dst, name, info.IsDir()); err != nil {
			return adopted, err
		}
		adopted = append(adopted, name)
	}
	return adopted, nil
}

// adoptLegacyElement переносит один элемент настроек атомарно: копирует его во временный путь
// рядом с dst и переименовывает в dst только после успешного копирования. При ошибке временный
// путь удаляется, поэтому частично скопированный элемент никогда не появляется в каталоге
// настроек (иначе следующий запуск счёл бы его уже перенесённым и работал бы с обрезанными
// данными). dst должен отсутствовать — это проверяет вызывающая сторона.
func adoptLegacyElement(src, dst, name string, isDir bool) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fmt.Errorf("adopt %s: %w", name, err)
	}
	staging := stagingPath(dst)
	var err error
	if isDir {
		err = copyDir(src, staging)
	} else {
		mode := os.FileMode(0o644)
		if name == ".env" {
			mode = 0o600 // .env содержит секреты
		}
		err = copyFile(src, staging, mode)
	}
	if err == nil {
		// staging лежит в том же каталоге, что и dst, поэтому Rename атомарен.
		err = os.Rename(staging, dst)
	}
	if err != nil {
		_ = os.RemoveAll(staging) // best-effort: не оставляем мусор в каталоге настроек
		return fmt.Errorf("adopt %s: %w", name, err)
	}
	return nil
}

// stagingPath — уникальный временный путь рядом с dst (в том же каталоге, чтобы os.Rename
// не выходил за пределы файловой системы).
func stagingPath(dst string) string {
	return fmt.Sprintf("%s.adopt-%d-%d.tmp", dst, os.Getpid(), time.Now().UnixNano())
}

// copyFile копирует файл src в dst с правами mode, создавая родительские каталоги.
func copyFile(src, dst string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// copyDir рекурсивно копирует каталог src в dst (файлы 0644, каталоги 0755).
func copyDir(src, dst string) error {
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		from := filepath.Join(src, entry.Name())
		to := filepath.Join(dst, entry.Name())
		if entry.IsDir() {
			if err := copyDir(from, to); err != nil {
				return err
			}
			continue
		}
		if !entry.Type().IsRegular() {
			continue // симлинки и прочее не копируем
		}
		if err := copyFile(from, to, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// SettingsResult — итог инициализации каталога настроек (ApplySettings).
type SettingsResult struct {
	// SettingsDir — каталог настроек, который нужно использовать дальше
	// (при ошибке переноса — rootDir, фолбэк по-старому).
	SettingsDir string
	// Target — каталог настроек, куда пытались перенести старые настройки.
	Target string
	// Adopted — имена перенесённых элементов (.env, roles.json, data).
	Adopted []string
	// AdoptErr — ошибка переноса старых настроек.
	AdoptErr error
	// SettingsErr — ошибка чтения/загрузки базы настроек (ares.db).
	SettingsErr error
}

// ApplySettings — единый порядок инициализации настроек для всех интерфейсов (CLI/TUI/web):
// определить каталог настроек (preferred → ARES_HOME → ~/.ares), перенести старые настройки
// из корня репозитория ARES и загрузить базу настроек (с разовым импортом legacy .env).
// ARES_HOME читается только из окружения процесса.
func ApplySettings(rootDir string, env map[string]string, preferred string) SettingsResult {
	target := strings.TrimSpace(preferred)
	if target == "" {
		target = SettingsDir(rootDir, env)
	}
	res := SettingsResult{SettingsDir: target, Target: target}
	adopted, err := AdoptLegacySettings(target, rootDir)
	if err != nil {
		res.AdoptErr = err
		// Фолбэк по-старому: работаем в корне репозитория, чтобы не потерять доступ к настройкам.
		res.SettingsDir = rootDir
	} else {
		res.Adopted = adopted
	}
	res.SettingsErr = LoadSettings(res.SettingsDir, rootDir)
	return res
}
