package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"ares/internal/llm"
	"ares/internal/tools"
)

func hookCall(id, name, args string) llm.ToolCall {
	return llm.ToolCall{ID: id, Type: "function", Function: llm.FunctionCall{Name: name, Arguments: args}}
}

func registerEcho(registry *tools.Registry, name, executionMode string, counter *int) {
	_ = registry.Register(tools.Tool{
		Name:          name,
		ExecutionMode: executionMode,
		Execute: func(_ context.Context, _ map[string]any, _ tools.ToolContext) (string, error) {
			if counter != nil {
				*counter++
			}
			return name + "-done", nil
		},
	})
}

func toolMessages(messages []llm.Message) []llm.Message {
	var out []llm.Message
	for _, m := range messages {
		if m.Role == "tool" {
			out = append(out, m)
		}
	}
	return out
}

func TestRunAgentParallelToolsCompleteOutOfOrder(t *testing.T) {
	t.Parallel()
	aStarted := make(chan struct{})
	bResultSeen := make(chan struct{})
	var once sync.Once
	registry := tools.NewRegistry()
	_ = registry.Register(tools.Tool{
		Name: "slow_a",
		Execute: func(_ context.Context, _ map[string]any, _ tools.ToolContext) (string, error) {
			close(aStarted)
			select {
			case <-bResultSeen:
				return "A-done", nil
			case <-time.After(2 * time.Second):
				return "", fmt.Errorf("timeout waiting for parallel B")
			}
		},
	})
	_ = registry.Register(tools.Tool{
		Name: "fast_b",
		Execute: func(_ context.Context, _ map[string]any, _ tools.ToolContext) (string, error) {
			select {
			case <-aStarted:
				return "B-done", nil
			case <-time.After(2 * time.Second):
				return "", fmt.Errorf("timeout waiting for parallel A")
			}
		},
	})
	fake := &queueFakeLLM{steps: []queueStep{
		{text: "call both", calls: []llm.ToolCall{
			hookCall("id-a", "slow_a", `{"n":1}`),
			hookCall("id-b", "fast_b", `{"n":2}`),
		}},
		{text: "final"},
	}}
	var events []AgentEvent
	var persisted []llm.Message
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		Registry:     registry,
		SystemPrompt: "sys",
		MaxSteps:     5,
		OnEvent: func(e AgentEvent) {
			events = append(events, e)
			if e.Type == EventToolResult && e.Name == "fast_b" {
				once.Do(func() { close(bResultSeen) })
			}
		},
		OnMessage: func(m llm.Message) error { persisted = append(persisted, m); return nil },
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if result.StopReason != StopFinal || result.Steps != 2 {
		t.Fatalf("result = %+v", result)
	}
	var starts, results []string
	for _, e := range events {
		switch e.Type {
		case EventToolStart:
			starts = append(starts, e.Name)
		case EventToolResult:
			results = append(results, e.Name+"="+e.Result)
		}
	}
	if strings.Join(starts, ",") != "slow_a,fast_b" {
		t.Errorf("tool_start order = %v, want source order", starts)
	}
	if strings.Join(results, ",") != "fast_b=B-done,slow_a=A-done" {
		t.Errorf("tool_result completion order = %v, want fast_b then slow_a", results)
	}
	toolMsgs := toolMessages(result.Messages)
	if len(toolMsgs) != 2 || toolMsgs[0].ToolCallID != "id-a" || toolMsgs[0].Content != "A-done" || toolMsgs[1].ToolCallID != "id-b" || toolMsgs[1].Content != "B-done" {
		t.Errorf("tool messages = %+v, want source order [A, B]", toolMsgs)
	}
	persistedTools := toolMessages(persisted)
	if len(persistedTools) != 2 || persistedTools[0].ToolCallID != "id-a" || persistedTools[1].ToolCallID != "id-b" {
		t.Errorf("OnMessage tool order = %+v, want source order", persistedTools)
	}
}

