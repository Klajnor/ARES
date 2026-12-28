package roles

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/config"
	"ares/internal/i18n"
	"ares/internal/providers"
)

func TestAgentsFallbackModelsParseAndResolve(t *testing.T) {
	dir := t.TempDir()
	writeAgents(t, dir, `{"agents": {
		"orchestrator_smart": {"model": "deepseek/deepseek-chat", "fallback": ["alibaba/qwen4-max", "deepseek/deepseek-flash"]},
		"worker": {"model": "deepseek/deepseek-chat", "fallback": ["plain-model#low"]}
	}}`)
	rc := load(t, dir, map[string]string{})
	smart := rc.Role("orchestrator_smart")
	if strings.Join(smart.FallbackModels, ",") != "alibaba/qwen4-max,deepseek/deepseek-flash" {
		t.Fatalf("FallbackModels = %v", smart.FallbackModels)
	}
	list := providers.Presets()
	alibaba, ok := findPreset(list, "alibaba")
	if !ok {
		t.Fatal("alibaba preset missing")
	}
	deepseek, _ := findPreset(list, "deepseek")
	fbs, err := ResolveFallbackModels(list, *smart, "en")
	if err != nil {
		t.Fatalf("ResolveFallbackModels: %v", err)
	}
	if len(fbs) != 2 {
		t.Fatalf("fallbacks = %+v", fbs)
	}
	if fbs[0].Model != "qwen4-max" || fbs[0].ProviderID != "alibaba" || fbs[0].Provider != "openai" || fbs[0].BaseURL != alibaba.BaseURL {
		t.Errorf("fallback[0] = %+v, want alibaba/qwen4-max @ %s", fbs[0], alibaba.BaseURL)
	}
	if fbs[0].APIKey != "" || len(fbs[0].FallbackModels) != 0 {
		t.Errorf("fallback[0] must not inherit key/nested fallbacks: %+v", fbs[0])
	}
	if fbs[1].Model != "deepseek-flash" || fbs[1].ProviderID != "deepseek" || fbs[1].BaseURL != deepseek.BaseURL {
		t.Errorf("fallback[1] = %+v, want deepseek/deepseek-flash", fbs[1])
	}

	// "model" без пресета сохраняет провайдера/базу/ProviderID базовой роли и #effort.
	worker := rc.Role("worker")
	wfbs, err := ResolveFallbackModels(list, *worker, "en")
	if err != nil || len(wfbs) != 1 {
		t.Fatalf("worker fallbacks = %+v, %v", wfbs, err)
	}
	wf := wfbs[0]
	if wf.Model != "plain-model" || wf.Provider != worker.Provider || wf.ProviderID != worker.ProviderID || wf.BaseURL != worker.BaseURL || wf.ReasoningEffort != "low" {
		t.Errorf("plain fallback = %+v, want base provider %s/%s model plain-model effort low", wf, worker.Provider, worker.BaseURL)
	}
}

func TestAgentsFallbackModelsValidationErrors(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"unknown preset", `{"agents":{"worker":{"fallback":["nonexistent-prov-xyz/m1"]}}}`, "unknown model preset"},
		{"bad effort", `{"agents":{"worker":{"fallback":["deepseek/deepseek-chat#weird"]}}}`, "invalid thinking"},
		{"empty entry", `{"agents":{"worker":{"fallback":[""]}}}`, "invalid model"},
		{"too many", `{"agents":{"worker":{"fallback":["m1","m2","m3","m4","m5","m6","m7","m8","m9"]}}}`, "too many fallback models"},
	}
	for _, tc := range cases {
		dir := t.TempDir()
		writeAgents(t, dir, tc.body)
		cfg := testCfg(dir, map[string]string{})
		if _, err := Load(cfg, dir, map[string]string{}, allToolNames()); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want contains %q", tc.name, err, tc.want)
		}
	}
	// RU-локализация ошибки лимита и паритет ключа.
	dir := t.TempDir()
	writeAgents(t, dir, `{"agents":{"worker":{"fallback":["m1","m2","m3","m4","m5","m6","m7","m8","m9"]}}}`)
	cfg := testCfg(dir, map[string]string{})
	if _, err := Load(cfg, dir, map[string]string{"ARES_LANG": "ru"}, allToolNames()); err == nil || !strings.Contains(err.Error(), "слишком много резервных моделей") {
		t.Errorf("ru too-long error = %v", err)
	}
	for _, lang := range []string{i18n.LangEN, i18n.LangRU} {
		if got := i18n.T(lang, "roles.error.agentFallbackTooLong", "worker", 9); !strings.Contains(got, "worker") || strings.Contains(got, "roles.error") {
			t.Errorf("i18n %s = %q", lang, got)
		}
	}
	if !config.ValidProvider("openai") {
		t.Fatal("sanity")
	}
}

func TestAgentsFallbackPreservedByModelEditsAndCanonicalWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "agents.json")
	content := `{"agents": {
		"orchestrator_smart": {"model": "deepseek/deepseek-chat"},
		"worker-very-smart": {"model": "deepseek/deepseek-chat", "fallback": ["alibaba/qwen4-max"]}
	}}`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SetAgentModel(path, "orchestrator_smart", "deepseek/deepseek-flash", "low"); err != nil {
		t.Fatalf("SetAgentModel: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"fallback"`) || !strings.Contains(string(raw), "alibaba/qwen4-max") {
		t.Errorf("SetAgentModel lost fallback:\n%s", raw)
	}
	// Сброс модели агента не удаляет его fallback (entry остаётся).
	if err := ResetAgentModel(path, "worker-very-smart"); err != nil {
		t.Fatalf("ResetAgentModel: %v", err)
	}
	raw, _ = os.ReadFile(path)
	if !strings.Contains(string(raw), "alibaba/qwen4-max") {
		t.Errorf("ResetAgentModel lost fallback:\n%s", raw)
	}
	// WriteAgentsContent/Canonical сохраняют fallback.
	if err := WriteAgentsContent(path, []byte(content)); err != nil {
		t.Fatalf("WriteAgentsContent: %v", err)
	}
	raw, _ = os.ReadFile(path)
	if !strings.Contains(string(raw), "alibaba/qwen4-max") {
		t.Errorf("WriteAgentsContent lost fallback:\n%s", raw)
	}
}
