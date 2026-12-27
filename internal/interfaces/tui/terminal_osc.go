package tui

import (
	"io"
	"strings"
)

// OSC-последовательности полноэкранного TUI (не текст, i18n не нужна).
// Терминалы без поддержки молча игнорируют неизвестные OSC.
const (
	oscTitlePrefix  = "\x1b]0;"
	oscTitleReset   = "\x1b]0;\x07"
	oscProgressBusy = "\x1b]9;4;3;\x07" // indeterminate: есть локальный ход/операция
	oscProgressIdle = "\x1b]9;4;0;\x07" // сброс/нет локальных ходов и операций
	oscST           = "\x07"
	oscBell         = "\a"
)

// sanitizeTerminalTitle убирает управляющие символы (C0/C1) и переводы строк из заголовка окна.
func sanitizeTerminalTitle(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) {
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

// terminalTitle — заголовок окна: «ARES — название (или id) активной сессии», иначе «ARES».
func (a *fsApp) terminalTitle() string {
	if a.current == nil {
		return "ARES"
	}
	name := sanitizeTerminalTitle(a.current.Title)
	if name == "" {
		name = sanitizeTerminalTitle(a.current.ID)
	}
	if name == "" {
		return "ARES"
	}
	return "ARES — " + name
}

// writeOSC пишет escape-последовательность в терминал (best-effort, вне кадра).
func (a *fsApp) writeOSC(seq string) {
	if a.term == nil {
		return
	}
	if w := a.term.Out(); w != nil {
		_, _ = io.WriteString(w, seq)
	}
}

// syncTerminalTitle пишет OSC 0 при смене заголовка (старт, переключение/переименование сессии).
func (a *fsApp) syncTerminalTitle() {
	title := a.terminalTitle()
	if title == a.titleShown {
		return
	}
	a.titleShown = title
	a.writeOSC(oscTitlePrefix + title + oscST)
}

// syncTerminalProgress пишет OSC 9;4 по переходам: есть локальный ход или операция → indeterminate (3),
// не осталось ни одного → 0. Вызывается из draw (флаги сравниваются, не каждый кадр).
func (a *fsApp) syncTerminalProgress() {
	busy := a.anyRunning()
	if busy == a.progressShown {
		return
	}
	a.progressShown = busy
	if busy {
		a.writeOSC(oscProgressBusy)
		return
	}
	a.writeOSC(oscProgressIdle)
}

// notifyBell — best-effort звуковой сигнал терминала (фон: завершение хода, ask_user).
func (a *fsApp) notifyBell() {
	a.writeOSC(oscBell)
}
