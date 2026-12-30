package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"ares/internal/i18n"
	"ares/internal/llm"
	"ares/internal/tools"
)

type fakeRetryStep struct {
	err       error
	text      string
	finish    string
	calls     []llm.ToolCall
	deltas    []string
	usage     *llm.Usage
	reasoning string
}

func (s fakeRetryStep) response() *llm.ChatResponse {
	finish := s.finish
	if finish == "" {
		finish = "stop"
	}
	return &llm.ChatResponse{
		Message:      llm.Message{Role: "assistant", Content: s.text, ToolCalls: s.calls, ReasoningContent: s.reasoning},
		FinishReason: finish,
		Usage:        s.usage,
	}
}

// fakeRetryLLM — непотоковый fake: сценарий из шагов (ошибка/ответ), пишет все входные messages.
type fakeRetryLLM struct {
	steps []fakeRetryStep
	calls [][]llm.Message
}

func (f *fakeRetryLLM) Chat(_ context.Context, messages []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	idx := len(f.calls)
	f.calls = append(f.calls, append([]llm.Message(nil), messages...))
	if idx >= len(f.steps) {
		idx = len(f.steps) - 1
	}
	step := f.steps[idx]
	if step.err != nil {
		return nil, step.err
	}
	return step.response(), nil
}

// fakeRetryStreamLLM — потоковый fake: сначала отдаёт deltas, затем ошибку или ответ.
type fakeRetryStreamLLM struct {
	steps []fakeRetryStep
	calls [][]llm.Message
}

func (f *fakeRetryStreamLLM) Chat(_ context.Context, _ []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	return nil, errors.New("Chat must not be called on a streaming LLM")
}

func (f *fakeRetryStreamLLM) ChatStream(_ context.Context, messages []llm.Message, _ llm.ChatOptions, onDelta func(llm.StreamDelta)) (*llm.ChatResponse, error) {
	idx := len(f.calls)
	f.calls = append(f.calls, append([]llm.Message(nil), messages...))
	if idx >= len(f.steps) {
		idx = len(f.steps) - 1
	}
	step := f.steps[idx]
	for _, d := range step.deltas {
		onDelta(llm.StreamDelta{Type: "text_delta", Text: d})
	}
	if step.err != nil {
		return nil, step.err
	}
	return step.response(), nil
}

func collectEvents(events []AgentEvent, eventType string) []AgentEvent {
	var out []AgentEvent
	for _, ev := range events {
		if ev.Type == eventType {
			out = append(out, ev)
		}
	}
	return out
}

func TestRunAgentRetriesTransientError(t *testing.T) {
	t.Setenv("AI_API_KEY", "sk-retry-secret-1")
	fake := &fakeRetryLLM{steps: []fakeRetryStep{
		{err: errors.New("LLM: HTTP 429 rate limit sk-retry-secret-1")},
		{err: errors.New("LLM: HTTP 429 rate limit sk-retry-secret-1")},
		{text: "ok", usage: &llm.Usage{TotalTokens: 9}},
	}}
	var events []AgentEvent
	var usages []llm.UsageRecord
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		SystemPrompt: "sys",
		MaxSteps:     3,
		MaxRetries:   2,
		RetryDelay:   time.Millisecond,
		OnEvent:      func(e AgentEvent) { events = append(events, e) },
		OnUsage:      func(r llm.UsageRecord) { usages = append(usages, r) },
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if result.StopReason != StopFinal || result.Steps != 1 {
		t.Errorf("result = %+v, want StopFinal steps=1", result)
	}
	if len(fake.calls) != 3 {
		t.Fatalf("LLM calls = %d, want 3", len(fake.calls))
	}
	if len(usages) != 1 || usages[0].TotalTokens != 9 {
		t.Errorf("usages = %+v, want 1 successful record", usages)
	}
	retries := collectEvents(events, EventRetry)
	if len(retries) != 2 {
		t.Fatalf("retry events = %+v, want 2", retries)
	}
	for i, ev := range retries {
		if ev.Attempt != i+1 {
			t.Errorf("retry[%d].Attempt = %d, want %d", i, ev.Attempt, i+1)
		}
		if ev.Role != RoleWorker {
			t.Errorf("retry[%d].Role = %q", i, ev.Role)
		}
		if ev.Message == "" || strings.Contains(ev.Message, "sk-retry-secret-1") || !strings.Contains(ev.Message, "429") {
			t.Errorf("retry[%d].Message = %q, want redacted error", i, ev.Message)
		}
	}
	if len(collectEvents(events, EventError)) != 0 {
		t.Errorf("unexpected error events: %+v", events)
	}
}

