package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestEndpoint(t *testing.T) {
	cases := map[string]string{
		"https://api.deepseek.com":                 "https://api.deepseek.com/chat/completions",
		"https://api.deepseek.com/":                "https://api.deepseek.com/chat/completions",
		"https://api.deepseek.com/v1/":             "https://api.deepseek.com/v1/chat/completions",
		"https://x.example/v1/chat/completions":    "https://x.example/v1/chat/completions",
		"https://x.example/v1/chat/completions///": "https://x.example/v1/chat/completions",
		"  https://x.example/base  ":               "https://x.example/base/chat/completions",
	}
	for in, want := range cases {
		if got := Endpoint(in); got != want {
			t.Errorf("Endpoint(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestChatToolCallsContentPartsAndFallbackIDs(t *testing.T) {
	var gotPath, gotAuth string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		data, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(data, &gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"choices": [{
				"message": {
					"role": "assistant",
					"content": [{"type":"text","text":"Привет, "},{"type":"text","text":"мир"},{"type":"image_url","image_url":{"url":"x"}}],
					"tool_calls": [
						{"type":"function","function":{"name":"self_list","arguments":"{\"path\":\".\"}"}},
						{"id":"fixed","type":"function","function":{"name":"self_read","arguments":{"path":"a.go"}}},
						{"id":"fixed","type":"function","function":{"name":"self_diff","arguments":"{}"}}
					]
				},
				"finish_reason": "tool_calls"
			}],
			"usage": {"prompt_tokens": 3, "completion_tokens": 4, "total_tokens": 7}
		}`))
	}))
	defer srv.Close()

	client := NewClient("sk-test-key", srv.URL+"/", "model-x")
	client.HTTPClient = srv.Client()
	client.Timeout = 5 * time.Second
	msgs := []Message{{Role: "system", Content: "sys"}, {Role: "user", Content: "hi"}}
	tools := []ToolDefinition{{Type: "function", Function: ToolFunctionDef{Name: "self_list", Description: "d", Parameters: json.RawMessage(`{"type":"object","properties":{}}`)}}}

	resp, err := client.Chat(context.Background(), msgs, ChatOptions{Tools: tools})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if gotPath != "/chat/completions" {
		t.Errorf("path = %q", gotPath)
	}
	if gotAuth != "Bearer sk-test-key" {
		t.Errorf("auth = %q", gotAuth)
	}
	if gotBody["model"] != "model-x" || gotBody["stream"] != false || gotBody["tool_choice"] != "auto" {
		t.Errorf("body model/stream/tool_choice = %v/%v/%v", gotBody["model"], gotBody["stream"], gotBody["tool_choice"])
	}
	if _, ok := gotBody["tools"].([]any); !ok {
		t.Errorf("tools не переданы: %v", gotBody["tools"])
	}
	if resp.Message.Content != "Привет, мир" {
		t.Errorf("content = %q", resp.Message.Content)
	}
	if resp.FinishReason != "tool_calls" || resp.Usage == nil || resp.Usage.TotalTokens != 7 {
		t.Errorf("finish/usage = %q/%+v", resp.FinishReason, resp.Usage)
	}
	if len(resp.Message.ToolCalls) != 3 {
		t.Fatalf("tool_calls = %d", len(resp.Message.ToolCalls))
	}
	ids := map[string]bool{}
	for i, call := range resp.Message.ToolCalls {
		if call.ID == "" {
			t.Errorf("call %d без id", i)
		}
		if ids[call.ID] {
			t.Errorf("дублирующийся id %q", call.ID)
		}
		ids[call.ID] = true
		if call.Type != "function" {
			t.Errorf("call %d type = %q", i, call.Type)
		}
	}
	if !strings.HasPrefix(resp.Message.ToolCalls[0].ID, "call_") {
		t.Errorf("fallback id = %q", resp.Message.ToolCalls[0].ID)
	}
	if resp.Message.ToolCalls[0].Function.Name != "self_list" || resp.Message.ToolCalls[0].Function.Arguments != `{"path":"."}` {
		t.Errorf("call0 = %+v", resp.Message.ToolCalls[0])
	}
	if resp.Message.ToolCalls[1].Function.Arguments != `{"path":"a.go"}` {
		t.Errorf("объект arguments должен стать JSON-строкой: %q", resp.Message.ToolCalls[1].Function.Arguments)
	}
	// при дублирующемся id второй вызов получает новый уникальный id
	if resp.Message.ToolCalls[2].ID == "fixed" || resp.Message.ToolCalls[1].ID != "fixed" {
		t.Errorf("дублирующийся id не переименован: %q, %q", resp.Message.ToolCalls[1].ID, resp.Message.ToolCalls[2].ID)
	}
}

func TestChatFallbackIDsUniqueAcrossCalls(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 20; i++ {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","tool_calls":[{"type":"function","function":{"name":"x","arguments":"{}"}}]}}]}`))
		}))
		client := NewClient("sk", srv.URL, "m")
		client.HTTPClient = srv.Client()
		resp, err := client.Chat(context.Background(), nil, ChatOptions{})
		srv.Close()
		if err != nil {
			t.Fatalf("Chat: %v", err)
		}
		id := resp.Message.ToolCalls[0].ID
		if seen[id] {
			t.Fatalf("повтор fallback id %q", id)
		}
		seen[id] = true
	}
}

func TestChatHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"invalid api key"}}`))
	}))
	defer srv.Close()
	client := NewClient("sk", srv.URL, "m")
	client.HTTPClient = srv.Client()
	_, err := client.Chat(context.Background(), nil, ChatOptions{})
	if err == nil {
		t.Fatal("ожидалась ошибка")
	}
	if !strings.Contains(err.Error(), "HTTP 401") || !strings.Contains(err.Error(), "invalid api key") {
		t.Fatalf("err = %v", err)
	}
}

func TestChatHTTPErrorPlainBodyTruncated(t *testing.T) {
	long := strings.Repeat("x", 2000)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(long))
	}))
	defer srv.Close()
	client := NewClient("sk", srv.URL, "m")
	client.HTTPClient = srv.Client()
	_, err := client.Chat(context.Background(), nil, ChatOptions{})
	if err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("err = %v", err)
	}
	if len(err.Error()) > 700 {
		t.Fatalf("тело ошибки не усечено: %d", len(err.Error()))
	}
}

func TestChatTimeoutIncludesBodyRead(t *testing.T) {
	var started atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if f, ok := w.(http.Flusher); ok {
			_, _ = w.Write([]byte(`{"choices":[`))
			f.Flush()
		}
		started.Store(true)
		select {
		case <-r.Context().Done():
		case <-time.After(1 * time.Second):
		}
	}))
	defer srv.Close()

	client := NewClient("sk", srv.URL, "m")
	client.HTTPClient = srv.Client()
	client.Timeout = 150 * time.Millisecond
	begin := time.Now()
	_, err := client.Chat(context.Background(), nil, ChatOptions{})
	if err == nil {
		t.Fatal("ожидался таймаут")
	}
	if !strings.Contains(err.Error(), "таймаут") {
		t.Fatalf("err = %v", err)
	}
	if time.Since(begin) > 3*time.Second {
		t.Fatalf("таймаут сработал слишком поздно: %v", time.Since(begin))
	}
	if !started.Load() {
		t.Error("сервер не успел начать ответ")
	}
}

func TestChatEmptyKeyOmitsAuthorization(t *testing.T) {
	var gotAuth string
	var sawAuthHeader bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, sawAuthHeader = r.Header["Authorization"]
		gotAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`))
	}))
	defer srv.Close()
	client := NewClient("  ", srv.URL, "m")
	client.HTTPClient = srv.Client()
	resp, err := client.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{})
	if err != nil {
		t.Fatalf("пустой ключ должен быть допустим: %v", err)
	}
	if resp.Message.Content != "ok" {
		t.Errorf("content = %q", resp.Message.Content)
	}
	if sawAuthHeader || gotAuth != "" {
		t.Errorf("при пустом ключе Authorization не должен отправляться: %q", gotAuth)
	}
}

func TestChatUnauthorizedHintsAIAPIKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"invalid api key"}}`))
	}))
	defer srv.Close()
	client := NewClient("sk-bad", srv.URL, "m")
	client.HTTPClient = srv.Client()
	_, err := client.Chat(context.Background(), nil, ChatOptions{})
	if err == nil || !strings.Contains(err.Error(), "AI_API_KEY") || !strings.Contains(err.Error(), "401") {
		t.Fatalf("err = %v", err)
	}
}

func TestChatReasoningEffortOnlyWhenSet(t *testing.T) {
	bodies := []map[string]any{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		bodies = append(bodies, body)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`))
	}))
	defer srv.Close()
	client := NewClient("", srv.URL, "m")
	client.HTTPClient = srv.Client()
	if _, err := client.Chat(context.Background(), nil, ChatOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, exists := bodies[0]["reasoning_effort"]; exists {
		t.Errorf("reasoning_effort не должен отправляться, если не задан: %v", bodies[0])
	}
	client.ReasoningEffort = "high"
	if _, err := client.Chat(context.Background(), nil, ChatOptions{}); err != nil {
		t.Fatal(err)
	}
	if bodies[1]["reasoning_effort"] != "high" {
		t.Errorf("reasoning_effort = %v", bodies[1]["reasoning_effort"])
	}
}

func TestParseOpenAIUsageReasoningAndCache(t *testing.T) {
	usage := parseOpenAIUsage(json.RawMessage(`{"prompt_tokens":10,"completion_tokens":20,"total_tokens":30,"completion_tokens_details":{"reasoning_tokens":7},"prompt_tokens_details":{"cached_tokens":4}}`))
	if usage == nil || usage.PromptTokens != 10 || usage.CompletionTokens != 20 || usage.ReasoningTokens != 7 || usage.TotalTokens != 30 || usage.CacheReadInputTokens != 4 {
		t.Fatalf("usage = %+v", usage)
	}
	// total_tokens отсутствует → считается как сумма
	usage = parseOpenAIUsage(json.RawMessage(`{"prompt_tokens":3,"completion_tokens":4}`))
	if usage == nil || usage.TotalTokens != 7 {
		t.Fatalf("usage total fallback = %+v", usage)
	}
	if parseOpenAIUsage(nil) != nil || parseOpenAIUsage(json.RawMessage("null")) != nil {
		t.Error("пустой usage должен давать nil")
	}
}

// TestParseOpenAIUsageCost: цена из usage.cost (OpenRouter-совместимые), fallback на
// total_cost, нечисловое/отсутствующее → 0; в стрим-ответе usage.cost тоже читается.
func TestParseOpenAIUsageCost(t *testing.T) {
	cases := map[string]float64{
		`{"prompt_tokens":1,"completion_tokens":2,"cost":0.0123}`:               0.0123,
		`{"prompt_tokens":1,"completion_tokens":2,"total_cost":0.5}`:            0.5,
		`{"prompt_tokens":1,"completion_tokens":2,"cost":0.2,"total_cost":0.9}`: 0.2,
		`{"prompt_tokens":1,"completion_tokens":2,"cost":"free"}`:               0,
		`{"prompt_tokens":1,"completion_tokens":2}`:                             0,
	}
	for raw, want := range cases {
		usage := parseOpenAIUsage(json.RawMessage(raw))
		if usage == nil || usage.CostUSD != want {
			t.Errorf("cost(%s) = %+v, want %v", raw, usage, want)
		}
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\n" +
			"data: {\"choices\":[],\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":4,\"cost\":0.0075}}\n\n" +
			"data: [DONE]\n\n"))
	}))
	defer srv.Close()
	client := NewClient("sk", srv.URL, "m")
	client.HTTPClient = srv.Client()
	resp, err := client.ChatStream(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{}, nil)
	if err != nil {
		t.Fatalf("ChatStream: %v", err)
	}
	if resp.Usage == nil || resp.Usage.CostUSD != 0.0075 {
		t.Errorf("stream usage cost = %+v", resp.Usage)
	}
}

