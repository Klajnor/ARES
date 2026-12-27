package tui

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"ares/internal/agent"
	"ares/internal/config"
	"ares/internal/i18n"
	"ares/internal/llm"
	"ares/internal/providers"
	"ares/internal/settings"
	"ares/internal/storage"
	"ares/internal/term"
)

// menuEnvKeys — переменные окружения, которые PersistSettings меняет через
// os.Setenv/os.Unsetenv; в тестах они изолированы через t.Setenv.
var menuEnvKeys = []string{
	"AI_API_KEY", "ARES_API_KEY", "ARES_PROVIDER", "ARES_MODEL", "ARES_BASE_URL",
	"ARES_REASONING_EFFORT", "ARES_LANG", "ARES_LLM_TIMEOUT", "ARES_CONTEXT_WINDOW",
	"ARES_COMPACT_RESERVE", "ARES_COMPACT_KEEP_TOKENS", "ARES_QUEUE_MODE",
	"ARES_STATUS_CONTEXT",
	"ARES_DATA_DIR", "ARES_HOME", "ARES_WORKSPACE", "ARES_MAX_STEPS", "ARES_MAX_TOKENS",
	"ARES_SCOPED_MODELS",
}

// newMenuApp создаёт тестовое приложение с изолированным окружением процесса.
func newMenuApp(t *testing.T) (*fsApp, map[string]string) {
	t.Helper()
	t.Setenv("ARES_LANG", "en")
	// Изоляция от машины: стандартные env-ключи провайдеров (KeyEnv/KeyEnvs) не должны влиять на тесты.
	for _, p := range providers.Presets() {
		for _, name := range p.KeyEnvList() {
			t.Setenv(name, "")
		}
	}
	root, _, ws, env := setupTUIEnv(t, "en")
	for _, k := range menuEnvKeys {
		t.Setenv(k, env[k])
	}
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "pong"})
	return a, env
}

func openSelectDialog(t *testing.T, a *fsApp) *selectDialog {
	t.Helper()
	d, ok := a.dlg.(*selectDialog)
	if !ok || d == nil {
		t.Fatalf("ожидался select-диалог, получено %T", a.dlg)
	}
	return d
}

func openInputDialog(t *testing.T, a *fsApp) *inputDialog {
	t.Helper()
	d, ok := a.dlg.(*inputDialog)
	if !ok || d == nil {
		t.Fatalf("ожидался input-диалог, получено %T", a.dlg)
	}
	return d
}

