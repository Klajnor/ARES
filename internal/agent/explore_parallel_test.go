package agent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ares/internal/config"
	"ares/internal/llm"
	"ares/internal/storage"
	"ares/internal/tools"
)

type safeEventLog struct {
	mu     sync.Mutex
	events []AgentEvent
}

func (l *safeEventLog) add(e AgentEvent) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, e)
}

func (l *safeEventLog) snapshot() []AgentEvent {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]AgentEvent(nil), l.events...)
}

type exploreTestEnv struct {
	rootDir     string
	settingsDir string
	dataDir     string
	cfg         config.Config
	store       *storage.Store
	system      *AgentSystem
	events      *safeEventLog
}

func newExploreTestEnv(t *testing.T, agentsJSON string, factory func(RoleName, string) LlmLike, toolExecution string, extraTools ...tools.Tool) *exploreTestEnv {
	t.Helper()
	rootDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(rootDir, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	settingsDir := t.TempDir()
	if agentsJSON != "" {
		if err := os.WriteFile(filepath.Join(settingsDir, "agents.json"), []byte(agentsJSON), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	dataDir := filepath.Join(t.TempDir(), "data")
	env := map[string]string{
		"AI_API_KEY":     "sk-test",
		"ARES_DATA_DIR":  dataDir,
		"ARES_HOME":      settingsDir,
		"ARES_LANG":      "en",
		"ARES_MAX_STEPS": "10",
	}
	cfg := config.LoadConfig(env, rootDir)
	cfg.SettingsDir = settingsDir
	if toolExecution != "" {
		cfg.ToolExecution = toolExecution
	}
	tctx := tools.ToolContext{
		RootDir: rootDir, WorkspaceDir: rootDir, WorkspaceDirs: []string{rootDir},
		DataDir: cfg.DataDir, KnowledgeDir: cfg.KnowledgeDir,
	}
	store := storage.New(cfg.DataDir)
	all := append(allTools(), extraTools...)
	events := &safeEventLog{}
	system, err := NewAgentSystem(AgentSystemOptions{
		Config: &cfg, Ctx: tctx, Storage: store, Tools: all, Env: env,
		LLMFactory: factory,
		OnEvent:    events.add,
	})
	if err != nil {
		t.Fatalf("NewAgentSystem: %v", err)
	}
	return &exploreTestEnv{rootDir: rootDir, settingsDir: settingsDir, dataDir: dataDir, cfg: cfg, store: store, system: system, events: events}
}

func delegateToolCall(id, agent, prompt string) llm.ToolCall {
	args := `{"agent":"` + agent + `","description":"d-` + id + `","prompt":"` + prompt + `"}`
	return llm.ToolCall{ID: id, Type: "function", Function: llm.FunctionCall{Name: "delegate", Arguments: args}}
}

// parentScriptLLM — fake родителя: шаг 0 отдаёт заданные вызовы, шаг 1 проверяет,
// что в истории есть tool-результаты для всех ID, и отдаёт финальный текст.
type parentScriptLLM struct {
	mu       sync.Mutex
	first    []llm.ToolCall
	final    string
	step     int
	sawIDs   []string
	sawAll   bool
	sawOrder []string
	onFirst  func()
}

func (p *parentScriptLLM) Chat(_ context.Context, messages []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	p.mu.Lock()
	step := p.step
	p.step++
	p.mu.Unlock()
	if step == 0 {
		if p.onFirst != nil {
			p.onFirst()
		}
		return &llm.ChatResponse{Message: llm.Message{Role: "assistant", ToolCalls: p.first}, FinishReason: "stop"}, nil
	}
	var order []string
	seen := map[string]bool{}
	for _, m := range messages {
		if m.Role == "tool" && m.ToolCallID != "" {
			order = append(order, m.ToolCallID)
			seen[m.ToolCallID] = true
		}
	}
	for _, c := range p.first {
		if !seen[c.ID] {
			p.mu.Lock()
			p.sawAll = false
			p.mu.Unlock()
			return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: p.final}, FinishReason: "stop"}, nil
		}
	}
	p.mu.Lock()
	p.sawAll = true
	p.sawOrder = order
	p.mu.Unlock()
	return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: p.final}, FinishReason: "stop"}, nil
}

// gatedSubLLM — общий потокобезопасный fake субагентов (LLM кэшируется по роли).
type gatedSubLLM struct {
	mu       sync.Mutex
	active   int
	maxSeen  int
	reply    func(messages []llm.Message) string
	onEnter  func(ctx context.Context, messages []llm.Message)
	total    int
	allReady chan struct{}
	once     sync.Once
}

func (l *gatedSubLLM) bumpMaxLocked(n int) {
	if n > l.maxSeen {
		l.maxSeen = n
	}
}

func (l *gatedSubLLM) Chat(ctx context.Context, messages []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	l.mu.Lock()
	l.active++
	l.total++
	l.bumpMaxLocked(l.active)
	totalNow := l.total
	ch := l.allReady
	l.mu.Unlock()
	if ch != nil && totalNow >= 6 {
		l.once.Do(func() { close(ch) })
	}
	func() {
		defer func() {
			l.mu.Lock()
			l.active--
			l.mu.Unlock()
		}()
		if l.onEnter != nil {
			l.onEnter(ctx, messages)
		}
		if ch != nil {
			select {
			case <-ch:
			case <-time.After(150 * time.Millisecond):
			case <-ctx.Done():
			}
		}
	}()
	text := "report"
	if l.reply != nil {
		text = l.reply(messages)
	}
	return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: text}, FinishReason: "stop"}, nil
}

