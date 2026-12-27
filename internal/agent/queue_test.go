package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"ares/internal/llm"
	"ares/internal/tools"
)

type queueStep struct {
	text  string
	calls []llm.ToolCall
	after func()
}

type queueFakeLLM struct {
	steps []queueStep
	calls [][]llm.Message
}

func (f *queueFakeLLM) Chat(_ context.Context, messages []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	idx := len(f.calls)
	f.calls = append(f.calls, append([]llm.Message(nil), messages...))
	if idx >= len(f.steps) {
		idx = len(f.steps) - 1
	}
	step := f.steps[idx]
	if step.after != nil {
		step.after()
	}
	msg := llm.Message{Role: "assistant", Content: step.text, ToolCalls: step.calls}
	return &llm.ChatResponse{Message: msg, FinishReason: "stop"}, nil
}

func echoRegistry() *tools.Registry {
	registry := tools.NewRegistry()
	_ = registry.Register(tools.Tool{
		Name:       "echo_tool",
		Parameters: json.RawMessage(`{"type":"object","properties":{}}`),
		Execute: func(_ context.Context, _ map[string]any, _ tools.ToolContext) (string, error) {
			return "echo-ok", nil
		},
	})
	return registry
}

func echoCall(id string) llm.ToolCall {
	return llm.ToolCall{ID: id, Type: "function", Function: llm.FunctionCall{Name: "echo_tool", Arguments: `{}`}}
}

func lastUserContent(messages []llm.Message) string {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == "user" {
			return messages[i].Content
		}
	}
	return ""
}

func TestMessageQueueBasics(t *testing.T) {
	t.Parallel()
	var nilQueue *MessageQueue
	nilQueue.Steer("x")
	nilQueue.FollowUp("y")
	nilQueue.Clear()
	if s, f := nilQueue.Pending(); s != 0 || f != 0 {
		t.Fatalf("nil queue pending = %d, %d", s, f)
	}
	if nilQueue.takeSteering() != nil || nilQueue.takeFollowUp() != nil {
		t.Fatal("nil queue take must be nil")
	}
	if nilQueue.Drain() != nil {
		t.Fatal("nil queue Drain must be nil")
	}

	q := NewMessageQueue()
	q.Steer("   ")
	q.Steer("\t\n")
	q.FollowUp("")
	q.FollowUp("  ")
	if s, f := q.Pending(); s != 0 || f != 0 {
		t.Fatalf("whitespace not ignored: pending = %d, %d", s, f)
	}
	q.Steer("s1")
	q.Steer("s2")
	q.FollowUp("f1")
	q.FollowUp("f2")
	if s, f := q.Pending(); s != 2 || f != 2 {
		t.Fatalf("pending = %d, %d", s, f)
	}
	if got := q.takeSteering(); len(got) != 2 || got[0] != "s1" || got[1] != "s2" {
		t.Fatalf("takeSteering = %v", got)
	}
	if s, f := q.Pending(); s != 0 || f != 2 {
		t.Fatalf("after takeSteering pending = %d, %d", s, f)
	}
	if got := q.takeFollowUp(); len(got) != 2 || got[0] != "f1" || got[1] != "f2" {
		t.Fatalf("takeFollowUp = %v", got)
	}
	q.Steer("x")
	q.FollowUp("y")
	q.Clear()
	if s, f := q.Pending(); s != 0 || f != 0 {
		t.Fatalf("after Clear pending = %d, %d", s, f)
	}

	// Drain: steering первым, затем follow-up, FIFO внутри каждой очереди; очереди очищаются.
	q.Steer("a")
	q.FollowUp("b")
	q.Steer("c")
	if got := q.Drain(); len(got) != 3 || got[0] != "a" || got[1] != "c" || got[2] != "b" {
		t.Fatalf("Drain = %v", got)
	}
	if s, f := q.Pending(); s != 0 || f != 0 {
		t.Fatalf("after Drain pending = %d, %d", s, f)
	}
	if got := q.Drain(); len(got) != 0 {
		t.Fatalf("second Drain = %v", got)
	}
}

func TestRunAgentSteerWithoutToolCalls(t *testing.T) {
	t.Parallel()
	q := NewMessageQueue()
	fake := &queueFakeLLM{steps: []queueStep{
		{text: "first", after: func() { q.Steer("change of plan") }},
		{text: "second"},
	}}
	var persisted []llm.Message
	var events []AgentEvent
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		SystemPrompt: "sys",
		MaxSteps:     5,
		Queue:        q,
		OnMessage:    func(m llm.Message) error { persisted = append(persisted, m); return nil },
		OnEvent:      func(e AgentEvent) { events = append(events, e) },
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if len(fake.calls) != 2 {
		t.Fatalf("calls = %d, want 2", len(fake.calls))
	}
	if got := lastUserContent(fake.calls[1]); got != "change of plan" {
		t.Fatalf("second call last user = %q", got)
	}
	if result.StopReason != StopFinal || result.Steps != 2 {
		t.Fatalf("result = %+v", result)
	}
	gotRoles := make([]string, 0, len(result.Messages))
	for _, m := range result.Messages {
		gotRoles = append(gotRoles, m.Role+":"+m.Content)
	}
	wantRoles := []string{"user:hi", "assistant:first", "user:change of plan", "assistant:second"}
	if strings.Join(gotRoles, "|") != strings.Join(wantRoles, "|") {
		t.Fatalf("result.Messages = %v, want %v", gotRoles, wantRoles)
	}
	foundPersisted := false
	for _, m := range persisted {
		if m.Role == "user" && m.Content == "change of plan" {
			foundPersisted = true
		}
	}
	if !foundPersisted {
		t.Fatalf("steer message not persisted: %+v", persisted)
	}
	for _, e := range events {
		if e.Type == EventDone && (e.StopReason != StopFinal || e.Steps != 2) {
			t.Fatalf("done event = %+v", e)
		}
	}
}

