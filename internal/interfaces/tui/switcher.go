package tui

import (
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"ares/internal/storage"
)

// sessionSwitcherScope — область видимости переключателя сессий (Alt+S):
// текущий проект/папка активной сессии или все сессии.
type sessionSwitcherScope struct {
	all      bool
	kind     string          // "project" | "folder"
	projects map[string]bool // lower-case имена проектов (для kind=="project")
	roots    []string        // корни-папки (для kind=="folder")
}

// switcherNormPath нормализует путь для сравнения (на Windows без учёта регистра).
func switcherNormPath(p string) string {
	p = filepath.Clean(p)
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	return p
}

// switcherPathWithin сообщает, лежит ли path внутри dir (или совпадает с ним).
func switcherPathWithin(path, dir string) bool {
	if strings.TrimSpace(path) == "" || strings.TrimSpace(dir) == "" {
		return false
	}
	p, d := switcherNormPath(path), switcherNormPath(dir)
	if p == d {
		return true
	}
	rel, err := filepath.Rel(d, p)
	if err != nil || rel == "." || rel == ".." || filepath.IsAbs(rel) {
		return false
	}
	sep := string(filepath.Separator)
	return !strings.HasPrefix(rel, ".."+sep)
}

// switcherPathsIntersect — пути совпадают, вложены друг в друга или пересекаются.
func switcherPathsIntersect(a, b string) bool {
	return switcherPathWithin(a, b) || switcherPathWithin(b, a)
}

// defaultSwitcherScope определяет область по активной сессии:
//   - есть эффективные проекты → scope проекта (пересечение имён, без регистра);
//   - иначе папка: корни из EffectiveWorkspaces, fallback — rt.Workspace;
//   - если корней нет — список падает на все сессии (индикатор остаётся «папка»).
func (a *fsApp) defaultSwitcherScope() sessionSwitcherScope {
	sc := sessionSwitcherScope{kind: "folder"}
	if a.current != nil {
		if projects, err := a.rt.Storage.EffectiveProjects(a.current.ID); err == nil && len(projects) > 0 {
			sc.kind = "project"
			sc.projects = make(map[string]bool, len(projects))
			for _, p := range projects {
				if name := strings.ToLower(strings.TrimSpace(p)); name != "" {
					sc.projects[name] = true
				}
			}
			return sc
		}
		if ws, err := a.rt.Storage.EffectiveWorkspaces(a.current.ID); err == nil {
			sc.roots = append(sc.roots, ws...)
		}
	}
	if len(sc.roots) == 0 && a.rt != nil && strings.TrimSpace(a.rt.Workspace) != "" {
		sc.roots = []string{a.rt.Workspace}
	}
	return sc
}

// switcherScopeAllows проверяет сессию по области видимости.
func (a *fsApp) switcherScopeAllows(sc sessionSwitcherScope, s storage.Session) bool {
	if sc.all {
		return true
	}
	switch sc.kind {
	case "project":
		if len(sc.projects) == 0 {
			return true
		}
		projects, err := a.rt.Storage.EffectiveProjects(s.ID)
		if err != nil {
			return false
		}
		for _, p := range projects {
			if sc.projects[strings.ToLower(strings.TrimSpace(p))] {
				return true
			}
		}
		return false
	default: // folder
		if len(sc.roots) == 0 {
			return true // нет проектов и корней — фолбэк на все сессии
		}
		workspaces, err := a.rt.Storage.EffectiveWorkspaces(s.ID)
		if err != nil {
			return false
		}
		for _, w := range workspaces {
			for _, root := range sc.roots {
				if switcherPathsIntersect(w, root) {
					return true
				}
			}
		}
		return false
	}
}

// sessionSwitcherTitle — локализованный заголовок со scope.
func (a *fsApp) sessionSwitcherTitle(sc sessionSwitcherScope) string {
	if sc.all {
		return a.tr("tui.switcher.title.all")
	}
	if sc.kind == "project" {
		return a.tr("tui.switcher.title.project")
	}
	return a.tr("tui.switcher.title.folder")
}

// orderSessionsForPicker сортирует сессии для пикера/переключателя:
// ожидающие ответа (?), затем выполняющиеся (●), затем остальные; внутри
// группы — UpdatedAt по убыванию, при равенстве — ID. Учитывается и активность
// других процессов (живые sidecar-метки).
func (a *fsApp) orderSessionsForPicker(sessions []storage.Session) []storage.Session {
	out := append([]storage.Session(nil), sessions...)
	group := func(s storage.Session) int {
		switch a.sessionActivityKind(s.ID) {
		case storage.ActivityWaiting:
			return 0
		case storage.ActivityRunning:
			return 1
		default:
			return 2
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		gi, gj := group(out[i]), group(out[j])
		if gi != gj {
			return gi < gj
		}
		if out[i].UpdatedAt != out[j].UpdatedAt {
			return out[i].UpdatedAt > out[j].UpdatedAt
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// switcherItem — элемент переключателя: маркеры waiting/running + пометка
// текущей сессии в desc.
func (a *fsApp) switcherItem(s storage.Session) selectItem {
	it := a.sessionPickItem(s)
	if s.ID == a.sessionID() {
		desc := strings.TrimSpace(it.Desc)
		if desc != "" {
			desc += " · "
		}
		it.Desc = desc + a.tr("tui.sessions.currentDesc")
	}
	return it
}

// switcherData собирает заголовок и элементы переключателя для области sc.
func (a *fsApp) switcherData(sc sessionSwitcherScope) (string, []selectItem, error) {
	sessions, err := a.rt.Storage.ListSessions()
	if err != nil {
		return "", nil, err
	}
	filtered := make([]storage.Session, 0, len(sessions))
	for _, s := range sessions {
		if !a.rt.Roles.IsPrimaryRole(s.Role) {
			continue
		}
		if !a.switcherScopeAllows(sc, s) {
			continue
		}
		filtered = append(filtered, s)
	}
	filtered = a.orderSessionsForPicker(filtered)
	items := make([]selectItem, 0, len(filtered))
	for _, s := range filtered {
		items = append(items, a.switcherItem(s))
	}
	return a.sessionSwitcherTitle(sc), items, nil
}

// openSessionSwitcher открывает переключатель сессий (Alt+S, только
// полноэкранный TUI; работает во время активного хода/ожидания вопроса).
// Ctrl+F переключает область «текущий проект/папка ↔ все», очищает текстовый
// фильтр и выбирает текущую сессию, если она попала в список, иначе первый
// элемент. Esc закрывает диалог (как в selectDialog; Ctrl+U очищает фильтр).
func (a *fsApp) openSessionSwitcher() {
	if a.rt == nil || a.rt.Roles == nil || a.rt.Storage == nil {
		return
	}
	sc := a.defaultSwitcherScope()
	title, items, err := a.switcherData(sc)
	if err != nil {
		a.addError(err)
		return
	}
	d := newSelectDialog(title, items, a.th, a.lang)
	d.hint = a.tr("tui.switcher.hint")
	d.onCtrlF = func(d *selectDialog) {
		sc.all = !sc.all
		title, items, err := a.switcherData(sc)
		if err != nil {
			a.addError(err)
			return
		}
		d.title = sanitizeText(title)
		d.setItems(items)
		d.hint = a.tr("tui.switcher.hint")
		d.filter = nil
		d.refilter()
		d.selectValue(a.sessionID())
	}
	a.openDialog(d, func(res DialogResult) {
		if !res.Accepted || strings.TrimSpace(res.Value) == "" {
			return
		}
		a.useSession(res.Value)
	})
}
