package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"ares/internal/buildinfo"
	"ares/internal/fsutil"
	"ares/internal/i18n"
	"ares/internal/security"
)

const (
	// DefaultTimeout — таймаут на весь запрос, включая чтение тела ответа.
	DefaultTimeout = 120 * time.Second
	// DefaultMaxTokens — max_tokens для Anthropic (обязательное поле).
	DefaultMaxTokens = 8192
	// AnthropicVersion — версия Anthropic Messages API.
	AnthropicVersion = "2023-06-01"
	// DefaultAnthropicBaseURL — базовый URL Anthropic API.
	DefaultAnthropicBaseURL = "https://api.anthropic.com"
)

// Client — клиент LLM: OpenAI-совместимый /chat/completions (provider "openai", по умолчанию)
// или Anthropic Messages API (provider "anthropic").
type Client struct {
	Provider        string // "openai" | "anthropic"; пусто = openai
	APIKey          string // может быть пустым (Ollama/локальные/без-ключевые endpoint'ы)
	BaseURL         string
	Model           string
	MaxTokens       int    // Anthropic max_tokens (0 = 8192)
	ReasoningEffort string // "" | minimal | low | medium | high | xhigh | max
	HTTPClient      *http.Client
	Timeout         time.Duration
	UserAgent       string // переопределение User-Agent (тесты); пусто = defaultUserAgent()
	// Headers — дополнительные заголовки запроса (nil = только стандартные).
	Headers map[string]string
	// BearerAuth — для Anthropic: Authorization: Bearer вместо x-api-key.
	BearerAuth bool
	// OpenAIMaxTokens — max_tokens/max_completion_tokens для OpenAI-совместимых (0 = не передавать).
	OpenAIMaxTokens int
	// MaxTokensField — "" (авто) | "max_tokens" | "max_completion_tokens".
	MaxTokensField string
	// MaxTokensLimit — верхний лимит вывода модели (0 = неизвестен).
	MaxTokensLimit int
	// DisableReasoningEffort — не отправлять reasoning_effort.
	DisableReasoningEffort bool
	// ReasoningEffortMap — маппинг уровня reasoning effort ("" в значении = не отправлять).
	ReasoningEffortMap map[string]string
	// PromptCaching — Anthropic cache_control (по умолчанию выкл — старое поведение).
	PromptCaching bool
	// EchoReasoningContent — эхом возвращать reasoning_content в assistant-сообщениях запроса
	// (DeepSeek thinking mode требует обратной передачи; иначе HTTP 400). Пустое поле
	// отсутствует по умолчанию; для DeepSeek assistant-сообщения без сохранённого reasoning
	// получают reasoning_content: "".
	EchoReasoningContent bool
	// CostRates — локальные цены модели (USD за 1 млн токенов) для расчёта Usage.CostUSD.
	CostRates CostRates
}

// defaultUserAgent — "ares/<версия>" из buildinfo.Version (без ведущей v; пусто → "ares/dev").
func defaultUserAgent() string {
	ver := strings.TrimSpace(buildinfo.Version)
	ver = strings.TrimLeft(ver, "vV")
	if ver == "" {
		ver = "dev"
	}
	return "ares/" + ver
}

func (c *Client) userAgent() string {
	if ua := strings.TrimSpace(c.UserAgent); ua != "" {
		return ua
	}
	return defaultUserAgent()
}

type sessionIDKey struct{}

// WithSessionID attaches a stable conversation id; requests then carry x-opencode-session (OpenCode Go requirement).
func WithSessionID(ctx context.Context, sessionID string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return ctx
	}
	return context.WithValue(ctx, sessionIDKey{}, sid)
}

// SessionIDFromContext возвращает id разговора, привязанный через WithSessionID (или "").
func SessionIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	sid, _ := ctx.Value(sessionIDKey{}).(string)
	return sid
}

// NewClient создаёт OpenAI-совместимый клиент с таймаутом по умолчанию.
// HTTPClient/Timeout/Provider/... можно переопределить (тесты).
func NewClient(apiKey, baseURL, model string) *Client {
	return &Client{
		Provider:   "openai",
		APIKey:     apiKey,
		BaseURL:    baseURL,
		Model:      model,
		MaxTokens:  DefaultMaxTokens,
		HTTPClient: http.DefaultClient,
		Timeout:    DefaultTimeout,
	}
}

func (c *Client) provider() string {
	if strings.EqualFold(strings.TrimSpace(c.Provider), "anthropic") {
		return "anthropic"
	}
	return "openai"
}

// Endpoint нормализует baseURL для OpenAI-совместимого API: без хвостового "/", с суффиксом /chat/completions.
// Query/fragment (например, Azure ?api-version=...) сохраняются после пути.
func Endpoint(baseURL string) string {
	raw := strings.TrimSpace(baseURL)
	if strings.ContainsAny(raw, "?#") {
		if u, err := url.Parse(raw); err == nil && u.Host != "" {
			p := strings.TrimRight(u.Path, "/")
			if !strings.HasSuffix(p, "/chat/completions") {
				p += "/chat/completions"
			}
			u.Path = p
			return u.String()
		}
	}
	b := strings.TrimRight(raw, "/")
	if strings.HasSuffix(b, "/chat/completions") {
		return b
	}
	return b + "/chat/completions"
}

// AnthropicEndpoint нормализует baseURL для Anthropic Messages API: <base>/v1/messages
// (если base уже с /v1 или /v1/messages — не дублирует). Query/fragment сохраняются после пути.
func AnthropicEndpoint(baseURL string) string {
	raw := strings.TrimSpace(baseURL)
	if strings.ContainsAny(raw, "?#") {
		if u, err := url.Parse(raw); err == nil && u.Host != "" {
			p := strings.TrimRight(u.Path, "/")
			switch {
			case strings.HasSuffix(p, "/v1/messages"):
			case strings.HasSuffix(p, "/v1"):
				p += "/messages"
			default:
				p += "/v1/messages"
			}
			u.Path = p
			return u.String()
		}
	}
	b := strings.TrimRight(raw, "/")
	if b == "" {
		b = DefaultAnthropicBaseURL
	}
	if strings.HasSuffix(b, "/v1/messages") {
		return b
	}
	if strings.HasSuffix(b, "/v1") {
		return b + "/messages"
	}
	return b + "/v1/messages"
}

// ChatOptions — необязательные параметры запроса.
type ChatOptions struct {
	Tools       []ToolDefinition
	Model       string
	Temperature *float64
}

func (c *Client) timeout() time.Duration {
	if c.Timeout <= 0 {
		return DefaultTimeout
	}
	return c.Timeout
}

func (c *Client) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return http.DefaultClient
}

// doPost открывает запрос с таймаутом на весь запрос (включая чтение тела).
// Вызывающий обязан вызвать cancel и закрыть resp.Body.
func (c *Client) doPost(ctx context.Context, url string, headers map[string]string, payload []byte) (*http.Response, context.Context, context.CancelFunc, error) {
	timeout := c.timeout()
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		cancel()
		// В ошибках URL и текст ошибки не должны раскрывать userinfo/секретные query-параметры.
		return nil, nil, nil, fmt.Errorf("LLM: некорректный запрос к %s: %s", security.MaskURLSecrets(url), security.MaskURLs(err.Error()))
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	// User-Agent всегда наш (не Go-http-client и не из headers провайдера).
	req.Header.Set("User-Agent", c.userAgent())
	if sid := SessionIDFromContext(ctx); sid != "" && req.Header.Get("x-opencode-session") == "" {
		req.Header.Set("x-opencode-session", sid)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		cancel()
		return nil, nil, nil, c.requestError(ctx, reqCtx, url, err, timeout, false)
	}
	return resp, reqCtx, cancel, nil
}

