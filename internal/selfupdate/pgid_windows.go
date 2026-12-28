//go:build windows

package selfupdate

import "os/exec"

// setProcessGroupAttr на Windows не нужен: дерево процессов убивает taskkill /T /F
// (kill_windows.go).
func setProcessGroupAttr(cmd *exec.Cmd) {}
