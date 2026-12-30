package storage

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestProjectsCRUDAndValidation(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	store := New(dir)
	projA := t.TempDir()
	projB := t.TempDir()
	if err := os.Mkdir(filepath.Join(projA, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}

	// валидация имени и путей (человекочитаемые имена: буквы/цифры/пробелы и _ . - ( ) + , & ')
	for _, bad := range []string{"", "   ", "../evil", "-lead", ".dot", "_lead", "a..b", "a/b", "a\\b", "a:b", "a*b", "a?b", "a<b", "a>b", "a|b", "a\"b", "bad\x01name", strings.Repeat("a", 101)} {
		if _, err := store.AddProject(Project{Name: bad, Paths: []string{projA}}); err == nil {
			t.Errorf("имя %q должно быть отклонено", bad)
		}
	}
	if _, err := store.AddProject(Project{Name: "nopath"}); err == nil {
		t.Error("проект без --path должен быть отклонён")
	}
	if _, err := store.AddProject(Project{Name: "missing", Paths: []string{filepath.Join(t.TempDir(), "nope")}}); err == nil {
		t.Error("несуществующая папка должна быть отклонена")
	}
	file := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddProject(Project{Name: "file", Paths: []string{file}}); err == nil {
		t.Error("файл вместо папки должен быть отклонён")
	}

	created, err := store.AddProject(Project{Name: "core", Description: "Core project", Paths: []string{projA, projB, projA}})
	if err != nil {
		t.Fatalf("AddProject: %v", err)
	}
	if created.Name != "core" || created.Description != "Core project" || len(created.Paths) != 2 || created.Paths[0] != projA || created.Paths[1] != projB {
		t.Errorf("created = %+v", created)
	}
	if created.VCS != "git" {
		t.Errorf("VCS должен определиться как git: %q", created.VCS)
	}
	if created.CreatedAt == "" || created.CreatedAt != created.UpdatedAt {
		t.Errorf("timestamps = %+v", created)
	}
	if _, err := store.AddProject(Project{Name: "core", Paths: []string{projA}}); err == nil {
		t.Error("дубликат имени должен быть ошибкой")
	}
	if _, err := store.AddProject(Project{Name: "plain", Paths: []string{projB}}); err != nil {
		t.Fatal(err)
	}

	projects, err := store.ListProjects()
	if err != nil || len(projects) != 2 || projects[0].Name != "core" || projects[1].Name != "plain" {
		t.Fatalf("ListProjects = %+v, %v", projects, err)
	}
	if projects[1].VCS != "unknown" {
		t.Errorf("VCS plain = %q", projects[1].VCS)
	}
	got, err := store.GetProject("core")
	if err != nil || got == nil || got.Description != "Core project" || len(got.Paths) != 2 {
		t.Fatalf("GetProject = %+v, %v", got, err)
	}
	if missing, err := store.GetProject("nope"); err != nil || missing != nil {
		t.Fatalf("missing = %+v, %v", missing, err)
	}

	// атомарность: projects.json есть, tmp-файлов нет
	entries, _ := os.ReadDir(dir)
	foundProjectsFile := false
	for _, e := range entries {
		if e.Name() == "projects.json" {
			foundProjectsFile = true
		}
		if strings.Contains(e.Name(), ".tmp-") {
			t.Errorf("остался tmp %s", e.Name())
		}
	}
	if !foundProjectsFile {
		t.Error("projects.json не создан")
	}

	removed, err := store.RemoveProject("core")
	if err != nil || !removed {
		t.Fatalf("RemoveProject = %v, %v", removed, err)
	}
	if again, err := store.RemoveProject("core"); err != nil || again {
		t.Errorf("повторное удаление = %v, %v", again, err)
	}
	projects, _ = store.ListProjects()
	if len(projects) != 1 || projects[0].Name != "plain" {
		t.Errorf("после удаления = %+v", projects)
	}
}

func TestConcurrentStoresShareMutex(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	const n = 20
	dirs := make([]string, n)
	for i := range dirs {
		dirs[i] = t.TempDir()
	}
	var wg sync.WaitGroup
	errCh := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			// отдельный экземпляр Store на горутину: мьютекс должен быть общим по dataDir
			if _, err := New(dataDir).AddProject(Project{Name: fmt.Sprintf("proj%02d", i), Paths: []string{dirs[i]}}); err != nil {
				errCh <- err
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("AddProject: %v", err)
	}
	projects, err := New(dataDir).ListProjects()
	if err != nil || len(projects) != n {
		t.Fatalf("потеряны проекты при конкурентной записи: %d из %d (%v)", len(projects), n, err)
	}

	// конкурентное создание задач
	errCh = make(chan error, 10)
	var wgTasks sync.WaitGroup
	for i := 0; i < 10; i++ {
		wgTasks.Add(1)
		go func(i int) {
			defer wgTasks.Done()
			if _, err := New(dataDir).CreateTask(Task{Title: fmt.Sprintf("task %d", i)}); err != nil {
				errCh <- err
			}
		}(i)
	}
	wgTasks.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("CreateTask: %v", err)
	}
	tasks, _ := New(dataDir).ListTasks()
	if len(tasks) != 10 {
		t.Fatalf("потеряны задачи при конкурентной записи: %d", len(tasks))
	}

	// конкурентный read-modify-write одной задачи (session_ids) из разных экземпляров
	taskID := tasks[0].ID
	sessions := make([]Session, 10)
	for i := range sessions {
		s, err := New(dataDir).CreateSession(fmt.Sprintf("s%d", i), "orchestrator", "")
		if err != nil {
			t.Fatal(err)
		}
		sessions[i] = s
	}
	errCh = make(chan error, 10)
	var wgSessions sync.WaitGroup
	for i := range sessions {
		wgSessions.Add(1)
		go func(i int) {
			defer wgSessions.Done()
			if err := New(dataDir).AddTaskSession(taskID, sessions[i].ID); err != nil {
				errCh <- err
			}
		}(i)
	}
	wgSessions.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("AddTaskSession: %v", err)
	}
	got, _ := New(dataDir).GetTask(taskID)
	if got == nil || len(got.SessionIDs) != 10 {
		t.Fatalf("потеряны session_ids при конкурентной записи: %+v", got)
	}
}

