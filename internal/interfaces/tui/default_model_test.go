package tui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"ares/internal/i18n"
	"ares/internal/term"
)

// uiProbeModelServer — офлайн chat-сервер, запоминающий тела запросов (модель пробы).
func uiProbeModelServer(t *testing.T, wantAuth string) (*httptest.Server, func() (int, []string)) {
	t.Helper()
	var mu sync.Mutex
	hits := 0
	models := make([]string, 0, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Model string `json:"model"`
		}
		_ = json.Unmarshal(body, &req)
		mu.Lock()
		hits++
		models = append(models, req.Model)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if wantAuth != "" && r.Header.Get("Authorization") != wantAuth {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":{"message":"bad credential"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}]}`)
	}))
	t.Cleanup(srv.Close)
	return srv, func() (int, []string) {
		mu.Lock()
		defer mu.Unlock()
		return hits, append([]string(nil), models...)
	}
}

// TestConnectKeepsDefaultModelWhenConfigured: если глобальная дефолтная модель уже задана
// (ARES_MODEL в env/настройках), Connect не показывает шаг выбора модели и после успешной
// пробы сохраняет только ключ (активным), не трогая ARES_PROVIDER/ARES_BASE_URL/ARES_MODEL
// и не записывая model_change в сессию; проба идёт defaultModel провайдера.
func TestConnectKeepsDefaultModelWhenConfigured(t *testing.T) {
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	const candKey = "cand-keep-123456789"
	srv, requests := uiProbeModelServer(t, "Bearer "+candKey)
	writeTUImodelsJSON(t, dir, `{"providers": {
		"acme-go": {"name": "Acme Go", "api": "openai", "baseUrl": `+jsonQuoteTUI(srv.URL)+`, "defaultModel": "m1", "models": [{"id": "m1"}, {"id": "m2"}]}
	}}`)
	s, err := a.rt.Storage.CreateSession("keep-sess", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &s
	beforeProvider, beforeBase, beforeModel := a.rt.Config.Provider, a.rt.Config.BaseURL, a.rt.Config.Model

	in := uiStartConnect(t, a, "acme-go")
	typeKeys(in, candKey)
	a.handleKey(kKind(term.KeyEnter))
	base := openInputDialog(t, a)
	if base.Value() != srv.URL {
		t.Fatalf("base URL prefill = %q, want %q", base.Value(), srv.URL)
	}
	a.handleKey(kKind(term.KeyEnter))
	// Сразу диалог ожидания пробы: шаг выбора модели пропущен.
	waitDlg := openSelectDialog(t, a)
	if !strings.Contains(waitDlg.Title(), "Acme Go") {
		t.Fatalf("waiting dialog title = %q, want probe dialog for Acme Go", waitDlg.Title())
	}
	if _, ok := findSelectItem(waitDlg.items, "m:m1"); ok {
		t.Fatalf("model picker shown despite configured default model: %v", matchedValues(waitDlg))
	}
	if keys, _ := a.rt.ProviderKeySummaries("acme-go"); len(keys) != 0 {
		t.Errorf("key saved before probe finished: %d keys", len(keys))
	}
	for _, k := range []string{"ARES_MODEL", "ARES_PROVIDER", "ARES_BASE_URL"} {
		if v, ok := dbValue(t, dir, k); ok {
			t.Errorf("settings changed before probe finished: %s = %q", k, v)
		}
	}

	waitUIProbe(t, a, 5*time.Second)
	if secret, ok := uiDBProviderKey(t, dir, "acme-go"); !ok || secret != candKey {
		t.Errorf("acme-go active key missing after verified probe (ok=%v)", ok)
	}
	for _, k := range []string{"ARES_MODEL", "ARES_PROVIDER", "ARES_BASE_URL"} {
		if v, ok := dbValue(t, dir, k); ok {
			t.Errorf("%s must not be written when default model is configured: %q", k, v)
		}
	}
	if a.rt.Config.Provider != beforeProvider || a.rt.Config.Model != beforeModel || a.rt.Config.BaseURL != beforeBase {
		t.Errorf("default model changed: provider=%q base=%q model=%q (want %q/%q/%q)",
			a.rt.Config.Provider, a.rt.Config.BaseURL, a.rt.Config.Model, beforeProvider, beforeBase, beforeModel)
	}
	if ss, err := a.rt.Storage.ActiveSessionSettings(s.ID); err != nil || ss.HasModel {
		t.Errorf("session model_change recorded: %+v, err=%v", ss, err)
	}
	if !strings.Contains(a.status, "Connected and verified") || !strings.Contains(a.status, "default model unchanged") || !strings.Contains(a.status, "Acme Go") {
		t.Errorf("status = %q", a.status)
	}
	if pd := openSelectDialog(t, a); pd.Title() != "Providers" {
		t.Fatalf("after success dialog = %q, want Providers submenu", pd.Title())
	}
	// Счётчик connected вырос, List показывает подключённого провайдера.
	a.handleKey(kKind(term.KeyEsc))
	sd := openSelectDialog(t, a)
	provItem, _ := findSelectItem(sd.items, "providers")
	if !strings.Contains(provItem.Desc, "connected 1 of") {
		t.Errorf("providers desc after connect = %q, want connected 1 of", provItem.Desc)
	}
	pickValue(t, a, "providers")
	pickValue(t, a, "list")
	ld := openSelectDialog(t, a)
	if _, ok := findSelectItem(ld.items, "lp:acme-go"); !ok {
		t.Errorf("List missing connected provider: %v", matchedValues(ld))
	}
	hits, models := requests()
	if hits != 1 || len(models) != 1 || models[0] != "m1" {
		t.Errorf("probe requests: hits=%d models=%v, want 1 request with default model m1", hits, models)
	}
}

// TestConnectFreshSetupSetsModel: первичная настройка (ARES_MODEL пуст) — Connect как
// раньше: ключ → Base URL → модель (пикер) → проба → сохранение ключа и
// ARES_PROVIDER/ARES_BASE_URL/ARES_MODEL + model_change в сессию.
func TestConnectFreshSetupSetsModel(t *testing.T) {
	a, env := newMenuAppFresh(t)
	dir := env["ARES_HOME"]
	const candKey = "cand-fresh-123456789"
	srv, requests := uiProbeModelServer(t, "Bearer "+candKey)
	writeTUImodelsJSON(t, dir, `{"providers": {
		"acme-go": {"name": "Acme Go", "api": "openai", "baseUrl": `+jsonQuoteTUI(srv.URL)+`, "defaultModel": "m1", "models": [{"id": "m1"}, {"id": "m2"}]}
	}}`)
	s, err := a.rt.Storage.CreateSession("fresh-sess", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &s

	in := uiStartConnect(t, a, "acme-go")
	typeKeys(in, candKey)
	a.handleKey(kKind(term.KeyEnter))
	base := openInputDialog(t, a)
	if base.Value() != srv.URL {
		t.Fatalf("base URL prefill = %q, want %q", base.Value(), srv.URL)
	}
	a.handleKey(kKind(term.KeyEnter))
	mp := openSelectDialog(t, a)
	for _, want := range []string{"m:m1", "m:m2"} {
		if _, ok := findSelectItem(mp.items, want); !ok {
			t.Fatalf("model picker missing %q: %v", want, matchedValues(mp))
		}
	}
	pickValue(t, a, "m:m2")
	waitUIProbe(t, a, 5*time.Second)

	for k, w := range map[string]string{
		"ARES_PROVIDER": "openai",
		"ARES_BASE_URL": srv.URL,
		"ARES_MODEL":    "m2",
	} {
		if v, ok := dbValue(t, dir, k); !ok || v != w {
			t.Errorf("%s = %q, %v; want %q", k, v, ok, w)
		}
	}
	if a.rt.Config.Provider != "openai" || a.rt.Config.BaseURL != srv.URL || a.rt.Config.Model != "m2" {
		t.Errorf("rt.Config after fresh connect = provider %q base %q model %q", a.rt.Config.Provider, a.rt.Config.BaseURL, a.rt.Config.Model)
	}
	if secret, ok := uiDBProviderKey(t, dir, "acme-go"); !ok || secret != candKey {
		t.Errorf("acme-go active key missing after fresh connect (ok=%v)", ok)
	}
	if ss, err := a.rt.Storage.ActiveSessionSettings(s.ID); err != nil || !ss.HasModel || ss.Model != "m2" || ss.BaseURL != srv.URL {
		t.Errorf("ActiveSessionSettings = %+v, err=%v", ss, err)
	}
	if !strings.Contains(a.status, "Connected and verified: Acme Go · m2") {
		t.Errorf("status = %q", a.status)
	}
	if hits, models := requests(); hits != 1 || len(models) != 1 || models[0] != "m2" {
		t.Errorf("probe requests: hits=%d models=%v, want 1 request with m2", hits, models)
	}
}

// TestConnectKeepsDefaultModelWithCustomProvider: настроенная дефолтная модель и custom
// endpoint с пустым ключом — шаг модели пропущен, проба идёт текущей глобальной моделью,
// ключ не сохраняется, настройки и сессия не меняются.
func TestConnectKeepsDefaultModelWithCustomProvider(t *testing.T) {
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	srv, requests := uiProbeModelServer(t, "")
	beforeProvider, beforeBase, beforeModel := a.rt.Config.Provider, a.rt.Config.BaseURL, a.rt.Config.Model

	in := uiStartConnect(t, a, "custom")
	if !in.masked {
		t.Error("key step must be masked")
	}
	a.handleKey(kKind(term.KeyEnter)) // пустой ключ
	base := openInputDialog(t, a)
	if base.Value() != "" {
		t.Fatalf("custom base initial = %q, want empty", base.Value())
	}
	typeKeys(base, srv.URL)
	a.handleKey(kKind(term.KeyEnter))
	waitDlg := openSelectDialog(t, a)
	if !strings.Contains(waitDlg.Title(), "Custom") {
		t.Fatalf("waiting dialog title = %q, want probe dialog for Custom provider", waitDlg.Title())
	}
	waitUIProbe(t, a, 5*time.Second)

	if a.status != "Connected and verified: Custom (OpenAI-compatible) · default model unchanged" {
		t.Errorf("status = %q", a.status)
	}
	if keys, _ := a.rt.ProviderKeySummaries("custom"); len(keys) != 0 {
		t.Errorf("empty key must not be stored: %d keys", len(keys))
	}
	for _, k := range []string{"ARES_MODEL", "ARES_PROVIDER", "ARES_BASE_URL"} {
		if v, ok := dbValue(t, dir, k); ok {
			t.Errorf("%s must not be written: %q", k, v)
		}
	}
	if a.rt.Config.Provider != beforeProvider || a.rt.Config.Model != beforeModel || a.rt.Config.BaseURL != beforeBase {
		t.Errorf("default model changed: provider=%q base=%q model=%q", a.rt.Config.Provider, a.rt.Config.BaseURL, a.rt.Config.Model)
	}
	if hits, models := requests(); hits != 1 || len(models) != 1 || models[0] != beforeModel {
		t.Errorf("probe requests: hits=%d models=%v, want 1 request with current global model %q", hits, models, beforeModel)
	}
}

// TestSettingsDefaultModelItemAndPicker: /settings → «Default model» (сразу после Agents)
// показывает провайдер/модель и открывает пикер только подключённых провайдеров и видимых
// моделей (scoped, ui_hidden_models, hidden в models.json); текущая модель есть всегда;
// выбор явно меняет ARES_PROVIDER/ARES_BASE_URL/ARES_MODEL, пишет model_change и
// возвращает в /settings с обновлённым описанием пункта.
func TestSettingsDefaultModelItemAndPicker(t *testing.T) {
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	writeTUImodelsJSON(t, dir, `{"providers": {"openai": {"models": [{"id": "gpt-4o-mini"}, {"id": "gpt-4o"}, {"id": "gpt-secret", "hidden": true}]}}}`)
	if _, err := a.rt.SaveProviderKey("deepseek", "", "sk-dm-deep-1111"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.rt.SaveProviderKey("openai", "", "sk-dm-open-2222"); err != nil {
		t.Fatal(err)
	}
	if err := a.rt.SetProviderModelsHidden("openai", []string{"gpt-4o"}, true); err != nil {
		t.Fatal(err)
	}
	s, err := a.rt.Storage.CreateSession("dm-sess", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &s

	a.runCommand(Command{Name: "settings"})
	sd := openSelectDialog(t, a)
	dmItem, ok := findSelectItem(sd.items, "defaultmodel")
	if !ok || dmItem.Label != "Default model" || dmItem.Desc != "openai/test-model" {
		t.Fatalf("default model item = %+v (ok=%v)", dmItem, ok)
	}
	pickValue(t, a, "defaultmodel")
	d := openSelectDialog(t, a)
	if d.Title() != "Default model" {
		t.Fatalf("picker title = %q", d.Title())
	}
	if len(d.bodyLines) == 0 {
		t.Error("default model picker must show a hint above the list (bodyLines)")
	}
	for _, want := range []string{"preset/deepseek/deepseek-flash", "preset/openai/gpt-4o-mini", "current", "back"} {
		if _, ok := findSelectItem(d.items, want); !ok {
			t.Errorf("default model picker missing %q: %v", want, matchedValues(d))
		}
	}
	if d.items[0].Value != "current" {
		t.Errorf("current model item must be first: %v", matchedValues(d))
	}
	for _, unwanted := range []string{"preset/openai/gpt-4o", "preset/openai/gpt-secret"} {
		if _, ok := findSelectItem(d.items, unwanted); ok {
			t.Errorf("default model picker must hide %q", unwanted)
		}
	}
	for _, it := range d.items {
		if strings.HasPrefix(it.Value, "preset/groq/") {
			t.Errorf("unconnected provider in default model picker: %+v", it)
		}
	}

	pickValue(t, a, "preset/deepseek/deepseek-flash")
	// После выбора модели открывается пикер уровня размышлений.
	eff := openSelectDialog(t, a)
	if eff.Title() != "Default model: reasoning effort" {
		t.Fatalf("effort picker title = %q", eff.Title())
	}
	resetItem, ok := findSelectItem(eff.items, "none")
	if !ok || resetItem.Desc != "current" {
		t.Errorf("reset effort item = %+v (ok=%v), want desc current", resetItem, ok)
	}
	for _, lvl := range []string{"minimal", "low", "medium", "high", "xhigh", "max"} {
		it, ok := findSelectItem(eff.items, lvl)
		if !ok {
			t.Errorf("effort picker missing %q: %v", lvl, matchedValues(eff))
			continue
		}
		if it.Desc == "current" {
			t.Errorf("non-current effort %q marked current: %+v", lvl, it)
		}
	}
	pickValue(t, a, "none")
	for k, w := range map[string]string{
		"ARES_PROVIDER": "openai",
		"ARES_BASE_URL": "https://api.deepseek.com",
		"ARES_MODEL":    "deepseek-flash",
	} {
		if v, ok := dbValue(t, dir, k); !ok || v != w {
			t.Errorf("%s = %q, %v; want %q", k, v, ok, w)
		}
	}
	if a.rt.Config.Model != "deepseek-flash" {
		t.Errorf("rt.Config.Model = %q", a.rt.Config.Model)
	}
	if kind, text := lastBlockText(a); kind != blockPlain || text != i18n.T("en", "tui.thinking.status", i18n.T("en", "tui.thinking.unset")) {
		t.Errorf("status block = %v %q, want thinking unset status", kind, text)
	}
	// После выбора снова открыто /settings с обновлённым описанием пункта.
	sd = openSelectDialog(t, a)
	if sd.Title() != "Settings" {
		t.Fatalf("after pick dialog = %q, want Settings", sd.Title())
	}
	dmItem, _ = findSelectItem(sd.items, "defaultmodel")
	if dmItem.Desc != "deepseek/deepseek-flash" {
		t.Errorf("default model desc after pick = %q, want deepseek/deepseek-flash", dmItem.Desc)
	}
	ss, err := a.rt.Storage.ActiveSessionSettings(s.ID)
	if err != nil || !ss.HasModel || ss.Model != "deepseek-flash" || ss.BaseURL != "https://api.deepseek.com" {
		t.Errorf("ActiveSessionSettings = %+v, err=%v", ss, err)
	}
}

// TestDefaultModelPickerCurrentModelShownEvenIfHidden: текущая модель показывается в
// пикере «Default model» даже будучи скрытой (ui_hidden_models), с пометкой current;
// остальные скрытые модели скрыты.
func TestDefaultModelPickerCurrentModelShownEvenIfHidden(t *testing.T) {
	a, _ := newMenuApp(t)
	if _, err := a.rt.SaveProviderKey("deepseek", "", "sk-dm-hidden-3333"); err != nil {
		t.Fatal(err)
	}
	if err := a.rt.SetProviderModelsHidden("deepseek", []string{"deepseek-flash", "deepseek-v4-pro"}, true); err != nil {
		t.Fatal(err)
	}
	if err := a.rt.PersistSettings(map[string]string{
		"ARES_PROVIDER": "openai",
		"ARES_BASE_URL": "https://api.deepseek.com",
		"ARES_MODEL":    "deepseek-flash",
	}, nil); err != nil {
		t.Fatal(err)
	}
	a.runCommand(Command{Name: "settings"})
	pickValue(t, a, "defaultmodel")
	d := openSelectDialog(t, a)
	if _, ok := findSelectItem(d.items, "current"); ok {
		t.Errorf("current model must be listed (not as fallback item): %v", matchedValues(d))
	}
	it, ok := findSelectItem(d.items, "preset/deepseek/deepseek-flash")
	if !ok || !strings.Contains(it.Desc, "current") {
		t.Errorf("hidden current model item = %+v (ok=%v), want preset item with current marker", it, ok)
	}
	if _, ok := findSelectItem(d.items, "preset/deepseek/deepseek-v4-pro"); ok {
		t.Errorf("hidden non-current model must not be listed: %v", matchedValues(d))
	}
}

// TestProviderModelsMakeDefaultAction: экран Models помечает текущую дефолтную модель;
// выбор модели открывает действия: «Make default» (глобальные ARES_PROVIDER/
// ARES_BASE_URL/ARES_MODEL + model_change), «Hide»/«Show»; у неподключённого провайдера
// действия «Make default» нет.
func TestProviderModelsMakeDefaultAction(t *testing.T) {
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	if _, err := a.rt.SaveProviderKey("deepseek", "", "sk-md-1111"); err != nil {
		t.Fatal(err)
	}
	s, err := a.rt.Storage.CreateSession("md-sess", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &s

	a.runCommand(Command{Name: "settings"})
	pickValue(t, a, "providers")
	pickValue(t, a, "models")
	pickValue(t, a, "mp:deepseek")
	vis := openSelectDialog(t, a)
	if vis.Title() != "Models: DeepSeek" {
		t.Fatalf("visibility title = %q", vis.Title())
	}
	flashItem, ok := findSelectItem(vis.items, "m:deepseek-flash")
	if !ok {
		t.Fatalf("visibility missing deepseek-flash: %v", matchedValues(vis))
	}
	if strings.Contains(flashItem.Desc, "current") {
		t.Errorf("non-default model marked as current: %+v", flashItem)
	}

	pickValue(t, a, "m:deepseek-flash")
	actions := openSelectDialog(t, a)
	if actions.Title() != "Model: deepseek-flash" {
		t.Fatalf("model actions title = %q", actions.Title())
	}
	for _, v := range []string{"default", "hide", "back"} {
		if _, ok := findSelectItem(actions.items, v); !ok {
			t.Errorf("model actions missing %q: %v", v, matchedValues(actions))
		}
	}
	pickValue(t, a, "default")
	// После «Make default» открывается пикер уровня размышлений.
	eff := openSelectDialog(t, a)
	if eff.Title() != "Default model: reasoning effort" {
		t.Fatalf("effort picker title = %q", eff.Title())
	}
	pickValue(t, a, "none")
	for k, w := range map[string]string{
		"ARES_PROVIDER": "openai",
		"ARES_BASE_URL": "https://api.deepseek.com",
		"ARES_MODEL":    "deepseek-flash",
	} {
		if v, ok := dbValue(t, dir, k); !ok || v != w {
			t.Errorf("%s = %q, %v; want %q", k, v, ok, w)
		}
	}
	if a.rt.Config.Model != "deepseek-flash" {
		t.Errorf("rt.Config.Model = %q", a.rt.Config.Model)
	}
	if a.status != "Thinking: (unset)" {
		t.Errorf("status = %q, want thinking unset", a.status)
	}
	// В a.blocks есть и блок выбора модели, и блок уровня размышлений.
	foundModel, foundThinking := false, false
	for _, b := range a.blocks {
		if strings.Contains(b.text, "Model: DeepSeek · deepseek-flash") {
			foundModel = true
		}
		if b.text == "Thinking: (unset)" {
			foundThinking = true
		}
	}
	if !foundModel || !foundThinking {
		t.Errorf("blocks missing model/thinking entries: model=%v thinking=%v", foundModel, foundThinking)
	}
	if ss, err := a.rt.Storage.ActiveSessionSettings(s.ID); err != nil || !ss.HasModel || ss.Model != "deepseek-flash" {
		t.Errorf("ActiveSessionSettings = %+v, err=%v", ss, err)
	}
	// Экран видимости переоткрыт с маркером текущей дефолтной модели.
	vis = openSelectDialog(t, a)
	if vis.Title() != "Models: DeepSeek" {
		t.Fatalf("visibility not reopened: %q", vis.Title())
	}
	flashItem, _ = findSelectItem(vis.items, "m:deepseek-flash")
	if !strings.Contains(flashItem.Desc, "current") {
		t.Errorf("default model not marked current: %+v", flashItem)
	}

	// Действия уже дефолтной модели: «Make default» с desc current; скрытие и показ.
	pickValue(t, a, "m:deepseek-flash")
	actions = openSelectDialog(t, a)
	defItem, ok := findSelectItem(actions.items, "default")
	if !ok || defItem.Desc != "current" {
		t.Errorf("make-default item for current model = %+v (ok=%v), want desc current", defItem, ok)
	}
	pickValue(t, a, "hide")
	if !a.rt.HiddenModelsSet()["deepseek/deepseek-flash"] {
		t.Errorf("hide action did not hide deepseek-flash")
	}
	vis = openSelectDialog(t, a)
	flashItem, _ = findSelectItem(vis.items, "m:deepseek-flash")
	if !strings.Contains(flashItem.Desc, "Hidden") {
		t.Errorf("hidden model item desc = %q, want Hidden", flashItem.Desc)
	}
	pickValue(t, a, "m:deepseek-flash")
	actions = openSelectDialog(t, a)
	if _, ok := findSelectItem(actions.items, "default"); ok {
		t.Errorf("hidden model offers make-default: %v", matchedValues(actions))
	}
	if _, ok := findSelectItem(actions.items, "show"); !ok {
		t.Errorf("hidden model actions missing show: %v", matchedValues(actions))
	}
	pickValue(t, a, "show")
	openSelectDialog(t, a)
	if a.rt.HiddenModelsSet()["deepseek/deepseek-flash"] {
		t.Errorf("show action did not show deepseek-flash")
	}

	// Неподключённый провайдер: «Make default» недоступен.
	p, ok := findProvider(a.providerList(), "groq")
	if !ok || len(p.Models) == 0 {
		t.Fatal("groq preset missing or has no models")
	}
	a.openProviderModelsVisibility("groq", func() {})
	pickValue(t, a, "m:"+p.Models[0].ID)
	actions = openSelectDialog(t, a)
	if _, ok := findSelectItem(actions.items, "default"); ok {
		t.Errorf("unconnected provider offers make-default: %v", matchedValues(actions))
	}
	for _, v := range []string{"hide", "back"} {
		if _, ok := findSelectItem(actions.items, v); !ok {
			t.Errorf("unconnected provider model actions missing %q: %v", v, matchedValues(actions))
		}
	}
}

// TestDefaultModelEffortPickerSavesAppliesAndResets: после выбора глобальной модели
// по умолчанию (/settings → Default model и Models → Make default) спрашивается
// уровень размышлений; выбор сохраняет ARES_REASONING_EFFORT (как /thinking) и
// применяется к агентам без своего thinking-override и к текущей сессии; «Default
// (unset)» удаляет ключ; Esc в пикере усилий — без изменений; описание пункта
// «Default model» показывает «провайдер/модель · усилие».
func TestDefaultModelEffortPickerSavesAppliesAndResets(t *testing.T) {
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	if _, err := a.rt.SaveProviderKey("deepseek", "", "sk-eff-1111"); err != nil {
		t.Fatal(err)
	}
	s, err := a.rt.Storage.CreateSession("eff-sess", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &s

	// 1. Установка high через /settings → Default model.
	a.runCommand(Command{Name: "settings"})
	pickValue(t, a, "defaultmodel")
	pickValue(t, a, "preset/deepseek/deepseek-flash")
	eff := openSelectDialog(t, a)
	if eff.Title() != "Default model: reasoning effort" {
		t.Fatalf("effort picker title = %q", eff.Title())
	}
	resetItem, ok := findSelectItem(eff.items, "none")
	if !ok || resetItem.Desc != "current" {
		t.Errorf("reset effort item = %+v (ok=%v), want desc current", resetItem, ok)
	}
	for _, lvl := range []string{"minimal", "low", "medium", "high", "xhigh", "max"} {
		it, ok := findSelectItem(eff.items, lvl)
		if !ok {
			t.Errorf("effort picker missing %q: %v", lvl, matchedValues(eff))
			continue
		}
		if it.Desc == "current" {
			t.Errorf("non-current effort %q marked current: %+v", lvl, it)
		}
	}
	pickValue(t, a, "high")
	if v, ok := dbValue(t, dir, "ARES_REASONING_EFFORT"); !ok || v != "high" {
		t.Errorf("ARES_REASONING_EFFORT = %q, %v; want high", v, ok)
	}
	if a.rt.Config.ReasoningEffort != "high" {
		t.Errorf("rt.Config.ReasoningEffort = %q, want high", a.rt.Config.ReasoningEffort)
	}
	for _, role := range []string{"worker", "orchestrator_smart"} {
		if rc := a.rt.Roles.Role(role); rc == nil || rc.ReasoningEffort != "high" {
			t.Errorf("role %s ReasoningEffort = %+v, want high", role, rc)
		}
	}
	if ss, err := a.rt.Storage.ActiveSessionSettings(s.ID); err != nil || !ss.HasThinking || ss.ReasoningEffort != "high" {
		t.Errorf("ActiveSessionSettings = %+v, err=%v, want thinking high", ss, err)
	}
	if kind, text := lastBlockText(a); kind != blockPlain || !strings.Contains(text, "Thinking: high") {
		t.Errorf("status block = %v %q, want Thinking: high", kind, text)
	}
	sd := openSelectDialog(t, a)
	if sd.Title() != "Settings" {
		t.Fatalf("after effort pick dialog = %q, want Settings", sd.Title())
	}
	dmItem, _ := findSelectItem(sd.items, "defaultmodel")
	if dmItem.Desc != "deepseek/deepseek-flash · high" {
		t.Errorf("default model desc = %q, want deepseek/deepseek-flash · high", dmItem.Desc)
	}

	// 2. Сброс через «Default (unset)».
	pickValue(t, a, "defaultmodel")
	pickValue(t, a, "preset/deepseek/deepseek-flash")
	eff = openSelectDialog(t, a)
	highItem, ok := findSelectItem(eff.items, "high")
	if !ok || highItem.Desc != "current" {
		t.Errorf("high effort item = %+v (ok=%v), want desc current", highItem, ok)
	}
	pickValue(t, a, "none")
	if v, ok := dbValue(t, dir, "ARES_REASONING_EFFORT"); ok {
		t.Errorf("ARES_REASONING_EFFORT must be deleted, got %q", v)
	}
	if a.rt.Config.ReasoningEffort != "" {
		t.Errorf("rt.Config.ReasoningEffort = %q, want empty", a.rt.Config.ReasoningEffort)
	}
	if rc := a.rt.Roles.Role("worker"); rc == nil || rc.ReasoningEffort != "" {
		t.Errorf("worker ReasoningEffort = %+v, want empty", rc)
	}
	sd = openSelectDialog(t, a)
	dmItem, _ = findSelectItem(sd.items, "defaultmodel")
	if dmItem.Desc != "deepseek/deepseek-flash" {
		t.Errorf("default model desc after reset = %q, want deepseek/deepseek-flash", dmItem.Desc)
	}

	// 3. Esc в пикере усилий — значение не меняется.
	pickValue(t, a, "defaultmodel")
	pickValue(t, a, "preset/deepseek/deepseek-flash")
	pickValue(t, a, "high")
	pickValue(t, a, "defaultmodel")
	pickValue(t, a, "preset/deepseek/deepseek-flash")
	openSelectDialog(t, a) // пикер усилий
	a.handleKey(kKind(term.KeyEsc))
	sd = openSelectDialog(t, a)
	if sd.Title() != "Settings" {
		t.Fatalf("after Esc in effort picker dialog = %q, want Settings", sd.Title())
	}
	if v, ok := dbValue(t, dir, "ARES_REASONING_EFFORT"); !ok || v != "high" {
		t.Errorf("ARES_REASONING_EFFORT after Esc = %q, %v; want high", v, ok)
	}

	// 4. Models → «Make default» тоже спрашивает усилие и возвращает экран Models.
	pickValue(t, a, "providers")
	pickValue(t, a, "models")
	pickValue(t, a, "mp:deepseek")
	vis := openSelectDialog(t, a)
	if vis.Title() != "Models: DeepSeek" {
		t.Fatalf("visibility title = %q", vis.Title())
	}
	pickValue(t, a, "m:deepseek-flash")
	actions := openSelectDialog(t, a)
	if actions.Title() != "Model: deepseek-flash" {
		t.Fatalf("model actions title = %q", actions.Title())
	}
	pickValue(t, a, "default")
	eff = openSelectDialog(t, a)
	if eff.Title() != "Default model: reasoning effort" {
		t.Fatalf("effort picker title after make-default = %q", eff.Title())
	}
	pickValue(t, a, "low")
	if v, ok := dbValue(t, dir, "ARES_REASONING_EFFORT"); !ok || v != "low" {
		t.Errorf("ARES_REASONING_EFFORT after make-default = %q, %v; want low", v, ok)
	}
	vis = openSelectDialog(t, a)
	if vis.Title() != "Models: DeepSeek" {
		t.Fatalf("after effort pick dialog = %q, want Models: DeepSeek", vis.Title())
	}
}
