package tui

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ares/internal/config"
	"ares/internal/i18n"
	"ares/internal/providers"
	"ares/internal/settings"
	"ares/internal/term"
)

// TestConnectEditedBaseURLStoresCustomKey: Connect с изменённым base URL сохраняет
// ключ в корзине custom (не в пресете), RefreshProviderKeys его подхватывает.
func TestConnectEditedBaseURLStoresCustomKey(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	a, env := newMenuAppFresh(t)
	dir := env["ARES_HOME"]
	const secret = "sk-proxy-wizard-1234"
	srv, rec := newUIChatServer(t, func(r *http.Request) (int, string) {
		if r.Header.Get("Authorization") == "Bearer "+secret {
			return 0, ""
		}
		return http.StatusUnauthorized, `{"error":{"message":"bad key"}}`
	})
	in := uiStartConnect(t, a, "deepseek")
	typeKeys(in, secret)
	a.handleKey(kKind(term.KeyEnter))
	uiSubmitInput(t, a, srv.URL)
	openSelectDialog(t, a)
	pickValue(t, a, "m:deepseek-v4-pro")
	waitUIProbe(t, a, 5*time.Second)
	if title := openSelectDialog(t, a).Title(); title != "Providers" {
		t.Fatalf("после connect ожидалось подменю Providers, получено %q", title)
	}
	a.handleKey(kKind(term.KeyEsc))
	a.handleKey(kKind(term.KeyEsc))

	if secretDB, name, ok := activeKeyFor(t, dir, "custom"); !ok || name != "default" || secretDB != secret {
		t.Errorf("ActiveProviderKey(custom) = %q/%q/%v; want default candidate key", secretDB, name, ok)
	}
	if n := keysCountFor(t, dir, "deepseek"); n != 0 {
		t.Errorf("deepseek keys = %d, want 0 (key belongs to custom endpoint)", n)
	}
	if a.rt.Config.BaseURL != srv.URL || a.rt.Config.APIKey != secret {
		t.Errorf("rt.Config = base %q (key set=%v), want proxy base URL + custom key", a.rt.Config.BaseURL, a.rt.Config.APIKey != "")
	}
	if p := a.rt.Roles.PrimaryRole(); p == nil || p.APIKey != secret {
		t.Errorf("PrimaryRole = nil or wrong key, want custom key")
	}
	hits, sessions, _ := rec.snapshot()
	if hits != 1 || !strings.HasPrefix(sessions[0], "ses_") {
		t.Errorf("probe requests = hits %d sessions=%v", hits, sessions)
	}
}

// TestSettingsReadDoesNotCreateDB: чтение /settings и пикера ключей
// на свежем каталоге настроек не создаёт ares.db.
func TestSettingsReadDoesNotCreateDB(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	dbPath := config.SettingsDBPath(dir)
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Fatalf("precondition: ares.db already exists: %v", err)
	}
	a.runCommand(Command{Name: "settings"})
	if item := selectItemByValue(t, a, "providers"); !strings.Contains(item.Desc, "connected 0 of") {
		t.Errorf("providers desc = %q, want connected summary", item.Desc)
	}
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Errorf("reading /settings created ares.db: %v", err)
	}
	a.openAPIKeysPicker(func() { a.openSettingsMenu() })
	if item := selectItemByValue(t, a, "provider:deepseek"); item.Desc != "no keys" {
		t.Errorf("provider:deepseek desc = %q, want no keys", item.Desc)
	}
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Errorf("API keys picker created ares.db: %v", err)
	}
}

func activeKeyFor(t *testing.T, settingsDir, provider string) (secret, name string, ok bool) {
	t.Helper()
	db, err := settings.Open(config.SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatalf("settings.Open: %v", err)
	}
	defer func() { _ = db.Close() }()
	secret, name, ok, err = db.ActiveProviderKey(provider)
	if err != nil {
		t.Fatalf("ActiveProviderKey(%s): %v", provider, err)
	}
	return secret, name, ok
}

func keysCountFor(t *testing.T, settingsDir, provider string) int {
	t.Helper()
	db, err := settings.Open(config.SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatalf("settings.Open: %v", err)
	}
	defer func() { _ = db.Close() }()
	keys, err := db.ListProviderKeys(provider)
	if err != nil {
		t.Fatalf("ListProviderKeys(%s): %v", provider, err)
	}
	return len(keys)
}

