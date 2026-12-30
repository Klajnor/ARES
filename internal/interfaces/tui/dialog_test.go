package tui

import (
	"bytes"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ares/internal/agent"
	"ares/internal/app"
	"ares/internal/config"
	"ares/internal/i18n"
	"ares/internal/knowledge"
	"ares/internal/storage"
	"ares/internal/term"
)

// ---------------- вспомогательные конструкторы ----------------

func kRune(r rune) term.Key         { return term.Key{Kind: term.KeyRune, Rune: r} }
func kKind(k term.KeyKind) term.Key { return term.Key{Kind: k} }

// typeKeys прогоняет строку через HandleKey как последовательность печатных рун.
func typeKeys(d Dialog, s string) DialogResult {
	var res DialogResult
	for _, r := range s {
		res = d.HandleKey(kRune(r))
	}
	return res
}

// matchedValues — значения элементов, прошедших фильтр (для тестов).
func matchedValues(d *selectDialog) []string {
	out := make([]string, 0, len(d.matched))
	for _, i := range d.matched {
		out = append(out, d.items[i].Value)
	}
	return out
}

// ---------------- selectDialog ----------------

func selectItems(n int) []selectItem {
	items := make([]selectItem, n)
	for i := 0; i < n; i++ {
		items[i] = selectItem{
			Label: fmt.Sprintf("item-%02d", i),
			Desc:  "desc",
			Value: fmt.Sprintf("v%02d", i),
		}
	}
	return items
}

// TestSelectDialogNavigation: стрелки, PgUp/PgDn, Home/End и прокрутка окна.
func TestSelectDialogNavigation(t *testing.T) {
	down := kKind(term.KeyDown)
	up := kKind(term.KeyUp)
	repeat := func(k term.Key, n int) []term.Key {
		out := make([]term.Key, n)
		for i := range out {
			out[i] = k
		}
		return out
	}
	cases := []struct {
		name   string
		keys   []term.Key
		sel    int
		offset int
	}{
		{"старт", nil, 0, 0},
		{"вверх в начале", []term.Key{up}, 0, 0},
		{"вниз", []term.Key{down}, 1, 0},
		{"вниз x3", repeat(down, 3), 3, 1}, // окно списка — 3 строки
		{"вниз x20 — кламп в конец", repeat(down, 20), 9, 7},
		{"End", []term.Key{kKind(term.KeyEnd)}, 9, 7},
		{"End + Up", []term.Key{kKind(term.KeyEnd), up}, 8, 7},
		{"End + Home", []term.Key{kKind(term.KeyEnd), kKind(term.KeyHome)}, 0, 0},
		{"PgDn", []term.Key{kKind(term.KeyPgDn)}, 3, 1},
		{"PgDn x2", []term.Key{kKind(term.KeyPgDn), kKind(term.KeyPgDn)}, 6, 4},
		{"Home + PgDn", []term.Key{kKind(term.KeyHome), kKind(term.KeyPgDn)}, 3, 1},
	}
	for _, tc := range cases {
		d := newSelectDialog("Pick", selectItems(10), nil, "en")
		d.SetMaxRows(6) // рамка (2) + фильтр (1) + 3 строки списка
		for _, k := range tc.keys {
			if res := d.HandleKey(k); res.Closed {
				t.Fatalf("%s: диалог закрылся на %v", tc.name, k)
			}
		}
		if d.SelectedIndex() != tc.sel || d.Offset() != tc.offset {
			t.Errorf("%s: sel/offset = %d/%d, ожидалось %d/%d",
				tc.name, d.SelectedIndex(), d.Offset(), tc.sel, tc.offset)
		}
	}
}

// TestSelectDialogFilter: fuzzy-фильтр по label и description без учёта регистра.
func TestSelectDialogFilter(t *testing.T) {
	items := []selectItem{
		{Label: "go_build", Desc: "сборка проекта", Value: "1"},
		{Label: "redmine", Desc: "tracker api", Value: "2"},
		{Label: "deploy", Desc: "ops", Value: "3"},
	}
	cases := []struct {
		name       string
		typed      string
		backspaces int
		want       []string
	}{
		{"пустой запрос — все", "", 0, []string{"1", "2", "3"}},
		{"префикс label", "go", 0, []string{"1"}},
		{"регистр не важен", "GO", 0, []string{"1"}},
		{"fuzzy-подпоследовательность", "rm", 0, []string{"2"}},
		{"совпадение по описанию", "ops", 0, []string{"3"}},
		{"ничего не найдено", "zzz", 0, nil},
		{"Backspace возвращает список", "zzz", 3, []string{"1", "2", "3"}},
	}
	for _, tc := range cases {
		d := newSelectDialog("Pick", items, nil, "en")
		typeKeys(d, tc.typed)
		for i := 0; i < tc.backspaces; i++ {
			d.HandleKey(kKind(term.KeyBackspace))
		}
		got := matchedValues(d)
		if len(got) != len(tc.want) {
			t.Fatalf("%s: получено %v, ожидалось %v", tc.name, got, tc.want)
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Fatalf("%s: получено %v, ожидалось %v", tc.name, got, tc.want)
			}
		}
		if d.ItemCount() != len(tc.want) {
			t.Errorf("%s: ItemCount = %d, ожидалось %d", tc.name, d.ItemCount(), len(tc.want))
		}
	}
}

