package tui

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ares/internal/agent"
	"ares/internal/config"
	"ares/internal/i18n"
	"ares/internal/providers"
	"ares/internal/settings"
	"ares/internal/term"
)

const myProxyModelsJSON = `{"providers": {
	"myproxy": {
		"name": "My Proxy",
		"baseUrl": "http://127.0.0.1:9999/v1",
		"apiKey": "$MY_KEY",
		"defaultModel": "m1",
		"models": [{"id": "m1", "desc": "first"}, {"id": "m2"}]
	}
}}`

func writeTUImodelsJSON(t *testing.T, settingsDir, content string) {
	t.Helper()
	if err := os.MkdirAll(settingsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(settingsDir, "models.json"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestModelPickerCustomProviderFromModelsJSON: провайдер из models.json виден в
// пикере, выбор сохраняет provider/baseURL/model и ключ провайдера (AI_API_KEY,
// ARES_API_KEY удаляется), фиксирует model_change в активной ветке сессии.
func TestModelPickerCustomProviderFromModelsJSON(t *testing.T) {
	a, env := newMenuApp(t)
	t.Setenv("MY_KEY", "sk-my-key")
	dir := env["ARES_HOME"]
	writeTUImodelsJSON(t, dir, myProxyModelsJSON)

	s, err := a.rt.Storage.CreateSession("S", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &s

	a.runCommand(Command{Name: "model"})
	d := openSelectDialog(t, a)
	found := false
	for _, it := range d.items {
		if it.Value == "preset/myproxy/m1" {
			found = true
			if it.Label != "m1" || !strings.Contains(it.Desc, "My Proxy") || !strings.Contains(it.Desc, "first") || !strings.Contains(it.Desc, "default") {
				t.Errorf("описание m1 = %q", it.Desc)
			}
		}
		if it.Value == "preset/myproxy/m2" && (!strings.Contains(it.Desc, "My Proxy") || strings.Contains(it.Desc, "default")) {
			t.Errorf("описание m2 = %q", it.Desc)
		}
	}
	if !found {
		t.Fatalf("в пикере нет preset/myproxy/m1: %+v", matchedValues(d))
	}
	pickValue(t, a, "preset/myproxy/m1")
	if a.dlg != nil {
		t.Fatalf("диалог не закрыт: %T", a.dlg)
	}
	want := map[string]string{
		"ARES_PROVIDER": "openai",
		"ARES_BASE_URL": "http://127.0.0.1:9999/v1",
		"ARES_MODEL":    "m1",
	}
	for k, w := range want {
		if v, ok := dbValue(t, dir, k); !ok || v != w {
			t.Errorf("%s = %q, %v; want %q", k, v, ok, w)
		}
	}
	for _, k := range []string{"AI_API_KEY", "ARES_API_KEY"} {
		if _, ok := dbValue(t, dir, k); ok {
			t.Errorf("%s не должен писаться в settings", k)
		}
	}
	db, err := settings.Open(config.SettingsDBPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	secret, keyName, hasKey, err := db.ActiveProviderKey("myproxy")
	_ = db.Close()
	if err != nil || !hasKey || keyName != "default" || secret != "sk-my-key" {
		t.Errorf("ActiveProviderKey(myproxy) = %q/%q/%v/%v", secret, keyName, hasKey, err)
	}
	if a.rt.Config.Provider != "openai" || a.rt.Config.BaseURL != "http://127.0.0.1:9999/v1" ||
		a.rt.Config.Model != "m1" || a.rt.Config.APIKey != "sk-my-key" {
		t.Errorf("rt.Config = %+v", a.rt.Config)
	}
	st, err := a.rt.Storage.ActiveSessionSettings(s.ID)
	if err != nil || !st.HasModel || st.Provider != "openai" || st.Model != "m1" || st.BaseURL != "http://127.0.0.1:9999/v1" {
		t.Errorf("ActiveSessionSettings = %+v, err=%v", st, err)
	}

	// Прямой аргумент presetID/model тоже применяет ключ провайдера.
	a.runCommand(Command{Name: "model", Arg: "myproxy/m2"})
	if v, _ := dbValue(t, dir, "ARES_MODEL"); v != "m2" {
		t.Errorf("ARES_MODEL = %q", v)
	}
	if _, ok := dbValue(t, dir, "AI_API_KEY"); ok {
		t.Error("AI_API_KEY не должен писаться в settings после /model preset")
	}
	db, err = settings.Open(config.SettingsDBPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	secret, _, hasKey, err = db.ActiveProviderKey("myproxy")
	_ = db.Close()
	if err != nil || !hasKey || secret != "sk-my-key" {
		t.Errorf("ActiveProviderKey(myproxy) после /model = %q/%v/%v", secret, hasKey, err)
	}
	st, err = a.rt.Storage.ActiveSessionSettings(s.ID)
	if err != nil || st.Model != "m2" {
		t.Errorf("ActiveSessionSettings после /model = %+v, err=%v", st, err)
	}
}

// TestOpenCodeGoKeyEnvNotPersistedToDB: ключ opencode-go только из env
// (OPENCODE_API_KEY) не пишется в БД настроек при /model и /login с пустым
// вводом ключа; рантайм получает его из env через app.applyKeyEnv.
func TestOpenCodeGoKeyEnvNotPersistedToDB(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	for _, p := range providers.Presets() {
		for _, name := range p.KeyEnvList() {
			t.Setenv(name, "")
		}
	}
	// runtimeEnv отдаёт приоритет процессному env (существующая переменная перекрывает r.Env).
	t.Setenv("OPENCODE_API_KEY", "oc_sk_x")
	root, _, ws, env := setupTUIEnv(t, "en")
	env["OPENCODE_API_KEY"] = "oc_sk_x"
	for _, k := range menuEnvKeys {
		t.Setenv(k, env[k])
	}
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "pong"})
	dir := env["ARES_HOME"]

	a.runCommand(Command{Name: "model", Arg: "opencode-go/kimi-k3"})
	if a.dlg != nil {
		t.Fatalf("диалог не закрыт: %T", a.dlg)
	}
	if v, ok := dbValue(t, dir, "AI_API_KEY"); ok {
		t.Errorf("AI_API_KEY persisted to DB after /model: %q", v)
	}
	for k, w := range map[string]string{
		"ARES_PROVIDER": "openai",
		"ARES_BASE_URL": "https://opencode.ai/inference/go/openai/v1",
		"ARES_MODEL":    "kimi-k3",
	} {
		if v, ok := dbValue(t, dir, k); !ok || v != w {
			t.Errorf("%s = %q, %v; want %q", k, v, ok, w)
		}
	}
	if a.rt.Config.APIKey != "oc_sk_x" {
		t.Errorf("rt.Config.APIKey = %q, want oc_sk_x", a.rt.Config.APIKey)
	}

	// Connect opencode-go с пустым вводом ключа не копирует env-ключ в БД (локальный
	// endpoint вместо реального opencode.ai — тесты офлайн).
	t.Setenv("OPENCODE_API_KEY", "oc_sk_x")
	root2, _, ws2, env2 := setupTUIEnv(t, "en")
	env2["OPENCODE_API_KEY"] = "oc_sk_x"
	// Первичная настройка: глобальная модель не задана, Connect проходит шаг выбора модели.
	env2["ARES_MODEL"] = ""
	env2["ARES_BASE_URL"] = ""
	for _, k := range menuEnvKeys {
		t.Setenv(k, env2[k])
	}
	t.Setenv("OPENCODE_API_KEY", "oc_sk_x")
	b := newTestFSApp(t, root2, ws2, env2, &fakeLLM{reply: "pong"})
	dir2 := env2["ARES_HOME"]
	srv, rec := newUIChatServer(t, func(r *http.Request) (int, string) {
		if r.Header.Get("Authorization") == "Bearer oc_sk_x" {
			return 0, ""
		}
		return http.StatusUnauthorized, `{"error":{"message":"bad key"}}`
	})
	writeTUImodelsJSON(t, dir2, `{"providers": {"opencode-go": {"baseUrl": `+jsonQuoteTUI(srv.URL+"/inference/go/openai/v1")+`}}}`)
	in := uiStartConnect(t, b, "opencode-go")
	if !strings.Contains(in.prompt, "oc_sk_...") || !strings.Contains(in.prompt, "Personal API key") {
		t.Errorf("opencode-go key prompt missing personal-key hint: %q", in.prompt)
	}
	b.handleKey(kKind(term.KeyEnter)) // пусто → текущий env-ключ, без записи в БД
	base := openInputDialog(t, b)
	if base.Value() != srv.URL+"/inference/go/openai/v1" {
		t.Fatalf("base initial = %q", base.Value())
	}
	b.handleKey(kKind(term.KeyEnter))
	pickValue(t, b, "m:kimi-k3")
	waitUIProbe(t, b, 5*time.Second)
	if title := openSelectDialog(t, b).Title(); title != "Providers" {
		t.Fatalf("после connect ожидалось подменю Providers, получено %q", title)
	}
	b.handleKey(kKind(term.KeyEsc))
	b.handleKey(kKind(term.KeyEsc))
	if b.dlg != nil {
		t.Fatalf("диалог не закрыт: %T", b.dlg)
	}
	if v, ok := dbValue(t, dir2, "AI_API_KEY"); ok {
		t.Errorf("AI_API_KEY persisted to DB after Connect: %q", v)
	}
	if _, ok := dbValue(t, dir2, "ARES_API_KEY"); ok {
		t.Error("ARES_API_KEY must not be written")
	}
	if keys, _ := b.rt.ProviderKeySummaries("opencode-go"); len(keys) != 0 {
		t.Errorf("env key copied into provider_keys: %d keys", len(keys))
	}
	if b.rt.Config.APIKey != "oc_sk_x" {
		t.Errorf("rt.Config.APIKey after Connect = %q, want oc_sk_x", b.rt.Config.APIKey)
	}
	hits, sessions, auths := rec.snapshot()
	if hits == 0 || auths[0] != "Bearer oc_sk_x" || !strings.HasPrefix(sessions[0], "ses_") {
		t.Errorf("probe requests = hits %d, authOK=%v, sessions=%v", hits, len(auths) > 0 && auths[0] == "Bearer oc_sk_x", sessions)
	}
}

// TestConnectCustomProviderAPIKey: Connect с провайдером из models.json —
// пустой ввод ключа берёт provider.APIKey и проверяет его до сохранения,
// Disconnect удаляет сохранённые ключи, непустой ввод перекрывает ключ провайдера.
func TestConnectCustomProviderAPIKey(t *testing.T) {
	t.Run("picker and empty key uses provider key", func(t *testing.T) {
		a, env := newMenuAppFresh(t)
		t.Setenv("MY_KEY", "sk-my-key")
		dir := env["ARES_HOME"]
		srv, rec := newUIChatServer(t, func(r *http.Request) (int, string) {
			if r.Header.Get("Authorization") == "Bearer sk-my-key" {
				return 0, ""
			}
			return http.StatusUnauthorized, `{"error":{"message":"bad key"}}`
		})
		writeTUImodelsJSON(t, dir, `{"providers": {
			"myproxy": {"name": "My Proxy", "baseUrl": `+jsonQuoteTUI(srv.URL)+`, "apiKey": "$MY_KEY", "defaultModel": "m1", "models": [{"id": "m1"}]}
		}}`)

		d := uiOpenConnect(t, a)
		found := false
		for _, it := range d.items {
			if it.Value == "cp:myproxy" {
				found = true
				if it.Label != "My Proxy" {
					t.Errorf("label = %q", it.Label)
				}
			}
		}
		if !found {
			t.Fatalf("в Connect нет myproxy: %+v", matchedValues(d))
		}
		pickValue(t, a, "cp:myproxy")
		in := openInputDialog(t, a)
		if !in.masked {
			t.Error("ввод API-ключа должен быть маскирован")
		}
		a.handleKey(kKind(term.KeyEnter)) // пусто → ключ провайдера (models.json apiKey)
		base := openInputDialog(t, a)
		if base.Value() != srv.URL {
			t.Fatalf("base initial = %q", base.Value())
		}
		a.handleKey(kKind(term.KeyEnter))
		pickValue(t, a, "m:m1")
		waitUIProbe(t, a, 5*time.Second)
		if title := openSelectDialog(t, a).Title(); title != "Providers" {
			t.Fatalf("после connect ожидалось подменю Providers, получено %q", title)
		}
		a.handleKey(kKind(term.KeyEsc))
		a.handleKey(kKind(term.KeyEsc))
		if a.dlg != nil {
			t.Fatalf("диалог не закрыт: %T", a.dlg)
		}
		for k, w := range map[string]string{
			"ARES_PROVIDER": "openai",
			"ARES_BASE_URL": srv.URL,
			"ARES_MODEL":    "m1",
		} {
			if v, ok := dbValue(t, dir, k); !ok || v != w {
				t.Errorf("%s = %q, %v; want %q", k, v, ok, w)
			}
		}
		for _, k := range []string{"AI_API_KEY", "ARES_API_KEY"} {
			if _, ok := dbValue(t, dir, k); ok {
				t.Errorf("%s не должен писаться в settings", k)
			}
		}
		secret, keyName, hasKey, err := func() (string, string, bool, error) {
			db, err := settings.Open(config.SettingsDBPath(dir))
			if err != nil {
				return "", "", false, err
			}
			defer func() { _ = db.Close() }()
			return db.ActiveProviderKey("myproxy")
		}()
		if err != nil || !hasKey || keyName != "default" || secret != "sk-my-key" {
			t.Errorf("ActiveProviderKey(myproxy) = %q/%q/%v/%v", secret, keyName, hasKey, err)
		}
		hits, sessions, auths := rec.snapshot()
		if hits != 1 || auths[0] != "Bearer sk-my-key" || !strings.HasPrefix(sessions[0], "ses_") {
			t.Errorf("probe requests = hits %d authOK=%v sessions=%v", hits, len(auths) > 0 && auths[0] == "Bearer sk-my-key", sessions)
		}
	})

	t.Run("disconnect removes stored key", func(t *testing.T) {
		a, env := newMenuApp(t)
		dir := env["ARES_HOME"]
		writeTUImodelsJSON(t, dir, `{"providers": {
			"myproxy": {"name": "My Proxy", "baseUrl": "http://127.0.0.1:9999/v1", "defaultModel": "m1", "models": [{"id": "m1"}]}
		}}`)
		if _, err := a.rt.SaveProviderKey("myproxy", "default", "sk-stored-old"); err != nil {
			t.Fatal(err)
		}
		a.runCommand(Command{Name: "settings"})
		pickValue(t, a, "providers")
		pickValue(t, a, "list")
		pickValue(t, a, "lp:myproxy")
		pickValue(t, a, "logout")
		if _, ok := a.dlg.(*confirmDialog); !ok {
			t.Fatalf("expected confirm dialog, got %T", a.dlg)
		}
		a.handleKey(kRune('y'))
		db, err := settings.Open(config.SettingsDBPath(dir))
		if err != nil {
			t.Fatal(err)
		}
		_, _, hasKey, err := db.ActiveProviderKey("myproxy")
		_ = db.Close()
		if err != nil || hasKey {
			t.Errorf("ActiveProviderKey(myproxy) = %v, %v; want none", hasKey, err)
		}
		a.handleKey(kKind(term.KeyEsc))
		if a.status != i18n.T("en", "tui.providers.noneConnected") {
			t.Errorf("empty list status = %q", a.status)
		}
	})

	t.Run("non-empty input wins", func(t *testing.T) {
		a, env := newMenuAppFresh(t)
		t.Setenv("MY_KEY", "sk-my-key")
		dir := env["ARES_HOME"]
		srv, rec := newUIChatServer(t, func(r *http.Request) (int, string) {
			if r.Header.Get("Authorization") == "Bearer sk-user" {
				return 0, ""
			}
			return http.StatusUnauthorized, `{"error":{"message":"bad key"}}`
		})
		writeTUImodelsJSON(t, dir, `{"providers": {
			"myproxy": {"name": "My Proxy", "baseUrl": `+jsonQuoteTUI(srv.URL)+`, "apiKey": "$MY_KEY", "defaultModel": "m1", "models": [{"id": "m1"}]}
		}}`)
		in := uiStartConnect(t, a, "myproxy")
		typeKeys(in, "sk-user")
		a.handleKey(kKind(term.KeyEnter))
		uiAcceptInput(t, a) // base URL из models.json
		pickValue(t, a, "m:m1")
		waitUIProbe(t, a, 5*time.Second)
		for _, k := range []string{"AI_API_KEY", "ARES_API_KEY"} {
			if _, ok := dbValue(t, dir, k); ok {
				t.Errorf("%s не должен писаться в settings", k)
			}
		}
		secret, keyName, hasKey, err := func() (string, string, bool, error) {
			db, err := settings.Open(config.SettingsDBPath(dir))
			if err != nil {
				return "", "", false, err
			}
			defer func() { _ = db.Close() }()
			return db.ActiveProviderKey("myproxy")
		}()
		if err != nil || !hasKey || keyName != "default" || secret != "sk-user" {
			t.Errorf("ActiveProviderKey(myproxy) = %q/%q/%v/%v", secret, keyName, hasKey, err)
		}
		hits, _, auths := rec.snapshot()
		if hits != 1 || auths[0] != "Bearer sk-user" {
			t.Errorf("probe must use candidate key: hits=%d authOK=%v", hits, len(auths) > 0 && auths[0] == "Bearer sk-user")
		}
	})
}

// TestModelsJSONOverrideBuiltinBaseURL: переопределение встроенного openai в
// models.json подменяет base URL и в пикере.
func TestModelsJSONOverrideBuiltinBaseURL(t *testing.T) {
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	writeTUImodelsJSON(t, dir, `{"providers": {"openai": {"baseUrl": "https://proxy.example/v1"}}}`)

	a.runCommand(Command{Name: "model"})
	pickValue(t, a, "preset/openai/gpt-4o-mini")
	if a.dlg != nil {
		t.Fatalf("диалог не закрыт: %T", a.dlg)
	}
	for k, w := range map[string]string{
		"ARES_PROVIDER": "openai",
		"ARES_BASE_URL": "https://proxy.example/v1",
		"ARES_MODEL":    "gpt-4o-mini",
	} {
		if v, ok := dbValue(t, dir, k); !ok || v != w {
			t.Errorf("%s = %q, %v; want %q", k, v, ok, w)
		}
	}
	if _, ok := dbValue(t, dir, "AI_API_KEY"); ok {
		t.Error("пустой ключ провайдера не должен писать AI_API_KEY")
	}
}

// TestInvalidModelsJSONShowsErrorAndFallsBack: битый models.json даёт
// локализованную ошибку (полноэкранно и в line-режиме), а меню работают на
// встроенных пресетах.
func TestInvalidModelsJSONShowsErrorAndFallsBack(t *testing.T) {
	a, env := newMenuApp(t)
	writeTUImodelsJSON(t, env["ARES_HOME"], `{"providers": {"nobase": {"models": [{"id": "x"}]}}}`)
	a.runCommand(Command{Name: "model"})
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "cannot load provider config models.json") {
		t.Errorf("ошибка = %v %q", kind, text)
	}
	d := openSelectDialog(t, a)
	hasBuiltin := false
	for _, it := range d.items {
		if it.Value == "preset/deepseek/deepseek-v4-pro" {
			hasBuiltin = true
		}
		if strings.HasPrefix(it.Value, "preset/nobase/") {
			t.Errorf("битый провайдер попал в пикер: %q", it.Value)
		}
	}
	if !hasBuiltin {
		t.Errorf("встроенные пресеты отсутствуют в пикере: %+v", matchedValues(d))
	}
	a.handleKey(kKind(term.KeyEsc))

	// line-режим (ru): ошибка и работа на встроенных пресетах.
	t.Setenv("ARES_LANG", "ru")
	root, _, ws, lenv := setupTUIEnv(t, "ru")
	writeTUImodelsJSON(t, lenv["ARES_HOME"], `{"providers": {"nobase": {"models": [{"id": "x"}]}}}`)
	for _, k := range menuEnvKeys {
		t.Setenv(k, lenv[k])
	}
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader("/model deepseek/deepseek-v4-pro\n/model\n/quit\n"),
		Out: &out, Err: &errOut, Env: lenv,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "pong"} },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, errOut=%s", code, errOut.String())
	}
	text := out.String()
	if !strings.Contains(text, "не удалось загрузить models.json") {
		t.Errorf("line-режим без ошибки загрузки:\n%s", text)
	}
	if !strings.Contains(text, "Модель: DeepSeek · deepseek-v4-pro") {
		t.Errorf("line-режим не применил встроенный пресет:\n%s", text)
	}
}

