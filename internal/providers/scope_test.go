package providers_test

import (
	"testing"

	"ares/internal/providers"
)

func TestInScope(t *testing.T) {
	cases := []struct {
		name      string
		patterns  []string
		provider  string
		model     string
		wantMatch bool
	}{
		{"empty patterns allow all", nil, "openai", "gpt-4o", true},
		{"exact model", []string{"deepseek-chat"}, "deepseek", "deepseek-chat", true},
		{"case-insensitive model", []string{"DeepSeek-Chat"}, "deepseek", "deepseek-chat", true},
		{"case-insensitive provider", []string{"OPENAI/gpt-4o"}, "openai", "gpt-4o", true},
		{"star suffix", []string{"gpt-4o*"}, "openai", "gpt-4o-mini", true},
		{"star prefix", []string{"*mini"}, "openai", "o4-mini", true},
		{"question mark one rune", []string{"gpt-4?"}, "openai", "gpt-4o", true},
		{"question mark wrong length", []string{"gpt-4?"}, "openai", "gpt-4o-mini", false},
		{"model-only pattern not matched by openrouter path", []string{"gpt-4o-mini"}, "openrouter", "openai/gpt-4o-mini", false},
		{"openrouter star matches nested path", []string{"openrouter/*"}, "openrouter", "openai/gpt-4o-mini", true},
		{"openrouter nested wildcard", []string{"openrouter/openai/*"}, "openrouter", "openai/gpt-4o-mini", true},
		{"provider prefix mismatch", []string{"openai/*"}, "openrouter", "openai/gpt-4o-mini", false},
		{"model-only deepseek* matches model id", []string{"deepseek*"}, "deepseek", "deepseek-chat", true},
		{"model-only deepseek* does not match provider", []string{"deepseek*"}, "deepseek", "other-model", false},
		{"non-matching", []string{"claude*"}, "openai", "gpt-4o", false},
		{"one of several patterns matches", []string{"claude*", "openai/gpt-4o"}, "openai", "gpt-4o", true},
		{"empty pattern ignored", []string{"", "  "}, "openai", "gpt-4o", true},
	}
	for _, tc := range cases {
		if got := providers.InScope(tc.patterns, tc.provider, tc.model); got != tc.wantMatch {
			t.Errorf("%s: InScope(%v, %q, %q) = %v, want %v", tc.name, tc.patterns, tc.provider, tc.model, got, tc.wantMatch)
		}
	}
}

func TestSortModelsByID(t *testing.T) {
	models := []providers.ModelInfo{
		{ID: "qwen4-max"}, {ID: "GLM-5.4"}, {ID: "MiniMax-M2.5"}, {ID: "kimi-k2.5"},
		{ID: "deepseek-v4-pro"}, {ID: "Qwen3.8-Max"},
	}
	got := providers.SortModelsByID(models)
	// qwen3.8-max < qwen4-max: '3' < '4'.
	want := []string{"deepseek-v4-pro", "GLM-5.4", "kimi-k2.5", "MiniMax-M2.5", "Qwen3.8-Max", "qwen4-max"}
	if len(got) != len(want) {
		t.Fatalf("SortModelsByID len = %d, want %d", len(got), len(want))
	}
	for i, w := range want {
		if got[i].ID != w {
			t.Errorf("SortModelsByID[%d] = %q, want %q", i, got[i].ID, w)
		}
	}
	// input order untouched
	if models[0].ID != "qwen4-max" || models[1].ID != "GLM-5.4" || models[5].ID != "Qwen3.8-Max" {
		t.Errorf("SortModelsByID mutated input order: %v", models)
	}
	// fresh slice: mutation of result does not touch input
	got[0].ID = "mutated"
	if models[0].ID != "qwen4-max" {
		t.Errorf("SortModelsByID shares backing array with input: %v", models)
	}
	// tie-break: equal ignoring case → by ID as-is ('G' < 'g')
	tie := providers.SortModelsByID([]providers.ModelInfo{{ID: "glm"}, {ID: "GLM"}})
	if len(tie) != 2 || tie[0].ID != "GLM" || tie[1].ID != "glm" {
		t.Errorf("SortModelsByID tie-break = %v, want [GLM glm]", tie)
	}
	if n := providers.SortModelsByID(nil); len(n) != 0 {
		t.Errorf("SortModelsByID(nil) len = %d, want 0", len(n))
	}
	if e := providers.SortModelsByID([]providers.ModelInfo{}); len(e) != 0 {
		t.Errorf("SortModelsByID(empty) len = %d, want 0", len(e))
	}
}

func TestFilterModels(t *testing.T) {
	models := []providers.ModelInfo{
		{ID: "gpt-4o-mini", Desc: "fast"},
		{ID: "gpt-4o"},
		{ID: "o4-mini", Desc: "reasoning"},
	}
	got := providers.FilterModels([]string{"gpt-4o*", "o4-mini"}, "openai", models)
	if len(got) != 3 {
		t.Fatalf("FilterModels = %v, want all three", got)
	}
	if got[0].ID != "gpt-4o-mini" || got[1].ID != "gpt-4o" || got[2].ID != "o4-mini" {
		t.Errorf("FilterModels order not preserved: %v", got)
	}
	// fresh slice: mutation does not touch input
	got[0].ID = "mutated"
	if models[0].ID != "gpt-4o-mini" {
		t.Errorf("FilterModels shares backing array with input: %v", models)
	}
	only := providers.FilterModels([]string{"o4-mini"}, "openai", models)
	if len(only) != 1 || only[0].ID != "o4-mini" {
		t.Errorf("FilterModels(o4-mini) = %v", only)
	}
	if none := providers.FilterModels([]string{"claude*"}, "openai", models); none != nil {
		t.Errorf("FilterModels(no match) = %v, want nil", none)
	}
	if all := providers.FilterModels(nil, "openai", models); len(all) != len(models) {
		t.Errorf("FilterModels(empty patterns) = %v, want %d models", all, len(models))
	}
}