// TestSelectDialogEmpty: пустой результат — Enter ничего не делает, в кадре
// строка «ничего не найдено».
func TestSelectDialogEmpty(t *testing.T) {
	d := newSelectDialog("Pick", selectItems(3), nil, "en")
	typeKeys(d, "zzz")
	if d.ItemCount() != 0 {
		t.Fatalf("ItemCount = %d, ожидалось 0", d.ItemCount())
	}
	res := d.HandleKey(kKind(term.KeyEnter))
	if res.Closed || res.Accepted || res.Value != "" {
		t.Errorf("Enter на пустом списке: %+v, ожидалось ничего", res)
	}
	lines := d.Render(40)
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "nothing found") {
		t.Errorf("нет строки «ничего не найдено»:\n%s", joined)
	}
	if !strings.Contains(joined, "0/0") {
		t.Errorf("нет счётчика 0/0:\n%s", joined)
	}
	// Esc по-прежнему закрывает диалог.
	if res := d.HandleKey(kKind(term.KeyEsc)); !res.Closed || res.Accepted {
		t.Errorf("Esc: %+v, ожидалось Closed без Accepted", res)
	}
}

// TestSelectDialogAcceptAndCancel: Enter возвращает значение, Esc — отмену.
func TestSelectDialogAcceptAndCancel(t *testing.T) {
	d := newSelectDialog("Pick", selectItems(3), nil, "en")
	d.HandleKey(kKind(term.KeyDown))
	res := d.HandleKey(kKind(term.KeyEnter))
	if !res.Closed || !res.Accepted || res.Value != "v01" {
		t.Errorf("Enter: %+v, ожидалось Closed+Accepted v01", res)
	}
	d2 := newSelectDialog("Pick", selectItems(3), nil, "en")
	res2 := d2.HandleKey(kKind(term.KeyEsc))
	if !res2.Closed || res2.Accepted || res2.Value != "" {
		t.Errorf("Esc: %+v, ожидалось Closed без Accepted и без значения", res2)
	}
}

// TestSelectDialogRender: рамка с заголовком, счётчик N/M, подсветка выбранного
// фоном selectedBg, подсказка клавиш в нижней строке рамки.
func TestSelectDialogRender(t *testing.T) {
	th := NewTheme("dark", map[string]string{})
	d := newSelectDialog("Sessions", selectItems(3), th, "en")
	d.HandleKey(kKind(term.KeyDown))
	lines := d.Render(60)
	if len(lines) == 0 {
		t.Fatal("Render вернул пусто")
	}
	flat := make([]string, len(lines))
	for i, ln := range lines {
		if w := StringWidth(ln); w != 60 {
			t.Errorf("строка %d шириной %d, ожидалось 60", i, w)
		}
		flat[i] = stripSGR(ln)
	}
	if !strings.Contains(flat[0], "╭─ Sessions") || !strings.HasSuffix(flat[0], "╮") {
		t.Errorf("верхняя строка рамки: %q", flat[0])
	}
	last := flat[len(flat)-1]
	if !strings.HasPrefix(last, "╰") || !strings.HasSuffix(last, "╯") {
		t.Errorf("нижняя строка рамки: %q", last)
	}
	if !strings.Contains(last, "↑↓ select") || !strings.Contains(last, "Esc cancel") {
		t.Errorf("в нижней строке рамки нет подсказки клавиш: %q", last)
	}
	if !strings.Contains(flat[1], "Filter: ") || !strings.Contains(flat[1], "2/3") {
		t.Errorf("строка фильтра: %q", flat[1])
	}
	// Строка выбранного элемента (второй в списке) подсвечена фоном selectedBg.
	selRow := lines[3]
	if !strings.Contains(selRow, th.OpenBg(RoleSelectedBg)) {
		t.Errorf("выбранная строка без фона selectedBg: %q", selRow)
	}
	if strings.Contains(lines[2], th.OpenBg(RoleSelectedBg)) {
		t.Errorf("невыбранная строка подсвечена фоном: %q", lines[2])
	}
	if !strings.Contains(flat[3], "item-01") {
		t.Errorf("в выбранной строке нет item-01: %q", flat[3])
	}
}

// TestDialogWidth: ~85% ширины терминала, не уже 72 колонок (на 80-колоночных
// не хуже прежнего), не шире терминал−2, минимум 20/1 на узких терминалах.
func TestDialogWidth(t *testing.T) {
	cases := []struct{ termW, want int }{
		{200, 170},
		{120, 102},
		{100, 85},
		{86, 73},
		{85, 72},
		{80, 72},
		{60, 58},
		{40, 38},
		{30, 28},
		{24, 22},
		{20, 20},
		{18, 18},
		{12, 12},
		{2, 2},
		{1, 1},
	}
	for _, tc := range cases {
		if got := dialogWidth(tc.termW); got != tc.want {
			t.Errorf("dialogWidth(%d) = %d, ожидалось %d", tc.termW, got, tc.want)
		}
	}
}

// TestOverlayMaxRows: высота оверлея ~85% терминала, минимум 3 строки; на
// высоком терминале диалог реально растягивается до 85% высоты.
func TestOverlayMaxRows(t *testing.T) {
	cases := []struct{ h, want int }{
		{40, 34},
		{30, 25},
		{24, 20},
		{10, 8},
		{6, 5},
		{3, 3},
		{2, 3},
	}
	for _, tc := range cases {
		if got := overlayMaxRows(tc.h); got != tc.want {
			t.Errorf("overlayMaxRows(%d) = %d, ожидалось %d", tc.h, got, tc.want)
		}
	}
	// 100x40, 50 элементов: 34 строки диалога = рамка (2) + фильтр (1) + 31 строка списка.
	th := NewTheme("mono", nil)
	a := &fsApp{th: th, dlg: newSelectDialog("Title", selectItems(50), th, "en")}
	out := a.overlayDialog(patternFrame(100, 40), 100, 40)
	lines := 0
	for _, ln := range out {
		plain := stripSGR(ln)
		if strings.Contains(plain, "│") || strings.Contains(plain, "╭") || strings.Contains(plain, "╰") {
			lines++
		}
	}
	if lines != 34 {
		t.Errorf("высота диалога на 100x40 = %d строк, ожидалось 34", lines)
	}
}

