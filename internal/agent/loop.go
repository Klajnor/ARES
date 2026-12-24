package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"ares/internal/llm"
	"ares/internal/security"
	"ares/internal/tools"
)

// LlmLike — то, что нужно циклу от LLM-клиента (реальный llm.Client или fake в тестах).
type LlmLike interface {
	Chat(ctx context.Context, messages []llm.Message, opts llm.ChatOptions) (*llm.ChatResponse, error)
}

// streamingLLM — необязательная потоковая часть LLM-клиента.
type streamingLLM interface {
	ChatStream(ctx context.Context, messages []llm.Message, opts llm.ChatOptions, onDelta func(llm.StreamDelta)) (*llm.ChatResponse, error)
}

// StopReason — причина остановки цикла.
type StopReason string

const (
	StopFinal    StopReason = "final"
	StopMaxSteps StopReason = "max_steps"
)

// Типы событий цикла агента.
const (
	EventAssistantText  = "assistant_text"
	EventAssistantDelta = "assistant_delta"
	EventToolStart      = "tool_start"
	EventToolResult     = "tool_result"
	EventSubagentStart  = "subagent_start"
	EventSubagentEnd    = "subagent_end"
	EventDone           = "done"
	EventError          = "error"
)

// AgentEvent — событие цикла агента для CLI/TUI/web.
// Role — роль, внутри которой произошло событие (у событий субагента — роль субагента;
// subagent_start/end испускает родитель).
type AgentEvent struct {
	Type string   `json:"type"`
	Role RoleName `json:"role"`

	// assistant_text
	Text string `json:"text,omitempty"`
	// tool_start / tool_result
	CallID    string `json:"call_id,omitempty"`
	Name      string `json:"name,omitempty"`
	Arguments any    `json:"arguments,omitempty"`
	Result    string `json:"result,omitempty"`
	// subagent_start / subagent_end
	Agent           RoleName `json:"agent,omitempty"`
	Description     string   `json:"description,omitempty"`
	SessionID       string   `json:"session_id,omitempty"`
	ParentSessionID string   `json:"parent_session_id,omitempty"`
	OK              bool     `json:"ok,omitempty"`
	// done
	Steps      int        `json:"steps,omitempty"`
	StopReason StopReason `json:"stop_reason,omitempty"`
	// error / subagent_end.error
	Message string `json:"message,omitempty"`
	Error   string `json:"error,omitempty"`
}

// RunAgentOptions — параметры запуска цикла.
type RunAgentOptions struct {
	Role         RoleName
	LLM          LlmLike
	Registry     *tools.Registry
	Ctx          tools.ToolContext
	SystemPrompt string
	MaxSteps     int
	// History — прошлые сообщения сессии (без system).
	History []llm.Message
	// SessionID/Provider/Model/ReasoningEffort — метаданные для usage-записи вызовов LLM.
	SessionID       string
	Provider        string
	Model           string
	ReasoningEffort string
	OnEvent         func(AgentEvent)
	// OnMessage — хук персистентности: вызывается для каждого нового сообщения (user/assistant/tool).
	OnMessage func(llm.Message) error
	// OnUsage — хук учёта usage: вызывается после каждого успешного вызова LLM.
	OnUsage func(llm.UsageRecord)
	// Queue — необязательная очередь steering/follow-up сообщений активного хода (nil — без очереди).
	Queue *MessageQueue
}

// usageTimeLayout — фиксированная ширина для лексикографической сортировки timestamp.
const usageTimeLayout = "2006-01-02T15:04:05.000000000Z"

// RunAgentResult — результат запуска цикла.
type RunAgentResult struct {
	// Messages — сообщения, добавленные этим запуском (user, assistant, tool...).
	Messages   []llm.Message
	StopReason StopReason
	Steps      int
}

