package security

import (
	"reflect"
	"strings"
	"testing"
)

func TestSecretValuesFrom(t *testing.T) {
	env := []string{
		"AI_API_KEY=sk-ai-1234",
		"ARES_API_KEY=ares-key",
		"ARES_WORKER_API_KEY=sk-worker-long-key",
		"ARES_VERY_SMART_API_KEY=abc", // короче 4 — игнорируется
		"ARES_DATA_DIR=./data",
		"ARES_API_KEY_EXTRA=nope",
		"OTHER=sk-other",
		"DEEPSEEK_API_KEY=sk-old-name",
		"OPENCODE_API_KEY=oc-key-5555",
		"REDMINE_API_KEY=rm-key-6666",
		"AI_API_KEY_SHORT=x",
		"GITHUB_TOKEN=ghp_abcdef1234567890", // длинный с буквами — маскируется
		"BUILD_TOKEN=20261227",              // только цифры — НЕ маскируется
		"REDMINE_TOKEN=12345678",            // короче 12 — НЕ маскируется
		"API_KEY=no-prefix",                 // без префикса имени — НЕ маскируется
		"openai_api_key=sk-lower-api-key",   // имя в нижнем регистре — маскируется (Windows)
	}
	got := SecretValuesFrom(env)
	want := []string{"ghp_abcdef1234567890", "sk-worker-long-key", "sk-lower-api-key", "oc-key-5555", "rm-key-6666", "sk-old-name", "sk-ai-1234", "ares-key"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("SecretValuesFrom = %v, want %v", got, want)
	}
}

func TestRedactWithLongestFirst(t *testing.T) {
	secrets := []string{"sk-worker-long-key", "sk-worker"}
	text := "key=sk-worker-long-key and sk-worker"
	got := RedactWith(text, secrets)
	if strings.Contains(got, "sk-worker") {
		t.Fatalf("секрет остался в тексте: %q", got)
	}
	if got != "key=*** and ***" {
		t.Fatalf("got %q", got)
	}
}

func TestMaskURL(t *testing.T) {
	cases := map[string]string{
		"https://user:secret@github.com/o/r.git":      "https://***@github.com/o/r.git",
		"https://token@github.com/o/r":                "https://***@github.com/o/r",
		"https://github.com/o/r.git":                  "https://github.com/o/r.git",
		"git@github.com:o/r.git":                      "git@github.com:o/r.git",
		`C:\repos\ares.git`:                           `C:\repos\ares.git`,
		"error pushing to https://u:p@host/x then ok": "error pushing to https://***@host/x then ok",
		// нестандартные формы URL: без схемы, с пустым host, без схемы вовсе
		"://user:secretpass@host/x":      "://***@host/x",
		"http:///user:secretpass@host/x": "http:///***@host/x",
		"user:secretpass@host/x":         "***@host/x",
		"ftp://user:pass@host/x":         "ftp://***@host/x",
		"http://token@host/x":            "http://***@host/x",
		// username-only токен при лишнем/недостающем слэше после схемы
		"http:///tokensecret@host/x": "http:///***@host/x",
		"http:/tokensecret@host/x":   "http:/***@host/x",
		"ftp:///tokensecret@host/x":  "ftp:///***@host/x",
		// обычный email и mailto не задеваются
		"user@example.com":            "user@example.com",
		"first.last@mail.example.com": "first.last@mail.example.com",
		"mailto:user@example.com":     "mailto:user@example.com",
		// пути Windows, file:// и нормальные URL не искажаются
		"C:/foo@bar":                    "C:/foo@bar",
		"C:/repos/ares.git":             "C:/repos/ares.git",
		"file:///etc/passwd":            "file:///etc/passwd",
		"file:///C:/repos/ares.git":     "file:///C:/repos/ares.git",
		"https://example.com/path@file": "https://example.com/path@file",
	}
	for in, want := range cases {
		if got := MaskURL(in); got != want {
			t.Errorf("MaskURL(%q) = %q, want %q", in, got, want)
		}
	}
	text := "fatal: unable to access 'https://user:secret@github.com/o/r.git/': 403"
	got := MaskURLs(text)
	if strings.Contains(got, "secret") || !strings.Contains(got, "https://***@github.com/o/r.git/") {
		t.Errorf("MaskURLs = %q", got)
	}
	mixed := `bad ://user:secretpass@host/x and http:///u:p@h/y and u:p@h/z, mail user@example.com`
	got = MaskURLs(mixed)
	if strings.Contains(got, "secretpass") || strings.Contains(got, "u:p") {
		t.Errorf("MaskURLs пропустил credentials: %q", got)
	}
	if !strings.Contains(got, "user@example.com") {
		t.Errorf("MaskURLs задел обычный email: %q", got)
	}
	slashes := `bad http:///tokensecret@host/x and http:/token2@h/y and ftp:///token3@h/z ok`
	got = MaskURLs(slashes)
	for _, secret := range []string{"tokensecret", "token2", "token3"} {
		if strings.Contains(got, secret) {
			t.Errorf("MaskURLs пропустил username-only токен %q: %q", secret, got)
		}
	}
}

func TestRedactAndRedactAny(t *testing.T) {
	t.Setenv("ARES_REVIEWER_API_KEY", "sk-test-secret-777")
	if got := Redact("token sk-test-secret-777"); got != "token ***" {
		t.Fatalf("Redact = %q", got)
	}
	input := map[string]any{
		"a": "sk-test-secret-777",
		"b": []any{"x sk-test-secret-777", 42.0},
		"c": map[string]any{"d": "sk-test-secret-777!"},
	}
	got := RedactAny(input).(map[string]any)
	want := map[string]any{
		"a": "***",
		"b": []any{"x ***", 42.0},
		"c": map[string]any{"d": "***!"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("RedactAny = %#v, want %#v", got, want)
	}
}
