package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"ares/internal/llm"
	"ares/internal/tools"
)

// llmStubFunc — минимальный LlmLike для сценарных тестов цикла.
type llmStubFunc func(ctx context.Context, messages []llm.Message) (*llm.ChatResponse, error)

func (f llmStubFunc) Chat(ctx context.Context, messages []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	return f(ctx, messages)
}

func TestRunAgentUnlimitedStepsByDefault(t *testing.T) {
	t.Parallel()
	reg := tools.NewRegistry()
	if err := reg.Register(tools.Tool{
		Name:       "ping",
		Parameters: []byte(`{"type":"object","properties":{}}`),
		Execute: func(context.Context, map[string]any, tools.ToolContext) (string, error) {
			return "pong", nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	const toolSteps = 30
	calls := 0
	stub := llmStubFunc(func(_ context.Context, _ []llm.Message) (*llm.ChatResponse, error) {
		calls++
		if calls <= toolSteps {
			return &llm.ChatResponse{Message: llm.Message{
				Role: "assistant",
				ToolCalls: []llm.ToolCall{{
					ID:       fmt.Sprintf("call_%d", calls),
					Type:     "function",
					Function: llm.FunctionCall{Name: "ping", Arguments: "{}"},
				}},
			}}, nil
		}
		return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: "done"}}, nil
	})
	res, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          stub,
		Registry:     reg,
		SystemPrompt: "sys",
		MaxSteps:     0, // 0 = без ограничения
	}, "go")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if res.StopReason != StopFinal {
		t.Errorf("StopReason = %q, want %q", res.StopReason, StopFinal)
	}
	if res.Steps != toolSteps+1 || calls != toolSteps+1 {
		t.Errorf("steps = %d, LLM calls = %d, want %d", res.Steps, calls, toolSteps+1)
	}
	toolMsgs := 0
	for _, msg := range res.Messages {
		if msg.Role == "tool" && msg.Content == "pong" {
			toolMsgs++
		}
	}
	if toolMsgs != toolSteps {
		t.Errorf("tool-сообщений = %d, want %d", toolMsgs, toolSteps)
	}
}

