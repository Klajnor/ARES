package tui

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// RuneWidth — ширина руны в терминальных колонках: 0 для комбинирующих и
// управляющих символов, 2 для широких (CJK, эмодзи), 1 для остальных.
func RuneWidth(r rune) int {
	switch {
	case r == 0:
		return 0
	case r < 0x20 || (r >= 0x7f && r < 0xa0):
		return 0
	case unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || unicode.Is(unicode.Cf, r):
		return 0
	case isWideRune(r):
		return 2
	}
	return 1
}

// isWideRune сообщает, что руна занимает две колонки.
func isWideRune(r rune) bool {
	return r >= 0x1100 && (r <= 0x115f || // хангыль Jamo
		r == 0x2329 || r == 0x232a ||
		(r >= 0x2e80 && r <= 0xa4cf && r != 0x303f) || // CJK, хирагана, катакана, иероглифы
		(r >= 0xac00 && r <= 0xd7a3) || // слоги хангыля
		(r >= 0xf900 && r <= 0xfaff) || // CJK compatibility ideographs
		(r >= 0xfe30 && r <= 0xfe6f) || // CJK compatibility forms
		(r >= 0xff00 && r <= 0xff60) || // полноширинные формы
		(r >= 0xffe0 && r <= 0xffe6) ||
		(r >= 0x1f300 && r <= 0x1f64f) || // эмодзи
		(r >= 0x1f900 && r <= 0x1f9ff) ||
		(r >= 0x20000 && r <= 0x3fffd))
}

// atomKind — вид атома разбора строки.
type atomKind int

const (
	atomRune atomKind = iota
	atomEsc
	atomSpace
)

// atom — минимальный неделимый фрагмент строки: escape-последовательность
// (нулевой ширины и не разрывается), пробел или печатная руна.
type atom struct {
	text  string
	width int
	kind  atomKind
}

