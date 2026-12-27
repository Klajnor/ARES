//go:build windows

package selfupdate

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

// winShortPathSelfupdate возвращает путь в формате 8.3 (если для тома включены 8.3 имена), иначе исходный.
func winShortPathSelfupdate(t *testing.T, p string) string {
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

// TestManagerShortPathIsRepo: репозиторий, открытый по 8.3-короткому пути
// (C:\Users\RUNNER~1\...), — всё ещё корень git-репозитория (git возвращает
// --show-toplevel в длинной форме).
func TestManagerShortPathIsRepo(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := initRepo(t)
	writeFile(t, filepath.Join(dir, "a.txt"), "1")
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-m", "init")

	short := winShortPathSelfupdate(t, dir)
	if short == dir || !strings.Contains(short, "~") {
		t.Skipf("8.3 short names недоступны для %s: %s", dir, short)
	}
	m := New(short)
	if !m.IsRepo(ctx) {
		t.Fatalf("IsRepo(short=%q, long=%q) = false, want true", short, dir)
	}
	if err := m.EnsureRepo(ctx); err != nil {
		t.Fatalf("EnsureRepo(short=%q): %v", short, err)
	}
	sub := filepath.Join(short, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if New(sub).IsRepo(ctx) {
		t.Errorf("подкаталог %q не должен считаться корнем репозитория", sub)
	}
	if _, err := m.Status(ctx); err != nil {
		t.Fatalf("Status(short=%q): %v", short, err)
	}
	if br, err := m.CurrentBranch(ctx); err != nil || br != "main" {
		t.Fatalf("CurrentBranch(short=%q) = %q, %v; want main", short, br, err)
	}
}
