package cli

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"ares/internal/interfaces/tui"
	"ares/internal/restart"
)

func testExeName(base string) string {
	if runtime.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}

func TestFinishTUILaunchesRestart(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	orig := restartLaunch
	t.Cleanup(func() {
		restartLaunch = orig
		_ = tui.ConsumeRestart()
	})
	_ = tui.ConsumeRestart()

	var got *restart.Request
	restartLaunch = func(req restart.Request) error {
		got = &req
		return nil
	}
	if code := finishTUI(3); code != 3 || got != nil {
		t.Fatalf("без запроса: code=%d got=%v", code, got)
	}

	tui.RequestRestart(restart.Request{Executable: "ares-new", Args: []string{"tui"}, Env: []string{"A=B"}})
	if code := finishTUI(7); code != 0 {
		t.Errorf("с перезапуском: code = %d, ожидалось 0", code)
	}
	if got == nil || got.Executable != "ares-new" || len(got.Args) != 1 || got.Args[0] != "tui" {
		t.Errorf("переданный запрос = %+v", got)
	}

	restartLaunch = func(restart.Request) error { return errors.New("boom") }
	tui.RequestRestart(restart.Request{Executable: "ares-new"})
	if code := finishTUI(0); code != 1 {
		t.Errorf("при ошибке запуска code = %d, ожидалось 1", code)
	}
}

func TestStartupCleanupRemovesAcceptedAndKeepsRunning(t *testing.T) {
	t.Setenv("ARES_LANG", "en")

	writeState := func(t *testing.T, root, phase string) (trialBin, stateFile string) {
		t.Helper()
		bin := filepath.Join(root, "bin")
		if err := os.MkdirAll(bin, 0o755); err != nil {
			t.Fatal(err)
		}
		trialBin = filepath.Join(bin, testExeName("ares-trial"))
		if err := os.WriteFile(trialBin, []byte("trial binary"), 0o755); err != nil {
			t.Fatal(err)
		}
		stateFile = filepath.Join(bin, "ares-trial.json")
		if err := os.WriteFile(stateFile, []byte(`{"phase":"`+phase+`"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		return trialBin, stateFile
	}

	root := t.TempDir()
	trialBin, stateFile := writeState(t, root, "accepted")
	startupCleanup(root)
	if _, err := os.Stat(trialBin); !os.IsNotExist(err) {
		t.Errorf("устаревший тестовый бинарник не удалён: %v", err)
	}
	if _, err := os.Stat(stateFile); !os.IsNotExist(err) {
		t.Errorf("файл состояния не удалён: %v", err)
	}

	root2 := t.TempDir()
	trialBin2, stateFile2 := writeState(t, root2, "running")
	startupCleanup(root2)
	if _, err := os.Stat(trialBin2); err != nil {
		t.Errorf("активный тестовый бинарник удалён: %v", err)
	}
	if _, err := os.Stat(stateFile2); err != nil {
		t.Errorf("состояние активного запуска удалено: %v", err)
	}
}
