package tui

import (
	"strings"
	"testing"

	"ares/internal/i18n"
	"ares/internal/term"
)

// TestSelectDialogMultiLineRenderAndNav: многострочные элементы (Sub) —
// высота/видимое окно/подсветка всех строк выбранной карточки/навигация.
func TestSelectDialogMultiLineRenderAndNav(t *testing.T) {
	items := []selectItem{
		{Label: "A", Sub: []string{"a2", "a3"}, Value: "a"},
		{Label: "B", Value: "b"},
		{Label: "C", Sub: []string{"c2"}, Value: "c"},
		{Label: "D", Value: "d"},
		{Label: "E", Value: "e"},
	}
	th := NewTheme("dark", map[string]string{})
	d := newSelectDialog("Pick", items, th, "en")
	d.SetMaxRows(9) // рамка (2) + фильтр (1) → бюджет списка 6 строк
	if got := d.visibleEnd(); got != 3 {
		t.Fatalf("visibleEnd = %d, want 3 (A 3 + B 1 + C 2 = 6)", got)
	}
	if got := d.listRows(); got != 6 {
		t.Fatalf("listRows = %d, want 6", got)
	}
	if got := d.visibleCount(); got != 3 {
		t.Fatalf("visibleCount = %d, want 3", got)
	}

	lines := d.Render(60)
	for i, ln := range lines {
		if w := StringWidth(ln); w != 60 {
			t.Errorf("строка %d шириной %d, want 60", i, w)
		}
	}
	// рамка, фильтр, 3 строки A, 1 строка B, 2 строки C, рамка.
	if len(lines) != 9 {
		t.Fatalf("высота диалога = %d, want 9:\n%s", len(lines), strings.Join(stripAll(lines), "\n"))
	}
	flat := stripAll(lines)
	if !strings.Contains(flat[2], " A") || !strings.Contains(flat[3], "   a2") || !strings.Contains(flat[4], "   a3") {
		t.Errorf("строки A: %q, %q, %q", flat[2], flat[3], flat[4])
	}
	if !strings.Contains(flat[5], " B") || !strings.Contains(flat[6], " C") || !strings.Contains(flat[7], "   c2") {
		t.Errorf("строки B/C: %q, %q, %q", flat[5], flat[6], flat[7])
	}
	// Выбранный элемент (A, sel=0) подсвечен фоном на ВСЕХ своих строках.
	for _, idx := range []int{2, 3, 4} {
		if !strings.Contains(lines[idx], th.OpenBg(RoleSelectedBg)) {
			t.Errorf("строка %d выбранного элемента без фона: %q", idx, lines[idx])
		}
	}
	for _, idx := range []int{5, 6, 7} {
		if strings.Contains(lines[idx], th.OpenBg(RoleSelectedBg)) {
			t.Errorf("строка %d невыбранного элемента подсвечена: %q", idx, lines[idx])
		}
	}

	down := kKind(term.KeyDown)
	d.HandleKey(down) // sel=1 (B), сумма высот 0..1 = 4 ≤ 6 → offset 0
	if d.SelectedIndex() != 1 || d.Offset() != 0 {
		t.Fatalf("после Down: sel/offset = %d/%d, want 1/0", d.SelectedIndex(), d.Offset())
	}
	d.HandleKey(down) // sel=2 (C), сумма 6 ≤ 6 → offset 0
	if d.SelectedIndex() != 2 || d.Offset() != 0 {
		t.Fatalf("после Down x2: sel/offset = %d/%d, want 2/0", d.SelectedIndex(), d.Offset())
	}
	d.HandleKey(down) // sel=3 (D): 7 > 6 → offset 1 (B+C+D = 4)
	if d.SelectedIndex() != 3 || d.Offset() != 1 {
		t.Fatalf("после Down x3: sel/offset = %d/%d, want 3/1", d.SelectedIndex(), d.Offset())
	}
	if got := d.visibleCount(); got != 4 {
		t.Errorf("visibleCount после сдвига = %d, want 4 (B,C,D,E)", got)
	}
	if got := d.listRows(); got != 5 {
		t.Errorf("listRows после сдвига = %d, want 5 (1+2+1+1)", got)
	}
	// D полностью в видимом окне.
	flat = stripAll(d.Render(60))
	foundD := false
	for _, ln := range flat {
		if strings.Contains(ln, " D") {
			foundD = true
		}
	}
	if !foundD {
		t.Errorf("D не виден после сдвига окна:\n%s", strings.Join(flat, "\n"))
	}
	d.HandleKey(kKind(term.KeyEnd))
	if d.SelectedIndex() != 4 || d.Offset() != 1 {
		t.Errorf("End: sel/offset = %d/%d, want 4/1", d.SelectedIndex(), d.Offset())
	}
	d.HandleKey(kKind(term.KeyHome))
	if d.SelectedIndex() != 0 || d.Offset() != 0 {
		t.Errorf("Home: sel/offset = %d/%d, want 0/0", d.SelectedIndex(), d.Offset())
	}
	// PgDn двигает на visibleCount элементов.
	d.HandleKey(kKind(term.KeyPgDn))
	if d.SelectedIndex() != 3 || d.Offset() != 1 {
		t.Errorf("PgDn: sel/offset = %d/%d, want 3/1", d.SelectedIndex(), d.Offset())
	}
}

