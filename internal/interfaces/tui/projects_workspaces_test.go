package tui

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"ares/internal/agent"
	"ares/internal/storage"
	"ares/internal/term"
)

// replaceManageInput очищает input-диалог и вводит новое значение.
func replaceManageInput(t *testing.T, a *fsApp, value string) {
	t.Helper()
	in := openInputDialog(t, a)
	a.handleKey(kKind(term.KeyCtrlU))
	if value != "" {
		typeKeys(in, value)
	}
	a.handleKey(kKind(term.KeyEnter))
}

// TestSettingsProjectsManager: /settings → Projects: добавление (имя, пути
// через ';', описание), правка описания, путей, переименование, архив и
// восстановление; счётчики в меню настроек и возврат Back/Esc.
func TestSettingsProjectsManager(t *testing.T) {
	a, _ := newMenuApp(t)
	store := a.rt.Storage
	p1, p2, p3 := t.TempDir(), t.TempDir(), t.TempDir()

	a.runCommand(Command{Name: "settings"})
	item := selectItemByValue(t, a, "projects")
	if item.Label != "Projects" || item.Desc != "0 active, 0 archived" {
		t.Errorf("settings projects item = %+v", item)
	}
	pickValue(t, a, "projects")
	if d := openSelectDialog(t, a); d.Title() != "Projects" {
		t.Fatalf("manager title = %q", d.Title())
	}
	// Esc из менеджера возвращает в /settings.
	a.handleKey(kKind(term.KeyEsc))
	if d := openSelectDialog(t, a); d.Title() != "Settings" {
		t.Fatalf("Esc из Projects: ожидались Settings, получено %q", d.Title())
	}

	// Добавление: имя → директории (файловый браузер / ручной ввод) → описание.
	pickValue(t, a, "projects")
	pickValue(t, a, "add")
	if d := openInputDialog(t, a); d.Title() != "New project" {
		t.Errorf("add name title = %q", d.Title())
	}
	replaceManageInput(t, a, "alpha")
	if d := openSelectDialog(t, a); d.Title() != "Project paths" || len(d.bodyLines) == 0 {
		t.Fatalf("add paths select = %q body=%v", d.Title(), d.bodyLines)
	}
	pickValue(t, a, "add")
	if d := openSelectDialog(t, a); d.Title() != "Select folder" {
		t.Fatalf("picker title = %q", d.Title())
	}
	pickFolderManual(t, a, p1)
	if !hasSelectValue(a, "rm:"+cleanAbsPath(t, p1)) {
		t.Errorf("после add нет rm:p1: %v", dialogValues(t, a))
	}
	pickValue(t, a, "add")
	pickFolderManual(t, a, p2)
	if d := openSelectDialog(t, a); d.Title() != "Project paths" {
		t.Errorf("add paths title после второго add = %q", d.Title())
	}
	pickValue(t, a, "done")
	// Workspace'ов нет → шаг выбора workspace пропущен → описание.
	if d := openInputDialog(t, a); d.Title() != "Project description" {
		t.Errorf("add desc title = %q", d.Title())
	}
	replaceManageInput(t, a, "Desc one")
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Project added: alpha" {
		t.Errorf("project added block = %v %q", kind, text)
	}
	proj, err := store.GetProject("alpha")
	if err != nil || proj == nil || proj.Description != "Desc one" || len(proj.Paths) != 2 {
		t.Fatalf("project after add = %+v, %v", proj, err)
	}
	sp1, sp2 := proj.Paths[0], proj.Paths[1]
	if d := openSelectDialog(t, a); d.Title() != "Projects" {
		t.Fatalf("после add ожидался менеджер, получено %q", d.Title())
	}

	// Действия проекта: описание.
	pickValue(t, a, "open:alpha")
	if d := openSelectDialog(t, a); d.Title() != "Project: alpha" {
		t.Fatalf("actions title = %q", d.Title())
	}
	pickValue(t, a, "desc")
	if d := openInputDialog(t, a); d.Value() != "Desc one" {
		t.Errorf("desc prefilled = %q", d.Value())
	}
	replaceManageInput(t, a, "Desc two")
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Project updated: alpha" {
		t.Errorf("desc block = %v %q", kind, text)
	}
	if proj, _ := store.GetProject("alpha"); proj == nil || proj.Description != "Desc two" {
		t.Errorf("desc not updated: %+v", proj)
	}
	if d := openSelectDialog(t, a); d.Title() != "Project: alpha" {
		t.Fatalf("после desc ожидались actions, получено %q", d.Title())
	}

	// Пути: редактор директорий — удалить, добавить через браузер, изменить.
	pickValue(t, a, "paths")
	if d := openSelectDialog(t, a); d.Title() != "Paths: alpha" {
		t.Fatalf("paths title = %q", d.Title())
	}
	if it := selectItemByValue(t, a, "edit:"+sp1); it.Label != sp1 {
		t.Errorf("dir row = %+v", it)
	}
	_ = selectItemByValue(t, a, "remove")
	_ = selectItemByValue(t, a, "change")
	pickValue(t, a, "remove")
	pickValue(t, a, "target:"+sp1)
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Path removed: "+sp1 {
		t.Errorf("path removed block = %v %q", kind, text)
	}
	if proj, _ := store.GetProject("alpha"); proj == nil || len(proj.Paths) != 1 || proj.Paths[0] != sp2 {
		t.Errorf("paths after remove = %+v", proj)
	}
	if d := openSelectDialog(t, a); d.Title() != "Paths: alpha" {
		t.Fatalf("после remove ожидался редактор, получено %q", d.Title())
	}
	pickValue(t, a, "add")
	pickFolderManual(t, a, p1)
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Path added: "+cleanAbsPath(t, p1) {
		t.Errorf("path added block = %v %q", kind, text)
	}
	if proj, _ := store.GetProject("alpha"); proj == nil || len(proj.Paths) != 2 || proj.Paths[0] != sp2 || proj.Paths[1] != cleanAbsPath(t, p1) {
		t.Errorf("paths after add = %+v", proj)
	}
	pickValue(t, a, "change")
	pickValue(t, a, "target:"+cleanAbsPath(t, p1))
	pickFolderManual(t, a, p3)
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Path changed: "+cleanAbsPath(t, p1)+" → "+cleanAbsPath(t, p3) {
		t.Errorf("path changed block = %v %q", kind, text)
	}
	if proj, _ := store.GetProject("alpha"); proj == nil || len(proj.Paths) != 2 || proj.Paths[0] != sp2 || proj.Paths[1] != cleanAbsPath(t, p3) {
		t.Errorf("paths after change = %+v", proj)
	}
	pickValue(t, a, "back")
	if d := openSelectDialog(t, a); d.Title() != "Project: alpha" {
		t.Fatalf("Back из путей: ожидались actions, получено %q", d.Title())
	}

	// Переименование → менеджер со свежим списком.
	pickValue(t, a, "rename")
	if d := openInputDialog(t, a); d.Value() != "alpha" {
		t.Errorf("rename prefilled = %q", d.Value())
	}
	replaceManageInput(t, a, "beta")
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Project renamed: alpha → beta" {
		t.Errorf("rename block = %v %q", kind, text)
	}
	if old, _ := store.GetProject("alpha"); old != nil {
		t.Errorf("old project still exists: %+v", old)
	}
	if d := openSelectDialog(t, a); d.Title() != "Projects" {
		t.Fatalf("после rename ожидался менеджер, получено %q", d.Title())
	}
	selectItemByValue(t, a, "open:beta")

	// Архив → менеджер, затем архивный список → Restore.
	pickValue(t, a, "open:beta")
	pickValue(t, a, "archive")
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Project archived: beta" {
		t.Errorf("archive block = %v %q", kind, text)
	}
	if archived := selectItemByValue(t, a, "archived"); archived.Label != "Archived (1)…" {
		t.Errorf("archived item = %+v", archived)
	}
	pickValue(t, a, "archived")
	if d := openSelectDialog(t, a); d.Title() != "Archived projects" {
		t.Fatalf("archived title = %q", d.Title())
	}
	pickValue(t, a, "open:beta")
	if d := openSelectDialog(t, a); d.Title() != "Project: beta" {
		t.Fatalf("archived actions title = %q", d.Title())
	}
	pickValue(t, a, "restore")
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Project restored: beta" {
		t.Errorf("restore block = %v %q", kind, text)
	}
	if d := openSelectDialog(t, a); d.Title() != "Archived projects" {
		t.Fatalf("после restore ожидался архивный список, получено %q", d.Title())
	}
	pickValue(t, a, "back")
	selectItemByValue(t, a, "open:beta")

	// Back → /settings; счётчики обновлены.
	pickValue(t, a, "back")
	if d := openSelectDialog(t, a); d.Title() != "Settings" {
		t.Fatalf("Back из менеджера: ожидались Settings, получено %q", d.Title())
	}
	if item := selectItemByValue(t, a, "projects"); item.Desc != "1 active, 0 archived" {
		t.Errorf("settings projects desc = %q", item.Desc)
	}

	// Ошибка добавления: невалидное имя → addError и возврат в менеджер.
	pickValue(t, a, "projects")
	pickValue(t, a, "add")
	replaceManageInput(t, a, "Bad/Name")
	if d := openSelectDialog(t, a); d.Title() != "Project paths" {
		t.Fatalf("add paths title = %q", d.Title())
	}
	pickValue(t, a, "done")
	if d := openInputDialog(t, a); d.Title() != "Project description" {
		t.Fatalf("add desc title = %q", d.Title())
	}
	replaceManageInput(t, a, "")
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "invalid project name") {
		t.Errorf("invalid add: %v %q", kind, text)
	}
	if d := openSelectDialog(t, a); d.Title() != "Projects" {
		t.Fatalf("после ошибки add ожидался менеджер, получено %q", d.Title())
	}
	// Esc в add-потоке возвращает в менеджер.
	pickValue(t, a, "add")
	a.handleKey(kKind(term.KeyEsc))
	if d := openSelectDialog(t, a); d.Title() != "Projects" {
		t.Fatalf("Esc в add: ожидался менеджер, получено %q", d.Title())
	}
}

