package storage

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	"ares/internal/fsutil"
	"ares/internal/llm"
)

// CompactionSummaryPrefix — префикс сообщения-сводки, подставляемого вместо сжатой истории.
const CompactionSummaryPrefix = "[Summary of earlier conversation]\n"

// BranchSummaryPrefix — префикс сводки покинутой ветки (branch_summary).
const BranchSummaryPrefix = "[Summary of abandoned branch]\n"

// Entry — запись дерева сессии (сообщение, compaction или branch_summary).
type Entry struct {
	ID           string
	ParentID     string
	Kind         string // "message" | "compaction" | "branch_summary"
	Timestamp    string
	Message      llm.Message // Kind == "message"
	Summary      string      // Kind == "compaction" | "branch_summary"
	FirstKeptID  string      // Kind == "compaction"
	TokensBefore int         // Kind == "compaction"
	FromID       string      // Kind == "branch_summary" — лист покинутой ветки
}

type messageEnvelope struct {
	Type      string      `json:"type"`
	ID        string      `json:"id"`
	ParentID  string      `json:"parent_id"`
	Timestamp string      `json:"timestamp"`
	Message   llm.Message `json:"message"`
}

type rawMessageEnvelope struct {
	ID        string       `json:"id"`
	ParentID  string       `json:"parent_id"`
	Timestamp string       `json:"timestamp"`
	Message   *llm.Message `json:"message"`
}

type compactionEnvelope struct {
	Type         string `json:"type"`
	ID           string `json:"id"`
	ParentID     string `json:"parent_id"`
	Timestamp    string `json:"timestamp"`
	Summary      string `json:"summary"`
	FirstKeptID  string `json:"first_kept_id"`
	TokensBefore int    `json:"tokens_before"`
}

type branchSummaryEnvelope struct {
	Type      string `json:"type"`
	ID        string `json:"id"`
	ParentID  string `json:"parent_id"`
	Timestamp string `json:"timestamp"`
	Summary   string `json:"summary"`
	FromID    string `json:"from_id"`
}

func encodeEntry(e Entry) ([]byte, error) {
	if e.Kind == "compaction" {
		return json.Marshal(compactionEnvelope{
			Type:         "compaction",
			ID:           e.ID,
			ParentID:     e.ParentID,
			Timestamp:    e.Timestamp,
			Summary:      e.Summary,
			FirstKeptID:  e.FirstKeptID,
			TokensBefore: e.TokensBefore,
		})
	}
	if e.Kind == "branch_summary" {
		return json.Marshal(branchSummaryEnvelope{
			Type:      "branch_summary",
			ID:        e.ID,
			ParentID:  e.ParentID,
			Timestamp: e.Timestamp,
			Summary:   e.Summary,
			FromID:    e.FromID,
		})
	}
	return json.Marshal(messageEnvelope{
		Type:      "message",
		ID:        e.ID,
		ParentID:  e.ParentID,
		Timestamp: e.Timestamp,
		Message:   e.Message,
	})
}

func entryIDSet(entries []Entry) map[string]bool {
	set := make(map[string]bool, len(entries))
	for _, e := range entries {
		set[e.ID] = true
	}
	return set
}

func newEntryID(existing map[string]bool) string {
	for {
		if id := fsutil.RandomHex(8); !existing[id] {
			return id
		}
	}
}

