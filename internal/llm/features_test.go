package llm

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"ares/internal/security"
)

func decodeBody(t *testing.T, r *http.Request) map[string]any {
	t.Helper()
	data, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	var body map[string]any
	if err := json.Unmarshal(data, &body); err != nil {
		t.Fatalf("decode body: %v (%s)", err, data)
	}
	return body
}

func hasKey(m map[string]any, key string) bool {
	_, ok := m[key]
	return ok
}

// TestOpenAIMaxTokensFieldAndReasoning: max_tokens/max_completion_tokens ровно одно поле,
// OpenAIMaxTokens==0 → ни одного; DisableReasoningEffort/ReasoningEffortMap.
func TestOpenAIMaxTokensFieldAndReasoning(t *testing.T) {
	var mu sync.Mutex
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := decodeBody(t, r)
		mu.Lock()
		bodies = append(bodies, body)
		mu.Unlock()
		if body["stream"] == true {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n"))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`))
	}))
	defer srv.Close()

	do := func(mutate func(c *Client)) {
		c := NewClient("sk", srv.URL, "model-x")
		c.HTTPClient = srv.Client()
		mutate(c)
		if _, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{}); err != nil {
			t.Fatalf("Chat: %v", err)
		}
	}

	// 1) OpenAIMaxTokens == 0 → ни max_tokens, ни max_completion_tokens.
	do(func(c *Client) { c.ReasoningEffort = "high" })
	last := bodies[len(bodies)-1]
	if hasKey(last, "max_tokens") || hasKey(last, "max_completion_tokens") {
		t.Errorf("OpenAIMaxTokens=0: лишние поля лимита: %v", last)
	}
	if last["reasoning_effort"] != "high" {
		t.Errorf("reasoning_effort = %v, want high", last["reasoning_effort"])
	}

	// 2) По умолчанию max_tokens; max_completion_tokens отсутствует.
	do(func(c *Client) { c.OpenAIMaxTokens = 123 })
	last = bodies[len(bodies)-1]
	if last["max_tokens"] != float64(123) || hasKey(last, "max_completion_tokens") {
		t.Errorf("max_tokens field = max_tokens:%v max_completion_tokens:%v", last["max_tokens"], last["max_completion_tokens"])
	}

	// 3) MaxTokensField=max_completion_tokens → только max_completion_tokens.
	do(func(c *Client) { c.OpenAIMaxTokens = 123; c.MaxTokensField = "max_completion_tokens" })
	last = bodies[len(bodies)-1]
	if last["max_completion_tokens"] != float64(123) || hasKey(last, "max_tokens") {
		t.Errorf("max_completion_tokens field = max_tokens:%v max_completion_tokens:%v", last["max_tokens"], last["max_completion_tokens"])
	}

	// 4) Стримовый путь использует те же правила.
	c := NewClient("sk", srv.URL, "model-x")
	c.HTTPClient = srv.Client()
	c.OpenAIMaxTokens = 55
	c.MaxTokensField = "max_completion_tokens"
	if _, err := c.ChatStream(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{}, nil); err != nil {
		t.Fatalf("ChatStream: %v", err)
	}
	last = bodies[len(bodies)-1]
	if last["max_completion_tokens"] != float64(55) || hasKey(last, "max_tokens") {
		t.Errorf("stream body = %v", last)
	}

	// 5) DisableReasoningEffort → reasoning_effort отсутствует.
	do(func(c *Client) { c.ReasoningEffort = "high"; c.DisableReasoningEffort = true })
	last = bodies[len(bodies)-1]
	if hasKey(last, "reasoning_effort") {
		t.Errorf("DisableReasoningEffort: reasoning_effort отправлен: %v", last["reasoning_effort"])
	}

	// 6) ReasoningEffortMap: xhigh → high; max → "" (не отправлять); low → low.
	do(func(c *Client) {
		c.ReasoningEffort = "xhigh"
		c.ReasoningEffortMap = map[string]string{"xhigh": "high", "max": ""}
	})
	last = bodies[len(bodies)-1]
	if last["reasoning_effort"] != "high" {
		t.Errorf("map xhigh → %v, want high", last["reasoning_effort"])
	}
	do(func(c *Client) {
		c.ReasoningEffort = "max"
		c.ReasoningEffortMap = map[string]string{"xhigh": "high", "max": ""}
	})
	last = bodies[len(bodies)-1]
	if hasKey(last, "reasoning_effort") {
		t.Errorf("map max → \"\" должен не отправлять reasoning_effort: %v", last["reasoning_effort"])
	}
	do(func(c *Client) {
		c.ReasoningEffort = "low"
		c.ReasoningEffortMap = map[string]string{"xhigh": "high", "max": ""}
	})
	last = bodies[len(bodies)-1]
	if last["reasoning_effort"] != "low" {
		t.Errorf("map low (нет ключа) → %v, want low", last["reasoning_effort"])
	}
}