// TestSettingsWorkspacesManager: /settings → Workspaces: добавление (имя,
// путь с текущим workspace), смена пути, переименование, архив/восстановление.
func TestSettingsWorkspacesManager(t *testing.T) {
	a, _ := newMenuApp(t)
	store := a.rt.Storage
	dir1, dir2 := t.TempDir(), t.TempDir()

	a.runCommand(Command{Name: "settings"})
	item := selectItemByValue(t, a, "workspaces")
	if item.Label != "Workspaces" || item.Desc != "0 active, 0 archived" {
		t.Errorf("settings workspaces item = %+v", item)
	}
	pickValue(t, a, "workspaces")
	if d := openSelectDialog(t, a); d.Title() != "Workspaces" {
		t.Fatalf("manager title = %q", d.Title())
	}
	pickValue(t, a, "add")
	if d := openInputDialog(t, a); d.Title() != "New workspace" {
		t.Errorf("add workspace title = %q", d.Title())
	}
	replaceManageInput(t, a, "wsone")
	if d := openSelectDialog(t, a); d.Title() != "Workspace path" {
		t.Errorf("workspace path picker title = %q", d.Title())
	}
	if got := pickerBody(a); !strings.Contains(got, cleanAbsPath(t, a.rt.Workspace)) {
		t.Errorf("picker start = %q, want %q", got, cleanAbsPath(t, a.rt.Workspace))
	}
	pickFolderManual(t, a, dir1)
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Workspace added: wsone" {
		t.Errorf("workspace added block = %v %q", kind, text)
	}
	ws, err := store.GetWorkspace("wsone")
	if err != nil || ws == nil || !strings.EqualFold(filepath.Clean(ws.Path), filepath.Clean(dir1)) {
		t.Fatalf("workspace after add = %+v, %v", ws, err)
	}
	if d := openSelectDialog(t, a); d.Title() != "Workspaces" {
		t.Fatalf("после add ожидался менеджер, получено %q", d.Title())
	}

	// Смена пути и переименование.
	pickValue(t, a, "open:wsone")
	if d := openSelectDialog(t, a); d.Title() != "Workspace: wsone" {
		t.Fatalf("actions title = %q", d.Title())
	}
	pickValue(t, a, "path")
	if d := openSelectDialog(t, a); d.Title() != "Workspace path: wsone" {
		t.Errorf("path picker title = %q", d.Title())
	}
	if got := pickerBody(a); !strings.Contains(got, cleanAbsPath(t, dir1)) {
		t.Errorf("picker start = %q, want %q", got, cleanAbsPath(t, dir1))
	}
	pickFolderManual(t, a, dir2)
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Workspace updated: wsone" {
		t.Errorf("path update block = %v %q", kind, text)
	}
	if ws, _ := store.GetWorkspace("wsone"); ws == nil || !strings.EqualFold(filepath.Clean(ws.Path), filepath.Clean(dir2)) {
		t.Errorf("ws path after change = %+v", ws)
	}
	if d := openSelectDialog(t, a); d.Title() != "Workspace: wsone" {
		t.Fatalf("после path ожидались actions, получено %q", d.Title())
	}
	pickValue(t, a, "rename")
	replaceManageInput(t, a, "wstwo")
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Workspace renamed: wsone → wstwo" {
		t.Errorf("rename block = %v %q", kind, text)
	}
	if old, _ := store.GetWorkspace("wsone"); old != nil {
		t.Errorf("old workspace still exists: %+v", old)
	}
	if d := openSelectDialog(t, a); d.Title() != "Workspaces" {
		t.Fatalf("после rename ожидался менеджер, получено %q", d.Title())
	}

	// Архив и восстановление.
	pickValue(t, a, "open:wstwo")
	pickValue(t, a, "archive")
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Workspace archived: wstwo" {
		t.Errorf("archive block = %v %q", kind, text)
	}
	if archived := selectItemByValue(t, a, "archived"); archived.Label != "Archived (1)…" {
		t.Errorf("archived item = %+v", archived)
	}
	pickValue(t, a, "archived")
	if d := openSelectDialog(t, a); d.Title() != "Archived workspaces" {
		t.Fatalf("archived title = %q", d.Title())
	}
	pickValue(t, a, "open:wstwo")
	pickValue(t, a, "restore")
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Workspace restored: wstwo" {
		t.Errorf("restore block = %v %q", kind, text)
	}
	if d := openSelectDialog(t, a); d.Title() != "Archived workspaces" {
		t.Fatalf("после restore ожидался архивный список, получено %q", d.Title())
	}
	pickValue(t, a, "back")
	pickValue(t, a, "back")
	if d := openSelectDialog(t, a); d.Title() != "Settings" {
		t.Fatalf("Back из менеджера: ожидались Settings, получено %q", d.Title())
	}
	if item := selectItemByValue(t, a, "workspaces"); item.Desc != "1 active, 0 archived" {
		t.Errorf("settings workspaces desc = %q", item.Desc)
	}
}

