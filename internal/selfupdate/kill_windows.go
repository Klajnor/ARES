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
	_ = exec.Command(taskkill, "/T", "/F", "/PID", strconv.Itoa(p.Pid)).Run()
	return p.Kill()
}