// requestURL выбирает фактический URL запроса для текста ошибки: конечный URL ответа
// (после редиректов HTTP-клиента), иначе исходный URL.
func requestURL(resp *http.Response, fallback string) string {
	if resp != nil && resp.Request != nil && resp.Request.URL != nil {
		if s := strings.TrimSpace(resp.Request.URL.String()); s != "" {
			return s
		}
	}
	return fallback
}

// urlSuffix форматирует хвост " (url: ...)" с безопасным (замаскированным) URL; пустой URL → "".
func urlSuffix(url string) string {
	u := strings.TrimSpace(url)
	if u == "" {
		return ""
	}
	return " (url: " + security.MaskURLSecrets(u) + ")"
}

// requestError переводит сетевую ошибку/ошибку чтения тела в понятный текст по-русски.
// В текст добавляется фактический целевой URL (с маскированием секретов).
func (c *Client) requestError(ctx, reqCtx context.Context, url string, err error, timeout time.Duration, reading bool) error {
	suffix := urlSuffix(url)
	if errors.Is(reqCtx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("LLM: таймаут запроса (%d мс)%s", timeout.Milliseconds(), suffix)
	}
	if ctx.Err() != nil {
		return fmt.Errorf("LLM: запрос отменён%s: %w", suffix, ctx.Err())
	}
	if reading {
		return fmt.Errorf("LLM: не удалось прочитать тело ответа%s: %s", suffix, security.MaskURLs(err.Error()))
	}
	return fmt.Errorf("LLM: не удалось выполнить запрос%s: %s", suffix, security.MaskURLs(err.Error()))
}

// HTTPError — ошибка не-2xx ответа LLM API (текст совпадает с прежним форматом apiError).
// Указатель *HTTPError можно достать через errors.As и учесть RetryAfter в ретраях агента.
type HTTPError struct {
	StatusCode int
	// RetryAfter — пауза из заголовка Retry-After (0, если не задан/невалиден; кап 120 с).
	RetryAfter time.Duration
	msg        string
}

func (e *HTTPError) Error() string { return e.msg }

// NewHTTPError создаёт HTTPError с заданным текстом (для тестов и повторного использования).
func NewHTTPError(status int, msg string, retryAfter time.Duration) *HTTPError {
	return &HTTPError{StatusCode: status, RetryAfter: retryAfter, msg: msg}
}

// maxRetryAfter — верхний кап паузы Retry-After (и итоговой задержки ретрая).
const maxRetryAfter = 120 * time.Second

// retryAfterDuration парсит заголовок Retry-After: секунды (целое > 0) или HTTP-дату.
// Всё невалидное/неположительное → 0; сверху ограничено maxRetryAfter (120 с);
// переполнение int64 при разборе огромного числа безопасно даёт 0.
func retryAfterDuration(h string, now time.Time) time.Duration {
	h = strings.TrimSpace(h)
	if h == "" {
		return 0
	}
	if sec, err := strconv.ParseInt(h, 10, 64); err == nil {
		if sec <= 0 {
			return 0
		}
		if sec > int64(maxRetryAfter/time.Second) {
			return maxRetryAfter
		}
		return time.Duration(sec) * time.Second
	}
	if t, err := http.ParseTime(h); err == nil {
		d := t.Sub(now)
		if d <= 0 {
			return 0
		}
		if d > maxRetryAfter {
			return maxRetryAfter
		}
		return d
	}
	return 0
}

// newHTTPError формирует *HTTPError не-2xx ответа тем же текстом, что прежний apiError.
func newHTTPError(provider string, status int, text []byte, url, retryAfterHdr string) *HTTPError {
	detail := security.MaskURLs(security.Redact(extractErrorMessage(string(text))))
	if detail == "" {
		detail = "пустой ответ"
	}
	msg := fmt.Sprintf("LLM: HTTP %d %s: %s%s", status, http.StatusText(status), detail, urlSuffix(url))
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		if provider == "anthropic" {
			msg += i18n.T(i18n.Lang(), "llm.authKeyHintAnthropic")
		} else {
			msg += i18n.T(i18n.Lang(), "llm.authKeyHint")
		}
	}
	return &HTTPError{StatusCode: status, RetryAfter: retryAfterDuration(retryAfterHdr, time.Now()), msg: msg}
}

// maxResponseBodyBytes — предел тела успешного 2xx ответа LLM: защита от OOM на
// вредоносном/сломанном endpoint'е, отдающем 2xx с гигантским телом (как maxHTTPBodyBytes в MCP).
const maxResponseBodyBytes = 32 << 20

// maxErrorBodyBytes — предел чтения тела не-2xx ответа LLM (как maxHTTPErrBody в MCP):
// префикс для extractErrorMessage; статус и *HTTPError сохраняются.
const maxErrorBodyBytes = 64 << 10

// readBodyLimited читает r не более max байт (+1 для детекции превышения): truncated=true
// означает, что данных было больше max (data обрезан до max).
func readBodyLimited(r io.Reader, max int64) (data []byte, truncated bool, err error) {
	if max < 0 {
		max = 0
	}
	data, err = io.ReadAll(io.LimitReader(r, max+1))
	if err != nil {
		return nil, false, err
	}
	if int64(len(data)) > max {
		return data[:max], true, nil
	}
	return data, false, nil
}

// responseTooLargeError — локализованная ошибка превышения лимита тела ответа LLM.
func (c *Client) responseTooLargeError(url string, max int64) error {
	return fmt.Errorf("%s%s", i18n.T(i18n.Lang(), "llm.responseTooLarge", max>>20), urlSuffix(url))
}

// postJSONWithURL отправляет JSON-запрос и возвращает HTTP-статус, тело, фактический
// конечный URL (после редиректов) и заголовок Retry-After; сетевые ошибки/таймаут — понятные ошибки по-русски.
func (c *Client) postJSONWithURL(ctx context.Context, url string, headers map[string]string, payload []byte) (int, []byte, string, string, error) {
	resp, reqCtx, cancel, err := c.doPost(ctx, url, headers, payload)
	if err != nil {
		return 0, nil, url, "", err
	}
	defer cancel()
	defer resp.Body.Close()
	finalURL := requestURL(resp, url)
	retryAfterHdr := resp.Header.Get("Retry-After")

	// Таймаут действует и на чтение тела, а не только на заголовки.
	// Тело 2xx ограничено maxResponseBodyBytes (превышение — ошибка, без молчаливой обрезки),
	// тело не-2xx — maxErrorBodyBytes (префикс для extractErrorMessage, *HTTPError сохраняется).
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		text, truncated, rerr := readBodyLimited(resp.Body, maxResponseBodyBytes)
		if rerr != nil {
			return 0, nil, finalURL, "", c.requestError(ctx, reqCtx, finalURL, rerr, c.timeout(), true)
		}
		if truncated {
			return 0, nil, finalURL, "", c.responseTooLargeError(finalURL, maxResponseBodyBytes)
		}
		return resp.StatusCode, text, finalURL, retryAfterHdr, nil
	}
	text, _, rerr := readBodyLimited(resp.Body, maxErrorBodyBytes)
	if rerr != nil {
		return 0, nil, finalURL, "", c.requestError(ctx, reqCtx, finalURL, rerr, c.timeout(), true)
	}
	return resp.StatusCode, text, finalURL, retryAfterHdr, nil
}

