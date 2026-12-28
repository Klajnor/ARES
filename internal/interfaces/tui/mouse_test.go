package tui

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"ares/internal/app"
	"ares/internal/config"
	"ares/internal/i18n"
	"ares/internal/llm"
	"ares/internal/term"
)

// ---------------- вспомогательные конструкторы ----------------

// newMouseApp собирает fsApp без запуска цикла ввода: терминал 100×30,
// тема mono, пустой редактор. Диалог открывается через openDialog/openSelect/…
func newMouseApp(d Dialog, done func(DialogResult)) *fsApp {
	th := NewTheme("mono", nil)
	tr := &memTerminal{w: 100, h: 30, mouse: true}
	a := &fsApp{
		rt:    &app.Runtime{Config: config.Config{Provider: "openai", Model: "m", Mouse: true}},
		term:  tr,
		th:    th,
		lang:  "en",
		tr:    func(key string, args ...any) string { return i18n.T("en", key, args...) },
		sg:    NewSuggest(),
		nowFn: time.Now,
	}
	a.scr = NewScreen(100, 30)
	a.ed = NewEditor(th)
	if d != nil {
		a.openDialog(d, done)
	}
	return a
}

// kMouse — событие мыши (нажатие/колесо), координаты 1-based как у терминала.
func kMouse(button, col, row int) term.Key {
	return term.Key{Kind: term.KeyMouse, MouseButton: button, MouseCol: col, MouseRow: row}
}

// kMouseUp — отпускание кнопки мыши.
func kMouseUp(button, col, row int) term.Key {
	k := kMouse(button, col, row)
	k.MouseRelease = true
	return k
}

// clickAt кликает в точку внутри прямоугольника диалога (0-based от его левого
// верхнего угла) — переводит в абсолютные 1-based координаты терминала.
func clickAt(a *fsApp, button, relCol, relRow int) term.Key {
	r := a.dlgRect
	return kMouse(button, r.x+relCol+1, r.y+relRow+1)
}

// ---------------- selectDialog ----------------

