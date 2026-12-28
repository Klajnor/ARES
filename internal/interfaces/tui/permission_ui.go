package tui

import (
	"context"
	"strings"

	"ares/internal/security"
	"ares/internal/tools"
)

// permissionEvent — запрос разрешения от хода сессии sid, ожидающий решения в главном цикле TUI.
type permissionEvent struct {
	sid    string
	req    tools.PermissionRequest
	answer chan tools.PermissionDecision // буфер 1, создаётся на КАЖДЫЙ запрос, никогда не закрывается
}

// reply отправляет решение неблокирующе (если ход уже отменён/ушёл — просто выход).
func (pe permissionEvent) reply(dec tools.PermissionDecision) {
	select {
	case pe.answer <- dec:
	default:
	}
}

// makeAskPermission создаёт колбэк подтверждения инструмента для хода сессии sid:
// отправляет запрос в главный цикл TUI и ждёт решения, отмены контекста или выхода.
// Горутина колбэка не читает и не пишет мутируемые поля fsApp — только локальные
// копии каналов (безопасно под -race).
func (a *fsApp) makeAskPermission(sid string) func(context.Context, tools.PermissionRequest) (tools.PermissionDecision, error) {
	ch := a.permRequests
	quitCh := a.quitCh
	if ch == nil {
		// Тестовые литералы fsApp без канала: без интерактивного подтверждения.
		return func(context.Context, tools.PermissionRequest) (tools.PermissionDecision, error) {
			return tools.PermissionDeny, nil
		}
	}
	return func(ctx context.Context, req tools.PermissionRequest) (tools.PermissionDecision, error) {
		if ctx == nil {
			ctx = context.Background()
		}
		answer := make(chan tools.PermissionDecision, 1)
		ev := permissionEvent{sid: sid, req: req, answer: answer}
		select {
		case ch <- ev:
		case <-ctx.Done():
			return tools.PermissionDeny, ctx.Err()
		case <-quitCh:
			return tools.PermissionDeny, context.Canceled
		}
		select {
		case dec := <-answer:
			return dec, nil
		case <-ctx.Done():
			return tools.PermissionDeny, ctx.Err()
		case <-quitCh:
			return tools.PermissionDeny, context.Canceled
		}
	}
}

// sessionRunningState возвращает runState сессии и признак, что её ход/операция ещё идёт.
func (a *fsApp) sessionRunningState(sid string) (runState, bool) {
	if sid == "" {
		return runState{}, false
	}
	if sid == a.sessionID() {
		st := a.activeRunState()
		return st, *st.running
	}
	rt := a.runs[sid]
	if rt == nil {
		return runState{}, false
	}
	st := rt.state()
	return st, *st.running
}

// handlePermissionEvent принимает запрос разрешения (вызывается только из главной
// горутины TUI): устаревший запрос завершённого/неизвестного хода сразу получает deny,
// иначе ставится в очередь и открывает модальный диалог, если слой диалога свободен.
func (a *fsApp) handlePermissionEvent(pe permissionEvent) {
	if _, running := a.sessionRunningState(pe.sid); !running {
		pe.reply(tools.PermissionDeny)
		return
	}
	a.permQueue = append(a.permQueue, pe)
	a.pumpPermissionDialog()
}

// pumpPermissionDialog открывает следующий диалог разрешения из очереди, если слой
// диалога свободен; мёртвые/отменённые запросы получают deny и пропускаются.
// Вызывается из handlePermissionEvent и из главного цикла рядом с maybeOpenQuestionDialog.
func (a *fsApp) pumpPermissionDialog() {
	for a.dlg == nil && len(a.permQueue) > 0 {
		pe := a.permQueue[0]
		a.permQueue[0] = permissionEvent{}
		a.permQueue = a.permQueue[1:]
		if _, running := a.sessionRunningState(pe.sid); !running {
			pe.reply(tools.PermissionDeny)
			continue
		}
		a.openPermissionDialog(pe)
		return
	}
}

