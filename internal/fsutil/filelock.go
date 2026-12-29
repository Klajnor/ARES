package fsutil

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// ErrFileLockBusy — файл уже заблокирован другим владельцем (неблокирующая попытка).
var ErrFileLockBusy = errors.New("file lock busy")

// ErrFileLockTimeout — не удалось дождаться освобождения OS-блокировки за отведённый таймаут.
var ErrFileLockTimeout = errors.New("file lock timeout")

// openLockFile открывает (создавая при необходимости) lock-файл с правами 0600.
// Каталог lock-файла создаётся лениво только при захвате; чтения его не создают.
func openLockFile(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	// Lock-файлы намеренно не удаляются: удаление при удержании/открытии создаёт гонку lock-by-unlinked-inode.
	return os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
}

// releaseOnce оборачивает разблокировку и закрытие handle в sync.Once (безопасно для повторного вызова).
func releaseOnce(f *os.File) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			_ = unlockFileHandle(f)
		})
	}
}

// AcquireFileLock ждёт освобождения OS-блокировки файла path не дольше timeout.
// Возвращает release (sync.Once), отпускающий блокировку и закрывающий handle.
// При истечении таймаута возвращает ошибку, оборачивающую ErrFileLockTimeout.
func AcquireFileLock(path string, timeout time.Duration) (func(), error) {
	f, err := openLockFile(path)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(timeout)
	delay := 10 * time.Millisecond
	for {
		ok, err := tryLockFile(f)
		if err != nil {
			_ = f.Close()
			return nil, fmt.Errorf("fsutil: lock %s: %w", path, err)
		}
		if ok {
			return releaseOnce(f), nil
		}
		if time.Now().After(deadline) {
			_ = f.Close()
			return nil, fmt.Errorf("%w: %s (%s)", ErrFileLockTimeout, path, timeout)
		}
		time.Sleep(delay)
		if delay < 50*time.Millisecond {
			delay *= 2
			if delay > 50*time.Millisecond {
				delay = 50 * time.Millisecond
			}
		}
	}
}

// TryFileLock делает одну неблокирующую попытку захватить OS-блокировку файла path.
// Если файл занят, возвращает ошибку, оборачивающую ErrFileLockBusy, и закрывает handle.
func TryFileLock(path string) (func(), error) {
	f, err := openLockFile(path)
	if err != nil {
		return nil, err
	}
	ok, err := tryLockFile(f)
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("fsutil: lock %s: %w", path, err)
	}
	if !ok {
		_ = f.Close()
		return nil, fmt.Errorf("%w: %s", ErrFileLockBusy, path)
	}
	return releaseOnce(f), nil
}
