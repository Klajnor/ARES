package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ares/internal/fsutil"
	"ares/internal/selfupdate"
)

// Активность сессии (sidecar <id>.activity.json в каталоге сессий): метка
// процесса, который сейчас выполняет ход ("running") или ждёт ответа ask_user
// ("waiting"). Видна другим процессам ARES, работающим с тем же каталогом данных.
const (
	ActivityRunning = "running"
	ActivityWaiting = "waiting"
)

// SessionActivityTTL — сколько живёт метка без heartbeat (heartbeat идёт каждые ~2 с).
const SessionActivityTTL = 12 * time.Second

// processAlive проверяет живость pid; подменяется в тестах.
var processAlive = selfupdate.ProcessAlive

// ActivityInfo — живая метка активности сессии.
type ActivityInfo struct {
	Kind string
	PID  int
}

// sessionActivityFile — содержимое <id>.activity.json.
type sessionActivityFile struct {
	PID       int    `json:"pid"`
	Kind      string `json:"kind"`
	UpdatedAt string `json:"updated_at"`
}

func (s *Store) activityFile(sessionID string) string {
	return filepath.Join(s.dir, sessionID+".activity.json")
}

func activityStamp() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}

func validActivityKind(kind string) bool {
	return kind == ActivityRunning || kind == ActivityWaiting
}

// SetSessionActivity выставляет метку активности сессии от имени текущего процесса.
func (s *Store) SetSessionActivity(sessionID, kind string) error {
	if !validID(sessionID) {
		return fmt.Errorf("некорректный id сессии %q", sessionID)
	}
	if !validActivityKind(kind) {
		return fmt.Errorf("неизвестный вид активности %q", kind)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureDir(); err != nil {
		return err
	}
	data, err := json.Marshal(sessionActivityFile{PID: os.Getpid(), Kind: kind, UpdatedAt: activityStamp()})
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(s.activityFile(sessionID), append(data, '\n'), 0o644)
}

// ClearSessionActivity удаляет метку активности сессии (нет файла — не ошибка).
func (s *Store) ClearSessionActivity(sessionID string) error {
	if !validID(sessionID) {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.Remove(s.activityFile(sessionID)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// ClearOwnSessionActivity удаляет метку, только если она принадлежит текущему
// процессу; чужую метку не трогает.
func (s *Store) ClearOwnSessionActivity(sessionID string) error {
	if !validID(sessionID) {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, ok := s.readActivityLocked(sessionID)
	if !ok || raw.PID != os.Getpid() {
		return nil
	}
	if err := os.Remove(s.activityFile(sessionID)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// HeartbeatSessionActivity обновляет updated_at своей метки, сохраняя текущий
// kind (TUI мог выставить "waiting"). Отсутствующую, битую или чужую метку не трогает.
func (s *Store) HeartbeatSessionActivity(sessionID string) error {
	if !validID(sessionID) {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, ok := s.readActivityLocked(sessionID)
	if !ok || raw.PID != os.Getpid() {
		return nil
	}
	raw.UpdatedAt = activityStamp()
	data, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(s.activityFile(sessionID), append(data, '\n'), 0o644)
}

// readActivityLocked читает и разбирает sidecar (без проверки живости/свежести).
func (s *Store) readActivityLocked(sessionID string) (sessionActivityFile, bool) {
	data, err := os.ReadFile(s.activityFile(sessionID))
	if err != nil {
		return sessionActivityFile{}, false
	}
	var raw sessionActivityFile
	if err := json.Unmarshal(data, &raw); err != nil {
		return sessionActivityFile{}, false
	}
	return raw, true
}

// SessionActivity возвращает живую метку активности сессии: ok=true только если
// файл есть, kind известен, updated_at свежий (SessionActivityTTL), а pid жив
// (своему pid доверяем). Протухшие и мёртвые метки удаляются best-effort.
func (s *Store) SessionActivity(sessionID string) (kind string, pid int, ok bool) {
	if !validID(sessionID) {
		return "", 0, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, ok := s.readActivityLocked(sessionID)
	if !ok {
		return "", 0, false
	}
	valid := raw.PID > 0 && validActivityKind(raw.Kind)
	if valid {
		ts, err := time.Parse(time.RFC3339Nano, raw.UpdatedAt)
		if err != nil || time.Since(ts) > SessionActivityTTL {
			valid = false
		}
	}
	if valid && raw.PID != os.Getpid() && !processAlive(raw.PID) {
		valid = false
	}
	if !valid {
		_ = os.Remove(s.activityFile(sessionID))
		return "", 0, false
	}
	return raw.Kind, raw.PID, true
}

// ListSessionActivity возвращает живые метки активности существующих сессий
// каталога (протухшие/мёртвые/битые и метки удалённых сессий удаляются best-effort).
func (s *Store) ListSessionActivity() map[string]ActivityInfo {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil
	}
	const suffix = ".activity.json"
	out := make(map[string]ActivityInfo)
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, suffix) {
			continue
		}
		id := strings.TrimSuffix(name, suffix)
		if !validID(id) {
			continue
		}
		if _, statErr := os.Stat(s.sessionFile(id)); statErr != nil {
			// Сиротская метка удалённой/несуществующей сессии: не показываем, чистим.
			if errors.Is(statErr, os.ErrNotExist) {
				_ = os.Remove(s.activityFile(id))
			}
			continue
		}
		if kind, pid, ok := s.SessionActivity(id); ok {
			out[id] = ActivityInfo{Kind: kind, PID: pid}
		}
	}
	return out
}
