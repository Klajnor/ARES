package tui

import (
	"errors"
	"os"
	"strings"

	"ares/internal/app"
	"ares/internal/config"
	"ares/internal/fsutil"
	"ares/internal/i18n"
	"ares/internal/providers"
	"ares/internal/roles"
	"ares/internal/storage"
)

func currentSessionRole(rt *app.Runtime, current *storage.Session) string {
	if current != nil && strings.TrimSpace(current.Role) != "" {
		return current.Role
	}
	if rt != nil {
		return rt.SnapshotSettings().Primary
	}
	return ""
}

func resolveAgentRole(rolesCfg *roles.Config, raw string) (name string, rc *roles.RoleConfig, ok bool) {
	raw = strings.TrimSpace(raw)
	if rolesCfg == nil || raw == "" {
		return "", nil, false
	}
	if rc := rolesCfg.Role(raw); rc != nil {
		return raw, rc, true
	}
	for _, n := range rolesCfg.Order {
		if strings.EqualFold(n, raw) {
			return n, rolesCfg.Role(n), true
		}
	}
	return "", nil, false
}

func primaryAgentNames(rolesCfg *roles.Config) string {
	if rolesCfg == nil {
		return ""
	}
	agents := rolesCfg.PrimaryAgents()
	names := make([]string, 0, len(agents))
	for _, rc := range agents {
		names = append(names, rc.Name)
	}
	return strings.Join(names, ", ")
}

func agentModelText(rc *roles.RoleConfig, list []providers.Provider, lang string) string {
	if rc == nil || strings.TrimSpace(rc.Model) == "" {
		return i18n.T(lang, "tui.agent.inherit")
	}
	provider := strings.TrimSpace(rc.Provider)
	if provider == "" {
		return rc.Model
	}
	provider = providerRef(list, provider, rc.BaseURL)
	return i18n.T(lang, "tui.agent.modelFormat", provider, rc.Model)
}

func agentModelEffortText(rc *roles.RoleConfig, list []providers.Provider, lang string) string {
	model := agentModelText(rc, list, lang)
	if rc == nil || strings.TrimSpace(rc.ReasoningEffort) == "" {
		return model
	}
	return i18n.T(lang, "tui.agent.modelEffortFormat", model, thinkingLabel(rc.ReasoningEffort, lang))
}

func agentDialogDesc(rc *roles.RoleConfig, list []providers.Provider, lang string) string {
	parts := []string{agentModelEffortText(rc, list, lang)}
	if rc != nil && strings.TrimSpace(rc.Description) != "" {
		parts = append(parts, fsutil.CutRunes(cleanSingleLine(rc.Description), 80))
	}
	return strings.Join(parts, " · ")
}

func agentSettingsRowDesc(rc *roles.RoleConfig, list []providers.Provider, lang string) string {
	mode := ""
	if rc != nil {
		mode = rc.Mode
	}
	effort := i18n.T(lang, "tui.agent.effortUnset")
	if rc != nil && strings.TrimSpace(rc.ReasoningEffort) != "" {
		effort = thinkingLabel(rc.ReasoningEffort, lang)
	}
	parts := []string{mode, agentModelText(rc, list, lang), effort}
	if rc != nil && strings.TrimSpace(rc.Description) != "" {
		parts = append(parts, fsutil.CutRunes(cleanSingleLine(rc.Description), 80))
	}
	return strings.Join(parts, " · ")
}

// agentProviderList — список провайдеров для строк «провайдер/модель» без показа ошибок
// models.json: при ошибке загрузки используются встроенные пресеты.
func agentProviderList(rt *app.Runtime) []providers.Provider {
	if rt == nil {
		return providers.Presets()
	}
	list, err := providers.Load(rt.SettingsDir)
	if err != nil {
		return providers.Presets()
	}
	return list
}

