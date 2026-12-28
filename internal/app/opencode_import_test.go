package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/agent"
	"ares/internal/config"
	"ares/internal/providers"
	"ares/internal/settings"
)

func openCodeTestRuntime(t *testing.T, settingsDir string, env map[string]string) (*Runtime, string) {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rt, err := New(Options{RootDir: root, Workspace: root, SettingsDir: settingsDir, Env: env})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(rt.Close)
	return rt, root
}

func TestOpenCodeImportPreviewApplyAndKeys(t *testing.T) {
	clearProviderKeyEnv(t)
	t.Setenv("MY_IMP_ENV_KEY", "")
	const (
		alibabaSecret = "sk-import-alibaba-secret-777"
		headerSecret  = "sk-literal-header-secret-888"
	)
	server := newRecordingLLMServer(t, func(call int, req recordedLLMRequest) any {
		return sseTextChunk("imported ok")
	})
	settingsDir := t.TempDir()
	existingModels := `{
  "customTop": {"keep": true},
  "providers": {
    "alibaba": {
      "api": "openai",
      "baseUrl": "https://old.example/v1",
      "keyEnvs": ["OLD_KEY"],
      "disableReasoningEffort": true
    },
    "keepme": {
      "api": "openai",
      "baseUrl": "https://keep.example/v1",
      "models": [{"id": "k"}]
    }
  }
}`
	modelsPath := filepath.Join(settingsDir, "models.json")
	if err := os.WriteFile(modelsPath, []byte(existingModels), 0o600); err != nil {
		t.Fatal(err)
	}
	agentsJSON := `{"default_agent": "orchestrator_smart", "agents": {
		"orchestrator_smart": {"model": "alibaba/qwen4-max"}
	}}`
	if err := os.WriteFile(filepath.Join(settingsDir, "agents.json"), []byte(agentsJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	ocPath := filepath.Join(t.TempDir(), "opencode.json")
	ocContent := `{
  // OpenCode config with comments
  "provider": {
    "alibaba": {
      "npm": "@ai-sdk/openai-compatible",
      "name": "Alibaba Imported",
      "options": {
        "baseURL": ` + jsonQuoteStr(server.server.URL) + `,
        "apiKey": "` + alibabaSecret + `",
        "headers": {"X-Custom": "yes"}
      },
      "models": {
        "qwen4-max": {
          "name": "Qwen 4 Max",
          "limit": {"context": 1000000, "output": 32768},
          "cost": {"input": 1.2, "output": 4.5, "cache_read": 0.2}
        }
      }
    },
    "myenvprov": {
      "npm": "@ai-sdk/openai-compatible",
      "options": {
        "baseURL": "https://env.example/v1",
        "apiKey": "{env:MY_IMP_ENV_KEY}",
        "headers": {
          "X-Custom": "yes",
          "Authorization": "Bearer {env:MY_IMP_ENV_KEY}",
          "X-API-Key": "` + headerSecret + `"
        }
      },
      "models": {"m1": {"name": "M1", "limit": {"context": 2000}}}
    },
    "fileref": {
      "options": {"baseURL": "https://file.example/v1", "apiKey": "{file:~/key.txt}"},
      "models": {"fm": {}}
    },
    "disabledprov": {"disabled": true, "options": {"baseURL": "https://d.example/v1"}},
    "badurl": {"options": {"baseURL": "ftp://bad.example"}, "models": {"x": {}}},
    "nobase": {"models": {"x": {}}},
    "nbase": {"options": {"baseURL": "https://n.example/v1"}}
  },
  "model": "alibaba/qwen4-max",
  "note": "https://example.com/a//b",
  /* block comment
     with trailing comma below */
}`
	if err := os.WriteFile(ocPath, []byte(ocContent), 0o644); err != nil {
		t.Fatal(err)
	}

	env := appTestFixture(t, settingsDir, "", "")
	env["ARES_DATA_DIR"] = filepath.Join(t.TempDir(), "data")
	rt, _ := openCodeTestRuntime(t, settingsDir, env)

	// До Preview/Apply — ничего не записано.
	before, _ := os.ReadFile(modelsPath)
	if string(before) != existingModels {
		t.Fatal("models.json changed before import")
	}
	if keys, _ := rt.ProviderKeySummaries("alibaba"); len(keys) != 0 {
		t.Fatalf("alibaba keys before import = %+v, want empty", keys)
	}

	plan, err := rt.PreviewOpenCodeImport(ocPath)
	if err != nil {
		t.Fatalf("PreviewOpenCodeImport: %v", err)
	}
	if len(plan.Providers) != 3 {
		t.Fatalf("plan providers = %+v, want 3 (alibaba, fileref, myenvprov)", plan.Providers)
	}
	gotIDs := make([]string, 0, len(plan.Providers))
	for _, p := range plan.Providers {
		gotIDs = append(gotIDs, p.TargetID)
	}
	if strings.Join(gotIDs, ",") != "alibaba,fileref,myenvprov" {
		t.Errorf("provider IDs = %v", gotIDs)
	}
	byID := map[string]OpenCodeImportProviderInfo{}
	for _, p := range plan.Providers {
		byID[p.TargetID] = p
	}
	if p := byID["alibaba"]; p.KeyKind != "db" || p.IsNew || p.API != "openai" || p.ModelCount != 1 || p.Name != "Alibaba Imported" {
		t.Errorf("alibaba preview = %+v", p)
	}
	if p := byID["myenvprov"]; p.KeyKind != "env" || p.KeyEnvName != "MY_IMP_ENV_KEY" || p.ModelCount != 1 {
		t.Errorf("myenvprov preview = %+v", p)
	}
	if p := byID["fileref"]; p.KeyKind != "none" || p.ModelCount != 1 {
		t.Errorf("fileref preview = %+v", p)
	}
	if plan.KeyStoreCount() != 1 {
		t.Errorf("KeyStoreCount = %d, want 1", plan.KeyStoreCount())
	}
	if len(plan.Warnings) == 0 {
		t.Fatal("expected warnings for skipped headers/providers")
	}
	// Секреты не должны появляться в плане/предупреждениях (ни в JSON, ни в строках).
	planJSON, _ := json.Marshal(struct {
		Providers []OpenCodeImportProviderInfo `json:"providers"`
		Warnings  []string                     `json:"warnings"`
	}{plan.Providers, plan.Warnings})
	for _, secret := range []string{alibabaSecret, headerSecret} {
		if strings.Contains(string(planJSON), secret) {
			t.Errorf("plan leaks secret %q: %s", secret, planJSON)
		}
	}
	warnText := strings.Join(plan.Warnings, "\n")
	if !strings.Contains(warnText, "X-API-Key") || !strings.Contains(warnText, "disabledprov") ||
		!strings.Contains(warnText, "badurl") || !strings.Contains(warnText, "nobase") || !strings.Contains(warnText, "nbase") {
		t.Errorf("missing expected warnings:\n%s", warnText)
	}
	if strings.Contains(warnText, headerSecret) || strings.Contains(warnText, alibabaSecret) {
		t.Errorf("warnings leak secrets:\n%s", warnText)
	}
	// Preview не изменил ни models.json, ни БД.
	afterPreview, _ := os.ReadFile(modelsPath)
	if string(afterPreview) != existingModels {
		t.Error("PreviewOpenCodeImport modified models.json")
	}
	if keys, _ := rt.ProviderKeySummaries("alibaba"); len(keys) != 0 {
		t.Errorf("PreviewOpenCodeImport wrote keys: %+v", keys)
	}

	res, err := rt.ApplyOpenCodeImport(plan)
	if err != nil {
		t.Fatalf("ApplyOpenCodeImport: %v", err)
	}
	if res.Imported != 3 || res.KeyStoredCount != 1 || strings.Join(res.ProviderIDs, ",") != "alibaba,fileref,myenvprov" {
		t.Errorf("import result = %+v", res)
	}
	written, err := os.ReadFile(modelsPath)
	if err != nil {
		t.Fatal(err)
	}
	writtenText := string(written)
	for _, secret := range []string{alibabaSecret, headerSecret} {
		if strings.Contains(writtenText, secret) {
			t.Errorf("models.json contains literal secret %q:\n%s", secret, writtenText)
		}
	}
	if !strings.Contains(writtenText, "MY_IMP_ENV_KEY") || !strings.Contains(writtenText, "${MY_IMP_ENV_KEY}") {
		t.Errorf("models.json missing env placeholder:\n%s", writtenText)
	}
	if strings.Contains(writtenText, "X-API-Key") {
		t.Errorf("literal secret header X-API-Key must not be written:\n%s", writtenText)
	}
	if !strings.Contains(writtenText, `"customTop"`) || !strings.Contains(writtenText, `"keepme"`) {
		t.Errorf("existing models.json fields lost:\n%s", writtenText)
	}

	t.Setenv("MY_IMP_ENV_KEY", "sk-env-header-1234")
	list, err := providers.Load(settingsDir)
	if err != nil {
		t.Fatalf("providers.Load after import: %v", err)
	}
	found := map[string]providers.Provider{}
	for _, p := range list {
		found[p.ID] = p
	}
	ali := found["alibaba"]
	if ali.BaseURL != server.server.URL || ali.Name != "Alibaba Imported" || !ali.DisableReasoningEffort {
		t.Errorf("alibaba after import = %+v", ali)
	}
	if len(ali.KeyEnvs) != 1 || ali.KeyEnvs[0] != "OLD_KEY" {
		t.Errorf("existing keyEnvs lost: %+v", ali.KeyEnvs)
	}
	if len(ali.Models) != 1 || ali.Models[0].ID != "qwen4-max" || ali.Models[0].Context != 1000000 || ali.Models[0].MaxTokens != 32768 {
		t.Errorf("alibaba models = %+v", ali.Models)
	}
	if c := ali.Models[0].Cost; c.Input != 1.2 || c.Output != 4.5 || c.CacheRead != 0.2 {
		t.Errorf("alibaba model cost = %+v, want 1.2/4.5/0.2 (USD per 1M)", c)
	}
	if envP, ok := found["myenvprov"]; !ok || len(envP.KeyEnvs) != 1 || envP.KeyEnvs[0] != "MY_IMP_ENV_KEY" {
		t.Errorf("myenvprov = %+v (ok=%v)", envP, ok)
	} else if envP.Headers["Authorization"] != "Bearer sk-env-header-1234" || envP.Headers["X-Custom"] != "yes" {
		t.Errorf("myenvprov headers = %+v, want ${MY_IMP_ENV_KEY} interpolated by Load", envP.Headers)
	}
	if _, ok := found["keepme"]; !ok {
		t.Errorf("keepme provider lost")
	}

	// Литеральный ключ сохранён в зашифрованном provider_keys бакета alibaba.
	db, err := settings.Open(config.SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatal(err)
	}
	secret, name, ok, err := db.ActiveProviderKey("alibaba")
	_ = db.Close()
	if err != nil || !ok || secret != alibabaSecret || name == "" {
		t.Errorf("ActiveProviderKey(alibaba) = %q/%q/%v/%v", secret, name, ok, err)
	}
	keys, _ := rt.ProviderKeySummaries("alibaba")
	if len(keys) != 1 || strings.Contains(keys[0].Hint, alibabaSecret) {
		t.Errorf("ProviderKeySummaries(alibaba) = %+v", keys)
	}

	// Импортированные модели/headers/ключ работают со следующего хода без перезапуска.
	if role := rt.Roles.Role("orchestrator_smart"); role == nil || role.ProviderID != "alibaba" || role.BaseURL != server.server.URL {
		t.Errorf("role after RefreshProviderKeys = %+v", role)
	}
	system, err := rt.NewAgentSystem(nil)
	if err != nil {
		t.Fatalf("NewAgentSystem: %v", err)
	}
	sess, err := rt.Storage.CreateSession("imported", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	out, err := system.Run(context.Background(), agent.RoleName("orchestrator_smart"), "hello imported", agent.RunOptions{SessionID: sess.ID})
	if err != nil {
		t.Fatalf("Run after import: %v", err)
	}
	if out == nil || !strings.Contains(out.Text, "imported ok") {
		t.Errorf("outcome = %+v", out)
	}
	reqs := server.snapshot()
	if len(reqs) == 0 {
		t.Fatal("imported server received no requests")
	}
	for i, r := range reqs {
		if r.Auth != "Bearer "+alibabaSecret {
			t.Errorf("imported req[%d] Authorization = %q, want imported key", i, r.Auth)
		}
		if r.Model != "qwen4-max" {
			t.Errorf("imported req[%d] model = %q, want qwen4-max", i, r.Model)
		}
	}
}

func TestStripJSONC(t *testing.T) {
	in := `{
  // line comment
  "url": "https://a.com/x//y",
  "quoted": "/* not comment */",
  "escaped": "quote \" // still string",
  "arr": [1, 2,],
  "obj": {"a": 1, /* block
  comment */ "b": 2,},
  /* tail */
}`
	out := stripJSONC([]byte(in))
	var v map[string]any
	if err := json.Unmarshal(out, &v); err != nil {
		t.Fatalf("stripJSONC output is not valid JSON: %v\n%s", err, out)
	}
	if v["url"] != "https://a.com/x//y" || v["quoted"] != "/* not comment */" || v["escaped"] != `quote " // still string` {
		t.Errorf("strings modified: %#v", v)
	}
	if len(v) != 5 {
		t.Errorf("keys = %#v", v)
	}
}

func TestPreviewOpenCodeImportNoSideEffectsAndChangedFile(t *testing.T) {
	clearProviderKeyEnv(t)
	settingsDir := t.TempDir()
	env := appTestFixture(t, settingsDir, "", "")
	env["ARES_DATA_DIR"] = filepath.Join(t.TempDir(), "data")
	rt, _ := openCodeTestRuntime(t, settingsDir, env)
	ocPath := filepath.Join(t.TempDir(), "opencode.json")
	content := `{"provider":{"newprov":{"options":{"baseURL":"https://new.example/v1","apiKey":"sk-new-side-secret-1111"},"models":{"nm":{"limit":{"context":1000}}}}}}`
	if err := os.WriteFile(ocPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	plan, err := rt.PreviewOpenCodeImport(ocPath)
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}
	if len(plan.Providers) != 1 || plan.Providers[0].TargetID != "newprov" || plan.Providers[0].KeyKind != "db" {
		t.Fatalf("plan = %+v", plan.Providers)
	}
	modelsPath := filepath.Join(settingsDir, "models.json")
	if _, err := os.Stat(modelsPath); !os.IsNotExist(err) {
		t.Errorf("Preview created models.json: stat err=%v", err)
	}
	if keys, _ := rt.ProviderKeySummaries("newprov"); len(keys) != 0 {
		t.Errorf("Preview wrote provider_keys: %+v", keys)
	}
	// Файл изменился между превью и Apply — импорт отклоняется, ничего не пишется.
	if err := os.WriteFile(ocPath, []byte(content+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.ApplyOpenCodeImport(plan); err == nil {
		t.Fatal("Apply after opencode.json change must fail")
	} else if !strings.Contains(err.Error(), "opencode.json") {
		t.Errorf("changed-file error = %v", err)
	}
	if _, err := os.Stat(modelsPath); !os.IsNotExist(err) {
		t.Errorf("failed Apply created models.json: %v", err)
	}
	if keys, _ := rt.ProviderKeySummaries("newprov"); len(keys) != 0 {
		t.Errorf("failed Apply wrote keys: %+v", keys)
	}
	// Пустой план Apply → ошибка.
	if _, err := rt.ApplyOpenCodeImport(&OpenCodeImportPlan{}); err == nil {
		t.Error("Apply empty plan must fail")
	}
}