// TestResolveModelArgWithLoadedList: правила /model <arg> по загруженному списку.
func TestResolveModelArgWithLoadedList(t *testing.T) {
	a, env := newMenuApp(t)
	t.Setenv("MY_KEY", "sk-my-key")
	writeTUImodelsJSON(t, env["ARES_HOME"], myProxyModelsJSON)
	list, err := loadProviderList(a.rt)
	if err != nil {
		t.Fatalf("loadProviderList: %v", err)
	}

	cfg := config.Config{Provider: "openai", BaseURL: "http://127.0.0.1:9999/v1"}
	r, err := resolveModelArg(cfg, list, "m2", "en")
	if err != nil || r.preset || r.provider != "" || r.model != "m2" || r.apiKey != "sk-my-key" {
		t.Errorf("rule a: %+v, err=%v", r, err)
	}
	r, err = resolveModelArg(config.Config{Provider: "openai", BaseURL: "http://127.0.0.1:1"}, list, "myproxy/m2", "en")
	if err != nil || !r.preset || r.provider != "openai" || r.baseURL != "http://127.0.0.1:9999/v1" || r.model != "m2" || r.apiKey != "sk-my-key" {
		t.Errorf("rule b: %+v, err=%v", r, err)
	}
	if _, err := resolveModelArg(config.Config{}, list, "myproxy/", "en"); err == nil || !strings.Contains(err.Error(), "myproxy/") {
		t.Errorf("пустая модель после myproxy/ должна быть ошибкой: %v", err)
	}

	// Провайдер без baseUrl — ошибка Load, fallback на встроенные пресеты.
	writeTUImodelsJSON(t, env["ARES_HOME"], `{"providers": {"nobase": {"models": [{"id": "x"}]}}}`)
	list, err = loadProviderList(a.rt)
	if err == nil || !strings.Contains(err.Error(), "baseUrl") {
		t.Fatalf("ожидалась ошибка baseUrl, получено %v", err)
	}
	if _, ok := findProvider(list, "nobase"); ok {
		t.Error("битый провайдер попал в fallback-список")
	}
	if _, ok := findProvider(list, "deepseek"); !ok {
		t.Error("в fallback нет встроенного deepseek")
	}
}

