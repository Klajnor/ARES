package storage

import (
	"encoding/json"
	"errors"
	"os"
	"strings"

	"ares/internal/fsutil"
	"ares/internal/llm"
)

type importHeader struct {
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

	var header *importHeader
	var headerErr error
	messages := make([]llm.Message, 0)
	err = forEachLine(f, func(line string) error {
		if line == "" {
			return nil
		}
		if header == nil {
			var h importHeader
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
		knownProjects := make(map[string]bool, len(projects))
		for _, p := range projects {
			knownProjects[p.Name] = true
		}
		for _, name := range projectNames {
			if knownProjects[name] {
				keptProjects = append(keptProjects, name)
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
		knownWorkspaces := make(map[string]bool, len(workspaces))
		for _, ws := range workspaces {
			knownWorkspaces[ws.Name] = true
		}
		for _, name := range workspaceNames {
			if knownWorkspaces[name] {
				keptWorkspaceNames = append(keptWorkspaceNames, name)
			}
		}
	}

	var data []byte
	leafID := ""
	seen := map[string]bool{}
	for _, msg := range messages {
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
