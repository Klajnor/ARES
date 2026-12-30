package storage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkspacesCRUDAndValidation(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	store := New(dataDir)
	dirA, dirB := t.TempDir(), t.TempDir()
	file := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if list, err := store.ListWorkspaces(); err != nil || len(list) != 0 {
		t.Fatalf("empty list = %v, %v", list, err)
	}
	for _, bad := range []string{"", "   ", "../evil", "-lead", "_lead", ".dot", ".", "..", "a..b", "a/b", "a\\b", "a:b", "a*b", "a?b", "a<b", "a>b", "a|b", "a\"b", "bad\x01name", strings.Repeat("a", 101)} {
		if _, err := store.AddWorkspace(Workspace{Name: bad, Path: dirA}); err == nil {
			t.Errorf("name %q must be rejected", bad)
		}
	}
	if _, err := store.AddWorkspace(Workspace{Name: "nopath"}); err == nil {
		t.Error("empty path must be rejected")
	}
	if _, err := store.AddWorkspace(Workspace{Name: "missing", Path: filepath.Join(t.TempDir(), "nope")}); err == nil {
		t.Error("missing path must be rejected")
	}
	if _, err := store.AddWorkspace(Workspace{Name: "file", Path: file}); err == nil {
		t.Error("file path must be rejected")
	}
	created, err := store.AddWorkspace(Workspace{Name: "wsb", Path: dirB})
	if err != nil || created.Name != "wsb" || !sameProjectPath(created.Path, dirB) || created.Archived || created.CreatedAt == "" || created.CreatedAt != created.UpdatedAt {
		t.Fatalf("AddWorkspace = %+v, %v", created, err)
	}
	createdA, err := store.AddWorkspace(Workspace{Name: "wsa", Path: dirA})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkspace(Workspace{Name: "wsa", Path: dirA}); err == nil {
		t.Error("duplicate name must be rejected")
	}
	list, err := store.ListWorkspaces()
	if err != nil || len(list) != 2 || list[0].Name != "wsa" || list[1].Name != "wsb" {
		t.Fatalf("ListWorkspaces = %+v, %v", list, err)
	}
	got, err := store.GetWorkspace("wsa")
	if err != nil || got == nil || !sameProjectPath(got.Path, dirA) {
		t.Fatalf("GetWorkspace = %+v, %v", got, err)
	}
	if missing, err := store.GetWorkspace("nope"); err != nil || missing != nil {
		t.Fatalf("missing workspace = %+v, %v", missing, err)
	}

	updated, err := store.SetWorkspacePath("wsa", dirB)
	if err != nil || !sameProjectPath(updated.Path, dirB) || updated.UpdatedAt == createdA.UpdatedAt {
		t.Fatalf("SetWorkspacePath = %+v, %v", updated, err)
	}
	if _, err := store.SetWorkspacePath("wsa", filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Error("missing path update must be rejected")
	}
	if _, err := store.SetWorkspacePath("nope", dirA); err == nil {
		t.Error("missing workspace path update must fail")
	}

	archived, err := store.SetWorkspaceArchived("wsa", true)
	if err != nil || !archived.Archived {
		t.Fatalf("archive = %+v, %v", archived, err)
	}
	unarchived, err := store.SetWorkspaceArchived("wsa", false)
	if err != nil || unarchived.Archived {
		t.Fatalf("unarchive = %+v, %v", unarchived, err)
	}
	if _, err := store.SetWorkspaceArchived("nope", true); err == nil {
		t.Error("missing workspace archive must fail")
	}

	if err := os.WriteFile(filepath.Join(dataDir, "workspaces.json"), []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ListWorkspaces(); err == nil {
		t.Error("corrupted workspaces.json must fail")
	}
}

func TestWorkspaceHumanReadableNames(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	dir := t.TempDir()
	for _, tc := range []struct{ in, want string }{
		{"SAMO-incoming trunk", "SAMO-incoming trunk"},
		{"Работа", "Работа"},
		{"  my   ws  ", "my ws"},
		{"v1.2", "v1.2"},
		{"Bad Name", "Bad Name"},
		{"UPPER", "UPPER"},
	} {
		created, err := store.AddWorkspace(Workspace{Name: tc.in, Path: dir})
		if err != nil || created.Name != tc.want {
			t.Fatalf("AddWorkspace(%q) = %+v, %v; want name %q", tc.in, created, err, tc.want)
		}
	}
	// Дубликаты сравниваются без учёта регистра.
	for _, dup := range []string{"samo-INCOMING TRUNK", "работа", "V1.2", "MY WS", "bad name"} {
		if _, err := store.AddWorkspace(Workspace{Name: dup, Path: dir}); err == nil {
			t.Errorf("case-insensitive duplicate %q must be rejected", dup)
		}
	}
	// Поиск по имени — без учёта регистра (и с нормализацией пробелов).
	if got, err := store.GetWorkspace("samo-incoming trunk"); err != nil || got == nil || got.Name != "SAMO-incoming trunk" {
		t.Fatalf("case-insensitive lookup = %+v, %v", got, err)
	}
	if got, err := store.GetWorkspace("  SAMO-incoming   trunk "); err != nil || got == nil || got.Name != "SAMO-incoming trunk" {
		t.Fatalf("normalized lookup = %+v, %v", got, err)
	}
	// Спецсимволы и длина 100 рун — валидны; 101 — нет.
	if _, err := store.AddWorkspace(Workspace{Name: "Team's Project (v2) + QA, & Ops - _ .", Path: dir}); err != nil {
		t.Fatalf("special chars workspace name must be accepted: %v", err)
	}
	if _, err := store.AddWorkspace(Workspace{Name: strings.Repeat("я", 100), Path: dir}); err != nil {
		t.Fatalf("100-rune workspace name must be accepted: %v", err)
	}
	if _, err := store.AddWorkspace(Workspace{Name: strings.Repeat("я", 101), Path: dir}); err == nil {
		t.Error("101-rune workspace name must be rejected")
	}
}

// TestWorkspaceRenameCaseOnly: смена только регистра — не дубликат самой себя;
// имя меняется, поиск без учёта регистра находит и по старому написанию.
func TestWorkspaceRenameCaseOnly(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	if _, err := store.AddWorkspace(Workspace{Name: "uno", Path: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	renamed, err := store.RenameWorkspace("uno", "UNO")
	if err != nil || renamed.Name != "UNO" {
		t.Fatalf("RenameWorkspace(uno, UNO) = %+v, %v; want name UNO", renamed, err)
	}
	if got, err := store.GetWorkspace("uno"); err != nil || got == nil || got.Name != "UNO" {
		t.Fatalf("case-insensitive lookup after rename = %+v, %v; want UNO", got, err)
	}
	if got, err := store.GetWorkspace("UNO"); err != nil || got == nil || got.Name != "UNO" {
		t.Fatalf("exact lookup for UNO = %+v, %v", got, err)
	}
}

// TestWorkspaceCaseInsensitiveRenameAndLinks: переименование по имени в другом регистре
// обновляет реестр и ссылки сессии (включая ссылку с другим регистром).
func TestWorkspaceCaseInsensitiveRenameAndLinks(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	dir := t.TempDir()
	if _, err := store.AddWorkspace(Workspace{Name: "My Project", Path: dir}); err != nil {
		t.Fatal(err)
	}
	session, err := store.CreateSession("s", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionWorkspaceNames(session.ID, []string{"my project"}); err != nil {
		t.Fatalf("canonical link set: %v", err)
	}
	if got, _ := store.GetSession(session.ID); got == nil || len(got.WorkspaceNames) != 1 || got.WorkspaceNames[0] != "My Project" {
		t.Fatalf("session must store canonical name: %+v", got)
	}
	renamed, err := store.RenameWorkspace("MY PROJECT", "Новое имя")
	if err != nil || renamed.Name != "Новое имя" {
		t.Fatalf("RenameWorkspace case-insensitive old = %+v, %v", renamed, err)
	}
	if got, _ := store.GetSession(session.ID); got == nil || len(got.WorkspaceNames) != 1 || got.WorkspaceNames[0] != "Новое имя" {
		t.Fatalf("session link after rename = %+v", got)
	}
	if got, err := store.GetWorkspace("новое ИМЯ"); err != nil || got == nil || got.Name != "Новое имя" {
		t.Fatalf("case-insensitive lookup = %+v, %v", got, err)
	}
	if _, err := store.SetWorkspaceArchived("НОВОЕ ИМЯ", true); err != nil {
		t.Fatalf("case-insensitive archive: %v", err)
	}
	if got, _ := store.GetWorkspace("Новое имя"); got == nil || !got.Archived {
		t.Fatalf("archived flag = %+v", got)
	}
}

func TestWorkspaceRenameArchiveAndSessionLinks(t *testing.T) {
	t.Setenv("ARES_LANG", "en") // тексты ошибок локализованы по окружению процесса
	store := New(filepath.Join(t.TempDir(), "data"))
	dirA, dirB := t.TempDir(), t.TempDir()
	if _, err := store.AddWorkspace(Workspace{Name: "one", Path: dirA}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkspace(Workspace{Name: "two", Path: dirB}); err != nil {
		t.Fatal(err)
	}
	session, err := store.CreateSession("s", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionWorkspaceNames(session.ID, []string{"one", "two"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddSessionWorkspaceName(session.ID, "one"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddSessionWorkspaceName(session.ID, "missing"); err == nil {
		t.Error("unknown workspace name must be rejected")
	}
	if _, err := store.SetSessionWorkspaceNames("nope", []string{"one"}); err == nil {
		t.Error("missing session must fail")
	}

	if _, err := store.RenameWorkspace("one", "uno"); err != nil {
		t.Fatal(err)
	}
	if got, err := store.GetSession(session.ID); err != nil || got == nil ||
		len(got.WorkspaceNames) != 2 || got.WorkspaceNames[0] != "uno" || got.WorkspaceNames[1] != "two" {
		t.Fatalf("session after rename = %+v, %v", got, err)
	}
	if renamed, err := store.RenameWorkspace("uno", "  Bad   Name  "); err != nil || renamed.Name != "Bad Name" {
		t.Fatalf("human-readable rename = %+v, %v", renamed, err)
	}
	if _, err := store.RenameWorkspace("Bad Name", "Bad/Name"); err == nil {
		t.Error("invalid workspace name must be rejected")
	}
	if _, err := store.RenameWorkspace("Bad Name", "TWO"); err == nil {
		t.Error("case-insensitive duplicate workspace name must be rejected")
	}
	if renamed, err := store.RenameWorkspace("Bad Name", "uno"); err != nil || renamed.Name != "uno" {
		t.Fatalf("rename back = %+v, %v", renamed, err)
	}
	if _, err := store.RenameWorkspace("nope", "x"); err == nil {
		t.Error("missing workspace rename must fail")
	}
	if _, err := store.RenameWorkspace("uno", "two"); err == nil {
		t.Error("taken workspace name must be rejected")
	}
	if same, err := store.RenameWorkspace("uno", "uno"); err != nil || same.Name != "uno" {
		t.Fatalf("same-name rename = %+v, %v", same, err)
	}

	removedSession, removed, err := store.RemoveSessionWorkspaceName(session.ID, "uno")
	if err != nil || !removed || len(removedSession.WorkspaceNames) != 1 || removedSession.WorkspaceNames[0] != "two" {
		t.Fatalf("RemoveSessionWorkspaceName = %+v, %v, %v", removedSession, removed, err)
	}
	if _, removed, err := store.RemoveSessionWorkspaceName(session.ID, "uno"); err != nil || removed {
		t.Fatalf("repeat remove = %v, %v", removed, err)
	}

	if _, err := store.SetWorkspaceArchived("two", true); err != nil {
		t.Fatal(err)
	}
	other, err := store.CreateSession("s2", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddSessionWorkspaceName(other.ID, "two"); err == nil {
		t.Error("new link to archived workspace must fail")
	}
	if _, err := store.SetSessionWorkspaceNames(other.ID, []string{"two"}); err == nil {
		t.Error("new set of archived workspace must fail")
	}
	if _, err := store.SetSessionWorkspaceNames(session.ID, []string{"two"}); err != nil {
		t.Fatalf("keeping already linked archived workspace = %v", err)
	}

	if removed, err := store.RemoveWorkspace("two"); err == nil || removed || !strings.Contains(err.Error(), "archive") {
		t.Fatalf("RemoveWorkspace in use = %v, %v", removed, err)
	}
	if _, _, err := store.RemoveSessionWorkspaceName(session.ID, "two"); err != nil {
		t.Fatal(err)
	}
	if removed, err := store.RemoveWorkspace("two"); err != nil || !removed {
		t.Fatalf("RemoveWorkspace unused = %v, %v", removed, err)
	}
	if removed, err := store.RemoveWorkspace("two"); err != nil || removed {
		t.Fatalf("repeat RemoveWorkspace = %v, %v", removed, err)
	}
}

func TestEffectiveWorkspacesWithNamedSpacesAndNamedProjects(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	rawDir, wsDir, p1Dir, p2Dir := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	if _, err := store.AddProject(Project{Name: "p1", Paths: []string{p1Dir}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddProject(Project{Name: "p2", Paths: []string{p2Dir}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkspace(Workspace{Name: "wsb", Path: wsDir}); err != nil {
		t.Fatal(err)
	}
	session, err := store.CreateSession("s", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddSessionWorkspace(session.ID, rawDir); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddSessionWorkspaceName(session.ID, "wsb"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionWorkspaceNames(session.ID, []string{"wsb", "ghost"}); err == nil {
		t.Error("unknown workspace in set must fail")
	}
	if _, err := store.SetSessionProjects(session.ID, []string{"p1", "p2"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetProjectArchived("p2", true); err != nil {
		t.Fatal(err)
	}

	projects, err := store.EffectiveProjects(session.ID)
	if err != nil || len(projects) != 2 || projects[0] != "p1" || projects[1] != "p2" {
		t.Fatalf("EffectiveProjects = %v, %v", projects, err)
	}
	workspaces, err := store.EffectiveWorkspaces(session.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{rawDir, wsDir, p1Dir, p2Dir}
	if len(workspaces) != len(want) {
		t.Fatalf("EffectiveWorkspaces = %v, want %v", workspaces, want)
	}
	for i := range want {
		if !sameProjectPath(workspaces[i], want[i]) {
			t.Fatalf("EffectiveWorkspaces[%d] = %q, want %q (all %v)", i, workspaces[i], want[i], workspaces)
		}
	}

	// missing workspace name is skipped, not fatal
	if err := os.WriteFile(store.workspacesFile(), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}
	workspaces, err = store.EffectiveWorkspaces(session.ID)
	if err != nil || len(workspaces) != 3 || !sameProjectPath(workspaces[0], rawDir) || !sameProjectPath(workspaces[1], p1Dir) || !sameProjectPath(workspaces[2], p2Dir) {
		t.Fatalf("missing workspace effective = %v, %v", workspaces, err)
	}
}

func TestLegacySessionProjectJSONAndImportMultiLinks(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	dirA, dirB, wsDir, legacyDir := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	if _, err := store.AddProject(Project{Name: "alpha", Paths: []string{dirA}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddProject(Project{Name: "beta", Paths: []string{dirB}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkspace(Workspace{Name: "wsa", Path: wsDir}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(store.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	legacyJSON := `{"id":"legacy1","title":"old","role":"orchestrator","project":"alpha","created_at":"t","updated_at":"t"}`
	if err := os.WriteFile(store.sessionFile("legacy1"), []byte(legacyJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.GetSession("legacy1")
	if err != nil || loaded == nil || loaded.Project != "alpha" || len(loaded.Projects) != 1 || loaded.Projects[0] != "alpha" {
		t.Fatalf("legacy session = %+v, %v", loaded, err)
	}
	all, err := store.ListSessions()
	if err != nil || len(all) != 1 || all[0].Project != "alpha" || len(all[0].Projects) != 1 || all[0].Projects[0] != "alpha" {
		t.Fatalf("ListSessions legacy = %+v, %v", all, err)
	}

	task, err := store.CreateTask(Task{Title: "t", Projects: []string{"beta"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionTask("legacy1", task.ID); err != nil {
		t.Fatal(err)
	}
	projects, err := store.EffectiveProjects("legacy1")
	if err != nil || len(projects) != 2 || projects[0] != "alpha" || projects[1] != "beta" {
		t.Fatalf("EffectiveProjects legacy = %v, %v", projects, err)
	}

	header := map[string]any{
		"type":            "session",
		"id":              "imp1",
		"title":           "Import",
		"project":         "alpha",
		"projects":        []string{"alpha", "beta", "ghost"},
		"workspaces":      []string{legacyDir},
		"workspace_names": []string{"wsa", "missing"},
	}
	headerLine, err := json.Marshal(header)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "export.jsonl")
	if err := os.WriteFile(path, append(headerLine, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	imported, err := store.ImportSessionFromJSONL(path)
	if err != nil {
		t.Fatal(err)
	}
	if imported.Project != "alpha" || len(imported.Projects) != 2 || imported.Projects[0] != "alpha" || imported.Projects[1] != "beta" {
		t.Fatalf("imported projects = %+v", imported)
	}
	if len(imported.WorkspaceNames) != 1 || imported.WorkspaceNames[0] != "wsa" {
		t.Fatalf("imported workspace names = %+v", imported.WorkspaceNames)
	}
	stored, err := store.GetSession(imported.ID)
	if err != nil || stored == nil || stored.Project != "alpha" || len(stored.Projects) != 2 || len(stored.WorkspaceNames) != 1 {
		t.Fatalf("stored imported = %+v, %v", stored, err)
	}

	// legacy export with only project still works
	legacyPath := filepath.Join(t.TempDir(), "legacy.jsonl")
	if err := os.WriteFile(legacyPath, []byte(`{"type":"session","title":"Legacy","project":"beta"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	legacyImported, err := store.ImportSessionFromJSONL(legacyPath)
	if err != nil {
		t.Fatal(err)
	}
	if legacyImported.Project != "beta" || len(legacyImported.Projects) != 1 || legacyImported.Projects[0] != "beta" {
		t.Fatalf("legacy import = %+v", legacyImported)
	}
}

func TestWorkspaceSetMethodsReturnEditedRecordFromUnsortedFile(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	store := New(dataDir)
	dirA, dirB := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeUnsorted := func(zetaPath string) {
		raw, err := json.Marshal([]Workspace{
			{Name: "zeta", Path: zetaPath, CreatedAt: "t", UpdatedAt: "t"},
			{Name: "alpha", Path: dirB, CreatedAt: "t", UpdatedAt: "t"},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(store.workspacesFile(), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	writeUnsorted(dirA)
	updated, err := store.SetWorkspacePath("zeta", dirB)
	if err != nil || updated.Name != "zeta" || !sameProjectPath(updated.Path, dirB) {
		t.Fatalf("SetWorkspacePath unsorted = %+v, %v", updated, err)
	}
	writeUnsorted(dirB)
	archived, err := store.SetWorkspaceArchived("zeta", true)
	if err != nil || archived.Name != "zeta" || !archived.Archived {
		t.Fatalf("SetWorkspaceArchived unsorted = %+v, %v", archived, err)
	}
	got, err := store.GetWorkspace("zeta")
	if err != nil || got == nil || !sameProjectPath(got.Path, dirB) || !got.Archived {
		t.Fatalf("persisted zeta = %+v, %v", got, err)
	}
	list, err := store.ListWorkspaces()
	if err != nil || len(list) != 2 || list[0].Name != "alpha" || list[1].Name != "zeta" {
		t.Fatalf("sorted list = %+v, %v", list, err)
	}
}

func TestImportSkipsCorruptRegistriesWhenHeaderHasNoLinks(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	if err := os.MkdirAll(store.dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"projects.json", "workspaces.json"} {
		if err := os.WriteFile(filepath.Join(store.dataDir, name), []byte("{broken"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	importLine := func(header string) (*Session, error) {
		path := filepath.Join(t.TempDir(), "export.jsonl")
		if err := os.WriteFile(path, []byte(header+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return store.ImportSessionFromJSONL(path)
	}
	if s, err := importLine(`{"type":"session","title":"Plain"}`); err != nil || s == nil {
		t.Fatalf("plain import with corrupt registries = %+v, %v", s, err)
	}
	if _, err := importLine(`{"type":"session","title":"P","projects":["alpha"]}`); err == nil {
		t.Error("import with projects must fail on corrupt projects.json")
	}
	if _, err := importLine(`{"type":"session","title":"W","workspace_names":["wsa"]}`); err == nil {
		t.Error("import with workspace_names must fail on corrupt workspaces.json")
	}
}
