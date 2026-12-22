package builtin

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"

	"ares/internal/fsutil"
	"ares/internal/security"
	"ares/internal/selfupdate"
	"ares/internal/tools"
)

const (
	defaultShellTimeoutMs = 60_000
	maxShellTimeoutMs     = 600_000
	maxShellOutput        = 8000
)

// ShellTool возвращает инструмент shell_exec.
func ShellTool() tools.Tool {
	return tools.Tool{
		Name:        "shell_exec",
		Description: `Выполнить команду оболочки в корне ARES (Windows: powershell -NoProfile -NonInteractive -Command; иначе sh -c). Возвращает код выхода и вывод (усечённо, секреты замаскированы).`,
		Parameters:  []byte(`{"type":"object","properties":{"command":{"type":"string","description":"Команда"},"cwd":{"type":"string","description":"Рабочий каталог относительно корня ARES (по умолчанию корень)"},"timeout_ms":{"type":"integer","description":"Таймаут в мс (по умолчанию 60000, максимум 600000)"}},"required":["command"]}`),
		Execute: func(ctx context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
			command, _ := tools.StringArg(args, "command")
			if strings.TrimSpace(command) == "" {
				return "", errors.New("shell_exec: требуется command")
			}
			// ResolveInsideRoot проверяет и реальный путь: cwd через symlink/junction наружу запрещён.
			cwd := tctx.RootDir
			if rawCwd, ok := tools.StringArg(args, "cwd"); ok && strings.TrimSpace(rawCwd) != "" {
				resolved, err := ResolveInsideRoot(tctx.RootDir, rawCwd)
				if err != nil {
					return "", err
				}
				cwd = resolved.Abs
			}
			timeoutMs := defaultShellTimeoutMs
			if v, ok := tools.IntArg(args, "timeout_ms"); ok {
				timeoutMs = v
			}
			if timeoutMs < 1000 {
				timeoutMs = 1000
			}
			if timeoutMs > maxShellTimeoutMs {
				timeoutMs = maxShellTimeoutMs
			}
			timeout := time.Duration(timeoutMs) * time.Millisecond

			shell := "sh"
			shellArgs := []string{"-c", command}
			if runtime.GOOS == "windows" {
				shell = "powershell"
				// PowerShell 5.1 иначе отдаёт вывод в OEM-кодировке и кириллица превращается в мусор.
				shellArgs = []string{"-NoProfile", "-NonInteractive", "-Command", "[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; " + command}
			}
			res, err := selfupdate.RunProcess(ctx, shell, shellArgs, cwd, timeout)
			output := strings.TrimSpace(res.Stdout + res.Stderr)
			if err == nil {
				if output == "" {
					output = "(нет вывода)"
				}
				return fsutil.Truncate(security.Redact(fmt.Sprintf("exit code: 0\n%s", output)), maxShellOutput), nil
			}
			codeText := "нет (таймаут или ошибка запуска)"
			var exitErr *selfupdate.ExitError
			if errors.As(err, &exitErr) {
				codeText = fmt.Sprintf("%d", exitErr.Code)
			}
			if output == "" {
				output = err.Error()
			}
			return fsutil.Truncate(security.Redact(fmt.Sprintf("exit code: %s\n%s", codeText, output)), maxShellOutput), nil
		},
	}
}
