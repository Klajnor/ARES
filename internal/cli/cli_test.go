package cli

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

	"ares/internal/buildinfo"
	"ares/internal/config"
	"ares/internal/roles"
	"ares/internal/settings"
	"ares/internal/storage"
)

func TestVersionText(t *testing.T) {
	oldRepo, oldUp, oldVersion, oldCommit := buildinfo.Repository, buildinfo.Upstream, buildinfo.Version, buildinfo.Commit
	t.Cleanup(func() {
		buildinfo.Repository, buildinfo.Upstream, buildinfo.Version, buildinfo.Commit = oldRepo, oldUp, oldVersion, oldCommit
	})
	buildinfo.Repository = "fork/ares"
	buildinfo.Upstream = "acme/ares"
	buildinfo.Version = "9.9.9"
	buildinfo.Commit = "abc1234"
	t.Setenv("ARES_GITHUB_REPO", "")
	t.Setenv("ARES_UPSTREAM_REPO", "")

	got := versionText()
	for _, want := range []string{"Version: 9.9.9", "Commit: abc1234", "Repository: fork/ares", "Upstream: acme/ares"} {
		if !strings.Contains(got, want) {
			t.Errorf("versionText не содержит %q:\n%s", want, got)
		}
	}
}

func TestVersionTextMasksUserInfo(t *testing.T) {
	oldRepo, oldUp, oldVersion, oldCommit := buildinfo.Repository, buildinfo.Upstream, buildinfo.Version, buildinfo.Commit
	t.Cleanup(func() {
		buildinfo.Repository, buildinfo.Upstream, buildinfo.Version, buildinfo.Commit = oldRepo, oldUp, oldVersion, oldCommit
	})
	// GitHub-URL нормализуется до owner/repo (секрет не попадает), а не-GitHub URL маскируется.
	buildinfo.Repository = "https://ghp_SECRET_TOKEN@github.com/o/r.git"
	buildinfo.Upstream = "https://user:pass@gitlab.example/u/r.git"
	buildinfo.Version = "1.0.0"
	buildinfo.Commit = "abc"
	t.Setenv("ARES_GITHUB_REPO", "")
	t.Setenv("ARES_UPSTREAM_REPO", "")

	got := versionText()
	for _, secret := range []string{"ghp_SECRET_TOKEN", "user:pass"} {
		if strings.Contains(got, secret) {
			t.Errorf("versionText содержит секрет %q:\n%s", secret, got)
		}
	}
	if !strings.Contains(got, "Repository: o/r") || !strings.Contains(got, "Upstream: https://***@gitlab.example/u/r.git") {
		t.Errorf("versionText без ожидаемых Repository/Upstream:\n%s", got)
	}
}

func TestApplyPrimaryOverrides(t *testing.T) {
	rc := &roles.RoleConfig{Provider: "openai", Model: "deepseek-flash", BaseURL: "https://api.deepseek.com"}
	if err := applyPrimaryOverrides(nil, "orchestrator_smart", rc, "my-model", ""); err != nil || rc.Model != "my-model" || rc.Provider != "openai" || rc.BaseURL != "https://api.deepseek.com" {
		t.Fatalf("--model: %+v, %v", rc, err)
	}
	// провайдер и модель одновременно
	both := &roles.RoleConfig{Provider: "openai", Model: "deepseek-flash", BaseURL: "https://api.deepseek.com"}
	if err := applyPrimaryOverrides(nil, "orchestrator_smart", both, "custom-model", "anthropic"); err != nil || both.Provider != "anthropic" || both.Model != "custom-model" || both.BaseURL != "https://api.anthropic.com" {
		t.Errorf("--provider + --model: %+v, %v", both, err)
	}
	// только --provider: дефолтные base/model старого провайдера переключаются на новые
	onlyProvider := &roles.RoleConfig{Provider: "openai", Model: "deepseek-flash", BaseURL: "https://api.deepseek.com"}
	if err := applyPrimaryOverrides(nil, "orchestrator_smart", onlyProvider, "", "anthropic"); err != nil {
		t.Fatalf("--provider: %v", err)
	}
	if onlyProvider.Provider != "anthropic" || onlyProvider.BaseURL != "https://api.anthropic.com" || onlyProvider.Model != "claude-sonnet-4-5" {
		t.Errorf("--provider anthropic должен переключить дефолтные base/model: %+v", onlyProvider)
	}
	if err := applyPrimaryOverrides(nil, "orchestrator_smart", rc, "custom", "bad"); err == nil {
		t.Error("некорректный провайдер должен быть ошибкой")
	}
	// пользовательский base_url не перетирается при смене провайдера
	custom := &roles.RoleConfig{Provider: "openai", Model: "m", BaseURL: "https://proxy.example/v1"}
	if err := applyPrimaryOverrides(nil, "orchestrator_smart", custom, "", "anthropic"); err != nil || custom.BaseURL != "https://proxy.example/v1" || custom.Provider != "anthropic" {
		t.Errorf("кастомный base_url сохранён: %+v, %v", custom, err)
	}
}

