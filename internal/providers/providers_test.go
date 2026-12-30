package providers_test

import (
	"strings"
	"testing"

	"ares/internal/config"
	"ares/internal/providers"
	"ares/internal/roles"
)

func TestPresetsOrderedUniqueAndComplete(t *testing.T) {
	wantOrder := []string{
		"deepseek", "openai", "anthropic", "openrouter", "google", "groq", "mistral", "xai", "opencode-go", "ollama", "lmstudio",
		"cerebras", "together", "fireworks", "huggingface", "nvidia", "baseten", "deepinfra", "siliconflow", "siliconflow-cn",
		"alibaba", "alibaba-cn", "zai", "zai-coding-plan", "zhipuai", "moonshotai", "moonshotai-cn", "kimi-code",
		"minimax", "minimax-cn", "minimax-coding-plan", "stepfun", "chutes", "requesty", "vercel-gateway",
		"alibaba-token-plan", "alibaba-token-plan-cn", "custom",
	}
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

// TestPresetContextWindows: окна контекста моделей встроенных пресетов.
func TestPresetContextWindows(t *testing.T) {
	want := map[string]map[string]int{
		"deepseek":   {"deepseek-flash": 1048576, "deepseek-v4-pro": 1048576},
		"openai":     {"gpt-4o-mini": 128000, "gpt-4o": 128000, "gpt-4.1-mini": 1047576, "gpt-4.1": 1047576, "o4-mini": 200000, "o3": 200000},
		"anthropic":  {"claude-sonnet-4-5": 200000, "claude-haiku-4-5": 200000, "claude-opus-4-1": 200000},
		"openrouter": {"openai/gpt-4o-mini": 128000, "anthropic/claude-sonnet-4.5": 200000, "deepseek/deepseek-chat": 128000, "google/gemini-2.5-flash": 1048576},
		"google":     {"gemini-2.5-flash": 1048576, "gemini-2.5-pro": 1048576, "gemini-2.5-flash-lite": 1048576},
		"groq":       {"llama-3.3-70b-versatile": 131072, "llama-3.1-8b-instant": 131072, "deepseek-r1-distill-llama-70b": 131072},
		"opencode-go": {
			"kimi-k3": 1048576, "deepseek-v4.1-flash": 1000000, "deepseek-v4-pro": 1000000,
			"glm-5.3": 1000000, "grok-4.7": 500000, "gpt-6-luna": 1050000, "claude-haiku-5-5": 1000000,
			"qwen3.8-max": 1000000, "muse-ember-1.1": 1048576, "subq-savant-1.5": 4194304,
		},
	}
	for id, models := range want {
		p, ok := providers.Find(id)
		if !ok {
			t.Fatalf("Find(%q) = false", id)
		}
		got := map[string]int{}
		for _, m := range p.Models {
			got[m.ID] = m.Context
		}
		for mid, window := range models {
			if got[mid] != window {
				t.Errorf("%s/%s Context = %d, want %d", id, mid, got[mid], window)
			}
		}
	}
	// deepseek: алиасы deepseek-chat/deepseek-reasoner удалены, deepseek-flash обновлён дополнением.
	ds, _ := providers.Find("deepseek")
	if len(ds.Models) != 2 {
		t.Errorf("deepseek models = %v, want [deepseek-flash deepseek-v4-pro]", ds.Models)
	}
	for _, m := range ds.Models {
		if m.ID == "deepseek-chat" || m.ID == "deepseek-reasoner" {
			t.Errorf("deepseek содержит удалённый алиас %q", m.ID)
		}
	}
	for _, m := range ds.Models {
		if m.ID == "deepseek-flash" && (m.Context != 1048576 || m.MaxTokens != 393216) {
			t.Errorf("deepseek-flash = Context %d MaxTokens %d, want 1048576/393216", m.Context, m.MaxTokens)
		}
	}
	// opencode-go: полный список 34 chat-моделей из API, у всех заданы окно и лимит вывода.
	og, _ := providers.Find("opencode-go")
	if len(og.Models) != 34 {
		t.Errorf("opencode-go models = %d, want 34", len(og.Models))
	}
	for _, m := range og.Models {
		if m.Context <= 0 || m.MaxTokens <= 0 {
			t.Errorf("opencode-go/%s Context=%d MaxTokens=%d, want > 0", m.ID, m.Context, m.MaxTokens)
		}
	}
	for _, id := range []string{"ollama", "lmstudio"} {
		p, ok := providers.Find(id)
		if !ok {
			t.Fatalf("Find(%q) = false", id)
		}
		for _, m := range p.Models {
			if m.Context != 0 {
				t.Errorf("%s/%s Context = %d, want 0", id, m.ID, m.Context)
			}
		}
	}
	// Исходные модели mistral/xai сохраняют Context 0 (дополненные из каталога — со своими окнами).
	origZero := map[string][]string{
		"mistral": {"mistral-small-latest", "codestral-latest"},
		"xai":     {"grok-3", "grok-3-mini", "grok-4"},
	}
	for id, mids := range origZero {
		p, ok := providers.Find(id)
		if !ok {
			t.Fatalf("Find(%q) = false", id)
		}
		got := map[string]int{}
		for _, m := range p.Models {
			got[m.ID] = m.Context
		}
		for _, mid := range mids {
			if got[mid] != 0 {
				t.Errorf("%s/%s Context = %d, want 0", id, mid, got[mid])
			}
		}
	}
	if p, _ := providers.Find("custom"); len(p.Models) != 0 {
		t.Errorf("custom не должен иметь моделей: %+v", p.Models)
	}
}

// TestModelContextWindow: поиск окна контекста в справочнике (пресеты + models.json).
func TestModelContextWindow(t *testing.T) {
	list := providers.Presets()
	cases := []struct {
		api, base, model string
		want             int
		ok               bool
	}{
		{"openai", "https://api.deepseek.com", "deepseek-flash", 1048576, true},
		{"openai", "https://api.deepseek.com/", "DeepSeek-Flash", 1048576, true},
		{"openai", "https://api.deepseek.com", "deepseek-v4-pro", 1048576, true},
		{"openai", "https://api.deepseek.com", "deepseek-chat", 0, false},
		{"openai", "https://api.deepseek.com", "deepseek-reasoner", 0, false},
		{"openai", "https://opencode.ai/inference/go/openai/v1", "deepseek-v4.1-flash", 1000000, true},
		{"openai", "https://opencode.ai/inference/go/openai/v1", "kimi-k3", 1048576, true},
		{"openai", "https://api.openai.com/v1", "gpt-4o-mini", 128000, true},
		{"openai", "https://api.openai.com/v1", "gpt-4.1", 1047576, true},
		{"anthropic", "https://api.anthropic.com", "claude-sonnet-4-5", 200000, true},
		{"openai", "https://api.deepseek.com", "gpt-4o-mini", 0, false},
		{"openai", "https://api.openai.com/v1", "unknown-model", 0, false},
		{"openai", "https://api.openai.com/v1", "", 0, false},
		{"openai", "https://unknown.example/v1", "deepseek-flash", 0, false},
		{"openai", "", "deepseek-flash", 0, false},
	}
	for _, tc := range cases {
		w, ok := providers.ModelContextWindow(list, tc.api, tc.base, tc.model)
		if w != tc.want || ok != tc.ok {
			t.Errorf("ModelContextWindow(%q, %q, %q) = (%d,%v), want (%d,%v)", tc.api, tc.base, tc.model, w, ok, tc.want, tc.ok)
		}
	}
	// OpenRouter: id модели содержит префикс провайдера — совпадение и по последнему сегменту.
	for _, model := range []string{"anthropic/claude-sonnet-4.5", "claude-sonnet-4.5"} {
		if w, ok := providers.ModelContextWindow(list, "openai", "https://openrouter.ai/api/v1", model); !ok || w != 200000 {
			t.Errorf("openrouter %q = (%d,%v), want (200000,true)", model, w, ok)
		}
	}
	// custom и произвольный endpoint не матчатся.
	if w, ok := providers.ModelContextWindow(list, "openai", "https://custom.example/v1", "deepseek-flash"); ok || w != 0 {
		t.Errorf("custom endpoint = (%d,%v), want (0,false)", w, ok)
	}
	// Неоднозначность (разные окна у совпавших моделей) → (0, false).
	amb := []providers.Provider{{
		ID: "acme", API: "openai", BaseURL: "https://acme.example/v1",
		Models: []providers.ModelInfo{{ID: "m1", Context: 1000}, {ID: "m1", Context: 2000}},
	}}
	if w, ok := providers.ModelContextWindow(amb, "openai", "https://acme.example/v1", "m1"); ok || w != 0 {
		t.Errorf("неоднозначная модель = (%d,%v), want (0,false)", w, ok)
	}
}

// TestRef: идентификатор провайдера для строк «провайдер/модель».
func TestRef(t *testing.T) {
	list := providers.Presets()
	cases := []struct{ api, base, want string }{
		{"openai", "https://api.deepseek.com", "deepseek"},
		{"openai", "https://api.deepseek.com/", "deepseek"},
		{"openai", "https://api.openai.com/v1", "openai"},
		{"anthropic", "https://api.anthropic.com", "anthropic"},
		{"openai", "https://openrouter.ai/api/v1", "openrouter"},
		{"openai", "https://unknown.example/v1", "openai"},
		{"anthropic", "https://unknown.example/v1", "anthropic"},
		{"openai", "", "openai"},
	}
	for _, tc := range cases {
		if got := providers.Ref(list, tc.api, tc.base); got != tc.want {
			t.Errorf("Ref(%q, %q) = %q, want %q", tc.api, tc.base, got, tc.want)
		}
	}
}
