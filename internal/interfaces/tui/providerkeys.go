package tui

import (
	"errors"
	"os"
	"strings"

	"ares/internal/app"
	"ares/internal/config"
	"ares/internal/i18n"
	"ares/internal/providers"
	"ares/internal/settings"
)

const defaultProviderKeyName = "default"

func openKeysDB(rt *app.Runtime) (*settings.DB, error) {
	return settings.Open(config.SettingsDBPath(rt.SettingsDir))
}

// openKeysDBRead открывает ares.db только если файл уже есть (отсутствие → ok=false,
// база не создаётся — read-only пути не должны оставлять ares.db).
func openKeysDBRead(rt *app.Runtime) (*settings.DB, bool, error) {
	if strings.TrimSpace(rt.SettingsDir) == "" {
		return nil, false, nil
	}
	path := config.SettingsDBPath(rt.SettingsDir)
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

// providerPresetIDForEndpoint — ID пресета по provider/baseURL (иначе "custom").
func providerPresetIDForEndpoint(rt *app.Runtime, provider, baseURL string) string {
	list, err := providers.Load(rt.SettingsDir)
	if err != nil {
		list = providers.Presets()
	}
	return providerPresetIDForEndpointList(list, provider, baseURL)
}

// providerPresetIDForEndpointList — то же по готовому списку провайдеров.
func providerPresetIDForEndpointList(list []providers.Provider, provider, baseURL string) string {
	if p, ok := providers.MatchIn(list, provider, baseURL); ok {
		return p.ID
	}
	return "custom"
}

// providerKeysRestore — снимок ключей провайдера (секреты + активное имя) для best-effort отката.
type providerKeysRestore struct {
	provider string
	keys     []settings.ProviderKey
	secrets  map[string]string
	active   string
}

func snapshotProviderKeys(rt *app.Runtime, providerID string) providerKeysRestore {
	snap := providerKeysRestore{provider: providerID, secrets: map[string]string{}}
	db, ok, err := openKeysDBRead(rt)
	if err != nil || !ok || db == nil {
		return snap
	}
	defer func() { _ = db.Close() }()
	keys, err := db.ListProviderKeys(providerID)
	if err != nil {
		return snap
	}
	snap.keys = keys
	for _, k := range keys {
		if secret, exists, err := db.ProviderKeySecret(providerID, k.Name); err == nil && exists {
			snap.secrets[k.Name] = secret
		}
		if k.Active && snap.active == "" {
			snap.active = k.Name
		}
	}
	return snap
}

func (snap providerKeysRestore) restore(rt *app.Runtime) {
	if strings.TrimSpace(rt.SettingsDir) == "" || strings.TrimSpace(snap.provider) == "" {
		return
	}
	db, err := openKeysDB(rt)
	if err != nil {
		return
	}
	defer func() { _ = db.Close() }()
	want := make(map[string]bool, len(snap.keys))
	for _, k := range snap.keys {
		want[k.Name] = true
	}
	if current, err := db.ListProviderKeys(snap.provider); err == nil {
		for _, k := range current {
			if !want[k.Name] {
				_, _ = db.DeleteProviderKey(snap.provider, k.Name)
			}
		}
	}
	for _, k := range snap.keys {
		secret, ok := snap.secrets[k.Name]
		if !ok {
			continue
		}
		exists := false
		if _, found, err := db.ProviderKeySecret(snap.provider, k.Name); err == nil && found {
			exists = true
		}
		if exists {
			_, _ = db.UpdateProviderKey(snap.provider, k.Name, secret)
		} else {
			_, _ = db.AddProviderKey(snap.provider, k.Name, secret)
		}
	}
	if snap.active != "" {
		_ = db.SetActiveProviderKey(snap.provider, snap.active)
	}
}

// applyProviderKeyThenPersist применяет изменение ключей (mutate) до PersistSettings;
// при ошибке любого шага best-effort откатывает ключи к состоянию до изменения.
func applyProviderKeyThenPersist(rt *app.Runtime, providerID string, mutate func() error, updates map[string]string, deletes []string) error {
	snap := snapshotProviderKeys(rt, providerID)
	if err := mutate(); err != nil {
		snap.restore(rt)
		return err
	}
	if err := rt.PersistSettings(updates, deletes); err != nil {
		snap.restore(rt)
		return err
	}
	return nil
}

// storeDefaultProviderKey сохраняет секрет в provider_keys как "default"
// (update или add), делает его активным и чистит legacy-строки в БД.
func storeDefaultProviderKey(rt *app.Runtime, providerID, secret string) error {
	db, err := openKeysDB(rt)
	if err != nil {
		return err
	}
	defer db.Close()
	keys, err := db.ListProviderKeys(providerID)
	if err != nil {
		return err
	}
	exists := false
	for _, k := range keys {
		if k.Name == defaultProviderKeyName {
			exists = true
			break
		}
	}
	if exists {
		if _, err := db.UpdateProviderKey(providerID, defaultProviderKeyName, secret); err != nil {
			return err
		}
	} else {
		if _, err := db.AddProviderKey(providerID, defaultProviderKeyName, secret); err != nil {
			return err
		}
	}
	if err := db.SetActiveProviderKey(providerID, defaultProviderKeyName); err != nil {
		return err
	}
	return db.Apply(nil, []string{"AI_API_KEY", "ARES_API_KEY"})
}

// deleteDefaultProviderKey удаляет ключ "default" провайдера (если есть).
func deleteDefaultProviderKey(rt *app.Runtime, providerID string) error {
	db, err := openKeysDB(rt)
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.DeleteProviderKey(providerID, defaultProviderKeyName)
	return err
}

// deleteAllProviderKeys удаляет все именованные ключи провайдера и legacy-строки в БД.
func deleteAllProviderKeys(rt *app.Runtime, providerID string) error {
	db, err := openKeysDB(rt)
	if err != nil {
		return err
	}
	defer db.Close()
	keys, err := db.ListProviderKeys(providerID)
	if err != nil {
		return err
	}
	for _, k := range keys {
		if _, err := db.DeleteProviderKey(providerID, k.Name); err != nil {
			return err
		}
	}
	return db.Apply(nil, []string{"AI_API_KEY", "ARES_API_KEY"})
}

func (a *fsApp) refreshProviderKeys() {
	if err := a.rt.RefreshProviderKeys(); err != nil {
		a.addError(err)
	}
}

// providerKeysSettingsDesc — описание пункта «API keys» в /settings.
func (a *fsApp) providerKeysSettingsDesc() string {
	db, ok, err := openKeysDBRead(a.rt)
	if err != nil || !ok || db == nil {
		return a.tr("tui.settings.keysNoKeys")
	}
	defer func() { _ = db.Close() }()
	keys, err := db.ListProviderKeys("")
	if err != nil || len(keys) == 0 {
		return a.tr("tui.settings.keysNoKeys")
	}
	provs := make(map[string]bool, len(keys))
	for _, k := range keys {
		provs[k.Provider] = true
	}
	return a.tr("tui.settings.keysSummary", len(keys), len(provs))
}

// providerKeyProviderDesc — описание провайдера в пикере ключей.
func providerKeyProviderDesc(lang string, providerID string, keys []settings.ProviderKey) string {
	if len(keys) == 0 {
		return i18n.T(lang, "tui.keys.providerNone")
	}
	active := ""
	for _, k := range keys {
		if k.Active {
			active = k.Name
			break
		}
	}
	if active == "" {
		active = keys[0].Name
	}
	return i18n.T(lang, "tui.keys.providerSummary", len(keys), active)
}

// openAPIKeysPicker открывает список провайдеров для управления ключами.
func (a *fsApp) openAPIKeysPicker(back func()) {
	list := a.providerList()
	db, hasDB, err := openKeysDBRead(a.rt)
	if err != nil {
		a.addError(err)
		if back != nil {
			back()
		}
		return
	}
	if hasDB && db != nil {
		defer func() { _ = db.Close() }()
	}
	items := make([]selectItem, 0, len(list)+1)
	for _, p := range list {
		if p.ID == "custom" || strings.TrimSpace(p.BaseURL) == "" {
			continue
		}
		var keys []settings.ProviderKey
		if hasDB && db != nil {
			keys, err = db.ListProviderKeys(p.ID)
			if err != nil {
				a.addError(err)
				if back != nil {
					back()
				}
				return
			}
		}
		items = append(items, selectItem{
			Label: p.Name,
			Desc:  providerKeyProviderDesc(a.lang, p.ID, keys),
			Value: "provider:" + p.ID,
		})
	}
	items = append(items, a.backItem())
	a.openSelect(a.tr("tui.dlg.keys.providers.title"), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			if back != nil {
				back()
			}
			return
		}
		id, ok := strings.CutPrefix(res.Value, "provider:")
		if !ok {
			return
		}
		p, ok := findProvider(list, id)
		if !ok {
			if back != nil {
				back()
			}
			return
		}
		a.openProviderKeysManager(p, back)
	})
}

