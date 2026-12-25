package storage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/llm"
)

func mustAddMessage(t *testing.T, store *Store, sessionID string, msgs ...string) {
	t.Helper()
	for _, content := range msgs {
		if err := store.AddMessage(sessionID, llm.Message{Role: "user", Content: content}); err != nil {
			t.Fatal(err)
		}
	}
}

func messageContents(msgs []llm.Message) []string {
	out := make([]string, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, m.Content)
	}
	return out
}

func TestSetSessionLeaf(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	s, err := store.CreateSession("Ветки", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	mustAddMessage(t, store, s.ID, "m1", "m2", "m3")
	entries, err := store.GetEntries(s.ID)
	if err != nil || len(entries) != 3 {
		t.Fatalf("entries = %+v, %v", entries, err)
	}

	// переключение на более раннюю запись показывает только префикс
	sess, err := store.SetSessionLeaf(s.ID, entries[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	if sess.LeafID != entries[1].ID {
		t.Fatalf("leaf = %q, want %q", sess.LeafID, entries[1].ID)
	}
	got, err := store.GetMessages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if contents := messageContents(got); len(contents) != 2 || contents[0] != "m1" || contents[1] != "m2" {
		t.Fatalf("messages(prefix) = %v", contents)
	}
	stored, err := store.GetSession(s.ID)
	if err != nil || stored.LeafID != entries[1].ID {
		t.Fatalf("meta leaf = %q, %v", stored.LeafID, err)
	}

	// соседняя ветка: leaf = m1, новое сообщение цепляется к m1
	if _, err := store.SetSessionLeaf(s.ID, entries[0].ID); err != nil {
		t.Fatal(err)
	}
	mustAddMessage(t, store, s.ID, "sibling")
	got, err = store.GetMessages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if contents := messageContents(got); len(contents) != 2 || contents[0] != "m1" || contents[1] != "sibling" {
		t.Fatalf("messages(sibling) = %v", contents)
	}
	all, _ := store.GetEntries(s.ID)
	if len(all) != 4 || all[3].ParentID != entries[0].ID {
		t.Fatalf("entries после sibling = %+v", all)
	}

	// возврат на старую ветку
	if _, err := store.SetSessionLeaf(s.ID, entries[2].ID); err != nil {
		t.Fatal(err)
	}
	got, _ = store.GetMessages(s.ID)
	if contents := messageContents(got); len(contents) != 3 || contents[2] != "m3" {
		t.Fatalf("messages(original) = %v", contents)
	}

	// очистка leaf_id → пустая ветка
	sess, err = store.SetSessionLeaf(s.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if sess.LeafID != "" {
		t.Fatalf("leaf после очистки = %q", sess.LeafID)
	}
	got, err = store.GetMessages(s.ID)
	if err != nil || len(got) != 0 {
		t.Fatalf("messages(cleared) = %+v, %v", got, err)
	}
	branch, err := store.GetBranchEntries(s.ID)
	if err != nil || len(branch) != 0 {
		t.Fatalf("branch(cleared) = %+v, %v", branch, err)
	}
	// новое сообщение после очистки становится корнем
	mustAddMessage(t, store, s.ID, "fresh")
	got, _ = store.GetMessages(s.ID)
	if contents := messageContents(got); len(contents) != 1 || contents[0] != "fresh" {
		t.Fatalf("messages(fresh) = %v", contents)
	}
	all, _ = store.GetEntries(s.ID)
	if last := all[len(all)-1]; last.ParentID != "" {
		t.Fatalf("родитель fresh = %q, want empty", last.ParentID)
	}

	if _, err := store.SetSessionLeaf(s.ID, "nope"); err == nil {
		t.Fatal("ожидалась ошибка для несуществующей записи")
	}
	if _, err := store.SetSessionLeaf("missing", entries[0].ID); err == nil {
		t.Fatal("ожидалась ошибка для несуществующей сессии")
	}
}

func TestSetSessionLeafClearsLegacySession(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	s, err := store.CreateSession("Старая ветка", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	legacy := `{"role":"user","content":"старое 1","created_at":"2026-01-01T00:00:00Z"}` + "\n" +
		`{"role":"assistant","content":"старое 2","created_at":"2026-01-01T00:00:01Z"}` + "\n"
	if err := os.WriteFile(store.messagesFile(s.ID), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	// до очистки legacy-сессия показывает всю цепочку
	got, err := store.GetMessages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if contents := messageContents(got); len(contents) != 2 || contents[0] != "старое 1" || contents[1] != "старое 2" {
		t.Fatalf("legacy messages = %v", contents)
	}

	// очистка leaf_id у legacy-сессии → пустая ветка
	sess, err := store.SetSessionLeaf(s.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if sess.LeafID != "" || !sess.LeafCleared {
		t.Fatalf("session после очистки = %+v", sess)
	}
	stored, _ := store.GetSession(s.ID)
	if stored.LeafID != "" || !stored.LeafCleared {
		t.Fatalf("meta leaf_cleared не сохранился: %+v", stored)
	}
	got, err = store.GetMessages(s.ID)
	if err != nil || len(got) != 0 {
		t.Fatalf("messages(cleared legacy) = %+v, %v", got, err)
	}
	branch, err := store.GetBranchEntries(s.ID)
	if err != nil || len(branch) != 0 {
		t.Fatalf("branch(cleared legacy) = %+v, %v", branch, err)
	}

	// новое сообщение после очистки — новый корень (envelope с пустым parent_id)
	mustAddMessage(t, store, s.ID, "новый корень")
	all, _ := store.GetEntries(s.ID)
	if len(all) != 3 {
		t.Fatalf("entries = %+v", all)
	}
	root := all[2]
	if root.ParentID != "" || root.Kind != "message" || strings.HasPrefix(root.ID, "legacy-") {
		t.Fatalf("root entry = %+v", root)
	}
	stored, _ = store.GetSession(s.ID)
	if stored.LeafID != root.ID || stored.LeafCleared {
		t.Fatalf("meta после нового корня = %+v", stored)
	}
	got, _ = store.GetMessages(s.ID)
	if contents := messageContents(got); len(contents) != 1 || contents[0] != "новый корень" {
		t.Fatalf("messages после нового корня = %v", contents)
	}

	// очистка, затем переключение на legacy-запись
	if _, err := store.SetSessionLeaf(s.ID, ""); err != nil {
		t.Fatal(err)
	}
	sess, err = store.SetSessionLeaf(s.ID, "legacy-1")
	if err != nil {
		t.Fatal(err)
	}
	if sess.LeafID != "legacy-1" || sess.LeafCleared {
		t.Fatalf("session после switch на legacy = %+v", sess)
	}
	got, _ = store.GetMessages(s.ID)
	if contents := messageContents(got); len(contents) != 1 || contents[0] != "старое 1" {
		t.Fatalf("messages(legacy-1) = %v", contents)
	}
}

func TestAddBranchSummary(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	s, err := store.CreateSession("Сводка ветки", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	mustAddMessage(t, store, s.ID, "m1", "m2")
	entries, _ := store.GetEntries(s.ID)

	if _, err := store.AddBranchSummary(s.ID, "   ", entries[1].ID); err == nil {
		t.Fatal("ожидалась ошибка для пустой сводки")
	}
	if _, err := store.AddBranchSummary("missing", "x", ""); err == nil {
		t.Fatal("ожидалась ошибка для несуществующей сессии")
	}

	// уходим на m1, покидая ветку с листом m2
	if _, err := store.SetSessionLeaf(s.ID, entries[0].ID); err != nil {
		t.Fatal(err)
	}
	bs, err := store.AddBranchSummary(s.ID, "  ветка m2  ", entries[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	if bs.Kind != "branch_summary" || bs.ID == "" || len(bs.ID) != 16 || bs.Timestamp == "" ||
		bs.ParentID != entries[0].ID || bs.Summary != "ветка m2" || bs.FromID != entries[1].ID {
		t.Fatalf("branch_summary = %+v", bs)
	}
	sess, _ := store.GetSession(s.ID)
	if sess.LeafID != bs.ID {
		t.Fatalf("leaf = %q, want %q", sess.LeafID, bs.ID)
	}
	got, err := store.GetMessages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"m1", BranchSummaryPrefix + "ветка m2"}
	if contents := messageContents(got); len(contents) != len(want) || contents[0] != want[0] || contents[1] != want[1] {
		t.Fatalf("messages = %v", contents)
	}
	if got[1].Role != "user" || got[1].CreatedAt != bs.Timestamp {
		t.Fatalf("summary message = %+v", got[1])
	}

	// последующее сообщение цепляется за branch_summary и идёт после сводки
	mustAddMessage(t, store, s.ID, "after")
	got, _ = store.GetMessages(s.ID)
	want = []string{"m1", BranchSummaryPrefix + "ветка m2", "after"}
	if contents := messageContents(got); len(contents) != len(want) {
		t.Fatalf("messages после = %v", contents)
	}
	for i := range want {
		if got[i].Content != want[i] {
			t.Fatalf("messages[%d] = %q, want %q", i, got[i].Content, want[i])
		}
	}
	all, _ := store.GetEntries(s.ID)
	var found *Entry
	for i := range all {
		if all[i].ID == bs.ID {
			found = &all[i]
		}
	}
	if found == nil || found.Kind != "branch_summary" || found.FromID != entries[1].ID || found.Summary != "ветка m2" {
		t.Fatalf("entry branch_summary = %+v", found)
	}
	branch, _ := store.GetBranchEntries(s.ID)
	hasSummary := false
	for _, e := range branch {
		if e.ID == bs.ID && e.Kind == "branch_summary" && e.FromID == entries[1].ID {
			hasSummary = true
		}
	}
	if !hasSummary || len(branch) != 3 {
		t.Fatalf("branch = %+v", branch)
	}
	raw, _ := os.ReadFile(store.messagesFile(s.ID))
	if !strings.Contains(string(raw), `"type":"branch_summary"`) || !strings.Contains(string(raw), `"from_id":"`+entries[1].ID+`"`) {
		t.Fatalf("сырой JSONL = %s", raw)
	}

	// fork и clone сохраняют поля branch_summary
	fork, err := store.ForkSession(s.ID, bs.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	forkEntries, _ := store.GetBranchEntries(fork.ID)
	if len(forkEntries) != 2 || forkEntries[1].Kind != "branch_summary" ||
		forkEntries[1].ID != bs.ID || forkEntries[1].Summary != "ветка m2" || forkEntries[1].FromID != entries[1].ID {
		t.Fatalf("fork entries = %+v", forkEntries)
	}
	forkMsgs, _ := store.GetMessages(fork.ID)
	if contents := messageContents(forkMsgs); len(contents) != 2 || contents[1] != BranchSummaryPrefix+"ветка m2" {
		t.Fatalf("fork messages = %v", contents)
	}
	clone, err := store.CloneSession(s.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	cloneEntries, _ := store.GetBranchEntries(clone.ID)
	if len(cloneEntries) != 3 || cloneEntries[1].Kind != "branch_summary" ||
		cloneEntries[1].FromID != entries[1].ID || cloneEntries[2].Message.Content != "after" {
		t.Fatalf("clone entries = %+v", cloneEntries)
	}
}

func TestEntryLabels(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	s, err := store.CreateSession("Метки", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	mustAddMessage(t, store, s.ID, "m1", "m2", "m3")
	entries, _ := store.GetEntries(s.ID)

	sess, err := store.SetEntryLabel(s.ID, entries[0].ID, "  старт  ")
	if err != nil {
		t.Fatal(err)
	}
	if sess.Labels[entries[0].ID] != "старт" {
		t.Fatalf("labels = %+v", sess.Labels)
	}
	if _, err := store.SetEntryLabel(s.ID, entries[0].ID, "обновлено"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetEntryLabel(s.ID, entries[2].ID, "финал"); err != nil {
		t.Fatal(err)
	}
	sess, _ = store.GetSession(s.ID)
	if len(sess.Labels) != 2 || sess.Labels[entries[0].ID] != "обновлено" || sess.Labels[entries[2].ID] != "финал" {
		t.Fatalf("labels = %+v", sess.Labels)
	}

	if _, err := store.SetEntryLabel(s.ID, "nope", "x"); err == nil {
		t.Fatal("ожидалась ошибка для несуществующей записи")
	}
	if _, err := store.SetEntryLabel("missing", entries[0].ID, "x"); err == nil {
		t.Fatal("ожидалась ошибка для несуществующей сессии")
	}
	if _, err := store.SetEntryLabel(s.ID, entries[0].ID, strings.Repeat("я", 81)); err == nil {
		t.Fatal("ожидалась ошибка для слишком длинной метки")
	}
	if _, err := store.SetEntryLabel(s.ID, entries[0].ID, strings.Repeat("я", 80)); err != nil {
		t.Fatalf("метка из 80 рун должна приниматься: %v", err)
	}
	if _, err := store.SetEntryLabel(s.ID, entries[0].ID, "обновлено"); err != nil {
		t.Fatal(err)
	}

	// метки переживают RenameSession и UpdateSession
	if err := store.RenameSession(s.ID, "Новое имя"); err != nil {
		t.Fatal(err)
	}
	sess, _ = store.GetSession(s.ID)
	if sess.Labels[entries[0].ID] != "обновлено" || sess.Labels[entries[2].ID] != "финал" {
		t.Fatalf("labels после RenameSession = %+v", sess.Labels)
	}
	sess.Title = "Ещё имя"
	if err := store.UpdateSession(*sess); err != nil {
		t.Fatal(err)
	}
	sess, _ = store.GetSession(s.ID)
	if sess.Labels[entries[0].ID] != "обновлено" || sess.Labels[entries[2].ID] != "финал" {
		t.Fatalf("labels после UpdateSession = %+v", sess.Labels)
	}

	// fork/clone копируют только метки записей скопированной ветки
	fork, err := store.ForkSession(s.ID, entries[1].ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(fork.Labels) != 1 || fork.Labels[entries[0].ID] != "обновлено" {
		t.Fatalf("fork labels = %+v", fork.Labels)
	}
	forkStored, _ := store.GetSession(fork.ID)
	if len(forkStored.Labels) != 1 || forkStored.Labels[entries[0].ID] != "обновлено" {
		t.Fatalf("fork stored labels = %+v", forkStored.Labels)
	}
	clone, err := store.CloneSession(s.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(clone.Labels) != 2 || clone.Labels[entries[0].ID] != "обновлено" || clone.Labels[entries[2].ID] != "финал" {
		t.Fatalf("clone labels = %+v", clone.Labels)
	}
	// новые сессии не делят map с исходной
	_, _ = store.SetEntryLabel(fork.ID, entries[0].ID, "fork-only")
	src, _ := store.GetSession(s.ID)
	if src.Labels[entries[0].ID] != "обновлено" {
		t.Fatalf("исходные метки изменились: %+v", src.Labels)
	}

	// remove
	sess, err = store.SetEntryLabel(s.ID, entries[2].ID, "   ")
	if err != nil {
		t.Fatal(err)
	}
	if len(sess.Labels) != 1 || sess.Labels[entries[0].ID] != "обновлено" {
		t.Fatalf("labels после remove = %+v", sess.Labels)
	}
	if _, err := store.SetEntryLabel(s.ID, entries[0].ID, ""); err != nil {
		t.Fatal(err)
	}
	sess, _ = store.GetSession(s.ID)
	if len(sess.Labels) != 0 {
		t.Fatalf("labels после полного удаления = %+v", sess.Labels)
	}
}