func TestMaxTokensFieldForModel(t *testing.T) {
	openai := NewClient("", "https://api.openai.com/v1", "")
	cases := map[string]string{
		"o1-preview":        maxTokensFieldMaxCompletion,
		"o1":                maxTokensFieldMaxCompletion,
		"o3-mini":           maxTokensFieldMaxCompletion,
		"o4-mini":           maxTokensFieldMaxCompletion,
		"gpt-5":             maxTokensFieldMaxCompletion,
		"gpt-5.1":           maxTokensFieldMaxCompletion,
		"gpt-6-luna":        maxTokensFieldMaxCompletion,
		"GPT-5.2":           maxTokensFieldMaxCompletion,
		"gpt-4o-mini":       maxTokensFieldMaxTokens,
		"gpt-4.1":           maxTokensFieldMaxTokens,
		"claude-sonnet-4-5": maxTokensFieldMaxTokens,
		"":                  maxTokensFieldMaxTokens,
	}
	for model, want := range cases {
		if got := openai.maxTokensFieldForModel(model); got != want {
			t.Errorf("openai/%q field = %q, want %q", model, got, want)
		}
	}
	// Не официальный OpenAI → всегда max_tokens по авто.
	other := NewClient("", "https://api.deepseek.com", "")
	for _, model := range []string{"o3-mini", "gpt-5", "gpt-6-luna"} {
		if got := other.maxTokensFieldForModel(model); got != maxTokensFieldMaxTokens {
			t.Errorf("deepseek/%q field = %q, want max_tokens", model, got)
		}
	}
	// Явная настройка важнее, включая max_tokens на api.openai.com.
	openai.MaxTokensField = "max_tokens"
	if got := openai.maxTokensFieldForModel("o3-mini"); got != maxTokensFieldMaxTokens {
		t.Errorf("явный max_tokens: %q", got)
	}
	openai.MaxTokensField = "max_completion_tokens"
	openai.BaseURL = "https://api.deepseek.com"
	if got := openai.maxTokensFieldForModel("deepseek-chat"); got != maxTokensFieldMaxCompletion {
		t.Errorf("явный max_completion_tokens: %q", got)
	}
}

