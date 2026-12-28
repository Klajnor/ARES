package storage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/llm"
)

// TestFastAppendLegacyPrefixedEnvelopeFallsBack: envelope-записи с id "legacy-*" при
// LeafID="" считаются legacyOnlyEntries, поэтому быстрый путь обязан уйти в точный
// fallback и ParentID новой записи == последнему legacy-* ID (как у currentLeafID).
func TestFastAppendLegacyPrefixedEnvelopeFallsBack(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	sess, err := store.CreateSession("legacy-envelope", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	var buf strings.Builder
	for i, id := range []string{"legacy-1", "legacy-2"} {
		parent := ""
		if i > 0 {
			parent = "legacy-1"
		}
		line, err := encodeEntry(Entry{
			ID:        id,
			ParentID:  parent,
			Kind:      "message",
			Timestamp: "2026-01-01T00:00:00Z",
			Message:   llm.Message{Role: "user", Content: "legacy envelope " + id},
		})
		if err != nil {
			t.Fatal(err)
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}
	if err := os.WriteFile(store.messagesFile(sess.ID), []byte(buf.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	sess.LeafID = ""
	sess.LeafCleared = false
	if err := store.UpdateSession(sess); err != nil {
		t.Fatal(err)
	}
	// Эталон полного пути: currentLeafID видит только legacy--ID → последний ID.
	ref := referenceParent(t, store, sess.ID)
	if ref != "legacy-2" {
		t.Fatalf("reference currentLeafID = %q, want legacy-2", ref)
	}
	if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: "after"}); err != nil {
		t.Fatalf("AddMessage: %v", err)
	}
	last := lastEntry(t, store, sess.ID)
	if last.Kind != "message" || last.Message.Content != "after" {
		t.Fatalf("last entry = %+v", last)
	}
	if last.ParentID != "legacy-2" {
		t.Errorf("ParentID = %q, want legacy-2 (exact currentLeafID fallback)", last.ParentID)
	}
}