// pickValue выбирает в открытом select-диалоге элемент с заданным Value и
// подтверждает Enter (без фильтра — порядок списка детерминирован).
func pickValue(t *testing.T, a *fsApp, value string) {
	t.Helper()
	d := openSelectDialog(t, a)
	idx := -1
	for i, mi := range d.matched {
		if d.items[mi].Value == value {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Fatalf("в диалоге %q нет значения %q (есть %v)", d.Title(), value, matchedValues(d))
	}
	for i := 0; i < idx; i++ {
		d.HandleKey(kKind(term.KeyDown))
	}
	a.handleKey(kKind(term.KeyEnter))
}

func dbValue(t *testing.T, settingsDir, key string) (string, bool) {
	t.Helper()
	db, err := settings.Open(config.SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatalf("settings.Open: %v", err)
	}
	defer func() { _ = db.Close() }()
	v, ok, err := db.Get(key)
	if err != nil {
		t.Fatalf("db.Get(%s): %v", key, err)
	}
	return v, ok
}

func lastBlockText(a *fsApp) (blockKind, string) {
	if len(a.blocks) == 0 {
		return blockKind(-1), ""
	}
	b := a.blocks[len(a.blocks)-1]
	return b.kind, b.text
}

// TestModelPickerPreset: выбор модели пресета в пикере сохраняет провайдера,
// base URL и модель, обновляет rt.Config/роли/шапку.
func TestModelPickerPreset(t *testing.T) {
	a, env := newMenuApp(t)
	a.runCommand(Command{Name: "model"})
	openSelectDialog(t, a)
	pickValue(t, a, "preset/deepseek/deepseek-chat")
	if a.dlg != nil {
		t.Fatalf("диалог не закрыт: %T", a.dlg)
	}
	dir := env["ARES_HOME"]
	if v, ok := dbValue(t, dir, "ARES_PROVIDER"); !ok || v != "openai" {
		t.Errorf("ARES_PROVIDER = %q, %v; want openai", v, ok)
	}
	if v, ok := dbValue(t, dir, "ARES_BASE_URL"); !ok || v != "https://api.deepseek.com" {
		t.Errorf("ARES_BASE_URL = %q, %v", v, ok)
	}
	if v, ok := dbValue(t, dir, "ARES_MODEL"); !ok || v != "deepseek-chat" {
		t.Errorf("ARES_MODEL = %q, %v", v, ok)
	}
	if a.rt.Config.Provider != "openai" || a.rt.Config.BaseURL != "https://api.deepseek.com" || a.rt.Config.Model != "deepseek-chat" {
		t.Errorf("rt.Config = %+v", a.rt.Config)
	}
	if role := a.rt.Roles.Role(a.rt.Primary); role == nil || role.Model != "deepseek-chat" {
		t.Errorf("роль primary не обновлена: %+v", role)
	}
	hdr := stripSGR(a.headerLine(newRenderer(a.th, a.lang, 100)))
	if !strings.Contains(hdr, "deepseek-chat") {
		t.Errorf("шапка не обновилась: %q", hdr)
	}
	if !strings.Contains(a.status, "deepseek-chat") {
		t.Errorf("статус = %q", a.status)
	}
}

// TestModelArgDirect: /model <preset/model> и свободная модель применяются без диалога.
func TestModelArgDirect(t *testing.T) {
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	a.runCommand(Command{Name: "model", Arg: "deepseek/deepseek-chat"})
	if a.dlg != nil {
		t.Fatalf("неожиданный диалог: %T", a.dlg)
	}
	if v, _ := dbValue(t, dir, "ARES_PROVIDER"); v != "openai" {
		t.Errorf("ARES_PROVIDER = %q", v)
	}
	if v, _ := dbValue(t, dir, "ARES_BASE_URL"); v != "https://api.deepseek.com" {
		t.Errorf("ARES_BASE_URL = %q", v)
	}
	if v, _ := dbValue(t, dir, "ARES_MODEL"); v != "deepseek-chat" {
		t.Errorf("ARES_MODEL = %q", v)
	}
	if a.rt.Config.Model != "deepseek-chat" {
		t.Errorf("rt.Config.Model = %q", a.rt.Config.Model)
	}
	// Свободная модель — только ARES_MODEL, провайдер и base URL прежние.
	a.runCommand(Command{Name: "model", Arg: "my-custom-model"})
	if v, _ := dbValue(t, dir, "ARES_MODEL"); v != "my-custom-model" {
		t.Errorf("ARES_MODEL = %q", v)
	}
	if v, _ := dbValue(t, dir, "ARES_BASE_URL"); v != "https://api.deepseek.com" {
		t.Errorf("ARES_BASE_URL изменился: %q", v)
	}
	if a.rt.Config.Model != "my-custom-model" || a.rt.Config.BaseURL != "https://api.deepseek.com" {
		t.Errorf("rt.Config = %+v", a.rt.Config)
	}
	if !strings.Contains(a.status, "my-custom-model") || !strings.Contains(a.status, "DeepSeek") {
		t.Errorf("статус = %q", a.status)
	}
}

// TestModelPickerCancelAndCustom: текущая модель показывается сверху списка,
// Esc ничего не меняет, «custom…» вводит свободную модель.
func TestModelPickerCancelAndCustom(t *testing.T) {
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	a.runCommand(Command{Name: "model"})
	d := openSelectDialog(t, a)
	if len(d.items) < 2 || d.items[0].Value != "current" || d.items[0].Label != "test-model" {
		t.Fatalf("текущая модель не первая в списке: %+v", d.items)
	}
	if !strings.Contains(d.items[0].Desc, "current") {
		t.Errorf("desc текущей модели = %q", d.items[0].Desc)
	}
	a.handleKey(kKind(term.KeyEsc))
	if a.dlg != nil {
		t.Fatalf("Esc не закрыл пикер: %T", a.dlg)
	}
	if _, ok := dbValue(t, dir, "ARES_MODEL"); ok {
		t.Error("отмена не должна писать настройки")
	}
	if a.rt.Config.Model != "test-model" {
		t.Errorf("модель изменилась: %q", a.rt.Config.Model)
	}
	// custom… → ввод свободной модели.
	a.runCommand(Command{Name: "model"})
	pickValue(t, a, "custom")
	in := openInputDialog(t, a)
	in.HandleKey(kKind(term.KeyCtrlU))
	typeKeys(in, "free-model")
	a.handleKey(kKind(term.KeyEnter))
	if a.dlg != nil {
		t.Fatalf("диалог не закрыт: %T", a.dlg)
	}
	if v, _ := dbValue(t, dir, "ARES_MODEL"); v != "free-model" {
		t.Errorf("ARES_MODEL = %q", v)
	}
	if _, ok := dbValue(t, dir, "ARES_PROVIDER"); ok {
		t.Error("custom-модель не должна менять ARES_PROVIDER")
	}
	if a.rt.Config.Model != "free-model" || a.rt.Config.BaseURL != "http://127.0.0.1:1" {
		t.Errorf("rt.Config = %+v", a.rt.Config)
	}
}

// TestThinkingPickerAndArgs: пикер, прямой аргумент, снятие (delete) и ошибка.
func TestThinkingPickerAndArgs(t *testing.T) {
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	a.runCommand(Command{Name: "thinking"})
	d := openSelectDialog(t, a)
	got := make([]string, 0, len(d.items))
	for _, it := range d.items {
		got = append(got, it.Value)
	}
	if strings.Join(got, ",") != "none,minimal,low,medium,high,xhigh,max" {
		t.Errorf("пикер thinking = %v", got)
	}
	pickValue(t, a, "high")
	if v, ok := dbValue(t, dir, "ARES_REASONING_EFFORT"); !ok || v != "high" {
		t.Errorf("ARES_REASONING_EFFORT = %q, %v", v, ok)
	}
	if a.rt.Config.ReasoningEffort != "high" || !strings.Contains(a.status, "high") {
		t.Errorf("effort=%q status=%q", a.rt.Config.ReasoningEffort, a.status)
	}
	a.runCommand(Command{Name: "thinking", Arg: "off"})
	if _, ok := dbValue(t, dir, "ARES_REASONING_EFFORT"); ok {
		t.Error("off должен удалять ARES_REASONING_EFFORT")
	}
	if a.rt.Config.ReasoningEffort != "" || !strings.Contains(a.status, "unset") {
		t.Errorf("effort=%q status=%q", a.rt.Config.ReasoningEffort, a.status)
	}
	a.runCommand(Command{Name: "thinking", Arg: "MEDIUM"})
	if v, _ := dbValue(t, dir, "ARES_REASONING_EFFORT"); v != "medium" {
		t.Errorf("ARES_REASONING_EFFORT = %q", v)
	}
	a.runCommand(Command{Name: "thinking", Arg: "bogus"})
	kind, text := lastBlockText(a)
	if kind != blockError || !strings.Contains(text, "invalid thinking level") {
		t.Errorf("ошибка = %v %q", kind, text)
	}
	if v, _ := dbValue(t, dir, "ARES_REASONING_EFFORT"); v != "medium" {
		t.Errorf("неверный аргумент не должен менять настройку: %q", v)
	}
	a.runCommand(Command{Name: "thinking", Arg: " XHIGH "})
	if v, ok := dbValue(t, dir, "ARES_REASONING_EFFORT"); !ok || v != "xhigh" {
		t.Errorf("ARES_REASONING_EFFORT = %q, %v", v, ok)
	}
	if a.rt.Config.ReasoningEffort != "xhigh" || !strings.Contains(a.status, "xhigh") {
		t.Errorf("effort=%q status=%q", a.rt.Config.ReasoningEffort, a.status)
	}
	// Пикер: (unset) удаляет ключ.
	a.runCommand(Command{Name: "thinking"})
	pickValue(t, a, "none")
	if _, ok := dbValue(t, dir, "ARES_REASONING_EFFORT"); ok {
		t.Error("(unset) должен удалять ARES_REASONING_EFFORT")
	}
	if a.rt.Config.ReasoningEffort != "" {
		t.Errorf("effort = %q", a.rt.Config.ReasoningEffort)
	}
}

// TestLoginWizardDeepSeek: провайдер → ключ → base URL (по умолчанию) → модель.
func TestLoginWizardDeepSeek(t *testing.T) {
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	a.runCommand(Command{Name: "settings"})
	pickValue(t, a, "login")
	openSelectDialog(t, a)
	pickValue(t, a, "deepseek")
	in := openInputDialog(t, a)
	if !in.masked {
		t.Error("ввод API-ключа должен быть маскирован")
	}
	typeKeys(in, "sk-test")
	a.handleKey(kKind(term.KeyEnter))
	base := openInputDialog(t, a)
	if base.masked || base.Value() != "https://api.deepseek.com" {
		t.Fatalf("base URL шаг: masked=%v value=%q", base.masked, base.Value())
	}
	a.handleKey(kKind(term.KeyEnter)) // пусто → base URL пресета
	openSelectDialog(t, a)
	pickValue(t, a, "deepseek-chat")
	// После мастера меню настроек переоткрывается; Esc закрывает его.
	if title := openSelectDialog(t, a).Title(); title != "Settings" {
		t.Fatalf("после login ожидалось меню настроек, получено %q", title)
	}
	a.handleKey(kKind(term.KeyEsc))
	if a.dlg != nil {
		t.Fatalf("диалог не закрыт: %T", a.dlg)
	}
	want := map[string]string{
		"ARES_PROVIDER": "openai",
		"ARES_BASE_URL": "https://api.deepseek.com",
		"ARES_MODEL":    "deepseek-chat",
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
	secret, keyName, hasKey, err := db.ActiveProviderKey("deepseek")
	_ = db.Close()
	if err != nil || !hasKey || keyName != "default" || secret != "sk-test" {
		t.Errorf("ActiveProviderKey(deepseek) = %q/%q/%v/%v", secret, keyName, hasKey, err)
	}
	if a.rt.Config.Provider != "openai" || a.rt.Config.Model != "deepseek-chat" || a.rt.Config.BaseURL != "https://api.deepseek.com" || a.rt.Config.APIKey != "sk-test" {
		t.Errorf("rt.Config = %+v", a.rt.Config)
	}
	if !strings.Contains(a.status, "Connected: DeepSeek · deepseek-chat") {
		t.Errorf("статус = %q", a.status)
	}
}

// TestLoginKeyClear: «-» удаляет оба алиаса ключа.
func TestLoginKeyClear(t *testing.T) {
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	db, err := settings.Open(config.SettingsDBPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Set("AI_API_KEY", "old"); err != nil {
		t.Fatal(err)
	}
	if err := db.Set("ARES_API_KEY", "alias"); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	t.Setenv("AI_API_KEY", "old")
	t.Setenv("ARES_API_KEY", "alias")
	a.runCommand(Command{Name: "settings"})
	pickValue(t, a, "login")
	pickValue(t, a, "deepseek")
	in := openInputDialog(t, a)
	if !in.masked {
		t.Error("ключ должен быть маскирован")
	}
	typeKeys(in, "-")
	a.handleKey(kKind(term.KeyEnter))
	a.handleKey(kKind(term.KeyEnter)) // base URL пресета
	openSelectDialog(t, a)
	pickValue(t, a, "deepseek-chat")
	for _, k := range []string{"AI_API_KEY", "ARES_API_KEY"} {
		if _, ok := dbValue(t, dir, k); ok {
			t.Errorf("%s должен быть удалён", k)
		}
	}
	if _, ok := os.LookupEnv("AI_API_KEY"); ok {
		t.Error("AI_API_KEY остался в окружении процесса")
	}
	if a.rt.Config.APIKey != "" {
		t.Errorf("rt.Config.APIKey = %q", a.rt.Config.APIKey)
	}
}

// TestLoginCustomProvider: custom требует http(s) URL и модель непустыми.
func TestLoginCustomProvider(t *testing.T) {
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	a.runCommand(Command{Name: "settings"})
	pickValue(t, a, "login")
	pickValue(t, a, "custom")
	// custom не требует ключа — шаг API-ключа пропускается.
	base := openInputDialog(t, a)
	if base.masked {
		t.Error("шаг API-ключа не должен открываться для custom")
	}
	if base.Value() != "" {
		t.Fatalf("initial base URL custom = %q", base.Value())
	}
	a.handleKey(kKind(term.KeyEnter)) // пусто → ошибка и повтор
	kind, text := lastBlockText(a)
	if kind != blockError || !strings.Contains(text, "invalid base URL") {
		t.Errorf("ошибка base URL = %v %q", kind, text)
	}
	base = openInputDialog(t, a)
	typeKeys(base, "ftp://bad")
	a.handleKey(kKind(term.KeyEnter))
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "invalid base URL") {
		t.Errorf("ftp URL должен отклоняться: %v %q", kind, text)
	}
	base = openInputDialog(t, a)
	base.HandleKey(kKind(term.KeyCtrlU))
	typeKeys(base, "https://my.endpoint/v1")
	a.handleKey(kKind(term.KeyEnter))
	model := openInputDialog(t, a)
	a.handleKey(kKind(term.KeyEnter)) // пустая модель → ошибка и повтор
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "model ID is required") {
		t.Errorf("ошибка модели = %v %q", kind, text)
	}
	model = openInputDialog(t, a)
	typeKeys(model, "my-model")
	a.handleKey(kKind(term.KeyEnter))
	if title := openSelectDialog(t, a).Title(); title != "Settings" {
		t.Fatalf("после login ожидалось меню настроек, получено %q", title)
	}
	a.handleKey(kKind(term.KeyEsc))
	if a.dlg != nil {
		t.Fatalf("диалог не закрыт: %T", a.dlg)
	}
	want := map[string]string{
		"ARES_PROVIDER": "openai",
		"ARES_BASE_URL": "https://my.endpoint/v1",
		"ARES_MODEL":    "my-model",
	}
	for k, w := range want {
		if v, ok := dbValue(t, dir, k); !ok || v != w {
			t.Errorf("%s = %q, %v; want %q", k, v, ok, w)
		}
	}
	if _, ok := dbValue(t, dir, "AI_API_KEY"); ok {
		t.Error("пустой ключ не должен записывать AI_API_KEY")
	}
	if !strings.Contains(a.status, "Custom (OpenAI-compatible)") || !strings.Contains(a.status, "my-model") {
		t.Errorf("статус = %q", a.status)
	}
}

// TestLoginArgUnknownAndBaseCancel: аргумент-провайдер пропускает выбор,
// неизвестный — ошибка, неверный URL переспрашивается, Esc отменяет без записи.
func TestLoginArgUnknownAndBaseCancel(t *testing.T) {
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	a.runCommand(Command{Name: "settings"})
	pickValue(t, a, "login")
	pickValue(t, a, "deepseek")
	in := openInputDialog(t, a)
	a.handleKey(kKind(term.KeyEsc))
	// Esc в мастере возвращает в меню настроек; Esc закрывает и его.
	if title := openSelectDialog(t, a).Title(); title != "Settings" {
		t.Fatalf("Esc в login: ожидалось меню настроек, получено %q", title)
	}
	a.handleKey(kKind(term.KeyEsc))
	if a.dlg != nil {
		t.Fatalf("Esc не закрыл: %T", a.dlg)
	}
	a.startLogin("nope", nil)
	if a.dlg != nil {
		t.Fatalf("неожиданный диалог: %T", a.dlg)
	}
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "unknown provider") {
		t.Errorf("ошибка = %v %q", kind, text)
	}
	// /login deepseek: пустой ключ → base URL → неверный URL → отмена.
	a.runCommand(Command{Name: "settings"})
	pickValue(t, a, "login")
	pickValue(t, a, "deepseek")
	in = openInputDialog(t, a)
	_ = in
	a.handleKey(kKind(term.KeyEnter)) // ключ пустой
	base := openInputDialog(t, a)
	base.HandleKey(kKind(term.KeyCtrlU))
	typeKeys(base, "ftp://x")
	a.handleKey(kKind(term.KeyEnter))
	openInputDialog(t, a)
	a.handleKey(kKind(term.KeyEsc))
	if title := openSelectDialog(t, a).Title(); title != "Settings" {
		t.Fatalf("Esc в login: ожидалось меню настроек, получено %q", title)
	}
	a.handleKey(kKind(term.KeyEsc))
	if a.dlg != nil {
		t.Fatalf("Esc не закрыл: %T", a.dlg)
	}
	for _, k := range []string{"ARES_PROVIDER", "ARES_MODEL", "ARES_BASE_URL", "AI_API_KEY"} {
		if _, ok := dbValue(t, dir, k); ok {
			t.Errorf("отмена не должна писать %s", k)
		}
	}
}

