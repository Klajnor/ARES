package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"ares/internal/llm"
	"ares/internal/storage"
)

func countCompactions(entries []storage.Entry) int {
	n := 0
	for _, e := range entries {
		if e.Kind == "compaction" {
			n++
		}
	}
	return n
}

func TestCompactSessionManual(t *testing.T) {
	t.Parallel()
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {{Text: "  SUMMARY-TEXT  "}},
	}, 5, map[string]string{"ARES_COMPACT_KEEP_TOKENS": "1"})
	sess, err := h.store.CreateSession("s", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	for _, content := range []string{"first old message", "second old message", "third old message", "latest message"} {
		if err := h.store.AddMessage(sess.ID, llm.Message{Role: "user", Content: content}); err != nil {
			t.Fatalf("AddMessage: %v", err)
		}
	}
	before, err := h.store.GetMessages(sess.ID)
	if err != nil {
		t.Fatalf("GetMessages: %v", err)
	}
	branch, err := h.store.GetBranchEntries(sess.ID)
	if err != nil {
		t.Fatalf("GetBranchEntries: %v", err)
	}
	newestID := branch[len(branch)-1].ID

	res, err := h.system.CompactSession(context.Background(), sess.ID, "keep file paths")
	if err != nil {
		t.Fatalf("CompactSession: %v", err)
	}
	if res.Summary != "SUMMARY-TEXT" || res.RemovedMessages != 3 || res.KeptMessages != 1 || res.FirstKeptID != newestID {
		t.Fatalf("unexpected result: %+v (newestID=%s)", res, newestID)
	}
	if res.TokensBefore != estimateHistoryTokens(before) || res.TokensAfter <= 0 || res.TokensAfter >= res.TokensBefore {
		t.Errorf("tokens: before=%d after=%d (want estimate=%d)", res.TokensBefore, res.TokensAfter, estimateHistoryTokens(before))
	}

	entries, err := h.store.GetEntries(sess.ID)
	if err != nil {
		t.Fatalf("GetEntries: %v", err)
	}
	if countCompactions(entries) != 1 {
		t.Fatalf("compaction entries = %d, want 1", countCompactions(entries))
	}
	compaction := entries[len(entries)-1]
	if compaction.Kind != "compaction" || compaction.Summary != "SUMMARY-TEXT" || compaction.FirstKeptID != newestID || compaction.TokensBefore != res.TokensBefore {
		t.Errorf("compaction entry = %+v", compaction)
	}

	msgs, err := h.store.GetMessages(sess.ID)
	if err != nil {
		t.Fatalf("GetMessages after: %v", err)
	}
	if len(msgs) != 2 || !strings.HasPrefix(msgs[0].Content, storage.CompactionSummaryPrefix) || !strings.Contains(msgs[0].Content, "SUMMARY-TEXT") {
		t.Fatalf("visible history after compaction = %+v", msgs)
	}
	if msgs[1].Content != "latest message" {
		t.Errorf("kept message = %q", msgs[1].Content)
	}

	log := *h.log
	if len(log) != 1 {
		t.Fatalf("LLM calls = %d, want 1", len(log))
	}
	sysPrompt := log[0].Messages[0].Content
	userPrompt := log[0].Messages[1].Content
	if !strings.Contains(sysPrompt, "сжимаешь") {
		t.Errorf("system prompt not localized RU: %q", sysPrompt)
	}
	if !strings.Contains(userPrompt, "keep file paths") || !strings.Contains(userPrompt, "first old message") || strings.Contains(userPrompt, "latest message") {
		t.Errorf("user prompt = %q", userPrompt)
	}

	usage, err := h.store.GetUsage(sess.ID)
	if err != nil {
		t.Fatalf("GetUsage: %v", err)
	}
	if len(usage) != 1 || usage[0].Role != string(RoleOrchestrator) {
		t.Errorf("usage = %+v", usage)
	}
}

func TestCompactSessionNothingToCompact(t *testing.T) {
	t.Parallel()
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {{Text: "unused"}},
	}, 5, map[string]string{"ARES_COMPACT_KEEP_TOKENS": "1"})
	sess, err := h.store.CreateSession("s", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if _, err := h.system.CompactSession(context.Background(), sess.ID, ""); err == nil || !strings.Contains(err.Error(), "нечего сжимать") {
		t.Fatalf("empty session err = %v", err)
	}
	if err := h.store.AddMessage(sess.ID, llm.Message{Role: "user", Content: "only message"}); err != nil {
		t.Fatalf("AddMessage: %v", err)
	}
	if _, err := h.system.CompactSession(context.Background(), sess.ID, ""); err == nil || !strings.Contains(err.Error(), "нечего сжимать") {
		t.Fatalf("single message err = %v", err)
	}
	entries, _ := h.store.GetEntries(sess.ID)
	if countCompactions(entries) != 0 {
		t.Errorf("compaction entries = %d, want 0", countCompactions(entries))
	}
	if len(*h.log) != 0 {
		t.Errorf("LLM calls = %d, want 0", len(*h.log))
	}
}

