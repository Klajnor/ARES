package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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

// LoadSettingsDotEnv загружает .env из каталога настроек, а затем (если каталоги различаются)
// .env из корня репозитория ARES — только для ключей, которых ещё нет в окружении процесса.
// Значения из settingsDir/.env приоритетнее; существующие переменные окружения не перетираются.
// Отсутствие файла ошибкой не считается.
func LoadSettingsDotEnv(settingsDir, rootDir string) error {
	if strings.TrimSpace(settingsDir) != "" {
		if err := LoadDotEnv(settingsDir); err != nil {
			return err
		}
	}
	if strings.TrimSpace(rootDir) != "" && filepath.Clean(rootDir) != filepath.Clean(settingsDir) {
		if err := LoadDotEnv(rootDir); err != nil {
			return err
		}
	}
	return nil
}
