package tui

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"ares/internal/app"
	"ares/internal/config"
	"ares/internal/fsutil"
	"ares/internal/i18n"
	"ares/internal/llm"
	"ares/internal/providers"
	"ares/internal/security"
	"ares/internal/storage"
	"ares/internal/tools/builtin"
)

// ---------------- общие хелперы настроек/моделей ----------------

// loadProviderList загружает список провайдеров (встроенные + models.json);
// при ошибке возвращает встроенные пресеты и ошибку для показа.
func loadProviderList(rt *app.Runtime) ([]providers.Provider, error) {
	list, err := providers.Load(rt.SettingsDir)
	if err != nil {
		return providers.Presets(), err
	}
	return list, nil
}

// sessionDetailsProviders — список провайдеров для строк «провайдер/модель» в деталях
// сессии (models.json поверх пресетов); ошибка загрузки → встроенные пресеты.
func sessionDetailsProviders(rt *app.Runtime) []providers.Provider {
	if rt == nil {
		return providers.Presets()
	}
	list, _ := loadProviderList(rt)
	return list
}

// providerLoadErrorText — локализованный текст ошибки загрузки models.json.
func providerLoadErrorText(lang string, err error) string {
	return i18n.T(lang, "tui.providers.loadError", security.MaskURLs(security.Redact(err.Error())))
}

// providerList — список провайдеров для полноэкранных меню; ошибку показывает
// в транскрипте и возвращает встроенные пресеты.
func (a *fsApp) providerList() []providers.Provider {
	list, err := loadProviderList(a.rt)
	if err != nil {
		a.addError(errors.New(providerLoadErrorText(a.lang, err)))
	}
	return list
}

// findProvider ищет провайдера в списке по ID без учёта регистра.
func findProvider(list []providers.Provider, id string) (providers.Provider, bool) {
	id = strings.TrimSpace(id)
	for _, p := range list {
		if strings.EqualFold(p.ID, id) {
			return p, true
		}
	}
	return providers.Provider{}, false
}

// resolvedModelArg — разобранный аргумент /model: либо пресет provider/model,
// либо свободный id модели для текущего провайдера.
type resolvedModelArg struct {
	provider string
	baseURL  string
	model    string
	apiKey   string // ключ провайдера из models.json (пусто — не менять)
	presetID string // ID пресета для provider_keys (пусто — не определён)
	preset   bool
}

// resolveModelArg разбирает /model <arg> по загруженному списку провайдеров:
// (a) arg — модель текущего пресета → только ARES_MODEL (например, id
// OpenRouter с косой чертой); (b) "presetID/model" известного пресета с
// непустым BaseURL (кроме custom) → провайдер + base URL + модель; (c) иначе —
// ARES_MODEL для текущего провайдера. Пустая модель после "presetID/" — ошибка.
func resolveModelArg(cfg config.Config, list []providers.Provider, arg, lang string) (resolvedModelArg, error) {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return resolvedModelArg{}, errors.New(i18n.T(lang, "tui.login.modelRequired"))
	}
	current, hasCurrent := providers.MatchIn(list, cfg.Provider, cfg.BaseURL)
	if hasCurrent {
		for _, m := range providers.ModelsForIn(list, cfg.Provider, cfg.BaseURL) {
			if m.ID == arg {
				return resolvedModelArg{model: arg, apiKey: current.APIKey, presetID: current.ID}, nil
			}
		}
	}
	if id, rest, ok := strings.Cut(arg, "/"); ok {
		if p, found := findProvider(list, id); found && p.ID != "custom" && strings.TrimSpace(p.BaseURL) != "" {
			rest = strings.TrimSpace(rest)
			if rest == "" {
				return resolvedModelArg{}, errors.New(i18n.T(lang, "tui.model.emptyAfterPreset", p.ID))
			}
			return resolvedModelArg{provider: p.API, baseURL: p.BaseURL, model: rest, apiKey: p.APIKey, presetID: p.ID, preset: true}, nil
		}
	}
	if hasCurrent {
		return resolvedModelArg{model: arg, apiKey: current.APIKey, presetID: current.ID}, nil
	}
	return resolvedModelArg{model: arg}, nil
}

// providerDisplayName — имя пресета по текущим provider/baseURL (иначе API).
func providerDisplayName(list []providers.Provider, provider, baseURL string) string {
	if p, ok := providers.MatchIn(list, provider, baseURL); ok {
		return p.Name
	}
	return provider
}

// providerRef — идентификатор провайдера для строк «провайдер/модель»: id пресета
// (deepseek, openai, …) по (api, baseURL), иначе сам api.
func providerRef(list []providers.Provider, api, baseURL string) string {
	return providers.Ref(list, api, baseURL)
}

// displayURL — URL для показа в кадре: учётные данные маскируются.
func displayURL(raw string) string {
	return security.MaskURL(strings.TrimSpace(raw))
}

// validHTTPURL — http(s) URL с непустым хостом (https:// — невалиден).
func validHTTPURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	return (scheme == "http" || scheme == "https") && strings.TrimSpace(u.Host) != ""
}

// modelItemDesc — описание модели в списках /model и /login (current/default).
func modelItemDesc(lang, providerName string, p providers.Provider, m providers.ModelInfo, current bool) string {
	parts := make([]string, 0, 4)
	if current {
		parts = append(parts, i18n.T(lang, "tui.model.current"))
	}
	if providerName != "" {
		parts = append(parts, providerName)
	}
	if m.Desc != "" {
		parts = append(parts, m.Desc)
	}
	if p.DefaultModel != "" && m.ID == p.DefaultModel {
		parts = append(parts, i18n.T(lang, "tui.model.default"))
	}
	return strings.Join(parts, " · ")
}

// persistModelArg применяет /model <arg> к настройкам и возвращает имя
// провайдера и модель после перезагрузки конфига. Непустой ключ провайдера
// из models.json сохраняется вместе с настройками.
func persistModelArg(rt *app.Runtime, list []providers.Provider, arg, lang string) (string, string, error) {
	r, err := resolveModelArg(rt.Config, list, arg, lang)
	if err != nil {
		return "", "", err
	}
	updates := map[string]string{"ARES_MODEL": r.model}
	effProvider, effBaseURL := rt.Config.Provider, rt.Config.BaseURL
	if r.preset {
		updates["ARES_PROVIDER"] = r.provider
		updates["ARES_BASE_URL"] = r.baseURL
		effProvider, effBaseURL = r.provider, r.baseURL
	}
	if r.apiKey != "" {
		providerID := providerPresetIDForEndpointList(list, effProvider, effBaseURL)
		if err := applyProviderKeyThenPersist(rt, providerID, func() error {
			return storeDefaultProviderKey(rt, providerID, r.apiKey)
		}, updates, nil); err != nil {
			return "", "", err
		}
		if err := rt.RefreshProviderKeys(); err != nil {
			return "", "", err
		}
	} else if err := rt.PersistSettings(updates, nil); err != nil {
		return "", "", err
	}
	return providerDisplayName(list, rt.Config.Provider, rt.Config.BaseURL), rt.Config.Model, nil
}

// persistModelOnly сохраняет только ARES_MODEL (ввод «custom…» в пикере:
// без разбора пресетов, провайдер и base URL не меняются).
func persistModelOnly(rt *app.Runtime, list []providers.Provider, model string) (string, string, error) {
	model = strings.TrimSpace(model)
	if model == "" {
		return "", "", nil
	}
	if err := rt.PersistSettings(map[string]string{"ARES_MODEL": model}, nil); err != nil {
		return "", "", err
	}
	return providerDisplayName(list, rt.Config.Provider, rt.Config.BaseURL), rt.Config.Model, nil
}

// sanitizeSessionTitle очищает и ограничивает имя сессии (секреты, 200 рун).
func sanitizeSessionTitle(raw string) string {
	raw = strings.TrimSpace(security.Redact(raw))
	return fsutil.CutRunes(raw, 200)
}

