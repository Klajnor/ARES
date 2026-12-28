package app

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"ares/internal/config"
	"ares/internal/providers"
	"ares/internal/settings"
)

// probeTestNewRuntime создаёт изолированный Runtime с указанным models.json.
func probeTestNewRuntime(t *testing.T, settingsDir, modelsJSON string) *Runtime {
	t.Helper()
	env := appTestFixture(t, settingsDir, modelsJSON, "")
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rt, err := New(Options{RootDir: root, Workspace: root, SettingsDir: settingsDir, Env: env})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(rt.Close)
	return rt
}

func probeTestActiveKey(t *testing.T, settingsDir, provider string) (string, bool) {
	t.Helper()
	db, err := settings.Open(config.SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatalf("settings.Open: %v", err)
	}
	defer func() { _ = db.Close() }()
	secret, _, ok, err := db.ActiveProviderKey(provider)
	if err != nil {
		t.Fatalf("ActiveProviderKey(%s): %v", provider, err)
	}
	return secret, ok
}

const probeTestChatOK = `{"choices":[{"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}]}`

// TestProbeSendsSessionIDHeader: проба обязана слать x-opencode-session (OpenCode Go иначе
// отвечает 400 MissingSessionID раньше проверки ключа) и не менять БД.
func TestProbeSendsSessionIDHeader(t *testing.T) {
	clearProviderKeyEnv(t)
	var mu sync.Mutex
	var paths, sessions, auths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		sid := r.Header.Get("x-opencode-session")
		mu.Lock()
		paths = append(paths, r.URL.Path)
		sessions = append(sessions, sid)
		auths = append(auths, r.Header.Get("Authorization"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if sid == "" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"type":"error","error":{"type":"MissingSessionID","message":"missing x-opencode-session"}}`)
			return
		}
		_, _ = io.WriteString(w, probeTestChatOK)
	}))
	t.Cleanup(srv.Close)

	dir := t.TempDir()
	modelsJSON := `{"providers": {
		"probe-ses-prov": {"api": "openai", "baseUrl": ` + jsonQuoteStr(srv.URL) + `, "defaultModel": "m1", "models": [{"id": "m1"}]}
	}}`
	rt := probeTestNewRuntime(t, dir, modelsJSON)
	if _, err := rt.SaveProviderKey("probe-ses-prov", "default", "db-key-123456"); err != nil {
		t.Fatalf("SaveProviderKey: %v", err)
	}
	res, err := rt.ProbeProvider(context.Background(), "probe-ses-prov", "m1")
	if err != nil {
		t.Fatalf("ProbeProvider: %v", err)
	}
	if !res.OK || res.Error != "" {
		t.Fatalf("probe failed: ok=%v err=%q", res.OK, res.Error)
	}
	mu.Lock()
	pathsCopy := append([]string(nil), paths...)
	sessionsCopy := append([]string(nil), sessions...)
	authsCopy := append([]string(nil), auths...)
	mu.Unlock()
	if len(pathsCopy) == 0 {
		t.Fatal("probe made no HTTP requests")
	}
	if pathsCopy[0] != "/chat/completions" {
		t.Errorf("probe path = %q, want /chat/completions", pathsCopy[0])
	}
	if sessionsCopy[0] == "" || !strings.HasPrefix(sessionsCopy[0], "ses_") {
		t.Errorf("x-opencode-session = %q, want non-empty ses_... header", sessionsCopy[0])
	}
	if authsCopy[0] != "Bearer db-key-123456" {
		t.Errorf("Authorization = %q, want saved db key", authsCopy[0])
	}
	if secret, ok := probeTestActiveKey(t, dir, "probe-ses-prov"); !ok || secret != "db-key-123456" {
		t.Errorf("probe changed stored key: ok=%v", ok)
	}
}

// TestProbeProviderWithKeyUsesCandidateAndDoesNotSave: кандидатный ключ используется и
// маскируется, но никогда не сохраняется в БД.
func TestProbeProviderWithKeyUsesCandidateAndDoesNotSave(t *testing.T) {
	clearProviderKeyEnv(t)
	const (
		savedKey  = "saved-db-key-OLD"
		goodCand  = "candidate-key-NEW"
		badCand   = "candidate-BAD-secret-999"
		provider  = "probe-cand-prov"
		providerM = "cm"
	)
	var mu sync.Mutex
	var sessions []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		sid := r.Header.Get("x-opencode-session")
		mu.Lock()
		sessions = append(sessions, sid)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if sid == "" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"type":"error","error":{"type":"MissingSessionID","message":"missing x-opencode-session"}}`)
			return
		}
		auth := r.Header.Get("Authorization")
		if auth == "Bearer "+goodCand {
			_, _ = io.WriteString(w, probeTestChatOK)
			return
		}
		token := strings.TrimPrefix(auth, "Bearer ")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"bad key `+token+`"}}`)
	}))
	t.Cleanup(srv.Close)

	dir := t.TempDir()
	modelsJSON := `{"providers": {
		"` + provider + `": {"api": "openai", "baseUrl": ` + jsonQuoteStr(srv.URL) + `, "defaultModel": "` + providerM + `", "models": [{"id": "` + providerM + `"}]}
	}}`
	rt := probeTestNewRuntime(t, dir, modelsJSON)
	if _, err := rt.SaveProviderKey(provider, "", savedKey); err != nil {
		t.Fatalf("SaveProviderKey: %v", err)
	}

	okRes, err := rt.ProbeProviderWithKey(context.Background(), provider, providerM, goodCand)
	if err != nil {
		t.Fatalf("ProbeProviderWithKey(good): %v", err)
	}
	if !okRes.OK {
		t.Fatalf("candidate probe failed: %+v", okRes)
	}
	if okRes.KeySource != "candidate" || okRes.KeyName != "" || okRes.KeyHint != "" {
		t.Errorf("candidate key info = %q/%q/%q, want candidate/empty/empty", okRes.KeySource, okRes.KeyName, okRes.KeyHint)
	}
	if secret, ok := probeTestActiveKey(t, dir, provider); !ok || secret != savedKey {
		t.Errorf("candidate probe changed stored key (ok=%v)", ok)
	}

	badRes, err := rt.ProbeProviderWithKey(context.Background(), provider, providerM, badCand)
	if err != nil {
		t.Fatalf("ProbeProviderWithKey(bad): %v", err)
	}
	if badRes.OK {
		t.Errorf("bad candidate must fail: %+v", badRes)
	}
	if !strings.Contains(badRes.Error, "401") {
		t.Errorf("bad candidate error should mention 401: %q", badRes.Error)
	}
	if strings.Contains(badRes.Error, badCand) {
		t.Errorf("bad candidate error leaks candidate secret: %q", badRes.Error)
	}
	if secret, ok := probeTestActiveKey(t, dir, provider); !ok || secret != savedKey {
		t.Errorf("failed candidate probe changed stored key (ok=%v)", ok)
	}
	mu.Lock()
	defer mu.Unlock()
	for i, sid := range sessions {
		if !strings.HasPrefix(sid, "ses_") {
			t.Errorf("request[%d] session header = %q, want ses_...", i, sid)
		}
	}
}

// TestProbeProviderWithKeyAtOverridesBaseURL: явный Base URL пробы (шаг Connect)
// проверяется именно он, а не endpoint пресета; ключ кандидата не сохраняется.
func TestProbeProviderWithKeyAtOverridesBaseURL(t *testing.T) {
	clearProviderKeyEnv(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("x-opencode-session") == "" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"type":"error","error":{"type":"MissingSessionID","message":"missing x-opencode-session"}}`)
			return
		}
		if r.Header.Get("Authorization") != "Bearer override-cand-key" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":{"message":"bad key"}}`)
			return
		}
		if r.URL.Path != "/custom/base/chat/completions" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, probeTestChatOK)
	}))
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	modelsJSON := `{"providers": {
		"deepseek": {"baseUrl": "https://api.deepseek.com"}
	}}`
	rt := probeTestNewRuntime(t, dir, modelsJSON)
	if _, err := rt.SaveProviderKey("deepseek", "", "saved-old-key"); err != nil {
		t.Fatalf("SaveProviderKey: %v", err)
	}
	res, err := rt.ProbeProviderWithKeyAt(context.Background(), "deepseek", "deepseek-chat", srv.URL+"/custom/base", "override-cand-key")
	if err != nil {
		t.Fatalf("ProbeProviderWithKeyAt: %v", err)
	}
	if !res.OK || res.BaseURL != srv.URL+"/custom/base" {
		t.Fatalf("probe with base URL override = ok %v base %q err %q", res.OK, res.BaseURL, res.Error)
	}
	if res.KeySource != "candidate" {
		t.Errorf("KeySource = %q, want candidate", res.KeySource)
	}
	if secret, ok := probeTestActiveKey(t, dir, "deepseek"); !ok || secret != "saved-old-key" {
		t.Errorf("probe with override changed stored key (ok=%v)", ok)
	}
}

