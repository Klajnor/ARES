package tui

import (
	"context"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"ares/internal/agent"
	"ares/internal/llm"
	"ares/internal/storage"
	"ares/internal/term"
)

type treeFixture struct {
	sessionID          string
	m1, m2, sibA, sibB string
}

// buildTreeFixture создаёт ветвистое дерево:
// m1 (user) → m2 (assistant); m1 → sibA (assistant) → sibB (user, текущий leaf).
func buildTreeFixture(t *testing.T, store *storage.Store) treeFixture {
	t.Helper()
	s, err := store.CreateSession("branched", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	add := func(m llm.Message) string {
		if err := store.AddMessage(s.ID, m); err != nil {
			t.Fatal(err)
		}
		entries, err := store.GetEntries(s.ID)
		if err != nil || len(entries) == 0 {
			t.Fatalf("entries: %v", err)
		}
		return entries[len(entries)-1].ID
	}
	m1 := add(llm.Message{Role: "user", Content: "root question"})
	m2 := add(llm.Message{Role: "assistant", Content: "root reply"})
	if _, err := store.SetSessionLeaf(s.ID, m1); err != nil {
		t.Fatal(err)
	}
	sibA := add(llm.Message{Role: "assistant", Content: "alt answer"})
	sibB := add(llm.Message{Role: "user", Content: "alt follow-up"})
	if _, err := store.SetEntryLabel(s.ID, m2, "old"); err != nil {
		t.Fatal(err)
	}
	return treeFixture{sessionID: s.ID, m1: m1, m2: m2, sibA: sibA, sibB: sibB}
}

func setTreeCurrent(t *testing.T, a *fsApp, store *storage.Store, sessionID string) {
	t.Helper()
	cur, err := store.GetSession(sessionID)
	if err != nil || cur == nil {
		t.Fatalf("GetSession(%s): %v", sessionID, err)
	}
	a.current = cur
}

func selectValues(d *selectDialog) []string {
	out := make([]string, 0, len(d.items))
	for _, it := range d.items {
		out = append(out, it.Value)
	}
	return out
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func messageContents(msgs []llm.Message) []string {
	out := make([]string, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, m.Content)
	}
	return out
}

// gatedLLM — fake LLM, который сообщает о старте вызова и ждёт release:
// позволяет детерминированно проверить состояние до завершения LLM.
type gatedLLM struct {
	reply   string
	calls   int
	started chan struct{}
	release chan struct{}
}

func (g *gatedLLM) Chat(ctx context.Context, _ []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	g.calls++
	select {
	case g.started <- struct{}{}:
	default:
	}
	select {
	case <-g.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return &llm.ChatResponse{
		Message:      llm.Message{Role: "assistant", Content: g.reply},
		FinishReason: "stop",
		Usage:        &llm.Usage{PromptTokens: 3, CompletionTokens: 2, TotalTokens: 5},
	}, nil
}

func TestFullscreenTreeNoSessionAndEmpty(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	a.runCommand(Command{Name: "tree"})
	if a.dlg != nil {
		t.Fatalf("без сессии диалог не должен открываться: %T", a.dlg)
	}
	if kind, text := lastBlockText(a); kind != blockError || text != "No active session" {
		t.Errorf("без сессии: %v %q", kind, text)
	}
	store := storage.New(dataDir)
	s, err := store.CreateSession("empty", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	setTreeCurrent(t, a, store, s.ID)
	a.runCommand(Command{Name: "tree"})
	if a.dlg != nil {
		t.Fatalf("пустое дерево не должно открывать диалог: %T", a.dlg)
	}
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Session has no entries" {
		t.Errorf("пустое дерево: %v %q", kind, text)
	}
}

func TestFullscreenTreeDialogOrderMarkersAndCancel(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	fx := buildTreeFixture(t, store)
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	setTreeCurrent(t, a, store, fx.sessionID)

	blocksBefore := len(a.blocks)
	a.runCommand(Command{Name: "tree"})
	d := openTreeDialog(t, a)
	if d.Title() != "Session tree" {
		t.Errorf("title = %q", d.Title())
	}
	gotIDs := make([]string, 0, len(d.rows))
	for _, row := range d.rows {
		gotIDs = append(gotIDs, row.node.entry.ID)
	}
	if want := []string{fx.m1, fx.m2, fx.sibA, fx.sibB}; !equalStrings(gotIDs, want) {
		t.Fatalf("порядок дерева = %v, want %v", gotIDs, want)
	}
	rows := treePlainRows(d, 100)
	wantRows := []string{
		"▾ ● user: root question",
		"├─   ○ assistant: root reply",
		"└─ ▾ ● assistant: alt answer",
		"   └─   ◉ user: alt follow-up",
	}
	for i, want := range wantRows {
		if !strings.HasPrefix(rows[i], want) {
			t.Errorf("row %d = %q, want prefix %q", i, rows[i], want)
		}
	}
	if !strings.Contains(rows[1], "[old]") {
		t.Errorf("метка записи не в строке: %q", rows[1])
	}
	if strings.Contains(rows[0], "[old]") {
		t.Errorf("лишняя метка в строке без метки: %q", rows[0])
	}

	// Esc на первом диалоге ничего не меняет.
	a.handleKey(kKind(term.KeyEsc))
	if a.dlg != nil {
		t.Fatalf("диалог не закрыт: %T", a.dlg)
	}
	if len(a.blocks) != blocksBefore {
		t.Errorf("отмена добавила блоки: %d → %d", blocksBefore, len(a.blocks))
	}
	if got, _ := store.GetSession(fx.sessionID); got == nil || got.LeafID != fx.sibB {
		t.Fatalf("отмена изменила leaf: %+v", got)
	}

	// User-запись: в действиях первой идёт правка текста.
	a.runCommand(Command{Name: "tree"})
	pickTreeEntry(t, a, fx.m1)
	ad := openSelectDialog(t, a)
	if ad.Title() != "Entry: user: root question" {
		t.Errorf("action title = %q", ad.Title())
	}
	if want := []string{"edit", "switch", "summarize", "label", "cancel"}; !equalStrings(selectValues(ad), want) {
		t.Errorf("действия user-записи = %v, want %v", selectValues(ad), want)
	}
	a.handleKey(kKind(term.KeyEsc))
	if a.dlg != nil {
		t.Fatalf("action-диалог не закрыт: %T", a.dlg)
	}
	if got, _ := store.GetSession(fx.sessionID); got == nil || got.LeafID != fx.sibB {
		t.Fatalf("Esc в action-диалоге изменил leaf: %+v", got)
	}

	// Assistant-запись: правки текста нет; Cancel ничего не меняет.
	a.runCommand(Command{Name: "tree"})
	pickTreeEntry(t, a, fx.m2)
	ad = openSelectDialog(t, a)
	if want := []string{"switch", "summarize", "label", "cancel"}; !equalStrings(selectValues(ad), want) {
		t.Errorf("действия assistant-записи = %v, want %v", selectValues(ad), want)
	}
	pickValue(t, a, "cancel")
	if a.dlg != nil {
		t.Fatalf("диалог не закрыт после cancel: %T", a.dlg)
	}
	if got, _ := store.GetSession(fx.sessionID); got == nil || got.LeafID != fx.sibB {
		t.Fatalf("cancel изменил leaf: %+v", got)
	}
	if len(a.blocks) != blocksBefore {
		t.Errorf("cancel добавил блоки: %d → %d", blocksBefore, len(a.blocks))
	}
}

func TestFullscreenTreeSwitchAndEdit(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	fx := buildTreeFixture(t, store)
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	setTreeCurrent(t, a, store, fx.sessionID)

	// switch: leaf = m2, активная ветка m1→m2.
	a.runCommand(Command{Name: "tree"})
	pickTreeEntry(t, a, fx.m2)
	pickValue(t, a, "switch")
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Branch switched" {
		t.Errorf("switch block: %v %q", kind, text)
	}
	if a.status != "Branch switched" {
		t.Errorf("status = %q", a.status)
	}
	got, _ := store.GetSession(fx.sessionID)
	if got == nil || got.LeafID != fx.m2 || a.current == nil || a.current.LeafID != fx.m2 {
		t.Fatalf("leaf после switch: store=%+v current=%+v", got, a.current)
	}
	msgs, _ := store.GetMessages(fx.sessionID)
	if got, want := messageContents(msgs), []string{"root question", "root reply"}; !equalStrings(got, want) {
		t.Errorf("messages = %v, want %v", got, want)
	}
	if countUserBlocks(a, "root question") != 0 || countUserBlocks(a, "alt follow-up") != 0 {
		t.Error("переключение не должно добавлять блоки пользователя")
	}

	// edit m1 (корень, parent ""): leaf очищается, текст сообщения — в редакторе.
	a.runCommand(Command{Name: "tree"})
	pickTreeEntry(t, a, fx.m1)
	pickValue(t, a, "edit")
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Switched to parent; message loaded into editor" {
		t.Errorf("edit block: %v %q", kind, text)
	}
	if a.dlg != nil {
		t.Fatalf("диалог не закрыт после edit: %T", a.dlg)
	}
	if a.ed.Text() != "root question" {
		t.Errorf("редактор = %q", a.ed.Text())
	}
	got, _ = store.GetSession(fx.sessionID)
	if got == nil || got.LeafID != "" || a.current == nil || a.current.LeafID != "" {
		t.Fatalf("leaf после edit корня: store=%+v current=%+v", got, a.current)
	}
	if msgs, _ := store.GetMessages(fx.sessionID); len(msgs) != 0 {
		t.Errorf("messages после edit корня = %+v", msgs)
	}

	// edit sibB (user): leaf = родитель sibA, текст в редакторе.
	a.runCommand(Command{Name: "tree"})
	pickTreeEntry(t, a, fx.sibB)
	pickValue(t, a, "edit")
	if a.ed.Text() != "alt follow-up" {
		t.Errorf("редактор = %q", a.ed.Text())
	}
	got, _ = store.GetSession(fx.sessionID)
	if got == nil || got.LeafID != fx.sibA {
		t.Fatalf("leaf после edit sibB = %+v, want %s", got, fx.sibA)
	}
	msgs, _ = store.GetMessages(fx.sessionID)
	if got, want := messageContents(msgs), []string{"root question", "alt answer"}; !equalStrings(got, want) {
		t.Errorf("messages = %v, want %v", got, want)
	}
}

