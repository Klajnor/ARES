//go:build windows

package selfupdate

import (
	"os"
	"os/exec"
	"testing"
	"time"
)

// TestKillPIDStopsChildProcess: KillPID останавливает реальный дочерний процесс и
// корректно закрывает handle (pid <= 0 — no-op).
func TestKillPIDStopsChildProcess(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestRunProcessSleepHelper$")
	cmd.Env = append(os.Environ(), "ARES_RUNPROCESS_SLEEP_MS=30000")
	if err := cmd.Start(); err != nil {
		t.Fatalf("start helper: %v", err)
	}
	pid := cmd.Process.Pid

	deadline := time.Now().Add(5 * time.Second)
	for !ProcessAlive(pid) {
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			t.Fatalf("helper (pid %d) не стал живым за 5 с", pid)
		}
		time.Sleep(50 * time.Millisecond)
	}

	if err := KillPID(pid); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("KillPID(%d): %v", pid, err)
	}

	// Авторитетная проверка завершения — cmd.Wait (после него handle потомка
	// закрыт и ProcessAlive(pid) снова достоверен).
	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()
	select {
	case <-waited:
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		<-waited
		t.Fatalf("процесс %d не завершился за 5 с после KillPID", pid)
	}

	deadline = time.Now().Add(5 * time.Second)
	for ProcessAlive(pid) {
		if time.Now().After(deadline) {
			t.Fatalf("процесс %d всё ещё числится живым через 5 с после KillPID", pid)
		}
		time.Sleep(50 * time.Millisecond)
	}

	if err := KillPID(0); err != nil {
		t.Errorf("KillPID(0) = %v, want nil", err)
	}
	if err := KillPID(-1); err != nil {
		t.Errorf("KillPID(-1) = %v, want nil", err)
	}
}