// TestAPIKeysManager: /settings → API keys: пикер провайдеров, добавление
// (имя по умолчанию + маскированный секрет), активация, обновление секрета,
// переименование, удаление с подтверждением, RefreshProviderKeys.
func TestAPIKeysManager(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	// Изоляция от машины: стандартные env-ключи провайдеров не должны давать "no keys" = false.
	for _, p := range providers.Presets() {
		for _, name := range p.KeyEnvList() {
			t.Setenv(name, "")
		}
	}
	root, _, ws, env := setupTUIEnv(t, "en")
	env["ARES_BASE_URL"] = "https://api.deepseek.com"
	env["ARES_MODEL"] = "deepseek-v4-pro"
	for _, k := range menuEnvKeys {
		t.Setenv(k, env[k])
	}
	dir := env["ARES_HOME"]
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "pong"})

	a.runCommand(Command{Name: "settings"})
	// Отдельного пункта API keys в /settings нет — менеджер именованных ключей
	// открывается прямым вызовом openAPIKeysPicker (back возвращает в /settings).
	a.openAPIKeysPicker(func() { a.openSettingsMenu() })
	if d := openSelectDialog(t, a); d.Title() != "API keys" {
		t.Fatalf("providers picker title = %q", d.Title())
	}
	if it := selectItemByValue(t, a, "provider:deepseek"); it.Label != "DeepSeek" || it.Desc != "no keys" {
		t.Errorf("deepseek provider item = %+v", it)
	}
	// custom и провайдеры с пустым BaseURL не показываются.
	for _, it := range openSelectDialog(t, a).items {
		if it.Value == "provider:custom" {
			t.Errorf("custom попал в пикер ключей: %+v", it)
		}
	}
	// Esc из пикера возвращает в /settings.
	a.handleKey(kKind(term.KeyEsc))
	if d := openSelectDialog(t, a); d.Title() != "Settings" {
		t.Fatalf("Esc из пикера ключей: ожидались Settings, получено %q", d.Title())
	}

	// Провайдер → менеджер ключей.
	a.openAPIKeysPicker(func() { a.openSettingsMenu() })
	pickValue(t, a, "provider:deepseek")
	if d := openSelectDialog(t, a); d.Title() != "API keys: DeepSeek" {
		t.Fatalf("keys manager title = %q", d.Title())
	}
	selectItemByValue(t, a, "add")
	selectItemByValue(t, a, "rename")
	selectItemByValue(t, a, "delete")
	selectItemByValue(t, a, "back")

	// Добавление: имя "default" предзаполнено, секрет маскирован.
	pickValue(t, a, "add")
	if d := openInputDialog(t, a); d.Title() != "New API key" || d.Value() != "default" {
		t.Fatalf("add name dialog = %q value=%q", d.Title(), d.Value())
	}
	a.handleKey(kKind(term.KeyEnter))
	in := openInputDialog(t, a)
	if !in.masked || in.Title() != "API key: default" {
		t.Fatalf("secret dialog = %q masked=%v", in.Title(), in.masked)
	}
	typeKeys(in, "sk-main-1234")
	a.handleKey(kKind(term.KeyEnter))
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Key added: default" {
		t.Errorf("add status = %v %q", kind, text)
	}
	if d := openSelectDialog(t, a); d.Title() != "API keys: DeepSeek" {
		t.Fatalf("после add ожидался менеджер, получено %q", d.Title())
	}
	keyItem := selectItemByValue(t, a, "key:default")
	if keyItem.Label != "[active] default" || !strings.Contains(keyItem.Desc, "…1234") || strings.Contains(keyItem.Desc, "sk-main-1234") {
		t.Errorf("key item = %+v", keyItem)
	}
	if secret, name, ok := activeKeyFor(t, dir, "deepseek"); !ok || name != "default" || secret != "sk-main-1234" {
		t.Errorf("active key = %q/%q/%v", secret, name, ok)
	}
	if a.rt.Config.APIKey != "sk-main-1234" {
		t.Errorf("rt.Config.APIKey after add = %q", a.rt.Config.APIKey)
	}
	// Секрет не попал в settings-строки и в транскрипт/статус.
	db, err := settings.Open(config.SettingsDBPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	all, allErr := db.All()
	_ = db.Close()
	if allErr != nil {
		t.Fatal(allErr)
	}
	for k, v := range all {
		if strings.Contains(v, "sk-main-1234") {
			t.Errorf("secret leaked in settings row %s=%q", k, v)
		}
	}
	for _, k := range []string{"AI_API_KEY", "ARES_API_KEY"} {
		if _, ok := dbValue(t, dir, k); ok {
			t.Errorf("%s не должен писаться", k)
		}
	}
	for _, b := range a.blocks {
		if strings.Contains(b.text, "sk-main-1234") {
			t.Errorf("secret leaked in transcript block: %q", b.text)
		}
	}

	// Второй ключ: backup (не активный).
	pickValue(t, a, "add")
	replaceManageInput(t, a, "backup")
	in = openInputDialog(t, a)
	if !in.masked {
		t.Error("секрет второго ключа должен быть маскирован")
	}
	typeKeys(in, "sk-backup-5678")
	a.handleKey(kKind(term.KeyEnter))
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Key added: backup" {
		t.Errorf("add backup status = %v %q", kind, text)
	}
	if it := selectItemByValue(t, a, "key:backup"); it.Label != "backup" {
		t.Errorf("backup item = %+v", it)
	}
	if it := selectItemByValue(t, a, "key:default"); it.Label != "[active] default" {
		t.Errorf("default item after backup = %+v", it)
	}

	// Ошибки add: дубликат, пустое имя, пустой секрет.
	pickValue(t, a, "add")
	replaceManageInput(t, a, "default")
	typeKeys(openInputDialog(t, a), "sk-dup")
	a.handleKey(kKind(term.KeyEnter))
	if kind, text := lastBlockText(a); kind != blockError || strings.Contains(text, "sk-dup") {
		t.Errorf("duplicate add = %v %q", kind, text)
	}
	if keysCountFor(t, dir, "deepseek") != 2 {
		t.Errorf("duplicate add created a key")
	}
	pickValue(t, a, "add")
	in = openInputDialog(t, a)
	a.handleKey(kKind(term.KeyCtrlU))
	a.handleKey(kKind(term.KeyEnter))
	if kind, text := lastBlockText(a); kind != blockError || text != "Error: key name is empty" {
		t.Errorf("empty name = %v %q", kind, text)
	}
	pickValue(t, a, "add")
	replaceManageInput(t, a, "empty")
	a.handleKey(kKind(term.KeyEnter)) // пустой секрет
	if kind, text := lastBlockText(a); kind != blockError || text != "Error: API key secret is empty" {
		t.Errorf("empty secret = %v %q", kind, text)
	}
	if keysCountFor(t, dir, "deepseek") != 2 {
		t.Errorf("failed adds changed key count")
	}

	// Действия над ключом: активация backup (+ RefreshProviderKeys).
	pickValue(t, a, "key:backup")
	if d := openSelectDialog(t, a); d.Title() != "API key: backup" {
		t.Fatalf("key actions title = %q", d.Title())
	}
	pickValue(t, a, "activate")
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Active key: backup" {
		t.Errorf("activate status = %v %q", kind, text)
	}
	if secret, name, ok := activeKeyFor(t, dir, "deepseek"); !ok || name != "backup" || secret != "sk-backup-5678" {
		t.Errorf("active after activate = %q/%q/%v", secret, name, ok)
	}
	if a.rt.Config.APIKey != "sk-backup-5678" {
		t.Errorf("rt.Config.APIKey after activate = %q", a.rt.Config.APIKey)
	}
	if it := selectItemByValue(t, a, "key:backup"); it.Label != "[active] backup" {
		t.Errorf("backup active item = %+v", it)
	}
	if it := selectItemByValue(t, a, "key:default"); it.Label != "default" {
		t.Errorf("default should be inactive: %+v", it)
	}

	// Обновление секрета (маскированный ввод).
	pickValue(t, a, "key:backup")
	pickValue(t, a, "update")
	in = openInputDialog(t, a)
	if !in.masked || in.Title() != "Update key: backup" {
		t.Fatalf("update secret dialog = %q masked=%v", in.Title(), in.masked)
	}
	typeKeys(in, "sk-backup-9999")
	a.handleKey(kKind(term.KeyEnter))
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Key updated: backup" {
		t.Errorf("update status = %v %q", kind, text)
	}
	if secret, _, _ := activeKeyFor(t, dir, "deepseek"); secret != "sk-backup-9999" {
		t.Errorf("secret after update = %q", secret)
	}
	if a.rt.Config.APIKey != "sk-backup-9999" {
		t.Errorf("rt.Config.APIKey after update = %q", a.rt.Config.APIKey)
	}
	if it := selectItemByValue(t, a, "key:backup"); !strings.Contains(it.Desc, "…9999") {
		t.Errorf("hint after update = %q", it.Desc)
	}

	// Переименование из действий над ключом.
	pickValue(t, a, "key:backup")
	pickValue(t, a, "rename")
	in = openInputDialog(t, a)
	if in.Value() != "backup" {
		t.Errorf("rename prefilled = %q", in.Value())
	}
	replaceManageInput(t, a, "renamed")
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Key renamed: backup → renamed" {
		t.Errorf("rename status = %v %q", kind, text)
	}
	if secret, name, ok := activeKeyFor(t, dir, "deepseek"); !ok || name != "renamed" || secret != "sk-backup-9999" {
		t.Errorf("active after rename = %q/%q/%v", secret, name, ok)
	}
	if it := selectItemByValue(t, a, "key:renamed"); it.Label != "[active] renamed" {
		t.Errorf("renamed item = %+v", it)
	}

	// Переименование из кнопки менеджера (выбор ключа → ввод).
	pickValue(t, a, "rename")
	if d := openSelectDialog(t, a); d.Title() != "Choose key" {
		t.Fatalf("chooser title = %q", d.Title())
	}
	pickValue(t, a, "key:default")
	replaceManageInput(t, a, "primary")
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Key renamed: default → primary" {
		t.Errorf("manager rename status = %v %q", kind, text)
	}
	selectItemByValue(t, a, "key:primary")

	// Удаление из кнопки менеджера: No оставляет, Yes удаляет.
	pickValue(t, a, "delete")
	pickValue(t, a, "key:primary")
	cd, ok := a.dlg.(*confirmDialog)
	if !ok || cd.Title() != "Delete key" || cd.Selected() != "no" {
		t.Fatalf("delete confirm = %T", a.dlg)
	}
	a.handleKey(kKind(term.KeyEnter))
	if keysCountFor(t, dir, "deepseek") != 2 {
		t.Errorf("No удалил ключ")
	}
	if d := openSelectDialog(t, a); d.Title() != "API keys: DeepSeek" {
		t.Fatalf("после No ожидался менеджер, получено %q", d.Title())
	}
	pickValue(t, a, "delete")
	pickValue(t, a, "key:primary")
	a.handleKey(kKind(term.KeyRight))
	a.handleKey(kKind(term.KeyEnter))
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Key deleted: primary" {
		t.Errorf("delete status = %v %q", kind, text)
	}
	if keysCountFor(t, dir, "deepseek") != 1 {
		t.Errorf("key count after delete = %d", keysCountFor(t, dir, "deepseek"))
	}

	// Удаление активного ключа из действий: ключей не остаётся, APIKey пуст.
	pickValue(t, a, "key:renamed")
	pickValue(t, a, "delete")
	a.handleKey(kKind(term.KeyRight))
	a.handleKey(kKind(term.KeyEnter))
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Key deleted: renamed" {
		t.Errorf("delete active status = %v %q", kind, text)
	}
	if _, _, ok := activeKeyFor(t, dir, "deepseek"); ok {
		t.Errorf("ключи не удалены")
	}
	if a.rt.Config.APIKey != "" {
		t.Errorf("rt.Config.APIKey after delete = %q", a.rt.Config.APIKey)
	}

	// Esc из add-имени и add-секрета возвращает в менеджер.
	pickValue(t, a, "add")
	a.handleKey(kKind(term.KeyEsc))
	if d := openSelectDialog(t, a); d.Title() != "API keys: DeepSeek" {
		t.Fatalf("Esc в add name: ожидался менеджер, получено %q", d.Title())
	}
	pickValue(t, a, "add")
	a.handleKey(kKind(term.KeyEnter)) // имя default
	a.handleKey(kKind(term.KeyEsc))
	if d := openSelectDialog(t, a); d.Title() != "API keys: DeepSeek" {
		t.Fatalf("Esc в секрете: ожидался менеджер, получено %q", d.Title())
	}

	// Back/Esc: менеджер → пикер → /settings; описание провайдера в пикере обновлено.
	pickValue(t, a, "back")
	if d := openSelectDialog(t, a); d.Title() != "API keys" {
		t.Fatalf("Back из менеджера: ожидался пикер, получено %q", d.Title())
	}
	if item := selectItemByValue(t, a, "provider:deepseek"); item.Desc != "no keys" {
		t.Errorf("picker deepseek desc = %q, want no keys", item.Desc)
	}
	pickValue(t, a, "back")
	if d := openSelectDialog(t, a); d.Title() != "Settings" {
		t.Fatalf("Back из пикера: ожидались Settings, получено %q", d.Title())
	}
}

