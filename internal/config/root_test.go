package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSrcDirPrecedence(t *testing.T) {
	home := filepath.Join(t.TempDir(), "ares-home")
	// ARES_HOME → <ARES_HOME>/src
	got := SrcDir(map[string]string{"ARES_HOME": home})
	wantHome, err := filepath.Abs(home)
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Join(wantHome, "src") {
		t.Errorf("SrcDir(ARES_HOME) = %q, want %q", got, filepath.Join(wantHome, "src"))
	}
	// ARES_SRC_DIR перекрывает ARES_HOME
	custom := filepath.Join(t.TempDir(), "my-src")
	got = SrcDir(map[string]string{"ARES_HOME": home, "ARES_SRC_DIR": "  " + custom + "  "})
	wantCustom, err := filepath.Abs(custom)
	if err != nil {
		t.Fatal(err)
	}
	if got != wantCustom {
		t.Errorf("SrcDir(ARES_SRC_DIR) = %q, want %q", got, wantCustom)
	}
}

func TestSrcDirDefaultIsHomeAresSrc(t *testing.T) {
	// Без ARES_HOME/ARES_SRC_DIR каталог исходников — <домашний каталог>/.ares/src.
	old := map[string]*string{}
	for _, key := range []string{"ARES_HOME", "ARES_SRC_DIR", "USERPROFILE", "HOME"} {
		if v, ok := os.LookupEnv(key); ok {
			old[key] = &v
		} else {
			old[key] = nil
		}
	}
	t.Cleanup(func() {
		for key, v := range old {
			if v == nil {
				_ = os.Unsetenv(key)
			} else {
				_ = os.Setenv(key, *v)
			}
		}
	})
	home := t.TempDir()
	_ = os.Unsetenv("ARES_HOME")
	_ = os.Unsetenv("ARES_SRC_DIR")
	_ = os.Setenv("USERPROFILE", home)
	_ = os.Setenv("HOME", home)
	if resolved, err := os.UserHomeDir(); err != nil || resolved == "" {
		t.Skip("нет домашнего каталога")
	}
	want := filepath.Join(home, ".ares", "src")
	if got := SrcDir(map[string]string{}); got != want {
		t.Errorf("SrcDir() = %q, want %q", got, want)
	}
}

func TestResolveRootDirUsesSrcDirOutsideRepo(t *testing.T) {
	home := filepath.Join(t.TempDir(), "ares-home")
	srcRoot := filepath.Join(home, "src")
	if err := os.MkdirAll(srcRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcRoot, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// cwd вне репозитория ARES (каталог без go.mod) — корнем становится ~/.ares/src
	outside := t.TempDir()
	t.Setenv("ARES_HOME", home)
	t.Setenv("ARES_SRC_DIR", "")
	t.Chdir(outside)
	got := ResolveRootDir(map[string]string{"ARES_HOME": home})
	if !strings.EqualFold(got, srcRoot) {
		t.Fatalf("ResolveRootDir = %q, want %q", got, srcRoot)
	}
}

func TestResolveRootDirPrefersCwdRepo(t *testing.T) {
	home := filepath.Join(t.TempDir(), "ares-home")
	srcRoot := filepath.Join(home, "src")
	if err := os.MkdirAll(srcRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcRoot, "go.mod"), []byte("module ares\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cwdRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(cwdRoot, "go.mod"), []byte("module ares\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARES_HOME", home)
	t.Chdir(cwdRoot)
	if got := ResolveRootDir(map[string]string{"ARES_HOME": home}); !strings.EqualFold(got, cwdRoot) {
		t.Fatalf("ResolveRootDir = %q, want cwd-репозиторий %q", got, cwdRoot)
	}
}

func TestResolveRootDirFallsBackToCwd(t *testing.T) {
	home := filepath.Join(t.TempDir(), "ares-home") // src отсутствует
	outside := t.TempDir()
	// подъём вверх по temp-каталогу может найти go.mod выше — пропускаем тест в этом случае
	if _, ok := FindRootUp(outside); ok {
		t.Skip("над временным каталогом есть go.mod module ares")
	}
	t.Setenv("ARES_HOME", home)
	t.Chdir(outside)
	got := ResolveRootDir(map[string]string{"ARES_HOME": home})
	if !strings.EqualFold(got, outside) {
		t.Fatalf("ResolveRootDir = %q, want cwd %q", got, outside)
	}
}
