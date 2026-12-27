package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	"ares/internal/llm"
	"ares/internal/tools"
)

func TestPrepareRequestCalledAndReplacesMessages(t *testing.T) {
	t.Parallel()
	fake := &fakeRetryLLM{steps: []fakeRetryStep{
		{text: "calling", calls: []llm.ToolCall{echoCall("c1")}},
		{text: "done"},
	}}
	var seen [][]llm.Message
	prepareCalls := 0
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		Registry:     echoRegistry(),
		SystemPrompt: "sys",
		MaxSteps:     5,
		PrepareRequest: func(_ context.Context, messages []llm.Message) ([]llm.Message, error) {
			seen = append(seen, append([]llm.Message(nil), messages...))
			prepareCalls++
			if prepareCalls == 1 {
				return []llm.Message{{Role: "user", Content: "replaced"}}, nil
			}
			return nil, nil
		},
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if result.StopReason != StopFinal || result.Steps != 2 {
		t.Fatalf("result = %+v", result)
	}
	if prepareCalls != 2 || len(seen) != 2 {
		t.Fatalf("prepareCalls=%d seen=%d, want 2", prepareCalls, len(seen))
	}
	if len(seen[0]) != 2 || seen[0][0].Role != "system" || seen[0][0].Content != "sys" || seen[0][1].Role != "user" || seen[0][1].Content != "hi" {
		t.Fatalf("first prepare messages = %+v", seen[0])
	}
	if len(fake.calls) != 2 {
		t.Fatalf("LLM calls = %d, want 2", len(fake.calls))
	}
	if len(fake.calls[0]) != 1 || fake.calls[0][0].Role != "user" || fake.calls[0][0].Content != "replaced" {
		t.Fatalf("first LLM call = %+v, want [user replaced]", fake.calls[0])
	}
	// Второй вызов хука видит заменённую историю + assistant(tool_calls) + tool.
	second := seen[1]
	if len(second) != 3 || second[0].Content != "replaced" || second[1].Role != "assistant" || len(second[1].ToolCalls) != 1 || second[2].Role != "tool" {
		t.Fatalf("second prepare messages = %+v", second)
	}
	if len(fake.calls[1]) != len(second) || fake.calls[1][0].Content != "replaced" {
		t.Fatalf("second LLM call = %+v, want prepare messages", fake.calls[1])
	}
}

func TestPrepareRequestCalledAgainAfterOverflowRecovery(t *testing.T) {
	t.Parallel()
	fake := &fakeRetryLLM{steps: []fakeRetryStep{
		{err: overflowErr()},
		{text: "final"},
	}}
	var seen [][]llm.Message
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		SystemPrompt: "sys",
		History:      []llm.Message{{Role: "user", Content: "old"}, {Role: "assistant", Content: "old answer"}},
		MaxSteps:     3,
		RecoverOverflow: func(_ context.Context) ([]llm.Message, error) {
			return []llm.Message{{Role: "user", Content: "summary"}}, nil
		},
		PrepareRequest: func(_ context.Context, messages []llm.Message) ([]llm.Message, error) {
			seen = append(seen, append([]llm.Message(nil), messages...))
			return nil, nil
		},
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if result.StopReason != StopFinal || result.Steps != 1 {
		t.Fatalf("result = %+v", result)
	}
	if len(fake.calls) != 2 || len(seen) != 2 {
		t.Fatalf("LLM calls=%d prepareCalls=%d, want 2 and 2", len(fake.calls), len(seen))
	}
	after := seen[1]
	if len(after) != 2 || after[0].Role != "system" || after[0].Content != "sys" || after[1].Role != "user" || after[1].Content != "summary" {
		t.Fatalf("prepare after recovery = %+v, want [system]+replacement", after)
	}
}