func TestRunAgentSequentialGlobalMode(t *testing.T) {
	t.Parallel()
	bStarted := make(chan struct{})
	var mu sync.Mutex
	var order []string
	record := func(s string) {
		mu.Lock()
		order = append(order, s)
		mu.Unlock()
	}
	registry := tools.NewRegistry()
	_ = registry.Register(tools.Tool{
		Name: "a",
		Execute: func(_ context.Context, _ map[string]any, _ tools.ToolContext) (string, error) {
			record("start a")
			select {
			case <-bStarted:
				record("a saw b")
			case <-time.After(100 * time.Millisecond):
			}
			record("end a")
			return "A", nil
		},
	})
	_ = registry.Register(tools.Tool{
		Name: "b",
		Execute: func(_ context.Context, _ map[string]any, _ tools.ToolContext) (string, error) {
			close(bStarted)
			record("start b")
			record("end b")
			return "B", nil
		},
	})
	fake := &queueFakeLLM{steps: []queueStep{
		{calls: []llm.ToolCall{hookCall("c-a", "a", `{}`), hookCall("c-b", "b", `{}`)}},
		{text: "final"},
	}}
	var events []AgentEvent
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:          RoleWorker,
		LLM:           fake,
		Registry:      registry,
		SystemPrompt:  "sys",
		MaxSteps:      5,
		ToolExecution: "sequential",
		OnEvent:       func(e AgentEvent) { events = append(events, e) },
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if result.StopReason != StopFinal || result.Steps != 2 {
		t.Fatalf("result = %+v", result)
	}
	mu.Lock()
	gotOrder := strings.Join(order, ",")
	mu.Unlock()
	if gotOrder != "start a,end a,start b,end b" {
		t.Errorf("execution order = %q, want sequential source order", gotOrder)
	}
	var results []string
	for _, e := range events {
		if e.Type == EventToolResult {
			results = append(results, e.Name)
		}
	}
	if strings.Join(results, ",") != "a,b" {
		t.Errorf("tool_result order = %v, want source order", results)
	}
	toolMsgs := toolMessages(result.Messages)
	if len(toolMsgs) != 2 || toolMsgs[0].ToolCallID != "c-a" || toolMsgs[1].ToolCallID != "c-b" {
		t.Errorf("tool messages = %+v", toolMsgs)
	}
}

func TestRunAgentPerToolSequentialModeForcesBatch(t *testing.T) {
	t.Parallel()
	bStarted := make(chan struct{})
	var mu sync.Mutex
	var order []string
	record := func(s string) {
		mu.Lock()
		order = append(order, s)
		mu.Unlock()
	}
	registry := tools.NewRegistry()
	_ = registry.Register(tools.Tool{Name: "a", Execute: func(_ context.Context, _ map[string]any, _ tools.ToolContext) (string, error) {
		record("start a")
		select {
		case <-bStarted:
			record("a saw b")
		case <-time.After(100 * time.Millisecond):
		}
		record("end a")
		return "A", nil
	}})
	_ = registry.Register(tools.Tool{Name: "b", ExecutionMode: "sequential", Execute: func(_ context.Context, _ map[string]any, _ tools.ToolContext) (string, error) {
		close(bStarted)
		record("start b")
		record("end b")
		return "B", nil
	}})
	fake := &queueFakeLLM{steps: []queueStep{
		{calls: []llm.ToolCall{hookCall("c-a", "a", `{}`), hookCall("c-b", "b", `{}`)}},
		{text: "final"},
	}}
	var events []AgentEvent
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		Registry:     registry,
		SystemPrompt: "sys",
		MaxSteps:     5,
		OnEvent:      func(e AgentEvent) { events = append(events, e) },
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if result.StopReason != StopFinal || result.Steps != 2 {
		t.Fatalf("result = %+v", result)
	}
	mu.Lock()
	gotOrder := strings.Join(order, ",")
	mu.Unlock()
	if gotOrder != "start a,end a,start b,end b" {
		t.Errorf("execution order = %q, per-tool sequential must serialize whole batch", gotOrder)
	}
	var results []string
	for _, e := range events {
		if e.Type == EventToolResult {
			results = append(results, e.Name)
		}
	}
	if strings.Join(results, ",") != "a,b" {
		t.Errorf("tool_result order = %v", results)
	}
}

