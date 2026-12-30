// Package knowledge — файловое хранилище заметок: <dir>/<id>.md с front matter (title/tags/created/updated).
// Самодостаточно и переносимо между машинами, без индекса.
package knowledge

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"ares/internal/fsutil"
	"ares/internal/i18n"
)

// Note — заметка хранилища знаний.
type Note struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Tags    []string `json:"tags"`
	Created string   `json:"created"`
	Updated string   `json:"updated"`
	Content string   `json:"content"`
}

// Meta — заметка без содержимого (для списка).
type Meta struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Tags    []string `json:"tags"`
	Created string   `json:"created"`
	Updated string   `json:"updated"`
}

// WriteInput — входные данные для записи заметки.
type WriteInput struct {
	ID      string
	Title   string
	Content string
	Tags    []string
}

var idRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
var nonSlugRe = regexp.MustCompile(`[^a-z0-9_-]+`)
var multiDashRe = regexp.MustCompile(`-+`)
var spaceRe = regexp.MustCompile(`\s+`)

// Slugify превращает строку в безопасный id заметки (a-z0-9_-). Для не-латиницы может вернуть пустую строку.
func Slugify(text string) string {
	s := strings.ToLower(text)
	s = nonSlugRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > 64 {
		s = s[:64]
	}
	s = strings.TrimRight(s, "-")
	return s
}

func oneLine(value string) string {
	return strings.TrimSpace(spaceRe.ReplaceAllString(value, " "))
}

func parseNote(id, raw string) Note {
	text := strings.ReplaceAll(raw, "\r\n", "\n")
	fallback := Note{ID: id, Title: id, Tags: []string{}, Content: strings.TrimSpace(text)}
	if !strings.HasPrefix(text, "---\n") {
		return fallback
	}
	end := strings.Index(text[4:], "\n---")
	if end == -1 {
		return fallback
	}
	end += 4
	header := text[4:end]
	afterHeader := strings.TrimLeft(text[end+4:], "\n")
	note := fallback
	note.Content = strings.TrimRight(afterHeader, " \t\r\n")
	for _, line := range strings.Split(header, "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.TrimSpace(value)
		switch key {
		case "title":
			if value != "" {
				note.Title = value
			} else {
				note.Title = id
			}
		case "tags":
			note.Tags = []string{}
			if value != "" {
				for _, tag := range strings.Split(value, ",") {
					if t := strings.TrimSpace(tag); t != "" {
						note.Tags = append(note.Tags, t)
					}
				}
			}
		case "created":
			note.Created = value
		case "updated":
			note.Updated = value
		}
	}
	return note
}

func serializeNote(note Note) string {
	return strings.Join([]string{
		"---",
		"title: " + oneLine(note.Title),
		"tags: " + strings.Join(note.Tags, ", "),
		"created: " + note.Created,
		"updated: " + note.Updated,
		"---",
		"",
		note.Content,
		"",
	}, "\n")
}

// dirLocks — общие мьютексы по каталогу знаний: все экземпляры Store для одного
// каталога (каждый вызов создаёт New(dir) заново) сериализуют операции между собой.
var dirLocks sync.Map // map[string]*sync.Mutex

func mutexForDir(dir string) *sync.Mutex {
	key := filepath.Clean(dir)
	if abs, err := filepath.Abs(key); err == nil {
		key = filepath.Clean(abs)
	}
	if runtime.GOOS == "windows" {
		key = strings.ToLower(key)
	}
	actual, _ := dirLocks.LoadOrStore(key, &sync.Mutex{})
	return actual.(*sync.Mutex)
}

// knowledgeLockTimeout — сколько Write ждёт освобождения межпроцессного knowledge.lock.
const knowledgeLockTimeout = 30 * time.Second

// maxNoteBytes — предел размера файла заметки: согласован с maxRelevantSingleFileBytes,
// чтобы заметка, записанная через Write, всегда попадала в авто-контекст по размеру.
const maxNoteBytes = 1 << 20

// Store — файловое хранилище заметок. Операции сериализуются общим для каталога
// процессным мьютексом; Write дополнительно берёт межпроцессный OS-лок каталога
// (генерация auto-id и read-modify-write Created не должны гоняться между процессами).
type Store struct {
	Dir string
}

