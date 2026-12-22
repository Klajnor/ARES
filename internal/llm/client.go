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
)

const (
	// DefaultTimeout — таймаут на весь запрос, включая чтение тела ответа.
	DefaultTimeout = 120 * time.Second
)

// Client — клиент OpenAI-совместимого /chat/completions.
type Client struct {
	APIKey     string
	BaseURL    string
	Model      string
	HTTPClient *http.Client
	Timeout    time.Duration
}

// NewClient создаёт клиент с таймаутом по умолчанию. HTTPClient/Timeout можно переопределить для тестов.
func NewClient(apiKey, baseURL, model string) *Client {
	return &Client{
		APIKey:     apiKey,
		BaseURL:    baseURL,
		Model:      model,
		HTTPClient: http.DefaultClient,
		Timeout:    DefaultTimeout,
	}
}

// Endpoint нормализует baseURL: без хвостового "/", с суффиксом /chat/completions.
func Endpoint(baseURL string) string {
	b := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if strings.HasSuffix(b, "/chat/completions") {
		return b
	}
	return b + "/chat/completions"
}

// ChatOptions — необязательные параметры запроса.
type ChatOptions struct {
	Tools       []ToolDefinition
	Model       string
	Temperature *float64
}

type chatRequest struct {
	Model       string           `json:"model"`
	Messages    []Message        `json:"messages"`
	Stream      bool             `json:"stream"`
	Tools       []ToolDefinition `json:"tools,omitempty"`
	ToolChoice  string           `json:"tool_choice,omitempty"`
	Temperature *float64         `json:"temperature,omitempty"`
}

// Chat отправляет сообщения в LLM и возвращает ответ (с нормализованными tool_calls).
func (c *Client) Chat(ctx context.Context, messages []Message, opts ChatOptions) (*ChatResponse, error) {
	if strings.TrimSpace(c.APIKey) == "" {
		return nil, errors.New("Не задан API-ключ: укажите DEEPSEEK_API_KEY (или ARES_API_KEY) в окружении или .env")
	}
	model := opts.Model
	if model == "" {
		model = c.Model
	}
	reqBody := chatRequest{
		Model:       model,
		Messages:    messages,
		Stream:      false,
		Temperature: opts.Temperature,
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
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("LLM: некорректный запрос к %s: %w", url, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.APIKey)

	httpClient := c.HTTPClient
	if httpClient == nil {
		httpClient = http.DefaultClient
	}

	timeoutErr := func() error {
		return fmt.Errorf("LLM: таймаут запроса (%d мс)", timeout.Milliseconds())
	}
	ctxErr := func(err error) error {
		if ctx.Err() != nil {
			return fmt.Errorf("LLM: запрос отменён: %w", ctx.Err())
		}
		return err
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		if errors.Is(reqCtx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
			return nil, timeoutErr()
		}
		return nil, ctxErr(fmt.Errorf("LLM: не удалось выполнить запрос к %s: %w", url, err))
	}
	defer resp.Body.Close()

	// Таймаут действует и на чтение тела, а не только на заголовки.
	text, err := io.ReadAll(resp.Body)
	if err != nil {
		if errors.Is(reqCtx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
			return nil, timeoutErr()
		}
		return nil, ctxErr(fmt.Errorf("LLM: не удалось прочитать тело ответа: %w", err))
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail := extractErrorMessage(string(text))
		if detail == "" {
			detail = "пустой ответ"
		}
		return nil, fmt.Errorf("LLM: HTTP %d %s: %s", resp.StatusCode, http.StatusText(resp.StatusCode), detail)
	}

	var data struct {
		Choices []struct {
			Message      json.RawMessage `json:"message"`
			FinishReason string          `json:"finish_reason"`
		} `json:"choices"`
		Usage *Usage `json:"usage"`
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
		Usage:        data.Usage,
	}, nil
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
