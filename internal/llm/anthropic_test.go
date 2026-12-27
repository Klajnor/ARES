package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newAnthropicClient(url string) *Client {
	c := NewClient("sk-ant-test", url, "claude-sonnet-4-5")
	c.Provider = "anthropic"
	c.Timeout = 5_000_000_000
	return c
}

func TestAnthropicEndpoint(t *testing.T) {
	cases := map[string]string{
		"":                                      "https://api.anthropic.com/v1/messages",
		"https://api.anthropic.com":             "https://api.anthropic.com/v1/messages",
		"https://api.anthropic.com/":            "https://api.anthropic.com/v1/messages",
		"https://api.anthropic.com/v1":          "https://api.anthropic.com/v1/messages",
		"https://api.anthropic.com/v1/":         "https://api.anthropic.com/v1/messages",
		"https://api.anthropic.com/v1/messages": "https://api.anthropic.com/v1/messages",
		"http://127.0.0.1:8080/proxy":           "http://127.0.0.1:8080/proxy/v1/messages",
	}
	for in, want := range cases {
		if got := AnthropicEndpoint(in); got != want {
			t.Errorf("AnthropicEndpoint(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAnthropicRequestAndResponseMapping(t *testing.T) {
	var gotPath, gotKey, gotVersion, gotContentType string
	var body struct {
		Model     string `json:"model"`
		MaxTokens int    `json:"max_tokens"`
		System    string `json:"system"`
		Messages  []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
		Tools []struct {
			Name        string          `json:"name"`
			Description string          `json:"description"`
			InputSchema json.RawMessage `json:"input_schema"`
		} `json:"tools"`
		Thinking        json.RawMessage `json:"thinking"`
		ReasoningEffort json.RawMessage `json:"reasoning_effort"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotKey = r.Header.Get("x-api-key")
		gotVersion = r.Header.Get("anthropic-version")
		gotContentType = r.Header.Get("Content-Type")
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{
			"content": [
				{"type":"thinking","thinking":"размышляю","signature":"sig-abc"},
				{"type":"text","text":"Привет, "},
				{"type":"text","text":"мир"},
				{"type":"tool_use","id":"toolu_1","name":"self_list","input":{"path":"."}}
			],
			"stop_reason": "tool_use",
			"usage": {"input_tokens": 100, "output_tokens": 20, "cache_creation_input_tokens": 5, "cache_read_input_tokens": 7}
		}`))
	}))
	defer srv.Close()

	client := newAnthropicClient(srv.URL)
	client.HTTPClient = srv.Client()
	messages := []Message{
		{Role: "system", Content: "Ты — тест."},
		{Role: "user", Content: "привет"},
	}
	tools := []ToolDefinition{{Type: "function", Function: ToolFunctionDef{Name: "self_list", Description: "список", Parameters: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}}}`)}}}
	resp, err := client.Chat(context.Background(), messages, ChatOptions{Tools: tools})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if gotPath != "/v1/messages" {
		t.Errorf("path = %q", gotPath)
	}
	if gotKey != "sk-ant-test" || gotVersion != AnthropicVersion || !strings.HasPrefix(gotContentType, "application/json") {
		t.Errorf("headers: key=%q version=%q content-type=%q", gotKey, gotVersion, gotContentType)
	}
	if body.Model != "claude-sonnet-4-5" || body.MaxTokens != 8192 || body.System != "Ты — тест." {
		t.Errorf("model/max_tokens/system = %q/%d/%q", body.Model, body.MaxTokens, body.System)
	}
	if len(body.Messages) != 1 || body.Messages[0].Role != "user" {
		t.Fatalf("system должен быть вынесен из messages: %+v", body.Messages)
	}
	if len(body.Tools) != 1 || body.Tools[0].Name != "self_list" || body.Tools[0].Description != "список" || !strings.Contains(string(body.Tools[0].InputSchema), `"path"`) {
		t.Errorf("tools mapping = %+v", body.Tools)
	}
	if len(body.Thinking) != 0 {
		t.Errorf("thinking не должен отправляться без reasoning effort: %s", body.Thinking)
	}
	if len(body.ReasoningEffort) != 0 {
		t.Errorf("reasoning_effort не должен отправляться в Anthropic: %s", body.ReasoningEffort)
	}

	if resp.Message.Content != "Привет, мир" {
		t.Errorf("content = %q", resp.Message.Content)
	}
	if resp.FinishReason != "tool_use" {
		t.Errorf("finish = %q", resp.FinishReason)
	}
	if len(resp.Message.ToolCalls) != 1 {
		t.Fatalf("tool_calls = %+v", resp.Message.ToolCalls)
	}
	call := resp.Message.ToolCalls[0]
	if call.ID != "toolu_1" || call.Type != "function" || call.Function.Name != "self_list" || call.Function.Arguments != `{"path":"."}` {
		t.Errorf("call = %+v", call)
	}
	if !strings.Contains(string(resp.Message.RawContent), `"signature":"sig-abc"`) || !strings.Contains(string(resp.Message.RawContent), `"type":"thinking"`) {
		t.Errorf("thinking-блок с signature не сохранён: %s", resp.Message.RawContent)
	}
	if resp.Usage == nil || resp.Usage.PromptTokens != 112 || resp.Usage.CompletionTokens != 20 || resp.Usage.TotalTokens != 132 || resp.Usage.CacheCreationInputTokens != 5 || resp.Usage.CacheReadInputTokens != 7 {
		t.Errorf("usage = %+v", resp.Usage)
	}
}

func TestAnthropicHistoryMappingWithThinkingAndToolResults(t *testing.T) {
	var body struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"финал"}],"stop_reason":"end_turn","usage":{"input_tokens":5,"output_tokens":2}}`))
	}))
	defer srv.Close()

	thinking := json.RawMessage(`[{"type":"thinking","thinking":"думаю","signature":"sig-xyz"}]`)
	history := []Message{
		{Role: "system", Content: "sys"},
		{Role: "user", Content: "вопрос"},
		{Role: "assistant", Content: "сейчас посмотрю", ToolCalls: []ToolCall{{ID: "toolu_1", Type: "function", Function: FunctionCall{Name: "self_list", Arguments: `{"path":"."}`}}}, RawContent: thinking},
		{Role: "tool", ToolCallID: "toolu_1", Content: "файл a.txt"},
		{Role: "tool", ToolCallID: "toolu_2", Content: "файл b.txt"},
	}
	client := newAnthropicClient(srv.URL)
	client.HTTPClient = srv.Client()
	resp, err := client.Chat(context.Background(), history, ChatOptions{})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if resp.Message.Content != "финал" {
		t.Errorf("content = %q", resp.Message.Content)
	}
	if len(body.Messages) != 3 {
		t.Fatalf("ожидались user, assistant, user(tool_result): %d", len(body.Messages))
	}
	if body.Messages[0].Role != "user" || body.Messages[1].Role != "assistant" || body.Messages[2].Role != "user" {
		t.Fatalf("роли = %s/%s/%s", body.Messages[0].Role, body.Messages[1].Role, body.Messages[2].Role)
	}
	var assistantBlocks []map[string]any
	if err := json.Unmarshal(body.Messages[1].Content, &assistantBlocks); err != nil {
		t.Fatalf("assistant content не массив блоков: %s", body.Messages[1].Content)
	}
	if len(assistantBlocks) != 3 {
		t.Fatalf("assistant blocks = %d: %s", len(assistantBlocks), body.Messages[1].Content)
	}
	if assistantBlocks[0]["type"] != "thinking" || assistantBlocks[0]["signature"] != "sig-xyz" {
		t.Errorf("thinking-блок должен идти первым и как есть: %v", assistantBlocks[0])
	}
	if assistantBlocks[1]["type"] != "text" || assistantBlocks[1]["text"] != "сейчас посмотрю" {
		t.Errorf("text block = %v", assistantBlocks[1])
	}
	if assistantBlocks[2]["type"] != "tool_use" || assistantBlocks[2]["id"] != "toolu_1" || assistantBlocks[2]["name"] != "self_list" {
		t.Errorf("tool_use block = %v", assistantBlocks[2])
	}
	if input, ok := assistantBlocks[2]["input"].(map[string]any); !ok || input["path"] != "." {
		t.Errorf("tool_use input = %v", assistantBlocks[2]["input"])
	}
	var toolBlocks []map[string]any
	if err := json.Unmarshal(body.Messages[2].Content, &toolBlocks); err != nil {
		t.Fatalf("tool_result content не массив: %s", body.Messages[2].Content)
	}
	if len(toolBlocks) != 2 {
		t.Fatalf("два tool_result должны склеиться в одно user-сообщение: %d", len(toolBlocks))
	}
	if toolBlocks[0]["type"] != "tool_result" || toolBlocks[0]["tool_use_id"] != "toolu_1" || toolBlocks[0]["content"] != "файл a.txt" {
		t.Errorf("tool_result[0] = %v", toolBlocks[0])
	}
	if toolBlocks[1]["tool_use_id"] != "toolu_2" || toolBlocks[1]["content"] != "файл b.txt" {
		t.Errorf("tool_result[1] = %v", toolBlocks[1])
	}
}

