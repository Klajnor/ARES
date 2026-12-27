package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	"ares/internal/llm"
	"ares/internal/storage"
)

func hasRetryEvent(events []AgentEvent) (AgentEvent, bool) {
	for _, ev := range events {
		if ev.Type == EventRetry && ev.Role == RoleOrchestrator {
			return ev, true
		}
	}
	return AgentEvent{}, false
}

func TestAgentSystemOverflowRecovery(t *testing.T) {
	t.Parallel()
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {
			{Err: errors.New("context_length_exceeded: prompt is too long")},
			{Text: "SUMMARY-TEXT"},
			{Text: "final answer"},
		},
	}, 5, map[string]string{
		"ARES_LANG":                "en",
		"ARES_COMPACT_KEEP_TOKENS": "1",
	})
	sess, err := h.store.CreateSession("recovery", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	for _, content := range []string{"old question", "old answer"} {
		if err := h.store.AddMessage(sess.ID, llm.Message{Role: "user", Content: content}); err != nil {
			t.Fatalf("AddMessage: %v", err)
		}
	}

	out, err := h.system.Run(context.Background(), RoleOrchestrator, "new question", RunOptions{SessionID: sess.ID})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Text != "final answer" {
		t.Fatalf("Text = %q, want final answer", out.Text)
	}

	entries, err := h.store.GetEntries(sess.ID)
	if err != nil {
		t.Fatalf("GetEntries: %v", err)
	}
	if countCompactions(entries) != 1 {
		t.Fatalf("compaction entries = %d, want 1", countCompactions(entries))
	}

	calls := *h.log
	if len(calls) != 3 {
		t.Fatalf("LLM calls = %d, want 3 (overflow, summary, final)", len(calls))
	}
	foundSummary := false
	for _, m := range calls[2].Messages {
		if m.Content == storage.CompactionSummaryPrefix+"SUMMARY-TEXT" {
			foundSummary = true
		}
	}
	if !foundSummary {
		t.Errorf("retried request messages lack compaction summary: %+v", calls[2].Messages)
	}

	if ev, ok := hasRetryEvent(*h.events); !ok || ev.Attempt < 1 || ev.Message == "" {
		t.Errorf("retry event = %+v, ok=%v; events=%+v", ev, ok, *h.events)
	}

	recs, err := h.store.GetUsage(sess.ID)
	if err != nil || len(recs) < 2 {
		t.Fatalf("usage records = %d (%v), want at least 2", len(recs), err)
	}
}

func TestAgentSystemTransientRetry(t *testing.T) {
	t.Parallel()
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {
			{Err: errors.New("HTTP 503 service unavailable")},
			{Text: "recovered"},
		},
	}, 5, map[string]string{
		"ARES_LANG":        "en",
		"ARES_LLM_RETRIES": "1",
	})
	out, err := h.system.Run(context.Background(), RoleOrchestrator, "hi", RunOptions{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Text != "recovered" {
		t.Fatalf("Text = %q, want recovered", out.Text)
	}
	if len(*h.log) != 2 {
		t.Fatalf("LLM calls = %d, want 2", len(*h.log))
	}
	if ev, ok := hasRetryEvent(*h.events); !ok || ev.Attempt < 1 || ev.Message == "" {
		t.Errorf("retry event = %+v, ok=%v; events=%+v", ev, ok, *h.events)
	}
}

func TestAgentSystemTransientRetryDisabled(t *testing.T) {
	t.Parallel()
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {
			{Err: errors.New("HTTP 503 service unavailable")},
		},
	}, 5, map[string]string{
		"ARES_LANG":        "en",
		"ARES_LLM_RETRIES": "0",
	})
	_, err := h.system.Run(context.Background(), RoleOrchestrator, "hi", RunOptions{})
	if err == nil || !strings.Contains(err.Error(), "503") {
		t.Fatalf("err = %v, want 503 error", err)
	}
	if len(*h.log) != 1 {
		t.Fatalf("LLM calls = %d, want 1", len(*h.log))
	}
	if ev, ok := hasRetryEvent(*h.events); ok {
		t.Errorf("unexpected retry event with retries disabled: %+v", ev)
	}
}
