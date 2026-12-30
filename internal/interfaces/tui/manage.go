package tui

import (
	"fmt"
	"strings"

	"ares/internal/storage"
)

// ---------------- /settings: менеджеры проектов и workspaces ----------------

func (a *fsApp) manageStatusOK(text string) {
	a.status = text
	a.addBlock(block{kind: blockPlain, text: text})
}

// promptManageInput — input-диалог менеджера: onOK получает trim-значение,
// onCancel — Esc/отмена.
func (a *fsApp) promptManageInput(title, promptText, initial string, onOK func(string), onCancel func()) {
	a.openDialog(newInputDialog(title, promptText, initial, false, a.th, a.lang), func(res DialogResult) {
		if !res.Accepted {
			if onCancel != nil {
				onCancel()
			}
			return
		}
		onOK(strings.TrimSpace(res.Value))
	})
}

func (a *fsApp) backItem() selectItem {
	return selectItem{Label: a.tr("tui.manage.back"), Desc: a.tr("tui.manage.backDesc"), Value: "back"}
}

func splitManagePathsRaw(raw string) []string {
	parts := strings.Split(raw, ";")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// ---------------- проекты ----------------

func (a *fsApp) openProjectsManager() {
	projects, err := a.rt.Storage.ListProjects()
	if err != nil {
		a.addError(err)
		a.openSettingsMenu()
		return
	}
	active := make([]storage.Project, 0, len(projects))
	archivedCount := 0
	for _, p := range projects {
		if p.Archived {
			archivedCount++
		} else {
			active = append(active, p)
		}
	}
	items := make([]selectItem, 0, len(active)+3)
	for _, p := range active {
		items = append(items, selectItem{Label: p.Name, Desc: projectDescText(p), Value: "open:" + p.Name})
	}
	items = append(items,
		selectItem{Label: a.tr("tui.manage.addProject"), Desc: a.tr("tui.manage.addProjectDesc"), Value: "add"},
		selectItem{Label: a.tr("tui.manage.archived", archivedCount), Desc: a.tr("tui.manage.archivedDesc"), Value: "archived"},
		a.backItem(),
	)
	a.openSelect(a.tr("tui.dlg.projects.manager.title"), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			a.openSettingsMenu()
			return
		}
		switch {
		case res.Value == "add":
			a.startAddProject()
		case res.Value == "archived":
			a.openArchivedProjects()
		case strings.HasPrefix(res.Value, "open:"):
			a.openProjectActions(strings.TrimPrefix(res.Value, "open:"))
		}
	})
}

func (a *fsApp) startAddProject() {
	a.promptManageInput(a.tr("tui.manage.project.addNameTitle"), a.tr("tui.manage.project.addNamePrompt"), "",
		func(name string) {
			a.promptManageInput(a.tr("tui.manage.project.addPathsTitle"), a.tr("tui.manage.project.addPathsPrompt"), "",
				func(pathsRaw string) {
					paths := splitManagePathsRaw(pathsRaw)
					a.promptManageInput(a.tr("tui.manage.project.addDescTitle"), a.tr("tui.manage.project.addDescPrompt"), "",
						func(desc string) {
							created, err := a.rt.Storage.AddProject(storage.Project{Name: name, Paths: paths, Description: desc})
							if err != nil {
								a.addError(err)
								a.openProjectsManager()
								return
							}
							a.manageStatusOK(a.tr("tui.manage.projectAdded", created.Name))
							a.openProjectsManager()
						}, func() { a.openProjectsManager() })
				}, func() { a.openProjectsManager() })
		}, func() { a.openProjectsManager() })
}