func TestTasksCRUDProjectsAndSessions(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	store := New(dataDir)
	proj := t.TempDir()
	if _, err := store.AddProject(Project{Name: "alpha", Paths: []string{proj}}); err != nil {
		t.Fatal(err)
	}

	if _, err := store.CreateTask(Task{Title: "  "}); err == nil {
		t.Error("задача без title должна быть отклонена")
	}
	if _, err := store.CreateTask(Task{Title: "t", Projects: []string{"ghost"}}); err == nil || !strings.Contains(err.Error(), "ghost") {
		t.Errorf("неизвестный проект: %v", err)
	}
	if _, err := store.CreateTask(Task{Title: "t", Status: "weird"}); err == nil {
		t.Error("некорректный статус должен быть отклонён")
	}

	task, err := store.CreateTask(Task{
		Title:       "Analyze repo",
		Description: "Read the code and write a report",
		Source:      "file",
		SourceRef:   "/tmp/task.txt",
		Projects:    []string{"alpha", "alpha"},
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if task.ID == "" || task.Status != TaskStatusOpen || len(task.Projects) != 1 || task.Projects[0] != "alpha" || task.Source != "file" || task.SourceRef != "/tmp/task.txt" {
		t.Errorf("task = %+v", task)
	}
	if task.CreatedAt == "" || task.SessionIDs == nil || len(task.SessionIDs) != 0 {
		t.Errorf("task meta = %+v", task)
	}

	got, err := store.GetTask(task.ID)
	if err != nil || got == nil || got.Title != "Analyze repo" || got.Description != "Read the code and write a report" {
		t.Fatalf("GetTask = %+v, %v", got, err)
	}
	if missing, err := store.GetTask("deadbeef"); err != nil || missing != nil {
		t.Fatalf("missing task = %+v, %v", missing, err)
	}
	if _, err := store.GetTask("../evil"); err != nil {
		t.Errorf("опасный id не должен падать: %v", err)
	}

	// SetTaskProjects: валидация и отвязка
	if _, err := store.SetTaskProjects(task.ID, []string{"ghost"}); err == nil {
		t.Error("SetTaskProjects с неизвестным проектом должен быть ошибкой")
	}
	detached, err := store.SetTaskProjects(task.ID, []string{})
	if err != nil || detached == nil || detached.Projects == nil || len(detached.Projects) != 0 {
		t.Errorf("отвязка проектов: %+v, %v", detached, err)
	}
	reattached, err := store.SetTaskProjects(task.ID, []string{"alpha"})
	if err != nil || len(reattached.Projects) != 1 {
		t.Errorf("привязка проектов: %+v, %v", reattached, err)
	}
	if _, err := store.SetTaskProjects("missing", []string{}); err == nil {
		t.Error("SetTaskProjects для несуществующей задачи должен быть ошибкой")
	}

	// сессии и TaskForSession (включая субагента)
	parent, err := store.CreateSessionWithTask("root", "orchestrator", "", task.ID)
	if err != nil || parent.TaskID != task.ID {
		t.Fatalf("CreateSessionWithTask = %+v, %v", parent, err)
	}
	if err := store.AddTaskSession(task.ID, parent.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.AddTaskSession(task.ID, parent.ID); err != nil {
		t.Fatal(err)
	}
	child, _ := store.CreateSession("child", "worker", parent.ID)
	grand, _ := store.CreateSession("grand", "reviewer", child.ID)
	if err := store.AddTaskSession(task.ID, child.ID); err != nil {
		t.Fatal(err)
	}
	taskAfter, _ := store.GetTask(task.ID)
	if len(taskAfter.SessionIDs) != 2 || taskAfter.SessionIDs[0] != parent.ID || taskAfter.SessionIDs[1] != child.ID {
		t.Errorf("session_ids = %v", taskAfter.SessionIDs)
	}

	for name, sid := range map[string]string{"parent": parent.ID, "child": child.ID, "grand": grand.ID} {
		found, _, err := store.TaskForSession(sid)
		if err != nil || found == nil || found.ID != task.ID {
			t.Errorf("%s: TaskForSession = %+v, %v", name, found, err)
		}
	}
	orphan, _ := store.CreateSession("orphan", "orchestrator", "")
	if found, _, err := store.TaskForSession(orphan.ID); err != nil || found != nil {
		t.Errorf("сессия без задачи: %+v, %v", found, err)
	}

	// UpdateTask
	taskAfter.Status = TaskStatusInProgress
	taskAfter.Title = "Analyze repo (updated)"
	if err := store.UpdateTask(*taskAfter); err != nil {
		t.Fatalf("UpdateTask: %v", err)
	}
	updated, _ := store.GetTask(task.ID)
	if updated.Status != TaskStatusInProgress || updated.Title != "Analyze repo (updated)" {
		t.Errorf("updated = %+v", updated)
	}
	if err := store.UpdateTask(Task{ID: "missing", Title: "x", Status: TaskStatusOpen}); err == nil {
		t.Error("UpdateTask несуществующей задачи должен быть ошибкой")
	}

	// список задач
	if _, err := store.CreateTask(Task{Title: "second", Source: "manual"}); err != nil {
		t.Fatal(err)
	}
	tasks, err := store.ListTasks()
	if err != nil || len(tasks) != 2 {
		t.Fatalf("ListTasks = %d, %v", len(tasks), err)
	}
	// временных файлов нет
	entries, _ := os.ReadDir(filepath.Join(dataDir, "tasks"))
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Errorf("остался tmp %s", e.Name())
		}
	}
}
