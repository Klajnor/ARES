//go:build windows

package selfupdate

import (
	"os"
	"os/exec"
	"strconv"
)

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
