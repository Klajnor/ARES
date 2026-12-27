package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"ares/internal/llm"
)

type sessionReqCapture struct {
	mu     sync.Mutex
	paths  []string
	auth   []string
	xKey   []string
	bodies []map[string]any
}

func (c *sessionReqCapture) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.bodies)
}

func (c *sessionReqCapture) last() (string, string, string, map[string]any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.bodies) == 0 {
		return "", "", "", nil
	}
	i := len(c.bodies) - 1
	return c.paths[i], c.auth[i], c.xKey[i], c.bodies[i]
}

func newOpenAICaptureServer(t *testing.T) (*httptest.Server, *sessionReqCapture) {
	t.Helper()
	cap := &sessionReqCapture{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		cap.mu.Lock()
		cap.paths = append(cap.paths, r.URL.Path)
		cap.auth = append(cap.auth, r.Header.Get("Authorization"))
		cap.xKey = append(cap.xKey, r.Header.Get("x-api-key"))
		cap.bodies = append(cap.bodies, body)
		cap.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`))
	}))
	t.Cleanup(srv.Close)
	return srv, cap
}

func newAnthropicCaptureServer(t *testing.T) (*httptest.Server, *sessionReqCapture) {
	t.Helper()
	cap := &sessionReqCapture{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		cap.mu.Lock()
		cap.paths = append(cap.paths, r.URL.Path)
		cap.auth = append(cap.auth, r.Header.Get("Authorization"))
		cap.xKey = append(cap.xKey, r.Header.Get("x-api-key"))
		cap.bodies = append(cap.bodies, body)
		cap.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":3,"output_tokens":2}}`))
	}))
	t.Cleanup(srv.Close)
	return srv, cap
}