// TestSelectDialogMultiLineFilterMatchesSub: fuzzy-фильтр ищет и по строкам Sub.
func TestSelectDialogMultiLineFilterMatchesSub(t *testing.T) {
	items := []selectItem{
		{Label: "alpha", Sub: []string{"id: aaa111 · orchestrator_smart", "zzz-a3"}, Value: "a"},
		{Label: "beta", Sub: []string{"id: bbb222 · worker", "other"}, Value: "b"},
	}
	for _, tc := range []struct {
		query string
		want  string
	}{
		{"a3", "a"},
		{"aaa111", "a"},
		{"bbb222", "b"},
	} {
		d := newSelectDialog("Pick", items, nil, "en")
		typeKeys(d, tc.query)
		if d.ItemCount() != 1 {
			t.Errorf("фильтр %q: ItemCount = %d, want 1", tc.query, d.ItemCount())
		}
		if it, ok := d.Selected(); !ok || it.Value != tc.want {
			t.Errorf("фильтр %q: выбран %+v, want %q", tc.query, it, tc.want)
		}
	}
}

// TestSelectDialogMultiLineMouseClick: клик по строке Sub выбирает карточку,
// повторный клик по уже выбранной активирует её.
func TestSelectDialogMultiLineMouseClick(t *testing.T) {
	mk := func() *selectDialog {
		return newSelectDialog("Pick", []selectItem{
			{Label: "A", Sub: []string{"a2", "a3"}, Value: "a"},
			{Label: "B", Sub: []string{"b2"}, Value: "b"},
			{Label: "C", Value: "c"},
		}, nil, "en")
	}
	click := func(d *selectDialog, relRow int) bool {
		return d.HandleMouse(term.Key{Kind: term.KeyMouse, MouseButton: term.MouseLeft}, 4, relRow, 60, 20)
	}
	// Строки списка начинаются с relRow = 2: A(0..2), B(3..4), C(5).
	d := mk()
	click(d, 2+4) // строка Sub "b2" элемента B
	if d.SelectedIndex() != 1 {
		t.Fatalf("клик по Sub B: sel = %d, want 1", d.SelectedIndex())
	}
	if d.takeMouseResult() != nil {
		t.Fatal("первый клик не должен активировать")
	}
	if !click(d, 2+4) {
		t.Fatal("повторный клик по выбранной карточке не обработан")
	}
	res := d.takeMouseResult()
	if res == nil || !res.Closed || !res.Accepted || res.Value != "b" {
		t.Fatalf("повторный клик: %+v, want Accepted b", res)
	}
	// Клик ниже списка игнорируется.
	d2 := mk()
	if click(d2, 2+10) {
		t.Error("клик вне списка не должен обрабатываться")
	}
	if d2.SelectedIndex() != 0 {
		t.Errorf("клик вне списка изменил выбор: %d", d2.SelectedIndex())
	}
}

