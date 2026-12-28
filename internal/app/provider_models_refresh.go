package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ares/internal/fsutil"
	"ares/internal/i18n"
	"ares/internal/llm"
	"ares/internal/providers"
	"ares/internal/roles"
	"ares/internal/security"
)

// ProviderModelsRefresh — сводка обновления каталога моделей провайдера по GET /models
// (dry-run, без записи): найденные chat-модели, новые, обновлённые и отсутствующие в API.
type ProviderModelsRefresh struct {
	ProviderID string
	Fetched    []llm.RemoteModel
	Added      []string
	Updated    []string
	Missing    []string // текущие модели, которых нет в API (не удаляются)
}

const providerModelsRefreshTimeout = 30 * time.Second

func providerModelsLang(r *Runtime) string {
	lang := i18n.Normalize(r.Config.Lang)
	if lang == "" {
		lang = i18n.Lang()
	}
	return lang
}

func sanitizeProviderModelsErr(err error) error {
	if err == nil {
		return nil
	}
	return errors.New(security.MaskURLSecrets(security.Redact(err.Error())))
}

// loadProviderForRefresh загружает список провайдеров (пресеты + models.json), находит
// провайдера по ID (EqualFold) и выбирает Base URL (явный override или из каталога).
func (r *Runtime) loadProviderForRefresh(providerID, baseURL string) (providers.Provider, string, string, error) {
	if r == nil {
		return providers.Provider{}, "", "", errors.New("app: нет рантайма")
	}
	lang := providerModelsLang(r)
	list, err := providers.Load(r.SettingsDir)
	if err != nil {
		return providers.Provider{}, "", lang, sanitizeProviderModelsErr(err)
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
		return providers.Provider{}, "", lang, errors.New(i18n.T(lang, "tui.providers.unknown", providerID))
	}
	base := strings.TrimSpace(p.BaseURL)
	if ov := strings.TrimSpace(baseURL); ov != "" {
		base = ov
	}
	if base == "" {
		return providers.Provider{}, "", lang, errors.New(i18n.T(lang, "tui.providers.noBaseURL", p.Name))
	}
	return p, base, lang, nil
}

// filterChatModels оставляет chat-модели (Type не embedding/decision, регистр не важен;
// пустой Type — как у DeepSeek — остаётся), убирает пустые id и дубли, сохраняя порядок API.
func filterChatModels(models []llm.RemoteModel) []llm.RemoteModel {
	out := make([]llm.RemoteModel, 0, len(models))
	seen := map[string]bool{}
	for _, m := range models {
		id := strings.TrimSpace(m.ID)
		if id == "" || seen[id] {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(m.Type)) {
		case "embedding", "decision":
			continue
		}
		seen[id] = true
		m.ID = id
		out = append(out, m)
	}
	return out
}

func (r *Runtime) fetchProviderModelsFor(ctx context.Context, p providers.Provider, baseURL, lang string) ([]llm.RemoteModel, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	m := strings.TrimSpace(p.DefaultModel)
	if m == "" && len(p.Models) > 0 {
		m = strings.TrimSpace(p.Models[0].ID)
	}
	probeRC := roles.RoleConfig{Name: "probe", Provider: p.API, ProviderID: p.ID, Model: m, BaseURL: baseURL}
	key := r.ResolveRoleAPIKey("probe", probeRC)
	if strings.TrimSpace(key) != "" {
		security.RegisterSecret(key)
	}
	timeout := time.Duration(r.Config.LLMTimeout) * time.Second
	if timeout <= 0 || timeout > providerModelsRefreshTimeout {
		timeout = providerModelsRefreshTimeout
	}
	fetched, err := llm.FetchProviderModels(ctx, r.httpClient, p.API, baseURL, key, timeout)
	if err != nil {
		return nil, sanitizeProviderModelsErr(err)
	}
	chat := filterChatModels(fetched)
	if len(chat) == 0 {
		return nil, errors.New(i18n.T(lang, "tui.providers.modelsRefreshEmpty"))
	}
	return chat, nil
}

// FetchProviderModels запрашивает список chat-моделей провайдера (GET <base>/models,
// ключ из бакета провайдера) без записи в models.json. Ошибки маскируются (Redact +
// MaskURLSecrets); пустой список chat-моделей — ошибка.
func (r *Runtime) FetchProviderModels(ctx context.Context, providerID, baseURL string) ([]llm.RemoteModel, error) {
	p, base, lang, err := r.loadProviderForRefresh(providerID, baseURL)
	if err != nil {
		return nil, err
	}
	return r.fetchProviderModelsFor(ctx, p, base, lang)
}

