package tui

import (
	"os"
	"strconv"
	"strings"
)

// Role — роль цвета в палитре TUI (по мотивам pi).
type Role string

// Роли палитры.
const (
	RoleAccent       Role = "accent"
	RoleBorder       Role = "border"
	RoleBorderAccent Role = "borderAccent"
	RoleBorderMuted  Role = "borderMuted"
	RoleText         Role = "text"
	RoleMuted        Role = "muted"
	RoleDim          Role = "dim"
	RoleSuccess      Role = "success"
	RoleError        Role = "error"
	RoleWarning      Role = "warning"
	RoleUserBg       Role = "userBg"
	RoleUserText     Role = "userText"
	RoleSelectedBg   Role = "selectedBg"
	RoleToolTitle    Role = "toolTitle"
	RoleToolOutput   Role = "toolOutput"
	RoleThinking     Role = "thinking"
	RoleHeaderTitle  Role = "headerTitle"
	RoleFooterHint   Role = "footerHint"
)

// colorSpec — цвет: truecolor RGB и запасной 256-цветный индекс.
type colorSpec struct {
	set     bool
	r, g, b uint8
	idx     uint8
}

// styleSpec — оформление роли.
type styleSpec struct {
	fg, bg             colorSpec
	bold, dim, reverse bool
}

// Theme — палитра и способ вывода цвета (truecolor / 256 цветов / mono).
type Theme struct {
	Name      string
	TrueColor bool
	Mono      bool
	Roles     map[Role]styleSpec
}

// rgb задаёт цвет с truecolor-компонентами и 256-цветным индексом.
func rgb(r, g, b, idx uint8) colorSpec {
	return colorSpec{set: true, r: r, g: g, b: b, idx: idx}
}

// bg задаёт цвет фона.
func bg(r, g, b, idx uint8) colorSpec {
	return colorSpec{set: true, r: r, g: g, b: b, idx: idx}
}

// darkPalette — тёмная тема (по умолчанию): фиолетовый accent, синяя рамка,
// зелёный success, красный error, жёлтый warning, серые muted/dim,
// тёмно-синие фоны userBg/selectedBg.
func darkPalette() map[Role]styleSpec {
	return map[Role]styleSpec{
		RoleAccent:       {fg: rgb(167, 139, 250, 141)},
		RoleBorder:       {fg: rgb(96, 165, 250, 75)},
		RoleBorderAccent: {fg: rgb(139, 92, 246, 99)},
		RoleBorderMuted:  {fg: rgb(75, 85, 99, 240)},
		RoleText:         {fg: rgb(229, 231, 235, 255)},
		RoleMuted:        {fg: rgb(156, 163, 175, 247)},
		RoleDim:          {fg: rgb(107, 114, 128, 243)},
		RoleSuccess:      {fg: rgb(74, 222, 128, 35)},
		RoleError:        {fg: rgb(248, 113, 113, 203)},
		RoleWarning:      {fg: rgb(251, 191, 36, 214)},
		RoleUserBg:       {bg: rgb(30, 58, 95, 24)},
		RoleUserText:     {fg: rgb(224, 242, 254, 195)},
		RoleSelectedBg:   {bg: rgb(55, 65, 81, 238)},
		RoleToolTitle:    {fg: rgb(56, 189, 248, 39), bold: true},
		RoleToolOutput:   {fg: rgb(156, 163, 175, 246)},
		RoleThinking:     {fg: rgb(148, 163, 184, 246), dim: true},
		RoleHeaderTitle:  {fg: rgb(196, 181, 253, 183), bold: true},
		RoleFooterHint:   {fg: rgb(107, 114, 128, 242)},
	}
}

// lightPalette — светлая тема.
func lightPalette() map[Role]styleSpec {
	return map[Role]styleSpec{
		RoleAccent:       {fg: rgb(124, 58, 237, 92)},
		RoleBorder:       {fg: rgb(37, 99, 235, 33)},
		RoleBorderAccent: {fg: rgb(109, 40, 217, 55)},
		RoleBorderMuted:  {fg: rgb(209, 213, 219, 252)},
		RoleText:         {fg: rgb(31, 41, 55, 236)},
		RoleMuted:        {fg: rgb(107, 114, 128, 243)},
		RoleDim:          {fg: rgb(156, 163, 175, 247)},
		RoleSuccess:      {fg: rgb(22, 163, 74, 34)},
		RoleError:        {fg: rgb(185, 28, 28, 160)},
		RoleWarning:      {fg: rgb(180, 83, 9, 172)},
		RoleUserBg:       {bg: rgb(219, 234, 254, 189)},
		RoleUserText:     {fg: rgb(30, 58, 138, 19)},
		RoleSelectedBg:   {bg: rgb(229, 231, 235, 254)},
		RoleToolTitle:    {fg: rgb(3, 105, 161, 25), bold: true},
		RoleToolOutput:   {fg: rgb(75, 85, 99, 240)},
		RoleThinking:     {fg: rgb(100, 116, 139, 60), dim: true},
		RoleHeaderTitle:  {fg: rgb(91, 33, 182, 55), bold: true},
		RoleFooterHint:   {fg: rgb(156, 163, 175, 247)},
	}
}

