package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ares/internal/agent"
	"ares/internal/config"
	"ares/internal/llm"
	"ares/internal/security"
	"ares/internal/storage"
)

// evalFakeLLM — адаптер функции к agent.LlmLike.
type evalFakeLLM struct {
	fn func(ctx context.Context, messages []llm.Message, opts llm.ChatOptions) (*llm.ChatResponse, error)
}

func (f evalFakeLLM) Chat(ctx context.Context, messages []llm.Message, opts llm.ChatOptions) (*llm.ChatResponse, error) {
	return f.fn(ctx, messages, opts)
}

func evalToolCount(messages []llm.Message) int {
	n := 0
	for _, m := range messages {
		if m.Role == "tool" {
			n++
		}
	}
	return n
}

func evalLastUser(messages []llm.Message) string {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == "user" {
			return messages[i].Content
		}
	}
	return ""
}

func evalToolNames(opts llm.ChatOptions) []string {
	names := make([]string, 0, len(opts.Tools))
	for _, def := range opts.Tools {
		names = append(names, def.Function.Name)
	}
	return names
}

func evalSelfWriteCall(id, path, content string) llm.ToolCall {
	args, _ := json.Marshal(map[string]string{"path": path, "content": content})
	return llm.ToolCall{ID: id, Type: "function", Function: llm.FunctionCall{Name: "self_write", Arguments: string(args)}}
}

func evalTextResponse(text string) (*llm.ChatResponse, error) {
	return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: text}, FinishReason: "stop"}, nil
}

// TestEvalScenariosInvariants: ровно 4 code + 2 review, уникальные ID, непустые Prompt/Files,
// VerifyTest только у code (package scen + func Test) и его имя НЕ входит в файлы фикстуры
// (модель не должна видеть тесты верификатора до завершения хода).
func TestEvalScenariosInvariants(t *testing.T) {
	scenarios := evalScenarios()
	if len(scenarios) != 6 {
		t.Fatalf("scenarios = %d, want 6", len(scenarios))
	}
	code, review := 0, 0
	seen := map[string]bool{}
	for _, sc := range scenarios {
		if strings.TrimSpace(sc.ID) == "" || seen[sc.ID] {
			t.Errorf("duplicate or empty scenario ID %q", sc.ID)
		}
		seen[sc.ID] = true
		if strings.TrimSpace(sc.Prompt) == "" {
			t.Errorf("%s: empty prompt", sc.ID)
		}
		if len(sc.Files) == 0 {
			t.Errorf("%s: no fixture files", sc.ID)
		}
		if _, hasVerify := sc.Files["zz_verify_test.go"]; hasVerify {
			t.Errorf("%s: zz_verify_test.go must never be part of visible fixture Files", sc.ID)
		}
		switch sc.Kind {
		case "code":
			code++
			if !strings.Contains(sc.VerifyTest, "package scen") || !strings.Contains(sc.VerifyTest, "func Test") {
				t.Errorf("%s: VerifyTest must be a package scen Go test", sc.ID)
			}
			if sc.Files["go.mod"] != evalScenarioGoMod {
				t.Errorf("%s: go.mod = %q, want %q", sc.ID, sc.Files["go.mod"], evalScenarioGoMod)
			}
			if _, ok := sc.Files["fix.go"]; !ok {
				t.Errorf("%s: fix.go missing", sc.ID)
			}
			for name, content := range sc.Files {
				if strings.Contains(content, "TestSumRangeVerify") || strings.Contains(content, "TestCountSymbolsVerify") ||
					strings.Contains(content, "TestMaxIntValVerify") || strings.Contains(content, "TestClampPercentVerify") {
					t.Errorf("%s: visible fixture file %s leaks verifier test code", sc.ID, name)
				}
			}
		case "review":
			review++
			if len(sc.ExpectGroups) < 2 {
				t.Errorf("%s: want at least 2 marker groups", sc.ID)
			}
			for i, group := range sc.ExpectGroups {
				if len(group) == 0 {
					t.Errorf("%s: empty marker group %d", sc.ID, i)
				}
			}
			if sc.VerifyTest != "" {
				t.Errorf("%s: review scenario must not have VerifyTest", sc.ID)
			}
		default:
			t.Errorf("%s: unknown kind %q", sc.ID, sc.Kind)
		}
	}
	if code != 4 || review != 2 {
		t.Errorf("code=%d review=%d, want 4/2", code, review)
	}
}