func TestPrepareRequestNotRepeatedAfterNilOverflowRecovery(t *testing.T) {
	t.Parallel()
	fake := &fakeRetryLLM{steps: []fakeRetryStep{
		{err: overflowErr()},
		{text: "final"},
	}}
	var seen [][]llm.Message
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		SystemPrompt: "sys",
		History:      []llm.Message{{Role: "user", Content: "old"}, {Role: "assistant", Content: "old answer"}},
		MaxSteps:     3,
		RecoverOverflow: func(_ context.Context) ([]llm.Message, error) {
			return nil, nil
		},
		PrepareRequest: func(_ context.Context, messages []llm.Message) ([]llm.Message, error) {
			seen = append(seen, append([]llm.Message(nil), messages...))
			return nil, nil
		},
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if result.StopReason != StopFinal || result.Steps != 1 {
		t.Fatalf("result = %+v", result)
	}
	if len(fake.calls) != 2 || len(seen) != 1 {
		t.Fatalf("LLM calls=%d prepareCalls=%d, want 2 and 1", len(fake.calls), len(seen))
	}
	if len(fake.calls[1]) != 4 || fake.calls[1][0].Role != "system" || fake.calls[1][1].Content != "old" ||
		fake.calls[1][2].Content != "old answer" || fake.calls[1][3].Role != "user" || fake.calls[1][3].Content != "hi" {
		t.Fatalf("second LLM call = %+v, want unchanged history", fake.calls[1])
	}
	if len(fake.calls[1]) != len(fake.calls[0]) {
		t.Fatalf("re-call messages changed: %+v vs %+v", fake.calls[0], fake.calls[1])
	}
}

func TestPrepareRequestError(t *testing.T) {
	t.Setenv("AI_API_KEY", "sk-prep-secret-1")
	fake := &fakeRetryLLM{steps: []fakeRetryStep{{text: "never"}}}
	var events []AgentEvent
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		SystemPrompt: "sys",
		MaxSteps:     3,
		OnEvent:      func(e AgentEvent) { events = append(events, e) },
		PrepareRequest: func(_ context.Context, _ []llm.Message) ([]llm.Message, error) {
			return nil, errors.New("prepare failed sk-prep-secret-1")
		},
	}, "hi")
	if err == nil || result != nil {
		t.Fatalf("result=%+v err=%v, want nil and error", result, err)
	}
	if len(fake.calls) != 0 {
		t.Fatalf("LLM calls = %d, want 0", len(fake.calls))
	}
	errs := collectEvents(events, EventError)
	if len(errs) != 1 || !strings.Contains(errs[0].Message, "prepare failed") || strings.Contains(errs[0].Message, "sk-prep-secret-1") {
		t.Fatalf("error events = %+v", errs)
	}
}

func TestPrepareRequestSeesInjectedSteering(t *testing.T) {
	t.Parallel()
	q := NewMessageQueue()
	q.Steer("steer-msg")
	fake := &fakeRetryLLM{steps: []fakeRetryStep{{text: "first"}, {text: "second"}}}
	var seen [][]llm.Message
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		SystemPrompt: "sys",
		MaxSteps:     5,
		Queue:        q,
		PrepareRequest: func(_ context.Context, messages []llm.Message) ([]llm.Message, error) {
			seen = append(seen, append([]llm.Message(nil), messages...))
			return nil, nil
		},
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if result.StopReason != StopFinal || result.Steps != 2 {
		t.Fatalf("result = %+v", result)
	}
	if len(seen) != 2 {
		t.Fatalf("prepareCalls = %d, want 2", len(seen))
	}
	for _, m := range seen[0] {
		if m.Role == "user" && m.Content == "steer-msg" {
			t.Fatal("steering visible to PrepareRequest before queue injection")
		}
	}
	if len(seen[1]) != 4 || seen[1][2].Role != "assistant" || seen[1][2].Content != "first" || seen[1][3].Role != "user" || seen[1][3].Content != "steer-msg" {
		t.Fatalf("second prepare messages = %+v, want steering after assistant", seen[1])
	}
}

