package builtin

import (
	"context"
	"fmt"
	"strings"

	"ares/internal/i18n"
	"ares/internal/tools"
	"ares/internal/trial"
)

const trialToolDescription = `Пробный запуск тестовой сборки ARES: action=status (состояние: фаза, пути, PID, из какого бинарника работает текущий процесс), build (собрать тестовый бинарник bin/ares-trial(.exe) из текущего дерева и проверить его: --version и doctor --json), start (собрать, проверить и запустить отдельным процессом в новом окне консоли; args? — аргументы, по умолчанию tui --workspace <рабочая папка>, если рабочая папка известна), rollback (остановить тестовый процесс и удалить тестовый бинарник; рабочая сборка bin/ares(.exe) не затрагивается). Тестовый бинарник и состояние (bin/ares-trial.json) лежат в bin/ (gitignored).`

const trialToolParameters = `{"type":"object","properties":{"action":{"type":"string","enum":["status","build","start","rollback"],"description":"Действие"},"args":{"type":"array","items":{"type":"string"},"description":"Аргументы запуска для start (по умолчанию tui --workspace <рабочая папка>)"}},"required":["action"]}`

func selfTrialTool() tools.Tool {
	return tools.Tool{
		Name:          "self_trial",
		Description:   trialToolDescription,
		Parameters:    []byte(trialToolParameters),
		ExecutionMode: "sequential",
		Execute: func(ctx context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
			action, _ := tools.StringArg(args, "action")
			action = strings.TrimSpace(action)
			if action == "" {
				return "", fmt.Errorf("self_trial: требуется action (доступны: status, build, start, rollback)")
			}

			switch action {
			case "status":
				return trialOutput(trial.Status(tctx.RootDir), nil)
			case "build":
				rep, err := trial.BuildWithOptions(ctx, tctx.RootDir, trial.BuildOptions{SessionID: tctx.SessionID})
				return trialOutput(rep, err)
			case "start":
				launchArgs := trialStartArgs(tools.StringSliceArg(args, "args"), tctx.WorkspaceDir)
				rep, err := trial.Start(ctx, tctx.RootDir, trial.StartOptions{Args: launchArgs, Dir: tctx.RootDir, SessionID: tctx.SessionID})
				return trialOutput(rep, err)
			case "rollback":
				rep, err := trial.Rollback(ctx, tctx.RootDir)
				return trialOutput(rep, err)
			default:
				return "", fmt.Errorf("self_trial: неизвестное действие %q (доступны: status, build, start, rollback)", action)
			}
		},
	}
}

// trialStartArgs — аргументы запуска тестового ARES: без args — ["tui"], и если
// рабочая папка известна, добавляется "--workspace <рабочая папка>". Явно
// переданные аргументы не изменяются.
func trialStartArgs(args []string, workspaceDir string) []string {
	out := make([]string, 0, len(args))
	for _, a := range args {
		if s := strings.TrimSpace(a); s != "" {
			out = append(out, a)
		}
	}
	if len(out) == 0 {
		out = []string{"tui"}
		if ws := strings.TrimSpace(workspaceDir); ws != "" {
			out = append(out, "--workspace", workspaceDir)
		}
	}
	return out
}

// trialOutput превращает отчёт и ошибку в результат тула: при ошибке возвращается
// локализованный отчёт вместе с текстом ошибки (чтобы агент видел и фазу/проверки, и причину).
func trialOutput(rep trial.Report, err error) (string, error) {
	text := trial.Format(rep, i18n.Lang())
	if err != nil {
		if strings.TrimSpace(text) == "" {
			return "", err
		}
		return "", fmt.Errorf("%s\n%v", strings.TrimRight(text, "\n"), err)
	}
	return text, nil
}
