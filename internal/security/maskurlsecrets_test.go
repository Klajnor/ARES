package security

import (
	"strings"
	"testing"
)

func TestMaskURLSecrets(t *testing.T) {
	raw := "https://user:secretpass@api.example.com/v1/chat?key=sk-query-secret&api-version=2024-10-21&token=tok-secret-xyz"
	got := MaskURLSecrets(raw)
	for _, leak := range []string{"secretpass", "sk-query-secret", "tok-secret-xyz", "user:secretpass"} {
		if strings.Contains(got, leak) {
			t.Errorf("MaskURLSecrets(%q) = %q, утечка %q", raw, got, leak)
		}
	}
	for _, want := range []string{"***", "api-version=2024-10-21", "api.example.com", "?"} {
		if !strings.Contains(got, want) {
			t.Errorf("MaskURLSecrets(%q) = %q, нет %q", raw, got, want)
		}
	}

	// Зарегистрированный секрет в нестандартном query-параметре маскируется через Redact.
	registered := "registered-url-secret-abcdef-123456"
	RegisterSecret(registered)
	got = MaskURLSecrets("https://api.example.com/v1?customparam=" + registered + "&x=1")
	if strings.Contains(got, registered) {
		t.Errorf("зарегистрированный секрет не замаскирован: %q", got)
	}
	if !strings.Contains(got, "***") || !strings.Contains(got, "x=1") {
		t.Errorf("MaskURLSecrets(registered) = %q, want *** и x=1", got)
	}

	// Все секретные имена query-параметров (регистронезависимо) → ***, несекретные остаются.
	for _, key := range []string{
		"key", "api_key", "apikey", "api-key", "token", "access_token", "auth_token",
		"authorization", "password", "secret", "sig", "signature", "KEY", "Api_Key", "Token",
	} {
		in := "https://x.example/path?" + key + "=leakvalue123&keep=ok"
		out := MaskURLSecrets(in)
		if strings.Contains(out, "leakvalue123") {
			t.Errorf("%s: значение не замаскировано: %q", key, out)
		}
		if !strings.Contains(out, "keep=ok") || !strings.Contains(out, "***") {
			t.Errorf("%s: потеряны *** или keep=ok: %q", key, out)
		}
	}

	// URL без секретов не ломается и не паникует; нестандартные строки тоже.
	for _, in := range []string{
		"https://api.deepseek.com/chat/completions",
		"https://x.example/v1?api-version=2024-10-21",
		"",
		":// bad %%",
		"not a url user:pass@host/path?key=abc",
	} {
		out := MaskURLSecrets(in)
		if strings.Contains(out, "pass@host") || strings.Contains(out, "key=abc") {
			t.Errorf("MaskURLSecrets(%q) = %q, секрет не замаскирован", in, out)
		}
	}
	if out := MaskURLSecrets("https://api.deepseek.com/chat/completions"); out != "https://api.deepseek.com/chat/completions" {
		t.Errorf("URL без секретов изменён: %q", out)
	}
}

