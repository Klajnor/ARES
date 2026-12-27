package tui

import (
	"strings"
	"testing"

	"ares/internal/i18n"
	"ares/internal/llm"
	"ares/internal/storage"
	"ares/internal/term"
)

// openTreeDialog достаёт открытый диалог дерева.
func openTreeDialog(t *testing.T, a *fsApp) *treeDialog {
	t.Helper()
	d, ok := a.dlg.(*treeDialog)
	if !ok || d == nil {
		t.Fatalf("ожидался tree-диалог, получено %T", a.dlg)
	}
	return d
}

// pickTreeEntry выбирает запись дерева по ID и нажимает Enter.
func pickTreeEntry(t *testing.T, a *fsApp, id string) {
	t.Helper()
	d := openTreeDialog(t, a)
	if !d.selectEntryID(id) {
		t.Fatalf("в дереве нет видимой записи %q", id)
	}
	a.handleKey(kKind(term.KeyEnter))
}

// treePlainRows — раскладка видимых строк дерева без цветов (ширина диалога width).
func treePlainRows(d *treeDialog, width int) []string {
	out := make([]string, 0, len(d.rows))
	for _, r := range d.rows {
		out = append(out, d.layoutRow(r, width-4).plain)
	}
	return out
}

// treeSample — дерево для тестов рендера: ветвление, метка, второй корень и цикл.
func treeSample() (entries []storage.Entry, active map[string]bool, labels map[string]string) {
	entries = []storage.Entry{
		{ID: "r1", Kind: "message", Timestamp: "2026-12-27T10:11:12.123Z", Message: llm.Message{Role: "user", Content: "hello world"}},
		{ID: "c1", ParentID: "r1", Kind: "message", Timestamp: "2026-12-27T10:11:13.000Z", Message: llm.Message{Role: "assistant", Content: "answer one"}},
		{ID: "c2", ParentID: "r1", Kind: "message", Timestamp: "2026-12-27T10:11:14.500Z", Message: llm.Message{Role: "tool", Name: "shell_exec", Content: "out"}},
		{ID: "c3", ParentID: "c2", Kind: "message", Timestamp: "2026-12-27T10:11:15.000Z", Message: llm.Message{Role: "user", Content: "deep"}},
		{ID: "c4", ParentID: "c3", Kind: "message", Timestamp: "2026-12-27T10:11:16.000Z", Message: llm.Message{Role: "assistant", Content: "deeper"}},
		{ID: "r2", Kind: "message", Timestamp: "2026-12-27T10:11:17.000Z", Message: llm.Message{Role: "assistant", Content: "second root"}},
		{ID: "y1", ParentID: "y2", Kind: "message", Timestamp: "2026-12-27T10:11:18.000Z", Message: llm.Message{Role: "assistant", Content: "cycle a"}},
		{ID: "y2", ParentID: "y1", Kind: "message", Timestamp: "2026-12-27T10:11:19.000Z", Message: llm.Message{Role: "assistant", Content: "cycle b"}},
	}
	active = map[string]bool{"r1": true, "c1": true}
	labels = map[string]string{"c2": "lbl"}
	return entries, active, labels
}

