package agent

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"ares/internal/config"
	"ares/internal/llm"
	"ares/internal/storage"
	"ares/internal/tools"
)

const (
	largeHistoryMessages = 100
	largeHistoryRunes    = 8000
)

// seedLargeHistory добавляет ~200k токенов истории (100 сообщений × ~2000 токенов).
func seedLargeHistory(t *testing.T, store *storage.Store, sessionID string) {
	t.Helper()
	seedHistoryMessages(t, store, sessionID, largeHistoryMessages)
}

// seedHistoryMessages добавляет n сообщений по ~2000 токенов (30 → ~60k токенов).
func seedHistoryMessages(t *testing.T, store *storage.Store, sessionID string, n int) {
	t.Helper()
	pad := strings.Repeat("a", largeHistoryRunes)
	for i := 0; i < n; i++ {
		content := fmt.Sprintf("m%03d %s", i, pad)
		if err := store.AddMessage(sessionID, llm.Message{Role: "user", Content: content}); err != nil {
			t.Fatalf("AddMessage %d: %v", i, err)
		}
	}
}

// TestMaybeAutoCompactUsesProvidedWindow: окно 1 000 000 не сжимает историю ~200k токенов,
// окно 128 000 — сжимает (тот же порог, что и раньше: window - CompactReserve).
func TestMaybeAutoCompactUsesProvidedWindow(t *testing.T) {
	t.Parallel()
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {{Text: "SUMMARY"}},
	}, 5, nil)
	sess, err := h.store.CreateSession("s", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	seedLargeHistory(t, h.store, sess.ID)
	history, err := h.store.GetMessages(sess.ID)
	if err != nil {
		t.Fatalf("GetMessages: %v", err)
	}
	if tokens := estimateHistoryTokens(history); tokens < 190000 {
		t.Fatalf("история слишком маленькая для теста: %d токенов", tokens)
	}

	unchanged, err := h.system.maybeAutoCompact(context.Background(), sess.ID, "sys", history, 1_000_000)
	if err != nil {
		t.Fatalf("maybeAutoCompact(1M): %v", err)
	}
	if len(unchanged) != len(history) {
		t.Errorf("окно 1M не должно сжимать: сообщений %d, ожидалось %d", len(unchanged), len(history))
	}
	entries, _ := h.store.GetEntries(sess.ID)
	if got := countCompactions(entries); got != 0 {
		t.Fatalf("окно 1M: compaction entries = %d, want 0", got)
	}

	compacted, err := h.system.maybeAutoCompact(context.Background(), sess.ID, "sys", history, 128_000)
	if err != nil {
		t.Fatalf("maybeAutoCompact(128k): %v", err)
	}
	if len(compacted) >= len(history) {
		t.Errorf("окно 128k должно сжать историю: стало %d из %d", len(compacted), len(history))
	}
	entries, _ = h.store.GetEntries(sess.ID)
	if got := countCompactions(entries); got != 1 {
		t.Errorf("окно 128k: compaction entries = %d, want 1", got)
	}
}

// chatOKHandler отвечает на /chat/completions обычным ответом OpenAI-совместимого API.
func chatOKHandler(t *testing.T) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	}
}

func newLookupTestSystem(t *testing.T, dir string, env map[string]string, httpClient *http.Client,
	llmFactory func(RoleName, string) LlmLike,
	lookup func(ctx context.Context, provider, baseURL, apiKey, model string) (int, bool),
	fallback ...func(provider, baseURL, model string) int) (*AgentSystem, *storage.Store) {
	t.Helper()
	var fallbackFn func(provider, baseURL, model string) int
	if len(fallback) > 0 {
		fallbackFn = fallback[0]
	}
	base := map[string]string{
		"AI_API_KEY":     "sk-http",
		"ARES_DATA_DIR":  "./data",
		"ARES_MAX_STEPS": "10",
		"ARES_LANG":      "en",
	}
	for k, v := range env {
		base[k] = v
	}
	cfg := config.LoadConfig(base, dir)
	ctx := tools.ToolContext{RootDir: dir, DataDir: cfg.DataDir, KnowledgeDir: cfg.KnowledgeDir, WorkspaceDir: dir}
	store := storage.New(cfg.DataDir)
	system, err := NewAgentSystem(AgentSystemOptions{
		Config:                &cfg,
		Ctx:                   ctx,
		Storage:               store,
		Tools:                 allTools(),
		Env:                   base,
		HTTPClient:            httpClient,
		LLMFactory:            llmFactory,
		ContextWindowLookup:   lookup,
		ContextWindowFallback: fallbackFn,
	})
	if err != nil {
		t.Fatalf("NewAgentSystem: %v", err)
	}
	return system, store
}