// postJSON отправляет JSON-запрос с таймаутом на весь запрос (включая чтение тела).
// Возвращает HTTP-статус, текст статуса и тело; сетевые ошибки/таймаут — понятные ошибки по-русски.
func (c *Client) postJSON(ctx context.Context, url string, headers map[string]string, payload []byte) (int, []byte, error) {
	status, text, _, _, err := c.postJSONWithURL(ctx, url, headers, payload)
	return status, text, err
}

// apiError формирует ошибку не-2xx HTTP-ответа: статус, текст провайдера, фактический URL
// запроса (с маскированием секретов), подсказка по ключу для 401/403 и Retry-After.
func apiError(provider string, status int, text []byte, url, retryAfterHdr string) error {
	return newHTTPError(provider, status, text, url, retryAfterHdr)
}

// Chat отправляет сообщения в LLM и возвращает ответ (с нормализованными tool_calls).
func (c *Client) Chat(ctx context.Context, messages []Message, opts ChatOptions) (*ChatResponse, error) {
	if c.provider() == "anthropic" {
		return c.chatAnthropic(ctx, messages, opts)
	}
	return c.chatOpenAI(ctx, messages, opts)
}

// StreamDelta — дельта потокового ответа LLM (сейчас используется только Type "text_delta").
type StreamDelta struct {
	Type string
	Text string
}

// StreamLike — необязательное расширение LLM-клиента: потоковая передача дельт.
type StreamLike interface {
	ChatStream(ctx context.Context, messages []Message, opts ChatOptions, onDelta func(StreamDelta)) (*ChatResponse, error)
}

// ChatStream — как Chat, но текст ответа передаётся дельтами через onDelta по мере поступления.
// Если провайдер проигнорировал stream и вернул обычный JSON, ответ разбирается как в Chat.
func (c *Client) ChatStream(ctx context.Context, messages []Message, opts ChatOptions, onDelta func(StreamDelta)) (*ChatResponse, error) {
	if c.provider() == "anthropic" {
		return c.chatAnthropicStream(ctx, messages, opts, onDelta)
	}
	return c.chatOpenAIStream(ctx, messages, opts, onDelta)
}

const maxStreamLineBytes = 8 << 20

// readStreamLine читает строку потокового ответа с ограничением длины.
func readStreamLine(r *bufio.Reader, max int) (string, error) {
	var buf []byte
	for {
		frag, err := r.ReadSlice('\n')
		if len(buf)+len(frag) > max {
			return "", fmt.Errorf("LLM: строка ответа превышает %d байт", max)
		}
		buf = append(buf, frag...)
		if err == bufio.ErrBufferFull {
			continue
		}
		if err != nil {
			if err == io.EOF && len(buf) > 0 {
				return string(buf), nil
			}
			return "", err
		}
		return string(buf), nil
	}
}

// scanStream читает SSE-ответ построчно (данные — после "data:", [DONE] завершает поток).
// Если тело оказалось обычным JSON (провайдер проигнорировал stream), возвращает его без вызова onData.
// onData возвращает stop=true для немедленного завершения (например, Anthropic message_stop).
func (c *Client) scanStream(ctx, reqCtx context.Context, url string, body io.Reader, onData func(data string) (bool, error)) ([]byte, error) {
	r := bufio.NewReader(body)
	var first string
	for first == "" {
		line, err := readStreamLine(r, maxStreamLineBytes)
		if err != nil {
			if err == io.EOF {
				return nil, nil
			}
			return nil, c.requestError(ctx, reqCtx, url, err, c.timeout(), true)
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, ":") {
			continue
		}
		first = line
	}
	if strings.HasPrefix(strings.TrimSpace(first), "{") {
		remaining := maxResponseBodyBytes - int64(len(first))
		if remaining < 0 {
			remaining = 0
		}
		rest, truncated, err := readBodyLimited(r, remaining)
		if err != nil {
			return nil, c.requestError(ctx, reqCtx, url, err, c.timeout(), true)
		}
		if truncated {
			return nil, c.responseTooLargeError(url, maxResponseBodyBytes)
		}
		return append([]byte(first), rest...), nil
	}
	for line := first; ; {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "data:") {
			data := strings.TrimSpace(strings.TrimPrefix(trimmed, "data:"))
			if data == "[DONE]" {
				return nil, nil
			}
			if data != "" {
				stop, err := onData(data)
				if err != nil || stop {
					return nil, err
				}
			}
		}
		next, err := readStreamLine(r, maxStreamLineBytes)
		if err != nil {
			if err == io.EOF {
				return nil, nil
			}
			return nil, c.requestError(ctx, reqCtx, url, err, c.timeout(), true)
		}
		line = next
	}
}

// ---------- OpenAI-совместимый API ----------

