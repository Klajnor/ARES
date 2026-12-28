package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"ares/internal/agent"
	"ares/internal/providers"
)

type fbRecordingServer struct {
	mu       sync.Mutex
	requests []recordedLLMRequest
	server   *httptest.Server
}

func newFallback503Server(t *testing.T) *fbRecordingServer {
	t.Helper()
	s := &fbRecordingServer{}
	s.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			http.NotFound(w, r)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		model, _ := body["model"].(string)
		s.mu.Lock()
		s.requests = append(s.requests, recordedLLMRequest{Model: model, Auth: r.Header.Get("Authorization"), Body: body})
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, `{"error":{"message":"provider A down"}}`)
	}))
	t.Cleanup(s.server.Close)
	return s
}

func (s *fbRecordingServer) snapshot() []recordedLLMRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]recordedLLMRequest(nil), s.requests...)
}

func TestFallbackModelE2ETwoProviders(t *testing.T) {
	for _, tc := range []struct {
		name   string
		worker string
	}{
		{"preset", "alibaba/qwen4-max"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clearProviderKeyEnv(t)
			const primaryKey = "sk-fb-primary-A-1111"
			const fallbackKey = "sk-fb-fallback-B-2222"
			srvA := newFallback503Server(t)
			srvB := newRecordingLLMServer(t, func(call int, req recordedLLMRequest) any {
				return sseTextChunk("ответ от резервного провайдера")
			})
			for _, k := range []string{"HTTPS_PROXY", "HTTP_PROXY"} {
				t.Setenv(k, "http://127.0.0.1:1")
			}
			settingsDir := t.TempDir()
			modelsJSON := `{"providers": {
				"deepseek": {"api": "openai", "baseUrl": ` + jsonQuoteStr(srvA.server.URL) + `, "defaultModel": "deepseek-chat",
					"models": [{"id": "deepseek-chat", "context": 100000}]},
				"alibaba": {"api": "openai", "baseUrl": ` + jsonQuoteStr(srvB.server.URL) + `, "defaultModel": "qwen4-max", "needsKey": true,
					"models": [{"id": "qwen4-max", "context": 1000000}]}
			}}`
			agentsJSON := `{"default_agent": "orchestrator_smart", "agents": {
				"orchestrator_smart": {"model": "deepseek/deepseek-chat", "fallback": ["` + tc.worker + `"]}
			}}`
			env := appTestFixture(t, settingsDir, modelsJSON, agentsJSON)
			env["ARES_DATA_DIR"] = filepath.Join(t.TempDir(), "data")
			env["ARES_LLM_RETRIES"] = "1"
			env["ARES_MODEL_CONTEXT_DETECT"] = "0"
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			rt, err := New(Options{RootDir: root, Workspace: root, SettingsDir: settingsDir, Env: env})
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			defer rt.Close()
			if _, err := rt.SaveProviderKey("deepseek", "", primaryKey); err != nil {
				t.Fatalf("SaveProviderKey(deepseek): %v", err)
			}
			if _, err := rt.SaveProviderKey("alibaba", "", fallbackKey); err != nil {
				t.Fatalf("SaveProviderKey(alibaba): %v", err)
			}
			system, err := rt.NewAgentSystem(nil)
			if err != nil {
				t.Fatalf("NewAgentSystem: %v", err)
			}
			prep, err := rt.PrepareRun("", "do fallback task", "manual", "", "", nil)
			if err != nil {
				t.Fatalf("PrepareRun: %v", err)
			}
			out, err := system.Run(context.Background(), agent.RoleName(prep.Session.Role), prep.Input, agent.RunOptions{SessionID: prep.Session.ID})
			if err != nil {
				t.Fatalf("Run: %v (A=%d B=%d)", err, len(srvA.snapshot()), len(srvB.snapshot()))
			}
			if out == nil || !strings.Contains(out.Text, "ответ от резервного провайдера") {
				t.Errorf("outcome = %+v, want fallback text", out)
			}
			reqA := srvA.snapshot()
			reqB := srvB.snapshot()
			if len(reqA) < 1 {
				t.Errorf("server A calls = %d, want >= 1", len(reqA))
			}
			for i, r := range reqA {
				if r.Auth != "Bearer "+primaryKey {
					t.Errorf("A[%d] Authorization = %q, want primary key", i, r.Auth)
				}
				if strings.Contains(r.Auth, fallbackKey) {
					t.Errorf("A[%d] got fallback key: %q", i, r.Auth)
				}
			}
			if len(reqB) != 1 {
				t.Errorf("server B calls = %d, want exactly 1", len(reqB))
			}
			for i, r := range reqB {
				if r.Auth != "Bearer "+fallbackKey {
					t.Errorf("B[%d] Authorization = %q, want fallback key", i, r.Auth)
				}
				if strings.Contains(r.Auth, primaryKey) {
					t.Errorf("B[%d] got primary key: %q", i, r.Auth)
				}
				if r.Model != "qwen4-max" {
					t.Errorf("B[%d] model = %q, want qwen4-max", i, r.Model)
				}
			}
			msgs, err := rt.Storage.GetMessages(prep.Session.ID)
			if err != nil {
				t.Fatal(err)
			}
			userCount := 0
			for _, m := range msgs {
				if m.Role == "user" && strings.Contains(m.Content, "do fallback task") {
					userCount++
				}
			}
			if userCount != 1 {
				t.Errorf("session user messages = %d, want 1 (no fallback duplication): %+v", userCount, msgs)
			}
			if last := msgs[len(msgs)-1]; last.Role != "assistant" || !strings.Contains(last.Content, "ответ от резервного провайдера") {
				t.Errorf("last session message = %+v", last)
			}
		})
	}
}

