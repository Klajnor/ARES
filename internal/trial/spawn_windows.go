//go:build windows

package trial

import (
	"os"
	"os/exec"
	"syscall"
)

// Флаги создания процесса Windows.
const (
	createNewConsole      = 0x00000010 // CREATE_NEW_CONSOLE
	createNewProcessGroup = 0x00000200 // CREATE_NEW_PROCESS_GROUP
)

// spawnDetachedProcess запускает бинарник отдельным процессом в новом окне
// консоли (чтобы TUI тестовой версии был интерактивным) и возвращает его PID.
// stdin/stdout/stderr не наследуются от родителя, окружение — os.Environ().
func spawnDetachedProcess(path string, args []string, dir string) (int, error) {
	cmd := exec.Command(path, args...)
	cmd.Dir = dir
	cmd.Env = os.Environ()
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: createNewConsole | createNewProcessGroup,
	}
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	pid := cmd.Process.Pid
	// Ждём завершения в фоне, чтобы не держать handle/не оставлять зомби.
	go func() { _ = cmd.Wait() }()
	return pid, nil
}
