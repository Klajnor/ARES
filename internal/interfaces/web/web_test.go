package web

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ares/internal/agent"
	"ares/internal/app"
	"ares/internal/config"
	"ares/internal/knowledge"
	"ares/internal/llm"
	"ares/internal/providers"
	"ares/internal/settings"
	"ares/internal/storage"
)

type fakeCall struct {
	name string
	args map[string]any
}

type fakeStep struct {
	text  string
	calls []fakeCall
}

type scriptedLLM struct {
	role   agent.RoleName
	steps  []fakeStep
	idx    *int
	mu     *sync.Mutex
	called *int
}

func (f *scriptedLLM) Chat(_ context.Context, _ []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	f.mu.Lock()
	step := f.steps[len(f.steps)-1]
	if *f.idx < len(f.steps) {
		step = f.steps[*f.idx]
	}
	*f.idx++
	n := *f.idx
	f.mu.Unlock()
	if f.called != nil {
		f.mu.Lock()
		*f.called++
		f.mu.Unlock()
	}
	msg := llm.Message{Role: "assistant", Content: step.text}
	for i, call := range step.calls {
		args, _ := json.Marshal(call.args)
		msg.ToolCalls = append(msg.ToolCalls, llm.ToolCall{
			ID:       fmt.Sprintf("%s_%d_%d", f.role, n, i),
			Type:     "function",
			Function: llm.FunctionCall{Name: call.name, Arguments: string(args)},
		})
	}
	return &llm.ChatResponse{
		Message:      msg,
		FinishReason: "stop",
		Usage:        &llm.Usage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15},
	}, nil
}

type testEnv struct {
	rt      *app.Runtime
	root    string
	dataDir string
	ws      string
	store   *storage.Store
	calls   *int
}

func newTestEnv(t *testing.T, lang string, scripts map[agent.RoleName][]fakeStep) *testEnv {
	t.Helper()
	calls := 0
	var mu sync.Mutex
	idx := map[agent.RoleName]*int{}
	factory := func(role agent.RoleName, model string) agent.LlmLike {
		if idx[role] == nil {
			i := 0
			idx[role] = &i
		}
		return &scriptedLLM{role: role, steps: scripts[role], idx: idx[role], mu: &mu, called: &calls}
	}
	env := newTestEnvWithFactory(t, lang, factory)
	env.calls = &calls
	return env
}

func newTestEnvWithFactory(t *testing.T, lang string, factory func(agent.RoleName, string) agent.LlmLike) *testEnv {
	t.Helper()
	return newTestEnvWithFactoryVars(t, lang, factory, nil)
}

// newTestEnvWithVars — как newTestEnv, но с переопределением env (пустое значение удаляет ключ).
func newTestEnvWithVars(t *testing.T, lang string, scripts map[agent.RoleName][]fakeStep, vars map[string]string) *testEnv {
	t.Helper()
	calls := 0
	var mu sync.Mutex
	idx := map[agent.RoleName]*int{}
	factory := func(role agent.RoleName, model string) agent.LlmLike {
		if idx[role] == nil {
			i := 0
			idx[role] = &i
		}
		return &scriptedLLM{role: role, steps: scripts[role], idx: idx[role], mu: &mu, called: &calls}
	}
	env := newTestEnvWithFactoryVars(t, lang, factory, vars)
	env.calls = &calls
	return env
}

func newTestEnvWithFactoryVars(t *testing.T, lang string, factory func(agent.RoleName, string) agent.LlmLike, vars map[string]string) *testEnv {
	t.Helper()
	// Изоляция от машины: стандартные env-ключи провайдеров (KeyEnv/KeyEnvs) не должны влиять на тесты.
	for _, p := range providers.Presets() {
		for _, name := range p.KeyEnvList() {
			t.Setenv(name, "")
		}
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("AI_API_KEY=\nARES_LANG="+lang+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dataDir := filepath.Join(t.TempDir(), "data")
	ws := t.TempDir()
	env := map[string]string{
		"AI_API_KEY":    "",
		"ARES_DATA_DIR": dataDir,
		// ARES_HOME изолирует каталог настроек от реального ~/.ares: тест не зависит от машины.
		"ARES_HOME":      filepath.Join(t.TempDir(), "ares-home"),
		"ARES_LANG":      lang,
		"ARES_MODEL":     "test-model",
		"ARES_BASE_URL":  "http://127.0.0.1:1",
		"ARES_MAX_STEPS": "10",
	}
	for k, v := range vars {
		if v == "" {
			delete(env, k)
		} else {
			env[k] = v
		}
	}
	rt, err := app.New(app.Options{RootDir: root, Workspace: ws, Env: env, LLMFactory: factory})
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	return &testEnv{rt: rt, root: root, dataDir: dataDir, ws: ws, store: rt.Storage}
}

func defaultScripts() map[agent.RoleName][]fakeStep {
	return map[agent.RoleName][]fakeStep{
		agent.RoleOrchestratorSmart: {
			{calls: []fakeCall{{name: "delegate", args: map[string]any{"agent": "worker", "description": "work", "prompt": "do the work"}}}},
			{text: "final answer"},
			{text: "second answer"},
		},
		agent.RoleWorker: {{text: "worker done"}},
	}
}

// loopbackRequest создаёт запрос с loopback-Host (NewRequest по умолчанию ставит example.com).
func loopbackRequest(method, target string, body io.Reader) *http.Request {
	req := httptest.NewRequest(method, target, body)
	req.Host = "127.0.0.1"
	return req
}

func doJSON(t *testing.T, method, url string, body any) (*http.Response, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	var parsed map[string]any
	_ = json.Unmarshal(data, &parsed)
	return resp, parsed
}

func parseSSE(t *testing.T, body string) []map[string]any {
	t.Helper()
	events := []map[string]any{}
	for _, chunk := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n\n") {
		chunk = strings.TrimSpace(chunk)
		if chunk == "" {
			continue
		}
		for _, line := range strings.Split(chunk, "\n") {
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			var ev map[string]any
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev); err != nil {
				t.Fatalf("некорректный SSE JSON %q: %v", line, err)
			}
			events = append(events, ev)
		}
	}
	return events
}

func TestStaticHealthAndTraversal(t *testing.T) {
	env := newTestEnv(t, "en", defaultScripts())
	srv := httptest.NewServer(NewServer(env.rt).Handler())
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("GET / = %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if !strings.Contains(string(body), "/app.js") || !strings.Contains(string(body), `id="messages"`) {
		t.Errorf("index.html неожиданный: %s", body)
	}
	for _, marker := range []string{`id="session-search"`, `aria-label="Search sessions"`, `id="chat-actions"`, `id="chat-meta"`, `id="rename-session"`, `id="delete-session"`, `id="chat-header-text"`, `id="toggle-settings"`, `id="settings-panel"`, `id="settings-provider"`, `id="settings-model"`, `id="settings-thinking"`, `id="settings-current"`, `id="attach"`, `id="image-input"`, `id="attachments"`} {
		if !strings.Contains(string(body), marker) {
			t.Errorf("index.html должен содержать %s", marker)
		}
	}

	for path, wantType := range map[string]string{"/style.css": "text/css", "/app.js": "text/javascript"} {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), wantType) {
			t.Errorf("GET %s = %d %s", path, resp.StatusCode, resp.Header.Get("Content-Type"))
		}
		if path == "/app.js" && (!strings.Contains(string(data), "DICT") || !strings.Contains(string(data), "АРЭС")) {
			t.Error("app.js должен содержать встроенные локали en/ru")
		}
		if path == "/app.js" && !strings.Contains(string(data), `ev.type === "assistant_delta"`) {
			t.Error("app.js должен обрабатывать потоковые события assistant_delta")
		}
		if path == "/app.js" && !strings.Contains(string(data), `ev.type === "retry"`) {
			t.Error("app.js должен обрабатывать события retry")
		}
		if path == "/app.js" && (!strings.Contains(string(data), `ev.type === "fallback"`) || !strings.Contains(string(data), `state.t.fallback`)) {
			t.Error("app.js должен обрабатывать события fallback")
		}
		if path == "/app.js" && strings.Count(string(data), "endStreaming(role)") < 3 {
			t.Error("app.js должен сбрасывать streaming на tool_start/tool_result/error")
		}
		if path == "/app.js" {
			for _, marker := range []string{
				`method: "PATCH"`, `?q=`, "rename-session", "delete-session",
				"window.prompt", "window.confirm", "Переименовать", "Поиск по сессиям", "Удалить",
				"noSearchResults", "No sessions match the search.", "Нет сессий по запросу.",
				"aria-label", "rename-session\").disabled", "delete-session\").disabled",
				"/api/settings", "loadSettings", "saveSettings", "Настройки", "Провайдер", "Модель",
				"Размышления", "customModel", "thinkingUnset", "thinkingMinimal", "thinkingXHigh", "thinkingMax",
				"settings-provider", "settings-model",
				"settings-thinking", "settings-current", "preset_id", "payload.preset = provider.id",
				"settingsProviderTouched", `state.settings.preset_id === ""`,
				"image-input", "pendingImages", "media_type", "FileReader", "Прикрепить изображение",
			} {
				if !strings.Contains(string(data), marker) {
					t.Errorf("app.js должен содержать %q", marker)
				}
			}
		}
		if strings.Contains(string(data), ".innerHTML") {
			t.Error("app.js не должен использовать innerHTML (XSS)")
		}
	}

	_, health := doJSON(t, http.MethodGet, srv.URL+"/api/health", nil)
	if health["ok"] != true || health["lang"] != "en" {
		t.Errorf("health = %v", health)
	}

	// неизвестные пути → 404 JSON
	resp, notFound := doJSON(t, http.MethodGet, srv.URL+"/nope", nil)
	if resp.StatusCode != 404 || notFound["error"] == nil {
		t.Errorf("unknown path = %d %v", resp.StatusCode, notFound)
	}
	resp, _ = doJSON(t, http.MethodGet, srv.URL+"/api/nope", nil)
	if resp.StatusCode != 404 {
		t.Errorf("unknown api = %d", resp.StatusCode)
	}

	// path traversal не отдаёт файлы с диска
	for _, rawPath := range []string{"/../go.mod", "/%2e%2e/go.mod", "/..%2fgo.mod"} {
		req, err := http.NewRequest(http.MethodGet, srv.URL+"/", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.URL.Path = rawPath
		req.URL.RawPath = rawPath
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s: %v", rawPath, err)
		}
		data, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 404 {
			t.Errorf("%s: status = %d, want 404", rawPath, resp.StatusCode)
		}
		if strings.Contains(string(data), "module ares") {
			t.Errorf("%s: отдан go.mod: %s", rawPath, data)
		}
	}
}

func TestRenameSessionAPI(t *testing.T) {
	env := newTestEnv(t, "en", defaultScripts())
	srv := httptest.NewServer(NewServer(env.rt).Handler())
	defer srv.Close()
	t.Setenv("AI_API_KEY", "sk-very-secret-123")

	session, err := env.store.CreateSession("old title", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := env.store.AddMessage(session.ID, llm.Message{Role: "user", Content: "hello"}); err != nil {
		t.Fatal(err)
	}

	resp, body := doJSON(t, http.MethodPatch, srv.URL+"/api/sessions/"+session.ID, map[string]any{"title": "  New title  "})
	if resp.StatusCode != 200 {
		t.Fatalf("PATCH = %d %v", resp.StatusCode, body)
	}
	got, _ := body["session"].(map[string]any)
	if got == nil || got["title"] != "New title" || got["id"] != session.ID {
		t.Errorf("renamed session = %v", body)
	}
	disk, err := env.store.GetSession(session.ID)
	if err != nil || disk == nil || disk.Title != "New title" {
		t.Errorf("session on disk = %+v err=%v", disk, err)
	}
	msgs, _ := env.store.GetMessages(session.ID)
	if len(msgs) != 1 || msgs[0].Content != "hello" {
		t.Errorf("messages after rename = %+v", msgs)
	}

	// redaction + limit
	long := "key sk-very-secret-123 " + strings.Repeat("я", maxTitleLen+50)
	resp, body = doJSON(t, http.MethodPatch, srv.URL+"/api/sessions/"+session.ID, map[string]any{"title": long})
	if resp.StatusCode != 200 {
		t.Fatalf("PATCH long = %d %v", resp.StatusCode, body)
	}
	title, _ := body["session"].(map[string]any)["title"].(string)
	if strings.Contains(title, "sk-very-secret-123") {
		t.Errorf("secret not redacted: %q", title)
	}
	if runes := []rune(title); len(runes) != maxTitleLen {
		t.Errorf("title length = %d, want %d", len(runes), maxTitleLen)
	}

	// bad JSON → 400
	req, _ := http.NewRequest(http.MethodPatch, srv.URL+"/api/sessions/"+session.ID, strings.NewReader("{bad"))
	req.Header.Set("Content-Type", "application/json")
	rawResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	rawResp.Body.Close()
	if rawResp.StatusCode != 400 {
		t.Errorf("bad JSON: status = %d", rawResp.StatusCode)
	}

	// empty / whitespace title → 400
	if resp, _ := doJSON(t, http.MethodPatch, srv.URL+"/api/sessions/"+session.ID, map[string]any{"title": "   "}); resp.StatusCode != 400 {
		t.Errorf("empty title: status = %d", resp.StatusCode)
	}
	if resp, body := doJSON(t, http.MethodPatch, srv.URL+"/api/sessions/"+session.ID, map[string]any{"title": "  "}); resp.StatusCode != 400 || !strings.Contains(fmt.Sprint(body["error"]), "title is required") {
		t.Errorf("empty title body = %d %v", resp.StatusCode, body)
	}

	// unknown session → 404 (localized, not raw storage error)
	if resp, _ := doJSON(t, http.MethodPatch, srv.URL+"/api/sessions/missing", map[string]any{"title": "x"}); resp.StatusCode != 404 {
		t.Errorf("missing session rename: status = %d", resp.StatusCode)
	}

	// too large body → 413
	big := `{"title":"` + strings.Repeat("a", 2<<20) + `"}`
	bigReq, _ := http.NewRequest(http.MethodPatch, srv.URL+"/api/sessions/"+session.ID, strings.NewReader(big))
	bigReq.Header.Set("Content-Type", "application/json")
	bigResp, err := http.DefaultClient.Do(bigReq)
	if err != nil {
		t.Fatal(err)
	}
	bigResp.Body.Close()
	if bigResp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Errorf("too large PATCH: status = %d, want 413", bigResp.StatusCode)
	}

	// ru localization
	ruEnv := newTestEnv(t, "ru", defaultScripts())
	ruSrv := httptest.NewServer(NewServer(ruEnv.rt).Handler())
	defer ruSrv.Close()
	ruSess, _ := ruEnv.store.CreateSession("s", "orchestrator_smart", "")
	if resp, body := doJSON(t, http.MethodPatch, ruSrv.URL+"/api/sessions/"+ruSess.ID, map[string]any{"title": ""}); resp.StatusCode != 400 || !strings.Contains(fmt.Sprint(body["error"]), "требуется title") {
		t.Errorf("ru empty title = %d %v", resp.StatusCode, body)
	}
	if resp, body := doJSON(t, http.MethodPatch, ruSrv.URL+"/api/sessions/missing", map[string]any{"title": "x"}); resp.StatusCode != 404 || !strings.Contains(fmt.Sprint(body["error"]), "не найдена") {
		t.Errorf("ru missing session = %d %v", resp.StatusCode, body)
	}
}

