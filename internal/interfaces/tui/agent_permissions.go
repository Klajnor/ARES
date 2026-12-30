package tui

import (
	"fmt"
	"strings"

	"ares/internal/permissions"
	"ares/internal/roles"
	"ares/internal/security"
)

// boolInt возвращает 1 для true и 0 для false (для подсчёта тулов в заголовках).
func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// agentPermissionsDesc — описание пункта «Права» в действиях агента.
func (a *fsApp) agentPermissionsDesc(agentName string) string {
	n := 0
	if a.rt != nil && a.rt.Roles != nil {
		if rc := a.rt.Roles.Role(agentName); rc != nil {
			n = len(a.rt.Roles.ToolsForRole(agentName, a.rt.Tools))
			if rc.CanDelegate {
				n++
			}
		}
	}
	return a.tr("tui.agent.permissionsDesc", n)
}

// openAgentPermissionsView — /settings → Agents → агент → «Права»: read-only info-диалог
// с правами агента (тулы роли, ограничения, применимые правила permissions_policy и
// итоговые решения по тулам). Настройки не меняет; Esc/Enter возвращает к действиям агента.
func (a *fsApp) openAgentPermissionsView(agentName string, backToActions func()) {
	text := a.agentPermissionsText(agentName)
	a.openDialog(newInfoDialog(a.tr("tui.agent.permissionsTitle", agentName), text, a.th, a.lang), func(DialogResult) {
		if backToActions != nil {
			backToActions()
		}
	})
}

// permActionText — локализованная подпись действия политики.
func (a *fsApp) permActionText(action string) string {
	switch action {
	case permissions.ActionAllow:
		return a.tr("tui.perm.actionAllow")
	case permissions.ActionAsk:
		return a.tr("tui.perm.actionAsk")
	case permissions.ActionDeny:
		return a.tr("tui.perm.actionDeny")
	}
	return a.tr("tui.perm.defaultAllow")
}

// agentRestrictionKeys — ключи i18n ограничений тулов, действующих для роли:
// read-only роль (reviewer/plan/explore) и запрет create/switch у orchestrator_smart/
// orchestrator/read-only (см. internal/tools/builtin: edit, self_config, go_sdk,
// evolution_setup, task_set_*, self_branch).
func agentRestrictionKeys(agentName string) []string {
	ro := permissions.IsReadOnlyRole(agentName)
	orchestrator := agentName == "orchestrator_smart" || agentName == "orchestrator"
	var keys []string
	if ro {
		keys = append(keys,
			"tui.agent.permRestrictEdit",
			"tui.agent.permRestrictSelfConfig",
			"tui.agent.permRestrictGoSDK",
			"tui.agent.permRestrictEvolutionSetup",
			"tui.agent.permRestrictTaskSet",
		)
	}
	if ro || orchestrator {
		keys = append(keys, "tui.agent.permRestrictSelfBranch")
	}
	return keys
}

