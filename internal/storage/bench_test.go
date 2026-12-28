package storage

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"ares/internal/llm"
)

// seedBenchSession создаёт сессию с n валидными envelope-сообщениями (одна запись в .jsonl
// в обход поэлементного lockDataDirWrite) и метой с LeafID последней записи.
func seedBenchSession(b *testing.B, st *Store, n int) string {
	b.Helper()
	sess, err := st.CreateSession("bench", "orchestrator", "")
	if err != nil {
		b.Fatalf("CreateSession: %v", err)
	}
	var buf strings.Builder
	lastID := ""
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("e%016d", i)
		parent := ""
		if i > 0 {
			parent = fmt.Sprintf("e%016d", i-1)
		}
		line, err := encodeEntry(Entry{
			ID:        id,
			ParentID:  parent,
			Kind:      "message",
			Timestamp: "2026-01-01T00:00:00Z",
			Message:   llm.Message{Role: "user", Content: "seed benchmark message content"},
		})
		if err != nil {
			b.Fatalf("encodeEntry: %v", err)
		}
		buf.Write(line)
		buf.WriteByte('\n')
		lastID = id
	}
	f, err := os.OpenFile(st.messagesFile(sess.ID), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		b.Fatalf("OpenFile jsonl: %v", err)
	}
	if _, err := f.WriteString(buf.String()); err != nil {
		_ = f.Close()
		b.Fatalf("Write jsonl: %v", err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		b.Fatalf("Sync jsonl: %v", err)
	}
	if err := f.Close(); err != nil {
		b.Fatalf("Close jsonl: %v", err)
	}
	sess.LeafID = lastID
	if err := st.writeSessionLocked(sess); err != nil {
		b.Fatalf("writeSessionLocked: %v", err)
	}
	return sess.ID
}

// BenchmarkAddMessageScaling — масштабирование горячего AddMessage по размеру сессии
// (N предзаполненных сообщений). Бенчмарки не входят в обычный `go test ./...`.
func BenchmarkAddMessageScaling(b *testing.B) {
	msg := llm.Message{Role: "user", Content: "hello benchmark message content"}
	for _, n := range []int{1000, 10000, 30000} {
		b.Run(fmt.Sprintf("N=%d", n), func(b *testing.B) {
			dir := b.TempDir()
			st := New(dir)
			sessID := seedBenchSession(b, st, n)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := st.AddMessage(sessID, msg); err != nil {
					b.Fatalf("AddMessage: %v", err)
				}
			}
		})
	}
}
