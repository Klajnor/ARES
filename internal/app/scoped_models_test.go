package app

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestRuntimeScopedModelsOverrideAndEnv(t *testing.T) {
	// env-only path
	rtEnv, err := New(filterOptions(t, nil, map[string]string{"ARES_SCOPED_MODELS": "env-model, env-*"}))
	if err != nil {
		t.Fatalf("New(env): %v", err)
	}
	if want := []string{"env-model", "env-*"}; !reflect.DeepEqual(rtEnv.Config.ScopedModels, want) {
		t.Errorf("env ScopedModels = %v, want %v", rtEnv.Config.ScopedModels, want)
	}

	// no env and no options -> empty
	rtNone, err := New(filterOptions(t, nil, nil))
	if err != nil {
		t.Fatalf("New(none): %v", err)
	}
	if len(rtNone.Config.ScopedModels) != 0 {
		t.Errorf("ScopedModels = %v, want empty", rtNone.Config.ScopedModels)
	}

	// options override env, normalized (trim, dedupe case-insensitive, first spelling kept)
	opts := filterOptions(t, nil, map[string]string{"ARES_SCOPED_MODELS": "env-model"})
	opts.ScopedModels = []string{"OpenAI/GPT-4o*", "openai/gpt-4o*", " gpt-4o "}
	rt, err := New(opts)
	if err != nil {
		t.Fatalf("New(override): %v", err)
	}
	want := []string{"OpenAI/GPT-4o*", "gpt-4o"}
	if !reflect.DeepEqual(rt.Config.ScopedModels, want) {
		t.Errorf("override ScopedModels = %v, want %v", rt.Config.ScopedModels, want)
	}
	rt.Close()
}

func TestRuntimeScopedModelsPersistSettings(t *testing.T) {
	isolateProcessEnv(t,
		"AI_API_KEY", "ARES_API_KEY", "ARES_PROVIDER", "ARES_MODEL",
		"ARES_BASE_URL", "ARES_REASONING_EFFORT", "ARES_LANG", "ARES_DATA_DIR",
		"ARES_SCOPED_MODELS",
	)
	dataDir := filepath.Join(t.TempDir(), "data")
	t.Setenv("ARES_DATA_DIR", dataDir)
	if _, err := os.Stat(dataDir); os.IsNotExist(err) {
		_ = os.MkdirAll(dataDir, 0o755)
	}

	// override survives PersistSettings even when ARES_SCOPED_MODELS is updated in settings
	opts := filterOptions(t, nil, map[string]string{"ARES_DATA_DIR": dataDir})
	opts.ScopedModels = []string{"cli-model"}
	rt, err := New(opts)
	if err != nil {
		t.Fatalf("New(override): %v", err)
	}
	if err := rt.PersistSettings(map[string]string{"ARES_MODEL": "gpt-4o-mini", "ARES_SCOPED_MODELS": "env-model"}, nil); err != nil {
		t.Fatalf("PersistSettings(override): %v", err)
	}
	if want := []string{"cli-model"}; !reflect.DeepEqual(rt.Config.ScopedModels, want) {
		t.Errorf("ScopedModels after PersistSettings (override) = %v, want %v", rt.Config.ScopedModels, want)
	}
	rt.Close()

	// without override the env-loaded value applies after PersistSettings reload
	optsEnv := filterOptions(t, nil, map[string]string{"ARES_DATA_DIR": dataDir})
	rtEnv, err := New(optsEnv)
	if err != nil {
		t.Fatalf("New(env): %v", err)
	}
	if err := rtEnv.PersistSettings(map[string]string{"ARES_SCOPED_MODELS": "persisted-*, gpt-4o"}, nil); err != nil {
		t.Fatalf("PersistSettings(env): %v", err)
	}
	if want := []string{"persisted-*", "gpt-4o"}; !reflect.DeepEqual(rtEnv.Config.ScopedModels, want) {
		t.Errorf("ScopedModels after PersistSettings (env) = %v, want %v", rtEnv.Config.ScopedModels, want)
	}
	rtEnv.Close()
}
