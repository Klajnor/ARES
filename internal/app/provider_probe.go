package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"ares/internal/buildinfo"
	"ares/internal/fsutil"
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
	KeySource  string `json:"key_source"`         // db | env | none | local | candidate
	KeyName    string `json:"key_name,omitempty"` // имя ключа в БД или имя env-переменной (безопасно)
	KeyHint    string `json:"key_hint,omitempty"` // …last4 только для ключа из БД (безопасно)
}

// ProbeProvider отправляет минимальный запрос (через общий selfConfigProbeTarget/probeSelfConfigModel)
// выбранному провайдеру с ключом именно его бакета (ResolveRoleAPIKey). Секреты и URL в
// результате/ошибках маскируются (Redact + MaskURLSecrets); сам ключ нигде не возвращается.
func (r *Runtime) ProbeProvider(ctx context.Context, providerID, model string) (ProviderProbeResult, error) {
	return r.probeProviderInternal(ctx, providerID, model, "", nil)
}

// ProbeProviderWithKey проверяет указанный кандидатный ключ провайдера, не читая его из БД и НЕ сохраняя его.
// Пустой apiKey — эквивалент проверки текущего ключа (ProbeProvider).
func (r *Runtime) ProbeProviderWithKey(ctx context.Context, providerID, model, apiKey string) (ProviderProbeResult, error) {
	cand := strings.TrimSpace(apiKey)
	if cand == "" {
		return r.ProbeProvider(ctx, providerID, model)
	}
	return r.probeProviderInternal(ctx, providerID, model, "", &cand)
}

// ProbeProviderWithKeyAt — то же, но с явным Base URL (пусто — Base URL провайдера из
// каталога): поток Connect проверяет именно тот endpoint, который пользователь ввёл на
// шаге Base URL, до сохранения настроек.
func (r *Runtime) ProbeProviderWithKeyAt(ctx context.Context, providerID, model, baseURL, apiKey string) (ProviderProbeResult, error) {
	cand := strings.TrimSpace(apiKey)
	var ptr *string
	if cand != "" {
		ptr = &cand
	}
	return r.probeProviderInternal(ctx, providerID, model, baseURL, ptr)
}

// openCodeGoPathIndex ищет сегмент /inference/go в пути URL: после него должен
// идти конец пути или "/", иначе /inference/go-something не считается (граница сегмента).
func openCodeGoPathIndex(path string) int {
	const seg = "/inference/go"
	from := 0
	for {
		i := strings.Index(path[from:], seg)
		if i < 0 {
			return -1
		}
		i += from
		end := i + len(seg)
		if end == len(path) || path[end] == '/' {
			return i
		}
		from = i + 1
	}
}

// openCodeGoUsageURL строит бесплатный GET <go base>/inference/go/v1/usage из Base URL
// пресета opencode-go (или совместимого endpoint'а с сегментом /inference/go в пути).
func openCodeGoUsageURL(baseURL string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || u == nil {
		return "", false
	}
	idx := openCodeGoPathIndex(u.Path)
	if idx < 0 {
		return "", false
	}
	u2 := *u
	u2.Path = u.Path[:idx] + "/inference/go/v1/usage"
	u2.RawPath = ""
	u2.RawQuery = ""
	u2.ForceQuery = false
	u2.Fragment = ""
	u2.User = nil
	return u2.String(), true
}

// isOpenCodeGoPresetOrURL — провайдер OpenCode Go по ID пресета или по endpoint'у
// (сегмент /inference/go в пути, не префикс /inference/go-something).
func isOpenCodeGoPresetOrURL(p providers.Provider, baseURL string) bool {
	if strings.EqualFold(strings.TrimSpace(p.ID), "opencode-go") {
		return true
	}
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || u == nil {
		return false
	}
	return strings.EqualFold(u.Hostname(), "opencode.ai") && openCodeGoPathIndex(u.Path) >= 0
}

// openCodeGoErrorMessage достаёт message из тела ответа ({"error":{"message":...}},
// {"error":"..."}, {"message":...}), иначе возвращает сырое тело.
func openCodeGoErrorMessage(text string) string {
	var data struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
	}
	if err := json.Unmarshal([]byte(text), &data); err == nil {
		trimmed := []byte(strings.TrimSpace(string(data.Error)))
		if len(trimmed) > 0 && trimmed[0] == '"' {
			var s string
			if json.Unmarshal(trimmed, &s) == nil && strings.TrimSpace(s) != "" {
				return s
			}
		}
		if len(trimmed) > 0 {
			var nested struct {
				Message string `json:"message"`
			}
			if json.Unmarshal(trimmed, &nested) == nil && strings.TrimSpace(nested.Message) != "" {
				return nested.Message
			}
		}
		if strings.TrimSpace(data.Message) != "" {
			return data.Message
		}
	}
	return text
}

