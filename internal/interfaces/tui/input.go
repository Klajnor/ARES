package tui

import (
	"strings"

	"ares/internal/i18n"
	"ares/internal/term"
)

// inputDialog — модальный диалог однострочного ввода (настройки, ключ, URL,
// имя модели). Маскированный режим показывает по одному «*» на руну.
type inputDialog struct {
	title   string
	prompt  string
	text    []rune
	cur     int
	masked  bool
	maxRows int

	th   *Theme
	hint string

	// Из последнего Render: строка поля ввода (0-based в строках диалога) и
	// индекс первой показанной руны (горизонтальное окно) — для клика мышью.
	inputRow int
	winStart int
}

// HandleMouse: левый клик по строке ввода ставит курсор в позицию по колонке
// (clamp по длине текста, широкие руны — по середине ячейки); остальное — игнор.
func (d *inputDialog) HandleMouse(k term.Key, relCol, relRow, w, h int) bool {
	if k.MouseButton != term.MouseLeft || relRow != d.inputRow {
		return false
	}
	col := relCol - 2 // рамка (1) + пробел (1)
	if col < 0 {
		return false
	}
	x := 0
	pos := d.winStart
	if pos < 0 {
		pos = 0
	}
	if pos > len(d.text) {
		pos = len(d.text)
	}
	for pos < len(d.text) {
		rw := 1
		if !d.masked {
			rw = RuneWidth(d.text[pos])
			if rw < 1 {
				rw = 1
			}
		}
		if col < x+rw {
			if col-x >= (rw+1)/2 {
				pos++
			}
			break
		}
		x += rw
		pos++
	}
	if pos < 0 {
		pos = 0
	}
	if pos > len(d.text) {
		pos = len(d.text)
	}
	d.cur = pos
	return true
}

