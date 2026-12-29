package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"ares/internal/llm"
	"ares/internal/providers"
)

type refreshModelsServer struct {
	mu    sync.Mutex
	auths []string
	srv   *httptest.Server
}

func newRefreshModelsServer(t *testing.T, status int, body string) *refreshModelsServer {
	t.Helper()
	s := &refreshModelsServer{}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		s.mu.Lock()
		s.auths = append(s.auths, r.Header.Get("Authorization"))
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *refreshModelsServer) snapshot() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.auths...)
}

const refreshModelsBody = `{"data":[
	{"id":"m-new","name":"Model New","type":"chat","limit":{"context":131072,"output":8192}},
	{"id":"m-old","name":"Old Name","type":"chat","limit":{"context":200000,"output":16384}},
	{"id":"m-emb","type":"embedding","limit":{"context":8192}},
	{"id":"m-dec","type":"decision"},
	{"id":"","type":"chat"},
	{"id":"m-new","type":"chat","limit":{"context":1}},
	{"id":"m-same","type":"chat","limit":{"context":1000,"output":500}}
]}`

func newRefreshFixtureRuntime(t *testing.T, srvURL string) (*Runtime, string) {
	t.Helper()
	clearProviderKeyEnv(t)
	settingsDir := t.TempDir()
	modelsJSON := `{"providers": {
		"refreshprov": {"name": "Refresh Prov", "api": "openai", "baseUrl": ` + jsonQuoteStr(srvURL+"/v1") + `, "defaultModel": "m-old",
			"models": [
				{"id": "m-old", "desc": "Old desc", "context": 1000, "maxTokens": 200, "cost": {"input": 1, "output": 2, "cacheRead": 0.5}, "thinkingLevelMap": {"high": "high"}, "noReasoningEffort": true, "hidden": false},
				{"id": "m-same", "context": 1000, "maxTokens": 500},
				{"id": "m-gone", "context": 500}
			]},
		"otherprov": {"name": "Other", "api": "openai", "baseUrl": "https://other.example/v1", "defaultModel": "o1", "models": [{"id": "o1", "context": 42}]}
	}}`
	env := appTestFixture(t, settingsDir, modelsJSON, "")
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rt, err := New(Options{RootDir: root, Workspace: root, SettingsDir: settingsDir, Env: env})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(rt.Close)
	return rt, settingsDir
}

func TestFetchAndRefreshProviderModels(t *testing.T) {
	const key = "sk-refresh-secret-7777"
	srv := newRefreshModelsServer(t, http.StatusOK, refreshModelsBody)
	rt, _ := newRefreshFixtureRuntime(t, srv.srv.URL)
	if _, err := rt.SaveProviderKey("refreshprov", "", key); err != nil {
		t.Fatalf("SaveProviderKey: %v", err)
	}

	fetched, err := rt.FetchProviderModels(context.Background(), "refreshprov", "")
	if err != nil {
		t.Fatalf("FetchProviderModels: %v", err)
	}
	var ids []string
	for _, m := range fetched {
		ids = append(ids, m.ID)
	}
	if strings.Join(ids, ",") != "m-new,m-old,m-same" {
		t.Fatalf("fetched ids = %v, want [m-new m-old m-same]", ids)
	}
	if fetched[0].ContextWindow != 131072 || fetched[0].MaxOutput != 8192 || fetched[0].Name != "Model New" {
		t.Errorf("m-new = %+v", fetched[0])
	}
	for _, a := range srv.snapshot() {
		if a != "Bearer "+key {
			t.Errorf("Authorization = %q, want Bearer own key", a)
		}
	}
	if len(srv.snapshot()) == 0 {
		t.Fatal("no /models request received")
	}

	// Регистр ID провайдера не важен.
	refresh, err := rt.RefreshProviderModels(context.Background(), "RefreshProv", "")
	if err != nil {
		t.Fatalf("RefreshProviderModels: %v", err)
	}
	if refresh.ProviderID != "refreshprov" {
		t.Errorf("provider id = %q", refresh.ProviderID)
	}
	if strings.Join(refresh.Added, ",") != "m-new" {
		t.Errorf("Added = %v, want [m-new]", refresh.Added)
	}
	if strings.Join(refresh.Updated, ",") != "m-old" {
		t.Errorf("Updated = %v, want [m-old]", refresh.Updated)
	}
	if strings.Join(refresh.Missing, ",") != "m-gone" {
		t.Errorf("Missing = %v, want [m-gone]", refresh.Missing)
	}
	if len(refresh.Fetched) != 3 {
		t.Errorf("Fetched = %d", len(refresh.Fetched))
	}

	// Неизвестный провайдер и пустой baseURL у custom.
	if _, err := rt.RefreshProviderModels(context.Background(), "nope", ""); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("unknown provider err = %v", err)
	}
	if _, err := rt.FetchProviderModels(context.Background(), "custom", ""); err == nil {
		t.Error("custom without baseURL: expected error")
	}
}

