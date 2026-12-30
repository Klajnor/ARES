package storage

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"ares/internal/fsutil"
	"ares/internal/llm"
)

// maxUsageFileBytes — предел размера <session>.usage.jsonl: при превышении AddUsage
// обрезает самые старые записи (свежие сохраняются), чтение тоже ограничено этим размером.
const maxUsageFileBytes = 1 << 20

// UsageAggregate — агрегат по группе вызовов LLM.
type UsageAggregate struct {
	Calls               int     `json:"calls"`
	PromptTokens        int     `json:"prompt_tokens"`
	CompletionTokens    int     `json:"completion_tokens"`
	ReasoningTokens     int     `json:"reasoning_tokens"`
	TotalTokens         int     `json:"total_tokens"`
	CacheCreationTokens int     `json:"cache_creation_tokens"`
	CacheReadTokens     int     `json:"cache_read_tokens"`
	CostUSD             float64 `json:"cost_usd"`
	DurationMs          int64   `json:"duration_ms"`
}

func (a *UsageAggregate) add(rec llm.UsageRecord) {
	a.Calls++
	a.PromptTokens += rec.PromptTokens
	a.CompletionTokens += rec.CompletionTokens
	a.ReasoningTokens += rec.ReasoningTokens
	a.TotalTokens += rec.TotalTokens
	a.CacheCreationTokens += rec.CacheCreationInputTokens
	a.CacheReadTokens += rec.CacheReadInputTokens
	a.CostUSD += rec.CostUSD
	a.DurationMs += rec.DurationMs
}

// ToolAggregate — агрегат по вызовам одного инструмента (записи Kind="tool").
type ToolAggregate struct {
	Name       string `json:"name"`
	Calls      int    `json:"calls"`
	DurationMs int64  `json:"duration_ms"`
}

// UsageStats — сводка usage по сессии и всем дочерним сессиям (рекурсивно).
type UsageStats struct {
	SessionID         string                     `json:"session_id"`
	Sessions          int                        `json:"sessions"`
	StartedAt         string                     `json:"started_at,omitempty"`
	EndedAt           string                     `json:"ended_at,omitempty"`
	Models            []string                   `json:"models"`
	Providers         []string                   `json:"providers"`
	ReasoningEfforts  []string                   `json:"reasoning_efforts"`
	Totals            UsageAggregate             `json:"totals"`
	ByRole            map[string]*UsageAggregate `json:"by_role"`
	ByModel           map[string]*UsageAggregate `json:"by_model"`
	ByProvider        map[string]*UsageAggregate `json:"by_provider"`
	ByReasoningEffort map[string]*UsageAggregate `json:"by_reasoning_effort"`
	ToolCalls         int                        `json:"tool_calls"`
	ToolDurationMs    int64                      `json:"tool_duration_ms"`
	Tools             []ToolAggregate            `json:"tools"`
}

func (s *Store) usageFile(sessionID string) string {
	return filepath.Join(s.dir, sessionID+".usage.jsonl")
}

// AddUsage дописывает usage-запись вызова LLM в <sessionID>.usage.jsonl.
func (s *Store) AddUsage(sessionID string, rec llm.UsageRecord) error {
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
		return errors.New("сессия " + sessionID + " не найдена")
	}
	if rec.SessionID == "" {
		rec.SessionID = sessionID
	}
	if rec.Timestamp == "" {
		rec.Timestamp = nowStamp()
	}
	line, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	path := s.usageFile(sessionID)
	size := int64(0)
	if info, serr := os.Stat(path); serr == nil {
		size = info.Size()
	}
	if size+int64(len(line))+1 <= maxUsageFileBytes {
		return s.appendJSONLine(path, line)
	}
	return s.rewriteUsageLocked(path, line)
}

// rewriteUsageLocked атомарно переписывает usage-файл, оставляя самые свежие целые
// записи, которые влезают в maxUsageFileBytes вместе с новой записью newLine.
// Вызывается под s.mu и lockDataDirWrite (их уже держит AddUsage); повторно не лочится.
// Старые строки не разрываются (ротация только по границам строк); новая запись
// сохраняется всегда — если сама больше лимита, файл будет чуть больше (крайне маловероятно).
func (s *Store) rewriteUsageLocked(path string, newLine []byte) error {
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	lines := make([][]byte, 0)
	for _, ln := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		lines = append(lines, []byte(ln))
	}
	budget := maxUsageFileBytes - len(newLine) - 1
	kept := make([][]byte, 0, len(lines)+1)
	used := 0
	for i := len(lines) - 1; i >= 0; i-- {
		cost := len(lines[i]) + 1
		if used+cost > budget {
			break
		}
		used += cost
		kept = append(kept, lines[i])
	}
	// Разворачиваем обратно в хронологический порядок (старые → новые).
	for i, j := 0, len(kept)-1; i < j; i, j = i+1, j-1 {
		kept[i], kept[j] = kept[j], kept[i]
	}
	buf := make([]byte, 0, used+len(newLine)+1)
	for _, ln := range kept {
		buf = append(buf, ln...)
		buf = append(buf, '\n')
	}
	buf = append(buf, newLine...)
	buf = append(buf, '\n')
	if err := s.ensureDir(); err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(path, buf, 0o644)
}

