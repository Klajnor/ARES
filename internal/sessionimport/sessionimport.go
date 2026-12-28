// Package sessionimport импортирует сессии внешних агентов: Pi (JSONL-файлы и каталоги
// ~/.pi/agent/sessions) и OpenCode (SQLite opencode.db, схемы v2 и v1 — только чтение).
// ARES JSONL обрабатывается существующим storage.ImportSessionFromJSONL (ErrNotExternal).
package sessionimport

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"ares/internal/llm"
)

// Format — внешний формат сессий.
type Format string

const (
	FormatPi          Format = "pi"          // Pi JSONL (v1/v2/v3, дерево parentId или линейный)
	FormatOpenCodeV2  Format = "opencode-v2" // OpenCode SQLite: session_v2/session_message/session_part
	FormatOpenCodeV1  Format = "opencode-v1" // OpenCode SQLite: session/message/part
	sqliteHeaderMagic        = "SQLite format 3\x00"
	maxWalkDepth             = 4
)

// ErrNotExternal — файл не является внешней сессией Pi/OpenCode (например, ARES JSONL).
var ErrNotExternal = errors.New("sessionimport: not an external session format")

// Session — импортированная сессия внешнего агента до записи в storage.
type Session struct {
	Title      string
	RoleHint   string // подсказка роли (OpenCode agent); пусто — роль по умолчанию
	Workspaces []string
	CreatedAt  time.Time // нулевое — вызывающий берёт текущее время
	Messages   []llm.Message
}

// ParseFile определяет формат по содержимому и разбирает сессии:
//   - файл SQLite (магия "SQLite format 3\0" или расширение .db/.sqlite) → OpenCode DB;
//   - каталог с opencode.db → OpenCode DB; иначе рекурсивно (*.jsonl, глубина ≤ 4) → Pi;
//   - .jsonl с заголовком Pi ({"type":"session"} + version/cwd) → Pi; иначе ErrNotExternal.
func ParseFile(path string) (Format, []Session, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", nil, ErrNotExternal
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", nil, err
	}
	if info.IsDir() {
		ocDB := filepath.Join(path, "opencode.db")
		if st, err := os.Stat(ocDB); err == nil && !st.IsDir() {
			return ParseOpenCodeDB(ocDB)
		}
		files, err := findPiFiles(path)
		if err != nil {
			return "", nil, err
		}
		if len(files) == 0 {
			return "", nil, fmt.Errorf("sessionimport: no session files found in %s", path)
		}
		var sessions []Session
		for _, file := range files {
			list, err := ParsePiFile(file)
			if err != nil {
				return "", nil, fmt.Errorf("sessionimport: %s: %w", file, err)
			}
			sessions = append(sessions, list...)
		}
		return FormatPi, sessions, nil
	}
	head, err := readHead(path, len(sqliteHeaderMagic))
	if err != nil {
		return "", nil, err
	}
	ext := strings.ToLower(filepath.Ext(path))
	if bytes.HasPrefix(head, []byte(sqliteHeaderMagic)) || ext == ".db" || ext == ".sqlite" || ext == ".sqlite3" {
		return ParseOpenCodeDB(path)
	}
	if isPiHeaderFile(path) {
		list, err := ParsePiFile(path)
		if err != nil {
			return "", nil, err
		}
		return FormatPi, list, nil
	}
	return "", nil, ErrNotExternal
}

func readHead(path string, n int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf := make([]byte, n)
	read, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, err
	}
	return buf[:read], nil
}

// isPiHeaderFile: первая непустая строка — JSON-объект с "type":"session" и (числовым
// "version" или строковым "cwd") — признак заголовка Pi (у ARES JSONL этих полей нет).
func isPiHeaderFile(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 64<<10)
	for {
		raw, err := r.ReadBytes('\n')
		line := bytes.TrimSpace(raw)
		if len(line) > 0 {
			var header struct {
				Type    string          `json:"type"`
				Version json.RawMessage `json:"version"`
				Cwd     string          `json:"cwd"`
			}
			if json.Unmarshal(line, &header) != nil || header.Type != "session" {
				return false
			}
			ver := bytes.TrimSpace(header.Version)
			if len(ver) > 0 && ver[0] != 'n' && ver[0] != '"' {
				return true
			}
			return strings.TrimSpace(header.Cwd) != ""
		}
		if err != nil {
			return false
		}
	}
}

