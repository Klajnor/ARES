package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestProbeProviderUsesOwnBucketKeyAndMasksErrors: живая проба переиспользует
// probeSelfConfigModel, берёт ключ только проверяемого провайдера (не другого),
// а 401 с эхом секрета/URL в теле не утекает в Error/JSON.
func TestProbeProviderUsesOwnBucketKeyAndMasksErrors(t *testing.T) {
	clearProviderKeyEnv(t)
	t.Setenv("PROBE_ENV_KEY", "")
	const (
		probeKey = "sk-probe-secret-9999"
		otherKey = "sk-other-provider-0000"
		// Unknown query value: upstream Redact/MaskURLs do not mask it, only MaskURLSecrets does.
		querySecret = "sk-query-echo-secret-4321"
	)
	srv := newSCProbeServer(t, nil)
	dir := t.TempDir()
	modelsJSON := `{"providers": {
		"probe-prov": {"api": "openai", "baseUrl": ` + jsonQuoteStr(srv.srv.URL) + `, "keyEnv": "PROBE_ENV_KEY", "defaultModel": "probe-model",
			"models": [{"id": "probe-model", "context": 1000}]}
	}}`
	env := appTestFixture(t, dir, modelsJSON, "")
	env["ARES_DATA_DIR"] = filepath.Join(t.TempDir(), "data")
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rt, err := New(Options{RootDir: root, Workspace: root, SettingsDir: dir, Env: env})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer rt.Close()
	if _, err := rt.SaveProviderKey("probe-prov", "", probeKey); err != nil {
		t.Fatalf("SaveProviderKey(probe-prov): %v", err)
	}
	if _, err := rt.SaveProviderKey("other-prov", "", otherKey); err != nil {
		t.Fatalf("SaveProviderKey(other-prov): %v", err)
	}
	res, err := rt.ProbeProvider(context.Background(), "probe-prov", "probe-model")
	if err != nil {
		t.Fatalf("ProbeProvider: %v", err)
	}
	if !res.OK || res.LatencyMs < 0 || res.ProviderID != "probe-prov" || res.Model != "probe-model" {
		t.Errorf("probe result = %+v", res)
	}
	if res.KeySource != "db" || res.KeyName != "default" || res.KeyHint != "…9999" {
		t.Errorf("probe key info = %q/%q/%q", res.KeySource, res.KeyName, res.KeyHint)
	}
	reqs := srv.requests()
	if len(reqs) == 0 {
		t.Fatal("probe server received no requests")
	}
	for i, r := range reqs {
		if r.Auth != "Bearer "+probeKey {
			t.Errorf("req[%d] Authorization = %q, want own provider key", i, r.Auth)
		}
		if strings.Contains(r.Auth, otherKey) {
			t.Errorf("req[%d] used another provider key: %q", i, r.Auth)
		}
		if r.Model != "probe-model" {
			t.Errorf("req[%d] model = %q, want probe-model", i, r.Model)
		}
	}
	raw, _ := json.Marshal(res)
	if strings.Contains(string(raw), probeKey) || strings.Contains(string(raw), otherKey) {
		t.Errorf("probe result leaks secret: %s", raw)
	}

	// 401 с эхом секрета и секретными query в тексте ошибки — маскируется.
	badSrv := newSCProbeServer(t, func(model string) (int, string) {
		return 401, `{"error":{"message":"invalid key ` + probeKey + ` at https://api.example/v1/chat?key=` + probeKey + `&api_key=` + querySecret + `"}}`
	})
	dir2 := t.TempDir()
	models2 := `{"providers": {
		"probe-bad": {"api": "openai", "baseUrl": ` + jsonQuoteStr(badSrv.srv.URL) + `, "defaultModel": "m-bad", "models": [{"id": "m-bad"}]}
	}}`
	env2 := appTestFixture(t, dir2, models2, "")
	env2["ARES_DATA_DIR"] = filepath.Join(t.TempDir(), "data")
	rt2, err := New(Options{RootDir: root, Workspace: root, SettingsDir: dir2, Env: env2})
	if err != nil {
		t.Fatalf("New(2): %v", err)
	}
	defer rt2.Close()
	if _, err := rt2.SaveProviderKey("probe-bad", "", probeKey); err != nil {
		t.Fatalf("SaveProviderKey(probe-bad): %v", err)
	}
	bad, err := rt2.ProbeProvider(context.Background(), "probe-bad", "m-bad")
	if err != nil {
		t.Fatalf("ProbeProvider(bad): %v", err)
	}
	if bad.OK {
		t.Errorf("401 probe must fail: %+v", bad)
	}
	if !strings.Contains(bad.Error, "401") {
		t.Errorf("error should mention 401: %q", bad.Error)
	}
	if strings.Contains(bad.Error, probeKey) || strings.Contains(bad.Error, querySecret) {
		t.Errorf("error leaks secret or query value: %q", bad.Error)
	}
	if strings.Contains(bad.Error, "key="+probeKey) || strings.Contains(bad.Error, "api_key="+querySecret) {
		t.Errorf("error leaks secret query: %q", bad.Error)
	}
	rawBad, _ := json.Marshal(bad)
	if strings.Contains(string(rawBad), probeKey) || strings.Contains(string(rawBad), querySecret) {
		t.Errorf("bad result JSON leaks secret: %s", rawBad)
	}
}

