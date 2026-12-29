package agent

import (
	"context"
	"errors"
	"testing"
	"time"
)

// TestRunCanceledContextReturnsBeforePromptAndLLM: отменённый ctx хода не создаёт сессию,
// не берёт turn lock, не собирает промпт и не вызывает LLM — быстрый возврат ctx-ошибки.
func TestRunCanceledContextReturnsBeforePromptAndLLM(t *testing.T) {
	fake := &permFakeLLM{steps: []permStep{{text: "не должно вызываться"}}}
	dir := t.TempDir()
	system, store := newLookupTestSystem(t, dir, map[string]string{"ARES_LANG": "en"}, nil,
		func(RoleName, string) LlmLike { return fake }, nil)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	out, err := system.Run(ctx, RoleOrchestrator, "hello", RunOptions{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Run(canceled) err = %v, want context.Canceled", err)
	}
	if out != nil {
		t.Errorf("Run(canceled) outcome = %+v, want nil", out)
	}
	if fake.requestCount() != 0 {
		t.Errorf("LLM вызван %d раз при отменённом ctx, want 0", fake.requestCount())
	}
	sessions, lerr := store.ListSessions()
	if lerr != nil {
		t.Fatalf("ListSessions: %v", lerr)
	}
	if len(sessions) != 0 {
		t.Errorf("сессия создана при отменённом ctx: %+v", sessions)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("Run(canceled) занял %v, want < 2s", elapsed)
	}
}

// TestEvolutionAndRepoPromptLineCanceledContextNotCached: при отменённом ctx строки промпта
// не собираются (""), не кэшируются и не запускают git/go-подпроцессы.
func TestEvolutionAndRepoPromptLineCanceledContextNotCached(t *testing.T) {
	dir := t.TempDir()
	system, _ := newLookupTestSystem(t, dir, map[string]string{"ARES_LANG": "en"}, nil, nil, nil)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	if line := system.evolutionPromptLine(ctx); line != "" {
		t.Errorf("evolutionPromptLine(canceled) = %q, want \"\"", line)
	}
	if line := system.repoPromptLine(ctx); line != "" {
		t.Errorf("repoPromptLine(canceled) = %q, want \"\"", line)
	}
	system.mu.Lock()
	evolveDone, repoDone := system.evolveDone, system.repoDone
	evolveLine, repoInfo := system.evolveLine, system.repoInfo
	system.mu.Unlock()
	if evolveDone || evolveLine != "" {
		t.Errorf("evolve кэш обновлён при отменённом ctx: done=%v line=%q", evolveDone, evolveLine)
	}
	if repoDone || repoInfo != "" {
		t.Errorf("repo кэш обновлён при отменённом ctx: done=%v info=%q", repoDone, repoInfo)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("сборка строк промпта с отменённым ctx заняла %v, want < 2s", elapsed)
	}
}
