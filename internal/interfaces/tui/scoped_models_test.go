package tui

import (
	"strings"
	"testing"
	"time"

	"ares/internal/term"
)

// newScopedMenuApp — как newMenuApp, но с ARES_SCOPED_MODELS в env и процессе.
func newScopedMenuApp(t *testing.T, scope string) (*fsApp, map[string]string) {
	t.Helper()
	t.Setenv("ARES_LANG", "en")
	t.Setenv("ARES_SCOPED_MODELS", scope)
	root, _, ws, env := setupTUIEnv(t, "en")
	env["ARES_SCOPED_MODELS"] = scope
	// Первичная настройка: глобальная модель не задана — Connect спрашивает модель (scope).
	env["ARES_MODEL"] = ""
	env["ARES_BASE_URL"] = ""
	for _, k := range menuEnvKeys {
		t.Setenv(k, env[k])
	}
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "pong"})
	return a, env
}

// pickerValues — значения элементов открытого /model пикера.
func pickerValues(t *testing.T, a *fsApp) []string {
	t.Helper()
	a.runCommand(Command{Name: "model"})
	d := openSelectDialog(t, a)
	vals := make([]string, 0, len(d.items))
	for _, it := range d.items {
		vals = append(vals, it.Value)
	}
	return vals
}

func containsValue(vals []string, want string) bool {
	for _, v := range vals {
		if v == want {
			return true
		}
	}
	return false
}

func TestScopedModelPicker(t *testing.T) {
	t.Run("provider and model pattern", func(t *testing.T) {
		a, _ := newScopedMenuApp(t, "deepseek/deepseek-v4-pro")
		vals := pickerValues(t, a)
		for _, want := range []string{"current", "preset/deepseek/deepseek-v4-pro", "custom"} {
			if !containsValue(vals, want) {
				t.Errorf("нет %q в %v", want, vals)
			}
		}
		for _, v := range vals {
			if strings.HasPrefix(v, "preset/") && v != "preset/deepseek/deepseek-v4-pro" {
				t.Errorf("лишняя модель в scope: %q (%v)", v, vals)
			}
		}
	})

	t.Run("provider wildcard", func(t *testing.T) {
		a, _ := newScopedMenuApp(t, "deepseek/*")
		vals := pickerValues(t, a)
		for _, want := range []string{
			"preset/deepseek/deepseek-flash", "preset/deepseek/deepseek-v4-pro",
		} {
			if !containsValue(vals, want) {
				t.Errorf("нет %q в %v", want, vals)
			}
		}
		for _, v := range vals {
			if strings.HasPrefix(v, "preset/") && !strings.HasPrefix(v, "preset/deepseek/") {
				t.Errorf("лишний провайдер в scope: %q", v)
			}
		}
	})

	t.Run("model only pattern", func(t *testing.T) {
		a, _ := newScopedMenuApp(t, "gpt-4o*")
		vals := pickerValues(t, a)
		for _, want := range []string{"preset/openai/gpt-4o-mini", "preset/openai/gpt-4o"} {
			if !containsValue(vals, want) {
				t.Errorf("нет %q в %v", want, vals)
			}
		}
		for _, v := range vals {
			if strings.HasPrefix(v, "preset/") && !strings.HasPrefix(v, "preset/openai/") {
				t.Errorf("лишний провайдер в scope: %q", v)
			}
			if v == "preset/openai/gpt-4.1-mini" {
				t.Errorf("неподходящая модель в scope: %q", v)
			}
		}
	})

	t.Run("empty scope unchanged", func(t *testing.T) {
		a, _ := newMenuApp(t)
		vals := pickerValues(t, a)
		for _, want := range []string{
			"preset/deepseek/deepseek-flash", "preset/openai/gpt-4o-mini", "preset/anthropic/claude-sonnet-4-5",
		} {
			if !containsValue(vals, want) {
				t.Errorf("без scope нет %q в %v", want, vals)
			}
		}
	})

	t.Run("no match keeps current and custom", func(t *testing.T) {
		a, _ := newScopedMenuApp(t, "nobody/nothing")
		vals := pickerValues(t, a)
		if len(vals) != 2 || vals[0] != "current" || vals[1] != "custom" {
			t.Errorf("пикер = %v, want [current custom]", vals)
		}
	})
}

func TestScopedConnectModelList(t *testing.T) {
	t.Run("filtered list and custom", func(t *testing.T) {
		a, env := newScopedMenuApp(t, "openai/gpt-4o*")
		srv, _ := newUIChatServer(t, nil)
		writeTUImodelsJSON(t, env["ARES_HOME"], `{"providers": {"openai": {"baseUrl": `+jsonQuoteTUI(srv.URL)+`}}}`)
		uiStartConnect(t, a, "openai")
		a.handleKey(kKind(term.KeyEnter)) // ключ пусто
		a.handleKey(kKind(term.KeyEnter)) // base URL из models.json (srv.URL)
		d := openSelectDialog(t, a)
		seen := map[string]bool{}
		for _, it := range d.items {
			seen[it.Value] = true
		}
		want := map[string]bool{"m:gpt-4o-mini": true, "m:gpt-4o": true, "__custom": true, "back": true}
		if len(seen) != len(want) {
			t.Fatalf("список моделей Connect = %v, want %v", seen, want)
		}
		for v := range want {
			if !seen[v] {
				t.Fatalf("в списке моделей Connect нет %q: %v", v, seen)
			}
		}
		pickValue(t, a, "m:gpt-4o-mini")
		waitUIProbe(t, a, 5*time.Second)
		if v, ok := dbValue(t, env["ARES_HOME"], "ARES_MODEL"); !ok || v != "gpt-4o-mini" {
			t.Errorf("ARES_MODEL = %q, %v", v, ok)
		}
	})

	t.Run("zero scoped models goes to input", func(t *testing.T) {
		a, env := newScopedMenuApp(t, "deepseek/deepseek-v4-pro")
		srv, _ := newUIChatServer(t, nil)
		writeTUImodelsJSON(t, env["ARES_HOME"], `{"providers": {"openai": {"baseUrl": `+jsonQuoteTUI(srv.URL)+`}}}`)
		uiStartConnect(t, a, "openai")
		a.handleKey(kKind(term.KeyEnter)) // ключ
		a.handleKey(kKind(term.KeyEnter)) // base URL из models.json
		in := openInputDialog(t, a)
		if in.Value() != "gpt-4o-mini" {
			t.Errorf("initial = %q, want default model gpt-4o-mini", in.Value())
		}
	})
}

func TestScopedExplicitModelArgStillAllowed(t *testing.T) {
	a, env := newScopedMenuApp(t, "deepseek/deepseek-v4-pro")
	a.runCommand(Command{Name: "model", Arg: "openai/gpt-4o-mini"})
	if kind, text := lastBlockText(a); kind != blockPlain || !strings.Contains(text, "gpt-4o-mini") {
		t.Fatalf("ошибка явного /model: %v %q", kind, text)
	}
	for k, want := range map[string]string{
		"ARES_PROVIDER": "openai",
		"ARES_BASE_URL": "https://api.openai.com/v1",
		"ARES_MODEL":    "gpt-4o-mini",
	} {
		if v, ok := dbValue(t, env["ARES_HOME"], k); !ok || v != want {
			t.Errorf("%s = %q, %v; want %q", k, v, ok, want)
		}
	}
}