func TestFinishTurnEndOnFinalAnswer(t *testing.T) {
	t.Parallel()
	q := NewMessageQueue()
	q.Steer("pending-steer")
	q.FollowUp("pending-follow")
	fake := &fakeRetryLLM{steps: []fakeRetryStep{{text: "final"}}}
	var finished []llm.Message
	var summaries [][]ToolResultSummary
	finishCalls := 0
	var events []AgentEvent
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		SystemPrompt: "sys",
		MaxSteps:     5,
		Queue:        q,
		OnEvent:      func(e AgentEvent) { events = append(events, e) },
		FinishTurn: func(_ context.Context, message llm.Message, toolResults []ToolResultSummary) (string, error) {
			finishCalls++
			finished = append(finished, message)
			summaries = append(summaries, toolResults)
			return "  END  ", nil
		},
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if len(fake.calls) != 1 || finishCalls != 1 {
		t.Fatalf("LLM calls=%d finishCalls=%d, want 1 and 1", len(fake.calls), finishCalls)
	}
	if result.StopReason != StopFinal || result.Steps != 1 {
		t.Fatalf("result = %+v", result)
	}
	if len(finished) != 1 || finished[0].Role != "assistant" || finished[0].Content != "final" || len(summaries[0]) != 0 {
		t.Fatalf("finish message=%+v summaries=%+v", finished, summaries)
	}
	if s, f := q.Pending(); s != 1 || f != 1 {
		t.Fatalf("pending after end = %d, %d, want 1, 1", s, f)
	}
	done := collectEvents(events, EventDone)
	if len(done) != 1 || done[0].StopReason != StopFinal || done[0].Steps != 1 {
		t.Fatalf("done events = %+v", done)
	}
}

func TestFinishTurnEndOnToolCallTurn(t *testing.T) {
	t.Parallel()
	fake := &fakeRetryLLM{steps: []fakeRetryStep{
		{text: "calling", calls: []llm.ToolCall{echoCall("c1")}},
		{text: "must not run"},
	}}
	var summaries []ToolResultSummary
	finishCalls := 0
	var events []AgentEvent
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		Registry:     echoRegistry(),
		SystemPrompt: "sys",
		MaxSteps:     5,
		OnEvent:      func(e AgentEvent) { events = append(events, e) },
		FinishTurn: func(_ context.Context, _ llm.Message, toolResults []ToolResultSummary) (string, error) {
			finishCalls++
			summaries = append([]ToolResultSummary(nil), toolResults...)
			return "end", nil
		},
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if len(fake.calls) != 1 || finishCalls != 1 {
		t.Fatalf("LLM calls=%d finishCalls=%d, want 1 and 1", len(fake.calls), finishCalls)
	}
	if result.StopReason != StopFinal || result.Steps != 1 {
		t.Fatalf("result = %+v", result)
	}
	if len(summaries) != 1 || summaries[0] != (ToolResultSummary{CallID: "c1", Name: "echo_tool", Result: "echo-ok", IsError: false}) {
		t.Fatalf("summaries = %+v", summaries)
	}
	if len(result.Messages) != 3 || result.Messages[2].Role != "tool" || result.Messages[2].Content != "echo-ok" {
		t.Fatalf("result.Messages = %+v", result.Messages)
	}
	if len(collectEvents(events, EventToolResult)) != 1 {
		t.Fatal("tool_result event missing")
	}
	done := collectEvents(events, EventDone)
	if len(done) != 1 || done[0].StopReason != StopFinal {
		t.Fatalf("done events = %+v", done)
	}
}

