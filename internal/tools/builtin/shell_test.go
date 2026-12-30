package builtin

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func shellTestCommand(windowsCmd, unixCmd string) string {
	if runtime.GOOS == "windows" {
		return windowsCmd
	}
	return unixCmd
}

func TestShellExecBasicsAndRedact(t *testing.T) {
	root := t.TempDir()
	tctx := defaultCtx(root)
	shell := ShellTool()
	t.Setenv("ARES_WORKER_API_KEY", "sk-shell-secret-999")

	cmd := shellTestCommand(
		`Write-Output 'hello'; Write-Output $env:ARES_WORKER_API_KEY`,
		`echo hello; printf '%s\n' "$ARES_WORKER_API_KEY"`,
	)
	out, err := shell.Execute(context.Background(), map[string]any{"command": cmd}, tctx)
	if err != nil {
		t.Fatalf("shell_exec: %v", err)
	}
	if !strings.Contains(out, "exit code: 0") || !strings.Contains(out, "hello") {
		t.Errorf("вывод = %q", out)
	}
	if strings.Contains(out, "sk-shell-secret-999") || !strings.Contains(out, "***") {
		t.Errorf("секрет не замаскирован: %q", out)
	}

	cmd = shellTestCommand(`Write-Output 'oops'; exit 3`, `echo oops; exit 3`)
	out, err = shell.Execute(context.Background(), map[string]any{"command": cmd}, tctx)
	if err == nil {
		t.Fatal("ненулевой exit code должен возвращать ошибку инструмента")
	}
	if out != "" {
		t.Errorf("при ошибке текст должен быть в err, а не в результате: %q", out)
	}
	if !strings.Contains(err.Error(), "exit code: 3") || !strings.Contains(err.Error(), "oops") {
		t.Errorf("non-zero ошибка = %q", err.Error())
	}

	if _, err := shell.Execute(context.Background(), map[string]any{"command": "  "}, tctx); err == nil {
		t.Error("пустая команда должна быть ошибкой")
	}
}

func TestShellExecMasksURLs(t *testing.T) {
	root := t.TempDir()
	tctx := defaultCtx(root)
	shell := ShellTool()
	cmd := shellTestCommand(
		`Write-Output 'https://user:secret-token@host/repo'`,
		`echo 'https://user:secret-token@host/repo'`,
	)
	out, err := shell.Execute(context.Background(), map[string]any{"command": cmd}, tctx)
	if err != nil {
		t.Fatalf("shell_exec: %v", err)
	}
	if strings.Contains(out, "secret-token") || !strings.Contains(out, "https://***@host/repo") {
		t.Errorf("URL credentials не замаскированы: %q", out)
	}
}

func TestShellExecMasksQuerySecrets(t *testing.T) {
	root := t.TempDir()
	tctx := defaultCtx(root)
	shell := ShellTool()

	// Успешная команда: секрет в query-параметре маскируется (MaskURLSecrets).
	cmd := shellTestCommand(
		`Write-Output 'https://api.example.com/v1?api_key=querysecret123&x=1'`,
		`echo 'https://api.example.com/v1?api_key=querysecret123&x=1'`,
	)
	out, err := shell.Execute(context.Background(), map[string]any{"command": cmd}, tctx)
	if err != nil {
		t.Fatalf("shell_exec: %v", err)
	}
	if strings.Contains(out, "querysecret123") {
		t.Errorf("query-секрет не замаскирован: %q", out)
	}
	if !strings.Contains(out, "api_key=***") || !strings.Contains(out, "x=1") {
		t.Errorf("ожидались api_key=*** и x=1: %q", out)
	}

	// Падающая команда: секрет в тексте ошибки (exit 3 + URL с ?token=...) тоже маскируется.
	cmd = shellTestCommand(
		`Write-Output 'https://api.example.com/v1?token=exitsecret456'; exit 3`,
		`echo 'https://api.example.com/v1?token=exitsecret456'; exit 3`,
	)
	out, err = shell.Execute(context.Background(), map[string]any{"command": cmd}, tctx)
	if err == nil {
		t.Fatal("ненулевой exit code должен возвращать ошибку инструмента")
	}
	if strings.Contains(err.Error(), "exitsecret456") {
		t.Errorf("query-секрет в ошибке не замаскирован: %q", err.Error())
	}
	if !strings.Contains(err.Error(), "token=***") {
		t.Errorf("ожидался token=*** в ошибке: %q", err.Error())
	}
	if out != "" {
		t.Errorf("при ошибке текст должен быть в err, а не в результате: %q", out)
	}
}