func TestChatInvalidJSONAndMissingChoice(t *testing.T) {
	for name, body := range map[string]string{
		"invalid":         `<html>oops</html>`,
		"no-choice":       `{"choices":[]}`,
		"null-message":    `{"choices":[{"message":null}]}`,
		"message-missing": `{"choices":[{}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(body))
			}))
			defer srv.Close()
			client := NewClient("sk", srv.URL, "m")
			client.HTTPClient = srv.Client()
			if _, err := client.Chat(context.Background(), nil, ChatOptions{}); err == nil {
				t.Fatalf("ожидалась ошибка для тела %s", body)
			}
		})
	}
}

func TestChatRequestCancelled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(500 * time.Millisecond):
		}
	}))
	defer srv.Close()
	client := NewClient("sk", srv.URL, "m")
	client.HTTPClient = srv.Client()
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()
	_, err := client.Chat(ctx, nil, ChatOptions{})
	if err == nil {
		t.Fatal("ожидалась ошибка отмены")
	}
	if !errors.Is(err, context.Canceled) && !strings.Contains(err.Error(), "отменён") {
		t.Fatalf("err = %v", err)
	}
}

func TestChatErrorMasksUserInfo(t *testing.T) {
	client := NewClient("sk", "http://user:supersecret@127.0.0.1:1", "m")
	client.Timeout = 5 * time.Second
	_, err := client.Chat(context.Background(), nil, ChatOptions{})
	if err == nil {
		t.Fatal("ожидалась ошибка соединения")
	}
	if strings.Contains(err.Error(), "supersecret") || strings.Contains(err.Error(), "user:") {
		t.Errorf("userinfo утёк в ошибку LLM: %v", err)
	}
	if !strings.Contains(err.Error(), "http://***@127.0.0.1:1/chat/completions") {
		t.Errorf("ожидался замаскированный URL: %v", err)
	}
}

func TestChatUsesRawBaseURLWithUserInfo(t *testing.T) {
	// маскирование — только в выводе: запрос к провайдеру идёт по реальному URL с credentials
	var gotUser, gotPass string
	var gotBasicAuth bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUser, gotPass, gotBasicAuth = r.BasicAuth()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`))
	}))
	defer srv.Close()
	base := strings.Replace(srv.URL, "http://", "http://user:pass@", 1)
	client := NewClient("", base, "m")
	client.HTTPClient = srv.Client()
	client.Timeout = 5 * time.Second
	resp, err := client.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if !gotBasicAuth || gotUser != "user" || gotPass != "pass" {
		t.Errorf("userinfo не дошёл до провайдера: ok=%v user=%q pass=%q", gotBasicAuth, gotUser, gotPass)
	}
	if resp.Message.Content != "ok" {
		t.Errorf("content = %q", resp.Message.Content)
	}
}

