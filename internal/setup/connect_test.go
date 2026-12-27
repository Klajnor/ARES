package setup

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"ares/internal/config"
	"ares/internal/providers"
	"ares/internal/settings"
)

// clearProviderEnv убирает из окружения процесса ключи провайдеров (AI_API_KEY/ARES_API_KEY
// и KeyEnv/KeyEnvs пресетов), чтобы тесты не зависели от машины.
func clearProviderEnv(t *testing.T) {
	t.Helper()
	t.Setenv("AI_API_KEY", "")
	t.Setenv("ARES_API_KEY", "")
	for _, p := range providers.Presets() {
		for _, name := range p.KeyEnvList() {
			t.Setenv(name, "")
		}
	}
}

func TestAnyProviderConnected(t *testing.T) {
	// Пресет с заданной переменной окружения (KeyEnv) может быть не один.
	presetEnv := ""
	for _, p := range providers.Presets() {
		if names := p.KeyEnvList(); len(names) > 0 {
			presetEnv = names[0]
			break
		}
	}
	if presetEnv == "" {
		t.Skip("нет пресета провайдера с KeyEnv")
	}
	cases := []struct {
		name     string
		env      map[string]string
		want     bool
		storeKey bool
	}{
		{name: "пусто", env: map[string]string{}, want: false},
		{name: "ключ в provider_keys", env: map[string]string{}, want: true, storeKey: true},
		{name: "KeyEnv пресета", env: map[string]string{presetEnv: "sk-x"}, want: true},
		{name: "AI_API_KEY", env: map[string]string{"AI_API_KEY": "sk-x"}, want: true},
		{name: "ARES_API_KEY", env: map[string]string{"ARES_API_KEY": "sk-x"}, want: true},
		{name: "ключ только в базе процесса", env: nil, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearProviderEnv(t)
			dir := t.TempDir()
			if tc.storeKey {
				db, err := settings.Open(config.SettingsDBPath(dir))
				if err != nil {
					t.Fatal(err)
				}
				if _, err := db.AddProviderKey(config.ProviderOpenAI, "main", "sk-stored-key"); err != nil {
					t.Fatal(err)
				}
				_ = db.Close()
			}
			if got := AnyProviderConnected(dir, tc.env); got != tc.want {
				t.Errorf("AnyProviderConnected = %v, ожидалось %v", got, tc.want)
			}
			if !tc.storeKey {
				// Чтение не должно создавать файл базы настроек.
				if _, err := os.Stat(config.SettingsDBPath(dir)); !os.IsNotExist(err) {
					t.Errorf("база настроек не должна создаваться: err=%v", err)
				}
			}
		})
	}
}

func TestOfferProviderConnect(t *testing.T) {
	clearProviderEnv(t)

	t.Run("провайдер подключён — тишина", func(t *testing.T) {
		t.Setenv("AI_API_KEY", "sk-connected")
		var out bytes.Buffer
		if err := OfferProviderConnect(t.TempDir(), strings.NewReader(""), &out, true); err != nil {
			t.Fatalf("OfferProviderConnect: %v", err)
		}
		if out.Len() != 0 {
			t.Errorf("вывод должен быть пустым: %q", out.String())
		}
	})

	t.Run("неинтерактивно — подсказка", func(t *testing.T) {
		dir := t.TempDir()
		var out bytes.Buffer
		if err := OfferProviderConnect(dir, strings.NewReader(""), &out, false); err != nil {
			t.Fatalf("OfferProviderConnect: %v", err)
		}
		if !strings.Contains(out.String(), "ares setup") {
			t.Errorf("ожидалась подсказка про ares setup: %q", out.String())
		}
		if _, err := os.Stat(config.SettingsDBPath(dir)); !os.IsNotExist(err) {
			t.Errorf("база настроек не должна создаваться: err=%v", err)
		}
	})

	for _, tc := range []struct{ name, answer string }{
		{"отказ n", "n\n"},
		{"отказ Enter/EOF", ""},
		{"отказ no", "no\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			answer := tc.answer
			dir := t.TempDir()
			var out bytes.Buffer
			if err := OfferProviderConnect(dir, strings.NewReader(answer), &out, true); err != nil {
				t.Fatalf("OfferProviderConnect(%q): %v", answer, err)
			}
			if !strings.Contains(out.String(), "ares setup") {
				t.Errorf("ожидалась подсказка, как подключить позже: %q", out.String())
			}
			if _, err := os.Stat(config.SettingsDBPath(dir)); !os.IsNotExist(err) {
				t.Errorf("настройки не должны записываться: err=%v", err)
			}
		})
	}

	t.Run("интерактивное согласие запускает мастер", func(t *testing.T) {
		dir := t.TempDir()
		var out bytes.Buffer
		// y → согласие; 1 → провайдер openai; далее Enter по умолчанию (baseURL, model),
		// затем ключ и Enter на reasoning effort.
		if err := OfferProviderConnect(dir, strings.NewReader("y\n1\n\n\nsk-test\n\n"), &out, true); err != nil {
			t.Fatalf("OfferProviderConnect: %v\n%s", err, out.String())
		}
		providerID := config.ProviderOpenAI
		list, err := providers.Load(dir)
		if err != nil {
			list = providers.Presets()
		}
		if p, ok := providers.MatchIn(list, config.ProviderOpenAI, DefaultOpenAIBaseURL); ok {
			providerID = p.ID
		}
		secret, _, ok := activeStoredKey(t, dir, providerID)
		if !ok || secret != "sk-test" {
			t.Errorf("ключ не сохранён: ok=%v provider=%s secret=%q; вывод мастера:\n%s", ok, providerID, secret, out.String())
		}
		if model := dbValues(t, dir)["ARES_MODEL"]; model == "" {
			t.Errorf("модель не сохранена в настройках")
		}
		if got := AnyProviderConnected(dir, map[string]string{}); !got {
			t.Errorf("после мастера провайдер должен считаться подключённым")
		}
	})
}
