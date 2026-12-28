package agent

import (
	"strings"
	"unicode/utf8"

	"ares/internal/fsutil"
	"ares/internal/i18n"
	"ares/internal/knowledge"
	"ares/internal/security"
)

// Параметры авто-памяти <knowledge-context>: не больше 3 заметок, весь блок ≤1500 рун,
// заметка с фрагментом короче 80 рун не втискивается.
const (
	knowledgeContextMaxNotes        = 3
	knowledgeContextMaxRunes        = 1500
	knowledgeContextMinSnippetRunes = 80
)

// buildKnowledgeContextBlock собирает справочный блок <knowledge-context> для системного
// промпта текущего хода. Текст заметок санитизируется: вырезаются служебные теги блока
// (никаких ранних закрытий) и маскируются секреты (security.Redact).
func buildKnowledgeContextBlock(notes []knowledge.Note, lang string, maxRunes int) string {
	if len(notes) == 0 || maxRunes < 100 {
		return ""
	}
	cleanText := func(s string) string {
		s = strings.ReplaceAll(s, "\r\n", "\n")
		s = strings.ReplaceAll(s, "</knowledge-context>", "")
		s = strings.ReplaceAll(s, "<knowledge-context>", "")
		return security.Redact(s)
	}
	const closing = "\n</knowledge-context>"
	header := "<knowledge-context>\n" + i18n.T(i18n.Normalize(lang), "agent.knowledgeContextHeader")
	var b strings.Builder
	b.WriteString(header)
	usedRunes := utf8.RuneCountInString(header)
	closingRunes := utf8.RuneCountInString(closing)
	addedNotes := 0
	limit := len(notes)
	if limit > knowledgeContextMaxNotes {
		limit = knowledgeContextMaxNotes
	}
	for i := 0; i < limit; i++ {
		note := notes[i]
		title := cleanText(note.Title)
		title = strings.TrimSpace(strings.ReplaceAll(title, "\n", " "))
		if title == "" {
			title = strings.TrimSpace(note.ID)
		}
		if title == "" {
			continue
		}
		title = fsutil.CutRunes(title, 120)
		// titleBlock включает разделитель перед заголовком и перевод строки после — все
		// разделители учтены в бюджете рун до подбора фрагмента.
		titleBlock := "\n\n### " + title + "\n"
		rem := maxRunes - usedRunes - closingRunes - utf8.RuneCountInString(titleBlock)
		if rem < knowledgeContextMinSnippetRunes {
			// Эта заметка не влезает по остатку бюджета — проверяем следующего кандидата
			// (у него может быть короткий заголовок и он поместится).
			continue
		}
		snippet := fsutil.CutRunes(cleanText(note.Content), rem)
		if strings.TrimSpace(snippet) == "" {
			continue
		}
		b.WriteString(titleBlock)
		b.WriteString(snippet)
		usedRunes += utf8.RuneCountInString(titleBlock) + utf8.RuneCountInString(snippet)
		addedNotes++
	}
	if addedNotes == 0 {
		return ""
	}
	out := b.String() + closing
	if utf8.RuneCountInString(out) > maxRunes {
		// Страховка: жёсткий лимит рун с сохранением закрывающего тега.
		return fsutil.CutRunes(b.String(), maxRunes-closingRunes) + closing
	}
	return out
}
