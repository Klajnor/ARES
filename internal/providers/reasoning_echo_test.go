package providers_test

import (
	"testing"

	"ares/internal/providers"
)

// TestReasoningContentEchoOption: provider-level опция reasoningContentEcho (true/false)
// парсится в Provider.ReasoningContentEcho и прокидывается ResolveModelRuntimeSettings.
func TestReasoningContentEchoOption(t *testing.T) {
	dir := writeModelsJSON(t, `{
		"providers": {
			"acme": {"baseUrl": "https://acme.example/v1", "apiKey": "k", "needsKey": false,
				"reasoningContentEcho": true, "models": [{"id": "m1"}]},
			"noecho": {"baseUrl": "https://noecho.example/v1", "apiKey": "k", "needsKey": false,
				"reasoningContentEcho": false, "models": [{"id": "m2"}]},
			"unset": {"baseUrl": "https://unset.example/v1", "apiKey": "k", "needsKey": false,
				"models": [{"id": "m3"}]},
			"deepseek": {"reasoningContentEcho": true}
		}
	}`)
	list, err := providers.Load(dir)
	if err != nil {
		t.Fatalf("Load error: %v", err)
	}
	find := func(id string) providers.Provider {
		for _, p := range list {
			if p.ID == id {
				return p
			}
		}
		return providers.Provider{}
	}
	a := find("acme")
	if a.ReasoningContentEcho == nil || !*a.ReasoningContentEcho {
		t.Errorf("acme ReasoningContentEcho = %v, want true", a.ReasoningContentEcho)
	}
	n := find("noecho")
	if n.ReasoningContentEcho == nil || *n.ReasoningContentEcho {
		t.Errorf("noecho ReasoningContentEcho = %v, want false", n.ReasoningContentEcho)
	}
	u := find("unset")
	if u.ReasoningContentEcho != nil {
		t.Errorf("unset ReasoningContentEcho set, want nil")
	}
	d := find("deepseek")
	if d.ReasoningContentEcho == nil || !*d.ReasoningContentEcho {
		t.Errorf("deepseek override ReasoningContentEcho = %v, want true (partial override merges field)", d.ReasoningContentEcho)
	}
	// Базовые пресеты не содержат опцию (Load возвращает её копии).
	for _, p := range providers.Presets() {
		if p.ReasoningContentEcho != nil {
			t.Errorf("preset %q unexpectedly has ReasoningContentEcho set", p.ID)
		}
	}

	// ResolveModelRuntimeSettings прокидывает явное значение и не выдумывает его.
	r := providers.ResolveModelRuntimeSettings(list, "openai", "https://acme.example/v1", "m1")
	if r.ReasoningContentEcho == nil || !*r.ReasoningContentEcho {
		t.Errorf("resolve acme: ReasoningContentEcho = %v, want true", r.ReasoningContentEcho)
	}
	r = providers.ResolveModelRuntimeSettings(list, "openai", "https://noecho.example/v1", "m2")
	if r.ReasoningContentEcho == nil || *r.ReasoningContentEcho {
		t.Errorf("resolve noecho: ReasoningContentEcho = %v, want false", r.ReasoningContentEcho)
	}
	r = providers.ResolveModelRuntimeSettings(list, "openai", "https://unset.example/v1", "m3")
	if r.ReasoningContentEcho != nil {
		t.Errorf("resolve unset: ReasoningContentEcho set, want nil")
	}
}

// TestReasoningContentEchoOverrideIsolate: мутация указателя в клоне/резолве не влияет
// на список провайдеров (cloneBoolPtr в cloneProvider и ResolveModelRuntimeSettings).
func TestReasoningContentEchoOverrideIsolate(t *testing.T) {
	dir := writeModelsJSON(t, `{"providers": {"deepseek": {"reasoningContentEcho": true}}}`)
	list, err := providers.Load(dir)
	if err != nil {
		t.Fatalf("Load error: %v", err)
	}
	r := providers.ResolveModelRuntimeSettings(list, "openai", "https://api.deepseek.com", "deepseek-chat")
	if r.ReasoningContentEcho == nil || !*r.ReasoningContentEcho {
		t.Fatalf("resolve deepseek: ReasoningContentEcho = %v, want true", r.ReasoningContentEcho)
	}
	*r.ReasoningContentEcho = false
	var ds providers.Provider
	for _, p := range list {
		if p.ID == "deepseek" {
			ds = p
			break
		}
	}
	if ds.ReasoningContentEcho == nil || !*ds.ReasoningContentEcho {
		t.Error("mutation through ResolveModelRuntimeSettings affected the provider list")
	}
}
