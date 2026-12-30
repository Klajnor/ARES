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

func (s *Store) favoritesFile() string {
	return filepath.Join(s.dataDir, "favorites.json")
}

func (s *Store) loadFavoritesLocked() ([]string, error) {
	data, err := os.ReadFile(s.favoritesFile())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []string{}, nil
		}
		return nil, err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return []string{}, nil
	}
	var favorites []string
	if err := json.Unmarshal(data, &favorites); err != nil {
		return nil, storageErr("storage.favorites.corrupted", err)
	}
	if favorites == nil {
		favorites = []string{}
	}
	return favorites, nil
}

func (s *Store) saveFavoritesLocked(favorites []string) error {
	if err := os.MkdirAll(s.dataDir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(favorites, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(s.favoritesFile(), append(data, '\n'), 0o644)
}

func sortFavorites(favorites []string) {
	sort.SliceStable(favorites, func(i, j int) bool {
		a, b := strings.ToLower(favorites[i]), strings.ToLower(favorites[j])
		if a != b {
			return a < b
		}
		return favorites[i] < favorites[j]
	})
}

// ListFavorites возвращает избранные каталоги (сортировка без учёта регистра).
func (s *Store) ListFavorites() ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	favorites, err := s.loadFavoritesLocked()
	if err != nil {
		return nil, err
	}
	sortFavorites(favorites)
	return favorites, nil
}

// AddFavorite добавляет существующий каталог в избранное (идемпотентно).
func (s *Store) AddFavorite(path string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return "", err
	}
	defer release()
	abs, err := normalizeProjectPath(path)
	if err != nil {
		return "", err
	}
	favorites, err := s.loadFavoritesLocked()
	if err != nil {
		return "", err
	}
	for _, existing := range favorites {
		if sameProjectPath(existing, abs) {
			return abs, nil
		}
	}
	favorites = append(favorites, abs)
	sortFavorites(favorites)
	if err := s.saveFavoritesLocked(favorites); err != nil {
		return "", err
	}
	return abs, nil
}

// RemoveFavorite удаляет путь из избранного (путь нормализуется лексически).
func (s *Store) RemoveFavorite(path string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return false, err
	}
	defer release()
	abs, err := normalizeLexicalPath(path)
	if err != nil {
		return false, err
	}
	favorites, err := s.loadFavoritesLocked()
	if err != nil {
		return false, err
	}
	kept := make([]string, 0, len(favorites))
	removed := false
	for _, existing := range favorites {
		if sameProjectPath(existing, abs) {
			removed = true
			continue
		}
		kept = append(kept, existing)
	}
	if !removed {
		return false, nil
	}
	if err := s.saveFavoritesLocked(kept); err != nil {
		return false, err
	}
	return true, nil
}

func normalizeLexicalPath(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", storageErr("storage.project.pathEmpty")
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		return "", storageErr("storage.project.pathAbs", raw, err)
	}
	return filepath.Clean(abs), nil
}

func (s *Store) sessionOrErrLocked(sessionID string) (*Session, error) {
	session, err := s.getSessionLocked(sessionID)
	if err != nil {
		return nil, err
	}
	if session == nil {
		return nil, storageErr("storage.session.notFound", sessionID)
	}
	return session, nil
}

// SetSessionWorkspaces заменяет явные рабочие директории сессии (пустой список — очистить).
func (s *Store) SetSessionWorkspaces(sessionID string, paths []string) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return nil, err
	}
	defer release()
	session, err := s.sessionOrErrLocked(sessionID)
	if err != nil {
		return nil, err
	}
	normalized := make([]string, 0, len(paths))
	for _, raw := range paths {
		abs, err := normalizeProjectPath(raw)
		if err != nil {
			return nil, err
		}
		duplicate := false
		for _, existing := range normalized {
			if sameProjectPath(existing, abs) {
				duplicate = true
				break
			}
		}
		if !duplicate {
			normalized = append(normalized, abs)
		}
	}
	if len(normalized) == 0 {
		normalized = nil
	}
	session.Workspaces = normalized
	session.UpdatedAt = nowStamp()
	if err := s.writeSessionLocked(*session); err != nil {
		return nil, err
	}
	return session, nil
}