// TestRunAutoCompactionUsesLookupWindow: приоритет окна — провайдер (ContextWindowLookup) >
// явный ARES_CONTEXT_WINDOW > дефолт 128000; при ARES_MODEL_CONTEXT_DETECT=0 lookup не вызывается.
func TestRunAutoCompactionUsesLookupWindow(t *testing.T) {
	t.Parallel()
	var chatCalls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/chat/completions" {
			atomic.AddInt32(&chatCalls, 1)
		}
		chatOKHandler(t)(w, r)
	}))
	t.Cleanup(srv.Close)

	t.Run("provider 1M overrides explicit 64000", func(t *testing.T) {
		var calls int32
		var gotProvider, gotBaseURL, gotAPIKey, gotModel string
		lookup := func(_ context.Context, provider, baseURL, apiKey, model string) (int, bool) {
			atomic.AddInt32(&calls, 1)
			gotProvider, gotBaseURL, gotAPIKey, gotModel = provider, baseURL, apiKey, model
			return 1_000_000, true
		}
		atomic.StoreInt32(&chatCalls, 0)
		sys, store := newLookupTestSystem(t, t.TempDir(), map[string]string{
			"ARES_PROVIDER":       "openai",
			"ARES_MODEL":          "big-model",
			"ARES_BASE_URL":       srv.URL,
			"ARES_CONTEXT_WINDOW": "64000",
		}, srv.Client(), nil, lookup)
		sess, err := store.CreateSession("s", string(RoleOrchestrator), "")
		if err != nil {
			t.Fatal(err)
		}
		seedLargeHistory(t, store, sess.ID)
		outcome, err := sys.Run(context.Background(), RoleOrchestrator, "hello", RunOptions{SessionID: sess.ID})
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if outcome.Text != "ok" {
			t.Errorf("outcome.Text = %q, want ok", outcome.Text)
		}
		if got := atomic.LoadInt32(&calls); got != 1 {
			t.Errorf("lookup calls = %d, want 1", got)
		}
		if gotProvider != "openai" || gotBaseURL != srv.URL || gotAPIKey != "sk-http" || gotModel != "big-model" {
			t.Errorf("lookup args = provider=%q baseURL=%q apiKey=%q model=%q", gotProvider, gotBaseURL, gotAPIKey, gotModel)
		}
		entries, _ := store.GetEntries(sess.ID)
		if got := countCompactions(entries); got != 0 {
			t.Errorf("compaction entries = %d, want 0 (окно 1M)", got)
		}
		if got := atomic.LoadInt32(&chatCalls); got != 1 {
			t.Errorf("LLM calls = %d, want 1 (без сжатия)", got)
		}
	})

	t.Run("lookup false falls back to 128k and compacts", func(t *testing.T) {
		var calls int32
		lookup := func(context.Context, string, string, string, string) (int, bool) {
			atomic.AddInt32(&calls, 1)
			return 0, false
		}
		atomic.StoreInt32(&chatCalls, 0)
		sys, store := newLookupTestSystem(t, t.TempDir(), map[string]string{
			"ARES_PROVIDER": "openai",
			"ARES_MODEL":    "big-model",
			"ARES_BASE_URL": srv.URL,
		}, srv.Client(), nil, lookup)
		sess, err := store.CreateSession("s", string(RoleOrchestrator), "")
		if err != nil {
			t.Fatal(err)
		}
		seedLargeHistory(t, store, sess.ID)
		if _, err := sys.Run(context.Background(), RoleOrchestrator, "hello", RunOptions{SessionID: sess.ID}); err != nil {
			t.Fatalf("Run: %v", err)
		}
		if got := atomic.LoadInt32(&calls); got != 1 {
			t.Errorf("lookup calls = %d, want 1", got)
		}
		entries, _ := store.GetEntries(sess.ID)
		if got := countCompactions(entries); got != 1 {
			t.Errorf("compaction entries = %d, want 1 (дефолт 128k)", got)
		}
		if got := atomic.LoadInt32(&chatCalls); got != 2 {
			t.Errorf("LLM calls = %d, want 2 (сжатие + ход)", got)
		}
	})

	t.Run("lookup false uses explicit 64000 window", func(t *testing.T) {
		var calls int32
		lookup := func(context.Context, string, string, string, string) (int, bool) {
			atomic.AddInt32(&calls, 1)
			return 0, false
		}
		atomic.StoreInt32(&chatCalls, 0)
		sys, store := newLookupTestSystem(t, t.TempDir(), map[string]string{
			"ARES_PROVIDER":       "openai",
			"ARES_MODEL":          "big-model",
			"ARES_BASE_URL":       srv.URL,
			"ARES_CONTEXT_WINDOW": "64000",
		}, srv.Client(), nil, lookup)
		sess, err := store.CreateSession("s", string(RoleOrchestrator), "")
		if err != nil {
			t.Fatal(err)
		}
		// ~60k токенов: > 64000-16384 (сжатие), но < 128000-16384 (без сжатия).
		seedHistoryMessages(t, store, sess.ID, 30)
		if _, err := sys.Run(context.Background(), RoleOrchestrator, "hello", RunOptions{SessionID: sess.ID}); err != nil {
			t.Fatalf("Run: %v", err)
		}
		if got := atomic.LoadInt32(&calls); got != 1 {
			t.Errorf("lookup calls = %d, want 1", got)
		}
		entries, _ := store.GetEntries(sess.ID)
		if got := countCompactions(entries); got != 1 {
			t.Errorf("compaction entries = %d, want 1 (явное окно 64000)", got)
		}
		if got := atomic.LoadInt32(&chatCalls); got != 2 {
			t.Errorf("LLM calls = %d, want 2 (сжатие + ход)", got)
		}
	})

	t.Run("detect disabled uses explicit 64000 and skips lookup", func(t *testing.T) {
		var calls int32
		lookup := func(context.Context, string, string, string, string) (int, bool) {
			atomic.AddInt32(&calls, 1)
			return 1_000_000, true
		}
		atomic.StoreInt32(&chatCalls, 0)
		sys, store := newLookupTestSystem(t, t.TempDir(), map[string]string{
			"ARES_PROVIDER":             "openai",
			"ARES_MODEL":                "big-model",
			"ARES_BASE_URL":             srv.URL,
			"ARES_CONTEXT_WINDOW":       "64000",
			"ARES_MODEL_CONTEXT_DETECT": "0",
		}, srv.Client(), nil, lookup)
		sess, err := store.CreateSession("s", string(RoleOrchestrator), "")
		if err != nil {
			t.Fatal(err)
		}
		seedHistoryMessages(t, store, sess.ID, 30)
		if _, err := sys.Run(context.Background(), RoleOrchestrator, "hello", RunOptions{SessionID: sess.ID}); err != nil {
			t.Fatalf("Run: %v", err)
		}
		if got := atomic.LoadInt32(&calls); got != 0 {
			t.Errorf("lookup calls = %d, want 0 при ARES_MODEL_CONTEXT_DETECT=0", got)
		}
		entries, _ := store.GetEntries(sess.ID)
		if got := countCompactions(entries); got != 1 {
			t.Errorf("compaction entries = %d, want 1 (явное окно 64000)", got)
		}
	})
}

