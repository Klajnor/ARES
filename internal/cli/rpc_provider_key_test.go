package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"ares/internal/config"
	"ares/internal/settings"
	"ares/internal/storage"
)

func clearCLIKeyEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{
		"AI_API_KEY", "ARES_API_KEY", "DEEPSEEK_API_KEY", "ANTHROPIC_API_KEY",
		"OPENAI_API_KEY", "GEMINI_API_KEY", "GOOGLE_API_KEY",
		"ARES_ORCHESTRATOR_SMART_API_KEY", "ARES_ORCHESTRATOR_API_KEY",
		"MY_ROLE_KEY", "ARES_MODEL", "ARES_BASE_URL", "ARES_PROVIDER",
	} {
		t.Setenv(k, "")
	}
	t.Setenv("ARES_MODEL_CONTEXT_DETECT", "0")
	t.Setenv("ARES_LANG", "en")
}

func addCLIStoredKey(t *testing.T, settingsDir, provider, secret string) {
	t.Helper()
	db, err := settings.Open(config.SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatalf("settings.Open: %v", err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.AddProviderKey(provider, "main", secret); err != nil {
		t.Fatalf("AddProviderKey(%s): %v", provider, err)
	}
}

func writeCLIFile(t *testing.T, settingsDir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(settingsDir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

const cliDeepSeekRoleAgents = `{"default_agent": "orchestrator_smart", "agents": {
	"orchestrator_smart": {"model": "deepseek/deepseek-chat"}
}}`

// TestBuildRuntimeProviderOverrideResolvesKey: buildRuntime с --provider anthropic
// пересчитывает ключ primary-роли: без ключа anthropic — "", с ключом anthropic — ключ
// anthropic (не сохранённый ключ deepseek).
func TestBuildRuntimeProviderOverrideResolvesKey(t *testing.T) {
	_, settingsDir, _ := setupAutomationTest(t)
	clearCLIKeyEnv(t)
	writeCLIFile(t, settingsDir, "agents.json", cliDeepSeekRoleAgents)
	addCLIStoredKey(t, settingsDir, "deepseek", "sk-deepseek-live-AAAA")

	var out, errOut bytes.Buffer
	rt, primaryRole, err := buildRuntime("", settingsDir, runtimeParams{Provider: "anthropic", Stdout: &out, Stderr: &errOut})
	if err != nil {
		t.Fatalf("buildRuntime(no anthropic key): %v", err)
	}
	role := rt.Roles.Role("orchestrator_smart")
	if role == nil {
		rt.Close()
		t.Fatal("orchestrator_smart role missing")
	}
	if role.Provider != "anthropic" || role.ProviderID != "" || role.BaseURL != "https://api.anthropic.com" {
		t.Errorf("role after --provider anthropic = %+v", role)
	}
	if role.APIKey != "" || primaryRole.APIKey != "" || rt.Roles.Role(rt.Primary).APIKey != "" {
		t.Errorf("deepseek key leaked after --provider anthropic: role=%q primary=%q map=%q", role.APIKey, primaryRole.APIKey, rt.Roles.Role(rt.Primary).APIKey)
	}
	if strings.Contains(role.APIKey, "sk-deepseek-live-AAAA") {
		t.Errorf("role keeps deepseek key: %q", role.APIKey)
	}
	rt.Close()

	// С сохранённым ключом anthropic роль получает именно его.
	addCLIStoredKey(t, settingsDir, "anthropic", "sk-ant-live-BBBB")
	out.Reset()
	errOut.Reset()
	rt2, primaryRole2, err := buildRuntime("", settingsDir, runtimeParams{Provider: "anthropic", Stdout: &out, Stderr: &errOut})
	if err != nil {
		t.Fatalf("buildRuntime(with anthropic key): %v", err)
	}
	defer rt2.Close()
	role2 := rt2.Roles.Role("orchestrator_smart")
	if role2 == nil || role2.APIKey != "sk-ant-live-BBBB" || primaryRole2.APIKey != "sk-ant-live-BBBB" {
		t.Errorf("role with anthropic key = %+v (primary %+v), want sk-ant-live-BBBB", role2, primaryRole2)
	}
	if strings.Contains(role2.APIKey, "sk-deepseek-live-AAAA") {
		t.Errorf("role got deepseek key: %q", role2.APIKey)
	}
}

type cliProxyRequest struct {
	Path   string
	APIKey string
	Auth   string
	Body   string
}

type cliAnthropicProxy struct {
	mu       sync.Mutex
	requests []cliProxyRequest
	server   *httptest.Server
}

func newCLIAnthropicProxy(t *testing.T) *cliAnthropicProxy {
	t.Helper()
	p := &cliAnthropicProxy{}
	p.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		p.mu.Lock()
		p.requests = append(p.requests, cliProxyRequest{
			Path:   r.URL.Path,
			APIKey: r.Header.Get("x-api-key"),
			Auth:   r.Header.Get("Authorization"),
			Body:   string(raw),
		})
		p.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`)
	}))
	t.Cleanup(p.server.Close)
	return p
}

func (p *cliAnthropicProxy) snapshot() []cliProxyRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]cliProxyRequest(nil), p.requests...)
}

// runRPCProviderOverrideCase: реальный `ares rpc --session <orchestrator> --provider anthropic --model ...`
// с models.json, перекрывающим baseUrl deepseek/anthropic на локальный httptest-прокси.
// Проверяет, что ключ deepseek НЕ утекает в HTTP-заголовки/тело, а ключ anthropic
// подставляется, если сохранён.
func runRPCProviderOverrideCase(t *testing.T, withAnthropicKey bool) {
	t.Helper()
	_, settingsDir, dataDir := setupAutomationTest(t)
	clearCLIKeyEnv(t)
	// Страховка от внешней сети: если baseUrl не перекрыт локальным сервером, запрос не уйдёт наружу.
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	proxy := newCLIAnthropicProxy(t)
	modelsJSON := `{"providers": {
		"deepseek": {"api": "openai", "baseUrl": ` + jsonQuote(proxy.server.URL) + `, "defaultModel": "deepseek-chat",
			"models": [{"id": "deepseek-chat"}]},
		"anthropic": {"api": "anthropic", "baseUrl": ` + jsonQuote(proxy.server.URL) + `, "defaultModel": "claude-sonnet-4-5",
			"models": [{"id": "claude-sonnet-4-5"}]}
	}}`
	writeCLIFile(t, settingsDir, "models.json", modelsJSON)
	writeCLIFile(t, settingsDir, "agents.json", `{"default_agent": "orchestrator_smart", "agents": {
		"orchestrator_smart": {"model": "deepseek/deepseek-chat"},
		"orchestrator": {"model": "deepseek/deepseek-chat"}
	}}`)
	const deepseekKey = "sk-deepseek-live-AAAA"
	const anthropicKey = "sk-ant-live-BBBB"
	addCLIStoredKey(t, settingsDir, "deepseek", deepseekKey)
	if withAnthropicKey {
		addCLIStoredKey(t, settingsDir, "anthropic", anthropicKey)
	}

	store := storage.New(dataDir)
	sess, err := store.CreateSession("RPC provider override", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	h := startRPCHarness(t, settingsDir, []string{
		"--session", sess.ID, "--provider", "anthropic", "--model", "claude-sonnet-4-5",
	})
	h.in.send(`{"id":"p1","type":"prompt","message":"hello provider"}`)
	recs := h.waitID("p1")
	resp := findResponse(recs, "p1")
	if resp == nil || resp["success"] != true {
		t.Fatalf("RPC prompt failed: %#v\nstdout:\n%s\nstderr:\n%s", resp, h.out.String(), h.errOut.String())
	}
	h.in.send(`{"id":"s1","type":"shutdown"}`)
	h.waitID("s1")
	if code := h.waitExit(); code != 0 {
		t.Errorf("RPC exit = %d\nstderr:\n%s", code, h.errOut.String())
	}

	reqs := proxy.snapshot()
	if len(reqs) == 0 {
		t.Fatal("local proxy received no requests (RPC request did not go to the local base_url)")
	}
	for i, req := range reqs {
		if req.Path != "/v1/messages" {
			t.Errorf("proxy[%d] path = %q, want /v1/messages (Anthropic API)", i, req.Path)
		}
		if strings.Contains(req.APIKey, deepseekKey) || strings.Contains(req.Auth, deepseekKey) || strings.Contains(req.Body, deepseekKey) {
			t.Errorf("proxy[%d] leaked deepseek key: x-api-key=%q auth=%q", i, req.APIKey, req.Auth)
		}
		if withAnthropicKey {
			if req.APIKey != anthropicKey {
				t.Errorf("proxy[%d] x-api-key = %q, want anthropic key", i, req.APIKey)
			}
		} else {
			if req.APIKey != "" || req.Auth != "" {
				t.Errorf("proxy[%d] auth headers must be empty without anthropic key: x-api-key=%q auth=%q", i, req.APIKey, req.Auth)
			}
		}
	}
}

func jsonQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestRPCProviderOverrideNoKeyLeak(t *testing.T) {
	runRPCProviderOverrideCase(t, false)
}

func TestRPCProviderOverrideUsesAnthropicKey(t *testing.T) {
	runRPCProviderOverrideCase(t, true)
}

// TestProviderOverrideKeepsRoleAPIKeyEnv: явный api_key_env роли (и ARES_<ROLE>_API_KEY)
// сохраняется при --model на том же провайдере/endpoint (ResolveRoleAPIKey уважает явный ключ роли).
func TestProviderOverrideKeepsRoleAPIKeyEnv(t *testing.T) {
	_, settingsDir, _ := setupAutomationTest(t)
	clearCLIKeyEnv(t)
	t.Setenv("MY_ROLE_KEY", "sk-role-env-key")
	addCLIStoredKey(t, settingsDir, "deepseek", "sk-deepseek-stored-9999")
	writeCLIFile(t, settingsDir, "agents.json", `{"default_agent": "orchestrator_smart", "agents": {
		"orchestrator_smart": {"model": "deepseek/deepseek-chat", "api_key_env": "MY_ROLE_KEY"}
	}}`)
	var out, errOut bytes.Buffer
	rt, primaryRole, err := buildRuntime("", settingsDir, runtimeParams{Model: "deepseek-chat", Stdout: &out, Stderr: &errOut})
	if err != nil {
		t.Fatalf("buildRuntime: %v", err)
	}
	defer rt.Close()
	if primaryRole.APIKey != "sk-role-env-key" || rt.Roles.Role("orchestrator_smart").APIKey != "sk-role-env-key" {
		t.Errorf("api_key_env lost after --model override: primary=%q role=%q, want sk-role-env-key", primaryRole.APIKey, rt.Roles.Role("orchestrator_smart").APIKey)
	}

	// Явный ARES_<ROLE>_API_KEY роли также сохраняется.
	clearCLIKeyEnv(t)
	t.Setenv("ARES_ORCHESTRATOR_API_KEY", "sk-role-env-key-2")
	writeCLIFile(t, settingsDir, "agents.json", `{"default_agent": "orchestrator_smart", "agents": {
		"orchestrator_smart": {"model": "deepseek/deepseek-chat"},
		"orchestrator": {"model": "deepseek/deepseek-chat"}
	}}`)
	out.Reset()
	errOut.Reset()
	rt2, _, err := buildRuntime("", settingsDir, runtimeParams{Stdout: &out, Stderr: &errOut})
	if err != nil {
		t.Fatalf("buildRuntime(2): %v", err)
	}
	defer rt2.Close()
	rc := rt2.Roles.Role("orchestrator")
	if rc == nil {
		t.Fatal("orchestrator role missing")
	}
	if err := applyPrimaryOverrides(rt2, "orchestrator", rc, "deepseek-chat", ""); err != nil {
		t.Fatalf("applyPrimaryOverrides(orchestrator): %v", err)
	}
	if rc.APIKey != "sk-role-env-key-2" {
		t.Errorf("ARES_<ROLE>_API_KEY lost after --model override: %+v, want sk-role-env-key-2", rc)
	}
}