func TestFinishTurnContinueOnFinalAnswerNoQueues(t *testing.T) {
	t.Parallel()
	fake := &fakeRetryLLM{steps: []fakeRetryStep{{text: "first"}, {text: "second"}}}
	finishCalls := 0
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		SystemPrompt: "sys",
		MaxSteps:     5,
		FinishTurn: func(_ context.Context, _ llm.Message, _ []ToolResultSummary) (string, error) {
			finishCalls++
			if finishCalls == 1 {
				return " Continue ", nil
			}
			return "", nil
		},
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if len(fake.calls) != 2 || finishCalls != 2 {
		t.Fatalf("LLM calls=%d finishCalls=%d, want 2 and 2", len(fake.calls), finishCalls)
	}
	if result.StopReason != StopFinal || result.Steps != 2 {
		t.Fatalf("result = %+v", result)
	}
	second := fake.calls[1]
	if len(second) != 3 || second[2].Role != "assistant" || second[2].Content != "first" {
		t.Fatalf("second LLM call = %+v, want history + assistant first", second)
	}
	if users := userContents(second); len(users) != 1 || users[0] != "hi" {
		t.Fatalf("second LLM call users = %v, want [hi]", users)
	}
}

func TestFinishTurnContinueWithToolCallsNoExtraRequest(t *testing.T) {
	t.Parallel()
	fake := &fakeRetryLLM{steps: []fakeRetryStep{
		{text: "calling", calls: []llm.ToolCall{echoCall("c1")}},
		{text: "final"},
	}}
	finishCalls := 0
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		Registry:     echoRegistry(),
		SystemPrompt: "sys",
		MaxSteps:     5,
		FinishTurn: func(_ context.Context, _ llm.Message, _ []ToolResultSummary) (string, error) {
			finishCalls++
			if finishCalls == 1 {
				return "continue", nil
			}
			return "", nil
		},
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if len(fake.calls) != 2 || finishCalls != 2 {
		t.Fatalf("LLM calls=%d finishCalls=%d, want 2 and 2", len(fake.calls), finishCalls)
	}
	if result.StopReason != StopFinal || result.Steps != 2 {
		t.Fatalf("result = %+v", result)
	}
	second := fake.calls[1]
	if len(second) != 4 || second[2].Role != "assistant" || second[3].Role != "tool" || second[3].Content != "echo-ok" {
		t.Fatalf("second LLM call = %+v", second)
	}
	if users := userContents(second); len(users) != 1 {
		t.Fatalf("second LLM call users = %v, want only hi", users)
	}
}

func TestFinishTurnSummariesRedactedAndBlocked(t *testing.T) {
	t.Setenv("AI_API_KEY", "sk-hook-secret-7")
	fake := &fakeRetryLLM{steps: []fakeRetryStep{
		{text: "final sk-hook-secret-7", calls: []llm.ToolCall{
			echoCall("c1"),
			echoCall("c2"),
			{ID: "c3", Type: "function", Function: llm.FunctionCall{Name: "missing_tool", Arguments: "{}"}},
		}},
		{text: "never"},
	}}
	var message llm.Message
	var summaries []ToolResultSummary
	finishCalls := 0
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		Registry:     echoRegistry(),
		SystemPrompt: "sys",
		MaxSteps:     5,
		BeforeToolCall: func(_ context.Context, call ToolCallInfo, _ tools.ToolContext) (bool, string, bool) {
			if call.ID == "c2" {
				return true, "blocked sk-hook-secret-7", false
			}
			return false, "", false
		},
		FinishTurn: func(_ context.Context, m llm.Message, toolResults []ToolResultSummary) (string, error) {
			finishCalls++
			message = m
			summaries = append([]ToolResultSummary(nil), toolResults...)
			return "end", nil
		},
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if finishCalls != 1 || result.StopReason != StopFinal || result.Steps != 1 {
		t.Fatalf("finishCalls=%d result=%+v", finishCalls, result)
	}
	if message.Content != "final ***" {
		t.Fatalf("finish message content = %q, want redacted", message.Content)
	}
	if len(summaries) != 3 {
		t.Fatalf("summaries = %+v", summaries)
	}
	if summaries[0] != (ToolResultSummary{CallID: "c1", Name: "echo_tool", Result: "echo-ok", IsError: false}) {
		t.Fatalf("summary[0] = %+v", summaries[0])
	}
	if summaries[1].CallID != "c2" || summaries[1].Name != "echo_tool" || !summaries[1].IsError || summaries[1].Result != "Error: Blocked: blocked ***" {
		t.Fatalf("summary[1] = %+v", summaries[1])
	}
	if summaries[2].CallID != "c3" || summaries[2].Name != "missing_tool" || !summaries[2].IsError || !strings.HasPrefix(summaries[2].Result, "Error:") {
		t.Fatalf("summary[2] = %+v", summaries[2])
	}
	for _, s := range summaries {
		if strings.Contains(s.Result, "sk-hook-secret-7") {
			t.Fatalf("secret leaked in summary %+v", s)
		}
	}
}