// TestMouseSelectDialog: клик выделяет строку, повторный клик по выделенной
// активирует, колесо двигает выбор с clamp, клик вне/по фильтру и отпускание
// игнорируются, ПКМ — no-op (не закрывает), мышь не попадает в фильтр.
func TestMouseSelectDialog(t *testing.T) {
	var got DialogResult
	closed := 0
	done := func(res DialogResult) { got = res; closed++ }

	a := newMouseApp(nil, nil)
	a.openSelect("Pick", selectItems(10), done)
	a.draw()
	if !a.dlgRect.valid {
		t.Fatal("после draw прямоугольник диалога не сохранён")
	}
	d := a.dlg.(*selectDialog)

	// Клик вне диалога игнорируется.
	a.handleKey(kMouse(term.MouseLeft, 1, 1))
	a.handleKey(kMouse(term.MouseWheelDown, 1, 1))
	if d.SelectedIndex() != 0 || closed != 0 {
		t.Fatalf("клик вне диалога изменил состояние: sel=%d closed=%d", d.SelectedIndex(), closed)
	}

	// Клик по строке фильтра игнорируется.
	a.handleKey(clickAt(a, term.MouseLeft, 5, 1))
	if d.SelectedIndex() != 0 || closed != 0 || d.Filter() != "" {
		t.Fatalf("клик по фильтру: sel=%d closed=%d filter=%q", d.SelectedIndex(), closed, d.Filter())
	}

	// Колесо: вниз +1, вверх −1, на границе clamp без обёртки.
	a.handleKey(clickAt(a, term.MouseWheelDown, 5, 5))
	a.handleKey(clickAt(a, term.MouseWheelDown, 5, 5))
	if d.SelectedIndex() != 2 {
		t.Fatalf("колесо вниз x2: sel=%d, ожидалось 2", d.SelectedIndex())
	}
	a.handleKey(clickAt(a, term.MouseWheelUp, 5, 5))
	if d.SelectedIndex() != 1 {
		t.Fatalf("колесо вверх: sel=%d, ожидалось 1", d.SelectedIndex())
	}
	for i := 0; i < 5; i++ {
		a.handleKey(clickAt(a, term.MouseWheelUp, 5, 5))
	}
	if d.SelectedIndex() != 0 {
		t.Fatalf("колесо вверх x5: sel=%d, ожидалось 0 (clamp)", d.SelectedIndex())
	}
	// Отпускание колеса ничего не делает.
	a.handleKey(kMouseUp(term.MouseWheelDown, a.dlgRect.x+6, a.dlgRect.y+6))
	if d.SelectedIndex() != 0 {
		t.Fatalf("отпускание колеса изменило sel=%d", d.SelectedIndex())
	}

	// Первый клик по строке списка (relRow 2 — первая видимая строка) выделяет;
	// строка 3 — второй элемент.
	a.handleKey(clickAt(a, term.MouseLeft, 5, 3))
	if d.SelectedIndex() != 1 || closed != 0 {
		t.Fatalf("клик по строке 2: sel=%d closed=%d", d.SelectedIndex(), closed)
	}
	// Отпускание по выделенной строке не активирует.
	a.handleKey(kMouseUp(term.MouseLeft, a.dlgRect.x+6, a.dlgRect.y+4))
	if closed != 0 {
		t.Fatalf("отпускание активировало диалог: closed=%d", closed)
	}
	if len(d.Filter()) != 0 {
		t.Fatalf("мышь попала в фильтр: %q", d.Filter())
	}
	// Повторный клик по выделенной строке — активация как Enter.
	a.handleKey(clickAt(a, term.MouseLeft, 5, 3))
	if closed != 1 || !got.Closed || !got.Accepted || got.Value != "v01" {
		t.Fatalf("повторный клик: closed=%d res=%+v", closed, got)
	}
	if a.dlg != nil || a.dlgRect.valid {
		t.Fatal("после закрытия диалог/прямоугольник не сброшены")
	}

	// ПКМ больше не Esc: select остаётся открыт, без результата.
	got = DialogResult{}
	closed = 0
	a.openSelect("Pick", selectItems(3), done)
	a.draw()
	a.handleKey(clickAt(a, term.MouseRight, 5, 3))
	if closed != 0 || a.dlg == nil || got.Closed {
		t.Fatalf("ПКМ в select не no-op: closed=%d res=%+v dlg=%T", closed, got, a.dlg)
	}
	// Отпускание ПКМ — тоже no-op.
	a.handleKey(kMouseUp(term.MouseRight, 1, 1))
	if closed != 0 || a.dlg == nil {
		t.Fatalf("отпускание ПКМ в select не no-op: closed=%d dlg=%T", closed, a.dlg)
	}
}

// TestMouseSelectClickThenType: после клика мыши ввод с клавиатуры идёт в фильтр
// как обычно (мышь не ломает фильтр/поиск).
func TestMouseSelectClickThenType(t *testing.T) {
	a := newMouseApp(nil, nil)
	a.openSelect("Pick", []selectItem{
		{Label: "alpha", Value: "a"},
		{Label: "beta", Value: "b"},
	}, nil)
	a.draw()
	a.handleKey(clickAt(a, term.MouseLeft, 5, 3))
	a.handleKey(kRune('b'))
	d := a.dlg.(*selectDialog)
	if d.Filter() != "b" || d.ItemCount() != 1 {
		t.Fatalf("фильтр после клика и ввода = %q, элементов %d", d.Filter(), d.ItemCount())
	}
}

// ---------------- treeDialog ----------------

