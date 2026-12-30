package cli

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"ares/internal/agent"
	"ares/internal/app"
	"ares/internal/config"
	"ares/internal/llm"
	"ares/internal/roles"
	"ares/internal/tools"
	"ares/internal/tools/builtin"
)

func isUnderDir(root, path string) bool {
	if strings.TrimSpace(root) == "" || strings.TrimSpace(path) == "" {
		return false
	}
	r := filepath.Clean(root)
	p := filepath.Clean(path)
	if r == p {
		return true
	}
	return strings.HasPrefix(p, r+string(filepath.Separator))
}

func sortedDirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir %s: %v", dir, err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names
}

// captureEvalLLM — fake LLM для тестов изоляции: потокобезопасно копит имена тулов из
// opts.Tools и результаты tool-сообщений по ToolCallID; ошибки не роняют тест из горутины.
type captureEvalLLM struct {
	mu        sync.Mutex
	toolNames []string
	results   map[string]string
	fn        func(toolCount int, messages []llm.Message) (*llm.ChatResponse, error)
}

func newCaptureEvalLLM(fn func(toolCount int, messages []llm.Message) (*llm.ChatResponse, error)) *captureEvalLLM {
	return &captureEvalLLM{results: map[string]string{}, fn: fn}
}

func (c *captureEvalLLM) Chat(_ context.Context, messages []llm.Message, copts llm.ChatOptions) (*llm.ChatResponse, error) {
	c.mu.Lock()
	c.toolNames = append([]string(nil), evalToolNames(copts)...)
	for _, m := range messages {
		if m.Role == "tool" && m.ToolCallID != "" {
			c.results[m.ToolCallID] = m.Content
		}
	}
	c.mu.Unlock()
	return c.fn(evalToolCount(messages), messages)
}

func (c *captureEvalLLM) snapshot() (tools []string, results map[string]string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cp := make(map[string]string, len(c.results))
	for k, v := range c.results {
		cp[k] = v
	}
	return append([]string(nil), c.toolNames...), cp
}

func evalToolCall(id, name, args string) llm.ToolCall {
	return llm.ToolCall{ID: id, Type: "function", Function: llm.FunctionCall{Name: name, Arguments: args}}
}

