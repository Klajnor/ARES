//go:build windows

package builtin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPathLockKeyWindowsNormalization(t *testing.T) {
	tmp := t.TempDir()

	t.Run("8.3 short name", func(t *testing.T) {
		longDir := filepath.Join(t.TempDir(), "LongDirectoryNameForRotation")
		if err := os.MkdirAll(longDir, 0o755); err != nil {
			t.Fatal(err)
		}
		longFile := filepath.Join(longDir, "some-long-file-name.txt")
		if err := os.WriteFile(longFile, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		shortDir := winShortPath(t, longDir)
		if shortDir == longDir || !strings.Contains(shortDir, "~") {
			t.Skipf("8.3 short names unavailable for %s: %s", longDir, shortDir)
		}
		shortFile := filepath.Join(shortDir, "some-long-file-name.txt")
		if got, want := pathLockKey(shortFile), pathLockKey(longFile); got != want {
			t.Errorf("pathLockKey(short)=%q != pathLockKey(long)=%q", got, want)
		}
	})

	t.Run("trailing space component", func(t *testing.T) {
		sub := filepath.Join(tmp, "sub")
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(sub, "f.txt"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		want := pathLockKey(filepath.Join(sub, "f.txt"))
		if got := pathLockKey(filepath.Join(tmp, "sub ", "f.txt")); got != want {
			t.Errorf("pathLockKey with trailing space = %q, want %q", got, want)
		}
	})

	t.Run("case insensitive", func(t *testing.T) {
		sub := filepath.Join(tmp, "case")
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(sub, "f.txt")
		if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if got, want := pathLockKey(strings.ToUpper(file)), pathLockKey(file); got != want {
			t.Errorf("pathLockKey(upper)=%q != pathLockKey(lower)=%q", got, want)
		}
	})
}