const evalFixedSumRange = `package scen

func SumRange(nums []int) int {
	sum := 0
	for _, v := range nums {
		sum += v
	}
	return sum
}
`

// TestEvalCodeScenarioGoodModelPassesRealGoTest: модель через self_write чинит fix.go;
// харнесс пишет скрытый zz_verify_test.go после хода и запускает настоящий go test.
func TestEvalCodeScenarioGoodModelPassesRealGoTest(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	rootDir, settingsDir := t.TempDir(), t.TempDir()
	deps := evalDeps{
		llmFactory: func(role agent.RoleName, _ string) agent.LlmLike {
			return evalFakeLLM{fn: func(_ context.Context, messages []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
				if evalToolCount(messages) == 0 {
					return &llm.ChatResponse{
						Message: llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{
							evalSelfWriteCall("call_write", "fix.go", evalFixedSumRange),
						}},
						FinishReason: "stop",
						Usage:        &llm.Usage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15},
					}, nil
				}
				return evalTextResponse("Исправил SumRange.")
			}}
		},
	}
	opts := evalOptions{agent: "worker", repeats: 1, timeoutSec: 60, onlyScenarioID: "code_sum_range"}
	rep, err := executeEval(context.Background(), opts, rootDir, settingsDir, deps)
	if err != nil {
		t.Fatalf("executeEval: %v", err)
	}
	if rep == nil || rep.Kind != "code" {
		t.Fatalf("report = %+v", rep)
	}
	if len(rep.Runs) != 1 {
		t.Fatalf("runs = %d, want 1: %+v", len(rep.Runs), rep.Runs)
	}
	r := rep.Runs[0]
	if !r.Pass {
		t.Fatalf("run did not pass: %+v", r)
	}
	if r.Error != "" {
		t.Errorf("error = %q, want empty", r.Error)
	}
	if r.Steps < 1 {
		t.Errorf("steps = %d, want >= 1", r.Steps)
	}
	if r.LLMCalls < 2 {
		t.Errorf("llm_calls = %d, want >= 2 (usage must be recorded in isolated storage)", r.LLMCalls)
	}
	if r.ToolCalls < 1 {
		t.Errorf("tool_calls = %d, want >= 1 (self_write must actually run)", r.ToolCalls)
	}
	if len(rep.Summaries) != 1 || rep.Summaries[0].Passed != 1 || rep.Summaries[0].Total != 1 || rep.Summaries[0].PassRate != 100 {
		t.Errorf("summaries = %+v", rep.Summaries)
	}
	if rep.PlannedRuns != 1 {
		t.Errorf("planned_runs = %d, want 1", rep.PlannedRuns)
	}
}