// New создаёт хранилище в каталоге dir.
func New(dir string) *Store {
	return &Store{Dir: dir}
}

// lock возвращает общий для каталога процессный мьютекс (не кэшируется в Store:
// поле Dir экспортировано и может меняться).
func (s *Store) lock() *sync.Mutex {
	return mutexForDir(s.Dir)
}

// acquireDirWriteLock берёт межпроцессный OS-лок <dir>/locks/knowledge.lock.
// Вызывается строго после s.lock().Lock(); lock-файл намеренно не удаляется.
func acquireDirWriteLock(dir string) (func(), error) {
	return fsutil.AcquireFileLock(filepath.Join(dir, "locks", "knowledge.lock"), knowledgeLockTimeout)
}

func knowledgeLockError(dir string, err error) error {
	if errors.Is(err, fsutil.ErrFileLockTimeout) {
		return fmt.Errorf("%s: %w", i18n.T(i18n.Lang(), "knowledge.error.lockTimeout", dir, knowledgeLockTimeout), err)
	}
	return fmt.Errorf("%s: %w", i18n.T(i18n.Lang(), "knowledge.error.lock", dir), err)
}

func (s *Store) file(id string) (string, error) {
	if !idRe.MatchString(id) {
		return "", fmt.Errorf("Некорректный id заметки: %q (допустимы a-z, 0-9, -, _)", id)
	}
	return filepath.Join(s.Dir, id+".md"), nil
}

func (s *Store) readFile(id string) (*Note, error) {
	path, err := s.file(id)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	note := parseNote(id, string(raw))
	return &note, nil
}

func (s *Store) ids() ([]string, error) {
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".md") {
			continue
		}
		id := strings.TrimSuffix(name, ".md")
		if idRe.MatchString(id) {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func nowStamp() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}

// Write создаёт или обновляет заметку.
// Явный id валидируется как есть (без переслагивания); без id — генерируется из title с уникализацией.
// Размер заметки ограничен maxNoteBytes (1 MiB): слишком большая заметка отклоняется ошибкой
// knowledge.error.noteTooLarge без записи на диск и без молчаливой обрезки.
func (s *Store) Write(input WriteInput) (Note, error) {
	title := oneLine(input.Title)
	if title == "" {
		return Note{}, errors.New("knowledge_write: требуется title")
	}
	if len(input.Content) > maxNoteBytes {
		return Note{}, fmt.Errorf("%s", i18n.T(i18n.Lang(), "knowledge.error.noteTooLarge", len(input.Content), maxNoteBytes))
	}
	tags := make([]string, 0, len(input.Tags))
	for _, tag := range input.Tags {
		if t := oneLine(tag); t != "" {
			tags = append(tags, t)
		}
	}

	var id string
	explicit := strings.TrimSpace(input.ID) != ""
	if explicit {
		id = strings.TrimSpace(input.ID)
		if !idRe.MatchString(id) {
			return Note{}, fmt.Errorf("knowledge_write: некорректный id %q (допустимы a-z, 0-9, -, _)", input.ID)
		}
	}

	// Порядок захвата: сначала процессный мьютекс каталога, потом межпроцессный OS-лок.
	lock := s.lock()
	lock.Lock()
	defer lock.Unlock()
	release, err := acquireDirWriteLock(s.Dir)
	if err != nil {
		return Note{}, knowledgeLockError(s.Dir, err)
	}
	defer release()

	now := nowStamp()
	if !explicit {
		base := Slugify(title)
		if base == "" {
			base = "note-" + fsutil.RandomHex(6)
		}
		id = base
		for {
			if _, err := os.Stat(filepath.Join(s.Dir, id+".md")); errors.Is(err, os.ErrNotExist) {
				break
			} else if err != nil && !errors.Is(err, os.ErrNotExist) {
				return Note{}, err
			}
			stem := base
			if len(stem) > 59 {
				stem = stem[:59]
			}
			id = stem + "-" + fsutil.RandomHex(2)
		}
	}
	if !idRe.MatchString(id) {
		return Note{}, fmt.Errorf("knowledge_write: некорректный id %q", id)
	}

	existing, err := s.readFile(id)
	if err != nil {
		return Note{}, err
	}
	note := Note{ID: id, Title: title, Tags: tags, Content: input.Content, Updated: now}
	if len(note.Tags) == 0 {
		note.Tags = []string{}
	}
	if existing != nil {
		note.Created = existing.Created
	}
	if note.Created == "" {
		note.Created = now
	}
	data := []byte(serializeNote(note))
	if len(data) > maxNoteBytes {
		return Note{}, fmt.Errorf("%s", i18n.T(i18n.Lang(), "knowledge.error.noteTooLarge", len(data), maxNoteBytes))
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return Note{}, err
	}
	path := filepath.Join(s.Dir, id+".md")
	if err := fsutil.WriteFileAtomic(path, data, 0o644); err != nil {
		return Note{}, err
	}
	return note, nil
}

