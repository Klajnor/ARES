package tui

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"

	"ares/internal/fsutil"
	"ares/internal/i18n"
	"ares/internal/security"
	"ares/internal/selfupdate"
)

const (
	shellBangTimeout   = 60 * time.Second
	shellBangMaxOutput = 8000
)

// runShellCommand выполняет !команду той же оболочкой, что и shell_exec,
// и возвращает неформатированный вывод и ошибку процесса.
func runShellCommand(ctx context.Context, command, cwd string) (string, error) {
	shell := "sh"
	args := []string{"-c", command}
	if runtime.GOOS == "windows" {
		shell = "powershell"
		// PowerShell 5.1 иначе отдаёт вывод в OEM-кодировке и кириллица превращается в мусор.
		args = []string{"-NoProfile", "-NonInteractive", "-Command", "[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; " + command}
	}
	res, err := selfupdate.RunProcess(ctx, shell, args, cwd, shellBangTimeout)
	return strings.TrimSpace(res.Stdout + res.Stderr), err
}

// formatShellResult форматирует результат !команды: при успехе — вывод (или
// локализованная пометка о пустом выводе), при ошибке — строка кода выхода и
// вывод (или текст ошибки). Секреты скрываются, вывод усекается.
func formatShellResult(output string, err error, lang string) string {
	output = strings.TrimSpace(output)
	if err == nil {
		if output == "" {
			output = i18n.T(lang, "tui.shell.empty")
		}
		return fsutil.TruncateLang(security.Redact(output), shellBangMaxOutput, lang)
	}
	codeText := i18n.T(lang, "tui.shell.noExitCode")
	var exitErr *selfupdate.ExitError
	if errors.As(err, &exitErr) {
		codeText = fmt.Sprintf("%d", exitErr.Code)
		// err.Error() всегда русский — без вывода достаточно строки кода выхода.
		if output == "" {
			return fsutil.TruncateLang(security.Redact(i18n.T(lang, "tui.shell.exitCode", codeText)), shellBangMaxOutput, lang)
		}
	} else if errors.Is(err, context.Canceled) {
		if output == "" {
			output = i18n.T(lang, "tui.shell.canceled")
		}
	} else if output == "" {
		output = err.Error()
	}
	text := i18n.T(lang, "tui.shell.exitCode", codeText) + "\n" + output
	return fsutil.TruncateLang(security.Redact(text), shellBangMaxOutput, lang)
}

// shellWorkingDir — каталог выполнения !команды: workspace по умолчанию,
// иначе корень ARES.
func shellWorkingDir(workspace, rootDir string) string {
	if ws := strings.TrimSpace(workspace); ws != "" {
		return ws
	}
	return strings.TrimSpace(rootDir)
}

// shellCwd возвращает каталог выполнения !команды в полноэкранном TUI.
func (a *fsApp) shellCwd() string {
	if a.rt == nil {
		return ""
	}
	return shellWorkingDir(a.rt.Workspace, a.rt.RootDir)
}

// shellRunnerFor возвращает инъектированный runner или настоящий runShellCommand.
func (a *fsApp) shellRunnerFor() func(ctx context.Context, command, cwd string) (string, error) {
	if a.shellRunner != nil {
		return a.shellRunner
	}
	return runShellCommand
}