func TestFullscreenTreeEditSanitizesEditor(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	s, err := store.CreateSession("dirty", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	raw := "before\x1b[31mRED\x1b[0m\x1b]0;title\x07\x07\x01\r\nnext\tcol\x00after"
	if err := store.AddMessage(s.ID, llm.Message{Role: "user", Content: raw}); err != nil {
		t.Fatal(err)
	}
	entries, err := store.GetEntries(s.ID)
	if err != nil || len(entries) != 1 {
		t.Fatalf("entries = %+v, %v", entries, err)
	}
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	setTreeCurrent(t, a, store, s.ID)

	a.runCommand(Command{Name: "tree"})
	pickTreeEntry(t, a, entries[0].ID)
	pickValue(t, a, "edit")
	text := a.ed.Text()
	if strings.ContainsRune(text, '\x1b') {
		t.Errorf("в редакторе остался ESC: %q", text)
	}
	if strings.ContainsAny(text, "\r\t\x00\x01\x07") {
		t.Errorf("в редакторе остались управляющие символы: %q", text)
	}
	for _, r := range text {
		if r != '\n' && isControlRune(r) {
			t.Errorf("управляющая руна %U в редакторе: %q", r, text)
		}
	}
	if strings.Contains(text, "]0;") {
		t.Errorf("OSC-последовательность не удалена: %q", text)
	}
	for _, want := range []string{"before", "RED", "next", "col", "after", "\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("в редакторе нет %q: %q", want, text)
		}
	}
	// Кадр с загруженным текстом цел: строки ровно ширины терминала, без чужих SGR.
	a.scr.Invalidate()
	a.draw()
	if len(a.scr.prev) != 30 {
		t.Fatalf("строк кадра = %d, want 30", len(a.scr.prev))
	}
	for i, ln := range a.scr.prev {
		if w := StringWidth(ln); w != 100 {
			t.Errorf("строка кадра %d шириной %d: %q", i, w, ln)
		}
	}
	frameOut := strings.Join(a.scr.prev, "\n")
	for _, bad := range []string{"\x1b[31m", "\x1b]0;", "\x07", "\x00", "\x01"} {
		if strings.Contains(frameOut, bad) {
			t.Errorf("в кадре осталось %q", bad)
		}
	}
}

