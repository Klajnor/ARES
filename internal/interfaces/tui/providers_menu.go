package tui

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"ares/internal/agent"
	"ares/internal/app"
	"ares/internal/providers"
	"ares/internal/roles"
	"ares/internal/storage"
)

// providerRefForConfig — идентификатор провайдера для строк «провайдер/модель»:
// ProviderID роли (если задан), иначе пресет по (api, baseURL) или сам api.
func providerRefForConfig(list []providers.Provider, rc *roles.RoleConfig) string {
	if rc == nil {
		return ""
	}
	if strings.TrimSpace(rc.ProviderID) != "" {
		return rc.ProviderID
	}
	return providers.Ref(list, rc.Provider, rc.BaseURL)
}

// effectiveRoleConfigForSession — эффективный конфиг роли текущей сессии
// (с учётом session-level model_change/thinking_level_change активной ветки).
func (a *fsApp) effectiveRoleConfigForSession() (roles.RoleConfig, string) {
	rc := sessionEffectiveRoleFor(a.rt, a.current)
	sid := ""
	if a.current != nil {
		sid = a.current.ID
	}
	return rc, sid
}

// sessionEffectiveRoleForSnapshot — эффективный RoleConfig выбранного агента сессии
// по уже снятому согласованному снимку настроек Runtime (session-level override
// активной ветки). nil-safe.
func sessionEffectiveRoleForSnapshot(rs app.RuntimeSettingsSnapshot, sess *storage.Session, store *storage.Store) roles.RoleConfig {
	if rs.Roles == nil {
		return roles.RoleConfig{}
	}
	role := rs.Primary
	sid := ""
	if sess != nil {
		if strings.TrimSpace(sess.Role) != "" {
			role = sess.Role
		}
		sid = sess.ID
	}
	return agent.EffectiveRoleConfig(rs.Roles, store, agent.RoleName(role), sid)
}

// sessionEffectiveRoleFor — эффективный RoleConfig выбранного агента сессии
// (session-level override активной ветки). nil-safe; настройки Runtime читаются
// согласованным снимком SnapshotSettings (не пересекается с self_config apply/PersistSettings).
func sessionEffectiveRoleFor(rt *app.Runtime, sess *storage.Session) roles.RoleConfig {
	if rt == nil {
		return roles.RoleConfig{}
	}
	return sessionEffectiveRoleForSnapshot(rt.SnapshotSettings(), sess, rt.Storage)
}

// sessionEffectiveModelFor — идентификатор провайдера и модель выбранного агента
// сессии; при отсутствии модели у роли — глобальный конфиг. Чистая функция для
// fullscreen-шапки/настроек и line-режима `/model`.
func sessionEffectiveModelFor(rt *app.Runtime, sess *storage.Session) (ref, model string) {
	if rt == nil {
		return "", ""
	}
	rs := rt.SnapshotSettings()
	list := agentProviderList(rt)
	rc := sessionEffectiveRoleForSnapshot(rs, sess, rt.Storage)
	if m := strings.TrimSpace(rc.Model); m != "" {
		return providerRefForConfig(list, &rc), m
	}
	return providers.Ref(list, rs.Config.Provider, rs.Config.BaseURL), rs.Config.Model
}

// sessionModelLabelFor — строка «провайдер/модель» выбранного агента сессии
// (единая реализация для fullscreen-хелпера, line `/model` и `/settings`).
func sessionModelLabelFor(rt *app.Runtime, sess *storage.Session) string {
	ref, model := sessionEffectiveModelFor(rt, sess)
	if strings.TrimSpace(model) == "" {
		return ""
	}
	if ref == "" {
		return model
	}
	return ref + "/" + model
}

// sessionProviderDisplayFor — отображаемое имя провайдера выбранного агента сессии
// (по ProviderID пресета, иначе по api/baseURL; без модели — глобальный конфиг).
func sessionProviderDisplayFor(rt *app.Runtime, sess *storage.Session) string {
	if rt == nil {
		return ""
	}
	rs := rt.SnapshotSettings()
	list := agentProviderList(rt)
	rc := sessionEffectiveRoleForSnapshot(rs, sess, rt.Storage)
	if strings.TrimSpace(rc.Model) == "" {
		return providerDisplayName(list, rs.Config.Provider, rs.Config.BaseURL)
	}
	if id := strings.TrimSpace(rc.ProviderID); id != "" {
		if p, ok := findProvider(list, id); ok {
			return p.Name
		}
	}
	return providerDisplayName(list, rc.Provider, rc.BaseURL)
}

