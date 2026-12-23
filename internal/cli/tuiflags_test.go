package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestTUIThemeFlagValidation: --theme принимает только dark|light|mono и требует значение.
func TestTUIThemeFlagValidation(t *testing.T) {
	root := stage2Root(t, "AI_API_KEY=\nARES_LANG=en\n")
	t.Chdir(root)
	t.Setenv("ARES_DATA_DIR", filepath.Join(t.TempDir(), "data"))
	t.Setenv("ARES_LANG", "en")

	cases := []struct {
		name string
		args []string
		want string
	}{
		{"неизвестная тема", []string{"tui", "--theme", "neon"}, "unknown theme"},
		{"тема без значения", []string{"tui", "--theme"}, "--theme"},
	}
	for _, tc := range cases {
		stderr := captureStderr(t, func() {
			if code := Run(tc.args); code != 1 {
				t.Errorf("%s: код выхода = %d, want 1", tc.name, code)
			}
		})
		if !strings.Contains(stderr, tc.want) {
			t.Errorf("%s: stderr = %q, не содержит %q", tc.name, stderr, tc.want)
		}
	}
}

// TestTUIUsageLocalized: usage-строка TUI локализована и упоминает новые флаги.
// Имя параметра tb — чтобы не перекрывать пакетную функцию перевода t().
func TestTUIUsageLocalized(tb *testing.T) {
	for _, lang := range []string{"en", "ru"} {
		tb.Setenv("ARES_LANG", lang)
		usage := t("cli.tui.usage")
		for _, want := range []string{"ares [tui]", "--workspace", "--project", "--line", "--theme", "dark|light|mono"} {
			if !strings.Contains(usage, want) {
				tb.Errorf("usage (%s) не содержит %q: %q", lang, want, usage)
			}
		}
	}
	tb.Setenv("ARES_LANG", "")
}
