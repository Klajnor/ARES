package tui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ares/internal/config"
	"ares/internal/i18n"
	"ares/internal/providers"
	"ares/internal/settings"
	"ares/internal/term"
)

// newMenuAppFresh создаёт приложение без настроенной глобальной модели (ARES_MODEL и
// ARES_BASE_URL пусты): подключение первого провайдера в мастере Connect выбирает и
// сохраняет модель как при первичной настройке.
func newMenuAppFresh(t *testing.T) (*fsApp, map[string]string) {
	t.Helper()
	t.Setenv("ARES_LANG", "en")
	for _, p := range providers.Presets() {
		for _, name := range p.KeyEnvList() {
			t.Setenv(name, "")
		}
	}
	root, _, ws, env := setupTUIEnv(t, "en")
	env["ARES_MODEL"] = ""
	env["ARES_BASE_URL"] = ""
	for _, k := range menuEnvKeys {
		t.Setenv(k, env[k])
	}
	// Файлы конфигурации ролей из процесса не должны подменять роли в изолированном каталоге.
	t.Setenv("ARES_AGENTS_FILE", "")
	t.Setenv("ARES_ROLES_FILE", "")
	return newTestFSApp(t, root, ws, env, &fakeLLM{reply: "pong"}), env
}

// uiChatRecorder — потокобезопасный журнал запросов chat-пробы.
type uiChatRecorder struct {
	mu       sync.Mutex
	hits     int
	sessions []string
	auths    []string
	paths    []string
}

func (r *uiChatRecorder) snapshot() (int, []string, []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.hits, append([]string(nil), r.sessions...), append([]string(nil), r.auths...)
}

// newUIChatServer поднимает офлайн httptest: пустой x-opencode-session → 400;
// decide(r) может вернуть (status, body) для ошибки либо (0, "") — успешный chat JSON.
func newUIChatServer(t *testing.T, decide func(r *http.Request) (int, string)) (*httptest.Server, *uiChatRecorder) {
	t.Helper()
	rec := &uiChatRecorder{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		sid := r.Header.Get("x-opencode-session")
		rec.mu.Lock()
		rec.hits++
		rec.sessions = append(rec.sessions, sid)
		rec.auths = append(rec.auths, r.Header.Get("Authorization"))
		rec.paths = append(rec.paths, r.URL.Path)
		rec.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if sid == "" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"type":"error","error":{"type":"MissingSessionID","message":"missing x-opencode-session"}}`)
			return
		}
		if decide != nil {
			if status, body := decide(r); status != 0 {
				w.WriteHeader(status)
				_, _ = io.WriteString(w, body)
				return
			}
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}]}`)
	}))
	t.Cleanup(srv.Close)
	return srv, rec
}

// uiOpenConnect открывает /settings → Providers → Connect (пикер всех провайдеров).
func uiOpenConnect(t *testing.T, a *fsApp) *selectDialog {
	t.Helper()
	a.runCommand(Command{Name: "settings"})
	pickValue(t, a, "providers")
	pickValue(t, a, "connect")
	return openSelectDialog(t, a)
}

// uiStartConnect выбирает провайдера в Connect-пикере и оставляет открытым ввод ключа.
func uiStartConnect(t *testing.T, a *fsApp, providerID string) *inputDialog {
	t.Helper()
	uiOpenConnect(t, a)
	pickValue(t, a, "cp:"+providerID)
	in := openInputDialog(t, a)
	if !in.masked {
		t.Errorf("Connect key input must be masked")
	}
	return in
}

// uiSubmitInput вводит value в открытый input-диалог (Ctrl+U очищает) и жмёт Enter.
func uiSubmitInput(t *testing.T, a *fsApp, value string) {
	t.Helper()
	in := openInputDialog(t, a)
	in.HandleKey(kKind(term.KeyCtrlU))
	if value != "" {
		typeKeys(in, value)
	}
	a.handleKey(kKind(term.KeyEnter))
}

// uiAcceptInput подтверждает открытый input-диалог Enter без изменений.
func uiAcceptInput(t *testing.T, a *fsApp) {
	t.Helper()
	openInputDialog(t, a)
	a.handleKey(kKind(term.KeyEnter))
}