// TestMouseTreeDialog: клик выделяет/активирует запись дерева, колесо двигает
// выбор с clamp, ПКМ — no-op (не очищает поиск и не закрывает).
func TestMouseTreeDialog(t *testing.T) {
	entries, active, labels := treeSample()
	mk := func() (*fsApp, *treeDialog, *DialogResult, *int) {
		var got DialogResult
		closed := 0
		a := newMouseApp(nil, nil)
		d := newTreeDialog(entries, active, labels, "c1", "Tree", nil, "en")
		a.openDialog(d, func(res DialogResult) { got = res; closed++ })
		a.draw()
		return a, d, &got, &closed
	}
	a, d, got, closed := mk()

	// Клик по заголовку/рамке игнорируется.
	a.handleKey(clickAt(a, term.MouseLeft, 2, 0))
	if d.sel != 0 || *closed != 0 {
		t.Fatalf("клик по рамке: sel=%d closed=%d", d.sel, *closed)
	}
	// Колесо: вниз/вверх/clamp.
	a.handleKey(clickAt(a, term.MouseWheelDown, 3, 3))
	a.handleKey(clickAt(a, term.MouseWheelDown, 3, 3))
	if d.sel != 2 {
		t.Fatalf("колесо вниз x2: sel=%d, ожидалось 2", d.sel)
	}
	a.handleKey(clickAt(a, term.MouseWheelUp, 3, 3))
	if d.sel != 1 {
		t.Fatalf("колесо вверх: sel=%d, ожидалось 1", d.sel)
	}
	for i := 0; i < 3; i++ {
		a.handleKey(clickAt(a, term.MouseWheelUp, 3, 3))
	}
	if d.sel != 0 {
		t.Fatalf("колесо вверх x3: sel=%d, ожидалось 0 (clamp)", d.sel)
	}
	// Отпускание не двигает выбор.
	rel := clickAt(a, term.MouseWheelDown, 3, 3)
	rel.MouseRelease = true
	a.handleKey(rel)
	if d.sel != 0 {
		t.Fatalf("отпускание колеса: sel=%d", d.sel)
	}

	a, d, got, closed = mk()
	// Строка 2 (relRow 2 — вторая видимая запись, c1): первый клик выделяет,
	// повторный — активирует.
	a.handleKey(clickAt(a, term.MouseLeft, 5, 2))
	if d.sel != 1 || *closed != 0 {
		t.Fatalf("клик по строке 2: sel=%d closed=%d", d.sel, *closed)
	}
	a.handleKey(clickAt(a, term.MouseLeft, 5, 2))
	if *closed != 1 || !got.Closed || !got.Accepted || got.Value != "c1" {
		t.Fatalf("повторный клик: closed=%d res=%+v", *closed, *got)
	}

	// Мышь не попадает в поиск: клик по заголовку, затем ввод руны.
	a, d, _, _ = mk()
	a.handleKey(clickAt(a, term.MouseLeft, 3, 0))
	if d.Query() != "" {
		t.Fatalf("мышь попала в поиск: %q", d.Query())
	}

	// ПКМ больше не Esc: поиск не очищается, диалог не закрывается.
	a, d, got, closed = mk()
	a.handleKey(kRune('h'))
	if d.Query() != "h" {
		t.Fatalf("query = %q", d.Query())
	}
	a.handleKey(clickAt(a, term.MouseRight, 5, 2))
	if d.Query() != "h" || *closed != 0 || a.dlg == nil {
		t.Fatalf("ПКМ в дереве не no-op: query=%q closed=%d dlg=%T", d.Query(), *closed, a.dlg)
	}
	a.handleKey(clickAt(a, term.MouseRight, 5, 2))
	if *closed != 0 || got.Closed || a.dlg == nil {
		t.Fatalf("повторный ПКМ в дереве не no-op: closed=%d res=%+v dlg=%T", *closed, *got, a.dlg)
	}
}

// ---------------- confirmDialog ----------------

