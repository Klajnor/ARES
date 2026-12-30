package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestOpenAIReasoningContentParsed проверяет разбор reasoning_content из ответа
// (в т.ч. finish_reason=length — DeepSeek thinking mode).
func TestOpenAIReasoningContentParsed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"choices": [{
				"message": {"role": "assistant", "content": "x", "reasoning_content": "думаю о задаче"},
				"finish_reason": "length"
			}]
		}`))
	}))
	defer srv.Close()

	client := NewClient("sk-test", srv.URL, "deepseek-reasoner")
	client.HTTPClient = srv.Client()
	resp, err := client.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if resp.Message.ReasoningContent != "думаю о задаче" {
		t.Errorf("ReasoningContent = %q, want %q", resp.Message.ReasoningContent, "думаю о задаче")
	}
	if resp.FinishReason != "length" {
		t.Errorf("FinishReason = %q, want length", resp.FinishReason)
	}
}

// TestOpenAIStreamReasoningContentAccumulated: delta.reasoning_content накапливается в ответе,
// но НЕ передаётся в onDelta (пользователь reasoning не видит).
func TestOpenAIStreamReasoningContentAccumulated(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"раз\"}}]}\n\n" +
			"data: {\"choices\":[{\"delta\":{\"content\":\"пр\"}}]}\n\n" +
			"data: {\"choices\":[{\"delta\":{\"content\":\"ивет\",\"reasoning_content\":\"思考\"}}]}\n\n" +
			"data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n"))
	}))
	defer srv.Close()

	client := NewClient("sk-test", srv.URL, "deepseek-reasoner")
	client.HTTPClient = srv.Client()
	var deltas []StreamDelta
	resp, err := client.ChatStream(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{}, func(d StreamDelta) {
		deltas = append(deltas, d)
	})
	if err != nil {
		t.Fatalf("ChatStream: %v", err)
	}
	if resp.Message.ReasoningContent != "раз思考" {
		t.Errorf("ReasoningContent = %q, want %q", resp.Message.ReasoningContent, "раз思考")
	}
	if resp.Message.Content != "привет" {
		t.Errorf("Content = %q, want %q", resp.Message.Content, "привет")
	}
	for _, d := range deltas {
		if strings.Contains(d.Text, "раз") || strings.Contains(d.Text, "思考") {
			t.Errorf("reasoning leaked into onDelta: %+v", d)
		}
	}
}

// TestOpenAIReasoningContentEcho: EchoReasoningContent=true — assistant-сообщения несут
// reasoning_content (сохранённый текст или ""), не-assistant роли — без поля.
func TestOpenAIReasoningContentEcho(t *testing.T) {
	var rawBody map[string]json.RawMessage
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(data, &rawBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`))
	}))
	defer srv.Close()

	client := NewClient("sk-test", srv.URL, "deepseek-reasoner")
	client.HTTPClient = srv.Client()
	client.EchoReasoningContent = true
	msgs := []Message{
		{Role: "user", Content: "hi"},
		{Role: "assistant", Content: "a", ReasoningContent: "r1", ToolCalls: []ToolCall{{ID: "t1", Type: "function", Function: FunctionCall{Name: "f", Arguments: "{}"}}}},
		{Role: "tool", ToolCallID: "t1", Content: "res"},
		{Role: "assistant", Content: "b", ToolCalls: []ToolCall{{ID: "t2", Type: "function", Function: FunctionCall{Name: "g", Arguments: "{}"}}}},
		{Role: "assistant", Content: "final"},
	}
	if _, err := client.Chat(context.Background(), msgs, ChatOptions{}); err != nil {
		t.Fatalf("Chat: %v", err)
	}
	var sent []struct {
		Role             string  `json:"role"`
		ReasoningContent *string `json:"reasoning_content"`
	}
	raw := rawBody["messages"]
	if err := json.Unmarshal(raw, &sent); err != nil {
		t.Fatalf("unmarshal messages: %v", err)
	}
	if len(sent) != len(msgs) {
		t.Fatalf("sent %d messages, want %d", len(sent), len(msgs))
	}
	for i, msg := range msgs {
		got := sent[i].ReasoningContent
		if msg.Role != "assistant" {
			if got != nil {
				t.Errorf("msg %d (%s): reasoning_content = %v, want absent", i, msg.Role, *got)
			}
			continue
		}
		if got == nil {
			t.Fatalf("msg %d (assistant): reasoning_content absent, want present", i)
		}
		want := msg.ReasoningContent
		if *got != want {
			t.Errorf("msg %d (assistant): reasoning_content = %q, want %q", i, *got, want)
		}
	}
}

// TestOpenAIReasoningContentNoEcho: по умолчанию (EchoReasoningContent=false) поле
// reasoning_content в запросе отсутствует вообще (обратная совместимость с OpenAI и др.).
func TestOpenAIReasoningContentNoEcho(t *testing.T) {
	var rawBody map[string]json.RawMessage
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(data, &rawBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`))
	}))
	defer srv.Close()

	client := NewClient("sk-test", srv.URL, "gpt-5")
	client.HTTPClient = srv.Client()
	msgs := []Message{
		{Role: "user", Content: "hi"},
		{Role: "assistant", Content: "a", ReasoningContent: "r1", ToolCalls: []ToolCall{{ID: "t1", Type: "function", Function: FunctionCall{Name: "f", Arguments: "{}"}}}},
	}
	if _, err := client.Chat(context.Background(), msgs, ChatOptions{}); err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if strings.Contains(string(rawBody["messages"]), "reasoning_content") {
		t.Errorf("reasoning_content leaked into request: %s", fsutilHead(string(rawBody["messages"])))
	}
}

func fsutilHead(s string) string {
	if len(s) > 300 {
		return s[:300]
	}
	return s
}

// TestMessageReasoningContentPersist: reasoning_content сериализуется (omitempty) и
// читается обратно; старые файлы без поля читаются как раньше.
func TestMessageReasoningContentPersist(t *testing.T) {
	m := Message{Role: "assistant", Content: "x", ReasoningContent: "r"}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(data), `"reasoning_content":"r"`) {
		t.Errorf("marshalled message lacks reasoning_content: %s", data)
	}
	var back Message
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if back.ReasoningContent != "r" {
		t.Errorf("roundtrip ReasoningContent = %q, want %q", back.ReasoningContent, "r")
	}
	var empty Message
	if err := json.Unmarshal([]byte(`{"role":"assistant","content":"old"}`), &empty); err != nil {
		t.Fatalf("unmarshal legacy: %v", err)
	}
	if empty.ReasoningContent != "" {
		t.Errorf("legacy message ReasoningContent = %q, want empty", empty.ReasoningContent)
	}
	plain, err := json.Marshal(Message{Role: "assistant", Content: "x"})
	if err != nil {
		t.Fatalf("marshal plain: %v", err)
	}
	if strings.Contains(string(plain), "reasoning_content") {
		t.Errorf("empty reasoning_content serialized: %s", plain)
	}
}
