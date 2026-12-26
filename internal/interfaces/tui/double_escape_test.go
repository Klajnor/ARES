package tui

import (
	"testing"
	"time"

	"ares/internal/storage"
	"ares/internal/term"
)

// fakeClock — детерминированные часы для double-Esc (подменяют a.nowFn).
type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time          { return c.t }
func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newDoubleEscApp(t *testing.T) (*fsApp, *storage.Store, treeFixture, *fakeClock) {
	t.Helper()
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	fx := buildTreeFixture(t, store)
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	setTreeCurrent(t, a, store, fx.sessionID)
	clock := &fakeClock{t: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	a.nowFn = clock.now
	return a, store, fx, clock
}

func pressEsc(a *fsApp) { a.handleKey(kKind(term.KeyEsc)) }

func TestDoubleEscOpensTreeDialog(t *testing.T) {
	a, _, fx, clock := newDoubleEscApp(t)

	// Один Esc в простое с пустым редактором ничего не открывает.
	pressEsc(a)
	if a.dlg != nil {
		t.Fatalf("одиночный Esc открыл диалог: %T", a.dlg)
	}

	// Второй Esc в окне открывает дерево сессии (как /tree).
	clock.advance(100 * time.Millisecond)
	pressEsc(a)
	d := openTreeDialog(t, a)
	if d.Title() != "Session tree" {
		t.Errorf("title = %q", d.Title())
	}
	gotIDs := make([]string, 0, len(d.rows))
	for _, row := range d.rows {
		gotIDs = append(gotIDs, row.node.entry.ID)
	}
	if want := []string{fx.m1, fx.m2, fx.sibA, fx.sibB}; !equalStrings(gotIDs, want) {
		t.Errorf("дерево = %v, want %v", gotIDs, want)
	}

	// Esc закрывает диалог (обрабатывает диалог) и не открывает дерево заново.
	pressEsc(a)
	if a.dlg != nil {
		t.Fatalf("Esc не закрыл дерево: %T", a.dlg)
	}
	// Следующий Esc только запускает отсчёт, следующий за ним — открывает.
	pressEsc(a)
	if a.dlg != nil {
		t.Fatalf("Esc после закрытия диалога открыл дерево: %T", a.dlg)
	}
	clock.advance(50 * time.Millisecond)
	pressEsc(a)
	if d2, ok := a.dlg.(*treeDialog); !ok || d2.Title() != "Session tree" {
		t.Fatalf("двойной Esc после диалога не открыл дерево: %T", a.dlg)
	}
}

func TestDoubleEscOutsideWindow(t *testing.T) {
	a, _, _, clock := newDoubleEscApp(t)

	// Второй Esc спустя окно — не открывает дерево, но обновляет отметку.
	pressEsc(a)
	clock.advance(doubleEscWindow + time.Millisecond)
	pressEsc(a)
	if a.dlg != nil {
		t.Fatalf("Esc после окна открыл дерево: %T", a.dlg)
	}
	// Третий Esc быстро после второго — открывает.
	clock.advance(100 * time.Millisecond)
	pressEsc(a)
	if d, ok := a.dlg.(*treeDialog); !ok || d.Title() != "Session tree" {
		t.Fatalf("быстрый третий Esc не открыл дерево: %T", a.dlg)
	}
	pressEsc(a) // закрыть дерево

	// Ровно на границе окна (<=) — открывает.
	clock.advance(time.Second)
	pressEsc(a)
	clock.advance(doubleEscWindow)
	pressEsc(a)
	if d, ok := a.dlg.(*treeDialog); !ok || d.Title() != "Session tree" {
		t.Fatalf("Esc на границе окна не открыл дерево: %T", a.dlg)
	}
}

func TestDoubleEscPopupResetsTimer(t *testing.T) {
	a, _, _, clock := newDoubleEscApp(t)

	a.ed.SetText("/he")
	a.updateSuggest()
	if !a.sg.Visible() {
		t.Fatal("попап подсказок не открыт")
	}
	// Esc закрывает попап и сбрасывает отметку double-Esc.
	pressEsc(a)
	if a.sg.Visible() {
		t.Fatal("Esc не закрыл попап")
	}
	a.ed.Clear()
	a.updateSuggest()
	clock.advance(50 * time.Millisecond)
	// Сразу после попапа — только отсчёт, не дерево.
	pressEsc(a)
	if a.dlg != nil {
		t.Fatalf("Esc после попапа открыл дерево: %T", a.dlg)
	}
	clock.advance(50 * time.Millisecond)
	pressEsc(a)
	if d, ok := a.dlg.(*treeDialog); !ok || d.Title() != "Session tree" {
		t.Fatalf("двойной Esc после попапа не открыл дерево: %T", a.dlg)
	}
}

func TestDoubleEscRunningTurnCancels(t *testing.T) {
	a, _, _, clock := newDoubleEscApp(t)

	cancelled := 0
	a.running = true
	a.cancel = func() { cancelled++ }
	pressEsc(a)
	if cancelled != 1 || !a.cancelled {
		t.Fatalf("Esc во время хода не отменил ход: cancelled=%d, a.cancelled=%v", cancelled, a.cancelled)
	}
	a.running = false
	// Сразу после отмены (в простое) — только отсчёт, не дерево.
	clock.advance(50 * time.Millisecond)
	pressEsc(a)
	if a.dlg != nil {
		t.Fatalf("Esc после отмены хода открыл дерево: %T", a.dlg)
	}
	clock.advance(50 * time.Millisecond)
	pressEsc(a)
	if d, ok := a.dlg.(*treeDialog); !ok || d.Title() != "Session tree" {
		t.Fatalf("двойной Esc после отмены не открыл дерево: %T", a.dlg)
	}
}

func TestDoubleEscNonEmptyEditorDoesNothing(t *testing.T) {
	a, _, _, clock := newDoubleEscApp(t)

	a.ed.SetText("draft")
	pressEsc(a)
	clock.advance(50 * time.Millisecond)
	pressEsc(a)
	clock.advance(50 * time.Millisecond)
	pressEsc(a)
	if a.dlg != nil {
		t.Fatalf("Esc с непустым редактором открыл дерево: %T", a.dlg)
	}
	if a.ed.Text() != "draft" {
		t.Errorf("редактор изменён: %q", a.ed.Text())
	}
}

func TestDoubleEscNoSessionShowsError(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	clock := &fakeClock{t: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	a.nowFn = clock.now

	pressEsc(a)
	clock.advance(100 * time.Millisecond)
	pressEsc(a)
	if a.dlg != nil {
		t.Fatalf("без сессии дерево не должно открываться: %T", a.dlg)
	}
	if kind, text := lastBlockText(a); kind != blockError || text != "No active session" {
		t.Errorf("без сессии: %v %q", kind, text)
	}
}
