package providers

import (
	"os"
	"path/filepath"
	"testing"
)

func TestModelHiddenFieldAndPickerHelper(t *testing.T) {
	dir := t.TempDir()
	raw := `{"providers": {"acme": {
		"api": "openai",
		"baseUrl": "https://acme.example/v1",
		"models": [{"id": "shown"}, {"id": "hidden-one", "hidden": true}]
	}}}`
	if err := os.WriteFile(filepath.Join(dir, "models.json"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	list, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	p, ok := findProviderForTest(list, "acme")
	if !ok {
		t.Fatal("acme preset missing")
	}
	if len(p.Models) != 2 {
		t.Fatalf("models = %+v", p.Models)
	}
	if p.Models[0].Hidden {
		t.Errorf("shown model must not be hidden: %+v", p.Models[0])
	}
	if !p.Models[1].Hidden {
		t.Errorf("hidden-one must have Hidden=true: %+v", p.Models[1])
	}
	if ModelHiddenForPicker(p, p.Models[0], nil) {
		t.Error("shown model must be visible")
	}
	if !ModelHiddenForPicker(p, p.Models[1], nil) {
		t.Error("hidden model (models.json) must be hidden for picker")
	}
	ui := map[string]bool{"acme/shown": true}
	if !ModelHiddenForPicker(p, p.Models[0], ui) {
		t.Error("UI-hidden model must be hidden for picker")
	}
	if ModelHiddenForPicker(p, p.Models[0], map[string]bool{"other/x": true}) {
		t.Error("irrelevant UI-hidden key must not hide model")
	}
	// Presets() — встроенные пресеты без hidden.
	for _, preset := range Presets() {
		for _, m := range preset.Models {
			if m.Hidden {
				t.Errorf("builtin preset %s model %s unexpectedly hidden", preset.ID, m.ID)
			}
		}
	}
}

func findProviderForTest(list []Provider, id string) (Provider, bool) {
	for _, p := range list {
		if p.ID == id {
			return p, true
		}
	}
	return Provider{}, false
}
