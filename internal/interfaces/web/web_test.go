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
		"AI_API_KEY":     "",
		"ARES_DATA_DIR":  dataDir,
		"ARES_LANG":      lang,
		"ARES_MODEL":     "test-model",
		"ARES_BASE_URL":  "http://127.0.0.1:1",
		"ARES_MAX_STEPS": "10",
	}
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
	rt, err := app.New(app.Options{RootDir: root, Workspace: ws, Env: env, LLMFactory: factory})
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	return &testEnv{rt: rt, root: root, dataDir: dataDir, ws: ws, store: rt.Storage, calls: &calls}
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