// readEntriesLocked читает все записи сессии в порядке файла (без фильтра по ветке).
// Голые строки llm.Message (старый формат) становятся записями legacy-<n> с цепочкой parent_id.
func (s *Store) readEntriesLocked(sessionID string) ([]Entry, error) {
	if !validID(sessionID) {
		return nil, nil
	}
	f, err := os.Open(s.messagesFile(sessionID))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), maxLineSize)
	entries := make([]Entry, 0)
	legacyN := 0
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var probe struct {
			Type json.RawMessage `json:"type"`
		}
		_ = json.Unmarshal([]byte(line), &probe)
		var typ string
		hasType := len(probe.Type) > 0 && json.Unmarshal(probe.Type, &typ) == nil
		if hasType {
			switch typ {
			case "message":
				var env rawMessageEnvelope
				if err := json.Unmarshal([]byte(line), &env); err != nil || env.Message == nil {
					continue // битая строка не должна ронять чтение истории
				}
				id := env.ID
				if id == "" {
					id = fmt.Sprintf("entry-%d", lineNo)
				}
				entries = append(entries, Entry{
					ID:        id,
					ParentID:  env.ParentID,
					Kind:      "message",
					Timestamp: env.Timestamp,
					Message:   *env.Message,
				})
			case "compaction":
				var env compactionEnvelope
				if err := json.Unmarshal([]byte(line), &env); err != nil {
					continue
				}
				id := env.ID
				if id == "" {
					id = fmt.Sprintf("entry-%d", lineNo)
				}
				entries = append(entries, Entry{
					ID:           id,
					ParentID:     env.ParentID,
					Kind:         "compaction",
					Timestamp:    env.Timestamp,
					Summary:      env.Summary,
					FirstKeptID:  env.FirstKeptID,
					TokensBefore: env.TokensBefore,
				})
			case "branch_summary":
				var env branchSummaryEnvelope
				if err := json.Unmarshal([]byte(line), &env); err != nil {
					continue
				}
				id := env.ID
				if id == "" {
					id = fmt.Sprintf("entry-%d", lineNo)
				}
				entries = append(entries, Entry{
					ID:        id,
					ParentID:  env.ParentID,
					Kind:      "branch_summary",
					Timestamp: env.Timestamp,
					Summary:   env.Summary,
					FromID:    env.FromID,
				})
			}
			continue // неизвестный type игнорируется
		}
		var message llm.Message
		if err := json.Unmarshal([]byte(line), &message); err != nil {
			continue // битая строка не должна ронять чтение истории
		}
		legacyN++
		id := fmt.Sprintf("legacy-%d", legacyN)
		parent := ""
		if legacyN > 1 {
			parent = fmt.Sprintf("legacy-%d", legacyN-1)
		}
		entries = append(entries, Entry{
			ID:        id,
			ParentID:  parent,
			Kind:      "message",
			Timestamp: message.CreatedAt,
			Message:   message,
		})
	}
	if err := scanner.Err(); err != nil {
		return entries, fmt.Errorf("ошибка чтения сообщений сессии %s: %w", sessionID, err)
	}
	return entries, nil
}

// legacyOnlyEntries — все записи старого формата (голые строки llm.Message), у таких сессий нет leaf_id.
func legacyOnlyEntries(entries []Entry) bool {
	if len(entries) == 0 {
		return false
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.ID, "legacy-") {
			return false
		}
	}
	return true
}

// currentLeafID — id записи, к которой цепляется следующая: LeafID сессии, иначе последняя запись файла
// (LeafCleared — явно очищенная ветка, новая запись становится корнем).
func currentLeafID(session *Session, entries []Entry) string {
	if session != nil && session.LeafCleared {
		return ""
	}
	if session != nil && session.LeafID != "" {
		for _, e := range entries {
			if e.ID == session.LeafID {
				return e.ID
			}
		}
	}
	if session != nil && session.LeafID == "" && !legacyOnlyEntries(entries) {
		return ""
	}
	if len(entries) > 0 {
		return entries[len(entries)-1].ID
	}
	return ""
}

// branchEntriesLocked возвращает активную ветку в хронологическом порядке:
// подъём от leaf (LeafID или последняя запись) по ParentID с защитой от циклов.
// Пустой leaf_id у сессии с envelope-записями — пустая ветка (SetSessionLeaf(..., "")).
func branchEntriesLocked(session *Session, entries []Entry) []Entry {
	if len(entries) == 0 {
		return nil
	}
	if session != nil && session.LeafCleared {
		return nil
	}
	if session != nil && session.LeafID == "" && !legacyOnlyEntries(entries) {
		return nil
	}
	byID := make(map[string]int, len(entries))
	for i, e := range entries {
		if _, ok := byID[e.ID]; !ok {
			byID[e.ID] = i
		}
	}
	start := -1
	if session != nil && session.LeafID != "" {
		if i, ok := byID[session.LeafID]; ok {
			start = i
		}
	}
	if start < 0 {
		start = len(entries) - 1
	}
	visited := make(map[string]bool)
	chain := make([]Entry, 0)
	for start >= 0 {
		e := entries[start]
		if visited[e.ID] {
			break
		}
		visited[e.ID] = true
		chain = append(chain, e)
		if e.ParentID == "" {
			break
		}
		next, ok := byID[e.ParentID]
		if !ok {
			break
		}
		start = next
	}
	for i, j := 0, len(chain)-1; i < j; i, j = i+1, j-1 {
		chain[i], chain[j] = chain[j], chain[i]
	}
	return chain
}

// projectBranch строит видимую модели историю: compaction отбрасывает сообщения старше first_kept_id
// и подставляет сводку как user-сообщение.
func projectBranch(entries []Entry) []llm.Message {
	messages := make([]llm.Message, 0)
	for i, e := range entries {
		switch e.Kind {
		case "message":
			messages = append(messages, e.Message)
		case "branch_summary":
			messages = append(messages, llm.Message{
				Role:      "user",
				Content:   BranchSummaryPrefix + e.Summary,
				CreatedAt: e.Timestamp,
			})
		case "compaction":
			kept := make([]llm.Message, 0)
			if e.FirstKeptID != "" && e.FirstKeptID != e.ID {
				for j := i - 1; j >= 0; j-- {
					if entries[j].ID == e.FirstKeptID {
						kept = projectBranch(entries[j:i])
						break
					}
				}
			}
			next := make([]llm.Message, 0, len(kept)+1)
			next = append(next, llm.Message{
				Role:      "user",
				Content:   CompactionSummaryPrefix + e.Summary,
				CreatedAt: e.Timestamp,
			})
			messages = append(next, kept...)
		}
	}
	return messages
}

