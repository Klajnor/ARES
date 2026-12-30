package tui

import (
	"errors"
	"os"
	"sort"
	"strings"

	"ares/internal/fsutil"
	"ares/internal/roles"
	"ares/internal/security"
)

// newAgentFlow — состояние мастера «+ Добавить агента…» (копируется по значению между шагами).
type newAgentFlow struct {
	ID          string
	Description string
	Mode        string
	Model       string // "" — наследовать глобальную модель
	System      string
	Tools       []string
	CanDelegate bool
}

// openAddAgentStepID — шаг 1: id нового агента (валидация roles.ValidateNewAgentID).
func (a *fsApp) openAddAgentStepID(flow newAgentFlow, back func()) {
	a.openDialog(newInputDialog(a.tr("tui.agent.add.idTitle"), a.tr("tui.agent.add.idPrompt"), flow.ID, false, a.th, a.lang), func(res DialogResult) {
		if !res.Accepted {
			if back != nil {
				back()
			}
			return
		}
		id := strings.TrimSpace(res.Value)
		path, err := a.agentsFilePath()
		if err != nil {
			a.addError(err)
			flow.ID = id
			a.openAddAgentStepID(flow, back)
			return
		}
		if err := roles.ValidateNewAgentID(path, id); err != nil {
			a.addError(err)
			flow.ID = id
			a.openAddAgentStepID(flow, back)
			return
		}
		flow.ID = id
		a.openAddAgentStepDescription(flow, back)
	})
}

// openAddAgentStepDescription — шаг 2: описание (необязательно).
func (a *fsApp) openAddAgentStepDescription(flow newAgentFlow, back func()) {
	a.openDialog(newInputDialog(a.tr("tui.agent.add.descTitle"), a.tr("tui.agent.add.descPrompt"), flow.Description, false, a.th, a.lang), func(res DialogResult) {
		if !res.Accepted {
			a.openAddAgentStepID(flow, back)
			return
		}
		flow.Description = strings.TrimSpace(cleanSingleLine(res.Value))
		a.openAddAgentStepMode(flow, back)
	})
}

// withCurrentMark добавляет пометку «current» к описанию пункта.
func withCurrentMark(desc string, current bool, mark string) string {
	if !current {
		return desc
	}
	if desc != "" {
		return desc + " · " + mark
	}
	return mark
}

// openAddAgentStepMode — шаг 3: режим агента (primary | subagent | all).
func (a *fsApp) openAddAgentStepMode(flow newAgentFlow, back func()) {
	cur := flow.Mode
	if cur == "" {
		cur = roles.ModePrimary
	}
	mark := a.tr("tui.settings.current")
	items := []selectItem{
		{Label: roles.ModePrimary, Desc: withCurrentMark(a.tr("tui.agent.add.modePrimaryDesc"), cur == roles.ModePrimary, mark), Value: roles.ModePrimary},
		{Label: roles.ModeSubagent, Desc: withCurrentMark(a.tr("tui.agent.add.modeSubagentDesc"), cur == roles.ModeSubagent, mark), Value: roles.ModeSubagent},
		{Label: roles.ModeAll, Desc: withCurrentMark(a.tr("tui.agent.add.modeAllDesc"), cur == roles.ModeAll, mark), Value: roles.ModeAll},
		a.backItem(),
	}
	a.openSelect(a.tr("tui.agent.add.modeTitle"), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			a.openAddAgentStepDescription(flow, back)
			return
		}
		flow.Mode = res.Value
		a.openAddAgentStepModel(flow, back)
	})
}

// openAddAgentStepModel — шаг 4: модель («Default (inherit)» + подключённые видимые модели).
func (a *fsApp) openAddAgentStepModel(flow newAgentFlow, back func()) {
	items := append(a.agentModelPickerItems(""), a.backItem())
	a.openSelect(a.tr("tui.agent.add.modelTitle"), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			a.openAddAgentStepMode(flow, back)
			return
		}
		if res.Value == "inherit" {
			flow.Model = ""
			a.openAddAgentStepSystem(flow, back)
			return
		}
		rest, ok := strings.CutPrefix(res.Value, "preset/")
		if !ok {
			a.openAddAgentStepModel(flow, back)
			return
		}
		pid, modelID, ok := strings.Cut(rest, "/")
		if !ok || strings.TrimSpace(pid) == "" || strings.TrimSpace(modelID) == "" {
			a.openAddAgentStepModel(flow, back)
			return
		}
		flow.Model = pid + "/" + modelID
		a.openAddAgentStepSystem(flow, back)
	})
}

