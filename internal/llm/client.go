package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"ares/internal/buildinfo"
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
	ReasoningEffort string // "" | minimal | low | medium | high | xhigh | max
	HTTPClient      *http.Client
	Timeout         time.Duration
	UserAgent       string // переопределение User-Agent (тесты); пусто = defaultUserAgent()
}

// defaultUserAgent — "ares/<версия>" из buildinfo.Version (без ведущей v; пусто → "ares/dev").
func defaultUserAgent() string {
	ver := strings.TrimSpace(buildinfo.Version)
	ver = strings.TrimLeft(ver, "vV")
	if ver == "" {
		ver = "dev"
	}
	return "ares/" + ver
}

func (c *Client) userAgent() string {
	if ua := strings.TrimSpace(c.UserAgent); ua != "" {
		return ua
	}
	return defaultUserAgent()
}

type sessionIDKey struct{}

// WithSessionID attaches a stable conversation id; requests then carry x-opencode-session (OpenCode Go requirement).
func WithSessionID(ctx context.Context, sessionID string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return ctx
	}
	return context.WithValue(ctx, sessionIDKey{}, sid)
}

// SessionIDFromContext возвращает id разговора, привязанный через WithSessionID (или "").
func SessionIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	sid, _ := ctx.Value(sessionIDKey{}).(string)
	return sid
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

// doPost открывает запрос с таймаутом на весь запрос (включая чтение тела).
// Вызывающий обязан вызвать cancel и закрыть resp.Body.
func (c *Client) doPost(ctx context.Context, url string, headers map[string]string, payload []byte) (*http.Response, context.Context, context.CancelFunc, error) {
	timeout := c.timeout()
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		cancel()
		// В ошибках URL и текст ошибки не должны раскрывать userinfo (токены/пароли).
		return nil, nil, nil, fmt.Errorf("LLM: некорректный запрос к %s: %s", security.MaskURL(url), security.MaskURLs(err.Error()))
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	// User-Agent всегда наш (не Go-http-client и не из headers провайдера).
	req.Header.Set("User-Agent", c.userAgent())
	if sid := SessionIDFromContext(ctx); sid != "" && req.Header.Get("x-opencode-session") == "" {
		req.Header.Set("x-opencode-session", sid)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		cancel()
		return nil, nil, nil, c.requestError(ctx, reqCtx, url, err, timeout, false)
	}
	return resp, reqCtx, cancel, nil
}

// requestError переводит сетевую ошибку/ошибку чтения тела в понятный текст по-русски.
func (c *Client) requestError(ctx, reqCtx context.Context, url string, err error, timeout time.Duration, reading bool) error {
	if errors.Is(reqCtx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("LLM: таймаут запроса (%d мс)", timeout.Milliseconds())
	}
	if ctx.Err() != nil {
		return fmt.Errorf("LLM: запрос отменён: %w", ctx.Err())
	}
	if reading {
		return fmt.Errorf("LLM: не удалось прочитать тело ответа: %s", security.MaskURLs(err.Error()))
	}
	return fmt.Errorf("LLM: не удалось выполнить запрос к %s: %s", security.MaskURL(url), security.MaskURLs(err.Error()))
}