// TestClientHeaders: дополнительные заголовки, {apiKey}, защита от CRLF и регистрация секретов.
func TestClientHeaders(t *testing.T) {
	type capture struct {
		header http.Header
		body   map[string]any
	}
	var mu sync.Mutex
	var reqs []capture
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := decodeBody(t, r)
		mu.Lock()
		reqs = append(reqs, capture{header: r.Header.Clone(), body: body})
		mu.Unlock()
		if strings.HasSuffix(r.URL.Path, "/v1/messages") {
			_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn"}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`))
	}))
	defer srv.Close()

	// OpenAI: X-Custom, api-key из {apiKey}, CRLF-значение пропускается, Authorization не сломан.
	key := "sk-header-test-key-123456"
	c := NewClient(key, srv.URL, "m")
	c.HTTPClient = srv.Client()
	c.Headers = map[string]string{
		"X-Custom":    "v1",
		"api-key":     "{apiKey}",
		"X-Injected":  "ok\r\nEvil: 1",
		"X-Empty-Key": "",
	}
	if _, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{}); err != nil {
		t.Fatalf("Chat: %v", err)
	}
	got := reqs[len(reqs)-1].header
	if got.Get("X-Custom") != "v1" || got.Get("api-key") != key {
		t.Errorf("headers = X-Custom %q, api-key %q", got.Get("X-Custom"), got.Get("api-key"))
	}
	if got.Get("Authorization") != "Bearer "+key {
		t.Errorf("Authorization = %q", got.Get("Authorization"))
	}
	if got.Get("Evil") != "" || got.Get("X-Injected") != "" {
		t.Errorf("CRLF-значение попало в заголовки: Ev il=%q X-Injected=%q", got.Get("Evil"), got.Get("X-Injected"))
	}
	if strings.Contains(got.Get("X-Empty-Key"), "{apiKey}") {
		t.Errorf("X-Empty-Key = %q", got.Get("X-Empty-Key"))
	}

	// Секретный заголовок с длинным значением регистрируется для Redact; короткое — нет.
	secretHeader := "sk-very-unique-header-secret-987654"
	c2 := NewClient("sk", srv.URL, "m")
	c2.HTTPClient = srv.Client()
	c2.Headers = map[string]string{"X-Api-Key": secretHeader, "X-Token": "true"}
	if _, err := c2.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{}); err != nil {
		t.Fatalf("Chat 2: %v", err)
	}
	if got := security.Redact("v=" + secretHeader); got != "v=***" {
		t.Errorf("секретный заголовок не зарегистрирован для Redact: %q", got)
	}
	if got := security.Redact("true"); got != "true" {
		t.Errorf("короткое значение заголовка замаскировано: %q", got)
	}

	// Пустой APIKey + {apiKey} → заголовок не отправляется (даже "Bearer {apiKey}" → заголовка нет вовсе),
	// остальные — отправляются.
	c3 := NewClient("", srv.URL, "m")
	c3.HTTPClient = srv.Client()
	c3.Headers = map[string]string{
		"api-key":       "{apiKey}",
		"Authorization": "Bearer {apiKey}",
		"X-Custom":      "v3",
	}
	if _, err := c3.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{}); err != nil {
		t.Fatalf("Chat 3: %v", err)
	}
	got = reqs[len(reqs)-1].header
	if got.Get("api-key") != "" || got.Get("X-Custom") != "v3" {
		t.Errorf("пустой ключ: api-key=%q X-Custom=%q", got.Get("api-key"), got.Get("X-Custom"))
	}
	if got.Get("Authorization") != "" || len(got.Values("Authorization")) != 0 {
		t.Errorf("Authorization при пустом ключе = %q (values=%v), want заголовок отсутствует", got.Get("Authorization"), got.Values("Authorization"))
	}
	if got.Get("api-key") != "" || len(got.Values("api-key")) != 0 {
		t.Errorf("api-key при пустом ключе = %q (values=%v), want заголовок отсутствует", got.Get("api-key"), got.Values("api-key"))
	}

	// Непустой ключ + "Authorization: Bearer {apiKey}" → подставляется "Bearer <key>".
	c4 := NewClient(key, srv.URL, "m")
	c4.HTTPClient = srv.Client()
	c4.Headers = map[string]string{"Authorization": "Bearer {apiKey}", "X-Custom": "v4"}
	if _, err := c4.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{}); err != nil {
		t.Fatalf("Chat 4: %v", err)
	}
	got = reqs[len(reqs)-1].header
	if got.Get("Authorization") != "Bearer "+key {
		t.Errorf("Authorization с шаблоном = %q, want %q", got.Get("Authorization"), "Bearer "+key)
	}
	if got.Get("X-Custom") != "v4" {
		t.Errorf("X-Custom = %q, want v4", got.Get("X-Custom"))
	}

	// Anthropic: дополнительные заголовки применяются вместе с x-api-key.
	ant := newAnthropicClient(srv.URL)
	ant.HTTPClient = srv.Client()
	ant.Headers = map[string]string{"X-Custom": "v-ant", "x-extra-token": "anthropic-extra-secret-12345"}
	if _, err := ant.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{}); err != nil {
		t.Fatalf("anthropic Chat: %v", err)
	}
	got = reqs[len(reqs)-1].header
	if got.Get("X-Custom") != "v-ant" || got.Get("x-api-key") != "sk-ant-test" || got.Get("anthropic-version") != AnthropicVersion {
		t.Errorf("anthropic headers: X-Custom=%q x-api-key=%q version=%q", got.Get("X-Custom"), got.Get("x-api-key"), got.Get("anthropic-version"))
	}
	if red := security.Redact("t=anthropic-extra-secret-12345"); red != "t=***" {
		t.Errorf("секретный anthropic-заголовок не зарегистрирован: %q", red)
	}
}

// TestParseOpenAIUsageDeepSeekCache: prompt_cache_hit_tokens/prompt_cache_miss_tokens.
func TestParseOpenAIUsageDeepSeekCache(t *testing.T) {
	usage := parseOpenAIUsage(json.RawMessage(`{"prompt_cache_hit_tokens":30,"prompt_cache_miss_tokens":70,"completion_tokens":5}`))
	if usage == nil || usage.PromptTokens != 100 || usage.CacheReadInputTokens != 30 || usage.CompletionTokens != 5 {
		t.Fatalf("deepseek usage = %+v", usage)
	}
	if usage.TotalTokens != 105 {
		t.Errorf("TotalTokens = %d, want 105", usage.TotalTokens)
	}
	// Приоритет prompt_tokens_details.cached_tokens сохраняется.
	usage = parseOpenAIUsage(json.RawMessage(`{"prompt_tokens":10,"completion_tokens":2,"prompt_tokens_details":{"cached_tokens":4},"prompt_cache_hit_tokens":7}`))
	if usage == nil || usage.CacheReadInputTokens != 4 || usage.PromptTokens != 10 {
		t.Errorf("priority usage = %+v", usage)
	}
	// prompt_tokens задан явно — hit+miss его не перезаписывают.
	usage = parseOpenAIUsage(json.RawMessage(`{"prompt_tokens":120,"prompt_cache_hit_tokens":30,"prompt_cache_miss_tokens":70}`))
	if usage == nil || usage.PromptTokens != 120 || usage.CacheReadInputTokens != 30 {
		t.Errorf("explicit prompt_tokens usage = %+v", usage)
	}
}

