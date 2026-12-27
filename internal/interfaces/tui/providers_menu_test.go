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

// TestSettingsMenuHasProvidersItem: в /settings есть отдельный пункт «Провайдеры»
// (без новой слэш-команды), старые пункты на месте.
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
	if providersItem.Label != "Providers" {
		t.Errorf("providers label = %q", providersItem.Label)
	}
	if !strings.Contains(providersItem.Desc, "connected 0 of") {
		t.Errorf("providers desc = %q, want connected summary", providersItem.Desc)
	}
	for _, want := range []string{"login", "model", "thinking", "baseurl", "apikeys", "language", "projects", "workspaces", "timeout", "context", "reserve", "keep", "queue", "statuscontext", "logout"} {
		if _, ok := findSelectItem(d.items, want); !ok {
			t.Errorf("settings menu lost item %q", want)
		}
	}
	// Пункт model показывает эффективную модель выбранного агента (провайдер/модель).
	modelItem, _ := findSelectItem(d.items, "model")
	if !strings.Contains(modelItem.Desc, "/") {
		t.Errorf("model desc = %q, want provider/model", modelItem.Desc)
	}
}

// TestProvidersListStatusesAndNoSecrets: список провайдеров показывает подключённые
// сверху, статус с хвостом …last4 и БЕЗ полного секрета; env-ключ — только имя переменной.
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
	d := openSelectDialog(t, a)
	if d.Title() != "Providers" {
		t.Fatalf("title = %q", d.Title())
	}
	// Подключённые провайдеры — первыми (deepseek, openrouter), остальные после.
	firstConnected := -1
	firstUnconnected := -1
	for i, it := range d.items {
		if it.Value == "back" {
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
	deepseek, _ := findSelectItem(d.items, "prov:deepseek")
	if !strings.Contains(deepseek.Desc, "Connected") || !strings.Contains(deepseek.Desc, "…1111") {
		t.Errorf("deepseek desc = %q", deepseek.Desc)
	}
	openrouter, _ := findSelectItem(d.items, "prov:openrouter")
	if !strings.Contains(openrouter.Desc, "Connected") || !strings.Contains(openrouter.Desc, "…2222") {
		t.Errorf("openrouter desc = %q", openrouter.Desc)
	}
	openai, _ := findSelectItem(d.items, "prov:openai")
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
	a.handleKey(kKind(term.KeyEsc))
	if d := openSelectDialog(t, a); d.Title() != "Settings" {
		t.Errorf("after Esc title = %q, want Settings", d.Title())
	}

	// env-ключ: только имя переменной, не значение.
	a.handleKey(kKind(term.KeyEsc))
	envSecret := "sk-env-only-NEVER-SHOW"
	t.Setenv("OPENROUTER_API_KEY", envSecret)
	if _, err := a.rt.DisconnectProvider("openrouter"); err != nil {
		t.Fatal(err)
	}
	a.runCommand(Command{Name: "settings"})
	pickValue(t, a, "providers")
	d = openSelectDialog(t, a)
	openrouter, _ = findSelectItem(d.items, "prov:openrouter")
	if !strings.Contains(openrouter.Desc, "✓") || !strings.Contains(openrouter.Desc, "OPENROUTER_API_KEY") {
		t.Errorf("env status desc = %q, want env var name", openrouter.Desc)
	}
	if strings.Contains(openrouter.Desc, envSecret) {
		t.Errorf("dialog leaks env secret: %q", openrouter.Desc)
	}
	a.handleKey(kKind(term.KeyEsc))
}

// TestProvidersConnectKeyThroughUI: подключение ключа через /settings → Провайдеры →
// провайдер → «Подключить / сменить ключ»: ключ сохраняется в provider_keys под ID
// провайдера, статус становится подключён, полный секрет не попадает в диалог/статус.
func TestProvidersConnectKeyThroughUI(t *testing.T) {
	t.Setenv("DASHSCOPE_API_KEY", "")
	t.Setenv("OPENROUTER_API_KEY", "")
	a, _ := newMenuApp(t)
	const secret = "sk-ui-connected-9876"
	a.runCommand(Command{Name: "settings"})
	pickValue(t, a, "providers")
	pickValue(t, a, "prov:deepseek")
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
	// Полный секрет отсутствует во всех строках обоих диалогов.
	for _, it := range d.items {
		if strings.Contains(it.Label, secret) || strings.Contains(it.Desc, secret) {
			t.Errorf("dialog leaks full secret: %+v", it)
		}
	}

	// Второй ключ у другого провайдера: оба подключены одновременно.
	a.handleKey(kKind(term.KeyEsc)) // назад к списку провайдеров
	pickValue(t, a, "prov:openrouter")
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
	deepseekItem, _ := findSelectItem(d.items, "prov:deepseek")
	if !strings.Contains(deepseekItem.Desc, "✓") {
		t.Errorf("deepseek should still be connected: %q", deepseekItem.Desc)
	}
	openrouterItem, _ := findSelectItem(d.items, "prov:openrouter")
	if !strings.Contains(openrouterItem.Desc, "✓") {
		t.Errorf("openrouter should be connected: %q", openrouterItem.Desc)
	}
}

// TestProvidersLogoutRemovesOnlyOneProvider: «Отключить провайдер» с подтверждением
// удаляет ключи только выбранного провайдера; у второго ключи остаются.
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
	pickValue(t, a, "prov:deepseek")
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
	// Возврат в список: deepseek теперь без ✓, openrouter — с ✓.
	a.handleKey(kKind(term.KeyEsc))
	d = openSelectDialog(t, a)
	deepseekItem, _ := findSelectItem(d.items, "prov:deepseek")
	if strings.HasPrefix(deepseekItem.Desc, "✓") {
		t.Errorf("deepseek still connected: %q", deepseekItem.Desc)
	}
	openrouterItem, _ := findSelectItem(d.items, "prov:openrouter")
	if !strings.HasPrefix(openrouterItem.Desc, "✓") {
		t.Errorf("openrouter lost connection: %q", openrouterItem.Desc)
	}

	// Повторный logout без сохранённых ключей: статус «не подключён», без удаления.
	pickValue(t, a, "prov:deepseek")
	pickValue(t, a, "logout")
	if a.status != "Provider is not connected (no stored keys)" {
		t.Errorf("logout when not connected status = %q", a.status)
	}
}

