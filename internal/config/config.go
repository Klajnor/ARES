// Package config загружает настройки ARES из окружения и базы настроек (ares.db; legacy .env импортируется).
package config

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"ares/internal/i18n"
)

// Провайдеры LLM.
const (
	ProviderOpenAI    = "openai"
	ProviderAnthropic = "anthropic"
)

// Допустимые уровни reasoning effort (пусто = не задан).
const (
	ReasoningMinimal = "minimal"
	ReasoningLow     = "low"
	ReasoningMedium  = "medium"
	ReasoningHigh    = "high"
	ReasoningXHigh   = "xhigh"
	ReasoningMax     = "max"
)

// ValidProvider сообщает, что провайдер поддерживается.
func ValidProvider(provider string) bool {
	return provider == ProviderOpenAI || provider == ProviderAnthropic
}

// ValidReasoningEffort сообщает, что уровень reasoning effort допустим (пусто — тоже допустимо).
func ValidReasoningEffort(effort string) bool {
	switch effort {
	case "", ReasoningMinimal, ReasoningLow, ReasoningMedium, ReasoningHigh, ReasoningXHigh, ReasoningMax:
		return true
	}
	return false
}

// DefaultLLMTimeoutSeconds — таймаут LLM-запроса по умолчанию (секунды, ARES_LLM_TIMEOUT).
const DefaultLLMTimeoutSeconds = 120

// DefaultLLMRetries — число повторных попыток LLM-вызова при временных ошибках (ARES_LLM_RETRIES).
const DefaultLLMRetries = 2

// Режимы отправки сообщений во время активного хода (ARES_QUEUE_MODE).
const (
	QueueModeQueue = "queue"
	QueueModeSteer = "steer"
)

// NormalizeQueueMode приводит значение ARES_QUEUE_MODE к queue/steer (неизвестное → queue).
func NormalizeQueueMode(raw string) string {
	if strings.ToLower(strings.TrimSpace(raw)) == QueueModeSteer {
		return QueueModeSteer
	}
	return QueueModeQueue
}

// Режимы опроса очереди (ARES_STEERING_MODE / ARES_FOLLOWUP_MODE).
const (
	QueuePollOneAtATime = "one-at-a-time"
	QueuePollAll        = "all"
)

// NormalizeQueuePollMode приводит значение ARES_STEERING_MODE/ARES_FOLLOWUP_MODE
// к all/one-at-a-time (неизвестное/пустое → one-at-a-time).
func NormalizeQueuePollMode(raw string) string {
	if strings.ToLower(strings.TrimSpace(raw)) == QueuePollAll {
		return QueuePollAll
	}
	return QueuePollOneAtATime
}

// Режимы выполнения батча вызовов инструментов (ARES_TOOL_EXECUTION).
const (
	ToolExecutionParallel   = "parallel"
	ToolExecutionSequential = "sequential"
)

// NormalizeToolExecution приводит значение ARES_TOOL_EXECUTION к parallel/sequential
// (неизвестное/пустое → parallel).
func NormalizeToolExecution(raw string) string {
	if strings.ToLower(strings.TrimSpace(raw)) == ToolExecutionSequential {
		return ToolExecutionSequential
	}
	return ToolExecutionParallel
}

// Параметры компактизации контекста (ARES_CONTEXT_WINDOW / ARES_COMPACT_RESERVE /
// ARES_COMPACT_KEEP_TOKENS).
const (
	DefaultContextWindow     = 128000
	DefaultCompactReserve    = 16384
	DefaultCompactKeepTokens = 20000
)

// RoleModelConfig — модель, провайдер, endpoint, ключ, reasoning effort и таймаут LLM для роли.
type RoleModelConfig struct {
	Provider        string
	Model           string
	BaseURL         string
	APIKey          string
	ReasoningEffort string
	LLMTimeout      int // секунды (ARES_<ROLE>_LLM_TIMEOUT → global ARES_LLM_TIMEOUT → 120)
}

