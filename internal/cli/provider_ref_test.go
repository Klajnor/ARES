package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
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