func (l *gatedSubLLM) stats() (maxSeen int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.maxSeen
}

func lastUserText(messages []llm.Message) string {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == "user" {
			return messages[i].Content
		}
	}
	return ""
}

// ---------- unit: toolExecutionSequential ----------

func TestToolExecutionSequentialParallelSafeCall(t *testing.T) {
	reg := tools.NewRegistry()
	noop := func(context.Context, map[string]any, tools.ToolContext) (string, error) { return "ok", nil }
	_ = reg.Register(tools.Tool{Name: "delegate", Description: "d", Parameters: []byte(`{"type":"object"}`), ExecutionMode: "sequential", Execute: noop})
	_ = reg.Register(tools.Tool{Name: "self_write", Description: "w", Parameters: []byte(`{"type":"object"}`), ExecutionMode: "sequential", Execute: noop})
	_ = reg.Register(tools.Tool{Name: "grep", Description: "g", Parameters: []byte(`{"type":"object"}`), Execute: noop})
	call := func(name string) llm.ToolCall {
		return llm.ToolCall{ID: name, Type: "function", Function: llm.FunctionCall{Name: name, Arguments: "{}"}}
	}

	// mode == "sequential" всегда побеждает, предикат не вызывается.
	spyCalls := 0
	spy := func(llm.ToolCall) bool { spyCalls++; return true }
	if !toolExecutionSequential(reg, "sequential", []llm.ToolCall{call("grep"), call("grep")}, spy) {
		t.Error("mode sequential must force sequential batch")
	}
	if spyCalls != 0 {
		t.Errorf("predicate called %d times under mode=sequential, want 0", spyCalls)
	}
	if !toolExecutionSequential(reg, " SEQUENTIAL ", []llm.ToolCall{call("grep")}, spy) || spyCalls != 0 {
		t.Error("mode sequential with whitespace/case must force sequential without predicate")
	}

	// Оба sequential-вызова одобрены → батч параллельный.
	safeAll := func(call llm.ToolCall) bool {
		return call.Function.Name != "grep" && call.Function.Name != "self_write"
	}
	if toolExecutionSequential(reg, "parallel", []llm.ToolCall{call("delegate"), call("delegate")}, safeAll) {
		t.Error("two approved sequential calls must be parallel")
	}
	// Хотя бы один sequential не одобрен → последовательно.
	if !toolExecutionSequential(reg, "parallel", []llm.ToolCall{call("delegate"), call("self_write")}, safeAll) {
		t.Error("unapproved sequential call must force sequential")
	}
	safeDelegateOnly := func(call llm.ToolCall) bool { return call.Function.Name == "delegate" }
	if !toolExecutionSequential(reg, "parallel", []llm.ToolCall{call("delegate"), call("self_write")}, safeDelegateOnly) {
		t.Error("delegate + self_write must be sequential")
	}
	// delegate + parallel тул → параллельно.
	if toolExecutionSequential(reg, "parallel", []llm.ToolCall{call("delegate"), call("grep")}, safeDelegateOnly) {
		t.Error("approved delegate + grep must be parallel")
	}
	// nil предикат — прежнее поведение.
	if !toolExecutionSequential(reg, "parallel", []llm.ToolCall{call("delegate")}, nil) {
		t.Error("nil predicate must keep sequential tool sequential")
	}
	if toolExecutionSequential(reg, "parallel", []llm.ToolCall{call("grep")}, nil) {
		t.Error("parallel-only batch must stay parallel")
	}
	// Неизвестный тул не паникует и не делает батч sequential.
	if toolExecutionSequential(reg, "parallel", []llm.ToolCall{call("unknown_tool")}, safeAll) {
		t.Error("unknown tool must not force sequential")
	}
	if toolExecutionSequential(nil, "parallel", []llm.ToolCall{call("delegate")}, safeAll) {
		t.Error("nil registry must return false")
	}
}

// ---------- unit: buildParallelSafeDelegatePredicate ----------

