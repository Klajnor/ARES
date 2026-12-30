package tui

import (
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/settings"
	"ares/internal/term"
)

func findSelectItem(items []selectItem, value string) (selectItem, bool) {
	for _, it := range items {
		if it.Value == value {
			return it, true
		}
	}
	return selectItem{}, false
}

// TestSettingsMenuHasProvidersItem: /settings содержит ровно 14 пунктов —
// providers (первым), agents (вторым), default model (третьим), fallback (четвёртым)
// и 10 системных; старые пункты удалены.
func TestSettingsMenuHasProvidersItem(t *testing.T) {
	a, _ := newMenuApp(t)
	a.runCommand(Command{Name: "settings"})
	d := openSelectDialog(t, a)
	if d.Title() != "Settings" {
		t.Fatalf("title = %q", d.Title())
	}
	providersItem, ok := findSelectItem(d.items, "providers")
	if !ok {
		t.Fatalf("settings menu missing providers item: %v", matchedValues(d))
	}
	if d.items[0].Value != "providers" {
		t.Errorf("first settings item = %q, want providers", d.items[0].Value)
	}
	if providersItem.Label != "Providers" {
		t.Errorf("providers label = %q", providersItem.Label)
	}
	if !strings.Contains(providersItem.Desc, "connected 0 of") {
		t.Errorf("providers desc = %q, want connected summary", providersItem.Desc)
	}
	if len(d.items) != 15 {
		t.Errorf("settings items = %d, want 15", len(d.items))
	}
	want := []string{"providers", "agents", "defaultmodel", "fallback", "language", "projects", "workspaces", "timeout", "context", "reserve", "keep", "queue", "statuscontext", "permissions", "knowledgesync"}
	for i, w := range want {
		if i >= len(d.items) || d.items[i].Value != w {
			t.Errorf("settings item[%d] = %+v, want value %q", i, d.items[i], w)
		}
	}
	for _, removed := range []string{"login", "model", "thinking", "baseurl", "apikeys", "logout"} {
		if _, ok := findSelectItem(d.items, removed); ok {
			t.Errorf("settings menu still has removed item %q", removed)
		}
	}
	// Пункт agents показывает число агентов и дефолтного primary.
	agentsItem, ok := findSelectItem(d.items, "agents")
	if !ok || agentsItem.Label != "Agents" || !strings.Contains(agentsItem.Desc, "8 agents") || !strings.Contains(agentsItem.Desc, "orchestrator_smart") {
		t.Errorf("agents item = %+v (ok=%v)", agentsItem, ok)
	}
	// Пункт «Default model» показывает текущую глобальную модель (провайдер/модель).
	dmItem, ok := findSelectItem(d.items, "defaultmodel")
	if !ok || dmItem.Label != "Default model" || dmItem.Desc != "openai/test-model" {
		t.Errorf("default model item = %+v (ok=%v)", dmItem, ok)
	}
}