// postJSON отправляет JSON-запрос с таймаутом на весь запрос (включая чтение тела).
// Возвращает HTTP-статус, текст статуса и тело; сетевые ошибки/таймаут — понятные ошибки по-русски.
func (c *Client) postJSON(ctx context.Context, url string, headers map[string]string, payload []byte) (int, []byte, error) {
	resp, reqCtx, cancel, err := c.doPost(ctx, url, headers, payload)
	if err != nil {
		return 0, nil, err
	}
	defer cancel()
	defer resp.Body.Close()

	// Таймаут действует и на чтение тела, а не только на заголовки.
	text, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, c.requestError(ctx, reqCtx, url, err, c.timeout(), true)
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

// StreamDelta — дельта потокового ответа LLM (сейчас используется только Type "text_delta").
type StreamDelta struct {
	Type string
	Text string
}

// StreamLike — необязательное расширение LLM-клиента: потоковая передача дельт.
type StreamLike interface {
	ChatStream(ctx context.Context, messages []Message, opts ChatOptions, onDelta func(StreamDelta)) (*ChatResponse, error)
}

// ChatStream — как Chat, но текст ответа передаётся дельтами через onDelta по мере поступления.
// Если провайдер проигнорировал stream и вернул обычный JSON, ответ разбирается как в Chat.
func (c *Client) ChatStream(ctx context.Context, messages []Message, opts ChatOptions, onDelta func(StreamDelta)) (*ChatResponse, error) {
	if c.provider() == "anthropic" {
		return c.chatAnthropicStream(ctx, messages, opts, onDelta)
	}
	return c.chatOpenAIStream(ctx, messages, opts, onDelta)
}

const maxStreamLineBytes = 8 << 20

// readStreamLine читает строку потокового ответа с ограничением длины.
func readStreamLine(r *bufio.Reader, max int) (string, error) {
	var buf []byte
	for {
		frag, err := r.ReadSlice('\n')
		if len(buf)+len(frag) > max {
			return "", fmt.Errorf("LLM: строка ответа превышает %d байт", max)
		}
		buf = append(buf, frag...)
		if err == bufio.ErrBufferFull {
			continue
		}
		if err != nil {
			if err == io.EOF && len(buf) > 0 {
				return string(buf), nil
			}
			return "", err
		}
		return string(buf), nil
	}
}

// scanStream читает SSE-ответ построчно (данные — после "data:", [DONE] завершает поток).
// Если тело оказалось обычным JSON (провайдер проигнорировал stream), возвращает его без вызова onData.
// onData возвращает stop=true для немедленного завершения (например, Anthropic message_stop).
func (c *Client) scanStream(ctx, reqCtx context.Context, url string, body io.Reader, onData func(data string) (bool, error)) ([]byte, error) {
	r := bufio.NewReader(body)
	var first string
	for first == "" {
		line, err := readStreamLine(r, maxStreamLineBytes)
		if err != nil {
			if err == io.EOF {
				return nil, nil
			}
			return nil, c.requestError(ctx, reqCtx, url, err, c.timeout(), true)
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, ":") {
			continue
		}
		first = line
	}
	if strings.HasPrefix(strings.TrimSpace(first), "{") {
		rest, err := io.ReadAll(r)
		if err != nil {
			return nil, c.requestError(ctx, reqCtx, url, err, c.timeout(), true)
		}
		return append([]byte(first), rest...), nil
	}
	for line := first; ; {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "data:") {
			data := strings.TrimSpace(strings.TrimPrefix(trimmed, "data:"))
			if data == "[DONE]" {
				return nil, nil
			}
			if data != "" {
				stop, err := onData(data)
				if err != nil || stop {
					return nil, err
				}
			}
		}
		next, err := readStreamLine(r, maxStreamLineBytes)
		if err != nil {
			if err == io.EOF {
				return nil, nil
			}
			return nil, c.requestError(ctx, reqCtx, url, err, c.timeout(), true)
		}
		line = next
	}
}

// ---------- OpenAI-совместимый API ----------

