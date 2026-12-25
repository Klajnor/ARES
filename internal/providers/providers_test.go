package providers_test

import (
	"strings"
	"testing"

	"ares/internal/config"
	"ares/internal/providers"
	"ares/internal/roles"
)

func TestPresetsOrderedUniqueAndComplete(t *testing.T) {
	wantOrder := []string{"deepseek", "openai", "anthropic", "openrouter", "google", "groq", "mistral", "xai", "opencode-go", "ollama", "lmstudio", "custom"}
	list := providers.Presets()
	if len(list) != len(wantOrder) {
		t.Fatalf("Presets() = %d, want %d", len(list), len(wantOrder))
	}
	seen := map[string]bool{}
	for i, p := range list {
		if p.ID != wantOrder[i] {
			t.Errorf("Presets()[%d].ID = %q, want %q", i, p.ID, wantOrder[i])
		}
		if seen[strings.ToLower(p.ID)] {
			t.Errorf("дублирующийся ID пресета: %q", p.ID)
		}
		seen[strings.ToLower(p.ID)] = true
		if p.Name == "" {
			t.Errorf("пресет %q без Name", p.ID)
		}
		if p.API != config.ProviderOpenAI && p.API != config.ProviderAnthropic {
			t.Errorf("пресет %q: недопустимый API %q", p.ID, p.API)
		}
		if p.NeedsKey && p.KeyHint == "" {
			t.Errorf("пресет %q: NeedsKey без KeyHint", p.ID)
		}
		if p.ID == "custom" {
			if p.BaseURL != "" || p.DefaultModel != "" || len(p.Models) != 0 || p.NeedsKey {
				t.Errorf("custom должен быть свободным: %+v", p)
			}
			continue
		}
		if p.BaseURL == "" || p.DefaultModel == "" || len(p.Models) == 0 {
			t.Errorf("пресет %q неполный: %+v", p.ID, p)
		}
		foundDefault := false
		for _, m := range p.Models {
			if m.ID == p.DefaultModel {
				foundDefault = true
			}
		}
		if !foundDefault {
			t.Errorf("пресет %q: DefaultModel %q отсутствует в Models", p.ID, p.DefaultModel)
		}
	}
}

func TestOpenCodeGoPreset(t *testing.T) {
	p, ok := providers.Find("opencode-go")
	if !ok {
		t.Fatal("Find(opencode-go) = false")
	}
	if p.Name != "OpenCode Go" || p.API != "openai" {
		t.Errorf("Name/API = %q/%q", p.Name, p.API)
	}
	if p.BaseURL != "https://opencode.ai/inference/go/openai/v1" {
		t.Errorf("BaseURL = %q", p.BaseURL)
	}
	if p.DefaultModel != "kimi-k3" {
		t.Errorf("DefaultModel = %q, want kimi-k3", p.DefaultModel)
	}
	if !p.NeedsKey || p.KeyHint != "https://opencode.ai/console" || p.KeyEnv != "OPENCODE_API_KEY" {
		t.Errorf("NeedsKey=%v KeyHint=%q KeyEnv=%q", p.NeedsKey, p.KeyHint, p.KeyEnv)
	}
	if len(p.Models) == 0 || p.Models[0].ID != "kimi-k3" {
		t.Fatalf("first model = %+v, want kimi-k3", p.Models)
	}
	found := false
	for _, m := range p.Models {
		if m.ID == p.DefaultModel {
			found = true
		}
	}
	if !found {
		t.Errorf("DefaultModel %q missing from Models", p.DefaultModel)
	}
}

func TestFind(t *testing.T) {
	p, ok := providers.Find("DeepSeek")
	if !ok || p.ID != "deepseek" {
		t.Errorf("Find(DeepSeek) = %+v, %v", p, ok)
	}
	p, ok = providers.Find("  ANTHROPIC ")
	if !ok || p.ID != "anthropic" {
		t.Errorf("Find(ANTHROPIC) = %+v, %v", p, ok)
	}
	if _, ok := providers.Find("unknown-provider"); ok {
		t.Error("Find(unknown) должен вернуть false")
	}
	if _, ok := providers.Find(""); ok {
		t.Error("Find(\"\") должен вернуть false")
	}
}

