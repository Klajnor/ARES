package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/i18n"
	"ares/internal/llm"
	"ares/internal/storage"
)

func addBranchMessages(t *testing.T, store *storage.Store, sessionID string, contents ...string) []string {
	t.Helper()
	ids := make([]string, 0, len(contents))
	for _, content := range contents {
		if err := store.AddMessage(sessionID, llm.Message{Role: "user", Content: content}); err != nil {
			t.Fatalf("AddMessage %q: %v", content, err)
		}
		entries, err := store.GetEntries(sessionID)
		if err != nil || len(entries) == 0 {
			t.Fatalf("GetEntries: %v", err)
		}
		ids = append(ids, entries[len(entries)-1].ID)
	}
	return ids
}

func branchSummaryEntries(entries []storage.Entry) []storage.Entry {
	out := make([]storage.Entry, 0)
	for _, e := range entries {
		if e.Kind == "branch_summary" {
			out = append(out, e)
		}
	}
	return out
}

func sessionLeafID(t *testing.T, store *storage.Store, sessionID string) string {
	t.Helper()
	sess, err := store.GetSession(sessionID)
	if err != nil || sess == nil {
		t.Fatalf("GetSession: %v", err)
	}
	return sess.LeafID
}

// setupTwoBranches: ROOT → A-TWO → A-THREE (ветка A), затем leaf возвращается на ROOT
// и добавляются B-FOUR → B-FIVE (ветка B). Возвращает id записей в порядке добавления:
// [ROOT, A-TWO, A-THREE, B-FOUR, B-FIVE].
func setupTwoBranches(t *testing.T, h *harness, sessionID string) []string {
	t.Helper()
	ids := addBranchMessages(t, h.store, sessionID, "ROOT-MSG", "A-TWO", "A-THREE")
	if _, err := h.system.SwitchBranch(context.Background(), sessionID, ids[0], false); err != nil {
		t.Fatalf("SwitchBranch to root: %v", err)
	}
	ids = append(ids, addBranchMessages(t, h.store, sessionID, "B-FOUR", "B-FIVE")...)
	if got := sessionLeafID(t, h.store, sessionID); got != ids[4] {
		t.Fatalf("leaf on branch B = %q, want %q", got, ids[4])
	}
	return ids
}

func TestSwitchBranchWithoutSummarize(t *testing.T) {
	t.Parallel()
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {{Text: "unused"}},
	}, 5, nil)
	sess, err := h.store.CreateSession("s", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	ids := addBranchMessages(t, h.store, sess.ID, "one", "two", "three")

	summary, err := h.system.SwitchBranch(context.Background(), sess.ID, ids[0], false)
	if err != nil || summary != "" {
		t.Fatalf("SwitchBranch = (%q, %v), want (\"\", nil)", summary, err)
	}
	if got := sessionLeafID(t, h.store, sess.ID); got != ids[0] {
		t.Errorf("leaf = %q, want %q", got, ids[0])
	}
	msgs, err := h.store.GetMessages(sess.ID)
	if err != nil {
		t.Fatalf("GetMessages: %v", err)
	}
	if len(msgs) != 1 || msgs[0].Content != "one" {
		t.Fatalf("messages after switch = %+v, want [one]", msgs)
	}
	addBranchMessages(t, h.store, sess.ID, "branch-new")
	msgs, err = h.store.GetMessages(sess.ID)
	if err != nil {
		t.Fatalf("GetMessages: %v", err)
	}
	if len(msgs) != 2 || msgs[0].Content != "one" || msgs[1].Content != "branch-new" {
		t.Errorf("messages on new branch = %+v, want [one, branch-new]", msgs)
	}
	if len(*h.log) != 0 {
		t.Errorf("LLM calls = %d, want 0", len(*h.log))
	}
}