// sessionEffectiveModel возвращает провайдера и модель выбранного агента текущей сессии
// (кэш по session|role|leaf, чтобы не читать ветку на каждый кадр).
func (a *fsApp) sessionEffectiveModel() (string, string) {
	if a == nil || a.rt == nil {
		return "", ""
	}
	// Один согласованный снимок настроек на кадр (не пересекается с self_config apply/PersistSettings).
	rs := a.rt.SnapshotSettings()
	rolesKey := fmt.Sprintf("%p", rs.Roles)
	key := rs.Primary + "||" + rolesKey
	if a.current != nil {
		key = a.current.ID + "|" + a.current.Role + "|" + a.current.LeafID + "|" + rolesKey
	}
	if a.effModelKey == key && a.effModelSet {
		return a.effModelRef, a.effModelName
	}
	rc := sessionEffectiveRoleForSnapshot(rs, a.current, a.rt.Storage)
	ref := ""
	if strings.TrimSpace(rc.Model) != "" {
		if id := strings.TrimSpace(rc.ProviderID); id != "" {
			ref = id
		} else {
			ref = a.providerRefFor(rc.Provider, rc.BaseURL)
		}
	} else {
		ref = a.providerRefFor(rs.Config.Provider, rs.Config.BaseURL)
	}
	a.effModelKey, a.effModelRef, a.effModelName, a.effModelSet = key, ref, rc.Model, true
	return ref, rc.Model
}

// sessionModelLabel — строка «провайдер/модель» выбранного агента текущей сессии.
func (a *fsApp) sessionModelLabel() string {
	return sessionModelLabelFor(a.rt, a.current)
}

// visibleProviders — провайдеры для меню провайдеров: без custom и пустого BaseURL.
func (a *fsApp) visibleProviders(list []providers.Provider) []providers.Provider {
	out := make([]providers.Provider, 0, len(list))
	for _, p := range list {
		if p.ID == "custom" || strings.TrimSpace(p.BaseURL) == "" {
			continue
		}
		out = append(out, p)
	}
	return out
}

// sortedProvidersForPicker — видимые провайдеры, подключённые (есть ключ в БД/env) выше
// остальных; внутри групп порядок каталога сохраняется.
func (a *fsApp) sortedProvidersForPicker(list []providers.Provider) []providers.Provider {
	visible := a.visibleProviders(list)
	return sortProvidersByConnected(visible, a.rt.ProviderKeyStatuses(visible))
}

// sortProvidersByConnected стабильно поднимает подключённых провайдеров наверх,
// используя уже посчитанную карту статусов (без повторного открытия ares.db).
func sortProvidersByConnected(visible []providers.Provider, statuses map[string]app.ProviderKeyStatus) []providers.Provider {
	rows := make([]providers.Provider, len(visible))
	copy(rows, visible)
	sort.SliceStable(rows, func(i, j int) bool {
		return statuses[rows[i].ID].Connected && !statuses[rows[j].ID].Connected
	})
	return rows
}

// providerStatusDesc — локализованная строка статуса провайдера без секретов:
// для ключа из БД — имя ключа и hint (…last4), для env-ключа — только имя переменной.
func (a *fsApp) providerStatusDesc(st app.ProviderKeyStatus) string {
	switch st.Source {
	case "db":
		return a.tr("tui.providers.statusDB", st.KeyName, st.Hint)
	case "env":
		return a.tr("tui.providers.statusEnv", st.EnvName)
	case "local":
		return a.tr("tui.providers.statusLocal")
	default:
		return a.tr("tui.providers.statusNone")
	}
}

// providersConnectedSummary считает подключённые провайдеры (ключ в БД или env) из видимых.
func (a *fsApp) providersConnectedSummary(list []providers.Provider) (connected, total int) {
	visible := a.visibleProviders(list)
	statuses := a.rt.ProviderKeyStatuses(visible)
	for _, p := range visible {
		if statuses[p.ID].Connected {
			connected++
		}
	}
	return connected, len(visible)
}

