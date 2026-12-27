package agent

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ares/internal/config"
	"ares/internal/storage"
	"ares/internal/tools"
)

func TestAgentSystemToolHooksPassThrough(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	envMap := map[string]string{
		"AI_API_KEY":          "sk-test",
		"ARES_DATA_DIR":       "./data",
		"ARES_MAX_STEPS":      "10",
		"ARES_LANG":           "en",
		"ARES_TOOL_EXECUTION": " SEQUENTIAL ",
	}
	cfg := config.LoadConfig(envMap, root)
	if cfg.ToolExecution != config.ToolExecutionSequential {
		t.Fatalf("ToolExecution = %q, want %q", cfg.ToolExecution, config.ToolExecutionSequential)
	}
	ping := tools.Tool{
		Name:        "ping",
		Description: "ping",
		Parameters:  []byte(`{"type":"object","properties":{}}`),
		Execute: func(_ context.Context, _ map[string]any, _ tools.ToolContext) (string, error) {
			return "pong", nil
		},
	}
	before, after := 0, 0
	beforeName, afterName := "", ""
	store := storage.New(cfg.DataDir)
	ctx := tools.ToolContext{RootDir: root, WorkspaceDir: root, DataDir: cfg.DataDir, KnowledgeDir: cfg.KnowledgeDir}
	log := &[]recordedCall{}
	scripts := map[RoleName][]fakeStep{
		RoleOrchestrator: {
			{Calls: []fakeCall{{Name: "ping", Args: map[string]any{}}}},
			{Text: "ok"},
		},
	}
	system, err := NewAgentSystem(AgentSystemOptions{
		Config:  &cfg,
		Ctx:     ctx,
		Storage: store,
		Tools:   append(allTools(), ping),
		Env:     envMap,
		BeforeToolCall: func(_ context.Context, call ToolCallInfo, _ tools.ToolContext) (bool, string, bool) {
			before++
			beforeName = call.Name
			return false, "", false
		},
		AfterToolCall: func(_ context.Context, call ToolCallInfo, result string, _ bool) (string, bool) {
			after++
			afterName = call.Name
			return result, false
		},
		LLMFactory: scriptedFactory(scripts, log),
	})
	if err != nil {
		t.Fatalf("NewAgentSystem: %v", err)
	}
	if system.Config.ToolExecution != config.ToolExecutionSequential {
		t.Errorf("system.Config.ToolExecution = %q", system.Config.ToolExecution)
	}
	if _, err := system.Run(context.Background(), RoleOrchestrator, "go", RunOptions{}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if before != 1 || beforeName != "ping" {
		t.Errorf("before = %d (%q), want 1 (ping)", before, beforeName)
	}
	if after != 1 || afterName != "ping" {
		t.Errorf("after = %d (%q), want 1 (ping)", after, afterName)
	}
}

func TestAgentSystemSequentialToolExecution(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	envMap := map[string]string{
		"AI_API_KEY":          "sk-test",
		"ARES_DATA_DIR":       "./data",
		"ARES_MAX_STEPS":      "10",
		"ARES_LANG":           "en",
		"ARES_TOOL_EXECUTION": "sequential",
	}
	cfg := config.LoadConfig(envMap, root)
	bStarted := make(chan struct{})
	var mu sync.Mutex
	var order []string
	record := func(s string) {
		mu.Lock()
		order = append(order, s)
		mu.Unlock()
	}
	toolA := tools.Tool{
		Name:        "seq_a",
		Description: "a",
		Parameters:  []byte(`{"type":"object","properties":{}}`),
		Execute: func(_ context.Context, _ map[string]any, _ tools.ToolContext) (string, error) {
			record("start a")
			select {
			case <-bStarted:
				record("a saw b")
			case <-time.After(100 * time.Millisecond):
			}
			record("end a")
			return "A", nil
		},
	}
	toolB := tools.Tool{
		Name:        "seq_b",
		Description: "b",
		Parameters:  []byte(`{"type":"object","properties":{}}`),
		Execute: func(_ context.Context, _ map[string]any, _ tools.ToolContext) (string, error) {
			close(bStarted)
			record("start b")
			record("end b")
			return "B", nil
		},
	}
	store := storage.New(cfg.DataDir)
	ctx := tools.ToolContext{RootDir: root, WorkspaceDir: root, DataDir: cfg.DataDir, KnowledgeDir: cfg.KnowledgeDir}
	log := &[]recordedCall{}
	scripts := map[RoleName][]fakeStep{
		RoleOrchestrator: {
			{Calls: []fakeCall{{Name: "seq_a", Args: map[string]any{}}, {Name: "seq_b", Args: map[string]any{}}}},
			{Text: "ok"},
		},
	}
	system, err := NewAgentSystem(AgentSystemOptions{
		Config:     &cfg,
		Ctx:        ctx,
		Storage:    store,
		Tools:      append(allTools(), toolA, toolB),
		Env:        envMap,
		LLMFactory: scriptedFactory(scripts, log),
	})
	if err != nil {
		t.Fatalf("NewAgentSystem: %v", err)
	}
	out, err := system.Run(context.Background(), RoleOrchestrator, "go", RunOptions{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.StopReason != StopFinal || out.Steps != 2 {
		t.Fatalf("outcome = %+v", out)
	}
	mu.Lock()
	gotOrder := ""
	if len(order) > 0 {
		for i, s := range order {
			if i > 0 {
				gotOrder += ","
			}
			gotOrder += s
		}
	}
	mu.Unlock()
	if gotOrder != "start a,end a,start b,end b" {
		t.Errorf("execution order = %q, want sequential source order", gotOrder)
	}
}

func TestAgentSystemOnEventSerialized(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	envMap := map[string]string{
		"AI_API_KEY":     "sk-test",
		"ARES_DATA_DIR":  "./data",
		"ARES_MAX_STEPS": "10",
		"ARES_LANG":      "en",
	}
	cfg := config.LoadConfig(envMap, root)
	quick := tools.Tool{
		Name:        "quick_tool",
		Description: "quick",
		Parameters:  []byte(`{"type":"object","properties":{}}`),
		Execute: func(_ context.Context, _ map[string]any, _ tools.ToolContext) (string, error) {
			return "quick-done", nil
		},
	}
	var inFlight, maxInFlight int32
	var seenMu sync.Mutex
	seen := map[string]int{}
	onEvent := func(ev AgentEvent) {
		cur := atomic.AddInt32(&inFlight, 1)
		for {
			m := atomic.LoadInt32(&maxInFlight)
			if cur <= m || atomic.CompareAndSwapInt32(&maxInFlight, m, cur) {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
		seenMu.Lock()
		seen[ev.Type]++
		seenMu.Unlock()
		atomic.AddInt32(&inFlight, -1)
	}
	store := storage.New(cfg.DataDir)
	ctx := tools.ToolContext{RootDir: root, WorkspaceDir: root, DataDir: cfg.DataDir, KnowledgeDir: cfg.KnowledgeDir}
	log := &[]recordedCall{}
	scripts := map[RoleName][]fakeStep{
		RoleOrchestrator: {
			{Calls: []fakeCall{
				{Name: "delegate", Args: map[string]any{"agent": "worker", "description": "subtask", "prompt": "do it"}},
				{Name: "quick_tool", Args: map[string]any{}},
			}},
			{Text: "final"},
		},
		RoleWorker: {{Text: "sub done"}},
	}
	system, err := NewAgentSystem(AgentSystemOptions{
		Config:     &cfg,
		Ctx:        ctx,
		Storage:    store,
		Tools:      append(allTools(), quick),
		Env:        envMap,
		OnEvent:    onEvent,
		LLMFactory: scriptedFactory(scripts, log),
	})
	if err != nil {
		t.Fatalf("NewAgentSystem: %v", err)
	}
	if _, err := system.Run(context.Background(), RoleOrchestrator, "go", RunOptions{OnEvent: onEvent}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got := atomic.LoadInt32(&maxInFlight); got != 1 {
		t.Errorf("max concurrent OnEvent callbacks = %d, want 1", got)
	}
	if seen[EventSubagentStart] == 0 || seen[EventSubagentEnd] == 0 || seen[EventToolResult] == 0 {
		t.Errorf("missing events: %v", seen)
	}
}
