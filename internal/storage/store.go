// Package storage хранит сессии и сообщения в файлах: $ARES_DATA_DIR/sessions/<id>.json и <id>.jsonl.
package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"ares/internal/fsutil"
	"ares/internal/llm"
	"ares/internal/snapshots"
)

// timeLayout — фиксированная ширина, чтобы сортировка по строкам совпадала с хронологией.
const timeLayout = "2006-01-02T15:04:05.000000000Z"

var idRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// Session — метаданные сессии.
type Session struct {
	ID              string            `json:"id"`
	Title           string            `json:"title"`
	Role            string            `json:"role"`
	ParentSessionID string            `json:"parent_session_id"`
	TaskID          string            `json:"task_id,omitempty"`
	LeafID          string            `json:"leaf_id,omitempty"`
	LeafCleared     bool              `json:"leaf_cleared,omitempty"`
	Labels          map[string]string `json:"labels,omitempty"`
	Workspaces      []string          `json:"workspaces,omitempty"`
	WorkspaceNames  []string          `json:"workspace_names,omitempty"`
	Project         string            `json:"project,omitempty"`
	Projects        []string          `json:"projects,omitempty"`
	CreatedAt       string            `json:"created_at"`
	UpdatedAt       string            `json:"updated_at"`
}

// normalizeLinks сливает legacy Project в Projects и зеркалит Project = первый проект.
func (sess *Session) normalizeLinks() {
	if sess.Project != "" && !containsString(sess.Projects, sess.Project) {
		sess.Projects = append(sess.Projects, sess.Project)
	}
	if len(sess.Projects) == 0 {
		sess.Projects = nil
		sess.Project = ""
		return
	}
	sess.Project = sess.Projects[0]
}

// dataDirLocks — общие мьютексы по dataDir: все экземпляры Store для одного каталога
// (сессии, projects.json, tasks, usage) сериализуют read-modify-write между собой.
var dataDirLocks sync.Map // map[string]*sync.Mutex

func mutexForDataDir(dataDir string) *sync.Mutex {
	key := filepath.Clean(dataDir)
	if abs, err := filepath.Abs(key); err == nil {
		key = filepath.Clean(abs)
	}
	if runtime.GOOS == "windows" {
		key = strings.ToLower(key)
	}
	actual, _ := dataDirLocks.LoadOrStore(key, &sync.Mutex{})
	return actual.(*sync.Mutex)
}

// Store — файловое хранилище сессий, сообщений, usage, проектов и задач.
// Безопасно для конкурентного использования в процессе (общий мьютекс на dataDir).
type Store struct {
	mu      *sync.Mutex
	dir     string // <dataDir>/sessions
	dataDir string
}

// New создаёт хранилище в dataDir (сессии — в <dataDir>/sessions, проекты/задачи — в <dataDir>).
func New(dataDir string) *Store {
	return NewWithSessionsDir(dataDir, filepath.Join(dataDir, "sessions"))
}

// NewWithSessionsDir создаёт хранилище с отдельным каталогом сессий и usage
// (проекты, задачи и избранное остаются в dataDir). Мьютекс общий по dataDir.
func NewWithSessionsDir(dataDir, sessionsDir string) *Store {
	if strings.TrimSpace(sessionsDir) == "" {
		sessionsDir = filepath.Join(dataDir, "sessions")
	}
	return &Store{mu: mutexForDataDir(dataDir), dir: sessionsDir, dataDir: dataDir}
}

func nowStamp() string {
	return time.Now().UTC().Format(timeLayout)
}

func validID(id string) bool {
	return idRe.MatchString(id)
}

func (s *Store) sessionFile(id string) string {
	return filepath.Join(s.dir, id+".json")
}

func (s *Store) messagesFile(id string) string {
	return filepath.Join(s.dir, id+".jsonl")
}

func (s *Store) ensureDir() error {
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return fmt.Errorf("не удалось создать каталог сессий %s: %w", s.dir, err)
	}
	return nil
}

// writeSessionFile и truncateSessionLog — seam-переменные для тестов (подмена безопасна:
// тесты storage не параллельны и восстанавливают значения через t.Cleanup).
var (
	writeSessionFile   = fsutil.WriteFileAtomic
	truncateSessionLog = truncateFileTo

	// removeSessionSnapshots — seam для тестов: удаляет каталог снапшотов сессии
	// (подмена безопасна: тесты storage не параллельны и восстанавливают значение через t.Cleanup).
	removeSessionSnapshots = func(dataDir, sessionID string) error {
		return snapshots.GetStore(dataDir).RemoveSession(sessionID)
	}
)

