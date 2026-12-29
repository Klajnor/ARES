package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ares/internal/llm"
	"ares/internal/permissions"
	"ares/internal/storage"
	"ares/internal/tools"
)

type permStep struct {
	text  string
	calls []llm.ToolCall
}

type permFakeLLM struct {
	mu    sync.Mutex
	steps []permStep
	idx   int
	reqs  [][]llm.Message
}

func (f *permFakeLLM) Chat(_ context.Context, messages []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reqs = append(f.reqs, append([]llm.Message(nil), messages...))
	i := f.idx
	if i >= len(f.steps) {
		i = len(f.steps) - 1
	} else {
		f.idx++
	}
	step := f.steps[i]
	return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: step.text, ToolCalls: step.calls}, FinishReason: "stop"}, nil
}

func (f *permFakeLLM) requestCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.reqs)
}

func (f *permFakeLLM) lastRequest() []llm.Message {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.reqs) == 0 {
		return nil
	}
	return f.reqs[len(f.reqs)-1]
}

func permShellCall(id, cmd string) llm.ToolCall {
	b, _ := json.Marshal(map[string]string{"command": cmd})
	return llm.ToolCall{ID: id, Type: "function", Function: llm.FunctionCall{Name: "shell_exec", Arguments: string(b)}}
}

// permMarkerCmd — кросс-платформенная команда, создающая marker.txt в cwd (workspace).
func permMarkerCmd() string {
	if runtime.GOOS == "windows" {
		return "Set-Content -Path marker.txt -Value pwned"
	}
	return "printf pwned > marker.txt"
}

// permChainCmd — команда с shell-оператором ';', которая при отсутствии защиты SimpleOnly
// сматчилась бы шаблоном "git status*" и создала marker.txt.
func permChainCmd() string {
	if runtime.GOOS == "windows" {
		return "git status; Set-Content -Path marker.txt -Value pwned"
	}
	return "git status; printf pwned > marker.txt"
}

func permTwoStep(cmd string) []permStep {
	return []permStep{
		{calls: []llm.ToolCall{permShellCall("call-1", cmd)}},
		{text: "understood"},
	}
}

func newPermSystem(t *testing.T, mgr *permissions.Manager, fake LlmLike, before BeforeToolCallFunc) (*AgentSystem, *storage.Store, string) {
	t.Helper()
	dir := t.TempDir()
	system, store := newLookupTestSystem(t, dir, map[string]string{"ARES_LANG": "en"}, nil,
		func(RoleName, string) LlmLike { return fake }, nil)
	system.permissions = mgr
	system.beforeToolCall = before
	return system, store, dir
}

func messagesContainBlockedTool(msgs []llm.Message, callID string) (string, bool) {
	for i, m := range msgs {
		if m.Role != "assistant" || len(m.ToolCalls) == 0 {
			continue
		}
		for _, call := range m.ToolCalls {
			if call.ID != callID {
				continue
			}
			if i+1 < len(msgs) && msgs[i+1].Role == "tool" && msgs[i+1].ToolCallID == callID {
				return msgs[i+1].Content, true
			}
		}
	}
	return "", false
}

// TestPermissionDenyBlocksAndKeepsToolPairing: deny реально блокирует выполнение (файл не
// создан), в историю пишется парный role:"tool" с "Error: Blocked", модель делает второй
// запрос и завершает ход текстом (terminate=false), callback не вызывается.
func TestPermissionDenyBlocksAndKeepsToolPairing(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	mgr := permissions.NewManager(permissions.Policy{Rules: []permissions.Rule{{Tool: "shell_exec", Action: permissions.ActionDeny}}})
	fake := &permFakeLLM{steps: permTwoStep(permMarkerCmd())}
	system, store, dir := newPermSystem(t, mgr, fake, nil)
	var asked int
	cb := func(context.Context, tools.PermissionRequest) (tools.PermissionDecision, error) {
		asked++
		return tools.PermissionOnce, nil
	}
	outcome, err := system.Run(context.Background(), RoleOrchestrator, "do", RunOptions{AskPermission: cb})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if outcome.StopReason != StopFinal || outcome.Text != "understood" {
		t.Fatalf("outcome = %+v, want StopFinal/understood", outcome)
	}
	if asked != 0 {
		t.Errorf("deny не должен спрашивать пользователя: callback вызван %d раз", asked)
	}
	if _, err := os.Stat(filepath.Join(dir, "marker.txt")); !os.IsNotExist(err) {
		t.Fatalf("маркер создан несмотря на deny (stat err=%v)", err)
	}
	if fake.requestCount() != 2 {
		t.Fatalf("LLM requests = %d, want 2", fake.requestCount())
	}
	msgs, err := store.GetMessages(outcome.SessionID)
	if err != nil {
		t.Fatalf("GetMessages: %v", err)
	}
	blocked, ok := messagesContainBlockedTool(msgs, "call-1")
	if !ok {
		t.Fatalf("в истории нет парного role:tool для call-1: %+v", msgs)
	}
	if !strings.Contains(blocked, "Error: Blocked") || !strings.Contains(blocked, "permission denied by policy") {
		t.Errorf("tool result = %q, want Error: Blocked + localized policy reason", blocked)
	}
	// Второй запрос к LLM получил тот же парный результат.
	if last := fake.lastRequest(); len(last) == 0 || last[len(last)-1].Role != "tool" || !strings.Contains(last[len(last)-1].Content, "Error: Blocked") {
		t.Errorf("последний запрос LLM не содержит парного tool-результата: %+v", last)
	}
}