// openAIMessage — сообщение для OpenAI-совместимого запроса: без внутренних полей
// (RawContent с Anthropic thinking-блоками, CreatedAt) — их нельзя отправлять в OpenAI API.
type openAIMessage struct {
	Role       string     `json:"role"`
	Content    any        `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	Name       string     `json:"name,omitempty"`
}

func toOpenAIMessages(messages []Message) []openAIMessage {
	out := make([]openAIMessage, 0, len(messages))
	for _, msg := range messages {
		var content any = msg.Content
		if len(msg.Images) > 0 {
			parts := make([]any, 0, len(msg.Images)+1)
			if msg.Content != "" {
				parts = append(parts, map[string]any{"type": "text", "text": msg.Content})
			}
			for _, img := range msg.Images {
				parts = append(parts, map[string]any{
					"type":      "image_url",
					"image_url": map[string]any{"url": "data:" + img.MediaType + ";base64," + img.Data},
				})
			}
			content = parts
		}
		out = append(out, openAIMessage{
			Role:       msg.Role,
			Content:    content,
			ToolCalls:  msg.ToolCalls,
			ToolCallID: msg.ToolCallID,
			Name:       msg.Name,
		})
	}
	return out
}

type openAIStreamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type openAIRequest struct {
	Model           string               `json:"model"`
	Messages        []openAIMessage      `json:"messages"`
	Stream          bool                 `json:"stream"`
	StreamOptions   *openAIStreamOptions `json:"stream_options,omitempty"`
	Tools           []ToolDefinition     `json:"tools,omitempty"`
	ToolChoice      string               `json:"tool_choice,omitempty"`
	Temperature     *float64             `json:"temperature,omitempty"`
	ReasoningEffort string               `json:"reasoning_effort,omitempty"`
}

func (c *Client) openAIRequestBody(messages []Message, opts ChatOptions, stream bool) ([]byte, error) {
	model := opts.Model
	if model == "" {
		model = c.Model
	}
	reqBody := openAIRequest{
		Model:           model,
		Messages:        toOpenAIMessages(messages),
		Stream:          stream,
		Temperature:     opts.Temperature,
		ReasoningEffort: strings.TrimSpace(c.ReasoningEffort),
	}
	if stream {
		reqBody.StreamOptions = &openAIStreamOptions{IncludeUsage: true}
	}
	if len(opts.Tools) > 0 {
		reqBody.Tools = opts.Tools
		reqBody.ToolChoice = "auto"
	}
	payload, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("LLM: не удалось собрать запрос: %w", err)
	}
	return payload, nil
}

func (c *Client) openAIHeaders() map[string]string {
	headers := map[string]string{"Content-Type": "application/json"}
	if strings.TrimSpace(c.APIKey) != "" {
		headers["Authorization"] = "Bearer " + c.APIKey
	}
	return headers
}

func (c *Client) chatOpenAI(ctx context.Context, messages []Message, opts ChatOptions) (*ChatResponse, error) {
	payload, err := c.openAIRequestBody(messages, opts, false)
	if err != nil {
		return nil, err
	}
	status, text, err := c.postJSON(ctx, Endpoint(c.BaseURL), c.openAIHeaders(), payload)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, apiError("openai", status, text)
	}
	return parseOpenAIResponse(text)
}

func parseOpenAIResponse(text []byte) (*ChatResponse, error) {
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

type openAIStreamToolCall struct {
	id        string
	typ       string
	name      strings.Builder
	arguments strings.Builder
}

func (c *Client) chatOpenAIStream(ctx context.Context, messages []Message, opts ChatOptions, onDelta func(StreamDelta)) (*ChatResponse, error) {
	payload, err := c.openAIRequestBody(messages, opts, true)
	if err != nil {
		return nil, err
	}
	url := Endpoint(c.BaseURL)
	resp, reqCtx, cancel, err := c.doPost(ctx, url, c.openAIHeaders(), payload)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		text, readErr := io.ReadAll(resp.Body)
		if readErr != nil {
			return nil, c.requestError(ctx, reqCtx, url, readErr, c.timeout(), true)
		}
		return nil, apiError("openai", resp.StatusCode, text)
	}

	var (
		full         strings.Builder
		toolCalls    = map[int]*openAIStreamToolCall{}
		finishReason string
		usage        *Usage
		chunks       int
	)
	plain, err := c.scanStream(ctx, reqCtx, url, resp.Body, func(data string) (bool, error) {
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content   string `json:"content"`
					ToolCalls []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Type     string `json:"type"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
				FinishReason string `json:"finish_reason"`
			} `json:"choices"`
			Usage json.RawMessage `json:"usage"`
			Error json.RawMessage `json:"error"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return false, fmt.Errorf("LLM: некорректный SSE-чанк: %s", fsutil.HeadRunes(data, 200))
		}
		chunks++
		// Некоторые OpenAI-совместимые шлюзы присылают ошибку чанком при HTTP 200.
		if trimmed := bytes.TrimSpace(chunk.Error); len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
			detail := security.MaskURLs(security.Redact(extractErrorMessage(data)))
			if detail == "" {
				detail = "пустой ответ"
			}
			return false, fmt.Errorf("LLM: ошибка потока: %s", detail)
		}
		if len(chunk.Choices) > 0 {
			choice := chunk.Choices[0]
			if choice.Delta.Content != "" {
				full.WriteString(choice.Delta.Content)
				if onDelta != nil {
					onDelta(StreamDelta{Type: "text_delta", Text: choice.Delta.Content})
				}
			}
			for _, tc := range choice.Delta.ToolCalls {
				entry := toolCalls[tc.Index]
				if entry == nil {
					entry = &openAIStreamToolCall{}
					toolCalls[tc.Index] = entry
				}
				if tc.ID != "" {
					entry.id = tc.ID
				}
				if tc.Type != "" {
					entry.typ = tc.Type
				}
				entry.name.WriteString(tc.Function.Name)
				entry.arguments.WriteString(tc.Function.Arguments)
			}
			if choice.FinishReason != "" {
				finishReason = choice.FinishReason
			}
		}
		// usage может прийти в финальном чанке с пустым choices.
		if u := parseOpenAIUsage(chunk.Usage); u != nil {
			usage = u
		}
		return false, nil
	})
	if err != nil {
		return nil, err
	}
	if plain != nil {
		return parseOpenAIResponse(plain)
	}
	if chunks == 0 {
		return nil, errors.New("LLM: пустой поток ответа")
	}

	var calls []ToolCall
	if len(toolCalls) > 0 {
		indices := make([]int, 0, len(toolCalls))
		for idx := range toolCalls {
			indices = append(indices, idx)
		}
		sort.Ints(indices)
		for _, idx := range indices {
			entry := toolCalls[idx]
			calls = append(calls, ToolCall{
				ID:       entry.id,
				Type:     entry.typ,
				Function: FunctionCall{Name: entry.name.String(), Arguments: entry.arguments.String()},
			})
		}
	}
	calls = normalizeToolCalls(calls)
	message := Message{Role: "assistant", Content: full.String()}
	if len(calls) > 0 {
		message.ToolCalls = calls
	}
	return &ChatResponse{Message: message, FinishReason: finishReason, Usage: usage}, nil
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
		Cost      json.RawMessage `json:"cost"`
		TotalCost json.RawMessage `json:"total_cost"`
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
	// Цена: OpenRouter-совместимые шлюзы отдают usage.cost, некоторые — usage.total_cost.
	if cost := parseUsageFloat(u.Cost); cost > 0 {
		usage.CostUSD = cost
	} else {
		usage.CostUSD = parseUsageFloat(u.TotalCost)
	}
	return usage
}

// parseUsageFloat — число из JSON (нечисловое/отсутствующее → 0).
func parseUsageFloat(raw json.RawMessage) float64 {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return 0
	}
	var v float64
	if err := json.Unmarshal(trimmed, &v); err != nil || v < 0 {
		return 0
	}
	return v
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
	case "minimal":
		return 1024 // Anthropic Messages API требует budget_tokens >= 1024
	case "low":
		return 1024
	case "medium":
		return 4096
	case "high":
		return 8192
	case "xhigh":
		return 16384
	case "max":
		return 32768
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
			if len(msg.Images) > 0 {
				blocks := make([]any, 0, len(msg.Images)+1)
				for _, img := range msg.Images {
					blocks = append(blocks, map[string]any{
						"type": "image",
						"source": map[string]any{
							"type":       "base64",
							"media_type": img.MediaType,
							"data":       img.Data,
						},
					})
				}
				if msg.Content != "" {
					blocks = append(blocks, map[string]any{"type": "text", "text": msg.Content})
				}
				out = append(out, map[string]any{"role": "user", "content": blocks})
				continue
			}
			out = append(out, map[string]any{"role": "user", "content": msg.Content})
		}
	}
	return out, strings.Join(systemParts, "\n\n")
}

type anthropicUsage struct {
	InputTokens              int `json:"input_tokens"`
	OutputTokens             int `json:"output_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
}

