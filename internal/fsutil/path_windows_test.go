//go:build windows

package fsutil

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

// winShortPath возвращает путь в формате 8.3 (если для тома включены 8.3 имена), иначе исходный.
func winShortPath(t *testing.T, p string) string {
	t.Helper()
	ptr, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]uint16, 32768)
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("GetShortPathNameW")
	n, _, _ := proc.Call(uintptr(unsafe.Pointer(ptr)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	runtime.KeepAlive(ptr)
	runtime.KeepAlive(buf)
	if n == 0 || int(n) >= len(buf) {
		t.Skip("GetShortPathNameW unavailable for this path")
	}
	return syscall.UTF16ToString(buf[:n])
}

func TestCanonicalAndSamePathShortNames(t *testing.T) {
	longDir := filepath.Join(t.TempDir(), "LongDirectoryNameForShortTest")
	if err := os.MkdirAll(longDir, 0o755); err != nil {
		t.Fatal(err)
	}
	longFile := filepath.Join(longDir, "some-long-file-name.txt")
	if err := os.WriteFile(longFile, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	shortDir := winShortPath(t, longDir)
	if shortDir == longDir || !strings.Contains(shortDir, "~") {
		t.Skipf("8.3 short names недоступны для %s: %s", longDir, shortDir)
	}
	shortFile := filepath.Join(shortDir, "some-long-file-name.txt")

	if CanonicalPath(shortDir) != CanonicalPath(longDir) {
		t.Fatalf("CanonicalPath(short)=%q != CanonicalPath(long)=%q", CanonicalPath(shortDir), CanonicalPath(longDir))
	}
	if strings.Contains(filepath.Base(CanonicalPath(shortDir)), "~") {
		t.Fatalf("CanonicalPath(%q) не раскрыл 8.3 имя: %q", shortDir, CanonicalPath(shortDir))
	}
	if !SamePath(shortDir, longDir) || !SamePath(longDir, shortDir) {
		t.Fatalf("SamePath короткого (%q) и длинного (%q) пути = false", shortDir, longDir)
	}
	if !SamePath(shortFile, longFile) || !SamePath(longFile, shortFile) {
		t.Fatalf("SamePath(shortFile=%q, longFile=%q) = false", shortFile, longFile)
	}
	if SamePath(shortDir, t.TempDir()) {
		t.Error("разные каталоги не должны совпадать")
	}
	if SamePath(shortDir, filepath.Join(longDir, "..", "other-long-name")) {
		t.Error("несуществующий другой путь не должен совпадать")
	}
	if SamePath("", longDir) || SamePath(longDir, "") || SamePath("  ", "  ") {
		t.Error("пустые пути не должны совпадать")
	}
	if CanonicalPath("") != "" || CanonicalPath("   ") != "" {
		t.Error("CanonicalPath пустой строки должен быть пустым")
	}
}
