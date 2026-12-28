package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"ares/internal/agent"
)

// fbModelServer — httptest-сервер: failModel получает 503, остальные модели — SSE-текст.
type fbModelServer struct {
	mu       sync.Mutex
	requests []recordedLLMRequest
	server   *httptest.Server
}

func newFBModelServer(t *testing.T, failModel, reply string) *fbModelServer {
	t.Helper()
	s := &fbModelServer{}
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
		if model == failModel {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, `{"error":{"message":"primary model down"}}`)
			return
		}
		writeSSEPayload(w, sseTextChunk(reply))
	}))
	t.Cleanup(s.server.Close)
	return s
}

func (s *fbModelServer) snapshot() []recordedLLMRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]recordedLLMRequest(nil), s.requests...)
}

// TestFallbackKeyDifferentProviderWithRoleEnvKey: роль с api_key_env/ARES_<ROLE>_API_KEY
// ходит на свой primary-ключ, а fallback на ДРУГОМ провайдере (alibaba) получает
// сохранённый ключ своего бакета, а не ролевой env-ключ и не пустой ключ.
func TestFallbackKeyDifferentProviderWithRoleEnvKey(t *testing.T) {
	for _, tc := range []struct {
		name         string
		useAPIKeyEnv bool
	}{
		{"ares_role_env", false},
		{"api_key_env", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clearProviderKeyEnv(t)
			const roleKey = "sk-role-env-key-MAIN-111"
			const fbKey = "sk-alibaba-fb-key-222"
			if tc.useAPIKeyEnv {
				t.Setenv("ORCH_FB_TEST_KEY", roleKey)
			} else {
				t.Setenv("ARES_ORCHESTRATOR_SMART_API_KEY", roleKey)
			}
			srvA := newFBModelServer(t, "deepseek-chat", "")
			srvB := newFBModelServer(t, "", "ответ от alibaba")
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
			roleJSON := `{"model": "deepseek/deepseek-chat", "fallback": ["alibaba/qwen4-max"]`
			if tc.useAPIKeyEnv {
				roleJSON += `, "api_key_env": "ORCH_FB_TEST_KEY"`
			}
			roleJSON += `}`
			agentsJSON := `{"default_agent": "orchestrator_smart", "agents": {"orchestrator_smart": ` + roleJSON + `}}`
			env := appTestFixture(t, settingsDir, modelsJSON, agentsJSON)
			env["ARES_DATA_DIR"] = filepath.Join(t.TempDir(), "data")
			if tc.useAPIKeyEnv {
				env["ORCH_FB_TEST_KEY"] = roleKey
			} else {
				env["ARES_ORCHESTRATOR_SMART_API_KEY"] = roleKey
			}
			env["ARES_LLM_RETRIES"] = "1"
			env["ARES_MODEL_CONTEXT_DETECT"] = "0"
			rt, _ := openCodeTestRuntime(t, settingsDir, env)
			if _, err := rt.SaveProviderKey("alibaba", "", fbKey); err != nil {
				t.Fatalf("SaveProviderKey(alibaba): %v", err)
			}
			system, err := rt.NewAgentSystem(nil)
			if err != nil {
				t.Fatalf("NewAgentSystem: %v", err)
			}
			prep, err := rt.PrepareRun("", "fallback role env key task", "manual", "", "", nil)
			if err != nil {
				t.Fatalf("PrepareRun: %v", err)
			}
			out, err := system.Run(context.Background(), agent.RoleName(prep.Session.Role), prep.Input, agent.RunOptions{SessionID: prep.Session.ID})
			if err != nil {
				t.Fatalf("Run: %v (A=%d B=%d)", err, len(srvA.snapshot()), len(srvB.snapshot()))
			}
			if out == nil || !strings.Contains(out.Text, "ответ от alibaba") {
				t.Errorf("outcome = %+v, want fallback text", out)
			}
			reqA := srvA.snapshot()
			reqB := srvB.snapshot()
			if len(reqA) == 0 {
				t.Fatal("primary server A received no requests")
			}
			for i, r := range reqA {
				if r.Auth != "Bearer "+roleKey {
					t.Errorf("A[%d] Authorization = %q, want role env key", i, r.Auth)
				}
			}
			if len(reqB) != 1 {
				t.Errorf("fallback server B requests = %d, want exactly 1", len(reqB))
			}
			for i, r := range reqB {
				if r.Auth != "Bearer "+fbKey {
					t.Errorf("B[%d] Authorization = %q, want alibaba bucket key", i, r.Auth)
				}
				if strings.Contains(r.Auth, roleKey) {
					t.Errorf("B[%d] got role env key: %q", i, r.Auth)
				}
				if r.Model != "qwen4-max" {
					t.Errorf("B[%d] model = %q, want qwen4-max", i, r.Model)
				}
			}
		})
	}
}

