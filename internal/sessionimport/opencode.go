package sessionimport

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"ares/internal/llm"
)

// sqliteReadOnlyDSN — DSN только для чтения: mode=ro + query_only(1) + busy_timeout(3000);
// путь percent-экранируется посегментно (пробелы, кириллица, ?/# в имени файла).
func sqliteReadOnlyDSN(absPath string) string {
	segs := strings.Split(filepath.ToSlash(absPath), "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	return "file:" + strings.Join(segs, "/") + "?mode=ro&_pragma=query_only(1)&_pragma=busy_timeout(3000)"
}

// ParseOpenCodeDB читает opencode.db (SQLite, только чтение): схема v2 (session_v2 /
// session_message / session_part) или v1 (session / message / part). Корневые сессии
// (parent_id пуст); дочерние (субагенты) пропускаются.
func ParseOpenCodeDB(path string) (Format, []Session, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", nil, err
	}
	db, err := sql.Open("sqlite", sqliteReadOnlyDSN(abs))
	if err != nil {
		return "", nil, fmt.Errorf("sessionimport: open OpenCode database: %w", err)
	}
	defer db.Close()
	format, err := detectOpenCodeSchema(db)
	if err != nil {
		return "", nil, err
	}
	var sessions []Session
	if format == FormatOpenCodeV2 {
		sessions, err = parseOpenCodeV2(db)
	} else {
		sessions, err = parseOpenCodeV1(db)
	}
	if err != nil {
		return "", nil, err
	}
	return format, sessions, nil
}

func detectOpenCodeSchema(db *sql.DB) (Format, error) {
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table'`)
	if err != nil {
		return "", fmt.Errorf("sessionimport: read OpenCode schema: %w", err)
	}
	defer rows.Close()
	tables := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return "", fmt.Errorf("sessionimport: read OpenCode schema: %w", err)
		}
		tables[strings.ToLower(name)] = true
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("sessionimport: read OpenCode schema: %w", err)
	}
	if tables["session_v2"] && tables["session_message"] {
		return FormatOpenCodeV2, nil
	}
	if tables["session"] && tables["message"] && tables["part"] {
		return FormatOpenCodeV1, nil
	}
	return "", errors.New("sessionimport: unsupported OpenCode database schema")
}

func tableColumns(db *sql.DB, table string) (map[string]bool, error) {
	rows, err := db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols := map[string]bool{}
	for rows.Next() {
		var cid, notNull, pk int
		var name, typ string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
			return nil, err
		}
		cols[strings.ToLower(name)] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return cols, nil
}

type openCodeSessionRow struct {
	id        string
	title     string
	directory string
	agent     string
	createdMs int64
}

func openCodeSessionFromRow(row openCodeSessionRow, msgs []llm.Message, fallbackTitle string) Session {
	title := cleanTitle(row.title)
	if title == "" {
		title = firstUserText(msgs)
	}
	if title == "" {
		title = fallbackTitle
	}
	sess := Session{
		Title:      title,
		RoleHint:   strings.TrimSpace(row.agent),
		Workspaces: workspaceFromCWD(row.directory),
		Messages:   msgs,
	}
	if row.createdMs > 0 {
		sess.CreatedAt = time.UnixMilli(row.createdMs).UTC()
	}
	return sess
}

// ---------------- OpenCode schema v2 ----------------

type ocV2Message struct {
	id   string
	typ  string
	data string
}

type ocV2Part struct {
	typ    string
	callID string
	data   string
}

