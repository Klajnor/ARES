package storage

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"strings"

	"ares/internal/fsutil"
	"ares/internal/llm"
)

type importHeader struct {
	Type       string   `json:"type"`
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Role       string   `json:"role"`
	Project    string   `json:"project"`
	Workspaces []string `json:"workspaces"`
	CreatedAt  string   `json:"created_at"`
}

// ImportSessionFromJSONL создаёт новую сессию из JSONL-экспорта ARES (заголовок type:"session" + сообщения).
func (s *Store) ImportSessionFromJSONL(path string) (*Session, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, storageErr("storage.session.importRead", path, err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), maxLineSize)
	var header *importHeader
	messages := make([]llm.Message, 0)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if header == nil {
			var h importHeader
			if err := json.Unmarshal([]byte(line), &h); err != nil || h.Type != "session" {
				return nil, storageErr("storage.session.importHeader")
			}
			header = &h
			continue
		}
		var msg llm.Message
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			continue // битая строка не должна ронять импорт
		}
		if strings.TrimSpace(msg.Role) == "" {
			continue // null/{} и прочий не-месседж не должны попадать в историю
		}
		messages = append(messages, msg)
	}
	if err := scanner.Err(); err != nil {
		return nil, storageErr("storage.session.importRead", path, err)
	}
	if header == nil {
		return nil, storageErr("storage.session.importHeader")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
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
	project := strings.TrimSpace(header.Project)
	if project != "" {
		existing, err := s.getProjectLocked(project)
		if err != nil {
			return nil, err
		}
		if existing == nil {
			project = ""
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
		ID:         id,
		Title:      title,
		Role:       role,
		LeafID:     leafID,
		Workspaces: workspaces,
		Project:    project,
		CreatedAt:  createdAt,
		UpdatedAt:  now,
	}
	if err := s.writeSessionLocked(session); err != nil {
		_ = os.Remove(jsonl)
		return nil, err
	}
	return &session, nil
}