// RefreshProviderModels — dry-run сводка: запрашивает модели и сравнивает с текущими
// моделями провайдера (p.Models): Added — новых нет в каталоге, Updated — существующие с
// изменившимися ContextWindow/MaxOutput (>0 из API), Missing — текущие, которых нет в API
// (только для сводки, не удаляются). Ничего не пишет.
func (r *Runtime) RefreshProviderModels(ctx context.Context, providerID, baseURL string) (ProviderModelsRefresh, error) {
	p, base, lang, err := r.loadProviderForRefresh(providerID, baseURL)
	if err != nil {
		return ProviderModelsRefresh{}, err
	}
	fetched, err := r.fetchProviderModelsFor(ctx, p, base, lang)
	if err != nil {
		return ProviderModelsRefresh{}, err
	}
	res := ProviderModelsRefresh{ProviderID: p.ID, Fetched: fetched}
	current := make(map[string]providers.ModelInfo, len(p.Models))
	for _, m := range p.Models {
		current[m.ID] = m
	}
	seenFetched := make(map[string]bool, len(fetched))
	for _, fm := range fetched {
		seenFetched[fm.ID] = true
		cur, ok := current[fm.ID]
		if !ok {
			res.Added = append(res.Added, fm.ID)
			continue
		}
		if (fm.ContextWindow > 0 && fm.ContextWindow != cur.Context) || (fm.MaxOutput > 0 && fm.MaxOutput != cur.MaxTokens) {
			res.Updated = append(res.Updated, fm.ID)
		}
	}
	for _, m := range p.Models {
		if !seenFetched[m.ID] {
			res.Missing = append(res.Missing, m.ID)
		}
	}
	return res, nil
}

func isBuiltinProviderID(id string) bool {
	for _, p := range providers.Presets() {
		if strings.EqualFold(p.ID, id) {
			return true
		}
	}
	return false
}

func jsonStringRaw(s string) json.RawMessage {
	b, _ := json.Marshal(s)
	return b
}

func jsonIntRaw(n int) json.RawMessage {
	b, _ := json.Marshal(n)
	return b
}

// modelInfoRawJSON сериализует ModelInfo пресета в объект модели models.json (id, desc,
// context, maxTokens, noReasoningEffort, thinkingLevelMap, cost, hidden), чтобы патч
// провайдера сохранил поля встроенных моделей.
func modelInfoRawJSON(m providers.ModelInfo) (json.RawMessage, error) {
	obj := map[string]json.RawMessage{"id": jsonStringRaw(m.ID)}
	if m.Desc != "" {
		obj["desc"] = jsonStringRaw(m.Desc)
	}
	if m.Context > 0 {
		obj["context"] = jsonIntRaw(m.Context)
	}
	if m.MaxTokens > 0 {
		obj["maxTokens"] = jsonIntRaw(m.MaxTokens)
	}
	if m.NoReasoningEffort {
		obj["noReasoningEffort"] = json.RawMessage("true")
	}
	if len(m.ThinkingLevelMap) > 0 {
		b, err := json.Marshal(m.ThinkingLevelMap)
		if err != nil {
			return nil, err
		}
		obj["thinkingLevelMap"] = b
	}
	cost := map[string]float64{}
	if m.Cost.Input > 0 {
		cost["input"] = m.Cost.Input
	}
	if m.Cost.Output > 0 {
		cost["output"] = m.Cost.Output
	}
	if m.Cost.CacheRead > 0 {
		cost["cacheRead"] = m.Cost.CacheRead
	}
	if m.Cost.CacheWrite > 0 {
		cost["cacheWrite"] = m.Cost.CacheWrite
	}
	if len(cost) > 0 {
		b, err := json.Marshal(cost)
		if err != nil {
			return nil, err
		}
		obj["cost"] = b
	}
	if m.Hidden {
		obj["hidden"] = json.RawMessage("true")
	}
	return json.Marshal(obj)
}