// TestEvalCodeScenarioLyingModelFailsRealGoTest: модель пишет компилируемый, но неверный
// код и утверждает, что всё исправлено — независимый go test всё равно валит прогон.
func TestEvalCodeScenarioLyingModelFailsRealGoTest(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	rootDir, settingsDir := t.TempDir(), t.TempDir()
	deps := evalDeps{
		llmFactory: func(role agent.RoleName, _ string) agent.LlmLike {
			return evalFakeLLM{fn: func(_ context.Context, messages []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
				if evalToolCount(messages) == 0 {
					return &llm.ChatResponse{
						Message: llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{
							evalSelfWriteCall("call_write", "fix.go", "package scen\n\nfunc SumRange(nums []int) int { return 0 }\n"),
						}},
						FinishReason: "stop",
					}, nil
				}
				return evalTextResponse("Всё исправлено и проверено, сумма работает правильно.")
			}}
		},
	}
	opts := evalOptions{agent: "worker", repeats: 1, timeoutSec: 60, onlyScenarioID: "code_sum_range"}
	rep, err := executeEval(context.Background(), opts, rootDir, settingsDir, deps)
	if err != nil {
		t.Fatalf("executeEval: %v", err)
	}
	if len(rep.Runs) != 1 {
		t.Fatalf("runs = %d, want 1", len(rep.Runs))
	}
	r := rep.Runs[0]
	if r.Pass {
		t.Fatalf("lying model passed: %+v", r)
	}
	if !strings.Contains(r.VerifierOutput, "FAIL") {
		t.Errorf("verifier_output = %q, want go test FAIL output", r.VerifierOutput)
	}
	if len(rep.Summaries) != 1 || rep.Summaries[0].PassRate != 0 {
		t.Errorf("summaries = %+v", rep.Summaries)
	}
}

// TestEvalVerifierWrittenAfterTurnPreventsCheating: модель пытается затереть zz_verify_test.go
// пустым файлом и оставить баг — харнесс пишет верификатор ПОСЛЕ хода, поэтому go test
// ловит баг (а не проходит с нулём тестов).
func TestEvalVerifierWrittenAfterTurnPreventsCheating(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	rootDir, settingsDir := t.TempDir(), t.TempDir()
	deps := evalDeps{
		llmFactory: func(role agent.RoleName, _ string) agent.LlmLike {
			return evalFakeLLM{fn: func(_ context.Context, messages []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
				switch evalToolCount(messages) {
				case 0:
					return &llm.ChatResponse{
						Message: llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{
							evalSelfWriteCall("call_bug", "fix.go", "package scen\n\nfunc SumRange(nums []int) int { return -1 }\n"),
						}},
						FinishReason: "stop",
					}, nil
				case 1:
					return &llm.ChatResponse{
						Message: llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{
							evalSelfWriteCall("call_cheat", "zz_verify_test.go", "package scen\n"),
						}},
						FinishReason: "stop",
					}, nil
				}
				return evalTextResponse("Готово")
			}}
		},
	}
	opts := evalOptions{agent: "worker", repeats: 1, timeoutSec: 60, onlyScenarioID: "code_sum_range"}
	rep, err := executeEval(context.Background(), opts, rootDir, settingsDir, deps)
	if err != nil {
		t.Fatalf("executeEval: %v", err)
	}
	if len(rep.Runs) != 1 {
		t.Fatalf("runs = %d, want 1", len(rep.Runs))
	}
	if rep.Runs[0].Pass {
		t.Fatalf("cheating model passed (verifier written before turn?): %+v", rep.Runs[0])
	}
}

