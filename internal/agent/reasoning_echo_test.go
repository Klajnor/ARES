package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/config"
	"ares/internal/llm"
	"ares/internal/providers"
	"ares/internal/roles"
	"ares/internal/tools"
)

// writeEchoModelsJSON создаёт временный models.json с провайдером acme, у которого явно
// задан reasoningContentEcho: true.
func writeEchoModelsJSON(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	content := `{"providers": {"openai": {"baseUrl": "https://proxy.example/v1", "apiKey": "k", "needsKey": false, "reasoningContentEcho": true, "models": [{"id": "gpt-5"}]}}}`
	if err := os.WriteFile(filepath.Join(dir, "models.json"), []byte(content), 0o600); err != nil {
		t.Fatalf("write models.json: %v", err)
	}
	return dir
}

// TestReasoningEchoDetection: авто-детект эха reasoning_content по endpoint'у (DeepSeek)
// и force через явную опцию провайдера (reasoningContentEcho).
func TestReasoningEchoDetection(t *testing.T) {
	cases := []struct {
		name     string
		provider string
		baseURL  string
		explicit *bool
		wantEcho bool
	}{
		{"deepseek host auto", "openai", "https://api.deepseek.com", nil, true},
		{"deepseek host auto slash", "openai", "https://api.deepseek.com/v1/", nil, true},
		{"deepseek host auto case", "openai", "HTTPS://API.DEEPSEEK.COM", nil, true},
		{"openai no echo", "openai", "https://api.openai.com/v1", nil, false},
		{"anthropic deepseek host never", "anthropic", "https://api.deepseek.com", nil, false},
		{"anthropic own host", "anthropic", "https://api.anthropic.com", nil, false},
		{"other host no echo", "openai", "https://proxy.example/v1", nil, false},
		{"explicit true forces", "openai", "https://proxy.example/v1", boolPtr(true), true},
		{"explicit false disables", "openai", "https://api.deepseek.com", boolPtr(false), false},
		{"malformed base url falls back to contains", "openai", "https://api.deepseek.com\x7f", nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := reasoningEchoEnabled(tc.provider, tc.baseURL, tc.explicit); got != tc.wantEcho {
				t.Errorf("reasoningEchoEnabled(%q, %q, %v) = %v, want %v", tc.provider, tc.baseURL, tc.explicit, got, tc.wantEcho)
			}
		})
	}
}

func boolPtr(v bool) *bool { return &v }

// TestBuildLLMSetsEchoReasoningContent: buildLLM выставляет EchoReasoningContent
// (авто DeepSeek-детект + явный провайдерский reasoningContentEcho).
func TestBuildLLMSetsEchoReasoningContent(t *testing.T) {
	s := &AgentSystem{Config: &config.Config{MaxTokens: 8192}, providers: providers.Presets()}
	build := func(rc roles.RoleConfig) *llm.Client {
		t.Helper()
		c, ok := s.buildLLM(RoleOrchestrator, rc).(*llm.Client)
		if !ok {
			t.Fatal("buildLLM вернул не *llm.Client")
		}
		return c
	}
	if c := build(roles.RoleConfig{Provider: "openai", BaseURL: "https://api.deepseek.com", Model: "deepseek-v4-pro"}); !c.EchoReasoningContent {
		t.Error("deepseek endpoint: EchoReasoningContent = false, want true")
	}
	if c := build(roles.RoleConfig{Provider: "openai", BaseURL: "https://api.openai.com/v1", Model: "gpt-5"}); c.EchoReasoningContent {
		t.Error("openai endpoint: EchoReasoningContent = true, want false")
	}
	if c := build(roles.RoleConfig{Provider: "anthropic", BaseURL: "https://api.anthropic.com", Model: "claude-x"}); c.EchoReasoningContent {
		t.Error("anthropic: EchoReasoningContent = true, want false")
	}

	// Явная опция провайдера force-ит значение на произвольном endpoint'е.
	dir := writeEchoModelsJSON(t)
	list, err := providers.Load(dir)
	if err != nil {
		t.Fatalf("Load error: %v", err)
	}
	s2 := &AgentSystem{Config: &config.Config{MaxTokens: 8192}, providers: list}
	c2, ok := s2.buildLLM(RoleOrchestrator, roles.RoleConfig{Provider: "openai", BaseURL: "https://proxy.example/v1", Model: "gpt-5"}).(*llm.Client)
	if !ok {
		t.Fatal("buildLLM вернул не *llm.Client")
	}
	if !c2.EchoReasoningContent {
		t.Error("явный reasoningContentEcho=true: EchoReasoningContent = false, want true")
	}
}

// TestRunAgentKeepsReasoningContentInHistory: assistant-сообщение с tool_calls сохраняет
// ReasoningContent (masked) в истории — на следующий запрос он эхом уходит в DeepSeek
// (reasoning_content присутствует), иначе DeepSeek thinking mode отвечает 400.
func TestRunAgentKeepsReasoningContentInHistory(t *testing.T) {
	t.Parallel()
	fake := &fakeRetryLLM{steps: []fakeRetryStep{
		{text: "calling tool", finish: "length", reasoning: "r-secret-text", calls: []llm.ToolCall{echoCall("c1")}},
		{text: "done", finish: "stop"},
	}}
	var events []AgentEvent
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:     RoleWorker,
		LLM:      fake,
		Registry: tools.NewRegistry(),
		MaxSteps: 4,
		OnEvent:  func(e AgentEvent) { events = append(events, e) },
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if result.StopReason != StopFinal {
		t.Errorf("result = %+v, want StopFinal", result)
	}
	if len(fake.calls) != 2 {
		t.Fatalf("LLM calls = %d, want 2", len(fake.calls))
	}
	var sawAssistantRC bool
	for _, m := range fake.calls[1] {
		if m.Role == "assistant" && len(m.ToolCalls) == 1 && m.ToolCalls[0].ID == "c1" {
			if m.ReasoningContent != "r-secret-text" {
				t.Errorf("assistant ReasoningContent = %q, want %q", m.ReasoningContent, "r-secret-text")
			}
			sawAssistantRC = true
		}
	}
	if !sawAssistantRC {
		t.Errorf("во втором вызове нет assistant с tool_calls: %+v", fake.calls[1])
	}
	// reasoning_content не попадает в события UI как текст.
	for _, ev := range events {
		if strings.Contains(ev.Text, "r-secret-text") || strings.Contains(ev.Message, "r-secret-text") || strings.Contains(ev.Result, "r-secret-text") || strings.Contains(ev.Error, "r-secret-text") {
			t.Errorf("reasoning leaked into event: %+v", ev)
		}
	}
}