func (s *Store) readUsageLocked(sessionID string) ([]llm.UsageRecord, error) {
	if !validID(sessionID) {
		return nil, nil
	}
	f, err := os.Open(s.usageFile(sessionID))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	// Читаем не больше последнего 1 MiB файла (ограничивает чтение legacy-файлов);
	// первая (частичная) строка такого хвоста пропускается.
	skipFirst := false
	if info, serr := f.Stat(); serr == nil && info.Size() > maxUsageFileBytes {
		if _, serr := f.Seek(info.Size()-maxUsageFileBytes, io.SeekStart); serr == nil {
			skipFirst = true
		}
	}
	records := make([]llm.UsageRecord, 0)
	err = forEachLine(f, func(line string) error {
		if skipFirst {
			skipFirst = false
			return nil
		}
		if line == "" {
			return nil
		}
		var rec llm.UsageRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			return nil
		}
		records = append(records, rec)
		return nil
	})
	if err != nil {
		return records, err
	}
	return records, nil
}

// GetUsage читает usage-записи сессии.
func (s *Store) GetUsage(sessionID string) ([]llm.UsageRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readUsageLocked(sessionID)
}

func sortedUnique(values map[string]bool) []string {
	out := make([]string, 0, len(values))
	for v := range values {
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}

// UsageStats агрегирует usage текущей сессии и всех дочерних (рекурсивно) по ролям,
// моделям, провайдерам и reasoning effort; время начала/конца — по usage, иначе по сообщениям.
func (s *Store) UsageStats(sessionID string) (*UsageStats, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.getSessionLocked(sessionID)
	if err != nil {
		return nil, err
	}
	if root == nil {
		return nil, errors.New("сессия " + sessionID + " не найдена")
	}
	sessions, err := s.readAllSessionsLocked()
	if err != nil {
		return nil, err
	}
	children := map[string][]string{}
	for _, session := range sessions {
		if session.ParentSessionID != "" {
			children[session.ParentSessionID] = append(children[session.ParentSessionID], session.ID)
		}
	}
	subtree := []string{}
	seen := map[string]bool{}
	queue := []string{sessionID}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		if seen[current] {
			continue
		}
		seen[current] = true
		subtree = append(subtree, current)
		queue = append(queue, children[current]...)
	}

	stats := &UsageStats{
		SessionID:         sessionID,
		Sessions:          len(subtree),
		ByRole:            map[string]*UsageAggregate{},
		ByModel:           map[string]*UsageAggregate{},
		ByProvider:        map[string]*UsageAggregate{},
		ByReasoningEffort: map[string]*UsageAggregate{},
	}
	models := map[string]bool{}
	providers := map[string]bool{}
	efforts := map[string]bool{}

	started, ended := "", ""
	markTime := func(ts string) {
		ts = strings.TrimSpace(ts)
		if ts == "" {
			return
		}
		if started == "" || ts < started {
			started = ts
		}
		if ended == "" || ts > ended {
			ended = ts
		}
	}
	addGroup := func(groups map[string]*UsageAggregate, key string, rec llm.UsageRecord) {
		agg := groups[key]
		if agg == nil {
			agg = &UsageAggregate{}
			groups[key] = agg
		}
		agg.add(rec)
	}

	hasUsageTime := false
	tools := map[string]*ToolAggregate{}
	for _, id := range subtree {
		records, err := s.readUsageLocked(id)
		if err != nil {
			return nil, err
		}
		for _, rec := range records {
			if rec.Timestamp != "" {
				hasUsageTime = true
				markTime(rec.Timestamp)
			}
			if rec.Kind == "tool" {
				// Вызов инструмента: в LLM-агрегаты не входит, только в сводку по инструментам.
				agg := tools[rec.Tool]
				if agg == nil {
					agg = &ToolAggregate{Name: rec.Tool}
					tools[rec.Tool] = agg
				}
				agg.Calls++
				agg.DurationMs += rec.DurationMs
				stats.ToolCalls++
				stats.ToolDurationMs += rec.DurationMs
				continue
			}
			if rec.Kind != "" {
				continue
			}
			stats.Totals.add(rec)
			addGroup(stats.ByRole, rec.Role, rec)
			addGroup(stats.ByModel, rec.Model, rec)
			addGroup(stats.ByProvider, rec.Provider, rec)
			addGroup(stats.ByReasoningEffort, rec.ReasoningEffort, rec)
			if rec.Model != "" {
				models[rec.Model] = true
			}
			if rec.Provider != "" {
				providers[rec.Provider] = true
			}
			if rec.ReasoningEffort != "" {
				efforts[rec.ReasoningEffort] = true
			}
		}
	}
	// Время начала/конца: если usage-записей нет — по сообщениям сессий из поддерева.
	if !hasUsageTime {
		for _, id := range subtree {
			messages, err := s.readMessagesLocked(id)
			if err != nil {
				continue
			}
			for _, message := range messages {
				markTime(message.CreatedAt)
			}
		}
	}
	if !hasUsageTime && started == "" {
		started, ended = root.CreatedAt, root.UpdatedAt
	}
	stats.StartedAt = started
	stats.EndedAt = ended
	stats.Models = sortedUnique(models)
	stats.Providers = sortedUnique(providers)
	stats.ReasoningEfforts = sortedUnique(efforts)
	stats.Tools = make([]ToolAggregate, 0, len(tools))
	for _, agg := range tools {
		stats.Tools = append(stats.Tools, *agg)
	}
	sort.Slice(stats.Tools, func(i, j int) bool {
		if stats.Tools[i].DurationMs != stats.Tools[j].DurationMs {
			return stats.Tools[i].DurationMs > stats.Tools[j].DurationMs
		}
		if stats.Tools[i].Calls != stats.Tools[j].Calls {
			return stats.Tools[i].Calls > stats.Tools[j].Calls
		}
		return stats.Tools[i].Name < stats.Tools[j].Name
	})
	return stats, nil
}
