package storage

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"ares/internal/config"
	"ares/internal/fsutil"
	"ares/internal/llm"
)

// appendTailWindow — максимальный хвост .jsonl, который просматривает горячий листовой
// append (ParentID и занятые ID) вместо полного readEntriesLocked.
const appendTailWindow = 256 * 1024

// fullEntriesReads — число полных сканирований .jsonl в readEntriesLocked (тесты
// детерминированно проверяют, что горячий append не делает полных чтений).
var fullEntriesReads atomic.Int64

// CompactionSummaryPrefix — префикс сообщения-сводки, подставляемого вместо сжатой истории.
const CompactionSummaryPrefix = "[Summary of earlier conversation]\n"

// BranchSummaryPrefix — префикс сводки покинутой ветки (branch_summary).
const BranchSummaryPrefix = "[Summary of abandoned branch]\n"

// Entry — запись дерева сессии (сообщение, compaction, branch_summary, смена модели/уровня размышлений, имя сессии).
type Entry struct {
	ID           string
	ParentID     string
	Kind         string // "message" | "compaction" | "branch_summary" | "model_change" | "thinking_level_change" | "session_info"
	Timestamp    string
	Message      llm.Message // Kind == "message"
	Summary      string      // Kind == "compaction" | "branch_summary"
	FirstKeptID  string      // Kind == "compaction"
	TokensBefore int         // Kind == "compaction"
	FromID       string      // Kind == "branch_summary" — лист покинутой ветки
	Provider     string      // Kind == "model_change"
	Model        string      // Kind == "model_change"
	BaseURL      string      // Kind == "model_change"
	Reset        bool        // Kind == "model_change": сбросить накопленные override модели/thinking
	Level        string      // Kind == "thinking_level_change"
	Name         string      // Kind == "session_info"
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

type modelChangeEnvelope struct {
	Type      string `json:"type"`
	ID        string `json:"id"`
	ParentID  string `json:"parent_id"`
	Timestamp string `json:"timestamp"`
	Provider  string `json:"provider"`
	Model     string `json:"model"`
	BaseURL   string `json:"base_url"`
	Reset     bool   `json:"reset,omitempty"`
}

type thinkingLevelChangeEnvelope struct {
	Type      string `json:"type"`
	ID        string `json:"id"`
	ParentID  string `json:"parent_id"`
	Timestamp string `json:"timestamp"`
	Level     string `json:"level"`
}

type sessionInfoEnvelope struct {
	Type      string `json:"type"`
	ID        string `json:"id"`
	ParentID  string `json:"parent_id"`
	Timestamp string `json:"timestamp"`
	Name      string `json:"name"`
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
	if e.Kind == "model_change" {
		return json.Marshal(modelChangeEnvelope{
			Type:      "model_change",
			ID:        e.ID,
			ParentID:  e.ParentID,
			Timestamp: e.Timestamp,
			Provider:  e.Provider,
			Model:     e.Model,
			BaseURL:   e.BaseURL,
			Reset:     e.Reset,
		})
	}
	if e.Kind == "thinking_level_change" {
		return json.Marshal(thinkingLevelChangeEnvelope{
			Type:      "thinking_level_change",
			ID:        e.ID,
			ParentID:  e.ParentID,
			Timestamp: e.Timestamp,
			Level:     e.Level,
		})
	}
	if e.Kind == "session_info" {
		return json.Marshal(sessionInfoEnvelope{
			Type:      "session_info",
			ID:        e.ID,
			ParentID:  e.ParentID,
			Timestamp: e.Timestamp,
			Name:      e.Name,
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
	fullEntriesReads.Add(1)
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

	entries := make([]Entry, 0)
	legacyN := 0
	lineNo := 0
	err = forEachLine(f, func(line string) error {
		lineNo++
		if line == "" {
			return nil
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
					return nil // битая строка не должна ронять чтение истории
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
					return nil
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
					return nil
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
			case "model_change":
				var env modelChangeEnvelope
				if err := json.Unmarshal([]byte(line), &env); err != nil {
					return nil
				}
				id := env.ID
				if id == "" {
					id = fmt.Sprintf("entry-%d", lineNo)
				}
				entries = append(entries, Entry{
					ID:        id,
					ParentID:  env.ParentID,
					Kind:      "model_change",
					Timestamp: env.Timestamp,
					Provider:  env.Provider,
					Model:     env.Model,
					BaseURL:   env.BaseURL,
					Reset:     env.Reset,
				})
			case "thinking_level_change":
				var env thinkingLevelChangeEnvelope
				if err := json.Unmarshal([]byte(line), &env); err != nil {
					return nil
				}
				id := env.ID
				if id == "" {
					id = fmt.Sprintf("entry-%d", lineNo)
				}
				entries = append(entries, Entry{
					ID:        id,
					ParentID:  env.ParentID,
					Kind:      "thinking_level_change",
					Timestamp: env.Timestamp,
					Level:     env.Level,
				})
			case "session_info":
				var env sessionInfoEnvelope
				if err := json.Unmarshal([]byte(line), &env); err != nil {
					return nil
				}
				id := env.ID
				if id == "" {
					id = fmt.Sprintf("entry-%d", lineNo)
				}
				entries = append(entries, Entry{
					ID:        id,
					ParentID:  env.ParentID,
					Kind:      "session_info",
					Timestamp: env.Timestamp,
					Name:      env.Name,
				})
			}
			return nil // неизвестный type игнорируется
		}
		var message llm.Message
		if err := json.Unmarshal([]byte(line), &message); err != nil {
			return nil // битая строка не должна ронять чтение истории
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
		return nil
	})
	if err != nil {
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
	session, err := s.getSessionLocked(sessionID)
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return []llm.Message{}, nil
	}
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
	release, err := s.lockDataDirWrite()
	if err != nil {
		return Entry{}, err
	}
	defer release()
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
	backup := *session
	prevSize, err := s.messagesSizeLocked(sessionID)
	if err != nil {
		return Entry{}, err
	}
	if err := s.appendJSONLine(s.messagesFile(sessionID), line); err != nil {
		if truncErr := truncateSessionLog(s.messagesFile(sessionID), prevSize); truncErr != nil {
			return Entry{}, fmt.Errorf("%w; %s", err, storageErr("storage.session.appendRollback", truncErr))
		}
		return Entry{}, err
	}
	session.LeafID = entry.ID
	session.LeafCleared = false
	session.UpdatedAt = now
	if err := s.writeSessionAfterAppendLocked(session, backup, prevSize); err != nil {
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
	release, err := s.lockDataDirWrite()
	if err != nil {
		return nil, err
	}
	defer release()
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
	release, err := s.lockDataDirWrite()
	if err != nil {
		return nil, err
	}
	defer release()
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

// isLeafEntryKind — типы envelope-записей, которые readEntriesLocked добавляет в entries.
func isLeafEntryKind(typ string) bool {
	switch typ {
	case "message", "compaction", "branch_summary", "model_change", "thinking_level_change", "session_info":
		return true
	}
	return false
}

// tailEnvelopeValid проверяет строку тем же разбором, что readEntriesLocked для её type:
// битая строка в полном чтении пропускается, значит хвост нештатный и нужен fallback.
func tailEnvelopeValid(typ string, line []byte) bool {
	switch typ {
	case "message":
		var env rawMessageEnvelope
		return json.Unmarshal(line, &env) == nil && env.Message != nil
	case "compaction":
		var env compactionEnvelope
		return json.Unmarshal(line, &env) == nil
	case "branch_summary":
		var env branchSummaryEnvelope
		return json.Unmarshal(line, &env) == nil
	case "model_change":
		var env modelChangeEnvelope
		return json.Unmarshal(line, &env) == nil
	case "thinking_level_change":
		var env thinkingLevelChangeEnvelope
		return json.Unmarshal(line, &env) == nil
	case "session_info":
		var env sessionInfoEnvelope
		return json.Unmarshal(line, &env) == nil
	}
	return false
}

// fastLeafParentLocked вычисляет ParentID следующей листовой записи и множество занятых ID
// по мете сессии и последним ≤ appendTailWindow байтам .jsonl, не читая файл целиком.
// okFast=false — нужен точный fallback на readEntriesLocked+currentLeafID (старый лист вне
// окна, legacy-only/legacy в хвосте, последняя строка длиннее окна, неизвестный type,
// пустой id или битая строка). Вызывается под s.mu и storage.lock; файлов не создаёт.
func (s *Store) fastLeafParentLocked(session *Session) (string, map[string]bool, bool, error) {
	if session == nil {
		return "", nil, false, nil
	}
	if session.LeafCleared {
		// currentLeafID при LeafCleared всегда "" независимо от записей.
		return "", map[string]bool{}, true, nil
	}
	f, err := os.Open(s.messagesFile(session.ID))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// Записей нет: currentLeafID возвращает "" и при пустом, и при непустом LeafID.
			return "", map[string]bool{}, true, nil
		}
		return "", nil, false, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", nil, false, err
	}
	size := info.Size()
	if size == 0 {
		return "", map[string]bool{}, true, nil
	}
	start := size - appendTailWindow
	if start < 0 {
		start = 0
	}
	buf := make([]byte, size-start)
	if _, err := f.ReadAt(buf, start); err != nil {
		return "", nil, false, err
	}
	if start > 0 {
		// Первый сегмент окна — хвост строки, начавшейся раньше окна: отбрасываем до '\n'.
		idx := bytes.IndexByte(buf, '\n')
		if idx < 0 {
			// Ни одной полной строки в окне (последняя строка длиннее окна) — точный fallback.
			return "", nil, false, nil
		}
		buf = buf[idx+1:]
	}
	tailIDs := make(map[string]bool)
	for len(buf) > 0 {
		var seg []byte
		if i := bytes.LastIndexByte(buf, '\n'); i >= 0 {
			seg = buf[i+1:]
			buf = buf[:i]
		} else {
			seg = buf
			buf = nil
		}
		line := bytes.TrimSpace(seg)
		if len(line) == 0 {
			continue
		}
		var probe struct {
			Type json.RawMessage `json:"type"`
			ID   string          `json:"id"`
		}
		if err := json.Unmarshal(line, &probe); err != nil {
			return "", nil, false, nil
		}
		var typ string
		if len(probe.Type) == 0 || json.Unmarshal(probe.Type, &typ) != nil || !isLeafEntryKind(typ) || probe.ID == "" {
			// Legacy-строка (нет type), неизвестный type, пустой id (fallback entry-<lineNo>)
			// или битая строка — решение о них отдаём полному readEntriesLocked.
			return "", nil, false, nil
		}
		if session.LeafID != "" {
			if probe.ID == session.LeafID {
				if !tailEnvelopeValid(typ, line) {
					return "", nil, false, nil
				}
				tailIDs[probe.ID] = true
				return probe.ID, tailIDs, true, nil
			}
			// Не искомая запись: для множества занятых ID достаточно type+id.
			tailIDs[probe.ID] = true
			continue
		}
		// LeafID == "" и !LeafCleared: currentLeafID вернёт "" (строка 366), если в файле есть
		// хоть одна не-legacy запись. Валидный envelope последней непустой строки хвоста —
		// именно такая запись, дальше по файлу искать не нужно. ID с префиксом legacy-
		// legacyOnlyEntries считает legacy-записью → отдаём решение точному fallback.
		if strings.HasPrefix(probe.ID, "legacy-") || !tailEnvelopeValid(typ, line) {
			return "", nil, false, nil
		}
		tailIDs[probe.ID] = true
		return "", tailIDs, true, nil
	}
	// Хвост пуст (только пустые строки) или LeafID не найден среди его записей — точный fallback.
	return "", nil, false, nil
}

// writeLeafEntryLocked сериализует entry и дописывает его в .jsonl, затем обновляет
// LeafID/LeafCleared/UpdatedAt в памяти (мету сессии пишет вызывающий). prevSize — размер
// .jsonl до append: при ошибке дописывания (возможна частичная запись) лог усекается обратно
// до prevSize; поля session при этом не меняются. Под s.mu и storage.lock.
func (s *Store) writeLeafEntryLocked(session *Session, entry Entry, now string, prevSize int64) error {
	line, err := encodeEntry(entry)
	if err != nil {
		label := entry.Kind
		if entry.Kind == "message" {
			label = "сообщение"
		}
		return fmt.Errorf("не удалось сериализовать %s: %w", label, err)
	}
	if err := s.appendJSONLine(s.messagesFile(session.ID), line); err != nil {
		if truncErr := truncateSessionLog(s.messagesFile(session.ID), prevSize); truncErr != nil {
			return fmt.Errorf("%w; %s", err, storageErr("storage.session.appendRollback", truncErr))
		}
		return err
	}
	session.LeafID = entry.ID
	session.LeafCleared = false
	session.UpdatedAt = now
	return nil
}

// appendLeafEntryLocked дописывает entry в JSONL (parent = текущий лист, свежий id) по уже
// прочитанным entries и делает его листом сессии. prevSize — размер .jsonl до append.
// Мету сессии записывает вызывающий.
func (s *Store) appendLeafEntryLocked(session *Session, entries []Entry, entry Entry, prevSize int64) (Entry, error) {
	now := nowStamp()
	entry.ID = newEntryID(entryIDSet(entries))
	entry.ParentID = currentLeafID(session, entries)
	entry.Timestamp = now
	if err := s.writeLeafEntryLocked(session, entry, now, prevSize); err != nil {
		return Entry{}, err
	}
	return entry, nil
}

// appendLeafEntryFastLocked — горячий путь appendLeafEntryLocked без полного чтения .jsonl:
// ParentID и занятые ID берутся из fastLeafParentLocked, при okFast=false — точный fallback
// на readEntriesLocked+currentLeafID. now — общий штамп записи (AddMessage ставит его же в
// message.CreatedAt). prevSize — размер .jsonl до append (для отката при ошибке).
// Вызывается под s.mu и storage.lock.
func (s *Store) appendLeafEntryFastLocked(session *Session, entry Entry, now string, prevSize int64) (Entry, error) {
	parentID, existing, okFast, err := s.fastLeafParentLocked(session)
	if err != nil {
		return Entry{}, err
	}
	if !okFast {
		entries, err := s.readEntriesLocked(session.ID)
		if err != nil {
			return Entry{}, err
		}
		existing = entryIDSet(entries)
		parentID = currentLeafID(session, entries)
	}
	if existing == nil {
		existing = make(map[string]bool)
	}
	if parentID != "" {
		// Новый id не должен совпасть с parent (и с LeafID).
		existing[parentID] = true
	}
	entry.ID = newEntryID(existing)
	entry.ParentID = parentID
	entry.Timestamp = now
	if err := s.writeLeafEntryLocked(session, entry, now, prevSize); err != nil {
		return Entry{}, err
	}
	return entry, nil
}

// AddBranchSummary добавляет сводку покинутой ветки в текущий лист и делает её новым листом.
func (s *Store) AddBranchSummary(sessionID, summary, fromID string) (Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return Entry{}, err
	}
	defer release()
	session, err := s.sessionOrErrLocked(sessionID)
	if err != nil {
		return Entry{}, err
	}
	summary = strings.TrimSpace(summary)
	if summary == "" {
		return Entry{}, storageErr("storage.session.summaryRequired")
	}
	backup := *session
	prevSize, err := s.messagesSizeLocked(session.ID)
	if err != nil {
		return Entry{}, err
	}
	entry, err := s.appendLeafEntryFastLocked(session, Entry{
		Kind:    "branch_summary",
		Summary: summary,
		FromID:  fromID,
	}, nowStamp(), prevSize)
	if err != nil {
		return Entry{}, err
	}
	if err := s.writeSessionAfterAppendLocked(session, backup, prevSize); err != nil {
		return Entry{}, err
	}
	return entry, nil
}

// AddModelChange записывает смену модели в активную ветку и делает запись листом.
func (s *Store) AddModelChange(sessionID, provider, model, baseURL string) (Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return Entry{}, err
	}
	defer release()
	session, err := s.sessionOrErrLocked(sessionID)
	if err != nil {
		return Entry{}, err
	}
	provider = strings.ToLower(strings.TrimSpace(provider))
	if provider != "openai" && provider != "anthropic" {
		return Entry{}, storageErr("storage.session.badProvider", provider)
	}
	model = strings.TrimSpace(model)
	if model == "" {
		return Entry{}, storageErr("storage.session.modelRequired")
	}
	baseURL = strings.TrimSpace(baseURL)
	backup := *session
	prevSize, err := s.messagesSizeLocked(session.ID)
	if err != nil {
		return Entry{}, err
	}
	entry, err := s.appendLeafEntryFastLocked(session, Entry{
		Kind:     "model_change",
		Provider: provider,
		Model:    model,
		BaseURL:  baseURL,
	}, nowStamp(), prevSize)
	if err != nil {
		return Entry{}, err
	}
	if err := s.writeSessionAfterAppendLocked(session, backup, prevSize); err != nil {
		return Entry{}, err
	}
	return entry, nil
}

// ResetSessionModelOverrides записывает в активную ветку маркер сброса session-level
// переопределений модели/размышлений (model_change с reset: true) и делает его листом.
// История сообщений не затрагивается; последующие model_change/thinking_level_change снова действуют.
func (s *Store) ResetSessionModelOverrides(sessionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return err
	}
	defer release()
	session, err := s.sessionOrErrLocked(sessionID)
	if err != nil {
		return err
	}
	backup := *session
	prevSize, err := s.messagesSizeLocked(session.ID)
	if err != nil {
		return err
	}
	if _, err := s.appendLeafEntryFastLocked(session, Entry{
		Kind:  "model_change",
		Reset: true,
	}, nowStamp(), prevSize); err != nil {
		return err
	}
	return s.writeSessionAfterAppendLocked(session, backup, prevSize)
}

// SwitchSessionRole атомарно (один s.mu и один lockDataDirWrite) меняет роль сессии и
// записывает в активную ветку reset-маркер model_change (reset: true), делая его листом.
// Мета сессии (Role, LeafID, UpdatedAt) пишется одним writeSessionLocked; история сообщений
// не затрагивается. Совпадающая роль — no-op без записи.
func (s *Store) SwitchSessionRole(sessionID, role string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	role = strings.TrimSpace(role)
	if role == "" {
		return storageErr("storage.session.badRole", role)
	}
	release, err := s.lockDataDirWrite()
	if err != nil {
		return err
	}
	defer release()
	session, err := s.sessionOrErrLocked(sessionID)
	if err != nil {
		return err
	}
	if session.Role == role {
		return nil
	}
	backup := *session
	prevSize, err := s.messagesSizeLocked(session.ID)
	if err != nil {
		return err
	}
	if _, err := s.appendLeafEntryFastLocked(session, Entry{Kind: "model_change", Reset: true}, nowStamp(), prevSize); err != nil {
		return err
	}
	session.Role = role
	return s.writeSessionAfterAppendLocked(session, backup, prevSize)
}

// AddThinkingLevelChange записывает смену уровня размышлений в активную ветку (пустой level — явно сброшен).
func (s *Store) AddThinkingLevelChange(sessionID, level string) (Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return Entry{}, err
	}
	defer release()
	session, err := s.sessionOrErrLocked(sessionID)
	if err != nil {
		return Entry{}, err
	}
	level = strings.ToLower(strings.TrimSpace(level))
	if level != "" && !config.ValidReasoningEffort(level) {
		return Entry{}, storageErr("storage.session.badThinkingLevel", level)
	}
	backup := *session
	prevSize, err := s.messagesSizeLocked(session.ID)
	if err != nil {
		return Entry{}, err
	}
	entry, err := s.appendLeafEntryFastLocked(session, Entry{
		Kind:  "thinking_level_change",
		Level: level,
	}, nowStamp(), prevSize)
	if err != nil {
		return Entry{}, err
	}
	if err := s.writeSessionAfterAppendLocked(session, backup, prevSize); err != nil {
		return Entry{}, err
	}
	return entry, nil
}

