package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"ares/internal/agent"
	"ares/internal/roles"
)

// TestModelChangeSameEndpointKeepsProviderIDAndKey: model_change на ТОТ ЖЕ endpoint
// (прокси с base_url роли) сохраняет ProviderID="alibaba" и ключ alibaba, а не custom;
// смена endpoint сбрасывает ProviderID и берёт ключ нового endpoint/custom.
func TestModelChangeSameEndpointKeepsProviderIDAndKey(t *testing.T) {
	clearProviderKeyEnv(t)
	const (
		alibabaKey = "sk-alibaba-proxy-1111"
		customKey  = "sk-custom-other-2222"
	)
	var mu sync.Mutex
	var proxyAuths, proxyModels []string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			http.NotFound(w, r)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		proxyAuths = append(proxyAuths, r.Header.Get("Authorization"))
		if m, ok := body["model"].(string); ok {
			proxyModels = append(proxyModels, m)
		}
		mu.Unlock()
		writeSSEPayload(w, sseTextChunk("proxy ok"))
	}))
	defer proxy.Close()
	other := newRecordingLLMServer(t, func(call int, req recordedLLMRequest) any {
		return sseTextChunk("other ok")
	})

	settingsDir := t.TempDir()
	modelsJSON := `{"providers": {
		"alibaba": {"api": "openai", "baseUrl": "https://alibaba-direct.example/v1", "defaultModel": "qwen4-max",
			"models": [{"id": "qwen4-max"}]}
	}}`
	agentsJSON := `{"default_agent": "orchestrator_smart", "agents": {
		"orchestrator_smart": {"model": "qwen4-max", "provider": "alibaba", "base_url": ` + fmt.Sprintf("%q", proxy.URL) + `, "thinking": "low"}
	}}`
	env := appTestFixture(t, settingsDir, modelsJSON, agentsJSON)
	env["ARES_DATA_DIR"] = filepath.Join(t.TempDir(), "data")
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rt, err := New(Options{RootDir: root, Workspace: root, SettingsDir: settingsDir, Env: env})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer rt.Close()
	if _, err := rt.SaveProviderKey("alibaba", "", alibabaKey); err != nil {
		t.Fatalf("SaveProviderKey(alibaba): %v", err)
	}
	if _, err := rt.SaveProviderKey("custom", "", customKey); err != nil {
		t.Fatalf("SaveProviderKey(custom): %v", err)
	}
	role := rt.Roles.Role("orchestrator_smart")
	if role == nil {
		t.Fatal("orchestrator_smart missing")
	}
	if role.ProviderID != "alibaba" || role.BaseURL != proxy.URL {
		t.Fatalf("role config before override = %+v, want ProviderID=alibaba BaseURL=%q", role, proxy.URL)
	}
	if role.APIKey != alibabaKey {
		t.Fatalf("role APIKey = %q, want alibaba key", role.APIKey)
	}

	sess, err := rt.Storage.CreateSession("work", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	// Тот же endpoint (без хвостового '/').
	if _, err := rt.Storage.AddModelChange(sess.ID, "openai", "qwen4-max", proxy.URL); err != nil {
		t.Fatal(err)
	}
	rc := agent.EffectiveRoleConfig(rt.Roles, rt.Storage, agent.RoleName("orchestrator_smart"), sess.ID)
	if rc.ProviderID != "alibaba" || rc.BaseURL != proxy.URL || rc.Model != "qwen4-max" {
		t.Errorf("same-endpoint model_change: %+v, want ProviderID=alibaba BaseURL=%q Model=qwen4-max", rc, proxy.URL)
	}
	// Тот же endpoint с хвостовым '/' — ProviderID тоже сохраняется.
	if _, err := rt.Storage.AddModelChange(sess.ID, "openai", "qwen4-max", proxy.URL+"/"); err != nil {
		t.Fatal(err)
	}
	rc = agent.EffectiveRoleConfig(rt.Roles, rt.Storage, agent.RoleName("orchestrator_smart"), sess.ID)
	if rc.ProviderID != "alibaba" {
		t.Errorf("same-endpoint model_change with trailing slash cleared ProviderID: %+v", rc)
	}
	if got := rt.ResolveRoleAPIKey("orchestrator_smart", rc); got != alibabaKey {
		t.Errorf("ResolveRoleAPIKey(same endpoint) = %q, want alibaba key", got)
	}
	// Возвращаем точный URL прокси для хода.
	if _, err := rt.Storage.AddModelChange(sess.ID, "openai", "qwen4-max", proxy.URL); err != nil {
		t.Fatal(err)
	}
	system, err := rt.NewAgentSystem(nil)
	if err != nil {
		t.Fatalf("NewAgentSystem: %v", err)
	}
	if _, err := system.Run(context.Background(), agent.RoleName("orchestrator_smart"), "hello proxy", agent.RunOptions{SessionID: sess.ID}); err != nil {
		t.Fatalf("Run(proxy): %v", err)
	}
	mu.Lock()
	auths := append([]string(nil), proxyAuths...)
	models := append([]string(nil), proxyModels...)
	mu.Unlock()
	if len(auths) == 0 {
		t.Fatal("proxy server received no requests")
	}
	for i, auth := range auths {
		if auth != "Bearer "+alibabaKey {
			t.Errorf("proxy[%d] Authorization = %q, want Bearer alibaba key", i, auth)
		}
		if strings.Contains(auth, customKey) {
			t.Errorf("proxy[%d] got custom key instead of alibaba: %q", i, auth)
		}
	}
	for i, m := range models {
		if m != "qwen4-max" {
			t.Errorf("proxy[%d] model = %q, want qwen4-max", i, m)
		}
	}

	// Контроль: model_change на ДРУГОЙ base_url сбрасывает ProviderID и берёт ключ custom.
	if _, err := rt.Storage.AddModelChange(sess.ID, "openai", "qwen4-max", other.server.URL); err != nil {
		t.Fatal(err)
	}
	rc = agent.EffectiveRoleConfig(rt.Roles, rt.Storage, agent.RoleName("orchestrator_smart"), sess.ID)
	if rc.ProviderID != "" || rc.BaseURL != other.server.URL {
		t.Errorf("different-endpoint model_change = %+v, want ProviderID empty BaseURL=%q", rc, other.server.URL)
	}
	if got := rt.ResolveRoleAPIKey("orchestrator_smart", rc); got != customKey {
		t.Errorf("ResolveRoleAPIKey(other endpoint) = %q, want custom key", got)
	}
	system2, err := rt.NewAgentSystem(nil)
	if err != nil {
		t.Fatalf("NewAgentSystem(2): %v", err)
	}
	if _, err := system2.Run(context.Background(), agent.RoleName("orchestrator_smart"), "hello other", agent.RunOptions{SessionID: sess.ID}); err != nil {
		t.Fatalf("Run(other): %v", err)
	}
	reqs := other.snapshot()
	if len(reqs) == 0 {
		t.Fatal("other server received no requests")
	}
	for i, r := range reqs {
		if r.Auth != "Bearer "+customKey {
			t.Errorf("other[%d] Authorization = %q, want custom key", i, r.Auth)
		}
		if strings.Contains(r.Auth, alibabaKey) {
			t.Errorf("other[%d] got alibaba key on foreign endpoint: %q", i, r.Auth)
		}
		if r.Model != "qwen4-max" {
			t.Errorf("other[%d] model = %q, want qwen4-max", i, r.Model)
		}
	}
}

