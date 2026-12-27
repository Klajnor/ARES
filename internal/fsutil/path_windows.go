//go:build windows

package fsutil

import (
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

var (
	modkernel32          = syscall.NewLazyDLL("kernel32.dll")
	procGetLongPathNameW = modkernel32.NewProc("GetLongPathNameW")
)

// longPathName раскрывает 8.3 short names (RUNNER~1 → runneradmin) через
// GetLongPathNameW. Для несуществующего/недоступного пути возвращает p как есть.
func longPathName(p string) string {
	ptr, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		return p
	}
	buf := make([]uint16, 32768)
	n, _, _ := procGetLongPathNameW.Call(
		uintptr(unsafe.Pointer(ptr)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
	)
	runtime.KeepAlive(ptr)
	runtime.KeepAlive(buf)
	if n == 0 || int(n) >= len(buf) {
		return p
	}
	s := syscall.UTF16ToString(buf[:n])
	s = strings.TrimPrefix(s, `\\?\`)
	s = strings.TrimPrefix(s, `\??\`)
	if s == "" {
		return p
	}
	return filepath.Clean(s)
}
