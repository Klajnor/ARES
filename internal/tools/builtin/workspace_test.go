package builtin

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"ares/internal/fsutil"
	"ares/internal/llm"
	"ares/internal/storage"
	"ares/internal/tools"
)

// extractPrintedCwd возвращает напечатанный командой cwd из вывода shell_exec
// (успешный вывод = "exit code: 0\n" + вывод команды).
func extractPrintedCwd(t *testing.T, out string) string {
	t.Helper()
	const prefix = "exit code: 0\n"
	if !strings.HasPrefix(out, prefix) {
		t.Fatalf("неожиданный вывод shell_exec: %q", out)
	}
	return strings.TrimSpace(strings.TrimPrefix(out, prefix))
}

func workspaceCtx(root, ws string) tools.ToolContext {
	return tools.ToolContext{
		RootDir:      root,
		WorkspaceDir: ws,
		DataDir:      filepath.Join(root, "data"),
		KnowledgeDir: filepath.Join(root, "data", "knowledge"),
	}
}

func TestWorkspaceToolsOutsideAresRoot(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	ws := t.TempDir()
	outside := t.TempDir()
	ctx := workspaceCtx(root, ws)
	wsTools := WorkspaceTools()
	write := findTool(t, wsTools, "workspace_write")
	read := findTool(t, wsTools, "workspace_read")
	list := findTool(t, wsTools, "workspace_list")

	// запись/чтение вне корня ARES — можно
	out, err := write.Execute(context.Background(), map[string]any{"path": "src/a.txt", "content": "привет\nмир\n"}, ctx)
	if err != nil {
		t.Fatalf("workspace_write: %v", err)
	}
	if !strings.Contains(out, "Записано: src/a.txt") {
		t.Errorf("вывод = %q", out)
	}
	got, err := os.ReadFile(filepath.Join(ws, "src", "a.txt"))
	if err != nil || string(got) != "привет\nмир\n" {
		t.Fatalf("содержимое = %q, %v", got, err)
	}
	out, err = read.Execute(context.Background(), map[string]any{"path": "src/a.txt", "start_line": 1.0, "end_line": 1.0}, ctx)
	if err != nil || !strings.Contains(out, "1: привет") || strings.Contains(out, "2: мир") {
		t.Errorf("workspace_read = %q, %v", out, err)
	}
	if _, err := os.Stat(filepath.Join(ws, "src", "a.txt")); err != nil {
		t.Error("файл не создан в workspace")
	}
	if _, err := os.Stat(filepath.Join(root, "src", "a.txt")); err == nil {
		t.Error("файл не должен появляться в корне ARES")
	}
	out, err = list.Execute(context.Background(), map[string]any{}, ctx)
	if err != nil || !strings.Contains(out, "src/") {
		t.Errorf("workspace_list = %q, %v", out, err)
	}

	// guard: выход за workspace, абсолютные пути, junction наружу
	if err := os.MkdirAll(filepath.Join(ws, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(ws, ".git", "config"), "x")
	outsideTarget := filepath.Join(outside, "out")
	if err := os.MkdirAll(outsideTarget, 0o755); err != nil {
		t.Fatal(err)
	}
	makeJunction(t, outsideTarget, filepath.Join(ws, "escape"))
	makeJunction(t, filepath.Join(ws, ".git"), filepath.Join(ws, "innocent"))

	forbiddenWrites := []string{
		"../escape.txt", "src/../../escape.txt", filepath.Join(outside, "evil.txt"),
		"escape/x.txt", "innocent/config", ".git/hooks/x", ".GIT/x",
		".env", ".env.local", ".envrc", "sub/.env", "",
	}
	for _, rel := range forbiddenWrites {
		if _, err := write.Execute(context.Background(), map[string]any{"path": rel, "content": "x"}, ctx); err == nil {
			t.Errorf("workspace_write(%q) должен быть запрещён", rel)
		}
	}
	if _, err := read.Execute(context.Background(), map[string]any{"path": "escape/out.txt"}, ctx); err == nil {
		t.Error("workspace_read через junction наружу должен быть запрещён")
	}
	if _, err := list.Execute(context.Background(), map[string]any{"path": "escape"}, ctx); err == nil {
		t.Error("workspace_list через junction наружу должен быть запрещён")
	}
	if _, err := read.Execute(context.Background(), map[string]any{"path": "../x"}, ctx); err == nil {
		t.Error("workspace_read вне workspace должен быть запрещён")
	}
	// .git в листинге скрыт
	if out, _ := list.Execute(context.Background(), map[string]any{}, ctx); strings.Contains(out, ".git") {
		t.Errorf("листинг не должен показывать .git: %q", out)
	}
	// временных файлов не осталось
	_ = filepath.WalkDir(ws, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.Contains(d.Name(), ".tmp-") {
			t.Errorf("остался временный файл %s", path)
		}
		return nil
	})
}

