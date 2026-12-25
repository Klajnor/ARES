//go:build linux

package term

import (
	"os"
	"syscall"
	"unsafe"
)

// IsTerminal на Linux: реальный ioctl TCGETS (ModeCharDevice ложно срабатывает на /dev/null).
func IsTerminal(f *os.File) bool {
	if f == nil {
		return false
	}
	var t syscall.Termios
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), syscall.TCGETS, uintptr(unsafe.Pointer(&t)))
	return errno == 0
}
