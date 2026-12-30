package providers

import "strings"

// ModelRuntimeSettings — эффективные рантайм-настройки провайдера/модели для LLM-клиента.
type ModelRuntimeSettings struct {
	Headers                map[string]string // клон map заголовков провайдера
	DisableReasoningEffort bool
	ThinkingLevelMap       map[string]string // клон map модели (уровень → reasoning_effort)
	MaxTokens              int               // лимит вывода модели (0 — неизвестно)
	MaxTokensField         string            // "" | "max_tokens" | "max_completion_tokens"
	AnthropicBearerAuth    bool
	PromptCachingEnabled   bool
	ReasoningContentEcho   *bool // nil = авто-детект (buildLLM); true/false = принудительно
	Cost                   ModelCost
}

// ResolveModelRuntimeSettings разрешает рантайм-настройки по списку провайдеров
// (пресеты + models.json): провайдер — через MatchIn(api, baseURL), модель — по id
// (точное → без учёта регистра → по последнему сегменту после "/"). Неизвестный
// endpoint → безопасные дефолты (старое поведение клиента).
func ResolveModelRuntimeSettings(list []Provider, api, baseURL, model string) ModelRuntimeSettings {
	var res ModelRuntimeSettings
	p, ok := MatchIn(list, api, baseURL)
	if !ok {
		return res
	}
	res.Headers = cloneStringMap(p.Headers)
	res.DisableReasoningEffort = p.DisableReasoningEffort
	res.MaxTokensField = p.MaxTokensField
	res.AnthropicBearerAuth = p.BearerAuth
	if p.PromptCaching != nil {
		res.PromptCachingEnabled = *p.PromptCaching
	} else {
		res.PromptCachingEnabled = strings.EqualFold(strings.TrimSpace(api), "anthropic") &&
			strings.Contains(strings.ToLower(baseURL), "api.anthropic.com")
	}
	if p.ReasoningContentEcho != nil {
		res.ReasoningContentEcho = cloneBoolPtr(p.ReasoningContentEcho)
	}
	if m := modelInfoIn(p.Models, model); m != nil {
		if m.NoReasoningEffort {
			res.DisableReasoningEffort = true
		}
		res.ThinkingLevelMap = cloneStringMap(m.ThinkingLevelMap)
		res.MaxTokens = m.MaxTokens
		res.Cost = m.Cost
	}
	return res
}

// modelInfoIn ищет модель в списке моделей провайдера: точное id → без учёта регистра →
// по последнему сегменту после "/" (в обе стороны); первая найденная в первом совпавшем тире.
func modelInfoIn(models []ModelInfo, model string) *ModelInfo {
	model = strings.TrimSpace(model)
	if model == "" || len(models) == 0 {
		return nil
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
		for i := range models {
			if match(models[i].ID) {
				return &models[i]
			}
		}
	}
	return nil
}
