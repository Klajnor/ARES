//go:build windows

package trial

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

// winShortPathTrial возвращает путь в формате 8.3 (если для тома включены 8.3 имена), иначе исходный.
func winShortPathTrial(t *testing.T, p string) string {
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

// TestSamePathShortNames: samePath распознаёт один и тот же бинарник,
// записанный в 8.3-короткой и длинной форме пути (RunningFrom триала).
func TestSamePathShortNames(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "LongDirectoryNameForShortTrialTest")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ares-trial.exe"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	shortDir := winShortPathTrial(t, dir)
	if shortDir == dir || !strings.Contains(shortDir, "~") {
		t.Skipf("8.3 short names недоступны для %s: %s", dir, shortDir)
	}
	shortExe := filepath.Join(shortDir, "ares-trial.exe")
	longExe := filepath.Join(dir, "ares-trial.exe")
	if !samePath(shortExe, longExe) {
		t.Fatalf("samePath(%q, %q) = false, want true", shortExe, longExe)
	}
	if !samePath(longExe, shortExe) {
		t.Fatalf("samePath(%q, %q) = false, want true", longExe, shortExe)
	}
	if samePath(shortExe, filepath.Join(dir, "other.exe")) {
		t.Fatalf("samePath(%q, other.exe) = true, want false", shortExe)
	}
	if samePath("", longExe) || samePath(shortExe, "") {
		t.Fatal("samePath с пустым путём должен быть false")
	}
}
