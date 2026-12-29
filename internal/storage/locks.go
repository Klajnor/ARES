package storage

import (
	"errors"
	"path/filepath"
)

// ErrSessionBusy — признак занятости сессии активным ходом (межпроцессный turn-lock).
// AcquireSessionTurnLock возвращает *sessionBusyError: errors.Is(err, ErrSessionBusy) == true,
// а err.Error() — прежний локализованный текст storage.sessionBusy.
var ErrSessionBusy = errors.New("storage: session busy")

// sessionBusyError — ошибка занятости сессии: Error() возвращает локализованный текст
// (как раньше, без английского префикса), а errors.Is(err, ErrSessionBusy) == true.
type sessionBusyError struct{ msg string }

func (e *sessionBusyError) Error() string { return e.msg }

func (e *sessionBusyError) Is(target error) bool { return target == ErrSessionBusy }

// Межпроцессные блокировки Store.
//
// Порядок захвата (lock ordering): всегда СНАЧАЛА s.mu (процессный мьютекс по dataDir),
// ПОТОМ OS-лок <dataDir>/locks/storage.lock. Публичные методы Store под s.mu не вызывают
// друг друга, поэтому вложенного захвата storage.lock нет. Чтения OS-лок не берут и
// каталогов/файлов на диске не создают.

// lockDataDirWrite берёт межпроцессный эксклюзивный лок на RMW-запись данных dataDir.
// Вызывается строго после s.mu.Lock(); возвращает release (sync.Once), отпускающий лок и handle.
func (s *Store) lockDataDirWrite() (func(), error) {
	return acquireBlockingFileLock(filepath.Join(s.dataDir, "locks", "storage.lock"), fileLockTimeout)
}

// AcquireSessionTurnLock неблокирующе захватывает межпроцессный лок хода сессии
// (<dataDir>/locks/turns/<id>.lock). Если сессия уже выполняется в другом процессе,
// возвращает локализованную ошибку storage.sessionBusy. Lock-файл намеренно не удаляется;
// ОС снимает блокировку при смерти процесса-владельца.
func (s *Store) AcquireSessionTurnLock(sessionID string) (func(), error) {
	if !validID(sessionID) {
		return nil, errors.New("storage: invalid session id")
	}
	path := filepath.Join(s.dataDir, "locks", "turns", sessionID+".lock")
	release, err := acquireTryFileLock(path)
	if errors.Is(err, errFileLockBusy) {
		return nil, &sessionBusyError{msg: storageErr("storage.sessionBusy", sessionID).Error()}
	}
	if err != nil {
		return nil, err
	}
	return release, nil
}
