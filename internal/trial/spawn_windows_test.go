//go:build windows

package trial

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"ares/internal/selfupdate"
)

// envTrialSpawnHelper — переменная окружения helper-процесса: путь к файлу
// результата проверки консольных хендлов.
const envTrialSpawnHelper = "ARES_TRIAL_SPAWN_HELPER"

// TestTrialSpawnHelperProcess — helper для TestSpawnDetachedProcessNewConsole.
// Запускается через spawnDetachedProcess с -test.run=^TestTrialSpawnHelperProcess$
// в новой консоли и проверяет, что stdin/stdout — настоящие консольные хендлы
// (а не NUL/пайп, как при os/exec с nil stdio). Результат пишется в файл
// (stdout helper-процесса принадлежит новой консоли и родителю не виден).
func TestTrialSpawnHelperProcess(t *testing.T) {
	out := os.Getenv(envTrialSpawnHelper)
	if out == "" {
		t.Skip("helper-процесс: запускается только через spawnDetachedProcess")
	}
	var inMode, outMode uint32
	inErr := syscall.GetConsoleMode(syscall.Stdin, &inMode)
	outErr := syscall.GetConsoleMode(syscall.Handle(os.Stdout.Fd()), &outMode)
	text := fmt.Sprintf("stdin_console=%v stdin_mode=0x%x stdin_err=%v\nstdout_console=%v stdout_mode=0x%x stdout_err=%v\n",
		inErr == nil, inMode, inErr, outErr == nil, outMode, outErr)
	tmp := out + ".tmp"
	_ = os.WriteFile(tmp, []byte(text), 0o644)
	_ = os.Rename(tmp, out)
	// Без os.Exit(0) запустились бы остальные тесты пакета.
	os.Exit(0)
}

// TestSpawnDetachedProcessNewConsole: дочерний процесс, запущенный
// spawnDetachedProcess, получает std-хендлы НОВОЙ консоли (CREATE_NEW_CONSOLE
// без STARTF_USESTDHANDLES) — иначе TUI тестовой сборки уходит в line-режим,
// сразу получает EOF и выходит (авто-откат trial start).
func TestSpawnDetachedProcessNewConsole(t *testing.T) {
	dir := t.TempDir()
	result := filepath.Join(dir, "console.txt")
	t.Setenv(envTrialSpawnHelper, result)

	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	pid, err := spawnDetachedProcess(exe, []string{"-test.run=^TestTrialSpawnHelperProcess$"}, os.TempDir())
	if err != nil {
		t.Fatalf("spawnDetachedProcess: %v", err)
	}
	t.Cleanup(func() { _ = selfupdate.KillPID(pid) })
	if !selfupdate.ProcessAlive(pid) {
		t.Fatalf("процесс pid %d не найден сразу после spawnDetachedProcess", pid)
	}

	deadline := time.Now().Add(10 * time.Second)
	var text string
	for {
		if b, rerr := os.ReadFile(result); rerr == nil && len(b) > 0 {
			text = string(b)
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("helper-процесс (pid %d) не записал результат за 10 c: std-хендлы новой консоли не переданы", pid)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(text, "stdin_console=true") || !strings.Contains(text, "stdout_console=true") {
		t.Fatalf("stdin/stdout дочернего процесса не консольные (ожидался интерактивный TUI):\n%s", text)
	}
}

// TestSpawnDetachedProcessMissingBinary: несуществующий бинарник → ошибка.
func TestSpawnDetachedProcessMissingBinary(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "ares-trial-missing.exe")
	pid, err := spawnDetachedProcess(missing, []string{"tui"}, "")
	if err == nil {
		_ = selfupdate.KillPID(pid)
		t.Fatal("spawnDetachedProcess с несуществующим путём вернул nil-ошибку")
	}
	if pid != 0 {
		t.Fatalf("pid = %d, ожидалось 0 при ошибке", pid)
	}
}

// TestBuildCommandLine: командная строка собирается из path и экранированных
// аргументов (пустой args — только path).
func TestBuildCommandLine(t *testing.T) {
	path := `C:\dir with space\ares-trial.exe`
	if got, want := buildCommandLine(path, nil), syscall.EscapeArg(path); got != want {
		t.Fatalf("buildCommandLine(path, nil) = %q, ожидалось %q", got, want)
	}
	args := []string{"tui", "--workspace", `C:\work space\dir`}
	want := syscall.EscapeArg(path)
	for _, a := range args {
		want += " " + syscall.EscapeArg(a)
	}
	if got := buildCommandLine(path, args); got != want {
		t.Fatalf("buildCommandLine(path, args) = %q, ожидалось %q", got, want)
	}
}