// TestSelectDialogHScroll: горизонтальная прокрутка длинных строк ←/→, кламп,
// сброс при смене выбора/фильтра и подсказка при переполнении.
func TestSelectDialogHScroll(t *testing.T) {
	label := strings.Repeat("0123456789", 6) // 60 колонок
	d := newSelectDialog("Pick", []selectItem{{Label: label, Desc: "D", Value: "v"}}, nil, "en")
	lines := d.Render(40)
	for i, ln := range lines {
		if w := StringWidth(ln); w != 40 {
			t.Errorf("строка %d шириной %d, want 40", i, w)
		}
	}
	if d.HOff() != 0 {
		t.Fatalf("начальный HOff = %d, want 0", d.HOff())
	}
	wantMax := StringWidth(" "+label+"  D") - (40 - 4)
	if wantMax <= 0 {
		t.Fatalf("тест требует переполнения: maxW = %d", StringWidth(" "+label+"  D"))
	}
	d.HandleKey(kKind(term.KeyRight))
	if d.HOff() != dialogHScrollStep {
		t.Fatalf("после KeyRight HOff = %d, want %d", d.HOff(), dialogHScrollStep)
	}
	flat := stripAll(d.Render(40))
	row := flat[2]
	if !strings.Contains(row, "…") {
		t.Errorf("при сдвиге нет «…»: %q", row)
	}
	if !strings.Contains(row, "7890") {
		t.Errorf("в сдвинутой строке нет ожидаемого куска со смещением: %q", row)
	}
	// Кламп к максимальному сдвигу.
	for i := 0; i < 8; i++ {
		d.HandleKey(kKind(term.KeyRight))
	}
	d.Render(40)
	if d.HOff() != wantMax {
		t.Errorf("HOff после длинного сдвига = %d, want %d (maxW-cw)", d.HOff(), wantMax)
	}
	// Влево и кламп к 0.
	for i := 0; i < 100; i++ {
		d.HandleKey(kKind(term.KeyLeft))
	}
	if d.HOff() != 0 {
		t.Errorf("HOff после KeyLeft = %d, want 0", d.HOff())
	}
	// Сброс при смене выбора и при вводе фильтра.
	d.HandleKey(kKind(term.KeyRight))
	d.HandleKey(kKind(term.KeyDown))
	if d.HOff() != 0 {
		t.Errorf("HOff после move = %d, want 0", d.HOff())
	}
	d.HandleKey(kKind(term.KeyRight))
	typeKeys(d, "0")
	if d.HOff() != 0 {
		t.Errorf("HOff после фильтра = %d, want 0", d.HOff())
	}

	// Подсказка ←→ scroll при переполнении и её отсутствие у коротких строк.
	longItem := selectItem{Label: strings.Repeat("0123456789", 20), Value: "long"}
	dLong := newSelectDialog("Pick", []selectItem{longItem}, nil, "en")
	longLines := dLong.Render(90)
	bottom := stripSGR(longLines[len(longLines)-1])
	if !strings.Contains(bottom, i18n.T("en", "tui.dlg.hint.scrollX")) {
		t.Errorf("при переполнении нет подсказки прокрутки в нижней рамке: %q", bottom)
	}
	dShort := newSelectDialog("Pick", []selectItem{{Label: "short", Desc: "d", Value: "s"}}, nil, "en")
	shortLines := dShort.Render(90)
	bottomShort := stripSGR(shortLines[len(shortLines)-1])
	if strings.Contains(bottomShort, i18n.T("en", "tui.dlg.hint.scrollX")) {
		t.Errorf("у коротких строк не должно быть подсказки прокрутки: %q", bottomShort)
	}
}

// TestInfoDialogHScroll: горизонтальная прокрутка длинных неразрывных токенов
// в info-диалоге, кламп, подсказка, слово не рвётся посимвольно.
func TestInfoDialogHScroll(t *testing.T) {
	content := strings.Repeat("abcdefghij", 12) // 120 колонок
	d := newInfoDialog("Info", content, nil, "en")
	lines := d.Render(40)
	if d.HOff() != 0 {
		t.Fatalf("начальный HOff = %d, want 0", d.HOff())
	}
	for i, ln := range lines {
		if w := StringWidth(ln); w != 40 {
			t.Errorf("строка %d шириной %d, want 40", i, w)
		}
	}
	if !strings.Contains(stripSGR(lines[1]), "abcdefghij") {
		t.Errorf("в начале видна не первая часть токена: %q", stripSGR(lines[1]))
	}
	// Токен не разорван переносом: одна строка шириной 120.
	if got := d.lines(); len(got) != 1 || StringWidth(got[0]) != 120 {
		t.Fatalf("строки info = %d, ширина первой = %d; want 1 строка шириной 120", len(got), StringWidth(got[0]))
	}
	d.HandleKey(kKind(term.KeyRight))
	if d.HOff() != dialogHScrollStep {
		t.Fatalf("после KeyRight HOff = %d, want %d", d.HOff(), dialogHScrollStep)
	}
	sRow := stripSGR(d.Render(40)[1])
	if !strings.Contains(sRow, "ijabcdefgh") {
		t.Errorf("сдвиг не виден в строке: %q", sRow)
	}
	for i := 0; i < 20; i++ {
		d.HandleKey(kKind(term.KeyRight))
	}
	d.Render(40)
	wantMax := 120 - (40 - 4)
	if d.HOff() != wantMax {
		t.Errorf("HOff после длинного сдвига = %d, want %d", d.HOff(), wantMax)
	}
	for i := 0; i < 30; i++ {
		d.HandleKey(kKind(term.KeyLeft))
	}
	d.Render(40)
	if d.HOff() != 0 {
		t.Errorf("HOff после KeyLeft = %d, want 0", d.HOff())
	}
	// Подсказка ←→ scroll при переполнении (ширина, где нижняя рамка не режет
	// полную подсказку).
	wideLines := d.Render(90)
	bottom := stripSGR(wideLines[len(wideLines)-1])
	if !strings.Contains(bottom, i18n.T("en", "tui.dlg.hint.scrollX")) {
		t.Errorf("нет подсказки прокрутки при переполнении: %q", bottom)
	}
	// Короткий контент: кламп в 0 и без подсказки.
	short := newInfoDialog("Info", "short text", nil, "en")
	short.HandleKey(kKind(term.KeyRight))
	shortLines := short.Render(60)
	if short.HOff() != 0 {
		t.Errorf("короткий контент: HOff = %d, want 0", short.HOff())
	}
	bottomShort := stripSGR(shortLines[len(shortLines)-1])
	if strings.Contains(bottomShort, i18n.T("en", "tui.dlg.hint.scrollX")) {
		t.Errorf("короткий контент: лишняя подсказка прокрутки: %q", bottomShort)
	}
	// Обычные слова переносятся, длинный токен остаётся отдельной строкой.
	mixed := newInfoDialog("Info", "short words here "+strings.Repeat("z", 120), nil, "en")
	mixedLines := mixed.lines()
	if len(mixedLines) < 2 {
		t.Fatalf("mixed lines = %d, want ≥2", len(mixedLines))
	}
	last := mixedLines[len(mixedLines)-1]
	if StringWidth(last) != 120 || strings.Trim(last, "z") != "" {
		t.Errorf("длинный токен разорван: строк %d, последняя шириной %d: %q", len(mixedLines), StringWidth(last), last)
	}
}

