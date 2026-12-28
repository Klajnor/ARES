package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"ares/internal/config"
	"ares/internal/llm"
	"ares/internal/providers"
	"ares/internal/roles"
)

// TestBuildLLMAppliesProviderRuntimeSettings: buildLLM прокидывает рантайм-настройки
// провайдера/модели (ResolveModelRuntimeSettings) в llm.Client.
func TestBuildLLMAppliesProviderRuntimeSettings(t *testing.T) {
	list := providers.Presets()
	cfg := &config.Config{MaxTokens: 8192}
	s := &AgentSystem{Config: cfg, providers: list}
	build := func(rc roles.RoleConfig) *llm.Client {
		t.Helper()
		c, ok := s.buildLLM(RoleOrchestrator, rc).(*llm.Client)
		if !ok {
			t.Fatal("buildLLM вернул не *llm.Client")
		}
		return c
	}

	// DeepSeek: deepseek-flash обновлён дополнением каталога (maxTokens/cost/thinkingLevelMap);
	// OpenAI-путь получает 16384 (лимит модели 393216 больше).
	c := build(roles.RoleConfig{Provider: "openai", BaseURL: "https://api.deepseek.com", Model: "deepseek-flash"})
	if c.OpenAIMaxTokens != 16384 {
		t.Errorf("deepseek-flash OpenAIMaxTokens = %d, want 16384", c.OpenAIMaxTokens)
	}
	if c.MaxTokensLimit != 393216 || c.MaxTokensField != "" || c.DisableReasoningEffort || c.PromptCaching || len(c.Headers) != 0 {
		t.Errorf("deepseek-flash лишние/неверные настройки: limit=%d %+v", c.MaxTokensLimit, c)
	}
	if c.CostRates.Input != 0.15 || c.CostRates.Output != 0.6 || c.CostRates.CacheRead != 0.003 {
		t.Errorf("deepseek-flash CostRates = %+v, want 0.15/0.6/0.003", c.CostRates)
	}
	if len(c.ReasoningEffortMap) == 0 || c.ReasoningEffortMap["minimal"] != "low" {
		t.Errorf("deepseek-flash ReasoningEffortMap = %v", c.ReasoningEffortMap)
	}

	// Дополненная модель deepseek-v4-pro: maxTokens/cost/thinkingLevelMap из каталога.
	c = build(roles.RoleConfig{Provider: "openai", BaseURL: "https://api.deepseek.com", Model: "deepseek-v4-pro"})
	if c.MaxTokensLimit != 393216 || c.OpenAIMaxTokens != 16384 {
		t.Errorf("deepseek-v4-pro limits = %d/%d, want 393216/16384", c.MaxTokensLimit, c.OpenAIMaxTokens)
	}
	if c.CostRates.Input != 0.66 || c.CostRates.Output != 1.98 || c.CostRates.CacheRead != 0.022 {
		t.Errorf("deepseek-v4-pro CostRates = %+v", c.CostRates)
	}
	if len(c.ReasoningEffortMap) == 0 || c.ReasoningEffortMap["minimal"] != "low" || c.ReasoningEffortMap["xhigh"] != "high" {
		t.Errorf("deepseek-v4-pro ReasoningEffortMap = %v", c.ReasoningEffortMap)
	}

	// Явный ARES_MAX_TOKENS важнее дефолта 16384, но клампится лимитом вывода модели.
	cfg.MaxTokens = 100000
	cfg.MaxTokensExplicit = true
	if got := build(roles.RoleConfig{Provider: "openai", BaseURL: "https://api.deepseek.com", Model: "deepseek-v4-pro"}).OpenAIMaxTokens; got != 100000 {
		t.Errorf("explicit MaxTokens=100000: OpenAIMaxTokens = %d, want 100000", got)
	}
	if got := build(roles.RoleConfig{Provider: "openai", BaseURL: "https://api.openai.com/v1", Model: "gpt-6.3-astra"}).OpenAIMaxTokens; got != 100000 {
		t.Errorf("explicit MaxTokens=100000, gpt-6.3-astra (limit 128000): OpenAIMaxTokens = %d, want 100000", got)
	}
	cfg.MaxTokens = 500000
	if got := build(roles.RoleConfig{Provider: "openai", BaseURL: "https://api.openai.com/v1", Model: "gpt-6.3-astra"}).OpenAIMaxTokens; got != 128000 {
		t.Errorf("explicit MaxTokens=500000: OpenAIMaxTokens = %d, want clamp 128000", got)
	}
	// Невалидный/отсутствующий ARES_MAX_TOKENS (Explicit=false) → снова дефолт 16384, не 8192.
	cfg.MaxTokens = 8192
	cfg.MaxTokensExplicit = false
	if got := build(roles.RoleConfig{Provider: "openai", BaseURL: "https://api.deepseek.com", Model: "deepseek-flash"}).OpenAIMaxTokens; got != 16384 {
		t.Errorf("default: OpenAIMaxTokens = %d, want 16384", got)
	}

	// Anthropic: prompt caching авто только на api.anthropic.com; OpenAIMaxTokens не выставляется.
	c = build(roles.RoleConfig{Provider: "anthropic", BaseURL: "https://api.anthropic.com", Model: "claude-sonnet-4-5"})
	if !c.PromptCaching || c.OpenAIMaxTokens != 0 || c.MaxTokensLimit != 0 {
		t.Errorf("anthropic claude-sonnet-4-5 = promptCache %v openAIMax %d limit %d", c.PromptCaching, c.OpenAIMaxTokens, c.MaxTokensLimit)
	}
	c = build(roles.RoleConfig{Provider: "anthropic", BaseURL: "https://api.anthropic.com", Model: "claude-opus-5-6"})
	if !c.PromptCaching || c.MaxTokensLimit != 128000 || c.OpenAIMaxTokens != 0 || c.CostRates.CacheWrite != 5 || c.CostRates.Output != 20 {
		t.Errorf("anthropic claude-opus-5-6 = promptCache %v limit %d openAIMax %d cost %+v", c.PromptCaching, c.MaxTokensLimit, c.OpenAIMaxTokens, c.CostRates)
	}
	c = build(roles.RoleConfig{Provider: "anthropic", BaseURL: "https://proxy.example", Model: "claude-sonnet-4-5"})
	if c.PromptCaching {
		t.Error("anthropic на чужом baseURL: PromptCaching = true, want false")
	}

	// MiniMax: anthropic API + BearerAuth из пресета.
	c = build(roles.RoleConfig{Provider: "anthropic", BaseURL: "https://api.minimax.io/anthropic/v1", Model: "MiniMax-M4"})
	if !c.BearerAuth || c.OpenAIMaxTokens != 0 {
		t.Errorf("minimax: BearerAuth=%v OpenAIMaxTokens=%d", c.BearerAuth, c.OpenAIMaxTokens)
	}

	// Z.AI: disableReasoningEffort из пресета.
	c = build(roles.RoleConfig{Provider: "openai", BaseURL: "https://api.z.ai/api/paas/v4", Model: "glm-5.4"})
	if !c.DisableReasoningEffort {
		t.Error("zai: DisableReasoningEffort = false, want true")
	}

	// Произвольный провайдер из списка (как из models.json): headers/maxTokensField/limit/map/cost.
	custom := []providers.Provider{{
		ID: "acme", API: "openai", BaseURL: "https://acme.example/v1",
		Headers:                map[string]string{"X-Org": "acme"},
		DisableReasoningEffort: true,
		MaxTokensField:         "max_completion_tokens",
		Models: []providers.ModelInfo{{
			ID: "tiny", MaxTokens: 4096,
			ThinkingLevelMap: map[string]string{"xhigh": "high"},
			Cost:             providers.ModelCost{Input: 1, Output: 2},
		}},
	}}
	s2 := &AgentSystem{Config: &config.Config{MaxTokens: 8192}, providers: custom}
	c = s2.buildLLM(RoleOrchestrator, roles.RoleConfig{Provider: "openai", BaseURL: "https://acme.example/v1", Model: "tiny"}).(*llm.Client)
	if c.Headers["X-Org"] != "acme" || !c.DisableReasoningEffort || c.MaxTokensField != "max_completion_tokens" {
		t.Errorf("custom provider opts: headers=%v disable=%v field=%q", c.Headers, c.DisableReasoningEffort, c.MaxTokensField)
	}
	if c.MaxTokensLimit != 4096 || c.OpenAIMaxTokens != 4096 {
		t.Errorf("custom limits = limit %d openAI %d, want 4096/4096", c.MaxTokensLimit, c.OpenAIMaxTokens)
	}
	if c.ReasoningEffortMap["xhigh"] != "high" || c.CostRates.Input != 1 || c.CostRates.Output != 2 {
		t.Errorf("custom model settings: map=%v cost=%+v", c.ReasoningEffortMap, c.CostRates)
	}

	// Без явного списка провайдеров buildLLM использует providers.Presets() (fallback).
	s3 := &AgentSystem{Config: &config.Config{MaxTokens: 8192}}
	c = s3.buildLLM(RoleOrchestrator, roles.RoleConfig{Provider: "openai", BaseURL: "https://api.deepseek.com", Model: "deepseek-v4-pro"}).(*llm.Client)
	if c.OpenAIMaxTokens != 16384 || c.MaxTokensLimit != 393216 || c.CostRates.Input != 0.66 {
		t.Errorf("fallback Presets settings: openAIMax=%d limit=%d cost=%+v", c.OpenAIMaxTokens, c.MaxTokensLimit, c.CostRates)
	}
}

