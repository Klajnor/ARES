package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"ares/internal/fsutil"
	"ares/internal/i18n"
)

// Project — зарегистрированный проект (набор папок с исходниками и/или
// привязанных именованных workspace).
type Project struct {
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Paths       []string `json:"paths"`
	Workspaces  []string `json:"workspaces,omitempty"` // имена привязанных именованных workspace (пути берутся из реестра)
	VCS         string   `json:"vcs,omitempty"`        // git | svn | unknown
	Archived    bool     `json:"archived,omitempty"`
	CreatedAt   string   `json:"created_at"`
	UpdatedAt   string   `json:"updated_at"`
}

// ValidateProjectName проверяет нормализованное человекочитаемое имя проекта
// (правило общее с именованными workspace, см. displayNameRe): 1..100 рун,
// первый символ — буква или цифра любого алфавита, далее буквы/цифры/пробел и _ . - ( ) + , & '.
func storageErr(key string, args ...any) error {
	return errors.New(i18n.T(i18n.Lang(), key, args...))
}

// storageErrWrap оборачивает cause в локализованное сообщение (errors.Is/As по cause работают).
func storageErrWrap(key string, cause error, args ...any) error {
	return fmt.Errorf("%s: %w", i18n.T(i18n.Lang(), key, args...), cause)
}

func ValidateProjectName(name string) error {
	if !validateDisplayName(name) {
		return storageErr("storage.project.badName", name)
	}
	return nil
}

// projectIndexByName ищет проект по имени без учёта регистра (имя нормализуется:
// края обрезаются, внутренние пробелы схлопываются); -1 — не найден.
func projectIndexByName(projects []Project, name string) int {
	normalized := normalizeDisplayName(name)
	if normalized == "" {
		return -1
	}
	for i := range projects {
		if strings.EqualFold(projects[i].Name, normalized) {
			return i
		}
	}
	return -1
}

// projectWorkspacePaths — пути привязанных к проекту workspace по реестру (порядок
// имён; отсутствующие в реестре имена пропускаются).
func projectWorkspacePaths(names []string, workspaces []Workspace) []string {
	out := make([]string, 0, len(names))
	for _, name := range names {
		if idx := workspaceIndexByName(workspaces, name); idx >= 0 {
			out = append(out, workspaces[idx].Path)
		}
	}
	return out
}

// projectAllPaths — явные пути проекта и пути его workspace (дедуп по sameProjectPath;
// порядок: Paths, затем Workspaces).
func projectAllPaths(p Project, workspaces []Workspace) []string {
	out := make([]string, 0, len(p.Paths)+len(p.Workspaces))
	add := func(path string) {
		for _, existing := range out {
			if sameProjectPath(existing, path) {
				return
			}
		}
		out = append(out, path)
	}
	for _, path := range p.Paths {
		add(path)
	}
	for _, path := range projectWorkspacePaths(p.Workspaces, workspaces) {
		add(path)
	}
	return out
}

// ProjectPaths возвращает все пути проекта: явные Paths и пути привязанных к нему
// именованных workspace (резолв по реестру workspaces.json в порядке Project.Workspaces;
// отсутствующие в реестре имена пропускаются), без дублей.
func (s *Store) ProjectPaths(p Project) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(p.Workspaces) == 0 {
		return append([]string(nil), p.Paths...), nil
	}
	workspaces, err := s.loadWorkspacesLocked()
	if err != nil {
		return nil, err
	}
	return projectAllPaths(p, workspaces), nil
}

// projectVCSLocked определяет VCS проекта по явным путям и путям привязанных workspace.
func (s *Store) projectVCSLocked(paths, workspaceNames []string) string {
	all := append([]string(nil), paths...)
	if len(workspaceNames) > 0 {
		if workspaces, err := s.loadWorkspacesLocked(); err == nil {
			all = append(all, projectWorkspacePaths(workspaceNames, workspaces)...)
		}
	}
	return detectVCS(all)
}

func normalizeExistingDir(raw, keyPrefix string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", storageErr(keyPrefix + ".pathEmpty")
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		return "", storageErr(keyPrefix+".pathAbs", raw, err)
	}
	abs = filepath.Clean(abs)
	info, err := os.Stat(abs)
	if err != nil {
		return "", storageErr(keyPrefix+".pathMissing", abs, err)
	}
	if !info.IsDir() {
		return "", storageErr(keyPrefix+".pathNotDir", abs)
	}
	return abs, nil
}

