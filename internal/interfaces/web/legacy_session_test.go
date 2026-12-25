package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ares/internal/agent"
)

func TestMessagesAcceptsLegacyOrchestratorSession(t *testing.T) {
	env := newTestEnv(t, "en", map[agent.RoleName][]fakeStep{
		agent.RoleOrchestrator: {{text: "legacy answer"}},
	})
	srv := httptest.NewServer(NewServer(env.rt).Handler())
	defer srv.Close()

	legacy, err := env.store.CreateSession("Legacy", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Post(srv.URL+"/api/sessions/"+legacy.ID+"/messages", "application/json", strings.NewReader(`{"text":"hello legacy"}`))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("legacy orchestrator messages status = %d %s", resp.StatusCode, raw)
	}
	events := parseSSE(t, string(raw))
	sawText := false
	for _, ev := range events {
		if ev["type"] == "assistant_text" && ev["text"] == "legacy answer" && ev["role"] == "orchestrator" {
			sawText = true
		}
	}
	if !sawText {
		t.Errorf("legacy orchestrator SSE did not answer as orchestrator:\n%s", raw)
	}

	// worker-сессия по-прежнему отклоняется
	workerSess, _ := env.store.CreateSession("Worker", "worker", "")
	if resp, _ := doJSON(t, http.MethodPost, srv.URL+"/api/sessions/"+workerSess.ID+"/messages", map[string]any{"text": "x"}); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("worker session status = %d, want 400", resp.StatusCode)
	}
}