func TestSwitchBranchWithSummarize(t *testing.T) {
	t.Parallel()
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {{Text: "  SUMMARY-X  "}},
	}, 5, nil) // ARES_LANG=ru по умолчанию в harness
	sess, err := h.store.CreateSession("s", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	ids := setupTwoBranches(t, h, sess.ID)

	summary, err := h.system.SwitchBranch(context.Background(), sess.ID, ids[2], true)
	if err != nil {
		t.Fatalf("SwitchBranch: %v", err)
	}
	if summary != "SUMMARY-X" {
		t.Errorf("summary = %q, want SUMMARY-X", summary)
	}

	log := *h.log
	if len(log) != 1 {
		t.Fatalf("LLM calls = %d, want 1", len(log))
	}
	if !strings.Contains(log[0].System, "суммируешь") {
		t.Errorf("system prompt not localized RU: %q", log[0].System)
	}
	userPrompt := log[0].Messages[1].Content
	if !strings.Contains(userPrompt, "B-FOUR") || !strings.Contains(userPrompt, "B-FIVE") {
		t.Errorf("user prompt missing abandoned branch messages: %q", userPrompt)
	}
	if strings.Contains(userPrompt, "ROOT-MSG") || strings.Contains(userPrompt, "A-TWO") || strings.Contains(userPrompt, "A-THREE") {
		t.Errorf("user prompt contains entries outside the abandoned branch: %q", userPrompt)
	}

	entries, err := h.store.GetEntries(sess.ID)
	if err != nil {
		t.Fatalf("GetEntries: %v", err)
	}
	summaries := branchSummaryEntries(entries)
	if len(summaries) != 1 {
		t.Fatalf("branch_summary entries = %d, want 1", len(summaries))
	}
	bs := summaries[0]
	if bs.Summary != "SUMMARY-X" || bs.FromID != ids[4] || bs.ParentID != ids[2] {
		t.Errorf("branch_summary entry = %+v (want Summary=SUMMARY-X FromID=%s ParentID=%s)", bs, ids[4], ids[2])
	}
	if got := sessionLeafID(t, h.store, sess.ID); got != bs.ID {
		t.Errorf("leaf = %q, want branch_summary %q", got, bs.ID)
	}

	msgs, err := h.store.GetMessages(sess.ID)
	if err != nil {
		t.Fatalf("GetMessages: %v", err)
	}
	if len(msgs) != 4 {
		t.Fatalf("messages = %+v, want 4", msgs)
	}
	if msgs[0].Content != "ROOT-MSG" || msgs[1].Content != "A-TWO" || msgs[2].Content != "A-THREE" {
		t.Errorf("target branch messages = %+v", msgs[:3])
	}
	last := msgs[3]
	if last.Role != "user" || !strings.HasPrefix(last.Content, storage.BranchSummaryPrefix) || !strings.Contains(last.Content, "SUMMARY-X") {
		t.Errorf("summary message = %+v", last)
	}

	usage, err := h.store.GetUsage(sess.ID)
	if err != nil {
		t.Fatalf("GetUsage: %v", err)
	}
	if len(usage) != 1 || usage[0].Role != string(RoleOrchestrator) {
		t.Errorf("usage = %+v", usage)
	}
}

func TestSwitchBranchSummarizeEnglishPrompt(t *testing.T) {
	t.Parallel()
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {{Text: "EN-SUM"}},
	}, 5, map[string]string{"ARES_LANG": "en"})
	sess, err := h.store.CreateSession("s", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	ids := setupTwoBranches(t, h, sess.ID)
	if _, err := h.system.SwitchBranch(context.Background(), sess.ID, ids[2], true); err != nil {
		t.Fatalf("SwitchBranch: %v", err)
	}
	log := *h.log
	if len(log) != 1 {
		t.Fatalf("LLM calls = %d, want 1", len(log))
	}
	if !strings.Contains(log[0].System, "summarize") || strings.Contains(log[0].System, "суммируешь") {
		t.Errorf("system prompt not EN: %q", log[0].System)
	}
	if !strings.Contains(log[0].Messages[1].Content, "B-FIVE") {
		t.Errorf("user prompt missing abandoned message: %q", log[0].Messages[1].Content)
	}
	if _, err := h.system.SwitchBranch(context.Background(), sess.ID, "", false); err == nil || !strings.Contains(err.Error(), "required") {
		t.Errorf("empty target err = %v, want EN required error", err)
	}
	if _, err := h.system.SwitchBranch(context.Background(), "no-such-session", ids[0], false); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("unknown session err = %v, want EN not found error", err)
	}
}

func TestSwitchBranchDescendantNothingToSummarize(t *testing.T) {
	t.Parallel()
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {{Text: "unused"}},
	}, 5, nil)
	sess, err := h.store.CreateSession("s", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	ids := addBranchMessages(t, h.store, sess.ID, "m1", "m2", "m3")
	if _, err := h.system.SwitchBranch(context.Background(), sess.ID, ids[0], false); err != nil {
		t.Fatalf("SwitchBranch to m1: %v", err)
	}
	summary, err := h.system.SwitchBranch(context.Background(), sess.ID, ids[2], true)
	if err != nil || summary != "" {
		t.Fatalf("SwitchBranch to descendant = (%q, %v), want (\"\", nil)", summary, err)
	}
	if got := sessionLeafID(t, h.store, sess.ID); got != ids[2] {
		t.Errorf("leaf = %q, want %q", got, ids[2])
	}
	if len(*h.log) != 0 {
		t.Errorf("LLM calls = %d, want 0", len(*h.log))
	}
	entries, _ := h.store.GetEntries(sess.ID)
	if len(branchSummaryEntries(entries)) != 0 {
		t.Errorf("branch_summary entries = %d, want 0", len(branchSummaryEntries(entries)))
	}
}

