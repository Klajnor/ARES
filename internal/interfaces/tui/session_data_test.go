package tui

import (
	"strings"
	"testing"

	"ares/internal/i18n"
	"ares/internal/storage"
	"ares/internal/term"
)

// TestSessionsPickerCtrlEDataMenu: Ctrl+E в /sessions открывает меню «Данные
// сессии» (переименовать, проекты, воркспейсы, назад); изменения идут через
// storage, список/заголовок обновляются, разрешено и для выполняющейся сессии.
func TestSessionsPickerCtrlEDataMenu(t *testing.T) {
	a, _ := newSessionFSApp(t, true)
	store := a.rt.Storage
	dirs := []string{t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()}
	if _, err := store.AddProject(storage.Project{Name: "proj1", Paths: []string{dirs[0]}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddProject(storage.Project{Name: "proj2", Paths: []string{dirs[1]}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkspace(storage.Workspace{Name: "ws1", Path: dirs[2]}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkspace(storage.Workspace{Name: "ws2", Path: dirs[3]}); err != nil {
		t.Fatal(err)
	}
	sess, err := store.CreateSession("sess", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionProject(sess.ID, "proj1"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddSessionWorkspaceName(sess.ID, "ws1"); err != nil {
		t.Fatal(err)
	}
	cur := sess
	a.current = &cur

	// selectSession — открыть /sessions и выделить карточку сессии.
	selectSession := func() *selectDialog {
		t.Helper()
		a.runCommand(Command{Name: "sessions"})
		d := openSelectDialog(t, a)
		idx := -1
		for i, mi := range d.matched {
			if d.items[mi].Value == sess.ID {
				idx = i
				break
			}
		}
		if idx < 0 {
			t.Fatalf("сессии %s нет в пикере", sess.ID)
		}
		for i := 0; i < idx; i++ {
			a.handleKey(kKind(term.KeyDown))
		}
		return d
	}
	openDataMenu := func() *selectDialog {
		t.Helper()
		selectSession()
		a.handleKey(ctrlEKey())
		return openSelectDialog(t, a)
	}

	// Ctrl+E на строке «＋ New session…» ничего не открывает.
	a.runCommand(Command{Name: "sessions"})
	picker := openSelectDialog(t, a)
	if picker.SelectedIndex() != 0 {
		t.Fatalf("по умолчанию выбрана не первая строка: %d", picker.SelectedIndex())
	}
	a.handleKey(ctrlEKey())
	if openSelectDialog(t, a) != picker {
		t.Error("Ctrl+E на «New session» не должен открывать меню данных")
	}
	a.handleKey(kKind(term.KeyEsc))

	// Меню данных.
	dm := openDataMenu()
	if want := "Session data: sess (" + sess.ID + ")"; dm.Title() != want {
		t.Fatalf("заголовок меню данных = %q, want %q", dm.Title(), want)
	}
	for i, want := range []string{"Rename…", "Projects…", "Workspaces…", "Back"} {
		if dm.items[i].Label != want {
			t.Errorf("data menu[%d] = %q, want %q", i, dm.items[i].Label, want)
		}
	}

	// Rename: Esc возвращает в меню данных, ввод меняет название.
	pickValue(t, a, "rename")
	in := openInputDialog(t, a)
	if in.Title() != "Rename session" || in.Value() != "sess" {
		t.Fatalf("input rename: title=%q value=%q", in.Title(), in.Value())
	}
	a.handleKey(kKind(term.KeyEsc))
	if got := openSelectDialog(t, a); got.Title() != "Session data: sess ("+sess.ID+")" {
		t.Fatalf("Esc в rename не вернул в меню данных: %q", got.Title())
	}
	pickValue(t, a, "rename")
	in = openInputDialog(t, a)
	a.handleKey(kKind(term.KeyCtrlU))
	typeKeys(in, "renamed title")
	a.handleKey(kKind(term.KeyEnter))
	stored, err := store.GetSession(sess.ID)
	if err != nil || stored == nil || stored.Title != "renamed title" {
		t.Fatalf("сессия не переименована: %+v err=%v", stored, err)
	}
	if a.current == nil || a.current.Title != "renamed title" {
		t.Errorf("a.current.Title = %+v", a.current)
	}
	if !strings.Contains(a.status, i18n.T("en", "tui.name.renamed", "renamed title")) {
		t.Errorf("статус = %q", a.status)
	}
	p := openSelectDialog(t, a)
	if p.Title() != "Sessions" {
		t.Fatalf("после rename не открыт пикер: %q", p.Title())
	}
	if it := selectItemByValue(t, a, sess.ID); !strings.Contains(it.Label, "renamed title") {
		t.Errorf("в пикере старое название: %+v", it)
	}

	// Projects: переключаемый список с маркерами [x]/[ ].
	openDataMenu()
	pickValue(t, a, "projects")
	pd := openSelectDialog(t, a)
	if want := "Session projects: renamed title"; pd.Title() != want {
		t.Fatalf("заголовок проектов = %q, want %q", pd.Title(), want)
	}
	if it := selectItemByValue(t, a, "toggle:proj1"); it.Label != "[x] proj1" {
		t.Errorf("proj1 label = %q, want [x] proj1", it.Label)
	}
	if it := selectItemByValue(t, a, "toggle:proj2"); it.Label != "[ ] proj2" {
		t.Errorf("proj2 label = %q, want [ ] proj2", it.Label)
	}
	pickValue(t, a, "toggle:proj2")
	stored, _ = store.GetSession(sess.ID)
	if stored == nil || strings.Join(stored.Projects, ",") != "proj1,proj2" {
		t.Fatalf("projects после toggle proj2 = %+v", stored)
	}
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Session projects: proj1, proj2" {
		t.Errorf("статус = %v %q", kind, text)
	}
	if got := openSelectDialog(t, a).Title(); got != "Session projects: renamed title" {
		t.Errorf("список проектов не переоткрыт: %q", got)
	}
	pickValue(t, a, "toggle:proj1")
	stored, _ = store.GetSession(sess.ID)
	if stored == nil || strings.Join(stored.Projects, ",") != "proj2" {
		t.Fatalf("projects после toggle proj1 = %+v", stored)
	}
	pickValue(t, a, "back")
	if got := openSelectDialog(t, a).Title(); got != "Session data: renamed title ("+sess.ID+")" {
		t.Errorf("back из проектов не вернул в меню данных: %q", got)
	}

	// Workspaces: переключаемый список именованных воркспейсов.
	pickValue(t, a, "workspaces")
	wd := openSelectDialog(t, a)
	if want := "Session workspaces: renamed title"; wd.Title() != want {
		t.Fatalf("заголовок воркспейсов = %q, want %q", wd.Title(), want)
	}
	if it := selectItemByValue(t, a, "toggle:ws1"); it.Label != "[x] ws1" {
		t.Errorf("ws1 label = %q, want [x] ws1", it.Label)
	}
	if it := selectItemByValue(t, a, "toggle:ws2"); it.Label != "[ ] ws2" {
		t.Errorf("ws2 label = %q, want [ ] ws2", it.Label)
	}
	pickValue(t, a, "toggle:ws2")
	stored, _ = store.GetSession(sess.ID)
	if stored == nil || strings.Join(stored.WorkspaceNames, ",") != "ws1,ws2" {
		t.Fatalf("workspaces после toggle ws2 = %+v", stored)
	}
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Workspace linked: ws2" {
		t.Errorf("статус = %v %q", kind, text)
	}
	pickValue(t, a, "toggle:ws1")
	stored, _ = store.GetSession(sess.ID)
	if stored == nil || strings.Join(stored.WorkspaceNames, ",") != "ws2" {
		t.Fatalf("workspaces после toggle ws1 = %+v", stored)
	}
	pickValue(t, a, "back")
	if got := openSelectDialog(t, a).Title(); got != "Session data: renamed title ("+sess.ID+")" {
		t.Errorf("back из воркспейсов не вернул в меню данных: %q", got)
	}
	pickValue(t, a, "back")
	if got := openSelectDialog(t, a).Title(); got != "Sessions" {
		t.Errorf("back из меню данных не вернул в пикер: %q", got)
	}

	// Выполняющаяся сессия: маркер «● », меню открывается, rename работает.
	a.current = nil
	a.runs[sess.ID] = &sessionRuntime{running: true}
	a.runCommand(Command{Name: "sessions"})
	if it := selectItemByValue(t, a, sess.ID); !strings.HasPrefix(it.Label, "● ") {
		t.Errorf("running-сессия без маркера: %+v", it)
	}
	openDataMenu()
	pickValue(t, a, "rename")
	in = openInputDialog(t, a)
	a.handleKey(kKind(term.KeyCtrlU))
	typeKeys(in, "running renamed")
	a.handleKey(kKind(term.KeyEnter))
	stored, _ = store.GetSession(sess.ID)
	if stored == nil || stored.Title != "running renamed" {
		t.Fatalf("rename выполняющейся сессии = %+v", stored)
	}
}
