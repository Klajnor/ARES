package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"ares/internal/agent"
	"ares/internal/config"
	"ares/internal/llm"
	"ares/internal/permissions"
	"ares/internal/settings"
	"ares/internal/tools"
)

type appPermStep struct {
	text  string
	calls []llm.ToolCall
}

type appPermFakeLLM struct {
	mu    sync.Mutex
	steps []appPermStep
	idx   int
	reqs  [][]llm.Message
}

func (f *appPermFakeLLM) Chat(_ context.Context, messages []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reqs = append(f.reqs, append([]llm.Message(nil), messages...))
	i := f.idx
	if i >= len(f.steps) {
		i = len(f.steps) - 1
	} else {
		f.idx++
	}
	st := f.steps[i]
	return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: st.text, ToolCalls: st.calls}, FinishReason: "stop"}, nil
}

func appPermShellCall(id, cmd string) llm.ToolCall {
	b, _ := json.Marshal(map[string]string{"command": cmd})
	return llm.ToolCall{ID: id, Type: "function", Function: llm.FunctionCall{Name: "shell_exec", Arguments: string(b)}}
}

func appPermMarkerCmd() string {
	if runtime.GOOS == "windows" {
		return "Set-Content -Path marker.txt -Value pwned"
	}
	return "printf pwned > marker.txt"
}

func appPermTwoStep(cmd string) []appPermStep {
	return []appPermStep{
		{calls: []llm.ToolCall{appPermShellCall("call-1", cmd)}},
		{text: "understood"},
	}
}

func newPermRuntime(t *testing.T, factory func(role agent.RoleName, model string) agent.LlmLike) (*Runtime, string, string) {
	t.Helper()
	clearProviderKeyEnv(t)
	settingsDir := t.TempDir()
	env := appTestFixture(t, settingsDir, "", "")
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rt, err := New(Options{RootDir: root, Workspace: root, SettingsDir: settingsDir, Env: env, LLMFactory: factory})
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	t.Cleanup(rt.Close)
	return rt, root, settingsDir
}

// TestPermissionsPolicyRuntimePersistenceAndValidation: пустая БД = allow all; сохранение
// валидирует/нормализует и живо применяет; битый JSON в БД → Load возвращает ошибку,
// а permissionManager деградирует к пустой политике (allow) без паники.
func TestPermissionsPolicyRuntimePersistenceAndValidation(t *testing.T) {
	rt, _, settingsDir := newPermRuntime(t, nil)
	if p, err := rt.LoadPermissionsPolicy(); err != nil || len(p.Rules) != 0 || p.ReadOnlyShell != "" {
		t.Fatalf("пустая политика: %+v, %v", p, err)
	}
	if got := rt.PermissionManager().Decide("shell_exec", "worker", "", map[string]any{"command": "rm -rf x"}); got != permissions.ActionAllow {
		t.Fatalf("дефолт пустой политики: %s, want allow", got)
	}
	// Невалидная политика отклоняется без записи и без изменения живого менеджера.
	if err := rt.SavePermissionsPolicy(permissions.Policy{Rules: []permissions.Rule{{Tool: "", Action: permissions.ActionAsk}}}); err == nil {
		t.Fatal("ожидалась ошибка валидации")
	}
	if got := rt.PermissionManager().Decide("shell_exec", "worker", "", map[string]any{"command": "ls"}); got != permissions.ActionAllow {
		t.Errorf("после невалидного Save политика изменилась: %s", got)
	}
	if p, _ := rt.LoadPermissionsPolicy(); len(p.Rules) != 0 {
		t.Errorf("невалидная политика попала в БД: %+v", p)
	}

	valid := permissions.Policy{
		Rules:         []permissions.Rule{{Tool: "shell_exec", Action: permissions.ActionAsk}},
		ReadOnlyShell: " ALLOW ",
	}
	if err := rt.SavePermissionsPolicy(valid); err != nil {
		t.Fatalf("SavePermissionsPolicy: %v", err)
	}
	p, err := rt.LoadPermissionsPolicy()
	if err != nil {
		t.Fatalf("LoadPermissionsPolicy: %v", err)
	}
	if len(p.Rules) != 1 || p.Rules[0].Action != permissions.ActionAsk || p.ReadOnlyShell != "" {
		t.Errorf("загруженная политика = %+v, want ask rule + normalized read_only_shell empty", p)
	}
	if got := rt.PermissionManager().Decide("shell_exec", "worker", "", map[string]any{"command": "ls"}); got != permissions.ActionAsk {
		t.Errorf("живое применение ask: %s", got)
	}
	if got := rt.PermissionManager().Decide("shell_exec", "reviewer", "", map[string]any{"command": "ls"}); got != permissions.ActionAsk {
		t.Errorf("reviewer shell ask: %s", got)
	}
	// SafePreset сохраняется и читается.
	if err := rt.SavePermissionsPolicy(permissions.SafePreset()); err != nil {
		t.Fatalf("SavePermissionsPolicy(SafePreset): %v", err)
	}
	p, err = rt.LoadPermissionsPolicy()
	if err != nil {
		t.Fatalf("LoadPermissionsPolicy(SafePreset): %v", err)
	}
	if len(p.Rules) != len(permissions.SafePreset().Rules) {
		t.Errorf("SafePreset rules = %d, want %d", len(p.Rules), len(permissions.SafePreset().Rules))
	}
	if got := rt.PermissionManager().Decide("self_reset", "worker", "", nil); got != permissions.ActionDeny {
		t.Errorf("SafePreset live self_reset = %s, want deny", got)
	}
	if _, err := os.Stat(config.SettingsDBPath(settingsDir)); err != nil {
		t.Errorf("SavePermissionsPolicy не создал ares.db: %v", err)
	}

	// Битый JSON в БД.
	db, err := settings.Open(config.SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatalf("settings.Open: %v", err)
	}
	if err := db.Set(permissionsSettingKey, "{not-json"); err != nil {
		t.Fatalf("db.Set: %v", err)
	}
	_ = db.Close()
	rt2, _, _ := newPermRuntimeSharedDir(t, settingsDir)
	if _, err := rt2.LoadPermissionsPolicy(); err == nil {
		t.Error("LoadPermissionsPolicy должен вернуть ошибку на битом JSON")
	}
	// Безопасная деградация: менеджер не паникует и работает как allow-all.
	if got := rt2.PermissionManager().Decide("shell_exec", "worker", "", map[string]any{"command": "rm -rf x"}); got != permissions.ActionAllow {
		t.Errorf("битый JSON должен деградировать в allow: %s", got)
	}
	if _, err := rt2.NewAgentSystem(nil); err != nil {
		t.Errorf("NewAgentSystem после битого JSON: %v", err)
	}
}

