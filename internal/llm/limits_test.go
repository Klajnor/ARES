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

// TestChatResponseBodyTooLarge: 2xx-ответ больше maxResponseBodyBytes — ошибка llm.responseTooLarge
// (без молчаливой обрезки и без парсинга битого JSON).
func TestChatResponseBodyTooLarge(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(strings.Repeat("x", maxResponseBodyBytes+1)))
	}))
	defer srv.Close()
	client := NewClient("sk", srv.URL, "m")
	client.HTTPClient = srv.Client()
	client.Timeout = 30 * time.Second
	_, err := client.Chat(context.Background(), nil, ChatOptions{})
	if err == nil {
		t.Fatal("ожидалась ошибка размера тела")
	}
	if !strings.Contains(err.Error(), "too large") || !strings.Contains(err.Error(), "32") {
		t.Errorf("err = %v", err)
	}
}

// TestChatStreamPlainJSONBodyTooLarge: plain-JSON fallback в scanStream (провайдер проигнорировал
// stream) тоже ограничен maxResponseBodyBytes.
func TestChatStreamPlainJSONBodyTooLarge(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("{\n" + strings.Repeat(" ", maxResponseBodyBytes+10) + "}"))
	}))
	defer srv.Close()
	client := NewClient("sk", srv.URL, "m")
	client.HTTPClient = srv.Client()
	client.Timeout = 30 * time.Second
	_, err := client.ChatStream(context.Background(), nil, ChatOptions{}, nil)
	if err == nil {
		t.Fatal("ожидалась ошибка размера тела")
	}
	if !strings.Contains(err.Error(), "too large") || !strings.Contains(err.Error(), "32") {
		t.Errorf("err = %v", err)
	}
}

// TestChatHTTPErrorHugeBodyCapped: тело не-2xx читается с лимитом maxErrorBodyBytes;
// *HTTPError со статусом сохраняется, текст короткий.
func TestChatHTTPErrorHugeBodyCapped(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(strings.Repeat("x", maxErrorBodyBytes*4)))
	}))
	defer srv.Close()
	client := NewClient("sk", srv.URL, "m")
	client.HTTPClient = srv.Client()
	client.Timeout = 30 * time.Second
	_, err := client.Chat(context.Background(), nil, ChatOptions{})
	if err == nil {
		t.Fatal("ожидалась ошибка")
	}
	var httpErr *HTTPError
	if !errors.As(err, &httpErr) || httpErr.StatusCode != http.StatusInternalServerError {
		t.Errorf("ожидался *HTTPError 500, got %v", err)
	}
	if len(err.Error()) > 700 {
		t.Errorf("тело ошибки не усечено: %d", len(err.Error()))
	}
	if strings.Contains(err.Error(), "too large") {
		t.Errorf("не-2xx не должен давать ошибку размера: %v", err)
	}
}

// TestChatStreamHTTPErrorHugeBodyCapped: streaming-путь (chatOpenAIStream) читает тело не-2xx
// с лимитом maxErrorBodyBytes.
func TestChatStreamHTTPErrorHugeBodyCapped(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(strings.Repeat("x", maxErrorBodyBytes*4)))
	}))
	defer srv.Close()
	client := NewClient("sk", srv.URL, "m")
	client.HTTPClient = srv.Client()
	client.Timeout = 30 * time.Second
	_, err := client.ChatStream(context.Background(), nil, ChatOptions{}, nil)
	if err == nil {
		t.Fatal("ожидалась ошибка")
	}
	var httpErr *HTTPError
	if !errors.As(err, &httpErr) || httpErr.StatusCode != http.StatusInternalServerError {
		t.Errorf("ожидался *HTTPError 500, got %v", err)
	}
	if len(err.Error()) > 700 {
		t.Errorf("тело ошибки не усечено: %d", len(err.Error()))
	}
	if strings.Contains(err.Error(), "too large") {
		t.Errorf("не-2xx не должен давать ошибку размера: %v", err)
	}
}
