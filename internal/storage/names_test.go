package storage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProjectsHumanReadableNames(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	store := New(filepath.Join(t.TempDir(), "data"))
	dir := t.TempDir()
	for _, tc := range []struct{ in, want string }{
		{"My Project", "My Project"},
		{"Работа", "Работа"},
		{"  my   proj  ", "my proj"},
		{"v1.2", "v1.2"},
		{"UPPER", "UPPER"},
		{"Project (Alpha) + Beta, & Co's - _ .", "Project (Alpha) + Beta, & Co's - _ ."},
		{strings.Repeat("я", 100), strings.Repeat("я", 100)},
		{"a" + strings.Repeat("b", 99), "a" + strings.Repeat("b", 99)},
		{"core-1_x", "core-1_x"}, // старый slug остаётся валидным
	} {
		created, err := store.AddProject(Project{Name: tc.in, Paths: []string{dir}})
		if err != nil || created.Name != tc.want {
			t.Fatalf("AddProject(%q) = %+v, %v; want name %q", tc.in, created, err, tc.want)
		}
	}
	if _, err := store.AddProject(Project{Name: strings.Repeat("я", 101), Paths: []string{dir}}); err == nil {
		t.Error("101-rune project name must be rejected")
	}
	// Дубликаты сравниваются без учёта регистра (и с нормализацией пробелов).
	for _, dup := range []string{"my project", "MY PROJ", "работа", "upper", "CORE-1_X"} {
		_, err := store.AddProject(Project{Name: dup, Paths: []string{dir}})
		if err == nil {
			t.Errorf("case-insensitive duplicate %q must be rejected", dup)
			continue
		}
		if !strings.Contains(err.Error(), "already exists") {
			t.Errorf("duplicate %q error = %q, want 'already exists'", dup, err.Error())
		}
	}
	// Поиск без учёта регистра и с нормализацией пробелов.
	if got, err := store.GetProject("my project"); err != nil || got == nil || got.Name != "My Project" {
		t.Fatalf("GetProject(my project) = %+v, %v", got, err)
	}
	if got, err := store.GetProject("  MY   PROJECT  "); err != nil || got == nil || got.Name != "My Project" {
		t.Fatalf("GetProject(normalized) = %+v, %v", got, err)
	}
	if missing, err := store.GetProject("nope"); err != nil || missing != nil {
		t.Fatalf("GetProject(nope) = %+v, %v", missing, err)
	}
}

