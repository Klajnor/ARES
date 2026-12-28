package agent

import (
	"context"
	"strings"
	"unicode/utf8"

	"ares/internal/fsutil"
	"ares/internal/i18n"
	"ares/internal/permissions"
	"ares/internal/roles"
	"ares/internal/security"
	"ares/internal/tools"
)

// composePermissionHook собирает BeforeToolCall: политика разрешений выполняется
// ДО внешнего (пользовательского) хука. nil-менеджер политики возвращает базовый хук
// без изменений (поведение как раньше — allow all).
func (s *AgentSystem) composePermissionHook(role RoleName, _ *roles.RoleConfig) BeforeToolCallFunc {
	base := s.beforeToolCall
	if s.permissions == nil {
		return base
	}
	lang := i18n.Lang()
	if s.Config != nil {
		lang = i18n.Normalize(s.Config.Lang)
	}
	return func(ctx context.Context, call ToolCallInfo, tctx tools.ToolContext) (bool, string, bool) {
		parsed := call.Parsed
		if parsed == nil {
			parsed = map[string]any{}
		}
		roleName := strings.TrimSpace(tctx.Role)
		if roleName == "" {
			roleName = string(role)
		}
		switch s.permissions.Decide(call.Name, roleName, tctx.SessionID, parsed) {
		case permissions.ActionAllow:
			if base != nil {
				return base(ctx, call, tctx)
			}
			return false, "", false
		case permissions.ActionDeny:
			return true, i18n.T(lang, "agent.permDenied", call.Name), false
		}
		// ActionAsk: без интерактивного колбэка (субагент, headless, RPC, web, line TUI)
		// безопасно отклоняем — ничего не исполняется и никто не ждёт ввода.
		if tctx.AskPermission == nil {
			return true, i18n.T(lang, "agent.permNoInteractive", call.Name), false
		}
		dec, err := tctx.AskPermission(ctx, tools.PermissionRequest{
			Tool:    call.Name,
			Role:    roleName,
			Summary: permissionSummary(call),
		})
		if ctx.Err() != nil {
			return true, i18n.T(lang, "agent.permInterrupted"), false
		}
		if err != nil || (dec != tools.PermissionOnce && dec != tools.PermissionSession) {
			return true, i18n.T(lang, "agent.permDeniedByUser", call.Name), false
		}
		if dec == tools.PermissionSession {
			s.permissions.GrantSession(tctx.SessionID, permissions.GrantKey(call.Name, parsed))
		}
		if base != nil {
			return base(ctx, call, tctx)
		}
		return false, "", false
	}
}

// permissionSummary строит безопасную сводку вызова для диалога/события: shell_exec —
// команда (маскированная, до 600 рун), тулы с path — путь (до 300 рун), остальные —
// маскированные аргументы JSON (до 300 рун). Секреты скрываются Redact+MaskURLs.
func permissionSummary(call ToolCallInfo) string {
	if call.Name == "shell_exec" {
		cmd := ""
		if call.Parsed != nil {
			cmd, _ = call.Parsed["command"].(string)
		}
		if strings.TrimSpace(cmd) == "" {
			cmd = call.Arguments
		}
		return maskAndCut(cmd, 600)
	}
	if call.Parsed != nil {
		if p, ok := call.Parsed["path"].(string); ok {
			return "path: " + maskAndCut(p, 300)
		}
	}
	if strings.TrimSpace(call.Arguments) == "" {
		return ""
	}
	return maskAndCut(call.Arguments, 300)
}

// maskAndCut маскирует секреты и URL-секреты и ограничивает длину с многоточием.
func maskAndCut(s string, max int) string {
	safe := security.MaskURLSecrets(s)
	if max > 0 && utf8.RuneCountInString(safe) > max {
		return fsutil.CutRunes(safe, max) + "…"
	}
	return safe
}
