package tui

import (
	"context"
	"errors"
	"os"
	"strings"

	"ares/internal/app"
	"ares/internal/config"
	"ares/internal/providers"
	"ares/internal/security"
)

// connectFlow — состояние потока Providers → Connect (копируется по значению между шагами):
// провайдер, введённый ключ ("" — текущий сохранённый/env/models.json), Base URL и модель.
type connectFlow struct {
	p       providers.Provider
	secret  string
	baseURL string
	model   string
}

// connectNav — навигация потока Connect: обратно к пикеру провайдеров и в подменю Providers.
type connectNav struct {
	toPicker func()
	toMenu   func()
}

// connectProbeRequest — активная проба Connect (поля трогает только главная горутина TUI).
type connectProbeRequest struct {
	st  connectFlow
	nav connectNav
}

// connectNavFor строит навигацию Connect с возвратом в /settings через back.
func (a *fsApp) connectNavFor(back func()) connectNav {
	var nav connectNav
	nav.toMenu = func() { a.openProvidersList(back) }
	nav.toPicker = func() { a.openConnectProviderPicker(nav) }
	return nav
}

// connectedVisibleProviders — только подключённые видимые провайдеры в порядке каталога
// (признак Connected: ключ в БД или env провайдера) и их безопасные статусы.
func (a *fsApp) connectedVisibleProviders() ([]providers.Provider, map[string]app.ProviderKeyStatus) {
	visible := a.visibleProviders(a.providerList())
	statuses := a.rt.ProviderKeyStatuses(visible)
	connected := make([]providers.Provider, 0, len(visible))
	for _, p := range visible {
		if statuses[p.ID].Connected {
			connected = append(connected, p)
		}
	}
	return connected, statuses
}

// openConnectProviderPicker — список всех провайдеров для подключения (подключённые сверху,
// включая custom) + импорт opencode.json.
func (a *fsApp) openConnectProviderPicker(nav connectNav) {
	list := a.providerList()
	statuses := a.rt.ProviderKeyStatuses(list)
	rows := make([]providers.Provider, 0, len(list))
	for _, p := range list {
		if p.ID == "custom" || strings.TrimSpace(p.BaseURL) != "" {
			rows = append(rows, p)
		}
	}
	rows = sortProvidersByConnected(rows, statuses)
	items := make([]selectItem, 0, len(rows)+2)
	for _, p := range rows {
		st := statuses[p.ID]
		desc := a.providerStatusDesc(st)
		if st.Connected {
			desc = "✓ " + desc
		}
		items = append(items, selectItem{Label: p.Name, Desc: desc, Value: "cp:" + p.ID})
	}
	items = append(items,
		selectItem{Label: a.tr("tui.providers.importOpenCode"), Desc: a.tr("tui.providers.importOpenCodeDesc"), Value: "import_opencode"},
		a.backItem(),
	)
	a.openSelect(a.tr("tui.providers.menu.connect"), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			nav.toMenu()
			return
		}
		if res.Value == "import_opencode" {
			a.openOpenCodeImportPath(func() { a.openConnectProviderPicker(nav) })
			return
		}
		id, ok := strings.CutPrefix(res.Value, "cp:")
		if !ok {
			nav.toPicker()
			return
		}
		p, found := findProvider(a.providerList(), id)
		if !found {
			nav.toPicker()
			return
		}
		a.openConnectKeyStep(connectFlow{p: p}, nav)
	})
}

// openConnectedProvidersPicker — подменю List: только подключённые провайдеры и их действия.
func (a *fsApp) openConnectedProvidersPicker(back func()) {
	connected, statuses := a.connectedVisibleProviders()
	if len(connected) == 0 {
		a.status = a.tr("tui.providers.noneConnected")
		if back != nil {
			back()
		}
		return
	}
	items := make([]selectItem, 0, len(connected)+1)
	for _, p := range connected {
		items = append(items, selectItem{Label: p.Name, Desc: a.providerStatusDesc(statuses[p.ID]), Value: "lp:" + p.ID})
	}
	items = append(items, a.backItem())
	a.openSelect(a.tr("tui.providers.menu.list"), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			if back != nil {
				back()
			}
			return
		}
		id, ok := strings.CutPrefix(res.Value, "lp:")
		if !ok {
			if back != nil {
				back()
			}
			return
		}
		if _, found := findProvider(a.providerList(), id); !found {
			a.openConnectedProvidersPicker(back)
			return
		}
		a.openProviderActions(id, func() { a.openConnectedProvidersPicker(back) })
	})
}

