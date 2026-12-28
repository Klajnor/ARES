package sessionimport

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func jsonStr(t *testing.T, s string) string {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestParsePiV3TreeLeafAndToolCalls(t *testing.T) {
	dir := t.TempDir()
	cwd := t.TempDir()
	lines := []string{
		`{"type":"session","version":3,"id":"01a2","timestamp":"2026-12-23T21:54:08.120Z","cwd":` + jsonStr(t, filepath.ToSlash(cwd)) + `}`,
		`{"type":"message","id":"a1","parentId":null,"timestamp":"2026-12-23T21:54:09.000Z","message":{"role":"user","content":"hello pi"}}`,
		`{"type":"session_info","id":"a2","parentId":"a1","name":"  My Pi Title  "}`,
		// заброшенная ветка: не должна попасть в импорт
		`{"type":"message","id":"b1","parentId":"a1","timestamp":"2026-12-23T21:54:10.000Z","message":{"role":"user","content":"old branch"}}`,
		`{"type":"message","id":"a3","parentId":"a2","timestamp":"2026-12-23T21:54:11.000Z","message":{"role":"assistant","content":[{"type":"thinking","thinking":"hmm"},{"type":"text","text":"calling"},{"type":"toolCall","id":"call_1","name":"bash","arguments":{"command":"echo hi","timeout":5}}]}}`,
		`{"type":"message","id":"a4","parentId":"a3","timestamp":"2026-12-23T21:54:12.000Z","message":{"role":"toolResult","toolCallId":"call_1","toolName":"bash","content":[{"type":"text","text":"hi\n"}],"isError":false}}`,
		`{"type":"message","id":"a5","parentId":"a4","timestamp":"2026-12-23T21:54:13.000Z","message":{"role":"assistant","content":[{"type":"text","text":"done"},{"type":"toolCall","id":"call_2","name":"read","arguments":{"path":"a.txt"}}]}}`,
		`{"type":"message","id":"a6","parentId":"a5","timestamp":"2026-12-23T21:54:14.000Z","message":{"role":"toolResult","toolCallId":"call_2","toolName":"read","content":[{"type":"text","text":"boom"}],"isError":true}}`,
		`{"type":"model_change","id":"a7","parentId":"a6","provider":"x","modelId":"y"}`,
		`{"type":"message","id":"a8","parentId":"a7","timestamp":"2026-12-23T21:54:15.000Z","message":{"role":"user","content":[{"type":"text","text":"look"},{"type":"image","data":"AAAA","mimeType":"image/png"}]}}`,
		`{"type":"compaction","id":"a9","parentId":"a8","summary":"s"}`,
	}
	path := writeFile(t, dir, "sessions/2026-12-23_pi.jsonl", strings.Join(lines, "\n")+"\n")
	format, sessions, err := ParseFile(path)
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	if format != FormatPi {
		t.Fatalf("format = %q", format)
	}
	if len(sessions) != 1 {
		t.Fatalf("sessions = %d", len(sessions))
	}
	s := sessions[0]
	if s.Title != "My Pi Title" {
		t.Errorf("title = %q", s.Title)
	}
	if s.RoleHint != "" {
		t.Errorf("role hint = %q", s.RoleHint)
	}
	if !reflect.DeepEqual(s.Workspaces, []string{filepath.Clean(cwd)}) {
		t.Errorf("workspaces = %#v", s.Workspaces)
	}
	if want := time.Date(2026, 12, 23, 21, 54, 8, 120_000_000, time.UTC); !s.CreatedAt.Equal(want) {
		t.Errorf("created = %v, want %v", s.CreatedAt, want)
	}
	if len(s.Messages) != 6 {
		t.Fatalf("messages = %d: %+v", len(s.Messages), s.Messages)
	}
	if m := s.Messages[0]; m.Role != "user" || m.Content != "hello pi" {
		t.Errorf("msg[0] = %+v", m)
	}
	if m := s.Messages[1]; m.Role != "assistant" || m.Content != "calling" || len(m.ToolCalls) != 1 ||
		m.ToolCalls[0].ID != "call_1" || m.ToolCalls[0].Type != "function" ||
		m.ToolCalls[0].Function.Name != "bash" || m.ToolCalls[0].Function.Arguments != `{"command":"echo hi","timeout":5}` {
		t.Errorf("msg[1] = %+v", m)
	}
	if m := s.Messages[2]; m.Role != "tool" || m.ToolCallID != "call_1" || m.Name != "bash" || m.Content != "hi\n" {
		t.Errorf("msg[2] = %+v", m)
	}
	if m := s.Messages[3]; m.Role != "assistant" || m.Content != "done" || len(m.ToolCalls) != 1 ||
		m.ToolCalls[0].Function.Name != "read" || m.ToolCalls[0].Function.Arguments != `{"path":"a.txt"}` {
		t.Errorf("msg[3] = %+v", m)
	}
	if m := s.Messages[4]; m.Role != "tool" || m.ToolCallID != "call_2" || m.Name != "read" || m.Content != "Error: boom" {
		t.Errorf("msg[4] = %+v", m)
	}
	if m := s.Messages[5]; m.Role != "user" || m.Content != "look" {
		t.Errorf("msg[5] = %+v", m)
	}
	for _, m := range s.Messages {
		if strings.Contains(m.Content, "old branch") {
			t.Errorf("old branch leaked into import: %+v", m)
		}
	}
}

func TestParsePiV1LinearAndTitleFallback(t *testing.T) {
	dir := t.TempDir()
	lines := []string{
		`{"type":"session","version":1,"timestamp":"2026-01-02T03:04:05Z"}`,
		`{"type":"message","message":{"role":"user","content":"first question"}}`,
		`{"type":"message","message":{"role":"assistant","content":[{"type":"thinking","thinking":"t"},{"type":"text","text":"first answer"}]}}`,
		`{"type":"message","message":{"role":"toolResult","toolCallId":"c9","toolName":"bash","content":"out","isError":false}}`,
		`{"type":"session_info","name":"Ignored later name"}`,
	}
	path := writeFile(t, dir, "linear.jsonl", strings.Join(lines, "\n")+"\n")
	format, sessions, err := ParseFile(path)
	if err != nil || format != FormatPi || len(sessions) != 1 {
		t.Fatalf("ParseFile = %q, %d, %v", format, len(sessions), err)
	}
	s := sessions[0]
	if s.Title != "Ignored later name" {
		t.Errorf("title = %q", s.Title)
	}
	if len(s.Messages) != 3 || s.Messages[0].Content != "first question" || s.Messages[1].Content != "first answer" ||
		s.Messages[2].Role != "tool" || s.Messages[2].Content != "out" {
		t.Fatalf("messages = %+v", s.Messages)
	}
	if len(s.Workspaces) != 0 {
		t.Errorf("workspaces = %#v, want none", s.Workspaces)
	}
	if want := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC); !s.CreatedAt.Equal(want) {
		t.Errorf("created = %v", s.CreatedAt)
	}

	// Без session_info и без cwd: title из первого user (≤80 рун), иначе имя файла.
	lines2 := []string{
		`{"type":"session","version":1}`,
		`{"type":"message","message":{"role":"user","content":"  hello\nworld  "}}`,
	}
	p2 := writeFile(t, dir, "fallback-title.jsonl", strings.Join(lines2, "\n")+"\n")
	_, ss, err := ParseFile(p2)
	if err != nil || len(ss) != 1 || ss[0].Title != "hello world" {
		t.Fatalf("fallback title: %+v, %v", ss, err)
	}
	p3 := writeFile(t, dir, "echo.jsonl", `{"type":"session","version":1}`+"\n")
	_, ss3, err := ParseFile(p3)
	if err != nil || len(ss3) != 1 || ss3[0].Title != "echo" {
		t.Fatalf("file name title: %+v, %v", ss3, err)
	}
}

