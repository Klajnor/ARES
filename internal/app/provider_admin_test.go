package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/agent"
	"ares/internal/config"
	"ares/internal/llm"
	"ares/internal/providers"
	"ares/internal/roles"
	"ares/internal/settings"
)

func userMsg(content string) llm.Message { return llm.Message{Role: "user", Content: content} }
func assistantMsg(content string) llm.Message {
	return llm.Message{Role: "assistant", Content: content}
}

func appTestFixture(t *testing.T, settingsDir, modelsJSON, agentsJSON string) map[string]string {
	t.Helper()
	if modelsJSON != "" {
		if err := os.WriteFile(filepath.Join(settingsDir, "models.json"), []byte(modelsJSON), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if agentsJSON != "" {
		if err := os.WriteFile(filepath.Join(settingsDir, "agents.json"), []byte(agentsJSON), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return map[string]string{
		"ARES_LANG":     "en",
		"ARES_DATA_DIR": filepath.Join(t.TempDir(), "data"),
	}
}

func TestRuntimeProviderAdminLiveRefreshAndDisconnectIsolation(t *testing.T) {
	clearProviderKeyEnv(t)
	settingsDir := t.TempDir()
	modelsJSON := `{"providers": {
		"prov-a": {"api": "openai", "baseUrl": "https://a.example/v1", "defaultModel": "a1", "models": [{"id": "a1"}]},
		"prov-b": {"api": "openai", "baseUrl": "https://b.example/v1", "defaultModel": "b1", "models": [{"id": "b1"}]}
	}}`
	agentsJSON := `{"default_agent": "orchestrator_smart", "agents": {
		"orchestrator_smart": {"model": "prov-a/a1"},
		"worker-very-smart": {"model": "prov-b/b1"}
	}}`
	env := appTestFixture(t, settingsDir, modelsJSON, agentsJSON)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rt, err := New(Options{RootDir: root, Workspace: root, SettingsDir: settingsDir, Env: env})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer rt.Close()

	const keyA, keyB = "sk-prov-a-1111", "sk-prov-b-2222"
	hintA, err := rt.SaveProviderKey("prov-a", "", keyA)
	if err != nil || hintA != "…1111" {
		t.Fatalf("SaveProviderKey(prov-a) = %q, %v", hintA, err)
	}
	if _, err := rt.SaveProviderKey("prov-b", "", keyB); err != nil {
		t.Fatalf("SaveProviderKey(prov-b): %v", err)
	}
	if got := rt.Roles.Role("orchestrator_smart").APIKey; got != keyA {
		t.Errorf("orchestrator_smart key = %q, want prov-a key", got)
	}
	if got := rt.Roles.Role("worker-very-smart").APIKey; got != keyB {
		t.Errorf("worker-very-smart key = %q, want prov-b key", got)
	}
	// Статусы без секретов: имя ключа и hint (…last4), не полный секрет.
	stA := rt.ProviderKeyStatus(mustPreset(t, settingsDir, "prov-a"))
	if !stA.Connected || stA.Source != "db" || stA.KeyName != "default" || stA.Hint != "…1111" {
		t.Errorf("status prov-a = %+v", stA)
	}
	if keys, err := rt.ProviderKeySummaries("prov-a"); err != nil || len(keys) != 1 || keys[0].Hint != "…1111" {
		t.Errorf("ProviderKeySummaries = %+v, %v", keys, err)
	}

	// Разлогин только prov-a: его ключи удалены, ключ prov-b остаётся, роли пересчитаны.
	removed, err := rt.DisconnectProvider("prov-a")
	if err != nil || removed != 1 {
		t.Fatalf("DisconnectProvider(prov-a) = %d, %v; want 1", removed, err)
	}
	if got := rt.Roles.Role("orchestrator_smart").APIKey; got != "" {
		t.Errorf("orchestrator_smart key after disconnect = %q, want empty (not stale)", got)
	}
	if got := rt.Roles.Role("worker-very-smart").APIKey; got != keyB {
		t.Errorf("worker-very-smart key after disconnect prov-a = %q, want prov-b key kept", got)
	}
	if keys, _ := rt.ProviderKeySummaries("prov-b"); len(keys) != 1 {
		t.Errorf("prov-b keys must remain: %+v", keys)
	}
	if st := rt.ProviderKeyStatus(mustPreset(t, settingsDir, "prov-a")); st.Connected || st.Source != "none" {
		t.Errorf("status prov-a after disconnect = %+v", st)
	}
	// Два ключа: сохранение с явным именем и переключение активного.
	if _, err := rt.SaveProviderKey("prov-b", "backup", "sk-prov-b-3333"); err != nil {
		t.Fatalf("SaveProviderKey backup: %v", err)
	}
	keys, err := rt.ProviderKeySummaries("prov-b")
	if err != nil || len(keys) != 2 {
		t.Fatalf("prov-b keys = %+v, %v", keys, err)
	}
	if err := rt.SetActiveProviderKeyFor("prov-b", "default"); err != nil {
		t.Fatalf("SetActiveProviderKeyFor: %v", err)
	}
	if got := rt.Roles.Role("worker-very-smart").APIKey; got != keyB {
		t.Errorf("worker-very-smart key after active switch = %q, want %q", got, keyB)
	}
	if err := rt.SetActiveProviderKeyFor("prov-b", "backup"); err != nil {
		t.Fatalf("SetActiveProviderKeyFor backup: %v", err)
	}
	if got := rt.Roles.Role("worker-very-smart").APIKey; got != "sk-prov-b-3333" {
		t.Errorf("worker-very-smart key after active switch to backup = %q", got)
	}
	// ResolveRoleAPIKey для кода после model_change: b-endpoint → ключ prov-b, не prov-a.
	rc := rt.ResolveRoleAPIKey("orchestrator_smart", rolesForTest("openai", "https://b.example/v1"))
	if rc != "sk-prov-b-3333" {
		t.Errorf("ResolveRoleAPIKey(prov-b endpoint) = %q, want backup key", rc)
	}
	if rc := rt.ResolveRoleAPIKey("orchestrator_smart", rolesForTest("openai", "https://unknown.example/v1")); rc != "" {
		t.Errorf("ResolveRoleAPIKey(unknown endpoint) = %q, want empty", rc)
	}
}

func rolesForTest(provider, baseURL string) (rc roles.RoleConfig) {
	rc.Provider = provider
	rc.BaseURL = baseURL
	return rc
}

func mustPreset(t *testing.T, settingsDir, id string) providers.Provider {
	t.Helper()
	list, err := providers.Load(settingsDir)
	if err != nil {
		t.Fatalf("providers.Load: %v", err)
	}
	for _, item := range list {
		if item.ID == id {
			return item
		}
	}
	t.Fatalf("preset %q not found", id)
	return providers.Provider{}
}

// TestProviderKeyStatusesBatchMatchesSingle: пакетный статус (одно открытие ares.db)
// возвращает те же значения, что и одиночный, для БД-ключа, env-ключа и локального.
func TestProviderKeyStatusesBatchMatchesSingle(t *testing.T) {
	clearProviderKeyEnv(t)
	settingsDir := t.TempDir()
	modelsJSON := `{"providers": {
		"prov-a": {"api": "openai", "baseUrl": "https://a.example/v1", "keyEnv": "PROV_A_API_KEY", "defaultModel": "a1", "models": [{"id": "a1"}]},
		"prov-b": {"api": "openai", "baseUrl": "https://b.example/v1", "keyEnv": "PROV_B_API_KEY", "defaultModel": "b1", "models": [{"id": "b1"}]}
	}}`
	env := appTestFixture(t, settingsDir, modelsJSON, "")
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PROV_A_API_KEY", "")
	t.Setenv("PROV_B_API_KEY", "sk-env-b-5555")
	rt, err := New(Options{RootDir: root, Workspace: root, SettingsDir: settingsDir, Env: env})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer rt.Close()
	if _, err := rt.SaveProviderKey("prov-a", "", "sk-db-a-1234"); err != nil {
		t.Fatalf("SaveProviderKey: %v", err)
	}
	list, err := providers.Load(settingsDir)
	if err != nil {
		t.Fatalf("providers.Load: %v", err)
	}
	byID := map[string]providers.Provider{}
	for _, p := range list {
		byID[p.ID] = p
	}
	check := []providers.Provider{byID["prov-a"], byID["prov-b"], byID["ollama"], byID["openai"]}
	batch := rt.ProviderKeyStatuses(check)
	for _, p := range check {
		single := rt.ProviderKeyStatus(p)
		got, ok := batch[p.ID]
		if !ok {
			t.Errorf("batch missing %q", p.ID)
			continue
		}
		if got != single {
			t.Errorf("batch[%q] = %+v, single = %+v", p.ID, got, single)
		}
	}
	if st := batch["prov-a"]; !st.Connected || st.Source != "db" || st.KeyName != "default" || st.Hint != "…1234" {
		t.Errorf("prov-a status = %+v, want db key default …1234", st)
	}
	if st := batch["prov-b"]; !st.Connected || st.Source != "env" || st.EnvName != "PROV_B_API_KEY" {
		t.Errorf("prov-b status = %+v, want env PROV_B_API_KEY", st)
	}
	if st := batch["ollama"]; st.Source != "local" || st.Connected {
		t.Errorf("ollama status = %+v, want local", st)
	}
	if st := batch["openai"]; st.Source != "none" || st.Connected {
		t.Errorf("openai status = %+v, want none", st)
	}
}

// TestRuntimeHiddenModelsPersistAcrossRestart: UI-скрытие моделей хранится в settings
// ("ui_hidden_models"), не в env, и переживает пересоздание Runtime.
func TestRuntimeHiddenModelsPersistAcrossRestart(t *testing.T) {
	// Унаследованная из окружения переменная не должна влиять на проверку: t.Setenv запоминает
	// исходное значение для восстановления, Unsetenv убирает её на время теста.
	t.Setenv("ui_hidden_models", "")
	if err := os.Unsetenv("ui_hidden_models"); err != nil {
		t.Fatal(err)
	}
	clearProviderKeyEnv(t)
	settingsDir := t.TempDir()
	modelsJSON := `{"providers": {"acme": {"api": "openai", "baseUrl": "https://acme.example/v1",
		"models": [{"id": "m1"}, {"id": "m2", "hidden": true}]}}}`
	env := appTestFixture(t, settingsDir, modelsJSON, "")
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rt, err := New(Options{RootDir: root, Workspace: root, SettingsDir: settingsDir, Env: env})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if len(rt.HiddenModelsSet()) != 0 {
		t.Fatalf("initial hidden = %v", rt.HiddenModelsSet())
	}
	if err := rt.SetProviderModelsHidden("acme", []string{"m1", "m3"}, true); err != nil {
		t.Fatalf("SetProviderModelsHidden: %v", err)
	}
	if err := rt.SetProviderModelsHidden("acme", []string{"m3"}, false); err != nil {
		t.Fatalf("SetProviderModelsHidden unhide: %v", err)
	}
	set := rt.HiddenModelsSet()
	if !set["acme/m1"] || set["acme/m3"] || len(set) != 1 {
		t.Errorf("HiddenModelsSet = %v, want acme/m1 only", set)
	}
	rt.Close()
	db, err := settings.Open(config.SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatal(err)
	}
	raw, ok, err := db.Get("ui_hidden_models")
	_ = db.Close()
	if err != nil || !ok || !strings.Contains(raw, "acme/m1") || strings.Contains(raw, "acme/m3") {
		t.Errorf("ui_hidden_models = %q, ok=%v, err=%v", raw, ok, err)
	}
	if _, exists := os.LookupEnv("ui_hidden_models"); exists {
		t.Error("ui_hidden_models must not be stored in env")
	}
	// Новый Runtime на том же settingsDir видит сохранённый список.
	rt2, err := New(Options{RootDir: root, Workspace: root, SettingsDir: settingsDir, Env: env})
	if err != nil {
		t.Fatalf("New(2): %v", err)
	}
	defer rt2.Close()
	if set := rt2.HiddenModelsSet(); !set["acme/m1"] || len(set) != 1 {
		t.Errorf("hidden after restart = %v, want acme/m1", set)
	}
}

// TestSwitchSessionAgentResetsModelOverridesAndKeepsHistory: смена агента сбрасывает
// унаследованный model_change (reset-маркер в ветке), сохраняет историю сообщений,
// LeafID указывает на reset-маркер, а новый явный model_change снова действует.
func TestSwitchSessionAgentResetsModelOverridesAndKeepsHistory(t *testing.T) {
	clearProviderKeyEnv(t)
	settingsDir := t.TempDir()
	modelsJSON := `{"providers": {
		"deepseek": {"api": "openai", "baseUrl": "https://deepseek.example/v1", "defaultModel": "deepseek-chat", "models": [{"id": "deepseek-chat"}]},
		"alibaba": {"api": "openai", "baseUrl": "https://alibaba.example/v1", "defaultModel": "qwen4-max", "models": [{"id": "qwen4-max"}]}
	}}`
	agentsJSON := `{"default_agent": "orchestrator_smart", "agents": {
		"orchestrator_smart": {"model": "deepseek/deepseek-chat"},
		"orchestrator": {"model": "alibaba/qwen4-max"}
	}}`
	env := appTestFixture(t, settingsDir, modelsJSON, agentsJSON)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rt, err := New(Options{RootDir: root, Workspace: root, SettingsDir: settingsDir, Env: env})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer rt.Close()
	sess, err := rt.Storage.CreateSession("work", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Storage.AddMessage(sess.ID, userMsg("hello")); err != nil {
		t.Fatal(err)
	}
	if err := rt.Storage.AddMessage(sess.ID, assistantMsg("hi there")); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.Storage.AddModelChange(sess.ID, "openai", "model-explicit", "https://override.example/v1"); err != nil {
		t.Fatal(err)
	}
	if rc := agent.EffectiveRoleConfig(rt.Roles, rt.Storage, agent.RoleName("orchestrator_smart"), sess.ID); rc.Model != "model-explicit" || rc.BaseURL != "https://override.example/v1" {
		t.Fatalf("before switch effective = %+v, want override", rc)
	}

	updated, err := rt.SwitchSessionAgent(sess.ID, "orchestrator")
	if err != nil {
		t.Fatalf("SwitchSessionAgent: %v", err)
	}
	if updated == nil || updated.Role != "orchestrator" {
		t.Fatalf("updated session = %+v", updated)
	}
	rc := agent.EffectiveRoleConfig(rt.Roles, rt.Storage, agent.RoleName("orchestrator"), sess.ID)
	if rc.Model != "qwen4-max" || rc.BaseURL != "https://alibaba.example/v1" || rc.ProviderID != "alibaba" {
		t.Errorf("after switch effective = %+v, want alibaba/qwen4-max", rc)
	}
	// LeafID указывает на reset-маркер (model_change с reset: true), он последний в ветке.
	entries, err := rt.Storage.GetEntries(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatal("entries empty")
	}
	last := entries[len(entries)-1]
	if last.Kind != "model_change" || !last.Reset {
		t.Errorf("last entry = %+v, want model_change reset marker", last)
	}
	stored, err := rt.Storage.GetSession(sess.ID)
	if err != nil || stored == nil || stored.LeafID != last.ID {
		t.Errorf("session LeafID = %+v, want %q", stored, last.ID)
	}
	branch, err := rt.Storage.GetBranchEntries(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(branch) == 0 || branch[len(branch)-1].ID != last.ID || !branch[len(branch)-1].Reset {
		t.Errorf("active branch must end with reset marker: %+v", branch)
	}
	msgs, err := rt.Storage.GetMessages(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 || msgs[0].Content != "hello" || msgs[1].Content != "hi there" {
		t.Errorf("messages after agent switch = %+v, want history preserved", msgs)
	}
	// Повторный выбор того же агента — без нового reset-маркера.
	before := len(entries)
	if _, err := rt.SwitchSessionAgent(sess.ID, "orchestrator"); err != nil {
		t.Fatalf("SwitchSessionAgent same: %v", err)
	}
	after, _ := rt.Storage.GetEntries(sess.ID)
	if len(after) != before {
		t.Errorf("same-agent switch added entries: %d -> %d", before, len(after))
	}
	// Явный новый /model после переключения снова перекрывает модель.
	if _, err := rt.Storage.AddModelChange(sess.ID, "openai", "model-explicit2", "https://override2.example/v1"); err != nil {
		t.Fatal(err)
	}
	rc = agent.EffectiveRoleConfig(rt.Roles, rt.Storage, agent.RoleName("orchestrator"), sess.ID)
	if rc.Model != "model-explicit2" || rc.BaseURL != "https://override2.example/v1" {
		t.Errorf("explicit model_change after switch = %+v, want model-explicit2", rc)
	}
	// Не-primary роль отклоняется.
	if _, err := rt.SwitchSessionAgent(sess.ID, "worker"); err == nil {
		t.Error("SwitchSessionAgent(worker) must fail (subagent-only)")
	}
}