// roleOverrideWarning — предупреждение, если основная роль всё ещё использует
// своё значение (roles.json / ARES_<ROLE>_*) вместо глобальной настройки.
// Показывает эффективное значение роли (без секретов).
func roleOverrideWarning(rt *app.Runtime, lang string, fields ...string) string {
	if rt == nil || rt.Roles == nil {
		return ""
	}
	role := rt.Roles.PrimaryRole()
	if role == nil {
		return ""
	}
	cfg := rt.Config
	parts := make([]string, 0, len(fields))
	for _, f := range fields {
		switch f {
		case "model":
			if role.Model != "" && role.Model != cfg.Model {
				parts = append(parts, "model="+role.Model)
			}
		case "provider":
			if role.Provider != "" && !strings.EqualFold(role.Provider, cfg.Provider) {
				parts = append(parts, "provider="+role.Provider)
			}
		case "base_url":
			if strings.TrimSpace(role.BaseURL) != "" &&
				strings.TrimRight(role.BaseURL, "/") != strings.TrimRight(cfg.BaseURL, "/") {
				parts = append(parts, "base_url="+displayURL(role.BaseURL))
			}
		case "reasoning_effort":
			re := strings.ToLower(strings.TrimSpace(role.ReasoningEffort))
			ce := strings.ToLower(strings.TrimSpace(cfg.ReasoningEffort))
			if re != ce {
				val := re
				if val == "" {
					val = i18n.T(lang, "tui.thinking.unset")
				}
				parts = append(parts, "reasoning_effort="+val)
			}
		case "llm_timeout":
			if role.LLMTimeout > 0 && role.LLMTimeout != cfg.LLMTimeout {
				parts = append(parts, fmt.Sprintf("llm_timeout=%ds", role.LLMTimeout))
			}
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return i18n.T(lang, "tui.menu.roleOverride", strings.Join(parts, ", "))
}

// withRoleWarningText добавляет к строке предупреждение о переопределении роли.
func withRoleWarningText(rt *app.Runtime, lang, status string, fields ...string) string {
	w := roleOverrideWarning(rt, lang, fields...)
	if w == "" {
		return status
	}
	if status == "" {
		return w
	}
	return status + " · " + w
}

// withRoleWarning добавляет к статусу предупреждение о переопределении роли.
func (a *fsApp) withRoleWarning(status string, fields ...string) string {
	return withRoleWarningText(a.rt, a.lang, status, fields...)
}

// persistModelPreset применяет модель выбранного пресета; ключ провайдера
// из models.json (если задан) сохраняется вместе с настройками.
func persistModelPreset(rt *app.Runtime, p providers.Provider, model string) (string, string, error) {
	if p.ID == "custom" || strings.TrimSpace(p.BaseURL) == "" {
		return "", "", errors.New(i18n.T(rt.Config.Lang, "tui.login.baseInvalid"))
	}
	updates := map[string]string{
		"ARES_PROVIDER": p.API,
		"ARES_BASE_URL": p.BaseURL,
		"ARES_MODEL":    model,
	}
	if p.APIKey != "" {
		providerID := providerPresetIDForEndpoint(rt, p.API, p.BaseURL)
		if err := applyProviderKeyThenPersist(rt, providerID, func() error {
			return storeDefaultProviderKey(rt, providerID, p.APIKey)
		}, updates, nil); err != nil {
			return "", "", err
		}
		if err := rt.RefreshProviderKeys(); err != nil {
			return "", "", err
		}
	} else if err := rt.PersistSettings(updates, nil); err != nil {
		return "", "", err
	}
	return p.Name, model, nil
}

// normalizeThinkingArg разбирает уровень reasoning effort: minimal..max
// включают, off/none/unset снимают (delete ключа).
func normalizeThinkingArg(arg string) (value string, set bool, ok bool) {
	arg = strings.ToLower(strings.TrimSpace(arg))
	switch arg {
	case "off", "none", "unset", "":
		return "", false, true
	}
	if config.ValidReasoningEffort(arg) {
		return arg, true, true
	}
	return "", false, false
}

// persistThinking сохраняет или удаляет ARES_REASONING_EFFORT.
func persistThinking(rt *app.Runtime, value string, set bool) error {
	if !set {
		return rt.PersistSettings(nil, []string{"ARES_REASONING_EFFORT"})
	}
	return rt.PersistSettings(map[string]string{"ARES_REASONING_EFFORT": value}, nil)
}

// thinkingLabel — локализованная подпись уровня (пусто → «не задано»).
func thinkingLabel(value, lang string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if value != "" && config.ValidReasoningEffort(value) {
		return i18n.T(lang, "tui.thinking."+value)
	}
	return i18n.T(lang, "tui.thinking.unset")
}

// appendModelChangeEntry фиксирует смену модели в активной ветке сессии
// (пустой sessionID/нет store — no-op; ошибка не отменяет глобальную настройку).
func appendModelChangeEntry(store *storage.Store, sessionID, provider, model, baseURL string) error {
	if store == nil || sessionID == "" {
		return nil
	}
	_, err := store.AddModelChange(sessionID, provider, model, baseURL)
	return err
}

// appendThinkingChangeEntry фиксирует смену уровня размышлений ("" — снят).
func appendThinkingChangeEntry(store *storage.Store, sessionID, level string) error {
	if store == nil || sessionID == "" {
		return nil
	}
	_, err := store.AddThinkingLevelChange(sessionID, level)
	return err
}

// reloadCurrent обновляет снимок текущей сессии после записи в активную ветку.
func (a *fsApp) reloadCurrent() {
	if a.current == nil {
		return
	}
	if updated, err := a.rt.Storage.GetSession(a.current.ID); err == nil && updated != nil {
		a.current = updated
	}
}

// recordModelChangeValues пишет model_change в активную ветку текущей сессии
// (при ошибке показывает её и не откатывает глобальную настройку).
func (a *fsApp) recordModelChangeValues(provider, model, baseURL string) {
	if a.current == nil {
		return
	}
	if err := appendModelChangeEntry(a.rt.Storage, a.current.ID, provider, model, baseURL); err != nil {
		a.addError(err)
		return
	}
	a.reloadCurrent()
	a.refreshContextStats()
}

// recordModelChange фиксирует в сессии только что применённые настройки модели
// (эффективные значения основной роли: дефолтный/ролевой base URL).
func (a *fsApp) recordModelChange() {
	cfg := a.rt.Config
	provider, model, baseURL := cfg.Provider, cfg.Model, cfg.BaseURL
	if pc := a.rt.Roles.PrimaryRole(); pc != nil {
		provider, model, baseURL = pc.Provider, pc.Model, pc.BaseURL
	}
	a.recordModelChangeValues(provider, model, baseURL)
}

// recordThinkingChange фиксирует в сессии применённый уровень размышлений.
func (a *fsApp) recordThinkingChange(level string) {
	if a.current == nil {
		return
	}
	if err := appendThinkingChangeEntry(a.rt.Storage, a.current.ID, level); err != nil {
		a.addError(err)
		return
	}
	a.reloadCurrent()
}

// ---------------- /settings ----------------

// cmdSettings открывает меню настроек (цепочка диалогов; Esc в меню закрывает).
func (a *fsApp) cmdSettings() { a.openSettingsMenu() }

func (a *fsApp) openSettingsMenu() {
	cfg := a.rt.Config
	effort := thinkingLabel(cfg.ReasoningEffort, a.lang)
	keysText := a.providerKeysSettingsDesc()
	queueText := a.queueModeLabel()
	contextText := a.tr("tui.settings.off")
	if cfg.StatusContext {
		contextText = a.tr("tui.settings.on")
	}
	baseURL := displayURL(cfg.BaseURL)
	if baseURL == "" {
		baseURL = a.tr("tui.field.none")
	}
	lang := i18n.Normalize(cfg.Lang)
	list := a.providerList()
	projectActive, projectArchived := 0, 0
	if projects, err := a.rt.Storage.ListProjects(); err == nil {
		for _, p := range projects {
			if p.Archived {
				projectArchived++
			} else {
				projectActive++
			}
		}
	}
	workspaceActive, workspaceArchived := 0, 0
	if spaces, err := a.rt.Storage.ListWorkspaces(); err == nil {
		for _, ws := range spaces {
			if ws.Archived {
				workspaceArchived++
			} else {
				workspaceActive++
			}
		}
	}
	connectedProviders, totalProviders := a.providersConnectedSummary(list)
	modelDesc := a.sessionModelLabel()
	if modelDesc == "" {
		modelDesc = providerDisplayName(list, cfg.Provider, cfg.BaseURL) + " · " + cfg.Model
	}
	items := []selectItem{
		{Label: a.tr("tui.settings.item.login"), Desc: a.tr("tui.settings.item.loginDesc"), Value: "login"},
		{Label: a.tr("tui.settings.item.providers"), Desc: a.tr("tui.settings.providersConnected", connectedProviders, totalProviders), Value: "providers"},
		{Label: a.tr("tui.settings.item.model"), Desc: modelDesc, Value: "model"},
		{Label: a.tr("tui.settings.item.thinking"), Desc: effort, Value: "thinking"},
		{Label: a.tr("tui.settings.item.baseurl"), Desc: baseURL, Value: "baseurl"},
		{Label: a.tr("tui.settings.item.apikeys"), Desc: keysText, Value: "apikeys"},
		{Label: a.tr("tui.settings.item.language"), Desc: lang, Value: "language"},
		{Label: a.tr("tui.settings.item.projects"), Desc: a.tr("tui.settings.itemsCount", projectActive, projectArchived), Value: "projects"},
		{Label: a.tr("tui.settings.item.workspaces"), Desc: a.tr("tui.settings.itemsCount", workspaceActive, workspaceArchived), Value: "workspaces"},
		{Label: a.tr("tui.settings.item.timeout"), Desc: fmt.Sprintf("%d s", cfg.LLMTimeout), Value: "timeout"},
		{Label: a.tr("tui.settings.item.context"), Desc: strconv.Itoa(cfg.ContextWindow), Value: "context"},
		{Label: a.tr("tui.settings.item.reserve"), Desc: strconv.Itoa(cfg.CompactReserve), Value: "reserve"},
		{Label: a.tr("tui.settings.item.keep"), Desc: strconv.Itoa(cfg.CompactKeepTokens), Value: "keep"},
		{Label: a.tr("tui.settings.item.queue"), Desc: queueText, Value: "queue"},
		{Label: a.tr("tui.settings.item.statusContext"), Desc: contextText, Value: "statuscontext"},
		{Label: a.tr("tui.settings.item.logout"), Desc: a.tr("tui.settings.item.logoutDesc"), Value: "logout"},
		{Label: a.tr("tui.settings.item.permissions"), Desc: a.permissionsSummaryDesc(), Value: "permissions"},
	}
	a.openSelect(a.tr("tui.dlg.settings.title"), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" {
			return
		}
		a.settingsPick(res.Value)
	})
}