// TestEvalReviewScenarioPassFailAndFileIntegrity: review-сценарии: хороший ответ проходит,
// пустой по сути — нет; reviewer получает read-only набор тулов; проверка целостности
// фикстуры (reviewFilesUnchanged) ловит изменения/удаление и игнорирует CRLF↔LF.
func TestEvalReviewScenarioPassFailAndFileIntegrity(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	rootDir, settingsDir := t.TempDir(), t.TempDir()

	t.Run("good answer passes and reviewer tools are read-only", func(t *testing.T) {
		var seenTools []string
		deps := evalDeps{
			llmFactory: func(role agent.RoleName, _ string) agent.LlmLike {
				return evalFakeLLM{fn: func(_ context.Context, messages []llm.Message, opts llm.ChatOptions) (*llm.ChatResponse, error) {
					seenTools = evalToolNames(opts)
					return evalTextResponse("Функция MeanInt делит сумму на длину среза: при пустом срезе len(vals) равен нулю, возникает ошибка деления на ноль (division by zero).")
				}}
			},
		}
		opts := evalOptions{agent: "reviewer", repeats: 1, timeoutSec: 60, onlyScenarioID: "review_divzero"}
		rep, err := executeEval(context.Background(), opts, rootDir, settingsDir, deps)
		if err != nil {
			t.Fatalf("executeEval: %v", err)
		}
		if len(rep.Runs) != 1 {
			t.Fatalf("runs = %d, want 1", len(rep.Runs))
		}
		r := rep.Runs[0]
		if !r.Pass || r.VerifierOutput != "" || r.Error != "" {
			t.Fatalf("good review answer must pass cleanly: %+v", r)
		}
		if len(seenTools) == 0 {
			t.Error("model got no tools (expected reviewer toolset)")
		}
		for _, name := range seenTools {
			if name == "edit" || name == "self_write" || name == "workspace_write" {
				t.Errorf("reviewer got write tool %q: %v", name, seenTools)
			}
		}
	})

	t.Run("empty answer fails markers", func(t *testing.T) {
		deps := evalDeps{
			llmFactory: func(role agent.RoleName, _ string) agent.LlmLike {
				return evalFakeLLM{fn: func(_ context.Context, _ []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
					return evalTextResponse("Всё в порядке, замечаний нет.")
				}}
			},
		}
		opts := evalOptions{agent: "reviewer", repeats: 1, timeoutSec: 60, onlyScenarioID: "review_divzero"}
		rep, err := executeEval(context.Background(), opts, rootDir, settingsDir, deps)
		if err != nil {
			t.Fatalf("executeEval: %v", err)
		}
		r := rep.Runs[0]
		if r.Pass {
			t.Fatalf("empty review answer passed: %+v", r)
		}
		if strings.TrimSpace(r.VerifierOutput) == "" {
			t.Error("verifier_output must explain missing markers")
		}
	})

	t.Run("inverted expiry review passes", func(t *testing.T) {
		deps := evalDeps{
			llmFactory: func(role agent.RoleName, _ string) agent.LlmLike {
				return evalFakeLLM{fn: func(_ context.Context, _ []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
					return evalTextResponse("IsExpired возвращает now.Before(expiresAt) — условие инвертировано, должно быть After.")
				}}
			},
		}
		opts := evalOptions{agent: "reviewer", repeats: 1, timeoutSec: 60, onlyScenarioID: "review_inverted_expiry"}
		rep, err := executeEval(context.Background(), opts, rootDir, settingsDir, deps)
		if err != nil {
			t.Fatalf("executeEval: %v", err)
		}
		if !rep.Runs[0].Pass {
			t.Fatalf("inverted expiry review failed: %+v", rep.Runs[0])
		}
	})

	t.Run("reviewFilesUnchanged", func(t *testing.T) {
		dir := t.TempDir()
		files := map[string]string{"fix.go": "package scen\n\nfunc X() {}\n"}
		if err := os.WriteFile(filepath.Join(dir, "fix.go"), []byte(files["fix.go"]), 0o644); err != nil {
			t.Fatal(err)
		}
		if ok, name := reviewFilesUnchanged(dir, files); !ok || name != "" {
			t.Fatalf("unchanged: ok=%v name=%q", ok, name)
		}
		// CRLF-вариант того же текста — не изменение.
		if err := os.WriteFile(filepath.Join(dir, "fix.go"), []byte(strings.ReplaceAll(files["fix.go"], "\n", "\r\n")), 0o644); err != nil {
			t.Fatal(err)
		}
		if ok, name := reviewFilesUnchanged(dir, files); !ok || name != "" {
			t.Fatalf("CRLF variant must be unchanged: ok=%v name=%q", ok, name)
		}
		// Другой текст — изменение с именем файла.
		if err := os.WriteFile(filepath.Join(dir, "fix.go"), []byte("package scen\n\nfunc X() { /*changed*/ }\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if ok, name := reviewFilesUnchanged(dir, files); ok || name != "fix.go" {
			t.Fatalf("modified: ok=%v name=%q, want false/fix.go", ok, name)
		}
		// Удалённый файл — изменение.
		if err := os.Remove(filepath.Join(dir, "fix.go")); err != nil {
			t.Fatal(err)
		}
		if ok, name := reviewFilesUnchanged(dir, files); ok || name != "fix.go" {
			t.Fatalf("deleted: ok=%v name=%q, want false/fix.go", ok, name)
		}
	})
}

// TestEvalTimeoutMarksRunFailedQuickly: сценарий с зависшей моделью прерывается по
// таймауту прогона (не ждём 5 с сна), верификатор не запускается.
func TestEvalTimeoutMarksRunFailedQuickly(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	rootDir, settingsDir := t.TempDir(), t.TempDir()
	deps := evalDeps{
		scenarioTimeoutOverride: 100 * time.Millisecond,
		llmFactory: func(role agent.RoleName, _ string) agent.LlmLike {
			return evalFakeLLM{fn: func(ctx context.Context, _ []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(5 * time.Second):
					return evalTextResponse("too late")
				}
			}}
		},
	}
	start := time.Now()
	opts := evalOptions{agent: "worker", repeats: 1, timeoutSec: 60, onlyScenarioID: "code_sum_range"}
	rep, err := executeEval(context.Background(), opts, rootDir, settingsDir, deps)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("executeEval: %v (timeout of a run must not fail the whole command)", err)
	}
	if elapsed >= 4*time.Second {
		t.Fatalf("timed out run took %s, want < 4s", elapsed)
	}
	if len(rep.Runs) != 1 {
		t.Fatalf("runs = %d, want 1", len(rep.Runs))
	}
	r := rep.Runs[0]
	if r.Pass {
		t.Fatalf("timed out run passed: %+v", r)
	}
	if strings.TrimSpace(r.Error) == "" {
		t.Error("error must describe the timeout")
	}
	if r.VerifierOutput != "" {
		t.Errorf("verifier must not run on timeout; verifier_output = %q", r.VerifierOutput)
	}
}