func TestProjectsRenameCaseAndReferences(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	store := New(filepath.Join(t.TempDir(), "data"))
	dir := t.TempDir()
	if _, err := store.AddProject(Project{Name: "My Project", Paths: []string{dir}}); err != nil {
		t.Fatal(err)
	}
	session, err := store.CreateSession("s", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionProjects(session.ID, []string{"my project"}); err != nil {
		t.Fatal(err)
	}
	task, err := store.CreateTask(Task{Title: "t", Projects: []string{"my project"}})
	if err != nil {
		t.Fatal(err)
	}

	// Тот же имя (в другом регистре) — без изменений.
	if same, err := store.RenameProject("my project", "My Project"); err != nil || same.Name != "My Project" {
		t.Fatalf("same-name rename = %+v, %v", same, err)
	}
	// Смена только регистра разрешена и обновляет ссылки.
	renamed, err := store.RenameProject("MY PROJECT", "MY PROJECT")
	if err != nil || renamed.Name != "MY PROJECT" {
		t.Fatalf("case-only rename = %+v, %v", renamed, err)
	}
	if got, _ := store.GetSession(session.ID); got == nil || len(got.Projects) != 1 || got.Projects[0] != "MY PROJECT" {
		t.Fatalf("session after case-only rename = %+v", got)
	}
	if got, _ := store.GetTask(task.ID); got == nil || len(got.Projects) != 1 || got.Projects[0] != "MY PROJECT" {
		t.Fatalf("task after case-only rename = %+v", got)
	}
	// Переименование в человекочитаемое имя (с нормализацией пробелов).
	renamed, err = store.RenameProject("my project", "  Новое   имя (2) ")
	if err != nil || renamed.Name != "Новое имя (2)" {
		t.Fatalf("rename to human-readable = %+v, %v", renamed, err)
	}
	if got, _ := store.GetSession(session.ID); got == nil || len(got.Projects) != 1 || got.Projects[0] != "Новое имя (2)" {
		t.Fatalf("session after rename = %+v", got)
	}
	if got, _ := store.GetTask(task.ID); got == nil || len(got.Projects) != 1 || got.Projects[0] != "Новое имя (2)" {
		t.Fatalf("task after rename = %+v", got)
	}
	// Дубликат по регистру.
	if _, err := store.AddProject(Project{Name: "Другой", Paths: []string{dir}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RenameProject("Новое имя (2)", "другой"); err == nil {
		t.Error("case-insensitive duplicate rename must be rejected")
	}
	if _, err := store.RenameProject("nope", "x"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("missing old project = %v", err)
	}
	if _, err := store.RenameProject("Новое имя (2)", "Bad/Name"); err == nil || !strings.Contains(err.Error(), "invalid project name") {
		t.Errorf("invalid new name = %v", err)
	}
}

func TestProjectLinkValidationCanonicalizes(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	store := New(filepath.Join(t.TempDir(), "data"))
	dir := t.TempDir()
	for _, name := range []string{"My Project", "Другой", "Архивный"} {
		if _, err := store.AddProject(Project{Name: name, Paths: []string{dir}}); err != nil {
			t.Fatal(err)
		}
	}
	session, err := store.CreateSession("s", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.SetSessionProjects(session.ID, []string{"my project", "MY PROJECT"})
	if err != nil || len(got.Projects) != 1 || got.Projects[0] != "My Project" {
		t.Fatalf("SetSessionProjects canonical = %+v, %v", got, err)
	}
	if got, err := store.AddSessionProject(session.ID, "my project"); err != nil || len(got.Projects) != 1 || got.Projects[0] != "My Project" {
		t.Fatalf("AddSessionProject idempotent = %+v, %v", got, err)
	}
	if got, err := store.AddSessionProject(session.ID, "другой"); err != nil || len(got.Projects) != 2 || got.Projects[1] != "Другой" {
		t.Fatalf("AddSessionProject canonical = %+v, %v", got, err)
	}
	if got, removed, err := store.RemoveSessionProject(session.ID, "my PROJECT"); err != nil || !removed || len(got.Projects) != 1 || got.Projects[0] != "Другой" {
		t.Fatalf("RemoveSessionProject case-insensitive = %+v, %v, %v", got, removed, err)
	}
	task, err := store.CreateTask(Task{Title: "t"})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := store.SetTaskProjects(task.ID, []string{"другой", "MY PROJECT"}); err != nil || len(got.Projects) != 2 || got.Projects[0] != "Другой" || got.Projects[1] != "My Project" {
		t.Fatalf("SetTaskProjects canonical = %+v, %v", got, err)
	}
	// Архивный проект: существующая ссылка (даже в другом регистре) допустима, новая — нет.
	if _, err := store.SetSessionProject(session.ID, "Архивный"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetProjectArchived("архивный", true); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionProjects(session.ID, []string{"архивный", "My Project"}); err != nil {
		t.Fatalf("keeping archived link (different case) = %v", err)
	}
	other, err := store.CreateSession("s2", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionProjects(other.ID, []string{"АРХИВНЫЙ"}); err == nil || !strings.Contains(err.Error(), "archived") {
		t.Errorf("new link to archived project = %v", err)
	}
	if got, err := store.GetProject("АРХИВНЫЙ"); err != nil || got == nil || !got.Archived {
		t.Fatalf("GetProject case-insensitive archived = %+v, %v", got, err)
	}
}

// TestRemoveSessionLinksNormalizeWhitespace: удаление привязанного имени с
// лишними/схлопнутыми пробелами работает так же, как добавление (normalizeDisplayName).
func TestRemoveSessionLinksNormalizeWhitespace(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	store := New(filepath.Join(t.TempDir(), "data"))
	if _, err := store.AddProject(Project{Name: "My Project", Paths: []string{t.TempDir()}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkspace(Workspace{Name: "My Space", Path: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	session, err := store.CreateSession("s", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionProjects(session.ID, []string{"My Project"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionWorkspaceNames(session.ID, []string{"My Space"}); err != nil {
		t.Fatal(err)
	}
	if got, removed, err := store.RemoveSessionProject(session.ID, "my  project"); err != nil || !removed || len(got.Projects) != 0 {
		t.Fatalf("RemoveSessionProject(normalized) = %+v, %v, %v", got, removed, err)
	}
	if got, removed, err := store.RemoveSessionWorkspaceName(session.ID, "my  space"); err != nil || !removed || len(got.WorkspaceNames) != 0 {
		t.Fatalf("RemoveSessionWorkspaceName(normalized) = %+v, %v, %v", got, removed, err)
	}
}

// TestRenameReplacesCaseVariantReferences: переименование проекта обновляет
// ссылки в сессии и задаче, даже если в файлах они записаны в другом регистре.
func TestRenameReplacesCaseVariantReferences(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	store := New(filepath.Join(t.TempDir(), "data"))
	dir := t.TempDir()
	if _, err := store.AddProject(Project{Name: "My Project", Paths: []string{dir}}); err != nil {
		t.Fatal(err)
	}
	session, err := store.CreateSession("s", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	session.Projects = []string{"my project"}
	session.Project = ""
	if err := store.UpdateSession(session); err != nil {
		t.Fatal(err)
	}
	task, err := store.CreateTask(Task{Title: "t"})
	if err != nil {
		t.Fatal(err)
	}
	taskPath := filepath.Join(store.tasksDir(), task.ID+".json")
	data, err := os.ReadFile(taskPath)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	raw["projects"] = []string{"my project"}
	if data, err = json.Marshal(raw); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(taskPath, data, 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := store.RenameProject("My Project", "Renamed"); err != nil {
		t.Fatal(err)
	}
	if got, err := store.GetSession(session.ID); err != nil || got == nil || len(got.Projects) != 1 || got.Projects[0] != "Renamed" {
		t.Fatalf("session after rename = %+v, %v", got, err)
	}
	if got, err := store.GetTask(task.ID); err != nil || got == nil || len(got.Projects) != 1 || got.Projects[0] != "Renamed" {
		t.Fatalf("task after rename = %+v, %v", got, err)
	}
}