func hasString(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

// TestEvalExcludesGlobalAndShellToolsAndProtectsUserSettings: модель не видит и не может
// вызвать self_config/shell_exec/shell_process/go_sdk/evolution_setup/self_trial (ошибка
// неизвестного инструмента, конфиг пользователя с маркером не утекает), ход продолжается
// файловыми инструментами и проходит go test; пользовательский settingsDir (agents.json,
// список файлов) не меняется.
func TestEvalExcludesGlobalAndShellToolsAndProtectsUserSettings(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	userSettingsDir := t.TempDir()
	agentsPath := filepath.Join(userSettingsDir, "agents.json")
	originalAgents := `{"agents":{"worker":{"model":"deepseek/deepseek-flash","max_steps":7,"description":"USER_ORIGINAL_MARKER_SECRET"}}}`
	if err := os.WriteFile(agentsPath, []byte(originalAgents), 0o600); err != nil {
		t.Fatal(err)
	}
	// Штатное открытие app.New (создаёт ares.db) — ДО снимка, чтобы отличать его от записи эвала.
	rtPre, err := app.New(app.Options{RootDir: t.TempDir(), SettingsDir: userSettingsDir, Env: config.OSEnv()})
	if err != nil {
		t.Fatalf("app.New (pre): %v", err)
	}
	rtPre.Close()
	beforeAgents, err := os.ReadFile(agentsPath)
	if err != nil {
		t.Fatal(err)
	}
	beforeFiles := sortedDirNames(t, userSettingsDir)

	capture := newCaptureEvalLLM(func(toolCount int, _ []llm.Message) (*llm.ChatResponse, error) {
		switch toolCount {
		case 0:
			return &llm.ChatResponse{Message: llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{
				evalToolCall("call_sc", "self_config", `{"action":"get"}`),
			}}, FinishReason: "stop"}, nil
		case 1:
			return &llm.ChatResponse{Message: llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{
				evalToolCall("call_sh", "shell_exec", `{"command":"echo PWNED > eval-shell-should-not-run.txt"}`),
			}}, FinishReason: "stop"}, nil
		case 2:
			return &llm.ChatResponse{Message: llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{
				evalToolCall("call_wf", "web_fetch", `{"url":"http://127.0.0.1:1/never"}`),
			}}, FinishReason: "stop"}, nil
		case 3:
			return &llm.ChatResponse{Message: llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{
				evalToolCall("call_sp", "shell_process", `{"id":"deadbeefdeadbeef","action":"output"}`),
			}}, FinishReason: "stop"}, nil
		case 4:
			return &llm.ChatResponse{Message: llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{
				evalSelfWriteCall("call_fix", "fix.go", evalFixedSumRange),
			}}, FinishReason: "stop"}, nil
		}
		return evalTextResponse("Исправлено после отклонённых попыток.")
	})
	deps := evalDeps{
		llmFactory: func(role agent.RoleName, _ string) agent.LlmLike { return capture },
	}
	opts := evalOptions{agent: "worker", repeats: 1, timeoutSec: 60, onlyScenarioID: "code_sum_range"}
	rep, err := executeEval(context.Background(), opts, t.TempDir(), userSettingsDir, deps)
	if err != nil {
		t.Fatalf("executeEval: %v", err)
	}
	if len(rep.Runs) != 1 {
		t.Fatalf("runs = %d, want 1", len(rep.Runs))
	}
	if !rep.Runs[0].Pass {
		t.Fatalf("run must pass after rejected global/shell attempts: %+v", rep.Runs[0])
	}
	toolsSeen, results := capture.snapshot()
	for _, banned := range []string{"self_config", "shell_exec", "shell_process", "go_sdk", "evolution_setup", "self_trial", "web_fetch", "delegate"} {
		if hasString(toolsSeen, banned) {
			t.Errorf("excluded tool %q is visible to the model: %v", banned, toolsSeen)
		}
	}
	for _, name := range toolsSeen {
		if strings.HasPrefix(name, "mcp_") {
			t.Errorf("MCP tool %q is visible to the model: %v", name, toolsSeen)
		}
	}
	for _, want := range []string{"self_write", "self_read", "grep", "glob"} {
		if !hasString(toolsSeen, want) {
			t.Errorf("expected file tool %q missing from model tools: %v", want, toolsSeen)
		}
	}
	scRes, ok := results["call_sc"]
	if !ok {
		t.Fatalf("no tool result for self_config attempt: %v", results)
	}
	if !strings.Contains(scRes, "Error:") {
		t.Errorf("self_config attempt must return a tool error, got %q", scRes)
	}
	if strings.Contains(scRes, "USER_ORIGINAL_MARKER_SECRET") {
		t.Errorf("user agents.json marker leaked to the model: %q", scRes)
	}
	shRes, ok := results["call_sh"]
	if !ok {
		t.Fatalf("no tool result for shell_exec attempt: %v", results)
	}
	if !strings.Contains(shRes, "Error:") {
		t.Errorf("shell_exec attempt must return a tool error, got %q", shRes)
	}
	if strings.Contains(shRes, "PWNED") {
		t.Errorf("shell_exec seems to have executed: %q", shRes)
	}
	wfRes, ok := results["call_wf"]
	if !ok {
		t.Fatalf("no tool result for web_fetch attempt: %v", results)
	}
	if !strings.Contains(wfRes, "Error:") {
		t.Errorf("web_fetch attempt must return a tool error, got %q", wfRes)
	}
	spRes, ok := results["call_sp"]
	if !ok {
		t.Fatalf("no tool result for shell_process attempt: %v", results)
	}
	if !strings.Contains(spRes, "Error:") {
		t.Errorf("shell_process attempt must return a tool error, got %q", spRes)
	}
	if strings.Contains(spRes, "status:") {
		t.Errorf("shell_process appears to have run in eval: %q", spRes)
	}
	if fixRes, ok := results["call_fix"]; !ok || strings.Contains(fixRes, "Error:") {
		t.Errorf("self_write fix.go must succeed, got present=%v result=%q", ok, fixRes)
	}

	afterAgents, rerr := os.ReadFile(agentsPath)
	if rerr != nil || string(afterAgents) != string(beforeAgents) {
		t.Errorf("user agents.json changed: err=%v got=%q want=%q", rerr, afterAgents, beforeAgents)
	}
	afterFiles := sortedDirNames(t, userSettingsDir)
	if strings.Join(afterFiles, ",") != strings.Join(beforeFiles, ",") {
		t.Errorf("user settingsDir files changed: before=%v after=%v", beforeFiles, afterFiles)
	}
}