// TestProbeProviderEnvKeyAndCancel: env-ключ провайдера подхватывается (KeySource=env,
// только имя переменной), отменённый ctx возвращается быстро с OK=false без паники.
func TestProbeProviderEnvKeyAndCancel(t *testing.T) {
	clearProviderKeyEnv(t)
	const envKey = "sk-env-probe-7777"
	t.Setenv("PROBE_ENV_KEY", envKey)
	srv := newSCProbeServer(t, nil)
	dir := t.TempDir()
	modelsJSON := `{"providers": {
		"env-prov": {"api": "openai", "baseUrl": ` + jsonQuoteStr(srv.srv.URL) + `, "keyEnv": "PROBE_ENV_KEY", "defaultModel": "env-model",
			"models": [{"id": "env-model"}]},
		"custom": {"models": []}
	}}`
	env := appTestFixture(t, dir, modelsJSON, "")
	env["ARES_DATA_DIR"] = filepath.Join(t.TempDir(), "data")
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rt, err := New(Options{RootDir: root, Workspace: root, SettingsDir: dir, Env: env})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer rt.Close()
	res, err := rt.ProbeProvider(context.Background(), "env-prov", "")
	if err != nil {
		t.Fatalf("ProbeProvider(env): %v", err)
	}
	if !res.OK || res.Model != "env-model" {
		t.Errorf("env probe result = %+v", res)
	}
	if res.KeySource != "env" || res.KeyName != "PROBE_ENV_KEY" || res.KeyHint != "" {
		t.Errorf("env key info = %q/%q/%q", res.KeySource, res.KeyName, res.KeyHint)
	}
	reqs := srv.requests()
	if len(reqs) == 0 || reqs[len(reqs)-1].Auth != "Bearer "+envKey {
		t.Errorf("env key not used: %+v", reqs)
	}
	raw, _ := json.Marshal(res)
	if strings.Contains(string(raw), envKey) {
		t.Errorf("env probe result leaks key: %s", raw)
	}

	before := srv.count()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	canceled, err := rt.ProbeProvider(ctx, "env-prov", "env-model")
	if err != nil {
		t.Fatalf("ProbeProvider(canceled) returned error: %v", err)
	}
	if canceled.OK || canceled.Error == "" {
		t.Errorf("canceled probe = %+v, want OK=false with error", canceled)
	}
	if srv.count() != before {
		t.Errorf("canceled probe still made HTTP request: %d -> %d", before, srv.count())
	}

	if _, err := rt.ProbeProvider(context.Background(), "no-such-provider", "m"); err == nil {
		t.Error("unknown provider must return error")
	}
	if _, err := rt.ProbeProvider(context.Background(), "custom", "m"); err == nil {
		t.Error("provider without base URL must return error")
	}
}

func jsonQuoteStr(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