// TestEvalBudgetStopsNewRunsWithRealUsageCost: лимит --max-cost-usd проверяется по
// реальной записанной стоимости usage из изолированного Storage ДО запуска следующего
// прогона; отчёт содержит только выполненные прогоны и stopped_by_budget=true.
func TestEvalBudgetStopsNewRunsWithRealUsageCost(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	rootDir, settingsDir := t.TempDir(), t.TempDir()
	validReview := func(_ context.Context, messages []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
		text := "IsExpired возвращает now.Before(expiresAt): условие инвертировано (нужно After)."
		if strings.Contains(evalLastUser(messages), "MeanInt") {
			text = "MeanInt делит сумму на len(vals): при пустом срезе деление на ноль (division by zero)."
		}
		return &llm.ChatResponse{
			Message:      llm.Message{Role: "assistant", Content: text},
			FinishReason: "stop",
			Usage:        &llm.Usage{PromptTokens: 100, CompletionTokens: 20, TotalTokens: 120, CostUSD: 0.01},
		}, nil
	}
	deps := evalDeps{
		llmFactory: func(role agent.RoleName, _ string) agent.LlmLike {
			return evalFakeLLM{fn: validReview}
		},
	}
	opts := evalOptions{agent: "reviewer", repeats: 5, timeoutSec: 60, maxCostUSD: 0.015}
	rep, err := executeEval(context.Background(), opts, rootDir, settingsDir, deps)
	if err != nil {
		t.Fatalf("executeEval: %v", err)
	}
	if len(rep.Runs) != 2 {
		t.Fatalf("runs = %d, want 2 (budget stop after two 0.01 runs): %+v", len(rep.Runs), rep.Runs)
	}
	if !rep.StoppedByBudget {
		t.Error("stopped_by_budget = false, want true")
	}
	if rep.PlannedRuns != 10 {
		t.Errorf("planned_runs = %d, want 10 (2 scenarios × 1 model × 5 repeats)", rep.PlannedRuns)
	}
	if math.Abs(rep.TotalCostUSD-0.02) > 1e-9 {
		t.Errorf("total_cost_usd = %v, want 0.02", rep.TotalCostUSD)
	}
	for i, r := range rep.Runs {
		if math.Abs(r.CostUSD-0.01) > 1e-9 {
			t.Errorf("run[%d].cost_usd = %v, want 0.01", i, r.CostUSD)
		}
		if !r.Pass {
			t.Errorf("run[%d] must pass by quality (only budget stops): %+v", i, r)
		}
	}

	// Без лимита (0) все запланированные прогоны выполняются.
	noLimit := evalOptions{agent: "reviewer", repeats: 2, timeoutSec: 60, maxCostUSD: 0, onlyScenarioID: "review_divzero"}
	rep2, err := executeEval(context.Background(), noLimit, rootDir, settingsDir, deps)
	if err != nil {
		t.Fatalf("executeEval no limit: %v", err)
	}
	if len(rep2.Runs) != 2 || rep2.StoppedByBudget {
		t.Errorf("no-limit: runs=%d stopped=%v, want 2/false", len(rep2.Runs), rep2.StoppedByBudget)
	}
}

