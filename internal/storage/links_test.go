package storage

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestFavoritesCRUD(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	store := New(dataDir)
	dirA := t.TempDir()
	dirB := t.TempDir()
	file := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	empty, err := store.ListFavorites()
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty favorites = %v, %v", empty, err)
	}
	if _, err := store.AddFavorite(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("несуществующий путь должен быть отклонён")
	}
	if _, err := store.AddFavorite(file); err == nil {
		t.Error("файл должен быть отклонён")
	}
	if got, err := store.AddFavorite(dirB); err != nil || got != dirB {
		t.Fatalf("AddFavorite(B) = %q, %v", got, err)
	}
	if got, err := store.AddFavorite(dirA); err != nil || got != dirA {
		t.Fatalf("AddFavorite(A) = %q, %v", got, err)
	}
	if got, err := store.AddFavorite(dirA); err != nil || got != dirA {
		t.Fatalf("повторное AddFavorite(A) = %q, %v", got, err)
	}
	list, err := store.ListFavorites()
	if err != nil || len(list) != 2 {
		t.Fatalf("favorites = %v, %v", list, err)
	}
	if strings.ToLower(list[0]) > strings.ToLower(list[1]) {
		t.Errorf("favorites не отсортированы: %v", list)
	}

	// Remove по другому написанию регистра/пути, каталога уже нет
	dirC := filepath.Join(t.TempDir(), "gone")
	if err := os.Mkdir(dirC, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddFavorite(dirC); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(dirC); err != nil {
		t.Fatal(err)
	}
	removePath := dirC
	if runtime.GOOS == "windows" {
		removePath = strings.ToUpper(dirC)
	}
	removed, err := store.RemoveFavorite(removePath)
	if err != nil || !removed {
		t.Fatalf("RemoveFavorite = %v, %v", removed, err)
	}
	if removed, err := store.RemoveFavorite(dirC); err != nil || removed {
		t.Fatalf("повторный RemoveFavorite = %v, %v", removed, err)
	}
	list, err = store.ListFavorites()
	if err != nil || len(list) != 2 {
		t.Fatalf("favorites после удаления = %v, %v", list, err)
	}
	for _, item := range list {
		if sameProjectPath(item, dirC) {
			t.Errorf("удалённый путь остался: %v", list)
		}
	}

	if err := os.WriteFile(filepath.Join(dataDir, "favorites.json"), []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ListFavorites(); err == nil {
		t.Error("повреждённый favorites.json должен давать ошибку")
	}
}

func TestSessionWorkspacesAndProjectLinks(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	store := New(dataDir)
	dirA := t.TempDir()
	dirB := t.TempDir()
	session, err := store.CreateSession("links", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := store.SetSessionWorkspaces("nope", []string{dirA}); err == nil {
		t.Error("несуществующая сессия должна давать ошибку")
	}
	if _, err := store.SetSessionWorkspaces(session.ID, []string{filepath.Join(t.TempDir(), "missing")}); err == nil {
		t.Error("несуществующая директория должна быть отклонена")
	}
	dupA := dirA
	if runtime.GOOS == "windows" {
		dupA = strings.ToUpper(dirA)
	}
	updated, err := store.SetSessionWorkspaces(session.ID, []string{dirB, dirA, dupA})
	if err != nil {
		t.Fatal(err)
	}
	if len(updated.Workspaces) != 2 || !sameProjectPath(updated.Workspaces[0], dirB) || !sameProjectPath(updated.Workspaces[1], dirA) {
		t.Fatalf("workspaces = %v", updated.Workspaces)
	}

	added, err := store.AddSessionWorkspace(session.ID, dirA)
	if err != nil || len(added.Workspaces) != 2 {
		t.Fatalf("идемпотентный Add = %v, %v", added.Workspaces, err)
	}
	added, err = store.AddSessionWorkspace(session.ID, dirB)
	if err != nil || len(added.Workspaces) != 2 {
		t.Fatalf("дубль Add = %v, %v", added.Workspaces, err)
	}
	removedPath := dirA
	if runtime.GOOS == "windows" {
		removedPath = strings.ToUpper(dirA)
	}
	afterRemove, removed, err := store.RemoveSessionWorkspace(session.ID, removedPath)
	if err != nil || !removed || len(afterRemove.Workspaces) != 1 || !sameProjectPath(afterRemove.Workspaces[0], dirB) {
		t.Fatalf("Remove = %v, %v, %v", afterRemove.Workspaces, removed, err)
	}
	afterRemove, removed, err = store.RemoveSessionWorkspace(session.ID, dirA)
	if err != nil || removed || len(afterRemove.Workspaces) != 1 {
		t.Fatalf("повторный Remove = %v, %v, %v", afterRemove.Workspaces, removed, err)
	}
	cleared, err := store.SetSessionWorkspaces(session.ID, nil)
	if err != nil || len(cleared.Workspaces) != 0 {
		t.Fatalf("clear = %v, %v", cleared.Workspaces, err)
	}

	if _, err := store.AddProject(Project{Name: "core", Paths: []string{dirA, dirB}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionProject(session.ID, "missing"); err == nil {
		t.Error("неизвестный проект должен быть отклонён")
	}
	linked, err := store.SetSessionProject(session.ID, "core")
	if err != nil || linked.Project != "core" || linked.UpdatedAt == session.UpdatedAt {
		t.Fatalf("SetSessionProject = %+v, %v", linked, err)
	}
	detached, err := store.SetSessionProject(session.ID, "")
	if err != nil || detached.Project != "" {
		t.Fatalf("detach project = %+v, %v", detached, err)
	}
}

func TestSessionTaskLinksAndTracker(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	store := New(dataDir)
	dirA := t.TempDir()
	dirB := t.TempDir()
	dirC := t.TempDir()
	if _, err := store.AddProject(Project{Name: "alpha", Paths: []string{dirA, dirB}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddProject(Project{Name: "beta", Paths: []string{dirC}}); err != nil {
		t.Fatal(err)
	}
	session, err := store.CreateSession("task links", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := store.SetSessionTask(session.ID, "missing"); err == nil {
		t.Error("несуществующая задача должна быть отклонена")
	}
	task, err := store.CreateTask(Task{Title: "Existing", Projects: []string{"beta"}})
	if err != nil {
		t.Fatal(err)
	}
	linked, err := store.SetSessionTask(session.ID, task.ID)
	if err != nil || linked.TaskID != task.ID {
		t.Fatalf("SetSessionTask = %+v, %v", linked, err)
	}
	gotTask, err := store.GetTask(task.ID)
	if err != nil || len(gotTask.SessionIDs) != 1 || gotTask.SessionIDs[0] != session.ID {
		t.Fatalf("task session ids = %+v, %v", gotTask, err)
	}
	if _, err := store.SetSessionTask(session.ID, task.ID); err != nil {
		t.Fatal(err)
	}
	gotTask, _ = store.GetTask(task.ID)
	if len(gotTask.SessionIDs) != 1 {
		t.Errorf("дубль session id в задаче: %v", gotTask.SessionIDs)
	}
	detached, err := store.SetSessionTask(session.ID, "")
	if err != nil || detached.TaskID != "" {
		t.Fatalf("detach task = %+v, %v", detached, err)
	}
	if still, _ := store.GetTask(task.ID); still == nil || len(still.SessionIDs) != 0 {
		t.Errorf("задача должна остаться без сессии после отвязки: %+v", still)
	}

	// перепривязка к другой задаче: из старой сессия убирается, в новую добавляется
	otherTask, err := store.CreateTask(Task{Title: "Second"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionTask(session.ID, task.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionTask(session.ID, otherTask.ID); err != nil {
		t.Fatal(err)
	}
	oldReloaded, _ := store.GetTask(task.ID)
	if oldReloaded == nil || len(oldReloaded.SessionIDs) != 0 {
		t.Errorf("старая задача содержит сессию после перепривязки: %+v", oldReloaded)
	}
	newReloaded, _ := store.GetTask(otherTask.ID)
	if newReloaded == nil || len(newReloaded.SessionIDs) != 1 || newReloaded.SessionIDs[0] != session.ID {
		t.Errorf("новая задача не содержит сессию: %+v", newReloaded)
	}
	if _, err := store.SetSessionTask(session.ID, otherTask.ID); err != nil {
		t.Fatal(err)
	}
	newReloaded, _ = store.GetTask(otherTask.ID)
	if len(newReloaded.SessionIDs) != 1 {
		t.Errorf("идемпотентная привязка продублировала сессию: %v", newReloaded.SessionIDs)
	}
	if _, err := store.SetSessionTask(session.ID, ""); err != nil {
		t.Fatal(err)
	}

	if _, err := store.SetSessionTrackerTask(session.ID, "", "R-1", "t", ""); err == nil {
		t.Error("пустой source должен быть отклонён")
	}
	if _, err := store.SetSessionTrackerTask(session.ID, "redmine", " ", "t", ""); err == nil {
		t.Error("пустой ref должен быть отклонён")
	}
	tracker, err := store.SetSessionTrackerTask(session.ID, "Redmine", "R-1", "Fix bug", "desc")
	if err != nil {
		t.Fatal(err)
	}
	if tracker.Title != "Fix bug" || tracker.Source != "Redmine" || tracker.SourceRef != "R-1" || tracker.Description != "desc" || tracker.Status != TaskStatusOpen || len(tracker.Projects) != 0 {
		t.Fatalf("tracker = %+v", tracker)
	}
	if len(tracker.SessionIDs) != 1 || tracker.SessionIDs[0] != session.ID {
		t.Fatalf("tracker sessions = %v", tracker.SessionIDs)
	}
	reloaded, err := store.GetSession(session.ID)
	if err != nil || reloaded.TaskID != tracker.ID {
		t.Fatalf("session task id = %+v, %v", reloaded, err)
	}

	// повторное использование: Source сравнивается без учёта регистра, пустые title/description сохраняют старые
	reused, err := store.SetSessionTrackerTask(session.ID, "redmine", "R-1", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if reused.ID != tracker.ID || reused.Title != "Fix bug" || reused.Description != "desc" {
		t.Fatalf("reused = %+v", reused)
	}
	updated, err := store.SetSessionTrackerTask(session.ID, "REDMINE", "R-1", "New title", "new desc")
	if err != nil {
		t.Fatal(err)
	}
	if updated.ID != tracker.ID || updated.Title != "New title" || updated.Description != "new desc" {
		t.Fatalf("updated = %+v", updated)
	}
	// новая задача без title получает ref; старая задача трекера теряет сессию
	other, err := store.SetSessionTrackerTask(session.ID, "jira", "J-2", "", "")
	if err != nil || other.Title != "J-2" || other.ID == tracker.ID {
		t.Fatalf("new tracker = %+v, %v", other, err)
	}
	oldTracker, _ := store.GetTask(tracker.ID)
	if oldTracker == nil || len(oldTracker.SessionIDs) != 0 {
		t.Errorf("старая задача трекера содержит сессию после перепривязки: %+v", oldTracker)
	}
}

func TestEffectiveLinks(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	dirA := t.TempDir()
	dirB := t.TempDir()
	dirC := t.TempDir()
	if _, err := store.AddProject(Project{Name: "alpha", Paths: []string{dirA, dirB}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddProject(Project{Name: "beta", Paths: []string{dirB, dirC}}); err != nil {
		t.Fatal(err)
	}
	task, err := store.CreateTask(Task{Title: "task", Projects: []string{"beta", "alpha"}})
	if err != nil {
		t.Fatal(err)
	}
	session, err := store.CreateSession("effective", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionProject(session.ID, "alpha"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionTask(session.ID, task.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionWorkspaces(session.ID, []string{dirC, dirA}); err != nil {
		t.Fatal(err)
	}

	projects, err := store.EffectiveProjects(session.ID)
	if err != nil || len(projects) != 2 || projects[0] != "alpha" || projects[1] != "beta" {
		t.Fatalf("EffectiveProjects = %v, %v", projects, err)
	}
	workspaces, err := store.EffectiveWorkspaces(session.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{dirC, dirA, dirB}
	if len(workspaces) != len(want) {
		t.Fatalf("EffectiveWorkspaces = %v, want %v", workspaces, want)
	}
	for i := range want {
		if !sameProjectPath(workspaces[i], want[i]) {
			t.Fatalf("EffectiveWorkspaces[%d] = %q, want %q (all %v)", i, workspaces[i], want[i], workspaces)
		}
	}
	if missing, err := store.EffectiveProjects("nope"); err != nil || missing != nil {
		t.Fatalf("EffectiveProjects(missing) = %v, %v", missing, err)
	}
	if missing, err := store.EffectiveWorkspaces("nope"); err != nil || missing != nil {
		t.Fatalf("EffectiveWorkspaces(missing) = %v, %v", missing, err)
	}
}

func TestSearchSessions(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	root := t.TempDir()
	parent := filepath.Join(root, "parent")
	child := filepath.Join(parent, "child")
	sibling := filepath.Join(root, "sibling")
	for _, dir := range []string{child, sibling} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.AddProject(Project{Name: "corelib", Paths: []string{child}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddProject(Project{Name: "other", Paths: []string{sibling}}); err != nil {
		t.Fatal(err)
	}

	legacy, err := store.CreateSession("legacy", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	byWS, err := store.CreateSession("by workspace", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionWorkspaces(byWS.ID, []string{parent}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	byProject, err := store.CreateSession("by project", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionProject(byProject.ID, "corelib"); err != nil {
		t.Fatal(err)
	}
	projectTask, err := store.CreateTask(Task{Title: "Project work", Source: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionTask(byProject.ID, projectTask.ID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	trackerTask, err := store.SetSessionTrackerTask(byWS.ID, "redmine", "BUG-42", "Crash on start", "descriptive text")
	if err != nil {
		t.Fatal(err)
	}

	all, err := store.SearchSessions(SessionFilter{})
	if err != nil || len(all) != 3 || all[0].ID != byWS.ID || all[1].ID != byProject.ID || all[2].ID != legacy.ID {
		t.Fatalf("all = %+v, %v", all, err)
	}

	// workspace: точное совпадение, вложенность, несовпадение, регистр на Windows
	matches, err := store.SearchSessions(SessionFilter{Workspace: child})
	if err != nil || len(matches) != 1 || matches[0].ID != byProject.ID {
		t.Fatalf("workspace child via project = %+v, %v", matches, err)
	}
	// запрос parent находит и точное совпадение (byWS), и вложенный child (byProject)
	matches, err = store.SearchSessions(SessionFilter{Workspace: parent})
	if err != nil || len(matches) != 2 {
		t.Fatalf("workspace parent (nested) = %+v, %v", matches, err)
	}
	parentMatched := map[string]bool{}
	for _, m := range matches {
		parentMatched[m.ID] = true
	}
	if !parentMatched[byWS.ID] || !parentMatched[byProject.ID] {
		t.Fatalf("workspace parent matches = %+v", matches)
	}
	if runtime.GOOS == "windows" {
		matches, err = store.SearchSessions(SessionFilter{Workspace: strings.ToUpper(parent)})
		if err != nil || len(matches) != 2 {
			t.Fatalf("workspace case = %+v, %v", matches, err)
		}
	}
	matches, err = store.SearchSessions(SessionFilter{Workspace: sibling})
	if err != nil || len(matches) != 0 {
		t.Fatalf("workspace non-match = %+v, %v", matches, err)
	}

	// project: подстрока без учёта регистра
	matches, err = store.SearchSessions(SessionFilter{Project: "core"})
	if err != nil || len(matches) != 1 || matches[0].ID != byProject.ID {
		t.Fatalf("project substring = %+v, %v", matches, err)
	}

	// task: id, ref, title, source, description
	for _, query := range []string{trackerTask.ID, "bug-42", "CRASH", "REDMINE", "descriptive"} {
		matches, err = store.SearchSessions(SessionFilter{Task: query})
		if err != nil || len(matches) != 1 || matches[0].ID != byWS.ID {
			t.Fatalf("task %q = %+v, %v", query, matches, err)
		}
	}
	matches, err = store.SearchSessions(SessionFilter{Task: "no-such"})
	if err != nil || len(matches) != 0 {
		t.Fatalf("task no match = %+v, %v", matches, err)
	}

	// AND всех полей
	matches, err = store.SearchSessions(SessionFilter{Workspace: parent, Project: "core", Task: "project work"})
	if err != nil || len(matches) != 1 || matches[0].ID != byProject.ID {
		t.Fatalf("AND = %+v, %v", matches, err)
	}
	matches, err = store.SearchSessions(SessionFilter{Workspace: parent, Project: "core", Task: "BUG"})
	if err != nil || len(matches) != 0 {
		t.Fatalf("AND mismatch = %+v, %v", matches, err)
	}
}