func TestRunAgentBeforeToolCallBlock(t *testing.T) {
	t.Setenv("AI_API_KEY", "sk-hook-secret-777")
	executed := 0
	registry := tools.NewRegistry()
	registerEcho(registry, "echo_tool", "", &executed)
	fake := &queueFakeLLM{steps: []queueStep{
		{calls: []llm.ToolCall{hookCall("c1", "echo_tool", `{"x":"sk-hook-secret-777"}`)}},
		{text: "after block"},
	}}
	var events []AgentEvent
	var hookCalls []ToolCallInfo
	var hookCtxs []tools.ToolContext
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		Registry:     registry,
		Ctx:          tools.ToolContext{Role: "worker", WorkspaceDir: "/ws", SessionID: "sess-1"},
		SystemPrompt: "sys",
		MaxSteps:     5,
		OnEvent:      func(e AgentEvent) { events = append(events, e) },
		BeforeToolCall: func(_ context.Context, call ToolCallInfo, tctx tools.ToolContext) (bool, string, bool) {
			hookCalls = append(hookCalls, call)
			hookCtxs = append(hookCtxs, tctx)
			return true, "nope sk-hook-secret-777", false
		},
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if executed != 0 {
		t.Errorf("blocked tool executed %d times", executed)
	}
	if len(hookCalls) != 1 || hookCalls[0].ID != "c1" || hookCalls[0].Name != "echo_tool" ||
		hookCalls[0].Arguments != `{"x":"sk-hook-secret-777"}` || hookCalls[0].Parsed["x"] != "sk-hook-secret-777" {
		t.Errorf("hook call info = %+v", hookCalls)
	}
	if len(hookCtxs) != 1 || hookCtxs[0].Role != "worker" || hookCtxs[0].WorkspaceDir != "/ws" || hookCtxs[0].SessionID != "sess-1" {
		t.Errorf("hook tctx = %+v", hookCtxs)
	}
	// Блокировка без terminate: ход продолжается.
	if len(fake.calls) != 2 || result.StopReason != StopFinal || result.Steps != 2 {
		t.Fatalf("calls=%d result=%+v", len(fake.calls), result)
	}
	var startSeen, resultSeen *AgentEvent
	for i := range events {
		switch {
		case events[i].Type == EventToolStart && events[i].Name == "echo_tool":
			startSeen = &events[i]
		case events[i].Type == EventToolResult && events[i].Name == "echo_tool":
			resultSeen = &events[i]
		}
	}
	if startSeen == nil || resultSeen == nil {
		t.Fatalf("events = %+v", events)
	}
	wantResult := "Error: Blocked: nope ***"
	if resultSeen.Result != wantResult {
		t.Errorf("blocked event result = %q, want %q", resultSeen.Result, wantResult)
	}
	toolMsgs := toolMessages(result.Messages)
	if len(toolMsgs) != 1 || toolMsgs[0].Content != wantResult {
		t.Errorf("blocked tool message = %+v", toolMsgs)
	}
	rawEvents, _ := json.Marshal(events)
	rawMsgs, _ := json.Marshal(result.Messages)
	if strings.Contains(string(rawEvents), "sk-hook-secret-777") || strings.Contains(string(rawMsgs), "sk-hook-secret-777") {
		t.Errorf("secret leaked into events/messages: events=%s messages=%s", rawEvents, rawMsgs)
	}
}