func TestParseFilePiDirectoryAndDetectionErrors(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "agent/sessions/cwd-a/one.jsonl",
		`{"type":"session","version":3,"cwd":"/tmp/a"}`+"\n"+`{"type":"message","id":"1","parentId":null,"message":{"role":"user","content":"one"}}`+"\n")
	writeFile(t, dir, "agent/sessions/cwd-b/nested/two.jsonl",
		`{"type":"session","version":3}`+"\n"+`{"type":"message","id":"1","parentId":null,"message":{"role":"user","content":"two"}}`+"\n")
	// слишком глубокая вложенность игнорируется
	writeFile(t, dir, "agent/sessions/a/b/c/d/deep.jsonl",
		`{"type":"session","version":3}`+"\n")
	format, sessions, err := ParseFile(filepath.Join(dir, "agent", "sessions"))
	if err != nil || format != FormatPi {
		t.Fatalf("ParseFile(dir) = %q, %v", format, err)
	}
	if len(sessions) != 2 {
		t.Fatalf("sessions = %d, want 2: %+v", len(sessions), sessions)
	}
	if sessions[0].Messages[0].Content != "one" || sessions[1].Messages[0].Content != "two" {
		t.Errorf("order/content = %+v / %+v", sessions[0].Messages, sessions[1].Messages)
	}

	// ARES JSONL (type session без version/cwd) → ErrNotExternal.
	ares := writeFile(t, dir, "ares.jsonl", `{"type":"session","id":"x","title":"t","role":"worker","created_at":"2026-01-01T00:00:00Z"}`+"\n"+`{"role":"user","content":"hi"}`+"\n")
	if _, _, err := ParseFile(ares); !errors.Is(err, ErrNotExternal) {
		t.Errorf("ARES JSONL err = %v, want ErrNotExternal", err)
	}
	// Пустой файл → ErrNotExternal; отсутствующий — os.ErrNotExist.
	empty := writeFile(t, dir, "empty.jsonl", "  \n")
	if _, _, err := ParseFile(empty); !errors.Is(err, ErrNotExternal) {
		t.Errorf("empty err = %v", err)
	}
	if _, _, err := ParseFile(filepath.Join(dir, "missing.jsonl")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing err = %v", err)
	}
	// Битый файл после заголовка → ошибка.
	broken := writeFile(t, dir, "broken.jsonl", `{"type":"session","version":3}`+"\n"+`{not json`+"\n")
	if _, _, err := ParseFile(broken); err == nil {
		t.Error("broken Pi JSONL: expected error")
	}
	// Пустой каталог без сессий → ошибка.
	if _, _, err := ParseFile(t.TempDir()); err == nil {
		t.Error("empty dir: expected error")
	}
}

