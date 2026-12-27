package app

import (
	"encoding/json"
	"errors"
	"os"
	"sort"
	"strings"

	"ares/internal/config"
	"ares/internal/settings"
)

// settingUIHiddenModels — ключ в таблице settings: JSON-массив строк "providerID/modelID".
const settingUIHiddenModels = "ui_hidden_models"

// HiddenModelsSet возвращает копию набора UI-скрытых моделей ("providerID/modelID").
// Набор хранится в settings (ares.db), кэшируется в Runtime и читается лениво.
func (r *Runtime) HiddenModelsSet() map[string]bool {
	if r == nil {
		return map[string]bool{}
	}
	r.hiddenMu.Lock()
	defer r.hiddenMu.Unlock()
	if !r.hiddenLoaded {
		r.hiddenModels = r.loadHiddenModelsLocked()
		r.hiddenLoaded = true
	}
	out := make(map[string]bool, len(r.hiddenModels))
	for k, v := range r.hiddenModels {
		if v {
			out[k] = true
		}
	}
	return out
}

func (r *Runtime) loadHiddenModelsLocked() map[string]bool {
	out := map[string]bool{}
	if strings.TrimSpace(r.SettingsDir) == "" {
		return out
	}
	path := config.SettingsDBPath(r.SettingsDir)
	if _, err := os.Stat(path); err != nil {
		return out
	}
	db, err := settings.Open(path)
	if err != nil {
		return out
	}
	defer func() { _ = db.Close() }()
	raw, ok, err := db.Get(settingUIHiddenModels)
	if err != nil || !ok {
		return out
	}
	var list []string
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return out
	}
	for _, id := range list {
		if id = strings.TrimSpace(id); id != "" {
			out[id] = true
		}
	}
	return out
}

// SetProviderModelsHidden скрывает/показывает указанные модели провайдера в пикерах
// выбора модели (UI-скрытие в settings "ui_hidden_models"). Читает актуальный список
// из БД перед изменением, сортирует и сохраняет; кэш Runtime обновляется.
func (r *Runtime) SetProviderModelsHidden(providerID string, modelIDs []string, hidden bool) error {
	if r == nil {
		return errors.New("app: нет рантайма")
	}
	providerID = strings.TrimSpace(providerID)
	if providerID == "" {
		return errors.New("app: пустой провайдер модели")
	}
	r.hiddenMu.Lock()
	defer r.hiddenMu.Unlock()
	current := r.loadHiddenModelsLocked()
	for _, mid := range modelIDs {
		mid = strings.TrimSpace(mid)
		if mid == "" {
			continue
		}
		key := providerID + "/" + mid
		if hidden {
			current[key] = true
		} else {
			delete(current, key)
		}
	}
	list := make([]string, 0, len(current))
	for k := range current {
		list = append(list, k)
	}
	sort.Strings(list)
	raw, err := json.Marshal(list)
	if err != nil {
		return err
	}
	db, err := settings.Open(config.SettingsDBPath(r.SettingsDir))
	if err != nil {
		return err
	}
	if err := db.Set(settingUIHiddenModels, string(raw)); err != nil {
		_ = db.Close()
		return err
	}
	if err := db.Close(); err != nil {
		return err
	}
	r.hiddenModels = current
	r.hiddenLoaded = true
	return nil
}