func TestRunAgentBeforeToolCallBlockEmptyReasonAndTerminate(t *testing.T) {
	t.Parallel()
	registry := tools.NewRegistry()
	executed := 0
	registerEcho(registry, "echo_tool", "", &executed)
	fake := &queueFakeLLM{steps: []queueStep{
		{calls: []llm.ToolCall{hookCall("c1", "echo_tool", `{}`)}},
		{text: "must not run"},
	}}
	var events []AgentEvent
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		Registry:     registry,
		SystemPrompt: "sys",
		MaxSteps:     5,
		OnEvent:      func(e AgentEvent) { events = append(events, e) },
		BeforeToolCall: func(_ context.Context, _ ToolCallInfo, _ tools.ToolContext) (bool, string, bool) {
			return true, "  ", true
		},
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if executed != 0 {
		t.Errorf("blocked tool executed %d times", executed)
	}
	if len(fake.calls) != 1 || result.StopReason != StopFinal || result.Steps != 1 {
		t.Fatalf("terminate: calls=%d result=%+v", len(fake.calls), result)
	}
	toolMsgs := toolMessages(result.Messages)
	if len(toolMsgs) != 1 || toolMsgs[0].Content != "Error: Blocked" {
		t.Errorf("blocked empty reason message = %+v", toolMsgs)
	}
	last := events[len(events)-1]
	if last.Type != EventDone || last.StopReason != StopFinal || last.Steps != 1 {
		t.Errorf("last event = %+v", last)
	}
}

func TestRunAgentAfterToolCallModifiesResultAndRedacts(t *testing.T) {
	t.Setenv("AI_API_KEY", "sk-after-secret-888")
	registry := tools.NewRegistry()
	_ = registry.Register(tools.Tool{
		Name: "echo_tool",
		Execute: func(_ context.Context, _ map[string]any, _ tools.ToolContext) (string, error) {
			return "raw-out", nil
		},
	})
	fake := &queueFakeLLM{steps: []queueStep{
		{calls: []llm.ToolCall{hookCall("c1", "echo_tool", `{"key":"val"}`)}},
		{text: "final"},
	}}
	var events []AgentEvent
	var sawInfo ToolCallInfo
	var sawResult string
	var sawIsError bool
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		Registry:     registry,
		SystemPrompt: "sys",
		MaxSteps:     5,
		OnEvent:      func(e AgentEvent) { events = append(events, e) },
		AfterToolCall: func(_ context.Context, call ToolCallInfo, res string, isError bool) (string, bool) {
			sawInfo, sawResult, sawIsError = call, res, isError
			return "modified sk-after-secret-888", false
		},
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if sawResult != "raw-out" || sawIsError {
		t.Errorf("after hook args: result=%q isError=%v", sawResult, sawIsError)
	}
	if sawInfo.ID != "c1" || sawInfo.Name != "echo_tool" || sawInfo.Parsed["key"] != "val" {
		t.Errorf("after hook call info = %+v", sawInfo)
	}
	want := "modified ***"
	var gotEvent string
	for _, e := range events {
		if e.Type == EventToolResult {
			gotEvent = e.Result
		}
	}
	if gotEvent != want {
		t.Errorf("tool_result event = %q, want %q", gotEvent, want)
	}
	toolMsgs := toolMessages(result.Messages)
	if len(toolMsgs) != 1 || toolMsgs[0].Content != want {
		t.Errorf("tool message = %+v, want %q", toolMsgs, want)
	}
	if len(fake.calls) != 2 || result.StopReason != StopFinal || result.Steps != 2 {
		t.Fatalf("calls=%d result=%+v", len(fake.calls), result)
	}
}

