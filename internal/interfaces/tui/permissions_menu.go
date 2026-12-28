package tui

import (
	"errors"

	"ares/internal/permissions"
	"ares/internal/security"
)

// permQuickTools — быстрые переключатели базового правила (Tool, без match/role).
var permQuickTools = []string{"shell_exec", "edit", "self_write", "workspace_write", "self_reset", "mcp_*"}

// permissionsSummaryDesc — краткая сводка текущей политики для пункта /settings.
func (a *fsApp) permissionsSummaryDesc() string {
	p, err := a.rt.LoadPermissionsPolicy()
	if err != nil {
		return a.tr("tui.perm.invalid", security.MaskURLs(security.Redact(err.Error())))
	}
	return a.tr("tui.perm.summaryDesc", len(p.Rules), a.readOnlyShellLabel(p.ReadOnlyShell))
}

// openPermissionsMenu — /settings → «Разрешения»: безопасный пресет, сброс, shell
// для read-only ролей, быстрые правила тулов и сброс запомненных на сессию грантов.
func (a *fsApp) openPermissionsMenu(back func()) {
	p, err := a.rt.LoadPermissionsPolicy()
	if err != nil {
		a.addError(errors.New(a.tr("tui.perm.invalid", security.MaskURLs(security.Redact(err.Error())))))
		p = permissions.Policy{}
	}
	items := []selectItem{
		{Label: a.tr("tui.perm.safePreset"), Desc: a.tr("tui.perm.safePresetDesc"), Value: "safe_preset"},
		{Label: a.tr("tui.perm.resetDefault"), Desc: a.tr("tui.perm.resetDefaultDesc"), Value: "reset_default"},
		{Label: a.tr("tui.perm.roShell"), Desc: a.tr("tui.perm.roShellDesc", a.readOnlyShellLabel(p.ReadOnlyShell)), Value: "ro_shell"},
		{Label: a.tr("tui.perm.clearGrants"), Desc: a.tr("tui.perm.clearGrantsDesc"), Value: "clear_grants"},
	}
	for _, t := range permQuickTools {
		items = append(items, selectItem{Label: t, Desc: a.tr("tui.perm.toolDesc", a.ruleActionLabel(p, t)), Value: "tool:" + t})
	}
	items = append(items, a.backItem())
	a.openSelect(a.tr("tui.perm.menuTitle"), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			if back != nil {
				back()
			}
			return
		}
		a.permissionsPick(p, res.Value, back)
	})
}

func (a *fsApp) permissionsPick(p permissions.Policy, value string, back func()) {
	switch value {
	case "safe_preset":
		if a.savePermissions(permissions.SafePreset()) {
			a.openPermissionsMenu(back)
		}
	case "reset_default":
		if a.savePermissions(permissions.Policy{}) {
			a.openPermissionsMenu(back)
		}
	case "clear_grants":
		if a.rt != nil && a.rt.PermissionManager() != nil {
			a.rt.PermissionManager().ClearSessionGrants("")
		}
		a.status = a.tr("tui.perm.grantsCleared")
		a.openPermissionsMenu(back)
	case "ro_shell":
		a.openReadOnlyShellMenu(p, back)
	default:
		if tool, ok := cutPrefix(value, "tool:"); ok && tool != "" {
			a.openToolRuleMenu(p, tool, back)
		} else if back != nil {
			back()
		}
	}
}

func cutPrefix(s, prefix string) (string, bool) {
	if len(s) < len(prefix) || s[:len(prefix)] != prefix {
		return "", false
	}
	return s[len(prefix):], true
}

func (a *fsApp) openReadOnlyShellMenu(p permissions.Policy, back func()) {
	items := []selectItem{
		{Label: a.tr("tui.perm.roDefault"), Value: "default"},
		{Label: a.tr("tui.perm.roAsk"), Value: "ask"},
		{Label: a.tr("tui.perm.roDeny"), Value: "deny"},
		a.backItem(),
	}
	a.openSelect(a.tr("tui.perm.roTitle"), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			a.openPermissionsMenu(back)
			return
		}
		np := p.Normalized()
		switch res.Value {
		case "ask":
			np.ReadOnlyShell = permissions.ActionAsk
		case "deny":
			np.ReadOnlyShell = permissions.ActionDeny
		default:
			np.ReadOnlyShell = ""
		}
		if a.savePermissions(np) {
			a.openPermissionsMenu(back)
		}
	})
}

func (a *fsApp) openToolRuleMenu(p permissions.Policy, tool string, back func()) {
	items := []selectItem{
		{Label: a.tr("tui.perm.actionAllow"), Value: permissions.ActionAllow},
		{Label: a.tr("tui.perm.actionAsk"), Value: permissions.ActionAsk},
		{Label: a.tr("tui.perm.actionDeny"), Value: permissions.ActionDeny},
		{Label: a.tr("tui.perm.actionClear"), Desc: a.tr("tui.perm.actionClearDesc"), Value: "clear"},
		a.backItem(),
	}
	a.openSelect(a.tr("tui.perm.actionTitle", tool), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			a.openPermissionsMenu(back)
			return
		}
		np := p.Normalized()
		kept := make([]permissions.Rule, 0, len(np.Rules)+1)
		for _, r := range np.Rules {
			if r.Tool == tool && r.Match == "" && r.Role == "" {
				continue
			}
			kept = append(kept, r)
		}
		if res.Value != "clear" {
			kept = append(kept, permissions.Rule{Tool: tool, Action: res.Value})
		}
		np.Rules = kept
		if a.savePermissions(np) {
			a.openPermissionsMenu(back)
		}
	})
}

// savePermissions сохраняет политику через Runtime (валидация+БД+живое применение);
// при ошибке показывает локализованное сообщение и возвращает false.
func (a *fsApp) savePermissions(p permissions.Policy) bool {
	if err := a.rt.SavePermissionsPolicy(p); err != nil {
		a.addError(errors.New(a.tr("tui.perm.invalid", security.MaskURLs(security.Redact(err.Error())))))
		return false
	}
	a.status = a.tr("tui.perm.saved")
	return true
}

// readOnlyShellLabel — локализованная подпись значения read_only_shell для Desc меню.
func (a *fsApp) readOnlyShellLabel(v string) string {
	switch v {
	case permissions.ActionAsk:
		return a.tr("tui.perm.roLabelAsk")
	case permissions.ActionDeny:
		return a.tr("tui.perm.roLabelDeny")
	default:
		return a.tr("tui.perm.roLabelAllow")
	}
}

// ruleActionLabel — локализованное последнее базовое правило (Tool без match/role) или default.
func (a *fsApp) ruleActionLabel(p permissions.Policy, tool string) string {
	act := ""
	for _, r := range p.Rules {
		if r.Tool == tool && r.Match == "" && r.Role == "" {
			act = r.Action
		}
	}
	switch act {
	case permissions.ActionAllow:
		return a.tr("tui.perm.actionAllow")
	case permissions.ActionAsk:
		return a.tr("tui.perm.actionAsk")
	case permissions.ActionDeny:
		return a.tr("tui.perm.actionDeny")
	default:
		return a.tr("tui.perm.defaultAllow")
	}
}
