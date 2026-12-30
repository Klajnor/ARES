package tui

import (
	"errors"
	"fmt"
	"strings"

	"ares/internal/app"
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

// appendFolderOnce добавляет каталог в список, если такого ещё нет (сравнение
// по app.SamePath); пустой каталог игнорируется.
func appendFolderOnce(selected []string, dir string) []string {
	out := append([]string(nil), selected...)
	if strings.TrimSpace(dir) == "" {
		return out
	}
	for _, existing := range out {
		if app.SamePath(existing, dir) {
			return out
		}
	}
	return append(out, dir)
}

// removeFolder убирает все элементы, равные dir (по app.SamePath).
func removeFolder(selected []string, dir string) []string {
	out := make([]string, 0, len(selected))
	for _, existing := range selected {
		if app.SamePath(existing, dir) {
			continue
		}
		out = append(out, existing)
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
			a.openAddProjectPathsStep(name, nil, func() { a.openProjectsManager() })
		}, func() { a.openProjectsManager() })
}

// openAddProjectPathsStep — шаг мастера добавления проекта: список выбранных
// директорий (выбор строки убирает её), «＋ Добавить директорию…» (файловый
// браузер), «Готово» и «Назад». Пути могут быть пустыми, если будут выбраны
// workspace.
func (a *fsApp) openAddProjectPathsStep(name string, selected []string, back func()) {
	items := make([]selectItem, 0, len(selected)+3)
	for _, dir := range selected {
		items = append(items, selectItem{Label: dir, Desc: a.tr("tui.manage.pathRemoveDesc"), Value: "rm:" + dir})
	}
	items = append(items,
		selectItem{Label: a.tr("tui.manage.project.addDir"), Desc: a.tr("tui.manage.project.addDirDesc"), Value: "add"},
		selectItem{Label: a.tr("tui.manage.project.workspacesDone"), Desc: a.tr("tui.manage.project.workspacesDoneDesc", len(selected)), Value: "done"},
		a.backItem(),
	)
	a.openSelect(a.tr("tui.manage.project.addPathsTitle"), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			if back != nil {
				back()
			}
			return
		}
		switch {
		case res.Value == "add":
			a.openFolderPicker(a.tr("tui.folder.title"), a.workspacePickerStart(),
				func(picked string) {
					a.openAddProjectPathsStep(name, appendFolderOnce(selected, picked), back)
				}, func() {
					a.openAddProjectPathsStep(name, selected, back)
				})
		case res.Value == "done":
			a.openAddProjectWorkspacesStep(name, selected, nil,
				func(wsNames []string) {
					a.promptManageInput(a.tr("tui.manage.project.addDescTitle"), a.tr("tui.manage.project.addDescPrompt"), "",
						func(desc string) {
							created, err := a.rt.Storage.AddProject(storage.Project{Name: name, Paths: selected, Workspaces: wsNames, Description: desc})
							if err != nil {
								a.addError(err)
								a.openProjectsManager()
								return
							}
							a.manageStatusOK(a.tr("tui.manage.projectAdded", created.Name))
							a.openProjectsManager()
						}, back)
				},
				func() { a.openAddProjectPathsStep(name, selected, back) })
		case strings.HasPrefix(res.Value, "rm:"):
			dir := strings.TrimPrefix(res.Value, "rm:")
			a.openAddProjectPathsStep(name, removeFolder(selected, dir), back)
		default:
			a.openAddProjectPathsStep(name, selected, back)
		}
	})
	if d, ok := a.dlg.(*selectDialog); ok {
		d.bodyLines = WordWrap(a.tr("tui.manage.project.addPathsPrompt"), 68)
	}
}

