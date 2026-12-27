package roles

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/config"
	"ares/internal/i18n"
	"ares/internal/providers"
)

func presetByID(t *testing.T, list []providers.Provider, id string) providers.Provider {
	t.Helper()
	p, ok := findPreset(list, id)
	if !ok {
		t.Fatalf("preset %q not found", id)
	}
	return p
}

func TestAgentsProviderIDFromModelPreset(t *testing.T) {
	dir := t.TempDir()
	presets := providers.Presets()
	alibaba := presetByID(t, presets, "alibaba")

	writeAgents(t, dir, `{"agents": {"worker-very-smart": {"model": "alibaba/qwen4-max"}}}`)
	rc := load(t, dir, map[string]string{})
	w := rc.Role("worker-very-smart")
	if w.ProviderID != "alibaba" || w.Provider != "openai" || w.Model != "qwen4-max" || w.BaseURL != alibaba.BaseURL {
		t.Errorf("model preset: %+v, want ProviderID=alibaba Provider=openai Model=qwen4-max BaseURL=%q", w, alibaba.BaseURL)
	}
	if !config.ValidProvider(w.Provider) {
		t.Errorf("Provider %q invalid", w.Provider)
	}
}

func TestAgentsProviderIDExplicitProviderField(t *testing.T) {
	dir := t.TempDir()
	presets := providers.Presets()
	alibaba := presetByID(t, presets, "alibaba")

	// provider = ID пресета без base_url: применяется base URL пресета (не сбрасывается в "").
	writeAgents(t, dir, `{"agents": {"worker-very-smart": {"model": "qwen4-max", "provider": "alibaba"}}}`)
	rc := load(t, dir, map[string]string{})
	w := rc.Role("worker-very-smart")
	if w.ProviderID != "alibaba" || w.Provider != "openai" || w.Model != "qwen4-max" || w.BaseURL != alibaba.BaseURL {
		t.Errorf("provider preset ID: %+v, want ProviderID=alibaba BaseURL=%q", w, alibaba.BaseURL)
	}
	if !config.ValidProvider(w.Provider) {
		t.Errorf("Provider %q invalid", w.Provider)
	}

	// Явный base_url перекрывает base URL пресета, ProviderID остаётся (прокси к провайдеру).
	const proxyURL = "http://127.0.0.1:12345/proxy/v1"
	writeAgents(t, dir, `{"agents": {"worker-very-smart": {"model": "qwen4-max", "provider": "alibaba", "base_url": "`+proxyURL+`"}}}`)
	rc = load(t, dir, map[string]string{})
	w = rc.Role("worker-very-smart")
	if w.ProviderID != "alibaba" || w.Provider != "openai" || w.BaseURL != proxyURL {
		t.Errorf("provider preset ID + base_url: %+v", w)
	}

	// API-тип openai/anthropic без base_url: прежний сброс base_url, ProviderID пуст.
	writeAgents(t, dir, `{"agents": {"orchestrator_smart": {"model": "opencode-go/kimi-k3", "provider": "openai"}}}`)
	rc = load(t, dir, map[string]string{})
	smart := rc.Role("orchestrator_smart")
	if smart.Provider != "openai" || smart.ProviderID != "" || smart.BaseURL != "https://api.deepseek.com" {
		t.Errorf("explicit openai API type: %+v", smart)
	}
	writeAgents(t, dir, `{"agents": {"orchestrator_smart": {"model": "opencode-go/kimi-k3", "provider": "anthropic"}}}`)
	rc = load(t, dir, map[string]string{})
	smart = rc.Role("orchestrator_smart")
	if smart.Provider != "anthropic" || smart.ProviderID != "" || smart.BaseURL != DefaultAnthropicBaseURL {
		t.Errorf("explicit anthropic API type: %+v", smart)
	}
}

func TestAgentsProviderIDUnknownAndLocalization(t *testing.T) {
	dir := t.TempDir()
	writeAgents(t, dir, `{"agents": {"worker": {"provider": "nonexistent-prov"}}}`)
	cfg := testCfg(dir, map[string]string{})
	if _, err := Load(cfg, dir, map[string]string{}, allToolNames()); err == nil {
		t.Fatal("unknown provider must fail agents.json load")
	} else if !strings.Contains(err.Error(), "invalid provider") || !strings.Contains(err.Error(), "nonexistent-prov") {
		t.Errorf("en error = %v", err)
	}
	_, err := Load(cfg, dir, map[string]string{"ARES_LANG": "ru"}, allToolNames())
	if err == nil || !strings.Contains(err.Error(), "некорректный provider") {
		t.Errorf("ru error = %v", err)
	}
	// Ключ есть в en и ru с паритетом.
	for _, lang := range []string{i18n.LangEN, i18n.LangRU} {
		if got := i18n.T(lang, "roles.error.agentProviderIDUnknown", "worker", "nonexistent-prov"); !strings.Contains(got, "nonexistent-prov") || strings.Contains(got, "roles.error") {
			t.Errorf("i18n %s = %q", lang, got)
		}
	}
}

func TestAgentsProviderIDEnvOverrideClearsProviderID(t *testing.T) {
	dir := t.TempDir()
	writeAgents(t, dir, `{"agents": {"worker": {"model": "alibaba/qwen4-max"}}}`)
	rc := load(t, dir, map[string]string{})
	if rc.Role("worker").ProviderID != "alibaba" {
		t.Fatalf("setup: %+v", rc.Role("worker"))
	}
	// ARES_<ROLE>_PROVIDER явно перекрывает ProviderID из agents.json.
	cfg := testCfg(dir, map[string]string{})
	rc, err := Load(cfg, dir, map[string]string{"ARES_WORKER_PROVIDER": "anthropic"}, allToolNames())
	if err != nil {
		t.Fatalf("Load with env provider: %v", err)
	}
	w := rc.Role("worker")
	if w.Provider != "anthropic" || w.ProviderID != "" {
		t.Errorf("env provider override: %+v", w)
	}
}

func TestLegacyRolesJSONProviderSemanticsUnchanged(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "roles.json"), []byte(`{"roles": {"worker": {"provider": "anthropic", "base_url": "https://legacy.example/v1"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	rc := load(t, dir, map[string]string{})
	w := rc.Role("worker")
	if w.Provider != "anthropic" || w.BaseURL != "https://legacy.example/v1" || w.ProviderID != "" {
		t.Errorf("legacy roles.json provider semantics: %+v", w)
	}
	// agents.json с пресетом модели перекрывает provider/base_url из legacy roles.json;
	// ProviderID остаётся от пресета модели.
	writeAgents(t, dir, `{"agents": {"worker": {"model": "alibaba/qwen4-max"}}}`)
	rc = load(t, dir, map[string]string{})
	w = rc.Role("worker")
	if w.ProviderID != "alibaba" || w.Provider != "openai" || w.BaseURL == "https://legacy.example/v1" {
		t.Errorf("agents.json preset model must win over legacy roles.json: %+v", w)
	}
}