func TestAnthropicEmptyKeyOmitsXAPIKey(t *testing.T) {
	var sawKey bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, sawKey = r.Header["X-Api-Key"]
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn"}`))
	}))
	defer srv.Close()
	client := newAnthropicClient(srv.URL)
	client.APIKey = ""
	client.HTTPClient = srv.Client()
	resp, err := client.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{})
	if err != nil {
		t.Fatalf("пустой ключ должен быть допустим: %v", err)
	}
	if sawKey {
		t.Error("x-api-key не должен отправляться при пустом ключе")
	}
	if resp.Message.Content != "ok" || resp.Usage != nil {
		t.Errorf("resp = %+v", resp)
	}
}

func TestAnthropicErrorsAndHints(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusBadRequest} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`))
		}))
		client := newAnthropicClient(srv.URL)
		client.HTTPClient = srv.Client()
		_, err := client.Chat(context.Background(), nil, ChatOptions{})
		srv.Close()
		if err == nil {
			t.Fatalf("status %d: ожидалась ошибка", status)
		}
		if !strings.Contains(err.Error(), "invalid x-api-key") {
			t.Errorf("status %d: err = %v", status, err)
		}
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			if !strings.Contains(err.Error(), "AI_API_KEY") {
				t.Errorf("status %d: нет подсказки про AI_API_KEY: %v", status, err)
			}
		}
	}
}

func TestAnthropicInvalidJSONAndEmptyBody(t *testing.T) {
	for name, payload := range map[string]string{
		"invalid": `not json`,
		"empty":   `{}`,
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(payload))
			}))
			defer srv.Close()
			client := newAnthropicClient(srv.URL)
			client.HTTPClient = srv.Client()
			if _, err := client.Chat(context.Background(), nil, ChatOptions{}); err == nil {
				t.Fatal("ожидалась ошибка")
			}
		})
	}
}

func TestAnthropicThinkingByEffortAndMaxTokens(t *testing.T) {
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		bodies = append(bodies, body)
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn"}`))
	}))
	defer srv.Close()

	// Новая формула anthropicTokenPlan: при thinking на ответ остаётся резерв (>= 4096,
	// цель — 8192), поэтому max_tokens поднимается до budget+8192 (раньше — budget+1024,
	// из-за чего на ответ оставалось слишком мало токенов).
	cases := []struct {
		effort        string
		configuredMax int
		wantThinking  int
		wantMaxTokens int
	}{
		{"", 0, 0, 8192},
		{"minimal", 0, 1024, 9216},
		{"low", 0, 1024, 9216},
		{"medium", 0, 4096, 12288},
		{"high", 0, 8192, 16384},
		{"xhigh", 0, 16384, 24576},
		{"max", 0, 32768, 40960},
		{"high", 2000, 8192, 16384},
		{"low", 500, 1024, 9216},
		{"minimal", 400, 1024, 9216},
		{"xhigh", 20000, 16384, 24576},
	}
	for _, tc := range cases {
		client := newAnthropicClient(srv.URL)
		client.HTTPClient = srv.Client()
		client.ReasoningEffort = tc.effort
		client.MaxTokens = tc.configuredMax
		if _, err := client.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{}); err != nil {
			t.Fatalf("effort=%q: %v", tc.effort, err)
		}
	}
	for i, tc := range cases {
		body := bodies[i]
		if int(body["max_tokens"].(float64)) != tc.wantMaxTokens {
			t.Errorf("case %d (%q): max_tokens = %v, want %d", i, tc.effort, body["max_tokens"], tc.wantMaxTokens)
		}
		thinkingRaw, hasThinking := body["thinking"]
		if tc.wantThinking == 0 {
			if hasThinking {
				t.Errorf("case %d: thinking не должен отправляться: %v", i, thinkingRaw)
			}
			continue
		}
		thinking, ok := thinkingRaw.(map[string]any)
		if !hasThinking || !ok || thinking["type"] != "enabled" || int(thinking["budget_tokens"].(float64)) != tc.wantThinking {
			t.Errorf("case %d: thinking = %v, want budget %d", i, thinkingRaw, tc.wantThinking)
		}
		if mt := int(body["max_tokens"].(float64)); mt <= tc.wantThinking {
			t.Errorf("case %d: max_tokens %d должен быть больше бюджета %d", i, mt, tc.wantThinking)
		}
	}
}