func TestWorkspaceWriteProtectsDataDirs(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	ws := t.TempDir()
	// dataDir/knowledgeDir из конфига пересекаются с workspace
	ctx := tools.ToolContext{
		RootDir:      root,
		WorkspaceDir: ws,
		DataDir:      filepath.Join(ws, "store"),
		KnowledgeDir: filepath.Join(ws, "kb"),
	}
	write := findTool(t, WorkspaceTools(), "workspace_write")
	for _, rel := range []string{"store/x.txt", "store/new/y.txt", "kb/note.md", "kb/sub/note.md"} {
		if _, err := write.Execute(context.Background(), map[string]any{"path": rel, "content": "x"}, ctx); err == nil {
			t.Errorf("запись в каталог данных %q должна быть запрещена", rel)
		}
	}
	for _, rel := range []string{"data/x.txt", "src/main.go"} {
		if _, err := write.Execute(context.Background(), map[string]any{"path": rel, "content": "ok"}, ctx); err != nil {
			t.Errorf("workspace_write(%q) должен быть разрешён: %v", rel, err)
		}
	}
	// junction внутри workspace на dataDir тоже не обходит запрет
	if err := os.MkdirAll(filepath.Join(ws, "store"), 0o755); err != nil {
		t.Fatal(err)
	}
	makeJunction(t, filepath.Join(ws, "store"), filepath.Join(ws, "linkstore"))
	if _, err := write.Execute(context.Background(), map[string]any{"path": "linkstore/x.txt", "content": "x"}, ctx); err == nil {
		t.Error("запись через junction на dataDir должна быть запрещена")
	}
}