// openAIMessage — сообщение для OpenAI-совместимого запроса: без внутренних полей
// (RawContent с Anthropic thinking-блоками, CreatedAt) — их нельзя отправлять в OpenAI API.
type openAIMessage struct {
	Role       string     `json:"role"`
	Content    any        `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	Name       string     `json:"name,omitempty"`
	// ReasoningContent — только при EchoReasoningContent (DeepSeek thinking): указатель,
	// чтобы поле вообще отсутствовало, когда эхо выключено.
	ReasoningContent *string `json:"reasoning_content,omitempty"`
}

// toOpenAIMessagesEx конвертирует сообщения для OpenAI-совместимого запроса; echo=true включает
// эхо reasoning_content для DeepSeek thinking mode: assistant-сообщения несут сохранённый текст
// или "" (если reasoning не сохранялся) — поле присутствует у всех assistant; прочие роли без поля.
func toOpenAIMessagesEx(messages []Message, echo bool) []openAIMessage {
	out := make([]openAIMessage, 0, len(messages))
	for _, msg := range messages {
		var content any = msg.Content
		if len(msg.Images) > 0 {
			parts := make([]any, 0, len(msg.Images)+1)
			if msg.Content != "" {
				parts = append(parts, map[string]any{"type": "text", "text": msg.Content})
			}
			for _, img := range msg.Images {
				parts = append(parts, map[string]any{
					"type":      "image_url",
					"image_url": map[string]any{"url": "data:" + img.MediaType + ";base64," + img.Data},
				})
			}
			content = parts
		}
		var rc *string
		if echo && msg.Role == "assistant" {
			v := msg.ReasoningContent
			rc = &v
		}
		out = append(out, openAIMessage{
			Role:             msg.Role,
			Content:          content,
			ToolCalls:        msg.ToolCalls,
			ToolCallID:       msg.ToolCallID,
			Name:             msg.Name,
			ReasoningContent: rc,
		})
	}
	return out
}

type openAIStreamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type openAIRequest struct {
	Model               string               `json:"model"`
	Messages            []openAIMessage      `json:"messages"`
	Stream              bool                 `json:"stream"`
	StreamOptions       *openAIStreamOptions `json:"stream_options,omitempty"`
	Tools               []ToolDefinition     `json:"tools,omitempty"`
	ToolChoice          string               `json:"tool_choice,omitempty"`
	Temperature         *float64             `json:"temperature,omitempty"`
	ReasoningEffort     string               `json:"reasoning_effort,omitempty"`
	MaxTokens           *int                 `json:"max_tokens,omitempty"`
	MaxCompletionTokens *int                 `json:"max_completion_tokens,omitempty"`
}

const (
	maxTokensFieldMaxTokens     = "max_tokens"
	maxTokensFieldMaxCompletion = "max_completion_tokens"
)

// maxTokensFieldForModel выбирает поле лимита ответа: явный MaxTokensField, иначе авто —
// официальный OpenAI с reasoning-моделями (o1/o3/o4/gpt-5/gpt-6) требует max_completion_tokens,
// остальные OpenAI-совместимые — max_tokens.
func (c *Client) maxTokensFieldForModel(model string) string {
	switch strings.TrimSpace(c.MaxTokensField) {
	case maxTokensFieldMaxTokens:
		return maxTokensFieldMaxTokens
	case maxTokensFieldMaxCompletion:
		return maxTokensFieldMaxCompletion
	}
	if strings.Contains(strings.ToLower(c.BaseURL), "api.openai.com") {
		m := strings.ToLower(strings.TrimSpace(model))
		for _, prefix := range []string{"o1", "o3", "o4", "gpt-5", "gpt-6"} {
			if strings.HasPrefix(m, prefix) {
				return maxTokensFieldMaxCompletion
			}
		}
	}
	return maxTokensFieldMaxTokens
}

// effectiveReasoningEffort применяет DisableReasoningEffort и ReasoningEffortMap
// ("" в значении карты — не отправлять; ключа нет — уровень как есть).
func (c *Client) effectiveReasoningEffort() string {
	if c.DisableReasoningEffort {
		return ""
	}
	eff := strings.TrimSpace(c.ReasoningEffort)
	if eff == "" {
		return ""
	}
	if c.ReasoningEffortMap != nil {
		if mapped, ok := c.ReasoningEffortMap[eff]; ok {
			return strings.TrimSpace(mapped)
		}
	}
	return eff
}

func (c *Client) openAIRequestBody(messages []Message, opts ChatOptions, stream bool) ([]byte, error) {
	model := opts.Model
	if model == "" {
		model = c.Model
	}
	reqBody := openAIRequest{
		Model:           model,
		Messages:        toOpenAIMessagesEx(messages, c.EchoReasoningContent),
		Stream:          stream,
		Temperature:     opts.Temperature,
		ReasoningEffort: c.effectiveReasoningEffort(),
	}
	if stream {
		reqBody.StreamOptions = &openAIStreamOptions{IncludeUsage: true}
	}
	if c.OpenAIMaxTokens > 0 {
		v := c.OpenAIMaxTokens
		if c.maxTokensFieldForModel(model) == maxTokensFieldMaxCompletion {
			reqBody.MaxCompletionTokens = &v
		} else {
			reqBody.MaxTokens = &v
		}
	}
	if len(opts.Tools) > 0 {
		reqBody.Tools = opts.Tools
		reqBody.ToolChoice = "auto"
	}
	payload, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("LLM: не удалось собрать запрос: %w", err)
	}
	return payload, nil
}

// isSecretHeaderName — имя заголовка похоже на секрет (регистрируется для Redact).
func isSecretHeaderName(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	for _, marker := range []string{"authorization", "api-key", "apikey", "x-key", "token", "secret"} {
		if strings.Contains(n, marker) {
			return true
		}
	}
	return false
}

// applyExtraHeaders накладывает Client.Headers поверх стандартных заголовков:
// пустые имена, CRLF и пустые значения (в т.ч. {apiKey} при пустом ключе) пропускаются;
// секретные значения (имя похоже на секрет, длина >= 12) регистрируются для security.Redact.
func (c *Client) applyExtraHeaders(headers map[string]string) {
	for name, raw := range c.Headers {
		if strings.TrimSpace(name) == "" || strings.ContainsAny(name, "\r\n") {
			continue
		}
		val := raw
		if strings.Contains(raw, "{apiKey}") {
			if strings.TrimSpace(c.APIKey) == "" {
				continue // пустой ключ: шаблонный заголовок не отправляем вовсе (иначе ушёл бы "Bearer")
			}
			val = strings.ReplaceAll(raw, "{apiKey}", c.APIKey)
			if strings.TrimSpace(val) == "" {
				continue
			}
		}
		if strings.ContainsAny(val, "\r\n") {
			continue
		}
		headers[name] = val
		if isSecretHeaderName(name) && len(val) >= 12 {
			security.RegisterSecret(val)
		}
	}
}

func (c *Client) openAIHeaders() map[string]string {
	headers := map[string]string{"Content-Type": "application/json"}
	if strings.TrimSpace(c.APIKey) != "" {
		headers["Authorization"] = "Bearer " + c.APIKey
	}
	c.applyExtraHeaders(headers)
	return headers
}

func (c *Client) chatOpenAI(ctx context.Context, messages []Message, opts ChatOptions) (*ChatResponse, error) {
	payload, err := c.openAIRequestBody(messages, opts, false)
	if err != nil {
		return nil, err
	}
	status, text, finalURL, retryAfter, err := c.postJSONWithURL(ctx, Endpoint(c.BaseURL), c.openAIHeaders(), payload)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, apiError("openai", status, text, finalURL, retryAfter)
	}
	resp, err := parseOpenAIResponse(text)
	if err != nil {
		return nil, err
	}
	c.applyCostRates(resp.Usage)
	return resp, nil
}

func parseOpenAIResponse(text []byte) (*ChatResponse, error) {
	var data struct {
		Choices []struct {
			Message      json.RawMessage `json:"message"`
			FinishReason string          `json:"finish_reason"`
		} `json:"choices"`
		Usage json.RawMessage `json:"usage"`
	}
	if err := json.Unmarshal(text, &data); err != nil {
		return nil, fmt.Errorf("LLM: ответ не является JSON: %s", fsutil.HeadRunes(string(text), 200))
	}
	if len(data.Choices) == 0 || len(bytes.TrimSpace(data.Choices[0].Message)) == 0 || bytes.Equal(bytes.TrimSpace(data.Choices[0].Message), []byte("null")) {
		return nil, fmt.Errorf("LLM: в ответе нет choices[0].message: %s", fsutil.HeadRunes(string(text), 200))
	}
	var rawMsg Message
	if err := json.Unmarshal(data.Choices[0].Message, &rawMsg); err != nil {
		return nil, fmt.Errorf("LLM: некорректное choices[0].message: %w", err)
	}

	toolCalls := normalizeToolCalls(rawMsg.ToolCalls)
	message := Message{Role: "assistant", Content: rawMsg.Content, ReasoningContent: rawMsg.ReasoningContent}
	if len(toolCalls) > 0 {
		message.ToolCalls = toolCalls
	}
	return &ChatResponse{
		Message:      message,
		FinishReason: data.Choices[0].FinishReason,
		Usage:        parseOpenAIUsage(data.Usage),
	}, nil
}

type openAIStreamToolCall struct {
	id        string
	typ       string
	name      strings.Builder
	arguments strings.Builder
}

func (c *Client) chatOpenAIStream(ctx context.Context, messages []Message, opts ChatOptions, onDelta func(StreamDelta)) (*ChatResponse, error) {
	payload, err := c.openAIRequestBody(messages, opts, true)
	if err != nil {
		return nil, err
	}
	url := Endpoint(c.BaseURL)
	resp, reqCtx, cancel, err := c.doPost(ctx, url, c.openAIHeaders(), payload)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer resp.Body.Close()
	finalURL := requestURL(resp, url)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		text, _, readErr := readBodyLimited(resp.Body, maxErrorBodyBytes)
		if readErr != nil {
			return nil, c.requestError(ctx, reqCtx, finalURL, readErr, c.timeout(), true)
		}
		return nil, apiError("openai", resp.StatusCode, text, finalURL, resp.Header.Get("Retry-After"))
	}

	var (
		full         strings.Builder
		reasoning    strings.Builder
		toolCalls    = map[int]*openAIStreamToolCall{}
		finishReason string
		usage        *Usage
		chunks       int
	)
	plain, err := c.scanStream(ctx, reqCtx, finalURL, resp.Body, func(data string) (bool, error) {
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
					ToolCalls        []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Type     string `json:"type"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
				FinishReason string `json:"finish_reason"`
			} `json:"choices"`
			Usage json.RawMessage `json:"usage"`
			Error json.RawMessage `json:"error"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return false, fmt.Errorf("LLM: некорректный SSE-чанк: %s", fsutil.HeadRunes(data, 200))
		}
		chunks++
		// Некоторые OpenAI-совместимые шлюзы присылают ошибку чанком при HTTP 200.
		if trimmed := bytes.TrimSpace(chunk.Error); len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
			detail := security.MaskURLs(security.Redact(extractErrorMessage(data)))
			if detail == "" {
				detail = "пустой ответ"
			}
			return false, fmt.Errorf("LLM: ошибка потока: %s", detail)
		}
		if len(chunk.Choices) > 0 {
			choice := chunk.Choices[0]
			if choice.Delta.Content != "" {
				full.WriteString(choice.Delta.Content)
				if onDelta != nil {
					onDelta(StreamDelta{Type: "text_delta", Text: choice.Delta.Content})
				}
			}
			// reasoning_content (DeepSeek thinking) копится, но не стримится пользователю.
			if choice.Delta.ReasoningContent != "" {
				reasoning.WriteString(choice.Delta.ReasoningContent)
			}
			for _, tc := range choice.Delta.ToolCalls {
				entry := toolCalls[tc.Index]
				if entry == nil {
					entry = &openAIStreamToolCall{}
					toolCalls[tc.Index] = entry
				}
				if tc.ID != "" {
					entry.id = tc.ID
				}
				if tc.Type != "" {
					entry.typ = tc.Type
				}
				entry.name.WriteString(tc.Function.Name)
				entry.arguments.WriteString(tc.Function.Arguments)
			}
			if choice.FinishReason != "" {
				finishReason = choice.FinishReason
			}
		}
		// usage может прийти в финальном чанке с пустым choices.
		if u := parseOpenAIUsage(chunk.Usage); u != nil {
			usage = u
		}
		return false, nil
	})
	if err != nil {
		return nil, err
	}
	if plain != nil {
		resp, err := parseOpenAIResponse(plain)
		if err != nil {
			return nil, err
		}
		c.applyCostRates(resp.Usage)
		return resp, nil
	}
	if chunks == 0 {
		return nil, errors.New("LLM: пустой поток ответа")
	}

	var calls []ToolCall
	if len(toolCalls) > 0 {
		indices := make([]int, 0, len(toolCalls))
		for idx := range toolCalls {
			indices = append(indices, idx)
		}
		sort.Ints(indices)
		for _, idx := range indices {
			entry := toolCalls[idx]
			calls = append(calls, ToolCall{
				ID:       entry.id,
				Type:     entry.typ,
				Function: FunctionCall{Name: entry.name.String(), Arguments: entry.arguments.String()},
			})
		}
	}
	calls = normalizeToolCalls(calls)
	message := Message{Role: "assistant", Content: full.String()}
	if s := reasoning.String(); s != "" {
		message.ReasoningContent = s
	}
	if len(calls) > 0 {
		message.ToolCalls = calls
	}
	c.applyCostRates(usage)
	return &ChatResponse{Message: message, FinishReason: finishReason, Usage: usage}, nil
}

// applyCostRates локально считает Usage.CostUSD по CostRates (USD за 1 млн токенов),
// если провайдер свою цену не вернул (u.CostUSD == 0) и тарифы заданы. Идемпотентно.
func (c *Client) applyCostRates(u *Usage) {
	if u == nil || u.CostUSD != 0 {
		return
	}
	r := c.CostRates
	if r.Input <= 0 && r.Output <= 0 && r.CacheRead <= 0 && r.CacheWrite <= 0 {
		return
	}
	prompt := u.PromptTokens
	if prompt < 0 {
		prompt = 0
	}
	completion := u.CompletionTokens
	if completion < 0 {
		completion = 0
	}
	cacheRead := u.CacheReadInputTokens
	if cacheRead < 0 {
		cacheRead = 0
	}
	cacheWrite := u.CacheCreationInputTokens
	if cacheWrite < 0 {
		cacheWrite = 0
	}
	uncached := prompt - cacheRead - cacheWrite
	if uncached < 0 {
		uncached = 0
	}
	crRate := r.CacheRead
	if crRate <= 0 {
		crRate = r.Input
	}
	cwRate := r.CacheWrite
	if cwRate <= 0 {
		cwRate = r.Input
	}
	u.CostUSD = float64(uncached)*r.Input/1e6 +
		float64(cacheRead)*crRate/1e6 +
		float64(cacheWrite)*cwRate/1e6 +
		float64(completion)*r.Output/1e6
}

// parseOpenAIUsage разбирает usage OpenAI-совместимых API, включая reasoning tokens и cache-поля.
func parseOpenAIUsage(raw json.RawMessage) *Usage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	var u struct {
		PromptTokens            int `json:"prompt_tokens"`
		CompletionTokens        int `json:"completion_tokens"`
		TotalTokens             int `json:"total_tokens"`
		ReasoningTokens         int `json:"reasoning_tokens"`
		CompletionTokensDetails *struct {
			ReasoningTokens int `json:"reasoning_tokens"`
		} `json:"completion_tokens_details"`
		PromptTokensDetails *struct {
			CachedTokens int `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
		// DeepSeek: prompt_cache_hit_tokens/prompt_cache_miss_tokens вместо cached_tokens.
		PromptCacheHitTokens  int             `json:"prompt_cache_hit_tokens"`
		PromptCacheMissTokens int             `json:"prompt_cache_miss_tokens"`
		Cost                  json.RawMessage `json:"cost"`
		TotalCost             json.RawMessage `json:"total_cost"`
	}
	if err := json.Unmarshal(trimmed, &u); err != nil {
		return nil
	}
	usage := &Usage{
		PromptTokens:     u.PromptTokens,
		CompletionTokens: u.CompletionTokens,
		TotalTokens:      u.TotalTokens,
		ReasoningTokens:  u.ReasoningTokens,
	}
	if u.CompletionTokensDetails != nil && u.CompletionTokensDetails.ReasoningTokens > 0 {
		usage.ReasoningTokens = u.CompletionTokensDetails.ReasoningTokens
	}
	if u.PromptTokensDetails != nil && u.PromptTokensDetails.CachedTokens > 0 {
		usage.CacheReadInputTokens = u.PromptTokensDetails.CachedTokens
	} else if u.PromptCacheHitTokens > 0 {
		usage.CacheReadInputTokens = u.PromptCacheHitTokens
	}
	if usage.PromptTokens == 0 && (u.PromptCacheHitTokens > 0 || u.PromptCacheMissTokens > 0) {
		usage.PromptTokens = u.PromptCacheHitTokens + u.PromptCacheMissTokens
	}
	if usage.TotalTokens == 0 {
		usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
	}
	// Цена: OpenRouter-совместимые шлюзы отдают usage.cost, некоторые — usage.total_cost.
	if cost := parseUsageFloat(u.Cost); cost > 0 {
		usage.CostUSD = cost
	} else {
		usage.CostUSD = parseUsageFloat(u.TotalCost)
	}
	return usage
}