func TestChatDispatchesByProvider(t *testing.T) {
	openaiCalls, anthropicCalls := 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/chat/completions":
			openaiCalls++
			_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"oa"},"finish_reason":"stop"}]}`))
		case "/v1/messages":
			anthropicCalls++
			_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"an"}],"stop_reason":"end_turn"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	c := NewClient("", srv.URL, "m")
	c.HTTPClient = srv.Client()
	resp, err := c.Chat(context.Background(), nil, ChatOptions{})
	if err != nil || resp.Message.Content != "oa" {
		t.Fatalf("openai: %+v, %v", resp, err)
	}
	c.Provider = "anthropic"
	resp, err = c.Chat(context.Background(), nil, ChatOptions{})
	if err != nil || resp.Message.Content != "an" {
		t.Fatalf("anthropic: %+v, %v", resp, err)
	}
	if openaiCalls != 1 || anthropicCalls != 1 {
		t.Errorf("calls: openai=%d anthropic=%d", openaiCalls, anthropicCalls)
	}
}

func TestAnthropicChatStreamTextToolThinkingAndUsage(t *testing.T) {
	var gotBody map[string]any
	payload := `event: message_start
data: {"type":"message_start","message":{"id":"msg_1","role":"assistant","content":[],"usage":{"input_tokens":100,"output_tokens":1,"cache_creation_input_tokens":5,"cache_read_input_tokens":7}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"размышляю"}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"sig-abc"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: content_block_start
data: {"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"Привет, "}}

event: content_block_delta
data: {"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"мир"}}

event: content_block_stop
data: {"type":"content_block_stop","index":1}

event: content_block_start
data: {"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"toolu_1","name":"self_list","input":{}}}

event: content_block_delta
data: {"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"path\":"}}

event: content_block_delta
data: {"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"\".\"}"}}

event: content_block_stop
data: {"type":"content_block_stop","index":2}

event: content_block_start
data: {"type":"content_block_start","index":3,"content_block":{"type":"redacted_thinking","data":"redacted-xyz"}}

event: content_block_stop
data: {"type":"content_block_stop","index":3}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":20}}

event: message_stop
data: {"type":"message_stop"}

`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(payload))
	}))
	defer srv.Close()

	client := newAnthropicClient(srv.URL)
	client.HTTPClient = srv.Client()
	var deltas []string
	resp, err := client.ChatStream(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{}, func(d StreamDelta) {
		if d.Type == "text_delta" {
			deltas = append(deltas, d.Text)
		}
	})
	if err != nil {
		t.Fatalf("ChatStream: %v", err)
	}
	if gotBody["stream"] != true {
		t.Errorf("stream = %v", gotBody["stream"])
	}
	if len(deltas) != 2 || deltas[0] != "Привет, " || deltas[1] != "мир" {
		t.Errorf("deltas = %v", deltas)
	}
	if resp.Message.Content != "Привет, мир" || resp.FinishReason != "tool_use" {
		t.Errorf("content/finish = %q/%q", resp.Message.Content, resp.FinishReason)
	}
	if len(resp.Message.ToolCalls) != 1 {
		t.Fatalf("tool_calls = %+v", resp.Message.ToolCalls)
	}
	call := resp.Message.ToolCalls[0]
	if call.ID != "toolu_1" || call.Type != "function" || call.Function.Name != "self_list" || call.Function.Arguments != `{"path":"."}` {
		t.Errorf("call = %+v", call)
	}
	raw := string(resp.Message.RawContent)
	for _, want := range []string{`"type":"thinking"`, `"thinking":"размышляю"`, `"signature":"sig-abc"`, `"type":"redacted_thinking"`, `"data":"redacted-xyz"`} {
		if !strings.Contains(raw, want) {
			t.Errorf("RawContent не содержит %s: %s", want, raw)
		}
	}
	if resp.Usage == nil || resp.Usage.PromptTokens != 112 || resp.Usage.CompletionTokens != 20 || resp.Usage.TotalTokens != 132 || resp.Usage.CacheCreationInputTokens != 5 || resp.Usage.CacheReadInputTokens != 7 {
		t.Errorf("usage = %+v", resp.Usage)
	}
}

func TestAnthropicChatStreamErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"type":"error","error":{"type":"authentication_error","message":"invalid stream key"}}`))
	}))
	defer srv.Close()
	client := newAnthropicClient(srv.URL)
	client.HTTPClient = srv.Client()
	_, err := client.ChatStream(context.Background(), nil, ChatOptions{}, nil)
	if err == nil || !strings.Contains(err.Error(), "invalid stream key") || !strings.Contains(err.Error(), "AI_API_KEY") {
		t.Fatalf("err = %v", err)
	}
}

func TestAnthropicChatStreamPlainJSONFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"обычный"}],"stop_reason":"end_turn","usage":{"input_tokens":3,"output_tokens":4}}`))
	}))
	defer srv.Close()
	client := newAnthropicClient(srv.URL)
	client.HTTPClient = srv.Client()
	var deltas int
	resp, err := client.ChatStream(context.Background(), nil, ChatOptions{}, func(StreamDelta) { deltas++ })
	if err != nil {
		t.Fatalf("ChatStream fallback: %v", err)
	}
	if deltas != 0 {
		t.Errorf("при plain JSON дельт быть не должно: %d", deltas)
	}
	if resp.Message.Content != "обычный" || resp.FinishReason != "end_turn" || resp.Usage == nil || resp.Usage.TotalTokens != 7 {
		t.Errorf("resp = %+v", resp)
	}
}

func TestAnthropicChatStreamErrorEvent(t *testing.T) {
	payload := `event: message_start
data: {"type":"message_start","message":{"id":"msg_1","role":"assistant","content":[],"usage":{"input_tokens":10,"output_tokens":1}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"нач"}}

event: error
data: {"type":"error","error":{"type":"overloaded_error","message":"overloaded mid-stream"}}

`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(payload))
	}))
	defer srv.Close()
	client := newAnthropicClient(srv.URL)
	client.HTTPClient = srv.Client()
	_, err := client.ChatStream(context.Background(), nil, ChatOptions{}, nil)
	if err == nil {
		t.Fatal("ожидалась ошибка event: error")
	}
	if !strings.Contains(err.Error(), "overloaded mid-stream") || !strings.Contains(err.Error(), "ошибка потока") {
		t.Fatalf("err = %v", err)
	}
}

func TestAnthropicToolCallTruncatedArgsNotReplacedWithEmptyObject(t *testing.T) {
	payload := `event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_trunc","name":"self_reset","input":{}}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"path\": \"x\", \"content\": \"abc"}}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"max_tokens"}}

