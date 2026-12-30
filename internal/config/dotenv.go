package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"ares/internal/providers"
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

// settingsEnvKeys — известные глобальные конфигурационные ключи таблицы settings, которые
// экспортируются в окружение процесса (LoadSettings). Дополнительно экспортируются:
// роль-специфичные ключи формы ARES_<PREFIX>_<SUFFIX> (isRoleSettingsEnvKey) и env-имена
// API-ключей провайдеров (providers.Presets() здесь + providers.Load(settingsDir) в LoadSettings).
// Служебные/UI-ключи (ui_hidden_models, permissions_policy) и неизвестные строки в env не
// попадают — они читаются напрямую из БД и не должны утекать в дочерние процессы.
// AI_API_KEY/ARES_API_KEY мигрируют в provider_keys и удаляются из таблицы, ARES_HOME —
// только process-env (задаёт каталог настроек) и из БД не экспортируется.
var settingsEnvKeys = buildSettingsEnvKeys()

func buildSettingsEnvKeys() map[string]bool {
	keys := map[string]bool{}
	for _, name := range []string{
		// 13 глобальных ключей self_config (internal/app/selfconfig.go).
		"ARES_PROVIDER",
		"ARES_MODEL",
		"ARES_BASE_URL",
		"ARES_REASONING_EFFORT",
		"ARES_LANG",
		"ARES_LLM_TIMEOUT",
		"ARES_CONTEXT_WINDOW",
		"ARES_COMPACT_RESERVE",
		"ARES_COMPACT_KEEP_TOKENS",
		"ARES_QUEUE_MODE",
		"ARES_STEERING_MODE",
		"ARES_FOLLOWUP_MODE",
		"ARES_TOOL_EXECUTION",
		// LoadConfig (internal/config/config.go) и меню TUI /settings.
		"ARES_DATA_DIR",
		"ARES_KNOWLEDGE_DIR",
		// Синхронизация хранилища знаний (internal/knowledge/sync.go): remote/branch/токен
		// (токен — секрет: маскируется Redact, в конфиг/логи не пишется; в self_config не входит).
		"ARES_KNOWLEDGE_SYNC_REMOTE",
		"ARES_KNOWLEDGE_SYNC_BRANCH",
		"ARES_KNOWLEDGE_SYNC_TOKEN",
		"ARES_HOST",
		"ARES_PORT",
		"ARES_MAX_TOKENS",
		"ARES_LLM_RETRIES",
		"ARES_MAX_STEPS",
		"ARES_MAX_COST_USD",
		"ARES_KNOWLEDGE_AUTO_CONTEXT",
		"ARES_MODEL_CONTEXT_DETECT",
		"ARES_SCOPED_MODELS",
		"ARES_STATUS_CONTEXT",
		"ARES_MOUSE",
		// Файлы конфигурации ролей (internal/roles).
		"ARES_AGENTS_FILE",
		"ARES_ROLES_FILE",
		// Остальные глобальные ключи, читаемые ARES из env.
		"ARES_WORKSPACE",      // internal/app
		"ARES_OPEN_SESSION",   // internal/restart
		"ARES_UPDATE_CHECK",   // internal/updater
		"ARES_UPDATE_API_URL", // internal/updater
		"ARES_THEME",          // internal/interfaces/tui
		"ARES_TUI",            // internal/interfaces/tui
		"ARES_WEB_TOKEN",      // internal/interfaces/web
		"ARES_GO_SDK_DIR",     // internal/gobin
		"ARES_GO_DL_URL",      // internal/cli
		"ARES_GO_NO_PATH",     // internal/evolve
		"ARES_SRC_DIR",        // internal/config (root.go)
		"ARES_SRC_URL",        // internal/srcfetch
		"ARES_GITHUB_REPO",    // internal/buildinfo
		"ARES_UPSTREAM_REPO",  // internal/buildinfo
	} {
		keys[name] = true
	}
	// env-имена API-ключей провайдеров (legacy .env мог содержать DEEPSEEK_API_KEY и т.п.;
	// после одноразового импорта в БД они по-прежнему должны попадать в env).
	for _, p := range providers.Presets() {
		for _, name := range p.KeyEnvList() {
			keys[name] = true
		}
	}
	return keys
}

// isRoleSettingsEnvKey сообщает, что ключ имеет форму роль-специфичной настройки
// ARES_<PREFIX>_<SUFFIX>, где SUFFIX ∈ {MODEL, BASE_URL, API_KEY, PROVIDER,
// REASONING_EFFORT, LLM_TIMEOUT}, а <PREFIX> непустой и состоит только из A-Z0-9_
// (встроенные и кастомные роли, см. config.RoleEnvPrefix/config.GenericEnvPrefix).
// ARES_API_KEY и ARES_LLM_TIMEOUT не матчатся (пустой префикс) — они обрабатываются отдельно.
func isRoleSettingsEnvKey(key string) bool {
	rest, ok := strings.CutPrefix(key, "ARES_")
	if !ok {
		return false
	}
	for _, suffix := range []string{"MODEL", "BASE_URL", "API_KEY", "PROVIDER", "REASONING_EFFORT", "LLM_TIMEOUT"} {
		prefix, ok := strings.CutSuffix(rest, "_"+suffix)
		if !ok || prefix == "" {
			continue
		}
		valid := true
		for _, r := range prefix {
			if (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_' {
				valid = false
				break
			}
		}
		if valid {
			return true
		}
	}
	return false
}