// cleanSingleLine превращает произвольный текст в однострочный ввод:
// переводы строк/табуляции → пробел, escape-последовательности и управляющие
// символы вычищаются.
func cleanSingleLine(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\t", " ")
	s = sanitizeInput(s)
	var b strings.Builder
	for _, r := range s {
		if printableRune(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// newInputDialog создаёт диалог ввода с начальным значением и курсором в конце.
func newInputDialog(title, prompt, initial string, masked bool, th *Theme, lang string) *inputDialog {
	if th == nil {
		th = NewTheme("mono", nil)
	}
	text := []rune(cleanSingleLine(initial))
	return &inputDialog{
		title:  sanitizeText(title),
		prompt: sanitizeText(prompt),
		text:   text,
		cur:    len(text),
		masked: masked,
		th:     th,
		hint:   i18n.T(lang, "tui.dlg.hint.input"),
	}
}

// Title — заголовок диалога.
func (d *inputDialog) Title() string { return d.title }

// SetMaxRows ограничивает высоту диалога (строки подсказки урезаются).
func (d *inputDialog) SetMaxRows(n int) { d.maxRows = n }

// Value — текущее значение поля ввода.
func (d *inputDialog) Value() string { return string(d.text) }

// Cursor — позиция курсора в рунах.
func (d *inputDialog) Cursor() int { return d.cur }

func (d *inputDialog) insertRune(r rune) {
	d.text = append(d.text, 0)
	copy(d.text[d.cur+1:], d.text[d.cur:])
	d.text[d.cur] = r
	d.cur++
}

func (d *inputDialog) insertString(s string) {
	for _, r := range s {
		if !printableRune(r) {
			continue
		}
		d.insertRune(r)
	}
}

func (d *inputDialog) deleteWord() {
	end := d.cur
	start := end
	for start > 0 && d.text[start-1] == ' ' {
		start--
	}
	for start > 0 && d.text[start-1] != ' ' {
		start--
	}
	if start == end {
		return
	}
	d.text = append(d.text[:start], d.text[end:]...)
	d.cur = start
}

// HandleKey: печать и вставка в курсор, Backspace/Delete, стрелки, Home/End,
// Ctrl+A/E/U/K/W; Enter — принять, Esc/Ctrl+C — отмена.
func (d *inputDialog) HandleKey(k term.Key) DialogResult {
	switch k.Kind {
	case term.KeyEsc, term.KeyCtrlC:
		return DialogResult{Closed: true}
	case term.KeyEnter:
		return DialogResult{Closed: true, Accepted: true, Value: string(d.text)}
	case term.KeyBackspace:
		if d.cur > 0 {
			d.text = append(d.text[:d.cur-1], d.text[d.cur:]...)
			d.cur--
		}
	case term.KeyDelete:
		if d.cur < len(d.text) {
			d.text = append(d.text[:d.cur], d.text[d.cur+1:]...)
		}
	case term.KeyLeft:
		if d.cur > 0 {
			d.cur--
		}
	case term.KeyRight:
		if d.cur < len(d.text) {
			d.cur++
		}
	case term.KeyHome, term.KeyCtrlA:
		d.cur = 0
	case term.KeyEnd, term.KeyCtrlE:
		d.cur = len(d.text)
	case term.KeyCtrlU:
		d.text = nil
		d.cur = 0
	case term.KeyCtrlK:
		d.text = d.text[:d.cur]
	case term.KeyCtrlW:
		d.deleteWord()
	case term.KeyPaste:
		d.insertString(cleanSingleLine(k.Paste))
	case term.KeyRune:
		if k.Ctrl || k.Alt || !printableRune(k.Rune) {
			return DialogResult{}
		}
		d.insertRune(k.Rune)
	}
	return DialogResult{}
}

// cursorCell — видимая ячейка курсора: инверсия в цветной теме, «▌» в mono.
func (d *inputDialog) cursorCell(cell string, w int) string {
	if d.th != nil && !d.th.Mono {
		return d.th.Reverse(cell)
	}
	if w > 1 {
		return "▌" + strings.Repeat(" ", w-1)
	}
	return "▌"
}

// inputCell — строка ввода ровно cw колонок: горизонтальное окно вокруг
// курсора, маска в режиме пароля, курсор поверх текущей позиции.
func (d *inputDialog) inputCell(cw int) string {
	avail := cw
	if avail < 1 {
		avail = 1
	}
	disp := d.text
	if d.masked {
		disp = make([]rune, len(d.text))
		for i := range disp {
			disp[i] = '*'
		}
	}
	cur := d.cur
	if cur < 0 {
		cur = 0
	}
	if cur > len(disp) {
		cur = len(disp)
	}
	cursorW := 1
	if cur < len(disp) {
		if w := RuneWidth(disp[cur]); w > 1 {
			cursorW = w
		}
	}
	// Окно: идём влево от курсора, пока содержимое + ячейка курсора помещается.
	start := cur
	used := 0
	for start > 0 {
		w := RuneWidth(disp[start-1])
		if w < 1 {
			w = 1
		}
		if used+cursorW+w > avail {
			break
		}
		used += w
		start--
	}
	d.winStart = start
	var b strings.Builder
	col := 0
	for i := start; i < len(disp) && col < avail; i++ {
		r := disp[i]
		w := RuneWidth(r)
		if w < 1 {
			w = 1
		}
		if i == cur {
			if col+w > avail {
				break
			}
			b.WriteString(d.cursorCell(string(r), w))
			col += w
			continue
		}
		if col+w > avail {
			break
		}
		b.WriteRune(r)
		col += w
	}
	if cur >= len(disp) && col < avail {
		b.WriteString(d.cursorCell(" ", 1))
		col++
	}
	cell := b.String()
	if w := StringWidth(cell); w < cw {
		cell += strings.Repeat(" ", cw-w)
	} else if w > cw {
		cell = Truncate(cell, cw)
	}
	return d.th.Style(cell, RoleText)
}

// Render рисует рамку, подсказку (с переносом), строку ввода и подсказку
// клавиш в нижней рамке; каждая строка — ровно width колонок.
func (d *inputDialog) Render(width int) []string {
	if width < 8 {
		width = 8
	}
	cw := width - 4
	var promptLines []string
	if strings.TrimSpace(d.prompt) != "" {
		promptLines = WordWrap(d.prompt, cw)
	}
	if d.maxRows > 0 {
		avail := d.maxRows - 3 // рамка (2) + строка ввода (1)
		if avail < 0 {
			avail = 0
		}
		if len(promptLines) > avail {
			promptLines = promptLines[:avail]
		}
	}
	out := make([]string, 0, len(promptLines)+4)
	out = append(out, dialogBorder("╭", "╮", d.title, width, d.th))
	for _, ln := range promptLines {
		out = append(out, dialogRow(d.th.Style(fitCell(ln, cw), RoleMuted), d.th))
	}
	out = append(out, dialogRow(d.inputCell(cw), d.th))
	d.inputRow = len(out) - 1
	out = append(out, dialogBorder("╰", "╯", d.hint, width, d.th))
	return fitDialogLines(out, width)
}
