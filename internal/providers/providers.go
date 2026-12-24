// Package providers — пресеты LLM-провайдеров и моделей для меню/пикера ARES (чистые данные и хелперы).
package providers

import "strings"

// ModelInfo — модель пресета с короткой пометкой для пикера.
type ModelInfo struct {
	ID   string
	Desc string // короткая пометка (например, "reasoning", "fast")
}

// Provider — пресет LLM-провайдера.
type Provider struct {
	ID           string // slug: deepseek, openai, anthropic, openrouter, ollama, lmstudio, custom
	Name         string // отображаемое имя
	API          string // ARES-провайдер: "openai" (OpenAI-совместимый) | "anthropic"
	BaseURL      string // базовый URL по умолчанию
	DefaultModel string
	Models       []ModelInfo
	NeedsKey     bool   // false для локальных/без ключа
	KeyHint      string // где получить ключ (URL), опционально
}

var presets = []Provider{
	{
		ID:           "deepseek",
		Name:         "DeepSeek",
		API:          "openai",
		BaseURL:      "https://api.deepseek.com",
		DefaultModel: "deepseek-flash",
		Models: []ModelInfo{
			{ID: "deepseek-flash"},
			{ID: "deepseek-chat"},
			{ID: "deepseek-reasoner"},
		},
		NeedsKey: true,
		KeyHint:  "https://platform.deepseek.com/api_keys",
	},
	{
		ID:           "openai",
		Name:         "OpenAI",
		API:          "openai",
		BaseURL:      "https://api.openai.com/v1",
		DefaultModel: "gpt-4o-mini",
		Models: []ModelInfo{
			{ID: "gpt-4o-mini", Desc: "fast"},
			{ID: "gpt-4o"},
			{ID: "gpt-4.1-mini"},
			{ID: "gpt-4.1"},
			{ID: "o4-mini", Desc: "reasoning"},
			{ID: "o3", Desc: "reasoning"},
		},
		NeedsKey: true,
		KeyHint:  "https://platform.openai.com/api-keys",
	},
	{
		ID:           "anthropic",
		Name:         "Anthropic",
		API:          "anthropic",
		BaseURL:      "https://api.anthropic.com",
		DefaultModel: "claude-sonnet-4-5",
		Models: []ModelInfo{
			{ID: "claude-sonnet-4-5"},
			{ID: "claude-haiku-4-5"},
			{ID: "claude-opus-4-1"},
		},
		NeedsKey: true,
		KeyHint:  "https://console.anthropic.com/settings/keys",
	},
	{
		ID:           "openrouter",
		Name:         "OpenRouter",
		API:          "openai",
		BaseURL:      "https://openrouter.ai/api/v1",
		DefaultModel: "openai/gpt-4o-mini",
		Models: []ModelInfo{
			{ID: "openai/gpt-4o-mini"},
			{ID: "anthropic/claude-sonnet-4.5"},
			{ID: "deepseek/deepseek-chat"},
			{ID: "google/gemini-2.5-flash"},
		},
		NeedsKey: true,
		KeyHint:  "https://openrouter.ai/keys",
	},
	{
		ID:           "ollama",
		Name:         "Ollama",
		API:          "openai",
		BaseURL:      "http://localhost:11434/v1",
		DefaultModel: "llama3.2",
		Models: []ModelInfo{
			{ID: "llama3.2"},
			{ID: "qwen2.5-coder"},
			{ID: "mistral"},
		},
		NeedsKey: false,
	},
	{
		ID:           "lmstudio",
		Name:         "LM Studio",
		API:          "openai",
		BaseURL:      "http://localhost:1234/v1",
		DefaultModel: "local-model",
		Models: []ModelInfo{
			{ID: "local-model"},
		},
		NeedsKey: false,
	},
	{
		ID:           "custom",
		Name:         "Custom (OpenAI-compatible)",
		API:          "openai",
		BaseURL:      "",
		DefaultModel: "",
		NeedsKey:     false,
	},
}

func cloneProvider(p Provider) Provider {
	p.Models = append([]ModelInfo(nil), p.Models...)
	return p
}

// Presets возвращает упорядоченный список пресетов:
// deepseek, openai, anthropic, openrouter, ollama, lmstudio, custom.
func Presets() []Provider {
	out := make([]Provider, len(presets))
	for i, p := range presets {
		out[i] = cloneProvider(p)
	}
	return out
}

// Find ищет пресет по ID без учёта регистра.
func Find(id string) (Provider, bool) {
	id = strings.TrimSpace(id)
	for _, p := range presets {
		if strings.EqualFold(p.ID, id) {
			return cloneProvider(p), true
		}
	}
	return Provider{}, false
}

func normalizeBaseURL(raw string) string {
	return strings.TrimRight(strings.ToLower(strings.TrimSpace(raw)), "/")
}

// Match ищет пресет по разрешённым API и базовому URL (без учёта регистра и концевых '/').
// Пустой/неизвестный URL и custom не матчатся.
func Match(api, baseURL string) (Provider, bool) {
	api = strings.ToLower(strings.TrimSpace(api))
	base := normalizeBaseURL(baseURL)
	if base == "" {
		return Provider{}, false
	}
	for _, p := range presets {
		if p.BaseURL == "" {
			continue // custom — свободный endpoint, не матчится
		}
		if strings.EqualFold(p.API, api) && normalizeBaseURL(p.BaseURL) == base {
			return cloneProvider(p), true
		}
	}
	return Provider{}, false
}

// ModelsFor возвращает модели пресета для текущей конфигурации; нет совпадения — пустой список.
func ModelsFor(api, baseURL string) []ModelInfo {
	p, ok := Match(api, baseURL)
	if !ok {
		return []ModelInfo{}
	}
	return append([]ModelInfo(nil), p.Models...)
}