func (s *Store) readMessagesLocked(sessionID string) ([]llm.Message, error) {
	entries, err := s.readEntriesLocked(sessionID)
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return []llm.Message{}, nil
	}
	session, _ := s.getSessionLocked(sessionID)
	return projectBranch(branchEntriesLocked(session, entries)), nil
}

// GetEntries возвращает все записи сессии в порядке файла (без фильтра по ветке).
func (s *Store) GetEntries(sessionID string) ([]Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readEntriesLocked(sessionID)
}

// GetBranchEntries возвращает записи активной ветки в хронологическом порядке.
func (s *Store) GetBranchEntries(sessionID string) ([]Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := s.readEntriesLocked(sessionID)
	if err != nil {
		return nil, err
	}
	session, err := s.getSessionLocked(sessionID)
	if err != nil {
		return nil, err
	}
	return branchEntriesLocked(session, entries), nil
}

// AddCompaction добавляет compaction-запись в активную ветку и делает её листом.
// Пустой firstKeptID означает «не оставлять прежних сообщений» (хранится id самой записи).
func (s *Store) AddCompaction(sessionID string, summary string, firstKeptID string, tokensBefore int) (Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, err := s.getSessionLocked(sessionID)
	if err != nil {
		return Entry{}, err
	}
	if session == nil {
		return Entry{}, fmt.Errorf("сессия %q не найдена", sessionID)
	}
	if strings.TrimSpace(summary) == "" {
		return Entry{}, errors.New("пустая сводка сжатия")
	}
	entries, err := s.readEntriesLocked(sessionID)
	if err != nil {
		return Entry{}, err
	}
	if firstKeptID != "" {
		found := false
		for _, e := range branchEntriesLocked(session, entries) {
			if e.ID == firstKeptID {
				found = true
				break
			}
		}
		if !found {
			return Entry{}, fmt.Errorf("запись %q не найдена в активной ветке сессии %q", firstKeptID, sessionID)
		}
	}
	now := nowStamp()
	entry := Entry{
		ID:           newEntryID(entryIDSet(entries)),
		ParentID:     currentLeafID(session, entries),
		Kind:         "compaction",
		Timestamp:    now,
		Summary:      summary,
		FirstKeptID:  firstKeptID,
		TokensBefore: tokensBefore,
	}
	if entry.FirstKeptID == "" {
		entry.FirstKeptID = entry.ID
	}
	line, err := encodeEntry(entry)
	if err != nil {
		return Entry{}, fmt.Errorf("не удалось сериализовать compaction: %w", err)
	}
	if err := s.appendJSONLine(s.messagesFile(sessionID), line); err != nil {
		return Entry{}, err
	}
	session.LeafID = entry.ID
	session.LeafCleared = false
	session.UpdatedAt = now
	if err := s.writeSessionLocked(*session); err != nil {
		return Entry{}, err
	}
	return entry, nil
}

// ForkSession создаёт новую сессию с копией активной ветки исходной до fromEntryID включительно
// (пустой fromEntryID — текущий лист). Source не изменяется; ParentSessionID новой сессии пуст.
func (s *Store) ForkSession(sessionID string, fromEntryID string, title string) (*Session, error) {
	return s.forkSessionLocked(sessionID, fromEntryID, title, " (fork)")
}

// CloneSession копирует всю активную ветку сессии (включая compaction) в новую сессию.
func (s *Store) CloneSession(sessionID string, title string) (*Session, error) {
	return s.forkSessionLocked(sessionID, "", title, " (clone)")
}

