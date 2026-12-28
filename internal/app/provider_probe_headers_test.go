package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// TestProbeProviderUsesModelsJSONHeaders: проба берёт headers/bearerAuth и прочие
// рантайм-настройки модели из models.json (как AgentSystem.buildLLM), поэтому
// провайдер с авторизацией только через header проходит пробу без APIKey; секрет
// заголовка не утекает в текст ошибки.
func TestProbeProviderUsesModelsJSONHeaders(t *testing.T) {
	clearProviderKeyEnv(t)
	const headerSecret = "hdr-secret-value-123"
	t.Setenv("PROBE_HDR_ENV", headerSecret)
	var mu sync.Mutex
	var gotHeaders []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			http.NotFound(w, r)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var body struct {
			Model string `json:"model"`
		}
		_ = json.Unmarshal(raw, &body)
		key := r.Header.Get("x-api-key")
		mu.Lock()
		gotHeaders = append(gotHeaders, body.Model+":"+key)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if body.Model == "hm-bad" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":{"message":"invalid header `+headerSecret+`"}}`)
			return
		}
		if key != headerSecret {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":{"message":"missing x-api-key"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}]}`)
	}))
	defer srv.Close()
	settingsDir := t.TempDir()
	modelsJSON := `{"providers": {
		"hdrprov": {"name": "Header Prov", "api": "openai", "baseUrl": ` + jsonQuoteStr(srv.URL) + `, "defaultModel": "hm", "needsKey": false,
			"headers": {"x-api-key": "${PROBE_HDR_ENV}", "X-Custom": "ok"},
			"models": [{"id": "hm", "context": 4096}, {"id": "hm-bad", "context": 4096}]}
	}}`
	env := appTestFixture(t, settingsDir, modelsJSON, "")
	env["ARES_DATA_DIR"] = t.TempDir()
	rt, _ := openCodeTestRuntime(t, settingsDir, env)
	res, err := rt.ProbeProvider(context.Background(), "hdrprov", "hm")
	if err != nil {
		t.Fatalf("ProbeProvider: %v", err)
	}
	if !res.OK {
		t.Fatalf("probe with models.json x-api-key header failed: %+v (requests=%v)", res, gotHeaders)
	}
	if res.KeySource == "db" || res.KeySource == "env" {
		t.Errorf("key source = %q, want no API key source for header-only provider", res.KeySource)
	}
	mu.Lock()
	got := append([]string(nil), gotHeaders...)
	mu.Unlock()
	if len(got) == 0 || got[0] != "hm:"+headerSecret {
		t.Errorf("probe requests = %v, want x-api-key header from models.json", got)
	}
	bad, err := rt.ProbeProvider(context.Background(), "hdrprov", "hm-bad")
	if err != nil {
		t.Fatalf("ProbeProvider(bad): %v", err)
	}
	if bad.OK {
		t.Errorf("401 probe must fail: %+v", bad)
	}
	if !strings.Contains(bad.Error, "401") {
		t.Errorf("error should mention 401: %q", bad.Error)
	}
	if strings.Contains(bad.Error, headerSecret) {
		t.Errorf("probe error leaks header secret: %q", bad.Error)
	}
}