func (a *fsApp) settingsPick(value string) {
	back := func() { a.openSettingsMenu() }
	switch value {
	case "login":
		a.startLogin("", back)
	case "providers":
		a.openProvidersList(back)
	case "permissions":
		a.openPermissionsMenu(back)
	case "model":
		a.openModelPicker(back)
	case "thinking":
		a.openThinkingPicker(back)
	case "baseurl":
		a.promptURLSetting(back, a.tr("tui.settings.item.baseurl"), a.tr("tui.settings.baseurlPrompt"),
			a.rt.Config.BaseURL, func(v string) error {
				value := strings.TrimSpace(v)
				if value != "" && !validHTTPURL(value) {
					return errors.New(a.tr("tui.settings.baseInvalid"))
				}
				var err error
				if value == "" {
					err = a.rt.PersistSettings(nil, []string{"ARES_BASE_URL"})
				} else {
					err = a.rt.PersistSettings(map[string]string{"ARES_BASE_URL": strings.TrimRight(value, "/")}, nil)
				}
				if err != nil {
					return err
				}
				a.refreshContextStats()
				a.status = a.withRoleWarning(a.tr("tui.settings.saved", "ARES_BASE_URL"), "base_url")
				return nil
			})
	case "apikeys":
		a.openAPIKeysPicker(back)
	case "projects":
		a.openProjectsManager()
	case "workspaces":
		a.openWorkspacesManager()
	case "language":
		cur := i18n.Normalize(a.rt.Config.Lang)
		mark := func(code string) string {
			if code == cur {
				return a.tr("tui.settings.current")
			}
			return code
		}
		items := []selectItem{
			{Label: "English", Desc: mark("en"), Value: "en"},
			{Label: "Русский", Desc: mark("ru"), Value: "ru"},
		}
		a.openSelect(a.tr("tui.settings.item.language"), items, func(res DialogResult) {
			if !res.Accepted || res.Value == "" {
				back()
				return
			}
			if err := a.rt.PersistSettings(map[string]string{"ARES_LANG": res.Value}, nil); err != nil {
				a.addError(err)
				back()
				return
			}
			a.status = a.tr("tui.settings.langSaved", res.Value)
			back()
		})
	case "timeout":
		a.promptIntSetting(back, a.tr("tui.settings.item.timeout"), a.tr("tui.settings.timeoutPrompt"),
			"ARES_LLM_TIMEOUT", a.rt.Config.LLMTimeout, func(n int) {
				a.status = a.withRoleWarning(a.tr("tui.settings.timeoutSaved", n), "llm_timeout")
			})
	case "context":
		a.promptIntSetting(back, a.tr("tui.settings.item.context"), a.tr("tui.settings.contextPrompt"),
			"ARES_CONTEXT_WINDOW", a.rt.Config.ContextWindow, func(int) {
				a.refreshContextStats()
				a.status = a.tr("tui.settings.saved", "ARES_CONTEXT_WINDOW")
			})
	case "reserve":
		a.promptIntSetting(back, a.tr("tui.settings.item.reserve"), a.tr("tui.settings.reservePrompt"),
			"ARES_COMPACT_RESERVE", a.rt.Config.CompactReserve, func(int) {
				a.status = a.tr("tui.settings.saved", "ARES_COMPACT_RESERVE")
			})
	case "keep":
		a.promptIntSetting(back, a.tr("tui.settings.item.keep"), a.tr("tui.settings.keepPrompt"),
			"ARES_COMPACT_KEEP_TOKENS", a.rt.Config.CompactKeepTokens, func(int) {
				a.status = a.tr("tui.settings.saved", "ARES_COMPACT_KEEP_TOKENS")
			})
	case "logout":
		a.logoutFlow(back)
	case "queue":
		cur := config.NormalizeQueueMode(a.queueMode)
		mark := func(mode string) string {
			if mode == cur {
				return a.tr("tui.settings.current")
			}
			return mode
		}
		items := []selectItem{
			{Label: a.tr("tui.queue.modeQueue"), Desc: mark(config.QueueModeQueue), Value: config.QueueModeQueue},
			{Label: a.tr("tui.queue.modeSteer"), Desc: mark(config.QueueModeSteer), Value: config.QueueModeSteer},
		}
		a.openSelect(a.tr("tui.settings.item.queue"), items, func(res DialogResult) {
			if !res.Accepted || res.Value == "" {
				back()
				return
			}
			mode := config.NormalizeQueueMode(res.Value)
			if err := a.rt.PersistSettings(map[string]string{"ARES_QUEUE_MODE": mode}, nil); err != nil {
				a.addError(err)
				back()
				return
			}
			a.queueMode = mode
			a.status = a.tr("tui.settings.saved", "ARES_QUEUE_MODE")
			back()
		})
	case "statuscontext":
		cur := a.rt.Config.StatusContext
		mark := func(on bool) string {
			if on == cur {
				return a.tr("tui.settings.current")
			}
			if on {
				return a.tr("tui.settings.on")
			}
			return a.tr("tui.settings.off")
		}
		items := []selectItem{
			{Label: a.tr("tui.settings.on"), Desc: mark(true), Value: "on"},
			{Label: a.tr("tui.settings.off"), Desc: mark(false), Value: "off"},
		}
		a.openSelect(a.tr("tui.settings.item.statusContext"), items, func(res DialogResult) {
			if !res.Accepted || res.Value == "" {
				back()
				return
			}
			value := "off"
			if res.Value == "on" {
				value = "on"
			}
			if err := a.rt.PersistSettings(map[string]string{"ARES_STATUS_CONTEXT": value}, nil); err != nil {
				a.addError(err)
				back()
				return
			}
			a.status = a.tr("tui.settings.saved", "ARES_STATUS_CONTEXT")
			back()
		})
	}
}

