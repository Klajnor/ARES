package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"ares/internal/config"
	"ares/internal/fsutil"
	"ares/internal/i18n"
	"ares/internal/llm"
	"ares/internal/storage"
)

// CompactionResult — итог сжатия истории сессии.
type CompactionResult struct {
	Summary         string
	TokensBefore    int
	TokensAfter     int
	RemovedMessages int
	KeptMessages    int
	FirstKeptID     string
}

// Ограничения сериализации старого контекста для запроса резюме.
const (
	compactionMsgRunes     = 4000
	compactionSummaryRunes = 8000
	compactionTotalRunes   = 60000
)

// estimateTextTokens — грубая stdlib-эвристика токенов без tiktoken (намеренно приближённая,
// для порогов авто-компакции и бюджетов): чистый ASCII — ровно (len+3)/4 (≈4 символа/токен,
// как раньше); CJK и эмодзи ≈1 токен/символ; прочий non-ASCII (кириллица и т.п.) ≈0.6
// токена/символ — иначе русский текст занижался в ~2.4 раза и компакция срабатывала поздно.
func estimateTextTokens(s string) int {
	if s == "" {
		return 0
	}
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return estimateNonASCIITokens(s)
		}
	}
	return (len(s) + 3) / 4
}

// estimateNonASCIITokens считает токены строки с не-ASCII рунами: ASCII-часть по прежней
// формуле, остальное — в десятых долях токена (CJK/эмодзи 10, прочий non-ASCII 6).
func estimateNonASCIITokens(s string) int {
	ascii, tenths := 0, 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		switch {
		case r < utf8.RuneSelf:
			ascii++
		case unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) ||
			unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r) ||
			(r >= 0x1F300 && r <= 0x1FAFF):
			tenths += 10
		default:
			tenths += 6
		}
	}
	return (ascii+3)/4 + (tenths+5)/10
}

// estimateMessageTokens — оценка токенов сообщения (4 на служебные поля + текст/вызовы/результаты
// + RawContent: thinking/контент-блоки Anthropic реально уходят в следующий запрос API; Content
// сериализуется отдельно и в RawContent не дублируется).
func estimateMessageTokens(m llm.Message) int {
	total := 4 + estimateTextTokens(m.Content) + estimateTextTokens(m.Name) + estimateTextTokens(string(m.RawContent))
	for _, call := range m.ToolCalls {
		total += estimateTextTokens(call.Function.Name) + estimateTextTokens(call.Function.Arguments)
	}
	return total
}

// estimateToolDefsTokens — оценка токенов JSON-схем инструментов, отправляемых модели
// (name + description + parameters + 8 на обёртку type:function).
func estimateToolDefsTokens(defs []llm.ToolDefinition) int {
	total := 0
	for _, d := range defs {
		total += 8 + estimateTextTokens(d.Function.Name) + estimateTextTokens(d.Function.Description) + estimateTextTokens(string(d.Function.Parameters))
	}
	return total
}

// autoCompactThreshold — порог автокомпакции: window - CompactReserve (при неположительном —
// половина окна). Единая формула для maybeAutoCompact и межшаговой компакции в RunAgent-хуке.
func autoCompactThreshold(window, compactReserve int) int {
	threshold := window - compactReserve
	if threshold <= 0 {
		threshold = window / 2
	}
	return threshold
}

// estimateHistoryTokens — суммарная оценка токенов истории.
func estimateHistoryTokens(msgs []llm.Message) int {
	total := 0
	for _, m := range msgs {
		total += estimateMessageTokens(m)
	}
	return total
}

func isCompactionSummaryMessage(m llm.Message) bool {
	return m.Role == "user" && strings.HasPrefix(m.Content, storage.CompactionSummaryPrefix)
}

