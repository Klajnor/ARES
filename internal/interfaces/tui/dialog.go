package tui

import (
	"fmt"
	"strings"

	"ares/internal/i18n"
	"ares/internal/term"
)

// Модальные диалоги полноэкранного TUI (этап 2b, по мотивам pi): отдельный
// слой оверлеев поверх обычного кадра. Пока диалог открыт, он захватывает всё
// клавиатурное управление — ввод в редактор, попап подсказок и скролл
// транскрипта недоступны; одновременно открыт только один диалог.

const (
	// dialogWidthPercent — доля ширины терминала, которую занимает диалог.
	dialogWidthPercent = 85
	// dialogBaseWidth — минимальная ширина диалога на терминалах от ~85 колонок
	// (исторические 72 колонки, чтобы не ухудшать чтение на 80-колоночных).
	dialogBaseWidth = 72
	// dialogMinWidth — минимальная ширина диалога.
	dialogMinWidth = 20
	// dialogDefaultRows — видимых строк содержимого, если высота не задана.
	dialogDefaultRows = 12
)

// Dialog — модальный диалог (оверлей) поверх полноэкранного кадра.
type Dialog interface {
	// Title — заголовок диалога (выводится в верхней строке рамки).
	Title() string
	// Render рисует диалог шириной width колонок; каждая строка — ровно width.
	Render(width int) []string
	// HandleKey обрабатывает нажатие клавиши.
	HandleKey(k term.Key) DialogResult
}

// DialogResult — итог обработки клавиши диалогом.
type DialogResult struct {
	Closed   bool   // диалог закрыт (Enter/Esc/горячая клавиша)
	Accepted bool   // диалог подтверждён/принят (а не отменён)
	Value    string // выбранное значение: id элемента, "yes"/"no" для confirm
}

// ---------------- рамка и вспомогательные функции ----------------

// dialogWidth — ширина диалога: ~85% ширины терминала, но не уже 72 колонок
// (на узких терминалах — терминал − 2), минимум 20 и не шире терминала.
func dialogWidth(termW int) int {
	w := termW * dialogWidthPercent / 100
	if w < dialogBaseWidth {
		w = dialogBaseWidth
	}
	if w > termW-2 {
		w = termW - 2
	}
	if w < dialogMinWidth {
		w = dialogMinWidth
	}
	if w > termW {
		w = termW
	}
	if w < 1 {
		w = 1
	}
	return w
}

// overlayMaxRows — максимальная высота диалога поверх кадра: ~85% высоты
// терминала, но не меньше 3 строк.
func overlayMaxRows(termH int) int {
	maxRows := termH * dialogWidthPercent / 100
	if maxRows < 3 {
		maxRows = 3
	}
	return maxRows
}

// dialogBorder — строка рамки: угол + «─ текст ───…» + угол, цвет borderAccent.
func dialogBorder(left, right, text string, width int, th *Theme) string {
	inner := width - 2
	if inner < 0 {
		inner = 0
	}
	var b strings.Builder
	b.WriteString(left)
	rest := inner
	if text != "" && inner >= 6 {
		label := Truncate(text, inner-3)
		b.WriteString("─ " + label + " ")
		rest = inner - 3 - StringWidth(label)
	}
	if rest > 0 {
		b.WriteString(strings.Repeat("─", rest))
	}
	b.WriteString(right)
	return th.Style(b.String(), RoleBorderAccent)
}

// dialogRow — строка содержимого внутри рамки: «│ <content> │».
// content должен занимать ровно width-4 колонок (см. fitCell).
func dialogRow(content string, th *Theme) string {
	bar := th.Style("│", RoleBorderAccent)
	return bar + " " + content + " " + bar
}

// fitCell — текст ровно в width колонок (усечение с «…» плюс паддинг).
func fitCell(text string, width int) string {
	if width < 1 {
		return ""
	}
	return PadRight(Truncate(text, width), width)
}

// fitCellStyled — строка ровно в width колонок с сохранением SGR-оформления.
func fitCellStyled(s string, width int) string {
	if width < 1 {
		return ""
	}
	w := StringWidth(s)
	switch {
	case w == width:
		return s
	case w > width:
		return Truncate(s, width)
	}
	return s + strings.Repeat(" ", width-w)
}

// fitDialogLines доводит каждую строку диалога до ровно width колонок.
func fitDialogLines(lines []string, width int) []string {
	for i, ln := range lines {
		lines[i] = fitCellStyled(ln, width)
	}
	return lines
}

// tailRunes оставляет последние width колонок строки (курсор фильтра виден).
func tailRunes(s string, width int) string {
	if width <= 0 {
		return ""
	}
	rs := []rune(s)
	w := 0
	i := len(rs)
	for i > 0 {
		rw := RuneWidth(rs[i-1])
		if w+rw > width {
			break
		}
		w += rw
		i--
	}
	return string(rs[i:])
}

// ---------------- selectDialog: список с фильтром ----------------

