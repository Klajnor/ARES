package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Детект окна контекста модели у провайдера: GET <base>/models (OpenAI-совместимые и Anthropic),
// результат кэшируется в памяти пакета (положительный — надолго, отрицательный — ненадолго).
const (
	modelContextMaxBodyBytes = 4 << 20
	modelContextTimeout      = 3 * time.Second
	modelContextMaxWindow    = 1 << 40
)

// TTL кэша детекта; переменные (а не константы) — для тестов.
var (
	modelContextPositiveTTL = 12 * time.Hour
	modelContextNegativeTTL = 5 * time.Minute
)

type modelContextEntry struct {
	window  int
	ok      bool
	expires time.Time
}

var (
	modelContextMu    sync.Mutex
	modelContextCache = map[string]modelContextEntry{}
)

// normalizeProvider приводит имя провайдера к "openai" | "anthropic" (как Client.provider).
func normalizeProvider(provider string) string {
	if strings.EqualFold(strings.TrimSpace(provider), "anthropic") {
		return "anthropic"
	}
	return "openai"
}

// ModelsEndpoint возвращает URL списка моделей провайдера:
// OpenAI-совместимые: <base>/models (срезая /chat/completions); Anthropic: <base>/v1/models.
// Пустой baseURL для OpenAI-совместимых → "" (детект невозможен); для Anthropic — дефолтный
// https://api.anthropic.com.
func ModelsEndpoint(baseURL, provider string) string {
	b := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if normalizeProvider(provider) == "anthropic" {
		if b == "" {
			b = DefaultAnthropicBaseURL
		}
		switch {
		case strings.HasSuffix(b, "/v1/messages"):
			b = strings.TrimSuffix(b, "/v1/messages")
		case strings.HasSuffix(b, "/messages"):
			b = strings.TrimSuffix(b, "/messages")
		}
		if strings.HasSuffix(b, "/v1") {
			return b + "/models"
		}
		return b + "/v1/models"
	}
	if b == "" {
		return ""
	}
	b = strings.TrimSuffix(b, "/chat/completions")
	return b + "/models"
}

func modelContextKey(provider, baseURL, model string) string {
	provider = normalizeProvider(provider)
	return provider + "|" + ModelsEndpoint(baseURL, provider) + "|" + strings.TrimSpace(model)
}

// ResetModelContextCache очищает кэш детекта окна контекста (тесты).
func ResetModelContextCache() {
	modelContextMu.Lock()
	modelContextCache = map[string]modelContextEntry{}
	modelContextMu.Unlock()
}

// CachedModelContextWindow читает закэшированное окно контекста без сети (для TUI и т.п.).
// ok=false, если модель не детектирована, детект не удался или запись истекла.
func CachedModelContextWindow(provider, baseURL, model string) (int, bool) {
	model = strings.TrimSpace(model)
	if model == "" {
		return 0, false
	}
	key := modelContextKey(provider, baseURL, model)
	modelContextMu.Lock()
	defer modelContextMu.Unlock()
	e, ok := modelContextCache[key]
	if !ok {
		return 0, false
	}
	if !time.Now().Before(e.expires) {
		delete(modelContextCache, key)
		return 0, false
	}
	if !e.ok || e.window <= 0 {
		return 0, false
	}
	return e.window, true
}

// DetectModelContextWindow запрашивает список моделей провайдера и возвращает окно контекста
// для model. Результат (включая неудачу) кэшируется по ключу provider|endpoint|model;
// ошибки сети/HTTP/разбора и таймаут → (0, false) без паники.
func DetectModelContextWindow(ctx context.Context, httpClient *http.Client, provider, baseURL, apiKey, model string, timeout time.Duration) (int, bool) {
	model = strings.TrimSpace(model)
	if model == "" {
		return 0, false
	}
	provider = normalizeProvider(provider)
	endpoint := ModelsEndpoint(baseURL, provider)
	if endpoint == "" {
		return 0, false
	}
	key := provider + "|" + endpoint + "|" + model
	now := time.Now()
	modelContextMu.Lock()
	if e, ok := modelContextCache[key]; ok {
		if !now.Before(e.expires) {
			delete(modelContextCache, key)
		} else {
			modelContextMu.Unlock()
			if !e.ok || e.window <= 0 {
				return 0, false
			}
			return e.window, true
		}
	}
	modelContextMu.Unlock()

	window, ok, cacheable := fetchModelContextWindow(ctx, httpClient, provider, endpoint, apiKey, model, timeout)

	if cacheable {
		ttl := modelContextNegativeTTL
		if ok {
			ttl = modelContextPositiveTTL
		}
		now = time.Now()
		modelContextMu.Lock()
		if len(modelContextCache) > 256 {
			for k, e := range modelContextCache {
				if !now.Before(e.expires) {
					delete(modelContextCache, k)
				}
			}
		}
		modelContextCache[key] = modelContextEntry{window: window, ok: ok, expires: now.Add(ttl)}
		modelContextMu.Unlock()
	}
	if !ok || window <= 0 {
		return 0, false
	}
	return window, true
}