// truncateFileTo усекает файл до size с Sync (компенсация неудавшегося append).
// Файл закрывается на всех ветках ошибок, ошибки не глотаются.
func truncateFileTo(path string, size int64) error {
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	if err := f.Truncate(size); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// messagesSizeLocked — размер <id>.jsonl до append (0, если файла ещё нет). Без полного чтения.
func (s *Store) messagesSizeLocked(sessionID string) (int64, error) {
	info, err := os.Stat(s.messagesFile(sessionID))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	return info.Size(), nil
}

// writeSessionAfterAppendLocked пишет мету сессии после уже дописанной в .jsonl записи.
// При ошибке записи меты откатывает .jsonl до prevSize (Sync) и поля session к backup;
// если откат тоже не удался, исходная ошибка сохраняется (%w), откат добавляется деталью.
func (s *Store) writeSessionAfterAppendLocked(session *Session, backup Session, prevSize int64) error {
	err := s.writeSessionLocked(*session)
	if err == nil {
		return nil
	}
	truncErr := truncateSessionLog(s.messagesFile(session.ID), prevSize)
	*session = backup
	if truncErr != nil {
		return fmt.Errorf("%w; %s", err, storageErr("storage.session.appendRollback", truncErr))
	}
	return err
}

func (s *Store) writeSessionLocked(session Session) error {
	if err := s.ensureDir(); err != nil {
		return err
	}
	session.normalizeLinks()
	data, err := json.MarshalIndent(session, "", "  ")
	if err != nil {
		return err
	}
	return writeSessionFile(s.sessionFile(session.ID), append(data, '\n'), 0o644)
}

func (s *Store) getSessionLocked(id string) (*Session, error) {
	if !validID(id) {
		return nil, nil
	}
	data, err := os.ReadFile(s.sessionFile(id))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var session Session
	if err := json.Unmarshal(data, &session); err != nil {
		return nil, fmt.Errorf("повреждённая мета сессии %s: %w", id, err)
	}
	if session.ID == "" {
		session.ID = id
	}
	session.normalizeLinks()
	return &session, nil
}

// CreateSession создаёт новую сессию со случайным id.
func (s *Store) CreateSession(title, role, parentSessionID string) (Session, error) {
	return s.CreateSessionWithTask(title, role, parentSessionID, "")
}

// CreateSessionWithTask создаёт сессию, связанную с задачей taskID (может быть пустым).
func (s *Store) CreateSessionWithTask(title, role, parentSessionID, taskID string) (Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return Session{}, err
	}
	defer release()
	if err := s.ensureDir(); err != nil {
		return Session{}, err
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = "Новая сессия"
	}
	if role == "" {
		role = "orchestrator"
	}
	var id string
	for {
		id = fsutil.RandomHex(16)
		if _, err := os.Stat(s.sessionFile(id)); errors.Is(err, os.ErrNotExist) {
			break
		} else if err != nil {
			return Session{}, err
		}
	}
	now := nowStamp()
	session := Session{
		ID:              id,
		Title:           title,
		Role:            role,
		ParentSessionID: parentSessionID,
		TaskID:          taskID,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := s.writeSessionLocked(session); err != nil {
		return Session{}, err
	}
	return session, nil
}

// GetSession возвращает сессию или nil, если её нет.
func (s *Store) GetSession(id string) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.getSessionLocked(id)
}

// RenameSession обновляет заголовок и updated_at.
func (s *Store) RenameSession(id, title string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return err
	}
	defer release()
	session, err := s.getSessionLocked(id)
	if err != nil {
		return err
	}
	if session == nil {
		return fmt.Errorf("сессия %q не найдена", id)
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = "Новая сессия"
	}
	session.Title = title
	session.UpdatedAt = nowStamp()
	return s.writeSessionLocked(*session)
}

// UpdateSession сохраняет изменённые метаданные сессии.
func (s *Store) UpdateSession(session Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return err
	}
	defer release()
	if !validID(session.ID) {
		return fmt.Errorf("некорректный id сессии %q", session.ID)
	}
	if _, err := s.getSessionLocked(session.ID); err != nil {
		return err
	}
	return s.writeSessionLocked(session)
}

func (s *Store) readAllSessionsLocked() ([]Session, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	sessions := make([]Session, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".json") {
			continue
		}
		id := strings.TrimSuffix(name, ".json")
		if !validID(id) {
			continue
		}
		session, err := s.getSessionLocked(id)
		if err != nil || session == nil {
			continue
		}
		sessions = append(sessions, *session)
	}
	return sessions, nil
}

// ListSessions возвращает все сессии, новые (по updated_at) первыми.
func (s *Store) ListSessions() ([]Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sessions, err := s.readAllSessionsLocked()
	if err != nil {
		return nil, err
	}
	sort.SliceStable(sessions, func(i, j int) bool {
		if sessions[i].UpdatedAt != sessions[j].UpdatedAt {
			return sessions[i].UpdatedAt > sessions[j].UpdatedAt
		}
		return sessions[i].ID < sessions[j].ID
	})
	return sessions, nil
}

