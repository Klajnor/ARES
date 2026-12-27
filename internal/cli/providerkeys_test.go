package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/config"
	"ares/internal/providers"
	"ares/internal/settings"
)

func TestDoctorHasAPIKeyStoredEnvAndNone(t *testing.T) {
	root := stage2Root(t, "")
	t.Chdir(root)
	t.Setenv("ARES_LANG", "en")
	t.Setenv("ARES_DATA_DIR", filepath.Join(t.TempDir(), "data"))
	for _, k := range []string{"AI_API_KEY", "ARES_API_KEY", "ARES_MODEL"} {
		t.Setenv(k, "")
	}
	// Изоляция от машины: стандартные env-ключи всех пресетов (KeyEnv/KeyEnvs).
	for _, p := range providers.Presets() {
		for _, name := range p.KeyEnvList() {
			t.Setenv(name, "")
		}
	}
	t.Setenv("ARES_PROVIDER", "openai")
	t.Setenv("ARES_BASE_URL", "https://api.deepseek.com")

	runDoctorJSON := func(t *testing.T) (doctorReport, string) {
		t.Helper()
		stdout := captureStdout(t, func() { Run([]string{"doctor", "--json"}) })
		var rep doctorReport
		if err := json.Unmarshal([]byte(stdout), &rep); err != nil {
			t.Fatalf("doctor JSON invalid: %v\n%s", err, stdout)
		}
		return rep, stdout
	}

	t.Run("stored key", func(t *testing.T) {
		home := filepath.Join(t.TempDir(), "ares-home")
		t.Setenv("ARES_HOME", home)
		db, err := settings.Open(config.SettingsDBPath(home))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.AddProviderKey("deepseek", "main", "sk-doctor-stored-1234"); err != nil {
			_ = db.Close()
			t.Fatal(err)
		}
		_ = db.Close()
		rep, stdout := runDoctorJSON(t)
		if !rep.Config.HasAPIKey {
			t.Errorf("has_api_key = false with stored provider key: %+v", rep.Config)
		}
		if strings.Contains(stdout, "sk-doctor-stored-1234") {
			t.Errorf("doctor leaked stored secret:\n%s", stdout)
		}
	})

	t.Run("env only", func(t *testing.T) {
		home := filepath.Join(t.TempDir(), "ares-home")
		t.Setenv("ARES_HOME", home)
		t.Setenv("AI_API_KEY", "sk-env-only-5678")
		rep, stdout := runDoctorJSON(t)
		if !rep.Config.HasAPIKey {
			t.Errorf("has_api_key = false with env AI_API_KEY: %+v", rep.Config)
		}
		if strings.Contains(stdout, "sk-env-only-5678") {
			t.Errorf("doctor leaked env secret:\n%s", stdout)
		}
		if _, err := os.Stat(config.SettingsDBPath(home)); !os.IsNotExist(err) {
			t.Errorf("doctor read path must not create ares.db: err=%v", err)
		}
	})

	t.Run("none", func(t *testing.T) {
		home := filepath.Join(t.TempDir(), "ares-home")
		t.Setenv("ARES_HOME", home)
		t.Setenv("AI_API_KEY", "")
		rep, _ := runDoctorJSON(t)
		if rep.Config.HasAPIKey {
			t.Errorf("has_api_key = true without any key: %+v", rep.Config)
		}
		if _, err := os.Stat(config.SettingsDBPath(home)); !os.IsNotExist(err) {
			t.Errorf("doctor read path must not create ares.db: err=%v", err)
		}
	})
}
