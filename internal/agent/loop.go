package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"regexp"
	"strings"
	"sync"
	"time"

	"ares/internal/i18n"
	"ares/internal/llm"
	"ares/internal/security"
	"ares/internal/tools"
)

// LlmLike — то, что нужно циклу от LLM-клиента (реальный llm.Client или fake в тестах).
type LlmLike interface {
	Chat(ctx context.Context, messages []llm.Message, opts llm.ChatOptions) (*llm.ChatResponse, error)
}

// streamingLLM — необязательная потоковая часть LLM-клиента.
type streamingLLM interface {
	ChatStream(ctx context.Context, messages []llm.Message, opts llm.ChatOptions, onDelta func(llm.StreamDelta)) (*llm.ChatResponse, error)
}

// StopReason — причина остановки цикла.
type StopReason string

const (
	StopFinal    StopReason = "final"
	StopMaxSteps StopReason = "max_steps"
	StopBudget   StopReason = "budget"
)

// Типы событий цикла агента.
const (
	EventAssistantText  = "assistant_text"
	EventAssistantDelta = "assistant_delta"
	EventToolStart      = "tool_start"
	EventToolResult     = "tool_result"
	EventSubagentStart  = "subagent_start"
	EventSubagentEnd    = "subagent_end"
	EventRetry          = "retry"
	EventFallback       = "fallback"
	EventFileDiff       = "file_diff"
	EventDone           = "done"
	EventError          = "error"
)

// FallbackLLM — запасной LLM-клиент и метаданные для переключения при сбое основного провайдера.
type FallbackLLM struct {
	Provider        string // тип API ("openai"/"anthropic") для usage
	Model           string
	ReasoningEffort string
	Label           string // безопасная метка "preset/model" для события (без ключа/URL секретов)
	LLM             LlmLike
}

// AgentEvent — событие цикла агента для CLI/TUI/web.
// Role — роль, внутри которой произошло событие (у событий субагента — роль субагента;
// subagent_start/end испускает родитель).
type AgentEvent struct {
	Type string   `json:"type"`
	Role RoleName `json:"role"`

	// assistant_text
	Text string `json:"text,omitempty"`
	// tool_start / tool_result
	CallID    string `json:"call_id,omitempty"`
	Name      string `json:"name,omitempty"`
	Arguments any    `json:"arguments,omitempty"`
	Result    string `json:"result,omitempty"`
	// tool_result: длительность исполнения инструмента (мс; 0 — не исполнялся)
	DurationMs int64 `json:"duration_ms,omitempty"`
	// subagent_start / subagent_end
	Agent           RoleName `json:"agent,omitempty"`
	Description     string   `json:"description,omitempty"`
	SessionID       string   `json:"session_id,omitempty"`
	ParentSessionID string   `json:"parent_session_id,omitempty"`
	OK              bool     `json:"ok,omitempty"`
	// retry: номер повтора (1-based; для overflow/length-восстановления — 1)
	Attempt int `json:"attempt,omitempty"`
	// done
	Steps      int        `json:"steps,omitempty"`
	StopReason StopReason `json:"stop_reason,omitempty"`
	// error / retry / subagent_end.error
	Message string `json:"message,omitempty"`
	Error   string `json:"error,omitempty"`
}

// ToolCallInfo — сведения о вызове инструмента для хуков.
type ToolCallInfo struct {
	ID        string
	Name      string
	Arguments string         // сырой JSON аргументов от модели
	Parsed    map[string]any // nil, если аргументы не разобрались
}

// BeforeToolCallFunc вызывается в preflight (последовательно, до старта любого тула батча)
// после валидации аргументов и до выполнения тула.
// block=true — тул не выполняется, результатом становится ошибка "Blocked: <reason>" (isError=true).
// terminate=true — подсказка завершить ход, если все результаты батча terminate.
// Паники хуков не перехватываются (в отличие от паник тулов в Registry.Execute).
type BeforeToolCallFunc func(ctx context.Context, call ToolCallInfo, tctx tools.ToolContext) (block bool, reason string, terminate bool)

// AfterToolCallFunc вызывается после выполнения тула до финального события результата.
// newResult заменяет результат (всегда, даже пустой), terminate — подсказка завершить ход.
// В параллельном режиме может вызываться одновременно из горутин — хук должен быть потокобезопасным.
// isError определяется эвристикой по префиксу "Error:" результата (Registry.Execute кодирует ошибки
// тулов строкой "Error: ..."); хук не может изменить isError. Паники хуков не перехватываются.
type AfterToolCallFunc func(ctx context.Context, call ToolCallInfo, result string, isError bool) (newResult string, terminate bool)

// PrepareRequestFunc вызывается непосредственно перед каждым запросом к LLM текущего шага
// (после инъекции очередей); может вернуть новую историю сообщений (включая system) или ошибку.
// nil-слайс при nil-ошибке оставляет текущие сообщения.
type PrepareRequestFunc func(ctx context.Context, messages []llm.Message) ([]llm.Message, error)

// ToolResultSummary — итог одного тула батча для FinishTurn.
type ToolResultSummary struct {
	CallID  string
	Name    string
	Result  string
	IsError bool
}

// FinishTurnFunc вызывается после финализации ответа ассистента и всех результатов тулов этого хода,
// до планирования продолжения; action: "" (по умолчанию), "continue" (обеспечить ещё один запрос),
// "end" (завершить ход). Ход с terminate-all не вызывает FinishTurn (ранний останов прежний).
type FinishTurnFunc func(ctx context.Context, message llm.Message, toolResults []ToolResultSummary) (action string, err error)

// queueModeAll: режим очереди "all" (case-insensitive, trim); пусто/неизвестно → "one-at-a-time".
func queueModeAll(mode string) bool {
	return strings.EqualFold(strings.TrimSpace(mode), "all")
}

