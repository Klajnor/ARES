//go:build windows

package storage

import (
	"errors"
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

const (
	lockfileExclusiveLock   = 0x2
	lockfileFailImmediately = 0x1
	errnoLockViolation      = syscall.Errno(33)  // ERROR_LOCK_VIOLATION
	errnoLockFailed         = syscall.Errno(167) // ERROR_LOCK_FAILED
)

var (
	modkernel32      = syscall.NewLazyDLL("kernel32.dll")
	procLockFileEx   = modkernel32.NewProc("LockFileEx")
	procUnlockFileEx = modkernel32.NewProc("UnlockFileEx")
)

// tryLockFile неблокирующе берёт эксклюзивную OS-блокировку диапазона [0, 1) файла.
func tryLockFile(f *os.File) (bool, error) {
	ol := syscall.Overlapped{Offset: 0, OffsetHigh: 0}
	r, _, err := procLockFileEx.Call(
		uintptr(f.Fd()),
		lockfileExclusiveLock|lockfileFailImmediately,
		0, 1, 0,
		uintptr(unsafe.Pointer(&ol)),
	)
	runtime.KeepAlive(&ol)
	if r != 0 {
		return true, nil
	}
	if errors.Is(err, errnoLockViolation) || errors.Is(err, errnoLockFailed) {
		return false, nil
	}
	if err == nil || errors.Is(err, syscall.Errno(0)) {
		return false, errors.New("LockFileEx failed")
	}
	return false, err
}

// unlockFileHandle снимает блокировку того же диапазона [0, 1) и закрывает handle.
// Close сам освобождает диапазоны при закрытии последней ссылки на handle.
func unlockFileHandle(f *os.File) error {
	ol := syscall.Overlapped{Offset: 0, OffsetHigh: 0}
	_, _, _ = procUnlockFileEx.Call(uintptr(f.Fd()), 0, 1, 0, uintptr(unsafe.Pointer(&ol)))
	runtime.KeepAlive(&ol)
	return f.Close()
}
