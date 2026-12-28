package agent

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"ares/internal/llm"
	"ares/internal/tools"
)

type countingTool struct {
	mu    sync.Mutex
	calls int
}

func (c *countingTool) add() {
	c.mu.Lock()
	c.calls++
	c.mu.Unlock()
}

func (c *countingTool) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls
}

func pingRegistry(counter *countingTool) *tools.Registry {
	reg := tools.NewRegistry()
	_ = reg.Register(tools.Tool{
		Name:        "ping_tool",
		Description: "ping",
		Parameters:  []byte(`{"type":"object","properties":{}}`),
		Execute: func(context.Context, map[string]any, tools.ToolContext) (string, error) {
			counter.add()
			return "pong", nil
		},
	})
	return reg
}

// budgetFakeLLM — fake без ChatStream: каждый Chat возвращает tool_call ping_tool и Usage.CostUSD=cost.
type budgetFakeLLM struct {
	mu    sync.Mutex
	calls int
	cost  float64
}

func (f *budgetFakeLLM) Chat(_ context.Context, _ []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	f.mu.Lock()
	f.calls++
	n := f.calls
	f.mu.Unlock()
	call := llm.ToolCall{ID: fmt.Sprintf("c%d", n), Type: "function", Function: llm.FunctionCall{Name: "ping_tool", Arguments: "{}"}}
	return &llm.ChatResponse{
		Message: llm.Message{Role: "assistant", Content: "step", ToolCalls: []llm.ToolCall{call}},
		Usage:   &llm.Usage{PromptTokens: 100, CompletionTokens: 20, TotalTokens: 120, CostUSD: f.cost},
	}, nil
}

func (f *budgetFakeLLM) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