func TestFullscreenTreeLabels(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	fx := buildTreeFixture(t, store)
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	setTreeCurrent(t, a, store, fx.sessionID)

	// Установка метки.
	a.runCommand(Command{Name: "tree"})
	pickTreeEntry(t, a, fx.m1)
	pickValue(t, a, "label")
	in := openInputDialog(t, a)
	if in.Value() != "" {
		t.Errorf("начальная метка = %q, want empty", in.Value())
	}
	typeKeys(in, "important")
	a.handleKey(kKind(term.KeyEnter))
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Label set: important" {
		t.Errorf("label block: %v %q", kind, text)
	}
	got, _ := store.GetSession(fx.sessionID)
	if got == nil || got.Labels[fx.m1] != "important" {
		t.Fatalf("labels в хранилище = %+v", got)
	}
	if a.current == nil || a.current.Labels[fx.m1] != "important" {
		t.Fatalf("a.current.Labels = %+v", a.current)
	}
	// Метка видна в строке записи при следующем открытии дерева.
	a.runCommand(Command{Name: "tree"})
	d := openTreeDialog(t, a)
	if rows := treePlainRows(d, 100); !strings.Contains(rows[0], "[important]") {
		t.Errorf("метка не в строке записи: %q", rows[0])
	}
	// Отмена ввода метки ничего не меняет.
	pickTreeEntry(t, a, fx.m1)
	pickValue(t, a, "label")
	in = openInputDialog(t, a)
	if in.Value() != "important" {
		t.Errorf("начальная метка = %q, want important", in.Value())
	}
	typeKeys(in, "xxx")
	a.handleKey(kKind(term.KeyEsc))
	if got, _ := store.GetSession(fx.sessionID); got == nil || got.Labels[fx.m1] != "important" {
		t.Errorf("Esc изменил метку: %+v", got)
	}
	// Очистка метки (Ctrl+U → пусто → Enter).
	a.runCommand(Command{Name: "tree"})
	pickTreeEntry(t, a, fx.m1)
	pickValue(t, a, "label")
	in = openInputDialog(t, a)
	in.HandleKey(kKind(term.KeyCtrlU))
	a.handleKey(kKind(term.KeyEnter))
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Label cleared" {
		t.Errorf("clear block: %v %q", kind, text)
	}
	got, _ = store.GetSession(fx.sessionID)
	if got == nil {
		t.Fatal("session lost")
	}
	if _, ok := got.Labels[fx.m1]; ok {
		t.Errorf("метка не удалена: %+v", got.Labels)
	}
	if a.current == nil {
		t.Fatal("a.current nil")
	}
	if _, ok := a.current.Labels[fx.m1]; ok {
		t.Errorf("a.current.Labels не обновлён: %+v", a.current.Labels)
	}
}

