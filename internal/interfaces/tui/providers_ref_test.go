package tui

import (
	"strings"
	"testing"

	"ares/internal/term"
)

// newPresetApp — TUI-приложение с провайдером из пресета: API-тип openai, но
// base URL DeepSeek, поэтому в строках «провайдер/модель» должен быть deepseek.
func newPresetApp(t *testing.T) *fsApp {
	t.Helper()
	t.Setenv("ARES_LANG", "en")
	t.Setenv("ARES_AGENTS_FILE", "")
	root, _, ws, env := setupTUIEnv(t, "en")
	env["ARES_PROVIDER"] = "openai"
	env["ARES_BASE_URL"] = "https://api.deepseek.com"
	env["ARES_MODEL"] = "deepseek-flash"
	for _, k := range menuEnvKeys {
		t.Setenv(k, env[k])
	}
	return newTestFSApp(t, root, ws, env, &agentCaptureLLM{})
}

// TestAgentDialogShowsProviderPreset: диалог агента (Shift+Tab) и список настроек
// агентов показывают провайдера (id пресета deepseek), а не API-тип подключения.
func TestAgentDialogShowsProviderPreset(t *testing.T) {
	a := newPresetApp(t)
	s, err := a.rt.Storage.CreateSession("work", a.rt.Primary, "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &s

	a.runCommand(Command{Name: "agent"})
	items := agentDialogItems(t, a)
	found := false
	for _, it := range items {
		if it.Value != "agent:"+a.rt.Primary {
			continue
		}
		found = true
		if !strings.Contains(it.Desc, "deepseek/deepseek-flash") {
			t.Errorf("диалог агента: desc = %q, want deepseek/deepseek-flash", it.Desc)
		}
		if strings.Contains(it.Desc, "openai/") {
			t.Errorf("диалог агента показывает API-тип: %q", it.Desc)
		}
	}
	if !found {
		t.Fatalf("в диалоге нет текущего агента: %v", itemLabels(items))
	}

	pickValue(t, a, "settings")
	d := openSelectDialog(t, a)
	checked := false
	for _, it := range d.items {
		if it.Value != "agent:"+a.rt.Primary {
			continue
		}
		checked = true
		if !strings.Contains(it.Desc, "deepseek/deepseek-flash") {
			t.Errorf("настройки агентов: desc = %q, want deepseek/deepseek-flash", it.Desc)
		}
	}
	if !checked {
		t.Fatalf("в настройках нет агента %q: %v", a.rt.Primary, matchedValues(d))
	}
	a.handleKey(kKind(term.KeyEsc))

	// /agent list — та же строка «провайдер/модель».
	list := agentListTextFor(a.rt, a.current, "en")
	if !strings.Contains(list, "deepseek/deepseek-flash") || strings.Contains(list, "openai/deepseek-flash") {
		t.Errorf("/agent list = %q", list)
	}
}

// TestHeaderLineShowsProviderPreset: шапка показывает провайдера пресета, а не API-тип;
// результат кэшируется по api|baseURL (шапка рисуется на каждый кадр).
func TestHeaderLineShowsProviderPreset(t *testing.T) {
	a := newPresetApp(t)
	line := a.headerLine(newRenderer(a.th, a.lang, 160))
	if !strings.Contains(line, "deepseek/deepseek-flash") {
		t.Errorf("шапка = %q, want deepseek/deepseek-flash", line)
	}
	if strings.Contains(line, "openai/") {
		t.Errorf("шапка показывает API-тип: %q", line)
	}
	if a.provRefKey != "openai|https://api.deepseek.com" || a.provRefVal != "deepseek" {
		t.Errorf("кэш providerRef = %q/%q", a.provRefKey, a.provRefVal)
	}
	// Произвольный endpoint не матчится с пресетом — остаётся API-тип.
	if got := a.providerRefFor("openai", "https://unknown.example/v1"); got != "openai" {
		t.Errorf("providerRefFor(unknown) = %q, want openai", got)
	}
}

// TestFormatSessionDetailsShowsProviderPreset: строка модели сессии в деталях показывает
// провайдера (пресет или провайдера из models.json) вместо API-типа.
func TestFormatSessionDetailsShowsProviderPreset(t *testing.T) {
	a := newPresetApp(t)
	s, err := a.rt.Storage.CreateSession("S", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.rt.Storage.AddModelChange(s.ID, "openai", "deepseek-flash", "https://api.deepseek.com"); err != nil {
		t.Fatal(err)
	}
	list, err := loadProviderList(a.rt)
	if err != nil {
		t.Fatalf("loadProviderList: %v", err)
	}
	if got := FormatSessionDetails(a.rt.Storage, s, "en", list); !strings.Contains(got, "session model: deepseek/deepseek-flash") {
		t.Errorf("детали сессии со списком провайдеров:\n%s", got)
	}
	if got := FormatSessionDetails(a.rt.Storage, s, "en"); !strings.Contains(got, "session model: deepseek/deepseek-flash") {
		t.Errorf("детали сессии без списка (пресеты):\n%s", got)
	}

	// Провайдер из models.json: id из файла вместо API-типа.
	writeTUImodelsJSON(t, a.rt.SettingsDir, `{"providers": {"acme": {"baseUrl": "https://acme.example/v1", "models": [{"id": "a1"}]}}}`)
	if _, err := a.rt.Storage.AddModelChange(s.ID, "openai", "a1", "https://acme.example/v1"); err != nil {
		t.Fatal(err)
	}
	list, err = loadProviderList(a.rt)
	if err != nil {
		t.Fatalf("loadProviderList: %v", err)
	}
	if got := FormatSessionDetails(a.rt.Storage, s, "en", list); !strings.Contains(got, "session model: acme/a1") {
		t.Errorf("детали сессии с models.json:\n%s", got)
	}
	// Неизвестный endpoint — API-тип как есть.
	if _, err := a.rt.Storage.AddModelChange(s.ID, "openai", "x1", "https://unknown.example/v1"); err != nil {
		t.Fatal(err)
	}
	if got := FormatSessionDetails(a.rt.Storage, s, "en", list); !strings.Contains(got, "session model: openai/x1") {
		t.Errorf("детали сессии с неизвестным endpoint:\n%s", got)
	}
}