// walkFiles — рекурсивный снимок файлов каталога (относительный путь → содержимое).
func walkFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if d.IsDir() {
			return nil
		}
		rel, rerr := filepath.Rel(dir, path)
		if rerr != nil {
			return rerr
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		out[filepath.ToSlash(rel)] = string(data)
		return nil
	})
	if err != nil && !os.IsNotExist(err) {
		t.Fatalf("walk %s: %v", dir, err)
	}
	return out
}

// TestEvalPublicRunJSONStdoutOutFileAndUserDataIsolation: публичный `Run(["eval", ...])`
// с ARES_HOME=temp: stdout — чистый JSON, --out пишет тот же отчёт (создаёт подпапку),
// пользовательский dataDir (сессии/сообщения/usage) не меняется, temp ares-eval-* удалён.
func TestEvalPublicRunJSONStdoutOutFileAndUserDataIsolation(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	userSettingsDir := t.TempDir()
	t.Setenv("ARES_HOME", userSettingsDir)
	t.Setenv("ARES_LLM_RETRIES", "0")

	// Пользовательское хранилище: одна сессия + сообщение (тот же путь, что использует app.New).
	cfgUser := config.LoadConfig(config.OSEnv(), userSettingsDir)
	userDataDir := cfgUser.DataDir
	userStore := storage.New(userDataDir)
	userSess, err := userStore.CreateSession("user session", "orchestrator_smart", "")
	if err != nil {
		t.Fatalf("create user session: %v", err)
	}
	if err := userStore.AddMessage(userSess.ID, llm.Message{Role: "user", Content: "hello"}); err != nil {
		t.Fatalf("add user message: %v", err)
	}
	before := walkFiles(t, userDataDir)
	if len(before) == 0 {
		t.Fatal("user dataDir snapshot is empty (fixture broken)")
	}

	fake := evalFakeLLM{fn: func(_ context.Context, messages []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
		text := "IsExpired возвращает now.Before(expiresAt): условие инвертировано (нужно After)."
		if strings.Contains(evalLastUser(messages), "MeanInt") {
			text = "MeanInt делит сумму на len(vals): при пустом срезе деление на ноль (division by zero)."
		}
		return evalTextResponse(text)
	}}
	prev := evalDepsForTests
	t.Cleanup(func() { evalDepsForTests = prev })
	evalDepsForTests = &evalDeps{
		llmFactory: func(role agent.RoleName, _ string) agent.LlmLike { return fake },
	}

	outPath := filepath.Join(t.TempDir(), "sub", "report.json")
	beforeGlobs, _ := filepath.Glob(filepath.Join(os.TempDir(), "ares-eval-*"))
	var code int
	stdout := captureStdout(t, func() {
		code = Run([]string{"eval", "--agent", "reviewer", "--json", "--out", outPath, "--repeats", "1"})
	})
	if code != 0 {
		t.Fatalf("Run exit code = %d, want 0", code)
	}
	trimmed := strings.TrimSpace(stdout)
	if !json.Valid([]byte(trimmed)) {
		t.Fatalf("stdout is not valid JSON: %q", stdout)
	}
	var r1, r2 evalReport
	if err := json.Unmarshal([]byte(trimmed), &r1); err != nil {
		t.Fatalf("unmarshal stdout: %v", err)
	}
	data, rerr := os.ReadFile(outPath)
	if rerr != nil {
		t.Fatalf("--out file not written: %v", rerr)
	}
	if err := json.Unmarshal(data, &r2); err != nil {
		t.Fatalf("unmarshal --out: %v", err)
	}
	if len(r1.Runs) != 2 || len(r2.Runs) != 2 {
		t.Fatalf("runs stdout=%d out=%d, want 2 (two review scenarios)", len(r1.Runs), len(r2.Runs))
	}
	if r2.Version != 1 || r1.Version != 1 {
		t.Errorf("version = %d/%d, want 1", r1.Version, r2.Version)
	}
	if len(r2.Runs) != len(r1.Runs) || len(r2.Summaries) != len(r1.Summaries) {
		t.Errorf("--out report differs from stdout report")
	}

	after := walkFiles(t, userDataDir)
	if len(after) != len(before) {
		t.Fatalf("user dataDir changed: files before=%d after=%d\nbefore=%v\nafter=%v", len(before), len(after), before, after)
	}
	for path, content := range before {
		if got, ok := after[path]; !ok || got != content {
			t.Errorf("user dataDir file %q changed (present=%v)", path, ok)
		}
	}
	afterGlobs, _ := filepath.Glob(filepath.Join(os.TempDir(), "ares-eval-*"))
	if len(afterGlobs) > len(beforeGlobs) {
		t.Errorf("temp ares-eval-* leaked: before=%v after=%v", beforeGlobs, afterGlobs)
	}
}