// MakeSessionTitle делает заголовок новой сессии из первого сообщения пользователя.
func MakeSessionTitle(text string, maxLength int) string {
	if maxLength <= 0 {
		maxLength = 60
	}
	line := ""
	for _, raw := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		s := strings.TrimSpace(raw)
		s = titleQuoteRe.ReplaceAllString(s, "")
		s = titleHashRe.ReplaceAllString(s, "")
		// маркеры списка снимаем только вместе с пробелом, чтобы не портить «2+2=4» и «-5 градусов»
		s = titleListRe.ReplaceAllString(s, "")
		s = strings.TrimSpace(s)
		if s != "" {
			line = s
			break
		}
	}
	if line == "" {
		return "Новая сессия"
	}
	clean := strings.TrimSpace(titleSpaceRe.ReplaceAllString(line, " "))
	runes := []rune(clean)
	if len(runes) > maxLength {
		return strings.TrimRight(string(runes[:maxLength-1]), " ") + "…"
	}
	return clean
}

var (
	titleQuoteRe = regexp.MustCompile(`^>\s*`)
	titleHashRe  = regexp.MustCompile(`^#+\s*`)
	titleListRe  = regexp.MustCompile(`^(?:[-*+]|\d+[.)])\s+`)
	titleSpaceRe = regexp.MustCompile(`\s+`)
)

func parseToolArgs(raw string) (map[string]any, error) {
	if strings.TrimSpace(raw) == "" {
		return map[string]any{}, nil
	}
	var parsed any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return nil, fmt.Errorf("некорректный JSON аргументов: %v", err)
	}
	obj, ok := parsed.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("аргументы должны быть JSON-объектом")
	}
	return obj, nil
}

func redactToolCalls(calls []llm.ToolCall) []llm.ToolCall {
	out := make([]llm.ToolCall, 0, len(calls))
	for _, call := range calls {
		typ := call.Type
		if typ == "" {
			typ = "function"
		}
		out = append(out, llm.ToolCall{
			ID:   call.ID,
			Type: typ,
			Function: llm.FunctionCall{
				Name:      call.Function.Name,
				Arguments: security.Redact(call.Function.Arguments),
			},
		})
	}
	return out
}

// injectQueued добавляет непустые сообщения очереди как user-сообщения (с маскировкой секретов).
// Возвращает true, если было добавлено хотя бы одно сообщение.
func injectQueued(texts []string, push func(llm.Message) error) (bool, error) {
	injected := false
	for _, text := range texts {
		if strings.TrimSpace(text) == "" {
			continue
		}
		if err := push(llm.Message{Role: "user", Content: security.Redact(text)}); err != nil {
			return false, err
		}
		injected = true
	}
	return injected, nil
}