func TestTreeDialogRenderConnectorsRolesMarkers(t *testing.T) {
	entries, active, labels := treeSample()
	d := newTreeDialog(entries, active, labels, "c1", "Session tree", NewTheme("mono", nil), "en")
	if d.Title() != "Session tree" {
		t.Fatalf("title = %q", d.Title())
	}
	rows := treePlainRows(d, 100)
	if len(rows) != len(entries) {
		t.Fatalf("строк = %d, want %d:\n%s", len(rows), len(entries), strings.Join(rows, "\n"))
	}
	want := []string{
		"▾ ● user: hello world",
		"├─   ◉ assistant: answer one",
		"└─ ▾ ○ tool shell_exec: out",
		"   └─ ▾ ○ user: deep",
		"      └─   ○ assistant: deeper",
		"  ○ assistant: second root",
		"▾ ○ assistant: cycle a",
		"└─   ○ assistant: cycle b",
	}
	for i, w := range want {
		if !strings.HasPrefix(rows[i], w) {
			t.Errorf("row %d = %q, want prefix %q", i, rows[i], w)
		}
	}
	// Правая колонка: время HH:MM:SS из ISO-метки и метка [label].
	if !strings.HasSuffix(strings.TrimRight(rows[0], " "), "10:11:12") {
		t.Errorf("row 0 без времени: %q", rows[0])
	}
	if !strings.Contains(rows[2], "10:11:14 · [lbl]") {
		t.Errorf("row 2 без времени/метки: %q", rows[2])
	}
	// Ширина каждой строки — ровно cw.
	for i, r := range rows {
		if w := StringWidth(r); w != 96 {
			t.Errorf("row %d ширина %d, want 96: %q", i, w, r)
		}
	}

	// Fold: ← сворачивает r1, ▸ +N показывает число скрытых потомков.
	if res := d.HandleKey(kKind(term.KeyLeft)); res.Closed {
		t.Fatal("← не должен закрывать диалог")
	}
	if len(d.rows) != 4 {
		t.Fatalf("после fold строк = %d, want 4", len(d.rows))
	}
	if d.SelectedID() != "r1" {
		t.Errorf("после fold selected = %q, want r1", d.SelectedID())
	}
	folded := treePlainRows(d, 100)[0]
	if !strings.HasPrefix(folded, "▸ +4 ● user: hello world") {
		t.Errorf("свёрнутая строка = %q", folded)
	}
	// → разворачивает обратно.
	d.HandleKey(kKind(term.KeyRight))
	if len(d.rows) != len(entries) {
		t.Fatalf("после unfold строк = %d, want %d", len(d.rows), len(entries))
	}
	if d.SelectedID() != "r1" {
		t.Errorf("после unfold selected = %q, want r1", d.SelectedID())
	}
}

func TestTreeDialogTruncatesPreviewAndKeepsTime(t *testing.T) {
	long := strings.Repeat("очень длинное превью ", 30)
	entries := []storage.Entry{{ID: "a", Kind: "message", Timestamp: "2026-12-27T09:08:07.000Z", Message: llm.Message{Role: "user", Content: long}}}
	d := newTreeDialog(entries, map[string]bool{"a": true}, nil, "a", "Session tree", NewTheme("mono", nil), "en")
	rows := treePlainRows(d, 50) // cw = 46
	if len(rows) != 1 {
		t.Fatalf("rows = %d", len(rows))
	}
	line := rows[0]
	if w := StringWidth(line); w != 46 {
		t.Errorf("ширина = %d, want 46: %q", w, line)
	}
	if !strings.Contains(line, "…") {
		t.Errorf("длинное превью не усечено с «…»: %q", line)
	}
	if !strings.HasSuffix(strings.TrimRight(line, " "), "09:08:07") {
		t.Errorf("время потеряно при усечении превью: %q", line)
	}
	if !strings.HasPrefix(line, "  ◉ user: ") {
		t.Errorf("префикс/маркер листа потеряны: %q", line)
	}
}

func TestTreeDialogDepthCap(t *testing.T) {
	entries := make([]storage.Entry, 0, 16)
	for i := 0; i < 16; i++ {
		e := storage.Entry{ID: string(rune('a' + i)), Kind: "message", Timestamp: "2026-12-27T09:08:07.000Z",
			Message: llm.Message{Role: "user", Content: "step"}}
		if i > 0 {
			e.ParentID = entries[i-1].ID
		}
		entries = append(entries, e)
	}
	d := newTreeDialog(entries, map[string]bool{}, nil, "", "Session tree", NewTheme("mono", nil), "en")
	last := d.rows[len(d.rows)-1]
	conn := treeConnector(last)
	if !strings.Contains(conn, "…") {
		t.Errorf("глубокий коннектор без «…»: %q", conn)
	}
	if w := StringWidth(conn); w > treeMaxDepth*3+2+3 {
		t.Errorf("коннектор слишком широкий (%d): %q", w, conn)
	}
}

