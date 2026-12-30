// Package providers — пресеты LLM-провайдеров и моделей для меню/пикера ARES (чистые данные и хелперы).
package providers

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// ModelInfo — модель пресета с короткой пометкой для пикера.
type ModelInfo struct {
	ID      string
	Desc    string // короткая пометка (например, "reasoning", "fast")
	Context int    // окно контекста модели в токенах; 0 — неизвестно
	// MaxTokens — максимальный лимит вывода модели (limit.output); 0 — неизвестно.
	MaxTokens int
	// NoReasoningEffort — true: не отправлять reasoning_effort для этой модели.
	NoReasoningEffort bool
	// ThinkingLevelMap — необязательный маппинг уровня (minimal|low|medium|high|xhigh|max)
	// в значение reasoning_effort; "" означает «не отправлять», отсутствие ключа — «как есть».
	ThinkingLevelMap map[string]string
	// Cost — стоимость модели в USD за 1 млн токенов (нули — не задано).
	Cost ModelCost
	// Hidden — модель скрыта из пикеров выбора модели (поле hidden в models.json).
	Hidden bool
}

// ModelHiddenForPicker сообщает, скрыта ли модель из пикеров выбора модели:
// hidden в models.json (m.Hidden) или UI-скрытие из settings (uiHidden: "providerID/modelID").
func ModelHiddenForPicker(p Provider, m ModelInfo, uiHidden map[string]bool) bool {
	return m.Hidden || uiHidden[p.ID+"/"+m.ID]
}

// ModelCost — стоимость модели в USD за 1 млн токенов.
type ModelCost struct {
	Input      float64
	Output     float64
	CacheRead  float64
	CacheWrite float64
}

// Provider — пресет LLM-провайдера.
type Provider struct {
	ID           string // slug: deepseek, openai, anthropic, openrouter, google, groq, mistral, xai, opencode-go, ollama, lmstudio, custom, ...
	Name         string // отображаемое имя
	API          string // ARES-провайдер: "openai" (OpenAI-совместимый) | "anthropic"
	BaseURL      string // базовый URL по умолчанию
	APIKey       string // явный apiKey из models.json (не показывать в UI); env-ключи резолвятся в рантайме по KeyEnv/KeyEnvs
	DefaultModel string
	Models       []ModelInfo
	NeedsKey     bool   // false для локальных/без ключа
	KeyHint      string // где получить ключ (URL), опционально
	KeyEnv       string // имя env-переменной с ключом (резолвится в рантайме, не в Load)
	// KeyEnvs — дополнительные имена env-переменных с ключом (KeyEnv идёт первым, см. KeyEnvList).
	KeyEnvs []string
	// Headers — дополнительные статические HTTP-заголовки (применяются клиентом).
	Headers map[string]string
	// DisableReasoningEffort — не слать reasoning_effort для провайдера по умолчанию.
	DisableReasoningEffort bool
	// MaxTokensField — "" (авто) | "max_tokens" | "max_completion_tokens".
	MaxTokensField string
	// BearerAuth — для API == "anthropic": слать ключ как Authorization: Bearer вместо x-api-key.
	BearerAuth bool
	// PromptCaching — явная настройка Anthropic cache_control: nil = авто (только api.anthropic.com),
	// true/false = принудительно.
	PromptCaching *bool
	// ReasoningContentEcho — эхо reasoning_content в assistant-сообщениях (DeepSeek thinking mode):
	// nil = авто (buildLLM: api.deepseek.com → true для non-anthropic), true/false = принудительно.
	ReasoningContentEcho *bool
}

// KeyEnvList возвращает имена env-переменных с ключом: сначала KeyEnv, затем KeyEnvs,
// без пустых значений и дубликатов (порядок сохраняется).
func (p Provider) KeyEnvList() []string {
	var out []string
	seen := map[string]bool{}
	add := func(raw string) {
		name := strings.TrimSpace(raw)
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		out = append(out, name)
	}
	add(p.KeyEnv)
	for _, name := range p.KeyEnvs {
		add(name)
	}
	return out
}