// TestMouseConfirmDialog: клик по кнопке активирует именно её, колесо и клик
// мимо кнопок игнорируются, ПКМ — no-op (не отменяет).
func TestMouseConfirmDialog(t *testing.T) {
	for _, tc := range []struct {
		name   string
		button int // 0 — нет, 1 — да
		want   string
	}{
		{"клик по «Нет»", 0, "no"},
		{"клик по «Да»", 1, "yes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got DialogResult
			closed := 0
			a := newMouseApp(nil, nil)
			a.openConfirm("Confirm", "Start?", func(res DialogResult) { got = res; closed++ })
			a.draw()
			d := a.dlg.(*confirmDialog)
			x0, x1 := d.btnNoX0, d.btnNoX1
			if tc.button == 1 {
				x0, x1 = d.btnYesX0, d.btnYesX1
			}
			if x1 <= x0 {
				t.Fatalf("позиции кнопок не записаны: no=[%d,%d) yes=[%d,%d)", d.btnNoX0, d.btnNoX1, d.btnYesX0, d.btnYesX1)
			}
			// Записанные позиции совпадают с реально отрисованной строкой кнопок.
			plain := stripSGR(d.Render(dialogWidth(100))[d.btnRow])
			wantNo0, wantNo1 := buttonColOf(t, plain, d.no)
			wantYes0, wantYes1 := buttonColOf(t, plain, d.yes)
			if d.btnNoX0 != wantNo0 || d.btnNoX1 != wantNo1 ||
				d.btnYesX0 != wantYes0 || d.btnYesX1 != wantYes1 {
				t.Fatalf("позиции кнопок не совпадают с отрисовкой: no=[%d,%d) want [%d,%d), yes=[%d,%d) want [%d,%d)\n%s",
					d.btnNoX0, d.btnNoX1, wantNo0, wantNo1, d.btnYesX0, d.btnYesX1, wantYes0, wantYes1, plain)
			}
			// Колесо и клик по строке вопроса — игнор.
			a.handleKey(clickAt(a, term.MouseWheelDown, 5, d.btnRow))
			a.handleKey(clickAt(a, term.MouseLeft, 5, 0))
			if closed != 0 || a.dlg == nil {
				t.Fatalf("колесо/клик мимо кнопок закрыли диалог")
			}
			// Клик по строке кнопок, но мимо обеих кнопок — игнор.
			mid := (d.btnNoX1 + d.btnYesX0) / 2
			a.handleKey(clickAt(a, term.MouseLeft, mid, d.btnRow))
			if closed != 0 {
				t.Fatalf("клик мимо кнопок закрыл диалог")
			}
			// Клик по середине нужной кнопки.
			a.handleKey(clickAt(a, term.MouseLeft, (x0+x1)/2, d.btnRow))
			if closed != 1 || !got.Closed || got.Value != tc.want || got.Accepted != (tc.want == "yes") {
				t.Fatalf("клик по кнопке: closed=%d res=%+v, ожидалось Value=%q", closed, got, tc.want)
			}
		})
	}

	// ПКМ больше не отменяет: confirm остаётся открыт.
	var got DialogResult
	closed := 0
	a := newMouseApp(nil, nil)
	a.openConfirm("Confirm", "Start?", func(res DialogResult) { got = res; closed++ })
	a.draw()
	a.handleKey(clickAt(a, term.MouseRight, 5, 1))
	if closed != 0 || got.Closed || a.dlg == nil {
		t.Fatalf("ПКМ в confirm не no-op: closed=%d res=%+v dlg=%T", closed, got, a.dlg)
	}
	a.handleKey(kMouseUp(term.MouseRight, a.dlgRect.x+6, a.dlgRect.y+2))
	if closed != 0 || a.dlg == nil {
		t.Fatalf("отпускание ПКМ в confirm не no-op: closed=%d dlg=%T", closed, a.dlg)
	}
}

// buttonColOf возвращает видимый диапазон [x0,x1) кнопки с подписью label в
// строке plain (без SGR): от ближайшей «[» слева до «]» после подписи.
func buttonColOf(t *testing.T, plain, label string) (int, int) {
	t.Helper()
	idx := strings.Index(plain, label)
	if idx < 0 {
		t.Fatalf("в строке %q нет подписи %q", plain, label)
	}
	open := strings.LastIndex(plain[:idx], "[")
	if open < 0 {
		t.Fatalf("в строке %q нет «[» перед %q", plain, label)
	}
	restIdx := strings.Index(plain[idx+len(label):], "]")
	if restIdx < 0 {
		t.Fatalf("в строке %q нет «]» после %q", plain, label)
	}
	end := idx + len(label) + restIdx + 1
	return StringWidth(plain[:open]), StringWidth(plain[:end])
}

// ---------------- infoDialog ----------------

