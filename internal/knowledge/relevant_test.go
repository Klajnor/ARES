package knowledge

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func seedRelevantNotes(t *testing.T) (*Store, map[string]Note) {
	t.Helper()
	s := New(t.TempDir())
	notes := map[string]Note{}
	inputs := []WriteInput{
		{
			ID:    "alibaba-proxy",
			Title: "Настройка прокси alibaba и ключи доступа",
			Tags:  []string{"alibaba", "proxy"},
			Content: "Настройка подключения к прокси alibaba: endpoint и заголовки запроса. " +
				"Секрет proxytoken лежит в proxytoken.env, без proxytoken доступа нет.",
		},
		{
			ID:      "coffee-recipe",
			Title:   "Рецепт кофе с молоком дома",
			Tags:    []string{"coffee"},
			Content: "зерно помол вода молоко кофе",
		},
		{
			ID:      "release-rules",
			Title:   "Правила релизов GitHub",
			Tags:    []string{"release", "github"},
			Content: "Теги версия changelog push main merge релиз",
		},
		{
			ID:      "coffee-long",
			Title:   "Длинная заметка про кофе",
			Content: strings.Repeat("кофе молоко вкусный напиток ", 900),
		},
	}
	for _, in := range inputs {
		note, err := s.Write(in)
		if err != nil {
			t.Fatalf("Write(%s): %v", in.ID, err)
		}
		notes[in.ID] = note
	}
	return s, notes
}

func TestRelevantTokensStopWordsAndSmallTalk(t *testing.T) {
	for _, q := range []string{"привет как дела", "здравствуйте, спасибо", "hello how are you", "hi thanks", ""} {
		if got := relevantTokens(q); len(got) != 0 {
			t.Errorf("relevantTokens(%q) = %v, want пусто (стоп-слова/бытовые)", q, got)
		}
	}
	got := relevantTokens("Alibaba, PROXYTOKEN и API!")
	if strings.Join(got, ",") != "alibaba,proxytoken,api" {
		t.Errorf("relevantTokens = %v, want [alibaba proxytoken api]", got)
	}
}

func TestSearchRelevantAlibabaQuery(t *testing.T) {
	s, notes := seedRelevantNotes(t)
	res, err := s.SearchRelevant("alibaba proxytoken настройка подключения", 3)
	if err != nil {
		t.Fatalf("SearchRelevant: %v", err)
	}
	if len(res) == 0 {
		t.Fatal("SearchRelevant вернул пусто, ожидалась заметка про alibaba")
	}
	if res[0].ID != notes["alibaba-proxy"].ID {
		t.Errorf("первая заметка = %q, want %q", res[0].ID, notes["alibaba-proxy"].ID)
	}
	for _, n := range res {
		if n.ID == "coffee-recipe" || n.ID == "release-rules" || n.ID == "coffee-long" {
			t.Errorf("в выдаче нерелевантная заметка %q", n.ID)
		}
	}
	// Глубокая копия Tags: мутация результата не меняет исходную заметку.
	if len(res[0].Tags) > 0 {
		res[0].Tags[0] = "mutated"
	}
	again, err := s.SearchRelevant("alibaba proxytoken", 3)
	if err != nil || len(again) == 0 {
		t.Fatalf("повторный SearchRelevant: %v / %v", again, err)
	}
	if again[0].Tags[0] == "mutated" {
		t.Errorf("SearchRelevant вернул общий слайс Tags (нужна копия)")
	}
}

func TestSearchRelevantSmallTalkEmpty(t *testing.T) {
	s, _ := seedRelevantNotes(t)
	for _, q := range []string{"привет как дела", "здравствуйте, спасибо", "hello how are you", "hi thanks"} {
		res, err := s.SearchRelevant(q, 3)
		if err != nil {
			t.Fatalf("SearchRelevant(%q): %v", q, err)
		}
		if len(res) != 0 {
			t.Errorf("SearchRelevant(%q) = %d заметок, want 0", q, len(res))
		}
	}
}