// visibleSummaryAndStart — индекс записи ветки, с которой начинается видимая история, индекс и
// сама последняя видимая compaction-запись: она отбрасывает всё до своего first_kept_id
// (или после себя при retain-none).
func visibleSummaryAndStart(branch []storage.Entry) (int, int, *storage.Entry) {
	for i := len(branch) - 1; i >= 0; i-- {
		e := branch[i]
		if e.Kind != "compaction" {
			continue
		}
		summary := &branch[i]
		if e.FirstKeptID == "" || e.FirstKeptID == e.ID {
			return i + 1, i, summary
		}
		for j := 0; j < i; j++ {
			if branch[j].ID == e.FirstKeptID {
				return j, i, summary
			}
		}
		return i + 1, i, summary
	}
	return 0, -1, nil
}

func formatMessageForSummary(m llm.Message, maxRunes int) string {
	var b strings.Builder
	b.WriteString("[" + m.Role + "]")
	if m.ToolCallID != "" {
		b.WriteString(" tool_call_id=" + m.ToolCallID)
	}
	b.WriteString(" ")
	b.WriteString(strings.TrimSpace(m.Content))
	for _, call := range m.ToolCalls {
		fmt.Fprintf(&b, "\n  tool_call %s(%s)", call.Function.Name, call.Function.Arguments)
	}
	return fsutil.CutRunes(b.String(), maxRunes)
}

// buildCompactionPrompt — системный и пользовательский промпт для сжатия старого контекста.
// Предыдущая видимая сводка резервирует бюджет и всегда попадает в промпт; остаток бюджета
// расходуется с конца (свежий старый контекст важнее), затем выводится по порядку.
func buildCompactionPrompt(lang, priorSummary string, entries []storage.Entry, instructions string) (string, string) {
	ru := i18n.Normalize(lang) == i18n.LangRU
	system := "You compress an agent conversation history. Preserve key decisions, facts, file paths, current state and open tasks; return only the summary text."
	if ru {
		system = "Ты сжимаешь историю диалога агента. Сохрани ключевые решения, факты, пути к файлам, текущее состояние и открытые задачи; верни только текст резюме."
	}
	priorChunk := ""
	if prior := strings.TrimSpace(priorSummary); prior != "" {
		priorChunk = fsutil.CutRunes("[summary] "+prior, compactionSummaryRunes)
	}
	var b strings.Builder
	remaining := compactionTotalRunes - utf8.RuneCountInString(priorChunk)
	if inst := strings.TrimSpace(instructions); inst != "" {
		chunk := fsutil.CutRunes(inst, remaining)
		remaining -= utf8.RuneCountInString(chunk)
		if ru {
			b.WriteString("Инструкции пользователя:\n" + chunk + "\n\n")
		} else {
			b.WriteString("User instructions:\n" + chunk + "\n\n")
		}
	}
	if ru {
		b.WriteString("Контекст для сжатия:\n")
	} else {
		b.WriteString("Context to summarize:\n")
	}
	if priorChunk != "" {
		b.WriteString(priorChunk)
		b.WriteString("\n")
	}
	chunks := make([]string, 0, len(entries))
	for i := len(entries) - 1; i >= 0 && remaining > 0; i-- {
		e := entries[i]
		var chunk string
		switch e.Kind {
		case "compaction":
			chunk = fsutil.CutRunes("[summary] "+e.Summary, compactionSummaryRunes)
		case "branch_summary":
			chunk = fsutil.CutRunes("[branch summary] "+e.Summary, compactionSummaryRunes)
		case "message":
			chunk = formatMessageForSummary(e.Message, compactionMsgRunes)
		default:
			continue
		}
		chunk = fsutil.CutRunes(chunk, remaining)
		remaining -= utf8.RuneCountInString(chunk)
		chunks = append(chunks, chunk)
	}
	for i := len(chunks) - 1; i >= 0; i-- {
		b.WriteString(chunks[i])
		b.WriteString("\n")
	}
	return system, b.String()
}