// TestFallbackKeySameEndpointInheritsRoleKey: fallback на другую модель ТОГО ЖЕ
// провайдера/endpoint наследует ключ базовой роли (включая api_key_env), а не
// теряет его из-за сброшенного APIKeyEnv/roleHasExplicitKeyEnv.
func TestFallbackKeySameEndpointInheritsRoleKey(t *testing.T) {
	clearProviderKeyEnv(t)
	const roleKey = "sk-same-endpoint-role-key-333"
	t.Setenv("MY_PROXY_ROLE_KEY", roleKey)
	srvX := newFBModelServer(t, "model-main", "резерв на том же endpoint")
	for _, k := range []string{"HTTPS_PROXY", "HTTP_PROXY"} {
		t.Setenv(k, "http://127.0.0.1:1")
	}
	settingsDir := t.TempDir()
	modelsJSON := `{"providers": {
		"deepseek": {"api": "openai", "baseUrl": ` + jsonQuoteStr(srvX.server.URL) + `, "defaultModel": "model-main",
			"models": [{"id": "model-main", "context": 100000}, {"id": "model-backup", "context": 100000}]}
	}}`
	agentsJSON := `{"default_agent": "orchestrator_smart", "agents": {
		"orchestrator_smart": {"model": "deepseek/model-main", "fallback": ["model-backup"], "api_key_env": "MY_PROXY_ROLE_KEY"}
	}}`
	env := appTestFixture(t, settingsDir, modelsJSON, agentsJSON)
	env["ARES_DATA_DIR"] = filepath.Join(t.TempDir(), "data")
	env["MY_PROXY_ROLE_KEY"] = roleKey
	env["ARES_LLM_RETRIES"] = "1"
	env["ARES_MODEL_CONTEXT_DETECT"] = "0"
	rt, _ := openCodeTestRuntime(t, settingsDir, env)
	system, err := rt.NewAgentSystem(nil)
	if err != nil {
		t.Fatalf("NewAgentSystem: %v", err)
	}
	prep, err := rt.PrepareRun("", "same endpoint fallback task", "manual", "", "", nil)
	if err != nil {
		t.Fatalf("PrepareRun: %v", err)
	}
	out, err := system.Run(context.Background(), agent.RoleName(prep.Session.Role), prep.Input, agent.RunOptions{SessionID: prep.Session.ID})
	if err != nil {
		t.Fatalf("Run: %v (requests=%d)", err, len(srvX.snapshot()))
	}
	if out == nil || !strings.Contains(out.Text, "резерв на том же endpoint") {
		t.Errorf("outcome = %+v, want same-endpoint fallback text", out)
	}
	reqs := srvX.snapshot()
	mainCount, backupCount := 0, 0
	for i, r := range reqs {
		if r.Auth != "Bearer "+roleKey {
			t.Errorf("req[%d] model=%s Authorization = %q, want role key on same endpoint", i, r.Model, r.Auth)
		}
		switch r.Model {
		case "model-main":
			mainCount++
		case "model-backup":
			backupCount++
		}
	}
	if mainCount == 0 {
		t.Error("primary model-main received no requests")
	}
	if backupCount != 1 {
		t.Errorf("fallback model-backup requests = %d, want exactly 1", backupCount)
	}
}
