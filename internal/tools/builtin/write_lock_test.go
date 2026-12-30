package builtin

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPathLockKeyCanonical(t *testing.T) {
	tmp := t.TempDir()
	sub := filepath.Join(tmp, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(sub, "f.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	want := pathLockKey(file)
	if got := pathLockKey(filepath.Join(sub, ".", "f.txt")); got != want {
		t.Errorf("pathLockKey with dot = %q, want %q", got, want)
	}
	if got := pathLockKey(filepath.Join(tmp, "sub", "..", "sub", "f.txt")); got != want {
		t.Errorf("pathLockKey with .. = %q, want %q", got, want)
	}
	// Несуществующий файл без ссылок: лексическая нормализация.
	if got, wantNew := pathLockKey(filepath.Join(sub, "a", "..", "new.txt")), pathLockKey(filepath.Join(sub, "new.txt")); got != wantNew {
		t.Errorf("pathLockKey nonexistent with .. = %q, want %q", got, wantNew)
	}

	link := filepath.Join(tmp, "link")
	makeJunction(t, sub, link)
	if got := pathLockKey(filepath.Join(link, "f.txt")); got != want {
		t.Errorf("pathLockKey via junction = %q, want %q", got, want)
	}
	if got, wantNew := pathLockKey(filepath.Join(link, "new.txt")), pathLockKey(filepath.Join(sub, "new.txt")); got != wantNew {
		t.Errorf("pathLockKey nonexistent via junction = %q, want %q", got, wantNew)
	}
}

func TestWithPathWriteLockSerializesSameFileSpellings(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("unsupported platform for junction/symlink lock test")
	}
	tmp := t.TempDir()
	sub := filepath.Join(tmp, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	realFile := filepath.Join(sub, "f.txt")
	if err := os.WriteFile(realFile, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(tmp, "link")
	makeJunction(t, sub, link)
	linkFile := filepath.Join(link, "f.txt")

	entered := make(chan struct{})
	release := make(chan struct{})
	firstDone := make(chan struct{})
	go func() {
		defer close(firstDone)
		_ = withPathWriteLock(realFile, func() error {
			close(entered)
			<-release
			return nil
		})
	}()
	<-entered

	secondEntered := make(chan struct{})
	go func() {
		_ = withPathWriteLock(linkFile, func() error {
			close(secondEntered)
			return nil
		})
	}()
	select {
	case <-secondEntered:
		t.Fatal("second spelling of the same file entered the critical section while the lock was held")
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	select {
	case <-secondEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("second spelling did not enter after release")
	}
	<-firstDone
}

func TestPathWriteLocksMapNoGrowth(t *testing.T) {
	tmp := t.TempDir()
	for i := 0; i < 50; i++ {
		p := filepath.Join(tmp, fmt.Sprintf("f%d.txt", i))
		if err := withPathWriteLock(p, func() error { return nil }); err != nil {
			t.Fatal(err)
		}
	}
	pathLocksMu.Lock()
	n := len(pathLocks)
	pathLocksMu.Unlock()
	if n != 0 {
		t.Fatalf("pathLocks len = %d after sequential locks, want 0", n)
	}

	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				if i%2 == 0 {
					_ = withPathWriteLock(filepath.Join(tmp, "shared.txt"), func() error { return nil })
				} else {
					_ = withPathWriteLock(filepath.Join(tmp, fmt.Sprintf("g%d_%d.txt", g, i)), func() error { return nil })
				}
			}
		}(g)
	}
	wg.Wait()
	pathLocksMu.Lock()
	n = len(pathLocks)
	pathLocksMu.Unlock()
	if n != 0 {
		t.Fatalf("pathLocks len = %d after concurrent locks, want 0", n)
	}
}

func TestPathWriteLockMutualExclusion(t *testing.T) {
	tmp := t.TempDir()
	p := filepath.Join(tmp, "mutex.txt")
	var inCritical, counter atomic.Int32
	var overlap atomic.Bool
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				_ = withPathWriteLock(p, func() error {
					if inCritical.Add(1) != 1 {
						overlap.Store(true)
					}
					runtime.Gosched()
					time.Sleep(50 * time.Microsecond)
					inCritical.Add(-1)
					counter.Add(1)
					return nil
				})
			}
		}()
	}
	wg.Wait()
	if overlap.Load() {
		t.Error("critical section overlapped: per-path mutex is not exclusive")
	}
	if got := counter.Load(); got != 160 {
		t.Errorf("counter = %d, want 160", got)
	}
}