// TestModelPickerSkipsCustomAndEmptyBaseURLProviders: переопределённый custom
// (с models в models.json) не попадает в пикер, а persistModelPreset
// отказывает провайдеру custom/без baseURL и ничего не пишет.
func TestModelPickerSkipsCustomAndEmptyBaseURLProviders(t *testing.T) {
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	writeTUImodelsJSON(t, dir, `{"providers": {"custom": {"models": [{"id": "m1"}]}}}`)

	a.runCommand(Command{Name: "model"})
	d := openSelectDialog(t, a)
	for _, it := range d.items {
		if it.Value == "preset/custom/m1" {
			t.Fatalf("custom/m1 попал в пикер: %+v", it)
		}
	}
	a.handleKey(kKind(term.KeyEsc))
	if v, ok := dbValue(t, dir, "ARES_BASE_URL"); ok {
		t.Errorf("ARES_BASE_URL записан: %q", v)
	}

	for _, p := range []providers.Provider{
		{ID: "custom", API: "openai", Models: []providers.ModelInfo{{ID: "m1"}}},
		{ID: "empty", API: "openai", Models: []providers.ModelInfo{{ID: "m1"}}},
	} {
		if _, _, err := persistModelPreset(a.rt, p, "m1"); err == nil {
			t.Errorf("persistModelPreset(%q) должен вернуть ошибку", p.ID)
		}
	}
	if _, ok := dbValue(t, dir, "ARES_MODEL"); ok {
		t.Error("отказ persistModelPreset не должен писать ARES_MODEL")
	}
}