func TestRunAgentNoRetryWhenMaxRetriesZero(t *testing.T) {
	t.Parallel()
	fake := &fakeRetryLLM{steps: []fakeRetryStep{
		{err: errors.New("LLM: HTTP 429 rate limit")},
	}}
	var events []AgentEvent
	_, err := RunAgent(context.Background(), RunAgentOptions{
		Role:     RoleWorker,
		LLM:      fake,
		MaxSteps: 3,
		OnEvent:  func(e AgentEvent) { events = append(events, e) },
	}, "hi")
	if err == nil {
		t.Fatal("expected error")
	}
	if len(fake.calls) != 1 {
		t.Errorf("LLM calls = %d, want 1", len(fake.calls))
	}
	if len(collectEvents(events, EventRetry)) != 0 {
		t.Errorf("unexpected retry events: %+v", events)
	}
	if errs := collectEvents(events, EventError); len(errs) != 1 || !strings.Contains(errs[0].Message, "429") {
		t.Errorf("error events = %+v", errs)
	}
}

func TestRunAgentNonTransientErrorNoRetry(t *testing.T) {
	t.Parallel()
	fake := &fakeRetryLLM{steps: []fakeRetryStep{
		{err: errors.New("LLM: HTTP 401 Unauthorized")},
		{text: "should not be reached"},
	}}
	var events []AgentEvent
	_, err := RunAgent(context.Background(), RunAgentOptions{
		Role:       RoleWorker,
		LLM:        fake,
		MaxSteps:   3,
		MaxRetries: 3,
		RetryDelay: time.Millisecond,
		OnEvent:    func(e AgentEvent) { events = append(events, e) },
	}, "hi")
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("err = %v, want 401", err)
	}
	if len(fake.calls) != 1 {
		t.Errorf("LLM calls = %d, want 1", len(fake.calls))
	}
	if len(collectEvents(events, EventRetry)) != 0 {
		t.Errorf("unexpected retry events: %+v", events)
	}
	if len(collectEvents(events, EventError)) != 1 {
		t.Errorf("error events = %+v", events)
	}
}

func TestRunAgentRetriesExhausted(t *testing.T) {
	t.Parallel()
	err429 := errors.New("LLM: HTTP 429 rate limit")
	fake := &fakeRetryLLM{steps: []fakeRetryStep{{err: err429}, {err: err429}, {err: err429}}}
	var events []AgentEvent
	_, err := RunAgent(context.Background(), RunAgentOptions{
		Role:       RoleWorker,
		LLM:        fake,
		MaxSteps:   3,
		MaxRetries: 2,
		RetryDelay: time.Millisecond,
		OnEvent:    func(e AgentEvent) { events = append(events, e) },
	}, "hi")
	if err == nil {
		t.Fatal("expected error")
	}
	if len(fake.calls) != 3 {
		t.Fatalf("LLM calls = %d, want 3 (1 + MaxRetries)", len(fake.calls))
	}
	retries := collectEvents(events, EventRetry)
	if len(retries) != 2 || retries[0].Attempt != 1 || retries[1].Attempt != 2 {
		t.Errorf("retry events = %+v", retries)
	}
	errs := collectEvents(events, EventError)
	if len(errs) != 1 || !strings.Contains(errs[0].Message, "429") {
		t.Errorf("error events = %+v", errs)
	}
}