// TestAPIKeysManagerRussian: русская локализация менеджера ключей.
func TestAPIKeysManagerRussian(t *testing.T) {
	t.Setenv("ARES_LANG", "ru")
	root, _, ws, env := setupTUIEnv(t, "ru")
	for _, k := range menuEnvKeys {
		t.Setenv(k, env[k])
	}
	dir := env["ARES_HOME"]
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "pong"})
	a.lang = "ru"
	a.tr = func(key string, args ...any) string { return i18n.T("ru", key, args...) }

	a.runCommand(Command{Name: "settings"})
	a.openAPIKeysPicker(func() { a.openSettingsMenu() })
	if d := openSelectDialog(t, a); d.Title() != "API-ключи" {
		t.Fatalf("RU picker title = %q", d.Title())
	}
	if it := selectItemByValue(t, a, "provider:deepseek"); it.Desc != "нет ключей" {
		t.Errorf("RU provider desc = %q, want нет ключей", it.Desc)
	}
	pickValue(t, a, "provider:deepseek")
	if d := openSelectDialog(t, a); d.Title() != "API-ключи: DeepSeek" {
		t.Fatalf("RU manager title = %q", d.Title())
	}
	pickValue(t, a, "add")
	if d := openInputDialog(t, a); d.Title() != "Новый API-ключ" {
		t.Fatalf("RU add title = %q", d.Title())
	}
	a.handleKey(kKind(term.KeyEnter))
	in := openInputDialog(t, a)
	if !in.masked || in.Title() != "API-ключ: default" {
		t.Fatalf("RU secret dialog = %q masked=%v", in.Title(), in.masked)
	}
	typeKeys(in, "sk-ru-1")
	a.handleKey(kKind(term.KeyEnter))
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Ключ добавлен: default" {
		t.Errorf("RU add status = %v %q", kind, text)
	}
	if it := selectItemByValue(t, a, "key:default"); it.Label != "[активный] default" {
		t.Errorf("RU active item = %+v", it)
	}
	if secret, _, ok := activeKeyFor(t, dir, "deepseek"); !ok || secret != "sk-ru-1" {
		t.Errorf("RU active key = %q, %v", secret, ok)
	}
}

