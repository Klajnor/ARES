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
}

// Provider — пресет LLM-провайдера.
type Provider struct {
	ID           string // slug: deepseek, openai, anthropic, openrouter, google, groq, mistral, xai, opencode-go, ollama, lmstudio, custom
	Name         string // отображаемое имя
	API          string // ARES-провайдер: "openai" (OpenAI-совместимый) | "anthropic"
	BaseURL      string // базовый URL по умолчанию
	APIKey       string // явный apiKey из models.json (не показывать в UI); env-ключи резолвятся в рантайме по KeyEnv
	DefaultModel string
	Models       []ModelInfo
	NeedsKey     bool   // false для локальных/без ключа
	KeyHint      string // где получить ключ (URL), опционально
	KeyEnv       string // имя env-переменной с ключом (резолвится в рантайме, не в Load)
}

var presets = []Provider{
	{
		ID:           "deepseek",
		Name:         "DeepSeek",
		API:          "openai",
		BaseURL:      "https://api.deepseek.com",
		DefaultModel: "deepseek-flash",
		Models: []ModelInfo{
			{ID: "deepseek-flash", Context: 1000000},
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
			{ID: "gpt-4o-mini", Desc: "fast", Context: 128000},
			{ID: "gpt-4o", Context: 128000},
			{ID: "gpt-4.1-mini", Context: 1047576},
			{ID: "gpt-4.1", Context: 1047576},
			{ID: "o4-mini", Desc: "reasoning", Context: 200000},
			{ID: "o3", Desc: "reasoning", Context: 200000},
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
			{ID: "claude-sonnet-4-5", Context: 200000},
			{ID: "claude-haiku-4-5", Context: 200000},
			{ID: "claude-opus-4-1", Context: 200000},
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
			{ID: "openai/gpt-4o-mini", Context: 128000},
			{ID: "anthropic/claude-sonnet-4.5", Context: 200000},
			{ID: "deepseek/deepseek-chat", Context: 128000},
			{ID: "google/gemini-2.5-flash", Context: 1048576},
		},
		NeedsKey: true,
		KeyHint:  "https://openrouter.ai/keys",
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
	},
	{
		ID:           "opencode-go",
		Name:         "OpenCode Go",
		API:          "openai",
		BaseURL:      "https://opencode.ai/inference/go/openai/v1",
		DefaultModel: "kimi-k3",
		Models: []ModelInfo{
			{ID: "kimi-k3", Desc: "1M ctx, thinking"},
			{ID: "kimi-k3.1-pro"},
			{ID: "kimi-k3.2-flash", Desc: "fast"},
			{ID: "glm-5.4"},
			{ID: "glm-5.3"},
			{ID: "deepseek-v4.1-flash", Desc: "fast"},
			{ID: "deepseek-v4-pro"},
			{ID: "claude-haiku-5-5", Desc: "fast"},
			{ID: "gpt-6-luna"},
			{ID: "minimax-m4"},
			{ID: "qwen3.8-max", Desc: "smart"},
			{ID: "muse-ember-1.1"},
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

func cloneProvider(p Provider) Provider {
	p.Models = append([]ModelInfo(nil), p.Models...)
	return p
}

// Presets возвращает упорядоченный список пресетов:
// deepseek, openai, anthropic, openrouter, google, groq, mistral, xai, opencode-go, ollama, lmstudio, custom.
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
	Name         string      `json:"name"`
	API          string      `json:"api"`
	BaseURL      string      `json:"baseUrl"`
	APIKey       string      `json:"apiKey"`
	KeyEnv       string      `json:"keyEnv"`
	NeedsKey     *bool       `json:"needsKey"`
	KeyHint      string      `json:"keyHint"`
	DefaultModel string      `json:"defaultModel"`
	Models       []modelFile `json:"models"`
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
		models := make([]ModelInfo, 0, len(ov.Models))
		for _, m := range ov.Models {
			mid := strings.TrimSpace(m.ID)
			if mid == "" {
				continue
			}
			contextWindow, cerr := modelFileContext(m)
			if cerr != nil {
				return nil, fmt.Errorf("providers: provider %q model %q: invalid context", id, mid)
			}
			models = append(models, ModelInfo{ID: mid, Desc: strings.TrimSpace(m.Desc), Context: contextWindow})
		}
		idx := -1
		for i := range list {
			if list[i].ID == id {
				idx = i
				break
			}
		}
		if idx >= 0 {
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
			if v := strings.TrimSpace(ov.KeyEnv); v != "" {
				p.KeyEnv = v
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
			if len(models) > 0 {
				p.Models = models
			}
			continue
		}
		base := strings.TrimSpace(ov.BaseURL)
		if base == "" {
			return nil, fmt.Errorf("providers: provider %q: baseUrl is required", id)
		}
		if api == "" {
			api = "openai"
		}
		name := strings.TrimSpace(ov.Name)
		if name == "" {
			name = id
		}
		needsKey := true
		if ov.NeedsKey != nil {
			needsKey = *ov.NeedsKey
		}
		added = append(added, Provider{
			ID:           id,
			Name:         name,
			API:          api,
			BaseURL:      base,
			APIKey:       interpolateAPIKey(ov.APIKey),
			DefaultModel: strings.TrimSpace(ov.DefaultModel),
			Models:       models,
			NeedsKey:     needsKey,
			KeyHint:      strings.TrimSpace(ov.KeyHint),
			KeyEnv:       strings.TrimSpace(ov.KeyEnv),
		})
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