// findPiFiles рекурсивно собирает *.jsonl (глубина ≤ maxWalkDepth от корня), сортирует по пути.
func findPiFiles(root string) ([]string, error) {
	root = filepath.Clean(root)
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // недоступные каталоги/файлы пропускаем
		}
		if path == root {
			return nil
		}
		rel, rerr := filepath.Rel(root, path)
		if rerr != nil {
			return nil
		}
		depth := len(strings.Split(filepath.ToSlash(rel), "/"))
		if d.IsDir() {
			if depth >= maxWalkDepth {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.EqualFold(filepath.Ext(path), ".jsonl") {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	return files, nil
}

// ParsePiFile разбирает один Pi JSONL-файл (заголовок + записи дерева; лист — последняя
// запись файла, ветка — вверх по parentId; v1 без id/parentId — линейный порядок строк).
func ParsePiFile(path string) ([]Session, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	type piNode struct {
		id     string
		parent string
		hasRel bool // у записи есть id/parentId (дерево)
		msg    *llm.Message
	}
	var nodes []piNode
	var header struct {
		Type      string `json:"type"`
		Version   int    `json:"version"`
		Timestamp string `json:"timestamp"`
		Cwd       string `json:"cwd"`
	}
	title := ""
	headerSeen := false
	treeMode := false

	r := bufio.NewReaderSize(f, 256<<10)
	lineNo := 0
	for {
		raw, rerr := r.ReadBytes('\n')
		line := bytes.TrimSpace(raw)
		if len(line) > 0 {
			lineNo++
			if !headerSeen {
				if err := json.Unmarshal(line, &header); err != nil || header.Type != "session" {
					return nil, ErrNotExternal
				}
				headerSeen = true
				if header.Version >= 2 {
					treeMode = true
				}
			} else {
				var pl struct {
					Type     string          `json:"type"`
					ID       string          `json:"id"`
					ParentID *string         `json:"parentId"`
					Message  json.RawMessage `json:"message"`
					Name     string          `json:"name"`
				}
				if err := json.Unmarshal(line, &pl); err != nil {
					return nil, fmt.Errorf("sessionimport: invalid Pi session line %d: %w", lineNo, err)
				}
				node := piNode{id: strings.TrimSpace(pl.ID)}
				if pl.ParentID != nil {
					node.parent = strings.TrimSpace(*pl.ParentID)
				}
				if pl.ID != "" || pl.ParentID != nil {
					node.hasRel = true
					treeMode = true
				}
				switch strings.ToLower(strings.TrimSpace(pl.Type)) {
				case "message":
					if msg, ok := parsePiMessage(pl.Message); ok {
						node.msg = &msg
					}
				case "session_info":
					if name := cleanTitle(pl.Name); name != "" {
						title = name
					}
				}
				nodes = append(nodes, node)
			}
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				break
			}
			return nil, rerr
		}
	}
	if !headerSeen {
		return nil, ErrNotExternal
	}

	var msgs []llm.Message
	if !treeMode {
		for _, n := range nodes {
			if n.msg != nil {
				msgs = append(msgs, *n.msg)
			}
		}
	} else {
		byID := make(map[string]int, len(nodes))
		for i, n := range nodes {
			if n.id != "" {
				byID[n.id] = i
			}
		}
		leaf := -1
		for i := len(nodes) - 1; i >= 0; i-- {
			if nodes[i].id != "" {
				leaf = i
				break
			}
		}
		if leaf < 0 {
			for _, n := range nodes {
				if n.msg != nil {
					msgs = append(msgs, *n.msg)
				}
			}
		} else {
			var chain []int
			visited := make(map[int]bool)
			for idx := leaf; idx >= 0 && !visited[idx]; {
				visited[idx] = true
				chain = append(chain, idx)
				parent := nodes[idx].parent
				if parent == "" {
					break
				}
				next, ok := byID[parent]
				if !ok {
					break
				}
				idx = next
			}
			for i := len(chain) - 1; i >= 0; i-- {
				if n := nodes[chain[i]]; n.msg != nil {
					msgs = append(msgs, *n.msg)
				}
			}
		}
	}

	base := filepath.Base(path)
	base = strings.TrimSuffix(base, filepath.Ext(base))
	if title == "" {
		title = firstUserText(msgs)
	}
	if title == "" {
		title = base
	}
	sess := Session{
		Title:      title,
		Workspaces: workspaceFromCWD(header.Cwd),
		CreatedAt:  parseTimestamp(header.Timestamp),
		Messages:   msgs,
	}
	return []Session{sess}, nil
}

type piMessage struct {
	Role       string          `json:"role"`
	Content    json.RawMessage `json:"content"`
	ToolCallID string          `json:"toolCallId"`
	ToolName   string          `json:"toolName"`
	IsError    bool            `json:"isError"`
}

// parsePiMessage конвертирует Pi-сообщение в llm.Message: user/assistant (text + toolCall)
// и toolResult → role "tool". system/bashExecution/custom/thinking пропускаются.
func parsePiMessage(raw json.RawMessage) (llm.Message, bool) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return llm.Message{}, false
	}
	var m piMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return llm.Message{}, false
	}
	switch strings.ToLower(strings.TrimSpace(m.Role)) {
	case "user":
		texts, _ := piContentBlocks(m.Content)
		text := strings.Join(texts, "\n")
		if strings.TrimSpace(text) == "" {
			return llm.Message{}, false
		}
		return llm.Message{Role: "user", Content: text}, true
	case "assistant":
		texts, calls := piContentBlocks(m.Content)
		text := strings.Join(texts, "\n")
		if strings.TrimSpace(text) == "" && len(calls) == 0 {
			return llm.Message{}, false
		}
		return llm.Message{Role: "assistant", Content: text, ToolCalls: calls}, true
	case "toolresult":
		texts, _ := piContentBlocks(m.Content)
		text := strings.Join(texts, "\n")
		if m.IsError {
			if strings.TrimSpace(text) == "" {
				text = "Error: tool failed"
			} else if !strings.HasPrefix(text, "Error:") {
				text = "Error: " + text
			}
		}
		return llm.Message{Role: "tool", ToolCallID: strings.TrimSpace(m.ToolCallID), Name: strings.TrimSpace(m.ToolName), Content: text}, true
	}
	return llm.Message{}, false
}

