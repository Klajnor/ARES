package tui

import (
	"fmt"
	"strings"
	"testing"

	"ares/internal/i18n"
)

func commandNames(specs []CommandSpec) []string {
	out := make([]string, 0, len(specs))
	for _, s := range specs {
		out = append(out, s.Name)
	}
	return out
}

// TestFilterCommands: пустой запрос — весь реестр, префикс выше подпоследовательности.
func TestFilterCommands(t *testing.T) {
	cases := []struct {
		query string
		want  []string
	}{
		{"", []string{"help", "new", "sessions", "fork", "clone", "compact", "tree", "knowledge", "projects", "project", "workspace", "favorite", "task", "settings", "model", "thinking", "login", "logout", "session", "name", "export", "import", "copy", "hotkeys", "quit"}},
		{"he", []string{"help", "hotkeys"}},
		{"HE", []string{"help", "hotkeys"}},
		{"us", nil},
		{"cl", []string{"clone"}},
		{"co", []string{"copy", "compact", "clone"}},
		{"s", []string{"session", "sessions", "settings", "task", "hotkeys", "projects", "workspace"}},
		{"se", []string{"session", "sessions", "settings", "workspace"}},
		{"kn", []string{"knowledge", "thinking"}},
		{"pro", []string{"project", "projects"}},
		{"zzz", nil},
	}
	for _, tc := range cases {
		got := commandNames(FilterCommands(tc.query))
		if len(got) != len(tc.want) {
			t.Errorf("FilterCommands(%q) = %v, want %v", tc.query, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("FilterCommands(%q)[%d] = %q, want %q", tc.query, i, got[i], tc.want[i])
			}
		}
	}
}

// TestCommandHelpLines: справка строится из реестра и локализуется.
func TestCommandHelpLines(t *testing.T) {
	en := strings.Join(CommandHelpLines("en"), "\n")
	ru := strings.Join(CommandHelpLines("ru"), "\n")
	for _, want := range []string{"/help", "/new", "/sessions [--workspace <dir>]", "/fork", "/clone", "/compact [instructions]", "/tree", "/knowledge [query]", "/projects", "/project [name|none]", "/workspace [add|rm <dir>]", "/favorite [add|rm <dir>]", "/task <source> <ref> [title...]", "/settings", "/model [provider/model]", "/thinking [minimal|low|medium|high|xhigh|max|off]", "/login [provider]", "/logout", "/session [project <name|none>]", "/name [title]", "/export [path]", "/import <path>", "/copy", "/hotkeys", "/quit", "show this help"} {
		if !strings.Contains(en, want) {
			t.Errorf("справка (en) без %q:\n%s", want, en)
		}
	}
	for _, want := range []string{"/sessions [--workspace <dir>]", "/tree", "эта справка", "новая сессия", "выход", "/project", "/favorite", "/task", "/session [project"} {
		if !strings.Contains(ru, want) {
			t.Errorf("справка (ru) без %q:\n%s", want, ru)
		}
	}
	for _, old := range []string{"/use <id>", "/resume"} {
		if strings.Contains(en, old) || strings.Contains(ru, old) {
			t.Errorf("справка всё ещё содержит удалённую команду %q", old)
		}
	}
	if _, ok := FindCommand("SESSIONS"); !ok {
		t.Error("FindCommand должен игнорировать регистр")
	}
	if _, ok := FindCommand("use"); ok {
		t.Error("/use должен быть удалён из реестра")
	}
	if _, ok := FindCommand("resume"); ok {
		t.Error("/resume должен быть удалён из реестра")
	}
	if _, ok := FindCommand("nope"); ok {
		t.Error("неизвестная команда не должна находиться")
	}
}

