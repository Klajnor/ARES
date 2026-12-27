package llm

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ares/internal/security"
)

const deepSeekAuthErrorBody = `{"error":{"message":"Authentication Fails, Your api key: ****abcd is invalid (request_id: req-1)"}}`

// TestAPIErrorIncludesRequestURL: 401 (DeepSeek-подобное тело) на всех 4 путях содержит
// HTTP 401, текст провайдера, фактический URL запроса и подсказку по ключу.
func TestAPIErrorIncludesRequestURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(deepSeekAuthErrorBody))
	}))
	defer srv.Close()

	newOpenAI := func() *Client {
		c := NewClient("sk-bad", srv.URL, "m")
		c.HTTPClient = srv.Client()
		return c
	}
	newAnth := func() *Client {
		c := newAnthropicClient(srv.URL)
		c.HTTPClient = srv.Client()
		return c
	}
	paths := []struct {
		name   string
		client func() *Client
		stream bool
		url    string
	}{
		{"openai non-stream", newOpenAI, false, srv.URL + "/chat/completions"},
		{"openai stream", newOpenAI, true, srv.URL + "/chat/completions"},
		{"anthropic non-stream", newAnth, false, srv.URL + "/v1/messages"},
		{"anthropic stream", newAnth, true, srv.URL + "/v1/messages"},
	}
	msgs := []Message{{Role: "user", Content: "hi"}}
	for _, tc := range paths {
		t.Run(tc.name, func(t *testing.T) {
			c := tc.client()
			var err error
			if tc.stream {
				_, err = c.ChatStream(context.Background(), msgs, ChatOptions{}, nil)
			} else {
				_, err = c.Chat(context.Background(), msgs, ChatOptions{})
			}
			if err == nil {
				t.Fatal("ожидалась ошибка 401")
			}
			text := err.Error()
			for _, want := range []string{"HTTP 401", "****abcd", "request_id: req-1", "(url: " + tc.url + ")", "AI_API_KEY"} {
				if !strings.Contains(text, want) {
					t.Errorf("err = %q, want substring %q", text, want)
				}
			}
		})
	}
}

// TestAPIErrorShowsFinalRedirectURL: при редиректе в ошибке — конечный URL (resp.Request.URL).
func TestAPIErrorShowsFinalRedirectURL(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/chat/completions" {
			http.Redirect(w, r, "/redirected/chat/completions", http.StatusTemporaryRedirect)
			return
		}
		if r.URL.Path == "/redirected/chat/completions" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(deepSeekAuthErrorBody))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	c := NewClient("sk-bad", srv.URL, "m")
	c.HTTPClient = srv.Client()
	_, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{})
	if err == nil {
		t.Fatal("ожидалась ошибка 401 после редиректа")
	}
	finalURL := srv.URL + "/redirected/chat/completions"
	if !strings.Contains(err.Error(), "(url: "+finalURL+")") {
		t.Errorf("err = %q, want конечный URL после редиректа %q", err.Error(), finalURL)
	}
	if strings.Contains(err.Error(), "(url: "+srv.URL+"/chat/completions)") {
		t.Errorf("err = %q показывает исходный URL вместо конечного", err.Error())
	}
}

// TestRequestErrorNetworkIncludesURL: отказ соединения содержит хост:порт и URL.
func TestRequestErrorNetworkIncludesURL(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close() // порт закрыт → connection refused без внешней сети

	c := NewClient("sk", "http://"+addr+"/v1", "m")
	_, err = c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{})
	if err == nil {
		t.Fatal("ожидалась сетевая ошибка")
	}
	text := err.Error()
	if !strings.Contains(text, addr) || !strings.Contains(text, "(url: http://"+addr+"/v1/chat/completions)") {
		t.Errorf("err = %q, want адрес %s и (url: ...)", text, addr)
	}
}

// TestErrorURLMasksSecrets: userinfo, секретные query-параметры и ключ клиента не утекают в ошибку.
func TestErrorURLMasksSecrets(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(deepSeekAuthErrorBody))
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")

	base := "http://user:urlpassword123@" + host + "/v1?key=topsecretkey999"
	const clientKey = "sk-real-client-key-555"
	c := NewClient(clientKey, base, "m")
	c.HTTPClient = srv.Client()
	_, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{})
	if err == nil {
		t.Fatal("ожидалась ошибка 401")
	}
	text := err.Error()
	for _, secret := range []string{"urlpassword123", "topsecretkey999", clientKey} {
		if strings.Contains(text, secret) {
			t.Errorf("секрет %q утёк в ошибку: %q", secret, text)
		}
	}
	for _, want := range []string{host, "/chat/completions", "(url: ", "***"} {
		if !strings.Contains(text, want) {
			t.Errorf("err = %q, want substring %q", text, want)
		}
	}

	// Зарегистрированный секрет в нестандартном query-параметре маскируется через Redact;
	// несекретный api-version остаётся видимым.
	const regSecret = "query-leak-secret-67890-abcdef"
	security.RegisterSecret(regSecret)
	c2 := NewClient("sk", "http://"+host+"/v1?customparam="+regSecret+"&api-version=2024-10-21", "m")
	c2.HTTPClient = srv.Client()
	_, err = c2.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{})
	if err == nil {
		t.Fatal("ожидалась ошибка 401 (2)")
	}
	text = err.Error()
	if strings.Contains(text, regSecret) {
		t.Errorf("зарегистрированный секрет утёк в ошибку: %q", text)
	}
	for _, want := range []string{"api-version=2024-10-21", "***", host} {
		if !strings.Contains(text, want) {
			t.Errorf("err = %q, want substring %q", text, want)
		}
	}
}
