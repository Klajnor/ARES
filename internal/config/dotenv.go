package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"ares/internal/settings"
)

// ParseDotEnv разбирает содержимое .env в пары ключ-значение.
// Поддерживает комментарии (#), пустые строки, префикс export, кавычки.
func ParseDotEnv(data string) map[string]string {
	data = strings.TrimPrefix(data, "\ufeff")
	out := map[string]string{}
	for _, raw := range strings.Split(strings.ReplaceAll(data, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		value = strings.TrimSpace(value)
		if len(value) >= 2 {
			if value[0] == '"' && value[len(value)-1] == '"' {
				value = value[1 : len(value)-1]
				value = strings.NewReplacer(`\n`, "\n", `\r`, "\r", `\t`, "\t", `\"`, `"`, `\\`, `\`).Replace(value)
			} else if value[0] == '\'' && value[len(value)-1] == '\'' {
				value = value[1 : len(value)-1]
			}
		}
		out[key] = value
	}
	return out
}

// LoadDotEnv загружает dir/.env, если файл есть. Уже заданные переменные окружения не перетираются.
func LoadDotEnv(dir string) error {
	file := filepath.Join(dir, ".env")
	data, err := os.ReadFile(file)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("не удалось прочитать %s: %w", file, err)
	}
	for key, value := range ParseDotEnv(string(data)) {
		if _, exists := os.LookupEnv(key); exists {
			continue
		}
		if err := os.Setenv(key, value); err != nil {
			return fmt.Errorf("не удалось установить %s из %s: %w", key, file, err)
		}
	}
	return nil
}

// readLegacyDotEnv собирает пары legacy .env из rootDir, а затем из settingsDir (значения
// settingsDir важнее rootDir; одинаковые каталоги читаются один раз). Отсутствие файла — не ошибка.
func readLegacyDotEnv(settingsDir, rootDir string) (map[string]string, error) {
	dirs := []string{}
	if r := strings.TrimSpace(rootDir); r != "" && filepath.Clean(r) != filepath.Clean(settingsDir) {
		dirs = append(dirs, r)
	}
	dirs = append(dirs, settingsDir)
	imported := map[string]string{}
	for _, dir := range dirs {
		file := filepath.Join(dir, ".env")
		data, err := os.ReadFile(file)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("не удалось прочитать %s: %w", file, err)
		}
		for key, value := range ParseDotEnv(string(data)) {
			imported[key] = value
		}
	}
	return imported, nil
}

// LoadSettings загружает настройки из <settingsDir>/ares.db (SQLite) в окружение процесса.
// Пока база пуста, legacy .env из settingsDir, а затем из rootDir (если каталоги различаются)
// импортируется в базу один раз (значения settingsDir важнее rootDir); непустая база .env
// игнорирует, сами файлы .env не изменяются. Уже заданные переменные окружения процесса
// не перетираются (окружение важнее базы). Пустой settingsDir — no-op. Если файла базы нет
// и legacy .env пуст/отсутствует, ничего не создаётся (read-only команды без побочных эффектов).
func LoadSettings(settingsDir, rootDir string) error {
	settingsDir = strings.TrimSpace(settingsDir)
	if settingsDir == "" {
		return nil
	}
	dbPath := SettingsDBPath(settingsDir)
	var db *settings.DB
	var err error
	all := map[string]string{}
	if _, statErr := os.Stat(dbPath); statErr == nil {
		db, err = settings.Open(dbPath)
		if err != nil {
			return err
		}
		defer db.Close()
		if all, err = db.All(); err != nil {
			return err
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return fmt.Errorf("не удалось проверить %s: %w", dbPath, statErr)
	}
	if len(all) == 0 {
		imported, err := readLegacyDotEnv(settingsDir, rootDir)
		if err != nil {
			return err
		}
		if len(imported) > 0 {
			if db == nil {
				if db, err = settings.Open(dbPath); err != nil {
					return err
				}
				defer db.Close()
			}
			if err := db.SetMany(imported); err != nil {
				return err
			}
			all = imported
		}
	}
	for key, value := range all {
		if _, exists := os.LookupEnv(key); exists {
			continue
		}
		if err := os.Setenv(key, value); err != nil {
			return fmt.Errorf("не удалось установить %s из %s: %w", key, dbPath, err)
		}
	}
	return nil
}
