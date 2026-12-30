package agent

import (
	"context"
	"errors"
	"testing"
	"time"

	"ares/internal/llm"
	"ares/internal/tools"
)

type fbFakeLLM struct {
	name   string
	calls  int
	chat   func(call int, messages []llm.Message) (*llm.ChatResponse, error)
	stream func(call int, onDelta func(llm.StreamDelta)) (*llm.ChatResponse, error)
}

func (f *fbFakeLLM) Chat(_ context.Context, messages []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	f.calls++
	if f.chat != nil {
		return f.chat(f.calls, messages)
	}
	return nil, errors.New("no chat script")
}

func (f *fbFakeLLM) ChatStream(_ context.Context, messages []llm.Message, _ llm.ChatOptions, onDelta func(llm.StreamDelta)) (*llm.ChatResponse, error) {
	f.calls++
	if f.stream != nil {
		return f.stream(f.calls, onDelta)
	}
	if f.chat != nil {
		return f.chat(f.calls, messages)
	}
	return nil, errors.New("no stream script")
}

func fbOK(text string) *llm.ChatResponse {
	return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: text}, FinishReason: "stop"}
}

func fbErr(status int, msg string) (*llm.ChatResponse, error) {
	return nil, llm.NewHTTPError(status, msg, 0)
}

func fbOptions(primary LlmLike, fallbacks []FallbackLLM) RunAgentOptions {
	return RunAgentOptions{
		Role:       RoleOrchestrator,
		Lang:       "en",
		LLM:        primary,
		Fallbacks:  fallbacks,
		MaxRetries: 2,
		RetryDelay: time.Millisecond,
	}
}

func TestRunAgentFallbackAfterPrimaryFailure(t *testing.T) {
	primary := &fbFakeLLM{name: "primary", chat: func(call int, msgs []llm.Message) (*llm.ChatResponse, error) {
		return fbErr(503, "LLM: HTTP 503 Service Unavailable: down")
	}}
	fb1 := &fbFakeLLM{name: "fb1", chat: func(call int, msgs []llm.Message) (*llm.ChatResponse, error) {
		return fbOK("fallback answer"), nil
	}}
	var events []AgentEvent
	var msgs []llm.Message
	var usage []llm.UsageRecord
	opts := fbOptions(primary, []FallbackLLM{{
		Provider: "openai", Model: "fb-model", ReasoningEffort: "low", Label: "alibaba/fb-model", LLM: fb1,
	}})
	opts.OnEvent = func(e AgentEvent) { events = append(events, e) }
	opts.OnMessage = func(m llm.Message) error { msgs = append(msgs, m); return nil }
	opts.OnUsage = func(r llm.UsageRecord) { usage = append(usage, r) }
	res, err := RunAgent(context.Background(), opts, "do task")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if res.StopReason != StopFinal {
		t.Errorf("StopReason = %q", res.StopReason)
	}
	if primary.calls != 3 {
		t.Errorf("primary calls = %d, want 3 (1 + 2 retries)", primary.calls)
	}
	if fb1.calls != 1 {
		t.Errorf("fallback calls = %d, want 1", fb1.calls)
	}
	if len(msgs) != 2 || msgs[0].Role != "user" || msgs[1].Role != "assistant" || msgs[1].Content != "fallback answer" {
		t.Errorf("messages = %+v, want one user + one fallback assistant", msgs)
	}
	fallbackEvents := 0
	for _, e := range events {
		if e.Type == EventFallback {
			fallbackEvents++
			if e.Message != "alibaba/fb-model" || !e.OK {
				t.Errorf("fallback event = %+v", e)
			}
		}
	}
	if fallbackEvents != 1 {
		t.Errorf("EventFallback count = %d, want 1 (events=%+v)", fallbackEvents, events)
	}
	var lastLLMUsage *llm.UsageRecord
	for i := range usage {
		if usage[i].Kind == "" {
			lastLLMUsage = &usage[i]
		}
	}
	if lastLLMUsage == nil || lastLLMUsage.Model != "fb-model" || lastLLMUsage.Provider != "openai" || lastLLMUsage.ReasoningEffort != "low" {
		t.Errorf("last LLM usage = %+v, want fallback model/provider/effort", lastLLMUsage)
	}
}