func (u *anthropicUsage) toUsage() *Usage {
	if u == nil {
		return nil
	}
	promptTokens := u.InputTokens + u.CacheCreationInputTokens + u.CacheReadInputTokens
	completionTokens := u.OutputTokens
	return &Usage{
		PromptTokens:             promptTokens,
		CompletionTokens:         completionTokens,
		TotalTokens:              promptTokens + completionTokens,
		CacheCreationInputTokens: u.CacheCreationInputTokens,
		CacheReadInputTokens:     u.CacheReadInputTokens,
	}
}

// anthropicToolArguments готовит Arguments вызова из input Anthropic: пустой/null → "{}",
// валидный JSON → компактный, невалидный (обрезанный по max_tokens partial_json) → как есть,
// чтобы parseToolArgs его отверг и тул не исполнился.
func anthropicToolArguments(input json.RawMessage) string {
	trimmed := bytes.TrimSpace(input)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "{}"
	}
	if !json.Valid(trimmed) {
		return string(trimmed)
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, trimmed); err != nil {
		return string(trimmed)
	}
	return buf.String()
}

func anthropicToolCall(id, name string, input json.RawMessage, usedIDs map[string]bool) ToolCall {
	id = strings.TrimSpace(id)
	if id == "" || usedIDs[id] {
		for {
			id = "toolu_" + fsutil.RandomHex(12)
			if !usedIDs[id] {
				break
			}
		}
	}
	usedIDs[id] = true
	return ToolCall{
		ID:   id,
		Type: "function",
		Function: FunctionCall{
			Name:      name,
			Arguments: anthropicToolArguments(input),
		},
	}
}

