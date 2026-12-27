package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"ares/internal/config"
	"ares/internal/roles"
	"ares/internal/settings"
)

// TestApplyPrimaryOverridesProviderID: --model сам по себе сохраняет ProviderID; смена
// API-провайдера/endpoint (--provider anthropic) сбрасывает ProviderID, а явный тот же
// endpoint для пресета с прокси сохраняет ProviderID.
func TestApplyPrimaryOverridesProviderID(t *testing.T) {
	rc := &roles.RoleConfig{Provider: "openai", ProviderID: "deepseek", BaseURL: "https://api.deepseek.com", Model: "deepseek-chat"}
	if err := applyPrimaryOverrides(nil, "orchestrator_smart", rc, "deepseek-chat", ""); err != nil {
		t.Fatal(err)
	}
	if rc.ProviderID != "deepseek" {
		t.Errorf("--model only cleared ProviderID: %+v", rc)
	}
	if err := applyPrimaryOverrides(nil, "orchestrator_smart", rc, "", "anthropic"); err != nil {
		t.Fatal(err)
	}
	if rc.ProviderID != "" || rc.Provider != "anthropic" || rc.BaseURL != "https://api.anthropic.com" {
		t.Errorf("--provider anthropic: %+v, want ProviderID empty and anthropic endpoint", rc)
	}

	proxy := &roles.RoleConfig{Provider: "openai", ProviderID: "alibaba", BaseURL: "http://127.0.0.1:9999/v1", Model: "qwen4-max"}
	if err := applyPrimaryOverrides(nil, "worker", proxy, "qwen4-max", "openai"); err != nil {
		t.Fatal(err)
	}
	if proxy.ProviderID != "alibaba" || proxy.BaseURL != "http://127.0.0.1:9999/v1" {
		t.Errorf("same endpoint override must keep ProviderID: %+v", proxy)
	}
}

// TestCLIProviderOverrideResolvesKeyForNewEndpoint: роль с ProviderID=deepseek и
// сохранённым ключом deepseek после --provider anthropic не использует ключ deepseek.
func TestCLIProviderOverrideResolvesKeyForNewEndpoint(t *testing.T) {
	_, settingsDir, _ := setupAutomationTest(t)
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("DEEPSEEK_API_KEY", "")
	db, err := settings.Open(config.SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatalf("settings.Open: %v", err)
	}
	if _, err := db.AddProviderKey("deepseek", "main", "sk-deepseek-cli-1111"); err != nil {
		_ = db.Close()
		t.Fatalf("AddProviderKey: %v", err)
	}
	_ = db.Close()
	agentsJSON := `{"default_agent": "orchestrator_smart", "agents": {
		"orchestrator_smart": {"model": "deepseek/deepseek-chat"}
	}}`
	if err := os.WriteFile(filepath.Join(settingsDir, "agents.json"), []byte(agentsJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	rt, _, err := buildRuntime("", settingsDir, runtimeParams{Stdout: &out, Stderr: &errOut})
	if err != nil {
		t.Fatalf("buildRuntime: %v", err)
	}
	rc := rt.Roles.Role("orchestrator_smart")
	if rc == nil || rc.ProviderID != "deepseek" || rc.APIKey != "sk-deepseek-cli-1111" {
		t.Fatalf("role before override = %+v, want ProviderID=deepseek with stored key", rc)
	}
	if err := applyPrimaryOverrides(rt, "orchestrator_smart", rc, "claude-sonnet-4-5", "anthropic"); err != nil {
		t.Fatalf("applyPrimaryOverrides: %v", err)
	}
	if rc.ProviderID != "" {
		t.Errorf("ProviderID after --provider anthropic = %q, want empty", rc.ProviderID)
	}
	if rc.APIKey != "" {
		t.Errorf("role APIKey after --provider anthropic = %q, want empty (no deepseek key leak)", rc.APIKey)
	}
	// Баннер показывает фактический endpoint, а не исходный пресет deepseek.
	banner := cliBannerRole(rt, "orchestrator_smart", rc, nil, true)
	if banner == nil || banner.ProviderID != "" || banner.Provider != "anthropic" {
		t.Errorf("banner role = %+v", banner)
	}
	if got := cliProviderRef(rt, banner.Provider, banner.BaseURL); got != "anthropic" {
		t.Errorf("banner provider ref = %q, want anthropic", got)
	}
}
