package app

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/config"
	"ares/internal/security"
	"ares/internal/settings"
)

func isolateProviderEnv(t *testing.T) {
	t.Helper()
	isolateProcessEnv(t,
		"AI_API_KEY", "ARES_API_KEY", "OPENCODE_API_KEY",
		"ARES_PROVIDER", "ARES_BASE_URL", "ARES_MODEL", "ARES_LANG",
		"ARES_DATA_DIR", "ARES_REASONING_EFFORT", "ARES_ROLES_FILE", "ARES_AGENTS_FILE",
		"ARES_ORCHESTRATOR_API_KEY", "ARES_ORCHESTRATOR_SMART_API_KEY", "ARES_WORKER_API_KEY",
		"ARES_REVIEWER_API_KEY", "ARES_VERY_SMART_API_KEY",
	)
}

func addStoredKey(t *testing.T, settingsDir, provider, name, secret string, active bool) {
	t.Helper()
	db, err := settings.Open(config.SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatalf("settings.Open: %v", err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.AddProviderKey(provider, name, secret); err != nil {
		t.Fatalf("AddProviderKey(%s, %s): %v", provider, name, err)
	}
	if active {
		if err := db.SetActiveProviderKey(provider, name); err != nil {
			t.Fatalf("SetActiveProviderKey(%s, %s): %v", provider, name, err)
		}
	}
}

func deepseekEnv(extra map[string]string) map[string]string {
	env := map[string]string{
		"ARES_PROVIDER": "openai",
		"ARES_BASE_URL": "https://api.deepseek.com",
		"ARES_MODEL":    "deepseek-chat",
	}
	for k, v := range extra {
		env[k] = v
	}
	return env
}

func TestStoredProviderKeyResolvedForMatchedPreset(t *testing.T) {
	isolateProviderEnv(t)
	settingsDir := t.TempDir()
	addStoredKey(t, settingsDir, "deepseek", "main", "sk-stored-deepseek-1234", false)
	rt, err := New(keyEnvTestOptions(t, settingsDir, deepseekEnv(nil)))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer rt.Close()
	if rt.Config.APIKey != "sk-stored-deepseek-1234" {
		t.Errorf("Config.APIKey = %q, want stored key", rt.Config.APIKey)
	}
	if p := rt.Roles.PrimaryRole(); p == nil || p.APIKey != "sk-stored-deepseek-1234" {
		t.Errorf("PrimaryRole = %+v, want stored key", p)
	}
}

func TestExplicitEnvKeyWinsOverStoredProviderKey(t *testing.T) {
	isolateProviderEnv(t)
	settingsDir := t.TempDir()
	addStoredKey(t, settingsDir, "deepseek", "main", "sk-stored-deepseek-1234", false)
	rt, err := New(keyEnvTestOptions(t, settingsDir, deepseekEnv(map[string]string{"AI_API_KEY": "sk-explicit-env"})))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer rt.Close()
	if rt.Config.APIKey != "sk-explicit-env" {
		t.Errorf("Config.APIKey = %q, want explicit env", rt.Config.APIKey)
	}
	if p := rt.Roles.PrimaryRole(); p == nil || p.APIKey != "sk-explicit-env" {
		t.Errorf("PrimaryRole = %+v, want explicit env", p)
	}
}

func TestProviderKeyEnvFallbackOnlyWithoutStoredKey(t *testing.T) {
	isolateProviderEnv(t)
	env := openCodeGoEnv(nil)
	settingsDir := t.TempDir()
	rt, err := New(keyEnvTestOptions(t, settingsDir, env))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if rt.Config.APIKey != "oc_sk_test" {
		t.Errorf("Config.APIKey = %q, want KeyEnv fallback", rt.Config.APIKey)
	}
	rt.Close()

	addStoredKey(t, settingsDir, "opencode-go", "main", "oc_sk_stored_9999", false)
	rt, err = New(keyEnvTestOptions(t, settingsDir, openCodeGoEnv(nil)))
	if err != nil {
		t.Fatalf("New(stored): %v", err)
	}
	defer rt.Close()
	if rt.Config.APIKey != "oc_sk_stored_9999" {
		t.Errorf("Config.APIKey = %q, want stored key over KeyEnv", rt.Config.APIKey)
	}
	if p := rt.Roles.PrimaryRole(); p == nil || p.APIKey != "oc_sk_stored_9999" {
		t.Errorf("PrimaryRole = %+v, want stored key", p)
	}
}

func TestRoleProviderOverrideUsesItsStoredKey(t *testing.T) {
	isolateProviderEnv(t)
	settingsDir := t.TempDir()
	rolesJSON := `{"roles":{"reviewer":{"provider":"anthropic","base_url":"https://api.anthropic.com"}}}`
	if err := os.WriteFile(filepath.Join(settingsDir, "roles.json"), []byte(rolesJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	addStoredKey(t, settingsDir, "deepseek", "main", "sk-deepseek-stored", false)
	addStoredKey(t, settingsDir, "anthropic", "main", "sk-anthropic-stored", false)

	// Без явного глобального env-ключа каждая роль берёт сохранённый ключ своего провайдера.
	rt, err := New(keyEnvTestOptions(t, settingsDir, deepseekEnv(nil)))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer rt.Close()
	if rt.Config.APIKey != "sk-deepseek-stored" {
		t.Errorf("Config.APIKey = %q, want deepseek stored", rt.Config.APIKey)
	}
	if p := rt.Roles.PrimaryRole(); p == nil || p.APIKey != "sk-deepseek-stored" {
		t.Errorf("PrimaryRole = %+v, want deepseek stored", p)
	}
	reviewer := rt.Roles.Role("reviewer")
	if reviewer == nil || reviewer.APIKey != "sk-anthropic-stored" {
		t.Errorf("reviewer = %+v, want anthropic stored key", reviewer)
	}

	// Явный глобальный AI_API_KEY важнее сохранённого ключа даже при override провайдера ролью.
	rt2, err := New(keyEnvTestOptions(t, settingsDir, deepseekEnv(map[string]string{"AI_API_KEY": "sk-global-explicit"})))
	if err != nil {
		t.Fatalf("New(explicit global): %v", err)
	}
	defer rt2.Close()
	if rt2.Config.APIKey != "sk-global-explicit" {
		t.Errorf("Config.APIKey = %q, want global explicit", rt2.Config.APIKey)
	}
	if reviewer := rt2.Roles.Role("reviewer"); reviewer == nil || reviewer.APIKey != "sk-global-explicit" {
		t.Errorf("reviewer with explicit global = %+v, want sk-global-explicit", reviewer)
	}

	// Явный ключ роли (ARES_REVIEWER_API_KEY) сильнее и глобального, и сохранённого.
	rt3, err := New(keyEnvTestOptions(t, settingsDir, deepseekEnv(map[string]string{
		"AI_API_KEY":            "sk-global-explicit",
		"ARES_REVIEWER_API_KEY": "sk-role-env",
	})))
	if err != nil {
		t.Fatalf("New(role env): %v", err)
	}
	defer rt3.Close()
	if reviewer := rt3.Roles.Role("reviewer"); reviewer == nil || reviewer.APIKey != "sk-role-env" {
		t.Errorf("reviewer with explicit env = %+v, want sk-role-env", reviewer)
	}
}

func TestMigrationCustomEndpointResolvesInNew(t *testing.T) {
	isolateProviderEnv(t)
	settingsDir := t.TempDir()
	db, err := settings.Open(config.SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetMany(map[string]string{
		"AI_API_KEY":    "sk-legacy-custom-7777",
		"ARES_PROVIDER": "openai",
		"ARES_BASE_URL": "https://proxy.example/v1",
	}); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	if err := config.LoadSettings(settingsDir, ""); err != nil {
		t.Fatalf("LoadSettings: %v", err)
	}
	if _, ok := os.LookupEnv("AI_API_KEY"); ok {
		t.Fatal("AI_API_KEY must not be exported to process env after migration")
	}
	db, err = settings.Open(config.SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatal(err)
	}
	secret, name, ok, err := db.ActiveProviderKey("custom")
	_ = db.Close()
	if err != nil || !ok || name != "default" || secret != "sk-legacy-custom-7777" {
		t.Fatalf("migrated custom key = %q/%q/%v/%v", secret, name, ok, err)
	}

	env := deepseekEnv(map[string]string{"ARES_BASE_URL": "https://proxy.example/v1"})
	rt, err := New(keyEnvTestOptions(t, settingsDir, env))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer rt.Close()
	if rt.Config.APIKey != "sk-legacy-custom-7777" {
		t.Errorf("Config.APIKey = %q, want custom stored key", rt.Config.APIKey)
	}
	if p := rt.Roles.PrimaryRole(); p == nil || p.APIKey != "sk-legacy-custom-7777" {
		t.Errorf("PrimaryRole = %+v, want custom stored key", p)
	}
}

func TestRoleOverrideCustomEndpointUsesCustomStoredKey(t *testing.T) {
	isolateProviderEnv(t)
	settingsDir := t.TempDir()
	rolesJSON := `{"roles":{"reviewer":{"provider":"openai","base_url":"https://role-proxy.example/v1"}}}`
	if err := os.WriteFile(filepath.Join(settingsDir, "roles.json"), []byte(rolesJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	addStoredKey(t, settingsDir, "custom", "main", "sk-custom-role-8888", false)
	rt, err := New(keyEnvTestOptions(t, settingsDir, deepseekEnv(nil)))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer rt.Close()
	if rt.Config.APIKey != "" {
		t.Errorf("Config.APIKey = %q, want empty (no deepseek key)", rt.Config.APIKey)
	}
	reviewer := rt.Roles.Role("reviewer")
	if reviewer == nil || reviewer.APIKey != "sk-custom-role-8888" {
		t.Errorf("reviewer = %+v, want custom stored key", reviewer)
	}
}

func TestStoredProviderKeyRegisteredForRedaction(t *testing.T) {
	isolateProviderEnv(t)
	settingsDir := t.TempDir()
	secret := "sk-redact-stored-31337"
	addStoredKey(t, settingsDir, "deepseek", "main", secret, false)
	rt, err := New(keyEnvTestOptions(t, settingsDir, deepseekEnv(nil)))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer rt.Close()
	if rt.Config.APIKey != secret {
		t.Fatalf("Config.APIKey = %q, want stored secret", rt.Config.APIKey)
	}
	got := security.Redact("found key " + secret + " in output")
	if strings.Contains(got, secret) || !strings.Contains(got, "***") {
		t.Errorf("Redact = %q, stored key must be masked", got)
	}
}

func TestHasProviderAPIKey(t *testing.T) {
	isolateProviderEnv(t)
	settingsDir := t.TempDir()
	cfg := &config.Config{Provider: "openai", BaseURL: "https://api.deepseek.com"}
	if HasProviderAPIKey(cfg, map[string]string{}, settingsDir) {
		t.Error("no key: want false")
	}
	if _, err := os.Stat(config.SettingsDBPath(settingsDir)); !os.IsNotExist(err) {
		t.Errorf("HasProviderAPIKey must not create ares.db: err=%v", err)
	}
	explicit := &config.Config{Provider: "openai", BaseURL: "https://api.deepseek.com", APIKey: "sk-explicit"}
	if !HasProviderAPIKey(explicit, map[string]string{}, settingsDir) {
		t.Error("explicit cfg.APIKey: want true")
	}
	addStoredKey(t, settingsDir, "deepseek", "main", "sk-stored-doctor-4444", false)
	if !HasProviderAPIKey(cfg, map[string]string{}, settingsDir) {
		t.Error("stored deepseek key: want true")
	}
	custom := &config.Config{Provider: "openai", BaseURL: "https://proxy.example/v1"}
	if HasProviderAPIKey(custom, map[string]string{}, settingsDir) {
		t.Error("stored deepseek key must not count for custom endpoint")
	}
	addStoredKey(t, settingsDir, "custom", "main", "sk-custom-doctor-5555", false)
	if !HasProviderAPIKey(custom, map[string]string{}, settingsDir) {
		t.Error("stored custom key: want true")
	}
	oc := &config.Config{Provider: "openai", BaseURL: "https://opencode.ai/inference/go/openai/v1"}
	if HasProviderAPIKey(oc, map[string]string{"OPENCODE_API_KEY": "oc_sk_env"}, settingsDir) != true {
		t.Error("KeyEnv fallback: want true")
	}
}

func TestMigrationEndToEndLoadSettingsThenNew(t *testing.T) {
	isolateProviderEnv(t)
	settingsDir := t.TempDir()
	db, err := settings.Open(config.SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetMany(map[string]string{
		"AI_API_KEY":    "sk-legacy-migrated-5555",
		"ARES_PROVIDER": "openai",
		"ARES_BASE_URL": "https://api.deepseek.com",
	}); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	if err := config.LoadSettings(settingsDir, ""); err != nil {
		t.Fatalf("LoadSettings: %v", err)
	}
	if _, ok := os.LookupEnv("AI_API_KEY"); ok {
		t.Fatal("AI_API_KEY must not be exported to process env after migration")
	}
	db, err = settings.Open(config.SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatal(err)
	}
	secret, name, ok, err := db.ActiveProviderKey("deepseek")
	_ = db.Close()
	if err != nil || !ok || name != "default" || secret != "sk-legacy-migrated-5555" {
		t.Fatalf("migrated key = %q/%q/%v/%v", secret, name, ok, err)
	}

	rt, err := New(keyEnvTestOptions(t, settingsDir, deepseekEnv(nil)))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer rt.Close()
	if rt.Config.APIKey != "sk-legacy-migrated-5555" {
		t.Errorf("Config.APIKey = %q, want migrated key", rt.Config.APIKey)
	}
	if p := rt.Roles.PrimaryRole(); p == nil || p.APIKey != "sk-legacy-migrated-5555" {
		t.Errorf("PrimaryRole = %+v, want migrated key", p)
	}
}

func TestPersistSettingsAndRefreshReresolveProviderKeys(t *testing.T) {
	isolateProviderEnv(t)
	settingsDir := t.TempDir()
	addStoredKey(t, settingsDir, "deepseek", "main", "sk-deepseek-1111", false)
	rt, err := New(keyEnvTestOptions(t, settingsDir, deepseekEnv(nil)))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer rt.Close()
	if rt.Config.APIKey != "sk-deepseek-1111" {
		t.Fatalf("initial Config.APIKey = %q", rt.Config.APIKey)
	}

	// Change the stored key directly in the DB and refresh.
	db, err := settings.Open(config.SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpdateProviderKey("deepseek", "main", "sk-deepseek-2222"); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	_ = db.Close()
	if err := rt.RefreshProviderKeys(); err != nil {
		t.Fatalf("RefreshProviderKeys: %v", err)
	}
	if rt.Config.APIKey != "sk-deepseek-2222" {
		t.Errorf("after Refresh Config.APIKey = %q", rt.Config.APIKey)
	}
	if p := rt.Roles.PrimaryRole(); p == nil || p.APIKey != "sk-deepseek-2222" {
		t.Errorf("after Refresh PrimaryRole = %+v", p)
	}

	// PersistSettings(nil, nil) also re-resolves stored provider keys.
	db, err = settings.Open(config.SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.AddProviderKey("deepseek", "second", "sk-deepseek-3333"); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	if err := db.SetActiveProviderKey("deepseek", "second"); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	_ = db.Close()
	if err := rt.PersistSettings(nil, nil); err != nil {
		t.Fatalf("PersistSettings(nil, nil): %v", err)
	}
	if rt.Config.APIKey != "sk-deepseek-3333" {
		t.Errorf("after Persist Config.APIKey = %q", rt.Config.APIKey)
	}
	if p := rt.Roles.PrimaryRole(); p == nil || p.APIKey != "sk-deepseek-3333" {
		t.Errorf("after Persist PrimaryRole = %+v", p)
	}
}

func tamperStoredKey(t *testing.T, settingsDir, provider, name string) string {
	t.Helper()
	dbPath := config.SettingsDBPath(settingsDir)
	raw, err := sql.Open("sqlite", filepath.ToSlash(dbPath))
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer raw.Close()
	const bogus = "v1:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	if _, err := raw.Exec(`UPDATE provider_keys SET key_enc = ? WHERE provider = ? AND name = ?`, bogus, provider, name); err != nil {
		t.Fatalf("tamper key_enc: %v", err)
	}
	return bogus
}

func TestStoredProviderKeyDecryptFailureSurfacesError(t *testing.T) {
	isolateProviderEnv(t)
	t.Setenv("ARES_LANG", "en")
	settingsDir := t.TempDir()
	addStoredKey(t, settingsDir, "deepseek", "main", "sk-decrypt-secret-4242", false)
	bogus := tamperStoredKey(t, settingsDir, "deepseek", "main")
	if _, err := New(keyEnvTestOptions(t, settingsDir, deepseekEnv(nil))); err == nil {
		t.Fatal("New must fail when stored active key cannot be decrypted")
	} else {
		msg := err.Error()
		if !strings.Contains(msg, "deepseek") || !strings.Contains(msg, "main") {
			t.Errorf("error must mention provider and key name: %v", err)
		}
		if !strings.Contains(msg, "cannot decrypt") {
			t.Errorf("error must explain decrypt failure: %v", err)
		}
		if strings.Contains(msg, bogus) || strings.Contains(msg, "sk-decrypt-secret-4242") {
			t.Errorf("error leaks ciphertext/secret: %v", err)
		}
	}

	// PersistSettings surfaces the same failure and keeps previous Config/Roles.
	settingsDir2 := t.TempDir()
	addStoredKey(t, settingsDir2, "deepseek", "main", "sk-good-key-1111", false)
	rt, err := New(keyEnvTestOptions(t, settingsDir2, deepseekEnv(nil)))
	if err != nil {
		t.Fatalf("New(settingsDir2): %v", err)
	}
	defer rt.Close()
	cfgBefore := rt.Config
	tamperStoredKey(t, settingsDir2, "deepseek", "main")
	if err := rt.PersistSettings(nil, nil); err == nil {
		t.Fatal("PersistSettings must fail when stored active key cannot be decrypted")
	} else if strings.Contains(err.Error(), "v1:AAAA") {
		t.Errorf("error leaks ciphertext: %v", err)
	}
	if rt.Config.APIKey != cfgBefore.APIKey {
		t.Errorf("Config.APIKey changed after failed PersistSettings: %q -> %q", cfgBefore.APIKey, rt.Config.APIKey)
	}
}
