package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Детект лимитов модели у провайдера: GET <base>/models (OpenAI-совместимые и Anthropic),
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

// ModelLimits — лимиты модели, полученные от провайдера (0 — не найдено).
type ModelLimits struct {
	ContextWindow int // окно контекста (limit.context / context_length / …)
	MaxOutput     int // максимальный лимит вывода (limit.output / max_output_tokens / …)
}

// RemoteModel — запись модели из GET <base>/models (основа детекта лимитов и обновления каталога).
type RemoteModel struct {
	ID            string
	ContextWindow int
	MaxOutput     int
	Type          string // "type" (например "chat", "embedding", "decision"); может быть пустым
	Family        string
	Name          string
	Description   string
}

// modelContextEntry — запись кэша: окно контекста и лимит вывода; ok — найден хотя бы один лимит.
type modelContextEntry struct {
	window  int
	output  int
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

// ResetModelContextCache очищает кэш детекта лимитов модели (тесты).
func ResetModelContextCache() {
	modelContextMu.Lock()
	modelContextCache = map[string]modelContextEntry{}
	modelContextMu.Unlock()
}

// CachedModelContextWindow читает закэшированное окно контекста без сети (для TUI и т.п.).
// ok=false, если модель не детектирована, детект не удался или запись истекла.
func CachedModelContextWindow(provider, baseURL, model string) (int, bool) {
	lim, ok := CachedModelLimits(provider, baseURL, model)
	if !ok || lim.ContextWindow <= 0 {
		return 0, false
	}
	return lim.ContextWindow, true
}

// CachedModelLimits читает закэшированные лимиты модели без сети. ok=true, если найден
// хотя бы один из лимитов (окно контекста или лимит вывода).
func CachedModelLimits(provider, baseURL, model string) (ModelLimits, bool) {
	model = strings.TrimSpace(model)
	if model == "" {
		return ModelLimits{}, false
	}
	key := modelContextKey(provider, baseURL, model)
	modelContextMu.Lock()
	defer modelContextMu.Unlock()
	e, ok := modelContextCache[key]
	if !ok {
		return ModelLimits{}, false
	}
	if !time.Now().Before(e.expires) {
		delete(modelContextCache, key)
		return ModelLimits{}, false
	}
	if !e.ok || (e.window <= 0 && e.output <= 0) {
		return ModelLimits{}, false
	}
	return ModelLimits{ContextWindow: e.window, MaxOutput: e.output}, true
}

// DetectModelContextWindow запрашивает список моделей провайдера и возвращает окно контекста
// для model. Результат (включая неудачу) кэшируется по ключу provider|endpoint|model;
// ошибки сети/HTTP/разбора и таймаут → (0, false) без паники.
func DetectModelContextWindow(ctx context.Context, httpClient *http.Client, provider, baseURL, apiKey, model string, timeout time.Duration) (int, bool) {
	lim, ok := DetectModelLimits(ctx, httpClient, provider, baseURL, apiKey, model, timeout)
	if !ok || lim.ContextWindow <= 0 {
		return 0, false
	}
	return lim.ContextWindow, true
}

// DetectModelLimits запрашивает список моделей провайдера и возвращает окно контекста и
// лимит вывода для model за один HTTP-запрос. ok=true, если найден хотя бы один из лимитов.
// Результат (включая неудачу) кэшируется по ключу provider|endpoint|model; ответы 401/403
// не кэшируются (ключ могли добавить/починить позже).
func DetectModelLimits(ctx context.Context, httpClient *http.Client, provider, baseURL, apiKey, model string, timeout time.Duration) (ModelLimits, bool) {
	model = strings.TrimSpace(model)
	if model == "" {
		return ModelLimits{}, false
	}
	provider = normalizeProvider(provider)
	endpoint := ModelsEndpoint(baseURL, provider)
	if endpoint == "" {
		return ModelLimits{}, false
	}
	key := provider + "|" + endpoint + "|" + model
	now := time.Now()
	modelContextMu.Lock()
	if e, ok := modelContextCache[key]; ok {
		if !now.Before(e.expires) {
			delete(modelContextCache, key)
		} else {
			modelContextMu.Unlock()
			if !e.ok || (e.window <= 0 && e.output <= 0) {
				return ModelLimits{}, false
			}
			return ModelLimits{ContextWindow: e.window, MaxOutput: e.output}, true
		}
	}
	modelContextMu.Unlock()

	lim, ok, cacheable := fetchModelLimits(ctx, httpClient, provider, endpoint, apiKey, model, timeout)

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
		modelContextCache[key] = modelContextEntry{window: lim.ContextWindow, output: lim.MaxOutput, ok: ok, expires: now.Add(ttl)}
		modelContextMu.Unlock()
	}
	if !ok || (lim.ContextWindow <= 0 && lim.MaxOutput <= 0) {
		return ModelLimits{}, false
	}
	return lim, true
}