// TestAgentModelPickerHiddenModels: скрытые модели (UI и models.json) не показываются
// по умолчанию; inherit всегда первый; toggle_hidden показывает скрытые с пометкой;
// hide_all/show_all в меню видимости работают; полный секрет нигде не появляется.
func TestAgentModelPickerHiddenModels(t *testing.T) {
	a, _ := newMenuApp(t)
	items, hidden := a.agentModelPickerItems("worker", false)
	if len(items) == 0 || items[0].Value != "inherit" {
		t.Fatalf("first item must be inherit: %+v", items)
	}
	if hidden != 0 {
		t.Errorf("initial hidden count = %d, want 0", hidden)
	}
	if _, ok := findSelectItem(items, "preset/deepseek/deepseek-chat"); !ok {
		t.Fatalf("deepseek-chat missing initially: %v", itemLabels(items))
	}

	if err := a.rt.SetProviderModelsHidden("deepseek", []string{"deepseek-chat"}, true); err != nil {
		t.Fatal(err)
	}
	items, hidden = a.agentModelPickerItems("worker", false)
	if hidden != 1 {
		t.Errorf("hidden count = %d, want 1", hidden)
	}
	if _, ok := findSelectItem(items, "preset/deepseek/deepseek-chat"); ok {
		t.Error("UI-hidden model must not be in default picker")
	}
	toggle, ok := findSelectItem(items, "toggle_hidden")
	if !ok || toggle.Label != "Show hidden models (1)" {
		t.Errorf("toggle item = %+v (ok=%v), want Show hidden models (1)", toggle, ok)
	}

	items, _ = a.agentModelPickerItems("worker", true)
	hiddenItem, ok := findSelectItem(items, "preset/deepseek/deepseek-chat")
	if !ok || !strings.Contains(hiddenItem.Desc, "(hidden)") {
		t.Errorf("showHidden must include hidden model with tag: %+v ok=%v", hiddenItem, ok)
	}
	toggle, ok = findSelectItem(items, "toggle_hidden")
	if !ok || toggle.Label != "Hide hidden models" {
		t.Errorf("toggle showHidden item = %+v ok=%v", toggle, ok)
	}

	// Через UI пикера: openAgentModelPicker → первый пункт inherit, toggle_hidden работает.
	a.openAgentModelPicker("deepseek")
	d := openSelectDialog(t, a)
	if d.items[0].Value != "inherit" {
		t.Fatalf("openAgentModelPicker first item = %+v, want inherit", d.items[0])
	}
	pickValue(t, a, "toggle_hidden")
	d = openSelectDialog(t, a)
	if _, ok := findSelectItem(d.items, "preset/deepseek/deepseek-chat"); !ok {
		t.Error("toggle_hidden must reopen picker with hidden models visible")
	}

	// Диалог видимости: hide_all скрывает все модели провайдера, show_all возвращает.
	a.openProviderModelsVisibility("deepseek", func() {})
	vis := openSelectDialog(t, a)
	if vis.Title() != "Models: DeepSeek" {
		t.Fatalf("visibility title = %q", vis.Title())
	}
	pickValue(t, a, "hide_all")
	items, hidden = a.agentModelPickerItems("worker", false)
	if items[0].Value != "inherit" {
		t.Errorf("after hide_all first item = %+v, want inherit", items[0])
	}
	for _, it := range items {
		if strings.HasPrefix(it.Value, "preset/deepseek/") {
			t.Errorf("after hide_all deepseek model still in picker: %q", it.Value)
		}
	}
	if hidden < 3 {
		t.Errorf("after hide_all hidden count = %d, want >= 3 (all deepseek models)", hidden)
	}
	pickValue(t, a, "show_all")
	items, hidden = a.agentModelPickerItems("worker", false)
	if hidden != 0 {
		t.Errorf("after show_all hidden = %d, want 0", hidden)
	}
	if _, ok := findSelectItem(items, "preset/deepseek/deepseek-chat"); !ok {
		t.Error("after show_all deepseek-chat must be visible again")
	}

	// models.json hidden: true тоже скрывает модель из пикера.
	writeTUImodelsJSON(t, a.rt.SettingsDir, `{"providers": {"deepseek": {
		"api": "openai", "baseUrl": "https://api.deepseek.com",
		"models": [{"id": "deepseek-chat"}, {"id": "secret-model", "hidden": true}]
	}}}`)
	items, hidden = a.agentModelPickerItems("worker", false)
	if _, ok := findSelectItem(items, "preset/deepseek/secret-model"); ok {
		t.Error("models.json hidden model must not be in default picker")
	}
	if hidden != 1 {
		t.Errorf("hidden count with models.json hidden = %d, want 1", hidden)
	}
	items, _ = a.agentModelPickerItems("worker", true)
	hiddenItem, ok = findSelectItem(items, "preset/deepseek/secret-model")
	if !ok || !strings.Contains(hiddenItem.Desc, "(hidden)") {
		t.Errorf("showHidden must include models.json hidden model with tag: %+v ok=%v", hiddenItem, ok)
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
	if err := a.rt.SetProviderModelsHidden("deepseek", []string{"deepseek-chat"}, true); err != nil {
		t.Fatal(err)
	}
	db, err := settings.Open(filepath.Join(a.rt.SettingsDir, "ares.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	raw, ok, err := db.Get("ui_hidden_models")
	if err != nil || !ok || !strings.Contains(raw, "deepseek/deepseek-chat") {
		t.Errorf("ui_hidden_models = %q ok=%v err=%v", raw, ok, err)
	}
}