func setRawThinking(message *Message, thinkingRaw []json.RawMessage) {
	if len(thinkingRaw) == 0 {
		return
	}
	// Сырые thinking/redacted_thinking блоки (с signature) возвращаем в историю как есть.
	if rawJoined, err := json.Marshal(thinkingRaw); err == nil {
		message.RawContent = rawJoined
	}
}

func (c *Client) anthropicPayload(messages []Message, opts ChatOptions, stream bool) ([]byte, error) {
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
	if stream {
		body["stream"] = true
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
	return payload, nil
}

func (c *Client) anthropicHeaders() map[string]string {
	headers := map[string]string{
		"Content-Type":      "application/json",
		"anthropic-version": AnthropicVersion,
	}
	if strings.TrimSpace(c.APIKey) != "" {
		headers["x-api-key"] = c.APIKey
	}
	return headers
}

func (c *Client) chatAnthropic(ctx context.Context, messages []Message, opts ChatOptions) (*ChatResponse, error) {
	payload, err := c.anthropicPayload(messages, opts, false)
	if err != nil {
		return nil, err
	}
	status, text, err := c.postJSON(ctx, AnthropicEndpoint(c.BaseURL), c.anthropicHeaders(), payload)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, apiError("anthropic", status, text)
	}
	return parseAnthropicResponse(text)
}

