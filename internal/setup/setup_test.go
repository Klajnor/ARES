package setup

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/app"
	"ares/internal/config"
	"ares/internal/settings"
)

// dbValues читает все строки таблицы settings из тестовой базы настроек.
func dbValues(t *testing.T, dir string) map[string]string {
	t.Helper()
	db, err := settings.Open(config.SettingsDBPath(dir))
	if err != nil {
		t.Fatalf("открыть базу настроек: %v", err)
	}
	defer db.Close()
	all, err := db.All()
	if err != nil {
		t.Fatalf("прочитать базу настроек: %v", err)
	}
	return all
}

// activeStoredKey возвращает активный ключ provider_keys провайдера в базе настроек.
func activeStoredKey(t *testing.T, dir, provider string) (secret, name string, ok bool) {
	t.Helper()
	db, err := settings.Open(config.SettingsDBPath(dir))
	if err != nil {
		t.Fatalf("открыть базу настроек: %v", err)
	}
	defer db.Close()
	secret, name, ok, err = db.ActiveProviderKey(provider)
	if err != nil {
		t.Fatalf("ActiveProviderKey(%s): %v", provider, err)
	}
	return secret, name, ok
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("чтение %s: %v", path, err)
	}
	return data
}

func assertNoDotEnv(t *testing.T, dir string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(dir, ".env")); !os.IsNotExist(err) {
		t.Errorf("setup не должен создавать .env: err=%v", err)
	}
}

func TestCorruptSettingsDB(t *testing.T) {
	dir := t.TempDir()
	garbage := []byte("not a sqlite database")
	if err := os.WriteFile(config.SettingsDBPath(dir), garbage, 0o600); err != nil {
		t.Fatal(err)
	}
	if empty, err := IsEmptySettings(dir); err == nil {
		t.Errorf("IsEmptySettings: ожидалась ошибка, получено empty=%v", empty)
	}
	if _, err := readExisting(dir); err == nil {
		t.Error("readExisting: ожидалась ошибка")
	}
	if err := EnsureConfigured(dir, strings.NewReader(""), &bytes.Buffer{}, false); err == nil {
		t.Error("EnsureConfigured: ожидалась ошибка")
	}
	if _, err := Run(dir, nil, &bytes.Buffer{}, false, Options{Yes: true}); err == nil {
		t.Error("Run: ожидалась ошибка (битая база не должна перезаписываться)")
	}
	// Битый файл не затёрт и не пересоздан.
	if data := mustRead(t, config.SettingsDBPath(dir)); string(data) != string(garbage) {
		t.Errorf("битая база изменена: %q", data)
	}
}