// AddSessionWorkspace добавляет рабочую директорию сессии (идемпотентно).
func (s *Store) AddSessionWorkspace(sessionID, path string) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return nil, err
	}
	defer release()
	abs, err := normalizeProjectPath(path)
	if err != nil {
		return nil, err
	}
	session, err := s.sessionOrErrLocked(sessionID)
	if err != nil {
		return nil, err
	}
	for _, existing := range session.Workspaces {
		if sameProjectPath(existing, abs) {
			return session, nil
		}
	}
	session.Workspaces = append(session.Workspaces, abs)
	session.UpdatedAt = nowStamp()
	if err := s.writeSessionLocked(*session); err != nil {
		return nil, err
	}
	return session, nil
}

// RemoveSessionWorkspace удаляет рабочую директорию сессии (сравнение без учёта регистра на Windows).
// Возвращает true, если запись действительно была удалена.
func (s *Store) RemoveSessionWorkspace(sessionID, path string) (*Session, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return nil, false, err
	}
	defer release()
	abs, err := normalizeLexicalPath(path)
	if err != nil {
		return nil, false, err
	}
	session, err := s.sessionOrErrLocked(sessionID)
	if err != nil {
		return nil, false, err
	}
	kept := make([]string, 0, len(session.Workspaces))
	removed := false
	for _, existing := range session.Workspaces {
		if sameProjectPath(existing, abs) {
			removed = true
			continue
		}
		kept = append(kept, existing)
	}
	if !removed {
		return session, false, nil
	}
	if len(kept) == 0 {
		kept = nil
	}
	session.Workspaces = kept
	session.UpdatedAt = nowStamp()
	if err := s.writeSessionLocked(*session); err != nil {
		return nil, false, err
	}
	return session, true, nil
}

// SetSessionProjects заменяет список проектов сессии (пустой список — отвязать все).
func (s *Store) SetSessionProjects(sessionID string, names []string) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return nil, err
	}
	defer release()
	session, err := s.sessionOrErrLocked(sessionID)
	if err != nil {
		return nil, err
	}
	normalized := normalizeNameList(names)
	canonical, err := s.validateProjectLinksLocked(normalized, session.Projects)
	if err != nil {
		return nil, err
	}
	session.Projects = canonical
	session.Project = ""
	session.normalizeLinks()
	session.UpdatedAt = nowStamp()
	if err := s.writeSessionLocked(*session); err != nil {
		return nil, err
	}
	return session, nil
}

// AddSessionProject добавляет проект к сессии (идемпотентно).
func (s *Store) AddSessionProject(sessionID, name string) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return nil, err
	}
	defer release()
	session, err := s.sessionOrErrLocked(sessionID)
	if err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	canonical, err := s.validateProjectLinksLocked([]string{name}, session.Projects)
	if err != nil {
		return nil, err
	}
	canon := canonical[0]
	if containsNameFold(session.Projects, canon) {
		return session, nil
	}
	session.Projects = append(session.Projects, canon)
	session.Project = ""
	session.normalizeLinks()
	session.UpdatedAt = nowStamp()
	if err := s.writeSessionLocked(*session); err != nil {
		return nil, err
	}
	return session, nil
}

// RemoveSessionProject убирает проект у сессии. Возвращает true, если ссылка была удалена.
func (s *Store) RemoveSessionProject(sessionID, name string) (*Session, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return nil, false, err
	}
	defer release()
	name = normalizeDisplayName(name)
	session, err := s.sessionOrErrLocked(sessionID)
	if err != nil {
		return nil, false, err
	}
	kept := make([]string, 0, len(session.Projects))
	removed := false
	for _, existing := range session.Projects {
		if strings.EqualFold(existing, name) {
			removed = true
			continue
		}
		kept = append(kept, existing)
	}
	if !removed {
		return session, false, nil
	}
	session.Projects = kept
	session.Project = ""
	session.normalizeLinks()
	session.UpdatedAt = nowStamp()
	if err := s.writeSessionLocked(*session); err != nil {
		return nil, false, err
	}
	return session, true, nil
}

// SetSessionProject привязывает проект к сессии ("" — отвязать).
func (s *Store) SetSessionProject(sessionID, project string) (*Session, error) {
	project = strings.TrimSpace(project)
	if project == "" {
		return s.SetSessionProjects(sessionID, nil)
	}
	return s.SetSessionProjects(sessionID, []string{project})
}