func TestParallelSafeDelegatePredicateTargets(t *testing.T) {
	env := newExploreTestEnv(t, `{
		"agents": {
			"orchestrator_smart": {"delegate_to": ["explore", "worker", "reviewer", "finder_pure", "finder_sh"]},
			"finder_pure": {"system": "pure finder", "tools": ["grep", "glob", "self_read"], "mode": "subagent"},
			"finder_sh": {"system": "shell finder", "tools": ["grep", "shell_exec"], "mode": "subagent"}
		}
	}`, func(RoleName, string) LlmLike { return nil }, "")
	rc := env.system.Roles
	pred := buildParallelSafeDelegatePredicate(RoleOrchestratorSmart, rc, allTools())
	mk := func(agent string) llm.ToolCall {
		return llm.ToolCall{ID: "c", Type: "function", Function: llm.FunctionCall{Name: "delegate", Arguments: `{"agent":"` + agent + `","description":"d","prompt":"p"}`}}
	}
	if !pred(mk("explore")) {
		t.Error("explore must be parallel-safe for orchestrator_smart")
	}
	if !pred(mk("finder_pure")) {
		t.Error("finder_pure (read-only tools) must be parallel-safe")
	}
	if pred(mk("finder_sh")) {
		t.Error("finder_sh (shell_exec) must not be parallel-safe")
	}
	if pred(mk("worker")) {
		t.Error("worker must not be parallel-safe")
	}
	if pred(mk("reviewer")) {
		t.Error("reviewer has shell_exec in ToolsForRole and must not be parallel-safe")
	}
	if pred(mk("ghost")) {
		t.Error("ghost must not be parallel-safe")
	}
	if pred(llm.ToolCall{Function: llm.FunctionCall{Name: "delegate", Arguments: `{broken`}}) {
		t.Error("broken JSON must return false")
	}
	if pred(llm.ToolCall{Function: llm.FunctionCall{Name: "delegate", Arguments: `{"agent":""}`}}) {
		t.Error("empty agent must return false")
	}
	if pred(llm.ToolCall{Function: llm.FunctionCall{Name: "grep", Arguments: `{"agent":"explore"}`}}) {
		t.Error("non-delegate tool must return false")
	}
	// reviewer действительно имеет shell_exec в эффективных тулах.
	revTools := map[string]bool{}
	for _, tl := range rc.ToolsForRole("reviewer", allTools()) {
		revTools[tl.Name] = true
	}
	if !revTools["shell_exec"] {
		t.Fatal("reviewer ToolsForRole must contain shell_exec (why reviewer stays sequential)")
	}
	// orchestrator не делегирует explore → предикат false.
	orchPred := buildParallelSafeDelegatePredicate(RoleOrchestrator, rc, allTools())
	if orchPred(mk("explore")) {
		t.Error("explore must not be parallel-safe for simple orchestrator")
	}
	if orchPred(mk("worker")) {
		t.Error("worker must not be parallel-safe for simple orchestrator")
	}

	// MCP-тул в эффективных тулах цели исключает её из parallel-safe.
	mcpTool := tools.Tool{Name: "mcp_srv_x", Description: "mcp", Parameters: []byte(`{"type":"object"}`), Execute: func(context.Context, map[string]any, tools.ToolContext) (string, error) { return "", nil }}
	env2 := newExploreTestEnv(t, `{
		"agents": {
			"orchestrator_smart": {"delegate_to": ["finder_mcp"]},
			"finder_mcp": {"system": "mcp finder", "tools": ["grep", "mcp_srv_x"], "mode": "subagent"}
		}
	}`, func(RoleName, string) LlmLike { return nil }, "", mcpTool)
	predMcp := buildParallelSafeDelegatePredicate(RoleOrchestratorSmart, env2.system.Roles, append(allTools(), mcpTool))
	if predMcp(mk("finder_mcp")) {
		t.Error("target with mcp_* effective tool must not be parallel-safe")
	}
}

// ---------- e2e: параллельный barrier двух explore ----------