func normalizeProjectPath(raw string) (string, error) {
	return normalizeExistingDir(raw, "storage.project")
}

func detectVCS(paths []string) string {
	hasGit, hasSVN := false, false
	for _, path := range paths {
		if info, err := os.Stat(filepath.Join(path, ".git")); err == nil {
			_ = info
			hasGit = true
		}
		if info, err := os.Stat(filepath.Join(path, ".svn")); err == nil {
			_ = info
			hasSVN = true
		}
	}
	switch {
	case hasGit:
		return "git"
	case hasSVN:
		return "svn"
	default:
		return "unknown"
	}
}

func (s *Store) projectsFile() string {
	return filepath.Join(s.dataDir, "projects.json")
}

func (s *Store) loadProjectsLocked() ([]Project, error) {
	data, err := os.ReadFile(s.projectsFile())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil, nil
	}
	var projects []Project
	if err := json.Unmarshal(data, &projects); err != nil {
		return nil, storageErr("storage.project.corrupted", err)
	}
	return projects, nil
}

func (s *Store) saveProjectsLocked(projects []Project) error {
	if err := os.MkdirAll(s.dataDir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(projects, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(s.projectsFile(), append(data, '\n'), 0o644)
}

// ListProjects возвращает проекты, отсортированные по имени.
func (s *Store) ListProjects() ([]Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	projects, err := s.loadProjectsLocked()
	if err != nil {
		return nil, err
	}
	sort.SliceStable(projects, func(i, j int) bool { return projects[i].Name < projects[j].Name })
	if projects == nil {
		projects = []Project{}
	}
	return projects, nil
}

// GetProject возвращает проект по имени или nil.
func (s *Store) GetProject(name string) (*Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.getProjectLocked(name)
}

func (s *Store) getProjectLocked(name string) (*Project, error) {
	projects, err := s.loadProjectsLocked()
	if err != nil {
		return nil, err
	}
	if idx := projectIndexByName(projects, name); idx >= 0 {
		p := projects[idx]
		return &p, nil
	}
	return nil, nil
}

func sameProjectPath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// AddProject добавляет проект: человекочитаемое имя (уникальное без учёта регистра),
// 1+ существующих папок и/или привязанных именованных workspace (хотя бы один источник).
func (s *Store) AddProject(project Project) (Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return Project{}, err
	}
	defer release()
	name := normalizeDisplayName(project.Name)
	if err := ValidateProjectName(name); err != nil {
		return Project{}, err
	}
	paths, err := normalizeProjectPaths(project.Paths)
	if err != nil {
		return Project{}, err
	}
	workspaces, err := s.validateWorkspaceLinksLocked(normalizeNameList(project.Workspaces), nil)
	if err != nil {
		return Project{}, err
	}
	if len(paths) == 0 && len(workspaces) == 0 {
		return Project{}, storageErr("storage.project.sourcesRequired")
	}
	if len(workspaces) == 0 {
		workspaces = nil
	}
	projects, err := s.loadProjectsLocked()
	if err != nil {
		return Project{}, err
	}
	if projectIndexByName(projects, name) >= 0 {
		return Project{}, storageErr("storage.project.exists", name)
	}
	now := nowStamp()
	vcs := strings.ToLower(strings.TrimSpace(project.VCS))
	if vcs == "" {
		vcs = s.projectVCSLocked(paths, workspaces)
	}
	created := Project{
		Name:        name,
		Description: strings.TrimSpace(project.Description),
		Paths:       paths,
		Workspaces:  workspaces,
		VCS:         vcs,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	projects = append(projects, created)
	sort.SliceStable(projects, func(i, j int) bool { return projects[i].Name < projects[j].Name })
	if err := s.saveProjectsLocked(projects); err != nil {
		return Project{}, err
	}
	return created, nil
}

// RemoveProject удаляет проект по имени. Проект, на который ссылаются сессии или задачи, не удаляется.
func (s *Store) RemoveProject(name string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return false, err
	}
	defer release()
	projects, err := s.loadProjectsLocked()
	if err != nil {
		return false, err
	}
	idx := projectIndexByName(projects, name)
	if idx < 0 {
		return false, nil
	}
	canonical := projects[idx].Name
	sessions, err := s.readAllSessionsLocked()
	if err != nil {
		return false, err
	}
	for i := range sessions {
		if sessionReferencesProject(&sessions[i], canonical) {
			return false, storageErr("storage.project.inUse", canonical)
		}
	}
	tasks, err := s.allTasksLocked()
	if err != nil {
		return false, err
	}
	for i := range tasks {
		if containsNameFold(tasks[i].Projects, canonical) {
			return false, storageErr("storage.project.inUse", canonical)
		}
	}
	kept := make([]Project, 0, len(projects))
	for i, p := range projects {
		if i == idx {
			continue
		}
		kept = append(kept, p)
	}
	if err := s.saveProjectsLocked(kept); err != nil {
		return false, err
	}
	return true, nil
}

func sessionReferencesProject(session *Session, name string) bool {
	return strings.EqualFold(session.Project, name) || containsNameFold(session.Projects, name)
}

// RenameProject переименовывает проект и обновляет ссылки в сессиях и задачах.
func (s *Store) RenameProject(oldName, newName string) (Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return Project{}, err
	}
	defer release()
	newName = normalizeDisplayName(newName)
	if err := ValidateProjectName(newName); err != nil {
		return Project{}, err
	}
	projects, err := s.loadProjectsLocked()
	if err != nil {
		return Project{}, err
	}
	idx := projectIndexByName(projects, oldName)
	if idx < 0 {
		return Project{}, storageErr("storage.project.notFound", oldName)
	}
	old := projects[idx].Name
	if old == newName {
		return projects[idx], nil
	}
	if other := projectIndexByName(projects, newName); other >= 0 && other != idx {
		return Project{}, storageErr("storage.project.exists", newName)
	}
	projects[idx].Name = newName
	projects[idx].UpdatedAt = nowStamp()
	updated := projects[idx]
	sort.SliceStable(projects, func(i, j int) bool { return projects[i].Name < projects[j].Name })
	if err := s.saveProjectsLocked(projects); err != nil {
		return Project{}, err
	}
	sessions, err := s.readAllSessionsLocked()
	if err != nil {
		return Project{}, err
	}
	for i := range sessions {
		session := sessions[i]
		renamed, changed := replaceProjectName(session.Projects, old, newName)
		if !changed {
			continue
		}
		session.Projects = renamed
		session.Project = ""
		session.normalizeLinks()
		if err := s.writeSessionLocked(session); err != nil {
			return Project{}, err
		}
	}
	tasks, err := s.allTasksLocked()
	if err != nil {
		return Project{}, err
	}
	for i := range tasks {
		task := tasks[i]
		renamed, changed := replaceProjectName(task.Projects, old, newName)
		if !changed {
			continue
		}
		task.Projects = renamed
		if err := s.writeTaskLocked(task); err != nil {
			return Project{}, err
		}
	}
	return updated, nil
}