// TestModelChangeKeyResolveErrorFailsClosed: ошибка резолвера ключа целевого провайдера
// (битый key_enc alibaba) даёт пустой ключ, а не ключ исходного провайдера роли —
// ни прямой ResolveRoleAPIKey, ни ход с model_change на B не сливают ключ A.
func TestModelChangeKeyResolveErrorFailsClosed(t *testing.T) {
	clearProviderKeyEnv(t)
	const (
		deepseekKey = "sk-deepseek-source-AAAA"
		alibabaKey  = "sk-alibaba-broken-BBBB"
	)
	srvB := newRecordingLLMServer(t, func(call int, req recordedLLMRequest) any {
		return sseTextChunk("B ok")
	})
	settingsDir := t.TempDir()
	modelsJSON := `{"providers": {
		"deepseek": {"api": "openai", "baseUrl": "https://deepseek.example/v1", "defaultModel": "deepseek-chat",
			"models": [{"id": "deepseek-chat"}]},
		"alibaba": {"api": "openai", "baseUrl": ` + fmt.Sprintf("%q", srvB.server.URL) + `, "defaultModel": "qwen4-max",
			"models": [{"id": "qwen4-max"}]}
	}}`
	agentsJSON := `{"default_agent": "orchestrator_smart", "agents": {
		"orchestrator_smart": {"model": "deepseek/deepseek-chat"}
	}}`
	env := appTestFixture(t, settingsDir, modelsJSON, agentsJSON)
	env["ARES_DATA_DIR"] = filepath.Join(t.TempDir(), "data")
	env["ARES_PROVIDER"] = "openai"
	env["ARES_BASE_URL"] = "https://deepseek.example/v1"
	env["ARES_MODEL"] = "deepseek-chat"
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	addStoredKey(t, settingsDir, "deepseek", "main", deepseekKey, false)
	addStoredKey(t, settingsDir, "alibaba", "main", alibabaKey, false)
	tamperStoredKey(t, settingsDir, "alibaba", "main")
	rt, err := New(Options{RootDir: root, Workspace: root, SettingsDir: settingsDir, Env: env})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer rt.Close()
	if role := rt.Roles.Role("orchestrator_smart"); role == nil || role.APIKey != deepseekKey {
		t.Fatalf("role source key = %+v, want %q", role, deepseekKey)
	}
	// Прямой вызов: ключ alibaba не расшифровывается → fail-closed "" (не старый ключ A).
	rc := roles.RoleConfig{Provider: "openai", ProviderID: "alibaba", BaseURL: "https://alibaba-direct.example/v1", Model: "qwen4-max", APIKey: deepseekKey}
	if got := rt.ResolveRoleAPIKey("orchestrator_smart", rc); got != "" {
		t.Errorf("ResolveRoleAPIKey on decrypt error = %q, want empty (fail-closed)", got)
	}

	// Ход с model_change на B (endpoint alibaba, битый ключ): запрос уходит БЕЗ ключа A.
	sess, err := rt.Storage.CreateSession("work", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rt.Storage.AddModelChange(sess.ID, "openai", "qwen4-max", srvB.server.URL); err != nil {
		t.Fatal(err)
	}
	system, err := rt.NewAgentSystem(nil)
	if err != nil {
		t.Fatalf("NewAgentSystem: %v", err)
	}
	if _, err := system.Run(context.Background(), agent.RoleName("orchestrator_smart"), "hello B", agent.RunOptions{SessionID: sess.ID}); err != nil {
		t.Fatalf("Run(B): %v", err)
	}
	reqs := srvB.snapshot()
	if len(reqs) == 0 {
		t.Fatal("server B received no requests")
	}
	for i, r := range reqs {
		if r.Auth != "" {
			t.Errorf("B[%d] Authorization = %q, want empty on resolver error", i, r.Auth)
		}
		if strings.Contains(r.Auth, deepseekKey) || strings.Contains(r.Auth, "AAAA") {
			t.Errorf("B[%d] leaked source provider key: %q", i, r.Auth)
		}
	}
}
