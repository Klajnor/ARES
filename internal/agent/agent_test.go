package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"ares/integrations"
	"ares/internal/config"
	"ares/internal/llm"
	"ares/internal/roles"
	"ares/internal/storage"
	"ares/internal/tools"
	"ares/internal/tools/builtin"
)

// ---------- fake LLM ----------

type fakeCall struct {
	Name string
	Args map[string]any
}

type fakeStep struct {
	Text  string
	Calls []fakeCall
	Err   error
}

type recordedCall struct {
	Role     RoleName
	Model    string
	System   string
	Messages []llm.Message
	Tools    []string
}

type fakeLLM struct {
	role    RoleName
	model   string
	scripts []fakeStep
	index   *int
	log     *[]recordedCall
}

func (f *fakeLLM) Chat(_ context.Context, messages []llm.Message, opts llm.ChatOptions) (*llm.ChatResponse, error) {
	system := ""
	if len(messages) > 0 {
		system = messages[0].Content
	}
	toolNames := make([]string, 0, len(opts.Tools))
	for _, def := range opts.Tools {
		toolNames = append(toolNames, def.Function.Name)
	}
	*f.log = append(*f.log, recordedCall{
		Role:     f.role,
		Model:    f.model,
		System:   system,
		Messages: append([]llm.Message(nil), messages...),
		Tools:    toolNames,
	})
	if len(f.scripts) == 0 {
		return nil, fmt.Errorf("нет сценария для роли %s", f.role)
	}
	idx := *f.index
	if idx >= len(f.scripts) {
		idx = len(f.scripts) - 1
	}
	*f.index = *f.index + 1
	step := f.scripts[idx]
	if step.Err != nil {
		return nil, step.Err
	}
	msg := llm.Message{Role: "assistant", Content: step.Text}
	for i, call := range step.Calls {
		argsBytes, err := json.Marshal(call.Args)
		if err != nil {
			return nil, err
		}
		msg.ToolCalls = append(msg.ToolCalls, llm.ToolCall{
			ID:       fmt.Sprintf("%s_%d_%d", f.role, *f.index, i),
			Type:     "function",
			Function: llm.FunctionCall{Name: call.Name, Arguments: string(argsBytes)},
		})
	}
	return &llm.ChatResponse{Message: msg, FinishReason: "stop"}, nil
}

func scriptedFactory(scripts map[RoleName][]fakeStep, log *[]recordedCall) func(role RoleName, model string) LlmLike {
	return func(role RoleName, model string) LlmLike {
		index := 0
		return &fakeLLM{role: role, model: model, scripts: scripts[role], index: &index, log: log}
	}
}

func delegateCall(agent, prompt, description string) fakeStep {
	return fakeStep{Calls: []fakeCall{{Name: "delegate", Args: map[string]any{"agent": agent, "description": description, "prompt": prompt}}}}
}

func allTools() []tools.Tool {
	list := []tools.Tool{}
	list = append(list, builtin.KnowledgeTools()...)
	list = append(list, builtin.SelfTools()...)
	list = append(list, builtin.EditTool())
	list = append(list, builtin.SearchTools()...)
	list = append(list, builtin.ShellTool())
	list = append(list, builtin.ShellProcessTool())
	list = append(list, builtin.WorkspaceTools()...)
	list = append(list, builtin.UsageStatsTool())
	list = append(list, builtin.WebFetchTool())
	list = append(list, builtin.ProjectsTools()...)
	list = append(list, builtin.GoSDKTool())
	list = append(list, builtin.EvolutionSetupTool())
	list = append(list, builtin.SkillsTools()...)
	list = append(list, builtin.AskUserTool())
	list = append(list, integrations.ListTool())
	list = append(list, tools.Tool{Name: "self_config", Description: "runtime tool", Parameters: []byte(`{"type":"object"}`), ExecutionMode: "sequential", Execute: func(context.Context, map[string]any, tools.ToolContext) (string, error) { return "", nil }})
	return list
}

// ---------- harness ----------

type harness struct {
	dir    string
	store  *storage.Store
	cfg    config.Config
	ctx    tools.ToolContext
	system *AgentSystem
	log    *[]recordedCall
	events *[]AgentEvent
}

func newHarness(t *testing.T, scripts map[RoleName][]fakeStep, maxSteps int, env map[string]string) *harness {
	t.Helper()
	dir := t.TempDir()
	log := &[]recordedCall{}
	events := &[]AgentEvent{}
	envMap := map[string]string{
		"AI_API_KEY":     "sk-test",
		"ARES_DATA_DIR":  "./data",
		"ARES_MAX_STEPS": fmt.Sprintf("%d", maxSteps),
		"ARES_LANG":      "ru", // большинство тестов проверяют русские дефолтные промпты; en — отдельным тестом
	}
	for k, v := range env {
		envMap[k] = v
	}
	cfg := config.LoadConfig(envMap, dir)
	ctx := tools.ToolContext{RootDir: dir, DataDir: cfg.DataDir, KnowledgeDir: cfg.KnowledgeDir}
	store := storage.New(cfg.DataDir)
	system, err := NewAgentSystem(AgentSystemOptions{
		Config:     &cfg,
		Ctx:        ctx,
		Storage:    store,
		Tools:      allTools(),
		Env:        envMap,
		LLMFactory: scriptedFactory(scripts, log),
		OnEvent:    func(e AgentEvent) { *events = append(*events, e) },
	})
	if err != nil {
		t.Fatalf("NewAgentSystem: %v", err)
	}
	return &harness{dir: dir, store: store, cfg: cfg, ctx: ctx, system: system, log: log, events: events}
}

func defaultRolesConfig(t *testing.T, all []tools.Tool, env map[string]string) *roles.Config {
	t.Helper()
	dir := t.TempDir()
	envMap := map[string]string{"AI_API_KEY": "sk-test", "ARES_DATA_DIR": "./data", "ARES_MAX_STEPS": "25", "ARES_LANG": "ru"}
	for k, v := range env {
		envMap[k] = v
	}
	cfg := config.LoadConfig(envMap, dir)
	rc, err := roles.Load(&cfg, dir, envMap, roles.ToolNames(all))
	if err != nil {
		t.Fatalf("roles.Load: %v", err)
	}
	return rc
}

func names(list []tools.Tool) []string {
	out := make([]string, 0, len(list))
	for _, tool := range list {
		out = append(out, tool.Name)
	}
	sort.Strings(out)
	return out
}

func contains(list []string, item string) bool {
	for _, v := range list {
		if v == item {
			return true
		}
	}
	return false
}

// ---------- tests ----------

func TestRoleToolMatrix(t *testing.T) {
	t.Parallel()
	all := allTools()
	all = append(all,
		tools.Tool{Name: "redmine_issues", Description: "integration", Parameters: []byte(`{"type":"object"}`), Execute: func(context.Context, map[string]any, tools.ToolContext) (string, error) { return "ok", nil }},
		tools.Tool{Name: "delegate", Description: "should never leak", Parameters: []byte(`{"type":"object"}`), Execute: func(context.Context, map[string]any, tools.ToolContext) (string, error) { return "no", nil }},
	)

	rc := defaultRolesConfig(t, all, nil)
	orch := names(rc.ToolsForRole(string(RoleOrchestrator), all))
	for _, want := range []string{"self_read", "self_list", "self_log", "self_diff", "self_checks", "self_branch", "self_push", "self_merge", "self_trial", "workspace_list", "workspace_read", "grep", "glob", "edit", "usage_stats", "web_fetch", "projects_list", "project_get", "task_current", "task_set_projects", "task_set_status", "go_sdk", "evolution_setup", "shell_exec", "shell_process", "integrations_list", "skill_read", "ask_user", "knowledge_read", "knowledge_search", "knowledge_list", "knowledge_write", "redmine_issues"} {
		if !contains(orch, want) {
			t.Errorf("orchestrator: нет %s", want)
		}
	}
	for _, forbidden := range []string{"self_write", "self_commit", "self_reset", "workspace_write", "delegate"} {
		if contains(orch, forbidden) {
			t.Errorf("orchestrator: не должно быть %s", forbidden)
		}
	}

	for _, role := range []RoleName{RoleWorker, RoleWorkerVerySmart} {
		list := names(rc.ToolsForRole(string(role), all))
		for _, want := range []string{"self_read", "self_list", "self_write", "edit", "grep", "glob", "self_checks", "self_commit", "self_reset", "self_branch", "self_push", "self_merge", "self_trial", "workspace_list", "workspace_read", "workspace_write", "usage_stats", "web_fetch", "projects_list", "project_get", "task_current", "task_set_projects", "task_set_status", "go_sdk", "evolution_setup", "shell_exec", "shell_process", "knowledge_write", "knowledge_read", "knowledge_search", "knowledge_list", "integrations_list", "skill_read", "redmine_issues"} {
			if !contains(list, want) {
				t.Errorf("%s: нет %s", role, want)
			}
		}
		for _, forbidden := range []string{"delegate", "ask_user"} {
			if contains(list, forbidden) {
				t.Errorf("%s не должен иметь %s", role, forbidden)
			}
		}
	}
	if fmt.Sprint(names(rc.ToolsForRole(string(RoleWorker), all))) != fmt.Sprint(names(rc.ToolsForRole(string(RoleWorkerVerySmart), all))) {
		t.Error("наборы тулов worker и worker-very-smart должны совпадать")
	}

	rev := names(rc.ToolsForRole(string(RoleReviewer), all))
	for _, want := range []string{"self_read", "self_list", "self_log", "self_diff", "self_checks", "self_branch", "workspace_list", "workspace_read", "grep", "glob", "usage_stats", "web_fetch", "projects_list", "project_get", "task_current", "go_sdk", "evolution_setup", "shell_exec", "shell_process", "integrations_list", "skill_read", "knowledge_read", "knowledge_search", "knowledge_list", "redmine_issues"} {
		if !contains(rev, want) {
			t.Errorf("reviewer: нет %s", want)
		}
	}
	for _, forbidden := range []string{"self_write", "self_commit", "self_reset", "workspace_write", "edit", "task_set_projects", "task_set_status", "knowledge_write", "self_push", "self_merge", "self_trial", "delegate", "ask_user"} {
		if contains(rev, forbidden) {
			t.Errorf("reviewer не должен иметь %s", forbidden)
		}
	}

	if !rc.Role("orchestrator_smart").CanDelegate || !rc.Role("orchestrator").CanDelegate || rc.Role("build").CanDelegate || rc.Role("plan").CanDelegate || rc.Role("worker").CanDelegate || rc.Role("reviewer").CanDelegate || rc.Role("worker-very-smart").CanDelegate || rc.Role("explore").CanDelegate {
		t.Error("can_delegate по умолчанию должен быть только у orchestrator_smart и orchestrator")
	}
	if strings.Join(rc.Role("orchestrator_smart").DelegateTo, ",") != "worker,reviewer,worker-very-smart,explore" {
		t.Errorf("orchestrator_smart delegate_to = %v", rc.Role("orchestrator_smart").DelegateTo)
	}
	if strings.Join(rc.Role("orchestrator").DelegateTo, ",") != "worker,reviewer" {
		t.Errorf("orchestrator delegate_to = %v", rc.Role("orchestrator").DelegateTo)
	}
	if rc.Primary != "orchestrator_smart" || rc.MaxDelegationDepth != 1 {
		t.Errorf("дефолтные primary/max_delegation_depth = %q/%d", rc.Primary, rc.MaxDelegationDepth)
	}
}