// TestProvidersListStatusesAndNoSecrets: Connect-пикер показывает подключённые сверху,
// статус с хвостом …last4 и БЕЗ полного секрета; List — только подключённые;
// env-ключ — только имя переменной.
func TestProvidersListStatusesAndNoSecrets(t *testing.T) {
	t.Setenv("DASHSCOPE_API_KEY", "")
	t.Setenv("OPENROUTER_API_KEY", "")
	a, _ := newMenuApp(t)
	const secretA = "sk-deep-secret-AAAA-1111"
	const secretB = "sk-open-secret-BBBB-2222"
	if _, err := a.rt.SaveProviderKey("deepseek", "", secretA); err != nil {
		t.Fatal(err)
	}
	if _, err := a.rt.SaveProviderKey("openrouter", "", secretB); err != nil {
		t.Fatal(err)
	}
	a.runCommand(Command{Name: "settings"})
	pickValue(t, a, "providers")
	pickValue(t, a, "connect")
	d := openSelectDialog(t, a)
	if d.Title() != "Connect" {
		t.Fatalf("title = %q", d.Title())
	}
	// Подключённые провайдеры — первыми (deepseek, openrouter), остальные после.
	firstConnected := -1
	firstUnconnected := -1
	for i, it := range d.items {
		if !strings.HasPrefix(it.Value, "cp:") {
			continue
		}
		if strings.HasPrefix(it.Desc, "✓") {
			if firstConnected < 0 {
				firstConnected = i
			}
			if firstUnconnected >= 0 && i < firstUnconnected {
				t.Errorf("connected provider %q after unconnected %q", it.Label, d.items[firstUnconnected].Label)
			}
		} else {
			if firstUnconnected < 0 {
				firstUnconnected = i
			}
		}
	}
	if firstConnected != 0 || firstUnconnected < 0 || firstUnconnected <= firstConnected {
		t.Errorf("sorting: firstConnected=%d firstUnconnected=%d", firstConnected, firstUnconnected)
	}
	deepseek, _ := findSelectItem(d.items, "cp:deepseek")
	if !strings.Contains(deepseek.Desc, "Connected") || !strings.Contains(deepseek.Desc, "…1111") {
		t.Errorf("deepseek desc = %q", deepseek.Desc)
	}
	openrouter, _ := findSelectItem(d.items, "cp:openrouter")
	if !strings.Contains(openrouter.Desc, "Connected") || !strings.Contains(openrouter.Desc, "…2222") {
		t.Errorf("openrouter desc = %q", openrouter.Desc)
	}
	openai, _ := findSelectItem(d.items, "cp:openai")
	if openai.Desc != "— Not connected" {
		t.Errorf("openai desc = %q, want not connected", openai.Desc)
	}
	// Полные секреты не должны появляться ни в одной строке диалога.
	for _, it := range d.items {
		for _, secret := range []string{secretA, secretB} {
			if strings.Contains(it.Label, secret) || strings.Contains(it.Desc, secret) {
				t.Errorf("dialog leaks secret: %+v", it)
			}
		}
	}
	// Esc: Connect → Providers submenu → Settings.
	a.handleKey(kKind(term.KeyEsc))
	if pd := openSelectDialog(t, a); pd.Title() != "Providers" {
		t.Fatalf("Esc из Connect: title = %q, want Providers", pd.Title())
	}
	// List показывает только подключённых (без неподключённого openai).
	pickValue(t, a, "list")
	ld := openSelectDialog(t, a)
	if ld.Title() != "List" {
		t.Fatalf("list title = %q", ld.Title())
	}
	if _, ok := findSelectItem(ld.items, "lp:deepseek"); !ok {
		t.Errorf("List missing lp:deepseek: %v", matchedValues(ld))
	}
	if _, ok := findSelectItem(ld.items, "lp:openrouter"); !ok {
		t.Errorf("List missing lp:openrouter: %v", matchedValues(ld))
	}
	if _, ok := findSelectItem(ld.items, "lp:openai"); ok {
		t.Errorf("List shows unconnected openai: %v", matchedValues(ld))
	}
	for _, it := range ld.items {
		for _, secret := range []string{secretA, secretB} {
			if strings.Contains(it.Label, secret) || strings.Contains(it.Desc, secret) {
				t.Errorf("List leaks secret: %+v", it)
			}
		}
	}
	a.handleKey(kKind(term.KeyEsc))
	if pd := openSelectDialog(t, a); pd.Title() != "Providers" {
		t.Errorf("after Esc title = %q, want Providers", pd.Title())
	}
	a.handleKey(kKind(term.KeyEsc))
	if d := openSelectDialog(t, a); d.Title() != "Settings" {
		t.Errorf("after Esc title = %q, want Settings", d.Title())
	}
	a.handleKey(kKind(term.KeyEsc))

	// env-ключ: только имя переменной, не значение.
	envSecret := "sk-env-only-NEVER-SHOW"
	t.Setenv("OPENROUTER_API_KEY", envSecret)
	if _, err := a.rt.DisconnectProvider("openrouter"); err != nil {
		t.Fatal(err)
	}
	a.runCommand(Command{Name: "settings"})
	pickValue(t, a, "providers")
	pickValue(t, a, "list")
	d = openSelectDialog(t, a)
	openrouter, _ = findSelectItem(d.items, "lp:openrouter")
	if !strings.Contains(openrouter.Desc, "✓") || !strings.Contains(openrouter.Desc, "OPENROUTER_API_KEY") {
		t.Errorf("env status desc = %q, want env var name", openrouter.Desc)
	}
	if strings.Contains(openrouter.Desc, envSecret) {
		t.Errorf("dialog leaks env secret: %q", openrouter.Desc)
	}
	a.handleKey(kKind(term.KeyEsc))
}

