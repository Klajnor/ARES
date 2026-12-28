package tui

import (
	"strings"

	"ares/internal/term"
)

// Контекстная справка по клавишам (F1 / Alt+7): открывается в любом окне и
// в любой момент, показывает подсказки текущего контекста (основной экран
// idle/running, строка поиска Ctrl+F, любой диалог) и при закрытии возвращает
// предыдущее состояние — в том числе тот же открытый диалог.

// isHelpKey — клавиша справки: F1 или Alt+7.
func isHelpKey(k term.Key) bool {
	return k.Kind == term.KeyF1 || (k.Alt && !k.Ctrl && k.Rune == '7')
}

// toggleContextHelp открывает или закрывает контекстную справку. Открытая
// поверх диалога справка запоминает его и возвращает при закрытии.
func (a *fsApp) toggleContextHelp() {
	if a.helpOpen {
		a.finishDialog(DialogResult{Closed: true})
		return
	}
	a.helpPrevDlg = a.dlg
	a.helpPrevDone = a.dlgDone
	content := a.contextHelpContent()
	d := newInfoDialog(a.tr("tui.help.hotkeys.title"), content, a.th, a.lang)
	a.openDialog(d, func(DialogResult) { a.restoreContextHelp() })
	a.helpOpen = true
}

// restoreContextHelp закрывает справку и возвращает диалог, открытый до неё
// (nil — обычный экран или строка поиска). Тот же объект диалога сохраняет
// фильтр, ввод, курсор и выделение.
func (a *fsApp) restoreContextHelp() {
	a.helpOpen = false
	prev := a.helpPrevDlg
	prevDone := a.helpPrevDone
	a.helpPrevDlg = nil
	a.helpPrevDone = nil
	a.dlg = prev
	a.dlgDone = prevDone
	a.dlgRect = dialogRect{}
}

// contextHelpContent собирает текст справки для текущего момента: первая
// строка — заголовок контекста, затем хоткеи (по одному на строку) и подсказка
// закрытия.
func (a *fsApp) contextHelpContent() string {
	lines := []string{a.contextHelpHeader()}
	switch {
	case a.dlg != nil:
		lines = append(lines, a.dialogHelpBody())
	case a.searchMode:
		lines = append(lines, a.tr("tui.help.ctx.search"))
	default:
		lines = append(lines, a.tr("tui.help.keys"))
		if a.running {
			lines = append(lines, a.tr("tui.help.ctx.runningCancel"))
		}
	}
	lines = append(lines, "", a.tr("tui.help.close"))
	return strings.Join(lines, "\n")
}

// contextHelpHeader — локализованный заголовок текущего контекста.
func (a *fsApp) contextHelpHeader() string {
	if a.dlg != nil {
		switch a.dlg.(type) {
		case *selectDialog:
			return a.tr("tui.help.now.select")
		case *confirmDialog:
			return a.tr("tui.help.now.confirm")
		case *inputDialog:
			return a.tr("tui.help.now.input")
		case *infoDialog:
			return a.tr("tui.help.now.info")
		case *treeDialog:
			return a.tr("tui.help.now.tree")
		default:
			return a.tr("tui.help.now.dialog")
		}
	}
	if a.searchMode {
		return a.tr("tui.help.now.search")
	}
	if a.running {
		return a.tr("tui.help.now.mainRunning")
	}
	return a.tr("tui.help.now.main")
}

// dialogHelpBody — хоткеи открытого диалога (по факту его HandleKey).
func (a *fsApp) dialogHelpBody() string {
	switch a.dlg.(type) {
	case *selectDialog:
		return a.tr("tui.help.ctx.select")
	case *confirmDialog:
		return a.tr("tui.help.ctx.confirm")
	case *inputDialog:
		return a.tr("tui.help.ctx.input")
	case *infoDialog:
		return a.tr("tui.help.ctx.info")
	case *treeDialog:
		return a.tr("tui.help.ctx.tree")
	default:
		return a.tr("tui.help.ctx.dialog")
	}
}
