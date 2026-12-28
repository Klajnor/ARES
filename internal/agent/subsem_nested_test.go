package agent

import (
	"context"
	"encoding/json"
	"fmt"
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

// nestedDelegateEnv — окружение для тестов вложенной делегации: пишет и agents.json,
// и legacy roles.json (max_delegation_depth) ДО NewAgentSystem.
func nestedDelegateEnv(t *testing.T, agentsJSON string, maxDelegationDepth int, factory func(RoleName, string) LlmLike) *exploreTestEnv {
	t.Helper()
	rootDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(rootDir, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	settingsDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(settingsDir, "agents.json"), []byte(agentsJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(settingsDir, "roles.json"), []byte(fmt.Sprintf(`{"max_delegation_depth": %d}`, maxDelegationDepth)), 0o644); err != nil {
		t.Fatal(err)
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
	tctx := tools.ToolContext{
		RootDir: rootDir, WorkspaceDir: rootDir, WorkspaceDirs: []string{rootDir},
		DataDir: cfg.DataDir, KnowledgeDir: cfg.KnowledgeDir,
	}
	store := storage.New(cfg.DataDir)
	events := &safeEventLog{}
	system, err := NewAgentSystem(AgentSystemOptions{
		Config: &cfg, Ctx: tctx, Storage: store, Tools: allTools(), Env: env,
		LLMFactory: factory,
		OnEvent:    events.add,
	})
	if err != nil {
		t.Fatalf("NewAgentSystem: %v", err)
	}
	return &exploreTestEnv{rootDir: rootDir, settingsDir: settingsDir, dataDir: dataDir, cfg: cfg, store: store, system: system, events: events}
}

// nestedChainLLM — потокобезопасный fake: для роли chainK (K<7) на первом вызове делегирует
// chain(K+1), после tool-результата отвечает "done chainK"; chain7 сразу отвечает "leaf done".
type nestedChainLLM struct {
	role      RoleName
	shared    *nestedShared
	toolCount int
}

type nestedShared struct {
	mu     sync.Mutex
	active int
	max    int
	hits   map[string]int
}

func (s *nestedShared) enter(role string) {
	s.mu.Lock()
	s.active++
	if s.active > s.max {
		s.max = s.active
	}
	if s.hits == nil {
		s.hits = map[string]int{}
	}
	s.hits[role]++
	s.mu.Unlock()
}

func (s *nestedShared) leave() {
	s.mu.Lock()
	s.active--
	s.mu.Unlock()
}

func countToolMessages(messages []llm.Message) int {
	n := 0
	for _, m := range messages {
		if m.Role == "tool" {
			n++
		}
	}
	return n
}

func delegateArgs(agent, prompt string) string {
	b, _ := json.Marshal(map[string]string{"agent": agent, "description": "d-" + agent, "prompt": prompt})
	return string(b)
}

func chainRoleIndex(role RoleName) int {
	var k int
	if _, err := fmt.Sscanf(string(role), "chain%d", &k); err == nil && k >= 1 && k <= 7 {
		return k
	}
	return 0
}

func (l *nestedChainLLM) Chat(_ context.Context, messages []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	l.shared.enter(string(l.role))
	defer l.shared.leave()
	k := chainRoleIndex(l.role)
	if k == 0 {
		return nil, fmt.Errorf("nestedChainLLM: неожиданная роль %q", l.role)
	}
	tools := countToolMessages(messages)
	if k == 7 {
		return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: "leaf done"}, FinishReason: "stop"}, nil
	}
	if tools == 0 {
		next := fmt.Sprintf("chain%d", k+1)
		return &llm.ChatResponse{
			Message: llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{{
				ID:       fmt.Sprintf("call_chain%d", k),
				Type:     "function",
				Function: llm.FunctionCall{Name: "delegate", Arguments: delegateArgs(next, "continue chain "+next)},
			}}},
			FinishReason: "stop",
		}, nil
	}
	return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: fmt.Sprintf("done chain%d", k)}, FinishReason: "stop"}, nil
}

func chainAgentsJSON() string {
	var b strings.Builder
	b.WriteString(`{"agents":{`)
	for k := 1; k <= 7; k++ {
		if k > 1 {
			b.WriteString(",")
		}
		canDelegate := k < 7
		delegateTo := `[]`
		if canDelegate {
			delegateTo = fmt.Sprintf(`["chain%d"]`, k+1)
		}
		fmt.Fprintf(&b, `"chain%d":{"system":"chain role %d","tools":["self_read"],"mode":"subagent","can_delegate":%t,"delegate_to":%s}`, k, k, canDelegate, delegateTo)
	}
	b.WriteString(`}}`)
	return b.String()
}

// TestNestedDelegateChainNoSemaphoreStarvation: глубокая цепочка chain1→…→chain7 при
// max_delegation_depth=8 (слотов subSem всего 4) не должна блокировать себя ожиданием
// слотов пула. При регрессии (повторный захват слота на каждом уровне) тест упадёт по
// дедлайну контекста.
func TestNestedDelegateChainNoSemaphoreStarvation(t *testing.T) {
	shared := &nestedShared{}
	factory := func(role RoleName, _ string) LlmLike {
		return &nestedChainLLM{role: role, shared: shared}
	}
	env := nestedDelegateEnv(t, chainAgentsJSON(), 8, factory)
	if env.system.Roles.MaxDelegationDepth != 8 {
		t.Fatalf("MaxDelegationDepth = %d, want 8 (legacy roles.json must apply with agents.json)", env.system.Roles.MaxDelegationDepth)
	}
	sess, err := env.store.CreateSession("nested chain", "chain1", "")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	start := time.Now()
	out, err := env.system.Run(ctx, RoleName("chain1"), "start chain", RunOptions{SessionID: sess.ID})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("Run nested chain: %v (elapsed %s)", err, elapsed)
	}
	if elapsed >= 8*time.Second {
		t.Fatalf("nested chain took %s, want < 8s", elapsed)
	}
	if out == nil || !strings.Contains(out.Text, "done chain1") {
		t.Fatalf("outcome = %+v", out)
	}
	shared.mu.Lock()
	hits := len(shared.hits)
	shared.mu.Unlock()
	if hits != 7 {
		t.Fatalf("roles hit = %d, want 7 (all chain1..chain7 must run)", hits)
	}
}

