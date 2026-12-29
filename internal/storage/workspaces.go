package storage

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"ares/internal/fsutil"
)

// workspaceNameRe — человекочитаемое имя рабочего пространства: буквы любого алфавита
// (включая заглавные и кириллицу), цифры, пробел, '-', '_', '.'; первый символ — буква
// или цифра; длина 1..64 символа (Go regexp считает руны).
var workspaceNameRe = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} _.-]{0,63}$`)

// normalizeWorkspaceName обрезает края и схлопывает внутренние последовательности
// пробельных символов в один пробел.
func normalizeWorkspaceName(raw string) string {
	return strings.Join(strings.Fields(raw), " ")
}

// Workspace — именованная рабочая директория.
type Workspace struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	Archived  bool   `json:"archived,omitempty"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

func validateWorkspaceName(name string) error {
	if !workspaceNameRe.MatchString(name) || strings.Contains(name, "..") {
		return storageErr("storage.workspace.badName", name)
	}
	return nil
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
	for i := range workspaces {
		if workspaces[i].Name == name {
			ws := workspaces[i]
			return &ws, nil
		}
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
	name := normalizeWorkspaceName(ws.Name)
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

// RenameWorkspace переименовывает рабочее пространство и обновляет ссылки в сессиях.
func (s *Store) RenameWorkspace(oldName, newName string) (Workspace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return Workspace{}, err
	}
	defer release()
	newName = normalizeWorkspaceName(newName)
	if err := validateWorkspaceName(newName); err != nil {
		return Workspace{}, err
	}
	workspaces, err := s.loadWorkspacesLocked()
	if err != nil {
		return Workspace{}, err
	}
	idx := -1
	for i := range workspaces {
		if workspaces[i].Name == oldName {
			idx = i
			break
		}
	}
	if idx < 0 {
		return Workspace{}, storageErr("storage.workspace.notFound", oldName)
	}
	if oldName == newName {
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
		renamed, changed := replaceProjectName(session.WorkspaceNames, oldName, newName)
		if !changed {
			continue
		}
		session.WorkspaceNames = renamed
		if err := s.writeSessionLocked(session); err != nil {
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
	idx := -1
	for i := range workspaces {
		if workspaces[i].Name == name {
			idx = i
			break
		}
	}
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
	idx := -1
	for i := range workspaces {
		if workspaces[i].Name == name {
			idx = i
			break
		}
	}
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

// RemoveWorkspace удаляет рабочее пространство, если на него не ссылаются сессии.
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
	found := false
	for _, ws := range workspaces {
		if ws.Name == name {
			found = true
			break
		}
	}
	if !found {
		return false, nil
	}
	sessions, err := s.readAllSessionsLocked()
	if err != nil {
		return false, err
	}
	for i := range sessions {
		if containsString(sessions[i].WorkspaceNames, name) {
			return false, storageErr("storage.workspace.inUse", name)
		}
	}
	kept := make([]Workspace, 0, len(workspaces))
	for _, ws := range workspaces {
		if ws.Name == name {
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
// если только имя уже не привязано к сессии.
func (s *Store) validateWorkspaceLinksLocked(names, existing []string) error {
	workspaces, err := s.loadWorkspacesLocked()
	if err != nil {
		return err
	}
	byName := make(map[string]Workspace, len(workspaces))
	for _, ws := range workspaces {
		byName[ws.Name] = ws
	}
	for _, name := range names {
		if _, ok := byName[name]; !ok {
			return storageErr("storage.workspace.notFound", name)
		}
	}
	for _, name := range names {
		if byName[name].Archived && !containsString(existing, name) {
			return storageErr("storage.workspace.archived", name)
		}
	}
	return nil
}
