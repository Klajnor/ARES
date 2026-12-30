package storage

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"ares/internal/fsutil"
	"ares/internal/llm"
)

// ImportHeader — заголовок импортируемой сессии (ARES JSONL или внешний формат).
type ImportHeader struct {
	Type           string   `json:"type"`
	ID             string   `json:"id"`
	Title          string   `json:"title"`
	Role           string   `json:"role"`
	Project        string   `json:"project"`
	Projects       []string `json:"projects"`
	Workspaces     []string `json:"workspaces"`
	WorkspaceNames []string `json:"workspace_names"`
	CreatedAt      string   `json:"created_at"`
}

// ImportSessionFromJSONL создаёт новую сессию из JSONL-экспорта ARES (заголовок type:"session" + сообщения).
func (s *Store) ImportSessionFromJSONL(path string) (*Session, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, storageErr("storage.session.importRead", path, err)
	}
	defer f.Close()

	var header *ImportHeader
	var headerErr error
	messages := make([]llm.Message, 0)
	err = forEachLine(f, func(line string) error {
		if line == "" {
			return nil
		}
		if header == nil {
			var h ImportHeader
			if err := json.Unmarshal([]byte(line), &h); err != nil || h.Type != "session" {
				headerErr = storageErr("storage.session.importHeader")
				return headerErr
			}
			header = &h
			return nil
		}
		var msg llm.Message
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			return nil // битая строка не должна ронять импорт
		}
		if strings.TrimSpace(msg.Role) == "" {
			return nil // null/{} и прочий не-месседж не должны попадать в историю
		}
		messages = append(messages, msg)
		return nil
	})
	if headerErr != nil {
		return nil, headerErr
	}
	if err != nil {
		return nil, storageErr("storage.session.importRead", path, err)
	}
	if header == nil {
		return nil, storageErr("storage.session.importHeader")
	}
	return s.ImportSessionData(*header, messages)
}

