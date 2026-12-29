package storage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProjectRenameUpdatesReferences(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	dirA, dirB, dirC := t.TempDir(), t.TempDir(), t.TempDir()
	for _, p := range []Project{
		{Name: "alpha", Paths: []string{dirA}},
		{Name: "beta", Paths: []string{dirB}},
		{Name: "gamma", Paths: []string{dirC}},
	} {
		if _, err := store.AddProject(p); err != nil {
			t.Fatal(err)
		}
	}
	session, err := store.CreateSession("s", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionProjects(session.ID, []string{"beta", "alpha"}); err != nil {
		t.Fatal(err)
	}
	task, err := store.CreateTask(Task{Title: "t", Projects: []string{"beta", "alpha"}})
	if err != nil {
		t.Fatal(err)
	}

	renamed, err := store.SetProjectArchived("beta", true)
	if err != nil || !renamed.Archived {
		t.Fatalf("archive beta = %+v, %v", renamed, err)
	}
	renamed, err = store.RenameProject("beta", "beta2")
	if err != nil || renamed.Name != "beta2" || !renamed.Archived {
		t.Fatalf("RenameProject = %+v, %v", renamed, err)
	}
	if _, err := store.GetProject("beta"); err != nil {
		t.Fatal(err)
	}
	if old, _ := store.GetProject("beta"); old != nil {
		t.Fatalf("old name still present: %+v", old)
	}
	if got, err := store.GetSession(session.ID); err != nil || got == nil ||
		len(got.Projects) != 2 || got.Projects[0] != "beta2" || got.Projects[1] != "alpha" || got.Project != "beta2" {
		t.Fatalf("session after rename = %+v, %v", got, err)
	}
	if got, err := store.GetTask(task.ID); err != nil || got == nil ||
		len(got.Projects) != 2 || got.Projects[0] != "beta2" || got.Projects[1] != "alpha" {
		t.Fatalf("task after rename = %+v, %v", got, err)
	}

	if _, err := store.RenameProject("beta2", "Bad Name"); err == nil {
		t.Error("invalid new name must be rejected")
	}
	if _, err := store.RenameProject("missing", "other"); err == nil {
		t.Error("missing old project must be rejected")
	}
	if _, err := store.RenameProject("beta2", "alpha"); err == nil {
		t.Error("taken new name must be rejected")
	}
	same, err := store.RenameProject("beta2", "beta2")
	if err != nil || same.Name != "beta2" {
		t.Fatalf("same-name rename = %+v, %v", same, err)
	}
}

func TestProjectDescriptionPathsArchive(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	proj := t.TempDir()
	plain := t.TempDir()
	if err := os.Mkdir(filepath.Join(proj, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	created, err := store.AddProject(Project{Name: "core", Paths: []string{plain}})
	if err != nil || created.VCS != "unknown" {
		t.Fatalf("AddProject = %+v, %v", created, err)
	}

	updated, err := store.SetProjectDescription("core", "  desc  ")
	if err != nil || updated.Description != "desc" || updated.UpdatedAt == created.UpdatedAt {
		t.Fatalf("SetProjectDescription = %+v, %v", updated, err)
	}
	if _, err := store.SetProjectDescription("missing", "x"); err == nil {
		t.Error("missing project description must fail")
	}

	updated, err = store.SetProjectPaths("core", []string{proj, plain, proj})
	if err != nil || len(updated.Paths) != 2 || !sameProjectPath(updated.Paths[0], proj) || updated.VCS != "git" {
		t.Fatalf("SetProjectPaths = %+v, %v", updated, err)
	}
	if _, err := store.SetProjectPaths("core", nil); err == nil {
		t.Error("empty paths must be rejected")
	}
	if _, err := store.SetProjectPaths("core", []string{filepath.Join(t.TempDir(), "nope")}); err == nil {
		t.Error("missing path must be rejected")
	}
	if _, err := store.SetProjectPaths("missing", []string{proj}); err == nil {
		t.Error("missing project paths must fail")
	}

	archived, err := store.SetProjectArchived("core", true)
	if err != nil || !archived.Archived {
		t.Fatalf("archive = %+v, %v", archived, err)
	}
	unarchived, err := store.SetProjectArchived("core", false)
	if err != nil || unarchived.Archived {
		t.Fatalf("unarchive = %+v, %v", unarchived, err)
	}
	if _, err := store.SetProjectArchived("missing", true); err == nil {
		t.Error("missing project archive must fail")
	}
}

func TestRemoveProjectInUseGuard(t *testing.T) {
	t.Setenv("ARES_LANG", "en") // тексты ошибок локализованы по окружению процесса
	store := New(filepath.Join(t.TempDir(), "data"))
	dirA, dirB, dirC := t.TempDir(), t.TempDir(), t.TempDir()
	for _, p := range []Project{
		{Name: "by-session", Paths: []string{dirA}},
		{Name: "by-task", Paths: []string{dirB}},
		{Name: "unused", Paths: []string{dirC}},
	} {
		if _, err := store.AddProject(p); err != nil {
			t.Fatal(err)
		}
	}
	session, err := store.CreateSession("s", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionProject(session.ID, "by-session"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateTask(Task{Title: "t", Projects: []string{"by-task"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RemoveProject("by-session"); err == nil || !strings.Contains(err.Error(), "archive") {
		t.Fatalf("session-linked removal = %v", err)
	}
	if _, err := store.RemoveProject("by-task"); err == nil || !strings.Contains(err.Error(), "archive") {
		t.Fatalf("task-linked removal = %v", err)
	}
	if removed, err := store.RemoveProject("unused"); err != nil || !removed {
		t.Fatalf("unused removal = %v, %v", removed, err)
	}
	if removed, err := store.RemoveProject("unused"); err != nil || removed {
		t.Fatalf("repeat removal = %v, %v", removed, err)
	}
}

func TestArchivedProjectLinkRules(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	dirA, dirB := t.TempDir(), t.TempDir()
	if _, err := store.AddProject(Project{Name: "old", Paths: []string{dirA}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddProject(Project{Name: "fresh", Paths: []string{dirB}}); err != nil {
		t.Fatal(err)
	}
	session, err := store.CreateSession("s", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionProject(session.ID, "old"); err != nil {
		t.Fatal(err)
	}
	task, err := store.CreateTask(Task{Title: "t", Projects: []string{"old"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetProjectArchived("old", true); err != nil {
		t.Fatal(err)
	}

	// existing links keep working on update/set
	if _, err := store.SetSessionProjects(session.ID, []string{"old", "fresh"}); err != nil {
		t.Fatalf("SetSessionProjects with already linked archived = %v", err)
	}
	if _, err := store.AddSessionProject(session.ID, "fresh"); err != nil {
		t.Fatalf("AddSessionProject active = %v", err)
	}
	if err := store.UpdateTask(task); err != nil {
		t.Fatalf("UpdateTask keeping archived = %v", err)
	}
	if _, err := store.SetTaskProjects(task.ID, []string{"old"}); err != nil {
		t.Fatalf("SetTaskProjects keeping archived = %v", err)
	}

	// new links to archived are rejected
	other, err := store.CreateSession("s2", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionProjects(other.ID, []string{"old"}); err == nil {
		t.Error("new session link to archived must fail")
	}
	if _, err := store.AddSessionProject(other.ID, "old"); err == nil {
		t.Error("new session add of archived must fail")
	}
	if _, err := store.CreateTask(Task{Title: "t2", Projects: []string{"old"}}); err == nil {
		t.Error("new task link to archived must fail")
	}
	if _, err := store.SetTaskProjects(task.ID, []string{"old", "ghost"}); err == nil || !strings.Contains(err.Error(), "ghost") {
		t.Errorf("unknown project still reported: %v", err)
	}
}
