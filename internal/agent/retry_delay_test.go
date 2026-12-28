package agent

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"ares/internal/llm"
)

func TestComputeRetryDelay(t *testing.T) {
	base := 500 * time.Millisecond
	cases := []struct {
		name       string
		attempt    int
		baseDelay  time.Duration
		retryAfter time.Duration
		jitter     float64
		want       time.Duration
	}{
		{"default base", 1, 0, 0, 0, 500 * time.Millisecond},
		{"attempt1", 1, base, 0, 0, 500 * time.Millisecond},
		{"attempt2", 2, base, 0, 0, time.Second},
		{"attempt3", 3, base, 0, 0, 2 * time.Second},
		{"backoff cap 30s", 20, base, 0, 0, 30 * time.Second},
		{"base overshoot clamp 30s", 2, 20 * time.Second, 0, 0, 30 * time.Second},
		{"jitter 0", 1, base, 0, 0, 500 * time.Millisecond},
		{"jitter +20%", 1, base, 0, 1, 600 * time.Millisecond},
		{"jitter half", 2, base, 0, 0.5, 1100 * time.Millisecond},
		{"jitter cap 30s + 20%", 20, base, 0, 1, 36 * time.Second},
		{"retry-after dominates", 1, base, 10 * time.Second, 0, 10 * time.Second},
		{"retry-after dominates jitter", 1, base, 10 * time.Second, 1, 10 * time.Second},
		{"backoff dominates retry-after", 3, base, 1 * time.Second, 0, 2 * time.Second},
		{"overall cap 120s", 1, base, 500 * time.Second, 0, 120 * time.Second},
		{"jitter clamped", 1, base, 0, 5, 600 * time.Millisecond},
	}
	for _, tc := range cases {
		if got := computeRetryDelay(tc.attempt, tc.baseDelay, tc.retryAfter, tc.jitter); got != tc.want {
			t.Errorf("%s: computeRetryDelay(%d, %v, %v, %v) = %v, want %v",
				tc.name, tc.attempt, tc.baseDelay, tc.retryAfter, tc.jitter, got, tc.want)
		}
	}
}

func TestIsTransientLLMErrorPhrases(t *testing.T) {
	transient := []string{
		"rate_limit_error",
		"overloaded_error",
		"HTTP 502 Bad Gateway",
		"503 service unavailable",
		"service_unavailable",
		"500 Internal Server Error",
		"upstream error from proxy",
		"upstream connect error",
		"read econnreset",
		"socket hang up",
		"tls handshake timeout",
		"net i/o timeout",
		"HTTP 429 Too Many Requests",
		"HTTP 503",
		"connection reset by peer",
		"LLM: EOF",
	}
	for _, msg := range transient {
		if !isTransientLLMError(errors.New(msg)) {
			t.Errorf("isTransientLLMError(%q) = false, want true", msg)
		}
	}
	nonTransient := []string{
		"HTTP 400 invalid request",
		"HTTP 401 unauthorized",
		"HTTP 404 model not found",
		"context canceled",
		"LLM: request canceled: context canceled",
		"context deadline exceeded",
		"invalid JSON body",
	}
	for _, msg := range nonTransient {
		if isTransientLLMError(errors.New(msg)) {
			t.Errorf("isTransientLLMError(%q) = true, want false", msg)
		}
	}
	if isTransientLLMError(nil) {
		t.Error("isTransientLLMError(nil) = true")
	}
}

type retryAfterLLM struct {
	mu         sync.Mutex
	calls      int
	failCalls  int
	retryAfter time.Duration
}

func (f *retryAfterLLM) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func (f *retryAfterLLM) Chat(_ context.Context, _ []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	f.mu.Lock()
	f.calls++
	n := f.calls
	f.mu.Unlock()
	if n <= f.failCalls {
		return nil, llm.NewHTTPError(429, "LLM: HTTP 429 Too Many Requests: rate limit", f.retryAfter)
	}
	return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: "ok"}, FinishReason: "stop"}, nil
}

// TestRunAgentRetryAfterWaits: при 429 с Retry-After агент ждёт не меньше Retry-After,
// делает ровно 2 вызова и завершается успешно.
func TestRunAgentRetryAfterWaits(t *testing.T) {
	fake := &retryAfterLLM{failCalls: 1, retryAfter: 250 * time.Millisecond}
	var events []AgentEvent
	start := time.Now()
	// RetryDelay=1ms меньше Retry-After=250ms: задержка должна определяться Retry-After.
	res, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		SystemPrompt: "sys",
		MaxSteps:     2,
		MaxRetries:   2,
		RetryDelay:   time.Millisecond,
		OnEvent:      func(e AgentEvent) { events = append(events, e) },
	}, "hi")
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if res == nil || res.StopReason != StopFinal {
		t.Fatalf("res = %+v, want StopFinal", res)
	}
	if got := fake.callCount(); got != 2 {
		t.Errorf("LLM calls = %d, want 2", got)
	}
	// time.Timer не срабатывает раньше d; допуск только вниз на планировщик.
	if elapsed < 240*time.Millisecond {
		t.Errorf("ожидание Retry-After=250ms не выдержано: elapsed=%v", elapsed)
	}
	if elapsed > 10*time.Second {
		t.Errorf("повтор занял слишком много: elapsed=%v", elapsed)
	}
	retries := collectEvents(events, EventRetry)
	if len(retries) != 1 || retries[0].Attempt != 1 || !strings.Contains(retries[0].Message, "429") {
		t.Errorf("EventRetry = %+v, want 1 событие Attempt=1 с текстом 429", retries)
	}
}

// TestRunAgentRetryAfterCancelInterruptsWait: ожидание долгого Retry-After прерывается
// отменой контекста сразу (повторная попытка не уходит).
func TestRunAgentRetryAfterCancelInterruptsWait(t *testing.T) {
	fake := &retryAfterLLM{failCalls: 100, retryAfter: 60 * time.Second}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := RunAgent(ctx, RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		SystemPrompt: "sys",
		MaxSteps:     2,
		MaxRetries:   5,
		RetryDelay:   time.Millisecond,
	}, "hi")
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("ожидалась ошибка отмены")
	}
	if elapsed > 2*time.Second {
		t.Errorf("отмена не прервала ожидание Retry-After: elapsed=%v", elapsed)
	}
	if got := fake.callCount(); got != 1 {
		t.Errorf("LLM calls = %d, want 1 (повтор не должен уходить после отмены)", got)
	}
}