func TestExploreDelegatesRunInParallel(t *testing.T) {
	var release = make(chan struct{})
	var onceA, onceB sync.Once
	startedA := make(chan struct{})
	startedB := make(chan struct{})

	sub := &gatedSubLLM{
		onEnter: func(ctx context.Context, messages []llm.Message) {
			u := lastUserText(messages)
			if strings.Contains(u, "find-target-A") {
				onceA.Do(func() { close(startedA) })
			} else if strings.Contains(u, "find-target-B") {
				onceB.Do(func() { close(startedB) })
			}
			select {
			case <-release:
			case <-ctx.Done():
			}
		},
		reply: func(messages []llm.Message) string {
			if strings.Contains(lastUserText(messages), "find-target-A") {
				return "report A"
			}
			return "report B"
		},
	}
	parent := &parentScriptLLM{
		first: []llm.ToolCall{
			delegateToolCall("call_a", "explore", "find-target-A"),
			delegateToolCall("call_b", "explore", "find-target-B"),
		},
		final: "done both",
	}
	factory := func(role RoleName, _ string) LlmLike {
		if role == RoleExplore {
			return sub
		}
		return parent
	}
	env := newExploreTestEnv(t, "", factory, config.ToolExecutionParallel)
	sess, err := env.store.CreateSession("parent", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	type runResult struct {
		out *RunOutcome
		err error
	}
	done := make(chan runResult, 1)
	go func() {
		out, rerr := env.system.Run(ctx, RoleOrchestratorSmart, "search both", RunOptions{SessionID: sess.ID})
		done <- runResult{out, rerr}
	}()

	bothStarted := false
	timeoutAfter := time.After(3 * time.Second)
	select {
	case <-startedA:
		select {
		case <-startedB:
			bothStarted = true
		case <-timeoutAfter:
		}
	case <-timeoutAfter:
	}
	close(release)
	var res runResult
	select {
	case res = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not finish after releasing explore barrier")
	}
	if !bothStarted {
		t.Fatal("explore delegations did not overlap in time (sequential execution)")
	}
	if maxSeen := sub.stats(); maxSeen != 2 {
		t.Fatalf("max concurrent explore subagents = %d, want 2", maxSeen)
	}
	if res.err != nil {
		t.Fatalf("Run: %v", res.err)
	}
	if res.out == nil || !strings.Contains(res.out.Text, "done both") {
		t.Fatalf("outcome = %+v", res.out)
	}
	parent.mu.Lock()
	sawAll, sawOrder := parent.sawAll, append([]string(nil), parent.sawOrder...)
	parent.mu.Unlock()
	if !sawAll {
		t.Fatal("parent model did not see tool results for both delegate calls")
	}
	msgs, err := env.store.GetMessages(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	var toolMsgs []llm.Message
	for _, m := range msgs {
		if m.Role == "tool" {
			toolMsgs = append(toolMsgs, m)
		}
	}
	if len(toolMsgs) != 2 {
		t.Fatalf("parent tool messages = %d, want exactly 2: %+v", len(toolMsgs), toolMsgs)
	}
	if toolMsgs[0].ToolCallID != "call_a" || toolMsgs[1].ToolCallID != "call_b" {
		t.Errorf("tool message order = %s,%s; want call_a,call_b", toolMsgs[0].ToolCallID, toolMsgs[1].ToolCallID)
	}
	if toolMsgs[0].Content != "report A" || toolMsgs[1].Content != "report B" {
		t.Errorf("tool results = %q / %q", toolMsgs[0].Content, toolMsgs[1].Content)
	}
	if len(sawOrder) != 2 || sawOrder[0] != "call_a" || sawOrder[1] != "call_b" {
		t.Errorf("model-visible tool order = %v, want [call_a call_b]", sawOrder)
	}
	starts, ends := 0, 0
	childSessions := map[string]bool{}
	for _, ev := range env.events.snapshot() {
		switch ev.Type {
		case EventSubagentStart:
			if ev.Agent == "explore" {
				starts++
				childSessions[ev.SessionID] = true
			}
		case EventSubagentEnd:
			if ev.Agent == "explore" {
				ends++
				if !ev.OK {
					t.Errorf("subagent end not OK: %+v", ev)
				}
			}
		}
	}
	if starts != 2 || ends != 2 || len(childSessions) != 2 {
		t.Errorf("events start=%d end=%d distinctChild=%d, want 2/2/2", starts, ends, len(childSessions))
	}
}

func testChanMap(names ...string) map[string]chan struct{} {
	m := make(map[string]chan struct{}, len(names))
	for _, name := range names {
		m[name] = make(chan struct{})
	}
	return m
}

// overlapSubLLM: ждёт старта «другой» ветки (по имени из prompt) с таймаутом; при
// последовательном исполнении ждёт таймаут в одиночестве (maxSeen=1), при
// параллельном обе ветки видят друг друга мгновенно (maxSeen=2).
func newOverlapLLM(selfName func(messages []llm.Message) string, others map[string]chan struct{}, timeout time.Duration) *gatedSubLLM {
	var mu sync.Mutex
	seen := map[string]bool{}
	chans := map[string]chan struct{}{}
	for name := range others {
		chans[name] = make(chan struct{})
	}
	l := &gatedSubLLM{}
	l.onEnter = func(ctx context.Context, messages []llm.Message) {
		self := selfName(messages)
		mu.Lock()
		ch := chans[self]
		var waits []chan struct{}
		for name, other := range chans {
			if name != self {
				waits = append(waits, other)
			}
		}
		first := !seen[self]
		seen[self] = true
		if first && ch != nil {
			close(ch)
		}
		mu.Unlock()
		for _, other := range waits {
			select {
			case <-other:
			case <-time.After(timeout):
			case <-ctx.Done():
				return
			}
		}
	}
	l.reply = func(messages []llm.Message) string { return "report " + selfName(messages) }
	return l
}

func nameFromPrompt(messages []llm.Message) string {
	u := lastUserText(messages)
	switch {
	case strings.Contains(u, "find-target-A"):
		return "A"
	case strings.Contains(u, "find-target-B"):
		return "B"
	case strings.Contains(u, "find-target-W"):
		return "W"
	case strings.Contains(u, "find-target-R"):
		return "R"
	}
	return "?"
}

// Тест смешанного батча [delegate(explore), delegate(worker)]: worker не parallel-safe,
// поэтому весь батч последовательный (maxSeen == 1).
func TestMixedBatchExploreAndWorkerSequential(t *testing.T) {
	// Один общий счётчик активных для explore и worker: worker тоже должен считать active.
	shared := &sharedActive{}
	workerGate := &gatedSubLLM{onEnter: func(ctx context.Context, _ []llm.Message) {
		shared.enter("W")
		// worker ждёт старта explore, но не дольше таймаута
		select {
		case <-shared.chanFor("A"):
		case <-time.After(500 * time.Millisecond):
		case <-ctx.Done():
		}
		shared.leave()
	}, reply: func([]llm.Message) string { return "worker done" }}
	// explore: ждёт старта worker.
	explore := &gatedSubLLM{onEnter: func(ctx context.Context, _ []llm.Message) {
		shared.enter("A")
		select {
		case <-shared.chanFor("W"):
		case <-time.After(500 * time.Millisecond):
		case <-ctx.Done():
		}
		shared.leave()
	}, reply: func([]llm.Message) string { return "report A" }}

	parent := &parentScriptLLM{
		first: []llm.ToolCall{
			delegateToolCall("call_ex", "explore", "find-target-A"),
			delegateToolCall("call_w", "worker", "find-target-W"),
		},
		final: "done mixed",
	}
	factory := func(role RoleName, _ string) LlmLike {
		switch role {
		case RoleExplore:
			return explore
		case RoleWorker:
			return workerGate
		}
		return parent
	}
	env := newExploreTestEnv(t, "", factory, config.ToolExecutionParallel)
	sess, _ := env.store.CreateSession("mixed", "orchestrator_smart", "")
	out, err := env.system.Run(context.Background(), RoleOrchestratorSmart, "mixed", RunOptions{SessionID: sess.ID})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out == nil || !strings.Contains(out.Text, "done mixed") {
		t.Fatalf("outcome = %+v", out)
	}
	if max := shared.maxSeen(); max != 1 {
		t.Fatalf("max concurrent subagents in mixed explore+worker batch = %d, want 1 (sequential)", max)
	}
	msgs, _ := env.store.GetMessages(sess.ID)
	var ids []string
	for _, m := range msgs {
		if m.Role == "tool" {
			ids = append(ids, m.ToolCallID)
			if strings.Contains(m.Content, "Error:") {
				t.Errorf("tool result error: %+v", m)
			}
		}
	}
	if strings.Join(ids, ",") != "call_ex,call_w" {
		t.Errorf("tool order = %v, want [call_ex call_w]", ids)
	}
}

// sharedActive — общий счётчик активных субагентов разных ролей (explore + worker/reviewer).
type sharedActive struct {
	mu    sync.Mutex
	cur   int
	max   int
	chans map[string]chan struct{}
}

func (s *sharedActive) init(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.chans == nil {
		s.chans = map[string]chan struct{}{}
	}
	if s.chans[name] == nil {
		s.chans[name] = make(chan struct{})
	}
}

func (s *sharedActive) enter(name string) {
	s.init(name)
	s.mu.Lock()
	s.cur++
	if s.cur > s.max {
		s.max = s.cur
	}
	ch := s.chans[name]
	// close once: канал уже мог быть закрыт
	select {
	case <-ch:
	default:
		close(ch)
	}
	s.mu.Unlock()
}

func (s *sharedActive) leave() {
	s.mu.Lock()
	s.cur--
	s.mu.Unlock()
}

func (s *sharedActive) chanFor(name string) chan struct{} {
	s.init(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.chans[name]
}

func (s *sharedActive) maxSeen() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.max
}

// TestMixedBatchExploreAndReviewerSequential: reviewer содержит shell_exec и не
// parallel-safe → батч последовательный.
func TestMixedBatchExploreAndReviewerSequential(t *testing.T) {
	shared := &sharedActive{}
	explore := &gatedSubLLM{onEnter: func(ctx context.Context, _ []llm.Message) {
		shared.enter("A")
		select {
		case <-shared.chanFor("R"):
		case <-time.After(500 * time.Millisecond):
		case <-ctx.Done():
		}
		shared.leave()
	}, reply: func([]llm.Message) string { return "report A" }}
	reviewer := &gatedSubLLM{onEnter: func(ctx context.Context, _ []llm.Message) {
		shared.enter("R")
		select {
		case <-shared.chanFor("A"):
		case <-time.After(500 * time.Millisecond):
		case <-ctx.Done():
		}
		shared.leave()
	}, reply: func([]llm.Message) string { return "review ok" }}
	parent := &parentScriptLLM{
		first: []llm.ToolCall{
			delegateToolCall("call_ex", "explore", "find-target-A"),
			delegateToolCall("call_rev", "reviewer", "find-target-R"),
		},
		final: "done rev",
	}
	factory := func(role RoleName, _ string) LlmLike {
		switch role {
		case RoleExplore:
			return explore
		case RoleReviewer:
			return reviewer
		}
		return parent
	}
	env := newExploreTestEnv(t, "", factory, config.ToolExecutionParallel)
	sess, _ := env.store.CreateSession("mixed reviewer", "orchestrator_smart", "")
	out, err := env.system.Run(context.Background(), RoleOrchestratorSmart, "mixed", RunOptions{SessionID: sess.ID})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out == nil || !strings.Contains(out.Text, "done rev") {
		t.Fatalf("outcome = %+v", out)
	}
	if max := shared.maxSeen(); max != 1 {
		t.Fatalf("max concurrent explore+reviewer = %d, want 1 (reviewer has shell_exec)", max)
	}
}

// TestBatchWithSequentialWriteToolStaysSequential: [delegate(explore), self_write] — self_write
// sequential и не одобрен предикатом → весь батч последовательный, порядок сохранён.
func TestBatchWithSequentialWriteToolStaysSequential(t *testing.T) {
	shared := &sharedActive{}
	explore := &gatedSubLLM{onEnter: func(_ context.Context, _ []llm.Message) {
		shared.mu.Lock()
		shared.cur++
		if shared.cur > shared.max {
			shared.max = shared.cur
		}
		shared.mu.Unlock()
		time.Sleep(40 * time.Millisecond)
		shared.mu.Lock()
		shared.cur--
		shared.mu.Unlock()
	}, reply: func([]llm.Message) string { return "report A" }}
	parent := &parentScriptLLM{
		first: []llm.ToolCall{
			delegateToolCall("call_ex", "explore", "find-target-A"),
			{ID: "call_write", Type: "function", Function: llm.FunctionCall{Name: "self_write", Arguments: `{"path":"seq_write.txt","content":"written\n"}`}},
		},
		final: "done write",
	}
	factory := func(role RoleName, _ string) LlmLike {
		if role == RoleExplore {
			return explore
		}
		return parent
	}
	env := newExploreTestEnv(t, `{"agents": {"orchestrator_smart": {"tools": ["self_write", "grep"]}}}`, factory, config.ToolExecutionParallel)
	sess, _ := env.store.CreateSession("seq write", "orchestrator_smart", "")
	out, err := env.system.Run(context.Background(), RoleOrchestratorSmart, "write", RunOptions{SessionID: sess.ID})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out == nil || !strings.Contains(out.Text, "done write") {
		t.Fatalf("outcome = %+v", out)
	}
	if shared.maxSeen() != 1 {
		t.Errorf("explore max active = %d, want 1", shared.maxSeen())
	}
	msgs, _ := env.store.GetMessages(sess.ID)
	var ids []string
	for _, m := range msgs {
		if m.Role == "tool" {
			ids = append(ids, m.ToolCallID)
		}
	}
	if strings.Join(ids, ",") != "call_ex,call_write" {
		t.Errorf("tool order = %v, want [call_ex call_write]", ids)
	}
	if _, statErr := os.Stat(filepath.Join(env.rootDir, "seq_write.txt")); statErr != nil {
		t.Errorf("self_write did not run: %v", statErr)
	}
}

// TestGlobalSequentialModeDisablesParallelExplore: ARES_TOOL_EXECUTION=sequential отключает
// параллельную делегацию полностью (maxSeen == 1).
func TestGlobalSequentialModeDisablesParallelExplore(t *testing.T) {
	sub := newOverlapLLM(nameFromPrompt, testChanMap("A", "B"), 500*time.Millisecond)
	parent := &parentScriptLLM{
		first: []llm.ToolCall{
			delegateToolCall("call_a", "explore", "find-target-A"),
			delegateToolCall("call_b", "explore", "find-target-B"),
		},
		final: "done seq",
	}
	factory := func(role RoleName, _ string) LlmLike {
		if role == RoleExplore {
			return sub
		}
		return parent
	}
	env := newExploreTestEnv(t, "", factory, config.ToolExecutionSequential)
	sess, _ := env.store.CreateSession("global seq", "orchestrator_smart", "")
	out, err := env.system.Run(context.Background(), RoleOrchestratorSmart, "seq", RunOptions{SessionID: sess.ID})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out == nil || !strings.Contains(out.Text, "done seq") {
		t.Fatalf("outcome = %+v", out)
	}
	if max := sub.stats(); max != 1 {
		t.Fatalf("global sequential: max concurrent explore = %d, want 1", max)
	}
}

// TestSubagentSemaphoreLimitFour: 6 параллельных delegate(explore) → maxSeen <= 4 и >= 2,
// все 6 результатов в истории в исходном порядке.
func TestSubagentSemaphoreLimitFour(t *testing.T) {
	allReady := make(chan struct{})
	sub := &gatedSubLLM{
		allReady: allReady,
		reply: func(messages []llm.Message) string {
			return "report " + nameFromPrompt(messages)
		},
	}
	var calls []llm.ToolCall
	for i := 0; i < 6; i++ {
		tag := "A"
		if i%2 == 1 {
			tag = "B"
		}
		calls = append(calls, delegateToolCall("call_"+string(rune('0'+i)), "explore", "find-target-"+tag))
	}
	parent := &parentScriptLLM{first: calls, final: "done six"}
	factory := func(role RoleName, _ string) LlmLike {
		if role == RoleExplore {
			return sub
		}
		return parent
	}
	env := newExploreTestEnv(t, "", factory, config.ToolExecutionParallel)
	sess, _ := env.store.CreateSession("six", "orchestrator_smart", "")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := env.system.Run(ctx, RoleOrchestratorSmart, "six", RunOptions{SessionID: sess.ID})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out == nil || !strings.Contains(out.Text, "done six") {
		t.Fatalf("outcome = %+v", out)
	}
	maxSeen := sub.stats()
	if maxSeen > maxConcurrentSubagents {
		t.Fatalf("max concurrent subagents = %d, want <= %d", maxSeen, maxConcurrentSubagents)
	}
	if maxSeen < 2 {
		t.Fatalf("max concurrent subagents = %d, expected at least 2 (semaphore parallelism)", maxSeen)
	}
	msgs, _ := env.store.GetMessages(sess.ID)
	var ids []string
	for _, m := range msgs {
		if m.Role == "tool" {
			ids = append(ids, m.ToolCallID)
		}
	}
	want := "call_0,call_1,call_2,call_3,call_4,call_5"
	if strings.Join(ids, ",") != want {
		t.Errorf("tool order = %v, want %s", ids, want)
	}
	starts, ends := 0, 0
	for _, ev := range env.events.snapshot() {
		if ev.Type == EventSubagentStart && ev.Agent == "explore" {
			starts++
		}
		if ev.Type == EventSubagentEnd && ev.Agent == "explore" {
			ends++
			if !ev.OK {
				t.Errorf("subagent end not OK: %+v", ev)
			}
		}
	}
	if starts != 6 || ends != 6 {
		t.Errorf("explore events start=%d end=%d, want 6/6", starts, ends)
	}
}

// TestDelegateCanceledContextNoChildSession: отменённый ctx до вызова delegate не
// создаёт дочернюю сессию и возвращает context.Canceled.
func TestDelegateCanceledContextNoChildSession(t *testing.T) {
	env := newExploreTestEnv(t, "", func(RoleName, string) LlmLike { return nil }, "")
	parent, err := env.store.CreateSession("parent", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	before, err := env.store.ListSessions()
	if err != nil {
		t.Fatal(err)
	}
	tool := env.system.delegateTool(parent.ID, 0, RoleOrchestratorSmart, []string{env.rootDir})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = tool.Execute(ctx, map[string]any{"agent": "explore", "description": "d", "prompt": "p"}, env.system.Ctx)
	if err == nil {
		t.Fatal("delegate with canceled ctx must return error")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("delegate err = %v, want context.Canceled", err)
	}
	after, err := env.store.ListSessions()
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Errorf("sessions before=%d after=%d; canceled delegate must not create a child session", len(before), len(after))
	}
}

// TestDelegateGhostAndExploreBatchEndToEnd: [delegate(ghost), delegate(explore)] —
// ghost недопустим (ошибка роли), explore выполняется, батч последовательный, порядок сохранён.
func TestDelegateGhostAndExploreBatchEndToEnd(t *testing.T) {
	sub := &gatedSubLLM{reply: func([]llm.Message) string { return "report explore" }}
	parent := &parentScriptLLM{
		first: []llm.ToolCall{
			delegateToolCall("call_ghost", "ghost", "find-target-A"),
			delegateToolCall("call_ex", "explore", "find-target-A"),
		},
		final: "done ghost",
	}
	factory := func(role RoleName, _ string) LlmLike {
		if role == RoleExplore {
			return sub
		}
		return parent
	}
	env := newExploreTestEnv(t, "", factory, config.ToolExecutionParallel)
	sess, _ := env.store.CreateSession("ghost", "orchestrator_smart", "")
	out, err := env.system.Run(context.Background(), RoleOrchestratorSmart, "ghost", RunOptions{SessionID: sess.ID})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out == nil || !strings.Contains(out.Text, "done ghost") {
		t.Fatalf("outcome = %+v", out)
	}
	msgs, _ := env.store.GetMessages(sess.ID)
	var tools []llm.Message
	for _, m := range msgs {
		if m.Role == "tool" {
			tools = append(tools, m)
		}
	}
	if len(tools) != 2 || tools[0].ToolCallID != "call_ghost" || tools[1].ToolCallID != "call_ex" {
		t.Fatalf("tool msgs = %+v", tools)
	}
	if !strings.Contains(tools[0].Content, "недопустимая роль") {
		t.Errorf("ghost tool result = %q, want invalid role error", tools[0].Content)
	}
	if tools[1].Content != "report explore" {
		t.Errorf("explore tool result = %q", tools[1].Content)
	}
}

// TestOrchestratorCannotDelegateExploreEndToEnd: простой orchestrator не может
// делегировать explore (ни по delegate_to, ни предикатом).
func TestOrchestratorCannotDelegateExploreEndToEnd(t *testing.T) {
	sub := &gatedSubLLM{reply: func([]llm.Message) string { return "should not run" }}
	parent := &parentScriptLLM{
		first: []llm.ToolCall{delegateToolCall("call_ex", "explore", "find-target-A")},
		final: "done orch",
	}
	factory := func(role RoleName, _ string) LlmLike {
		if role == RoleExplore {
			return sub
		}
		return parent
	}
	env := newExploreTestEnv(t, "", factory, config.ToolExecutionParallel)
	sess, _ := env.store.CreateSession("orch", "orchestrator", "")
	out, err := env.system.Run(context.Background(), RoleOrchestrator, "orch", RunOptions{SessionID: sess.ID})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out == nil || !strings.Contains(out.Text, "done orch") {
		t.Fatalf("outcome = %+v", out)
	}
	msgs, _ := env.store.GetMessages(sess.ID)
	found := false
	for _, m := range msgs {
		if m.Role == "tool" && m.ToolCallID == "call_ex" {
			found = true
			if !strings.Contains(m.Content, "недоступна") && !strings.Contains(m.Content, "недопустима") {
				t.Errorf("orchestrator->explore result = %q, want unavailable role error", m.Content)
			}
		}
	}
	if !found {
		t.Error("missing tool result for refused explore delegation")
	}
}

// streamBarrierSubLLM — потоковый fake субагентов: оба стрима входят одновременно
// (барьер), затем шлют дельты с паузой 8 мс, чтобы при отсутствии подавления дельт
// в общем OnEvent они гарантированно переплелись.
type streamBarrierSubLLM struct {
	mu          sync.Mutex
	streamCalls int
	chatCalls   int
	entered     int
	both        chan struct{}
	once        sync.Once
}

func newStreamBarrierSubLLM() *streamBarrierSubLLM {
	return &streamBarrierSubLLM{both: make(chan struct{})}
}

func (l *streamBarrierSubLLM) stats() (streamCalls, chatCalls int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.streamCalls, l.chatCalls
}

func (l *streamBarrierSubLLM) waitBoth(ctx context.Context) error {
	l.mu.Lock()
	l.entered++
	if l.entered >= 2 {
		l.once.Do(func() { close(l.both) })
	}
	l.mu.Unlock()
	select {
	case <-l.both:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(2 * time.Second):
		return nil
	}
}

func (l *streamBarrierSubLLM) Chat(_ context.Context, messages []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	l.mu.Lock()
	l.chatCalls++
	l.mu.Unlock()
	content := "AAA-BBB-CCC"
	if strings.Contains(lastUserText(messages), "find-target-B") {
		content = "xxx-yyy-zzz"
	}
	return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: content}, FinishReason: "stop"}, nil
}

