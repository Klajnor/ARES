package agent

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"ares/internal/config"
	"ares/internal/storage"
	"ares/internal/tools"
)

// makeRepoDir создаёт временный каталог-репозиторий ARES (go.mod с module ares).
func makeRepoDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// stubResolveRootDir подменяет package-level резолвер корня на время теста.
func stubResolveRootDir(t *testing.T, root string) {
	t.Helper()
	old := resolveRootDir
	resolveRootDir = func() string { return root }
	t.Cleanup(func() { resolveRootDir = old })
}

// newRootDirSystem собирает AgentSystem с заданным RootDir и фейковым тулом,
// записывающим ToolContext.RootDir, на который он был вызван.
func newRootDirSystem(t *testing.T, root string) (*AgentSystem, *string) {
	t.Helper()
	settings := t.TempDir()
	envMap := map[string]string{
		"AI_API_KEY":    "sk-test",
		"ARES_DATA_DIR": "./data",
		"ARES_LANG":     "en",
	}
	cfg := config.LoadConfig(envMap, settings)
	store := storage.New(cfg.DataDir)
	captured := ""
	probe := tools.Tool{
		Name:        "probe_root",
		Description: "capture ToolContext.RootDir",
		Parameters:  []byte(`{"type":"object","properties":{}}`),
		Execute: func(_ context.Context, _ map[string]any, tctx tools.ToolContext) (string, error) {
			captured = tctx.RootDir
			return "ok", nil
		},
	}
	log := &[]recordedCall{}
	system, err := NewAgentSystem(AgentSystemOptions{
		Config:  &cfg,
		Ctx:     tools.ToolContext{RootDir: root, DataDir: cfg.DataDir, KnowledgeDir: cfg.KnowledgeDir},
		Storage: store,
		Tools:   append(allTools(), probe),
		Env:     envMap,
		LLMFactory: scriptedFactory(map[RoleName][]fakeStep{
			RoleOrchestrator: {
				{Calls: []fakeCall{{Name: "probe_root", Args: map[string]any{}}}},
				{Text: "готово"},
			},
		}, log),
	})
	if err != nil {
		t.Fatalf("NewAgentSystem: %v", err)
	}
	return system, &captured
}

func TestRunUpgradesNonRepoRootDirToRepo(t *testing.T) {
	oldRoot := t.TempDir()
	repo := makeRepoDir(t)
	stubResolveRootDir(t, repo)
	system, captured := newRootDirSystem(t, oldRoot)
	// Прогреваем ленивые кэши промпта на старом корне: после апгрейда они сбрасываются.
	_ = system.repoPromptLine(context.Background())
	_ = system.evolutionPromptLine()

	if _, err := system.Run(context.Background(), RoleOrchestrator, "задача", RunOptions{}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if system.Ctx.RootDir != repo {
		t.Fatalf("RootDir = %q, want repo %q", system.Ctx.RootDir, repo)
	}
	if *captured != repo {
		t.Fatalf("ToolContext.RootDir = %q, want repo %q", *captured, repo)
	}
	if !system.repoDone || !system.evolveDone {
		t.Fatalf("кэши промпта не пересчитаны: repoDone=%v evolveDone=%v", system.repoDone, system.evolveDone)
	}
}

func TestRunKeepsExplicitRepoRootDir(t *testing.T) {
	repo := makeRepoDir(t)
	other := makeRepoDir(t)
	stubResolveRootDir(t, other)
	system, captured := newRootDirSystem(t, repo)

	if _, err := system.Run(context.Background(), RoleOrchestrator, "задача", RunOptions{}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if system.Ctx.RootDir != repo || *captured != repo {
		t.Fatalf("явный repo-root перетёрт: RootDir=%q tool=%q, want %q", system.Ctx.RootDir, *captured, repo)
	}
}

func TestRunKeepsNonRepoRootDirWhenNoRepoResolved(t *testing.T) {
	for _, tc := range []struct {
		name     string
		resolved func() string
	}{
		{"not-a-repo", func() string { return t.TempDir() }},
		{"empty", func() string { return "" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			oldRoot := t.TempDir()
			stubResolveRootDir(t, tc.resolved())
			system, captured := newRootDirSystem(t, oldRoot)

			if _, err := system.Run(context.Background(), RoleOrchestrator, "задача", RunOptions{}); err != nil {
				t.Fatalf("Run: %v", err)
			}
			if system.Ctx.RootDir != oldRoot || *captured != oldRoot {
				t.Fatalf("не-repo → не-repo изменён: RootDir=%q tool=%q, want %q", system.Ctx.RootDir, *captured, oldRoot)
			}
		})
	}
}