// openProviderKeysManager открывает список ключей провайдера с действиями.
func (a *fsApp) openProviderKeysManager(p providers.Provider, back func()) {
	db, hasDB, err := openKeysDBRead(a.rt)
	if err != nil {
		a.addError(err)
		a.openAPIKeysPicker(back)
		return
	}
	var keys []settings.ProviderKey
	if hasDB && db != nil {
		keys, err = db.ListProviderKeys(p.ID)
		_ = db.Close()
	}
	if err != nil {
		a.addError(err)
		a.openAPIKeysPicker(back)
		return
	}
	items := make([]selectItem, 0, len(keys)+4)
	for _, k := range keys {
		label := k.Name
		if k.Active {
			label = a.tr("tui.keys.activePrefix") + k.Name
		}
		desc := k.Hint
		if desc == "" {
			desc = a.tr("tui.field.none")
		}
		if k.UpdatedAt != "" {
			desc = a.tr("tui.keys.keyDesc", desc, k.UpdatedAt)
		}
		items = append(items, selectItem{Label: label, Desc: desc, Value: "key:" + k.Name})
	}
	items = append(items,
		selectItem{Label: a.tr("tui.keys.add"), Desc: a.tr("tui.keys.addDesc"), Value: "add"},
		selectItem{Label: a.tr("tui.manage.rename"), Desc: a.tr("tui.keys.renameDesc"), Value: "rename"},
		selectItem{Label: a.tr("tui.keys.delete"), Desc: a.tr("tui.keys.deleteDesc"), Value: "delete"},
		a.backItem(),
	)
	a.openSelect(a.tr("tui.dlg.keys.manager.title", p.Name), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			a.openAPIKeysPicker(back)
			return
		}
		switch {
		case res.Value == "add":
			a.startAddProviderKey(p, back)
		case res.Value == "rename":
			a.openProviderKeyChooser(p, func(name string) {
				a.promptRenameProviderKey(p, name, func() { a.openProviderKeysManager(p, back) }, back)
			}, func() { a.openProviderKeysManager(p, back) })
		case res.Value == "delete":
			a.openProviderKeyChooser(p, func(name string) {
				a.confirmDeleteProviderKey(p, name, func() { a.openProviderKeysManager(p, back) }, func() { a.openProviderKeysManager(p, back) })
			}, func() { a.openProviderKeysManager(p, back) })
		case strings.HasPrefix(res.Value, "key:"):
			a.openProviderKeyActions(p, strings.TrimPrefix(res.Value, "key:"), back)
		}
	})
}