// TestProvidersConnectKeyThroughUI: действие «Connect / change key» в меню действий
// провайдера сохраняет ключ в provider_keys под ID провайдера, статус становится
// подключён, полный секрет не попадает в диалог/статус.
func TestProvidersConnectKeyThroughUI(t *testing.T) {
	t.Setenv("DASHSCOPE_API_KEY", "")
	t.Setenv("OPENROUTER_API_KEY", "")
	a, _ := newMenuApp(t)
	const secret = "sk-ui-connected-9876"
	a.openProviderActions("deepseek", func() { a.openProvidersList(func() {}) })
	if d := openSelectDialog(t, a); d.Title() != "Provider: DeepSeek" {
		t.Fatalf("actions title = %q", d.Title())
	}
	pickValue(t, a, "key")
	in := openInputDialog(t, a)
	if !in.masked {
		t.Error("key input must be masked")
	}
	typeKeys(in, secret)
	a.handleKey(kKind(term.KeyEnter))
	// После сохранения снова открыто меню действий с обновлённым статусом.
	d := openSelectDialog(t, a)
	if d.Title() != "Provider: DeepSeek" {
		t.Fatalf("after save title = %q", d.Title())
	}
	keyItem, _ := findSelectItem(d.items, "key")
	if !strings.Contains(keyItem.Desc, "…9876") {
		t.Errorf("key item desc = %q, want hint …9876", keyItem.Desc)
	}
	if strings.Contains(keyItem.Desc, secret) {
		t.Errorf("actions dialog leaks full secret: %q", keyItem.Desc)
	}
	if strings.Contains(a.status, secret) || !strings.Contains(a.status, "…9876") {
		t.Errorf("status = %q, want hint only", a.status)
	}
	keys, err := a.rt.ProviderKeySummaries("deepseek")
	if err != nil || len(keys) != 1 || keys[0].Provider != "deepseek" || keys[0].Hint != "…9876" {
		t.Fatalf("provider_keys(deepseek) = %+v, %v", keys, err)
	}
	// Полный секрет отсутствует во всех строках диалога.
	for _, it := range d.items {
		if strings.Contains(it.Label, secret) || strings.Contains(it.Desc, secret) {
			t.Errorf("dialog leaks full secret: %+v", it)
		}
	}
	// Esc → подменю Providers (back из openProviderActions).
	a.handleKey(kKind(term.KeyEsc))
	if pd := openSelectDialog(t, a); pd.Title() != "Providers" {
		t.Fatalf("after Esc title = %q, want Providers", pd.Title())
	}

	// Второй ключ у другого провайдера: оба подключены одновременно и видны в List.
	a.openProviderActions("openrouter", func() { a.openProvidersList(func() {}) })
	pickValue(t, a, "key")
	in = openInputDialog(t, a)
	typeKeys(in, "sk-open-ui-5555")
	a.handleKey(kKind(term.KeyEnter))
	openSelectDialog(t, a)
	keysB, err := a.rt.ProviderKeySummaries("openrouter")
	if err != nil || len(keysB) != 1 || keysB[0].Provider != "openrouter" {
		t.Fatalf("provider_keys(openrouter) = %+v, %v", keysB, err)
	}
	a.handleKey(kKind(term.KeyEsc))
	d = openSelectDialog(t, a)
	if d.Title() != "Providers" {
		t.Fatalf("after Esc title = %q, want Providers", d.Title())
	}
	pickValue(t, a, "list")
	ld := openSelectDialog(t, a)
	if ld.Title() != "List" {
		t.Fatalf("list title = %q", ld.Title())
	}
	deepseekItem, _ := findSelectItem(ld.items, "lp:deepseek")
	if !strings.HasPrefix(deepseekItem.Desc, "✓") {
		t.Errorf("deepseek should be connected: %q", deepseekItem.Desc)
	}
	openrouterItem, _ := findSelectItem(ld.items, "lp:openrouter")
	if !strings.HasPrefix(openrouterItem.Desc, "✓") {
		t.Errorf("openrouter should be connected: %q", openrouterItem.Desc)
	}
}

