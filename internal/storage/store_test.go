package storage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ares/internal/llm"
)

func TestCreateGetListRename(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	a, err := store.CreateSession("  Первая  ", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(a.ID) != 32 || a.Title != "Первая" || a.Role != "orchestrator" || a.ParentSessionID != "" {
		t.Fatalf("session = %+v", a)
	}
	if a.CreatedAt == "" || a.CreatedAt != a.UpdatedAt {
		t.Fatalf("timestamps = %q/%q", a.CreatedAt, a.UpdatedAt)
	}
	b, err := store.CreateSession("", "worker", a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if b.Title != "Новая сессия" || b.ParentSessionID != a.ID {
		t.Fatalf("session b = %+v", b)
	}

	got, err := store.GetSession(a.ID)
	if err != nil || got == nil || got.ID != a.ID || got.Title != "Первая" {
		t.Fatalf("GetSession = %+v, %v", got, err)
	}
	if missing, err := store.GetSession("deadbeef"); err != nil || missing != nil {
		t.Fatalf("missing = %+v, %v", missing, err)
	}
	if bad, err := store.GetSession("../secret"); err != nil || bad != nil {
		t.Fatalf("path traversal id = %+v, %v", bad, err)
	}

	time.Sleep(2 * time.Millisecond)
	if err := store.RenameSession(a.ID, "Новое имя"); err != nil {
		t.Fatal(err)
	}
	list, err := store.ListSessions()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].ID != a.ID || list[0].Title != "Новое имя" || list[1].ID != b.ID {
		t.Fatalf("ListSessions = %+v", list)
	}
	if err := store.RenameSession("nope", "x"); err == nil {
		t.Fatal("ожидалась ошибка для несуществующей сессии")
	}

	// мета пишется атомарно: временных файлов не остаётся
	entries, _ := os.ReadDir(filepath.Join(store.dir))
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Fatalf("остался временный файл %s", e.Name())
		}
	}
}

func TestMessagesRoundTripAndUpdatedAt(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	s, err := store.CreateSession("Чат", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	msgs := []llm.Message{
		{Role: "user", Content: "привет"},
		{Role: "assistant", Content: "ок", ToolCalls: []llm.ToolCall{{ID: "c1", Type: "function", Function: llm.FunctionCall{Name: "self_list", Arguments: `{"path":"."}`}}}},
		{Role: "tool", ToolCallID: "c1", Content: "файл"},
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
	if len(got) != 3 {
		t.Fatalf("messages = %d", len(got))
	}
	if got[0].Content != "привет" || got[1].ToolCalls[0].ID != "c1" || got[1].ToolCalls[0].Function.Name != "self_list" || got[2].ToolCallID != "c1" || got[2].Content != "файл" {
		t.Fatalf("messages = %+v", got)
	}
	for _, m := range got {
		if m.CreatedAt == "" {
			t.Errorf("created_at не проставлен: %+v", m)
		}
	}
	session, _ := store.GetSession(s.ID)
	if session.UpdatedAt <= s.UpdatedAt {
		t.Fatalf("updated_at не обновился: %q -> %q", s.UpdatedAt, session.UpdatedAt)
	}
	if err := store.AddMessage("missing", llm.Message{Role: "user", Content: "x"}); err == nil {
		t.Fatal("ожидалась ошибка для несуществующей сессии")
	}
}

func TestGetMessagesResilience(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	s, err := store.CreateSession("Чат", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AddMessage(s.ID, llm.Message{Role: "user", Content: "первое"}); err != nil {
		t.Fatal(err)
	}
	// битая последняя строка без перевода строки
	file := store.messagesFile(s.ID)
	f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(`{"role":"assistant","content":"обрыв`)
	_ = f.Close()

	got, err := store.GetMessages(s.ID)
	if err != nil {
		t.Fatalf("битая последняя строка не должна ронять чтение: %v", err)
	}
	if len(got) != 1 || got[0].Content != "первое" {
		t.Fatalf("messages = %+v", got)
	}
	// следующая запись не должна склеиться с оборванной строкой
	if err := store.AddMessage(s.ID, llm.Message{Role: "assistant", Content: "второе"}); err != nil {
		t.Fatal(err)
	}
	got, err = store.GetMessages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[1].Content != "второе" {
		t.Fatalf("messages после дозаписи = %+v", got)
	}

	// content массивом частей (совместимость формата)
	raw := `{"role":"assistant","content":[{"type":"text","text":"a"},{"type":"text","text":"b"}]}` + "\n"
	if err := os.WriteFile(file, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err = store.GetMessages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Content != "ab" {
		t.Fatalf("content parts = %+v", got)
	}
}

func TestGetMessagesLargeLine(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	s, err := store.CreateSession("Чат", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	big := strings.Repeat("я", 2*1024*1024) // ~4 МБ UTF-8 — больше дефолтного буфера сканера
	if err := store.AddMessage(s.ID, llm.Message{Role: "assistant", Content: big}); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetMessages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Content != big {
		t.Fatalf("большое сообщение не прочитано целиком: len=%d", len(got))
	}
}

func TestDeleteSessionCascade(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	root, _ := store.CreateSession("root", "orchestrator", "")
	child, _ := store.CreateSession("child", "worker", root.ID)
	grand, _ := store.CreateSession("grand", "reviewer", child.ID)
	other, _ := store.CreateSession("other", "orchestrator", "")
	_ = store.AddMessage(root.ID, llm.Message{Role: "user", Content: "r"})
	_ = store.AddMessage(child.ID, llm.Message{Role: "user", Content: "c"})
	_ = store.AddMessage(grand.ID, llm.Message{Role: "user", Content: "g"})

	children, err := store.ListChildSessions(root.ID)
	if err != nil || len(children) != 1 || children[0].ID != child.ID {
		t.Fatalf("children = %+v, %v", children, err)
	}
	ok, err := store.DeleteSession(root.ID)
	if err != nil || !ok {
		t.Fatalf("DeleteSession = %v, %v", ok, err)
	}
	for _, id := range []string{root.ID, child.ID, grand.ID} {
		if s, _ := store.GetSession(id); s != nil {
			t.Errorf("сессия %s не удалена", id)
		}
		if _, err := os.Stat(store.messagesFile(id)); !os.IsNotExist(err) {
			t.Errorf("файл сообщений %s не удалён", id)
		}
	}
	if s, _ := store.GetSession(other.ID); s == nil {
		t.Error("чужая сессия удалена")
	}
	if ok, _ := store.DeleteSession("nope"); ok {
		t.Error("удаление несуществующей сессии вернуло true")
	}
	if ok, _ := store.DeleteSession("../x"); ok {
		t.Error("path traversal id не должен удалять")
	}
}

func TestMessageRoleRequired(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	s, _ := store.CreateSession("x", "orchestrator", "")
	if err := store.AddMessage(s.ID, llm.Message{Content: "без роли"}); err == nil {
		t.Fatal("ожидалась ошибка")
	}
}