// waitUIProbe крутит pollProviderProbe до завершения фоновой пробы.
func waitUIProbe(t *testing.T, a *fsApp, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		a.pollProviderProbe()
		if a.providerProbeCh == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("probe did not finish within %v, dlg=%T", timeout, a.dlg)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// uiDBProviderKey читает активный ключ провайдера из ares.db (без печати секрета).
func uiDBProviderKey(t *testing.T, settingsDir, provider string) (string, bool) {
	t.Helper()
	db, err := settings.Open(config.SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatalf("settings.Open: %v", err)
	}
	defer func() { _ = db.Close() }()
	secret, _, ok, err := db.ActiveProviderKey(provider)
	if err != nil {
		t.Fatalf("ActiveProviderKey(%s): %v", provider, err)
	}
	return secret, ok
}

// TestSettingsMenuSimplifiedHasProvidersAndAgents: /settings = ровно 15 пунктов
// (providers, agents, default model, fallback + системные + knowledge sync), старые пункты удалены;
// Providers = 3 пункта.
func TestSettingsMenuSimplifiedHasProvidersAndAgents(t *testing.T) {
	a, _ := newMenuApp(t)
	a.runCommand(Command{Name: "settings"})
	d := openSelectDialog(t, a)
	if d.Title() != "Settings" {
		t.Fatalf("title = %q", d.Title())
	}
	want := []string{"providers", "agents", "defaultmodel", "fallback", "language", "projects", "workspaces", "timeout", "context", "reserve", "keep", "queue", "statuscontext", "permissions", "knowledgesync"}
	got := make([]string, 0, len(d.items))
	for _, it := range d.items {
		got = append(got, it.Value)
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("settings items = %v, want %v", got, want)
	}
	for _, old := range []string{"login", "model", "thinking", "baseurl", "apikeys", "logout"} {
		if _, ok := findSelectItem(d.items, old); ok {
			t.Errorf("settings menu still has removed item %q", old)
		}
	}
	providersItem, _ := findSelectItem(d.items, "providers")
	if providersItem.Label != "Providers" || !strings.Contains(providersItem.Desc, "connected 0 of") {
		t.Errorf("providers item = %+v", providersItem)
	}
	agentsItem, _ := findSelectItem(d.items, "agents")
	if agentsItem.Label != "Agents" {
		t.Errorf("agents label = %q", agentsItem.Label)
	}
	if strings.Contains(agentsItem.Desc, "%!") || !strings.Contains(agentsItem.Desc, "agents") || !strings.Contains(agentsItem.Desc, "default") {
		t.Errorf("agents desc = %q", agentsItem.Desc)
	}
	// «Default model» идёт сразу после Agents и показывает провайдер/модель.
	dmItem, _ := findSelectItem(d.items, "defaultmodel")
	if dmItem.Label != "Default model" || dmItem.Desc != "openai/test-model" {
		t.Errorf("default model item = %+v", dmItem)
	}
	for i, it := range d.items {
		if it.Value == "defaultmodel" && (i == 0 || d.items[i-1].Value != "agents") {
			t.Errorf("default model item position = %d, want right after agents", i)
		}
	}
	// «Fallback» идёт сразу после Default model; у primary-агента fallback пуст.
	fbItem, ok := findSelectItem(d.items, "fallback")
	if !ok || fbItem.Label != "Fallback" || fbItem.Desc != "none" {
		t.Errorf("fallback item = %+v (ok=%v)", fbItem, ok)
	}
	if fbItem.Label != "Fallback" {
		t.Errorf("fallback label = %q", fbItem.Label)
	}
	for i, it := range d.items {
		if it.Value == "fallback" && (i == 0 || d.items[i-1].Value != "defaultmodel") {
			t.Errorf("fallback item position = %d, want right after defaultmodel", i)
		}
	}
	// «Knowledge sync» — последний пункт /settings.
	ksItem, ksOK := findSelectItem(d.items, "knowledgesync")
	if !ksOK || ksItem.Label != "Knowledge sync" || strings.TrimSpace(ksItem.Desc) == "" || strings.Contains(ksItem.Desc, "%!") {
		t.Errorf("knowledge sync item = %+v (ok=%v)", ksItem, ksOK)
	}

	// Providers submenu: ровно 3 пункта в порядке connect/list/models + Back.
	pickValue(t, a, "providers")
	pd := openSelectDialog(t, a)
	if pd.Title() != "Providers" {
		t.Fatalf("providers submenu title = %q", pd.Title())
	}
	if len(pd.items) != 4 {
		t.Fatalf("providers submenu items = %v, want connect,list,models,back", matchedValues(pd))
	}
	wantSub := []string{"connect", "list", "models", "back"}
	for i, w := range wantSub {
		if pd.items[i].Value != w {
			t.Errorf("providers submenu[%d].Value = %q, want %q", i, pd.items[i].Value, w)
		}
	}
	if pd.items[0].Label != "Connect" || pd.items[1].Label != "List" || pd.items[2].Label != "Models" {
		t.Errorf("providers submenu labels = %q/%q/%q", pd.items[0].Label, pd.items[1].Label, pd.items[2].Label)
	}
	for _, it := range pd.items {
		if strings.Contains(it.Desc, "%!") || strings.Contains(it.Label, "%!") {
			t.Errorf("providers submenu item has format error: %+v", it)
		}
	}
	a.handleKey(kKind(term.KeyEsc))
	if sd := openSelectDialog(t, a); sd.Title() != "Settings" {
		t.Errorf("Esc from Providers: title = %q, want Settings", sd.Title())
	}

	// 14 встроенных команд и новые подсказки перенесённых /login, /logout.
	if n := len(CommandSpecs()); n != 14 {
		t.Errorf("built-in commands = %d, want 14", n)
	}
	if u, ok := movedCommandUsage("login"); !ok || !strings.Contains(u, "Providers -> Connect") {
		t.Errorf("movedCommandUsage(login) = %q, %v", u, ok)
	}
	if u, ok := movedCommandUsage("logout"); !ok || !strings.Contains(u, "Providers -> List") {
		t.Errorf("movedCommandUsage(logout) = %q, %v", u, ok)
	}
	// RU-паритет новых ключей: переводы есть и форматируются без %!.
	for _, key := range []string{
		"tui.settings.item.agents", "tui.settings.agentsDesc",
		"tui.providers.menu.connect", "tui.providers.menu.connectDesc",
		"tui.providers.menu.list", "tui.providers.menu.listDesc",
		"tui.providers.menu.models", "tui.providers.menu.modelsDesc",
		"tui.providers.noneConnected", "tui.providers.goKeyHint",
		"tui.providers.connectKeyPrompt", "tui.providers.connectTestFailed", "tui.providers.connectVerified",
		"tui.settings.item.defaultModel", "tui.defaultModel.hint",
		"tui.providers.connectVerifiedKeep", "tui.providers.modelActionsTitle",
		"tui.providers.modelMakeDefault", "tui.providers.modelMakeDefaultDesc",
		"tui.providers.modelHideAction", "tui.providers.modelHideActionDesc",
		"tui.providers.modelShowAction", "tui.providers.modelShowActionDesc",
		"tui.settings.item.fallback", "tui.settings.fallbackDesc",
		"tui.fallback.none", "tui.fallback.title", "tui.fallback.agentsTitle",
		"tui.fallback.agentDesc", "tui.fallback.empty", "tui.fallback.hint",
		"tui.fallback.add", "tui.fallback.addDesc", "tui.fallback.fullDesc",
		"tui.fallback.full", "tui.fallback.addTitle", "tui.fallback.noModels",
		"tui.fallback.itemDesc", "tui.fallback.itemActionsTitle",
		"tui.fallback.moveUp", "tui.fallback.moveUpDesc",
		"tui.fallback.moveDown", "tui.fallback.moveDownDesc",
		"tui.fallback.remove", "tui.fallback.removeDesc", "tui.fallback.saved",
		"tui.providers.modelFallbackAdd", "tui.providers.modelFallbackAddDesc",
		"tui.providers.modelFallbackRemove", "tui.providers.modelFallbackRemoveDesc",
		"tui.providers.modelInFallback",
		"tui.agent.permissions", "tui.agent.permissionsTitle",
		"tui.agent.permPolicyNoRules", "tui.agent.permRestrictEdit",
		"tui.agent.add", "tui.agent.add.idTitle", "tui.agent.delete", "tui.agent.deleteTitle",
		"roles.error.agentIDBuiltin", "roles.error.agentIDExists", "roles.error.agentBuiltinDelete",
	} {
		ru := i18n.T("ru", key)
		if ru == key || strings.TrimSpace(ru) == "" {
			t.Errorf("missing RU translation for %q", key)
		}
	}
	if ru := i18n.T("ru", "tui.providers.connectTestFailed", "x"); strings.Contains(ru, "%!") {
		t.Errorf("RU connectTestFailed format error: %q", ru)
	}
	if ru := i18n.T("ru", "tui.settings.agentsDesc", 8, "orchestrator_smart"); strings.Contains(ru, "%!") {
		t.Errorf("RU agentsDesc format error: %q", ru)
	}
}

// TestConnectProbesBeforeSavingSuccessAndModelChange: полный поток Connect через UI с
// офлайн-сервером: ключ проверяется до сохранения (пока проба идёт — БД не тронута),
// при успехе ключ/настройки сохраняются, модель применяется к сессии.
func TestConnectProbesBeforeSavingSuccessAndModelChange(t *testing.T) {
	a, env := newMenuAppFresh(t)
	dir := env["ARES_HOME"]
	const candKey = "cand-go-123456789"
	srv, rec := newUIChatServer(t, func(r *http.Request) (int, string) {
		if r.Header.Get("Authorization") == "Bearer "+candKey {
			return 0, ""
		}
		return http.StatusUnauthorized, `{"error":{"message":"bad credential"}}`
	})
	writeTUImodelsJSON(t, dir, `{"providers": {
		"acme-go": {"name": "Acme Go", "api": "openai", "baseUrl": `+jsonQuoteTUI(srv.URL)+`, "defaultModel": "m1", "models": [{"id": "m1"}, {"id": "m2"}]}
	}}`)
	s, err := a.rt.Storage.CreateSession("connect-sess", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &s
	beforeBase, beforeModel := a.rt.Config.BaseURL, a.rt.Config.Model
	if keys, _ := a.rt.ProviderKeySummaries("acme-go"); len(keys) != 0 {
		t.Fatalf("precondition: acme-go keys = %d", len(keys))
	}

	in := uiStartConnect(t, a, "acme-go")
	typeKeys(in, candKey)
	a.handleKey(kKind(term.KeyEnter))
	base := openInputDialog(t, a)
	if base.Value() != srv.URL {
		t.Fatalf("base URL prefill = %q, want %q", base.Value(), srv.URL)
	}
	a.handleKey(kKind(term.KeyEnter))
	mp := openSelectDialog(t, a)
	if _, ok := findSelectItem(mp.items, "m:m1"); !ok {
		t.Fatalf("model picker missing m:m1: %v", matchedValues(mp))
	}
	if _, ok := findSelectItem(mp.items, "m:m2"); !ok {
		t.Fatalf("model picker missing m:m2: %v", matchedValues(mp))
	}
	pickValue(t, a, "m:m2")

	// Открыт диалог ожидания пробы; до её завершения БД/настройки не меняются.
	waitDlg := openSelectDialog(t, a)
	if !strings.Contains(waitDlg.Title(), "Acme Go") {
		t.Fatalf("waiting dialog title = %q", waitDlg.Title())
	}
	if keys, _ := a.rt.ProviderKeySummaries("acme-go"); len(keys) != 0 {
		t.Errorf("key saved before probe finished: %d keys", len(keys))
	}
	if a.rt.Config.BaseURL != beforeBase || a.rt.Config.Model != beforeModel {
		t.Errorf("settings changed before probe finished: base=%q model=%q", a.rt.Config.BaseURL, a.rt.Config.Model)
	}

	waitUIProbe(t, a, 5*time.Second)
	if secret, ok := uiDBProviderKey(t, dir, "acme-go"); !ok || secret != candKey {
		t.Errorf("acme-go active key missing after verified probe (ok=%v)", ok)
	}
	if a.rt.Config.Provider != "openai" || a.rt.Config.BaseURL != srv.URL || a.rt.Config.Model != "m2" || a.rt.Config.APIKey != candKey {
		t.Errorf("rt.Config after connect = provider %q base %q model %q (key set=%v)", a.rt.Config.Provider, a.rt.Config.BaseURL, a.rt.Config.Model, a.rt.Config.APIKey != "")
	}
	ss, err := a.rt.Storage.ActiveSessionSettings(s.ID)
	if err != nil || !ss.HasModel || ss.Model != "m2" || ss.BaseURL != srv.URL || ss.Provider != "openai" {
		t.Errorf("ActiveSessionSettings = %+v, err=%v", ss, err)
	}
	if !strings.Contains(a.status, "Connected and verified") || !strings.Contains(a.status, "Acme Go") || !strings.Contains(a.status, "m2") {
		t.Errorf("status = %q", a.status)
	}
	if pd := openSelectDialog(t, a); pd.Title() != "Providers" {
		t.Fatalf("after success dialog = %q, want Providers submenu", pd.Title())
	}
	// Счётчик connected в /settings вырос, а List показывает подключённого провайдера.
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
	hits, sessions, auths := rec.snapshot()
	if hits != 1 || len(sessions) != 1 || !strings.HasPrefix(sessions[0], "ses_") || auths[0] != "Bearer "+candKey {
		t.Errorf("probe requests: hits=%d sessions=%v authOK=%v", hits, sessions, len(auths) == 1 && auths[0] == "Bearer "+candKey)
	}
}

// TestConnectFailedProbeKeepsOldKeySettingsAndHidesSecret: 401 с эхом кандидата —
// ключ/настройки/сессия НЕ меняются, секрет замаскирован, ввод ключа открывается
// снова; повторный ввод рабочего ключа сохраняет его.
func TestConnectFailedProbeKeepsOldKeySettingsAndHidesSecret(t *testing.T) {
	a, env := newMenuAppFresh(t)
	dir := env["ARES_HOME"]
	const (
		oldKey  = "old-saved-key-ABCDEF"
		badCand = "cand-secret-LEAK-777"
		goodKey = "good-key-OK-555"
	)
	srv, rec := newUIChatServer(t, func(r *http.Request) (int, string) {
		auth := r.Header.Get("Authorization")
		if auth == "Bearer "+goodKey {
			return 0, ""
		}
		token := strings.TrimPrefix(auth, "Bearer ")
		return http.StatusUnauthorized, `{"error":{"message":"invalid key ` + token + `"}}`
	})
	writeTUImodelsJSON(t, dir, `{"providers": {
		"failprov": {"name": "Fail Prov", "api": "openai", "baseUrl": `+jsonQuoteTUI(srv.URL)+`, "defaultModel": "fm", "models": [{"id": "fm"}]}
	}}`)
	if _, err := a.rt.SaveProviderKey("failprov", "", oldKey); err != nil {
		t.Fatal(err)
	}
	s, err := a.rt.Storage.CreateSession("fail-sess", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &s
	beforeBase, beforeModel := a.rt.Config.BaseURL, a.rt.Config.Model
	beforeSettings, err := a.rt.Storage.ActiveSessionSettings(s.ID)
	if err != nil {
		t.Fatalf("ActiveSessionSettings: %v", err)
	}

	in := uiStartConnect(t, a, "failprov")
	typeKeys(in, badCand)
	a.handleKey(kKind(term.KeyEnter))
	uiAcceptInput(t, a)
	pickValue(t, a, "m:fm")
	waitUIProbe(t, a, 5*time.Second)

	if secret, ok := uiDBProviderKey(t, dir, "failprov"); !ok || secret != oldKey {
		t.Errorf("failed probe replaced stored key (ok=%v)", ok)
	}
	if a.rt.Config.BaseURL != beforeBase || a.rt.Config.Model != beforeModel {
		t.Errorf("failed probe changed settings: base=%q model=%q", a.rt.Config.BaseURL, a.rt.Config.Model)
	}
	afterSettings, err := a.rt.Storage.ActiveSessionSettings(s.ID)
	if err != nil {
		t.Fatalf("ActiveSessionSettings: %v", err)
	}
	if afterSettings != beforeSettings {
		t.Errorf("failed probe changed session settings: %+v -> %+v", beforeSettings, afterSettings)
	}
	kind, text := lastBlockText(a)
	if kind != blockError || !strings.Contains(text, "401") {
		t.Errorf("error block = %v %q, want 401 error", kind, text)
	}
	if strings.Contains(text, badCand) || strings.Contains(text, "cand-secret") {
		t.Errorf("error block leaks candidate secret: %q", text)
	}
	for _, b := range a.blocks {
		if strings.Contains(b.text, badCand) {
			t.Errorf("transcript leaks candidate secret: %q", b.text)
		}
	}
	if strings.Contains(a.status, badCand) {
		t.Errorf("status leaks candidate secret: %q", a.status)
	}
	reopened := openInputDialog(t, a)
	if !reopened.masked || strings.TrimSpace(reopened.Value()) != "" {
		t.Errorf("retry key input: masked=%v prefilled=%q (want empty)", reopened.masked, reopened.Value())
	}

	// Повторный ввод рабочего ключа → сохранение и применение настроек.
	typeKeys(reopened, goodKey)
	a.handleKey(kKind(term.KeyEnter))
	uiAcceptInput(t, a) // base URL prefill (srv.URL)
	pickValue(t, a, "m:fm")
	waitUIProbe(t, a, 5*time.Second)
	if secret, ok := uiDBProviderKey(t, dir, "failprov"); !ok || secret != goodKey {
		t.Errorf("good key not saved after retry (ok=%v)", ok)
	}
	if a.rt.Config.Model != "fm" || a.rt.Config.BaseURL != srv.URL || a.rt.Config.APIKey != goodKey {
		t.Errorf("settings after retry = base %q model %q", a.rt.Config.BaseURL, a.rt.Config.Model)
	}
	if !strings.Contains(a.status, "Connected and verified") {
		t.Errorf("status after retry = %q", a.status)
	}
	hits, sessions, _ := rec.snapshot()
	if hits != 2 {
		t.Errorf("probe hits = %d, want 2 (failed candidate + good key)", hits)
	}
	for i, sid := range sessions {
		if !strings.HasPrefix(sid, "ses_") {
			t.Errorf("request[%d] session header = %q", i, sid)
		}
	}
}

// TestConnectCancelProbeIgnoresLateResult: отмена пробы в диалоге ожидания отменяет запрос,
// переводит на ввод ключа и игнорирует поздний результат (ничего не сохраняется).
func TestConnectCancelProbeIgnoresLateResult(t *testing.T) {
	a, env := newMenuAppFresh(t)
	dir := env["ARES_HOME"]
	arrived := make(chan struct{}, 1)
	release := make(chan struct{})
	var once sync.Once
	releaseFn := func() { once.Do(func() { close(release) }) }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case arrived <- struct{}{}:
		default:
		}
		select {
		case <-release:
		case <-r.Context().Done():
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}]}`)
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(releaseFn) // LIFO: release срабатывает раньше srv.Close
	writeTUImodelsJSON(t, dir, `{"providers": {
		"slow-c": {"name": "Slow C", "api": "openai", "baseUrl": `+jsonQuoteTUI(srv.URL)+`, "defaultModel": "sm", "models": [{"id": "sm"}]}
	}}`)
	beforeBase, beforeModel := a.rt.Config.BaseURL, a.rt.Config.Model

	in := uiStartConnect(t, a, "slow-c")
	_ = in
	a.handleKey(kKind(term.KeyEnter)) // пустой ключ — текущий/env
	uiAcceptInput(t, a)
	pickValue(t, a, "m:sm")
	select {
	case <-arrived:
	case <-time.After(3 * time.Second):
		t.Fatal("probe request did not arrive")
	}
	if a.providerProbeCh == nil {
		t.Fatal("probe fields cleared before cancel")
	}
	pickValue(t, a, "cancel")
	if a.providerProbeCh != nil || a.providerProbeCancel != nil || a.connectProbe != nil {
		t.Fatalf("cancel did not clear probe fields: ch=%v cancel=%v connect=%v", a.providerProbeCh != nil, a.providerProbeCancel != nil, a.connectProbe != nil)
	}
	if _, ok := a.dlg.(*inputDialog); !ok {
		t.Fatalf("after cancel dialog = %T, want key input", a.dlg)
	}
	releaseFn()
	time.Sleep(50 * time.Millisecond)
	a.pollProviderProbe()
	if keys, _ := a.rt.ProviderKeySummaries("slow-c"); len(keys) != 0 {
		t.Errorf("cancelled probe saved keys: %d", len(keys))
	}
	if a.rt.Config.BaseURL != beforeBase || a.rt.Config.Model != beforeModel {
		t.Errorf("cancelled probe changed settings: base=%q model=%q", a.rt.Config.BaseURL, a.rt.Config.Model)
	}
	for _, b := range a.blocks {
		if strings.Contains(b.text, "Connected and verified") {
			t.Errorf("cancelled probe wrote success block: %q", b.text)
		}
	}
	if _, ok := a.dlg.(*inputDialog); !ok {
		t.Errorf("late result changed dialog: %T", a.dlg)
	}
}

// TestProvidersListShowsOnlyConnectedAndActionsDisconnect: List/Models показывают только
// подключённых; Disconnect из действий удаляет ключи только этого провайдера и обновляет List;
// при 0 подключённых — статус noneConnected и возврат в подменю Providers.
func TestProvidersListShowsOnlyConnectedAndActionsDisconnect(t *testing.T) {
	a, _ := newMenuApp(t)
	const (
		secretDeep = "sk-list-deep-1111"
		secretGroq = "sk-list-groq-2222"
	)
	if _, err := a.rt.SaveProviderKey("deepseek", "", secretDeep); err != nil {
		t.Fatal(err)
	}
	if _, err := a.rt.SaveProviderKey("groq", "", secretGroq); err != nil {
		t.Fatal(err)
	}
	a.runCommand(Command{Name: "settings"})
	pickValue(t, a, "providers")
	pickValue(t, a, "list")
	d := openSelectDialog(t, a)
	if d.Title() != "List" {
		t.Fatalf("list title = %q", d.Title())
	}
	var lp []string
	for _, it := range d.items {
		if strings.HasPrefix(it.Value, "lp:") {
			lp = append(lp, it.Value)
			for _, s := range []string{secretDeep, secretGroq} {
				if strings.Contains(it.Label, s) || strings.Contains(it.Desc, s) {
					t.Errorf("list leaks secret: %+v", it)
				}
			}
		}
	}
	if len(lp) != 2 || !containsValue(lp, "lp:deepseek") || !containsValue(lp, "lp:groq") {
		t.Fatalf("list connected providers = %v, want exactly lp:deepseek and lp:groq", lp)
	}
	for _, it := range d.items {
		if strings.HasPrefix(it.Value, "lp:") && !strings.HasPrefix(it.Desc, "✓") {
			t.Errorf("connected item without marker: %+v", it)
		}
	}

	// Действия подключённого провайдера → Disconnect (подтверждение) → Esc → List обновился.
	pickValue(t, a, "lp:groq")
	ad := openSelectDialog(t, a)
	if ad.Title() != "Provider: Groq" {
		t.Fatalf("actions title = %q", ad.Title())
	}
	for _, v := range []string{"key", "probe", "models", "use", "logout"} {
		if _, ok := findSelectItem(ad.items, v); !ok {
			t.Errorf("actions missing %q: %v", v, matchedValues(ad))
		}
	}
	pickValue(t, a, "logout")
	if _, ok := a.dlg.(*confirmDialog); !ok {
		t.Fatalf("expected confirm dialog, got %T", a.dlg)
	}
	a.handleKey(kRune('y'))
	if keys, _ := a.rt.ProviderKeySummaries("groq"); len(keys) != 0 {
		t.Errorf("groq keys after disconnect = %d, want 0", len(keys))
	}
	// После disconnect открыто меню действий; Esc ведёт в обновлённый List.
	if dd := openSelectDialog(t, a); dd.Title() != "Provider: Groq" {
		t.Fatalf("after disconnect title = %q", dd.Title())
	}
	a.handleKey(kKind(term.KeyEsc))
	listAfter := openSelectDialog(t, a)
	var lpAfter []string
	for _, it := range listAfter.items {
		if strings.HasPrefix(it.Value, "lp:") {
			lpAfter = append(lpAfter, it.Value)
		}
	}
	if len(lpAfter) != 1 || lpAfter[0] != "lp:deepseek" {
		t.Errorf("list after disconnect = %v, want only lp:deepseek", lpAfter)
	}
	if keys, _ := a.rt.ProviderKeySummaries("deepseek"); len(keys) != 1 {
		t.Errorf("deepseek keys after groq disconnect = %d, want 1", len(keys))
	}

	// Пустые List и Models: статус noneConnected и возврат в подменю Providers.
	for _, pick := range []string{"list", "models"} {
		b, _ := newMenuApp(t)
		b.runCommand(Command{Name: "settings"})
		pickValue(t, b, "providers")
		pickValue(t, b, pick)
		if b.status != i18n.T("en", "tui.providers.noneConnected") {
			t.Errorf("%s empty status = %q, want noneConnected", pick, b.status)
		}
		sd := openSelectDialog(t, b)
		if sd.Title() != "Providers" || len(sd.items) != 4 {
			t.Errorf("%s empty did not return to Providers submenu: title=%q items=%v", pick, sd.Title(), matchedValues(sd))
		}
	}
}

// TestProvidersModelsOnlyConnectedAndToggle: Models показывает только подключённые
// провайдеры; выбор модели открывает действия (сделать по умолчанию / скрыть / показать);
// скрытие и показ работают, Back возвращает в Models.
func TestProvidersModelsOnlyConnectedAndToggle(t *testing.T) {
	a, _ := newMenuApp(t)
	if _, err := a.rt.SaveProviderKey("deepseek", "", "sk-models-deep-3333"); err != nil {
		t.Fatal(err)
	}
	p, ok := findProvider(a.providerList(), "deepseek")
	if !ok || len(p.Models) == 0 {
		t.Fatal("deepseek preset has no models")
	}
	modelID := p.Models[0].ID

	a.runCommand(Command{Name: "settings"})
	pickValue(t, a, "providers")
	pickValue(t, a, "models")
	d := openSelectDialog(t, a)
	if d.Title() != "Models" {
		t.Fatalf("models picker title = %q", d.Title())
	}
	var mp []string
	for _, it := range d.items {
		if strings.HasPrefix(it.Value, "mp:") {
			mp = append(mp, it.Value)
		}
	}
	if len(mp) != 1 || mp[0] != "mp:deepseek" {
		t.Fatalf("models picker providers = %v, want only mp:deepseek", mp)
	}
	if _, ok := findSelectItem(d.items, "mp:groq"); ok {
		t.Errorf("unconnected groq shown in Models picker")
	}
	pickValue(t, a, "mp:deepseek")
	vis := openSelectDialog(t, a)
	if vis.Title() != "Models: DeepSeek" {
		t.Fatalf("visibility title = %q", vis.Title())
	}
	for _, v := range []string{"hide_all", "show_all", "m:" + modelID} {
		if _, ok := findSelectItem(vis.items, v); !ok {
			t.Errorf("visibility missing %q: %v", v, matchedValues(vis))
		}
	}
	pickValue(t, a, "m:"+modelID)
	actions := openSelectDialog(t, a)
	if actions.Title() != "Model: "+modelID {
		t.Fatalf("model actions title = %q, want Model: %s", actions.Title(), modelID)
	}
	// Провайдер подключён, модель видима и не текущий дефолт: «Make default» + «Hide» + Back.
	for _, v := range []string{"default", "hide", "back"} {
		if _, ok := findSelectItem(actions.items, v); !ok {
			t.Errorf("model actions missing %q: %v", v, matchedValues(actions))
		}
	}
	if _, ok := findSelectItem(actions.items, "show"); ok {
		t.Errorf("visible model actions must not offer show: %v", matchedValues(actions))
	}
	pickValue(t, a, "hide")
	openSelectDialog(t, a) // экран видимости переоткрыт
	if !a.rt.HiddenModelsSet()["deepseek/"+modelID] {
		t.Errorf("model %q not hidden after hide action", modelID)
	}
	pickValue(t, a, "m:"+modelID)
	actions = openSelectDialog(t, a)
	if _, ok := findSelectItem(actions.items, "default"); ok {
		t.Errorf("hidden model offers make-default: %v", matchedValues(actions))
	}
	if _, ok := findSelectItem(actions.items, "show"); !ok {
		t.Errorf("hidden model actions missing show: %v", matchedValues(actions))
	}
	pickValue(t, a, "show")
	openSelectDialog(t, a)
	if a.rt.HiddenModelsSet()["deepseek/"+modelID] {
		t.Errorf("model %q still hidden after show action", modelID)
	}
	a.handleKey(kKind(term.KeyEsc))
	back := openSelectDialog(t, a)
	if back.Title() != "Models" {
		t.Errorf("Back from visibility title = %q, want Models", back.Title())
	}
	if _, ok := findSelectItem(back.items, "mp:deepseek"); !ok {
		t.Errorf("Back from visibility lost mp:deepseek: %v", matchedValues(back))
	}
}

// TestAgentsSettingsFromSettingsMenuBackAndSave: /settings → Agents — вложенные экраны
// возвращаются назад по цепочке до /settings (не в /agent), модель агента сохраняется.
func TestAgentsSettingsFromSettingsMenuBackAndSave(t *testing.T) {
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	openAgents := func() {
		t.Helper()
		a.runCommand(Command{Name: "settings"})
		pickValue(t, a, "agents")
	}
	openAgents()
	if d := openSelectDialog(t, a); d.Title() != "Agent settings" {
		t.Fatalf("agents list title = %q", d.Title())
	}
	pickValue(t, a, "agent:worker")
	if d := openSelectDialog(t, a); d.Title() != "Agent: worker" {
		t.Fatalf("actions title = %q", d.Title())
	}
	pickValue(t, a, "model")
	if d := openSelectDialog(t, a); d.Title() != "Model: worker" {
		t.Fatalf("model picker title = %q", d.Title())
	}
	// Esc: модель → действия → список агентов → /settings (НЕ /agent).
	a.handleKey(kKind(term.KeyEsc))
	if d := openSelectDialog(t, a); d.Title() != "Agent: worker" {
		t.Fatalf("Esc from model picker: %q", d.Title())
	}
	a.handleKey(kKind(term.KeyEsc))
	if d := openSelectDialog(t, a); d.Title() != "Agent settings" {
		t.Fatalf("Esc from actions: %q", d.Title())
	}
	a.handleKey(kKind(term.KeyEsc))
	sd := openSelectDialog(t, a)
	if sd.Title() != "Settings" {
		t.Fatalf("Esc from agents list: title = %q, want Settings", sd.Title())
	}
	if _, ok := findSelectItem(sd.items, "providers"); !ok {
		t.Fatalf("settings menu items after back: %v", matchedValues(sd))
	}
	if _, ok := findSelectItem(sd.items, "agents"); !ok {
		t.Fatalf("settings menu lost agents: %v", matchedValues(sd))
	}

	// Сохранение модели из потока /settings → Agents (deepseek должен быть подключён:
	// пикер модели агента показывает только подключённых провайдеров).
	if _, err := a.rt.SaveProviderKey("deepseek", "", "sk-agent-deep-3333"); err != nil {
		t.Fatal(err)
	}
	pickValue(t, a, "agents")
	pickValue(t, a, "agent:worker")
	pickValue(t, a, "model")
	pickValue(t, a, "preset/deepseek/deepseek-v4-pro")
	effort := openSelectDialog(t, a)
	if effort.Title() != "Reasoning effort" {
		t.Fatalf("effort picker title = %q", effort.Title())
	}
	pickValue(t, a, "high")
	if kind, text := lastBlockText(a); kind != blockPlain || !strings.Contains(text, "Agent worker saved") {
		t.Errorf("saved status = %v %q", kind, text)
	}
	rc := a.rt.Roles.Role("worker")
	if rc == nil || rc.Model != "deepseek-v4-pro" || rc.ReasoningEffort != "high" {
		t.Errorf("runtime worker after save = %+v", rc)
	}
	if _, err := os.Stat(filepath.Join(dir, "agents.json")); err != nil {
		t.Errorf("agents.json not written: %v", err)
	}
	// Открыты действия агента (не /agent); Back → список → Back → /settings.
	if d := openSelectDialog(t, a); d.Title() != "Agent: worker" {
		t.Fatalf("after save dialog = %q, want actions", d.Title())
	}
	a.handleKey(kKind(term.KeyEsc))
	if d := openSelectDialog(t, a); d.Title() != "Agent settings" {
		t.Fatalf("back from actions: %q", d.Title())
	}
	a.handleKey(kKind(term.KeyEsc))
	if d := openSelectDialog(t, a); d.Title() != "Settings" {
		t.Errorf("back from agents list: %q, want Settings", d.Title())
	}
}

// TestAgentSettingsListLegacyAgentEntry: старый вход openAgentSettingsList (из /agent)
// по-прежнему возвращает в диалог /agent.
func TestAgentSettingsListLegacyAgentEntry(t *testing.T) {
	a, _ := newMenuApp(t)
	a.openAgentSettingsList()
	if d := openSelectDialog(t, a); d.Title() != "Agent settings" {
		t.Fatalf("legacy list title = %q", d.Title())
	}
	pickValue(t, a, "back")
	if d := openSelectDialog(t, a); d.Title() != "Agent" {
		t.Fatalf("legacy back title = %q, want Agent", d.Title())
	}
}
