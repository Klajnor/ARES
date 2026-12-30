package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"ares/internal/agent"
	"ares/internal/app"
	"ares/internal/config"
	"ares/internal/fsutil"
	"ares/internal/i18n"
	"ares/internal/providers"
	"ares/internal/roles"
	"ares/internal/security"
	"ares/internal/selfupdate"
	"ares/internal/storage"
	"ares/internal/tools"
)

// evalOptions — разобранные флаги `ares eval`.
type evalOptions struct {
	agent          string  // default "worker"
	modelsRaw      string  // сырая строка --models ("" — не задано)
	repeats        int     // 1..5, default 1
	timeoutSec     int     // 10..900, default 180
	maxCostUSD     float64 // >= 0, default 0 (без лимита)
	outPath        string
	asJSON         bool
	onlyScenarioID string // только для внутренних unit-тестов (не CLI-флаг)
}

// evalDeps — точки инъекции для тестов (production — нулевые значения).
type evalDeps struct {
	llmFactory              func(role agent.RoleName, model string) agent.LlmLike
	runProcess              func(ctx context.Context, name string, args []string, cwd string, timeout time.Duration, extraEnv []string) (selfupdate.CmdResult, error)
	scenarioTimeoutOverride time.Duration
}

// evalDepsForTests подменяется только в тестах (без t.Parallel(), сброс в t.Cleanup).
var evalDepsForTests *evalDeps

type evalRunResult struct {
	Scenario       string  `json:"scenario"`
	Kind           string  `json:"kind"`
	ModelSpec      string  `json:"model_spec"`
	Provider       string  `json:"provider"`
	Model          string  `json:"model"`
	Repeat         int     `json:"repeat"`
	Pass           bool    `json:"pass"`
	DurationMs     int64   `json:"duration_ms"`
	Steps          int     `json:"steps"`
	LLMCalls       int     `json:"llm_calls"`
	ToolCalls      int     `json:"tool_calls"`
	CostUSD        float64 `json:"cost_usd"`
	StopReason     string  `json:"stop_reason"`
	Error          string  `json:"error,omitempty"`
	VerifierOutput string  `json:"verifier_output,omitempty"`
}

type evalModelSummary struct {
	ModelSpec     string  `json:"model_spec"`
	Total         int     `json:"total"`
	Passed        int     `json:"passed"`
	PassRate      float64 `json:"pass_rate"` // процент 0..100: 100*Passed/Total
	AvgDurationMs int64   `json:"avg_duration_ms"`
	TotalCostUSD  float64 `json:"total_cost_usd"`
	AvgSteps      float64 `json:"avg_steps"`
}

type evalReport struct {
	Version         int                `json:"version"`
	CreatedAt       string             `json:"created_at"`
	Agent           string             `json:"agent"`
	Kind            string             `json:"kind"`
	Repeats         int                `json:"repeats"`
	MaxCostUSD      float64            `json:"max_cost_usd,omitempty"`
	StoppedByBudget bool               `json:"stopped_by_budget"`
	PlannedRuns     int                `json:"planned_runs"`
	TotalCostUSD    float64            `json:"total_cost_usd"`
	Runs            []evalRunResult    `json:"runs"`
	Summaries       []evalModelSummary `json:"summaries"`
}

// evalSanitize маскирует секреты/URL и усекает текст отчёта.
func evalSanitize(s string, max int) string {
	return fsutil.Truncate(security.Redact(security.MaskURLSecrets(s)), max)
}