func TestRunAgentStreamingNoRetryAfterDelta(t *testing.T) {
	t.Parallel()
	fake := &fakeRetryStreamLLM{steps: []fakeRetryStep{
		{deltas: []string{"partial"}, err: errors.New("LLM: HTTP 503 service unavailable")},
		{text: "ok", deltas: []string{"ok"}},
	}}
	var events []AgentEvent
	_, err := RunAgent(context.Background(), RunAgentOptions{
		Role:       RoleWorker,
		LLM:        fake,
		MaxSteps:   3,
		MaxRetries: 2,
		RetryDelay: time.Millisecond,
		OnEvent:    func(e AgentEvent) { events = append(events, e) },
	}, "hi")
	if err == nil {
		t.Fatal("expected error")
	}
	if len(fake.calls) != 1 {
		t.Errorf("LLM calls = %d, want 1 (no retry after delta)", len(fake.calls))
	}
	if len(collectEvents(events, EventRetry)) != 0 {
		t.Errorf("unexpected retry events: %+v", events)
	}
	if len(collectEvents(events, EventAssistantDelta)) != 1 {
		t.Errorf("delta events = %+v", events)
	}
	if len(collectEvents(events, EventError)) != 1 {
		t.Errorf("error events = %+v", events)
	}
}

func TestRunAgentStreamingRetryBeforeDelta(t *testing.T) {
	t.Parallel()
	fake := &fakeRetryStreamLLM{steps: []fakeRetryStep{
		{err: errors.New("LLM: HTTP 503 service unavailable")},
		{text: "hi", deltas: []string{"hi"}},
	}}
	var events []AgentEvent
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:       RoleWorker,
		LLM:        fake,
		MaxSteps:   3,
		MaxRetries: 1,
		RetryDelay: time.Millisecond,
		OnEvent:    func(e AgentEvent) { events = append(events, e) },
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if result.StopReason != StopFinal {
		t.Errorf("result = %+v", result)
	}
	if len(fake.calls) != 2 {
		t.Errorf("LLM calls = %d, want 2", len(fake.calls))
	}
	retries := collectEvents(events, EventRetry)
	if len(retries) != 1 || retries[0].Attempt != 1 || !strings.Contains(retries[0].Message, "503") {
		t.Errorf("retry events = %+v", retries)
	}
}

func TestRunAgentRetryDelayCanceledByContext(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	fake := &fakeRetryLLM{steps: []fakeRetryStep{
		{err: errors.New("LLM: HTTP 429 rate limit")},
		{text: "never"},
	}}
	var events []AgentEvent
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	_, err := RunAgent(ctx, RunAgentOptions{
		Role:       RoleWorker,
		LLM:        fake,
		MaxSteps:   3,
		MaxRetries: 1,
		RetryDelay: 5 * time.Second,
		OnEvent:    func(e AgentEvent) { events = append(events, e) },
	}, "hi")
	if err == nil {
		t.Fatal("expected error")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("RunAgent took %v, want prompt return on cancel", elapsed)
	}
	if len(collectEvents(events, EventError)) != 1 {
		t.Errorf("error events = %+v", events)
	}
}

func overflowErr() error {
	return errors.New("LLM: HTTP 400 context_length_exceeded: prompt is too long")
}

func TestRunAgentOverflowRecoveryReplacesHistory(t *testing.T) {
	t.Setenv("AI_API_KEY", "sk-overflow-secret-2")
	fake := &fakeRetryLLM{steps: []fakeRetryStep{
		{err: fmt.Errorf("%v sk-overflow-secret-2", overflowErr())},
		{text: "final answer"},
	}}
	recoveryCalls := 0
	replacement := []llm.Message{
		{Role: "user", Content: "summary of old context"},
		{Role: "user", Content: "continue"},
	}
	var events []AgentEvent
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		SystemPrompt: "sys",
		History:      []llm.Message{{Role: "user", Content: "old"}, {Role: "assistant", Content: "old answer"}},
		MaxSteps:     3,
		OnEvent:      func(e AgentEvent) { events = append(events, e) },
		RecoverOverflow: func(_ context.Context) ([]llm.Message, error) {
			recoveryCalls++
			return replacement, nil
		},
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if result.StopReason != StopFinal || result.Steps != 1 {
		t.Errorf("result = %+v, want StopFinal steps=1", result)
	}
	if recoveryCalls != 1 || len(fake.calls) != 2 {
		t.Fatalf("recoveryCalls=%d, LLM calls=%d; want 1 and 2", recoveryCalls, len(fake.calls))
	}
	got := fake.calls[1]
	if len(got) != 3 || got[0].Role != "system" || got[0].Content != "sys" ||
		got[1].Content != "summary of old context" || got[2].Content != "continue" {
		t.Errorf("second call messages = %+v, want [system]+replacement", got)
	}
	retries := collectEvents(events, EventRetry)
	if len(retries) != 1 || retries[0].Attempt != 1 || !strings.Contains(retries[0].Message, "context_length_exceeded") || strings.Contains(retries[0].Message, "sk-overflow-secret-2") {
		t.Errorf("retry events = %+v", retries)
	}
}