func TestFullscreenTreeSummarize(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	fx := buildTreeFixture(t, store)
	llmFake := &gatedLLM{reply: "old branch summary", started: make(chan struct{}, 1), release: make(chan struct{})}
	a := newTestFSApp(t, root, ws, env, llmFake)
	setTreeCurrent(t, a, store, fx.sessionID)

	a.runCommand(Command{Name: "tree"})
	pickTreeEntry(t, a, fx.m2)
	pickValue(t, a, "summarize")
	if !a.running {
		t.Fatal("асинхронное переключение не запущено")
	}
	if a.runQueue != nil {
		t.Error("runQueue должен быть nil, как у /compact")
	}
	select {
	case <-llmFake.started:
	case <-time.After(5 * time.Second):
		t.Fatal("summarize не дошёл до вызова LLM")
	}
	// Пока LLM заблокирован, leaf не меняется.
	if got, _ := store.GetSession(fx.sessionID); got == nil || got.LeafID != fx.sibB {
		t.Fatalf("leaf изменился до завершения LLM: %+v", got)
	}
	close(llmFake.release)
	res := awaitTurnDone(t, a)
	if res.branchSwitch == nil || res.branchSwitch.err != nil {
		t.Fatalf("branchSwitch result = %+v", res.branchSwitch)
	}
	a.finishTurn(res)
	if a.running {
		t.Error("running не сброшен после finishTurn")
	}
	if llmFake.calls != 1 {
		t.Errorf("LLM вызовов = %d, want 1", llmFake.calls)
	}
	entries, _ := store.GetEntries(fx.sessionID)
	var bs *storage.Entry
	for i := range entries {
		if entries[i].Kind == "branch_summary" {
			bs = &entries[i]
		}
	}
	if bs == nil {
		t.Fatalf("нет branch_summary: %+v", entries)
	}
	if bs.ParentID != fx.m2 || bs.FromID != fx.sibB || bs.Summary != "old branch summary" {
		t.Errorf("branch_summary = %+v", bs)
	}
	got, _ := store.GetSession(fx.sessionID)
	if got == nil || got.LeafID != bs.ID {
		t.Errorf("leaf после summary = %+v, want %s", got, bs.ID)
	}
	if a.current == nil || a.current.LeafID != bs.ID {
		t.Errorf("a.current не обновлён: %+v", a.current)
	}
	msgs, _ := store.GetMessages(fx.sessionID)
	if got, want := messageContents(msgs), []string{"root question", "root reply", storage.BranchSummaryPrefix + "old branch summary"}; !equalStrings(got, want) {
		t.Errorf("messages = %v, want %v", got, want)
	}
	if a.status != "Branch switched; old branch summarized" {
		t.Errorf("status = %q", a.status)
	}
	if _, text := lastBlockText(a); text != "Summary of abandoned branch: old branch summary" {
		t.Errorf("блок сводки = %q", text)
	}
	if countUserBlocks(a, "root question") != 0 || countUserBlocks(a, "alt follow-up") != 0 {
		t.Error("summarize не должен добавлять блоки пользователя")
	}
}

