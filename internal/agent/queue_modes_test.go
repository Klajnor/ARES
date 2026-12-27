package agent

import (
	"context"
	"strings"
	"testing"

	"ares/internal/llm"
)

func userContents(messages []llm.Message) []string {
	var out []string
	for _, m := range messages {
		if m.Role == "user" {
			out = append(out, m.Content)
		}
	}
	return out
}

func TestMessageQueueTakeOne(t *testing.T) {
	t.Parallel()
	var nilQueue *MessageQueue
	if nilQueue.takeSteeringOne() != nil || nilQueue.takeFollowUpOne() != nil {
		t.Fatal("nil queue takeOne must be nil")
	}

	q := NewMessageQueue()
	q.Steer("s1")
	q.Steer("s2")
	q.FollowUp("f1")
	q.FollowUp("f2")
	if got := q.takeSteeringOne(); len(got) != 1 || got[0] != "s1" {
		t.Fatalf("takeSteeringOne = %v", got)
	}
	if s, f := q.Pending(); s != 1 || f != 2 {
		t.Fatalf("pending = %d, %d", s, f)
	}
	if got := q.takeSteeringOne(); len(got) != 1 || got[0] != "s2" {
		t.Fatalf("takeSteeringOne second = %v", got)
	}
	if got := q.takeSteeringOne(); got != nil {
		t.Fatalf("takeSteeringOne empty = %v", got)
	}
	if got := q.takeFollowUpOne(); len(got) != 1 || got[0] != "f1" {
		t.Fatalf("takeFollowUpOne = %v", got)
	}
	if s, f := q.Pending(); s != 0 || f != 1 {
		t.Fatalf("pending = %d, %d", s, f)
	}
	// Drain по-прежнему забирает всё оставшееся.
	if got := q.Drain(); len(got) != 1 || got[0] != "f2" {
		t.Fatalf("Drain = %v", got)
	}
}

func TestRunAgentSteeringOneAtATime(t *testing.T) {
	t.Parallel()
	q := NewMessageQueue()
	fake := &queueFakeLLM{steps: []queueStep{
		{text: "first", after: func() { q.Steer("msg1"); q.Steer("msg2") }},
		{text: "second"},
		{text: "third"},
	}}
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		SystemPrompt: "sys",
		MaxSteps:     10,
		Queue:        q,
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if len(fake.calls) != 3 || result.StopReason != StopFinal || result.Steps != 3 {
		t.Fatalf("calls=%d result=%+v", len(fake.calls), result)
	}
	if got := lastUserContent(fake.calls[1]); got != "msg1" {
		t.Fatalf("second call last user = %q, want msg1", got)
	}
	for _, m := range fake.calls[1] {
		if m.Role == "user" && m.Content == "msg2" {
			t.Fatal("msg2 injected before msg1 was consumed")
		}
	}
	if got := lastUserContent(fake.calls[2]); got != "msg2" {
		t.Fatalf("third call last user = %q, want msg2", got)
	}
	if s, f := q.Pending(); s != 0 || f != 0 {
		t.Fatalf("pending after run = %d, %d", s, f)
	}
}

func TestRunAgentSteeringAllMode(t *testing.T) {
	t.Parallel()
	q := NewMessageQueue()
	fake := &queueFakeLLM{steps: []queueStep{
		{text: "first", after: func() { q.Steer("msg1"); q.Steer("msg2") }},
		{text: "final"},
	}}
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		SystemPrompt: "sys",
		MaxSteps:     10,
		Queue:        q,
		SteeringMode: " ALL ",
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if len(fake.calls) != 2 || result.StopReason != StopFinal || result.Steps != 2 {
		t.Fatalf("calls=%d result=%+v", len(fake.calls), result)
	}
	users := userContents(fake.calls[1])
	if strings.Join(users, "|") != "hi|msg1|msg2" {
		t.Fatalf("second call users = %v, want [hi msg1 msg2]", users)
	}
}

func TestRunAgentSteeringUnknownModeIsOneAtATime(t *testing.T) {
	t.Parallel()
	q := NewMessageQueue()
	fake := &queueFakeLLM{steps: []queueStep{
		{text: "first", after: func() { q.Steer("msg1"); q.Steer("msg2") }},
		{text: "second"},
		{text: "third"},
	}}
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		SystemPrompt: "sys",
		MaxSteps:     10,
		Queue:        q,
		SteeringMode: "bogus",
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if len(fake.calls) != 3 || result.StopReason != StopFinal {
		t.Fatalf("calls=%d result=%+v", len(fake.calls), result)
	}
	if got := lastUserContent(fake.calls[1]); got != "msg1" {
		t.Fatalf("second call last user = %q, want msg1", got)
	}
}

func TestRunAgentFollowUpOneAtATime(t *testing.T) {
	t.Parallel()
	q := NewMessageQueue()
	fake := &queueFakeLLM{steps: []queueStep{
		{text: "first", after: func() { q.FollowUp("f1"); q.FollowUp("f2") }},
		{text: "second"},
		{text: "third"},
	}}
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		SystemPrompt: "sys",
		MaxSteps:     10,
		Queue:        q,
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if len(fake.calls) != 3 || result.StopReason != StopFinal || result.Steps != 3 {
		t.Fatalf("calls=%d result=%+v", len(fake.calls), result)
	}
	if got := lastUserContent(fake.calls[1]); got != "f1" {
		t.Fatalf("second call last user = %q, want f1", got)
	}
	for _, m := range fake.calls[1] {
		if m.Role == "user" && m.Content == "f2" {
			t.Fatal("f2 injected before f1 was consumed")
		}
	}
	if got := lastUserContent(fake.calls[2]); got != "f2" {
		t.Fatalf("third call last user = %q, want f2", got)
	}
}

func TestRunAgentFollowUpAllMode(t *testing.T) {
	t.Parallel()
	q := NewMessageQueue()
	fake := &queueFakeLLM{steps: []queueStep{
		{text: "first", after: func() { q.FollowUp("f1"); q.FollowUp("f2") }},
		{text: "final"},
	}}
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		SystemPrompt: "sys",
		MaxSteps:     10,
		Queue:        q,
		FollowUpMode: "all",
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if len(fake.calls) != 2 || result.StopReason != StopFinal || result.Steps != 2 {
		t.Fatalf("calls=%d result=%+v", len(fake.calls), result)
	}
	users := userContents(fake.calls[1])
	if strings.Join(users, "|") != "hi|f1|f2" {
		t.Fatalf("second call users = %v, want [hi f1 f2]", users)
	}
}