func approxEqual(got, want float64) bool {
	return math.Abs(got-want) < 1e-12
}

// TestCostRatesOpenAI: локальный расчёт цены в нестриме и стриме + приоритет цены провайдера.
func TestCostRatesOpenAI(t *testing.T) {
	var mode string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode {
		case "nonstream":
			_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":50,"total_tokens":150,"prompt_tokens_details":{"cached_tokens":40}}}`))
		case "stream-deepseek":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\n" +
				"data: {\"choices\":[],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":50,\"prompt_cache_hit_tokens\":30,\"prompt_cache_miss_tokens\":70}}\n\n" +
				"data: [DONE]\n\n"))
		case "provider-cost":
			_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":50,"cost":0.5}}`))
		}
	}))
	defer srv.Close()

	// Нестрим: uncached 60 * 2 + cacheRead 40 * 0.5 + completion 50 * 10 = (120+20+500)/1e6.
	mode = "nonstream"
	c := NewClient("sk", srv.URL, "m")
	c.HTTPClient = srv.Client()
	c.CostRates = CostRates{Input: 2, Output: 10, CacheRead: 0.5}
	resp, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if resp.Usage == nil || !approxEqual(resp.Usage.CostUSD, 0.00064) {
		t.Errorf("non-stream CostUSD = %v, want 0.00064 (usage=%+v)", resp.Usage.CostUSD, resp.Usage)
	}

	// Стрим (DeepSeek hit/miss): uncached 70 * 1 + cacheRead 30 * 0.1 + completion 50 * 2 = (70+3+100)/1e6.
	mode = "stream-deepseek"
	c2 := NewClient("sk", srv.URL, "m")
	c2.HTTPClient = srv.Client()
	c2.CostRates = CostRates{Input: 1, Output: 2, CacheRead: 0.1}
	resp, err = c2.ChatStream(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{}, nil)
	if err != nil {
		t.Fatalf("ChatStream: %v", err)
	}
	if resp.Usage == nil || !approxEqual(resp.Usage.CostUSD, 0.000173) {
		t.Errorf("stream CostUSD = %v, want 0.000173 (usage=%+v)", resp.Usage.CostUSD, resp.Usage)
	}
	if resp.Usage.CacheReadInputTokens != 30 || resp.Usage.PromptTokens != 100 {
		t.Errorf("stream cache/prompt = %d/%d, want 30/100", resp.Usage.CacheReadInputTokens, resp.Usage.PromptTokens)
	}

	// Цена провайдера важнее локального расчёта.
	mode = "provider-cost"
	c3 := NewClient("sk", srv.URL, "m")
	c3.HTTPClient = srv.Client()
	c3.CostRates = CostRates{Input: 2, Output: 10, CacheRead: 0.5}
	resp, err = c3.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{})
	if err != nil {
		t.Fatalf("Chat provider-cost: %v", err)
	}
	if resp.Usage == nil || resp.Usage.CostUSD != 0.5 {
		t.Errorf("provider cost = %v, want 0.5 (не перезаписывается локальным)", resp.Usage.CostUSD)
	}

	// Тарифы не заданы → цена остаётся 0.
	mode = "nonstream"
	c4 := NewClient("sk", srv.URL, "m")
	c4.HTTPClient = srv.Client()
	resp, err = c4.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{})
	if err != nil {
		t.Fatalf("Chat no rates: %v", err)
	}
	if resp.Usage == nil || resp.Usage.CostUSD != 0 {
		t.Errorf("no rates CostUSD = %v, want 0", resp.Usage.CostUSD)
	}
}