func TestRolePrompts(t *testing.T) {
	t.Parallel()
	rc := defaultRolesConfig(t, allTools(), map[string]string{"ARES_LANG": "ru"})
	opts := roles.PromptOptions{RootDir: "/r", KnowledgeDir: "/k", Lang: "ru", Evolution: true, RepoInfo: "ARES собран из GitHub-репозитория test/repo; origin: x; upstream: —.", ExtraPrompts: []string{"Интеграция X: делай Y"}}
	orch := roles.BuildSystemPrompt(rc, "orchestrator_smart", opts)
	for _, want := range []string{"Ты — умный помощник-программист внутри ARES (АРЭС)", "Твоя роль — orchestrator_smart,", "не более 2 раундов", "worker-very-smart", "reviewer", "delegate", "точный файл и строку", "self_push", "self_merge", "self_branch", "ветку эволюции", "Интеграция X: делай Y", "ARES собран из GitHub-репозитория test/repo", "task_set_status", "время снимка", "Эффективность"} {
		if !strings.Contains(orch, want) {
			t.Errorf("orchestrator_smart prompt не содержит %q", want)
		}
	}
	if !strings.Contains(strings.ToLower(orch), "писать в .env*") || !strings.Contains(orch, ".git, data/, node_modules") {
		t.Error("orchestrator_smart prompt: нет запрета записи в .env/.git/data/node_modules")
	}
	if !strings.Contains(orch, "только по явной просьбе/согласию пользователя") {
		t.Error("orchestrator_smart prompt: нет правила про push/merge по согласию пользователя")
	}
	orchNoEvo := roles.BuildSystemPrompt(rc, "orchestrator_smart", roles.PromptOptions{RootDir: "/r", KnowledgeDir: "/k", Lang: "ru"})
	for _, bad := range []string{"self_branch", "self_push", "self_merge", "self_trial", "evolution_setup", "Пересборка", "Эволюция АРЭС"} {
		if strings.Contains(strings.ToLower(orchNoEvo), strings.ToLower(bad)) {
			t.Errorf("orchestrator_smart prompt без Evolution не должен содержать %q", bad)
		}
	}
	simple := roles.BuildSystemPrompt(rc, "orchestrator", opts)
	if strings.Contains(simple, "worker-very-smart") {
		t.Error("простой orchestrator prompt не должен упоминать worker-very-smart")
	}
	for _, want := range []string{"Твоя роль — orchestrator,", "не более 2 раундов", "остановись", "reviewer", "worker", "Контекст АРЭС:"} {
		if !strings.Contains(simple, want) {
			t.Errorf("простой orchestrator prompt не содержит %q", want)
		}
	}

	worker := roles.BuildSystemPrompt(rc, "worker", opts)
	for _, want := range []string{"Твоя роль — worker,", "self_checks", "self_commit", "self_reset", "integrations/", "self_branch", "ветку эволюции", "self_push", "self_merge", "task_set_status", "headless-браузере", "время снимка", "один раз в конце"} {
		if !strings.Contains(worker, want) {
			t.Errorf("worker prompt не содержит %q", want)
		}
	}
	if strings.Contains(worker, "Твоя роль — orchestrator") {
		t.Error("worker не должен получать промпт orchestrator")
	}

	verySmart := roles.BuildSystemPrompt(rc, "worker-very-smart", opts)
	for _, want := range []string{"Твоя роль — worker-very-smart,", "первопричину", "self_branch", "self_push", "self_merge", "task_set_status", "headless-браузере", "один раз в конце"} {
		if !strings.Contains(verySmart, want) {
			t.Errorf("worker-very-smart prompt не содержит %q", want)
		}
	}
	if strings.Contains(verySmart, "Твоя роль — orchestrator") {
		t.Error("worker-very-smart не должен получать промпт orchestrator")
	}

	reviewer := roles.BuildSystemPrompt(rc, "reviewer", opts)
	for _, want := range []string{"Твоя роль — reviewer,", "блокирующее замечание", "data", "self_branch", "headless-браузере", "время снимка", "синхронно через shell_exec", "420000–600000"} {
		if !strings.Contains(reviewer, want) {
			t.Errorf("reviewer prompt не содержит %q", want)
		}
	}
	if strings.Contains(reviewer, "Твоя роль — orchestrator") {
		t.Error("reviewer не должен получать промпт orchestrator")
	}
}

func TestRolePromptsEnglishDefault(t *testing.T) {
	t.Parallel()
	rc := defaultRolesConfig(t, allTools(), map[string]string{"ARES_LANG": "en"})
	opts := roles.PromptOptions{RootDir: "/r", KnowledgeDir: "/k", Evolution: true, RepoInfo: "ARES was built from GitHub repository test/repo.", ExtraPrompts: []string{"Integration X: do Y"}}

	orch := roles.BuildSystemPrompt(rc, "orchestrator_smart", opts)
	for _, want := range []string{"You are a coding assistant running inside ARES, a coding agent harness.", "Your role is orchestrator_smart,", "at most 2 rounds", "worker-very-smart", "reviewer", "delegate", "exact file and line", "self_push", "self_merge", "self_branch", "evolution branch", "Additional instructions (integrations):", "Integration X: do Y", "task_set_status", "snapshot time", "Be concise in your responses", "Show file paths clearly when working with files", "Efficiency"} {
		if !strings.Contains(orch, want) {
			t.Errorf("orchestrator_smart EN prompt не содержит %q", want)
		}
	}
	for _, bad := range []string{"Ты — умный помощник", "Дополнительные инструкции"} {
		if strings.Contains(orch, bad) {
			t.Errorf("orchestrator_smart EN prompt содержит русское %q", bad)
		}
	}
	simpleEN := roles.BuildSystemPrompt(rc, "orchestrator", opts)
	if strings.Contains(simpleEN, "worker-very-smart") {
		t.Error("простой orchestrator EN prompt не должен упоминать worker-very-smart")
	}
	for _, want := range []string{"Your role is orchestrator,", "at most 2 rounds", "stop and return", "reviewer", "worker"} {
		if !strings.Contains(simpleEN, want) {
			t.Errorf("простой orchestrator EN prompt не содержит %q", want)
		}
	}
	orchNoEvoEN := roles.BuildSystemPrompt(rc, "orchestrator_smart", roles.PromptOptions{RootDir: "/r", KnowledgeDir: "/k"})
	for _, bad := range []string{"self_branch", "evolution", "self_push", "self_merge", "self_trial", "evolution_setup", "Rebuild"} {
		if strings.Contains(strings.ToLower(orchNoEvoEN), strings.ToLower(bad)) {
			t.Errorf("orchestrator_smart EN prompt без Evolution не должен содержать %q", bad)
		}
	}

	worker := roles.BuildSystemPrompt(rc, "worker", opts)
	for _, want := range []string{"Your role is worker,", "self_checks", "self_commit", "self_reset", "integrations/", "workspace_write", "changelog.md", "readme.md", "task_set_status", "headless browser", "snapshot time", "once at the end"} {
		if !strings.Contains(worker, want) {
			t.Errorf("worker EN prompt не содержит %q", want)
		}
	}
	if strings.Contains(worker, "Ты — умный помощник") {
		t.Error("worker EN prompt содержит русскую маркер-строку")
	}

	reviewer := roles.BuildSystemPrompt(rc, "reviewer", opts)
	for _, want := range []string{"Your role is reviewer,", "blocking finding", "Accepted", "changelog.md", "headless browser", "snapshot time", "synchronously via shell_exec", "420000–600000"} {
		if !strings.Contains(reviewer, want) {
			t.Errorf("reviewer EN prompt не содержит %q", want)
		}
	}
	verySmart := roles.BuildSystemPrompt(rc, "worker-very-smart", opts)
	for _, want := range []string{"Your role is worker-very-smart,", "root cause", "self_merge", "task_set_status", "headless browser"} {
		if !strings.Contains(verySmart, want) {
			t.Errorf("worker-very-smart EN prompt не содержит %q", want)
		}
	}

	// русская локаль даёт русские дефолтные промпты без английских маркеров
	ruOrch := roles.BuildSystemPrompt(rc, "orchestrator_smart", roles.PromptOptions{RootDir: "/r", KnowledgeDir: "/k", Lang: "ru"})
	if !strings.Contains(ruOrch, "Ты — умный помощник-программист внутри ARES") || strings.Contains(ruOrch, "You are a coding assistant running inside ARES") {
		t.Error("orchestrator_smart RU prompt должен быть на русском")
	}
}

func TestDelegateWorkerCleanContextAndEvents(t *testing.T) {
	t.Parallel()
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {
			delegateCall("worker", "Сделай X в файле a.txt", "Задача X"),
			{Text: "Итог: worker всё сделал."},
		},
		RoleWorker: {{Text: "worker: готово, файл a.txt изменён"}},
	}, 10, nil)

	parent, err := h.store.CreateSession("Родитель", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	_ = h.store.AddMessage(parent.ID, llm.Message{Role: "user", Content: "старое сообщение родителя"})
	_ = h.store.AddMessage(parent.ID, llm.Message{Role: "assistant", Content: "старый ответ родителя"})

	outcome, err := h.system.Run(context.Background(), RoleOrchestrator, "Новая задача", RunOptions{SessionID: parent.ID})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if outcome.StopReason != StopFinal || outcome.Steps != 2 || outcome.SessionID != parent.ID || outcome.Text != "Итог: worker всё сделал." {
		t.Fatalf("outcome = %+v", outcome)
	}

	gotEvents := []string{}
	for _, e := range *h.events {
		gotEvents = append(gotEvents, e.Type+":"+string(e.Role))
	}
	wantEvents := []string{
		"tool_start:orchestrator",
		"subagent_start:orchestrator",
		"assistant_text:worker",
		"done:worker",
		"subagent_end:orchestrator",
		"tool_result:orchestrator",
		"assistant_text:orchestrator",
		"done:orchestrator",
	}
	if strings.Join(gotEvents, ",") != strings.Join(wantEvents, ",") {
		t.Fatalf("события = %v, want %v", gotEvents, wantEvents)
	}
	var startEvent, endEvent, toolResult *AgentEvent
	for i := range *h.events {
		e := &(*h.events)[i]
		switch e.Type {
		case EventSubagentStart:
			startEvent = e
		case EventSubagentEnd:
			endEvent = e
		case EventToolResult:
			if toolResult == nil {
				toolResult = e
			}
		}
	}
	if startEvent.Agent != RoleWorker || startEvent.Description != "Задача X" || startEvent.ParentSessionID != parent.ID || startEvent.SessionID == "" {
		t.Errorf("subagent_start = %+v", *startEvent)
	}
	if !endEvent.OK || endEvent.StopReason != StopFinal || endEvent.SessionID != startEvent.SessionID {
		t.Errorf("subagent_end = %+v", *endEvent)
	}
	if toolResult.Result != "worker: готово, файл a.txt изменён" {
		t.Errorf("tool_result = %+v", *toolResult)
	}

	var orchCalls, workerCalls []recordedCall
	for _, call := range *h.log {
		if call.Role == RoleOrchestrator {
			orchCalls = append(orchCalls, call)
		} else {
			workerCalls = append(workerCalls, call)
		}
	}
	if len(orchCalls) != 2 || len(workerCalls) != 1 {
		t.Fatalf("LLM-вызовы: orch=%d worker=%d", len(orchCalls), len(workerCalls))
	}
	if !contains(orchCalls[0].Tools, "delegate") || contains(orchCalls[0].Tools, "self_write") {
		t.Errorf("тулы orchestrator = %v", orchCalls[0].Tools)
	}
	lastParent := orchCalls[1].Messages
	lastMsg := lastParent[len(lastParent)-1]
	if lastMsg.Role != "tool" || lastMsg.ToolCallID != "orchestrator_1_0" || lastMsg.Content != "worker: готово, файл a.txt изменён" {
		t.Errorf("последнее сообщение родителя = %+v", lastMsg)
	}
	if prev := lastParent[len(lastParent)-2]; prev.Role != "assistant" || len(prev.ToolCalls) != 1 || prev.ToolCalls[0].Function.Name != "delegate" {
		t.Errorf("предпоследнее сообщение = %+v", prev)
	}

	wc := workerCalls[0]
	if len(wc.Messages) != 2 || wc.Messages[0].Role != "system" || wc.Messages[1].Role != "user" || wc.Messages[1].Content != "Сделай X в файле a.txt" {
		t.Fatalf("контекст worker = %+v", wc.Messages)
	}
	if !strings.Contains(wc.System, "Твоя роль — worker,") {
		t.Errorf("промпт worker = %q", wc.System[:80])
	}
	joined, _ := json.Marshal(wc.Messages)
	if strings.Contains(string(joined), "старое сообщение родителя") || strings.Contains(string(joined), "старый ответ родителя") || strings.Contains(string(joined), "Новая задача") {
		t.Errorf("история родителя утекла субагенту: %s", joined)
	}
	if !contains(wc.Tools, "self_write") || contains(wc.Tools, "delegate") {
		t.Errorf("тулы worker = %v", wc.Tools)
	}

	children, err := h.store.ListChildSessions(parent.ID)
	if err != nil || len(children) != 1 {
		t.Fatalf("children = %+v, %v", children, err)
	}
	if children[0].ID != startEvent.SessionID || children[0].Role != "worker" || children[0].ParentSessionID != parent.ID || children[0].Title != "Задача X" {
		t.Errorf("child session = %+v", children[0])
	}
	childMsgs, _ := h.store.GetMessages(children[0].ID)
	if len(childMsgs) != 2 || childMsgs[0].Role != "user" || childMsgs[0].Content != "Сделай X в файле a.txt" || childMsgs[1].Role != "assistant" || childMsgs[1].Content != "worker: готово, файл a.txt изменён" {
		t.Errorf("сообщения субагента = %+v", childMsgs)
	}
}