func parseOpenCodeV2(db *sql.DB) ([]Session, error) {
	rows, err := db.Query(`SELECT id, COALESCE(title, ''), COALESCE(directory, ''), COALESCE(agent, ''), COALESCE(time_created, 0)
		FROM session_v2 WHERE parent_id IS NULL OR parent_id = '' ORDER BY time_created, id`)
	if err != nil {
		return nil, fmt.Errorf("sessionimport: read OpenCode sessions: %w", err)
	}
	var list []openCodeSessionRow
	for rows.Next() {
		var row openCodeSessionRow
		if err := rows.Scan(&row.id, &row.title, &row.directory, &row.agent, &row.createdMs); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("sessionimport: read OpenCode sessions: %w", err)
		}
		list = append(list, row)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("sessionimport: read OpenCode sessions: %w", err)
	}
	_ = rows.Close()

	var out []Session
	for _, row := range list {
		msgs, err := openCodeV2Messages(db, row.id)
		if err != nil {
			return nil, err
		}
		out = append(out, openCodeSessionFromRow(row, msgs, row.id))
	}
	return out, nil
}

func openCodeV2Messages(db *sql.DB, sessionID string) ([]llm.Message, error) {
	rows, err := db.Query(`SELECT id, COALESCE(type, ''), COALESCE(data, '') FROM session_message
		WHERE session_id = ? ORDER BY seq, time_created, id`, sessionID)
	if err != nil {
		return nil, fmt.Errorf("sessionimport: read OpenCode messages: %w", err)
	}
	var msgs []ocV2Message
	for rows.Next() {
		var m ocV2Message
		if err := rows.Scan(&m.id, &m.typ, &m.data); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("sessionimport: read OpenCode messages: %w", err)
		}
		msgs = append(msgs, m)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("sessionimport: read OpenCode messages: %w", err)
	}
	_ = rows.Close()

	prows, err := db.Query(`SELECT COALESCE(message_id, ''), COALESCE(type, ''), COALESCE(call_id, ''), COALESCE(data, '')
		FROM session_part WHERE session_id = ? ORDER BY message_id, ordinal`, sessionID)
	if err != nil {
		return nil, fmt.Errorf("sessionimport: read OpenCode parts: %w", err)
	}
	parts := map[string][]ocV2Part{}
	for prows.Next() {
		var mid string
		var p ocV2Part
		if err := prows.Scan(&mid, &p.typ, &p.callID, &p.data); err != nil {
			_ = prows.Close()
			return nil, fmt.Errorf("sessionimport: read OpenCode parts: %w", err)
		}
		parts[mid] = append(parts[mid], p)
	}
	if err := prows.Err(); err != nil {
		_ = prows.Close()
		return nil, fmt.Errorf("sessionimport: read OpenCode parts: %w", err)
	}
	_ = prows.Close()

	var out []llm.Message
	for _, m := range msgs {
		switch strings.ToLower(strings.TrimSpace(m.typ)) {
		case "user":
			var d struct {
				Text    string          `json:"text"`
				Content json.RawMessage `json:"content"`
			}
			_ = json.Unmarshal([]byte(m.data), &d)
			text := d.Text
			if strings.TrimSpace(text) == "" {
				text = rawText(d.Content)
			}
			if strings.TrimSpace(text) == "" {
				continue
			}
			out = append(out, llm.Message{Role: "user", Content: text})
		case "assistant":
			var texts []string
			var calls []llm.ToolCall
			var toolMsgs []llm.Message
			for _, p := range parts[m.id] {
				switch strings.ToLower(strings.TrimSpace(p.typ)) {
				case "text":
					var d struct {
						Text string `json:"text"`
					}
					if json.Unmarshal([]byte(p.data), &d) == nil && d.Text != "" {
						texts = append(texts, d.Text)
					}
				case "tool":
					call, toolMsg, ok := openCodeToolPart(p.callID, p.data, true)
					if !ok {
						continue
					}
					calls = append(calls, call)
					toolMsgs = append(toolMsgs, toolMsg)
				}
			}
			text := strings.Join(texts, "\n")
			if strings.TrimSpace(text) == "" && len(calls) == 0 {
				continue
			}
			out = append(out, llm.Message{Role: "assistant", Content: text, ToolCalls: calls})
			out = append(out, toolMsgs...)
		}
	}
	return out, nil
}

