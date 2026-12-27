package storage

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// fileLockTimeout — сколько мутирующий метод ждёт освобождения межпроцессного storage.lock.
const fileLockTimeout = 30 * time.Second

// errFileLockBusy — файл уже заблокирован другим процессом (неблокирующая попытка).
var errFileLockBusy = errors.New("file lock busy")

// openLockFile открывает (создавая при необходимости) lock-файл с правами 0600.
// Каталог <dataDir>/locks создаётся лениво только при захвате; чтения его не создают.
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

// acquireBlockingFileLock ждёт освобождения OS-блокировки не дольше timeout.
func acquireBlockingFileLock(path string, timeout time.Duration) (func(), error) {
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
			return nil, fmt.Errorf("storage: lock %s: %w", path, err)
		}
		if ok {
			return releaseOnce(f), nil
		}
		if time.Now().After(deadline) {
			_ = f.Close()
			return nil, storageErr("storage.lockTimeout", path, int(timeout/time.Second))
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

// acquireTryFileLock делает одну неблокирующую попытку; при занятости возвращает errFileLockBusy
// и закрывает handle.
func acquireTryFileLock(path string) (func(), error) {
	f, err := openLockFile(path)
	if err != nil {
		return nil, err
	}
	ok, err := tryLockFile(f)
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("storage: lock %s: %w", path, err)
	}
	if !ok {
		_ = f.Close()
		return nil, errFileLockBusy
	}
	return releaseOnce(f), nil
}
