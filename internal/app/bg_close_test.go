package app

import (
	"context"
	"encoding/json"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"

	"ares/internal/agent"
	"ares/internal/llm"
	"ares/internal/tools"
)

func TestBuildToolsUniqueNamesAndShellProcess(t *testing.T) {
	list := BuildTools()
	counts := map[string]int{}
	for _, tl := range list {
		if strings.TrimSpace(tl.Name) == "" {
			t.Errorf("пустое имя инструмента в BuildTools")
		}
		counts[tl.Name]++
	}
	for name, n := range counts {
		if n != 1 {
			t.Errorf("инструмент %q встречается в BuildTools %d раз(а), want 1", name, n)
		}
	}
	for _, want := range []string{"shell_exec", "shell_process"} {
		if counts[want] != 1 {
			t.Errorf("BuildTools: %q встречается %d раз, want 1", want, counts[want])
		}
	}
}

func appBgSleepCommand() (string, []string) {
	if runtime.GOOS == "windows" {
		return "powershell", []string{"-NoProfile", "-NonInteractive", "-Command", "[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; $ProgressPreference='SilentlyContinue'; Start-Sleep -Seconds 30"}
	}
	return "sh", []string{"-c", "sleep 30"}
}

func newBgTestRuntime(t *testing.T) *Runtime {
	t.Helper()
	root := t.TempDir() // первым: его RemoveAll выполнится ПОСЛЕ CloseAll (LIFO)
	rt, err := New(Options{
		RootDir:     root,
		Workspace:   root,
		SettingsDir: t.TempDir(),
		Env: map[string]string{
			"ARES_LANG":     "en",
			"ARES_DATA_DIR": filepath.Join(t.TempDir(), "data"),
		},
		DisableMCP: true,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(rt.Close) // зарегистрирован после t.TempDir → отработает до удаления папок
	return rt
}

func TestRuntimeCloseStopsBackgroundProcesses(t *testing.T) {
	rt := newBgTestRuntime(t)
	// Страховочная уборка: в нормальном коде rt.Close() уже вызвал идемпотентный CloseAll,
	// а если CloseAll из Runtime.Close убран/сломан — cleanup убьёт процесс, не оставляя сирот.
	t.Cleanup(func() {
		if rt.bgShells != nil {
			rt.bgShells.CloseAll()
		}
	})
	if rt.Tctx.BgShells == nil || rt.bgShells == nil {
		t.Fatal("Runtime: BgShells не настроен (Tctx.BgShells / bgShells)")
	}
	if rt.Tctx.BgShells != tools.BgShellRunner(rt.bgShells) {
		t.Fatalf("Tctx.BgShells и rt.bgShells — разные менеджеры")
	}
	name, args := appBgSleepCommand()
	id, err := rt.Tctx.BgShells.Start(context.Background(), name, args, rt.RootDir)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	// Процесс жив сразу после Start (30-секундный сон ещё идёт): ждать вывода/маркера
	// из PowerShell нельзя — на нагруженном CI он может не успеть напечатать маркер.
	running, err := rt.Tctx.BgShells.Output(id)
	if err != nil {
		t.Fatalf("Output после Start: %v", err)
	}
	if !strings.Contains(running, "status: running") {
		t.Fatalf("сразу после Start процесс не running: %q", running)
	}

	// Close синхронно останавливает все живые фоновые процессы.
	rt.Close()
	after, err := rt.Tctx.BgShells.Output(id)
	if err != nil {
		t.Fatalf("Output после Close: %v", err)
	}
	if !strings.Contains(after, "status: exited") {
		t.Fatalf("после Close процесс ещё жив: %q", after)
	}
	// Повторный Close безопасен (идемпотентный CloseAll).
	rt.Close()
	// После Close новые фоновые процессы не запускаются.
	if _, err := rt.Tctx.BgShells.Start(context.Background(), name, args, rt.RootDir); err == nil {
		t.Errorf("Start после Close должен вернуть ошибку")
	}
}

// bgAgentFakeLLM — fake LLM для сквозного теста: шаг 0 вызывает shell_exec с
// background:true, шаг 1 — shell_process по id из результата, шаг 2 — финальный текст.
type bgAgentFakeLLM struct {
	mu          sync.Mutex
	calls       int
	command     string
	seenTools   []string
	startResult string
	outputRes   string
	startID     string
}

var bgAgentIDRe = regexp.MustCompile(`id: ([0-9a-f]+)`)

func (f *bgAgentFakeLLM) Chat(_ context.Context, messages []llm.Message, opts llm.ChatOptions) (*llm.ChatResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	call := f.calls
	f.calls++
	if call == 0 {
		for _, tl := range opts.Tools {
			f.seenTools = append(f.seenTools, tl.Function.Name)
		}
	}
	switch call {
	case 0:
		argsJSON, _ := json.Marshal(map[string]any{"command": f.command, "background": true})
		return &llm.ChatResponse{Message: llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{{
			ID: "call_bg_start", Type: "function", Function: llm.FunctionCall{Name: "shell_exec", Arguments: string(argsJSON)},
		}}}, FinishReason: "tool_calls"}, nil
	case 1:
		for _, m := range messages {
			if m.Role == "tool" && m.ToolCallID == "call_bg_start" {
				f.startResult = m.Content
				if mm := bgAgentIDRe.FindStringSubmatch(m.Content); mm != nil {
					f.startID = mm[1]
				}
			}
		}
		if f.startID == "" {
			return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: "no-id"}, FinishReason: "stop"}, nil
		}
		argsJSON, _ := json.Marshal(map[string]any{"id": f.startID, "action": "output"})
		return &llm.ChatResponse{Message: llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{{
			ID: "call_bg_output", Type: "function", Function: llm.FunctionCall{Name: "shell_process", Arguments: string(argsJSON)},
		}}}, FinishReason: "tool_calls"}, nil
	default:
		for _, m := range messages {
			if m.Role == "tool" && m.ToolCallID == "call_bg_output" {
				f.outputRes = m.Content
			}
		}
		return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: "bg turn done"}, FinishReason: "stop"}, nil
	}
}

