//go:build windows

package selfupdate

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

const (
	// processQueryLimitedInformation — минимальное право для QueryFullProcessImageNameW.
	processQueryLimitedInformation = 0x1000
	// maxProcessImagePathChars — размер буфера под путь образа (UTF-16 code units).
	maxProcessImagePathChars = 32768
)

var procQueryFullProcessImageNameW = syscall.NewLazyDLL("kernel32.dll").NewProc("QueryFullProcessImageNameW")

// ProcessImagePath возвращает путь исполняемого файла процесса по PID
// (QueryFullProcessImageNameW). При ошибке (нет процесса, нет прав, pid <= 0)
// возвращает ошибку — вызывающий код трактует её fail-safe (не убивать процесс).
func ProcessImagePath(pid int) (string, error) {
	if pid <= 0 {
		return "", fmt.Errorf("ProcessImagePath: invalid pid %d", pid)
	}
	h, err := syscall.OpenProcess(processQueryLimitedInformation, false, uint32(pid))
	if err != nil {
		return "", err
	}
	defer syscall.CloseHandle(h)

	buf := make([]uint16, maxProcessImagePathChars)
	size := uint32(len(buf))
	r1, _, e1 := procQueryFullProcessImageNameW.Call(
		uintptr(h),
		0,
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&size)),
	)
	runtime.KeepAlive(buf)
	if r1 == 0 {
		if e1 != nil && e1 != syscall.Errno(0) {
			return "", e1
		}
		return "", fmt.Errorf("ProcessImagePath: QueryFullProcessImageNameW failed for pid %d", pid)
	}
	if size == 0 {
		return "", fmt.Errorf("ProcessImagePath: empty image path for pid %d", pid)
	}
	return syscall.UTF16ToString(buf[:size]), nil
}