// openAddProjectWorkspacesStep — шаг мастера: переключаемый список активных
// workspace ([x]/[ ]) с «Готово» и «Назад»; если активных workspace нет — шаг
// пропускается. back возвращает к выбору директорий (выбранные сохраняются).
func (a *fsApp) openAddProjectWorkspacesStep(name string, dirs []string, selected []string, onDone func([]string), back func()) {
	spaces, err := a.rt.Storage.ListWorkspaces()
	if err != nil {
		a.addError(err)
		a.openProjectsManager()
		return
	}
	active := make([]storage.Workspace, 0, len(spaces))
	for _, ws := range spaces {
		if !ws.Archived {
			active = append(active, ws)
		}
	}
	if len(active) == 0 {
		onDone(selected)
		return
	}
	items := make([]selectItem, 0, len(active)+2)
	for _, ws := range active {
		mark := "[ ]"
		if containsName(selected, ws.Name) {
			mark = "[x]"
		}
		items = append(items, selectItem{Label: mark + " " + ws.Name, Desc: cleanSingleLine(ws.Path), Value: "toggle:" + ws.Name})
	}
	items = append(items,
		selectItem{Label: a.tr("tui.manage.project.workspacesDone"), Desc: a.tr("tui.manage.project.workspacesDoneDesc", len(selected)), Value: "done"},
		a.backItem(),
	)
	a.openSelect(a.tr("tui.manage.project.addWorkspacesTitle", name), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			back()
			return
		}
		if res.Value == "done" {
			onDone(selected)
			return
		}
		if wsName, ok := strings.CutPrefix(res.Value, "toggle:"); ok {
			next := toggleNameSelection(selected, wsName)
			a.openAddProjectWorkspacesStep(name, dirs, next, onDone, back)
		}
	})
	if d, ok := a.dlg.(*selectDialog); ok {
		d.bodyLines = WordWrap(a.tr("tui.manage.project.addWorkspacesHint"), 68)
	}
}

// toggleNameSelection добавляет или убирает имя из выбора (без учёта регистра).
func toggleNameSelection(selected []string, name string) []string {
	if containsName(selected, name) {
		kept := make([]string, 0, len(selected))
		for _, item := range selected {
			if !strings.EqualFold(item, name) {
				kept = append(kept, item)
			}
		}
		return kept
	}
	return append(append([]string(nil), selected...), name)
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
		{Label: a.tr("tui.manage.projectWorkspaces"), Desc: a.tr("tui.manage.projectWorkspacesDesc"), Value: "workspaces"},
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
		case "workspaces":
			a.openProjectWorkspaces(name)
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

// openProjectPaths — редактор директорий проекта: строки текущих директорий
// (выбор строки = изменить её), «＋ Добавить директорию…», «Удалить
// директорию…», «Изменить директорию…» (файловый браузер), «Назад».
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
	items := make([]selectItem, 0, len(p.Paths)+4)
	for _, path := range p.Paths {
		items = append(items, selectItem{Label: path, Desc: a.tr("tui.manage.project.dirRowDesc"), Value: "edit:" + path})
	}
	items = append(items, selectItem{Label: a.tr("tui.manage.project.addDir"), Desc: a.tr("tui.manage.project.addDirDesc"), Value: "add"})
	if len(p.Paths) > 0 {
		items = append(items,
			selectItem{Label: a.tr("tui.manage.project.removeDir"), Desc: a.tr("tui.manage.project.removeDirDesc"), Value: "remove"},
			selectItem{Label: a.tr("tui.manage.project.changeDir"), Desc: a.tr("tui.manage.project.changeDirDesc"), Value: "change"},
		)
	}
	items = append(items, a.backItem())
	a.openSelect(a.tr("tui.dlg.projects.paths.title", name), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			a.openProjectActions(name)
			return
		}
		switch {
		case res.Value == "add":
			a.openFolderPicker(a.tr("tui.folder.title"), a.workspacePickerStart(), func(picked string) {
				cur, err := a.rt.Storage.GetProject(name)
				if err != nil || cur == nil {
					if err != nil {
						a.addError(err)
					}
					a.openProjectPaths(name)
					return
				}
				for _, existing := range cur.Paths {
					if app.SamePath(existing, picked) {
						a.openProjectPaths(name)
						return
					}
				}
				paths := append(append([]string(nil), cur.Paths...), picked)
				if _, err := a.rt.Storage.SetProjectPaths(name, paths); err != nil {
					a.addError(err)
					a.openProjectPaths(name)
					return
				}
				a.manageStatusOK(a.tr("tui.manage.pathAdded", picked))
				a.openProjectPaths(name)
			}, func() { a.openProjectPaths(name) })
		case res.Value == "remove":
			a.openProjectRemoveDir(name, p.Paths)
		case res.Value == "change":
			a.openProjectChangeDir(name, p.Paths)
		case strings.HasPrefix(res.Value, "edit:"):
			a.openProjectChangeDirTo(name, strings.TrimPrefix(res.Value, "edit:"))
		default:
			a.openProjectPaths(name)
		}
	})
}