func TestIsEmptySettings(t *testing.T) {
	dir := t.TempDir()
	empty, err := IsEmptySettings(dir)
	if err != nil || !empty {
		t.Fatalf("нет базы и .env: empty=%v err=%v", empty, err)
	}
	// Строки в базе → настройки не пусты, даже если .env пуст/отсутствует.
	db, err := settings.Open(config.SettingsDBPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Set("ARES_MODEL", "m"); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	if empty, _ := IsEmptySettings(dir); empty {
		t.Error("непустая база настроек должна считаться настроенной")
	}

	// Пустая база + legacy .env.
	legacyDir := t.TempDir()
	path := filepath.Join(legacyDir, ".env")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if empty, _ := IsEmptySettings(legacyDir); !empty {
		t.Error("файл размера 0 должен считаться пустым")
	}
	if err := os.WriteFile(path, []byte("# только комментарий\n   \n# ещё\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if empty, _ := IsEmptySettings(legacyDir); !empty {
		t.Error("файл только с комментариями/пробелами должен считаться пустым")
	}
	if err := os.WriteFile(path, []byte("# c\nARES_MODEL=deepseek-flash\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if empty, _ := IsEmptySettings(legacyDir); empty {
		t.Error("legacy .env с KEY=VALUE не пуст")
	}
	if err := os.WriteFile(path, []byte("FOO=\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if empty, _ := IsEmptySettings(legacyDir); empty {
		t.Error("пара KEY= (пустое значение) — уже не пустой файл")
	}
}

func TestWizardInteractiveAnthropicRussian(t *testing.T) {
	dir := t.TempDir()
	// язык ru → дальше вопросы по-русски; провайдер 2 (Anthropic), base/model по умолчанию, ключ, effort high
	in := strings.NewReader("ru\n2\n\n\nsk-ant-secret\nhigh\n")
	var out bytes.Buffer
	answers, err := Run(dir, in, &out, true, Options{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if answers.Lang != "ru" || answers.Provider != "anthropic" || answers.BaseURL != "https://api.anthropic.com" || answers.Model != "claude-sonnet-4-5" || answers.APIKey != "sk-ant-secret" || answers.ReasoningEffort != "high" {
		t.Fatalf("answers = %+v", answers)
	}
	values := dbValues(t, dir)
	for key, want := range map[string]string{
		"ARES_PROVIDER":         "anthropic",
		"ARES_BASE_URL":         "https://api.anthropic.com",
		"ARES_MODEL":            "claude-sonnet-4-5",
		"ARES_LANG":             "ru",
		"ARES_REASONING_EFFORT": "high",
	} {
		if values[key] != want {
			t.Errorf("база[%s] = %q, want %q", key, values[key], want)
		}
	}
	for _, k := range []string{"AI_API_KEY", "ARES_API_KEY"} {
		if _, ok := values[k]; ok {
			t.Errorf("legacy %s не должен писаться в settings: %v", k, values)
		}
	}
	if secret, name, ok := activeStoredKey(t, dir, "anthropic"); !ok || name != "default" || secret != "sk-ant-secret" {
		t.Errorf("ActiveProviderKey(anthropic) = %q/%q/%v", secret, name, ok)
	}
	if !strings.Contains(out.String(), "Провайдер LLM") || !strings.Contains(out.String(), "Reasoning effort") {
		t.Errorf("вопросы мастера не напечатаны по-русски: %q", out.String())
	}
	assertNoDotEnv(t, dir)
	// база больше не пуста
	if empty, _ := IsEmptySettings(dir); empty {
		t.Error("база настроек после мастера должна быть не пуста")
	}
}

func TestWizardInteractiveAnthropicEnglishDefault(t *testing.T) {
	t.Setenv("ARES_LANG", "en") // язык по умолчанию берётся из ARES_LANG окружения процесса
	dir := t.TempDir()
	// язык Enter → en (default); провайдер 2, base/model по умолчанию, ключ, effort
	in := strings.NewReader("\n2\n\n\nsk-ant-secret\nhigh\n")
	var out bytes.Buffer
	answers, err := Run(dir, in, &out, true, Options{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if answers.Lang != "en" || answers.Provider != "anthropic" || answers.Model != "claude-sonnet-4-5" || answers.APIKey != "sk-ant-secret" {
		t.Fatalf("answers = %+v", answers)
	}
	if !strings.Contains(out.String(), "LLM provider") || !strings.Contains(out.String(), "Model (") {
		t.Errorf("вопросы мастера не на английском (default en): %q", out.String())
	}
	if values := dbValues(t, dir); values["ARES_LANG"] != "en" {
		t.Errorf("ARES_LANG в базе = %q, want en", values["ARES_LANG"])
	}
}

func TestWizardInteractiveOpenAIDefaultsNoKey(t *testing.T) {
	t.Setenv("ARES_LANG", "en") // язык по умолчанию берётся из ARES_LANG окружения процесса
	dir := t.TempDir()
	// 6 Enter: язык (en), провайдер (1), base, model, ключ (без ключа), effort (не задан)
	in := strings.NewReader("\n\n\n\n\n\n")
	var out bytes.Buffer
	answers, err := Run(dir, in, &out, true, Options{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if answers.Lang != "en" || answers.Provider != "openai" || answers.BaseURL != "https://api.deepseek.com" || answers.Model != "deepseek-flash" || answers.APIKey != "" || answers.ReasoningEffort != "" {
		t.Fatalf("answers = %+v", answers)
	}
	values := dbValues(t, dir)
	for key, want := range map[string]string{
		"ARES_PROVIDER": "openai",
		"ARES_BASE_URL": "https://api.deepseek.com",
		"ARES_MODEL":    "deepseek-flash",
		"ARES_LANG":     "en",
	} {
		if values[key] != want {
			t.Errorf("база[%s] = %q, want %q", key, values[key], want)
		}
	}
	if _, hasKey := values["AI_API_KEY"]; hasKey {
		t.Error("пустой ключ не должен писаться в базу")
	}
	if values["ARES_REASONING_EFFORT"] != "" {
		t.Errorf("незаданный effort должен быть пустым: %q", values["ARES_REASONING_EFFORT"])
	}
	if len(values) != 4 && len(values) != 5 {
		t.Errorf("строк в базе = %d: %v", len(values), values)
	}
	assertNoDotEnv(t, dir)
}

func TestEnsureConfigured(t *testing.T) {
	// неинтерактивно и настроек нет → ошибка с подсказкой ares setup
	dir := t.TempDir()
	var out bytes.Buffer
	err := EnsureConfigured(dir, strings.NewReader(""), &out, false)
	if err == nil || !strings.Contains(err.Error(), "ares setup") {
		t.Fatalf("ожидалась ошибка с подсказкой ares setup: %v", err)
	}
	assertNoDotEnv(t, dir)
	if _, statErr := os.Stat(config.SettingsDBPath(dir)); !os.IsNotExist(statErr) {
		t.Error("база настроек не должна создаваться в неинтерактивном режиме")
	}
	// комментарии-only legacy .env тоже считается пустым
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("# пусто\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := EnsureConfigured(dir, strings.NewReader(""), &out, false); err == nil {
		t.Fatal("комментарии-only .env в неинтерактивном режиме должен давать ошибку")
	}
	// интерактивно → мастер пишет в базу
	var buf bytes.Buffer
	// язык Enter (en), провайдер 1, base, model, ключ, effort
	if err := EnsureConfigured(dir, strings.NewReader("\n1\n\n\n\n\n"), &buf, true); err != nil {
		t.Fatalf("интерактивный мастер: %v", err)
	}
	if empty, _ := IsEmptySettings(dir); empty {
		t.Error("база настроек должна быть заполнена мастером")
	}
	if values := dbValues(t, dir); values["ARES_PROVIDER"] != "openai" {
		t.Errorf("база после мастера = %v", values)
	}

	// существующий непустой legacy .env: мастер не триггерится (оба режима), .env не меняется,
	// пары импортируются в пустую базу.
	dir2 := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir2, ".env"), []byte("ARES_MODEL=m\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out2 bytes.Buffer
	if err := EnsureConfigured(dir2, strings.NewReader("2\n"), &out2, true); err != nil {
		t.Fatalf("существующий .env: %v", err)
	}
	if out2.Len() != 0 {
		t.Errorf("мастер не должен задавать вопросов при непустом .env: %q", out2.String())
	}
	if string(mustRead(t, filepath.Join(dir2, ".env"))) != "ARES_MODEL=m\n" {
		t.Error("существующий .env не должен изменяться")
	}
	if values := dbValues(t, dir2); values["ARES_MODEL"] != "m" {
		t.Errorf("legacy .env не импортирован в базу: %v", values)
	}

	// legacy .env с парами проходит и в неинтерактивном режиме (импорт в базу).
	dir3 := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir3, ".env"), []byte("FOO=bar\nARES_MODEL=m2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := EnsureConfigured(dir3, strings.NewReader(""), &out, false); err != nil {
		t.Fatalf("legacy .env в неинтерактивном режиме: %v", err)
	}
	if values := dbValues(t, dir3); values["FOO"] != "bar" || values["ARES_MODEL"] != "m2" {
		t.Errorf("импорт legacy .env = %v", values)
	}
}

func TestRunNonInteractiveFlagsAndPreserveExisting(t *testing.T) {
	dir := t.TempDir()
	existing := "# мой комментарий\nFOO=bar\nARES_MODEL=old-model\nOTHER_VAR=1\n"
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(existing), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	answers, err := Run(dir, nil, &out, false, Options{
		Provider:           "openai",
		BaseURL:            "http://localhost:11434/v1",
		Model:              "llama3",
		HasAPIKey:          true,
		APIKey:             "",
		HasReasoningEffort: true,
		ReasoningEffort:    "low",
		Yes:                true,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if answers.Provider != "openai" || answers.BaseURL != "http://localhost:11434/v1" || answers.Model != "llama3" || answers.ReasoningEffort != "low" {
		t.Fatalf("answers = %+v", answers)
	}
	values := dbValues(t, dir)
	for key, want := range map[string]string{
		"FOO":                   "bar",
		"OTHER_VAR":             "1",
		"ARES_PROVIDER":         "openai",
		"ARES_BASE_URL":         "http://localhost:11434/v1",
		"ARES_MODEL":            "llama3",
		"ARES_REASONING_EFFORT": "low",
	} {
		if values[key] != want {
			t.Errorf("база[%s] = %q, want %q (%v)", key, values[key], want, values)
		}
	}
	if strings.Contains(values["ARES_MODEL"], "old-model") {
		t.Errorf("старое значение ARES_MODEL не обновлено: %v", values)
	}
	if len(out.String()) != 0 {
		t.Errorf("неинтерактивный setup не должен ничего спрашивать: %q", out.String())
	}
	if string(mustRead(t, filepath.Join(dir, ".env"))) != existing {
		t.Error("legacy .env не должен изменяться")
	}
}

func TestRunNonInteractiveDefaults(t *testing.T) {
	dir := t.TempDir()
	var out bytes.Buffer
	answers, err := Run(dir, nil, &out, false, Options{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if answers.Provider != "openai" || answers.BaseURL != "https://api.deepseek.com" || answers.Model != "deepseek-flash" {
		t.Fatalf("defaults = %+v", answers)
	}
	if values := dbValues(t, dir); values["ARES_PROVIDER"] != "openai" || values["ARES_MODEL"] != "deepseek-flash" {
		t.Errorf("база = %v", values)
	}
	// anthropic флагом без base/model → дефолты anthropic
	dir2 := t.TempDir()
	answers, err = Run(dir2, nil, &out, false, Options{Provider: "anthropic"})
	if err != nil {
		t.Fatalf("Run anthropic: %v", err)
	}
	if answers.Provider != "anthropic" || answers.BaseURL != "https://api.anthropic.com" || answers.Model != "claude-sonnet-4-5" {
		t.Fatalf("anthropic defaults = %+v", answers)
	}
	// api-key и reasoning флагами
	dir3 := t.TempDir()
	answers, err = Run(dir3, nil, &out, false, Options{Provider: "openai", HasAPIKey: true, APIKey: "sk-flag-key", HasReasoningEffort: true, ReasoningEffort: "medium"})
	if err != nil {
		t.Fatal(err)
	}
	if answers.APIKey != "sk-flag-key" || answers.ReasoningEffort != "medium" {
		t.Errorf("answers = %+v", answers)
	}
	values := dbValues(t, dir3)
	if _, ok := values["AI_API_KEY"]; ok {
		t.Errorf("AI_API_KEY не должен писаться в settings: %v", values)
	}
	if values["ARES_REASONING_EFFORT"] != "medium" {
		t.Errorf("база = %v", values)
	}
	if secret, name, ok := activeStoredKey(t, dir3, "deepseek"); !ok || name != "default" || secret != "sk-flag-key" {
		t.Errorf("ActiveProviderKey(deepseek) = %q/%q/%v", secret, name, ok)
	}
}

func TestRunInteractiveExistingKeepsKey(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("FOO=bar\nAI_API_KEY=keep-me\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// язык/провайдер/url/модель/ключ/effort — всё Enter
	var out bytes.Buffer
	answers, err := Run(dir, strings.NewReader("\n\n\n\n\n\n"), &out, true, Options{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if answers.APIKey != "keep-me" {
		t.Errorf("существующий ключ потерян: %+v", answers)
	}
	values := dbValues(t, dir)
	if values["FOO"] != "bar" {
		t.Errorf("база = %v", values)
	}
	if _, ok := values["AI_API_KEY"]; ok {
		t.Errorf("legacy AI_API_KEY не должен оставаться в settings: %v", values)
	}
	if secret, name, ok := activeStoredKey(t, dir, "deepseek"); !ok || name != "default" || secret != "keep-me" {
		t.Errorf("ActiveProviderKey(deepseek) = %q/%q/%v", secret, name, ok)
	}
}

// TestRunWritesDBPreservesUnrelatedRows: обновление и очистка ключей в уже существующей базе
// не трогают чужие строки; очистка ключа удаляет оба алиаса AI_API_KEY/ARES_API_KEY.
func TestRunWritesDBPreservesUnrelatedRows(t *testing.T) {
	dir := t.TempDir()
	db, err := settings.Open(config.SettingsDBPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetMany(map[string]string{
		"FOO":           "bar",
		"AI_API_KEY":    "old-secret",
		"ARES_API_KEY":  "legacy-secret",
		"ARES_MODEL":    "old-model",
		"ARES_BASE_URL": "https://custom.example",
	}); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	var out bytes.Buffer
	answers, err := Run(dir, nil, &out, false, Options{HasAPIKey: true, APIKey: "sk-new", HasReasoningEffort: true, ReasoningEffort: "high", Yes: true})
	if err != nil {
		t.Fatalf("Run set: %v", err)
	}
	if answers.APIKey != "sk-new" {
		t.Fatalf("answers = %+v", answers)
	}
	values := dbValues(t, dir)
	if values["FOO"] != "bar" || values["ARES_MODEL"] != "old-model" || values["ARES_BASE_URL"] != "https://custom.example" || values["ARES_REASONING_EFFORT"] != "high" {
		t.Errorf("база после установки ключа = %v", values)
	}
	for _, k := range []string{"AI_API_KEY", "ARES_API_KEY"} {
		if _, ok := values[k]; ok {
			t.Errorf("legacy %s должен быть удалён: %v", k, values)
		}
	}
	if secret, name, ok := activeStoredKey(t, dir, "custom"); !ok || name != "default" || secret != "sk-new" {
		t.Errorf("ActiveProviderKey(custom) = %q/%q/%v", secret, name, ok)
	}

	// Очистка ключа удаляет сохранённый ключ и legacy-строки, чужие строки остаются.
	if _, err := Run(dir, nil, &out, false, Options{HasAPIKey: true, APIKey: "", Yes: true}); err != nil {
		t.Fatalf("Run clear: %v", err)
	}
	values = dbValues(t, dir)
	if _, _, ok := activeStoredKey(t, dir, "custom"); ok {
		t.Error("ключ custom не удалён при очистке")
	}
	if _, ok := values["AI_API_KEY"]; ok {
		t.Errorf("AI_API_KEY не удалён: %v", values)
	}
	if _, ok := values["ARES_API_KEY"]; ok {
		t.Errorf("ARES_API_KEY не удалён: %v", values)
	}
	if values["FOO"] != "bar" || values["ARES_MODEL"] != "old-model" {
		t.Errorf("чужие строки потеряны: %v", values)
	}
	if cfg := config.LoadConfig(values, dir); cfg.APIKey != "" {
		t.Errorf("LoadConfig.APIKey = %q, want пусто", cfg.APIKey)
	}
}

func TestRunValidationErrors(t *testing.T) {
	t.Setenv("ARES_LANG", "en") // язык по умолчанию берётся из ARES_LANG окружения процесса
	dir := t.TempDir()
	var out bytes.Buffer
	if _, err := Run(dir, nil, &out, false, Options{Provider: "gemini"}); err == nil || !strings.Contains(err.Error(), "provider") {
		t.Errorf("некорректный провайдер (en): %v", err)
	}
	t.Setenv("ARES_LANG", "ru")
	if _, err := Run(dir, nil, &out, false, Options{Provider: "gemini"}); err == nil || !strings.Contains(err.Error(), "провайдер") {
		t.Errorf("некорректный провайдер (ru): %v", err)
	}
	t.Setenv("ARES_LANG", "")
	if _, err := Run(dir, nil, &out, false, Options{HasReasoningEffort: true, ReasoningEffort: "extreme"}); err == nil || !strings.Contains(err.Error(), "reasoning") {
		t.Errorf("некорректный reasoning: %v", err)
	}
	for _, level := range []string{"minimal", "xhigh", "max"} {
		d := t.TempDir()
		if _, err := Run(d, nil, &out, false, Options{HasReasoningEffort: true, ReasoningEffort: level, Yes: true}); err != nil {
			t.Errorf("reasoning %q должен приниматься: %v", level, err)
		}
	}
	assertNoDotEnv(t, dir)
	if _, err := os.Stat(config.SettingsDBPath(dir)); !os.IsNotExist(err) {
		t.Error("база настроек не должна создаваться при ошибке валидации")
	}
}

func TestClearExistingKeyAndEffort(t *testing.T) {
	dir := t.TempDir()
	existing := "FOO=bar\nARES_PROVIDER=openai\nARES_BASE_URL=https://custom.example\nARES_MODEL=custom-model\nAI_API_KEY=old-secret-key\nARES_REASONING_EFFORT=high\n"
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(existing), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	answers, err := Run(dir, nil, &out, false, Options{
		HasAPIKey:          true,
		APIKey:             "",
		HasReasoningEffort: true,
		ReasoningEffort:    "",
		Yes:                true,
	})
	if err != nil {
		t.Fatalf("Run clear: %v", err)
	}
	if answers.APIKey != "" || !answers.ClearAPIKey || answers.ReasoningEffort != "" || !answers.ClearReasoningEffort {
		t.Fatalf("answers = %+v", answers)
	}
	values := dbValues(t, dir)
	for _, key := range []string{"AI_API_KEY", "ARES_API_KEY"} {
		if _, ok := values[key]; ok {
			t.Errorf("ключ %s не удалён из базы: %v", key, values)
		}
	}
	if strings.Contains(values["ARES_REASONING_EFFORT"], "high") {
		t.Errorf("старый effort остался: %v", values)
	}
	for key, want := range map[string]string{
		"FOO":                   "bar",
		"ARES_BASE_URL":         "https://custom.example",
		"ARES_MODEL":            "custom-model",
		"ARES_REASONING_EFFORT": "",
	} {
		if values[key] != want {
			t.Errorf("база[%s] = %q, want %q (%v)", key, values[key], want, values)
		}
	}
	cfg := config.LoadConfig(values, dir)
	if cfg.APIKey != "" {
		t.Errorf("LoadConfig.APIKey = %q, want пусто", cfg.APIKey)
	}
	if cfg.ReasoningEffort != "" {
		t.Errorf("LoadConfig.ReasoningEffort = %q, want пусто", cfg.ReasoningEffort)
	}
}

func TestClearAPIKeyAlsoClearsAlias(t *testing.T) {
	// legacy .env только с ARES_API_KEY и с обоими ключами: очистка убирает оба значения,
	// иначе config.LoadConfig вернёт старый ключ через fallback.
	for _, existing := range []string{
		"FOO=bar\nARES_API_KEY=legacy-secret\n",
		"FOO=bar\nAI_API_KEY=old-secret\nARES_API_KEY=legacy-secret\n",
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(existing), 0o600); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		answers, err := Run(dir, nil, &out, false, Options{HasAPIKey: true, APIKey: "", Yes: true})
		if err != nil {
			t.Fatalf("Run clear: %v", err)
		}
		if answers.APIKey != "" || !answers.ClearAPIKey {
			t.Fatalf("answers = %+v", answers)
		}
		values := dbValues(t, dir)
		for _, key := range []string{"AI_API_KEY", "ARES_API_KEY"} {
			if _, ok := values[key]; ok {
				t.Errorf("старый ключ %s остался в базе: %v", key, values)
			}
		}
		if values["FOO"] != "bar" {
			t.Errorf("чужая строка потеряна: %v", values)
		}
		if cfg := config.LoadConfig(values, dir); cfg.APIKey != "" {
			t.Errorf("LoadConfig.APIKey = %q, want пусто (сводка «not set» должна совпадать с фактом)", cfg.APIKey)
		}
	}
}

func TestSetAPIKeyUpdatesAlias(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("FOO=bar\nARES_API_KEY=legacy-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	answers, err := Run(dir, nil, &out, false, Options{HasAPIKey: true, APIKey: "sk-new-key", Yes: true})
	if err != nil {
		t.Fatalf("Run set: %v", err)
	}
	if answers.APIKey != "sk-new-key" {
		t.Fatalf("answers = %+v", answers)
	}
	values := dbValues(t, dir)
	for _, k := range []string{"AI_API_KEY", "ARES_API_KEY"} {
		if _, ok := values[k]; ok {
			t.Errorf("legacy %s должен быть удалён: %v", k, values)
		}
	}
	if values["FOO"] != "bar" {
		t.Errorf("чужая строка потеряна: %v", values)
	}
	if secret, name, ok := activeStoredKey(t, dir, "deepseek"); !ok || name != "default" || secret != "sk-new-key" {
		t.Errorf("ActiveProviderKey(deepseek) = %q/%q/%v", secret, name, ok)
	}
}

func TestInteractiveDashClearsKey(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("FOO=bar\nAI_API_KEY=keep-me\nARES_API_KEY=alias-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	// язык/провайдер/base/model — Enter, ключ — "-" (явная очистка), effort — Enter
	answers, err := Run(dir, strings.NewReader("\n\n\n\n-\n\n"), &out, true, Options{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if answers.APIKey != "" || !answers.ClearAPIKey {
		t.Fatalf("ключ должен очиститься: %+v", answers)
	}
	values := dbValues(t, dir)
	for _, key := range []string{"AI_API_KEY", "ARES_API_KEY"} {
		if _, ok := values[key]; ok {
			t.Errorf("старый ключ %s остался в базе: %v", key, values)
		}
	}
	if values["FOO"] != "bar" {
		t.Errorf("чужая строка потеряна: %v", values)
	}
	if cfg := config.LoadConfig(values, dir); cfg.APIKey != "" {
		t.Errorf("LoadConfig.APIKey не пуст: %q", cfg.APIKey)
	}
}

func TestInteractiveEnterOnEffortClearsExisting(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("FOO=bar\nAI_API_KEY=keep-me\nARES_REASONING_EFFORT=high\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	// язык/provider/base/model/key — Enter (ключ остаётся), effort — Enter (очистка)
	answers, err := Run(dir, strings.NewReader("\n\n\n\n\n\n"), &out, true, Options{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if answers.APIKey != "keep-me" {
		t.Errorf("ключ должен сохраниться: %+v", answers)
	}
	if answers.ReasoningEffort != "" || !answers.ClearReasoningEffort {
		t.Errorf("effort должен очищаться по Enter: %+v", answers)
	}
	values := dbValues(t, dir)
	if values["FOO"] != "bar" {
		t.Errorf("чужие строки потеряны: %v", values)
	}
	if _, ok := values["AI_API_KEY"]; ok {
		t.Errorf("legacy AI_API_KEY не должен оставаться в settings: %v", values)
	}
	if secret, name, ok := activeStoredKey(t, dir, "deepseek"); !ok || name != "default" || secret != "keep-me" {
		t.Errorf("ActiveProviderKey(deepseek) = %q/%q/%v", secret, name, ok)
	}
	if values["ARES_REASONING_EFFORT"] != "" {
		t.Errorf("ARES_REASONING_EFFORT = %q, want пусто", values["ARES_REASONING_EFFORT"])
	}
}

func TestInvalidLangFlagAndUnknownEnvFallback(t *testing.T) {
	t.Setenv("ARES_LANG", "en") // язык по умолчанию берётся из ARES_LANG окружения процесса
	dir := t.TempDir()
	var out bytes.Buffer
	if _, err := Run(dir, nil, &out, false, Options{Lang: "fr"}); err == nil || !strings.Contains(err.Error(), "language") {
		t.Errorf("некорректный --lang fr должен быть ошибкой: %v", err)
	}
	assertNoDotEnv(t, dir)
	if _, err := os.Stat(config.SettingsDBPath(dir)); !os.IsNotExist(err) {
		t.Error("база настроек не должна создаваться при ошибке языка")
	}
	// неизвестный ARES_LANG из env по-прежнему → en
	t.Setenv("ARES_LANG", "fr")
	answers, err := Run(dir, nil, &out, false, Options{Yes: true})
	if err != nil {
		t.Fatalf("ARES_LANG=fr из env не должен ломать setup: %v", err)
	}
	if answers.Lang != "en" {
		t.Errorf("неизвестный ARES_LANG из env должен давать en, получено %q", answers.Lang)
	}
	t.Setenv("ARES_LANG", "")
}

func TestImportLegacyDotEnvSkippedWhenProviderKeysExist(t *testing.T) {
	dir := t.TempDir()
	db, err := settings.Open(config.SettingsDBPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.AddProviderKey("deepseek", "main", "sk-stored-only-1234"); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	_ = db.Close()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("FOO=bar\nARES_MODEL=legacy\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := importLegacyDotEnv(dir); err != nil {
		t.Fatalf("importLegacyDotEnv: %v", err)
	}
	if values := dbValues(t, dir); len(values) != 0 {
		t.Errorf("legacy .env must not be imported when provider_keys exist: %v", values)
	}
	// EnsureConfigured тоже не импортирует .env при наличии provider_keys.
	var out bytes.Buffer
	if err := EnsureConfigured(dir, strings.NewReader(""), &out, false); err != nil {
		t.Fatalf("EnsureConfigured: %v", err)
	}
	if values := dbValues(t, dir); len(values) != 0 {
		t.Errorf("EnsureConfigured imported legacy .env over provider_keys: %v", values)
	}
}

func TestSetupCustomBaseURLKeyResolvesInRuntime(t *testing.T) {
	dir := t.TempDir()
	var out bytes.Buffer
	answers, err := Run(dir, nil, &out, false, Options{
		Provider:  "openai",
		BaseURL:   "https://proxy.example/v1",
		Model:     "custom-model",
		HasAPIKey: true,
		APIKey:    "sk-custom-setup-4321",
		Yes:       true,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if answers.APIKey != "sk-custom-setup-4321" {
		t.Fatalf("answers = %+v", answers)
	}
	if secret, name, ok := activeStoredKey(t, dir, "custom"); !ok || name != "default" || secret != "sk-custom-setup-4321" {
		t.Fatalf("ActiveProviderKey(custom) = %q/%q/%v", secret, name, ok)
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ws := t.TempDir()
	env := map[string]string{
		"ARES_LANG":     "en",
		"ARES_DATA_DIR": filepath.Join(t.TempDir(), "data"),
		"ARES_PROVIDER": "openai",
		"ARES_BASE_URL": "https://proxy.example/v1",
		"ARES_MODEL":    "custom-model",
	}
	rt, err := app.New(app.Options{RootDir: root, Workspace: ws, SettingsDir: dir, Env: env})
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	defer rt.Close()
	if rt.Config.APIKey != "sk-custom-setup-4321" {
		t.Errorf("rt.Config.APIKey = %q, want custom stored key", rt.Config.APIKey)
	}
	if p := rt.Roles.PrimaryRole(); p == nil || p.APIKey != "sk-custom-setup-4321" {
		t.Errorf("PrimaryRole = %+v, want custom stored key", p)
	}
}