// TestRunLookupSkippedWhenDetectOffOrLLMFactory: lookup не вызывается при
// ARES_MODEL_CONTEXT_DETECT=0 и при LLMFactory (тесты с фейковым LLM не ходят в сеть).
func TestRunLookupSkippedWhenDetectOffOrLLMFactory(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(chatOKHandler(t))
	t.Cleanup(srv.Close)

	t.Run("detect disabled", func(t *testing.T) {
		var calls int32
		lookup := func(context.Context, string, string, string, string) (int, bool) {
			atomic.AddInt32(&calls, 1)
			return 1_000_000, true
		}
		sys, store := newLookupTestSystem(t, t.TempDir(), map[string]string{
			"ARES_PROVIDER":             "openai",
			"ARES_MODEL":                "big-model",
			"ARES_BASE_URL":             srv.URL,
			"ARES_CONTEXT_WINDOW":       "64000",
			"ARES_MODEL_CONTEXT_DETECT": "off",
		}, srv.Client(), nil, lookup)
		sess, err := store.CreateSession("s", string(RoleOrchestrator), "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := sys.Run(context.Background(), RoleOrchestrator, "hello", RunOptions{SessionID: sess.ID}); err != nil {
			t.Fatalf("Run: %v", err)
		}
		if got := atomic.LoadInt32(&calls); got != 0 {
			t.Errorf("lookup calls = %d, want 0 при ARES_MODEL_CONTEXT_DETECT=0", got)
		}
	})

	t.Run("llm factory", func(t *testing.T) {
		var calls int32
		lookup := func(context.Context, string, string, string, string) (int, bool) {
			atomic.AddInt32(&calls, 1)
			return 1_000_000, true
		}
		log := &[]recordedCall{}
		factory := scriptedFactory(map[RoleName][]fakeStep{RoleOrchestrator: {{Text: "ok"}}}, log)
		sys, _ := newLookupTestSystem(t, t.TempDir(), map[string]string{
			"ARES_PROVIDER": "openai",
			"ARES_MODEL":    "big-model",
			"ARES_BASE_URL": srv.URL,
		}, srv.Client(), factory, lookup)
		if _, err := sys.Run(context.Background(), RoleOrchestrator, "hello", RunOptions{}); err != nil {
			t.Fatalf("Run: %v", err)
		}
		if got := atomic.LoadInt32(&calls); got != 0 {
			t.Errorf("lookup calls = %d, want 0 при LLMFactory", got)
		}
	})
}