// TestSelectDialogLabelColumn: на широком диалоге метка занимает до 3/5 ширины
// содержимого (длинные метки читаются целиком), на узком — усекается.
func TestSelectDialogLabelColumn(t *testing.T) {
	long := strings.Repeat("a", 50)
	d := newSelectDialog("Pick", []selectItem{{Label: long, Desc: "DESC", Value: "v"}}, nil, "en")
	row := stripSGR(d.Render(100)[2]) // рамка, фильтр, первая строка списка
	if !strings.Contains(row, long+"  DESC") {
		t.Errorf("на ширине 100 длинная метка не поместилась целиком: %q", row)
	}
	d2 := newSelectDialog("Pick", []selectItem{{Label: long, Desc: "DESC", Value: "v"}}, nil, "en")
	for i, ln := range d2.Render(40) {
		if StringWidth(ln) != 40 {
			t.Errorf("ширина 40: строка %d шириной %d", i, StringWidth(ln))
		}
	}
	if row := stripSGR(d2.Render(40)[2]); !strings.Contains(row, "…") {
		t.Errorf("на ширине 40 длинная метка должна усекаться: %q", row)
	}
}

// ---------------- confirmDialog ----------------

// TestConfirmDialog: безопасная кнопка по умолчанию, переключение, y/n, Esc.
func TestConfirmDialog(t *testing.T) {
	cases := []struct {
		name     string
		keys     []term.Key
		closed   bool
		accepted bool
		value    string
	}{
		{"Enter по умолчанию — Нет", []term.Key{kKind(term.KeyEnter)}, true, false, "no"},
		{"вправо + Enter — Да", []term.Key{kKind(term.KeyRight), kKind(term.KeyEnter)}, true, true, "yes"},
		{"Tab + Enter — Да", []term.Key{kKind(term.KeyTab), kKind(term.KeyEnter)}, true, true, "yes"},
		{"Tab x2 + Enter — Нет", []term.Key{kKind(term.KeyTab), kKind(term.KeyTab), kKind(term.KeyEnter)}, true, false, "no"},
		{"влево по кругу — Да", []term.Key{kKind(term.KeyLeft), kKind(term.KeyEnter)}, true, true, "yes"},
		{"y", []term.Key{kRune('y')}, true, true, "yes"},
		{"n", []term.Key{kRune('n')}, true, false, "no"},
		{"Y", []term.Key{kRune('Y')}, true, true, "yes"},
		{"н (русская раскладка)", []term.Key{kRune('н')}, true, true, "yes"},
		{"т (русская раскладка)", []term.Key{kRune('т')}, true, false, "no"},
		{"Esc — отмена", []term.Key{kKind(term.KeyEsc)}, true, false, ""},
		{"посторонняя руна игнорируется", []term.Key{kRune('q')}, false, false, ""},
	}
	for _, tc := range cases {
		d := newConfirmDialog("Confirm", "Start a new session?", nil, "en")
		if d.Selected() != "no" {
			t.Fatalf("%s: по умолчанию выбрано %q, ожидалось no", tc.name, d.Selected())
		}
		var res DialogResult
		for _, k := range tc.keys {
			res = d.HandleKey(k)
		}
		if res.Closed != tc.closed || res.Accepted != tc.accepted || res.Value != tc.value {
			t.Errorf("%s: %+v, ожидалось closed=%v accepted=%v value=%q",
				tc.name, res, tc.closed, tc.accepted, tc.value)
		}
	}
}

// TestConfirmDialogRender: вопрос и кнопки «Нет» слева, «Да» справа.
func TestConfirmDialogRender(t *testing.T) {
	d := newConfirmDialog("Confirm", "Start a new session?", nil, "en")
	lines := d.Render(50)
	for i, ln := range lines {
		if w := StringWidth(ln); w != 50 {
			t.Errorf("строка %d шириной %d, ожидалось 50", i, w)
		}
	}
	flat := strings.Join(stripAll(lines), "\n")
	if !strings.Contains(flat, "Start a new session?") {
		t.Errorf("нет текста вопроса:\n%s", flat)
	}
	no := strings.Index(flat, "[ No ]")
	yes := strings.Index(flat, "[ Yes ]")
	if no < 0 || yes < 0 || no > yes {
		t.Errorf("кнопки: No=%d Yes=%d, ожидалось «Нет» слева от «Да»:\n%s", no, yes, flat)
	}
	if !strings.Contains(flat, "╭─ Confirm") {
		t.Errorf("нет заголовка в рамке:\n%s", flat)
	}
}

// stripAll убирает SGR-последовательности из всех строк.
func stripAll(lines []string) []string {
	out := make([]string, len(lines))
	for i, ln := range lines {
		out[i] = stripSGR(ln)
	}
	return out
}

// ---------------- infoDialog ----------------