func TestRunAgentOverflowRecoveryOnlyOnce(t *testing.T) {
	t.Parallel()
	fake := &fakeRetryLLM{steps: []fakeRetryStep{
		{err: overflowErr()},
		{err: overflowErr()},
		{text: "never"},
	}}
	recoveryCalls := 0
	var events []AgentEvent
	_, err := RunAgent(context.Background(), RunAgentOptions{
		Role:     RoleWorker,
		LLM:      fake,
		MaxSteps: 3,
		OnEvent:  func(e AgentEvent) { events = append(events, e) },
		RecoverOverflow: func(_ context.Context) ([]llm.Message, error) {
			recoveryCalls++
			return []llm.Message{{Role: "user", Content: "small"}}, nil
		},
	}, "hi")
	if err == nil {
		t.Fatal("expected error on second overflow")
	}
	if recoveryCalls != 1 {
		t.Errorf("recoveryCalls = %d, want 1", recoveryCalls)
	}
	if len(fake.calls) != 2 {
		t.Errorf("LLM calls = %d, want 2", len(fake.calls))
	}
	if len(collectEvents(events, EventRetry)) != 1 {
		t.Errorf("retry events = %+v", collectEvents(events, EventRetry))
	}
	if len(collectEvents(events, EventError)) != 1 {
		t.Errorf("error events = %+v", events)
	}
}

func TestRunAgentRecoveryErrorReturnsOriginalError(t *testing.T) {
	t.Parallel()
	fake := &fakeRetryLLM{steps: []fakeRetryStep{
		{err: overflowErr()},
		{text: "never"},
	}}
	var events []AgentEvent
	_, err := RunAgent(context.Background(), RunAgentOptions{
		Role:     RoleWorker,
		LLM:      fake,
		MaxSteps: 3,
		OnEvent:  func(e AgentEvent) { events = append(events, e) },
		RecoverOverflow: func(_ context.Context) ([]llm.Message, error) {
			return nil, errors.New("recovery failed")
		},
	}, "hi")
	if err == nil || !strings.Contains(err.Error(), "context_length_exceeded") {
		t.Fatalf("err = %v, want original overflow error", err)
	}
	if len(fake.calls) != 1 {
		t.Errorf("LLM calls = %d, want 1", len(fake.calls))
	}
	errs := collectEvents(events, EventError)
	if len(errs) != 1 || !strings.Contains(errs[0].Message, "context_length_exceeded") {
		t.Errorf("error events = %+v", errs)
	}
}

