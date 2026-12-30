package tui

import (
	"fmt"
	"strings"

	"ares/internal/storage"
)

// openSessionDataMenu открывает меню «Данные сессии» (Ctrl+E в пикере /sessions):
// переименовать, проекты, воркспейсы, назад. back — вернуться к пикеру.
func (a *fsApp) openSessionDataMenu(id string, back func()) {
	s, err := a.rt.Storage.GetSession(id)
	if err != nil {
		a.addError(err)
		if back != nil {
			back()
		}
		return
	}
	if s == nil {
		a.addError(fmt.Errorf("%s", a.tr("tui.sessionNotFound", id, a.rt.SnapshotSettings().Primary)))
		if back != nil {
			back()
		}
		return
	}
	items := []selectItem{
		{Label: a.tr("tui.sessions.data.rename"), Desc: a.tr("tui.sessions.data.renameDesc"), Value: "rename"},
		{Label: a.tr("tui.sessions.data.projects"), Desc: a.tr("tui.sessions.data.projectsDesc"), Value: "projects"},
		{Label: a.tr("tui.sessions.data.workspaces"), Desc: a.tr("tui.sessions.data.workspacesDesc"), Value: "workspaces"},
		a.backItem(),
	}
	title := a.tr("tui.sessions.dataTitle", s.Title, s.ID)
	a.openSelect(title, items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" {
			if back != nil {
				back()
			}
			return
		}
		switch res.Value {
		case "rename":
			a.openDialog(newInputDialog(
				a.tr("tui.dlg.resume.rename.title"), a.tr("tui.resume.rename.prompt"), s.Title, false, a.th, a.lang,
			), func(r DialogResult) {
				if !r.Accepted {
					a.openSessionDataMenu(id, back)
					return
				}
				a.renameSession(id, r.Value)
				if back != nil {
					back()
				}
			})
		case "projects":
			a.openSessionDataProjects(id, func() { a.openSessionDataMenu(id, back) })
		case "workspaces":
			a.openSessionDataWorkspaces(id, func() { a.openSessionDataMenu(id, back) })
		default: // «Назад»
			if back != nil {
				back()
			}
		}
	})
}

// openSessionDataProjects — переключаемый список проектов сессии (активные и
// привязанные архивные) из меню «Данные сессии»; после каждого изменения
// список переоткрывается свежими данными из хранилища.
func (a *fsApp) openSessionDataProjects(id string, back func()) {
	s, err := a.rt.Storage.GetSession(id)
	if err != nil {
		a.addError(err)
		if back != nil {
			back()
		}
		return
	}
	if s == nil {
		a.addError(fmt.Errorf("%s", a.tr("tui.sessionNotFound", id, a.rt.SnapshotSettings().Primary)))
		if back != nil {
			back()
		}
		return
	}
	choices := sessionProjectChoices(a.rt.Storage, *s)
	if len(choices) == 0 {
		a.addBlock(block{kind: blockPlain, text: a.tr("tui.project.emptyHint")})
		if back != nil {
			back()
		}
		return
	}
	linked := sessionLinkedProjects(*s)
	items := make([]selectItem, 0, len(choices)+1)
	for _, p := range choices {
		mark := "[ ]"
		if containsName(linked, p.Name) {
			mark = "[x]"
		}
		items = append(items, selectItem{
			Label: mark + " " + p.Name,
			Desc:  projectDescWithArchived(p, a.lang),
			Value: "toggle:" + p.Name,
		})
	}
	items = append(items, a.backItem())
	title := a.tr("tui.sessions.data.projectsTitle", s.Title)
	a.openSelect(title, items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			if back != nil {
				back()
			}
			return
		}
		name, ok := strings.CutPrefix(res.Value, "toggle:")
		if !ok {
			return
		}
		if containsName(linked, name) {
			updated, removed, err := a.rt.Storage.RemoveSessionProject(id, name)
			if err != nil {
				a.addError(err)
			} else {
				a.applySessionLinks(updated)
				if removed {
					a.projectStatusOK(a.tr("tui.project.removed", name))
				}
			}
		} else {
			updated, err := a.rt.Storage.AddSessionProject(id, name)
			if err != nil {
				a.addError(err)
			} else {
				a.applySessionLinks(updated)
				if updated != nil {
					a.projectStatusOK(a.tr("tui.project.selected", strings.Join(sessionLinkedProjects(*updated), ", ")))
				}
			}
		}
		a.openSessionDataProjects(id, back)
	})
}

// openSessionDataWorkspaces — переключаемый список именованных workspace'ов
// сессии из меню «Данные сессии»; после каждого изменения список открывается
// заново.
func (a *fsApp) openSessionDataWorkspaces(id string, back func()) {
	s, err := a.rt.Storage.GetSession(id)
	if err != nil {
		a.addError(err)
		if back != nil {
			back()
		}
		return
	}
	if s == nil {
		a.addError(fmt.Errorf("%s", a.tr("tui.sessionNotFound", id, a.rt.SnapshotSettings().Primary)))
		if back != nil {
			back()
		}
		return
	}
	choices := sessionWorkspaceChoices(a.rt.Storage, *s)
	if len(choices) == 0 {
		a.addBlock(block{kind: blockPlain, text: a.tr("tui.sessions.data.noWorkspaces")})
		if back != nil {
			back()
		}
		return
	}
	linked := s.WorkspaceNames
	items := make([]selectItem, 0, len(choices)+1)
	for _, ws := range choices {
		mark := "[ ]"
		if containsName(linked, ws.Name) {
			mark = "[x]"
		}
		desc := cleanSingleLine(ws.Path)
		if ws.Archived {
			desc += a.tr("tui.manage.archivedSuffix")
		}
		items = append(items, selectItem{
			Label: mark + " " + ws.Name,
			Desc:  desc,
			Value: "toggle:" + ws.Name,
		})
	}
	items = append(items, a.backItem())
	title := a.tr("tui.sessions.data.workspacesTitle", s.Title)
	a.openSelect(title, items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			if back != nil {
				back()
			}
			return
		}
		name, ok := strings.CutPrefix(res.Value, "toggle:")
		if !ok {
			return
		}
		if containsName(linked, name) {
			updated, removed, err := a.rt.Storage.RemoveSessionWorkspaceName(id, name)
			if err != nil {
				a.addError(err)
			} else {
				a.applySessionLinks(updated)
				if removed {
					a.workspaceStatusOK(a.tr("tui.workspace.nameRemoved", name))
				}
			}
		} else {
			updated, err := a.rt.Storage.AddSessionWorkspaceName(id, name)
			if err != nil {
				a.addError(err)
			} else {
				a.applySessionLinks(updated)
				a.workspaceStatusOK(a.tr("tui.workspace.nameAdded", name))
			}
		}
		a.openSessionDataWorkspaces(id, back)
	})
}

// applySessionLinks обновляет ссылки активной сессии на месте (указатель
// a.current не подменяется, чтобы не сломать идущий ход/фоновый runtime).
func (a *fsApp) applySessionLinks(updated *storage.Session) {
	if a.current == nil || updated == nil || a.current.ID != updated.ID {
		return
	}
	a.current.Projects = updated.Projects
	a.current.Project = updated.Project
	a.current.WorkspaceNames = updated.WorkspaceNames
	a.current.UpdatedAt = updated.UpdatedAt
}
