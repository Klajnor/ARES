package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"ares/internal/fsutil"
	"ares/internal/security"
)

const (
	// DefaultTimeout — таймаут на весь запрос, включая чтение тела ответа.
	DefaultTimeout = 120 * time.Second
	// DefaultMaxTokens — max_tokens для Anthropic (обязательное поле).
	DefaultMaxTokens = 8192
	// AnthropicVersion — версия Anthropic Messages API.
	AnthropicVersion = "2023-06-01"
	// DefaultAnthropicBaseURL — базовый URL Anthropic API.
	DefaultAnthropicBaseURL = "https://api.anthropic.com"
)

// Client — клиент LLM: OpenAI-совместимый /chat/completions (provider "openai", по умолчанию)
// или Anthropic Messages API (provider "anthropic").
type Client struct {
	Provider        string // "openai" | "anthropic"; пусто = openai
	APIKey          string // может быть пустым (Ollama/локальные/без-ключевые endpoint'ы)
	BaseURL         string
	Model           string
	MaxTokens       int    // Anthropic max_tokens (0 = 8192)
	ReasoningEffort string // "" | low | medium | high
	HTTPClient      *http.Client
	Timeout         time.Duration
}

// NewClient создаёт OpenAI-совместимый клиент с таймаутом по умолчанию.
// HTTPClient/Timeout/Provider/... можно переопределить (тесты).
func NewClient(apiKey, baseURL, model string) *Client {
	return &Client{
		Provider:   "openai",
		APIKey:     apiKey,
		BaseURL:    baseURL,
		Model:      model,
		MaxTokens:  DefaultMaxTokens,
		HTTPClient: http.DefaultClient,
		Timeout:    DefaultTimeout,
	}
}

func (c *Client) provider() string {
	if strings.EqualFold(strings.TrimSpace(c.Provider), "anthropic") {
		return "anthropic"
	}
	return "openai"
}

// Endpoint нормализует baseURL для OpenAI-совместимого API: без хвостового "/", с суффиксом /chat/completions.
func Endpoint(baseURL string) string {
	b := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if strings.HasSuffix(b, "/chat/completions") {
		return b
	}
	return b + "/chat/completions"
}

// AnthropicEndpoint нормализует baseURL для Anthropic Messages API: <base>/v1/messages
// (если base уже с /v1 или /v1/messages — не дублирует).
func AnthropicEndpoint(baseURL string) string {
	b := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if b == "" {
		b = DefaultAnthropicBaseURL
	}
	if strings.HasSuffix(b, "/v1/messages") {
		return b
	}
	if strings.HasSuffix(b, "/v1") {
		return b + "/messages"
	}
	return b + "/v1/messages"
}

// ChatOptions — необязательные параметры запроса.
type ChatOptions struct {
	Tools       []ToolDefinition
	Model       string
	Temperature *float64
}

func (c *Client) timeout() time.Duration {
	if c.Timeout <= 0 {
		return DefaultTimeout
	}
	return c.Timeout
}

func (c *Client) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return http.DefaultClient
}

// postJSON отправляет JSON-запрос с таймаутом на весь запрос (включая чтение тела).
// Возвращает HTTP-статус, текст статуса и тело; сетевые ошибки/таймаут — понятные ошибки по-русски.
func (c *Client) postJSON(ctx context.Context, url string, headers map[string]string, payload []byte) (int, []byte, error) {
	timeout := c.timeout()
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		// В ошибках URL и текст ошибки не должны раскрывать userinfo (токены/пароли).
		return 0, nil, fmt.Errorf("LLM: некорректный запрос к %s: %s", security.MaskURL(url), security.MaskURLs(err.Error()))
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}

	timeoutErr := func() error {
		return fmt.Errorf("LLM: таймаут запроса (%d мс)", timeout.Milliseconds())
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		if errors.Is(reqCtx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
			return 0, nil, timeoutErr()
		}
		if ctx.Err() != nil {
			return 0, nil, fmt.Errorf("LLM: запрос отменён: %w", ctx.Err())
		}
		return 0, nil, fmt.Errorf("LLM: не удалось выполнить запрос к %s: %s", security.MaskURL(url), security.MaskURLs(err.Error()))
	}
	defer resp.Body.Close()

	// Таймаут действует и на чтение тела, а не только на заголовки.
	text, err := io.ReadAll(resp.Body)
	if err != nil {
		if errors.Is(reqCtx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
			return 0, nil, timeoutErr()
		}
		if ctx.Err() != nil {
			return 0, nil, fmt.Errorf("LLM: запрос отменён: %w", ctx.Err())
		}
		return 0, nil, fmt.Errorf("LLM: не удалось прочитать тело ответа: %s", security.MaskURLs(err.Error()))
	}
	return resp.StatusCode, text, nil
}

