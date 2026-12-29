package fsutil

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAcquireFileLockTimeout(t *testing.T) {
	path := filepath.Join(t.TempDir(), "locks", "test.lock")
	release, err := AcquireFileLock(path, 5*time.Second)
	if err != nil {
		t.Fatalf("first lock: %v", err)
	}
	defer release()
	// Второй handle в этом же процессе конфликтует с первым: должен истечь таймаут.
	start := time.Now()
	_, err = AcquireFileLock(path, 100*time.Millisecond)
	if err == nil {
		t.Fatal("second blocking lock should time out")
	}
	if !errors.Is(err, ErrFileLockTimeout) {
		t.Fatalf("err = %v, want ErrFileLockTimeout", err)
	}
	if errors.Is(err, ErrFileLockBusy) {
		t.Fatalf("blocking timeout must not be ErrFileLockBusy: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("timeout wait took %v, want ~100ms", elapsed)
	}
}

func TestTryFileLockBusyAndRelease(t *testing.T) {
	path := filepath.Join(t.TempDir(), "locks", "turn.lock")
	release, err := TryFileLock(path)
	if err != nil {
		t.Fatalf("first try lock: %v", err)
	}
	if _, err := TryFileLock(path); err == nil {
		t.Fatal("second try lock should fail while held")
	} else if !errors.Is(err, ErrFileLockBusy) {
		t.Fatalf("err = %v, want ErrFileLockBusy", err)
	}
	release()
	release() // повторный release безопасен (sync.Once)
	release2, err := TryFileLock(path)
	if err != nil {
		t.Fatalf("try lock after release: %v", err)
	}
	release2()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("lock file must remain after release: %v", err)
	}
}