// openPermissionDialog открывает select-диалог из трёх действий (по умолчанию выбран
// первый пункт — «Разрешить один раз»). Сводка вызова sanitize+WordWrap кладётся в
// bodyLines над списком; Esc/Ctrl+C и любое неизвестное значение = запрет.
func (a *fsApp) openPermissionDialog(pe permissionEvent) {
	toolName := security.Redact(pe.req.Tool)
	role := strings.TrimSpace(security.Redact(pe.req.Role))
	if role == "" {
		role = "-"
	}
	items := []selectItem{
		{Label: a.tr("tui.perm.once"), Desc: a.tr("tui.perm.onceDesc"), Value: string(tools.PermissionOnce)},
		{Label: a.tr("tui.perm.session"), Desc: a.tr("tui.perm.sessionDesc"), Value: string(tools.PermissionSession)},
		{Label: a.tr("tui.perm.deny"), Desc: a.tr("tui.perm.denyDesc"), Value: string(tools.PermissionDeny)},
	}
	d := newSelectDialog(a.tr("tui.perm.dialogTitle", toolName, role), items, a.th, a.lang)
	if summary := strings.TrimSpace(pe.req.Summary); summary != "" {
		d.bodyLines = permissionSummaryLines(summary, a.permissionWrapWidth())
	}
	a.permDlg = d
	a.permDlgSid = pe.sid
	a.openDialog(d, func(res DialogResult) {
		a.onPermissionPicked(pe, toolName, res)
	})
}

// permissionWrapWidth — ширина текста внутри рамки диалога по текущему размеру экрана.
func (a *fsApp) permissionWrapWidth() int {
	w := 80
	if a.scr != nil {
		if sw, _ := a.scr.Size(); sw > 0 {
			w = sw
		}
	}
	cw := dialogWidth(w) - 4
	if cw < 8 {
		cw = 8
	}
	return cw
}

// permissionSummaryLines очищает и переносит сводку вызова (санитизация убирает
// управляющие последовательности) в строки шириной cw, не больше 8 строк.
func permissionSummaryLines(summary string, cw int) []string {
	lines := WordWrap(sanitizeText(summary), cw)
	const maxLines = 8
	if len(lines) > maxLines {
		lines = lines[:maxLines]
		lines[maxLines-1] = Truncate(lines[maxLines-1]+"…", cw)
	}
	return lines
}

// onPermissionPicked — итог select-диалога разрешения: Esc/неизвестное значение = deny.
func (a *fsApp) onPermissionPicked(pe permissionEvent, toolName string, res DialogResult) {
	if a.permDlg == a.dlg {
		a.permDlg = nil
		a.permDlgSid = ""
	}
	a.permDlg = nil
	a.permDlgSid = ""
	dec := tools.PermissionDeny
	if res.Accepted {
		switch res.Value {
		case string(tools.PermissionOnce):
			dec = tools.PermissionOnce
		case string(tools.PermissionSession):
			dec = tools.PermissionSession
		}
	}
	pe.reply(dec)
	switch dec {
	case tools.PermissionOnce:
		a.status = a.tr("tui.perm.statusAllowedOnce", toolName)
	case tools.PermissionSession:
		a.status = a.tr("tui.perm.statusAllowedSession", toolName)
	default:
		a.status = a.tr("tui.perm.statusDenied", toolName)
	}
	a.pumpPermissionDialog()
}

// openPermissionDlgActive проверяет, открыт ли сейчас диалог разрешения этой сессии.
func (a *fsApp) permissionDialogOwnedBy(sid string) bool {
	return a.permDlg != nil && a.permDlgSid == sid && a.dlg == Dialog(a.permDlg)
}

// rejectSessionPermissions снимает ожидающие разрешения сессии sid: запросы из
// очереди получают deny, а открытый диалог разрешения этой сессии закрывается без
// вызова callback (ход уже отменён/завершён). Вызывается из cancelTurn и finishSessionTurn.
func (a *fsApp) rejectSessionPermissions(sid string) {
	if len(a.permQueue) > 0 {
		kept := a.permQueue[:0]
		for _, pe := range a.permQueue {
			if pe.sid == sid {
				pe.reply(tools.PermissionDeny)
				continue
			}
			kept = append(kept, pe)
		}
		for i := len(kept); i < len(a.permQueue); i++ {
			a.permQueue[i] = permissionEvent{}
		}
		a.permQueue = kept
	}
	if a.permissionDialogOwnedBy(sid) {
		a.dlg = nil
		a.dlgDone = nil
		a.dlgRect = dialogRect{}
		a.permDlg = nil
		a.permDlgSid = ""
	}
}