// openCodeToolPart разбирает tool-часть (v2: data.id/name/state.{status,input,content,output,error};
// v1: data.callID/tool/state.*). Возвращает ToolCall и парное сообщение role "tool".
func openCodeToolPart(partCallID, data string, v2 bool) (llm.ToolCall, llm.Message, bool) {
	var d struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		CallID  string `json:"callID"`
		CallID2 string `json:"callId"`
		Tool    string `json:"tool"`
		State   struct {
			Status  string          `json:"status"`
			Input   json.RawMessage `json:"input"`
			Content json.RawMessage `json:"content"`
			Output  json.RawMessage `json:"output"`
			Error   string          `json:"error"`
		} `json:"state"`
	}
	if json.Unmarshal([]byte(data), &d) != nil {
		return llm.ToolCall{}, llm.Message{}, false
	}
	name := strings.TrimSpace(d.Name)
	if v2 {
		if name == "" {
			name = strings.TrimSpace(d.Tool)
		}
	} else {
		if name == "" {
			name = strings.TrimSpace(d.Tool)
		}
	}
	if name == "" {
		return llm.ToolCall{}, llm.Message{}, false
	}
	callID := strings.TrimSpace(d.ID)
	if callID == "" {
		callID = strings.TrimSpace(d.CallID)
	}
	if callID == "" {
		callID = strings.TrimSpace(d.CallID2)
	}
	if callID == "" {
		callID = strings.TrimSpace(partCallID)
	}
	content := rawText(d.State.Content)
	if strings.TrimSpace(content) == "" {
		content = rawText(d.State.Output)
	}
	if strings.EqualFold(strings.TrimSpace(d.State.Status), "error") {
		errText := strings.TrimSpace(d.State.Error)
		switch {
		case errText != "":
			content = "Error: " + errText
		case strings.TrimSpace(content) == "":
			content = "Error: tool failed"
		case !strings.HasPrefix(content, "Error:"):
			content = "Error: " + content
		}
	}
	call := llm.ToolCall{
		ID:       callID,
		Type:     "function",
		Function: llm.FunctionCall{Name: name, Arguments: compactJSONArgs(d.State.Input)},
	}
	msg := llm.Message{Role: "tool", ToolCallID: callID, Name: name, Content: content}
	return call, msg, true
}

// ---------------- OpenCode schema v1 (best effort: session / message / part) ----------------

func parseOpenCodeV1(db *sql.DB) ([]Session, error) {
	cols, err := tableColumns(db, "session")
	if err != nil {
		return nil, fmt.Errorf("sessionimport: read OpenCode schema: %w", err)
	}
	expr := func(col, fallback string) string {
		if cols[col] {
			return "COALESCE(" + col + ", " + fallback + ")"
		}
		return fallback
	}
	order := "id"
	if cols["time_created"] {
		order = "time_created, id"
	}
	q := `SELECT ` + expr("id", "''") + `, ` + expr("title", "''") + `, ` + expr("directory", "''") + `, ` + expr("time_created", "0") + `, ` + expr("parent_id", "''") + ` FROM session ORDER BY ` + order
	rows, err := db.Query(q)
	if err != nil {
		return nil, fmt.Errorf("sessionimport: read OpenCode sessions: %w", err)
	}
	var list []openCodeSessionRow
	for rows.Next() {
		var row openCodeSessionRow
		var parentID string
		if err := rows.Scan(&row.id, &row.title, &row.directory, &row.createdMs, &parentID); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("sessionimport: read OpenCode sessions: %w", err)
		}
		if strings.TrimSpace(parentID) != "" {
			continue // дочерние сессии (субагенты) пропускаются
		}
		list = append(list, row)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("sessionimport: read OpenCode sessions: %w", err)
	}
	_ = rows.Close()

	var out []Session
	for _, row := range list {
		msgs, err := openCodeV1Messages(db, row.id)
		if err != nil {
			return nil, err
		}
		out = append(out, openCodeSessionFromRow(row, msgs, row.id))
	}
	return out, nil
}