func agentListTextFor(rt *app.Runtime, current *storage.Session, lang string) string {
	if rt == nil || rt.Roles == nil {
		return i18n.T(lang, "tui.agent.none")
	}
	list := agentProviderList(rt)
	agents := rt.Roles.PrimaryAgents()
	lines := []string{i18n.T(lang, "tui.agent.listHeader", len(agents))}
	if len(agents) == 0 {
		lines = append(lines, "  "+i18n.T(lang, "tui.agent.none"))
		return strings.Join(lines, "\n")
	}
	cur := currentSessionRole(rt, current)
	for _, rc := range agents {
		mark := "  "
		if rc.Name == cur {
			mark = "* "
		}
		line := mark + rc.Name + " — " + agentModelEffortText(rc, list, lang)
		if strings.TrimSpace(rc.Description) != "" {
			line += " · " + fsutil.CutRunes(cleanSingleLine(rc.Description), 80)
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

// cmdAgent — /agent [list | <name>] в полноэкранном TUI.
func (a *fsApp) cmdAgent(arg string) {
	if a.running {
		a.status = a.tr("tui.fs.busy")
		return
	}
	arg = strings.TrimSpace(arg)
	if arg == "" {
		a.openAgentDialog()
		return
	}
	if strings.EqualFold(arg, "list") {
		a.openInfo(a.tr("tui.dlg.agent.title"), agentListTextFor(a.rt, a.current, a.lang))
		return
	}
	a.switchSessionAgent(arg)
}

// switchSessionAgent переключает агента текущей сессии (Session.Role).
func (a *fsApp) switchSessionAgent(raw string) bool {
	if a.running {
		a.status = a.tr("tui.fs.busy")
		return false
	}
	if a.rt == nil || a.rt.Roles == nil {
		a.addBlock(block{kind: blockError, text: a.tr("tui.agent.none")})
		return false
	}
	name, _, ok := resolveAgentRole(a.rt.Roles, raw)
	if !ok {
		a.addBlock(block{kind: blockError, text: a.tr("tui.agent.notFound", strings.TrimSpace(raw), primaryAgentNames(a.rt.Roles))})
		return false
	}
	if !a.rt.Roles.IsPrimaryRole(name) {
		a.addBlock(block{kind: blockError, text: a.tr("tui.agent.notPrimary", name, primaryAgentNames(a.rt.Roles))})
		return false
	}
	if a.current == nil {
		a.ensureSession()
	}
	if a.current == nil {
		a.addBlock(block{kind: blockError, text: a.tr("tui.session.noSession")})
		return false
	}
	if a.current.Role != name {
		updated, err := a.rt.SwitchSessionAgent(a.current.ID, name)
		if err != nil {
			a.addError(err)
			return false
		}
		a.current = updated
		a.refreshContextStats()
	}
	text := a.tr("tui.agent.switched", name)
	a.status = text
	a.addBlock(block{kind: blockPlain, text: text})
	return true
}

// openAgentDialog — главный диалог выбора агента сессии (/agent, Shift+Tab).
func (a *fsApp) openAgentDialog() {
	if a.running {
		a.status = a.tr("tui.fs.busy")
		return
	}
	if a.rt == nil || a.rt.Roles == nil {
		a.addBlock(block{kind: blockError, text: a.tr("tui.agent.none")})
		return
	}
	agents := a.rt.Roles.PrimaryAgents()
	if len(agents) == 0 {
		a.addBlock(block{kind: blockError, text: a.tr("tui.agent.none")})
		return
	}
	cur := currentSessionRole(a.rt, a.current)
	list := a.providerList()
	items := make([]selectItem, 0, len(agents)+2)
	for _, rc := range agents {
		label := rc.Name
		if rc.Name == cur {
			label = "✓ " + label
		}
		items = append(items, selectItem{
			Label: label,
			Desc:  agentDialogDesc(rc, list, a.lang),
			Value: "agent:" + rc.Name,
		})
	}
	items = append(items,
		selectItem{Label: a.tr("tui.agent.settings"), Desc: a.tr("tui.agent.settingsDesc"), Value: "settings"},
		selectItem{Label: a.tr("tui.session.action.close"), Desc: a.tr("tui.session.action.closeDesc"), Value: ""},
	)
	a.openSelect(a.tr("tui.dlg.agent.title"), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" {
			return
		}
		if res.Value == "settings" {
			a.openAgentSettingsList()
			return
		}
		if name, ok := strings.CutPrefix(res.Value, "agent:"); ok {
			a.switchSessionAgent(name)
		}
	})
}

// openAgentSettingsList — все настроенные агенты (включая hidden/subagent).
// Вход из /agent: возврат по Back открывает диалог агента сессии.
func (a *fsApp) openAgentSettingsList() {
	a.openAgentSettingsListBack(func() { a.openAgentDialog() })
}

// openAgentSettingsListBack — список агентов с произвольным возвратом (из /settings → Agents).
func (a *fsApp) openAgentSettingsListBack(back func()) {
	if a.rt == nil || a.rt.Roles == nil {
		a.addBlock(block{kind: blockError, text: a.tr("tui.agent.none")})
		return
	}
	list := a.providerList()
	items := make([]selectItem, 0, len(a.rt.Roles.Order)+1)
	for _, name := range a.rt.Roles.Order {
		rc := a.rt.Roles.Role(name)
		if rc == nil {
			continue
		}
		items = append(items, selectItem{
			Label: rc.Name,
			Desc:  agentSettingsRowDesc(rc, list, a.lang),
			Value: "agent:" + rc.Name,
		})
	}
	items = append(items, selectItem{Label: a.tr("tui.agent.add"), Desc: a.tr("tui.agent.addDesc"), Value: "add"})
	items = append(items, a.backItem())
	a.openSelect(a.tr("tui.dlg.agent.settings.title"), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			if back != nil {
				back()
			}
			return
		}
		if res.Value == "add" {
			a.openAddAgentStepID(newAgentFlow{}, func() { a.openAgentSettingsListBack(back) })
			return
		}
		if name, ok := strings.CutPrefix(res.Value, "agent:"); ok {
			a.openAgentActionsBack(name, func() { a.openAgentSettingsListBack(back) })
		}
	})
}