// TestLogoutConfirm: отмена (No по умолчанию) сохраняет ключи, Yes удаляет
// все сохранённые ключи текущего провайдера и legacy-строки AI_API_KEY/ARES_API_KEY.
func TestLogoutConfirm(t *testing.T) {
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	seed := func() {
		db, err := settings.Open(config.SettingsDBPath(dir))
		if err != nil {
			t.Fatal(err)
		}
		_ = db.Set("AI_API_KEY", "old")
		_ = db.Set("ARES_API_KEY", "alias")
		if _, err := db.AddProviderKey("custom", "main", "sk-stored-custom"); err != nil {
			t.Fatal(err)
		}
		_ = db.Close()
		t.Setenv("AI_API_KEY", "old")
		t.Setenv("ARES_API_KEY", "alias")
	}
	seed()
	a.runCommand(Command{Name: "settings"})
	pickValue(t, a, "logout")
	a.handleKey(kKind(term.KeyEnter)) // безопасная кнопка «Нет»
	if _, ok := dbValue(t, dir, "AI_API_KEY"); !ok {
		t.Fatal("No не должен удалять ключ")
	}
	if has, _ := func() (bool, error) {
		db, err := settings.Open(config.SettingsDBPath(dir))
		if err != nil {
			return false, err
		}
		defer db.Close()
		return db.HasProviderKeys("custom")
	}(); !has {
		t.Fatal("No не должен удалять сохранённые ключи")
	}
	// После отказа меню настроек переоткрывается; Esc закрывает его.
	if title := openSelectDialog(t, a).Title(); title != "Settings" {
		t.Fatalf("после отказа ожидалось меню настроек, получено %q", title)
	}
	a.handleKey(kKind(term.KeyEsc))
	if a.dlg != nil {
		t.Fatalf("меню не закрыто: %T", a.dlg)
	}
	a.runCommand(Command{Name: "settings"})
	pickValue(t, a, "logout")
	a.handleKey(kKind(term.KeyRight))
	a.handleKey(kKind(term.KeyEnter))
	for _, k := range []string{"AI_API_KEY", "ARES_API_KEY"} {
		if _, ok := dbValue(t, dir, k); ok {
			t.Errorf("%s должен быть удалён", k)
		}
	}
	db, err := settings.Open(config.SettingsDBPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	hasKeys, err := db.HasProviderKeys("custom")
	_ = db.Close()
	if err != nil || hasKeys {
		t.Errorf("HasProviderKeys(custom) = %v, %v; want false", hasKeys, err)
	}
	if !strings.Contains(a.status, "API key removed") {
		t.Errorf("статус = %q", a.status)
	}
	if title := openSelectDialog(t, a).Title(); title != "Settings" {
		t.Fatalf("после выхода ожидалось меню настроек, получено %q", title)
	}
	a.handleKey(kKind(term.KeyEsc))
}

// TestSettingsMenuQueueAndTimeout: меню настроек переоткрывается после
// изменения, queue mode синхронизирует a.queueMode, неверный int — ошибка + меню.
func TestSettingsMenuQueueAndTimeout(t *testing.T) {
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	a.runCommand(Command{Name: "settings"})
	d := openSelectDialog(t, a)
	if d.Title() != "Settings" {
		t.Fatalf("заголовок меню = %q", d.Title())
	}
	pickValue(t, a, "queue")
	pickValue(t, a, "steer")
	if a.dlg == nil || openSelectDialog(t, a).Title() != "Settings" {
		t.Fatalf("меню настроек не переоткрылось: %T", a.dlg)
	}
	if a.queueMode != config.QueueModeSteer {
		t.Errorf("a.queueMode = %q", a.queueMode)
	}
	if v, ok := dbValue(t, dir, "ARES_QUEUE_MODE"); !ok || v != "steer" {
		t.Errorf("ARES_QUEUE_MODE = %q, %v", v, ok)
	}
	footer := stripSGR(a.footerLine(newRenderer(a.th, a.lang, 100), 100))
	if !strings.Contains(footer, "mode: steer") {
		t.Errorf("футер = %q", footer)
	}
	// Таймаут: неверное значение → ошибка, меню переоткрыто.
	pickValue(t, a, "timeout")
	in := openInputDialog(t, a)
	if in.Value() != "120" {
		t.Errorf("начальное значение таймаута = %q", in.Value())
	}
	in.HandleKey(kKind(term.KeyCtrlU))
	typeKeys(in, "abc")
	a.handleKey(kKind(term.KeyEnter))
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "positive integer") {
		t.Errorf("ошибка = %v %q", kind, text)
	}
	if a.dlg == nil || openSelectDialog(t, a).Title() != "Settings" {
		t.Fatalf("меню не переоткрыто после ошибки: %T", a.dlg)
	}
	if _, ok := dbValue(t, dir, "ARES_LLM_TIMEOUT"); ok {
		t.Error("неверный таймаут не должен писаться")
	}
	pickValue(t, a, "timeout")
	in = openInputDialog(t, a)
	in.HandleKey(kKind(term.KeyCtrlU))
	typeKeys(in, "45")
	a.handleKey(kKind(term.KeyEnter))
	if v, ok := dbValue(t, dir, "ARES_LLM_TIMEOUT"); !ok || v != "45" {
		t.Errorf("ARES_LLM_TIMEOUT = %q, %v", v, ok)
	}
	if a.rt.Config.LLMTimeout != 45 || !strings.Contains(a.status, "45") {
		t.Errorf("timeout=%d status=%q", a.rt.Config.LLMTimeout, a.status)
	}
	if a.dlg == nil {
		t.Fatal("меню настроек закрылось после сохранения")
	}
	// «Provider connection» запускает /login; Esc возвращает в меню настроек.
	pickValue(t, a, "login")
	if title := openSelectDialog(t, a).Title(); title != "Connect LLM provider" {
		t.Errorf("после Provider connection диалог %q", title)
	}
	a.handleKey(kKind(term.KeyEsc))
	if a.dlg == nil {
		t.Fatal("Esc из /login закрыл цепочку вместо возврата в настройки")
	}
	if title := openSelectDialog(t, a).Title(); title != "Settings" {
		t.Errorf("ожидалось меню настроек, получено %q", title)
	}
	a.handleKey(kKind(term.KeyEsc))
	if a.dlg != nil {
		t.Fatalf("Esc не закрыл меню: %T", a.dlg)
	}
}