// fetchModelContextWindow возвращает (window, ok, cacheable); cacheable=false —
// ответ 401/403, его не кэшируем (ключ могли добавить/починить позже).
func fetchModelContextWindow(ctx context.Context, httpClient *http.Client, provider, endpoint, apiKey, model string, timeout time.Duration) (int, bool, bool) {
	if ctx == nil {
		ctx = context.Background()
	}
	if timeout <= 0 {
		timeout = modelContextTimeout
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, false, true
	}
	req.Header.Set("User-Agent", defaultUserAgent())
	req.Header.Set("Accept", "application/json")
	if provider == "anthropic" {
		req.Header.Set("anthropic-version", AnthropicVersion)
		if strings.TrimSpace(apiKey) != "" {
			req.Header.Set("x-api-key", apiKey)
		}
	} else if strings.TrimSpace(apiKey) != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	client := httpClient
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, false, true
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, modelContextMaxBodyBytes))
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return 0, false, false
		}
		return 0, false, true
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, modelContextMaxBodyBytes+1))
	if err != nil || len(body) > modelContextMaxBodyBytes {
		return 0, false, true
	}
	w, ok := parseModelContextWindow(body, model)
	return w, ok, true
}

// modelContextFields — поля с окном контекста в порядке приоритета.
var modelContextFields = []string{
	"context_length",
	"context_window",
	"max_context_length",
	"max_model_len",
	"max_input_tokens",
	"input_token_limit",
}

func modelContextEntries(body []byte) ([]json.RawMessage, bool) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil, false
	}
	switch trimmed[0] {
	case '[':
		var list []json.RawMessage
		if err := json.Unmarshal(trimmed, &list); err != nil {
			return nil, false
		}
		return list, true
	case '{':
		var obj struct {
			Data   []json.RawMessage `json:"data"`
			Models []json.RawMessage `json:"models"`
		}
		if err := json.Unmarshal(trimmed, &obj); err != nil {
			return nil, false
		}
		if len(obj.Data) > 0 {
			return obj.Data, true
		}
		return obj.Models, true
	}
	return nil, false
}

func modelWindowFields(fields map[string]json.RawMessage) int {
	for _, key := range modelContextFields {
		if raw, ok := fields[key]; ok {
			if n := jsonPositiveInt(raw); n > 0 {
				return n
			}
		}
	}
	return 0
}

func parseModelContextWindow(body []byte, model string) (int, bool) {
	entries, ok := modelContextEntries(body)
	if !ok {
		return 0, false
	}
	type candidate struct {
		id     string
		window int
	}
	cands := make([]candidate, 0, len(entries))
	for _, raw := range entries {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			continue
		}
		window := modelWindowFields(fields)
		if window == 0 {
			if tpRaw, ok := fields["top_provider"]; ok {
				var tp map[string]json.RawMessage
				if err := json.Unmarshal(tpRaw, &tp); err == nil {
					window = modelWindowFields(tp)
				}
			}
		}
		if window <= 0 {
			continue
		}
		cands = append(cands, candidate{id: firstJSONString(fields, "id", "name", "model"), window: window})
	}
	if len(cands) == 0 {
		return 0, false
	}
	model = strings.TrimSpace(model)
	lastModel := lastPathSegment(model)
	// Уровни: точное id → без учёта регистра → по последнему сегменту после "/" (в обе стороны).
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
		for _, c := range cands {
			if !match(c.id) {
				continue
			}
			if window == 0 {
				window = c.window
			} else if window != c.window {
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

func firstJSONString(fields map[string]json.RawMessage, keys ...string) string {
	for _, key := range keys {
		raw, ok := fields[key]
		if !ok {
			continue
		}
		var s string
		if err := json.Unmarshal(raw, &s); err == nil {
			if s = strings.TrimSpace(s); s != "" {
				return s
			}
		}
	}
	return ""
}

func lastPathSegment(s string) string {
	if i := strings.LastIndex(s, "/"); i >= 0 {
		return s[i+1:]
	}
	return s
}

// jsonPositiveInt — положительное целое из JSON-числа (в т.ч. float) или числовой строки.
func jsonPositiveInt(raw json.RawMessage) int {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return 0
	}
	if strings.HasPrefix(trimmed, `"`) {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return 0
		}
		trimmed = strings.TrimSpace(s)
	}
	if n, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
		if n > 0 && n <= modelContextMaxWindow {
			return int(n)
		}
		return 0
	}
	if f, err := strconv.ParseFloat(trimmed, 64); err == nil && f > 0 && f <= modelContextMaxWindow {
		if n := int(f); n > 0 {
			return n
		}
	}
	return 0
}
