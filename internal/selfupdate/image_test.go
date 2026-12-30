package selfupdate

import (
	"os"
	"runtime"
	"testing"

	"ares/internal/fsutil"
)

// TestProcessImagePathSelf: путь образа собственного процесса совпадает с
// os.Executable() (сравнение через fsutil.SamePath — регистр/8.3/symlink).
func TestProcessImagePathSelf(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" {
		t.Skip("ProcessImagePath поддерживается только на Windows и Linux (нет /proc)")
	}
	got, err := ProcessImagePath(os.Getpid())
	if err != nil {
		t.Fatalf("ProcessImagePath(self): %v", err)
	}
	if got == "" {
		t.Fatal("ProcessImagePath(self) вернул пустой путь")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	if !fsutil.SamePath(got, exe) {
		t.Errorf("ProcessImagePath(self) = %q, os.Executable() = %q", got, exe)
	}
}

// TestProcessImagePathInvalidPID: pid <= 0 → ошибка.
func TestProcessImagePathInvalidPID(t *testing.T) {
	for _, pid := range []int{0, -1} {
		if p, err := ProcessImagePath(pid); err == nil {
			t.Errorf("ProcessImagePath(%d) = %q, nil; ожидалась ошибка", pid, p)
		}
	}
}

// TestProcessImagePathNonexistentPID: заведомо несуществующий PID → ошибка.
func TestProcessImagePathNonexistentPID(t *testing.T) {
	const pid = 1 << 30
	if p, err := ProcessImagePath(pid); err == nil {
		t.Fatalf("ProcessImagePath(%d) = %q, nil; ожидалась ошибка", pid, p)
	}
}