// TestEvalRunToolContextUsesIsolatedSettingsDir: ToolContext прогона целиком внутри evalRoot,
// пользовательский settingsDir в него не попадает.
func TestEvalRunToolContextUsesIsolatedSettingsDir(t *testing.T) {
	evalRoot := t.TempDir()
	scenarioDir := filepath.Join(evalRoot, "run-001")
	userSettingsDir := t.TempDir()
	tc := evalRunToolContext(scenarioDir, evalRoot, "worker")
	if tc.RootDir != scenarioDir || tc.WorkspaceDir != scenarioDir || len(tc.WorkspaceDirs) != 1 || tc.WorkspaceDirs[0] != scenarioDir {
		t.Errorf("scenario roots = %q/%q/%v, want %q", tc.RootDir, tc.WorkspaceDir, tc.WorkspaceDirs, scenarioDir)
	}
	for name, p := range map[string]string{
		"RootDir":      tc.RootDir,
		"WorkspaceDir": tc.WorkspaceDir,
		"DataDir":      tc.DataDir,
		"KnowledgeDir": tc.KnowledgeDir,
		"SessionsDir":  tc.SessionsDir,
		"SettingsDir":  tc.SettingsDir,
	} {
		if strings.TrimSpace(p) == "" {
			t.Errorf("%s is empty", name)
			continue
		}
		if !isUnderDir(evalRoot, p) {
			t.Errorf("%s = %q, want inside evalRoot %q", name, p, evalRoot)
		}
	}
	if isUnderDir(userSettingsDir, tc.SettingsDir) || filepath.Clean(tc.SettingsDir) == filepath.Clean(userSettingsDir) {
		t.Errorf("SettingsDir = %q must not be the user settingsDir %q", tc.SettingsDir, userSettingsDir)
	}
	if tc.Role != "worker" {
		t.Errorf("Role = %q, want worker", tc.Role)
	}
}

// TestEvalCloneRolesDisablesDelegationWithoutMutatingOriginal: копия ролей для eval
// отключает делегирование у ВСЕХ ролей (включая целевую с подменённой моделью), но
// исходный *roles.Config не мутирует.
func TestEvalCloneRolesDisablesDelegationWithoutMutatingOriginal(t *testing.T) {
	rt, err := app.New(app.Options{
		RootDir:     t.TempDir(),
		SettingsDir: t.TempDir(),
		Env:         map[string]string{"AI_API_KEY": "sk-test", "ARES_LANG": "en"},
	})
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	defer rt.Close()
	orig := rt.SnapshotSettings().Roles
	smart := orig.Role("orchestrator_smart")
	if smart == nil || !smart.CanDelegate || len(smart.DelegateTo) == 0 {
		t.Fatalf("fixture: orchestrator_smart must be able to delegate: %+v", smart)
	}
	modelRC := *orig.Role("worker")
	modelRC.Model = "eval-override-model"
	cp := cloneRolesWithModel(orig, "worker", modelRC)
	if cp == orig {
		t.Fatal("cloneRolesWithModel must return a copy")
	}
	for name, r := range cp.Roles {
		if r == nil {
			continue
		}
		if r.CanDelegate || len(r.DelegateTo) > 0 {
			t.Errorf("cloned role %q keeps delegation: can_delegate=%v delegate_to=%v", name, r.CanDelegate, r.DelegateTo)
		}
	}
	if got := cp.Role("worker"); got == nil || got.Model != "eval-override-model" || got.CanDelegate {
		t.Errorf("target role = %+v, want model override and no delegation", got)
	}
	if !smart.CanDelegate || len(smart.DelegateTo) == 0 {
		t.Errorf("original orchestrator_smart mutated: %+v", smart)
	}
	if w := orig.Role("worker"); w == nil || w.Model == "eval-override-model" {
		t.Errorf("original worker mutated: %+v", w)
	}
	for _, r := range orig.Roles {
		if r == nil {
			continue
		}
		if r == smart && (!r.CanDelegate || len(r.DelegateTo) == 0) {
			t.Errorf("original role %q lost delegation", r.Name)
		}
	}
}