// TestInfoDialogScroll: прокрутка PgUp/PgDn/Up/Down/Home/End и закрытие.
func TestInfoDialogScroll(t *testing.T) {
	textLines := make([]string, 0, 30)
	for i := 0; i < 30; i++ {
		textLines = append(textLines, fmt.Sprintf("line-%02d", i))
	}
	text := strings.Join(textLines, "\n")
	d := newInfoDialog("Info", text, nil, "en")
	d.SetMaxRows(8) // рамка (2) + 6 строк текста
	if got := len(d.Render(40)); got != 8 {
		t.Fatalf("высота диалога = %d, ожидалось 8", got)
	}
	cases := []struct {
		name string
		keys []term.Key
		want int
	}{
		{"старт", nil, 0},
		{"PgDn", []term.Key{kKind(term.KeyPgDn)}, 6},
		{"PgDn x2", []term.Key{kKind(term.KeyPgDn), kKind(term.KeyPgDn)}, 12},
		{"PgDn много — кламп", []term.Key{kKind(term.KeyPgDn), kKind(term.KeyPgDn), kKind(term.KeyPgDn), kKind(term.KeyPgDn), kKind(term.KeyPgDn), kKind(term.KeyPgDn)}, 24},
		{"End + Up", []term.Key{kKind(term.KeyEnd), kKind(term.KeyUp)}, 23},
		{"PgDn + Home", []term.Key{kKind(term.KeyPgDn), kKind(term.KeyHome)}, 0},
		{"PgDn + PgUp", []term.Key{kKind(term.KeyPgDn), kKind(term.KeyPgUp)}, 0},
		{"End + PgUp", []term.Key{kKind(term.KeyEnd), kKind(term.KeyPgUp)}, 18},
	}
	for _, tc := range cases {
		d := newInfoDialog("Info", text, nil, "en")
		d.SetMaxRows(8)
		d.Render(40)
		for _, k := range tc.keys {
			if res := d.HandleKey(k); res.Closed {
				t.Fatalf("%s: диалог закрылся на %v", tc.name, k)
			}
		}
		if d.Offset() != tc.want {
			t.Errorf("%s: offset = %d, ожидалось %d", tc.name, d.Offset(), tc.want)
		}
	}
	// Enter и Esc закрывают.
	for _, k := range []term.Key{kKind(term.KeyEnter), kKind(term.KeyEsc)} {
		d := newInfoDialog("Info", "text", nil, "en")
		if res := d.HandleKey(k); !res.Closed || res.Accepted {
			t.Errorf("закрытие по %v: %+v", k, res)
		}
	}
	// Видимое окно соответствует прокрутке.
	d2 := newInfoDialog("Info", text, nil, "en")
	d2.SetMaxRows(8)
	d2.Render(40)
	d2.HandleKey(kKind(term.KeyPgDn))
	flat := strings.Join(stripAll(d2.Render(40)), "\n")
	if !strings.Contains(flat, "line-06") || strings.Contains(flat, "line-00") {
		t.Errorf("после PgDn видно не то окно:\n%s", flat)
	}
}

// ---------------- оверлей ----------------

// patternFrame — кадр, в котором каждая строка заполнена своей цифрой:
// по нему видно, что вне диалога кадр не изменился.
func patternFrame(w, h int) []string {
	frame := make([]string, h)
	for i := 0; i < h; i++ {
		frame[i] = strings.Repeat(fmt.Sprintf("%d", i%10), w)
	}
	return frame
}

// rowText достаёт срез строки по колонкам (для mono-кадров без SGR).
func rowText(s string, from, to int) string {
	rs := []rune(s)
	if from < 0 {
		from = 0
	}
	if to > len(rs) {
		to = len(rs)
	}
	if from > len(rs) || from >= to {
		return ""
	}
	return string(rs[from:to])
}

// TestDialogOverlayLayout: диалог рисуется поверх кадра по центру, не выше
// ~85% высоты терминала (overlayMaxRows), шириной dialogWidth (~85% ширины,
// не уже 72 колонок); все строки — в ширину кадра.
func TestDialogOverlayLayout(t *testing.T) {
	cases := []struct {
		name             string
		w, h             int
		wantDialogWidth  int
		wantDialogHeight int // точная высота списка из 12 элементов
	}{
		{"широкий 100x30", 100, 30, 85, 15},
		{"обычный 80x24", 80, 24, 72, 15},
		{"средний 60x18", 60, 18, 58, 15},
		{"узкий 30x10", 30, 10, 28, 8},
		{"очень узкий 24x8", 24, 8, 22, 6},
		{"минимальный 20x6", 20, 6, 20, 5},
	}
	for _, tc := range cases {
		th := NewTheme("mono", nil)
		a := &fsApp{th: th, dlg: newSelectDialog("Title", selectItems(12), th, "en")}
		frame := patternFrame(tc.w, tc.h)
		out := a.overlayDialog(frame, tc.w, tc.h)

		if got := dialogWidth(tc.w); got != tc.wantDialogWidth {
			t.Fatalf("%s: dialogWidth = %d, ожидалось %d", tc.name, got, tc.wantDialogWidth)
		}
		if len(out) < tc.h {
			t.Fatalf("%s: кадр высотой %d, ожидалось ≥ %d", tc.name, len(out), tc.h)
		}
		for i, ln := range out {
			if w := StringWidth(ln); w != tc.w {
				t.Errorf("%s: строка %d шириной %d, ожидалось %d", tc.name, i, w, tc.w)
			}
		}
		// Находим верхнюю строку диалога и проверяем центрирование.
		y := -1
		for i, ln := range out {
			if strings.Contains(stripSGR(ln), "╭─ Title") {
				y = i
				break
			}
		}
		if y < 0 {
			t.Fatalf("%s: в кадре нет рамки с заголовком:\n%s", tc.name, strings.Join(stripAll(out), "\n"))
		}
		dw := tc.wantDialogWidth
		rows := tc.wantDialogHeight
		if maxRows := overlayMaxRows(tc.h); rows > maxRows {
			rows = maxRows
		}
		if want := (tc.h - rows) / 2; y != want {
			t.Errorf("%s: верх диалога на строке %d, ожидалось %d", tc.name, y, want)
		}
		x := (tc.w - dw) / 2
		// Строки вне диалога не изменились.
		for i, ln := range out {
			if i >= y && i < y+rows {
				continue
			}
			if ln != frame[i] {
				t.Errorf("%s: строка %d вне диалога изменилась: %q", tc.name, i, ln)
			}
		}
		// Строки диалога непрозрачны на всю ширину терминала: слева/справа от
		// рамки — пробелы (фон кадра не просвечивает), диалог — в колонках x..x+dw.
		dlgLines := a.dlg.Render(dw)
		if len(dlgLines) > rows {
			dlgLines = dlgLines[:rows]
		}
		for i, dl := range dlgLines {
			row := out[y+i]
			if got := rowText(row, 0, x); strings.TrimSpace(got) != "" {
				t.Errorf("%s: строка %d — слева от диалога не пробелы: %q", tc.name, y+i, got)
			}
			if got := rowText(row, x, x+dw); got != stripSGR(dl) {
				t.Errorf("%s: строка %d — диалог не совпал: %q", tc.name, y+i, got)
			}
			if got := rowText(row, x+dw, tc.w); strings.TrimSpace(got) != "" {
				t.Errorf("%s: строка %d — справа от диалога не пробелы: %q", tc.name, y+i, got)
			}
		}
		// Строки диалога не зависят от фона: другой кадр даёт те же строки диалога.
		other := make([]string, tc.h)
		for i := range other {
			other[i] = strings.Repeat("x", tc.w)
		}
		outOther := a.overlayDialog(other, tc.w, tc.h)
		for i := 0; i < rows; i++ {
			if outOther[y+i] != out[y+i] {
				t.Errorf("%s: строка %d диалога зависит от фона:\n %q\n %q", tc.name, y+i, out[y+i], outOther[y+i])
			}
		}
		// Нижняя строка рамки — последняя строка диалога.
		last := stripSGR(out[y+len(dlgLines)-1])
		if !strings.Contains(last, "╰") || !strings.Contains(last, "╯") {
			t.Errorf("%s: последняя строка диалога без нижней рамки: %q", tc.name, last)
		}
	}
}

