package tui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ares/internal/providers"
)

const tuiRefreshModelsBody = `{"data":[
	{"id":"old","type":"chat","limit":{"context":2048,"output":512}},
	{"id":"new","name":"New Model","type":"chat","limit":{"context":4096,"output":1024}},
	{"id":"skip-emb","type":"embedding","limit":{"context":16}}
]}`

func newTUIRefreshModelsServer(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func setupRefreshMenuApp(t *testing.T, srvURL string) (*fsApp, string) {
	t.Helper()
	a, _ := newMenuApp(t)
	writeTUImodelsJSON(t, a.rt.SettingsDir, `{"providers": {
		"refprov": {"name": "Ref Prov", "api": "openai", "baseUrl": `+jsonQuoteTUI(srvURL+"/v1")+`, "defaultModel": "old",
			"models": [{"id": "old", "desc": "Old desc", "context": 100, "maxTokens": 50, "cost": {"input": 1, "output": 2}}, {"id": "gone", "context": 300}]},
		"otherprov": {"name": "Other", "api": "openai", "baseUrl": "https://other.example/v1", "defaultModel": "o1", "models": [{"id": "o1", "context": 42}]}
	}}`)
	if _, err := a.rt.SaveProviderKey("refprov", "", "sk-tui-refresh-secret-4444"); err != nil {
		t.Fatal(err)
	}
	return a, filepath.Join(a.rt.SettingsDir, "models.json")
}

func waitRefreshDialog(t *testing.T, a *fsApp) Dialog {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		a.pollProviderModelsRefresh()
		if a.dlg != nil && a.providerModelsRefreshCh == nil {
			return a.dlg
		}
		if time.Now().After(deadline) {
			t.Fatalf("models refresh did not finish; dlg=%T ch=%v", a.dlg, a.providerModelsRefreshCh != nil)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestProviderModelsRefreshMenuItemSuccessAndApply(t *testing.T) {
	srv := newTUIRefreshModelsServer(t, http.StatusOK, tuiRefreshModelsBody)
	a, modelsPath := setupRefreshMenuApp(t, srv.URL)
	before, err := os.ReadFile(modelsPath)
	if err != nil {
		t.Fatal(err)
	}
	backCalls := 0
	a.openProviderModelsVisibility("refprov", func() { backCalls++ })
	d := openSelectDialog(t, a)
	if len(d.items) == 0 || d.items[0].Value != "refresh" || d.items[0].Label != "Refresh provider models" {
		t.Fatalf("first item = %+v, want refresh", d.items[0])
	}
	pickValue(t, a, "refresh")
	// Экран видимости переоткрыт, статус — идёт обновление (UI не заблокирован).
	reopened := openSelectDialog(t, a)
	if _, ok := findSelectItem(reopened.items, "refresh"); !ok {
		t.Fatalf("after refresh start missing refresh item: %v", itemLabels(reopened.items))
	}
	if !strings.Contains(a.status, "Refreshing models of Ref Prov") {
		t.Errorf("status while refreshing = %q", a.status)
	}

	// Приходит подтверждение со сводкой (без записи до согласия).
	dlg := waitRefreshDialog(t, a)
	cd, ok := dlg.(*confirmDialog)
	if !ok {
		t.Fatalf("expected confirm dialog, got %T", dlg)
	}
	if !strings.Contains(cd.Title(), "Ref Prov") {
		t.Errorf("confirm title = %q", cd.Title())
	}
	for _, want := range []string{"Found 2 models", "new 1", "updated 1", "missing 1", "kept"} {
		if !strings.Contains(cd.question, want) {
			t.Errorf("confirm question missing %q: %q", want, cd.question)
		}
	}
	if strings.Contains(cd.question, "skip-emb") {
		t.Errorf("question leaks filtered model: %q", cd.question)
	}
	// Отказ: models.json не изменён, экран видимости переоткрыт.
	a.handleKey(kRune('n'))
	if after, _ := os.ReadFile(modelsPath); string(after) != string(before) {
		t.Errorf("decline changed models.json:\n%s", after)
	}
	dd := openSelectDialog(t, a)
	if _, ok := findSelectItem(dd.items, "refresh"); !ok {
		t.Fatalf("after decline visibility screen not reopened: %v", itemLabels(dd.items))
	}
	if backCalls != 0 {
		t.Errorf("backToProvider called %d times on decline", backCalls)
	}

	// Повторяем и подтверждаем: models.json обновлён, новые модели видны в переоткрытом экране.
	pickValue(t, a, "refresh")
	waitRefreshDialog(t, a)
	a.handleKey(kRune('y'))
	if _, ok := a.dlg.(*selectDialog); !ok {
		t.Fatalf("after apply expected visibility screen, got %T", a.dlg)
	}
	raw, err := os.ReadFile(modelsPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "skip-emb") {
		t.Errorf("models.json contains filtered embedding model: %s", raw)
	}
	var file struct {
		Providers map[string]struct {
			Models []struct {
				ID        string `json:"id"`
				Desc      string `json:"desc"`
				Context   int    `json:"context"`
				MaxTokens int    `json:"maxTokens"`
			} `json:"models"`
		} `json:"providers"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatalf("models.json invalid: %v\n%s", err, raw)
	}
	if _, ok := file.Providers["otherprov"]; !ok {
		t.Errorf("otherprov lost: %s", raw)
	}
	byID := map[string]int{}
	for i, m := range file.Providers["refprov"].Models {
		byID[m.ID] = i
	}
	if _, ok := byID["new"]; !ok {
		t.Fatalf("new model missing in models.json: %s", raw)
	}
	if _, ok := byID["gone"]; !ok {
		t.Fatalf("missing model removed from models.json: %s", raw)
	}
	nm := file.Providers["refprov"].Models[byID["new"]]
	if nm.Context != 4096 || nm.MaxTokens != 1024 || nm.Desc != "New Model" {
		t.Errorf("new model = %+v", nm)
	}
	old := file.Providers["refprov"].Models[byID["old"]]
	if old.Context != 2048 || old.MaxTokens != 512 || old.Desc != "Old desc" {
		t.Errorf("old model = %+v", old)
	}
	if !strings.Contains(string(raw), `"cost"`) {
		t.Errorf("existing model cost lost: %s", raw)
	}
	if !strings.Contains(a.status, "Provider models updated: 1 added, 1 updated") {
		t.Errorf("status after apply = %q", a.status)
	}
	// Новые модели видны в переоткрытом экране (m:<id>) и тумблер видимости работает.
	vis := openSelectDialog(t, a)
	if _, ok := findSelectItem(vis.items, "m:new"); !ok {
		t.Fatalf("new model not in visibility screen: %v", itemLabels(vis.items))
	}
	pickValue(t, a, "m:new")
	actions := openSelectDialog(t, a)
	if !strings.Contains(actions.Title(), "new") {
		t.Fatalf("model actions title = %q, want model id", actions.Title())
	}
	pickValue(t, a, "hide")
	if got := openSelectDialog(t, a); got == nil {
		t.Fatal("visibility screen not reopened after hide")
	}
	if hidden := a.rt.HiddenModelsSet(); !hidden["refprov/new"] {
		t.Errorf("hide action did not hide new model: %v", hidden)
	}

	// providers.Load видит обновлённый каталог.
	list, err := providers.Load(a.rt.SettingsDir)
	if err != nil {
		t.Fatalf("providers.Load: %v", err)
	}
	p, ok := findProvider(list, "refprov")
	if !ok {
		t.Fatal("refprov missing")
	}
	if _, ok := findModel(p, "new"); !ok {
		t.Errorf("new model not loaded: %+v", p.Models)
	}
}

func TestProviderModelsRefreshErrorDoesNotWrite(t *testing.T) {
	const key = "sk-tui-refresh-secret-4444"
	srv := newTUIRefreshModelsServer(t, http.StatusUnauthorized, `{"error":{"message":"bad key `+key+`"}}`)
	a, modelsPath := setupRefreshMenuApp(t, srv.URL)
	before, err := os.ReadFile(modelsPath)
	if err != nil {
		t.Fatal(err)
	}
	a.openProviderModelsVisibility("refprov", func() {})
	pickValue(t, a, "refresh")
	deadline := time.Now().Add(3 * time.Second)
	for {
		a.pollProviderModelsRefresh()
		if a.providerModelsRefreshCh == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("models refresh error did not finish")
		}
		time.Sleep(5 * time.Millisecond)
	}
	// Экран видимости переоткрыт.
	dd := openSelectDialog(t, a)
	if _, ok := findSelectItem(dd.items, "refresh"); !ok {
		t.Fatalf("visibility screen not reopened after error: %v", itemLabels(dd.items))
	}
	kind, text := lastBlockText(a)
	if kind != blockError || !strings.Contains(text, "Failed to refresh models of Ref Prov") || !strings.Contains(text, "401") {
		t.Errorf("error block = %v %q", kind, text)
	}
	if strings.Contains(text, key) || strings.Contains(text, "bad key") {
		t.Errorf("error leaks key/body: %q", text)
	}
	if after, _ := os.ReadFile(modelsPath); string(after) != string(before) {
		t.Errorf("error changed models.json:\n%s", after)
	}

	// Пустой список chat-моделей — тоже ошибка без записи.
	empty := newTUIRefreshModelsServer(t, http.StatusOK, `{"data":[{"id":"e","type":"embedding"}]}`)
	a2, modelsPath2 := setupRefreshMenuApp(t, empty.URL)
	before2, _ := os.ReadFile(modelsPath2)
	a2.openProviderModelsVisibility("refprov", func() {})
	pickValue(t, a2, "refresh")
	deadline = time.Now().Add(3 * time.Second)
	for {
		a2.pollProviderModelsRefresh()
		if a2.providerModelsRefreshCh == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("empty models refresh did not finish")
		}
		time.Sleep(5 * time.Millisecond)
	}
	openSelectDialog(t, a2)
	if kind, text := lastBlockText(a2); kind != blockError || !strings.Contains(text, "no chat models") {
		t.Errorf("empty list error = %v %q", kind, text)
	}
	if after, _ := os.ReadFile(modelsPath2); string(after) != string(before2) {
		t.Errorf("empty list changed models.json:\n%s", after)
	}
}