func TestRunAgentFallbackSticksForLaterSteps(t *testing.T) {
	primary := &fbFakeLLM{name: "primary", chat: func(call int, msgs []llm.Message) (*llm.ChatResponse, error) {
		return fbErr(503, "LLM: HTTP 503 Service Unavailable: down")
	}}
	fb1 := &fbFakeLLM{name: "fb1", chat: func(call int, msgs []llm.Message) (*llm.ChatResponse, error) {
		if call == 1 {
			msg := llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{{
				ID: "c1", Type: "function", Function: llm.FunctionCall{Name: "echo", Arguments: "{}"},
			}}}
			return &llm.ChatResponse{Message: msg, FinishReason: "tool_calls"}, nil
		}
		return fbOK("done via fallback"), nil
	}}
	reg := tools.NewRegistry()
	if err := reg.Register(tools.Tool{
		Name: "echo", Description: "echo", Parameters: []byte(`{"type":"object"}`),
		Execute: func(context.Context, map[string]any, tools.ToolContext) (string, error) { return "tool-ok", nil },
	}); err != nil {
		t.Fatal(err)
	}
	var events []AgentEvent
	opts := fbOptions(primary, []FallbackLLM{{Provider: "openai", Model: "fb-model", Label: "alibaba/fb-model", LLM: fb1}})
	opts.MaxRetries = 1
	opts.Registry = reg
	opts.MaxSteps = 5
	opts.OnEvent = func(e AgentEvent) { events = append(events, e) }
	res, err := RunAgent(context.Background(), opts, "do multi-step task")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if primary.calls != 2 {
		t.Errorf("primary calls = %d, want 2 (1 + 1 retry; no calls on later steps)", primary.calls)
	}
	if fb1.calls != 2 {
		t.Errorf("fallback calls = %d, want 2 (tool step + final step)", fb1.calls)
	}
	last := res.Messages[len(res.Messages)-1]
	if last.Role != "assistant" || last.Content != "done via fallback" {
		t.Errorf("final message = %+v", last)
	}
	fallbacks := 0
	for _, e := range events {
		if e.Type == EventFallback {
			fallbacks++
		}
	}
	if fallbacks != 1 {
		t.Errorf("EventFallback count = %d, want 1", fallbacks)
	}
	userCount := 0
	for _, m := range res.Messages {
		if m.Role == "user" && m.Content == "do multi-step task" {
			userCount++
		}
	}
	if userCount != 1 {
		t.Errorf("user message duplicated: %d", userCount)
	}
}

func TestRunAgentFallbackTriesNextCandidate(t *testing.T) {
	primary := &fbFakeLLM{name: "primary", chat: func(int, []llm.Message) (*llm.ChatResponse, error) {
		return fbErr(503, "LLM: HTTP 503 Service Unavailable: down")
	}}
	fb1 := &fbFakeLLM{name: "fb1", chat: func(int, []llm.Message) (*llm.ChatResponse, error) {
		return fbErr(401, "LLM: HTTP 401 Unauthorized: bad key")
	}}
	fb2 := &fbFakeLLM{name: "fb2", chat: func(int, []llm.Message) (*llm.ChatResponse, error) {
		return fbOK("second ok"), nil
	}}
	var events []AgentEvent
	opts := fbOptions(primary, []FallbackLLM{
		{Provider: "openai", Model: "fb1", Label: "p1/fb1", LLM: fb1},
		{Provider: "anthropic", Model: "fb2", Label: "p2/fb2", LLM: fb2},
	})
	opts.OnEvent = func(e AgentEvent) { events = append(events, e) }
	res, err := RunAgent(context.Background(), opts, "task")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if fb1.calls != 1 || fb2.calls != 1 {
		t.Errorf("fallback calls = %d/%d, want 1/1", fb1.calls, fb2.calls)
	}
	if res.Messages[len(res.Messages)-1].Content != "second ok" {
		t.Errorf("result = %+v", res.Messages)
	}
	sawSecond := false
	for _, e := range events {
		if e.Type == EventFallback {
			if e.Message == "p1/fb1" {
				t.Errorf("failed candidate must not emit fallback event: %+v", e)
			}
			if e.Message == "p2/fb2" {
				sawSecond = true
			}
		}
	}
	if !sawSecond {
		t.Errorf("missing fallback event for second candidate: %+v", events)
	}
}