// CompactSession сжимает старую часть истории сессии в сводку (compaction-запись),
// сохраняя последние сообщения в пределах CompactKeepTokens.
func (s *AgentSystem) CompactSession(ctx context.Context, sessionID string, instructions string) (*CompactionResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if s.Config == nil || s.Storage == nil || s.Roles == nil {
		return nil, errors.New("AgentSystem не инициализирован (нужны Config, Roles и Storage)")
	}
	session, err := s.Storage.GetSession(sessionID)
	if err != nil {
		return nil, err
	}
	if session == nil {
		return nil, fmt.Errorf("сессия %q не найдена", sessionID)
	}
	role := RoleName(session.Role)
	roleCfg := s.Roles.Role(session.Role)
	if roleCfg == nil {
		return nil, fmt.Errorf("неизвестная роль %q (доступны: %s)", session.Role, strings.Join(s.Roles.Order, ", "))
	}
	history, err := s.Storage.GetMessages(sessionID)
	if err != nil {
		return nil, err
	}
	branch, err := s.Storage.GetBranchEntries(sessionID)
	if err != nil {
		return nil, err
	}

	keepTokens := s.Config.CompactKeepTokens
	if keepTokens <= 0 {
		keepTokens = config.DefaultCompactKeepTokens
	}
	start, summaryIdx, priorSummary := visibleSummaryAndStart(branch)
	// first_kept_id должен быть message-записью после предыдущей compaction-записи: иначе
	// проекция ветки теряет сохранённые сообщения, а старая сводка выпадает из истории.
	walkStart := start
	if summaryIdx >= 0 && summaryIdx+1 > walkStart {
		walkStart = summaryIdx + 1
	}

	cutIdx := -1
	acc := 0
	keptCount := 0
	for i := len(branch) - 1; i >= walkStart; i-- {
		if branch[i].Kind != "message" {
			continue
		}
		if keptCount > 0 && acc >= keepTokens {
			break
		}
		acc += estimateMessageTokens(branch[i].Message)
		keptCount++
		cutIdx = i
	}
	if cutIdx < 0 {
		return nil, errors.New("нечего сжимать: история слишком короткая")
	}
	// Целостность first_kept_id: сохранённая история не должна начинаться с role:"tool" без
	// предшествующего assistant с tool_calls (иначе OpenAI/Anthropic 400 или sanitizeHistory
	// выкинет результат). Сдвигаем границу назад до начала tool-батча (пропуская не-message
	// branch-ноды), а если упёрлись в walkStart на битом хвосте — вперёд до первой message-
	// записи с Role != "tool", чтобы весь батч остался целым по одну сторону границы.
	if branch[cutIdx].Kind == "message" && branch[cutIdx].Message.Role == "tool" {
		for cutIdx > walkStart {
			k := branch[cutIdx]
			if k.Kind == "message" && k.Message.Role != "tool" {
				break
			}
			cutIdx--
		}
		if branch[cutIdx].Kind != "message" || branch[cutIdx].Message.Role == "tool" {
			for cutIdx < len(branch) && (branch[cutIdx].Kind != "message" || branch[cutIdx].Message.Role == "tool") {
				cutIdx++
			}
			if cutIdx >= len(branch) {
				return nil, errors.New("нечего сжимать: история слишком короткая")
			}
		}
	}
	olderEntries := make([]storage.Entry, 0, cutIdx)
	olderMessages := 0
	for i := start; i < cutIdx; i++ {
		if branch[i].Kind == "message" {
			olderMessages++
		}
		olderEntries = append(olderEntries, branch[i])
	}
	if olderMessages == 0 {
		return nil, errors.New("нечего сжимать: история слишком короткая")
	}
	// Видимая сводка всегда передаётся в новую отдельным зарезервированным блоком;
	// её compaction-запись убираем из olderEntries, чтобы не дублировать.
	priorSummaryText := ""
	if priorSummary != nil {
		priorSummaryText = priorSummary.Summary
		filtered := make([]storage.Entry, 0, len(olderEntries))
		for _, e := range olderEntries {
			if e.Kind == "compaction" && e.ID == priorSummary.ID {
				continue
			}
			filtered = append(filtered, e)
		}
		olderEntries = filtered
	}

	tokensBefore := estimateHistoryTokens(history)
	firstKeptID := branch[cutIdx].ID

	effCfg := s.effectiveRoleConfig(role, sessionID)
	sysPrompt, userPrompt := buildCompactionPrompt(s.Config.Lang, priorSummaryText, olderEntries, instructions)
	startTime := time.Now()
	if sessionID != "" {
		ctx = withLLMSession(ctx, sessionID)
	}
	resp, err := s.llmForSession(role, sessionID).Chat(ctx, []llm.Message{
		{Role: "system", Content: sysPrompt},
		{Role: "user", Content: userPrompt},
	}, llm.ChatOptions{})
	durationMs := time.Since(startTime).Milliseconds()
	if err != nil {
		return nil, err
	}
	if resp == nil {
		return nil, errors.New("LLM вернул пустое резюме")
	}
	summary := strings.TrimSpace(resp.Message.Content)
	if summary == "" {
		return nil, errors.New("LLM вернул пустое резюме")
	}

	rec := llm.UsageRecord{
		SessionID:       sessionID,
		Role:            string(role),
		Provider:        effCfg.Provider,
		Model:           effCfg.Model,
		ReasoningEffort: effCfg.ReasoningEffort,
		DurationMs:      durationMs,
		Timestamp:       time.Now().UTC().Format(usageTimeLayout),
	}
	if resp.Usage != nil {
		rec.PromptTokens = resp.Usage.PromptTokens
		rec.CompletionTokens = resp.Usage.CompletionTokens
		rec.ReasoningTokens = resp.Usage.ReasoningTokens
		rec.TotalTokens = resp.Usage.TotalTokens
		rec.CacheCreationInputTokens = resp.Usage.CacheCreationInputTokens
		rec.CacheReadInputTokens = resp.Usage.CacheReadInputTokens
		rec.CostUSD = resp.Usage.CostUSD
	}
	_ = s.Storage.AddUsage(sessionID, rec) // best effort: сжатие не должно падать из-за usage-файла

	if _, err := s.Storage.AddCompaction(sessionID, summary, firstKeptID, tokensBefore); err != nil {
		return nil, err
	}
	after, err := s.Storage.GetMessages(sessionID)
	if err != nil {
		return nil, err
	}
	keptMessages := 0
	for _, m := range after {
		if !isCompactionSummaryMessage(m) {
			keptMessages++
		}
	}
	return &CompactionResult{
		Summary:         summary,
		TokensBefore:    tokensBefore,
		TokensAfter:     estimateHistoryTokens(after),
		RemovedMessages: olderMessages,
		KeptMessages:    keptMessages,
		FirstKeptID:     firstKeptID,
	}, nil
}

