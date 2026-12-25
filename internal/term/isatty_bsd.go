//go:build darwin || freebsd || openbsd || netbsd || dragonfly

package term

import (
	"os"
	"syscall"
	"unsafe"
)

// IsTerminal на macOS/BSD: реальный ioctl TIOCGETA (ModeCharDevice ложно срабатывает на /dev/null).
func IsTerminal(f *os.File) bool {
	if f == nil {
		return false
	}
	var t syscall.Termios
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), syscall.TIOCGETA, uintptr(unsafe.Pointer(&t)))
	return errno == 0
}