// SetSessionWorkspaceNames заменяет список именованных рабочих пространств сессии.
func (s *Store) SetSessionWorkspaceNames(sessionID string, names []string) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return nil, err
	}
	defer release()
	session, err := s.sessionOrErrLocked(sessionID)
	if err != nil {
		return nil, err
	}
	normalized := normalizeNameList(names)
	canonical, err := s.validateWorkspaceLinksLocked(normalized, session.WorkspaceNames)
	if err != nil {
		return nil, err
	}
	if len(canonical) == 0 {
		canonical = nil
	}
	session.WorkspaceNames = canonical
	session.UpdatedAt = nowStamp()
	if err := s.writeSessionLocked(*session); err != nil {
		return nil, err
	}
	return session, nil
}

// AddSessionWorkspaceName добавляет именованное рабочее пространство к сессии (идемпотентно).
func (s *Store) AddSessionWorkspaceName(sessionID, name string) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return nil, err
	}
	defer release()
	session, err := s.sessionOrErrLocked(sessionID)
	if err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	canonical, err := s.validateWorkspaceLinksLocked([]string{name}, session.WorkspaceNames)
	if err != nil {
		return nil, err
	}
	canon := canonical[0]
	if containsNameFold(session.WorkspaceNames, canon) {
		return session, nil
	}
	session.WorkspaceNames = append(session.WorkspaceNames, canon)
	session.UpdatedAt = nowStamp()
	if err := s.writeSessionLocked(*session); err != nil {
		return nil, err
	}
	return session, nil
}

// RemoveSessionWorkspaceName убирает именованное рабочее пространство у сессии.
func (s *Store) RemoveSessionWorkspaceName(sessionID, name string) (*Session, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return nil, false, err
	}
	defer release()
	name = normalizeDisplayName(name)
	session, err := s.sessionOrErrLocked(sessionID)
	if err != nil {
		return nil, false, err
	}
	kept := make([]string, 0, len(session.WorkspaceNames))
	removed := false
	for _, existing := range session.WorkspaceNames {
		if strings.EqualFold(existing, name) {
			removed = true
			continue
		}
		kept = append(kept, existing)
	}
	if !removed {
		return session, false, nil
	}
	if len(kept) == 0 {
		kept = nil
	}
	session.WorkspaceNames = kept
	session.UpdatedAt = nowStamp()
	if err := s.writeSessionLocked(*session); err != nil {
		return nil, false, err
	}
	return session, true, nil
}

// SetSessionTask привязывает сессию к задаче ("" — отвязать; задача остаётся).
func (s *Store) SetSessionTask(sessionID, taskID string) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return nil, err
	}
	defer release()
	session, err := s.sessionOrErrLocked(sessionID)
	if err != nil {
		return nil, err
	}
	taskID = strings.TrimSpace(taskID)
	var task *Task
	if taskID != "" {
		task, err = s.getTaskLocked(taskID)
		if err != nil {
			return nil, err
		}
		if task == nil {
			return nil, storageErr("storage.task.notFound", taskID)
		}
	}
	previousTaskID := session.TaskID
	now := nowStamp()
	if task != nil && !containsString(task.SessionIDs, sessionID) {
		task.SessionIDs = append(task.SessionIDs, sessionID)
		task.UpdatedAt = now
		if err := s.writeTaskLocked(*task); err != nil {
			return nil, err
		}
	}
	if previousTaskID != "" && previousTaskID != taskID {
		if err := s.removeSessionFromTaskLocked(previousTaskID, sessionID); err != nil {
			return nil, err
		}
	}
	session.TaskID = taskID
	session.UpdatedAt = now
	if err := s.writeSessionLocked(*session); err != nil {
		return nil, err
	}
	return session, nil
}

// removeSessionFromTaskLocked убирает сессию из task.SessionIDs (сама задача остаётся).
func (s *Store) removeSessionFromTaskLocked(taskID, sessionID string) error {
	if taskID == "" {
		return nil
	}
	task, err := s.getTaskLocked(taskID)
	if err != nil {
		return err
	}
	if task == nil || !containsString(task.SessionIDs, sessionID) {
		return nil
	}
	kept := make([]string, 0, len(task.SessionIDs))
	for _, id := range task.SessionIDs {
		if id != sessionID {
			kept = append(kept, id)
		}
	}
	task.SessionIDs = kept
	task.UpdatedAt = nowStamp()
	return s.writeTaskLocked(*task)
}