func TestFallbackModelMissingKeySkipsCandidate(t *testing.T) {
	clearProviderKeyEnv(t)
	const primaryKey = "sk-fb-primary-A-1111"
	for _, p := range providers.Presets() {
		if p.ID == "alibaba" {
			for _, envName := range p.KeyEnvList() {
				t.Setenv(envName, "")
			}
		}
	}
	srvA := newFallback503Server(t)
	srvB := newRecordingLLMServer(t, func(call int, req recordedLLMRequest) any {
		return sseTextChunk("must not be called")
	})
	for _, k := range []string{"HTTPS_PROXY", "HTTP_PROXY"} {
		t.Setenv(k, "http://127.0.0.1:1")
	}
	settingsDir := t.TempDir()
	modelsJSON := `{"providers": {
		"deepseek": {"api": "openai", "baseUrl": ` + jsonQuoteStr(srvA.server.URL) + `, "defaultModel": "deepseek-chat",
			"models": [{"id": "deepseek-chat"}]},
		"alibaba": {"api": "openai", "baseUrl": ` + jsonQuoteStr(srvB.server.URL) + `, "defaultModel": "qwen4-max", "needsKey": true,
			"keyEnv": "ALIBABA_FALLBACK_TEST_KEY", "models": [{"id": "qwen4-max"}]}
	}}`
	t.Setenv("ALIBABA_FALLBACK_TEST_KEY", "")
	agentsJSON := `{"default_agent": "orchestrator_smart", "agents": {
		"orchestrator_smart": {"model": "deepseek/deepseek-chat", "fallback": ["alibaba/qwen4-max"]}
	}}`
	env := appTestFixture(t, settingsDir, modelsJSON, agentsJSON)
	env["ARES_DATA_DIR"] = filepath.Join(t.TempDir(), "data")
	env["ARES_LLM_RETRIES"] = "0"
	env["ARES_MODEL_CONTEXT_DETECT"] = "0"
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rt, err := New(Options{RootDir: root, Workspace: root, SettingsDir: settingsDir, Env: env})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer rt.Close()
	if _, err := rt.SaveProviderKey("deepseek", "", primaryKey); err != nil {
		t.Fatalf("SaveProviderKey: %v", err)
	}
	system, err := rt.NewAgentSystem(nil)
	if err != nil {
		t.Fatalf("NewAgentSystem: %v", err)
	}
	prep, err := rt.PrepareRun("", "task without fallback key", "manual", "", "", nil)
	if err != nil {
		t.Fatalf("PrepareRun: %v", err)
	}
	if _, err := system.Run(context.Background(), agent.RoleName(prep.Session.Role), prep.Input, agent.RunOptions{SessionID: prep.Session.ID}); err == nil {
		t.Fatal("turn must fail: fallback provider has NeedsKey and no key")
	}
	if n := len(srvB.snapshot()); n != 0 {
		t.Errorf("keyless fallback candidate was called: B requests = %d", n)
	}
	reqA := srvA.snapshot()
	if len(reqA) == 0 {
		t.Fatal("primary server A received no requests")
	}
	for i, r := range reqA {
		if r.Auth != "Bearer "+primaryKey {
			t.Errorf("A[%d] Auth = %q, want primary key", i, r.Auth)
		}
	}
}