func TestShellExecCwdGuard(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	outside := t.TempDir()
	tctx := defaultCtx(root)
	shell := ShellTool()
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	makeJunction(t, outside, filepath.Join(root, "link"))

	if _, err := shell.Execute(context.Background(), map[string]any{"command": "echo hi", "cwd": "link"}, tctx); err == nil || !strings.Contains(err.Error(), "выходит за пределы") {
		t.Errorf("cwd через junction наружу должен быть запрещён: %v", err)
	}
	if _, err := shell.Execute(context.Background(), map[string]any{"command": "echo hi", "cwd": "../"}, tctx); err == nil {
		t.Error("cwd вне корня должен быть запрещён")
	}

	cmd := shellTestCommand(`(Get-Location).Path`, `pwd`)
	out, err := shell.Execute(context.Background(), map[string]any{"command": cmd, "cwd": "sub"}, tctx)
	if err != nil {
		t.Fatalf("shell_exec cwd=sub: %v", err)
	}
	if !strings.Contains(strings.ToLower(out), "sub") || !strings.Contains(out, "exit code: 0") {
		t.Errorf("cwd не применён: %q", out)
	}
}

func TestShellCommandArgs(t *testing.T) {
	shell, args := shellCommandArgs("echo hi")
	if runtime.GOOS == "windows" {
		if shell != "powershell" || len(args) != 4 || args[0] != "-NoProfile" || args[1] != "-NonInteractive" || args[2] != "-Command" {
			t.Fatalf("windows shell args = %q %v", shell, args)
		}
		last := args[3]
		if !strings.Contains(last, "[Console]::OutputEncoding = [System.Text.Encoding]::UTF8;") {
			t.Errorf("нет настройки OutputEncoding: %q", last)
		}
		if !strings.Contains(last, "$ProgressPreference='SilentlyContinue';") {
			t.Errorf("нет отключения прогресс-баров PowerShell: %q", last)
		}
		if !strings.HasSuffix(last, "echo hi") {
			t.Errorf("команда не в конце аргумента: %q", last)
		}
		return
	}
	if shell != "sh" || len(args) != 2 || args[0] != "-c" || args[1] != "echo hi" {
		t.Errorf("unix shell args = %q %v", shell, args)
	}
}

func TestShellExecTimeoutWithOutput(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	tctx := defaultCtx(root)
	shell := ShellTool()
	cmd := shellTestCommand(
		`[Console]::Out.WriteLine('started'); Start-Sleep -Seconds 5`,
		`echo started; sleep 5`,
	)
	begin := time.Now()
	out, err := shell.Execute(context.Background(), map[string]any{"command": cmd, "timeout_ms": 1000.0}, tctx)
	if err == nil {
		t.Fatal("таймаут должен возвращать ошибку инструмента")
	}
	if out != "" {
		t.Errorf("при таймауте результат должен быть пуст: %q", out)
	}
	if elapsed := time.Since(begin); elapsed > 12*time.Second {
		t.Errorf("таймаут не убил процесс вовремя: %v", elapsed)
	}
	msg := err.Error()
	for _, want := range []string{"таймаут", "1000", "started", "exit code:"} {
		if !strings.Contains(msg, want) {
			t.Errorf("ошибка таймаута без %q: %q", want, msg)
		}
	}
}

func TestShellExecOutputLimitKeepsHeadAndTail(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	tctx := defaultCtx(root)
	shell := ShellTool()
	cmd := shellTestCommand(
		`[Console]::Out.Write('BEGIN_HEAD_MARK'); [Console]::Out.Write(('x' * 40000)); [Console]::Out.Write('END_TAIL_MARK')`,
		`printf 'BEGIN_HEAD_MARK'; yes x | head -c 40000; printf 'END_TAIL_MARK'`,
	)
	out, err := shell.Execute(context.Background(), map[string]any{"command": cmd}, tctx)
	if err != nil {
		t.Fatalf("shell_exec вывода: %v", err)
	}
	if !strings.Contains(out, "exit code: 0") || !strings.Contains(out, "BEGIN_HEAD_MARK") || !strings.Contains(out, "END_TAIL_MARK") {
		t.Errorf("лимит вывода потерял начало/конец: %.200q ... %.200q", out[:minInt(len(out), 200)], out[maxInt(0, len(out)-200):])
	}
	if n := len([]rune(out)); n > maxShellOutput+200 {
		t.Errorf("вывод не ограничен: %d рун > %d+200", n, maxShellOutput)
	}
	if maxShellOutput != 30000 {
		t.Errorf("maxShellOutput = %d, want 30000", maxShellOutput)
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func TestShellExecTimeout(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	tctx := defaultCtx(root)
	shell := ShellTool()
	cmd := shellTestCommand(`Start-Sleep -Seconds 5`, `sleep 5`)
	begin := time.Now()
	out, err := shell.Execute(context.Background(), map[string]any{"command": cmd, "timeout_ms": 1000.0}, tctx)
	if err == nil {
		t.Fatal("таймаут должен возвращать ошибку инструмента")
	}
	if elapsed := time.Since(begin); elapsed > 12*time.Second {
		t.Errorf("таймаут не убил процесс вовремя: %v", elapsed)
	}
	if !strings.Contains(err.Error(), "exit code: нет") || !strings.Contains(err.Error(), "таймаут") {
		t.Errorf("ошибка таймаута = %q (out=%q)", err.Error(), out)
	}
}