// TestProvidersLogoutRemovesOnlyOneProvider: «Disconnect provider» с подтверждением
// удаляет ключи только выбранного провайдера; у второго ключи остаются и он виден в List.
func TestProvidersLogoutRemovesOnlyOneProvider(t *testing.T) {
	t.Setenv("DASHSCOPE_API_KEY", "")
	t.Setenv("OPENROUTER_API_KEY", "")
	a, _ := newMenuApp(t)
	if _, err := a.rt.SaveProviderKey("deepseek", "", "sk-deep-logout-1111"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.rt.SaveProviderKey("openrouter", "", "sk-open-keep-2222"); err != nil {
		t.Fatal(err)
	}
	a.runCommand(Command{Name: "settings"})
	pickValue(t, a, "providers")
	pickValue(t, a, "list")
	pickValue(t, a, "lp:deepseek")
	pickValue(t, a, "logout")
	// Подтверждение: 'y' = да.
	if _, ok := a.dlg.(*confirmDialog); !ok {
		t.Fatalf("expected confirm dialog, got %T", a.dlg)
	}
	a.handleKey(kRune('y'))
	d := openSelectDialog(t, a)
	if d.Title() != "Provider: DeepSeek" {
		t.Fatalf("after logout title = %q", d.Title())
	}
	if keys, _ := a.rt.ProviderKeySummaries("deepseek"); len(keys) != 0 {
		t.Errorf("deepseek keys after logout = %+v, want empty", keys)
	}
	if keys, _ := a.rt.ProviderKeySummaries("openrouter"); len(keys) != 1 {
		t.Errorf("openrouter keys after deepseek logout = %+v, want kept", keys)
	}
	keyItem, _ := findSelectItem(d.items, "key")
	if !strings.Contains(keyItem.Desc, "Not connected") {
		t.Errorf("deepseek status after logout = %q, want not connected", keyItem.Desc)
	}
	// Возврат в List: deepseek отключён и исчез из списка, openrouter остался.
	a.handleKey(kKind(term.KeyEsc))
	d = openSelectDialog(t, a)
	if d.Title() != "List" {
		t.Fatalf("after Esc title = %q, want List", d.Title())
	}
	if _, ok := findSelectItem(d.items, "lp:deepseek"); ok {
		t.Errorf("disconnected deepseek still in List: %v", matchedValues(d))
	}
	openrouterItem, ok := findSelectItem(d.items, "lp:openrouter")
	if !ok || !strings.HasPrefix(openrouterItem.Desc, "✓") {
		t.Errorf("openrouter lost connection in List: %+v (ok=%v)", openrouterItem, ok)
	}

	// Повторный logout без сохранённых ключей: статус «не подключён», без удаления.
	a.openProviderActions("deepseek", func() {})
	pickValue(t, a, "logout")
	if a.status != "Provider is not connected (no stored keys)" {
		t.Errorf("logout when not connected status = %q", a.status)
	}
}

// TestAgentModelPickerConnectedAndVisible: пикер модели агента показывает «Default
// (inherit)» + только модели подключённых видимых провайдеров и только видимые модели
// (те же фильтры, что Default model//model: ARES_SCOPED_MODELS, ui_hidden_models,
// hidden в models.json); без toggle_hidden и пометки (hidden); текущая эффективная
// модель агента помечается «current»; секрет провайдера нигде не появляется.
func TestAgentModelPickerConnectedAndVisible(t *testing.T) {
	t.Setenv("ARES_AGENTS_FILE", "")
	a, env := newMenuApp(t)

	// Ни один провайдер не подключён: только «Default (inherit)».
	items := a.agentModelPickerItems("worker")
	if len(items) != 1 || items[0].Value != "inherit" {
		t.Fatalf("items without connected providers = %+v, want only inherit", items)
	}

	// Подключены deepseek и groq: только их модели, без неподключённых провайдеров.
	for id, key := range map[string]string{"deepseek": "sk-vis-deep-1111", "groq": "sk-vis-groq-2222"} {
		if _, err := a.rt.SaveProviderKey(id, "", key); err != nil {
			t.Fatal(err)
		}
	}
	items = a.agentModelPickerItems("worker")
	if items[0].Value != "inherit" {
		t.Fatalf("first item = %+v, want inherit", items[0])
	}
	for _, want := range []string{"preset/deepseek/deepseek-flash", "preset/deepseek/deepseek-v4-pro", "preset/groq/llama-3.3-70b-versatile"} {
		if _, ok := findSelectItem(items, want); !ok {
			t.Errorf("connected model %q missing: %v", want, itemLabels(items))
		}
	}
	if _, ok := findSelectItem(items, "preset/openai/gpt-4o-mini"); ok {
		t.Error("unconnected openai model must not appear")
	}
	if _, ok := findSelectItem(items, "toggle_hidden"); ok {
		t.Error("toggle_hidden must not exist")
	}
	for _, it := range items {
		if strings.HasPrefix(it.Value, "preset/") && strings.Contains(it.Desc, "hidden") {
			t.Errorf("picker item has hidden tag: %+v", it)
		}
	}

	// Текущая эффективная модель агента (явная в agents.json) помечается «current».
	writeTUIAgents(t, env["ARES_HOME"], `{"agents":{"worker":{"model":"deepseek/deepseek-v4-pro"}}}`)
	if err := a.rt.PersistSettings(nil, nil); err != nil {
		t.Fatalf("PersistSettings: %v", err)
	}
	items = a.agentModelPickerItems("worker")
	cur, ok := findSelectItem(items, "preset/deepseek/deepseek-v4-pro")
	if !ok || !strings.Contains(cur.Desc, "current") {
		t.Errorf("current model item = %+v ok=%v, want current marker", cur, ok)
	}
	if flash, _ := findSelectItem(items, "preset/deepseek/deepseek-flash"); strings.Contains(flash.Desc, "current") {
		t.Errorf("non-current model marked current: %+v", flash)
	}

	// Скрытая в UI модель исчезает из пикера; toggle_hidden не появляется.
	if err := a.rt.SetProviderModelsHidden("deepseek", []string{"deepseek-v4-pro"}, true); err != nil {
		t.Fatal(err)
	}
	items = a.agentModelPickerItems("worker")
	if _, ok := findSelectItem(items, "preset/deepseek/deepseek-v4-pro"); ok {
		t.Error("UI-hidden model must not be in picker")
	}
	if _, ok := findSelectItem(items, "preset/deepseek/deepseek-flash"); !ok {
		t.Error("visible deepseek-flash missing after hiding v4-pro")
	}
	if _, ok := findSelectItem(items, "toggle_hidden"); ok {
		t.Error("toggle_hidden must not exist")
	}
	// show_all возвращает модель в пикер.
	a.openProviderModelsVisibility("deepseek", func() {})
	if vis := openSelectDialog(t, a); vis.Title() != "Models: DeepSeek" {
		t.Fatalf("visibility title = %q", vis.Title())
	}
	pickValue(t, a, "show_all")
	items = a.agentModelPickerItems("worker")
	if _, ok := findSelectItem(items, "preset/deepseek/deepseek-v4-pro"); !ok {
		t.Error("show_all must return deepseek-v4-pro to picker")
	}

	// hidden: true в models.json тоже скрывает модель из пикера.
	writeTUImodelsJSON(t, a.rt.SettingsDir, `{"providers": {"deepseek": {
		"api": "openai", "baseUrl": "https://api.deepseek.com",
		"models": [{"id": "deepseek-v4-pro"}, {"id": "secret-model", "hidden": true}]
	}}}`)
	items = a.agentModelPickerItems("worker")
	if _, ok := findSelectItem(items, "preset/deepseek/secret-model"); ok {
		t.Error("models.json hidden model must not be in picker")
	}
	if _, ok := findSelectItem(items, "preset/deepseek/deepseek-v4-pro"); !ok {
		t.Errorf("visible models.json model missing: %v", itemLabels(items))
	}

	// Через UI пикера: openAgentModelPicker — первый пункт inherit, toggle_hidden нет.
	a.openAgentModelPicker("worker")
	d := openSelectDialog(t, a)
	if d.items[0].Value != "inherit" {
		t.Fatalf("openAgentModelPicker first item = %+v, want inherit", d.items[0])
	}
	if _, ok := findSelectItem(d.items, "toggle_hidden"); ok {
		t.Error("picker dialog has toggle_hidden")
	}
	if _, ok := findSelectItem(d.items, "preset/deepseek/secret-model"); ok {
		t.Error("picker dialog shows models.json hidden model")
	}

	// Секрет, сохранённый у провайдера, не появляется ни в одном из диалогов/статусов.
	const secret = "sk-hidden-test-SECRET-4455"
	if _, err := a.rt.SaveProviderKey("deepseek", "", secret); err != nil {
		t.Fatal(err)
	}
	a.openProviderActions("deepseek", nil)
	for _, it := range openSelectDialog(t, a).items {
		if strings.Contains(it.Label, secret) || strings.Contains(it.Desc, secret) {
			t.Errorf("provider actions leak secret: %+v", it)
		}
	}
	if strings.Contains(a.status, secret) {
		t.Errorf("status leaks secret: %q", a.status)
	}
}

// TestProviderDBFileDoesNotStoreHiddenModelsInEnv — защита от регрессии:
// ui_hidden_models хранится в settings (ares.db), а не в env.
func TestProviderDBFileDoesNotStoreHiddenModelsInEnv(t *testing.T) {
	a, _ := newMenuApp(t)
	if err := a.rt.SetProviderModelsHidden("deepseek", []string{"deepseek-v4-pro"}, true); err != nil {
		t.Fatal(err)
	}
	db, err := settings.Open(filepath.Join(a.rt.SettingsDir, "ares.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	raw, ok, err := db.Get("ui_hidden_models")
	if err != nil || !ok || !strings.Contains(raw, "deepseek/deepseek-v4-pro") {
		t.Errorf("ui_hidden_models = %q ok=%v err=%v", raw, ok, err)
	}
}
