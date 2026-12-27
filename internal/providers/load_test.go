package providers_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"ares/internal/providers"
)

func writeModelsJSON(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "models.json"), []byte(content), 0o600); err != nil {
		t.Fatalf("write models.json: %v", err)
	}
	return dir
}

func TestNewPresetsSanity(t *testing.T) {
	want := map[string]struct{ base, model string }{
		"google":      {"https://generativelanguage.googleapis.com/v1beta/openai", "gemini-2.5-flash"},
		"groq":        {"https://api.groq.com/openai/v1", "llama-3.3-70b-versatile"},
		"mistral":     {"https://api.mistral.ai/v1", "mistral-large-latest"},
		"xai":         {"https://api.x.ai/v1", "grok-3"},
		"opencode-go": {"https://opencode.ai/inference/go/openai/v1", "kimi-k3"},
	}
	for id, w := range want {
		p, ok := providers.Find(id)
		if !ok {
			t.Fatalf("Find(%q) = false", id)
		}
		if p.API != "openai" {
			t.Errorf("%s API = %q, want openai", id, p.API)
		}
		if p.BaseURL != w.base {
			t.Errorf("%s BaseURL = %q, want %q", id, p.BaseURL, w.base)
		}
		if p.DefaultModel != w.model {
			t.Errorf("%s DefaultModel = %q, want %q", id, p.DefaultModel, w.model)
		}
		if !p.NeedsKey || p.KeyHint == "" {
			t.Errorf("%s: NeedsKey=%v KeyHint=%q", id, p.NeedsKey, p.KeyHint)
		}
	}
	list := providers.Presets()
	if list[len(list)-1].ID != "custom" {
		t.Errorf("last preset = %q, want custom", list[len(list)-1].ID)
	}
}

func TestLoadMissingFileEqualsPresets(t *testing.T) {
	// Load статичен: env-ключи по KeyEnv подставляет рантайм, не Load.
	t.Setenv("OPENCODE_API_KEY", "oc_sk_test")
	got, err := providers.Load(t.TempDir())
	if err != nil {
		t.Fatalf("Load(missing) error: %v", err)
	}
	want := providers.Presets()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Load(missing) != Presets()")
	}
	if got, err := providers.Load(""); err != nil || len(got) != len(want) {
		t.Errorf("Load(\"\") = %d, %v; want %d, nil", len(got), err, len(want))
	}
}

func TestLoadInvalidJSON(t *testing.T) {
	dir := writeModelsJSON(t, `{"providers": {`)
	if _, err := providers.Load(dir); err == nil {
		t.Fatal("Load(invalid json) = nil error, want error")
	}
}

func TestLoadInvalidProviderID(t *testing.T) {
	dir := writeModelsJSON(t, `{"providers": {"Bad ID": {"baseUrl": "https://x.example/v1"}}}`)
	_, err := providers.Load(dir)
	if err == nil {
		t.Fatal("Load(invalid id) = nil error, want error")
	}
	if !strings.Contains(err.Error(), "Bad ID") {
		t.Errorf("error %q should mention provider id", err.Error())
	}
}

func TestLoadInvalidAPI(t *testing.T) {
	dir := writeModelsJSON(t, `{"providers": {"acme": {"api": "bogus", "baseUrl": "https://x.example/v1"}}}`)
	if _, err := providers.Load(dir); err == nil {
		t.Fatal("Load(invalid api) = nil error, want error")
	}
	dir = writeModelsJSON(t, `{"providers": {"openai": {"api": "bogus"}}}`)
	if _, err := providers.Load(dir); err == nil {
		t.Fatal("Load(invalid api override) = nil error, want error")
	}
}

func TestLoadNewProviderMissingBaseURL(t *testing.T) {
	dir := writeModelsJSON(t, `{"providers": {"acme": {"name": "Acme"}}}`)
	if _, err := providers.Load(dir); err == nil {
		t.Fatal("Load(new without baseUrl) = nil error, want error")
	}
}

