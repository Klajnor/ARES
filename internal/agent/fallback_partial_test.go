package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	"ares/internal/llm"
)

// Fallback-кандидат отстримил дельты и затем упал: возвращаемая/EventError ошибка — ошибка
// кандидата с его меткой (не primary), следующие кандидаты не пробуются, а показанный дельтами
// текст сохраняется как partial assistant-сообщение.
func TestRunAgentFallbackEmittedDeltaThenFailed(t *testing.T) {
	primary := &fbFakeLLM{name: "primary", chat: func(int, []llm.Message) (*llm.ChatResponse, error) {
		return fbErr(503, "LLM: HTTP 503 Service Unavailable: primary down")
	}}
	fb1 := &fbFakeLLM{name: "fb1", stream: func(call int, onDelta func(llm.StreamDelta)) (*llm.ChatResponse, error) {
		onDelta(llm.StreamDelta{Type: "text_delta", Text: "fb partial"})
		return nil, llm.NewHTTPError(503, "LLM: HTTP 503 Service Unavailable: candidate boom", 0)
	}}
	fb2 := &fbFakeLLM{name: "fb2", chat: func(int, []llm.Message) (*llm.ChatResponse, error) {
		return fbOK("second ok"), nil
	}}
	var events []AgentEvent
	var saved []llm.Message
	opts := fbOptions(primary, []FallbackLLM{
		{Provider: "openai", Model: "fb1", Label: "p1/fb1", LLM: fb1},
		{Provider: "anthropic", Model: "fb2", Label: "p2/fb2", LLM: fb2},
	})
	opts.OnEvent = func(e AgentEvent) { events = append(events, e) }
	opts.OnMessage = func(m llm.Message) error { saved = append(saved, m); return nil }
	_, err := RunAgent(context.Background(), opts, "task")
	if err == nil {
		t.Fatal("RunAgent must fail")
	}
	if !strings.Contains(err.Error(), "candidate boom") {
		t.Errorf("err = %v, want candidate failure detail", err)
	}
	if !strings.Contains(err.Error(), "p1/fb1") {
		t.Errorf("err = %v, want candidate label", err)
	}
	if strings.Contains(err.Error(), "primary down") {
		t.Errorf("err = %v, must not report the primary error", err)
	}
	var httpErr *llm.HTTPError
	if !errors.As(err, &httpErr) || httpErr.StatusCode != 503 {
		t.Errorf("err = %v, want *llm.HTTPError 503 via errors.As", err)
	}
	if fb1.calls != 1 || fb2.calls != 0 {
		t.Errorf("calls fb1/fb2 = %d/%d, want 1/0 (no further candidates after emitted deltas)", fb1.calls, fb2.calls)
	}
	if n := len(collectEvents(events, EventFallback)); n != 0 {
		t.Errorf("EventFallback = %d, want 0", n)
	}
	errEvents := collectEvents(events, EventError)
	if len(errEvents) != 1 {
		t.Fatalf("EventError = %d, want 1", len(errEvents))
	}
	if msg := errEvents[0].Message; !strings.Contains(msg, "candidate boom") || !strings.Contains(msg, "p1/fb1") || strings.Contains(msg, "primary down") {
		t.Errorf("EventError message = %q, want candidate error with label only", msg)
	}
	if len(saved) != 2 || saved[0].Role != "user" || saved[1].Role != "assistant" || saved[1].Content != "fb partial" {
		t.Fatalf("saved = %+v, want user + partial assistant from the fallback candidate", saved)
	}
	if len(saved[1].ToolCalls) != 0 || len(saved[1].RawContent) != 0 {
		t.Errorf("partial assistant must have no ToolCalls/RawContent: %+v", saved[1])
	}
	if n := len(collectEvents(events, EventAssistantText)); n != 0 {
		t.Errorf("EventAssistantText = %d, want 0 (text already streamed as deltas)", n)
	}
	if n := len(collectEvents(events, EventAssistantDelta)); n != 1 {
		t.Errorf("EventAssistantDelta = %d, want 1", n)
	}
}

