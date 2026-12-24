package storage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/llm"
)

func writeRawEntries(t *testing.T, store *Store, sessionID string, entries []Entry) {
	t.Helper()
	var b strings.Builder
	for _, e := range entries {
		line, err := encodeEntry(e)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(line)
		b.WriteByte('\n')
	}
	if err := os.WriteFile(store.messagesFile(sessionID), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestMessageEntriesRoundTrip(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	s, err := store.CreateSession("Ветка", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	if s.LeafID != "" {
		t.Fatalf("новая сессия с leaf_id %q", s.LeafID)
	}
	msgs := []llm.Message{
		{Role: "user", Content: "a"},
		{Role: "assistant", Content: "b"},
		{Role: "user", Content: "c"},
	}
	for _, m := range msgs {
		if err := store.AddMessage(s.ID, m); err != nil {
			t.Fatal(err)
		}
	}
	got, err := store.GetMessages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Content != "a" || got[1].Content != "b" || got[2].Content != "c" {
		t.Fatalf("messages = %+v", got)
	}
	entries, err := store.GetEntries(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 {
		t.Fatalf("entries = %d", len(entries))
	}
	if entries[0].ParentID != "" || entries[1].ParentID != entries[0].ID || entries[2].ParentID != entries[1].ID {
		t.Fatalf("parent chain = %q <- %q <- %q", entries[0].ParentID, entries[1].ParentID, entries[2].ParentID)
	}
	for i, e := range entries {
		if e.Kind != "message" || e.ID == "" || len(e.ID) != 16 || e.Timestamp == "" || e.Message.Content != msgs[i].Content {
			t.Fatalf("entry[%d] = %+v", i, e)
		}
		if e.Message.CreatedAt == "" {
			t.Errorf("created_at не проставлен: %+v", e.Message)
		}
	}
	sess, _ := store.GetSession(s.ID)
	if sess.LeafID != entries[2].ID {
		t.Fatalf("leaf_id = %q, want %q", sess.LeafID, entries[2].ID)
	}
	raw, err := os.ReadFile(store.messagesFile(s.ID))
	if err != nil {
		t.Fatal(err)
	}
	var env map[string]any
	first := strings.SplitN(strings.TrimSpace(string(raw)), "\n", 2)[0]
	if err := json.Unmarshal([]byte(first), &env); err != nil {
		t.Fatal(err)
	}
	if env["type"] != "message" || env["id"] == "" || env["parent_id"] == nil || env["timestamp"] == "" {
		t.Fatalf("сырая строка = %s", first)
	}
	if _, ok := env["message"].(map[string]any); !ok {
		t.Fatalf("нет вложенного message: %s", first)
	}
	branch, err := store.GetBranchEntries(s.ID)
	if err != nil || len(branch) != 3 || branch[0].ID != entries[0].ID {
		t.Fatalf("branch = %+v, %v", branch, err)
	}
}

func TestLegacyMessagesCompatibility(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	s, err := store.CreateSession("Старая", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	legacy := `{"role":"user","content":"старое 1","created_at":"2026-01-01T00:00:00Z"}` + "\n" +
		`{"role":"assistant","content":"старое 2","created_at":"2026-01-01T00:00:01Z"}` + "\n"
	if err := os.WriteFile(store.messagesFile(s.ID), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetMessages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Content != "старое 1" || got[1].Content != "старое 2" {
		t.Fatalf("legacy messages = %+v", got)
	}
	entries, err := store.GetEntries(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[0].ID != "legacy-1" || entries[0].ParentID != "" ||
		entries[1].ID != "legacy-2" || entries[1].ParentID != "legacy-1" {
		t.Fatalf("legacy entries = %+v", entries)
	}
	// новый AddMessage продолжает цепочку от последней legacy-записи
	if err := store.AddMessage(s.ID, llm.Message{Role: "user", Content: "новое"}); err != nil {
		t.Fatal(err)
	}
	entries, err = store.GetEntries(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 || entries[2].ParentID != "legacy-2" {
		t.Fatalf("entries после AddMessage = %+v", entries)
	}
	sess, _ := store.GetSession(s.ID)
	if sess.LeafID != entries[2].ID {
		t.Fatalf("leaf_id = %q, want %q", sess.LeafID, entries[2].ID)
	}
	got, err = store.GetMessages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Content != "старое 1" || got[1].Content != "старое 2" || got[2].Content != "новое" {
		t.Fatalf("messages legacy+new = %+v", got)
	}
}

func TestBranchEntriesWalk(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	s, err := store.CreateSession("Дерево", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	msg := func(id, parent, content string) Entry {
		return Entry{ID: id, ParentID: parent, Kind: "message", Timestamp: "2026-01-01T00:00:00Z",
			Message: llm.Message{Role: "user", Content: content}}
	}
	// a -> b -> c, и ветка a -> d (d записан последним)
	writeRawEntries(t, store, s.ID, []Entry{
		msg("a", "", "A"),
		msg("b", "a", "B"),
		msg("c", "b", "C"),
		msg("d", "a", "D"),
	})
	// неизвестный type игнорируется
	f, err := os.OpenFile(store.messagesFile(s.ID), os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(`{"type":"unknown","id":"x"}` + "\n")
	_ = f.Close()

	s.LeafID = "c"
	if err := store.UpdateSession(s); err != nil {
		t.Fatal(err)
	}
	branch, err := store.GetBranchEntries(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(branch) != 3 || branch[0].ID != "a" || branch[1].ID != "b" || branch[2].ID != "c" {
		t.Fatalf("branch(c) = %+v", branch)
	}
	got, _ := store.GetMessages(s.ID)
	if len(got) != 3 || got[2].Content != "C" {
		t.Fatalf("messages(c) = %+v", got)
	}
	all, _ := store.GetEntries(s.ID)
	if len(all) != 4 {
		t.Fatalf("GetEntries должен вернуть все записи, got %d", len(all))
	}

	s.LeafID = "d"
	if err := store.UpdateSession(s); err != nil {
		t.Fatal(err)
	}
	branch, _ = store.GetBranchEntries(s.ID)
	if len(branch) != 2 || branch[0].ID != "a" || branch[1].ID != "d" {
		t.Fatalf("branch(d) = %+v", branch)
	}

	// leaf не найден → fallback на последнюю запись файла (d)
	s.LeafID = "missing"
	if err := store.UpdateSession(s); err != nil {
		t.Fatal(err)
	}
	branch, _ = store.GetBranchEntries(s.ID)
	if len(branch) != 2 || branch[1].ID != "d" {
		t.Fatalf("branch(missing leaf) = %+v", branch)
	}

	// цикл в parent_id не должен зацикливать обход
	cyc, err := store.CreateSession("Цикл", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	writeRawEntries(t, store, cyc.ID, []Entry{msg("x", "y", "X"), msg("y", "x", "Y")})
	cyc.LeafID = "x"
	if err := store.UpdateSession(cyc); err != nil {
		t.Fatal(err)
	}
	branch, err = store.GetBranchEntries(cyc.ID)
	if err != nil || len(branch) != 2 || branch[0].ID != "y" || branch[1].ID != "x" {
		t.Fatalf("branch(cycle) = %+v, %v", branch, err)
	}
}

func TestCompactionProjection(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	s, err := store.CreateSession("Сжатие", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{"m1", "m2", "m3"} {
		if err := store.AddMessage(s.ID, llm.Message{Role: "user", Content: c}); err != nil {
			t.Fatal(err)
		}
	}
	entries, _ := store.GetEntries(s.ID)
	secondID := entries[1].ID
	if _, err := store.AddCompaction(s.ID, "сводка", "nope", 10); err == nil {
		t.Fatal("ожидалась ошибка для несуществующего first_kept_id")
	}
	if _, err := store.AddCompaction(s.ID, "  ", secondID, 10); err == nil {
		t.Fatal("ожидалась ошибка для пустой сводки")
	}
	if _, err := store.AddCompaction("missing", "x", "", 0); err == nil {
		t.Fatal("ожидалась ошибка для несуществующей сессии")
	}
	comp, err := store.AddCompaction(s.ID, "сводка", secondID, 100)
	if err != nil {
		t.Fatal(err)
	}
	if comp.Kind != "compaction" || comp.ID == "" || len(comp.ID) != 16 || comp.Timestamp == "" ||
		comp.ParentID != entries[2].ID || comp.Summary != "сводка" || comp.FirstKeptID != secondID || comp.TokensBefore != 100 {
		t.Fatalf("compaction = %+v", comp)
	}
	sess, _ := store.GetSession(s.ID)
	if sess.LeafID != comp.ID {
		t.Fatalf("leaf_id = %q, want %q", sess.LeafID, comp.ID)
	}
	got, err := store.GetMessages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{CompactionSummaryPrefix + "сводка", "m2", "m3"}
	if len(got) != len(want) {
		t.Fatalf("messages = %+v", got)
	}
	for i := range want {
		if got[i].Content != want[i] {
			t.Fatalf("messages[%d] = %q, want %q", i, got[i].Content, want[i])
		}
	}
	if got[0].Role != "user" || got[0].CreatedAt != comp.Timestamp {
		t.Fatalf("summary message = %+v", got[0])
	}
	all, _ := store.GetEntries(s.ID)
	if len(all) != 4 || all[0].Message.Content != "m1" || all[3].Kind != "compaction" {
		t.Fatalf("исходные записи должны остаться: %+v", all)
	}
	branch, _ := store.GetBranchEntries(s.ID)
	if len(branch) != 4 || branch[3].ID != comp.ID {
		t.Fatalf("branch = %+v", branch)
	}
	// сообщение после compaction идёт после сводки
	if err := store.AddMessage(s.ID, llm.Message{Role: "assistant", Content: "m4"}); err != nil {
		t.Fatal(err)
	}
	got, _ = store.GetMessages(s.ID)
	if len(got) != 4 || got[0].Content != CompactionSummaryPrefix+"сводка" || got[1].Content != "m2" ||
		got[2].Content != "m3" || got[3].Content != "m4" {
		t.Fatalf("messages после compaction = %+v", got)
	}

	// retain-none: пустой first_kept_id → хранится id самой записи, старые сообщения отбрасываются
	none, err := store.CreateSession("Без хвоста", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	_ = store.AddMessage(none.ID, llm.Message{Role: "user", Content: "old1"})
	_ = store.AddMessage(none.ID, llm.Message{Role: "user", Content: "old2"})
	comp2, err := store.AddCompaction(none.ID, "только сводка", "", 5)
	if err != nil {
		t.Fatal(err)
	}
	if comp2.FirstKeptID != comp2.ID {
		t.Fatalf("first_kept_id = %q, want own id %q", comp2.FirstKeptID, comp2.ID)
	}
	got, _ = store.GetMessages(none.ID)
	if len(got) != 1 || got[0].Content != CompactionSummaryPrefix+"только сводка" {
		t.Fatalf("retain-none messages = %+v", got)
	}
}

func TestForkSession(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	src, err := store.CreateSession("Источник", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{"1", "2", "3"} {
		if err := store.AddMessage(src.ID, llm.Message{Role: "user", Content: c}); err != nil {
			t.Fatal(err)
		}
	}
	entries, _ := store.GetEntries(src.ID)

	if _, err := store.ForkSession(src.ID, "nope", ""); err == nil {
		t.Fatal("ожидалась ошибка для несуществующей записи")
	}
	if _, err := store.ForkSession("missing", "", ""); err == nil {
		t.Fatal("ожидалась ошибка для несуществующей сессии")
	}

	fork, err := store.ForkSession(src.ID, entries[1].ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if fork.ID == src.ID || fork.Title != "Источник (fork)" || fork.Role != "orchestrator" ||
		fork.ParentSessionID != "" || fork.TaskID != "" || fork.LeafID != entries[1].ID ||
		fork.CreatedAt == "" || fork.UpdatedAt != fork.CreatedAt {
		t.Fatalf("fork = %+v", fork)
	}
	msgs, _ := store.GetMessages(fork.ID)
	if len(msgs) != 2 || msgs[0].Content != "1" || msgs[1].Content != "2" {
		t.Fatalf("fork messages = %+v", msgs)
	}
	forkEntries, _ := store.GetEntries(fork.ID)
	if len(forkEntries) != 2 || forkEntries[0].ID != entries[0].ID || forkEntries[1].ID != entries[1].ID ||
		forkEntries[1].ParentID != entries[0].ID {
		t.Fatalf("fork entries = %+v", forkEntries)
	}
	// исходная сессия не изменилась
	srcMsgs, _ := store.GetMessages(src.ID)
	if len(srcMsgs) != 3 {
		t.Fatalf("source messages = %+v", srcMsgs)
	}
	srcAfter, _ := store.GetSession(src.ID)
	if srcAfter.LeafID != entries[2].ID {
		t.Fatalf("source leaf изменился: %q", srcAfter.LeafID)
	}
	if children, _ := store.ListChildSessions(src.ID); len(children) != 0 {
		t.Fatalf("fork не должен быть дочерней сессией: %+v", children)
	}

	// пустой fromEntryID = текущий лист; заданный title обрезается
	full, err := store.ForkSession(src.ID, "", "  Моя ветка  ")
	if err != nil {
		t.Fatal(err)
	}
	if full.Title != "Моя ветка" || full.LeafID != entries[2].ID {
		t.Fatalf("full fork = %+v", full)
	}
	msgs, _ = store.GetMessages(full.ID)
	if len(msgs) != 3 || msgs[2].Content != "3" {
		t.Fatalf("full fork messages = %+v", msgs)
	}

	// клон: вся активная ветка включая compaction
	comp, err := store.AddCompaction(src.ID, "сводка", entries[1].ID, 50)
	if err != nil {
		t.Fatal(err)
	}
	clone, err := store.CloneSession(src.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if clone.Title != "Источник (clone)" || clone.ParentSessionID != "" || clone.LeafID != comp.ID {
		t.Fatalf("clone = %+v", clone)
	}
	cloneEntries, _ := store.GetBranchEntries(clone.ID)
	if len(cloneEntries) != 4 || cloneEntries[3].Kind != "compaction" ||
		cloneEntries[3].Summary != "сводка" || cloneEntries[3].FirstKeptID != entries[1].ID ||
		cloneEntries[3].TokensBefore != 50 {
		t.Fatalf("clone entries = %+v", cloneEntries)
	}
	cloneMsgs, _ := store.GetMessages(clone.ID)
	srcMsgs, _ = store.GetMessages(src.ID)
	if len(cloneMsgs) != len(srcMsgs) || len(cloneMsgs) != 3 || cloneMsgs[0].Content != CompactionSummaryPrefix+"сводка" {
		t.Fatalf("clone messages = %+v (src %+v)", cloneMsgs, srcMsgs)
	}
	named, err := store.CloneSession(src.ID, "Копия")
	if err != nil {
		t.Fatal(err)
	}
	if named.Title != "Копия" {
		t.Fatalf("clone title = %q", named.Title)
	}

	// временных файлов после fork/clone не остаётся
	dirEntries, _ := os.ReadDir(store.dir)
	for _, e := range dirEntries {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Fatalf("остался временный файл %s", e.Name())
		}
	}
	// usage-файл не копируется
	if _, err := os.Stat(store.usageFile(fork.ID)); !os.IsNotExist(err) {
		t.Fatalf("usage-файл скопирован в fork")
	}
}
