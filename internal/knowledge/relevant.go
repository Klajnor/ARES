package knowledge

import (
	"context"
	"math"
	"os"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Защитные капы локального отбора релевантных заметок (без сети и эмбеддингов):
// не больше 300 заметок и 4 MiB индексируемого текста на один запрос; одна заметка
// больше 1 MiB (и symlink/не-обычный файл) пропускается до чтения в память.
const (
	maxRelevantScanNotes       = 300
	maxRelevantScanBytes       = 4 << 20
	maxRelevantSingleFileBytes = maxNoteBytes
	bm25K1                     = 1.5
	bm25B                      = 0.75
)

func makeStopSet(words []string) map[string]bool {
	set := make(map[string]bool, len(words))
	for _, w := range words {
		set[w] = true
	}
	return set
}

// relevantStopWords — служебные слова и бытовые приветствия RU+EN: они не считаются
// совпадениями (чтобы «привет как дела» не находил случайных заметок). Технические
// термины (api, key, token, git, http, json, файл и т.п.) сюда намеренно не входят.
var relevantStopWords = makeStopSet([]string{
	// EN
	"a", "an", "the", "and", "or", "but", "if", "then", "else", "for", "while", "of",
	"to", "in", "on", "at", "by", "with", "from", "into", "over", "under", "about",
	"is", "are", "was", "were", "be", "been", "being", "do", "does", "did", "have",
	"has", "had", "i", "you", "he", "she", "it", "we", "they", "me", "him", "her",
	"us", "them", "my", "your", "our", "their", "this", "that", "these", "those",
	"what", "which", "who", "when", "where", "why", "how", "can", "could", "should",
	"would", "will", "please", "hello", "hi", "hey", "thanks", "thank", "ok", "okay",
	"yes", "no", "sure",
	// RU
	"и", "или", "но", "а", "если", "то", "для", "что", "как", "когда", "где", "зачем",
	"почему", "в", "во", "на", "с", "со", "по", "из", "за", "от", "до", "у", "о",
	"об", "обо", "над", "под", "при", "через", "между", "не", "ни", "да", "нет",
	"ли", "бы", "же", "мы", "вы", "я", "ты", "он", "она", "оно", "они", "меня",
	"мне", "тебя", "тебе", "нас", "вам", "его", "её", "их", "наш", "ваш", "мой",
	"твой", "этот", "эта", "это", "эти", "тот", "та", "те", "быть", "есть", "был",
	"была", "были", "можно", "нужно", "надо", "привет", "здравствуй", "здравствуйте",
	"спасибо", "благодарю", "пожалуйста", "дела", "добрый", "хорошо", "ладно",
})

// relevantTokens разбивает текст на содержательные токены: нижний регистр, последовательности
// букв/цифр Unicode, длина ≥2 рун, без стоп-слов.
func relevantTokens(text string) []string {
	fields := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	out := make([]string, 0, len(fields))
	for _, tok := range fields {
		if utf8.RuneCountInString(tok) < 2 || relevantStopWords[tok] {
			continue
		}
		out = append(out, tok)
	}
	return out
}

// relDoc — проиндексированный кандидат: частоты терминов и число содержательных токенов.
type relDoc struct {
	note     Note
	tf       map[string]int
	titleSet map[string]bool
	tokCount int
}

type relHit struct {
	note  Note
	score float64
}

// SearchRelevant — локальный лексический отбор релевантных заметок (BM25-lite по
// Title+Tags+Content) для авто-памяти системного промпта. Без сети и эмбеддингов.
// Несуществующая/пустая папка знаний даёт пустой результат и не создаёт каталог.
func (s *Store) SearchRelevant(query string, maxNotes int) ([]Note, error) {
	return s.SearchRelevantCtx(context.Background(), query, maxNotes)
}

// SearchRelevantCtx — SearchRelevant с контекстом: отмена прерывает скан заметок
// и возвращает ошибку ctx (частичный результат не возвращается).
func (s *Store) SearchRelevantCtx(ctx context.Context, query string, maxNotes int) ([]Note, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if s == nil || maxNotes <= 0 {
		return nil, nil
	}
	if maxNotes > 10 {
		maxNotes = 10
	}
	all := relevantTokens(query)
	if len(all) == 0 {
		return nil, nil
	}
	// Уникальные термины запроса в порядке первого появления.
	seen := make(map[string]bool, len(all))
	terms := make([]string, 0, len(all))
	for _, t := range all {
		if seen[t] {
			continue
		}
		seen[t] = true
		terms = append(terms, t)
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	lock := s.lock()
	lock.Lock()
	defer lock.Unlock()
	ids, err := s.ids()
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	docs := make([]relDoc, 0, len(ids))
	scannedBytes := 0
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if len(docs) >= maxRelevantScanNotes || scannedBytes >= maxRelevantScanBytes {
			break
		}
		// Per-file кап до чтения: гигантский файл и symlink/не-обычный файл не читаются в память.
		path, perr := s.file(id)
		if perr != nil {
			continue
		}
		fi, lerr := os.Lstat(path)
		if lerr != nil {
			continue
		}
		if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() || fi.Size() > maxRelevantSingleFileBytes {
			continue
		}
		note, rerr := s.readFile(id)
		if rerr != nil || note == nil {
			continue
		}
		scannedBytes += len(note.Content) + len(note.Title)
		toks := relevantTokens(note.Title + "\n" + strings.Join(note.Tags, " ") + "\n" + note.Content)
		tf := make(map[string]int)
		for _, t := range toks {
			tf[t]++
		}
		titleSet := make(map[string]bool)
		for _, t := range relevantTokens(note.Title) {
			titleSet[t] = true
		}
		docs = append(docs, relDoc{note: *note, tf: tf, titleSet: titleSet, tokCount: len(toks)})
	}
	// Финальная проверка ctx после скана: если отмена/дедлайн истекли во время чтения
	// заметок, частичный результат не возвращается (детерминированно, без гонки с таймером).
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(docs) == 0 {
		return nil, nil
	}
	sumLen := 0
	for i := range docs {
		sumLen += docs[i].tokCount
	}
	if sumLen == 0 {
		return nil, nil
	}
	avgLen := float64(sumLen) / float64(len(docs))
	df := make(map[string]int, len(terms))
	for i := range docs {
		for _, term := range terms {
			if docs[i].tf[term] > 0 {
				df[term]++
			}
		}
	}
	n := float64(len(docs))
	got := make([]relHit, 0, len(docs))
	for i := range docs {
		d := &docs[i]
		matched := 0
		score := 0.0
		soleTerm := ""
		for _, term := range terms {
			tfVal := d.tf[term]
			if tfVal <= 0 {
				continue
			}
			matched++
			soleTerm = term
			idf := math.Log(1.0 + (n-float64(df[term])+0.5)/(float64(df[term])+0.5))
			norm := float64(tfVal) * (bm25K1 + 1) / (float64(tfVal) + bm25K1*(1-bm25B+bm25B*float64(d.tokCount)/avgLen))
			score += idf * norm
		}
		if matched == 0 {
			continue
		}
		// Анти-шумовой порог: нужно ≥2 разных содержательных токена запроса. Одиночное
		// совпадение допускается только для длинного специфичного термина/идентификатора
		// (≥6 рун), подтверждённого заголовком или повтором (≥2) в тексте заметки — чтобы
		// случайное одно общее слово из длинного вопроса не притаскивало нерелевантную заметку.
		if matched < 2 {
			if utf8.RuneCountInString(soleTerm) < 6 || (!d.titleSet[soleTerm] && d.tf[soleTerm] < 2) {
				continue
			}
		}
		got = append(got, relHit{note: d.note, score: score})
	}
	if len(got) == 0 {
		return nil, nil
	}
	sort.SliceStable(got, func(i, j int) bool { return got[i].score > got[j].score })
	if len(got) > maxNotes {
		got = got[:maxNotes]
	}
	res := make([]Note, 0, len(got))
	for _, h := range got {
		note := h.note
		note.Tags = append([]string(nil), note.Tags...)
		res = append(res, note)
	}
	return res, nil
}
