//go:build windows

package term

import (
	"os"
	"syscall"
)

// IsTerminal на Windows проверяет реальную консоль через GetConsoleMode:
// NUL/файлы/пайпы (в т.ч. os.DevNull в тестах) терминалом не считаются.
func IsTerminal(f *os.File) bool {
	if f == nil {
		return false
	}
	var mode uint32
	return syscall.GetConsoleMode(syscall.Handle(f.Fd()), &mode) == nil
}