// selectItem — элемент списка selectDialog.
type selectItem struct {
	Label string   // основная строка
	Desc  string   // пояснение (в той же строке, если нет Sub; у карточек — пусто)
	Sub   []string // дополнительные строки карточки под основной строкой (очищаются как Label/Desc)
	Value string   // значение, возвращаемое при выборе
}

// dialogHScrollStep — шаг горизонтальной прокрутки длинных строк (колонок).
const dialogHScrollStep = 8

// selectDialog — модальный список с fuzzy-фильтром (аналог SelectList в pi):
// заголовок, строка фильтра со счётчиком «N/M», видимое окно списка и подсказка
// клавиш в нижней строке рамки.
type selectDialog struct {
	title  string
	items  []selectItem
	filter []rune

	matched []int // индексы items, прошедшие фильтр
	sel     int   // индекс в matched
	offset  int   // верх видимого окна (индекс в matched)
	maxRows int   // максимум строк диалога (~85% высоты терминала, см. overlayMaxRows); 0 — без ограничения
	hoff    int   // горизонтальный сдвиг длинных строк (колонок)

	th         *Theme
	prompt     string              // «Filter: » / «Фильтр: »
	emptyText  string              // «ничего не найдено»
	hint       string              // подсказка клавиш
	scrollHint string              // суффикс подсказки при переполнении по ширине (←/→)
	searchHint string              // подсказка в режиме поиска (Ctrl+F)
	onCtrlF    func(*selectDialog) // кастомный обработчик Ctrl+F (напр. switcher)
	onCtrlE    func(*selectDialog) // кастомный обработчик Ctrl+E (напр. дополнить ответ ask_user)
	mouseRes   *DialogResult       // результат, выставленный мышью (двойной клик)
	// bodyLines — заранее очищенные/перенесённые строки под заголовком над списком
	// (например, сводка вызова в диалоге разрешения); nil — рендер без изменений.
	bodyLines []string
}

// takeMouseResult отдаёт результат, выставленный мышью (см. mouseResultDialog).
func (d *selectDialog) takeMouseResult() *DialogResult {
	res := d.mouseRes
	d.mouseRes = nil
	return res
}

// HandleMouse: колесо — выбор вверх/вниз по 1 строке; левый клик по строке
// списка — выделить её, повторный клик по уже выделенной — активировать
// (как Enter). Клик по фильтру/рамке игнорируется.
func (d *selectDialog) HandleMouse(k term.Key, relCol, relRow, w, h int) bool {
	switch k.MouseButton {
	case term.MouseWheelUp:
		d.move(-1)
		return true
	case term.MouseWheelDown:
		d.move(1)
		return true
	case term.MouseLeft:
		if len(d.matched) == 0 || relRow < 2+len(d.bodyLines) {
			return false
		}
		idx := relRow - 2 - len(d.bodyLines)
		start := 0
		hit := -1
		for i := d.offset; i < d.visibleEnd(); i++ {
			h := d.itemHeight(i)
			if idx >= start && idx < start+h {
				hit = i
				break
			}
			start += h
		}
		if hit < 0 {
			return false
		}
		i := hit
		if i == d.sel {
			item := d.items[d.matched[d.sel]]
			d.mouseRes = &DialogResult{Closed: true, Accepted: true, Value: item.Value}
			return true
		}
		d.sel = i
		d.hoff = 0
		d.clamp()
		return true
	}
	return false
}

// newSelectDialog создаёт список с фильтром; th == nil — без цветов.
func newSelectDialog(title string, items []selectItem, th *Theme, lang string) *selectDialog {
	if th == nil {
		th = NewTheme("mono", nil)
	}
	// Текст элементов приходит из внешних источников (заголовки сессий,
	// заметки, проекты) — в кадр он попадает только очищенным.
	clean := make([]selectItem, len(items))
	for i, it := range items {
		clean[i] = cleanSelectItem(it)
	}
	d := &selectDialog{
		title:      sanitizeText(title),
		items:      clean,
		th:         th,
		prompt:     i18n.T(lang, "tui.dlg.filter"),
		emptyText:  i18n.T(lang, "tui.dlg.empty"),
		hint:       i18n.T(lang, "tui.dlg.hint.select"),
		scrollHint: i18n.T(lang, "tui.dlg.hint.scrollX"),
		searchHint: i18n.T(lang, "tui.dlg.hint.search"),
	}
	d.refilter()
	return d
}

// cleanSelectItem очищает текст элемента списка (Label/Desc/Sub) от чужих
// управляющих последовательностей.
func cleanSelectItem(it selectItem) selectItem {
	clean := selectItem{
		Label: sanitizeText(it.Label),
		Desc:  sanitizeText(it.Desc),
		Value: it.Value,
	}
	if len(it.Sub) > 0 {
		clean.Sub = make([]string, len(it.Sub))
		for j, s := range it.Sub {
			clean.Sub[j] = sanitizeText(s)
		}
	}
	return clean
}