// openModelsProviderPicker — подменю Models: видимость моделей только подключённых провайдеров.
func (a *fsApp) openModelsProviderPicker(back func()) {
	connected, statuses := a.connectedVisibleProviders()
	if len(connected) == 0 {
		a.status = a.tr("tui.providers.noneConnected")
		if back != nil {
			back()
		}
		return
	}
	items := make([]selectItem, 0, len(connected)+1)
	for _, p := range connected {
		items = append(items, selectItem{Label: p.Name, Desc: a.providerStatusDesc(statuses[p.ID]), Value: "mp:" + p.ID})
	}
	items = append(items, a.backItem())
	a.openSelect(a.tr("tui.providers.menu.models"), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			if back != nil {
				back()
			}
			return
		}
		id, ok := strings.CutPrefix(res.Value, "mp:")
		if !ok {
			if back != nil {
				back()
			}
			return
		}
		if _, found := findProvider(a.providerList(), id); !found {
			a.openModelsProviderPicker(back)
			return
		}
		a.openProviderModelsVisibility(id, func() { a.openModelsProviderPicker(back) })
	})
}

// openConnectKeyStep — шаг 1 Connect: ввод ключа (скрытое поле, "" — текущий ключ/env).
func (a *fsApp) openConnectKeyStep(st connectFlow, nav connectNav) {
	statusDesc := a.providerStatusDesc(a.rt.ProviderKeyStatus(st.p))
	hint := strings.TrimSpace(st.p.KeyHint)
	if st.p.ID == "opencode-go" {
		hint = a.tr("tui.providers.goKeyHint")
	} else if hint == "" {
		hint = a.tr("tui.field.none")
	}
	prompt := a.tr("tui.providers.connectKeyPrompt", statusDesc, hint)
	a.promptSecretInput(a.tr("tui.providers.setKeyTitle", st.p.Name), prompt, "", func(secret string) {
		if secret != "" {
			security.RegisterSecret(secret)
		}
		st.secret = secret
		a.openConnectBaseStep(st, nav)
	}, func() {
		if nav.toPicker != nil {
			nav.toPicker()
		}
	})
}

// openConnectBaseStep — шаг 2 Connect: Base URL (предзаполнен из пресета, userinfo маскируется).
func (a *fsApp) openConnectBaseStep(st connectFlow, nav connectNav) {
	raw := strings.TrimSpace(st.baseURL)
	if raw == "" {
		raw = strings.TrimSpace(st.p.BaseURL)
	}
	a.openConnectBaseStepRaw(st, nav, raw)
}

func (a *fsApp) openConnectBaseStepRaw(st connectFlow, nav connectNav, rawInitial string) {
	rawInitial = strings.TrimSpace(rawInitial)
	shown := security.MaskURL(rawInitial)
	a.openDialog(newInputDialog(a.tr("tui.dlg.login.title"), a.tr("tui.login.basePrompt"), shown, false, a.th, a.lang), func(res DialogResult) {
		if !res.Accepted {
			a.openConnectKeyStep(st, nav)
			return
		}
		val := strings.TrimSpace(res.Value)
		if shown != "" && val == shown && shown != rawInitial {
			val = rawInitial
		}
		if val == "" {
			val = strings.TrimSpace(st.p.BaseURL)
		}
		val = strings.TrimRight(val, "/")
		if val == "" || !validHTTPURL(val) {
			a.addError(errors.New(a.tr("tui.settings.baseInvalid")))
			// Пользователь видит ошибку и правит введённый URL, не начиная с начала.
			a.openConnectBaseStepRaw(st, nav, strings.TrimSpace(res.Value))
			return
		}
		st.baseURL = val
		if defaultModelConfigured(a.rt) {
			// Дефолтная модель уже настроена: шаг выбора модели не показываем — для пробы
			// берём модель провайдера по умолчанию, а настройки модели после пробы не меняем.
			st.model = connectProbeModelFor(a.rt.Config, st.p)
			a.startConnectProbe(st, nav)
			return
		}
		a.openConnectModelStep(st, nav)
	})
}