func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func (s *Store) allTasksLocked() ([]Task, error) {
	entries, err := os.ReadDir(s.tasksDir())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	tasks := make([]Task, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ".json")
		task, err := s.getTaskLocked(id)
		if err != nil || task == nil {
			continue
		}
		tasks = append(tasks, *task)
	}
	return tasks, nil
}

// SetSessionTrackerTask находит или создаёт задачу трекера и привязывает к ней сессию.
func (s *Store) SetSessionTrackerTask(sessionID, source, ref, title, description string) (*Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return nil, err
	}
	defer release()
	session, err := s.sessionOrErrLocked(sessionID)
	if err != nil {
		return nil, err
	}
	source = strings.TrimSpace(source)
	if source == "" {
		return nil, storageErr("storage.session.sourceRequired")
	}
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, storageErr("storage.session.refRequired")
	}
	title = strings.TrimSpace(title)
	description = strings.TrimSpace(description)
	tasks, err := s.allTasksLocked()
	if err != nil {
		return nil, err
	}
	var task *Task
	for i := range tasks {
		if strings.EqualFold(tasks[i].Source, source) && tasks[i].SourceRef == ref {
			task = &tasks[i]
			break
		}
	}
	now := nowStamp()
	if task == nil {
		var id string
		for {
			id = fsutil.RandomHex(8)
			path, err := s.taskFile(id)
			if err != nil {
				return nil, err
			}
			if _, statErr := os.Stat(path); errors.Is(statErr, os.ErrNotExist) {
				break
			} else if statErr != nil {
				return nil, statErr
			}
		}
		if title == "" {
			title = ref
		}
		task = &Task{
			ID:          id,
			Title:       title,
			Description: description,
			Source:      source,
			SourceRef:   ref,
			Projects:    []string{},
			Status:      TaskStatusOpen,
			CreatedAt:   now,
			UpdatedAt:   now,
			SessionIDs:  []string{},
		}
	} else {
		if title != "" {
			task.Title = title
		}
		if description != "" {
			task.Description = description
		}
		task.UpdatedAt = now
	}
	if !containsString(task.SessionIDs, sessionID) {
		task.SessionIDs = append(task.SessionIDs, sessionID)
	}
	if err := s.writeTaskLocked(*task); err != nil {
		return nil, err
	}
	if session.TaskID != "" && session.TaskID != task.ID {
		if err := s.removeSessionFromTaskLocked(session.TaskID, sessionID); err != nil {
			return nil, err
		}
	}
	session.TaskID = task.ID
	session.UpdatedAt = now
	if err := s.writeSessionLocked(*session); err != nil {
		return nil, err
	}
	return task, nil
}

func (s *Store) effectiveProjectsLocked(session *Session) ([]string, error) {
	out := make([]string, 0, 2)
	seen := map[string]bool{}
	add := func(name string) {
		key := foldName(name)
		if name != "" && !seen[key] {
			seen[key] = true
			out = append(out, name)
		}
	}
	for _, name := range session.Projects {
		add(name)
	}
	add(session.Project)
	if session.TaskID != "" {
		task, err := s.getTaskLocked(session.TaskID)
		if err != nil {
			return nil, err
		}
		if task != nil {
			for _, name := range task.Projects {
				add(name)
			}
		}
	}
	return out, nil
}

// EffectiveProjects возвращает привязанный проект сессии и проекты её задачи (дедуп, порядок сохранён).
func (s *Store) EffectiveProjects(sessionID string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, err := s.getSessionLocked(sessionID)
	if err != nil {
		return nil, err
	}
	if session == nil {
		return nil, nil
	}
	return s.effectiveProjectsLocked(session)
}

// EffectiveWorkspaces возвращает рабочие директории сессии и пути её эффективных проектов.
func (s *Store) EffectiveWorkspaces(sessionID string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, err := s.getSessionLocked(sessionID)
	if err != nil {
		return nil, err
	}
	if session == nil {
		return nil, nil
	}
	return s.effectiveWorkspacesLocked(session)
}

// SessionFilter — фильтр поиска сессий; все непустые поля объединяются по AND.
type SessionFilter struct {
	Workspace string // путь; матч: совпадение или вложенность в каталог запроса
	Project   string // подстрока (без учёта регистра) в именах эффективных проектов
	Task      string // подстрока (без учёта регистра) в полях связанной задачи
}