func TestSessionModelOverrideUsesSessionConfig(t *testing.T) {
	t.Parallel()
	origSrv, origCap := newOpenAICaptureServer(t)
	overrideSrv, overrideCap := newOpenAICaptureServer(t)
	dir := t.TempDir()
	sys, store := newHTTPAgentSystem(t, dir, map[string]string{
		"ARES_PROVIDER":         "openai",
		"ARES_MODEL":            "role-model",
		"ARES_BASE_URL":         origSrv.URL,
		"ARES_REASONING_EFFORT": "low",
	})
	sess, err := store.CreateSession("override", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddModelChange(sess.ID, "openai", "override-model", overrideSrv.URL); err != nil {
		t.Fatalf("AddModelChange: %v", err)
	}
	if _, err := store.AddThinkingLevelChange(sess.ID, "high"); err != nil {
		t.Fatalf("AddThinkingLevelChange: %v", err)
	}
	out, err := sys.Run(context.Background(), RoleOrchestrator, "hi", RunOptions{SessionID: sess.ID})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if origCap.count() != 0 {
		t.Fatalf("role base URL must not be called, got %d calls", origCap.count())
	}
	if overrideCap.count() != 1 {
		t.Fatalf("override server calls = %d, want 1", overrideCap.count())
	}
	path, auth, _, body := overrideCap.last()
	if path != "/chat/completions" {
		t.Errorf("path = %q, want /chat/completions", path)
	}
	if auth != "Bearer sk-http" {
		t.Errorf("Authorization = %q", auth)
	}
	if body["model"] != "override-model" {
		t.Errorf("model = %v, want override-model", body["model"])
	}
	if body["reasoning_effort"] != "high" {
		t.Errorf("reasoning_effort = %v, want high", body["reasoning_effort"])
	}
	recs, err := store.GetUsage(out.SessionID)
	if err != nil || len(recs) != 1 {
		t.Fatalf("usage records = %+v, %v", recs, err)
	}
	rec := recs[0]
	if rec.Provider != "openai" || rec.Model != "override-model" || rec.ReasoningEffort != "high" {
		t.Errorf("usage record = %+v", rec)
	}
}

func TestSessionModelOverrideBranchLocal(t *testing.T) {
	t.Parallel()
	origSrv, origCap := newOpenAICaptureServer(t)
	srvA, capA := newOpenAICaptureServer(t)
	srvB, capB := newOpenAICaptureServer(t)
	dir := t.TempDir()
	sys, store := newHTTPAgentSystem(t, dir, map[string]string{
		"ARES_PROVIDER": "openai",
		"ARES_MODEL":    "role-model",
		"ARES_BASE_URL": origSrv.URL,
	})
	sess, err := store.CreateSession("branch", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: "start"}); err != nil {
		t.Fatal(err)
	}
	cur, err := store.GetSession(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	rootID := cur.LeafID
	if _, err := store.AddModelChange(sess.ID, "openai", "model-a", srvA.URL); err != nil {
		t.Fatalf("AddModelChange A: %v", err)
	}
	if _, err := store.SetSessionLeaf(sess.ID, rootID); err != nil {
		t.Fatalf("SetSessionLeaf root: %v", err)
	}
	if _, err := sys.Run(context.Background(), RoleOrchestrator, "hi", RunOptions{SessionID: sess.ID}); err != nil {
		t.Fatalf("Run on root: %v", err)
	}
	if origCap.count() != 1 || capA.count() != 0 {
		t.Fatalf("root branch: orig=%d A=%d, want 1/0", origCap.count(), capA.count())
	}
	_, _, _, body := origCap.last()
	if body["model"] != "role-model" {
		t.Errorf("root model = %v, want role-model", body["model"])
	}

	// Ветка B ответвляется от root.
	if _, err := store.AddModelChange(sess.ID, "openai", "model-b", srvB.URL); err != nil {
		t.Fatalf("AddModelChange B: %v", err)
	}
	if _, err := sys.Run(context.Background(), RoleOrchestrator, "hi", RunOptions{SessionID: sess.ID}); err != nil {
		t.Fatalf("Run on branch B: %v", err)
	}
	if capB.count() != 1 || capA.count() != 0 || origCap.count() != 1 {
		t.Fatalf("branch B: orig=%d A=%d B=%d, want 1/0/1", origCap.count(), capA.count(), capB.count())
	}
	_, _, _, body = capB.last()
	if body["model"] != "model-b" {
		t.Errorf("branch B model = %v, want model-b", body["model"])
	}

	// Возврат на ветку A.
	var entryA string
	entries, err := store.GetEntries(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Kind == "model_change" && e.Model == "model-a" {
			entryA = e.ID
		}
	}
	if entryA == "" {
		t.Fatal("model_change A entry not found")
	}
	if _, err := store.SetSessionLeaf(sess.ID, entryA); err != nil {
		t.Fatalf("SetSessionLeaf A: %v", err)
	}
	out, err := sys.Run(context.Background(), RoleOrchestrator, "hi", RunOptions{SessionID: sess.ID})
	if err != nil {
		t.Fatalf("Run on branch A: %v", err)
	}
	if capA.count() != 1 || capB.count() != 1 || origCap.count() != 1 {
		t.Fatalf("branch A: orig=%d A=%d B=%d, want 1/1/1", origCap.count(), capA.count(), capB.count())
	}
	_, _, _, body = capA.last()
	if body["model"] != "model-a" {
		t.Errorf("branch A model = %v, want model-a", body["model"])
	}
	recs, err := store.GetUsage(out.SessionID)
	if err != nil || len(recs) != 3 {
		t.Fatalf("usage records = %+v, %v", recs, err)
	}
	if recs[len(recs)-1].Model != "model-a" {
		t.Errorf("last usage model = %q, want model-a", recs[len(recs)-1].Model)
	}
}

func TestSessionModelOverrideThinkingUnset(t *testing.T) {
	t.Parallel()
	origSrv, origCap := newOpenAICaptureServer(t)
	srv, cap := newOpenAICaptureServer(t)
	dir := t.TempDir()
	sys, store := newHTTPAgentSystem(t, dir, map[string]string{
		"ARES_PROVIDER":         "openai",
		"ARES_MODEL":            "role-model",
		"ARES_BASE_URL":         origSrv.URL,
		"ARES_REASONING_EFFORT": "low",
	})
	sess, err := store.CreateSession("thinking", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddModelChange(sess.ID, "openai", "override-model", srv.URL); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddThinkingLevelChange(sess.ID, "high"); err != nil {
		t.Fatal(err)
	}
	if _, err := sys.Run(context.Background(), RoleOrchestrator, "hi", RunOptions{SessionID: sess.ID}); err != nil {
		t.Fatalf("Run high: %v", err)
	}
	_, _, _, body := cap.last()
	if body["reasoning_effort"] != "high" {
		t.Errorf("reasoning_effort = %v, want high", body["reasoning_effort"])
	}
	if _, err := store.AddThinkingLevelChange(sess.ID, ""); err != nil {
		t.Fatal(err)
	}
	out, err := sys.Run(context.Background(), RoleOrchestrator, "hi", RunOptions{SessionID: sess.ID})
	if err != nil {
		t.Fatalf("Run unset: %v", err)
	}
	_, _, _, body = cap.last()
	if _, ok := body["reasoning_effort"]; ok {
		t.Errorf("reasoning_effort must be omitted when unset, body=%v", body)
	}
	recs, err := store.GetUsage(out.SessionID)
	if err != nil || len(recs) != 2 {
		t.Fatalf("usage records = %+v, %v", recs, err)
	}
	if recs[1].ReasoningEffort != "" {
		t.Errorf("usage reasoning effort = %q, want empty", recs[1].ReasoningEffort)
	}
	if origCap.count() != 0 {
		t.Errorf("role base URL called %d times", origCap.count())
	}
}

func TestSessionModelOverrideCompaction(t *testing.T) {
	t.Parallel()
	origSrv, origCap := newOpenAICaptureServer(t)
	overrideSrv, overrideCap := newOpenAICaptureServer(t)
	dir := t.TempDir()
	sys, store := newHTTPAgentSystem(t, dir, map[string]string{
		"ARES_PROVIDER":            "openai",
		"ARES_MODEL":               "role-model",
		"ARES_BASE_URL":            origSrv.URL,
		"ARES_REASONING_EFFORT":    "low",
		"ARES_COMPACT_KEEP_TOKENS": "1",
	})
	sess, err := store.CreateSession("compact-override", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, content := range []string{"old one", "old two", "old three", "latest"} {
		if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: content}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.AddModelChange(sess.ID, "openai", "override-model", overrideSrv.URL); err != nil {
		t.Fatalf("AddModelChange: %v", err)
	}
	if _, err := store.AddThinkingLevelChange(sess.ID, "high"); err != nil {
		t.Fatalf("AddThinkingLevelChange: %v", err)
	}
	res, err := sys.CompactSession(context.Background(), sess.ID, "")
	if err != nil {
		t.Fatalf("CompactSession: %v", err)
	}
	if res.Summary != "ok" || res.RemovedMessages != 3 || res.KeptMessages != 1 {
		t.Fatalf("unexpected result: %+v", res)
	}
	if origCap.count() != 0 {
		t.Fatalf("role base URL called %d times, want 0", origCap.count())
	}
	if overrideCap.count() != 1 {
		t.Fatalf("override server calls = %d, want 1", overrideCap.count())
	}
	path, _, _, body := overrideCap.last()
	if path != "/chat/completions" {
		t.Errorf("path = %q, want /chat/completions", path)
	}
	if body["model"] != "override-model" {
		t.Errorf("model = %v, want override-model", body["model"])
	}
	if body["reasoning_effort"] != "high" {
		t.Errorf("reasoning_effort = %v, want high", body["reasoning_effort"])
	}
	recs, err := store.GetUsage(sess.ID)
	if err != nil || len(recs) != 1 {
		t.Fatalf("usage records = %+v, %v", recs, err)
	}
	if recs[0].Provider != "openai" || recs[0].Model != "override-model" || recs[0].ReasoningEffort != "high" {
		t.Errorf("usage record = %+v", recs[0])
	}
}

func TestSessionModelOverrideBranchSummary(t *testing.T) {
	t.Parallel()
	origSrv, origCap := newOpenAICaptureServer(t)
	overrideSrv, overrideCap := newOpenAICaptureServer(t)
	dir := t.TempDir()
	sys, store := newHTTPAgentSystem(t, dir, map[string]string{
		"ARES_PROVIDER":         "openai",
		"ARES_MODEL":            "role-model",
		"ARES_BASE_URL":         origSrv.URL,
		"ARES_REASONING_EFFORT": "low",
		"ARES_LANG":             "en",
	})
	sess, err := store.CreateSession("branch-summary-override", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	addMsg := func(content string) string {
		t.Helper()
		if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: content}); err != nil {
			t.Fatalf("AddMessage: %v", err)
		}
		cur, err := store.GetSession(sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		return cur.LeafID
	}
	rootID := addMsg("A-root")
	a2 := addMsg("A-two")
	if _, err := store.SetSessionLeaf(sess.ID, rootID); err != nil {
		t.Fatal(err)
	}
	addMsg("B-one")
	addMsg("B-two")
	if _, err := store.AddModelChange(sess.ID, "openai", "override-model", overrideSrv.URL); err != nil {
		t.Fatalf("AddModelChange: %v", err)
	}
	if _, err := store.AddThinkingLevelChange(sess.ID, "high"); err != nil {
		t.Fatalf("AddThinkingLevelChange: %v", err)
	}
	// Цель — сообщение a2 на ветке A; покидаемая ветка B попадает в сводку.
	summary, err := sys.SwitchBranch(context.Background(), sess.ID, a2, true)
	if err != nil {
		t.Fatalf("SwitchBranch: %v", err)
	}
	if summary != "ok" {
		t.Errorf("summary = %q, want ok", summary)
	}
	if origCap.count() != 0 {
		t.Fatalf("role base URL called %d times, want 0", origCap.count())
	}
	if overrideCap.count() != 1 {
		t.Fatalf("override server calls = %d, want 1", overrideCap.count())
	}
	path, _, _, body := overrideCap.last()
	if path != "/chat/completions" {
		t.Errorf("path = %q, want /chat/completions", path)
	}
	if body["model"] != "override-model" {
		t.Errorf("model = %v, want override-model", body["model"])
	}
	if body["reasoning_effort"] != "high" {
		t.Errorf("reasoning_effort = %v, want high", body["reasoning_effort"])
	}
	recs, err := store.GetUsage(sess.ID)
	if err != nil || len(recs) != 1 {
		t.Fatalf("usage records = %+v, %v", recs, err)
	}
	if recs[0].Provider != "openai" || recs[0].Model != "override-model" || recs[0].ReasoningEffort != "high" {
		t.Errorf("usage record = %+v", recs[0])
	}
}

func TestSessionModelOverrideAnthropic(t *testing.T) {
	t.Parallel()
	origSrv, origCap := newOpenAICaptureServer(t)
	anthSrv, anthCap := newAnthropicCaptureServer(t)
	dir := t.TempDir()
	sys, store := newHTTPAgentSystem(t, dir, map[string]string{
		"ARES_PROVIDER": "openai",
		"ARES_MODEL":    "role-model",
		"ARES_BASE_URL": origSrv.URL,
	})
	sess, err := store.CreateSession("anthropic", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddModelChange(sess.ID, "anthropic", "claude-override", anthSrv.URL); err != nil {
		t.Fatal(err)
	}
	out, err := sys.Run(context.Background(), RoleOrchestrator, "hi", RunOptions{SessionID: sess.ID})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if origCap.count() != 0 {
		t.Fatalf("orig server called %d times", origCap.count())
	}
	if anthCap.count() != 1 {
		t.Fatalf("anthropic server calls = %d, want 1", anthCap.count())
	}
	path, auth, xKey, body := anthCap.last()
	if path != "/v1/messages" {
		t.Errorf("path = %q, want /v1/messages", path)
	}
	if xKey != "sk-http" {
		t.Errorf("x-api-key = %q, want sk-http", xKey)
	}
	if auth != "" {
		t.Errorf("Authorization = %q, want empty", auth)
	}
	if body["model"] != "claude-override" {
		t.Errorf("model = %v, want claude-override", body["model"])
	}
	recs, err := store.GetUsage(out.SessionID)
	if err != nil || len(recs) != 1 {
		t.Fatalf("usage records = %+v, %v", recs, err)
	}
	if recs[0].Provider != "anthropic" || recs[0].Model != "claude-override" {
		t.Errorf("usage record = %+v", recs[0])
	}
}