func TestRunAgentLengthRecovery(t *testing.T) {
	t.Parallel()
	fake := &fakeRetryLLM{steps: []fakeRetryStep{
		{text: "partial answer", finish: "length"},
		{text: "final answer", finish: "stop"},
	}}
	recoveryCalls := 0
	var events []AgentEvent
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		SystemPrompt: "sys",
		MaxSteps:     3,
		OnEvent:      func(e AgentEvent) { events = append(events, e) },
		RecoverOverflow: func(_ context.Context) ([]llm.Message, error) {
			recoveryCalls++
			return []llm.Message{{Role: "user", Content: "trimmed"}}, nil
		},
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if result.StopReason != StopFinal || result.Steps != 2 {
		t.Errorf("result = %+v, want StopFinal steps=2", result)
	}
	if recoveryCalls != 1 || len(fake.calls) != 2 {
		t.Fatalf("recoveryCalls=%d, LLM calls=%d; want 1 and 2", recoveryCalls, len(fake.calls))
	}
	got := fake.calls[1]
	if len(got) != 2 || got[0].Role != "system" || got[1].Content != "trimmed" {
		t.Errorf("second call messages = %+v, want [system, trimmed]", got)
	}
	texts := collectEvents(events, EventAssistantText)
	if len(texts) != 2 || texts[0].Text != "partial answer" || texts[1].Text != "final answer" {
		t.Errorf("assistant texts = %+v", texts)
	}
	retries := collectEvents(events, EventRetry)
	if len(retries) != 1 || retries[0].Attempt != 1 || retries[0].Message != "length" {
		t.Errorf("retry events = %+v", retries)
	}
}

func TestRunAgentLengthRecoveryOnlyOnce(t *testing.T) {
	t.Parallel()
	fake := &fakeRetryLLM{steps: []fakeRetryStep{
		{text: "partial", finish: "length"},
		{text: "still long", finish: "length"},
	}}
	recoveryCalls := 0
	var events []AgentEvent
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:     RoleWorker,
		LLM:      fake,
		MaxSteps: 3,
		OnEvent:  func(e AgentEvent) { events = append(events, e) },
		RecoverOverflow: func(_ context.Context) ([]llm.Message, error) {
			recoveryCalls++
			return []llm.Message{{Role: "user", Content: "trimmed"}}, nil
		},
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if result.StopReason != StopFinal {
		t.Errorf("result = %+v, want StopFinal", result)
	}
	if recoveryCalls != 1 {
		t.Errorf("recoveryCalls = %d, want 1", recoveryCalls)
	}
	if len(collectEvents(events, EventRetry)) != 1 {
		t.Errorf("retry events = %+v", collectEvents(events, EventRetry))
	}
	if len(fake.calls) != 2 {
		t.Errorf("LLM calls = %d, want 2", len(fake.calls))
	}
}

func TestRunAgentLengthWithToolCallsSkipsExecution(t *testing.T) {
	t.Parallel()
	fake := &fakeRetryLLM{steps: []fakeRetryStep{
		{text: "calling tool", finish: "length", calls: []llm.ToolCall{echoCall("c1")}},
		{text: "done", finish: "stop"},
	}}
	executed := 0
	registry := tools.NewRegistry()
	_ = registry.Register(tools.Tool{
		Name:       "echo_tool",
		Parameters: json.RawMessage(`{"type":"object","properties":{}}`),
		Execute: func(context.Context, map[string]any, tools.ToolContext) (string, error) {
			executed++
			return "TOOL EXECUTED", nil
		},
	})
	recoveryCalls := 0
	var events []AgentEvent
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:     RoleWorker,
		LLM:      fake,
		Registry: registry,
		MaxSteps: 4,
		OnEvent:  func(e AgentEvent) { events = append(events, e) },
		RecoverOverflow: func(_ context.Context) ([]llm.Message, error) {
			recoveryCalls++
			return []llm.Message{{Role: "user", Content: "trimmed"}}, nil
		},
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if result.StopReason != StopFinal {
		t.Errorf("result = %+v, want StopFinal", result)
	}
	if recoveryCalls != 0 {
		t.Errorf("recoveryCalls = %d, want 0 (tool calls present)", recoveryCalls)
	}
	if executed != 0 {
		t.Errorf("tool executed %d times, want 0 (truncated tool call must not run)", executed)
	}
	if len(collectEvents(events, EventRetry)) != 0 {
		t.Errorf("unexpected retry events: %+v", events)
	}
	results := collectEvents(events, EventToolResult)
	if len(results) != 1 {
		t.Fatalf("tool results = %+v", results)
	}
	if !strings.Contains(results[0].Result, "not executed") || !strings.Contains(results[0].Result, "length/max_tokens") {
		t.Errorf("tool result должен сообщать об усечении: %q", results[0].Result)
	}
	if len(fake.calls) != 2 {
		t.Fatalf("LLM calls = %d, want 2", len(fake.calls))
	}
	// Во втором вызове LLM: assistant с tool_calls и сразу парный tool-результат.
	second := fake.calls[1]
	var sawAssistant, sawTool bool
	for i, m := range second {
		if m.Role == "assistant" && len(m.ToolCalls) == 1 && m.ToolCalls[0].ID == "c1" {
			sawAssistant = true
			if i+1 < len(second) && second[i+1].Role == "tool" && second[i+1].ToolCallID == "c1" && strings.Contains(second[i+1].Content, "not executed") {
				sawTool = true
			}
		}
	}
	if !sawAssistant || !sawTool {
		t.Errorf("во втором вызове нет пары assistant/tool: %+v", second)
	}
}

