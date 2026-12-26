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
	tool := findTool(t, []tools.Tool{AskUserTool()}, "ask_user")
	if tool.ExecutionMode != "sequential" {
		t.Errorf("ExecutionMode = %q, want sequential", tool.ExecutionMode)
	}
	if strings.TrimSpace(tool.Description) == "" {
		t.Error("Description не должен быть пустым")
	}
	var schema struct {
		Type       string `json:"type"`
		Properties map[string]struct {
			Type        string   `json:"type"`
			Description string   `json:"description"`
			Enum        []string `json:"enum"`
		} `json:"properties"`
		Required []string `json:"required"`
	}
	if err := json.Unmarshal(tool.Parameters, &schema); err != nil {
		t.Fatalf("schema JSON: %v", err)
	}
	if schema.Type != "object" || len(schema.Properties) != 1 {
		t.Fatalf("schema = %+v", schema)
	}
	q, ok := schema.Properties["question"]
	if !ok || q.Type != "string" || q.Enum != nil {
		t.Errorf("question property = %+v", q)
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
	tool := findTool(t, []tools.Tool{AskUserTool()}, "ask_user")
	called := false
	ctx := tools.ToolContext{AskUser: func(context.Context, string) (string, error) {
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
	tool := findTool(t, []tools.Tool{AskUserTool()}, "ask_user")
	var gotQuestion string
	ctx := tools.ToolContext{AskUser: func(_ context.Context, question string) (string, error) {
		gotQuestion = question
		return "  yes — use option B \n", nil
	}}
	out, err := tool.Execute(context.Background(), map[string]any{"question": "  Use option B?  "}, ctx)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if gotQuestion != "Use option B?" {
		t.Errorf("колбэк получил вопрос %q, want trimmed", gotQuestion)
	}
	if out != "yes — use option B" {
		t.Errorf("ответ = %q", out)
	}
}

func TestAskUserToolCallbackErrorAndCancellation(t *testing.T) {
	tool := findTool(t, []tools.Tool{AskUserTool()}, "ask_user")
	ctx := tools.ToolContext{AskUser: func(context.Context, string) (string, error) {
		return "", errors.New("ui closed")
	}}
	if _, err := tool.Execute(context.Background(), map[string]any{"question": "Q?"}, ctx); err == nil || !strings.Contains(err.Error(), "ask_user: ui closed") {
		t.Errorf("callback error = %v", err)
	}

	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel()
	ctx = tools.ToolContext{AskUser: func(ctx context.Context, _ string) (string, error) {
		return "", ctx.Err()
	}}
	if _, err := tool.Execute(cancelCtx, map[string]any{"question": "Q?"}, ctx); err == nil || !strings.Contains(err.Error(), "ask_user:") || !strings.Contains(err.Error(), "context canceled") {
		t.Errorf("ctx cancellation error = %v", err)
	}
}