// setItems заменяет список элементов (с очисткой текста, как в конструкторе).
func (d *selectDialog) setItems(items []selectItem) {
	clean := make([]selectItem, len(items))
	for i, it := range items {
		clean[i] = cleanSelectItem(it)
	}
	d.items = clean
	d.hoff = 0
}

// selectValue переносит выбор на элемент с заданным Value (если он прошёл
// фильтр), иначе оставляет выбор на первом элементе.
func (d *selectDialog) selectValue(value string) {
	d.hoff = 0
	for i, mi := range d.matched {
		if d.items[mi].Value == value {
			d.sel = i
			d.offset = 0
			d.clamp()
			return
		}
	}
	d.sel, d.offset = 0, 0
	d.clamp()
}

// enterSearchMode включает явный режим поиска (Ctrl+F): очищает фильтр и
// переключает подсказку на поиск.
func (d *selectDialog) enterSearchMode() {
	d.filter = nil
	d.hint = d.searchHint
	d.hoff = 0
	d.refilter()
}

// Title — заголовок диалога.
func (d *selectDialog) Title() string { return d.title }

// SetMaxRows ограничивает высоту диалога (см. overlayMaxRows).
func (d *selectDialog) SetMaxRows(n int) {
	d.maxRows = n
	d.clamp()
}

// ItemCount — число элементов, прошедших фильтр (для тестов).
func (d *selectDialog) ItemCount() int { return len(d.matched) }

// SelectedIndex — индекс выбранного элемента в отфильтрованном списке.
func (d *selectDialog) SelectedIndex() int { return d.sel }

// Offset — верх видимого окна (для тестов прокрутки).
func (d *selectDialog) Offset() int { return d.offset }

// HOff — горизонтальный сдвиг длинных строк (для тестов прокрутки).
func (d *selectDialog) HOff() int { return d.hoff }

// scrollH сдвигает длинные строки по горизонтали (нижний кламп — в Render по
// фактической ширине содержимого).
func (d *selectDialog) scrollH(delta int) {
	d.hoff += delta
	if d.hoff < 0 {
		d.hoff = 0
	}
}

// Filter — текущая строка фильтра.
func (d *selectDialog) Filter() string { return string(d.filter) }

// Selected возвращает выбранный элемент (в отфильтрованном списке).
func (d *selectDialog) Selected() (selectItem, bool) {
	if len(d.matched) == 0 {
		return selectItem{}, false
	}
	return d.items[d.matched[d.sel]], true
}

// refilter пересчитывает отфильтрованный список (fuzzy по label, description и
// дополнительным строкам Sub, без учёта регистра) и сбрасывает выбор на первый.
func (d *selectDialog) refilter() {
	q := strings.ToLower(strings.TrimSpace(string(d.filter)))
	matched := make([]int, 0, len(d.items))
	for i, it := range d.items {
		if q == "" || selectItemMatches(it, q) {
			matched = append(matched, i)
		}
	}
	d.matched = matched
	d.sel, d.offset = 0, 0
	d.hoff = 0
	d.clamp()
}

// selectItemMatches — совпадает ли элемент с запросом q (уже в нижнем регистре)
// по label, desc или любой из строк Sub.
func selectItemMatches(it selectItem, q string) bool {
	if fuzzyMatch(strings.ToLower(it.Label), q) > 0 ||
		fuzzyMatch(strings.ToLower(it.Desc), q) > 0 {
		return true
	}
	for _, s := range it.Sub {
		if subLineMatches(s, q) {
			return true
		}
	}
	return false
}