func TestDelegateInvalidRoleRejected(t *testing.T) {
	t.Parallel()
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {
			delegateCall("orchestrator", "нельзя", "d"),
			delegateCall("unknown-role", "нельзя", "d"),
			{Text: "Продолжаю после ошибок"},
		},
		RoleWorker: {{Text: "не должен вызываться"}},
	}, 10, nil)

	outcome, err := h.system.Run(context.Background(), RoleOrchestrator, "Проверка guard", RunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if outcome.StopReason != StopFinal || outcome.Text != "Продолжаю после ошибок" {
		t.Fatalf("outcome = %+v", outcome)
	}
	var results []string
	for _, e := range *h.events {
		if e.Type == EventToolResult {
			results = append(results, e.Result)
		}
	}
	if len(results) != 2 {
		t.Fatalf("tool results = %v", results)
	}
	if !strings.HasPrefix(results[0], `Error: delegate: роль "orchestrator" недоступна для делегирования из "orchestrator"`) {
		t.Errorf("result[0] = %q", results[0])
	}
	if !strings.HasPrefix(results[1], `Error: delegate: недопустимая роль "unknown-role"`) {
		t.Errorf("result[1] = %q", results[1])
	}
	for _, e := range *h.events {
		if e.Type == EventSubagentStart {
			t.Error("subagent_start не должен испускаться")
		}
	}
	for _, c := range *h.log {
		if c.Role == RoleWorker {
			t.Error("worker не должен вызываться")
		}
	}
	sessions, _ := h.store.ListSessions()
	if len(sessions) != 1 {
		t.Errorf("сессий = %d, want 1", len(sessions))
	}
}

func TestSessionReuseOnlySameRole(t *testing.T) {
	t.Parallel()
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {{Text: "продолжение orchestrator"}},
		RoleWorker:       {{Text: "продолжение worker"}},
		RoleReviewer:     {{Text: "reviewer"}},
	}, 10, nil)
	workerSession, _ := h.store.CreateSession("Воркерская", "worker", "")

	if _, err := h.system.Run(context.Background(), RoleOrchestrator, "продолжить", RunOptions{SessionID: workerSession.ID}); err == nil || !strings.Contains(err.Error(), `принадлежит роли "worker"`) || !strings.Contains(err.Error(), `"orchestrator"`) {
		t.Fatalf("несовпадение роли: %v", err)
	}
	if len(*h.log) != 0 {
		t.Fatal("LLM не должен вызываться при несовпадении роли")
	}
	if _, err := h.system.Run(context.Background(), RoleReviewer, "продолжить", RunOptions{SessionID: workerSession.ID}); err == nil || !strings.Contains(err.Error(), `принадлежит роли "worker"`) {
		t.Fatalf("reviewer на worker-сессии: %v", err)
	}
	if _, err := h.system.Run(context.Background(), RoleOrchestrator, "продолжить", RunOptions{SessionID: "missing-id"}); err == nil || !strings.Contains(err.Error(), "не найдена") {
		t.Fatalf("несуществующая сессия: %v", err)
	}

	orchSession, _ := h.store.CreateSession("Оркестраторская", "orchestrator", "")
	outcome, err := h.system.Run(context.Background(), RoleOrchestrator, "продолжить", RunOptions{SessionID: orchSession.ID})
	if err != nil || outcome.SessionID != orchSession.ID || outcome.Text != "продолжение orchestrator" {
		t.Fatalf("orchestrator session = %+v, %v", outcome, err)
	}
	workerOutcome, err := h.system.Run(context.Background(), RoleWorker, "продолжить", RunOptions{SessionID: workerSession.ID})
	if err != nil || workerOutcome.Text != "продолжение worker" {
		t.Fatalf("worker session = %+v, %v", workerOutcome, err)
	}
	// история сессии подхватывается
	var workerCalls []recordedCall
	for _, c := range *h.log {
		if c.Role == RoleWorker {
			workerCalls = append(workerCalls, c)
		}
	}
	if len(workerCalls) != 1 || len(workerCalls[0].Messages) < 2 {
		t.Errorf("worker messages = %+v", workerCalls)
	}
}

func TestSecretsRedactedEverywhere(t *testing.T) {
	t.Setenv("ARES_WORKER_API_KEY", "sk-title-secret-555")
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {
			delegateCall("worker", "Ключ sk-title-secret-555 используй аккуратно", "Задача с ключом sk-title-secret-555"),
			{Text: "принял"},
		},
		RoleWorker: {{Text: "готово"}},
	}, 10, nil)

	outcome, err := h.system.Run(context.Background(), RoleOrchestrator, "Проверь ключ sk-title-secret-555 в задаче", RunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	session, _ := h.store.GetSession(outcome.SessionID)
	if session == nil || strings.Contains(session.Title, "sk-title-secret-555") || !strings.Contains(session.Title, "***") {
		t.Fatalf("заголовок сессии = %+v", session)
	}
	sessions, _ := h.store.ListSessions()
	for _, s := range sessions {
		if strings.Contains(s.Title, "sk-title-secret-555") {
			t.Errorf("секрет в заголовке сессии %s", s.Role)
		}
		msgs, _ := h.store.GetMessages(s.ID)
		raw, _ := json.Marshal(msgs)
		if strings.Contains(string(raw), "sk-title-secret-555") {
			t.Errorf("секрет в сообщениях сессии %s: %s", s.Role, raw)
		}
	}
	for _, c := range *h.log {
		raw, _ := json.Marshal(c.Messages)
		if strings.Contains(string(raw), "sk-title-secret-555") || strings.Contains(c.System, "sk-title-secret-555") {
			t.Errorf("секрет ушёл в LLM (%s)", c.Role)
		}
	}
	eventsRaw, _ := json.Marshal(*h.events)
	if strings.Contains(string(eventsRaw), "sk-title-secret-555") {
		t.Errorf("секрет в событиях: %s", eventsRaw)
	}
}

func TestSubagentErrorDoesNotCrashParent(t *testing.T) {
	t.Parallel()
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {
			delegateCall("worker", "Сделай что-нибудь", "d"),
			{Text: "Субагент упал, сообщаю пользователю."},
		},
		RoleWorker: {{Err: fmt.Errorf("worker boom")}},
	}, 10, nil)

	outcome, err := h.system.Run(context.Background(), RoleOrchestrator, "Задача с падением worker", RunOptions{})
	if err != nil {
		t.Fatalf("родитель не должен падать: %v", err)
	}
	if outcome.StopReason != StopFinal || outcome.Text != "Субагент упал, сообщаю пользователю." {
		t.Fatalf("outcome = %+v", outcome)
	}
	events := *h.events
	if len(events) == 0 || events[len(events)-1].Type != EventDone {
		t.Errorf("последнее событие = %+v", events)
	}
	var errEvent, endEvent, toolResult *AgentEvent
	for i := range events {
		e := &events[i]
		switch e.Type {
		case EventError:
			errEvent = e
		case EventSubagentEnd:
			endEvent = e
		case EventToolResult:
			if toolResult == nil {
				toolResult = e
			}
		}
	}
	if errEvent == nil || errEvent.Role != RoleWorker || !strings.Contains(errEvent.Message, "worker boom") {
		t.Errorf("error event = %+v", errEvent)
	}
	if endEvent == nil || endEvent.OK || endEvent.Agent != RoleWorker || !strings.Contains(endEvent.Error, "worker boom") {
		t.Errorf("subagent_end = %+v", endEvent)
	}
	if toolResult == nil || !strings.HasPrefix(toolResult.Result, "Error: субагент worker завершился с ошибкой: worker boom") {
		t.Errorf("tool_result = %+v", toolResult)
	}
	var orchCalls []recordedCall
	for _, c := range *h.log {
		if c.Role == RoleOrchestrator {
			orchCalls = append(orchCalls, c)
		}
	}
	lastMsg := orchCalls[1].Messages[len(orchCalls[1].Messages)-1]
	if lastMsg.Role != "tool" || !strings.HasPrefix(lastMsg.Content, "Error: субагент worker") {
		t.Errorf("сообщение родителю = %+v", lastMsg)
	}
	children, _ := h.store.ListChildSessions(outcome.SessionID)
	if len(children) != 1 || children[0].Role != "worker" {
		t.Errorf("children = %+v", children)
	}
}

func TestSubagentOwnStepLimit(t *testing.T) {
	t.Parallel()
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {
			delegateCall("worker", "Крутись бесконечно", "d"),
			{Text: "Принял отчёт с лимитом"},
		},
		RoleWorker: {{Calls: []fakeCall{{Name: "self_list", Args: map[string]any{}}}}},
	}, 2, nil)

	outcome, err := h.system.Run(context.Background(), RoleOrchestrator, "Проверка лимита субагента", RunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if outcome.StopReason != StopFinal || outcome.Steps != 2 || outcome.Text != "Принял отчёт с лимитом" {
		t.Fatalf("outcome = %+v", outcome)
	}
	workerCalls := 0
	for _, c := range *h.log {
		if c.Role == RoleWorker {
			workerCalls++
		}
	}
	if workerCalls != 2 {
		t.Errorf("вызовов worker = %d, want 2", workerCalls)
	}
	var endEvent, toolResult *AgentEvent
	for i := range *h.events {
		e := &(*h.events)[i]
		if e.Type == EventSubagentEnd {
			endEvent = e
		}
		if e.Type == EventToolResult && e.Name == "delegate" {
			toolResult = e
		}
	}
	if endEvent == nil || !endEvent.OK || endEvent.StopReason != StopMaxSteps {
		t.Errorf("subagent_end = %+v", endEvent)
	}
	if toolResult == nil || !strings.HasPrefix(toolResult.Result, "[субагент worker: достигнут лимит шагов (2)]") {
		t.Errorf("tool_result = %+v", toolResult)
	}
	children, _ := h.store.ListChildSessions(outcome.SessionID)
	if len(children) != 1 {
		t.Fatalf("children = %+v", children)
	}
	msgs, _ := h.store.GetMessages(children[0].ID)
	roles := []string{}
	for _, m := range msgs {
		roles = append(roles, m.Role)
	}
	if strings.Join(roles, ",") != "user,assistant,tool,assistant,tool" {
		t.Errorf("роли сообщений субагента = %v", roles)
	}
}

