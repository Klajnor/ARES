package tui

import (
	"strings"
)

const (
	// editorMaxRows — максимум видимых строк ввода (дальше — внутренний скролл).
	editorMaxRows = 6
	// historyLimit — максимум записей истории ввода.
	historyLimit = 100
	// editorPrompt — приглашение ввода в рамке редактора.
	editorPrompt = "› "
)

// Editor — многострочный редактор ввода: текст как []rune и курсор (строка, колонка).
type Editor struct {
	lines   [][]rune
	row     int
	col     int
	wantCol int // желаемая колонка для Up/Down

	history []string
	histIdx int // == len(history) — не просматриваем историю
	draft   string

	theme   *Theme
	maxRows int
	top     int // верхняя видимая строка (внутренний скролл)
	hshift  int // горизонтальный сдвиг строки с курсором
}

// NewEditor создаёт пустой редактор. th == nil — без цветов (mono).
func NewEditor(th *Theme) *Editor {
	if th == nil {
		th = NewTheme("mono", nil)
	}
	return &Editor{
		lines:   [][]rune{nil},
		theme:   th,
		maxRows: editorMaxRows,
	}
}

// Text возвращает текст редактора (строки через \n).
func (e *Editor) Text() string {
	parts := make([]string, len(e.lines))
	for i, l := range e.lines {
		parts[i] = string(l)
	}
	return strings.Join(parts, "\n")
}

// SetText заменяет текст и ставит курсор в конец.
func (e *Editor) SetText(s string) {
	s = strings.TrimRight(s, "\n")
	rows := strings.Split(s, "\n")
	e.lines = make([][]rune, len(rows))
	for i, r := range rows {
		e.lines[i] = []rune(r)
	}
	e.row = len(e.lines) - 1
	e.col = len(e.lines[e.row])
	e.wantCol = e.col
	e.top = 0
	e.hshift = 0
}

// Clear очищает текст вместе с состоянием просмотра истории.
func (e *Editor) Clear() {
	e.lines = [][]rune{nil}
	e.row, e.col, e.wantCol = 0, 0, 0
	e.top, e.hshift = 0, 0
	e.histIdx = len(e.history)
	e.draft = ""
}

// Empty сообщает, что текст пуст.
func (e *Editor) Empty() bool {
	return len(e.lines) == 1 && len(e.lines[0]) == 0
}

// RowCount — число строк текста.
func (e *Editor) RowCount() int { return len(e.lines) }

// Cursor возвращает позицию курсора (строка, колонка).
func (e *Editor) Cursor() (int, int) { return e.row, e.col }

// CursorOffset возвращает позицию курсора как смещение в рунах от начала текста.
func (e *Editor) CursorOffset() int {
	n := 0
	for i := 0; i < e.row && i < len(e.lines); i++ {
		n += len(e.lines[i]) + 1 // +1 — перенос строки
	}
	return n + e.col
}

// InsertRune вставляет руну в позицию курсора. Управляющие символы (C0/C1)
// заменяются пробелом: редактор выводит руны в кадр как есть.
func (e *Editor) InsertRune(r rune) {
	if isControlRune(r) {
		r = ' '
	}
	line := e.lines[e.row]
	line = append(line, 0)
	copy(line[e.col+1:], line[e.col:])
	line[e.col] = r
	e.lines[e.row] = line
	e.col++
	e.wantCol = e.col
}

// InsertString вставляет многострочный текст (paste) как есть. Escape-последовательности
// из буфера обмена удаляются, управляющие символы заменяются пробелами.
func (e *Editor) InsertString(s string) {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.ReplaceAll(s, "\t", "    ")
	s = sanitizeInput(s)
	for i, r := range strings.Split(s, "\n") {
		if i > 0 {
			e.newline()
		}
		for _, ch := range r {
			e.InsertRune(ch)
		}
	}
}

// newline разбивает текущую строку в позиции курсора.
func (e *Editor) newline() {
	line := e.lines[e.row]
	head := make([]rune, e.col)
	copy(head, line[:e.col])
	tail := make([]rune, len(line)-e.col)
	copy(tail, line[e.col:])
	e.lines[e.row] = head
	e.lines = append(e.lines, nil)
	copy(e.lines[e.row+2:], e.lines[e.row+1:])
	e.lines[e.row+1] = tail
	e.row++
	e.col = 0
	e.wantCol = 0
	e.top = 0
}