// TestSettingsMenuStatusContext: пункт «Context line» переключает
// ARES_STATUS_CONTEXT (on/off) в ares.db и применяется на лету; после выбора
// меню настроек переоткрывается.
func TestSettingsMenuStatusContext(t *testing.T) {
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	if !a.rt.Config.StatusContext {
		t.Fatal("по умолчанию StatusContext должен быть включён")
	}
	a.runCommand(Command{Name: "settings"})
	pickValue(t, a, "statuscontext")
	pickValue(t, a, "off")
	if a.rt.Config.StatusContext {
		t.Error("StatusContext должен выключиться сразу")
	}
	if v, ok := dbValue(t, dir, "ARES_STATUS_CONTEXT"); !ok || v != "off" {
		t.Errorf("ARES_STATUS_CONTEXT = %q, %v; want off", v, ok)
	}
	if a.dlg == nil || openSelectDialog(t, a).Title() != "Settings" {
		t.Fatalf("меню настроек не переоткрылось: %T", a.dlg)
	}
	pickValue(t, a, "statuscontext")
	pickValue(t, a, "on")
	if !a.rt.Config.StatusContext {
		t.Error("StatusContext должен включиться сразу")
	}
	if v, ok := dbValue(t, dir, "ARES_STATUS_CONTEXT"); !ok || v != "on" {
		t.Errorf("ARES_STATUS_CONTEXT = %q, %v; want on", v, ok)
	}
	if a.dlg == nil || openSelectDialog(t, a).Title() != "Settings" {
		t.Fatalf("меню настроек не переоткрылось после включения: %T", a.dlg)
	}
	a.handleKey(kKind(term.KeyEsc))
}

// TestSettingsMenuLanguageContextBaseURLAPIKey: язык, окно контекста, base URL
// (включая сброс), API-ключ (сохранение/очистка/пустой).
func TestSettingsMenuLanguageContextBaseURLAPIKey(t *testing.T) {
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	a.runCommand(Command{Name: "settings"})

	// Язык: en → ru (живой UI остаётся en до перезапуска).
	pickValue(t, a, "language")
	pickValue(t, a, "ru")
	if v, ok := dbValue(t, dir, "ARES_LANG"); !ok || v != "ru" {
		t.Errorf("ARES_LANG = %q, %v", v, ok)
	}
	if a.rt.Config.Lang != "ru" || a.lang != "en" {
		t.Errorf("rt.Config.Lang=%q a.lang=%q", a.rt.Config.Lang, a.lang)
	}
	if !strings.Contains(a.status, "Language: ru") {
		t.Errorf("статус = %q", a.status)
	}

	// Окно контекста.
	pickValue(t, a, "context")
	in := openInputDialog(t, a)
	in.HandleKey(kKind(term.KeyCtrlU))
	typeKeys(in, "64000")
	a.handleKey(kKind(term.KeyEnter))
	if v, ok := dbValue(t, dir, "ARES_CONTEXT_WINDOW"); !ok || v != "64000" {
		t.Errorf("ARES_CONTEXT_WINDOW = %q, %v", v, ok)
	}
	if a.rt.Config.ContextWindow != 64000 {
		t.Errorf("ContextWindow = %d", a.rt.Config.ContextWindow)
	}

	// Base URL: задать и сбросить (пусто → delete).
	pickValue(t, a, "baseurl")
	in = openInputDialog(t, a)
	in.HandleKey(kKind(term.KeyCtrlU))
	typeKeys(in, "https://example.test/v1")
	a.handleKey(kKind(term.KeyEnter))
	if v, ok := dbValue(t, dir, "ARES_BASE_URL"); !ok || v != "https://example.test/v1" {
		t.Errorf("ARES_BASE_URL = %q, %v", v, ok)
	}
	if a.rt.Config.BaseURL != "https://example.test/v1" {
		t.Errorf("BaseURL = %q", a.rt.Config.BaseURL)
	}
	pickValue(t, a, "baseurl")
	in = openInputDialog(t, a)
	if in.Value() != "https://example.test/v1" {
		t.Errorf("initial base URL = %q", in.Value())
	}
	in.HandleKey(kKind(term.KeyCtrlU))
	a.handleKey(kKind(term.KeyEnter))
	if v, ok := dbValue(t, dir, "ARES_BASE_URL"); ok {
		t.Errorf("пустой base URL должен удалять ключ: %q", v)
	}
	if a.rt.Config.BaseURL != "https://api.deepseek.com" {
		t.Errorf("BaseURL после сброса = %q", a.rt.Config.BaseURL)
	}

	// API-ключи: менеджер провайдеров (/settings → API keys).
	pickValue(t, a, "apikeys")
	if d := openSelectDialog(t, a); d.Title() != "API keys" {
		t.Fatalf("keys picker title = %q", d.Title())
	}
	pickValue(t, a, "provider:deepseek")
	if d := openSelectDialog(t, a); d.Title() != "API keys: DeepSeek" {
		t.Fatalf("keys manager title = %q", d.Title())
	}
	pickValue(t, a, "add")
	in = openInputDialog(t, a)
	if in.Value() != "default" {
		t.Errorf("key name initial = %q", in.Value())
	}
	a.handleKey(kKind(term.KeyEnter))
	in = openInputDialog(t, a)
	if !in.masked {
		t.Error("ввод секрета должен быть маскирован")
	}
	typeKeys(in, "sk-new")
	a.handleKey(kKind(term.KeyEnter))
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Key added: default" {
		t.Errorf("key added block = %v %q", kind, text)
	}
	if d := openSelectDialog(t, a); d.Title() != "API keys: DeepSeek" {
		t.Fatalf("после add ожидался менеджер ключей, получено %q", d.Title())
	}
	db, err := settings.Open(config.SettingsDBPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	secret, keyName, hasKey, err := db.ActiveProviderKey("deepseek")
	_ = db.Close()
	if err != nil || !hasKey || keyName != "default" || secret != "sk-new" {
		t.Errorf("ActiveProviderKey(deepseek) = %q/%q/%v/%v", secret, keyName, hasKey, err)
	}
	if _, ok := dbValue(t, dir, "AI_API_KEY"); ok {
		t.Error("AI_API_KEY не должен писаться в settings")
	}
	if a.rt.Config.APIKey != "sk-new" {
		t.Errorf("APIKey = %q", a.rt.Config.APIKey)
	}
	// Esc из менеджера → пикер провайдеров → меню настроек.
	a.handleKey(kKind(term.KeyEsc))
	if d := openSelectDialog(t, a); d.Title() != "API keys" {
		t.Fatalf("Esc из менеджера: ожидался пикер провайдеров, получено %q", d.Title())
	}
	a.handleKey(kKind(term.KeyEsc))
	if d := openSelectDialog(t, a); d.Title() != "Settings" {
		t.Fatalf("Esc из пикера: ожидались Settings, получено %q", d.Title())
	}
	a.handleKey(kKind(term.KeyEsc))
}