// openAddAgentStepSystem — шаг 5: системный промпт (обязателен, внешний редактор).
func (a *fsApp) openAddAgentStepSystem(flow newAgentFlow, back func()) {
	preview := a.tr("tui.agent.add.systemEmpty")
	if strings.TrimSpace(flow.System) != "" {
		preview = fsutil.CutRunes(cleanSingleLine(flow.System), 80)
	}
	items := []selectItem{
		{Label: a.tr("tui.agent.add.systemEdit"), Desc: preview, Value: "edit"},
		a.backItem(),
	}
	a.openSelect(a.tr("tui.agent.add.systemTitle"), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			a.openAddAgentStepModel(flow, back)
			return
		}
		if res.Value != "edit" {
			a.openAddAgentStepSystem(flow, back)
			return
		}
		text, err := a.externalEditorFor()(flow.System)
		if err != nil {
			if errors.Is(err, errNoExternalEditor) {
				a.addError(errors.New(a.tr("tui.editor.notConfigured")))
			} else {
				a.addError(errors.New(a.tr("tui.editor.failed", security.MaskURLSecrets(security.Redact(err.Error())))))
			}
			a.openAddAgentStepSystem(flow, back)
			return
		}
		text = strings.ReplaceAll(text, "\r\n", "\n")
		if strings.TrimSpace(text) == "" {
			a.addError(errors.New(a.tr("tui.agent.add.systemRequired")))
			a.openAddAgentStepSystem(flow, back)
			return
		}
		flow.System = strings.TrimRight(text, " \t\r\n")
		a.openAddAgentStepTools(flow, back)
	})
	if d, ok := a.dlg.(*selectDialog); ok {
		d.bodyLines = WordWrap(a.tr("tui.agent.add.systemHint"), 68)
	}
}

// openAddAgentStepTools — шаг 6: набор инструментов (пресеты или ручной выбор).
func (a *fsApp) openAddAgentStepTools(flow newAgentFlow, back func()) {
	items := make([]selectItem, 0, len(roles.ToolPresets())+2)
	for _, p := range roles.ToolPresets() {
		var label, desc string
		switch p.ID {
		case "worker":
			label, desc = a.tr("tui.agent.add.toolsWorker"), a.tr("tui.agent.add.toolsWorkerDesc", len(p.Tools))
		case "reviewer":
			label, desc = a.tr("tui.agent.add.toolsReviewer"), a.tr("tui.agent.add.toolsReviewerDesc", len(p.Tools))
		case "explore":
			label, desc = a.tr("tui.agent.add.toolsExplore"), a.tr("tui.agent.add.toolsExploreDesc", len(p.Tools))
		case "all":
			label, desc = a.tr("tui.agent.add.toolsAll"), a.tr("tui.agent.add.toolsAllDesc")
		default:
			continue
		}
		items = append(items, selectItem{Label: label, Desc: desc, Value: "preset:" + p.ID})
	}
	items = append(items,
		selectItem{Label: a.tr("tui.agent.add.toolsCustom"), Desc: a.tr("tui.agent.add.toolsCustomDesc"), Value: "custom"},
		a.backItem(),
	)
	a.openSelect(a.tr("tui.agent.add.toolsTitle"), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			a.openAddAgentStepSystem(flow, back)
			return
		}
		if id, ok := strings.CutPrefix(res.Value, "preset:"); ok {
			for _, p := range roles.ToolPresets() {
				if p.ID == id {
					flow.Tools = append([]string(nil), p.Tools...)
					a.openAddAgentAfterTools(flow, back)
					return
				}
			}
			a.openAddAgentStepTools(flow, back)
			return
		}
		if res.Value == "custom" {
			flow.Tools = nil
			a.openAddAgentToolsPicker(flow, back)
			return
		}
		a.openAddAgentStepTools(flow, back)
	})
}