// openProjectRemoveDir — выбор директории проекта для удаления; последнюю
// директорию у проекта без workspace'ов удалить нельзя.
func (a *fsApp) openProjectRemoveDir(name string, paths []string) {
	items := make([]selectItem, 0, len(paths)+1)
	for _, path := range paths {
		items = append(items, selectItem{Label: path, Desc: a.tr("tui.manage.pathRemoveDesc"), Value: "target:" + path})
	}
	items = append(items, a.backItem())
	a.openSelect(a.tr("tui.manage.project.removeDirTitle", name), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			a.openProjectPaths(name)
			return
		}
		target, ok := strings.CutPrefix(res.Value, "target:")
		if !ok {
			a.openProjectPaths(name)
			return
		}
		cur, err := a.rt.Storage.GetProject(name)
		if err != nil || cur == nil {
			if err != nil {
				a.addError(err)
			}
			a.openProjectPaths(name)
			return
		}
		kept := removeFolder(cur.Paths, target)
		if len(kept) == len(cur.Paths) {
			a.openProjectPaths(name)
			return
		}
		if len(kept) == 0 && len(cur.Workspaces) == 0 {
			a.addError(errors.New(a.tr("tui.manage.project.lastDirRequired")))
			a.openProjectPaths(name)
			return
		}
		if _, err := a.rt.Storage.SetProjectPaths(name, kept); err != nil {
			a.addError(err)
			a.openProjectPaths(name)
			return
		}
		a.manageStatusOK(a.tr("tui.manage.pathRemoved", target))
		a.openProjectPaths(name)
	})
}

// openProjectChangeDir — выбор существующей директории проекта для замены.
func (a *fsApp) openProjectChangeDir(name string, paths []string) {
	items := make([]selectItem, 0, len(paths)+1)
	for _, path := range paths {
		items = append(items, selectItem{Label: path, Desc: a.tr("tui.manage.project.dirRowDesc"), Value: "target:" + path})
	}
	items = append(items, a.backItem())
	a.openSelect(a.tr("tui.manage.project.changeDirTitle", name), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			a.openProjectPaths(name)
			return
		}
		if target, ok := strings.CutPrefix(res.Value, "target:"); ok {
			a.openProjectChangeDirTo(name, target)
			return
		}
		if target, ok := strings.CutPrefix(res.Value, "edit:"); ok {
			a.openProjectChangeDirTo(name, target)
			return
		}
		a.openProjectPaths(name)
	})
}

// openProjectChangeDirTo — файловый браузер для замены директории old на новую.
func (a *fsApp) openProjectChangeDirTo(name, old string) {
	a.openFolderPicker(a.tr("tui.folder.title"), old, func(picked string) {
		cur, err := a.rt.Storage.GetProject(name)
		if err != nil || cur == nil {
			if err != nil {
				a.addError(err)
			}
			a.openProjectPaths(name)
			return
		}
		next := make([]string, 0, len(cur.Paths))
		replaced := false
		for _, path := range cur.Paths {
			if app.SamePath(path, old) {
				if !replaced {
					next = append(next, picked)
					replaced = true
				}
				continue
			}
			next = append(next, path)
		}
		if !replaced {
			a.openProjectPaths(name)
			return
		}
		if _, err := a.rt.Storage.SetProjectPaths(name, next); err != nil {
			a.addError(err)
			a.openProjectPaths(name)
			return
		}
		a.manageStatusOK(a.tr("tui.manage.pathChanged", old, picked))
		a.openProjectPaths(name)
	}, func() { a.openProjectPaths(name) })
}

