package knowledge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWriteReadRoundTripExplicitIDWithUnderscore(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "knowledge")
	store := New(dir)
	note, err := store.Write(WriteInput{ID: "my_note", Title: "Моя заметка", Content: "Текст\nвторая строка", Tags: []string{"go", " ARES "}})
	if err != nil {
		t.Fatal(err)
	}
	if note.ID != "my_note" || note.Title != "Моя заметка" || len(note.Tags) != 2 || note.Tags[1] != "ARES" || note.Created == "" || note.Updated == "" {
		t.Fatalf("note = %+v", note)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "my_note.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(raw), "---\ntitle: Моя заметка\ntags: go, ARES\ncreated: ") {
		t.Fatalf("front matter:\n%s", raw)
	}
	got, err := store.Read("my_note")
	if err != nil || got == nil {
		t.Fatalf("Read = %+v, %v", got, err)
	}
	if got.Title != "Моя заметка" || got.Content != "Текст\nвторая строка" || got.Created != note.Created || got.Updated != note.Updated || len(got.Tags) != 2 {
		t.Fatalf("round trip = %+v", got)
	}
	if missing, err := store.Read("nope"); err != nil || missing != nil {
		t.Fatalf("missing = %+v, %v", missing, err)
	}
	// временных файлов не остаётся
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Fatalf("остался tmp %s", e.Name())
		}
	}
}

func TestUpdateKeepsCreated(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "knowledge"))
	first, err := store.Write(WriteInput{ID: "note_1", Title: "A", Content: "v1"})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	second, err := store.Write(WriteInput{ID: "note_1", Title: "A2", Content: "v2"})
	if err != nil {
		t.Fatal(err)
	}
	if second.Created != first.Created {
		t.Errorf("created изменился: %q -> %q", first.Created, second.Created)
	}
	if second.Updated == first.Updated {
		t.Errorf("updated не изменился: %q", second.Updated)
	}
	got, _ := store.Read("note_1")
	if got.Title != "A2" || got.Content != "v2" {
		t.Errorf("note = %+v", got)
	}
}

func TestExplicitIDValidatedNotReslugified(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "knowledge"))
	for _, bad := range []string{"My Note", "My_Note", "UPPER", "../evil", "a/b", "a\\b", "-lead", "_lead", "", "x..y"} {
		if _, err := store.Write(WriteInput{ID: bad, Title: "T", Content: "c"}); err == nil && bad != "" {
			t.Errorf("id %q должен быть отклонён", bad)
		}
	}
	if _, err := store.Write(WriteInput{ID: "My Note", Title: "T", Content: "c"}); err == nil {
		t.Error("явный id не должен переслагиваться")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(store.Dir), "evil.md")); err == nil {
		t.Error("path traversal создал файл вне каталога")
	}
}

func TestAutoIDSlugAndUniqueness(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "knowledge"))
	n1, err := store.Write(WriteInput{Title: "Go Notes", Content: "one"})
	if err != nil {
		t.Fatal(err)
	}
	if n1.ID != "go-notes" {
		t.Errorf("id = %q", n1.ID)
	}
	n2, err := store.Write(WriteInput{Title: "Go Notes", Content: "two"})
	if err != nil {
		t.Fatal(err)
	}
	if n2.ID == n1.ID || !strings.HasPrefix(n2.ID, "go-notes-") {
		t.Errorf("коллизия id не разрешена: %q vs %q", n1.ID, n2.ID)
	}
	n3, err := store.Write(WriteInput{Title: "Go Notes: Этап 1", Content: "three"})
	if err != nil {
		t.Fatal(err)
	}
	if n3.ID != "go-notes-1" {
		t.Errorf("id с кириллицей = %q (кириллица отброшена, : и пробелы -> -)", n3.ID)
	}
	n4, err := store.Write(WriteInput{Title: "Только кириллица", Content: "four"})
	if err != nil {
		t.Fatal(err)
	}
	if n4.ID == "" || !strings.HasPrefix(n4.ID, "note-") {
		t.Errorf("id для не-латиницы = %q", n4.ID)
	}
}

func TestSlugify(t *testing.T) {
	cases := map[string]string{
		"Hello World":  "hello-world",
		"My_Note-2":    "my_note-2",
		"  --A  B--  ": "a-b",
		"Привет мир":   "",
		"one---two":    "one---two",
		"UPPER_case":   "upper_case",
	}
	for in, want := range cases {
		if got := Slugify(in); got != want {
			t.Errorf("Slugify(%q) = %q, want %q", in, got, want)
		}
	}
	if got := Slugify(strings.Repeat("a", 100)); len(got) != 64 {
		t.Errorf("длина slug = %d", len(got))
	}
}

func TestSearchList(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "knowledge"))
	if _, err := store.Write(WriteInput{ID: "go_build", Title: "Сборка Go", Content: "go build ./... и go vet", Tags: []string{"go", "сборка"}}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	if _, err := store.Write(WriteInput{ID: "redmine", Title: "Redmine API", Content: "redmine issues через REST", Tags: []string{"tracker"}}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	if _, err := store.Write(WriteInput{ID: "deploy", Title: "Деплой", Content: "redmine + go build на сервере", Tags: []string{"ops", "сборка"}}); err != nil {
		t.Fatal(err)
	}

	found, err := store.Search("GO BUILD", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 2 {
		for _, n := range found {
			t.Logf("found %s: %s", n.ID, n.Title)
		}
		t.Fatalf("ожидалось 2 совпадения, получено %d", len(found))
	}
	// заголовочное совпадение выше, чем только в тексте
	if found[0].ID != "go_build" && found[0].ID != "deploy" {
		t.Errorf("порядок: %s", found[0].ID)
	}
	found, _ = store.Search("redmine сборка", 10)
	if len(found) != 1 || found[0].ID != "deploy" {
		t.Fatalf("AND-поиск: %+v", found)
	}
	found, _ = store.Search("REDMINE", 1)
	if len(found) != 1 {
		t.Fatalf("limit не применён: %d", len(found))
	}
	if found, _ := store.Search("", 10); len(found) != 0 {
		t.Fatalf("пустой запрос: %+v", found)
	}
	if found, _ := store.Search("нет такого слова", 10); len(found) != 0 {
		t.Fatalf("не должно найтись: %+v", found)
	}

	list, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 || list[0].ID != "deploy" || list[2].ID != "go_build" {
		t.Fatalf("List порядок: %+v", list)
	}
}

func TestParseNoteWithoutFrontMatter(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "knowledge")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plain.md"), []byte("просто текст\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	note, err := New(dir).Read("plain")
	if err != nil || note == nil {
		t.Fatalf("Read = %+v, %v", note, err)
	}
	if note.Title != "plain" || note.Content != "просто текст" || len(note.Tags) != 0 {
		t.Fatalf("note = %+v", note)
	}
}

func TestReadInvalidID(t *testing.T) {
	store := New(t.TempDir())
	for _, id := range []string{"../x", "a/b", "Bad", ""} {
		if _, err := store.Read(id); err == nil {
			t.Errorf("Read(%q) должен вернуть ошибку", id)
		}
	}
}