// RunAgentOptions — параметры запуска цикла.
type RunAgentOptions struct {
	Role RoleName
	// Lang — язык локализованных ошибок цикла ("en"/"ru"; пусто → i18n.Lang() из окружения).
	Lang         string
	LLM          LlmLike
	Registry     *tools.Registry
	Ctx          tools.ToolContext
	SystemPrompt string
	MaxSteps     int
	// MaxCostUSD — лимит суммарной стоимости хода в USD по данным Usage.CostUSD ответов LLM
	// (включая делегированных субагентов при общем ctx). 0 — без лимита.
	// При наследовании существующего трекера из ctx лимит уже созданного трекера сохраняется.
	MaxCostUSD float64
	// History — прошлые сообщения сессии (без system).
	History []llm.Message
	// Images — изображения первого user-сообщения этого запуска (не наследуются очередью).
	Images []llm.Image
	// SessionID/Provider/Model/ReasoningEffort — метаданные для usage-записи вызовов LLM.
	SessionID       string
	Provider        string
	Model           string
	ReasoningEffort string
	OnEvent         func(AgentEvent)
	// OnMessage — хук персистентности: вызывается для каждого нового сообщения (user/assistant/tool).
	OnMessage func(llm.Message) error
	// OnUsage — хук учёта usage: вызывается после каждого успешного вызова LLM (Kind="")
	// и каждого исполненного инструмента (Kind="tool", Tool, DurationMs).
	OnUsage func(llm.UsageRecord)
	// Fallbacks — запасные модели в порядке попыток (пусто — прежнее поведение).
	// Переключаются только при ошибках провайдера/ключа/модели (429/5xx/сеть/таймаут/401/403/404),
	// не при отмене ctx, не после дельт стрима и не при переполнении контекста.
	Fallbacks []FallbackLLM
	// MaxRetries — число повторных попыток LLM-вызова при временных ошибках (0 = без повторов).
	MaxRetries int
	// RetryDelay — базовая задержка перед повтором (по умолчанию 500ms; экспоненциально: RetryDelay*2^(retry-1)).
	RetryDelay time.Duration
	// RecoverOverflow — однократная попытка восстановления при переполнении контекста или ответе finish_reason "length"
	// без tool calls: возвращает новую историю сообщений (без system) для продолжения; nil history + nil err = просто
	// продолжить с текущими messages. Ошибка → восстановление не удалось.
	RecoverOverflow func(ctx context.Context) ([]llm.Message, error)
	// Queue — необязательная очередь steering/follow-up сообщений активного хода (nil — без очереди).
	Queue *MessageQueue
	// SteeringMode/FollowUpMode — режим опроса очередей: "one-at-a-time" (по умолчанию, пусто/неизвестно)
	// | "all" (забирать все ожидающие сообщения за один опрос).
	SteeringMode string
	FollowUpMode string
	// ToolExecution — режим выполнения батча инструментов: "parallel" (по умолчанию) | "sequential".
	ToolExecution string
	// ParallelSafeCall — опциональный предикат, разрешающий параллельное исполнение
	// конкретного вызова тула с ExecutionMode == "sequential" (например delegate на
	// read-only роль). Вызывается синхронно в горутине цикла до старта батча.
	// Nil — прежнее поведение (любой sequential тул делает батч последовательным).
	ParallelSafeCall func(call llm.ToolCall) bool
	// BeforeToolCall/AfterToolCall — хуки вызова инструмента (nil — без хука).
	BeforeToolCall BeforeToolCallFunc
	AfterToolCall  AfterToolCallFunc
	// PrepareRequest — хук перед каждым запросом LLM шага (nil — без хука).
	PrepareRequest PrepareRequestFunc
	// FinishTurn — хук после завершённого хода (nil — без хука).
	FinishTurn FinishTurnFunc
}

// usageTimeLayout — фиксированная ширина для лексикографической сортировки timestamp.
const usageTimeLayout = "2006-01-02T15:04:05.000000000Z"

// RunAgentResult — результат запуска цикла.
type RunAgentResult struct {
	// Messages — сообщения, добавленные этим запуском (user, assistant, tool...).
	Messages   []llm.Message
	StopReason StopReason
	Steps      int
}

// MakeSessionTitle делает заголовок новой сессии из первого сообщения пользователя.
func MakeSessionTitle(text string, maxLength int) string {
	if maxLength <= 0 {
		maxLength = 60
	}
	line := ""
	for _, raw := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		s := strings.TrimSpace(raw)
		s = titleQuoteRe.ReplaceAllString(s, "")
		s = titleHashRe.ReplaceAllString(s, "")
		// маркеры списка снимаем только вместе с пробелом, чтобы не портить «2+2=4» и «-5 градусов»
		s = titleListRe.ReplaceAllString(s, "")
		s = strings.TrimSpace(s)
		if s != "" {
			line = s
			break
		}
	}
	if line == "" {
		return "Новая сессия"
	}
	clean := strings.TrimSpace(titleSpaceRe.ReplaceAllString(line, " "))
	runes := []rune(clean)
	if len(runes) > maxLength {
		return strings.TrimRight(string(runes[:maxLength-1]), " ") + "…"
	}
	return clean
}

var (
	titleQuoteRe = regexp.MustCompile(`^>\s*`)
	titleHashRe  = regexp.MustCompile(`^#+\s*`)
	titleListRe  = regexp.MustCompile(`^(?:[-*+]|\d+[.)])\s+`)
	titleSpaceRe = regexp.MustCompile(`\s+`)
)

