//go:build windows

package fsutil

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

// winShortPathPrefixed возвращает 8.3-форму пути через GetShortPathNameW с префиксом
// расширенной длины (`\\?\`/`\\?\UNC\`) — так требует контракт Win32 для длинных путей;
// префикс с результата снимается.
func winShortPathPrefixed(t *testing.T, p string) string {
	t.Helper()
	ptr, err := syscall.UTF16PtrFromString(winLongPathArg(p))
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
	return stripWinLongPathPrefix(syscall.UTF16ToString(buf[:n]))
}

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

func TestWinLongPathArg(t *testing.T) {
	longTail := strings.Repeat(`LongDirectorySegment`, 15) + `\file.txt` // > 248 символов
	longDrivePath := `C:\` + longTail
	longUNCPath := `\\server\share\` + longTail
	if len(longDrivePath) < 248 || len(longUNCPath) < 248 {
		t.Fatalf("тестовые пути должны быть >= 248 символов: %d, %d", len(longDrivePath), len(longUNCPath))
	}
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"короткий путь не меняется", `C:\a\b.txt`, `C:\a\b.txt`},
		{"длинный путь получает префикс", longDrivePath, `\\?\` + longDrivePath},
		{"длинный UNC получает префикс UNC", longUNCPath, `\\?\UNC\` + longUNCPath[2:]},
		{"уже префиксованный (расширенный) не меняется", `\\?\` + longDrivePath, `\\?\` + longDrivePath},
		{"уже префиксованный (device) не меняется", `\\.\` + longDrivePath, `\\.\` + longDrivePath},
		{"уже префиксованный (nt) не меняется", `\??\` + longDrivePath, `\??\` + longDrivePath},
		{"длинный относительный не меняется", strings.Repeat(`seg\`, 80) + `file.txt`, strings.Repeat(`seg\`, 80) + `file.txt`},
		{"пустой путь не меняется", "", ""},
	}
	for _, tc := range cases {
		if got := winLongPathArg(tc.in); got != tc.want {
			t.Errorf("%s: winLongPathArg(%q) = %q, want %q", tc.name, tc.in, got, tc.want)
		}
	}
}

func TestStripWinLongPathPrefix(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"расширенный префикс диск", `\\?\C:\x`, `C:\x`},
		{"расширенный префикс UNC", `\\?\UNC\server\share\x`, `\\server\share\x`},
		{"device префикс диск", `\\.\C:\x`, `C:\x`},
		{"nt префикс диск", `\??\C:\x`, `C:\x`},
		{"регистр UNC", `\\?\unc\server\share\x`, `\\server\share\x`},
		{"обычный путь не меняется", `C:\x\y`, `C:\x\y`},
		{"UNC без префикса не меняется", `\\server\share\x`, `\\server\share\x`},
		{"пустой не паникует", "", ""},
	}
	for _, tc := range cases {
		if got := stripWinLongPathPrefix(tc.in); got != tc.want {
			t.Errorf("%s: stripWinLongPathPrefix(%q) = %q, want %q", tc.name, tc.in, got, tc.want)
		}
	}
}

// TestCanonicalPathLongPathShortNames: на пути длиннее MAX_PATH (> 260) Win32-вызовы
// идут с префиксом расширенной длины, а 8.3 short name в длинном пути всё равно
// раскрывается (CanonicalPath/SamePath).
func TestCanonicalPathLongPathShortNames(t *testing.T) {
	root := t.TempDir()
	deep := root
	for i := 0; len(filepath.Join(deep, "node_modules", "LongFileName.txt")) <= 300; i++ {
		if i > 40 {
			t.Fatalf("не удалось построить путь длиннее 300 символов: %q", deep)
		}
		deep = filepath.Join(deep, fmt.Sprintf("LongDirectorySegment%02d", i))
	}
	deepDir := filepath.Join(deep, "node_modules")
	if len(deepDir) <= 260 {
		t.Fatalf("длина тестового каталога %d <= 260: %q", len(deepDir), deepDir)
	}
	if err := os.MkdirAll(winLongPathArg(deepDir), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(winLongPathArg(deep)) })
	longFile := filepath.Join(deepDir, "LongFileName.txt")
	if err := os.WriteFile(winLongPathArg(longFile), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	shortDir := winShortPathPrefixed(t, deepDir)
	if shortDir == deepDir || !strings.Contains(filepath.Base(shortDir), "~") {
		t.Skipf("8.3 short names недоступны для %s: %s", deepDir, shortDir)
	}
	shortFile := filepath.Join(shortDir, "LongFileName.txt")

	if got, want := CanonicalPath(shortDir), CanonicalPath(deepDir); !strings.EqualFold(got, want) {
		t.Fatalf("CanonicalPath(short)=%q != CanonicalPath(long)=%q", got, want)
	}
	if strings.Contains(CanonicalPath(shortDir), "~") {
		t.Fatalf("CanonicalPath(%q) не раскрыл 8.3 имя: %q", shortDir, CanonicalPath(shortDir))
	}
	if got, want := CanonicalPath(shortFile), CanonicalPath(longFile); !strings.EqualFold(got, want) {
		t.Fatalf("CanonicalPath(shortFile)=%q != CanonicalPath(longFile)=%q", got, want)
	}
	if !SamePath(shortDir, deepDir) || !SamePath(deepDir, shortDir) {
		t.Fatalf("SamePath короткого (%q) и длинного (%q) пути = false", shortDir, deepDir)
	}
	if !SamePath(shortFile, longFile) || !SamePath(longFile, shortFile) {
		t.Fatalf("SamePath(shortFile=%q, longFile=%q) = false", shortFile, longFile)
	}
	if got, want := CanonicalPath(`\\?\`+deepDir), CanonicalPath(deepDir); !strings.EqualFold(got, want) {
		t.Fatalf("CanonicalPath(\\\\?\\+long)=%q != CanonicalPath(long)=%q", got, want)
	}
	// несуществующий хвост длинного пути не должен паниковать
	if got := CanonicalPath(shortDir + `\newfile.txt`); got == "" {
		t.Errorf("CanonicalPath(%q) вернул пустую строку", shortDir+`\newfile.txt`)
	}
}