// ListChildSessions возвращает дочерние сессии субагентов указанной сессии (по created_at).
func (s *Store) ListChildSessions(parentSessionID string) ([]Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sessions, err := s.readAllSessionsLocked()
	if err != nil {
		return nil, err
	}
	children := make([]Session, 0)
	for _, session := range sessions {
		if session.ParentSessionID == parentSessionID {
			children = append(children, session)
		}
	}
	sort.SliceStable(children, func(i, j int) bool {
		if children[i].CreatedAt != children[j].CreatedAt {
			return children[i].CreatedAt < children[j].CreatedAt
		}
		return children[i].ID < children[j].ID
	})
	return children, nil
}

// DeleteSession удаляет сессию и рекурсивно все дочерние сессии по parent_session_id:
// мету, сообщения, usage, activity-sidecar и каталог снапшотов <dataDir>/snapshots/<id>
// (через snapshots.Store.RemoveSession). Lock-файлы (<dataDir>/locks/turns/<id>.lock)
// намеренно НЕ удаляются (инвариант «lock files are never deleted»). Ошибки удаления
// файлов возвращаются сразу; ошибки удаления снапшотов агрегируются (errors.Join) и
// возвращаются при ok=true, не прерывая удаление остальных сессий каскада.
// Порядок блокировок: s.mu → storage.lock → snapshots.Store.mu (обратного пути нет:
// snapshots не импортирует storage). Возвращает true, если сессия существовала.
func (s *Store) DeleteSession(id string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return false, err
	}
	defer release()
	if !validID(id) {
		return false, nil
	}
	sessions, err := s.readAllSessionsLocked()
	if err != nil {
		return false, err
	}
	byID := make(map[string]Session, len(sessions))
	childrenOf := map[string][]string{}
	for _, session := range sessions {
		byID[session.ID] = session
		if session.ParentSessionID != "" {
			childrenOf[session.ParentSessionID] = append(childrenOf[session.ParentSessionID], session.ID)
		}
	}
	if _, ok := byID[id]; !ok {
		return false, nil
	}
	toDelete := []string{}
	seen := map[string]bool{}
	queue := []string{id}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		if seen[current] {
			continue
		}
		seen[current] = true
		toDelete = append(toDelete, current)
		queue = append(queue, childrenOf[current]...)
	}
	var snapErrs []error
	for _, sessionID := range toDelete {
		for _, file := range []string{s.sessionFile(sessionID), s.messagesFile(sessionID), s.usageFile(sessionID), s.activityFile(sessionID)} {
			if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
				return true, err
			}
		}
		if err := removeSessionSnapshots(s.dataDir, sessionID); err != nil {
			snapErrs = append(snapErrs, storageErrWrap("storage.session.snapshotsRemove", err, sessionID))
		}
	}
	return true, errors.Join(snapErrs...)
}

// AddMessage добавляет сообщение в <id>.jsonl (append через O_APPEND) и обновляет updated_at сессии.
func (s *Store) AddMessage(sessionID string, message llm.Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return err
	}
	defer release()
	session, err := s.getSessionLocked(sessionID)
	if err != nil {
		return err
	}
	if session == nil {
		return fmt.Errorf("сессия %q не найдена", sessionID)
	}
	if strings.TrimSpace(message.Role) == "" {
		return errors.New("сообщение без роли")
	}
	now := nowStamp()
	if message.CreatedAt == "" {
		message.CreatedAt = now
	}
	backup := *session
	prevSize, err := s.messagesSizeLocked(session.ID)
	if err != nil {
		return err
	}
	if _, err := s.appendLeafEntryFastLocked(session, Entry{
		Kind:    "message",
		Message: message,
	}, now, prevSize); err != nil {
		return err
	}
	return s.writeSessionAfterAppendLocked(session, backup, prevSize)
}

// appendJSONLine дописывает строку JSON в файл (O_APPEND) с переводом строки;
// если прошлая запись оборвалась без '\n', сначала ставит '\n', чтобы не склеить записи.
func (s *Store) appendJSONLine(path string, line []byte) error {
	if err := s.ensureDir(); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if info, statErr := file.Stat(); statErr == nil && info.Size() > 0 {
		if last, readErr := readLastByte(path); readErr == nil && last != '\n' {
			if _, err := file.Write([]byte("\n")); err != nil {
				_ = file.Close()
				return err
			}
		}
	}
	if _, err := file.Write(append(line, '\n')); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

func readLastByte(path string) (byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() == 0 {
		return 0, err
	}
	buf := make([]byte, 1)
	if _, err := f.ReadAt(buf, info.Size()-1); err != nil {
		return 0, err
	}
	return buf[0], nil
}

// GetMessages читает сообщения сессии (проекция активной ветки с учётом compaction).
// Битые строки (в т.ч. оборванная последняя) пропускаются.
func (s *Store) GetMessages(sessionID string) ([]llm.Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readMessagesLocked(sessionID)
}
