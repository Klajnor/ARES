package storage

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/llm"
)

// referenceParent — эталон ParentID следующей листовой записи старым полным путём
// (readEntriesLocked + currentLeafID), уже без учёта счётчика fullEntriesReads.
func referenceParent(t *testing.T, store *Store, sessionID string) string {
	t.Helper()
	sess, err := store.GetSession(sessionID)
	if err != nil {
		t.Fatalf("GetSession: %v", err)
	}
	entries, err := store.readEntriesLocked(sessionID)
	if err != nil {
		t.Fatalf("readEntriesLocked: %v", err)
	}
	return currentLeafID(sess, entries)
}

func lastEntry(t *testing.T, store *Store, sessionID string) Entry {
	t.Helper()
	entries, err := store.GetEntries(sessionID)
	if err != nil {
		t.Fatalf("GetEntries: %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("GetEntries: пустой список записей")
	}
	return entries[len(entries)-1]
}

// TestFastAppendZeroFullReads: горячие листовые append не читают .jsonl целиком.
func TestFastAppendZeroFullReads(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	sess, err := store.CreateSession("Быстро", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	// Предзаполнение 2000 envelope-сообщений одной записью файла (быстро и детерминированно):
	// файл ~1 МБ, LeafID меты = последняя запись.
	var buf strings.Builder
	lastID := ""
	for i := 0; i < 2000; i++ {
		id := fmt.Sprintf("seed%012d", i)
		parent := ""
		if i > 0 {
			parent = fmt.Sprintf("seed%012d", i-1)
		}
		line, err := encodeEntry(Entry{
			ID:        id,
			ParentID:  parent,
			Kind:      "message",
			Timestamp: "2026-01-01T00:00:00Z",
			Message:   llm.Message{Role: "user", Content: fmt.Sprintf("seed message %05d %s", i, strings.Repeat("x", 250))},
		})
		if err != nil {
			t.Fatalf("encodeEntry seed %d: %v", i, err)
		}
		buf.Write(line)
		buf.WriteByte('\n')
		lastID = id
	}
	if err := os.WriteFile(store.messagesFile(sess.ID), []byte(buf.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	sess.LeafID = lastID
	if err := store.UpdateSession(sess); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(store.messagesFile(sess.ID))
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() < 512*1024 {
		t.Fatalf("файл сессии слишком мал для теста: %d байт", info.Size())
	}

	before := fullEntriesReads.Load()
	for i := 0; i < 200; i++ {
		if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: fmt.Sprintf("hot message %03d", i)}); err != nil {
			t.Fatalf("hot AddMessage %d: %v", i, err)
		}
	}
	if got := fullEntriesReads.Load() - before; got != 0 {
		t.Errorf("200 AddMessage: полных readEntriesLocked = %d, want 0", got)
	}

	ops := []struct {
		label string
		fn    func() error
	}{
		{"AddModelChange", func() error {
			_, err := store.AddModelChange(sess.ID, "openai", "gpt-test", "https://example.invalid/v1")
			return err
		}},
		{"AddModelChange 2", func() error {
			_, err := store.AddModelChange(sess.ID, "anthropic", "claude-test", "")
			return err
		}},
		{"AddThinkingLevelChange", func() error {
			_, err := store.AddThinkingLevelChange(sess.ID, "high")
			return err
		}},
		{"AddThinkingLevelChange 2", func() error {
			_, err := store.AddThinkingLevelChange(sess.ID, "")
			return err
		}},
		{"ResetSessionModelOverrides", func() error {
			return store.ResetSessionModelOverrides(sess.ID)
		}},
		{"AddBranchSummary", func() error {
			_, err := store.AddBranchSummary(sess.ID, "сводка ветки", "")
			return err
		}},
		{"AddBranchSummary 2", func() error {
			_, err := store.AddBranchSummary(sess.ID, "ещё сводка", "")
			return err
		}},
		{"AddSessionInfo", func() error {
			_, err := store.AddSessionInfo(sess.ID, "Имя сессии")
			return err
		}},
	}
	for _, op := range ops {
		before = fullEntriesReads.Load()
		if err := op.fn(); err != nil {
			t.Fatalf("%s: %v", op.label, err)
		}
		if got := fullEntriesReads.Load() - before; got != 0 {
			t.Errorf("%s: полных readEntriesLocked = %d, want 0", op.label, got)
		}
	}

	// Сброс листа (LeafCleared) → новое сообщение становится корнем без чтения .jsonl.
	if _, err := store.SetSessionLeaf(sess.ID, ""); err != nil {
		t.Fatalf("SetSessionLeaf: %v", err)
	}
	before = fullEntriesReads.Load()
	if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: "root"}); err != nil {
		t.Fatalf("AddMessage после сброса листа: %v", err)
	}
	if got := fullEntriesReads.Load() - before; got != 0 {
		t.Errorf("AddMessage после сброса листа: полных readEntriesLocked = %d, want 0", got)
	}
	last := lastEntry(t, store, sess.ID)
	if last.ParentID != "" || last.Message.Content != "root" {
		t.Errorf("после сброса листа: entry = %+v, want ParentID \"\" и content root", last)
	}
	msgs, err := store.GetMessages(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 || msgs[0].Content != "root" {
		t.Errorf("GetMessages после сброса листа = %+v, want только root", msgs)
	}
}

// TestFastAppendEquivalence: на обычном диалоге и всех видах листовых append ParentID/LeafID
// и проекция истории совпадают с прежним поведением, полных чтений нет.
func TestFastAppendEquivalence(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	sess, err := store.CreateSession("Экв", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	var expected []string
	prevLeaf := ""
	runStep := func(label string, fn func() error) {
		t.Helper()
		before := fullEntriesReads.Load()
		if err := fn(); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		reads := fullEntriesReads.Load() - before
		entries, err := store.GetEntries(sess.ID)
		if err != nil {
			t.Fatalf("%s: GetEntries: %v", label, err)
		}
		last := entries[len(entries)-1]
		if last.ParentID != prevLeaf {
			t.Errorf("%s: ParentID = %q, want прежний LeafID %q", label, last.ParentID, prevLeaf)
		}
		cur, err := store.GetSession(sess.ID)
		if err != nil {
			t.Fatalf("%s: GetSession: %v", label, err)
		}
		if cur.LeafID != last.ID || cur.LeafCleared {
			t.Errorf("%s: leaf_id = %q leaf_cleared=%v, want %q false", label, cur.LeafID, cur.LeafCleared, last.ID)
		}
		if reads != 0 {
			t.Errorf("%s: полных readEntriesLocked = %d, want 0", label, reads)
		}
		prevLeaf = last.ID
	}

	for i := 0; i < 100; i++ {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		content := fmt.Sprintf("msg-%03d", i)
		expected = append(expected, content)
		runStep(fmt.Sprintf("AddMessage %d", i), func() error {
			return store.AddMessage(sess.ID, llm.Message{Role: role, Content: content})
		})
	}
	call := llm.ToolCall{ID: "call_1", Type: "function", Function: llm.FunctionCall{Name: "test_big_tool", Arguments: "{}"}}
	runStep("AddMessage assistant tool_call", func() error {
		return store.AddMessage(sess.ID, llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{call}})
	})
	expected = append(expected, "")
	runStep("AddMessage tool", func() error {
		return store.AddMessage(sess.ID, llm.Message{Role: "tool", ToolCallID: "call_1", Content: "tool-result"})
	})
	expected = append(expected, "tool-result")
	runStep("AddModelChange", func() error {
		_, err := store.AddModelChange(sess.ID, "openai", "gpt-test", "https://example.invalid/v1")
		return err
	})
	runStep("AddThinkingLevelChange", func() error {
		_, err := store.AddThinkingLevelChange(sess.ID, "high")
		return err
	})
	runStep("ResetSessionModelOverrides", func() error {
		return store.ResetSessionModelOverrides(sess.ID)
	})
	runStep("SwitchSessionRole", func() error {
		return store.SwitchSessionRole(sess.ID, "worker")
	})
	runStep("AddSessionInfo", func() error {
		_, err := store.AddSessionInfo(sess.ID, "Новое имя")
		return err
	})
	runStep("AddBranchSummary", func() error {
		_, err := store.AddBranchSummary(sess.ID, "покинутая ветка", prevLeaf)
		return err
	})
	expected = append(expected, BranchSummaryPrefix+"покинутая ветка")
	runStep("AddMessage после маркеров", func() error {
		return store.AddMessage(sess.ID, llm.Message{Role: "user", Content: "final"})
	})
	expected = append(expected, "final")

	msgs, err := store.GetMessages(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != len(expected) {
		t.Fatalf("GetMessages = %d, want %d", len(msgs), len(expected))
	}
	for i, want := range expected {
		if msgs[i].Content != want {
			t.Fatalf("msgs[%d].Content = %q, want %q", i, msgs[i].Content, want)
		}
	}
	cur, err := store.GetSession(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if cur.Role != "worker" || cur.Title != "Новое имя" {
		t.Errorf("session: role=%q title=%q, want worker/Новое имя", cur.Role, cur.Title)
	}
	if err := store.SwitchSessionRole(sess.ID, "worker"); err != nil {
		t.Errorf("SwitchSessionRole same role: %v", err)
	}
}

// TestFastAppendLeafInAndOutOfTailWindow: лист в хвостовом окне — быстрый путь; лист старше
// 256 KiB — точный fallback на полное чтение, ParentID всё равно прежний LeafID.
func TestFastAppendLeafInAndOutOfTailWindow(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	sess, err := store.CreateSession("Лист", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: fmt.Sprintf("old-%d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := store.GetEntries(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	oldLeaf := entries[1].ID
	big := strings.Repeat("data ", 4000) // ~20 KiB на сообщение
	for i := 0; i < 20; i++ {
		content := fmt.Sprintf("big-%02d %s", i, big)
		if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: content}); err != nil {
			t.Fatalf("AddMessage big %d: %v", i, err)
		}
	}
	info, err := os.Stat(store.messagesFile(sess.ID))
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() <= appendTailWindow {
		t.Fatalf("хвост %d байт должен превышать окно %d", info.Size(), appendTailWindow)
	}
	all, err := store.GetEntries(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	inWindowLeaf := all[len(all)-2].ID

	// 1) Лист внутри хвостового окна → быстрый путь без полного чтения.
	if _, err := store.SetSessionLeaf(sess.ID, inWindowLeaf); err != nil {
		t.Fatal(err)
	}
	before := fullEntriesReads.Load()
	if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: "after-window-leaf"}); err != nil {
		t.Fatal(err)
	}
	if got := fullEntriesReads.Load() - before; got != 0 {
		t.Errorf("лист в хвостовом окне: полных readEntriesLocked = %d, want 0", got)
	}
	last := lastEntry(t, store, sess.ID)
	if last.ParentID != inWindowLeaf {
		t.Errorf("ParentID = %q, want inWindowLeaf %q", last.ParentID, inWindowLeaf)
	}

	// 2) Лист вне окна (старше 256 KiB хвоста) → fallback на полное чтение, тот же ParentID.
	if _, err := store.SetSessionLeaf(sess.ID, oldLeaf); err != nil {
		t.Fatal(err)
	}
	before = fullEntriesReads.Load()
	if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: "after-old-leaf"}); err != nil {
		t.Fatal(err)
	}
	if got := fullEntriesReads.Load() - before; got != 1 {
		t.Errorf("лист вне окна: полных readEntriesLocked = %d, want 1 (fallback)", got)
	}
	last = lastEntry(t, store, sess.ID)
	if last.ParentID != oldLeaf {
		t.Errorf("ParentID = %q, want oldLeaf %q", last.ParentID, oldLeaf)
	}
	branch, err := store.GetBranchEntries(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(branch) != 3 || branch[0].ID != entries[0].ID || branch[1].ID != oldLeaf ||
		branch[2].Message.Content != "after-old-leaf" {
		t.Fatalf("ветка от старого листа = %+v, want old-0 -> oldLeaf -> after-old-leaf", branch)
	}
}

// TestFastAppendLeafIDEmptyOnEnvelopeFile: LeafID=="" и LeafCleared=false на файле с
// envelope-записями — currentLeafID возвращает "", новое сообщение становится корнем.
func TestFastAppendLeafIDEmptyOnEnvelopeFile(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	sess, err := store.CreateSession("Пустой лист", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: fmt.Sprintf("m-%d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	cur, err := store.GetSession(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	cur.LeafID = ""
	cur.LeafCleared = false
	if err := store.UpdateSession(*cur); err != nil {
		t.Fatal(err)
	}
	if want := referenceParent(t, store, sess.ID); want != "" {
		t.Fatalf("эталон currentLeafID = %q, want \"\"", want)
	}
	before := fullEntriesReads.Load()
	if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: "new-root"}); err != nil {
		t.Fatal(err)
	}
	if got := fullEntriesReads.Load() - before; got != 0 {
		t.Errorf("полных readEntriesLocked = %d, want 0", got)
	}
	last := lastEntry(t, store, sess.ID)
	if last.ParentID != "" || last.Message.Content != "new-root" {
		t.Errorf("entry = %+v, want ParentID \"\" и new-root", last)
	}
	msgs, err := store.GetMessages(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 || msgs[0].Content != "new-root" {
		t.Errorf("GetMessages = %+v, want только new-root", msgs)
	}
}

// TestFastAppendLegacyFallback: legacy-сессия (голые строки llm.Message без type, LeafID "")
// первый append идёт точным fallback'ом к legacy-<N>, второй — уже быстрым путём.
func TestFastAppendLegacyFallback(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	sess, err := store.CreateSession("Legacy", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	legacy := `{"role":"user","content":"старое 1","created_at":"2026-01-01T00:00:00Z"}` + "\n" +
		`{"role":"assistant","content":"старое 2","created_at":"2026-01-01T00:00:01Z"}` + "\n"
	if err := os.WriteFile(store.messagesFile(sess.ID), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	before := fullEntriesReads.Load()
	if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: "новое 1"}); err != nil {
		t.Fatal(err)
	}
	if got := fullEntriesReads.Load() - before; got != 1 {
		t.Errorf("legacy: полных readEntriesLocked = %d, want 1 (точный fallback)", got)
	}
	first := lastEntry(t, store, sess.ID)
	if first.ParentID != "legacy-2" {
		t.Errorf("первый ParentID = %q, want legacy-2", first.ParentID)
	}
	before = fullEntriesReads.Load()
	if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: "новое 2"}); err != nil {
		t.Fatal(err)
	}
	if got := fullEntriesReads.Load() - before; got != 0 {
		t.Errorf("после первого envelope: полных readEntriesLocked = %d, want 0", got)
	}
	second := lastEntry(t, store, sess.ID)
	if second.ParentID != first.ID {
		t.Errorf("второй ParentID = %q, want %q", second.ParentID, first.ID)
	}
	msgs, err := store.GetMessages(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"старое 1", "старое 2", "новое 1", "новое 2"}
	if len(msgs) != len(want) {
		t.Fatalf("GetMessages = %+v, want %v", msgs, want)
	}
	for i := range want {
		if msgs[i].Content != want[i] {
			t.Fatalf("msgs[%d] = %q, want %q", i, msgs[i].Content, want[i])
		}
	}
}