// Backspace удаляет руну слева от курсора (или склеивает строки).
func (e *Editor) Backspace() {
	if e.col > 0 {
		line := e.lines[e.row]
		e.lines[e.row] = append(line[:e.col-1], line[e.col:]...)
		e.col--
		e.wantCol = e.col
		return
	}
	if e.row == 0 {
		return
	}
	prev := e.lines[e.row-1]
	e.col = len(prev)
	e.lines[e.row-1] = append(prev, e.lines[e.row]...)
	e.lines = append(e.lines[:e.row], e.lines[e.row+1:]...)
	e.row--
	e.wantCol = e.col
}

// Delete удаляет руну справа от курсора (или склеивает со следующей строкой).
func (e *Editor) Delete() {
	line := e.lines[e.row]
	if e.col < len(line) {
		e.lines[e.row] = append(line[:e.col], line[e.col+1:]...)
		return
	}
	if e.row >= len(e.lines)-1 {
		return
	}
	e.lines[e.row] = append(line, e.lines[e.row+1]...)
	e.lines = append(e.lines[:e.row+1], e.lines[e.row+2:]...)
}

// MoveLeft сдвигает курсор влево (с переходом на предыдущую строку).
func (e *Editor) MoveLeft() {
	if e.col > 0 {
		e.col--
	} else if e.row > 0 {
		e.row--
		e.col = len(e.lines[e.row])
	}
	e.wantCol = e.col
}

// MoveRight сдвигает курсор вправо (с переходом на следующую строку).
func (e *Editor) MoveRight() {
	if e.col < len(e.lines[e.row]) {
		e.col++
	} else if e.row < len(e.lines)-1 {
		e.row++
		e.col = 0
	}
	e.wantCol = e.col
}

// MoveUp поднимает курсор на строку вверх, сохраняя желаемую колонку.
func (e *Editor) MoveUp() {
	if e.row == 0 {
		return
	}
	e.row--
	if e.wantCol > len(e.lines[e.row]) {
		e.col = len(e.lines[e.row])
	} else {
		e.col = e.wantCol
	}
}

// MoveDown опускает курсор на строку вниз, сохраняя желаемую колонку.
func (e *Editor) MoveDown() {
	if e.row >= len(e.lines)-1 {
		return
	}
	e.row++
	if e.wantCol > len(e.lines[e.row]) {
		e.col = len(e.lines[e.row])
	} else {
		e.col = e.wantCol
	}
}

// Home перемещает курсор в начало текущей строки.
func (e *Editor) Home() {
	e.col = 0
	e.wantCol = 0
}

// End перемещает курсор в конец текущей строки.
func (e *Editor) End() {
	e.col = len(e.lines[e.row])
	e.wantCol = e.col
}

// DocHome (Ctrl+A) — начало всего текста.
func (e *Editor) DocHome() {
	e.row, e.col, e.wantCol = 0, 0, 0
}

// DocEnd (Ctrl+E) — конец всего текста.
func (e *Editor) DocEnd() {
	e.row = len(e.lines) - 1
	e.col = len(e.lines[e.row])
	e.wantCol = e.col
}

// ClearAll (Ctrl+U) очищает весь текст.
func (e *Editor) ClearAll() {
	e.lines = [][]rune{nil}
	e.row, e.col, e.wantCol = 0, 0, 0
	e.top, e.hshift = 0, 0
}

// DeleteToLineEnd (Ctrl+K) удаляет текст от курсора до конца строки.
func (e *Editor) DeleteToLineEnd() {
	e.lines[e.row] = e.lines[e.row][:e.col]
	e.wantCol = e.col
}

// DeleteWord (Ctrl+W) удаляет слово слева от курсора.
func (e *Editor) DeleteWord() {
	if e.col == 0 {
		if e.row > 0 {
			e.Backspace()
		}
		return
	}
	line := e.lines[e.row]
	i := e.col
	for i > 0 && line[i-1] == ' ' {
		i--
	}
	for i > 0 && line[i-1] != ' ' {
		i--
	}
	e.lines[e.row] = append(line[:i], line[e.col:]...)
	e.col = i
	e.wantCol = i
}

// PushHistory добавляет текст в историю (без дублей подряд, лимит historyLimit).
func (e *Editor) PushHistory(text string) {
	text = strings.TrimRight(text, "\n")
	if strings.TrimSpace(text) == "" {
		return
	}
	if len(e.history) == 0 || e.history[len(e.history)-1] != text {
		e.history = append(e.history, text)
		if len(e.history) > historyLimit {
			e.history = e.history[len(e.history)-historyLimit:]
		}
	}
	e.histIdx = len(e.history)
	e.draft = ""
}

// HistoryLen — число записей истории (для тестов).
func (e *Editor) HistoryLen() int { return len(e.history) }