// TestSettingsProjectsHumanReadableNames: человекочитаемые имена проектов и workspace
// через /settings (пробелы, регистр, спецсимволы, нормализация) и пикер /project.
func TestSettingsProjectsHumanReadableNames(t *testing.T) {
	a, _ := newMenuApp(t)
	store := a.rt.Storage
	dir := t.TempDir()

	a.runCommand(Command{Name: "settings"})
	pickValue(t, a, "projects")
	pickValue(t, a, "add")
	replaceManageInput(t, a, "  Мои   проекты  ")
	if d := openSelectDialog(t, a); d.Title() != "Project paths" {
		t.Fatalf("project paths select = %q", d.Title())
	}
	pickValue(t, a, "add")
	pickFolderManual(t, a, dir)
	pickValue(t, a, "done")
	replaceManageInput(t, a, "desc")
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Project added: Мои проекты" {
		t.Fatalf("project added block = %v %q", kind, text)
	}
	proj, err := store.GetProject("мои проекты")
	if err != nil || proj == nil || proj.Name != "Мои проекты" || proj.Description != "desc" {
		t.Fatalf("project after add = %+v, %v", proj, err)
	}
	if it := selectItemByValue(t, a, "open:Мои проекты"); it.Label != "Мои проекты" {
		t.Errorf("project item = %+v", it)
	}
	// Rename с человекочитаемым именем: префилл — текущее имя, статус — нормализованное новое.
	pickValue(t, a, "open:Мои проекты")
	pickValue(t, a, "rename")
	if d := openInputDialog(t, a); d.Value() != "Мои проекты" {
		t.Errorf("rename prefilled = %q", d.Value())
	}
	replaceManageInput(t, a, "мои проекты 2")
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Project renamed: Мои проекты → мои проекты 2" {
		t.Errorf("rename block = %v %q", kind, text)
	}
	pickValue(t, a, "back")
	if d := openSelectDialog(t, a); d.Title() != "Settings" {
		t.Fatalf("Back из проектов: ожидались Settings, получено %q", d.Title())
	}

	// Workspaces: пробелы/спецсимволы, нормализация имени.
	pickValue(t, a, "workspaces")
	pickValue(t, a, "add")
	replaceManageInput(t, a, "  Team's   (v2) + QA, & Ops  ")
	if d := openSelectDialog(t, a); d.Title() != "Workspace path" {
		t.Fatalf("workspace path picker title = %q", d.Title())
	}
	pickFolderManual(t, a, dir)
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Workspace added: Team's (v2) + QA, & Ops" {
		t.Errorf("workspace added block = %v %q", kind, text)
	}
	if ws, err := store.GetWorkspace("team's (v2) + qa, & ops"); err != nil || ws == nil || ws.Name != "Team's (v2) + QA, & Ops" {
		t.Fatalf("workspace after add = %+v, %v", ws, err)
	}
	// Закрыть менеджер и настройки.
	a.handleKey(kKind(term.KeyEsc))
	a.handleKey(kKind(term.KeyEsc))

	// Пикер /project с человекочитаемым именем: метка [ ] → [x].
	sess, err := store.CreateSession("human", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	s, err := store.GetSession(sess.ID)
	if err != nil || s == nil {
		t.Fatalf("GetSession: %v", err)
	}
	a.current = s
	a.runCommand(Command{Name: "project"})
	if d := openSelectDialog(t, a); d.Title() != "Session projects" {
		t.Fatalf("picker title = %q", d.Title())
	}
	if it := selectItemByValue(t, a, "toggle:мои проекты 2"); it.Label != "[ ] мои проекты 2" {
		t.Errorf("project toggle item = %+v", it)
	}
	pickValue(t, a, "toggle:мои проекты 2")
	if got, _ := store.GetSession(sess.ID); got == nil || len(got.Projects) != 1 || got.Projects[0] != "мои проекты 2" {
		t.Errorf("session after toggle = %+v", got)
	}
	if it := selectItemByValue(t, a, "toggle:мои проекты 2"); it.Label != "[x] мои проекты 2" {
		t.Errorf("project toggle after = %+v", it)
	}
	a.handleKey(kKind(term.KeyEsc))
}

