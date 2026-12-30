package tui

import (
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/storage"
	"ares/internal/term"
)

func projectPathList(t *testing.T, a *fsApp, name string) []string {
	t.Helper()
	p, err := a.rt.Storage.GetProject(name)
	if err != nil || p == nil {
		t.Fatalf("GetProject(%q) = %+v, %v", name, p, err)
	}
	return p.Paths
}

func TestSettingsProjectDirectoriesAddRemoveChange(t *testing.T) {
	a, _ := newMenuApp(t)
	store := a.rt.Storage
	p1, p2, p3 := cleanAbsPath(t, t.TempDir()), cleanAbsPath(t, t.TempDir()), cleanAbsPath(t, t.TempDir())
	if _, err := store.AddProject(storage.Project{Name: "alpha", Paths: []string{p1}}); err != nil {
		t.Fatal(err)
	}
	stored, err := store.GetProject("alpha")
	if err != nil || stored == nil || len(stored.Paths) != 1 {
		t.Fatalf("project = %+v, %v", stored, err)
	}
	storedP1 := stored.Paths[0]

	a.runCommand(Command{Name: "settings"})
	pickValue(t, a, "projects")
	pickValue(t, a, "open:alpha")
	pickValue(t, a, "paths")
	d := openSelectDialog(t, a)
	if d.Title() != "Paths: alpha" {
		t.Fatalf("paths editor title = %q", d.Title())
	}
	if it := selectItemByValue(t, a, "edit:"+storedP1); it.Label != storedP1 {
		t.Errorf("dir row = %+v", it)
	}
	for _, v := range []string{"add", "remove", "change", "back"} {
		_ = selectItemByValue(t, a, v)
	}

	// Add: файловый браузер → ручной ввод → статус и переоткрытие редактора.
	pickValue(t, a, "add")
	if d := openSelectDialog(t, a); d.Title() != "Select folder" {
		t.Fatalf("picker title = %q", d.Title())
	}
	pickFolderManual(t, a, p2)
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Path added: "+p2 {
		t.Errorf("path added block = %v %q", kind, text)
	}
	if got := projectPathList(t, a, "alpha"); len(got) != 2 || got[0] != storedP1 || got[1] != p2 {
		t.Fatalf("paths after add = %v", got)
	}
	if d := openSelectDialog(t, a); d.Title() != "Paths: alpha" {
		t.Fatalf("после add ожидался редактор, получено %q", d.Title())
	}

	// Дедуп: добавление того же каталога просто переоткрывает редактор.
	before := len(a.blocks)
	pickValue(t, a, "add")
	pickFolderManual(t, a, p2)
	if got := projectPathList(t, a, "alpha"); len(got) != 2 {
		t.Fatalf("дубль добавлен: %v", got)
	}
	if len(a.blocks) != before {
		t.Errorf("при дубликате добавлен блок: %d → %d", before, len(a.blocks))
	}
	if d := openSelectDialog(t, a); d.Title() != "Paths: alpha" {
		t.Fatalf("после дубликата ожидался редактор, получено %q", d.Title())
	}

	// Remove: выбор из списка → удаление.
	pickValue(t, a, "remove")
	if d := openSelectDialog(t, a); d.Title() != "Remove directory: alpha" {
		t.Fatalf("remove title = %q", d.Title())
	}
	_ = selectItemByValue(t, a, "target:"+storedP1)
	_ = selectItemByValue(t, a, "target:"+p2)
	_ = selectItemByValue(t, a, "back")
	pickValue(t, a, "target:"+p2)
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Path removed: "+p2 {
		t.Errorf("path removed block = %v %q", kind, text)
	}
	if got := projectPathList(t, a, "alpha"); len(got) != 1 || got[0] != storedP1 {
		t.Fatalf("paths after remove = %v", got)
	}
	if d := openSelectDialog(t, a); d.Title() != "Paths: alpha" {
		t.Fatalf("после remove ожидался редактор, получено %q", d.Title())
	}

	// Change: выбор существующей директории → браузер → замена.
	pickValue(t, a, "change")
	if d := openSelectDialog(t, a); d.Title() != "Change directory: alpha" {
		t.Fatalf("change title = %q", d.Title())
	}
	pickValue(t, a, "target:"+storedP1)
	if got := pickerBody(a); !strings.Contains(got, storedP1) {
		t.Errorf("пикер должен стартовать с %q: %q", storedP1, got)
	}
	pickFolderManual(t, a, p3)
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Path changed: "+storedP1+" → "+p3 {
		t.Errorf("path changed block = %v %q", kind, text)
	}
	if got := projectPathList(t, a, "alpha"); len(got) != 1 || got[0] != p3 {
		t.Fatalf("paths after change = %v", got)
	}
	if d := openSelectDialog(t, a); d.Title() != "Paths: alpha" {
		t.Fatalf("после change ожидался редактор, получено %q", d.Title())
	}

	// Строка списка (edit:<path>) → браузер → замена.
	pickValue(t, a, "edit:"+p3)
	pickFolderManual(t, a, p1)
	if got := projectPathList(t, a, "alpha"); len(got) != 1 || got[0] != p1 {
		t.Fatalf("paths after row edit = %v", got)
	}

	// Отмена в браузере возвращает в редактор без изменений.
	pickValue(t, a, "add")
	openSelectDialog(t, a)
	a.handleKey(kKind(term.KeyEsc))
	if d := openSelectDialog(t, a); d.Title() != "Paths: alpha" {
		t.Fatalf("после отмены ожидался редактор, получено %q", d.Title())
	}
	if got := projectPathList(t, a, "alpha"); len(got) != 1 || got[0] != p1 {
		t.Fatalf("paths after cancel = %v", got)
	}

	pickValue(t, a, "back")
	if d := openSelectDialog(t, a); d.Title() != "Project: alpha" {
		t.Fatalf("Back из редактора: ожидались actions, получено %q", d.Title())
	}
}