func pathWithin(path, dir string) bool {
	if sameProjectPath(path, dir) {
		return true
	}
	rel, err := filepath.Rel(dir, path)
	if err != nil || rel == "." || rel == ".." || filepath.IsAbs(rel) {
		return false
	}
	sep := string(filepath.Separator)
	return !strings.HasPrefix(rel, ".."+sep)
}

func containsFold(field, query string) bool {
	return strings.Contains(strings.ToLower(field), query)
}

// SearchSessions возвращает сессии, удовлетворяющие всем непустым полям фильтра.
func (s *Store) SearchSessions(filter SessionFilter) ([]Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sessions, err := s.readAllSessionsLocked()
	if err != nil {
		return nil, err
	}
	workspace := ""
	if strings.TrimSpace(filter.Workspace) != "" {
		workspace, err = normalizeLexicalPath(filter.Workspace)
		if err != nil {
			return nil, err
		}
	}
	projectQuery := strings.ToLower(strings.TrimSpace(filter.Project))
	taskQuery := strings.ToLower(strings.TrimSpace(filter.Task))
	result := make([]Session, 0)
	for i := range sessions {
		session := sessions[i]
		if workspace != "" {
			workspaces, err := s.effectiveWorkspacesLocked(&session)
			if err != nil {
				return nil, err
			}
			matched := false
			for _, ws := range workspaces {
				if pathWithin(ws, workspace) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		if projectQuery != "" {
			projects, err := s.effectiveProjectsLocked(&session)
			if err != nil {
				return nil, err
			}
			matched := false
			for _, name := range projects {
				if containsFold(name, projectQuery) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		if taskQuery != "" {
			if session.TaskID == "" {
				continue
			}
			task, err := s.getTaskLocked(session.TaskID)
			if err != nil {
				return nil, err
			}
			if task == nil {
				continue
			}
			if !containsFold(task.ID, taskQuery) &&
				!containsFold(task.Title, taskQuery) &&
				!containsFold(task.Source, taskQuery) &&
				!containsFold(task.SourceRef, taskQuery) &&
				!containsFold(task.Description, taskQuery) {
				continue
			}
		}
		result = append(result, session)
	}
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].UpdatedAt != result[j].UpdatedAt {
			return result[i].UpdatedAt > result[j].UpdatedAt
		}
		return result[i].ID < result[j].ID
	})
	return result, nil
}

// effectiveWorkspacesLocked возвращает эффективные рабочие каталоги сессии:
// session.Workspaces → session.WorkspaceNames (пути из реестра) → для каждого
// эффективного проекта: project.Paths, затем project.Workspaces (пути из реестра).
// Дедуп по sameProjectPath; отсутствующие в реестре имена пропускаются.
func (s *Store) effectiveWorkspacesLocked(session *Session) ([]string, error) {
	out := make([]string, 0, len(session.Workspaces))
	add := func(path string) {
		for _, existing := range out {
			if sameProjectPath(existing, path) {
				return
			}
		}
		out = append(out, path)
	}
	for _, path := range session.Workspaces {
		add(path)
	}
	var workspaces []Workspace
	loadedWorkspaces := false
	loadWorkspaces := func() ([]Workspace, error) {
		if loadedWorkspaces {
			return workspaces, nil
		}
		w, err := s.loadWorkspacesLocked()
		if err != nil {
			return nil, err
		}
		workspaces = w
		loadedWorkspaces = true
		return workspaces, nil
	}
	if len(session.WorkspaceNames) > 0 {
		w, err := loadWorkspaces()
		if err != nil {
			return nil, err
		}
		for _, name := range session.WorkspaceNames {
			if idx := workspaceIndexByName(w, name); idx >= 0 {
				add(w[idx].Path)
			}
		}
	}
	projects, err := s.effectiveProjectsLocked(session)
	if err != nil {
		return nil, err
	}
	for _, name := range projects {
		project, err := s.getProjectLocked(name)
		if err != nil {
			return nil, err
		}
		if project == nil {
			continue
		}
		for _, path := range project.Paths {
			add(path)
		}
		if len(project.Workspaces) > 0 {
			w, err := loadWorkspaces()
			if err != nil {
				return nil, err
			}
			for _, path := range projectWorkspacePaths(project.Workspaces, w) {
				add(path)
			}
		}
	}
	return out, nil
}