func TestScenarioWorkerReviewerVerySmart(t *testing.T) {
	t.Parallel()
	prompts := map[string]string{
		"w1": "Раунд 1 worker: реализуй задачу",
		"r1": "Ревью 1: проверь изменения worker",
		"w2": "Раунд 2 worker: исправь замечания reviewer",
		"r2": "Ревью 2: перепроверь изменения",
		"vs": "Эскалация worker-very-smart: все замечания reviewer",
	}
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestratorSmart: {
			delegateCall("worker", prompts["w1"], "w1"),
			delegateCall("reviewer", prompts["r1"], "r1"),
			delegateCall("worker", prompts["w2"], "w2"),
			delegateCall("reviewer", prompts["r2"], "r2"),
			delegateCall("worker-very-smart", prompts["vs"], "vs"),
			{Text: "Задача выполнена: very-smart исправил, изменения приняты."},
		},
		RoleWorker:          {{Text: "worker: раунд 1 — правки внесены"}, {Text: "worker: раунд 2 — замечания исправлены"}},
		RoleReviewer:        {{Text: "reviewer: отказ, замечание 1"}, {Text: "reviewer: отказ, замечание 2"}},
		RoleWorkerVerySmart: {{Text: "very-smart: первопричина исправлена"}},
	}, 10, map[string]string{
		"ARES_MODEL":            "orch-model",
		"ARES_WORKER_MODEL":     "worker-model",
		"ARES_REVIEWER_MODEL":   "reviewer-model",
		"ARES_VERY_SMART_MODEL": "smart-model",
	})

	outcome, err := h.system.Run(context.Background(), RoleOrchestratorSmart, "Большая задача", RunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if outcome.StopReason != StopFinal || outcome.Steps != 6 || outcome.Text != "Задача выполнена: very-smart исправил, изменения приняты." {
		t.Fatalf("outcome = %+v", outcome)
	}
	var starts, ends []string
	for _, e := range *h.events {
		if e.Type == EventSubagentStart {
			starts = append(starts, string(e.Agent))
			if e.Role != RoleOrchestratorSmart || e.ParentSessionID != outcome.SessionID {
				t.Errorf("subagent_start = %+v", e)
			}
		}
		if e.Type == EventSubagentEnd {
			ends = append(ends, string(e.Agent))
			if !e.OK {
				t.Errorf("subagent_end не ok: %+v", e)
			}
		}
	}
	if strings.Join(starts, ",") != "worker,reviewer,worker,reviewer,worker-very-smart" {
		t.Errorf("starts = %v", starts)
	}
	if strings.Join(ends, ",") != "worker,reviewer,worker,reviewer,worker-very-smart" {
		t.Errorf("ends = %v", ends)
	}
	var assistantRoles, doneRoles []string
	for _, e := range *h.events {
		if e.Type == EventAssistantText {
			assistantRoles = append(assistantRoles, string(e.Role))
		}
		if e.Type == EventDone {
			doneRoles = append(doneRoles, string(e.Role))
		}
	}
	if strings.Join(assistantRoles, ",") != "worker,reviewer,worker,reviewer,worker-very-smart,orchestrator_smart" {
		t.Errorf("assistantRoles = %v", assistantRoles)
	}
	if strings.Join(doneRoles, ",") != "worker,reviewer,worker,reviewer,worker-very-smart,orchestrator_smart" {
		t.Errorf("doneRoles = %v", doneRoles)
	}

	markers := map[RoleName]string{
		RoleOrchestratorSmart: "Твоя роль — orchestrator_smart,",
		RoleWorker:            "Твоя роль — worker,",
		RoleReviewer:          "Твоя роль — reviewer,",
		RoleWorkerVerySmart:   "Твоя роль — worker-very-smart,",
	}
	counts := map[RoleName]int{}
	var childPrompts []string
	for _, c := range *h.log {
		counts[c.Role]++
		if !strings.Contains(c.System, markers[c.Role]) {
			t.Errorf("промпт роли %s неверен: %.80s", c.Role, c.System)
		}
		for other, marker := range markers {
			if other != c.Role && strings.Contains(c.System, marker) {
				t.Errorf("%s получил промпт %s", c.Role, other)
			}
		}
		if c.Role != RoleOrchestratorSmart {
			if len(c.Messages) != 2 || c.Messages[0].Role != "system" || c.Messages[1].Role != "user" {
				t.Errorf("не чистый контекст у %s: %d сообщений", c.Role, len(c.Messages))
			} else {
				childPrompts = append(childPrompts, c.Messages[1].Content)
			}
		}
	}
	if counts[RoleOrchestratorSmart] != 6 || counts[RoleWorker] != 2 || counts[RoleReviewer] != 2 || counts[RoleWorkerVerySmart] != 1 {
		t.Errorf("counts = %v", counts)
	}
	if strings.Join(childPrompts, "|") != strings.Join([]string{prompts["w1"], prompts["r1"], prompts["w2"], prompts["r2"], prompts["vs"]}, "|") {
		t.Errorf("childPrompts = %v", childPrompts)
	}
	// модели по ролям
	for _, c := range *h.log {
		wantModel := map[RoleName]string{RoleOrchestratorSmart: "orch-model", RoleWorker: "worker-model", RoleReviewer: "reviewer-model", RoleWorkerVerySmart: "smart-model"}[c.Role]
		if c.Model != wantModel {
			t.Errorf("%s model = %q, want %q", c.Role, c.Model, wantModel)
		}
	}
	children, _ := h.store.ListChildSessions(outcome.SessionID)
	roles := []string{}
	for _, child := range children {
		roles = append(roles, child.Role)
		msgs, _ := h.store.GetMessages(child.ID)
		if len(msgs) != 2 || msgs[0].Role != "user" || msgs[1].Role != "assistant" {
			t.Errorf("сообщения child %s = %+v", child.Role, msgs)
		}
	}
	if strings.Join(roles, ",") != "worker,reviewer,worker,reviewer,worker-very-smart" {
		t.Errorf("children roles = %v", roles)
	}
	parentMsgs, _ := h.store.GetMessages(outcome.SessionID)
	toolCount := 0
	for _, m := range parentMsgs {
		if m.Role == "tool" {
			toolCount++
		}
	}
	if toolCount != 5 {
		t.Errorf("tool-сообщений в родителе = %d, want 5", toolCount)
	}
}

