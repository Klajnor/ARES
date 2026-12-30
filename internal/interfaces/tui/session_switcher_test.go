package tui

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"ares/internal/agent"
	"ares/internal/i18n"
	"ares/internal/storage"
	"ares/internal/term"
)

func altS() term.Key {
	return term.Key{Kind: term.KeyRune, Rune: 's', Alt: true}
}

func ctrlF() term.Key {
	// Как приходит сырой \x06 из декодера (KeyOther, Rune 'f', Ctrl).
	return term.Key{Kind: term.KeyOther, Rune: 'f', Ctrl: true}
}

func switcherSession(t *testing.T, store *storage.Store, title, updated string) storage.Session {
	t.Helper()
	s, err := store.CreateSession(title, "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if updated != "" {
		s.UpdatedAt = updated
		if err := store.UpdateSession(s); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func linkToWorkspace(t *testing.T, a *fsApp, sessions ...storage.Session) {
	t.Helper()
	for _, s := range sessions {
		if _, err := a.rt.Storage.AddSessionWorkspace(s.ID, a.rt.Workspace); err != nil {
			t.Fatal(err)
		}
	}
}

// setSessionUpdated задаёт UpdatedAt, сохраняя связи сессии (перечитывает её).
func setSessionUpdated(t *testing.T, store *storage.Store, id, updated string) {
	t.Helper()
	s, err := store.GetSession(id)
	if err != nil || s == nil {
		t.Fatalf("GetSession(%s): %v %+v", id, err, s)
	}
	s.UpdatedAt = updated
	if err := store.UpdateSession(*s); err != nil {
		t.Fatal(err)
	}
}

func itemValues(items []selectItem) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, it.Value)
	}
	return out
}

// pickDialogValue выбирает в текущем select-диалоге элемент value (с учётом
// текущей позиции выбора) и подтверждает Enter.
func pickDialogValue(t *testing.T, a *fsApp, value string) {
	t.Helper()
	d := openSelectDialog(t, a)
	idx := -1
	for i, mi := range d.matched {
		if d.items[mi].Value == value {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Fatalf("в диалоге %q нет значения %q (есть %v)", d.Title(), value, matchedValues(d))
	}
	for d.sel < idx {
		d.HandleKey(kKind(term.KeyDown))
	}
	for d.sel > idx {
		d.HandleKey(kKind(term.KeyUp))
	}
	a.handleKey(kKind(term.KeyEnter))
}

// TestSessionSwitcherAltSOpens: Alt+S открывает переключатель (и при активном
// ходе/ожидании вопроса), Esc закрывает; в диалогах Alt+S игнорируется.
func TestSessionSwitcherAltSOpens(t *testing.T) {
	t.Run("idle and esc", func(t *testing.T) {
		a, _ := newParallelApp(t, &fakeLLM{reply: "x"})
		store := a.rt.Storage
		sa := switcherSession(t, store, "alpha", "")
		sb := switcherSession(t, store, "beta", "")
		linkToWorkspace(t, a, sa, sb)
		a.current = &sa

		a.handleKey(altS())
		d := openSelectDialog(t, a)
		if d.Title() != "Sessions — current folder" {
			t.Fatalf("title = %q", d.Title())
		}
		if d.hint != i18n.T("en", "tui.switcher.hint") {
			t.Errorf("hint = %q", d.hint)
		}
		// Alt+S в диалоге игнорируется: диалог тот же.
		a.handleKey(altS())
		if d2 := openSelectDialog(t, a); d2 != d {
			t.Error("Alt+S inside dialog replaced the dialog")
		}
		a.handleKey(kKind(term.KeyEsc))
		if a.dlg != nil {
			t.Fatalf("Esc did not close switcher: %T", a.dlg)
		}
	})

	t.Run("while turn running", func(t *testing.T) {
		llmFake := newGateLLM(1)
		a, sa, _ := newParallelPair(t, llmFake)
		a.ed.SetText("go")
		a.submit()
		waitStartedCall(t, a, llmFake, 1)
		a.handleKey(altS())
		d := openSelectDialog(t, a)
		if !strings.HasPrefix(d.Title(), "Sessions") {
			t.Fatalf("switcher title while running = %q", d.Title())
		}
		a.handleKey(kKind(term.KeyEsc))
		close(llmFake.gates[0])
		waitParallel(t, "running turn finished", a, func() bool { return !a.running })
		_ = sa
	})

	t.Run("while awaiting question", func(t *testing.T) {
		llmFake := newAskLLM()
		a, sa, _ := newParallelPair(t, llmFake)
		linkToWorkspace(t, a, sa)
		a.ed.SetText("go")
		a.submit()
		waitParallel(t, "waiting", a, func() bool { return a.isWaitingSession(sa.ID) })
		a.handleKey(altS())
		if _, ok := a.dlg.(*selectDialog); !ok {
			t.Fatalf("Alt+S while awaiting question: dlg=%T", a.dlg)
		}
		a.handleKey(kKind(term.KeyEsc))
		if !a.qAwaiting || a.answerCh == nil {
			t.Fatal("switcher cleared active question state")
		}
		// Завершаем вопрос ответом.
		a.ed.SetText("ans")
		a.submit()
		waitParallel(t, "finished", a, func() bool { return !a.running })
	})

	t.Run("raw fullscreen input", func(t *testing.T) {
		t.Setenv("ARES_LANG", "en")
		root, _, ws, env := setupTUIEnv(t, "en")
		tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 120, 30, &fakeLLM{reply: "x"})
		feed(t, pw, "\x1bs")
		waitOutput(t, tr, "╭─ Sessions — current folder", 3*time.Second)
		waitOutput(t, tr, "Ctrl+F", 3*time.Second)
		feedEsc(t, pw)
		feed(t, pw, "/quit\r")
		waitExit(t, codeCh, errOut)
	})
}