// TestMouseInfoDialog: колесо прокручивает текст по 3 строки с clamp, клик,
// отпускание и ПКМ игнорируются (ПКМ не закрывает).
func TestMouseInfoDialog(t *testing.T) {
	var got DialogResult
	closed := 0
	a := newMouseApp(nil, nil)
	a.openInfo("Info", strings.Repeat("line\n", 40))
	a.dlgDone = func(res DialogResult) { got = res; closed++ }
	a.draw()
	d := a.dlg.(*infoDialog)
	view := d.viewRows()
	maxOff := len(d.lines()) - view
	if maxOff <= 6 {
		t.Fatalf("тест требует прокрутки: строк %d, видимых %d", len(d.lines()), view)
	}
	a.handleKey(clickAt(a, term.MouseWheelDown, 3, 3))
	if d.Offset() != 3 {
		t.Fatalf("колесо вниз: offset=%d, ожидалось 3", d.Offset())
	}
	a.handleKey(clickAt(a, term.MouseWheelUp, 3, 3))
	a.handleKey(clickAt(a, term.MouseWheelUp, 3, 3))
	if d.Offset() != 0 {
		t.Fatalf("колесо вверх: offset=%d, ожидалось 0 (clamp)", d.Offset())
	}
	for i := 0; i < 100; i++ {
		a.handleKey(clickAt(a, term.MouseWheelDown, 3, 3))
	}
	if d.Offset() != maxOff {
		t.Fatalf("колесо вниз x100: offset=%d, ожидалось %d (clamp)", d.Offset(), maxOff)
	}
	a.handleKey(clickAt(a, term.MouseLeft, 3, 3))
	if closed != 0 || a.dlg == nil || d.Offset() != maxOff {
		t.Fatalf("клик в info изменил состояние: closed=%d offset=%d", closed, d.Offset())
	}
	a.handleKey(clickAt(a, term.MouseRight, 3, 3))
	if closed != 0 || got.Closed || a.dlg == nil || d.Offset() != maxOff {
		t.Fatalf("ПКМ в info не no-op: closed=%d res=%+v dlg=%T offset=%d", closed, got, a.dlg, d.Offset())
	}
}

// ---------------- inputDialog ----------------

// TestMouseInputDialog: клик по строке ввода ставит курсор по колонке (с
// учётом маски и широких рун), остальное — игнор; ПКМ — no-op.
func TestMouseInputDialog(t *testing.T) {
	open := func(initial string, masked bool) (*fsApp, *inputDialog) {
		a := newMouseApp(nil, nil)
		d := newInputDialog("Title", "Prompt", initial, masked, nil, "en")
		a.openDialog(d, nil)
		a.draw()
		return a, d
	}

	// Обычный текст: col 3 → курсор перед 4-й руной (индекс 3).
	a, d := open("abcdef", false)
	a.handleKey(clickAt(a, term.MouseLeft, 2+3, d.inputRow))
	if d.Cursor() != 3 {
		t.Fatalf("клик col 3: cursor=%d, ожидалось 3", d.Cursor())
	}
	// Клик правее текста — курсор в конец (clamp).
	a.handleKey(clickAt(a, term.MouseLeft, 2+50, d.inputRow))
	if d.Cursor() != 6 {
		t.Fatalf("клик правее: cursor=%d, ожидалось 6", d.Cursor())
	}
	// Клик левее поля ввода (рамка) — игнор.
	a.handleKey(clickAt(a, term.MouseLeft, 1, d.inputRow))
	if d.Cursor() != 6 {
		t.Fatalf("клик по рамке сдвинул курсор: %d", d.Cursor())
	}
	// После клика печать идёт в позицию курсора.
	a.handleKey(clickAt(a, term.MouseLeft, 2+2, d.inputRow))
	d.HandleKey(kRune('X'))
	if d.Value() != "abXcdef" {
		t.Fatalf("ввод после клика: %q", d.Value())
	}
	// Колесо и клик по строке подсказки — игнор.
	a.handleKey(clickAt(a, term.MouseWheelDown, 2+1, d.inputRow))
	a.handleKey(clickAt(a, term.MouseLeft, 2+1, 1))
	if d.Cursor() != 3 || d.Value() != "abXcdef" {
		t.Fatalf("колесо/подсказка изменили ввод: cur=%d %q", d.Cursor(), d.Value())
	}

	// Маска: по '*' на руну.
	a, d = open("abcd", true)
	a.handleKey(clickAt(a, term.MouseLeft, 2+2, d.inputRow))
	if d.Cursor() != 2 {
		t.Fatalf("маска: cursor=%d, ожидалось 2", d.Cursor())
	}

	// Широкие руны: «漢漢» (по 2 колонки): клик в левую половину — перед руной,
	// в правую — после неё.
	cases := []struct {
		relCol int // колонка внутри поля ввода
		want   int
	}{
		{0, 0}, {1, 1}, {2, 1}, {3, 2}, {10, 2},
	}
	for _, tc := range cases {
		a, d = open("漢漢", false)
		a.handleKey(clickAt(a, term.MouseLeft, 2+tc.relCol, d.inputRow))
		if d.Cursor() != tc.want {
			t.Errorf("широкие руны relCol=%d: cursor=%d, ожидалось %d", tc.relCol, d.Cursor(), tc.want)
		}
	}

	// ПКМ больше не Esc: input остаётся открыт, значение не меняется.
	var got DialogResult
	closed := 0
	a, d = open("abc", false)
	a.dlgDone = func(res DialogResult) { got = res; closed++ }
	a.handleKey(clickAt(a, term.MouseRight, 3, 1))
	if closed != 0 || got.Closed || a.dlg == nil || d.Value() != "abc" {
		t.Fatalf("ПКМ в input не no-op: closed=%d res=%+v dlg=%T value=%q", closed, got, a.dlg, d.Value())
	}
}