// TestConnectNoKeyProviderStillAppliesAPIKey: провайдер с needsKey:false проходит
// Connect с пустым ключом, но его непустой apiKey из models.json применяется при сохранении.
func TestConnectNoKeyProviderStillAppliesAPIKey(t *testing.T) {
	a, env := newMenuAppFresh(t)
	t.Setenv("MY_KEY", "sk-nokey")
	dir := env["ARES_HOME"]
	srv, rec := newUIChatServer(t, func(r *http.Request) (int, string) {
		if r.Header.Get("Authorization") == "Bearer sk-nokey" {
			return 0, ""
		}
		return http.StatusUnauthorized, `{"error":{"message":"bad key"}}`
	})
	writeTUImodelsJSON(t, dir, `{"providers": {"nokey": {
		"name": "No Key",
		"baseUrl": `+jsonQuoteTUI(srv.URL)+`,
		"apiKey": "$MY_KEY",
		"needsKey": false,
		"models": [{"id": "n1"}]
	}}}`)

	uiStartConnect(t, a, "nokey")
	a.handleKey(kKind(term.KeyEnter)) // пусто — ключ берётся из models.json apiKey
	base := openInputDialog(t, a)
	if base.masked {
		t.Fatal("Base URL не должен быть маскирован")
	}
	if base.Value() != srv.URL {
		t.Fatalf("base initial = %q", base.Value())
	}
	a.handleKey(kKind(term.KeyEnter))
	pickValue(t, a, "m:n1")
	waitUIProbe(t, a, 5*time.Second)
	if _, ok := dbValue(t, dir, "AI_API_KEY"); ok {
		t.Error("AI_API_KEY не должен писаться в settings")
	}
	secret, keyName, hasKey, err := func() (string, string, bool, error) {
		db, err := settings.Open(config.SettingsDBPath(dir))
		if err != nil {
			return "", "", false, err
		}
		defer func() { _ = db.Close() }()
		return db.ActiveProviderKey("nokey")
	}()
	if err != nil || !hasKey || keyName != "default" || secret != "sk-nokey" {
		t.Errorf("ActiveProviderKey(nokey) = %q/%q/%v/%v", secret, keyName, hasKey, err)
	}
	if v, _ := dbValue(t, dir, "ARES_BASE_URL"); v != srv.URL {
		t.Errorf("ARES_BASE_URL = %q", v)
	}
	hits, _, auths := rec.snapshot()
	if hits != 1 || auths[0] != "Bearer sk-nokey" {
		t.Errorf("probe must use models.json apiKey: hits=%d authOK=%v", hits, len(auths) > 0 && auths[0] == "Bearer sk-nokey")
	}
}

