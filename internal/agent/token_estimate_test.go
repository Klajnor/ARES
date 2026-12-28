package agent

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// TestEstimateTextTokensASCIIUnchanged: для чистого ASCII оценка ровно прежняя — (len+3)/4.
func TestEstimateTextTokensASCIIUnchanged(t *testing.T) {
	samples := []string{
		"",
		"a",
		"ab",
		"abc",
		"abcd",
		"abcde",
		"hello world",
		strings.Repeat("a", 100),
		strings.Repeat("abcd", 1024) + "x", // 4097
		`{"role":"assistant","tool_calls":[{"id":"call_1","function":{"name":"test","arguments":"{}"}}]}`,
		"func main() {\n\tfmt.Println(\"hi\")\n}\n",
	}
	for _, s := range samples {
		if got, want := estimateTextTokens(s), (len(s)+3)/4; got != want {
			t.Errorf("estimateTextTokens(len=%d) = %d, want прежнюю ASCII-формулу %d", len(s), got, want)
		}
	}
}

// TestEstimateTextTokensCyrillic: кириллица больше не занижается в ~4 раза — ≈0.6 токена/символ,
// оценка ~пропорциональна длине.
func TestEstimateTextTokensCyrillic(t *testing.T) {
	s := strings.Repeat("привет ", 150) // 900 кириллических букв + 150 пробелов
	runes := utf8.RuneCountInString(s)
	got := estimateTextTokens(s)
	old := (runes + 3) / 4
	if got <= old {
		t.Fatalf("оценка кириллицы = %d, want больше старой %d", got, old)
	}
	ratio := float64(got) / float64(old)
	if ratio < 2.0 || ratio > 2.8 {
		t.Errorf("отношение к старой оценке = %.2f, want 2.0..2.8", ratio)
	}
	cyrRunes := 900
	if float64(got) < 0.55*float64(cyrRunes) || float64(got) > 0.65*float64(cyrRunes) {
		t.Errorf("кириллица: оценка = %d на %d букв, want ≈0.6 токена/символ", got, cyrRunes)
	}
	if dbl := estimateTextTokens(s + s); dbl < 2*got-2 || dbl > 2*got+2 {
		t.Errorf("удвоение текста: оценка = %d, want ≈%d (±2)", dbl, 2*got)
	}
}

// TestEstimateTextTokensCJK: CJK (иероглифы, кана, хангыль) и эмодзи ≈1 токен/символ.
func TestEstimateTextTokensCJK(t *testing.T) {
	cases := []struct {
		name string
		s    string
	}{
		{"han", strings.Repeat("你好世界", 25)}, // 100 рун
		{"hiragana", strings.Repeat("あいうえお", 20)},
		{"katakana", strings.Repeat("アイウエオ", 20)},
		{"hangul", strings.Repeat("한국어", 20)},
		{"emoji", strings.Repeat("😀", 50)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runes := utf8.RuneCountInString(tc.s)
			got := estimateTextTokens(tc.s)
			if float64(got) < 0.8*float64(runes) || float64(got) > 1.3*float64(runes) {
				t.Errorf("%s: оценка = %d на %d рун, want 0.8..1.3 токена/руну", tc.name, got, runes)
			}
		})
	}
	// Смешанная строка: русский + английский код + markdown — оценка положительна, больше
	// старой формулы на русском объёме, и неубывает при добавлении символов.
	s := "Привет, мир! This is English code: func main() { return 1 } — готово.\n```go\nfmt.Println(\"привет\")\n```"
	got := estimateTextTokens(s)
	old := (utf8.RuneCountInString(s) + 3) / 4
	if got <= 0 || got <= old {
		t.Errorf("смешанная строка: оценка = %d (старая %d), want > старой и > 0", got, old)
	}
	prefix := ""
	prev := estimateTextTokens(prefix)
	for _, r := range s {
		prefix += string(r)
		cur := estimateTextTokens(prefix)
		if cur < prev {
			t.Fatalf("немонотонно при добавлении %q: %d -> %d", r, prev, cur)
		}
		prev = cur
	}
}