// ImportSessionData создаёт новую сессию из заголовка и плоского списка сообщений
// (общий путь ARES JSONL и внешних импортов Pi/OpenCode): id из заголовка, если свободен,
// иначе новый; id считается занятым при наличии файлов сессии (<id>.json/.jsonl/.usage.jsonl),
// каталога снапшотов <dataDir>/snapshots/<id> (чужие/висящие чекпоинты) или удерживаемого
// turn-лока <dataDir>/locks/turns/<id>.lock (процесс ещё работает с этим id); устаревший
// неудерживаемый lock-файл занятостью не считается и при проверке lock-файлы не создаются;
// title trim → дефолт/≤200 рун; role по умолчанию "orchestrator"; workspaces
// нормализуются; сообщения с пустой ролью пропускаются; запись атомарная под локом.
func (s *Store) ImportSessionData(header ImportHeader, messages []llm.Message) (*Session, error) {
	filtered := make([]llm.Message, 0, len(messages))
	for _, msg := range messages {
		if strings.TrimSpace(msg.Role) == "" {
			continue
		}
		filtered = append(filtered, msg)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return nil, err
	}
	defer release()
	if err := s.ensureDir(); err != nil {
		return nil, err
	}
	idTaken := func(id string) (bool, error) {
		for _, file := range []string{s.sessionFile(id), s.messagesFile(id), s.usageFile(id)} {
			if _, err := os.Stat(file); err == nil {
				return true, nil
			} else if !errors.Is(err, os.ErrNotExist) {
				return false, err
			}
		}
		if strings.TrimSpace(s.dataDir) != "" {
			// Каталог снапшотов чужой/удалённой сессии: импорт не должен переиспользовать id,
			// иначе новая сессия унаследует чужие чекпоинты (revert может применить чужие файлы).
			snapDir := filepath.Join(s.dataDir, "snapshots", id)
			if _, err := os.Stat(snapDir); err == nil {
				return true, nil
			} else if !errors.Is(err, os.ErrNotExist) {
				return false, err
			}
			// Удерживаемый turn-lock: id занят работающим процессом (например, удалённая
			// сессия ещё выполняется). Устаревший неудерживаемый lock-файл не мешает;
			// stat до неблокирующей попытки — для свободных id lock-файлы не создаются.
			lockPath := filepath.Join(s.dataDir, "locks", "turns", id+".lock")
			if _, err := os.Stat(lockPath); err == nil {
				release, lerr := acquireTryFileLock(lockPath)
				if lerr == nil {
					release()
				} else if errors.Is(lerr, errFileLockBusy) {
					return true, nil
				} else {
					return false, lerr
				}
			} else if !errors.Is(err, os.ErrNotExist) {
				return false, err
			}
		}
		return false, nil
	}
	id := ""
	if validID(header.ID) {
		taken, err := idTaken(header.ID)
		if err != nil {
			return nil, err
		}
		if !taken {
			id = header.ID
		}
	}
	for id == "" {
		candidate := fsutil.RandomHex(16)
		taken, err := idTaken(candidate)
		if err != nil {
			return nil, err
		}
		if !taken {
			id = candidate
		}
	}

	now := nowStamp()
	title := strings.TrimSpace(header.Title)
	if title == "" {
		title = "Новая сессия"
	}
	title = fsutil.CutRunes(title, 200)
	role := strings.TrimSpace(header.Role)
	if role == "" {
		role = "orchestrator"
	}
	createdAt := strings.TrimSpace(header.CreatedAt)
	if createdAt == "" {
		createdAt = now
	}
	var workspaces []string
	for _, raw := range header.Workspaces {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		abs, err := normalizeLexicalPath(raw)
		if err != nil {
			return nil, err
		}
		duplicate := false
		for _, existing := range workspaces {
			if sameProjectPath(existing, abs) {
				duplicate = true
				break
			}
		}
		if !duplicate {
			workspaces = append(workspaces, abs)
		}
	}
	projectNames := normalizeNameList(append([]string{header.Project}, header.Projects...))
	var keptProjects []string
	if len(projectNames) > 0 {
		projects, err := s.loadProjectsLocked()
		if err != nil {
			return nil, err
		}
		knownProjects := make(map[string]string, len(projects))
		for _, p := range projects {
			knownProjects[foldName(p.Name)] = p.Name
		}
		seen := map[string]bool{}
		for _, name := range projectNames {
			if canonical, ok := knownProjects[foldName(normalizeDisplayName(name))]; ok && !seen[foldName(canonical)] {
				seen[foldName(canonical)] = true
				keptProjects = append(keptProjects, canonical)
			}
		}
	}
	workspaceNames := normalizeNameList(header.WorkspaceNames)
	var keptWorkspaceNames []string
	if len(workspaceNames) > 0 {
		workspaces, err := s.loadWorkspacesLocked()
		if err != nil {
			return nil, err
		}
		knownWorkspaces := make(map[string]string, len(workspaces))
		for _, ws := range workspaces {
			knownWorkspaces[foldName(ws.Name)] = ws.Name
		}
		seen := map[string]bool{}
		for _, name := range workspaceNames {
			if canonical, ok := knownWorkspaces[foldName(normalizeDisplayName(name))]; ok && !seen[foldName(canonical)] {
				seen[foldName(canonical)] = true
				keptWorkspaceNames = append(keptWorkspaceNames, canonical)
			}
		}
	}

	var data []byte
	leafID := ""
	seen := map[string]bool{}
	for _, msg := range filtered {
		entry := Entry{
			ID:        newEntryID(seen),
			ParentID:  leafID,
			Kind:      "message",
			Timestamp: now,
			Message:   msg,
		}
		line, err := encodeEntry(entry)
		if err != nil {
			return nil, storageErr("storage.session.importEncode", err)
		}
		seen[entry.ID] = true
		leafID = entry.ID
		data = append(data, line...)
		data = append(data, '\n')
	}
	jsonl := s.messagesFile(id)
	if err := fsutil.WriteFileAtomic(jsonl, data, 0o644); err != nil {
		return nil, err
	}
	session := Session{
		ID:             id,
		Title:          title,
		Role:           role,
		LeafID:         leafID,
		Workspaces:     workspaces,
		WorkspaceNames: keptWorkspaceNames,
		Projects:       keptProjects,
		CreatedAt:      createdAt,
		UpdatedAt:      now,
	}
	session.normalizeLinks()
	if err := s.writeSessionLocked(session); err != nil {
		_ = os.Remove(jsonl)
		return nil, err
	}
	return &session, nil
}