// openAgentActions — действия над агентом в настройках.
func (a *fsApp) openAgentActions(agentName string) {
	a.openAgentActionsBack(agentName, func() { a.openAgentSettingsList() })
}

// openAgentActionsBack — действия над агентом с произвольным возвратом к списку.
func (a *fsApp) openAgentActionsBack(agentName string, backToList func()) {
	reopen := func() { a.openAgentActionsBack(agentName, backToList) }
	items := []selectItem{
		{Label: a.tr("tui.agent.modelEffort"), Desc: a.tr("tui.agent.modelEffortDesc"), Value: "model"},
		{Label: a.tr("tui.agent.systemPrompt"), Desc: a.agentSystemPromptDesc(agentName), Value: "system"},
		{Label: a.tr("tui.agent.permissions"), Desc: a.agentPermissionsDesc(agentName), Value: "permissions"},
		{Label: a.tr("tui.agent.resetModel"), Desc: a.tr("tui.agent.resetModelDesc"), Value: "reset"},
	}
	if !roles.IsBuiltinAgent(agentName) {
		items = append(items, selectItem{Label: a.tr("tui.agent.delete"), Desc: a.tr("tui.agent.deleteDesc"), Value: "delete"})
	}
	items = append(items, a.backItem())
	a.openSelect(a.tr("tui.dlg.agent.actions.title", agentName), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			if backToList != nil {
				backToList()
			}
			return
		}
		switch res.Value {
		case "model":
			a.openAgentModelPickerBack(agentName, reopen)
		case "system":
			a.openAgentSystemPromptMenu(agentName, reopen)
		case "permissions":
			a.openAgentPermissionsView(agentName, reopen)
		case "reset":
			a.saveAgentModelBack(agentName, "", "", reopen)
		case "delete":
			a.confirmDeleteAgent(agentName, reopen, backToList)
		}
	})
}