func TestFinishTurnError(t *testing.T) {
	t.Setenv("AI_API_KEY", "sk-fin-secret-8")
	fake := &fakeRetryLLM{steps: []fakeRetryStep{{text: "final"}}}
	var events []AgentEvent
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		SystemPrompt: "sys",
		MaxSteps:     3,
		OnEvent:      func(e AgentEvent) { events = append(events, e) },
		FinishTurn: func(_ context.Context, _ llm.Message, _ []ToolResultSummary) (string, error) {
			return "", errors.New("finish failed sk-fin-secret-8")
		},
	}, "hi")
	if err == nil || result != nil {
		t.Fatalf("result=%+v err=%v, want nil and error", result, err)
	}
	if len(fake.calls) != 1 {
		t.Fatalf("LLM calls = %d, want 1", len(fake.calls))
	}
	errs := collectEvents(events, EventError)
	if len(errs) != 1 || !strings.Contains(errs[0].Message, "finish failed") || strings.Contains(errs[0].Message, "sk-fin-secret-8") {
		t.Fatalf("error events = %+v", errs)
	}
}

func TestFinishTurnSkippedOnChatError(t *testing.T) {
	t.Parallel()
	fake := &fakeRetryLLM{steps: []fakeRetryStep{{err: errors.New("LLM: HTTP 401 unauthorized")}}}
	finishCalls := 0
	var events []AgentEvent
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		SystemPrompt: "sys",
		MaxSteps:     3,
		OnEvent:      func(e AgentEvent) { events = append(events, e) },
		FinishTurn: func(_ context.Context, _ llm.Message, _ []ToolResultSummary) (string, error) {
			finishCalls++
			return "", nil
		},
	}, "hi")
	if err == nil || result != nil {
		t.Fatalf("result=%+v err=%v, want nil and error", result, err)
	}
	if finishCalls != 0 {
		t.Fatalf("finishCalls = %d, want 0", finishCalls)
	}
	if len(collectEvents(events, EventError)) != 1 {
		t.Fatalf("error events = %+v", events)
	}
	if len(collectEvents(events, EventRetry)) != 0 {
		t.Fatal("non-transient error must not retry")
	}
}

func TestFinishTurnSkippedOnTerminatedBatch(t *testing.T) {
	t.Parallel()
	fake := &fakeRetryLLM{steps: []fakeRetryStep{
		{text: "calling", calls: []llm.ToolCall{echoCall("c1")}},
		{text: "never"},
	}}
	finishCalls := 0
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		Registry:     echoRegistry(),
		SystemPrompt: "sys",
		MaxSteps:     5,
		AfterToolCall: func(_ context.Context, _ ToolCallInfo, _ string, _ bool) (string, bool) {
			return "ok", true
		},
		FinishTurn: func(_ context.Context, _ llm.Message, _ []ToolResultSummary) (string, error) {
			finishCalls++
			return "", nil
		},
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if len(fake.calls) != 1 || finishCalls != 0 {
		t.Fatalf("LLM calls=%d finishCalls=%d, want 1 and 0", len(fake.calls), finishCalls)
	}
	if result.StopReason != StopFinal || result.Steps != 1 {
		t.Fatalf("result = %+v", result)
	}
	if len(result.Messages) != 3 || result.Messages[2].Content != "ok" {
		t.Fatalf("result.Messages = %+v", result.Messages)
	}
}