func TestAgentRunDeliversBgShellsAndTools(t *testing.T) {
	rt := newBgTestRuntime(t)
	fake := &bgAgentFakeLLM{}
	if runtime.GOOS == "windows" {
		fake.command = "Write-Output 'agent-bg-marker'; Start-Sleep -Seconds 30"
	} else {
		fake.command = "echo agent-bg-marker; sleep 30"
	}
	rt.llmFactory = func(role agent.RoleName, model string) agent.LlmLike {
		if role == agent.RoleWorker {
			return fake
		}
		return &recordingLLM{role: role, model: model}
	}
	system, err := rt.NewAgentSystem(nil)
	if err != nil {
		t.Fatalf("NewAgentSystem: %v", err)
	}
	sess, err := rt.Storage.CreateSession("bg-agent", "worker", "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	out, err := system.Run(context.Background(), agent.RoleWorker, "run a background shell command and read its output", agent.RunOptions{SessionID: sess.ID})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Text != "bg turn done" {
		t.Fatalf("outcome.Text = %q", out.Text)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	seen := map[string]bool{}
	for _, n := range fake.seenTools {
		seen[n] = true
	}
	for _, want := range []string{"shell_exec", "shell_process"} {
		if !seen[want] {
			t.Errorf("модель хода worker не видит инструмент %q (видит: %v)", want, fake.seenTools)
		}
	}
	if !strings.Contains(fake.startResult, "background process started (id: ") || strings.Contains(fake.startResult, "Error:") {
		t.Errorf("результат shell_exec(background) = %q", fake.startResult)
	}
	if fake.startID == "" {
		t.Fatalf("id фонового процесса не разобран из %q", fake.startResult)
	}
	if strings.Contains(fake.outputRes, "Error:") || !strings.Contains(fake.outputRes, "status:") {
		t.Errorf("результат shell_process = %q, want status без Error:", fake.outputRes)
	}
	// Завершаем процесс до конца теста (Cleanup(rt.Close) — страховка).
	stopOut, err := rt.Tctx.BgShells.Stop(fake.startID)
	if err != nil || !strings.Contains(stopOut, "status: exited") {
		t.Errorf("Stop(%s) = %q, %v", fake.startID, stopOut, err)
	}
}