// promptSettingInput — input-диалог настройки: Enter запускает apply, ошибка
// показывается в транскрипте и возвращает в меню настроек; Esc — назад в меню.
func (a *fsApp) promptSettingInput(back func(), title, promptText, initial string, masked bool, apply func(string) error) {
	a.openDialog(newInputDialog(title, promptText, initial, masked, a.th, a.lang), func(res DialogResult) {
		if !res.Accepted {
			if back != nil {
				back()
			}
			return
		}
		if err := apply(strings.TrimSpace(res.Value)); err != nil {
			a.addError(err)
		}
		if back != nil {
			back()
		}
	})
}

// promptURLSetting — input-диалог URL: начальное значение показывается
// маскированным (учётные данные), но при неизменном вводе сохраняется исходный
// URL, а не маска.
func (a *fsApp) promptURLSetting(back func(), title, promptText, initial string, apply func(string) error) {
	shown := security.MaskURL(strings.TrimSpace(initial))
	a.openDialog(newInputDialog(title, promptText, shown, false, a.th, a.lang), func(res DialogResult) {
		if !res.Accepted {
			if back != nil {
				back()
			}
			return
		}
		v := strings.TrimSpace(res.Value)
		if shown != "" && v == shown && shown != strings.TrimSpace(initial) {
			v = strings.TrimSpace(initial)
		}
		if err := apply(v); err != nil {
			a.addError(err)
		}
		if back != nil {
			back()
		}
	})
}

// promptIntSetting — целочисленная настройка (положительное целое): при
// неверном вводе ошибка в транскрипт и возврат в меню настроек.
func (a *fsApp) promptIntSetting(back func(), title, promptText, key string, current int, onOK func(int)) {
	a.promptSettingInput(back, title, promptText, strconv.Itoa(current), false, func(v string) error {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return fmt.Errorf("%s", a.tr("tui.settings.invalidInt", v))
		}
		if err := a.rt.PersistSettings(map[string]string{key: strconv.Itoa(n)}, nil); err != nil {
			return err
		}
		onOK(n)
		return nil
	})
}

// ---------------- /model ----------------

// cmdModel: с аргументом — сразу применить (пресет/модель), без — пикер моделей.
func (a *fsApp) cmdModel(arg string) {
	arg = strings.TrimSpace(arg)
	if arg != "" {
		list := a.providerList()
		provider, model, err := persistModelArg(a.rt, list, arg, a.lang)
		if err != nil {
			a.addError(err)
			return
		}
		a.recordModelChange()
		text := a.withRoleWarning(a.tr("tui.model.selected", provider, model), "model", "provider", "base_url")
		a.status = text
		a.addBlock(block{kind: blockPlain, text: text})
		return
	}
	a.openModelPicker(nil)
}

func (a *fsApp) modelBack(back func()) {
	if back != nil {
		back()
	}
}

// openModelPicker — список моделей всех пресетов + текущая (если не в списке)
// + «custom…»; back != nil — вернуться в меню настроек после выбора/отмены.
func (a *fsApp) openModelPicker(back func()) {
	list := a.providerList()
	cfg := a.rt.Config
	items := make([]selectItem, 0, 24)
	matchPreset, hasMatch := providers.MatchIn(list, cfg.Provider, cfg.BaseURL)
	hiddenModels := a.rt.HiddenModelsSet()
	currentInList := false
	for _, p := range a.sortedProvidersForPicker(list) {
		for _, m := range providers.FilterModels(cfg.ScopedModels, p.ID, p.Models) {
			current := hasMatch && matchPreset.ID == p.ID && m.ID == cfg.Model
			if current {
				currentInList = true
			}
			if !current && providers.ModelHiddenForPicker(p, m, hiddenModels) {
				continue
			}
			items = append(items, selectItem{
				Label: m.ID,
				Desc:  modelItemDesc(a.lang, p.Name, p, m, current),
				Value: "preset/" + p.ID + "/" + m.ID,
			})
		}
	}
	if !currentInList {
		desc := a.tr("tui.model.current") + " · " + cfg.Provider
		if cfg.BaseURL != "" {
			desc += " · " + displayURL(cfg.BaseURL)
		}
		items = append([]selectItem{{Label: cfg.Model, Desc: desc, Value: "current"}}, items...)
	}
	items = append(items, selectItem{Label: a.tr("tui.dlg.model.custom"), Value: "custom"})
	customInitial := cfg.Model
	if hasMatch && matchPreset.DefaultModel != "" {
		customInitial = matchPreset.DefaultModel
	}
	a.openSelect(a.tr("tui.dlg.model.title"), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" {
			a.modelBack(back)
			return
		}
		switch {
		case res.Value == "current":
			text := a.tr("tui.model.selected", providerDisplayName(list, cfg.Provider, cfg.BaseURL), cfg.Model)
			a.status = text
			a.modelBack(back)
		case res.Value == "custom":
			a.openDialog(newInputDialog(a.tr("tui.dlg.model.title"), a.tr("tui.model.customPrompt"), customInitial, false, a.th, a.lang), func(in DialogResult) {
				if !in.Accepted {
					a.modelBack(back)
					return
				}
				v := strings.TrimSpace(in.Value)
				if v == "" {
					a.modelBack(back)
					return
				}
				provider, model, err := persistModelOnly(a.rt, list, v)
				if err != nil {
					a.addError(err)
					a.modelBack(back)
					return
				}
				a.recordModelChange()
				text := a.withRoleWarning(a.tr("tui.model.selected", provider, model), "model", "provider", "base_url")
				a.status = text
				a.addBlock(block{kind: blockPlain, text: text})
				a.modelBack(back)
			})
		case strings.HasPrefix(res.Value, "preset/"):
			rest := strings.TrimPrefix(res.Value, "preset/")
			pid, model, _ := strings.Cut(rest, "/")
			p, ok := findProvider(list, pid)
			if !ok || model == "" {
				a.modelBack(back)
				return
			}
			provider, m, err := persistModelPreset(a.rt, p, model)
			if err != nil {
				a.addError(err)
				a.modelBack(back)
				return
			}
			a.recordModelChange()
			text := a.withRoleWarning(a.tr("tui.model.selected", provider, m), "model", "provider", "base_url")
			a.status = text
			a.addBlock(block{kind: blockPlain, text: text})
			a.modelBack(back)
		default:
			a.modelBack(back)
		}
	})
}

// ---------------- /thinking ----------------

// cmdThinking: с аргументом — применить (minimal..max/off/none/unset),
// без — пикер уровней.
func (a *fsApp) cmdThinking(arg string) {
	arg = strings.TrimSpace(arg)
	if arg != "" {
		value, set, ok := normalizeThinkingArg(arg)
		if !ok {
			a.addError(fmt.Errorf("%s", a.tr("tui.thinking.invalid", arg)))
			return
		}
		if err := persistThinking(a.rt, value, set); err != nil {
			a.addError(err)
			return
		}
		a.recordThinkingChange(value)
		text := a.withRoleWarning(a.tr("tui.thinking.status", thinkingLabel(value, a.lang)), "reasoning_effort")
		a.status = text
		a.addBlock(block{kind: blockPlain, text: text})
		return
	}
	a.openThinkingPicker(nil)
}

