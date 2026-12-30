package roles

import (
	"errors"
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

func TestResolveModelSpec(t *testing.T) {
	dir := t.TempDir()
	writeAgents(t, dir, `{"agents": {"worker": {"model": "deepseek/deepseek-chat"}}}`)
	rc := load(t, dir, map[string]string{})
	worker := rc.Role("worker")
	if worker == nil {
		t.Fatal("worker role missing")
	}
	list := providers.Presets()
	alibaba, ok := findPreset(list, "alibaba")
	if !ok {
		t.Fatal("alibaba preset missing")
	}
	base := *worker
	base.APIKey = "sk-should-be-cleared"
	base.APIKeyEnv = "WORKER_API_KEY"
	base.FallbackModels = []string{"deepseek/deepseek-flash"}

	got, err := ResolveModelSpec(list, base, "alibaba/qwen4-max", "en")
	if err != nil {
		t.Fatalf("ResolveModelSpec preset: %v", err)
	}
	if got.ProviderID != "alibaba" || got.Provider != "openai" || got.Model != "qwen4-max" || got.BaseURL != alibaba.BaseURL {
		t.Errorf("preset spec = %+v, want alibaba/qwen4-max @ %s", got, alibaba.BaseURL)
	}
	if got.APIKey != "" || got.APIKeyEnv != "" || len(got.FallbackModels) != 0 {
		t.Errorf("ResolveModelSpec must clear APIKey/APIKeyEnv/FallbackModels: %+v", got)
	}

	// "model" без '/' сохраняет провайдера/базу/ProviderID базовой роли и #effort.
	plain, err := ResolveModelSpec(list, base, "plain-model#low", "en")
	if err != nil {
		t.Fatalf("ResolveModelSpec plain: %v", err)
	}
	if plain.Model != "plain-model" || plain.Provider != worker.Provider || plain.ProviderID != worker.ProviderID || plain.BaseURL != worker.BaseURL || plain.ReasoningEffort != "low" {
		t.Errorf("plain spec = %+v, want base provider %s/%s model plain-model effort low", plain, worker.Provider, worker.BaseURL)
	}
	if plain.APIKey != "" || plain.APIKeyEnv != "" || len(plain.FallbackModels) != 0 {
		t.Errorf("plain spec must clear APIKey/APIKeyEnv/FallbackModels: %+v", plain)
	}

	for _, bad := range []string{"", "bad_preset_that_does_not_exist_xyz/model", "deepseek/", "/model", "deepseek/deepseek-chat#weird"} {
		if _, berr := ResolveModelSpec(list, base, bad, "en"); berr == nil {
			t.Errorf("ResolveModelSpec(%q) = nil error, want error", bad)
		}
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

func TestSetAgentFallbackPreservesFieldsValidatesAndClears(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	dir := t.TempDir()
	path := writeAgents(t, dir, `{"default_agent":"orchestrator_smart","agents":{"worker":{"model":"deepseek/deepseek-chat","thinking":"high","description":"keep"},"reviewer":{"model":"deepseek/deepseek-chat"}}}`)

	// Установка: порядок сохраняется, остальные поля/агенты не тронуты.
	if err := SetAgentFallback(path, "worker", []string{"deepseek/deepseek-flash", "groq/llama"}); err != nil {
		t.Fatalf("SetAgentFallback: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	for _, want := range []string{`"thinking": "high"`, `"description": "keep"`, `"fallback"`, `"deepseek/deepseek-flash"`, `"groq/llama"`, `"default_agent": "orchestrator_smart"`, `"reviewer"`} {
		if !strings.Contains(s, want) {
			t.Errorf("agents.json missing %s:\n%s", want, s)
		}
	}
	if strings.Index(s, "deepseek/deepseek-flash") > strings.Index(s, "groq/llama") {
		t.Errorf("fallback order not preserved in raw:\n%s", s)
	}
	rc := load(t, dir, map[string]string{})
	if got := strings.Join(rc.Role("worker").FallbackModels, ","); got != "deepseek/deepseek-flash,groq/llama" {
		t.Errorf("worker FallbackModels = %q", got)
	}
	if rc.Primary != "orchestrator_smart" {
		t.Errorf("default_agent/Primary = %q", rc.Primary)
	}
	if got := rc.Role("reviewer"); got == nil || got.Model != "deepseek-chat" || got.ProviderID != "deepseek" || len(got.FallbackModels) != 0 {
		t.Errorf("reviewer changed: %+v", got)
	}

	// Порядок: groq раньше deepseek.
	if err := SetAgentFallback(path, "worker", []string{"groq/llama", "deepseek/deepseek-flash"}); err != nil {
		t.Fatalf("SetAgentFallback reorder: %v", err)
	}
	raw, _ = os.ReadFile(path)
	s = string(raw)
	if strings.Index(s, "groq/llama") > strings.Index(s, "deepseek/deepseek-flash") {
		t.Errorf("reordered fallback not preserved in raw:\n%s", s)
	}
	rc = load(t, dir, map[string]string{})
	if got := strings.Join(rc.Role("worker").FallbackModels, ","); got != "groq/llama,deepseek/deepseek-flash" {
		t.Errorf("worker reordered FallbackModels = %q", got)
	}

	// Очистка: поле fallback удалено, остальные поля записи сохранены.
	if err := SetAgentFallback(path, "worker", nil); err != nil {
		t.Fatalf("SetAgentFallback clear: %v", err)
	}
	raw, _ = os.ReadFile(path)
	s = string(raw)
	if strings.Contains(s, `"fallback"`) {
		t.Errorf("worker fallback not removed:\n%s", s)
	}
	for _, want := range []string{`"model": "deepseek/deepseek-chat"`, `"thinking": "high"`, `"description": "keep"`} {
		if !strings.Contains(s, want) {
			t.Errorf("clear lost %s:\n%s", want, s)
		}
	}
	rc = load(t, dir, map[string]string{})
	if rc.Role("worker") == nil || len(rc.Role("worker").FallbackModels) != 0 {
		t.Errorf("worker after clear = %+v", rc.Role("worker"))
	}

	// Запись только из fallback у агента с model: fallback удалён, model остался.
	if err := SetAgentFallback(path, "reviewer", []string{"groq/llama"}); err != nil {
		t.Fatalf("SetAgentFallback reviewer: %v", err)
	}
	if err := SetAgentFallback(path, "reviewer", nil); err != nil {
		t.Fatalf("SetAgentFallback reviewer clear: %v", err)
	}
	raw, _ = os.ReadFile(path)
	s = string(raw)
	if strings.Contains(s, `"fallback"`) {
		t.Errorf("reviewer fallback not removed:\n%s", s)
	}
	if !strings.Contains(s, `"reviewer"`) {
		t.Errorf("reviewer entry removed though it has model:\n%s", s)
	}
	// Агент с записью только из fallback: очистка удаляет запись целиком.
	if err := SetAgentFallback(path, "builder", []string{"groq/llama"}); err != nil {
		t.Fatalf("SetAgentFallback builder: %v", err)
	}
	if err := SetAgentFallback(path, "builder", nil); err != nil {
		t.Fatalf("SetAgentFallback builder clear: %v", err)
	}
	raw, _ = os.ReadFile(path)
	if strings.Contains(string(raw), `"builder"`) {
		t.Errorf("builder entry not removed:\n%s", raw)
	}

	// Нет файла: пустой список — no-op (файл не создаётся); непустой — создаёт файл.
	missingDir := t.TempDir()
	missing := filepath.Join(missingDir, "agents.json")
	if err := SetAgentFallback(missing, "worker", nil); err != nil {
		t.Fatalf("SetAgentFallback missing clear: %v", err)
	}
	if _, err := os.Stat(missing); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing agents.json must not be created on clear: err=%v", err)
	}
	if err := SetAgentFallback(missing, "worker", []string{"deepseek/deepseek-flash"}); err != nil {
		t.Fatalf("SetAgentFallback missing set: %v", err)
	}
	raw, err = os.ReadFile(missing)
	if err != nil {
		t.Fatalf("agents.json not created: %v", err)
	}
	s = string(raw)
	if !strings.Contains(s, `"fallback"`) || !strings.Contains(s, `"deepseek/deepseek-flash"`) {
		t.Errorf("created agents.json content:\n%s", s)
	}
	if !strings.Contains(s, "\n  \"agents\"") {
		t.Errorf("created agents.json must be 2-space indented:\n%s", s)
	}

	// Ошибки валидации: файл не изменяется.
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	nine := []string{"m1", "m2", "m3", "m4", "m5", "m6", "m7", "m8", "m9"}
	cases := []struct {
		name string
		id   string
		p    string
		fb   []string
		want string
	}{
		{"too many", "worker", path, nine, "too many fallback models"},
		{"duplicate", "worker", path, []string{"groq/llama", "groq/llama"}, "duplicate fallback model"},
		{"empty spec", "worker", path, []string{""}, "invalid model specification"},
		{"blank spec", "worker", path, []string{"  "}, "invalid model specification"},
		{"empty agent id", "  ", path, []string{"groq/llama"}, "empty agent id"},
		{"empty path", "worker", "  ", []string{"groq/llama"}, "empty agents.json path"},
	}
	for _, tc := range cases {
		err := SetAgentFallback(tc.p, tc.id, tc.fb)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want contains %q", tc.name, err, tc.want)
		}
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Errorf("agents.json changed on validation errors:\nbefore:\n%s\nafter:\n%s", before, after)
	}

	// RU-локализация дубликата.
	t.Setenv("ARES_LANG", "ru")
	err = SetAgentFallback(path, "worker", []string{"groq/llama", "groq/llama"})
	if err == nil || !strings.Contains(err.Error(), "дубликат резервной модели") || strings.Contains(err.Error(), "roles.error") {
		t.Errorf("ru duplicate error = %v", err)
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
