package app

import (
	"errors"
	"os"
	"strings"

	"ares/internal/config"
	"ares/internal/providers"
	"ares/internal/settings"
)

// ProviderKeyStatus — безопасный статус ключа провайдера для UI (без секретов:
// только имя ключа в БД, хинт …last4 и имя env-переменной).
type ProviderKeyStatus struct {
	Connected bool
	Source    string // "db" | "env" | "none" | "local"
	KeyName   string
	Hint      string
	EnvName   string
}

const defaultProviderKeyName = "default"

// openSettingsDBForWrite открывает базу настроек (создавая её при необходимости).
func openSettingsDBForWrite(settingsDir string) (*settings.DB, error) {
	if strings.TrimSpace(settingsDir) == "" {
		return nil, errors.New("app: пустой каталог настроек")
	}
	return settings.Open(config.SettingsDBPath(settingsDir))
}

// openSettingsDBRead открывает базу настроек только если файл уже есть (не создаёт ares.db).
func openSettingsDBRead(settingsDir string) (*settings.DB, bool, error) {
	if strings.TrimSpace(settingsDir) == "" {
		return nil, false, nil
	}
	path := config.SettingsDBPath(settingsDir)
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	db, err := settings.Open(path)
	if err != nil {
		return nil, false, err
	}
	return db, true, nil
}

// ProviderKeySummaries возвращает метаданные ключей провайдера (без секретов).
func (r *Runtime) ProviderKeySummaries(provider string) ([]settings.ProviderKey, error) {
	if r == nil {
		return nil, nil
	}
	db, ok, err := openSettingsDBRead(r.SettingsDir)
	if err != nil || !ok || db == nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	return db.ListProviderKeys(provider)
}

// SaveProviderKey сохраняет секрет для провайдера и делает ключ активным, затем живо
// пересчитывает ключи ролей (RefreshProviderKeys). При пустом name обновляется активный
// ключ провайдера (или создаётся "default"). Возвращает безопасный hint (…last4).
func (r *Runtime) SaveProviderKey(provider, name, secret string) (string, error) {
	if r == nil {
		return "", errors.New("app: нет рантайма")
	}
	provider = strings.TrimSpace(provider)
	if provider == "" {
		return "", errors.New("settings: пустой провайдер ключа")
	}
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return "", errors.New("settings: пустой API-ключ")
	}
	db, err := openSettingsDBForWrite(r.SettingsDir)
	if err != nil {
		return "", err
	}
	defer func() { _ = db.Close() }()
	keys, err := db.ListProviderKeys(provider)
	if err != nil {
		return "", err
	}
	existing := make(map[string]bool, len(keys))
	activeName := ""
	for _, k := range keys {
		existing[k.Name] = true
		if k.Active && activeName == "" {
			activeName = k.Name
		}
	}
	name = strings.TrimSpace(name)
	if name == "" {
		if activeName != "" {
			name = activeName
		} else {
			name = defaultProviderKeyName
		}
	}
	var hint string
	if existing[name] {
		k, err := db.UpdateProviderKey(provider, name, secret)
		if err != nil {
			return "", err
		}
		hint = k.Hint
	} else {
		k, err := db.AddProviderKey(provider, name, secret)
		if err != nil {
			return "", err
		}
		hint = k.Hint
	}
	if err := db.SetActiveProviderKey(provider, name); err != nil {
		return "", err
	}
	// Legacy-строки глобального ключа в settings больше не нужны: ключ провайдера в provider_keys.
	_ = db.Apply(nil, []string{"AI_API_KEY", "ARES_API_KEY"})
	if err := r.RefreshProviderKeys(); err != nil {
		return "", err
	}
	return hint, nil
}

// SetActiveProviderKeyFor делает ключ name активным для провайдера и живо обновляет роли.
func (r *Runtime) SetActiveProviderKeyFor(provider, name string) error {
	if r == nil {
		return errors.New("app: нет рантайма")
	}
	provider = strings.TrimSpace(provider)
	name = strings.TrimSpace(name)
	if provider == "" || name == "" {
		return errors.New("settings: пустое имя ключа")
	}
	db, err := openSettingsDBForWrite(r.SettingsDir)
	if err != nil {
		return err
	}
	if err := db.SetActiveProviderKey(provider, name); err != nil {
		_ = db.Close()
		return err
	}
	if err := db.Close(); err != nil {
		return err
	}
	return r.RefreshProviderKeys()
}

// DisconnectProvider удаляет все сохранённые ключи только этого провайдера (одной
// транзакцией) и живо пересчитывает ключи ролей.
func (r *Runtime) DisconnectProvider(provider string) (int, error) {
	if r == nil {
		return 0, errors.New("app: нет рантайма")
	}
	provider = strings.TrimSpace(provider)
	if provider == "" {
		return 0, errors.New("settings: пустой провайдер ключа")
	}
	db, err := openSettingsDBForWrite(r.SettingsDir)
	if err != nil {
		return 0, err
	}
	removed, err := db.DeleteProviderKeys(provider)
	if err != nil {
		_ = db.Close()
		return 0, err
	}
	if err := db.Close(); err != nil {
		return removed, err
	}
	if err := r.RefreshProviderKeys(); err != nil {
		return removed, err
	}
	return removed, nil
}

// ProviderKeyStatuses возвращает безопасные статусы ключей для пачки провайдеров,
// открывая ares.db ОДИН раз на всю пачку (без секретов: имя ключа + hint …last4
// или только имя env-переменной KeyEnvList()).
func (r *Runtime) ProviderKeyStatuses(list []providers.Provider) map[string]ProviderKeyStatus {
	out := make(map[string]ProviderKeyStatus, len(list))
	var env map[string]string
	var db *settings.DB
	if r == nil {
		env = config.OSEnv()
	} else {
		env = r.runtimeEnv()
		if opened, ok, err := openSettingsDBRead(r.SettingsDir); err == nil && ok && opened != nil {
			db = opened
			defer func() { _ = db.Close() }()
		}
	}
	// Ключи БД читаются запросами на одном открытом *settings.DB (ListProviderKeys).
	for _, p := range list {
		out[p.ID] = providerKeyStatusWithDB(db, p, env)
	}
	return out
}

// ProviderKeyStatus возвращает безопасный статус ключа одного провайдера
// (через пакетный ProviderKeyStatuses — единый код).
func (r *Runtime) ProviderKeyStatus(p providers.Provider) ProviderKeyStatus {
	if st, ok := r.ProviderKeyStatuses([]providers.Provider{p})[p.ID]; ok {
		return st
	}
	return ProviderKeyStatus{Source: "none"}
}

// providerKeyStatusWithDB — статус одного провайдера на уже открытой БД (db может быть nil).
func providerKeyStatusWithDB(db *settings.DB, p providers.Provider, env map[string]string) ProviderKeyStatus {
	status := ProviderKeyStatus{Source: "none"}
	if db != nil {
		if keys, err := db.ListProviderKeys(p.ID); err == nil && len(keys) > 0 {
			active := keys[0]
			for _, k := range keys {
				if k.Active {
					active = k
					break
				}
			}
			status.Connected = true
			status.Source = "db"
			status.KeyName = active.Name
			status.Hint = active.Hint
			return status
		}
	}
	for _, name := range p.KeyEnvList() {
		if strings.TrimSpace(env[name]) != "" {
			status.Connected = true
			status.Source = "env"
			status.EnvName = name
			return status
		}
	}
	if !p.NeedsKey {
		status.Source = "local"
	}
	return status
}