func (a *fsApp) openThinkingPicker(back func()) {
	cur := strings.ToLower(strings.TrimSpace(a.rt.Config.ReasoningEffort))
	type choice struct {
		value string // значение для ARES_REASONING_EFFORT ("" — удалить)
		label string
	}
	choices := []choice{
		{"", thinkingLabel("", a.lang)},
		{"minimal", thinkingLabel("minimal", a.lang)},
		{"low", thinkingLabel("low", a.lang)},
		{"medium", thinkingLabel("medium", a.lang)},
		{"high", thinkingLabel("high", a.lang)},
		{"xhigh", thinkingLabel("xhigh", a.lang)},
		{"max", thinkingLabel("max", a.lang)},
	}
	items := make([]selectItem, 0, len(choices))
	for _, c := range choices {
		item := selectItem{Label: c.label, Value: c.value}
		if c.value == "" {
			item.Value = "none"
		}
		if c.value == cur {
			item.Desc = a.tr("tui.thinking.current")
		}
		items = append(items, item)
	}
	a.openSelect(a.tr("tui.dlg.thinking.title"), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" {
			if back != nil {
				back()
			}
			return
		}
		value, set := res.Value, true
		if res.Value == "none" {
			value, set = "", false
		}
		if err := persistThinking(a.rt, value, set); err != nil {
			a.addError(err)
			if back != nil {
				back()
			}
			return
		}
		a.recordThinkingChange(value)
		text := a.withRoleWarning(a.tr("tui.thinking.status", thinkingLabel(value, a.lang)), "reasoning_effort")
		a.status = text
		a.addBlock(block{kind: blockPlain, text: text})
		if back != nil {
			back()
		}
	})
}

// ---------------- /login, /logout ----------------

// loginState — состояние мастера подключения провайдера (применяется одной
// транзакцией PersistSettings в конце).
type loginState struct {
	preset   providers.Provider
	keyValue string // "" — оставить текущий ключ, "-" — удалить, иначе новый ключ
	baseURL  string
	model    string
}

func loginProviderDesc(p providers.Provider, lang string) string {
	base := displayURL(p.BaseURL)
	if base == "" {
		base = i18n.T(lang, "tui.login.customUrl")
	}
	if !p.NeedsKey {
		return base + " · " + i18n.T(lang, "tui.login.noKeyNeeded")
	}
	if p.KeyHint != "" {
		return base + " · " + i18n.T(lang, "tui.login.keyHint", displayURL(p.KeyHint))
	}
	return base + " · " + i18n.T(lang, "tui.login.keyRequired")
}

func (a *fsApp) loginBack(back func()) {
	if back != nil {
		back()
	}
}

// loginAfterProvider: провайдеры без ключа (ollama/lmstudio/custom) сразу
// переходят к base URL, остальные — к вводу API-ключа.
func (a *fsApp) loginAfterProvider(p providers.Provider, back func()) {
	st := loginState{preset: p}
	if !p.NeedsKey {
		a.loginBaseStep(st, back, p.BaseURL)
		return
	}
	a.loginKeyStep(st, back)
}

func (a *fsApp) startLogin(arg string, back func()) {
	list := a.providerList()
	arg = strings.TrimSpace(arg)
	if arg != "" {
		p, ok := findProvider(list, arg)
		if !ok {
			a.addError(fmt.Errorf("%s", a.tr("tui.login.unknownProvider", arg)))
			a.loginBack(back)
			return
		}
		a.loginAfterProvider(p, back)
		return
	}
	items := make([]selectItem, 0, len(list))
	statuses := a.rt.ProviderKeyStatuses(list)
	for _, p := range list {
		desc := loginProviderDesc(p, a.lang)
		if p.ID != "custom" && strings.TrimSpace(p.BaseURL) != "" && statuses[p.ID].Connected {
			desc = "✓ " + a.tr("tui.providers.connectedShort") + " · " + desc
		}
		items = append(items, selectItem{
			Label: p.Name,
			Desc:  desc,
			Value: p.ID,
		})
	}
	a.openSelect(a.tr("tui.dlg.login.title"), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" {
			a.loginBack(back)
			return
		}
		p, ok := findProvider(list, res.Value)
		if !ok {
			a.loginBack(back)
			return
		}
		a.loginAfterProvider(p, back)
	})
}

func (a *fsApp) loginKeyStep(st loginState, back func()) {
	prompt := a.tr("tui.login.keyPrompt", st.preset.Name)
	a.openDialog(newInputDialog(a.tr("tui.dlg.login.title"), prompt, "", true, a.th, a.lang), func(res DialogResult) {
		if !res.Accepted {
			a.loginBack(back)
			return
		}
		st.keyValue = strings.TrimSpace(res.Value)
		a.loginBaseStep(st, back, st.preset.BaseURL)
	})
}

func (a *fsApp) loginBaseStep(st loginState, back func(), initial string) {
	initial = strings.TrimSpace(initial)
	shown := security.MaskURL(initial)
	a.openDialog(newInputDialog(a.tr("tui.dlg.login.title"), a.tr("tui.login.basePrompt"), shown, false, a.th, a.lang), func(res DialogResult) {
		if !res.Accepted {
			a.loginBack(back)
			return
		}
		val := strings.TrimSpace(res.Value)
		if shown != "" && val == shown && shown != initial {
			val = initial
		}
		if val == "" {
			if st.preset.ID == "custom" || st.preset.BaseURL == "" {
				a.addError(errors.New(a.tr("tui.login.baseInvalid")))
				a.loginBaseStep(st, back, val)
				return
			}
			val = st.preset.BaseURL
		}
		if !validHTTPURL(val) {
			a.addError(errors.New(a.tr("tui.login.baseInvalid")))
			a.loginBaseStep(st, back, val)
			return
		}
		st.baseURL = strings.TrimRight(val, "/")
		a.loginModelStep(st, back)
	})
}

func (a *fsApp) loginModelStep(st loginState, back func()) {
	models := providers.FilterModels(a.rt.Config.ScopedModels, st.preset.ID, st.preset.Models)
	if len(models) > 0 {
		items := make([]selectItem, 0, len(models)+1)
		for _, m := range models {
			items = append(items, selectItem{
				Label: m.ID,
				Desc:  modelItemDesc(a.lang, "", st.preset, m, false),
				Value: m.ID,
			})
		}
		items = append(items, selectItem{Label: a.tr("tui.dlg.model.custom"), Value: "__custom"})
		a.openSelect(a.tr("tui.dlg.login.title"), items, func(res DialogResult) {
			if !res.Accepted || res.Value == "" {
				a.loginBack(back)
				return
			}
			if res.Value == "__custom" {
				a.loginModelInput(st, back, st.preset.DefaultModel)
				return
			}
			st.model = res.Value
			a.finishLogin(st, back)
		})
		return
	}
	a.loginModelInput(st, back, st.preset.DefaultModel)
}

func (a *fsApp) loginModelInput(st loginState, back func(), initial string) {
	a.openDialog(newInputDialog(a.tr("tui.dlg.login.title"), a.tr("tui.login.modelPrompt"), initial, false, a.th, a.lang), func(res DialogResult) {
		if !res.Accepted {
			a.loginBack(back)
			return
		}
		m := strings.TrimSpace(res.Value)
		if m == "" {
			a.addError(fmt.Errorf("%s", a.tr("tui.login.modelRequired")))
			a.loginModelInput(st, back, initial)
			return
		}
		st.model = m
		a.finishLogin(st, back)
	})
}