func TestResolveWorkspace(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "ws")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	// --workspace (абсолютный и относительный от cwd)
	t.Chdir(dir)
	if got, err := resolveWorkspace("ws", nil); err != nil || got != sub {
		t.Errorf("относительный --workspace = %q, %v", got, err)
	}
	if got, err := resolveWorkspace(sub, nil); err != nil || got != sub {
		t.Errorf("абсолютный --workspace = %q, %v", got, err)
	}
	// ARES_WORKSPACE
	if got, err := resolveWorkspace("", map[string]string{"ARES_WORKSPACE": "ws"}); err != nil || got != sub {
		t.Errorf("ARES_WORKSPACE = %q, %v", got, err)
	}
	// по умолчанию cwd
	if got, err := resolveWorkspace("", nil); err != nil || got != dir {
		t.Errorf("default cwd = %q, %v", got, err)
	}
	// несуществующий каталог и файл — ошибка
	if _, err := resolveWorkspace("nope", nil); err == nil {
		t.Error("несуществующий workspace должен быть ошибкой")
	}
	file := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveWorkspace("file.txt", nil); err == nil {
		t.Error("workspace-файл должен быть ошибкой")
	}
}

func TestFormatUsageSummary(t *testing.T) {
	stats := &storage.UsageStats{
		SessionID:        "sess1",
		Sessions:         3,
		StartedAt:        "2026-01-01T00:00:00.000000000Z",
		EndedAt:          "2026-01-01T00:00:12.500000000Z",
		Models:           []string{"claude-sonnet-4-5", "deepseek-flash"},
		Providers:        []string{"anthropic", "openai"},
		ReasoningEfforts: []string{"high"},
		Totals:           storage.UsageAggregate{Calls: 7, PromptTokens: 100, CompletionTokens: 50, ReasoningTokens: 20, TotalTokens: 170, CacheReadTokens: 40, CacheCreationTokens: 10, CostUSD: 0.0123, DurationMs: 12500},
		ToolCalls:        2,
		ToolDurationMs:   600,
	}
	t.Setenv("ARES_LANG", "")
	got := formatUsageSummary(stats)
	for _, want := range []string{"sess1", "calls: 7", "claude-sonnet-4-5, deepseek-flash", "anthropic, openai", "reasoning_effort: high", "prompt=100", "completion=50", "reasoning=20", "total=170", "12.5 s", "sessions: 3", "cache: read=40 write=10", "tools: 2 · 0.6 s", "cost: $0.0123"} {
		if !strings.Contains(got, want) {
			t.Errorf("formatUsageSummary (en) не содержит %q:\n%s", want, got)
		}
	}
	if got := formatUsageSummary(nil); !strings.Contains(got, "no usage data") {
		t.Errorf("nil = %q", got)
	}
	t.Setenv("ARES_LANG", "ru")
	ruGot := formatUsageSummary(stats)
	for _, want := range []string{"вызовов: 7", "12.5 с", "сессий: 3", "кэш: read=40 write=10", "инструменты: 2 · 0.6 с", "цена: $0.0123"} {
		if !strings.Contains(ruGot, want) {
			t.Errorf("formatUsageSummary (ru) не содержит %q:\n%s", want, ruGot)
		}
	}
	t.Setenv("ARES_LANG", "")
}

func TestHelpAndI18nDefaults(t *testing.T) {
	t.Setenv("ARES_LANG", "")
	en := helpText()
	for _, want := range []string{"self-evolving agent assistant", "ares setup", "ares roles", "AI_API_KEY", "ARES_PROVIDER", "ARES_LANG", "workspace"} {
		if !strings.Contains(en, want) {
			t.Errorf("helpText (en) не содержит %q", want)
		}
	}
	if strings.Contains(en, "саморазвивающийся") {
		t.Error("helpText по умолчанию должен быть на английском")
	}
	t.Setenv("ARES_LANG", "ru")
	ru := helpText()
	for _, want := range []string{"саморазвивающийся", "ares setup", "AI_API_KEY"} {
		if !strings.Contains(ru, want) {
			t.Errorf("helpText (ru) не содержит %q", want)
		}
	}
	// неизвестный язык → en
	t.Setenv("ARES_LANG", "de")
	if got := helpText(); !strings.Contains(got, "self-evolving agent assistant") {
		t.Error("неизвестный ARES_LANG должен давать en")
	}
}