// Все кандидаты упали без эмиссии: возвращаемая ошибка — цепочка primary + причины каждого
// кандидата (с метками), errors.As находит ошибку primary; partial-сообщения нет.
func TestRunAgentFallbackAllCandidatesFailedDetails(t *testing.T) {
	primary := &fbFakeLLM{name: "primary", chat: func(int, []llm.Message) (*llm.ChatResponse, error) {
		return fbErr(503, "LLM: HTTP 503 Service Unavailable: primary down")
	}}
	fb1 := &fbFakeLLM{name: "fb1", chat: func(int, []llm.Message) (*llm.ChatResponse, error) {
		return fbErr(401, "LLM: HTTP 401 Unauthorized: fb1 bad key")
	}}
	fb2 := &fbFakeLLM{name: "fb2", chat: func(int, []llm.Message) (*llm.ChatResponse, error) {
		return fbErr(503, "LLM: HTTP 503 Service Unavailable: fb2 down")
	}}
	var events []AgentEvent
	var saved []llm.Message
	opts := fbOptions(primary, []FallbackLLM{
		{Provider: "openai", Model: "fb1", Label: "p1/fb1", LLM: fb1},
		{Provider: "anthropic", Model: "fb2", Label: "p2/fb2", LLM: fb2},
	})
	opts.OnEvent = func(e AgentEvent) { events = append(events, e) }
	opts.OnMessage = func(m llm.Message) error { saved = append(saved, m); return nil }
	_, err := RunAgent(context.Background(), opts, "task")
	if err == nil {
		t.Fatal("RunAgent must fail")
	}
	for _, want := range []string{"primary down", "p1/fb1", "fb1 bad key", "p2/fb2", "fb2 down"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want substring %q", err, want)
		}
	}
	var httpErr *llm.HTTPError
	if !errors.As(err, &httpErr) || httpErr.StatusCode != 503 {
		t.Errorf("err = %v, want *llm.HTTPError 503 (primary error first in the chain)", err)
	}
	if fb1.calls == 0 || fb2.calls == 0 {
		t.Errorf("candidate calls fb1/fb2 = %d/%d, want both tried", fb1.calls, fb2.calls)
	}
	errEvents := collectEvents(events, EventError)
	if len(errEvents) != 1 {
		t.Fatalf("EventError = %d, want 1", len(errEvents))
	}
	for _, want := range []string{"primary down", "p1/fb1", "fb1 bad key", "p2/fb2", "fb2 down"} {
		if !strings.Contains(errEvents[0].Message, want) {
			t.Errorf("EventError message = %q, want substring %q", errEvents[0].Message, want)
		}
	}
	if len(saved) != 1 || saved[0].Role != "user" {
		t.Errorf("saved = %+v, want only the user message (no partial without deltas)", saved)
	}
	if n := len(collectEvents(events, EventFallback)); n != 0 {
		t.Errorf("EventFallback = %d, want 0", n)
	}
}

// Primary отстримил дельты и упал: fallback не пробуется, показанный текст сохраняется как
// partial assistant-сообщение.
func TestRunAgentPrimaryEmittedDeltaThenFailedSavesPartial(t *testing.T) {
	primary := &fbFakeLLM{name: "primary", stream: func(call int, onDelta func(llm.StreamDelta)) (*llm.ChatResponse, error) {
		onDelta(llm.StreamDelta{Type: "text_delta", Text: "primary partial"})
		return fbErr(503, "LLM: HTTP 503 Service Unavailable: stream broke")
	}}
	fb := &fbFakeLLM{name: "fb", chat: func(int, []llm.Message) (*llm.ChatResponse, error) {
		return fbOK("fb ok"), nil
	}}
	var events []AgentEvent
	var saved []llm.Message
	opts := fbOptions(primary, []FallbackLLM{{Provider: "openai", Model: "fb", Label: "p/fb", LLM: fb}})
	opts.OnEvent = func(e AgentEvent) { events = append(events, e) }
	opts.OnMessage = func(m llm.Message) error { saved = append(saved, m); return nil }
	if _, err := RunAgent(context.Background(), opts, "task"); err == nil {
		t.Fatal("RunAgent must fail")
	}
	if fb.calls != 0 {
		t.Errorf("fallback calls = %d, want 0 after emitted primary deltas", fb.calls)
	}
	if len(saved) != 2 || saved[0].Role != "user" || saved[1].Role != "assistant" || saved[1].Content != "primary partial" {
		t.Fatalf("saved = %+v, want user + partial assistant from the primary", saved)
	}
	if len(saved[1].ToolCalls) != 0 || len(saved[1].RawContent) != 0 {
		t.Errorf("partial assistant must have no ToolCalls/RawContent: %+v", saved[1])
	}
	if n := len(collectEvents(events, EventError)); n != 1 {
		t.Errorf("EventError = %d, want 1", n)
	}
	if n := len(collectEvents(events, EventAssistantText)); n != 0 {
		t.Errorf("EventAssistantText = %d, want 0", n)
	}
	if n := len(collectEvents(events, EventAssistantDelta)); n != 1 {
		t.Errorf("EventAssistantDelta = %d, want 1", n)
	}
}