// TestStaticHelpListsAllCommands: статический текст /help (line-режим) в обоих
// языках перечисляет каждый встроенный commandSpecs (защита от дрейфа).
func TestStaticHelpListsAllCommands(t *testing.T) {
	for _, lang := range []string{"en", "ru"} {
		help := i18n.T(lang, "tui.help")
		for _, spec := range CommandSpecs() {
			if !strings.Contains(help, "/"+spec.Name) {
				t.Errorf("tui.help (%s) не содержит команду /%s", lang, spec.Name)
			}
		}
	}
}

// TestSuggestCommands: попап по префиксу, выбор и применение.
func TestSuggestCommands(t *testing.T) {
	s := NewSuggest()
	noArgs := func(string) []string { return nil }

	s.Update("/", noArgs)
	if !s.Visible() || s.Mode() != suggestCommands {
		t.Fatalf("«/» должен открывать попап команд: mode=%d visible=%v", s.Mode(), s.Visible())
	}
	if len(s.Items()) != len(CommandSpecs()) {
		t.Errorf("пунктов = %d, want %d", len(s.Items()), len(CommandSpecs()))
	}
	s.Update("/hel", noArgs)
	if !s.Visible() || len(s.Items()) != 1 {
		t.Fatalf("«/hel»: %+v", s.Items())
	}
	apply, ok := s.Accept()
	if !ok || apply != "/help " {
		t.Errorf("Accept = %q, %v; want «/help »", apply, ok)
	}
	// Полностью набранная команда — попап закрыт.
	s.Update("/help", noArgs)
	if s.Visible() {
		t.Errorf("точное совпадение не должно показывать попап: %+v", s.Items())
	}
	if s.UsageHint() != "/help" {
		t.Errorf("UsageHint = %q", s.UsageHint())
	}
	// Неизвестная команда — попап по фильтру (первая по короткому имени — /session).
	s.Update("/se", noArgs)
	if !s.Visible() || s.Items()[0].Apply != "/session " {
		t.Errorf("«/se» = %+v", s.Items())
	}
	// Точное имя команды — попап закрыт, usage в подсказке.
	s.Update("/session", noArgs)
	if s.Visible() {
		t.Errorf("точное имя не должно показывать попап: %+v", s.Items())
	}
	if !strings.HasPrefix(s.UsageHint(), "/session ") {
		t.Errorf("UsageHint /session = %q", s.UsageHint())
	}
	// Пробел после имени — попап команд закрывается, usage остаётся в подсказке.
	s.Update("/sessions ", noArgs)
	if s.Visible() {
		t.Errorf("после пробела попап команд не нужен: %+v", s.Items())
	}
	if s.UsageHint() != "/sessions [--workspace <dir>] [--project <name>] [--task <query>] | <id>" {
		t.Errorf("UsageHint после пробела = %q", s.UsageHint())
	}
	// Move по кругу.
	s.Update("/", noArgs)
	s.Move(-1)
	if s.SelectedIndex() != len(s.Items())-1 {
		t.Errorf("Move(-1) = %d", s.SelectedIndex())
	}
	s.Move(1)
	if s.SelectedIndex() != 0 {
		t.Errorf("Move(1) = %d", s.SelectedIndex())
	}
	s.Reset()
	if s.Visible() || s.UsageHint() != "" {
		t.Error("Reset должен закрывать попап")
	}
}

// TestSuggestTemplateCommands: дополнительные команды (шаблоны промптов)
// показываются в попапе с описанием и usage, не меняя встроенный реестр.
func TestSuggestTemplateCommands(t *testing.T) {
	s := NewSuggest()
	noArgs := func(string) []string { return nil }
	s.SetExtraCommands([]CommandSpec{
		{Name: "review", Usage: "/review <paths>", Desc: "Review changes"},
	})
	s.Update("/", noArgs)
	if len(s.Items()) != len(CommandSpecs())+1 {
		t.Fatalf("пунктов = %d, want %d", len(s.Items()), len(CommandSpecs())+1)
	}
	s.Update("/rev", noArgs)
	if !s.Visible() || len(s.Items()) != 1 {
		t.Fatalf("«/rev»: %+v", s.Items())
	}
	item := s.Items()[0]
	if item.Label != "/review" || item.Desc != "Review changes" || item.Apply != "/review " {
		t.Errorf("пункт шаблона = %+v", item)
	}
	if got := s.FooterHint("en"); got != "Review changes" {
		t.Errorf("FooterHint = %q", got)
	}
	s.Update("/review", noArgs)
	if s.Visible() {
		t.Errorf("точное совпадение не должно показывать попап: %+v", s.Items())
	}
	if s.UsageHint() != "/review <paths>" {
		t.Errorf("UsageHint = %q", s.UsageHint())
	}
	if len(CommandSpecs()) != 25 {
		t.Errorf("встроенный реестр изменился: %d", len(CommandSpecs()))
	}
}