// TestRunLookupUsesSessionModelOverride: модель/base URL из model_change активной ветки
// передаются в lookup.
func TestRunLookupUsesSessionModelOverride(t *testing.T) {
	t.Parallel()
	var chatCalls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/chat/completions" {
			atomic.AddInt32(&chatCalls, 1)
		}
		chatOKHandler(t)(w, r)
	}))
	t.Cleanup(srv.Close)

	var gotModel, gotBaseURL string
	lookup := func(_ context.Context, provider, baseURL, apiKey, model string) (int, bool) {
		gotModel, gotBaseURL = model, baseURL
		return 500_000, true
	}
	sys, store := newLookupTestSystem(t, t.TempDir(), map[string]string{
		"ARES_PROVIDER": "openai",
		"ARES_MODEL":    "base-model",
		"ARES_BASE_URL": srv.URL,
	}, srv.Client(), nil, lookup)
	sess, err := store.CreateSession("s", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddModelChange(sess.ID, "openai", "override-model", srv.URL); err != nil {
		t.Fatal(err)
	}
	if _, err := sys.Run(context.Background(), RoleOrchestrator, "hello", RunOptions{SessionID: sess.ID}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if gotModel != "override-model" || gotBaseURL != srv.URL {
		t.Errorf("lookup args = model=%q baseURL=%q, want override-model/%q", gotModel, gotBaseURL, srv.URL)
	}
	if got := atomic.LoadInt32(&chatCalls); got != 1 {
		t.Errorf("LLM calls = %d, want 1", got)
	}
}

// TestEffectiveRoleConfig: роль + session-level переопределения без AgentSystem.
func TestEffectiveRoleConfig(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	env := map[string]string{
		"AI_API_KEY":    "sk-test",
		"ARES_DATA_DIR": "./data",
		"ARES_MODEL":    "base-model",
		"ARES_BASE_URL": "https://base.example",
		"ARES_LANG":     "en",
	}
	cfg := config.LoadConfig(env, dir)
	rc := defaultRolesConfig(t, allTools(), env)
	store := storage.New(cfg.DataDir)
	sess, err := store.CreateSession("s", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatal(err)
	}

	base := EffectiveRoleConfig(rc, store, RoleOrchestrator, sess.ID)
	if base.Model != "base-model" || base.Provider != "openai" || base.BaseURL != "https://base.example" {
		t.Errorf("base config = %+v", base)
	}
	if _, err := store.AddModelChange(sess.ID, "anthropic", "claude-x", "https://anthropic.example"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddThinkingLevelChange(sess.ID, "high"); err != nil {
		t.Fatal(err)
	}
	eff := EffectiveRoleConfig(rc, store, RoleOrchestrator, sess.ID)
	if eff.Provider != "anthropic" || eff.Model != "claude-x" || eff.BaseURL != "https://anthropic.example" || eff.ReasoningEffort != "high" {
		t.Errorf("effective config = %+v", eff)
	}
	// nil-аргументы и пустая сессия — безопасный фолбэк.
	if got := EffectiveRoleConfig(nil, nil, RoleOrchestrator, ""); got.Model != "" {
		t.Errorf("nil roles config = %+v, want zero", got)
	}
	plain, err := store.CreateSession("plain", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatal(err)
	}
	if got := EffectiveRoleConfig(rc, store, RoleName("unknown"), plain.ID); got.Model != "" {
		t.Errorf("unknown role = %+v, want zero model", got)
	}
}

// TestRunContextWindowFallback: окно без опроса провайдера (ContextWindowFallback: явный
// ARES_CONTEXT_WINDOW или справочник моделей) используется, когда lookup ничего не вернул;
// результат lookup важнее fallback; nil-колбэк → Config.ContextWindow.
func TestRunContextWindowFallback(t *testing.T) {
	t.Parallel()
	var chatCalls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/chat/completions" {
			atomic.AddInt32(&chatCalls, 1)
		}
		chatOKHandler(t)(w, r)
	}))
	t.Cleanup(srv.Close)

	t.Run("fallback 1M used when lookup returns nothing", func(t *testing.T) {
		var gotProvider, gotBaseURL, gotModel string
		fallback := func(provider, baseURL, model string) int {
			gotProvider, gotBaseURL, gotModel = provider, baseURL, model
			return 1_000_000
		}
		lookup := func(context.Context, string, string, string, string) (int, bool) { return 0, false }
		atomic.StoreInt32(&chatCalls, 0)
		sys, store := newLookupTestSystem(t, t.TempDir(), map[string]string{
			"ARES_PROVIDER": "openai",
			"ARES_MODEL":    "deepseek-flash",
			"ARES_BASE_URL": srv.URL,
		}, srv.Client(), nil, lookup, fallback)
		sess, err := store.CreateSession("s", string(RoleOrchestrator), "")
		if err != nil {
			t.Fatal(err)
		}
		seedLargeHistory(t, store, sess.ID)
		if _, err := sys.Run(context.Background(), RoleOrchestrator, "hello", RunOptions{SessionID: sess.ID}); err != nil {
			t.Fatalf("Run: %v", err)
		}
		if gotProvider != "openai" || gotBaseURL != srv.URL || gotModel != "deepseek-flash" {
			t.Errorf("fallback args = provider=%q baseURL=%q model=%q", gotProvider, gotBaseURL, gotModel)
		}
		entries, _ := store.GetEntries(sess.ID)
		if got := countCompactions(entries); got != 0 {
			t.Errorf("compaction entries = %d, want 0 (окно из fallback 1M)", got)
		}
		if got := atomic.LoadInt32(&chatCalls); got != 1 {
			t.Errorf("LLM calls = %d, want 1 (без сжатия)", got)
		}
	})

	t.Run("lookup wins over fallback", func(t *testing.T) {
		fallback := func(string, string, string) int { return 64_000 }
		lookup := func(context.Context, string, string, string, string) (int, bool) { return 1_000_000, true }
		atomic.StoreInt32(&chatCalls, 0)
		sys, store := newLookupTestSystem(t, t.TempDir(), map[string]string{
			"ARES_PROVIDER": "openai",
			"ARES_MODEL":    "big-model",
			"ARES_BASE_URL": srv.URL,
		}, srv.Client(), nil, lookup, fallback)
		sess, err := store.CreateSession("s", string(RoleOrchestrator), "")
		if err != nil {
			t.Fatal(err)
		}
		// ~60k токенов: fallback 64000 сжал бы, окно 1M от lookup — нет.
		seedHistoryMessages(t, store, sess.ID, 30)
		if _, err := sys.Run(context.Background(), RoleOrchestrator, "hello", RunOptions{SessionID: sess.ID}); err != nil {
			t.Fatalf("Run: %v", err)
		}
		entries, _ := store.GetEntries(sess.ID)
		if got := countCompactions(entries); got != 0 {
			t.Errorf("compaction entries = %d, want 0 (lookup 1M важнее fallback 64000)", got)
		}
		if got := atomic.LoadInt32(&chatCalls); got != 1 {
			t.Errorf("LLM calls = %d, want 1 (без сжатия)", got)
		}
	})

	t.Run("nil fallback keeps Config.ContextWindow", func(t *testing.T) {
		lookup := func(context.Context, string, string, string, string) (int, bool) { return 0, false }
		atomic.StoreInt32(&chatCalls, 0)
		sys, store := newLookupTestSystem(t, t.TempDir(), map[string]string{
			"ARES_PROVIDER": "openai",
			"ARES_MODEL":    "big-model",
			"ARES_BASE_URL": srv.URL,
		}, srv.Client(), nil, lookup)
		sess, err := store.CreateSession("s", string(RoleOrchestrator), "")
		if err != nil {
			t.Fatal(err)
		}
		seedLargeHistory(t, store, sess.ID)
		if _, err := sys.Run(context.Background(), RoleOrchestrator, "hello", RunOptions{SessionID: sess.ID}); err != nil {
			t.Fatalf("Run: %v", err)
		}
		entries, _ := store.GetEntries(sess.ID)
		if got := countCompactions(entries); got != 1 {
			t.Errorf("compaction entries = %d, want 1 (дефолт 128k)", got)
		}
		if got := atomic.LoadInt32(&chatCalls); got != 2 {
			t.Errorf("LLM calls = %d, want 2 (сжатие + ход)", got)
		}
	})
}