func parseToolArgs(raw string) (map[string]any, error) {
	if strings.TrimSpace(raw) == "" {
		return map[string]any{}, nil
	}
	var parsed any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return nil, fmt.Errorf("некорректный JSON аргументов: %v", err)
	}
	obj, ok := parsed.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("аргументы должны быть JSON-объектом")
	}
	return obj, nil
}

func redactToolCalls(calls []llm.ToolCall) []llm.ToolCall {
	out := make([]llm.ToolCall, 0, len(calls))
	for _, call := range calls {
		typ := call.Type
		if typ == "" {
			typ = "function"
		}
		out = append(out, llm.ToolCall{
			ID:   call.ID,
			Type: typ,
			Function: llm.FunctionCall{
				Name:      call.Function.Name,
				Arguments: security.Redact(call.Function.Arguments),
			},
		})
	}
	return out
}

// injectQueued добавляет непустые сообщения очереди как user-сообщения (с маскировкой секретов).
// Возвращает true, если было добавлено хотя бы одно сообщение.
func injectQueued(texts []string, push func(llm.Message) error) (bool, error) {
	injected := false
	for _, text := range texts {
		if strings.TrimSpace(text) == "" {
			continue
		}
		if err := push(llm.Message{Role: "user", Content: security.Redact(text)}); err != nil {
			return false, err
		}
		injected = true
	}
	return injected, nil
}

// toolCallAttempt — состояние одного вызова инструмента в батче (заполняется до/во время выполнения).
type toolCallAttempt struct {
	call       llm.ToolCall
	info       ToolCallInfo
	result     string
	executable bool
	isError    bool
	// terminate — OR подсказок BeforeToolCall и AfterToolCall (у parse error/unknown тула — false).
	terminate bool
}

// toolExecutionSequential: батч последовательный при глобальном режиме "sequential"
// (предикат не вызывается) или если хотя бы один вызов тула с ExecutionMode ==
// "sequential" не одобрен parallelSafe. Неизвестный тул не делает батч sequential.
func toolExecutionSequential(registry *tools.Registry, mode string, calls []llm.ToolCall, parallelSafe func(call llm.ToolCall) bool) bool {
	if strings.EqualFold(strings.TrimSpace(mode), "sequential") {
		return true
	}
	if registry == nil {
		return false
	}
	for _, call := range calls {
		tool, ok := registry.Get(call.Function.Name)
		if !ok || !strings.EqualFold(strings.TrimSpace(tool.ExecutionMode), "sequential") {
			continue
		}
		if parallelSafe == nil || !parallelSafe(call) {
			return true
		}
	}
	return false
}

// preflightToolCall разбирает аргументы, испускает tool_start и применяет BeforeToolCall.
// Неисполняемые вызовы (ошибка разбора, неизвестный тул, блокировка хуком) получают result сразу.
func preflightToolCall(ctx context.Context, call llm.ToolCall, opts RunAgentOptions, emit func(AgentEvent)) toolCallAttempt {
	name := call.Function.Name
	rawArgs := call.Function.Arguments
	parsed, parseErr := parseToolArgs(rawArgs)
	var eventArgs any
	if parseErr == nil {
		eventArgs = security.RedactAny(parsed)
	} else {
		eventArgs = security.Redact(rawArgs)
	}
	emit(AgentEvent{
		Type:      EventToolStart,
		Role:      opts.Role,
		CallID:    call.ID,
		Name:      name,
		Arguments: eventArgs,
	})
	attempt := toolCallAttempt{call: call, info: ToolCallInfo{ID: call.ID, Name: name, Arguments: rawArgs, Parsed: parsed}}
	if parseErr != nil {
		attempt.result = "Error: " + security.Redact(parseErr.Error())
		attempt.isError = true
		return attempt
	}
	ok := false
	if opts.Registry != nil {
		_, ok = opts.Registry.Get(name)
	}
	if !ok {
		attempt.result = security.Redact(fmt.Sprintf("Error: неизвестный инструмент %q", name))
		attempt.isError = true
		return attempt
	}
	if opts.BeforeToolCall != nil {
		block, reason, terminate := opts.BeforeToolCall(ctx, attempt.info, opts.Ctx)
		if block {
			reason = strings.TrimSpace(reason)
			if reason == "" {
				attempt.result = "Error: Blocked"
			} else {
				attempt.result = "Error: Blocked: " + security.Redact(reason)
			}
			attempt.isError = true
			attempt.terminate = terminate
			return attempt
		}
		// terminate из Before действует и без block (OR с AfterToolCall).
		attempt.terminate = terminate
	}
	attempt.executable = true
	return attempt
}