func replaceProjectName(names []string, oldName, newName string) ([]string, bool) {
	if len(names) == 0 {
		return names, false
	}
	out := make([]string, 0, len(names))
	seen := map[string]bool{}
	changed := false
	for _, name := range names {
		next := name
		if strings.EqualFold(name, oldName) {
			next = newName
			changed = true
		}
		key := foldName(next)
		if seen[key] {
			changed = true
			continue
		}
		seen[key] = true
		out = append(out, next)
	}
	if !changed {
		return names, false
	}
	return out, true
}

// SetProjectDescription обновляет описание проекта.
func (s *Store) SetProjectDescription(name, description string) (Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return Project{}, err
	}
	defer release()
	projects, err := s.loadProjectsLocked()
	if err != nil {
		return Project{}, err
	}
	idx := projectIndexByName(projects, name)
	if idx < 0 {
		return Project{}, storageErr("storage.project.notFound", name)
	}
	projects[idx].Description = strings.TrimSpace(description)
	projects[idx].UpdatedAt = nowStamp()
	if err := s.saveProjectsLocked(projects); err != nil {
		return Project{}, err
	}
	return projects[idx], nil
}

// SetProjectPaths заменяет явные пути проекта (можно пусто, если есть привязанные
// workspace) и пересчитывает VCS.
func (s *Store) SetProjectPaths(name string, paths []string) (Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return Project{}, err
	}
	defer release()
	projects, err := s.loadProjectsLocked()
	if err != nil {
		return Project{}, err
	}
	idx := projectIndexByName(projects, name)
	if idx < 0 {
		return Project{}, storageErr("storage.project.notFound", name)
	}
	normalized, err := normalizeProjectPaths(paths)
	if err != nil {
		return Project{}, err
	}
	if len(normalized) == 0 && len(projects[idx].Workspaces) == 0 {
		return Project{}, storageErr("storage.project.sourcesRequired")
	}
	projects[idx].Paths = normalized
	projects[idx].VCS = s.projectVCSLocked(normalized, projects[idx].Workspaces)
	projects[idx].UpdatedAt = nowStamp()
	if err := s.saveProjectsLocked(projects); err != nil {
		return Project{}, err
	}
	return projects[idx], nil
}

