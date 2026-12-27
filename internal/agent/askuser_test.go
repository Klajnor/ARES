package agent

import (
	"context"
	"strings"
	"testing"

	"ares/internal/tools"
	"ares/internal/tools/builtin"
)

func lastToolResult(log []recordedCall) string {
	for i := len(log) - 1; i >= 0; i-- {
		for _, msg := range log[i].Messages {
			if msg.Role == "tool" {
				return msg.Content
			}
		}
	}
	return ""
}

func TestAskUserCallbackPropagatesThroughRunOptions(t *testing.T) {
	t.Parallel()
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {
			{Calls: []fakeCall{{Name: "ask_user", Args: map[string]any{"question": "  Proceed?  "}}}},
			{Text: "done"},
		},
	}, 10, nil)
	var asked string
	outcome, err := h.system.Run(context.Background(), RoleOrchestrator, "go", RunOptions{
		AskUser: func(_ context.Context, req tools.AskUserRequest) (string, error) {
			asked = req.Question
			return "user says yes", nil
		},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if asked != "Proceed?" {
		t.Errorf("callback question = %q, want trimmed", asked)
	}
	if outcome.Text != "done" {
		t.Errorf("outcome.Text = %q", outcome.Text)
	}
	if got := lastToolResult(*h.log); got != "user says yes" {
		t.Errorf("tool result в следующем запросе LLM = %q, want %q", got, "user says yes")
	}
}

func TestAskUserOptionsPropagateThroughRunOptions(t *testing.T) {
	t.Parallel()
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {
			{Calls: []fakeCall{{Name: "ask_user", Args: map[string]any{
				"question": "Which?",
				"options": []any{
					map[string]any{"label": " A ", "description": " first "},
					map[string]any{"label": ""},
					map[string]any{"label": "B"},
				},
			}}}},
			{Text: "done"},
		},
	}, 10, nil)
	var got tools.AskUserRequest
	outcome, err := h.system.Run(context.Background(), RoleOrchestrator, "go", RunOptions{
		AskUser: func(_ context.Context, req tools.AskUserRequest) (string, error) {
			got = req
			return "A", nil
		},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got.Question != "Which?" {
		t.Errorf("question = %q", got.Question)
	}
	want := []tools.AskUserOption{{Label: "A", Description: "first"}, {Label: "B"}}
	if len(got.Options) != len(want) || got.Options[0] != want[0] || got.Options[1] != want[1] {
		t.Errorf("options = %+v, want %+v", got.Options, want)
	}
	if outcome.Text != "done" {
		t.Errorf("outcome.Text = %q", outcome.Text)
	}
}

func TestAskUserNilCallbackReturnsErrorToLLM(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {
			{Calls: []fakeCall{{Name: "ask_user", Args: map[string]any{"question": "Proceed?"}}}},
			{Text: "asked in final reply"},
		},
	}, 10, map[string]string{"ARES_LANG": "en"})
	outcome, err := h.system.Run(context.Background(), RoleOrchestrator, "go", RunOptions{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if outcome.Text != "asked in final reply" {
		t.Errorf("outcome.Text = %q", outcome.Text)
	}
	if got := lastToolResult(*h.log); !strings.Contains(got, "ask_user") || !strings.Contains(got, "no interactive user") {
		t.Errorf("tool error в LLM = %q", got)
	}
}

func lastToolResultForRole(log []recordedCall, role RoleName) string {
	for i := len(log) - 1; i >= 0; i-- {
		if log[i].Role != role {
			continue
		}
		for _, msg := range log[i].Messages {
			if msg.Role == "tool" {
				return msg.Content
			}
		}
	}
	return ""
}

func TestAskUserNotPropagatedToSubagent(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {delegateCall("worker", "спроси пользователя", "d"), {Text: "готово"}},
		RoleWorker: {
			{Calls: []fakeCall{{Name: "ask_user", Args: map[string]any{"question": "Q?"}}}},
			{Text: "worker готово"},
		},
	}, 10, map[string]string{"ARES_LANG": "en"})
	// Кастомная конфигурация ролей: субагент worker реально получает ask_user,
	// поэтому тест проверяет именно отсутствие проброса AskUser в субагент.
	workerCfg := h.system.Roles.Role(string(RoleWorker))
	if workerCfg == nil {
		t.Fatal("worker role missing")
	}
	workerCfg.Tools = append(append([]string(nil), workerCfg.Tools...), "ask_user")

	called := false
	outcome, err := h.system.Run(context.Background(), RoleOrchestrator, "go", RunOptions{
		AskUser: func(context.Context, tools.AskUserRequest) (string, error) {
			called = true
			return "yes", nil
		},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if called {
		t.Error("AskUser не должен вызываться из субагента")
	}
	if outcome == nil || outcome.Text != "готово" {
		t.Errorf("outcome = %+v, want parent final text", outcome)
	}
	// Субагент действительно видел инструмент ask_user.
	found := false
	for _, c := range *h.log {
		if c.Role != RoleWorker {
			continue
		}
		for _, name := range c.Tools {
			if name == "ask_user" {
				found = true
			}
		}
	}
	if !found {
		t.Error("worker должен получать ask_user в тесте (иначе проверка вакуумна)")
	}
	// Инструмент в субагенте вернул ошибку «нет интерактивного пользователя».
	got := lastToolResultForRole(*h.log, RoleWorker)
	if !strings.Contains(got, "ask_user") || !strings.Contains(got, "no interactive user") {
		t.Errorf("tool result субагента = %q, want ask_user no interactive user error", got)
	}
}

func TestDirectRunAgentUsesCtxAskUser(t *testing.T) {
	t.Parallel()
	// прямой вызов RunAgent: колбэк передаётся через RunAgentOptions.Ctx.AskUser
	var asked string
	log := &[]recordedCall{}
	index := 0
	llmStub := &fakeLLM{role: RoleOrchestrator, model: "m", index: &index, log: log, scripts: []fakeStep{
		{Calls: []fakeCall{{Name: "ask_user", Args: map[string]any{"question": "Q?"}}}},
		{Text: "ok"},
	}}
	reg := tools.NewRegistry()
	if err := reg.Register(builtin.AskUserTool()); err != nil {
		t.Fatal(err)
	}
	tctx := tools.ToolContext{Role: "orchestrator", AskUser: func(_ context.Context, req tools.AskUserRequest) (string, error) {
		asked = req.Question
		return "ctx answer", nil
	}}
	res, err := RunAgent(context.Background(), RunAgentOptions{
		Role: RoleOrchestrator, LLM: llmStub, Registry: reg, Ctx: tctx, SystemPrompt: "sys", MaxSteps: 5,
	}, "hi")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if asked != "Q?" {
		t.Errorf("callback question = %q", asked)
	}
	if res.StopReason != StopFinal {
		t.Errorf("StopReason = %v", res.StopReason)
	}
	hasResult := false
	for _, msg := range res.Messages {
		if msg.Role == "tool" && msg.Content == "ctx answer" {
			hasResult = true
		}
	}
	if !hasResult {
		t.Errorf("tool result отсутствует: %+v", res.Messages)
	}
}