// TestOverlayFrameLine: строка диалога непрозрачна на всю ширину терминала —
// пробелы до x, patch, сброс стиля и пробелы до termW (не зависит от кадра).
func TestOverlayFrameLine(t *testing.T) {
	const w = 40
	patch := "[DIALOG]"
	out := overlayFrameLine(patch, 5, w, "\x1b[0m")
	if got := StringWidth(out); got != w {
		t.Errorf("ширина строки = %d, ожидалось %d", got, w)
	}
	plain := stripSGR(out)
	if plain[5:13] != patch {
		t.Errorf("диалог не в колонке 5: %q", plain)
	}
	if plain[:5] != strings.Repeat(" ", 5) || plain[13:] != strings.Repeat(" ", w-13) {
		t.Errorf("вокруг диалога не пробелы: %q", plain)
	}
	// Короткая строка диалога: всё равно ровно termW колонок.
	out2 := overlayFrameLine("[X]", 5, 8, "")
	if got := StringWidth(out2); got != 8 {
		t.Errorf("ширина короткой строки = %d, ожидалось 8 (%q)", got, out2)
	}
	if out2 != "     [X]" {
		t.Errorf("короткая строка = %q, ожидалось %q", out2, "     [X]")
	}
	// Разные кадры дают одинаковую строку диалога.
	if overlayFrameLine(patch, 5, w, "\x1b[0m") != out {
		t.Error("строка диалога нестабильна")
	}
}

// colSlice возвращает часть строки между колонками from и to по видимой ширине
// (без SGR); широкий символ, попавший на границу, не разрезается и не входит.
func colSlice(s string, from, to int) string {
	var b strings.Builder
	w := 0
	for _, a := range splitAtoms(stripSGR(s)) {
		if a.kind == atomEsc {
			continue
		}
		if w >= from && w+a.width <= to {
			b.WriteString(a.text)
		}
		w += a.width
	}
	return b.String()
}

// TestOverlayFrameLineWideRune: широкая руна в строке диалога не раздвигает
// строку кадра: префикс ровно x колонок, patch начинается в колонке x, ширина
// строки равна termW; широкая руна в фоновой строке на overlay не влияет.
func TestOverlayFrameLineWideRune(t *testing.T) {
	const termW = 80
	x := (termW - dialogWidth(termW)) / 2 // 72-колоночный диалог по центру терминала 80
	if x != 4 {
		t.Fatalf("ожидалось x = 4 при терминале %d, получено %d", termW, x)
	}
	// Широкая руна 😀 в patch (занимает 2 колонки) — строка всё равно termW.
	patch := PadRight("😀PATCH", dialogWidth(termW))
	out := overlayFrameLine(patch, x, termW, "\x1b[0m")

	if got := StringWidth(out); got != termW {
		t.Errorf("ширина строки = %d, ожидалось %d (%q)", got, termW, stripSGR(out))
	}
	if got := colSlice(out, 0, x); got != strings.Repeat(" ", x) {
		t.Errorf("префикс до колонки %d = %q, ожидались пробелы", x, got)
	}
	if got := colSlice(out, x, x+StringWidth(patch)); got != patch {
		t.Errorf("patch не в колонке %d: %q", x, got)
	}
	if got, want := colSlice(out, x+StringWidth(patch), termW), strings.Repeat(" ", termW-x-StringWidth(patch)); got != want {
		t.Errorf("правая часть = %q, ожидались пробелы (%d колонок)", got, len(want))
	}
}

// TestDialogOverlayWideRuneInFrame: широкие руны в строках кадра не ломают
// рамку диалога — строки кадра остаются ровно в ширину терминала, диалог
// рисуется без сдвига и ничего не обрезается «…».
func TestDialogOverlayWideRuneInFrame(t *testing.T) {
	const termW, termH = 80, 24
	base := "▌ a😀" + strings.Repeat("b", termW-5)
	frame := make([]string, termH)
	for i := range frame {
		frame[i] = base
	}
	th := NewTheme("mono", nil)
	a := &fsApp{th: th, dlg: newSelectDialog("Title", selectItems(3), th, "en")}
	out := a.overlayDialog(frame, termW, termH)

	dw := dialogWidth(termW)
	x := (termW - dw) / 2
	for i, ln := range out {
		if w := StringWidth(ln); w != termW {
			t.Errorf("строка %d кадра шириной %d, ожидалось %d: %q", i, w, termW, stripSGR(ln))
		}
		if strings.Contains(stripSGR(ln), "…") {
			t.Errorf("строка %d обрезана: %q", i, stripSGR(ln))
		}
	}
	y := -1
	for i, ln := range out {
		if strings.Contains(stripSGR(ln), "╭─ Title") {
			y = i
			break
		}
	}
	if y < 0 {
		t.Fatalf("в кадре нет рамки диалога:\n%s", strings.Join(stripAll(out), "\n"))
	}
	for i, dl := range a.dlg.Render(dw) {
		if got, want := colSlice(out[y+i], x, x+dw), stripSGR(dl); got != want {
			t.Errorf("строка %d диалога не совпала:\n получено: %q\n ожидалось: %q", i, got, want)
		}
	}
}