// TestSessionInfoAndName: /session показывает сведения и usage, /name
// показывает и переименовывает сессию; без сессии — сообщение.
func TestSessionInfoAndName(t *testing.T) {
	a, _ := newMenuApp(t)
	store := a.rt.Storage
	s, err := store.CreateSession("My Title", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AddMessage(s.ID, llm.Message{Role: "user", Content: "hi"}); err != nil {
		t.Fatal(err)
	}
	if err := store.AddMessage(s.ID, llm.Message{Role: "assistant", Content: "yo"}); err != nil {
		t.Fatal(err)
	}
	if err := store.AddUsage(s.ID, llm.UsageRecord{
		Role: "orchestrator_smart", Provider: "openai", Model: "test-model",
		PromptTokens: 3, CompletionTokens: 2, TotalTokens: 5, DurationMs: 1500,
	}); err != nil {
		t.Fatal(err)
	}
	a.current = &s
	a.runCommand(Command{Name: "session"})
	// /session без аргумента открывает меню управления; «Details» — сведения и usage.
	if _, ok := a.dlg.(*selectDialog); !ok {
		t.Fatalf("ожидался select-диалог действий, получено %T", a.dlg)
	}
	pickValue(t, a, "details")
	info, ok := a.dlg.(*infoDialog)
	if !ok {
		t.Fatalf("ожидался info-диалог, получено %T", a.dlg)
	}
	for _, want := range []string{
		"id: " + s.ID, "title: My Title", "role: orchestrator_smart", "messages: 2",
		"LLM calls: 1", "prompt=3 completion=2 total=5", "duration: 1.5 s",
	} {
		if !strings.Contains(info.content, want) {
			t.Errorf("сведения о сессии без %q:\n%s", want, info.content)
		}
	}
	a.handleKey(kKind(term.KeyEsc))

	// /session name без аргумента.
	a.runCommand(Command{Name: "session", Arg: "name"})
	if !strings.Contains(a.status, "Session title: My Title") {
		t.Errorf("статус = %q", a.status)
	}
	// /session name с аргументом.
	a.runCommand(Command{Name: "session", Arg: "name Renamed title"})
	if a.current == nil || a.current.Title != "Renamed title" {
		t.Fatalf("a.current = %+v", a.current)
	}
	stored, err := store.GetSession(s.ID)
	if err != nil || stored == nil || stored.Title != "Renamed title" {
		t.Errorf("сессия не переименована: %+v err=%v", stored, err)
	}
	if !strings.Contains(a.status, "Renamed title") {
		t.Errorf("статус = %q", a.status)
	}

	// Без активной сессии.
	a.current = nil
	for _, cmd := range []Command{{Name: "session"}, {Name: "session", Arg: "name X"}, {Name: "session", Arg: "export"}} {
		a.runCommand(cmd)
		if kind, text := lastBlockText(a); !strings.Contains(text, "No active session") {
			t.Errorf("/%s без сессии: %v %q", cmd.Name, kind, text)
		}
		if a.dlg != nil {
			t.Errorf("/%s без сессии открыл диалог", cmd.Name)
		}
	}
}

// TestExportSession: HTML (экранирование), JSONL (заголовок + сообщения),
// вложенные каталоги, запрет путей вне корней и защищённых путей.
func TestExportSession(t *testing.T) {
	a, _ := newMenuApp(t)
	store := a.rt.Storage
	s, err := store.CreateSession("<b>Title&</b>", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	secret := `<script>alert("x")</script>`
	if err := store.AddMessage(s.ID, llm.Message{Role: "user", Content: secret}); err != nil {
		t.Fatal(err)
	}
	if err := store.AddMessage(s.ID, llm.Message{Role: "assistant", Content: "hello & <world>"}); err != nil {
		t.Fatal(err)
	}
	a.current = &s
	ws := a.rt.Workspace

	// HTML по умолчанию.
	a.runCommand(Command{Name: "session", Arg: "export"})
	htmlPath := filepath.Join(ws, s.ID+".html")
	data, err := os.ReadFile(htmlPath)
	if err != nil {
		t.Fatalf("HTML-файл не создан: %v", err)
	}
	html := string(data)
	if strings.Contains(html, secret) || strings.Contains(html, "hello & <world>") {
		t.Errorf("HTML содержит неэкранированный текст:\n%s", html)
	}
	for _, want := range []string{"&lt;script&gt;", "hello &amp; &lt;world&gt;", "&lt;b&gt;Title&amp;&lt;/b&gt;", "#111827", s.ID} {
		if !strings.Contains(html, want) {
			t.Errorf("HTML без %q:\n%s", want, html)
		}
	}
	if !strings.Contains(a.status, htmlPath) {
		t.Errorf("статус = %q", a.status)
	}

	// JSONL в подкаталог (создаётся автоматически).
	a.runCommand(Command{Name: "session", Arg: "export " + filepath.Join("nested", "out.jsonl")})
	jsonlPath := filepath.Join(ws, "nested", "out.jsonl")
	raw, err := os.ReadFile(jsonlPath)
	if err != nil {
		t.Fatalf("JSONL-файл не создан: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 3 {
		t.Fatalf("строк JSONL = %d, ожидалось 3:\n%s", len(lines), raw)
	}
	var header map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &header); err != nil {
		t.Fatalf("заголовок JSONL: %v", err)
	}
	if header["type"] != "session" || header["id"] != s.ID || header["title"] != "<b>Title&</b>" || header["role"] != "orchestrator_smart" || header["created_at"] == "" {
		t.Errorf("заголовок JSONL = %+v", header)
	}
	if _, ok := header["workspaces"].([]any); !ok {
		t.Errorf("workspaces в заголовке = %T", header["workspaces"])
	}
	if _, ok := header["projects"].([]any); !ok {
		t.Errorf("projects в заголовке = %T", header["projects"])
	}
	if _, ok := header["workspace_names"].([]any); !ok {
		t.Errorf("workspace_names в заголовке = %T", header["workspace_names"])
	}
	var first llm.Message
	if err := json.Unmarshal([]byte(lines[1]), &first); err != nil || first.Role != "user" || first.Content != secret {
		t.Errorf("первое сообщение JSONL = %+v err=%v", first, err)
	}

	// Абсолютный путь вне корней отклоняется.
	outside := filepath.Join(t.TempDir(), "evil.html")
	before := len(a.blocks)
	a.runCommand(Command{Name: "session", Arg: "export " + outside})
	if len(a.blocks) != before+1 || a.blocks[len(a.blocks)-1].kind != blockError || !strings.Contains(a.blocks[len(a.blocks)-1].text, "outside") {
		t.Errorf("внешний путь не отклонён: %+v", a.blocks[len(a.blocks)-1])
	}
	if _, err := os.Stat(outside); err == nil {
		t.Error("файл вне корней всё же создан")
	}

	// Защищённые цели (.env, .git) отклоняются.
	for _, arg := range []string{".env", filepath.Join(".git", "config.jsonl")} {
		a.runCommand(Command{Name: "session", Arg: "export " + arg})
		if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "protected") {
			t.Errorf("защищённый путь %q не отклонён: %v %q", arg, kind, text)
		}
	}
}

// TestHelpDialogWithKeys: /help открывает info-диалог со списком команд и
// подсказкой клавиш (бывший /hotkeys).
func TestHelpDialogWithKeys(t *testing.T) {
	a, _ := newMenuApp(t)
	a.runCommand(Command{Name: "help"})
	info, ok := a.dlg.(*infoDialog)
	if !ok {
		t.Fatalf("ожидался info-диалог, получено %T", a.dlg)
	}
	for _, want := range []string{"Ctrl+D", "Enter", "select", "confirm", "input", "info", "/sessions"} {
		if !strings.Contains(info.content, want) {
			t.Errorf("содержимое /help без %q: %q", want, info.content)
		}
	}
	if info.Title() != "Help" {
		t.Errorf("заголовок = %q", info.Title())
	}
	a.handleKey(kKind(term.KeyEsc))
	if a.dlg != nil {
		t.Errorf("Esc не закрыл: %T", a.dlg)
	}
}

// TestLineModeMenuCommands: построчный режим — текстовые эквиваленты новых команд.
func TestLineModeMenuCommands(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	for _, k := range menuEnvKeys {
		t.Setenv(k, env[k])
	}
	input := strings.Join([]string{
		"hello",
		"/model deepseek/deepseek-chat",
		"/model",
		"/thinking high",
		"/thinking",
		"/thinking off",
		"/thinking",
		"/session name Line Title",
		"/session name",
		"/session",
		"/session export",
		"/session export out.jsonl",
		"/help",
		"/settings",
		"/login",
		"/logout",
		"/quit",
	}, "\n") + "\n"
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader(input), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "pong"} },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, errOut=%s", code, errOut.String())
	}
	text := out.String()
	store := storage.New(dataDir)
	sessions, _ := store.ListSessions()
	if len(sessions) != 1 {
		t.Fatalf("sessions = %+v", sessions)
	}
	sid := sessions[0].ID
	for _, want := range []string{
		"pong",
		"Model: DeepSeek · deepseek-chat",
		"fullscreen TUI to pick a model",
		"Thinking: high",
		"Thinking: (unset)",
		"Session renamed: Line Title",
		"Session title: Line Title",
		"id: " + sid,
		"messages: 2",
		"Session exported: " + filepath.Join(ws, sid+".html"),
		"Session exported: " + filepath.Join(ws, "out.jsonl"),
		"Ctrl+D",
		"/settings is available only in the fullscreen TUI (ares tui)",
		i18n.T("en", "tui.cmdMoved", "login", "/settings"),
		i18n.T("en", "tui.cmdMoved", "logout", "/settings"),
	} {
		if !strings.Contains(text, want) {
			t.Errorf("вывод line-режима без %q:\n%s", want, text)
		}
	}
	if _, err := os.Stat(filepath.Join(ws, sid+".html")); err != nil {
		t.Errorf("HTML-экспорт не создан: %v", err)
	}
	if _, err := os.Stat(filepath.Join(ws, "out.jsonl")); err != nil {
		t.Errorf("JSONL-экспорт не создан: %v", err)
	}
	if stored, _ := store.GetSession(sid); stored == nil || stored.Title != "Line Title" {
		t.Errorf("сессия не переименована: %+v", stored)
	}
	dir := env["ARES_HOME"]
	if v, ok := dbValue(t, dir, "ARES_MODEL"); !ok || v != "deepseek-chat" {
		t.Errorf("ARES_MODEL = %q, %v", v, ok)
	}
	if _, ok := dbValue(t, dir, "ARES_REASONING_EFFORT"); ok {
		t.Error("ARES_REASONING_EFFORT должен быть удалён после /thinking off")
	}
}

