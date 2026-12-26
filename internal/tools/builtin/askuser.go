package builtin

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"ares/internal/tools"
)

// maxAskUserOptions — максимум вариантов ответа ask_user (лишние отбрасываются).
const maxAskUserOptions = 20

// AskUserTool возвращает ask_user: вопрос интерактивному пользователю с ожиданием ответа.
func AskUserTool() tools.Tool {
	return tools.Tool{
		Name:          "ask_user",
		Description:   `Ask the interactive user a question and wait for the answer. Optionally pass "options" (short suggested answers with an optional one-line description): the TUI shows a select dialog where the user can pick an option, edit/append to it, or type a custom answer. Available only in interactive TUI sessions; when no interactive user is available the tool returns an error — then ask the question in your final reply instead. Use for necessary clarification or approval; make the question concrete.`,
		ExecutionMode: "sequential",
		Parameters:    []byte(`{"type":"object","properties":{"question":{"type":"string","description":"Question for the user"},"options":{"type":"array","description":"Optional suggested answers the user can pick quickly (TUI shows a select dialog; the user can still type a custom answer)","items":{"type":"object","properties":{"label":{"type":"string","description":"Short answer text (returned as the answer when picked)"},"description":{"type":"string","description":"Optional one-line explanation"}},"required":["label"]}}},"required":["question"]}`),
		Execute: func(ctx context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
			question, _ := tools.StringArg(args, "question")
			question = strings.TrimSpace(question)
			if question == "" {
				return "", errors.New("ask_user: question is required")
			}
			options := askUserOptions(args["options"])
			if tctx.AskUser == nil {
				if isRu() {
					return "", errors.New("ask_user: в этом запуске нет интерактивного пользователя; задайте вопрос в финальном ответе")
				}
				return "", errors.New("ask_user: no interactive user is available in this run; ask the question in your final reply instead")
			}
			answer, err := tctx.AskUser(ctx, tools.AskUserRequest{Question: question, Options: options})
			if err != nil {
				return "", fmt.Errorf("ask_user: %w", err)
			}
			return strings.TrimSpace(answer), nil
		},
	}
}

// askUserOptions разбирает необязательные варианты ответа: label и description
// обрезаются по краям, элементы без label и не-объекты отбрасываются, лишние
// сверх maxAskUserOptions — тоже (битый вариант не должен ронять вопрос).
func askUserOptions(raw any) []tools.AskUserOption {
	list, ok := raw.([]any)
	if !ok {
		return nil
	}
	var out []tools.AskUserOption
	for _, item := range list {
		if len(out) >= maxAskUserOptions {
			break
		}
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}
		label, _ := tools.StringArg(obj, "label")
		label = strings.TrimSpace(label)
		if label == "" {
			continue
		}
		desc, _ := tools.StringArg(obj, "description")
		out = append(out, tools.AskUserOption{Label: label, Description: strings.TrimSpace(desc)})
	}
	return out
}
