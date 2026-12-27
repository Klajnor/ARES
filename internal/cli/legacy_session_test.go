package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"ares/internal/storage"
)

func TestRunLegacyOrchestratorSessionContinueFork(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	_, _, dataDir := setupAutomationTest(t)
	startFakeLLM(t, "legacy answer")
	store := storage.New(dataDir)
	legacy, err := store.CreateSession("Legacy", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}

	var code int
	var out string
	// --session продолжает legacy-сессию оркестратора и запускает её как orchestrator
	out = captureStdout(t, func() {
		code = Run([]string{"run", "--mode", "json", "--session", legacy.ID, "continue legacy"})
	})
	if code != 0 {
		t.Fatalf("run --session legacy exit = %d\n%s", code, out)
	}
	recs := parseJSONLines(t, out)
	if recs[0]["type"] != "session" || recs[0]["id"] != legacy.ID || recs[0]["role"] != "orchestrator" {
		t.Fatalf("--session legacy header = %#v", recs[0])
	}
	sawText := false
	for _, rec := range recs {
		if rec["type"] == "assistant_text" && rec["text"] == "legacy answer" && rec["role"] == "orchestrator" {
			sawText = true
		}
	}
	if !sawText {
		t.Errorf("--session legacy did not return answer as orchestrator:\n%s", out)
	}

	// --continue выбирает последнюю primary-capable сессию (legacy orchestrator подходит)
	out = captureStdout(t, func() {
		code = Run([]string{"run", "--mode", "json", "--continue", "more"})
	})
	if code != 0 {
		t.Fatalf("run --continue legacy exit = %d\n%s", code, out)
	}
	recs = parseJSONLines(t, out)
	if recs[0]["type"] != "session" || recs[0]["id"] != legacy.ID || recs[0]["role"] != "orchestrator" {
		t.Errorf("--continue legacy header = %#v", recs[0])
	}

	// --fork legacy-сессии разрешён, клон сохраняет роль orchestrator
	out = captureStdout(t, func() {
		code = Run([]string{"run", "--mode", "json", "--fork", legacy.ID, "forked"})
	})
	if code != 0 {
		t.Fatalf("run --fork legacy exit = %d\n%s", code, out)
	}
	recs = parseJSONLines(t, out)
	if recs[0]["type"] != "session" || recs[0]["id"] == legacy.ID || recs[0]["role"] != "orchestrator" {
		t.Errorf("--fork legacy header = %#v", recs[0])
	}

	// subagent-only роль по-прежнему отклоняется
	workerSess, err := store.CreateSession("Worker", "worker", "")
	if err != nil {
		t.Fatal(err)
	}
	out = captureStdout(t, func() {
		code = Run([]string{"run", "--mode", "json", "--fork", workerSess.ID, "nope"})
	})
	if code == 0 {
		t.Errorf("--fork worker session must fail:\n%s", out)
	}
}

type capturedRequest struct {
	path  string
	model string
	tools []string
}