// HistoryPrev (Up на первой строке) — предыдущая запись истории.
func (e *Editor) HistoryPrev() bool {
	if len(e.history) == 0 || e.histIdx == 0 {
		return false
	}
	if e.histIdx == len(e.history) {
		e.draft = e.Text()
	}
	e.histIdx--
	e.SetText(e.history[e.histIdx])
	return true
}

// HistoryNext (Down на последней строке) — следующая запись истории или черновик.
func (e *Editor) HistoryNext() bool {
	if e.histIdx >= len(e.history) {
		return false
	}
	e.histIdx++
	if e.histIdx >= len(e.history) {
		e.SetText(e.draft)
		return true
	}
	e.SetText(e.history[e.histIdx])
	return true
}

// SetMaxRows задаёт максимум видимых строк редактора (1..editorMaxRows).
func (e *Editor) SetMaxRows(n int) {
	if n < 1 {
		n = 1
	}
	if n > editorMaxRows {
		n = editorMaxRows
	}
	e.maxRows = n
}

// visibleRows возвращает диапазон видимых строк (внутренний скролл вокруг курсора).
func (e *Editor) visibleRows() (int, int) {
	rows := e.maxRows
	if rows < 1 {
		rows = 1
	}
	if len(e.lines) <= rows {
		e.top = 0
		return 0, len(e.lines)
	}
	if e.row < e.top {
		e.top = e.row
	}
	if e.row >= e.top+rows {
		e.top = e.row - rows + 1
	}
	if e.top < 0 {
		e.top = 0
	}
	if e.top > len(e.lines)-rows {
		e.top = len(e.lines) - rows
	}
	return e.top, e.top + rows
}

// Render рисует рамку редактора (╭─╮ │ ╰─╯) шириной width: рамка цветом
// borderAccent (редактор всегда в фокусе), prompt «› », курсор — инверсный символ,
// высота 1..6 строк (растёт по содержимому, дальше внутренний скролл),
// при длинной строке — горизонтальный сдвиг.
func (e *Editor) Render(width int) []string {
	if width < 8 {
		width = 8
	}
	inner := width - 4 // "│ " + контент + " │"
	if inner < 1 {
		inner = 1
	}
	first, last := e.visibleRows()
	promptW := len([]rune(editorPrompt))
	avail := inner - promptW
	if avail < 1 {
		avail = 1
	}
	// Горизонтальный сдвиг строки с курсором.
	curLine := e.lines[e.row]
	colW := 0
	for i := 0; i < e.col && i < len(curLine); i++ {
		colW += RuneWidth(curLine[i])
	}
	if colW-e.hshift > avail-1 {
		e.hshift = colW - avail + 1
	}
	if colW < e.hshift {
		e.hshift = colW
	}
	if e.hshift < 0 {
		e.hshift = 0
	}

	border := e.theme.Style("╭"+strings.Repeat("─", width-2)+"╮", RoleBorderAccent)
	bottom := e.theme.Style("╰"+strings.Repeat("─", width-2)+"╯", RoleBorderAccent)
	bar := e.theme.Style("│", RoleBorderAccent)

	out := make([]string, 0, last-first+2)
	out = append(out, border)
	for r := first; r < last; r++ {
		var content string
		if r == e.row {
			content = e.theme.Style(editorPrompt, RoleAccent) + e.renderLine(e.lines[r], e.col, e.hshift, avail)
		} else {
			content = strings.Repeat(" ", promptW) + e.renderLine(e.lines[r], -1, 0, avail)
		}
		out = append(out, bar+" "+PadRight(content, inner)+" "+bar)
	}
	out = append(out, bottom)
	return out
}

// renderLine собирает видимую часть строки с учётом горизонтального сдвига
// (в колонках). col ≥ 0 — позиция курсора: символ под курсором инвертируется.
func (e *Editor) renderLine(line []rune, col, shift, avail int) string {
	// Начало окна: первый символ, чей правый край правее сдвига.
	start := 0
	acc := 0
	for start < len(line) {
		rw := RuneWidth(line[start])
		if rw > 0 && acc+rw > shift {
			break
		}
		acc += rw
		start++
	}
	var b strings.Builder
	w := 0
	cursorShown := false
	for i := start; i < len(line); i++ {
		rw := RuneWidth(line[i])
		if rw > 0 && w+rw > avail {
			break
		}
		if col >= 0 && i == col {
			b.WriteString(e.theme.Reverse(string(line[i])))
			cursorShown = true
		} else {
			b.WriteRune(line[i])
		}
		w += rw
	}
	if col >= 0 && !cursorShown && col >= len(line) && w < avail {
		// Курсор в конце строки — инверсный пробел.
		b.WriteString(e.theme.Reverse(" "))
	}
	return b.String()
}