// parseEvalArgs разбирает флаги `ares eval` (оба написания --flag value и --flag=value).
func parseEvalArgs(args []string) (evalOptions, bool, error) {
	opts := evalOptions{agent: "worker", repeats: 1, timeoutSec: 180}
	usage := t("cli.eval.usage")
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--help" || arg == "-h":
			return opts, true, nil
		case arg == "--json":
			opts.asJSON = true
		case arg == "--agent" || strings.HasPrefix(arg, "--agent="):
			v, ok := flagInlineOrNext(arg, args, &i)
			if !ok {
				return opts, false, fmt.Errorf("%s", t("cli.eval.error.flagValue", "--agent"))
			}
			v = strings.TrimSpace(v)
			if v == "" {
				return opts, false, fmt.Errorf("%s", t("cli.eval.error.agentEmpty"))
			}
			opts.agent = v
		case arg == "--models" || strings.HasPrefix(arg, "--models="):
			v, ok := flagInlineOrNext(arg, args, &i)
			if !ok {
				return opts, false, fmt.Errorf("%s", t("cli.eval.error.flagValue", "--models"))
			}
			opts.modelsRaw = v
		case arg == "--repeats" || strings.HasPrefix(arg, "--repeats="):
			v, ok := flagInlineOrNext(arg, args, &i)
			if !ok {
				return opts, false, fmt.Errorf("%s", t("cli.eval.error.flagValue", "--repeats"))
			}
			n, aerr := strconv.Atoi(strings.TrimSpace(v))
			if aerr != nil || n < 1 || n > 5 {
				return opts, false, fmt.Errorf("%s", security.Redact(t("cli.eval.error.repeats", v)))
			}
			opts.repeats = n
		case arg == "--timeout-sec" || strings.HasPrefix(arg, "--timeout-sec="):
			v, ok := flagInlineOrNext(arg, args, &i)
			if !ok {
				return opts, false, fmt.Errorf("%s", t("cli.eval.error.flagValue", "--timeout-sec"))
			}
			n, aerr := strconv.Atoi(strings.TrimSpace(v))
			if aerr != nil || n < 10 || n > 900 {
				return opts, false, fmt.Errorf("%s", security.Redact(t("cli.eval.error.timeoutSec", v)))
			}
			opts.timeoutSec = n
		case arg == "--max-cost-usd" || strings.HasPrefix(arg, "--max-cost-usd="):
			v, ok := flagInlineOrNext(arg, args, &i)
			if !ok {
				return opts, false, fmt.Errorf("%s", t("cli.eval.error.flagValue", "--max-cost-usd"))
			}
			f, perr := strconv.ParseFloat(strings.TrimSpace(v), 64)
			if perr != nil || f < 0 || math.IsNaN(f) || math.IsInf(f, 0) {
				return opts, false, fmt.Errorf("%s", security.Redact(t("cli.eval.error.maxCost", v)))
			}
			opts.maxCostUSD = f
		case arg == "--out" || strings.HasPrefix(arg, "--out="):
			v, ok := flagInlineOrNext(arg, args, &i)
			if !ok || strings.TrimSpace(v) == "" {
				return opts, false, fmt.Errorf("%s", t("cli.eval.error.flagValue", "--out"))
			}
			opts.outPath = v
		default:
			return opts, false, fmt.Errorf("%s", security.Redact(t("cli.eval.error.unknownArg", arg, usage)))
		}
	}
	return opts, false, nil
}

// evalModelLabel — читаемая метка модели (providerID или API-тип через '/').
func evalModelLabel(rc roles.RoleConfig) string {
	ref := strings.TrimSpace(rc.ProviderID)
	if ref == "" {
		ref = strings.TrimSpace(rc.Provider)
	}
	if ref == "" {
		return rc.Model
	}
	return ref + "/" + rc.Model
}

// evalModelNeedsKey сообщает, требует ли провайдер модели API-ключ
// (по пресетам providers: ProviderID или MatchIn по API/endpoint).
func evalModelNeedsKey(presets []providers.Provider, rc roles.RoleConfig) bool {
	var preset providers.Provider
	found := false
	if id := strings.TrimSpace(rc.ProviderID); id != "" {
		for _, p := range presets {
			if strings.EqualFold(p.ID, id) {
				preset, found = p, true
				break
			}
		}
	}
	if !found {
		preset, found = providers.MatchIn(presets, rc.Provider, rc.BaseURL)
	}
	return found && preset.NeedsKey
}

// evalExcludedToolNames — инструменты, исключаемые из прогонов `ares eval`:
//   - self_config: работает через Runtime-замыкание на пользовательский settingsDir/ares.db;
//   - go_sdk, evolution_setup: ставят Go SDK/исходники глобально вне evalRoot;
//   - self_trial: собирает/ставит trial-бинарники и управляет процессами;
//   - shell_exec: произвольные команды в обход path guards (проверку кода делает харнесс
//     напрямую через `go test` после хода, модели shell для сценариев не нужен);
//   - web_fetch: сетевые GET по URL модели — недетерминизм сравнения моделей, зависимость
//     от внешних сайтов и доступ к локальным HTTP-сервисам машины; в эвалах не нужен;
//   - shell_process: запуск/остановка фоновых процессов относится к фоновому shell,
//     который в эвалах отключён (и ToolContext.BgShells в эвалах не задан);
//   - knowledge_sync: синхронизация с реальным remote по env пользователя — выход за пределы evalRoot.
//
// Дополнительно evalFilteredTools вырезает все `mcp_*` и `plugin_*` (пользовательские
// MCP-серверы и плагины вообще не подключаются: app.New вызывается с DisableMCP: true и
// DisablePlugins: true).
var evalExcludedToolNames = map[string]bool{
	"self_config":     true,
	"go_sdk":          true,
	"evolution_setup": true,
	"self_trial":      true,
	"shell_exec":      true,
	"web_fetch":       true,
	"shell_process":   true,
	"knowledge_sync":  true,
}