// TestPermissionAskOnceNotRemembered: ask + PermissionOnce исполняется, но в следующем
// ходе та же команда спрашивает снова (once не запоминается).
func TestPermissionAskOnceNotRemembered(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	mgr := permissions.NewManager(permissions.Policy{Rules: []permissions.Rule{{Tool: "shell_exec", Action: permissions.ActionAsk}}})
	cmd := permMarkerCmd()
	fake := &permFakeLLM{steps: append(permTwoStep(cmd), permTwoStep(cmd)...)}
	system, store, dir := newPermSystem(t, mgr, fake, nil)
	sess, err := store.CreateSession("s", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	var mu sync.Mutex
	asked := 0
	cb := func(context.Context, tools.PermissionRequest) (tools.PermissionDecision, error) {
		mu.Lock()
		asked++
		mu.Unlock()
		return tools.PermissionOnce, nil
	}
	marker := filepath.Join(dir, "marker.txt")
	for turn := 1; turn <= 2; turn++ {
		_ = os.Remove(marker)
		if _, err := system.Run(context.Background(), RoleOrchestrator, "do", RunOptions{SessionID: sess.ID, AskPermission: cb}); err != nil {
			t.Fatalf("Run turn %d: %v", turn, err)
		}
		if _, err := os.Stat(marker); err != nil {
			t.Fatalf("turn %d: маркер не создан после разрешения once: %v", turn, err)
		}
		mu.Lock()
		got := asked
		mu.Unlock()
		if got != turn {
			t.Fatalf("turn %d: callback calls = %d, want %d (once не должен запоминаться)", turn, got, turn)
		}
	}
}

// TestPermissionSessionGrantIsSharedAndSessionScoped: грант «на сессию» переживает
// создание нового AgentSystem (общий Manager), но не действует на другую сессию.
func TestPermissionSessionGrantIsSharedAndSessionScoped(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	mgr := permissions.NewManager(permissions.Policy{Rules: []permissions.Rule{{Tool: "shell_exec", Action: permissions.ActionAsk}}})
	cmd := permMarkerCmd()
	// Хранилище должно быть общим для обоих AgentSystem, чтобы сессия была найдена.
	root := t.TempDir()
	makeSys := func(fake LlmLike) (*AgentSystem, *storage.Store, string) {
		sys, store := newLookupTestSystem(t, root, map[string]string{"ARES_LANG": "en"}, nil,
			func(RoleName, string) LlmLike { return fake }, nil)
		sys.permissions = mgr
		return sys, store, root
	}
	// Создаём общую сессию в хранилище первого AgentSystem.
	sys1, store1, dir1 := makeSys(&permFakeLLM{steps: permTwoStep(cmd)})
	sessA, err := store1.CreateSession("a", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	var mu sync.Mutex
	var asked int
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
	if _, err := sys1.Run(context.Background(), RoleOrchestrator, "do", RunOptions{SessionID: sessA.ID, AskPermission: cb}); err != nil {
		t.Fatalf("Run 1: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir1, "marker.txt")); err != nil {
		t.Fatalf("первый ход: инструмент не выполнен: %v", err)
	}
	_ = os.Remove(filepath.Join(dir1, "marker.txt"))

	// Второй ход — НОВЫЙ AgentSystem (тот же Manager и то же хранилище/корень).
	sys2, store2, dir2 := makeSys(&permFakeLLM{steps: permTwoStep(cmd)})
	if _, err := sys2.Run(context.Background(), RoleOrchestrator, "do", RunOptions{SessionID: sessA.ID, AskPermission: cb}); err != nil {
		t.Fatalf("Run 2: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir2, "marker.txt")); err != nil {
		t.Fatalf("второй ход той же сессии: грант не сработал между AgentSystem: %v", err)
	}
	mu.Lock()
	if asked != 1 {
		t.Errorf("callback calls после grant session = %d, want 1 (второй ход не должен спрашивать)", asked)
	}
	mu.Unlock()

	// Другая сессия — грант не действует, callback вызывается и получает deny.
	sessB, err := store2.CreateSession("b", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatalf("CreateSession B: %v", err)
	}
	_ = os.Remove(filepath.Join(dir2, "marker.txt"))
	sys3, _, _ := makeSys(&permFakeLLM{steps: permTwoStep(cmd)})
	if _, err := sys3.Run(context.Background(), RoleOrchestrator, "do", RunOptions{SessionID: sessB.ID, AskPermission: cb}); err != nil {
		t.Fatalf("Run B: %v", err)
	}
	mu.Lock()
	if asked != 2 {
		t.Errorf("callback calls для другой сессии = %d, want 2", asked)
	}
	mu.Unlock()
	if _, err := os.Stat(filepath.Join(dir2, "marker.txt")); !os.IsNotExist(err) {
		t.Error("грант сессии A не должен разрешать команду в сессии B (deny от пользователя)")
	}
}

// TestPermissionGrantNeverOverridesDenyLive: после гранта «на сессию» пользователь
// ужесточает политику до deny через SetPolicy — уже существующий AgentSystem видит
// новый запрет сразу, callback не вызывается, грант не перекрывает deny.
func TestPermissionGrantNeverOverridesDenyLive(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	mgr := permissions.NewManager(permissions.Policy{Rules: []permissions.Rule{{Tool: "shell_exec", Action: permissions.ActionAsk}}})
	cmd := permMarkerCmd()
	fake := &permFakeLLM{steps: append(permTwoStep(cmd), permTwoStep(cmd)...)}
	system, store, dir := newPermSystem(t, mgr, fake, nil)
	sess, err := store.CreateSession("s", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	var mu sync.Mutex
	asked := 0
	cb := func(context.Context, tools.PermissionRequest) (tools.PermissionDecision, error) {
		mu.Lock()
		asked++
		mu.Unlock()
		return tools.PermissionSession, nil
	}
	if _, err := system.Run(context.Background(), RoleOrchestrator, "do", RunOptions{SessionID: sess.ID, AskPermission: cb}); err != nil {
		t.Fatalf("Run 1: %v", err)
	}
	marker := filepath.Join(dir, "marker.txt")
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("первый ход не выполнен: %v", err)
	}
	_ = os.Remove(marker)
	mgr.SetPolicy(permissions.Policy{Rules: []permissions.Rule{{Tool: "shell_exec", Action: permissions.ActionDeny}}})
	outcome, err := system.Run(context.Background(), RoleOrchestrator, "do", RunOptions{SessionID: sess.ID, AskPermission: cb})
	if err != nil {
		t.Fatalf("Run 2: %v", err)
	}
	mu.Lock()
	got := asked
	mu.Unlock()
	if got != 1 {
		t.Errorf("callback calls = %d, want 1 (deny не должен спрашивать и не перекрывается грантом)", got)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Error("команда выполнена несмотря на deny поверх гранта")
	}
	msgs, err := store.GetMessages(outcome.SessionID)
	if err != nil {
		t.Fatalf("GetMessages: %v", err)
	}
	found := false
	for _, m := range msgs {
		if m.Role == "tool" && strings.Contains(m.Content, "Error: Blocked") && strings.Contains(m.Content, "permission denied by policy") {
			found = true
		}
	}
	if !found {
		t.Errorf("нет заблокированного tool-результата после live deny: %+v", msgs)
	}
}

// TestPermissionAskWithoutCallbackDeniesFast: ask без интерактивного callback (субагент,
// headless) не виснет и безопасно отклоняет вызов с понятной причиной.
func TestPermissionAskWithoutCallbackDeniesFast(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	mgr := permissions.NewManager(permissions.Policy{Rules: []permissions.Rule{{Tool: "shell_exec", Action: permissions.ActionAsk}}})
	fake := &permFakeLLM{steps: permTwoStep(permMarkerCmd())}
	system, store, dir := newPermSystem(t, mgr, fake, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	start := time.Now()
	outcome, err := system.Run(ctx, RoleOrchestrator, "do", RunOptions{})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if elapsed > 3*time.Second {
		t.Errorf("ask без callback занял %v (должен отклонить сразу)", elapsed)
	}
	if outcome.StopReason != StopFinal {
		t.Errorf("StopReason = %q, want StopFinal", outcome.StopReason)
	}
	if _, err := os.Stat(filepath.Join(dir, "marker.txt")); !os.IsNotExist(err) {
		t.Fatal("маркер создан при ask без интерактивного пользователя")
	}
	msgs, _ := store.GetMessages(outcome.SessionID)
	blocked, ok := messagesContainBlockedTool(msgs, "call-1")
	if !ok || !strings.Contains(blocked, "permission requires confirmation") || !strings.Contains(blocked, "no interactive user") {
		t.Errorf("tool result = %q (ok=%v), want localized no-interactive denial", blocked, ok)
	}
}

// TestPermissionDelegateDoesNotPropagateAskPermission: субагент из delegate не получает
// AskPermission — его ask блокируется без вызова родительского callback и без диалогов.
func TestPermissionDelegateDoesNotPropagateAskPermission(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	mgr := permissions.NewManager(permissions.Policy{Rules: []permissions.Rule{{Tool: "shell_exec", Action: permissions.ActionAsk}}})
	cmd := permMarkerCmd()
	parentFake := &permFakeLLM{steps: []permStep{
		{calls: []llm.ToolCall{{ID: "call-del", Type: "function", Function: llm.FunctionCall{Name: "delegate", Arguments: `{"agent":"worker","description":"sub","prompt":"do it"}`}}}},
		{text: "parent done"},
	}}
	childFake := &permFakeLLM{steps: permTwoStep(cmd)}
	dir := t.TempDir()
	system, store := newLookupTestSystem(t, dir, map[string]string{"ARES_LANG": "en"}, nil,
		func(role RoleName, _ string) LlmLike {
			if role == RoleWorker {
				return childFake
			}
			return parentFake
		}, nil)
	system.permissions = mgr
	var mu sync.Mutex
	asked := 0
	cb := func(context.Context, tools.PermissionRequest) (tools.PermissionDecision, error) {
		mu.Lock()
		asked++
		mu.Unlock()
		return tools.PermissionOnce, nil
	}
	outcome, err := system.Run(context.Background(), RoleOrchestrator, "delegate", RunOptions{AskPermission: cb})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if outcome.StopReason != StopFinal {
		t.Errorf("StopReason = %q, want StopFinal", outcome.StopReason)
	}
	mu.Lock()
	got := asked
	mu.Unlock()
	if got != 0 {
		t.Errorf("родительский AskPermission вызван %d раз из субагента, want 0", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "marker.txt")); !os.IsNotExist(err) {
		t.Fatal("субагент выполнил команду ask без интерактивного подтверждения (маркер создан)")
	}
	sessions, err := store.ListSessions()
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	foundBlocked := false
	for _, sess := range sessions {
		msgs, _ := store.GetMessages(sess.ID)
		if blocked, ok := messagesContainBlockedTool(msgs, "call-1"); ok &&
			strings.Contains(blocked, "permission requires confirmation") {
			foundBlocked = true
		}
	}
	if !foundBlocked {
		t.Errorf("в сессиях нет заблокированного субагентом tool-результата: %+v", sessions)
	}
}

// TestPermissionSafePresetBlocksShellChain: SafePreset разрешает простые проверочные
// команды (без вопросов), но команда с ';' не проходит SimpleOnly auto-allow и при
// отсутствии callback блокируется — маркер не создаётся.
func TestPermissionSafePresetBlocksShellChain(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	mgr := permissions.NewManager(permissions.SafePreset())
	dir := t.TempDir()
	// 1) Цепочка с ';' — ask → без callback deny.
	chainFake := &permFakeLLM{steps: permTwoStep(permChainCmd())}
	sysChain, storeChain := newLookupTestSystem(t, dir, map[string]string{"ARES_LANG": "en"}, nil,
		func(RoleName, string) LlmLike { return chainFake }, nil)
	sysChain.permissions = mgr
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	outChain, err := sysChain.Run(ctx, RoleOrchestrator, "chain", RunOptions{})
	if err != nil {
		t.Fatalf("Run chain: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "marker.txt")); !os.IsNotExist(err) {
		t.Fatal("цепочка с ';' обошла SimpleOnly SafePreset и создала маркер")
	}
	msgsChain, _ := storeChain.GetMessages(outChain.SessionID)
	if blocked, ok := messagesContainBlockedTool(msgsChain, "call-1"); !ok || !strings.Contains(blocked, "permission requires confirmation") {
		t.Errorf("цепочка не заблокирована как ask: %q (ok=%v)", blocked, ok)
	}

	// 2) Простая git status — allow без вопросов, даже если callback передан.
	simpleFake := &permFakeLLM{steps: permTwoStep("git status")}
	sysSimple, _ := newLookupTestSystem(t, dir, map[string]string{"ARES_LANG": "en"}, nil,
		func(RoleName, string) LlmLike { return simpleFake }, nil)
	sysSimple.permissions = mgr
	simpleAsked := 0
	outSimple, err := sysSimple.Run(ctx, RoleOrchestrator, "simple", RunOptions{
		AskPermission: func(context.Context, tools.PermissionRequest) (tools.PermissionDecision, error) {
			simpleAsked++
			return tools.PermissionDeny, nil
		},
	})
	if err != nil {
		t.Fatalf("Run simple: %v", err)
	}
	if simpleAsked != 0 {
		t.Errorf("простая проверочная команда не должна спрашивать: callback=%d", simpleAsked)
	}
	msgsSimple, _ := sysSimple.Storage.GetMessages(outSimple.SessionID)
	if blocked, ok := messagesContainBlockedTool(msgsSimple, "call-1"); ok && strings.Contains(blocked, "Blocked") {
		t.Errorf("простая git status не должна блокироваться в SafePreset: %q", blocked)
	}
}

// permParenCmd — команда с PowerShell-подвыражением (...) в позиции аргумента:
// на Windows PowerShell выполнит pipeline внутри скобок и создаст marker_paren.txt,
// хотя нет ';', '|', '&' и '$('. SafePreset обязан отправить её в ask/блок.
func permParenCmd() string {
	if runtime.GOOS == "windows" {
		return "go test (Set-Content -Path 'marker_paren.txt' -Value pwned)"
	}
	return "go test (printf pwned > marker_paren.txt)"
}

// TestPermissionSafePresetBlocksPowerShellSubexpression: реальный shell_exec с
// подвыражением (...) при SafePreset не получает allow: с запрещающим callback он
// вызывает callback ровно 1 раз и не создаёт маркер; без callback — безопасно
// блокируется с Error: Blocked и тоже не создаёт маркер.
func TestPermissionSafePresetBlocksPowerShellSubexpression(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	mgr := permissions.NewManager(permissions.SafePreset())
	marker := "marker_paren.txt"
	// 1) AskPermission callback → Deny.
	fake := &permFakeLLM{steps: permTwoStep(permParenCmd())}
	sys, store, dir := newPermSystem(t, mgr, fake, nil)
	var mu sync.Mutex
	asked := 0
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := sys.Run(ctx, RoleOrchestrator, "do", RunOptions{
		AskPermission: func(context.Context, tools.PermissionRequest) (tools.PermissionDecision, error) {
			mu.Lock()
			asked++
			mu.Unlock()
			return tools.PermissionDeny, nil
		},
	})
	if err != nil {
		t.Fatalf("Run callback: %v", err)
	}
	if out.StopReason != StopFinal {
		t.Errorf("callback: StopReason = %q, want StopFinal", out.StopReason)
	}
	mu.Lock()
	gotAsked := asked
	mu.Unlock()
	if gotAsked != 1 {
		t.Errorf("callback calls = %d, want 1 (подвыражение (...) должно попасть в ask)", gotAsked)
	}
	if _, err := os.Stat(filepath.Join(dir, marker)); !os.IsNotExist(err) {
		t.Fatal("маркер создан: PowerShell-подвыражение (...) обошло SafePreset")
	}
	msgs, _ := store.GetMessages(out.SessionID)
	if blocked, ok := messagesContainBlockedTool(msgs, "call-1"); !ok || !strings.Contains(blocked, "Error: Blocked") || !strings.Contains(blocked, "permission declined by user") {
		t.Errorf("tool result = %q (ok=%v), want Error: Blocked + user denial", blocked, ok)
	}

	// 2) Без AskPermission callback → ask автоматически отклоняется, маркер не создан.
	fake2 := &permFakeLLM{steps: permTwoStep(permParenCmd())}
	sys2, store2, dir2 := newPermSystem(t, mgr, fake2, nil)
	start := time.Now()
	out2, err := sys2.Run(ctx, RoleOrchestrator, "do", RunOptions{})
	if err != nil {
		t.Fatalf("Run no callback: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Errorf("ask без callback занял %v, должен отклониться сразу", elapsed)
	}
	if out2.StopReason != StopFinal {
		t.Errorf("no callback: StopReason = %q, want StopFinal", out2.StopReason)
	}
	if _, err := os.Stat(filepath.Join(dir2, marker)); !os.IsNotExist(err) {
		t.Fatal("маркер создан без callback: (...) обошло SafePreset")
	}
	msgs2, _ := store2.GetMessages(out2.SessionID)
	if blocked, ok := messagesContainBlockedTool(msgs2, "call-1"); !ok || !strings.Contains(blocked, "Error: Blocked") || !strings.Contains(blocked, "permission requires confirmation") {
		t.Errorf("tool result = %q (ok=%v), want Error: Blocked + no-interactive denial", blocked, ok)
	}
}

// TestPermissionSafePresetDangerousFlagsBlockedBeforeExecute: команды с опасными
// флагами запуска внешних программ (go -exec/-toolexec/--exec/--toolexec, git
// --ext-diff/--textconv, включая разделение табуляцией) при SafePreset и пустом
// AskPermission дают ask → блокируются ДО вызова shell_exec (Execute не вызван),
// а легитимные команды доходят до Execute.
func TestPermissionSafePresetDangerousFlagsBlockedBeforeExecute(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	mgr := permissions.NewManager(permissions.SafePreset())
	blockedVectors := []string{
		"go test -exec cmd .",
		"go test -exec=cmd .",
		"go test --exec cmd .",
		"go test --exec=cmd .",
		"go test -toolexec wrapper .",
		"go build -toolexec=wrapper ./...",
		"go build --toolexec wrapper ./...",
		"go test\t-exec\tcmd .",
		"git diff --ext-diff .",
		"git log --ext-diff",
		"git show --textconv HEAD:file",
		"git diff\t--ext-diff",
	}
	run := func(cmd string) (execCalls int, blocked bool, blockedText string) {
		fake := &permFakeLLM{steps: permTwoStep(cmd)}
		dir := t.TempDir()
		sys, store := newLookupTestSystem(t, dir, map[string]string{"ARES_LANG": "en"}, nil,
			func(RoleName, string) LlmLike { return fake }, nil)
		sys.permissions = mgr
		var calls atomic.Int32
		for i := range sys.Tools {
			if sys.Tools[i].Name == "shell_exec" {
				sys.Tools[i].Execute = func(context.Context, map[string]any, tools.ToolContext) (string, error) {
					calls.Add(1)
					return "stub-shell-ok", nil
				}
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		out, err := sys.Run(ctx, RoleOrchestrator, "do", RunOptions{})
		if err != nil {
			t.Fatalf("Run(%q): %v", cmd, err)
		}
		if out.StopReason != StopFinal {
			t.Errorf("Run(%q): StopReason = %q, want StopFinal", cmd, out.StopReason)
		}
		msgs, _ := store.GetMessages(out.SessionID)
		text, ok := messagesContainBlockedTool(msgs, "call-1")
		return int(calls.Load()), ok, text
	}
	for _, cmd := range blockedVectors {
		calls, ok, text := run(cmd)
		if calls != 0 {
			t.Errorf("вектор %q дошёл до Execute shell_exec (%d раз), want 0 (должен быть ask→блок)", cmd, calls)
		}
		if !ok || !strings.Contains(text, "Error: Blocked") || !strings.Contains(text, "permission requires confirmation") {
			t.Errorf("вектор %q: tool result = %q (blocked=%v), want Error: Blocked + no-interactive", cmd, text, ok)
		}
	}
	for _, cmd := range []string{"go test -run TestExecGroup ./...", "go test ./... -count=1", "go build ./cmd/...", "git diff --stat"} {
		calls, ok, text := run(cmd)
		if calls != 1 {
			t.Errorf("легитимная команда %q: Execute calls = %d, want 1", cmd, calls)
		}
		if ok && strings.Contains(text, "Blocked") {
			t.Errorf("легитимная команда %q заблокирована: %q", cmd, text)
		}
	}
}

// TestPermissionSummaryMasksSecrets: Summary для диалога и причина блокировки не
// содержат секрет из env (*_API_KEY), команда усечена/замаскирована.
func TestPermissionSummaryMasksSecrets(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	const secret = "sk-perm-super-secret-123456"
	t.Setenv("PERM_TEST_API_KEY", secret)
	mgr := permissions.NewManager(permissions.Policy{Rules: []permissions.Rule{{Tool: "shell_exec", Action: permissions.ActionAsk}}})
	// echo безопасен на Windows PowerShell и Unix sh.
	fake := &permFakeLLM{steps: permTwoStep("echo " + secret)}
	system, store, dir := newPermSystem(t, mgr, fake, nil)
	var mu sync.Mutex
	var summary string
	calls := 0
	outcome, err := system.Run(context.Background(), RoleOrchestrator, "do", RunOptions{
		AskPermission: func(_ context.Context, req tools.PermissionRequest) (tools.PermissionDecision, error) {
			mu.Lock()
			calls++
			summary = req.Summary
			mu.Unlock()
			if req.Tool != "shell_exec" {
				t.Errorf("req.Tool = %q, want shell_exec", req.Tool)
			}
			return tools.PermissionDeny, nil
		},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	mu.Lock()
	gotSummary, gotCalls := summary, calls
	mu.Unlock()
	if gotCalls != 1 {
		t.Fatalf("callback calls = %d, want 1", gotCalls)
	}
	if gotSummary == "" || strings.Contains(gotSummary, secret) {
		t.Errorf("Summary содержит секрет или пуст: %q", gotSummary)
	}
	if _, err := os.Stat(filepath.Join(dir, "marker.txt")); !os.IsNotExist(err) {
		t.Error("маркер не должен создаваться")
	}
	msgs, _ := store.GetMessages(outcome.SessionID)
	blocked, ok := messagesContainBlockedTool(msgs, "call-1")
	if !ok || !strings.Contains(blocked, "permission declined by user") {
		t.Errorf("tool result = %q (ok=%v), want localized user denial", blocked, ok)
	}
	if strings.Contains(blocked, secret) {
		t.Errorf("причина блокировки содержит секрет: %q", blocked)
	}
}

// TestPermissionSummaryMasksQuerySecretBeforeFirstQuestionMark: '?' в тексте команды до URL
// (echo "why?"; curl "...?api_key=SECRET") не должен мешать маскировке query-секрета —
// значение не зарегистрировано в env/RegisterSecret, поэтому спасает только MaskURLSecrets.
func TestPermissionSummaryMasksQuerySecretBeforeFirstQuestionMark(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	const secret = "sk-query-preview-secret-778899"
	cases := []struct {
		name string
		call ToolCallInfo
	}{
		{
			name: "shell_exec команда",
			call: ToolCallInfo{
				ID: "call-1", Name: "shell_exec",
				Arguments: `{"command":"echo \"why?\"; curl \"https://api.example.com/v1?api_key=` + secret + `\""}`,
				Parsed:    map[string]any{"command": `echo "why?"; curl "https://api.example.com/v1?api_key=` + secret + `"`},
			},
		},
		{
			name: "произвольные аргументы тула",
			call: ToolCallInfo{
				ID: "call-2", Name: "web_fetch",
				Arguments: `{"url":"https://a.example/?x=1","next":"https://b.example/#token=` + secret + `"}`,
				Parsed:    map[string]any{"url": "https://a.example/?x=1"},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			summary := permissionSummary(tc.call)
			if strings.Contains(summary, secret) {
				t.Errorf("Summary содержит секрет: %q", summary)
			}
			if !strings.Contains(summary, "***") {
				t.Errorf("Summary без маскировки: %q", summary)
			}
		})
	}
	if s := permissionSummary(ToolCallInfo{ID: "c", Name: "shell_exec", Parsed: map[string]any{
		"command": `echo "why?"; curl "https://api.example.com/v1?api_key=` + secret + `"`,
	}}); !strings.Contains(s, "api_key=***") || !strings.Contains(s, `echo "why?"`) {
		t.Errorf("Summary = %q, want api_key=*** и сохранённый текст команды", s)
	}
}

// TestPermissionSummaryMasksMultilineAndHashRouterSecrets: '?' не мешает маскировке, а
// перенесённый по строке URL (?model=x\n&api_key=SECRET) и hash-router fragment
// (#/callback?access_token=SECRET) тоже не оставляют сырой секрет в сводке разрешения.
func TestPermissionSummaryMasksMultilineAndHashRouterSecrets(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	const secret = "sk-multiline-preview-secret-445566"
	cases := []struct {
		name    string
		command string
		want    string
	}{
		{
			name:    "перенесённый URL",
			command: `curl "https://api.example.com/v1?model=x` + "\n" + `&api_key=` + secret + `"`,
			want:    "api_key=***",
		},
		{
			name:    "hash-router fragment",
			command: `curl "https://app.example/#/callback?access_token=` + secret + `"`,
			want:    "access_token=***",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			summary := permissionSummary(ToolCallInfo{
				ID: "call-1", Name: "shell_exec",
				Parsed: map[string]any{"command": tc.command},
			})
			if strings.Contains(summary, secret) {
				t.Errorf("Summary содержит секрет: %q", summary)
			}
			if !strings.Contains(summary, tc.want) {
				t.Errorf("Summary = %q, want %q", summary, tc.want)
			}
		})
	}
}

// TestPermissionEmptyPolicyAllowsEverythingWithoutAsking: пустая политика = allow all,
// callback AskPermission не вызывается ни разу; внешний BeforeToolCall сохраняется.
func TestPermissionEmptyPolicyAllowsAndExternalHookKept(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	mgr := permissions.NewManager(permissions.Policy{})
	// Разрешаем только безопасную для обеих ОС команду echo (не создаёт файлов).
	fake := &permFakeLLM{steps: permTwoStep("echo ok")}
	var externalCalls int
	// Внешний хук блокирует другой инструмент (grep) и пропускает shell_exec.
	before := func(_ context.Context, call ToolCallInfo, _ tools.ToolContext) (bool, string, bool) {
		externalCalls++
		if call.Name == "grep" {
			return true, "external block", false
		}
		return false, "", false
	}
	system, store, _ := newPermSystem(t, mgr, fake, before)
	asked := 0
	outcome, err := system.Run(context.Background(), RoleOrchestrator, "do", RunOptions{
		AskPermission: func(context.Context, tools.PermissionRequest) (tools.PermissionDecision, error) {
			asked++
			return tools.PermissionDeny, nil
		},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if asked != 0 {
		t.Errorf("пустая политика не должна спрашивать: callback=%d", asked)
	}
	if externalCalls == 0 {
		t.Error("внешний BeforeToolCall не был вызван при allow политики")
	}
	msgs, _ := store.GetMessages(outcome.SessionID)
	if blocked, ok := messagesContainBlockedTool(msgs, "call-1"); ok && strings.Contains(blocked, "Blocked") {
		t.Errorf("shell_exec заблокирован при пустой политике: %q", blocked)
	}
	// Отдельный запуск: внешний хук по-прежнему блокирует grep.
	fake2 := &permFakeLLM{steps: []permStep{
		{calls: []llm.ToolCall{{ID: "call-g", Type: "function", Function: llm.FunctionCall{Name: "grep", Arguments: `{"pattern":"x"}`}}}},
		{text: "after grep"},
	}}
	system2, store2, _ := newPermSystem(t, mgr, fake2, before)
	out2, err := system2.Run(context.Background(), RoleOrchestrator, "grep", RunOptions{})
	if err != nil {
		t.Fatalf("Run grep: %v", err)
	}
	msgs2, _ := store2.GetMessages(out2.SessionID)
	if blocked, ok := messagesContainBlockedTool(msgs2, "call-g"); !ok || !strings.Contains(blocked, "external block") {
		t.Errorf("внешний хук потерян при композиции: %q (ok=%v)", blocked, ok)
	}
}