func (a *fsApp) finishLogin(st loginState, back func()) {
	updates := map[string]string{
		"ARES_PROVIDER": st.preset.API,
		"ARES_BASE_URL": st.baseURL,
		"ARES_MODEL":    st.model,
	}
	var deletes []string
	if st.keyValue == "-" {
		deletes = append(deletes, "AI_API_KEY", "ARES_API_KEY")
	}
	secretToStore := ""
	switch st.keyValue {
	case "":
		// ключ не введён: ключ провайдера из models.json или оставить текущий
		if st.preset.APIKey != "" {
			secretToStore = st.preset.APIKey
		}
	case "-":
		// очистка ключа "default" ниже
	default:
		secretToStore = st.keyValue
	}
	// Эффективный провайдер для provider_keys — по финальному endpoint мастера
	// (изменённый base URL может не совпадать с пресетом → "custom").
	providerID := providerPresetIDForEndpointList(a.providerList(), st.preset.API, st.baseURL)
	var persistErr error
	keyChanged := false
	switch {
	case st.keyValue == "-":
		keyChanged = true
		persistErr = applyProviderKeyThenPersist(a.rt, providerID, func() error {
			return deleteDefaultProviderKey(a.rt, providerID)
		}, updates, deletes)
	case secretToStore != "":
		keyChanged = true
		persistErr = applyProviderKeyThenPersist(a.rt, providerID, func() error {
			return storeDefaultProviderKey(a.rt, providerID, secretToStore)
		}, updates, deletes)
	default:
		persistErr = a.rt.PersistSettings(updates, deletes)
	}
	if persistErr != nil {
		a.addError(persistErr)
		a.loginBack(back)
		return
	}
	if keyChanged {
		if err := a.rt.RefreshProviderKeys(); err != nil {
			a.addError(err)
			a.loginBack(back)
			return
		}
	}
	a.recordModelChangeValues(st.preset.API, st.model, st.baseURL)
	text := a.tr("tui.login.connected", st.preset.Name, st.model)
	if st.preset.NeedsKey && strings.TrimSpace(a.rt.Config.APIKey) == "" {
		text += " · " + a.tr("tui.login.noKeyWarning")
	}
	text = a.withRoleWarning(text, "model", "provider", "base_url")
	a.status = text
	a.addBlock(block{kind: blockPlain, text: text})
	a.loginBack(back)
}

// logoutFlow — подтверждение и удаление сохранённого API-ключа (пункт меню
// /settings; back переоткрывает меню настроек).
func (a *fsApp) logoutFlow(back func()) {
	a.openConfirm(a.tr("tui.dlg.logout.title"), a.tr("tui.logout.question"), func(res DialogResult) {
		if res.Value != "yes" {
			if back != nil {
				back()
			}
			return
		}
		providerID := providerPresetIDForEndpoint(a.rt, a.rt.Config.Provider, a.rt.Config.BaseURL)
		if err := applyProviderKeyThenPersist(a.rt, providerID, func() error {
			return deleteAllProviderKeys(a.rt, providerID)
		}, nil, []string{"AI_API_KEY", "ARES_API_KEY"}); err != nil {
			a.addError(err)
			if back != nil {
				back()
			}
			return
		}
		if err := a.rt.RefreshProviderKeys(); err != nil {
			a.addError(err)
			if back != nil {
				back()
			}
			return
		}
		text := a.tr("tui.logout.done")
		a.status = text
		a.addBlock(block{kind: blockPlain, text: text})
		if back != nil {
			back()
		}
	})
}

// ---------------- /session, /name, /export, /hotkeys ----------------

// cmdSession: без аргумента — меню управления текущей сессией (сведения,
// переименование, проект, workspaces); с аргументом — подкоманды
// `/session project <name|none>` и `/session workspace add|rm <dir>`.
func (a *fsApp) cmdSession(arg string) {
	if strings.TrimSpace(arg) != "" {
		a.sessionSubcommand(arg)
		return
	}
	if a.current == nil {
		a.addBlock(block{kind: blockError, text: a.tr("tui.session.noSession")})
		return
	}
	a.openSessionActionsMenu()
}

// sessionSubcommand разбирает подкоманды /session: details, name, project,
// workspace add|rm, task, clone, fork, compact, export, copy. Без активной
// сессии подкоманда всё равно разбирается: для clone/fork/compact/copy/task
// возвращается прежняя специфичная ошибка отсутствия сессии.
func (a *fsApp) sessionSubcommand(arg string) {
	sub, rawRest, _ := strings.Cut(arg, " ")
	rest := strings.TrimSpace(rawRest)
	lower := strings.ToLower(sub)
	if a.current == nil {
		key := "tui.session.noSession"
		switch lower {
		case "clone":
			key = "tui.clone.noSession"
		case "fork":
			key = "tui.fork.noSession"
		case "compact":
			key = "tui.compact.noSession"
		case "copy":
			key = "tui.copy.noSession"
		case "task":
			key = "tui.task.noSession"
		}
		a.addBlock(block{kind: blockError, text: a.tr(key)})
		return
	}
	id := a.current.ID
	switch lower {
	case "details":
		a.runSessionAction(id, "details")
	case "name":
		// Сырой остаток: пробелы-only аргумент даёт tui.name.empty, пустой — показ названия.
		a.cmdName(rawRest)
	case "project":
		if rest == "" {
			a.openProjectTogglePicker(id)
			return
		}
		a.applyProjectCommand(id, rest)
	case "workspace":
		wsub, warg, _ := strings.Cut(rest, " ")
		warg = strings.TrimSpace(warg)
		switch strings.ToLower(wsub) {
		case "add":
			if warg == "" {
				a.addBlock(block{kind: blockError, text: a.tr("tui.session.usage")})
				return
			}
			a.addSessionWorkspaceArg(id, warg)
		case "rm":
			if warg == "" {
				a.addBlock(block{kind: blockError, text: a.tr("tui.session.usage")})
				return
			}
			a.removeSessionWorkspaceArg(id, warg)
		default:
			a.addBlock(block{kind: blockError, text: a.tr("tui.session.usage")})
		}
	case "task":
		a.cmdTask(rest)
	case "clone":
		a.cmdClone()
	case "fork":
		a.cmdFork()
	case "compact":
		a.cmdCompact(rest)
	case "export":
		a.cmdExport(rest)
	case "copy":
		a.cmdCopy()
	default:
		a.addBlock(block{kind: blockError, text: a.tr("tui.session.usage")})
	}
}

// openSessionActionsMenu открывает меню управления текущей сессией.
func (a *fsApp) openSessionActionsMenu() {
	if a.current == nil {
		return
	}
	id := a.current.ID
	items := []selectItem{
		{Label: a.tr("tui.session.action.details"), Desc: a.tr("tui.session.action.detailsDesc"), Value: "details"},
		{Label: a.tr("tui.session.action.rename"), Desc: a.tr("tui.session.action.renameDesc"), Value: "rename"},
		{Label: a.tr("tui.session.action.project"), Desc: a.tr("tui.session.action.projectDesc"), Value: "project"},
		{Label: a.tr("tui.session.action.addWs"), Desc: a.tr("tui.session.action.addWsDesc"), Value: "add_ws"},
		{Label: a.tr("tui.session.action.rmWs"), Desc: a.tr("tui.session.action.rmWsDesc"), Value: "rm_ws"},
		{Label: a.tr("tui.session.action.task"), Desc: a.tr("tui.session.action.taskDesc"), Value: "task"},
		{Label: a.tr("tui.session.action.clone"), Desc: a.tr("tui.session.action.cloneDesc"), Value: "clone"},
		{Label: a.tr("tui.session.action.fork"), Desc: a.tr("tui.session.action.forkDesc"), Value: "fork"},
		{Label: a.tr("tui.session.action.compact"), Desc: a.tr("tui.session.action.compactDesc"), Value: "compact"},
		{Label: a.tr("tui.session.action.export"), Desc: a.tr("tui.session.action.exportDesc"), Value: "export"},
		{Label: a.tr("tui.session.action.copy"), Desc: a.tr("tui.session.action.copyDesc"), Value: "copy"},
		{Label: a.tr("tui.session.action.revert"), Desc: a.tr("tui.session.action.revertDesc"), Value: "revert"},
		{Label: a.tr("tui.session.action.close"), Desc: a.tr("tui.session.action.closeDesc"), Value: "close"},
	}
	a.openSelect(a.tr("tui.dlg.session.actions.title"), items, func(res DialogResult) {
		if !res.Accepted {
			return
		}
		a.runSessionAction(id, res.Value)
	})
}