func TestSessionsSearchQuery(t *testing.T) {
	env := newTestEnv(t, "en", defaultScripts())
	srv := httptest.NewServer(NewServer(env.rt).Handler())
	defer srv.Close()
	store := env.store
	projectDir := t.TempDir()
	if _, err := store.AddProject(storage.Project{Name: "demo", Paths: []string{projectDir}}); err != nil {
		t.Fatal(err)
	}
	s1, err := store.CreateSession("Alpha Task", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	s2, err := store.CreateSession("beta", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionProject(s1.ID, "demo"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionTrackerTask(s1.ID, "redmine", "#7", "Fix bug", "details"); err != nil {
		t.Fatal(err)
	}

	ids := func(query string) []string {
		t.Helper()
		resp, body := doJSON(t, http.MethodGet, srv.URL+"/api/sessions"+query, nil)
		if resp.StatusCode != 200 {
			t.Fatalf("GET %s: %d %v", query, resp.StatusCode, body)
		}
		list, ok := body["sessions"].([]any)
		if !ok {
			t.Fatalf("GET %s: sessions is not an array (null?): %v", query, body)
		}
		out := make([]string, 0, len(list))
		for _, item := range list {
			m, _ := item.(map[string]any)
			id, _ := m["id"].(string)
			out = append(out, id)
		}
		return out
	}
	checkOnly := func(query, want string) {
		t.Helper()
		got := ids(query)
		if len(got) != 1 || got[0] != want {
			t.Errorf("query %q = %v, want [%s]", query, got, want)
		}
	}
	if got := ids(""); len(got) != 2 {
		t.Errorf("all = %v", got)
	}
	checkOnly("?q=alpha", s1.ID)
	checkOnly("?q=ALPHA", s1.ID)
	checkOnly("?q="+s2.ID[:10], s2.ID)
	checkOnly("?q=demo", s1.ID)
	checkOnly("?q=fix%20bug", s1.ID)
	checkOnly("?q=redmine", s1.ID)
	checkOnly("?q=%237", s1.ID)
	checkOnly("?q=beta", s2.ID)
	checkOnly("?q=alpha&project=demo", s1.ID)
	checkOnly("?q=redmine&task=redmine", s1.ID)
	if got := ids("?q=alpha&project=other"); len(got) != 0 {
		t.Errorf("AND query = %v, want []", got)
	}
	if got := ids("?q=zzz-nomatch"); len(got) != 0 {
		t.Errorf("unknown q = %v, want []", got)
	}
	if got := ids("?q=%20%20"); len(got) != 2 {
		t.Errorf("whitespace q = %v, want all", got)
	}
}

func TestSessionsCRUDAndCascade(t *testing.T) {
	env := newTestEnv(t, "en", defaultScripts())
	srv := httptest.NewServer(NewServer(env.rt).Handler())
	defer srv.Close()

	_, list := doJSON(t, http.MethodGet, srv.URL+"/api/sessions", nil)
	if sessions, ok := list["sessions"].([]any); !ok || len(sessions) != 0 {
		t.Fatalf("пустой список сессий = %v", list)
	}

	resp, created := doJSON(t, http.MethodPost, srv.URL+"/api/sessions", map[string]any{"title": "My chat"})
	if resp.StatusCode != 201 {
		t.Fatalf("POST /api/sessions = %d %v", resp.StatusCode, created)
	}
	session := created["session"].(map[string]any)
	id := session["id"].(string)
	if session["title"] != "My chat" || session["role"] != "orchestrator_smart" {
		t.Errorf("created session = %v", session)
	}
	if wss, ok := session["workspaces"].([]any); !ok || len(wss) != 1 || wss[0] != env.ws {
		t.Errorf("created session workspaces = %v, want [%s]", session["workspaces"], env.ws)
	}
	// тело без title → дефолтный заголовок
	resp, created2 := doJSON(t, http.MethodPost, srv.URL+"/api/sessions", nil)
	if resp.StatusCode != 201 || created2["session"].(map[string]any)["title"] == "" {
		t.Errorf("POST без тела = %d %v", resp.StatusCode, created2)
	}
	// плохой JSON → 400
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/sessions", strings.NewReader("{bad"))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 400 {
		t.Errorf("плохой JSON: status = %d", resp.StatusCode)
	}
	// неверный метод → 405
	resp, _ = doJSON(t, http.MethodPut, srv.URL+"/api/sessions", nil)
	if resp.StatusCode != 405 {
		t.Errorf("PUT /api/sessions = %d", resp.StatusCode)
	}

	resp, detail := doJSON(t, http.MethodGet, srv.URL+"/api/sessions/"+id, nil)
	if resp.StatusCode != 200 || detail["session"].(map[string]any)["id"] != id {
		t.Errorf("GET session = %d %v", resp.StatusCode, detail)
	}
	if msgs, ok := detail["messages"].([]any); !ok || len(msgs) != 0 {
		t.Errorf("messages = %v", detail["messages"])
	}
	if _, ok := detail["usage"]; !ok {
		t.Errorf("в детали сессии нет usage: %v", detail)
	}
	if effWs, ok := detail["effective_workspaces"].([]any); !ok || len(effWs) != 1 || effWs[0] != env.ws {
		t.Errorf("effective_workspaces = %v, want [%s]", detail["effective_workspaces"], env.ws)
	}
	// созданная сессия находится поиском по workspace
	_, searched := doJSON(t, http.MethodGet, srv.URL+"/api/sessions?workspace="+env.ws, nil)
	found := false
	for _, item := range searched["sessions"].([]any) {
		if m, _ := item.(map[string]any); m["id"] == id {
			found = true
		}
	}
	if !found {
		t.Errorf("search by workspace does not find created session: %v", searched)
	}

	// фильтр ?role=
	worker, _ := env.store.CreateSession("worker session", "worker", "")
	_, filtered := doJSON(t, http.MethodGet, srv.URL+"/api/sessions?role=worker", nil)
	list2 := filtered["sessions"].([]any)
	if len(list2) != 1 || list2[0].(map[string]any)["id"] != worker.ID {
		t.Errorf("фильтр role=worker = %v", filtered)
	}

	// каскадное удаление
	child, _ := env.store.CreateSession("child", "worker", id)
	resp, deleted := doJSON(t, http.MethodDelete, srv.URL+"/api/sessions/"+id, nil)
	if resp.StatusCode != 200 || deleted["deleted"] != true {
		t.Errorf("DELETE = %d %v", resp.StatusCode, deleted)
	}
	if resp, _ := doJSON(t, http.MethodGet, srv.URL+"/api/sessions/"+id, nil); resp.StatusCode != 404 {
		t.Errorf("удалённая сессия всё ещё доступна: %d", resp.StatusCode)
	}
	if resp, _ := doJSON(t, http.MethodGet, srv.URL+"/api/sessions/"+child.ID, nil); resp.StatusCode != 404 {
		t.Errorf("дочерняя сессия не удалена каскадом: %d", resp.StatusCode)
	}
	if resp, _ := doJSON(t, http.MethodDelete, srv.URL+"/api/sessions/"+id, nil); resp.StatusCode != 404 {
		t.Errorf("повторное удаление = %d", resp.StatusCode)
	}
}

func TestSSETurnDelegateAndTask(t *testing.T) {
	env := newTestEnv(t, "en", defaultScripts())
	srv := httptest.NewServer(NewServer(env.rt).Handler())
	defer srv.Close()

	_, created := doJSON(t, http.MethodPost, srv.URL+"/api/sessions", map[string]any{"title": "SSE chat"})
	id := created["session"].(map[string]any)["id"].(string)

	// пустой text → 400
	resp, errBody := doJSON(t, http.MethodPost, srv.URL+"/api/sessions/"+id+"/messages", map[string]any{"text": "   "})
	if resp.StatusCode != 400 || errBody["error"] == nil {
		t.Errorf("пустой text: %d %v", resp.StatusCode, errBody)
	}

	resp, err := http.Post(srv.URL+"/api/sessions/"+id+"/messages", "application/json", strings.NewReader(`{"text":"do work"}`))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("POST messages = %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	events := parseSSE(t, string(body))

	var types []string
	sawWorkerText, sawFinal, sawSubStart, sawSubEnd, sawDone := false, false, false, false, false
	for _, ev := range events {
		typ, _ := ev["type"].(string)
		types = append(types, typ)
		switch typ {
		case "assistant_text":
			if ev["role"] == "worker" && ev["text"] == "worker done" {
				sawWorkerText = true
			}
			if ev["role"] == "orchestrator_smart" && ev["text"] == "final answer" {
				sawFinal = true
			}
		case "subagent_start":
			if ev["agent"] == "worker" {
				sawSubStart = true
			}
		case "subagent_end":
			if ev["agent"] == "worker" && ev["ok"] == true {
				sawSubEnd = true
			}
		case "done":
			if ev["role"] == "orchestrator_smart" && ev["stop_reason"] == "final" {
				sawDone = true
			}
		}
	}
	if !sawSubStart || !sawWorkerText || !sawSubEnd || !sawFinal || !sawDone {
		t.Errorf("неполная последовательность SSE-событий (%v): start=%v worker=%v end=%v final=%v done=%v\n%s",
			types, sawSubStart, sawWorkerText, sawSubEnd, sawFinal, sawDone, body)
	}
	if len(events) == 0 || events[len(events)-1]["type"] != "done" {
		t.Errorf("последнее событие должно быть done: %v", events)
	}

	// сообщения сохранены
	msgs, _ := env.store.GetMessages(id)
	roles := []string{}
	for _, m := range msgs {
		roles = append(roles, m.Role)
	}
	if strings.Join(roles, ",") != "user,assistant,tool,assistant" {
		t.Errorf("роли сообщений = %v", roles)
	}
	if msgs[len(msgs)-1].Content != "final answer" {
		t.Errorf("финальное сообщение = %q", msgs[len(msgs)-1].Content)
	}

	// задача создана и связана с сессией
	tasks, _ := env.store.ListTasks()
	if len(tasks) != 1 {
		t.Fatalf("tasks = %+v", tasks)
	}
	task := tasks[0]
	if task.Source != "manual" || task.Description != "do work" || task.Title != "do work" {
		t.Errorf("task = %+v", task)
	}
	session, _ := env.store.GetSession(id)
	if session.TaskID != task.ID || len(task.SessionIDs) != 1 || task.SessionIDs[0] != id {
		t.Errorf("связь задача-сессия: session=%+v task=%+v", session, task)
	}

	// usage записан: 2 вызова orchestrator в родительской сессии (плюс tool-записи
	// вызовов инструментов, kind=tool), 1 worker — в дочерней; агрегат по дереву
	// сессий видит все 3 вызова LLM.
	usage, _ := env.store.GetUsage(id)
	llmCalls := 0
	for _, rec := range usage {
		if rec.Kind == "" {
			llmCalls++
		}
	}
	if llmCalls != 2 {
		t.Errorf("LLM usage записей родителя = %d: %+v", llmCalls, usage)
	}
	stats, _ := env.store.UsageStats(id)
	if stats == nil || stats.Totals.Calls != 3 || stats.Sessions != 2 || stats.ByRole["worker"] == nil {
		t.Errorf("usage_stats = %+v", stats)
	}

	// второе сообщение в той же сессии продолжает задачу (новая задача не создаётся)
	resp, err = http.Post(srv.URL+"/api/sessions/"+id+"/messages", "application/json", strings.NewReader(`{"text":"again"}`))
	if err != nil {
		t.Fatal(err)
	}
	body2, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	events2 := parseSSE(t, string(body2))
	sawSecond := false
	for _, ev := range events2 {
		if ev["type"] == "assistant_text" && ev["text"] == "second answer" {
			sawSecond = true
		}
	}
	if !sawSecond {
		t.Errorf("второй ход не дал ответа: %s", body2)
	}
	tasks2, _ := env.store.ListTasks()
	if len(tasks2) != 1 {
		t.Errorf("второе сообщение создало новую задачу: %+v", tasks2)
	}

	// ошибки: несуществующая сессия, не-primary роль, плохой JSON
	if resp, _ := doJSON(t, http.MethodPost, srv.URL+"/api/sessions/missing/messages", map[string]any{"text": "x"}); resp.StatusCode != 404 {
		t.Errorf("missing session: %d", resp.StatusCode)
	}
	workerSess, _ := env.store.CreateSession("w", "worker", "")
	if resp, _ := doJSON(t, http.MethodPost, srv.URL+"/api/sessions/"+workerSess.ID+"/messages", map[string]any{"text": "x"}); resp.StatusCode != 400 {
		t.Errorf("worker session: %d", resp.StatusCode)
	}
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/sessions/"+id+"/messages", strings.NewReader("{bad"))
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 400 {
		t.Errorf("плохой JSON в messages: %d", resp.StatusCode)
	}
}

const webTestPNGBase64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="

// webTestPNGBytes — PNG-сигнатура + нулевое заполнение до size байт (валиден для sniff по media_type).
func webTestPNGBytes(size int) []byte {
	data := make([]byte, size)
	copy(data, []byte("\x89PNG\r\n\x1a\n"))
	return data
}

// startWebFakeOpenAI — OpenAI-совместимый httptest-сервер, сохраняющий сырые тела запросов.
func startWebFakeOpenAI(t *testing.T) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(raw))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`))
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), bodies...)
	}
}

// firstUserContent возвращает content первого user-сообщения из тела OpenAI-запроса.
func firstUserContent(t *testing.T, raw string) json.RawMessage {
	t.Helper()
	var body struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		t.Fatalf("разбор тела запроса LLM: %v", err)
	}
	for _, m := range body.Messages {
		if m.Role == "user" {
			return m.Content
		}
	}
	t.Fatalf("в запросе LLM нет user-сообщения: %s", raw)
	return nil
}

func TestMessagesImagesAcceptedAndForwarded(t *testing.T) {
	llmSrv, captured := startWebFakeOpenAI(t)
	env := newTestEnvWithFactoryVars(t, "en", nil, map[string]string{
		"AI_API_KEY":                "sk-http",
		"ARES_PROVIDER":             "openai",
		"ARES_MODEL":                "test-model",
		"ARES_BASE_URL":             llmSrv.URL,
		"ARES_MODEL_CONTEXT_DETECT": "0", // изоляция от GET <base>/models
	})
	srv := httptest.NewServer(NewServer(env.rt).Handler())
	defer srv.Close()

	_, created := doJSON(t, http.MethodPost, srv.URL+"/api/sessions", map[string]any{"title": "Images"})
	id := created["session"].(map[string]any)["id"].(string)
	resp, errBody := doJSON(t, http.MethodPost, srv.URL+"/api/sessions/"+id+"/messages", map[string]any{
		"text":   "look",
		"images": []map[string]any{{"media_type": "image/png", "data": webTestPNGBase64}},
	})
	if resp.StatusCode != 200 {
		t.Fatalf("POST messages с изображением = %d %v", resp.StatusCode, errBody)
	}
	bodies := captured()
	if len(bodies) != 1 {
		t.Fatalf("запросов к LLM = %d, want 1", len(bodies))
	}
	var parts []struct {
		Type     string `json:"type"`
		Text     string `json:"text"`
		ImageURL struct {
			URL string `json:"url"`
		} `json:"image_url"`
	}
	content := firstUserContent(t, bodies[0])
	if err := json.Unmarshal(content, &parts); err != nil {
		t.Fatalf("user content не массив: %s", content)
	}
	if len(parts) != 2 || parts[0].Type != "text" || parts[0].Text != "look" ||
		parts[1].Type != "image_url" || parts[1].ImageURL.URL != "data:image/png;base64,"+webTestPNGBase64 {
		t.Errorf("user content parts = %+v", parts)
	}
	msgs, _ := env.store.GetMessages(id)
	if len(msgs) == 0 || msgs[0].Role != "user" || len(msgs[0].Images) != 1 || msgs[0].Images[0].Data != webTestPNGBase64 {
		t.Errorf("сохранённое user-сообщение = %+v", msgs)
	}

	// без изображений user content остаётся обычной строкой
	_, created2 := doJSON(t, http.MethodPost, srv.URL+"/api/sessions", map[string]any{"title": "Plain"})
	id2 := created2["session"].(map[string]any)["id"].(string)
	resp, errBody = doJSON(t, http.MethodPost, srv.URL+"/api/sessions/"+id2+"/messages", map[string]any{"text": "plain"})
	if resp.StatusCode != 200 {
		t.Fatalf("POST messages без изображений = %d %v", resp.StatusCode, errBody)
	}
	bodies = captured()
	if len(bodies) != 2 {
		t.Fatalf("запросов к LLM = %d, want 2", len(bodies))
	}
	var plain string
	if err := json.Unmarshal(firstUserContent(t, bodies[1]), &plain); err != nil || plain != "plain" {
		t.Errorf("user content без изображений = %q, err=%v", plain, err)
	}
}

func TestMessagesImageValidationErrors(t *testing.T) {
	env := newTestEnv(t, "en", defaultScripts())
	srv := httptest.NewServer(NewServer(env.rt).Handler())
	defer srv.Close()
	_, created := doJSON(t, http.MethodPost, srv.URL+"/api/sessions", map[string]any{"title": "v"})
	id := created["session"].(map[string]any)["id"].(string)
	post := func(text string, images []map[string]any) (*http.Response, map[string]any) {
		return doJSON(t, http.MethodPost, srv.URL+"/api/sessions/"+id+"/messages", map[string]any{"text": text, "images": images})
	}
	ok := map[string]any{"media_type": "image/png", "data": webTestPNGBase64}
	five := []map[string]any{ok, ok, ok, ok, ok}
	resp, body := post("look", five)
	if resp.StatusCode != 400 || !strings.Contains(fmt.Sprint(body["error"]), "too many images: max 4") {
		t.Errorf("5 images: %d %v", resp.StatusCode, body)
	}
	resp, body = post("look", []map[string]any{{"media_type": "image/png", "data": "!!!not-base64!!!"}})
	if resp.StatusCode != 400 || !strings.Contains(fmt.Sprint(body["error"]), "invalid image:") {
		t.Errorf("bad base64: %d %v", resp.StatusCode, body)
	}
	resp, body = post("look", []map[string]any{{"media_type": "image/bmp", "data": webTestPNGBase64}})
	if resp.StatusCode != 400 || !strings.Contains(fmt.Sprint(body["error"]), "invalid image:") {
		t.Errorf("bad media_type: %d %v", resp.StatusCode, body)
	}
	// сообщение только с изображением (без текста) по-прежнему отклоняется
	resp, body = post("  ", []map[string]any{ok})
	if resp.StatusCode != 400 || !strings.Contains(fmt.Sprint(body["error"]), "text is required") {
		t.Errorf("image-only: %d %v", resp.StatusCode, body)
	}
	if *env.calls != 0 {
		t.Errorf("LLM вызван при ошибках валидации: %d", *env.calls)
	}

	// RU-локализация ошибки количества
	ruEnv := newTestEnv(t, "ru", defaultScripts())
	ruSrv := httptest.NewServer(NewServer(ruEnv.rt).Handler())
	defer ruSrv.Close()
	_, createdRu := doJSON(t, http.MethodPost, ruSrv.URL+"/api/sessions", map[string]any{"title": "ru"})
	ruID := createdRu["session"].(map[string]any)["id"].(string)
	resp, body = doJSON(t, http.MethodPost, ruSrv.URL+"/api/sessions/"+ruID+"/messages", map[string]any{"text": "смотри", "images": five})
	if resp.StatusCode != 400 || !strings.Contains(fmt.Sprint(body["error"]), "слишком много изображений: максимум 4") {
		t.Errorf("RU 5 images: %d %v", resp.StatusCode, body)
	}
}

func TestMessagesImageBodyAboveDefaultLimitAccepted(t *testing.T) {
	env := newTestEnv(t, "en", map[agent.RoleName][]fakeStep{
		agent.RoleOrchestratorSmart: {{text: "ok"}},
	})
	srv := httptest.NewServer(NewServer(env.rt).Handler())
	defer srv.Close()
	_, created := doJSON(t, http.MethodPost, srv.URL+"/api/sessions", map[string]any{"title": "big"})
	id := created["session"].(map[string]any)["id"].(string)
	// ~1.2 MiB сырых байт → ~1.6 MiB base64: больше старого лимита 1 MiB, но в пределах 32 MiB.
	data := base64.StdEncoding.EncodeToString(webTestPNGBytes(1200 * 1024))
	resp, errBody := doJSON(t, http.MethodPost, srv.URL+"/api/sessions/"+id+"/messages", map[string]any{
		"text":   "big image",
		"images": []map[string]any{{"media_type": "image/png", "data": data}},
	})
	if resp.StatusCode != 200 {
		t.Fatalf("body > 1 MiB: %d %v", resp.StatusCode, errBody)
	}
	if *env.calls != 1 {
		t.Errorf("LLM-вызовов = %d, want 1", *env.calls)
	}
}

func TestMessagesImageBodyTooLarge(t *testing.T) {
	env := newTestEnv(t, "en", defaultScripts())
	server := NewServer(env.rt)
	session, err := env.store.CreateSession("big", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	big := `{"text":"` + strings.Repeat("a", 33<<20) + `"}`
	req := loopbackRequest(http.MethodPost, "/api/sessions/"+session.ID+"/messages", strings.NewReader(big))
	rec := httptest.NewRecorder()
	server.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("body > 32 MiB: status = %d, want 413 (%s)", rec.Code, rec.Body.String())
	}
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if !strings.Contains(fmt.Sprint(body["error"]), "request body is too large") {
		t.Errorf("error = %v, want web.error.tooLarge", body["error"])
	}
}

func TestGetSessionHidesImageData(t *testing.T) {
	llmSrv, captured := startWebFakeOpenAI(t)
	env := newTestEnvWithFactoryVars(t, "en", nil, map[string]string{
		"AI_API_KEY":                "sk-http",
		"ARES_PROVIDER":             "openai",
		"ARES_MODEL":                "test-model",
		"ARES_BASE_URL":             llmSrv.URL,
		"ARES_MODEL_CONTEXT_DETECT": "0", // изоляция от GET <base>/models
	})
	srv := httptest.NewServer(NewServer(env.rt).Handler())
	defer srv.Close()

	_, created := doJSON(t, http.MethodPost, srv.URL+"/api/sessions", map[string]any{"title": "Mask"})
	id := created["session"].(map[string]any)["id"].(string)
	resp, errBody := doJSON(t, http.MethodPost, srv.URL+"/api/sessions/"+id+"/messages", map[string]any{
		"text":   "look",
		"images": []map[string]any{{"media_type": "image/png", "data": webTestPNGBase64}},
	})
	if resp.StatusCode != 200 {
		t.Fatalf("POST messages = %d %v", resp.StatusCode, errBody)
	}
	resp, detail := doJSON(t, http.MethodGet, srv.URL+"/api/sessions/"+id, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("GET session = %d %v", resp.StatusCode, detail)
	}
	raw, _ := json.Marshal(detail)
	if strings.Contains(string(raw), webTestPNGBase64) {
		t.Error("GET session вернул base64 изображения")
	}
	msgs, _ := detail["messages"].([]any)
	if len(msgs) == 0 {
		t.Fatalf("messages пусты: %v", detail)
	}
	user := msgs[0].(map[string]any)
	imgs, _ := user["images"].([]any)
	if len(imgs) != 1 {
		t.Fatalf("images = %v, want 1 запись", user["images"])
	}
	img := imgs[0].(map[string]any)
	if img["media_type"] != "image/png" {
		t.Errorf("media_type = %v", img["media_type"])
	}
	if d, ok := img["data"]; ok && d != "" {
		t.Errorf("data в GET session должен быть пустым, получено %v", d)
	}
	// хранилище по-прежнему содержит полные данные, следующий ход работает
	stored, _ := env.store.GetMessages(id)
	if len(stored) == 0 || len(stored[0].Images) != 1 || stored[0].Images[0].Data != webTestPNGBase64 {
		t.Errorf("хранилище потеряло данные изображения: %+v", stored)
	}
	resp, errBody = doJSON(t, http.MethodPost, srv.URL+"/api/sessions/"+id+"/messages", map[string]any{"text": "again"})
	if resp.StatusCode != 200 {
		t.Fatalf("следующий ход = %d %v", resp.StatusCode, errBody)
	}
	if n := len(captured()); n != 2 {
		t.Errorf("запросов к LLM = %d, want 2", n)
	}
}

func TestMessagesLargeImagesRoundTripThroughGetSession(t *testing.T) {
	env := newTestEnv(t, "en", map[agent.RoleName][]fakeStep{
		agent.RoleOrchestratorSmart: {{text: "ok"}},
	})
	server := NewServer(env.rt)
	session, err := env.store.CreateSession("large", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	bigData := base64.StdEncoding.EncodeToString(webTestPNGBytes(llm.MaxImageBytes))
	body, err := json.Marshal(map[string]any{
		"text": "three big",
		"images": []map[string]any{
			{"media_type": "image/png", "data": bigData},
			{"media_type": "image/png", "data": bigData},
			{"media_type": "image/png", "data": bigData},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	req := loopbackRequest(http.MethodPost, "/api/sessions/"+session.ID+"/messages", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	server.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("POST 3×5MiB = %d %s", rec.Code, rec.Body.String())
	}
	// Повторное чтение сессии (JSONL-строка ~20 MiB) через GET не падает.
	getReq := loopbackRequest(http.MethodGet, "/api/sessions/"+session.ID, nil)
	getRec := httptest.NewRecorder()
	server.Handler().ServeHTTP(getRec, getReq)
	if getRec.Code != 200 {
		t.Fatalf("GET session = %d %s", getRec.Code, getRec.Body.String())
	}
	var detail struct {
		Messages []llm.Message `json:"messages"`
	}
	if err := json.Unmarshal(getRec.Body.Bytes(), &detail); err != nil {
		t.Fatalf("разбор GET session: %v", err)
	}
	if len(detail.Messages) == 0 || len(detail.Messages[0].Images) != 3 {
		t.Fatalf("messages = %+v", detail.Messages)
	}
	for i, img := range detail.Messages[0].Images {
		if img.MediaType != "image/png" || img.Data != "" {
			t.Errorf("images[%d] в API = %q len=%d", i, img.MediaType, len(img.Data))
		}
	}
}

type streamingStep struct {
	deltas []string
	text   string
	calls  []fakeCall
}

type streamingLLM struct {
	mu    sync.Mutex
	steps []streamingStep
	idx   int
}

func (s *streamingLLM) next() (int, streamingStep) {
	s.mu.Lock()
	defer s.mu.Unlock()
	step := streamingStep{}
	if s.idx < len(s.steps) {
		step = s.steps[s.idx]
	}
	s.idx++
	return s.idx, step
}

func (s *streamingLLM) response(n int, step streamingStep) *llm.ChatResponse {
	msg := llm.Message{Role: "assistant", Content: step.text}
	for i, call := range step.calls {
		args, _ := json.Marshal(call.args)
		msg.ToolCalls = append(msg.ToolCalls, llm.ToolCall{
			ID:       fmt.Sprintf("call_%d_%d", n, i),
			Type:     "function",
			Function: llm.FunctionCall{Name: call.name, Arguments: string(args)},
		})
	}
	return &llm.ChatResponse{
		Message:      msg,
		FinishReason: "stop",
		Usage:        &llm.Usage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15},
	}
}

func (s *streamingLLM) Chat(_ context.Context, _ []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	n, step := s.next()
	return s.response(n, step), nil
}

func (s *streamingLLM) ChatStream(_ context.Context, _ []llm.Message, _ llm.ChatOptions, onDelta func(llm.StreamDelta)) (*llm.ChatResponse, error) {
	n, step := s.next()
	for _, chunk := range step.deltas {
		onDelta(llm.StreamDelta{Type: "text_delta", Text: chunk})
	}
	return s.response(n, step), nil
}

func TestSSETurnStreamsAssistantDeltas(t *testing.T) {
	client := &streamingLLM{steps: []streamingStep{{deltas: []string{"Hel", "lo"}, text: "Hello"}}}
	env := newTestEnvWithFactory(t, "en", func(agent.RoleName, string) agent.LlmLike { return client })
	srv := httptest.NewServer(NewServer(env.rt).Handler())
	defer srv.Close()

	_, created := doJSON(t, http.MethodPost, srv.URL+"/api/sessions", map[string]any{"title": "Stream chat"})
	id := created["session"].(map[string]any)["id"].(string)
	resp, err := http.Post(srv.URL+"/api/sessions/"+id+"/messages", "application/json", strings.NewReader(`{"text":"hi"}`))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("POST messages = %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	events := parseSSE(t, string(body))

	var deltas []string
	lastDeltaIdx, textIdx, doneIdx := -1, -1, -1
	for i, ev := range events {
		switch ev["type"] {
		case "assistant_delta":
			if ev["role"] != "orchestrator_smart" {
				t.Errorf("роль assistant_delta = %v", ev["role"])
			}
			deltas = append(deltas, fmt.Sprint(ev["text"]))
			lastDeltaIdx = i
		case "assistant_text":
			if ev["role"] == "orchestrator_smart" && ev["text"] == "Hello" {
				textIdx = i
			}
		case "done":
			if ev["role"] == "orchestrator_smart" {
				doneIdx = i
			}
		}
	}
	if len(deltas) != 2 || deltas[0] != "Hel" || deltas[1] != "lo" {
		t.Errorf("assistant_delta = %v, want [Hel lo]\n%s", deltas, body)
	}
	if lastDeltaIdx < 0 || textIdx < 0 || doneIdx < 0 || !(lastDeltaIdx < textIdx && textIdx < doneIdx) {
		t.Errorf("порядок событий: delta=%d text=%d done=%d\n%s", lastDeltaIdx, textIdx, doneIdx, body)
	}
	msgs, _ := env.store.GetMessages(id)
	if len(msgs) == 0 || msgs[len(msgs)-1].Role != "assistant" || msgs[len(msgs)-1].Content != "Hello" {
		t.Errorf("сохранённые сообщения = %+v", msgs)
	}
}

func TestSSETurnStreamsSeparateStepsAroundTool(t *testing.T) {
	client := &streamingLLM{steps: []streamingStep{
		// Шаг 1: только пробельные дельты + вызов тула (assistant_text не испускается).
		{deltas: []string{"   "}, calls: []fakeCall{{name: "workspace_list", args: map[string]any{}}}},
		// Шаг 2: обычный потоковый ответ.
		{deltas: []string{"Hel", "lo"}, text: "Hello"},
	}}
	env := newTestEnvWithFactory(t, "en", func(agent.RoleName, string) agent.LlmLike { return client })
	srv := httptest.NewServer(NewServer(env.rt).Handler())
	defer srv.Close()

	_, created := doJSON(t, http.MethodPost, srv.URL+"/api/sessions", map[string]any{"title": "Stream steps"})
	id := created["session"].(map[string]any)["id"].(string)
	resp, err := http.Post(srv.URL+"/api/sessions/"+id+"/messages", "application/json", strings.NewReader(`{"text":"work"}`))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	events := parseSSE(t, string(body))

	firstDelta, toolStart, toolResult, realDelta, textIdx, doneIdx := -1, -1, -1, -1, -1, -1
	textCount := 0
	for i, ev := range events {
		switch ev["type"] {
		case "assistant_delta":
			if firstDelta < 0 {
				firstDelta = i
			}
			if ev["text"] == "Hel" && realDelta < 0 {
				realDelta = i
			}
		case "assistant_text":
			textCount++
			if ev["text"] == "Hello" {
				textIdx = i
			}
		case "tool_start":
			if ev["role"] == "orchestrator_smart" && ev["name"] == "workspace_list" && toolStart < 0 {
				toolStart = i
			}
		case "tool_result":
			if ev["role"] == "orchestrator_smart" && ev["name"] == "workspace_list" && toolResult < 0 {
				toolResult = i
			}
		case "done":
			if ev["role"] == "orchestrator_smart" {
				doneIdx = i
			}
		}
	}
	if textCount != 1 {
		t.Errorf("assistant_text событий = %d, want 1\n%s", textCount, body)
	}
	if firstDelta < 0 || toolStart < 0 || toolResult < 0 || realDelta < 0 || textIdx < 0 || doneIdx < 0 ||
		!(firstDelta < toolStart && toolStart < toolResult && toolResult < realDelta && realDelta < textIdx && textIdx < doneIdx) {
		t.Errorf("порядок событий: firstDelta=%d toolStart=%d toolResult=%d realDelta=%d text=%d done=%d\n%s",
			firstDelta, toolStart, toolResult, realDelta, textIdx, doneIdx, body)
	}
}

func TestKnowledgeProjectsTaskAPI(t *testing.T) {
	env := newTestEnv(t, "en", defaultScripts())
	srv := httptest.NewServer(NewServer(env.rt).Handler())
	defer srv.Close()

	// знания: только чтение
	if _, err := knowledge.New(env.rt.Config.KnowledgeDir).Write(knowledge.WriteInput{ID: "go_notes", Title: "Go notes", Content: "go build ./...", Tags: []string{"go"}}); err != nil {
		t.Fatal(err)
	}
	_, list := doJSON(t, http.MethodGet, srv.URL+"/api/knowledge", nil)
	notes := list["notes"].([]any)
	if len(notes) != 1 || notes[0].(map[string]any)["id"] != "go_notes" || notes[0].(map[string]any)["title"] != "Go notes" {
		t.Errorf("knowledge list = %v", list)
	}
	resp, note := doJSON(t, http.MethodGet, srv.URL+"/api/knowledge/go_notes", nil)
	if resp.StatusCode != 200 || !strings.Contains(note["content"].(string), "go build") {
		t.Errorf("knowledge read = %d %v", resp.StatusCode, note)
	}
	if resp, _ := doJSON(t, http.MethodGet, srv.URL+"/api/knowledge/missing", nil); resp.StatusCode != 404 {
		t.Errorf("missing note: %d", resp.StatusCode)
	}
	if resp, _ := doJSON(t, http.MethodPost, srv.URL+"/api/knowledge", map[string]any{"id": "x"}); resp.StatusCode != 405 {
		t.Errorf("POST knowledge (read-only) = %d", resp.StatusCode)
	}

	// проекты
	projDir := t.TempDir()
	if _, err := env.store.AddProject(storage.Project{Name: "core", Description: "Core", Paths: []string{projDir}}); err != nil {
		t.Fatal(err)
	}
	_, projects := doJSON(t, http.MethodGet, srv.URL+"/api/projects", nil)
	list2 := projects["projects"].([]any)
	if len(list2) != 1 || list2[0].(map[string]any)["name"] != "core" {
		t.Errorf("projects = %v", projects)
	}

	// задача сессии
	task, err := env.store.CreateTask(storage.Task{Title: "T", Description: "D", Source: "manual", Projects: []string{"core"}})
	if err != nil {
		t.Fatal(err)
	}
	sess, _ := env.store.CreateSessionWithTask("s", "orchestrator_smart", "", task.ID)
	_, taskResp := doJSON(t, http.MethodGet, srv.URL+"/api/task?session_id="+sess.ID, nil)
	if taskResp["task"] == nil || taskResp["task"].(map[string]any)["id"] != task.ID {
		t.Errorf("task api = %v", taskResp)
	}
	if ps, ok := taskResp["projects"].([]any); !ok || len(ps) != 1 {
		t.Errorf("task projects = %v", taskResp["projects"])
	}
	if resp, _ := doJSON(t, http.MethodGet, srv.URL+"/api/task", nil); resp.StatusCode != 400 {
		t.Errorf("task без session_id = %d", resp.StatusCode)
	}
	if resp, _ := doJSON(t, http.MethodGet, srv.URL+"/api/task?session_id=nope", nil); resp.StatusCode != 404 {
		t.Errorf("task неизвестной сессии = %d", resp.StatusCode)
	}
}

func TestSessionsSearchAndDetail(t *testing.T) {
	env := newTestEnv(t, "en", defaultScripts())
	srv := httptest.NewServer(NewServer(env.rt).Handler())
	defer srv.Close()
	store := env.store
	d1, d2, projectDir := t.TempDir(), t.TempDir(), t.TempDir()
	if _, err := store.AddProject(storage.Project{Name: "demo", Paths: []string{projectDir}}); err != nil {
		t.Fatal(err)
	}
	s1, err := store.CreateSession("alpha", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	s2, err := store.CreateSession("beta", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddSessionWorkspace(s1.ID, d1); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionProject(s1.ID, "demo"); err != nil {
		t.Fatal(err)
	}
	task, err := store.SetSessionTrackerTask(s1.ID, "redmine", "#7", "Fix bug", "details")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddSessionWorkspace(s2.ID, d2); err != nil {
		t.Fatal(err)
	}

	ids := func(query string) []string {
		t.Helper()
		resp, body := doJSON(t, http.MethodGet, srv.URL+"/api/sessions"+query, nil)
		if resp.StatusCode != 200 {
			t.Fatalf("GET %s: status %d body=%v", query, resp.StatusCode, body)
		}
		list, _ := body["sessions"].([]any)
		out := make([]string, 0, len(list))
		for _, item := range list {
			m, _ := item.(map[string]any)
			id, _ := m["id"].(string)
			out = append(out, id)
		}
		return out
	}
	if got := ids(""); len(got) != 2 {
		t.Fatalf("all sessions = %v", got)
	}
	checkOnly := func(query, want string) {
		t.Helper()
		got := ids(query)
		if len(got) != 1 || got[0] != want {
			t.Errorf("query %q = %v, want [%s]", query, got, want)
		}
	}
	checkOnly("?workspace="+d1, s1.ID)
	checkOnly("?project=demo", s1.ID)
	checkOnly("?task=redmine", s1.ID)
	checkOnly("?task=%237", s1.ID)
	checkOnly("?workspace="+d1+"&project=demo&task=redmine", s1.ID)
	if got := ids("?unknown=value"); len(got) != 2 {
		t.Errorf("unknown param should be ignored: %v", got)
	}
	if got := ids("?project=demo&workspace=" + d2); len(got) != 0 {
		t.Errorf("AND mismatch = %v", got)
	}

	// Detail includes effective fields and linked task; session JSON has workspaces/project.
	resp, detail := doJSON(t, http.MethodGet, srv.URL+"/api/sessions/"+s1.ID, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("detail status = %d", resp.StatusCode)
	}
	session, _ := detail["session"].(map[string]any)
	if session["project"] != "demo" {
		t.Errorf("session.project = %v", session["project"])
	}
	ws, _ := session["workspaces"].([]any)
	if len(ws) != 1 {
		t.Errorf("session.workspaces = %v", ws)
	}
	effProjects, _ := detail["effective_projects"].([]any)
	if len(effProjects) != 1 || effProjects[0] != "demo" {
		t.Errorf("effective_projects = %v", detail["effective_projects"])
	}
	effWs, _ := detail["effective_workspaces"].([]any)
	if len(effWs) != 2 {
		t.Errorf("effective_workspaces = %v", detail["effective_workspaces"])
	}
	taskBody, _ := detail["task"].(map[string]any)
	if taskBody == nil || taskBody["id"] != task.ID {
		t.Errorf("task = %v", detail["task"])
	}
}

func TestSessionsMultipleProjectsAndWorkspaceNamesAPI(t *testing.T) {
	env := newTestEnv(t, "en", defaultScripts())
	srv := httptest.NewServer(NewServer(env.rt).Handler())
	defer srv.Close()
	store := env.store
	dirA, dirB, wsPath, archivedDir := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	if _, err := store.AddProject(storage.Project{Name: "alpha", Paths: []string{dirA}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddProject(storage.Project{Name: "beta", Paths: []string{dirB}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddProject(storage.Project{Name: "old", Paths: []string{archivedDir}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetProjectArchived("old", true); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkspace(storage.Workspace{Name: "mainws", Path: wsPath}); err != nil {
		t.Fatal(err)
	}
	s, err := store.CreateSession("multi", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionProjects(s.ID, []string{"alpha", "beta"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddSessionWorkspaceName(s.ID, "mainws"); err != nil {
		t.Fatal(err)
	}

	// Детали: session JSON содержит projects/workspace_names; effective_* учитывают всё.
	resp, detail := doJSON(t, http.MethodGet, srv.URL+"/api/sessions/"+s.ID, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("detail status = %d body=%v", resp.StatusCode, detail)
	}
	session, _ := detail["session"].(map[string]any)
	projects, _ := session["projects"].([]any)
	if len(projects) != 2 || projects[0] != "alpha" || projects[1] != "beta" {
		t.Errorf("session.projects = %v", session["projects"])
	}
	names, _ := session["workspace_names"].([]any)
	if len(names) != 1 || names[0] != "mainws" {
		t.Errorf("session.workspace_names = %v", session["workspace_names"])
	}
	effP, _ := detail["effective_projects"].([]any)
	if len(effP) != 2 || effP[0] != "alpha" || effP[1] != "beta" {
		t.Errorf("effective_projects = %v", detail["effective_projects"])
	}
	effW, _ := detail["effective_workspaces"].([]any)
	foundWs := false
	for _, item := range effW {
		if item == wsPath {
			foundWs = true
		}
	}
	if !foundWs {
		t.Errorf("effective_workspaces без пути именованного workspace: %v", effW)
	}

	// Поиск по обоим проектам, по пути workspace и по q (все проекты).
	ids := func(query string) []string {
		t.Helper()
		resp, body := doJSON(t, http.MethodGet, srv.URL+"/api/sessions"+query, nil)
		if resp.StatusCode != 200 {
			t.Fatalf("GET %s: status %d body=%v", query, resp.StatusCode, body)
		}
		list, _ := body["sessions"].([]any)
		out := make([]string, 0, len(list))
		for _, item := range list {
			m, _ := item.(map[string]any)
			id, _ := m["id"].(string)
			out = append(out, id)
		}
		return out
	}
	for _, query := range []string{"?project=alpha", "?project=beta", "?workspace=" + wsPath, "?q=beta"} {
		got := ids(query)
		if len(got) != 1 || got[0] != s.ID {
			t.Errorf("query %q = %v, want [%s]", query, got, s.ID)
		}
	}

	// /api/projects возвращает архивные проекты с archived: true.
	_, projectsResp := doJSON(t, http.MethodGet, srv.URL+"/api/projects", nil)
	all, _ := projectsResp["projects"].([]any)
	archivedSeen := false
	for _, item := range all {
		m, _ := item.(map[string]any)
		if m["name"] == "old" {
			if m["archived"] != true {
				t.Errorf("archived project old = %v", m)
			}
			archivedSeen = true
		}
	}
	if !archivedSeen {
		t.Errorf("projects = %v, want archived project old", all)
	}
}

func TestWebLocalizationRussian(t *testing.T) {
	env := newTestEnv(t, "ru", defaultScripts())
	srv := httptest.NewServer(NewServer(env.rt).Handler())
	defer srv.Close()

	_, health := doJSON(t, http.MethodGet, srv.URL+"/api/health", nil)
	if health["lang"] != "ru" {
		t.Errorf("health lang = %v", health["lang"])
	}
	resp, errBody := doJSON(t, http.MethodGet, srv.URL+"/api/nope", nil)
	if resp.StatusCode != 404 || !strings.Contains(fmt.Sprint(errBody["error"]), "не найдено") {
		t.Errorf("404 на русском: %d %v", resp.StatusCode, errBody)
	}
	_, created := doJSON(t, http.MethodPost, srv.URL+"/api/sessions", map[string]any{})
	sid := created["session"].(map[string]any)["id"].(string)
	resp, errBody = doJSON(t, http.MethodPost, srv.URL+"/api/sessions/"+sid+"/messages", map[string]any{"text": "  "})
	if resp.StatusCode != 400 || !strings.Contains(fmt.Sprint(errBody["error"]), "требуется text") {
		t.Errorf("400 на русском: %d %v", resp.StatusCode, errBody)
	}
}

func TestCreateSessionTitleRedactedAndLimited(t *testing.T) {
	env := newTestEnv(t, "en", defaultScripts())
	srv := httptest.NewServer(NewServer(env.rt).Handler())
	defer srv.Close()
	t.Setenv("AI_API_KEY", "sk-very-secret-123")
	_, created := doJSON(t, http.MethodPost, srv.URL+"/api/sessions", map[string]any{"title": "key sk-very-secret-123 here"})
	title := created["session"].(map[string]any)["title"].(string)
	if strings.Contains(title, "sk-very-secret-123") || !strings.Contains(title, "here") {
		t.Errorf("title не отредактирован: %q", title)
	}
	long := strings.Repeat("я", maxTitleLen+50)
	_, created2 := doJSON(t, http.MethodPost, srv.URL+"/api/sessions", map[string]any{"title": long})
	title2 := created2["session"].(map[string]any)["title"].(string)
	if runes := []rune(title2); len(runes) != maxTitleLen {
		t.Errorf("длина title = %d, want %d", len(runes), maxTitleLen)
	}
	// не-ASCII заголовок в пределах лимита сохраняется в UTF-8
	utfTitle := "Задача: проверить АРЭС"
	_, created3 := doJSON(t, http.MethodPost, srv.URL+"/api/sessions", map[string]any{"title": utfTitle})
	if got := created3["session"].(map[string]any)["title"]; got != utfTitle {
		t.Errorf("не-ASCII title = %q, want %q", got, utfTitle)
	}
}

func writeSettingsFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func settingsDBValue(t *testing.T, settingsDir, key string) (string, bool) {
	t.Helper()
	db, err := settings.Open(config.SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatalf("settings.Open: %v", err)
	}
	defer db.Close()
	v, ok, err := db.Get(key)
	if err != nil {
		t.Fatalf("settings.Get(%q): %v", key, err)
	}
	return v, ok
}

func newSettingsServer(t *testing.T) (*testEnv, *httptest.Server) {
	t.Helper()
	t.Setenv("ARES_MODEL", "test-model")
	t.Setenv("ARES_PROVIDER", "openai")
	t.Setenv("ARES_BASE_URL", "")
	t.Setenv("ARES_REASONING_EFFORT", "")
	env := newTestEnv(t, "en", defaultScripts())
	srv := httptest.NewServer(NewServer(env.rt).Handler())
	t.Cleanup(srv.Close)
	return env, srv
}

func TestSettingsGetAPI(t *testing.T) {
	env := newTestEnv(t, "en", defaultScripts())
	srv := httptest.NewServer(NewServer(env.rt).Handler())
	defer srv.Close()

	resp, body := doJSON(t, http.MethodGet, srv.URL+"/api/settings", nil)
	if resp.StatusCode != 200 {
		t.Fatalf("GET /api/settings = %d %v", resp.StatusCode, body)
	}
	if body["provider"] != "openai" || body["model"] != "test-model" || body["base_url"] != "http://127.0.0.1:1" ||
		body["reasoning_effort"] != "" || body["primary"] != "orchestrator_smart" {
		t.Errorf("settings = %v", body)
	}
	if pid, ok := body["preset_id"].(string); !ok || pid != "" {
		t.Errorf("preset_id = %v, want empty for unmatched base URL", body["preset_id"])
	}
	if _, ok := body["models_error"]; ok {
		t.Errorf("models_error unexpected: %v", body["models_error"])
	}
	provs, ok := body["providers"].([]any)
	if !ok || len(provs) == 0 {
		t.Fatalf("providers = %v", body["providers"])
	}
	seen := map[string]bool{}
	for _, item := range provs {
		p, _ := item.(map[string]any)
		id, _ := p["id"].(string)
		seen[id] = true
		if id == "custom" || p["base_url"] == "" {
			t.Errorf("provider %q must not be in picker list: %v", id, p)
		}
		for _, key := range []string{"id", "name", "api", "base_url", "default_model", "needs_key", "has_key", "models"} {
			if _, ok := p[key]; !ok {
				t.Errorf("provider %q missing %q", id, key)
			}
		}
		for _, bad := range []string{"apiKey", "api_key"} {
			if _, ok := p[bad]; ok {
				t.Errorf("provider %q exposes %q", id, bad)
			}
		}
	}
	for _, id := range []string{"deepseek", "openai", "anthropic", "ollama", "lmstudio"} {
		if !seen[id] {
			t.Errorf("providers missing %q", id)
		}
	}
	if seen["custom"] {
		t.Error("custom provider must be excluded")
	}

	// models.json: has_key + masked base_url + модели, секреты не утекают.
	writeSettingsFile(t, env.rt.SettingsDir, "models.json", `{"providers":{"secure":{"name":"Secure","api":"openai","baseUrl":"https://user:topsecret@secure.example/v1/","apiKey":"sk-very-secret-123","defaultModel":"sec-1","models":[{"id":"sec-1","desc":"fast"}]}}}`)
	rawResp, err := http.Get(srv.URL + "/api/settings")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(rawResp.Body)
	rawResp.Body.Close()
	if rawResp.StatusCode != 200 {
		t.Fatalf("GET settings with models.json = %d %s", rawResp.StatusCode, raw)
	}
	if strings.Contains(string(raw), "sk-very-secret-123") || strings.Contains(string(raw), "topsecret") {
		t.Errorf("secret leaked in settings response: %s", raw)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range parsed["providers"].([]any) {
		p, _ := item.(map[string]any)
		if p["id"] != "secure" {
			continue
		}
		found = true
		if p["base_url"] != "https://***@secure.example/v1/" {
			t.Errorf("secure.base_url = %v", p["base_url"])
		}
		if p["has_key"] != true || p["needs_key"] != true || p["default_model"] != "sec-1" {
			t.Errorf("secure provider = %v", p)
		}
		models, _ := p["models"].([]any)
		if len(models) != 1 || models[0].(map[string]any)["id"] != "sec-1" || models[0].(map[string]any)["desc"] != "fast" {
			t.Errorf("secure.models = %v", p["models"])
		}
	}
	if !found {
		t.Errorf("provider secure missing: %v", raw)
	}
	if _, ok := parsed["models_error"]; ok {
		t.Errorf("models_error unexpected: %v", parsed["models_error"])
	}

	// Битый models.json → 200, встроенные пресеты, models_error (с редактированием секрета).
	t.Setenv("AI_API_KEY", "sk-very-secret-123")
	writeSettingsFile(t, env.rt.SettingsDir, "models.json", `{"providers":{"bad":{"api":"sk-very-secret-123","baseUrl":"https://x.example"}}}`)
	rawResp2, err := http.Get(srv.URL + "/api/settings")
	if err != nil {
		t.Fatal(err)
	}
	raw2, _ := io.ReadAll(rawResp2.Body)
	rawResp2.Body.Close()
	if rawResp2.StatusCode != 200 {
		t.Fatalf("GET settings with invalid models.json = %d %s", rawResp2.StatusCode, raw2)
	}
	if strings.Contains(string(raw2), "sk-very-secret-123") {
		t.Errorf("secret leaked in models_error: %s", raw2)
	}
	var parsed2 map[string]any
	if err := json.Unmarshal(raw2, &parsed2); err != nil {
		t.Fatal(err)
	}
	if me, _ := parsed2["models_error"].(string); me == "" {
		t.Errorf("models_error = %v", parsed2["models_error"])
	}
	stillBuiltin := false
	for _, item := range parsed2["providers"].([]any) {
		if item.(map[string]any)["id"] == "deepseek" {
			stillBuiltin = true
		}
	}
	if !stillBuiltin {
		t.Errorf("built-in providers missing after models.json error: %s", raw2)
	}
}

func TestSettingsKeyEnvHasKey(t *testing.T) {
	settingsHasKey := func(body map[string]any, id string) (bool, bool) {
		provs, _ := body["providers"].([]any)
		for _, item := range provs {
			p, _ := item.(map[string]any)
			if p["id"] != id {
				continue
			}
			has, _ := p["has_key"].(bool)
			return has, true
		}
		return false, false
	}

	t.Setenv("OPENCODE_API_KEY", "")
	env := newTestEnv(t, "en", defaultScripts())
	srv := httptest.NewServer(NewServer(env.rt).Handler())
	defer srv.Close()
	_, body := doJSON(t, http.MethodGet, srv.URL+"/api/settings", nil)
	if has, ok := settingsHasKey(body, "opencode-go"); !ok || has {
		t.Errorf("opencode-go has_key = %v (present=%v), want false", has, ok)
	}

	t.Setenv("OPENCODE_API_KEY", "oc_sk_web_secret")
	rawResp, err := http.Get(srv.URL + "/api/settings")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(rawResp.Body)
	rawResp.Body.Close()
	if rawResp.StatusCode != 200 {
		t.Fatalf("GET /api/settings = %d %s", rawResp.StatusCode, raw)
	}
	if strings.Contains(string(raw), "oc_sk_web_secret") {
		t.Errorf("secret leaked in settings response: %s", raw)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	if has, ok := settingsHasKey(parsed, "opencode-go"); !ok || !has {
		t.Errorf("opencode-go has_key from process env = %v (present=%v), want true", has, ok)
	}

	// Ключ в env рантайма (без process env) тоже даёт has_key.
	t.Setenv("OPENCODE_API_KEY", "")
	env2 := newTestEnvWithVars(t, "en", defaultScripts(), map[string]string{"OPENCODE_API_KEY": "oc_sk_runtime"})
	srv2 := httptest.NewServer(NewServer(env2.rt).Handler())
	defer srv2.Close()
	_, body2 := doJSON(t, http.MethodGet, srv2.URL+"/api/settings", nil)
	if has, ok := settingsHasKey(body2, "opencode-go"); !ok || !has {
		t.Errorf("opencode-go has_key from runtime env = %v (present=%v), want true", has, ok)
	}
}

func providerModels(t *testing.T, body map[string]any, id string) ([]string, bool) {
	t.Helper()
	provs, _ := body["providers"].([]any)
	for _, item := range provs {
		p, _ := item.(map[string]any)
		if p["id"] != id {
			continue
		}
		raw, _ := p["models"].([]any)
		ids := make([]string, 0, len(raw))
		for _, m := range raw {
			mm, _ := m.(map[string]any)
			s, _ := mm["id"].(string)
			ids = append(ids, s)
		}
		return ids, true
	}
	return nil, false
}

func TestSettingsScopedModels(t *testing.T) {
	t.Run("deepseek model only", func(t *testing.T) {
		env := newTestEnvWithVars(t, "en", defaultScripts(), map[string]string{"ARES_SCOPED_MODELS": "deepseek/deepseek-chat"})
		srv := httptest.NewServer(NewServer(env.rt).Handler())
		defer srv.Close()
		resp, body := doJSON(t, http.MethodGet, srv.URL+"/api/settings", nil)
		if resp.StatusCode != 200 {
			t.Fatalf("GET /api/settings = %d %v", resp.StatusCode, body)
		}
		got, ok := providerModels(t, body, "deepseek")
		if !ok || len(got) != 1 || got[0] != "deepseek-chat" {
			t.Errorf("deepseek.models = %v (present=%v), want [deepseek-chat]", got, ok)
		}
		for _, id := range []string{"openai", "anthropic", "ollama", "lmstudio"} {
			models, present := providerModels(t, body, id)
			if !present {
				t.Errorf("provider %q missing from response", id)
			}
			if len(models) != 0 {
				t.Errorf("%s.models = %v, want empty", id, models)
			}
		}
	})

	t.Run("empty scope unchanged", func(t *testing.T) {
		env := newTestEnv(t, "en", defaultScripts())
		srv := httptest.NewServer(NewServer(env.rt).Handler())
		defer srv.Close()
		_, body := doJSON(t, http.MethodGet, srv.URL+"/api/settings", nil)
		// Встроенные модели идут первыми; следом могут идти дополнения из каталога.
		if got, ok := providerModels(t, body, "deepseek"); !ok || len(got) < 3 ||
			got[0] != "deepseek-flash" || got[1] != "deepseek-chat" || got[2] != "deepseek-reasoner" {
			t.Errorf("deepseek.models = %v, want builtin list first", got)
		}
		if got, ok := providerModels(t, body, "openai"); !ok || len(got) < 6 ||
			got[0] != "gpt-4o-mini" || got[5] != "o3" {
			t.Errorf("openai.models = %v, want builtin list first", got)
		}
	})

	t.Run("models.json provider id", func(t *testing.T) {
		env := newTestEnvWithVars(t, "en", defaultScripts(), map[string]string{"ARES_SCOPED_MODELS": "secure/sec-1"})
		writeSettingsFile(t, env.rt.SettingsDir, "models.json", `{"providers":{"secure":{"name":"Secure","api":"openai","baseUrl":"https://secure.example/v1","models":[{"id":"sec-1","desc":"fast"},{"id":"sec-2"}]}}}`)
		srv := httptest.NewServer(NewServer(env.rt).Handler())
		defer srv.Close()
		_, body := doJSON(t, http.MethodGet, srv.URL+"/api/settings", nil)
		got, ok := providerModels(t, body, "secure")
		if !ok || len(got) != 1 || got[0] != "sec-1" {
			t.Errorf("secure.models = %v (present=%v), want [sec-1]", got, ok)
		}
		if got, _ := providerModels(t, body, "deepseek"); len(got) != 0 {
			t.Errorf("deepseek.models = %v, want empty", got)
		}
	})
}

func TestSettingsPresetID(t *testing.T) {
	cases := []struct {
		name string
		vars map[string]string
		want string
	}{
		{"deepseekDefault", map[string]string{"ARES_PROVIDER": "openai", "ARES_BASE_URL": "https://api.deepseek.com"}, "deepseek"},
		{"anthropicDefaultBaseURL", map[string]string{"ARES_PROVIDER": "anthropic", "ARES_BASE_URL": ""}, "anthropic"},
		{"unmatchedURL", map[string]string{"ARES_BASE_URL": "https://custom.example.com/v1"}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			env := newTestEnvWithVars(t, "en", defaultScripts(), c.vars)
			srv := httptest.NewServer(NewServer(env.rt).Handler())
			defer srv.Close()
			resp, body := doJSON(t, http.MethodGet, srv.URL+"/api/settings", nil)
			if resp.StatusCode != 200 {
				t.Fatalf("GET /api/settings = %d %v", resp.StatusCode, body)
			}
			if body["preset_id"] != c.want {
				t.Errorf("preset_id = %v, want %q", body["preset_id"], c.want)
			}
		})
	}
}

func TestSettingsPostAPI(t *testing.T) {
	t.Run("modelOnly", func(t *testing.T) {
		env, srv := newSettingsServer(t)
		resp, body := doJSON(t, http.MethodPost, srv.URL+"/api/settings", map[string]any{"model": "  m-new  "})
		if resp.StatusCode != 200 {
			t.Fatalf("POST settings = %d %v", resp.StatusCode, body)
		}
		if body["model"] != "m-new" || body["provider"] != "openai" {
			t.Errorf("settings = %v", body)
		}
		if v, ok := settingsDBValue(t, env.rt.SettingsDir, "ARES_MODEL"); !ok || v != "m-new" {
			t.Errorf("ARES_MODEL in DB = %q ok=%v", v, ok)
		}
		for _, key := range []string{"ARES_PROVIDER", "ARES_BASE_URL", "ARES_REASONING_EFFORT"} {
			if v, ok := settingsDBValue(t, env.rt.SettingsDir, key); ok {
				t.Errorf("%s should not be persisted: %q", key, v)
			}
		}
	})

	t.Run("providerModelBaseURL", func(t *testing.T) {
		env, srv := newSettingsServer(t)
		reqBody := `{"provider":" Anthropic ","model":"claude-x","base_url":"https://user:secretpass@api.example.com/v1/"}`
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/settings", strings.NewReader(reqBody))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("POST settings = %d %s", resp.StatusCode, raw)
		}
		if strings.Contains(string(raw), "secretpass") {
			t.Errorf("secret leaked: %s", raw)
		}
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		if body["provider"] != "anthropic" || body["model"] != "claude-x" || body["base_url"] != "https://***@api.example.com/v1" {
			t.Errorf("settings = %v", body)
		}
		if v, ok := settingsDBValue(t, env.rt.SettingsDir, "ARES_PROVIDER"); !ok || v != "anthropic" {
			t.Errorf("ARES_PROVIDER in DB = %q ok=%v", v, ok)
		}
		if v, ok := settingsDBValue(t, env.rt.SettingsDir, "ARES_MODEL"); !ok || v != "claude-x" {
			t.Errorf("ARES_MODEL in DB = %q ok=%v", v, ok)
		}
		if v, ok := settingsDBValue(t, env.rt.SettingsDir, "ARES_BASE_URL"); !ok || v != "https://user:secretpass@api.example.com/v1" {
			t.Errorf("ARES_BASE_URL in DB = %q ok=%v", v, ok)
		}
	})

	t.Run("baseURLEmptyDeletes", func(t *testing.T) {
		env, srv := newSettingsServer(t)
		if resp, body := doJSON(t, http.MethodPost, srv.URL+"/api/settings", map[string]any{"base_url": "https://api.example.com/v1/"}); resp.StatusCode != 200 {
			t.Fatalf("set base_url = %d %v", resp.StatusCode, body)
		}
		if v, ok := settingsDBValue(t, env.rt.SettingsDir, "ARES_BASE_URL"); !ok || v != "https://api.example.com/v1" {
			t.Fatalf("ARES_BASE_URL in DB = %q ok=%v", v, ok)
		}
		resp, body := doJSON(t, http.MethodPost, srv.URL+"/api/settings", map[string]any{"base_url": ""})
		if resp.StatusCode != 200 {
			t.Fatalf("clear base_url = %d %v", resp.StatusCode, body)
		}
		if v, ok := settingsDBValue(t, env.rt.SettingsDir, "ARES_BASE_URL"); ok {
			t.Errorf("ARES_BASE_URL should be deleted, got %q", v)
		}
		if body["base_url"] != "https://api.deepseek.com" {
			t.Errorf("default base_url after delete = %v", body["base_url"])
		}
	})

	t.Run("thinkingLevels", func(t *testing.T) {
		env, srv := newSettingsServer(t)
		resp, body := doJSON(t, http.MethodPost, srv.URL+"/api/settings", map[string]any{"reasoning_effort": "HIGH"})
		if resp.StatusCode != 200 || body["reasoning_effort"] != "high" {
			t.Fatalf("set thinking = %d %v", resp.StatusCode, body)
		}
		if v, ok := settingsDBValue(t, env.rt.SettingsDir, "ARES_REASONING_EFFORT"); !ok || v != "high" {
			t.Errorf("ARES_REASONING_EFFORT in DB = %q ok=%v", v, ok)
		}
		for _, level := range []string{"minimal", "xhigh", "max"} {
			resp, body := doJSON(t, http.MethodPost, srv.URL+"/api/settings", map[string]any{"reasoning_effort": level})
			if resp.StatusCode != 200 || body["reasoning_effort"] != level {
				t.Fatalf("set thinking %s = %d %v", level, resp.StatusCode, body)
			}
			if v, ok := settingsDBValue(t, env.rt.SettingsDir, "ARES_REASONING_EFFORT"); !ok || v != level {
				t.Errorf("ARES_REASONING_EFFORT in DB = %q ok=%v, want %q", v, ok, level)
			}
		}
		for _, clearVal := range []string{"off", "none", "unset", ""} {
			if resp, body := doJSON(t, http.MethodPost, srv.URL+"/api/settings", map[string]any{"reasoning_effort": "low"}); resp.StatusCode != 200 {
				t.Fatalf("set low = %d %v", resp.StatusCode, body)
			}
			resp, body := doJSON(t, http.MethodPost, srv.URL+"/api/settings", map[string]any{"reasoning_effort": clearVal})
			if resp.StatusCode != 200 || body["reasoning_effort"] != "" {
				t.Errorf("clear thinking %q = %d %v", clearVal, resp.StatusCode, body)
			}
			if v, ok := settingsDBValue(t, env.rt.SettingsDir, "ARES_REASONING_EFFORT"); ok {
				t.Errorf("ARES_REASONING_EFFORT not deleted for %q: %q", clearVal, v)
			}
		}
		resp, body = doJSON(t, http.MethodPost, srv.URL+"/api/settings", map[string]any{"reasoning_effort": "turbo"})
		if resp.StatusCode != 400 || !strings.Contains(fmt.Sprint(body["error"]), "turbo") {
			t.Errorf("invalid level = %d %v", resp.StatusCode, body)
		}
	})

	t.Run("validation", func(t *testing.T) {
		env, srv := newSettingsServer(t)
		cases := []struct {
			body map[string]any
			want string
		}{
			{map[string]any{}, "no settings fields"},
			{map[string]any{"session_id": "x"}, "no settings fields"},
			{map[string]any{"model": ""}, "model is required"},
			{map[string]any{"model": "   "}, "model is required"},
			{map[string]any{"provider": "bogus"}, "bogus"},
			{map[string]any{"provider": ""}, "invalid provider"},
			{map[string]any{"base_url": "ftp://x"}, "invalid base URL"},
			{map[string]any{"base_url": "https://"}, "invalid base URL"},
			{map[string]any{"reasoning_effort": "extreme"}, "extreme"},
			{map[string]any{"provider": "openai", "model": "  "}, "model is required"},
			{map[string]any{"model": "ok", "provider": "nope"}, "nope"},
			{map[string]any{"model": "ok", "base_url": "not a url"}, "invalid base URL"},
			{map[string]any{"preset": ""}, "unknown provider preset"},
			{map[string]any{"preset": "nope", "model": "x"}, "nope"},
			{map[string]any{"preset": "custom", "model": "x"}, "unknown provider preset"},
		}
		for _, c := range cases {
			resp, body := doJSON(t, http.MethodPost, srv.URL+"/api/settings", c.body)
			if resp.StatusCode != 400 || !strings.Contains(fmt.Sprint(body["error"]), c.want) {
				t.Errorf("POST %v = %d %v (want 400 containing %q)", c.body, resp.StatusCode, body, c.want)
			}
		}
		for _, key := range []string{"ARES_MODEL", "ARES_PROVIDER", "ARES_BASE_URL", "ARES_REASONING_EFFORT"} {
			if v, ok := settingsDBValue(t, env.rt.SettingsDir, key); ok {
				t.Errorf("invalid requests persisted %s=%q", key, v)
			}
		}
		// плохой JSON → 400, большое тело → 413
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/settings", strings.NewReader("{bad"))
		req.Header.Set("Content-Type", "application/json")
		badResp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		badResp.Body.Close()
		if badResp.StatusCode != 400 {
			t.Errorf("bad JSON settings = %d", badResp.StatusCode)
		}
		big := `{"model":"` + strings.Repeat("a", 2<<20) + `"}`
		bigReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/settings", strings.NewReader(big))
		bigReq.Header.Set("Content-Type", "application/json")
		bigResp, err := http.DefaultClient.Do(bigReq)
		if err != nil {
			t.Fatal(err)
		}
		bigResp.Body.Close()
		if bigResp.StatusCode != http.StatusRequestEntityTooLarge {
			t.Errorf("too large settings body = %d, want 413", bigResp.StatusCode)
		}
	})

	t.Run("preset", func(t *testing.T) {
		env, srv := newSettingsServer(t)
		resp, body := doJSON(t, http.MethodPost, srv.URL+"/api/settings", map[string]any{"preset": "deepseek", "model": "deepseek-chat"})
		if resp.StatusCode != 200 {
			t.Fatalf("POST preset = %d %v", resp.StatusCode, body)
		}
		if body["preset_id"] != "deepseek" || body["provider"] != "openai" || body["base_url"] != "https://api.deepseek.com" || body["model"] != "deepseek-chat" {
			t.Errorf("settings after preset = %v", body)
		}
		if v, ok := settingsDBValue(t, env.rt.SettingsDir, "ARES_PROVIDER"); !ok || v != "openai" {
			t.Errorf("ARES_PROVIDER = %q ok=%v", v, ok)
		}
		if v, ok := settingsDBValue(t, env.rt.SettingsDir, "ARES_BASE_URL"); !ok || v != "https://api.deepseek.com" {
			t.Errorf("ARES_BASE_URL = %q ok=%v", v, ok)
		}
		if v, ok := settingsDBValue(t, env.rt.SettingsDir, "ARES_MODEL"); !ok || v != "deepseek-chat" {
			t.Errorf("ARES_MODEL = %q ok=%v", v, ok)
		}
		// явные provider/base_url побеждают дефолты пресета
		resp, body = doJSON(t, http.MethodPost, srv.URL+"/api/settings", map[string]any{
			"preset": "deepseek", "model": "m2", "provider": "anthropic", "base_url": "https://override.example.com/v1/",
		})
		if resp.StatusCode != 200 {
			t.Fatalf("POST preset+override = %d %v", resp.StatusCode, body)
		}
		if body["provider"] != "anthropic" || body["base_url"] != "https://override.example.com/v1" || body["preset_id"] != "" {
			t.Errorf("settings after override = %v", body)
		}
		if v, ok := settingsDBValue(t, env.rt.SettingsDir, "ARES_PROVIDER"); !ok || v != "anthropic" {
			t.Errorf("ARES_PROVIDER after override = %q ok=%v", v, ok)
		}
		if v, ok := settingsDBValue(t, env.rt.SettingsDir, "ARES_BASE_URL"); !ok || v != "https://override.example.com/v1" {
			t.Errorf("ARES_BASE_URL after override = %q ok=%v", v, ok)
		}
	})

	t.Run("presetFromModelsJSON", func(t *testing.T) {
		env, srv := newSettingsServer(t)
		writeSettingsFile(t, env.rt.SettingsDir, "models.json", `{"providers":{"secure":{"name":"Secure","api":"openai","baseUrl":"https://user:topsecret@secure.example/v1/","apiKey":"sk-very-secret-123","defaultModel":"sec-1","models":[{"id":"sec-1"}]}}}`)
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/settings", strings.NewReader(`{"preset":"secure","model":"sec-1"}`))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("POST models.json preset = %d %s", resp.StatusCode, raw)
		}
		if strings.Contains(string(raw), "topsecret") || strings.Contains(string(raw), "sk-very-secret-123") {
			t.Errorf("secret leaked: %s", raw)
		}
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		if body["preset_id"] != "secure" || body["provider"] != "openai" || body["base_url"] != "https://***@secure.example/v1" || body["model"] != "sec-1" {
			t.Errorf("settings after secure preset = %v", body)
		}
		if v, ok := settingsDBValue(t, env.rt.SettingsDir, "ARES_BASE_URL"); !ok || v != "https://user:topsecret@secure.example/v1" {
			t.Errorf("ARES_BASE_URL = %q ok=%v", v, ok)
		}
		if v, ok := settingsDBValue(t, env.rt.SettingsDir, "AI_API_KEY"); ok {
			t.Errorf("web settings must not persist API key from models.json: %q", v)
		}
	})

	t.Run("omittedModelKeepsModel", func(t *testing.T) {
		env, srv := newSettingsServer(t)
		resp, body := doJSON(t, http.MethodPost, srv.URL+"/api/settings", map[string]any{"preset": "deepseek"})
		if resp.StatusCode != 200 {
			t.Fatalf("POST preset without model = %d %v", resp.StatusCode, body)
		}
		if body["model"] != "test-model" || body["preset_id"] != "deepseek" {
			t.Errorf("settings = %v", body)
		}
		if v, ok := settingsDBValue(t, env.rt.SettingsDir, "ARES_MODEL"); ok {
			t.Errorf("ARES_MODEL must not be written when model omitted: %q", v)
		}
		if v, ok := settingsDBValue(t, env.rt.SettingsDir, "ARES_BASE_URL"); !ok || v != "https://api.deepseek.com" {
			t.Errorf("ARES_BASE_URL = %q ok=%v", v, ok)
		}
		// base_url-only без model, с сессией и role-level моделью: запись берёт модель primary-роли.
		t.Setenv("ARES_ORCHESTRATOR_SMART_MODEL", "role-model")
		env2, srv2 := newSettingsServer(t)
		sess, err := env2.store.CreateSession("s", "orchestrator_smart", "")
		if err != nil {
			t.Fatal(err)
		}
		resp, body = doJSON(t, http.MethodPost, srv2.URL+"/api/settings", map[string]any{"base_url": "https://only.example.com/v1", "session_id": sess.ID})
		if resp.StatusCode != 200 {
			t.Fatalf("POST base_url only = %d %v", resp.StatusCode, body)
		}
		if body["model"] != "test-model" {
			t.Errorf("global model changed: %v", body["model"])
		}
		if v, ok := settingsDBValue(t, env2.rt.SettingsDir, "ARES_MODEL"); ok {
			t.Errorf("ARES_MODEL must not be written for base_url-only: %q", v)
		}
		st, err := env2.store.ActiveSessionSettings(sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !st.HasModel || st.Model != "role-model" || st.Provider != "openai" || st.BaseURL != "https://only.example.com/v1" {
			t.Errorf("session model entry = %+v", st)
		}
	})

	t.Run("sessionEntries", func(t *testing.T) {
		env, srv := newSettingsServer(t)
		sess, err := env.store.CreateSession("s", "orchestrator_smart", "")
		if err != nil {
			t.Fatal(err)
		}
		// provider anthropic без base_url → резолвится дефолт primary-роли https://api.anthropic.com
		resp, body := doJSON(t, http.MethodPost, srv.URL+"/api/settings", map[string]any{
			"provider": "anthropic", "model": "claude-y", "reasoning_effort": "low", "session_id": sess.ID,
		})
		if resp.StatusCode != 200 {
			t.Fatalf("POST settings with session = %d %v", resp.StatusCode, body)
		}
		st, err := env.store.ActiveSessionSettings(sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !st.HasModel || st.Provider != "anthropic" || st.Model != "claude-y" || st.BaseURL != "https://api.anthropic.com" {
			t.Errorf("session model settings = %+v", st)
		}
		if !st.HasThinking || st.ReasoningEffort != "low" {
			t.Errorf("session thinking settings = %+v", st)
		}
		if resp, body := doJSON(t, http.MethodPost, srv.URL+"/api/settings", map[string]any{"reasoning_effort": "xhigh", "session_id": sess.ID}); resp.StatusCode != 200 {
			t.Fatalf("POST thinking xhigh = %d %v", resp.StatusCode, body)
		}
		st, _ = env.store.ActiveSessionSettings(sess.ID)
		if !st.HasThinking || st.ReasoningEffort != "xhigh" {
			t.Errorf("session thinking after xhigh = %+v", st)
		}
		// off → пустой уровень в ветке сессии
		if resp, body := doJSON(t, http.MethodPost, srv.URL+"/api/settings", map[string]any{"reasoning_effort": "off", "session_id": sess.ID}); resp.StatusCode != 200 {
			t.Fatalf("POST thinking off = %d %v", resp.StatusCode, body)
		}
		st, _ = env.store.ActiveSessionSettings(sess.ID)
		if !st.HasThinking || st.ReasoningEffort != "" {
			t.Errorf("session thinking after off = %+v", st)
		}
	})

	t.Run("unknownSession", func(t *testing.T) {
		env, srv := newSettingsServer(t)
		resp, body := doJSON(t, http.MethodPost, srv.URL+"/api/settings", map[string]any{"model": "zzz", "session_id": "missing-session"})
		if resp.StatusCode != 404 || !strings.Contains(fmt.Sprint(body["error"]), "session not found") {
			t.Errorf("unknown session = %d %v", resp.StatusCode, body)
		}
		if v, ok := settingsDBValue(t, env.rt.SettingsDir, "ARES_MODEL"); ok {
			t.Errorf("unknown session persisted ARES_MODEL=%q", v)
		}
		_, got := doJSON(t, http.MethodGet, srv.URL+"/api/settings", nil)
		if got["model"] != "test-model" {
			t.Errorf("model changed after unknown session: %v", got["model"])
		}
	})
}

func TestSettingsBusyWhileTurnRuns(t *testing.T) {
	t.Setenv("ARES_MODEL", "test-model")
	t.Setenv("ARES_PROVIDER", "openai")
	t.Setenv("ARES_BASE_URL", "")
	t.Setenv("ARES_REASONING_EFFORT", "")
	llmClient := &blockingLLM{started: make(chan struct{}, 10), release: make(chan struct{})}
	rt := newBlockingEnv(t, llmClient)
	srv := httptest.NewServer(NewServer(rt).Handler())
	defer srv.Close()
	session, err := rt.Storage.CreateSession("s", rt.Primary, "")
	if err != nil {
		t.Fatal(err)
	}
	resCh := make(chan int, 1)
	go func() {
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/sessions/"+session.ID+"/messages", strings.NewReader(`{"text":"hi"}`))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			resCh <- -1
			return
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		resCh <- resp.StatusCode
	}()
	select {
	case <-llmClient.started:
	case <-time.After(5 * time.Second):
		t.Fatal("ход не начался")
	}

	// Во время хода запись настроек → 409 busy; валидация выполняется до busy.
	resp, body := doJSON(t, http.MethodPost, srv.URL+"/api/settings", map[string]any{"model": "blocked"})
	if resp.StatusCode != 409 || !strings.Contains(fmt.Sprint(body["error"]), "a turn is running") {
		t.Errorf("POST settings during turn = %d %v", resp.StatusCode, body)
	}
	resp, body = doJSON(t, http.MethodPost, srv.URL+"/api/settings", map[string]any{"model": ""})
	if resp.StatusCode != 400 {
		t.Errorf("invalid settings during turn = %d %v (want 400 before busy)", resp.StatusCode, body)
	}
	// GET настроек во время хода разрешён (краткий снимок под settingsMu).
	resp, body = doJSON(t, http.MethodGet, srv.URL+"/api/settings", nil)
	if resp.StatusCode != 200 || body["model"] != "test-model" {
		t.Errorf("GET settings during turn = %d %v", resp.StatusCode, body)
	}

	close(llmClient.release)
	select {
	case code := <-resCh:
		if code != 200 {
			t.Errorf("ход завершился со статусом %d", code)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("ход не завершился")
	}
	// После завершения хода (activeTurns снова 0) запись снова доступна.
	deadline := time.Now().Add(3 * time.Second)
	for {
		resp, body = doJSON(t, http.MethodPost, srv.URL+"/api/settings", map[string]any{"model": "after"})
		if resp.StatusCode == 200 || time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if resp.StatusCode != 200 || body["model"] != "after" {
		t.Fatalf("POST settings after turn = %d %v", resp.StatusCode, body)
	}
	if v, ok := settingsDBValue(t, rt.SettingsDir, "ARES_MODEL"); !ok || v != "after" {
		t.Errorf("ARES_MODEL in DB = %q ok=%v", v, ok)
	}
}

func TestSettingsGetConcurrentWithPost(t *testing.T) {
	_, srv := newSettingsServer(t)
	var wg sync.WaitGroup
	type result struct {
		name string
		code int
	}
	results := make(chan result, 15)
	do := func(name, method, path, body string) {
		defer wg.Done()
		var reader io.Reader
		if body != "" {
			reader = strings.NewReader(body)
		}
		req, _ := http.NewRequest(method, srv.URL+path, reader)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			results <- result{name, -1}
			return
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		results <- result{name, resp.StatusCode}
	}
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go do("GET settings", http.MethodGet, "/api/settings", "")
	}
	wg.Add(1)
	go do("POST settings", http.MethodPost, "/api/settings", `{"model":"concurrent"}`)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go do("GET knowledge", http.MethodGet, "/api/knowledge", "")
		wg.Add(1)
		go do("POST session", http.MethodPost, "/api/sessions", "")
	}
	wg.Wait()
	close(results)
	for r := range results {
		want := 200
		if r.name == "POST session" {
			want = 201
		}
		if r.code != want {
			t.Errorf("%s = %d, want %d (no false 409 busy from GET)", r.name, r.code, want)
		}
	}
}

func TestRequestBodyTooLarge(t *testing.T) {
	env := newTestEnv(t, "en", defaultScripts())
	srv := httptest.NewServer(NewServer(env.rt).Handler())
	defer srv.Close()
	big := `{"title":"` + strings.Repeat("a", 2<<20) + `"}`
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/sessions", strings.NewReader(big))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Errorf("слишком большое тело: status = %d, want 413", resp.StatusCode)
	}
	raw, _ := io.ReadAll(resp.Body)
	var parsed map[string]any
	_ = json.Unmarshal(raw, &parsed)
	if !strings.Contains(fmt.Sprint(parsed["error"]), "request body is too large") {
		t.Errorf("error = %v, want web.error.tooLarge", parsed["error"])
	}
}

func TestMethodNotAllowedAllowAndSecurityHeaders(t *testing.T) {
	env := newTestEnv(t, "en", defaultScripts())
	srv := httptest.NewServer(NewServer(env.rt).Handler())
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q", got)
	}
	if got := resp.Header.Get("X-Frame-Options"); got != "DENY" {
		t.Errorf("X-Frame-Options = %q", got)
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
		t.Errorf("CSP = %q", csp)
	}

	session, _ := env.store.CreateSession("s", "orchestrator_smart", "")
	checks := []struct {
		method string
		path   string
		allow  string
	}{
		{http.MethodGet, "/api/sessions/" + session.ID + "/messages", "POST"},
		{http.MethodPut, "/api/sessions/" + session.ID + "/messages", "POST"},
		{http.MethodDelete, "/api/sessions/" + session.ID + "/messages", "POST"},
		{http.MethodPut, "/api/sessions", "GET, POST"},
		{http.MethodPut, "/api/sessions/" + session.ID, "GET, PATCH, DELETE"},
		{http.MethodPost, "/api/sessions/" + session.ID, "GET, PATCH, DELETE"},
		{http.MethodPost, "/api/health", "GET"},
		{http.MethodPut, "/api/settings", "GET, POST"},
		{http.MethodDelete, "/api/settings", "GET, POST"},
		{http.MethodPost, "/", "GET, HEAD"},
	}
	for _, c := range checks {
		resp, body := doJSON(t, c.method, srv.URL+c.path, nil)
		if resp.StatusCode != 405 || resp.Header.Get("Allow") != c.allow {
			t.Errorf("%s %s = %d Allow=%q (want 405/%q) body=%v", c.method, c.path, resp.StatusCode, resp.Header.Get("Allow"), c.allow, body)
		}
	}
}

func TestServeDefaultsHostToLoopback(t *testing.T) {
	t.Setenv("ARES_WEB_TOKEN", "")
	env := newTestEnv(t, "en", defaultScripts())
	env.rt.Config.Host = ""
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	urlCh := make(chan string, 1)
	done := make(chan error, 1)
	go func() {
		done <- Serve(ctx, env.rt, ListenOptions{Host: "", Port: 0, OnListen: func(u string) { urlCh <- u }})
	}()
	var baseURL string
	select {
	case baseURL = <-urlCh:
	case <-time.After(5 * time.Second):
		t.Fatal("сервер не стартовал вовремя")
	}
	if !strings.HasPrefix(baseURL, "http://127.0.0.1:") {
		t.Errorf("пустой host должен давать 127.0.0.1, получено %q", baseURL)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(8 * time.Second):
		t.Fatal("сервер не остановился")
	}
}

// blockingLLM ждёт освобождения канала или отмены контекста.
type blockingLLM struct {
	started  chan struct{}
	release  chan struct{}
	mu       sync.Mutex
	active   int
	maxActiv int
}

func (b *blockingLLM) Chat(ctx context.Context, _ []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	b.mu.Lock()
	b.active++
	if b.active > b.maxActiv {
		b.maxActiv = b.active
	}
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		b.active--
		b.mu.Unlock()
	}()
	select {
	case b.started <- struct{}{}:
	default:
	}
	select {
	case <-b.release:
		return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: "ok"}, FinishReason: "stop"}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func newBlockingEnv(t *testing.T, llmClient *blockingLLM) *app.Runtime {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("AI_API_KEY=\nARES_LANG=en\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{
		"AI_API_KEY":    "",
		"ARES_DATA_DIR": filepath.Join(t.TempDir(), "data"),
		// ARES_HOME изолирует каталог настроек от реального ~/.ares: тест не зависит от машины.
		"ARES_HOME":      filepath.Join(t.TempDir(), "ares-home"),
		"ARES_LANG":      "en",
		"ARES_MODEL":     "test-model",
		"ARES_BASE_URL":  "http://127.0.0.1:1",
		"ARES_MAX_STEPS": "10",
	}
	factory := func(role agent.RoleName, model string) agent.LlmLike { return llmClient }
	rt, err := app.New(app.Options{RootDir: root, Workspace: t.TempDir(), Env: env, LLMFactory: factory})
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	return rt
}

func TestParallelTurnsOnSameSessionAreSerialized(t *testing.T) {
	llmClient := &blockingLLM{started: make(chan struct{}, 10), release: make(chan struct{})}
	rt := newBlockingEnv(t, llmClient)
	server := NewServer(rt)
	srv := httptest.NewServer(server.Handler())
	defer srv.Close()
	session, err := rt.Storage.CreateSession("s", rt.Primary, "")
	if err != nil {
		t.Fatal(err)
	}

	send := func(text string, resCh chan int) {
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/sessions/"+session.ID+"/messages", strings.NewReader(`{"text":"`+text+`"}`))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			resCh <- -1
			return
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		resCh <- resp.StatusCode
	}
	res1 := make(chan int, 1)
	go send("one", res1)
	select {
	case <-llmClient.started:
	case <-time.After(5 * time.Second):
		t.Fatal("первый ход не начался")
	}
	res2 := make(chan int, 1)
	go send("two", res2)
	time.Sleep(150 * time.Millisecond)
	llmClient.mu.Lock()
	active := llmClient.active
	llmClient.mu.Unlock()
	if active != 1 {
		t.Errorf("параллельные ходы не сериализованы: active=%d", active)
	}
	close(llmClient.release)
	for i := 0; i < 2; i++ {
		select {
		case code := <-res1:
			if code != 200 {
				t.Errorf("ход 1: status=%d", code)
			}
			res1 = nil
		case code := <-res2:
			if code != 200 {
				t.Errorf("ход 2: status=%d", code)
			}
			res2 = nil
		case <-time.After(8 * time.Second):
			t.Fatal("ходы не завершились")
		}
	}
	if llmClient.maxActiv > 1 {
		t.Errorf("максимум одновременных LLM-вызовов = %d, want 1", llmClient.maxActiv)
	}
	messages, _ := rt.Storage.GetMessages(session.ID)
	if len(messages) != 4 {
		t.Errorf("ожидались 4 сообщения (2 хода), получено %d", len(messages))
	}
	server.mu.Lock()
	_, leaked := server.turnLocks[session.ID]
	server.mu.Unlock()
	if leaked {
		t.Error("turnLocks должен очищаться после ходов")
	}
}

func TestCanceledRequestCreatesNothingAndTurnRespectsCancel(t *testing.T) {
	llmClient := &blockingLLM{started: make(chan struct{}, 10), release: make(chan struct{})}
	rt := newBlockingEnv(t, llmClient)
	handler := NewServer(rt).Handler()
	session, err := rt.Storage.CreateSession("s", rt.Primary, "")
	if err != nil {
		t.Fatal(err)
	}

	// Контекст отменён ещё до входа в обработчик: ничего не создаётся.
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	req := loopbackRequest(http.MethodPost, "/api/sessions/"+session.ID+"/messages", strings.NewReader(`{"text":"hello"}`))
	req = req.WithContext(canceled)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("отменённый до старта запрос: status=%d", rec.Code)
	}
	if messages, _ := rt.Storage.GetMessages(session.ID); len(messages) != 0 {
		t.Errorf("отменённый запрос создал сообщения: %v", messages)
	}
	if task, _, _ := rt.Storage.TaskForSession(session.ID); task != nil {
		t.Errorf("отменённый запрос создал задачу: %+v", task)
	}

	// Отмена во время хода: LLM-вызов отменяется, сервер жив.
	ctx, cancelTurn := context.WithCancel(context.Background())
	req2 := loopbackRequest(http.MethodPost, "/api/sessions/"+session.ID+"/messages", strings.NewReader(`{"text":"hello"}`)).WithContext(ctx)
	rec2 := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		handler.ServeHTTP(rec2, req2)
		close(done)
	}()
	select {
	case <-llmClient.started:
	case <-time.After(5 * time.Second):
		t.Fatal("ход не начался")
	}
	cancelTurn()
	select {
	case <-done:
	case <-time.After(8 * time.Second):
		t.Fatal("обработчик не завершился после отмены")
	}
	messages, _ := rt.Storage.GetMessages(session.ID)
	assistant := 0
	for _, m := range messages {
		if m.Role == "assistant" {
			assistant++
		}
	}
	if assistant != 0 {
		t.Errorf("отменённый ход сохранил ответ ассистента: %d", assistant)
	}
	// Сервер обслуживает новые запросы (turnLocks очищен, блокировка отпущена).
	healthReq := loopbackRequest(http.MethodGet, "/api/health", nil)
	healthRec := httptest.NewRecorder()
	handler.ServeHTTP(healthRec, healthReq)
	if healthRec.Code != http.StatusOK {
		t.Errorf("health после отмены: %d", healthRec.Code)
	}
}

func TestServeOnEphemeralPortAndShutdown(t *testing.T) {
	t.Setenv("ARES_WEB_TOKEN", "")
	env := newTestEnv(t, "en", defaultScripts())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	urlCh := make(chan string, 1)
	var out bytes.Buffer
	done := make(chan error, 1)
	go func() {
		done <- Serve(ctx, env.rt, ListenOptions{Host: "127.0.0.1", Port: 0, Out: &out, OnListen: func(u string) { urlCh <- u }})
	}()
	var baseURL string
	select {
	case baseURL = <-urlCh:
	case <-time.After(5 * time.Second):
		t.Fatal("сервер не стартовал вовремя")
	}
	if !strings.HasPrefix(baseURL, "http://127.0.0.1:") {
		t.Errorf("baseURL = %q", baseURL)
	}
	resp, err := http.Get(baseURL + "/api/health")
	if err != nil {
		t.Fatalf("GET health: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), `"ok":true`) {
		t.Errorf("health = %d %s", resp.StatusCode, body)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Serve вернул ошибку при остановке: %v", err)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("сервер не остановился по отмене контекста")
	}
	if !strings.Contains(out.String(), baseURL) || !strings.Contains(out.String(), "stopped") {
		t.Errorf("вывод Serve = %q", out.String())
	}
}

// ---------------------------------------------------------------- безопасность периметра web

func TestIsLoopbackBindHost(t *testing.T) {
	cases := map[string]bool{
		"":            true,
		"127.0.0.1":   true,
		"127.0.0.2":   true,
		"localhost":   true,
		"LOCALHOST ":  true,
		"::1":         true,
		"[::1]":       true,
		"0.0.0.0":     false,
		"::":          false,
		"192.168.1.5": false,
		"evil.com":    false,
	}
	for host, want := range cases {
		if got := isLoopbackBindHost(host); got != want {
			t.Errorf("isLoopbackBindHost(%q) = %v, want %v", host, got, want)
		}
	}
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestResolveWebToken(t *testing.T) {
	if tok, err := resolveWebToken(true, "", failingReader{}); tok != "" || err != nil {
		t.Errorf("loopback без env: tok=%q err=%v", tok, err)
	}
	if tok, err := resolveWebToken(true, " MYTOK ", failingReader{}); tok != "MYTOK" || err != nil {
		t.Errorf("loopback с env: tok=%q err=%v", tok, err)
	}
	tok1, err := resolveWebToken(false, "", bytes.NewReader(bytes.Repeat([]byte{1}, 32)))
	if err != nil || len(tok1) != 64 {
		t.Fatalf("non-loopback генерация: tok=%q err=%v", tok1, err)
	}
	tok2, err := resolveWebToken(false, "", bytes.NewReader(bytes.Repeat([]byte{2}, 32)))
	if err != nil || len(tok2) != 64 || tok2 == tok1 {
		t.Fatalf("два вызова должны давать разные токены: %q %q err=%v", tok1, tok2, err)
	}
	for _, c := range tok1 {
		if !strings.ContainsRune("0123456789abcdef", c) {
			t.Fatalf("токен не hex: %q", tok1)
		}
	}
	if tok, err := resolveWebToken(false, "ENVTOK", failingReader{}); tok != "ENVTOK" || err != nil {
		t.Errorf("non-loopback с env: tok=%q err=%v", tok, err)
	}
	if _, err := resolveWebToken(false, "", failingReader{}); err == nil {
		t.Error("ошибка генерации должна возвращаться при сбое rand")
	}
}

func TestWebSecurityHostDNSRebinding(t *testing.T) {
	t.Setenv("ARES_WEB_TOKEN", "")
	env := newTestEnv(t, "en", defaultScripts())
	h := NewServer(env.rt).Handler()
	do := func(method, path, host string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		r.Host = host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}
	for _, host := range []string{"", ".", "..", "evil.com", "evil.com.", "evil.com:5887", "127.0.0.1.evil.com", "localhost.evil.com"} {
		for _, path := range []string{"/api/health", "/"} {
			if rec := do(http.MethodGet, path, host); rec.Code != http.StatusForbidden {
				t.Errorf("Host %q %s = %d, want 403 (%s)", host, path, rec.Code, rec.Body.String())
			}
		}
	}
	for _, host := range []string{"127.0.0.1", "127.0.0.1:5887", "localhost:5887", "localhost.:5887", "[::1]:5887"} {
		if rec := do(http.MethodGet, "/api/health", host); rec.Code != http.StatusOK {
			t.Errorf("loopback Host %q = %d, want 200 (%s)", host, rec.Code, rec.Body.String())
		}
	}
}

func TestTokenURLDisplayHost(t *testing.T) {
	cases := []struct{ baseURL, bindHost, want string }{
		{"http://0.0.0.0:5887", "0.0.0.0", "http://127.0.0.1:5887/?token=tok"},
		{"http://[::]:5887", "::", "http://127.0.0.1:5887/?token=tok"},
		{"http://[::]:5887", "[::]", "http://127.0.0.1:5887/?token=tok"},
		{"http://192.168.1.5:5887", "192.168.1.5", "http://192.168.1.5:5887/?token=tok"},
		{"http://[2001:db8::1]:5887", "2001:db8::1", "http://[2001:db8::1]:5887/?token=tok"},
		{"http://[::1]:5887", "[::1]", "http://[::1]:5887/?token=tok"},
	}
	for _, c := range cases {
		if got := tokenURL(c.baseURL, c.bindHost, "tok"); got != c.want {
			t.Errorf("tokenURL(%q, %q) = %q, want %q", c.baseURL, c.bindHost, got, c.want)
		}
	}
	// Токен экранируется в query (URLSearchParams декодирует %XX и + как пробел).
	got := tokenURL("http://192.168.1.5:5887", "192.168.1.5", "tok&x=1#frag")
	want := "http://192.168.1.5:5887/?token=tok%26x%3D1%23frag"
	if got != want {
		t.Errorf("tokenURL с токеном-спецсимволами = %q, want %q", got, want)
	}
	if strings.Contains(got, "&x=1") {
		t.Errorf("сырой &x=1 попал в URL: %q", got)
	}
}

func TestWebSecurityOriginCSRF(t *testing.T) {
	t.Setenv("ARES_WEB_TOKEN", "")
	env := newTestEnv(t, "en", defaultScripts())
	h := NewServer(env.rt).Handler()
	do := func(method, path, host, origin, body string) *httptest.ResponseRecorder {
		var rdr io.Reader
		if body != "" {
			rdr = strings.NewReader(body)
		}
		r := httptest.NewRequest(method, path, rdr)
		r.Host = host
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}
	for _, m := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/sessions", `{"title":"csrf"}`},
		{http.MethodGet, "/api/sessions", ""},
	} {
		for _, origin := range []string{"https://evil.example", "null", "http://127.0.0.1:5888", "http://localhost:5887"} {
			if rec := do(m.method, m.path, "127.0.0.1:5887", origin, m.body); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s Origin %q = %d, want 403 (%s)", m.method, m.path, origin, rec.Code, rec.Body.String())
			}
		}
	}
	// Совпадающий Origin (same-origin SPA) проходит.
	if rec := do(http.MethodPost, "/api/sessions", "127.0.0.1:5887", "http://127.0.0.1:5887", `{"title":"ok"}`); rec.Code != http.StatusCreated {
		t.Errorf("POST с совпадающим Origin = %d, want 201 (%s)", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodGet, "/api/sessions", "127.0.0.1:5887", "http://127.0.0.1:5887", ""); rec.Code != http.StatusOK {
		t.Errorf("GET с совпадающим Origin = %d, want 200", rec.Code)
	}
	// Без Origin (curl) с loopback Host проходит.
	if rec := do(http.MethodGet, "/api/sessions", "127.0.0.1:5887", "", ""); rec.Code != http.StatusOK {
		t.Errorf("GET без Origin = %d, want 200", rec.Code)
	}
}

func TestWebSecurityTokenOnAPI(t *testing.T) {
	t.Setenv("ARES_WEB_TOKEN", "")
	env := newTestEnv(t, "en", defaultScripts())
	session, err := env.store.CreateSession("s", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(env.rt)
	srv.bindLoopback = false
	srv.token = "tok-secret-123"
	h := srv.Handler()
	do := func(method, path, body, origin, auth string) *httptest.ResponseRecorder {
		var rdr io.Reader
		if body != "" {
			rdr = strings.NewReader(body)
		}
		r := httptest.NewRequest(method, path, rdr)
		r.Host = "192.168.1.10:5887"
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if auth != "" {
			r.Header.Set("Authorization", auth)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}

	// /api/* без токена и с неверным токеном → 401 + WWW-Authenticate: Bearer.
	rec := do(http.MethodGet, "/api/health", "", "", "")
	if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") != "Bearer" {
		t.Errorf("health без токена: %d WWW-Authenticate=%q", rec.Code, rec.Header().Get("WWW-Authenticate"))
	}
	if rec := do(http.MethodGet, "/api/health", "", "", "Bearer wrong"); rec.Code != http.StatusUnauthorized {
		t.Errorf("health с неверным токеном = %d, want 401", rec.Code)
	}
	if rec := do(http.MethodGet, "/api/health", "", "", "Bearer tok-secret-123"); rec.Code != http.StatusOK {
		t.Errorf("health с верным токеном = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}

	// Сообщение без токена → 401, ход не запускается.
	if rec := do(http.MethodPost, "/api/sessions/"+session.ID+"/messages", `{"text":"hi"}`, "", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("messages без токена = %d, want 401", rec.Code)
	}
	if *env.calls != 0 {
		t.Errorf("LLM-вызовов после 401 = %d, want 0", *env.calls)
	}
	if msgs, _ := env.store.GetMessages(session.ID); len(msgs) != 0 {
		t.Errorf("сообщения созданы без токена: %v", msgs)
	}
	// С токеном ход выполняется.
	if rec := do(http.MethodPost, "/api/sessions/"+session.ID+"/messages", `{"text":"hi"}`, "", "Bearer tok-secret-123"); rec.Code != http.StatusOK {
		t.Errorf("messages с токеном = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	if *env.calls == 0 {
		t.Error("LLM-вызовов с токеном = 0, ход не выполнен")
	}

	// Статика открыта без токена.
	for _, path := range []string{"/", "/app.js", "/style.css"} {
		if rec := do(http.MethodGet, path, "", "", ""); rec.Code != http.StatusOK {
			t.Errorf("статика %s без токена = %d, want 200", path, rec.Code)
		}
	}
	// Чужой Origin отклоняется независимо от верного токена.
	if rec := do(http.MethodGet, "/api/health", "", "https://evil.example", "Bearer tok-secret-123"); rec.Code != http.StatusForbidden {
		t.Errorf("чужой Origin + верный токен = %d, want 403", rec.Code)
	}
}