// TestProbeOpenCodeGoUsagePrecheck: для opencode-go бесплатный GET /inference/go/v1/usage
// решает 401/403 до chat-запроса; прочие статусы и 200 → обычная chat-проба.
func TestProbeOpenCodeGoUsagePrecheck(t *testing.T) {
	clearProviderKeyEnv(t)
	const (
		goKey   = "oc_sk_go_test_key_1234"
		goModel = "kimi-k3"
	)
	type usageReq struct {
		auth, ua, sid, path string
	}
	newSrv := func(t *testing.T, usageStatus int, usageBody string) (*httptest.Server, func() int, func() []usageReq) {
		t.Helper()
		var mu sync.Mutex
		chatHits := 0
		var usageReqs []usageReq
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Path == "/inference/go/v1/usage" {
				mu.Lock()
				usageReqs = append(usageReqs, usageReq{
					auth: r.Header.Get("Authorization"),
					ua:   r.Header.Get("User-Agent"),
					sid:  r.Header.Get("x-opencode-session"),
					path: r.URL.Path,
				})
				mu.Unlock()
				w.WriteHeader(usageStatus)
				_, _ = io.WriteString(w, usageBody)
				return
			}
			if strings.HasSuffix(r.URL.Path, "/chat/completions") {
				mu.Lock()
				chatHits++
				mu.Unlock()
				if r.Header.Get("x-opencode-session") == "" {
					w.WriteHeader(http.StatusBadRequest)
					_, _ = io.WriteString(w, `{"type":"error","error":{"type":"MissingSessionID","message":"missing x-opencode-session"}}`)
					return
				}
				_, _ = io.WriteString(w, probeTestChatOK)
				return
			}
			http.NotFound(w, r)
		}))
		t.Cleanup(srv.Close)
		return srv,
			func() int { mu.Lock(); defer mu.Unlock(); return chatHits },
			func() []usageReq { mu.Lock(); defer mu.Unlock(); return append([]usageReq(nil), usageReqs...) }
	}
	newRT := func(t *testing.T, srvURL string) *Runtime {
		t.Helper()
		dir := t.TempDir()
		modelsJSON := `{"providers": {
			"opencode-go": {"baseUrl": ` + jsonQuoteStr(srvURL+"/inference/go/openai/v1") + `}
		}}`
		rt := probeTestNewRuntime(t, dir, modelsJSON)
		if _, err := rt.SaveProviderKey("opencode-go", "", goKey); err != nil {
			t.Fatalf("SaveProviderKey(opencode-go): %v", err)
		}
		return rt
	}

	t.Run("401 returns immediately without chat request", func(t *testing.T) {
		srv, chatHits, usageReqs := newSrv(t, http.StatusUnauthorized, `{"error":{"type":"AuthError","message":"Unauthorized"}}`)
		rt := newRT(t, srv.URL)
		res, err := rt.ProbeProvider(context.Background(), "opencode-go", goModel)
		if err != nil {
			t.Fatalf("ProbeProvider: %v", err)
		}
		if res.OK {
			t.Errorf("401 usage must fail probe: %+v", res)
		}
		if got := chatHits(); got != 0 {
			t.Errorf("chat requests = %d, want 0 (no tokens spent on invalid key)", got)
		}
		for _, want := range []string{"401", "OpenCode Go", "API keys"} {
			if !strings.Contains(res.Error, want) {
				t.Errorf("401 error missing %q: %q", want, res.Error)
			}
		}
		if strings.Contains(res.Error, goKey) {
			t.Errorf("401 error leaks secret: %q", res.Error)
		}
		reqs := usageReqs()
		if len(reqs) != 1 {
			t.Fatalf("usage requests = %d, want 1", len(reqs))
		}
		if reqs[0].auth != "Bearer "+goKey || reqs[0].ua == "" || !strings.HasPrefix(reqs[0].sid, "ses_") {
			t.Errorf("usage request headers = %+v", reqs[0])
		}
	})

	t.Run("403 reports subscription with server message", func(t *testing.T) {
		srv, chatHits, _ := newSrv(t, http.StatusForbidden, `{"type":"error","error":{"type":"EntitlementError","message":"OpenCode Go subscription required."}}`)
		rt := newRT(t, srv.URL)
		res, err := rt.ProbeProvider(context.Background(), "opencode-go", goModel)
		if err != nil {
			t.Fatalf("ProbeProvider: %v", err)
		}
		if res.OK {
			t.Errorf("403 usage must fail probe: %+v", res)
		}
		if got := chatHits(); got != 0 {
			t.Errorf("chat requests = %d, want 0", got)
		}
		for _, want := range []string{"403", "OpenCode Go subscription required."} {
			if !strings.Contains(res.Error, want) {
				t.Errorf("403 error missing %q: %q", want, res.Error)
			}
		}
	})

	t.Run("200 usage continues to chat probe", func(t *testing.T) {
		srv, chatHits, usageReqs := newSrv(t, http.StatusOK, `{"usage":{"rolling":{"status":"ok","percent":1}}}`)
		rt := newRT(t, srv.URL)
		res, err := rt.ProbeProvider(context.Background(), "opencode-go", goModel)
		if err != nil {
			t.Fatalf("ProbeProvider: %v", err)
		}
		if !res.OK || res.Error != "" {
			t.Fatalf("200 usage + chat must succeed: ok=%v err=%q", res.OK, res.Error)
		}
		if got := chatHits(); got != 1 {
			t.Errorf("chat requests = %d, want 1", got)
		}
		if len(usageReqs()) != 1 {
			t.Errorf("usage requests = %d, want 1", len(usageReqs()))
		}
	})

	t.Run("404 usage falls back to chat probe", func(t *testing.T) {
		srv, chatHits, _ := newSrv(t, http.StatusNotFound, `{"error":{"message":"not found"}}`)
		rt := newRT(t, srv.URL)
		res, err := rt.ProbeProvider(context.Background(), "opencode-go", goModel)
		if err != nil {
			t.Fatalf("ProbeProvider: %v", err)
		}
		if !res.OK || res.Error != "" {
			t.Fatalf("404 usage + chat must succeed: ok=%v err=%q", res.OK, res.Error)
		}
		if got := chatHits(); got != 1 {
			t.Errorf("chat requests = %d, want 1", got)
		}
	})
}