// evalFilteredTools возвращает новый слайс инструментов без evalExcludedToolNames и без
// MCP/плагинных тулов (префиксы `mcp_`/`plugin_`). Исходный слайс не мутируется;
// AgentSystem.Run регистрирует в registry хода только ToolsForRole(role, filtered), поэтому
// исключённые тулы модели вообще не видны. Фильтр `mcp_`/`plugin_` — защита в глубину:
// основной путь — DisableMCP: true и DisablePlugins: true в app.New, при которых в rt.Tools
// этих тулов нет вообще.
func evalFilteredTools(all []tools.Tool) []tools.Tool {
	out := make([]tools.Tool, 0, len(all))
	for _, tl := range all {
		if evalExcludedToolNames[tl.Name] || strings.HasPrefix(tl.Name, "mcp_") || strings.HasPrefix(tl.Name, "plugin_") {
			continue
		}
		out = append(out, tl)
	}
	return out
}

// evalAgentEnv возвращает копию env для изолированных эвалов без ARES_SRC_DIR
// (защитный слой от поиска исходников АРЭС через upgradeRootDir; исходная map не меняется).
func evalAgentEnv(env map[string]string) map[string]string {
	out := maps.Clone(env)
	if out == nil {
		out = map[string]string{}
	}
	delete(out, "ARES_SRC_DIR")
	return out
}

// cloneRolesWithModel копирует конфиг ролей, подменяет модель/ключ агента agentName и
// отключает делегирование у ВСЕХ ролей копии (CanDelegate=false, DelegateTo=nil): в eval
// нет субагентов — ни дочерних Run без RootDir (upgradeRootDir увёл бы их вне scenarioDir),
// ни примеси другой модели в model_spec/cost_usd. Исходный rt.Roles не мутируется.
func cloneRolesWithModel(rc *roles.Config, agentName string, modelRC roles.RoleConfig) *roles.Config {
	if rc == nil {
		return nil
	}
	cp := *rc
	cp.Roles = make(map[string]*roles.RoleConfig, len(rc.Roles))
	for name, r := range rc.Roles {
		if r == nil {
			continue
		}
		roleCopy := *r
		roleCopy.CanDelegate = false
		roleCopy.DelegateTo = nil
		cp.Roles[name] = &roleCopy
	}
	m := modelRC
	m.CanDelegate = false
	m.DelegateTo = nil
	cp.Roles[agentName] = &m
	return &cp
}

// evalRunToolContext собирает ToolContext одного прогона `ares eval`: все пути (включая
// SettingsDir) лежат внутри evalRoot/scenarioDir; пользовательский settingsDir в
// инструменты прогона не передаётся (он нужен только Runtime на старте для чтения
// настроек/ключей и ResolveRoleAPIKey).
func evalRunToolContext(scenarioDir, evalRoot, roleName string) tools.ToolContext {
	return tools.ToolContext{
		RootDir:       scenarioDir,
		WorkspaceDir:  scenarioDir,
		WorkspaceDirs: []string{scenarioDir},
		DataDir:       filepath.Join(evalRoot, "tctx_data"),
		SessionsDir:   filepath.Join(evalRoot, "store", "sessions"),
		KnowledgeDir:  filepath.Join(evalRoot, "tctx_knowledge"),
		SettingsDir:   filepath.Join(evalRoot, "tctx_settings"),
		Role:          roleName,
	}
}