// executeToolCall выполняет тул, применяет AfterToolCall, испускает tool_result (потокобезопасно через emit).
func executeToolCall(ctx context.Context, attempt *toolCallAttempt, opts RunAgentOptions, emit func(AgentEvent)) {
	// Отменённый ctx (Esc) — тул не запускаем, но результат всё равно кладём в историю (парность tool_calls).
	if ctx.Err() != nil {
		attempt.result = "Error: interrupted (cancelled)"
		attempt.isError = true
		emit(AgentEvent{
			Type:   EventToolResult,
			Role:   opts.Role,
			CallID: attempt.call.ID,
			Name:   attempt.call.Function.Name,
			Result: attempt.result,
		})
		return
	}
	var raw string
	start := time.Now()
	if opts.Registry != nil {
		raw = opts.Registry.Execute(ctx, attempt.call.Function.Name, attempt.info.Parsed, opts.Ctx)
	} else {
		raw = fmt.Sprintf("Error: неизвестный инструмент %q", attempt.call.Function.Name)
	}
	durationMs := time.Since(start).Milliseconds()
	if opts.OnUsage != nil {
		// Запись Kind="tool": время исполнения инструмента для статистики сессии.
		opts.OnUsage(llm.UsageRecord{
			SessionID:  opts.SessionID,
			Role:       string(opts.Role),
			Kind:       "tool",
			Tool:       attempt.call.Function.Name,
			DurationMs: durationMs,
			Timestamp:  time.Now().UTC().Format(usageTimeLayout),
		})
	}
	result := raw
	// Registry.Execute не возвращает error, а кодирует ошибки тулов строкой "Error: ...".
	// Эвристика по префиксу: успешный тул с текстом, начинающимся на "Error:", получит isError=true;
	// isError задаётся до хука и хуком не меняется.
	isError := strings.HasPrefix(raw, "Error:")
	attempt.isError = isError
	if opts.AfterToolCall != nil {
		var terminate bool
		result, terminate = opts.AfterToolCall(ctx, attempt.info, raw, isError)
		if terminate {
			// terminate — OR подсказок BeforeToolCall (preflight) и AfterToolCall.
			attempt.terminate = true
		}
	}
	attempt.result = security.Redact(result)
	emit(AgentEvent{
		Type:       EventToolResult,
		Role:       opts.Role,
		CallID:     attempt.call.ID,
		Name:       attempt.call.Function.Name,
		Result:     attempt.result,
		DurationMs: durationMs,
	})
}

// isTransientLLMError — эвристика по тексту ошибки: временный сбой провайдера/сети, который имеет смысл повторить.
// 4xx (кроме 429), ошибки разбора и отмена контекста временными не считаются.
func isTransientLLMError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "context canceled") || strings.Contains(msg, "context deadline exceeded") {
		return false
	}
	for _, needle := range []string{
		"http 429", "http 5", "rate limit", "too many requests", "overloaded",
		"temporarily", "timeout", "таймаут", "connection reset", "connection refused",
		"unexpected eof", "no such host",
		"rate_limit_error", "overloaded_error", "bad gateway", "service unavailable",
		"service_unavailable", "internal server error", "upstream error", "upstream connect",
		"econnreset", "socket hang up", "tls handshake timeout", "i/o timeout",
	} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	// голый "EOF" (например, "LLM: EOF" или "Post ...: EOF") — обрыв соединения.
	return strings.HasSuffix(strings.TrimSpace(msg), "eof")
}

// isFallbackEligibleError — ошибка, при которой имеет смысл пробовать fallback-модель:
// 429/5xx/сетевой сбой/таймаут (isTransientLLMError), 401/403/404 и исчерпание денег или
// квоты (HTTP 402 Payment Required либо сообщение про баланс/квоту/оплату в любом статусе,
// напр. 400 у Anthropic "credit balance is too low", 429 insufficient_quota). HTTP 402 не
// является transient (isTransientLLMError) и не ретраится — сразу идёт fallback. Отмена
// контекста и переполнение контекста сюда не входят.
func isFallbackEligibleError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "context canceled") || strings.Contains(msg, "context deadline exceeded") {
		return false
	}
	if isContextOverflowError(err) {
		return false
	}
	var httpErr *llm.HTTPError
	if errors.As(err, &httpErr) && httpErr != nil {
		switch httpErr.StatusCode {
		case 401, 402, 403, 404:
			return true
		}
	}
	if isBalanceOrQuotaError(msg) {
		return true
	}
	return isTransientLLMError(err)
}