// Config — настройки ARES.
type Config struct {
	APIKey    string
	Provider  string
	Model     string
	BaseURL   string
	MaxTokens int
	// MaxTokensExplicit — true, если ARES_MAX_TOKENS задан валидным положительным числом
	// (env/DB), а не дефолт 8192.
	MaxTokensExplicit bool
	LLMTimeout        int // секунды (ARES_LLM_TIMEOUT, default 120)
	LLMRetries        int // повторные попытки LLM при временных ошибках (ARES_LLM_RETRIES, default 2; 0 — без повторов)
	ReasoningEffort   string
	DataDir           string
	KnowledgeDir      string
	MaxSteps          int
	// MaxCostUSD — глобальный лимит стоимости хода в USD (ARES_MAX_COST_USD; 0 = без лимита).
	MaxCostUSD float64
	// KnowledgeAutoContext — авто-подбор релевантных заметок знаний в системный промпт
	// корневого хода (ARES_KNOWLEDGE_AUTO_CONTEXT, default on; 0/false/off/no — выкл).
	KnowledgeAutoContext bool
	Port                 int
	Host                 string
	// ContextWindow — окно контекста модели в токенах (ARES_CONTEXT_WINDOW, default 128000).
	ContextWindow int
	// ContextWindowExplicit — true, если ARES_CONTEXT_WINDOW задан валидным положительным
	// числом (явное значение; используется, если провайдер не сообщает окно модели).
	ContextWindowExplicit bool
	// ModelContextDetect — определять окно контекста модели у провайдера (GET <base>/models)
	// (ARES_MODEL_CONTEXT_DETECT, default on; 0/false/off/no — выкл).
	ModelContextDetect bool
	// CompactReserve — резерв под ответ/промпт до автосжатия (ARES_COMPACT_RESERVE, default 16384).
	CompactReserve int
	// CompactKeepTokens — сколько последних токенов истории сохранять при сжатии (ARES_COMPACT_KEEP_TOKENS, default 20000).
	CompactKeepTokens int
	// Lang — язык интерфейса/дефолтных промптов: "en" (default) | "ru" (ARES_LANG).
	Lang string
	// QueueMode — режим отправки во время хода: "queue" (default) | "steer" (ARES_QUEUE_MODE).
	QueueMode string
	// ToolExecution — режим выполнения батча тулов: "parallel" (default) | "sequential" (ARES_TOOL_EXECUTION).
	ToolExecution string
	// SteeringMode — опрос очереди steering: "one-at-a-time" (default) | "all" (ARES_STEERING_MODE).
	SteeringMode string
	// FollowUpMode — опрос очереди follow-up: "one-at-a-time" (default) | "all" (ARES_FOLLOWUP_MODE).
	FollowUpMode string
	// ScopedModels — шаблоны ограничения списка моделей (ARES_SCOPED_MODELS); пусто = все модели.
	ScopedModels []string
	// StatusContext — показывать строку занятого контекста в футере TUI (ARES_STATUS_CONTEXT, default on).
	StatusContext bool
	// Mouse — репортинг мыши в полноэкранном TUI (ARES_MOUSE, default on; 0/false/off/no — выкл).
	Mouse bool
	// SettingsDir — каталог настроек пользователя (обычно ~/.ares): ares.db, data, roles.json.
	SettingsDir string
	Roles       map[RoleName]RoleModelConfig
}

// ParseScopedModels разбирает список шаблонов моделей через запятую: обрезает пробелы, убирает
// пустые элементы и дубли без учёта регистра (сохраняя первое написание). Пусто → nil.
func ParseScopedModels(raw string) []string {
	var out []string
	seen := map[string]bool{}
	for _, part := range strings.Split(raw, ",") {
		pat := strings.TrimSpace(part)
		if pat == "" {
			continue
		}
		key := strings.ToLower(pat)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, pat)
	}
	return out
}

// OSEnv возвращает текущее окружение процесса как map.
func OSEnv() map[string]string {
	out := map[string]string{}
	for _, kv := range os.Environ() {
		if key, value, ok := strings.Cut(kv, "="); ok {
			out[key] = value
		}
	}
	return out
}

func positiveInt(value string, fallback int) int {
	n, ok := positiveIntExplicit(value, fallback)
	if !ok {
		return fallback
	}
	return n
}

// positiveIntExplicit разбирает положительное целое; ok=true только для заданного валидного значения.
func positiveIntExplicit(value string, fallback int) (int, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback, false
	}
	n, err := strconv.Atoi(value)
	if err != nil || n <= 0 {
		return fallback, false
	}
	return n, true
}

func nonNegativeInt(value string, fallback int) int {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 0 {
		return fallback
	}
	return n
}

// nonNegativeFloat разбирает неотрицательное число; пусто/некорректно/NaN/Inf/< 0 → fallback.
func nonNegativeFloat(value string, fallback float64) float64 {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}
	n, err := strconv.ParseFloat(value, 64)
	if err != nil || n < 0 || math.IsNaN(n) || math.IsInf(n, 0) {
		return fallback
	}
	return n
}

// ParseBoolDefaultOn разбирает булеву настройку, включённую по умолчанию:
// "0"/"false"/"off"/"no" (без учёта регистра) → false, пусто/прочее → true.
func ParseBoolDefaultOn(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "0", "false", "off", "no":
		return false
	}
	return true
}

func stripTrailingSlash(url string) string {
	return strings.TrimRight(strings.TrimSpace(url), "/")
}

func resolvePath(baseDir, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(baseDir, p)
}

