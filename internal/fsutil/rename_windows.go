//go:build windows

package fsutil

import (
	"errors"
	"os"
	"syscall"
	"time"
)

// Коды Windows, при которых MoveFileEx (os.Rename) временно не может заменить
// целевой файл: он на мгновение открыт другим процессом (антивирус, индексатор,
// читатель без FILE_SHARE_DELETE).
const (
	errorSharingViolation syscall.Errno = 32 // ERROR_SHARING_VIOLATION
	errorLockViolation    syscall.Errno = 33 // ERROR_LOCK_VIOLATION
)

var (
	// renameRetryDeadline — общий дедлайн ретраев rename (только Windows).
	renameRetryDeadline = 1500 * time.Millisecond
	// renameRetryInitial/renameRetryMax — стартовая и максимальная пауза backoff.
	renameRetryInitial = 5 * time.Millisecond
	renameRetryMax     = 50 * time.Millisecond
	// renameAttempt — шов для тестов (в проде — os.Rename).
	renameAttempt = os.Rename
)

// isRetryableRenameError сообщает, что ошибка rename временная (шаринг/лок файла).
func isRetryableRenameError(err error) bool {
	return errors.Is(err, syscall.ERROR_ACCESS_DENIED) ||
		errors.Is(err, errorSharingViolation) ||
		errors.Is(err, errorLockViolation)
}

// renameFileAtomic переименовывает tmp→target с ограниченным ретраем при временных
// ошибках шаринга (Windows-специфика): прочие ошибки возвращаются сразу, без ретраев;
// по истечении дедлайна возвращается последняя ошибка.
func renameFileAtomic(oldpath, newpath string) error {
	deadline := time.Now().Add(renameRetryDeadline)
	delay := renameRetryInitial
	for {
		err := renameAttempt(oldpath, newpath)
		if err == nil {
			return nil
		}
		if !isRetryableRenameError(err) || !time.Now().Before(deadline) {
			return err
		}
		time.Sleep(delay)
		delay *= 2
		if delay > renameRetryMax {
			delay = renameRetryMax
		}
	}
}