func TestFullscreenTreeSummarizeCancel(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	fx := buildTreeFixture(t, store)
	block := &blockingLLM{started: make(chan struct{}, 1)}
	a := newTestFSApp(t, root, ws, env, block)
	setTreeCurrent(t, a, store, fx.sessionID)

	a.runCommand(Command{Name: "tree"})
	pickTreeEntry(t, a, fx.m2)
	pickValue(t, a, "summarize")
	select {
	case <-block.started:
	case <-time.After(5 * time.Second):
		t.Fatal("summarize не дошёл до вызова LLM")
	}
	// Esc отменяет асинхронное переключение как обычный ход.
	a.handleKey(kKind(term.KeyEsc))
	res := awaitTurnDone(t, a)
	if res.branchSwitch == nil || res.branchSwitch.err == nil {
		t.Fatalf("ожидалась отмена: %+v", res.branchSwitch)
	}
	a.finishTurn(res)
	if a.running {
		t.Error("running не сброшен после отмены")
	}
	if kind, text := lastBlockText(a); kind != blockPlain || text != "turn cancelled" {
		t.Errorf("блок отмены: %v %q", kind, text)
	}
	if got, _ := store.GetSession(fx.sessionID); got == nil || got.LeafID != fx.sibB {
		t.Fatalf("отмена изменила leaf: %+v", got)
	}
	entries, _ := store.GetEntries(fx.sessionID)
	for _, e := range entries {
		if e.Kind == "branch_summary" {
			t.Errorf("после отмены появилась branch_summary: %+v", e)
		}
	}
}