// RunAgent — цикл агента: сообщения → LLM → tool_calls → выполнение тулов → повтор,
// пока LLM не вернёт ответ без tool_calls или не исчерпается MaxSteps.
func RunAgent(ctx context.Context, opts RunAgentOptions, userInput string) (*RunAgentResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	role := opts.Role
	emit := func(event AgentEvent) {
		if opts.OnEvent != nil {
			opts.OnEvent(event)
		}
	}
	added := make([]llm.Message, 0)
	messages := make([]llm.Message, 0, len(opts.History)+4)
	messages = append(messages, llm.Message{Role: "system", Content: opts.SystemPrompt})
	messages = append(messages, opts.History...)

	push := func(message llm.Message) error {
		messages = append(messages, message)
		added = append(added, message)
		if opts.OnMessage != nil {
			return opts.OnMessage(message)
		}
		return nil
	}

	// Секреты не должны попасть в историю/события даже если пришли в пользовательском вводе.
	if err := push(llm.Message{Role: "user", Content: security.Redact(userInput)}); err != nil {
		return nil, err
	}

	steps := 0
	maxSteps := opts.MaxSteps
	if maxSteps < 1 {
		maxSteps = 1
	}
	for steps < maxSteps {
		steps++
		var definitions []llm.ToolDefinition
		if opts.Registry != nil {
			definitions = opts.Registry.Definitions()
		}
		llmStart := time.Now()
		var (
			response *llm.ChatResponse
			err      error
		)
		if streamer, ok := opts.LLM.(streamingLLM); ok {
			response, err = streamer.ChatStream(ctx, messages, llm.ChatOptions{Tools: definitions}, func(delta llm.StreamDelta) {
				if delta.Text == "" {
					return
				}
				emit(AgentEvent{Type: EventAssistantDelta, Role: role, Text: security.Redact(delta.Text)})
			})
		} else {
			response, err = opts.LLM.Chat(ctx, messages, llm.ChatOptions{Tools: definitions})
		}
		durationMs := time.Since(llmStart).Milliseconds()
		if err != nil {
			emit(AgentEvent{Type: EventError, Role: role, Message: security.Redact(err.Error())})
			return nil, err
		}
		if opts.OnUsage != nil {
			rec := llm.UsageRecord{
				SessionID:       opts.SessionID,
				Role:            string(role),
				Provider:        opts.Provider,
				Model:           opts.Model,
				ReasoningEffort: opts.ReasoningEffort,
				DurationMs:      durationMs,
				Timestamp:       time.Now().UTC().Format(usageTimeLayout),
			}
			if response.Usage != nil {
				rec.PromptTokens = response.Usage.PromptTokens
				rec.CompletionTokens = response.Usage.CompletionTokens
				rec.ReasoningTokens = response.Usage.ReasoningTokens
				rec.TotalTokens = response.Usage.TotalTokens
				rec.CacheCreationInputTokens = response.Usage.CacheCreationInputTokens
				rec.CacheReadInputTokens = response.Usage.CacheReadInputTokens
			}
			opts.OnUsage(rec)
		}
		assistant := response.Message
		text := assistant.Content
		toolCalls := assistant.ToolCalls

		// В события и историю секреты не попадают: маскируем текст, аргументы и результаты.
		// RawContent (thinking-блоки Anthropic с signature) сохраняем как есть для истории.
		assistantMessage := llm.Message{Role: "assistant", Content: security.Redact(text), RawContent: assistant.RawContent}
		if len(toolCalls) > 0 {
			assistantMessage.ToolCalls = redactToolCalls(toolCalls)
		}
		if err := push(assistantMessage); err != nil {
			return nil, err
		}

		if strings.TrimSpace(text) != "" {
			emit(AgentEvent{Type: EventAssistantText, Role: role, Text: security.Redact(text)})
		}

		for _, call := range toolCalls {
			name := call.Function.Name
			rawArgs := call.Function.Arguments
			parsed, parseErr := parseToolArgs(rawArgs)
			var eventArgs any
			if parseErr == nil {
				eventArgs = security.RedactAny(parsed)
			} else {
				eventArgs = security.Redact(rawArgs)
			}
			emit(AgentEvent{
				Type:      EventToolStart,
				Role:      role,
				CallID:    call.ID,
				Name:      name,
				Arguments: eventArgs,
			})
			var result string
			if parseErr != nil {
				result = "Error: " + security.Redact(parseErr.Error())
			} else {
				var execResult string
				if opts.Registry != nil {
					execResult = opts.Registry.Execute(ctx, name, parsed, opts.Ctx)
				} else {
					execResult = fmt.Sprintf("Error: неизвестный инструмент %q", name)
				}
				result = security.Redact(execResult)
			}
			emit(AgentEvent{
				Type:   EventToolResult,
				Role:   role,
				CallID: call.ID,
				Name:   name,
				Result: result,
			})
			if err := push(llm.Message{Role: "tool", ToolCallID: call.ID, Content: result}); err != nil {
				return nil, err
			}
		}

		// Steering вставляется после текущего ответа/инструментов, даже если tool_calls не было:
		// агент не должен завершать ход, пока пришло steering.
		injected, err := injectQueued(opts.Queue.takeSteering(), push)
		if err != nil {
			return nil, err
		}
		if injected || len(toolCalls) > 0 {
			continue
		}
		// Follow-up — только когда агент уже готов завершить ход и steering пуст.
		injected, err = injectQueued(opts.Queue.takeFollowUp(), push)
		if err != nil {
			return nil, err
		}
		if injected {
			continue
		}
		emit(AgentEvent{Type: EventDone, Role: role, Steps: steps, StopReason: StopFinal})
		return &RunAgentResult{Messages: added, StopReason: StopFinal, Steps: steps}, nil
	}

	emit(AgentEvent{Type: EventDone, Role: role, Steps: steps, StopReason: StopMaxSteps})
	return &RunAgentResult{Messages: added, StopReason: StopMaxSteps, Steps: steps}, nil
}
