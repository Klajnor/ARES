package builtin

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"ares/internal/security"
	"ares/internal/tools"
)

// ShellProcessTool возвращает инструмент shell_process — чтение логов/статуса
// фонового процесса shell_exec(background: true) и его остановка.
func ShellProcessTool() tools.Tool {
	return tools.Tool{
		Name: "shell_process",
		Description: `Read logs/status of a background process started via shell_exec(background=true) or stop it (and its process tree/group). ` +
			`Parameters: id (required process id), action: "output" (default) returns status (status: running or status: exited (exit code: N)) ` +
			`and the recent log tail (secrets masked and output truncated; reading a running or exited process log is a normal result — even after a non-zero exit code). ` +
			`"stop" terminates the process and returns its exited status (idempotent for an already finished process). ` +
			`Errors are returned only for an unknown/empty id, unknown action or unavailable background manager.`,
		Parameters: []byte(`{"type":"object","properties":{"id":{"type":"string","description":"Background process id returned by shell_exec(background=true)"},"action":{"type":"string","enum":["output","stop"],"description":"output (default) to read status and logs, or stop to terminate"}},"required":["id"]}`),
		Execute: func(ctx context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
			if tctx.BgShells == nil {
				return "", errors.New("shell_process: фоновый режим недоступен (менеджер фоновых процессов не настроен)")
			}
			id, _ := tools.StringArg(args, "id")
			if strings.TrimSpace(id) == "" {
				return "", errors.New("shell_process: требуется непустой id фонового процесса")
			}
			action, _ := tools.StringArg(args, "action")
			action = strings.TrimSpace(strings.ToLower(action))
			if action == "" {
				action = "output"
			}
			switch action {
			case "output":
				return tctx.BgShells.Output(id)
			case "stop":
				return tctx.BgShells.Stop(id)
			default:
				return "", fmt.Errorf("shell_process: неизвестный action %q (допустимы \"output\" и \"stop\")", security.Redact(action))
			}
		},
	}
}