func TestFullscreenTreeEndToEnd(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	s, err := store.CreateSession("branched", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	add := func(m llm.Message) string {
		if err := store.AddMessage(s.ID, m); err != nil {
			t.Fatal(err)
		}
		entries, _ := store.GetEntries(s.ID)
		return entries[len(entries)-1].ID
	}
	m1 := add(llm.Message{Role: "user", Content: "root question"})
	m2 := add(llm.Message{Role: "assistant", Content: "root reply"})
	if _, err := store.SetSessionLeaf(s.ID, m1); err != nil {
		t.Fatal(err)
	}
	alt := add(llm.Message{Role: "assistant", Content: "alt answer"})
	if _, err := store.SetEntryLabel(s.ID, m2, "old"); err != nil {
		t.Fatal(err)
	}
	llmFake := &fakeLLM{reply: "abandoned branch summary"}
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 100, 30, llmFake)

	// Стартовая сессия активна, но пуста — дерева ещё нет.
	feed(t, pw, "/tree\r")
	waitOutput(t, tr, "Session has no entries", 3*time.Second)
	feed(t, pw, "/sessions "+s.ID)
	feedEsc(t, pw)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Using session "+s.ID, 3*time.Second)

	// Дерево: порядок m1→m2, m1→alt; активная ветка m1→alt.
	feed(t, pw, "/tree\r")
	waitOutput(t, tr, "Session tree", 3*time.Second)
	waitOutput(t, tr, "1/3", 3*time.Second)
	waitOutput(t, tr, "[old]", 3*time.Second)
	waitOutput(t, tr, "◉ assistant: alt answer", 3*time.Second)
	// Выбираем m2 (assistant) → switch.
	feed(t, pw, "\x1b[B")
	waitOutput(t, tr, "2/3", 3*time.Second)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Entry: assistant: root reply", 3*time.Second)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Branch switched", 3*time.Second)
	if got, _ := store.GetSession(s.ID); got == nil || got.LeafID != m2 {
		t.Fatalf("leaf после switch = %+v, want %s", got, m2)
	}
	if msgs, _ := store.GetMessages(s.ID); len(msgs) != 2 || msgs[0].Content != "root question" || msgs[1].Content != "root reply" {
		t.Fatalf("messages после switch = %+v", msgs)
	}

	// Выбираем alt → summarize (вторая строка действий).
	feed(t, pw, "/tree\r")
	waitOutput(t, tr, "1/3", 3*time.Second)
	feed(t, pw, "\x1b[B")
	waitOutput(t, tr, "2/3", 3*time.Second)
	feed(t, pw, "\x1b[B")
	waitOutput(t, tr, "3/3", 3*time.Second)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Entry: assistant: alt answer", 3*time.Second)
	feed(t, pw, "\x1b[B")
	waitOutput(t, tr, "2/4", 3*time.Second)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Branch switched; old branch summarized", 5*time.Second)
	waitOutput(t, tr, "Summary of abandoned branch: abandoned branch summary", 5*time.Second)
	waitUntil(t, "branch_summary в хранилище", 3*time.Second, func() bool {
		entries, _ := store.GetEntries(s.ID)
		for _, e := range entries {
			if e.Kind == "branch_summary" && e.ParentID == alt && e.Summary == "abandoned branch summary" {
				return true
			}
		}
		return false
	})
	if llmFake.calls != 1 {
		t.Errorf("LLM вызовов = %d, want 1", llmFake.calls)
	}
	msgs, _ := store.GetMessages(s.ID)
	if len(msgs) != 3 || msgs[2].Content != storage.BranchSummaryPrefix+"abandoned branch summary" {
		t.Errorf("messages после summarize = %+v", msgs)
	}
	got, _ := store.GetSession(s.ID)
	if got == nil || got.LeafID == "" || got.LeafID == alt || got.LeafID == m2 {
		t.Errorf("leaf после summarize = %+v", got)
	}
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
}