// ---------------- основной экран ----------------

// TestMouseMainScreen: колесо прокручивает транскрипт по 3 строки с clamp,
// ПКМ — no-op (не отменяет ход и не сбрасывает попап), левая кнопка и
// отпускания — no-op, мышь не пишется в редактор.
func TestMouseMainScreen(t *testing.T) {
	a := newMouseApp(nil, nil)
	a.blocks = []block{{kind: blockPlain, text: strings.Repeat("row\n", 40)}}
	a.draw()
	if len(a.lines) < 20 {
		t.Fatalf("транскрипт короткий: %d строк", len(a.lines))
	}
	// Левая кнопка/отпускания не пишут в редактор и не скроллят.
	a.handleKey(kMouse(term.MouseLeft, 10, 10))
	a.handleKey(kMouse(term.MouseLeft, 10, 10)) // было бы двойным кликом, но это no-op
	a.handleKey(kMouseUp(term.MouseLeft, 10, 10))
	a.handleKey(kMouseUp(term.MouseWheelUp, 10, 10))
	if a.ed.Text() != "" || a.scroll != 0 {
		t.Fatalf("левая кнопка/отпускание: текст=%q scroll=%d", a.ed.Text(), a.scroll)
	}
	// Колесо вверх/вниз по 3 строки, clamp на границах.
	a.handleKey(kMouse(term.MouseWheelUp, 10, 10))
	if a.scroll != 3 {
		t.Fatalf("колесо вверх: scroll=%d, ожидалось 3", a.scroll)
	}
	a.handleKey(kMouse(term.MouseWheelUp, 10, 10))
	if a.scroll != 6 {
		t.Fatalf("колесо вверх x2: scroll=%d, ожидалось 6", a.scroll)
	}
	a.handleKey(kMouse(term.MouseWheelDown, 10, 10))
	if a.scroll != 3 {
		t.Fatalf("колесо вниз: scroll=%d, ожидалось 3", a.scroll)
	}
	for i := 0; i < 50; i++ {
		a.handleKey(kMouse(term.MouseWheelDown, 10, 10))
	}
	if a.scroll != 0 {
		t.Fatalf("колесо вниз x50: scroll=%d, ожидалось 0 (clamp)", a.scroll)
	}
	for i := 0; i < 200; i++ {
		a.handleKey(kMouse(term.MouseWheelUp, 10, 10))
	}
	if a.scroll != len(a.lines) {
		t.Fatalf("колесо вверх x200: scroll=%d, ожидалось len(lines)=%d", a.scroll, len(a.lines))
	}

	// ПКМ во время хода больше не Esc: ход не отменяется.
	cancelled := 0
	a.running = true
	a.cancel = func() { cancelled++ }
	a.handleKey(kMouse(term.MouseRight, 10, 10))
	if cancelled != 0 || a.cancelled || !a.running {
		t.Fatalf("ПКМ отменил ход: cancelled=%d a.cancelled=%v running=%v", cancelled, a.cancelled, a.running)
	}
	// Колесо во время хода не мешает: только скролл, отмены нет.
	a.scroll = 0
	a.handleKey(kMouse(term.MouseWheelUp, 10, 10))
	if a.scroll != 3 || cancelled != 0 {
		t.Fatalf("колесо при running: scroll=%d cancelled=%d", a.scroll, cancelled)
	}
	// Отпускание ПКМ — no-op.
	a.handleKey(kMouseUp(term.MouseRight, 10, 10))
	a.handleKey(kMouseUp(term.MouseRight, 10, 10))
	if cancelled != 0 || a.cancelled || !a.running {
		t.Fatalf("отпускание ПКМ сработало: cancelled=%d a.cancelled=%v running=%v", cancelled, a.cancelled, a.running)
	}

	// ПКМ в простое — no-op: попап подсказок остаётся.
	a.running = false
	a.ed.SetText("/he")
	a.updateSuggest()
	if !a.sg.Visible() {
		t.Fatal("подсказка не показана")
	}
	a.handleKey(kMouse(term.MouseRight, 10, 10))
	if !a.sg.Visible() {
		t.Fatal("ПКМ сбросил подсказку (больше не Esc)")
	}
	if a.ed.Text() != "/he" || a.quit {
		t.Fatalf("ПКМ изменил состояние: text=%q quit=%v", a.ed.Text(), a.quit)
	}
}