func TestLoadEmptyProvidersIsBuiltins(t *testing.T) {
	dir := writeModelsJSON(t, `{"providers": {}}`)
	got, err := providers.Load(dir)
	if err != nil {
		t.Fatalf("Load(empty) error: %v", err)
	}
	if !reflect.DeepEqual(got, providers.Presets()) {
		t.Errorf("Load(empty) != Presets()")
	}
}

func TestLoadOverridesBuiltin(t *testing.T) {
	dir := writeModelsJSON(t, `{
		"providers": {
			"openai": {
				"name": "OpenAI Proxy",
				"baseUrl": "https://proxy.example/v1",
				"apiKey": "literal-key",
				"needsKey": false,
				"keyHint": "",
				"defaultModel": "gpt-4.1",
				"models": [{"id": "gpt-4.1", "desc": "pro"}, {"id": "gpt-4.1-mini"}]
			}
		},
		"unknownTopLevel": 42
	}`)
	list, err := providers.Load(dir)
	if err != nil {
		t.Fatalf("Load error: %v", err)
	}
	p, ok := providers.MatchIn(list, "openai", "https://proxy.example/v1/")
	if !ok {
		t.Fatal("MatchIn(proxy) = false")
	}
	if p.ID != "openai" {
		t.Errorf("ID = %q, want openai", p.ID)
	}
	if p.Name != "OpenAI Proxy" || p.NeedsKey || p.APIKey != "literal-key" || p.DefaultModel != "gpt-4.1" || p.KeyHint != "https://platform.openai.com/api-keys" {
		t.Errorf("override not applied (empty fields must keep built-in): %+v", p)
	}
	if len(p.Models) != 2 || p.Models[0].Desc != "pro" {
		t.Errorf("models not replaced: %+v", p.Models)
	}
	if p.API != "openai" {
		t.Errorf("API = %q, want openai", p.API)
	}

	// Частичное переопределение сохраняет остальные поля встроенного пресета.
	dir2 := writeModelsJSON(t, `{"providers": {"anthropic": {"name": "Anthropic Proxy"}}}`)
	list2, err := providers.Load(dir2)
	if err != nil {
		t.Fatalf("Load(partial) error: %v", err)
	}
	a, ok := providers.Find("anthropic")
	if !ok {
		t.Fatal("builtin anthropic missing")
	}
	if a.BaseURL != "https://api.anthropic.com" || a.API != "anthropic" || len(a.Models) == 0 || !a.NeedsKey || a.KeyHint != "https://console.anthropic.com/settings/keys" {
		t.Errorf("builtin fields lost: %+v", a)
	}
	if len(list2) != len(providers.Presets()) {
		t.Errorf("override changed preset count: %d", len(list2))
	}
}

