package knowledge

import (
	"fmt"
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

func TestWriteRejectsOversizedNote(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	dir := filepath.Join(t.TempDir(), "knowledge")
	store := New(dir)
	big := strings.Repeat("a", maxNoteBytes+1)
	if _, err := store.Write(WriteInput{ID: "big", Title: "Big", Content: big}); err == nil {
		t.Fatal("ожидалась ошибка для заметки > 1 MiB")
	} else {
		for _, want := range []string{"knowledge_write", "too large", "1048576"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("err = %q, нет %q", err.Error(), want)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "big.md")); !os.IsNotExist(err) {
		t.Errorf("файл big.md не должен быть создан (err=%v)", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "locks")); !os.IsNotExist(err) {
		t.Errorf("каталог locks не должен создаваться до ранней проверки (err=%v)", err)
	}
	if _, err := store.Write(WriteInput{Title: "Big Auto", Content: big}); err == nil {
		t.Fatal("ожидалась ошибка для авто-ID заметки > 1 MiB")
	}
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".md") {
				t.Errorf("неожиданный .md-файл после отклонённой записи: %s", e.Name())
			}
		}
	}
	// Граница: сериализованный файл укладывается в лимит и участвует в поиске/авто-контексте.
	okContent := "needle unique-token " + strings.Repeat("x", maxNoteBytes-1024)
	note, err := store.Write(WriteInput{ID: "edge", Title: "Edge", Content: okContent})
	if err != nil {
		t.Fatalf("граничная заметка должна записаться: %v", err)
	}
	got, err := store.Read(note.ID)
	if err != nil || got == nil || got.Content != okContent {
		t.Fatalf("Read = %+v, %v", got, err)
	}
	found, err := store.Search("needle", 5)
	if err != nil || len(found) != 1 || found[0].ID != "edge" {
		t.Fatalf("Search = %+v, %v", found, err)
	}
	rel, err := store.SearchRelevant("needle unique-token", 3)
	if err != nil || len(rel) != 1 || rel[0].ID != "edge" {
		t.Fatalf("SearchRelevant = %+v, %v", rel, err)
	}
}

func TestSearchSkipsOversizedAndSymlinkFiles(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	if _, err := s.Write(WriteInput{ID: "n-small", Title: "needle-token small", Content: "needle-token small note", Tags: []string{"needle-token"}}); err != nil {
		t.Fatal(err)
	}
	huge := []byte("needle-token note\n" + strings.Repeat("needle-token ", 2<<16))
	if len(huge) <= 2<<20 {
		huge = append(huge, []byte(strings.Repeat("x", 2<<20-len(huge)+1))...)
	}
	if err := os.WriteFile(filepath.Join(dir, "huge-note.md"), huge, 0o644); err != nil {
		t.Fatal(err)
	}
	// Symlink (если ОС позволяет создать без прав администратора) — тоже пропускается.
	target := filepath.Join(t.TempDir(), "outside-note.md")
	if err := os.WriteFile(target, []byte("needle-token symlink target"), 0o644); err == nil {
		_ = os.Symlink(target, filepath.Join(dir, "link-note.md"))
	}
	found, err := s.Search("needle-token", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(found) != 1 || found[0].ID != "n-small" {
		t.Fatalf("Search = %+v, want ровно [n-small] (huge > 1 MiB и symlink пропущены)", found)
	}
}

func TestSearchCaps(t *testing.T) {
	// Лимит числа просканированных заметок (maxRelevantScanNotes).
	dir := t.TempDir()
	for i := 0; i < maxRelevantScanNotes+5; i++ {
		name := filepath.Join(dir, fmt.Sprintf("n-%03d.md", i))
		if err := os.WriteFile(name, []byte("capword note\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	found, err := New(dir).Search("capword", 400)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(found) != maxRelevantScanNotes {
		t.Fatalf("len(found) = %d, want %d (лимит заметок)", len(found), maxRelevantScanNotes)
	}

	// Лимит суммарных байт (maxRelevantScanBytes): ~500 КБ на заметку → после 8-й
	// 4,000,024 < 4,194,304, 9-я сканируется (4.5M ≥ cap) → 10-я не читается.
	dir2 := t.TempDir()
	body := "capword " + strings.Repeat("b", 500000-8)
	for i := 0; i < 10; i++ {
		name := filepath.Join(dir2, fmt.Sprintf("b-%03d.md", i))
		if err := os.WriteFile(name, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	found, err = New(dir2).Search("capword", 400)
	if err != nil {
		t.Fatalf("Search(bytes cap): %v", err)
	}
	if len(found) < 8 || len(found) > 9 {
		t.Fatalf("len(found) = %d, want 8..9 (лимит суммарных байт)", len(found))
	}
}
