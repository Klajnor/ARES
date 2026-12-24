package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/config"
	"ares/internal/storage"
)

// setupAutomationTest изолирует корень, ARES_HOME и окружение для запусков run/rpc.
func setupAutomationTest(t *testing.T) (root, settingsDir, dataDir string) {
	t.Helper()
	root = t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	settingsDir = isolateSettings(t)
	if err := os.MkdirAll(settingsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(settingsDir, ".env"), []byte("AI_API_KEY=\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dataDir = filepath.Join(t.TempDir(), "data")
	t.Setenv("ARES_DATA_DIR", dataDir)
	t.Setenv("ARES_LANG", "")
	t.Setenv("ARES_ROLES_FILE", "")
	t.Setenv("ARES_GITHUB_REPO", "")
	t.Setenv("ARES_UPSTREAM_REPO", "")
	t.Setenv("ARES_WORKSPACE", "")
	t.Setenv("AI_API_KEY", "")
	t.Setenv("ARES_PROVIDER", "openai")
	t.Setenv("ARES_REASONING_EFFORT", "")
	t.Setenv("ARES_MAX_TOKENS", "")
	return root, settingsDir, dataDir
}

func startFakeLLM(t *testing.T, answer string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		payload, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{{
				"message":       map[string]any{"role": "assistant", "content": answer},
				"finish_reason": "stop",
			}},
			"usage": map[string]any{"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2},
		})
		_, _ = w.Write(payload)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("ARES_BASE_URL", srv.URL)
	t.Setenv("ARES_MODEL", "test-model")
	return srv
}

func parseJSONLines(t *testing.T, out string) []map[string]any {
	t.Helper()
	if out == "" {
		t.Fatal("stdout пуст")
	}
	if !strings.HasSuffix(out, "\n") {
		t.Errorf("stdout не заканчивается LF: %q", out)
	}
	var records []map[string]any
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("строка stdout не является JSON-объектом: %q: %v", line, err)
		}
		records = append(records, rec)
	}
	return records
}

func TestRunJSONModeStreamsHeaderAndEvents(t *testing.T) {
	_, _, dataDir := setupAutomationTest(t)
	startFakeLLM(t, "json task done")

	var code int
	out := captureStdout(t, func() {
		code = Run([]string{"run", "--mode", "json", "hello json task"})
	})
	if code != 0 {
		t.Fatalf("run --mode json exit = %d", code)
	}
	records := parseJSONLines(t, out)
	if len(records) < 3 {
		t.Fatalf("слишком мало записей: %d\n%s", len(records), out)
	}
	header := records[0]
	if header["type"] != "session" || header["id"] == "" || header["role"] != "orchestrator" || header["timestamp"] == "" {
		t.Fatalf("первая строка не заголовок сессии: %#v", header)
	}
	session, err := storage.New(dataDir).GetSession(header["id"].(string))
	if err != nil || session == nil || session.CreatedAt != header["timestamp"] || session.Title != header["title"] {
		t.Fatalf("заголовок не совпадает с сессией: %#v / %+v / %v", header, session, err)
	}
	sawText, sawDone := false, false
	for _, rec := range records[1:] {
		if rec["type"] == "session" {
			t.Errorf("повторный заголовок сессии: %#v", rec)
		}
		if rec["type"] == "assistant_text" && rec["text"] == "json task done" && rec["role"] == "orchestrator" {
			sawText = true
		}
		if rec["type"] == "done" && rec["stop_reason"] == "final" {
			sawDone = true
		}
	}
	if !sawText || !sawDone {
		t.Errorf("нет ожидаемых событий assistant_text/done:\n%s", out)
	}
	// баннер и сводка usage не должны попадать в stdout
	for _, unwanted := range []string{"ARES ·", "Usage summary", "Итог:"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("stdout JSON-режима содержит %q:\n%s", unwanted, out)
		}
	}

	// --mode=json также принимается
	var code2 int
	out2 := captureStdout(t, func() {
		code2 = Run([]string{"run", "--mode=json", "second json task"})
	})
	if code2 != 0 {
		t.Fatalf("run --mode=json exit = %d", code2)
	}
	recs2 := parseJSONLines(t, out2)
	if recs2[0]["type"] != "session" || recs2[0]["id"] == header["id"] {
		t.Errorf("вторая JSON-сессия: %#v", recs2[0])
	}
}