// openProjectWorkspaces — переключаемый список workspace проекта: активные и уже
// привязанные архивные (а также привязанные, но отсутствующие в реестре).
func (a *fsApp) openProjectWorkspaces(name string) {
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
	spaces, err := a.rt.Storage.ListWorkspaces()
	if err != nil {
		a.addError(err)
		a.openProjectsManager()
		return
	}
	choices := make([]storage.Workspace, 0, len(spaces)+len(p.Workspaces))
	seen := map[string]bool{}
	for _, ws := range spaces {
		if ws.Archived && !containsName(p.Workspaces, ws.Name) {
			continue
		}
		key := strings.ToLower(ws.Name)
		if seen[key] {
			continue
		}
		seen[key] = true
		choices = append(choices, ws)
	}
	for _, linked := range p.Workspaces {
		key := strings.ToLower(linked)
		if seen[key] {
			continue
		}
		seen[key] = true
		choices = append(choices, storage.Workspace{Name: linked, Archived: true})
	}
	if len(choices) == 0 {
		a.addBlock(block{kind: blockPlain, text: a.tr("tui.manage.projectWorkspacesEmpty")})
		a.openProjectActions(name)
		return
	}
	items := make([]selectItem, 0, len(choices)+1)
	for _, ws := range choices {
		mark := "[ ]"
		if containsName(p.Workspaces, ws.Name) {
			mark = "[x]"
		}
		desc := cleanSingleLine(ws.Path)
		if ws.Archived {
			desc += a.tr("tui.manage.archivedSuffix")
		}
		items = append(items, selectItem{Label: mark + " " + ws.Name, Desc: desc, Value: "toggle:" + ws.Name})
	}
	items = append(items, a.backItem())
	a.openSelect(a.tr("tui.dlg.projects.workspaces.title", name), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			a.openProjectActions(name)
			return
		}
		wsName, ok := strings.CutPrefix(res.Value, "toggle:")
		if !ok {
			a.openProjectWorkspaces(name)
			return
		}
		cur, err := a.rt.Storage.GetProject(name)
		if err != nil || cur == nil {
			if err != nil {
				a.addError(err)
			}
			a.openProjectWorkspaces(name)
			return
		}
		if containsName(cur.Workspaces, wsName) {
			kept := make([]string, 0, len(cur.Workspaces))
			for _, item := range cur.Workspaces {
				if !strings.EqualFold(item, wsName) {
					kept = append(kept, item)
				}
			}
			updated, err := a.rt.Storage.SetProjectWorkspaces(name, kept)
			if err != nil {
				a.addError(err)
				a.openProjectWorkspaces(name)
				return
			}
			a.manageStatusOK(a.tr("tui.manage.projectWorkspaceRemoved", wsName, updated.Name))
		} else {
			next := append(append([]string(nil), cur.Workspaces...), wsName)
			updated, err := a.rt.Storage.SetProjectWorkspaces(name, next)
			if err != nil {
				a.addError(err)
				a.openProjectWorkspaces(name)
				return
			}
			a.manageStatusOK(a.tr("tui.manage.projectWorkspaceAdded", wsName, updated.Name))
		}
		a.openProjectWorkspaces(name)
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
			a.openFolderPicker(a.tr("tui.manage.workspace.addPathTitle"), a.workspacePickerStart(),
				func(picked string) {
					created, err := a.rt.Storage.AddWorkspace(storage.Workspace{Name: name, Path: picked})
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
			a.openFolderPicker(a.tr("tui.manage.workspace.pathTitle", name), ws.Path,
				func(picked string) {
					if _, err := a.rt.Storage.SetWorkspacePath(name, picked); err != nil {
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
