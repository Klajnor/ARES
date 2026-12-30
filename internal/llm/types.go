// Package llm — клиент OpenAI-совместимого API (/chat/completions): сообщения, инструменты, tool_calls.
package llm

import (
	"bytes"
	"encoding/json"
	"strings"
)

// ToolFunctionDef — описание функции инструмента в запросе.
type ToolFunctionDef struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

// ToolDefinition — инструмент для LLM (type: "function").
type ToolDefinition struct {
	Type     string          `json:"type"`
	Function ToolFunctionDef `json:"function"`
}

// FunctionCall — вызов функции: имя и JSON-строка аргументов.
type FunctionCall struct {
	Name      string
	Arguments string
}

// UnmarshalJSON принимает arguments как строку или как готовый JSON-объект.
func (f *FunctionCall) UnmarshalJSON(data []byte) error {
	var raw struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	f.Name = raw.Name
	args := bytes.TrimSpace(raw.Arguments)
	switch {
	case len(args) == 0 || bytes.Equal(args, []byte("null")):
		f.Arguments = ""
	case args[0] == '"':
		var s string
		if err := json.Unmarshal(args, &s); err != nil {
			return err
		}
		f.Arguments = s
	default:
		var buf bytes.Buffer
		if err := json.Compact(&buf, args); err != nil {
			return err
		}
		f.Arguments = buf.String()
	}
	return nil
}

// MarshalJSON обратно сериализует function c arguments-строкой.
func (f FunctionCall) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	}{Name: f.Name, Arguments: f.Arguments})
}

// ToolCall — вызов инструмента моделью.
type ToolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"`
	Function FunctionCall `json:"function"`
}

// ContentPart — часть составного content (текст; прочие типы игнорируются).
type ContentPart struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
}

// Message — сообщение чата. Content хранится строкой; при разборе принимается и массив частей.
// RawContent — сырые content-блоки провайдера, которые нужно вернуть в историю как есть
// (Anthropic extended thinking: блоки thinking/redacted_thinking с signature).
type Message struct {
	Role       string          `json:"role"`
	Content    string          `json:"content"`
	ToolCalls  []ToolCall      `json:"tool_calls,omitempty"`
	ToolCallID string          `json:"tool_call_id,omitempty"`
	Name       string          `json:"name,omitempty"`
	CreatedAt  string          `json:"created_at,omitempty"`
	Images     []Image         `json:"images,omitempty"`
	RawContent json.RawMessage `json:"raw_content,omitempty"`
	// ReasoningContent — сырой reasoning-текст assistant-сообщения (DeepSeek thinking mode и
	// другие OpenAI-совместимые API): сохраняется в истории (session JSONL) и эхом возвращается
	// в запрос (Client.EchoReasoningContent). Пользователю как content не показывается.
	ReasoningContent string `json:"reasoning_content,omitempty"`
}

// UnmarshalJSON принимает content строкой или массивом частей (текст частей склеивается).
func (m *Message) UnmarshalJSON(data []byte) error {
	var raw struct {
		Role             string          `json:"role"`
		Content          json.RawMessage `json:"content"`
		ToolCalls        []ToolCall      `json:"tool_calls"`
		ToolCallID       string          `json:"tool_call_id"`
		Name             string          `json:"name"`
		CreatedAt        string          `json:"created_at"`
		Images           []Image         `json:"images"`
		RawContent       json.RawMessage `json:"raw_content"`
		ReasoningContent string          `json:"reasoning_content"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	m.Role = raw.Role
	m.ToolCalls = raw.ToolCalls
	m.ToolCallID = raw.ToolCallID
	m.Name = raw.Name
	m.CreatedAt = raw.CreatedAt
	m.Images = raw.Images
	m.RawContent = raw.RawContent
	m.ReasoningContent = raw.ReasoningContent
	m.Content = ContentToText(raw.Content)
	return nil
}

// ContentToText приводит content (строка, массив частей, null) к строке.
func ContentToText(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err == nil {
			return s
		}
		return ""
	}
	if trimmed[0] == '[' {
		var parts []ContentPart
		if err := json.Unmarshal(trimmed, &parts); err == nil {
			var b strings.Builder
			for _, part := range parts {
				if part.Type == "text" {
					b.WriteString(part.Text)
				}
			}
			return b.String()
		}
	}
	return string(trimmed)
}

// CostRates — стоимость модели в USD за 1 млн токенов (для локального расчёта Usage.CostUSD).
type CostRates struct {
	Input      float64
	Output     float64
	CacheRead  float64
	CacheWrite float64
}

// Usage — статистика токенов (необязательна).
type Usage struct {
	PromptTokens             int `json:"prompt_tokens,omitempty"`
	CompletionTokens         int `json:"completion_tokens,omitempty"`
	TotalTokens              int `json:"total_tokens,omitempty"`
	ReasoningTokens          int `json:"reasoning_tokens,omitempty"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens,omitempty"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens,omitempty"`
	// CostUSD — цена запроса в долларах, если провайдер её вернул (0 — нет данных).
	CostUSD float64 `json:"cost_usd,omitempty"`
}

// ChatResponse — ответ LLM: сообщение ассистента, причина завершения, usage.
type ChatResponse struct {
	Message      Message
	FinishReason string
	Usage        *Usage
}

// UsageRecord — запись usage одного вызова LLM (пишется в <session>.usage.jsonl).
type UsageRecord struct {
	SessionID                string  `json:"session_id"`
	Role                     string  `json:"role"`
	Provider                 string  `json:"provider"`
	Model                    string  `json:"model"`
	ReasoningEffort          string  `json:"reasoning_effort"`
	PromptTokens             int     `json:"prompt_tokens"`
	CompletionTokens         int     `json:"completion_tokens"`
	ReasoningTokens          int     `json:"reasoning_tokens"`
	TotalTokens              int     `json:"total_tokens"`
	CacheCreationInputTokens int     `json:"cache_creation_input_tokens,omitempty"`
	CacheReadInputTokens     int     `json:"cache_read_input_tokens,omitempty"`
	CostUSD                  float64 `json:"cost_usd,omitempty"`
	DurationMs               int64   `json:"duration_ms"`
	Timestamp                string  `json:"timestamp"`
	// Kind — тип записи: пусто/LLM-вызов, "tool" — вызов инструмента (тогда Tool — имя).
	Kind string `json:"kind,omitempty"`
	Tool string `json:"tool,omitempty"`
}
