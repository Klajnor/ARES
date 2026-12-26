package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"ares/internal/fsutil"
	"ares/internal/i18n"
	"ares/internal/llm"
	"ares/internal/security"
	"ares/internal/storage"
)

// Ограничения сериализации покинутой ветки для запроса резюме.
const (
	branchMsgRunes   = 4000
	branchTotalRunes = 60000
)

func hasMessageContent(m llm.Message) bool {
	if strings.TrimSpace(m.Content) != "" {
		return true
	}
	for _, call := range m.ToolCalls {
		if call.Function.Name != "" || strings.TrimSpace(call.Function.Arguments) != "" {
			return true
		}
	}
	return false
}

// buildBranchSummaryPrompt — системный и пользовательский промпт для резюме покинутой ветки.
// Бюджет расходуется с конца (свежие сообщения важнее), затем вывод идёт в хронологическом порядке.
func buildBranchSummaryPrompt(lang string, entries []storage.Entry) (string, string) {
	ru := i18n.Normalize(lang) == i18n.LangRU
	system := "You summarize an abandoned branch of an agent session for future work. Preserve key decisions, facts, file paths, tool results, current state and open tasks; be concise and return only the summary text."
	if ru {
		system = "Ты суммируешь покинутую ветку сессии агента для дальнейшей работы. Сохрани ключевые решения, факты, пути к файлам, результаты инструментов, текущее состояние и открытые задачи; будь краток и верни только текст резюме."
	}
	remaining := branchTotalRunes
	chunks := make([]string, 0, len(entries))
	for i := len(entries) - 1; i >= 0 && remaining > 0; i-- {
		chunk := formatMessageForSummary(entries[i].Message, branchMsgRunes)
		chunk = fsutil.CutRunes(chunk, remaining)
		remaining -= utf8.RuneCountInString(chunk)
		chunks = append(chunks, chunk)
	}
	var b strings.Builder
	if ru {
		b.WriteString("Покинутая ветка для резюме:\n")
	} else {
		b.WriteString("Abandoned branch to summarize:\n")
	}
	for i := len(chunks) - 1; i >= 0; i-- {
		b.WriteString(chunks[i])
		b.WriteString("\n")
	}
	return system, b.String()
}

// SwitchBranch переключает активную ветку сессии на targetEntryID.
// summarizeOld=true: покидаемая ветка (записи после общего предка старого и нового leaf)
// суммаризируется LLM и в новую ветку добавляется branch_summary; при ошибке LLM сессия не меняется.
func (s *AgentSystem) SwitchBranch(ctx context.Context, sessionID, targetEntryID string, summarizeOld bool) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if s.Config == nil || s.Storage == nil || s.Roles == nil {
		return "", errors.New(i18n.T("", "agent.notReady"))
	}
	lang := s.Config.Lang
	session, err := s.Storage.GetSession(sessionID)
	if err != nil {
		return "", err
	}
	if session == nil {
		return "", fmt.Errorf(i18n.T(lang, "agent.branch.sessionNotFound"), sessionID)
	}
	targetEntryID = strings.TrimSpace(targetEntryID)
	if targetEntryID == "" {
		return "", errors.New(i18n.T(lang, "agent.branch.targetRequired"))
	}
	entries, err := s.Storage.GetEntries(sessionID)
	if err != nil {
		return "", err
	}
	byID := make(map[string]storage.Entry, len(entries))
	for _, e := range entries {
		if _, ok := byID[e.ID]; !ok {
			byID[e.ID] = e
		}
	}
	if _, ok := byID[targetEntryID]; !ok {
		return "", fmt.Errorf(i18n.T(lang, "agent.branch.entryNotFound"), targetEntryID, sessionID)
	}
	// Активная ветка из хранилища: учитывает legacy-сессии (leaf_id пуст) и очищенную ветку.
	oldBranch, err := s.Storage.GetBranchEntries(sessionID)
	if err != nil {
		return "", err
	}
	oldLeaf := session.LeafID
	if oldLeaf == "" && len(oldBranch) > 0 {
		oldLeaf = oldBranch[len(oldBranch)-1].ID
	}
	if oldLeaf == targetEntryID {
		return "", nil
	}
	if !summarizeOld {
		if _, err := s.Storage.SetSessionLeaf(sessionID, targetEntryID); err != nil {
			return "", err
		}
		return "", nil
	}

	targetPath := map[string]bool{}
	for cur := targetEntryID; cur != "" && !targetPath[cur]; {
		e, ok := byID[cur]
		if !ok {
			break
		}
		targetPath[cur] = true
		cur = e.ParentID
	}
	commonIdx := -1
	for i, e := range oldBranch {
		if targetPath[e.ID] {
			commonIdx = i
		}
	}
	toSummarize := make([]storage.Entry, 0, len(oldBranch))
	for i := commonIdx + 1; i < len(oldBranch); i++ {
		e := oldBranch[i]
		if e.Kind == "message" && hasMessageContent(e.Message) {
			toSummarize = append(toSummarize, e)
		}
	}
	if len(toSummarize) == 0 {
		if _, err := s.Storage.SetSessionLeaf(sessionID, targetEntryID); err != nil {
			return "", err
		}
		return "", nil
	}

	role := RoleName(session.Role)
	roleCfg := s.Roles.Role(session.Role)
	if roleCfg == nil {
		return "", fmt.Errorf(i18n.T(lang, "agent.roleUnknown"), session.Role, strings.Join(s.Roles.Order, ", "))
	}
	effCfg := s.effectiveRoleConfig(role, sessionID)
	sysPrompt, userPrompt := buildBranchSummaryPrompt(lang, toSummarize)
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
		return "", errors.New(i18n.T(lang, "agent.branch.llmError", security.Redact(err.Error())))
	}
	if resp == nil {
		return "", errors.New(i18n.T(lang, "agent.branch.emptySummary"))
	}
	summary := strings.TrimSpace(resp.Message.Content)
	if summary == "" {
		return "", errors.New(i18n.T(lang, "agent.branch.emptySummary"))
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
	_ = s.Storage.AddUsage(sessionID, rec) // best effort: переключение ветки не должно падать из-за usage-файла

	if _, err := s.Storage.SetSessionLeaf(sessionID, targetEntryID); err != nil {
		return "", err
	}
	if _, err := s.Storage.AddBranchSummary(sessionID, summary, oldLeaf); err != nil {
		_, _ = s.Storage.SetSessionLeaf(sessionID, oldLeaf)
		return "", err
	}
	return summary, nil
}