// TestWrapKeepWordsAndCutCells: юнит-тесты cutCells/wrapKeepWords.
func TestWrapKeepWordsAndCutCells(t *testing.T) {
	// off == 0 совпадает с Truncate.
	for _, tc := range []struct {
		text  string
		width int
	}{
		{"abcdefghij", 6},
		{"привет мир", 5},
		{"\x1b[31mabcdefghij\x1b[0m", 6},
		{"short", 20},
	} {
		if got, want := cutCells(tc.text, 0, tc.width), Truncate(tc.text, tc.width); got != want {
			t.Errorf("cutCells(%q, 0, %d) = %q, want Truncate %q", tc.text, tc.width, got, want)
		}
	}
	// off > 0: «…» слева и/или справа, ширина не превышена.
	if got := cutCells("abcdefghij", 3, 6); got != "…defg…" {
		t.Errorf("cutCells off=3 width=6 = %q, want «…defg…»", got)
	}
	if got := cutCells("abcdefghij", 5, 6); got != "…fghij" {
		t.Errorf("cutCells off=5 width=6 = %q, want «…fghij»", got)
	}
	if got := cutCells("abc", 5, 10); got != "" {
		t.Errorf("cutCells за пределами = %q, want пусто", got)
	}
	// SGR сохраняется.
	sgr := cutCells("\x1b[31mabcdefghij\x1b[0m", 3, 6)
	if !strings.Contains(sgr, "\x1b[") || !strings.Contains(stripSGR(sgr), "defg") {
		t.Errorf("cutCells SGR = %q", sgr)
	}
	if w := StringWidth(sgr); w > 6 {
		t.Errorf("cutCells SGR ширина %d > 6", w)
	}
	// Широкая руна CJK не разрезается.
	cjk := cutCells("漢漢漢漢", 3, 5)
	if w := StringWidth(cjk); w > 5 {
		t.Errorf("cutCells CJK ширина %d > 5: %q", w, cjk)
	}
	if !strings.Contains(cjk, "漢") || !strings.Contains(cjk, "…") {
		t.Errorf("cutCells CJK = %q", cjk)
	}
	// wrapKeepWords: обычный текст — как WordWrap.
	text := "hello world foo bar baz qux"
	if got, want := wrapKeepWords(text, 10), WordWrap(text, 10); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("wrapKeepWords = %q, want WordWrap %q", got, want)
	}
	// Длинный токен не рвётся.
	long := strings.Repeat("x", 100)
	got := wrapKeepWords(long, 20)
	if len(got) != 1 || StringWidth(got[0]) != 100 {
		t.Errorf("wrapKeepWords(long) = %d строк, ширина %d; want 1×100", len(got), StringWidth(got[0]))
	}
}
