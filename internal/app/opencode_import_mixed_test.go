package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestOpenCodeImportMixedTemplateAndNewSecretMarkers: чистые шаблоны (${VAR},
// Bearer ${VAR}) переносятся, смешанный литерал+шаблон и литералы в новых секретных
// заголовках (subscription-key/functions-key/rapidapi-key) пропускаются с предупреждением.
func TestOpenCodeImportMixedTemplateAndNewSecretMarkers(t *testing.T) {
	clearProviderKeyEnv(t)
	t.Setenv("SOME_ENV", "some-env-value")
	t.Setenv("TOKEN", "token-value")
	t.Setenv("TOKEN2", "token2-value")
	const (
		mixedSecret    = "sk-mixed-literal-123456789"
		shortSecret    = "sk-short"
		azureSecret    = "literal-azure-subscription-999"
		functionsKey   = "literal-functions-key-1234567890"
		rapidapiSecret = "literal-rapidapi-key-1234567890"
	)
	server := newRecordingLLMServer(t, func(call int, req recordedLLMRequest) any {
		return sseTextChunk("mixed headers ok")
	})
	settingsDir := t.TempDir()
	ocPath := filepath.Join(t.TempDir(), "opencode.json")
	content := `{"provider": {
		"mixedprov": {
			"name": "Mixed Provider",
			"npm": "@ai-sdk/openai-compatible",
			"options": {
				"baseURL": ` + jsonQuoteStr(server.server.URL) + `,
				"headers": {
					"Authorization": "Bearer ` + mixedSecret + ` ${TOKEN}",
					"X-Goog-Api-Key": "${SOME_ENV}",
					"Ocp-Apim-Subscription-Key": "` + azureSecret + `",
					"X-Functions-Key": "` + functionsKey + `",
					"X-RapidAPI-Key": "` + rapidapiSecret + `",
					"X-Custom": "yes"
				}
			},
			"models": {"mp": {"limit": {"context": 4096}}}
		},
		"tmplprov": {
			"name": "Template Provider",
			"npm": "@ai-sdk/openai-compatible",
			"options": {
				"baseURL": ` + jsonQuoteStr(server.server.URL) + `,
				"headers": {
					"Authorization": "Bearer ${TOKEN2}",
					"X-Api-Key": "${SOME_ENV}",
					"Ocp-Apim-Subscription-Key": "Bearer ${TOKEN2}"
				}
			},
			"models": {"tp": {"limit": {"context": 4096}}}
		},
		"mixshort": {
			"name": "Mixed Short Literal Provider",
			"npm": "@ai-sdk/openai-compatible",
			"options": {
				"baseURL": ` + jsonQuoteStr(server.server.URL) + `,
				"headers": {
					"Authorization": "Bearer ${TOKEN} ` + shortSecret + `",
					"X-Api-Key": "${SOME_ENV}"
				}
			},
			"models": {"ms": {"limit": {"context": 4096}}}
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
	warn := strings.Join(plan.Warnings, "\n")
	for _, hname := range []string{"Authorization", "Ocp-Apim-Subscription-Key", "X-Functions-Key", "X-RapidAPI-Key"} {
		if !strings.Contains(warn, hname) {
			t.Errorf("warnings missing skipped header %q:\n%s", hname, warn)
		}
	}
	planDump := fmt.Sprintf("%v\n%+v\n%#v\nproviders=%+v\nwarnings=%v", plan, plan, plan, plan.Providers, plan.Warnings)
	for _, s := range []string{mixedSecret, shortSecret, azureSecret, functionsKey, rapidapiSecret} {
		if strings.Contains(planDump, s) {
			t.Errorf("plan leaks literal secret %q:\n%s", s, planDump)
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
	for _, s := range []string{mixedSecret, shortSecret, azureSecret, functionsKey, rapidapiSecret} {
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
		t.Fatalf("models.json invalid: %v\n%s", err, written)
	}
	mixed := parsed.Providers["mixedprov"].Headers
	if mixed["X-Goog-Api-Key"] != "${SOME_ENV}" {
		t.Errorf("чистый шаблон X-Goog-Api-Key = %q, want ${SOME_ENV}", mixed["X-Goog-Api-Key"])
	}
	if mixed["X-Custom"] != "yes" {
		t.Errorf("X-Custom = %q, want yes", mixed["X-Custom"])
	}
	for _, h := range []string{"Authorization", "Ocp-Apim-Subscription-Key", "X-Functions-Key", "X-RapidAPI-Key"} {
		if v, ok := mixed[h]; ok {
			t.Errorf("секретный заголовок %q не должен переноситься: %q", h, v)
		}
	}
	tmpl := parsed.Providers["tmplprov"].Headers
	if tmpl["Authorization"] != "Bearer ${TOKEN2}" {
		t.Errorf("чистый шаблон Authorization = %q, want Bearer ${TOKEN2}", tmpl["Authorization"])
	}
	if tmpl["X-Api-Key"] != "${SOME_ENV}" {
		t.Errorf("X-Api-Key = %q, want ${SOME_ENV}", tmpl["X-Api-Key"])
	}
	if tmpl["Ocp-Apim-Subscription-Key"] != "Bearer ${TOKEN2}" {
		t.Errorf("шаблонный subscription-key = %q, want Bearer ${TOKEN2}", tmpl["Ocp-Apim-Subscription-Key"])
	}
	// Смешанный короткий литерал рядом с шаблоном не переносится (предупреждение есть).
	short := parsed.Providers["mixshort"].Headers
	if v, ok := short["Authorization"]; ok {
		t.Errorf("Authorization с коротким литералом перенесён: %q", v)
	}
	if short["X-Api-Key"] != "${SOME_ENV}" {
		t.Errorf("X-Api-Key mixshort = %q, want ${SOME_ENV}", short["X-Api-Key"])
	}
}

func TestHeaderValueIsPureTemplate(t *testing.T) {
	cases := []struct {
		val  string
		pure bool
	}{
		{"${SOME_ENV}", true},
		{"Bearer ${TOKEN}", true},
		{"Bearer ${TOKEN2}", true},
		{"Basic ${AUTH_B64}", true},
		{"Token ${TOKEN}", true},
		{"Digest ${DIGEST}", true},
		{"Negotiate ${NEG}", true},
		{"NTLM ${NTLM}", true},
		{"${A}${B}", true},
		{"{apiKey}", true},
		{"Bearer {apiKey}", true},
		{"Bearer {env:MY_TOKEN}", true},
		{"Bearer ${TOKEN} {apiKey}", true},
		{"Bearer sk-mixed-literal-123456789 ${TOKEN}", false},
		{"Bearer ${TOKEN} sk-short", false},
		{"${TOKEN}extra", false},
		{"${TOKEN} tail-literal-1234567890", false},
		{"Basic ${AUTH} dXNlcjpwYXNz", false},
		{"literal-secret-1234567890", false},
		{"short", false},
		{"abc123", false},
	}
	for _, tc := range cases {
		if got := headerValueIsPureTemplate(tc.val); got != tc.pure {
			t.Errorf("headerValueIsPureTemplate(%q) = %v, want %v", tc.val, got, tc.pure)
		}
	}
}
