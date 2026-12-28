package storage

import (
	"path/filepath"
	"testing"

	"ares/internal/llm"
)

func TestImportSessionData(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	ws := t.TempDir()
	header := ImportHeader{
		Title:      "  External Session  ",
		Role:       " build ",
		Workspaces: []string{ws, ws},
		CreatedAt:  "2026-12-23T21:54:08.12Z",
	}
	msgs := []llm.Message{
		{Role: "user", Content: "hello"},
		{Role: "   ", Content: "skipped"},
		{Role: "assistant", Content: "calling", ToolCalls: []llm.ToolCall{{ID: "c1", Type: "function", Function: llm.FunctionCall{Name: "bash", Arguments: `{"cmd":"ls"}`}}}},
		{Role: "tool", ToolCallID: "c1", Name: "bash", Content: "file"},
	}
	s, err := store.ImportSessionData(header, msgs)
	if err != nil {
		t.Fatalf("ImportSessionData: %v", err)
	}
	if s.Title != "External Session" || s.Role != "build" || s.CreatedAt != "2026-12-23T21:54:08.12Z" {
		t.Fatalf("session = %+v", s)
	}
	if len(s.Workspaces) != 1 || s.Workspaces[0] != ws {
		t.Fatalf("workspaces = %#v, want [%q]", s.Workspaces, ws)
	}
	got, err := store.GetMessages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Content != "hello" || got[1].Content != "calling" || len(got[1].ToolCalls) != 1 ||
		got[2].Role != "tool" || got[2].ToolCallID != "c1" || got[2].Content != "file" {
		t.Fatalf("messages = %+v", got)
	}
	entries, err := store.GetEntries(s.ID)
	if err != nil || len(entries) != 3 || s.LeafID != entries[2].ID {
		t.Fatalf("entries = %+v, leaf = %q, err = %v", entries, s.LeafID, err)
	}

	// Дефолты: пустые title/role/created_at и id из заголовка, если свободен.
	s2, err := store.ImportSessionData(ImportHeader{ID: "ext1"}, nil)
	if err != nil {
		t.Fatalf("ImportSessionData(defaults): %v", err)
	}
	if s2.ID != "ext1" || s2.Title != "Новая сессия" || s2.Role != "orchestrator" || s2.CreatedAt == "" || s2.CreatedAt != s2.UpdatedAt {
		t.Fatalf("defaults session = %+v", s2)
	}
	if s2.LeafID != "" {
		t.Fatalf("empty session leaf = %q", s2.LeafID)
	}
	msgs2, err := store.GetMessages(s2.ID)
	if err != nil || len(msgs2) != 0 {
		t.Fatalf("messages2 = %+v, %v", msgs2, err)
	}
}