func openFixtureDB(t *testing.T, path string, ddl ...string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.ToSlash(path))
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	for _, q := range ddl {
		if _, err := db.Exec(q); err != nil {
			_ = db.Close()
			t.Fatalf("fixture exec %q: %v", q, err)
		}
	}
	return db
}

func TestParseOpenCodeV2(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "opencode.db")
	cwd := t.TempDir()
	db := openFixtureDB(t, dbPath,
		`CREATE TABLE session_v2 (id TEXT PRIMARY KEY, parent_id TEXT, title TEXT, directory TEXT, agent TEXT, model TEXT, time_created INTEGER, time_updated INTEGER)`,
		`CREATE TABLE session_message (id TEXT PRIMARY KEY, session_id TEXT, type TEXT, seq INTEGER, time_created INTEGER, data TEXT)`,
		`CREATE TABLE session_part (message_id TEXT, ordinal INTEGER, session_id TEXT, type TEXT, call_id TEXT, data TEXT)`,
	)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("exec: %v", err)
		}
	}
	exec(`INSERT INTO session_v2 VALUES ('ses_r1', NULL, 'OC Root', ?, 'build', '{}', 1000, 1000)`, filepath.ToSlash(cwd))
	exec(`INSERT INTO session_v2 VALUES ('ses_child', 'ses_r1', 'Child Subagent', ?, 'worker', '{}', 1100, 1100)`, filepath.ToSlash(cwd))
	exec(`INSERT INTO session_v2 VALUES ('ses_r2', '', '', '', 'unknown-agent', '{}', 2000, 2000)`)
	exec(`INSERT INTO session_message VALUES ('m1', 'ses_r1', 'user', 1, 10, '{"text":"hi oc"}')`)
	exec(`INSERT INTO session_message VALUES ('m2', 'ses_r1', 'assistant', 2, 20, '{}')`)
	exec(`INSERT INTO session_message VALUES ('m3', 'ses_r1', 'synthetic', 3, 30, '{"text":"skip me"}')`)
	exec(`INSERT INTO session_message VALUES ('m4', 'ses_r1', 'assistant', 4, 40, '{}')`)
	exec(`INSERT INTO session_message VALUES ('m5', 'ses_r1', 'user', 5, 50, '{"text":"next"}')`)
	exec(`INSERT INTO session_message VALUES ('mc', 'ses_child', 'user', 1, 60, '{"text":"child text"}')`)
	exec(`INSERT INTO session_message VALUES ('m6', 'ses_r2', 'user', 1, 70, '{"text":"second session"}')`)
	exec(`INSERT INTO session_message VALUES ('m7', 'ses_r2', 'compaction', 2, 80, '{"text":"compaction"}')`)
	exec(`INSERT INTO session_message VALUES ('m8', 'ses_r2', 'idle', 3, 90, '{}')`)
	exec(`INSERT INTO session_part VALUES ('m2', 0, 'ses_r1', 'reasoning', '', '{"text":"hmm"}')`)
	exec(`INSERT INTO session_part VALUES ('m2', 1, 'ses_r1', 'text', '', '{"text":"answer part 1"}')`)
	exec(`INSERT INTO session_part VALUES ('m2', 2, 'ses_r1', 'tool', 'c1', '{"id":"call_1","name":"bash","state":{"status":"completed","input":{"cmd":"ls"},"content":[{"type":"text","text":"file1"}]}}')`)
	exec(`INSERT INTO session_part VALUES ('m2', 3, 'ses_r1', 'text', '', '{"text":"answer part 2"}')`)
	exec(`INSERT INTO session_part VALUES ('m2', 4, 'ses_r1', 'tool', 'c2', '{"name":"read","state":{"status":"error","input":{"path":"nope"},"error":"no file"}}')`)
	exec(`INSERT INTO session_part VALUES ('m4', 0, 'ses_r1', 'reasoning', '', '{"text":"only reasoning"}')`)
	exec(`INSERT INTO session_part VALUES ('m8', 0, 'ses_r2', 'text', '', '{"text":"idle skipped"}')`)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	infoBefore, err := os.Stat(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	rawBefore, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	format, sessions, err := ParseFile(dbPath)
	if err != nil {
		t.Fatalf("ParseFile(OpenCode v2): %v", err)
	}
	if format != FormatOpenCodeV2 {
		t.Fatalf("format = %q", format)
	}
	if len(sessions) != 2 {
		t.Fatalf("sessions = %d, want 2 roots: %+v", len(sessions), sessions)
	}
	s := sessions[0]
	if s.Title != "OC Root" || s.RoleHint != "build" || len(s.Workspaces) != 1 || filepath.Clean(s.Workspaces[0]) != filepath.Clean(cwd) {
		t.Errorf("session meta = %+v", s)
	}
	if want := time.UnixMilli(1000).UTC(); !s.CreatedAt.Equal(want) {
		t.Errorf("created = %v, want %v", s.CreatedAt, want)
	}
	if len(s.Messages) != 5 {
		t.Fatalf("messages = %d: %+v", len(s.Messages), s.Messages)
	}
	if m := s.Messages[0]; m.Role != "user" || m.Content != "hi oc" {
		t.Errorf("msg[0] = %+v", m)
	}
	if m := s.Messages[1]; m.Role != "assistant" || m.Content != "answer part 1\nanswer part 2" || len(m.ToolCalls) != 2 {
		t.Errorf("msg[1] = %+v", m)
	} else {
		if c := m.ToolCalls[0]; c.ID != "call_1" || c.Function.Name != "bash" || c.Function.Arguments != `{"cmd":"ls"}` || c.Type != "function" {
			t.Errorf("toolCall[0] = %+v", c)
		}
		if c := m.ToolCalls[1]; c.ID != "c2" || c.Function.Name != "read" || c.Function.Arguments != `{"path":"nope"}` {
			t.Errorf("toolCall[1] = %+v", c)
		}
	}
	if m := s.Messages[2]; m.Role != "tool" || m.ToolCallID != "call_1" || m.Name != "bash" || m.Content != "file1" {
		t.Errorf("msg[2] = %+v", m)
	}
	if m := s.Messages[3]; m.Role != "tool" || m.ToolCallID != "c2" || m.Name != "read" || m.Content != "Error: no file" {
		t.Errorf("msg[3] = %+v", m)
	}
	if m := s.Messages[4]; m.Role != "user" || m.Content != "next" {
		t.Errorf("msg[4] = %+v", m)
	}
	for _, m := range s.Messages {
		if strings.Contains(m.Content, "child text") || strings.Contains(m.Content, "only reasoning") || strings.Contains(m.Content, "skip me") {
			t.Errorf("filtered content leaked: %+v", m)
		}
	}
	second := sessions[1]
	if second.Title != "second session" || second.RoleHint != "unknown-agent" || len(second.Workspaces) != 0 {
		t.Errorf("second meta = %+v", second)
	}
	if len(second.Messages) != 1 || second.Messages[0].Role != "user" || second.Messages[0].Content != "second session" {
		t.Errorf("second messages = %+v", second.Messages)
	}
	if want := time.UnixMilli(2000).UTC(); !second.CreatedAt.Equal(want) {
		t.Errorf("second created = %v", second.CreatedAt)
	}

	// Только чтение: файл БД не изменён, sidecar -wal/-shm не созданы.
	infoAfter, err := os.Stat(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	rawAfter, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if infoAfter.Size() != infoBefore.Size() || !infoAfter.ModTime().Equal(infoBefore.ModTime()) || string(rawAfter) != string(rawBefore) {
		t.Errorf("OpenCode DB was modified: size %d→%d mtime %v→%v", infoBefore.Size(), infoAfter.Size(), infoBefore.ModTime(), infoAfter.ModTime())
	}
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if _, err := os.Stat(dbPath + suffix); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("sidecar %s exists after read-only parse: %v", suffix, err)
		}
	}
}

