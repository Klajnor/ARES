package builtin

import (
	"context"
	"errors"
	"fmt"
	"os"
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
	maxShellOutput        = 30000
)

// shellCommandArgs собирает команду и аргументы shell для текущей ОС.
func shellCommandArgs(command string) (string, []string) {
	if runtime.GOOS == "windows" {
		// PowerShell 5.1 иначе отдаёт вывод в OEM-кодировке (кириллица превращается в мусор)
		// и печатает прогресс-бары (CLIXML/ANSI полосы); отключаем прогресс и задаём UTF-8.
		return "powershell", []string{"-NoProfile", "-NonInteractive", "-Command", "[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; $ProgressPreference='SilentlyContinue'; " + command}
	}
	return "sh", []string{"-c", command}
}

// resolveShellCwd разрешает cwd для shell_exec (обычного и фонового режима):
// по умолчанию — workspace по умолчанию, иначе корень ARES; переданный cwd
// разрешён внутри любого workspace-корня (WorkspaceDirs/WorkspaceDir) ИЛИ внутри
// корня ARES; guard'ы проверяют и реальный путь (symlink/junction наружу запрещён).
func resolveShellCwd(tctx tools.ToolContext, rawCwd string) (string, error) {
	cwd := workspaceDir(tctx)
	if strings.TrimSpace(rawCwd) == "" {
		return cwd, nil
	}
	roots := append(workspaceAllowedRoots(tctx), tctx.RootDir)
	candidates := make([]ResolvedPath, 0, len(roots))
	var firstErr error
	for _, root := range roots {
		resolved, err := ResolveInsideRoot(root, rawCwd)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		candidates = append(candidates, resolved)
	}
	if len(candidates) == 0 {
		return "", firstErr
	}
	for _, candidate := range candidates {
		if info, statErr := os.Stat(candidate.Abs); statErr == nil && info.IsDir() {
			return candidate.Abs, nil
		}
	}
	return "", fmt.Errorf("shell_exec: cwd %q не найден или не является каталогом", rawCwd)
}

// ShellTool возвращает инструмент shell_exec.
func ShellTool() tools.Tool {
	return tools.Tool{
		Name:        "shell_exec",
		Description: `Run a shell command (Windows: powershell -NoProfile -NonInteractive -Command; otherwise sh -c). Default working directory: the task workspace (or the ARES root when no workspace is set); cwd must exist and be inside any session workspace or the ARES root. Returns the exit code and output (truncated, secrets redacted); a non-zero exit code or timeout (error states timeout_ms) is returned as a tool error. With background: true, starts the command in the background without waiting and returns a process id (timeout_ms is ignored for background runs); use shell_process to read its output or stop it. Background processes are stopped when ARES exits.`,
		Parameters:  []byte(`{"type":"object","properties":{"command":{"type":"string","description":"Command to run"},"cwd":{"type":"string","description":"Working directory relative to a session workspace or ARES root (default: default workspace, else ARES root); must exist and be inside a session workspace or ARES root"},"timeout_ms":{"type":"integer","description":"Timeout in ms (default 60000, max 600000)"},"background":{"type":"boolean","description":"Run command in background without waiting and return a process id (default false; timeout_ms is ignored)"}},"required":["command"]}`),
		Execute: func(ctx context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
			command, _ := tools.StringArg(args, "command")
			if strings.TrimSpace(command) == "" {
				return "", errors.New("shell_exec: требуется command")
			}
			// Те же проверки command/cwd, что и для обычного режима (общий хелпер).
			rawCwd, _ := tools.StringArg(args, "cwd")
			cwd, err := resolveShellCwd(tctx, rawCwd)
			if err != nil {
				return "", err
			}
			if bg, _ := args["background"].(bool); bg {
				// Отменённый контекст хода не запускает фоновый процесс.
				if err := ctx.Err(); err != nil {
					return "", err
				}
				if tctx.BgShells == nil {
					return "", errors.New("shell_exec: фоновый режим недоступен (менеджер фоновых процессов не настроен)")
				}
				shell, shellArgs := shellCommandArgs(command)
				id, serr := tctx.BgShells.Start(ctx, shell, shellArgs, cwd)
				if serr != nil {
					return "", serr
				}
				return fmt.Sprintf("background process started (id: %s)\nUse shell_process with action \"output\" (or default) to read logs and \"stop\" to terminate it. timeout_ms does not apply to background processes.", id), nil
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

			shell, shellArgs := shellCommandArgs(command)
			res, err := selfupdate.RunProcess(ctx, shell, shellArgs, cwd, timeout)
			output := strings.TrimSpace(res.Stdout + res.Stderr)
			if err == nil {
				if output == "" {
					output = "(нет вывода)"
				}
				s := fmt.Sprintf("exit code: 0\n%s", output)
				return fsutil.Truncate(security.Redact(security.MaskURLs(s)), maxShellOutput), nil
			}
			codeText := "нет (таймаут или ошибка запуска)"
			var exitErr *selfupdate.ExitError
			if errors.As(err, &exitErr) {
				codeText = fmt.Sprintf("%d", exitErr.Code)
			}
			if output == "" {
				output = err.Error()
			}
			prefix := fmt.Sprintf("exit code: %s\n", codeText)
			switch {
			case errors.Is(err, selfupdate.ErrTimeout) || res.TimedOut:
				// Таймаут виден модели явно, с значением timeout_ms (пометка идёт в начале,
				// чтобы fsutil.Truncate не отрезал её).
				prefix = fmt.Sprintf("таймаут выполнения команды: превышен timeout_ms=%d мс (команда остановлена; увеличьте timeout_ms — максимум %d — или разбейте задачу на шаги)\nexit code: %s\n", timeoutMs, maxShellTimeoutMs, codeText)
			case ctx.Err() != nil && errors.Is(ctx.Err(), context.Canceled):
				prefix = fmt.Sprintf("выполнение прервано (отменено)\nexit code: %s\n", codeText)
			}
			s := prefix + output
			s = fsutil.Truncate(security.Redact(security.MaskURLs(s)), maxShellOutput)
			return "", errors.New(s)
		},
	}
}
