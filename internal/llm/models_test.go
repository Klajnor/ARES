package llm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestModelsEndpoint(t *testing.T) {
	cases := []struct {
		provider, base, want string
	}{
		{"openai", "https://api.openai.com/v1", "https://api.openai.com/v1/models"},
		{"openai", "https://api.openai.com/v1/", "https://api.openai.com/v1/models"},
		{"openai", "  https://openrouter.ai/api/v1  ", "https://openrouter.ai/api/v1/models"},
		{"openai", "https://proxy.example/v1/chat/completions", "https://proxy.example/v1/models"},
		{"", "https://api.deepseek.com", "https://api.deepseek.com/models"},
		{"openai", "", ""},
		{"anthropic", "", "https://api.anthropic.com/v1/models"},
		{"anthropic", "https://api.anthropic.com", "https://api.anthropic.com/v1/models"},
		{"anthropic", "https://api.anthropic.com/", "https://api.anthropic.com/v1/models"},
		{"anthropic", "https://api.anthropic.com/v1", "https://api.anthropic.com/v1/models"},
		{"anthropic", "https://api.anthropic.com/v1/messages", "https://api.anthropic.com/v1/models"},
		{"ANTHROPIC", "https://proxy.example/v1/messages", "https://proxy.example/v1/models"},
		{"anthropic", "https://proxy.example/messages", "https://proxy.example/v1/models"},
	}
	for _, tc := range cases {
		if got := ModelsEndpoint(tc.base, tc.provider); got != tc.want {
			t.Errorf("ModelsEndpoint(%q, %q) = %q, want %q", tc.base, tc.provider, got, tc.want)
		}
	}
}

func withResetModelContextCache(t *testing.T) {
	t.Helper()
	ResetModelContextCache()
	t.Cleanup(ResetModelContextCache)
}

func TestDetectModelContextWindowOpenAIFormats(t *testing.T) {
	withResetModelContextCache(t)

	body := `{"data":[
		{"id":"deepseek/deepseek-v3","context_length":163840},
		{"id":"qwen/qwen3-max","top_provider":{"context_length":262144}},
		{"id":"no-window-model","name":"x"},
		{"id":"float-model","context_window":1000000.0},
		{"id":"string-model","max_model_len":"524288"}
	]}`
	var gotPath, gotAuth, gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth, gotUA = r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("User-Agent")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	ctx := context.Background()
	cases := []struct {
		model string
		want  int
		ok    bool
	}{
		{"deepseek/deepseek-v3", 163840, true},
		{"qwen/qwen3-max", 262144, true},
		{"float-model", 1000000, true},
		{"string-model", 524288, true},
		{"no-window-model", 0, false},
		{"missing-model", 0, false},
	}
	for _, tc := range cases {
		got, ok := DetectModelContextWindow(ctx, srv.Client(), "openai", srv.URL, "sk-secret", tc.model, 2*time.Second)
		if got != tc.want || ok != tc.ok {
			t.Errorf("Detect(%q) = (%d,%v), want (%d,%v)", tc.model, got, ok, tc.want, tc.ok)
		}
	}
	if gotPath != "/models" {
		t.Errorf("path = %q, want /models", gotPath)
	}
	if gotAuth != "Bearer sk-secret" {
		t.Errorf("Authorization = %q", gotAuth)
	}
	if !strings.HasPrefix(gotUA, "ares/") {
		t.Errorf("User-Agent = %q, want ares/...", gotUA)
	}
	if _, ok := DetectModelContextWindow(ctx, srv.Client(), "openai", srv.URL, "", "deepseek/deepseek-v3", 2*time.Second); !ok {
		t.Error("empty api key must still detect (Authorization omitted)")
	}
}

