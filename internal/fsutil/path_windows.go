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

// winLongPathArg возвращает аргумент для Win32-вызова (GetLongPathNameW и т.п.):
// для длинных путей (>= 248 символов, порог Win32 MAX_PATH с запасом) контракт Win32
// требует префикс расширенной длины `\\?\` (для UNC — `\\?\UNC\`), иначе на системах
// с действующим ограничением MAX_PATH вызов вернёт 0 и 8.3 short name не раскроется.
// Уже префиксованные пути (`\\?\`, `\\.\`, `\??\`), короткие и относительные — как есть.
func winLongPathArg(p string) string {
	if p == "" {
		return p
	}
	if strings.HasPrefix(p, `\\?\`) || strings.HasPrefix(p, `\\.\`) || strings.HasPrefix(p, `\??\`) {
		return p
	}
	if len(p) < 248 || !filepath.IsAbs(p) {
		return p
	}
	if strings.HasPrefix(p, `\\`) {
		return `\\?\UNC\` + p[2:]
	}
	return `\\?\` + p
}

// stripWinLongPathPrefix снимает префикс расширенной длины с результата Win32-вызова:
// `\\?\UNC\server\share` → `\\server\share`, `\\?\C:\x` (а также `\\.\`/`\??\`) → `C:\x`.
// Префикс UNC обязан превращаться обратно в `\\`, а не просто отбрасываться.
func stripWinLongPathPrefix(s string) string {
	for _, prefix := range []string{`\\?\UNC\`, `\\.\UNC\`, `\??\UNC\`} {
		if len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix) {
			return `\\` + s[len(prefix):]
		}
	}
	for _, prefix := range []string{`\\?\`, `\\.\`, `\??\`} {
		if strings.HasPrefix(s, prefix) {
			return s[len(prefix):]
		}
	}
	return s
}

// longPathName раскрывает 8.3 short names (RUNNER~1 → runneradmin) через
// GetLongPathNameW. Для несуществующего/недоступного пути возвращает p как есть.
// Вызов идёт с префиксом расширенной длины (winLongPathArg), результат — со снятым
// префиксом (stripWinLongPathPrefix).
func longPathName(p string) string {
	ptr, err := syscall.UTF16PtrFromString(winLongPathArg(p))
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
	s = stripWinLongPathPrefix(s)
	if s == "" {
		return p
	}
	return filepath.Clean(s)
}