// TestFastAppendFallbackEdgeCases: краевые/нештатные файлы дают ровно тот же ParentID, что
// эталонный currentLeafID(readEntriesLocked).
func TestFastAppendFallbackEdgeCases(t *testing.T) {
	t.Run("missing jsonl with dangling LeafID", func(t *testing.T) {
		store := New(filepath.Join(t.TempDir(), "data"))
		sess, err := store.CreateSession("Нет файла", "orchestrator", "")
		if err != nil {
			t.Fatal(err)
		}
		cur, _ := store.GetSession(sess.ID)
		cur.LeafID = "missing-leaf"
		if err := store.UpdateSession(*cur); err != nil {
			t.Fatal(err)
		}
		if want := referenceParent(t, store, sess.ID); want != "" {
			t.Fatalf("эталон = %q, want \"\"", want)
		}
		before := fullEntriesReads.Load()
		if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: "x"}); err != nil {
			t.Fatal(err)
		}
		if got := fullEntriesReads.Load() - before; got != 0 {
			t.Errorf("отсутствующий .jsonl: полных чтений = %d, want 0", got)
		}
		if last := lastEntry(t, store, sess.ID); last.ParentID != "" {
			t.Errorf("ParentID = %q, want \"\"", last.ParentID)
		}
	})
	t.Run("empty jsonl with dangling LeafID", func(t *testing.T) {
		store := New(filepath.Join(t.TempDir(), "data"))
		sess, err := store.CreateSession("Пустой файл", "orchestrator", "")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(store.messagesFile(sess.ID), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		cur, _ := store.GetSession(sess.ID)
		cur.LeafID = "missing-leaf"
		if err := store.UpdateSession(*cur); err != nil {
			t.Fatal(err)
		}
		before := fullEntriesReads.Load()
		if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: "x"}); err != nil {
			t.Fatal(err)
		}
		if got := fullEntriesReads.Load() - before; got != 0 {
			t.Errorf("пустой .jsonl: полных чтений = %d, want 0", got)
		}
		if last := lastEntry(t, store, sess.ID); last.ParentID != "" {
			t.Errorf("ParentID = %q, want \"\"", last.ParentID)
		}
	})
	t.Run("envelope file with dangling LeafID falls back to last entry", func(t *testing.T) {
		store := New(filepath.Join(t.TempDir(), "data"))
		sess, err := store.CreateSession("Битый лист", "orchestrator", "")
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 2; i++ {
			if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: fmt.Sprintf("m%d", i)}); err != nil {
				t.Fatal(err)
			}
		}
		cur, _ := store.GetSession(sess.ID)
		cur.LeafID = "no-such-entry"
		if err := store.UpdateSession(*cur); err != nil {
			t.Fatal(err)
		}
		want := referenceParent(t, store, sess.ID)
		entries, _ := store.GetEntries(sess.ID)
		if want != entries[len(entries)-1].ID {
			t.Fatalf("эталон = %q, want последняя запись %q", want, entries[len(entries)-1].ID)
		}
		before := fullEntriesReads.Load()
		if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: "x"}); err != nil {
			t.Fatal(err)
		}
		if got := fullEntriesReads.Load() - before; got != 1 {
			t.Errorf("полных readEntriesLocked = %d, want 1 (fallback)", got)
		}
		if last := lastEntry(t, store, sess.ID); last.ParentID != want {
			t.Errorf("ParentID = %q, want %q", last.ParentID, want)
		}
	})
	t.Run("unknown type line in tail falls back", func(t *testing.T) {
		store := New(filepath.Join(t.TempDir(), "data"))
		sess, err := store.CreateSession("Чужой тип", "orchestrator", "")
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 2; i++ {
			if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: fmt.Sprintf("m%d", i)}); err != nil {
				t.Fatal(err)
			}
		}
		f, err := os.OpenFile(store.messagesFile(sess.ID), os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteString(`{"type":"unknown_custom","id":"zzz"}` + "\n"); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		want := referenceParent(t, store, sess.ID)
		before := fullEntriesReads.Load()
		if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: "x"}); err != nil {
			t.Fatal(err)
		}
		if got := fullEntriesReads.Load() - before; got != 1 {
			t.Errorf("неизвестный type: полных readEntriesLocked = %d, want 1 (fallback)", got)
		}
		if last := lastEntry(t, store, sess.ID); last.ParentID != want {
			t.Errorf("ParentID = %q, want %q", last.ParentID, want)
		}
	})
	t.Run("empty id envelope falls back and keeps line-number id", func(t *testing.T) {
		store := New(filepath.Join(t.TempDir(), "data"))
		sess, err := store.CreateSession("Пустой id", "orchestrator", "")
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 2; i++ {
			if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: fmt.Sprintf("m%d", i)}); err != nil {
				t.Fatal(err)
			}
		}
		f, err := os.OpenFile(store.messagesFile(sess.ID), os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		emptyID := `{"type":"message","id":"","parent_id":"","timestamp":"","message":{"role":"user","content":"empty-id"}}` + "\n"
		if _, err := f.WriteString(emptyID); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		// Третья строка файла с пустым id получает fallback-id "entry-3".
		cur, _ := store.GetSession(sess.ID)
		cur.LeafID = "entry-3"
		if err := store.UpdateSession(*cur); err != nil {
			t.Fatal(err)
		}
		want := referenceParent(t, store, sess.ID)
		if want != "entry-3" {
			t.Fatalf("эталон = %q, want entry-3", want)
		}
		before := fullEntriesReads.Load()
		if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: "x"}); err != nil {
			t.Fatal(err)
		}
		if got := fullEntriesReads.Load() - before; got != 1 {
			t.Errorf("пустой id: полных readEntriesLocked = %d, want 1 (fallback)", got)
		}
		if last := lastEntry(t, store, sess.ID); last.ParentID != want {
			t.Errorf("ParentID = %q, want %q", last.ParentID, want)
		}
	})
	t.Run("malformed message envelope with matching id falls back", func(t *testing.T) {
		store := New(filepath.Join(t.TempDir(), "data"))
		sess, err := store.CreateSession("Битый envelope", "orchestrator", "")
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 2; i++ {
			if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: fmt.Sprintf("m%d", i)}); err != nil {
				t.Fatal(err)
			}
		}
		f, err := os.OpenFile(store.messagesFile(sess.ID), os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		// Без поля message полное чтение пропускает эту строку.
		if _, err := f.WriteString(`{"type":"message","id":"ghost"}` + "\n"); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		cur, _ := store.GetSession(sess.ID)
		cur.LeafID = "ghost"
		if err := store.UpdateSession(*cur); err != nil {
			t.Fatal(err)
		}
		want := referenceParent(t, store, sess.ID)
		entries, _ := store.GetEntries(sess.ID)
		if want != entries[1].ID {
			t.Fatalf("эталон = %q, want последнюю валидную запись %q", want, entries[1].ID)
		}
		before := fullEntriesReads.Load()
		if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: "x"}); err != nil {
			t.Fatal(err)
		}
		if got := fullEntriesReads.Load() - before; got != 1 {
			t.Errorf("битый envelope: полных readEntriesLocked = %d, want 1 (fallback)", got)
		}
		if last := lastEntry(t, store, sess.ID); last.ParentID != want {
			t.Errorf("ParentID = %q, want %q", last.ParentID, want)
		}
	})
}