// TestFullscreenModelCommandE2E: команда /model проходит через полноэкранный
// ввод, обновляет БД настроек и шапку.
func TestFullscreenModelCommandE2E(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	for _, k := range menuEnvKeys {
		t.Setenv(k, env[k])
	}
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 100, 30, &fakeLLM{reply: "x"})
	feed(t, pw, "/model deepseek/deepseek-chat\r")
	waitOutput(t, tr, "deepseek-chat", 3*time.Second)
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
	dir := env["ARES_HOME"]
	if v, ok := dbValue(t, dir, "ARES_MODEL"); !ok || v != "deepseek-chat" {
		t.Errorf("ARES_MODEL = %q, %v", v, ok)
	}
	if v, ok := dbValue(t, dir, "ARES_PROVIDER"); !ok || v != "openai" {
		t.Errorf("ARES_PROVIDER = %q, %v", v, ok)
	}
}

func selectItemByValue(t *testing.T, a *fsApp, value string) selectItem {
	t.Helper()
	d := openSelectDialog(t, a)
	for _, it := range d.items {
		if it.Value == value {
			return it
		}
	}
	t.Fatalf("в диалоге %q нет элемента %q", d.Title(), value)
	return selectItem{}
}

// TestModelArgResolution: правила /model <arg> (модель текущего пресета →
// только ARES_MODEL; presetID/model → провайдер+URL+модель; custom исключён;
// пустая модель после presetID/ → ошибка; custom… пикера не разбирает пресеты).
func TestModelArgResolution(t *testing.T) {
	// OpenRouter: id с косой чертой — модель текущего пресета, провайдер/URL те же.
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	a.runCommand(Command{Name: "model", Arg: "openrouter/openai/gpt-4o-mini"})
	if v, ok := dbValue(t, dir, "ARES_BASE_URL"); !ok || v != "https://openrouter.ai/api/v1" {
		t.Fatalf("ARES_BASE_URL = %q, %v", v, ok)
	}
	if v, ok := dbValue(t, dir, "ARES_MODEL"); !ok || v != "openai/gpt-4o-mini" {
		t.Fatalf("ARES_MODEL = %q, %v", v, ok)
	}
	a.runCommand(Command{Name: "model", Arg: "openai/gpt-4o-mini"})
	if v, _ := dbValue(t, dir, "ARES_BASE_URL"); v != "https://openrouter.ai/api/v1" {
		t.Errorf("openrouter id изменил base URL: %q", v)
	}
	if v, _ := dbValue(t, dir, "ARES_PROVIDER"); v != "openai" {
		t.Errorf("ARES_PROVIDER = %q", v)
	}
	if v, _ := dbValue(t, dir, "ARES_MODEL"); v != "openai/gpt-4o-mini" {
		t.Errorf("ARES_MODEL = %q", v)
	}
	if a.rt.Config.BaseURL != "https://openrouter.ai/api/v1" {
		t.Errorf("rt.Config.BaseURL = %q", a.rt.Config.BaseURL)
	}

	// DeepSeek: openai/gpt-4o-mini не модель deepseek → переключение на пресет OpenAI.
	b, env2 := newMenuApp(t)
	dir2 := env2["ARES_HOME"]
	b.runCommand(Command{Name: "model", Arg: "deepseek/deepseek-chat"})
	b.runCommand(Command{Name: "model", Arg: "openai/gpt-4o-mini"})
	if v, _ := dbValue(t, dir2, "ARES_PROVIDER"); v != "openai" {
		t.Errorf("ARES_PROVIDER = %q", v)
	}
	if v, _ := dbValue(t, dir2, "ARES_BASE_URL"); v != "https://api.openai.com/v1" {
		t.Errorf("ARES_BASE_URL = %q", v)
	}
	if v, _ := dbValue(t, dir2, "ARES_MODEL"); v != "gpt-4o-mini" {
		t.Errorf("ARES_MODEL = %q", v)
	}

	// custom/foo: пресет custom исключён — только ARES_MODEL, без пустого base URL.
	c, env3 := newMenuApp(t)
	dir3 := env3["ARES_HOME"]
	c.runCommand(Command{Name: "model", Arg: "custom/foo"})
	if v, _ := dbValue(t, dir3, "ARES_MODEL"); v != "custom/foo" {
		t.Errorf("ARES_MODEL = %q", v)
	}
	if v, ok := dbValue(t, dir3, "ARES_BASE_URL"); ok {
		t.Errorf("custom/foo записал ARES_BASE_URL = %q", v)
	}
	if c.rt.Config.BaseURL != "http://127.0.0.1:1" {
		t.Errorf("BaseURL = %q", c.rt.Config.BaseURL)
	}

	// deepseek/ — ошибка, настройки не меняются.
	d2, env4 := newMenuApp(t)
	dir4 := env4["ARES_HOME"]
	d2.runCommand(Command{Name: "model", Arg: "deepseek/"})
	if kind, text := lastBlockText(d2); kind != blockError || !strings.Contains(text, "model id is required after deepseek/") {
		t.Errorf("deepseek/: %v %q", kind, text)
	}
	if _, ok := dbValue(t, dir4, "ARES_MODEL"); ok {
		t.Error("deepseek/ не должен писать настройки")
	}

	// custom… в пикере: только ARES_MODEL, без разбора пресета.
	e, env5 := newMenuApp(t)
	dir5 := env5["ARES_HOME"]
	e.runCommand(Command{Name: "model"})
	pickValue(t, e, "custom")
	in := openInputDialog(t, e)
	in.HandleKey(kKind(term.KeyCtrlU))
	typeKeys(in, "deepseek/deepseek-chat")
	e.handleKey(kKind(term.KeyEnter))
	if v, _ := dbValue(t, dir5, "ARES_MODEL"); v != "deepseek/deepseek-chat" {
		t.Errorf("ARES_MODEL = %q", v)
	}
	if v, ok := dbValue(t, dir5, "ARES_PROVIDER"); ok {
		t.Errorf("custom… записал ARES_PROVIDER = %q", v)
	}
	if v, ok := dbValue(t, dir5, "ARES_BASE_URL"); ok {
		t.Errorf("custom… записал ARES_BASE_URL = %q", v)
	}
	if e.rt.Config.BaseURL != "http://127.0.0.1:1" {
		t.Errorf("BaseURL = %q", e.rt.Config.BaseURL)
	}
}