func TestFetchProviderModelsFiltersAndErrors(t *testing.T) {
	t.Setenv("ARES_LANG", "en") // язык ошибок берётся из окружения процесса (после reload настроек)
	const key = "sk-refresh-embed-key-8888"
	querySecret := "sk-query-echo-secret-4321"

	// Только embedding/decision → после фильтра пусто → ошибка.
	onlyEmbed := newRefreshModelsServer(t, http.StatusOK, `{"data":[{"id":"e1","type":"embedding"},{"id":"d1","type":"decision"}]}`)
	rt, _ := newRefreshFixtureRuntime(t, onlyEmbed.srv.URL)
	if _, err := rt.SaveProviderKey("refreshprov", "", key); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.FetchProviderModels(context.Background(), "refreshprov", ""); err == nil || !strings.Contains(err.Error(), "no chat models") {
		t.Errorf("only non-chat models err = %v, want empty models error", err)
	}

	// 401: ошибка без ключа и без тела/URL-секрета.
	bad := newRefreshModelsServer(t, http.StatusUnauthorized, `{"error":{"message":"invalid key `+key+` at https://api.example/v1?key=`+key+`&api_key=`+querySecret+`"}}`)
	rt2, _ := newRefreshFixtureRuntime(t, bad.srv.URL)
	if _, err := rt2.SaveProviderKey("refreshprov", "", key); err != nil {
		t.Fatal(err)
	}
	_, err := rt2.FetchProviderModels(context.Background(), "refreshprov", "")
	if err == nil {
		t.Fatal("401: expected error")
	}
	if !strings.Contains(err.Error(), "401") {
		t.Errorf("401 error text = %q, want HTTP 401", err.Error())
	}
	for _, secret := range []string{key, querySecret, "invalid key"} {
		if strings.Contains(err.Error(), secret) {
			t.Errorf("error leaks %q: %q", secret, err.Error())
		}
	}
}