func TestRunJSONModeUnknownModeRejected(t *testing.T) {
	setupAutomationTest(t)
	for _, args := range [][]string{
		{"run", "--mode", "bogus", "task"},
		{"run", "--mode=bogus", "task"},
		{"run", "--mode=", "task"},
	} {
		code := 0
		out := captureStdout(t, func() { code = Run(args) })
		if code != 1 {
			t.Errorf("%v: exit = %d, ожидалось 1", args, code)
		}
		if out != "" {
			t.Errorf("%v: stdout должен быть пуст: %q", args, out)
		}
	}
	// --mode text — явное значение по умолчанию: заголовка JSON нет
	startFakeLLM(t, "text answer")
	var code int
	out := captureStdout(t, func() {
		code = Run([]string{"run", "--mode", "text", "text task"})
	})
	if code != 0 {
		t.Fatalf("run --mode text exit = %d", code)
	}
	if strings.HasPrefix(out, "{") || strings.Contains(out, `"type":"session"`) {
		t.Errorf("text-режим не должен выдавать JSONL: %s", out)
	}
}

func TestRunModeLastFlagWins(t *testing.T) {
	setupAutomationTest(t)
	startFakeLLM(t, "mode answer")

	// последний --mode text отменяет более ранний --mode json → обычный text-режим
	var code int
	out := captureStdout(t, func() {
		code = Run([]string{"run", "--mode", "json", "--mode", "text", "first task"})
	})
	if code != 0 {
		t.Fatalf("json → text: exit = %d", code)
	}
	if strings.HasPrefix(out, "{") || strings.Contains(out, `"type":"session"`) {
		t.Errorf("json → text: ожидался text-режим, получен JSONL: %s", out)
	}

	// последний неизвестный --mode → ошибка в stderr, stdout пуст (никаких JSON-записей)
	code = 0
	out = captureStdout(t, func() {
		code = Run([]string{"run", "--mode", "json", "--mode", "bogus", "second task"})
	})
	if code != 1 {
		t.Errorf("json → bogus: exit = %d, ожидалось 1", code)
	}
	if out != "" {
		t.Errorf("json → bogus: stdout должен быть пуст: %q", out)
	}

	// последний --mode json включает JSON-режим, даже если раньше был text
	code = 0
	out = captureStdout(t, func() {
		code = Run([]string{"run", "--mode", "text", "--mode=json", "third task"})
	})
	if code != 0 {
		t.Fatalf("text → json: exit = %d", code)
	}
	recs := parseJSONLines(t, out)
	if recs[0]["type"] != "session" {
		t.Errorf("text → json: первая строка не заголовок сессии: %#v", recs[0])
	}
}