// SetProjectWorkspaces заменяет список привязанных к проекту именованных workspace
// (канонические имена из реестра; дубликаты убираются; уже привязанные архивные
// остаются допустимыми, новые архивные отклоняются). Проект без явных путей не может
// остаться без workspace (storage.project.sourcesRequired). VCS пересчитывается.
func (s *Store) SetProjectWorkspaces(name string, workspaces []string) (Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return Project{}, err
	}
	defer release()
	projects, err := s.loadProjectsLocked()
	if err != nil {
		return Project{}, err
	}
	idx := projectIndexByName(projects, name)
	if idx < 0 {
		return Project{}, storageErr("storage.project.notFound", name)
	}
	canonical, err := s.validateWorkspaceLinksLocked(normalizeNameList(workspaces), projects[idx].Workspaces)
	if err != nil {
		return Project{}, err
	}
	if len(projects[idx].Paths) == 0 && len(canonical) == 0 {
		return Project{}, storageErr("storage.project.sourcesRequired")
	}
	if len(canonical) == 0 {
		canonical = nil
	}
	projects[idx].Workspaces = canonical
	projects[idx].VCS = s.projectVCSLocked(projects[idx].Paths, canonical)
	projects[idx].UpdatedAt = nowStamp()
	if err := s.saveProjectsLocked(projects); err != nil {
		return Project{}, err
	}
	return projects[idx], nil
}

// SetProjectArchived помечает проект архивным или возвращает его в активные.
func (s *Store) SetProjectArchived(name string, archived bool) (Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return Project{}, err
	}
	defer release()
	projects, err := s.loadProjectsLocked()
	if err != nil {
		return Project{}, err
	}
	idx := projectIndexByName(projects, name)
	if idx < 0 {
		return Project{}, storageErr("storage.project.notFound", name)
	}
	projects[idx].Archived = archived
	projects[idx].UpdatedAt = nowStamp()
	if err := s.saveProjectsLocked(projects); err != nil {
		return Project{}, err
	}
	return projects[idx], nil
}

func normalizeProjectPaths(paths []string) ([]string, error) {
	out := make([]string, 0, len(paths))
	for _, raw := range paths {
		abs, err := normalizeProjectPath(raw)
		if err != nil {
			return nil, err
		}
		duplicate := false
		for _, existing := range out {
			if sameProjectPath(existing, abs) {
				duplicate = true
				break
			}
		}
		if !duplicate {
			out = append(out, abs)
		}
	}
	return out, nil
}

// validateProjectLinksLocked проверяет, что проекты существуют и активны,
// если только имя уже не привязано (existing) — тогда архивный проект допустим.
// Возвращает канонические имена из реестра (в порядке входа, без дублей по регистру).
func (s *Store) validateProjectLinksLocked(names, existing []string) ([]string, error) {
	projects, err := s.loadProjectsLocked()
	if err != nil {
		return nil, err
	}
	missing := []string{}
	canonical := make([]string, 0, len(names))
	seen := map[string]bool{}
	for _, name := range names {
		idx := projectIndexByName(projects, name)
		if idx < 0 {
			missing = append(missing, name)
			continue
		}
		p := projects[idx]
		key := foldName(p.Name)
		if seen[key] {
			continue
		}
		seen[key] = true
		canonical = append(canonical, p.Name)
	}
	if len(missing) > 0 {
		return nil, storageErr("storage.task.unknownProjects", strings.Join(missing, ", "))
	}
	for _, name := range canonical {
		idx := projectIndexByName(projects, name)
		if projects[idx].Archived && !containsNameFold(existing, projects[idx].Name) {
			return nil, storageErr("storage.project.archived", projects[idx].Name)
		}
	}
	return canonical, nil
}

// normalizeNameList обрезает пробелы и убирает дубли (без учёта регистра), сохраняя порядок.
func normalizeNameList(names []string) []string {
	out := make([]string, 0, len(names))
	seen := map[string]bool{}
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		key := foldName(name)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, name)
	}
	return out
}