// TestCostRatesAnthropic: локальный расчёт цены в стриме и нестриме с cache-полями.
func TestCostRatesAnthropic(t *testing.T) {
	const usageJSON = `"usage":{"input_tokens":100,"output_tokens":50,"cache_creation_input_tokens":20,"cache_read_input_tokens":30}`
	var stream bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !stream {
			_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn",` + usageJSON + `}`))
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(
			"data: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":100,\"output_tokens\":1,\"cache_creation_input_tokens\":20,\"cache_read_input_tokens\":30}}}\n\n" +
				"data: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n" +
				"data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"ok\"}}\n\n" +
				"data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":50}}\n\n" +
				"data: {\"type\":\"message_stop\"}\n\n"))
	}))
	defer srv.Close()
	// uncached 100 * 3 + cacheRead 30 * 0.3 + cacheWrite 20 * 3.75 + completion 50 * 15
	// = (300 + 9 + 75 + 750) / 1e6 = 0.001134.
	rates := CostRates{Input: 3, Output: 15, CacheRead: 0.3, CacheWrite: 3.75}

	stream = false
	c := newAnthropicClient(srv.URL)
	c.HTTPClient = srv.Client()
	c.CostRates = rates
	resp, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{})
	if err != nil {
		t.Fatalf("anthropic Chat: %v", err)
	}
	if resp.Usage == nil || !approxEqual(resp.Usage.CostUSD, 0.001134) {
		t.Errorf("anthropic non-stream CostUSD = %v, want 0.001134 (usage=%+v)", resp.Usage.CostUSD, resp.Usage)
	}

	stream = true
	c2 := newAnthropicClient(srv.URL)
	c2.HTTPClient = srv.Client()
	c2.CostRates = rates
	resp, err = c2.ChatStream(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{}, nil)
	if err != nil {
		t.Fatalf("anthropic ChatStream: %v", err)
	}
	if resp.Usage == nil || resp.Usage.PromptTokens != 150 || resp.Usage.CompletionTokens != 50 || !approxEqual(resp.Usage.CostUSD, 0.001134) {
		t.Errorf("anthropic stream usage = %+v, want prompt=150 completion=50 cost=0.001134", resp.Usage)
	}
}

