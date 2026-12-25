package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ares/internal/buildinfo"
)

func TestDefaultUserAgent(t *testing.T) {
	orig := buildinfo.Version
	t.Cleanup(func() { buildinfo.Version = orig })
	cases := map[string]string{
		"v0.0.0.25": "ares/0.0.0.25",
		"0.0.0.25":  "ares/0.0.0.25",
		" V1.2.3 ":  "ares/1.2.3",
		"vv1.0":     "ares/1.0",
		"":          "ares/dev",
		"   ":       "ares/dev",
		"v":         "ares/dev",
	}
	for in, want := range cases {
		buildinfo.Version = in
		if got := defaultUserAgent(); got != want {
			t.Errorf("defaultUserAgent(version=%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWithSessionIDContext(t *testing.T) {
	if got := SessionIDFromContext(context.Background()); got != "" {
		t.Errorf("empty ctx sid = %q", got)
	}
	if got := SessionIDFromContext(WithSessionID(context.Background(), "  ")); got != "" {
		t.Errorf("blank sid = %q, want empty", got)
	}
	ctx := WithSessionID(context.Background(), " ses_abc ")
	if got := SessionIDFromContext(ctx); got != "ses_abc" {
		t.Errorf("sid = %q, want ses_abc", got)
	}
	ctx = WithSessionID(ctx, "ses_inner")
	if got := SessionIDFromContext(ctx); got != "ses_inner" {
		t.Errorf("nested sid = %q, want ses_inner", got)
	}
	if got := SessionIDFromContext(WithSessionID(ctx, "")); got != "ses_inner" {
		t.Errorf("empty replace sid = %q, want ses_inner", got)
	}
}

func captureHeaderServer(t *testing.T, body string) (*httptest.Server, *[]http.Header) {
	t.Helper()
	headers := &[]http.Header{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*headers = append(*headers, r.Header.Clone())
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv, headers
}

func newHeaderTestClient(srv *httptest.Server, provider string) *Client {
	c := NewClient("sk-test", srv.URL, "model-x")
	c.Provider = provider
	c.HTTPClient = srv.Client()
	return c
}

func TestUserAgentAndSessionHeaderAllRequests(t *testing.T) {
	orig := buildinfo.Version
	t.Cleanup(func() { buildinfo.Version = orig })
	buildinfo.Version = "v0.0.0.25"

	openaiBody := `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`
	anthropicBody := `{"content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn"}`

	srvO, hdrO := captureHeaderServer(t, openaiBody)
	cO := newHeaderTestClient(srvO, "openai")
	ctx := WithSessionID(context.Background(), "ses_abc")

	if _, err := cO.Chat(ctx, []Message{{Role: "user", Content: "hi"}}, ChatOptions{}); err != nil {
		t.Fatalf("openai Chat: %v", err)
	}
	if _, err := cO.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{}); err != nil {
		t.Fatalf("openai Chat no session: %v", err)
	}

	srvA, hdrA := captureHeaderServer(t, anthropicBody)
	cA := newHeaderTestClient(srvA, "anthropic")
	if _, err := cA.Chat(ctx, []Message{{Role: "user", Content: "hi"}}, ChatOptions{}); err != nil {
		t.Fatalf("anthropic Chat: %v", err)
	}

	streamSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*hdrO = append(*hdrO, r.Header.Clone())
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n"))
	}))
	t.Cleanup(streamSrv.Close)
	cS := newHeaderTestClient(streamSrv, "openai")
	if _, err := cS.ChatStream(ctx, []Message{{Role: "user", Content: "hi"}}, ChatOptions{}, nil); err != nil {
		t.Fatalf("openai ChatStream: %v", err)
	}

	if len(*hdrO) != 3 {
		t.Fatalf("openai requests = %d, want 3", len(*hdrO))
	}
	for i, h := range *hdrO {
		if got := h.Get("User-Agent"); got != "ares/0.0.0.25" {
			t.Errorf("openai req %d User-Agent = %q, want ares/0.0.0.25", i, got)
		}
	}
	if got := (*hdrO)[0].Get("x-opencode-session"); got != "ses_abc" {
		t.Errorf("openai Chat session = %q, want ses_abc", got)
	}
	if got := (*hdrO)[1].Get("x-opencode-session"); got != "" {
		t.Errorf("openai Chat without session header = %q, want empty", got)
	}
	if got := (*hdrO)[2].Get("x-opencode-session"); got != "ses_abc" {
		t.Errorf("openai ChatStream session = %q, want ses_abc", got)
	}

	if len(*hdrA) != 1 {
		t.Fatalf("anthropic requests = %d, want 1", len(*hdrA))
	}
	if got := (*hdrA)[0].Get("User-Agent"); got != "ares/0.0.0.25" {
		t.Errorf("anthropic User-Agent = %q", got)
	}
	if got := (*hdrA)[0].Get("x-opencode-session"); got != "ses_abc" {
		t.Errorf("anthropic session = %q, want ses_abc", got)
	}
}