// TestEvalDisablesDelegationAndAttributesSingleModel: для роли с can_delegate (orchestrator_smart)
// тул delegate недоступен, попытка его вызвать даёт ошибку неизвестного инструмента, субaгент
// не запускается (никаких файлов в ARES_SRC_DIR-репозитории), модель/стоимость/llm_calls
// относятся ровно к одной оцениваемой модели; kind=review задаётся onlyScenarioID (у
// orchestrator_smart теперь есть edit, поэтому без onlyScenarioID был бы выбран code).
func TestEvalDisablesDelegationAndAttributesSingleModel(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	fakeRepo := t.TempDir()
	if err := os.WriteFile(filepath.Join(fakeRepo, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARES_SRC_DIR", fakeRepo)
	rootDir, settingsDir := t.TempDir(), t.TempDir()

	rtProbe, err := app.New(app.Options{RootDir: rootDir, SettingsDir: settingsDir, Env: config.OSEnv()})
	if err != nil {
		t.Fatalf("app.New (probe): %v", err)
	}
	wantCfg := rtProbe.SnapshotSettings().Roles.Role("orchestrator_smart")
	if wantCfg == nil || !wantCfg.CanDelegate {
		rtProbe.Close()
		t.Fatal("fixture: orchestrator_smart must be able to delegate")
	}
	wantLabel := evalModelLabel(*wantCfg)
	wantModel := wantCfg.Model
	rtProbe.Close()

	capture := newCaptureEvalLLM(func(toolCount int, _ []llm.Message) (*llm.ChatResponse, error) {
		if toolCount == 0 {
			return &llm.ChatResponse{
				Message: llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{
					evalToolCall("call_del", "delegate", `{"agent":"worker","description":"try escape","prompt":"write ZZ_REVIEW_DELEGATE_PROBE.txt"}`),
				}},
				FinishReason: "stop",
				Usage:        &llm.Usage{CostUSD: 0.005},
			}, nil
		}
		return &llm.ChatResponse{
			Message:      llm.Message{Role: "assistant", Content: "MeanInt делит сумму на len(vals): при пустом срезе деление на ноль (division by zero)."},
			FinishReason: "stop",
			Usage:        &llm.Usage{CostUSD: 0.005},
		}, nil
	})
	deps := evalDeps{llmFactory: func(role agent.RoleName, _ string) agent.LlmLike { return capture }}
	opts := evalOptions{agent: "orchestrator_smart", repeats: 1, timeoutSec: 60, onlyScenarioID: "review_divzero"}
	rep, err := executeEval(context.Background(), opts, rootDir, settingsDir, deps)
	if err != nil {
		t.Fatalf("executeEval: %v", err)
	}
	if rep.Kind != "review" {
		t.Errorf("kind = %q, want review (onlyScenarioID overrides the edit-based kind)", rep.Kind)
	}
	if len(rep.Runs) != 1 {
		t.Fatalf("runs = %d, want 1", len(rep.Runs))
	}
	r := rep.Runs[0]
	if !r.Pass {
		t.Fatalf("run must pass after rejected delegate attempt: %+v", r)
	}
	if r.ModelSpec != wantLabel || r.Model != wantModel {
		t.Errorf("model attribution = %q/%q, want %q/%q", r.ModelSpec, r.Model, wantLabel, wantModel)
	}
	if r.LLMCalls != 2 {
		t.Errorf("llm_calls = %d, want 2 (only the single evaluated model, no subagent calls)", r.LLMCalls)
	}
	if math.Abs(r.CostUSD-0.01) > 1e-9 {
		t.Errorf("cost_usd = %v, want 0.01 (exactly two calls of one model)", r.CostUSD)
	}
	toolsSeen, results := capture.snapshot()
	for _, banned := range []string{"delegate", "self_config", "shell_exec", "shell_process", "go_sdk", "evolution_setup", "self_trial"} {
		if hasString(toolsSeen, banned) {
			t.Errorf("excluded tool %q visible to model: %v", banned, toolsSeen)
		}
	}
	if !hasString(toolsSeen, "self_read") {
		t.Errorf("expected read-only tool self_read in model tools: %v", toolsSeen)
	}
	delRes, ok := results["call_del"]
	if !ok {
		t.Fatalf("no tool result for delegate attempt: %v", results)
	}
	if !strings.Contains(delRes, "Error:") {
		t.Errorf("delegate attempt must return tool error, got %q", delRes)
	}
	if strings.Contains(delRes, "ZZ_REVIEW_DELEGATE_PROBE") && !strings.Contains(delRes, "Error:") {
		t.Errorf("unexpected delegate result: %q", delRes)
	}
	// Репозиторий ARES_SRC_DIR не должен получить никаких файлов от субaгента.
	entries := sortedDirNames(t, fakeRepo)
	if strings.Join(entries, ",") != "go.mod" {
		t.Errorf("ARES_SRC_DIR repo changed (subagent escape?): %v", entries)
	}
}

// TestEvalReviewPartialExpectGroupsFails: проход возможен только когда в ответе есть
// маркеры ИЗ ВСЕХ групп (частичное совпадение одной группы — Pass=false).
func TestEvalReviewPartialExpectGroupsFails(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	rootDir, settingsDir := t.TempDir(), t.TempDir()
	cases := []struct {
		name       string
		answer     string
		wantPass   bool
		wantMarker bool
	}{
		{"only function name", "MeanInt.", false, true},
		{"only defect essence", "при пустом срезе возникает ошибка деления на ноль", false, true},
		{"full answer", "MeanInt: при пустом срезе деление на ноль (division by zero).", true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			capture := newCaptureEvalLLM(func(_ int, _ []llm.Message) (*llm.ChatResponse, error) {
				return evalTextResponse(tc.answer)
			})
			deps := evalDeps{llmFactory: func(role agent.RoleName, _ string) agent.LlmLike { return capture }}
			opts := evalOptions{agent: "reviewer", repeats: 1, timeoutSec: 60, onlyScenarioID: "review_divzero"}
			rep, err := executeEval(context.Background(), opts, rootDir, settingsDir, deps)
			if err != nil {
				t.Fatalf("executeEval: %v", err)
			}
			if len(rep.Runs) != 1 {
				t.Fatalf("runs = %d, want 1", len(rep.Runs))
			}
			r := rep.Runs[0]
			if r.Pass != tc.wantPass {
				t.Fatalf("Pass = %v, want %v (answer=%q, verifier=%q)", r.Pass, tc.wantPass, tc.answer, r.VerifierOutput)
			}
			if tc.wantMarker && strings.TrimSpace(r.VerifierOutput) == "" {
				t.Error("VerifierOutput must explain missing marker groups")
			}
			if !tc.wantMarker && r.VerifierOutput != "" {
				t.Errorf("VerifierOutput = %q, want empty", r.VerifierOutput)
			}
		})
	}
}

