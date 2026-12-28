package llm

import (
	"strings"
	"testing"
)

// TestAuthHTTPErrorHintLocalized: подсказка 401/403 локализуется по ARES_LANG,
// а не вставляется жёстко по-русски; при EN нет кириллицы.
func TestAuthHTTPErrorHintLocalized(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	en := newHTTPError("openai", 401, []byte(`{"error":{"message":"Invalid credential"}}`), "https://example.test/v1/chat/completions", "")
	msg := en.Error()
	for _, want := range []string{"401", "AI_API_KEY", "Providers"} {
		if !strings.Contains(msg, want) {
			t.Errorf("EN 401 hint missing %q: %s", want, msg)
		}
	}
	if strings.Contains(msg, "проверьте ключ") || strings.Contains(msg, "Провайдер") {
		t.Errorf("EN 401 hint contains hardcoded Russian text: %s", msg)
	}

	t.Setenv("ARES_LANG", "ru")
	ru := newHTTPError("openai", 401, []byte(`{"error":{"message":"Invalid credential"}}`), "https://example.test/v1/chat/completions", "")
	rmsg := ru.Error()
	for _, want := range []string{"401", "AI_API_KEY", "Providers", "отозван"} {
		if !strings.Contains(rmsg, want) {
			t.Errorf("RU 401 hint missing %q: %s", want, rmsg)
		}
	}

	t.Setenv("ARES_LANG", "en")
	anth := newHTTPError("anthropic", 403, []byte(`{"error":{"message":"forbidden"}}`), "https://example.test/v1/messages", "")
	amsg := anth.Error()
	for _, want := range []string{"403", "AI_API_KEY", "x-api-key", "Providers"} {
		if !strings.Contains(amsg, want) {
			t.Errorf("EN anthropic 403 hint missing %q: %s", want, amsg)
		}
	}
	if strings.Contains(amsg, "проверьте") {
		t.Errorf("EN anthropic 403 hint contains hardcoded Russian text: %s", amsg)
	}
}