func findModel(p providers.Provider, id string) (providers.ModelInfo, bool) {
	for _, m := range p.Models {
		if m.ID == id {
			return m, true
		}
	}
	return providers.ModelInfo{}, false
}

// isCurrentDefaultModel сообщает, что модель providerID/modelID — текущая глобальная
// дефолтная модель (провайдер сопоставляется по api/base URL, как в /model).
func (a *fsApp) isCurrentDefaultModel(providerID, modelID string) bool {
	if a.rt == nil {
		return false
	}
	cfg := a.rt.Config
	p, ok := providers.MatchIn(a.providerList(), cfg.Provider, cfg.BaseURL)
	return ok && p.ID == providerID && cfg.Model == modelID
}

// openProvidersList — подменю «Providers» в /settings: Connect (подключение с проверкой
// ключа до сохранения), List (только подключённые провайдеры и их действия), Models
// (видимость моделей только подключённых провайдеров). Esc/Back → back (меню настроек).
func (a *fsApp) openProvidersList(back func()) {
	backToMenu := func() {
		if back != nil {
			back()
		}
	}
	nav := a.connectNavFor(back)
	items := []selectItem{
		{Label: a.tr("tui.providers.menu.connect"), Desc: a.tr("tui.providers.menu.connectDesc"), Value: "connect"},
		{Label: a.tr("tui.providers.menu.list"), Desc: a.tr("tui.providers.menu.listDesc"), Value: "list"},
		{Label: a.tr("tui.providers.menu.models"), Desc: a.tr("tui.providers.menu.modelsDesc"), Value: "models"},
		a.backItem(),
	}
	a.openSelect(a.tr("tui.settings.item.providers"), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			backToMenu()
			return
		}
		switch res.Value {
		case "connect":
			a.openConnectProviderPicker(nav)
		case "list":
			a.openConnectedProvidersPicker(nav.toMenu)
		case "models":
			a.openModelsProviderPicker(nav.toMenu)
		default:
			backToMenu()
		}
	})
}

// openProviderActions — меню действий одного провайдера.
func (a *fsApp) openProviderActions(providerID string, backToList func()) {
	p, ok := findProvider(a.providerList(), providerID)
	if !ok {
		if backToList != nil {
			backToList()
		}
		return
	}
	reopen := func() { a.openProviderActions(p.ID, backToList) }
	status := a.rt.ProviderKeyStatus(p)
	items := []selectItem{
		{Label: a.tr("tui.providers.setKey"), Desc: a.tr("tui.providers.setKeyDesc", a.providerStatusDesc(status)), Value: "key"},
		{Label: a.tr("tui.providers.probe"), Desc: a.tr("tui.providers.probeDesc"), Value: "probe"},
	}
	keys, err := a.rt.ProviderKeySummaries(p.ID)
	if err != nil {
		a.addError(err)
	}
	if len(keys) > 1 {
		items = append(items, selectItem{Label: a.tr("tui.providers.active"), Desc: a.tr("tui.providers.activeDesc", len(keys)), Value: "active"})
	}
	items = append(items,
		selectItem{Label: a.tr("tui.providers.models"), Desc: a.tr("tui.providers.modelsDesc"), Value: "models"},
		selectItem{Label: a.tr("tui.providers.useInSession"), Desc: a.tr("tui.providers.useInSessionDesc"), Value: "use"},
		selectItem{Label: a.tr("tui.providers.logout"), Desc: a.tr("tui.providers.logoutDesc"), Value: "logout"},
		a.backItem(),
	)
	a.openSelect(a.tr("tui.providers.actionsTitle", p.Name), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			if backToList != nil {
				backToList()
			}
			return
		}
		switch res.Value {
		case "key":
			a.promptSecretInput(a.tr("tui.providers.setKeyTitle", p.Name), a.tr("tui.providers.setKeyPrompt", p.Name), "", func(secret string) {
				if secret == "" {
					a.addError(errors.New(a.tr("tui.keys.emptySecret")))
					reopen()
					return
				}
				hint, err := a.rt.SaveProviderKey(p.ID, "", secret)
				if err != nil {
					a.addError(err)
					reopen()
					return
				}
				a.refreshContextStats()
				a.status = a.tr("tui.providers.keySaved", p.Name, hint)
				reopen()
			}, reopen)
		case "probe":
			a.openProviderProbeModelPicker(p.ID, reopen)
		case "active":
			a.openProviderActiveKeyPicker(p, reopen)
		case "models":
			a.openProviderModelsVisibility(p.ID, reopen)
		case "use":
			a.useProviderInSession(p, backToList)
		case "logout":
			summaries, err := a.rt.ProviderKeySummaries(p.ID)
			if err != nil {
				a.addError(err)
				reopen()
				return
			}
			if len(summaries) == 0 {
				st := a.rt.ProviderKeyStatus(p)
				if st.Source == "env" {
					a.openSelect(a.tr("tui.providers.logoutEnvTitle"), []selectItem{
						{Label: a.tr("tui.providers.envOnly", st.EnvName), Desc: st.EnvName, Value: "env"},
						a.backItem(),
					}, func(DialogResult) { reopen() })
					return
				}
				a.status = a.tr("tui.providers.notConnectedAlready")
				reopen()
				return
			}
			a.openConfirm(a.tr("tui.providers.logout"), a.tr("tui.providers.logoutQuestion", p.Name, len(summaries)), func(r DialogResult) {
				if r.Value != "yes" {
					reopen()
					return
				}
				if _, err := a.rt.DisconnectProvider(p.ID); err != nil {
					a.addError(err)
					reopen()
					return
				}
				a.refreshContextStats()
				a.status = a.tr("tui.providers.logoutDone", p.Name)
				reopen()
			})
		}
	})
}

