package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestOpenCodeImportSecretHeadersWideSet: литеральные секретные заголовки шире
// старого списка (X-Goog-Api-Key, proxy-authorization, Cookie, X-Auth-Token,
// authorization) не пишутся в models.json и не попадают в превью/предупреждения;
// шаблонные заголовки (${VAR}) разрешены и переносятся.
func TestOpenCodeImportSecretHeadersWideSet(t *testing.T) {
	clearProviderKeyEnv(t)
	t.Setenv("MY_TEMPLATE_ENV", "template-env-value")
	const (
		googSecret   = "literal-goog-secret-444"
		proxySecret  = "secret-555"
		cookieSecret = "session=secret-666"
		tokenSecret  = "tok-secret-777"
		lowerSecret  = "lower-secret-888"
	)
	server := newRecordingLLMServer(t, func(call int, req recordedLLMRequest) any {
		return sseTextChunk("secret headers ok")
	})
	settingsDir := t.TempDir()
	ocPath := filepath.Join(t.TempDir(), "opencode.json")
	content := `{"provider": {
		"secretprov": {
			"name": "Secret Header Provider",
			"npm": "@ai-sdk/openai-compatible",
			"options": {
				"baseURL": ` + jsonQuoteStr(server.server.URL) + `,
				"headers": {
					"X-Goog-Api-Key": "` + googSecret + `",
					"proxy-authorization": "Basic ` + proxySecret + `",
					"Cookie": "` + cookieSecret + `",
					"X-Auth-Token": "` + tokenSecret + `",
					"authorization": "Basic ` + lowerSecret + `",
					"Authorization": "Bearer ${MY_TEMPLATE_ENV}",
					"X-Custom": "yes"
				}
			},
			"models": {"sm": {"limit": {"context": 4096}}}
		}
	}}`
	if err := os.WriteFile(ocPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	env := appTestFixture(t, settingsDir, "", "")
	env["ARES_DATA_DIR"] = filepath.Join(t.TempDir(), "data")
	rt, _ := openCodeTestRuntime(t, settingsDir, env)
	plan, err := rt.PreviewOpenCodeImport(ocPath)
	if err != nil {
		t.Fatalf("PreviewOpenCodeImport: %v", err)
	}
	warnText := strings.Join(plan.Warnings, "\n")
	for _, hname := range []string{"X-Goog-Api-Key", "proxy-authorization", "Cookie", "X-Auth-Token", "authorization"} {
		if !strings.Contains(warnText, hname) {
			t.Errorf("warnings missing header name %q:\n%s", hname, warnText)
		}
	}
	secrets := []string{googSecret, proxySecret, cookieSecret, tokenSecret, lowerSecret}
	planDump := fmt.Sprintf("%v\n%+v\n%#v\nproviders=%+v\nwarnings=%v", plan, plan, plan, plan.Providers, plan.Warnings)
	for _, s := range secrets {
		if strings.Contains(planDump, s) {
			t.Errorf("plan formatting leaks secret %q:\n%s", s, planDump)
		}
	}
	if _, err := rt.ApplyOpenCodeImport(plan); err != nil {
		t.Fatalf("ApplyOpenCodeImport: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(settingsDir, "models.json"))
	if err != nil {
		t.Fatalf("read models.json: %v", err)
	}
	written := string(raw)
	for _, s := range secrets {
		if strings.Contains(written, s) {
			t.Errorf("models.json contains literal secret %q:\n%s", s, written)
		}
	}
	var parsed struct {
		Providers map[string]struct {
			Headers map[string]string `json:"headers"`
		} `json:"providers"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("models.json is not valid JSON after import: %v\n%s", err, written)
	}
	hdrs := parsed.Providers["secretprov"].Headers
	if hdrs["Authorization"] != "Bearer ${MY_TEMPLATE_ENV}" {
		t.Errorf("template Authorization header = %q, want preserved ${MY_TEMPLATE_ENV}", hdrs["Authorization"])
	}
	if hdrs["X-Custom"] != "yes" {
		t.Errorf("X-Custom header = %q, want yes", hdrs["X-Custom"])
	}
	for _, hname := range []string{"X-Goog-Api-Key", "proxy-authorization", "Cookie", "X-Auth-Token", "authorization"} {
		if _, ok := hdrs[hname]; ok {
			t.Errorf("literal secret header %q was written to models.json: %v", hname, hdrs)
		}
	}
}
