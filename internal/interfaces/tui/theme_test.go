package tui

import (
	"strings"
	"testing"
)

func TestResolveThemeName(t *testing.T) {
	// Случаи с env=nil читают окружение процесса — изолируем от NO_COLOR/ARES_THEME/COLORTERM.
	t.Setenv("NO_COLOR", "")
	t.Setenv("ARES_THEME", "")
	t.Setenv("COLORTERM", "")
	cases := []struct {
		name string
		arg  string
		env  map[string]string
		want string
	}{
		{"по умолчанию", "", nil, "dark"},
		{"auto", "auto", nil, "dark"},
		{"явная light", "light", nil, "light"},
		{"явная mono", "mono", nil, "mono"},
		{"из ARES_THEME", "", map[string]string{"ARES_THEME": "light"}, "light"},
		{"ARES_THEME регистр", "", map[string]string{"ARES_THEME": " LIGHT "}, "light"},
		{"аргумент важнее env", "mono", map[string]string{"ARES_THEME": "light"}, "mono"},
		{"NO_COLOR → mono", "dark", map[string]string{"NO_COLOR": "1"}, "mono"},
		{"пустой NO_COLOR игнорируется", "dark", map[string]string{"NO_COLOR": "  "}, "dark"},
		{"неизвестная тема → dark", "neon", nil, "dark"},
	}
	for _, tc := range cases {
		if got := ResolveThemeName(tc.arg, tc.env); got != tc.want {
			t.Errorf("%s: ResolveThemeName(%q, %v) = %q, want %q", tc.name, tc.arg, tc.env, got, tc.want)
		}
	}
}

// TestThemeMonoHasNoSGR проверяет, что mono-тема не выдаёт escape-последовательностей.
func TestThemeMonoHasNoSGR(t *testing.T) {
	th := NewTheme("mono", nil)
	if !th.Mono {
		t.Fatal("mono-тема должна быть помечена Mono")
	}
	// Все роли: Style/BG/Bold/Dim/Reverse без SGR.
	for role := range darkPalette() {
		if got := th.Style("текст", role); got != "текст" {
			t.Errorf("mono Style(%q) = %q", role, got)
		}
		if got := th.BG("текст", role); got != "текст" {
			t.Errorf("mono BG(%q) = %q", role, got)
		}
	}
	if got := th.Bold("x"); got != "x" {
		t.Errorf("mono Bold = %q", got)
	}
	if got := th.Dim("x"); got != "x" {
		t.Errorf("mono Dim = %q", got)
	}
	if got := th.Reverse("x"); got != "x" {
		t.Errorf("mono Reverse = %q", got)
	}
	if got := th.Open(RoleAccent); got != "" {
		t.Errorf("mono Open = %q", got)
	}
	if got := th.Close(); got != "" {
		t.Errorf("mono Close = %q", got)
	}
}

// TestThemeDarkHasSGR проверяет, что тёмная тема выдаёт цвета и сброс в конце.
func TestThemeDarkHasSGR(t *testing.T) {
	th := NewTheme("dark", map[string]string{})
	if th.Mono || th.TrueColor {
		t.Fatalf("dark без COLORTERM: Mono=false, TrueColor=false, получено %+v", th)
	}
	for role := range darkPalette() {
		got := th.Style("x", role)
		if !strings.Contains(got, "\x1b[") {
			t.Errorf("dark Style(%q) = %q без SGR", role, got)
		}
		if !strings.HasSuffix(got, "\x1b[0m") && !strings.HasSuffix(got, "m") {
			t.Errorf("dark Style(%q) = %q без сброса SGR", role, got)
		}
		if strings.Contains(got, "38;2;") {
			t.Errorf("dark Style(%q) = %q: truecolor без COLORTERM", role, got)
		}
	}
	accent := th.Style("x", RoleAccent)
	if !strings.Contains(accent, "38;5;") {
		t.Errorf("ожидался 256-цветный индекс: %q", accent)
	}
	if !strings.HasSuffix(accent, "\x1b[0m") {
		t.Errorf("строка должна заканчиваться сбросом SGR: %q", accent)
	}
	bgSeq := th.BG("x", RoleUserBg)
	if !strings.Contains(bgSeq, "48;5;") {
		t.Errorf("BG должен задавать фон: %q", bgSeq)
	}
}

// TestThemeTrueColor проверяет определение truecolor по COLORTERM.
func TestThemeTrueColor(t *testing.T) {
	for _, ct := range []string{"truecolor", "24bit", "xterm-truecolor"} {
		th := NewTheme("dark", map[string]string{"COLORTERM": ct})
		if !th.TrueColor {
			t.Fatalf("COLORTERM=%q должен включать truecolor", ct)
		}
		got := th.Style("x", RoleAccent)
		if !strings.Contains(got, "\x1b[38;2;") {
			t.Errorf("COLORTERM=%q: ожидался SGR 38;2: %q", ct, got)
		}
	}
	if th := NewTheme("dark", map[string]string{"COLORTERM": "xterm-256color"}); th.TrueColor {
		t.Error("xterm-256color не должен включать truecolor")
	}
}

// TestThemeLightDiffersFromDark проверяет, что светлая тема — другая палитра.
func TestThemeLightDiffersFromDark(t *testing.T) {
	dark := NewTheme("dark", map[string]string{})
	light := NewTheme("light", map[string]string{})
	if light.Name != "light" {
		t.Fatalf("Name = %q", light.Name)
	}
	if dark.Style("x", RoleText) == light.Style("x", RoleText) {
		t.Error("светлая и тёмная темы не должны совпадать по text")
	}
	for role := range dark.Roles {
		if _, ok := light.Roles[role]; !ok {
			t.Errorf("в светлой теме нет роли %q", role)
		}
	}
	if len(dark.Roles) != len(light.Roles) {
		t.Errorf("разное число ролей: dark=%d light=%d", len(dark.Roles), len(light.Roles))
	}
}

// TestThemeRolesComplete проверяет, что палитра содержит все роли.
func TestThemeRolesComplete(t *testing.T) {
	want := []Role{
		RoleAccent, RoleBorder, RoleBorderAccent, RoleBorderMuted, RoleText, RoleMuted,
		RoleDim, RoleSuccess, RoleError, RoleWarning, RoleUserBg, RoleUserText,
		RoleSelectedBg, RoleToolTitle, RoleToolOutput, RoleThinking, RoleHeaderTitle,
		RoleFooterHint,
	}
	for _, pal := range []map[Role]styleSpec{darkPalette(), lightPalette()} {
		for _, role := range want {
			if _, ok := pal[role]; !ok {
				t.Errorf("в палитре нет роли %q", role)
			}
		}
	}
}

// TestThemeFromEnvNOCOLOR проверяет, что NO_COLOR даёт mono.
func TestThemeFromEnvNOCOLOR(t *testing.T) {
	th := NewTheme("dark", map[string]string{"NO_COLOR": "1"})
	if !th.Mono || th.Name != "mono" {
		t.Fatalf("NO_COLOR должен давать mono: %+v", th)
	}
	if got := th.Style("x", RoleAccent); got != "x" {
		t.Errorf("Style = %q", got)
	}
}
