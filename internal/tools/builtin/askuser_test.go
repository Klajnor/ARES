package builtin

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"ares/internal/tools"
)

func TestAskUserToolSchemaAndMode(t *testing.T) {
	t.Parallel()
	tool := findTool(t, []tools.Tool{AskUserTool()}, "ask_user")
	if tool.ExecutionMode != "sequential" {
		t.Errorf("ExecutionMode = %q, want sequential", tool.ExecutionMode)
	}
	if strings.TrimSpace(tool.Description) == "" || !strings.Contains(tool.Description, "options") {
		t.Error("Description должен быть непустым и упоминать options")
	}
	var schema struct {
		Type       string `json:"type"`
		Properties map[string]struct {
			Type        string   `json:"type"`
			Description string   `json:"description"`
			Enum        []string `json:"enum"`
			Items       struct {
				Type       string `json:"type"`
				Properties map[string]struct {
					Type string `json:"type"`
				} `json:"properties"`
				Required []string `json:"required"`
			} `json:"items"`
		} `json:"properties"`
		Required []string `json:"required"`
	}
	if err := json.Unmarshal(tool.Parameters, &schema); err != nil {
		t.Fatalf("schema JSON: %v", err)
	}
	if schema.Type != "object" || len(schema.Properties) != 2 {
		t.Fatalf("schema = %+v", schema)
	}
	q, ok := schema.Properties["question"]
	if !ok || q.Type != "string" || q.Enum != nil {
		t.Errorf("question property = %+v", q)
	}
	opts, ok := schema.Properties["options"]
	if !ok || opts.Type != "array" || opts.Items.Type != "object" {
		t.Errorf("options property = %+v", opts)
	}
	if len(opts.Items.Properties) != 2 || len(opts.Items.Required) != 1 || opts.Items.Required[0] != "label" {
		t.Errorf("options items = %+v", opts.Items)
	}
	if len(schema.Required) != 1 || schema.Required[0] != "question" {
		t.Errorf("required = %v, want [question]", schema.Required)
	}
}

func TestAskUserToolNoInteractiveUser(t *testing.T) {
	tool := findTool(t, []tools.Tool{AskUserTool()}, "ask_user")

	t.Setenv("ARES_LANG", "")
	_, err := tool.Execute(context.Background(), map[string]any{"question": "Continue?"}, tools.ToolContext{})
	if err == nil || !strings.Contains(err.Error(), "no interactive user") || !strings.Contains(err.Error(), "final reply") {
		t.Errorf("EN nil callback error = %v", err)
	}

	t.Setenv("ARES_LANG", "ru")
	_, err = tool.Execute(context.Background(), map[string]any{"question": "Продолжить?"}, tools.ToolContext{})
	if err == nil || !strings.Contains(err.Error(), "нет интерактивного пользователя") {
		t.Errorf("RU nil callback error = %v", err)
	}
	t.Setenv("ARES_LANG", "")
}

func TestAskUserToolEmptyQuestion(t *testing.T) {
	t.Parallel()
	tool := findTool(t, []tools.Tool{AskUserTool()}, "ask_user")
	called := false
	ctx := tools.ToolContext{AskUser: func(context.Context, tools.AskUserRequest) (string, error) {
		called = true
		return "yes", nil
	}}
	for _, args := range []map[string]any{{}, {"question": ""}, {"question": "   \t\n"}, {"question": 42.0}} {
		if _, err := tool.Execute(context.Background(), args, ctx); err == nil || !strings.Contains(err.Error(), "question is required") {
			t.Errorf("args %v: err = %v", args, err)
		}
	}
	if called {
		t.Error("колбэк не должен вызываться при пустом вопросе")
	}
}

func TestAskUserToolCallbackAnswer(t *testing.T) {
	t.Parallel()
	tool := findTool(t, []tools.Tool{AskUserTool()}, "ask_user")
	var got tools.AskUserRequest
	ctx := tools.ToolContext{AskUser: func(_ context.Context, req tools.AskUserRequest) (string, error) {
		got = req
		return "  yes — use option B \n", nil
	}}
	out, err := tool.Execute(context.Background(), map[string]any{"question": "  Use option B?  "}, ctx)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got.Question != "Use option B?" {
		t.Errorf("колбэк получил вопрос %q, want trimmed", got.Question)
	}
	if len(got.Options) != 0 {
		t.Errorf("без options в аргументах Options = %+v, want nil", got.Options)
	}
	if out != "yes — use option B" {
		t.Errorf("ответ = %q", out)
	}
}

func TestAskUserToolOptions(t *testing.T) {
	t.Parallel()
	tool := findTool(t, []tools.Tool{AskUserTool()}, "ask_user")
	var got tools.AskUserRequest
	ctx := tools.ToolContext{AskUser: func(_ context.Context, req tools.AskUserRequest) (string, error) {
		got = req
		return " B ", nil
	}}
	args := map[string]any{
		"question": "Which?",
		"options": []any{
			map[string]any{"label": "  A  ", "description": "  first  "},
			map[string]any{"label": "   "}, // пустой label — отбрасывается
			"not an object",                // не объект — отбрасывается
			map[string]any{"label": 42.0},  // не строка — отбрасывается
			map[string]any{"label": "B"},   // без description
			map[string]any{"label": "C", "description": 7.0},
		},
	}
	out, err := tool.Execute(context.Background(), args, ctx)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	want := []tools.AskUserOption{
		{Label: "A", Description: "first"},
		{Label: "B"},
		{Label: "C"},
	}
	if len(got.Options) != len(want) {
		t.Fatalf("Options = %+v, want %+v", got.Options, want)
	}
	for i := range want {
		if got.Options[i] != want[i] {
			t.Errorf("Options[%d] = %+v, want %+v", i, got.Options[i], want[i])
		}
	}
	if out != "B" {
		t.Errorf("ответ = %q, want trimmed label", out)
	}

	// Не-массив options — как отсутствие options; лишние сверх лимита отбрасываются.
	many := make([]any, 0, maxAskUserOptions+5)
	for i := 0; i < maxAskUserOptions+5; i++ {
		many = append(many, map[string]any{"label": "x"})
	}
	args["options"] = many
	if _, err := tool.Execute(context.Background(), args, ctx); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if len(got.Options) != maxAskUserOptions {
		t.Errorf("Options cap = %d, want %d", len(got.Options), maxAskUserOptions)
	}
	args["options"] = "oops"
	if _, err := tool.Execute(context.Background(), args, ctx); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if len(got.Options) != 0 {
		t.Errorf("не-массив options дал %d вариантов, want 0", len(got.Options))
	}
}

func TestAskUserToolCallbackErrorAndCancellation(t *testing.T) {
	t.Parallel()
	tool := findTool(t, []tools.Tool{AskUserTool()}, "ask_user")
	ctx := tools.ToolContext{AskUser: func(context.Context, tools.AskUserRequest) (string, error) {
		return "", errors.New("ui closed")
	}}
	if _, err := tool.Execute(context.Background(), map[string]any{"question": "Q?"}, ctx); err == nil || !strings.Contains(err.Error(), "ask_user: ui closed") {
		t.Errorf("callback error = %v", err)
	}

	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel()
	ctx = tools.ToolContext{AskUser: func(ctx context.Context, _ tools.AskUserRequest) (string, error) {
		return "", ctx.Err()
	}}
	if _, err := tool.Execute(cancelCtx, map[string]any{"question": "Q?"}, ctx); err == nil || !strings.Contains(err.Error(), "ask_user:") || !strings.Contains(err.Error(), "context canceled") {
		t.Errorf("ctx cancellation error = %v", err)
	}
}
