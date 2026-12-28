package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"ares/internal/llm"
)

func commonPrefixLen(a, b string) int {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	i := 0
	for i < n && a[i] == b[i] {
		i++
	}
	return i
}

type captureSystemLLM struct {
	mu      sync.Mutex
	prompts []string
}

func (c *captureSystemLLM) Chat(_ context.Context, messages []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	for _, m := range messages {
		if m.Role == "system" {
			c.mu.Lock()
			c.prompts = append(c.prompts, m.Content)
			c.mu.Unlock()
			break
		}
	}
	return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: "ok"}}, nil
}

func (c *captureSystemLLM) snapshot() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.prompts...)
}

// TestRunSystemPromptKeepsCommonPrefixAcrossTurnChanges: AGENTS.md workspace попадает в
// стабильную часть системного промпта ДО волатильной секции (RepoInfo/статус эволюции);
// смена RepoInfo между ходами меняет только хвост — общий префикс сохраняется.
func TestRunSystemPromptKeepsCommonPrefixAcrossTurnChanges(t *testing.T) {
	capture := &captureSystemLLM{}
	env := newExploreTestEnv(t, `{"agents": {"worker": {"max_steps": 5}}}`, func(RoleName, string) LlmLike { return capture }, "")
	const wsMarker = "WS_AGENTS_STABLE_MARKER_123"
	agentsDoc := wsMarker + " " + strings.Repeat("regla ", 200)
	if err := os.WriteFile(filepath.Join(env.rootDir, "AGENTS.md"), []byte(agentsDoc), 0o644); err != nil {
		t.Fatal(err)
	}

	outcome1, err := env.system.Run(context.Background(), RoleWorker, "first", RunOptions{})
	if err != nil {
		t.Fatalf("Run 1: %v", err)
	}
	env.system.mu.Lock()
	env.system.repoDone = true
	env.system.repoInfo = "repo-commit-CHANGED-BBB"
	env.system.mu.Unlock()
	if _, err := env.system.Run(context.Background(), RoleWorker, "second", RunOptions{SessionID: outcome1.SessionID}); err != nil {
		t.Fatalf("Run 2: %v", err)
	}
	prompts := capture.snapshot()
	if len(prompts) != 2 {
		t.Fatalf("captured system prompts = %d, want 2", len(prompts))
	}
	sys1, sys2 := prompts[0], prompts[1]
	const vTitle = "Current turn context (may change between turns):"
	cut := strings.Index(sys1, vTitle)
	if cut <= 0 {
		t.Fatalf("в sys1 нет волатильной секции %q", vTitle)
	}
	stablePart := sys1[:cut]
	if !strings.Contains(stablePart, wsMarker) {
		t.Errorf("AGENTS.md workspace не в стабильном префиксе до волатильной секции")
	}
	if idx := strings.Index(sys1, wsMarker); idx < 0 || idx >= cut {
		t.Errorf("индекс AGENTS.md маркера = %d, ожидался до волатильной секции (%d)", idx, cut)
	}
	if !strings.HasPrefix(sys2, stablePart) {
		t.Errorf("sys2 не начинается тем же стабильным префиксом")
	}
	if cp := commonPrefixLen(sys1, sys2); cp < len(stablePart) || cp >= len(sys1) {
		t.Errorf("общий префикс между ходами = %d, ожидался >= %d и < %d", cp, len(stablePart), len(sys1))
	}
	if sys1 == sys2 {
		t.Fatal("промпты должны различаться в волатильном хвосте (RepoInfo)")
	}
	if !strings.Contains(sys2, "repo-commit-CHANGED-BBB") {
		t.Errorf("sys2 не содержит изменённый RepoInfo")
	}
	// strings.TrimSpace внутри BuildSystemPrompt срезает пробел в конце последнего повтора.
	if !strings.Contains(sys1, strings.Repeat("regla ", 199)) || !strings.Contains(sys2, strings.Repeat("regla ", 199)) {
		t.Errorf("длинный AGENTS.md потерян в одном из промптов")
	}
}