// isBalanceOrQuotaError — сообщение об ошибке про исчерпание денег/квоты/оплату (msg в
// нижнем регистре): закончился баланс аккаунта, кредиты, квота или требуется оплата.
// Формулировки провайдеров: OpenAI "You exceeded your current quota… insufficient_quota",
// Anthropic "Your credit balance is too low…" (HTTP 400), DeepSeek/OpenRouter
// "Insufficient Balance"/"Insufficient credits", DashScope "Arrearage"/"quota limit",
// Google "check quota", общие "payment required"/"billing". Голое "balance" намеренно не
// в списке, чтобы не срабатывать на "load balancer".
func isBalanceOrQuotaError(msg string) bool {
	for _, needle := range []string{
		"insufficient_balance", "insufficient balance",
		"insufficient_quota", "insufficient quota",
		"quota",
		"credit balance", "credit_balance", "insufficient credit", "out of credits", "no credits",
		"insufficient funds", "insufficient_funds",
		"balance is too low", "balance too low", "low balance", "balance is zero", "zero balance",
		"payment required", "billing", "arrearage", "arrears",
		"欠费", "余额不足",
	} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

// isContextOverflowError — эвристика переполнения контекста модели по тексту ошибки провайдера.
func isContextOverflowError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, needle := range []string{
		"context length", "context window", "maximum context", "too many tokens",
		"prompt is too long", "context_length_exceeded", "exceeds the context",
		"exceeds context", "input length", "token limit", "max tokens",
	} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

// isLengthFinishReason — ответ усечён по лимиту токенов ("length" у OpenAI, "max_tokens" у Anthropic).
func isLengthFinishReason(reason string) bool {
	r := strings.ToLower(strings.TrimSpace(reason))
	return r == "length" || r == "max_tokens"
}

const (
	retryBackoffCap  = 30 * time.Second
	retryDelayCap    = 120 * time.Second
	retryJitterFrac  = 0.2
	defaultRetryBase = 500 * time.Millisecond
)

// computeRetryDelay — экспоненциальный backoff с положительным джиттером (0..20% сверху)
// и паузой Retry-After от сервера. attempt — номер повтора (1-based: 1 → baseDelay,
// 2 → 2*baseDelay, …; базовый backoff ограничен retryBackoffCap=30 с). jitterUnit в [0,1)
// передаётся параметром для детерминированных тестов (в цикле — rand.Float64()).
// Если Retry-After больше рассчитанной задержки, берётся Retry-After (без лишнего джиттера);
// итоговая задержка всегда ограничена retryDelayCap=120 с.
func computeRetryDelay(attempt int, baseDelay, retryAfter time.Duration, jitterUnit float64) time.Duration {
	if baseDelay <= 0 {
		baseDelay = defaultRetryBase
	}
	if attempt < 1 {
		attempt = 1
	}
	delay := baseDelay
	for i := 1; i < attempt && delay < retryBackoffCap; i++ {
		delay *= 2
	}
	if delay > retryBackoffCap {
		delay = retryBackoffCap
	}
	if jitterUnit < 0 {
		jitterUnit = 0
	}
	if jitterUnit > 1 {
		jitterUnit = 1
	}
	delay += time.Duration(jitterUnit * retryJitterFrac * float64(delay))
	if retryAfter > delay {
		delay = retryAfter
	}
	if delay > retryDelayCap {
		delay = retryDelayCap
	}
	return delay
}

// sleepWithContext ждёт d или отмену ctx; false — контекст отменён.
func sleepWithContext(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// RunAgent — цикл агента: сообщения → LLM → tool_calls → выполнение тулов → повтор,
// пока LLM не вернёт ответ без tool_calls или не исчерпается MaxSteps (MaxSteps <= 0 — без ограничения).
func RunAgent(ctx context.Context, opts RunAgentOptions, userInput string) (*RunAgentResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	// Общий трекер стоимости хода: существующий (от родительского хода) наследуется субагентом
	// как есть — лимит всего дерева задаёт корневой ход; новый создаётся только при его отсутствии.
	budget := costTrackerFromContext(ctx)
	if budget == nil && opts.MaxCostUSD > 0 {
		budget = &costTracker{limit: opts.MaxCostUSD}
		ctx = context.WithValue(ctx, costTrackerCtxKey{}, budget)
	}
	role := opts.Role
	lang := strings.TrimSpace(opts.Lang)
	if lang == "" {
		lang = i18n.Lang()
	}
	// OnUsage вызывается и из горутин параллельных инструментов — сериализуем.
	if opts.OnUsage != nil {
		onUsage := opts.OnUsage
		var usageMu sync.Mutex
		opts.OnUsage = func(rec llm.UsageRecord) {
			usageMu.Lock()
			defer usageMu.Unlock()
			onUsage(rec)
		}
	}
	var emitMu sync.Mutex
	emit := func(event AgentEvent) {
		if opts.OnEvent == nil {
			return
		}
		emitMu.Lock()
		defer emitMu.Unlock()
		opts.OnEvent(event)
	}
	added := make([]llm.Message, 0)
	messages := make([]llm.Message, 0, len(opts.History)+4)
	messages = append(messages, llm.Message{Role: "system", Content: opts.SystemPrompt})
	messages = append(messages, sanitizeHistory(opts.History)...)

	push := func(message llm.Message) error {
		messages = append(messages, message)
		added = append(added, message)
		if opts.OnMessage != nil {
			return opts.OnMessage(message)
		}
		return nil
	}

	// Секреты не должны попасть в историю/события даже если пришли в пользовательском вводе.
	var images []llm.Image
	if len(opts.Images) > 0 {
		images = append([]llm.Image(nil), opts.Images...)
	}
	if err := push(llm.Message{Role: "user", Content: security.Redact(userInput), Images: images}); err != nil {
		return nil, err
	}

	steps := 0
	maxSteps := opts.MaxSteps // <= 0 — без ограничения шагов
	recoveryUsed := false
	consecutiveLengthToolSkips := 0

	// streamedText — сырой текст текущего вызова LLM (только для сохранения частичного
	// ответа, уже показанного дельтами, при терминирующей ошибке хода; сбрасывается в начале
	// каждого вызова).
	var streamedText strings.Builder
	activeLLM := opts.LLM
	activeProvider := opts.Provider
	activeModel := opts.Model
	activeEffort := opts.ReasoningEffort
	fallbackSwitched := false

	// callWithLLM — вызов LLM-клиента с повторами при временных ошибках (только если в
	// неудачной попытке не было streaming-дельт). retryCap ограничивает число повторов сверху,
	// 4-е значение — были ли в этой серии попыток отправлены streaming-дельты пользователю.
	callWithLLM := func(client LlmLike, definitions []llm.ToolDefinition, retryCap int) (*llm.ChatResponse, int64, error, bool) {
		streamedText.Reset()
		baseDelay := opts.RetryDelay
		if baseDelay <= 0 {
			baseDelay = defaultRetryBase
		}
		maxRetries := retryCap
		if maxRetries < 0 {
			maxRetries = 0
		}
		emittedAny := false
		for attempt := 0; ; attempt++ {
			var (
				response *llm.ChatResponse
				err      error
				emitted  bool
			)
			// duration_ms — только успешная попытка (без неудачных попыток и backoff).
			attemptStart := time.Now()
			if streamer, ok := client.(streamingLLM); ok {
				response, err = streamer.ChatStream(ctx, messages, llm.ChatOptions{Tools: definitions}, func(delta llm.StreamDelta) {
					if delta.Text == "" {
						return
					}
					streamedText.WriteString(delta.Text)
					emitted = true
					emit(AgentEvent{Type: EventAssistantDelta, Role: role, Text: security.Redact(delta.Text)})
				})
			} else {
				response, err = client.Chat(ctx, messages, llm.ChatOptions{Tools: definitions})
			}
			if emitted {
				emittedAny = true
			}
			if err == nil {
				return response, time.Since(attemptStart).Milliseconds(), nil, emittedAny
			}
			if ctx.Err() != nil || emitted || !isTransientLLMError(err) || attempt >= maxRetries {
				return nil, 0, err, emittedAny
			}
			retryNum := attempt + 1
			// retry-событие перед повтором: Attempt — номер повтора (1-based), Message — причина (redacted).
			emit(AgentEvent{Type: EventRetry, Role: role, Attempt: retryNum, Message: security.Redact(err.Error())})
			// Пауза из Retry-After (если провайдер прислал заголовок) учитывается в задержке повтора.
			var retryAfter time.Duration
			var httpErr *llm.HTTPError
			if errors.As(err, &httpErr) && httpErr != nil {
				retryAfter = httpErr.RetryAfter
			}
			delay := computeRetryDelay(retryNum, baseDelay, retryAfter, rand.Float64())
			if !sleepWithContext(ctx, delay) {
				return nil, 0, ctx.Err(), emittedAny
			}
		}
	}

	// recoverOverflow — однократное восстановление (общий флаг для overflow-ошибки и finish_reason length).
	// Attempt=1, Message — причина ("length" или redacted текст ошибки переполнения).
	recoverOverflow := func(reason string) (ok, replaced bool) {
		if opts.RecoverOverflow == nil || recoveryUsed {
			return false, false
		}
		recoveryUsed = true
		emit(AgentEvent{Type: EventRetry, Role: role, Attempt: 1, Message: security.Redact(reason)})
		history, recErr := opts.RecoverOverflow(ctx)
		if recErr != nil {
			return false, false
		}
		if history != nil {
			messages = append([]llm.Message{{Role: "system", Content: opts.SystemPrompt}}, sanitizeHistory(history)...)
			return true, true
		}
		return true, false
	}

	// fallbackLabel — нормализованная метка кандидата fallback: Label, иначе Model;
	// используется и в EventFallback, и в контексте ошибок кандидатов.
	fallbackLabel := func(fb FallbackLLM) string {
		label := strings.TrimSpace(fb.Label)
		if label == "" {
			label = strings.TrimSpace(fb.Model)
		}
		return label
	}

	// prepareRequest вызывает PrepareRequest непосредственно перед запросом LLM (после инъекции очередей);
	// отменённый ctx хук не вызывает.
	prepareRequest := func() error {
		if opts.PrepareRequest == nil || ctx.Err() != nil {
			return nil
		}
		next, err := opts.PrepareRequest(ctx, messages)
		if err != nil {
			emit(AgentEvent{Type: EventError, Role: role, Message: security.Redact(err.Error())})
			return err
		}
		if next != nil {
			messages = next
		}
		return nil
	}

	for maxSteps <= 0 || steps < maxSteps {
		// Отмена (Esc) между шагами: после батча инструментов/инъекции очереди новый
		// запрос к LLM не делаем — возвращаем ошибку контекста (парные tool-результаты
		// уже в истории: они запушены до этой проверки).
		if err := ctx.Err(); err != nil {
			emit(AgentEvent{Type: EventError, Role: role, Message: security.Redact(err.Error())})
			return nil, err
		}
		// Бюджет исчерпан (возможно, субагентом на предыдущем шаге) — мягкая остановка до
		// steps++/PrepareRequest/LLM-вызова; история уже содержит парные tool-результаты.
		if budget != nil && budget.overBudget() {
			emit(AgentEvent{Type: EventDone, Role: role, Steps: steps, StopReason: StopBudget})
			return &RunAgentResult{Messages: added, StopReason: StopBudget, Steps: steps}, nil
		}
		steps++
		if err := prepareRequest(); err != nil {
			return nil, err
		}
		var definitions []llm.ToolDefinition
		if opts.Registry != nil {
			definitions = opts.Registry.Definitions()
		}
		response, durationMs, err, emittedNow := callWithLLM(activeLLM, definitions, opts.MaxRetries)
		primaryEmitted := emittedNow
		if err != nil && ctx.Err() == nil && isContextOverflowError(err) {
			// Переполнение контекста: восстановление по новой истории и повтор вызова этого же шага (steps не растёт).
			if ok, replaced := recoverOverflow(err.Error()); ok {
				// PrepareRequest повторно — только когда история реально заменена (nil+err=nil её не меняет).
				if replaced {
					if err := prepareRequest(); err != nil {
						return nil, err
					}
				}
				var emitted2 bool
				response, durationMs, err, emitted2 = callWithLLM(activeLLM, definitions, opts.MaxRetries)
				primaryEmitted = primaryEmitted || emitted2
			}
		}
		if err != nil && !fallbackSwitched && len(opts.Fallbacks) > 0 && ctx.Err() == nil && !primaryEmitted && isFallbackEligibleError(err) {
			anyEmitted := primaryEmitted
			// emittedFailure — ошибка кандидата, который уже отстримил дельты и затем упал:
			// следующие кандидаты не пробуются, а именно эта ошибка (не primary) возвращается.
			// candidateFailures — ошибки кандидатов без эмиссии (в порядке попыток): их причины
			// присоединяются к ошибке primary, чтобы диагностика не терялась.
			var emittedFailure error
			var candidateFailures []error
			for i := range opts.Fallbacks {
				fb := opts.Fallbacks[i]
				if fb.LLM == nil || ctx.Err() != nil || anyEmitted {
					break
				}
				capRetries := opts.MaxRetries
				if capRetries > 2 {
					capRetries = 2
				}
				fbResp, fbDur, fbErr, fbEmitted := callWithLLM(fb.LLM, definitions, capRetries)
				if fbEmitted {
					anyEmitted = true
				}
				if fbErr != nil {
					wrapped := fmt.Errorf("fallback: %w", fbErr)
					if label := fallbackLabel(fb); label != "" {
						wrapped = fmt.Errorf("fallback %s: %w", label, fbErr)
					}
					if fbEmitted {
						// Кандидат уже показал текст пользователю: дальше не перебираем,
						// возвращаем именно его ошибку (partial-текст сохранит блок ниже).
						emittedFailure = wrapped
						break
					}
					candidateFailures = append(candidateFailures, wrapped)
					continue
				}
				activeLLM = fb.LLM
				activeProvider = fb.Provider
				activeModel = fb.Model
				activeEffort = fb.ReasoningEffort
				fallbackSwitched = true
				response, durationMs, err = fbResp, fbDur, nil
				emit(AgentEvent{Type: EventFallback, Role: role, Message: security.Redact(fallbackLabel(fb)), OK: true})
				break
			}
			if emittedFailure != nil {
				err = emittedFailure
			} else if !fallbackSwitched && len(candidateFailures) > 0 {
				// Цепочка multi-%w: сохраняет и ошибку primary (первой, поэтому errors.As на
				// *llm.HTTPError находит именно её), и причины каждого упавшего кандидата.
				for _, f := range candidateFailures {
					err = fmt.Errorf("%w; %w", err, f)
				}
			}
		}
		if err != nil {
			// Ход терминируется ошибкой LLM-вызова (отмена ctx, падение primary после дельт,
			// падение кандидата fallback после дельт): текст уже показан пользователю
			// streaming-дельтами, поэтому сохраняем его как обычное assistant-сообщение, чтобы
			// UI и история не расходились — строго без ToolCalls и RawContent (thinking-блоки и
			// незавершённые tool_calls без парных tool-результатов ломают следующий запрос).
			// При пустом тексте ничего не сохраняется; при успехе (err == nil) блок не выполняется.
			if strings.TrimSpace(streamedText.String()) != "" {
				partial := llm.Message{Role: "assistant", Content: security.Redact(streamedText.String())}
				if pushErr := push(partial); pushErr != nil {
					// Ошибку записи частичного ответа не глотаем: деталь добавляется к ошибке
					// хода (исходная ошибка обёрнута через %w — errors.Is/As сохраняются).
					err = fmt.Errorf("%w; %s", err, i18n.T(lang, "agent.partialSaveFailed", security.Redact(pushErr.Error())))
				}
			}
			emit(AgentEvent{Type: EventError, Role: role, Message: security.Redact(err.Error())})
			return nil, err
		}
		if budget != nil && response.Usage != nil {
			budget.add(response.Usage.CostUSD)
		}
		if opts.OnUsage != nil {
			rec := llm.UsageRecord{
				SessionID:       opts.SessionID,
				Role:            string(role),
				Provider:        activeProvider,
				Model:           activeModel,
				ReasoningEffort: activeEffort,
				DurationMs:      durationMs,
				Timestamp:       time.Now().UTC().Format(usageTimeLayout),
			}
			if response.Usage != nil {
				rec.PromptTokens = response.Usage.PromptTokens
				rec.CompletionTokens = response.Usage.CompletionTokens
				rec.ReasoningTokens = response.Usage.ReasoningTokens
				rec.TotalTokens = response.Usage.TotalTokens
				rec.CacheCreationInputTokens = response.Usage.CacheCreationInputTokens
				rec.CacheReadInputTokens = response.Usage.CacheReadInputTokens
				rec.CostUSD = response.Usage.CostUSD
			}
			opts.OnUsage(rec)
		}
		assistant := response.Message
		text := assistant.Content
		toolCalls := assistant.ToolCalls

		// В события и историю секреты не попадают: маскируем текст, аргументы и результаты.
		// RawContent (thinking-блоки Anthropic с signature) сохраняем как есть для истории.
		// reasoning_content (DeepSeek thinking) маскируем и эхом возвращаем в следующий запрос.
		assistantMessage := llm.Message{Role: "assistant", Content: security.Redact(text), RawContent: assistant.RawContent}
		if rc := security.Redact(assistant.ReasoningContent); rc != "" {
			assistantMessage.ReasoningContent = rc
		}
		if len(toolCalls) > 0 {
			assistantMessage.ToolCalls = redactToolCalls(toolCalls)
		}
		if err := push(assistantMessage); err != nil {
			return nil, err
		}

		if strings.TrimSpace(text) != "" {
			emit(AgentEvent{Type: EventAssistantText, Role: role, Text: security.Redact(text)})
		}

		// finish_reason "length" (OpenAI) / "max_tokens" (Anthropic) без tool calls — однократное восстановление:
		// заменяем историю и идём на следующий шаг.
		if len(toolCalls) == 0 && opts.RecoverOverflow != nil && !recoveryUsed && isLengthFinishReason(response.FinishReason) {
			if ok, replaced := recoverOverflow("length"); ok && replaced {
				continue
			}
		}

		// length/max_tokens с tool calls: ответ мог быть усечён посреди аргументов, поэтому инструменты
		// не исполняем (иначе обрезанный JSON с пустой схемой мог бы стереть данные) — пишем парные
		// ошибочные tool-результаты и продолжаем цикл; 3 таких ответа подряд — аварийная остановка.
		lengthWithTools := len(toolCalls) > 0 && isLengthFinishReason(response.FinishReason)
		if !lengthWithTools {
			consecutiveLengthToolSkips = 0
		}

		var summaries []ToolResultSummary
		if lengthWithTools {
			const lengthSkipResult = "Error: tool call not executed: model response hit the length/max_tokens output limit and may be truncated. Re-issue smaller tool calls (split large writes into smaller chunks or increase ARES_MAX_TOKENS)."
			consecutiveLengthToolSkips++
			for _, call := range toolCalls {
				emit(AgentEvent{
					Type:      EventToolStart,
					Role:      role,
					CallID:    call.ID,
					Name:      call.Function.Name,
					Arguments: security.Redact(call.Function.Arguments),
				})
				emit(AgentEvent{
					Type:   EventToolResult,
					Role:   role,
					CallID: call.ID,
					Name:   call.Function.Name,
					Result: lengthSkipResult,
				})
				if err := push(llm.Message{Role: "tool", ToolCallID: call.ID, Content: lengthSkipResult}); err != nil {
					return nil, err
				}
				summaries = append(summaries, ToolResultSummary{CallID: call.ID, Name: call.Function.Name, Result: lengthSkipResult, IsError: true})
			}
			if consecutiveLengthToolSkips >= 3 {
				errMsg := i18n.T(lang, "agent.lengthToolLoop")
				emit(AgentEvent{Type: EventError, Role: role, Message: errMsg})
				return nil, errors.New(errMsg)
			}
		} else if len(toolCalls) > 0 {
			allTerminate := true
			if toolExecutionSequential(opts.Registry, opts.ToolExecution, toolCalls, opts.ParallelSafeCall) {
				for _, call := range toolCalls {
					attempt := preflightToolCall(ctx, call, opts, emit)
					if attempt.executable {
						executeToolCall(ctx, &attempt, opts, emit)
					} else {
						emit(AgentEvent{Type: EventToolResult, Role: role, CallID: call.ID, Name: call.Function.Name, Result: attempt.result})
					}
					if !attempt.terminate {
						allTerminate = false
					}
					if err := push(llm.Message{Role: "tool", ToolCallID: call.ID, Content: attempt.result}); err != nil {
						return nil, err
					}
					summaries = append(summaries, ToolResultSummary{CallID: call.ID, Name: call.Function.Name, Result: attempt.result, IsError: attempt.isError})
				}
			} else {
				attempts := make([]toolCallAttempt, len(toolCalls))
				for i, call := range toolCalls {
					attempts[i] = preflightToolCall(ctx, call, opts, emit)
					if !attempts[i].executable {
						emit(AgentEvent{Type: EventToolResult, Role: role, CallID: call.ID, Name: call.Function.Name, Result: attempts[i].result})
						if !attempts[i].terminate {
							allTerminate = false
						}
					}
				}
				var wg sync.WaitGroup
				for i := range attempts {
					if !attempts[i].executable {
						continue
					}
					wg.Add(1)
					go func(idx int) {
						defer wg.Done()
						executeToolCall(ctx, &attempts[idx], opts, emit)
					}(i)
				}
				wg.Wait()
				for i := range attempts {
					if attempts[i].executable && !attempts[i].terminate {
						allTerminate = false
					}
				}
				// Сообщения истории — всегда в исходном порядке вызовов.
				for i := range attempts {
					if err := push(llm.Message{Role: "tool", ToolCallID: attempts[i].call.ID, Content: attempts[i].result}); err != nil {
						return nil, err
					}
					summaries = append(summaries, ToolResultSummary{CallID: attempts[i].call.ID, Name: attempts[i].call.Function.Name, Result: attempts[i].result, IsError: attempts[i].isError})
				}
			}
			if allTerminate {
				// terminate-all ранний останов прежний: FinishTurn для такого батча не вызывается.
				emit(AgentEvent{Type: EventDone, Role: role, Steps: steps, StopReason: StopFinal})
				return &RunAgentResult{Messages: added, StopReason: StopFinal, Steps: steps}, nil
			}
		}

		// FinishTurn — после финализации ответа ассистента и результатов тулов хода, до планирования продолжения.
		action := ""
		if opts.FinishTurn != nil && ctx.Err() == nil {
			act, finishErr := opts.FinishTurn(ctx, assistantMessage, summaries)
			if finishErr != nil {
				emit(AgentEvent{Type: EventError, Role: role, Message: security.Redact(finishErr.Error())})
				return nil, finishErr
			}
			action = strings.ToLower(strings.TrimSpace(act))
		}
		if action == "end" {
			// Останов без опроса очередей: ожидающие сообщения остаются в MessageQueue.
			emit(AgentEvent{Type: EventDone, Role: role, Steps: steps, StopReason: StopFinal})
			return &RunAgentResult{Messages: added, StopReason: StopFinal, Steps: steps}, nil
		}

		// Steering вставляется после текущего ответа/инструментов, даже если tool_calls не было:
		// агент не должен завершать ход, пока пришло steering.
		var steerTexts []string
		if queueModeAll(opts.SteeringMode) {
			steerTexts = opts.Queue.takeSteering()
		} else {
			steerTexts = opts.Queue.takeSteeringOne()
		}
		injected, err := injectQueued(steerTexts, push)
		if err != nil {
			return nil, err
		}
		if injected || len(toolCalls) > 0 {
			continue
		}
		// Follow-up — только когда агент уже готов завершить ход и steering пуст.
		var followTexts []string
		if queueModeAll(opts.FollowUpMode) {
			followTexts = opts.Queue.takeFollowUp()
		} else {
			followTexts = opts.Queue.takeFollowUpOne()
		}
		injected, err = injectQueued(followTexts, push)
		if err != nil {
			return nil, err
		}
		if injected {
			continue
		}
		// "continue" без тулов и очередей — один контекстный запрос с текущими сообщениями (steps растёт).
		if action == "continue" {
			continue
		}
		emit(AgentEvent{Type: EventDone, Role: role, Steps: steps, StopReason: StopFinal})
		return &RunAgentResult{Messages: added, StopReason: StopFinal, Steps: steps}, nil
	}

	emit(AgentEvent{Type: EventDone, Role: role, Steps: steps, StopReason: StopMaxSteps})
	return &RunAgentResult{Messages: added, StopReason: StopMaxSteps, Steps: steps}, nil
}