// defaultModelConfigured сообщает, что глобальная дефолтная модель уже задана явно
// (ARES_MODEL в окружении процесса или сохранённых настройках), а не только дефолтом
// config.LoadConfig: в этом случае подключение провайдера не меняет модель агентов.
func defaultModelConfigured(rt *app.Runtime) bool {
	if rt == nil {
		return false
	}
	if strings.TrimSpace(rt.SnapshotSettings().Env["ARES_MODEL"]) != "" {
		return true
	}
	return strings.TrimSpace(os.Getenv("ARES_MODEL")) != ""
}

// connectProbeModelFor выбирает модель для пробы Connect, когда дефолтная модель уже
// настроена (мастер её не спрашивает и не сохраняет): defaultModel провайдера, иначе
// первая модель в scope, иначе текущая глобальная модель.
func connectProbeModelFor(cfg config.Config, p providers.Provider) string {
	if dm := strings.TrimSpace(p.DefaultModel); dm != "" {
		return dm
	}
	if models := providers.FilterModels(cfg.ScopedModels, p.ID, p.Models); len(models) > 0 {
		return models[0].ID
	}
	return cfg.Model
}

// openConnectModelStep — шаг 3 Connect: модель из списка (scoped models) или своё имя.
func (a *fsApp) openConnectModelStep(st connectFlow, nav connectNav) {
	models := providers.SortModelsByID(providers.FilterModels(a.rt.Config.ScopedModels, st.p.ID, st.p.Models))
	if len(models) > 0 {
		items := make([]selectItem, 0, len(models)+2)
		for _, m := range models {
			items = append(items, selectItem{
				Label: m.ID,
				Desc:  modelItemDesc(a.lang, "", st.p, m, false),
				Value: "m:" + m.ID,
			})
		}
		items = append(items, selectItem{Label: a.tr("tui.dlg.model.custom"), Value: "__custom"})
		items = append(items, a.backItem())
		a.openSelect(a.tr("tui.dlg.login.title"), items, func(res DialogResult) {
			if !res.Accepted || res.Value == "" || res.Value == "back" {
				a.openConnectBaseStep(st, nav)
				return
			}
			switch {
			case res.Value == "__custom":
				a.openConnectModelInput(st, nav, st.p.DefaultModel)
			case strings.HasPrefix(res.Value, "m:"):
				id := strings.TrimPrefix(res.Value, "m:")
				if strings.TrimSpace(id) == "" {
					a.openConnectBaseStep(st, nav)
					return
				}
				st.model = id
				a.startConnectProbe(st, nav)
			default:
				a.openConnectBaseStep(st, nav)
			}
		})
		return
	}
	a.openConnectModelInput(st, nav, st.p.DefaultModel)
}

func (a *fsApp) openConnectModelInput(st connectFlow, nav connectNav, initial string) {
	a.openDialog(newInputDialog(a.tr("tui.dlg.login.title"), a.tr("tui.login.modelPrompt"), initial, false, a.th, a.lang), func(res DialogResult) {
		if !res.Accepted {
			if len(providers.FilterModels(a.rt.Config.ScopedModels, st.p.ID, st.p.Models)) > 0 {
				a.openConnectModelStep(st, nav)
			} else {
				a.openConnectBaseStep(st, nav)
			}
			return
		}
		m := strings.TrimSpace(res.Value)
		if m == "" {
			a.addError(errors.New(a.tr("tui.login.modelRequired")))
			a.openConnectModelInput(st, nav, initial)
			return
		}
		st.model = m
		a.startConnectProbe(st, nav)
	})
}

// startConnectProbe — шаг 4 Connect: асинхронная проба кандидата БЕЗ записи в БД/настройки.
// Горутина трогает только локальные копии и буферизованный канал; поля fsApp — главная горутина.
func (a *fsApp) startConnectProbe(st connectFlow, nav connectNav) {
	if a.rt == nil {
		nav.toMenu()
		return
	}
	a.cancelProviderProbe()
	seq := a.providerProbeSeq
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan providerProbeOutcome, 1)
	a.providerProbeCh = ch
	a.providerProbeCancel = cancel
	a.connectProbe = &connectProbeRequest{st: st, nav: nav}
	rt := a.rt
	providerID := st.p.ID
	provider := st.p
	model := st.model
	secret := strings.TrimSpace(st.secret)
	if secret == "" {
		secret = strings.TrimSpace(st.p.APIKey)
	}
	baseURL := st.baseURL
	a.openSelect(a.tr("tui.providers.probingTitle", st.p.Name),
		[]selectItem{{Label: a.tr("tui.providers.probeCancel"), Desc: a.tr("tui.providers.probeCancelDesc", model), Value: "cancel"}},
		func(res DialogResult) {
			a.cancelProviderProbe()
			a.openConnectKeyStep(st, nav)
		})
	go func() {
		// Проверяем именно введённый на шаге Base URL endpoint и кандидатный ключ
		// (пустой — текущий сохранённый/env); в БД и настройки ничего не пишется.
		res, err := rt.ProbeProviderWithKeyAt(ctx, providerID, model, baseURL, secret)
		ch <- providerProbeOutcome{seq: seq, provider: provider, model: model, res: res, err: err}
	}()
}

