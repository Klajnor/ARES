//go:build windows

package selfupdate

import (
	"os"
	"os/exec"
	"strconv"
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
	// os.FindProcess на Windows открывает handle процесса — закрываем его (как в
	// ProcessAlive), иначе handle утекает до выхода процесса.
	defer p.Release()
	return killProcessTree(p)
}

// ProcessAlive сообщает, существует ли процесс с данным PID.
// На Windows os.FindProcess открывает процесс и падает, если его нет.
func ProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	p.Release()
	return true
}

// killProcessTree убивает процесс вместе с дочерними (powershell → go → ...).
func killProcessTree(p *os.Process) error {
	if p == nil {
		return nil
	}
	taskkill := "taskkill"
	if root := os.Getenv("SystemRoot"); root != "" {
		candidate := root + `\System32\taskkill.exe`
		if _, err := os.Stat(candidate); err == nil {
			taskkill = candidate
		}
	}
	if err := exec.Command(taskkill, "/T", "/F", "/PID", strconv.Itoa(p.Pid)).Run(); err == nil {
		// taskkill уже завершил процесс (и дерево). Повторный TerminateProcess для
		// завершённого процесса возвращает Access denied — это не ошибка.
		_ = p.Kill()
		return nil
	}
	return p.Kill()
}
