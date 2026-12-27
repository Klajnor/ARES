package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"ares/internal/agent"
)

// TestCLIProviderRef: идентификатор провайдера для баннера — id встроенного пресета
// по (api, baseURL), id провайдера из models.json, иначе сам api.
func TestCLIProviderRef(t *testing.T) {
	// Без рантайма — встроенные пресеты.
	if got := cliProviderRef(nil, "openai", "https://api.deepseek.com"); got != "deepseek" {
		t.Errorf("cliProviderRef(nil, deepseek) = %q, want deepseek", got)
	}
	if got := cliProviderRef(nil, "openai", "https://unknown.example/v1"); got != "openai" {
		t.Errorf("cliProviderRef(nil, unknown) = %q, want openai", got)
	}

	// Провайдер из models.json: id из файла вместо API-типа.
	_, settingsDir, _ := setupAutomationTest(t)
	content := `{"providers": {"acme": {"baseUrl": "https://acme.example/v1", "models": [{"id": "a1"}]}}}`
	if err := os.WriteFile(filepath.Join(settingsDir, "models.json"), []byte(content), 0o600); err != nil {
		t.Fatalf("models.json: %v", err)
	}
	var out, errOut bytes.Buffer
	rt, _, err := buildRuntime("", settingsDir, runtimeParams{Stdout: &out, Stderr: &errOut})
	if err != nil {
		t.Fatalf("buildRuntime: %v", err)
	}
	if got := cliProviderRef(rt, "openai", "https://acme.example/v1"); got != "acme" {
		t.Errorf("cliProviderRef(models.json) = %q, want acme", got)
	}
	// Пресет по-прежнему матчится, неизвестный endpoint — API-тип как есть.
	if got := cliProviderRef(rt, "openai", "https://api.deepseek.com"); got != "deepseek" {
		t.Errorf("cliProviderRef(preset) = %q, want deepseek", got)
	}
	if got := cliProviderRef(rt, "anthropic", "https://unknown.example/v1"); got != "anthropic" {
		t.Errorf("cliProviderRef(unknown) = %q, want anthropic", got)
	}
}

// TestCLIBannerRoleUsesSessionOverridesAndProviderID: баннер запуска берёт эффективную
// модель роли с учётом session-level model_change и ProviderID (alibaba/qwen4-max).
func TestCLIBannerRoleUsesSessionOverridesAndProviderID(t *testing.T) {
	_, settingsDir, _ := setupAutomationTest(t)
	agentsJSON := `{"default_agent": "orchestrator_smart", "agents": {
		"orchestrator_smart": {"model": "deepseek/deepseek-chat"},
		"orchestrator": {"model": "alibaba/qwen4-max"}
	}}`
	if err := os.WriteFile(filepath.Join(settingsDir, "agents.json"), []byte(agentsJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	rt, _, err := buildRuntime("", settingsDir, runtimeParams{Stdout: &out, Stderr: &errOut})
	if err != nil {
		t.Fatalf("buildRuntime: %v", err)
	}
	sess, err := rt.Storage.CreateSession("s", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rt.Storage.AddModelChange(sess.ID, "openai", "override-model", "https://override.example/v1"); err != nil {
		t.Fatal(err)
	}
	// Сессия orchestrator_smart с model_change: баннер показывает override, а не глобальный конфиг.
	banner := cliBannerRole(rt, agent.RoleName("orchestrator_smart"), rt.Roles.Role("orchestrator_smart"), &sess, false)
	if banner == nil || banner.Model != "override-model" || banner.BaseURL != "https://override.example/v1" {
		t.Errorf("banner role (session override) = %+v, want override-model", banner)
	}
	// После переключения агента на orchestrator reset-маркер сбрасывает override:
	// баннер показывает модель пресета alibaba и ProviderID для ключа.
	switched, err := rt.SwitchSessionAgent(sess.ID, "orchestrator")
	if err != nil {
		t.Fatalf("SwitchSessionAgent: %v", err)
	}
	banner = cliBannerRole(rt, agent.RoleName("orchestrator"), rt.Roles.Role("orchestrator"), switched, false)
	if banner == nil || banner.Model != "qwen4-max" || banner.ProviderID != "alibaba" {
		t.Errorf("banner role (orchestrator) = %+v, want alibaba/qwen4-max", banner)
	}
	// --no-session: без чтения ветки, роль как есть.
	banner = cliBannerRole(rt, agent.RoleName("orchestrator"), rt.Roles.Role("orchestrator"), &sess, true)
	if banner == nil || banner.Model != "qwen4-max" {
		t.Errorf("banner role (no-session) = %+v", banner)
	}
}
