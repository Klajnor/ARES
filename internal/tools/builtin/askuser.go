package builtin

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"ares/internal/tools"
)

// AskUserTool возвращает ask_user: вопрос интерактивному пользователю с ожиданием ответа.
func AskUserTool() tools.Tool {
	return tools.Tool{
		Name:          "ask_user",
		Description:   `Ask the interactive user a question and wait for the answer. Available only in interactive TUI sessions; when no interactive user is available the tool returns an error — then ask the question in your final reply instead. Use for necessary clarification or approval; make the question concrete.`,
		ExecutionMode: "sequential",
		Parameters:    []byte(`{"type":"object","properties":{"question":{"type":"string","description":"Question for the user"}},"required":["question"]}`),
		Execute: func(ctx context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
			question, _ := tools.StringArg(args, "question")
			question = strings.TrimSpace(question)
			if question == "" {
				return "", errors.New("ask_user: question is required")
			}
			if tctx.AskUser == nil {
				if isRu() {
					return "", errors.New("ask_user: в этом запуске нет интерактивного пользователя; задайте вопрос в финальном ответе")
				}
				return "", errors.New("ask_user: no interactive user is available in this run; ask the question in your final reply instead")
			}
			answer, err := tctx.AskUser(ctx, question)
			if err != nil {
				return "", fmt.Errorf("ask_user: %w", err)
			}
			return strings.TrimSpace(answer), nil
		},
	}
}
