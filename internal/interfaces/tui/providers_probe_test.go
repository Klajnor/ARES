package tui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ares/internal/providers"
	"ares/internal/term"
)

type tuiProbeServer struct {
	mu       sync.Mutex
	requests []string
	server   *httptest.Server
}

func newTUIProbeServer(t *testing.T, delay time.Duration) *tuiProbeServer {
	t.Helper()
	s := &tuiProbeServer{}
	s.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			http.NotFound(w, r)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var body struct {
			Model string `json:"model"`
		}
		_ = json.Unmarshal(raw, &body)
		s.mu.Lock()
		s.requests = append(s.requests, r.Header.Get("Authorization")+"|"+body.Model)
		s.mu.Unlock()
		if delay > 0 {
			select {
			case <-time.After(delay):
			case <-r.Context().Done():
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}]}`)
	}))
	t.Cleanup(s.server.Close)
	return s
}

func (s *tuiProbeServer) snapshot() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.requests...)
}

func TestProviderProbeMenuItemAndSuccess(t *testing.T) {
	a, _ := newMenuApp(t)
	const secret = "sk-tui-probe-secret-9999"
	const otherSecret = "sk-other-provider-0000"
	srv := newTUIProbeServer(t, 0)
	writeTUImodelsJSON(t, a.rt.SettingsDir, `{"providers": {
		"probeprov": {"name": "Probe Prov", "api": "openai", "baseUrl": `+jsonQuoteTUI(srv.server.URL)+`, "defaultModel": "pm", "models": [{"id": "pm"}]}
	}}`)
	if _, err := a.rt.SaveProviderKey("probeprov", "", secret); err != nil {
		t.Fatal(err)
	}
	if _, err := a.rt.SaveProviderKey("otherprov", "", otherSecret); err != nil {
		t.Fatal(err)
	}
	a.openProviderActions("probeprov", func() {})
	d := openSelectDialog(t, a)
	if _, ok := findSelectItem(d.items, "probe"); !ok {
		t.Fatalf("provider actions missing probe item: %v", itemLabels(d.items))
	}
	pickValue(t, a, "probe")
	if got := openSelectDialog(t, a).Title(); !strings.Contains(got, "Probe Prov") {
		t.Fatalf("model picker title = %q", got)
	}
	pickValue(t, a, "pm")
	waiting := openSelectDialog(t, a)
	if !strings.Contains(waiting.Title(), "Probe Prov") {
		t.Fatalf("waiting title = %q", waiting.Title())
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		a.pollProviderProbe()
		if info, ok := a.dlg.(*infoDialog); ok {
			text := info.title + "\n" + info.content
			if !strings.Contains(info.content, "Connection OK") {
				t.Errorf("probe result missing OK: %q", text)
			}
			if !strings.Contains(info.content, "ms") || !strings.Contains(info.content, "Latency") {
				t.Errorf("probe result missing latency: %q", text)
			}
			if !strings.Contains(info.content, "…9999") {
				t.Errorf("probe result missing key hint: %q", text)
			}
			if strings.Contains(text, secret) || strings.Contains(text, otherSecret) {
				t.Errorf("probe result leaks secret: %q", text)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("probe did not finish, dlg=%T", a.dlg)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if a.providerProbeCh != nil || a.providerProbeCancel != nil {
		t.Errorf("probe fields not cleared: ch=%v cancel=%v", a.providerProbeCh != nil, a.providerProbeCancel != nil)
	}
	if !strings.Contains(a.status, "Probe Prov") {
		t.Errorf("status = %q", a.status)
	}
	reqs := srv.snapshot()
	if len(reqs) != 1 || reqs[0] != "Bearer "+secret+"|pm" {
		t.Errorf("probe requests = %v, want own key/model", reqs)
	}
}

func TestProviderProbeCancelInvalidatesLateResult(t *testing.T) {
	a, _ := newMenuApp(t)
	started := make(chan struct{}, 1)
	done := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.Copy(io.Discard, r.Body)
		started <- struct{}{}
		<-r.Context().Done()
		done <- struct{}{}
	}))
	defer srv.Close()
	writeTUImodelsJSON(t, a.rt.SettingsDir, `{"providers": {
		"slowprov": {"name": "Slow Prov", "api": "openai", "baseUrl": `+jsonQuoteTUI(srv.URL)+`, "defaultModel": "slow-model", "models": [{"id": "slow-model"}]}
	}}`)
	if _, err := a.rt.SaveProviderKey("slowprov", "", "sk-slow-secret-1111"); err != nil {
		t.Fatal(err)
	}
	a.openProviderActions("slowprov", func() {})
	pickValue(t, a, "probe")
	pickValue(t, a, "slow-model")
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("probe goroutine did not start request")
	}
	// Главный цикл не блокируется: pollProviderProbe немедленно возвращает управление.
	begin := time.Now()
	a.pollProviderProbe()
	if elapsed := time.Since(begin); elapsed > 200*time.Millisecond {
		t.Errorf("pollProviderProbe blocked for %v", elapsed)
	}
	if _, ok := a.dlg.(*selectDialog); !ok {
		t.Fatalf("waiting dialog closed early: %T", a.dlg)
	}
	// Esc в диалоге ожидания отменяет пробу и возвращает в действия провайдера.
	a.handleKey(kKind(term.KeyEsc))
	if a.providerProbeCancel != nil || a.providerProbeCh != nil {
		t.Fatalf("cancel did not clear probe fields")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("HTTP request was not canceled by Esc")
	}
	d, ok := a.dlg.(*selectDialog)
	if !ok || d.Title() != "Provider: Slow Prov" {
		t.Fatalf("after Esc dlg = %T (%v), want provider actions", a.dlg, a.dlg != nil)
	}
	// Поздний результат (если бы пришёл) игнорируется: seq/канал инвалидированы.
	late := providerProbeOutcome{seq: a.providerProbeSeq - 1, provider: findProviderByIDForTest(a, "slowprov"), model: "slow-model"}
	ch := make(chan providerProbeOutcome, 1)
	ch <- late
	a.providerProbeCh = ch // имитируем гонку: старый канал с устаревшим seq
	a.pollProviderProbe()
	if _, isInfo := a.dlg.(*infoDialog); isInfo {
		t.Fatal("stale probe outcome opened result dialog")
	}
	a.providerProbeCh = nil
}

func TestProvidersListHasImportOpenCodeAndImportFlow(t *testing.T) {
	a, _ := newMenuApp(t)
	const secret = "sk-tui-import-secret-5555"
	ocPath := filepath.Join(t.TempDir(), "opencode.json")
	content := `{"provider": {
		"imp-tui": {
			"name": "Import TUI Provider",
			"options": {"baseURL": "https://imp.example/v1", "apiKey": "` + secret + `"},
			"models": {"im1": {"limit": {"context": 4096}}}
		}
	}}`
	if err := os.WriteFile(ocPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	modelsPath := filepath.Join(a.rt.SettingsDir, "models.json")
	a.openProvidersList(func() {})
	pickValue(t, a, "connect")
	d := openSelectDialog(t, a)
	if _, ok := findSelectItem(d.items, "import_opencode"); !ok {
		t.Fatalf("Connect picker missing import item: %v", itemLabels(d.items))
	}
	// Открываем ввод пути, отменяем (Esc) — ничего не создано; возврат в Connect-пикер.
	pickValue(t, a, "import_opencode")
	in := openInputDialog(t, a)
	if strings.TrimSpace(in.Value()) == "" {
		t.Error("import path initial value is empty")
	}
	a.handleKey(kKind(term.KeyEsc))
	if dd, ok := a.dlg.(*selectDialog); !ok || dd.Title() != "Connect" {
		t.Fatalf("after Esc expected Connect picker, got %T", a.dlg)
	}
	if _, err := os.Stat(modelsPath); !os.IsNotExist(err) {
		t.Errorf("Esc created models.json: %v", err)
	}
	if keys, _ := a.rt.ProviderKeySummaries("imp-tui"); len(keys) != 0 {
		t.Errorf("Esc wrote keys: %+v", keys)
	}

	// Повторяем: вводим путь → превью без секрета → отмена в превью.
	pickValue(t, a, "import_opencode")
	in = openInputDialog(t, a)
	in.HandleKey(kKind(term.KeyCtrlU))
	typeKeys(in, ocPath)
	a.handleKey(kKind(term.KeyEnter))
	preview := openSelectDialog(t, a)
	if preview.Title() != "OpenCode import preview" {
		t.Fatalf("preview title = %q", preview.Title())
	}
	foundApply := false
	for _, it := range preview.items {
		if it.Value == "apply" {
			foundApply = true
		}
		for _, s := range []string{it.Label, it.Desc} {
			if strings.Contains(s, secret) {
				t.Errorf("preview leaks secret: %+v", it)
			}
		}
	}
	if strings.Contains(preview.Title(), secret) {
		t.Errorf("preview title leaks secret: %q", preview.Title())
	}
	if !foundApply {
		t.Fatalf("preview missing apply item: %v", itemLabels(preview.items))
	}
	pickValue(t, a, "cancel")
	if dd, ok := a.dlg.(*selectDialog); !ok || dd.Title() != "Connect" {
		t.Fatalf("after preview cancel expected Connect picker, got %T", a.dlg)
	}
	if _, err := os.Stat(modelsPath); !os.IsNotExist(err) {
		t.Errorf("preview cancel created models.json: %v", err)
	}
	if keys, _ := a.rt.ProviderKeySummaries("imp-tui"); len(keys) != 0 {
		t.Errorf("preview cancel wrote keys: %+v", keys)
	}

	// Повторяем и подтверждаем импорт.
	pickValue(t, a, "import_opencode")
	in = openInputDialog(t, a)
	in.HandleKey(kKind(term.KeyCtrlU))
	typeKeys(in, ocPath)
	a.handleKey(kKind(term.KeyEnter))
	openSelectDialog(t, a)
	pickValue(t, a, "apply")
	// После Apply возвращаемся в обновлённый Connect-пикер; импортированный виден подключённым.
	listDlg := openSelectDialog(t, a)
	if listDlg.Title() != "Connect" {
		t.Fatalf("after apply dialog = %q, want Connect", listDlg.Title())
	}
	item, ok := findSelectItem(listDlg.items, "cp:imp-tui")
	if !ok {
		t.Fatalf("imported provider missing from Connect picker: %v", itemLabels(listDlg.items))
	}
	if !strings.HasPrefix(item.Desc, "✓") {
		t.Errorf("imported provider desc = %q, want connected marker", item.Desc)
	}
	if strings.Contains(item.Desc, secret) {
		t.Errorf("providers list leaks imported secret: %q", item.Desc)
	}
	raw, err := os.ReadFile(modelsPath)
	if err != nil {
		t.Fatalf("models.json not created: %v", err)
	}
	if strings.Contains(string(raw), secret) {
		t.Errorf("models.json contains literal secret:\n%s", raw)
	}
	if keys, _ := a.rt.ProviderKeySummaries("imp-tui"); len(keys) != 1 || strings.Contains(keys[0].Hint, secret) {
		t.Errorf("imported keys = %+v", keys)
	}
	if !strings.Contains(a.status, "OpenCode import") {
		t.Errorf("status = %q", a.status)
	}
}

func jsonQuoteTUI(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func findProviderByIDForTest(a *fsApp, id string) providers.Provider {
	for _, item := range a.providerList() {
		if item.ID == id {
			return item
		}
	}
	return providers.Provider{}
}
