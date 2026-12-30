package trial

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"ares/internal/winres"
)

// machinePrefix — первые 2 байта COFF-заголовка (Machine LE) для текущей GOARCH.
func machinePrefix() []byte {
	switch runtime.GOARCH {
	case "amd64":
		return []byte{0x64, 0x86}
	case "arm64":
		return []byte{0x64, 0xaa}
	case "386":
		return []byte{0x4c, 0x01}
	}
	return nil
}

func TestWriteWindowsVersionResourcesNoPackageDirIsNoop(t *testing.T) {
	root := t.TempDir()
	if err := writeWindowsVersionResources(root, "v9.9.9", "abc1234"); err != nil {
		t.Fatalf("writeWindowsVersionResources без cmd/ares: %v", err)
	}
	path := winres.DefaultOutputPath(root, runtime.GOARCH)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("без cmd/ares файл не должен создаваться: %s (err=%v)", path, err)
	}
	if _, err := os.Stat(filepath.Join(root, "cmd")); !os.IsNotExist(err) {
		t.Fatalf("каталог cmd не должен создаваться (err=%v)", err)
	}
}

func TestWriteWindowsVersionResourcesWritesSyso(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("VERSIONINFO .syso пишется только на Windows-хосте")
	}
	if !winres.SupportedArch(runtime.GOARCH) {
		t.Skipf("GOARCH %s не поддерживается winres", runtime.GOARCH)
	}
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "cmd", "ares"), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := writeWindowsVersionResources(root, "v0.0.0.84", "6b9c148"); err != nil {
		t.Fatalf("writeWindowsVersionResources: %v", err)
	}
	path := winres.DefaultOutputPath(root, runtime.GOARCH)
	first, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("файл .syso не создан: %v", err)
	}
	if pref := machinePrefix(); pref != nil && !bytes.HasPrefix(first, pref) {
		t.Fatalf("начало .syso = % x, ожидался Machine % x", first[:2], pref)
	}
	if !bytes.Contains(first, []byte(".rsrc")) {
		t.Error("в .syso нет ASCII .rsrc")
	}
	// Повторный вызов с другой версией перезаписывает файл.
	if err := writeWindowsVersionResources(root, "v0.0.0.99", "6b9c148"); err != nil {
		t.Fatalf("writeWindowsVersionResources #2: %v", err)
	}
	second, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("повторное чтение .syso: %v", err)
	}
	if bytes.Equal(first, second) {
		t.Error("другая версия не изменила содержимое .syso")
	}
}

func TestBuildWritesWindowsVersionResource(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "cmd", "ares"), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	setupBuildEnv(t, fakeGoOpts{})
	stubProcessAlive(t, func(int) bool { return false })

	if _, err := Build(context.Background(), root); err != nil {
		t.Fatalf("Build: %v", err)
	}
	path := winres.DefaultOutputPath(root, runtime.GOARCH)
	_, statErr := os.Stat(path)
	want := runtime.GOOS == "windows" && winres.SupportedArch(runtime.GOARCH)
	if want && statErr != nil {
		t.Fatalf("Build должен был записать %s: %v", path, statErr)
	}
	if !want && !os.IsNotExist(statErr) {
		t.Fatalf("на %s/%s файл не должен создаваться (err=%v)", runtime.GOOS, runtime.GOARCH, statErr)
	}
}
