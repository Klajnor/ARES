package settings

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// TestOpenConcurrentFreshDatabaseSingleProcess: 16 горутин одновременно (по барьеру)
// открывают один и тот же ещё не существующий ares.db, пишут каждая свой ключ и
// закрывают базу. Без openDDLmu + retry на SQLITE_BUSY часть открытий падает на
// CREATE TABLE / journal_mode(WAL); после фикса — ни одной ошибки и все 16 ключей на месте.
func TestOpenConcurrentFreshDatabaseSingleProcess(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ares.db")
	const n = 16
	start := make(chan struct{})
	var wg sync.WaitGroup
	errCh := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			db, err := Open(path)
			if err != nil {
				errCh <- fmt.Errorf("open[%d]: %w", i, err)
				return
			}
			if err := db.Set(fmt.Sprintf("k-%d", i), fmt.Sprintf("v%d", i)); err != nil {
				errCh <- fmt.Errorf("set[%d]: %w", i, err)
			}
			if err := db.Close(); err != nil {
				errCh <- fmt.Errorf("close[%d]: %w", i, err)
			}
		}(i)
	}
	close(start)
	wg.Wait()
	close(errCh)
	var errs []string
	for err := range errCh {
		errs = append(errs, err.Error())
	}
	if len(errs) > 0 {
		t.Fatalf("параллельный Open на новом ares.db: %d ошибок:\n%s", len(errs), strings.Join(errs, "\n"))
	}
	db, err := Open(path)
	if err != nil {
		t.Fatalf("повторный Open: %v", err)
	}
	defer db.Close()
	for i := 0; i < n; i++ {
		key := fmt.Sprintf("k-%d", i)
		got, ok, err := db.Get(key)
		if err != nil || !ok {
			t.Errorf("Get(%s): ok=%v err=%v", key, ok, err)
			continue
		}
		if want := fmt.Sprintf("v%d", i); got != want {
			t.Errorf("Get(%s) = %q, want %q", key, got, want)
		}
	}
}

func TestIsSQLiteBusy(t *testing.T) {
	for _, msg := range []string{
		"settings: создать таблицу settings: database is locked (5) (SQLITE_BUSY)",
		"SQLITE_BUSY: database is locked",
	} {
		if !isSQLiteBusy(fmt.Errorf("%s", msg)) {
			t.Errorf("isSQLiteBusy(%q) = false, want true", msg)
		}
	}
	for _, msg := range []string{"", "syntax error", "permission denied", "disk I/O error"} {
		if isSQLiteBusy(fmt.Errorf("%s", msg)) {
			t.Errorf("isSQLiteBusy(%q) = true, want false", msg)
		}
	}
	if isSQLiteBusy(nil) {
		t.Error("isSQLiteBusy(nil) = true")
	}
}