// ApplyProviderModelsRefresh мержит полученные модели в <settingsDir>/models.json:
// существующие модели провайдера сохраняют свои поля (desc, cost, thinkingLevelMap,
// maxTokensField, noReasoningEffort, hidden и неизвестные поля), обновляются только
// context/maxTokens при >0 из API; новые модели добавляются в конец (id, context,
// maxTokens, desc из Name/Description/Family); модели, отсутствующие в API, и другие
// провайдеры/поля не трогаются. Запись атомарная (fsutil.WriteFileAtomic); при ошибке
// валидации/записи models.json остаётся прежним. Возвращает (added, updated).
func (r *Runtime) ApplyProviderModelsRefresh(providerID string, fetched []llm.RemoteModel) (int, int, error) {
	if r == nil {
		return 0, 0, errors.New("app: нет рантайма")
	}
	lang := providerModelsLang(r)
	list, err := providers.Load(r.SettingsDir)
	if err != nil {
		return 0, 0, sanitizeProviderModelsErr(err)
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
		return 0, 0, errors.New(i18n.T(lang, "tui.providers.unknown", providerID))
	}
	chat := filterChatModels(fetched)
	existing, err := providers.ExistingProviderFields(r.SettingsDir, p.ID)
	if err != nil {
		return 0, 0, sanitizeProviderModelsErr(err)
	}
	rawByID := map[string]map[string]json.RawMessage{}
	if rawModels := existing["models"]; len(rawModels) > 0 && string(rawModels) != "null" {
		var listRaw []json.RawMessage
		if json.Unmarshal(rawModels, &listRaw) == nil {
			for _, rm := range listRaw {
				var obj map[string]json.RawMessage
				if json.Unmarshal(rm, &obj) != nil || obj == nil {
					continue
				}
				var mid string
				if raw, ok := obj["id"]; ok {
					_ = json.Unmarshal(raw, &mid)
				}
				mid = strings.TrimSpace(mid)
				if mid == "" {
					continue
				}
				rawByID[mid] = obj
			}
		}
	}
	fetchedByID := make(map[string]llm.RemoteModel, len(chat))
	for _, fm := range chat {
		if _, dup := fetchedByID[fm.ID]; !dup {
			fetchedByID[fm.ID] = fm
		}
	}

	added, updated := 0, 0
	seen := map[string]bool{}
	out := make([]json.RawMessage, 0, len(p.Models)+len(chat))
	for _, m := range p.Models {
		if m.ID == "" || seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		var obj map[string]json.RawMessage
		if raw, ok := rawByID[m.ID]; ok {
			obj = make(map[string]json.RawMessage, len(raw)+2)
			for k, v := range raw {
				obj[k] = v
			}
		} else {
			raw, err := modelInfoRawJSON(m)
			if err != nil {
				return 0, 0, sanitizeProviderModelsErr(err)
			}
			obj = map[string]json.RawMessage{}
			if err := json.Unmarshal(raw, &obj); err != nil {
				return 0, 0, sanitizeProviderModelsErr(err)
			}
		}
		obj["id"] = jsonStringRaw(m.ID)
		changed := false
		if fm, ok := fetchedByID[m.ID]; ok {
			if fm.ContextWindow > 0 && fm.ContextWindow != m.Context {
				obj["context"] = jsonIntRaw(fm.ContextWindow)
				delete(obj, "contextWindow")
				delete(obj, "context_window")
				delete(obj, "contextLength")
				delete(obj, "context_length")
				changed = true
			}
			if fm.MaxOutput > 0 && fm.MaxOutput != m.MaxTokens {
				obj["maxTokens"] = jsonIntRaw(fm.MaxOutput)
				changed = true
			}
		}
		if changed {
			updated++
		}
		raw, err := json.Marshal(obj)
		if err != nil {
			return 0, 0, sanitizeProviderModelsErr(err)
		}
		out = append(out, raw)
	}
	for _, fm := range chat {
		if seen[fm.ID] {
			continue
		}
		seen[fm.ID] = true
		obj := map[string]json.RawMessage{"id": jsonStringRaw(fm.ID)}
		desc := strings.TrimSpace(fm.Name)
		if desc == "" {
			desc = strings.TrimSpace(fm.Description)
		}
		if desc == "" {
			desc = strings.TrimSpace(fm.Family)
		}
		if desc != "" && desc != fm.ID {
			obj["desc"] = jsonStringRaw(desc)
		}
		if fm.ContextWindow > 0 {
			obj["context"] = jsonIntRaw(fm.ContextWindow)
		}
		if fm.MaxOutput > 0 {
			obj["maxTokens"] = jsonIntRaw(fm.MaxOutput)
		}
		raw, err := json.Marshal(obj)
		if err != nil {
			return 0, 0, sanitizeProviderModelsErr(err)
		}
		out = append(out, raw)
		added++
	}

	patch := map[string]any{"models": out}
	if len(existing) == 0 && !isBuiltinProviderID(p.ID) {
		// Защита от исчезнувшей записи не-пресетного провайдера: полный валидный патч.
		patch["api"] = p.API
		patch["baseUrl"] = p.BaseURL
		patch["name"] = p.Name
		if strings.TrimSpace(p.DefaultModel) != "" {
			patch["defaultModel"] = p.DefaultModel
		}
		if !p.NeedsKey {
			patch["needsKey"] = false
		}
	}
	merged, err := providers.BuildMergedModelsJSON(r.SettingsDir, map[string]map[string]any{p.ID: patch})
	if err != nil {
		return 0, 0, sanitizeProviderModelsErr(err)
	}
	if err := os.MkdirAll(r.SettingsDir, 0o755); err != nil {
		return 0, 0, sanitizeProviderModelsErr(err)
	}
	modelsPath := filepath.Join(r.SettingsDir, "models.json")
	oldBytes, readErr := os.ReadFile(modelsPath)
	oldExisted := readErr == nil
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		return 0, 0, sanitizeProviderModelsErr(readErr)
	}
	if err := fsutil.WriteFileAtomic(modelsPath, merged, 0o600); err != nil {
		return 0, 0, sanitizeProviderModelsErr(err)
	}
	if _, err := providers.Load(r.SettingsDir); err != nil {
		if oldExisted {
			_ = fsutil.WriteFileAtomic(modelsPath, oldBytes, 0o600)
		} else {
			_ = os.Remove(modelsPath)
		}
		return 0, 0, sanitizeProviderModelsErr(err)
	}
	return added, updated, nil
}