func TestRunLegacySessionAppliesOverridesAndTools(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	_, _, dataDir := setupAutomationTest(t)
	var mu sync.Mutex
	var reqs []capturedRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		rec := capturedRequest{path: r.URL.Path}
		if m, ok := body["model"].(string); ok {
			rec.model = m
		}
		switch tools := body["tools"].(type) {
		case []any:
			for _, raw := range tools {
				switch tl := raw.(type) {
				case map[string]any:
					if fn, ok := tl["function"].(map[string]any); ok {
						if name, ok := fn["name"].(string); ok {
							rec.tools = append(rec.tools, name)
						}
					} else if name, ok := tl["name"].(string); ok {
						rec.tools = append(rec.tools, name)
					}
				}
			}
		}
		mu.Lock()
		reqs = append(reqs, rec)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/messages" {
			_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"anthropic answer"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"openai answer"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("ARES_BASE_URL", srv.URL)
	t.Setenv("ARES_MODEL", "test-model")
	t.Setenv("ARES_MODEL_CONTEXT_DETECT", "0") // изоляция от GET <base>/models

	store := storage.New(dataDir)
	legacy, err := store.CreateSession("Legacy", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	var code int
	var out string

	// --model/--provider для legacy-сессии: запрос идёт через Anthropic API с override-моделью
	out = captureStdout(t, func() {
		code = Run([]string{"run", "--mode", "json", "--session", legacy.ID, "--model", "override-model", "--provider", "anthropic", "task one"})
	})
	if code != 0 {
		t.Fatalf("run legacy overrides exit = %d\n%s", code, out)
	}
	mu.Lock()
	got := append([]capturedRequest(nil), reqs...)
	mu.Unlock()
	if len(got) != 1 || got[0].path != "/v1/messages" || got[0].model != "override-model" {
		t.Fatalf("anthropic override request = %+v, want path=/v1/messages model=override-model", got)
	}

	// --tools ограничивает фактически исполняемую роль (orchestrator), а не только primary
	reqs = nil
	out = captureStdout(t, func() {
		code = Run([]string{"run", "--mode", "json", "--session", legacy.ID, "--model", "override-model-2", "--provider", "openai", "--tools", "self_read", "task two"})
	})
	if code != 0 {
		t.Fatalf("run legacy tools exit = %d\n%s", code, out)
	}
	mu.Lock()
	got = append([]capturedRequest(nil), reqs...)
	mu.Unlock()
	if len(got) != 1 || got[0].path != "/chat/completions" || got[0].model != "override-model-2" {
		t.Fatalf("openai override request = %+v", got)
	}
	if len(got[0].tools) != 1 || got[0].tools[0] != "self_read" {
		t.Errorf("legacy run role tools = %v, want [self_read]", got[0].tools)
	}

	// новая (primary) сессия по-прежнему получает override + лимит инструментов
	reqs = nil
	out = captureStdout(t, func() {
		code = Run([]string{"run", "--mode", "json", "--model", "new-model", "--tools", "self_read", "new task"})
	})
	if code != 0 {
		t.Fatalf("run primary exit = %d\n%s", code, out)
	}
	mu.Lock()
	got = append([]capturedRequest(nil), reqs...)
	mu.Unlock()
	if len(got) != 1 || got[0].model != "new-model" || len(got[0].tools) != 1 || got[0].tools[0] != "self_read" {
		t.Errorf("primary request = %+v", got)
	}
}

func TestRPCLegacySessionAppliesOverridesAndTools(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	_, settingsDir, dataDir := setupAutomationTest(t)
	var mu sync.Mutex
	var reqs []capturedRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		rec := capturedRequest{path: r.URL.Path}
		if m, ok := body["model"].(string); ok {
			rec.model = m
		}
		if tools, ok := body["tools"].([]any); ok {
			for _, raw := range tools {
				if tl, ok := raw.(map[string]any); ok {
					if fn, ok := tl["function"].(map[string]any); ok {
						if name, ok := fn["name"].(string); ok {
							rec.tools = append(rec.tools, name)
						}
					}
				}
			}
		}
		mu.Lock()
		reqs = append(reqs, rec)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"rpc answer"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("ARES_BASE_URL", srv.URL)
	t.Setenv("ARES_MODEL", "test-model")
	t.Setenv("ARES_MODEL_CONTEXT_DETECT", "0") // изоляция от GET <base>/models

	store := storage.New(dataDir)
	legacy, err := store.CreateSession("Legacy RPC", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	h := startRPCHarness(t, settingsDir, []string{"--session", legacy.ID, "--model", "rpc-override", "--provider", "openai", "--tools", "self_read"})
	h.in.send(`{"id":"p1","type":"prompt","message":"hello rpc"}`)
	recs := h.waitID("p1")
	if resp := findResponse(recs, "p1"); resp["success"] != true {
		t.Fatalf("rpc prompt failed: %#v\n%s", resp, h.out.String())
	}
	mu.Lock()
	got := append([]capturedRequest(nil), reqs...)
	mu.Unlock()
	if len(got) != 1 || got[0].model != "rpc-override" || len(got[0].tools) != 1 || got[0].tools[0] != "self_read" {
		t.Errorf("rpc legacy request = %+v", got)
	}
	h.in.send(`{"id":"g1","type":"get_state"}`)
	state := findResponse(h.waitID("g1"), "g1")
	if data, ok := state["data"].(map[string]any); !ok || data["model"] != "rpc-override" || data["provider"] != "openai" {
		t.Errorf("rpc legacy state = %#v", state)
	}
	h.in.send(`{"id":"s1","type":"shutdown"}`)
	h.waitID("s1")
	if code := h.waitExit(); code != 0 {
		t.Errorf("shutdown exit = %d", code)
	}
}