func TestParseOpenCodeV1(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "opencode-v1.db")
	cwd := t.TempDir()
	db := openFixtureDB(t, dbPath,
		`CREATE TABLE session (id TEXT PRIMARY KEY, title TEXT, directory TEXT, parent_id TEXT, time_created INTEGER)`,
		`CREATE TABLE message (id TEXT PRIMARY KEY, session_id TEXT, time_created INTEGER, data TEXT)`,
		`CREATE TABLE part (id TEXT PRIMARY KEY, message_id TEXT, session_id TEXT, time_created INTEGER, data TEXT)`,
	)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("exec: %v", err)
		}
	}
	exec(`INSERT INTO session VALUES ('s1', 'V1 Root', ?, NULL, 500)`, filepath.ToSlash(cwd))
	exec(`INSERT INTO session VALUES ('s2', 'V1 Child', ?, 's1', 600)`, filepath.ToSlash(cwd))
	exec(`INSERT INTO message VALUES ('mm1', 's1', 1, '{"role":"user"}')`)
	exec(`INSERT INTO message VALUES ('mm2', 's1', 2, '{"role":"assistant"}')`)
	exec(`INSERT INTO message VALUES ('mm3', 's1', 3, '{"role":"user"}')`)
	exec(`INSERT INTO part VALUES ('p1', 'mm1', 's1', 10, '{"type":"text","text":"v1 q"}')`)
	exec(`INSERT INTO part VALUES ('p2', 'mm2', 's1', 20, '{"type":"reasoning","text":"skip"}')`)
	exec(`INSERT INTO part VALUES ('p3', 'mm2', 's1', 21, '{"type":"text","text":"v1 a"}')`)
	exec(`INSERT INTO part VALUES ('p4', 'mm2', 's1', 22, '{"type":"tool","callID":"call_v1","tool":"bash","state":{"status":"completed","input":{"command":"pwd"},"output":"/tmp"}}')`)
	exec(`INSERT INTO part VALUES ('p5', 'mm3', 's1', 30, '{"type":"text","text":"v1 q2"}')`)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	format, sessions, err := ParseFile(dbPath)
	if err != nil {
		t.Fatalf("ParseFile(OpenCode v1): %v", err)
	}
	if format != FormatOpenCodeV1 {
		t.Fatalf("format = %q", format)
	}
	if len(sessions) != 1 {
		t.Fatalf("sessions = %d, want 1 root: %+v", len(sessions), sessions)
	}
	s := sessions[0]
	if s.Title != "V1 Root" || len(s.Workspaces) != 1 || filepath.Clean(s.Workspaces[0]) != filepath.Clean(cwd) {
		t.Errorf("meta = %+v", s)
	}
	if len(s.Messages) != 4 {
		t.Fatalf("messages = %d: %+v", len(s.Messages), s.Messages)
	}
	if m := s.Messages[0]; m.Role != "user" || m.Content != "v1 q" {
		t.Errorf("msg[0] = %+v", m)
	}
	if m := s.Messages[1]; m.Role != "assistant" || m.Content != "v1 a" || len(m.ToolCalls) != 1 ||
		m.ToolCalls[0].ID != "call_v1" || m.ToolCalls[0].Function.Name != "bash" || m.ToolCalls[0].Function.Arguments != `{"command":"pwd"}` {
		t.Errorf("msg[1] = %+v", m)
	}
	if m := s.Messages[2]; m.Role != "tool" || m.ToolCallID != "call_v1" || m.Name != "bash" || m.Content != "/tmp" {
		t.Errorf("msg[2] = %+v", m)
	}
	if m := s.Messages[3]; m.Role != "user" || m.Content != "v1 q2" {
		t.Errorf("msg[3] = %+v", m)
	}
}

