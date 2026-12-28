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

// TestDetectModelLimitsOpenCodeNestedLimit: OpenCode Go отдаёт лимиты во вложенном
// объекте limit.{context,output} — окно и лимит вывода читаются оттуда.
func TestDetectModelLimitsOpenCodeNestedLimit(t *testing.T) {
	withResetModelContextCache(t)

	body := `{"object":"list","data":[
		{"id":"deepseek-v4.1-flash","type":"chat","limit":{"context":1000000,"output":384000}},
		{"id":"kimi-k3","type":"chat","limit":{"context":1048576,"output":1048576}},
		{"id":"ctx-only","type":"chat","limit":{"context":200000}},
		{"id":"out-only","type":"chat","limit":{"output":4096}},
		{"id":"no-limits","type":"chat","limit":{}}
	]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	ctx := context.Background()

	cases := []struct {
		model    string
		want     ModelLimits
		ok       bool
		wantCtx  int
		ctxFound bool
	}{
		{"deepseek-v4.1-flash", ModelLimits{1000000, 384000}, true, 1000000, true},
		{"kimi-k3", ModelLimits{1048576, 1048576}, true, 1048576, true},
		{"ctx-only", ModelLimits{200000, 0}, true, 200000, true},
		{"out-only", ModelLimits{0, 4096}, true, 0, false},
		{"no-limits", ModelLimits{}, false, 0, false},
		{"missing", ModelLimits{}, false, 0, false},
	}
	for _, tc := range cases {
		got, ok := DetectModelLimits(ctx, srv.Client(), "openai", srv.URL, "k", tc.model, 2*time.Second)
		if got != tc.want || ok != tc.ok {
			t.Errorf("DetectModelLimits(%q) = (%+v,%v), want (%+v,%v)", tc.model, got, ok, tc.want, tc.ok)
		}
		// DetectModelContextWindow — обратная совместимость: только окно контекста.
		w, okW := DetectModelContextWindow(ctx, srv.Client(), "openai", srv.URL, "k", tc.model, 2*time.Second)
		if w != tc.wantCtx || okW != tc.ctxFound {
			t.Errorf("DetectModelContextWindow(%q) = (%d,%v), want (%d,%v)", tc.model, w, okW, tc.wantCtx, tc.ctxFound)
		}
		// Кэш хранит оба лимита.
		cm, okC := CachedModelLimits("openai", srv.URL, tc.model)
		if okC != tc.ok || cm != tc.want {
			t.Errorf("CachedModelLimits(%q) = (%+v,%v), want (%+v,%v)", tc.model, cm, okC, tc.want, tc.ok)
		}
		cw, okCW := CachedModelContextWindow("openai", srv.URL, tc.model)
		if cw != tc.wantCtx || okCW != tc.ctxFound {
			t.Errorf("CachedModelContextWindow(%q) = (%d,%v), want (%d,%v)", tc.model, cw, okCW, tc.wantCtx, tc.ctxFound)
		}
	}
}

// TestDetectModelLimitsFlatFieldsAndTopProvider: плоские поля DeepSeek
// (context_window + max_output_tokens), старый context_length, max_completion_tokens /
// output_token_limit и вложенные объекты top_provider / top_provider.limit.
func TestDetectModelLimitsFlatFieldsAndTopProvider(t *testing.T) {
	withResetModelContextCache(t)

	body := `{"object":"list","data":[
		{"id":"deepseek-flash","context_window":1048576,"max_output_tokens":393216},
		{"id":"deepseek-v4-pro","context_window":1048576,"max_output_tokens":393216},
		{"id":"old-format","context_length":128000},
		{"id":"completion","context_length":64000,"max_completion_tokens":8192},
		{"id":"out-limit","context_length":64000,"output_token_limit":2048},
		{"id":"tp-flat","top_provider":{"context_length":131072,"max_output_tokens":4096}},
		{"id":"tp-limit","top_provider":{"limit":{"context":262144,"output":7777}}},
		{"id":"flat-wins","context_length":999,"limit":{"context":111,"output":222},"max_output_tokens":333}
	]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	ctx := context.Background()

	cases := []struct {
		model string
		want  ModelLimits
	}{
		{"deepseek-flash", ModelLimits{1048576, 393216}},
		{"deepseek-v4-pro", ModelLimits{1048576, 393216}},
		{"old-format", ModelLimits{128000, 0}},
		{"completion", ModelLimits{64000, 8192}},
		{"out-limit", ModelLimits{64000, 2048}},
		{"tp-flat", ModelLimits{131072, 4096}},
		{"tp-limit", ModelLimits{262144, 7777}},
		{"flat-wins", ModelLimits{999, 333}},
	}
	for _, tc := range cases {
		got, ok := DetectModelLimits(ctx, srv.Client(), "openai", srv.URL, "k", tc.model, 2*time.Second)
		if !ok || got != tc.want {
			t.Errorf("DetectModelLimits(%q) = (%+v,%v), want (%+v,true)", tc.model, got, ok, tc.want)
		}
	}
}

// TestDetectModelLimitsIndependentResolution: окно контекста и лимит вывода
// разрешаются независимо; кандидат только с окном не ломает output и наоборот;
// неоднозначность одного значения обнуляет только его.
func TestDetectModelLimitsIndependentResolution(t *testing.T) {
	withResetModelContextCache(t)

	body := `{"data":[
		{"id":"v1/dup","limit":{"context":100,"output":50}},
		{"id":"v2/dup","limit":{"context":200,"output":50}},
		{"id":"v1/mixed","context_length":1000},
		{"id":"v2/mixed","context_length":1000,"max_output_tokens":900},
		{"id":"a/outdup","max_output_tokens":10},
		{"id":"b/outdup","max_output_tokens":20}
	]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	ctx := context.Background()

	// Окно неоднозначно → 0, output однозначен → 50.
	got, ok := DetectModelLimits(ctx, srv.Client(), "openai", srv.URL, "", "dup", 2*time.Second)
	if !ok || got != (ModelLimits{0, 50}) {
		t.Errorf("dup = (%+v,%v), want ({0 50},true)", got, ok)
	}
	// Кандидат без output не мешает окну; output берётся у того, у кого он есть.
	got, ok = DetectModelLimits(ctx, srv.Client(), "openai", srv.URL, "", "mixed", 2*time.Second)
	if !ok || got != (ModelLimits{1000, 900}) {
		t.Errorf("mixed = (%+v,%v), want ({1000 900},true)", got, ok)
	}
	// Output неоднозначен → 0, окна нет вовсе → false.
	if got, ok = DetectModelLimits(ctx, srv.Client(), "openai", srv.URL, "", "outdup", 2*time.Second); ok || got != (ModelLimits{}) {
		t.Errorf("outdup = (%+v,%v), want (zero,false)", got, ok)
	}
}

// TestFetchProviderModels: публичный список моделей (все записи, включая
// decision/embedding) с полями id/type/family/name/description и лимитами.
func TestFetchProviderModels(t *testing.T) {
	body := `{"object":"list","data":[
		{"id":"deepseek-v4.1-flash","type":"chat","name":"DeepSeek V4.1 Flash 1214","description":"desc","family":"deepseek-flash","limit":{"context":1000000,"output":384000}},
		{"id":"gpt-5.6-luna","context_window":1050000,"max_output_tokens":128000},
		{"id":"vibes","type":"embedding"},
		{"id":"decision-model","type":"decision","limit":{"context":100,"output":20}}
	]}`
	var gotPath, gotAuth, gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth, gotUA = r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("User-Agent")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	models, err := FetchProviderModels(context.Background(), srv.Client(), "openai", srv.URL, "sk-test", 2*time.Second)
	if err != nil {
		t.Fatalf("FetchProviderModels: %v", err)
	}
	if gotPath != "/models" {
		t.Errorf("path = %q, want /models", gotPath)
	}
	if gotAuth != "Bearer sk-test" {
		t.Errorf("Authorization = %q", gotAuth)
	}
	if !strings.HasPrefix(gotUA, "ares/") {
		t.Errorf("User-Agent = %q", gotUA)
	}
	if len(models) != 4 {
		t.Fatalf("models = %d, want 4: %+v", len(models), models)
	}
	want := RemoteModel{
		ID: "deepseek-v4.1-flash", ContextWindow: 1000000, MaxOutput: 384000,
		Type: "chat", Family: "deepseek-flash", Name: "DeepSeek V4.1 Flash 1214", Description: "desc",
	}
	if models[0] != want {
		t.Errorf("models[0] = %+v, want %+v", models[0], want)
	}
	if models[1].ID != "gpt-5.6-luna" || models[1].ContextWindow != 1050000 || models[1].MaxOutput != 128000 || models[1].Type != "" {
		t.Errorf("models[1] = %+v", models[1])
	}
	if models[2].ID != "vibes" || models[2].Type != "embedding" {
		t.Errorf("models[2] = %+v", models[2])
	}
	if models[3].ID != "decision-model" || models[3].ContextWindow != 100 || models[3].MaxOutput != 20 {
		t.Errorf("models[3] = %+v", models[3])
	}
}

// TestFetchProviderModelsErrors: 401/403, битый JSON, oversize, таймаут и пустой
// baseURL возвращают error без паники и без утечки тела ответа в текст ошибки.
func TestFetchProviderModelsErrors(t *testing.T) {
	ctx := context.Background()
	for name, status := range map[string]int{"401": http.StatusUnauthorized, "403": http.StatusForbidden, "500": http.StatusInternalServerError} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"error":"secret-body-should-not-leak"}`))
		}))
		_, err := FetchProviderModels(ctx, srv.Client(), "openai", srv.URL, "k", 2*time.Second)
		srv.Close()
		if err == nil {
			t.Errorf("%s: FetchProviderModels = nil error, want error", name)
		} else if strings.Contains(err.Error(), "secret-body") {
			t.Errorf("%s: тело ответа утекло в ошибку: %v", name, err)
		}
	}
	srvBad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"m",`))
	}))
	t.Cleanup(srvBad.Close)
	if _, err := FetchProviderModels(ctx, srvBad.Client(), "openai", srvBad.URL, "k", 2*time.Second); err == nil {
		t.Error("bad json: want error")
	}
	big := `{"data":[{"id":"m","context_length":999}]}` + strings.Repeat(" ", modelContextMaxBodyBytes)
	srvBig := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(big))
	}))
	t.Cleanup(srvBig.Close)
	if _, err := FetchProviderModels(ctx, srvBig.Client(), "openai", srvBig.URL, "k", 5*time.Second); err == nil {
		t.Error("oversize: want error")
	}
	srvSlow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	t.Cleanup(srvSlow.Close)
	start := time.Now()
	if _, err := FetchProviderModels(ctx, srvSlow.Client(), "openai", srvSlow.URL, "k", 30*time.Millisecond); err == nil {
		t.Error("timeout: want error")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("timeout took %v, want fast return", elapsed)
	}
	if _, err := FetchProviderModels(ctx, http.DefaultClient, "openai", "", "k", time.Second); err == nil {
		t.Error("empty base URL: want error")
	}
}

// TestDetectModelLimitsCacheBothValues: кэш хранит context+output; 401/403 не
// кэшируются (после исправления ключа детект повторяется).
func TestDetectModelLimitsCacheBothValues(t *testing.T) {
	withResetModelContextCache(t)

	var hits int32
	var mu sync.Mutex
	mode := "401"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		mu.Lock()
		m := mode
		mu.Unlock()
		switch m {
		case "401":
			w.WriteHeader(http.StatusUnauthorized)
		case "403":
			w.WriteHeader(http.StatusForbidden)
		default:
			_, _ = w.Write([]byte(`{"data":[{"id":"m","limit":{"context":1048576,"output":393216}}]}`))
		}
	}))
	t.Cleanup(srv.Close)
	ctx := context.Background()

	for i := 0; i < 2; i++ {
		if got, ok := DetectModelLimits(ctx, srv.Client(), "openai", srv.URL, "bad", "m", 2*time.Second); ok || got != (ModelLimits{}) {
			t.Fatalf("401 detect = (%+v,%v)", got, ok)
		}
	}
	mu.Lock()
	mode = "403"
	mu.Unlock()
	if _, ok := DetectModelLimits(ctx, srv.Client(), "openai", srv.URL, "bad", "m", 2*time.Second); ok {
		t.Fatal("403 detect must fail")
	}
	if got := atomic.LoadInt32(&hits); got != 3 {
		t.Fatalf("401/403 must not be cached: hits=%d, want 3", got)
	}
	mu.Lock()
	mode = "ok"
	mu.Unlock()
	want := ModelLimits{ContextWindow: 1048576, MaxOutput: 393216}
	if got, ok := DetectModelLimits(ctx, srv.Client(), "openai", srv.URL, "good", "m", 2*time.Second); !ok || got != want {
		t.Fatalf("detect after auth fix = (%+v,%v), want (%+v,true)", got, ok, want)
	}
	if got := atomic.LoadInt32(&hits); got != 4 {
		t.Fatalf("hits after success = %d, want 4", got)
	}
	// Повторный детект и чтение кэша — без новых запросов, оба значения на месте.
	if got, ok := DetectModelLimits(ctx, srv.Client(), "openai", srv.URL, "good", "m", 2*time.Second); !ok || got != want {
		t.Errorf("cached detect = (%+v,%v)", got, ok)
	}
	if got, ok := CachedModelLimits("openai", srv.URL, "m"); !ok || got != want {
		t.Errorf("CachedModelLimits = (%+v,%v), want (%+v,true)", got, ok, want)
	}
	if got := atomic.LoadInt32(&hits); got != 4 {
		t.Errorf("cached read went to network: hits=%d, want 4", got)
	}
}