// TestFastAppendHugeLastLineFallsBack: последняя запись больше хвостового окна 256 KiB —
// в окне нет ни одной полной строки, поэтому обязателен точный fallback (а не трактовка
// «пустой хвост = пустой файл → ParentID ""»).
func TestFastAppendHugeLastLineFallsBack(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	sess, err := store.CreateSession("Гигант", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: "old-1"}); err != nil {
		t.Fatal(err)
	}
	huge := strings.Repeat("я", 200000) // UTF-8: ~400 KiB > 256 KiB окна
	if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: huge}); err != nil {
		t.Fatal(err)
	}
	entries, err := store.GetEntries(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(entries))
	}
	hugeID := entries[1].ID

	// 1) LeafID = id гигантской последней записи: окно целиком внутри её строки.
	before := fullEntriesReads.Load()
	if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: "after-huge-1"}); err != nil {
		t.Fatal(err)
	}
	if got := fullEntriesReads.Load() - before; got != 1 {
		t.Errorf("гигантская последняя строка (LeafID в ней): полных readEntriesLocked = %d, want 1 (fallback)", got)
	}
	last := lastEntry(t, store, sess.ID)
	if last.ParentID != hugeID {
		t.Errorf("ParentID = %q, want %q (гигантская запись)", last.ParentID, hugeID)
	}

	// 2) LeafID = первая (старая) запись при гигантской последней строке.
	if _, err := store.SetSessionLeaf(sess.ID, entries[0].ID); err != nil {
		t.Fatal(err)
	}
	before = fullEntriesReads.Load()
	if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: "after-huge-2"}); err != nil {
		t.Fatal(err)
	}
	if got := fullEntriesReads.Load() - before; got != 1 {
		t.Errorf("старый лист при гигантской строке: полных readEntriesLocked = %d, want 1 (fallback)", got)
	}
	last = lastEntry(t, store, sess.ID)
	if last.ParentID != entries[0].ID {
		t.Errorf("ParentID = %q, want oldLeaf %q", last.ParentID, entries[0].ID)
	}
	branch, err := store.GetBranchEntries(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(branch) != 2 || branch[0].Message.Content != "old-1" || branch[1].Message.Content != "after-huge-2" {
		t.Fatalf("ветка = %+v, want old-1 -> after-huge-2", branch)
	}
}