func TestLoadNewProvidersSortedBeforeCustom(t *testing.T) {
	dir := writeModelsJSON(t, `{
		"providers": {
			"zeta": {"baseUrl": "https://zeta.example/v1", "apiKey": "k", "models": [{"id": "z1"}]},
			"alpha": {"name": "Alpha", "api": "anthropic", "baseUrl": "https://alpha.example", "needsKey": false, "defaultModel": "a1"},
			"middle": {"baseUrl": "https://middle.example/v1"}
		}
	}`)
	list, err := providers.Load(dir)
	if err != nil {
		t.Fatalf("Load error: %v", err)
	}
	n := len(list)
	if list[n-1].ID != "custom" {
		t.Fatalf("last = %q, want custom", list[n-1].ID)
	}
	// Новые идут перед custom, отсортированы по id.
	gotNew := []string{list[n-4].ID, list[n-3].ID, list[n-2].ID}
	wantNew := []string{"alpha", "middle", "zeta"}
	if !reflect.DeepEqual(gotNew, wantNew) {
		t.Errorf("new providers order = %v, want %v", gotNew, wantNew)
	}
	alpha, ok := providers.MatchIn(list, "anthropic", "https://alpha.example/")
	if !ok || alpha.ID != "alpha" || alpha.Name != "Alpha" || alpha.NeedsKey || alpha.DefaultModel != "a1" || alpha.API != "anthropic" {
		t.Errorf("alpha = %+v, %v", alpha, ok)
	}
	zeta, ok := providers.MatchIn(list, "openai", "https://zeta.example/v1")
	if !ok || zeta.ID != "zeta" || zeta.Name != "zeta" || !zeta.NeedsKey || zeta.API != "openai" || zeta.APIKey != "k" {
		t.Errorf("zeta = %+v, %v", zeta, ok)
	}
	models := providers.ModelsForIn(list, "openai", "HTTPS://ZETA.EXAMPLE/V1///")
	if len(models) != 1 || models[0].ID != "z1" {
		t.Errorf("ModelsForIn(zeta) = %+v", models)
	}
	if alpha, ok := providers.MatchIn(list, "openai", "https://alpha.example"); ok {
		t.Errorf("API mismatch matched: %+v", alpha)
	}
	// Пустой baseURL и custom не матчатся.
	if p, ok := providers.MatchIn([]providers.Provider{{ID: "empty", API: "openai", BaseURL: ""}, {ID: "custom", API: "openai", BaseURL: "https://custom.example"}}, "openai", "https://custom.example"); ok {
		t.Errorf("skipped entries matched: %+v", p)
	}
	if got := providers.ModelsForIn(list, "openai", "https://unknown.example"); len(got) != 0 {
		t.Errorf("ModelsForIn(unknown) = %+v, want empty", got)
	}
}

func TestLoadAPIKeyInterpolation(t *testing.T) {
	t.Setenv("ARES_TEST_KEY", "secret-value")
	dir := writeModelsJSON(t, `{
		"providers": {
			"envs": {
				"baseUrl": "https://envs.example/v1",
				"apiKey": "$ARES_TEST_KEY/${ARES_TEST_KEY}-$$literal-${ARES_TEST_MISSING}-$ARES_TEST_MISSING-$1-$"
			}
		}
	}`)
	list, err := providers.Load(dir)
	if err != nil {
		t.Fatalf("Load error: %v", err)
	}
	p, ok := providers.MatchIn(list, "openai", "https://envs.example/v1")
	if !ok {
		t.Fatal("MatchIn(envs) = false")
	}
	want := "secret-value/secret-value-$literal---$1-$"
	if p.APIKey != want {
		t.Errorf("APIKey = %q, want %q", p.APIKey, want)
	}
}

func TestLoadReturnsFreshCopy(t *testing.T) {
	dir := writeModelsJSON(t, `{"providers": {"acme": {"baseUrl": "https://acme.example/v1", "models": [{"id": "m1"}]}}}`)
	list, err := providers.Load(dir)
	if err != nil {
		t.Fatalf("Load error: %v", err)
	}
	list[0].Models[0].ID = "mutated"
	list[0].Name = "mutated"
	again, _ := providers.Find("deepseek")
	if again.Models[0].ID == "mutated" || again.Name == "mutated" {
		t.Errorf("Load shares data with Presets: %+v", again)
	}
	// Мутация результата не влияет на повторный Load.
	list2, _ := providers.Load(dir)
	for _, p := range list2 {
		if p.ID == "acme" && (len(p.Models) != 1 || p.Models[0].ID != "m1") {
			t.Errorf("second Load affected: %+v", p)
		}
	}
}

