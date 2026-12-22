package setup

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/config"
)

func TestIsEmptyDotEnv(t *testing.T) {
	dir := t.TempDir()
	empty, err := IsEmptyDotEnv(dir)
	if err != nil || !empty {
		t.Fatalf("нет файла: empty=%v err=%v", empty, err)
	}
	path := filepath.Join(dir, ".env")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if empty, _ := IsEmptyDotEnv(dir); !empty {
		t.Error("файл размера 0 должен считаться пустым")
	}
	if err := os.WriteFile(path, []byte("# только комментарий\n   \n# ещё\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if empty, _ := IsEmptyDotEnv(dir); !empty {
		t.Error("файл только с комментариями/пробелами должен считаться пустым")
	}
	if err := os.WriteFile(path, []byte("# c\nARES_MODEL=deepseek-flash\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if empty, _ := IsEmptyDotEnv(dir); empty {
		t.Error("файл с KEY=VALUE не пуст")
	}
	if err := os.WriteFile(path, []byte("FOO=\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if empty, _ := IsEmptyDotEnv(dir); empty {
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
	data, err := os.ReadFile(filepath.Join(dir, ".env"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{
		"ARES_PROVIDER=anthropic",
		"ARES_BASE_URL=https://api.anthropic.com",
		"ARES_MODEL=claude-sonnet-4-5",
		"ARES_LANG=ru",
		"AI_API_KEY=sk-ant-secret",
		"ARES_REASONING_EFFORT=high",
		"# API key",
	} {
		if !strings.Contains(text, want) {
			t.Errorf(".env не содержит %q:\n%s", want, text)
		}
	}
	parsed := config.ParseDotEnv(text)
	if parsed["ARES_PROVIDER"] != "anthropic" || parsed["ARES_LANG"] != "ru" || parsed["AI_API_KEY"] != "sk-ant-secret" || parsed["ARES_REASONING_EFFORT"] != "high" {
		t.Errorf("ParseDotEnv = %v", parsed)
	}
	if !strings.Contains(out.String(), "Провайдер LLM") || !strings.Contains(out.String(), "Reasoning effort") {
		t.Errorf("вопросы мастера не напечатаны по-русски: %q", out.String())
	}
	// .env больше не пуст
	if empty, _ := IsEmptyDotEnv(dir); empty {
		t.Error(".env после мастера должен быть не пуст")
	}
}

func TestWizardInteractiveAnthropicEnglishDefault(t *testing.T) {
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
	text := string(mustRead(t, filepath.Join(dir, ".env")))
	if !strings.Contains(text, "ARES_LANG=en") {
		t.Errorf(".env без ARES_LANG=en:\n%s", text)
	}
}

func TestWizardInteractiveOpenAIDefaultsNoKey(t *testing.T) {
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
	text := string(mustRead(t, filepath.Join(dir, ".env")))
	for _, want := range []string{"ARES_PROVIDER=openai", "ARES_BASE_URL=https://api.deepseek.com", "ARES_MODEL=deepseek-flash", "ARES_LANG=en", "# AI_API_KEY=", "# ARES_REASONING_EFFORT="} {
		if !strings.Contains(text, want) {
			t.Errorf(".env не содержит %q:\n%s", want, text)
		}
	}
	parsed := config.ParseDotEnv(text)
	if _, hasKey := parsed["AI_API_KEY"]; hasKey {
		t.Error("пустой ключ не должен писаться как пара")
	}
	if len(parsed) != 4 {
		t.Errorf("пар в .env = %d: %v", len(parsed), parsed)
	}
}

func TestEnsureConfigured(t *testing.T) {
	// неинтерактивно и .env отсутствует → ошибка с подсказкой ares setup
	dir := t.TempDir()
	var out bytes.Buffer
	err := EnsureConfigured(dir, strings.NewReader(""), &out, false)
	if err == nil || !strings.Contains(err.Error(), "ares setup") {
		t.Fatalf("ожидалась ошибка с подсказкой ares setup: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, ".env")); !os.IsNotExist(statErr) {
		t.Error(".env не должен создаваться в неинтерактивном режиме")
	}
	// комментарии-only .env тоже считается пустым
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("# пусто\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := EnsureConfigured(dir, strings.NewReader(""), &out, false); err == nil {
		t.Fatal("комментарии-only .env в неинтерактивном режиме должен давать ошибку")
	}
	// интерактивно → мастер пишет .env
	var buf bytes.Buffer
	// язык Enter (en), провайдер 1, base, model, ключ, effort
	if err := EnsureConfigured(dir, strings.NewReader("\n1\n\n\n\n\n"), &buf, true); err != nil {
		t.Fatalf("интерактивный мастер: %v", err)
	}
	if empty, _ := IsEmptyDotEnv(dir); empty {
		t.Error(".env должен быть заполнен мастером")
	}

	// существующий непустой .env мастер не триггерит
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
	text := string(mustRead(t, filepath.Join(dir, ".env")))
	for _, want := range []string{"# мой комментарий", "FOO=bar", "OTHER_VAR=1", "ARES_PROVIDER=openai", "ARES_BASE_URL=http://localhost:11434/v1", "ARES_MODEL=llama3", "ARES_REASONING_EFFORT=low"} {
		if !strings.Contains(text, want) {
			t.Errorf(".env не содержит %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "old-model") {
		t.Errorf("старое значение ARES_MODEL не обновлено:\n%s", text)
	}
	if strings.Count(text, "ARES_MODEL=") != 1 {
		t.Errorf("ARES_MODEL продублирован:\n%s", text)
	}
	if len(out.String()) != 0 {
		t.Errorf("неинтерактивный setup не должен ничего спрашивать: %q", out.String())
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
	text := string(mustRead(t, filepath.Join(dir3, ".env")))
	if !strings.Contains(text, "AI_API_KEY=sk-flag-key") || !strings.Contains(text, "ARES_REASONING_EFFORT=medium") {
		t.Errorf(".env = %s", text)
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
	text := string(mustRead(t, filepath.Join(dir, ".env")))
	if !strings.Contains(text, "FOO=bar") || !strings.Contains(text, "AI_API_KEY=keep-me") {
		t.Errorf(".env = %s", text)
	}
}

func TestRunValidationErrors(t *testing.T) {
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
	if _, err := os.Stat(filepath.Join(dir, ".env")); !os.IsNotExist(err) {
		t.Error(".env не должен создаваться при ошибке валидации")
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
	text := string(mustRead(t, filepath.Join(dir, ".env")))
	for _, forbidden := range []string{"old-secret-key", "ARES_REASONING_EFFORT=high"} {
		if strings.Contains(text, forbidden) {
			t.Errorf("старое значение %q осталось в .env:\n%s", forbidden, text)
		}
	}
	for _, want := range []string{"FOO=bar", "ARES_BASE_URL=https://custom.example", "ARES_MODEL=custom-model", "AI_API_KEY=", "ARES_REASONING_EFFORT="} {
		if !strings.Contains(text, want) {
			t.Errorf(".env не содержит %q:\n%s", want, text)
		}
	}
	parsed := config.ParseDotEnv(text)
	cfg := config.LoadConfig(parsed, dir)
	if cfg.APIKey != "" {
		t.Errorf("LoadConfig.APIKey = %q, want пусто", cfg.APIKey)
	}
	if cfg.ReasoningEffort != "" {
		t.Errorf("LoadConfig.ReasoningEffort = %q, want пусто", cfg.ReasoningEffort)
	}
	if parsed["ARES_BASE_URL"] != "https://custom.example" || parsed["ARES_MODEL"] != "custom-model" {
		t.Errorf("прочие значения затёрты: %v", parsed)
	}
}

func TestClearAPIKeyAlsoClearsAlias(t *testing.T) {
	// .env только с ARES_API_KEY и с обоими ключами: очистка убирает оба значения,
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
		text := string(mustRead(t, filepath.Join(dir, ".env")))
		for _, forbidden := range []string{"legacy-secret", "old-secret"} {
			if strings.Contains(text, forbidden) {
				t.Errorf("старый ключ %q остался в .env:\n%s", forbidden, text)
			}
		}
		if !strings.Contains(text, "FOO=bar") {
			t.Errorf("чужая строка потеряна:\n%s", text)
		}
		parsed := config.ParseDotEnv(text)
		if cfg := config.LoadConfig(parsed, dir); cfg.APIKey != "" {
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
	text := string(mustRead(t, filepath.Join(dir, ".env")))
	if strings.Contains(text, "legacy-secret") {
		t.Errorf("старый алиас не обновлён:\n%s", text)
	}
	if !strings.Contains(text, "FOO=bar") {
		t.Errorf("чужая строка потеряна:\n%s", text)
	}
	parsed := config.ParseDotEnv(text)
	if cfg := config.LoadConfig(parsed, dir); cfg.APIKey != "sk-new-key" {
		t.Errorf("LoadConfig.APIKey = %q, want sk-new-key", cfg.APIKey)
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
	text := string(mustRead(t, filepath.Join(dir, ".env")))
	for _, forbidden := range []string{"keep-me", "alias-secret"} {
		if strings.Contains(text, forbidden) {
			t.Errorf("старый ключ %q остался в .env:\n%s", forbidden, text)
		}
	}
	if !strings.Contains(text, "FOO=bar") {
		t.Errorf("чужая строка потеряна:\n%s", text)
	}
	if parsed := config.ParseDotEnv(text); config.LoadConfig(parsed, dir).APIKey != "" {
		t.Errorf("LoadConfig.APIKey не пуст:\n%s", text)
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
	text := string(mustRead(t, filepath.Join(dir, ".env")))
	if !strings.Contains(text, "AI_API_KEY=keep-me") || !strings.Contains(text, "FOO=bar") {
		t.Errorf("ключ/чужие строки потеряны:\n%s", text)
	}
	if strings.Contains(text, "ARES_REASONING_EFFORT=high") || !strings.Contains(text, "ARES_REASONING_EFFORT=") {
		t.Errorf("effort не очищен:\n%s", text)
	}
	if parsed := config.ParseDotEnv(text); parsed["ARES_REASONING_EFFORT"] != "" {
		t.Errorf("ARES_REASONING_EFFORT = %q, want пусто", parsed["ARES_REASONING_EFFORT"])
	}
}

func TestInvalidLangFlagAndUnknownEnvFallback(t *testing.T) {
	dir := t.TempDir()
	var out bytes.Buffer
	if _, err := Run(dir, nil, &out, false, Options{Lang: "fr"}); err == nil || !strings.Contains(err.Error(), "language") {
		t.Errorf("некорректный --lang fr должен быть ошибкой: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".env")); !os.IsNotExist(err) {
		t.Error(".env не должен создаваться при ошибке языка")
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

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("чтение %s: %v", path, err)
	}
	return data
}