// TestAnthropicPromptCaching: маркеры cache_control на system, последнем инструменте и
// последнем подходящем блоке последнего user-сообщения; не на thinking; всего ≤ 3.
func TestAnthropicPromptCaching(t *testing.T) {
	var rawBody []byte
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawBody, _ = io.ReadAll(r.Body)
		body = map[string]any{}
		_ = json.Unmarshal(rawBody, &body)
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn"}`))
	}))
	defer srv.Close()

	messages := []Message{
		{Role: "system", Content: "Ты — тест."},
		{Role: "user", Content: "turn 1"},
		{Role: "assistant", Content: "answer 1"},
		{Role: "user", Content: "turn 2"},
		{Role: "assistant", Content: "answer 2"},
		{Role: "user", Content: "turn 3"},
		{Role: "assistant", RawContent: json.RawMessage(`[{"type":"thinking","thinking":"t","signature":"s"}]`), ToolCalls: []ToolCall{{ID: "toolu_1", Type: "function", Function: FunctionCall{Name: "f", Arguments: "{}"}}}},
		{Role: "tool", ToolCallID: "toolu_1", Content: "tool result 1"},
		{Role: "assistant", Content: "after tool"},
		{Role: "tool", ToolCallID: "toolu_2", Content: "tool result 2"},
	}
	tools := []ToolDefinition{
		{Type: "function", Function: ToolFunctionDef{Name: "a", Description: "A", Parameters: json.RawMessage(`{"type":"object"}`)}},
		{Type: "function", Function: ToolFunctionDef{Name: "b", Description: "B", Parameters: json.RawMessage(`{"type":"object"}`)}},
	}

	// PromptCaching=true.
	c := newAnthropicClient(srv.URL)
	c.HTTPClient = srv.Client()
	c.PromptCaching = true
	if _, err := c.Chat(context.Background(), messages, ChatOptions{Tools: tools}); err != nil {
		t.Fatalf("Chat: %v", err)
	}
	sysBlocks, ok := body["system"].([]any)
	if !ok || len(sysBlocks) != 1 {
		t.Fatalf("system = %#v, want массив из одного блока", body["system"])
	}
	sysBlock, _ := sysBlocks[0].(map[string]any)
	if sysBlock["type"] != "text" || sysBlock["text"] != "Ты — тест." {
		t.Errorf("system block = %#v", sysBlock)
	}
	if cc, _ := sysBlock["cache_control"].(map[string]any); cc == nil || cc["type"] != "ephemeral" {
		t.Errorf("system cache_control = %#v", sysBlock["cache_control"])
	}
	toolList, _ := body["tools"].([]any)
	if len(toolList) != 2 {
		t.Fatalf("tools = %#v", body["tools"])
	}
	firstTool, _ := toolList[0].(map[string]any)
	lastTool, _ := toolList[1].(map[string]any)
	if hasKey(firstTool, "cache_control") {
		t.Errorf("первый инструмент не должен иметь cache_control: %#v", firstTool)
	}
	if cc, _ := lastTool["cache_control"].(map[string]any); cc == nil || cc["type"] != "ephemeral" {
		t.Errorf("последний инструмент cache_control = %#v", lastTool["cache_control"])
	}
	msgs, _ := body["messages"].([]any)
	lastMsg, _ := msgs[len(msgs)-1].(map[string]any)
	if lastMsg["role"] != "user" {
		t.Fatalf("последнее сообщение role = %v, want user", lastMsg["role"])
	}
	lastBlocks, _ := lastMsg["content"].([]any)
	lastBlock, _ := lastBlocks[len(lastBlocks)-1].(map[string]any)
	if lastBlock["type"] != "tool_result" {
		t.Errorf("последний блок = %#v, want tool_result", lastBlock)
	}
	if cc, _ := lastBlock["cache_control"].(map[string]any); cc == nil || cc["type"] != "ephemeral" {
		t.Errorf("последний блок не получил cache_control: %#v", lastBlock["cache_control"])
	}
	// На thinking/tool_use маркеров нет (и вообще ни на одном ассистентском блоке).
	for _, m := range msgs[:len(msgs)-1] {
		mm, _ := m.(map[string]any)
		if mm["role"] == "assistant" {
			if blocks, ok := mm["content"].([]any); ok {
				for _, b := range blocks {
					bm, _ := b.(map[string]any)
					if hasKey(bm, "cache_control") {
						t.Errorf("cache_control на assistant-блоке %v: %#v", bm["type"], bm)
					}
				}
			}
		}
	}
	count := strings.Count(string(rawBody), `"cache_control"`)
	if count != 3 || count > 3 {
		t.Errorf("маркеров cache_control = %d, want 3 (≤ 3, лимит Anthropic 4)", count)
	}

	// PromptCaching=false → system строкой, маркеров нет.
	c2 := newAnthropicClient(srv.URL)
	c2.HTTPClient = srv.Client()
	if _, err := c2.Chat(context.Background(), messages, ChatOptions{Tools: tools}); err != nil {
		t.Fatalf("Chat default: %v", err)
	}
	if sys, ok := body["system"].(string); !ok || sys != "Ты — тест." {
		t.Errorf("без кэша system = %#v, want строку", body["system"])
	}
	if strings.Contains(string(rawBody), "cache_control") {
		t.Errorf("без PromptCaching найден cache_control: %s", rawBody)
	}

	// Пустой system не добавляет system-блок с маркером.
	c3 := newAnthropicClient(srv.URL)
	c3.HTTPClient = srv.Client()
	c3.PromptCaching = true
	if _, err := c3.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{}); err != nil {
		t.Fatalf("Chat no system: %v", err)
	}
	if hasKey(body, "system") {
		t.Errorf("пустой system не должен попадать в body: %#v", body["system"])
	}
	if count := strings.Count(string(rawBody), `"cache_control"`); count != 1 {
		t.Errorf("только последний user-блок: маркеров %d, want 1", count)
	}
	msgs, _ = body["messages"].([]any)
	lastMsg, _ = msgs[len(msgs)-1].(map[string]any)
	strBlocks, ok := lastMsg["content"].([]any)
	if !ok || len(strBlocks) != 1 {
		t.Fatalf("string content не превращён в блоки: %#v", lastMsg["content"])
	}
	sb, _ := strBlocks[0].(map[string]any)
	if sb["type"] != "text" || sb["text"] != "hi" || sb["cache_control"] == nil {
		t.Errorf("блок последнего сообщения = %#v", sb)
	}
}