// topBranchLLM — fake для многоуровневой ветки topK→mid→leaf с параллельным корнем.
type topBranchLLM struct {
	role   RoleName
	shared *nestedShared
}

func (l *topBranchLLM) Chat(_ context.Context, messages []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	l.shared.enter(string(l.role))
	defer l.shared.leave()
	name := string(l.role)
	tools := countToolMessages(messages)
	if name == "orchestrator_smart" {
		if tools == 0 {
			calls := make([]llm.ToolCall, 0, 4)
			for k := 1; k <= 4; k++ {
				top := fmt.Sprintf("top%d", k)
				calls = append(calls, llm.ToolCall{ID: "call_" + top, Type: "function", Function: llm.FunctionCall{Name: "delegate", Arguments: delegateArgs(top, "branch "+top)}})
			}
			return &llm.ChatResponse{Message: llm.Message{Role: "assistant", ToolCalls: calls}, FinishReason: "stop"}, nil
		}
		return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: "root done"}, FinishReason: "stop"}, nil
	}
	switch {
	case strings.HasPrefix(name, "top"):
		if tools == 0 {
			return &llm.ChatResponse{Message: llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{{
				ID: "call_mid_" + name, Type: "function", Function: llm.FunctionCall{Name: "delegate", Arguments: delegateArgs("mid", "mid for "+name)},
			}}}, FinishReason: "stop"}, nil
		}
		return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: "done " + name}, FinishReason: "stop"}, nil
	case name == "mid":
		if tools == 0 {
			return &llm.ChatResponse{Message: llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{{
				ID: "call_leaf", Type: "function", Function: llm.FunctionCall{Name: "delegate", Arguments: delegateArgs("leaf", "leaf work")},
			}}}, FinishReason: "stop"}, nil
		}
		return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: "done mid"}, FinishReason: "stop"}, nil
	case name == "leaf":
		return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: "leaf done"}, FinishReason: "stop"}, nil
	}
	return nil, fmt.Errorf("topBranchLLM: неожиданная роль %q", l.role)
}

func branchesAgentsJSON() string {
	var b strings.Builder
	b.WriteString(`{"agents":{`)
	b.WriteString(`"orchestrator_smart":{"delegate_to":["top1","top2","top3","top4"]},`)
	for k := 1; k <= 4; k++ {
		if k > 1 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `"top%d":{"system":"top branch %d","tools":["self_read"],"mode":"subagent","can_delegate":true,"delegate_to":["mid"]}`, k, k)
	}
	b.WriteString(`,`)
	b.WriteString(`"mid":{"system":"mid","tools":["self_read"],"mode":"subagent","can_delegate":true,"delegate_to":["leaf"]},`)
	b.WriteString(`"leaf":{"system":"leaf","tools":["self_read"],"mode":"subagent","can_delegate":false}`)
	b.WriteString(`}}`)
	return b.String()
}

// TestNestedDelegateFourBranchesDepthThree: 4 ветки первого уровня, каждая уходит в
// вложенную цепочку глубины 3, при max_delegation_depth=8 — без таймаута и ошибок,
// все 4 результата возвращаются корню.
func TestNestedDelegateFourBranchesDepthThree(t *testing.T) {
	shared := &nestedShared{}
	factory := func(role RoleName, _ string) LlmLike {
		return &topBranchLLM{role: role, shared: shared}
	}
	env := nestedDelegateEnv(t, branchesAgentsJSON(), 8, factory)
	if env.system.Roles.MaxDelegationDepth != 8 {
		t.Fatalf("MaxDelegationDepth = %d, want 8", env.system.Roles.MaxDelegationDepth)
	}
	sess, err := env.store.CreateSession("four branches", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	start := time.Now()
	out, err := env.system.Run(ctx, RoleOrchestratorSmart, "run branches", RunOptions{SessionID: sess.ID})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("Run branches: %v (elapsed %s)", err, elapsed)
	}
	if elapsed >= 8*time.Second {
		t.Fatalf("four branches took %s, want < 8s", elapsed)
	}
	if out == nil || !strings.Contains(out.Text, "root done") {
		t.Fatalf("outcome = %+v", out)
	}
	msgs, err := env.store.GetMessages(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, m := range msgs {
		if m.Role != "tool" || m.ToolCallID == "" {
			continue
		}
		found[m.ToolCallID] = true
		if strings.Contains(m.Content, "Error:") {
			t.Errorf("delegate result %s has error: %q", m.ToolCallID, m.Content)
		}
	}
	for k := 1; k <= 4; k++ {
		id := fmt.Sprintf("call_top%d", k)
		if !found[id] {
			t.Errorf("missing delegate tool result %s (found=%v)", id, found)
		}
	}
	shared.mu.Lock()
	midHits := shared.hits["mid"]
	leafHits := shared.hits["leaf"]
	shared.mu.Unlock()
	// mid делает 2 LLM-вызова на ветку (делегирование → финальный ответ), leaf — 1.
	if midHits != 8 || leafHits != 4 {
		t.Errorf("mid hits=%d leaf hits=%d, want 8/4", midHits, leafHits)
	}
}