// envValue читает переменную из переданного окружения, а при nil — из процесса.
func envValue(env map[string]string, key string) string {
	if env != nil {
		return env[key]
	}
	return os.Getenv(key)
}

// ResolveThemeName выбирает имя темы: NO_COLOR (непустой) → mono,
// затем ARES_THEME/явное имя (dark|light|mono), пусто/auto → dark.
func ResolveThemeName(name string, env map[string]string) string {
	if strings.TrimSpace(envValue(env, "NO_COLOR")) != "" {
		return "mono"
	}
	n := strings.ToLower(strings.TrimSpace(name))
	if n == "" {
		n = strings.ToLower(strings.TrimSpace(envValue(env, "ARES_THEME")))
	}
	switch n {
	case "dark", "light", "mono":
		return n
	case "", "auto":
		return "dark"
	}
	return "dark"
}

// NewTheme создаёт тему по имени (см. ResolveThemeName) и окружению.
// Truecolor включается, если COLORTERM содержит truecolor или 24bit.
func NewTheme(name string, env map[string]string) *Theme {
	resolved := ResolveThemeName(name, env)
	ct := strings.ToLower(envValue(env, "COLORTERM"))
	trueColor := strings.Contains(ct, "truecolor") || strings.Contains(ct, "24bit")
	switch resolved {
	case "mono":
		return &Theme{Name: "mono", Mono: true, Roles: map[Role]styleSpec{}}
	case "light":
		return &Theme{Name: "light", TrueColor: trueColor, Roles: lightPalette()}
	}
	return &Theme{Name: "dark", TrueColor: trueColor, Roles: darkPalette()}
}

// colorSeq — SGR-последовательность цвета (передний план или фон).
func (t *Theme) colorSeq(c colorSpec, isBg bool) string {
	if !c.set {
		return ""
	}
	base := 38
	if isBg {
		base = 48
	}
	if t.TrueColor {
		return "\x1b[" + strconv.Itoa(base) + ";2;" + strconv.Itoa(int(c.r)) + ";" +
			strconv.Itoa(int(c.g)) + ";" + strconv.Itoa(int(c.b)) + "m"
	}
	return "\x1b[" + strconv.Itoa(base) + ";5;" + strconv.Itoa(int(c.idx)) + "m"
}

// seq собирает SGR-префикс роли.
func (t *Theme) seq(role Role, fg, background bool) string {
	if t == nil || t.Mono {
		return ""
	}
	st, ok := t.Roles[role]
	if !ok {
		return ""
	}
	var b strings.Builder
	if st.bold {
		b.WriteString("\x1b[1m")
	}
	if st.dim {
		b.WriteString("\x1b[2m")
	}
	if st.reverse {
		b.WriteString("\x1b[7m")
	}
	if fg {
		b.WriteString(t.colorSeq(st.fg, false))
	}
	if background {
		b.WriteString(t.colorSeq(st.bg, true))
	}
	return b.String()
}

// Open возвращает SGR-префикс роли (без текста и без сброса) — для склейки
// нескольких стилей в одной строке.
func (t *Theme) Open(role Role) string { return t.seq(role, true, true) }

// OpenBg возвращает только фоновый SGR-префикс роли.
func (t *Theme) OpenBg(role Role) string { return t.seq(role, false, true) }

// Close возвращает сброс SGR (в mono — пустую строку).
func (t *Theme) Close() string {
	if t == nil || t.Mono {
		return ""
	}
	return "\x1b[0m"
}

// Style оформляет текст ролью палитры. В mono возвращает текст без escape-последовательностей.
func (t *Theme) Style(text string, role Role) string {
	seq := t.Open(role)
	if seq == "" {
		return text
	}
	return seq + text + "\x1b[0m"
}

// BG оформляет текст только фоном роли (например, userBg/selectedBg).
func (t *Theme) BG(text string, role Role) string {
	seq := t.OpenBg(role)
	if seq == "" {
		return text
	}
	return seq + text + "\x1b[0m"
}

// Bold делает текст жирным (в mono — без изменений).
func (t *Theme) Bold(text string) string {
	if t == nil || t.Mono {
		return text
	}
	return "\x1b[1m" + text + "\x1b[0m"
}

// Dim делает текст приглушённым (в mono — без изменений).
func (t *Theme) Dim(text string) string {
	if t == nil || t.Mono {
		return text
	}
	return "\x1b[2m" + text + "\x1b[0m"
}

// Reverse инвертирует текст (курсор, выделение); в mono — без изменений.
func (t *Theme) Reverse(text string) string {
	if t == nil || t.Mono {
		return text
	}
	return "\x1b[7m" + text + "\x1b[0m"
}
