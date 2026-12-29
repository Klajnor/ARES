package storage

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/llm"
)

// withFailingSessionWrite подменяет writeSessionFile на функцию, возвращающую err,
// и восстанавливает исходное значение через t.Cleanup.
func withFailingSessionWrite(t *testing.T, err error) {
	t.Helper()
	orig := writeSessionFile
	writeSessionFile = func(string, []byte, os.FileMode) error { return err }
	t.Cleanup(func() { writeSessionFile = orig })
}

// TestAddMessageMetaFailureRollsBackAppend: ошибка записи меты после успешного append
// откатывает .jsonl до прежнего размера (байт-в-байт) и не оставляет осиротевшую запись;
// следующее успешное сообщение продолжает ветку от прежнего листа.
func TestAddMessageMetaFailureRollsBackAppend(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	sess, err := store.CreateSession("Откат", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	sid := sess.ID
	if err := store.AddMessage(sid, llm.Message{Role: "user", Content: "m1"}); err != nil {
		t.Fatal(err)
	}
	msgFile := store.messagesFile(sid)
	beforeBytes, err := os.ReadFile(msgFile)
	if err != nil {
		t.Fatal(err)
	}
	before, err := store.GetSession(sid)
	if err != nil || before == nil {
		t.Fatalf("GetSession: %v", err)
	}
	leafBefore := before.LeafID
	updatedBefore := before.UpdatedAt
	if leafBefore == "" {
		t.Fatal("leaf_id пуст после первого сообщения")
	}

	orig := writeSessionFile
	withFailingSessionWrite(t, errors.New("meta write boom"))
	if err := store.AddMessage(sid, llm.Message{Role: "user", Content: "m2"}); err == nil {
		t.Fatal("AddMessage: ожидалась ошибка записи меты")
	} else if !strings.Contains(err.Error(), "meta write boom") {
		t.Fatalf("AddMessage: ошибка = %v, want meta write boom", err)
	}
	writeSessionFile = orig

	afterBytes, err := os.ReadFile(msgFile)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(afterBytes, beforeBytes) {
		t.Fatalf(".jsonl изменился после отката:\nбыло:  %q\nстало: %q", beforeBytes, afterBytes)
	}
	after, err := store.GetSession(sid)
	if err != nil || after == nil {
		t.Fatalf("GetSession: %v", err)
	}
	if after.LeafID != leafBefore {
		t.Fatalf("leaf_id = %q, want %q", after.LeafID, leafBefore)
	}
	if after.UpdatedAt != updatedBefore {
		t.Fatalf("updated_at = %q, want %q", after.UpdatedAt, updatedBefore)
	}
	msgs, err := store.GetMessages(sid)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 || msgs[0].Content != "m1" {
		t.Fatalf("GetMessages = %+v, want [m1]", msgs)
	}

	if err := store.AddMessage(sid, llm.Message{Role: "user", Content: "m3"}); err != nil {
		t.Fatal(err)
	}
	msgs, err = store.GetMessages(sid)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 || msgs[0].Content != "m1" || msgs[1].Content != "m3" {
		t.Fatalf("GetMessages = %+v, want [m1 m3]", msgs)
	}
	finalBytes, err := os.ReadFile(msgFile)
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(strings.TrimSpace(string(finalBytes)), "\n"); len(lines) != 2 {
		t.Fatalf("строк в .jsonl = %d, want 2", len(lines))
	}
}

// TestLeafEntryMetaFailureRollsBackForOtherOps: все leaf-мутаторы при ошибке записи меты
// откатывают .jsonl и не меняют мету (включая Role/Title); после восстановления проходят.
func TestLeafEntryMetaFailureRollsBackForOtherOps(t *testing.T) {
	type opCase struct {
		name  string
		run   func(store *Store, sid string) error
		check func(t *testing.T, sess *Session)
	}
	cases := []opCase{
		{
			name: "AddModelChange",
			run: func(store *Store, sid string) error {
				_, err := store.AddModelChange(sid, "openai", "gpt-test", "https://example.test/v1")
				return err
			},
		},
		{
			name: "AddThinkingLevelChange",
			run: func(store *Store, sid string) error {
				_, err := store.AddThinkingLevelChange(sid, "high")
				return err
			},
		},
		{
			name: "AddSessionInfo",
			run: func(store *Store, sid string) error {
				_, err := store.AddSessionInfo(sid, "Новое имя")
				return err
			},
			check: func(t *testing.T, sess *Session) {
				if sess.Title == "Новое имя" {
					t.Fatalf("Title изменился при ошибке меты: %q", sess.Title)
				}
				if sess.Title != "Откат" {
					t.Fatalf("Title = %q, want Откат", sess.Title)
				}
			},
		},
		{
			name: "AddBranchSummary",
			run: func(store *Store, sid string) error {
				_, err := store.AddBranchSummary(sid, "сводка ветки", "")
				return err
			},
		},
		{
			name: "SwitchSessionRole",
			run: func(store *Store, sid string) error {
				return store.SwitchSessionRole(sid, "worker")
			},
			check: func(t *testing.T, sess *Session) {
				if sess.Role == "worker" {
					t.Fatalf("Role изменился при ошибке меты: %q", sess.Role)
				}
				if sess.Role != "orchestrator" {
					t.Fatalf("Role = %q, want orchestrator", sess.Role)
				}
			},
		},
		{
			name: "AddCompaction",
			run: func(store *Store, sid string) error {
				_, err := store.AddCompaction(sid, "сжатие", "", 10)
				return err
			},
		},
		{
			name: "ResetSessionModelOverrides",
			run: func(store *Store, sid string) error {
				return store.ResetSessionModelOverrides(sid)
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := New(filepath.Join(t.TempDir(), "data"))
			sess, err := store.CreateSession("Откат", "orchestrator", "")
			if err != nil {
				t.Fatal(err)
			}
			sid := sess.ID
			if err := store.AddMessage(sid, llm.Message{Role: "user", Content: "m1"}); err != nil {
				t.Fatal(err)
			}
			msgFile := store.messagesFile(sid)
			beforeBytes, err := os.ReadFile(msgFile)
			if err != nil {
				t.Fatal(err)
			}
			before, err := store.GetSession(sid)
			if err != nil || before == nil {
				t.Fatalf("GetSession: %v", err)
			}
			entriesBefore, err := store.GetEntries(sid)
			if err != nil {
				t.Fatal(err)
			}

			orig := writeSessionFile
			withFailingSessionWrite(t, errors.New("meta write boom"))
			if err := tc.run(store, sid); err == nil {
				t.Fatal("ожидалась ошибка записи меты")
			}
			writeSessionFile = orig

			afterBytes, err := os.ReadFile(msgFile)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(afterBytes, beforeBytes) {
				t.Fatalf(".jsonl изменился после отката:\nбыло:  %q\nстало: %q", beforeBytes, afterBytes)
			}
			after, err := store.GetSession(sid)
			if err != nil || after == nil {
				t.Fatalf("GetSession: %v", err)
			}
			if after.LeafID != before.LeafID {
				t.Fatalf("leaf_id = %q, want %q", after.LeafID, before.LeafID)
			}
			if after.UpdatedAt != before.UpdatedAt {
				t.Fatalf("updated_at = %q, want %q", after.UpdatedAt, before.UpdatedAt)
			}
			if tc.check != nil {
				tc.check(t, after)
			}

			if err := tc.run(store, sid); err != nil {
				t.Fatalf("повторный вызов после восстановления: %v", err)
			}
			entriesAfter, err := store.GetEntries(sid)
			if err != nil {
				t.Fatal(err)
			}
			if len(entriesAfter) != len(entriesBefore)+1 {
				t.Fatalf("entries = %d, want %d", len(entriesAfter), len(entriesBefore)+1)
			}
			finalSess, err := store.GetSession(sid)
			if err != nil || finalSess == nil {
				t.Fatalf("GetSession: %v", err)
			}
			if finalSess.LeafID != entriesAfter[len(entriesAfter)-1].ID {
				t.Fatalf("leaf_id = %q, want %q", finalSess.LeafID, entriesAfter[len(entriesAfter)-1].ID)
			}
		})
	}
}

// TestAppendMetaAndRollbackErrorsBothReported: если не удалась и запись меты, и откат .jsonl,
// возвращаются обе ошибки (errors.Is(metaErr) сохраняется, текст содержит обе причины).
func TestAppendMetaAndRollbackErrorsBothReported(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	sess, err := store.CreateSession("Ошибки", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	sid := sess.ID
	if err := store.AddMessage(sid, llm.Message{Role: "user", Content: "m1"}); err != nil {
		t.Fatal(err)
	}

	metaErr := errors.New("meta write boom")
	origWrite := writeSessionFile
	writeSessionFile = func(string, []byte, os.FileMode) error { return metaErr }
	t.Cleanup(func() { writeSessionFile = origWrite })
	origTrunc := truncateSessionLog
	truncateSessionLog = func(string, int64) error { return errors.New("truncate boom") }
	t.Cleanup(func() { truncateSessionLog = origTrunc })

	err = store.AddMessage(sid, llm.Message{Role: "user", Content: "m2"})
	if err == nil {
		t.Fatal("ожидалась ошибка")
	}
	if !errors.Is(err, metaErr) {
		t.Fatalf("errors.Is(err, metaErr) = false: %v", err)
	}
	if !strings.Contains(err.Error(), "meta write boom") || !strings.Contains(err.Error(), "truncate boom") {
		t.Fatalf("ошибка не содержит обе причины: %v", err)
	}
	// Усечение не удалось — осиротевшая запись m2 остаётся в .jsonl (задокументировано:
	// вызывающий получает ошибку с обеими причинами). Восстановление seam'ов:
	writeSessionFile = origWrite
	truncateSessionLog = origTrunc
	if err := store.AddMessage(sid, llm.Message{Role: "user", Content: "m3"}); err != nil {
		t.Fatalf("AddMessage после восстановления: %v", err)
	}
	msgs, err := store.GetMessages(sid)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 || msgs[0].Content != "m1" || msgs[1].Content != "m3" {
		t.Fatalf("GetMessages = %+v, want [m1 m3] (m2 — сирота-сиблинг)", msgs)
	}
}