func (l *streamBarrierSubLLM) ChatStream(ctx context.Context, messages []llm.Message, _ llm.ChatOptions, onDelta func(llm.StreamDelta)) (*llm.ChatResponse, error) {
	l.mu.Lock()
	l.streamCalls++
	l.mu.Unlock()
	if err := l.waitBoth(ctx); err != nil {
		return nil, err
	}
	deltas := []string{"AAA-", "BBB-", "CCC"}
	full := "AAA-BBB-CCC"
	if strings.Contains(lastUserText(messages), "find-target-B") {
		deltas = []string{"xxx-", "yyy-", "zzz"}
		full = "xxx-yyy-zzz"
	}
	for _, d := range deltas {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(8 * time.Millisecond):
		}
		onDelta(llm.StreamDelta{Type: "text_delta", Text: d})
	}
	return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: full}, FinishReason: "stop"}, nil
}

// TestExploreParallelStreamsSuppressSubagentDeltas: при параллельных стримящих explore
// субагенты реально идут через ChatStream, но их EventAssistantDelta не доходят до
// общего OnEvent; полные тексты приходят атомарными EventAssistantText с Role=explore.
func TestExploreParallelStreamsSuppressSubagentDeltas(t *testing.T) {
	sub := newStreamBarrierSubLLM()
	parent := &parentScriptLLM{
		first: []llm.ToolCall{
			delegateToolCall("call_a", "explore", "find-target-A"),
			delegateToolCall("call_b", "explore", "find-target-B"),
		},
		final: "done stream",
	}
	factory := func(role RoleName, _ string) LlmLike {
		if role == RoleExplore {
			return sub
		}
		return parent
	}
	env := newExploreTestEnv(t, "", factory, config.ToolExecutionParallel)
	sess, err := env.store.CreateSession("stream", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := env.system.Run(ctx, RoleOrchestratorSmart, "stream both", RunOptions{SessionID: sess.ID})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out == nil || !strings.Contains(out.Text, "done stream") {
		t.Fatalf("outcome = %+v", out)
	}
	streamCalls, chatCalls := sub.stats()
	if streamCalls < 2 || chatCalls != 0 {
		t.Fatalf("streamCalls=%d chatCalls=%d, want >=2 and 0 (streaming path must be used)", streamCalls, chatCalls)
	}
	events := env.events.snapshot()
	exploreDeltas := 0
	texts := map[string]int{}
	for _, ev := range events {
		if ev.Role != "explore" {
			continue
		}
		switch ev.Type {
		case EventAssistantDelta:
			exploreDeltas++
		case EventAssistantText:
			texts[ev.Text]++
		}
	}
	if exploreDeltas != 0 {
		t.Fatalf("explore EventAssistantDelta = %d, want 0 (subagent deltas must be suppressed in Run.emit)", exploreDeltas)
	}
	if texts["AAA-BBB-CCC"] != 1 || texts["xxx-yyy-zzz"] != 1 || len(texts) != 2 {
		t.Fatalf("explore assistant_text events = %v, want exactly one of each full text", texts)
	}
}

// TestCustomFinderPureParallelAndShellSequential: параллельность по честному правилу
// тулов — кастомный finder_pure (grep/glob/self_read) идёт параллельно, finder_sh с
// shell_exec — последовательно.
func TestCustomFinderPureParallelAndShellSequential(t *testing.T) {
	agentsJSON := `{
		"agents": {
			"orchestrator_smart": {"delegate_to": ["finder_pure", "finder_sh"]},
			"finder_pure": {"system": "pure finder", "tools": ["grep", "glob", "self_read"], "mode": "subagent"},
			"finder_sh": {"system": "shell finder", "tools": ["grep", "shell_exec"], "mode": "subagent"}
		}
	}`
	sub := newOverlapLLM(nameFromPrompt, testChanMap("A", "B"), 500*time.Millisecond)
	parent := &parentScriptLLM{
		first: []llm.ToolCall{
			delegateToolCall("call_a", "finder_pure", "find-target-A"),
			delegateToolCall("call_b", "finder_pure", "find-target-B"),
		},
		final: "done pure",
	}
	factory := func(role RoleName, _ string) LlmLike {
		if role == "finder_pure" {
			return sub
		}
		return parent
	}
	env := newExploreTestEnv(t, agentsJSON, factory, config.ToolExecutionParallel)
	// unit: предикат
	rc := env.system.Roles
	pred := buildParallelSafeDelegatePredicate(RoleOrchestratorSmart, rc, allTools())
	if !pred(llm.ToolCall{Function: llm.FunctionCall{Name: "delegate", Arguments: `{"agent":"finder_pure"}`}}) {
		t.Error("finder_pure must be parallel-safe")
	}
	if pred(llm.ToolCall{Function: llm.FunctionCall{Name: "delegate", Arguments: `{"agent":"finder_sh"}`}}) {
		t.Error("finder_sh must not be parallel-safe")
	}
	sess, _ := env.store.CreateSession("pure", "orchestrator_smart", "")
	out, err := env.system.Run(context.Background(), RoleOrchestratorSmart, "pure", RunOptions{SessionID: sess.ID})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out == nil || !strings.Contains(out.Text, "done pure") {
		t.Fatalf("outcome = %+v", out)
	}
	if max := sub.stats(); max != 2 {
		t.Fatalf("finder_pure max concurrent = %d, want 2 (parallel)", max)
	}

	// finder_sh: два вызова последовательно.
	shSub := newOverlapLLM(nameFromPrompt, testChanMap("A", "B"), 400*time.Millisecond)
	parentSh := &parentScriptLLM{
		first: []llm.ToolCall{
			delegateToolCall("call_a", "finder_sh", "find-target-A"),
			delegateToolCall("call_b", "finder_sh", "find-target-B"),
		},
		final: "done sh",
	}
	factorySh := func(role RoleName, _ string) LlmLike {
		if role == "finder_sh" {
			return shSub
		}
		return parentSh
	}
	envSh := newExploreTestEnv(t, agentsJSON, factorySh, config.ToolExecutionParallel)
	sessSh, _ := envSh.store.CreateSession("sh", "orchestrator_smart", "")
	outSh, err := envSh.system.Run(context.Background(), RoleOrchestratorSmart, "sh", RunOptions{SessionID: sessSh.ID})
	if err != nil {
		t.Fatalf("Run sh: %v", err)
	}
	if outSh == nil || !strings.Contains(outSh.Text, "done sh") {
		t.Fatalf("outcome sh = %+v", outSh)
	}
	if max := shSub.stats(); max != 1 {
		t.Fatalf("finder_sh max concurrent = %d, want 1 (sequential)", max)
	}
}