// maybeAutoCompact сжимает историю перед запуском агента (и между шагами хода), если
// system prompt + история + extraTokens (например, схемы инструментов) превышают
// window - CompactReserve (window — эффективное окно: окно модели у провайдера главнее
// явного ARES_CONTEXT_WINDOW, иначе окно из справочника моделей (пресеты + models.json);
// <=0 → Config.ContextWindow). Ошибки сжатия игнорируются (best effort); возвращается
// только ошибка перечитывания истории после успешного сжатия.
func (s *AgentSystem) maybeAutoCompact(ctx context.Context, sessionID, systemPrompt string, history []llm.Message, window int, extraTokens ...int) ([]llm.Message, error) {
	if window <= 0 {
		window = s.Config.ContextWindow
	}
	if window <= 0 {
		return history, nil
	}
	extra := 0
	for _, e := range extraTokens {
		if e > 0 {
			extra += e
		}
	}
	threshold := autoCompactThreshold(window, s.Config.CompactReserve)
	if estimateTextTokens(systemPrompt)+estimateHistoryTokens(history)+extra <= threshold {
		return history, nil
	}
	nonSummary := 0
	for _, m := range history {
		if !isCompactionSummaryMessage(m) {
			nonSummary++
		}
	}
	if nonSummary < 2 {
		return history, nil
	}
	if _, err := s.CompactSession(ctx, sessionID, ""); err != nil {
		return history, nil
	}
	reloaded, err := s.Storage.GetMessages(sessionID)
	if err != nil {
		return nil, err
	}
	return reloaded, nil
}