func TestRunAgentFallbackEligibility(t *testing.T) {
	cases := []struct {
		name         string
		primaryErr   error
		wantFallback bool
	}{
		{"401", llm.NewHTTPError(401, "LLM: HTTP 401 Unauthorized: nope", 0), true},
		{"404", llm.NewHTTPError(404, "LLM: HTTP 404 Not Found: nope", 0), true},
		{"400", llm.NewHTTPError(400, "LLM: HTTP 400 Bad Request: invalid", 0), false},
		{"402 insufficient balance", llm.NewHTTPError(402, "LLM: HTTP 402 Payment Required: Insufficient Balance", 0), true},
		{"400 credit balance too low", llm.NewHTTPError(400, "LLM: HTTP 400 Bad Request: Your credit balance is too low to access the Anthropic API", 0), true},
		{"429 insufficient_quota", llm.NewHTTPError(429, "LLM: HTTP 429 Too Many Requests: You exceeded your current quota, please check your plan and billing details", 0), true},
		{"400 arrearage", llm.NewHTTPError(400, "LLM: HTTP 400 Bad Request: Arrearage: account is in arrears", 0), true},
		{"400 chinese balance", llm.NewHTTPError(400, "LLM: HTTP 400: 余额不足", 0), true},
		{"400 load balancer", llm.NewHTTPError(400, "LLM: HTTP 400 Bad Request: upstream load balancer error", 0), false},
	}
	for _, tc := range cases {
		primary := &fbFakeLLM{name: "primary", chat: func(int, []llm.Message) (*llm.ChatResponse, error) {
			return nil, tc.primaryErr
		}}
		fb := &fbFakeLLM{name: "fb", chat: func(int, []llm.Message) (*llm.ChatResponse, error) {
			return fbOK("fb ok"), nil
		}}
		opts := fbOptions(primary, []FallbackLLM{{Provider: "openai", Model: "fb", LLM: fb}})
		res, err := RunAgent(context.Background(), opts, "task")
		if tc.wantFallback {
			if err != nil || fb.calls != 1 || res == nil || res.Messages[len(res.Messages)-1].Content != "fb ok" {
				t.Errorf("%s: err=%v res=%+v fb.calls=%d", tc.name, err, res, fb.calls)
			}
		} else {
			if err == nil || fb.calls != 0 || primary.calls != 1 {
				t.Errorf("%s: err=%v primary=%d fb=%d, want primary error without fallback/retries", tc.name, err, primary.calls, fb.calls)
			}
		}
	}

	// Переполнение контекста: идёт через RecoverOverflow, не через fallback.
	primary := &fbFakeLLM{name: "primary", chat: func(int, []llm.Message) (*llm.ChatResponse, error) {
		return nil, errors.New("maximum context length exceeded")
	}}
	fb := &fbFakeLLM{name: "fb", chat: func(int, []llm.Message) (*llm.ChatResponse, error) {
		return fbOK("fb ok"), nil
	}}
	recoverCalls := 0
	opts := fbOptions(primary, []FallbackLLM{{Provider: "openai", Model: "fb", LLM: fb}})
	opts.RecoverOverflow = func(context.Context) ([]llm.Message, error) {
		recoverCalls++
		return nil, nil
	}
	if _, err := RunAgent(context.Background(), opts, "task"); err == nil {
		t.Fatal("overflow must fail without fallback")
	}
	if recoverCalls != 1 || fb.calls != 0 || primary.calls != 2 {
		t.Errorf("overflow: recover=%d primary=%d fb=%d, want 1/2/0", recoverCalls, primary.calls, fb.calls)
	}
}

func TestRunAgentNoFallbackAfterStreamedDeltas(t *testing.T) {
	primary := &fbFakeLLM{name: "primary", stream: func(call int, onDelta func(llm.StreamDelta)) (*llm.ChatResponse, error) {
		onDelta(llm.StreamDelta{Type: "text_delta", Text: "partial"})
		return nil, llm.NewHTTPError(503, "LLM: HTTP 503 Service Unavailable: down", 0)
	}}
	fb := &fbFakeLLM{name: "fb", chat: func(int, []llm.Message) (*llm.ChatResponse, error) {
		return fbOK("fb ok"), nil
	}}
	var events []AgentEvent
	opts := fbOptions(primary, []FallbackLLM{{Provider: "openai", Model: "fb", Label: "p/fb", LLM: fb}})
	opts.OnEvent = func(e AgentEvent) { events = append(events, e) }
	if _, err := RunAgent(context.Background(), opts, "task"); err == nil {
		t.Fatal("emitted stream failure must return primary error")
	}
	if fb.calls != 0 {
		t.Errorf("fallback called after emitted deltas: %d", fb.calls)
	}
	for _, e := range events {
		if e.Type == EventFallback {
			t.Errorf("unexpected EventFallback after deltas: %+v", e)
		}
	}
}

func TestRunAgentNoFallbackOnContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	primary := &fbFakeLLM{name: "primary", chat: func(int, []llm.Message) (*llm.ChatResponse, error) {
		cancel()
		return nil, ctx.Err()
	}}
	fb := &fbFakeLLM{name: "fb", chat: func(int, []llm.Message) (*llm.ChatResponse, error) {
		return fbOK("fb ok"), nil
	}}
	opts := fbOptions(primary, []FallbackLLM{{Provider: "openai", Model: "fb", LLM: fb}})
	if _, err := RunAgent(ctx, opts, "task"); err == nil {
		t.Fatal("canceled turn must return error")
	}
	if fb.calls != 0 {
		t.Errorf("fallback called after context cancel: %d", fb.calls)
	}
}

// TestIsFallbackEligibleErrorMoneyAndQuota: fallback-eligible считаются ошибки про
// исчерпание денег/квоты/оплату в любом статусе (402, 400 Anthropic "credit balance",
// 429 insufficient_quota, 402 DeepSeek "Insufficient Balance", китайские формулировки),
// но не обычные 400, отмена контекста, переполнение контекста и «load balancer».
func TestIsFallbackEligibleErrorMoneyAndQuota(t *testing.T) {
	eligible := []error{
		errors.New("Insufficient Balance"),
		errors.New("insufficient_balance"),
		errors.New("insufficient_quota"),
		errors.New("quota exceeded"),
		errors.New("You exceeded your current quota, please check your plan and billing details"),
		errors.New("Your credit balance is too low"),
		errors.New("billing hard limit reached"),
		errors.New("payment required"),
		errors.New("Account arrears"),
		errors.New("欠费"),
		errors.New("余额不足"),
		llm.NewHTTPError(402, "LLM: HTTP 402 Payment Required: x", 0),
		llm.NewHTTPError(400, "LLM: HTTP 400: Arrearage", 0),
	}
	for _, err := range eligible {
		if !isFallbackEligibleError(err) {
			t.Errorf("isFallbackEligibleError(%q) = false, want true", err.Error())
		}
	}
	notEligible := []error{
		nil,
		errors.New("context canceled"),
		errors.New("maximum context length exceeded"),
		llm.NewHTTPError(400, "LLM: HTTP 400 Bad Request: invalid request", 0),
		errors.New("upstream load balancer error"),
	}
	for _, err := range notEligible {
		if isFallbackEligibleError(err) {
			t.Errorf("isFallbackEligibleError(%v) = true, want false", err)
		}
	}
}

// TestRunAgentFallbackOnInsufficientBalance402: при HTTP 402 Payment Required
// (не transient → не ретраится) агент сразу переключается на fallback-модель.
func TestRunAgentFallbackOnInsufficientBalance402(t *testing.T) {
	primary := &fbFakeLLM{name: "primary", chat: func(int, []llm.Message) (*llm.ChatResponse, error) {
		return fbErr(402, "LLM: HTTP 402 Payment Required: Insufficient Balance")
	}}
	fb := &fbFakeLLM{name: "fb", chat: func(int, []llm.Message) (*llm.ChatResponse, error) {
		return fbOK("fallback ok"), nil
	}}
	var events []AgentEvent
	opts := fbOptions(primary, []FallbackLLM{{Provider: "openai", Model: "fb", Label: "p/fb", LLM: fb}})
	opts.OnEvent = func(e AgentEvent) { events = append(events, e) }
	res, err := RunAgent(context.Background(), opts, "task")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if primary.calls != 1 {
		t.Errorf("primary calls = %d, want 1 (402 is not retried)", primary.calls)
	}
	if fb.calls != 1 {
		t.Errorf("fallback calls = %d, want 1", fb.calls)
	}
	if len(res.Messages) == 0 || res.Messages[len(res.Messages)-1].Content != "fallback ok" {
		t.Errorf("result messages = %+v, want fallback ok", res.Messages)
	}
	sawFallback := false
	for _, e := range events {
		if e.Type == EventFallback && e.Message == "p/fb" && e.OK {
			sawFallback = true
		}
	}
	if !sawFallback {
		t.Errorf("missing EventFallback for p/fb: %+v", events)
	}
}
