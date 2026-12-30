package builtin

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"ares/internal/i18n"
	"ares/internal/storage"
	"ares/internal/tools"
)

// strictStringList принимает только массив непустых строк ([]any из JSON или []string).
// null/строка/число/объект или нестроковый/пустой элемент — ошибка.
func strictStringList(raw any) ([]string, error) {
	var items []string
	switch v := raw.(type) {
	case []string:
		items = v
	case []any:
		items = make([]string, 0, len(v))
		for i, item := range v {
			s, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("projects[%d] must be a string", i)
			}
			items = append(items, s)
		}
	default:
		return nil, errors.New("projects must be an array of strings")
	}
	out := make([]string, 0, len(items))
	for i, s := range items {
		if strings.TrimSpace(s) == "" {
			return nil, fmt.Errorf("projects[%d] must be a non-empty string", i)
		}
		out = append(out, s)
	}
	return out, nil
}

func dashIfEmpty(value string) string {
	if strings.TrimSpace(value) == "" {
		return "—"
	}
	return value
}

func isRu() bool {
	return i18n.Normalize(i18n.Lang()) == i18n.LangRU
}

func projectDisplayName(p storage.Project) string {
	if p.Archived {
		return i18n.T(i18n.Lang(), "projects.archivedTag", p.Name)
	}
	return p.Name
}

func formatProjectShort(p storage.Project) string {
	ru := isRu()
	parts := []string{}
	if strings.TrimSpace(p.Description) != "" {
		parts = append(parts, p.Description)
	}
	if len(p.Paths) > 0 {
		if ru {
			parts = append(parts, "пути: "+strings.Join(p.Paths, "; "))
		} else {
			parts = append(parts, "paths: "+strings.Join(p.Paths, "; "))
		}
	}
	if len(p.Workspaces) > 0 {
		if ru {
			parts = append(parts, "воркспейсы: "+strings.Join(p.Workspaces, ", "))
		} else {
			parts = append(parts, "workspaces: "+strings.Join(p.Workspaces, ", "))
		}
	}
	parts = append(parts, "vcs: "+dashIfEmpty(p.VCS))
	return fmt.Sprintf("- %s: %s", projectDisplayName(p), strings.Join(parts, " | "))
}

func formatProjectFull(p storage.Project) string {
	ru := isRu()
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n", projectDisplayName(p))
	if ru {
		fmt.Fprintf(&b, "описание: %s\n", dashIfEmpty(p.Description))
		if len(p.Paths) > 0 {
			b.WriteString("пути:\n")
		} else {
			b.WriteString("пути: —\n")
		}
	} else {
		fmt.Fprintf(&b, "description: %s\n", dashIfEmpty(p.Description))
		if len(p.Paths) > 0 {
			b.WriteString("paths:\n")
		} else {
			b.WriteString("paths: —\n")
		}
	}
	for _, path := range p.Paths {
		fmt.Fprintf(&b, "  - %s\n", path)
	}
	if len(p.Workspaces) > 0 {
		if ru {
			b.WriteString("воркспейсы:\n")
		} else {
			b.WriteString("workspaces:\n")
		}
		for _, ws := range p.Workspaces {
			fmt.Fprintf(&b, "  - %s\n", ws)
		}
	}
	fmt.Fprintf(&b, "vcs: %s\n", dashIfEmpty(p.VCS))
	fmt.Fprintf(&b, "created_at: %s\nupdated_at: %s", p.CreatedAt, p.UpdatedAt)
	return b.String()
}