func TestRunAgentAfterToolCallTerminateAllStops(t *testing.T) {
	t.Parallel()
	registry := tools.NewRegistry()
	registerEcho(registry, "a", "", nil)
	registerEcho(registry, "b", "", nil)
	fake := &queueFakeLLM{steps: []queueStep{
		{calls: []llm.ToolCall{hookCall("c-a", "a", `{}`), hookCall("c-b", "b", `{}`)}},
		{text: "must not run"},
	}}
	var events []AgentEvent
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		Registry:     registry,
		SystemPrompt: "sys",
		MaxSteps:     5,
		OnEvent:      func(e AgentEvent) { events = append(events, e) },
		AfterToolCall: func(_ context.Context, _ ToolCallInfo, res string, _ bool) (string, bool) {
			return res + "!", true
		},
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if len(fake.calls) != 1 || result.StopReason != StopFinal || result.Steps != 1 {
		t.Fatalf("terminate all: calls=%d result=%+v", len(fake.calls), result)
	}
	toolMsgs := toolMessages(result.Messages)
	if len(toolMsgs) != 2 || toolMsgs[0].ToolCallID != "c-a" || toolMsgs[0].Content != "a-done!" || toolMsgs[1].ToolCallID != "c-b" || toolMsgs[1].Content != "b-done!" {
		t.Errorf("tool messages = %+v, want source order with modified results", toolMsgs)
	}
	last := events[len(events)-1]
	if last.Type != EventDone || last.StopReason != StopFinal || last.Steps != 1 {
		t.Errorf("last event = %+v", last)
	}
}

func TestRunAgentAfterToolCallTerminateMixedContinues(t *testing.T) {
	t.Parallel()
	registry := tools.NewRegistry()
	registerEcho(registry, "a", "", nil)
	registerEcho(registry, "b", "", nil)
	fake := &queueFakeLLM{steps: []queueStep{
		{calls: []llm.ToolCall{hookCall("c-a", "a", `{}`), hookCall("c-b", "b", `{}`)}},
		{text: "final"},
	}}
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		Registry:     registry,
		SystemPrompt: "sys",
		MaxSteps:     5,
		AfterToolCall: func(_ context.Context, call ToolCallInfo, res string, _ bool) (string, bool) {
			return res, call.Name == "a"
		},
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if len(fake.calls) != 2 || result.StopReason != StopFinal || result.Steps != 2 {
		t.Fatalf("mixed terminate must continue: calls=%d result=%+v", len(fake.calls), result)
	}
	if result.Messages[len(result.Messages)-1].Content != "final" {
		t.Errorf("last message = %+v", result.Messages[len(result.Messages)-1])
	}
	toolMsgs := toolMessages(result.Messages)
	if len(toolMsgs) != 2 || toolMsgs[0].ToolCallID != "c-a" || toolMsgs[1].ToolCallID != "c-b" {
		t.Errorf("tool messages = %+v, want source order", toolMsgs)
	}
}

func TestRunAgentParseErrorSkipsHooksAndUnknownTool(t *testing.T) {
	t.Parallel()
	registry := tools.NewRegistry()
	executed := 0
	registerEcho(registry, "echo_tool", "", &executed)
	beforeCalls := 0
	afterCalls := 0
	fake := &queueFakeLLM{steps: []queueStep{
		{calls: []llm.ToolCall{
			hookCall("c-bad", "echo_tool", `{not json`),
			hookCall("c-missing", "no_such_tool", `{}`),
		}},
		{text: "after errors"},
	}}
	var events []AgentEvent
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		Registry:     registry,
		SystemPrompt: "sys",
		MaxSteps:     5,
		OnEvent:      func(e AgentEvent) { events = append(events, e) },
		BeforeToolCall: func(_ context.Context, _ ToolCallInfo, _ tools.ToolContext) (bool, string, bool) {
			beforeCalls++
			return false, "", false
		},
		AfterToolCall: func(_ context.Context, _ ToolCallInfo, res string, _ bool) (string, bool) {
			afterCalls++
			return res, false
		},
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if executed != 0 || beforeCalls != 0 || afterCalls != 0 {
		t.Errorf("executed=%d before=%d after=%d, want 0 for parse error/unknown tool", executed, beforeCalls, afterCalls)
	}
	if len(fake.calls) != 2 || result.StopReason != StopFinal || result.Steps != 2 {
		t.Fatalf("calls=%d result=%+v", len(fake.calls), result)
	}
	toolMsgs := toolMessages(result.Messages)
	if len(toolMsgs) != 2 ||
		toolMsgs[0].ToolCallID != "c-bad" || !strings.HasPrefix(toolMsgs[0].Content, "Error: ") || !strings.Contains(toolMsgs[0].Content, "JSON") ||
		toolMsgs[1].ToolCallID != "c-missing" || !strings.Contains(toolMsgs[1].Content, "неизвестный инструмент") {
		t.Errorf("tool messages = %+v", toolMsgs)
	}
	var starts, results int
	for _, e := range events {
		switch e.Type {
		case EventToolStart:
			starts++
		case EventToolResult:
			results++
		}
	}
	if starts != 2 || results != 2 {
		t.Errorf("events: tool_start=%d tool_result=%d, want 2/2", starts, results)
	}
}