// newPermRuntimeSharedDir — рантайм с заданным settingsDir (для проверки загрузки из БД).
func newPermRuntimeSharedDir(t *testing.T, settingsDir string) (*Runtime, string, string) {
	t.Helper()
	env := appTestFixture(t, settingsDir, "", "")
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rt, err := New(Options{RootDir: root, Workspace: root, SettingsDir: settingsDir, Env: env})
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	t.Cleanup(rt.Close)
	return rt, root, settingsDir
}

// TestPermissionsRuntimeLiveAndSharedAcrossAgentSystems: грант «на сессию» живёт в
// общем Manager Runtime (переживает новый AgentSystem на следующий ход), deny из
// SavePermissionsPolicy живо перекрывает грант на уже созданном AgentSystem, а другая
// сессия по-прежнему спрашивает пользователя.
func TestPermissionsRuntimeLiveAndSharedAcrossAgentSystems(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	cmd := appPermMarkerCmd()
	var fake1 *appPermFakeLLM
	rt, dir, _ := newPermRuntime(t, func(agent.RoleName, string) agent.LlmLike {
		if fake1 == nil {
			fake1 = &appPermFakeLLM{steps: append(appPermTwoStep(cmd), appPermTwoStep(cmd)...)}
		}
		return fake1
	})
	if err := rt.SavePermissionsPolicy(permissions.Policy{Rules: []permissions.Rule{{Tool: "shell_exec", Action: permissions.ActionAsk}}}); err != nil {
		t.Fatalf("SavePermissionsPolicy ask: %v", err)
	}
	sess, err := rt.Storage.CreateSession("perm", string(agent.RoleOrchestrator), "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	sys1, err := rt.NewAgentSystem(nil)
	if err != nil {
		t.Fatalf("NewAgentSystem: %v", err)
	}
	var mu sync.Mutex
	asked := 0
	cb := func(context.Context, tools.PermissionRequest) (tools.PermissionDecision, error) {
		mu.Lock()
		asked++
		n := asked
		mu.Unlock()
		if n == 1 {
			return tools.PermissionSession, nil
		}
		return tools.PermissionDeny, nil
	}
	// Ход 1: ask → пользователь разрешил на сессию → инструмент выполнены.
	out1, err := sys1.Run(context.Background(), agent.RoleOrchestrator, "do", agent.RunOptions{SessionID: sess.ID, AskPermission: cb})
	if err != nil {
		t.Fatalf("Run 1: %v", err)
	}
	if out1.StopReason != agent.StopFinal {
		t.Fatalf("Run 1 outcome = %+v", out1)
	}
	marker := filepath.Join(dir, "marker.txt")
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("ход 1: инструмент не выполнен после PermissionSession: %v", err)
	}
	// Ход 2 на ТОМ ЖЕ AgentSystem: политика ужесточена до deny → блок без callback.
	_ = os.Remove(marker)
	if err := rt.SavePermissionsPolicy(permissions.Policy{Rules: []permissions.Rule{{Tool: "shell_exec", Action: permissions.ActionDeny}}}); err != nil {
		t.Fatalf("SavePermissionsPolicy deny: %v", err)
	}
	if _, err := sys1.Run(context.Background(), agent.RoleOrchestrator, "do", agent.RunOptions{SessionID: sess.ID, AskPermission: cb}); err != nil {
		t.Fatalf("Run 2: %v", err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("ход 2: deny не перекрыл сессионный грант (маркер создан)")
	}
	mu.Lock()
	if asked != 1 {
		t.Errorf("callback calls после deny = %d, want 1 (deny не спрашивает)", asked)
	}
	mu.Unlock()

	// Политика снова ask, НОВЫЙ AgentSystem на следующий ход той же сессии:
	// сессионный грант сохранён в общем Manager → callback не вызывается.
	if err := rt.SavePermissionsPolicy(permissions.Policy{Rules: []permissions.Rule{{Tool: "shell_exec", Action: permissions.ActionAsk}}}); err != nil {
		t.Fatalf("SavePermissionsPolicy ask2: %v", err)
	}
	newAsked := 0
	fake2 := &appPermFakeLLM{steps: appPermTwoStep(cmd)}
	rt.llmFactory = func(agent.RoleName, string) agent.LlmLike { return fake2 }
	sys2, err := rt.NewAgentSystem(nil)
	if err != nil {
		t.Fatalf("NewAgentSystem 2: %v", err)
	}
	cb2 := func(context.Context, tools.PermissionRequest) (tools.PermissionDecision, error) {
		newAsked++
		return tools.PermissionDeny, nil
	}
	if _, err := sys2.Run(context.Background(), agent.RoleOrchestrator, "do", agent.RunOptions{SessionID: sess.ID, AskPermission: cb2}); err != nil {
		t.Fatalf("Run 3: %v", err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("ход 3: грант сессии не пережил новый AgentSystem: %v", err)
	}
	if newAsked != 0 {
		t.Errorf("callback нового AgentSystem вызван %d раз, want 0 (грант сессии в Manager Runtime)", newAsked)
	}

	// Другая сессия — грант не действует: callback вызывается и возвращает deny.
	_ = os.Remove(marker)
	sessB, err := rt.Storage.CreateSession("permB", string(agent.RoleOrchestrator), "")
	if err != nil {
		t.Fatalf("CreateSession B: %v", err)
	}
	fake3 := &appPermFakeLLM{steps: appPermTwoStep(cmd)}
	rt.llmFactory = func(agent.RoleName, string) agent.LlmLike { return fake3 }
	sys3, err := rt.NewAgentSystem(nil)
	if err != nil {
		t.Fatalf("NewAgentSystem 3: %v", err)
	}
	callsB := 0
	cbB := func(context.Context, tools.PermissionRequest) (tools.PermissionDecision, error) {
		callsB++
		return tools.PermissionDeny, nil
	}
	if _, err := sys3.Run(context.Background(), agent.RoleOrchestrator, "do", agent.RunOptions{SessionID: sessB.ID, AskPermission: cbB}); err != nil {
		t.Fatalf("Run B: %v", err)
	}
	if callsB != 1 {
		t.Errorf("другая сессия: callback calls = %d, want 1", callsB)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Error("другая сессия выполнила команду без разрешения")
	}
	// ClearSessionGrants очищает гранты.
	rt.PermissionManager().ClearSessionGrants("")
	got := rt.PermissionManager().Decide("shell_exec", "worker", sess.ID, map[string]any{"command": cmd})
	if got != permissions.ActionAsk {
		t.Errorf("после ClearSessionGrants: %s, want ask", got)
	}
}

// TestPermissionsRuntimeEmptyPolicyNoCallback: пустая политика (дефолт) не вызывает
// AskPermission даже если он передан, и не блокирует выполнение инструмента.
func TestPermissionsRuntimeEmptyPolicyNoCallback(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	cmd := "echo ok"
	fake := &appPermFakeLLM{steps: appPermTwoStep(cmd)}
	rt, _, _ := newPermRuntime(t, func(agent.RoleName, string) agent.LlmLike { return fake })
	sys, err := rt.NewAgentSystem(nil)
	if err != nil {
		t.Fatalf("NewAgentSystem: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	asked := 0
	out, err := sys.Run(ctx, agent.RoleOrchestrator, "do", agent.RunOptions{
		AskPermission: func(context.Context, tools.PermissionRequest) (tools.PermissionDecision, error) {
			asked++
			return tools.PermissionDeny, nil
		},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if asked != 0 {
		t.Errorf("пустая политика спросила подтверждение %d раз", asked)
	}
	msgs, _ := rt.Storage.GetMessages(out.SessionID)
	foundTool := false
	for _, m := range msgs {
		if m.Role == "tool" && !strings.Contains(m.Content, "Blocked") {
			foundTool = true
		}
	}
	if !foundTool {
		t.Errorf("инструмент при пустой политике не выполнен: %+v", msgs)
	}
}
