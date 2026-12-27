package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"ares/internal/agent"
)

const (
	orchestrationDeepSeekKey = "sk-deepseek-key-AAAA-111"
	orchestrationAlibabaKey  = "sk-alibaba-key-BBBB-222"
)

type recordedLLMRequest struct {
	Model string
	Auth  string
	Body  map[string]any
}

type recordingLLMServer struct {
	mu       sync.Mutex
	requests []recordedLLMRequest
	handler  func(call int, req recordedLLMRequest) any
	server   *httptest.Server
}

func newRecordingLLMServer(t *testing.T, handler func(call int, req recordedLLMRequest) any) *recordingLLMServer {
	t.Helper()
	s := &recordingLLMServer{handler: handler}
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
		call := len(s.requests)
		s.mu.Unlock()
		payload := s.handler(call, recordedLLMRequest{Model: model, Auth: r.Header.Get("Authorization"), Body: body})
		writeSSEPayload(w, payload)
	}))
	t.Cleanup(s.server.Close)
	return s
}

func (s *recordingLLMServer) snapshot() []recordedLLMRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]recordedLLMRequest(nil), s.requests...)
}

func writeSSEPayload(w http.ResponseWriter, payload any) {
	w.Header().Set("Content-Type", "text/event-stream")
	chunks, ok := payload.([]any)
	if !ok {
		chunks = []any{payload}
	}
	for _, c := range chunks {
		b, _ := json.Marshal(c)
		_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
	}
	_, _ = io.WriteString(w, "data: [DONE]\n\n")
}

func sseTextChunk(text string) map[string]any {
	return map[string]any{"choices": []any{map[string]any{
		"index":         0,
		"delta":         map[string]any{"role": "assistant", "content": text},
		"finish_reason": "stop",
	}}}
}

func sseToolCallChunk(name, arguments string) map[string]any {
	return map[string]any{"choices": []any{map[string]any{
		"index": 0,
		"delta": map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{
			"index":    0,
			"id":       "call_1",
			"type":     "function",
			"function": map[string]any{"name": name, "arguments": arguments},
		}}},
		"finish_reason": "tool_calls",
	}}}
}

// messagesContainToolResult проверяет, что в истории запроса есть tool-сообщение с текстом.
func messagesContainToolResult(body map[string]any, want string) bool {
	msgs, _ := body["messages"].([]any)
	for _, raw := range msgs {
		m, _ := raw.(map[string]any)
		if m == nil || m["role"] != "tool" {
			continue
		}
		content, _ := m["content"].(string)
		if strings.Contains(content, want) {
			return true
		}
	}
	return false
}

func clearProviderKeyEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{
		"AI_API_KEY", "ARES_API_KEY", "DEEPSEEK_API_KEY", "DASHSCOPE_API_KEY",
		"OPENAI_API_KEY", "GEMINI_API_KEY", "GOOGLE_API_KEY", "OPENCODE_API_KEY",
		"ARES_ORCHESTRATOR_SMART_API_KEY", "ARES_ORCHESTRATOR_API_KEY", "ARES_WORKER_API_KEY",
		"ARES_REVIEWER_API_KEY", "ARES_VERY_SMART_API_KEY", "ARES_AGENTS_FILE", "ARES_ROLES_FILE",
	} {
		t.Setenv(k, "")
		_ = os.Unsetenv(k)
	}
}