// TestProjectEmptyHint: без активных и привязанных проектов /project даёт
// подсказку про /settings.
func TestProjectEmptyHint(t *testing.T) {
	a, _ := newMenuApp(t)
	s, err := a.rt.Storage.CreateSession("empty", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &s
	a.runCommand(Command{Name: "project"})
	if a.dlg != nil {
		t.Fatalf("ожидалась подсказка, открыт диалог %T", a.dlg)
	}
	if kind, text := lastBlockText(a); kind != blockPlain || text != "No active projects. Add or restore projects in /settings." {
		t.Errorf("empty hint = %v %q", kind, text)
	}
}

// TestProjectToggleAndArgs: /project — несколько проектов, [x]/[ ]-состояние,
// привязанный архивный проект, rm/none/list/attach, отказ привязки архивного.
func TestProjectToggleAndArgs(t *testing.T) {
	a, _ := newMenuApp(t)
	store := a.rt.Storage
	d1, d2, d3 := t.TempDir(), t.TempDir(), t.TempDir()
	if _, err := store.AddProject(storage.Project{Name: "alpha", Paths: []string{d1}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddProject(storage.Project{Name: "beta", Paths: []string{d2}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddProject(storage.Project{Name: "oldp", Paths: []string{d3}}); err != nil {
		t.Fatal(err)
	}
	sess, err := store.CreateSession("multi", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddSessionProject(sess.ID, "oldp"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetProjectArchived("oldp", true); err != nil {
		t.Fatal(err)
	}
	s, err := store.GetSession(sess.ID)
	if err != nil || s == nil {
		t.Fatalf("GetSession: %v", err)
	}
	a.current = s

	a.runCommand(Command{Name: "project"})
	if d := openSelectDialog(t, a); d.Title() != "Session projects" {
		t.Fatalf("picker title = %q", d.Title())
	}
	if it := selectItemByValue(t, a, "toggle:alpha"); it.Label != "[ ] alpha" {
		t.Errorf("alpha item = %+v", it)
	}
	if it := selectItemByValue(t, a, "toggle:oldp"); it.Label != "[x] oldp" || !strings.Contains(it.Desc, "(archived)") {
		t.Errorf("linked archived item = %+v", it)
	}
	// Тумблеры: привязываем alpha и beta.
	pickValue(t, a, "toggle:alpha")
	if got, _ := store.GetSession(s.ID); !reflect.DeepEqual(got.Projects, []string{"oldp", "alpha"}) {
		t.Errorf("after toggle alpha: %+v", got)
	}
	if it := selectItemByValue(t, a, "toggle:alpha"); it.Label != "[x] alpha" {
		t.Errorf("alpha after toggle = %+v", it)
	}
	pickValue(t, a, "toggle:beta")
	if got, _ := store.GetSession(s.ID); !reflect.DeepEqual(got.Projects, []string{"oldp", "alpha", "beta"}) {
		t.Errorf("after toggle beta: %+v", got)
	}
	if kind, text := lastBlockText(a); kind != blockPlain || !strings.Contains(text, "beta") {
		t.Errorf("toggle status = %v %q", kind, text)
	}

	// rm <name> отвязывает один проект (включая архивный).
	a.runCommand(Command{Name: "project", Arg: "rm oldp"})
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Project removed from session: oldp" {
		t.Errorf("rm oldp = %v %q", kind, text)
	}
	if got, _ := store.GetSession(s.ID); !reflect.DeepEqual(got.Projects, []string{"alpha", "beta"}) {
		t.Errorf("after rm oldp: %+v", got)
	}
	a.runCommand(Command{Name: "project", Arg: "rm missing"})
	if kind, text := lastBlockText(a); kind != blockError || text != "Project not linked: missing" {
		t.Errorf("rm missing = %v %q", kind, text)
	}

	// list — info-диалог с маркерами и эффективными проектами.
	a.runCommand(Command{Name: "project", Arg: "list"})
	info, ok := a.dlg.(*infoDialog)
	if !ok || info.Title() != "Session projects" {
		t.Fatalf("list: ожидался info-диалог, получено %T", a.dlg)
	}
	for _, want := range []string{"[x] alpha", "[x] beta", "Effective projects (2):", "alpha, beta"} {
		if !strings.Contains(info.content, want) {
			t.Errorf("project list missing %q:\n%s", want, info.content)
		}
	}
	a.handleKey(kKind(term.KeyEsc))

	// none / - отвязывают все.
	a.runCommand(Command{Name: "project", Arg: "-"})
	if kind, text := lastBlockText(a); kind != blockPlain || text != "All session projects detached" {
		t.Error("/project -:", kind, text)
	}
	if got, _ := store.GetSession(s.ID); len(got.Projects) != 0 || got.Project != "" {
		t.Errorf("after -: %+v", got)
	}
	// attach по имени: несколько проектов накапливаются.
	a.runCommand(Command{Name: "project", Arg: "alpha"})
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Session projects: alpha" {
		t.Errorf("attach alpha = %v %q", kind, text)
	}
	a.runCommand(Command{Name: "project", Arg: "beta"})
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Session projects: alpha, beta" {
		t.Errorf("attach beta = %v %q", kind, text)
	}
	// Архивный проект нельзя привязать заново.
	a.runCommand(Command{Name: "project", Arg: "oldp"})
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "archived") {
		t.Errorf("attach archived = %v %q", kind, text)
	}
	if got, _ := store.GetSession(s.ID); reflect.DeepEqual(got.Projects, []string{"oldp", "alpha", "beta"}) {
		t.Errorf("archived project linked: %+v", got)
	}
}

// TestWorkspaceToggleAndArgs: /workspace — named workspaces (включая архивный
// привязанный), add_dir, detach_all, details, add/rm name|dir, отказ архивного.
func TestWorkspaceToggleAndArgs(t *testing.T) {
	a, _ := newMenuApp(t)
	store := a.rt.Storage
	dir1, dir2, rawDir, rawDir2 := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	if _, err := store.AddWorkspace(storage.Workspace{Name: "oldws", Path: dir2}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkspace(storage.Workspace{Name: "wsone", Path: dir1}); err != nil {
		t.Fatal(err)
	}
	sess, err := store.CreateSession("ws-multi", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddSessionWorkspaceName(sess.ID, "oldws"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetWorkspaceArchived("oldws", true); err != nil {
		t.Fatal(err)
	}
	s, err := store.GetSession(sess.ID)
	if err != nil || s == nil {
		t.Fatalf("GetSession: %v", err)
	}
	a.current = s

	a.runCommand(Command{Name: "workspace"})
	if d := openSelectDialog(t, a); d.Title() != "Workspaces" {
		t.Fatalf("picker title = %q", d.Title())
	}
	if it := selectItemByValue(t, a, "toggle:wsone"); it.Label != "[ ] wsone" || !strings.Contains(it.Desc, dir1) {
		t.Errorf("wsone item = %+v", it)
	}
	if it := selectItemByValue(t, a, "toggle:oldws"); it.Label != "[x] oldws" || !strings.Contains(it.Desc, "(archived)") {
		t.Errorf("oldws item = %+v", it)
	}
	for _, v := range []string{"add_dir", "detach_all", "details", ""} {
		_ = selectItemByValue(t, a, v)
	}

	pickValue(t, a, "toggle:wsone")
	if got, _ := store.GetSession(s.ID); !reflect.DeepEqual(got.WorkspaceNames, []string{"oldws", "wsone"}) {
		t.Errorf("after toggle wsone: %+v", got)
	}
	if it := selectItemByValue(t, a, "toggle:wsone"); it.Label != "[x] wsone" {
		t.Errorf("wsone after toggle = %+v", it)
	}
	// Add directory… — файловый браузер (сырой каталог).
	pickValue(t, a, "add_dir")
	if d := openSelectDialog(t, a); d.Title() != "Add directory" {
		t.Errorf("add_dir title = %q", d.Title())
	}
	if got := pickerBody(a); !strings.Contains(got, cleanAbsPath(t, a.rt.Workspace)) {
		t.Errorf("picker start = %q, want %q", got, cleanAbsPath(t, a.rt.Workspace))
	}
	pickFolderManual(t, a, rawDir)
	if kind, text := lastBlockText(a); kind != blockPlain || !strings.HasPrefix(text, "Workspace added: ") {
		t.Errorf("add_dir block = %v %q", kind, text)
	}
	if got, _ := store.GetSession(s.ID); len(got.Workspaces) != 1 {
		t.Errorf("raw dir not added: %+v", got)
	}
	if d := openSelectDialog(t, a); d.Title() != "Workspaces" {
		t.Fatalf("после add_dir ожидался пикер, получено %q", d.Title())
	}

	// Details — info-диалог с явными, привязанными (вкл. архивный) и эффективными.
	pickValue(t, a, "details")
	info, ok := a.dlg.(*infoDialog)
	if !ok || info.Title() != "Workspace details" {
		t.Fatalf("details: ожидался info-диалог, получено %T", a.dlg)
	}
	for _, want := range []string{"Session workspaces (1):", rawDir, "Linked workspaces (2):", "wsone — " + dir1, "oldws — " + dir2 + " (archived)", "Effective workspaces ("} {
		if !strings.Contains(info.content, want) {
			t.Errorf("workspace details missing %q:\n%s", want, info.content)
		}
	}
	a.handleKey(kKind(term.KeyEsc))

	// Detach all очищает и сырые каталоги, и named workspaces.
	a.runCommand(Command{Name: "workspace"})
	pickValue(t, a, "detach_all")
	if kind, text := lastBlockText(a); kind != blockPlain || text != "All session workspaces detached" {
		t.Errorf("detach_all block = %v %q", kind, text)
	}
	if got, _ := store.GetSession(s.ID); len(got.Workspaces) != 0 || len(got.WorkspaceNames) != 0 {
		t.Errorf("after detach_all: %+v", got)
	}
	a.handleKey(kKind(term.KeyEsc))

	// Аргументы: add name vs dir, rm name vs dir.
	a.runCommand(Command{Name: "session", Arg: "workspace add wsone"})
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Workspace linked: wsone" {
		t.Errorf("add wsone = %v %q", kind, text)
	}
	if got, _ := store.GetSession(s.ID); !reflect.DeepEqual(got.WorkspaceNames, []string{"wsone"}) || len(got.Workspaces) != 0 {
		t.Errorf("after add wsone: %+v", got)
	}
	a.runCommand(Command{Name: "workspace", Arg: "add " + rawDir2})
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Workspace added: "+rawDir2 {
		t.Errorf("add rawDir2 = %v %q", kind, text)
	}
	a.runCommand(Command{Name: "workspace", Arg: "rm wsone"})
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Workspace detached: wsone" {
		t.Errorf("rm wsone = %v %q", kind, text)
	}
	a.runCommand(Command{Name: "workspace", Arg: "rm " + rawDir2})
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Workspace removed: "+rawDir2 {
		t.Errorf("rm rawDir2 = %v %q", kind, text)
	}
	if got, _ := store.GetSession(s.ID); len(got.Workspaces) != 0 || len(got.WorkspaceNames) != 0 {
		t.Errorf("after rm all: %+v", got)
	}
	// Архивный workspace нельзя привязать заново.
	a.runCommand(Command{Name: "workspace", Arg: "add oldws"})
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "archived") {
		t.Errorf("add archived = %v %q", kind, text)
	}
	a.runCommand(Command{Name: "workspace", Arg: "bogus"})
	if kind, text := lastBlockText(a); kind != blockError || text != "usage: /workspace [list | add <name|dir> | rm <name|dir>] | favorite add|rm|list" {
		t.Errorf("bogus = %v %q", kind, text)
	}
}

// TestSessionMenuRemoveNamedWorkspace: /session → Remove workspace… показывает
// и сырые каталоги, и привязанные named workspaces; удаление name отвязывает
// name, удаление каталога — каталог; пусто только когда оба списка пусты.
func TestSessionMenuRemoveNamedWorkspace(t *testing.T) {
	a, _ := newMenuApp(t)
	store := a.rt.Storage
	wsDir, rawDir := t.TempDir(), t.TempDir()
	if _, err := store.AddWorkspace(storage.Workspace{Name: "wsone", Path: wsDir}); err != nil {
		t.Fatal(err)
	}
	sess, err := store.CreateSession("named-ws", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddSessionWorkspaceName(sess.ID, "wsone"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddSessionWorkspace(sess.ID, rawDir); err != nil {
		t.Fatal(err)
	}
	s, _ := store.GetSession(sess.ID)
	a.current = s

	// В списке выбора — сырой каталог и имя named workspace.
	a.runCommand(Command{Name: "session"})
	pickValue(t, a, "rm_ws")
	if d := openSelectDialog(t, a); d.Title() != "Remove workspace" {
		t.Fatalf("rm_ws title = %q", d.Title())
	}
	_ = selectItemByValue(t, a, rawDir)
	_ = selectItemByValue(t, a, "wsone")
	pickValue(t, a, "wsone")
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Workspace detached: wsone" {
		t.Errorf("named remove block = %v %q", kind, text)
	}
	if got, _ := store.GetSession(sess.ID); len(got.WorkspaceNames) != 0 || len(got.Workspaces) != 1 {
		t.Errorf("after named remove: %+v", got)
	}

	// Сырой каталог по-прежнему удаляется через то же меню.
	s, _ = store.GetSession(sess.ID)
	a.current = s
	a.runCommand(Command{Name: "session"})
	pickValue(t, a, "rm_ws")
	_ = openSelectDialog(t, a)
	pickValue(t, a, rawDir)
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Workspace removed: "+rawDir {
		t.Errorf("raw remove block = %v %q", kind, text)
	}
	if got, _ := store.GetSession(sess.ID); len(got.WorkspaceNames) != 0 || len(got.Workspaces) != 0 {
		t.Errorf("after raw remove: %+v", got)
	}

	// Оба списка пусты — сообщение, без диалога.
	s, _ = store.GetSession(sess.ID)
	a.current = s
	a.runCommand(Command{Name: "session"})
	pickValue(t, a, "rm_ws")
	if a.dlg != nil {
		t.Errorf("при пустых workspaces открылся диалог: %T", a.dlg)
	}
	if kind, text := lastBlockText(a); kind != blockPlain || text != "no explicit session workspaces" {
		t.Errorf("empty block = %v %q", kind, text)
	}
}

// TestLineModeProjectsWorkspaces: line-режим /project, /workspace и /session
// project|workspace (name vs dir, маркеры, сведения, ошибки).
func TestLineModeProjectsWorkspaces(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	d2, d3 := t.TempDir(), t.TempDir()
	wsDir, rawDir, rawDir2 := t.TempDir(), t.TempDir(), t.TempDir()
	if _, err := store.AddProject(storage.Project{Name: "alpha", Paths: []string{ws}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddProject(storage.Project{Name: "beta", Paths: []string{d2}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddProject(storage.Project{Name: "oldp", Paths: []string{d3}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetProjectArchived("oldp", true); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkspace(storage.Workspace{Name: "wsone", Path: wsDir}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkspace(storage.Workspace{Name: "oldws", Path: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetWorkspaceArchived("oldws", true); err != nil {
		t.Fatal(err)
	}
	input := strings.Join([]string{
		"/project alpha",
		"/project beta",
		"/project",
		"/project list",
		"/project rm alpha",
		"/project oldp",
		"/session project beta",
		"/session project list",
		"/session project none",
		"/project none",
		"/workspace add wsone",
		"/workspace",
		"/workspace list",
		"/workspace add oldws",
		"/workspace add " + rawDir,
		"/workspace rm rawDir-not-there",
		"/workspace rm " + rawDir,
		"/workspace rm wsone",
		"/session workspace add wsone",
		"/session workspace add " + rawDir2,
		"/session workspace rm wsone",
		"/session workspace rm " + rawDir2,
		"/session project",
		"/quit",
	}, "\n") + "\n"
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader(input), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, err=%s", code, errOut.String())
	}
	text := out.String()
	for _, want := range []string{
		"Session projects: alpha",
		"Session projects: alpha, beta",
		"[x] alpha",
		"[x] beta",
		"usage: /project [list | <name> | rm <name> | none]",
		"Effective projects (2):",
		"Project removed from session: alpha",
		"All session projects detached",
		"Workspace linked: wsone",
		"Linked workspaces (1):",
		"wsone — " + wsDir,
		"Effective workspaces (",
		"Workspace added: " + rawDir,
		"Workspace not attached: rawDir-not-there",
		"Workspace removed: " + rawDir,
		"Workspace detached: wsone",
		"Workspace removed: " + rawDir2,
		"Workspace not attached: rawDir-not-there",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("line output missing %q:\n%s", want, text)
		}
	}
	if !strings.Contains(text, "archived") {
		t.Errorf("line output missing archived rejection:\n%s", text)
	}
	sessions, _ := store.ListSessions()
	if len(sessions) != 1 {
		t.Fatalf("sessions = %+v", sessions)
	}
	stored := sessions[0]
	if len(stored.Projects) != 0 || len(stored.WorkspaceNames) != 0 {
		t.Errorf("final session links = %+v", stored)
	}
	for _, raw := range stored.Workspaces {
		if strings.EqualFold(filepath.Clean(raw), filepath.Clean(rawDir)) || strings.EqualFold(filepath.Clean(raw), filepath.Clean(rawDir2)) {
			t.Errorf("raw workspace not removed: %v", stored.Workspaces)
		}
	}
}

// TestExportJSONLProjectsWorkspacesHeader: заголовок JSONL содержит projects,
// legacy project (первый), workspaces и workspace_names.
func TestExportJSONLProjectsWorkspacesHeader(t *testing.T) {
	a, _ := newMenuApp(t)
	store := a.rt.Storage
	d1, d2, wsDir, rawDir := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	if _, err := store.AddProject(storage.Project{Name: "p1", Paths: []string{d1}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddProject(storage.Project{Name: "p2", Paths: []string{d2}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkspace(storage.Workspace{Name: "wsone", Path: wsDir}); err != nil {
		t.Fatal(err)
	}
	sess, err := store.CreateSession("export-links", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionProjects(sess.ID, []string{"p1", "p2"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddSessionWorkspaceName(sess.ID, "wsone"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddSessionWorkspace(sess.ID, rawDir); err != nil {
		t.Fatal(err)
	}
	s, err := store.GetSession(sess.ID)
	if err != nil || s == nil {
		t.Fatalf("GetSession: %v", err)
	}
	raw, err := exportSessionJSONL(*s, nil)
	if err != nil {
		t.Fatal(err)
	}
	line := strings.SplitN(string(raw), "\n", 2)[0]
	var header map[string]any
	if err := json.Unmarshal([]byte(line), &header); err != nil {
		t.Fatalf("header json: %v", err)
	}
	if header["project"] != "p1" {
		t.Errorf("legacy project = %v, want p1", header["project"])
	}
	for key, want := range map[string][]string{
		"projects":        {"p1", "p2"},
		"workspace_names": {"wsone"},
	} {
		rawList, _ := header[key].([]any)
		got := make([]string, 0, len(rawList))
		for _, v := range rawList {
			got = append(got, v.(string))
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %v, want %v", key, got, want)
		}
	}
	workspacesRaw, _ := header["workspaces"].([]any)
	found := false
	for _, v := range workspacesRaw {
		if strings.EqualFold(filepath.Clean(v.(string)), filepath.Clean(rawDir)) {
			found = true
		}
	}
	if !found {
		t.Errorf("workspaces = %v, want %s", workspacesRaw, rawDir)
	}
}

// TestProjectsWorkspacesRussian: русская локализация пикера/статусов /project.
func TestProjectsWorkspacesRussian(t *testing.T) {
	t.Setenv("ARES_LANG", "ru")
	root, dataDir, ws, env := setupTUIEnv(t, "ru")
	store := storage.New(dataDir)
	if _, err := store.AddProject(storage.Project{Name: "demo", Paths: []string{ws}}); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader("/project demo\n/project\n/quit\n"), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, err=%s", code, errOut.String())
	}
	text := out.String()
	for _, want := range []string{
		"Проекты сессии: demo",
		"Проекты (1):",
		"[x] demo",
		"использование: /project [list | <имя> | rm <имя> | none]",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("RU output missing %q:\n%s", want, text)
		}
	}
}

// TestSettingsProjectWorkspacesAddAndEdit: проект можно создать только из
// workspace'ов (шаг выбора в мастере), затем привязать/отвязать workspace'ы в
// действии «Workspaces…»; попытка отвязать последний workspace у проекта без
// путей даёт ошибку и переоткрывает пикер.
func TestSettingsProjectWorkspacesAddAndEdit(t *testing.T) {
	a, _ := newMenuApp(t)
	store := a.rt.Storage
	dir1, dir2 := t.TempDir(), t.TempDir()
	if _, err := store.AddWorkspace(storage.Workspace{Name: "ws1", Path: dir1}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkspace(storage.Workspace{Name: "ws2", Path: dir2}); err != nil {
		t.Fatal(err)
	}

	a.runCommand(Command{Name: "settings"})
	pickValue(t, a, "projects")
	pickValue(t, a, "add")
	replaceManageInput(t, a, "alpha")
	if d := openSelectDialog(t, a); d.Title() != "Project paths" {
		t.Fatalf("paths step title = %q", d.Title())
	}
	pickValue(t, a, "done")
	// Активные workspace есть → открыт переключаемый список.
	d := openSelectDialog(t, a)
	if d.Title() != "Project workspaces: alpha" {
		t.Fatalf("workspaces step title = %q", d.Title())
	}
	if len(d.bodyLines) == 0 {
		t.Error("workspaces step must show a hint in bodyLines")
	}
	if it := selectItemByValue(t, a, "toggle:ws1"); it.Label != "[ ] ws1" {
		t.Errorf("ws1 item = %+v", it)
	}
	_ = selectItemByValue(t, a, "toggle:ws2")
	_ = selectItemByValue(t, a, "done")
	_ = selectItemByValue(t, a, "back")
	pickValue(t, a, "toggle:ws1")
	if d := openSelectDialog(t, a); d.Title() != "Project workspaces: alpha" {
		t.Fatalf("после toggle ожидался список workspace'ов, получено %q", d.Title())
	}
	if it := selectItemByValue(t, a, "toggle:ws1"); it.Label != "[x] ws1" {
		t.Errorf("ws1 after toggle = %+v", it)
	}
	pickValue(t, a, "done")
	if d := openInputDialog(t, a); d.Title() != "Project description" {
		t.Fatalf("после done ожидалось описание, получено %q", d.Title())
	}
	replaceManageInput(t, a, "")
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Project added: alpha" {
		t.Errorf("project added block = %v %q", kind, text)
	}
	proj, err := store.GetProject("alpha")
	if err != nil || proj == nil || len(proj.Paths) != 0 || len(proj.Workspaces) != 1 || proj.Workspaces[0] != "ws1" {
		t.Fatalf("project after add = %+v, %v", proj, err)
	}
	if it := selectItemByValue(t, a, "open:alpha"); !strings.Contains(it.Desc, "ws: ws1") {
		t.Errorf("project item desc = %q", it.Desc)
	}

	// Действия → Workspaces…: привязка и отвязка.
	pickValue(t, a, "open:alpha")
	pickValue(t, a, "workspaces")
	if d := openSelectDialog(t, a); d.Title() != "Workspaces: alpha" {
		t.Fatalf("workspaces editor title = %q", d.Title())
	}
	if it := selectItemByValue(t, a, "toggle:ws1"); it.Label != "[x] ws1" {
		t.Errorf("editor ws1 = %+v", it)
	}
	if it := selectItemByValue(t, a, "toggle:ws2"); it.Label != "[ ] ws2" {
		t.Errorf("editor ws2 = %+v", it)
	}
	_ = selectItemByValue(t, a, "back")
	pickValue(t, a, "toggle:ws2")
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Workspace ws2 attached to project alpha" {
		t.Errorf("attach block = %v %q", kind, text)
	}
	if d := openSelectDialog(t, a); d.Title() != "Workspaces: alpha" {
		t.Fatalf("после attach ожидался редактор, получено %q", d.Title())
	}
	if it := selectItemByValue(t, a, "toggle:ws2"); it.Label != "[x] ws2" {
		t.Errorf("ws2 after attach = %+v", it)
	}
	if it := selectItemByValue(t, a, "toggle:ws1"); it.Label != "[x] ws1" {
		t.Errorf("ws1 still attached = %+v", it)
	}
	pickValue(t, a, "toggle:ws1")
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Workspace ws1 detached from project alpha" {
		t.Errorf("detach block = %v %q", kind, text)
	}
	if proj, _ := store.GetProject("alpha"); proj == nil || len(proj.Workspaces) != 1 || proj.Workspaces[0] != "ws2" {
		t.Fatalf("after detach ws1 = %+v", proj)
	}
	// Отвязка последнего workspace у проекта без путей — ошибка, пикер переоткрыт.
	pickValue(t, a, "toggle:ws2")
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "at least one --path or --workspace is required") {
		t.Errorf("detach last block = %v %q", kind, text)
	}
	if d := openSelectDialog(t, a); d.Title() != "Workspaces: alpha" {
		t.Fatalf("после ошибки ожидался редактор, получено %q", d.Title())
	}
	if proj, _ := store.GetProject("alpha"); proj == nil || len(proj.Workspaces) != 1 || proj.Workspaces[0] != "ws2" {
		t.Fatalf("after failed detach = %+v", proj)
	}
	pickValue(t, a, "back")
	if d := openSelectDialog(t, a); d.Title() != "Project: alpha" {
		t.Fatalf("Back из редактора: ожидались actions, получено %q", d.Title())
	}
}

// TestSettingsProjectWorkspacesAddStepBackAndPaths: мастер добавления проекта —
// «Назад» из шага workspace'ов возвращает к вводу путей с сохранённым значением;
// у проекта с workspace'ом можно убрать последний явный путь.
func TestSettingsProjectWorkspacesAddStepBackAndPaths(t *testing.T) {
	a, _ := newMenuApp(t)
	store := a.rt.Storage
	dir1, p1 := t.TempDir(), t.TempDir()
	if _, err := store.AddWorkspace(storage.Workspace{Name: "ws1", Path: dir1}); err != nil {
		t.Fatal(err)
	}
	a.runCommand(Command{Name: "settings"})
	pickValue(t, a, "projects")
	pickValue(t, a, "add")
	replaceManageInput(t, a, "beta")
	if d := openSelectDialog(t, a); d.Title() != "Project paths" {
		t.Fatalf("paths step title = %q", d.Title())
	}
	pickValue(t, a, "add")
	pickFolderManual(t, a, p1)
	if d := openSelectDialog(t, a); d.Title() != "Project paths" {
		t.Fatalf("после add ожидался шаг путей, получено %q", d.Title())
	}
	if !hasSelectValue(a, "rm:"+cleanAbsPath(t, p1)) {
		t.Fatalf("после add нет rm:p1: %v", dialogValues(t, a))
	}
	pickValue(t, a, "done")
	if d := openSelectDialog(t, a); d.Title() != "Project workspaces: beta" {
		t.Fatalf("workspaces step title = %q", d.Title())
	}
	pickValue(t, a, "back")
	if d := openSelectDialog(t, a); d.Title() != "Project paths" {
		t.Fatalf("после Back ожидался шаг путей, получено %q", d.Title())
	}
	if !hasSelectValue(a, "rm:"+cleanAbsPath(t, p1)) {
		t.Fatalf("после Back потерян rm:p1: %v", dialogValues(t, a))
	}
	pickValue(t, a, "done")
	if d := openSelectDialog(t, a); d.Title() != "Project workspaces: beta" {
		t.Fatalf("workspaces step после Back: title = %q", d.Title())
	}
	pickValue(t, a, "done")
	if d := openInputDialog(t, a); d.Title() != "Project description" {
		t.Fatalf("после done ожидалось описание, получено %q", d.Title())
	}
	replaceManageInput(t, a, "")
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Project added: beta" {
		t.Errorf("project added block = %v %q", kind, text)
	}
	proj, err := store.GetProject("beta")
	if err != nil || proj == nil || len(proj.Paths) != 1 || len(proj.Workspaces) != 0 {
		t.Fatalf("project beta = %+v, %v", proj, err)
	}
	storedPath := proj.Paths[0]

	// Привязать workspace, затем убрать единственный явный путь — допустимо.
	pickValue(t, a, "open:beta")
	pickValue(t, a, "workspaces")
	pickValue(t, a, "toggle:ws1")
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Workspace ws1 attached to project beta" {
		t.Errorf("attach ws1 block = %v %q", kind, text)
	}
	pickValue(t, a, "back")
	if d := openSelectDialog(t, a); d.Title() != "Project: beta" {
		t.Fatalf("Back из редактора: ожидались actions, получено %q", d.Title())
	}
	pickValue(t, a, "paths")
	if d := openSelectDialog(t, a); d.Title() != "Paths: beta" {
		t.Fatalf("paths editor title = %q", d.Title())
	}
	pickValue(t, a, "remove")
	pickValue(t, a, "target:"+storedPath)
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Path removed: "+storedPath {
		t.Errorf("path removed block = %v %q", kind, text)
	}
	if proj, _ := store.GetProject("beta"); proj == nil || len(proj.Paths) != 0 || len(proj.Workspaces) != 1 || proj.Workspaces[0] != "ws1" {
		t.Fatalf("after path removal = %+v", proj)
	}
}