// checkOpenCodeGoUsage — бесплатный GET /inference/go/v1/usage: 401 = невалидный/истёкший/
// отозванный ключ, 403 = ключ валиден, но нет подписки Go. Прочие статусы и сетевые ошибки
// не прерывают пробу (fallback на chat-пробу). Секрет не возвращается и не логируется.
func (r *Runtime) checkOpenCodeGoUsage(ctx context.Context, usageURL, key, sessionID string, timeout int) (int, string, error) {
	d := 15 * time.Second
	if t := time.Duration(timeout) * time.Second; t > 0 && t < d {
		d = t
	}
	gctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	req, err := http.NewRequestWithContext(gctx, http.MethodGet, usageURL, nil)
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	ver := strings.TrimLeft(strings.TrimSpace(buildinfo.Version), "vV")
	if ver == "" {
		ver = "dev"
	}
	req.Header.Set("User-Agent", "ares/"+ver)
	req.Header.Set("x-opencode-session", sessionID)
	hc := r.httpClient
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	body, rerr := io.ReadAll(io.LimitReader(resp.Body, 32<<10))
	if rerr != nil {
		body = nil
	}
	excerpt := strings.TrimSpace(openCodeGoErrorMessage(string(body)))
	// Маскируем ДО обрезки, чтобы секрет на границе не утёк.
	excerpt = security.Redact(security.MaskURLs(excerpt))
	excerpt = fsutil.CutRunes(excerpt, 300)
	return resp.StatusCode, excerpt, nil
}

func (r *Runtime) probeProviderInternal(ctx context.Context, providerID, model, baseURLOverride string, candidateKey *string) (ProviderProbeResult, error) {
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
	if ov := strings.TrimSpace(baseURLOverride); ov != "" {
		baseURL = ov
	}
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
	res := ProviderProbeResult{
		ProviderID: p.ID,
		Provider:   p.Name,
		Model:      m,
		BaseURL:    security.MaskURLSecrets(baseURL),
	}
	var key string
	if candidateKey != nil {
		key = strings.TrimSpace(*candidateKey)
		res.KeySource = "candidate"
	} else {
		status := r.ProviderKeyStatus(p)
		res.KeySource = status.Source
		if status.Source == "db" {
			res.KeyName = status.KeyName
			res.KeyHint = status.Hint
		} else if status.Source == "env" {
			res.KeyName = status.EnvName
		}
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
	if candidateKey == nil {
		key = r.ResolveRoleAPIKey("probe", probeRC)
	}
	if strings.TrimSpace(key) != "" {
		security.RegisterSecret(key)
	}
	timeout := r.Config.LLMTimeout
	if timeout <= 0 || timeout > 60 {
		timeout = 60
	}
	start := time.Now()
	sessionID := "ses_probe_" + fsutil.RandomHex(8)
	// OpenCode Go: сначала бесплатная проверка ключа на /inference/go/v1/usage, чтобы 401/403
	// вернуть сразу (без тратящего токены chat-запроса) и с точной причиной.
	if strings.TrimSpace(key) != "" && isOpenCodeGoPresetOrURL(p, baseURL) {
		if usageURL, ok := openCodeGoUsageURL(baseURL); ok {
			code, excerpt, uerr := r.checkOpenCodeGoUsage(ctx, usageURL, key, sessionID, timeout)
			if uerr == nil {
				switch code {
				case http.StatusUnauthorized:
					res.LatencyMs = time.Since(start).Milliseconds()
					res.OK = false
					res.Error = i18n.T(lang, "app.probe.go401")
					return res, nil
				case http.StatusForbidden:
					res.LatencyMs = time.Since(start).Milliseconds()
					res.OK = false
					res.Error = i18n.T(lang, "app.probe.go403", excerpt)
					return res, nil
				}
			}
		}
	}
	// Заголовки/bearerAuth/maxTokensField и прочие рантайм-настройки models.json —
	// как у AgentSystem.buildLLM, иначе провайдеры с авторизацией через header
	// падают с 401 на пробе, хотя реальный агент работает.
	rs := providers.ResolveModelRuntimeSettings(list, p.API, baseURL, m)
	pr := r.probeSelfConfigModel(ctx, selfConfigProbeTarget{
		Provider:  p.API,
		BaseURL:   baseURL,
		Model:     m,
		APIKey:    key,
		Timeout:   timeout,
		Runtime:   &rs,
		SessionID: sessionID,
	})
	res.LatencyMs = time.Since(start).Milliseconds()
	res.OK = pr.OK
	if !pr.OK {
		res.Error = security.MaskURLSecrets(pr.Error)
	}
	return res, nil
}