// LoadConfig собирает конфиг из env. baseDir — каталог настроек (обычно ~/.ares):
// от него считаются относительные пути, по умолчанию data и knowledge лежат в <baseDir>/data.
func LoadConfig(env map[string]string, baseDir string) Config {
	base, err := filepath.Abs(baseDir)
	if err != nil {
		base = baseDir
	}
	dataDirRaw := env["ARES_DATA_DIR"]
	if strings.TrimSpace(dataDirRaw) == "" {
		dataDirRaw = "./data"
	}
	dataDir := resolvePath(base, dataDirRaw)
	knowledgeDir := filepath.Join(dataDir, "knowledge")
	if raw := strings.TrimSpace(env["ARES_KNOWLEDGE_DIR"]); raw != "" {
		knowledgeDir = resolvePath(base, raw)
	}

	apiKey := env["AI_API_KEY"]
	if apiKey == "" {
		apiKey = env["ARES_API_KEY"]
	}
	provider := strings.ToLower(strings.TrimSpace(env["ARES_PROVIDER"]))
	if provider == "" {
		provider = ProviderOpenAI
	}
	model := strings.TrimSpace(env["ARES_MODEL"])
	if model == "" {
		model = "deepseek-flash"
	}
	baseURL := stripTrailingSlash(env["ARES_BASE_URL"])
	if baseURL == "" {
		baseURL = "https://api.deepseek.com"
	}
	reasoningEffort := strings.ToLower(strings.TrimSpace(env["ARES_REASONING_EFFORT"]))
	llmTimeout := positiveInt(env["ARES_LLM_TIMEOUT"], DefaultLLMTimeoutSeconds)

	roles := make(map[RoleName]RoleModelConfig, len(RoleNames))
	for _, role := range RoleNames {
		prefix := RoleEnvPrefix(role)
		roleModel := strings.TrimSpace(env["ARES_"+prefix+"_MODEL"])
		if roleModel == "" {
			roleModel = model
		}
		roleBaseURL := stripTrailingSlash(env["ARES_"+prefix+"_BASE_URL"])
		if roleBaseURL == "" {
			roleBaseURL = baseURL
		}
		roleAPIKey := env["ARES_"+prefix+"_API_KEY"]
		if roleAPIKey == "" {
			roleAPIKey = apiKey
		}
		roleProvider := strings.ToLower(strings.TrimSpace(env["ARES_"+prefix+"_PROVIDER"]))
		if roleProvider == "" {
			roleProvider = provider
		}
		roleEffort := strings.ToLower(strings.TrimSpace(env["ARES_"+prefix+"_REASONING_EFFORT"]))
		if roleEffort == "" {
			roleEffort = reasoningEffort
		}
		roles[role] = RoleModelConfig{
			Provider:        roleProvider,
			Model:           roleModel,
			BaseURL:         roleBaseURL,
			APIKey:          roleAPIKey,
			ReasoningEffort: roleEffort,
			LLMTimeout:      positiveInt(env["ARES_"+prefix+"_LLM_TIMEOUT"], llmTimeout),
		}
	}

	host := env["ARES_HOST"]
	if host == "" {
		host = "127.0.0.1"
	}
	contextWindow, contextWindowExplicit := positiveIntExplicit(env["ARES_CONTEXT_WINDOW"], DefaultContextWindow)
	maxTokens, maxTokensExplicit := positiveIntExplicit(env["ARES_MAX_TOKENS"], 8192)

	return Config{
		APIKey:                apiKey,
		Provider:              provider,
		Model:                 model,
		BaseURL:               baseURL,
		MaxTokens:             maxTokens,
		MaxTokensExplicit:     maxTokensExplicit,
		LLMTimeout:            llmTimeout,
		LLMRetries:            nonNegativeInt(env["ARES_LLM_RETRIES"], DefaultLLMRetries),
		ReasoningEffort:       reasoningEffort,
		DataDir:               dataDir,
		KnowledgeDir:          knowledgeDir,
		MaxSteps:              nonNegativeInt(env["ARES_MAX_STEPS"], 0), // 0 = без ограничения шагов
		MaxCostUSD:            nonNegativeFloat(env["ARES_MAX_COST_USD"], 0),
		KnowledgeAutoContext:  ParseBoolDefaultOn(env["ARES_KNOWLEDGE_AUTO_CONTEXT"]),
		Port:                  positiveInt(env["ARES_PORT"], 5887),
		Host:                  host,
		ContextWindow:         contextWindow,
		ContextWindowExplicit: contextWindowExplicit,
		ModelContextDetect:    ParseBoolDefaultOn(env["ARES_MODEL_CONTEXT_DETECT"]),
		CompactReserve:        positiveInt(env["ARES_COMPACT_RESERVE"], DefaultCompactReserve),
		CompactKeepTokens:     positiveInt(env["ARES_COMPACT_KEEP_TOKENS"], DefaultCompactKeepTokens),
		Lang:                  i18n.FromEnv(env),
		QueueMode:             NormalizeQueueMode(env["ARES_QUEUE_MODE"]),
		ToolExecution:         NormalizeToolExecution(env["ARES_TOOL_EXECUTION"]),
		SteeringMode:          NormalizeQueuePollMode(env["ARES_STEERING_MODE"]),
		FollowUpMode:          NormalizeQueuePollMode(env["ARES_FOLLOWUP_MODE"]),
		ScopedModels:          ParseScopedModels(env["ARES_SCOPED_MODELS"]),
		StatusContext:         ParseBoolDefaultOn(env["ARES_STATUS_CONTEXT"]),
		Mouse:                 ParseBoolDefaultOn(env["ARES_MOUSE"]),
		SettingsDir:           base,
		Roles:                 roles,
	}
}