func TestSwitchBranchLLMError(t *testing.T) {
	t.Parallel()
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {{Err: errors.New("boom")}},
	}, 5, nil)
	sess, err := h.store.CreateSession("s", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	ids := setupTwoBranches(t, h, sess.ID)
	if _, err := h.system.SwitchBranch(context.Background(), sess.ID, ids[2], true); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("err = %v, want boom", err)
	}
	if got := sessionLeafID(t, h.store, sess.ID); got != ids[4] {
		t.Errorf("leaf changed on LLM error: %q, want %q", got, ids[4])
	}
	entries, _ := h.store.GetEntries(sess.ID)
	if len(branchSummaryEntries(entries)) != 0 {
		t.Errorf("branch_summary entries = %d, want 0", len(branchSummaryEntries(entries)))
	}
}

func TestSwitchBranchEmptySummary(t *testing.T) {
	t.Parallel()
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {{Text: "   \n  "}},
	}, 5, nil)
	sess, err := h.store.CreateSession("s", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	ids := setupTwoBranches(t, h, sess.ID)
	wantErr := i18n.T(h.cfg.Lang, "agent.branch.emptySummary")
	if _, err := h.system.SwitchBranch(context.Background(), sess.ID, ids[2], true); err == nil || !strings.Contains(err.Error(), wantErr) {
		t.Fatalf("err = %v, want %q", err, wantErr)
	}
	if got := sessionLeafID(t, h.store, sess.ID); got != ids[4] {
		t.Errorf("leaf changed on empty summary: %q, want %q", got, ids[4])
	}
	entries, _ := h.store.GetEntries(sess.ID)
	if len(branchSummaryEntries(entries)) != 0 {
		t.Errorf("branch_summary entries = %d, want 0", len(branchSummaryEntries(entries)))
	}
}

func TestSwitchBranchInvalidInputs(t *testing.T) {
	t.Parallel()
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {{Text: "unused"}},
	}, 5, nil)
	sess, err := h.store.CreateSession("s", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	ids := addBranchMessages(t, h.store, sess.ID, "m1", "m2")

	if _, err := h.system.SwitchBranch(context.Background(), "no-such-session", ids[0], false); err == nil {
		t.Errorf("unknown session: expected error")
	}
	if _, err := h.system.SwitchBranch(context.Background(), sess.ID, "", false); err == nil {
		t.Errorf("empty target: expected error")
	}
	if _, err := h.system.SwitchBranch(context.Background(), sess.ID, "no-such-entry", false); err == nil {
		t.Errorf("unknown target: expected error")
	}
	if got := sessionLeafID(t, h.store, sess.ID); got != ids[1] {
		t.Errorf("leaf changed on invalid input: %q, want %q", got, ids[1])
	}
}

func TestSwitchBranchSameLeafNoop(t *testing.T) {
	t.Parallel()
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {{Text: "unused"}},
	}, 5, nil)
	sess, err := h.store.CreateSession("s", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	ids := addBranchMessages(t, h.store, sess.ID, "m1", "m2")

	summary, err := h.system.SwitchBranch(context.Background(), sess.ID, ids[1], true)
	if err != nil || summary != "" {
		t.Fatalf("SwitchBranch same leaf = (%q, %v), want (\"\", nil)", summary, err)
	}
	if len(*h.log) != 0 {
		t.Errorf("LLM calls = %d, want 0", len(*h.log))
	}
	entries, _ := h.store.GetEntries(sess.ID)
	if len(entries) != 2 || len(branchSummaryEntries(entries)) != 0 {
		t.Errorf("entries changed on no-op: %+v", entries)
	}
	if got := sessionLeafID(t, h.store, sess.ID); got != ids[1] {
		t.Errorf("leaf = %q, want %q", got, ids[1])
	}
}

func writeLegacyMessages(t *testing.T, h *harness, sessionID string, lines ...string) {
	t.Helper()
	path := filepath.Join(h.cfg.DataDir, "sessions", sessionID+".jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatalf("write legacy messages: %v", err)
	}
}

func legacySessionLines() []string {
	return []string{
		`{"role":"user","content":"легаси 1","created_at":"2026-01-01T00:00:00Z"}`,
		`{"role":"assistant","content":"легаси 2","created_at":"2026-01-01T00:00:01Z"}`,
	}
}

