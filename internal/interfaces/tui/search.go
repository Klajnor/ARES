package tui

import (
	"strings"

	"ares/internal/term"
)

// Поиск по транскрипту (Ctrl+F) в полноэкранном TUI: строка поиска занимает
// строку футера (геометрия кадра не меняется) и ищет регистронезависимую
// подстроку по чистым текстовым строкам текущего транскрипта.

// resetSearch закрывает строку поиска и очищает запрос/совпадения.
func (a *fsApp) resetSearch() {
	a.searchMode = false
	a.searchQuery = ""
	a.searchMatches = nil
	a.searchIdx = 0
	if a.scr != nil {
		a.scr.Invalidate()
	}
}

// stripSearchANSI убирает escape-последовательности (SGR темы и прочие) из
// строки транскрипта перед поиском, чтобы цвет не разрывал слова.
func stripSearchANSI(s string) string {
	if !strings.ContainsRune(s, 0x1b) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] == 0x1b {
			i += len(escSequence(s[i:]))
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// recomputeSearchMatches пересчитывает строки транскрипта с совпадениями запроса.
// jumpToFirst — при редактировании запроса перейти к первому совпадению сверху;
// false — сохранить текущую позицию пользователя (живое обновление при новых блоках).
func (a *fsApp) recomputeSearchMatches(jumpToFirst bool) {
	prev := a.searchIdx
	a.searchMatches = nil
	if a.searchQuery == "" {
		a.searchIdx = 0
		return
	}
	w, _ := a.termSize()
	r := a.newFrameRenderer(w)
	lines := a.transcriptLines(r)
	q := strings.ToLower(a.searchQuery)
	for i, ln := range lines {
		if strings.Contains(strings.ToLower(stripSearchANSI(ln)), q) {
			a.searchMatches = append(a.searchMatches, i)
		}
	}
	if len(a.searchMatches) == 0 {
		a.searchIdx = 0
		return
	}
	if jumpToFirst {
		a.searchIdx = 0
		a.jumpToCurrentSearchMatch()
		return
	}
	a.searchIdx = prev
	if a.searchIdx >= len(a.searchMatches) {
		a.searchIdx = len(a.searchMatches) - 1
	}
	if a.searchIdx < 0 {
		a.searchIdx = 0
	}
}

// jumpToCurrentSearchMatch прокручивает транскрипт так, чтобы строка текущего
// совпадения оказалась в середине видимого окна.
func (a *fsApp) jumpToCurrentSearchMatch() {
	if a.searchIdx < 0 || a.searchIdx >= len(a.searchMatches) {
		return
	}
	lineIdx := a.searchMatches[a.searchIdx]
	w, _ := a.termSize()
	r := a.newFrameRenderer(w)
	lines := a.transcriptLines(r)
	n := len(lines)
	// Высота окна транскрипта: как bodyH последнего кадра; вне draw (тесты) —
	// та же оценка, что в draw (терминал минус шапка/редактор/футер).
	rows := a.bodyH
	if rows < 1 {
		_, h := a.termSize()
		rows = h - 5
	}
	if rows < 1 {
		rows = 1
	}
	if a.running {
		// В viewportLines при ходе одна строка уходит под спиннер.
		rows--
	}
	if rows < 1 {
		rows = 1
	}
	targetEnd := lineIdx + 1 + rows/2
	if targetEnd > n {
		targetEnd = n
	}
	desired := n - targetEnd // a.scroll — отступ снизу транскрипта
	if desired < 0 {
		desired = 0
	}
	if desired > n {
		desired = n
	}
	a.scroll = desired
}

// stepSearch переходит к следующему (delta=+1) или предыдущему (delta=-1)
// совпадению циклически.
func (a *fsApp) stepSearch(delta int) {
	a.recomputeSearchMatches(false)
	n := len(a.searchMatches)
	if n == 0 {
		return
	}
	a.searchIdx = ((a.searchIdx+delta)%n + n) % n
	a.jumpToCurrentSearchMatch()
}

// handleSearchKey обрабатывает клавиши, пока открыта строка поиска. Вызывается
// из handleKey только при a.dlg == nil. Esc/Ctrl+C/Ctrl+D закрывают только поиск
// (не отменяют ход и не завершают приложение).
func (a *fsApp) handleSearchKey(k term.Key) {
	if k.Ctrl && !k.Alt && (k.Rune == 'f' || k.Rune == 'F') {
		// Повторный Ctrl+F в строке поиска — следующее совпадение (как в браузере).
		a.stepSearch(1)
		if a.scr != nil {
			a.scr.Invalidate()
		}
		return
	}
	switch k.Kind {
	case term.KeyEsc, term.KeyCtrlC, term.KeyCtrlD:
		a.resetSearch()
		return
	case term.KeyEnter:
		if k.Shift {
			a.stepSearch(-1)
		} else {
			a.stepSearch(1)
		}
	case term.KeyDown:
		a.stepSearch(1)
	case term.KeyUp:
		a.stepSearch(-1)
	case term.KeyBackspace:
		if rs := []rune(a.searchQuery); len(rs) > 0 {
			a.searchQuery = string(rs[:len(rs)-1])
			a.recomputeSearchMatches(true)
		}
	case term.KeyCtrlU:
		a.searchQuery = ""
		a.recomputeSearchMatches(true)
	case term.KeyPaste:
		if cleaned := cleanSingleLine(k.Paste); cleaned != "" {
			a.searchQuery += cleaned
			a.recomputeSearchMatches(true)
		}
	default:
		if k.Kind == term.KeyRune && !k.Ctrl && !k.Alt && printableRune(k.Rune) {
			a.searchQuery += string(k.Rune)
			a.recomputeSearchMatches(true)
		}
	}
	if a.scr != nil {
		a.scr.Invalidate()
	}
}

// searchBarLine — строка поиска вместо подсказки футера (ширина не больше w).
func (a *fsApp) searchBarLine(r *renderer, w int) string {
	cur := 0
	total := len(a.searchMatches)
	if total > 0 {
		cur = a.searchIdx + 1
	}
	line := a.tr("tui.search.bar", sanitizeText(a.searchQuery), cur, total)
	return a.th.Style(Truncate(line, w), RoleFooterHint)
}