// TestConnectKeyRollbackOnPersistFailure: при ошибке сохранения/перезагрузки после
// успешной пробы ключ best-effort откатывается (не остаётся сохранённым).
func TestConnectKeyRollbackOnPersistFailure(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	a, env := newMenuAppFresh(t)
	dir := env["ARES_HOME"]
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	const secret = "sk-rollback-tui-1234"
	srv, _ := newUIChatServer(t, func(r *http.Request) (int, string) {
		if r.Header.Get("Authorization") == "Bearer "+secret {
			return 0, ""
		}
		return http.StatusUnauthorized, `{"error":{"message":"bad key"}}`
	})
	writeTUImodelsJSON(t, dir, `{"providers": {"deepseek": {"baseUrl": `+jsonQuoteTUI(srv.URL)+`}}}`)
	if err := os.WriteFile(filepath.Join(dir, "roles.json"), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	in := uiStartConnect(t, a, "deepseek")
	typeKeys(in, secret)
	a.handleKey(kKind(term.KeyEnter))
	uiAcceptInput(t, a) // base URL = srv.URL (из models.json)
	pickValue(t, a, "m:deepseek-v4-pro")
	waitUIProbe(t, a, 5*time.Second)
	if keysCountFor(t, dir, "deepseek") != 0 {
		t.Errorf("key must be rolled back after persist/reload failure")
	}
	if a.rt.Config.APIKey != "" {
		t.Errorf("rt.Config.APIKey changed after failed save")
	}
	if kind, _ := lastBlockText(a); kind != blockError {
		t.Errorf("expected error block after failed connect save, got %v", kind)
	}
	// После ошибки снова открыт ввод ключа; Esc выходит по цепочке без сохранения.
	if in2 := openInputDialog(t, a); !in2.masked {
		t.Errorf("after failed save expected key input")
	}
	a.handleKey(kKind(term.KeyEsc))
	a.handleKey(kKind(term.KeyEsc))
	a.handleKey(kKind(term.KeyEsc))
	a.handleKey(kKind(term.KeyEsc))
	if a.dlg != nil {
		t.Fatalf("Esc не закрыл: %T", a.dlg)
	}
}