// agentPermissionsText строит текст экрана прав агента (только чтение).
func (a *fsApp) agentPermissionsText(agentName string) string {
	if a.rt == nil || a.rt.Roles == nil {
		return ""
	}
	rc := a.rt.Roles.Role(agentName)
	if rc == nil {
		return ""
	}
	readOnly := permissions.IsReadOnlyRole(agentName)
	yesNo := func(v bool) string {
		if v {
			return a.tr("tui.agent.permYes")
		}
		return a.tr("tui.agent.permNo")
	}
	roleTools := a.rt.Roles.ToolsForRole(agentName, a.rt.Tools)
	roleToolNames := make([]string, 0, len(roleTools)+1)
	inRole := make(map[string]bool, len(roleTools)+1)
	for _, t := range roleTools {
		roleToolNames = append(roleToolNames, t.Name)
		inRole[t.Name] = true
	}
	// delegate регистрируется отдельно по can_delegate и глубине < max_delegation_depth.
	// (toolsForRole его не включает.)
	delegateTo := "—"
	if rc.CanDelegate && len(rc.DelegateTo) > 0 {
		delegateTo = strings.Join(rc.DelegateTo, ", ")
	}
	var lines []string
	lines = append(lines,
		a.tr("tui.agent.permSummaryLine", agentName, rc.Mode, yesNo(readOnly)),
		a.tr("tui.agent.permDelegateLine", yesNo(rc.CanDelegate), delegateTo, a.rt.Roles.MaxDelegationDepth),
		"",
	)
	// 1. Доступные тулы роли.
	lines = append(lines, a.tr("tui.agent.permToolsHeader", len(roleToolNames)+boolInt(rc.CanDelegate)))
	if len(roleToolNames) == 0 && !rc.CanDelegate {
		lines = append(lines, "  "+a.tr("tui.agent.permNone"))
	}
	for _, name := range roleToolNames {
		lines = append(lines, "  - "+name)
	}
	if rc.CanDelegate {
		lines = append(lines, "  - "+a.tr("tui.agent.permToolDelegate", a.rt.Roles.MaxDelegationDepth))
	}
	// Недоступные тулы: есть в реестре, но не входят в набор роли (и delegate без can_delegate).
	allNames := roles.ToolNames(a.rt.Tools)
	unavailable := make([]string, 0, len(allNames))
	for _, name := range allNames {
		if name == roles.DelegateToolName {
			continue
		}
		if !inRole[name] {
			unavailable = append(unavailable, name)
		}
	}
	if !rc.CanDelegate {
		unavailable = append(unavailable, roles.DelegateToolName)
	}
	if len(unavailable) > 0 {
		lines = append(lines, "", a.tr("tui.agent.permUnavailable", len(unavailable), strings.Join(unavailable, ", ")))
	}
	// Ограничения (read-only/orchestrator).
	if keys := agentRestrictionKeys(agentName); len(keys) > 0 {
		lines = append(lines, "", a.tr("tui.agent.permRestrictionsHeader"))
		for _, key := range keys {
			lines = append(lines, "  - "+a.tr(key))
		}
	}
	// 2. Политика разрешений.
	lines = append(lines, "")
	p, err := a.rt.LoadPermissionsPolicy()
	if err != nil {
		lines = append(lines, a.tr("tui.perm.invalid", security.MaskURLs(security.Redact(err.Error()))))
		return strings.Join(lines, "\n")
	}
	if len(p.Rules) == 0 {
		lines = append(lines, a.tr("tui.agent.permPolicyNoRules"))
	} else {
		lines = append(lines, a.tr("tui.agent.permPolicyHeader", len(p.Rules), a.readOnlyShellLabel(p.ReadOnlyShell)))
	}
	// Все тулы агента для сопоставления правил/решений (роль + delegate при can_delegate).
	agentTools := append([]string(nil), roleToolNames...)
	if rc.CanDelegate {
		agentTools = append(agentTools, roles.DelegateToolName)
	}
	// Применимые правила: role-паттерн подходит агенту и tool-паттерн покрывает хотя бы один
	// тул агента (в порядке политики; last-match-wins).
	applicable := make([]int, 0, len(p.Rules))
	for i, r := range p.Rules {
		if !r.AppliesToRole(agentName) {
			continue
		}
		matchesTool := false
		for _, t := range agentTools {
			if r.AppliesToTool(t) {
				matchesTool = true
				break
			}
		}
		if matchesTool {
			applicable = append(applicable, i)
		}
	}
	if len(p.Rules) > 0 {
		lines = append(lines, "")
		if len(applicable) == 0 {
			lines = append(lines, a.tr("tui.agent.permPolicyNoApplicable"))
		} else {
			lines = append(lines, a.tr("tui.agent.permRulesHeader"))
			for _, i := range applicable {
				lines = append(lines, "  "+a.permissionRuleLine(i, p.Rules[i]))
			}
		}
	}
	// 3. Итоговые решения по тулам агента (без аргументов вызова; условные правила могут
	// изменить решение в зависимости от команды/пути).
	if len(agentTools) > 0 {
		lines = append(lines, "", a.tr("tui.agent.permDecisionsHeader"))
		for _, tool := range agentTools {
			decision, conditional := p.EffectiveDecision(tool, agentName)
			line := fmt.Sprintf("  %s: %s", tool, a.permActionText(decision))
			if len(conditional) > 0 {
				items := make([]string, 0, len(conditional))
				for _, idx := range conditional {
					r := p.Rules[idx-1]
					items = append(items, a.permissionConditionalItem(idx, r))
				}
				line += " · " + a.tr("tui.agent.permConditional", strings.Join(items, ", "))
			}
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

// permissionRuleLine — строка применимого правила политики для экрана прав агента,
// например: "#2 shell_exec · role=* · match=go test* → Allow · simple_only".
func (a *fsApp) permissionRuleLine(index int, r permissions.Rule) string {
	tool := strings.TrimSpace(r.Tool)
	if tool == "" {
		tool = "*"
	}
	role := strings.TrimSpace(r.Role)
	if role == "" {
		role = "*"
	}
	match := strings.TrimSpace(r.Match)
	if match == "" {
		match = "*"
	}
	parts := []string{
		tool,
		"role=" + role,
		"match=" + match,
		"→ " + a.permActionText(r.Action),
	}
	if r.SimpleOnly {
		parts = append(parts, a.tr("tui.agent.permSimpleOnlyLabel"))
	}
	return fmt.Sprintf("#%d %s", index+1, strings.Join(parts, " · "))
}

// permissionConditionalItem — пометка условного правила в итоговом решении,
// например: "#2 Allow (match go test*, simple_only)".
func (a *fsApp) permissionConditionalItem(idx int, r permissions.Rule) string {
	match := strings.TrimSpace(r.Match)
	if match == "" {
		match = "*"
	}
	simplePart := ""
	if r.SimpleOnly {
		simplePart = ", " + a.tr("tui.agent.permSimpleOnlyLabel")
	}
	return fmt.Sprintf("#%d %s (%s%s)", idx, a.permActionText(r.Action), a.tr("tui.agent.permMatchLabel", match), simplePart)
}
