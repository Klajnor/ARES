package tui

import (
	"path/filepath"
	"strings"
	"time"

	"ares/internal/fsutil"
	"ares/internal/security"
	"ares/internal/snapshots"
)

func revertTimeLabel(ts string) string {
	ts = strings.TrimSpace(ts)
	if t, err := time.Parse(time.RFC3339Nano, ts); err == nil {
		return t.Local().Format("2006-01-02 15:04")
	}
	return fsutil.CutRunes(ts, 16)
}

func (a *fsApp) revertCheckpointDesc(cp snapshots.Meta) string {
	parts := make([]string, 0, 3)
	for i, fm := range cp.Files {
		if i >= 2 {
			parts = append(parts, "…")
			break
		}
		rel := strings.TrimSpace(fm.Rel)
		if rel == "" {
			rel = filepath.ToSlash(fm.Abs)
		}
		parts = append(parts, fsutil.CutRunes(security.Redact(rel), 80))
	}
	desc := strings.Join(parts, ", ")
	if cp.Incomplete {
		desc = a.tr("tui.revert.incompleteMark") + desc
	}
	return desc
}

// revertConfirmBodyLines собирает bodyLines диалога подтверждения: предупреждения
// (файлы/ветка/неполный снапшот) в начале, затем до 6 действий над файлами и
// «… и ещё N». Строки заранее перенесены по ширине диалога и ограничены 12 строками,
// чтобы на 80×24 обе кнопки (apply/cancel) оставались видны.
func (a *fsApp) revertConfirmBodyLines(cp snapshots.Meta, cw int) []string {
	lines := make([]string, 0, 12)
	add := func(text string) {
		for _, ln := range WordWrap(sanitizeText(text), cw) {
			lines = append(lines, ln)
		}
	}
	add(a.tr("tui.revert.warnFiles"))
	add(a.tr("tui.revert.warnBranch"))
	if cp.Incomplete {
		add(a.tr("tui.revert.incompleteWarn"))
	}
	shown := 0
	for _, fm := range cp.Files {
		if shown >= 6 {
			break
		}
		rel := strings.TrimSpace(fm.Rel)
		if rel == "" {
			rel = filepath.ToSlash(fm.Abs)
		}
		rel = fsutil.CutRunes(security.Redact(rel), 120)
		if fm.Existed {
			add(a.tr("tui.revert.actionRestore", rel))
		} else {
			add(a.tr("tui.revert.actionDelete", rel))
		}
		shown++
	}
	if len(cp.Files) > shown {
		add(a.tr("tui.revert.andMore", len(cp.Files)-shown))
	}
	const maxBodyLines = 12
	if len(lines) > maxBodyLines {
		lines = lines[:maxBodyLines]
		lines[maxBodyLines-1] = Truncate(lines[maxBodyLines-1]+"…", cw)
	}
	return lines
}

// openSessionRevertPicker показывает список чекпоинтов сессии (новые первыми).
func (a *fsApp) openSessionRevertPicker(sessionID string) {
	cps, err := a.rt.ListSessionCheckpoints(sessionID)
	if err != nil {
		a.addError(err)
		return
	}
	if len(cps) == 0 {
		msg := a.tr("tui.revert.noCheckpoints")
		a.status = msg
		a.addBlock(block{kind: blockPlain, text: msg})
		a.scr.Invalidate()
		return
	}
	items := make([]selectItem, 0, len(cps)+1)
	for _, cp := range cps {
		label := a.tr("tui.revert.cpLabel", revertTimeLabel(cp.CreatedAt), len(cp.Files))
		items = append(items, selectItem{Label: label, Desc: a.revertCheckpointDesc(cp), Value: cp.ID})
	}
	back := a.backItem()
	items = append(items, selectItem{Label: back.Label, Desc: back.Desc, Value: "back"})
	a.openSelect(a.tr("tui.revert.pickerTitle"), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			a.cmdSession("")
			return
		}
		for _, cp := range cps {
			if cp.ID == res.Value {
				chosen := cp
				chosen.Files = append([]snapshots.FileMeta(nil), cp.Files...)
				a.confirmRevertCheckpoint(sessionID, chosen)
				return
			}
		}
		a.openSessionRevertPicker(sessionID)
	})
}

// openRevertConfirmByID открывает подтверждение отката по ID чекпоинта (путь /tree).
func (a *fsApp) openRevertConfirmByID(sessionID, checkpointID string) {
	cps, err := a.rt.ListSessionCheckpoints(sessionID)
	if err != nil {
		a.addError(err)
		return
	}
	for _, cp := range cps {
		if cp.ID == checkpointID {
			cp.Files = append([]snapshots.FileMeta(nil), cp.Files...)
			a.confirmRevertCheckpoint(sessionID, cp)
			return
		}
	}
	a.status = a.tr("tui.revert.notFound")
	a.scr.Invalidate()
}

// confirmRevertCheckpoint — диалог подтверждения с bodyLines и двумя пунктами:
// apply (откатить) / cancel (ничего не менять). Esc тоже ничего не меняет.
func (a *fsApp) confirmRevertCheckpoint(sessionID string, cp snapshots.Meta) {
	items := []selectItem{
		{Label: a.tr("tui.revert.confirmApply"), Desc: a.tr("tui.revert.confirmApplyDesc"), Value: "apply"},
		{Label: a.tr("tui.revert.confirmCancel"), Value: "cancel"},
	}
	d := newSelectDialog(a.tr("tui.revert.confirmTitle", revertTimeLabel(cp.CreatedAt)), items, a.th, a.lang)
	d.bodyLines = a.revertConfirmBodyLines(cp, a.permissionWrapWidth())
	cpID := cp.ID
	a.openDialog(d, func(res DialogResult) {
		if !res.Accepted {
			return
		}
		if res.Value != "apply" {
			a.openSessionRevertPicker(sessionID)
			return
		}
		a.runRevertCheckpoint(sessionID, cpID)
	})
}

func (a *fsApp) runRevertCheckpoint(sessionID, checkpointID string) {
	res, err := a.rt.RevertSessionCheckpoint(sessionID, checkpointID)
	if err != nil {
		a.addError(err)
		a.openSessionRevertPicker(sessionID)
		return
	}
	if a.current != nil && a.current.ID == sessionID {
		if updated, gerr := a.rt.Storage.GetSession(sessionID); gerr == nil && updated != nil {
			a.current = updated
		}
		a.loadSessionTranscript(sessionID)
		a.refreshContextStats()
	}
	msg := a.tr("tui.revert.doneMsg", res.FilesRestored, res.FilesRemoved, len(res.Skipped))
	if res.Incomplete {
		msg += a.tr("tui.revert.incompleteShort")
	}
	if len(res.Skipped) > 0 {
		shown := 3
		if len(res.Skipped) < shown {
			shown = len(res.Skipped)
		}
		msg += "\n" + strings.Join(res.Skipped[:shown], "\n")
		if len(res.Skipped) > shown {
			msg += "\n" + a.tr("tui.revert.andMore", len(res.Skipped)-shown)
		}
	}
	if nl := strings.IndexByte(msg, '\n'); nl >= 0 {
		a.status = msg[:nl]
	} else {
		a.status = msg
	}
	a.addBlock(block{kind: blockPlain, text: msg})
	a.scr.Invalidate()
}
