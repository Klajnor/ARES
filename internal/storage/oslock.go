package storage

import (
	"errors"
	"time"

	"ares/internal/fsutil"
)

// fileLockTimeout — сколько мутирующий метод ждёт освобождения межпроцессного storage.lock.
const fileLockTimeout = 30 * time.Second

// errFileLockBusy — файл уже заблокирован другим процессом (неблокирующая попытка).
var errFileLockBusy = fsutil.ErrFileLockBusy

// acquireBlockingFileLock ждёт освобождения OS-блокировки не дольше timeout.
// Примитив блокировки живёт в fsutil (LockFileEx/flock).
func acquireBlockingFileLock(path string, timeout time.Duration) (func(), error) {
	release, err := fsutil.AcquireFileLock(path, timeout)
	if err != nil {
		if errors.Is(err, fsutil.ErrFileLockTimeout) {
			return nil, storageErr("storage.lockTimeout", path, int(timeout/time.Second))
		}
		return nil, err
	}
	return release, nil
}

// acquireTryFileLock делает одну неблокирующую попытку; при занятости возвращает
// errFileLockBusy (через fsutil.TryFileLock) и закрывает handle.
func acquireTryFileLock(path string) (func(), error) {
	return fsutil.TryFileLock(path)
}
