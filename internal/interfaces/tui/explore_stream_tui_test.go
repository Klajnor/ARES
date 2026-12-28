package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ares/internal/agent"
	"ares/internal/app"
	"ares/internal/config"
	"ares/internal/llm"
	"ares/internal/storage"
	"ares/internal/tools"
)

type tuiStreamParentLLM struct {
	mu   sync.Mutex
	step int
}

func (p *tuiStreamParentLLM) Chat(_ context.Context, _ []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	p.mu.Lock()
	step := p.step
	p.step++
	p.mu.Unlock()
	if step == 0 {
		argsA := `{"agent":"explore","description":"d-a","prompt":"find-target-A"}`
		argsB := `{"agent":"explore","description":"d-b","prompt":"find-target-B"}`
		return &llm.ChatResponse{
			Message: llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{
				{ID: "call_a", Type: "function", Function: llm.FunctionCall{Name: "delegate", Arguments: argsA}},
				{ID: "call_b", Type: "function", Function: llm.FunctionCall{Name: "delegate", Arguments: argsB}},
			}},
			FinishReason: "stop",
		}, nil
	}
	return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: "done both"}, FinishReason: "stop"}, nil
}

type tuiStreamSubLLM struct {
	mu          sync.Mutex
	streamCalls int
	entered     int
	both        chan struct{}
	enteredOnce sync.Once
	aText       chan struct{}
	aResult     chan struct{}
	aTextOnce   sync.Once
	aResOnce    sync.Once
}

func newTUIStreamSubLLM() *tuiStreamSubLLM {
	return &tuiStreamSubLLM{both: make(chan struct{}), aText: make(chan struct{}), aResult: make(chan struct{})}
}

func (l *tuiStreamSubLLM) onEvent(ev agent.AgentEvent) {
	if ev.Type == agent.EventAssistantText && ev.Role == "explore" && ev.Text == "AAA-BBB-CCC" {
		l.aTextOnce.Do(func() { close(l.aText) })
	}
	if ev.Type == agent.EventToolResult && ev.Name == "delegate" && ev.CallID == "call_a" {
		l.aResOnce.Do(func() { close(l.aResult) })
	}
}

func (l *tuiStreamSubLLM) waitBoth(ctx context.Context) error {
	l.mu.Lock()
	l.entered++
	if l.entered >= 2 {
		l.enteredOnce.Do(func() { close(l.both) })
	}
	l.mu.Unlock()
	select {
	case <-l.both:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(2 * time.Second):
		// При сломанном параллелизме честно валим ход субагента, а не ждём 2 с в тишине.
		return errors.New("subagent parallel barrier timed out")
	}
}

func waitChan(ctx context.Context, ch <-chan struct{}) error {
	select {
	case <-ch:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(2 * time.Second):
		return errors.New("subagent stream barrier timed out")
	}
}

func (l *tuiStreamSubLLM) Chat(_ context.Context, messages []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	full := "AAA-BBB-CCC"
	if strings.Contains(lastUserTextTUI(messages), "find-target-B") {
		full = "xxx-yyy-zzz"
	}
	return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: full}, FinishReason: "stop"}, nil
}

func (l *tuiStreamSubLLM) ChatStream(ctx context.Context, messages []llm.Message, _ llm.ChatOptions, onDelta func(llm.StreamDelta)) (*llm.ChatResponse, error) {
	l.mu.Lock()
	l.streamCalls++
	l.mu.Unlock()
	if err := l.waitBoth(ctx); err != nil {
		return nil, err
	}
	isB := strings.Contains(lastUserTextTUI(messages), "find-target-B")
	sleep := func(d time.Duration) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(d):
			return nil
		}
	}
	if !isB {
		for _, d := range []string{"AAA-", "BBB-", "CCC"} {
			if err := sleep(8 * time.Millisecond); err != nil {
				return nil, err
			}
			onDelta(llm.StreamDelta{Type: "text_delta", Text: d})
		}
		return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: "AAA-BBB-CCC"}, FinishReason: "stop"}, nil
	}
	if err := sleep(4 * time.Millisecond); err != nil {
		return nil, err
	}
	onDelta(llm.StreamDelta{Type: "text_delta", Text: "xxx-"})
	if err := sleep(4 * time.Millisecond); err != nil {
		return nil, err
	}
	onDelta(llm.StreamDelta{Type: "text_delta", Text: "yyy-"})
	if err := waitChan(ctx, l.aText); err != nil {
		return nil, err
	}
	onDelta(llm.StreamDelta{Type: "text_delta", Text: "zzz"})
	if err := waitChan(ctx, l.aResult); err != nil {
		return nil, err
	}
	return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: "xxx-yyy-zzz"}, FinishReason: "stop"}, nil
}

