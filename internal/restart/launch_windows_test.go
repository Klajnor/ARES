//go:build windows

package restart

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestLaunchReturnsPromptly: успешный запуск процесса возвращает nil сразу и не зависает.
func TestLaunchReturnsPromptly(t *testing.T) {
	done := make(chan error, 1)
	go func() {
		done <- Launch(Request{
			Executable: "cmd",
			Args:       []string{"/c", "exit", "0"},
			Env:        os.Environ(),
			Dir:        t.TempDir(),
		})
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Launch: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Launch завис")
	}
}

// TestLaunchPassesDirEnvArgs: дочерний процесс получает Dir, Env и Args.
func TestLaunchPassesDirEnvArgs(t *testing.T) {
	dir := t.TempDir()
	env := append(os.Environ(), "ARES_RESTART_TEST=restart-ok")
	if err := Launch(Request{
		Executable: "cmd",
		Args:       []string{"/c", "echo", "%ARES_RESTART_TEST%>marker.txt"},
		Env:        env,
		Dir:        dir,
	}); err != nil {
		t.Fatalf("Launch: %v", err)
	}
	marker := filepath.Join(dir, "marker.txt")
	deadline := time.Now().Add(5 * time.Second)
	for {
		data, err := os.ReadFile(marker)
		if err == nil {
			got := strings.TrimSpace(string(data))
			if got == "restart-ok" {
				return
			}
			// Файл мог быть создан редиректом до записи echo — ждём содержимое.
			if got != "" {
				t.Fatalf("marker.txt = %q, ожидалось restart-ok", got)
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("дочерний процесс не записал marker.txt за 5s: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