// toolCallsPaired: у каждого assistant-сообщения с tool_calls есть парный role:"tool" результат
// для каждого ToolCallID (в любом последующем сообщении истории).
func toolCallsPaired(messages []llm.Message) bool {
	for i, m := range messages {
		if m.Role != "assistant" || len(m.ToolCalls) == 0 {
			continue
		}
		for _, call := range m.ToolCalls {
			found := false
			for j := i + 1; j < len(messages); j++ {
				if messages[j].Role == "tool" && messages[j].ToolCallID == call.ID {
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
	}
	return true
}

func TestToolCallsPairedHelperNonVacuous(t *testing.T) {
	broken := []llm.Message{
		{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "x1"}}},
		{Role: "user", Content: "no tool result"},
	}
	if toolCallsPaired(broken) {
		t.Fatal("toolCallsPaired must reject unpaired tool_call")
	}
	fixed := append([]llm.Message{broken[0]}, llm.Message{Role: "tool", ToolCallID: "x1", Content: "ok"})
	if !toolCallsPaired(fixed) {
		t.Fatal("toolCallsPaired must accept paired tool_call")
	}
}

func TestRunAgentBudgetStopsBeforeStepAndPrepare(t *testing.T) {
	counter := &countingTool{}
	fake := &budgetFakeLLM{cost: 0.02}
	var prepareCalls atomic.Int32
	var evMu sync.Mutex
	var events []AgentEvent
	res, err := RunAgent(context.Background(), RunAgentOptions{
		Role:       RoleWorker,
		LLM:        fake,
		Registry:   pingRegistry(counter),
		MaxSteps:   20,
		MaxCostUSD: 0.05,
		OnUsage:    nil, // трекер обязан работать и без колбэка OnUsage
		PrepareRequest: func(context.Context, []llm.Message) ([]llm.Message, error) {
			prepareCalls.Add(1)
			return nil, nil
		},
		OnEvent: func(e AgentEvent) {
			evMu.Lock()
			events = append(events, e)
			evMu.Unlock()
		},
	}, "do work")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if res == nil || res.StopReason != StopBudget || res.Steps != 3 {
		t.Fatalf("result = %+v, want StopBudget Steps=3", res)
	}
	if got := fake.callCount(); got != 3 {
		t.Errorf("fake.Chat calls = %d, want 3", got)
	}
	if got := prepareCalls.Load(); got != 3 {
		t.Errorf("PrepareRequest calls = %d, want 3 (проверка бюджета ДО prepareRequest)", got)
	}
	if got := counter.count(); got != 3 {
		t.Errorf("ping_tool calls = %d, want 3", got)
	}
	doneCount := 0
	for _, e := range events {
		if e.Type == EventDone {
			doneCount++
			if e.StopReason != StopBudget || e.Steps != 3 {
				t.Errorf("EventDone = %+v, want StopBudget Steps=3", e)
			}
		}
	}
	if doneCount != 1 {
		t.Errorf("EventDone count = %d, want 1", doneCount)
	}
	if !toolCallsPaired(res.Messages) {
		t.Errorf("в res.Messages есть непарные tool_calls: %+v", res.Messages)
	}
}

func TestRunAgentZeroBudgetKeepsMaxSteps(t *testing.T) {
	counter := &countingTool{}
	fake := &budgetFakeLLM{cost: 0.02}
	res, err := RunAgent(context.Background(), RunAgentOptions{
		Role:       RoleWorker,
		LLM:        fake,
		Registry:   pingRegistry(counter),
		MaxSteps:   3,
		MaxCostUSD: 0,
	}, "do work")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if res == nil || res.StopReason != StopMaxSteps || res.Steps != 3 {
		t.Fatalf("result = %+v, want StopMaxSteps Steps=3 (при бюджете 0 поведение прежнее)", res)
	}
	if got := fake.callCount(); got != 3 {
		t.Errorf("fake.Chat calls = %d, want 3", got)
	}
}

// scriptedBudgetLLM — fake для сквозных тестов бюджета AgentSystem:
// с textOnEven=true: нечётные вызовы возвращают tool_call, чётные — финальный текст;
// с textOnEven=false: каждый вызов возвращает tool_call.
type scriptedBudgetLLM struct {
	mu         sync.Mutex
	calls      int
	cost       float64
	toolName   string
	args       string
	final      string
	textOnEven bool
}

func (f *scriptedBudgetLLM) Chat(_ context.Context, _ []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	f.mu.Lock()
	f.calls++
	n := f.calls
	f.mu.Unlock()
	withTool := !f.textOnEven || n%2 == 1
	if withTool {
		return &llm.ChatResponse{
			Message: llm.Message{Role: "assistant", Content: "step", ToolCalls: []llm.ToolCall{{ID: fmt.Sprintf("%s-%d", f.toolName, n), Type: "function", Function: llm.FunctionCall{Name: f.toolName, Arguments: f.args}}}},
			Usage:   &llm.Usage{CostUSD: f.cost},
		}, nil
	}
	return &llm.ChatResponse{
		Message: llm.Message{Role: "assistant", Content: f.final},
		Usage:   &llm.Usage{CostUSD: f.cost},
	}, nil
}

func (f *scriptedBudgetLLM) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

const budgetAgentsJSON = `{
	"default_agent": "orchestrator_smart",
	"agents": {
		"orchestrator_smart": {"max_cost_usd": 0.05, "max_steps": 10},
		"worker": {"max_steps": 8}
	}
}`

func TestAgentSystemSharedBudgetWithSubagent(t *testing.T) {
	parent := &scriptedBudgetLLM{cost: 0, toolName: "delegate", args: `{"agent":"worker","description":"sub work","prompt":"do sub steps"}`, final: "parent second", textOnEven: true}
	sub := &scriptedBudgetLLM{cost: 0.03, toolName: "self_read", args: `{"path":"note.txt"}`, final: "sub done"}
	env := newExploreTestEnv(t, budgetAgentsJSON, func(role RoleName, _ string) LlmLike {
		switch role {
		case RoleOrchestratorSmart:
			return parent
		case RoleWorker:
			return sub
		}
		return &scriptedBudgetLLM{final: "unexpected"}
	}, "")
	if err := os.WriteFile(filepath.Join(env.rootDir, "note.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	outcome, err := env.system.Run(context.Background(), RoleOrchestratorSmart, "start", RunOptions{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if outcome == nil || outcome.StopReason != StopBudget {
		t.Fatalf("outcome = %+v, want StopReason=budget (бюджет исчерпан субагентом)", outcome)
	}
	if got := parent.count(); got != 1 {
		t.Errorf("parent LLM calls = %d, want 1 (второй вызов после субагента не делается)", got)
	}
	if got := sub.count(); got != 2 {
		t.Errorf("subagent LLM calls = %d, want 2 (0.03+0.03 >= 0.05 → стоп до 3-го шага)", got)
	}
	stats, err := env.store.UsageStats(outcome.SessionID)
	if err != nil {
		t.Fatalf("UsageStats: %v", err)
	}
	if math.Abs(stats.Totals.CostUSD-0.06) > 1e-6 {
		t.Errorf("UsageStats cost = %v, want 0.06", stats.Totals.CostUSD)
	}
	msgs, err := env.store.GetMessages(outcome.SessionID)
	if err != nil {
		t.Fatalf("GetMessages: %v", err)
	}
	if !toolCallsPaired(msgs) {
		t.Errorf("в истории родителя непарные tool_calls: %+v", msgs)
	}
	sawBudgetNote := false
	for _, m := range msgs {
		if strings.Contains(m.Content, "parent second") {
			t.Errorf("родитель не должен был делать второй LLM-вызов, найдено: %q", m.Content)
		}
		if m.Role == "tool" && strings.Contains(m.Content, "cost budget limit") {
			sawBudgetNote = true
		}
	}
	if !sawBudgetNote {
		t.Errorf("tool-результат delegate без заметки о лимите бюджета: %+v", msgs)
	}

	// Следующий ход той же сессии получает свежий трекер (spent=0): родитель делает новый
	// LLM-вызов (call #2 → финальный текст) и завершается штатно, а не стопом Steps=0.
	outcome2, err := env.system.Run(context.Background(), RoleOrchestratorSmart, "continue", RunOptions{SessionID: outcome.SessionID})
	if err != nil {
		t.Fatalf("Run (второй ход): %v", err)
	}
	if outcome2 == nil || outcome2.StopReason != StopFinal || outcome2.Steps != 1 {
		t.Fatalf("второй ход = %+v, want StopFinal Steps=1 (свежий бюджет на ход)", outcome2)
	}
	if got := parent.count(); got != 2 {
		t.Errorf("parent LLM calls после второго хода = %d, want 2", got)
	}
}

func TestAgentSystemBudgetPriorityRoleOverGlobal(t *testing.T) {
	agentsJSON := `{"agents": {"worker": {"max_cost_usd": 0.05, "max_steps": 25}}}`
	fake := &budgetFakeLLM{cost: 0.02}
	env := newExploreTestEnv(t, agentsJSON, func(RoleName, string) LlmLike { return fake }, "")
	// Глобальный лимит выше ролевого — действует max_cost_usd роли (0.05 > 0.50 проигрывает).
	env.system.Config.MaxCostUSD = 0.50
	outcome, err := env.system.Run(context.Background(), RoleWorker, "start", RunOptions{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if outcome.StopReason != StopBudget || outcome.Steps != 3 {
		t.Fatalf("ролевой приоритет: outcome = %+v, want StopBudget Steps=3 (0.06 >= 0.05)", outcome)
	}
	if got := fake.callCount(); got != 3 {
		t.Errorf("calls = %d, want 3", got)
	}

	// У роли max_cost_usd не задан (0) — действует глобальный ARES_MAX_COST_USD (0.035).
	globalFake := &budgetFakeLLM{cost: 0.02}
	envGlobal := newExploreTestEnv(t, `{"agents": {"worker": {"max_steps": 25}}}`, func(RoleName, string) LlmLike { return globalFake }, "")
	envGlobal.system.Config.MaxCostUSD = 0.035
	outcomeGlobal, err := envGlobal.system.Run(context.Background(), RoleWorker, "start", RunOptions{})
	if err != nil {
		t.Fatalf("Run (global): %v", err)
	}
	if outcomeGlobal.StopReason != StopBudget || outcomeGlobal.Steps != 2 {
		t.Fatalf("глобальный лимит: outcome = %+v, want StopBudget Steps=2 (0.04 >= 0.035)", outcomeGlobal)
	}
	if got := globalFake.callCount(); got != 2 {
		t.Errorf("calls = %d, want 2", got)
	}
}
