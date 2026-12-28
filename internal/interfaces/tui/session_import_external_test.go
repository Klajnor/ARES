package tui

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"ares/internal/agent"
	"ares/internal/storage"
)

func writePiFixture(t *testing.T, path, cwd, title string, lines ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	cwdJSON, _ := json.Marshal(filepath.ToSlash(cwd))
	all := []string{`{"type":"session","version":3,"id":"s1","timestamp":"2026-12-23T21:54:08.120Z","cwd":` + string(cwdJSON) + `}`}
	if title != "" {
		name, _ := json.Marshal(title)
		all = append(all, `{"type":"session_info","id":"si","parentId":null,"name":`+string(name)+`}`)
		if len(lines) > 0 {
			lines = append([]string(nil), lines...)
			lines[0] = strings.Replace(lines[0], `"parentId":null`, `"parentId":"si"`, 1)
		}
	}
	all = append(all, lines...)
	if err := os.WriteFile(path, []byte(strings.Join(all, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func createTUIOCv2(t *testing.T, path, cwd string) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.ToSlash(path))
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer db.Close()
	for _, q := range []string{
		`CREATE TABLE session_v2 (id TEXT PRIMARY KEY, parent_id TEXT, title TEXT, directory TEXT, agent TEXT, model TEXT, time_created INTEGER, time_updated INTEGER)`,
		`CREATE TABLE session_message (id TEXT PRIMARY KEY, session_id TEXT, type TEXT, seq INTEGER, time_created INTEGER, data TEXT)`,
		`CREATE TABLE session_part (message_id TEXT, ordinal INTEGER, session_id TEXT, type TEXT, call_id TEXT, data TEXT)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("fixture ddl: %v", err)
		}
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("fixture insert: %v", err)
		}
	}
	exec(`INSERT INTO session_v2 VALUES ('ses_tui', NULL, 'OC TUI Session', ?, 'build', '{}', 1700000000000, 1700000000000)`, filepath.ToSlash(cwd))
	exec(`INSERT INTO session_v2 VALUES ('ses_child', 'ses_tui', 'OC Child', ?, 'worker', '{}', 1700000001000, 1700000001000)`, filepath.ToSlash(cwd))
	exec(`INSERT INTO session_message VALUES ('m1', 'ses_tui', 'user', 1, 10, '{"text":"oc question"}')`)
	exec(`INSERT INTO session_message VALUES ('m2', 'ses_tui', 'assistant', 2, 20, '{}')`)
	exec(`INSERT INTO session_part VALUES ('m2', 0, 'ses_tui', 'reasoning', '', '{"text":"hidden"}')`)
	exec(`INSERT INTO session_part VALUES ('m2', 1, 'ses_tui', 'text', '', '{"text":"oc answer"}')`)
	exec(`INSERT INTO session_part VALUES ('m2', 2, 'ses_tui', 'tool', 'c1', '{"id":"call_oc","name":"bash","state":{"status":"completed","input":{"cmd":"dir"},"content":[{"type":"text","text":"files"}]}}')`)
	exec(`INSERT INTO session_message VALUES ('mc', 'ses_child', 'user', 1, 30, '{"text":"child skipped"}')`)
}

func TestSessionsImportPiFileAndDirectory(t *testing.T) {
	a, _ := newSessionFSApp(t, true)
	store := a.rt.Storage
	ws := t.TempDir()
	piPath := filepath.Join(t.TempDir(), "pi-session.jsonl")
	writePiFixture(t, piPath, ws, "Pi Ext Title",
		`{"type":"message","id":"u1","parentId":null,"message":{"role":"user","content":"pi hello"}}`,
		`{"type":"message","id":"a1","parentId":"u1","message":{"role":"assistant","content":[{"type":"text","text":"pi reply"},{"type":"toolCall","id":"call_pi","name":"bash","arguments":{"command":"echo 1"}}]}}`,
		`{"type":"message","id":"t1","parentId":"a1","message":{"role":"toolResult","toolCallId":"call_pi","toolName":"bash","content":[{"type":"text","text":"1"}]}}`,
	)
	a.runCommand(Command{Name: "sessions", Arg: "import " + piPath})
	kind, text := lastBlockText(a)
	if kind != blockPlain || !strings.Contains(text, "Imported session: Pi Ext Title (") {
		t.Fatalf("Pi import block = %v %q", kind, text)
	}
	if a.current == nil || a.current.Title != "Pi Ext Title" {
		t.Fatalf("a.current = %+v", a.current)
	}
	primary := a.rt.SnapshotSettings().Primary
	if a.current.Role != primary {
		t.Errorf("role = %q, want primary %q", a.current.Role, primary)
	}
	if len(a.current.Workspaces) != 1 || filepath.Clean(a.current.Workspaces[0]) != filepath.Clean(ws) {
		t.Errorf("workspaces = %#v, want [%q]", a.current.Workspaces, ws)
	}
	msgs, err := store.GetMessages(a.current.ID)
	if err != nil || len(msgs) != 3 {
		t.Fatalf("messages = %+v, %v", msgs, err)
	}
	if msgs[0].Content != "pi hello" || len(msgs[1].ToolCalls) != 1 || msgs[1].ToolCalls[0].Function.Arguments != `{"command":"echo 1"}` ||
		msgs[2].Role != "tool" || msgs[2].ToolCallID != "call_pi" || msgs[2].Content != "1" {
		t.Errorf("imported messages = %+v", msgs)
	}
	if a.current.CreatedAt != "2026-12-23T21:54:08.12Z" {
		t.Errorf("created = %q", a.current.CreatedAt)
	}

	// Каталог Pi-сессий: несколько файлов → импорт всех, без переключения.
	dir := t.TempDir()
	writePiFixture(t, filepath.Join(dir, "cwd-a", "one.jsonl"), ws, "Dir One",
		`{"type":"message","id":"u1","parentId":null,"message":{"role":"user","content":"one"}}`)
	writePiFixture(t, filepath.Join(dir, "cwd-b", "two.jsonl"), ws, "Dir Two",
		`{"type":"message","id":"u1","parentId":null,"message":{"role":"user","content":"two"}}`)
	prevID := a.current.ID
	a.runCommand(Command{Name: "sessions", Arg: "import " + dir})
	kind, text = lastBlockText(a)
	if kind != blockPlain || !strings.Contains(text, "Imported 2 sessions") || !strings.Contains(text, "Dir One") || !strings.Contains(text, "Dir Two") {
		t.Fatalf("Pi dir import block = %v %q", kind, text)
	}
	if a.current == nil || a.current.ID != prevID {
		t.Errorf("multi import switched session: %+v", a.current)
	}
	if sessions, _ := store.ListSessions(); len(sessions) != 3 {
		t.Errorf("sessions = %d, want 3", len(sessions))
	}
}

func TestSessionsImportOpenCodeV2(t *testing.T) {
	a, _ := newSessionFSApp(t, true)
	store := a.rt.Storage
	cwd := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "opencode.db")
	createTUIOCv2(t, dbPath, cwd)
	before, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	a.runCommand(Command{Name: "sessions", Arg: "import " + dbPath})
	kind, text := lastBlockText(a)
	if kind != blockPlain || !strings.Contains(text, "Imported session: OC TUI Session (") {
		t.Fatalf("OpenCode import block = %v %q", kind, text)
	}
	if a.current == nil || a.current.Title != "OC TUI Session" || a.current.Role != "build" {
		t.Fatalf("a.current = %+v", a.current)
	}
	if len(a.current.Workspaces) != 1 || filepath.Clean(a.current.Workspaces[0]) != filepath.Clean(cwd) {
		t.Errorf("workspaces = %#v", a.current.Workspaces)
	}
	msgs, err := store.GetMessages(a.current.ID)
	if err != nil || len(msgs) != 3 {
		t.Fatalf("messages = %+v, %v", msgs, err)
	}
	if msgs[0].Role != "user" || msgs[0].Content != "oc question" ||
		msgs[1].Role != "assistant" || msgs[1].Content != "oc answer" || len(msgs[1].ToolCalls) != 1 ||
		msgs[1].ToolCalls[0].ID != "call_oc" || msgs[1].ToolCalls[0].Function.Name != "bash" || msgs[1].ToolCalls[0].Function.Arguments != `{"cmd":"dir"}` ||
		msgs[2].Role != "tool" || msgs[2].ToolCallID != "call_oc" || msgs[2].Content != "files" {
		t.Errorf("messages = %+v", msgs)
	}
	for _, m := range msgs {
		if strings.Contains(m.Content, "child skipped") || strings.Contains(m.Content, "hidden") {
			t.Errorf("filtered content imported: %+v", m)
		}
	}
	if after, _ := os.ReadFile(dbPath); string(after) != string(before) {
		t.Errorf("OpenCode DB modified by import")
	}
	// Всего сессий: только импортированная; дочерняя не импортирована.
	sessions, _ := store.ListSessions()
	if len(sessions) != 1 {
		t.Errorf("sessions = %d, want 1: %+v", len(sessions), sessions)
	}
	for _, s := range sessions {
		if strings.Contains(s.Title, "Child") {
			t.Errorf("child session imported: %+v", s)
		}
	}

	// Незнакомая БД → ошибка без создания сессии.
	badPath := filepath.Join(t.TempDir(), "other.db")
	db, err := sql.Open("sqlite", filepath.ToSlash(badPath))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE foo (x TEXT)`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	prevID := a.current.ID
	a.runCommand(Command{Name: "sessions", Arg: "import " + badPath})
	kind, text = lastBlockText(a)
	if kind != blockError || !strings.Contains(text, "unsupported OpenCode") {
		t.Errorf("unsupported DB block = %v %q", kind, text)
	}
	if a.current == nil || a.current.ID != prevID {
		t.Errorf("unsupported DB switched session: %+v", a.current)
	}

	// Битый Pi → ошибка.
	broken := filepath.Join(t.TempDir(), "broken.jsonl")
	if err := os.WriteFile(broken, []byte(`{"type":"session","version":3}`+"\n"+`{bad json`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.runCommand(Command{Name: "sessions", Arg: "import " + broken})
	kind, text = lastBlockText(a)
	if kind != blockError || !strings.Contains(text, "invalid Pi session line") {
		t.Errorf("broken Pi block = %v %q", kind, text)
	}
	if sessions, _ := store.ListSessions(); len(sessions) != 1 {
		t.Errorf("error imports created sessions: %d", len(sessions))
	}
}

func TestLineModeImportPiSession(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	for _, k := range menuEnvKeys {
		t.Setenv(k, env[k])
	}
	writePiFixture(t, filepath.Join(ws, "line-pi.jsonl"), ws, "Line Pi",
		`{"type":"message","id":"u1","parentId":null,"message":{"role":"user","content":"line pi q"}}`,
		`{"type":"message","id":"a1","parentId":"u1","message":{"role":"assistant","content":[{"type":"text","text":"line pi a"}]}}`,
	)
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader("/sessions import line-pi.jsonl\n/sessions\n/quit\n"), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, errOut=%s", code, errOut.String())
	}
	text := out.String()
	for _, want := range []string{"Imported session: Line Pi (", "Sessions (2):"} {
		if !strings.Contains(text, want) {
			t.Errorf("line output missing %q:\n%s", want, text)
		}
	}
	sessions, _ := storage.New(dataDir).ListSessions()
	if len(sessions) != 2 {
		t.Errorf("sessions = %d, want 2", len(sessions))
	}
}