// FetchProviderModels получает список моделей провайдера (GET <base>/models, те же URL,
// заголовки, лимит тела 4 MiB и таймаут, что и у детекта лимитов). Ошибки сети/HTTP/разбора
// возвращаются как error; тело ответа в текст ошибки не попадает.
func FetchProviderModels(ctx context.Context, httpClient *http.Client, provider, baseURL, apiKey string, timeout time.Duration) ([]RemoteModel, error) {
	provider = normalizeProvider(provider)
	endpoint := ModelsEndpoint(baseURL, provider)
	if endpoint == "" {
		return nil, errors.New("models: empty base URL")
	}
	body, _, err := fetchModelsBody(ctx, httpClient, provider, endpoint, apiKey, timeout)
	if err != nil {
		return nil, err
	}
	return parseProviderModels(body)
}

// fetchModelsBody выполняет GET списка моделей (таймаут по умолчанию — modelContextTimeout)
// и возвращает тело (≤ 4 MiB) и HTTP-статус; не-2xx, превышение размера, сеть/таймаут → error.
func fetchModelsBody(ctx context.Context, httpClient *http.Client, provider, endpoint, apiKey string, timeout time.Duration) ([]byte, int, error) {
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
		return nil, 0, errors.New("models: invalid request")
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
		return nil, 0, errors.New("models: request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, modelContextMaxBodyBytes))
		return nil, resp.StatusCode, fmt.Errorf("models: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, modelContextMaxBodyBytes+1))
	if err != nil {
		return nil, resp.StatusCode, errors.New("models: read failed")
	}
	if len(body) > modelContextMaxBodyBytes {
		return nil, resp.StatusCode, errors.New("models: response too large")
	}
	return body, resp.StatusCode, nil
}

// fetchModelLimits возвращает (limits, ok, cacheable); cacheable=false — ответ 401/403,
// его не кэшируем (ключ могли добавить/починить позже).
func fetchModelLimits(ctx context.Context, httpClient *http.Client, provider, endpoint, apiKey, model string, timeout time.Duration) (ModelLimits, bool, bool) {
	body, status, err := fetchModelsBody(ctx, httpClient, provider, endpoint, apiKey, timeout)
	if err != nil {
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			return ModelLimits{}, false, false
		}
		return ModelLimits{}, false, true
	}
	lim, ok := parseModelLimits(body, model)
	return lim, ok, true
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

// modelOutputFields — поля с лимитом вывода в порядке приоритета.
var modelOutputFields = []string{
	"max_output_tokens",
	"max_completion_tokens",
	"output_token_limit",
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

// modelPositiveField возвращает первое положительное значение из перечисленных полей (0 — нет).
func modelPositiveField(fields map[string]json.RawMessage, keys []string) int {
	for _, key := range keys {
		if raw, ok := fields[key]; ok {
			if n := jsonPositiveInt(raw); n > 0 {
				return n
			}
		}
	}
	return 0
}

func modelObject(raw json.RawMessage) map[string]json.RawMessage {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil
	}
	return obj
}

// modelLimitsFromFields разбирает лимиты модели из объекта: плоские поля (context → output),
// вложенный limit.{context,output}, затем top_provider (плоские поля и limit внутри него).
// Плоские поля приоритетнее вложенных; поля — по порядку modelContextFields/modelOutputFields.
func modelLimitsFromFields(fields map[string]json.RawMessage) ModelLimits {
	var lim ModelLimits
	lim.ContextWindow = modelPositiveField(fields, modelContextFields)
	lim.MaxOutput = modelPositiveField(fields, modelOutputFields)
	applyObjectLimits := func(obj map[string]json.RawMessage) {
		if len(obj) == 0 {
			return
		}
		if lim.ContextWindow == 0 {
			lim.ContextWindow = modelPositiveField(obj, modelContextFields)
		}
		if lim.MaxOutput == 0 {
			lim.MaxOutput = modelPositiveField(obj, modelOutputFields)
		}
		if nested := modelObject(obj["limit"]); nested != nil {
			if lim.ContextWindow == 0 {
				lim.ContextWindow = jsonPositiveInt(nested["context"])
			}
			if lim.MaxOutput == 0 {
				lim.MaxOutput = jsonPositiveInt(nested["output"])
			}
		}
	}
	if nested := modelObject(fields["limit"]); nested != nil {
		if lim.ContextWindow == 0 {
			lim.ContextWindow = jsonPositiveInt(nested["context"])
		}
		if lim.MaxOutput == 0 {
			lim.MaxOutput = jsonPositiveInt(nested["output"])
		}
	}
	applyObjectLimits(modelObject(fields["top_provider"]))
	return lim
}

// parseModelEntries разбирает записи моделей ответа /models (id + лимиты + метаданные).
func parseModelEntries(body []byte) ([]RemoteModel, bool) {
	entries, ok := modelContextEntries(body)
	if !ok {
		return nil, false
	}
	out := make([]RemoteModel, 0, len(entries))
	for _, raw := range entries {
		fields := modelObject(raw)
		if fields == nil {
			continue
		}
		lim := modelLimitsFromFields(fields)
		id := firstJSONString(fields, "id", "name", "model")
		if id == "" && lim.ContextWindow == 0 && lim.MaxOutput == 0 {
			continue
		}
		out = append(out, RemoteModel{
			ID:            id,
			ContextWindow: lim.ContextWindow,
			MaxOutput:     lim.MaxOutput,
			Type:          firstJSONString(fields, "type"),
			Family:        firstJSONString(fields, "family"),
			Name:          firstJSONString(fields, "name"),
			Description:   firstJSONString(fields, "description"),
		})
	}
	return out, true
}

// parseProviderModels разбирает ответ /models в список моделей провайдера (все записи с id).
func parseProviderModels(body []byte) ([]RemoteModel, error) {
	models, ok := parseModelEntries(body)
	if !ok {
		return nil, errors.New("models: invalid response")
	}
	return models, nil
}

// parseModelLimits возвращает лимиты модели model из тела ответа /models: точное id →
// без учёта регистра → по последнему сегменту после "/" (в обе стороны). Окно контекста и
// лимит вывода разрешаются независимо; неоднозначность значения (два разных у кандидатов
// одного уровня) обнуляет только это значение. ok=true, если найден хотя бы один лимит.
func parseModelLimits(body []byte, model string) (ModelLimits, bool) {
	entries, ok := parseModelEntries(body)
	if !ok {
		return ModelLimits{}, false
	}
	cands := make([]RemoteModel, 0, len(entries))
	for _, m := range entries {
		if m.ContextWindow <= 0 && m.MaxOutput <= 0 {
			continue
		}
		cands = append(cands, m)
	}
	if len(cands) == 0 {
		return ModelLimits{}, false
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
		var lim ModelLimits
		windowAmbiguous, outputAmbiguous := false, false
		for _, c := range cands {
			if !match(c.ID) {
				continue
			}
			if c.ContextWindow > 0 {
				if lim.ContextWindow == 0 {
					lim.ContextWindow = c.ContextWindow
				} else if lim.ContextWindow != c.ContextWindow {
					windowAmbiguous = true
				}
			}
			if c.MaxOutput > 0 {
				if lim.MaxOutput == 0 {
					lim.MaxOutput = c.MaxOutput
				} else if lim.MaxOutput != c.MaxOutput {
					outputAmbiguous = true
				}
			}
		}
		if windowAmbiguous {
			lim.ContextWindow = 0
		}
		if outputAmbiguous {
			lim.MaxOutput = 0
		}
		if lim.ContextWindow > 0 || lim.MaxOutput > 0 {
			return lim, true
		}
	}
	return ModelLimits{}, false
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