func TestMatchNormalizesAndRejectsUnknown(t *testing.T) {
	cases := []struct {
		api, base, wantID string
	}{
		{"openai", "https://api.deepseek.com", "deepseek"},
		{"openai", "https://api.deepseek.com/", "deepseek"},
		{"OpenAI", "HTTPS://API.DEEPSEEK.COM///", "deepseek"},
		{"openai", " https://api.openai.com/v1/ ", "openai"},
		{"anthropic", "https://api.anthropic.com/", "anthropic"},
		{"openai", "https://openrouter.ai/api/v1", "openrouter"},
		{"openai", "https://opencode.ai/inference/go/openai/v1/", "opencode-go"},
		{"openai", "http://localhost:11434/v1/", "ollama"},
		{"openai", "http://localhost:1234/v1", "lmstudio"},
	}
	for _, tc := range cases {
		p, ok := providers.Match(tc.api, tc.base)
		if !ok || p.ID != tc.wantID {
			t.Errorf("Match(%q, %q) = %q, %v; want %q", tc.api, tc.base, p.ID, ok, tc.wantID)
		}
	}
	rejects := []struct{ api, base string }{
		{"openai", "https://unknown.example/v1"},
		{"anthropic", "https://api.deepseek.com"},
		{"openai", ""},
		{"", "https://api.deepseek.com"},
		{"openai", "https://api.deepseek.com/extra"},
		{"openai", "http://custom.local/v1"},
	}
	for _, tc := range rejects {
		if p, ok := providers.Match(tc.api, tc.base); ok {
			t.Errorf("Match(%q, %q) = %q, want false", tc.api, tc.base, p.ID)
		}
	}
}

func TestModelsFor(t *testing.T) {
	models := providers.ModelsFor("openai", "https://api.openai.com/v1/")
	if len(models) == 0 {
		t.Fatal("ModelsFor(openai) пуст")
	}
	ids := map[string]string{}
	for _, m := range models {
		ids[m.ID] = m.Desc
	}
	if ids["gpt-4o-mini"] != "fast" {
		t.Errorf("gpt-4o-mini desc = %q, want fast", ids["gpt-4o-mini"])
	}
	if ids["o3"] != "reasoning" {
		t.Errorf("o3 desc = %q, want reasoning", ids["o3"])
	}
	if got := providers.ModelsFor("openai", "https://unknown.example/v1"); len(got) != 0 {
		t.Errorf("ModelsFor(unknown) = %v, want empty", got)
	}
	// Presets возвращают копии: мутация не портит внутренние данные.
	list := providers.Presets()
	list[0].Models[0].ID = "mutated"
	again, _ := providers.Find("deepseek")
	if again.Models[0].ID != "deepseek-flash" {
		t.Errorf("Presets вернул разделяемый слайс: %q", again.Models[0].ID)
	}
}

func TestDefaultsMatchARESDefaults(t *testing.T) {
	cfg := config.LoadConfig(map[string]string{}, t.TempDir())
	p, ok := providers.Match(cfg.Provider, cfg.BaseURL)
	if !ok || p.ID != "deepseek" {
		t.Fatalf("дефолты ARES: Match(%q, %q) = %q, %v; want deepseek", cfg.Provider, cfg.BaseURL, p.ID, ok)
	}
	if p.DefaultModel != cfg.Model {
		t.Errorf("DeepSeek DefaultModel = %q, ARES default = %q", p.DefaultModel, cfg.Model)
	}

	ap, ok := providers.Match(config.ProviderAnthropic, roles.DefaultAnthropicBaseURL+"/")
	if !ok || ap.ID != "anthropic" {
		t.Fatalf("Match(anthropic, roles.DefaultAnthropicBaseURL) = %q, %v; want anthropic", ap.ID, ok)
	}
	if ap.DefaultModel != roles.DefaultAnthropicModel {
		t.Errorf("Anthropic DefaultModel = %q, roles.DefaultAnthropicModel = %q", ap.DefaultModel, roles.DefaultAnthropicModel)
	}
}