func TestCompactSessionLLMError(t *testing.T) {
	t.Parallel()
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {{Err: errors.New("boom")}},
	}, 5, map[string]string{"ARES_COMPACT_KEEP_TOKENS": "1"})
	sess, err := h.store.CreateSession("s", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	for _, content := range []string{"old one", "old two", "latest"} {
		if err := h.store.AddMessage(sess.ID, llm.Message{Role: "user", Content: content}); err != nil {
			t.Fatalf("AddMessage: %v", err)
		}
	}
	if _, err := h.system.CompactSession(context.Background(), sess.ID, ""); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("err = %v, want boom", err)
	}
	entries, _ := h.store.GetEntries(sess.ID)
	if countCompactions(entries) != 0 {
		t.Errorf("compaction entries = %d, want 0", countCompactions(entries))
	}
}

func TestAutoCompactionInRun(t *testing.T) {
	t.Parallel()
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {{Text: "AUTO-SUMMARY"}, {Text: "final answer"}},
	}, 5, map[string]string{
		"ARES_CONTEXT_WINDOW":      "50",
		"ARES_COMPACT_RESERVE":     "10",
		"ARES_COMPACT_KEEP_TOKENS": "1",
	})
	sess, err := h.store.CreateSession("s", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	for _, content := range []string{"old message one", "old message two", "recent message"} {
		if err := h.store.AddMessage(sess.ID, llm.Message{Role: "user", Content: content}); err != nil {
			t.Fatalf("AddMessage: %v", err)
		}
	}
	outcome, err := h.system.Run(context.Background(), RoleOrchestrator, "new question", RunOptions{SessionID: sess.ID})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if outcome.Text != "final answer" {
		t.Errorf("outcome.Text = %q", outcome.Text)
	}
	entries, _ := h.store.GetEntries(sess.ID)
	if countCompactions(entries) != 1 {
		t.Fatalf("compaction entries = %d, want 1", countCompactions(entries))
	}
	log := *h.log
	if len(log) != 2 {
		t.Fatalf("LLM calls = %d, want 2 (summary + agent)", len(log))
	}
	if !strings.Contains(log[0].System, "сжимаешь") {
		t.Errorf("first call should be summarization, system=%q", log[0].System)
	}
	hasSummary := false
	for _, m := range log[1].Messages {
		if strings.HasPrefix(m.Content, storage.CompactionSummaryPrefix) && strings.Contains(m.Content, "AUTO-SUMMARY") {
			hasSummary = true
		}
	}
	if !hasSummary {
		t.Errorf("agent history missing summary message: %+v", log[1].Messages)
	}
}

func TestCompactSessionRepeatedCarriesSummary(t *testing.T) {
	t.Parallel()
	// keepTokens=6 при сообщениях по 5 токенов сохраняет ровно 2 последних сообщения.
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {{Text: "SUMMARY-ONE"}, {Text: "SUMMARY-TWO"}},
	}, 5, map[string]string{"ARES_COMPACT_KEEP_TOKENS": "6"})
	sess, err := h.store.CreateSession("s", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	for _, content := range []string{"msg1", "msg2", "msg3", "msg4"} {
		if err := h.store.AddMessage(sess.ID, llm.Message{Role: "user", Content: content}); err != nil {
			t.Fatalf("AddMessage: %v", err)
		}
	}
	first, err := h.system.CompactSession(context.Background(), sess.ID, "")
	if err != nil {
		t.Fatalf("first CompactSession: %v", err)
	}
	if first.Summary != "SUMMARY-ONE" || first.RemovedMessages != 2 || first.KeptMessages != 2 {
		t.Fatalf("first result = %+v", first)
	}
	for _, content := range []string{"msg5", "msg6"} {
		if err := h.store.AddMessage(sess.ID, llm.Message{Role: "user", Content: content}); err != nil {
			t.Fatalf("AddMessage %s: %v", content, err)
		}
	}
	second, err := h.system.CompactSession(context.Background(), sess.ID, "")
	if err != nil {
		t.Fatalf("second CompactSession: %v", err)
	}
	if second.Summary != "SUMMARY-TWO" || second.RemovedMessages != 2 || second.KeptMessages != 2 {
		t.Fatalf("second result = %+v", second)
	}
	log := *h.log
	if len(log) != 2 {
		t.Fatalf("LLM calls = %d, want 2", len(log))
	}
	secondPrompt := log[1].Messages[1].Content
	if !strings.Contains(secondPrompt, "SUMMARY-ONE") || !strings.Contains(secondPrompt, "msg3") || !strings.Contains(secondPrompt, "msg4") {
		t.Errorf("second prompt missing prior summary or old messages: %q", secondPrompt)
	}
	if strings.Contains(secondPrompt, "msg5") || strings.Contains(secondPrompt, "msg6") {
		t.Errorf("second prompt must not contain kept messages: %q", secondPrompt)
	}
	msgs, err := h.store.GetMessages(sess.ID)
	if err != nil {
		t.Fatalf("GetMessages: %v", err)
	}
	if len(msgs) == 0 || !strings.HasPrefix(msgs[0].Content, storage.CompactionSummaryPrefix) || !strings.Contains(msgs[0].Content, "SUMMARY-TWO") {
		t.Fatalf("visible history does not start with second summary: %+v", msgs)
	}
	joined := ""
	for _, m := range msgs[1:] {
		joined += m.Content + "\n"
	}
	if !strings.Contains(joined, "msg5") || !strings.Contains(joined, "msg6") {
		t.Errorf("recent messages lost after second compaction: %q", joined)
	}
}