func TestRunAgentFollowUp(t *testing.T) {
	t.Parallel()
	q := NewMessageQueue()
	fake := &queueFakeLLM{steps: []queueStep{
		{text: "first", after: func() { q.FollowUp("and summarize") }},
		{text: "summary"},
	}}
	var persisted []llm.Message
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		SystemPrompt: "sys",
		MaxSteps:     5,
		Queue:        q,
		OnMessage:    func(m llm.Message) error { persisted = append(persisted, m); return nil },
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if len(fake.calls) != 2 {
		t.Fatalf("calls = %d, want 2", len(fake.calls))
	}
	if got := lastUserContent(fake.calls[1]); got != "and summarize" {
		t.Fatalf("second call last user = %q", got)
	}
	if result.StopReason != StopFinal || result.Steps != 2 {
		t.Fatalf("result = %+v", result)
	}
	found := false
	for _, m := range persisted {
		if m.Role == "user" && m.Content == "and summarize" {
			found = true
		}
	}
	if !found {
		t.Fatalf("follow-up not persisted: %+v", persisted)
	}
}

func TestRunAgentSteerAfterToolCalls(t *testing.T) {
	t.Parallel()
	q := NewMessageQueue()
	fake := &queueFakeLLM{steps: []queueStep{
		{text: "calling", calls: []llm.ToolCall{echoCall("c1")}, after: func() {
			q.Steer("steer after tool")
			q.FollowUp("not yet")
		}},
		{text: "final"},
	}}
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		Registry:     echoRegistry(),
		SystemPrompt: "sys",
		MaxSteps:     5,
		Queue:        q,
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if len(fake.calls) != 3 {
		t.Fatalf("calls = %d, want 3", len(fake.calls))
	}
	msgs := fake.calls[1]
	// ... assistant(tool_calls), tool, injected steer
	toolIdx, steerIdx := -1, -1
	for i, m := range msgs {
		if m.Role == "tool" && m.ToolCallID == "c1" {
			toolIdx = i
		}
		if m.Role == "user" && m.Content == "steer after tool" {
			steerIdx = i
		}
	}
	if toolIdx < 0 || steerIdx < 0 || steerIdx <= toolIdx {
		t.Fatalf("order wrong: %+v", msgs)
	}
	for _, m := range msgs {
		if m.Role == "user" && m.Content == "not yet" {
			t.Fatal("follow-up injected while steering/tools were active")
		}
	}
	// Follow-up приходит только после финального ответа (третий вызов LLM).
	if got := lastUserContent(fake.calls[2]); got != "not yet" {
		t.Fatalf("third call last user = %q", got)
	}
	if result.StopReason != StopFinal || result.Steps != 3 {
		t.Fatalf("result = %+v", result)
	}
}

func TestRunAgentQueueRedaction(t *testing.T) {
	t.Setenv("AI_API_KEY", "sk-queue-secret-999")
	q := NewMessageQueue()
	fake := &queueFakeLLM{steps: []queueStep{
		{text: "first", after: func() { q.Steer("use sk-queue-secret-999 please") }},
		{text: "second"},
	}}
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		SystemPrompt: "sys",
		MaxSteps:     5,
		Queue:        q,
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if len(fake.calls) != 2 {
		t.Fatalf("calls = %d, want 2", len(fake.calls))
	}
	if got := lastUserContent(fake.calls[1]); got != "use *** please" {
		t.Fatalf("second call last user = %q", got)
	}
	for _, m := range result.Messages {
		if strings.Contains(m.Content, "sk-queue-secret-999") {
			t.Fatalf("secret leaked into %+v", m)
		}
	}
}

func TestRunAgentQueueIgnoredWhitespaceAndNil(t *testing.T) {
	t.Parallel()
	q := NewMessageQueue()
	q.Steer("  \t")
	q.FollowUp("\n")
	fake := &queueFakeLLM{steps: []queueStep{{text: "only"}}}
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		SystemPrompt: "sys",
		MaxSteps:     5,
		Queue:        q,
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if len(fake.calls) != 1 || result.StopReason != StopFinal || result.Steps != 1 {
		t.Fatalf("calls=%d result=%+v", len(fake.calls), result)
	}

	// nil Queue — прежнее поведение.
	fakeNil := &queueFakeLLM{steps: []queueStep{{text: "only"}}}
	result, err = RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fakeNil,
		SystemPrompt: "sys",
		MaxSteps:     5,
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent nil queue: %v", err)
	}
	if len(fakeNil.calls) != 1 || result.StopReason != StopFinal || result.Steps != 1 {
		t.Fatalf("nil queue calls=%d result=%+v", len(fakeNil.calls), result)
	}
}

func TestRunAgentQueueMaxStepsHonored(t *testing.T) {
	t.Parallel()
	q := NewMessageQueue()
	fake := &queueFakeLLM{steps: []queueStep{
		{text: "first", after: func() { q.FollowUp("again") }},
		{text: "second", after: func() { q.FollowUp("again") }},
		{text: "third", after: func() { q.FollowUp("again") }},
	}}
	var events []AgentEvent
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		SystemPrompt: "sys",
		MaxSteps:     3,
		Queue:        q,
		OnEvent:      func(e AgentEvent) { events = append(events, e) },
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if len(fake.calls) != 3 || result.StopReason != StopMaxSteps || result.Steps != 3 {
		t.Fatalf("calls=%d result=%+v", len(fake.calls), result)
	}
	last := events[len(events)-1]
	if last.Type != EventDone || last.StopReason != StopMaxSteps {
		t.Fatalf("last event = %+v", last)
	}
}