func TestRealLlmClientPerRoleModelsBaseURLKey(t *testing.T) {
	t.Parallel()
	type requestInfo struct {
		URL    string
		Auth   string
		Model  string
		System string
		Tools  []string
	}
	var mu sync.Mutex
	var requests []requestInfo
	counters := map[string]int{}

	roleFromSystem := func(system string) string {
		switch {
		case strings.Contains(system, "Твоя роль — orchestrator"):
			return "orchestrator"
		case strings.Contains(system, "Твоя роль — worker-very-smart,"):
			return "worker-very-smart"
		case strings.Contains(system, "Твоя роль — worker,"):
			return "worker"
		case strings.Contains(system, "Твоя роль — reviewer,"):
			return "reviewer"
		case strings.Contains(system, "Твоя роль — explore,"):
			return "explore"
		}
		return "unknown"
	}

	makeHandler := func(urlHolder *string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Model    string `json:"model"`
				Messages []struct {
					Role    string `json:"role"`
					Content string `json:"content"`
				} `json:"messages"`
				Tools []struct {
					Function struct {
						Name string `json:"name"`
					} `json:"function"`
				} `json:"tools"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			system := ""
			if len(body.Messages) > 0 {
				system = body.Messages[0].Content
			}
			role := roleFromSystem(system)
			toolNames := make([]string, 0, len(body.Tools))
			for _, tl := range body.Tools {
				toolNames = append(toolNames, tl.Function.Name)
			}
			mu.Lock()
			requests = append(requests, requestInfo{URL: *urlHolder + r.URL.Path, Auth: r.Header.Get("Authorization"), Model: body.Model, System: system, Tools: toolNames})
			counters[role]++
			n := counters[role]
			mu.Unlock()

			w.Header().Set("Content-Type", "application/json")
			if role == "orchestrator" && n <= 4 {
				targets := []string{"worker", "reviewer", "worker-very-smart", "explore"}
				target := targets[n-1]
				args, _ := json.Marshal(map[string]any{"agent": target, "description": "-> " + target, "prompt": "поручение " + target})
				_, _ = fmt.Fprintf(w, `{"choices":[{"message":{"role":"assistant","content":null,"tool_calls":[{"id":"c%d","type":"function","function":{"name":"delegate","arguments":%q}}]},"finish_reason":"tool_calls"}]}`, n, string(args))
				return
			}
			_, _ = fmt.Fprintf(w, `{"choices":[{"message":{"role":"assistant","content":"ответ %s"},"finish_reason":"stop"}]}`, role)
		}
	}

	var globalURL, workerURL string
	globalSrv := httptest.NewServer(makeHandler(&globalURL))
	defer globalSrv.Close()
	workerSrv := httptest.NewServer(makeHandler(&workerURL))
	defer workerSrv.Close()
	globalURL = globalSrv.URL
	workerURL = workerSrv.URL

	dir := t.TempDir()
	envMap := map[string]string{
		"AI_API_KEY":            "sk-global",
		"ARES_MODEL":            "orch-model",
		"ARES_BASE_URL":         globalSrv.URL,
		"ARES_WORKER_MODEL":     "worker-model",
		"ARES_WORKER_BASE_URL":  workerSrv.URL + "/v1/",
		"ARES_REVIEWER_MODEL":   "reviewer-model",
		"ARES_REVIEWER_API_KEY": "sk-reviewer",
		"ARES_VERY_SMART_MODEL": "smart-model",
		"ARES_DATA_DIR":         "./data",
		"ARES_MAX_STEPS":        "10",
		"ARES_LANG":             "ru",
	}
	cfg := config.LoadConfig(envMap, dir)
	ctx := tools.ToolContext{RootDir: dir, DataDir: cfg.DataDir, KnowledgeDir: cfg.KnowledgeDir}
	store := storage.New(cfg.DataDir)
	system, err := NewAgentSystem(AgentSystemOptions{Config: &cfg, Ctx: ctx, Storage: store, Tools: allTools(), Env: envMap})
	if err != nil {
		t.Fatalf("NewAgentSystem: %v", err)
	}

	outcome, err := system.Run(context.Background(), RoleOrchestratorSmart, "Задача для проверки моделей", RunOptions{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if outcome.StopReason != StopFinal || outcome.Text != "ответ orchestrator" || outcome.Steps != 5 {
		t.Fatalf("outcome = %+v", outcome)
	}
	if len(requests) != 9 {
		t.Fatalf("запросов = %d, want 9", len(requests))
	}
	byRole := map[string][]requestInfo{}
	for _, req := range requests {
		byRole[roleFromSystem(req.System)] = append(byRole[roleFromSystem(req.System)], req)
	}
	if len(byRole["orchestrator"]) != 5 {
		t.Fatalf("orchestrator запросов = %d", len(byRole["orchestrator"]))
	}
	for _, req := range byRole["orchestrator"] {
		if req.Model != "orch-model" || req.URL != globalSrv.URL+"/chat/completions" || req.Auth != "Bearer sk-global" {
			t.Errorf("orchestrator request = %+v", req)
		}
		if !contains(req.Tools, "delegate") || !contains(req.Tools, "self_push") || !contains(req.Tools, "self_merge") || !contains(req.Tools, "self_trial") || contains(req.Tools, "self_write") {
			t.Errorf("orchestrator tools = %v", req.Tools)
		}
		if !strings.Contains(req.System, "АРЭС собран из GitHub-репозитория") {
			t.Errorf("в системном промпте нет информации о происхождении сборки")
		}
	}
	workerReq := byRole["worker"][0]
	if workerReq.Model != "worker-model" || workerReq.URL != workerSrv.URL+"/v1/chat/completions" || workerReq.Auth != "Bearer sk-global" || contains(workerReq.Tools, "delegate") {
		t.Errorf("worker request = %+v", workerReq)
	}
	reviewerReq := byRole["reviewer"][0]
	if reviewerReq.Model != "reviewer-model" || reviewerReq.URL != globalSrv.URL+"/chat/completions" || reviewerReq.Auth != "Bearer sk-reviewer" {
		t.Errorf("reviewer request = %+v", reviewerReq)
	}
	for _, forbidden := range []string{"delegate", "self_write", "self_push", "self_merge", "self_trial"} {
		if contains(reviewerReq.Tools, forbidden) {
			t.Errorf("reviewer tools содержит %s", forbidden)
		}
	}
	if !contains(reviewerReq.Tools, "self_branch") {
		t.Errorf("reviewer tools не содержит self_branch")
	}
	smartReq := byRole["worker-very-smart"][0]
	if smartReq.Model != "smart-model" || smartReq.URL != globalSrv.URL+"/chat/completions" || smartReq.Auth != "Bearer sk-global" || !contains(smartReq.Tools, "self_write") || contains(smartReq.Tools, "delegate") {
		t.Errorf("very-smart request = %+v", smartReq)
	}
	exploreReq := byRole["explore"][0]
	if exploreReq.Model != "orch-model" || exploreReq.URL != globalSrv.URL+"/chat/completions" || exploreReq.Auth != "Bearer sk-global" {
		t.Errorf("explore request = %+v", exploreReq)
	}
	for _, forbidden := range []string{"delegate", "shell_exec", "shell_process", "self_write", "edit", "self_config", "self_branch", "ask_user"} {
		if contains(exploreReq.Tools, forbidden) {
			t.Errorf("explore tools содержат %s", forbidden)
		}
	}
	for _, want := range []string{"grep", "glob", "self_read", "workspace_read"} {
		if !contains(exploreReq.Tools, want) {
			t.Errorf("explore tools не содержат %s", want)
		}
	}
}

func TestRepoInfoInSystemPrompt(t *testing.T) {
	t.Setenv("ARES_GITHUB_REPO", "my-org/ares-fork")
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {
			delegateCall("worker", "Сделай", "d"),
			{Text: "готово"},
		},
		RoleWorker: {{Text: "worker готово"}},
	}, 10, nil)
	if _, err := h.system.Run(context.Background(), RoleOrchestrator, "задача", RunOptions{}); err != nil {
		t.Fatal(err)
	}
	for _, c := range *h.log {
		if !strings.Contains(c.System, "АРЭС собран из GitHub-репозитория my-org/ares-fork") {
			t.Errorf("роль %s: в промпте нет происхождения сборки", c.Role)
		}
		if !strings.Contains(c.System, "upstream:") || !strings.Contains(c.System, "origin:") {
			t.Errorf("роль %s: в промпте нет origin/upstream", c.Role)
		}
	}
}

func TestSkillsPromptListing(t *testing.T) {
	t.Parallel()
	// RU: навык в каталоге настроек (cfg.SettingsDir = dir) попадает в промпт
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {{Text: "готово"}},
	}, 5, nil)
	skillPath := filepath.Join(h.dir, "skills", "deploy", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(skillPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(skillPath, []byte("---\nname: deploy\ndescription: \"Выкладка на прод\"\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := h.system.Run(context.Background(), RoleOrchestrator, "задача", RunOptions{}); err != nil {
		t.Fatal(err)
	}
	system := (*h.log)[0].System
	for _, want := range []string{"Доступные навыки (skills):", "- deploy: Выкладка на прод (файл: " + skillPath + ")", "skill_read(name)"} {
		if !strings.Contains(system, want) {
			t.Errorf("в системном промпте нет %q:\n%s", want, system)
		}
	}

	// EN: проектный навык в workspace
	hEn := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {{Text: "ok"}},
	}, 5, map[string]string{"ARES_LANG": "en"})
	wsSkill := filepath.Join(hEn.dir, ".ares", "skills", "lint", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(wsSkill), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wsSkill, []byte("---\nname: lint\ndescription: Lint rules\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := hEn.system.Run(context.Background(), RoleOrchestrator, "task", RunOptions{}); err != nil {
		t.Fatal(err)
	}
	systemEn := (*hEn.log)[0].System
	for _, want := range []string{"Available skills:", "- lint: Lint rules (file: " + wsSkill + ")", "When a task matches a skill, load its instructions with skill_read(name)."} {
		if !strings.Contains(systemEn, want) {
			t.Errorf("в EN-промпте нет %q:\n%s", want, systemEn)
		}
	}

	// без навыков строки нет
	hEmpty := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {{Text: "ok"}},
	}, 5, nil)
	if _, err := hEmpty.system.Run(context.Background(), RoleOrchestrator, "задача", RunOptions{}); err != nil {
		t.Fatal(err)
	}
	emptySystem := (*hEmpty.log)[0].System
	if strings.Contains(emptySystem, "Доступные навыки") || strings.Contains(emptySystem, "Available skills") {
		t.Errorf("без навыков не должно быть строки о навыках:\n%s", emptySystem)
	}
}

func TestMakeSessionTitle(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"2+2=4":           "2+2=4",
		"-5 градусов":     "-5 градусов",
		"1. Пункт первый": "Пункт первый",
		"2) Второй пункт": "Второй пункт",
		"# Заголовок":     "Заголовок",
		"> цитата":        "цитата",
		"\n\n  \n":        "Новая сессия",
		"\n  вторая строка\nпервая": "вторая строка",
		"  много   пробелов  ":      "много пробелов",
		"1.5 — это число":           "1.5 — это число",
	}
	for in, want := range cases {
		if got := MakeSessionTitle(in, 60); got != want {
			t.Errorf("MakeSessionTitle(%q) = %q, want %q", in, got, want)
		}
	}
	long := MakeSessionTitle(strings.Repeat("я", 100), 60)
	if len([]rune(long)) != 60 || !strings.HasSuffix(long, "…") {
		t.Errorf("длинный заголовок: %d рун, %q", len([]rune(long)), long)
	}
}

func TestIntegrationsRegistryAndListTool(t *testing.T) {
	t.Parallel()
	integrations.Reset()
	t.Cleanup(integrations.Reset)
	integrations.RegisterPrompt("  Интеграция X: правило  ")
	integrations.RegisterPrompt("   ")
	integrations.RegisterTool(tools.Tool{
		Name:        "redmine_issues",
		Description: "Список задач Redmine",
		Parameters:  []byte(`{"type":"object"}`),
		Execute:     func(context.Context, map[string]any, tools.ToolContext) (string, error) { return "ok", nil },
	})
	integrations.RegisterTool(tools.Tool{
		Name:        "redmine_issues",
		Description: "дубликат",
		Parameters:  []byte(`{"type":"object"}`),
		Execute:     func(context.Context, map[string]any, tools.ToolContext) (string, error) { return "dup", nil },
	})

	if got := integrations.Tools(); len(got) != 1 || got[0].Description != "Список задач Redmine" {
		t.Fatalf("Tools = %+v", got)
	}
	if got := integrations.Prompts(); len(got) != 1 || got[0] != "Интеграция X: правило" {
		t.Fatalf("Prompts = %+v", got)
	}
	list := integrations.ListTool()
	out, err := list.Execute(context.Background(), nil, tools.ToolContext{})
	if err != nil || !strings.Contains(out, "redmine_issues") || !strings.Contains(out, "Список задач Redmine") || !strings.Contains(out, "Системных промптов интеграций: 1") {
		t.Fatalf("integrations_list = %q, %v", out, err)
	}
	all := append(allTools(), integrations.Tools()...)
	rc := defaultRolesConfig(t, all, nil)
	for _, role := range []RoleName{RoleOrchestrator, RoleWorker, RoleReviewer, RoleWorkerVerySmart} {
		if !contains(names(rc.ToolsForRole(string(role), all)), "redmine_issues") {
			t.Errorf("интеграционный тул недоступен по умолчанию роли %s", role)
		}
	}
}

func writeRolesFile(t *testing.T, dir, content string) string {
	t.Helper()
	path := filepath.Join(dir, "roles.json")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCustomPrimaryRoleAndDelegation(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := writeRolesFile(t, dir, `{
		"primary": "researcher",
		"roles": {
			"researcher": {
				"description": "Исследователь",
				"model": "res-model",
				"system_prompt": "Ты — researcher.",
				"tools": ["self_read", "knowledge_search"],
				"can_delegate": true,
				"delegate_to": ["worker"],
				"max_steps": 5
			}
		}
	}`)
	scripts := map[RoleName][]fakeStep{
		"researcher": {
			delegateCall("worker", "Собери данные", "Сбор данных"),
			{Text: "researcher: готово"},
		},
		RoleWorker: {{Text: "worker: готово"}},
	}
	h := newHarness(t, scripts, 10, map[string]string{"ARES_ROLES_FILE": path})
	outcome, err := h.system.Run(context.Background(), RoleName("researcher"), "Исследуй задачу", RunOptions{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if outcome.StopReason != StopFinal || outcome.Steps != 2 || outcome.Text != "researcher: готово" {
		t.Fatalf("outcome = %+v", outcome)
	}
	var researcherCalls, workerCalls []recordedCall
	for _, c := range *h.log {
		switch c.Role {
		case "researcher":
			researcherCalls = append(researcherCalls, c)
		case RoleWorker:
			workerCalls = append(workerCalls, c)
		}
	}
	if len(researcherCalls) != 2 || len(workerCalls) != 1 {
		t.Fatalf("calls: researcher=%d worker=%d", len(researcherCalls), len(workerCalls))
	}
	rc := researcherCalls[0]
	if rc.Model != "res-model" {
		t.Errorf("researcher model = %q", rc.Model)
	}
	for _, want := range []string{"Ты — researcher.", "Контекст АРЭС:", "Доступные роли: researcher, worker", "Делегирование: через delegate можно поручать ролям: worker."} {
		if !strings.Contains(rc.System, want) {
			t.Errorf("промпт researcher не содержит %q:\n%s", want, rc.System)
		}
	}
	if !contains(rc.Tools, "delegate") || !contains(rc.Tools, "self_read") || !contains(rc.Tools, "knowledge_search") {
		t.Errorf("researcher tools = %v", rc.Tools)
	}
	for _, forbidden := range []string{"self_write", "self_commit", "shell_exec", "self_checks"} {
		if contains(rc.Tools, forbidden) {
			t.Errorf("researcher не должен иметь %s", forbidden)
		}
	}
	if wc := workerCalls[0]; !strings.Contains(wc.System, "Твоя роль — worker,") || wc.Messages[len(wc.Messages)-1].Content != "Собери данные" {
		t.Errorf("worker call = %+v", wc)
	}
	// дочерняя сессия создана с role=worker и parent=researcher-сессия
	children, _ := h.store.ListChildSessions(outcome.SessionID)
	if len(children) != 1 || children[0].Role != "worker" || children[0].ParentSessionID != outcome.SessionID {
		t.Errorf("children = %+v", children)
	}
	// события: роль родителя в subagent_start — researcher
	for _, e := range *h.events {
		if e.Type == EventSubagentStart {
			if e.Role != "researcher" || e.Agent != RoleWorker {
				t.Errorf("subagent_start = %+v", e)
			}
		}
	}
}

func TestDelegateToRestrictsTargets(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := writeRolesFile(t, dir, `{
		"roles": {
			"orchestrator": {"delegate_to": ["worker"]}
		}
	}`)
	scripts := map[RoleName][]fakeStep{
		RoleOrchestrator: {
			delegateCall("reviewer", "нельзя", "d"),
			delegateCall("worker", "можно", "d"),
			{Text: "итог"},
		},
		RoleWorker:   {{Text: "worker ок"}},
		RoleReviewer: {{Text: "reviewer не должен вызываться"}},
	}
	h := newHarness(t, scripts, 10, map[string]string{"ARES_ROLES_FILE": path})
	outcome, err := h.system.Run(context.Background(), RoleOrchestrator, "задача", RunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Text != "итог" {
		t.Fatalf("outcome = %+v", outcome)
	}
	var results []string
	for _, e := range *h.events {
		if e.Type == EventToolResult && e.Name == "delegate" {
			results = append(results, e.Result)
		}
	}
	if len(results) != 2 {
		t.Fatalf("results = %v", results)
	}
	if !strings.HasPrefix(results[0], `Error: delegate: роль "reviewer" недоступна для делегирования из "orchestrator" (доступны: worker)`) {
		t.Errorf("results[0] = %q", results[0])
	}
	if results[1] != "worker ок" {
		t.Errorf("results[1] = %q", results[1])
	}
	for _, c := range *h.log {
		if c.Role == RoleReviewer {
			t.Error("reviewer не должен вызываться")
		}
	}
}

func TestCanDelegateFalseAtSubagentDepth(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := writeRolesFile(t, dir, `{
		"roles": {
			"worker": {"can_delegate": true, "delegate_to": ["reviewer"]}
		}
	}`)
	scripts := map[RoleName][]fakeStep{
		RoleOrchestrator: {
			delegateCall("worker", "попробуй делегировать", "d"),
			{Text: "итог родителя"},
		},
		RoleWorker: {
			delegateCall("reviewer", "нельзя на глубине 1", "d"),
			{Text: "worker закончил"},
		},
		RoleReviewer: {{Text: "reviewer не должен вызываться"}},
	}
	h := newHarness(t, scripts, 10, map[string]string{"ARES_ROLES_FILE": path})
	outcome, err := h.system.Run(context.Background(), RoleOrchestrator, "задача", RunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Text != "итог родителя" {
		t.Fatalf("outcome = %+v", outcome)
	}
	var workerCall *recordedCall
	for i := range *h.log {
		if (*h.log)[i].Role == RoleWorker && workerCall == nil {
			workerCall = &(*h.log)[i]
		}
		if (*h.log)[i].Role == RoleReviewer {
			t.Error("reviewer не должен вызываться при max_delegation_depth=1")
		}
	}
	if workerCall == nil || contains(workerCall.Tools, "delegate") {
		t.Errorf("у worker на глубине 1 не должно быть delegate: %v", workerCall.Tools)
	}
	// попытка вызвать delegate → ошибка инструмента, не падение
	found := false
	for _, e := range *h.events {
		if e.Type == EventToolResult && e.Role == RoleWorker && strings.Contains(e.Result, "неизвестный инструмент") {
			found = true
		}
	}
	if !found {
		t.Error("ожидалась ошибка неизвестного инструмента delegate у worker")
	}
}

func TestMaxDelegationDepthTwo(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := writeRolesFile(t, dir, `{
		"max_delegation_depth": 2,
		"roles": {
			"worker": {"can_delegate": true, "delegate_to": ["reviewer"]},
			"reviewer": {"can_delegate": true, "delegate_to": ["worker"]}
		}
	}`)
	scripts := map[RoleName][]fakeStep{
		RoleOrchestrator: {
			delegateCall("worker", "сделай и позови ревью", "d"),
			{Text: "итог родителя"},
		},
		RoleWorker: {
			delegateCall("reviewer", "проверь", "ревью"),
			{Text: "worker закончил"},
		},
		RoleReviewer: {{Text: "reviewer принял"}},
	}
	h := newHarness(t, scripts, 10, map[string]string{"ARES_ROLES_FILE": path})
	outcome, err := h.system.Run(context.Background(), RoleOrchestrator, "задача", RunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Text != "итог родителя" {
		t.Fatalf("outcome = %+v", outcome)
	}
	var workerCall, reviewerCall *recordedCall
	for i := range *h.log {
		c := &(*h.log)[i]
		switch c.Role {
		case RoleWorker:
			if workerCall == nil {
				workerCall = c
			}
		case RoleReviewer:
			if reviewerCall == nil {
				reviewerCall = c
			}
		}
	}
	if workerCall == nil || !contains(workerCall.Tools, "delegate") {
		t.Errorf("worker на глубине 1 должен иметь delegate: %+v", workerCall)
	}
	if reviewerCall == nil {
		t.Fatal("reviewer не вызван")
	}
	if contains(reviewerCall.Tools, "delegate") {
		t.Errorf("reviewer на глубине 2 не должен иметь delegate: %v", reviewerCall.Tools)
	}
	if len(reviewerCall.Messages) != 2 || reviewerCall.Messages[1].Content != "проверь" {
		t.Errorf("reviewer контекст не чистый: %+v", reviewerCall.Messages)
	}
	// вложенные сессии: orchestrator → worker → reviewer
	children, _ := h.store.ListChildSessions(outcome.SessionID)
	if len(children) != 1 || children[0].Role != "worker" {
		t.Fatalf("children родителя = %+v", children)
	}
	grandchildren, _ := h.store.ListChildSessions(children[0].ID)
	if len(grandchildren) != 1 || grandchildren[0].Role != "reviewer" || grandchildren[0].ParentSessionID != children[0].ID {
		t.Fatalf("вложенные children = %+v", grandchildren)
	}
	for _, e := range *h.events {
		if e.Type == EventSubagentStart && e.Agent == RoleReviewer {
			if e.Role != RoleWorker || e.ParentSessionID != children[0].ID {
				t.Errorf("вложенный subagent_start = %+v", e)
			}
		}
	}
}

func TestNewAgentSystemRejectsInvalidRoles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	bad := writeRolesFile(t, dir, `{"roles": {"worker": {"tools": ["no_such_tool"]}}}`)
	cfg := config.LoadConfig(map[string]string{"AI_API_KEY": "sk-test", "ARES_DATA_DIR": "./data"}, dir)
	ctx := tools.ToolContext{RootDir: dir, DataDir: cfg.DataDir, KnowledgeDir: cfg.KnowledgeDir}
	_, err := NewAgentSystem(AgentSystemOptions{
		Config:  &cfg,
		Ctx:     ctx,
		Storage: storage.New(cfg.DataDir),
		Tools:   allTools(),
		Env:     map[string]string{"ARES_ROLES_FILE": bad},
	})
	if err == nil || !strings.Contains(err.Error(), "unknown tool") || !strings.Contains(err.Error(), "no_such_tool") {
		t.Fatalf("ожидалась ошибка неизвестного тула: %v", err)
	}
	missing := filepath.Join(dir, "missing-roles.json")
	_, err = NewAgentSystem(AgentSystemOptions{
		Config:  &cfg,
		Ctx:     ctx,
		Storage: storage.New(cfg.DataDir),
		Tools:   allTools(),
		Env:     map[string]string{"ARES_ROLES_FILE": missing},
	})
	if err == nil || !strings.Contains(err.Error(), "ARES_ROLES_FILE") {
		t.Fatalf("ожидалась ошибка ARES_ROLES_FILE: %v", err)
	}
}

func newHTTPAgentSystem(t *testing.T, dir string, env map[string]string) (*AgentSystem, *storage.Store) {
	t.Helper()
	// ARES_CONTEXT_WINDOW явно: изоляция тестов от GET <base>/models у httptest-серверов.
	base := map[string]string{"AI_API_KEY": "sk-http", "ARES_DATA_DIR": "./data", "ARES_MAX_STEPS": "10", "ARES_LANG": "en", "ARES_MODEL_CONTEXT_DETECT": "0"}
	for k, v := range env {
		base[k] = v
	}
	cfg := config.LoadConfig(base, dir)
	ctx := tools.ToolContext{RootDir: dir, DataDir: cfg.DataDir, KnowledgeDir: cfg.KnowledgeDir, WorkspaceDir: dir}
	store := storage.New(cfg.DataDir)
	system, err := NewAgentSystem(AgentSystemOptions{Config: &cfg, Ctx: ctx, Storage: store, Tools: allTools(), Env: base})
	if err != nil {
		t.Fatalf("NewAgentSystem: %v", err)
	}
	return system, store
}

func TestUsageRecordedForOpenAIAndAnthropic(t *testing.T) {
	t.Parallel()
	// OpenAI-совместимый ответ с reasoning tokens
	openaiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":11,"completion_tokens":7,"total_tokens":18,"completion_tokens_details":{"reasoning_tokens":3}}}`))
	}))
	defer openaiSrv.Close()
	dir1 := t.TempDir()
	sys1, store1 := newHTTPAgentSystem(t, dir1, map[string]string{
		"ARES_PROVIDER":         "openai",
		"ARES_MODEL":            "deepseek-flash",
		"ARES_BASE_URL":         openaiSrv.URL,
		"ARES_REASONING_EFFORT": "high",
	})
	out1, err := sys1.Run(context.Background(), RoleOrchestrator, "hi", RunOptions{})
	if err != nil {
		t.Fatalf("openai run: %v", err)
	}
	recs, err := store1.GetUsage(out1.SessionID)
	if err != nil || len(recs) != 1 {
		t.Fatalf("openai usage records = %+v, %v", recs, err)
	}
	r1 := recs[0]
	if r1.SessionID != out1.SessionID || r1.Role != "orchestrator" || r1.Provider != "openai" || r1.Model != "deepseek-flash" || r1.ReasoningEffort != "high" {
		t.Errorf("openai record meta = %+v", r1)
	}
	if r1.PromptTokens != 11 || r1.CompletionTokens != 7 || r1.ReasoningTokens != 3 || r1.TotalTokens != 18 {
		t.Errorf("openai record tokens = %+v", r1)
	}
	if r1.Timestamp == "" || r1.DurationMs < 0 {
		t.Errorf("openai record time = %+v", r1)
	}

	// Anthropic-ответ с cache-полями
	anthSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			t.Errorf("anthropic path = %q", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":10,"output_tokens":5,"cache_read_input_tokens":2}}`))
	}))
	defer anthSrv.Close()
	dir2 := t.TempDir()
	sys2, store2 := newHTTPAgentSystem(t, dir2, map[string]string{
		"ARES_PROVIDER":         "anthropic",
		"ARES_MODEL":            "claude-sonnet-4-5",
		"ARES_BASE_URL":         anthSrv.URL,
		"ARES_REASONING_EFFORT": "low",
	})
	out2, err := sys2.Run(context.Background(), RoleOrchestrator, "hi", RunOptions{})
	if err != nil {
		t.Fatalf("anthropic run: %v", err)
	}
	recs2, err := store2.GetUsage(out2.SessionID)
	if err != nil || len(recs2) != 1 {
		t.Fatalf("anthropic usage records = %+v, %v", recs2, err)
	}
	r2 := recs2[0]
	if r2.Provider != "anthropic" || r2.Model != "claude-sonnet-4-5" || r2.ReasoningEffort != "low" {
		t.Errorf("anthropic record meta = %+v", r2)
	}
	if r2.PromptTokens != 12 || r2.CompletionTokens != 5 || r2.TotalTokens != 17 || r2.CacheReadInputTokens != 2 {
		t.Errorf("anthropic record tokens = %+v", r2)
	}
}