func (a *fsApp) openProjectActions(name string) {
	p, err := a.rt.Storage.GetProject(name)
	if err != nil {
		a.addError(err)
		a.openProjectsManager()
		return
	}
	if p == nil {
		a.addError(fmt.Errorf("%s", a.tr("storage.project.notFound", name)))
		a.openProjectsManager()
		return
	}
	items := []selectItem{
		{Label: a.tr("tui.manage.editDescription"), Desc: a.tr("tui.manage.editDescriptionDesc"), Value: "desc"},
		{Label: a.tr("tui.manage.paths"), Desc: a.tr("tui.manage.pathsDesc"), Value: "paths"},
		{Label: a.tr("tui.manage.rename"), Desc: a.tr("tui.manage.renameDesc"), Value: "rename"},
		{Label: a.tr("tui.manage.archive"), Desc: a.tr("tui.manage.archiveDesc"), Value: "archive"},
		a.backItem(),
	}
	a.openSelect(a.tr("tui.dlg.projects.actions.title", name), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			a.openProjectsManager()
			return
		}
		switch res.Value {
		case "desc":
			a.promptManageInput(a.tr("tui.manage.project.descTitle", name), a.tr("tui.manage.project.descPrompt"), p.Description,
				func(v string) {
					if _, err := a.rt.Storage.SetProjectDescription(name, v); err != nil {
						a.addError(err)
						a.openProjectActions(name)
						return
					}
					a.manageStatusOK(a.tr("tui.manage.projectUpdated", name))
					a.openProjectActions(name)
				}, func() { a.openProjectActions(name) })
		case "paths":
			a.openProjectPaths(name)
		case "rename":
			a.promptManageInput(a.tr("tui.manage.project.renameTitle", name), a.tr("tui.manage.renamePrompt"), name,
				func(v string) {
					renamed, err := a.rt.Storage.RenameProject(name, v)
					if err != nil {
						a.addError(err)
						a.openProjectsManager()
						return
					}
					a.manageStatusOK(a.tr("tui.manage.projectRenamed", name, renamed.Name))
					a.openProjectsManager()
				}, func() { a.openProjectActions(name) })
		case "archive":
			if _, err := a.rt.Storage.SetProjectArchived(name, true); err != nil {
				a.addError(err)
				a.openProjectsManager()
				return
			}
			a.manageStatusOK(a.tr("tui.manage.projectArchived", name))
			a.openProjectsManager()
		}
	})
}

func (a *fsApp) openProjectPaths(name string) {
	p, err := a.rt.Storage.GetProject(name)
	if err != nil {
		a.addError(err)
		a.openProjectsManager()
		return
	}
	if p == nil {
		a.addError(fmt.Errorf("%s", a.tr("storage.project.notFound", name)))
		a.openProjectsManager()
		return
	}
	items := make([]selectItem, 0, len(p.Paths)+2)
	for _, path := range p.Paths {
		items = append(items, selectItem{Label: path, Desc: a.tr("tui.manage.pathRemoveDesc"), Value: "rm:" + path})
	}
	items = append(items,
		selectItem{Label: a.tr("tui.manage.addPath"), Desc: a.tr("tui.manage.addPathDesc"), Value: "add"},
		a.backItem(),
	)
	a.openSelect(a.tr("tui.dlg.projects.paths.title", name), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			a.openProjectActions(name)
			return
		}
		switch {
		case res.Value == "add":
			a.promptManageInput(a.tr("tui.manage.project.addPathTitle", name), a.tr("tui.manage.pathPrompt"), "",
				func(v string) {
					cur, err := a.rt.Storage.GetProject(name)
					if err != nil || cur == nil {
						if err != nil {
							a.addError(err)
						}
						a.openProjectPaths(name)
						return
					}
					paths := append(append([]string(nil), cur.Paths...), v)
					if _, err := a.rt.Storage.SetProjectPaths(name, paths); err != nil {
						a.addError(err)
						a.openProjectPaths(name)
						return
					}
					a.manageStatusOK(a.tr("tui.manage.projectUpdated", name))
					a.openProjectPaths(name)
				}, func() { a.openProjectPaths(name) })
		case strings.HasPrefix(res.Value, "rm:"):
			remove := strings.TrimPrefix(res.Value, "rm:")
			cur, err := a.rt.Storage.GetProject(name)
			if err != nil || cur == nil {
				if err != nil {
					a.addError(err)
				}
				a.openProjectPaths(name)
				return
			}
			kept := make([]string, 0, len(cur.Paths))
			for _, path := range cur.Paths {
				if path != remove {
					kept = append(kept, path)
				}
			}
			if _, err := a.rt.Storage.SetProjectPaths(name, kept); err != nil {
				a.addError(err)
				a.openProjectPaths(name)
				return
			}
			a.manageStatusOK(a.tr("tui.manage.pathRemoved", remove))
			a.openProjectPaths(name)
		}
	})
}