// finishConnectProbe — итог пробы Connect (только главная горутина TUI): при неуспехе
// НИЧЕГО не сохраняется (ключ/настройки/сессия прежние), показывается причина и снова
// открывается ввод ключа; при успехе, если глобальная дефолтная модель уже настроена
// (defaultModelConfigured), сохраняется только ключ (активным) — ARES_PROVIDER/
// ARES_BASE_URL/ARES_MODEL и сессия не меняются; для первичной настройки ключ (если
// вводился) и настройки сохраняются атомарно с откатом ключей, применяются к сессии и
// открывается подменю Providers.
func (a *fsApp) finishConnectProbe(cs connectProbeRequest, out providerProbeOutcome) {
	st := cs.st
	res := out.res
	errText := ""
	if out.err != nil {
		errText = security.MaskURLSecrets(security.Redact(out.err.Error()))
		res.OK = false
	}
	if out.err != nil || !res.OK {
		msg := strings.TrimSpace(res.Error)
		if msg == "" {
			msg = errText
		}
		if msg == "" {
			msg = a.tr("tui.providers.probeFailed")
		}
		msg = security.MaskURLSecrets(security.Redact(msg))
		full := security.Redact(security.MaskURLs(a.tr("tui.providers.connectTestFailed", msg)))
		a.addError(errors.New(full))
		a.status = a.tr("tui.providers.probeStatusFailed", st.p.Name)
		st.secret = ""
		a.openConnectKeyStep(st, cs.nav)
		return
	}
	providerID := providerPresetIDForEndpointList(a.providerList(), st.p.API, st.baseURL)
	candidate := strings.TrimSpace(st.secret)
	if candidate == "" {
		candidate = strings.TrimSpace(st.p.APIKey)
	}
	if defaultModelConfigured(a.rt) {
		// Дефолтная модель уже настроена: подключение провайдера сохраняет только ключ
		// (и делает его активным), НЕ трогая ARES_PROVIDER/ARES_BASE_URL/ARES_MODEL и не
		// записывая model_change в сессию.
		if candidate != "" {
			if _, err := a.rt.SaveProviderKey(providerID, "", candidate); err != nil {
				a.addError(err)
				st.secret = ""
				a.openConnectKeyStep(st, cs.nav)
				return
			}
		}
		a.refreshContextStats()
		text := a.tr("tui.providers.connectVerifiedKeep", st.p.Name)
		a.status = text
		a.addBlock(block{kind: blockPlain, text: text})
		cs.nav.toMenu()
		return
	}
	updates := map[string]string{
		"ARES_PROVIDER": st.p.API,
		"ARES_BASE_URL": st.baseURL,
		"ARES_MODEL":    st.model,
	}
	var persistErr error
	if candidate != "" {
		persistErr = applyProviderKeyThenPersist(a.rt, providerID, func() error {
			_, err := a.rt.SaveProviderKey(providerID, "", candidate)
			return err
		}, updates, nil)
	} else {
		persistErr = a.rt.PersistSettings(updates, nil)
	}
	if persistErr != nil {
		a.addError(persistErr)
		st.secret = ""
		a.openConnectKeyStep(st, cs.nav)
		return
	}
	a.recordModelChangeValues(st.p.API, st.model, st.baseURL)
	text := a.withRoleWarning(a.tr("tui.providers.connectVerified", st.p.Name, st.model), "model", "provider", "base_url")
	a.status = text
	a.addBlock(block{kind: blockPlain, text: text})
	a.refreshContextStats()
	cs.nav.toMenu()
}