func TestDetectModelContextWindowAnthropicHeadersAndFormats(t *testing.T) {
	withResetModelContextCache(t)

	body := `{"data":[
		{"type":"model","id":"claude-sonnet-4","display_name":"Claude","max_input_tokens":200000},
		{"type":"model","id":"claude-opus-4","max_input_tokens":200000,"context_window":500000},
		{"type":"model","id":"claude-no-window"}
	]}`
	var gotPath, gotKey, gotVersion, gotAuth, gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotKey = r.Header.Get("x-api-key")
		gotVersion = r.Header.Get("anthropic-version")
		gotAuth = r.Header.Get("Authorization")
		gotUA = r.Header.Get("User-Agent")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	ctx := context.Background()
	if w, ok := DetectModelContextWindow(ctx, srv.Client(), "anthropic", srv.URL, "sk-ant", "claude-sonnet-4", 2*time.Second); !ok || w != 200000 {
		t.Fatalf("detect anthropic = (%d,%v), want (200000,true)", w, ok)
	}
	if gotPath != "/v1/models" {
		t.Errorf("path = %q, want /v1/models", gotPath)
	}
	if gotKey != "sk-ant" {
		t.Errorf("x-api-key = %q, want sk-ant", gotKey)
	}
	if gotVersion != AnthropicVersion {
		t.Errorf("anthropic-version = %q, want %q", gotVersion, AnthropicVersion)
	}
	if gotAuth != "" {
		t.Errorf("anthropic request must not send Authorization: %q", gotAuth)
	}
	if !strings.HasPrefix(gotUA, "ares/") {
		t.Errorf("User-Agent = %q", gotUA)
	}
	// Приоритет полей: context_window раньше max_input_tokens.
	if w, ok := DetectModelContextWindow(ctx, srv.Client(), "anthropic", srv.URL, "sk-ant", "claude-opus-4", 2*time.Second); !ok || w != 500000 {
		t.Errorf("detect claude-opus-4 = (%d,%v), want (500000,true)", w, ok)
	}
	if w, ok := DetectModelContextWindow(ctx, srv.Client(), "anthropic", srv.URL, "sk-ant", "claude-no-window", 2*time.Second); ok || w != 0 {
		t.Errorf("detect claude-no-window = (%d,%v), want (0,false)", w, ok)
	}
}

func TestDetectModelContextWindowTopLevelArrayAndModelsKey(t *testing.T) {
	withResetModelContextCache(t)

	for name, body := range map[string]string{
		"array":  `[{"id":"m1","context_length":32000}]`,
		"models": `{"models":[{"name":"m1","input_token_limit":32000}]}`,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(body))
		}))
		if w, ok := DetectModelContextWindow(context.Background(), srv.Client(), "openai", srv.URL, "", "m1", 2*time.Second); !ok || w != 32000 {
			t.Errorf("%s: detect = (%d,%v), want (32000,true)", name, w, ok)
		}
		srv.Close()
	}
}

func TestDetectModelContextWindowModelMatching(t *testing.T) {
	withResetModelContextCache(t)

	body := `{"data":[
		{"id":"org/Model-Exact","context_length":111},
		{"id":"vendor/model-case","context_length":222},
		{"id":"bare-model","context_length":333},
		{"id":"ambig/a","context_length":400},
		{"id":"ambig/b","context_length":500}
	]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	ctx := context.Background()

	cases := []struct {
		model string
		want  int
		ok    bool
	}{
		{"org/Model-Exact", 111, true},          // точное
		{"org/model-exact", 111, true},          // регистр
		{"Model-Exact", 111, true},              // последний сегмент entry ↔ model
		{"vendor/model-case", 222, true},        // точное
		{"model-case", 222, true},               // entry vendor/model ↔ model
		{"VENDOR/MODEL-CASE", 222, true},        // регистр
		{"vendor/bare-model", 333, true},        // model с префиксом → entry по последнему сегменту
		{"ambig/a", 400, true},                  // точное однозначно
		{"other/model-case", 0, false},          // разные vendor-префиксы не матчатся
		{"without-prefix-bare-model", 0, false}, // суффикс не сегмент → не матч
	}
	for _, tc := range cases {
		got, ok := DetectModelContextWindow(ctx, srv.Client(), "openai", srv.URL, "", tc.model, 2*time.Second)
		if got != tc.want || ok != tc.ok {
			t.Errorf("match %q = (%d,%v), want (%d,%v)", tc.model, got, ok, tc.want, tc.ok)
		}
	}

	// Неоднозначность (два разных окна на один запрос) → false.
	ambigSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"v1/dup","context_length":10},{"id":"v2/dup","context_length":20}]}`))
	}))
	t.Cleanup(ambigSrv.Close)
	if w, ok := DetectModelContextWindow(ctx, ambigSrv.Client(), "openai", ambigSrv.URL, "", "dup", 2*time.Second); ok || w != 0 {
		t.Errorf("ambiguous match = (%d,%v), want (0,false)", w, ok)
	}
}

