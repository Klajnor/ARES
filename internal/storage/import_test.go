package storage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"ares/internal/llm"
)

type exportHeader struct {
	Type       string   `json:"type"`
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Role       string   `json:"role"`
	Project    string   `json:"project"`
	Workspaces []string `json:"workspaces"`
	CreatedAt  string   `json:"created_at"`
}

func exportHeaderLine(t *testing.T, h exportHeader) string {
	t.Helper()
	data, err := json.Marshal(h)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func messageLine(t *testing.T, m llm.Message) string {
	t.Helper()
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func writeImportFile(t *testing.T, lines ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "export.jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestImportSessionFromJSONL(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	projDir := t.TempDir()
	if _, err := store.AddProject(Project{Name: "proj", Paths: []string{projDir}}); err != nil {
		t.Fatal(err)
	}
	existingWS := t.TempDir()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	msgs := []llm.Message{
		{Role: "user", Content: "привет", CreatedAt: "2026-01-01T00:00:00Z"},
		{Role: "assistant", Content: "зову", ToolCalls: []llm.ToolCall{{ID: "c1", Type: "function", Function: llm.FunctionCall{Name: "self_list", Arguments: `{"path":"."}`}}}},
		{Role: "tool", ToolCallID: "c1", Name: "self_list", Content: "файл"},
	}
	lines := []string{exportHeaderLine(t, exportHeader{
		Type:       "session",
		ID:         "imported1",
		Title:      "  Импорт  ",
		Role:       " worker ",
		Project:    "proj",
		Workspaces: []string{existingWS, existingWS + string(os.PathSeparator), "  ", "rel/sub"},
		CreatedAt:  "2026-01-02T03:04:05.000000000Z",
	})}
	for _, m := range msgs {
		lines = append(lines, messageLine(t, m))
	}
	s, err := store.ImportSessionFromJSONL(writeImportFile(t, lines...))
	if err != nil {
		t.Fatal(err)
	}
	if s.ID != "imported1" || s.Title != "Импорт" || s.Role != "worker" || s.Project != "proj" {
		t.Fatalf("session = %+v", s)
	}
	if s.CreatedAt != "2026-01-02T03:04:05.000000000Z" || s.UpdatedAt == "" {
		t.Fatalf("timestamps = %q/%q", s.CreatedAt, s.UpdatedAt)
	}
	wantWS := []string{existingWS, filepath.Join(cwd, "rel", "sub")}
	if !reflect.DeepEqual(s.Workspaces, wantWS) {
		t.Fatalf("workspaces = %#v, want %#v", s.Workspaces, wantWS)
	}
	if s.LeafID == "" || s.LeafCleared || s.Labels != nil {
		t.Fatalf("session leaf/labels = %+v", s)
	}

	got, err := store.GetMessages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, msgs) {
		t.Fatalf("messages = %#v, want %#v", got, msgs)
	}

	entries, err := store.GetEntries(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != len(msgs) {
		t.Fatalf("entries = %d, want %d", len(entries), len(msgs))
	}
	for i, e := range entries {
		if e.Kind != "message" || e.ID == "" || e.Timestamp == "" {
			t.Fatalf("entry %d = %+v", i, e)
		}
		wantParent := ""
		if i > 0 {
			wantParent = entries[i-1].ID
		}
		if e.ParentID != wantParent {
			t.Fatalf("entry %d parent = %q, want %q", i, e.ParentID, wantParent)
		}
	}
	if s.LeafID != entries[len(entries)-1].ID {
		t.Fatalf("LeafID = %q, want %q", s.LeafID, entries[len(entries)-1].ID)
	}
	stored, err := store.GetSession(s.ID)
	if err != nil || stored == nil || stored.LeafID != s.LeafID {
		t.Fatalf("stored session = %+v, %v", stored, err)
	}

	list, err := store.ListSessions()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range list {
		if item.ID == s.ID {
			found = true
		}
	}
	if !found {
		t.Fatalf("imported session missing from ListSessions: %+v", list)
	}
}

func TestImportSessionFromJSONLMetaRules(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	if err := store.writeSessionLocked(Session{ID: "taken", Title: "old", Role: "worker", CreatedAt: "x", UpdatedAt: "x"}); err != nil {
		t.Fatal(err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	longTitle := strings.Repeat("я", 210)
	path := writeImportFile(t, exportHeaderLine(t, exportHeader{
		Type:       "session",
		ID:         "taken",
		Title:      longTitle,
		Project:    "nope",
		Workspaces: []string{"rel/dir", "rel/dir", "  "},
	}))
	s, err := store.ImportSessionFromJSONL(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.ID == "taken" || len(s.ID) != 32 {
		t.Fatalf("id = %q", s.ID)
	}
	if utf8.RuneCountInString(s.Title) != 200 {
		t.Fatalf("title runes = %d", utf8.RuneCountInString(s.Title))
	}
	if s.Role != "orchestrator" || s.Project != "" {
		t.Fatalf("role/project = %q/%q", s.Role, s.Project)
	}
	wantWS := filepath.Join(cwd, "rel", "dir")
	if len(s.Workspaces) != 1 || s.Workspaces[0] != wantWS {
		t.Fatalf("workspaces = %#v, want [%q]", s.Workspaces, wantWS)
	}
	if s.CreatedAt == "" || s.CreatedAt != s.UpdatedAt {
		t.Fatalf("timestamps = %q/%q", s.CreatedAt, s.UpdatedAt)
	}

	path2 := writeImportFile(t, exportHeaderLine(t, exportHeader{Type: "session", ID: "../evil"}))
	s2, err := store.ImportSessionFromJSONL(path2)
	if err != nil {
		t.Fatal(err)
	}
	if s2.Title != "Новая сессия" || s2.Role != "orchestrator" || len(s2.ID) != 32 {
		t.Fatalf("session2 = %+v", s2)
	}
	if s2.Workspaces != nil || s2.Project != "" {
		t.Fatalf("session2 links = %+v", s2)
	}

	orphanFile := store.messagesFile("orphan")
	if err := os.MkdirAll(store.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(orphanFile, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	path3 := writeImportFile(t, exportHeaderLine(t, exportHeader{Type: "session", ID: "orphan", Title: "Сирота"}))
	s3, err := store.ImportSessionFromJSONL(path3)
	if err != nil {
		t.Fatal(err)
	}
	if s3.ID == "orphan" || len(s3.ID) != 32 {
		t.Fatalf("orphan id = %q", s3.ID)
	}
	orphanData, err := os.ReadFile(orphanFile)
	if err != nil || string(orphanData) != "keep" {
		t.Fatalf("orphan jsonl = %q, %v", orphanData, err)
	}
}

func TestImportSessionFromJSONLZeroMessagesAndBrokenLine(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	empty := writeImportFile(t, exportHeaderLine(t, exportHeader{Type: "session", Title: "Пусто"}), "   ")
	s, err := store.ImportSessionFromJSONL(empty)
	if err != nil {
		t.Fatal(err)
	}
	if s.LeafID != "" || s.LeafCleared || s.Labels != nil {
		t.Fatalf("session = %+v", s)
	}
	msgs, err := store.GetMessages(s.ID)
	if err != nil || len(msgs) != 0 {
		t.Fatalf("messages = %+v, %v", msgs, err)
	}
	entries, err := store.GetEntries(s.ID)
	if err != nil || len(entries) != 0 {
		t.Fatalf("entries = %+v, %v", entries, err)
	}

	msg1 := messageLine(t, llm.Message{Role: "user", Content: "раз"})
	msg2 := messageLine(t, llm.Message{Role: "assistant", Content: "два"})
	broken := writeImportFile(t, exportHeaderLine(t, exportHeader{Type: "session", Title: "С битой"}), msg1, "{not json", "null", "{}", msg2)
	s2, err := store.ImportSessionFromJSONL(broken)
	if err != nil {
		t.Fatal(err)
	}
	msgs, err = store.GetMessages(s2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 || msgs[0].Content != "раз" || msgs[1].Content != "два" {
		t.Fatalf("messages = %+v", msgs)
	}
	entries, err = store.GetEntries(s2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[0].Kind != "message" || entries[1].Kind != "message" {
		t.Fatalf("entries = %+v", entries)
	}
	if entries[0].ParentID != "" || entries[1].ParentID != entries[0].ID || s2.LeafID != entries[1].ID {
		t.Fatalf("chain = %+v, leaf = %q", entries, s2.LeafID)
	}
}

func TestImportSessionFromJSONLErrorsAndReimport(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	if _, err := store.ImportSessionFromJSONL(filepath.Join(t.TempDir(), "missing.jsonl")); err == nil {
		t.Fatal("expected error for missing file")
	}
	badCases := map[string]string{
		"empty":        "",
		"invalid":      "not json\n",
		"bare message": "{\"role\":\"user\",\"content\":\"x\"}\n",
		"wrong type":   "{\"type\":\"message\",\"role\":\"user\",\"content\":\"x\"}\n",
		"null":         "null\n",
		"array":        "[]\n",
	}
	for name, content := range badCases {
		path := filepath.Join(t.TempDir(), "bad.jsonl")
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := store.ImportSessionFromJSONL(path); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
	list, err := store.ListSessions()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("sessions after errors = %+v", list)
	}

	path := writeImportFile(t, exportHeaderLine(t, exportHeader{Type: "session", ID: "same", Title: "Импорт"}), messageLine(t, llm.Message{Role: "user", Content: "hi"}))
	first, err := store.ImportSessionFromJSONL(path)
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.ImportSessionFromJSONL(path)
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != "same" {
		t.Fatalf("first id = %q", first.ID)
	}
	if second.ID == "same" || len(second.ID) != 32 {
		t.Fatalf("second id = %q", second.ID)
	}
	list, err = store.ListSessions()
	if err != nil || len(list) != 2 {
		t.Fatalf("sessions = %+v, %v", list, err)
	}
	got, err := store.GetSession(first.ID)
	if err != nil || got == nil || got.Title != "Импорт" {
		t.Fatalf("first session = %+v, %v", got, err)
	}
	for _, id := range []string{first.ID, second.ID} {
		msgs, err := store.GetMessages(id)
		if err != nil || len(msgs) != 1 || msgs[0].Content != "hi" {
			t.Fatalf("messages(%s) = %+v, %v", id, msgs, err)
		}
	}
}