func TestAnthropicToolLoopThroughAgentSystem(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var bodies []map[string]any
	var paths []string
	anthropicSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		bodies = append(bodies, body)
		n := len(bodies)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if n == 1 {
			_, _ = w.Write([]byte(`{
				"content": [
					{"type":"thinking","thinking":"надо посмотреть файлы","signature":"sig-loop-1"},
					{"type":"tool_use","id":"toolu_loop_1","name":"self_list","input":{"path":"."}}
				],
				"stop_reason": "tool_use",
				"usage": {"input_tokens": 20, "output_tokens": 8}
			}`))
			return
		}
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"готово: файлов нет"}],"stop_reason":"end_turn","usage":{"input_tokens": 30,"output_tokens": 6}}`))
	}))
	defer anthropicSrv.Close()

	dir := t.TempDir()
	// Явный repo-root (module ares): Run не подменяет RootDir настоящим репозиторием,
	// и self_list(".") видит hello.txt в dir.
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writePath := filepath.Join(dir, "hello.txt")
	if err := os.WriteFile(writePath, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	sys, store := newHTTPAgentSystem(t, dir, map[string]string{
		"ARES_PROVIDER": "anthropic",
		"ARES_MODEL":    "claude-sonnet-4-5",
		"ARES_BASE_URL": anthropicSrv.URL,
	})
	outcome, err := sys.Run(context.Background(), RoleOrchestrator, "посмотри файлы", RunOptions{})
	if err != nil {
		t.Fatalf("anthropic loop run: %v", err)
	}
	if outcome.StopReason != StopFinal || outcome.Steps != 2 || outcome.Text != "готово: файлов нет" {
		t.Fatalf("outcome = %+v", outcome)
	}
	if len(bodies) != 2 || paths[0] != "/v1/messages" || paths[1] != "/v1/messages" {
		t.Fatalf("requests = %d, paths = %v", len(bodies), paths)
	}

	// первый запрос: tools как {name, description, input_schema}, system отдельно
	tools, _ := bodies[0]["tools"].([]any)
	if len(tools) == 0 {
		t.Fatalf("в первом запросе нет tools: %v", bodies[0])
	}
	foundList := false
	for _, rawTool := range tools {
		tool, _ := rawTool.(map[string]any)
		if tool["name"] == "self_list" {
			foundList = true
			if _, ok := tool["input_schema"].(map[string]any); !ok {
				t.Errorf("self_list без input_schema: %v", tool)
			}
		}
	}
	if !foundList {
		t.Errorf("self_list не найден в tools: %v", tools)
	}
	if _, ok := bodies[0]["system"].(string); !ok {
		t.Errorf("system должен быть отдельным полем: %v", bodies[0]["system"])
	}

	// второй запрос: assistant с thinking+tool_use, затем user с tool_result
	msgs, _ := bodies[1]["messages"].([]any)
	if len(msgs) < 3 {
		t.Fatalf("история второго запроса = %v", msgs)
	}
	foundToolUse, foundToolResult, foundThinking := false, false, false
	for _, rawMsg := range msgs {
		msg, _ := rawMsg.(map[string]any)
		blocks, _ := msg["content"].([]any)
		for _, rawBlock := range blocks {
			block, _ := rawBlock.(map[string]any)
			switch block["type"] {
			case "thinking":
				if block["signature"] == "sig-loop-1" {
					foundThinking = true
				}
			case "tool_use":
				if block["id"] == "toolu_loop_1" && block["name"] == "self_list" {
					foundToolUse = true
				}
			case "tool_result":
				if block["tool_use_id"] == "toolu_loop_1" && strings.Contains(fmt.Sprint(block["content"]), "hello.txt") {
					foundToolResult = true
				}
			}
		}
	}
	if !foundThinking || !foundToolUse || !foundToolResult {
		t.Errorf("история второго запроса неполная: thinking=%v tool_use=%v tool_result=%v\nmsgs=%v", foundThinking, foundToolUse, foundToolResult, msgs)
	}

	// usage: два вызова Anthropic, оба с provider=anthropic (плюс tool-запись вызова self_list)
	recs, err := store.GetUsage(outcome.SessionID)
	llmRecs := make([]llm.UsageRecord, 0, len(recs))
	toolRecs := 0
	for _, rec := range recs {
		if rec.Kind == "tool" {
			toolRecs++
			continue
		}
		llmRecs = append(llmRecs, rec)
	}
	if err != nil || len(llmRecs) != 2 {
		t.Fatalf("usage records = %+v, %v", recs, err)
	}
	if toolRecs != 1 {
		t.Errorf("tool records = %d, want 1: %+v", toolRecs, recs)
	}
	recs = llmRecs
	if recs[0].Provider != "anthropic" || recs[0].PromptTokens != 20 || recs[0].CompletionTokens != 8 || recs[1].TotalTokens != 36 {
		t.Errorf("usage records = %+v", recs)
	}
	// и usage_stats видит обе записи
	stats, err := store.UsageStats(outcome.SessionID)
	if err != nil || stats.Totals.Calls != 2 || stats.Totals.TotalTokens != 64 {
		t.Errorf("stats = %+v, %v", stats, err)
	}
}

func TestTaskContextInPromptsIncludingSubagent(t *testing.T) {
	t.Parallel()
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {delegateCall("worker", "сделай", "d"), {Text: "готово"}},
		RoleWorker:       {{Text: "worker готово"}},
	}, 10, nil)
	projDir := t.TempDir()
	if _, err := h.store.AddProject(storage.Project{Name: "core", Description: "Core", Paths: []string{projDir}}); err != nil {
		t.Fatal(err)
	}
	task, err := h.store.CreateTask(storage.Task{Title: "Разобрать код", Description: "Детали задачи", Source: "file", SourceRef: "/tmp/x.txt", Projects: []string{"core"}})
	if err != nil {
		t.Fatal(err)
	}
	parent, _ := h.store.CreateSessionWithTask("root", "orchestrator", "", task.ID)
	if _, err := h.system.Run(context.Background(), RoleOrchestrator, "уточнение", RunOptions{SessionID: parent.ID}); err != nil {
		t.Fatal(err)
	}
	if len(*h.log) < 3 {
		t.Fatalf("вызовов LLM = %d", len(*h.log))
	}
	for _, c := range *h.log {
		for _, want := range []string{"Текущая задача: " + task.ID, "Разобрать код", "Детали задачи", "core", projDir, "/tmp/x.txt", "task_set_projects"} {
			if !strings.Contains(c.System, want) {
				t.Errorf("%s: промпт не содержит %q", c.Role, want)
			}
		}
	}
}

func TestLLMTimeoutFromRoleConfig(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		case <-time.After(5 * time.Second):
		}
	}))
	defer srv.Close()
	defer close(release)

	sys, _ := newHTTPAgentSystem(t, t.TempDir(), map[string]string{
		"ARES_BASE_URL":                 srv.URL,
		"ARES_LLM_TIMEOUT":              "120",
		"ARES_ORCHESTRATOR_LLM_TIMEOUT": "1",
		"ARES_LLM_RETRIES":              "0",
	})
	if got := sys.Roles.Role("orchestrator").LLMTimeout; got != 1 {
		t.Fatalf("orchestrator LLMTimeout = %d, want 1", got)
	}
	if got := sys.Roles.Role("worker").LLMTimeout; got != 120 {
		t.Fatalf("worker LLMTimeout = %d, want 120 (global fallback)", got)
	}
	start := time.Now()
	_, err := sys.Run(context.Background(), RoleOrchestrator, "hi", RunOptions{})
	elapsed := time.Since(start)
	if err == nil || !strings.Contains(err.Error(), "таймаут запроса (1000 мс)") {
		t.Fatalf("ожидалась ошибка таймаута 1000 мс: %v", err)
	}
	if elapsed > 4*time.Second {
		t.Errorf("таймаут не применён: elapsed=%v", elapsed)
	}
}

func TestTaskSetStatusThroughSubagent(t *testing.T) {
	t.Parallel()
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {delegateCall("worker", "отметь статус", "d"), {Text: "готово"}},
		RoleWorker: {
			{Calls: []fakeCall{{Name: "task_set_status", Args: map[string]any{"status": "done"}}}},
			{Text: "статус обновлён"},
		},
	}, 10, nil)
	task, err := h.store.CreateTask(storage.Task{Title: "Задача", Description: "d"})
	if err != nil {
		t.Fatal(err)
	}
	parent, _ := h.store.CreateSessionWithTask("root", "orchestrator", "", task.ID)
	if _, err := h.system.Run(context.Background(), RoleOrchestrator, "go", RunOptions{SessionID: parent.ID}); err != nil {
		t.Fatal(err)
	}
	updated, err := h.store.GetTask(task.ID)
	if err != nil || updated == nil || updated.Status != storage.TaskStatusDone {
		t.Fatalf("статус задачи после субагента = %+v, %v", updated, err)
	}
	// персистентность: новый Store видит статус на диске
	reloaded, err := storage.New(h.cfg.DataDir).GetTask(task.ID)
	if err != nil || reloaded == nil || reloaded.Status != storage.TaskStatusDone {
		t.Errorf("статус не сохранён на диск: %+v, %v", reloaded, err)
	}
}

func TestUsageStatsToolInsideLoopAggregatesSubagents(t *testing.T) {
	t.Parallel()
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {
			delegateCall("worker", "сделай", "d"),
			{Calls: []fakeCall{{Name: "usage_stats", Args: map[string]any{}}}},
			{Text: "итог"},
		},
		RoleWorker: {{Text: "worker готово"}},
	}, 10, nil)
	outcome, err := h.system.Run(context.Background(), RoleOrchestrator, "задача", RunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Text != "итог" {
		t.Fatalf("outcome = %+v", outcome)
	}
	var statsOut string
	for _, e := range *h.events {
		if e.Type == EventToolResult && e.Name == "usage_stats" {
			statsOut = e.Result
		}
	}
	if statsOut == "" {
		t.Fatal("usage_stats не вызывался")
	}
	var stats storage.UsageStats
	if err := json.Unmarshal([]byte(statsOut), &stats); err != nil {
		t.Fatalf("usage_stats не JSON: %v\n%s", err, statsOut)
	}
	// 2 вызова orchestrator + 1 вызов worker (usage_stats выполняется после записи usage текущего вызова)
	if stats.Sessions != 2 || stats.Totals.Calls != 3 {
		t.Errorf("stats totals = %+v (sessions=%d)", stats.Totals, stats.Sessions)
	}
	if stats.ByRole["worker"] == nil || stats.ByRole["worker"].Calls != 1 || stats.ByRole["orchestrator"] == nil || stats.ByRole["orchestrator"].Calls != 2 {
		t.Errorf("by_role = %+v", stats.ByRole)
	}
	if len(stats.Providers) != 1 || stats.Providers[0] != "openai" {
		t.Errorf("providers = %v", stats.Providers)
	}
}

func TestMissingGoRootStillRunsWhenRootIsNotGit(t *testing.T) {
	t.Parallel()
	// RepoInfo не должен ломать запуск вне git-репозитория.
	h := newHarness(t, map[RoleName][]fakeStep{RoleOrchestrator: {{Text: "ok"}}}, 10, nil)
	if _, err := h.system.Run(context.Background(), RoleOrchestrator, "задача", RunOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(h.dir, "go.mod")); err == nil {
		t.Fatal("во временном корне не должно быть go.mod")
	}
}

// ---------- streaming ----------

type streamScriptStep struct {
	deltas []string
	resp   *llm.ChatResponse
}

type streamingTestLLM struct {
	steps       []streamScriptStep
	index       int
	streamCalls int
	chatCalls   int
}

func (f *streamingTestLLM) current() streamScriptStep {
	idx := f.index
	if idx >= len(f.steps) {
		idx = len(f.steps) - 1
	}
	return f.steps[idx]
}

func (f *streamingTestLLM) Chat(_ context.Context, _ []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	f.chatCalls++
	step := f.current()
	f.index++
	return step.resp, nil
}

func (f *streamingTestLLM) ChatStream(_ context.Context, _ []llm.Message, _ llm.ChatOptions, onDelta func(llm.StreamDelta)) (*llm.ChatResponse, error) {
	f.streamCalls++
	step := f.current()
	for _, d := range step.deltas {
		onDelta(llm.StreamDelta{Type: "text_delta", Text: d})
	}
	f.index++
	return step.resp, nil
}

func TestRunAgentStreamingDeltasUsageAndRedaction(t *testing.T) {
	t.Setenv("AI_API_KEY", "sk-stream-secret-777")
	fake := &streamingTestLLM{steps: []streamScriptStep{{
		deltas: []string{"При", "вет", " sk-stream-secret-777"},
		resp: &llm.ChatResponse{
			Message:      llm.Message{Role: "assistant", Content: "Привет sk-stream-secret-777"},
			FinishReason: "stop",
			Usage:        &llm.Usage{PromptTokens: 30, CompletionTokens: 12, TotalTokens: 42},
		},
	}}}
	var events []AgentEvent
	var usages []llm.UsageRecord
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		SystemPrompt: "sys",
		MaxSteps:     3,
		OnEvent:      func(e AgentEvent) { events = append(events, e) },
		OnUsage:      func(r llm.UsageRecord) { usages = append(usages, r) },
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if fake.streamCalls != 1 || fake.chatCalls != 0 {
		t.Errorf("streamCalls=%d chatCalls=%d", fake.streamCalls, fake.chatCalls)
	}
	if result.Steps != 1 || result.StopReason != StopFinal {
		t.Errorf("result = %+v", result)
	}
	if len(usages) != 1 || usages[0].TotalTokens != 42 || usages[0].PromptTokens != 30 || usages[0].CompletionTokens != 12 {
		t.Errorf("usages = %+v", usages)
	}
	wantTypes := []string{EventAssistantDelta, EventAssistantDelta, EventAssistantDelta, EventAssistantText, EventDone}
	if len(events) != len(wantTypes) {
		t.Fatalf("events = %+v", events)
	}
	for i, want := range wantTypes {
		if events[i].Type != want || events[i].Role != RoleWorker {
			t.Errorf("event[%d] = %+v, want type %q", i, events[i], want)
		}
	}
	if events[0].Text != "При" || events[1].Text != "вет" || events[2].Text != " ***" {
		t.Errorf("deltas = %q, %q, %q", events[0].Text, events[1].Text, events[2].Text)
	}
	for _, e := range events {
		if strings.Contains(e.Text, "sk-stream-secret-777") {
			t.Errorf("секрет утёк в событие %+v", e)
		}
	}
	if !strings.Contains(events[3].Text, "Привет ") {
		t.Errorf("assistant_text = %q", events[3].Text)
	}
	if events[4].Steps != 1 || events[4].StopReason != StopFinal {
		t.Errorf("done = %+v", events[4])
	}
}

func TestRunAgentStreamingToolCallsStillExecute(t *testing.T) {
	t.Parallel()
	registry := tools.NewRegistry()
	_ = registry.Register(tools.Tool{
		Name:       "echo_tool",
		Parameters: json.RawMessage(`{"type":"object","properties":{}}`),
		Execute: func(_ context.Context, _ map[string]any, _ tools.ToolContext) (string, error) {
			return "echo-ok", nil
		},
	})
	fake := &streamingTestLLM{steps: []streamScriptStep{
		{
			deltas: []string{"зову "},
			resp: &llm.ChatResponse{
				Message: llm.Message{Role: "assistant", Content: "зову ", ToolCalls: []llm.ToolCall{
					{ID: "c1", Type: "function", Function: llm.FunctionCall{Name: "echo_tool", Arguments: `{}`}},
				}},
				FinishReason: "tool_calls",
			},
		},
		{
			deltas: []string{"готово"},
			resp:   &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: "готово"}, FinishReason: "stop"},
		},
	}}
	var events []AgentEvent
	result, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		Registry:     registry,
		SystemPrompt: "sys",
		MaxSteps:     3,
		OnEvent:      func(e AgentEvent) { events = append(events, e) },
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if result.Steps != 2 || result.StopReason != StopFinal {
		t.Errorf("result = %+v", result)
	}
	if fake.streamCalls != 2 || fake.chatCalls != 0 {
		t.Errorf("streamCalls=%d chatCalls=%d", fake.streamCalls, fake.chatCalls)
	}
	wantTypes := []string{EventAssistantDelta, EventAssistantText, EventToolStart, EventToolResult, EventAssistantDelta, EventAssistantText, EventDone}
	if len(events) != len(wantTypes) {
		t.Fatalf("events = %+v", events)
	}
	for i, want := range wantTypes {
		if events[i].Type != want {
			t.Errorf("event[%d] type = %q, want %q", i, events[i].Type, want)
		}
	}
	if events[3].Result != "echo-ok" || events[3].Name != "echo_tool" {
		t.Errorf("tool_result = %+v", events[3])
	}
}

func newMultiWorkspaceSystem(t *testing.T, lang string, scripts map[RoleName][]fakeStep) (*AgentSystem, *storage.Store, string, string, *[]tools.ToolContext, *[]recordedCall) {
	t.Helper()
	root := t.TempDir()
	dirA := t.TempDir()
	dirB := t.TempDir()
	log := &[]recordedCall{}
	envMap := map[string]string{
		"AI_API_KEY":     "sk-test",
		"ARES_DATA_DIR":  "./data",
		"ARES_MAX_STEPS": "10",
		"ARES_LANG":      lang,
	}
	cfg := config.LoadConfig(envMap, root)
	var captured []tools.ToolContext
	capture := tools.Tool{
		Name:        "capture_ctx",
		Description: "capture tool context",
		Parameters:  []byte(`{"type":"object","properties":{}}`),
		Execute: func(_ context.Context, _ map[string]any, tctx tools.ToolContext) (string, error) {
			captured = append(captured, tctx)
			return strings.Join(tctx.WorkspaceDirs, ";"), nil
		},
	}
	toolList := append(allTools(), capture)
	store := storage.New(cfg.DataDir)
	ctx := tools.ToolContext{RootDir: root, WorkspaceDir: dirA, DataDir: cfg.DataDir, KnowledgeDir: cfg.KnowledgeDir}
	system, err := NewAgentSystem(AgentSystemOptions{
		Config:     &cfg,
		Ctx:        ctx,
		Storage:    store,
		Tools:      toolList,
		Env:        envMap,
		LLMFactory: scriptedFactory(scripts, log),
	})
	if err != nil {
		t.Fatalf("NewAgentSystem: %v", err)
	}
	return system, store, dirA, dirB, &captured, log
}

func sameDirList(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if !strings.EqualFold(filepath.Clean(got[i]), filepath.Clean(want[i])) {
			return false
		}
	}
	return true
}

func TestAgentSessionWorkspacesPromptAndToolContext(t *testing.T) {
	t.Parallel()
	scripts := map[RoleName][]fakeStep{
		RoleOrchestrator: {
			{Calls: []fakeCall{{Name: "capture_ctx", Args: map[string]any{}}}},
			{Text: "ok"},
		},
	}
	// RU
	system, store, dirA, dirB, captured, log := newMultiWorkspaceSystem(t, "ru", scripts)
	session, err := store.CreateSession("multi", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionWorkspaces(session.ID, []string{dirA, dirB}); err != nil {
		t.Fatalf("SetSessionWorkspaces: %v", err)
	}
	if _, err := system.Run(context.Background(), RoleOrchestrator, "go", RunOptions{SessionID: session.ID}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(*captured) != 1 {
		t.Fatalf("captured = %d", len(*captured))
	}
	tctx := (*captured)[0]
	if !strings.EqualFold(filepath.Clean(tctx.WorkspaceDir), filepath.Clean(dirA)) {
		t.Errorf("WorkspaceDir = %q, want %q", tctx.WorkspaceDir, dirA)
	}
	if !sameDirList(tctx.WorkspaceDirs, []string{dirA, dirB}) {
		t.Errorf("WorkspaceDirs = %v, want [%s %s]", tctx.WorkspaceDirs, dirA, dirB)
	}
	sysPrompt := (*log)[0].System
	for _, want := range []string{"- Workspace (рабочая папка задания): " + dirA, "- Дополнительные workspaces сессии: " + dirB} {
		if !strings.Contains(sysPrompt, want) {
			t.Errorf("RU промпт не содержит %q\n%s", want, sysPrompt)
		}
	}
	if strings.Contains(sysPrompt, "Additional session workspaces") {
		t.Error("RU промпт не должен содержать английскую строку")
	}

	// EN
	systemEN, storeEN, dirAEN, dirBEN, _, logEN := newMultiWorkspaceSystem(t, "en", scripts)
	sessionEN, err := storeEN.CreateSession("multi", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := storeEN.SetSessionWorkspaces(sessionEN.ID, []string{dirAEN, dirBEN}); err != nil {
		t.Fatal(err)
	}
	if _, err := systemEN.Run(context.Background(), RoleOrchestrator, "go", RunOptions{SessionID: sessionEN.ID}); err != nil {
		t.Fatalf("Run EN: %v", err)
	}
	sysPromptEN := (*logEN)[0].System
	for _, want := range []string{"- Workspace (task folder): " + dirAEN, "- Additional session workspaces: " + dirBEN} {
		if !strings.Contains(sysPromptEN, want) {
			t.Errorf("EN промпт не содержит %q\n%s", want, sysPromptEN)
		}
	}
	if strings.Contains(sysPromptEN, "Дополнительные workspaces") {
		t.Error("EN промпт не должен содержать русскую строку")
	}
}

func TestAgentSessionWorkspacesFallback(t *testing.T) {
	t.Parallel()
	scripts := map[RoleName][]fakeStep{
		RoleOrchestrator: {
			{Calls: []fakeCall{{Name: "capture_ctx", Args: map[string]any{}}}},
			{Text: "ok"},
		},
	}
	system, store, dirA, _, captured, log := newMultiWorkspaceSystem(t, "ru", scripts)
	session, err := store.CreateSession("plain", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := system.Run(context.Background(), RoleOrchestrator, "go", RunOptions{SessionID: session.ID}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(*captured) != 1 {
		t.Fatalf("captured = %d", len(*captured))
	}
	tctx := (*captured)[0]
	if !strings.EqualFold(filepath.Clean(tctx.WorkspaceDir), filepath.Clean(dirA)) {
		t.Errorf("WorkspaceDir = %q, want %q", tctx.WorkspaceDir, dirA)
	}
	if !sameDirList(tctx.WorkspaceDirs, []string{dirA}) {
		t.Errorf("WorkspaceDirs = %v, want [%s]", tctx.WorkspaceDirs, dirA)
	}
	if strings.Contains((*log)[0].System, "Дополнительные workspaces сессии") {
		t.Error("для одного workspace не должно быть строки о дополнительных workspaces")
	}
}

func TestAgentExplicitRuntimeWorkspacePrecedence(t *testing.T) {
	t.Parallel()
	scripts := map[RoleName][]fakeStep{
		RoleOrchestrator: {
			{Calls: []fakeCall{{Name: "capture_ctx", Args: map[string]any{}}}},
			{Text: "ok"},
		},
	}
	// явный workspace (--workspace/ARES_WORKSPACE): он первый, сохранённые workspace'ы — дополнительные (дедуп)
	system, store, dirA, dirB, captured, log := newMultiWorkspaceSystem(t, "ru", scripts)
	system.Ctx.WorkspaceExplicit = true
	session, err := store.CreateSession("multi", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionWorkspaces(session.ID, []string{dirB, dirA}); err != nil {
		t.Fatal(err)
	}
	if _, err := system.Run(context.Background(), RoleOrchestrator, "go", RunOptions{SessionID: session.ID}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(*captured) != 1 {
		t.Fatalf("captured = %d", len(*captured))
	}
	tctx := (*captured)[0]
	if !strings.EqualFold(filepath.Clean(tctx.WorkspaceDir), filepath.Clean(dirA)) {
		t.Errorf("WorkspaceDir = %q, want explicit %q", tctx.WorkspaceDir, dirA)
	}
	if !sameDirList(tctx.WorkspaceDirs, []string{dirA, dirB}) {
		t.Errorf("WorkspaceDirs = %v, want [%s %s]", tctx.WorkspaceDirs, dirA, dirB)
	}
	sysPrompt := (*log)[0].System
	for _, want := range []string{"- Workspace (рабочая папка задания): " + dirA, "- Дополнительные workspaces сессии: " + dirB} {
		if !strings.Contains(sysPrompt, want) {
			t.Errorf("промпт не содержит %q\n%s", want, sysPrompt)
		}
	}

	// неявный workspace: сохранённые workspace'ы сессии побеждают, runtime не добавляется первым
	system2, store2, dirA2, dirB2, captured2, _ := newMultiWorkspaceSystem(t, "ru", scripts)
	session2, err := store2.CreateSession("multi", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store2.SetSessionWorkspaces(session2.ID, []string{dirB2, dirA2}); err != nil {
		t.Fatal(err)
	}
	if _, err := system2.Run(context.Background(), RoleOrchestrator, "go", RunOptions{SessionID: session2.ID}); err != nil {
		t.Fatalf("Run non-explicit: %v", err)
	}
	if len(*captured2) != 1 {
		t.Fatalf("captured2 = %d", len(*captured2))
	}
	tctx2 := (*captured2)[0]
	if !strings.EqualFold(filepath.Clean(tctx2.WorkspaceDir), filepath.Clean(dirB2)) {
		t.Errorf("non-explicit WorkspaceDir = %q, want stored first %q", tctx2.WorkspaceDir, dirB2)
	}
	if !sameDirList(tctx2.WorkspaceDirs, []string{dirB2, dirA2}) {
		t.Errorf("non-explicit WorkspaceDirs = %v, want [%s %s]", tctx2.WorkspaceDirs, dirB2, dirA2)
	}
}

func TestAgentDelegateInheritsWorkspaces(t *testing.T) {
	t.Parallel()
	scripts := map[RoleName][]fakeStep{
		RoleOrchestrator: {
			delegateCall("worker", "сделай", "d"),
			{Text: "итог"},
		},
		RoleWorker: {
			{Calls: []fakeCall{{Name: "capture_ctx", Args: map[string]any{}}}},
			{Text: "готово"},
		},
	}
	system, store, dirA, dirB, captured, log := newMultiWorkspaceSystem(t, "ru", scripts)
	parent, err := store.CreateSession("parent", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionWorkspaces(parent.ID, []string{dirA, dirB}); err != nil {
		t.Fatal(err)
	}
	if _, err := system.Run(context.Background(), RoleOrchestrator, "go", RunOptions{SessionID: parent.ID}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(*captured) != 1 {
		t.Fatalf("captured = %d (субагент должен вызвать capture_ctx)", len(*captured))
	}
	tctx := (*captured)[0]
	if !strings.EqualFold(filepath.Clean(tctx.WorkspaceDir), filepath.Clean(dirA)) {
		t.Errorf("child WorkspaceDir = %q, want %q", tctx.WorkspaceDir, dirA)
	}
	if !sameDirList(tctx.WorkspaceDirs, []string{dirA, dirB}) {
		t.Errorf("child WorkspaceDirs = %v, want [%s %s]", tctx.WorkspaceDirs, dirA, dirB)
	}
	var workerCall *recordedCall
	for i := range *log {
		if (*log)[i].Role == RoleWorker {
			workerCall = &(*log)[i]
			break
		}
	}
	if workerCall == nil {
		t.Fatal("нет вызова worker LLM")
	}
	if !strings.Contains(workerCall.System, "- Дополнительные workspaces сессии: "+dirB) {
		t.Errorf("промпт субагента не содержит доп. workspaces:\n%s", workerCall.System)
	}
}

func TestRunAgentChatOnlyLLMEmitsNoDeltas(t *testing.T) {
	t.Parallel()
	fake := &fakeLLM{role: RoleWorker, scripts: []fakeStep{{Text: "обычный"}}, index: new(int), log: &[]recordedCall{}}
	var events []AgentEvent
	if _, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		SystemPrompt: "sys",
		MaxSteps:     3,
		OnEvent:      func(e AgentEvent) { events = append(events, e) },
	}, "hi"); err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	wantTypes := []string{EventAssistantText, EventDone}
	if len(events) != len(wantTypes) {
		t.Fatalf("events = %+v", events)
	}
	for i, want := range wantTypes {
		if events[i].Type != want {
			t.Errorf("event[%d] type = %q, want %q", i, events[i].Type, want)
		}
	}
}
