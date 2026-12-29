package selfupdate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestRunProcessSleepHelper — хелпер-подпроцесс: спит ARES_RUNPROCESS_SLEEP_MS миллисекунд и выходит.
func TestRunProcessSleepHelper(t *testing.T) {
	raw := os.Getenv("ARES_RUNPROCESS_SLEEP_MS")
	if raw == "" {
		return
	}
	ms, err := strconv.Atoi(raw)
	if err != nil || ms < 0 {
		os.Exit(2)
	}
	time.Sleep(time.Duration(ms) * time.Millisecond)
	os.Exit(0)
}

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
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if res.TimedOut {
		t.Error("TimedOut = true при отмене ctx (не таймауте)")
	}
	var exitErr *ExitError
	if errors.As(err, &exitErr) {
		t.Errorf("err = %v, want not *ExitError при отмене ctx", err)
	}
	if elapsed := time.Since(begin); elapsed > 10*time.Second {
		t.Fatalf("процесс не был убит при отмене ctx: %v", elapsed)
	}
}

// Таймаут: ошибка оборачивает и ErrTimeout, и context.DeadlineExceeded, TimedOut = true.
func TestRunProcessTimeoutWrapsErrTimeoutAndDeadline(t *testing.T) {
	dir := t.TempDir()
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
	res, err := RunProcess(context.Background(), name, args, dir, 500*time.Millisecond)
	if !res.TimedOut {
		t.Errorf("TimedOut = false, res=%+v err=%v", res, err)
	}
	if !errors.Is(err, ErrTimeout) {
		t.Errorf("errors.Is(err, ErrTimeout) = false, err = %v", err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("errors.Is(err, context.DeadlineExceeded) = false, err = %v", err)
	}
	if elapsed := time.Since(begin); elapsed > 10*time.Second {
		t.Fatalf("процесс не был убит по таймауту: %v", elapsed)
	}
}

// Отмена ctx, когда kill не убивает процесс: ожидание после kill ограничено killWaitTimeout,
// возвращается context.Canceled с деталью о незавершившемся процессе, а не *ExitError.
func TestRunProcessCancelReturnsCtxErrorWhenKillFails(t *testing.T) {
	origKill := killProcessTreeFn
	origWait := killWaitTimeout
	t.Cleanup(func() {
		killProcessTreeFn = origKill
		killWaitTimeout = origWait
	})
	helperPID := 0
	killProcessTreeFn = func(p *os.Process) error {
		if p != nil {
			helperPID = p.Pid
		}
		return nil
	}
	killWaitTimeout = 200 * time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	timer := time.AfterFunc(100*time.Millisecond, cancel)
	defer timer.Stop()

	begin := time.Now()
	res, err := RunProcessEnv(ctx, os.Args[0], []string{"-test.run=^TestRunProcessSleepHelper$"}, t.TempDir(), 30*time.Second, []string{"ARES_RUNPROCESS_SLEEP_MS=800"})
	elapsed := time.Since(begin)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if res.TimedOut {
		t.Error("TimedOut = true при отмене ctx")
	}
	var exitErr *ExitError
	if errors.As(err, &exitErr) {
		t.Errorf("err = %v, want not *ExitError", err)
	}
	if !strings.Contains(err.Error(), "не завершился") {
		t.Errorf("нет детали о незавершившемся процессе: %v", err)
	}
	if elapsed > 1200*time.Millisecond {
		t.Fatalf("ждали завершения процесса вместо killWaitTimeout: %v", elapsed)
	}
	// Helper не убит (kill — no-op) и доживает свой сон; дождёмся его выхода, чтобы
	// TempDir cleanup и фоновый cmd.Wait завершились без гонок.
	if helperPID > 0 {
		deadline := time.Now().Add(5 * time.Second)
		for ProcessAlive(helperPID) && time.Now().Before(deadline) {
			time.Sleep(50 * time.Millisecond)
		}
	}
}

// Ошибка kill не маскирует context.Canceled и попадает в детали.
func TestRunProcessCancelKillErrorDetailKeepsContextErr(t *testing.T) {
	origKill := killProcessTreeFn
	origWait := killWaitTimeout
	t.Cleanup(func() {
		killProcessTreeFn = origKill
		killWaitTimeout = origWait
	})
	killProcessTreeFn = func(p *os.Process) error {
		_ = killProcessTree(p)
		return errors.New("kill boom")
	}
	killWaitTimeout = 5 * time.Second

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	timer := time.AfterFunc(100*time.Millisecond, cancel)
	defer timer.Stop()

	begin := time.Now()
	res, err := RunProcessEnv(ctx, os.Args[0], []string{"-test.run=^TestRunProcessSleepHelper$"}, t.TempDir(), 30*time.Second, []string{"ARES_RUNPROCESS_SLEEP_MS=15000"})
	elapsed := time.Since(begin)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if !strings.Contains(err.Error(), "kill boom") {
		t.Errorf("нет детали ошибки kill: %v", err)
	}
	if res.TimedOut {
		t.Error("TimedOut = true при отмене ctx")
	}
	var exitErr *ExitError
	if errors.As(err, &exitErr) {
		t.Errorf("err = %v, want not *ExitError", err)
	}
	if elapsed > 5*time.Second {
		t.Fatalf("возврат после отмены занял слишком долго: %v", elapsed)
	}
}