// parseUsageFloat — число из JSON (нечисловое/отсутствующее → 0).
func parseUsageFloat(raw json.RawMessage) float64 {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return 0
	}
	var v float64
	if err := json.Unmarshal(trimmed, &v); err != nil || v < 0 {
		return 0
	}
	return v
}

// normalizeToolCalls проставляет уникальные fallback-id вызовам без id (или с дублирующимися id).
func normalizeToolCalls(calls []ToolCall) []ToolCall {
	if len(calls) == 0 {
		return nil
	}
	used := map[string]struct{}{}
	out := make([]ToolCall, 0, len(calls))
	for _, call := range calls {
		id := strings.TrimSpace(call.ID)
		if id == "" {
			for {
				id = "call_" + fsutil.RandomHex(16)
				if _, exists := used[id]; !exists {
					break
				}
			}
		} else if _, exists := used[id]; exists {
			for {
				candidate := "call_" + fsutil.RandomHex(16)
				if _, exists := used[candidate]; !exists {
					id = candidate
					break
				}
			}
		}
		used[id] = struct{}{}
		typ := call.Type
		if typ == "" {
			typ = "function"
		}
		out = append(out, ToolCall{
			ID:       id,
			Type:     typ,
			Function: FunctionCall{Name: call.Function.Name, Arguments: call.Function.Arguments},
		})
	}
	return out
}