func writeOrchestrationFixture(t *testing.T, srvA, srvB string, workerAgent string) (string, map[string]string) {
	t.Helper()
	settingsDir := t.TempDir()
	modelsJSON := `{"providers": {
		"deepseek": {"api": "openai", "baseUrl": ` + fmt.Sprintf("%q", srvA) + `, "defaultModel": "deepseek-chat",
			"models": [{"id": "deepseek-chat", "context": 100000}]},
		"alibaba": {"api": "openai", "baseUrl": ` + fmt.Sprintf("%q", srvB) + `, "defaultModel": "qwen4-max",
			"models": [{"id": "qwen4-max", "context": 1000000, "maxTokens": 32768}]}
	}}`
	if err := os.WriteFile(filepath.Join(settingsDir, "models.json"), []byte(modelsJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	agentsJSON := `{"default_agent": "orchestrator_smart", "agents": {
		"orchestrator_smart": {"model": "deepseek/deepseek-chat", "thinking": "low"},
		"worker-very-smart": ` + workerAgent + `
	}}`
	if err := os.WriteFile(filepath.Join(settingsDir, "agents.json"), []byte(agentsJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	return settingsDir, map[string]string{
		"ARES_LANG":     "en",
		"ARES_PROVIDER": "openai",
		"ARES_BASE_URL": srvA,
		"ARES_MODEL":    "deepseek-chat",
	}
}

// runOrchestrationCase — сквозной сценарий: orchestrator_smart (deepseek, сервер A) делегирует
// worker-very-smart (alibaba, сервер B); проверяются ключи и модели каждого запроса.
func runOrchestrationCase(t *testing.T, workerAgent string, withAlibabaKey bool) error {
	t.Helper()
	clearProviderKeyEnv(t)
	srvA := newRecordingLLMServer(t, func(call int, req recordedLLMRequest) any {
		if call == 1 {
			args := `{"agent":"worker-very-smart","description":"work","prompt":"implement task"}`
			return sseToolCallChunk("delegate", args)
		}
		if !messagesContainToolResult(req.Body, "done by B") {
			return sseTextChunk("missing tool result")
		}
		return sseTextChunk("orchestrator final done")
	})
	srvB := newRecordingLLMServer(t, func(call int, req recordedLLMRequest) any {
		return sseTextChunk("done by B")
	})
	settingsDir, env := writeOrchestrationFixture(t, srvA.server.URL, srvB.server.URL, workerAgent)
	env["ARES_DATA_DIR"] = filepath.Join(t.TempDir(), "data")
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rt, err := New(Options{RootDir: root, Workspace: root, SettingsDir: settingsDir, Env: env})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer rt.Close()
	if _, err := rt.SaveProviderKey("deepseek", "", orchestrationDeepSeekKey); err != nil {
		t.Fatalf("SaveProviderKey(deepseek): %v", err)
	}
	if withAlibabaKey {
		if _, err := rt.SaveProviderKey("alibaba", "", orchestrationAlibabaKey); err != nil {
			t.Fatalf("SaveProviderKey(alibaba): %v", err)
		}
	}
	// Ключи ролей после живого обновления: своя корзина провайдера, без утечки чужого ключа.
	if w := rt.Roles.Role("worker-very-smart"); w == nil {
		t.Fatal("worker-very-smart missing")
	} else if withAlibabaKey && w.APIKey != orchestrationAlibabaKey {
		t.Errorf("worker-very-smart APIKey = %q, want alibaba key", w.APIKey)
	} else if !withAlibabaKey && w.APIKey != "" {
		t.Errorf("worker-very-smart APIKey = %q, want empty (no leak of deepseek key)", w.APIKey)
	}
	system, err := rt.NewAgentSystem(nil)
	if err != nil {
		t.Fatalf("NewAgentSystem: %v", err)
	}
	prep, err := rt.PrepareRun("", "do the task", "manual", "", "", nil)
	if err != nil {
		t.Fatalf("PrepareRun: %v", err)
	}
	out, runErr := system.Run(context.Background(), agent.RoleName(prep.Session.Role), prep.Input, agent.RunOptions{SessionID: prep.Session.ID})
	reqA := srvA.snapshot()
	reqB := srvB.snapshot()
	if runErr != nil {
		t.Fatalf("Run: %v (A calls=%d B calls=%d)", runErr, len(reqA), len(reqB))
	}
	if out == nil || !strings.Contains(out.Text, "orchestrator final done") {
		t.Errorf("outcome = %+v, want final text", out)
	}
	if len(reqA) < 2 {
		t.Errorf("server A calls = %d, want >= 2", len(reqA))
	}
	for i, r := range reqA {
		if r.Auth != "Bearer "+orchestrationDeepSeekKey {
			t.Errorf("A[%d] Authorization = %q, want deepseek key", i, r.Auth)
		}
		if r.Model == "qwen4-max" {
			t.Errorf("A[%d] model = qwen4-max, must be deepseek-chat", i)
		}
	}
	if len(reqB) < 1 {
		t.Errorf("server B calls = %d, want >= 1", len(reqB))
	}
	for i, r := range reqB {
		if r.Model != "qwen4-max" {
			t.Errorf("B[%d] model = %q, want qwen4-max", i, r.Model)
		}
		if withAlibabaKey {
			if r.Auth != "Bearer "+orchestrationAlibabaKey {
				t.Errorf("B[%d] Authorization = %q, want alibaba key", i, r.Auth)
			}
			if strings.Contains(r.Auth, "AAAA") {
				t.Errorf("B[%d] got deepseek key: %q", i, r.Auth)
			}
		} else if r.Auth != "" {
			t.Errorf("B[%d] Authorization = %q, want empty (no key for alibaba)", i, r.Auth)
		}
	}
	return nil
}

func TestOrchestrationTwoProvidersModelPreset(t *testing.T) {
	// Подтест 1: модель alibaba через "preset/model".
	if err := runOrchestrationCase(t, `{"model": "alibaba/qwen4-max", "thinking": "low"}`, true); err != nil {
		t.Fatal(err)
	}
}

func TestOrchestrationTwoProvidersExplicitProviderID(t *testing.T) {
	// Подтест 2: "model": "qwen4-max", "provider": "alibaba".
	if err := runOrchestrationCase(t, `{"model": "qwen4-max", "provider": "alibaba", "thinking": "low"}`, true); err != nil {
		t.Fatal(err)
	}
}

// TestOrchestrationMissingAlibabaKeyNoLeak: без ключа alibaba роль не наследует
// сохранённый ключ DeepSeek и идёт на сервер B без Authorization.
func TestOrchestrationMissingAlibabaKeyNoLeak(t *testing.T) {
	if err := runOrchestrationCase(t, `{"model": "alibaba/qwen4-max", "thinking": "low"}`, false); err != nil {
		t.Fatal(err)
	}
}