func TestCLIProjectsAndRunWithTaskFile(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// непустой .env, чтобы не запускался мастер подключения
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("AI_API_KEY=\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dataDir := filepath.Join(t.TempDir(), "data")
	projectDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(projectDir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	taskFile := filepath.Join(t.TempDir(), "test.case.txt")
	taskText := "Analyze the project sources and write a short report\n"
	if err := os.WriteFile(taskFile, []byte(taskText), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	t.Setenv("ARES_DATA_DIR", dataDir)
	t.Setenv("ARES_LANG", "")
	t.Setenv("ARES_ROLES_FILE", "")
	t.Setenv("ARES_GITHUB_REPO", "")
	t.Setenv("ARES_UPSTREAM_REPO", "")
	t.Setenv("ARES_WORKSPACE", "")
	t.Setenv("AI_API_KEY", "")
	// каталог настроек — во временном ARES_HOME, а не в реальном ~/.ares
	isolateSettings(t)

	// projects add/list/show/remove и ошибки валидации
	if code := Run([]string{"projects", "add", "testproj", "--path", projectDir, "--description", "Test project"}); code != 0 {
		t.Fatalf("projects add exit = %d", code)
	}
	if code := Run([]string{"projects", "add", "Bad/Name", "--path", projectDir}); code == 0 {
		t.Error("некорректное имя проекта должно давать ненулевой exit")
	}
	if code := Run([]string{"projects", "add", "ghost", "--path", filepath.Join(t.TempDir(), "missing")}); code == 0 {
		t.Error("несуществующая папка должна давать ненулевой exit")
	}
	if code := Run([]string{"projects", "list", "--json"}); code != 0 {
		t.Fatalf("projects list --json exit = %d", code)
	}
	if code := Run([]string{"projects", "show", "testproj"}); code != 0 {
		t.Fatalf("projects show exit = %d", code)
	}
	if code := Run([]string{"projects", "show", "missing"}); code == 0 {
		t.Error("показ несуществующего проекта должен давать ненулевой exit")
	}
	store := storage.New(dataDir)
	projects, err := store.ListProjects()
	if err != nil || len(projects) != 1 || projects[0].Name != "testproj" || projects[0].Description != "Test project" || projects[0].VCS != "git" || len(projects[0].Paths) != 1 || projects[0].Paths[0] != projectDir {
		t.Fatalf("projects после CLI = %+v, %v", projects, err)
	}

	// Фейковый OpenAI-сервер: запоминаем system-промпты
	var mu sync.Mutex
	systems := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if len(body.Messages) > 0 {
			mu.Lock()
			systems = append(systems, body.Messages[0].Content)
			mu.Unlock()
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"task done"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	}))
	defer srv.Close()
	t.Setenv("ARES_BASE_URL", srv.URL)
	t.Setenv("ARES_MODEL", "test-model")

	// run --task-file --project (workspace не задан → первая папка первого проекта)
	if code := Run([]string{"run", "--task-file", taskFile, "--project", "testproj"}); code != 0 {
		t.Fatalf("run --task-file exit = %d", code)
	}
	tasks, err := store.ListTasks()
	if err != nil || len(tasks) != 1 {
		t.Fatalf("tasks = %+v, %v", tasks, err)
	}
	task := tasks[0]
	if task.Source != "file" || task.SourceRef != taskFile || task.Title == "" || !strings.Contains(task.Description, "Analyze the project sources") {
		t.Errorf("task = %+v", task)
	}
	if len(task.Projects) != 1 || task.Projects[0] != "testproj" {
		t.Errorf("task projects = %v", task.Projects)
	}
	if len(task.SessionIDs) != 1 {
		t.Fatalf("task session_ids = %v", task.SessionIDs)
	}
	session, err := store.GetSession(task.SessionIDs[0])
	if err != nil || session == nil || session.Role != "orchestrator_smart" || session.TaskID != task.ID {
		t.Fatalf("session = %+v, %v", session, err)
	}
	if len(systems) != 1 {
		t.Fatalf("LLM вызовов = %d", len(systems))
	}
	for _, want := range []string{"Current task:", task.ID, "Analyze the project sources", "testproj", projectDir, "Workspace (task folder): " + projectDir, "task_set_projects"} {
		if !strings.Contains(systems[0], want) {
			t.Errorf("system prompt не содержит %q:\n%s", want, systems[0])
		}
	}

	// авто-привязка проекта по workspace (без --project) + продолжение --session
	if code := Run([]string{"run", "--workspace", projectDir, "second task"}); code != 0 {
		t.Fatalf("run second exit = %d", code)
	}
	tasks, _ = store.ListTasks()
	if len(tasks) != 2 {
		t.Fatalf("tasks после второго запуска = %d", len(tasks))
	}
	var second *storage.Task
	for i := range tasks {
		if strings.Contains(tasks[i].Description, "second task") {
			second = &tasks[i]
		}
	}
	if second == nil || len(second.Projects) != 1 || second.Projects[0] != "testproj" {
		t.Errorf("авто-привязка проекта по workspace: %+v", second)
	}
	// продолжение сессии: та же задача, новая сессия не создаётся
	if code := Run([]string{"run", "--session", session.ID, "уточнение"}); code != 0 {
		t.Fatalf("run --session exit = %d", code)
	}
	tasks, _ = store.ListTasks()
	if len(tasks) != 2 {
		t.Errorf("--session не должен создавать новую задачу: tasks=%d", len(tasks))
	}
	after, _ := store.GetTask(task.ID)
	if len(after.SessionIDs) != 1 || after.SessionIDs[0] != session.ID {
		t.Errorf("session_ids после продолжения = %v", after.SessionIDs)
	}

	// явный --workspace важнее пути проекта
	otherDir := t.TempDir()
	if code := Run([]string{"run", "--project", "testproj", "--workspace", otherDir, "third task"}); code != 0 {
		t.Fatalf("run third exit = %d", code)
	}
	mu.Lock()
	lastSystem := systems[len(systems)-1]
	mu.Unlock()
	if !strings.Contains(lastSystem, "Workspace (task folder): "+otherDir) || !strings.Contains(lastSystem, projectDir) {
		t.Errorf("явный workspace должен быть otherDir, а проект привязан: %s", lastSystem)
	}

	// сессия со «старым»/битым task_id: создаётся новая задача и session.TaskID обновляется
	stale, err := store.CreateSessionWithTask("stale", "orchestrator_smart", "", "staletaskid")
	if err != nil {
		t.Fatal(err)
	}
	if code := Run([]string{"run", "--session", stale.ID, "recovered task"}); code != 0 {
		t.Fatalf("run --session со старым task_id exit = %d", code)
	}
	reloaded, _ := store.GetSession(stale.ID)
	if reloaded == nil || reloaded.TaskID == "" || reloaded.TaskID == "staletaskid" {
		t.Fatalf("session.TaskID не обновлён: %+v", reloaded)
	}
	recovered, _ := store.GetTask(reloaded.TaskID)
	if recovered == nil || !strings.Contains(recovered.Description, "recovered task") {
		t.Fatalf("новая задача не создана: %+v", recovered)
	}
	foundSession := false
	for _, sid := range recovered.SessionIDs {
		if sid == stale.ID {
			foundSession = true
		}
	}
	if !foundSession {
		t.Errorf("новая задача не связана с сессией: %v", recovered.SessionIDs)
	}

	// путь проекта удалён → workspace из --project не проходит проверку существования
	if err := os.RemoveAll(projectDir); err != nil {
		t.Fatal(err)
	}
	if code := Run([]string{"run", "--project", "testproj", "fourth task"}); code == 0 {
		t.Error("удалённый путь проекта должен давать ненулевой exit")
	}

	// remove: проект используется сессиями/задачами → удаление отклоняется (нужно архивировать)
	var removeCode int
	removeErr := captureStderr(t, func() { removeCode = Run([]string{"projects", "remove", "testproj"}) })
	if removeCode == 0 {
		t.Error("удаление используемого проекта должно давать ненулевой exit")
	} else if !strings.Contains(removeErr, "archive") {
		t.Errorf("ошибка удаления используемого проекта должна подсказывать архивацию: %q", removeErr)
	}
	// архивный маркер в list/show; активный проект добавляется и показывается без маркера; неиспользуемый удаляется
	if _, err := store.SetProjectArchived("testproj", true); err != nil {
		t.Fatalf("SetProjectArchived: %v", err)
	}
	listOut := captureStdout(t, func() { Run([]string{"projects", "list"}) })
	if !strings.Contains(listOut, "- testproj (archived):") {
		t.Errorf("projects list без маркера архива: %q", listOut)
	}
	showOut := captureStdout(t, func() { Run([]string{"projects", "show", "testproj"}) })
	if !strings.Contains(showOut, "testproj (archived)") {
		t.Errorf("projects show без маркера архива: %q", showOut)
	}
	unusedDir := t.TempDir()
	if code := Run([]string{"projects", "add", "unused", "--path", unusedDir}); code != 0 {
		t.Fatalf("projects add unused exit = %d", code)
	}
	listOut = captureStdout(t, func() { Run([]string{"projects", "list"}) })
	if !strings.Contains(listOut, "- unused:") || strings.Contains(listOut, "unused (archived)") {
		t.Errorf("активный проект в list: %q", listOut)
	}
	if code := Run([]string{"projects", "remove", "unused"}); code != 0 {
		t.Errorf("projects remove unused exit = %d", code)
	}
}

// TestCLIProjectsHumanReadableNamesAndRename: человекочитаемые имена проектов
// (пробелы, регистр, кириллица), поиск/переименование/удаление без учёта регистра.
func TestCLIProjectsHumanReadableNamesAndRename(t *testing.T) {
	root := t.TempDir()
	projectDir := t.TempDir()
	t.Setenv("ARES_DATA_DIR", filepath.Join(t.TempDir(), "data"))
	t.Setenv("ARES_LANG", "en")
	t.Setenv("ARES_ROLES_FILE", "")
	t.Setenv("ARES_WORKSPACE", "")
	t.Setenv("AI_API_KEY", "")
	isolateSettings(t)
	t.Chdir(root)

	addOut := captureStdout(t, func() {
		if code := Run([]string{"projects", "add", "My Project", "--path", projectDir}); code != 0 {
			t.Fatalf("projects add human-readable exit = %d", code)
		}
	})
	if !strings.Contains(addOut, "My Project") {
		t.Errorf("add output = %q", addOut)
	}
	if code := Run([]string{"projects", "add", "Работа", "--path", projectDir}); code != 0 {
		t.Fatalf("projects add cyrillic exit = %d", code)
	}
	// Дубликат без учёта регистра отклоняется.
	if code := Run([]string{"projects", "add", "MY PROJECT", "--path", projectDir}); code == 0 {
		t.Error("case-insensitive duplicate project must fail")
	}
	showOut := captureStdout(t, func() {
		if code := Run([]string{"projects", "show", "my project"}); code != 0 {
			t.Fatalf("projects show case-insensitive exit = %d", code)
		}
	})
	if !strings.Contains(showOut, "My Project") {
		t.Errorf("show output = %q", showOut)
	}
	renameOut := captureStdout(t, func() {
		if code := Run([]string{"projects", "rename", "MY PROJECT", "Новое имя"}); code != 0 {
			t.Fatalf("projects rename exit = %d", code)
		}
	})
	if !strings.Contains(renameOut, "Project renamed:") || !strings.Contains(renameOut, "My Project → Новое имя") {
		t.Errorf("rename output = %q", renameOut)
	}
	listOut := captureStdout(t, func() {
		if code := Run([]string{"projects", "list", "--json"}); code != 0 {
			t.Fatalf("projects list --json exit = %d", code)
		}
	})
	if !strings.Contains(listOut, "Новое имя") || strings.Contains(listOut, "My Project") {
		t.Errorf("list --json after rename = %q", listOut)
	}
	if code := Run([]string{"projects", "rename", "missing", "x"}); code == 0 {
		t.Error("rename missing must fail")
	}
	if code := Run([]string{"projects", "rename", "old"}); code == 0 {
		t.Error("rename with one argument must fail")
	}
	usageOut := captureStdout(t, func() {
		if code := Run([]string{"projects", "--help"}); code != 0 {
			t.Fatalf("projects --help exit = %d", code)
		}
	})
	if !strings.Contains(usageOut, "rename") {
		t.Errorf("usage without rename: %q", usageOut)
	}
	if code := Run([]string{"projects", "remove", "НОВОЕ ИМЯ"}); code != 0 {
		t.Errorf("projects remove case-insensitive exit = %d", code)
	}
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	done := make(chan string, 1)
	go func() {
		data, _ := io.ReadAll(r)
		done <- string(data)
	}()
	fn()
	_ = w.Close()
	os.Stdout = old
	out := <-done
	_ = r.Close()
	return out
}

// isolateSettings изолирует каталог настроек (ARES_HOME) от реального ~/.ares:
// без этого Run/ApplySettings читают и пишут пользовательский профиль машины.
// Возвращает путь каталога настроек (внутри t.TempDir()).
func isolateSettings(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "ares-home")
	t.Setenv("ARES_HOME", dir)
	return dir
}

