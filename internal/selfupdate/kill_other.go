//go:build !windows

package selfupdate

import (
	"errors"
	"os"
	"syscall"
)

// KillPID останавливает процесс по PID вместе с деревом дочерних процессов.
// pid <= 0 — no-op (нечего останавливать).
func KillPID(pid int) error {
	if pid <= 0 {
		return nil
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return killProcessTree(p)
}

// ProcessAlive сообщает, существует ли процесс с данным PID (signal 0).
func ProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	defer p.Release()
	err = p.Signal(syscall.Signal(0))
	if err == nil {
		return true
	}
	return errors.Is(err, syscall.EPERM)
}

func killProcessTree(p *os.Process) error {
	if p == nil {
		return nil
	}
	// Убиваем и группу (процесс запущен лидером группы через Setpgid),
	// и сам процесс напрямую (для процессов без своей группы — KillPID).
	_ = syscall.Kill(-p.Pid, syscall.SIGKILL)
	err := p.Kill()
	if err != nil && ProcessAlive(p.Pid) {
		return err
	}
	return nil
}