func TestLoadDoesNotResolveKeyEnv(t *testing.T) {
	t.Setenv("OPENCODE_API_KEY", "oc_sk_test")
	got, err := providers.Load(t.TempDir())
	if err != nil {
		t.Fatalf("Load error: %v", err)
	}
	p, ok := providers.MatchIn(got, "openai", "https://opencode.ai/inference/go/openai/v1")
	if !ok {
		t.Fatal("MatchIn(opencode-go) = false")
	}
	if p.APIKey != "" || p.KeyEnv != "OPENCODE_API_KEY" {
		t.Errorf("opencode-go APIKey=%q KeyEnv=%q, want empty/OPENCODE_API_KEY", p.APIKey, p.KeyEnv)
	}
	if !reflect.DeepEqual(got, providers.Presets()) {
		t.Error("Load must stay static w.r.t. env (compare Presets)")
	}
	if got, err := providers.Load(""); err != nil {
		t.Fatalf("Load(\"\") error: %v", err)
	} else if !reflect.DeepEqual(got, providers.Presets()) {
		t.Error("Load(\"\") must stay static w.r.t. env")
	}
	if p, _ := providers.Find("opencode-go"); p.APIKey != "" {
		t.Errorf("Find/opencode-go APIKey = %q, want empty", p.APIKey)
	}
	// Load возвращает свежие копии (мутация KeyEnv/APIKey не влияет на Presets).
	got[0].APIKey = "mutated"
	got[0].KeyEnv = "MUTATED"
	again, _ := providers.Load(t.TempDir())
	for _, p := range again {
		if p.ID == "deepseek" && (p.APIKey == "mutated" || p.KeyEnv == "MUTATED") {
			t.Errorf("Load shares state: %+v", p)
		}
	}
}

func TestLoadKeyEnvMergeAndExplicitAPIKey(t *testing.T) {
	t.Setenv("OPENCODE_API_KEY", "oc_sk_env")
	t.Setenv("MY_GO_KEY", "my-go-secret")

	// Явный apiKey из models.json сохраняется; env в APIKey не подставляется.
	dir := writeModelsJSON(t, `{"providers": {"opencode-go": {"apiKey": "explicit-key"}}}`)
	list, err := providers.Load(dir)
	if err != nil {
		t.Fatalf("Load error: %v", err)
	}
	p, ok := providers.MatchIn(list, "openai", "https://opencode.ai/inference/go/openai/v1")
	if !ok {
		t.Fatal("MatchIn(opencode-go) = false")
	}
	if p.APIKey != "explicit-key" || p.KeyEnv != "OPENCODE_API_KEY" {
		t.Errorf("APIKey=%q KeyEnv=%q, want explicit-key/OPENCODE_API_KEY", p.APIKey, p.KeyEnv)
	}

	// Пустой keyEnv/частичное переопределение сохраняют встроенный KeyEnv.
	dir2 := writeModelsJSON(t, `{"providers": {"opencode-go": {"name": "Go Proxy", "keyEnv": ""}}}`)
	list2, err := providers.Load(dir2)
	if err != nil {
		t.Fatalf("Load error: %v", err)
	}
	p2, _ := providers.MatchIn(list2, "openai", "https://opencode.ai/inference/go/openai/v1")
	if p2.Name != "Go Proxy" || p2.KeyEnv != "OPENCODE_API_KEY" || p2.APIKey != "" {
		t.Errorf("partial override = %+v", p2)
	}

	// Непустой keyEnv перекрывает встроенный; APIKey остаётся пустым.
	dir3 := writeModelsJSON(t, `{"providers": {"opencode-go": {"keyEnv": "MY_GO_KEY"}}}`)
	list3, err := providers.Load(dir3)
	if err != nil {
		t.Fatalf("Load error: %v", err)
	}
	p3, _ := providers.MatchIn(list3, "openai", "https://opencode.ai/inference/go/openai/v1")
	if p3.KeyEnv != "MY_GO_KEY" || p3.APIKey != "" {
		t.Errorf("keyEnv override = %+v", p3)
	}
}