func (s *Store) forkSessionLocked(sessionID, fromEntryID, title, suffix string) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	src, err := s.getSessionLocked(sessionID)
	if err != nil {
		return nil, err
	}
	if src == nil {
		return nil, fmt.Errorf("сессия %q не найдена", sessionID)
	}
	entries, err := s.readEntriesLocked(sessionID)
	if err != nil {
		return nil, err
	}
	branch := branchEntriesLocked(src, entries)
	if len(branch) == 0 {
		return nil, fmt.Errorf("в сессии %q нет записей", sessionID)
	}
	target := fromEntryID
	if target == "" {
		target = branch[len(branch)-1].ID
	}
	cut := -1
	for i, e := range branch {
		if e.ID == target {
			cut = i
			break
		}
	}
	if cut < 0 {
		return nil, fmt.Errorf("запись %q не найдена в активной ветке сессии %q", fromEntryID, sessionID)
	}
	copied := branch[:cut+1]
	title = strings.TrimSpace(title)
	if title == "" {
		base := src.Title
		if base == "" {
			base = "Новая сессия"
		}
		title = base + suffix
	}
	if err := s.ensureDir(); err != nil {
		return nil, err
	}
	var id string
	for {
		id = fsutil.RandomHex(16)
		if _, err := os.Stat(s.sessionFile(id)); errors.Is(err, os.ErrNotExist) {
			break
		} else if err != nil {
			return nil, err
		}
	}
	var data []byte
	for _, e := range copied {
		line, err := encodeEntry(e)
		if err != nil {
			return nil, err
		}
		data = append(data, line...)
		data = append(data, '\n')
	}
	jsonl := s.messagesFile(id)
	if err := fsutil.WriteFileAtomic(jsonl, data, 0o644); err != nil {
		return nil, err
	}
	now := nowStamp()
	copiedSet := entryIDSet(copied)
	var labels map[string]string
	for entryID, label := range src.Labels {
		if copiedSet[entryID] {
			if labels == nil {
				labels = make(map[string]string)
			}
			labels[entryID] = label
		}
	}
	session := Session{
		ID:              id,
		Title:           title,
		Role:            src.Role,
		ParentSessionID: "",
		TaskID:          "",
		LeafID:          copied[len(copied)-1].ID,
		Labels:          labels,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := s.writeSessionLocked(session); err != nil {
		_ = os.Remove(jsonl)
		return nil, err
	}
	return &session, nil
}

// SetSessionLeaf переключает активный лист ветки (пустой entryID — очистить ветку).
func (s *Store) SetSessionLeaf(sessionID, entryID string) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, err := s.sessionOrErrLocked(sessionID)
	if err != nil {
		return nil, err
	}
	if entryID != "" {
		entries, err := s.readEntriesLocked(sessionID)
		if err != nil {
			return nil, err
		}
		if !entryIDSet(entries)[entryID] {
			return nil, storageErr("storage.session.entryNotFound", entryID)
		}
	}
	session.LeafID = entryID
	session.LeafCleared = entryID == ""
	session.UpdatedAt = nowStamp()
	if err := s.writeSessionLocked(*session); err != nil {
		return nil, err
	}
	return session, nil
}

// AddBranchSummary добавляет сводку покинутой ветки в текущий лист и делает её новым листом.
func (s *Store) AddBranchSummary(sessionID, summary, fromID string) (Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, err := s.sessionOrErrLocked(sessionID)
	if err != nil {
		return Entry{}, err
	}
	summary = strings.TrimSpace(summary)
	if summary == "" {
		return Entry{}, storageErr("storage.session.summaryRequired")
	}
	entries, err := s.readEntriesLocked(sessionID)
	if err != nil {
		return Entry{}, err
	}
	now := nowStamp()
	entry := Entry{
		ID:        newEntryID(entryIDSet(entries)),
		ParentID:  currentLeafID(session, entries),
		Kind:      "branch_summary",
		Timestamp: now,
		Summary:   summary,
		FromID:    fromID,
	}
	line, err := encodeEntry(entry)
	if err != nil {
		return Entry{}, fmt.Errorf("не удалось сериализовать branch_summary: %w", err)
	}
	if err := s.appendJSONLine(s.messagesFile(sessionID), line); err != nil {
		return Entry{}, err
	}
	session.LeafID = entry.ID
	session.LeafCleared = false
	session.UpdatedAt = now
	if err := s.writeSessionLocked(*session); err != nil {
		return Entry{}, err
	}
	return entry, nil
}

// SetEntryLabel задаёт метку записи (пустая метка удаляет её).
func (s *Store) SetEntryLabel(sessionID, entryID, label string) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, err := s.sessionOrErrLocked(sessionID)
	if err != nil {
		return nil, err
	}
	entries, err := s.readEntriesLocked(sessionID)
	if err != nil {
		return nil, err
	}
	if !entryIDSet(entries)[entryID] {
		return nil, storageErr("storage.session.entryNotFound", entryID)
	}
	label = strings.TrimSpace(label)
	if utf8.RuneCountInString(label) > 80 {
		return nil, storageErr("storage.session.labelTooLong", 80)
	}
	if label == "" {
		delete(session.Labels, entryID)
		if len(session.Labels) == 0 {
			session.Labels = nil
		}
	} else {
		if session.Labels == nil {
			session.Labels = make(map[string]string)
		}
		session.Labels[entryID] = label
	}
	session.UpdatedAt = nowStamp()
	if err := s.writeSessionLocked(*session); err != nil {
		return nil, err
	}
	return session, nil
}
