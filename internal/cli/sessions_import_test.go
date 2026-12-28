package cli

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"ares/internal/storage"
)

func writeCLIImportFile(t *testing.T, path, content string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeCLIPi(t *testing.T, path, cwd, title string, msgs ...string) {
	t.Helper()
	cwdJSON, _ := json.Marshal(filepath.ToSlash(cwd))
	nameJSON, _ := json.Marshal(title)
	lines := []string{
		`{"type":"session","version":3,"id":"s1","timestamp":"2026-12-23T21:54:08.120Z","cwd":` + string(cwdJSON) + `}`,
		`{"type":"session_info","id":"si","parentId":null,"name":` + string(nameJSON) + `}`,
	}
	for i, m := range msgs {
		if i == 0 {
			lines = append(lines, strings.Replace(m, `"parentId":null`, `"parentId":"si"`, 1))
		} else {
			lines = append(lines, m)
		}
	}
	writeCLIImportFile(t, path, strings.Join(lines, "\n")+"\n")
}

func TestCLISessionsImport(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dataDir := filepath.Join(t.TempDir(), "data")
	ws := t.TempDir()
	t.Chdir(root)
	t.Setenv("ARES_DATA_DIR", dataDir)
	t.Setenv("ARES_LANG", "en")
	t.Setenv("ARES_ROLES_FILE", "")
	t.Setenv("ARES_AGENTS_FILE", "")
	t.Setenv("ARES_WORKSPACE", "")
	t.Setenv("AI_API_KEY", "")
	isolateSettings(t)

	run := func(args ...string) (int, string) {
		code := 0
		out := captureStdout(t, func() { code = Run(args) })
		return code, out
	}
	store := storage.New(dataDir)

	// ARES JSONL (прежний формат) — через общий путь ImportSessionFromJSONL.
	aresPath := writeCLIImportFile(t, filepath.Join(t.TempDir(), "ares.jsonl"),
		`{"type":"session","title":"CLI Ares","role":"worker","created_at":"2026-01-02T03:04:05Z"}`+"\n"+
			`{"role":"user","content":"ares q"}`+"\n"+
			`{"role":"assistant","content":"ares a"}`+"\n")
	code, out := run("sessions", "import", aresPath)
	if code != 0 || !strings.Contains(out, "Imported session") || !strings.Contains(out, "CLI Ares") ||
		!strings.Contains(out, "[worker]") || !strings.Contains(out, "messages: 2") {
		t.Fatalf("ares import: code=%d out=%q", code, out)
	}

	// Pi JSONL: title, cwd → workspace, toolCall/toolResult, роль по умолчанию (primary).
	piPath := writeCLIImportFile(t, filepath.Join(t.TempDir(), "pi.jsonl"), "")
	cwdJSON, _ := json.Marshal(filepath.ToSlash(ws))
	titleJSON, _ := json.Marshal("CLI Pi")
	writeCLIImportFile(t, piPath, strings.Join([]string{
		`{"type":"session","version":3,"id":"s1","timestamp":"2026-12-23T21:54:08.120Z","cwd":` + string(cwdJSON) + `}`,
		`{"type":"session_info","id":"si","parentId":null,"name":` + string(titleJSON) + `}`,
		`{"type":"message","id":"u1","parentId":"si","message":{"role":"user","content":"pi q"}}`,
		`{"type":"message","id":"a1","parentId":"u1","message":{"role":"assistant","content":[{"type":"text","text":"pi a"},{"type":"toolCall","id":"call_1","name":"bash","arguments":{"cmd":"echo"}}]}}`,
		`{"type":"message","id":"t1","parentId":"a1","message":{"role":"toolResult","toolCallId":"call_1","toolName":"bash","content":[{"type":"text","text":"ok"}]}}`,
	}, "\n")+"\n")
	code, out = run("sessions", "import", piPath)
	if code != 0 || !strings.Contains(out, "CLI Pi") || !strings.Contains(out, "[orchestrator_smart]") || !strings.Contains(out, "messages: 3") {
		t.Fatalf("pi import: code=%d out=%q", code, out)
	}

	// Каталог Pi-сессий: 2 файла → 2 строки импорта.
	dir := t.TempDir()
	writeCLIPi(t, filepath.Join(dir, "a", "one.jsonl"), ws, "CLI Dir One",
		`{"type":"message","id":"u1","parentId":null,"message":{"role":"user","content":"one"}}`)
	writeCLIPi(t, filepath.Join(dir, "b", "two.jsonl"), ws, "CLI Dir Two",
		`{"type":"message","id":"u1","parentId":null,"message":{"role":"user","content":"two"}}`)
	code, out = run("sessions", "import", dir)
	if code != 0 || strings.Count(out, "Imported session") != 2 || !strings.Contains(out, "CLI Dir One") || !strings.Contains(out, "CLI Dir Two") {
		t.Fatalf("pi dir import: code=%d out=%q", code, out)
	}

	// OpenCode v2: корневая сессия с agent=plan → роль plan; дочерняя пропущена.
	dbPath := filepath.Join(t.TempDir(), "opencode.db")
	db, err := sql.Open("sqlite", filepath.ToSlash(dbPath))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`CREATE TABLE session_v2 (id TEXT PRIMARY KEY, parent_id TEXT, title TEXT, directory TEXT, agent TEXT, model TEXT, time_created INTEGER, time_updated INTEGER)`,
		`CREATE TABLE session_message (id TEXT PRIMARY KEY, session_id TEXT, type TEXT, seq INTEGER, time_created INTEGER, data TEXT)`,
		`CREATE TABLE session_part (message_id TEXT, ordinal INTEGER, session_id TEXT, type TEXT, call_id TEXT, data TEXT)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("ddl: %v", err)
		}
	}
	cwd2, _ := json.Marshal(filepath.ToSlash(ws))
	ins := []string{
		`INSERT INTO session_v2 VALUES ('ses_cli', NULL, 'CLI OC', ` + string(cwd2) + `, 'plan', '{}', 1700000000000, 1700000000000)`,
		`INSERT INTO session_v2 VALUES ('ses_child', 'ses_cli', 'CLI OC Child', '', 'worker', '{}', 1700000001000, 1700000001000)`,
		`INSERT INTO session_message VALUES ('m1', 'ses_cli', 'user', 1, 10, '{"text":"oc q"}')`,
		`INSERT INTO session_message VALUES ('m2', 'ses_cli', 'assistant', 2, 20, '{}')`,
		`INSERT INTO session_part VALUES ('m2', 0, 'ses_cli', 'text', '', '{"text":"oc a"}')`,
		`INSERT INTO session_message VALUES ('mc', 'ses_child', 'user', 1, 30, '{"text":"skip"}')`,
	}
	for _, q := range ins {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	code, out = run("sessions", "import", dbPath)
	if code != 0 || !strings.Contains(out, "CLI OC") || !strings.Contains(out, "[plan]") || !strings.Contains(out, "messages: 2") {
		t.Fatalf("opencode import: code=%d out=%q", code, out)
	}

	sessions, err := store.ListSessions()
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	// 1 ARES + 1 Pi + 2 из каталога + 1 OpenCode = 5.
	if len(sessions) != 5 {
		t.Fatalf("sessions = %d, want 5: %+v", len(sessions), sessions)
	}
	byTitle := map[string]storage.Session{}
	for _, s := range sessions {
		byTitle[s.Title] = s
	}
	piSess, ok := byTitle["CLI Pi"]
	if !ok || piSess.Role != "orchestrator_smart" || len(piSess.Workspaces) != 1 || filepath.Clean(piSess.Workspaces[0]) != filepath.Clean(ws) {
		t.Errorf("pi session = %+v", piSess)
	}
	piMsgs, err := store.GetMessages(piSess.ID)
	if err != nil || len(piMsgs) != 3 || len(piMsgs[1].ToolCalls) != 1 || piMsgs[1].ToolCalls[0].Function.Arguments != `{"cmd":"echo"}` ||
		piMsgs[2].Role != "tool" || piMsgs[2].ToolCallID != "call_1" || piMsgs[2].Content != "ok" {
		t.Errorf("pi messages = %+v, %v", piMsgs, err)
	}
	ocSess, ok := byTitle["CLI OC"]
	if !ok || ocSess.Role != "plan" || ocSess.CreatedAt != "2023-11-14T22:13:20Z" {
		t.Errorf("opencode session = %+v", ocSess)
	}
	ocMsgs, err := store.GetMessages(ocSess.ID)
	if err != nil || len(ocMsgs) != 2 || ocMsgs[0].Content != "oc q" || ocMsgs[1].Content != "oc a" {
		t.Errorf("opencode messages = %+v, %v", ocMsgs, err)
	}
	for _, s := range sessions {
		if strings.Contains(s.Title, "Child") {
			t.Errorf("child OpenCode session imported: %+v", s)
		}
	}

	// Ошибки: нет аргумента, отсутствующий файл, незнакомая БД.
	if code, _ := run("sessions", "import"); code == 0 {
		t.Error("import without path must fail")
	}
	if code, _ := run("sessions", "import", filepath.Join(t.TempDir(), "missing.jsonl")); code == 0 {
		t.Error("import missing file must fail")
	}
	badDB := filepath.Join(t.TempDir(), "bad.db")
	bdb, err := sql.Open("sqlite", filepath.ToSlash(badDB))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bdb.Exec(`CREATE TABLE foo (x TEXT)`); err != nil {
		t.Fatal(err)
	}
	_ = bdb.Close()
	if code, _ := run("sessions", "import", badDB); code == 0 {
		t.Error("import unsupported DB must fail")
	}
	if list, _ := store.ListSessions(); len(list) != 5 {
		t.Errorf("failed imports changed sessions: %d", len(list))
	}
}