func TestRunJSONModeErrorEvent(t *testing.T) {
	setupAutomationTest(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":{"message":"boom"}}`, http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("ARES_BASE_URL", srv.URL)
	t.Setenv("ARES_MODEL", "test-model")

	var code int
	out := captureStdout(t, func() {
		code = Run([]string{"run", "--mode", "json", "failing task"})
	})
	if code != 1 {
		t.Fatalf("exit = %d, ожидалось 1", code)
	}
	records := parseJSONLines(t, out)
	if records[0]["type"] != "session" {
		t.Fatalf("первая строка не заголовок: %#v", records[0])
	}
	// Единая схема ошибки (как у agent.AgentEvent) и без дубля: ровно одна error-запись.
	errorCount := 0
	for _, rec := range records[1:] {
		if rec["type"] != "error" {
			continue
		}
		errorCount++
		if msg, _ := rec["message"].(string); msg == "" {
			t.Errorf("message пуст: %#v", rec)
		}
		if rec["role"] != "orchestrator" {
			t.Errorf("role = %v: %#v", rec["role"], rec)
		}
		if _, hasErr := rec["error"]; hasErr {
			t.Errorf("старая схема error не должна использоваться: %#v", rec)
		}
	}
	if errorCount != 1 {
		t.Errorf("error-записей = %d, ожидалась 1:\n%s", errorCount, out)
	}
	if records[len(records)-1]["type"] != "error" {
		t.Errorf("последняя строка не error:\n%s", out)
	}
}

func TestRunJSONModeEarlyErrorsEmitErrorRecord(t *testing.T) {
	_, settingsDir, _ := setupAutomationTest(t)
	// Задача отсутствует (при --mode json ошибка должна попасть в stdout одной JSON-строкой).
	code := 0
	out := captureStdout(t, func() { code = Run([]string{"run", "--mode", "json"}) })
	if code != 1 {
		t.Fatalf("пустая задача: exit = %d", code)
	}
	recs := parseJSONLines(t, out)
	if len(recs) != 1 || recs[0]["type"] != "error" || recs[0]["message"] == "" {
		t.Errorf("пустая задача: ожидалась одна error-запись: %#v", recs)
	}

	// Несуществующая сессия (ошибка PrepareRun после сборки рантайма).
	code = 0
	out = captureStdout(t, func() {
		code = Run([]string{"run", "--mode", "json", "--session", "missing-session", "task"})
	})
	if code != 1 {
		t.Fatalf("--session missing: exit = %d", code)
	}
	recs = parseJSONLines(t, out)
	if len(recs) != 1 || recs[0]["type"] != "error" || recs[0]["message"] == "" {
		t.Errorf("--session missing: ожидалась одна error-запись: %#v", recs)
	}
	if role, ok := recs[0]["role"]; !ok || role != "orchestrator" {
		t.Errorf("--session missing: role = %v (%v)", role, ok)
	}

	// Несуществующий --task-file.
	code = 0
	out = captureStdout(t, func() {
		code = Run([]string{"run", "--mode", "json", "--task-file", filepath.Join(t.TempDir(), "nope.txt")})
	})
	if code != 1 {
		t.Fatalf("--task-file missing: exit = %d", code)
	}
	recs = parseJSONLines(t, out)
	if len(recs) != 1 || recs[0]["type"] != "error" || recs[0]["message"] == "" {
		t.Errorf("--task-file missing: ожидалась одна error-запись: %#v", recs)
	}

	// Пустые настройки (нет строк в базе и пустой legacy .env) → ошибка EnsureConfigured.
	if err := os.Remove(config.SettingsDBPath(settingsDir)); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(settingsDir, ".env"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	code = 0
	out = captureStdout(t, func() {
		code = Run([]string{"run", "--mode", "json", "task without env"})
	})
	if code != 1 {
		t.Fatalf("пустой .env: exit = %d", code)
	}
	recs = parseJSONLines(t, out)
	if len(recs) != 1 || recs[0]["type"] != "error" || recs[0]["message"] == "" {
		t.Errorf("пустой .env: ожидалась одна error-запись: %#v", recs)
	}
}

func TestRunJSONModeSessionReuse(t *testing.T) {
	_, _, dataDir := setupAutomationTest(t)
	startFakeLLM(t, "reuse answer")

	var code int
	out1 := captureStdout(t, func() {
		code = Run([]string{"run", "--mode", "json", "first task"})
	})
	if code != 0 {
		t.Fatalf("первый запуск exit = %d", code)
	}
	h1 := parseJSONLines(t, out1)[0]
	sessionID, _ := h1["id"].(string)
	if sessionID == "" {
		t.Fatalf("нет id сессии: %#v", h1)
	}

	var code2 int
	out2 := captureStdout(t, func() {
		code2 = Run([]string{"run", "--mode", "json", "--session", sessionID, "follow-up"})
	})
	if code2 != 0 {
		t.Fatalf("--session запуск exit = %d", code2)
	}
	recs2 := parseJSONLines(t, out2)
	h2 := recs2[0]
	if h2["type"] != "session" || h2["id"] != sessionID || h2["timestamp"] != h1["timestamp"] || h2["title"] != h1["title"] {
		t.Errorf("заголовок --session = %#v, ожидалась та же сессия %#v", h2, h1)
	}
	tasks, err := storage.New(dataDir).ListTasks()
	if err != nil || len(tasks) != 1 {
		t.Errorf("--session не должен создавать новую задачу: tasks=%+v, %v", tasks, err)
	}
}

func TestRunJSONModeMaxStepsExit2(t *testing.T) {
	_, _, _ = setupAutomationTest(t)
	t.Setenv("ARES_MAX_STEPS", "1")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"","tool_calls":[{"id":"call_1","type":"function","function":{"name":"no_such_tool","arguments":"{}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("ARES_BASE_URL", srv.URL)
	t.Setenv("ARES_MODEL", "test-model")

	var code int
	out := captureStdout(t, func() {
		code = Run([]string{"run", "--mode", "json", "endless tools"})
	})
	if code != 2 {
		t.Fatalf("exit = %d, ожидалось 2 (StopMaxSteps)\n%s", code, out)
	}
	recs := parseJSONLines(t, out)
	if recs[0]["type"] != "session" {
		t.Fatalf("первая строка не заголовок: %#v", recs[0])
	}
	last := recs[len(recs)-1]
	if last["type"] != "done" || last["stop_reason"] != "max_steps" {
		t.Errorf("последняя строка не done/max_steps: %#v\n%s", last, out)
	}
}
