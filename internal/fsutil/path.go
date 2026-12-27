package fsutil

import (
	"path/filepath"
	"runtime"
	"strings"
)

// CanonicalPath возвращает канонический реальный путь: абсолютный, с раскрытыми
// symlink/junction (EvalSymlinks) и 8.3 short names Windows (GetLongPathNameW),
// очищенный. Пустая строка → "".
func CanonicalPath(p string) string {
	if strings.TrimSpace(p) == "" {
		return ""
	}
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	p = filepath.Clean(p)
	if eval, err := filepath.EvalSymlinks(p); err == nil {
		p = filepath.Clean(eval)
	}
	p = longPathName(p)
	return filepath.Clean(p)
}

// SamePath сравнивает пути по каноническим реальным путям (раскрывая symlink,
// junction и 8.3 short names Windows); на Windows без учёта регистра, на
// остальных ОС — с учётом. Пустые пути никогда не равны.
func SamePath(a, b string) bool {
	if strings.TrimSpace(a) == "" || strings.TrimSpace(b) == "" {
		return false
	}
	ca, cb := CanonicalPath(a), CanonicalPath(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}