// TestOpenCodeGoSegmentBoundary: /inference/go матчится только как сегмент пути
// (конец пути или "/" после него), не как префикс /inference/go-something.
func TestOpenCodeGoSegmentBoundary(t *testing.T) {
	usageCases := []struct {
		base string
		want string
		ok   bool
	}{
		{"https://opencode.ai/inference/go/openai/v1", "https://opencode.ai/inference/go/v1/usage", true},
		{"https://opencode.ai/inference/go", "https://opencode.ai/inference/go/v1/usage", true},
		{"https://opencode.ai/inference/go/", "https://opencode.ai/inference/go/v1/usage", true},
		{"https://opencode.ai/proxy/inference/go/openai/v1", "https://opencode.ai/proxy/inference/go/v1/usage", true},
		{"https://opencode.ai/inference/go-something/openai/v1", "", false},
		{"https://opencode.ai/inference/go2/openai/v1", "", false},
		{"https://opencode.ai/v1", "", false},
	}
	for _, tc := range usageCases {
		got, ok := openCodeGoUsageURL(tc.base)
		if got != tc.want || ok != tc.ok {
			t.Errorf("openCodeGoUsageURL(%q) = (%q,%v), want (%q,%v)", tc.base, got, ok, tc.want, tc.ok)
		}
	}
	detectCases := []struct {
		base string
		want bool
	}{
		{"https://opencode.ai/inference/go/openai/v1", true},
		{"https://opencode.ai/inference/go", true},
		{"https://opencode.ai/inference/go-something/openai/v1", false},
		{"https://opencode.ai/inference/go2/openai/v1", false},
		{"https://opencode.ai/openai/v1", false},
		{"https://example.test/inference/go/openai/v1", false},
	}
	for _, tc := range detectCases {
		if got := isOpenCodeGoPresetOrURL(providers.Provider{}, tc.base); got != tc.want {
			t.Errorf("isOpenCodeGoPresetOrURL(%q) = %v, want %v", tc.base, got, tc.want)
		}
	}
	if !isOpenCodeGoPresetOrURL(providers.Provider{ID: "opencode-go"}, "https://example.test/v1") {
		t.Error("preset id opencode-go must match regardless of URL")
	}
}