// TestMarkAnthropicLastMessageCache: выбор блока для маркера (не thinking/tool_use).
func TestMarkAnthropicLastMessageCache(t *testing.T) {
	mk := func(content any) []map[string]any {
		return []map[string]any{{"role": "user", "content": content}}
	}
	// thinking первым, text последним → маркер на text, не на thinking.
	msgs := mk([]any{
		map[string]any{"type": "thinking", "thinking": "t", "signature": "s"},
		map[string]any{"type": "text", "text": "visible"},
	})
	markAnthropicLastMessageCache(msgs)
	blocks := msgs[0]["content"].([]any)
	if hasKey(blocks[0].(map[string]any), "cache_control") {
		t.Error("cache_control поставлен на thinking-блок")
	}
	if blocks[1].(map[string]any)["cache_control"] == nil {
		t.Error("cache_control не поставлен на text-блок")
	}
	// Только thinking → маркера нет.
	msgs = mk([]any{map[string]any{"type": "thinking", "thinking": "t"}})
	markAnthropicLastMessageCache(msgs)
	if hasKey(msgs[0]["content"].([]any)[0].(map[string]any), "cache_control") {
		t.Error("cache_control поставлен на единственный thinking-блок")
	}
	// tool_use пропускается, image получает маркер.
	msgs = mk([]any{
		map[string]any{"type": "tool_use", "id": "t1"},
		map[string]any{"type": "image"},
	})
	markAnthropicLastMessageCache(msgs)
	blocks = msgs[0]["content"].([]any)
	if hasKey(blocks[0].(map[string]any), "cache_control") || blocks[1].(map[string]any)["cache_control"] == nil {
		t.Errorf("tool_use/image блоки = %#v", blocks)
	}
	// Последнее сообщение assistant → не трогаем.
	msgs = []map[string]any{{"role": "assistant", "content": "hi"}}
	markAnthropicLastMessageCache(msgs)
	if msgs[0]["content"] != "hi" {
		t.Errorf("assistant-сообщение изменено: %#v", msgs[0]["content"])
	}
	// Пустой список/пустая строка/неизвестный тип не паникуют.
	markAnthropicLastMessageCache(nil)
	msgs = mk("")
	markAnthropicLastMessageCache(msgs)
	if msgs[0]["content"] != "" {
		t.Errorf("пустая строка изменена: %#v", msgs[0]["content"])
	}
}

// TestAnthropicBearerAuth: BearerAuth → Authorization: Bearer и нет x-api-key; по умолчанию — x-api-key.
func TestAnthropicBearerAuth(t *testing.T) {
	var auth, xAPIKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		xAPIKey = r.Header.Get("x-api-key")
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn"}`))
	}))
	defer srv.Close()

	c := newAnthropicClient(srv.URL)
	c.HTTPClient = srv.Client()
	c.BearerAuth = true
	if _, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{}); err != nil {
		t.Fatalf("Chat bearer: %v", err)
	}
	if auth != "Bearer sk-ant-test" || xAPIKey != "" {
		t.Errorf("bearer: Authorization=%q x-api-key=%q, want Bearer / empty", auth, xAPIKey)
	}

	c2 := newAnthropicClient(srv.URL)
	c2.HTTPClient = srv.Client()
	if _, err := c2.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{}); err != nil {
		t.Fatalf("Chat default: %v", err)
	}
	if xAPIKey != "sk-ant-test" || auth != "" {
		t.Errorf("default: Authorization=%q x-api-key=%q, want empty / key", auth, xAPIKey)
	}

	// Пустой ключ + BearerAuth → ни Authorization, ни x-api-key.
	c3 := newAnthropicClient(srv.URL)
	c3.HTTPClient = srv.Client()
	c3.APIKey = ""
	c3.BearerAuth = true
	if _, err := c3.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{}); err != nil {
		t.Fatalf("Chat empty key: %v", err)
	}
	if auth != "" || xAPIKey != "" {
		t.Errorf("empty key bearer: Authorization=%q x-api-key=%q", auth, xAPIKey)
	}
}

// TestAnthropicTokenPlan: согласованный план (max_tokens, thinking budget) с клампом по лимиту модели.
func TestAnthropicTokenPlan(t *testing.T) {
	cases := []struct {
		configured, budget, limit int
		wantMax, wantBudget       int
	}{
		{8192, 8192, 200000, 16384, 8192}, // на ответ остаётся 8192
		{0, 8192, 200000, 16384, 8192},
		{0, 4096, 200000, 12288, 4096},
		{0, 1024, 200000, 9216, 1024},
		{8192, 8192, 12000, 12000, 7904}, // кламп по лимиту модели: budget <= total-1024
		{8192, 8192, 6000, 6000, 1904},
		{8192, 1024, 8192, 8192, 1024},
		{0, 0, 128000, 8192, 0},     // thinking выключен
		{8, 0, 128000, 8, 0},        // probe MaxTokens: 8 сохраняется
		{8192, 0, 4000, 4000, 0},    // без thinking max_tokens клампится по лимиту
		{8192, 8192, 1000, 1000, 0}, // лимит слишком мал — thinking отключается
	}
	for _, tc := range cases {
		gotMax, gotBudget := anthropicTokenPlan(tc.configured, tc.budget, tc.limit)
		if gotMax != tc.wantMax || gotBudget != tc.wantBudget {
			t.Errorf("anthropicTokenPlan(%d,%d,%d) = (%d,%d), want (%d,%d)", tc.configured, tc.budget, tc.limit, gotMax, gotBudget, tc.wantMax, tc.wantBudget)
		}
		if gotBudget > 0 {
			if gotBudget < 1024 {
				t.Errorf("(%d,%d,%d): budget %d < 1024", tc.configured, tc.budget, tc.limit, gotBudget)
			}
			if gotMax-gotBudget < 1024 {
				t.Errorf("(%d,%d,%d): на ответ осталось %d < 1024", tc.configured, tc.budget, tc.limit, gotMax-gotBudget)
			}
		}
		if tc.limit > 0 && gotMax > tc.limit {
			t.Errorf("(%d,%d,%d): max_tokens %d > limit", tc.configured, tc.budget, tc.limit, gotMax)
		}
	}
}