func TestWorkspaceToolsMultiRoot(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	dirA := t.TempDir()
	dirB := t.TempDir()
	outside := t.TempDir()
	ctx := tools.ToolContext{
		RootDir:       root,
		WorkspaceDir:  dirA,
		WorkspaceDirs: []string{dirA, dirB},
		DataDir:       filepath.Join(dirB, "store"),
		KnowledgeDir:  filepath.Join(dirB, "kb"),
	}
	wsTools := WorkspaceTools()
	write := findTool(t, wsTools, "workspace_write")
	read := findTool(t, wsTools, "workspace_read")
	list := findTool(t, wsTools, "workspace_list")

	// относительный путь — от корня по умолчанию (dirA)
	if _, err := write.Execute(context.Background(), map[string]any{"path": "src/a.txt", "content": "alpha"}, ctx); err != nil {
		t.Fatalf("write relative: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(dirA, "src", "a.txt")); err != nil || string(got) != "alpha" {
		t.Fatalf("dirA файл = %q, %v", got, err)
	}
	// абсолютный путь внутри dirB разрешён
	bFile := filepath.Join(dirB, "src", "b.txt")
	if _, err := write.Execute(context.Background(), map[string]any{"path": bFile, "content": "beta"}, ctx); err != nil {
		t.Fatalf("write dirB: %v", err)
	}
	if got, err := os.ReadFile(bFile); err != nil || string(got) != "beta" {
		t.Fatalf("dirB файл = %q, %v", got, err)
	}
	if out, err := read.Execute(context.Background(), map[string]any{"path": bFile}, ctx); err != nil || !strings.Contains(out, "1: beta") {
		t.Errorf("read dirB = %q, %v", out, err)
	}
	if out, err := list.Execute(context.Background(), map[string]any{"path": dirB}, ctx); err != nil || !strings.Contains(out, "src/") {
		t.Errorf("list dirB = %q, %v", out, err)
	}
	if out, err := list.Execute(context.Background(), map[string]any{}, ctx); err != nil || !strings.Contains(out, "src/") {
		t.Errorf("list default = %q, %v", out, err)
	}

	// вне разрешённых корней — запрещено
	for _, p := range []string{filepath.Join(outside, "evil.txt"), "../escape.txt", filepath.Join(root, "evil.txt")} {
		if _, err := write.Execute(context.Background(), map[string]any{"path": p, "content": "x"}, ctx); err == nil {
			t.Errorf("write(%q) вне корней должен быть запрещён", p)
		}
		if _, err := read.Execute(context.Background(), map[string]any{"path": p}, ctx); err == nil {
			t.Errorf("read(%q) вне корней должен быть запрещён", p)
		}
	}

	// запреты записи действуют и в dirB
	for _, p := range []string{
		filepath.Join(dirB, ".git", "config"),
		filepath.Join(dirB, ".env"),
		filepath.Join(dirB, "sub", ".env.local"),
		filepath.Join(dirB, "store", "x.txt"),
		filepath.Join(dirB, "kb", "note.md"),
	} {
		if _, err := write.Execute(context.Background(), map[string]any{"path": p, "content": "x"}, ctx); err == nil {
			t.Errorf("write(%q) в dirB должен быть запрещён", p)
		}
	}

	// junction в dirB наружу запрещён
	if err := os.MkdirAll(filepath.Join(dirB, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	makeJunction(t, outside, filepath.Join(dirB, "escape"))
	if _, err := write.Execute(context.Background(), map[string]any{"path": filepath.Join(dirB, "escape", "x.txt"), "content": "x"}, ctx); err == nil {
		t.Error("write через junction в dirB должен быть запрещён")
	}
	if _, err := read.Execute(context.Background(), map[string]any{"path": filepath.Join(dirB, "escape", "x.txt")}, ctx); err == nil {
		t.Error("read через junction в dirB должен быть запрещён")
	}
	if _, err := list.Execute(context.Background(), map[string]any{"path": filepath.Join(dirB, "escape")}, ctx); err == nil {
		t.Error("list через junction в dirB должен быть запрещён")
	}
}

func TestWorkspaceToolsDirsFallback(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	dirA := t.TempDir()
	dirB := t.TempDir()
	write := findTool(t, WorkspaceTools(), "workspace_write")
	// WorkspaceDirs пуст → используется WorkspaceDir
	ctx := workspaceCtx(root, dirA)
	if _, err := write.Execute(context.Background(), map[string]any{"path": "fallback.txt", "content": "ok"}, ctx); err != nil {
		t.Fatalf("write при пустом WorkspaceDirs: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dirA, "fallback.txt")); err != nil {
		t.Errorf("файл не в WorkspaceDir: %v", err)
	}
	// WorkspaceDir пуст → первый элемент WorkspaceDirs
	ctx2 := tools.ToolContext{RootDir: root, WorkspaceDirs: []string{dirB}, DataDir: filepath.Join(root, "data"), KnowledgeDir: filepath.Join(root, "data", "knowledge")}
	if _, err := write.Execute(context.Background(), map[string]any{"path": "only.txt", "content": "ok"}, ctx2); err != nil {
		t.Fatalf("write при пустом WorkspaceDir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dirB, "only.txt")); err != nil {
		t.Errorf("файл не в первом WorkspaceDirs: %v", err)
	}
}

func TestShellExecCwdWorkspace(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	ws := t.TempDir()
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(ws, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	makeJunction(t, outside, filepath.Join(ws, "link"))
	ctx := workspaceCtx(root, ws)
	shell := ShellTool()

	printCwd := shellTestCommand(`(Get-Location).Path`, `pwd`)
	// по умолчанию cwd = workspace
	out, err := shell.Execute(context.Background(), map[string]any{"command": printCwd}, ctx)
	if err != nil {
		t.Fatalf("shell_exec в workspace: %v", err)
	}
	if !fsutil.SamePath(extractPrintedCwd(t, out), ws) {
		t.Errorf("cwd по умолчанию не workspace: %q (ws=%s)", out, ws)
	}
	// относительный cwd внутри workspace
	out, err = shell.Execute(context.Background(), map[string]any{"command": printCwd, "cwd": "sub"}, ctx)
	if err != nil || !fsutil.SamePath(extractPrintedCwd(t, out), filepath.Join(ws, "sub")) {
		t.Errorf("cwd=sub: %q, %v", out, err)
	}
	// абсолютный cwd внутри корня ARES разрешён
	if err := os.MkdirAll(filepath.Join(root, "tmp"), 0o755); err != nil {
		t.Fatal(err)
	}
	out, err = shell.Execute(context.Background(), map[string]any{"command": printCwd, "cwd": filepath.Join(root, "tmp")}, ctx)
	if err != nil || !fsutil.SamePath(extractPrintedCwd(t, out), filepath.Join(root, "tmp")) {
		t.Errorf("cwd в корне ARES: %q, %v", out, err)
	}
	// junction наружу и выход за пределы запрещены
	if _, err := shell.Execute(context.Background(), map[string]any{"command": printCwd, "cwd": "link"}, ctx); err == nil {
		t.Error("cwd через junction наружу должен быть запрещён")
	}
	if _, err := shell.Execute(context.Background(), map[string]any{"command": printCwd, "cwd": filepath.Join(outside)}, ctx); err == nil {
		t.Error("cwd вне workspace и корня ARES должен быть запрещён")
	}
	if _, err := shell.Execute(context.Background(), map[string]any{"command": printCwd, "cwd": "../.."}, ctx); err == nil {
		t.Error("cwd ../.. должен быть запрещён")
	}
}

func TestShellExecCwdMultiRoot(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	dirA := t.TempDir()
	dirB := t.TempDir()
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dirA, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "tmp"), 0o755); err != nil {
		t.Fatal(err)
	}
	makeJunction(t, outside, filepath.Join(dirB, "link"))
	ctx := tools.ToolContext{
		RootDir:       root,
		WorkspaceDir:  dirA,
		WorkspaceDirs: []string{dirA, dirB},
		DataDir:       filepath.Join(root, "data"),
		KnowledgeDir:  filepath.Join(root, "data", "knowledge"),
	}
	shell := ShellTool()
	printCwd := shellTestCommand(`(Get-Location).Path`, `pwd`)

	// по умолчанию cwd — первый/основной workspace (dirA)
	out, err := shell.Execute(context.Background(), map[string]any{"command": printCwd}, ctx)
	if err != nil || !fsutil.SamePath(extractPrintedCwd(t, out), dirA) {
		t.Errorf("cwd по умолчанию не dirA: %q, %v", out, err)
	}
	// relative from default root
	if out, err := shell.Execute(context.Background(), map[string]any{"command": printCwd, "cwd": "sub"}, ctx); err != nil || !fsutil.SamePath(extractPrintedCwd(t, out), filepath.Join(dirA, "sub")) {
		t.Errorf("cwd=sub: %q, %v", out, err)
	}
	// абсолютный cwd внутри dirB разрешён
	if out, err := shell.Execute(context.Background(), map[string]any{"command": printCwd, "cwd": dirB}, ctx); err != nil || !fsutil.SamePath(extractPrintedCwd(t, out), dirB) {
		t.Errorf("cwd=dirB: %q, %v", out, err)
	}
	// cwd внутри корня ARES разрешён
	if out, err := shell.Execute(context.Background(), map[string]any{"command": printCwd, "cwd": filepath.Join(root, "tmp")}, ctx); err != nil || !fsutil.SamePath(extractPrintedCwd(t, out), filepath.Join(root, "tmp")) {
		t.Errorf("cwd в корне ARES: %q, %v", out, err)
	}
	// вне всех корней и junction наружу — запрещены
	if _, err := shell.Execute(context.Background(), map[string]any{"command": printCwd, "cwd": outside}, ctx); err == nil {
		t.Error("cwd вне всех корней должен быть запрещён")
	}
	if _, err := shell.Execute(context.Background(), map[string]any{"command": printCwd, "cwd": "../.."}, ctx); err == nil {
		t.Error("cwd ../.. должен быть запрещён")
	}
	if _, err := shell.Execute(context.Background(), map[string]any{"command": printCwd, "cwd": filepath.Join(dirB, "link")}, ctx); err == nil {
		t.Error("cwd через junction наружу в dirB должен быть запрещён")
	}
}

func TestUsageStatsTool(t *testing.T) {
	t.Parallel()
	dataDir := t.TempDir()
	store := storage.New(dataDir)
	parent, err := store.CreateSession("root", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	child, _ := store.CreateSession("child", "worker", parent.ID)
	grand, _ := store.CreateSession("grand", "reviewer", child.ID)
	other, _ := store.CreateSession("other", "orchestrator", "")

	_ = store.AddUsage(parent.ID, llm.UsageRecord{Role: "orchestrator", Provider: "openai", Model: "deepseek-flash", ReasoningEffort: "high", PromptTokens: 10, CompletionTokens: 5, ReasoningTokens: 2, TotalTokens: 15, DurationMs: 100, Timestamp: "2026-01-01T00:00:01.000000000Z"})
	_ = store.AddUsage(child.ID, llm.UsageRecord{Role: "worker", Provider: "anthropic", Model: "claude-sonnet-4-5", PromptTokens: 20, CompletionTokens: 10, TotalTokens: 30, DurationMs: 200, Timestamp: "2026-01-01T00:00:02.000000000Z"})
	_ = store.AddUsage(grand.ID, llm.UsageRecord{Role: "reviewer", Provider: "openai", Model: "deepseek-flash", PromptTokens: 1, CompletionTokens: 1, TotalTokens: 2, DurationMs: 50, Timestamp: "2026-01-01T00:00:03.000000000Z"})
	_ = store.AddUsage(other.ID, llm.UsageRecord{Role: "orchestrator", Provider: "openai", Model: "other-model", PromptTokens: 999, CompletionTokens: 999, TotalTokens: 1998, DurationMs: 999})

	ctx := tools.ToolContext{RootDir: t.TempDir(), WorkspaceDir: t.TempDir(), DataDir: dataDir, KnowledgeDir: filepath.Join(dataDir, "knowledge"), SessionID: parent.ID, Role: "orchestrator"}
	tool := UsageStatsTool()
	out, err := tool.Execute(context.Background(), map[string]any{}, ctx)
	if err != nil {
		t.Fatalf("usage_stats: %v", err)
	}
	var stats storage.UsageStats
	if err := json.Unmarshal([]byte(out), &stats); err != nil {
		t.Fatalf("usage_stats вернул не JSON: %v\n%s", err, out)
	}
	if stats.SessionID != parent.ID || stats.Sessions != 3 {
		t.Errorf("session/sessions = %q/%d", stats.SessionID, stats.Sessions)
	}
	if stats.Totals.Calls != 3 || stats.Totals.PromptTokens != 31 || stats.Totals.CompletionTokens != 16 || stats.Totals.ReasoningTokens != 2 || stats.Totals.TotalTokens != 47 || stats.Totals.DurationMs != 350 {
		t.Errorf("totals = %+v", stats.Totals)
	}
	if stats.ByRole["worker"] == nil || stats.ByRole["worker"].Calls != 1 || stats.ByRole["worker"].TotalTokens != 30 {
		t.Errorf("by_role = %+v", stats.ByRole)
	}
	if stats.ByProvider["anthropic"] == nil || stats.ByProvider["anthropic"].TotalTokens != 30 {
		t.Errorf("by_provider = %+v", stats.ByProvider)
	}
	if stats.ByModel["deepseek-flash"] == nil || stats.ByModel["deepseek-flash"].Calls != 2 {
		t.Errorf("by_model = %+v", stats.ByModel)
	}
	if stats.ByReasoningEffort["high"] == nil || stats.ByReasoningEffort["high"].Calls != 1 {
		t.Errorf("by_reasoning_effort = %+v", stats.ByReasoningEffort)
	}
	if strings.Join(stats.Providers, ",") != "anthropic,openai" || strings.Join(stats.Models, ",") != "claude-sonnet-4-5,deepseek-flash" || strings.Join(stats.ReasoningEfforts, ",") != "high" {
		t.Errorf("models/providers/efforts = %v / %v / %v", stats.Models, stats.Providers, stats.ReasoningEfforts)
	}
	if stats.StartedAt != "2026-01-01T00:00:01.000000000Z" || stats.EndedAt != "2026-01-01T00:00:03.000000000Z" {
		t.Errorf("started/ended = %q / %q", stats.StartedAt, stats.EndedAt)
	}
	if strings.Contains(out, "other-model") || stats.ByModel["other-model"] != nil {
		t.Errorf("usage_stats захватил чужую сессию (модель): %s", out)
	}
	// Суммы чужой сессии не должны попасть в итоги/разбивку (без голых цифр в выводе:
	// они могут случайно встретиться в hex-id сессии).
	if strings.Contains(out, `"total_tokens":1998`) || strings.Contains(out, `"duration_ms":999`) ||
		strings.Contains(out, `"duration_ms": 999`) || strings.Contains(out, `"total_tokens": 1998`) {
		t.Errorf("usage_stats захватил чужие токены/длительность: %s", out)
	}
	if stats.ByModel["other-model"] != nil {
		t.Errorf("by_model содержит чужую модель: %+v", stats.ByModel)
	}

	// без SessionID — понятная ошибка
	if _, err := tool.Execute(context.Background(), map[string]any{}, tools.ToolContext{DataDir: dataDir}); err == nil {
		t.Error("usage_stats без сессии должен быть ошибкой")
	}
}

func TestUsageStatsFallbackToMessagesTime(t *testing.T) {
	t.Parallel()
	dataDir := t.TempDir()
	store := storage.New(dataDir)
	s, _ := store.CreateSession("s", "orchestrator", "")
	_ = store.AddMessage(s.ID, llm.Message{Role: "user", Content: "привет"})
	stats, err := store.UsageStats(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Totals.Calls != 0 || stats.StartedAt == "" || stats.EndedAt == "" {
		t.Errorf("fallback по сообщениям: %+v", stats)
	}
	if runtime.GOOS == "windows" && stats.StartedAt > stats.EndedAt {
		t.Errorf("started > ended: %q > %q", stats.StartedAt, stats.EndedAt)
	}
}