// TestSuggestArgs: подсказка аргумента /sessions (id сессий) с фильтром по префиксу.
func TestSuggestArgs(t *testing.T) {
	cands := []string{"s-abc123", "s-def456", "s-abc999"}
	argFn := func(cmd string) []string {
		if cmd != "sessions" {
			return nil
		}
		return cands
	}
	s := NewSuggest()
	s.Update("/sessions ", argFn)
	if !s.Visible() || s.Mode() != suggestArgs {
		t.Fatalf("«/sessions » должен показывать кандидатов: mode=%d items=%+v", s.Mode(), s.Items())
	}
	if len(s.Items()) != 3 {
		t.Errorf("кандидатов = %d, want 3", len(s.Items()))
	}
	if apply, _ := s.Accept(); apply != "/sessions s-abc123 " {
		t.Errorf("Accept = %q", apply)
	}
	s.Update("/sessions s-abc", argFn)
	if len(s.Items()) != 2 {
		t.Errorf("фильтр по префиксу: %+v", s.Items())
	}
	s.Move(1)
	if apply, _ := s.Accept(); apply != "/sessions s-abc999 " {
		t.Errorf("Accept после Move = %q", apply)
	}
	// Точное совпадение с кандидатом скрывает попап — Enter выполнит команду.
	s.Update("/sessions s-abc123", argFn)
	if s.Visible() {
		t.Errorf("точный аргумент не должен показывать попап: %+v", s.Items())
	}
	s.Update("/sessions s-abc123 ", argFn)
	if s.Visible() {
		t.Errorf("точный аргумент с пробелом не должен показывать попап: %+v", s.Items())
	}
	// Нет совпадений — попап закрыт, но usage остаётся в подсказке.
	s.Update("/sessions zzz", argFn)
	if s.Visible() {
		t.Errorf("нет совпадений — попап не нужен: %+v", s.Items())
	}
	if s.UsageHint() != "/sessions [--workspace <dir>] [--project <name>] [--task <query>] | <id>" {
		t.Errorf("UsageHint = %q", s.UsageHint())
	}
	// Не-команда и многострочный ввод отключают попап.
	s.Update("привет", argFn)
	if s.Visible() {
		t.Error("обычный текст не должен открывать попап")
	}
	s.Update("/sessions \n", argFn)
	if s.Visible() {
		t.Error("многострочный ввод не должен открывать попап")
	}
}

