package builtin

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/storage"
	"ares/internal/tools"
)

func TestProjectsAndTaskTools(t *testing.T) {
	t.Setenv("ARES_LANG", "en") // язык вывода/ошибок берётся из окружения процесса
	dataDir := filepath.Join(t.TempDir(), "data")
	store := storage.New(dataDir)
	projPath := t.TempDir()
	proj2Path := t.TempDir()
	if _, err := store.AddProject(storage.Project{Name: "core", Description: "Core sources", Paths: []string{projPath}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddProject(storage.Project{Name: "docs", Description: "Docs", Paths: []string{proj2Path}}); err != nil {
		t.Fatal(err)
	}
	task, err := store.CreateTask(storage.Task{Title: "Analyze core", Description: "Check the code", Source: "file", SourceRef: "/tmp/case.txt", Projects: []string{"core"}})
	if err != nil {
		t.Fatal(err)
	}
	parent, _ := store.CreateSessionWithTask("root", "orchestrator", "", task.ID)
	child, _ := store.CreateSession("worker child", "worker", parent.ID)

	toolsList := ProjectsTools()
	list := findTool(t, toolsList, "projects_list")
	get := findTool(t, toolsList, "project_get")
	current := findTool(t, toolsList, "task_current")
	set := findTool(t, toolsList, "task_set_projects")
	ctx := tools.ToolContext{RootDir: t.TempDir(), DataDir: dataDir, KnowledgeDir: filepath.Join(dataDir, "knowledge"), WorkspaceDir: projPath, SessionID: child.ID, Role: "worker"}

	out, err := list.Execute(context.Background(), map[string]any{}, ctx)
	if err != nil || !strings.Contains(out, "core") || !strings.Contains(out, projPath) || !strings.Contains(out, "docs") {
		t.Fatalf("projects_list = %q, %v", out, err)
	}
	out, err = get.Execute(context.Background(), map[string]any{"name": "core"}, ctx)
	if err != nil || !strings.Contains(out, "Core sources") || !strings.Contains(out, projPath) {
		t.Errorf("project_get = %q, %v", out, err)
	}
	if _, err := get.Execute(context.Background(), map[string]any{"name": "missing"}, ctx); err == nil {
		t.Error("project_get несуществующего должен быть ошибкой")
	}
	if _, err := get.Execute(context.Background(), map[string]any{}, ctx); err == nil {
		t.Error("project_get без name должен быть ошибкой")
	}

	// субагент видит задачу корневой сессии
	out, err = current.Execute(context.Background(), map[string]any{}, ctx)
	if err != nil {
		t.Fatalf("task_current: %v", err)
	}
	for _, want := range []string{task.ID, "Analyze core", "file", "/tmp/case.txt", "core", projPath, "Check the code"} {
		if !strings.Contains(out, want) {
			t.Errorf("task_current не содержит %q:\n%s", want, out)
		}
	}
	// сессия без задачи
	orphan, _ := store.CreateSession("orphan", "orchestrator", "")
	orphanCtx := ctx
	orphanCtx.SessionID = orphan.ID
	out, err = current.Execute(context.Background(), map[string]any{}, orphanCtx)
	if err != nil || !strings.Contains(out, "No task is attached") {
		t.Errorf("task_current без задачи = %q, %v", out, err)
	}
	t.Setenv("ARES_LANG", "ru")
	out, err = current.Execute(context.Background(), map[string]any{}, orphanCtx)
	if err != nil || !strings.Contains(out, "К сессии задача не привязана") {
		t.Errorf("task_current без задачи (ru) = %q, %v", out, err)
	}
	t.Setenv("ARES_LANG", "")

	// task_set_projects: worker может переназначить
	out, err = set.Execute(context.Background(), map[string]any{"projects": []any{"docs"}, "reason": "docs are more relevant"}, ctx)
	if err != nil {
		t.Fatalf("task_set_projects: %v", err)
	}
	if !strings.Contains(out, "docs") || !strings.Contains(out, "docs are more relevant") {
		t.Errorf("task_set_projects вывод = %q", out)
	}
	updated, _ := store.GetTask(task.ID)
	if len(updated.Projects) != 1 || updated.Projects[0] != "docs" {
		t.Errorf("проекты задачи = %v", updated.Projects)
	}
	// отвязка всех
	if _, err := set.Execute(context.Background(), map[string]any{"projects": []any{}}, ctx); err != nil {
		t.Fatalf("task_set_projects []: %v", err)
	}
	updated, _ = store.GetTask(task.ID)
	if updated.Projects == nil || len(updated.Projects) != 0 {
		t.Errorf("после отвязки проекты = %#v", updated.Projects)
	}
	// привязка нескольких проектов
	if _, err := set.Execute(context.Background(), map[string]any{"projects": []any{"core", "docs"}}, ctx); err != nil {
		t.Fatalf("task_set_projects несколько: %v", err)
	}
	updated, _ = store.GetTask(task.ID)
	if len(updated.Projects) != 2 || updated.Projects[0] != "core" || updated.Projects[1] != "docs" {
		t.Errorf("проекты = %v", updated.Projects)
	}
	// строгая валидация типа projects: ошибка не меняет задачу
	badProjects := []any{nil, "core", 42.0, map[string]any{"core": true}, []any{"core", 5.0}, []any{"core", nil}, []any{""}, []any{"  "}, []string{"core", ""}}
	for _, bad := range badProjects {
		if _, err := set.Execute(context.Background(), map[string]any{"projects": bad}, ctx); err == nil {
			t.Errorf("projects=%#v должен быть отклонён", bad)
		}
		if updated2, _ := store.GetTask(task.ID); len(updated2.Projects) != 2 || updated2.Projects[0] != "core" || updated2.Projects[1] != "docs" {
			t.Fatalf("после ошибки projects=%#v проекты изменились: %v", bad, updated2.Projects)
		}
	}
	// несуществующий проект
	if _, err := set.Execute(context.Background(), map[string]any{"projects": []any{"ghost"}}, ctx); err == nil {
		t.Error("несуществующий проект должен быть ошибкой")
	}
	// без поля projects
	if _, err := set.Execute(context.Background(), map[string]any{}, ctx); err == nil {
		t.Error("отсутствие projects должно быть ошибкой")
	}
	// reviewer/plan не могут менять задачу (защита в туле)
	for _, role := range []string{"reviewer", "plan"} {
		roCtx := ctx
		roCtx.Role = role
		if _, err := set.Execute(context.Background(), map[string]any{"projects": []any{"core"}}, roCtx); err == nil || !strings.Contains(err.Error(), role) {
			t.Errorf("%s не должен менять задачу: %v", role, err)
		}
	}
	if updated2, _ := store.GetTask(task.ID); len(updated2.Projects) != 2 {
		t.Errorf("после отказа read-only роли проекты изменились: %v", updated2.Projects)
	}
	// сессия без задачи
	if _, err := set.Execute(context.Background(), map[string]any{"projects": []any{"core"}}, orphanCtx); err == nil {
		t.Error("task_set_projects без задачи должен быть ошибкой")
	}
	// без сессии
	noSession := ctx
	noSession.SessionID = ""
	if _, err := current.Execute(context.Background(), map[string]any{}, noSession); err == nil {
		t.Error("task_current без сессии должен быть ошибкой")
	}
	// orchestrator тоже может (матрица: task_set_projects есть у orchestrator)
	orchCtx := ctx
	orchCtx.Role = "orchestrator"
	if _, err := set.Execute(context.Background(), map[string]any{"projects": []any{"core"}}, orchCtx); err != nil {
		t.Errorf("orchestrator task_set_projects: %v", err)
	}
}

func TestArchivedProjectsMarkersAndTaskLinks(t *testing.T) {
	t.Setenv("ARES_LANG", "en") // язык вывода/ошибок берётся из окружения процесса
	dataDir := filepath.Join(t.TempDir(), "data")
	store := storage.New(dataDir)
	corePath, docsPath := t.TempDir(), t.TempDir()
	if _, err := store.AddProject(storage.Project{Name: "core", Paths: []string{corePath}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddProject(storage.Project{Name: "docs", Paths: []string{docsPath}}); err != nil {
		t.Fatal(err)
	}
	linked, err := store.CreateTask(storage.Task{Title: "linked", Source: "manual", Projects: []string{"core"}})
	if err != nil {
		t.Fatal(err)
	}
	linkedSess, _ := store.CreateSessionWithTask("root", "orchestrator", "", linked.ID)
	other, err := store.CreateTask(storage.Task{Title: "other", Source: "manual", Projects: []string{"docs"}})
	if err != nil {
		t.Fatal(err)
	}
	otherSess, _ := store.CreateSessionWithTask("other", "orchestrator", "", other.ID)
	if _, err := store.SetProjectArchived("core", true); err != nil {
		t.Fatal(err)
	}

	toolsList := ProjectsTools()
	list := findTool(t, toolsList, "projects_list")
	get := findTool(t, toolsList, "project_get")
	set := findTool(t, toolsList, "task_set_projects")
	status := findTool(t, toolsList, "task_set_status")
	ctx := tools.ToolContext{RootDir: t.TempDir(), DataDir: dataDir, KnowledgeDir: filepath.Join(dataDir, "knowledge"), SessionID: linkedSess.ID, Role: "worker"}
	otherCtx := ctx
	otherCtx.SessionID = otherSess.ID

	out, err := list.Execute(context.Background(), map[string]any{}, ctx)
	if err != nil || !strings.Contains(out, "- core (archived):") || !strings.Contains(out, "- docs:") || strings.Contains(out, "docs (archived)") {
		t.Errorf("projects_list archived marker = %q, %v", out, err)
	}
	out, err = get.Execute(context.Background(), map[string]any{"name": "core"}, ctx)
	if err != nil || !strings.Contains(out, "core (archived)") {
		t.Errorf("project_get archived marker = %q, %v", out, err)
	}
	// задача, уже привязанная к архивному проекту, обновляется (проекты/статус)
	if out, err := set.Execute(context.Background(), map[string]any{"projects": []any{"core", "docs"}}, ctx); err != nil || !strings.Contains(out, "core (archived)") {
		t.Errorf("task_set_projects с существующей архивной привязкой = %q, %v", out, err)
	}
	if _, err := status.Execute(context.Background(), map[string]any{"status": "in_progress"}, ctx); err != nil {
		t.Errorf("task_set_status при архивной привязке: %v", err)
	}
	// новая привязка архивного проекта отклоняется (en + ru)
	if _, err := set.Execute(context.Background(), map[string]any{"projects": []any{"core"}}, otherCtx); err == nil || !strings.Contains(err.Error(), "archived") {
		t.Errorf("новая привязка архивного проекта (en) = %v", err)
	}
	t.Setenv("ARES_LANG", "ru")
	if _, err := set.Execute(context.Background(), map[string]any{"projects": []any{"core"}}, otherCtx); err == nil || !strings.Contains(err.Error(), "в архиве") {
		t.Errorf("новая привязка архивного проекта (ru) = %v", err)
	}
	if out, err := list.Execute(context.Background(), map[string]any{}, ctx); err != nil || !strings.Contains(out, "core (в архиве)") {
		t.Errorf("projects_list marker (ru) = %q, %v", out, err)
	}
	t.Setenv("ARES_LANG", "")
	if got, _ := store.GetTask(other.ID); len(got.Projects) != 1 || got.Projects[0] != "docs" {
		t.Errorf("отклонённая привязка изменила задачу: %v", got.Projects)
	}
}

func TestTaskSetStatusTool(t *testing.T) {
	t.Parallel()
	dataDir := filepath.Join(t.TempDir(), "data")
	store := storage.New(dataDir)
	task, err := store.CreateTask(storage.Task{Title: "Do work", Description: "d", Source: "file"})
	if err != nil {
		t.Fatal(err)
	}
	parent, _ := store.CreateSessionWithTask("root", "orchestrator", "", task.ID)
	child, _ := store.CreateSession("worker child", "worker", parent.ID)
	orphan, _ := store.CreateSession("orphan", "orchestrator", "")

	toolsList := ProjectsTools()
	statusTool := findTool(t, toolsList, "task_set_status")
	ctx := tools.ToolContext{RootDir: t.TempDir(), DataDir: dataDir, KnowledgeDir: filepath.Join(dataDir, "knowledge"), SessionID: child.ID, Role: "worker"}

	// субагент меняет статус задачи корневой сессии
	out, err := statusTool.Execute(context.Background(), map[string]any{"status": "in_progress"}, ctx)
	if err != nil {
		t.Fatalf("task_set_status in_progress: %v", err)
	}
	if !strings.Contains(out, "in_progress") || !strings.Contains(out, task.ID) {
		t.Errorf("вывод task_set_status = %q", out)
	}
	got, _ := storage.New(dataDir).GetTask(task.ID)
	if got == nil || got.Status != storage.TaskStatusInProgress {
		t.Fatalf("статус на диске = %+v", got)
	}

	// done и open; orchestrator тоже может
	for _, status := range []string{"done", "open", "done"} {
		orchCtx := ctx
		orchCtx.Role = "orchestrator"
		if _, err := statusTool.Execute(context.Background(), map[string]any{"status": status}, orchCtx); err != nil {
			t.Fatalf("task_set_status %s: %v", status, err)
		}
		if got, _ := store.GetTask(task.ID); got.Status != status {
			t.Errorf("статус = %q, want %q", got.Status, status)
		}
	}

	// валидация значения
	for _, bad := range []any{"", "closed", "DONE", nil, 42.0} {
		if _, err := statusTool.Execute(context.Background(), map[string]any{"status": bad}, ctx); err == nil {
			t.Errorf("недопустимый status=%#v должен быть ошибкой", bad)
		}
		if got, _ := store.GetTask(task.ID); got.Status != "done" {
			t.Fatalf("после ошибки status=%#v статус изменился: %q", bad, got.Status)
		}
	}
	if _, err := statusTool.Execute(context.Background(), map[string]any{}, ctx); err == nil {
		t.Error("отсутствие status должно быть ошибкой")
	}

	// reviewer/plan не могут (защита в туле)
	for _, role := range []string{"reviewer", "plan", "explore"} {
		roCtx := ctx
		roCtx.Role = role
		if _, err := statusTool.Execute(context.Background(), map[string]any{"status": "open"}, roCtx); err == nil || !strings.Contains(err.Error(), role) {
			t.Errorf("%s не должен менять статус: %v", role, err)
		}
	}
	if got, _ := store.GetTask(task.ID); got.Status != "done" {
		t.Errorf("после отказа read-only роли статус изменился: %q", got.Status)
	}

	// сессия без задачи и без сессии
	orphanCtx := ctx
	orphanCtx.SessionID = orphan.ID
	if _, err := statusTool.Execute(context.Background(), map[string]any{"status": "done"}, orphanCtx); err == nil {
		t.Error("task_set_status без задачи должен быть ошибкой")
	}
	noSession := ctx
	noSession.SessionID = ""
	if _, err := statusTool.Execute(context.Background(), map[string]any{"status": "done"}, noSession); err == nil {
		t.Error("task_set_status без сессии должен быть ошибкой")
	}
}

// TestProjectGetAndListShowWorkspaces: projects_list/project_get показывают
// привязанные workspace'ы проекта (включая проект только из workspace'ов).
func TestProjectGetAndListShowWorkspaces(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	dataDir := filepath.Join(t.TempDir(), "data")
	store := storage.New(dataDir)
	dir1, dir2 := t.TempDir(), t.TempDir()
	if _, err := store.AddWorkspace(storage.Workspace{Name: "ws1", Path: dir1}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkspace(storage.Workspace{Name: "ws2", Path: dir2}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddProject(storage.Project{Name: "wsonly", Description: "WS only", Workspaces: []string{"ws1", "ws2"}}); err != nil {
		t.Fatal(err)
	}
	toolsList := ProjectsTools()
	list := findTool(t, toolsList, "projects_list")
	get := findTool(t, toolsList, "project_get")
	ctx := tools.ToolContext{RootDir: t.TempDir(), DataDir: dataDir, KnowledgeDir: filepath.Join(dataDir, "knowledge"), WorkspaceDir: dir1, Role: "worker"}

	out, err := list.Execute(context.Background(), map[string]any{}, ctx)
	if err != nil || !strings.Contains(out, "wsonly") || !strings.Contains(out, "workspaces: ws1, ws2") {
		t.Errorf("projects_list = %q, %v", out, err)
	}
	if strings.Contains(out, "paths:") {
		t.Errorf("projects_list must omit empty paths: %q", out)
	}
	out, err = get.Execute(context.Background(), map[string]any{"name": "wsonly"}, ctx)
	if err != nil || !strings.Contains(out, "paths: —") || !strings.Contains(out, "workspaces:") || !strings.Contains(out, "  - ws1") || !strings.Contains(out, "  - ws2") {
		t.Errorf("project_get = %q, %v", out, err)
	}
	t.Setenv("ARES_LANG", "ru")
	out, err = get.Execute(context.Background(), map[string]any{"name": "wsonly"}, ctx)
	if err != nil || !strings.Contains(out, "пути: —") || !strings.Contains(out, "воркспейсы:") {
		t.Errorf("project_get ru = %q, %v", out, err)
	}
}