// TestSessionSwitcherOrderingAndMarkers: waiting → running → остальные,
// внутри групп UpdatedAt desc, маркеры ? / ●, пометка текущей сессии.
func TestSessionSwitcherOrderingAndMarkers(t *testing.T) {
	a, _ := newParallelApp(t, &fakeLLM{reply: "x"})
	store := a.rt.Storage
	sWaitNew := switcherSession(t, store, "wait-new", "2026-01-01T00:00:05Z")
	sWaitOld := switcherSession(t, store, "wait-old", "2026-01-01T00:00:01Z")
	sRunNew := switcherSession(t, store, "run-new", "2026-01-01T00:00:04Z")
	sRunOld := switcherSession(t, store, "run-old", "2026-01-01T00:00:02Z")
	sIdleNew := switcherSession(t, store, "idle-new", "2026-01-01T00:00:06Z")
	sIdleOld := switcherSession(t, store, "idle-old", "2026-01-01T00:00:03Z")
	all := []storage.Session{sWaitNew, sWaitOld, sRunNew, sRunOld, sIdleNew, sIdleOld}
	linkToWorkspace(t, a, all...)
	// AddSessionWorkspace обновляет UpdatedAt — возвращаем заданные метки.
	setSessionUpdated(t, store, sWaitNew.ID, "2026-01-01T00:00:05Z")
	setSessionUpdated(t, store, sWaitOld.ID, "2026-01-01T00:00:01Z")
	setSessionUpdated(t, store, sRunNew.ID, "2026-01-01T00:00:04Z")
	setSessionUpdated(t, store, sRunOld.ID, "2026-01-01T00:00:02Z")
	setSessionUpdated(t, store, sIdleNew.ID, "2026-01-01T00:00:06Z")
	setSessionUpdated(t, store, sIdleOld.ID, "2026-01-01T00:00:03Z")
	a.current = &sIdleNew
	a.runs[sWaitNew.ID] = &sessionRuntime{running: true, qAwaiting: true}
	a.runs[sWaitOld.ID] = &sessionRuntime{running: true, qAwaiting: true}
	a.runs[sRunNew.ID] = &sessionRuntime{running: true}
	a.runs[sRunOld.ID] = &sessionRuntime{running: true}

	a.openSessionSwitcher()
	d := openSelectDialog(t, a)
	wantOrder := []string{sWaitNew.ID, sWaitOld.ID, sRunNew.ID, sRunOld.ID, sIdleNew.ID, sIdleOld.ID}
	if got := strings.Join(itemValues(d.items), ","); got != strings.Join(wantOrder, ",") {
		t.Fatalf("order = %v, want %v", itemValues(d.items), wantOrder)
	}
	if it := findItemByValue(d, sWaitNew.ID); !strings.HasPrefix(it.Label, "? ") || !strings.Contains(itemText(it), "waiting for answer") {
		t.Errorf("waiting item = %+v", it)
	}
	if it := findItemByValue(d, sRunNew.ID); !strings.HasPrefix(it.Label, "● ") || !strings.Contains(itemText(it), "running") {
		t.Errorf("running item = %+v", it)
	}
	if it := findItemByValue(d, sIdleNew.ID); strings.HasPrefix(it.Label, "? ") || strings.HasPrefix(it.Label, "● ") || !strings.Contains(itemText(it), "current") {
		t.Errorf("current idle item = %+v", it)
	}
	if it := findItemByValue(d, sIdleNew.ID); len(it.Sub) != 2 || !strings.Contains(it.Sub[1], "current") {
		t.Errorf("метка current должна быть в строке 3 карточки: %+v", it)
	}
	if it := findItemByValue(d, sIdleOld.ID); strings.Contains(itemText(it), "current") {
		t.Errorf("non-current item marked current: %+v", it)
	}
	if strings.Contains(d.Title(), "project") || !strings.Contains(d.Title(), "folder") {
		t.Errorf("title = %q, want current folder", d.Title())
	}
}