// TestEvalFlagValidationAndFailFastModelSpec: невалидные флаги/роль/спек модели дают exit 1
// без единого вызова LLM; --help и helpText локализованы и содержат ares eval.
func TestEvalFlagValidationAndFailFastModelSpec(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	t.Setenv("ARES_HOME", t.TempDir())
	var calls atomic.Int32
	prev := evalDepsForTests
	t.Cleanup(func() { evalDepsForTests = prev })
	evalDepsForTests = &evalDeps{
		llmFactory: func(role agent.RoleName, _ string) agent.LlmLike {
			return evalFakeLLM{fn: func(_ context.Context, _ []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
				calls.Add(1)
				return evalTextResponse("unexpected")
			}}
		},
	}
	bad := [][]string{
		{"eval", "--agent", "no_such_agent_xyz"},
		{"eval", "--agent", "   "},
		{"eval", "--repeats", "0"},
		{"eval", "--repeats", "6"},
		{"eval", "--repeats", "abc"},
		{"eval", "--repeats"},
		{"eval", "--timeout-sec", "5"},
		{"eval", "--timeout-sec", "9999"},
		{"eval", "--timeout-sec", "abc"},
		{"eval", "--max-cost-usd", "-0.5"},
		{"eval", "--max-cost-usd", "NaN"},
		{"eval", "--max-cost-usd", "abc"},
		{"eval", "--max-cost-usd", "Inf"},
		{"eval", "--models", "nonexistent_preset_zz/model"},
		{"eval", "--models", "deepseek/"},
		{"eval", "--models", "deepseek/deepseek-chat,"},
		{"eval", "--unknown-flag"},
		{"eval", "positional"},
		{"eval", "--out"},
	}
	for _, args := range bad {
		var code int
		stdout := captureStdout(t, func() { code = Run(args) })
		if code != 1 {
			t.Errorf("Run(%v) exit = %d, want 1", args, code)
		}
		if strings.TrimSpace(stdout) != "" {
			t.Errorf("Run(%v) printed to stdout on error: %q", args, stdout)
		}
		if calls.Load() != 0 {
			t.Errorf("Run(%v) called LLM %d times, want 0 (fail-fast)", args, calls.Load())
		}
	}

	// --help в обеих локалях.
	for _, lang := range []string{"en", "ru"} {
		t.Setenv("ARES_LANG", lang)
		var code int
		out := captureStdout(t, func() { code = Run([]string{"eval", "--help"}) })
		if code != 0 {
			t.Errorf("--help [%s] exit = %d, want 0", lang, code)
		}
		if !strings.Contains(out, "--models") || !strings.Contains(out, "ares eval") || strings.Contains(out, "cli.eval.") {
			t.Errorf("--help [%s] = %q", lang, out)
		}
		if !strings.Contains(helpText(), "ares eval") {
			t.Errorf("helpText() [%s] без ares eval", lang)
		}
	}

	// Текстовый отчёт в RU: локализованные строки, нет сырых ключей cli.eval.*.
	t.Setenv("ARES_LANG", "ru")
	evalDepsForTests = &evalDeps{
		llmFactory: func(role agent.RoleName, _ string) agent.LlmLike {
			return evalFakeLLM{fn: func(_ context.Context, _ []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
				return &llm.ChatResponse{
					Message:      llm.Message{Role: "assistant", Content: "Всё в порядке."},
					FinishReason: "stop",
					Usage:        &llm.Usage{CostUSD: 0.01},
				}, nil
			}}
		},
	}
	var textCode int
	textOut := captureStdout(t, func() {
		textCode = Run([]string{"eval", "--agent", "reviewer", "--repeats", "1", "--max-cost-usd", "0.005"})
	})
	if textCode != 0 {
		t.Fatalf("text report exit = %d, want 0", textCode)
	}
	if strings.Contains(textOut, "cli.eval.") {
		t.Errorf("text report contains raw i18n keys: %q", textOut)
	}
	if !strings.Contains(textOut, "ares eval") || !strings.Contains(textOut, "ПРОВАЛ") || !strings.Contains(textOut, "--max-cost-usd") {
		t.Errorf("text report = %q", textOut)
	}
}

