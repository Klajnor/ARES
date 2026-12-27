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
	if err != nil {
		t.Fatalf("shell_exec non-zero: %v", err)
	}
	if !strings.Contains(out, "exit code: 3") || !strings.Contains(out, "oops") {
		t.Errorf("non-zero вывод = %q", out)
	}

	if _, err := shell.Execute(context.Background(), map[string]any{"command": "  "}, tctx); err == nil {
		t.Error("пустая команда должна быть ошибкой")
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

func TestShellExecTimeout(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	tctx := defaultCtx(root)
	shell := ShellTool()
	cmd := shellTestCommand(`Start-Sleep -Seconds 5`, `sleep 5`)
	begin := time.Now()
	out, err := shell.Execute(context.Background(), map[string]any{"command": cmd, "timeout_ms": 1000.0}, tctx)
	if err != nil {
		t.Fatalf("shell_exec timeout: %v", err)
	}
	if elapsed := time.Since(begin); elapsed > 12*time.Second {
		t.Errorf("таймаут не убил процесс вовремя: %v", elapsed)
	}
	if !strings.Contains(out, "exit code: нет") || !strings.Contains(out, "таймаут") {
		t.Errorf("вывод таймаута = %q", out)
	}
}