// LoadSettings загружает настройки из <settingsDir>/ares.db (SQLite) в окружение процесса.
// Пока база пуста, legacy .env из settingsDir, а затем из rootDir (если каталоги различаются)
// импортируется в базу один раз (значения settingsDir важнее rootDir); непустая база .env
// игнорирует, сами файлы .env не изменяются. В окружение процесса (и дочерних процессов)
// экспортируются только известные конфигурационные ключи: глобальные ARES_* из settingsEnvKeys,
// роль-специфичные ARES_<PREFIX>_<SUFFIX> (isRoleSettingsEnvKey) и env-имена API-ключей
// провайдеров (providers.Presets() + providers.Load(settingsDir), т.е. models.json keyEnv/keyEnvs);
// служебные/UI-ключи (ui_hidden_models, permissions_policy) и неизвестные строки остаются в БД.
// AI_API_KEY/ARES_API_KEY мигрируют в provider_keys и удаляются, ARES_HOME — только process-env.
// Уже заданные
// переменные окружения процесса не перетираются (окружение важнее базы). Пустой settingsDir — no-op.
// Если файла базы нет и legacy .env пуст/отсутствует, ничего не создаётся (read-only команды без
// побочных эффектов).
func LoadSettings(settingsDir, rootDir string) error {
	settingsDir = strings.TrimSpace(settingsDir)
	if settingsDir == "" {
		return nil
	}
	dbPath := SettingsDBPath(settingsDir)
	var db *settings.DB
	var err error
	all := map[string]string{}
	hasProviderKeys := false
	if _, statErr := os.Stat(dbPath); statErr == nil {
		db, err = settings.Open(dbPath)
		if err != nil {
			return err
		}
		defer db.Close()
		if all, err = db.All(); err != nil {
			return err
		}
		if hasProviderKeys, err = db.HasProviderKeys(""); err != nil {
			return err
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return fmt.Errorf("не удалось проверить %s: %w", dbPath, statErr)
	}
	if len(all) == 0 && !hasProviderKeys {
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
	if db != nil {
		if err := migrateLegacyAPIKeys(db, settingsDir, all); err != nil {
			return err
		}
	}
	// env-имена API-ключей провайдеров из models.json (keyEnv/keyEnvs) в дополнение к
	// встроенным пресетам из settingsEnvKeys; ошибку чтения models.json игнорируем.
	extra := map[string]bool{}
	if list, err := providers.Load(settingsDir); err == nil {
		for _, p := range list {
			for _, name := range p.KeyEnvList() {
				extra[name] = true
			}
		}
	}
	for key, value := range all {
		if !settingsEnvKeys[key] && !extra[key] && !isRoleSettingsEnvKey(key) {
			continue // служебные/UI-ключи и неизвестные строки остаются только в БД
		}
		if _, exists := os.LookupEnv(key); exists {
			continue
		}
		if err := os.Setenv(key, value); err != nil {
			return fmt.Errorf("не удалось установить %s из %s: %w", key, dbPath, err)
		}
	}
	return nil
}

// migrateLegacyAPIKeys переносит legacy-ключи AI_API_KEY/ARES_API_KEY из таблицы settings
// в таблицу именованных ключей provider_keys (имя "default", провайдер по пресету для
// эффективных ARES_PROVIDER/ARES_BASE_URL; совпадения нет — "custom").
// Строки legacy после этого удаляются и не попадают в env. Если у провайдера уже есть
// именованные ключи, legacy-строки только удаляются (без импорта), чтобы устаревший env
// не перекрывал именованные ключи.
func migrateLegacyAPIKeys(db *settings.DB, settingsDir string, all map[string]string) error {
	_, hasAI := all["AI_API_KEY"]
	_, hasAres := all["ARES_API_KEY"]
	if !hasAI && !hasAres {
		return nil
	}
	secret := strings.TrimSpace(all["AI_API_KEY"])
	if secret == "" {
		secret = strings.TrimSpace(all["ARES_API_KEY"])
	}
	if secret != "" {
		providerID := legacyAPIKeyProvider(settingsDir, all)
		hasKeys, err := db.HasProviderKeys(providerID)
		if err != nil {
			return err
		}
		if !hasKeys {
			if _, err := db.AddProviderKey(providerID, "default", secret); err != nil {
				return fmt.Errorf("не удалось перенести сохранённый API-ключ в provider_keys: %w", err)
			}
		}
	}
	deletes := make([]string, 0, 2)
	if hasAI {
		deletes = append(deletes, "AI_API_KEY")
	}
	if hasAres {
		deletes = append(deletes, "ARES_API_KEY")
	}
	if err := db.Apply(nil, deletes); err != nil {
		return err
	}
	delete(all, "AI_API_KEY")
	delete(all, "ARES_API_KEY")
	return nil
}

func legacyAPIKeyProvider(settingsDir string, all map[string]string) string {
	effective := func(key, def string) string {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return v
		}
		if v := strings.TrimSpace(all[key]); v != "" {
			return v
		}
		return def
	}
	provider := strings.ToLower(effective("ARES_PROVIDER", "openai"))
	baseURL := strings.TrimRight(effective("ARES_BASE_URL", "https://api.deepseek.com"), "/")
	list, err := providers.Load(settingsDir)
	if err != nil {
		list = providers.Presets()
	}
	if p, ok := providers.MatchIn(list, provider, baseURL); ok {
		return p.ID
	}
	return "custom"
}