func TestRunAgentMaxStepsStillStops(t *testing.T) {
	t.Parallel()
	reg := tools.NewRegistry()
	if err := reg.Register(tools.Tool{
		Name:       "ping",
		Parameters: []byte(`{"type":"object","properties":{}}`),
		Execute: func(context.Context, map[string]any, tools.ToolContext) (string, error) {
			return "pong", nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	calls := 0
	stub := llmStubFunc(func(_ context.Context, _ []llm.Message) (*llm.ChatResponse, error) {
		calls++
		return &llm.ChatResponse{Message: llm.Message{
			Role: "assistant",
			ToolCalls: []llm.ToolCall{{
				ID:       fmt.Sprintf("call_%d", calls),
				Type:     "function",
				Function: llm.FunctionCall{Name: "ping", Arguments: "{}"},
			}},
		}}, nil
	})
	res, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          stub,
		Registry:     reg,
		SystemPrompt: "sys",
		MaxSteps:     2,
	}, "go")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if res.StopReason != StopMaxSteps || res.Steps != 2 || calls != 2 {
		t.Errorf("result = %+v, calls = %d; want StopMaxSteps, Steps=2, calls=2", res, calls)
	}
}

func toolMessagesByID(messages []llm.Message) map[string]llm.Message {
	out := map[string]llm.Message{}
	for _, msg := range messages {
		if msg.Role == "tool" {
			out[msg.ToolCallID] = msg
		}
	}
	return out
}

func TestRunAgentCancelledBatchRecordsToolMessagesWithoutNextLLMCall(t *testing.T) {
	t.Parallel()
	reg := tools.NewRegistry()
	executed := 0
	if err := reg.Register(tools.Tool{
		Name:       "ping",
		Parameters: []byte(`{"type":"object","properties":{}}`),
		Execute: func(context.Context, map[string]any, tools.ToolContext) (string, error) {
			executed++
			return "pong", nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	stub := llmStubFunc(func(_ context.Context, _ []llm.Message) (*llm.ChatResponse, error) {
		calls++
		if calls == 1 {
			// Отмена (Esc) до выполнения инструментов.
			cancel()
			return &llm.ChatResponse{Message: llm.Message{
				Role: "assistant",
				ToolCalls: []llm.ToolCall{
					{ID: "call_1", Type: "function", Function: llm.FunctionCall{Name: "ping", Arguments: "{}"}},
					{ID: "call_2", Type: "function", Function: llm.FunctionCall{Name: "ping", Arguments: "{}"}},
				},
			}}, nil
		}
		return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: "stopped"}}, nil
	})
	var saved []llm.Message
	res, err := RunAgent(ctx, RunAgentOptions{
		Role:          RoleWorker,
		LLM:           stub,
		Registry:      reg,
		SystemPrompt:  "sys",
		ToolExecution: "sequential",
		OnMessage:     func(m llm.Message) error { saved = append(saved, m); return nil },
	}, "go")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if res != nil {
		t.Errorf("res = %+v, want nil", res)
	}
	if calls != 1 {
		t.Errorf("LLM-вызовов = %d, want 1 (после отменённого батча нового запроса нет)", calls)
	}
	if executed != 0 {
		t.Errorf("инструменты не должны выполняться при отменённом ctx: executed=%d", executed)
	}
	byID := toolMessagesByID(saved)
	for _, id := range []string{"call_1", "call_2"} {
		msg, ok := byID[id]
		if !ok || msg.Content != "Error: interrupted (cancelled)" {
			t.Errorf("tool-сообщение %s = %+v, ok=%v", id, msg, ok)
		}
	}
}

func TestRunAgentToolCancelDuringExecutionRecordsRemainingToolMessagesWithoutNextLLMCall(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reg := tools.NewRegistry()
	if err := reg.Register(tools.Tool{
		Name:       "cancel_tool",
		Parameters: []byte(`{"type":"object","properties":{}}`),
		Execute: func(context.Context, map[string]any, tools.ToolContext) (string, error) {
			cancel()
			return "", errors.New("boom")
		},
	}); err != nil {
		t.Fatal(err)
	}
	pingExecuted := 0
	if err := reg.Register(tools.Tool{
		Name:       "ping",
		Parameters: []byte(`{"type":"object","properties":{}}`),
		Execute: func(context.Context, map[string]any, tools.ToolContext) (string, error) {
			pingExecuted++
			return "pong", nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	calls := 0
	stub := llmStubFunc(func(_ context.Context, _ []llm.Message) (*llm.ChatResponse, error) {
		calls++
		if calls == 1 {
			return &llm.ChatResponse{Message: llm.Message{
				Role: "assistant",
				ToolCalls: []llm.ToolCall{
					{ID: "call_cancel", Type: "function", Function: llm.FunctionCall{Name: "cancel_tool", Arguments: "{}"}},
					{ID: "call_next", Type: "function", Function: llm.FunctionCall{Name: "ping", Arguments: "{}"}},
				},
			}}, nil
		}
		return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: "stopped"}}, nil
	})
	var saved []llm.Message
	res, err := RunAgent(ctx, RunAgentOptions{
		Role:          RoleWorker,
		LLM:           stub,
		Registry:      reg,
		SystemPrompt:  "sys",
		ToolExecution: "sequential",
		OnMessage:     func(m llm.Message) error { saved = append(saved, m); return nil },
	}, "go")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if res != nil {
		t.Errorf("res = %+v, want nil", res)
	}
	if calls != 1 {
		t.Errorf("LLM-вызовов = %d, want 1 (после отменённого батча нового запроса нет)", calls)
	}
	byID := toolMessagesByID(saved)
	if msg, ok := byID["call_cancel"]; !ok || msg.Content != "Error: boom" {
		t.Errorf("call_cancel = %+v, ok=%v", msg, ok)
	}
	if msg, ok := byID["call_next"]; !ok || msg.Content != "Error: interrupted (cancelled)" {
		t.Errorf("call_next = %+v, ok=%v", msg, ok)
	}
	if pingExecuted != 0 {
		t.Errorf("следующий инструмент не должен выполняться после отмены: pingExecuted=%d", pingExecuted)
	}
}

func TestRunAgentCancelDuringToolBatchNoNextLLMRequest(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reg := tools.NewRegistry()
	if err := reg.Register(tools.Tool{
		Name:       "cancel_ok",
		Parameters: []byte(`{"type":"object","properties":{}}`),
		Execute: func(context.Context, map[string]any, tools.ToolContext) (string, error) {
			cancel()
			return "ok", nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	calls := 0
	stub := llmStubFunc(func(_ context.Context, _ []llm.Message) (*llm.ChatResponse, error) {
		calls++
		if calls == 1 {
			return &llm.ChatResponse{Message: llm.Message{
				Role: "assistant",
				ToolCalls: []llm.ToolCall{
					{ID: "call_ok", Type: "function", Function: llm.FunctionCall{Name: "cancel_ok", Arguments: "{}"}},
				},
			}}, nil
		}
		return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: "second"}}, nil
	})
	var events []AgentEvent
	var saved []llm.Message
	_, err := RunAgent(ctx, RunAgentOptions{
		Role:          RoleWorker,
		LLM:           stub,
		Registry:      reg,
		SystemPrompt:  "sys",
		ToolExecution: "sequential",
		OnEvent:       func(e AgentEvent) { events = append(events, e) },
		OnMessage:     func(m llm.Message) error { saved = append(saved, m); return nil },
	}, "go")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if calls != 1 {
		t.Errorf("LLM-вызовов = %d, want 1", calls)
	}
	errEvent := false
	for _, e := range collectEvents(events, EventError) {
		if strings.Contains(e.Message, "context canceled") {
			errEvent = true
		}
	}
	if !errEvent {
		t.Errorf("EventError с 'context canceled' не испущен: %+v", events)
	}
	byID := toolMessagesByID(saved)
	if msg, ok := byID["call_ok"]; !ok || msg.Content != "ok" {
		t.Errorf("парный tool-результат call_ok = %+v, ok=%v", msg, ok)
	}
	for _, m := range saved {
		if m.Role == "assistant" && m.Content == "second" {
			t.Errorf("assistant-сообщение от второго LLM-вызова не должно сохраняться: %+v", saved)
		}
	}
}