// TestSearchRelevantSingleTokenThreshold: одиночное короткое слово (кофе, 4 руны) не
// принимается; одиночный длинный термин (proxytoken, ≥6 рун и повтор ≥2) — принимается.
func TestSearchRelevantSingleTokenThreshold(t *testing.T) {
	s, notes := seedRelevantNotes(t)
	res, err := s.SearchRelevant("кофе расскажи подробнее историю напитка", 3)
	if err != nil {
		t.Fatalf("SearchRelevant: %v", err)
	}
	if len(res) != 0 {
		t.Errorf("одиночное короткое совпадение не должно приниматься: %+v", res)
	}
	res, err = s.SearchRelevant("proxytoken", 3)
	if err != nil {
		t.Fatalf("SearchRelevant: %v", err)
	}
	if len(res) == 0 || res[0].ID != notes["alibaba-proxy"].ID {
		t.Errorf("длинный одиночный термин proxytoken должен найти alibaba-proxy: %+v", res)
	}
}

func TestSearchRelevantMaxNotesLimit(t *testing.T) {
	s, _ := seedRelevantNotes(t)
	if _, err := s.Write(WriteInput{ID: "alibaba-second", Title: "Alibaba proxytoken", Tags: []string{"alibaba", "proxytoken"}, Content: "alibaba proxytoken second"}); err != nil {
		t.Fatal(err)
	}
	res, err := s.SearchRelevant("alibaba proxytoken", 1)
	if err != nil {
		t.Fatalf("SearchRelevant: %v", err)
	}
	if len(res) != 1 {
		t.Errorf("maxNotes=1: получено %d заметок, want 1", len(res))
	}
	resAll, err := s.SearchRelevant("alibaba proxytoken", 10)
	if err != nil {
		t.Fatalf("SearchRelevant: %v", err)
	}
	if len(resAll) < 2 {
		t.Errorf("ожидались обе заметки про alibaba/proxytoken, получено %d", len(resAll))
	}
}

func TestSearchRelevantMissingDirNotCreated(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "missing-kb")
	res, err := New(dir).SearchRelevant("alibaba proxytoken", 3)
	if err != nil || len(res) != 0 {
		t.Fatalf("SearchRelevant(missing dir) = %+v, %v; want nil, nil", res, err)
	}
	if _, statErr := os.Stat(dir); !os.IsNotExist(statErr) {
		t.Errorf("SearchRelevant не должен создавать каталог знаний (stat err=%v)", statErr)
	}
}

