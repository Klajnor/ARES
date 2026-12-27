package app

import (
	"os"
	"path/filepath"
	"testing"

	"ares/internal/config"
	"ares/internal/security"
	"ares/internal/settings"
)

func keyEnvTestOptions(t *testing.T, settingsDir string, env map[string]string) Options {
	t.Helper()
	root := t.TempDir()
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if env == nil {
		env = map[string]string{}
	}
	env["ARES_LANG"] = "en"
	env["ARES_DATA_DIR"] = filepath.Join(t.TempDir(), "data")
	return Options{RootDir: root, Workspace: ws, SettingsDir: settingsDir, Env: env}
}

func openCodeGoEnv(extra map[string]string) map[string]string {
	env := map[string]string{
		"ARES_PROVIDER":    "openai",
		"ARES_BASE_URL":    "https://opencode.ai/inference/go/openai/v1",
		"ARES_MODEL":       "kimi-k3",
		"OPENCODE_API_KEY": "oc_sk_test",
	}
	for k, v := range extra {
		env[k] = v
	}
	return env
}

func TestKeyEnvResolvesOpenCodeGo(t *testing.T) {
	settingsDir := t.TempDir()
	rt, err := New(keyEnvTestOptions(t, settingsDir, openCodeGoEnv(nil)))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer rt.Close()
	if rt.Config.APIKey != "oc_sk_test" {
		t.Errorf("Config.APIKey = %q, want oc_sk_test", rt.Config.APIKey)
	}
	if p := rt.Roles.PrimaryRole(); p == nil || p.APIKey != "oc_sk_test" {
		t.Errorf("PrimaryRole = %+v, want APIKey oc_sk_test", p)
	}
	if _, ok := dbSettingsValue(t, settingsDir, "AI_API_KEY"); ok {
		t.Error("New must not persist AI_API_KEY to settings DB")
	}
}

func TestKeyEnvExplicitAIAPIKeyWins(t *testing.T) {
	settingsDir := t.TempDir()
	rt, err := New(keyEnvTestOptions(t, settingsDir, openCodeGoEnv(map[string]string{"AI_API_KEY": "sk-explicit"})))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer rt.Close()
	if rt.Config.APIKey != "sk-explicit" {
		t.Errorf("Config.APIKey = %q, want sk-explicit", rt.Config.APIKey)
	}
	if p := rt.Roles.PrimaryRole(); p == nil || p.APIKey != "sk-explicit" {
		t.Errorf("PrimaryRole = %+v, want APIKey sk-explicit", p)
	}
}

func TestKeyEnvProviderMismatchLeavesKeyEmpty(t *testing.T) {
	settingsDir := t.TempDir()
	env := openCodeGoEnv(map[string]string{"ARES_BASE_URL": "https://api.deepseek.com"})
	rt, err := New(keyEnvTestOptions(t, settingsDir, env))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer rt.Close()
	if rt.Config.APIKey != "" {
		t.Errorf("Config.APIKey = %q, want empty for non-matching provider", rt.Config.APIKey)
	}
	if p := rt.Roles.PrimaryRole(); p == nil || p.APIKey != "" {
		t.Errorf("PrimaryRole = %+v, want empty APIKey", p)
	}
}