func TestTreeDialogNavigationAndFoldKeys(t *testing.T) {
	entries, active, labels := treeSample()
	d := newTreeDialog(entries, active, labels, "c1", "Session tree", NewTheme("mono", nil), "en")
	d.SetMaxRows(6) // строк списка = 4

	if d.SelectedID() != "r1" {
		t.Fatalf("начальный выбор = %q", d.SelectedID())
	}
	d.HandleKey(kKind(term.KeyDown))
	if d.SelectedID() != "c1" {
		t.Errorf("↓ selected = %q, want c1", d.SelectedID())
	}
	d.HandleKey(kKind(term.KeyUp))
	if d.SelectedID() != "r1" {
		t.Errorf("↑ selected = %q, want r1", d.SelectedID())
	}
	d.HandleKey(kKind(term.KeyEnd))
	if d.SelectedID() != "y2" {
		t.Errorf("End selected = %q, want y2", d.SelectedID())
	}
	if d.offset == 0 {
		t.Error("End не прокрутил окно")
	}
	d.HandleKey(kKind(term.KeyHome))
	if d.SelectedID() != "r1" || d.offset != 0 {
		t.Errorf("Home selected=%q offset=%d", d.SelectedID(), d.offset)
	}
	d.HandleKey(kKind(term.KeyPgDn))
	if d.SelectedID() != "c4" { // 4 видимых строки списка от 0 → индекс 4 = c4
		t.Errorf("PgDn selected = %q, want c4", d.SelectedID())
	}
	d.HandleKey(kKind(term.KeyPgUp))
	if d.SelectedID() != "r1" {
		t.Errorf("PgUp selected = %q, want r1", d.SelectedID())
	}

	// → на развёрнутом узле — к первому видимому ребёнку, ← — к родителю.
	d.HandleKey(kKind(term.KeyRight))
	if d.SelectedID() != "c1" {
		t.Errorf("→ selected = %q, want c1", d.SelectedID())
	}
	d.HandleKey(kKind(term.KeyLeft))
	if d.SelectedID() != "r1" {
		t.Errorf("← selected = %q, want r1", d.SelectedID())
	}
	// Alt+→ на свёрнутом узле разворачивает, Alt+← сворачивает.
	d.HandleKey(kKind(term.KeyLeft))
	if len(d.rows) != 4 {
		t.Fatalf("← не свернул r1: rows=%d", len(d.rows))
	}
	altRight := kKind(term.KeyRight)
	altRight.Alt = true
	d.HandleKey(altRight)
	if len(d.rows) != len(entries) {
		t.Fatalf("Alt+→ не развернул r1: rows=%d", len(d.rows))
	}
	altLeft := kKind(term.KeyLeft)
	altLeft.Alt = true
	d.HandleKey(altLeft)
	if len(d.rows) != 4 || d.SelectedID() != "r1" {
		t.Fatalf("Alt+← не свернул r1: rows=%d selected=%q", len(d.rows), d.SelectedID())
	}
	// Свёрнутый узел: ← уходит к родителю (у корня родителя нет — остаётся).
	d.HandleKey(kKind(term.KeyLeft))
	if d.SelectedID() != "r1" {
		t.Errorf("← на свёрнутом корне = %q", d.SelectedID())
	}
}

func TestTreeDialogSearch(t *testing.T) {
	entries, active, labels := treeSample()
	d := newTreeDialog(entries, active, labels, "c1", "Session tree", NewTheme("mono", nil), "en")

	// Поиск по метке.
	for _, r := range "lbl" {
		d.HandleKey(term.Key{Kind: term.KeyRune, Rune: r})
	}
	if d.Query() != "lbl" {
		t.Fatalf("query = %q", d.Query())
	}
	if len(d.rows) != 1 || d.rows[0].node.entry.ID != "c2" {
		t.Fatalf("поиск 'lbl' → %d строк", len(d.rows))
	}
	// Backspace стирает символ.
	d.HandleKey(kKind(term.KeyBackspace))
	if d.Query() != "lb" {
		t.Fatalf("query после Backspace = %q", d.Query())
	}
	// Поиск по роли (без учёта регистра) и по превью.
	d.HandleKey(kKind(term.KeyBackspace))
	d.HandleKey(kKind(term.KeyBackspace))
	for _, r := range "TOOL" {
		d.HandleKey(term.Key{Kind: term.KeyRune, Rune: r})
	}
	if len(d.rows) != 1 || d.rows[0].node.entry.ID != "c2" {
		t.Fatalf("поиск 'TOOL' → %d строк", len(d.rows))
	}
	for _, r := range " deeper" {
		d.HandleKey(term.Key{Kind: term.KeyRune, Rune: r})
	}
	if len(d.rows) != 0 {
		t.Fatalf("поиск 'TOOL deeper' → %d строк", len(d.rows))
	}
	// Строка поиска и счётчик отображаются в верхней рамке.
	rendered := strings.Join(d.Render(100), "\n")
	if !strings.Contains(rendered, "Search: TOOL deeper") || !strings.Contains(rendered, "0/0") {
		t.Errorf("рамка без поиска/счётчика:\n%s", rendered)
	}
	if !strings.Contains(rendered, d.emptyText) {
		t.Errorf("пустой результат без заглушки:\n%s", rendered)
	}
	// Enter при пустом результате не закрывает диалог.
	if res := d.HandleKey(kKind(term.KeyEnter)); res.Closed {
		t.Fatal("Enter на пустом фильтре закрыл диалог")
	}
	// Esc сначала очищает поиск, затем закрывает.
	if res := d.HandleKey(kKind(term.KeyEsc)); res.Closed || d.Query() != "" {
		t.Fatalf("первый Esc: closed=%v query=%q", res.Closed, d.Query())
	}
	if len(d.rows) != len(entries) {
		t.Errorf("после очистки поиска строк = %d, want %d", len(d.rows), len(entries))
	}
	if res := d.HandleKey(kKind(term.KeyEsc)); !res.Closed {
		t.Fatal("второй Esc не закрыл диалог")
	}
}

