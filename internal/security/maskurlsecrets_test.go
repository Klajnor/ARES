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