// openProviderActiveKeyPicker — выбор активного сохранённого ключа провайдера.
func (a *fsApp) openProviderActiveKeyPicker(p providers.Provider, reopen func()) {
	keys, err := a.rt.ProviderKeySummaries(p.ID)
	if err != nil {
		a.addError(err)
		reopen()
		return
	}
	if len(keys) == 0 {
		reopen()
		return
	}
	items := make([]selectItem, 0, len(keys)+1)
	for _, k := range keys {
		label := k.Name
		if k.Active {
			label = a.tr("tui.keys.activePrefix") + k.Name
		}
		items = append(items, selectItem{Label: label, Desc: k.Hint, Value: "key:" + k.Name})
	}
	items = append(items, a.backItem())
	a.openSelect(a.tr("tui.providers.active"), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			reopen()
			return
		}
		name, ok := strings.CutPrefix(res.Value, "key:")
		if !ok {
			reopen()
			return
		}
		if err := a.rt.SetActiveProviderKeyFor(p.ID, name); err != nil {
			a.addError(err)
			reopen()
			return
		}
		a.refreshContextStats()
		a.status = a.tr("tui.keys.activated", name)
		reopen()
	})
}

// useProviderInSession — выбрать модель провайдера для текущей сессии (как /model:
// PersistSettings + запись model_change в активную ветку сессии).
func (a *fsApp) useProviderInSession(p providers.Provider, backToList func()) {
	reopen := func() { a.openProviderActions(p.ID, backToList) }
	if a.running {
		a.status = a.tr("tui.fs.busy")
		return
	}
	if a.current == nil {
		a.status = a.tr("tui.session.noSession")
		return
	}
	models := providers.SortModelsByID(providers.FilterModels(a.rt.SnapshotSettings().Config.ScopedModels, p.ID, p.Models))
	hidden := a.rt.HiddenModelsSet()
	items := make([]selectItem, 0, len(models))
	for _, m := range models {
		if providers.ModelHiddenForPicker(p, m, hidden) {
			continue
		}
		items = append(items, selectItem{Label: m.ID, Desc: modelItemDesc(a.lang, p.Name, p, m, false), Value: m.ID})
	}
	if len(items) == 0 {
		for _, m := range models {
			items = append(items, selectItem{Label: m.ID, Desc: modelItemDesc(a.lang, p.Name, p, m, false), Value: m.ID})
		}
	}
	if len(items) == 0 {
		a.addError(errors.New(a.tr("tui.providers.noModels")))
		reopen()
		return
	}
	a.openSelect(a.tr("tui.dlg.model.title"), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" {
			reopen()
			return
		}
		provider, m, err := persistModelPreset(a.rt, p, res.Value)
		if err != nil {
			a.addError(err)
			reopen()
			return
		}
		a.recordModelChangeValues(p.API, m, p.BaseURL)
		text := a.withRoleWarning(a.tr("tui.model.selected", provider, m), "model", "provider", "base_url")
		a.status = text
		a.addBlock(block{kind: blockPlain, text: text})
		reopen()
	})
}

