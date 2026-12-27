package agent

import (
	"context"
	"testing"

	"ares/internal/config"
	"ares/internal/llm"
	"ares/internal/storage"
	"ares/internal/tools"
)

func TestAgentSystemPrepareRequestAndFinishTurnHooks(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	envMap := map[string]string{
		"AI_API_KEY":     "sk-test",
		"ARES_DATA_DIR":  "./data",
		"ARES_MAX_STEPS": "10",
		"ARES_LANG":      "en",
	}
	cfg := config.LoadConfig(envMap, root)
	ping := tools.Tool{
		Name:        "ping",
		Description: "ping",
		Parameters:  []byte(`{"type":"object","properties":{}}`),
		Execute: func(_ context.Context, _ map[string]any, _ tools.ToolContext) (string, error) {
			return "pong", nil
		},
	}
	prepareCalls := 0
	finishCalls := 0
	var gotMsg llm.Message
	var gotSummaries []ToolResultSummary
	store := storage.New(cfg.DataDir)
	ctx := tools.ToolContext{RootDir: root, WorkspaceDir: root, DataDir: cfg.DataDir, KnowledgeDir: cfg.KnowledgeDir}
	log := &[]recordedCall{}
	scripts := map[RoleName][]fakeStep{
		RoleOrchestrator: {
			{Calls: []fakeCall{{Name: "ping", Args: map[string]any{}}}},
			{Text: "never reached"},
		},
	}
	system, err := NewAgentSystem(AgentSystemOptions{
		Config:  &cfg,
		Ctx:     ctx,
		Storage: store,
		Tools:   append(allTools(), ping),
		Env:     envMap,
		PrepareRequest: func(_ context.Context, messages []llm.Message) ([]llm.Message, error) {
			prepareCalls++
			replaced := append([]llm.Message(nil), messages...)
			replaced = append(replaced, llm.Message{Role: "user", Content: "prepared-marker"})
			return replaced, nil
		},
		FinishTurn: func(_ context.Context, message llm.Message, toolResults []ToolResultSummary) (string, error) {
			finishCalls++
			gotMsg = message
			gotSummaries = append([]ToolResultSummary(nil), toolResults...)
			return "end", nil
		},
		LLMFactory: scriptedFactory(scripts, log),
	})
	if err != nil {
		t.Fatalf("NewAgentSystem: %v", err)
	}
	out, err := system.Run(context.Background(), RoleOrchestrator, "go", RunOptions{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.StopReason != StopFinal || out.Steps != 1 {
		t.Fatalf("outcome = %+v, want StopFinal Steps=1 (FinishTurn end)", out)
	}
	if prepareCalls != 1 {
		t.Errorf("PrepareRequest calls = %d, want 1", prepareCalls)
	}
	if len(*log) != 1 {
		t.Fatalf("LLM calls = %d, want 1 (end stops before next step)", len(*log))
	}
	seenMarker := false
	for _, m := range (*log)[0].Messages {
		if m.Role == "user" && m.Content == "prepared-marker" {
			seenMarker = true
		}
	}
	if !seenMarker {
		t.Errorf("PrepareRequest replacement not seen by LLM: %+v", (*log)[0].Messages)
	}
	if finishCalls != 1 {
		t.Errorf("FinishTurn calls = %d, want 1", finishCalls)
	}
	if gotMsg.Role != "assistant" || len(gotMsg.ToolCalls) != 1 {
		t.Errorf("FinishTurn assistant message = %+v", gotMsg)
	}
	if len(gotSummaries) != 1 || gotSummaries[0].Name != "ping" || gotSummaries[0].Result != "pong" || gotSummaries[0].IsError {
		t.Errorf("FinishTurn tool summaries = %+v", gotSummaries)
	}
}

func runQueueModeScenario(t *testing.T, env map[string]string, enqueue func(q *MessageQueue)) int {
	t.Helper()
	root := t.TempDir()
	envMap := map[string]string{
		"AI_API_KEY":     "sk-test",
		"ARES_DATA_DIR":  "./data",
		"ARES_MAX_STEPS": "10",
		"ARES_LANG":      "en",
	}
	for k, v := range env {
		envMap[k] = v
	}
	cfg := config.LoadConfig(envMap, root)
	store := storage.New(cfg.DataDir)
	ctx := tools.ToolContext{RootDir: root, WorkspaceDir: root, DataDir: cfg.DataDir, KnowledgeDir: cfg.KnowledgeDir}
	log := &[]recordedCall{}
	scripts := map[RoleName][]fakeStep{
		RoleOrchestrator: {
			{Text: "first"},
			{Text: "second"},
			{Text: "third"},
		},
	}
	system, err := NewAgentSystem(AgentSystemOptions{
		Config:     &cfg,
		Ctx:        ctx,
		Storage:    store,
		Tools:      allTools(),
		Env:        envMap,
		LLMFactory: scriptedFactory(scripts, log),
	})
	if err != nil {
		t.Fatalf("NewAgentSystem: %v", err)
	}
	q := NewMessageQueue()
	enqueue(q)
	if _, err := system.Run(context.Background(), RoleOrchestrator, "go", RunOptions{Queue: q}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	return len(*log)
}

func TestAgentSystemQueueModesFromConfig(t *testing.T) {
	t.Parallel()
	enqueueSteers := func(q *MessageQueue) {
		q.Steer("s1")
		q.Steer("s2")
	}
	enqueueFollowUps := func(q *MessageQueue) {
		q.FollowUp("f1")
		q.FollowUp("f2")
	}

	dir := t.TempDir()
	if cfg := config.LoadConfig(map[string]string{"ARES_STEERING_MODE": " ALL ", "ARES_FOLLOWUP_MODE": " one-at-a-time "}, dir); cfg.SteeringMode != config.QueuePollAll || cfg.FollowUpMode != config.QueuePollOneAtATime {
		t.Fatalf("normalized modes = %q/%q, want all/one-at-a-time", cfg.SteeringMode, cfg.FollowUpMode)
	}

	// Steering: "all" injects both queued steers in one poll (2 LLM calls), default one-at-a-time needs a third.
	if got := runQueueModeScenario(t, map[string]string{"ARES_STEERING_MODE": "all"}, enqueueSteers); got != 2 {
		t.Errorf("steering all: LLM calls = %d, want 2", got)
	}
	if got := runQueueModeScenario(t, nil, enqueueSteers); got != 3 {
		t.Errorf("steering default: LLM calls = %d, want 3", got)
	}

	// Follow-up: "all" injects both in one poll (2 LLM calls), default one-at-a-time needs a third.
	if got := runQueueModeScenario(t, map[string]string{"ARES_FOLLOWUP_MODE": "all"}, enqueueFollowUps); got != 2 {
		t.Errorf("follow-up all: LLM calls = %d, want 2", got)
	}
	if got := runQueueModeScenario(t, map[string]string{"ARES_FOLLOWUP_MODE": "bogus"}, enqueueFollowUps); got != 3 {
		t.Errorf("follow-up invalid: LLM calls = %d, want 3", got)
	}
}