func TestSwitchBranchLegacySessionSummarize(t *testing.T) {
	t.Parallel()
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {{Text: "LEG-SUM"}},
	}, 5, nil)
	sess, err := h.store.CreateSession("legacy", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	writeLegacyMessages(t, h, sess.ID, legacySessionLines()...)

	summary, err := h.system.SwitchBranch(context.Background(), sess.ID, "legacy-1", true)
	if err != nil {
		t.Fatalf("SwitchBranch legacy: %v", err)
	}
	if summary != "LEG-SUM" {
		t.Errorf("summary = %q, want LEG-SUM", summary)
	}
	log := *h.log
	if len(log) != 1 {
		t.Fatalf("LLM calls = %d, want 1", len(log))
	}
	userPrompt := log[0].Messages[1].Content
	if !strings.Contains(userPrompt, "легаси 2") || strings.Contains(userPrompt, "легаси 1") {
		t.Errorf("abandoned branch prompt = %q, want only легаси 2", userPrompt)
	}
	entries, err := h.store.GetEntries(sess.ID)
	if err != nil {
		t.Fatalf("GetEntries: %v", err)
	}
	summaries := branchSummaryEntries(entries)
	if len(summaries) != 1 {
		t.Fatalf("branch_summary entries = %d, want 1", len(summaries))
	}
	if summaries[0].Summary != "LEG-SUM" || summaries[0].FromID != "legacy-2" || summaries[0].ParentID != "legacy-1" {
		t.Errorf("branch_summary entry = %+v", summaries[0])
	}
	msgs, err := h.store.GetMessages(sess.ID)
	if err != nil {
		t.Fatalf("GetMessages: %v", err)
	}
	if len(msgs) != 2 || msgs[0].Content != "легаси 1" || !strings.HasPrefix(msgs[1].Content, storage.BranchSummaryPrefix) || !strings.Contains(msgs[1].Content, "LEG-SUM") {
		t.Errorf("messages after legacy switch = %+v", msgs)
	}
}

func TestSwitchBranchLegacySameLeafNoop(t *testing.T) {
	t.Parallel()
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {{Text: "unused"}},
	}, 5, nil)
	sess, err := h.store.CreateSession("legacy", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	writeLegacyMessages(t, h, sess.ID, legacySessionLines()...)

	// leaf_id пуст у legacy-сессии; последняя запись цепочки — legacy-2.
	summary, err := h.system.SwitchBranch(context.Background(), sess.ID, "legacy-2", true)
	if err != nil || summary != "" {
		t.Fatalf("SwitchBranch same leaf = (%q, %v), want (\"\", nil)", summary, err)
	}
	if len(*h.log) != 0 {
		t.Errorf("LLM calls = %d, want 0", len(*h.log))
	}
	entries, _ := h.store.GetEntries(sess.ID)
	if len(entries) != 2 || len(branchSummaryEntries(entries)) != 0 {
		t.Errorf("entries changed on no-op: %+v", entries)
	}
}

func TestSwitchBranchClearedSessionNoSummary(t *testing.T) {
	t.Parallel()
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {{Text: "unused"}},
	}, 5, nil)
	sess, err := h.store.CreateSession("s", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	ids := addBranchMessages(t, h.store, sess.ID, "old-one", "old-two")
	if _, err := h.store.SetSessionLeaf(sess.ID, ""); err != nil {
		t.Fatalf("SetSessionLeaf clear: %v", err)
	}
	summary, err := h.system.SwitchBranch(context.Background(), sess.ID, ids[0], true)
	if err != nil || summary != "" {
		t.Fatalf("SwitchBranch from cleared = (%q, %v), want (\"\", nil)", summary, err)
	}
	if len(*h.log) != 0 {
		t.Errorf("LLM calls = %d, want 0", len(*h.log))
	}
	if got := sessionLeafID(t, h.store, sess.ID); got != ids[0] {
		t.Errorf("leaf = %q, want %q", got, ids[0])
	}
	msgs, err := h.store.GetMessages(sess.ID)
	if err != nil {
		t.Fatalf("GetMessages: %v", err)
	}
	if len(msgs) != 1 || msgs[0].Content != "old-one" {
		t.Errorf("messages = %+v, want [old-one]", msgs)
	}
}

func TestSwitchBranchSummaryPromptTruncation(t *testing.T) {
	t.Parallel()
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {{Text: "SUM"}},
	}, 5, nil)
	sess, err := h.store.CreateSession("s", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	rootID := addBranchMessages(t, h.store, sess.ID, "ROOT-MSG")[0]
	padding := strings.Repeat("x", 4300)
	for i := 0; i < 20; i++ {
		addBranchMessages(t, h.store, sess.ID, fmt.Sprintf("MSG-%02d %s", i, padding))
	}
	if _, err := h.system.SwitchBranch(context.Background(), sess.ID, rootID, true); err != nil {
		t.Fatalf("SwitchBranch: %v", err)
	}
	prompt := (*h.log)[0].Messages[1].Content
	if !strings.Contains(prompt, "MSG-19") || !strings.Contains(prompt, "MSG-05") {
		t.Errorf("prompt missing newest abandoned messages")
	}
	if strings.Contains(prompt, "MSG-04") || strings.Contains(prompt, "MSG-00") {
		t.Errorf("prompt contains oldest messages beyond budget")
	}
}