func (l *tuiStreamSubLLM) streamCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.streamCalls
}

func lastUserTextTUI(messages []llm.Message) string {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == "user" {
			return messages[i].Content
		}
	}
	return ""
}

// TestParallelExploreStreamsKeepSeparateAssistantBlocks: реальный fsApp.applyAgentEvent на
// событиях хода с двумя параллельно стримящими explore не склеивает и не дробит блоки.
func TestParallelExploreStreamsKeepSeparateAssistantBlocks(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	settingsDir := t.TempDir()
	dataDir := filepath.Join(t.TempDir(), "data")
	env := map[string]string{
		"AI_API_KEY":     "sk-test",
		"ARES_DATA_DIR":  dataDir,
		"ARES_HOME":      settingsDir,
		"ARES_LANG":      "en",
		"ARES_MAX_STEPS": "10",
	}
	cfg := config.LoadConfig(env, root)
	cfg.SettingsDir = settingsDir
	cfg.ToolExecution = config.ToolExecutionParallel
	tctx := tools.ToolContext{
		RootDir: root, WorkspaceDir: root, WorkspaceDirs: []string{root},
		DataDir: cfg.DataDir, KnowledgeDir: cfg.KnowledgeDir,
	}
	store := storage.New(cfg.DataDir)
	parent := &tuiStreamParentLLM{}
	sub := newTUIStreamSubLLM()
	var mu sync.Mutex
	var events []agent.AgentEvent
	onEvent := func(ev agent.AgentEvent) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
		sub.onEvent(ev)
	}
	system, err := agent.NewAgentSystem(agent.AgentSystemOptions{
		Config: &cfg, Ctx: tctx, Storage: store, Tools: app.BuildTools(), Env: env,
		LLMFactory: func(role agent.RoleName, _ string) agent.LlmLike {
			if role == agent.RoleExplore {
				return sub
			}
			return parent
		},
		OnEvent: onEvent,
	})
	if err != nil {
		t.Fatalf("NewAgentSystem: %v", err)
	}
	sess, err := store.CreateSession("stream tui", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := system.Run(ctx, agent.RoleOrchestratorSmart, "both", agent.RunOptions{SessionID: sess.ID})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out == nil || !strings.Contains(out.Text, "done both") {
		t.Fatalf("outcome = %+v", out)
	}
	if n := sub.streamCount(); n < 2 {
		t.Fatalf("streamCalls = %d, want >= 2", n)
	}
	mu.Lock()
	evs := append([]agent.AgentEvent(nil), events...)
	mu.Unlock()
	a := &fsApp{}
	var blocks []block
	streamIdx := 0
	for _, ev := range evs {
		a.applyAgentEvent(&blocks, &streamIdx, false, ev)
	}
	if streamIdx != 0 {
		t.Errorf("streamIdx after all events = %d, want 0", streamIdx)
	}
	got := map[string]int{}
	for _, b := range blocks {
		if b.kind == blockAssistant && b.role == "explore" {
			got[b.text]++
			if strings.Contains(b.text, "AAA") && strings.Contains(b.text, "xxx") {
				t.Errorf("mixed assistant block: %q", b.text)
			}
		}
	}
	if len(got) != 2 || got["AAA-BBB-CCC"] != 1 || got["xxx-yyy-zzz"] != 1 {
		t.Fatalf("explore assistant blocks = %v, want exactly {AAA-BBB-CCC:1, xxx-yyy-zzz:1}; blocks=%+v", got, blocks)
	}
}