// TestSuggestLines: рендер попапа, подсветка выбранного, прокрутка.
func TestSuggestLines(t *testing.T) {
	th := NewTheme("mono", nil)
	s := NewSuggest()
	cands := make([]string, 0, 20)
	for i := 0; i < 20; i++ {
		cands = append(cands, fmt.Sprintf("sess-%02d", i))
	}
	s.Update("/sessions ", func(string) []string { return cands })
	lines := s.Lines(40, th, "en")
	if len(lines) != suggestRows {
		t.Fatalf("строк попапа = %d, want %d", len(lines), suggestRows)
	}
	for _, ln := range lines {
		if w := StringWidth(ln); w != 40 {
			t.Errorf("строка попапа шириной %d: %q", w, ln)
		}
	}
	if !strings.Contains(strings.Join(lines, "\n"), "sess-00") {
		t.Error("первый кандидат не отрисован")
	}
	if !strings.Contains(lines[len(lines)-1], "↓") {
		t.Errorf("нет индикатора прокрутки вниз: %q", lines[len(lines)-1])
	}
	// Уходим в конец списка — окно прокручивается.
	for i := 0; i < len(cands)-1; i++ {
		s.Move(1)
	}
	lines = s.Lines(40, th, "en")
	if !strings.Contains(lines[0], "↑") {
		t.Errorf("нет индикатора прокрутки вверх: %q", lines[0])
	}
	if !strings.Contains(strings.Join(lines, "\n"), "sess-19") {
		t.Errorf("последний кандидат не виден: %q", lines)
	}
	// Описание выбранной команды — в подсказке футера.
	s2 := NewSuggest()
	s2.Update("/hel", func(string) []string { return nil })
	if got := s2.FooterHint("en"); got != "show this help" {
		t.Errorf("FooterHint = %q", got)
	}
	if got := s2.FooterHint("ru"); got != "эта справка" {
		t.Errorf("FooterHint (ru) = %q", got)
	}
	// Попап команд с цветом содержит SGR.
	dark := NewTheme("dark", map[string]string{})
	colored := s2.Lines(40, dark, "en")
	if len(colored) != 1 || !strings.Contains(colored[0], "\x1b[") {
		t.Errorf("цветной попап: %q", colored)
	}
}

// TestOverlayMarkerWideAtom: маркер прокрутки занимает одну колонку и не меняет
// ширину строки, даже если попадает на широкий символ (две колонки).
func TestOverlayMarkerWideAtom(t *testing.T) {
	line := "abc😀defg" // 😀 занимает колонки 3 и 4, всего 9 колонок
	if w := StringWidth(line); w != 9 {
		t.Fatalf("ширина строки = %d, ожидалось 9", w)
	}
	cases := []struct {
		name string
		col  int
		want string
	}{
		{"начало широкого атома", 3, "abc↓ defg"},
		{"середина широкого атома", 4, "abc ↓defg"},
		{"первая колонка", 0, "↓bc😀defg"},
		{"последняя колонка", 8, "abc😀def↓"},
	}
	for _, tc := range cases {
		got := overlayMarker(line, "↓", tc.col)
		if got != tc.want {
			t.Errorf("%s: overlayMarker = %q, ожидалось %q", tc.name, got, tc.want)
		}
		if w := StringWidth(got); w != StringWidth(line) {
			t.Errorf("%s: ширина строки = %d, ожидалось %d (%q)", tc.name, w, StringWidth(line), got)
		}
	}
}

// TestSuggestLinesWideLabels: строки попапа с широкими символами сохраняют
// ширину и при индикаторах прокрутки ↑/↓.
func TestSuggestLinesWideLabels(t *testing.T) {
	th := NewTheme("mono", nil)
	for _, width := range []int{20, 21, 40} {
		s := NewSuggest()
		s.mode = suggestCommands
		for i := 0; i < 12; i++ {
			s.items = append(s.items, SuggestItem{
				Label: strings.Repeat("😀", 3) + fmt.Sprintf("%02d", i),
				Desc:  "описание 😀",
			})
		}
		s.rows = 3
		s.sel = 6
		s.clampOffset()
		lines := s.Lines(width, th, "en")
		if len(lines) != 3 {
			t.Fatalf("width=%d: строк попапа %d, ожидалось 3: %q", width, len(lines), lines)
		}
		if !strings.Contains(lines[0], "↑") || !strings.Contains(lines[len(lines)-1], "↓") {
			t.Fatalf("width=%d: нет индикаторов прокрутки: %q", width, lines)
		}
		for i, ln := range lines {
			if w := StringWidth(ln); w != width {
				t.Errorf("width=%d: строка %d шириной %d: %q", width, i, w, ln)
			}
		}
	}
}
