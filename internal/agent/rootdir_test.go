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
// Тесты этого файла нельзя t.Parallel(): подмена resolveRootDir глобальная.
func stubResolveRootDir(t *testing.T, root string) {
	t.Helper()
	old := resolveRootDir
	resolveRootDir = func(map[string]string) string { return root }
	t.Cleanup(func() { resolveRootDir = old })
}

// newRootDirSystem собирает AgentSystem с заданным RootDir и фейковым тулом,
// записывающим ToolContext.RootDir и WorkspaceDirs, на который он был вызван.
func newRootDirSystem(t *testing.T, root string) (*AgentSystem, *string, *tools.ToolContext) {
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
	var capturedCtx tools.ToolContext
	probe := tools.Tool{
		Name:        "probe_root",
		Description: "capture ToolContext.RootDir",
		Parameters:  []byte(`{"type":"object","properties":{}}`),
		Execute: func(_ context.Context, _ map[string]any, tctx tools.ToolContext) (string, error) {
			captured = tctx.RootDir
			capturedCtx = tctx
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
	return system, &captured, &capturedCtx
}

func TestRunUpgradesNonRepoRootDirToRepo(t *testing.T) {
	oldRoot := t.TempDir()
	repo := makeRepoDir(t)
	stubResolveRootDir(t, repo)
	system, captured, _ := newRootDirSystem(t, oldRoot)
	// Прогреваем ленивые кэши промпта на старом корне: после апгрейда они сбрасываются.
	_ = system.repoPromptLine(context.Background())
	_ = system.evolutionPromptLine(context.Background())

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
	system, captured, _ := newRootDirSystem(t, repo)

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
			system, captured, _ := newRootDirSystem(t, oldRoot)

			if _, err := system.Run(context.Background(), RoleOrchestrator, "задача", RunOptions{}); err != nil {
				t.Fatalf("Run: %v", err)
			}
			if system.Ctx.RootDir != oldRoot || *captured != oldRoot {
				t.Fatalf("не-repo → не-repo изменён: RootDir=%q tool=%q, want %q", system.Ctx.RootDir, *captured, oldRoot)
			}
		})
	}
}

// TestRunUpgradeKeepsImplicitWorkspace: пустой Ctx.WorkspaceDir (неявный
// workspace = cwd) после апгрейда RootDir остаётся прежним каталогом, а не repo.
func TestRunUpgradeKeepsImplicitWorkspace(t *testing.T) {
	oldRoot := t.TempDir()
	repo := makeRepoDir(t)
	stubResolveRootDir(t, repo)
	system, _, tctx := newRootDirSystem(t, oldRoot)

	if _, err := system.Run(context.Background(), RoleOrchestrator, "задача", RunOptions{}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if system.Ctx.RootDir != repo {
		t.Fatalf("RootDir = %q, want repo %q", system.Ctx.RootDir, repo)
	}
	if system.Ctx.WorkspaceDir != oldRoot {
		t.Fatalf("неявный workspace переехал: %q, want %q", system.Ctx.WorkspaceDir, oldRoot)
	}
	if tctx.WorkspaceDir != oldRoot || len(tctx.WorkspaceDirs) != 1 || tctx.WorkspaceDirs[0] != oldRoot {
		t.Fatalf("workspace тула = %q / %v, want %q", tctx.WorkspaceDir, tctx.WorkspaceDirs, oldRoot)
	}
}

// TestRunUpgradeKeepsExplicitWorkspaceDirs: явный RunOptions.WorkspaceDirs не
// затирается апгрейдом RootDir.
func TestRunUpgradeKeepsExplicitWorkspaceDirs(t *testing.T) {
	oldRoot := t.TempDir()
	wsDir := t.TempDir()
	repo := makeRepoDir(t)
	stubResolveRootDir(t, repo)
	system, _, tctx := newRootDirSystem(t, oldRoot)

	if _, err := system.Run(context.Background(), RoleOrchestrator, "задача", RunOptions{WorkspaceDirs: []string{wsDir}}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if system.Ctx.RootDir != repo {
		t.Fatalf("RootDir = %q, want repo %q", system.Ctx.RootDir, repo)
	}
	if tctx.WorkspaceDir != wsDir || len(tctx.WorkspaceDirs) != 1 || tctx.WorkspaceDirs[0] != wsDir {
		t.Fatalf("явный workspace перетёрт: %q / %v, want %q", tctx.WorkspaceDir, tctx.WorkspaceDirs, wsDir)
	}
}

// TestRunExplicitRootDirSkipsUpgrade: явный RunOptions.RootDir отключает upgradeRootDir
// (s.Ctx не мутируется) и направляет инструменты (self_write) в указанный корень, а не
// в репозиторий, который вернул бы resolveRootDir.
func TestRunExplicitRootDirSkipsUpgrade(t *testing.T) {
	fakeRepo := makeRepoDir(t)
	scenario := t.TempDir()
	stubResolveRootDir(t, fakeRepo)

	// Контроль: без RunOptions.RootDir upgradeRootDir действительно переключил бы корень.
	control, _, _ := newRootDirSystem(t, scenario)
	if _, err := control.Run(context.Background(), RoleOrchestrator, "задача", RunOptions{}); err != nil {
		t.Fatalf("control Run: %v", err)
	}
	if control.Ctx.RootDir != fakeRepo {
		t.Fatalf("контроль: RootDir = %q, want repo %q", control.Ctx.RootDir, fakeRepo)
	}

	settings := t.TempDir()
	envMap := map[string]string{"AI_API_KEY": "sk-test", "ARES_DATA_DIR": "./data", "ARES_LANG": "en"}
	cfg := config.LoadConfig(envMap, settings)
	store := storage.New(cfg.DataDir)
	log := &[]recordedCall{}
	system, err := NewAgentSystem(AgentSystemOptions{
		Config: &cfg,
		Ctx: tools.ToolContext{
			RootDir: scenario, WorkspaceDir: scenario, WorkspaceDirs: []string{scenario},
			DataDir: cfg.DataDir, KnowledgeDir: cfg.KnowledgeDir,
		},
		Storage: store,
		Tools:   allTools(),
		Env:     envMap,
		LLMFactory: scriptedFactory(map[RoleName][]fakeStep{
			RoleWorker: {
				{Calls: []fakeCall{{Name: "self_write", Args: map[string]any{"path": "fix.go", "content": "package scen\n"}}}},
				{Text: "ok"},
			},
		}, log),
	})
	if err != nil {
		t.Fatalf("NewAgentSystem: %v", err)
	}
	sess, err := store.CreateSession("explicit root", "worker", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := system.Run(context.Background(), RoleWorker, "write fix.go", RunOptions{
		SessionID:     sess.ID,
		WorkspaceDirs: []string{scenario},
		RootDir:       scenario,
	}); err != nil {
		t.Fatalf("Run explicit RootDir: %v", err)
	}
	if system.Ctx.RootDir != scenario {
		t.Fatalf("s.Ctx.RootDir изменён: %q, want %q", system.Ctx.RootDir, scenario)
	}
	data, rerr := os.ReadFile(filepath.Join(scenario, "fix.go"))
	if rerr != nil || string(data) != "package scen\n" {
		t.Fatalf("self_write в scenarioDir: data=%q err=%v", data, rerr)
	}
	if _, serr := os.Stat(filepath.Join(fakeRepo, "fix.go")); !os.IsNotExist(serr) {
		t.Fatalf("self_write попал в fakeRepo: err=%v", serr)
	}
}