func TestKeyEnvModelsJSONCustomProvider(t *testing.T) {
	settingsDir := t.TempDir()
	modelsJSON := `{"providers":{"acme":{"baseUrl":"https://acme.example/v1","keyEnv":"MY_PROVIDER_KEY"}}}`
	if err := os.WriteFile(filepath.Join(settingsDir, "models.json"), []byte(modelsJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{
		"ARES_PROVIDER":   "openai",
		"ARES_BASE_URL":   "https://acme.example/v1",
		"ARES_MODEL":      "a1",
		"MY_PROVIDER_KEY": "acme-secret",
	}
	rt, err := New(keyEnvTestOptions(t, settingsDir, env))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer rt.Close()
	if rt.Config.APIKey != "acme-secret" {
		t.Errorf("Config.APIKey = %q, want acme-secret", rt.Config.APIKey)
	}
	if p := rt.Roles.PrimaryRole(); p == nil || p.APIKey != "acme-secret" {
		t.Errorf("PrimaryRole = %+v, want APIKey acme-secret", p)
	}
}

func TestKeyEnvSurvivesPersistSettings(t *testing.T) {
	t.Setenv("AI_API_KEY", "")
	t.Setenv("ARES_API_KEY", "")
	t.Setenv("OPENCODE_API_KEY", "oc_sk_test")
	settingsDir := t.TempDir()
	rt, err := New(keyEnvTestOptions(t, settingsDir, openCodeGoEnv(nil)))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer rt.Close()
	if rt.Config.APIKey != "oc_sk_test" {
		t.Fatalf("initial Config.APIKey = %q, want oc_sk_test", rt.Config.APIKey)
	}
	updates := map[string]string{
		"ARES_PROVIDER": "openai",
		"ARES_BASE_URL": "https://opencode.ai/inference/go/openai/v1",
		"ARES_MODEL":    "other-model",
	}
	if err := rt.PersistSettings(updates, nil); err != nil {
		t.Fatalf("PersistSettings: %v", err)
	}
	if rt.Config.APIKey != "oc_sk_test" || rt.Config.Model != "other-model" {
		t.Errorf("after PersistSettings: APIKey=%q Model=%q", rt.Config.APIKey, rt.Config.Model)
	}
	if p := rt.Roles.PrimaryRole(); p == nil || p.APIKey != "oc_sk_test" {
		t.Errorf("PrimaryRole after PersistSettings = %+v, want APIKey oc_sk_test", p)
	}
	if v, ok := dbSettingsValue(t, settingsDir, "ARES_MODEL"); !ok || v != "other-model" {
		t.Errorf("DB ARES_MODEL = %q, %v", v, ok)
	}
	if v, ok := dbSettingsValue(t, settingsDir, "AI_API_KEY"); ok {
		t.Errorf("DB AI_API_KEY persisted: %q", v)
	}
}

func TestKeyEnvRegisteredForRedaction(t *testing.T) {
	// Ключ приходит только через env-карту приложения (не через окружение процесса),
	// поэтому Redact замаскирует его лишь при регистрации через RegisterSecret.
	t.Setenv("OPENCODE_API_KEY", "")
	const secret = "oc_sk_registered_for_redact_5d8a1f"
	settingsDir := t.TempDir()
	rt, err := New(keyEnvTestOptions(t, settingsDir, openCodeGoEnv(map[string]string{"OPENCODE_API_KEY": secret})))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer rt.Close()
	if got := security.Redact("key=" + secret); got != "key=***" {
		t.Errorf("KeyEnv не зарегистрирован для Redact: %q", got)
	}
}

// TestKeyEnvListResolvesStandardProviderKeys: стандартные env-ключи пресетов (KeyEnv + KeyEnvs)
// резолвятся в ключ роли без сохранённого ключа в БД, регистрируются для Redact и дают has_api_key.
func TestKeyEnvListResolvesStandardProviderKeys(t *testing.T) {
	cases := []struct {
		name, provider, baseURL, model, envKey string
	}{
		{"deepseek", "openai", "https://api.deepseek.com", "deepseek-flash", "DEEPSEEK_API_KEY"},
		{"openai", "openai", "https://api.openai.com/v1", "gpt-4o-mini", "OPENAI_API_KEY"},
		{"anthropic", "anthropic", "https://api.anthropic.com", "claude-sonnet-4-5", "ANTHROPIC_API_KEY"},
		{"openrouter", "openai", "https://openrouter.ai/api/v1", "openai/gpt-4o-mini", "OPENROUTER_API_KEY"},
		{"google gemini", "openai", "https://generativelanguage.googleapis.com/v1beta/openai", "gemini-2.5-flash", "GEMINI_API_KEY"},
		{"google alt", "openai", "https://generativelanguage.googleapis.com/v1beta/openai", "gemini-2.5-flash", "GOOGLE_API_KEY"},
		{"groq", "openai", "https://api.groq.com/openai/v1", "llama-3.3-70b-versatile", "GROQ_API_KEY"},
		{"mistral", "openai", "https://api.mistral.ai/v1", "mistral-large-latest", "MISTRAL_API_KEY"},
		{"xai", "openai", "https://api.x.ai/v1", "grok-3", "XAI_API_KEY"},
		{"zai zhipu", "openai", "https://api.z.ai/api/paas/v4", "glm-5.4", "ZHIPU_API_KEY"},
		{"zai alt", "openai", "https://api.z.ai/api/paas/v4", "glm-5.4", "ZAI_API_KEY"},
		{"minimax", "anthropic", "https://api.minimax.io/anthropic/v1", "MiniMax-M4", "MINIMAX_API_KEY"},
		{"minimax-cn alt", "anthropic", "https://api.minimax.cn/anthropic/v1", "MiniMax-M4", "MINIMAX_CN_API_KEY"},
		{"kimi", "openai", "https://api.kimi.ai/coding/v1", "k3.2-flash", "KIMI_API_KEY"},
		{"cerebras", "openai", "https://api.cerebras.ai/v1", "inkling-2-small", "CEREBRAS_API_KEY"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Процессное окружение не должно влиять: ключ приходит только через env-карту.
			t.Setenv("AI_API_KEY", "")
			t.Setenv("ARES_API_KEY", "")
			t.Setenv(tc.envKey, "")
			settingsDir := t.TempDir()
			const secret = "sk-resolved-from-keyenv-123456"
			env := map[string]string{
				"ARES_LANG":     "en",
				"ARES_PROVIDER": tc.provider,
				"ARES_BASE_URL": tc.baseURL,
				"ARES_MODEL":    tc.model,
				tc.envKey:       secret,
			}
			rt, err := New(keyEnvTestOptions(t, settingsDir, env))
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			defer rt.Close()
			if rt.Config.APIKey != secret {
				t.Errorf("Config.APIKey = %q, want %q", rt.Config.APIKey, secret)
			}
			if p := rt.Roles.PrimaryRole(); p == nil || p.APIKey != secret {
				t.Errorf("PrimaryRole APIKey = %+v, want %q", p, secret)
			}
			if got := security.Redact("k=" + secret); got != "k=***" {
				t.Errorf("ключ из KeyEnvList не зарегистрирован для Redact: %q", got)
			}
			if !HasProviderAPIKey(&rt.Config, env, settingsDir) {
				t.Error("HasProviderAPIKey = false, want true")
			}
			if _, ok := dbSettingsValue(t, settingsDir, "AI_API_KEY"); ok {
				t.Error("New must not persist AI_API_KEY to settings DB")
			}
		})
	}
}

// TestKeyEnvListOrdering: KeyEnv приоритетнее KeyEnvs (GEMINI_API_KEY раньше GOOGLE_API_KEY).
func TestKeyEnvListOrdering(t *testing.T) {
	t.Setenv("AI_API_KEY", "")
	t.Setenv("ARES_API_KEY", "")
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_API_KEY", "")
	settingsDir := t.TempDir()
	env := map[string]string{
		"ARES_LANG":      "en",
		"ARES_PROVIDER":  "openai",
		"ARES_BASE_URL":  "https://generativelanguage.googleapis.com/v1beta/openai",
		"ARES_MODEL":     "gemini-2.5-flash",
		"GEMINI_API_KEY": "gemini-first-secret-123",
		"GOOGLE_API_KEY": "google-second-secret-456",
	}
	rt, err := New(keyEnvTestOptions(t, settingsDir, env))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer rt.Close()
	if rt.Config.APIKey != "gemini-first-secret-123" {
		t.Errorf("Config.APIKey = %q, want GEMINI_API_KEY (первый в KeyEnvList)", rt.Config.APIKey)
	}
}

func dbSettingsValue(t *testing.T, settingsDir, key string) (string, bool) {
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