func TestDetectModelContextWindowErrors(t *testing.T) {
	withResetModelContextCache(t)

	reject := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	srv404 := httptest.NewServer(reject)
	t.Cleanup(srv404.Close)
	srv500 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv500.Close)
	srvBad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"m",`))
	}))
	t.Cleanup(srvBad.Close)
	srvEmpty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	t.Cleanup(srvEmpty.Close)

	ctx := context.Background()
	for name, srv := range map[string]*httptest.Server{"404": srv404, "500": srv500, "badjson": srvBad, "empty": srvEmpty} {
		if w, ok := DetectModelContextWindow(ctx, srv.Client(), "openai", srv.URL, "k", "m", 2*time.Second); ok || w != 0 {
			t.Errorf("%s: detect = (%d,%v), want (0,false)", name, w, ok)
		}
	}

	// Таймаут: сервер висит дольше переданного таймаута.
	srvSlow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	t.Cleanup(srvSlow.Close)
	start := time.Now()
	if w, ok := DetectModelContextWindow(ctx, srvSlow.Client(), "openai", srvSlow.URL, "k", "m", 30*time.Millisecond); ok || w != 0 {
		t.Errorf("timeout: detect = (%d,%v), want (0,false)", w, ok)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("timeout took %v, want fast return", elapsed)
	}

	// Слишком большой ответ (> 4 MiB) → false, даже если JSON валиден.
	big := `{"data":[{"id":"m","context_length":999}]}` + strings.Repeat(" ", modelContextMaxBodyBytes)
	srvBig := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(big))
	}))
	t.Cleanup(srvBig.Close)
	if w, ok := DetectModelContextWindow(ctx, srvBig.Client(), "openai", srvBig.URL, "k", "m", 5*time.Second); ok || w != 0 {
		t.Errorf("oversized body: detect = (%d,%v), want (0,false)", w, ok)
	}

	// Пустые model/baseURL (openai) — без запроса.
	if w, ok := DetectModelContextWindow(ctx, srv404.Client(), "openai", srv404.URL, "k", "  ", time.Second); ok || w != 0 {
		t.Errorf("empty model = (%d,%v), want (0,false)", w, ok)
	}
	if w, ok := DetectModelContextWindow(ctx, srv404.Client(), "openai", "", "k", "m", time.Second); ok || w != 0 {
		t.Errorf("empty baseURL = (%d,%v), want (0,false)", w, ok)
	}
}

func TestDetectModelContextWindowCache(t *testing.T) {
	withResetModelContextCache(t)

	var hits int32
	var mu sync.Mutex
	fail := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		mu.Lock()
		defer mu.Unlock()
		if fail {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"cached-model","context_length":1000000}]}`))
	}))
	t.Cleanup(srv.Close)
	ctx := context.Background()

	if w, ok := CachedModelContextWindow("openai", srv.URL, "cached-model"); ok || w != 0 {
		t.Fatalf("cache must start empty: (%d,%v)", w, ok)
	}
	if w, ok := DetectModelContextWindow(ctx, srv.Client(), "openai", srv.URL+"/", "k", "cached-model", 2*time.Second); !ok || w != 1000000 {
		t.Fatalf("first detect = (%d,%v)", w, ok)
	}
	if got := atomic.LoadInt32(&hits); got != 1 {
		t.Fatalf("hits after first detect = %d, want 1", got)
	}
	if w, ok := CachedModelContextWindow("openai", srv.URL, "cached-model"); !ok || w != 1000000 {
		t.Errorf("cached read = (%d,%v), want (1000000,true)", w, ok)
	}
	// Повторный детект (другой регистр provider/слэш в baseURL) — из кэша, без нового запроса.
	if w, ok := DetectModelContextWindow(ctx, srv.Client(), "OpenAI", srv.URL+"/", "k", "cached-model", 2*time.Second); !ok || w != 1000000 {
		t.Errorf("second detect = (%d,%v)", w, ok)
	}
	if got := atomic.LoadInt32(&hits); got != 1 {
		t.Errorf("hits after cached detect = %d, want 1", got)
	}

	// Отрицательный кэш: ошибка запоминается и не повторяется до TTL.
	mu.Lock()
	fail = true
	mu.Unlock()
	if w, ok := DetectModelContextWindow(ctx, srv.Client(), "openai", srv.URL, "k", "missing-model", 2*time.Second); ok || w != 0 {
		t.Fatalf("failing detect = (%d,%v)", w, ok)
	}
	if got := atomic.LoadInt32(&hits); got != 2 {
		t.Fatalf("hits after first failure = %d, want 2", got)
	}
	if w, ok := DetectModelContextWindow(ctx, srv.Client(), "openai", srv.URL, "k", "missing-model", 2*time.Second); ok || w != 0 {
		t.Fatalf("negative cached detect = (%d,%v)", w, ok)
	}
	if got := atomic.LoadInt32(&hits); got != 2 {
		t.Errorf("hits after negative cached detect = %d, want 2", got)
	}
	if w, ok := CachedModelContextWindow("openai", srv.URL, "missing-model"); ok || w != 0 {
		t.Errorf("negative cached read = (%d,%v), want (0,false)", w, ok)
	}

	// Reset очищает кэш — детект снова идёт в сеть.
	ResetModelContextCache()
	mu.Lock()
	fail = false
	mu.Unlock()
	if w, ok := DetectModelContextWindow(ctx, srv.Client(), "openai", srv.URL, "k", "cached-model", 2*time.Second); !ok || w != 1000000 {
		t.Fatalf("detect after reset = (%d,%v)", w, ok)
	}
	if got := atomic.LoadInt32(&hits); got != 3 {
		t.Errorf("hits after reset = %d, want 3", got)
	}

	// Истёкший положительный TTL → снова запрос.
	ResetModelContextCache()
	modelContextPositiveTTL = 20 * time.Millisecond
	t.Cleanup(func() { modelContextPositiveTTL = 12 * time.Hour })
	if _, ok := DetectModelContextWindow(ctx, srv.Client(), "openai", srv.URL, "k", "cached-model", 2*time.Second); !ok {
		t.Fatal("detect with short TTL")
	}
	deadline := time.Now().Add(time.Second)
	for {
		if _, ok := CachedModelContextWindow("openai", srv.URL, "cached-model"); !ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("positive TTL entry did not expire")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestDetectModelContextWindowAuthNotCached: 401 не кэшируется (после исправления
// ключа детект повторяется), истёкшая запись удаляется при чтении.
func TestDetectModelContextWindowAuthNotCached(t *testing.T) {
	withResetModelContextCache(t)
	var hits int32
	var mu sync.Mutex
	auth := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		mu.Lock()
		defer mu.Unlock()
		if auth {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"m","context_length":64000}]}`))
	}))
	t.Cleanup(srv.Close)
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if w, ok := DetectModelContextWindow(ctx, srv.Client(), "openai", srv.URL, "bad", "m", 2*time.Second); ok || w != 0 {
			t.Fatalf("401 detect = (%d,%v)", w, ok)
		}
	}
	if got := atomic.LoadInt32(&hits); got != 2 {
		t.Fatalf("401 must not be cached: hits=%d, want 2", got)
	}
	mu.Lock()
	auth = false
	mu.Unlock()
	if w, ok := DetectModelContextWindow(ctx, srv.Client(), "openai", srv.URL, "good", "m", 2*time.Second); !ok || w != 64000 {
		t.Fatalf("detect after auth fix = (%d,%v), want (64000,true)", w, ok)
	}
	key := modelContextKey("openai", srv.URL, "m")
	modelContextMu.Lock()
	modelContextCache[key] = modelContextEntry{window: 64000, ok: true, expires: time.Now().Add(-time.Second)}
	modelContextMu.Unlock()
	if _, ok := CachedModelContextWindow("openai", srv.URL, "m"); ok {
		t.Fatal("expired entry must not be returned")
	}
	modelContextMu.Lock()
	_, present := modelContextCache[key]
	modelContextMu.Unlock()
	if present {
		t.Error("expired entry must be deleted on read")
	}
}