// ---------- Anthropic Messages API ----------

// anthropicThinkingBudget — бюджет thinking-токенов по reasoning effort (0 = thinking не включён).
func anthropicThinkingBudget(effort string) int {
	switch strings.ToLower(strings.TrimSpace(effort)) {
	case "minimal":
		return 1024 // Anthropic Messages API требует budget_tokens >= 1024
	case "low":
		return 1024
	case "medium":
		return 4096
	case "high":
		return 8192
	case "xhigh":
		return 16384
	case "max":
		return 32768
	}
	return 0
}

// anthropicTokenPlan планирует согласованную пару (max_tokens, thinking budget) с учётом
// лимита вывода модели limit (0 — неизвестен). При включённом thinking на ответ остаётся
// резерв (цель — не меньше minAnswerReserve, минимум — answerFloor; в крайнем случае —
// minThinking), а при нехватке места thinking отключается (budget = 0). Без thinking
// max_tokens просто клампится по limit (probe MaxTokens: 8 сохраняется).
func anthropicTokenPlan(configured, budget, limit int) (int, int) {
	const (
		minAnswerReserve = 8192
		answerFloor      = 4096
		minThinking      = 1024
	)
	mt := configured
	if mt <= 0 {
		mt = DefaultMaxTokens
	}
	if budget <= 0 {
		if limit > 0 && mt > limit {
			mt = limit
		}
		return mt, 0
	}
	total := mt
	if total < budget+minAnswerReserve {
		total = budget + minAnswerReserve
	}
	if limit > 0 && total > limit {
		total = limit
	}
	maxBudget := total - answerFloor
	if maxBudget < minThinking {
		maxBudget = total - minThinking
	}
	if maxBudget < minThinking {
		return total, 0
	}
	if budget > maxBudget {
		budget = maxBudget
	}
	return total, budget
}

func compactJSONOr(raw json.RawMessage, fallback string) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return fallback
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, trimmed); err != nil {
		return fallback
	}
	return buf.String()
}

// buildAnthropicMessages превращает нашу историю сообщений в messages Антропика:
// system выносится отдельно, assistant — content-блоки (thinking-блоки из RawContent как есть + text + tool_use),
// tool-результаты — user-сообщение с блоками tool_result (несколько подряд склеиваются в одно сообщение).
func buildAnthropicMessages(messages []Message) ([]map[string]any, string) {
	out := make([]map[string]any, 0, len(messages))
	systemParts := []string{}
	lastWasToolResults := false
	for _, msg := range messages {
		switch msg.Role {
		case "system":
			if msg.Content != "" {
				systemParts = append(systemParts, msg.Content)
			}
		case "assistant":
			lastWasToolResults = false
			blocks := make([]any, 0, 2+len(msg.ToolCalls))
			if len(bytes.TrimSpace(msg.RawContent)) > 0 {
				var rawBlocks []json.RawMessage
				if err := json.Unmarshal(msg.RawContent, &rawBlocks); err == nil {
					for _, raw := range rawBlocks {
						blocks = append(blocks, raw)
					}
				}
			}
			if msg.Content != "" {
				blocks = append(blocks, map[string]any{"type": "text", "text": msg.Content})
			}
			for _, call := range msg.ToolCalls {
				input := json.RawMessage(call.Function.Arguments)
				if compactJSONOr(input, "") == "" {
					input = json.RawMessage(`{}`)
				}
				blocks = append(blocks, map[string]any{
					"type":  "tool_use",
					"id":    call.ID,
					"name":  call.Function.Name,
					"input": input,
				})
			}
			if len(blocks) == 0 {
				blocks = append(blocks, map[string]any{"type": "text", "text": ""})
			}
			out = append(out, map[string]any{"role": "assistant", "content": blocks})
		case "tool":
			block := map[string]any{
				"type":        "tool_result",
				"tool_use_id": msg.ToolCallID,
				"content":     msg.Content,
			}
			if lastWasToolResults && len(out) > 0 {
				prev := out[len(out)-1]
				if prevBlocks, ok := prev["content"].([]any); ok {
					prev["content"] = append(prevBlocks, block)
					continue
				}
			}
			out = append(out, map[string]any{"role": "user", "content": []any{block}})
			lastWasToolResults = true
		default: // user и неизвестные
			lastWasToolResults = false
			if len(msg.Images) > 0 {
				blocks := make([]any, 0, len(msg.Images)+1)
				for _, img := range msg.Images {
					blocks = append(blocks, map[string]any{
						"type": "image",
						"source": map[string]any{
							"type":       "base64",
							"media_type": img.MediaType,
							"data":       img.Data,
						},
					})
				}
				if msg.Content != "" {
					blocks = append(blocks, map[string]any{"type": "text", "text": msg.Content})
				}
				out = append(out, map[string]any{"role": "user", "content": blocks})
				continue
			}
			out = append(out, map[string]any{"role": "user", "content": msg.Content})
		}
	}
	return out, strings.Join(systemParts, "\n\n")
}

