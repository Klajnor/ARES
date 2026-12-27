package app

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"

	"ares/internal/agent"
	"ares/internal/llm"
)

// TestModelsJSONRuntimeSettingsE2E: реальная сборка приложения (app.New + Runtime.NewAgentSystem,
// без LLMFactory) и реальный AgentSystem.Run против httptest-сервера проверяют, что
// NewAgentSystem передаёт в AgentSystem список провайдеров из models.json (providers.Load,
// а не только встроенные Presets): заголовки и keyEnv, кламп max_tokens по maxTokens модели,
// подавление reasoning_effort (noReasoningEffort при ReasoningEffort=high) и локальный расчёт
// CostUSD в записанной usage-записи LLM-вызова.
func TestModelsJSONRuntimeSettingsE2E(t *testing.T) {
	const (
		envKey = "ACME_E2E_API_KEY"
		secret = "acme-e2e-secret-123456"
	)
	t.Setenv(envKey, secret)
	t.Setenv("AI_API_KEY", "")
	t.Setenv("ARES_API_KEY", "")

	var mu sync.Mutex
	var gotHeaders http.Header
	var gotBody map[string]any
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			http.NotFound(w, r)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		mu.Lock()
		calls++
		if calls == 1 {
			gotHeaders = r.Header.Clone()
			gotBody = body
		}
		mu.Unlock()
		// Агент вызывает клиент через ChatStream (SSE): текст, затем чанк с usage и [DONE].
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"OK\"},\"finish_reason\":\"stop\"}]}\n\n" +
			"data: {\"choices\":[],\"usage\":{\"prompt_tokens\":1000,\"completion_tokens\":500,\"total_tokens\":1500}}\n\n" +
			"data: [DONE]\n\n"))
	}))
	defer srv.Close()

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	settingsDir := t.TempDir()
	modelsJSON := `{
		"providers": {
			"acme-e2e": {
				"name": "Acme E2E",
				"api": "openai",
				"baseUrl": ` + strconv.Quote(srv.URL) + `,
				"keyEnv": "ACME_E2E_API_KEY",
				"headers": {"X-Custom": "abc", "api-key": "{apiKey}"},
				"defaultModel": "m1",
				"models": [
					{"id": "m1", "context": 64000, "maxTokens": 4096, "noReasoningEffort": true, "cost": {"input": 2, "output": 4}}
				]
			}
		}
	}`
	if err := os.WriteFile(filepath.Join(settingsDir, "models.json"), []byte(modelsJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	env := map[string]string{
		"ARES_LANG":             "en",
		"ARES_DATA_DIR":         filepath.Join(t.TempDir(), "data"),
		"ARES_PROVIDER":         "openai",
		"ARES_BASE_URL":         srv.URL,
		"ARES_MODEL":            "m1",
		"ARES_REASONING_EFFORT": "high",
		envKey:                  secret,
	}
	rt, err := New(Options{RootDir: root, Workspace: root, SettingsDir: settingsDir, Env: env})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer rt.Close()
	if rt.Config.APIKey != secret {
		t.Fatalf("Config.APIKey = %q, want keyEnv secret", rt.Config.APIKey)
	}

	system, err := rt.NewAgentSystem(nil)
	if err != nil {
		t.Fatalf("NewAgentSystem: %v", err)
	}
	prep, err := rt.PrepareRun("", "hi", "manual", "", "", nil)
	if err != nil {
		t.Fatalf("PrepareRun: %v", err)
	}
	out, err := system.Run(context.Background(), agent.RoleName(prep.Session.Role), prep.Input, agent.RunOptions{SessionID: prep.Session.ID})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Text != "OK" {
		t.Errorf("Run text = %q, want OK", out.Text)
	}

	mu.Lock()
	nCalls, headers, body := calls, gotHeaders, gotBody
	mu.Unlock()
	if nCalls != 1 {
		t.Fatalf("LLM вызовов = %d, want 1", nCalls)
	}
	if headers == nil || body == nil {
		t.Fatal("сервер не получил запрос")
	}
	if got := headers.Get("X-Custom"); got != "abc" {
		t.Errorf("X-Custom = %q, want abc", got)
	}
	if got := headers.Get("api-key"); got != secret {
		t.Errorf("api-key = %q, want %q", got, secret)
	}
	if got := headers.Get("Authorization"); got != "Bearer "+secret {
		t.Errorf("Authorization = %q, want Bearer <key>", got)
	}
	if got, ok := body["max_tokens"]; !ok || got != float64(4096) {
		t.Errorf("max_tokens = %v (present=%v), want 4096 (кламп по maxTokens модели)", got, ok)
	}
	if _, ok := body["max_completion_tokens"]; ok {
		t.Errorf("max_completion_tokens не должен отправляться: %v", body["max_completion_tokens"])
	}
	if got, ok := body["reasoning_effort"]; ok {
		t.Errorf("reasoning_effort не должен отправляться при noReasoningEffort (ReasoningEffort=high): %v", got)
	}

	recs, err := rt.Storage.GetUsage(out.SessionID)
	if err != nil {
		t.Fatalf("GetUsage: %v", err)
	}
	var llmRecs []llm.UsageRecord
	for _, rec := range recs {
		if rec.Kind == "" {
			llmRecs = append(llmRecs, rec)
		}
	}
	if len(llmRecs) != 1 {
		t.Fatalf("LLM usage-записей = %d, want 1 (всего записей %d)", len(llmRecs), len(recs))
	}
	rec := llmRecs[0]
	if rec.PromptTokens != 1000 || rec.CompletionTokens != 500 {
		t.Errorf("usage tokens = %d/%d, want 1000/500", rec.PromptTokens, rec.CompletionTokens)
	}
	// (1000*2 + 500*4) / 1e6 = 0.004 (CostRates из cost модели: input 2, output 4).
	if math.Abs(rec.CostUSD-0.004) >= 1e-9 {
		t.Errorf("CostUSD = %v, want 0.004 (локальный расчёт по cost модели)", rec.CostUSD)
	}
}
