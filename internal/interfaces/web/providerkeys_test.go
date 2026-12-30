package web

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/config"
	"ares/internal/settings"
)

func testProviderHasKey(t *testing.T, body map[string]any, id string) bool {
	t.Helper()
	provs, _ := body["providers"].([]any)
	for _, item := range provs {
		p, _ := item.(map[string]any)
		if p["id"] == id {
			has, _ := p["has_key"].(bool)
			return has
		}
	}
	t.Fatalf("provider %q not found in settings response", id)
	return false
}

// TestSettingsStoredProviderKeysAndPostAPIKey: has_key учитывает provider_keys
// без env; POST api_key сохраняет/обновляет/очищает ключи в provider_keys,
// не пишет AI_API_KEY и не раскрывает секрет в ответе/настройках.
func TestSettingsStoredProviderKeysAndPostAPIKey(t *testing.T) {
	env, srv := newSettingsServer(t)
	dir := env.rt.SettingsDir

	_, body := doJSON(t, http.MethodGet, srv.URL+"/api/settings", nil)
	if testProviderHasKey(t, body, "deepseek") {
		t.Fatal("deepseek has_key must be false before any key")
	}

	// Ключ только в provider_keys (без env) → has_key true, секрет не отдаётся.
	db, err := settings.Open(config.SettingsDBPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.AddProviderKey("deepseek", "main", "sk-stored-web-1234"); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	_, body = doJSON(t, http.MethodGet, srv.URL+"/api/settings", nil)
	if !testProviderHasKey(t, body, "deepseek") {
		t.Error("deepseek has_key must be true with stored provider_keys")
	}
	if s := fmt.Sprint(body); strings.Contains(s, "sk-stored-web-1234") || strings.Contains(s, `"api_key"`) {
		t.Errorf("settings response leaks key: %v", body)
	}

	// POST preset + api_key: default ключ сохранён и активен, legacy-строки нет.
	resp, body := doJSON(t, http.MethodPost, srv.URL+"/api/settings", map[string]any{
		"preset": "deepseek", "model": "deepseek-chat", "api_key": "sk-posted-5678",
	})
	if resp.StatusCode != 200 {
		t.Fatalf("POST api_key = %d %v", resp.StatusCode, body)
	}
	if s := fmt.Sprint(body); strings.Contains(s, "sk-posted-5678") || strings.Contains(s, `"api_key"`) {
		t.Errorf("POST response leaks key: %v", body)
	}
	if !testProviderHasKey(t, body, "deepseek") {
		t.Error("deepseek has_key (POST) = false")
	}
	db, err = settings.Open(config.SettingsDBPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	secret, name, ok, err := db.ActiveProviderKey("deepseek")
	_ = db.Close()
	if err != nil || !ok || name != "default" || secret != "sk-posted-5678" {
		t.Fatalf("active key after POST = %q/%q/%v/%v", secret, name, ok, err)
	}
	if env.rt.Config.APIKey != "sk-posted-5678" {
		t.Errorf("rt.Config.APIKey = %q, want stored key", env.rt.Config.APIKey)
	}
	for _, k := range []string{"AI_API_KEY", "ARES_API_KEY"} {
		if v, ok := settingsDBValue(t, dir, k); ok {
			t.Errorf("%s must not be persisted: %q", k, v)
		}
	}

	// Обновление существующего default (без дубликата), плюс чистка legacy-строк.
	db, err = settings.Open(config.SettingsDBPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Set("AI_API_KEY", "legacy-old"); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	resp, body = doJSON(t, http.MethodPost, srv.URL+"/api/settings", map[string]any{"api_key": "sk-updated-9999"})
	if resp.StatusCode != 200 {
		t.Fatalf("POST update api_key = %d %v", resp.StatusCode, body)
	}
	db, err = settings.Open(config.SettingsDBPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	secret, name, ok, err = db.ActiveProviderKey("deepseek")
	keys, listErr := db.ListProviderKeys("deepseek")
	_ = db.Close()
	if err != nil || !ok || name != "default" || secret != "sk-updated-9999" {
		t.Fatalf("active key after update = %q/%q/%v/%v", secret, name, ok, err)
	}
	if listErr != nil || len(keys) != 2 {
		t.Errorf("deepseek keys after update = %d, %v; want 2 (main + default)", len(keys), listErr)
	}
	if env.rt.Config.APIKey != "sk-updated-9999" {
		t.Errorf("rt.Config.APIKey after update = %q", env.rt.Config.APIKey)
	}
	if v, ok := settingsDBValue(t, dir, "AI_API_KEY"); ok {
		t.Errorf("legacy AI_API_KEY must be removed, got %q", v)
	}

	// "-" очищает все ключи провайдера и legacy-строки.
	resp, body = doJSON(t, http.MethodPost, srv.URL+"/api/settings", map[string]any{"api_key": "-"})
	if resp.StatusCode != 200 {
		t.Fatalf("POST clear api_key = %d %v", resp.StatusCode, body)
	}
	if testProviderHasKey(t, body, "deepseek") {
		t.Error("deepseek has_key after clear = true")
	}
	db, err = settings.Open(config.SettingsDBPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	hasKeys, err := db.HasProviderKeys("deepseek")
	_ = db.Close()
	if err != nil || hasKeys {
		t.Errorf("HasProviderKeys(deepseek) after '-' = %v, %v; want false", hasKeys, err)
	}
	if env.rt.Config.APIKey != "" {
		t.Errorf("rt.Config.APIKey after clear = %q", env.rt.Config.APIKey)
	}

	// Пустая строка api_key тоже очищает.
	resp, _ = doJSON(t, http.MethodPost, srv.URL+"/api/settings", map[string]any{"api_key": "sk-again"})
	if resp.StatusCode != 200 {
		t.Fatalf("POST set again = %d", resp.StatusCode)
	}
	resp, body = doJSON(t, http.MethodPost, srv.URL+"/api/settings", map[string]any{"api_key": ""})
	if resp.StatusCode != 200 {
		t.Fatalf("POST empty api_key = %d %v", resp.StatusCode, body)
	}
	if testProviderHasKey(t, body, "deepseek") {
		t.Error("deepseek has_key after empty api_key = true")
	}
	if env.rt.Config.APIKey != "" {
		t.Errorf("rt.Config.APIKey after empty clear = %q", env.rt.Config.APIKey)
	}

	// В settings-строках нет открытых секретов.
	db, err = settings.Open(config.SettingsDBPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	all, allErr := db.All()
	_ = db.Close()
	if allErr != nil {
		t.Fatal(allErr)
	}
	for k, v := range all {
		for _, secret := range []string{"sk-stored-web-1234", "sk-posted-5678", "sk-updated-9999", "sk-again"} {
			if strings.Contains(v, secret) {
				t.Errorf("secret leaked in settings %s=%q", k, v)
			}
		}
	}
}

func TestSettingsGetDoesNotCreateDB(t *testing.T) {
	env, srv := newSettingsServer(t)
	dbPath := config.SettingsDBPath(env.rt.SettingsDir)
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Fatalf("precondition: ares.db already exists: %v", err)
	}
	resp, body := doJSON(t, http.MethodGet, srv.URL+"/api/settings", nil)
	if resp.StatusCode != 200 {
		t.Fatalf("GET /api/settings = %d %v", resp.StatusCode, body)
	}
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Errorf("GET /api/settings must not create ares.db: err=%v", err)
	}
}

// TestSettingsPostAPIKeyAloneKeepsDefaultModel: POST только с api_key (без preset/
// provider/model/base_url) обновляет ключ, но НЕ меняет сохранённую глобальную
// дефолтную модель (ARES_PROVIDER/ARES_BASE_URL/ARES_MODEL).
func TestSettingsPostAPIKeyAloneKeepsDefaultModel(t *testing.T) {
	env, srv := newSettingsServer(t)
	dir := env.rt.SettingsDir

	resp, body := doJSON(t, http.MethodPost, srv.URL+"/api/settings", map[string]any{
		"preset": "deepseek", "model": "deepseek-chat", "api_key": "sk-first-1111",
	})
	if resp.StatusCode != 200 {
		t.Fatalf("POST preset+model+api_key = %d %v", resp.StatusCode, body)
	}
	before := map[string]string{}
	for _, k := range []string{"ARES_PROVIDER", "ARES_BASE_URL", "ARES_MODEL"} {
		v, ok := settingsDBValue(t, dir, k)
		if !ok {
			t.Fatalf("precondition: %s not persisted", k)
		}
		before[k] = v
	}
	beforeProvider, beforeBase, beforeModel := env.rt.Config.Provider, env.rt.Config.BaseURL, env.rt.Config.Model

	// Только ключ: настройки модели не трогаются.
	resp, body = doJSON(t, http.MethodPost, srv.URL+"/api/settings", map[string]any{"api_key": "sk-alone-2222"})
	if resp.StatusCode != 200 {
		t.Fatalf("POST api_key alone = %d %v", resp.StatusCode, body)
	}
	if s := fmt.Sprint(body); strings.Contains(s, "sk-alone-2222") || strings.Contains(s, `"api_key"`) {
		t.Errorf("POST response leaks key: %v", body)
	}
	for _, k := range []string{"ARES_PROVIDER", "ARES_BASE_URL", "ARES_MODEL"} {
		if v, ok := settingsDBValue(t, dir, k); !ok || v != before[k] {
			t.Errorf("%s after api_key-only POST = %q (ok=%v), want unchanged %q", k, v, ok, before[k])
		}
	}
	if env.rt.Config.Provider != beforeProvider || env.rt.Config.BaseURL != beforeBase || env.rt.Config.Model != beforeModel {
		t.Errorf("rt.Config model settings changed: provider=%q base=%q model=%q",
			env.rt.Config.Provider, env.rt.Config.BaseURL, env.rt.Config.Model)
	}
	if env.rt.Config.APIKey != "sk-alone-2222" {
		t.Errorf("rt.Config.APIKey = %q, want new key", env.rt.Config.APIKey)
	}
	db, err := settings.Open(config.SettingsDBPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	secret, name, ok, err := db.ActiveProviderKey("deepseek")
	_ = db.Close()
	if err != nil || !ok || name != "default" || secret != "sk-alone-2222" {
		t.Fatalf("active key after api_key-only POST = %q/%q/%v/%v", secret, name, ok, err)
	}
}

func TestSettingsPostAPIKeyCustomEndpoint(t *testing.T) {
	env, srv := newSettingsServer(t)
	const secret = "sk-custom-web-4321"
	resp, body := doJSON(t, http.MethodPost, srv.URL+"/api/settings", map[string]any{
		"provider": "openai", "base_url": "https://proxy.example/v1", "model": "m1", "api_key": secret,
	})
	if resp.StatusCode != 200 {
		t.Fatalf("POST custom endpoint + api_key = %d %v", resp.StatusCode, body)
	}
	if s := fmt.Sprint(body); strings.Contains(s, secret) || strings.Contains(s, `"api_key"`) {
		t.Errorf("POST response leaks key: %v", body)
	}
	db, err := settings.Open(config.SettingsDBPath(env.rt.SettingsDir))
	if err != nil {
		t.Fatal(err)
	}
	got, name, ok, err := db.ActiveProviderKey("custom")
	_ = db.Close()
	if err != nil || !ok || name != "default" || got != secret {
		t.Fatalf("ActiveProviderKey(custom) = %q/%q/%v/%v", got, name, ok, err)
	}
	if env.rt.Config.BaseURL != "https://proxy.example/v1" || env.rt.Config.APIKey != secret {
		t.Errorf("rt.Config = %+v, want custom endpoint + stored key", env.rt.Config)
	}
	if p := env.rt.Roles.PrimaryRole(); p == nil || p.APIKey != secret {
		t.Errorf("PrimaryRole = %+v, want custom key", p)
	}
}

func TestSettingsPostAPIKeyRollbackOnPersistFailure(t *testing.T) {
	env, srv := newSettingsServer(t)
	dir := env.rt.SettingsDir
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "roles.json"), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	resp, body := doJSON(t, http.MethodPost, srv.URL+"/api/settings", map[string]any{"api_key": "sk-rollback-1234"})
	if resp.StatusCode == 200 {
		t.Fatalf("POST with broken roles.json unexpectedly succeeded: %v", body)
	}
	if s := fmt.Sprint(body); strings.Contains(s, "sk-rollback-1234") {
		t.Errorf("error response leaks secret: %v", body)
	}
	db, err := settings.Open(config.SettingsDBPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	hasKeys, err := db.HasProviderKeys("")
	_ = db.Close()
	if err != nil || hasKeys {
		t.Errorf("provider keys after failed POST = %v, %v; want rolled back", hasKeys, err)
	}
	if env.rt.Config.APIKey != "" {
		t.Errorf("rt.Config.APIKey = %q, want unchanged empty", env.rt.Config.APIKey)
	}
}

func TestSettingsPostAPIKeyClearRollbackRestoresKeys(t *testing.T) {
	env, srv := newSettingsServer(t)
	dir := env.rt.SettingsDir
	db, err := settings.Open(config.SettingsDBPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.AddProviderKey("custom", "main", "sk-seed-1111"); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	_ = db.Close()
	if err := os.WriteFile(filepath.Join(dir, "roles.json"), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	resp, body := doJSON(t, http.MethodPost, srv.URL+"/api/settings", map[string]any{"api_key": "-"})
	if resp.StatusCode == 200 {
		t.Fatalf("POST clear with broken roles.json unexpectedly succeeded: %v", body)
	}
	db, err = settings.Open(config.SettingsDBPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	secret, name, ok, err := db.ActiveProviderKey("custom")
	_ = db.Close()
	if err != nil || !ok || name != "main" || secret != "sk-seed-1111" {
		t.Errorf("ActiveProviderKey(custom) after rollback = %q/%q/%v/%v; want restored main", secret, name, ok, err)
	}
}