func TestSearchRelevantCorruptAndMissingFiles(t *testing.T) {
	s, notes := seedRelevantNotes(t)
	dir := s.Dir
	if err := os.WriteFile(filepath.Join(dir, "broken.md"), []byte("не front matter {{{ мусор"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "sub.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, notes["release-rules"].ID+".md")); err != nil {
		t.Fatal(err)
	}
	res, err := s.SearchRelevant("alibaba proxytoken", 3)
	if err != nil {
		t.Fatalf("SearchRelevant с битым/удалённым файлом: %v", err)
	}
	if len(res) == 0 || res[0].ID != notes["alibaba-proxy"].ID {
		t.Errorf("битый/удалённый файл не должен ронять поиск: %+v", res)
	}
	empty := New(filepath.Join(t.TempDir(), "empty"))
	if err := os.MkdirAll(empty.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if res, err := empty.SearchRelevant("alibaba proxytoken", 3); err != nil || len(res) != 0 {
		t.Errorf("пустая папка: %+v, %v; want nil, nil", res, err)
	}
	if res, err := s.SearchRelevant("alibaba proxytoken", 0); err != nil || len(res) != 0 {
		t.Errorf("maxNotes=0: %+v, %v; want nil, nil", res, err)
	}
	var nilStore *Store
	if res, err := nilStore.SearchRelevant("alibaba", 3); err != nil || len(res) != 0 {
		t.Errorf("nil Store: %+v, %v; want nil, nil", res, err)
	}
}

// TestSearchRelevantSkipsHugeAndSymlinkFiles: файл заметки больше 1 MiB
// (maxRelevantSingleFileBytes) и symlink пропускаются до чтения в память и не
// попадают в выдачу, даже если в их начале есть все термины запроса.
func TestSearchRelevantSkipsHugeAndSymlinkFiles(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	small, err := s.Write(WriteInput{
		ID:      "n-small",
		Title:   "Alibaba proxytoken",
		Tags:    []string{"alibaba", "proxytoken"},
		Content: "alibaba proxytoken small note",
	})
	if err != nil {
		t.Fatalf("Write(nSmall): %v", err)
	}
	// 2 MiB (> 1 MiB), в начале — все термины запроса: если бы файл прочитали, он бы победил.
	huge := []byte("alibaba proxytoken alibaba proxytoken\n" + strings.Repeat("alibaba proxytoken ", 2<<16))
	if len(huge) <= 2<<20 {
		huge = append(huge, []byte(strings.Repeat("x", 2<<20-len(huge)+1))...)
	}
	if err := os.WriteFile(filepath.Join(dir, "huge-note.md"), huge, 0o644); err != nil {
		t.Fatalf("WriteFile(huge): %v", err)
	}
	// Symlink (если ОС позволяет создать без прав администратора) — тоже пропускается.
	target := filepath.Join(t.TempDir(), "outside-note.md")
	if err := os.WriteFile(target, []byte("alibaba proxytoken symlink target"), 0o644); err == nil {
		if err := os.Symlink(target, filepath.Join(dir, "link-note.md")); err == nil {
			res, err := s.SearchRelevant("alibaba proxytoken", 10)
			if err != nil {
				t.Fatalf("SearchRelevant: %v", err)
			}
			for _, n := range res {
				if n.ID == "link-note" {
					t.Errorf("symlink-заметка не должна попадать в выдачу: %+v", res)
				}
			}
		}
	}
	res, err := s.SearchRelevant("alibaba proxytoken", 5)
	if err != nil {
		t.Fatalf("SearchRelevant: %v", err)
	}
	if len(res) != 1 || res[0].ID != small.ID {
		t.Fatalf("SearchRelevant = %+v, want ровно [n-small] (huge-note.md > 1 MiB пропущен)", res)
	}
}

// TestSearchRelevantCtx: отменённый ctx прерывает скан и возвращает ошибку ctx (без
// частичного результата); живой/nil ctx работает как SearchRelevant.
func TestSearchRelevantCtx(t *testing.T) {
	s, _ := seedRelevantNotes(t)

	// (1) отменённый ctx → context.Canceled, nil-результат
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	res, err := s.SearchRelevantCtx(canceled, "alibaba proxytoken", 3)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("SearchRelevantCtx(canceled) err = %v, want context.Canceled", err)
	}
	if res != nil {
		t.Errorf("SearchRelevantCtx(canceled) вернул частичный результат: %+v", res)
	}

	// (2) живой ctx даёт тот же результат, что SearchRelevant
	want, err := s.SearchRelevant("alibaba proxytoken настройка", 3)
	if err != nil {
		t.Fatalf("SearchRelevant: %v", err)
	}
	got, err := s.SearchRelevantCtx(context.Background(), "alibaba proxytoken настройка", 3)
	if err != nil {
		t.Fatalf("SearchRelevantCtx(Background): %v", err)
	}
	if len(got) != len(want) {
		t.Fatalf("SearchRelevantCtx = %d заметок, SearchRelevant = %d", len(got), len(want))
	}
	for i := range got {
		if got[i].ID != want[i].ID {
			t.Errorf("порядок/выдача [%d]: %q != %q", i, got[i].ID, want[i].ID)
		}
	}

	// (3) nil ctx → Background, работает без паники
	if res, err := s.SearchRelevantCtx(nil, "alibaba proxytoken", 3); err != nil || len(res) == 0 {
		t.Errorf("SearchRelevantCtx(nil) = %+v, %v; want непустой результат", res, err)
	}

	// (4) истёкший deadline → ошибка ctx (дедлайн в прошлом — детерминированно, без Sleep)
	expired, cancelExpired := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancelExpired()
	if res, err := s.SearchRelevantCtx(expired, "alibaba proxytoken", 3); !errors.Is(err, context.DeadlineExceeded) || res != nil {
		t.Errorf("SearchRelevantCtx(expired) = %+v, %v; want nil, context.DeadlineExceeded", res, err)
	}
}