// TestMaskURLSecretsAllSegments: маскируются секретные параметры ВО ВСЕХ query- и
// fragment-сегментах текста, а не только после первого '?' (утечка в превью команд,
// составных ошибках и '#'-фрагментах).
func TestMaskURLSecretsAllSegments(t *testing.T) {
	const secret = "SECRET-leak-value-987654"
	cases := []struct {
		name      string
		in        string
		leaks     []string // не должно остаться в выводе
		wants     []string // должно остаться в выводе
		unchanged bool     // текст не должен меняться вовсе
	}{
		{
			// Сценарий превью команды shell_exec: '?' раньше URL сломал бы разбор.
			name:  "вопрос в тексте перед URL",
			in:    `echo "why?"; curl "https://api.example.com/v1?api_key=` + secret + `"`,
			leaks: []string{secret},
			wants: []string{"api_key=***", `echo "why?"`, `https://api.example.com/v1`},
		},
		{
			name:  "два URL в одном тексте",
			in:    `Get "https://a.example/?x=1": Get "https://b.example/?token=` + secret + `"`,
			leaks: []string{secret},
			wants: []string{"x=1", "token=***", "https://a.example/?x=1"},
		},
		{
			name:  "fragment с access_token",
			in:    `https://api.example.com/cb#access_token=` + secret,
			leaks: []string{secret},
			wants: []string{"#access_token=***"},
		},
		{
			name:  "fragment token + state",
			in:    `https://api.example.com/cb#token=` + secret + `&state=ok`,
			leaks: []string{secret},
			wants: []string{"#token=***&state=ok"},
		},
		{
			name:  "вложенный URL в значении параметра",
			in:    `https://proxy.example/redirect?next=https://a.example/?token=` + secret + `&x=1`,
			leaks: []string{secret},
			wants: []string{"token=***", "next=https://a.example/", "x=1"},
		},
		{
			name:  "смешанный регистр и percent-encoding имени",
			in:    "https://api.example.com/v1?Api%5FKey=" + secret + "&Keep=1",
			leaks: []string{secret},
			wants: []string{"Api%5FKey=***", "Keep=1"},
		},
		{
			name:  "query и fragment в одном URL",
			in:    "https://api.example.com/v1?key=" + secret + "#token=" + secret + "&state=ok",
			leaks: []string{secret},
			wants: []string{"key=***", "#token=***", "state=ok"},
		},
		{
			name:  "несколько секретных параметров подряд",
			in:    "https://api.example.com/v1?token=" + secret + "&password=" + secret + "&api_key=" + secret,
			leaks: []string{secret},
			wants: []string{"token=***&password=***&api_key=***"},
		},
		{
			name:      "пустой параметр и параметр без =",
			in:        "https://api.example.com/v1?&&token&",
			wants:     []string{"https://api.example.com/v1?&&token&"},
			unchanged: true,
		},
		{
			name:      "пустой query и пустой fragment",
			in:        "https://api.example.com/v1? and https://a.example/#",
			wants:     []string{"https://api.example.com/v1? and https://a.example/#"},
			unchanged: true,
		},
		{
			name:      "проза с '?' без секретов не искажается",
			in:        `why? what? https://x.example/v1?api-version=2024-10-21#frag ok?`,
			wants:     []string{`why? what? https://x.example/v1?api-version=2024-10-21#frag ok?`},
			unchanged: true,
		},
		{
			name:      "обычный текст без '?' и '#'",
			in:        "llm: connection refused (host api.example.com:443)",
			wants:     []string{"llm: connection refused (host api.example.com:443)"},
			unchanged: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := MaskURLSecrets(tc.in)
			for _, leak := range tc.leaks {
				if strings.Contains(got, leak) {
					t.Errorf("MaskURLSecrets(%q) = %q, утечка %q", tc.in, got, leak)
				}
			}
			for _, want := range tc.wants {
				if !strings.Contains(got, want) {
					t.Errorf("MaskURLSecrets(%q) = %q, нет %q", tc.in, got, want)
				}
			}
			if tc.unchanged && got != tc.in {
				t.Errorf("MaskURLSecrets(%q) = %q, текст без секретов изменён", tc.in, got)
			}
		})
	}
}

// TestMaskURLSecretsPathologicalInputs: любой вход (включая вложенные '?'/'#' и мусор)
// обрабатывается без паники и зацикливания.
func TestMaskURLSecretsPathologicalInputs(t *testing.T) {
	const secret = "SECRET-pathological-123456"
	for _, in := range []string{
		"", "?", "#", "??", "##", "?=", "?#&=", "%", "%zz?token=" + secret, "?token=" + secret,
		strings.Repeat("?", 200),
		"?a=1&" + strings.Repeat("?a=1&", 200) + "token=" + secret,
		"?a=" + strings.Repeat("?b=", 100) + "?token=" + secret,
		"?next=?next=?next=https://a.example/?token=" + secret,
		"https://a.example/?token=" + secret + "\nhttps://b.example/#key=" + secret,
		"<a href=\"https://a.example/?key=" + secret + "\">x</a>",
		"https://a.example/?token=" + secret + "'suffix",
	} {
		got := MaskURLSecrets(in)
		if strings.Contains(got, secret) {
			t.Errorf("MaskURLSecrets(%q) = %q, утечка секрета", in, got)
		}
	}
}
