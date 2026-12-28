package builtin

import (
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// pathWriteLocks — общий per-path мьютекс записи для edit/self_write/workspace_write:
// один и тот же файл пишется последовательно (чтение pre-image → guards → снапшот →
// атомарная запись), разные файлы — параллельно. Порядок захвата: path-lock →
// snapshots.Store.mu (обратного захвата нет: snapshots не импортирует builtin).
var pathWriteLocks sync.Map

func pathWriteLock(abs string) *sync.Mutex {
	key := filepath.Clean(abs)
	if runtime.GOOS == "windows" {
		key = strings.ToLower(key)
	}
	mu, _ := pathWriteLocks.LoadOrStore(key, &sync.Mutex{})
	return mu.(*sync.Mutex)
}

// withPathWriteLock выполняет fn под per-path мьютексом записи файла absPath.
func withPathWriteLock(absPath string, fn func() error) error {
	mu := pathWriteLock(absPath)
	mu.Lock()
	defer mu.Unlock()
	return fn()
}
