package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestEndpoint(t *testing.T) {
	cases := map[string]string{
		"https://api.deepseek.com":                 "https://api.deepseek.com/chat/completions",
		"https://api.deepseek.com/":                "https://api.deepseek.com/chat/completions",
		"https://api.deepseek.com/v1/":             "https://api.deepseek.com/v1/chat/completions",
		"https://x.example/v1/chat/completions":    "https://x.example/v1/chat/completions",
		"https://x.example/v1/chat/completions///": "https://x.example/v1/chat/completions",
		"  https://x.example/base  ":               "https://x.example/base/chat/completions",
	}
	for in, want := range cases {
		if got := Endpoint(in); got != want {
			t.Errorf("Endpoint(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestChatToolCallsContentPartsAndFallbackIDs(t *testing.T) {
	var gotPath, gotAuth string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		data, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(data, &gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"choices": [{
				"message": {
					"role": "assistant",
					"content": [{"type":"text","text":"Привет, "},{"type":"text","text":"мир"},{"type":"image_url","image_url":{"url":"x"}}],
					"tool_calls": [
						{"type":"function","function":{"name":"self_list","arguments":"{\"path\":\".\"}"}},
						{"id":"fixed","type":"function","function":{"name":"self_read","arguments":{"path":"a.go"}}},
						{"id":"fixed","type":"function","function":{"name":"self_diff","arguments":"{}"}}
					]
				},
				"finish_reason": "tool_calls"
			}],
			"usage": {"prompt_tokens": 3, "completion_tokens": 4, "total_tokens": 7}
		}`))
	}))
	defer srv.Close()

	client := NewClient("sk-test-key", srv.URL+"/", "model-x")
	client.HTTPClient = srv.Client()
	client.Timeout = 5 * time.Second
	msgs := []Message{{Role: "system", Content: "sys"}, {Role: "user", Content: "hi"}}
	tools := []ToolDefinition{{Type: "function", Function: ToolFunctionDef{Name: "self_list", Description: "d", Parameters: json.RawMessage(`{"type":"object","properties":{}}`)}}}

	resp, err := client.Chat(context.Background(), msgs, ChatOptions{Tools: tools})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if gotPath != "/chat/completions" {
		t.Errorf("path = %q", gotPath)
	}
	if gotAuth != "Bearer sk-test-key" {
		t.Errorf("auth = %q", gotAuth)
	}
	if gotBody["model"] != "model-x" || gotBody["stream"] != false || gotBody["tool_choice"] != "auto" {
		t.Errorf("body model/stream/tool_choice = %v/%v/%v", gotBody["model"], gotBody["stream"], gotBody["tool_choice"])
	}
	if _, ok := gotBody["tools"].([]any); !ok {
		t.Errorf("tools не переданы: %v", gotBody["tools"])
	}
	if resp.Message.Content != "Привет, мир" {
		t.Errorf("content = %q", resp.Message.Content)
	}
	if resp.FinishReason != "tool_calls" || resp.Usage == nil || resp.Usage.TotalTokens != 7 {
		t.Errorf("finish/usage = %q/%+v", resp.FinishReason, resp.Usage)
	}
	if len(resp.Message.ToolCalls) != 3 {
		t.Fatalf("tool_calls = %d", len(resp.Message.ToolCalls))
	}
	ids := map[string]bool{}
	for i, call := range resp.Message.ToolCalls {
		if call.ID == "" {
			t.Errorf("call %d без id", i)
		}
		if ids[call.ID] {
			t.Errorf("дублирующийся id %q", call.ID)
		}
		ids[call.ID] = true
		if call.Type != "function" {
			t.Errorf("call %d type = %q", i, call.Type)
		}
	}
	if !strings.HasPrefix(resp.Message.ToolCalls[0].ID, "call_") {
		t.Errorf("fallback id = %q", resp.Message.ToolCalls[0].ID)
	}
	if resp.Message.ToolCalls[0].Function.Name != "self_list" || resp.Message.ToolCalls[0].Function.Arguments != `{"path":"."}` {
		t.Errorf("call0 = %+v", resp.Message.ToolCalls[0])
	}
	if resp.Message.ToolCalls[1].Function.Arguments != `{"path":"a.go"}` {
		t.Errorf("объект arguments должен стать JSON-строкой: %q", resp.Message.ToolCalls[1].Function.Arguments)
	}
	// при дублирующемся id второй вызов получает новый уникальный id
	if resp.Message.ToolCalls[2].ID == "fixed" || resp.Message.ToolCalls[1].ID != "fixed" {
		t.Errorf("дублирующийся id не переименован: %q, %q", resp.Message.ToolCalls[1].ID, resp.Message.ToolCalls[2].ID)
	}
}

func TestChatFallbackIDsUniqueAcrossCalls(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 20; i++ {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","tool_calls":[{"type":"function","function":{"name":"x","arguments":"{}"}}]}}]}`))
		}))
		client := NewClient("sk", srv.URL, "m")
		client.HTTPClient = srv.Client()
		resp, err := client.Chat(context.Background(), nil, ChatOptions{})
		srv.Close()
		if err != nil {
			t.Fatalf("Chat: %v", err)
		}
		id := resp.Message.ToolCalls[0].ID
		if seen[id] {
			t.Fatalf("повтор fallback id %q", id)
		}
		seen[id] = true
	}
}

func TestChatHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"invalid api key"}}`))
	}))
	defer srv.Close()
	client := NewClient("sk", srv.URL, "m")
	client.HTTPClient = srv.Client()
	_, err := client.Chat(context.Background(), nil, ChatOptions{})
	if err == nil {
		t.Fatal("ожидалась ошибка")
	}
	if !strings.Contains(err.Error(), "HTTP 401") || !strings.Contains(err.Error(), "invalid api key") {
		t.Fatalf("err = %v", err)
	}
}

func TestChatHTTPErrorPlainBodyTruncated(t *testing.T) {
	long := strings.Repeat("x", 2000)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(long))
	}))
	defer srv.Close()
	client := NewClient("sk", srv.URL, "m")
	client.HTTPClient = srv.Client()
	_, err := client.Chat(context.Background(), nil, ChatOptions{})
	if err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("err = %v", err)
	}
	if len(err.Error()) > 700 {
		t.Fatalf("тело ошибки не усечено: %d", len(err.Error()))
	}
}

func TestChatTimeoutIncludesBodyRead(t *testing.T) {
	var started atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if f, ok := w.(http.Flusher); ok {
			_, _ = w.Write([]byte(`{"choices":[`))
			f.Flush()
		}
		started.Store(true)
		select {
		case <-r.Context().Done():
		case <-time.After(1 * time.Second):
		}
	}))
	defer srv.Close()

	client := NewClient("sk", srv.URL, "m")
	client.HTTPClient = srv.Client()
	client.Timeout = 150 * time.Millisecond
	begin := time.Now()
	_, err := client.Chat(context.Background(), nil, ChatOptions{})
	if err == nil {
		t.Fatal("ожидался таймаут")
	}
	if !strings.Contains(err.Error(), "таймаут") {
		t.Fatalf("err = %v", err)
	}
	if time.Since(begin) > 3*time.Second {
		t.Fatalf("таймаут сработал слишком поздно: %v", time.Since(begin))
	}
	if !started.Load() {
		t.Error("сервер не успел начать ответ")
	}
}

func TestChatNoAPIKey(t *testing.T) {
	client := NewClient("  ", "http://127.0.0.1:1", "m")
	_, err := client.Chat(context.Background(), nil, ChatOptions{})
	if err == nil || !strings.Contains(err.Error(), "DEEPSEEK_API_KEY") {
		t.Fatalf("err = %v", err)
	}
}

func TestChatInvalidJSONAndMissingChoice(t *testing.T) {
	for name, body := range map[string]string{
		"invalid":         `<html>oops</html>`,
		"no-choice":       `{"choices":[]}`,
		"null-message":    `{"choices":[{"message":null}]}`,
		"message-missing": `{"choices":[{}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(body))
			}))
			defer srv.Close()
			client := NewClient("sk", srv.URL, "m")
			client.HTTPClient = srv.Client()
			if _, err := client.Chat(context.Background(), nil, ChatOptions{}); err == nil {
				t.Fatalf("ожидалась ошибка для тела %s", body)
			}
		})
	}
}

func TestChatRequestCancelled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(500 * time.Millisecond):
		}
	}))
	defer srv.Close()
	client := NewClient("sk", srv.URL, "m")
	client.HTTPClient = srv.Client()
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()
	_, err := client.Chat(ctx, nil, ChatOptions{})
	if err == nil {
		t.Fatal("ожидалась ошибка отмены")
	}
	if !errors.Is(err, context.Canceled) && !strings.Contains(err.Error(), "отменён") {
		t.Fatalf("err = %v", err)
	}
}

func TestFunctionCallMarshalRoundTrip(t *testing.T) {
	call := ToolCall{ID: "1", Type: "function", Function: FunctionCall{Name: "n", Arguments: `{"a":1}`}}
	data, err := json.Marshal(call)
	if err != nil {
		t.Fatal(err)
	}
	var back ToolCall
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if back.Function.Arguments != `{"a":1}` || back.Function.Name != "n" {
		t.Fatalf("round trip = %+v", back)
	}
	if fmt.Sprint(back.ID) != "1" {
		t.Fatal("id потерян")
	}
}