func TestLoadCustomProviderKeyEnv(t *testing.T) {
	t.Setenv("ACME_API_KEY", "acme-secret")
	dir := writeModelsJSON(t, `{"providers": {"acme": {"baseUrl": "https://acme.example/v1", "keyEnv": "ACME_API_KEY"}}}`)
	list, err := providers.Load(dir)
	if err != nil {
		t.Fatalf("Load error: %v", err)
	}
	p, ok := providers.MatchIn(list, "openai", "https://acme.example/v1")
	if !ok || p.APIKey != "" || p.KeyEnv != "ACME_API_KEY" {
		t.Errorf("acme = %+v, %v; want KeyEnv metadata and empty APIKey in Load", p, ok)
	}
	// Явный apiKey сосуществует с keyEnv.
	dir2 := writeModelsJSON(t, `{"providers": {"acme": {"baseUrl": "https://acme.example/v1", "apiKey": "literal", "keyEnv": "ACME_API_KEY"}}}`)
	list2, err := providers.Load(dir2)
	if err != nil {
		t.Fatalf("Load error: %v", err)
	}
	p2, _ := providers.MatchIn(list2, "openai", "https://acme.example/v1")
	if p2.APIKey != "literal" || p2.KeyEnv != "ACME_API_KEY" {
		t.Errorf("acme explicit = %+v", p2)
	}
}

// TestLoadModelContextField: необязательное поле окна контекста у модели в models.json —
// первый непустой из ключей context/contextWindow/context_window/contextLength/context_length.
func TestLoadModelContextField(t *testing.T) {
	cases := []struct {
		name  string
		field string
		want  int
	}{
		{"context", `"context": 300000`, 300000},
		{"contextWindow", `"contextWindow": 400000`, 400000},
		{"context_window", `"context_window": 500000`, 500000},
		{"contextLength", `"contextLength": 600000`, 600000},
		{"context_length", `"context_length": 700000`, 700000},
		{"string", `"context": "800000"`, 800000},
		{"zero", `"context": 0`, 0},
		{"absent", `"contextWindow": "", "context": 900000`, 900000},
	}
	for _, tc := range cases {
		dir := writeModelsJSON(t, `{"providers": {"acme": {"baseUrl": "https://acme.example/v1", "models": [{"id": "a1", `+tc.field+`}]}}}`)
		list, err := providers.Load(dir)
		if err != nil {
			t.Fatalf("%s: Load: %v", tc.name, err)
		}
		w, ok := providers.ModelContextWindow(list, "openai", "https://acme.example/v1", "a1")
		if tc.want == 0 {
			if ok || w != 0 {
				t.Errorf("%s: ModelContextWindow = (%d,%v), want (0,false)", tc.name, w, ok)
			}
			continue
		}
		if !ok || w != tc.want {
			t.Errorf("%s: ModelContextWindow = (%d,%v), want (%d,true)", tc.name, w, ok, tc.want)
		}
	}
}

// TestLoadModelContextInvalid: отрицательное, нечисловое и абсурдно большое окно → ошибка загрузки.
func TestLoadModelContextInvalid(t *testing.T) {
	for _, field := range []string{
		`"context": -1`,
		`"context": "abc"`,
		`"context": 1.5`,
		`"contextWindow": 1099511627777`,
	} {
		dir := writeModelsJSON(t, `{"providers": {"acme": {"baseUrl": "https://acme.example/v1", "models": [{"id": "a1", `+field+`}]}}}`)
		_, err := providers.Load(dir)
		if err == nil {
			t.Fatalf("%s: Load = nil error, want error", field)
		}
		if !strings.Contains(err.Error(), `providers: provider "acme" model "a1": invalid context`) {
			t.Errorf("%s: err = %v", field, err)
		}
	}
}

// TestLoadModelContextOverridePreset: models.json переопределяет модели пресета вместе с окном.
func TestLoadModelContextOverridePreset(t *testing.T) {
	dir := writeModelsJSON(t, `{"providers": {"openai": {"models": [{"id": "gpt-4o", "context": 555000}]}}}`)
	list, err := providers.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if w, ok := providers.ModelContextWindow(list, "openai", "https://api.openai.com/v1", "gpt-4o"); !ok || w != 555000 {
		t.Errorf("override gpt-4o = (%d,%v), want (555000,true)", w, ok)
	}
	if w, ok := providers.ModelContextWindow(list, "openai", "https://api.openai.com/v1", "gpt-4o-mini"); ok || w != 0 {
		t.Errorf("gpt-4o-mini после переопределения = (%d,%v), want (0,false)", w, ok)
	}
}