// AddSessionInfo записывает имя сессии в активную ветку и обновляет заголовок сессии.
func (s *Store) AddSessionInfo(sessionID, name string) (Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.lockDataDirWrite()
	if err != nil {
		return Entry{}, err
	}
	defer release()
	session, err := s.sessionOrErrLocked(sessionID)
	if err != nil {
		return Entry{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return Entry{}, storageErr("storage.session.nameRequired")
	}
	if utf8.RuneCountInString(name) > 200 {
		return Entry{}, storageErr("storage.session.nameTooLong", 200)
	}
	backup := *session
	prevSize, err := s.messagesSizeLocked(session.ID)
	if err != nil {
		return Entry{}, err
	}
	entry, err := s.appendLeafEntryFastLocked(session, Entry{
		Kind: "session_info",
		Name: name,
	}, nowStamp(), prevSize)
	if err != nil {
		return Entry{}, err
	}
	session.Title = name
	if err := s.writeSessionAfterAppendLocked(session, backup, prevSize); err != nil {
		return Entry{}, err
	}
	return entry, nil
}

// SessionSettings — эффективные настройки модели/размышлений активной ветки сессии.
type SessionSettings struct {
	Provider        string
	Model           string
	BaseURL         string
	ReasoningEffort string
	HasModel        bool
	HasThinking     bool
}

// ActiveSessionSettings возвращает последние model_change и thinking_level_change активной ветки.
// Отсутствующая сессия или отсутствие записей → нулевое значение.
func (s *Store) ActiveSessionSettings(sessionID string) (SessionSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var settings SessionSettings
	session, err := s.getSessionLocked(sessionID)
	if err != nil || session == nil {
		return settings, err
	}
	entries, err := s.readEntriesLocked(sessionID)
	if err != nil {
		return settings, err
	}
	for _, e := range branchEntriesLocked(session, entries) {
		switch e.Kind {
		case "model_change":
			if e.Reset {
				// Маркер сброса: модель и thinking снова берутся из конфигурации роли.
				settings = SessionSettings{}
				continue
			}
			settings.HasModel = true
			settings.Provider = e.Provider
			settings.Model = e.Model
			settings.BaseURL = e.BaseURL
		case "thinking_level_change":
			settings.HasThinking = true
			settings.ReasoningEffort = e.Level
		}
	}
	return settings, nil
}

// SetEntryLabel задаёт метку записи (пустая метка удаляет её).
func (s *Store) SetEntryLabel(sessionID, entryID, label string) (*Session, error) {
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