// runSessionAction выполняет действие из меню /session.
func (a *fsApp) runSessionAction(id, action string) {
	switch action {
	case "details":
		s, err := a.rt.Storage.GetSession(id)
		if err != nil {
			a.addError(err)
			return
		}
		if s == nil {
			a.addError(fmt.Errorf("%s", a.tr("tui.sessionNotFound", id, a.rt.Primary)))
			return
		}
		list, _ := loadProviderList(a.rt)
		a.openInfo(a.tr("tui.dlg.session.title"), FormatSessionDetails(a.rt.Storage, *s, a.lang, list))
	case "rename":
		s, err := a.rt.Storage.GetSession(id)
		if err != nil {
			a.addError(err)
			return
		}
		if s == nil {
			a.addError(fmt.Errorf("%s", a.tr("tui.sessionNotFound", id, a.rt.Primary)))
			return
		}
		a.openDialog(newInputDialog(
			a.tr("tui.dlg.resume.rename.title"), a.tr("tui.resume.rename.prompt"), s.Title, false, a.th, a.lang,
		), func(res DialogResult) {
			if !res.Accepted {
				return
			}
			if a.current != nil && a.current.ID == id {
				a.renameCurrentSession(res.Value)
			} else {
				a.renameSession(id, res.Value)
			}
		})
	case "project":
		if a.current == nil || a.current.ID != id {
			return
		}
		a.cmdProject("")
	case "add_ws":
		a.openDialog(newInputDialog(
			a.tr("tui.session.addWs.title"), a.tr("tui.session.addWs.prompt"), "", false, a.th, a.lang,
		), func(res DialogResult) {
			if !res.Accepted {
				return
			}
			a.addSessionWorkspaceArg(id, res.Value)
		})
	case "rm_ws":
		s, err := a.rt.Storage.GetSession(id)
		if err != nil {
			a.addError(err)
			return
		}
		if s == nil {
			a.addError(fmt.Errorf("%s", a.tr("tui.sessionNotFound", id, a.rt.Primary)))
			return
		}
		if len(s.Workspaces) == 0 && len(s.WorkspaceNames) == 0 {
			text := a.tr("tui.session.noWorkspaces")
			a.status = text
			a.addBlock(block{kind: blockPlain, text: text})
			return
		}
		items := make([]selectItem, 0, len(s.Workspaces)+len(s.WorkspaceNames))
		for _, w := range s.Workspaces {
			items = append(items, selectItem{Label: w, Value: w})
		}
		for _, name := range s.WorkspaceNames {
			items = append(items, selectItem{Label: name, Value: name})
		}
		a.openSelect(a.tr("tui.session.rmWs.title"), items, func(res DialogResult) {
			if !res.Accepted || res.Value == "" {
				return
			}
			a.removeSessionWorkspaceArg(id, res.Value)
		})
	case "task":
		a.openDialog(newInputDialog(
			a.tr("tui.session.task.title"), a.tr("tui.session.task.prompt"), "", false, a.th, a.lang,
		), func(res DialogResult) {
			if !res.Accepted {
				return
			}
			a.cmdTask(res.Value)
		})
	case "clone":
		if a.current == nil || a.current.ID != id {
			return
		}
		a.cmdClone()
	case "fork":
		if a.current == nil || a.current.ID != id {
			return
		}
		a.cmdFork()
	case "compact":
		if a.current == nil || a.current.ID != id {
			return
		}
		a.cmdCompact("")
	case "export":
		if a.current == nil || a.current.ID != id {
			return
		}
		a.cmdExport("")
	case "copy":
		if a.current == nil || a.current.ID != id {
			return
		}
		a.cmdCopy()
	case "revert":
		a.openSessionRevertPicker(id)
	}
}

// renameCurrentSession переименовывает активную сессию (как /name <title>).
func (a *fsApp) renameCurrentSession(raw string) {
	if a.current == nil {
		return
	}
	title := sanitizeSessionTitle(raw)
	if title == "" {
		text := a.tr("tui.name.empty")
		a.status = text
		a.addBlock(block{kind: blockError, text: text})
		return
	}
	if _, err := a.rt.Storage.AddSessionInfo(a.current.ID, title); err != nil {
		a.addError(err)
		return
	}
	if updated, err := a.rt.Storage.GetSession(a.current.ID); err == nil && updated != nil {
		a.current = updated
	} else {
		a.current.Title = title
	}
	a.autoTitle = false
	text := a.tr("tui.name.renamed", a.current.Title)
	a.status = text
	a.addBlock(block{kind: blockPlain, text: text})
}

func (a *fsApp) cmdName(arg string) {
	if a.current == nil {
		a.addBlock(block{kind: blockPlain, text: a.tr("tui.session.noSession")})
		return
	}
	if arg == "" {
		text := a.tr("tui.name.current", a.current.Title)
		a.status = text
		a.addBlock(block{kind: blockPlain, text: text})
		return
	}
	a.renameCurrentSession(arg)
}

func (a *fsApp) cmdExport(arg string) {
	if a.current == nil {
		a.addBlock(block{kind: blockError, text: a.tr("tui.session.noSession")})
		return
	}
	path, err := ExportSession(a.rt.Storage, *a.current, a.rt.Workspace, a.rt.Tctx.WorkspaceExplicit,
		a.rt.RootDir, a.rt.Config.DataDir, a.rt.Config.KnowledgeDir, strings.TrimSpace(arg), a.lang)
	if err != nil {
		a.addError(err)
		return
	}
	text := a.tr("tui.export.done", path)
	a.status = text
	a.addBlock(block{kind: blockPlain, text: text})
}

// ---------------- экспорт сессии ----------------

// protectedExportTarget защищает .git и .env* в относительном пути ниже
// корня (абсолютные предки вроде .env-backups/repo не блокируют экспорт).
func protectedExportTarget(rel string) bool {
	parts := strings.FieldsFunc(rel, func(r rune) bool { return r == '/' || r == '\\' })
	for _, part := range parts {
		low := strings.ToLower(part)
		if low == ".git" || strings.HasPrefix(low, ".env") {
			return true
		}
	}
	return false
}

// relInsideRoot возвращает относительный путь p от root, если p внутри root.
func relInsideRoot(root, p string) (string, bool) {
	ra, err := filepath.Abs(root)
	if err != nil {
		return "", false
	}
	pa, err := filepath.Abs(p)
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(filepath.Clean(ra), filepath.Clean(pa))
	if err != nil || rel == ".." || filepath.IsAbs(rel) || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}

// exportRootMatch — совпавший корень для экспорта (лексический и реальный).
type exportRootMatch struct {
	rootAbs  string
	realRoot string
}