// openProviderModelsVisibility — экран скрытия/показа моделей провайдера в пикерах.
func (a *fsApp) openProviderModelsVisibility(providerID string, backToProvider func()) {
	p, ok := findProvider(a.providerList(), providerID)
	if !ok {
		if backToProvider != nil {
			backToProvider()
		}
		return
	}
	reopen := func() { a.openProviderModelsVisibility(p.ID, backToProvider) }
	hiddenSet := a.rt.HiddenModelsSet()
	// Маркер fallback для выбранного агента (/settings → Fallback; по умолчанию primary).
	fbAgent := ""
	var fbChain []string
	if a.rt.Roles != nil {
		if agent := a.fallbackAgentName(); agent != "" {
			if rc := a.rt.Roles.Role(agent); rc != nil {
				fbAgent, fbChain = agent, rc.FallbackModels
			}
		}
	}
	allIDs := make([]string, 0, len(p.Models))
	items := []selectItem{
		{Label: a.tr("tui.providers.modelsRefresh"), Desc: a.tr("tui.providers.modelsRefreshDesc"), Value: "refresh"},
		{Label: a.tr("tui.providers.modelsHideAll"), Desc: a.tr("tui.providers.modelsHideAllDesc"), Value: "hide_all"},
		{Label: a.tr("tui.providers.modelsShowAll"), Desc: a.tr("tui.providers.modelsShowAllDesc"), Value: "show_all"},
	}
	for _, m := range providers.SortModelsByID(p.Models) {
		allIDs = append(allIDs, m.ID)
		desc := a.tr("tui.providers.modelVisible")
		if m.Hidden {
			desc = a.tr("tui.providers.modelHiddenInFile")
		} else if hiddenSet[p.ID+"/"+m.ID] {
			desc = a.tr("tui.providers.modelHidden")
		}
		if a.isCurrentDefaultModel(p.ID, m.ID) {
			desc = a.tr("tui.model.current") + " · " + desc
		}
		if fbAgent != "" && fallbackChainContains(fbChain, p.ID+"/"+m.ID, m.ID) {
			desc = desc + " · " + a.tr("tui.providers.modelInFallback", fbAgent)
		}
		items = append(items, selectItem{Label: m.ID, Desc: desc, Value: "m:" + m.ID})
	}
	items = append(items, a.backItem())
	a.openSelect(a.tr("tui.providers.modelsVisibilityTitle", p.Name), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			if backToProvider != nil {
				backToProvider()
			}
			return
		}
		switch {
		case res.Value == "refresh":
			a.startProviderModelsRefresh(p, reopen)
			reopen()
		case res.Value == "hide_all":
			if err := a.rt.SetProviderModelsHidden(p.ID, allIDs, true); err != nil {
				a.addError(err)
				reopen()
				return
			}
			a.status = a.tr("tui.settings.saved", a.tr("tui.providers.models"))
			reopen()
		case res.Value == "show_all":
			if err := a.rt.SetProviderModelsHidden(p.ID, allIDs, false); err != nil {
				a.addError(err)
				reopen()
				return
			}
			a.status = a.tr("tui.settings.saved", a.tr("tui.providers.models"))
			reopen()
		case strings.HasPrefix(res.Value, "m:"):
			mid := strings.TrimPrefix(res.Value, "m:")
			m, found := findModel(p, mid)
			if !found {
				reopen()
				return
			}
			a.openProviderModelActions(p, m, reopen)
		default:
			reopen()
		}
	})
}