// Известное ограничение: Registry.Execute не возвращает error, а кодирует ошибки префиксом "Error: ",
// поэтому AfterToolCall.isError — эвристика по префиксу (успешный тул с таким текстом получит true).
func TestRunAgentAfterToolCallIsErrorHeuristic(t *testing.T) {
	t.Parallel()
	registry := tools.NewRegistry()
	_ = registry.Register(tools.Tool{
		Name: "text_error_tool",
		Execute: func(_ context.Context, _ map[string]any, _ tools.ToolContext) (string, error) {
			return "Error: textual failure", nil
		},
	})
	_ = registry.Register(tools.Tool{
		Name: "ok_tool",
		Execute: func(_ context.Context, _ map[string]any, _ tools.ToolContext) (string, error) {
			return "ok-out", nil
		},
	})
	fake := &queueFakeLLM{steps: []queueStep{
		{calls: []llm.ToolCall{hookCall("c1", "text_error_tool", `{}`), hookCall("c2", "ok_tool", `{}`)}},
		{text: "final"},
	}}
	seen := map[string]bool{}
	_, err := RunAgent(context.Background(), RunAgentOptions{
		Role:          RoleWorker,
		LLM:           fake,
		Registry:      registry,
		SystemPrompt:  "sys",
		MaxSteps:      5,
		ToolExecution: "sequential",
		AfterToolCall: func(_ context.Context, call ToolCallInfo, res string, isError bool) (string, bool) {
			seen[call.Name] = isError
			return res, false
		},
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if !seen["text_error_tool"] {
		t.Error(`успешный результат с префиксом "Error:" должен давать isError=true (документированная эвристика)`)
	}
	if seen["ok_tool"] {
		t.Error("обычный результат должен давать isError=false")
	}
}

// terminate — OR подсказок BeforeToolCall и AfterToolCall: terminate=true из Before без block
// завершает ход, даже если AfterToolCall вернул terminate=false.
func TestRunAgentTerminateOrBeforeAndAfter(t *testing.T) {
	t.Parallel()
	registry := tools.NewRegistry()
	executed := 0
	registerEcho(registry, "echo_tool", "", &executed)
	fake := &queueFakeLLM{steps: []queueStep{
		{calls: []llm.ToolCall{hookCall("c1", "echo_tool", `{}`)}},
		{text: "must not run"},
	}}
	var events []AgentEvent
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		Registry:     registry,
		SystemPrompt: "sys",
		MaxSteps:     5,
		OnEvent:      func(e AgentEvent) { events = append(events, e) },
		BeforeToolCall: func(_ context.Context, _ ToolCallInfo, _ tools.ToolContext) (bool, string, bool) {
			return false, "", true
		},
		AfterToolCall: func(_ context.Context, _ ToolCallInfo, res string, _ bool) (string, bool) {
			return res, false
		},
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if executed != 1 {
		t.Errorf("tool executed %d times, want 1", executed)
	}
	if len(fake.calls) != 1 || result.StopReason != StopFinal || result.Steps != 1 {
		t.Fatalf("OR terminate: calls=%d result=%+v", len(fake.calls), result)
	}
	last := events[len(events)-1]
	if last.Type != EventDone || last.StopReason != StopFinal || last.Steps != 1 {
		t.Errorf("last event = %+v", last)
	}
}