// TestAnthropicPayloadTokenPlanClamp: anthropicPayload использует клампнутый план — в т.ч.
// отключает thinking, если лимит модели слишком мал.
func TestAnthropicPayloadTokenPlanClamp(t *testing.T) {
	c := newAnthropicClient("http://127.0.0.1")
	c.MaxTokens = 8192
	c.ReasoningEffort = "high"
	c.MaxTokensLimit = 12000
	payload, err := c.anthropicPayload([]Message{{Role: "user", Content: "hi"}}, ChatOptions{}, false)
	if err != nil {
		t.Fatalf("anthropicPayload: %v", err)
	}
	var body map[string]any
	if err := json.Unmarshal(payload, &body); err != nil {
		t.Fatal(err)
	}
	if body["max_tokens"] != float64(12000) {
		t.Errorf("max_tokens = %v, want 12000", body["max_tokens"])
	}
	thinking, _ := body["thinking"].(map[string]any)
	if thinking == nil || thinking["budget_tokens"] != float64(7904) {
		t.Errorf("thinking = %#v, want budget 7904", body["thinking"])
	}

	c.MaxTokensLimit = 1000
	payload, err = c.anthropicPayload([]Message{{Role: "user", Content: "hi"}}, ChatOptions{}, false)
	if err != nil {
		t.Fatalf("anthropicPayload small limit: %v", err)
	}
	body = map[string]any{}
	if err := json.Unmarshal(payload, &body); err != nil {
		t.Fatal(err)
	}
	if body["max_tokens"] != float64(1000) {
		t.Errorf("max_tokens = %v, want 1000", body["max_tokens"])
	}
	if hasKey(body, "thinking") {
		t.Errorf("thinking должен быть отключён при маленьком лимите: %#v", body["thinking"])
	}

	// Probe (MaxTokens: 8, без effort) остаётся 8.
	c.MaxTokens = 8
	c.ReasoningEffort = ""
	c.MaxTokensLimit = 128000
	payload, _ = c.anthropicPayload([]Message{{Role: "user", Content: "hi"}}, ChatOptions{}, false)
	body = map[string]any{}
	_ = json.Unmarshal(payload, &body)
	if body["max_tokens"] != float64(8) || hasKey(body, "thinking") {
		t.Errorf("probe payload max_tokens=%v thinking=%v", body["max_tokens"], body["thinking"])
	}
}

// TestEndpointWithQueryAndTimeoutError: query сохраняется в Endpoint; таймаут содержит URL.
func TestEndpointWithQuery(t *testing.T) {
	cases := map[string]string{
		"https://my.openai.azure.com/openai/deployments/d1?api-version=2024-10-21": "https://my.openai.azure.com/openai/deployments/d1/chat/completions?api-version=2024-10-21",
		"https://x.example/v1/chat/completions?api-version=1":                      "https://x.example/v1/chat/completions?api-version=1",
		"https://api.deepseek.com":                                                 "https://api.deepseek.com/chat/completions",
	}
	for in, want := range cases {
		if got := Endpoint(in); got != want {
			t.Errorf("Endpoint(%q) = %q, want %q", in, got, want)
		}
	}
	if got := AnthropicEndpoint("https://x.example/v1?beta=1"); got != "https://x.example/v1/messages?beta=1" {
		t.Errorf("AnthropicEndpoint with query = %q", got)
	}
}

func TestRequestTimeoutErrorIncludesURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"late"},"finish_reason":"stop"}]}`))
	}))
	defer srv.Close()
	c := NewClient("sk", srv.URL, "m")
	c.HTTPClient = srv.Client()
	c.Timeout = 50 * time.Millisecond
	_, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{})
	if err == nil {
		t.Fatal("ожидался таймаут")
	}
	if !strings.Contains(err.Error(), "таймаут запроса") || !strings.Contains(err.Error(), "(url: "+srv.URL+"/chat/completions)") {
		t.Errorf("err = %q, want таймаут запроса и (url: %s/chat/completions)", err.Error(), srv.URL)
	}
}