var presets = []Provider{
	{
		ID:           "deepseek",
		Name:         "DeepSeek",
		API:          "openai",
		BaseURL:      "https://api.deepseek.com",
		DefaultModel: "deepseek-flash",
		Models: []ModelInfo{
			{ID: "deepseek-flash", Context: 1048576, MaxTokens: 393216},
		},
		NeedsKey: true,
		KeyHint:  "https://platform.deepseek.com/api_keys",
		KeyEnv:   "DEEPSEEK_API_KEY",
	},
	{
		ID:           "openai",
		Name:         "OpenAI",
		API:          "openai",
		BaseURL:      "https://api.openai.com/v1",
		DefaultModel: "gpt-4o-mini",
		Models: []ModelInfo{
			{ID: "gpt-4o-mini", Desc: "fast", Context: 128000},
			{ID: "gpt-4o", Context: 128000},
			{ID: "gpt-4.1-mini", Context: 1047576},
			{ID: "gpt-4.1", Context: 1047576},
			{ID: "o4-mini", Desc: "reasoning", Context: 200000},
			{ID: "o3", Desc: "reasoning", Context: 200000},
		},
		NeedsKey: true,
		KeyHint:  "https://platform.openai.com/api-keys",
		KeyEnv:   "OPENAI_API_KEY",
	},
	{
		ID:           "anthropic",
		Name:         "Anthropic",
		API:          "anthropic",
		BaseURL:      "https://api.anthropic.com",
		DefaultModel: "claude-sonnet-4-5",
		Models: []ModelInfo{
			{ID: "claude-sonnet-4-5", Context: 200000},
			{ID: "claude-haiku-4-5", Context: 200000},
			{ID: "claude-opus-4-1", Context: 200000},
		},
		NeedsKey: true,
		KeyHint:  "https://console.anthropic.com/settings/keys",
		KeyEnv:   "ANTHROPIC_API_KEY",
	},
	{
		ID:           "openrouter",
		Name:         "OpenRouter",
		API:          "openai",
		BaseURL:      "https://openrouter.ai/api/v1",
		DefaultModel: "openai/gpt-4o-mini",
		Models: []ModelInfo{
			{ID: "openai/gpt-4o-mini", Context: 128000},
			{ID: "anthropic/claude-sonnet-4.5", Context: 200000},
			{ID: "deepseek/deepseek-chat", Context: 128000},
			{ID: "google/gemini-2.5-flash", Context: 1048576},
		},
		NeedsKey: true,
		KeyHint:  "https://openrouter.ai/keys",
		KeyEnv:   "OPENROUTER_API_KEY",
	},
	{
		ID:           "google",
		Name:         "Google (Gemini)",
		API:          "openai",
		BaseURL:      "https://generativelanguage.googleapis.com/v1beta/openai",
		DefaultModel: "gemini-2.5-flash",
		Models: []ModelInfo{
			{ID: "gemini-2.5-flash", Context: 1048576},
			{ID: "gemini-2.5-pro", Desc: "smart", Context: 1048576},
			{ID: "gemini-2.5-flash-lite", Desc: "fast", Context: 1048576},
		},
		NeedsKey: true,
		KeyHint:  "https://aistudio.google.com/apikey",
		KeyEnv:   "GEMINI_API_KEY",
		KeyEnvs:  []string{"GOOGLE_API_KEY"},
	},
	{
		ID:           "groq",
		Name:         "Groq",
		API:          "openai",
		BaseURL:      "https://api.groq.com/openai/v1",
		DefaultModel: "llama-3.3-70b-versatile",
		Models: []ModelInfo{
			{ID: "llama-3.3-70b-versatile", Context: 131072},
			{ID: "llama-3.1-8b-instant", Desc: "fast", Context: 131072},
			{ID: "deepseek-r1-distill-llama-70b", Desc: "reasoning", Context: 131072},
		},
		NeedsKey: true,
		KeyHint:  "https://console.groq.com/keys",
		KeyEnv:   "GROQ_API_KEY",
	},
	{
		ID:           "mistral",
		Name:         "Mistral",
		API:          "openai",
		BaseURL:      "https://api.mistral.ai/v1",
		DefaultModel: "mistral-large-latest",
		Models: []ModelInfo{
			{ID: "mistral-large-latest"},
			{ID: "mistral-small-latest", Desc: "fast"},
			{ID: "codestral-latest", Desc: "code"},
		},
		NeedsKey: true,
		KeyHint:  "https://console.mistral.ai/api-keys",
		KeyEnv:   "MISTRAL_API_KEY",
	},
	{
		ID:           "xai",
		Name:         "xAI (Grok)",
		API:          "openai",
		BaseURL:      "https://api.x.ai/v1",
		DefaultModel: "grok-3",
		Models: []ModelInfo{
			{ID: "grok-3"},
			{ID: "grok-3-mini", Desc: "fast"},
			{ID: "grok-4"},
		},
		NeedsKey: true,
		KeyHint:  "https://console.x.ai",
		KeyEnv:   "XAI_API_KEY",
	},
	{
		ID:           "opencode-go",
		Name:         "OpenCode Go",
		API:          "openai",
		BaseURL:      "https://opencode.ai/inference/go/openai/v1",
		DefaultModel: "kimi-k3",
		// 34 chat-модели из GET https://opencode.ai/inference/go/openai/v1/models
		// (limit.context → Context, limit.output → MaxTokens, cost.text → Cost).
		Models: []ModelInfo{
			{ID: "kimi-k3", Desc: "Kimi K3", Context: 1048576, MaxTokens: 1048576, Cost: ModelCost{Input: 3, Output: 15, CacheRead: 0.3}},
			{ID: "deepseek-v4.1-flash", Desc: "DeepSeek V4.1 Flash 1214", Context: 1000000, MaxTokens: 384000, Cost: ModelCost{Input: 0.15, Output: 0.6, CacheRead: 0.003}},
			{ID: "deepseek-v4-pro", Desc: "DeepSeek V4 Pro", Context: 1000000, MaxTokens: 384000, Cost: ModelCost{Input: 0.66, Output: 1.98, CacheRead: 0.022}},
			{ID: "deepseek-v4.1-flash-fast", Desc: "DeepSeek V4.1 Flash 1214 Fast", Context: 1000000, MaxTokens: 384000, Cost: ModelCost{Input: 0.3, Output: 1.2, CacheRead: 0.006}},
			{ID: "glm-5.4", Desc: "GLM-5.4", Context: 1000000, MaxTokens: 131072, Cost: ModelCost{Input: 1.4, Output: 4.4, CacheRead: 0.26}},
			{ID: "glm-5.3", Desc: "GLM-5.3", Context: 1000000, MaxTokens: 131072, Cost: ModelCost{Input: 1.4, Output: 4.4, CacheRead: 0.26}},
			{ID: "glm-5.3-flash", Desc: "GLM-5.3-Flash", Context: 1000000, MaxTokens: 131072, Cost: ModelCost{Input: 0.15, Output: 0.5, CacheRead: 0.03}},
			{ID: "glm-5.3-fast", Desc: "GLM-5.3 Fast", Context: 1000000, MaxTokens: 131072, Cost: ModelCost{Input: 2.8, Output: 8.8, CacheRead: 0.52}},
			{ID: "gpt-6-luna", Desc: "GPT-6 Luna", Context: 1050000, MaxTokens: 128000, Cost: ModelCost{Input: 0.1, Output: 0.5, CacheRead: 0.01}},
			{ID: "gpt-5.6-luna", Desc: "GPT-5.6 Luna", Context: 1050000, MaxTokens: 128000, Cost: ModelCost{Input: 0.2, Output: 1.2, CacheRead: 0.02}},
			{ID: "claude-haiku-5-5", Desc: "Claude Haiku 5.5", Context: 1000000, MaxTokens: 128000, Cost: ModelCost{Input: 0.1, Output: 0.5, CacheRead: 0.01}},
			{ID: "grok-4.7", Desc: "Grok 4.7", Context: 500000, MaxTokens: 500000, Cost: ModelCost{Input: 2, Output: 6, CacheRead: 0.5}},
			{ID: "mimo-v2.6-flash", Desc: "MiMo-V2.6-Flash", Context: 1048576, MaxTokens: 131072, Cost: ModelCost{Input: 0.14, Output: 0.28, CacheRead: 0.0028}},
			{ID: "mimo-v2.6-pro", Desc: "MiMo-V2.6-Pro", Context: 1048576, MaxTokens: 131072, Cost: ModelCost{Input: 0.435, Output: 0.87, CacheRead: 0.003625}},
			{ID: "minimax-m4", Desc: "MiniMax M4", Context: 1000000, MaxTokens: 262144, Cost: ModelCost{Input: 0.8, Output: 3.1, CacheRead: 0.05}},
			{ID: "minimax-m3.1-flash", Desc: "MiniMax M3.1 Flash", Context: 1000000, MaxTokens: 524288, Cost: ModelCost{Input: 0.15, Output: 0.6, CacheRead: 0.015}},
			{ID: "minimax-m3", Desc: "MiniMax-M3", Context: 1000000, MaxTokens: 131072, Cost: ModelCost{Input: 0.3, Output: 1.2, CacheRead: 0.06}},
			{ID: "qwen4-max", Desc: "Qwen4 Max", Context: 1000000, MaxTokens: 262144, Cost: ModelCost{Input: 1.5, Output: 4.5, CacheRead: 0.075}},
			{ID: "qwen3.8-max", Desc: "Qwen3.8 Max", Context: 1000000, MaxTokens: 131072, Cost: ModelCost{Input: 2, Output: 6, CacheRead: 0.25}},
			{ID: "qwen3.8-flash", Desc: "Qwen3.8 Flash", Context: 1000000, MaxTokens: 131072, Cost: ModelCost{Input: 0.15, Output: 0.47, CacheRead: 0.016}},
			{ID: "qwen3.7-plus", Desc: "Qwen3.7 Plus", Context: 1000000, MaxTokens: 65536, Cost: ModelCost{Input: 0.4, Output: 1.6, CacheRead: 0.04}},
			{ID: "kimi-k3.1-pro", Desc: "Kimi K3.1 Pro", Context: 1048576, MaxTokens: 1048576, Cost: ModelCost{Input: 2, Output: 10, CacheRead: 0.2}},
			{ID: "kimi-k3.1-pro-fast", Desc: "Kimi K3.1 Pro Fast", Context: 1048576, MaxTokens: 1048576, Cost: ModelCost{Input: 4, Output: 20, CacheRead: 0.4}},
			{ID: "kimi-k3.2-flash", Desc: "Kimi K3.2 Flash", Context: 1048576, MaxTokens: 1048576, Cost: ModelCost{Input: 0.3, Output: 1.2, CacheRead: 0.006}},
			{ID: "gemini-4-argon", Desc: "Gemini 4 Argon", Context: 1048576, MaxTokens: 65536, Cost: ModelCost{Input: 4, Output: 20, CacheRead: 0.2}},
			{ID: "hy4", Desc: "Hy4", Context: 1048576, MaxTokens: 65536, Cost: ModelCost{Input: 0.834, Output: 2.501, CacheRead: 0.042}},
			{ID: "hy4-flash", Desc: "Hy4.1 flash", Context: 1048576, MaxTokens: 65536, Cost: ModelCost{Input: 0.07, Output: 0.281, CacheRead: 0.003}},
			{ID: "longcat-2.5", Desc: "LongCat-2.5", Context: 1000000, MaxTokens: 262144, Cost: ModelCost{Input: 0.3, Output: 1.2, CacheRead: 0.006}},
			{ID: "step-5", Desc: "Step 5", Context: 1000000, MaxTokens: 65536, Cost: ModelCost{Input: 1, Output: 2.7, CacheRead: 0.1}},
			{ID: "muse-ember-1.1", Desc: "Muse Ember 1.1", Context: 1048576, MaxTokens: 270000, Cost: ModelCost{Input: 0.07, Output: 0.35, CacheRead: 0.002}},
			{ID: "subq-savant-1.5", Desc: "SubQ Savant 1.5", Context: 4194304, MaxTokens: 4194304, Cost: ModelCost{Input: 0.1, Output: 0.5, CacheRead: 0.01}},
			{ID: "subq-savant-1.4", Desc: "SubQ Savant 1.4", Context: 4194304, MaxTokens: 4194304, Cost: ModelCost{Input: 0.1, Output: 0.5, CacheRead: 0.01}},
			{ID: "iceman-contributor-free", Desc: "Iceman Contributor Free", Context: 1048576, MaxTokens: 131072},
			{ID: "beam-contributor", Desc: "Beam Contributor", Context: 1048576, MaxTokens: 131072},
		},
		NeedsKey: true,
		KeyHint:  "https://opencode.ai/console",
		KeyEnv:   "OPENCODE_API_KEY",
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

func cloneBoolPtr(p *bool) *bool {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneStringMap(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func cloneProvider(p Provider) Provider {
	if p.Models != nil {
		models := make([]ModelInfo, len(p.Models))
		for i, m := range p.Models {
			m.ThinkingLevelMap = cloneStringMap(m.ThinkingLevelMap)
			models[i] = m
		}
		p.Models = models
	}
	if p.KeyEnvs != nil {
		p.KeyEnvs = append([]string(nil), p.KeyEnvs...)
	}
	p.Headers = cloneStringMap(p.Headers)
	p.PromptCaching = cloneBoolPtr(p.PromptCaching)
	p.ReasoningContentEcho = cloneBoolPtr(p.ReasoningContentEcho)
	return p
}

// Presets возвращает упорядоченный список пресетов: базовые (deepseek, openai, anthropic,
// openrouter, google, groq, mistral, xai, opencode-go, ollama, lmstudio), затем встроенные
// дополнительные пресеты из presets_extra.json, последним — custom.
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
	return MatchIn(presets, api, baseURL)
}

// MatchIn — как Match, но по переданному списку провайдеров (например, из Load).
func MatchIn(list []Provider, api, baseURL string) (Provider, bool) {
	api = strings.ToLower(strings.TrimSpace(api))
	base := normalizeBaseURL(baseURL)
	if base == "" {
		return Provider{}, false
	}
	for _, p := range list {
		if p.ID == "custom" || p.BaseURL == "" {
			continue // custom — свободный endpoint, не матчится
		}
		if strings.EqualFold(p.API, api) && normalizeBaseURL(p.BaseURL) == base {
			return cloneProvider(p), true
		}
	}
	return Provider{}, false
}

// Ref — идентификатор провайдера для строк «провайдер/модель»: id совпавшего пресета
// (deepseek, openai, …) по (api, baseURL), иначе сам api как есть.
func Ref(list []Provider, api, baseURL string) string {
	if p, ok := MatchIn(list, api, baseURL); ok {
		return p.ID
	}
	return api
}

// ModelContextWindow ищет окно контекста модели в списке провайдеров
// (встроенные пресеты + models.json): провайдер — через MatchIn(api, baseURL),
// модель — по id: точное совпадение → без учёта регистра → по последнему
// сегменту после "/" (в обе стороны). Неизвестно/не найдено → (0, false).
func ModelContextWindow(list []Provider, api, baseURL, model string) (int, bool) {
	p, ok := MatchIn(list, api, baseURL)
	if !ok {
		return 0, false
	}
	return modelContextWindowIn(p.Models, model)
}

// lastPathSegment — часть строки после последнего '/'.
func lastPathSegment(s string) string {
	if i := strings.LastIndex(s, "/"); i >= 0 {
		return s[i+1:]
	}
	return s
}

// modelContextWindowIn ищет окно контекста модели в списке моделей провайдера:
// уровни — точное id, без учёта регистра, по последнему сегменту после "/" (в обе стороны);
// модели с неизвестным окном (Context <= 0) пропускаются. Разные окна у нескольких
// совпавших моделей → (0, false).
func modelContextWindowIn(models []ModelInfo, model string) (int, bool) {
	model = strings.TrimSpace(model)
	if model == "" || len(models) == 0 {
		return 0, false
	}
	lastModel := lastPathSegment(model)
	tiers := []func(id string) bool{
		func(id string) bool { return id == model },
		func(id string) bool { return strings.EqualFold(id, model) },
		func(id string) bool {
			if id == "" {
				return false
			}
			return strings.EqualFold(lastPathSegment(id), model) || strings.EqualFold(id, lastModel)
		},
	}
	for _, match := range tiers {
		window := 0
		ambiguous := false
		for _, m := range models {
			if m.Context <= 0 || !match(m.ID) {
				continue
			}
			if window == 0 {
				window = m.Context
			} else if window != m.Context {
				ambiguous = true
			}
		}
		if ambiguous {
			return 0, false
		}
		if window > 0 {
			return window, true
		}
	}
	return 0, false
}

// matchWild сопоставляет строку с шаблоном без учёта регистра ('*' — любая последовательность рун,
// включая '/', '?' — одна руна). Строки уже приведены к нижнему регистру.
// ValidProviderID сообщает, что id провайдера допустим в models.json/provider_keys
// (slug ^[a-z0-9][a-z0-9_-]{0,63}$).
func ValidProviderID(id string) bool {
	return validProviderID.MatchString(id)
}

func matchWild(pattern, s string) bool {
	p, t := []rune(pattern), []rune(s)
	pi, si := 0, 0
	star, mark := -1, 0
	for si < len(t) {
		switch {
		case pi < len(p) && (p[pi] == '?' || p[pi] == t[si]):
			pi++
			si++
		case pi < len(p) && p[pi] == '*':
			star, mark = pi, si
			pi++
		case star >= 0:
			pi = star + 1
			mark++
			si = mark
		default:
			return false
		}
	}
	for pi < len(p) && p[pi] == '*' {
		pi++
	}
	return pi == len(p)
}

// InScope сообщает, подходит ли providerID/modelID хотя бы под один шаблон ограничения моделей.
// Пустой список шаблонов → true. Сравнение без учёта регистра; '*' — любая последовательность рун
// (включая '/'), '?' — одна руна. Шаблон с '/' сверяется с "<providerID>/<modelID>", без '/' —
// только с modelID.
func InScope(patterns []string, providerID, modelID string) bool {
	model := strings.ToLower(modelID)
	effective := 0
	for _, raw := range patterns {
		pat := strings.ToLower(strings.TrimSpace(raw))
		if pat == "" {
			continue
		}
		effective++
		target := model
		if strings.Contains(pat, "/") {
			target = strings.ToLower(providerID) + "/" + model
		}
		if matchWild(pat, target) {
			return true
		}
	}
	return effective == 0
}

// FilterModels фильтрует models по InScope(patterns, providerID, model.ID), сохраняя порядок;
// возвращает новый срез (nil, если ничего не подошло).
func FilterModels(patterns []string, providerID string, models []ModelInfo) []ModelInfo {
	var out []ModelInfo
	for _, m := range models {
		if InScope(patterns, providerID, m.ID) {
			out = append(out, m)
		}
	}
	return out
}

// SortModelsByID возвращает копию среза моделей, отсортированную по алфавиту без
// учёта регистра по ID (при равенстве без учёта регистра — по ID как есть).
// Исходный порядок (каталог пресета / models.json) не меняется.
func SortModelsByID(models []ModelInfo) []ModelInfo {
	out := make([]ModelInfo, len(models))
	copy(out, models)
	sort.SliceStable(out, func(i, j int) bool {
		li, lj := strings.ToLower(out[i].ID), strings.ToLower(out[j].ID)
		if li != lj {
			return li < lj
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// ModelsFor возвращает модели пресета для текущей конфигурации; нет совпадения — пустой список.
func ModelsFor(api, baseURL string) []ModelInfo {
	return ModelsForIn(presets, api, baseURL)
}

// ModelsForIn — как ModelsFor, но по переданному списку провайдеров.
func ModelsForIn(list []Provider, api, baseURL string) []ModelInfo {
	p, ok := MatchIn(list, api, baseURL)
	if !ok {
		return []ModelInfo{}
	}
	return append([]ModelInfo(nil), p.Models...)
}

var validProviderID = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
var envVarName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

type modelsFile struct {
	Providers map[string]providerFile `json:"providers"`
}

type providerFile struct {
	Name                   string            `json:"name"`
	API                    string            `json:"api"`
	BaseURL                string            `json:"baseUrl"`
	APIKey                 string            `json:"apiKey"`
	KeyEnv                 string            `json:"keyEnv"`
	KeyEnvs                []string          `json:"keyEnvs"`
	NeedsKey               *bool             `json:"needsKey"`
	KeyHint                string            `json:"keyHint"`
	DefaultModel           string            `json:"defaultModel"`
	Headers                map[string]string `json:"headers"`
	DisableReasoningEffort *bool             `json:"disableReasoningEffort"`
	MaxTokensField         *string           `json:"maxTokensField"`
	BearerAuth             *bool             `json:"bearerAuth"`
	PromptCaching          *bool             `json:"promptCaching"`
	ReasoningContentEcho   *bool             `json:"reasoningContentEcho"`
	Models                 []modelFile       `json:"models"`
}

type modelFile struct {
	ID   string `json:"id"`
	Desc string `json:"desc"`
	// Окно контекста модели — первый непустой из ключей (см. modelFileContext).
	Context          json.RawMessage `json:"context"`
	ContextWindow    json.RawMessage `json:"contextWindow"`
	ContextWindowAlt json.RawMessage `json:"context_window"`
	ContextLength    json.RawMessage `json:"contextLength"`
	ContextLengthAlt json.RawMessage `json:"context_length"`
	MaxTokens        int             `json:"maxTokens"`
	// Reasoning: false — не слать reasoning_effort для модели (синоним NoReasoningEffort).
	Reasoning         *bool             `json:"reasoning"`
	NoReasoningEffort bool              `json:"noReasoningEffort"`
	ThinkingLevelMap  map[string]string `json:"thinkingLevelMap"`
	Cost              *modelCostFile    `json:"cost"`
	Hidden            bool              `json:"hidden"`
}

// modelCostFile — цены модели в models.json (USD за 1 млн токенов); cacheRead/cacheWrite
// принимаются и в camelCase, и в snake_case (primary — camelCase).
type modelCostFile struct {
	Input         float64  `json:"input"`
	Output        float64  `json:"output"`
	CacheRead     *float64 `json:"cacheRead"`
	CacheReadAlt  *float64 `json:"cache_read"`
	CacheWrite    *float64 `json:"cacheWrite"`
	CacheWriteAlt *float64 `json:"cache_write"`
}

// Допустимые значения MaxTokensField и стандартные уровни reasoning effort для thinkingLevelMap.
const (
	MaxTokensFieldAuto          = ""
	MaxTokensFieldMaxTokens     = "max_tokens"
	MaxTokensFieldMaxCompletion = "max_completion_tokens"
)

var thinkingLevelKeys = map[string]bool{
	"minimal": true, "low": true, "medium": true, "high": true, "xhigh": true, "max": true,
}

func hasControlChars(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

// modelInfoFromFile конвертирует и валидирует одну модель из models.json / presets_extra.json.
// Пустой id → нулевой ModelInfo (модель пропускается вызывающим).
func modelInfoFromFile(m modelFile) (ModelInfo, error) {
	mid := strings.TrimSpace(m.ID)
	if mid == "" {
		return ModelInfo{}, nil
	}
	contextWindow, err := modelFileContext(m)
	if err != nil {
		return ModelInfo{}, errInvalidModelContext
	}
	if m.MaxTokens < 0 || m.MaxTokens > modelContextMax {
		return ModelInfo{}, errors.New("invalid maxTokens")
	}
	var cost ModelCost
	if c := m.Cost; c != nil {
		if c.Input < 0 || c.Output < 0 ||
			(c.CacheRead != nil && *c.CacheRead < 0) || (c.CacheReadAlt != nil && *c.CacheReadAlt < 0) ||
			(c.CacheWrite != nil && *c.CacheWrite < 0) || (c.CacheWriteAlt != nil && *c.CacheWriteAlt < 0) {
			return ModelInfo{}, errors.New("invalid cost")
		}
		cost = ModelCost{Input: c.Input, Output: c.Output}
		if c.CacheRead != nil {
			cost.CacheRead = *c.CacheRead
		} else if c.CacheReadAlt != nil {
			cost.CacheRead = *c.CacheReadAlt
		}
		if c.CacheWrite != nil {
			cost.CacheWrite = *c.CacheWrite
		} else if c.CacheWriteAlt != nil {
			cost.CacheWrite = *c.CacheWriteAlt
		}
	}
	var levelMap map[string]string
	if m.ThinkingLevelMap != nil {
		levelMap = make(map[string]string, len(m.ThinkingLevelMap))
		for k, v := range m.ThinkingLevelMap {
			if !thinkingLevelKeys[k] {
				return ModelInfo{}, fmt.Errorf("invalid thinkingLevelMap key %q", k)
			}
			if hasControlChars(v) {
				return ModelInfo{}, fmt.Errorf("invalid thinkingLevelMap value for %q", k)
			}
			levelMap[k] = v
		}
		if len(levelMap) == 0 {
			levelMap = nil
		}
	}
	return ModelInfo{
		ID:                mid,
		Desc:              strings.TrimSpace(m.Desc),
		Context:           contextWindow,
		MaxTokens:         m.MaxTokens,
		NoReasoningEffort: m.NoReasoningEffort || (m.Reasoning != nil && !*m.Reasoning),
		ThinkingLevelMap:  levelMap,
		Cost:              cost,
		Hidden:            m.Hidden,
	}, nil
}

// modelsFromFile конвертирует список моделей провайдера (общий код Load и presets_extra).
func modelsFromFile(id string, raw []modelFile) ([]ModelInfo, error) {
	models := make([]ModelInfo, 0, len(raw))
	for _, m := range raw {
		mi, err := modelInfoFromFile(m)
		if err != nil {
			return nil, fmt.Errorf("providers: provider %q model %q: %w", id, strings.TrimSpace(m.ID), err)
		}
		if mi.ID == "" {
			continue
		}
		models = append(models, mi)
	}
	return models, nil
}

func normalizeMaxTokensField(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	switch v {
	case MaxTokensFieldAuto, MaxTokensFieldMaxTokens, MaxTokensFieldMaxCompletion:
		return v, nil
	}
	return "", fmt.Errorf("invalid maxTokensField %q (want max_tokens or max_completion_tokens)", raw)
}

func normalizeKeyEnvs(id string, raw []string) ([]string, error) {
	if raw == nil {
		return nil, nil
	}
	out := make([]string, 0, len(raw))
	seen := map[string]bool{}
	for _, entry := range raw {
		name := strings.TrimSpace(entry)
		if name == "" {
			continue
		}
		if !envVarName.MatchString(name) {
			return nil, fmt.Errorf("providers: provider %q: invalid keyEnvs entry %q", id, name)
		}
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// normalizeHeaders валидирует статические заголовки провайдера (защита от CRLF-инъекции)
// и раскрывает ${ENV}/$ENV в значениях; nil → nil.
func normalizeHeaders(id string, raw map[string]string) (map[string]string, error) {
	if raw == nil {
		return nil, nil
	}
	out := make(map[string]string, len(raw))
	for name, value := range raw {
		if name == "" || strings.ContainsAny(name, " \t\r\n:") {
			return nil, fmt.Errorf("providers: provider %q: invalid header name %q", id, name)
		}
		if strings.ContainsAny(value, "\r\n") {
			return nil, fmt.Errorf("providers: provider %q: invalid header value for %q", id, name)
		}
		out[name] = interpolateAPIKey(value)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// providerExtrasFromFile валидирует keyEnv/keyEnvs/headers/maxTokensField из providerFile.
func providerExtrasFromFile(id string, ov providerFile) (keyEnv string, keyEnvs []string, headers map[string]string, maxTokensField string, err error) {
	keyEnv = strings.TrimSpace(ov.KeyEnv)
	if keyEnv != "" && !envVarName.MatchString(keyEnv) {
		return "", nil, nil, "", fmt.Errorf("providers: provider %q: invalid keyEnv %q", id, ov.KeyEnv)
	}
	if keyEnvs, err = normalizeKeyEnvs(id, ov.KeyEnvs); err != nil {
		return "", nil, nil, "", err
	}
	if headers, err = normalizeHeaders(id, ov.Headers); err != nil {
		return "", nil, nil, "", err
	}
	if ov.MaxTokensField != nil {
		if maxTokensField, err = normalizeMaxTokensField(*ov.MaxTokensField); err != nil {
			return "", nil, nil, "", fmt.Errorf("providers: provider %q: %w", id, err)
		}
	}
	return keyEnv, keyEnvs, headers, maxTokensField, nil
}

// providerFromFile собирает нового провайдера из providerFile (общий код Load и presets_extra).
func providerFromFile(id string, ov providerFile) (Provider, error) {
	api := strings.ToLower(strings.TrimSpace(ov.API))
	if api != "openai" && api != "anthropic" {
		if api != "" {
			return Provider{}, fmt.Errorf("providers: provider %q: invalid api %q (want openai or anthropic)", id, ov.API)
		}
		api = "openai"
	}
	base := strings.TrimSpace(ov.BaseURL)
	if base == "" {
		return Provider{}, fmt.Errorf("providers: provider %q: baseUrl is required", id)
	}
	name := strings.TrimSpace(ov.Name)
	if name == "" {
		name = id
	}
	models, err := modelsFromFile(id, ov.Models)
	if err != nil {
		return Provider{}, err
	}
	keyEnv, keyEnvs, headers, maxTokensField, err := providerExtrasFromFile(id, ov)
	if err != nil {
		return Provider{}, err
	}
	needsKey := true
	if ov.NeedsKey != nil {
		needsKey = *ov.NeedsKey
	}
	return Provider{
		ID:                     id,
		Name:                   name,
		API:                    api,
		BaseURL:                base,
		APIKey:                 interpolateAPIKey(ov.APIKey),
		DefaultModel:           strings.TrimSpace(ov.DefaultModel),
		Models:                 models,
		NeedsKey:               needsKey,
		KeyHint:                strings.TrimSpace(ov.KeyHint),
		KeyEnv:                 keyEnv,
		KeyEnvs:                keyEnvs,
		Headers:                headers,
		DisableReasoningEffort: ov.DisableReasoningEffort != nil && *ov.DisableReasoningEffort,
		MaxTokensField:         maxTokensField,
		BearerAuth:             ov.BearerAuth != nil && *ov.BearerAuth,
		PromptCaching:          cloneBoolPtr(ov.PromptCaching),
		ReasoningContentEcho:   cloneBoolPtr(ov.ReasoningContentEcho),
	}, nil
}

// modelContextMax — верхняя граница окна контекста в models.json (защита от абсурда).
const modelContextMax = 1 << 40

var errInvalidModelContext = errors.New("invalid context")

// modelFileContext разбирает окно контекста модели из models.json: берётся первый непустой
// ключ из context/contextWindow/context_window/contextLength/context_length (JSON-число или
// числовая строка). Нет/пусто → 0; отрицательное, нечисловое или больше 1<<40 → ошибка.
func modelFileContext(m modelFile) (int, error) {
	for _, raw := range []json.RawMessage{m.Context, m.ContextWindow, m.ContextWindowAlt, m.ContextLength, m.ContextLengthAlt} {
		n, ok, err := parseModelContextValue(raw)
		if err != nil {
			return 0, err
		}
		if ok {
			return n, nil
		}
	}
	return 0, nil
}

// parseModelContextValue разбирает одно значение окна контекста: пусто/null/"" → (0, false),
// целое >= 0 → (n, true), отрицательное/нечисловое/слишком большое → ошибка.
func parseModelContextValue(raw json.RawMessage) (int, bool, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return 0, false, nil
	}
	if strings.HasPrefix(trimmed, `"`) {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return 0, false, errInvalidModelContext
		}
		trimmed = strings.TrimSpace(s)
		if trimmed == "" {
			return 0, false, nil
		}
	}
	n, err := strconv.ParseInt(trimmed, 10, 64)
	if err != nil || n < 0 || n > modelContextMax {
		return 0, false, errInvalidModelContext
	}
	return int(n), true, nil
}

func isEnvNameStart(c byte) bool {
	return c == '_' || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}

func isEnvNameChar(c byte) bool {
	return isEnvNameStart(c) || (c >= '0' && c <= '9')
}

// interpolateAPIKey: $$ → '$', ${NAME}/$NAME → os.Getenv(NAME) (нет переменной → ""),
// остальные '$' остаются как есть.
func interpolateAPIKey(raw string) string {
	if !strings.Contains(raw, "$") {
		return raw
	}
	var b strings.Builder
	for i := 0; i < len(raw); {
		if raw[i] != '$' {
			b.WriteByte(raw[i])
			i++
			continue
		}
		if i+1 < len(raw) && raw[i+1] == '$' {
			b.WriteByte('$')
			i += 2
			continue
		}
		if i+1 < len(raw) && raw[i+1] == '{' {
			if end := strings.IndexByte(raw[i+2:], '}'); end >= 0 {
				name := raw[i+2 : i+2+end]
				if envVarName.MatchString(name) {
					b.WriteString(os.Getenv(name))
					i += 2 + end + 1
					continue
				}
			}
		}
		if i+1 < len(raw) && isEnvNameStart(raw[i+1]) {
			j := i + 2
			for j < len(raw) && isEnvNameChar(raw[j]) {
				j++
			}
			b.WriteString(os.Getenv(raw[i+1 : j]))
			i = j
			continue
		}
		b.WriteByte('$')
		i++
	}
	return b.String()
}

// Load читает опциональный <settingsDir>/models.json и накладывает его поверх Presets():
// тот же id провайдера переопределяет поля встроенного; новые id добавляются перед "custom"
// (отсортированы по id); "custom" остаётся последним. Нет файла → копия Presets(), nil.
// env-ключи по KeyEnv здесь не подставляются: это делает рантайм.
func Load(settingsDir string) ([]Provider, error) {
	list := Presets()
	if strings.TrimSpace(settingsDir) == "" {
		return list, nil
	}
	data, err := os.ReadFile(filepath.Join(settingsDir, "models.json"))
	if errors.Is(err, os.ErrNotExist) {
		return list, nil
	}
	if err != nil {
		return nil, fmt.Errorf("providers: read models.json: %w", err)
	}
	return applyModelsData(list, data)
}

// applyModelsData применяет содержимое models.json к копии списка пресетов (валидация
// всех провайдеров/моделей та же, что у Load). Используется Load и BuildMergedModelsJSON.
func applyModelsData(list []Provider, data []byte) ([]Provider, error) {
	var file modelsFile
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("providers: invalid models.json: %w", err)
	}
	ids := make([]string, 0, len(file.Providers))
	for id := range file.Providers {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var added []Provider
	for _, id := range ids {
		if !validProviderID.MatchString(id) {
			return nil, fmt.Errorf("providers: invalid provider id %q in models.json", id)
		}
		ov := file.Providers[id]
		api := strings.ToLower(strings.TrimSpace(ov.API))
		if api != "" && api != "openai" && api != "anthropic" {
			return nil, fmt.Errorf("providers: provider %q: invalid api %q (want openai or anthropic)", id, ov.API)
		}
		idx := -1
		for i := range list {
			if list[i].ID == id {
				idx = i
				break
			}
		}
		if idx < 0 {
			p, err := providerFromFile(id, ov)
			if err != nil {
				return nil, err
			}
			added = append(added, p)
			continue
		}
		models, err := modelsFromFile(id, ov.Models)
		if err != nil {
			return nil, err
		}
		keyEnv, keyEnvs, headers, maxTokensField, err := providerExtrasFromFile(id, ov)
		if err != nil {
			return nil, err
		}
		p := &list[idx]
		if v := strings.TrimSpace(ov.Name); v != "" {
			p.Name = v
		}
		if api != "" {
			p.API = api
		}
		if v := strings.TrimSpace(ov.BaseURL); v != "" {
			p.BaseURL = v
		}
		if ov.APIKey != "" {
			p.APIKey = interpolateAPIKey(ov.APIKey)
		}
		if keyEnv != "" {
			p.KeyEnv = keyEnv
		}
		if ov.KeyEnvs != nil {
			p.KeyEnvs = keyEnvs
		}
		if ov.NeedsKey != nil {
			p.NeedsKey = *ov.NeedsKey
		}
		if v := strings.TrimSpace(ov.KeyHint); v != "" {
			p.KeyHint = v
		}
		if v := strings.TrimSpace(ov.DefaultModel); v != "" {
			p.DefaultModel = v
		}
		if ov.Headers != nil {
			p.Headers = headers
		}
		if ov.DisableReasoningEffort != nil {
			p.DisableReasoningEffort = *ov.DisableReasoningEffort
		}
		if ov.MaxTokensField != nil {
			p.MaxTokensField = maxTokensField // явное "" сбрасывает в авто
		}
		if ov.BearerAuth != nil {
			p.BearerAuth = *ov.BearerAuth
		}
		if ov.PromptCaching != nil {
			p.PromptCaching = cloneBoolPtr(ov.PromptCaching)
		}
		if ov.ReasoningContentEcho != nil {
			p.ReasoningContentEcho = cloneBoolPtr(ov.ReasoningContentEcho)
		}
		if len(models) > 0 {
			p.Models = models
		}
	}
	if len(added) > 0 {
		customIdx := len(list) - 1
		if customIdx < 0 || list[customIdx].ID != "custom" {
			return nil, fmt.Errorf("providers: internal error: custom preset missing")
		}
		out := make([]Provider, 0, len(list)+len(added))
		out = append(out, list[:customIdx]...)
		out = append(out, added...)
		out = append(out, list[customIdx])
		list = out
	}
	return list, nil
}