func TestUserAgentOverridesAndDevDefault(t *testing.T) {
	orig := buildinfo.Version
	t.Cleanup(func() { buildinfo.Version = orig })
	buildinfo.Version = ""

	body := `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`
	srv, hdrs := captureHeaderServer(t, body)

	c := newHeaderTestClient(srv, "openai")
	if _, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{}); err != nil {
		t.Fatalf("Chat dev: %v", err)
	}
	c.UserAgent = "  custom-agent/1.0  "
	if _, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, ChatOptions{}); err != nil {
		t.Fatalf("Chat custom: %v", err)
	}
	// Провайдерский headers-словарь не должен перебивать User-Agent.
	payload, _ := json.Marshal(map[string]any{"model": "m"})
	if _, _, err := c.postJSON(context.Background(), Endpoint(srv.URL), map[string]string{"User-Agent": "evil/1.0", "Content-Type": "application/json"}, payload); err != nil {
		t.Fatalf("postJSON header override: %v", err)
	}

	if len(*hdrs) != 3 {
		t.Fatalf("requests = %d, want 3", len(*hdrs))
	}
	if got := (*hdrs)[0].Get("User-Agent"); got != "ares/dev" {
		t.Errorf("default User-Agent = %q, want ares/dev", got)
	}
	if got := (*hdrs)[1].Get("User-Agent"); got != "custom-agent/1.0" {
		t.Errorf("custom User-Agent = %q, want custom-agent/1.0", got)
	}
	if got := (*hdrs)[2].Get("User-Agent"); got != "custom-agent/1.0" {
		t.Errorf("User-Agent overrideable by headers map: got %q", got)
	}
}

func TestSessionHeaderExplicitNotOverwritten(t *testing.T) {
	srv, hdrs := captureHeaderServer(t, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
	c := newHeaderTestClient(srv, "openai")
	ctx := WithSessionID(context.Background(), "ses_ctx")
	resp, _, cancel, err := c.doPost(ctx, Endpoint(srv.URL), map[string]string{"x-opencode-session": "ses_explicit"}, []byte(`{}`))
	if err != nil {
		t.Fatalf("doPost: %v", err)
	}
	_ = resp.Body.Close()
	cancel()
	if len(*hdrs) != 1 {
		t.Fatalf("requests = %d, want 1", len(*hdrs))
	}
	if got := (*hdrs)[0].Get("x-opencode-session"); got != "ses_explicit" {
		t.Errorf("explicit x-opencode-session = %q, want ses_explicit (ctx ses_ctx must not override)", got)
	}
	if got := (*hdrs)[0].Get("User-Agent"); !strings.HasPrefix(got, "ares/") {
		t.Errorf("User-Agent = %q, want ares/...", got)
	}
}

func TestAnthropicStreamHeaders(t *testing.T) {
	orig := buildinfo.Version
	t.Cleanup(func() { buildinfo.Version = orig })
	buildinfo.Version = "v0.0.0.25"

	hdr := make(chan http.Header, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hdr <- r.Header.Clone()
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n" +
			"data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"ok\"}}\n\n" +
			"data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":2}}\n\n" +
			"data: {\"type\":\"message_stop\"}\n\n"))
	}))
	t.Cleanup(srv.Close)

	c := newHeaderTestClient(srv, "anthropic")
	ctx := WithSessionID(context.Background(), "ses_anth")
	if _, err := c.ChatStream(ctx, []Message{{Role: "user", Content: "hi"}}, ChatOptions{}, nil); err != nil {
		t.Fatalf("anthropic ChatStream: %v", err)
	}
	got := <-hdr
	if ua := got.Get("User-Agent"); ua != "ares/0.0.0.25" {
		t.Errorf("anthropic stream User-Agent = %q, want ares/0.0.0.25", ua)
	}
	if sid := got.Get("x-opencode-session"); sid != "ses_anth" {
		t.Errorf("anthropic stream x-opencode-session = %q, want ses_anth", sid)
	}
}