// piContentBlocks разбирает content Pi (строка или массив блоков): text-блоки склеиваются
// вызывающим, toolCall → llm.ToolCall (arguments — компактная JSON-строка), thinking/image
// пропускаются.
func piContentBlocks(raw json.RawMessage) (texts []string, calls []llm.ToolCall) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	if trimmed[0] == '"' {
		var s string
		if json.Unmarshal(trimmed, &s) == nil && s != "" {
			texts = append(texts, s)
		}
		return texts, nil
	}
	if trimmed[0] != '[' {
		return nil, nil
	}
	var blocks []struct {
		Type      string          `json:"type"`
		Text      string          `json:"text"`
		ID        string          `json:"id"`
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(trimmed, &blocks); err != nil {
		return nil, nil
	}
	for _, b := range blocks {
		switch strings.ToLower(strings.TrimSpace(b.Type)) {
		case "text":
			if b.Text != "" {
				texts = append(texts, b.Text)
			}
		case "toolcall":
			name := strings.TrimSpace(b.Name)
			if name == "" {
				continue
			}
			calls = append(calls, llm.ToolCall{
				ID:       strings.TrimSpace(b.ID),
				Type:     "function",
				Function: llm.FunctionCall{Name: name, Arguments: compactJSONArgs(b.Arguments)},
			})
		}
	}
	return texts, calls
}

// compactJSONArgs приводит arguments к JSON-строке: объект/массив — компактный JSON,
// пусто/null — "{}"; строка с JSON внутри — как есть.
func compactJSONArgs(raw json.RawMessage) string {
	a := bytes.TrimSpace(raw)
	if len(a) == 0 || bytes.Equal(a, []byte("null")) {
		return "{}"
	}
	if a[0] == '"' {
		var s string
		if json.Unmarshal(a, &s) == nil {
			if strings.TrimSpace(s) == "" {
				return "{}"
			}
			return s
		}
		return "{}"
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, a); err != nil {
		return "{}"
	}
	return buf.String()
}

// rawText приводит JSON-поле (строка или массив блоков {type,text}) к тексту.
func rawText(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	if trimmed[0] == '"' {
		var s string
		if json.Unmarshal(trimmed, &s) == nil {
			return s
		}
		return ""
	}
	if trimmed[0] == '[' {
		var items []json.RawMessage
		if json.Unmarshal(trimmed, &items) != nil {
			return ""
		}
		var parts []string
		for _, it := range items {
			t := bytes.TrimSpace(it)
			if len(t) == 0 {
				continue
			}
			if t[0] == '"' {
				var s string
				if json.Unmarshal(t, &s) == nil && s != "" {
					parts = append(parts, s)
				}
				continue
			}
			var block struct {
				Type string `json:"type"`
				Text string `json:"text"`
			}
			if json.Unmarshal(t, &block) == nil && (block.Type == "" || strings.EqualFold(block.Type, "text")) && block.Text != "" {
				parts = append(parts, block.Text)
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

// cleanTitle схлопывает переводы строк/табы в пробелы и обрезает до 80 рун.
func cleanTitle(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	return cutRunes(s, 80)
}

func cutRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

func firstUserText(msgs []llm.Message) string {
	for _, m := range msgs {
		if m.Role == "user" && strings.TrimSpace(m.Content) != "" {
			return cleanTitle(m.Content)
		}
	}
	return ""
}

func parseTimestamp(raw string) time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t
	}
	return time.Time{}
}

// workspaceFromCWD возвращает абсолютный путь cwd как workspace (относительный/пустой — nil).
func workspaceFromCWD(cwd string) []string {
	cwd = strings.TrimSpace(cwd)
	if cwd == "" {
		return nil
	}
	ws := filepath.FromSlash(cwd)
	if !filepath.IsAbs(ws) {
		return nil
	}
	return []string{filepath.Clean(ws)}
}