// sortedSetKeys возвращает отсортированные ключи множества selected.
func sortedSetKeys(selected map[string]bool) []string {
	out := make([]string, 0, len(selected))
	for name := range selected {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// openAddAgentToolsPicker — ручной переключаемый список доступных инструментов.
func (a *fsApp) openAddAgentToolsPicker(flow newAgentFlow, back func()) {
	names := roles.ToolNames(a.rt.Tools)
	sort.Strings(names)
	selected := make(map[string]bool, len(flow.Tools))
	for _, name := range flow.Tools {
		selected[name] = true
	}
	items := make([]selectItem, 0, len(names)+2)
	for _, name := range names {
		mark := "[ ]"
		if selected[name] {
			mark = "[x]"
		}
		desc := a.tr("tui.agent.add.toolIntegration")
		if roles.BuiltinToolNames[name] {
			desc = a.tr("tui.agent.add.toolBuiltin")
		}
		items = append(items, selectItem{Label: mark + " " + name, Desc: desc, Value: "tool:" + name})
	}
	items = append(items,
		selectItem{Label: a.tr("tui.agent.add.toolsDone"), Desc: a.tr("tui.agent.add.toolsDoneDesc", len(selected)), Value: "done"},
		a.backItem(),
	)
	a.openSelect(a.tr("tui.agent.add.toolsPickTitle", flow.ID), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			a.openAddAgentStepTools(flow, back)
			return
		}
		if res.Value == "done" {
			if len(selected) == 0 {
				a.addError(errors.New(a.tr("tui.agent.add.toolsRequired")))
				flow.Tools = sortedSetKeys(selected)
				a.openAddAgentToolsPicker(flow, back)
				return
			}
			flow.Tools = sortedSetKeys(selected)
			a.openAddAgentAfterTools(flow, back)
			return
		}
		if name, ok := strings.CutPrefix(res.Value, "tool:"); ok {
			if selected[name] {
				delete(selected, name)
			} else {
				selected[name] = true
			}
			flow.Tools = sortedSetKeys(selected)
			a.openAddAgentToolsPicker(flow, back)
			return
		}
		a.openAddAgentToolsPicker(flow, back)
	})
}

// openAddAgentAfterTools — для subagent делегирование не спрашиваем (can_delegate: false).
func (a *fsApp) openAddAgentAfterTools(flow newAgentFlow, back func()) {
	if flow.Mode == roles.ModeSubagent {
		flow.CanDelegate = false
		a.openAddAgentConfirm(flow, back)
		return
	}
	a.openAddAgentStepDelegate(flow, back)
}

// openAddAgentStepDelegate — шаг 7 (primary/all): can_delegate.
func (a *fsApp) openAddAgentStepDelegate(flow newAgentFlow, back func()) {
	mark := a.tr("tui.settings.current")
	items := []selectItem{
		{Label: a.tr("tui.agent.add.delegateNo"), Desc: withCurrentMark(a.tr("tui.agent.add.delegateNoDesc"), !flow.CanDelegate, mark), Value: "no"},
		{Label: a.tr("tui.agent.add.delegateYes"), Desc: withCurrentMark(a.tr("tui.agent.add.delegateYesDesc"), flow.CanDelegate, mark), Value: "yes"},
		a.backItem(),
	}
	a.openSelect(a.tr("tui.agent.add.delegateTitle"), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			a.openAddAgentStepTools(flow, back)
			return
		}
		switch res.Value {
		case "no", "yes":
			flow.CanDelegate = res.Value == "yes"
			a.openAddAgentConfirm(flow, back)
		default:
			a.openAddAgentStepTools(flow, back)
		}
	})
}

// openAddAgentConfirm — шаг подтверждения: сводка параметров и сохранение.
func (a *fsApp) openAddAgentConfirm(flow newAgentFlow, back func()) {
	model := a.tr("tui.agent.add.modelInherit")
	if flow.Model != "" {
		model = flow.Model
	}
	tools := strings.Join(flow.Tools, ", ")
	if len(flow.Tools) == 1 && flow.Tools[0] == roles.WildcardTools {
		tools = a.tr("tui.agent.add.toolsAllLabel")
	}
	yesNo := a.tr("tui.agent.permNo")
	if flow.CanDelegate {
		yesNo = a.tr("tui.agent.permYes")
	}
	mode := flow.Mode
	if mode == "" {
		mode = roles.ModePrimary
	}
	lines := []string{
		a.tr("tui.agent.add.summaryId", flow.ID),
		a.tr("tui.agent.add.summaryMode", mode),
		a.tr("tui.agent.add.summaryModel", model),
		a.tr("tui.agent.add.summaryTools", tools),
		a.tr("tui.agent.add.summarySystem", len([]rune(flow.System))),
		a.tr("tui.agent.add.summaryDelegate", yesNo),
	}
	items := []selectItem{
		{Label: a.tr("tui.agent.add.save"), Desc: a.tr("tui.agent.add.saveDesc"), Value: "save"},
		a.backItem(),
	}
	a.openSelect(a.tr("tui.agent.add.confirmTitle", flow.ID), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			if flow.Mode == roles.ModeSubagent {
				a.openAddAgentStepTools(flow, back)
			} else {
				a.openAddAgentStepDelegate(flow, back)
			}
			return
		}
		if res.Value == "save" {
			a.saveNewAgent(flow, back)
			return
		}
		a.openAddAgentConfirm(flow, back)
	})
	if d, ok := a.dlg.(*selectDialog); ok {
		d.bodyLines = lines
	}
}