// TestConfirmDialogSmallHeightAndWidth: на низком терминале подтверждение не
// выше maxRows, а на узком (ширина диалога 20) строка кнопок усечена по
// доступной ширине — правая рамка диалога цела.
func TestConfirmDialogSmallHeightAndWidth(t *testing.T) {
	th := NewTheme("mono", nil)
	d := newConfirmDialog("Confirm", "Start a new session?", th, "en")
	d.SetMaxRows(4) // низкий терминал: доступно 4 строки диалога
	lines := d.Render(dialogWidth(20))
	if len(lines) > 4 {
		t.Errorf("высота подтверждения = %d строк, ожидалось ≤ 4 (%d = maxRows+1)", len(lines), len(lines))
	}
	if len(lines) < 3 {
		t.Errorf("подтверждение схлопнулось до %d строк", len(lines))
	}
	// Строка кнопок ровно в доступную ширину (cw = ширина − 4 = 16).
	for _, lang := range []string{"en", "ru"} {
		d := newConfirmDialog("Confirm", "Start a new session?", th, lang)
		if got := StringWidth(d.buttonsCell(16)); got != 16 {
			t.Errorf("%s: ширина строки кнопок = %d, ожидалось 16 (%q)", lang, got, stripSGR(d.buttonsCell(16)))
		}
		for i, ln := range d.Render(20) {
			if w := StringWidth(ln); w != 20 {
				t.Errorf("%s: строка %d шириной %d, ожидалось 20: %q", lang, i, w, stripSGR(ln))
			}
			plain := stripSGR(ln)
			rs := []rune(plain)
			switch last := rs[len(rs)-1]; last {
			case '│', '╮', '╯':
			default:
				t.Errorf("%s: строка %d без правой рамки диалога: %q", lang, i, plain)
			}
		}
	}
}

// TestFrameFitsSmallTerminal: на низком терминале редактор ограничивается по
// высоте, а кадр целиком (шапка, транскрипт, попап, редактор, строка контекста,
// футер) помещается в высоту терминала; футер остаётся последней строкой.
func TestFrameFitsSmallTerminal(t *testing.T) {
	const w = 40
	for _, statusCtx := range []bool{false, true} {
		for _, h := range []int{6, 8, 10, 12, 24} {
			if statusCtx && h < 7 {
				continue // на h < 7 строка контекста не показывается
			}
			th := NewTheme("mono", nil)
			tr := &memTerminal{w: w, h: h}
			a := &fsApp{
				rt:   &app.Runtime{Config: config.Config{Provider: "openai", Model: "m", StatusContext: statusCtx}, Workspace: "/ws"},
				term: tr, th: th, lang: "en",
				tr:  func(key string, args ...any) string { return i18n.T("en", key, args...) },
				sg:  NewSuggest(),
				scr: NewScreen(w, h),
			}
			a.ed = NewEditor(th)
			a.ed.InsertString(strings.Repeat("длинный ввод\n", 8))
			a.sg.Update("/", nil) // попап подсказок команд открыт
			a.draw()

			ctxH := 0
			if statusCtx {
				ctxH = 1
			}
			if rows := a.ed.maxRows; rows < 1 || rows > editorMaxRows {
				t.Errorf("ctx=%v h=%d: maxRows редактора = %d", statusCtx, h, rows)
			}
			if rows := a.ed.maxRows; rows > h-6-ctxH && h-6-ctxH >= 1 {
				t.Errorf("ctx=%v h=%d: редактор не ограничен высотой терминала: maxRows=%d", statusCtx, h, rows)
			}
			frame := a.scr.prev
			if len(frame) != h {
				t.Fatalf("ctx=%v h=%d: строк кадра %d", statusCtx, h, len(frame))
			}
			for i, ln := range frame {
				if sw := StringWidth(ln); sw != w {
					t.Errorf("ctx=%v h=%d: строка %d шириной %d, ожидалось %d", statusCtx, h, i, sw, w)
				}
			}
			joined := strings.Join(stripAll(frame), "\n")
			if !strings.Contains(joined, "ARES dev") {
				t.Errorf("ctx=%v h=%d: кадр без шапки:\n%s", statusCtx, h, joined)
			}
			// Футер — последняя строка кадра: он не обрезан по высоте.
			wantFooter := strings.TrimRight(stripSGR(a.footerLine(newRenderer(th, "en", w), w)), " ")
			if got := strings.TrimRight(stripSGR(frame[h-1]), " "); got != wantFooter || got == "" {
				t.Errorf("ctx=%v h=%d: футер не поместился в кадр: %q, ожидалось %q", statusCtx, h, got, wantFooter)
			}
			// Строка контекста — ровно над футером, только когда включена.
			hasCtx := strings.Contains(stripSGR(frame[h-2]), "Context:")
			if hasCtx != statusCtx {
				t.Errorf("ctx=%v h=%d: строка контекста над футером = %v: %q", statusCtx, h, hasCtx, stripSGR(frame[h-2]))
			}
			if strings.Count(joined, "╰") == 0 {
				t.Errorf("ctx=%v h=%d: нижняя рамка редактора не поместилась в кадр:\n%s", statusCtx, h, joined)
			}
		}
	}
}

