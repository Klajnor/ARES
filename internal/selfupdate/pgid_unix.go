//go:build !windows

package selfupdate

import (
	"os/exec"
	"syscall"
)

// setProcessGroupAttr запускает процесс лидером собственной группы (Setpgid),
// чтобы при таймауте/отмене убивать всю группу процессов вместе с внуками.
func setProcessGroupAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}