// saveNewAgent — запись нового агента (roles.AddAgent) → ValidateAgentsContent →
// PersistSettings(nil, nil) с откатом файла и проверкой потери primary-роли.
// Ошибка не закрывает мастер: введённые данные сохраняются, шаг подтверждения
// переоткрывается (a.openAddAgentConfirm) с тем же flow; успех → back.
func (a *fsApp) saveNewAgent(flow newAgentFlow, back func()) {
	toBack := func() {
		if back != nil {
			back()
		}
	}
	reopen := func() {
		a.openAddAgentConfirm(flow, back)
	}
	path, err := a.agentsFilePath()
	if err != nil {
		a.addError(err)
		reopen()
		return
	}
	backup, berr := backupAgentsFile(path)
	if berr != nil {
		a.addError(berr)
		reopen()
		return
	}
	if err := roles.AddAgent(path, roles.AddAgentInput{
		ID: flow.ID, Description: flow.Description, Mode: flow.Mode, Model: flow.Model,
		System: flow.System, Tools: flow.Tools, CanDelegate: flow.CanDelegate,
	}); err != nil {
		a.addError(err)
		reopen()
		return
	}
	if data, rerr := os.ReadFile(path); rerr == nil {
		cfg := a.rt.Config
		if _, verr := roles.ValidateAgentsContent(&cfg, a.rt.SettingsDir, a.agentsEnv(), roles.ToolNames(a.rt.Tools), data); verr != nil {
			backup.restore()
			a.addError(verr)
			reopen()
			return
		}
	}
	if err := a.rt.PersistSettings(nil, nil); err != nil {
		backup.restore()
		a.addError(err)
		reopen()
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
			reopen()
			return
		}
	}
	a.refreshContextStats()
	a.manageStatusOK(a.tr("tui.agent.add.created", flow.ID))
	toBack()
}

// confirmDeleteAgent — подтверждение удаления кастомного агента (встроенных удалять нельзя).
func (a *fsApp) confirmDeleteAgent(agentName string, onCancel func(), onDeleted func()) {
	if roles.IsBuiltinAgent(agentName) {
		a.addError(errors.New(a.tr("tui.agent.deleteBuiltin", agentName)))
		if onCancel != nil {
			onCancel()
		}
		return
	}
	a.openConfirm(a.tr("tui.agent.deleteTitle"), a.tr("tui.agent.deleteQuestion", agentName), func(res DialogResult) {
		if res.Value != "yes" {
			if onCancel != nil {
				onCancel()
			}
			return
		}
		a.deleteAgentConfirmed(agentName, onDeleted, onCancel)
	})
}

// deleteAgentConfirmed — roles.DeleteAgent → PersistSettings(nil, nil) с откатом файла и
// проверкой потери primary-роли (как saveAgentModelBack); успех (запись реально удалена
// из agents.json) → onDeleted (список агентов). Если записи в agents.json нет (роль
// задана только в legacy roles.json) или произошла ошибка — onError (действия агента).
func (a *fsApp) deleteAgentConfirmed(agentName string, onDeleted func(), onError func()) {
	fail := func() {
		if onError != nil {
			onError()
		}
	}
	path, err := a.agentsFilePath()
	if err != nil {
		a.addError(err)
		fail()
		return
	}
	backup, berr := backupAgentsFile(path)
	if berr != nil {
		a.addError(berr)
		fail()
		return
	}
	deleted, derr := roles.DeleteAgent(path, agentName)
	if derr != nil {
		a.addError(derr)
		fail()
		return
	}
	if !deleted {
		a.addError(errors.New(a.tr("tui.agent.deleteNotInFile", agentName)))
		fail()
		return
	}
	if err := a.rt.PersistSettings(nil, nil); err != nil {
		backup.restore()
		a.addError(err)
		fail()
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
			fail()
			return
		}
	}
	a.refreshContextStats()
	a.manageStatusOK(a.tr("tui.agent.deleted", agentName))
	if onDeleted != nil {
		onDeleted()
	}
}