// ---------------- приложение: команды на диалогах ----------------

// startFullscreen запускает полноэкранный TUI на memTerminal (mono, фиксированный
// размер) и возвращает терминал, pipe ввода, канал кода выхода и stderr.
func startFullscreen(t *testing.T, root, ws string, env map[string]string, w, h int, llm agent.LlmLike) (*memTerminal, *io.PipeWriter, chan int, *bytes.Buffer) {
	t.Helper()
	pr, pw := io.Pipe()
	tr := &memTerminal{in: pr, w: w, h: h}
	codeCh := make(chan int, 1)
	errOut := &bytes.Buffer{}
	go func() {
		codeCh <- Run(Options{
			RootDir: root, Workspace: ws, Out: io.Discard, Err: errOut, Env: env,
			LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return llm },
			Terminal:   tr, Theme: "mono", TUI: "full",
		})
	}()
	waitOutput(t, tr, "ARES dev", 3*time.Second)
	return tr, pw, codeCh, errOut
}

// waitExit ждёт завершения приложения с кодом 0.
func waitExit(t *testing.T, codeCh chan int, errOut *bytes.Buffer) {
	t.Helper()
	waitExitTimeout(t, codeCh, errOut, 5*time.Second)
}

// waitExitTimeout ждёт завершения приложения с кодом 0 не дольше timeout.
func waitExitTimeout(t *testing.T, codeCh chan int, errOut *bytes.Buffer, timeout time.Duration) {
	t.Helper()
	select {
	case code := <-codeCh:
		if code != 0 {
			t.Fatalf("код выхода = %d, errOut=%s", code, errOut.String())
		}
	case <-time.After(timeout):
		t.Fatalf("приложение не завершилось за %v", timeout)
	}
}

// feedEsc отправляет одиночный Esc и выдерживает паузу: иначе декодер склеит
// его со следующим вводом в Alt+клавишу (pendingTimeout = 40 мс).
func feedEsc(t *testing.T, pw *io.PipeWriter) {
	t.Helper()
	feed(t, pw, "\x1b")
	time.Sleep(60 * time.Millisecond)
}

// TestFullscreenSessionsDialog: /sessions открывает select-диалог, выбор
// переключает сессию (как /use).
func TestFullscreenSessionsDialog(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	older, err := store.CreateSession("alpha", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	newer, err := store.CreateSession("beta", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 100, 30, &fakeLLM{reply: "x"})
	feed(t, pw, "/sessions\r")
	waitOutput(t, tr, "╭─ Sessions", 3*time.Second)
	waitOutput(t, tr, newer.ID, 3*time.Second)
	waitOutput(t, tr, older.ID, 3*time.Second)
	// Фильтр по названию: одна строка (без «New session»), выбор открывает меню действий.
	feed(t, pw, "alpha")
	waitOutput(t, tr, "1/1", 3*time.Second)
	feed(t, pw, "\r")
	// Выбор открывает меню действий; первая — «Use session».
	waitOutput(t, tr, "Session: alpha ("+older.ID+")", 3*time.Second)
	waitOutput(t, tr, "Use session", 3*time.Second)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Using session "+older.ID+" — alpha", 3*time.Second)
	// После выбора диалог закрыт: /quit выполняется.
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
	if !tr.left {
		t.Error("Leave не вызван")
	}
}

// TestFullscreenSessionsPickerUse: /sessions без аргумента показывает все сессии
// с описаниями; выбор открывает меню действий, «Use session» переключает только
// на сессию основной роли (иначе — локализованная ошибка).
func TestFullscreenSessionsPickerUse(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	main, err := store.CreateSession("main-one", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	child, err := store.CreateSession("child-task", "worker", "")
	if err != nil {
		t.Fatal(err)
	}
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 100, 30, &fakeLLM{reply: "x"})
	// Сессия не основной роли видна в списке, но Use даёт локализованную ошибку.
	feed(t, pw, "/sessions\r")
	waitOutput(t, tr, "╭─ Sessions", 3*time.Second)
	waitOutput(t, tr, child.ID, 3*time.Second)
	waitOutput(t, tr, "child-task", 3*time.Second)
	waitOutput(t, tr, main.ID, 3*time.Second)
	waitOutput(t, tr, "main-one", 3*time.Second)
	waitOutput(t, tr, "worker", 3*time.Second)
	feed(t, pw, "child-task")
	waitOutput(t, tr, "1/1", 3*time.Second)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Session: child-task ("+child.ID+")", 3*time.Second)
	feed(t, pw, "\r") // Use session
	waitOutput(t, tr, "not found or not a orchestrator_smart session", 3*time.Second)
	// Сессия основной роли выбирается и загружается.
	feed(t, pw, "/sessions\r")
	waitOutputCount(t, tr, "╭─ Sessions", 2, 3*time.Second)
	feed(t, pw, "main-one")
	waitOutput(t, tr, "1/1", 3*time.Second)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Session: main-one ("+main.ID+")", 3*time.Second)
	waitOutput(t, tr, "Use session", 3*time.Second)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Using session "+main.ID+" — main-one", 3*time.Second)
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
}

// TestFullscreenHelpDialog: /help открывает info-диалог, Esc его закрывает,
// а печать при открытом диалоге не попадает в редактор.
func TestFullscreenHelpDialog(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 100, 30, &fakeLLM{reply: "x"})
	feed(t, pw, "/help\r")
	waitOutput(t, tr, "╭─ Help", 3*time.Second)
	waitOutput(t, tr, "Commands:", 3*time.Second)
	// Пока диалог открыт, печать в редактор не попадает.
	feed(t, pw, "zz")
	time.Sleep(50 * time.Millisecond)
	if strings.Contains(tr.out.String(), "› zz") {
		t.Error("печать при открытом диалоге попала в редактор")
	}
	// Esc закрывает диалог.
	feedEsc(t, pw)
	feed(t, pw, "q")
	waitOutput(t, tr, "› q", 3*time.Second)
	feed(t, pw, "\x15") // Ctrl+U — очистить ввод
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
}