// resolveSessionExportPath выбирает целевой путь экспорта: относительный — от
// default workspace (эффективный workspace сессии, если runtime workspace не
// задан явно), абсолютный — только внутри корней сессии/ARES. Проверка идёт по
// реальным путям (symlink/junction разрешаются по компонентам): цель должна
// остаться внутри реального корня и не попасть в .git/.env*/dataDir/knowledgeDir.
func resolveSessionExportPath(store *storage.Store, s storage.Session, workspace string, workspaceExplicit bool, rootDir, dataDir, knowledgeDir, arg, lang string) (string, error) {
	effective, _ := store.EffectiveWorkspaces(s.ID)
	roots := make([]string, 0, len(effective)+2)
	for _, r := range effective {
		if strings.TrimSpace(r) != "" {
			roots = append(roots, r)
		}
	}
	if strings.TrimSpace(workspace) != "" {
		roots = appendUniquePath(roots, workspace)
	}
	if strings.TrimSpace(rootDir) != "" {
		roots = appendUniquePath(roots, rootDir)
	}
	// Без явного --workspace/ARES_WORKSPACE дефолт — первый эффективный
	// workspace сессии (как у агента), иначе runtime workspace.
	defaultWS := strings.TrimSpace(workspace)
	if !workspaceExplicit && len(effective) > 0 && strings.TrimSpace(effective[0]) != "" {
		defaultWS = effective[0]
	}
	if defaultWS == "" && len(effective) > 0 {
		defaultWS = strings.TrimSpace(effective[0])
	}
	if defaultWS == "" {
		defaultWS = strings.TrimSpace(workspace)
	}
	arg = strings.TrimSpace(arg)
	var target string
	if arg == "" {
		if defaultWS == "" {
			return "", errors.New(i18n.T(lang, "tui.export.noWorkspace"))
		}
		target = filepath.Join(defaultWS, s.ID+".html")
	} else if filepath.IsAbs(arg) {
		target = filepath.Clean(arg)
	} else {
		if defaultWS == "" {
			return "", errors.New(i18n.T(lang, "tui.export.noWorkspace"))
		}
		target = filepath.Join(defaultWS, arg)
	}
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return "", errors.New(i18n.T(lang, "tui.export.resolve", target))
	}
	absTarget = filepath.Clean(absTarget)
	realTarget, err := builtin.RealpathOfNearestExisting(absTarget)
	if err != nil {
		return "", errors.New(i18n.T(lang, "tui.export.resolve", target))
	}
	realTarget = filepath.Clean(realTarget)
	// Самый глубокий (самый специфичный) реальный корень, содержащий цель:
	// защищённые сегменты считаются только ниже него.
	matched := exportRootMatch{}
	for _, root := range roots {
		rootAbs, err := filepath.Abs(root)
		if err != nil {
			continue
		}
		rootAbs = filepath.Clean(rootAbs)
		realRoot, err := builtin.RealpathOfNearestExisting(rootAbs)
		if err != nil {
			continue
		}
		realRoot = filepath.Clean(realRoot)
		if builtin.IsOutside(realRoot, realTarget) {
			continue
		}
		if matched.realRoot == "" || len(realRoot) > len(matched.realRoot) {
			matched = exportRootMatch{rootAbs: rootAbs, realRoot: realRoot}
		}
	}
	if matched.realRoot == "" {
		return "", errors.New(i18n.T(lang, "tui.export.outside", absTarget))
	}
	// dataDir/knowledgeDir (реальные пути) защищены как и в остальных guards.
	for _, dir := range []string{dataDir, knowledgeDir} {
		if strings.TrimSpace(dir) == "" {
			continue
		}
		if builtin.IsInsideDir(realTarget, dir) {
			return "", errors.New(i18n.T(lang, "tui.export.blocked", absTarget))
		}
	}
	realRel, err := filepath.Rel(matched.realRoot, realTarget)
	if err != nil || realRel == "." || realRel == ".." || filepath.IsAbs(realRel) || strings.HasPrefix(realRel, ".."+string(filepath.Separator)) {
		return "", errors.New(i18n.T(lang, "tui.export.blocked", absTarget))
	}
	if protectedExportTarget(realRel) {
		return "", errors.New(i18n.T(lang, "tui.export.blocked", absTarget))
	}
	if lexRel, ok := relInsideRoot(matched.rootAbs, absTarget); ok && protectedExportTarget(lexRel) {
		return "", errors.New(i18n.T(lang, "tui.export.blocked", absTarget))
	}
	return absTarget, nil
}

func appendUniquePath(list []string, p string) []string {
	for _, existing := range list {
		if app.SamePath(existing, p) {
			return list
		}
	}
	return append(list, p)
}

// ExportSession пишет сессию в HTML (по умолчанию) или JSONL (расширение
// .jsonl) атомарно и возвращает абсолютный путь файла.
func ExportSession(store *storage.Store, s storage.Session, workspace string, workspaceExplicit bool, rootDir, dataDir, knowledgeDir, arg, lang string) (string, error) {
	target, err := resolveSessionExportPath(store, s, workspace, workspaceExplicit, rootDir, dataDir, knowledgeDir, arg, lang)
	if err != nil {
		return "", err
	}
	msgs, err := store.GetMessages(s.ID)
	if err != nil {
		return "", err
	}
	var data []byte
	if strings.EqualFold(filepath.Ext(target), ".jsonl") {
		data, err = exportSessionJSONL(s, msgs)
	} else {
		data = exportSessionHTML(s, msgs, lang)
	}
	if err != nil {
		return "", err
	}
	if dir := filepath.Dir(target); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
	}
	if err := fsutil.WriteFileAtomic(target, data, 0o644); err != nil {
		return "", err
	}
	return target, nil
}

func exportSessionJSONL(s storage.Session, msgs []llm.Message) ([]byte, error) {
	workspaces := s.Workspaces
	if workspaces == nil {
		workspaces = []string{}
	}
	projects := sessionLinkedProjects(s)
	if projects == nil {
		projects = []string{}
	}
	legacyProject := s.Project
	if legacyProject == "" && len(projects) > 0 {
		legacyProject = projects[0]
	}
	workspaceNames := s.WorkspaceNames
	if workspaceNames == nil {
		workspaceNames = []string{}
	}
	header := struct {
		Type           string   `json:"type"`
		ID             string   `json:"id"`
		Title          string   `json:"title"`
		Role           string   `json:"role"`
		Project        string   `json:"project"`
		Projects       []string `json:"projects"`
		Workspaces     []string `json:"workspaces"`
		WorkspaceNames []string `json:"workspace_names"`
		CreatedAt      string   `json:"created_at"`
	}{
		Type:           "session",
		ID:             s.ID,
		Title:          s.Title,
		Role:           s.Role,
		Project:        legacyProject,
		Projects:       projects,
		Workspaces:     workspaces,
		WorkspaceNames: workspaceNames,
		CreatedAt:      s.CreatedAt,
	}
	line, err := json.Marshal(header)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	b.Write(line)
	b.WriteByte('\n')
	for _, m := range msgs {
		data, err := json.Marshal(m)
		if err != nil {
			return nil, err
		}
		b.Write(data)
		b.WriteByte('\n')
	}
	return []byte(b.String()), nil
}

func exportSessionHTML(s storage.Session, msgs []llm.Message, lang string) []byte {
	esc := html.EscapeString
	heading := i18n.T(lang, "tui.export.heading")
	var b strings.Builder
	b.WriteString("<!doctype html>\n<html lang=\"" + esc(i18n.Normalize(lang)) + "\">\n<head>\n")
	b.WriteString("<meta charset=\"utf-8\">\n<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n")
	b.WriteString("<title>" + esc(s.Title) + " — " + esc(heading) + "</title>\n")
	b.WriteString("<style>body{background:#111827;color:#e5e7eb;font-family:system-ui,sans-serif;margin:0;padding:24px;line-height:1.5}" +
		"h1{margin:0 0 4px}.meta{color:#9ca3af;font-size:13px;margin-bottom:20px}" +
		".msg{border:1px solid #374151;border-radius:8px;padding:12px 14px;margin:12px 0;background:#1f2937}" +
		".msg .role{font-weight:600;margin-bottom:6px;color:#a78bfa}" +
		".msg.user{border-color:#1d4ed8}.msg.user .role{color:#93c5fd}" +
		".msg.tool{opacity:.85}.ts{color:#6b7280;font-weight:400;font-size:12px}" +
		"pre{white-space:pre-wrap;word-break:break-word;margin:0;font-family:inherit}</style>\n")
	b.WriteString("</head>\n<body>\n")
	b.WriteString("<h1>" + esc(s.Title) + "</h1>\n")
	b.WriteString("<div class=\"meta\">" + esc(heading) + " · " + esc(s.ID) + " · " + esc(s.Role))
	if s.Project != "" {
		b.WriteString(" · " + esc(s.Project))
	}
	if s.CreatedAt != "" {
		b.WriteString(" · " + esc(s.CreatedAt))
	}
	b.WriteString("</div>\n")
	for _, m := range msgs {
		cls := m.Role
		if cls == "" {
			cls = "assistant"
		}
		b.WriteString("<div class=\"msg " + esc(cls) + "\">\n<div class=\"role\">" + esc(cls))
		if m.CreatedAt != "" {
			b.WriteString(" <span class=\"ts\">" + esc(m.CreatedAt) + "</span>")
		}
		b.WriteString("</div>\n<pre>" + esc(m.Content) + "</pre>\n</div>\n")
	}
	b.WriteString("</body>\n</html>\n")
	return []byte(b.String())
}
