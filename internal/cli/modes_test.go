package cli

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/config"
	"ares/internal/i18n"
	"ares/internal/storage"
)

// tr — локализованная строка для проверок в тестах (имя t занято *testing.T).
func tr(key string, args ...any) string {
	return i18n.T(i18n.Lang(), key, args...)
}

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
	t.Setenv("ARES_AGENTS_FILE", "")
	t.Setenv("ARES_GITHUB_REPO", "")
	t.Setenv("ARES_UPSTREAM_REPO", "")
	t.Setenv("ARES_WORKSPACE", "")
	t.Setenv("AI_API_KEY", "")
	t.Setenv("ARES_PROVIDER", "openai")
	t.Setenv("ARES_REASONING_EFFORT", "")
	t.Setenv("ARES_MAX_TOKENS", "")
	t.Setenv("ARES_SCOPED_MODELS", "")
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
	t.Setenv("ARES_MODEL_CONTEXT_DETECT", "0") // изоляция от GET <base>/models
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

func TestBuildRuntimePrintsMCPWarningsToStderr(t *testing.T) {
	_, settingsDir, _ := setupAutomationTest(t)
	if err := os.WriteFile(filepath.Join(settingsDir, "mcp.json"), []byte(`{"servers":{`), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr strings.Builder
	rt, _, err := buildRuntime("", settingsDir, runtimeParams{Stdout: &stdout, Stderr: &stderr})
	if err != nil {
		t.Fatalf("buildRuntime: %v", err)
	}
	defer rt.Close()
	if rt.MCP != nil {
		t.Error("rt.MCP != nil on bad mcp.json")
	}
	if !strings.Contains(stderr.String(), "MCP") {
		t.Fatalf("stderr = %q, want MCP warning", stderr.String())
	}
	if strings.Contains(stdout.String(), "MCP") {
		t.Fatalf("stdout = %q, warning must not leak to stdout", stdout.String())
	}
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
	if header["type"] != "session" || header["id"] == "" || header["role"] != "orchestrator_smart" || header["timestamp"] == "" {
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
		if rec["type"] == "assistant_text" && rec["text"] == "json task done" && rec["role"] == "orchestrator_smart" {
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
		if rec["role"] != "orchestrator_smart" {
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
	if role, ok := recs[0]["role"]; !ok || role != "orchestrator_smart" {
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

	// Пустые настройки (нет строк в базе и пустой legacy .env) больше не ошибка:
	// подключение провайдера необязательно, подсказка уходит в stderr, а в stdout
	// остаётся только JSON. Ошибка (если есть) приходит от LLM-вызова, а не от настроек.
	if err := os.Remove(config.SettingsDBPath(settingsDir)); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(settingsDir, ".env"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	startFakeLLM(t, "answer without key")
	code = 0
	out = captureStdout(t, func() {
		code = Run([]string{"run", "--mode", "json", "task without env"})
	})
	recs = parseJSONLines(t, out) // stdout — только JSON, без текста подсказки
	if code != 0 {
		if n := len(recs); n == 0 || recs[n-1]["type"] != "error" || recs[n-1]["message"] == "" {
			t.Errorf("пустой .env: ошибка должна прийти от LLM-вызова error-записью: %#v", recs)
		}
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

// filesUnder возвращает все обычные файлы под каталогом (отсутствующий каталог — пусто).
func filesUnder(t *testing.T, dir string) []string {
	t.Helper()
	files := []string{}
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if !d.IsDir() {
			files = append(files, path)
		}
		return nil
	})
	return files
}

func TestRunContinueFlag(t *testing.T) {
	_, _, dataDir := setupAutomationTest(t)
	startFakeLLM(t, "continued answer")
	store := storage.New(dataDir)

	// Нет сессий — ошибка exit 1, stdout пуст.
	code := 0
	out := captureStdout(t, func() { code = Run([]string{"run", "--continue", "task"}) })
	if code != 1 {
		t.Fatalf("--continue без сессий exit = %d, ожидалось 1", code)
	}
	if out != "" {
		t.Errorf("stdout при ошибке должен быть пуст: %q", out)
	}

	// Первая сессия основной роли.
	code = 0
	out = captureStdout(t, func() {
		code = Run([]string{"run", "--mode", "json", "first task"})
	})
	if code != 0 {
		t.Fatalf("первый запуск exit = %d", code)
	}
	firstHeader := parseJSONLines(t, out)[0]
	firstID, _ := firstHeader["id"].(string)
	if firstID == "" {
		t.Fatalf("нет id первой сессии: %#v", firstHeader)
	}
	// Более новая сессия другой роли не должна выбираться для --continue.
	if _, err := store.CreateSession("Worker session", "worker", ""); err != nil {
		t.Fatal(err)
	}

	// --continue продолжает сессию основной роли (та же id/заголовок/задача).
	code = 0
	out = captureStdout(t, func() {
		code = Run([]string{"run", "--mode=json", "--continue", "follow-up question"})
	})
	if code != 0 {
		t.Fatalf("--continue exit = %d", code)
	}
	recs := parseJSONLines(t, out)
	h := recs[0]
	if h["type"] != "session" || h["id"] != firstID || h["timestamp"] != firstHeader["timestamp"] || h["title"] != firstHeader["title"] {
		t.Errorf("--continue header = %#v, want session %#v", h, firstHeader)
	}
	tasks, err := store.ListTasks()
	if err != nil || len(tasks) != 1 {
		t.Errorf("--continue не должен создавать новую задачу: tasks=%+v, %v", tasks, err)
	}
	sawText := false
	for _, rec := range recs[1:] {
		if rec["type"] == "assistant_text" && rec["text"] == "continued answer" {
			sawText = true
		}
	}
	if !sawText {
		t.Errorf("--continue не получил ответ LLM:\n%s", out)
	}

	// Конфликт --continue с --session.
	code = 0
	out = captureStdout(t, func() {
		code = Run([]string{"run", "--continue", "--session", firstID, "task"})
	})
	if code != 1 || out != "" {
		t.Errorf("--continue + --session: exit=%d out=%q", code, out)
	}
}

func TestRunNameAndForkFlags(t *testing.T) {
	_, _, dataDir := setupAutomationTest(t)
	startFakeLLM(t, "flag answer")
	store := storage.New(dataDir)

	// --name задаёт заголовок новой сессии и её задачи.
	code := 0
	out := captureStdout(t, func() {
		code = Run([]string{"run", "--mode", "json", "--name", "Named run", "named task"})
	})
	if code != 0 {
		t.Fatalf("--name exit = %d", code)
	}
	h1 := parseJSONLines(t, out)[0]
	srcID, _ := h1["id"].(string)
	if srcID == "" || h1["title"] != "Named run" {
		t.Fatalf("--name header = %#v", h1)
	}
	stored, err := store.GetSession(srcID)
	if err != nil || stored == nil || stored.Title != "Named run" {
		t.Errorf("stored session = %+v, %v", stored, err)
	}
	tasks, err := store.ListTasks()
	if err != nil || len(tasks) != 1 || tasks[0].Title != "Named run" {
		t.Errorf("task title after --name: tasks=%+v, %v", tasks, err)
	}

	// --name с --session — конфликт.
	code = 0
	out = captureStdout(t, func() {
		code = Run([]string{"run", "--name", "x", "--session", srcID, "task"})
	})
	if code != 1 || out != "" {
		t.Errorf("--name + --session: exit=%d out=%q", code, out)
	}
	// Пустые значения --name.
	for _, args := range [][]string{
		{"run", "--name=", "task"},
		{"run", "--name", "   ", "task"},
		{"run", "--name"},
	} {
		code = 0
		out = captureStdout(t, func() { code = Run(args) })
		if code != 1 || out != "" {
			t.Errorf("%v: exit=%d out=%q", args, code, out)
		}
	}

	// --fork <id>: клон становится новой сессией, сообщения исходника скопированы,
	// новая задача привязана к клону, исходник не изменён.
	code = 0
	out = captureStdout(t, func() {
		code = Run([]string{"run", "--mode", "json", "--fork", srcID, "forked task"})
	})
	if code != 0 {
		t.Fatalf("--fork exit = %d", code)
	}
	h2 := parseJSONLines(t, out)[0]
	forkID, _ := h2["id"].(string)
	if forkID == "" || forkID == srcID {
		t.Fatalf("--fork header id = %q (source %s)", forkID, srcID)
	}
	if h2["title"] != "Named run (clone)" {
		t.Errorf("--fork title = %v, want %q", h2["title"], "Named run (clone)")
	}
	cloneMsgs, err := store.GetMessages(forkID)
	if err != nil || len(cloneMsgs) != 4 {
		t.Errorf("clone messages = %d, %v; want 4", len(cloneMsgs), err)
	}
	srcMsgs, err := store.GetMessages(srcID)
	if err != nil || len(srcMsgs) != 2 {
		t.Errorf("source messages = %d, %v; want 2 (unchanged)", len(srcMsgs), err)
	}
	cloned, err := store.GetSession(forkID)
	if err != nil || cloned == nil || cloned.TaskID == "" || cloned.ParentSessionID != "" {
		t.Errorf("forked session = %+v, %v", cloned, err)
	}
	tasks, err = store.ListTasks()
	if err != nil || len(tasks) != 2 {
		t.Fatalf("tasks after --fork = %+v, %v; want 2", tasks, err)
	}
	foundLinked := false
	for _, task := range tasks {
		if cloned != nil && task.ID == cloned.TaskID {
			foundLinked = true
			if len(task.SessionIDs) != 1 || task.SessionIDs[0] != forkID || task.Description != "forked task" {
				t.Errorf("fork task = %+v", task)
			}
		}
	}
	if !foundLinked {
		t.Errorf("новая задача клона не найдена: session=%+v tasks=%+v", cloned, tasks)
	}

	// --fork + --name: заголовок клона задан явно.
	code = 0
	out = captureStdout(t, func() {
		code = Run([]string{"run", "--mode", "json", "--fork", srcID, "--name", "Fork named", "third"})
	})
	if code != 0 {
		t.Fatalf("--fork --name exit = %d", code)
	}
	h3 := parseJSONLines(t, out)[0]
	if h3["id"] == srcID || h3["id"] == forkID || h3["title"] != "Fork named" {
		t.Errorf("fork --name header = %#v", h3)
	}

	// --fork + --project: проект привязывается к задаче клона.
	projectDir := t.TempDir()
	proj, err := store.AddProject(storage.Project{Name: "forkproj", Paths: []string{projectDir}})
	if err != nil {
		t.Fatal(err)
	}
	code = 0
	out = captureStdout(t, func() {
		code = Run([]string{"run", "--mode", "json", "--fork", srcID, "--project", proj.Name, "project task"})
	})
	if code != 0 {
		t.Fatalf("--fork --project exit = %d", code)
	}
	hp := parseJSONLines(t, out)[0]
	projForkID, _ := hp["id"].(string)
	if projForkID == "" || projForkID == srcID {
		t.Fatalf("--fork --project header = %#v", hp)
	}
	projSess, err := store.GetSession(projForkID)
	if err != nil || projSess == nil || projSess.TaskID == "" {
		t.Fatalf("project fork session = %+v, %v", projSess, err)
	}
	projTask, err := store.GetTask(projSess.TaskID)
	if err != nil || projTask == nil {
		t.Fatalf("project fork task = %+v, %v", projTask, err)
	}
	hasProj := false
	for _, name := range projTask.Projects {
		if name == proj.Name {
			hasProj = true
		}
	}
	if !hasProj {
		t.Errorf("--fork --project task projects = %v, want %q", projTask.Projects, proj.Name)
	}

	// --fork с отсутствующим --task-file: ошибка и НЕ создаётся orphan-клон.
	sessionsBefore, err := store.ListSessions()
	if err != nil {
		t.Fatal(err)
	}
	code = 0
	out = captureStdout(t, func() {
		code = Run([]string{"run", "--fork", srcID, "--task-file", filepath.Join(t.TempDir(), "nope.txt")})
	})
	if code != 1 || out != "" {
		t.Errorf("--fork missing task-file: exit=%d out=%q", code, out)
	}
	sessionsAfter, err := store.ListSessions()
	if err != nil {
		t.Fatal(err)
	}
	if len(sessionsAfter) != len(sessionsBefore) {
		t.Errorf("--fork missing task-file создал сессии: %d -> %d", len(sessionsBefore), len(sessionsAfter))
	}

	// Конфликты --fork.
	for _, args := range [][]string{
		{"run", "--fork", srcID, "--session", srcID, "task"},
		{"run", "--fork", srcID, "--continue", "task"},
		{"run", "--fork=", "task"},
	} {
		code = 0
		out = captureStdout(t, func() { code = Run(args) })
		if code != 1 || out != "" {
			t.Errorf("%v: exit=%d out=%q", args, code, out)
		}
	}
	// --fork несуществующей и чужой роли сессий — ошибки.
	code = 0
	out = captureStdout(t, func() {
		code = Run([]string{"run", "--fork", "missing-session", "task"})
	})
	if code != 1 || out != "" {
		t.Errorf("--fork missing: exit=%d out=%q", code, out)
	}
	workerSess, err := store.CreateSession("Worker session", "worker", "")
	if err != nil {
		t.Fatal(err)
	}
	code = 0
	out = captureStdout(t, func() {
		code = Run([]string{"run", "--fork", workerSess.ID, "task"})
	})
	if code != 1 || out != "" {
		t.Errorf("--fork other role: exit=%d out=%q", code, out)
	}
	// --fork пустой сессии основной роли → локализованная ошибка cli.error.emptySession.
	emptySess, err := store.CreateSession("Empty primary", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	sessionsBeforeEmpty, err := store.ListSessions()
	if err != nil {
		t.Fatal(err)
	}
	code = 0
	out = captureStdout(t, func() {
		code = Run([]string{"run", "--mode", "json", "--fork", emptySess.ID, "task"})
	})
	if code != 1 {
		t.Fatalf("--fork empty session exit = %d", code)
	}
	recs := parseJSONLines(t, out)
	if len(recs) != 1 || recs[0]["type"] != "error" || recs[0]["message"] != tr("cli.error.emptySession") {
		t.Errorf("--fork empty session error = %#v, want %q", recs, tr("cli.error.emptySession"))
	}
	sessionsAfterEmpty, err := store.ListSessions()
	if err != nil {
		t.Fatal(err)
	}
	if len(sessionsAfterEmpty) != len(sessionsBeforeEmpty) {
		t.Errorf("--fork empty session создал сессии: %d -> %d", len(sessionsBeforeEmpty), len(sessionsAfterEmpty))
	}

	// Пустое --name при конфликте с --session даёт конфликт, а не ошибку значения.
	code = 0
	out = captureStdout(t, func() {
		code = Run([]string{"run", "--mode", "json", "--name", "", "--session", srcID, "task"})
	})
	if code != 1 {
		t.Fatalf("--name '' --session: exit = %d", code)
	}
	recs = parseJSONLines(t, out)
	if len(recs) != 1 || recs[0]["type"] != "error" || recs[0]["message"] != tr("cli.error.conflict", "--name", "--session") {
		t.Errorf("--name '' --session error = %#v, want %q", recs, tr("cli.error.conflict", "--name", "--session"))
	}
}

func TestRunNoSessionEphemeral(t *testing.T) {
	_, _, dataDir := setupAutomationTest(t)
	startFakeLLM(t, "ephemeral answer")

	// JSON-режим: пустой заголовок сессии, события и done, exit 0.
	code := 0
	out := captureStdout(t, func() {
		code = Run([]string{"run", "--mode", "json", "--no-session", "ephemeral task"})
	})
	if code != 0 {
		t.Fatalf("--no-session exit = %d", code)
	}
	recs := parseJSONLines(t, out)
	header := recs[0]
	if header["type"] != "session" || header["id"] != "" || header["title"] != "" || header["role"] != "orchestrator_smart" || header["timestamp"] != "" {
		t.Errorf("ephemeral header = %#v", header)
	}
	sawText, sawDone := false, false
	for _, rec := range recs[1:] {
		if rec["type"] == "assistant_text" && rec["text"] == "ephemeral answer" && rec["role"] == "orchestrator_smart" {
			sawText = true
		}
		if rec["type"] == "done" && rec["stop_reason"] == "final" {
			sawDone = true
		}
	}
	if !sawText || !sawDone {
		t.Errorf("ephemeral events missing (text=%v done=%v):\n%s", sawText, sawDone, out)
	}

	// Text-режим: баннер с session "-" и title "-", без сводки usage.
	code = 0
	out = captureStdout(t, func() {
		code = Run([]string{"run", "--no-session", "ephemeral text task"})
	})
	if code != 0 {
		t.Fatalf("text --no-session exit = %d", code)
	}
	if !strings.Contains(out, "session -") || !strings.Contains(out, "«-»") {
		t.Errorf("text --no-session banner не содержит session/title \"-\":\n%s", out)
	}
	if strings.Contains(out, "Usage summary") || strings.Contains(out, "Итог:") {
		t.Errorf("text --no-session не должен выводить сводку usage:\n%s", out)
	}
	if !strings.Contains(out, "ephemeral answer") {
		t.Errorf("text --no-session без ответа агента:\n%s", out)
	}

	// --no-session с пустым --task-file → taskRequired (exit 1).
	emptyTask := filepath.Join(t.TempDir(), "empty.txt")
	if err := os.WriteFile(emptyTask, []byte("  \n\t"), 0o644); err != nil {
		t.Fatal(err)
	}
	code = 0
	out = captureStdout(t, func() {
		code = Run([]string{"run", "--mode", "json", "--no-session", "--task-file", emptyTask})
	})
	if code != 1 {
		t.Fatalf("--no-session empty task-file: exit = %d", code)
	}
	recs = parseJSONLines(t, out)
	if len(recs) != 1 || recs[0]["type"] != "error" || recs[0]["message"] != tr("cli.error.taskRequired") {
		t.Errorf("--no-session empty task-file error = %#v, want %q", recs, tr("cli.error.taskRequired"))
	}
	// --no-session с непустым --task-file работает и не пишет в data-каталог.
	taskFile := filepath.Join(t.TempDir(), "task.txt")
	if err := os.WriteFile(taskFile, []byte("task from file\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code = 0
	out = captureStdout(t, func() {
		code = Run([]string{"run", "--mode", "json", "--no-session", "--task-file", taskFile})
	})
	if code != 0 {
		t.Fatalf("--no-session task-file exit = %d", code)
	}
	recs = parseJSONLines(t, out)
	if recs[0]["type"] != "session" || recs[0]["id"] != "" {
		t.Errorf("--no-session task-file header = %#v", recs[0])
	}

	// В data-каталоге не создано ни одного файла (ни сессий, ни задач, ни сообщений, ни usage).
	store := storage.New(dataDir)
	sessions, err := store.ListSessions()
	if err != nil || len(sessions) != 0 {
		t.Errorf("sessions = %+v, %v; want none", sessions, err)
	}
	tasks, err := store.ListTasks()
	if err != nil || len(tasks) != 0 {
		t.Errorf("tasks = %+v, %v; want none", tasks, err)
	}
	if files := filesUnder(t, dataDir); len(files) != 0 {
		t.Errorf("--no-session записал файлы в data-каталог: %v", files)
	}

	// Конфликты --no-session.
	code = 0
	out = captureStdout(t, func() {
		code = Run([]string{"run", "--no-session", "--session", "some-session", "task"})
	})
	if code != 1 || out != "" {
		t.Errorf("--no-session + --session: exit=%d out=%q", code, out)
	}
	for _, args := range [][]string{
		{"run", "--no-session", "--continue", "task"},
		{"run", "--no-session", "--fork", "some-session", "task"},
		{"run", "--no-session", "--name", "x", "task"},
	} {
		code = 0
		out = captureStdout(t, func() { code = Run(args) })
		if code != 1 || out != "" {
			t.Errorf("%v: exit=%d out=%q", args, code, out)
		}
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