func TestParseOpenCodeUnsupportedSchemaAndDir(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "other.db")
	db := openFixtureDB(t, dbPath, `CREATE TABLE foo (x TEXT)`)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	_, _, err := ParseFile(dbPath)
	if err == nil || !strings.Contains(err.Error(), "unsupported OpenCode") {
		t.Fatalf("err = %v, want unsupported OpenCode schema", err)
	}
	// Каталог с opencode.db → OpenCode DB.
	ocDir := t.TempDir()
	db2Path := filepath.Join(ocDir, "opencode.db")
	db2 := openFixtureDB(t, db2Path,
		`CREATE TABLE session_v2 (id TEXT PRIMARY KEY, parent_id TEXT, title TEXT, directory TEXT, agent TEXT, model TEXT, time_created INTEGER, time_updated INTEGER)`,
		`CREATE TABLE session_message (id TEXT PRIMARY KEY, session_id TEXT, type TEXT, seq INTEGER, time_created INTEGER, data TEXT)`,
		`CREATE TABLE session_part (message_id TEXT, ordinal INTEGER, session_id TEXT, type TEXT, call_id TEXT, data TEXT)`,
		`INSERT INTO session_v2 VALUES ('r', NULL, 'From Dir', '', '', '{}', 1, 1)`,
		`INSERT INTO session_message VALUES ('m', 'r', 'user', 1, 1, '{"text":"hello dir"}')`,
	)
	if err := db2.Close(); err != nil {
		t.Fatal(err)
	}
	format, sessions, err := ParseFile(ocDir)
	if err != nil || format != FormatOpenCodeV2 || len(sessions) != 1 || sessions[0].Title != "From Dir" {
		t.Fatalf("ParseFile(dir with opencode.db) = %q, %+v, %v", format, sessions, err)
	}
}