func TestRunAgentLengthToolCallsLoopStopsAfterThree(t *testing.T) {
	t.Parallel()
	fake := &fakeRetryLLM{steps: []fakeRetryStep{
		{text: "calling tools", finish: "length", calls: []llm.ToolCall{echoCall("c1"), echoCall("c2")}},
	}}
	executed := 0
	registry := tools.NewRegistry()
	_ = registry.Register(tools.Tool{
		Name:       "echo_tool",
		Parameters: json.RawMessage(`{"type":"object","properties":{}}`),
		Execute: func(context.Context, map[string]any, tools.ToolContext) (string, error) {
			executed++
			return "TOOL EXECUTED", nil
		},
	})
	var events []AgentEvent
	var pushed []llm.Message
	_, err := RunAgent(context.Background(), RunAgentOptions{
		Role:     RoleWorker,
		LLM:      fake,
		Registry: registry,
		MaxSteps: 0,
		OnEvent:  func(e AgentEvent) { events = append(events, e) },
		OnMessage: func(m llm.Message) error {
			pushed = append(pushed, m)
			return nil
		},
	}, "hi")
	if err == nil {
		t.Fatal("ожидалась ошибка после 3 усечённых ответов подряд")
	}
	if len(fake.calls) != 3 {
		t.Errorf("LLM calls = %d, want 3", len(fake.calls))
	}
	if executed != 0 {
		t.Errorf("tool executed %d times, want 0", executed)
	}
	if len(collectEvents(events, EventError)) != 1 {
		t.Errorf("error events = %+v", collectEvents(events, EventError))
	}
	// После каждого assistant с tool_calls — ровно столько же парных tool-сообщений.
	paired := 0
	for i := 0; i < len(pushed); i++ {
		if pushed[i].Role != "assistant" || len(pushed[i].ToolCalls) == 0 {
			continue
		}
		calls := pushed[i].ToolCalls
		if i+len(calls) >= len(pushed) {
			t.Fatalf("после assistant с tool_calls нет парных tool-сообщений: %+v", pushed[i:])
		}
		for j, call := range calls {
			msg := pushed[i+1+j]
			if msg.Role != "tool" || msg.ToolCallID != call.ID || !strings.Contains(msg.Content, "not executed") {
				t.Errorf("tool-сообщение %d после assistant: %+v, want tool for %s", j, msg, call.ID)
			}
		}
		paired++
		i += len(calls)
	}
	if paired != 3 {
		t.Errorf("assistant-батчей с tool_calls = %d, want 3", paired)
	}
}

