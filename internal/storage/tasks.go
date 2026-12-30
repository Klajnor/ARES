package storage

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"ares/internal/fsutil"
	"ares/internal/i18n"
)

// Статусы задачи.
const (
	TaskStatusOpen       = "open"
	TaskStatusInProgress = "in_progress"
	TaskStatusDone       = "done"
)

// Task — задача пользователя.
type Task struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Source      string   `json:"source"` // manual | file | integration name
	SourceRef   string   `json:"source_ref,omitempty"`
	Projects    []string `json:"projects"`
	Status      string   `json:"status"` // open | in_progress | done
	CreatedAt   string   `json:"created_at"`
	UpdatedAt   string   `json:"updated_at"`
	SessionIDs  []string `json:"session_ids"`
}

func validTaskStatus(status string) bool {
	return status == TaskStatusOpen || status == TaskStatusInProgress || status == TaskStatusDone
}

func (s *Store) tasksDir() string {
	return filepath.Join(s.dataDir, "tasks")
}

func (s *Store) taskFile(id string) (string, error) {
	if !validID(id) {
		return "", errors.New(i18n.T(i18n.Lang(), "storage.task.badID", id))
	}
	return filepath.Join(s.tasksDir(), id+".json"), nil
}

func (s *Store) writeTaskLocked(task Task) error {
	path, err := s.taskFile(task.ID)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.tasksDir(), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(task, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(path, append(data, '\n'), 0o644)
}

func (s *Store) getTaskLocked(id string) (*Task, error) {
	path, err := s.taskFile(id)
	if err != nil {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var task Task
	if err := json.Unmarshal(data, &task); err != nil {
		return nil, errors.New(i18n.T(i18n.Lang(), "storage.task.corrupted", id, err))
	}
	if task.ID == "" {
		task.ID = id
	}
	if task.Projects == nil {
		task.Projects = []string{}
	}
	if task.SessionIDs == nil {
		task.SessionIDs = []string{}
	}
	return &task, nil
}

// CreateTask создаёт задачу со случайным id: title обязателен, проекты должны существовать.
func (s *Store) CreateTask(task Task) (Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return Task{}, err
	}
	defer release()
	title := strings.TrimSpace(task.Title)
	if title == "" {
		return Task{}, errors.New(i18n.T(i18n.Lang(), "storage.task.titleRequired"))
	}
	source := strings.TrimSpace(task.Source)
	if source == "" {
		source = "manual"
	}
	status := strings.TrimSpace(task.Status)
	if status == "" {
		status = TaskStatusOpen
	}
	if !validTaskStatus(status) {
		return Task{}, errors.New(i18n.T(i18n.Lang(), "storage.task.badStatus", status))
	}
	projects, err := s.normalizeTaskProjectsLocked(task.Projects, nil)
	if err != nil {
		return Task{}, err
	}
	var id string
	for {
		id = fsutil.RandomHex(8)
		path, err := s.taskFile(id)
		if err != nil {
			return Task{}, err
		}
		if _, statErr := os.Stat(path); errors.Is(statErr, os.ErrNotExist) {
			break
		} else if statErr != nil {
			return Task{}, statErr
		}
	}
	now := nowStamp()
	created := Task{
		ID:          id,
		Title:       title,
		Description: task.Description,
		Source:      source,
		SourceRef:   strings.TrimSpace(task.SourceRef),
		Projects:    projects,
		Status:      status,
		CreatedAt:   now,
		UpdatedAt:   now,
		SessionIDs:  []string{},
	}
	if err := s.writeTaskLocked(created); err != nil {
		return Task{}, err
	}
	return created, nil
}

func (s *Store) normalizeTaskProjectsLocked(names, existing []string) ([]string, error) {
	out := normalizeNameList(names)
	canonical, err := s.validateProjectLinksLocked(out, existing)
	if err != nil {
		return nil, err
	}
	return canonical, nil
}

// GetTask возвращает задачу по id или nil.
func (s *Store) GetTask(id string) (*Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.getTaskLocked(id)
}

// TaskForSession находит задачу сессии: идёт по parent_session_id вверх до первой сессии с task_id
// (субагент видит задачу своей корневой сессии). Возвращает nil, если задача не привязана.
func (s *Store) TaskForSession(sessionID string) (*Task, *Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := sessionID
	for depth := 0; id != "" && depth < 64; depth++ {
		session, err := s.getSessionLocked(id)
		if err != nil {
			return nil, nil, err
		}
		if session == nil {
			return nil, nil, nil
		}
		if session.TaskID != "" {
			task, err := s.getTaskLocked(session.TaskID)
			if err != nil {
				return nil, nil, err
			}
			return task, session, nil
		}
		id = session.ParentSessionID
	}
	return nil, nil, nil
}

// UpdateTask сохраняет изменённую задачу (проекты валидируются).
func (s *Store) UpdateTask(task Task) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return err
	}
	defer release()
	existing, err := s.getTaskLocked(task.ID)
	if err != nil {
		return err
	}
	if existing == nil {
		return errors.New(i18n.T(i18n.Lang(), "storage.task.notFound", task.ID))
	}
	if strings.TrimSpace(task.Title) == "" {
		return errors.New(i18n.T(i18n.Lang(), "storage.task.titleRequired"))
	}
	if !validTaskStatus(task.Status) {
		return errors.New(i18n.T(i18n.Lang(), "storage.task.badStatus", task.Status))
	}
	projects, err := s.normalizeTaskProjectsLocked(task.Projects, existing.Projects)
	if err != nil {
		return err
	}
	task.Projects = projects
	if task.SessionIDs == nil {
		task.SessionIDs = []string{}
	}
	if task.CreatedAt == "" {
		task.CreatedAt = existing.CreatedAt
	}
	task.UpdatedAt = nowStamp()
	return s.writeTaskLocked(task)
}

