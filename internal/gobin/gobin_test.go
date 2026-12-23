package gobin

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestInstallDirHonorsEnv(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "custom-sdk")
	t.Setenv("ARES_GO_SDK_DIR", dir)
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

func TestInstallDirLayoutWithoutEnv(t *testing.T) {
	t.Setenv("ARES_GO_SDK_DIR", "")
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skip("нет домашнего каталога")
	}
	dir := InstallDir()
	want := filepath.Join(home, ".ares", "sdk")
	if runtime.GOOS == "windows" {
		want = filepath.Join(home, "sdk")
	}
	if NormalizePathEntry(dir) != NormalizePathEntry(want) {
		t.Errorf("InstallDir() = %q, want %q", dir, want)
	}
	wantBin := filepath.Join(dir, "go", "bin", ExeName())
	if got := BinaryIn(dir); got != wantBin {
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