// agentModelPickerItems строит список моделей для агента: «Default (inherit)» + только
// модели подключённых видимых провайдеров и только видимые модели (те же правила, что
// Default model//model: connectedVisibleProviders, ARES_SCOPED_MODELS, ui_hidden_models,
// hidden в models.json). Текущая эффективная модель агента помечается «current».
func (a *fsApp) agentModelPickerItems(agentName string) []selectItem {
	items := []selectItem{{
		Label: a.tr("tui.agent.modelInherit"),
		Desc:  a.tr("tui.agent.modelInheritDesc"),
		Value: "inherit",
	}}
	connected, _ := a.connectedVisibleProviders()
	list := a.providerList()
	cfg := a.rt.Config
	hiddenSet := a.rt.HiddenModelsSet()
	// Текущая эффективная модель агента (явная модель агента, иначе глобальная) — для
	// пометки «current» в описании, если модель видима и её провайдер подключён.
	prov, base, curModel := a.agentEffectiveModel(agentName)
	matchPreset, hasMatch := providers.MatchIn(list, prov, base)
	for _, p := range connected {
		for _, m := range providers.SortModelsByID(providers.FilterModels(cfg.ScopedModels, p.ID, p.Models)) {
			if providers.ModelHiddenForPicker(p, m, hiddenSet) {
				continue
			}
			current := hasMatch && matchPreset.ID == p.ID && m.ID == curModel
			items = append(items, selectItem{
				Label: m.ID,
				Desc:  modelItemDesc(a.lang, p.Name, p, m, current),
				Value: "preset/" + p.ID + "/" + m.ID,
			})
		}
	}
	return items
}

// openAgentModelPicker — список моделей агента («Default (inherit)» + модели подключённых
// провайдеров и видимых моделей).
func (a *fsApp) openAgentModelPicker(agentName string) {
	a.openAgentModelPickerBack(agentName, func() { a.openAgentActions(agentName) })
}

// openAgentModelPickerBack — пикер модели агента с произвольным возвратом к действиям агента.
func (a *fsApp) openAgentModelPickerBack(agentName string, backToActions func()) {
	items := a.agentModelPickerItems(agentName)
	a.openSelect(a.tr("tui.dlg.agent.model.title", agentName), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" {
			if backToActions != nil {
				backToActions()
			}
			return
		}
		if res.Value == "inherit" {
			a.saveAgentModelBack(agentName, "", "", backToActions)
			return
		}
		rest, ok := strings.CutPrefix(res.Value, "preset/")
		if !ok {
			if backToActions != nil {
				backToActions()
			}
			return
		}
		pid, modelID, ok := strings.Cut(rest, "/")
		if !ok || strings.TrimSpace(pid) == "" || strings.TrimSpace(modelID) == "" {
			if backToActions != nil {
				backToActions()
			}
			return
		}
		a.openAgentEffortPickerBack(agentName, pid+"/"+modelID, backToActions)
	})
}

// openAgentEffortPicker — выбор reasoning effort для выбранной модели агента.
// Esc отменяет всё изменение без записи.
func (a *fsApp) openAgentEffortPicker(agentName, modelSpec string) {
	a.openAgentEffortPickerBack(agentName, modelSpec, func() { a.openAgentActions(agentName) })
}

// openAgentEffortPickerBack — пикер усилия с произвольным возвратом к действиям агента.
func (a *fsApp) openAgentEffortPickerBack(agentName, modelSpec string, backToActions func()) {
	cur := ""
	if rc := a.rt.Roles.Role(agentName); rc != nil {
		cur = strings.ToLower(strings.TrimSpace(rc.ReasoningEffort))
	}
	efforts := []string{"", "minimal", "low", "medium", "high", "xhigh", "max"}
	items := make([]selectItem, 0, len(efforts))
	current := a.tr("tui.settings.current")
	for _, e := range efforts {
		label := a.tr("tui.agent.effortDefault")
		desc := a.tr("tui.agent.effortDefaultDesc")
		value := "default"
		if e != "" {
			label = thinkingLabel(e, a.lang)
			desc = ""
			value = e
		}
		if e == cur {
			if desc != "" {
				desc += " · " + current
			} else {
				desc = current
			}
		}
		items = append(items, selectItem{Label: label, Desc: desc, Value: value})
	}
	a.openSelect(a.tr("tui.dlg.agent.effort.title"), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" {
			if backToActions != nil {
				backToActions()
			}
			return
		}
		effort := ""
		if res.Value != "default" {
			effort = res.Value
		}
		a.saveAgentModelBack(agentName, modelSpec, effort, backToActions)
	})
}