func apiError(provider string, status int, text []byte) error {
	detail := security.MaskURLs(security.Redact(extractErrorMessage(string(text))))
	if detail == "" {
		detail = "пустой ответ"
	}
	msg := fmt.Sprintf("LLM: HTTP %d %s: %s", status, http.StatusText(status), detail)
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		if provider == "anthropic" {
			msg += " (проверьте ключ AI_API_KEY / заголовок x-api-key; для локальных endpoint'ов без ключа оставьте ключ пустым)"
		} else {
			msg += " (проверьте ключ AI_API_KEY; для локальных endpoint'ов без ключа оставьте ключ пустым)"
		}
	}
	return errors.New(msg)
}

// Chat отправляет сообщения в LLM и возвращает ответ (с нормализованными tool_calls).
func (c *Client) Chat(ctx context.Context, messages []Message, opts ChatOptions) (*ChatResponse, error) {
	if c.provider() == "anthropic" {
		return c.chatAnthropic(ctx, messages, opts)
	}
	return c.chatOpenAI(ctx, messages, opts)
}

// ---------- OpenAI-совместимый API ----------

// openAIMessage — сообщение для OpenAI-совместимого запроса: без внутренних полей
// (RawContent с Anthropic thinking-блоками, CreatedAt) — их нельзя отправлять в OpenAI API.
type openAIMessage struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	Name       string     `json:"name,omitempty"`
}

func toOpenAIMessages(messages []Message) []openAIMessage {
	out := make([]openAIMessage, 0, len(messages))
	for _, msg := range messages {
		out = append(out, openAIMessage{
			Role:       msg.Role,
			Content:    msg.Content,
			ToolCalls:  msg.ToolCalls,
			ToolCallID: msg.ToolCallID,
			Name:       msg.Name,
		})
	}
	return out
}

type openAIRequest struct {
	Model           string           `json:"model"`
	Messages        []openAIMessage  `json:"messages"`
	Stream          bool             `json:"stream"`
	Tools           []ToolDefinition `json:"tools,omitempty"`
	ToolChoice      string           `json:"tool_choice,omitempty"`
	Temperature     *float64         `json:"temperature,omitempty"`
	ReasoningEffort string           `json:"reasoning_effort,omitempty"`
}

func (c *Client) chatOpenAI(ctx context.Context, messages []Message, opts ChatOptions) (*ChatResponse, error) {
	model := opts.Model
	if model == "" {
		model = c.Model
	}
	reqBody := openAIRequest{
		Model:           model,
		Messages:        toOpenAIMessages(messages),
		Stream:          false,
		Temperature:     opts.Temperature,
		ReasoningEffort: strings.TrimSpace(c.ReasoningEffort),
	}
	if len(opts.Tools) > 0 {
		reqBody.Tools = opts.Tools
		reqBody.ToolChoice = "auto"
	}
	payload, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("LLM: не удалось собрать запрос: %w", err)
	}

	url := Endpoint(c.BaseURL)
	headers := map[string]string{"Content-Type": "application/json"}
	if strings.TrimSpace(c.APIKey) != "" {
		headers["Authorization"] = "Bearer " + c.APIKey
	}
	status, text, err := c.postJSON(ctx, url, headers, payload)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, apiError("openai", status, text)
	}

	var data struct {
		Choices []struct {
			Message      json.RawMessage `json:"message"`
			FinishReason string          `json:"finish_reason"`
		} `json:"choices"`
		Usage json.RawMessage `json:"usage"`
	}
	if err := json.Unmarshal(text, &data); err != nil {
		return nil, fmt.Errorf("LLM: ответ не является JSON: %s", fsutil.HeadRunes(string(text), 200))
	}
	if len(data.Choices) == 0 || len(bytes.TrimSpace(data.Choices[0].Message)) == 0 || bytes.Equal(bytes.TrimSpace(data.Choices[0].Message), []byte("null")) {
		return nil, fmt.Errorf("LLM: в ответе нет choices[0].message: %s", fsutil.HeadRunes(string(text), 200))
	}
	var rawMsg Message
	if err := json.Unmarshal(data.Choices[0].Message, &rawMsg); err != nil {
		return nil, fmt.Errorf("LLM: некорректное choices[0].message: %w", err)
	}

	toolCalls := normalizeToolCalls(rawMsg.ToolCalls)
	message := Message{Role: "assistant", Content: rawMsg.Content}
	if len(toolCalls) > 0 {
		message.ToolCalls = toolCalls
	}
	return &ChatResponse{
		Message:      message,
		FinishReason: data.Choices[0].FinishReason,
		Usage:        parseOpenAIUsage(data.Usage),
	}, nil
}