// Read читает заметку по id; nil, если её нет.
func (s *Store) Read(id string) (*Note, error) {
	lock := s.lock()
	lock.Lock()
	defer lock.Unlock()
	return s.readFile(id)
}

// List возвращает метаданные всех заметок, недавно обновлённые первыми.
func (s *Store) List() ([]Meta, error) {
	lock := s.lock()
	lock.Lock()
	defer lock.Unlock()
	ids, err := s.ids()
	if err != nil {
		return nil, err
	}
	notes := make([]Meta, 0, len(ids))
	for _, id := range ids {
		note, err := s.readFile(id)
		if err != nil || note == nil {
			continue
		}
		notes = append(notes, Meta{ID: note.ID, Title: note.Title, Tags: note.Tags, Created: note.Created, Updated: note.Updated})
	}
	sort.SliceStable(notes, func(i, j int) bool {
		if notes[i].Updated != notes[j].Updated {
			return notes[i].Updated > notes[j].Updated
		}
		return notes[i].ID < notes[j].ID
	})
	return notes, nil
}

type scoredNote struct {
	note  Note
	score int
}

// Search ищет без учёта регистра по заголовку, тегам и тексту. Все слова запроса должны найтись.
// Применяет те же капы, что SearchRelevant: пропускает до чтения файлы больше maxNoteBytes,
// symlink и не-обычные файлы (os.Lstat), останавливается после maxRelevantScanNotes заметок
// или maxRelevantScanBytes суммарного текста.
func (s *Store) Search(query string, limit int) ([]Note, error) {
	lock := s.lock()
	lock.Lock()
	defer lock.Unlock()
	terms := strings.Fields(strings.ToLower(query))
	if len(terms) == 0 {
		return nil, nil
	}
	if limit < 1 {
		limit = 1
	}
	ids, err := s.ids()
	if err != nil {
		return nil, err
	}
	scored := make([]scoredNote, 0)
	scanned := 0
	scannedBytes := 0
	for _, id := range ids {
		if scanned >= maxRelevantScanNotes || scannedBytes >= maxRelevantScanBytes {
			break
		}
		path, perr := s.file(id)
		if perr != nil {
			continue
		}
		fi, lerr := os.Lstat(path)
		if lerr != nil {
			continue
		}
		if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() || fi.Size() > maxNoteBytes {
			continue
		}
		note, err := s.readFile(id)
		if err != nil || note == nil {
			continue
		}
		scanned++
		scannedBytes += len(note.Content) + len(note.Title)
		title := strings.ToLower(note.Title)
		tags := strings.ToLower(strings.Join(note.Tags, " "))
		content := strings.ToLower(note.Content)
		haystack := title + "\n" + tags + "\n" + content
		allFound := true
		for _, term := range terms {
			if !strings.Contains(haystack, term) {
				allFound = false
				break
			}
		}
		if !allFound {
			continue
		}
		score := 0
		for _, term := range terms {
			if strings.Contains(title, term) {
				score += 10
			}
			if strings.Contains(tags, term) {
				score += 5
			}
			score += strings.Count(content, term)
		}
		scored = append(scored, scoredNote{note: *note, score: score})
	}
	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		if scored[i].note.Updated != scored[j].note.Updated {
			return scored[i].note.Updated > scored[j].note.Updated
		}
		return scored[i].note.ID < scored[j].note.ID
	})
	if len(scored) > limit {
		scored = scored[:limit]
	}
	out := make([]Note, len(scored))
	for i, item := range scored {
		out[i] = item.note
	}
	return out, nil
}