// agentsEnv — окружение для agents.json (process env важнее rt.Env, как в app.Runtime).
func (a *fsApp) agentsEnv() map[string]string {
	env := config.OSEnv()
	for k, v := range a.rt.Env {
		if _, exists := os.LookupEnv(k); !exists {
			env[k] = v
		}
	}
	return env
}

// agentsFilePath — путь agents.json с приоритетом process env как в app.Runtime.
func (a *fsApp) agentsFilePath() (string, error) {
	path, _, err := roles.AgentsFilePath(a.rt.SettingsDir, a.rt.Config.DataDir, a.agentsEnv())
	return path, err
}

type agentsFileBackup struct {
	path    string
	data    []byte
	existed bool
}

func backupAgentsFile(path string) (agentsFileBackup, error) {
	data, err := os.ReadFile(path)
	if err == nil {
		return agentsFileBackup{path: path, data: data, existed: true}, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return agentsFileBackup{path: path}, nil
	}
	return agentsFileBackup{}, err
}

func (b agentsFileBackup) restore() {
	if b.existed {
		_ = fsutil.WriteFileAtomic(b.path, b.data, 0o644)
		return
	}
	_ = os.Remove(b.path)
}

// saveAgentModel сохраняет/сбрасывает model+thinking в agents.json, перезагружает
// роли (PersistSettings(nil,nil)) и при ошибке перезагрузки откатывает файл.
func (a *fsApp) saveAgentModel(agentName, modelSpec, effort string) {
	a.saveAgentModelBack(agentName, modelSpec, effort, func() { a.openAgentActions(agentName) })
}

// saveAgentModelBack — сохранение модели агента с произвольным возвратом после успеха/ошибки.
func (a *fsApp) saveAgentModelBack(agentName, modelSpec, effort string, backToActions func()) {
	back := func() {
		if backToActions != nil {
			backToActions()
		}
	}
	path, err := a.agentsFilePath()
	if err != nil {
		a.addError(err)
		back()
		return
	}
	backup, berr := backupAgentsFile(path)
	if berr != nil {
		a.addError(berr)
		back()
		return
	}
	var writeErr error
	if modelSpec == "" {
		writeErr = roles.ResetAgentModel(path, agentName)
	} else {
		writeErr = roles.SetAgentModel(path, agentName, modelSpec, effort)
	}
	if writeErr != nil {
		a.addError(writeErr)
		back()
		return
	}
	if err := a.rt.PersistSettings(nil, nil); err != nil {
		backup.restore()
		a.addError(err)
		back()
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
			back()
			return
		}
	}
	if a.current != nil && a.current.Role == agentName {
		// Новая модель агента сразу становится моделью текущей сессии: сбрасываем
		// прежние session-level model_change/thinking_level_change (reset-маркер в ветке).
		if err := a.rt.Storage.ResetSessionModelOverrides(a.current.ID); err != nil {
			a.addError(err)
		} else {
			a.reloadCurrent()
		}
	}
	a.refreshContextStats()
	if modelSpec == "" {
		a.manageStatusOK(a.tr("tui.agent.reset", agentName))
	} else {
		summary := agentModelEffortText(a.rt.Roles.Role(agentName), agentProviderList(a.rt), a.lang)
		a.manageStatusOK(a.tr("tui.agent.saved", agentName, summary))
	}
	back()
}