// TestModelArgCurrentProviderAPIKeyPersistence: правила (a) и (c) /model для
// текущего провайдера из models.json сохраняют его APIKey через PersistSettings.
func TestModelArgCurrentProviderAPIKeyPersistence(t *testing.T) {
	a, env := newMenuApp(t)
	t.Setenv("MY_KEY", "sk-my-key")
	dir := env["ARES_HOME"]
	writeTUImodelsJSON(t, dir, myProxyModelsJSON)

	// Текущий провайдер — myproxy (models.json), сохранённые ключи очищены.
	a.runCommand(Command{Name: "model", Arg: "myproxy/m1"})
	if v, _ := dbValue(t, dir, "ARES_BASE_URL"); v != "http://127.0.0.1:9999/v1" {
		t.Fatalf("ARES_BASE_URL = %q", v)
	}
	if _, err := a.rt.DisconnectProvider("myproxy"); err != nil {
		t.Fatal(err)
	}
	if _, ok := dbValue(t, dir, "AI_API_KEY"); ok {
		t.Fatal("AI_API_KEY не должен писаться")
	}
	activeKey := func(provider string) (string, bool) {
		t.Helper()
		db, err := settings.Open(config.SettingsDBPath(dir))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = db.Close() }()
		secret, _, ok, err := db.ActiveProviderKey(provider)
		if err != nil {
			t.Fatal(err)
		}
		return secret, ok
	}
	if _, ok := activeKey("myproxy"); ok {
		t.Fatal("ключ должен быть очищен")
	}

	// (a) модель текущего провайдера → ARES_MODEL + ключ провайдера.
	a.runCommand(Command{Name: "model", Arg: "m2"})
	if secret, ok := activeKey("myproxy"); !ok || secret != "sk-my-key" {
		t.Errorf("rule a: ActiveProviderKey(myproxy) = %q, %v; want sk-my-key", secret, ok)
	}
	if _, ok := dbValue(t, dir, "AI_API_KEY"); ok {
		t.Error("rule a: AI_API_KEY не должен писаться в settings")
	}
	if v, _ := dbValue(t, dir, "ARES_MODEL"); v != "m2" {
		t.Errorf("rule a: ARES_MODEL = %q", v)
	}

	// (c) свободная модель для текущего провайдера → ARES_MODEL + ключ.
	if err := a.rt.PersistSettings(nil, []string{"AI_API_KEY", "ARES_API_KEY"}); err != nil {
		t.Fatal(err)
	}
	a.runCommand(Command{Name: "model", Arg: "free-form"})
	if secret, ok := activeKey("myproxy"); !ok || secret != "sk-my-key" {
		t.Errorf("rule c: ActiveProviderKey(myproxy) = %q, %v; want sk-my-key", secret, ok)
	}
	if _, ok := dbValue(t, dir, "AI_API_KEY"); ok {
		t.Error("rule c: AI_API_KEY не должен писаться в settings")
	}
	if v, _ := dbValue(t, dir, "ARES_MODEL"); v != "free-form" {
		t.Errorf("rule c: ARES_MODEL = %q", v)
	}
	if v, _ := dbValue(t, dir, "ARES_BASE_URL"); v != "http://127.0.0.1:9999/v1" {
		t.Errorf("rule c: ARES_BASE_URL = %q", v)
	}
}

