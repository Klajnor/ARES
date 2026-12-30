package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"ares/internal/llm"
)

// fakePartialCancelLLM — потоковый fake для проверки сохранения частичного ответа при отмене.
type fakePartialCancelLLM struct {
	deltas        []string
	onAfterDeltas func() // вызывается после всех дельт (например, cancel())
	// cancelOnDelta — номер дельты (1-based), после которой вызывается cancel.
	cancelOnDelta int
	cancel        context.CancelFunc
	// respOnCancel — необязательный ответ с tool_calls, возвращаемый вместе с ошибкой отмены.
	respOnCancel *llm.ChatResponse
	calls        [][]llm.Message
}

func (f *fakePartialCancelLLM) Chat(_ context.Context, _ []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	return nil, context.Canceled
}

func (f *fakePartialCancelLLM) ChatStream(ctx context.Context, messages []llm.Message, _ llm.ChatOptions, onDelta func(llm.StreamDelta)) (*llm.ChatResponse, error) {
	f.calls = append(f.calls, append([]llm.Message(nil), messages...))
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for i, d := range f.deltas {
		if err := ctx.Err(); err != nil {
			if f.respOnCancel != nil {
				return f.respOnCancel, err
			}
			return nil, err
		}
		onDelta(llm.StreamDelta{Type: "text_delta", Text: d})
		if f.cancel != nil && f.cancelOnDelta == i+1 {
			f.cancel()
		}
	}
	if f.onAfterDeltas != nil {
		f.onAfterDeltas()
	}
	if err := ctx.Err(); err != nil {
		if f.respOnCancel != nil {
			return f.respOnCancel, err
		}
		return nil, err
	}
	return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: "done"}, FinishReason: "stop"}, nil
}

func TestPartialAssistantTextSavedOnCancel(t *testing.T) {
	const secret = "sk-partial-unique-987654321"
	t.Setenv("ARES_PARTIAL_TEST_API_KEY", secret)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fake := &fakePartialCancelLLM{
		deltas:        []string{"Часть ответа: ", secret, " и продолжение"},
		cancel:        cancel,
		cancelOnDelta: 3,
	}
	var events []AgentEvent
	var saved []llm.Message
	_, err := RunAgent(ctx, RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		SystemPrompt: "sys",
		MaxSteps:     3,
		OnEvent:      func(e AgentEvent) { events = append(events, e) },
		OnMessage:    func(m llm.Message) error { saved = append(saved, m); return nil },
	}, "привет")
	if err == nil {
		t.Fatal("отмена должна вернуть ошибку")
	}
	if len(saved) != 2 || saved[0].Role != "user" || saved[1].Role != "assistant" {
		t.Fatalf("saved = %+v, want user + assistant", saved)
	}
	partial := saved[1]
	want := "Часть ответа: *** и продолжение"
	if partial.Content != want {
		t.Errorf("частичный ответ = %q, want %q", partial.Content, want)
	}
	if strings.Contains(partial.Content, secret) {
		t.Error("секрет не замаскирован в сохранённом частичном ответе")
	}
	if len(partial.ToolCalls) != 0 || len(partial.RawContent) != 0 {
		t.Errorf("частичный ответ должен быть без ToolCalls/RawContent: %+v", partial)
	}
	if n := len(collectEvents(events, EventAssistantText)); n != 0 {
		t.Errorf("EventAssistantText не должен дублировать частичный текст: %d", n)
	}
	if n := len(collectEvents(events, EventAssistantDelta)); n != 3 {
		t.Errorf("EventAssistantDelta = %d, want 3", n)
	}
	if n := len(collectEvents(events, EventError)); n == 0 {
		t.Error("EventError не испущен")
	}

	// Следующий ход с историей из сохранённых сообщений: валидная последовательность без осиротевших tool_calls.
	next := &fakePartialCancelLLM{}
	_, err = RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          next,
		SystemPrompt: "sys",
		History:      saved,
		MaxSteps:     3,
	}, "дальше")
	if err != nil {
		t.Fatalf("следующий ход: %v", err)
	}
	if len(next.calls) != 1 {
		t.Fatalf("LLM calls = %d", len(next.calls))
	}
	foundPartial := false
	for _, m := range next.calls[0] {
		if m.Role == "assistant" && m.Content == want {
			foundPartial = true
		}
		if len(m.ToolCalls) > 0 {
			t.Errorf("в истории не должно быть ToolCalls: %+v", m)
		}
	}
	if !foundPartial {
		t.Errorf("частичный assistant-текст не дошёл до следующего запроса: %+v", next.calls[0])
	}
}

func TestPartialAssistantPushFailureReportedOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fake := &fakePartialCancelLLM{
		deltas:        []string{"часть ", "ответа"},
		cancel:        cancel,
		cancelOnDelta: 2,
	}
	var events []AgentEvent
	var saved []llm.Message
	_, err := RunAgent(ctx, RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		SystemPrompt: "sys",
		MaxSteps:     3,
		Lang:         "en",
		OnEvent:      func(e AgentEvent) { events = append(events, e) },
		OnMessage: func(m llm.Message) error {
			if m.Role == "assistant" {
				return errors.New("disk full")
			}
			saved = append(saved, m)
			return nil
		},
	}, "hi")
	if err == nil {
		t.Fatal("отмена должна вернуть ошибку")
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want errors.Is(context.Canceled)", err)
	}
	for _, want := range []string{"disk full", "not saved"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err = %q, нет %q", err.Error(), want)
		}
	}
	foundErr := false
	for _, e := range collectEvents(events, EventError) {
		if strings.Contains(e.Message, "disk full") && strings.Contains(e.Message, "not saved") {
			foundErr = true
		}
	}
	if !foundErr {
		t.Errorf("EventError с деталями ошибки сохранения не испущен: %+v", events)
	}
	if len(saved) != 1 || saved[0].Role != "user" {
		t.Errorf("должен сохраниться только user: %+v", saved)
	}
}

func TestCancelBeforeFirstDeltaSavesNothing(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	fake := &fakePartialCancelLLM{deltas: []string{"x"}}
	var saved []llm.Message
	_, err := RunAgent(ctx, RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		SystemPrompt: "sys",
		MaxSteps:     2,
		OnMessage:    func(m llm.Message) error { saved = append(saved, m); return nil },
	}, "hi")
	if err == nil {
		t.Fatal("отмена должна вернуть ошибку")
	}
	if len(saved) != 1 || saved[0].Role != "user" {
		t.Errorf("до первой дельты не должно быть assistant-сообщения: %+v", saved)
	}
}

func TestCancelDiscardsPartialToolCalls(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	raw, _ := json.Marshal([]map[string]any{{"type": "thinking", "thinking": "x", "signature": "sig"}})
	resp := &llm.ChatResponse{
		Message: llm.Message{
			Role:    "assistant",
			Content: "частичный текст",
			ToolCalls: []llm.ToolCall{{
				ID:       "call_1",
				Type:     "function",
				Function: llm.FunctionCall{Name: "self_read", Arguments: `{"path":"a"}`},
			}},
			RawContent: raw,
		},
		FinishReason: "tool_calls",
	}
	fake := &fakePartialCancelLLM{
		deltas:        []string{"частичный ", "текст"},
		cancel:        cancel,
		cancelOnDelta: 2,
		respOnCancel:  resp,
	}
	var saved []llm.Message
	_, err := RunAgent(ctx, RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		SystemPrompt: "sys",
		MaxSteps:     2,
		OnMessage:    func(m llm.Message) error { saved = append(saved, m); return nil },
	}, "hi")
	if err == nil {
		t.Fatal("отмена должна вернуть ошибку")
	}
	if len(saved) != 2 || saved[1].Role != "assistant" {
		t.Fatalf("saved = %+v", saved)
	}
	partial := saved[1]
	if partial.Content != "частичный текст" {
		t.Errorf("Content = %q", partial.Content)
	}
	if len(partial.ToolCalls) != 0 || len(partial.RawContent) != 0 {
		t.Errorf("в сохранённом частичном ответе не должно быть ToolCalls/RawContent: %+v", partial)
	}
}