func TestFormatSessionTree(t *testing.T) {
	entries := []storage.Entry{
		{ID: "e1", Kind: "message", Timestamp: "2026-12-25T01:00:00.000000000Z", Message: llm.Message{Role: "user", Content: "root\nline two"}},
		{ID: "e2", ParentID: "e1", Kind: "message", Timestamp: "2026-12-25T01:00:01.000000000Z", Message: llm.Message{Role: "tool", Name: "shell_exec", Content: "result text"}},
		{ID: "e3", ParentID: "e2", Kind: "compaction", Timestamp: "2026-12-25T01:00:02.000000000Z", Summary: "compacted summary"},
		{ID: "e4", ParentID: "e3", Kind: "branch_summary", Timestamp: "2026-12-25T01:00:03.000000000Z", Summary: "left branch sum"},
		{ID: "e5", ParentID: "e1", Kind: "message", Timestamp: "2026-12-25T01:00:04.000000000Z", Message: llm.Message{Role: "user", Content: "sibling"}},
	}
	active := map[string]bool{"e1": true, "e2": true}
	labels := map[string]string{"e2": "lbl"}
	text := FormatSessionTree(entries, active, labels, "e2", "en")
	lines := strings.Split(text, "\n")
	want := []string{
		"Session tree:",
		"● user: root line two  01:00:00",
		"├─ ◉ tool shell_exec: result text  01:00:01 · [lbl]",
		"│  └─ ○ compaction: compacted summary  01:00:02",
		"│     └─ ○ branch summary: left branch sum  01:00:03",
		"└─ ○ user: sibling  01:00:04",
		"",
		"Use /tree in the fullscreen TUI to switch branches, edit messages and set labels.",
	}
	if len(lines) != len(want) {
		t.Fatalf("строк = %d, want %d:\n%s", len(lines), len(want), text)
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Errorf("line %d = %q, want %q", i, lines[i], want[i])
		}
	}
	// Пустое дерево и русская локализация.
	empty := FormatSessionTree(nil, nil, nil, "", "en")
	if !strings.Contains(empty, "no entries") || !strings.Contains(empty, "fullscreen TUI") {
		t.Errorf("пустое дерево:\n%s", empty)
	}
	ru := FormatSessionTree([]storage.Entry{
		{ID: "a", Kind: "message", Message: llm.Message{Role: "user", Content: "привет"}},
	}, map[string]bool{"a": true}, nil, "", "ru")
	if !strings.Contains(ru, "Дерево сессии:") || !strings.Contains(ru, "● пользователь: привет") {
		t.Errorf("ru дерево:\n%s", ru)
	}

	// Повреждённая метка времени: ESC-последовательность, управляющие символы,
	// многобайтовые руны и невалидный UTF-8 — без control-символов и валидный UTF-8.
	badTS := "2026-12-25\x1b[31m\tT01:00:00\x07\xff" + strings.Repeat("я", 20)
	dirty := FormatSessionTree([]storage.Entry{
		{ID: "b", Kind: "message", Timestamp: badTS, Message: llm.Message{Role: "user", Content: "hi"}},
	}, map[string]bool{"b": true}, map[string]string{"b": "lab"}, "", "en")
	if !utf8.ValidString(dirty) {
		t.Errorf("дерево с повреждённым временем — невалидный UTF-8: %q", dirty)
	}
	if strings.ContainsRune(dirty, '\x1b') || strings.ContainsAny(dirty, "\r\t\x07") {
		t.Errorf("дерево с повреждённым временем содержит control-символы: %q", dirty)
	}
	for _, r := range dirty {
		if r != '\n' && isControlRune(r) {
			t.Errorf("управляющая руна %U в дереве: %q", r, dirty)
		}
	}
	if !strings.Contains(dirty, "2026-12-25") || !strings.Contains(dirty, "[lab]") {
		t.Errorf("дерево потеряло время/метку: %q", dirty)
	}
	if got := shortTimestamp(strings.Repeat("я", 25)); got != strings.Repeat("я", 19) {
		t.Errorf("обрезка по рунам = %q, want 19 рун", got)
	}
	if got := shortTimestamp(badTS); !utf8.ValidString(got) || strings.ContainsAny(got, "\x1b\r\t\x07") || utf8.RuneCountInString(got) > 19 {
		t.Errorf("shortTimestamp(badTS) = %q", got)
	}
}

func TestLineModeTree(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	fx := buildTreeFixture(t, store)
	input := strings.Join([]string{
		"/tree",
		"/sessions " + fx.sessionID,
		"/tree",
		"/quit",
	}, "\n") + "\n"
	var out, errOut strings.Builder
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader(input), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, errOut=%s", code, errOut.String())
	}
	text := out.String()
	for _, want := range []string{
		"no entries",
		"Session tree:",
		"● user: root question",
		"├─ ○ assistant: root reply",
		"└─ ● assistant: alt answer",
		"   └─ ◉ user: alt follow-up",
		"[old]",
		"Use /tree in the fullscreen TUI",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("line output missing %q:\n%s", want, text)
		}
	}
}