func TestProjectLastDirectoryRemovalRequiresWorkspace(t *testing.T) {
	a, _ := newMenuApp(t)
	store := a.rt.Storage
	p1, p2, p3 := cleanAbsPath(t, t.TempDir()), cleanAbsPath(t, t.TempDir()), cleanAbsPath(t, t.TempDir())
	wsDir := cleanAbsPath(t, t.TempDir())
	if _, err := store.AddProject(storage.Project{Name: "solo", Paths: []string{p1}}); err != nil {
		t.Fatal(err)
	}
	stored, err := store.GetProject("solo")
	if err != nil || stored == nil || len(stored.Paths) != 1 {
		t.Fatalf("project = %+v, %v", stored, err)
	}
	storedP1 := stored.Paths[0]

	a.runCommand(Command{Name: "settings"})
	pickValue(t, a, "projects")
	pickValue(t, a, "open:solo")
	pickValue(t, a, "paths")
	pickValue(t, a, "remove")
	pickValue(t, a, "target:"+storedP1)
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "cannot remove the last directory") || !strings.Contains(text, "no workspaces") {
		t.Errorf("last dir error = %v %q", kind, text)
	}
	if got := projectPathList(t, a, "solo"); len(got) != 1 || got[0] != storedP1 {
		t.Fatalf("paths after rejected remove = %v", got)
	}
	if d := openSelectDialog(t, a); d.Title() != "Paths: solo" {
		t.Fatalf("после ошибки ожидался редактор, получено %q", d.Title())
	}

	// Привязать workspace — теперь последнюю директорию убрать можно.
	if _, err := store.AddWorkspace(storage.Workspace{Name: "ws1", Path: wsDir}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetProjectWorkspaces("solo", []string{"ws1"}); err != nil {
		t.Fatal(err)
	}
	pickValue(t, a, "remove")
	pickValue(t, a, "target:"+storedP1)
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Path removed: "+storedP1 {
		t.Errorf("path removed block = %v %q", kind, text)
	}
	proj, err := store.GetProject("solo")
	if err != nil || proj == nil || len(proj.Paths) != 0 || len(proj.Workspaces) != 1 || proj.Workspaces[0] != "ws1" {
		t.Fatalf("project after removal = %+v, %v", proj, err)
	}
	// Редактор без директорий: только «＋ Добавить директорию…» и «Назад».
	d := openSelectDialog(t, a)
	if d.Title() != "Paths: solo" {
		t.Fatalf("editor title = %q", d.Title())
	}
	for _, unwanted := range []string{"remove", "change", "edit:" + storedP1} {
		if hasSelectValue(a, unwanted) {
			t.Errorf("неожиданный пункт %q: %v", unwanted, dialogValues(t, a))
		}
	}
	for _, want := range []string{"add", "back"} {
		if !hasSelectValue(a, want) {
			t.Errorf("нет пункта %q: %v", want, dialogValues(t, a))
		}
	}

	// Проект с пустыми Paths + workspace: add → ручной ввод → Paths == [p2].
	pickValue(t, a, "add")
	pickFolderManual(t, a, p2)
	if got := projectPathList(t, a, "solo"); len(got) != 1 || got[0] != p2 {
		t.Fatalf("paths after add = %v", got)
	}
	if d := openSelectDialog(t, a); d.Title() != "Paths: solo" {
		t.Fatalf("после add ожидался редактор, получено %q", d.Title())
	}

	// Прямая смена путей через storage: редактор показывает новую директорию.
	if _, err := store.SetProjectPaths("solo", []string{p3}); err != nil {
		t.Fatal(err)
	}
	pickValue(t, a, "back")
	pickValue(t, a, "paths")
	if d := openSelectDialog(t, a); d.Title() != "Paths: solo" {
		t.Fatalf("повторный вход: title = %q", d.Title())
	}
	if !hasSelectValue(a, "edit:"+p3) {
		t.Errorf("нет строки edit:p3: %v", dialogValues(t, a))
	}
	if it := selectItemByValue(t, a, "edit:"+p3); it.Label != filepath.Clean(p3) {
		t.Errorf("строка директории = %+v", it)
	}
	a.handleKey(kKind(term.KeyEsc))
}