// openProviderKeyChooser предлагает выбрать ключ провайдера.
func (a *fsApp) openProviderKeyChooser(p providers.Provider, onPick func(string), onCancel func()) {
	db, hasDB, err := openKeysDBRead(a.rt)
	if err != nil {
		a.addError(err)
		if onCancel != nil {
			onCancel()
		}
		return
	}
	var keys []settings.ProviderKey
	if hasDB && db != nil {
		keys, err = db.ListProviderKeys(p.ID)
		_ = db.Close()
	}
	if err != nil {
		a.addError(err)
		if onCancel != nil {
			onCancel()
		}
		return
	}
	if len(keys) == 0 {
		a.addError(errors.New(a.tr("tui.keys.noKeys")))
		if onCancel != nil {
			onCancel()
		}
		return
	}
	items := make([]selectItem, 0, len(keys))
	for _, k := range keys {
		label := k.Name
		if k.Active {
			label = a.tr("tui.keys.activePrefix") + k.Name
		}
		items = append(items, selectItem{Label: label, Desc: k.Hint, Value: "key:" + k.Name})
	}
	a.openSelect(a.tr("tui.dlg.keys.choose.title"), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" {
			if onCancel != nil {
				onCancel()
			}
			return
		}
		name, ok := strings.CutPrefix(res.Value, "key:")
		if !ok {
			if onCancel != nil {
				onCancel()
			}
			return
		}
		onPick(name)
	})
}