// ---------------- полноэкранный запуск ----------------

// recordingLLM запоминает переданные сообщения, чтобы проверить, что мышь не
// попала в текст сообщения.
type recordingLLM struct {
	mu    sync.Mutex
	msgs  [][]llm.Message
	reply string
}

func (r *recordingLLM) Chat(_ context.Context, messages []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	r.mu.Lock()
	r.msgs = append(r.msgs, append([]llm.Message(nil), messages...))
	r.mu.Unlock()
	return &llm.ChatResponse{
		Message:      llm.Message{Role: "assistant", Content: r.reply},
		FinishReason: "stop",
		Usage:        &llm.Usage{PromptTokens: 1, CompletionTokens: 1, TotalTokens: 2},
	}, nil
}

func (r *recordingLLM) lastUser() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.msgs) == 0 {
		return ""
	}
	last := ""
	for _, m := range r.msgs[len(r.msgs)-1] {
		if m.Role == "user" {
			last = m.Content
		}
	}
	return last
}

// TestFullscreenMouseEnabledByDefault: по умолчанию Enter включает мышь,
// Leave выключает; SGR-последовательности мыши не попадают в текст сообщения.
func TestFullscreenMouseEnabledByDefault(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	rec := &recordingLLM{reply: "pong-mouse"}
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 100, 30, rec)
	if out := tr.out.String(); !strings.Contains(out, seqMouseOn) || !strings.Contains(out, "\x1b[?1000h\x1b[?1006h") {
		t.Fatalf("Enter без последовательностей мыши:\n%q", out)
	}
	// Мышь: клик, отпускание, колесо вверх/вниз — ничего не вставляют в редактор.
	feed(t, pw, "\x1b[<0;5;5M\x1b[<0;5;5m\x1b[<64;5;5M\x1b[<65;5;5M")
	mark := outputMark(tr)
	feed(t, pw, "hello")
	feed(t, pw, "\r")
	waitOutputAfter(t, tr, mark, "pong-mouse", 5*time.Second)
	waitTurnDoneAfter(t, tr, mark, 1)
	if got := rec.lastUser(); got != "hello" {
		t.Fatalf("в сообщение попала мышь/мусор: %q", got)
	}
	feed(t, pw, "\x04")
	_ = pw.Close()
	waitExit(t, codeCh, errOut)
	if out := tr.out.String(); !strings.Contains(out, seqMouseOff) || !strings.Contains(out, "\x1b[?1006l\x1b[?1000l") {
		t.Fatalf("Leave без выключения мыши:\n%q", out)
	}
}

// TestFullscreenMouseDisabledByConfig: ARES_MOUSE=0 — Enter/Leave без
// последовательностей мыши (терминал остаётся с нативным выделением).
func TestFullscreenMouseDisabledByConfig(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	env["ARES_MOUSE"] = "0"
	rec := &recordingLLM{reply: "pong-nomouse"}
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 100, 30, rec)
	if out := tr.out.String(); strings.Contains(out, "\x1b[?1000h") || strings.Contains(out, "\x1b[?1006h") {
		t.Fatalf("ARES_MOUSE=0, но Enter включил мышь:\n%q", out)
	}
	feed(t, pw, "\x04")
	_ = pw.Close()
	waitExit(t, codeCh, errOut)
	if out := tr.out.String(); strings.Contains(out, "\x1b[?1000l") || strings.Contains(out, "\x1b[?1006l") {
		t.Fatalf("ARES_MOUSE=0, но Leave выключил мышь:\n%q", out)
	}
}