func (a *fsApp) openArchivedProjects() {
	projects, err := a.rt.Storage.ListProjects()
	if err != nil {
		a.addError(err)
		a.openProjectsManager()
		return
	}
	archived := make([]storage.Project, 0, len(projects))
	for _, p := range projects {
		if p.Archived {
			archived = append(archived, p)
		}
	}
	items := make([]selectItem, 0, len(archived)+1)
	for _, p := range archived {
		items = append(items, selectItem{Label: p.Name, Desc: projectDescText(p), Value: "open:" + p.Name})
	}
	items = append(items, a.backItem())
	a.openSelect(a.tr("tui.dlg.projects.archived.title"), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			a.openProjectsManager()
			return
		}
		if strings.HasPrefix(res.Value, "open:") {
			a.openArchivedProjectActions(strings.TrimPrefix(res.Value, "open:"))
		}
	})
}

func (a *fsApp) openArchivedProjectActions(name string) {
	items := []selectItem{
		{Label: a.tr("tui.manage.restore"), Desc: a.tr("tui.manage.restoreDesc"), Value: "restore"},
		a.backItem(),
	}
	a.openSelect(a.tr("tui.dlg.projects.actions.title", name), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			a.openArchivedProjects()
			return
		}
		if res.Value == "restore" {
			if _, err := a.rt.Storage.SetProjectArchived(name, false); err != nil {
				a.addError(err)
				a.openArchivedProjects()
				return
			}
			a.manageStatusOK(a.tr("tui.manage.projectRestored", name))
			a.openArchivedProjects()
		}
	})
}

// ---------------- workspaces ----------------

func (a *fsApp) openWorkspacesManager() {
	spaces, err := a.rt.Storage.ListWorkspaces()
	if err != nil {
		a.addError(err)
		a.openSettingsMenu()
		return
	}
	active := make([]storage.Workspace, 0, len(spaces))
	archivedCount := 0
	for _, ws := range spaces {
		if ws.Archived {
			archivedCount++
		} else {
			active = append(active, ws)
		}
	}
	items := make([]selectItem, 0, len(active)+3)
	for _, ws := range active {
		items = append(items, selectItem{Label: ws.Name, Desc: cleanSingleLine(ws.Path), Value: "open:" + ws.Name})
	}
	items = append(items,
		selectItem{Label: a.tr("tui.manage.addWorkspace"), Desc: a.tr("tui.manage.addWorkspaceDesc"), Value: "add"},
		selectItem{Label: a.tr("tui.manage.archived", archivedCount), Desc: a.tr("tui.manage.archivedDesc"), Value: "archived"},
		a.backItem(),
	)
	a.openSelect(a.tr("tui.dlg.workspaces.manager.title"), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			a.openSettingsMenu()
			return
		}
		switch {
		case res.Value == "add":
			a.startAddWorkspace()
		case res.Value == "archived":
			a.openArchivedWorkspaces()
		case strings.HasPrefix(res.Value, "open:"):
			a.openWorkspaceActions(strings.TrimPrefix(res.Value, "open:"))
		}
	})
}

func (a *fsApp) startAddWorkspace() {
	a.promptManageInput(a.tr("tui.manage.workspace.addNameTitle"), a.tr("tui.manage.workspace.addNamePrompt"), "",
		func(name string) {
			initial := ""
			if a.rt != nil {
				initial = a.rt.Workspace
			}
			a.promptManageInput(a.tr("tui.manage.workspace.addPathTitle"), a.tr("tui.manage.pathPrompt"), initial,
				func(path string) {
					created, err := a.rt.Storage.AddWorkspace(storage.Workspace{Name: name, Path: path})
					if err != nil {
						a.addError(err)
						a.openWorkspacesManager()
						return
					}
					a.manageStatusOK(a.tr("tui.manage.workspaceAdded", created.Name))
					a.openWorkspacesManager()
				}, func() { a.openWorkspacesManager() })
		}, func() { a.openWorkspacesManager() })
}