event: message_stop
data: {"type":"message_stop"}

`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(payload))
	}))
	defer srv.Close()
	client := newAnthropicClient(srv.URL)
	client.HTTPClient = srv.Client()
	resp, err := client.ChatStream(context.Background(), nil, ChatOptions{}, nil)
	if err != nil {
		t.Fatalf("ChatStream: %v", err)
	}
	if resp.FinishReason != "max_tokens" {
		t.Errorf("FinishReason = %q, want max_tokens", resp.FinishReason)
	}
	if len(resp.Message.ToolCalls) != 1 {
		t.Fatalf("tool_calls = %+v", resp.Message.ToolCalls)
	}
	args := resp.Message.ToolCalls[0].Function.Arguments
	if args == "{}" {
		t.Fatal("обрезанный partial_json подменён на {} — тул может исполниться с пустыми аргументами")
	}
	if args != `{"path": "x", "content": "abc` {
		t.Errorf("Arguments = %q, want raw truncated JSON", args)
	}
	if json.Valid([]byte(args)) {
		t.Errorf("ожидался невалидный JSON, got %q", args)
	}
}

func TestAnthropicToolCallEmptyInputAndValidCompact(t *testing.T) {
	payload := `event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_zero","name":"self_reset","input":{}}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: content_block_start
data: {"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"toolu_compact","name":"self_list","input":{}}}

event: content_block_delta
data: {"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{ \"a\" : 1 }"}}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"tool_use"}}

event: message_stop
data: {"type":"message_stop"}

`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(payload))
	}))
	defer srv.Close()
	client := newAnthropicClient(srv.URL)
	client.HTTPClient = srv.Client()
	resp, err := client.ChatStream(context.Background(), nil, ChatOptions{}, nil)
	if err != nil {
		t.Fatalf("ChatStream: %v", err)
	}
	if len(resp.Message.ToolCalls) != 2 {
		t.Fatalf("tool_calls = %+v", resp.Message.ToolCalls)
	}
	if got := resp.Message.ToolCalls[0].Function.Arguments; got != "{}" {
		t.Errorf("zero-arg Arguments = %q, want {}", got)
	}
	if got := resp.Message.ToolCalls[1].Function.Arguments; got != `{"a":1}` {
		t.Errorf("valid Arguments = %q, want compact {\"a\":1}", got)
	}
}