func TestCompactSessionPromptAlwaysIncludesPriorSummary(t *testing.T) {
	t.Parallel()
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {{Text: "SUMMARY-ONE"}, {Text: "SUMMARY-TWO"}},
	}, 5, map[string]string{"ARES_COMPACT_KEEP_TOKENS": "1"})
	sess, err := h.store.CreateSession("s", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	for _, content := range []string{"msg1", "msg2", "msg3"} {
		if err := h.store.AddMessage(sess.ID, llm.Message{Role: "user", Content: content}); err != nil {
			t.Fatalf("AddMessage %s: %v", content, err)
		}
	}
	first, err := h.system.CompactSession(context.Background(), sess.ID, "")
	if err != nil {
		t.Fatalf("first CompactSession: %v", err)
	}
	if first.Summary != "SUMMARY-ONE" {
		t.Fatalf("first result = %+v", first)
	}
	// Добавляем больше compactionTotalRunes (60000) рун после первой compaction.
	padding := strings.Repeat("y", 4100)
	for i := 0; i < 20; i++ {
		content := fmt.Sprintf("L-%02d %s", i, padding)
		if err := h.store.AddMessage(sess.ID, llm.Message{Role: "user", Content: content}); err != nil {
			t.Fatalf("AddMessage L-%02d: %v", i, err)
		}
	}
	second, err := h.system.CompactSession(context.Background(), sess.ID, "")
	if err != nil {
		t.Fatalf("second CompactSession: %v", err)
	}
	if second.Summary != "SUMMARY-TWO" {
		t.Fatalf("second result = %+v", second)
	}
	log := *h.log
	if len(log) != 2 {
		t.Fatalf("LLM calls = %d, want 2", len(log))
	}
	secondPrompt := log[1].Messages[1].Content
	if !strings.Contains(secondPrompt, "SUMMARY-ONE") {
		t.Errorf("second prompt lost prior summary")
	}
	if !strings.Contains(secondPrompt, "L-18") || !strings.Contains(secondPrompt, "L-06") {
		t.Errorf("second prompt missing newest post-compaction messages")
	}
	if strings.Contains(secondPrompt, "L-00") {
		t.Errorf("second prompt contains oldest message beyond budget")
	}
	if strings.Count(secondPrompt, "SUMMARY-ONE") != 1 {
		t.Errorf("prior summary duplicated in prompt: %d", strings.Count(secondPrompt, "SUMMARY-ONE"))
	}
	msgs, err := h.store.GetMessages(sess.ID)
	if err != nil {
		t.Fatalf("GetMessages: %v", err)
	}
	if len(msgs) < 2 || !strings.HasPrefix(msgs[0].Content, storage.CompactionSummaryPrefix) || !strings.Contains(msgs[0].Content, "SUMMARY-TWO") {
		t.Fatalf("visible history does not start with second summary: %+v", msgs)
	}
	if !strings.Contains(msgs[1].Content, "L-19") {
		t.Errorf("recent kept message lost: %q", msgs[1].Content)
	}
}