func parseAnthropicResponse(text []byte) (*ChatResponse, error) {
	var data struct {
		Content    []json.RawMessage `json:"content"`
		StopReason string            `json:"stop_reason"`
		Usage      *anthropicUsage   `json:"usage"`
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
			toolCalls = append(toolCalls, anthropicToolCall(block.ID, block.Name, block.Input, usedIDs))
		case "thinking", "redacted_thinking":
			thinkingRaw = append(thinkingRaw, append(json.RawMessage(nil), rawBlock...))
		}
	}

	message := Message{Role: "assistant", Content: textBuilder.String()}
	if len(toolCalls) > 0 {
		message.ToolCalls = toolCalls
	}
	setRawThinking(&message, thinkingRaw)
	return &ChatResponse{
		Message:      message,
		FinishReason: data.StopReason,
		Usage:        data.Usage.toUsage(),
	}, nil
}

type anthropicStreamBlock struct {
	typ       string
	text      strings.Builder
	id        string
	name      string
	input     json.RawMessage
	partial   strings.Builder
	thinking  strings.Builder
	signature strings.Builder
	data      string
}

func (c *Client) chatAnthropicStream(ctx context.Context, messages []Message, opts ChatOptions, onDelta func(StreamDelta)) (*ChatResponse, error) {
	payload, err := c.anthropicPayload(messages, opts, true)
	if err != nil {
		return nil, err
	}
	url := AnthropicEndpoint(c.BaseURL)
	resp, reqCtx, cancel, err := c.doPost(ctx, url, c.anthropicHeaders(), payload)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		text, readErr := io.ReadAll(resp.Body)
		if readErr != nil {
			return nil, c.requestError(ctx, reqCtx, url, readErr, c.timeout(), true)
		}
		return nil, apiError("anthropic", resp.StatusCode, text)
	}

	var (
		blocks     = map[int]*anthropicStreamBlock{}
		usage      anthropicUsage
		hasUsage   bool
		stopReason string
		events     int
	)
	plain, err := c.scanStream(ctx, reqCtx, url, resp.Body, func(data string) (bool, error) {
		var event struct {
			Type    string `json:"type"`
			Index   int    `json:"index"`
			Message struct {
				Usage *anthropicUsage `json:"usage"`
			} `json:"message"`
			ContentBlock json.RawMessage `json:"content_block"`
			Delta        struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				PartialJSON string `json:"partial_json"`
				Thinking    string `json:"thinking"`
				Signature   string `json:"signature"`
				StopReason  string `json:"stop_reason"`
			} `json:"delta"`
			Usage *anthropicUsage `json:"usage"`
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(data), &event); err != nil {
			return false, fmt.Errorf("LLM: некорректный SSE-чанк: %s", fsutil.HeadRunes(data, 200))
		}
		events++
		switch event.Type {
		case "message_start":
			if event.Message.Usage != nil {
				usage = *event.Message.Usage
				hasUsage = true
			}
		case "content_block_start":
			var cb struct {
				Type      string          `json:"type"`
				Text      string          `json:"text"`
				ID        string          `json:"id"`
				Name      string          `json:"name"`
				Input     json.RawMessage `json:"input"`
				Thinking  string          `json:"thinking"`
				Signature string          `json:"signature"`
				Data      string          `json:"data"`
			}
			_ = json.Unmarshal(event.ContentBlock, &cb)
			block := &anthropicStreamBlock{typ: cb.Type, id: cb.ID, name: cb.Name, input: cb.Input, data: cb.Data}
			block.text.WriteString(cb.Text)
			block.thinking.WriteString(cb.Thinking)
			block.signature.WriteString(cb.Signature)
			blocks[event.Index] = block
			if cb.Type == "text" && cb.Text != "" && onDelta != nil {
				onDelta(StreamDelta{Type: "text_delta", Text: cb.Text})
			}
		case "content_block_delta":
			delta := event.Delta
			block := blocks[event.Index]
			if block == nil {
				block = &anthropicStreamBlock{}
				blocks[event.Index] = block
			}
			if block.typ == "" {
				switch delta.Type {
				case "text_delta":
					block.typ = "text"
				case "input_json_delta":
					block.typ = "tool_use"
				case "thinking_delta", "signature_delta":
					block.typ = "thinking"
				}
			}
			switch delta.Type {
			case "text_delta":
				block.text.WriteString(delta.Text)
				if delta.Text != "" && onDelta != nil {
					onDelta(StreamDelta{Type: "text_delta", Text: delta.Text})
				}
			case "input_json_delta":
				block.partial.WriteString(delta.PartialJSON)
			case "thinking_delta":
				block.thinking.WriteString(delta.Thinking)
			case "signature_delta":
				block.signature.WriteString(delta.Signature)
			}
		case "content_block_stop":
			// блок уже накоплен
		case "message_delta":
			if event.Delta.StopReason != "" {
				stopReason = event.Delta.StopReason
			}
			if event.Usage != nil {
				if event.Usage.OutputTokens > 0 {
					usage.OutputTokens = event.Usage.OutputTokens
				}
				if event.Usage.InputTokens > 0 {
					usage.InputTokens = event.Usage.InputTokens
				}
				if event.Usage.CacheCreationInputTokens > 0 {
					usage.CacheCreationInputTokens = event.Usage.CacheCreationInputTokens
				}
				if event.Usage.CacheReadInputTokens > 0 {
					usage.CacheReadInputTokens = event.Usage.CacheReadInputTokens
				}
				hasUsage = true
			}
		case "message_stop":
			return true, nil
		case "error":
			msg := event.Error.Message
			if msg == "" {
				msg = extractErrorMessage(data)
			}
			return false, fmt.Errorf("LLM: ошибка потока Anthropic: %s", security.Redact(msg))
		}
		return false, nil
	})
	if err != nil {
		return nil, err
	}
	if plain != nil {
		return parseAnthropicResponse(plain)
	}
	if events == 0 {
		return nil, errors.New("LLM: пустой поток ответа")
	}

	indices := make([]int, 0, len(blocks))
	for idx := range blocks {
		indices = append(indices, idx)
	}
	sort.Ints(indices)
	var (
		textBuilder strings.Builder
		toolCalls   []ToolCall
		thinkingRaw []json.RawMessage
		usedIDs     = map[string]bool{}
	)
	for _, idx := range indices {
		block := blocks[idx]
		switch block.typ {
		case "text":
			textBuilder.WriteString(block.text.String())
		case "tool_use":
			input := json.RawMessage(block.partial.String())
			if len(bytes.TrimSpace(input)) == 0 || bytes.Equal(bytes.TrimSpace(input), []byte("null")) {
				input = block.input
			}
			toolCalls = append(toolCalls, anthropicToolCall(block.id, block.name, input, usedIDs))
		case "thinking":
			if raw, err := json.Marshal(struct {
				Type      string `json:"type"`
				Thinking  string `json:"thinking"`
				Signature string `json:"signature"`
			}{Type: "thinking", Thinking: block.thinking.String(), Signature: block.signature.String()}); err == nil {
				thinkingRaw = append(thinkingRaw, raw)
			}
		case "redacted_thinking":
			if raw, err := json.Marshal(struct {
				Type string `json:"type"`
				Data string `json:"data"`
			}{Type: "redacted_thinking", Data: block.data}); err == nil {
				thinkingRaw = append(thinkingRaw, raw)
			}
		}
	}
	message := Message{Role: "assistant", Content: textBuilder.String()}
	if len(toolCalls) > 0 {
		message.ToolCalls = toolCalls
	}
	setRawThinking(&message, thinkingRaw)
	var finalUsage *Usage
	if hasUsage {
		finalUsage = usage.toUsage()
	}
	return &ChatResponse{
		Message:      message,
		FinishReason: stopReason,
		Usage:        finalUsage,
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