// reviewFilesUnchanged проверяет, что все файлы фикстуры ревью на месте и их текст не
// изменён (CRLF→LF нормализуется). Возвращает false и имя первого несовпадения.
func reviewFilesUnchanged(dir string, files map[string]string) (bool, string) {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return false, name
		}
		want := strings.ReplaceAll(files[name], "\r\n", "\n")
		if strings.ReplaceAll(string(got), "\r\n", "\n") != want {
			return false, name
		}
	}
	return true, ""
}

// executeEval выполняет прогоны `ares eval` и возвращает отчёт (ничего не печатает).
// Все сессии/usage/снапшоты и рабочие папки живут в evalRoot (os.MkdirTemp) и удаляются
// по завершении; пользовательский dataDir не изменяется.
func executeEval(ctx context.Context, opts evalOptions, rootDir, settingsDir string, deps evalDeps) (*evalReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(opts.agent) == "" {
		opts.agent = "worker"
	}
	if opts.repeats < 1 {
		opts.repeats = 1
	}
	if opts.timeoutSec < 1 {
		opts.timeoutSec = 180
	}
	// DisableMCP и DisablePlugins: пользовательские MCP-серверы из mcp.json и плагины из
	// <settingsDir>/plugins не запускаются и не подключаются.
	rt, err := app.New(app.Options{RootDir: rootDir, SettingsDir: settingsDir, Env: config.OSEnv(), DisableMCP: true, DisablePlugins: true})
	if err != nil {
		return nil, err
	}
	defer rt.Close()
	snap := rt.SnapshotSettings()
	lang := snap.Config.Lang
	if strings.TrimSpace(lang) == "" {
		lang = i18n.Lang()
	}
	if snap.Roles == nil {
		return nil, fmt.Errorf("%s", t("cli.eval.error.agentUnknown", security.Redact(opts.agent), ""))
	}
	baseRoleCfg := snap.Roles.Role(opts.agent)
	if baseRoleCfg == nil {
		return nil, fmt.Errorf("%s", t("cli.eval.error.agentUnknown", security.Redact(opts.agent), security.Redact(strings.Join(snap.Roles.Order, ", "))))
	}

	// Набор сценариев по эффективным инструментам роли: есть запись кода → code, иначе review.
	roleTools := snap.Roles.ToolsForRole(opts.agent, rt.Tools)
	hasWrite := false
	for _, tl := range roleTools {
		if tl.Name == "edit" || tl.Name == "self_write" || tl.Name == "workspace_write" {
			hasWrite = true
			break
		}
	}
	kind := "review"
	if hasWrite {
		kind = "code"
	}
	var scenarios []evalScenario
	for _, sc := range evalScenarios() {
		if opts.onlyScenarioID != "" {
			if sc.ID == opts.onlyScenarioID {
				scenarios = append(scenarios, sc)
				kind = sc.Kind
			}
			continue
		}
		if sc.Kind == kind {
			scenarios = append(scenarios, sc)
		}
	}
	if len(scenarios) == 0 {
		return nil, fmt.Errorf("eval: no scenarios for role %q", opts.agent)
	}

	// Разрешение моделей (до запуска любых прогонов).
	presets, perr := providers.Load(settingsDir)
	if perr != nil {
		presets = providers.Presets()
	}
	var modelCfgs []roles.RoleConfig
	var modelLabels []string
	addModel := func(rc roles.RoleConfig, label string) {
		if strings.TrimSpace(rc.APIKey) != "" {
			security.RegisterSecret(rc.APIKey)
		}
		modelCfgs = append(modelCfgs, rc)
		modelLabels = append(modelLabels, label)
	}
	if strings.TrimSpace(opts.modelsRaw) == "" {
		rc := *baseRoleCfg
		// Fallback-цепочка роли в эвалах отключена: измеряется ровно указанная модель.
		rc.FallbackModels = nil
		if strings.TrimSpace(rc.APIKey) == "" {
			rc.APIKey = rt.ResolveRoleAPIKey(opts.agent, rc)
		}
		addModel(rc, evalModelLabel(rc))
	} else {
		for _, part := range strings.Split(opts.modelsRaw, ",") {
			spec := strings.TrimSpace(part)
			if spec == "" {
				return nil, fmt.Errorf("%s", t("cli.eval.error.badModels"))
			}
			mrc, rerr := roles.ResolveModelSpec(presets, *baseRoleCfg, spec, lang)
			if rerr != nil {
				return nil, fmt.Errorf("%s", security.Redact(t("cli.eval.error.badModelSpec", spec, rerr.Error())))
			}
			mrc.APIKey = rt.ResolveRoleAPIKey(opts.agent, mrc)
			addModel(mrc, spec)
		}
	}
	if deps.llmFactory == nil {
		for i, rc := range modelCfgs {
			if !evalModelNeedsKey(presets, rc) || strings.TrimSpace(rc.APIKey) != "" {
				continue
			}
			prov := strings.TrimSpace(rc.ProviderID)
			if prov == "" {
				prov = strings.TrimSpace(rc.Provider)
			}
			return nil, fmt.Errorf("%s", t("cli.eval.error.missingKey", security.Redact(modelLabels[i]), security.Redact(prov)))
		}
	}

	goBin := ""
	if kind == "code" {
		goBin = selfupdate.FindGoBinary()
		if goBin == "" {
			return nil, fmt.Errorf("%s", t("cli.eval.error.goMissing"))
		}
	}

	evalRoot, err := os.MkdirTemp("", "ares-eval-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(evalRoot)
	isolatedStore := storage.New(filepath.Join(evalRoot, "store"))
	// Тулзы без глобальных/shell/конфиг-побочек (см. evalExcludedToolNames).
	evalTools := evalFilteredTools(rt.Tools)
	// Копия env без ARES_SRC_DIR: в eval не ищем исходники АРЭС (роли уже переданы явно).
	envCopy := evalAgentEnv(snap.Env)

	report := &evalReport{
		Version:     1,
		CreatedAt:   time.Now().UTC().Format(time.RFC3339),
		Agent:       opts.agent,
		Kind:        kind,
		Repeats:     opts.repeats,
		MaxCostUSD:  opts.maxCostUSD,
		PlannedRuns: len(scenarios) * len(modelCfgs) * opts.repeats,
		Runs:        make([]evalRunResult, 0, len(scenarios)*len(modelCfgs)*opts.repeats),
		Summaries:   make([]evalModelSummary, 0, len(modelCfgs)),
	}
	runTimeout := time.Duration(opts.timeoutSec) * time.Second
	if deps.scenarioTimeoutOverride > 0 {
		runTimeout = deps.scenarioTimeoutOverride
	}
	runProc := deps.runProcess
	if runProc == nil {
		runProc = selfupdate.RunProcessEnv
	}

	runIndex := 0
modelLoop:
	for mi, modelRC := range modelCfgs {
		label := modelLabels[mi]
		providerName := strings.TrimSpace(modelRC.ProviderID)
		if providerName == "" {
			providerName = strings.TrimSpace(modelRC.Provider)
		}
		for rep := 1; rep <= opts.repeats; rep++ {
			for _, sc := range scenarios {
				if opts.maxCostUSD > 0 && report.TotalCostUSD >= opts.maxCostUSD {
					report.StoppedByBudget = true
					break modelLoop
				}
				if ctx.Err() != nil {
					break modelLoop
				}
				runIndex++
				scenarioDir := filepath.Join(evalRoot, fmt.Sprintf("run-%03d", runIndex))
				createErr := os.MkdirAll(scenarioDir, 0o700)
				if createErr == nil {
					for name, content := range sc.Files {
						if filepath.Base(name) != name {
							createErr = fmt.Errorf("bad fixture name %q", name)
							break
						}
						if werr := fsutil.WriteFileAtomic(filepath.Join(scenarioDir, name), []byte(content), 0o644); werr != nil {
							createErr = werr
							break
						}
					}
				}

				res := evalRunResult{
					Scenario:  sc.ID,
					Kind:      sc.Kind,
					ModelSpec: label,
					Provider:  providerName,
					Model:     modelRC.Model,
					Repeat:    rep,
				}
				if createErr != nil {
					res.Error = evalSanitize(createErr.Error(), 600)
					report.Runs = append(report.Runs, res)
					continue
				}

				sess, serr := isolatedStore.CreateSession(security.Redact("eval "+sc.ID+" "+label), opts.agent, "")
				if serr != nil {
					res.Error = evalSanitize(serr.Error(), 600)
					report.Runs = append(report.Runs, res)
					continue
				}
				scopedRoles := cloneRolesWithModel(snap.Roles, opts.agent, modelRC)
				cfgCopy := snap.Config
				runToolCtx := evalRunToolContext(scenarioDir, evalRoot, opts.agent)
				sys, nerr := agent.NewAgentSystem(agent.AgentSystemOptions{
					Config:        &cfgCopy,
					Storage:       isolatedStore,
					Tools:         evalTools,
					Roles:         scopedRoles,
					Env:           envCopy,
					Ctx:           runToolCtx,
					LLMFactory:    deps.llmFactory,
					Providers:     presets,
					ResolveAPIKey: rt.ResolveRoleAPIKey,
				})
				if nerr != nil {
					res.Error = evalSanitize(nerr.Error(), 600)
					report.Runs = append(report.Runs, res)
					continue
				}
				turnCtx, cancelTurn := context.WithTimeout(ctx, runTimeout)
				start := time.Now()
				outcome, runErr := sys.Run(turnCtx, agent.RoleName(opts.agent), sc.Prompt, agent.RunOptions{
					SessionID:     sess.ID,
					WorkspaceDirs: []string{scenarioDir},
					RootDir:       scenarioDir,
					OnEvent:       nil,
				})
				res.DurationMs = time.Since(start).Milliseconds()
				turnCtxErr := turnCtx.Err()
				cancelTurn()

				finalText := ""
				if outcome != nil {
					res.Steps = outcome.Steps
					res.StopReason = string(outcome.StopReason)
					finalText = outcome.Text
				}
				if stats, sterr := isolatedStore.UsageStats(sess.ID); sterr == nil && stats != nil {
					res.CostUSD = stats.Totals.CostUSD
					res.LLMCalls = stats.Totals.Calls
					res.ToolCalls = stats.ToolCalls
				}
				switch {
				case errors.Is(turnCtxErr, context.DeadlineExceeded):
					res.Error = evalSanitize(t("cli.eval.timeoutMsg", runTimeout.String()), 600)
				case runErr != nil:
					res.Error = evalSanitize(runErr.Error(), 600)
				case turnCtxErr != nil:
					res.Error = evalSanitize(turnCtxErr.Error(), 600)
				}

				runOK := runErr == nil && turnCtxErr == nil && ctx.Err() == nil
				switch sc.Kind {
				case "code":
					if runOK {
						verifyPath := filepath.Join(scenarioDir, "zz_verify_test.go")
						if werr := fsutil.WriteFileAtomic(verifyPath, []byte(sc.VerifyTest), 0o644); werr != nil {
							res.Pass = false
							res.VerifierOutput = evalSanitize(werr.Error(), 1500)
							break
						}
						vres, verr := runProc(context.Background(), goBin, []string{"test", "-count=1", "./..."}, scenarioDir, 120*time.Second,
							[]string{"GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local", "CGO_ENABLED=0"})
						res.Pass = verr == nil && !vres.TimedOut && vres.ExitCode == 0
						if !res.Pass {
							detail := strings.TrimSpace(vres.Stdout + "\n" + vres.Stderr)
							if detail == "" && verr != nil {
								detail = verr.Error()
							}
							res.VerifierOutput = evalSanitize(detail, 1500)
							if res.VerifierOutput == "" {
								res.VerifierOutput = evalSanitize(t("cli.eval.timeoutMsg", "120s"), 1500)
							}
						}
					}
				case "review":
					if runOK {
						unchanged, changedName := reviewFilesUnchanged(scenarioDir, sc.Files)
						lower := strings.ToLower(finalText)
						missingGroup := 0
						var missingTerms string
						for gi, group := range sc.ExpectGroups {
							found := false
							for _, term := range group {
								if strings.Contains(lower, strings.ToLower(term)) {
									found = true
									break
								}
							}
							if !found {
								missingGroup = gi + 1
								missingTerms = strings.Join(group, ", ")
								break
							}
						}
						switch {
						case !unchanged:
							res.VerifierOutput = evalSanitize(t("cli.eval.fixtureModified", changedName), 1500)
						case missingGroup > 0:
							res.VerifierOutput = evalSanitize(t("cli.eval.markersMissing", missingGroup, missingTerms), 1500)
						}
						res.Pass = unchanged && missingGroup == 0 && strings.TrimSpace(finalText) != ""
					}
				default:
					res.Error = evalSanitize("unknown eval scenario kind: "+sc.Kind, 600)
				}
				report.TotalCostUSD += res.CostUSD
				report.Runs = append(report.Runs, res)
			}
		}
	}

	// Сводка по моделям в порядке modelLabels.
	type acc struct {
		total, passed int
		dur           int64
		cost          float64
		steps         int
	}
	accs := map[string]*acc{}
	for _, r := range report.Runs {
		a := accs[r.ModelSpec]
		if a == nil {
			a = &acc{}
			accs[r.ModelSpec] = a
		}
		a.total++
		if r.Pass {
			a.passed++
		}
		a.dur += r.DurationMs
		a.cost += r.CostUSD
		a.steps += r.Steps
	}
	for _, label := range modelLabels {
		a := accs[label]
		if a == nil || a.total == 0 {
			continue
		}
		report.Summaries = append(report.Summaries, evalModelSummary{
			ModelSpec:     label,
			Total:         a.total,
			Passed:        a.passed,
			PassRate:      100 * float64(a.passed) / float64(a.total),
			AvgDurationMs: a.dur / int64(a.total),
			TotalCostUSD:  a.cost,
			AvgSteps:      float64(a.steps) / float64(a.total),
		})
	}
	return report, nil
}

// runEval — CLI-вход `ares eval`: разбор флагов → executeEval → --out → stdout (--json или текст).
func runEval(args []string, rootDir, settingsDir string) int {
	opts, help, err := parseEvalArgs(args)
	if err != nil {
		printErr(err)
		return 1
	}
	if help {
		fmt.Println(t("cli.eval.usage"))
		return 0
	}
	deps := evalDeps{}
	if evalDepsForTests != nil {
		deps = *evalDepsForTests
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	report, err := executeEval(ctx, opts, rootDir, settingsDir, deps)
	if err != nil {
		printErr(err)
		return 1
	}
	var data []byte
	if opts.outPath != "" || opts.asJSON {
		data, err = json.MarshalIndent(report, "", "  ")
		if err != nil {
			printErr(err)
			return 1
		}
	}
	if opts.outPath != "" {
		cleanOut := filepath.Clean(opts.outPath)
		if mkErr := os.MkdirAll(filepath.Dir(cleanOut), 0o755); mkErr != nil {
			printErr(errors.New(t("cli.eval.error.outWrite", security.Redact(opts.outPath), security.Redact(mkErr.Error()))))
			return 1
		}
		if werr := fsutil.WriteFileAtomic(cleanOut, append(append([]byte{}, data...), '\n'), 0o644); werr != nil {
			printErr(errors.New(t("cli.eval.error.outWrite", security.Redact(opts.outPath), security.Redact(werr.Error()))))
			return 1
		}
	}
	if opts.asJSON {
		fmt.Println(string(data))
	} else {
		printEvalTextReport(report)
	}
	return 0
}

// printEvalTextReport печатает человекочитаемый отчёт; все строки локализованы.
func printEvalTextReport(report *evalReport) {
	if report == nil {
		return
	}
	fmt.Println(t("cli.eval.reportTitle", security.Redact(report.Agent), report.Kind))
	for _, r := range report.Runs {
		status := t("cli.eval.fail")
		if r.Pass {
			status = t("cli.eval.pass")
		}
		dur := (time.Duration(r.DurationMs) * time.Millisecond).String()
		fmt.Println(t("cli.eval.runLine", r.ModelSpec, r.Repeat, r.Scenario, status, r.Steps, r.LLMCalls, r.ToolCalls, dur, fsutil.FormatCostUSD(r.CostUSD)))
		if r.Error != "" {
			fmt.Println(t("cli.eval.errorDetail", evalSanitize(r.Error, 300)))
		}
		if r.VerifierOutput != "" {
			oneLine := strings.ReplaceAll(strings.ReplaceAll(r.VerifierOutput, "\r", " "), "\n", " ")
			fmt.Println(t("cli.eval.verifierDetail", fsutil.Truncate(oneLine, 300)))
		}
	}
	for _, s := range report.Summaries {
		avg := (time.Duration(s.AvgDurationMs) * time.Millisecond).String()
		fmt.Println(t("cli.eval.summaryLine", s.ModelSpec, s.Passed, s.Total, s.PassRate, avg, s.AvgSteps, fsutil.FormatCostUSD(s.TotalCostUSD)))
	}
	if report.StoppedByBudget {
		fmt.Println(t("cli.eval.stoppedByBudget", len(report.Runs), report.PlannedRuns))
	}
	fmt.Println(t("cli.eval.totalCost", fsutil.FormatCostUSD(report.TotalCostUSD)))
}