func TestCompactSessionPromptKeepsNewestOlderContext(t *testing.T) {
	t.Parallel()
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {{Text: "SUMMARY"}},
	}, 5, map[string]string{"ARES_COMPACT_KEEP_TOKENS": "1"})
	sess, err := h.store.CreateSession("s", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	// 20 старых сообщений по ~4000 рун превышают общий бюджет 60000: самые старые отбрасываются,
	// ближайшие к cutoff должны остаться в промпте.
	padding := strings.Repeat("x", 4300)
	for i := 0; i < 20; i++ {
		content := fmt.Sprintf("MSG-%02d %s", i, padding)
		if err := h.store.AddMessage(sess.ID, llm.Message{Role: "user", Content: content}); err != nil {
			t.Fatalf("AddMessage %d: %v", i, err)
		}
	}
	if err := h.store.AddMessage(sess.ID, llm.Message{Role: "user", Content: "latest"}); err != nil {
		t.Fatalf("AddMessage latest: %v", err)
	}
	if _, err := h.system.CompactSession(context.Background(), sess.ID, ""); err != nil {
		t.Fatalf("CompactSession: %v", err)
	}
	prompt := (*h.log)[0].Messages[1].Content
	if !strings.Contains(prompt, "MSG-19") || !strings.Contains(prompt, "MSG-05") {
		t.Errorf("prompt missing newest older messages")
	}
	if strings.Contains(prompt, "MSG-04") || strings.Contains(prompt, "MSG-00") {
		t.Errorf("prompt contains oldest messages beyond budget")
	}
}

func TestAutoCompactionSkippedWithLargeWindow(t *testing.T) {
	t.Parallel()
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {{Text: "plain answer"}},
	}, 5, map[string]string{"ARES_CONTEXT_WINDOW": "128000"})
	sess, err := h.store.CreateSession("s", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	for _, content := range []string{"m1", "m2", "m3"} {
		if err := h.store.AddMessage(sess.ID, llm.Message{Role: "user", Content: content}); err != nil {
			t.Fatalf("AddMessage: %v", err)
		}
	}
	outcome, err := h.system.Run(context.Background(), RoleOrchestrator, "hello", RunOptions{SessionID: sess.ID})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if outcome.Text != "plain answer" {
		t.Errorf("outcome.Text = %q", outcome.Text)
	}
	entries, _ := h.store.GetEntries(sess.ID)
	if countCompactions(entries) != 0 {
		t.Errorf("compaction entries = %d, want 0", countCompactions(entries))
	}
	if len(*h.log) != 1 {
		t.Errorf("LLM calls = %d, want 1", len(*h.log))
	}
}

func TestCompactionPromptIncludesBranchSummary(t *testing.T) {
	t.Parallel()
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {{Text: "NEW-SUMMARY"}},
	}, 5, map[string]string{"ARES_COMPACT_KEEP_TOKENS": "1"})
	sess, err := h.store.CreateSession("s", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if err := h.store.AddMessage(sess.ID, llm.Message{Role: "user", Content: "old message"}); err != nil {
		t.Fatalf("AddMessage old: %v", err)
	}
	if _, err := h.store.AddBranchSummary(sess.ID, "ABANDONED-DETAILS", ""); err != nil {
		t.Fatalf("AddBranchSummary: %v", err)
	}
	if err := h.store.AddMessage(sess.ID, llm.Message{Role: "user", Content: "latest message"}); err != nil {
		t.Fatalf("AddMessage latest: %v", err)
	}
	res, err := h.system.CompactSession(context.Background(), sess.ID, "")
	if err != nil {
		t.Fatalf("CompactSession: %v", err)
	}
	if res.Summary != "NEW-SUMMARY" || res.RemovedMessages != 1 || res.KeptMessages != 1 {
		t.Fatalf("unexpected result: %+v", res)
	}
	log := *h.log
	if len(log) != 1 {
		t.Fatalf("LLM calls = %d, want 1", len(log))
	}
	prompt := log[0].Messages[1].Content
	if !strings.Contains(prompt, "[branch summary] ABANDONED-DETAILS") || !strings.Contains(prompt, "old message") {
		t.Errorf("compaction prompt missing branch summary or old message: %q", prompt)
	}
	msgs, err := h.store.GetMessages(sess.ID)
	if err != nil {
		t.Fatalf("GetMessages: %v", err)
	}
	if len(msgs) != 2 || !strings.HasPrefix(msgs[0].Content, storage.CompactionSummaryPrefix) || !strings.Contains(msgs[0].Content, "NEW-SUMMARY") {
		t.Fatalf("visible history after compaction = %+v", msgs)
	}
	if msgs[1].Content != "latest message" {
		t.Errorf("kept message = %q", msgs[1].Content)
	}
}