func openCodeV1Messages(db *sql.DB, sessionID string) ([]llm.Message, error) {
	mcols, err := tableColumns(db, "message")
	if err != nil {
		return nil, fmt.Errorf("sessionimport: read OpenCode schema: %w", err)
	}
	order := "id"
	if mcols["time_created"] {
		order = "time_created, id"
	}
	q := `SELECT id, COALESCE(data, '') FROM message WHERE session_id = ? ORDER BY ` + order
	rows, err := db.Query(q, sessionID)
	if err != nil {
		return nil, fmt.Errorf("sessionimport: read OpenCode messages: %w", err)
	}
	var ids []string
	var datas []string
	for rows.Next() {
		var id, data string
		if err := rows.Scan(&id, &data); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("sessionimport: read OpenCode messages: %w", err)
		}
		ids = append(ids, id)
		datas = append(datas, data)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("sessionimport: read OpenCode messages: %w", err)
	}
	_ = rows.Close()

	var out []llm.Message
	for i, id := range ids {
		var md struct {
			Role    string          `json:"role"`
			Text    string          `json:"text"`
			Content json.RawMessage `json:"content"`
		}
		_ = json.Unmarshal([]byte(datas[i]), &md)
		role := strings.ToLower(strings.TrimSpace(md.Role))

		prows, err := db.Query(`SELECT COALESCE(data, '') FROM part WHERE message_id = ? ORDER BY id`, id)
		if err != nil {
			return nil, fmt.Errorf("sessionimport: read OpenCode parts: %w", err)
		}
		var partData []string
		for prows.Next() {
			var data string
			if err := prows.Scan(&data); err != nil {
				_ = prows.Close()
				return nil, fmt.Errorf("sessionimport: read OpenCode parts: %w", err)
			}
			partData = append(partData, data)
		}
		if err := prows.Err(); err != nil {
			_ = prows.Close()
			return nil, fmt.Errorf("sessionimport: read OpenCode parts: %w", err)
		}
		_ = prows.Close()

		switch role {
		case "user":
			var texts []string
			for _, pd := range partData {
				var p struct {
					Type string `json:"type"`
					Text string `json:"text"`
				}
				if json.Unmarshal([]byte(pd), &p) == nil && strings.EqualFold(p.Type, "text") && p.Text != "" {
					texts = append(texts, p.Text)
				}
			}
			text := strings.Join(texts, "\n")
			if strings.TrimSpace(text) == "" {
				text = md.Text
				if strings.TrimSpace(text) == "" {
					text = rawText(md.Content)
				}
			}
			if strings.TrimSpace(text) == "" {
				continue
			}
			out = append(out, llm.Message{Role: "user", Content: text})
		case "assistant":
			var texts []string
			var calls []llm.ToolCall
			var toolMsgs []llm.Message
			for _, pd := range partData {
				var p struct {
					Type string `json:"type"`
					Text string `json:"text"`
				}
				if json.Unmarshal([]byte(pd), &p) != nil {
					continue
				}
				switch strings.ToLower(strings.TrimSpace(p.Type)) {
				case "text":
					if p.Text != "" {
						texts = append(texts, p.Text)
					}
				case "tool":
					call, toolMsg, ok := openCodeToolPart("", pd, false)
					if !ok {
						continue
					}
					calls = append(calls, call)
					toolMsgs = append(toolMsgs, toolMsg)
				}
			}
			text := strings.Join(texts, "\n")
			if strings.TrimSpace(text) == "" && len(calls) == 0 {
				continue
			}
			out = append(out, llm.Message{Role: "assistant", Content: text, ToolCalls: calls})
			out = append(out, toolMsgs...)
		}
	}
	return out, nil
}