type anthropicUsage struct {
	InputTokens              int `json:"input_tokens"`
	OutputTokens             int `json:"output_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
}

func (u *anthropicUsage) toUsage() *Usage {
	if u == nil {
		return nil
	}
	promptTokens := u.InputTokens + u.CacheCreationInputTokens + u.CacheReadInputTokens
	completionTokens := u.OutputTokens
	return &Usage{
		PromptTokens:             promptTokens,
		CompletionTokens:         completionTokens,
		TotalTokens:              promptTokens + completionTokens,
		CacheCreationInputTokens: u.CacheCreationInputTokens,
		CacheReadInputTokens:     u.CacheReadInputTokens,
	}
}

// anthropicToolArguments готовит Arguments вызова из input Anthropic: пустой/null → "{}",
// валидный JSON → компактный, невалидный (обрезанный по max_tokens partial_json) → как есть,
// чтобы parseToolArgs его отверг и тул не исполнился.
func anthropicToolArguments(input json.RawMessage) string {
	trimmed := bytes.TrimSpace(input)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "{}"
	}
	if !json.Valid(trimmed) {
		return string(trimmed)
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, trimmed); err != nil {
		return string(trimmed)
	}
	return buf.String()
}

func anthropicToolCall(id, name string, input json.RawMessage, usedIDs map[string]bool) ToolCall {
	id = strings.TrimSpace(id)
	if id == "" || usedIDs[id] {
		for {
			id = "toolu_" + fsutil.RandomHex(12)
			if !usedIDs[id] {
				break
			}
		}
	}
	usedIDs[id] = true
	return ToolCall{
		ID:   id,
		Type: "function",
		Function: FunctionCall{
			Name:      name,
			Arguments: anthropicToolArguments(input),
		},
	}
}

func setRawThinking(message *Message, thinkingRaw []json.RawMessage) {
	if len(thinkingRaw) == 0 {
		return
	}
	// Сырые thinking/redacted_thinking блоки (с signature) возвращаем в историю как есть.
	if rawJoined, err := json.Marshal(thinkingRaw); err == nil {
		message.RawContent = rawJoined
	}
}

// ephemeralCacheControl — маркер prompt caching Anthropic.
func ephemeralCacheControl() map[string]any {
	return map[string]any{"type": "ephemeral"}
}

// markAnthropicLastMessageCache ставит cache_control на последний подходящий блок последнего
// user-сообщения (типы text/image/tool_result; никогда — thinking/redacted_thinking/tool_use).
func markAnthropicLastMessageCache(anthMessages []map[string]any) {
	if len(anthMessages) == 0 {
		return
	}
	last := anthMessages[len(anthMessages)-1]
	if last["role"] != "user" {
		return
	}
	switch content := last["content"].(type) {
	case string:
		if content == "" {
			return
		}
		last["content"] = []any{map[string]any{"type": "text", "text": content, "cache_control": ephemeralCacheControl()}}
	case []any:
		for i := len(content) - 1; i >= 0; i-- {
			block, ok := content[i].(map[string]any)
			if !ok {
				continue
			}
			typ, _ := block["type"].(string)
			if typ == "text" || typ == "image" || typ == "tool_result" {
				block["cache_control"] = ephemeralCacheControl()
				return
			}
		}
	}
}

func (c *Client) anthropicPayload(messages []Message, opts ChatOptions, stream bool) ([]byte, error) {
	model := opts.Model
	if model == "" {
		model = c.Model
	}
	budget := 0
	if !c.DisableReasoningEffort {
		budget = anthropicThinkingBudget(c.ReasoningEffort)
	}
	maxTokens, budget := anthropicTokenPlan(c.MaxTokens, budget, c.MaxTokensLimit)
	anthMessages, system := buildAnthropicMessages(messages)
	if c.PromptCaching {
		markAnthropicLastMessageCache(anthMessages)
	}
	body := map[string]any{
		"model":      model,
		"max_tokens": maxTokens,
		"messages":   anthMessages,
	}
	if stream {
		body["stream"] = true
	}
	if system != "" {
		if c.PromptCaching {
			body["system"] = []map[string]any{{"type": "text", "text": system, "cache_control": ephemeralCacheControl()}}
		} else {
			body["system"] = system
		}
	}
	if len(opts.Tools) > 0 {
		tools := make([]map[string]any, 0, len(opts.Tools))
		for _, def := range opts.Tools {
			schema := json.RawMessage(def.Function.Parameters)
			if len(bytes.TrimSpace(schema)) == 0 {
				schema = json.RawMessage(`{"type":"object","properties":{}}`)
			}
			tools = append(tools, map[string]any{
				"name":         def.Function.Name,
				"description":  def.Function.Description,
				"input_schema": schema,
			})
		}
		if c.PromptCaching && len(tools) > 0 {
			tools[len(tools)-1]["cache_control"] = ephemeralCacheControl()
		}
		body["tools"] = tools
	}
	if budget > 0 {
		body["thinking"] = map[string]any{"type": "enabled", "budget_tokens": budget}
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("LLM: не удалось собрать запрос: %w", err)
	}
	return payload, nil
}

func (c *Client) anthropicHeaders() map[string]string {
	headers := map[string]string{
		"Content-Type":      "application/json",
		"anthropic-version": AnthropicVersion,
	}
	if strings.TrimSpace(c.APIKey) != "" {
		if c.BearerAuth {
			headers["Authorization"] = "Bearer " + c.APIKey
		} else {
			headers["x-api-key"] = c.APIKey
		}
	}
	c.applyExtraHeaders(headers)
	return headers
}

func (c *Client) chatAnthropic(ctx context.Context, messages []Message, opts ChatOptions) (*ChatResponse, error) {
	payload, err := c.anthropicPayload(messages, opts, false)
	if err != nil {
		return nil, err
	}
	status, text, finalURL, retryAfter, err := c.postJSONWithURL(ctx, AnthropicEndpoint(c.BaseURL), c.anthropicHeaders(), payload)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, apiError("anthropic", status, text, finalURL, retryAfter)
	}
	resp, err := parseAnthropicResponse(text)
	if err != nil {
		return nil, err
	}
	c.applyCostRates(resp.Usage)
	return resp, nil
}

func parseAnthropicResponse(text []byte) (*ChatResponse, error) {
	var data struct {
		Content    []json.RawMessage `json:"content"`
		StopReason string            `json:"stop_reason"`
		Usage      *anthropicUsage   `json:"usage"`
	}
	if err := json.Unmarshal(text, &data); err != nil {
		return nil, fmt.Errorf("LLM: ответ не является JSON: %s", fsutil.HeadRunes(string(text), 200))
	}
	if len(data.Content) == 0 && data.StopReason == "" {
		return nil, fmt.Errorf("LLM: в ответе нет content: %s", fsutil.HeadRunes(string(text), 200))
	}

	var (
		textBuilder strings.Builder
		toolCalls   []ToolCall
		thinkingRaw []json.RawMessage
		usedIDs     = map[string]bool{}
	)
	for _, rawBlock := range data.Content {
		var block struct {
			Type  string          `json:"type"`
			Text  string          `json:"text"`
			ID    string          `json:"id"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		}
		if err := json.Unmarshal(rawBlock, &block); err != nil {
			continue
		}
		switch block.Type {
		case "text":
			textBuilder.WriteString(block.Text)
		case "tool_use":
			toolCalls = append(toolCalls, anthropicToolCall(block.ID, block.Name, block.Input, usedIDs))
		case "thinking", "redacted_thinking":
			thinkingRaw = append(thinkingRaw, append(json.RawMessage(nil), rawBlock...))
		}
	}

	message := Message{Role: "assistant", Content: textBuilder.String()}
	if len(toolCalls) > 0 {
		message.ToolCalls = toolCalls
	}
	setRawThinking(&message, thinkingRaw)
	return &ChatResponse{
		Message:      message,
		FinishReason: data.StopReason,
		Usage:        data.Usage.toUsage(),
	}, nil
}

type anthropicStreamBlock struct {
	typ       string
	text      strings.Builder
	id        string
	name      string
	input     json.RawMessage
	partial   strings.Builder
	thinking  strings.Builder
	signature strings.Builder
	data      string
}

