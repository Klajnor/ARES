package tui

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"ares/internal/providers"
	"ares/internal/roles"
)

// maxFallbackModels — максимум резервных моделей в цепочке fallback агента (как в
// roles.ResolveFallbackModels / agents.json: максимум 8).
const maxFallbackModels = 8

// fallbackAgentName — агент, к которому применяются действия fallback: выбранный в
// экране /settings → Fallback (fsApp.fallbackAgent), иначе primary-агент; "" — нет.
func (a *fsApp) fallbackAgentName() string {
	if a == nil || a.rt == nil || a.rt.Roles == nil {
		return ""
	}
	if name, rc, ok := resolveAgentRole(a.rt.Roles, a.fallbackAgent); ok && rc != nil {
		return name
	}
	if p := strings.TrimSpace(a.rt.Roles.Primary); p != "" && a.rt.Roles.Role(p) != nil {
		return p
	}
	return ""
}

// fallbackSpecBase — спецификация fallback без суффикса "#effort" (trim).
func fallbackSpecBase(spec string) string {
	spec = strings.TrimSpace(spec)
	if i := strings.LastIndex(spec, "#"); i >= 0 {
		spec = spec[:i]
	}
	return strings.TrimSpace(spec)
}

// fallbackChainContains сообщает, есть ли в цепочке fallback модель spec
// ("preset/model") или короткая спецификация "model" (без "/") для modelID.
func fallbackChainContains(chain []string, spec, modelID string) bool {
	for _, raw := range chain {
		base := fallbackSpecBase(raw)
		if base == spec {
			return true
		}
		if !strings.Contains(base, "/") && base == modelID {
			return true
		}
	}
	return false
}

// agentEffectiveModel — эффективная модель агента: явная модель агента, иначе
// глобальная модель по умолчанию.
func (a *fsApp) agentEffectiveModel(agentName string) (provider, baseURL, model string) {
	cfg := a.rt.Config
	if rc := a.rt.Roles.Role(agentName); rc != nil && strings.TrimSpace(rc.Model) != "" {
		return rc.Provider, rc.BaseURL, rc.Model
	}
	return cfg.Provider, cfg.BaseURL, cfg.Model
}

// agentPrimaryPresetAndModel — пресет (ID из каталога; "" — не сопоставлен) и ID
// основной модели агента. Основную модель агента не предлагаем в fallback: runtime
// её пропускает как совпадающую с основной.
func (a *fsApp) agentPrimaryPresetAndModel(agentName string) (presetID, model string) {
	prov, base, model := a.agentEffectiveModel(agentName)
	if p, ok := providers.MatchIn(a.providerList(), prov, base); ok {
		return p.ID, model
	}
	return "", model
}

// openFallbackScreen — /settings → Fallback: выбор агента (primary первым), затем
// экран редактирования цепочки его резервных моделей.
func (a *fsApp) openFallbackScreen(back func()) {
	toBack := func() {
		if back != nil {
			back()
		}
	}
	if a.rt == nil || a.rt.Roles == nil || len(a.rt.Roles.Order) == 0 {
		a.addBlock(block{kind: blockError, text: a.tr("tui.agent.none")})
		toBack()
		return
	}
	list := a.providerList()
	primary := strings.TrimSpace(a.rt.Roles.Primary)
	names := make([]string, 0, len(a.rt.Roles.Order))
	if primary != "" && a.rt.Roles.Role(primary) != nil {
		names = append(names, primary)
	}
	for _, n := range a.rt.Roles.Order {
		if n == primary {
			continue
		}
		names = append(names, n)
	}
	selected := a.fallbackAgentName()
	items := make([]selectItem, 0, len(names)+1)
	for _, n := range names {
		rc := a.rt.Roles.Role(n)
		if rc == nil {
			continue
		}
		label := rc.Name
		if label == "" {
			label = n
		}
		if n == selected {
			label = "✓ " + label
		}
		desc := agentSettingsRowDesc(rc, list, a.lang) + " · " + a.tr("tui.fallback.agentDesc", len(rc.FallbackModels))
		items = append(items, selectItem{Label: label, Desc: desc, Value: "agent:" + n})
	}
	items = append(items, a.backItem())
	a.openSelect(a.tr("tui.fallback.agentsTitle"), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			toBack()
			return
		}
		name, ok := strings.CutPrefix(res.Value, "agent:")
		if !ok {
			toBack()
			return
		}
		a.openFallbackEditor(name, back)
	})
}

