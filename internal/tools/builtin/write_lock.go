package builtin

import (
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// write_lock.go — общий per-path мьютекс записи для edit/self_write/workspace_write:
// один и тот же файл пишется последовательно (чтение pre-image → guards → снапшот →
// атомарная запись), разные файлы — параллельно. Ключ — канонический путь
// (pathLockKey: раскрытые symlink/junction, 8.3 short names и Win32-нормализация
// компонентов через RealpathOfNearestExisting, на Windows без учёта регистра), поэтому
// разные написания одного файла дают один мьютекс. Записи карты подсчитываются по
// ссылкам и удаляются при refs == 0 (карта не растёт). Порядок захвата: path-lock →
// snapshots.Store.mu (обратного захвата нет: snapshots не импортирует builtin).

type pathLockEntry struct {
	mu   sync.Mutex
	refs int
}

var (
	pathLocksMu sync.Mutex
	pathLocks   = map[string]*pathLockEntry{}
)

// pathLockKey — ключ per-path мьютекса: канонический путь (раскрытые symlink/junction,
// 8.3 short names и Win32-нормализация компонентов — тот же RealpathOfNearestExisting, что
// в path-guard'ах), на Windows без учёта регистра. Разные написания одного файла дают один ключ.
func pathLockKey(abs string) string {
	key := abs
	if real, err := RealpathOfNearestExisting(abs); err == nil && real != "" {
		key = real
	}
	key = filepath.Clean(key)
	if runtime.GOOS == "windows" {
		key = strings.ToLower(key)
	}
	return key
}

// acquirePathWriteLock берёт per-path мьютекс файла abs и возвращает функцию освобождения:
// она разблокирует мьютекс, уменьшает счётчик ссылок под pathLocksMu и удаляет запись при
// refs == 0 (карта не растёт; порядок захвата: pathLocksMu (кратко) → entry.mu, не наоборот).
func acquirePathWriteLock(abs string) func() {
	key := pathLockKey(abs)
	pathLocksMu.Lock()
	entry := pathLocks[key]
	if entry == nil {
		entry = &pathLockEntry{}
		pathLocks[key] = entry
	}
	entry.refs++
	pathLocksMu.Unlock()
	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		pathLocksMu.Lock()
		entry.refs--
		if entry.refs == 0 && pathLocks[key] == entry {
			delete(pathLocks, key)
		}
		pathLocksMu.Unlock()
	}
}

// withPathWriteLock выполняет fn под per-path мьютексом записи файла absPath.
func withPathWriteLock(absPath string, fn func() error) error {
	release := acquirePathWriteLock(absPath)
	defer release()
	return fn()
}