func TestTreeDialogCtrlOFilterCycle(t *testing.T) {
	entries, active, labels := treeSample()
	d := newTreeDialog(entries, active, labels, "c1", "Session tree", NewTheme("mono", nil), "en")
	ctrlO := term.Key{Kind: term.KeyCtrlO, Rune: 'o', Ctrl: true}

	if d.FilterMode() != treeFilterAll || len(d.rows) != len(entries) {
		t.Fatalf("all: mode=%d rows=%d", d.FilterMode(), len(d.rows))
	}
	d.HandleKey(ctrlO)
	if d.FilterMode() != treeFilterNoTools {
		t.Fatalf("mode = %d, want noTools", d.FilterMode())
	}
	// tool-запись скрыта, её дети (c3→c4) подняты к ближайшему видимому предку r1.
	ids := make([]string, 0, len(d.rows))
	for _, r := range d.rows {
		ids = append(ids, r.node.entry.ID)
	}
	if strings.Contains(strings.Join(ids, ","), "c2") {
		t.Errorf("tool-запись осталась видимой: %v", ids)
	}
	for _, want := range []string{"r1", "c1", "c3", "c4", "r2"} {
		if !strings.Contains(","+strings.Join(ids, ",")+",", ","+want+",") {
			t.Errorf("в noTools нет %q: %v", want, ids)
		}
	}
	if !strings.Contains(strings.Join(d.Render(100), "\n"), "no tools") {
		t.Error("индикатор режима no tools не показан")
	}

	d.HandleKey(ctrlO)
	if d.FilterMode() != treeFilterUserOnly {
		t.Fatalf("mode = %d, want userOnly", d.FilterMode())
	}
	ids = ids[:0]
	for _, r := range d.rows {
		ids = append(ids, r.node.entry.ID)
	}
	if !equalStrings(ids, []string{"r1", "c3"}) {
		t.Errorf("userOnly = %v, want [r1 c3]", ids)
	}

	d.HandleKey(ctrlO)
	if d.FilterMode() != treeFilterLabeled {
		t.Fatalf("mode = %d, want labeled", d.FilterMode())
	}
	if len(d.rows) != 1 || d.rows[0].node.entry.ID != "c2" {
		t.Errorf("labeled rows = %d", len(d.rows))
	}

	d.HandleKey(ctrlO)
	if d.FilterMode() != treeFilterAll || len(d.rows) != len(entries) {
		t.Errorf("возврат к all: mode=%d rows=%d", d.FilterMode(), len(d.rows))
	}
}

func TestTreeDialogEmptyAndRussian(t *testing.T) {
	d := newTreeDialog(nil, nil, nil, "", "Дерево сессии", NewTheme("mono", nil), "ru")
	out := strings.Join(d.Render(100), "\n")
	if !strings.Contains(out, i18n.T("ru", "tui.dlg.empty")) {
		t.Errorf("пустое дерево без заглушки:\n%s", out)
	}
	if !strings.Contains(out, "0/0") || !strings.Contains(out, "все") || !strings.Contains(out, "Ctrl+O фильтр") {
		t.Errorf("RU рамка/подсказка:\n%s", out)
	}
	if res := d.HandleKey(kKind(term.KeyEnter)); res.Closed {
		t.Fatal("Enter на пустом дереве закрыл диалог")
	}
	if res := d.HandleKey(kKind(term.KeyEsc)); !res.Closed {
		t.Fatal("Esc не закрыл пустое дерево")
	}

	entries, active, labels := treeSample()
	d = newTreeDialog(entries, active, labels, "c1", "Дерево сессии", NewTheme("mono", nil), "ru")
	rows := treePlainRows(d, 100)
	joined := strings.Join(rows, "\n")
	for _, want := range []string{
		"пользователь: hello world",
		"ассистент: answer one",
		"инструмент shell_exec: out",
		"пользователь: deep",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("RU дерево без %q:\n%s", want, joined)
		}
	}
	d.HandleKey(term.Key{Kind: term.KeyCtrlO, Rune: 'o', Ctrl: true})
	if !strings.Contains(strings.Join(d.Render(100), "\n"), "без инструментов") {
		t.Error("RU индикатор фильтра не показан")
	}
	for _, r := range "deep" {
		d.HandleKey(term.Key{Kind: term.KeyRune, Rune: r})
	}
	if !strings.Contains(strings.Join(d.Render(100), "\n"), "Поиск: deep") {
		t.Error("RU строка поиска не показана")
	}
}