// openFallbackEditor — экран цепочки резервных моделей агента: позиции, добавление
// (пикер подключённых/видимых моделей), действия выбранной позиции (вверх/вниз/удалить).
func (a *fsApp) openFallbackEditor(agentName string, back func()) {
	a.fallbackAgent = agentName
	reopen := func() { a.openFallbackEditor(agentName, back) }
	rc := a.rt.Roles.Role(agentName)
	if rc == nil {
		a.openFallbackScreen(back)
		return
	}
	chain := append([]string(nil), rc.FallbackModels...)
	items := make([]selectItem, 0, len(chain)+2)
	for i, spec := range chain {
		items = append(items, selectItem{
			Label: fmt.Sprintf("%d. %s", i+1, spec),
			Desc:  a.tr("tui.fallback.itemDesc", i+1, len(chain)),
			Value: "item:" + strconv.Itoa(i),
		})
	}
	addDesc := a.tr("tui.fallback.addDesc")
	if len(chain) >= maxFallbackModels {
		addDesc = a.tr("tui.fallback.fullDesc", maxFallbackModels)
	}
	items = append(items, selectItem{Label: a.tr("tui.fallback.add"), Desc: addDesc, Value: "add"})
	items = append(items, a.backItem())
	a.openSelect(a.tr("tui.fallback.title", agentName), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			a.openFallbackScreen(back)
			return
		}
		if res.Value == "add" {
			if len(chain) >= maxFallbackModels {
				a.addError(errors.New(a.tr("tui.fallback.full", maxFallbackModels)))
				reopen()
				return
			}
			a.openFallbackModelPicker(agentName, back)
			return
		}
		if rest, ok := strings.CutPrefix(res.Value, "item:"); ok {
			if idx, err := strconv.Atoi(rest); err == nil && idx >= 0 && idx < len(chain) {
				a.openFallbackItemActions(agentName, idx, back)
				return
			}
		}
		reopen()
	})
	if d, ok := a.dlg.(*selectDialog); ok {
		if len(chain) == 0 {
			d.bodyLines = WordWrap(a.tr("tui.fallback.empty"), 68)
		} else {
			d.bodyLines = WordWrap(a.tr("tui.fallback.hint"), 68)
		}
	}
}

// openFallbackItemActions — действия над выбранной позицией цепочки fallback:
// переместить вверх/вниз, удалить, назад.
func (a *fsApp) openFallbackItemActions(agentName string, idx int, back func()) {
	reopen := func() { a.openFallbackEditor(agentName, back) }
	rc := a.rt.Roles.Role(agentName)
	if rc == nil || idx < 0 || idx >= len(rc.FallbackModels) {
		reopen()
		return
	}
	chain := append([]string(nil), rc.FallbackModels...)
	spec := chain[idx]
	items := make([]selectItem, 0, 4)
	if idx > 0 {
		items = append(items, selectItem{Label: a.tr("tui.fallback.moveUp"), Desc: a.tr("tui.fallback.moveUpDesc"), Value: "up"})
	}
	if idx < len(chain)-1 {
		items = append(items, selectItem{Label: a.tr("tui.fallback.moveDown"), Desc: a.tr("tui.fallback.moveDownDesc"), Value: "down"})
	}
	items = append(items, selectItem{Label: a.tr("tui.fallback.remove"), Desc: a.tr("tui.fallback.removeDesc"), Value: "remove"})
	items = append(items, a.backItem())
	a.openSelect(a.tr("tui.fallback.itemActionsTitle", spec), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			reopen()
			return
		}
		switch res.Value {
		case "up":
			if idx <= 0 {
				reopen()
				return
			}
			chain[idx-1], chain[idx] = chain[idx], chain[idx-1]
		case "down":
			if idx >= len(chain)-1 {
				reopen()
				return
			}
			chain[idx], chain[idx+1] = chain[idx+1], chain[idx]
		case "remove":
			chain = append(chain[:idx:idx], chain[idx+1:]...)
		default:
			reopen()
			return
		}
		a.saveAgentFallback(agentName, chain, reopen)
	})
}