// TestDefaultModelMarkersAndPrefill: модель по умолчанию пресета помечена в
// списках, а ввод «custom…» предзаполнен её значением.
func TestDefaultModelMarkersAndPrefill(t *testing.T) {
	a, _ := newMenuApp(t)
	a.runCommand(Command{Name: "model", Arg: "deepseek/deepseek-flash"})
	a.runCommand(Command{Name: "model"})
	d := openSelectDialog(t, a)
	flashDesc := ""
	for _, it := range d.items {
		if it.Value == "preset/deepseek/deepseek-flash" {
			flashDesc = it.Desc
		}
	}
	if !strings.Contains(flashDesc, "default") || !strings.Contains(flashDesc, "current") {
		t.Errorf("deepseek-flash desc = %q", flashDesc)
	}
	pickValue(t, a, "custom")
	in := openInputDialog(t, a)
	if in.Value() != "deepseek-flash" {
		t.Errorf("/model custom prefill = %q, want deepseek-flash", in.Value())
	}
	a.handleKey(kKind(term.KeyEsc))

	b, _ := newMenuApp(t)
	b.runCommand(Command{Name: "settings"})
	pickValue(t, b, "login")
	pickValue(t, b, "deepseek")
	b.handleKey(kKind(term.KeyEnter)) // ключ: пусто
	b.handleKey(kKind(term.KeyEnter)) // base URL: пресет
	d2 := openSelectDialog(t, b)
	loginDesc := ""
	for _, it := range d2.items {
		if it.Value == "deepseek-flash" {
			loginDesc = it.Desc
		}
	}
	if !strings.Contains(loginDesc, "default") {
		t.Errorf("login default desc = %q", loginDesc)
	}
	pickValue(t, b, "__custom")
	in2 := openInputDialog(t, b)
	if in2.Value() != "deepseek-flash" {
		t.Errorf("/login custom prefill = %q, want deepseek-flash", in2.Value())
	}
	b.handleKey(kKind(term.KeyEsc))
}

// TestLoginOllamaSkipsKeyAndWarnings: ollama без шага ключа; пустой ключ при
// NeedsKey без текущего ключа даёт предупреждение; «https://» без хоста отклоняется.
func TestLoginOllamaSkipsKeyAndNoKeyWarning(t *testing.T) {
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	a.runCommand(Command{Name: "settings"})
	pickValue(t, a, "login")
	pickValue(t, a, "ollama")
	base := openInputDialog(t, a)
	if base.masked {
		t.Error("ollama: шаг ключа не должен открываться")
	}
	if base.Value() != "http://localhost:11434/v1" {
		t.Errorf("base initial = %q", base.Value())
	}
	a.handleKey(kKind(term.KeyEnter))
	d := openSelectDialog(t, a)
	markedDefault := false
	for _, it := range d.items {
		if it.Value == "llama3.2" && strings.Contains(it.Desc, "default") {
			markedDefault = true
		}
	}
	if !markedDefault {
		t.Errorf("нет пометки default у модели по умолчанию: %+v", d.items)
	}
	pickValue(t, a, "llama3.2")
	if title := openSelectDialog(t, a).Title(); title != "Settings" {
		t.Fatalf("после login ожидалось меню настроек, получено %q", title)
	}
	a.handleKey(kKind(term.KeyEsc))
	if a.dlg != nil {
		t.Fatalf("диалог не закрыт: %T", a.dlg)
	}
	if v, _ := dbValue(t, dir, "ARES_PROVIDER"); v != "openai" {
		t.Errorf("ARES_PROVIDER = %q", v)
	}
	if v, _ := dbValue(t, dir, "ARES_BASE_URL"); v != "http://localhost:11434/v1" {
		t.Errorf("ARES_BASE_URL = %q", v)
	}
	if v, _ := dbValue(t, dir, "ARES_MODEL"); v != "llama3.2" {
		t.Errorf("ARES_MODEL = %q", v)
	}
	if _, ok := dbValue(t, dir, "AI_API_KEY"); ok {
		t.Error("ollama не должен писать AI_API_KEY")
	}
	if !strings.Contains(a.status, "Connected: Ollama · llama3.2") || strings.Contains(a.status, "API key not set") {
		t.Errorf("статус = %q", a.status)
	}

	// deepseek: пустой ключ и нет текущего ключа → предупреждение в статусе.
	b, _ := newMenuApp(t)
	b.runCommand(Command{Name: "settings"})
	pickValue(t, b, "login")
	pickValue(t, b, "deepseek")
	b.handleKey(kKind(term.KeyEnter)) // ключ: пусто — оставить
	b.handleKey(kKind(term.KeyEnter)) // base URL: пресет
	pickValue(t, b, "deepseek-chat")
	if !strings.Contains(b.status, "Connected: DeepSeek · deepseek-chat") || !strings.Contains(b.status, "API key not set") {
		t.Errorf("статус = %q", b.status)
	}
	if b.rt.Config.APIKey != "" {
		t.Errorf("APIKey = %q", b.rt.Config.APIKey)
	}

	// «https://» без хоста отклоняется.
	c, _ := newMenuApp(t)
	c.runCommand(Command{Name: "settings"})
	pickValue(t, c, "login")
	pickValue(t, c, "deepseek")
	c.handleKey(kKind(term.KeyEnter)) // ключ: пусто
	base2 := openInputDialog(t, c)
	base2.HandleKey(kKind(term.KeyCtrlU))
	typeKeys(base2, "https://")
	c.handleKey(kKind(term.KeyEnter))
	if kind, text := lastBlockText(c); kind != blockError || !strings.Contains(text, "invalid base URL") {
		t.Errorf("https:// принят: %v %q", kind, text)
	}
	openInputDialog(t, c) // повторный вопрос
	c.handleKey(kKind(term.KeyEsc))
	if title := openSelectDialog(t, c).Title(); title != "Settings" {
		t.Fatalf("Esc в login: ожидалось меню настроек, получено %q", title)
	}
	c.handleKey(kKind(term.KeyEsc))
	if c.dlg != nil {
		t.Fatalf("Esc не закрыл: %T", c.dlg)
	}
}

// TestURLValidationMaskingAndAddError: base URL в настройках валидируется,
// URL в описаниях/ошибках маскируются, addError маскирует URL.
func TestURLValidationMaskingAndAddError(t *testing.T) {
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	credsURL := "https://user:pass@example.test/v1"
	if err := a.rt.PersistSettings(map[string]string{"ARES_BASE_URL": credsURL}, nil); err != nil {
		t.Fatal(err)
	}
	a.runCommand(Command{Name: "settings"})
	item := selectItemByValue(t, a, "baseurl")
	if strings.Contains(item.Desc, "user:pass") || !strings.Contains(item.Desc, "https://***@example.test/v1") {
		t.Errorf("settings base URL desc = %q", item.Desc)
	}
	a.handleKey(kKind(term.KeyEsc))
	a.runCommand(Command{Name: "model"})
	d := openSelectDialog(t, a)
	if len(d.items) == 0 || d.items[0].Value != "current" {
		t.Fatalf("текущая модель не первая: %+v", d.items)
	}
	if strings.Contains(d.items[0].Desc, "user:pass") || !strings.Contains(d.items[0].Desc, "https://***@example.test/v1") {
		t.Errorf("model picker desc = %q", d.items[0].Desc)
	}
	a.handleKey(kKind(term.KeyEsc))

	a.addError(errors.New("request failed: https://user:pass@example.test/x"))
	if kind, text := lastBlockText(a); kind != blockError || strings.Contains(text, "user:pass") ||
		!strings.Contains(text, "https://***@example.test/x") {
		t.Errorf("addError не замаскировал URL: %v %q", kind, text)
	}

	// Неверный URL в /settings: ошибка, меню переоткрыто, настройка не изменена.
	a.runCommand(Command{Name: "settings"})
	pickValue(t, a, "baseurl")
	in := openInputDialog(t, a)
	if in.Value() != "https://***@example.test/v1" {
		t.Errorf("initial base URL display = %q", in.Value())
	}
	in.HandleKey(kKind(term.KeyCtrlU))
	typeKeys(in, "ftp://user:pass@host/x")
	a.handleKey(kKind(term.KeyEnter))
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "invalid base URL") ||
		strings.Contains(text, "user:pass") {
		t.Errorf("ошибка URL = %v %q", kind, text)
	}
	if title := openSelectDialog(t, a).Title(); title != "Settings" {
		t.Errorf("меню не переоткрыто: %q", title)
	}
	if v, ok := dbValue(t, dir, "ARES_BASE_URL"); !ok || v != credsURL {
		t.Errorf("ARES_BASE_URL = %q, %v", v, ok)
	}
	// https:// без хоста — невалиден.
	pickValue(t, a, "baseurl")
	in = openInputDialog(t, a)
	in.HandleKey(kKind(term.KeyCtrlU))
	typeKeys(in, "https://")
	a.handleKey(kKind(term.KeyEnter))
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "invalid base URL") {
		t.Errorf("https:// принят: %v %q", kind, text)
	}
	if v, _ := dbValue(t, dir, "ARES_BASE_URL"); v != credsURL {
		t.Errorf("ARES_BASE_URL изменился: %q", v)
	}
	a.handleKey(kKind(term.KeyEsc))
}