func TestAnthropicChatStreamDeltaWithoutBlockStart(t *testing.T) {
	payload := `event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"без старта"}}

event: content_block_delta
data: {"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"a\":1}"}}

event: message_stop
data: {"type":"message_stop"}

`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(payload))
	}))
	defer srv.Close()
	client := newAnthropicClient(srv.URL)
	client.HTTPClient = srv.Client()
	var deltas []string
	resp, err := client.ChatStream(context.Background(), nil, ChatOptions{}, func(d StreamDelta) {
		deltas = append(deltas, d.Text)
	})
	if err != nil {
		t.Fatalf("ChatStream: %v", err)
	}
	if len(deltas) != 1 || deltas[0] != "без старта" {
		t.Errorf("deltas = %v", deltas)
	}
	if resp.Message.Content != "без старта" {
		t.Errorf("content = %q", resp.Message.Content)
	}
	if len(resp.Message.ToolCalls) != 1 {
		t.Fatalf("tool_calls = %+v", resp.Message.ToolCalls)
	}
	call := resp.Message.ToolCalls[0]
	if !strings.HasPrefix(call.ID, "toolu_") || call.Type != "function" || call.Function.Arguments != `{"a":1}` {
		t.Errorf("call = %+v", call)
	}
	if resp.Usage != nil {
		t.Errorf("usage = %+v", resp.Usage)
	}
}