// openFallbackModelPicker — пикер модели для добавления в fallback: только
// подключённые провайдеры и видимые модели (как Default model//model), без
// дублей и без основной модели самого агента.
func (a *fsApp) openFallbackModelPicker(agentName string, back func()) {
	reopen := func() { a.openFallbackEditor(agentName, back) }
	rc := a.rt.Roles.Role(agentName)
	if rc == nil {
		reopen()
		return
	}
	connected, _ := a.connectedVisibleProviders()
	list := a.providerList()
	cfg := a.rt.Config
	hidden := a.rt.HiddenModelsSet()
	primaryPreset, primaryModel := a.agentPrimaryPresetAndModel(agentName)
	items := make([]selectItem, 0, 24)
	for _, p := range connected {
		for _, m := range providers.SortModelsByID(providers.FilterModels(cfg.ScopedModels, p.ID, p.Models)) {
			if providers.ModelHiddenForPicker(p, m, hidden) {
				continue
			}
			spec := p.ID + "/" + m.ID
			if fallbackChainContains(rc.FallbackModels, spec, m.ID) {
				continue
			}
			if m.ID == primaryModel && (primaryPreset == "" || p.ID == primaryPreset) {
				continue
			}
			items = append(items, selectItem{
				Label: m.ID,
				Desc:  modelItemDesc(a.lang, p.Name, p, m, false),
				Value: "preset/" + p.ID + "/" + m.ID,
			})
		}
	}
	if len(items) == 0 {
		a.status = a.tr("tui.fallback.noModels")
		reopen()
		return
	}
	items = append(items, a.backItem())
	a.openSelect(a.tr("tui.fallback.addTitle", agentName), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			reopen()
			return
		}
		rest, ok := strings.CutPrefix(res.Value, "preset/")
		if !ok {
			reopen()
			return
		}
		pid, model, _ := strings.Cut(rest, "/")
		p, found := findProvider(list, pid)
		if !found || model == "" {
			reopen()
			return
		}
		chain := append(append([]string(nil), rc.FallbackModels...), p.ID+"/"+model)
		if len(chain) > maxFallbackModels {
			a.addError(errors.New(a.tr("tui.fallback.full", maxFallbackModels)))
			reopen()
			return
		}
		a.saveAgentFallback(agentName, chain, reopen)
	})
}

// saveAgentFallback — запись цепочки fallback в agents.json (roles.SetAgentFallback),
// reload ролей (PersistSettings(nil,nil)) с откатом файла при ошибке и проверкой
// потери primary-роли (как saveAgentModelBack). Fallback не меняет модель сессии,
// поэтому session-level overrides не сбрасываются.
func (a *fsApp) saveAgentFallback(agentName string, fallback []string, back func()) {
	toBack := func() {
		if back != nil {
			back()
		}
	}
	path, err := a.agentsFilePath()
	if err != nil {
		a.addError(err)
		toBack()
		return
	}
	backup, berr := backupAgentsFile(path)
	if berr != nil {
		a.addError(berr)
		toBack()
		return
	}
	if err := roles.SetAgentFallback(path, agentName, fallback); err != nil {
		a.addError(err)
		toBack()
		return
	}
	if err := a.rt.PersistSettings(nil, nil); err != nil {
		backup.restore()
		a.addError(err)
		toBack()
		return
	}
	if a.current != nil {
		role := currentSessionRole(a.rt, a.current)
		if !a.rt.Roles.IsPrimaryRole(role) {
			backup.restore()
			if rerr := a.rt.PersistSettings(nil, nil); rerr != nil {
				a.addError(rerr)
			}
			a.addError(errors.New(a.tr("tui.agent.reloadLostRole", role)))
			toBack()
			return
		}
	}
	a.refreshContextStats()
	a.manageStatusOK(a.tr("tui.fallback.saved", agentName, len(fallback)))
	toBack()
}