// TestBuildLLMAppliesDetectedOutputLimit: при ARES_MODEL_CONTEXT_DETECT закэшированный
// провайдерский limit.output применяется как maxTokens — ставит MaxTokensLimit и клампит
// OpenAIMaxTokens (дефолт 16384 и явный ARES_MAX_TOKENS); без детекта — только каталог.
func TestBuildLLMAppliesDetectedOutputLimit(t *testing.T) {
	llm.ResetModelContextCache()
	t.Cleanup(llm.ResetModelContextCache)

	body := `{"data":[
		{"id":"small-out","limit":{"context":1000000,"output":4096}},
		{"id":"big-out","limit":{"context":1000000,"output":100000}},
		{"id":"anth-out","limit":{"context":200000,"output":8192}}
	]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	if lim, ok := llm.DetectModelLimits(context.Background(), srv.Client(), "openai", srv.URL, "", "small-out", 2*time.Second); !ok || lim.MaxOutput != 4096 {
		t.Fatalf("DetectModelLimits(small-out) = %+v, %v", lim, ok)
	}
	if _, ok := llm.DetectModelLimits(context.Background(), srv.Client(), "openai", srv.URL, "", "big-out", 2*time.Second); !ok {
		t.Fatal("DetectModelLimits(big-out) failed")
	}
	anthBody := `{"data":[{"id":"anth-out","limit":{"context":200000,"output":8192}}]}`
	anthSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(anthBody))
	}))
	t.Cleanup(anthSrv.Close)
	if lim, ok := llm.DetectModelLimits(context.Background(), anthSrv.Client(), "anthropic", anthSrv.URL, "", "anth-out", 2*time.Second); !ok || lim.MaxOutput != 8192 {
		t.Fatalf("DetectModelLimits(anth-out) = %+v, %v", lim, ok)
	}

	build := func(cfg *config.Config, rc roles.RoleConfig) *llm.Client {
		t.Helper()
		s := &AgentSystem{Config: cfg, providers: providers.Presets()}
		c, ok := s.buildLLM(RoleOrchestrator, rc).(*llm.Client)
		if !ok {
			t.Fatal("buildLLM вернул не *llm.Client")
		}
		return c
	}

	// Детект включён: 4096 клампит дефолт 16384 и явный ARES_MAX_TOKENS.
	on := &config.Config{ModelContextDetect: true}
	c := build(on, roles.RoleConfig{Provider: "openai", BaseURL: srv.URL, Model: "small-out"})
	if c.MaxTokensLimit != 4096 || c.OpenAIMaxTokens != 4096 {
		t.Errorf("small-out: limit=%d openAIMax=%d, want 4096/4096", c.MaxTokensLimit, c.OpenAIMaxTokens)
	}
	onExplicit := &config.Config{ModelContextDetect: true, MaxTokens: 50000, MaxTokensExplicit: true}
	c = build(onExplicit, roles.RoleConfig{Provider: "openai", BaseURL: srv.URL, Model: "small-out"})
	if c.MaxTokensLimit != 4096 || c.OpenAIMaxTokens != 4096 {
		t.Errorf("small-out explicit: limit=%d openAIMax=%d, want 4096/4096", c.MaxTokensLimit, c.OpenAIMaxTokens)
	}
	// Лимит больше дефолта: MaxTokensLimit из провайдера, OpenAIMaxTokens остаётся 16384.
	c = build(on, roles.RoleConfig{Provider: "openai", BaseURL: srv.URL, Model: "big-out"})
	if c.MaxTokensLimit != 100000 || c.OpenAIMaxTokens != 16384 {
		t.Errorf("big-out: limit=%d openAIMax=%d, want 100000/16384", c.MaxTokensLimit, c.OpenAIMaxTokens)
	}
	// Anthropic planner: MaxTokensLimit из limit.output, OpenAIMaxTokens не выставляется.
	c = build(on, roles.RoleConfig{Provider: "anthropic", BaseURL: anthSrv.URL, Model: "anth-out"})
	if c.MaxTokensLimit != 8192 || c.OpenAIMaxTokens != 0 {
		t.Errorf("anth-out: limit=%d openAIMax=%d, want 8192/0", c.MaxTokensLimit, c.OpenAIMaxTokens)
	}
	// Детект выключен: те же закэшированные лимиты не применяются, только каталог.
	off := &config.Config{}
	c = build(off, roles.RoleConfig{Provider: "openai", BaseURL: srv.URL, Model: "small-out"})
	if c.MaxTokensLimit != 0 || c.OpenAIMaxTokens != 16384 {
		t.Errorf("detect off: limit=%d openAIMax=%d, want 0/16384", c.MaxTokensLimit, c.OpenAIMaxTokens)
	}
}