// TestLineModeModelPresetAppliesProviderAPIKey: line-режим /model preset/model
// применяет ключ провайдера из models.json.
func TestLineModeModelPresetAppliesProviderAPIKey(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	t.Setenv("MY_KEY", "sk-line-key")
	root, _, ws, env := setupTUIEnv(t, "en")
	writeTUImodelsJSON(t, env["ARES_HOME"], myProxyModelsJSON)
	for _, k := range menuEnvKeys {
		t.Setenv(k, env[k])
	}
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader("/model myproxy/m1\n/quit\n"),
		Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "pong"} },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, errOut=%s", code, errOut.String())
	}
	dir := env["ARES_HOME"]
	for _, k := range []string{"AI_API_KEY", "ARES_API_KEY"} {
		if _, ok := dbValue(t, dir, k); ok {
			t.Errorf("%s не должен писаться в settings", k)
		}
	}
	db, err := settings.Open(config.SettingsDBPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	secret, keyName, hasKey, err := db.ActiveProviderKey("myproxy")
	_ = db.Close()
	if err != nil || !hasKey || keyName != "default" || secret != "sk-line-key" {
		t.Errorf("ActiveProviderKey(myproxy) = %q/%q/%v/%v", secret, keyName, hasKey, err)
	}
	if v, _ := dbValue(t, dir, "ARES_MODEL"); v != "m1" {
		t.Errorf("ARES_MODEL = %q", v)
	}
	if !strings.Contains(out.String(), "Model: My Proxy · m1") {
		t.Errorf("вывод line-режима:\n%s", out.String())
	}
}