// TestFullscreenCtrlCQuitConfirm: Ctrl+C при пустом вводе спрашивает
// подтверждение выхода: «n» возвращает в обычный режим, «y» завершает работу.
func TestFullscreenCtrlCQuitConfirm(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 100, 30, &fakeLLM{reply: "x"})
	feed(t, pw, "\x03")
	waitOutput(t, tr, "╭─ Exit", 3*time.Second)
	waitOutput(t, tr, "Exit ARES?", 3*time.Second)
	feed(t, pw, "n")
	time.Sleep(80 * time.Millisecond)
	select {
	case code := <-codeCh:
		t.Fatalf("Ctrl+C + «n» завершил приложение (код %d)", code)
	default:
	}
	// Приложение в обычном режиме: команда выполняется.
	feed(t, pw, "/knowledge\r")
	waitOutput(t, tr, "Knowledge store is empty.", 3*time.Second)
	feed(t, pw, "\x03")
	waitOutput(t, tr, "Exit ARES?", 3*time.Second)
	feed(t, pw, "y")
	waitExit(t, codeCh, errOut)
	if !tr.left {
		t.Error("Leave не вызван при выходе по подтверждению")
	}
}

// TestFullscreenDialogCapturesKeys: пока диалог открыт, команды и скролл
// транскрипта недоступны; Esc/Ctrl+C закрывают диалог.
func TestFullscreenDialogCapturesKeys(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 100, 30, &fakeLLM{reply: "x"})
	feed(t, pw, "/help\r")
	waitOutput(t, tr, "╭─ Help", 3*time.Second)
	// Ввод команды при открытом диалоге не попадает в редактор.
	feed(t, pw, "/projects")
	time.Sleep(80 * time.Millisecond)
	if strings.Contains(tr.out.String(), "› /projects") {
		t.Error("ввод попал в редактор при открытом диалоге")
	}
	// Ctrl+C в диалоге ведёт себя как Esc — диалог закрывается, приложение живо.
	feed(t, pw, "\x03")
	time.Sleep(80 * time.Millisecond)
	select {
	case code := <-codeCh:
		t.Fatalf("Ctrl+C в диалоге завершил приложение (код %d)", code)
	default:
	}
	// После закрытия диалога редактор снова работает.
	feed(t, pw, "q")
	waitOutput(t, tr, "› q", 3*time.Second)
	feed(t, pw, "\x15") // Ctrl+U — очистить ввод
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
}

// TestFullscreenNewSessionConfirm: /new при активной сессии спрашивает
// подтверждение и по «y» сбрасывает сессию.
func TestFullscreenNewSessionConfirm(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 100, 30, &fakeLLM{reply: "pong"})
	mark := outputMark(tr)
	feed(t, pw, "hello\r")
	waitOutputAfter(t, tr, mark, "pong", 5*time.Second)
	waitTurnDoneAfter(t, tr, mark, 1)
	feed(t, pw, "/sessions new\r")
	waitOutput(t, tr, "Start a new session?", 3*time.Second)
	feed(t, pw, "y")
	waitOutput(t, tr, "new session: ", 3*time.Second)
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
}

// TestFullscreenProjectPicker: /project без аргумента показывает список
// проектов (бывший /projects) с VCS/путями и пунктом «(none)»; выбор привязывает.
func TestFullscreenProjectPicker(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	project, err := store.AddProject(storage.Project{
		Name:        "demo",
		Description: "demo project",
		Paths:       []string{ws},
	})
	if err != nil {
		t.Fatal(err)
	}
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 200, 30, &fakeLLM{reply: "x"})
	feed(t, pw, "/project\r")
	waitOutput(t, tr, "╭─ Session projects", 3*time.Second)
	waitOutput(t, tr, "[ ] "+project.Name, 3*time.Second)
	waitOutput(t, tr, project.VCS, 3*time.Second)
	waitOutput(t, tr, ws, 3*time.Second)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Session projects: demo", 3*time.Second)
	waitOutput(t, tr, "[x] "+project.Name, 3*time.Second)
	if got, _ := store.ListSessions(); len(got) != 1 || got[0].Project != "demo" {
		t.Errorf("проект не привязан: %+v", got)
	}
	feedEsc(t, pw)
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
}

// TestFullscreenKnowledgeDialog: /knowledge → выбор заметки → info-диалог с
// содержимым; пустой поиск — уведомление в транскрипте.
func TestFullscreenKnowledgeDialog(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := knowledge.New(filepath.Join(dataDir, "knowledge"))
	note, err := store.Write(knowledge.WriteInput{
		ID:      "go_build",
		Title:   "Go build",
		Content: "go build ./... and go vet ./...",
		Tags:    []string{"go"},
	})
	if err != nil {
		t.Fatal(err)
	}
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 100, 30, &fakeLLM{reply: "x"})
	feed(t, pw, "/knowledge\r")
	waitOutput(t, tr, "╭─ Knowledge", 3*time.Second)
	waitOutput(t, tr, note.ID, 3*time.Second)
	feed(t, pw, "\r")
	waitOutput(t, tr, "╭─ Note", 3*time.Second)
	waitOutput(t, tr, "and go vet", 3*time.Second)
	feedEsc(t, pw)
	// Поиск без совпадений — уведомление в транскрипте, как раньше.
	feed(t, pw, "/knowledge zzzz\r")
	waitOutput(t, tr, "Nothing found.", 3*time.Second)
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
}