func TestApplyProviderModelsRefreshMergePreservesFields(t *testing.T) {
	const key = "sk-refresh-apply-key-5555"
	srv := newRefreshModelsServer(t, http.StatusOK, refreshModelsBody)
	rt, settingsDir := newRefreshFixtureRuntime(t, srv.srv.URL)
	if _, err := rt.SaveProviderKey("refreshprov", "", key); err != nil {
		t.Fatal(err)
	}
	refresh, err := rt.RefreshProviderModels(context.Background(), "refreshprov", "")
	if err != nil {
		t.Fatalf("RefreshProviderModels: %v", err)
	}
	added, updated, err := rt.ApplyProviderModelsRefresh("refreshprov", refresh.Fetched)
	if err != nil {
		t.Fatalf("ApplyProviderModelsRefresh: %v", err)
	}
	if added != 1 || updated != 1 {
		t.Fatalf("added/updated = %d/%d, want 1/1", added, updated)
	}

	raw, err := os.ReadFile(filepath.Join(settingsDir, "models.json"))
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Providers map[string]struct {
			BaseURL string `json:"baseUrl"`
			Models  []struct {
				ID                string             `json:"id"`
				Desc              string             `json:"desc"`
				Context           int                `json:"context"`
				MaxTokens         int                `json:"maxTokens"`
				NoReasoningEffort bool               `json:"noReasoningEffort"`
				ThinkingLevelMap  map[string]string  `json:"thinkingLevelMap"`
				Cost              map[string]float64 `json:"cost"`
			} `json:"models"`
		} `json:"providers"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatalf("models.json invalid: %v\n%s", err, raw)
	}
	other, ok := file.Providers["otherprov"]
	if !ok || other.BaseURL != "https://other.example/v1" || len(other.Models) != 1 || other.Models[0].ID != "o1" || other.Models[0].Context != 42 {
		t.Errorf("otherprov lost/changed: %+v", other)
	}
	rp, ok := file.Providers["refreshprov"]
	if !ok {
		t.Fatal("refreshprov missing")
	}
	byID := map[string]int{}
	for i, m := range rp.Models {
		byID[m.ID] = i
	}
	old := rp.Models[byID["m-old"]]
	if old.Desc != "Old desc" || old.Context != 200000 || old.MaxTokens != 16384 ||
		!old.NoReasoningEffort || old.ThinkingLevelMap["high"] != "high" ||
		old.Cost["input"] != 1 || old.Cost["output"] != 2 || old.Cost["cacheRead"] != 0.5 {
		t.Errorf("m-old merged fields = %+v", old)
	}
	same := rp.Models[byID["m-same"]]
	if same.Context != 1000 || same.MaxTokens != 500 {
		t.Errorf("m-same changed: %+v", same)
	}
	gone := rp.Models[byID["m-gone"]]
	if gone.Context != 500 {
		t.Errorf("m-gone lost/changed: %+v", gone)
	}
	newModel := rp.Models[byID["m-new"]]
	if newModel.Desc != "Model New" || newModel.Context != 131072 || newModel.MaxTokens != 8192 {
		t.Errorf("m-new = %+v", newModel)
	}

	// providers.Load и Runtime видят новые модели/значения.
	list, err := providers.Load(settingsDir)
	if err != nil {
		t.Fatalf("providers.Load: %v", err)
	}
	p, ok := findProviderForTest(list, "refreshprov")
	if !ok {
		t.Fatal("refreshprov not loaded")
	}
	var loadedNew bool
	for _, m := range p.Models {
		if m.ID == "m-new" && m.Context == 131072 && m.MaxTokens == 8192 {
			loadedNew = true
		}
		if m.ID == "m-old" && (m.Context != 200000 || m.MaxTokens != 16384 || m.Cost.Input != 1 || m.ThinkingLevelMap["high"] != "high") {
			t.Errorf("loaded m-old = %+v", m)
		}
	}
	if !loadedNew {
		t.Errorf("m-new not visible after apply: %+v", p.Models)
	}
	if w, ok := rt.PresetContextWindow("openai", srv.srv.URL+"/v1", "m-new"); !ok || w != 131072 {
		t.Errorf("PresetContextWindow(m-new) = %d, %v", w, ok)
	}

	// Повторный Apply идемпотентен: added=0, updated=0, файл не меняется.
	before, _ := os.ReadFile(filepath.Join(settingsDir, "models.json"))
	added, updated, err = rt.ApplyProviderModelsRefresh("refreshprov", refresh.Fetched)
	if err != nil || added != 0 || updated != 0 {
		t.Fatalf("second Apply = %d/%d, %v; want 0/0", added, updated, err)
	}
	after, _ := os.ReadFile(filepath.Join(settingsDir, "models.json"))
	if string(before) != string(after) {
		t.Errorf("second Apply changed models.json:\nbefore: %s\nafter: %s", before, after)
	}

	// Встроенный пресет без патча: патч только с models, поля пресета сохраняются.
	added, updated, err = rt.ApplyProviderModelsRefresh("deepseek", []llm.RemoteModel{
		{ID: "deepseek-flash", Type: "chat", ContextWindow: 1048576, MaxOutput: 393216},
		{ID: "deepseek-chat", Type: "chat", ContextWindow: 65536, MaxOutput: 8192, Name: "DeepSeek Chat"},
	})
	if err != nil || added != 1 || updated != 0 {
		t.Fatalf("apply deepseek = %d/%d, %v; want 1/0", added, updated, err)
	}
	list, err = providers.Load(settingsDir)
	if err != nil {
		t.Fatalf("providers.Load(deepseek): %v", err)
	}
	ds, ok := findProviderForTest(list, "deepseek")
	if !ok {
		t.Fatal("deepseek not loaded")
	}
	var flashOK, proOK, chatOK bool
	for _, m := range ds.Models {
		if m.ID == "deepseek-flash" && m.Context == 1048576 && m.MaxTokens == 393216 {
			flashOK = true
		}
		if m.ID == "deepseek-v4-pro" && m.Context == 1048576 && m.MaxTokens == 393216 && m.Cost.Input == 0.66 {
			proOK = true
		}
		if m.ID == "deepseek-chat" && m.Context == 65536 && m.MaxTokens == 8192 && m.Desc == "DeepSeek Chat" {
			chatOK = true
		}
	}
	if !flashOK || !proOK || !chatOK || len(ds.Models) != 3 {
		t.Errorf("deepseek models after apply: %+v", ds.Models)
	}

	if _, _, err := rt.ApplyProviderModelsRefresh("nope", nil); err == nil {
		t.Error("unknown provider apply: expected error")
	}
}

func findProviderForTest(list []providers.Provider, id string) (providers.Provider, bool) {
	for _, p := range list {
		if strings.EqualFold(p.ID, id) {
			return p, true
		}
	}
	return providers.Provider{}, false
}
