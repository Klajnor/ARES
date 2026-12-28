package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"ares/internal/i18n"
	"ares/internal/providers"
	"ares/internal/roles"
	"ares/internal/security"
)

// ProviderProbeResult — итог живой пробы подключения провайдера (без секретов).
type ProviderProbeResult struct {
	ProviderID string `json:"provider_id"`
	Provider   string `json:"provider"` // отображаемое имя провайдера (p.Name)
	Model      string `json:"model"`
	BaseURL    string `json:"base_url"` // маскированный URL (MaskURLSecrets)
	OK         bool   `json:"ok"`
	LatencyMs  int64  `json:"latency_ms"`
	Error      string `json:"error,omitempty"`
	KeySource  string `json:"key_source"`         // db | env | none | local
	KeyName    string `json:"key_name,omitempty"` // имя ключа в БД или имя env-переменной (безопасно)
	KeyHint    string `json:"key_hint,omitempty"` // …last4 только для ключа из БД (безопасно)
}

// ProbeProvider отправляет минимальный запрос (через общий selfConfigProbeTarget/probeSelfConfigModel)
// выбранному провайдеру с ключом именно его бакета (ResolveRoleAPIKey). Секреты и URL в
// результате/ошибках маскируются (Redact + MaskURLSecrets); сам ключ нигде не возвращается.
func (r *Runtime) ProbeProvider(ctx context.Context, providerID, model string) (ProviderProbeResult, error) {
	if r == nil {
		return ProviderProbeResult{}, errors.New("app: нет рантайма")
	}
	lang := i18n.Normalize(r.Config.Lang)
	if lang == "" {
		lang = i18n.Lang()
	}
	list, err := providers.Load(r.SettingsDir)
	if err != nil {
		return ProviderProbeResult{}, errors.New(security.MaskURLSecrets(err.Error()))
	}
	id := strings.TrimSpace(providerID)
	var p providers.Provider
	found := false
	for _, item := range list {
		if strings.EqualFold(item.ID, id) {
			p = item
			found = true
			break
		}
	}
	if !found {
		return ProviderProbeResult{}, errors.New(i18n.T(lang, "tui.providers.unknown", providerID))
	}
	baseURL := strings.TrimSpace(p.BaseURL)
	if baseURL == "" {
		return ProviderProbeResult{}, errors.New(i18n.T(lang, "tui.providers.noBaseURL", p.Name))
	}
	m := strings.TrimSpace(model)
	if m == "" {
		m = strings.TrimSpace(p.DefaultModel)
	}
	if m == "" && len(p.Models) > 0 {
		m = strings.TrimSpace(p.Models[0].ID)
	}
	if m == "" {
		return ProviderProbeResult{}, errors.New(i18n.T(lang, "tui.providers.modelRequired", p.Name))
	}
	if ctx == nil {
		ctx = context.Background()
	}
	status := r.ProviderKeyStatus(p)
	res := ProviderProbeResult{
		ProviderID: p.ID,
		Provider:   p.Name,
		Model:      m,
		BaseURL:    security.MaskURLSecrets(baseURL),
		KeySource:  status.Source,
	}
	if status.Source == "db" {
		res.KeyName = status.KeyName
		res.KeyHint = status.Hint
	} else if status.Source == "env" {
		res.KeyName = status.EnvName
	}
	if err := ctx.Err(); err != nil {
		res.Error = security.MaskURLSecrets(err.Error())
		return res, nil
	}
	probeRC := roles.RoleConfig{
		Name:       "probe",
		Provider:   p.API,
		ProviderID: p.ID,
		Model:      m,
		BaseURL:    baseURL,
	}
	key := r.ResolveRoleAPIKey("probe", probeRC)
	if strings.TrimSpace(key) != "" {
		security.RegisterSecret(key)
	}
	timeout := r.Config.LLMTimeout
	if timeout <= 0 || timeout > 60 {
		timeout = 60
	}
	start := time.Now()
	// Заголовки/bearerAuth/maxTokensField и прочие рантайм-настройки models.json —
	// как у AgentSystem.buildLLM, иначе провайдеры с авторизацией через header
	// падают с 401 на пробе, хотя реальный агент работает.
	rs := providers.ResolveModelRuntimeSettings(list, p.API, baseURL, m)
	pr := r.probeSelfConfigModel(ctx, selfConfigProbeTarget{
		Provider: p.API,
		BaseURL:  baseURL,
		Model:    m,
		APIKey:   key,
		Timeout:  timeout,
		Runtime:  &rs,
	})
	res.LatencyMs = time.Since(start).Milliseconds()
	res.OK = pr.OK
	if !pr.OK {
		res.Error = security.MaskURLSecrets(pr.Error)
	}
	return res, nil
}