// TestSessionSwitcherScopeProjectFolderFallback: область по проекту, по папке
// (вложенность/родитель/регистр) и фолбэк на все при отсутствии корней.
func TestSessionSwitcherScopeProjectFolderFallback(t *testing.T) {
	t.Run("project", func(t *testing.T) {
		a, _ := newParallelApp(t, &fakeLLM{reply: "x"})
		store := a.rt.Storage
		dirA, dirB := t.TempDir(), t.TempDir()
		if _, err := store.AddProject(storage.Project{Name: "proja", Paths: []string{dirA}}); err != nil {
			t.Fatal(err)
		}
		if _, err := store.AddProject(storage.Project{Name: "projb", Paths: []string{dirB}}); err != nil {
			t.Fatal(err)
		}
		cur := switcherSession(t, store, "cur", "")
		inA := switcherSession(t, store, "inA", "")
		inB := switcherSession(t, store, "inB", "")
		none := switcherSession(t, store, "none", "")
		for _, p := range []struct {
			s   storage.Session
			pro string
		}{{cur, "proja"}, {inA, "proja"}, {inB, "projb"}} {
			if _, err := store.SetSessionProject(p.s.ID, p.pro); err != nil {
				t.Fatal(err)
			}
		}
		// Пересечение имён проектов без учёта регистра: legacy-поле Project
		// может хранить «ProjA» при проекте «proja».
		legacy := switcherSession(t, store, "legacy-case", "")
		ls, err := store.GetSession(legacy.ID)
		if err != nil || ls == nil {
			t.Fatalf("GetSession(legacy): %v %+v", err, ls)
		}
		ls.Project = "ProjA"
		if err := store.UpdateSession(*ls); err != nil {
			t.Fatal(err)
		}
		a.current = &cur
		a.openSessionSwitcher()
		d := openSelectDialog(t, a)
		if d.Title() != "Sessions — current project" {
			t.Fatalf("title = %q", d.Title())
		}
		got := itemValues(d.items)
		if len(got) != 3 || !containsString(got, cur.ID) || !containsString(got, inA.ID) || !containsString(got, legacy.ID) {
			t.Fatalf("project scope items = %v, want cur+inA+legacy-case", got)
		}
		if containsString(got, inB.ID) || containsString(got, none.ID) {
			t.Errorf("out-of-scope sessions shown: %v", got)
		}
		_ = none
	})

	t.Run("folder nested and containing", func(t *testing.T) {
		a, _ := newParallelApp(t, &fakeLLM{reply: "x"})
		store := a.rt.Storage
		base := t.TempDir()
		root := filepath.Join(base, "root")
		sub := filepath.Join(root, "sub")
		other := filepath.Join(base, "other")
		for _, d := range []string{root, sub, other} {
			if err := os.MkdirAll(d, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		cur := switcherSession(t, store, "cur", "")
		sSub := switcherSession(t, store, "sub", "")
		sParent := switcherSession(t, store, "parent", "")
		sOther := switcherSession(t, store, "other", "")
		sNone := switcherSession(t, store, "none", "")
		if _, err := store.AddSessionWorkspace(cur.ID, root); err != nil {
			t.Fatal(err)
		}
		if _, err := store.AddSessionWorkspace(sSub.ID, sub); err != nil {
			t.Fatal(err)
		}
		if _, err := store.AddSessionWorkspace(sParent.ID, base); err != nil {
			t.Fatal(err)
		}
		if _, err := store.AddSessionWorkspace(sOther.ID, other); err != nil {
			t.Fatal(err)
		}
		// Ложный префикс: root и rootbar — соседи, не вложены.
		sibling := root + "bar"
		if err := os.MkdirAll(sibling, 0o755); err != nil {
			t.Fatal(err)
		}
		sSibling := switcherSession(t, store, "sibling", "")
		if _, err := store.AddSessionWorkspace(sSibling.ID, sibling); err != nil {
			t.Fatal(err)
		}
		a.current = &cur
		a.openSessionSwitcher()
		d := openSelectDialog(t, a)
		if d.Title() != "Sessions — current folder" {
			t.Fatalf("title = %q", d.Title())
		}
		got := itemValues(d.items)
		for _, want := range []string{cur.ID, sSub.ID, sParent.ID} {
			if !containsString(got, want) {
				t.Errorf("folder scope missing %s: %v", want, got)
			}
		}
		for _, unwanted := range []string{sOther.ID, sNone.ID, sSibling.ID} {
			if containsString(got, unwanted) {
				t.Errorf("folder scope includes %s: %v", unwanted, got)
			}
		}
	})

	t.Run("windows paths case-insensitive", func(t *testing.T) {
		if runtime.GOOS != "windows" {
			t.Skip("case-insensitive paths only on Windows")
		}
		a, _ := newParallelApp(t, &fakeLLM{reply: "x"})
		store := a.rt.Storage
		base := t.TempDir()
		root := filepath.Join(base, "RootDir")
		if err := os.MkdirAll(root, 0o755); err != nil {
			t.Fatal(err)
		}
		cur := switcherSession(t, store, "cur", "")
		sCase := switcherSession(t, store, "case", "")
		if _, err := store.AddSessionWorkspace(cur.ID, root); err != nil {
			t.Fatal(err)
		}
		if _, err := store.AddSessionWorkspace(sCase.ID, strings.ToLower(root)); err != nil {
			t.Fatal(err)
		}
		a.current = &cur
		a.openSessionSwitcher()
		d := openSelectDialog(t, a)
		got := itemValues(d.items)
		if !containsString(got, sCase.ID) {
			t.Errorf("different-case workspace path not matched: %v", got)
		}
	})

	t.Run("rt workspace fallback", func(t *testing.T) {
		a, _ := newParallelApp(t, &fakeLLM{reply: "x"})
		store := a.rt.Storage
		cur := switcherSession(t, store, "cur", "")
		inWS := switcherSession(t, store, "in-ws", "")
		outWS := switcherSession(t, store, "out-ws", "")
		if _, err := store.AddSessionWorkspace(inWS.ID, a.rt.Workspace); err != nil {
			t.Fatal(err)
		}
		if _, err := store.AddSessionWorkspace(outWS.ID, t.TempDir()); err != nil {
			t.Fatal(err)
		}
		a.current = &cur // EffectiveWorkspaces(cur) пуст → fallback rt.Workspace
		a.openSessionSwitcher()
		d := openSelectDialog(t, a)
		got := itemValues(d.items)
		// В область входят сессии с EffectiveWorkspaces, пересекающими rt.Workspace;
		// у cur связей нет, поэтому его нет в текущей области (есть во «всех»).
		if len(got) != 1 || !containsString(got, inWS.ID) || containsString(got, outWS.ID) || containsString(got, cur.ID) {
			t.Fatalf("workspace fallback items = %v, want only inWS", got)
		}
	})

	t.Run("no roots falls back to all", func(t *testing.T) {
		a, _ := newParallelApp(t, &fakeLLM{reply: "x"})
		a.rt.Workspace = ""
		store := a.rt.Storage
		cur := switcherSession(t, store, "cur", "")
		other := switcherSession(t, store, "other", "")
		a.current = &cur
		a.openSessionSwitcher()
		d := openSelectDialog(t, a)
		if d.Title() != "Sessions — current folder" {
			t.Fatalf("title = %q (mode stays folder)", d.Title())
		}
		got := itemValues(d.items)
		if len(got) != 2 || !containsString(got, cur.ID) || !containsString(got, other.ID) {
			t.Fatalf("no-roots fallback items = %v, want all", got)
		}
	})
}

// TestSessionSwitcherCtrlFScopeToggle: Ctrl+F переключает область current ↔ all,
// очищает текстовый фильтр, обновляет заголовок/подсказку, сохраняет маркеры,
// выбирает текущую сессию; Enter переключает сессию, фон продолжает работу.
func TestSessionSwitcherCtrlFScopeToggle(t *testing.T) {
	a, _ := newParallelApp(t, &fakeLLM{reply: "x"})
	store := a.rt.Storage
	dirA, dirB := t.TempDir(), t.TempDir()
	if _, err := store.AddProject(storage.Project{Name: "proja", Paths: []string{dirA}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddProject(storage.Project{Name: "projb", Paths: []string{dirB}}); err != nil {
		t.Fatal(err)
	}
	cur := switcherSession(t, store, "cur-in-a", "2026-01-01T00:00:01Z")
	inWait := switcherSession(t, store, "in-wait-a", "2026-01-01T00:00:03Z")
	inRun := switcherSession(t, store, "in-run-a", "2026-01-01T00:00:02Z")
	outWait := switcherSession(t, store, "out-wait-b", "2026-01-01T00:00:04Z")
	outIdle := switcherSession(t, store, "out-idle-b", "2026-01-01T00:00:05Z")
	for _, p := range []struct {
		s   storage.Session
		pro string
	}{{cur, "proja"}, {inWait, "proja"}, {inRun, "proja"}, {outWait, "projb"}, {outIdle, "projb"}} {
		if _, err := store.SetSessionProject(p.s.ID, p.pro); err != nil {
			t.Fatal(err)
		}
	}
	// SetSessionProject обновляет UpdatedAt — возвращаем заданные метки.
	setSessionUpdated(t, store, cur.ID, "2026-01-01T00:00:01Z")
	setSessionUpdated(t, store, inWait.ID, "2026-01-01T00:00:03Z")
	setSessionUpdated(t, store, inRun.ID, "2026-01-01T00:00:02Z")
	setSessionUpdated(t, store, outWait.ID, "2026-01-01T00:00:04Z")
	setSessionUpdated(t, store, outIdle.ID, "2026-01-01T00:00:05Z")
	a.current = &cur
	a.runs[inWait.ID] = &sessionRuntime{running: true, qAwaiting: true}
	a.runs[inRun.ID] = &sessionRuntime{running: true}
	a.runs[outWait.ID] = &sessionRuntime{running: true, qAwaiting: true}

	a.openSessionSwitcher()
	d := openSelectDialog(t, a)
	if d.Title() != "Sessions — current project" {
		t.Fatalf("initial title = %q", d.Title())
	}
	if got := itemValues(d.items); len(got) != 3 {
		t.Fatalf("project scope items = %v, want 3", got)
	}
	if it := findItemByValue(d, inWait.ID); !strings.HasPrefix(it.Label, "? ") {
		t.Errorf("waiting marker lost: %+v", it)
	}
	if it := findItemByValue(d, inRun.ID); !strings.HasPrefix(it.Label, "● ") {
		t.Errorf("running marker lost: %+v", it)
	}
	// Вводим текст в фильтр.
	a.handleKey(kRune('i'))
	if d.Filter() == "" {
		t.Fatal("filter did not receive typing")
	}

	// Ctrl+F → all: фильтр очищен, заголовок/подсказка обновлены, маркеры живы,
	// выбранной становится текущая сессия.
	a.handleKey(ctrlF())
	if d.Title() != "Sessions — all" {
		t.Fatalf("title after Ctrl+F = %q", d.Title())
	}
	if d.hint != i18n.T("en", "tui.switcher.hint") {
		t.Errorf("switcher hint after Ctrl+F = %q", d.hint)
	}
	if d.Filter() != "" {
		t.Errorf("filter not cleared by Ctrl+F: %q", d.Filter())
	}
	if len(d.items) != 5 {
		t.Fatalf("all scope items = %v, want 5", itemValues(d.items))
	}
	// Порядок: waiting (inWait 03, outWait 04? UpdatedAt desc: outWait 04, inWait 03) → running inRun → rest (outIdle 05? rest sorted UpdatedAt desc: outIdle 05, cur 01).
	wantAll := []string{outWait.ID, inWait.ID, inRun.ID, outIdle.ID, cur.ID}
	if got := itemValues(d.items); strings.Join(got, ",") != strings.Join(wantAll, ",") {
		t.Errorf("all scope order = %v, want %v", got, wantAll)
	}
	if it := findItemByValue(d, outWait.ID); !strings.HasPrefix(it.Label, "? ") {
		t.Errorf("out-wait marker lost after toggle: %+v", it)
	}
	if d.items[d.matched[d.sel]].Value != cur.ID {
		t.Errorf("selection after Ctrl+F = %q, want current %q", d.items[d.matched[d.sel]].Value, cur.ID)
	}

	// Ctrl+F → обратно project: снова только проектные, выбор на текущей.
	a.handleKey(ctrlF())
	if d.Title() != "Sessions — current project" {
		t.Fatalf("title after second Ctrl+F = %q", d.Title())
	}
	if got := itemValues(d.items); len(got) != 3 {
		t.Fatalf("project scope after toggle back = %v, want 3", got)
	}
	if d.items[d.matched[d.sel]].Value != cur.ID {
		t.Errorf("selection after toggle back = %q, want current", d.items[d.matched[d.sel]].Value)
	}

	// Возвращаемся в all и выбираем Enter сессию вне проекта; фоновые ходы живы.
	a.handleKey(ctrlF())
	pickDialogValue(t, a, outIdle.ID)
	if a.dlg != nil {
		t.Fatalf("dialog not closed after Enter: %T", a.dlg)
	}
	if a.current == nil || a.current.ID != outIdle.ID {
		t.Fatalf("current after switcher Enter = %+v, want outIdle", a.current)
	}
	if !a.isWaitingSession(inWait.ID) || !a.isRunningSession(inRun.ID) || !a.isWaitingSession(outWait.ID) {
		t.Error("background runtime states lost after switcher switch")
	}
}

// TestSessionSwitcherTypingFilter: набор текста фильтрует список, Enter
// выбирает отфильтрованную сессию; Esc закрывает.
func TestSessionSwitcherTypingFilter(t *testing.T) {
	a, _ := newParallelApp(t, &fakeLLM{reply: "x"})
	store := a.rt.Storage
	alpha := switcherSession(t, store, "alpha-one", "")
	beta := switcherSession(t, store, "beta-two", "")
	gamma := switcherSession(t, store, "gamma-three", "")
	linkToWorkspace(t, a, alpha, beta, gamma)
	a.current = &alpha

	a.handleKey(altS())
	d := openSelectDialog(t, a)
	typeKeys(d, "beta")
	if d.ItemCount() != 1 {
		t.Fatalf("filtered count = %d, want 1 (%v)", d.ItemCount(), matchedValues(d))
	}
	a.handleKey(kKind(term.KeyEnter))
	if a.current == nil || a.current.ID != beta.ID {
		t.Fatalf("current after filtered Enter = %+v, want beta", a.current)
	}
	if strings.Contains(transcriptText(a), "Using session") == false {
		t.Error("transcript switch message missing")
	}

	// Esc закрывает переключатель без смены сессии.
	a.handleKey(altS())
	openSelectDialog(t, a)
	a.handleKey(kKind(term.KeyEsc))
	if a.dlg != nil || a.current.ID != beta.ID {
		t.Errorf("Esc switcher: dlg=%T current=%+v", a.dlg, a.current)
	}
}

// TestSessionSwitcherSelectWaitingAndRunning: выбор ожидающей сессии
// восстанавливает вопрос/подсказку, выбор выполняющейся — живой runtime.
func TestSessionSwitcherSelectWaitingAndRunning(t *testing.T) {
	t.Run("waiting", func(t *testing.T) {
		llmFake := newAskLLM()
		a, sa, sb := newParallelPair(t, llmFake)
		linkToWorkspace(t, a, sa, sb)
		a.ed.SetText("go")
		a.submit()
		waitParallel(t, "A waiting", a, func() bool { return a.isWaitingSession(sa.ID) })
		a.useSession(sb.ID)
		a.handleKey(altS())
		d := openSelectDialog(t, a)
		if it := findItemByValue(d, sa.ID); !strings.HasPrefix(it.Label, "? ") {
			t.Errorf("waiting marker in switcher = %+v", it)
		}
		pickDialogValue(t, a, sa.ID)
		if a.current == nil || a.current.ID != sa.ID {
			t.Fatalf("current = %+v, want A", a.current)
		}
		if !a.qAwaiting || a.status != i18n.T("en", "tui.question.answerHint") {
			t.Fatalf("waiting state not restored: awaiting=%v status=%q", a.qAwaiting, a.status)
		}
		if got := transcriptText(a); !strings.Contains(got, "? Agent asks: Q: go") {
			t.Errorf("question block missing:\n%s", got)
		}
		a.ed.SetText("ans")
		a.submit()
		waitParallel(t, "finished", a, func() bool { return !a.running })
	})

	t.Run("running live runtime", func(t *testing.T) {
		llmFake := newGateLLM(1)
		a, sa, sb := newParallelPair(t, llmFake)
		linkToWorkspace(t, a, sa, sb)
		a.ed.SetText("go")
		a.submit()
		waitStartedCall(t, a, llmFake, 1)
		a.useSession(sb.ID)
		a.handleSessionEvent(sessionEvent{sid: sa.ID, ev: agentDelta("live-stream")})
		a.handleKey(altS())
		d := openSelectDialog(t, a)
		if it := findItemByValue(d, sa.ID); !strings.HasPrefix(it.Label, "● ") || !strings.Contains(itemText(it), "running") {
			t.Errorf("running marker in switcher = %+v", it)
		}
		pickDialogValue(t, a, sa.ID)
		if a.current == nil || a.current.ID != sa.ID || !a.running {
			t.Fatalf("running session not attached: current=%+v running=%v", a.current, a.running)
		}
		if !blocksContain(a.blocks, "live-stream") {
			t.Errorf("live runtime blocks missing: %+v", a.blocks)
		}
		close(llmFake.gates[0])
		waitParallel(t, "finished", a, func() bool { return !a.running })
	})
}

// TestSelectDialogCtrlFSearchMode: Ctrl+F в обычном selectDialog очищает фильтр,
// включает подсказку поиска, печать фильтрует, Ctrl+U очищает, Enter/Esc работают.
func TestSelectDialogCtrlFSearchMode(t *testing.T) {
	d := newSelectDialog("Pick", selectItems(5), nil, "en")
	if d.hint != i18n.T("en", "tui.dlg.hint.select") {
		t.Fatalf("initial hint = %q", d.hint)
	}
	// Набираем фильтр, затем Ctrl+F очищает его и включает поиск.
	typeKeys(d, "2")
	if d.Filter() != "2" || d.ItemCount() != 1 {
		t.Fatalf("before Ctrl+F: filter=%q count=%d", d.Filter(), d.ItemCount())
	}
	d.HandleKey(ctrlF())
	if d.Filter() != "" || d.ItemCount() != 5 {
		t.Errorf("Ctrl+F did not clear filter: filter=%q count=%d", d.Filter(), d.ItemCount())
	}
	if d.hint != i18n.T("en", "tui.dlg.hint.search") {
		t.Errorf("search hint after Ctrl+F = %q", d.hint)
	}
	// Печать фильтрует в режиме поиска.
	typeKeys(d, "3")
	if d.ItemCount() != 1 || d.Filter() != "3" {
		t.Fatalf("search typing: filter=%q count=%d", d.Filter(), d.ItemCount())
	}
	// Ctrl+U очищает фильтр.
	d.HandleKey(kKind(term.KeyCtrlU))
	if d.Filter() != "" || d.ItemCount() != 5 {
		t.Errorf("Ctrl+U in search: filter=%q count=%d", d.Filter(), d.ItemCount())
	}
	// Enter выбирает.
	res := d.HandleKey(kKind(term.KeyEnter))
	if !res.Closed || !res.Accepted || res.Value == "" {
		t.Errorf("Enter result = %+v", res)
	}
	// Esc закрывает без выбора.
	d2 := newSelectDialog("Pick", selectItems(3), nil, "en")
	d2.HandleKey(ctrlF())
	esc := d2.HandleKey(kKind(term.KeyEsc))
	if !esc.Closed || esc.Accepted {
		t.Errorf("Esc result = %+v", esc)
	}
}

// TestCtrlFInAppSelectDialogs: Ctrl+F работает в обычных select-диалогах
// приложения (напр. /agent): фильтр, поиск, выбор.
func TestCtrlFInAppSelectDialogs(t *testing.T) {
	a, _ := newMenuApp(t)
	s, err := a.rt.Storage.CreateSession("s", a.rt.Primary, "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &s
	a.runCommand(Command{Name: "agent"})
	d := openSelectDialog(t, a)
	a.handleKey(kRune('t')) // фильтр "t" (например, Test/Agent?)
	if d.Filter() == "" {
		t.Fatal("typing did not filter")
	}
	a.handleKey(term.Key{Kind: term.KeyRune, Rune: 'f', Ctrl: true})
	if d.Filter() != "" || d.hint != i18n.T("en", "tui.dlg.hint.search") {
		t.Fatalf("Ctrl+F in agent dialog: filter=%q hint=%q", d.Filter(), d.hint)
	}
	a.handleKey(kRune('b'))
	a.handleKey(kRune('u'))
	a.handleKey(kRune('i'))
	if d.ItemCount() == 0 {
		t.Fatalf("filter build gave no items")
	}
	a.handleKey(kKind(term.KeyEnter))
	if a.current == nil || a.current.Role != "build" {
		t.Fatalf("agent after Ctrl+F search Enter: %+v", a.current)
	}
}

// TestSessionsPickerOrderingAndSuggestions: /sessions пикер и подсказки id
// используют ту же сортировку waiting → running → UpdatedAt desc и маркеры.
func TestSessionsPickerOrderingAndSuggestions(t *testing.T) {
	a, _ := newParallelApp(t, &fakeLLM{reply: "x"})
	store := a.rt.Storage
	sWait := switcherSession(t, store, "wait", "2026-01-01T00:00:01Z")
	sRun := switcherSession(t, store, "run", "2026-01-01T00:00:02Z")
	sNew := switcherSession(t, store, "new", "2026-01-01T00:00:05Z")
	sOld := switcherSession(t, store, "old", "2026-01-01T00:00:03Z")
	linkToWorkspace(t, a, sWait, sRun, sNew, sOld)
	setSessionUpdated(t, store, sWait.ID, "2026-01-01T00:00:01Z")
	setSessionUpdated(t, store, sRun.ID, "2026-01-01T00:00:02Z")
	setSessionUpdated(t, store, sNew.ID, "2026-01-01T00:00:05Z")
	setSessionUpdated(t, store, sOld.ID, "2026-01-01T00:00:03Z")
	a.current = &sOld
	a.runs[sWait.ID] = &sessionRuntime{running: true, qAwaiting: true}
	a.runs[sRun.ID] = &sessionRuntime{running: true}

	a.runCommand(Command{Name: "sessions"})
	d := openSelectDialog(t, a)
	if d.items[0].Value != newSessionPickerValue {
		t.Fatalf("first row = %+v, want New session", d.items[0])
	}
	want := []string{newSessionPickerValue, sWait.ID, sRun.ID, sNew.ID, sOld.ID}
	if got := itemValues(d.items); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("picker order = %v, want %v", got, want)
	}
	if it := findItemByValue(d, sWait.ID); !strings.HasPrefix(it.Label, "? ") || !strings.Contains(itemText(it), "waiting for answer") {
		t.Errorf("waiting picker item = %+v", it)
	}
	if it := findItemByValue(d, sRun.ID); !strings.HasPrefix(it.Label, "● ") || !strings.Contains(itemText(it), "running") {
		t.Errorf("running picker item = %+v", it)
	}
	a.handleKey(kKind(term.KeyEsc))

	sug := a.argCandidates("sessions", "x")
	if len(sug) != 4 {
		t.Fatalf("suggestions = %+v, want 4", sug)
	}
	wantSug := []string{sWait.ID, sRun.ID, sNew.ID, sOld.ID}
	for i, w := range wantSug {
		if sug[i].Value != w {
			t.Errorf("suggestion[%d] = %q, want %q", i, sug[i].Value, w)
		}
	}
	if !strings.HasPrefix(sug[0].Label, "? ") || !strings.HasPrefix(sug[1].Label, "● ") {
		t.Errorf("suggestion markers = %+v", sug[:2])
	}
}

// TestSwitcherHelpAndRussian: /help и подсказка содержат Alt+S (EN/RU), RU
// заголовок/подсказка/пометка текущей сессии.
func TestSwitcherHelpAndRussian(t *testing.T) {
	if h := i18n.T("en", "tui.help.keys"); !strings.Contains(h, "Alt+S — session switcher") {
		t.Errorf("EN help.keys missing Alt+S: %q", h)
	}
	if h := i18n.T("ru", "tui.help.keys"); !strings.Contains(h, "Alt+S — переключатель сессий") {
		t.Errorf("RU help.keys missing Alt+S: %q", h)
	}
	if h := i18n.T("en", "tui.fs.hint"); !strings.Contains(h, "Alt+S session switcher") {
		t.Errorf("EN fs.hint missing Alt+S: %q", h)
	}
	if h := i18n.T("ru", "tui.fs.hint"); !strings.Contains(h, "Alt+S — переключатель сессий") {
		t.Errorf("RU fs.hint missing Alt+S: %q", h)
	}
	if h := i18n.T("en", "tui.fs.hintRunning"); !strings.Contains(h, "Alt+S session switcher") {
		t.Errorf("EN fs.hintRunning missing Alt+S: %q", h)
	}
	if h := i18n.T("ru", "tui.fs.hintRunning"); !strings.Contains(h, "Alt+S — переключатель сессий") {
		t.Errorf("RU fs.hintRunning missing Alt+S: %q", h)
	}
	if h := i18n.T("en", "tui.help.keys"); !strings.Contains(h, "Ctrl+F — search/filter in dialogs") {
		t.Errorf("EN help.keys missing Ctrl+F search: %q", h)
	}
	if h := i18n.T("ru", "tui.help.keys"); !strings.Contains(h, "Ctrl+F — поиск/фильтр в диалогах") {
		t.Errorf("RU help.keys missing Ctrl+F search: %q", h)
	}
	if w := StringWidth(i18n.T("ru", "tui.switcher.hint")); w > 67 {
		t.Errorf("RU switcher hint too wide: %d cols > 67: %q", w, i18n.T("ru", "tui.switcher.hint"))
	}

	// EN switcher hint полностью виден в нижней рамке диалога шириной 72.
	aEN, _ := newParallelApp(t, &fakeLLM{reply: "x"})
	curEN := switcherSession(t, aEN.rt.Storage, "en-cur", "")
	linkToWorkspace(t, aEN, curEN)
	aEN.current = &curEN
	aEN.openSessionSwitcher()
	dEN := openSelectDialog(t, aEN)
	linesEN := dEN.Render(72)
	bottomEN := stripSGR(linesEN[len(linesEN)-1])
	if !strings.Contains(bottomEN, "Esc — close") || !strings.Contains(bottomEN, "Ctrl+F") {
		t.Errorf("EN switcher bottom border truncated: %q", bottomEN)
	}
	aEN.handleKey(kKind(term.KeyEsc))

	a, _ := newParallelApp(t, &fakeLLM{reply: "x"})
	a.lang = "ru"
	a.tr = func(key string, args ...any) string { return i18n.T("ru", key, args...) }
	store := a.rt.Storage
	dir := t.TempDir()
	if _, err := store.AddProject(storage.Project{Name: "proj", Paths: []string{dir}}); err != nil {
		t.Fatal(err)
	}
	cur := switcherSession(t, store, "текущая-сессия", "2026-01-01T00:00:01Z")
	if _, err := store.SetSessionProject(cur.ID, "proj"); err != nil {
		t.Fatal(err)
	}
	a.current = &cur
	a.openSessionSwitcher()
	d := openSelectDialog(t, a)
	if d.Title() != "Сессии — текущий проект" {
		t.Errorf("RU switcher title = %q", d.Title())
	}
	if d.hint != i18n.T("ru", "tui.switcher.hint") || !strings.Contains(d.hint, "Ctrl+F — область") {
		t.Errorf("RU switcher hint = %q", d.hint)
	}
	if it := findItemByValue(d, cur.ID); !strings.Contains(itemText(it), "текущая") {
		t.Errorf("RU current marker missing: %+v", it)
	}
	linesRU := d.Render(72)
	bottomRU := stripSGR(linesRU[len(linesRU)-1])
	if !strings.Contains(bottomRU, "Esc — закрыть") || !strings.Contains(bottomRU, "Ctrl+F") {
		t.Errorf("RU switcher bottom border truncated: %q", bottomRU)
	}
	a.handleKey(ctrlF())
	if d.Title() != "Сессии — все" {
		t.Errorf("RU all title = %q", d.Title())
	}
}

// TestSessionSwitcherCtrlFFallbackFirstItem: если текущей сессии нет в новой
// области после Ctrl+F, выбирается первый элемент списка.
func TestSessionSwitcherCtrlFFallbackFirstItem(t *testing.T) {
	a, _ := newParallelApp(t, &fakeLLM{reply: "x"})
	store := a.rt.Storage
	cur := switcherSession(t, store, "cur-without-workspace", "")
	inWS := switcherSession(t, store, "in-ws", "")
	if _, err := store.AddSessionWorkspace(inWS.ID, a.rt.Workspace); err != nil {
		t.Fatal(err)
	}
	a.current = &cur
	a.openSessionSwitcher()
	d := openSelectDialog(t, a)
	if d.Title() != "Sessions — current folder" {
		t.Fatalf("title = %q", d.Title())
	}
	if got := itemValues(d.items); len(got) != 1 || got[0] != inWS.ID {
		t.Fatalf("current folder items = %v, want only inWS", got)
	}
	// Ctrl+F → all: текущая сессия появляется и выбирается.
	a.handleKey(ctrlF())
	if d.Title() != "Sessions — all" {
		t.Fatalf("all title = %q", d.Title())
	}
	if len(d.items) != 2 || d.items[d.matched[d.sel]].Value != cur.ID {
		t.Fatalf("all scope selection = %q (items %v), want current", d.items[d.matched[d.sel]].Value, itemValues(d.items))
	}
	// Ctrl+F обратно в folder: текущей в области нет → выбор падает на первый.
	a.handleKey(ctrlF())
	if len(d.items) != 1 || d.items[0].Value != inWS.ID {
		t.Fatalf("folder items = %v, want only inWS", itemValues(d.items))
	}
	if got := d.items[d.matched[d.sel]].Value; got != inWS.ID {
		t.Errorf("fallback selection = %q, want first item %q", got, inWS.ID)
	}
}

func agentDelta(text string) agent.AgentEvent {
	return agent.AgentEvent{Type: agent.EventAssistantDelta, Role: agent.RoleOrchestrator, Text: text}
}

// TestSessionsSwitcherCardsCurrentMarker: переключатель Alt+S показывает те же
// 3-строчные карточки сессий, а метка «current» попадает в строку 3 карточки.
func TestSessionsSwitcherCardsCurrentMarker(t *testing.T) {
	a, _ := newParallelApp(t, &fakeLLM{reply: "x"})
	store := a.rt.Storage
	cur := switcherSession(t, store, "cur-session", "")
	other := switcherSession(t, store, "other-session", "")
	linkToWorkspace(t, a, cur, other)
	a.current = &cur
	a.openSessionSwitcher()
	d := openSelectDialog(t, a)
	it := findItemByValue(d, cur.ID)
	if len(it.Sub) != 2 {
		t.Fatalf("карточка текущей сессии: %+v", it)
	}
	if !strings.Contains(it.Label, "cur-session · ") || it.Desc != "" {
		t.Errorf("Label/Desc карточки = %q / %q", it.Label, it.Desc)
	}
	if !strings.HasPrefix(it.Sub[1], "id: "+cur.ID+" · ") || !strings.Contains(it.Sub[1], "current") {
		t.Errorf("Sub[1] текущей сессии = %q, want id/role/current", it.Sub[1])
	}
	if o := findItemByValue(d, other.ID); strings.Contains(itemText(o), "current") {
		t.Errorf("не текущая сессия помечена current: %+v", o)
	}
}