func TestRunAgentLengthToolCallSkipCounterResetsOnNormalResponse(t *testing.T) {
	t.Parallel()
	// Пять ответов: без сброса счётчика после ответа 2 суммарно набралось бы 3 пропуска
	// (ответы 1, 3, 4) и ход упал бы с agent.lengthToolLoop.
	fake := &fakeRetryLLM{steps: []fakeRetryStep{
		{text: "cut 1", finish: "length", calls: []llm.ToolCall{echoCall("c1")}},
		{text: "normal call", finish: "stop", calls: []llm.ToolCall{echoCall("c2")}},
		{text: "cut 2", finish: "length", calls: []llm.ToolCall{echoCall("c3")}},
		{text: "cut 3", finish: "length", calls: []llm.ToolCall{echoCall("c4")}},
		{text: "final", finish: "stop"},
	}}
	executed := 0
	registry := tools.NewRegistry()
	_ = registry.Register(tools.Tool{
		Name:       "echo_tool",
		Parameters: json.RawMessage(`{"type":"object","properties":{}}`),
		Execute: func(context.Context, map[string]any, tools.ToolContext) (string, error) {
			executed++
			return "echo-ok", nil
		},
	})
	var pushed []llm.Message
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:     RoleWorker,
		LLM:      fake,
		Registry: registry,
		MaxSteps: 0,
		OnMessage: func(m llm.Message) error {
			pushed = append(pushed, m)
			return nil
		},
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v (счётчик пропусков должен был сброситься)", err)
	}
	if result.StopReason != StopFinal {
		t.Errorf("StopReason = %v, want StopFinal", result.StopReason)
	}
	if executed != 1 {
		t.Errorf("tool executed %d times, want 1", executed)
	}
	if len(fake.calls) != 5 {
		t.Fatalf("LLM calls = %d, want 5", len(fake.calls))
	}
	checkPaired := func(label string, msgs []llm.Message) {
		for i := 0; i < len(msgs); i++ {
			if msgs[i].Role != "assistant" || len(msgs[i].ToolCalls) == 0 {
				continue
			}
			calls := msgs[i].ToolCalls
			if i+len(calls) >= len(msgs) {
				t.Fatalf("%s: assistant с tool_calls без парных tool-сообщений: %+v", label, msgs[i:])
			}
			for j, call := range calls {
				msg := msgs[i+1+j]
				if msg.Role != "tool" || msg.ToolCallID != call.ID {
					t.Errorf("%s: tool-сообщение %d = %+v, want tool for %s", label, j, msg, call.ID)
				}
			}
			i += len(calls)
		}
	}
	for i, call := range fake.calls {
		checkPaired(fmt.Sprintf("LLM call %d", i+1), call)
	}
	checkPaired("result.Messages", result.Messages)
	// 1 user + 5 assistant (4 с tool_calls + финальный) + 4 role:"tool" = 10.
	if len(pushed) != 10 || len(result.Messages) != 10 {
		t.Errorf("messages pushed=%d result=%d, want 10 (1 user + 5 assistant + 4 tool)", len(pushed), len(result.Messages))
	}
	// Реальный вызов c2 исполнен, а пропущенные c1/c3/c4 — нет.
	seenTool := map[string]bool{}
	for _, m := range pushed {
		if m.Role != "tool" {
			continue
		}
		seenTool[m.ToolCallID] = true
		switch m.ToolCallID {
		case "c2":
			if m.Content != "echo-ok" {
				t.Errorf("c2 result = %q, want echo-ok", m.Content)
			}
		case "c1", "c3", "c4":
			if !strings.Contains(m.Content, "not executed") {
				t.Errorf("%s result = %q, want length skip error", m.ToolCallID, m.Content)
			}
		}
	}
	for _, id := range []string{"c1", "c2", "c3", "c4"} {
		if !seenTool[id] {
			t.Errorf("нет tool-результата для %s", id)
		}
	}
}

func TestRunAgentLengthToolLoopErrorUsesOptionsLang(t *testing.T) {
	t.Setenv("ARES_LANG", "en") // другое окружение не должно перебивать opts.Lang
	fake := &fakeRetryLLM{steps: []fakeRetryStep{
		{text: "cut", finish: "length", calls: []llm.ToolCall{echoCall("c1")}},
	}}
	var events []AgentEvent
	_, err := RunAgent(context.Background(), RunAgentOptions{
		Role:     RoleWorker,
		Lang:     "ru",
		LLM:      fake,
		Registry: echoRegistry(),
		MaxSteps: 0,
		OnEvent:  func(e AgentEvent) { events = append(events, e) },
	}, "hi")
	if err == nil {
		t.Fatal("ожидалась ошибка agent.lengthToolLoop")
	}
	want := i18n.T("ru", "agent.lengthToolLoop")
	if err.Error() != want {
		t.Errorf("err = %q, want ru catalog text %q", err.Error(), want)
	}
	errs := collectEvents(events, EventError)
	if len(errs) != 1 || errs[0].Message != want {
		t.Errorf("error events = %+v, want one with %q", errs, want)
	}
}