// TestTerminalMouseSequences: memTerminal пишет те же последовательности
// мыши при Enter/Leave, только когда мышь включена.
func TestTerminalMouseSequences(t *testing.T) {
	on := newMemTerminal("", 80, 24)
	if err := on.Enter(); err != nil {
		t.Fatal(err)
	}
	if out := on.out.String(); !strings.Contains(out, seqMouseOn) {
		t.Fatalf("Enter (mouse on) без %q: %q", seqMouseOn, out)
	}
	on.Leave()
	if out := on.out.String(); !strings.Contains(out, seqMouseOff) {
		t.Fatalf("Leave (mouse on) без %q: %q", seqMouseOff, out)
	}

	off := newMemTerminal("", 80, 24)
	off.SetMouse(false)
	if err := off.Enter(); err != nil {
		t.Fatal(err)
	}
	off.Leave()
	out := off.out.String()
	if strings.Contains(out, "\x1b[?1000h") || strings.Contains(out, "\x1b[?1006h") ||
		strings.Contains(out, "\x1b[?1000l") || strings.Contains(out, "\x1b[?1006l") {
		t.Fatalf("mouse off, но последовательности мыши есть: %q", out)
	}
	// Остальные режимы на месте.
	if !strings.Contains(out, seqAltScreenOn) || !strings.Contains(out, seqAltScreenOff) {
		t.Fatalf("потеряны alt-screen последовательности: %q", out)
	}
}

// TestTerminalLeaveDisablesMouseAfterSetMouseFalse: мышь была включена в Enter,
// а SetMouse(false) вызвали до Leave — репортинг всё равно выключается в Leave.
func TestTerminalLeaveDisablesMouseAfterSetMouseFalse(t *testing.T) {
	tr := newMemTerminal("", 80, 24)
	if err := tr.Enter(); err != nil {
		t.Fatal(err)
	}
	tr.SetMouse(false)
	tr.Leave()
	if out := tr.out.String(); !strings.Contains(out, seqMouseOff) {
		t.Fatalf("Leave не выключил мышь, включённую в Enter: %q", out)
	}
}

// TestMouseIgnoredWhenDisabledInConfig: ARES_MOUSE=0 — мышиные события не
// обрабатываются совсем (ни скролл, ни ПКМ, ни клики в диалоге).
func TestMouseIgnoredWhenDisabledInConfig(t *testing.T) {
	a := newMouseApp(nil, nil)
	a.rt.Config.Mouse = false
	a.blocks = []block{{kind: blockPlain, text: strings.Repeat("row\n", 40)}}
	a.draw()
	a.handleKey(kMouse(term.MouseWheelUp, 10, 10))
	if a.scroll != 0 {
		t.Fatalf("колесо при ARES_MOUSE=0 прокрутило: scroll=%d", a.scroll)
	}
	cancelled := 0
	a.running = true
	a.cancel = func() { cancelled++ }
	a.handleKey(kMouse(term.MouseRight, 10, 10))
	if cancelled != 0 || a.cancelled {
		t.Fatalf("ПКМ при ARES_MOUSE=0 отменил ход: cancelled=%d a.cancelled=%v", cancelled, a.cancelled)
	}
	a.running = false

	var got DialogResult
	closed := 0
	d := newSelectDialog("Pick", selectItems(5), NewTheme("mono", nil), "en")
	a.openDialog(d, func(res DialogResult) { got = res; closed++ })
	a.draw()
	a.handleKey(clickAt(a, term.MouseLeft, 2, 1))
	a.handleKey(clickAt(a, term.MouseLeft, 2, 1))
	if d.sel != 0 || closed != 0 || got.Closed {
		t.Fatalf("клик при ARES_MOUSE=0 сработал: sel=%d closed=%d res=%+v", d.sel, closed, got)
	}
}