// parseOpenAIUsage разбирает usage OpenAI-совместимых API, включая reasoning tokens и cache-поля.
func parseOpenAIUsage(raw json.RawMessage) *Usage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	var u struct {
		PromptTokens            int `json:"prompt_tokens"`
		CompletionTokens        int `json:"completion_tokens"`
		TotalTokens             int `json:"total_tokens"`
		ReasoningTokens         int `json:"reasoning_tokens"`
		CompletionTokensDetails *struct {
			ReasoningTokens int `json:"reasoning_tokens"`
		} `json:"completion_tokens_details"`
		PromptTokensDetails *struct {
			CachedTokens int `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
	}
	if err := json.Unmarshal(trimmed, &u); err != nil {
		return nil
	}
	usage := &Usage{
		PromptTokens:     u.PromptTokens,
		CompletionTokens: u.CompletionTokens,
		TotalTokens:      u.TotalTokens,
		ReasoningTokens:  u.ReasoningTokens,
	}
	if u.CompletionTokensDetails != nil && u.CompletionTokensDetails.ReasoningTokens > 0 {
		usage.ReasoningTokens = u.CompletionTokensDetails.ReasoningTokens
	}
	if u.PromptTokensDetails != nil {
		usage.CacheReadInputTokens = u.PromptTokensDetails.CachedTokens
	}
	if usage.TotalTokens == 0 {
		usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
	}
	return usage
}

// normalizeToolCalls проставляет уникальные fallback-id вызовам без id (или с дублирующимися id).
func normalizeToolCalls(calls []ToolCall) []ToolCall {
	if len(calls) == 0 {
		return nil
	}
	used := map[string]struct{}{}
	out := make([]ToolCall, 0, len(calls))
	for _, call := range calls {
		id := strings.TrimSpace(call.ID)
		if id == "" {
			for {
				id = "call_" + fsutil.RandomHex(16)
				if _, exists := used[id]; !exists {
					break
				}
			}
		} else if _, exists := used[id]; exists {
			for {
				candidate := "call_" + fsutil.RandomHex(16)
				if _, exists := used[candidate]; !exists {
					id = candidate
					break
				}
			}
		}
		used[id] = struct{}{}
		typ := call.Type
		if typ == "" {
			typ = "function"
		}
		out = append(out, ToolCall{
			ID:       id,
			Type:     typ,
			Function: FunctionCall{Name: call.Function.Name, Arguments: call.Function.Arguments},
		})
	}
	return out
}

// ---------- Anthropic Messages API ----------

// anthropicThinkingBudget — бюджет thinking-токенов по reasoning effort (0 = thinking не включён).
func anthropicThinkingBudget(effort string) int {
	switch strings.ToLower(strings.TrimSpace(effort)) {
	case "low":
		return 1024
	case "medium":
		return 4096
	case "high":
		return 8192
	}
	return 0
}

// anthropicMaxTokens возвращает max_tokens с учётом бюджета thinking (max_tokens должен быть больше бюджета).
func anthropicMaxTokens(configured, budget int) int {
	mt := configured
	if mt <= 0 {
		mt = DefaultMaxTokens
	}
	if budget > 0 && mt <= budget {
		mt = budget + 1024
	}
	return mt
}

func compactJSONOr(raw json.RawMessage, fallback string) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return fallback
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, trimmed); err != nil {
		return fallback
	}
	return buf.String()
}

// buildAnthropicMessages превращает нашу историю сообщений в messages Антропика:
// system выносится отдельно, assistant — content-блоки (thinking-блоки из RawContent как есть + text + tool_use),
// tool-результаты — user-сообщение с блоками tool_result (несколько подряд склеиваются в одно сообщение).
func buildAnthropicMessages(messages []Message) ([]map[string]any, string) {
	out := make([]map[string]any, 0, len(messages))
	systemParts := []string{}
	lastWasToolResults := false
	for _, msg := range messages {
		switch msg.Role {
		case "system":
			if msg.Content != "" {
				systemParts = append(systemParts, msg.Content)
			}
		case "assistant":
			lastWasToolResults = false
			blocks := make([]any, 0, 2+len(msg.ToolCalls))
			if len(bytes.TrimSpace(msg.RawContent)) > 0 {
				var rawBlocks []json.RawMessage
				if err := json.Unmarshal(msg.RawContent, &rawBlocks); err == nil {
					for _, raw := range rawBlocks {
						blocks = append(blocks, raw)
					}
				}
			}
			if msg.Content != "" {
				blocks = append(blocks, map[string]any{"type": "text", "text": msg.Content})
			}
			for _, call := range msg.ToolCalls {
				input := json.RawMessage(call.Function.Arguments)
				if compactJSONOr(input, "") == "" {
					input = json.RawMessage(`{}`)
				}
				blocks = append(blocks, map[string]any{
					"type":  "tool_use",
					"id":    call.ID,
					"name":  call.Function.Name,
					"input": input,
				})
			}
			if len(blocks) == 0 {
				blocks = append(blocks, map[string]any{"type": "text", "text": ""})
			}
			out = append(out, map[string]any{"role": "assistant", "content": blocks})
		case "tool":
			block := map[string]any{
				"type":        "tool_result",
				"tool_use_id": msg.ToolCallID,
				"content":     msg.Content,
			}
			if lastWasToolResults && len(out) > 0 {
				prev := out[len(out)-1]
				if prevBlocks, ok := prev["content"].([]any); ok {
					prev["content"] = append(prevBlocks, block)
					continue
				}
			}
			out = append(out, map[string]any{"role": "user", "content": []any{block}})
			lastWasToolResults = true
		default: // user и неизвестные
			lastWasToolResults = false
			out = append(out, map[string]any{"role": "user", "content": msg.Content})
		}
	}
	return out, strings.Join(systemParts, "\n\n")
}

func (c *Client) chatAnthropic(ctx context.Context, messages []Message, opts ChatOptions) (*ChatResponse, error) {
	model := opts.Model
	if model == "" {
		model = c.Model
	}
	budget := anthropicThinkingBudget(c.ReasoningEffort)
	anthMessages, system := buildAnthropicMessages(messages)
	body := map[string]any{
		"model":      model,
		"max_tokens": anthropicMaxTokens(c.MaxTokens, budget),
		"messages":   anthMessages,
	}
	if system != "" {
		body["system"] = system
	}
	if len(opts.Tools) > 0 {
		tools := make([]map[string]any, 0, len(opts.Tools))
		for _, def := range opts.Tools {
			schema := json.RawMessage(def.Function.Parameters)
			if len(bytes.TrimSpace(schema)) == 0 {
				schema = json.RawMessage(`{"type":"object","properties":{}}`)
			}
			tools = append(tools, map[string]any{
				"name":         def.Function.Name,
				"description":  def.Function.Description,
				"input_schema": schema,
			})
		}
		body["tools"] = tools
	}
	if budget > 0 {
		body["thinking"] = map[string]any{"type": "enabled", "budget_tokens": budget}
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("LLM: не удалось собрать запрос: %w", err)
	}

	url := AnthropicEndpoint(c.BaseURL)
	headers := map[string]string{
		"Content-Type":      "application/json",
		"anthropic-version": AnthropicVersion,
	}
	if strings.TrimSpace(c.APIKey) != "" {
		headers["x-api-key"] = c.APIKey
	}
	status, text, err := c.postJSON(ctx, url, headers, payload)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, apiError("anthropic", status, text)
	}

	var data struct {
		Content    []json.RawMessage `json:"content"`
		StopReason string            `json:"stop_reason"`
		Usage      *struct {
			InputTokens              int `json:"input_tokens"`
			OutputTokens             int `json:"output_tokens"`
			CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
			CacheReadInputTokens     int `json:"cache_read_input_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(text, &data); err != nil {
		return nil, fmt.Errorf("LLM: ответ не является JSON: %s", fsutil.HeadRunes(string(text), 200))
	}
	if len(data.Content) == 0 && data.StopReason == "" {
		return nil, fmt.Errorf("LLM: в ответе нет content: %s", fsutil.HeadRunes(string(text), 200))
	}

	var (
		textBuilder strings.Builder
		toolCalls   []ToolCall
		thinkingRaw []json.RawMessage
		usedIDs     = map[string]bool{}
	)
	for _, rawBlock := range data.Content {
		var block struct {
			Type  string          `json:"type"`
			Text  string          `json:"text"`
			ID    string          `json:"id"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		}
		if err := json.Unmarshal(rawBlock, &block); err != nil {
			continue
		}
		switch block.Type {
		case "text":
			textBuilder.WriteString(block.Text)
		case "tool_use":
			id := strings.TrimSpace(block.ID)
			if id == "" || usedIDs[id] {
				for {
					id = "toolu_" + fsutil.RandomHex(12)
					if !usedIDs[id] {
						break
					}
				}
			}
			usedIDs[id] = true
			toolCalls = append(toolCalls, ToolCall{
				ID:   id,
				Type: "function",
				Function: FunctionCall{
					Name:      block.Name,
					Arguments: compactJSONOr(block.Input, "{}"),
				},
			})
		case "thinking", "redacted_thinking":
			thinkingRaw = append(thinkingRaw, append(json.RawMessage(nil), rawBlock...))
		}
	}

	message := Message{Role: "assistant", Content: textBuilder.String()}
	if len(toolCalls) > 0 {
		message.ToolCalls = toolCalls
	}
	if len(thinkingRaw) > 0 {
		// Сырые thinking/redacted_thinking блоки (с signature) возвращаем в историю как есть.
		rawJoined, err := json.Marshal(thinkingRaw)
		if err == nil {
			message.RawContent = rawJoined
		}
	}

	var usage *Usage
	if data.Usage != nil {
		promptTokens := data.Usage.InputTokens + data.Usage.CacheCreationInputTokens + data.Usage.CacheReadInputTokens
		completionTokens := data.Usage.OutputTokens
		usage = &Usage{
			PromptTokens:             promptTokens,
			CompletionTokens:         completionTokens,
			TotalTokens:              promptTokens + completionTokens,
			CacheCreationInputTokens: data.Usage.CacheCreationInputTokens,
			CacheReadInputTokens:     data.Usage.CacheReadInputTokens,
		}
	}
	return &ChatResponse{
		Message:      message,
		FinishReason: data.StopReason,
		Usage:        usage,
	}, nil
}

func extractErrorMessage(text string) string {
	var data struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
	}
	if err := json.Unmarshal([]byte(text), &data); err == nil {
		trimmed := bytes.TrimSpace(data.Error)
		if len(trimmed) > 0 && trimmed[0] == '"' {
			var s string
			if json.Unmarshal(trimmed, &s) == nil {
				return s
			}
		}
		var nested struct {
			Message string `json:"message"`
		}
		if len(trimmed) > 0 && json.Unmarshal(trimmed, &nested) == nil && nested.Message != "" {
			return nested.Message
		}
		if data.Message != "" {
			return data.Message
		}
	}
	return fsutil.HeadRunes(strings.TrimSpace(text), 500)
}
