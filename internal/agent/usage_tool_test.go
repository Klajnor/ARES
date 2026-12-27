package agent

import (
	"context"
	"testing"
	"time"

	"ares/internal/llm"
	"ares/internal/tools"
)

// TestToolUsageRecordAndEventDuration: исполненный инструмент пишет запись Kind="tool"
// с именем и DurationMs > 0 и отдаёт DurationMs в EventToolResult.
func TestToolUsageRecordAndEventDuration(t *testing.T) {
	t.Parallel()
	registry := tools.NewRegistry()
	_ = registry.Register(tools.Tool{
		Name: "slow_tool",
		Execute: func(_ context.Context, _ map[string]any, _ tools.ToolContext) (string, error) {
			time.Sleep(15 * time.Millisecond)
			return "slow-ok", nil
		},
	})
	fake := &queueFakeLLM{steps: []queueStep{
		{text: "зову", calls: []llm.ToolCall{hookCall("c1", "slow_tool", `{}`)}},
		{text: "готово"},
	}}
	var events []AgentEvent
	var usages []llm.UsageRecord
	_, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		Registry:     registry,
		SystemPrompt: "sys",
		MaxSteps:     3,
		SessionID:    "sess-usage",
		OnEvent:      func(e AgentEvent) { events = append(events, e) },
		OnUsage:      func(r llm.UsageRecord) { usages = append(usages, r) },
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	var toolRec *llm.UsageRecord
	llmRecs := 0
	for i := range usages {
		if usages[i].Kind == "tool" {
			if toolRec != nil {
				t.Fatalf("несколько tool-записей: %+v", usages)
			}
			toolRec = &usages[i]
			continue
		}
		if usages[i].Kind == "" {
			llmRecs++
		}
	}
	if toolRec == nil {
		t.Fatalf("нет tool-записи usage: %+v", usages)
	}
	if toolRec.SessionID != "sess-usage" || toolRec.Role != "worker" || toolRec.Tool != "slow_tool" || toolRec.DurationMs < 10 || toolRec.Timestamp == "" {
		t.Errorf("tool-запись = %+v", *toolRec)
	}
	if llmRecs != 2 {
		t.Errorf("LLM-записей = %d, want 2: %+v", llmRecs, usages)
	}
	var res *AgentEvent
	for i := range events {
		if events[i].Type == EventToolResult && events[i].Name == "slow_tool" {
			res = &events[i]
		}
	}
	if res == nil {
		t.Fatalf("нет EventToolResult slow_tool: %+v", events)
	}
	if res.DurationMs < 10 || res.DurationMs != toolRec.DurationMs {
		t.Errorf("EventToolResult.DurationMs = %d, запись = %d", res.DurationMs, toolRec.DurationMs)
	}
}

// TestToolNotExecutedOnCancelNoUsage: отменённый ctx — инструмент не исполняется,
// tool-запись не пишется, DurationMs события = 0.
func TestToolNotExecutedOnCancelNoUsage(t *testing.T) {
	t.Parallel()
	executed := false
	registry := tools.NewRegistry()
	_ = registry.Register(tools.Tool{
		Name: "slow_tool",
		Execute: func(_ context.Context, _ map[string]any, _ tools.ToolContext) (string, error) {
			executed = true
			return "ok", nil
		},
	})
	fake := &queueFakeLLM{steps: []queueStep{
		{text: "зову", calls: []llm.ToolCall{hookCall("c1", "slow_tool", `{}`)}},
		{text: "готово"},
	}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var events []AgentEvent
	var usages []llm.UsageRecord
	_, _ = RunAgent(ctx, RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		Registry:     registry,
		SystemPrompt: "sys",
		MaxSteps:     3,
		OnEvent:      func(e AgentEvent) { events = append(events, e) },
		OnUsage:      func(r llm.UsageRecord) { usages = append(usages, r) },
	}, "hi")
	if executed {
		t.Error("инструмент не должен исполняться при отменённом ctx")
	}
	for _, rec := range usages {
		if rec.Kind == "tool" {
			t.Errorf("при отмене не должно быть tool-записи: %+v", rec)
		}
	}
	for _, e := range events {
		if e.Type == EventToolResult && e.DurationMs != 0 {
			t.Errorf("DurationMs при отмене = %d, want 0", e.DurationMs)
		}
	}
}
