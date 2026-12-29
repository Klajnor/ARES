package agent

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"ares/internal/config"
	"ares/internal/storage"
	"ares/internal/tools"
)

func fastLLMServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// newCtxUpgradeSystem собирает AgentSystem с реальным HTTP LLM (httptest) и заданными
// RootDir/WorkspaceDir для проверки синхронизации s.Ctx при параллельных Run.
func newCtxUpgradeSystem(t *testing.T, rootDir, workspaceDir, srvURL string) (*AgentSystem, *storage.Store) {
	t.Helper()
	env := map[string]string{
		"AI_API_KEY":                "sk-http",
		"ARES_DATA_DIR":             "./data",
		"ARES_MAX_STEPS":            "10",
		"ARES_LANG":                 "en",
		"ARES_PROVIDER":             "openai",
		"ARES_MODEL":                "test-model",
		"ARES_BASE_URL":             srvURL,
		"ARES_MODEL_CONTEXT_DETECT": "0",
	}
	cfg := config.LoadConfig(env, rootDir)
	store := storage.New(cfg.DataDir)
	ctx := tools.ToolContext{
		RootDir:      rootDir,
		DataDir:      cfg.DataDir,
		KnowledgeDir: cfg.KnowledgeDir,
		WorkspaceDir: workspaceDir,
	}
	system, err := NewAgentSystem(AgentSystemOptions{
		Config:  &cfg,
		Ctx:     ctx,
		Storage: store,
		Tools:   allTools(),
		Env:     env,
	})
	if err != nil {
		t.Fatalf("NewAgentSystem: %v", err)
	}
	return system, store
}

// TestNewAgentSystemCopiesEnvMap: NewAgentSystem копирует переданную map Env — последующие
// мутации исходной map (например Runtime.PersistSettings) не меняют s.env этого AgentSystem.
func TestNewAgentSystemCopiesEnvMap(t *testing.T) {
	env := map[string]string{
		"AI_API_KEY":    "sk-test",
		"ARES_MODEL":    "before",
		"ARES_DATA_DIR": "./data",
		"ARES_LANG":     "en",
	}
	dir := t.TempDir()
	cfg := config.LoadConfig(env, dir)
	store := storage.New(cfg.DataDir)
	sys, err := NewAgentSystem(AgentSystemOptions{
		Config:  &cfg,
		Ctx:     tools.ToolContext{RootDir: dir, DataDir: cfg.DataDir, KnowledgeDir: cfg.KnowledgeDir},
		Storage: store,
		Tools:   allTools(),
		Env:     env,
	})
	if err != nil {
		t.Fatalf("NewAgentSystem: %v", err)
	}
	env["ARES_MODEL"] = "after"
	env["ARES_NEW_KEY"] = "new"
	sys.mu.Lock()
	gotModel := sys.env["ARES_MODEL"]
	_, hasNew := sys.env["ARES_NEW_KEY"]
	sys.mu.Unlock()
	if gotModel != "before" || hasNew {
		t.Errorf("s.env алиасит исходную map: ARES_MODEL=%q hasNew=%v", gotModel, hasNew)
	}
}

// TestConcurrentRunUpgradeRootDirSnapshot — регрессия на гонку upgradeRootDir/чтения s.Ctx:
// параллельные Run разных сессий одного AgentSystem вызывают upgradeRootDir (RootDir
// переключается с не-repo на repo) и одновременно читают RootDir/WorkspaceDir, кэши
// промпта/LLM и ToolContext хода. Без t.Parallel(): resolveRootDir — пакетная переменная.
func TestConcurrentRunUpgradeRootDirSnapshot(t *testing.T) {
	for _, tc := range []string{"implicit-workspace", "explicit-workspace"} {
		t.Run(tc, func(t *testing.T) {
			oldRoot := t.TempDir()
			repo := makeRepoDir(t)
			explicitWS := ""
			if tc == "explicit-workspace" {
				explicitWS = t.TempDir()
			}
			stubResolveRootDir(t, repo)
			srv := fastLLMServer(t)
			system, store := newCtxUpgradeSystem(t, oldRoot, explicitWS, srv.URL)

			const workers = 8
			const iters = 4
			sessions := make([]string, workers)
			for i := range sessions {
				sess, err := store.CreateSession("g", string(RoleOrchestrator), "")
				if err != nil {
					t.Fatalf("CreateSession: %v", err)
				}
				sessions[i] = sess.ID
			}

			var wg sync.WaitGroup
			errs := make(chan error, workers*iters)
			for w := 0; w < workers; w++ {
				wg.Add(1)
				go func(w int) {
					defer wg.Done()
					for it := 0; it < iters; it++ {
						// Прямой вызов upgradeRootDir + чтения кэшей/снимка конкурируют с Run.
						system.upgradeRootDir()
						snap := system.toolContextSnapshot()
						if snap.RootDir != oldRoot && snap.RootDir != repo {
							errs <- fmt.Errorf("worker %d: снимок RootDir = %q (want %q or %q)", w, snap.RootDir, oldRoot, repo)
							continue
						}
						_ = system.evolutionPromptLine(context.Background())
						_ = system.repoPromptLine(context.Background())
						_ = system.skillsPromptLine(snap.RootDir)
						_ = system.llmFor(RoleOrchestrator)
						if _, err := system.Run(context.Background(), RoleOrchestrator, "hi", RunOptions{SessionID: sessions[w]}); err != nil {
							errs <- fmt.Errorf("worker %d iter %d: Run: %w", w, it, err)
						}
					}
				}(w)
			}
			wg.Wait()
			close(errs)
			for err := range errs {
				t.Error(err)
			}

			system.mu.Lock()
			gotRoot, gotWS := system.Ctx.RootDir, system.Ctx.WorkspaceDir
			system.mu.Unlock()
			if gotRoot != repo {
				t.Errorf("итоговый RootDir = %q, want repo %q", gotRoot, repo)
			}
			wantWS := explicitWS
			if wantWS == "" {
				wantWS = oldRoot
			}
			if gotWS != wantWS {
				t.Errorf("итоговый WorkspaceDir = %q, want %q", gotWS, wantWS)
			}
		})
	}
}