func formatTaskSummary(task *storage.Task, projects []storage.Project, lang string) string {
	ru := i18n.Normalize(lang) == i18n.LangRU
	var b strings.Builder
	if ru {
		fmt.Fprintf(&b, "Задача: %s — %s\n", task.ID, task.Title)
		fmt.Fprintf(&b, "статус: %s\n", task.Status)
		fmt.Fprintf(&b, "источник: %s", task.Source)
	} else {
		fmt.Fprintf(&b, "Task: %s — %s\n", task.ID, task.Title)
		fmt.Fprintf(&b, "status: %s\n", task.Status)
		fmt.Fprintf(&b, "source: %s", task.Source)
	}
	if task.SourceRef != "" {
		fmt.Fprintf(&b, " (%s)", task.SourceRef)
	}
	b.WriteString("\n")
	if strings.TrimSpace(task.Description) != "" {
		if ru {
			b.WriteString("описание:\n")
		} else {
			b.WriteString("description:\n")
		}
		b.WriteString(task.Description)
		b.WriteString("\n")
	}
	if len(task.Projects) == 0 {
		if ru {
			b.WriteString("проекты: (не привязаны)\n")
		} else {
			b.WriteString("projects: (none)\n")
		}
	} else if ru {
		b.WriteString("проекты: " + strings.Join(task.Projects, ", ") + "\n")
	} else {
		b.WriteString("projects: " + strings.Join(task.Projects, ", ") + "\n")
	}
	for _, project := range projects {
		b.WriteString(formatProjectShort(project))
		b.WriteString("\n")
	}
	if len(task.SessionIDs) > 0 {
		if ru {
			b.WriteString("сессии: " + strings.Join(task.SessionIDs, ", ") + "\n")
		} else {
			b.WriteString("sessions: " + strings.Join(task.SessionIDs, ", ") + "\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// ProjectsTools возвращает инструменты проектов и задач:
// projects_list, project_get, task_current (все роли) и task_set_projects (кроме reviewer и plan).
func ProjectsTools() []tools.Tool {
	return []tools.Tool{
		{
			Name:        "projects_list",
			Description: `List registered projects (name, description, source paths, vcs).`,
			Parameters:  []byte(`{"type":"object","properties":{}}`),
			Execute: func(_ context.Context, _ map[string]any, tctx tools.ToolContext) (string, error) {
				store := storage.New(tctx.DataDir)
				projects, err := store.ListProjects()
				if err != nil {
					return "", err
				}
				if len(projects) == 0 {
					if isRu() {
						return "Проекты не зарегистрированы (добавьте: ares projects add <name> --path <dir>).", nil
					}
					return "No projects registered (add one: ares projects add <name> --path <dir>).", nil
				}
				lines := make([]string, 0, len(projects))
				for _, project := range projects {
					lines = append(lines, formatProjectShort(project))
				}
				return strings.Join(lines, "\n"), nil
			},
		},
		{
			Name:        "project_get",
			Description: `Get a registered project by name (description, absolute source paths, vcs, timestamps).`,
			Parameters:  []byte(`{"type":"object","properties":{"name":{"type":"string","description":"Project name"}},"required":["name"]}`),
			Execute: func(_ context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
				name, _ := tools.StringArg(args, "name")
				name = strings.TrimSpace(name)
				if name == "" {
					return "", errors.New("project_get: name is required")
				}
				project, err := storage.New(tctx.DataDir).GetProject(name)
				if err != nil {
					return "", err
				}
				if project == nil {
					if isRu() {
						return "", fmt.Errorf("проект %q не найден", name)
					}
					return "", fmt.Errorf("project %q not found", name)
				}
				return formatProjectFull(*project), nil
			},
		},
		{
			Name:        "task_current",
			Description: `Show the current task attached to this session (or the root session for subagents): id, title, description, source, status, linked projects with paths.`,
			Parameters:  []byte(`{"type":"object","properties":{}}`),
			Execute: func(_ context.Context, _ map[string]any, tctx tools.ToolContext) (string, error) {
				if strings.TrimSpace(tctx.SessionID) == "" {
					return "", errors.New("task_current: no current session")
				}
				store := storage.New(tctx.DataDir)
				task, _, err := store.TaskForSession(tctx.SessionID)
				if err != nil {
					return "", err
				}
				if task == nil {
					if isRu() {
						return "К сессии задача не привязана.", nil
					}
					return "No task is attached to this session.", nil
				}
				projects := make([]storage.Project, 0, len(task.Projects))
				for _, name := range task.Projects {
					if project, err := store.GetProject(name); err == nil && project != nil {
						projects = append(projects, *project)
					}
				}
				return formatTaskSummary(task, projects, i18n.Lang()), nil
			},
		},
		{
			Name:        "task_set_status",
			Description: `Set the status of the current task (or the root session task for subagents): "open", "in_progress" or "done". Changes only task metadata.`,
			Parameters:  []byte(`{"type":"object","properties":{"status":{"type":"string","enum":["open","in_progress","done"],"description":"New task status"}},"required":["status"]}`),
			Execute: func(_ context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
				ru := isRu()
				if isReadOnlyRole(tctx.Role) {
					if ru {
						return "", fmt.Errorf("task_set_status: роль %s не может менять задачу (только чтение)", tctx.Role)
					}
					return "", fmt.Errorf("task_set_status: role %s cannot change the task (read-only)", tctx.Role)
				}
				rawStatus, _ := tools.StringArg(args, "status")
				status := strings.TrimSpace(rawStatus)
				if status == "" {
					if ru {
						return "", errors.New("task_set_status: требуется status (open | in_progress | done)")
					}
					return "", errors.New("task_set_status: status is required (open | in_progress | done)")
				}
				if status != storage.TaskStatusOpen && status != storage.TaskStatusInProgress && status != storage.TaskStatusDone {
					if ru {
						return "", fmt.Errorf("task_set_status: недопустимый статус %q (ожидается open | in_progress | done)", status)
					}
					return "", fmt.Errorf("task_set_status: invalid status %q (expected open | in_progress | done)", status)
				}
				if strings.TrimSpace(tctx.SessionID) == "" {
					return "", errors.New("task_set_status: no current session")
				}
				store := storage.New(tctx.DataDir)
				task, _, err := store.TaskForSession(tctx.SessionID)
				if err != nil {
					return "", err
				}
				if task == nil {
					if ru {
						return "", errors.New("task_set_status: к сессии не привязана задача")
					}
					return "", errors.New("task_set_status: no task is attached to the session")
				}
				updated, err := store.SetTaskStatus(task.ID, status)
				if err != nil {
					return "", err
				}
				projects := make([]storage.Project, 0, len(updated.Projects))
				for _, name := range updated.Projects {
					if project, err := store.GetProject(name); err == nil && project != nil {
						projects = append(projects, *project)
					}
				}
				return formatTaskSummary(updated, projects, i18n.Lang()), nil
			},
		},
		{
			Name:        "task_set_projects",
			Description: `Attach one or more registered projects to the current task (or pass an empty list to detach all). Validates that projects exist; changes only task metadata, not project files.`,
			Parameters:  []byte(`{"type":"object","properties":{"projects":{"type":"array","items":{"type":"string"},"description":"Project names to attach (empty list detaches all)"},"reason":{"type":"string","description":"Optional reason for the change"}},"required":["projects"]}`),
			Execute: func(_ context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
				ru := isRu()
				if isReadOnlyRole(tctx.Role) {
					if ru {
						return "", fmt.Errorf("task_set_projects: роль %s не может менять задачу (только чтение)", tctx.Role)
					}
					return "", fmt.Errorf("task_set_projects: role %s cannot change the task (read-only)", tctx.Role)
				}
				if strings.TrimSpace(tctx.SessionID) == "" {
					return "", errors.New("task_set_projects: no current session")
				}
				rawProjects, ok := args["projects"]
				if !ok {
					return "", errors.New("task_set_projects: projects is required (list of project names, may be empty)")
				}
				names, listErr := strictStringList(rawProjects)
				if listErr != nil {
					return "", fmt.Errorf("task_set_projects: %v", listErr)
				}
				store := storage.New(tctx.DataDir)
				task, _, err := store.TaskForSession(tctx.SessionID)
				if err != nil {
					return "", err
				}
				if task == nil {
					if ru {
						return "", errors.New("task_set_projects: к сессии не привязана задача")
					}
					return "", errors.New("task_set_projects: no task is attached to the session")
				}
				updated, err := store.SetTaskProjects(task.ID, names)
				if err != nil {
					return "", err
				}
				projects := make([]storage.Project, 0, len(updated.Projects))
				for _, name := range updated.Projects {
					if project, err := store.GetProject(name); err == nil && project != nil {
						projects = append(projects, *project)
					}
				}
				summary := formatTaskSummary(updated, projects, i18n.Lang())
				if reason, _ := tools.StringArg(args, "reason"); strings.TrimSpace(reason) != "" {
					if ru {
						return "Проекты задачи обновлены. Причина: " + strings.TrimSpace(reason) + "\n" + summary, nil
					}
					return "Task projects updated. Reason: " + strings.TrimSpace(reason) + "\n" + summary, nil
				}
				return summary, nil
			},
		},
	}
}