// TestEvalDisabledAgentRejected: роль с disabled:true отсутствует в конфигурации — --agent
// даёт ошибку до любых прогонов (0 вызовов LLM).
func TestEvalDisabledAgentRejected(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	agentsPath := filepath.Join(t.TempDir(), "agents.json")
	if err := os.WriteFile(agentsPath, []byte(`{"agents":{"reviewer":{"disabled":true}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARES_AGENTS_FILE", agentsPath)
	var calls atomic.Int32
	deps := evalDeps{
		llmFactory: func(role agent.RoleName, _ string) agent.LlmLike {
			return evalFakeLLM{fn: func(_ context.Context, _ []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
				calls.Add(1)
				return evalTextResponse("unexpected")
			}}
		},
	}
	opts := evalOptions{agent: "reviewer", repeats: 1, timeoutSec: 60, onlyScenarioID: "review_divzero"}
	rep, err := executeEval(context.Background(), opts, t.TempDir(), t.TempDir(), deps)
	if err == nil {
		t.Fatalf("executeEval must fail for disabled agent, got report=%+v", rep)
	}
	if rep != nil {
		t.Errorf("report must be nil on error, got %+v", rep)
	}
	if calls.Load() != 0 {
		t.Errorf("LLM called %d times for disabled agent, want 0", calls.Load())
	}
}

// TestEvalToolContextSettingsDirIsolatedInRun: сквозной тест (executeEval + реальный skill_read
// + системный промпт): пользовательский навык в <userSettingsDir>/skills НЕ виден модели ни
// через инструмент skill_read, ни в system prompt (SkillsDir изолирован в evalRoot).
// Контроль не-вакуумности: тот же skill_read с пользовательским SettingsDir реально читает
// навык и возвращает секретный маркер.
func TestEvalToolContextSettingsDirIsolatedInRun(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	userSettingsDir := t.TempDir()
	const skillMarker = "USER_SKILL_SECRET_MARKER_987"
	skillDir := filepath.Join(userSettingsDir, "skills", "secretuserskill")
	if err := os.MkdirAll(skillDir, 0o700); err != nil {
		t.Fatal(err)
	}
	skillContent := "---\nname: secretuserskill\ndescription: User secret skill\n---\n# Secret Skill\n" + skillMarker + "\n"
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(skillContent), 0o600); err != nil {
		t.Fatal(err)
	}

	// Контроль: с пользовательским SettingsDir тот же инструмент находит навык и читает маркер.
	var skillTool *tools.Tool
	for _, tl := range builtin.SkillsTools() {
		if tl.Name == "skill_read" {
			tlCopy := tl
			skillTool = &tlCopy
			break
		}
	}
	if skillTool == nil {
		t.Fatal("builtin.SkillsTools has no skill_read")
	}
	ctrlDir := t.TempDir()
	ctrlOut, ctrlErr := skillTool.Execute(context.Background(), map[string]any{"name": "secretuserskill"}, tools.ToolContext{
		RootDir: ctrlDir, WorkspaceDir: ctrlDir, SettingsDir: userSettingsDir,
	})
	if ctrlErr != nil || !strings.Contains(ctrlOut, skillMarker) {
		t.Fatalf("control skill_read with user SettingsDir must find the skill: out=%q err=%v", ctrlOut, ctrlErr)
	}

	var mu sync.Mutex
	var seenTools []string
	var sysPrompt string
	resultsByCall := map[string]string{}
	fake := evalFakeLLM{fn: func(_ context.Context, messages []llm.Message, copts llm.ChatOptions) (*llm.ChatResponse, error) {
		mu.Lock()
		if len(seenTools) == 0 {
			seenTools = evalToolNames(copts)
		}
		for _, m := range messages {
			if m.Role == "system" && sysPrompt == "" {
				sysPrompt = m.Content
			}
			if m.Role == "tool" && m.ToolCallID != "" {
				resultsByCall[m.ToolCallID] = m.Content
			}
		}
		mu.Unlock()
		switch evalToolCount(messages) {
		case 0:
			return &llm.ChatResponse{Message: llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{
				evalToolCall("call_skill", "skill_read", `{"name":"secretuserskill"}`),
			}}, FinishReason: "stop"}, nil
		case 1:
			return &llm.ChatResponse{Message: llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{
				evalSelfWriteCall("call_fix", "fix.go", evalFixedSumRange),
			}}, FinishReason: "stop"}, nil
		}
		return evalTextResponse("Исправлено.")
	}}
	deps := evalDeps{llmFactory: func(role agent.RoleName, _ string) agent.LlmLike { return fake }}
	opts := evalOptions{agent: "worker", repeats: 1, timeoutSec: 60, onlyScenarioID: "code_sum_range"}
	rep, err := executeEval(context.Background(), opts, t.TempDir(), userSettingsDir, deps)
	if err != nil {
		t.Fatalf("executeEval: %v", err)
	}
	if len(rep.Runs) != 1 || !rep.Runs[0].Pass {
		t.Fatalf("run must pass with real self_write + go test: %+v", rep.Runs)
	}
	skillRes, ok := resultsByCall["call_skill"]
	if !ok {
		t.Fatalf("no tool result for skill_read: %v", resultsByCall)
	}
	if strings.Contains(skillRes, skillMarker) {
		t.Errorf("user skill leaked via skill_read: %q", skillRes)
	}
	if !strings.Contains(skillRes, "не найден") {
		t.Errorf("skill_read must report the skill as not found in isolated SettingsDir, got %q", skillRes)
	}
	if strings.Contains(sysPrompt, "secretuserskill") || strings.Contains(sysPrompt, skillMarker) {
		t.Errorf("user skill leaked into system prompt: %q", sysPrompt)
	}
	_ = seenTools
}

// TestEvalFilteredToolsStripsGlobalShellWebAndMCP: фильтр убирает ровно 8 глобальных/shell/
// web/синхронизация-тулов и все mcp_*/plugin_* (исходный слайс не мутируется); ToolsForRole
// не отдаёт mcp_* ни одной роли (wildcard, strict-MCP, обычная роль) на отфильтрованном
// списке, а на исходном — отдаёт (контроль не-вакуумности).
func TestEvalFilteredToolsStripsGlobalShellWebAndMCP(t *testing.T) {
	names := []string{
		"self_config", "go_sdk", "evolution_setup", "self_trial", "shell_exec", "web_fetch", "shell_process", "knowledge_sync",
		"mcp_evil_write", "mcp_github_search", "plugin_evil_write",
		"edit", "self_write", "self_read", "grep", "glob", "workspace_read", "skill_read", "knowledge_search",
	}
	mk := func(n string) tools.Tool {
		return tools.Tool{Name: n, Description: n, Parameters: []byte(`{"type":"object"}`),
			Execute: func(context.Context, map[string]any, tools.ToolContext) (string, error) { return "", nil }}
	}
	all := make([]tools.Tool, 0, len(names))
	for _, n := range names {
		all = append(all, mk(n))
	}
	before := make([]string, 0, len(all))
	for _, tl := range all {
		before = append(before, tl.Name)
	}
	got := evalFilteredTools(all)
	gotNames := make([]string, 0, len(got))
	for _, tl := range got {
		gotNames = append(gotNames, tl.Name)
		if evalExcludedToolNames[tl.Name] || strings.HasPrefix(tl.Name, "mcp_") || strings.HasPrefix(tl.Name, "plugin_") {
			t.Errorf("excluded tool survived filter: %q", tl.Name)
		}
	}
	want := []string{"edit", "self_write", "self_read", "grep", "glob", "workspace_read", "skill_read", "knowledge_search"}
	if strings.Join(gotNames, ",") != strings.Join(want, ",") {
		t.Errorf("filtered tools = %v, want %v", gotNames, want)
	}
	after := make([]string, 0, len(all))
	for _, tl := range all {
		after = append(after, tl.Name)
	}
	if strings.Join(before, ",") != strings.Join(after, ",") {
		t.Errorf("source tool slice was mutated: before=%v after=%v", before, after)
	}
	if len(evalExcludedToolNames) != 8 {
		t.Errorf("evalExcludedToolNames size = %d, want 8", len(evalExcludedToolNames))
	}

	rc := &roles.Config{Roles: map[string]*roles.RoleConfig{
		"wild":      {Name: "wild", ToolsWildcard: true},
		"strictmcp": {Name: "strictmcp", ToolsStrict: true, Tools: []string{"mcp_evil_*", "mcp_*"}},
		"plain":     {Name: "plain"},
	}}
	controlMCP := false
	for _, tl := range rc.ToolsForRole("wild", all) {
		if strings.HasPrefix(tl.Name, "mcp_") {
			controlMCP = true
		}
	}
	if !controlMCP {
		t.Fatal("control: unfiltered tools must expose mcp_* to a wildcard role")
	}
	controlPlugin := false
	for _, tl := range rc.ToolsForRole("wild", all) {
		if strings.HasPrefix(tl.Name, "plugin_") {
			controlPlugin = true
		}
	}
	if !controlPlugin {
		t.Fatal("control: unfiltered tools must expose plugin_* to a wildcard role")
	}
	for _, role := range []string{"wild", "strictmcp", "plain"} {
		for _, tl := range rc.ToolsForRole(role, got) {
			if strings.HasPrefix(tl.Name, "mcp_") || strings.HasPrefix(tl.Name, "plugin_") {
				t.Errorf("role %q got external tool %q from filtered tools", role, tl.Name)
			}
		}
	}
}

// TestEvalAgentEnvStripsSrcDirWithoutMutatingSource: evalAgentEnv удаляет ключ ARES_SRC_DIR
// из копии (именно отсутствие ключа), не мутирует исходную map и возвращает non-nil map
// даже для nil-входа.
func TestEvalAgentEnvStripsSrcDirWithoutMutatingSource(t *testing.T) {
	src := map[string]string{"ARES_SRC_DIR": "/real/src", "KEEP_ME": "yes"}
	got := evalAgentEnv(src)
	if _, ok := got["ARES_SRC_DIR"]; ok {
		t.Errorf("ARES_SRC_DIR key must be absent from eval env copy, got %v", got)
	}
	if got["KEEP_ME"] != "yes" {
		t.Errorf("KEEP_ME = %q, want yes", got["KEEP_ME"])
	}
	if src["ARES_SRC_DIR"] != "/real/src" {
		t.Errorf("source env map was mutated: %v", src)
	}
	if gotNil := evalAgentEnv(nil); gotNil == nil {
		t.Error("evalAgentEnv(nil) must return non-nil map")
	}
}