func TestHelpLanguageFromDotEnv(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("ARES_LANG=ru\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	old, existed := os.LookupEnv("ARES_LANG")
	_ = os.Unsetenv("ARES_LANG")
	t.Cleanup(func() {
		if existed {
			_ = os.Setenv("ARES_LANG", old)
		} else {
			_ = os.Unsetenv("ARES_LANG")
		}
	})
	t.Chdir(root)
	// .env из корня репозитория усыновляется в пустой каталог настроек (ARES_HOME),
	// поэтому язык по-прежнему берётся из репозиторного .env, но ~/.ares не трогается.
	isolateSettings(t)

	helpOut := captureStdout(t, func() {
		if code := Run([]string{"--help"}); code != 0 {
			t.Errorf("help exit = %d", code)
		}
	})
	if !strings.Contains(helpOut, "АРЭС — саморазвивающийся") || strings.Contains(helpOut, "self-evolving agent assistant") {
		t.Errorf("help должен быть на русском из .env:\n%s", helpOut)
	}
	rolesHelp := captureStdout(t, func() {
		if code := Run([]string{"roles", "--help"}); code != 0 {
			t.Errorf("roles --help exit = %d", code)
		}
	})
	if !strings.Contains(rolesHelp, "АРЭС") {
		t.Errorf("roles --help должен быть на русском из .env:\n%s", rolesHelp)
	}
	// запуск без аргументов запускает TUI на языке из .env (stdin в тестах не терминал → сразу EOF)
	t.Setenv("ARES_DATA_DIR", filepath.Join(root, "data-tui"))
	noArgs := captureStdout(t, func() { Run(nil) })
	if !strings.Contains(noArgs, "АРЭС TUI") {
		t.Errorf("TUI без аргументов не на русском из .env:\n%s", noArgs)
	}
	var code int
	projectsOut := captureStdout(t, func() { code = Run([]string{"projects"}) })
	if code == 0 || !strings.Contains(projectsOut, "использование") {
		t.Errorf("projects без аргументов: code=%d out=%q", code, projectsOut)
	}
}

func TestCLIEmptyFlagValuesRejected(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("AI_API_KEY=\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	isolateSettings(t)
	for _, args := range [][]string{
		{"run", "--workspace=", "task"},
		{"run", "--provider=", "task"},
		{"run", "--task-file=", "task"},
		{"run", "--model=", "task"},
		{"run", "--session=", "task"},
	} {
		code := 0
		_ = captureStdout(t, func() { code = Run(args) })
		if code == 0 {
			t.Errorf("%v: ожидался ненулевой exit", args)
		}
	}
}

// settingsDBValues читает строки базы настроек из settingsDir (открывает её, если есть).
func settingsDBValues(t *testing.T, settingsDir string) map[string]string {
	t.Helper()
	db, err := settings.Open(config.SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatalf("открыть базу настроек: %v", err)
	}
	defer db.Close()
	all, err := db.All()
	if err != nil {
		t.Fatalf("прочитать базу настроек: %v", err)
	}
	return all
}

func TestCLIRunSetupWithFlags(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	t.Setenv("ARES_ROLES_FILE", "")
	// Изолируем окружение: иначе LoadSettings разнесёт значения базы из этого теста по другим тестам.
	for _, key := range []string{"AI_API_KEY", "ARES_API_KEY", "ARES_PROVIDER", "ARES_BASE_URL", "ARES_MODEL", "ARES_REASONING_EFFORT", "ARES_LANG"} {
		t.Setenv(key, "")
	}
	// ares setup пишет в SQLite-базу настроек в ARES_HOME, а не в корень репозитория и не в ~/.ares
	settingsDir := isolateSettings(t)
	// неинтерактивный stdin (в тестах не терминал) + --yes + флаги
	code := Run([]string{"setup", "--provider", "openai", "--base-url", "http://localhost:11434/v1", "--model", "llama3", "--api-key", "sk-setup-key", "--reasoning-effort", "low", "--yes"})
	if code != 0 {
		t.Fatalf("ares setup exit = %d", code)
	}
	if _, err := os.Stat(filepath.Join(settingsDir, ".env")); !os.IsNotExist(err) {
		t.Errorf("ares setup не должен писать .env: err=%v", err)
	}
	parsed := settingsDBValues(t, settingsDir)
	if parsed["ARES_PROVIDER"] != "openai" || parsed["ARES_BASE_URL"] != "http://localhost:11434/v1" || parsed["ARES_MODEL"] != "llama3" || parsed["ARES_REASONING_EFFORT"] != "low" {
		t.Errorf("содержимое базы = %v", parsed)
	}
	for _, key := range []string{"AI_API_KEY", "ARES_API_KEY"} {
		if _, ok := parsed[key]; ok {
			t.Errorf("%s не должен писаться в settings: %v", key, parsed)
		}
	}
	activeKey := func() (string, string, bool) {
		t.Helper()
		db, err := settings.Open(config.SettingsDBPath(settingsDir))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		secret, name, ok, err := db.ActiveProviderKey("ollama")
		if err != nil {
			t.Fatal(err)
		}
		return secret, name, ok
	}
	if secret, name, ok := activeKey(); !ok || name != "default" || secret != "sk-setup-key" {
		t.Errorf("ActiveProviderKey(ollama) = %q/%q/%v", secret, name, ok)
	}
	// повторный setup без флагов --yes: сохраняет существующие значения
	code = Run([]string{"setup", "--yes"})
	if code != 0 {
		t.Fatalf("повторный ares setup exit = %d", code)
	}
	parsed = settingsDBValues(t, settingsDir)
	if parsed["ARES_BASE_URL"] != "http://localhost:11434/v1" || parsed["ARES_MODEL"] != "llama3" || parsed["ARES_REASONING_EFFORT"] != "low" {
		t.Errorf("повторный setup затёр существующие значения: %v", parsed)
	}
	if secret, name, ok := activeKey(); !ok || name != "default" || secret != "sk-setup-key" {
		t.Errorf("повторный setup затёр ключ провайдера: %q/%q/%v", secret, name, ok)
	}
	// алиас ARES_API_KEY в базе: очистка ключа должна удалить оба алиаса
	db, err := settings.Open(config.SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Set("ARES_API_KEY", "sk-setup-key"); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	// явная очистка ключа и reasoning effort флагами
	code = Run([]string{"setup", "--api-key", "", "--reasoning-effort", "", "--yes"})
	if code != 0 {
		t.Fatalf("ares setup с очисткой exit = %d", code)
	}
	parsed = settingsDBValues(t, settingsDir)
	if _, ok := parsed["AI_API_KEY"]; ok {
		t.Errorf("AI_API_KEY не удалён: %v", parsed)
	}
	if _, ok := parsed["ARES_API_KEY"]; ok {
		t.Errorf("ARES_API_KEY не удалён: %v", parsed)
	}
	if secret, name, ok := activeKey(); ok {
		t.Errorf("ключ провайдера не удалён: %q/%q", secret, name)
	}
	if parsed["ARES_REASONING_EFFORT"] != "" {
		t.Errorf("effort не очищен: %v", parsed)
	}
	if parsed["ARES_BASE_URL"] != "http://localhost:11434/v1" || parsed["ARES_MODEL"] != "llama3" {
		t.Errorf("прочие значения затёрты: %v", parsed)
	}

	// ошибка валидации → ненулевой exit
	if code := Run([]string{"setup", "--provider", "gemini", "--yes"}); code == 0 {
		t.Error("некорректный провайдер должен давать ненулевой exit")
	}
	if code := Run([]string{"setup", "--lang", "fr", "--yes"}); code == 0 {
		t.Error("некорректный --lang должен давать ненулевой exit")
	}
}

func TestRolesTextAndJSON(t *testing.T) {
	dir := t.TempDir()
	rolesFile := filepath.Join(dir, "roles.json")
	content := `{
		"primary": "researcher",
		"max_delegation_depth": 2,
		"roles": {
			"researcher": {
				"description": "Исследователь",
				"model": "res-model",
				"api_key_env": "RESEARCHER_KEY",
				"system_prompt": "Ты — researcher.",
				"tools": ["self_read", "knowledge_search"],
				"can_delegate": true,
				"delegate_to": ["worker"]
			}
		}
	}`
	if err := os.WriteFile(rolesFile, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{
		"AI_API_KEY":       "sk-secret-cli-777",
		"ARES_DATA_DIR":    "./data",
		"ARES_ROLES_FILE":  rolesFile,
		"ARES_LLM_TIMEOUT": "240",
		"RESEARCHER_KEY":   "sk-researcher-secret-888",
	}
	cfg := config.LoadConfig(env, dir)
	all := buildTools()
	rc, err := roles.Load(&cfg, dir, env, roles.ToolNames(all))
	if err != nil {
		t.Fatalf("roles.Load: %v", err)
	}

	t.Setenv("ARES_LANG", "")
	text := rolesText(rc, all)
	for _, want := range []string{
		"Source: " + rolesFile,
		"Primary: researcher",
		"Max delegation depth: 2",
		"researcher [primary]",
		"model: res-model",
		"llm_timeout: 240s",
		"mode: primary",
		"provider: openai",
		"can_delegate: yes → worker",
		"self_read, knowledge_search",
		"can_delegate: no",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("rolesText (en) не содержит %q:\n%s", want, text)
		}
	}
	t.Setenv("ARES_LANG", "ru")
	ruText := rolesText(rc, all)
	for _, want := range []string{"Источник: " + rolesFile, "Основная роль: researcher", "Максимальная глубина делегирования: 2", "модель: res-model", "llm_timeout: 240с", "режим: primary", "делегирование: да → worker", "делегирование: нет"} {
		if !strings.Contains(ruText, want) {
			t.Errorf("rolesText (ru) не содержит %q:\n%s", want, ruText)
		}
	}
	t.Setenv("ARES_LANG", "")
	if strings.Contains(text, "sk-secret-cli-777") || strings.Contains(text, "sk-researcher-secret-888") {
		t.Errorf("ключи не должны выводиться:\n%s", text)
	}

	doc := rolesJSON(rc)
	if strings.Contains(doc, "sk-secret-cli-777") || strings.Contains(doc, "sk-researcher-secret-888") {
		t.Errorf("ключи не должны выводиться в JSON:\n%s", doc)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(doc), &parsed); err != nil {
		t.Fatalf("rolesJSON невалиден: %v\n%s", err, doc)
	}
	if parsed["primary"] != "researcher" || parsed["max_delegation_depth"].(float64) != 2 || parsed["source"] != rolesFile {
		t.Errorf("rolesJSON = %#v", parsed)
	}
	rolesMap := parsed["roles"].(map[string]any)
	researcher := rolesMap["researcher"].(map[string]any)
	if researcher["model"] != "res-model" || researcher["mode"] != "primary" || researcher["can_delegate"] != true || researcher["custom_system_prompt"] != true || researcher["llm_timeout"] != float64(240) {
		t.Errorf("researcher в JSON = %#v", researcher)
	}
	if _, hasKey := researcher["api_key"]; hasKey {
		t.Error("api_key не должен попадать в вывод")
	}
}

func TestRolesAndSetupOutputMaskBaseURL(t *testing.T) {
	const rawBase = "https://user:pass@proxy.example/v1"
	dir := t.TempDir()
	env := map[string]string{
		"ARES_BASE_URL":   rawBase,
		"ARES_DATA_DIR":   "./data",
		"ARES_ROLES_FILE": "",
	}
	cfg := config.LoadConfig(env, dir)
	all := buildTools()
	rc, err := roles.Load(&cfg, dir, env, roles.ToolNames(all))
	if err != nil {
		t.Fatalf("roles.Load: %v", err)
	}
	t.Setenv("ARES_LANG", "")
	text := rolesText(rc, all)
	if strings.Contains(text, "user:pass") {
		t.Errorf("rolesText раскрывает userinfo: %s", text)
	}
	if !strings.Contains(text, "https://***@proxy.example/v1") {
		t.Errorf("rolesText без замаскированного base_url: %s", text)
	}
	doc := rolesJSON(rc)
	if strings.Contains(doc, "user:pass") {
		t.Errorf("rolesJSON раскрывает userinfo: %s", doc)
	}
	if !strings.Contains(doc, "https://***@proxy.example/v1") {
		t.Errorf("rolesJSON без замаскированного base_url: %s", doc)
	}
	// маскируется только вывод: в конфиге URL остаётся сырым для запросов
	if cfg.BaseURL != rawBase || rc.Role(rc.Primary).BaseURL != rawBase {
		t.Errorf("конфиг/роли потеряли сырой URL: %q / %q", cfg.BaseURL, rc.Role(rc.Primary).BaseURL)
	}

	// сводка ares setup: base_url замаскирован, в базе настроек — сырой URL
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	t.Setenv("ARES_ROLES_FILE", "")
	for _, key := range []string{"AI_API_KEY", "ARES_API_KEY", "ARES_PROVIDER", "ARES_BASE_URL", "ARES_MODEL", "ARES_REASONING_EFFORT", "ARES_LANG"} {
		t.Setenv(key, "")
	}
	settingsDir := isolateSettings(t)
	code := 0
	out := captureStdout(t, func() {
		code = Run([]string{"setup", "--base-url", rawBase, "--api-key", "sk-setup-mask", "--yes"})
	})
	if code != 0 {
		t.Fatalf("ares setup exit = %d", code)
	}
	if strings.Contains(out, "user:pass") {
		t.Errorf("сводка setup раскрывает userinfo: %s", out)
	}
	if !strings.Contains(out, "https://***@proxy.example/v1") {
		t.Errorf("сводка setup без замаскированного base_url: %s", out)
	}
	if _, err := os.Stat(filepath.Join(settingsDir, ".env")); !os.IsNotExist(err) {
		t.Errorf("ares setup не должен писать .env: err=%v", err)
	}
	if got := settingsDBValues(t, settingsDir)["ARES_BASE_URL"]; got != rawBase {
		t.Errorf("база настроек должна хранить сырой URL: %q", got)
	}
}

func TestRunRolesErrors(t *testing.T) {
	// временный корень репозитория ARES + временный каталог настроек:
	// иначе rootDir = реальный репозиторий, а ~/.ares читается/записывается.
	root := stage2Root(t, "")
	t.Chdir(root)
	isolateSettings(t)
	t.Setenv("ARES_ROLES_FILE", filepath.Join(t.TempDir(), "missing.json"))
	if code := Run([]string{"roles"}); code == 0 {
		t.Fatal("отсутствующий ARES_ROLES_FILE должен давать ненулевой exit")
	}
	if code := Run([]string{"roles", "--bad-flag"}); code == 0 {
		t.Fatal("неизвестный флаг должен давать ненулевой exit")
	}
}
