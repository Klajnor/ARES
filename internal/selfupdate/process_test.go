package selfupdate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Отменённый до запуска контекст не должен порождать процесс и его побочные эффекты.
func TestRunProcessEnvCanceledBeforeStartDoesNotSpawn(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "marker.txt")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	var name string
	var args []string
	if runtimeIsWindows() {
		name = "powershell"
		args = []string{"-NoProfile", "-NonInteractive", "-Command", "Set-Content -Path '" + marker + "' -Value x"}
	} else {
		name = "sh"
		args = []string{"-c", "printf x > '" + marker + "'"}
	}
	res, err := RunProcessEnv(ctx, name, args, dir, 5*time.Second, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if res.ExitCode != 0 || res.TimedOut || res.Stdout != "" || res.Stderr != "" {
		t.Errorf("res = %+v, want zero result", res)
	}
	if _, serr := os.Stat(marker); serr == nil {
		t.Error("процесс был запущен на отменённом контексте: маркер создан")
	}
}

// Отмена во время работы уже запущенного процесса по-прежнему убивает его и возвращает ошибку.
func TestRunProcessEnvCanceledDuringRunKillsProcess(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	timer := time.AfterFunc(150*time.Millisecond, cancel)
	defer timer.Stop()
	defer cancel()

	var name string
	var args []string
	if runtimeIsWindows() {
		name = "powershell"
		args = []string{"-NoProfile", "-NonInteractive", "-Command", "Start-Sleep -Seconds 15"}
	} else {
		name = "sh"
		args = []string{"-c", "sleep 15"}
	}
	begin := time.Now()
	res, err := RunProcessEnv(ctx, name, args, dir, 30*time.Second, nil)
	if err == nil {
		t.Fatalf("ожидалась ошибка отмены, res=%+v", res)
	}
	if res.TimedOut {
		t.Error("TimedOut = true при отмене ctx (не таймауте)")
	}
	if elapsed := time.Since(begin); elapsed > 10*time.Second {
		t.Fatalf("процесс не был убит при отмене ctx: %v", elapsed)
	}
}