// openProviderKeyActions открывает действия над ключом: активный, секрет,
// переименование, удаление, назад.
func (a *fsApp) openProviderKeyActions(p providers.Provider, name string, back func()) {
	items := []selectItem{
		{Label: a.tr("tui.keys.action.activate"), Desc: a.tr("tui.keys.action.activateDesc"), Value: "activate"},
		{Label: a.tr("tui.keys.action.update"), Desc: a.tr("tui.keys.action.updateDesc"), Value: "update"},
		{Label: a.tr("tui.manage.rename"), Desc: a.tr("tui.keys.renameDesc"), Value: "rename"},
		{Label: a.tr("tui.keys.delete"), Desc: a.tr("tui.keys.deleteDesc"), Value: "delete"},
		a.backItem(),
	}
	a.openSelect(a.tr("tui.dlg.keys.actions.title", name), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			a.openProviderKeysManager(p, back)
			return
		}
		switch res.Value {
		case "activate":
			db, err := openKeysDB(a.rt)
			if err == nil {
				err = db.SetActiveProviderKey(p.ID, name)
				_ = db.Close()
			}
			if err != nil {
				a.addError(err)
				a.openProviderKeyActions(p, name, back)
				return
			}
			a.refreshProviderKeys()
			a.manageStatusOK(a.tr("tui.keys.activated", name))
			a.openProviderKeysManager(p, back)
		case "update":
			a.promptSecretInput(a.tr("tui.keys.updateTitle", name), a.tr("tui.keys.updatePrompt"), "", func(secret string) {
				if secret == "" {
					a.addError(errors.New(a.tr("tui.keys.emptySecret")))
					a.openProviderKeyActions(p, name, back)
					return
				}
				db, err := openKeysDB(a.rt)
				if err == nil {
					_, err = db.UpdateProviderKey(p.ID, name, secret)
					_ = db.Close()
				}
				if err != nil {
					a.addError(err)
					a.openProviderKeyActions(p, name, back)
					return
				}
				a.refreshProviderKeys()
				a.manageStatusOK(a.tr("tui.keys.updated", name))
				a.openProviderKeysManager(p, back)
			}, func() { a.openProviderKeyActions(p, name, back) })
		case "rename":
			a.promptRenameProviderKey(p, name, func() { a.openProviderKeyActions(p, name, back) }, back)
		case "delete":
			a.confirmDeleteProviderKey(p, name,
				func() { a.openProviderKeyActions(p, name, back) },
				func() { a.openProviderKeysManager(p, back) })
		}
	})
}

func (a *fsApp) promptSecretInput(title, promptText, initial string, onOK func(string), onCancel func()) {
	a.openDialog(newInputDialog(title, promptText, initial, true, a.th, a.lang), func(res DialogResult) {
		if !res.Accepted {
			if onCancel != nil {
				onCancel()
			}
			return
		}
		onOK(strings.TrimSpace(res.Value))
	})
}

func (a *fsApp) startAddProviderKey(p providers.Provider, back func()) {
	a.promptManageInput(a.tr("tui.keys.addTitle"), a.tr("tui.keys.namePrompt"), defaultProviderKeyName, func(name string) {
		if name == "" {
			a.addError(errors.New(a.tr("tui.keys.emptyName")))
			a.openProviderKeysManager(p, back)
			return
		}
		a.promptSecretInput(a.tr("tui.keys.secretTitle", name), a.tr("tui.keys.secretPrompt"), "", func(secret string) {
			if secret == "" {
				a.addError(errors.New(a.tr("tui.keys.emptySecret")))
				a.openProviderKeysManager(p, back)
				return
			}
			db, err := openKeysDB(a.rt)
			if err == nil {
				_, err = db.AddProviderKey(p.ID, name, secret)
				_ = db.Close()
			}
			if err != nil {
				a.addError(err)
				a.openProviderKeysManager(p, back)
				return
			}
			a.refreshProviderKeys()
			a.manageStatusOK(a.tr("tui.keys.added", name))
			a.openProviderKeysManager(p, back)
		}, func() { a.openProviderKeysManager(p, back) })
	}, func() { a.openProviderKeysManager(p, back) })
}

func (a *fsApp) promptRenameProviderKey(p providers.Provider, oldName string, cancel func(), back func()) {
	a.promptManageInput(a.tr("tui.keys.renameTitle", oldName), a.tr("tui.keys.renamePrompt"), oldName, func(v string) {
		db, err := openKeysDB(a.rt)
		if err == nil {
			_, err = db.RenameProviderKey(p.ID, oldName, v)
			_ = db.Close()
		}
		if err != nil {
			a.addError(err)
			a.openProviderKeysManager(p, back)
			return
		}
		a.refreshProviderKeys()
		a.manageStatusOK(a.tr("tui.keys.renamed", oldName, v))
		a.openProviderKeysManager(p, back)
	}, func() {
		if cancel != nil {
			cancel()
		} else {
			a.openProviderKeysManager(p, back)
		}
	})
}

func (a *fsApp) confirmDeleteProviderKey(p providers.Provider, name string, onCancel func(), onDeleted func()) {
	a.openConfirm(a.tr("tui.dlg.keys.delete.title"), a.tr("tui.keys.deleteQuestion", name, p.Name), func(res DialogResult) {
		if res.Value != "yes" {
			if onCancel != nil {
				onCancel()
			}
			return
		}
		db, err := openKeysDB(a.rt)
		if err == nil {
			_, err = db.DeleteProviderKey(p.ID, name)
			_ = db.Close()
		}
		if err != nil {
			a.addError(err)
			if onCancel != nil {
				onCancel()
			}
			return
		}
		a.refreshProviderKeys()
		a.manageStatusOK(a.tr("tui.keys.deleted", name))
		if onDeleted != nil {
			onDeleted()
		}
	})
}