// openProviderModelActions — действия над моделью в экране видимости провайдера:
// «сделать моделью по умолчанию» (глобальные ARES_PROVIDER/ARES_BASE_URL/ARES_MODEL, как
// /model) и скрыть/показать модель в пикерах. Скрыть/показать доступно и для скрытых
// (UI) моделей; «сделать по умолчанию» — только для подключённого провайдера и видимой
// модели; модель, скрытая в models.json (hidden: true), только показывает пояснение.
func (a *fsApp) openProviderModelActions(p providers.Provider, m providers.ModelInfo, reopen func()) {
	if m.Hidden {
		a.status = a.tr("tui.providers.modelHiddenFileNote")
		reopen()
		return
	}
	hiddenSet := a.rt.HiddenModelsSet()
	visible := !hiddenSet[p.ID+"/"+m.ID]
	currentDefault := a.isCurrentDefaultModel(p.ID, m.ID)
	// Действия fallback применяются к выбранному в /settings → Fallback агенту
	// (по умолчанию — primary-агент).
	fbAgent := ""
	var fbChain []string
	var fbPrimaryPreset, fbPrimaryModel string
	if a.rt.Roles != nil {
		if agent := a.fallbackAgentName(); agent != "" {
			if rc := a.rt.Roles.Role(agent); rc != nil {
				fbAgent, fbChain = agent, rc.FallbackModels
				fbPrimaryPreset, fbPrimaryModel = a.agentPrimaryPresetAndModel(agent)
			}
		}
	}
	spec := p.ID + "/" + m.ID
	inChain := fbAgent != "" && fallbackChainContains(fbChain, spec, m.ID)
	isPrimaryModel := fbAgent != "" && m.ID == fbPrimaryModel && (fbPrimaryPreset == "" || p.ID == fbPrimaryPreset)
	items := make([]selectItem, 0, 4)
	if visible && a.rt.ProviderKeyStatus(p).Connected {
		desc := a.tr("tui.providers.modelMakeDefaultDesc")
		if currentDefault {
			desc = a.tr("tui.model.current")
		}
		items = append(items, selectItem{Label: a.tr("tui.providers.modelMakeDefault"), Desc: desc, Value: "default"})
	}
	if visible && fbAgent != "" {
		if inChain {
			items = append(items, selectItem{Label: a.tr("tui.providers.modelFallbackRemove"), Desc: a.tr("tui.providers.modelFallbackRemoveDesc", fbAgent), Value: "fb_remove"})
		} else if !isPrimaryModel {
			items = append(items, selectItem{Label: a.tr("tui.providers.modelFallbackAdd"), Desc: a.tr("tui.providers.modelFallbackAddDesc", fbAgent), Value: "fb_add"})
		}
	}
	if visible {
		items = append(items, selectItem{Label: a.tr("tui.providers.modelHideAction"), Desc: a.tr("tui.providers.modelHideActionDesc"), Value: "hide"})
	} else {
		items = append(items, selectItem{Label: a.tr("tui.providers.modelShowAction"), Desc: a.tr("tui.providers.modelShowActionDesc"), Value: "show"})
	}
	items = append(items, a.backItem())
	a.openSelect(a.tr("tui.providers.modelActionsTitle", m.ID), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			reopen()
			return
		}
		switch res.Value {
		case "default":
			provider, model, err := persistModelPreset(a.rt, p, m.ID)
			if err != nil {
				a.addError(err)
				reopen()
				return
			}
			a.recordModelChange()
			text := a.withRoleWarning(a.tr("tui.model.selected", provider, model), "model", "provider", "base_url")
			a.status = text
			a.addBlock(block{kind: blockPlain, text: text})
			a.openDefaultModelEffortPicker(reopen)
		case "fb_add":
			if fbAgent == "" {
				reopen()
				return
			}
			chain := append(append([]string(nil), fbChain...), spec)
			if len(chain) > maxFallbackModels {
				a.addError(errors.New(a.tr("tui.fallback.full", maxFallbackModels)))
				reopen()
				return
			}
			a.saveAgentFallback(fbAgent, chain, reopen)
		case "fb_remove":
			if fbAgent == "" {
				reopen()
				return
			}
			filtered := make([]string, 0, len(fbChain))
			for _, raw := range fbChain {
				base := fallbackSpecBase(raw)
				if base == spec || (!strings.Contains(base, "/") && base == m.ID) {
					continue
				}
				filtered = append(filtered, raw)
			}
			a.saveAgentFallback(fbAgent, filtered, reopen)
		case "hide", "show":
			if err := a.rt.SetProviderModelsHidden(p.ID, []string{m.ID}, res.Value == "hide"); err != nil {
				a.addError(err)
				reopen()
				return
			}
			a.status = a.tr("tui.settings.saved", a.tr("tui.providers.models"))
			reopen()
		default:
			reopen()
		}
	})
}