func TestRunAgentNegativeMaxRetriesNoRetry(t *testing.T) {
	t.Parallel()
	fake := &fakeRetryLLM{steps: []fakeRetryStep{
		{err: errors.New("LLM: HTTP 429 rate limit")},
		{text: "never"},
	}}
	var events []AgentEvent
	_, err := RunAgent(context.Background(), RunAgentOptions{
		Role:       RoleWorker,
		LLM:        fake,
		MaxSteps:   3,
		MaxRetries: -1,
		RetryDelay: time.Millisecond,
		OnEvent:    func(e AgentEvent) { events = append(events, e) },
	}, "hi")
	if err == nil {
		t.Fatal("expected error")
	}
	if len(fake.calls) != 1 {
		t.Errorf("LLM calls = %d, want 1", len(fake.calls))
	}
	if len(collectEvents(events, EventRetry)) != 0 {
		t.Errorf("unexpected retry events: %+v", events)
	}
	if len(collectEvents(events, EventError)) != 1 {
		t.Errorf("error events = %+v", events)
	}
}

func TestRunAgentOverflowRecoveryNilHistoryRetries(t *testing.T) {
	t.Parallel()
	fake := &fakeRetryLLM{steps: []fakeRetryStep{
		{err: overflowErr()},
		{text: "ok"},
	}}
	recoveryCalls := 0
	var events []AgentEvent
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:     RoleWorker,
		LLM:      fake,
		MaxSteps: 3,
		OnEvent:  func(e AgentEvent) { events = append(events, e) },
		RecoverOverflow: func(_ context.Context) ([]llm.Message, error) {
			recoveryCalls++
			return nil, nil
		},
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if result.StopReason != StopFinal {
		t.Errorf("result = %+v, want StopFinal", result)
	}
	if recoveryCalls != 1 || len(fake.calls) != 2 {
		t.Fatalf("recoveryCalls=%d, LLM calls=%d; want 1 and 2", recoveryCalls, len(fake.calls))
	}
	if len(fake.calls[1]) != len(fake.calls[0]) || fake.calls[1][1].Content != "hi" {
		t.Errorf("retry messages = %+v, want unchanged current messages", fake.calls[1])
	}
	retries := collectEvents(events, EventRetry)
	if len(retries) != 1 || retries[0].Attempt != 1 {
		t.Errorf("retry events = %+v", retries)
	}
}

func TestRunAgentLengthRecoveryErrorFinishesNormally(t *testing.T) {
	t.Parallel()
	fake := &fakeRetryLLM{steps: []fakeRetryStep{
		{text: "partial answer", finish: "length"},
		{text: "never"},
	}}
	var events []AgentEvent
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:     RoleWorker,
		LLM:      fake,
		MaxSteps: 3,
		OnEvent:  func(e AgentEvent) { events = append(events, e) },
		RecoverOverflow: func(_ context.Context) ([]llm.Message, error) {
			return nil, errors.New("recovery failed")
		},
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if result.StopReason != StopFinal || result.Steps != 1 {
		t.Errorf("result = %+v, want StopFinal steps=1", result)
	}
	if len(fake.calls) != 1 {
		t.Errorf("LLM calls = %d, want 1", len(fake.calls))
	}
	if len(collectEvents(events, EventError)) != 0 {
		t.Errorf("unexpected error events: %+v", events)
	}
	if len(collectEvents(events, EventDone)) != 1 {
		t.Errorf("done events = %+v", events)
	}
	retries := collectEvents(events, EventRetry)
	if len(retries) != 1 || retries[0].Message != "length" {
		t.Errorf("retry events = %+v", retries)
	}
}
