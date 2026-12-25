package web

import (
	"bytes"
	"context"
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
	"ares/internal/knowledge"
	"ares/internal/llm"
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
	rt, err := app.New(app.Options{RootDir: root, Workspace: ws, Env: env, LLMFactory: factory})
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	return &testEnv{rt: rt, root: root, dataDir: dataDir, ws: ws, store: rt.Storage}
}

func defaultScripts() map[agent.RoleName][]fakeStep {
	return map[agent.RoleName][]fakeStep{
		agent.RoleOrchestrator: {
			{calls: []fakeCall{{name: "delegate", args: map[string]any{"agent": "worker", "description": "work", "prompt": "do the work"}}}},
			{text: "final answer"},
			{text: "second answer"},
		},
		agent.RoleWorker: {{text: "worker done"}},
	}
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
	for _, marker := range []string{`id="session-search"`, `aria-label="Search sessions"`, `id="chat-actions"`, `id="chat-meta"`, `id="rename-session"`, `id="delete-session"`, `id="chat-header-text"`} {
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
		if path == "/app.js" && strings.Count(string(data), "endStreaming(role)") < 3 {
			t.Error("app.js должен сбрасывать streaming на tool_start/tool_result/error")
		}
		if path == "/app.js" {
			for _, marker := range []string{
				`method: "PATCH"`, `?q=`, "rename-session", "delete-session",
				"window.prompt", "window.confirm", "Переименовать", "Поиск по сессиям", "Удалить",
				"noSearchResults", "No sessions match the search.", "Нет сессий по запросу.",
				"aria-label", "rename-session\").disabled", "delete-session\").disabled",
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

	session, err := env.store.CreateSession("old title", "orchestrator", "")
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
	ruSess, _ := ruEnv.store.CreateSession("s", "orchestrator", "")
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
	s1, err := store.CreateSession("Alpha Task", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	s2, err := store.CreateSession("beta", "orchestrator", "")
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
	if session["title"] != "My chat" || session["role"] != "orchestrator" {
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
			if ev["role"] == "orchestrator" && ev["text"] == "final answer" {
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
			if ev["role"] == "orchestrator" && ev["stop_reason"] == "final" {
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

	// usage записан: 2 вызова orchestrator в родительской сессии, 1 worker — в дочерней;
	// агрегат по дереву сессий видит все 3 вызова.
	usage, _ := env.store.GetUsage(id)
	if len(usage) != 2 {
		t.Errorf("usage записей родителя = %d: %+v", len(usage), usage)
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
			if ev["role"] != "orchestrator" {
				t.Errorf("роль assistant_delta = %v", ev["role"])
			}
			deltas = append(deltas, fmt.Sprint(ev["text"]))
			lastDeltaIdx = i
		case "assistant_text":
			if ev["role"] == "orchestrator" && ev["text"] == "Hello" {
				textIdx = i
			}
		case "done":
			if ev["role"] == "orchestrator" {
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
			if ev["role"] == "orchestrator" && ev["name"] == "workspace_list" && toolStart < 0 {
				toolStart = i
			}
		case "tool_result":
			if ev["role"] == "orchestrator" && ev["name"] == "workspace_list" && toolResult < 0 {
				toolResult = i
			}
		case "done":
			if ev["role"] == "orchestrator" {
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
	sess, _ := env.store.CreateSessionWithTask("s", "orchestrator", "", task.ID)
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
	s1, err := store.CreateSession("alpha", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	s2, err := store.CreateSession("beta", "orchestrator", "")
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

	session, _ := env.store.CreateSession("s", "orchestrator", "")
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
	req := httptest.NewRequest(http.MethodPost, "/api/sessions/"+session.ID+"/messages", strings.NewReader(`{"text":"hello"}`))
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
	req2 := httptest.NewRequest(http.MethodPost, "/api/sessions/"+session.ID+"/messages", strings.NewReader(`{"text":"hello"}`)).WithContext(ctx)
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
	healthReq := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	healthRec := httptest.NewRecorder()
	handler.ServeHTTP(healthRec, healthReq)
	if healthRec.Code != http.StatusOK {
		t.Errorf("health после отмены: %d", healthRec.Code)
	}
}

func TestServeOnEphemeralPortAndShutdown(t *testing.T) {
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