// TestLoginBaseURLMaskedDisplayAndRestore: начальный URL в /login показывается
// маскированным, но неизменный ввод сохраняет исходный URL.
func TestLoginBaseURLMaskedDisplayAndRestore(t *testing.T) {
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	preset := providers.Provider{
		ID: "p", Name: "P", API: "openai", BaseURL: "https://u:p@host/v1",
		DefaultModel: "m", Models: []providers.ModelInfo{{ID: "m"}},
	}
	a.loginBaseStep(loginState{preset: preset}, nil, preset.BaseURL)
	in := openInputDialog(t, a)
	if in.Value() != "https://***@host/v1" {
		t.Errorf("login base display = %q", in.Value())
	}
	a.handleKey(kKind(term.KeyEnter))
	pickValue(t, a, "m")
	if v, ok := dbValue(t, dir, "ARES_BASE_URL"); !ok || v != preset.BaseURL {
		t.Errorf("ARES_BASE_URL = %q, %v; want raw %q", v, ok, preset.BaseURL)
	}
}

// TestNameRedactionAndLimit: /name маскирует секреты, ограничивает 200 рунами,
// пустое имя — ошибка без переименования.
func TestNameRedactionAndLimit(t *testing.T) {
	a, _ := newMenuApp(t)
	t.Setenv("AI_API_KEY", "sk-verysecret-1234")
	store := a.rt.Storage
	s, err := store.CreateSession("Old", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &s
	a.runCommand(Command{Name: "session", Arg: "name " + "Fix sk-verysecret-1234 bug"})
	stored, _ := store.GetSession(s.ID)
	if stored == nil {
		t.Fatal("сессия потеряна")
	}
	if strings.Contains(stored.Title, "sk-verysecret-1234") {
		t.Errorf("секрет в названии: %q", stored.Title)
	}
	if !strings.Contains(stored.Title, "Fix") || !strings.Contains(stored.Title, "bug") {
		t.Errorf("название = %q", stored.Title)
	}
	if a.current.Title != stored.Title {
		t.Errorf("a.current.Title = %q, stored = %q", a.current.Title, stored.Title)
	}
	a.runCommand(Command{Name: "session", Arg: "name " + strings.Repeat("я", 250)})
	stored, _ = store.GetSession(s.ID)
	if stored == nil || len([]rune(stored.Title)) != 200 {
		t.Errorf("длина названия = %d, ожидалось 200", len([]rune(stored.Title)))
	}
	before := stored.Title
	a.runCommand(Command{Name: "session", Arg: "name " + "   "})
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "session title is empty") {
		t.Errorf("пустое имя: %v %q", kind, text)
	}
	stored, _ = store.GetSession(s.ID)
	if stored == nil || stored.Title != before {
		t.Errorf("пустое имя переименовало сессию: %+v", stored)
	}
}

// TestExportEffectiveWorkspaceAndGuards: default workspace — эффективный
// workspace сессии без явного runtime workspace; предки .env-backups/.gitlab
// не блокируют; dataDir защищён.
func TestExportEffectiveWorkspaceAndGuards(t *testing.T) {
	a, _ := newMenuApp(t)
	store := a.rt.Storage
	s, err := store.CreateSession("sess", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	alt := t.TempDir()
	updated, err := store.SetSessionWorkspaces(s.ID, []string{alt})
	if err != nil {
		t.Fatal(err)
	}
	a.current = updated
	a.rt.Tctx.WorkspaceExplicit = false
	a.runCommand(Command{Name: "session", Arg: "export"})
	altPath := filepath.Join(alt, s.ID+".html")
	if _, err := os.Stat(altPath); err != nil {
		t.Errorf("экспорт не в эффективный workspace %s: %v", altPath, err)
	}
	if _, err := os.Stat(filepath.Join(a.rt.Workspace, s.ID+".html")); err == nil {
		t.Error("экспорт ушёл в runtime workspace вместо эффективного")
	}

	// Workspace с предками .env-backups/.gitlab-tools — экспорт разрешён.
	b, _ := newMenuApp(t)
	weird := filepath.Join(t.TempDir(), ".env-backups", ".gitlab-tools", "repo")
	if err := os.MkdirAll(weird, 0o755); err != nil {
		t.Fatal(err)
	}
	b.rt.Workspace = weird
	b.rt.Tctx.WorkspaceExplicit = true
	sb, err := b.rt.Storage.CreateSession("sess2", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	b.current = &sb
	b.runCommand(Command{Name: "session", Arg: "export"})
	if _, err := os.Stat(filepath.Join(weird, sb.ID+".html")); err != nil {
		t.Errorf("экспорт в workspace с .env-backups предком отклонён: %v", err)
	}

	// dataDir внутри workspace защищён.
	c, _ := newMenuApp(t)
	rootWs := t.TempDir()
	dataDir := filepath.Join(rootWs, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	c.rt.Workspace = rootWs
	c.rt.Tctx.WorkspaceExplicit = true
	c.rt.Config.DataDir = dataDir
	sc, err := c.rt.Storage.CreateSession("sess3", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	c.current = &sc
	c.runCommand(Command{Name: "session", Arg: "export " + filepath.Join("data", "out.html")})
	if kind, text := lastBlockText(c); kind != blockError || !strings.Contains(text, "protected") {
		t.Errorf("dataDir не защищён: %v %q", kind, text)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "out.html")); err == nil {
		t.Error("файл в dataDir создан")
	}
}

// createDirLink создаёт symlink (или junction на Windows); если ОС не
// разрешает — t.Skip.
func createDirLink(t *testing.T, target, link string) {
	t.Helper()
	symErr := os.Symlink(target, link)
	if symErr == nil {
		return
	}
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err == nil {
			return
		} else {
			t.Skipf("symlink/junction не создаётся: %v (%s)", symErr, strings.TrimSpace(string(out)))
		}
	}
	t.Skipf("symlink не создаётся: %v", symErr)
}

// TestExportSymlinkGuards: symlink/junction внутри workspace наружу или в .git
// отклоняется без создания файла (t.Skip, если symlink не создаётся).
func TestExportSymlinkGuards(t *testing.T) {
	a, _ := newMenuApp(t)
	ws := a.rt.Workspace
	outside := t.TempDir()
	linkOut := filepath.Join(ws, "out-link")
	createDirLink(t, outside, linkOut)
	gitDir := filepath.Join(ws, ".git")
	if err := os.MkdirAll(gitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	linkGit := filepath.Join(ws, "git-link")
	createDirLink(t, gitDir, linkGit)
	s, err := a.rt.Storage.CreateSession("sess", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &s
	a.runCommand(Command{Name: "session", Arg: "export " + filepath.Join("out-link", "evil.html")})
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "outside") {
		t.Errorf("symlink наружу не отклонён: %v %q", kind, text)
	}
	if _, err := os.Stat(filepath.Join(outside, "evil.html")); err == nil {
		t.Error("файл вне корня создан через symlink")
	}
	a.runCommand(Command{Name: "session", Arg: "export " + filepath.Join("git-link", "config.jsonl")})
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "protected") {
		t.Errorf("symlink в .git не отклонён: %v %q", kind, text)
	}
	if _, err := os.Stat(filepath.Join(gitDir, "config.jsonl")); err == nil {
		t.Error("файл в .git создан через symlink")
	}
}

// TestRoleOverrideWarning: при переопределении в roles.json статус предупреждает
// и показывает эффективное значение роли.
func TestRoleOverrideWarning(t *testing.T) {
	a, env := newMenuApp(t)
	a.runCommand(Command{Name: "model", Arg: "deepseek/deepseek-chat"})
	if strings.Contains(a.status, "primary role override active") {
		t.Errorf("ложное предупреждение: %q", a.status)
	}
	rolesFile := filepath.Join(env["ARES_HOME"], "roles.json")
	rolesJSON := `{"roles":{"orchestrator_smart":{"model":"role-forced-model","reasoning_effort":"low"}}}`
	if err := os.WriteFile(rolesFile, []byte(rolesJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	a.runCommand(Command{Name: "model", Arg: "deepseek/deepseek-flash"})
	if !strings.Contains(a.status, "primary role override active") || !strings.Contains(a.status, "model=role-forced-model") {
		t.Errorf("статус = %q", a.status)
	}
	if a.rt.Config.Model != "deepseek-flash" || a.rt.Roles.PrimaryRole().Model != "role-forced-model" {
		t.Errorf("cfg=%q role=%q", a.rt.Config.Model, a.rt.Roles.PrimaryRole().Model)
	}
	a.runCommand(Command{Name: "thinking", Arg: "high"})
	if !strings.Contains(a.status, "reasoning_effort=low") {
		t.Errorf("статус /thinking = %q", a.status)
	}
}
