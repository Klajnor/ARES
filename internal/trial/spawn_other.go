//go:build !windows

package trial

import (
	"os"
	"os/exec"
	"syscall"
)

// spawnDetachedProcess запускает бинарник отдельным процессом в собственной
// сессии (detached от родителя) и возвращает его PID.
// stdin/stdout/stderr не наследуются от родителя, окружение — os.Environ().
//
// Ограничение Unix: новое окно терминала без эмулятора терминала не создать,
// поэтому stdio отсоединены (NUL) и полноэкранный TUI тестовой сборки в этом
// режиме не интерактивен (line-режим сразу получает EOF и выходит). Для
// интерактивного пробного запуска на Unix используйте рестарт в trial через TUI
// (`/evolution`) или запустите `bin/ares-trial tui` в своём терминале.
func spawnDetachedProcess(path string, args []string, dir string) (int, error) {
	cmd := exec.Command(path, args...)
	cmd.Dir = dir
	cmd.Env = os.Environ()
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	pid := cmd.Process.Pid
	// Ждём завершения в фоне, чтобы не оставлять зомби на Unix.
	go func() { _ = cmd.Wait() }()
	return pid, nil
}
