package storage

import (
	"testing"

	"ares/internal/llm"
)

// TestSwitchSessionRoleAtomic: смена роли одной операцией Store пишет reset-маркер
// model_change, обновляет Role/LeafID/UpdatedAt и сохраняет историю сообщений;
// повторная та же роль — no-op.
func TestSwitchSessionRoleAtomic(t *testing.T) {
	store := New(t.TempDir())
	s, err := store.CreateSession("work", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AddMessage(s.ID, llm.Message{Role: "user", Content: "hello"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddModelChange(s.ID, "openai", "old-model", "https://old.example/v1"); err != nil {
		t.Fatal(err)
	}
	if err := store.SwitchSessionRole(s.ID, "orchestrator"); err != nil {
		t.Fatalf("SwitchSessionRole: %v", err)
	}
	sess, err := store.GetSession(s.ID)
	if err != nil || sess == nil {
		t.Fatalf("GetSession: %+v, %v", sess, err)
	}
	if sess.Role != "orchestrator" {
		t.Errorf("Role = %q, want orchestrator", sess.Role)
	}
	entries, err := store.GetEntries(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	last := entries[len(entries)-1]
	if last.Kind != "model_change" || !last.Reset {
		t.Errorf("last entry = %+v, want model_change reset marker", last)
	}
	if sess.LeafID != last.ID {
		t.Errorf("LeafID = %q, want reset marker %q (single meta write)", sess.LeafID, last.ID)
	}
	st, err := store.ActiveSessionSettings(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if st != (SessionSettings{}) {
		t.Errorf("ActiveSessionSettings after reset = %+v, want zero", st)
	}
	msgs, err := store.GetMessages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 || msgs[0].Content != "hello" {
		t.Errorf("messages after role switch = %+v, want history preserved", msgs)
	}
	// Та же роль — без новой записи.
	before := len(entries)
	if err := store.SwitchSessionRole(s.ID, "orchestrator"); err != nil {
		t.Fatalf("SwitchSessionRole same: %v", err)
	}
	after, _ := store.GetEntries(s.ID)
	if len(after) != before {
		t.Errorf("same-role switch wrote entries: %d -> %d", before, len(after))
	}
	// Пустая роль и отсутствующая сессия — ошибки.
	if err := store.SwitchSessionRole(s.ID, "   "); err == nil {
		t.Error("empty role must fail")
	}
	if err := store.SwitchSessionRole("missing", "orchestrator"); err == nil {
		t.Error("missing session must fail")
	}
}