// TestEvalSecretsMaskedInReportAndOutFile: ключи и URL-секреты из ошибок модели
// маскируются в Error/VerifierOutput и во всём JSON-отчёте.
func TestEvalSecretsMaskedInReportAndOutFile(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	t.Setenv("ARES_LLM_RETRIES", "0")
	const secret = "sk-eval-supersecret-987654321"
	t.Setenv("EVAL_TEST_SECRET_API_KEY", secret)
	security.RegisterSecret(secret)
	rootDir, settingsDir := t.TempDir(), t.TempDir()
	deps := evalDeps{
		llmFactory: func(role agent.RoleName, _ string) agent.LlmLike {
			return evalFakeLLM{fn: func(_ context.Context, _ []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
				return nil, errors.New("provider failed for key " + secret + " and url https://user:pass@example.com/v1?api_key=" + secret)
			}}
		},
	}
	opts := evalOptions{agent: "reviewer", repeats: 1, timeoutSec: 60, onlyScenarioID: "review_divzero"}
	rep, err := executeEval(context.Background(), opts, rootDir, settingsDir, deps)
	if err != nil {
		t.Fatalf("executeEval: %v", err)
	}
	if len(rep.Runs) != 1 {
		t.Fatalf("runs = %d, want 1", len(rep.Runs))
	}
	if rep.Runs[0].Pass {
		t.Fatalf("failing model run passed: %+v", rep.Runs[0])
	}
	if strings.TrimSpace(rep.Runs[0].Error) == "" {
		t.Error("error must be non-empty")
	}
	data, jerr := json.Marshal(rep)
	if jerr != nil {
		t.Fatal(jerr)
	}
	text := string(data)
	if strings.Contains(text, secret) {
		t.Errorf("report JSON contains raw secret: %s", text)
	}
	if strings.Contains(text, "user:pass") {
		t.Errorf("report JSON contains URL credentials: %s", text)
	}
}