// SetTaskProjects заменяет список привязанных проектов задачи (пустой список — отвязать все).
func (s *Store) SetTaskProjects(taskID string, projects []string) (*Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return nil, err
	}
	defer release()
	task, err := s.getTaskLocked(taskID)
	if err != nil {
		return nil, err
	}
	if task == nil {
		return nil, errors.New(i18n.T(i18n.Lang(), "storage.task.notFound", taskID))
	}
	normalized, err := s.normalizeTaskProjectsLocked(projects, task.Projects)
	if err != nil {
		return nil, err
	}
	task.Projects = normalized
	task.UpdatedAt = nowStamp()
	if err := s.writeTaskLocked(*task); err != nil {
		return nil, err
	}
	return task, nil
}

// SetTaskStatus меняет статус задачи (open | in_progress | done) и сохраняет задачу.
func (s *Store) SetTaskStatus(taskID, status string) (*Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return nil, err
	}
	defer release()
	status = strings.TrimSpace(status)
	if !validTaskStatus(status) {
		return nil, errors.New(i18n.T(i18n.Lang(), "storage.task.badStatus", status))
	}
	task, err := s.getTaskLocked(taskID)
	if err != nil {
		return nil, err
	}
	if task == nil {
		return nil, errors.New(i18n.T(i18n.Lang(), "storage.task.notFound", taskID))
	}
	task.Status = status
	task.UpdatedAt = nowStamp()
	if err := s.writeTaskLocked(*task); err != nil {
		return nil, err
	}
	return task, nil
}

// AddTaskSession связывает сессию с задачей (идемпотентно).
func (s *Store) AddTaskSession(taskID, sessionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return err
	}
	defer release()
	task, err := s.getTaskLocked(taskID)
	if err != nil {
		return err
	}
	if task == nil {
		return errors.New(i18n.T(i18n.Lang(), "storage.task.notFound", taskID))
	}
	for _, existing := range task.SessionIDs {
		if existing == sessionID {
			return nil
		}
	}
	task.SessionIDs = append(task.SessionIDs, sessionID)
	task.UpdatedAt = nowStamp()
	return s.writeTaskLocked(*task)
}

// ListTasks возвращает задачи, новые (по updated_at) первыми.
func (s *Store) ListTasks() ([]Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := os.ReadDir(s.tasksDir())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []Task{}, nil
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
	sort.SliceStable(tasks, func(i, j int) bool {
		if tasks[i].UpdatedAt != tasks[j].UpdatedAt {
			return tasks[i].UpdatedAt > tasks[j].UpdatedAt
		}
		return tasks[i].ID < tasks[j].ID
	})
	return tasks, nil
}
