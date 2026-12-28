package providers

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildMergedModelsJSONMergesAndPreservesFields(t *testing.T) {
	dir := t.TempDir()
	existing := `{
  "customTop": {"keep": true},
  "providers": {
    "acme": {
      "api": "openai",
      "baseUrl": "https://old.example/v1",
      "headers": {"X-Old": "1"},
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
	path := filepath.Join(dir, "models.json")
	if err := os.WriteFile(path, []byte(existing), 0o600); err != nil {
		t.Fatal(err)
	}
	fields, err := ExistingProviderFields(dir, "acme")
	if err != nil || len(fields) == 0 || string(fields["baseUrl"]) != `"https://old.example/v1"` {
		t.Fatalf("ExistingProviderFields(acme) = %v, %v", fields, err)
	}
	if empty, err := ExistingProviderFields(dir, "missing"); err != nil || len(empty) != 0 {
		t.Errorf("ExistingProviderFields(missing) = %v, %v", empty, err)
	}
	out, err := BuildMergedModelsJSON(dir, map[string]map[string]any{
		"acme": {
			"baseUrl": "https://new.example/v1",
			"models":  []any{map[string]any{"id": "m1", "context": 1000}},
		},
		"fresh": {
			"api":     "anthropic",
			"baseUrl": "https://fresh.example",
			"name":    "Fresh",
			"keyEnvs": []string{"FRESH_KEY"},
			"models":  []any{map[string]any{"id": "f1"}},
		},
	})
	if err != nil {
		t.Fatalf("BuildMergedModelsJSON: %v", err)
	}
	text := string(out)
	if !strings.HasSuffix(text, "\n") || !strings.Contains(text, `"customTop"`) {
		t.Errorf("top-level unknown key / newline lost:\n%s", text)
	}
	if err := os.WriteFile(path, out, 0o600); err != nil {
		t.Fatal(err)
	}
	list, err := Load(dir)
	if err != nil {
		t.Fatalf("Load merged: %v", err)
	}
	var acme, keepme, fresh *Provider
	for i := range list {
		switch list[i].ID {
		case "acme":
			acme = &list[i]
		case "keepme":
			keepme = &list[i]
		case "fresh":
			fresh = &list[i]
		}
	}
	if acme == nil || acme.BaseURL != "https://new.example/v1" {
		t.Fatalf("acme = %+v", acme)
	}
	if !acme.DisableReasoningEffort || acme.Headers["X-Old"] != "1" || len(acme.KeyEnvs) != 1 || acme.KeyEnvs[0] != "OLD_KEY" {
		t.Errorf("acme preserved fields lost: %+v", acme)
	}
	if len(acme.Models) != 1 || acme.Models[0].ID != "m1" || acme.Models[0].Context != 1000 {
		t.Errorf("acme models = %+v", acme.Models)
	}
	if keepme == nil || keepme.BaseURL != "https://keep.example/v1" || len(keepme.Models) != 1 {
		t.Errorf("keepme lost: %+v", keepme)
	}
	if fresh == nil || fresh.API != "anthropic" || fresh.Name != "Fresh" || fresh.BaseURL != "https://fresh.example" || len(fresh.KeyEnvs) != 1 || fresh.KeyEnvs[0] != "FRESH_KEY" {
		t.Errorf("fresh = %+v", fresh)
	}
}

func TestBuildMergedModelsJSONValidatesBeforeWrite(t *testing.T) {
	dir := t.TempDir()
	existing := `{"providers":{"keep":{"api":"openai","baseUrl":"https://keep.example/v1"}}}`
	path := filepath.Join(dir, "models.json")
	if err := os.WriteFile(path, []byte(existing), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name  string
		patch map[string]map[string]any
	}{
		{"bad api", map[string]map[string]any{"acme": {"api": "bogus", "baseUrl": "https://a.example/v1"}}},
		{"negative cost", map[string]map[string]any{"acme": {"api": "openai", "baseUrl": "https://a.example/v1", "models": []any{map[string]any{"id": "m", "cost": map[string]any{"input": -1}}}}}},
		{"bad id", map[string]map[string]any{"Bad ID": {"api": "openai", "baseUrl": "https://a.example/v1"}}},
		{"new provider no base", map[string]map[string]any{"newone": {"api": "openai"}}},
	}
	for _, tc := range cases {
		if _, err := BuildMergedModelsJSON(dir, tc.patch); err == nil {
			t.Errorf("%s: expected validation error", tc.name)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != existing {
		t.Errorf("BuildMergedModelsJSON must not modify models.json on disk:\n%s", got)
	}
}
