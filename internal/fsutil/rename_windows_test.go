//go:build windows

package fsutil

import (
	"errors"
	"fmt"
	"os"
	"syscall"
	"testing"
	"time"
)

func TestIsRetryableRenameError(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"access denied", &os.LinkError{Op: "rename", Old: "a", New: "b", Err: syscall.ERROR_ACCESS_DENIED}, true},
		{"sharing violation", &os.LinkError{Op: "rename", Old: "a", New: "b", Err: errorSharingViolation}, true},
		{"lock violation", &os.LinkError{Op: "rename", Old: "a", New: "b", Err: errorLockViolation}, true},
		{"wrapped sharing", fmt.Errorf("wrap: %w", &os.LinkError{Op: "rename", Old: "a", New: "b", Err: errorSharingViolation}), true},
		{"file not found", &os.LinkError{Op: "rename", Old: "a", New: "b", Err: syscall.ERROR_FILE_NOT_FOUND}, false},
		{"other error", errors.New("x"), false},
		{"nil", nil, false},
	}
	for _, tc := range cases {
		if got := isRetryableRenameError(tc.err); got != tc.want {
			t.Errorf("%s: isRetryableRenameError = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestRenameFileAtomicRetriesTransientErrors(t *testing.T) {
	origAttempt, origDeadline := renameAttempt, renameRetryDeadline
	origInitial, origMax := renameRetryInitial, renameRetryMax
	t.Cleanup(func() {
		renameAttempt = origAttempt
		renameRetryDeadline = origDeadline
		renameRetryInitial = origInitial
		renameRetryMax = origMax
	})
	renameRetryDeadline = 300 * time.Millisecond
	renameRetryInitial = 1 * time.Millisecond
	renameRetryMax = 2 * time.Millisecond
	attempts := 0
	renameAttempt = func(oldpath, newpath string) error {
		attempts++
		if attempts <= 3 {
			errno := errorSharingViolation
			if attempts%2 == 0 {
				errno = syscall.ERROR_ACCESS_DENIED
			}
			return &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: errno}
		}
		return nil
	}
	if err := renameFileAtomic("a", "b"); err != nil {
		t.Fatalf("renameFileAtomic: %v", err)
	}
	if attempts != 4 {
		t.Errorf("attempts = %d, want 4", attempts)
	}
}

func TestRenameFileAtomicNonRetryableAndDeadline(t *testing.T) {
	origAttempt, origDeadline := renameAttempt, renameRetryDeadline
	origInitial, origMax := renameRetryInitial, renameRetryMax
	t.Cleanup(func() {
		renameAttempt = origAttempt
		renameRetryDeadline = origDeadline
		renameRetryInitial = origInitial
		renameRetryMax = origMax
	})
	renameRetryDeadline = 300 * time.Millisecond
	renameRetryInitial = 1 * time.Millisecond
	renameRetryMax = 2 * time.Millisecond

	// (a) невременная ошибка — одна попытка, без ретраев.
	attempts := 0
	renameAttempt = func(oldpath, newpath string) error {
		attempts++
		return &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: syscall.ERROR_FILE_NOT_FOUND}
	}
	if err := renameFileAtomic("a", "b"); err == nil {
		t.Fatal("ожидалась ошибка невременного rename")
	}
	if attempts != 1 {
		t.Errorf("attempts = %d, want 1", attempts)
	}

	// (b) временная ошибка до дедлайна — несколько попыток, затем последняя ошибка.
	attempts = 0
	renameRetryDeadline = 30 * time.Millisecond
	renameAttempt = func(oldpath, newpath string) error {
		attempts++
		return &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: syscall.ERROR_ACCESS_DENIED}
	}
	start := time.Now()
	err := renameFileAtomic("a", "b")
	if err == nil {
		t.Fatal("ожидалась ошибка по истечении дедлайна")
	}
	if !errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
		t.Errorf("err = %v, want ERROR_ACCESS_DENIED", err)
	}
	if attempts <= 1 {
		t.Errorf("attempts = %d, want > 1", attempts)
	}
	if elapsed := time.Since(start); elapsed >= time.Second {
		t.Errorf("прошло %v, ожидалось < 1s", elapsed)
	}
}