func (c *Client) chatAnthropicStream(ctx context.Context, messages []Message, opts ChatOptions, onDelta func(StreamDelta)) (*ChatResponse, error) {
	payload, err := c.anthropicPayload(messages, opts, true)
	if err != nil {
		return nil, err
	}
	url := AnthropicEndpoint(c.BaseURL)
	resp, reqCtx, cancel, err := c.doPost(ctx, url, c.anthropicHeaders(), payload)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer resp.Body.Close()
	finalURL := requestURL(resp, url)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		text, _, readErr := readBodyLimited(resp.Body, maxErrorBodyBytes)
		if readErr != nil {
			return nil, c.requestError(ctx, reqCtx, finalURL, readErr, c.timeout(), true)
		}
		return nil, apiError("anthropic", resp.StatusCode, text, finalURL, resp.Header.Get("Retry-After"))
	}

	var (
		blocks     = map[int]*anthropicStreamBlock{}
		usage      anthropicUsage
		hasUsage   bool
		stopReason string
		events     int
	)
	plain, err := c.scanStream(ctx, reqCtx, finalURL, resp.Body, func(data string) (bool, error) {
		var event struct {
			Type    string `json:"type"`
			Index   int    `json:"index"`
			Message struct {
				Usage *anthropicUsage `json:"usage"`
			} `json:"message"`
			ContentBlock json.RawMessage `json:"content_block"`
			Delta        struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				PartialJSON string `json:"partial_json"`
				Thinking    string `json:"thinking"`
				Signature   string `json:"signature"`
				StopReason  string `json:"stop_reason"`
			} `json:"delta"`
			Usage *anthropicUsage `json:"usage"`
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(data), &event); err != nil {
			return false, fmt.Errorf("LLM: некорректный SSE-чанк: %s", fsutil.HeadRunes(data, 200))
		}
		events++
		switch event.Type {
		case "message_start":
			if event.Message.Usage != nil {
				usage = *event.Message.Usage
				hasUsage = true
			}
		case "content_block_start":
			var cb struct {
				Type      string          `json:"type"`
				Text      string          `json:"text"`
				ID        string          `json:"id"`
				Name      string          `json:"name"`
				Input     json.RawMessage `json:"input"`
				Thinking  string          `json:"thinking"`
				Signature string          `json:"signature"`
				Data      string          `json:"data"`
			}
			_ = json.Unmarshal(event.ContentBlock, &cb)
			block := &anthropicStreamBlock{typ: cb.Type, id: cb.ID, name: cb.Name, input: cb.Input, data: cb.Data}
			block.text.WriteString(cb.Text)
			block.thinking.WriteString(cb.Thinking)
			block.signature.WriteString(cb.Signature)
			blocks[event.Index] = block
			if cb.Type == "text" && cb.Text != "" && onDelta != nil {
				onDelta(StreamDelta{Type: "text_delta", Text: cb.Text})
			}
		case "content_block_delta":
			delta := event.Delta
			block := blocks[event.Index]
			if block == nil {
				block = &anthropicStreamBlock{}
				blocks[event.Index] = block
			}
			if block.typ == "" {
				switch delta.Type {
				case "text_delta":
					block.typ = "text"
				case "input_json_delta":
					block.typ = "tool_use"
				case "thinking_delta", "signature_delta":
					block.typ = "thinking"
				}
			}
			switch delta.Type {
			case "text_delta":
				block.text.WriteString(delta.Text)
				if delta.Text != "" && onDelta != nil {
					onDelta(StreamDelta{Type: "text_delta", Text: delta.Text})
				}
			case "input_json_delta":
				block.partial.WriteString(delta.PartialJSON)
			case "thinking_delta":
				block.thinking.WriteString(delta.Thinking)
			case "signature_delta":
				block.signature.WriteString(delta.Signature)
			}
		case "content_block_stop":
			// блок уже накоплен
		case "message_delta":
			if event.Delta.StopReason != "" {
				stopReason = event.Delta.StopReason
			}
			if event.Usage != nil {
				if event.Usage.OutputTokens > 0 {
					usage.OutputTokens = event.Usage.OutputTokens
				}
				if event.Usage.InputTokens > 0 {
					usage.InputTokens = event.Usage.InputTokens
				}
				if event.Usage.CacheCreationInputTokens > 0 {
					usage.CacheCreationInputTokens = event.Usage.CacheCreationInputTokens
				}
				if event.Usage.CacheReadInputTokens > 0 {
					usage.CacheReadInputTokens = event.Usage.CacheReadInputTokens
				}
				hasUsage = true
			}
		case "message_stop":
			return true, nil
		case "error":
			msg := event.Error.Message
			if msg == "" {
				msg = extractErrorMessage(data)
			}
			return false, fmt.Errorf("LLM: ошибка потока Anthropic: %s", security.Redact(msg))
		}
		return false, nil
	})
	if err != nil {
		return nil, err
	}
	if plain != nil {
		resp, err := parseAnthropicResponse(plain)
		if err != nil {
			return nil, err
		}
		c.applyCostRates(resp.Usage)
		return resp, nil
	}
	if events == 0 {
		return nil, errors.New("LLM: пустой поток ответа")
	}

	indices := make([]int, 0, len(blocks))
	for idx := range blocks {
		indices = append(indices, idx)
	}
	sort.Ints(indices)
	var (
		textBuilder strings.Builder
		toolCalls   []ToolCall
		thinkingRaw []json.RawMessage
		usedIDs     = map[string]bool{}
	)
	for _, idx := range indices {
		block := blocks[idx]
		switch block.typ {
		case "text":
			textBuilder.WriteString(block.text.String())
		case "tool_use":
			input := json.RawMessage(block.partial.String())
			if len(bytes.TrimSpace(input)) == 0 || bytes.Equal(bytes.TrimSpace(input), []byte("null")) {
				input = block.input
			}
			toolCalls = append(toolCalls, anthropicToolCall(block.id, block.name, input, usedIDs))
		case "thinking":
			if raw, err := json.Marshal(struct {
				Type      string `json:"type"`
				Thinking  string `json:"thinking"`
				Signature string `json:"signature"`
			}{Type: "thinking", Thinking: block.thinking.String(), Signature: block.signature.String()}); err == nil {
				thinkingRaw = append(thinkingRaw, raw)
			}
		case "redacted_thinking":
			if raw, err := json.Marshal(struct {
				Type string `json:"type"`
				Data string `json:"data"`
			}{Type: "redacted_thinking", Data: block.data}); err == nil {
				thinkingRaw = append(thinkingRaw, raw)
			}
		}
	}
	message := Message{Role: "assistant", Content: textBuilder.String()}
	if len(toolCalls) > 0 {
		message.ToolCalls = toolCalls
	}
	setRawThinking(&message, thinkingRaw)
	var finalUsage *Usage
	if hasUsage {
		finalUsage = usage.toUsage()
		c.applyCostRates(finalUsage)
	}
	return &ChatResponse{
		Message:      message,
		FinishReason: stopReason,
		Usage:        finalUsage,
	}, nil
}

func extractErrorMessage(text string) string {
	var data struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
	}
	if err := json.Unmarshal([]byte(text), &data); err == nil {
		trimmed := bytes.TrimSpace(data.Error)
		if len(trimmed) > 0 && trimmed[0] == '"' {
			var s string
			if json.Unmarshal(trimmed, &s) == nil {
				return s
			}
		}
		var nested struct {
			Message string `json:"message"`
		}
		if len(trimmed) > 0 && json.Unmarshal(trimmed, &nested) == nil && nested.Message != "" {
			return nested.Message
		}
		if data.Message != "" {
			return data.Message
		}
	}
	return fsutil.HeadRunes(strings.TrimSpace(text), 500)
}
