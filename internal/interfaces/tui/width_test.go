package tui

import (
	"strings"
	"testing"
)

func TestRuneWidth(t *testing.T) {
	cases := []struct {
		r    rune
		want int
	}{
		{'a', 1},
		{'я', 1},
		{'Ж', 1},
		{' ', 1},
		{'中', 2},
		{'日', 2},
		{'한', 2},
		{'😀', 2},
		{'\u0301', 0}, // комбинирующий акцент
		{'\n', 0},
		{'\t', 0},
		{0, 0},
	}
	for _, tc := range cases {
		if got := RuneWidth(tc.r); got != tc.want {
			t.Errorf("RuneWidth(%q) = %d, want %d", tc.r, got, tc.want)
		}
	}
}

func TestStringWidth(t *testing.T) {
	cases := []struct {
		name string
		s    string
		want int
	}{
		{"латиница", "hello", 5},
		{"кириллица", "привет", 6},
		{"широкие", "中文字", 6},
		{"смешанные", "a中b", 4},
		{"ansi", "\x1b[31mred\x1b[0m", 3},
		{"truecolor", "\x1b[38;2;1;2;3mabc\x1b[0m", 3},
		{"фон", "\x1b[48;5;24mabc\x1b[0m", 3},
		{"пустая", "", 0},
		{"комбинирующая", "e\u0301", 1},
	}
	for _, tc := range cases {
		if got := StringWidth(tc.s); got != tc.want {
			t.Errorf("%s: StringWidth(%q) = %d, want %d", tc.name, tc.s, got, tc.want)
		}
	}
}

func TestWordWrap(t *testing.T) {
	cases := []struct {
		name  string
		text  string
		width int
		want  []string
	}{
		{"короткая", "привет", 20, []string{"привет"}},
		{"латиница по словам", "one two three", 7, []string{"one two", "three"}},
		{"кириллица по словам", "привет мир", 7, []string{"привет", "мир"}},
		{"широкие символы", "中文字中文字", 4, []string{"中文", "字中", "文字"}},
		{"длинное слово рвётся", "abcdefghij", 4, []string{"abcd", "efgh", "ij"}},
		{"переводы строк", "a\nb", 10, []string{"a", "b"}},
		{"пустая строка", "", 10, []string{""}},
		{"пробелы на переносе", "aa bb cc", 5, []string{"aa bb", "cc"}},
		{"с цветом", "\x1b[31mone two three\x1b[0m", 7,
			[]string{"\x1b[31mone two\x1b[0m", "\x1b[31mthree\x1b[0m"}},
	}
	for _, tc := range cases {
		got := WordWrap(tc.text, tc.width)
		if len(got) != len(tc.want) {
			t.Errorf("%s: WordWrap(%q, %d) = %q, want %q", tc.name, tc.text, tc.width, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("%s: строка %d = %q, want %q", tc.name, i, got[i], tc.want[i])
			}
			if StringWidth(got[i]) > tc.width {
				t.Errorf("%s: строка %d шире %d: %q", tc.name, i, tc.width, got[i])
			}
		}
	}
}

func TestTruncate(t *testing.T) {
	cases := []struct {
		name  string
		text  string
		width int
		want  string
	}{
		{"влезает", "hello", 10, "hello"},
		{"ровно", "hello", 5, "hello"},
		{"усечение", "hello world", 6, "hello…"},
		{"кириллица", "привет", 4, "при…"},
		{"широкие", "中文字", 4, "中…"},
		{"нулевая ширина", "hello", 0, ""},
		{"с цветом", "\x1b[31mhello world\x1b[0m", 6, "\x1b[31mhello…\x1b[0m"},
	}
	for _, tc := range cases {
		got := Truncate(tc.text, tc.width)
		if got != tc.want {
			t.Errorf("%s: Truncate(%q, %d) = %q, want %q", tc.name, tc.text, tc.width, got, tc.want)
		}
		if tc.width > 0 && StringWidth(got) > tc.width {
			t.Errorf("%s: результат шире %d: %q", tc.name, tc.width, got)
		}
	}
}

func TestPad(t *testing.T) {
	cases := []struct {
		name      string
		text      string
		width     int
		wantRight string
		wantLeft  string
	}{
		{"обычный", "ab", 5, "ab   ", "   ab"},
		{"ровно", "abcde", 5, "abcde", "abcde"},
		{"кириллица", "аб", 4, "аб  ", "  аб"},
		{"широкие", "中", 4, "中  ", "  中"},
		{"усечение", "abcdefgh", 4, "abc…", "abc…"},
		{"с цветом", "\x1b[31mab\x1b[0m", 4, "\x1b[31mab\x1b[0m  ", "  \x1b[31mab\x1b[0m"},
	}
	for _, tc := range cases {
		if got := PadRight(tc.text, tc.width); got != tc.wantRight {
			t.Errorf("%s: PadRight(%q, %d) = %q, want %q", tc.name, tc.text, tc.width, got, tc.wantRight)
		}
		if got := PadLeft(tc.text, tc.width); got != tc.wantLeft {
			t.Errorf("%s: PadLeft(%q, %d) = %q, want %q", tc.name, tc.text, tc.width, got, tc.wantLeft)
		}
		if got := PadRight(tc.text, tc.width); StringWidth(got) != tc.width {
			t.Errorf("%s: ширина PadRight = %d, want %d", tc.name, StringWidth(got), tc.width)
		}
	}
}

// TestWordWrapKeepsEscapes проверяет, что escape-последовательности не рвутся.
func TestWordWrapKeepsEscapes(t *testing.T) {
	text := "\x1b[38;5;99m" + strings.Repeat("слово ", 12) + "\x1b[0m"
	wrapped := WordWrap(text, 20)
	if len(wrapped) < 2 {
		t.Fatalf("ожидался перенос: %q", wrapped)
	}
	for i, line := range wrapped {
		if strings.Count(line, "\x1b[") == 0 {
			t.Errorf("строка %d потеряла цвет: %q", i, line)
		}
		// Каждая последовательность в строке завершена.
		if c := strings.Count(line, "\x1b["); c > 0 && !strings.HasSuffix(line, "\x1b[0m") {
			t.Errorf("строка %d не завершена сбросом: %q", i, line)
		}
		if w := StringWidth(line); w > 20 {
			t.Errorf("строка %d шире 20 (%d): %q", i, w, line)
		}
	}
}