func (a *fsApp) openWorkspaceActions(name string) {
	ws, err := a.rt.Storage.GetWorkspace(name)
	if err != nil {
		a.addError(err)
		a.openWorkspacesManager()
		return
	}
	if ws == nil {
		a.addError(fmt.Errorf("%s", a.tr("storage.workspace.notFound", name)))
		a.openWorkspacesManager()
		return
	}
	items := []selectItem{
		{Label: a.tr("tui.manage.changePath"), Desc: a.tr("tui.manage.changePathDesc"), Value: "path"},
		{Label: a.tr("tui.manage.rename"), Desc: a.tr("tui.manage.renameDesc"), Value: "rename"},
		{Label: a.tr("tui.manage.archive"), Desc: a.tr("tui.manage.archiveDesc"), Value: "archive"},
		a.backItem(),
	}
	a.openSelect(a.tr("tui.dlg.workspaces.actions.title", name), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			a.openWorkspacesManager()
			return
		}
		switch res.Value {
		case "path":
			a.promptManageInput(a.tr("tui.manage.workspace.pathTitle", name), a.tr("tui.manage.pathPrompt"), ws.Path,
				func(v string) {
					if _, err := a.rt.Storage.SetWorkspacePath(name, v); err != nil {
						a.addError(err)
						a.openWorkspaceActions(name)
						return
					}
					a.manageStatusOK(a.tr("tui.manage.workspaceUpdated", name))
					a.openWorkspaceActions(name)
				}, func() { a.openWorkspaceActions(name) })
		case "rename":
			a.promptManageInput(a.tr("tui.manage.workspace.renameTitle", name), a.tr("tui.manage.renamePrompt"), name,
				func(v string) {
					renamed, err := a.rt.Storage.RenameWorkspace(name, v)
					if err != nil {
						a.addError(err)
						a.openWorkspacesManager()
						return
					}
					a.manageStatusOK(a.tr("tui.manage.workspaceRenamed", name, renamed.Name))
					a.openWorkspacesManager()
				}, func() { a.openWorkspaceActions(name) })
		case "archive":
			if _, err := a.rt.Storage.SetWorkspaceArchived(name, true); err != nil {
				a.addError(err)
				a.openWorkspacesManager()
				return
			}
			a.manageStatusOK(a.tr("tui.manage.workspaceArchived", name))
			a.openWorkspacesManager()
		}
	})
}

func (a *fsApp) openArchivedWorkspaces() {
	spaces, err := a.rt.Storage.ListWorkspaces()
	if err != nil {
		a.addError(err)
		a.openWorkspacesManager()
		return
	}
	archived := make([]storage.Workspace, 0, len(spaces))
	for _, ws := range spaces {
		if ws.Archived {
			archived = append(archived, ws)
		}
	}
	items := make([]selectItem, 0, len(archived)+1)
	for _, ws := range archived {
		items = append(items, selectItem{Label: ws.Name, Desc: cleanSingleLine(ws.Path), Value: "open:" + ws.Name})
	}
	items = append(items, a.backItem())
	a.openSelect(a.tr("tui.dlg.workspaces.archived.title"), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			a.openWorkspacesManager()
			return
		}
		if strings.HasPrefix(res.Value, "open:") {
			a.openArchivedWorkspaceActions(strings.TrimPrefix(res.Value, "open:"))
		}
	})
}

func (a *fsApp) openArchivedWorkspaceActions(name string) {
	items := []selectItem{
		{Label: a.tr("tui.manage.restore"), Desc: a.tr("tui.manage.restoreDesc"), Value: "restore"},
		a.backItem(),
	}
	a.openSelect(a.tr("tui.dlg.workspaces.actions.title", name), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			a.openArchivedWorkspaces()
			return
		}
		if res.Value == "restore" {
			if _, err := a.rt.Storage.SetWorkspaceArchived(name, false); err != nil {
				a.addError(err)
				a.openArchivedWorkspaces()
				return
			}
			a.manageStatusOK(a.tr("tui.manage.workspaceRestored", name))
			a.openArchivedWorkspaces()
		}
	})
}
