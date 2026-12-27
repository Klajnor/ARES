package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"ares/internal/llm"
)

type headerCapture struct {
	mu  sync.Mutex
	ua  []string
	ses []string
}

func (c *headerCapture) snapshot() (ua, ses []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.ua...), append([]string(nil), c.ses...)
}

// newHeaderCaptureServer отвечает по номеру запроса (1-based); пустой ответ — обычный текст "ok".
func newHeaderCaptureServer(t *testing.T, respond func(n int) string) (*httptest.Server, *headerCapture) {
	t.Helper()
	cap := &headerCapture{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cap.mu.Lock()
		cap.ua = append(cap.ua, r.Header.Get("User-Agent"))
		cap.ses = append(cap.ses, r.Header.Get("X-Opencode-Session"))
		n := len(cap.ses)
		cap.mu.Unlock()
		body := ""
		if respond != nil {
			body = respond(n)
		}
		if body == "" {
			body = `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv, cap
}

const toolCallThenTextFirst = `{"choices":[{"message":{"role":"assistant","content":"","tool_calls":[{"id":"call_1","type":"function","function":{"name":"self_list","arguments":"{\"path\":\".\"}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`

func assertAreUA(t *testing.T, ua []string) {
	t.Helper()
	for i, got := range ua {
		if !strings.HasPrefix(got, "ares/") || got == "ares/" || strings.Contains(got, "Go-http-client") {
			t.Errorf("req %d User-Agent = %q, want ares/<version>", i, got)
		}
	}
}

func TestLLMSessionHeaderNormalSession(t *testing.T) {
	t.Parallel()
	srv, cap := newHeaderCaptureServer(t, func(n int) string {
		if n == 1 {
			return toolCallThenTextFirst
		}
		return ""
	})
	sys, store := newHTTPAgentSystem(t, t.TempDir(), map[string]string{
		"ARES_PROVIDER": "openai",
		"ARES_MODEL":    "test-model",
		"ARES_BASE_URL": srv.URL,
	})
	sess, err := store.CreateSession("hdr", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sys.Run(context.Background(), RoleOrchestrator, "hi", RunOptions{SessionID: sess.ID}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	ua, ses := cap.snapshot()
	if len(ses) != 2 {
		t.Fatalf("LLM requests = %d, want 2", len(ses))
	}
	assertAreUA(t, ua)
	want := "ses_" + sess.ID
	for i, got := range ses {
		if got != want {
			t.Errorf("req %d x-opencode-session = %q, want %q", i, got, want)
		}
	}
}

func TestLLMSessionHeaderEphemeralRunStable(t *testing.T) {
	t.Parallel()
	srv, cap := newHeaderCaptureServer(t, func(n int) string {
		if n == 1 {
			return toolCallThenTextFirst
		}
		return ""
	})
	sys, _ := newHTTPAgentSystem(t, t.TempDir(), map[string]string{
		"ARES_PROVIDER": "openai",
		"ARES_MODEL":    "test-model",
		"ARES_BASE_URL": srv.URL,
	})
	if _, err := sys.Run(context.Background(), RoleOrchestrator, "ephemeral", RunOptions{Ephemeral: true}); err != nil {
		t.Fatalf("Run ephemeral: %v", err)
	}
	ua, ses := cap.snapshot()
	if len(ses) != 2 {
		t.Fatalf("LLM requests = %d, want 2", len(ses))
	}
	assertAreUA(t, ua)
	if !strings.HasPrefix(ses[0], "ses_") || len(ses[0]) <= len("ses_") {
		t.Fatalf("ephemeral x-opencode-session = %q, want ses_<random>", ses[0])
	}
	if ses[0] != ses[1] {
		t.Errorf("ephemeral session id changed across run: %q vs %q", ses[0], ses[1])
	}
}

func TestLLMSessionHeaderEphemeralRunsDiffer(t *testing.T) {
	t.Parallel()
	srv, cap := newHeaderCaptureServer(t, nil)
	sys, _ := newHTTPAgentSystem(t, t.TempDir(), map[string]string{
		"ARES_PROVIDER": "openai",
		"ARES_MODEL":    "test-model",
		"ARES_BASE_URL": srv.URL,
	})
	for i := 0; i < 2; i++ {
		if _, err := sys.Run(context.Background(), RoleOrchestrator, "ephemeral", RunOptions{Ephemeral: true}); err != nil {
			t.Fatalf("Run ephemeral %d: %v", i, err)
		}
	}
	ua, ses := cap.snapshot()
	if len(ses) != 2 {
		t.Fatalf("LLM requests = %d, want 2", len(ses))
	}
	assertAreUA(t, ua)
	for i, got := range ses {
		if !strings.HasPrefix(got, "ses_") || len(got) <= len("ses_") {
			t.Fatalf("run %d x-opencode-session = %q, want ses_<random>", i, got)
		}
	}
	if ses[0] == ses[1] {
		t.Errorf("separate ephemeral runs share session id %q, want different ids", ses[0])
	}
}

func TestLLMSessionHeaderAutoCompactionInRun(t *testing.T) {
	t.Parallel()
	srv, cap := newHeaderCaptureServer(t, func(n int) string {
		if n == 1 {
			return `{"choices":[{"message":{"role":"assistant","content":"AUTO-SUMMARY"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`
		}
		return ""
	})
	sys, store := newHTTPAgentSystem(t, t.TempDir(), map[string]string{
		"ARES_PROVIDER":            "openai",
		"ARES_MODEL":               "test-model",
		"ARES_BASE_URL":            srv.URL,
		"ARES_CONTEXT_WINDOW":      "50",
		"ARES_COMPACT_RESERVE":     "10",
		"ARES_COMPACT_KEEP_TOKENS": "1",
	})
	sess, err := store.CreateSession("autocompact", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, content := range []string{"old message one", "old message two", "recent message"} {
		if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: content}); err != nil {
			t.Fatalf("AddMessage: %v", err)
		}
	}
	if _, err := sys.Run(context.Background(), RoleOrchestrator, "new question", RunOptions{SessionID: sess.ID}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	ua, ses := cap.snapshot()
	if len(ses) != 2 {
		t.Fatalf("LLM requests = %d, want 2 (auto-compaction + agent)", len(ses))
	}
	assertAreUA(t, ua)
	want := "ses_" + sess.ID
	for i, got := range ses {
		if got != want {
			t.Errorf("req %d x-opencode-session = %q, want %q", i, got, want)
		}
	}
}

func TestLLMSessionHeaderDelegateChild(t *testing.T) {
	t.Parallel()
	srv, cap := newHeaderCaptureServer(t, func(n int) string {
		if n == 1 {
			return `{"choices":[{"message":{"role":"assistant","content":"","tool_calls":[{"id":"call_del","type":"function","function":{"name":"delegate","arguments":"{\"agent\":\"worker\",\"description\":\"sub\",\"prompt\":\"do it\"}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`
		}
		return ""
	})
	sys, store := newHTTPAgentSystem(t, t.TempDir(), map[string]string{
		"ARES_PROVIDER": "openai",
		"ARES_MODEL":    "test-model",
		"ARES_BASE_URL": srv.URL,
	})
	parent, err := store.CreateSession("parent", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sys.Run(context.Background(), RoleOrchestrator, "delegate please", RunOptions{SessionID: parent.ID}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	ua, ses := cap.snapshot()
	if len(ses) != 3 {
		t.Fatalf("LLM requests = %d, want 3 (parent delegate, child, parent final)", len(ses))
	}
	assertAreUA(t, ua)
	parentHeader := "ses_" + parent.ID
	if ses[0] != parentHeader || ses[2] != parentHeader {
		t.Errorf("parent headers = %q / %q, want %q", ses[0], ses[2], parentHeader)
	}
	sessions, err := store.ListSessions()
	if err != nil {
		t.Fatal(err)
	}
	childID := ""
	for _, s := range sessions {
		if s.ParentSessionID == parent.ID {
			childID = s.ID
		}
	}
	if childID == "" {
		t.Fatalf("child session not found: %+v", sessions)
	}
	if ses[1] != "ses_"+childID {
		t.Errorf("child x-opencode-session = %q, want %q", ses[1], "ses_"+childID)
	}
	if ses[1] == parentHeader {
		t.Errorf("child session header must differ from parent")
	}
}

func TestLLMSessionHeaderCompaction(t *testing.T) {
	t.Parallel()
	srv, cap := newHeaderCaptureServer(t, nil)
	sys, store := newHTTPAgentSystem(t, t.TempDir(), map[string]string{
		"ARES_PROVIDER":            "openai",
		"ARES_MODEL":               "test-model",
		"ARES_BASE_URL":            srv.URL,
		"ARES_COMPACT_KEEP_TOKENS": "1",
	})
	sess, err := store.CreateSession("compact", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, content := range []string{"first old message", "second old message", "latest message"} {
		if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: content}); err != nil {
			t.Fatalf("AddMessage: %v", err)
		}
	}
	if _, err := sys.CompactSession(context.Background(), sess.ID, ""); err != nil {
		t.Fatalf("CompactSession: %v", err)
	}
	ua, ses := cap.snapshot()
	if len(ses) != 1 {
		t.Fatalf("LLM requests = %d, want 1", len(ses))
	}
	assertAreUA(t, ua)
	if want := "ses_" + sess.ID; ses[0] != want {
		t.Errorf("compaction x-opencode-session = %q, want %q", ses[0], want)
	}
}

func TestLLMSessionHeaderBranchSummary(t *testing.T) {
	t.Parallel()
	srv, cap := newHeaderCaptureServer(t, func(n int) string {
		return `{"choices":[{"message":{"role":"assistant","content":"SUMMARY"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`
	})
	sys, store := newHTTPAgentSystem(t, t.TempDir(), map[string]string{
		"ARES_PROVIDER": "openai",
		"ARES_MODEL":    "test-model",
		"ARES_BASE_URL": srv.URL,
	})
	sess, err := store.CreateSession("branch", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	add := func(contents ...string) {
		for _, content := range contents {
			if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: content}); err != nil {
				t.Fatalf("AddMessage: %v", err)
			}
		}
	}
	add("ROOT", "A-TWO", "A-THREE")
	entries, err := store.GetEntries(sess.ID)
	if err != nil || len(entries) < 3 {
		t.Fatalf("GetEntries: %v (%d)", err, len(entries))
	}
	if _, err := sys.SwitchBranch(context.Background(), sess.ID, entries[0].ID, false); err != nil {
		t.Fatalf("SwitchBranch to root: %v", err)
	}
	add("B-FOUR", "B-FIVE")
	if _, err := sys.SwitchBranch(context.Background(), sess.ID, entries[2].ID, true); err != nil {
		t.Fatalf("SwitchBranch summarize: %v", err)
	}
	ua, ses := cap.snapshot()
	if len(ses) != 1 {
		t.Fatalf("LLM requests = %d, want 1", len(ses))
	}
	assertAreUA(t, ua)
	if want := "ses_" + sess.ID; ses[0] != want {
		t.Errorf("branch summary x-opencode-session = %q, want %q", ses[0], want)
	}
}
