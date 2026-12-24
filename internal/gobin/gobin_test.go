package gobin

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestInstallDirHonorsEnv(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "custom-sdk")
	t.Setenv("ARES_GO_SDK_DIR", dir)
	t.Setenv("ARES_HOME", filepath.Join(t.TempDir(), "ares-home"))
	want, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := InstallDir(); NormalizePathEntry(got) != NormalizePathEntry(want) {
		t.Fatalf("InstallDir() = %q, want %q", got, want)
	}
	if got := BinaryIn(InstallDir()); NormalizePathEntry(got) != NormalizePathEntry(filepath.Join(want, "go", "bin", ExeName())) {
		t.Fatalf("BinaryIn(InstallDir()) = %q", got)
	}
}

func TestInstallDirHonorsARESHome(t *testing.T) {
	home := filepath.Join(t.TempDir(), "ares-home")
	t.Setenv("ARES_GO_SDK_DIR", "")
	t.Setenv("ARES_HOME", home)
	want, err := filepath.Abs(home)
	if err != nil {
		t.Fatal(err)
	}
	if got := InstallDir(); NormalizePathEntry(got) != NormalizePathEntry(want) {
		t.Fatalf("InstallDir() = %q, want ARES_HOME %q", got, want)
	}
	if got := BinaryIn(InstallDir()); NormalizePathEntry(got) != NormalizePathEntry(filepath.Join(want, "go", "bin", ExeName())) {
		t.Fatalf("BinaryIn(InstallDir()) = %q", got)
	}
}

func TestInstallDirLayoutWithoutEnv(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ARES_GO_SDK_DIR", "")
	t.Setenv("ARES_HOME", "")
	t.Setenv("USERPROFILE", home) // Windows: os.UserHomeDir
	t.Setenv("HOME", home)        // Unix: os.UserHomeDir
	if resolved, err := os.UserHomeDir(); err != nil || resolved == "" {
		t.Skip("нет домашнего каталога")
	}
	dir := InstallDir()
	want := filepath.Join(home, ".ares")
	if NormalizePathEntry(dir) != NormalizePathEntry(want) {
		t.Fatalf("InstallDir() = %q, want %q (на всех ОС ~/.ares)", dir, want)
	}
	// GOROOT после установки — <dir>/go, бинарник — <dir>/go/bin/go(.exe)
	wantBin := filepath.Join(dir, "go", "bin", ExeName())
	if got := BinaryIn(dir); NormalizePathEntry(got) != NormalizePathEntry(wantBin) {
		t.Errorf("BinaryIn(%q) = %q, want %q", dir, got, wantBin)
	}
}

func TestCandidatesFirstAndNoDuplicates(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sdk")
	t.Setenv("ARES_GO_SDK_DIR", dir)
	candidates := Candidates()
	if len(candidates) == 0 {
		t.Fatal("Candidates() пуст")
	}
	first := BinaryIn(InstallDir())
	if NormalizePathEntry(candidates[0]) != NormalizePathEntry(first) {
		t.Fatalf("первый кандидат = %q, want %q", candidates[0], first)
	}
	seen := map[string]bool{}
	for _, candidate := range candidates {
		key := NormalizePathEntry(candidate)
		if seen[key] {
			t.Errorf("дубликат в Candidates(): %q", candidate)
		}
		seen[key] = true
	}
}

func TestCandidatesContainLegacyPaths(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ARES_GO_SDK_DIR", "")
	t.Setenv("ARES_HOME", "")
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	if resolved, err := os.UserHomeDir(); err != nil || resolved == "" {
		t.Skip("нет домашнего каталога")
	}
	legacy := filepath.Join(home, ".ares", "sdk", "go", "bin", "go")
	if runtime.GOOS == "windows" {
		legacy = filepath.Join(home, "sdk", "go", "bin", "go.exe")
	}
	found := false
	for _, candidate := range Candidates() {
		if NormalizePathEntry(candidate) == NormalizePathEntry(legacy) {
			found = true
		}
	}
	if !found {
		t.Errorf("Candidates() не содержит legacy-путь %q: %v", legacy, Candidates())
	}
	if NormalizePathEntry(Candidates()[0]) == NormalizePathEntry(legacy) {
		t.Errorf("legacy-путь не должен быть первым кандидатом: %v", Candidates())
	}
	if !strings.HasSuffix(NormalizePathEntry(Candidates()[0]), NormalizePathEntry(filepath.Join(".ares", "go", "bin", ExeName()))) {
		t.Errorf("первый кандидат должен быть ~/.ares/go/bin/go(.exe): %v", Candidates()[0])
	}
}

func TestFindReturnsFakeInstallDirBinary(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sdk")
	fake := BinaryIn(dir)
	if err := os.MkdirAll(filepath.Dir(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fake, []byte("fake-go"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARES_GO_SDK_DIR", dir)
	t.Setenv("PATH", t.TempDir()) // убираем настоящий go из PATH
	t.Setenv("GOROOT", "")        // и из GOROOT
	got := Find()
	if got == "" {
		t.Fatalf("Find() = \"\", want %q", fake)
	}
	if NormalizePathEntry(got) != NormalizePathEntry(fake) {
		t.Fatalf("Find() = %q, want %q", got, fake)
	}
	if info, err := os.Stat(got); err != nil || info.IsDir() {
		t.Fatalf("Find() вернул несуществующий файл: %q (%v)", got, err)
	}
}

func TestFindResultExistsOrEmpty(t *testing.T) {
	// Без настройки окружения Find() может найти реальный Go — тогда это обязан быть существующий файл.
	t.Setenv("ARES_GO_SDK_DIR", filepath.Join(t.TempDir(), "empty-sdk"))
	got := Find()
	if got == "" {
		return
	}
	if info, err := os.Stat(got); err != nil || info.IsDir() {
		t.Fatalf("Find() вернул несуществующий файл: %q (%v)", got, err)
	}
}

func TestNormalizePathEntry(t *testing.T) {
	if got := NormalizePathEntry("  /usr/local/go/  "); got != "/usr/local/go" {
		t.Errorf("NormalizePathEntry = %q", got)
	}
	if runtime.GOOS == "windows" {
		if got := NormalizePathEntry(` C:\Program Files\Go\ `); got != `c:\program files\go` {
			t.Errorf("NormalizePathEntry (windows) = %q", got)
		}
	}
}