// TestTreeDialogEnterOpensAction: Enter в дереве открывает диалог действий
// выбранной записи (как прежде у select-диалога).
func TestTreeDialogEnterOpensAction(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	fx := buildTreeFixture(t, store)
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	setTreeCurrent(t, a, store, fx.sessionID)

	a.runCommand(Command{Name: "tree"})
	d := openTreeDialog(t, a)
	if d.Title() != "Session tree" {
		t.Errorf("title = %q", d.Title())
	}
	if d.SelectedID() != fx.m1 {
		t.Fatalf("selected = %q, want %q", d.SelectedID(), fx.m1)
	}
	a.handleKey(kKind(term.KeyEnter))
	ad := openSelectDialog(t, a)
	if ad.Title() != "Entry: user: root question" {
		t.Errorf("action title = %q", ad.Title())
	}
	if want := []string{"edit", "switch", "summarize", "label", "cancel"}; !equalStrings(selectValues(ad), want) {
		t.Errorf("actions = %v, want %v", selectValues(ad), want)
	}
}

// TestTreeDialogHintFitsNarrowDialog: на 80-колоночном терминале (диалог 72)
// подсказка EN/RU целиком помещается в рамку: видны поиск, Ctrl+O и Esc.
func TestTreeDialogHintFitsNarrowDialog(t *testing.T) {
	entries, active, labels := treeSample()
	width := dialogWidth(80)
	if width != 72 {
		t.Fatalf("dialogWidth(80) = %d, want 72", width)
	}
	for _, tc := range []struct{ lang, wantSearch, wantFilter string }{
		{"en", "type to search", "Ctrl+O filter"},
		{"ru", "ввод — поиск", "Ctrl+O фильтр"},
	} {
		d := newTreeDialog(entries, active, labels, "c1", "Tree", NewTheme("mono", nil), tc.lang)
		lines := d.Render(width)
		if len(lines) == 0 {
			t.Fatalf("%s: пустой рендер", tc.lang)
		}
		hintLine := stripSGR(lines[len(lines)-1])
		for _, want := range []string{tc.wantSearch, tc.wantFilter, "Esc"} {
			if !strings.Contains(hintLine, want) {
				t.Errorf("%s: в подсказке нет %q: %q", tc.lang, want, hintLine)
			}
		}
		if strings.Contains(hintLine, "…") {
			t.Errorf("%s: подсказка усечена: %q", tc.lang, hintLine)
		}
		for i, ln := range lines {
			if w := StringWidth(ln); w != width {
				t.Errorf("%s: строка %d шириной %d, want %d: %q", tc.lang, i, w, width, ln)
			}
		}
	}
}