// splitAtoms разбирает строку на атомы, сохраняя SGR/CSI/OSC-последовательности
// целиком и не считая их ширину.
func splitAtoms(s string) []atom {
	atoms := make([]atom, 0, len(s))
	for i := 0; i < len(s); {
		if s[i] == 0x1b && i+1 < len(s) && (s[i+1] == '[' || s[i+1] == ']') {
			j := i + 2
			if s[i+1] == ']' {
				// OSC-последовательность: до BEL или ST (ESC \).
				for j < len(s) && s[j] != 0x07 && !(s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\') {
					j++
				}
				switch {
				case j < len(s) && s[j] == 0x07:
					j++
				case j+1 < len(s):
					j += 2
				}
			} else {
				// CSI: до финального байта 0x40..0x7e.
				for j < len(s) && !(s[j] >= 0x40 && s[j] <= 0x7e) {
					j++
				}
				if j < len(s) {
					j++
				}
			}
			atoms = append(atoms, atom{text: s[i:j], kind: atomEsc})
			i = j
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		seg := s[i : i+size]
		i += size
		if r == ' ' || r == '\t' {
			atoms = append(atoms, atom{text: seg, width: 1, kind: atomSpace})
			continue
		}
		atoms = append(atoms, atom{text: seg, width: RuneWidth(r), kind: atomRune})
	}
	return atoms
}

// StringWidth — ширина строки в колонках (escape-последовательности не считаются).
func StringWidth(s string) int {
	w := 0
	for _, a := range splitAtoms(s) {
		w += a.width
	}
	return w
}

// applySGR обновляет «активный» SGR-префикс по очередной последовательности:
// нужен, чтобы продолжение разорванного стиля сохраняло цвет на следующей строке.
func applySGR(active, esc string) string {
	if !strings.HasPrefix(esc, "\x1b[") || !strings.HasSuffix(esc, "m") {
		return active
	}
	params := esc[2 : len(esc)-1]
	if params == "" || params == "0" {
		return ""
	}
	if rest := strings.TrimPrefix(params, "0;"); rest != params {
		if rest == "" {
			return ""
		}
		return "\x1b[" + rest + "m"
	}
	return active + esc
}

// WordWrap переносит текст по словам в колонки width. Учитываются переносы
// строк исходного текста, широкие символы и уже вставленные SGR-последовательности
// (они не разрываются и не занимают колонок; разорванный стиль продолжается).
func WordWrap(text string, width int) []string {
	return WordWrapFunc(text, func(int) int { return width })
}

// WordWrapFunc — то же, что WordWrap, но ширину каждой строки результата
// (0 — первая) спрашивает у widthAt: блоку с префиксом (метка роли) первая
// строка нужна уже остальных, иначе префикс выводит её за пределы окна.
func WordWrapFunc(text string, widthAt func(row int) int) []string {
	out := make([]string, 0, 4)
	for _, line := range strings.Split(text, "\n") {
		base := len(out)
		out = append(out, wrapLineFunc(line, func(row int) int { return widthAt(base + row) })...)
	}
	if len(out) == 0 {
		out = append(out, "")
	}
	return out
}

// wrapKeepWords переносит текст по словам в колонки width, как WordWrap, но
// слово шире строки НЕ рвётся посимвольно: оно переносится на отдельную строку
// целиком (строка может оказаться шире width — её листают ←/→).
func wrapKeepWords(text string, width int) []string {
	out := make([]string, 0, 4)
	for _, line := range strings.Split(text, "\n") {
		out = append(out, wrapLineMode(line, func(int) int { return width }, true)...)
	}
	if len(out) == 0 {
		out = append(out, "")
	}
	return out
}

// wrapLineFunc переносит одну строку (без переводов строки), спрашивая ширину
// очередной строки результата (0 — первая) у widthAt.
func wrapLineFunc(line string, widthAt func(row int) int) []string {
	return wrapLineMode(line, widthAt, false)
}

// wrapLineMode — общая реализация переноса строки; keepWords=true не рвёт слова
// шире строки, а переносит их на отдельную строку целиком.
func wrapLineMode(line string, widthAt func(row int) int, keepWords bool) []string {
	atoms := splitAtoms(line)
	if len(atoms) == 0 {
		return []string{""}
	}
	// activeAt[i] — активный SGR-префикс после первых i атомов.
	activeAt := make([]string, len(atoms)+1)
	for i, a := range atoms {
		activeAt[i+1] = activeAt[i]
		if a.kind == atomEsc {
			activeAt[i+1] = applySGR(activeAt[i], a.text)
		}
	}
	// Слова — последовательности не-пробельных атомов; пробелы запоминаются
	// как разделитель перед словом.
	type chunk struct {
		lo, hi int
		width  int
		spaces int
	}
	var chunks []chunk
	for i := 0; i < len(atoms); {
		sp := 0
		for i < len(atoms) && atoms[i].kind == atomSpace {
			sp++
			i++
		}
		if i >= len(atoms) {
			break
		}
		lo := i
		w := 0
		for i < len(atoms) && atoms[i].kind != atomSpace {
			w += atoms[i].width
			i++
		}
		chunks = append(chunks, chunk{lo: lo, hi: i, width: w, spaces: sp})
	}
	if len(chunks) == 0 {
		return []string{""}
	}

	var rows [][]int
	// rowWidth — ширина строки результата, которую сейчас заполняем.
	rowWidth := func() int {
		w := widthAt(len(rows))
		if w < 1 {
			w = 1
		}
		return w
	}
	cur := []int{}
	curW := 0
	curStart := -1
	flush := func() {
		rows = append(rows, cur)
		cur = nil
		curW = 0
		curStart = -1
	}
	addRange := func(lo, hi int) {
		if curStart < 0 {
			curStart = lo
		}
		for k := lo; k < hi; k++ {
			cur = append(cur, k)
			curW += atoms[k].width
		}
	}
	for _, ch := range chunks {
		need := ch.width
		if curStart >= 0 {
			need += ch.spaces
		}
		if curW+need <= rowWidth() {
			if curStart >= 0 && ch.spaces > 0 {
				for k := ch.lo - ch.spaces; k < ch.lo; k++ {
					cur = append(cur, k)
					curW++
				}
			}
			addRange(ch.lo, ch.hi)
			continue
		}
		// Слово не помещается в остаток строки: переносим на новую.
		if curStart >= 0 {
			flush()
		}
		if ch.width <= rowWidth() {
			addRange(ch.lo, ch.hi)
			continue
		}
		if keepWords {
			// Слово шире строки — не рвём, оставляем на отдельной строке целиком.
			addRange(ch.lo, ch.hi)
			continue
		}
		// Слово шире строки — рвём посимвольно.
		for k := ch.lo; k < ch.hi; k++ {
			if atoms[k].width > 0 && curW+atoms[k].width > rowWidth() && curStart >= 0 {
				flush()
			}
			addRange(k, k+1)
		}
	}
	if curStart >= 0 || len(rows) == 0 {
		flush()
	}

	out := make([]string, 0, len(rows))
	for _, idxs := range rows {
		if len(idxs) == 0 {
			out = append(out, "")
			continue
		}
		var b strings.Builder
		b.WriteString(activeAt[idxs[0]])
		for _, k := range idxs {
			b.WriteString(atoms[k].text)
		}
		if last := idxs[len(idxs)-1]; activeAt[last+1] != "" {
			b.WriteString("\x1b[0m")
		}
		out = append(out, b.String())
	}
	return out
}

// Truncate обрезает строку до width колонок, добавляя «…» при усечении.
func Truncate(text string, width int) string {
	if width <= 0 {
		return ""
	}
	if StringWidth(text) <= width {
		return text
	}
	var b strings.Builder
	active := ""
	w := 0
	limit := width - 1 // место под «…»
	for _, a := range splitAtoms(text) {
		if a.kind == atomEsc {
			b.WriteString(a.text)
			active = applySGR(active, a.text)
			continue
		}
		if w+a.width > limit {
			break
		}
		b.WriteString(a.text)
		w += a.width
	}
	b.WriteString("…")
	if active != "" {
		b.WriteString("\x1b[0m")
	}
	return b.String()
}

// cutCells возвращает видимый срез строки: колонки [off, off+width) с учётом
// широких рун и SGR-последовательностей (они не занимают колонок); при скрытом
// тексте слева/справа ставит «…» (не выходя за width). При off == 0 ведёт себя
// как Truncate(text, width) (та же «…» при усечении).
func cutCells(text string, off, width int) string {
	if width <= 0 {
		return ""
	}
	if off <= 0 {
		return Truncate(text, width)
	}
	total := StringWidth(text)
	if off >= total {
		return ""
	}
	leftMark := off > 0
	rightMark := off+width < total
	budget := width
	if leftMark {
		budget--
	}
	if rightMark {
		budget--
	}
	if budget < 1 {
		budget = 1
	}
	atoms := splitAtoms(text)
	pos := 0
	i := 0
	active := ""
	// Пропускаем колонки до off: SGR-последовательности обновляют активный
	// стиль, широкую руну на границе не разрезаем (она начнёт видимую часть).
	for i < len(atoms) {
		a := atoms[i]
		if a.kind == atomEsc {
			active = applySGR(active, a.text)
			i++
			continue
		}
		if pos+a.width <= off {
			pos += a.width
			i++
			continue
		}
		break
	}
	var b strings.Builder
	if active != "" {
		b.WriteString(active)
	}
	if leftMark {
		b.WriteString("…")
	}
	used := 0
	for i < len(atoms) {
		a := atoms[i]
		if a.kind == atomEsc {
			b.WriteString(a.text)
			active = applySGR(active, a.text)
			i++
			continue
		}
		if used+a.width > budget {
			break
		}
		b.WriteString(a.text)
		used += a.width
		i++
	}
	if rightMark {
		b.WriteString("…")
	}
	if active != "" {
		b.WriteString("\x1b[0m")
	}
	return b.String()
}

// PadRight дополняет строку пробелами справа до width колонок.
func PadRight(text string, width int) string {
	w := StringWidth(text)
	if w > width {
		return Truncate(text, width)
	}
	return text + strings.Repeat(" ", width-w)
}

// PadLeft дополняет строку пробелами слева до width колонок.
func PadLeft(text string, width int) string {
	w := StringWidth(text)
	if w > width {
		return Truncate(text, width)
	}
	return strings.Repeat(" ", width-w) + text
}
