package storage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/llm"
)

func TestGetMessagesCorruptMetaReturnsError(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	s, err := store.CreateSession("Чат", "orchestrator", "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if err := store.AddMessage(s.ID, llm.Message{Role: "user", Content: "первое"}); err != nil {
		t.Fatalf("AddMessage: %v", err)
	}
	// Контроль: валидная сессия читается.
	msgs, err := store.GetMessages(s.ID)
	if err != nil || len(msgs) != 1 {
		t.Fatalf("valid session GetMessages = %d msgs, err %v; want 1, nil", len(msgs), err)
	}

	// Повреждённая мета: GetMessages и GetBranchEntries возвращают ошибку.
	if err := os.WriteFile(store.sessionFile(s.ID), []byte("{not-json"), 0o644); err != nil {
		t.Fatal(err)
	}
	msgs, err = store.GetMessages(s.ID)
	if err == nil {
		t.Fatalf("corrupt meta: GetMessages returned %d msgs, nil error; want error", len(msgs))
	}
	if msgs != nil {
		t.Errorf("corrupt meta: msgs = %v, want nil", msgs)
	}
	if !strings.Contains(err.Error(), "повреждённая мета") {
		t.Errorf("error = %v, want corrupted-meta text", err)
	}
	if _, err := store.GetBranchEntries(s.ID); err == nil {
		t.Error("corrupt meta: GetBranchEntries returned nil error, want error")
	}

	// Битые мета без .jsonl — тоже ошибка (согласованность с GetBranchEntries).
	s2, err := store.CreateSession("Чат2", "orchestrator", "")
	if err != nil {
		t.Fatalf("CreateSession 2: %v", err)
	}
	if err := os.WriteFile(store.sessionFile(s2.ID), []byte("{not-json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if msgs, err := store.GetMessages(s2.ID); err == nil || msgs != nil {
		t.Fatalf("corrupt meta without jsonl: GetMessages = %v, %v; want nil, error", msgs, err)
	}

	// Отсутствующая сессия — пустой список без ошибки.
	if msgs, err := store.GetMessages("missing"); err != nil || len(msgs) != 0 {
		t.Errorf("missing session: GetMessages = %d msgs, err %v; want 0, nil", len(msgs), err)
	}
}