// TestTreeDialogKeepsSelectionByID: смена фильтра и ввод/очистка поиска
// сохраняют выделение по ID, пока запись видима; иначе выбор — первая строка.
func TestTreeDialogKeepsSelectionByID(t *testing.T) {
	entries, active, labels := treeSample()
	d := newTreeDialog(entries, active, labels, "c1", "Session tree", NewTheme("mono", nil), "en")
	ctrlO := term.Key{Kind: term.KeyCtrlO, Rune: 'o', Ctrl: true}
	if !d.selectEntryID("c1") {
		t.Fatal("c1 не найдена")
	}
	d.HandleKey(ctrlO) // noTools: c1 остаётся видимой
	if d.FilterMode() != treeFilterNoTools || d.SelectedID() != "c1" {
		t.Fatalf("noTools: mode=%d selected=%q, want c1", d.FilterMode(), d.SelectedID())
	}
	d.HandleKey(ctrlO) // userOnly: c1 (assistant) скрыта → первая видимая
	if d.SelectedID() != "r1" {
		t.Fatalf("userOnly: selected=%q, want r1", d.SelectedID())
	}
	d.HandleKey(ctrlO) // labeled
	d.HandleKey(ctrlO) // all
	if d.FilterMode() != treeFilterAll {
		t.Fatalf("mode=%d, want all", d.FilterMode())
	}
	if !d.selectEntryID("c2") {
		t.Fatal("c2 не найдена")
	}
	d.HandleKey(ctrlO) // noTools: c2 (tool) скрыта → первая видимая
	if d.SelectedID() != "r1" {
		t.Fatalf("скрытый фильтром выбор: selected=%q, want r1", d.SelectedID())
	}
	d.HandleKey(ctrlO) // userOnly
	d.HandleKey(ctrlO) // labeled
	d.HandleKey(ctrlO) // all
	if !d.selectEntryID("c4") {
		t.Fatal("c4 не найдена")
	}
	for _, r := range "assistant" {
		d.HandleKey(term.Key{Kind: term.KeyRune, Rune: r})
	}
	if d.SelectedID() != "c4" {
		t.Fatalf("поиск 'assistant': selected=%q, want c4", d.SelectedID())
	}
	for _, r := range " deeper" {
		d.HandleKey(term.Key{Kind: term.KeyRune, Rune: r})
	}
	if d.SelectedID() != "c4" {
		t.Fatalf("поиск 'assistant deeper': selected=%q, want c4", d.SelectedID())
	}
	d.HandleKey(kKind(term.KeyBackspace))
	if d.SelectedID() != "c4" {
		t.Fatalf("Backspace: selected=%q, want c4", d.SelectedID())
	}
	d.HandleKey(kKind(term.KeyEsc)) // очистка поиска — выбор остаётся
	if d.Query() != "" || d.SelectedID() != "c4" {
		t.Fatalf("после очистки поиска: query=%q selected=%q, want c4", d.Query(), d.SelectedID())
	}
}

// TestTreeDialogTruncatedWideRowPadsWidth: усечённая строка с широкими рунами
// добивается пробелами до cw — рамка не съезжает.
func TestTreeDialogTruncatedWideRowPadsWidth(t *testing.T) {
	entries := []storage.Entry{{ID: "a", Kind: "message", Message: llm.Message{Role: "user", Content: strings.Repeat("漢字", 40)}}}
	d := newTreeDialog(entries, nil, nil, "", "Tree", NewTheme("mono", nil), "en")
	truncated := 0
	for _, cw := range []int{10, 11, 12, 13, 14, 15, 17, 20, 25} {
		p := d.layoutRow(d.rows[0], cw)
		if p.truncated {
			truncated++
		}
		if w := StringWidth(p.plain); w != cw {
			t.Errorf("cw=%d (truncated=%v): ширина строки %d, want %d: %q", cw, p.truncated, w, cw, p.plain)
		}
	}
	if truncated == 0 {
		t.Fatal("ни одна ширина не дала усечённой строки")
	}
}

// TestTreeDialogMonoSelectedMarker: в mono-теме выбранная строка помечается
// «> » (фон недоступен) и держит ровно cw колонок; в цветной теме — фон без маркера.
func TestTreeDialogMonoSelectedMarker(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	entries, active, labels := treeSample()
	d := newTreeDialog(entries, active, labels, "c1", "Session tree", NewTheme("mono", nil), "en")
	cw := 40
	sel := stripSGR(d.renderRow(d.rows[0], cw, true))
	if !strings.HasPrefix(sel, "> ") {
		t.Errorf("mono выбранная строка без маркера: %q", sel)
	}
	if w := StringWidth(sel); w != cw {
		t.Errorf("mono выбранная строка шириной %d, want %d: %q", w, cw, sel)
	}
	if un := stripSGR(d.renderRow(d.rows[0], cw, false)); strings.HasPrefix(un, "> ") {
		t.Errorf("невыбранная строка с маркером: %q", un)
	}
	d2 := newTreeDialog(entries, active, labels, "c1", "Session tree", NewTheme("dark", nil), "en")
	col := d2.renderRow(d2.rows[0], cw, true)
	if strings.HasPrefix(stripSGR(col), "> ") || !strings.Contains(col, "\x1b[") {
		t.Errorf("цветная выбранная строка должна выделяться фоном без маркера: %q", col)
	}
}