func TestOpenAIRequestOmitsRawContent(t *testing.T) {
	var rawBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		rawBody = string(data)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`))
	}))
	defer srv.Close()
	client := NewClient("", srv.URL, "m")
	client.HTTPClient = srv.Client()
	messages := []Message{
		{Role: "system", Content: "sys"},
		{Role: "user", Content: "hi"},
		{
			Role:       "assistant",
			Content:    "plan",
			RawContent: json.RawMessage(`[{"type":"thinking","thinking":"secret-thought","signature":"sig-xyz"}]`),
			ToolCalls:  []ToolCall{{ID: "toolu_1", Type: "function", Function: FunctionCall{Name: "self_list", Arguments: `{"path":"."}`}}},
			CreatedAt:  "2026-01-01T00:00:00.000000000Z",
		},
		{Role: "tool", ToolCallID: "toolu_1", Content: "result"},
	}
	if _, err := client.Chat(context.Background(), messages, ChatOptions{}); err != nil {
		t.Fatalf("Chat: %v", err)
	}
	for _, forbidden := range []string{"raw_content", "secret-thought", "sig-xyz", "thinking", "created_at"} {
		if strings.Contains(rawBody, forbidden) {
			t.Errorf("OpenAI-запрос не должен содержать %q: %s", forbidden, rawBody)
		}
	}
	for _, want := range []string{`"role":"assistant"`, `"content":"plan"`, `"tool_calls"`, `"tool_call_id":"toolu_1"`, `"name":"self_list"`} {
		if !strings.Contains(rawBody, want) {
			t.Errorf("OpenAI-запрос не содержит %q: %s", want, rawBody)
		}
	}
}

func TestFunctionCallMarshalRoundTrip(t *testing.T) {
	call := ToolCall{ID: "1", Type: "function", Function: FunctionCall{Name: "n", Arguments: `{"a":1}`}}
	data, err := json.Marshal(call)
	if err != nil {
		t.Fatal(err)
	}
	var back ToolCall
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if back.Function.Arguments != `{"a":1}` || back.Function.Name != "n" {
		t.Fatalf("round trip = %+v", back)
	}
	if fmt.Sprint(back.ID) != "1" {
		t.Fatal("id потерян")
	}
}

func TestChatStreamOpenAITextDeltasUsageAndCRLF(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"role\":\"assistant\",\"content\":\"При\"}}]}\r\n\r\n" +
			": keepalive\r\n" +
			"data: {\"choices\":[{\"delta\":{\"content\":\"вет\"}}]}\n\n" +
			"event: ignored\n" +
			"data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n" +
			"data: {\"choices\":[],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":2,\"total_tokens\":12,\"completion_tokens_details\":{\"reasoning_tokens\":1}}}\n\n" +
			"data: [DONE]\n\n"))
	}))
	defer srv.Close()
	client := NewClient("sk", srv.URL, "m")
	client.HTTPClient = srv.Client()

	var deltas []StreamDelta
	resp, err := client.ChatStream(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{}, func(d StreamDelta) {
		deltas = append(deltas, d)
	})
	if err != nil {
		t.Fatalf("ChatStream: %v", err)
	}
	if gotBody["stream"] != true {
		t.Errorf("stream = %v", gotBody["stream"])
	}
	opts, _ := gotBody["stream_options"].(map[string]any)
	if opts == nil || opts["include_usage"] != true {
		t.Errorf("stream_options = %v", gotBody["stream_options"])
	}
	if len(deltas) != 2 || deltas[0] != (StreamDelta{Type: "text_delta", Text: "При"}) || deltas[1] != (StreamDelta{Type: "text_delta", Text: "вет"}) {
		t.Errorf("deltas = %+v", deltas)
	}
	if resp.Message.Content != "Привет" || resp.FinishReason != "stop" {
		t.Errorf("content/finish = %q/%q", resp.Message.Content, resp.FinishReason)
	}
	if resp.Usage == nil || resp.Usage.PromptTokens != 10 || resp.Usage.CompletionTokens != 2 || resp.Usage.TotalTokens != 12 || resp.Usage.ReasoningTokens != 1 {
		t.Errorf("usage = %+v", resp.Usage)
	}
}

func TestChatStreamOpenAIToolCallDeltas(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_a\",\"type\":\"function\",\"function\":{\"name\":\"self_\",\"arguments\":\"{\\\"pa\"}}]}}]}\n\n" +
			"data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"name\":\"list\",\"arguments\":\"th\\\":\\\".\\\"}\"}}]}}]}\n\n" +
			"data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":1,\"type\":\"function\",\"function\":{\"name\":\"self_read\",\"arguments\":\"{}\"}}]}}]}\n\n" +
			"data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\n" +
			"data: [DONE]\n\n"))
	}))
	defer srv.Close()
	client := NewClient("sk", srv.URL, "m")
	client.HTTPClient = srv.Client()

	var deltas int
	resp, err := client.ChatStream(context.Background(), nil, ChatOptions{}, func(StreamDelta) { deltas++ })
	if err != nil {
		t.Fatalf("ChatStream: %v", err)
	}
	if deltas != 0 {
		t.Errorf("для tool_calls не должно быть текстовых дельт: %d", deltas)
	}
	if len(resp.Message.ToolCalls) != 2 {
		t.Fatalf("tool_calls = %+v", resp.Message.ToolCalls)
	}
	c0 := resp.Message.ToolCalls[0]
	if c0.ID != "call_a" || c0.Type != "function" || c0.Function.Name != "self_list" || c0.Function.Arguments != `{"path":"."}` {
		t.Errorf("call0 = %+v", c0)
	}
	c1 := resp.Message.ToolCalls[1]
	if !strings.HasPrefix(c1.ID, "call_") || c1.Type != "function" || c1.Function.Name != "self_read" || c1.Function.Arguments != "{}" {
		t.Errorf("call1 = %+v", c1)
	}
	if resp.FinishReason != "tool_calls" {
		t.Errorf("finish = %q", resp.FinishReason)
	}
}

func TestChatStreamOpenAIPlainJSONFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		// многострочный JSON: провайдер проигнорировал stream
		_, _ = w.Write([]byte("{\n  \"choices\": [{\"message\":{\"role\":\"assistant\",\"content\":\"обычный\",\"tool_calls\":[{\"id\":\"c1\",\"type\":\"function\",\"function\":{\"name\":\"self_list\",\"arguments\":\"{}\"}}]},\"finish_reason\":\"tool_calls\"}],\n  \"usage\": {\"prompt_tokens\":1,\"completion_tokens\":2,\"total_tokens\":3}\n}\n"))
	}))
	defer srv.Close()
	client := NewClient("sk", srv.URL, "m")
	client.HTTPClient = srv.Client()

	var deltas int
	resp, err := client.ChatStream(context.Background(), nil, ChatOptions{}, func(StreamDelta) { deltas++ })
	if err != nil {
		t.Fatalf("ChatStream fallback: %v", err)
	}
	if deltas != 0 {
		t.Errorf("при plain JSON дельт быть не должно: %d", deltas)
	}
	if resp.Message.Content != "обычный" || len(resp.Message.ToolCalls) != 1 || resp.Message.ToolCalls[0].ID != "c1" {
		t.Errorf("resp = %+v", resp.Message)
	}
	if resp.FinishReason != "tool_calls" || resp.Usage == nil || resp.Usage.TotalTokens != 3 {
		t.Errorf("finish/usage = %q/%+v", resp.FinishReason, resp.Usage)
	}
}

func TestChatStreamOpenAIHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"bad stream key"}}`))
	}))
	defer srv.Close()
	client := NewClient("sk", srv.URL, "m")
	client.HTTPClient = srv.Client()
	_, err := client.ChatStream(context.Background(), nil, ChatOptions{}, nil)
	if err == nil || !strings.Contains(err.Error(), "HTTP 401") || !strings.Contains(err.Error(), "bad stream key") {
		t.Fatalf("err = %v", err)
	}
}

func TestChatStreamTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		if f, ok := w.(http.Flusher); ok {
			_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"x\"}}]}\n\n"))
			f.Flush()
		}
		select {
		case <-r.Context().Done():
		case <-time.After(1 * time.Second):
		}
	}))
	defer srv.Close()
	client := NewClient("sk", srv.URL, "m")
	client.HTTPClient = srv.Client()
	client.Timeout = 150 * time.Millisecond
	_, err := client.ChatStream(context.Background(), nil, ChatOptions{}, nil)
	if err == nil {
		t.Fatal("ожидался таймаут")
	}
	if !strings.Contains(err.Error(), "таймаут") {
		t.Fatalf("err = %v", err)
	}
}

func TestChatStreamOpenAISSEErrorChunk(t *testing.T) {
	t.Setenv("AI_API_KEY", "sk-stream-error-secret-999")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"нач\"}}]}\n\n" +
			"data: {\"error\":{\"message\":\"upstream overloaded sk-stream-error-secret-999\"}}\n\n"))
	}))
	defer srv.Close()
	client := NewClient("sk", srv.URL, "m")
	client.HTTPClient = srv.Client()
	_, err := client.ChatStream(context.Background(), nil, ChatOptions{}, nil)
	if err == nil {
		t.Fatal("ожидалась ошибка из SSE-чанка")
	}
	if !strings.Contains(err.Error(), "upstream overloaded") || !strings.Contains(err.Error(), "ошибка потока") {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "sk-stream-error-secret-999") {
		t.Fatalf("секрет утёк в ошибку: %v", err)
	}
}

func TestChatStreamOpenAIEmptyStreamError(t *testing.T) {
	for name, body := range map[string]string{
		"empty":    "",
		"comments": ": keepalive\n\n: ping\n",
		"done":     "data: [DONE]\n\n",
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = w.Write([]byte(body))
			}))
			defer srv.Close()
			client := NewClient("sk", srv.URL, "m")
			client.HTTPClient = srv.Client()
			_, err := client.ChatStream(context.Background(), nil, ChatOptions{}, nil)
			if err == nil || !strings.Contains(err.Error(), "пустой поток") {
				t.Fatalf("err = %v", err)
			}
		})
	}
}