// subLineMatches — совпадение запроса со строкой карточки (Sub): fuzzy
// применяется в пределах слов строки, чтобы длинные строки (id, пути, роль)
// не давали ложных совпадений на случайных подпоследовательностях.
func subLineMatches(line, q string) bool {
	tokens := strings.Fields(strings.ToLower(line))
	if len(tokens) == 0 {
		return false
	}
	for _, qt := range strings.Fields(q) {
		ok := false
		for _, tok := range tokens {
			if fuzzyMatch(tok, qt) > 0 {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	return len(strings.Fields(q)) > 0
}

// itemHeight — высота элемента в строках: основная строка плюс строки Sub.
func (d *selectDialog) itemHeight(i int) int {
	if i < 0 || i >= len(d.matched) {
		return 0
	}
	return 1 + len(d.items[d.matched[i]].Sub)
}

// listAvailRows — бюджет строк под список: рамка (2) + строка фильтра (1) и
// строки bodyLines вычитаются из maxRows или берётся dialogDefaultRows.
func (d *selectDialog) listAvailRows() int {
	avail := dialogDefaultRows
	if d.maxRows > 0 {
		avail = d.maxRows - 3
	}
	avail -= len(d.bodyLines)
	if avail < 1 {
		avail = 1
	}
	return avail
}

// visibleEnd — индекс (в matched) конца видимого окна от d.offset: набираем
// элементы, пока сумма их высот ≤ бюджета; первый элемент показывается всегда
// (даже если его высота больше бюджета).
func (d *selectDialog) visibleEnd() int {
	if len(d.matched) == 0 {
		return 0
	}
	avail := d.listAvailRows()
	base := d.offset
	if base < 0 {
		base = 0
	}
	if base > len(d.matched) {
		base = len(d.matched)
	}
	end := base
	total := 0
	for end < len(d.matched) {
		h := d.itemHeight(end)
		if end > base && total+h > avail {
			break
		}
		total += h
		end++
		if total >= avail {
			break
		}
	}
	return end
}

// visibleCount — число видимых элементов окна (для PgUp/PgDn и тестов).
func (d *selectDialog) visibleCount() int {
	n := d.visibleEnd() - d.offset
	if n < 0 {
		n = 0
	}
	return n
}

// listRows — число терминальных строк, занятых видимыми элементами (для
// однострочных — min(len(matched), avail), как раньше; пустой список — 1).
func (d *selectDialog) listRows() int {
	if len(d.matched) == 0 {
		return 1
	}
	total := 0
	for i := d.offset; i < d.visibleEnd(); i++ {
		total += d.itemHeight(i)
	}
	if total < 1 {
		total = 1
	}
	return total
}

// clamp держит выбранный элемент в видимом окне (по сумме высот с учётом Sub).
func (d *selectDialog) clamp() {
	if d.sel >= len(d.matched) {
		d.sel = len(d.matched) - 1
	}
	if d.sel < 0 {
		d.sel = 0
	}
	if len(d.matched) == 0 {
		d.offset = 0
		return
	}
	if d.offset < 0 {
		d.offset = 0
	}
	if d.offset > len(d.matched)-1 {
		d.offset = len(d.matched) - 1
	}
	if d.sel < d.offset {
		d.offset = d.sel
	}
	avail := d.listAvailRows()
	total := 0
	for i := d.offset; i <= d.sel && i < len(d.matched); i++ {
		total += d.itemHeight(i)
	}
	for d.offset < d.sel && total > avail {
		total -= d.itemHeight(d.offset)
		d.offset++
	}
	if d.offset > len(d.matched)-1 {
		d.offset = len(d.matched) - 1
	}
	if d.offset < 0 {
		d.offset = 0
	}
}

// move сдвигает выбор на delta элементов (без перехода по кругу).
func (d *selectDialog) move(delta int) {
	d.hoff = 0
	if len(d.matched) == 0 {
		return
	}
	d.sel += delta
	d.clamp()
}

// setSel переносит выбор на индекс (Home/End).
func (d *selectDialog) setSel(i int) {
	d.hoff = 0
	if len(d.matched) == 0 {
		return
	}
	d.sel = i
	d.clamp()
}

// HandleKey: печать — в фильтр, Ctrl+F — режим поиска (или кастомный
// обработчик), Backspace, Up/Down, PgUp/PgDn, Home/End, Enter — выбрать
// (пустой список — ничего), Esc — закрыть диалог (даже при непустом фильтре;
// Ctrl+U очищает фильтр).
func (d *selectDialog) HandleKey(k term.Key) DialogResult {
	// Ctrl+F приходит как KeyOther/KeyRune с Rune 'f' и Ctrl=true.
	if k.Ctrl && !k.Alt && (k.Rune == 'f' || k.Rune == 'F') {
		if d.onCtrlF != nil {
			d.onCtrlF(d)
		} else {
			d.enterSearchMode()
		}
		return DialogResult{}
	}
	// Ctrl+E — кастомный обработчик (в остальных диалогах не используется).
	if d.onCtrlE != nil && k.Ctrl && !k.Alt && (k.Kind == term.KeyCtrlE || k.Rune == 'e' || k.Rune == 'E') {
		d.onCtrlE(d)
		return DialogResult{}
	}
	switch k.Kind {
	case term.KeyEsc:
		return DialogResult{Closed: true}
	case term.KeyEnter:
		if len(d.matched) == 0 {
			return DialogResult{}
		}
		item := d.items[d.matched[d.sel]]
		return DialogResult{Closed: true, Accepted: true, Value: item.Value}
	case term.KeyUp:
		d.move(-1)
	case term.KeyDown:
		d.move(1)
	case term.KeyPgUp:
		d.move(-d.visibleCount())
	case term.KeyPgDn:
		d.move(d.visibleCount())
	case term.KeyHome:
		d.setSel(0)
	case term.KeyEnd:
		d.setSel(len(d.matched) - 1)
	case term.KeyLeft:
		d.scrollH(-dialogHScrollStep)
	case term.KeyRight:
		d.scrollH(dialogHScrollStep)
	case term.KeyBackspace:
		d.popFilter(1)
	case term.KeyPaste:
		for _, r := range k.Paste {
			if !printableRune(r) {
				continue
			}
			d.filter = append(d.filter, r)
		}
		d.refilter()
	case term.KeyCtrlU:
		if len(d.filter) > 0 {
			d.filter = nil
			d.refilter()
		}
	case term.KeyRune:
		if k.Ctrl || k.Alt || !printableRune(k.Rune) {
			return DialogResult{}
		}
		d.filter = append(d.filter, k.Rune)
		d.refilter()
	}
	return DialogResult{}
}

// popFilter удаляет n символов фильтра справа.
func (d *selectDialog) popFilter(n int) {
	if len(d.filter) == 0 {
		return
	}
	if n > len(d.filter) {
		n = len(d.filter)
	}
	d.filter = d.filter[:len(d.filter)-n]
	d.refilter()
}

// counter — счётчик «N/M»: позиция выбранного элемента / число найденных.
func (d *selectDialog) counter() string {
	if len(d.matched) == 0 {
		return "0/0"
	}
	return fmt.Sprintf("%d/%d", d.sel+1, len(d.matched))
}

// filterCell — строка фильтра со счётчиком, ровно cw колонок.
func (d *selectDialog) filterCell(cw int) string {
	pw := StringWidth(d.prompt)
	count := d.counter()
	countW := StringWidth(count)
	avail := cw - pw - countW - 1 // 1 — разделитель перед счётчиком
	if avail < 1 {
		avail = 1
	}
	text := string(d.filter)
	if StringWidth(text)+1 > avail {
		text = tailRunes(text, avail-1)
	}
	pad := avail - StringWidth(text) - 1
	if pad < 0 {
		pad = 0
	}
	return d.th.Style(d.prompt, RoleAccent) + text + d.th.Reverse(" ") +
		strings.Repeat(" ", pad) + " " + d.th.Style(count, RoleDim)
}

// Render рисует список: рамка с заголовком, строка фильтра, видимое окно
// элементов (выбранный подсвечен фоном selectedBg) и подсказка клавиш в нижней
// строке рамки. Все строки — ровно width колонок.
func (d *selectDialog) Render(width int) []string {
	if width < 8 {
		width = 8
	}
	cw := width - 4
	d.clamp()
	out := make([]string, 0, 8)
	out = append(out, dialogBorder("╭", "╮", d.title, width, d.th))
	out = append(out, dialogRow(d.filterCell(cw), d.th))
	for _, line := range d.bodyLines {
		out = append(out, dialogRow(d.th.Style(fitCell(line, cw), RoleText), d.th))
	}
	overflow := false
	if len(d.matched) == 0 {
		d.hoff = 0
		out = append(out, dialogRow(d.th.Style(fitCell(d.emptyText, cw), RoleDim), d.th))
	} else {
		end := d.visibleEnd()
		labelW := 0
		for i := d.offset; i < end; i++ {
			if w := StringWidth(d.items[d.matched[i]].Label); w > labelW {
				labelW = w
			}
		}
		// Доля ширины под метку — до 3/5 (на широких диалогах длинные метки
		// читаются целиком), описание усекается по остатку.
		if maxLabelW := cw * 3 / 5; labelW > maxLabelW {
			labelW = maxLabelW
		}
		// Plain-строки всех matched: по ним считается максимальная ширина
		// (кламп горизонтальной прокрутки стабилен при прокрутке списка).
		allLines := make([][]string, len(d.matched))
		maxW := 0
		for i, mi := range d.matched {
			it := d.items[mi]
			lines := make([]string, 0, 1+len(it.Sub))
			line := " " + it.Label
			if w := StringWidth(it.Label); w < labelW {
				line += strings.Repeat(" ", labelW-w)
			}
			if strings.TrimSpace(it.Desc) != "" {
				line += "  " + it.Desc
			}
			lines = append(lines, line)
			for _, s := range it.Sub {
				lines = append(lines, "   "+s)
			}
			allLines[i] = lines
			for _, ln := range lines {
				if w := StringWidth(ln); w > maxW {
					maxW = w
				}
			}
		}
		maxOff := maxW - cw
		if maxOff < 0 {
			maxOff = 0
		}
		if d.hoff > maxOff {
			d.hoff = maxOff
		}
		if d.hoff < 0 {
			d.hoff = 0
		}
		overflow = maxW > cw
		for i := d.offset; i < end; i++ {
			for _, ln := range allLines[i] {
				cell := PadRight(cutCells(ln, d.hoff, cw), cw)
				if i == d.sel {
					cell = d.th.OpenBg(RoleSelectedBg) + d.th.Open(RoleText) + cell + d.th.Close()
				} else {
					cell = d.th.Style(cell, RoleText)
				}
				out = append(out, dialogRow(cell, d.th))
			}
		}
	}
	hint := d.hint
	if overflow && d.scrollHint != "" {
		hint = strings.TrimSpace(hint + " · " + d.scrollHint)
	}
	out = append(out, dialogBorder("╰", "╯", hint, width, d.th))
	return fitDialogLines(out, width)
}

// ---------------- confirmDialog: «Да/Нет» ----------------

// confirmDialog — подтверждение действия: вопрос и две кнопки. По умолчанию
// выбрана безопасная кнопка «Нет» (слева).
type confirmDialog struct {
	title    string
	question string
	yes, no  string
	sel      int // 0 — «Нет», 1 — «Да»
	maxRows  int

	th   *Theme
	hint string

	// Позиции кнопок из последнего Render (диалоговые колонки 0-based,
	// полуинтервалы [x0,x1); btnRow — строка кнопок в строках диалога).
	btnRow             int
	btnNoX0, btnNoX1   int
	btnYesX0, btnYesX1 int
	mouseRes           *DialogResult
}

// takeMouseResult отдаёт результат, выставленный мышью (см. mouseResultDialog).
func (d *confirmDialog) takeMouseResult() *DialogResult {
	res := d.mouseRes
	d.mouseRes = nil
	return res
}

// HandleMouse: левый клик по кнопке активирует её; колесо и прочее — игнор.
func (d *confirmDialog) HandleMouse(k term.Key, relCol, relRow, w, h int) bool {
	if k.MouseButton != term.MouseLeft || relRow != d.btnRow {
		return false
	}
	switch {
	case relCol >= d.btnNoX0 && relCol < d.btnNoX1:
		d.sel = 0
		res := d.result("no")
		d.mouseRes = &res
		return true
	case relCol >= d.btnYesX0 && relCol < d.btnYesX1:
		d.sel = 1
		res := d.result("yes")
		d.mouseRes = &res
		return true
	}
	return false
}

// newConfirmDialog создаёт подтверждение; подписи кнопок — из i18n.
func newConfirmDialog(title, question string, th *Theme, lang string) *confirmDialog {
	if th == nil {
		th = NewTheme("mono", nil)
	}
	return &confirmDialog{
		title:    sanitizeText(title),
		question: sanitizeText(question),
		yes:      i18n.T(lang, "tui.dlg.yes"),
		no:       i18n.T(lang, "tui.dlg.no"),
		th:       th,
		hint:     i18n.T(lang, "tui.dlg.hint.confirm"),
	}
}

// Title — заголовок диалога.
func (d *confirmDialog) Title() string { return d.title }

// SetMaxRows ограничивает высоту диалога.
func (d *confirmDialog) SetMaxRows(n int) { d.maxRows = n }

// Selected — выбранная кнопка: "yes" или "no".
func (d *confirmDialog) Selected() string {
	if d.sel == 1 {
		return "yes"
	}
	return "no"
}

// HandleKey: Left/Right/Tab — переключение кнопок, Enter — подтвердить
// выбранную, Esc — отмена, y/n (в том числе в русской раскладке: н/т) —
// быстрый ответ.
func (d *confirmDialog) HandleKey(k term.Key) DialogResult {
	switch k.Kind {
	case term.KeyEsc:
		return DialogResult{Closed: true}
	case term.KeyLeft, term.KeyRight, term.KeyTab:
		d.sel = 1 - d.sel
		return DialogResult{}
	case term.KeyEnter:
		return d.result(d.Selected())
	case term.KeyRune:
		if k.Ctrl || k.Alt {
			return DialogResult{}
		}
		switch k.Rune {
		case 'y', 'Y', 'н', 'Н':
			return d.result("yes")
		case 'n', 'N', 'т', 'Т':
			return d.result("no")
		}
	}
	return DialogResult{}
}

// result закрывает диалог с выбранным значением.
func (d *confirmDialog) result(value string) DialogResult {
	return DialogResult{Closed: true, Accepted: value == "yes", Value: value}
}

// buttonsCell — строка кнопок «[ Нет ]  [ Да ]» ровно cw колонок. На узком
// терминале (ширина диалога 20 → cw 16) кнопки уплотняются: сначала убираются
// внутренние пробелы, потом отступ слева, чтобы fitDialogLines не срезал
// правую рамку диалога.
func (d *confirmDialog) buttonsCell(cw int) string {
	button := func(text string, selected bool) string {
		cell := "[" + text + "]"
		if selected {
			return d.th.OpenBg(RoleSelectedBg) + d.th.Open(RoleText) + cell + d.th.Close()
		}
		return d.th.Style(cell, RoleMuted)
	}
	variants := []struct {
		lead, inner, sep string
	}{
		{"  ", " ", "  "}, // «  [ Нет ]  [ Да ]»
		{"  ", "", " "},   // «  [Нет] [Да]»
		{"", "", " "},     // «[Нет] [Да]»
	}
	// Запоминаем позиции кнопок для мыши в колонках диалога (dialogRow
	// добавляет рамку и пробел слева — 2 колонки). Внутри строки:
	// v.lead + «[Нет]» + v.sep + «[Да]».
	var row string
	for _, v := range variants {
		noText := v.inner + d.no + v.inner
		yesText := v.inner + d.yes + v.inner
		row = v.lead + button(noText, d.sel == 0) + v.sep + button(yesText, d.sel == 1)
		leadW := StringWidth(v.lead)
		noW := StringWidth("[" + noText + "]")
		d.btnNoX0 = 2 + leadW
		d.btnNoX1 = d.btnNoX0 + noW
		d.btnYesX0 = 2 + leadW + noW + StringWidth(v.sep)
		d.btnYesX1 = d.btnYesX0 + StringWidth("["+yesText+"]")
		if StringWidth(row) <= cw {
			break
		}
	}
	w := StringWidth(row)
	if w > cw {
		// Места нет даже на уплотнённые кнопки — обрезаем по доступной ширине.
		return fitCell(row, cw)
	}
	return row + strings.Repeat(" ", cw-w)
}

// Render рисует вопрос и кнопки в рамке; все строки — ровно width колонок.
func (d *confirmDialog) Render(width int) []string {
	if width < 8 {
		width = 8
	}
	cw := width - 4
	q := WordWrap(d.question, cw)
	// Высота: рамка (2) + строки вопроса + пустая строка + кнопки. На очень
	// низком терминале (maxRows ≤ 4) разделитель не помещается — убираем его,
	// но строк вопроса всё равно не больше maxRows.
	spacer := true
	if d.maxRows > 0 {
		avail := d.maxRows - 4
		if avail < 1 {
			spacer = false
			avail = d.maxRows - 3
		}
		if avail < 0 {
			avail = 0
		}
		if len(q) > avail {
			q = q[:avail]
		}
	}
	out := make([]string, 0, len(q)+4)
	out = append(out, dialogBorder("╭", "╮", d.title, width, d.th))
	for _, ln := range q {
		out = append(out, dialogRow(d.th.Style(fitCell(ln, cw), RoleText), d.th))
	}
	if spacer {
		out = append(out, dialogRow(fitCell("", cw), d.th))
	}
	out = append(out, dialogRow(d.buttonsCell(cw), d.th))
	d.btnRow = len(out) - 1
	out = append(out, dialogBorder("╰", "╯", d.hint, width, d.th))
	return fitDialogLines(out, width)
}

// ---------------- infoDialog: прокручиваемый текст ----------------

// infoDialog — заголовок и прокручиваемый текст (справка, заметка, проект).
type infoDialog struct {
	title   string
	content string
	offset  int
	maxRows int
	width   int // ширина из последнего Render (для прокрутки)
	hoff    int // горизонтальный сдвиг длинных строк (колонок)

	th         *Theme
	hint       string
	scrollHint string
}

// newInfoDialog создаёт info-диалог.
func newInfoDialog(title, content string, th *Theme, lang string) *infoDialog {
	if th == nil {
		th = NewTheme("mono", nil)
	}
	return &infoDialog{
		title:      sanitizeText(title),
		content:    sanitizeText(content),
		width:      dialogBaseWidth,
		th:         th,
		hint:       i18n.T(lang, "tui.dlg.hint.info"),
		scrollHint: i18n.T(lang, "tui.dlg.hint.scrollX"),
	}
}

// Title — заголовок диалога.
func (d *infoDialog) Title() string { return d.title }

// SetMaxRows ограничивает высоту диалога.
func (d *infoDialog) SetMaxRows(n int) {
	d.maxRows = n
	d.scroll(0)
}

// Offset — текущая прокрутка (для тестов).
func (d *infoDialog) Offset() int { return d.offset }

// HOff — горизонтальный сдвиг длинных строк (для тестов).
func (d *infoDialog) HOff() int { return d.hoff }

// scrollH сдвигает длинные строки по горизонтали (нижний кламп — в Render).
func (d *infoDialog) scrollH(delta int) {
	d.hoff += delta
	if d.hoff < 0 {
		d.hoff = 0
	}
}

// HandleMouse: колесо — прокрутка по 3 строки (с clamp); клик — игнор.
func (d *infoDialog) HandleMouse(k term.Key, relCol, relRow, w, h int) bool {
	switch k.MouseButton {
	case term.MouseWheelUp:
		d.scroll(-3)
		return true
	case term.MouseWheelDown:
		d.scroll(3)
		return true
	}
	return false
}

// lines — текст, перенесённый по ширине содержимого; длинные неразрывные
// токены (пути, URL, правила) не рвутся посимвольно, а листаются ←/→.
func (d *infoDialog) lines() []string {
	w := d.width - 4
	if w < 4 {
		w = 4
	}
	return wrapKeepWords(d.content, w)
}

// viewRows — число видимых строк текста (рамка занимает 2 строки).
func (d *infoDialog) viewRows() int {
	avail := dialogDefaultRows
	if d.maxRows > 0 {
		avail = d.maxRows - 2
	}
	if avail < 1 {
		avail = 1
	}
	rows := len(d.lines())
	if rows < 1 {
		rows = 1
	}
	if rows > avail {
		rows = avail
	}
	return rows
}

// scroll сдвигает окно текста (delta > 0 — вниз) и ограничивает смещение.
func (d *infoDialog) scroll(delta int) {
	maxOff := len(d.lines()) - d.viewRows()
	if maxOff < 0 {
		maxOff = 0
	}
	d.offset += delta
	if d.offset > maxOff {
		d.offset = maxOff
	}
	if d.offset < 0 {
		d.offset = 0
	}
}

// HandleKey: PgUp/PgDn/Up/Down/Home/End — прокрутка, Enter/Esc — закрыть.
func (d *infoDialog) HandleKey(k term.Key) DialogResult {
	switch k.Kind {
	case term.KeyEsc, term.KeyEnter:
		return DialogResult{Closed: true}
	case term.KeyUp:
		d.scroll(-1)
	case term.KeyDown:
		d.scroll(1)
	case term.KeyPgUp:
		d.scroll(-d.viewRows())
	case term.KeyPgDn:
		d.scroll(d.viewRows())
	case term.KeyHome:
		d.offset = 0
	case term.KeyEnd:
		d.offset = len(d.lines())
		d.scroll(0)
	case term.KeyLeft:
		d.scrollH(-dialogHScrollStep)
	case term.KeyRight:
		d.scrollH(dialogHScrollStep)
	}
	return DialogResult{}
}

// Render рисует заголовок и видимое окно текста; строки ровно width колонок.
func (d *infoDialog) Render(width int) []string {
	if width < 8 {
		width = 8
	}
	d.width = width
	cw := width - 4
	all := d.lines()
	d.scroll(0)
	maxW := 0
	for _, ln := range all {
		if w := StringWidth(ln); w > maxW {
			maxW = w
		}
	}
	maxOff := maxW - cw
	if maxOff < 0 {
		maxOff = 0
	}
	if d.hoff > maxOff {
		d.hoff = maxOff
	}
	if d.hoff < 0 {
		d.hoff = 0
	}
	overflow := maxW > cw
	rows := d.viewRows()
	end := d.offset + rows
	if end > len(all) {
		end = len(all)
	}
	out := make([]string, 0, rows+2)
	out = append(out, dialogBorder("╭", "╮", d.title, width, d.th))
	for i := d.offset; i < end; i++ {
		out = append(out, dialogRow(d.th.Style(PadRight(cutCells(all[i], d.hoff, cw), cw), RoleText), d.th))
	}
	hint := d.hint
	if overflow && d.scrollHint != "" {
		hint = strings.TrimSpace(hint + " · " + d.scrollHint)
	}
	out = append(out, dialogBorder("╰", "╯", hint, width, d.th))
	return fitDialogLines(out, width)
}

// ---------------- оверлей поверх кадра ----------------

// overlayDialog рисует строки диалога поверх кадра: по центру по горизонтали и
// вертикали, максимум ~85% высоты терминала (см. overlayMaxRows); строки вне
// диалога остаются из кадра. Строки, занятые диалогом, непрозрачны на всю ширину
// терминала (см. overlayFrameLine): фон под ними на кадр не влияет, поэтому при
// неизменном диалоге они не меняются и дифференциальный рендер их не переотправляет
// (даже если транскрипт/спиннер под диалогом обновляются).
func overlayDialog(frame, lines []string, termW, termH int, th *Theme) []string {
	if len(lines) == 0 {
		return frame
	}
	reset := ""
	if th != nil {
		reset = th.Close()
	}
	for len(frame) < termH {
		frame = append(frame, "")
	}
	dw := 0
	for _, ln := range lines {
		if w := StringWidth(ln); w > dw {
			dw = w
		}
	}
	x := (termW - dw) / 2
	if x < 0 {
		x = 0
	}
	y := (termH - len(lines)) / 2
	if y < 0 {
		y = 0
	}
	out := make([]string, len(frame))
	copy(out, frame)
	for i, ln := range lines {
		row := y + i
		if row >= len(out) {
			break
		}
		out[row] = overlayFrameLine(ln, x, termW, reset)
	}
	return out
}

// overlayFrameLine — непрозрачная строка диалога patch на всю ширину терминала
// termW: пробелы до колонки x, patch, сброс стиля и пробелы до termW. Не зависит
// от фоновой строки кадра — при неизменном диалоге строка кадра стабильна.
func overlayFrameLine(patch string, x, termW int, reset string) string {
	if termW < 0 {
		termW = 0
	}
	if x < 0 {
		x = 0
	}
	if x > termW {
		x = termW
	}
	var b strings.Builder
	b.WriteString(strings.Repeat(" ", x))
	if reset != "" {
		b.WriteString(reset)
	}
	b.WriteString(patch)
	if reset != "" {
		b.WriteString(reset)
	}
	if used := x + StringWidth(patch); used < termW {
		b.WriteString(strings.Repeat(" ", termW-used))
	}
	return b.String()
}
