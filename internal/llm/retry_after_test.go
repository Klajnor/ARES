package llm

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRetryAfterDuration(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		h    string
		want time.Duration
	}{
		{"empty", "", 0},
		{"zero", "0", 0},
		{"negative", "-5", 0},
		{"seconds", "2", 2 * time.Second},
		{"trim spaces", "  7  ", 7 * time.Second},
		{"cap huge seconds", "999", 120 * time.Second},
		{"overflow number", "99999999999999999999", 0},
		{"http date future", now.Add(30 * time.Second).Format(http.TimeFormat), 30 * time.Second},
		{"http date past", now.Add(-30 * time.Second).Format(http.TimeFormat), 0},
		{"http date cap", now.Add(10 * time.Minute).Format(http.TimeFormat), 120 * time.Second},
		{"garbage", "soon", 0},
	}
	for _, tc := range cases {
		if got := retryAfterDuration(tc.h, now); got != tc.want {
			t.Errorf("retryAfterDuration(%q) = %v, want %v", tc.h, got, tc.want)
		}
	}
}

// TestHTTPErrorCarriesRetryAfter: все 4 пути (OpenAI Chat/ChatStream, Anthropic Chat/ChatStream)
// возвращают *HTTPError с StatusCode и RetryAfter из заголовка Retry-After, сохраняя прежний
// текст ошибки и маскирование секретов в URL/теле.
func TestHTTPErrorCarriesRetryAfter(t *testing.T) {
	errBody := `{"error":{"message":"rate limited"}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "2")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(errBody))
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	base := "http://user:urlpassword123@" + host + "/v1?key=topsecretkey999"

	type call struct {
		name     string
		provider string
		stream   bool
	}
	for _, tc := range []call{
		{"openai chat", "openai", false},
		{"openai stream", "openai", true},
		{"anthropic chat", "anthropic", false},
		{"anthropic stream", "anthropic", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := NewClient("sk-client-secret-777", base, "m")
			c.Provider = tc.provider
			c.HTTPClient = srv.Client()
			var err error
			if tc.stream {
				_, err = c.ChatStream(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{}, func(StreamDelta) {})
			} else {
				_, err = c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{})
			}
			if err == nil {
				t.Fatal("ожидалась ошибка 429")
			}
			var he *HTTPError
			if !errors.As(err, &he) {
				t.Fatalf("errors.As(*HTTPError) не сработал: %T %v", err, err)
			}
			if he.StatusCode != http.StatusTooManyRequests {
				t.Errorf("StatusCode = %d, want 429", he.StatusCode)
			}
			if he.RetryAfter != 2*time.Second {
				t.Errorf("RetryAfter = %v, want 2s", he.RetryAfter)
			}
			if got := he.Error(); got != err.Error() {
				t.Errorf("HTTPError.Error() != err.Error(): %q vs %q", got, err.Error())
			}
			text := err.Error()
			for _, want := range []string{"LLM: HTTP 429", "(url: ", "rate limited"} {
				if !strings.Contains(text, want) {
					t.Errorf("err = %q, want substring %q", text, want)
				}
			}
			for _, secret := range []string{"urlpassword123", "topsecretkey999", "sk-client-secret-777"} {
				if strings.Contains(text, secret) {
					t.Errorf("секрет %q не замаскирован в ошибке: %q", secret, text)
				}
			}
		})
	}
}

func TestHTTPErrorRetryAfterHTTPDate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", time.Now().UTC().Add(30*time.Second).Format(http.TimeFormat))
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":"overloaded"}`))
	}))
	defer srv.Close()
	c := NewClient("sk-test", srv.URL, "m")
	c.HTTPClient = srv.Client()
	_, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{})
	var he *HTTPError
	if !errors.As(err, &he) {
		t.Fatalf("errors.As(*HTTPError): %T %v", err, err)
	}
	if he.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("StatusCode = %d, want 503", he.StatusCode)
	}
	if he.RetryAfter < 25*time.Second || he.RetryAfter > 31*time.Second {
		t.Errorf("RetryAfter (HTTP-дата +30s) = %v, want ~30s", he.RetryAfter)
	}
}
