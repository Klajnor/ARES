package tui

import (
	"errors"
	"strings"

	"ares/internal/config"
	"ares/internal/roles"
	"ares/internal/security"
)

// agentSystemPromptDesc — описание пункта «System prompt» в действиях агента.
func (a *fsApp) agentSystemPromptDesc(agentName string) string {
	if rc := a.rt.Roles.Role(agentName); rc != nil && strings.TrimSpace(rc.SystemPrompt) != "" {
		return a.tr("tui.agent.systemPromptCustomDesc")
	}
	return a.tr("tui.agent.systemPromptDefaultDesc")
}

// effectiveSystemPrompt — эффективный системный промпт агента для просмотра: свой промпт
// из agents.json + runtime-контекст (roles.BuildSystemPrompt) или встроенный дефолт.
func (a *fsApp) effectiveSystemPrompt(agentName string) string {
	if a.rt == nil || a.rt.Roles == nil {
		return ""
	}
	return roles.BuildSystemPrompt(a.rt.Roles, agentName, roles.PromptOptions{
		RootDir:      a.rt.RootDir,
		KnowledgeDir: a.rt.Config.KnowledgeDir,
		WorkspaceDir: a.rt.Workspace,
		Lang:         a.lang,
		Evolution:    config.IsRepoDir(a.rt.RootDir),
	})
}

// openAgentSystemPromptMenu — /settings → Agents → агент → System prompt: просмотр
// эффективного промпта (read-only), редактирование своего промпта во внешнем редакторе
// ($VISUAL/$EDITOR) и сброс к встроенному дефолту.
func (a *fsApp) openAgentSystemPromptMenu(agentName string, backToActions func()) {
	back := func() {
		if backToActions != nil {
			backToActions()
		}
	}
	rc := a.rt.Roles.Role(agentName)
	if rc == nil {
		back()
		return
	}
	items := []selectItem{
		{Label: a.tr("tui.agent.systemView"), Desc: a.tr("tui.agent.systemViewDesc"), Value: "view"},
		{Label: a.tr("tui.agent.systemEdit"), Desc: a.tr("tui.agent.systemEditDesc"), Value: "edit"},
	}
	if strings.TrimSpace(rc.SystemPrompt) != "" {
		items = append(items, selectItem{Label: a.tr("tui.agent.systemReset"), Desc: a.tr("tui.agent.systemResetDesc"), Value: "reset"})
	}
	items = append(items, a.backItem())
	a.openSelect(a.tr("tui.agent.systemPromptTitle", agentName), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			back()
			return
		}
		switch res.Value {
		case "view":
			a.openDialog(newInfoDialog(a.tr("tui.agent.systemPromptTitle", agentName), a.effectiveSystemPrompt(agentName), a.th, a.lang), func(DialogResult) {
				a.openAgentSystemPromptMenu(agentName, backToActions)
			})
		case "edit":
			a.editAgentSystemPrompt(agentName, backToActions)
		case "reset":
			a.saveAgentSystemPrompt(agentName, "", backToActions)
		default:
			back()
		}
	})
	if d, ok := a.dlg.(*selectDialog); ok {
		d.bodyLines = WordWrap(a.tr("tui.agent.systemPromptHint"), 68)
	}
}

// editAgentSystemPrompt — редактирование своего системного промпта агента во внешнем
// редакторе ($VISUAL/$EDITOR, см. externalEditorFor; в тестах — хук fsApp.externalEditor).
// Начальный текст — текущий свой промпт (пусто — с нуля); пустой/пробельный результат
// сбрасывает override к встроенному дефолту.
func (a *fsApp) editAgentSystemPrompt(agentName string, backToActions func()) {
	reopen := func() { a.openAgentSystemPromptMenu(agentName, backToActions) }
	rc := a.rt.Roles.Role(agentName)
	if rc == nil {
		if backToActions != nil {
			backToActions()
		}
		return
	}
	text, err := a.externalEditorFor()(rc.SystemPrompt)
	if err != nil {
		if errors.Is(err, errNoExternalEditor) {
			a.addError(errors.New(a.tr("tui.editor.notConfigured")))
		} else {
			a.addError(errors.New(a.tr("tui.editor.failed", security.MaskURLSecrets(security.Redact(err.Error())))))
		}
		reopen()
		return
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	a.saveAgentSystemPrompt(agentName, strings.TrimRight(text, " \t\r\n"), backToActions)
}

// saveAgentSystemPrompt — запись/сброс системного промпта агента (roles.SetAgentSystemPrompt),
// reload ролей (PersistSettings(nil, nil)) с откатом файла при ошибке и проверкой потери
// primary-роли (как saveAgentModelBack). Системный промпт не меняет модель сессии, поэтому
// session-level overrides не сбрасываются.
func (a *fsApp) saveAgentSystemPrompt(agentName, prompt string, backToActions func()) {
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
	if err := roles.SetAgentSystemPrompt(path, agentName, prompt); err != nil {
		a.addError(err)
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
	a.refreshContextStats()
	if strings.TrimSpace(prompt) == "" {
		a.manageStatusOK(a.tr("tui.agent.systemResetDone", agentName))
	} else {
		a.manageStatusOK(a.tr("tui.agent.systemSaved", agentName))
	}
	back()
}
