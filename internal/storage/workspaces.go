package storage

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"ares/internal/fsutil"
)

// Workspace — именованная рабочая директория.
type Workspace struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	Archived  bool   `json:"archived,omitempty"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

func validateWorkspaceName(name string) error {
	if !validateDisplayName(name) {
		return storageErr("storage.workspace.badName", name)
	}
	return nil
}

// workspaceIndexByName ищет workspace по имени без учёта регистра (имя нормализуется:
// края обрезаются, внутренние пробелы схлопываются); -1 — не найден.
func workspaceIndexByName(workspaces []Workspace, name string) int {
	normalized := normalizeDisplayName(name)
	if normalized == "" {
		return -1
	}
	for i := range workspaces {
		if strings.EqualFold(workspaces[i].Name, normalized) {
			return i
		}
	}
	return -1
}

func normalizeWorkspacePath(raw string) (string, error) {
	return normalizeExistingDir(raw, "storage.workspace")
}

func (s *Store) workspacesFile() string {
	return filepath.Join(s.dataDir, "workspaces.json")
}

func (s *Store) loadWorkspacesLocked() ([]Workspace, error) {
	data, err := os.ReadFile(s.workspacesFile())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil, nil
	}
	var workspaces []Workspace
	if err := json.Unmarshal(data, &workspaces); err != nil {
		return nil, storageErr("storage.workspace.corrupted", err)
	}
	return workspaces, nil
}

func (s *Store) saveWorkspacesLocked(workspaces []Workspace) error {
	if err := os.MkdirAll(s.dataDir, 0o755); err != nil {
		return err
	}
	sort.SliceStable(workspaces, func(i, j int) bool { return workspaces[i].Name < workspaces[j].Name })
	data, err := json.MarshalIndent(workspaces, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(s.workspacesFile(), append(data, '\n'), 0o644)
}

// ListWorkspaces возвращает все рабочие пространства (включая архивные), по имени.
func (s *Store) ListWorkspaces() ([]Workspace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	workspaces, err := s.loadWorkspacesLocked()
	if err != nil {
		return nil, err
	}
	sort.SliceStable(workspaces, func(i, j int) bool { return workspaces[i].Name < workspaces[j].Name })
	if workspaces == nil {
		workspaces = []Workspace{}
	}
	return workspaces, nil
}

// GetWorkspace возвращает рабочее пространство по имени или nil.
func (s *Store) GetWorkspace(name string) (*Workspace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.getWorkspaceLocked(name)
}

func (s *Store) getWorkspaceLocked(name string) (*Workspace, error) {
	workspaces, err := s.loadWorkspacesLocked()
	if err != nil {
		return nil, err
	}
	if idx := workspaceIndexByName(workspaces, name); idx >= 0 {
		ws := workspaces[idx]
		return &ws, nil
	}
	return nil, nil
}

// AddWorkspace добавляет именованное рабочее пространство с существующим каталогом.
func (s *Store) AddWorkspace(ws Workspace) (Workspace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return Workspace{}, err
	}
	defer release()
	name := normalizeDisplayName(ws.Name)
	if err := validateWorkspaceName(name); err != nil {
		return Workspace{}, err
	}
	path, err := normalizeWorkspacePath(ws.Path)
	if err != nil {
		return Workspace{}, err
	}
	workspaces, err := s.loadWorkspacesLocked()
	if err != nil {
		return Workspace{}, err
	}
	for _, existing := range workspaces {
		if strings.EqualFold(existing.Name, name) {
			return Workspace{}, storageErr("storage.workspace.exists", name)
		}
	}
	now := nowStamp()
	created := Workspace{Name: name, Path: path, CreatedAt: now, UpdatedAt: now}
	workspaces = append(workspaces, created)
	if err := s.saveWorkspacesLocked(workspaces); err != nil {
		return Workspace{}, err
	}
	return created, nil
}

// RenameWorkspace переименовывает рабочее пространство и обновляет ссылки в сессиях и проектах.
func (s *Store) RenameWorkspace(oldName, newName string) (Workspace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return Workspace{}, err
	}
	defer release()
	newName = normalizeDisplayName(newName)
	if err := validateWorkspaceName(newName); err != nil {
		return Workspace{}, err
	}
	workspaces, err := s.loadWorkspacesLocked()
	if err != nil {
		return Workspace{}, err
	}
	idx := workspaceIndexByName(workspaces, oldName)
	if idx < 0 {
		return Workspace{}, storageErr("storage.workspace.notFound", oldName)
	}
	old := workspaces[idx].Name
	if old == newName {
		return workspaces[idx], nil
	}
	for i, existing := range workspaces {
		if i != idx && strings.EqualFold(existing.Name, newName) {
			return Workspace{}, storageErr("storage.workspace.exists", newName)
		}
	}
	workspaces[idx].Name = newName
	workspaces[idx].UpdatedAt = nowStamp()
	updated := workspaces[idx]
	if err := s.saveWorkspacesLocked(workspaces); err != nil {
		return Workspace{}, err
	}
	sessions, err := s.readAllSessionsLocked()
	if err != nil {
		return Workspace{}, err
	}
	for i := range sessions {
		session := sessions[i]
		renamed, changed := replaceProjectName(session.WorkspaceNames, old, newName)
		if !changed {
			continue
		}
		session.WorkspaceNames = renamed
		if err := s.writeSessionLocked(session); err != nil {
			return Workspace{}, err
		}
	}
	projects, err := s.loadProjectsLocked()
	if err != nil {
		return Workspace{}, err
	}
	projectsChanged := false
	for i := range projects {
		renamed, changed := replaceProjectName(projects[i].Workspaces, old, newName)
		if !changed {
			continue
		}
		projects[i].Workspaces = renamed
		projects[i].UpdatedAt = nowStamp()
		projectsChanged = true
	}
	if projectsChanged {
		if err := s.saveProjectsLocked(projects); err != nil {
			return Workspace{}, err
		}
	}
	return updated, nil
}

// SetWorkspacePath меняет путь рабочего пространства.
func (s *Store) SetWorkspacePath(name, path string) (Workspace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return Workspace{}, err
	}
	defer release()
	abs, err := normalizeWorkspacePath(path)
	if err != nil {
		return Workspace{}, err
	}
	workspaces, err := s.loadWorkspacesLocked()
	if err != nil {
		return Workspace{}, err
	}
	idx := workspaceIndexByName(workspaces, name)
	if idx < 0 {
		return Workspace{}, storageErr("storage.workspace.notFound", name)
	}
	workspaces[idx].Path = abs
	workspaces[idx].UpdatedAt = nowStamp()
	updated := workspaces[idx]
	if err := s.saveWorkspacesLocked(workspaces); err != nil {
		return Workspace{}, err
	}
	return updated, nil
}

// SetWorkspaceArchived помечает рабочее пространство архивным или возвращает в активные.
func (s *Store) SetWorkspaceArchived(name string, archived bool) (Workspace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return Workspace{}, err
	}
	defer release()
	workspaces, err := s.loadWorkspacesLocked()
	if err != nil {
		return Workspace{}, err
	}
	idx := workspaceIndexByName(workspaces, name)
	if idx < 0 {
		return Workspace{}, storageErr("storage.workspace.notFound", name)
	}
	workspaces[idx].Archived = archived
	workspaces[idx].UpdatedAt = nowStamp()
	updated := workspaces[idx]
	if err := s.saveWorkspacesLocked(workspaces); err != nil {
		return Workspace{}, err
	}
	return updated, nil
}

// RemoveWorkspace удаляет рабочее пространство, если на него не ссылаются сессии или проекты.
func (s *Store) RemoveWorkspace(name string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return false, err
	}
	defer release()
	workspaces, err := s.loadWorkspacesLocked()
	if err != nil {
		return false, err
	}
	idx := workspaceIndexByName(workspaces, name)
	if idx < 0 {
		return false, nil
	}
	canonical := workspaces[idx].Name
	sessions, err := s.readAllSessionsLocked()
	if err != nil {
		return false, err
	}
	for i := range sessions {
		if containsNameFold(sessions[i].WorkspaceNames, canonical) {
			return false, storageErr("storage.workspace.inUse", canonical)
		}
	}
	projects, err := s.loadProjectsLocked()
	if err != nil {
		return false, err
	}
	for i := range projects {
		if containsNameFold(projects[i].Workspaces, canonical) {
			return false, storageErr("storage.workspace.inUse", canonical)
		}
	}
	kept := make([]Workspace, 0, len(workspaces))
	for i, ws := range workspaces {
		if i == idx {
			continue
		}
		kept = append(kept, ws)
	}
	if err := s.saveWorkspacesLocked(kept); err != nil {
		return false, err
	}
	return true, nil
}

// validateWorkspaceLinksLocked проверяет, что пространства существуют и не архивные,
// если только имя уже не привязано к сессии. Возвращает канонические имена из реестра
// (в порядке входа, без дублей по регистру).
func (s *Store) validateWorkspaceLinksLocked(names, existing []string) ([]string, error) {
	workspaces, err := s.loadWorkspacesLocked()
	if err != nil {
		return nil, err
	}
	canonical := make([]string, 0, len(names))
	seen := map[string]bool{}
	for _, name := range names {
		idx := workspaceIndexByName(workspaces, name)
		if idx < 0 {
			return nil, storageErr("storage.workspace.notFound", name)
		}
		ws := workspaces[idx]
		key := foldName(ws.Name)
		if seen[key] {
			continue
		}
		seen[key] = true
		canonical = append(canonical, ws.Name)
	}
	for _, name := range canonical {
		idx := workspaceIndexByName(workspaces, name)
		if workspaces[idx].Archived && !containsNameFold(existing, workspaces[idx].Name) {
			return nil, storageErr("storage.workspace.archived", workspaces[idx].Name)
		}
	}
	return canonical, nil
}
