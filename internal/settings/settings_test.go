package settings

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func TestOpenCreatesSQLiteDB(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "dir", "ares.db")
	d, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if d.Path() != path {
		t.Fatalf("Path() = %q, want %q", d.Path(), path)
	}
	if err := d.Set("k", "v"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if err := d.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if len(raw) < 16 || string(raw[:16]) != "SQLite format 3\x00" {
		t.Fatalf("file is not a SQLite DB, header=%q", raw[:min(len(raw), 16)])
	}

	// Verify through database/sql metadata too.
	db, err := sql.Open("sqlite", filepath.ToSlash(path))
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name='settings'`).Scan(&n); err != nil {
		t.Fatalf("sqlite_master: %v", err)
	}
	if n != 1 {
		t.Fatalf("settings table count = %d, want 1", n)
	}
	var row int
	if err := db.QueryRow(`SELECT count(*) FROM settings`).Scan(&row); err != nil || row != 1 {
		t.Fatalf("rows = %d, err=%v; want 1", row, err)
	}
}

func TestRoundTrip(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "ares.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer d.Close()

	if _, ok, err := d.Get("missing"); err != nil || ok {
		t.Fatalf("Get(missing) = ok=%v err=%v, want false/nil", ok, err)
	}
	if err := d.Set("a", "1"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if v, ok, err := d.Get("a"); err != nil || !ok || v != "1" {
		t.Fatalf("Get(a) = %q,%v,%v", v, ok, err)
	}
	// update
	if err := d.Set("a", "2"); err != nil {
		t.Fatalf("Set update: %v", err)
	}
	if v, _, _ := d.Get("a"); v != "2" {
		t.Fatalf("Get after update = %q, want 2", v)
	}
	// empty value allowed
	if err := d.Set("empty", ""); err != nil {
		t.Fatalf("Set empty value: %v", err)
	}
	if v, ok, err := d.Get("empty"); err != nil || !ok || v != "" {
		t.Fatalf("Get(empty) = %q,%v,%v", v, ok, err)
	}
	// SetMany
	if err := d.SetMany(map[string]string{"b": "20", "c": "30", "a": "updated"}); err != nil {
		t.Fatalf("SetMany: %v", err)
	}
	all, err := d.All()
	if err != nil {
		t.Fatalf("All: %v", err)
	}
	want := map[string]string{"a": "updated", "b": "20", "c": "30", "empty": ""}
	if len(all) != len(want) {
		t.Fatalf("All = %v, want %v", all, want)
	}
	for k, v := range want {
		if all[k] != v {
			t.Fatalf("All[%q] = %q, want %q", k, all[k], v)
		}
	}
	// Delete
	if err := d.Delete("a"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, ok, err := d.Get("a"); err != nil || ok {
		t.Fatalf("Get after Delete = ok=%v err=%v", ok, err)
	}
	if err := d.Delete("never-existed"); err != nil {
		t.Fatalf("Delete missing: %v", err)
	}
}

func TestEmptyKeyRejected(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "ares.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer d.Close()

	if _, _, err := d.Get(""); err == nil {
		t.Fatal("Get(\"\") should fail")
	}
	if err := d.Set("", "x"); err == nil {
		t.Fatal("Set(\"\", ...) should fail")
	}
	if err := d.Delete(""); err == nil {
		t.Fatal("Delete(\"\") should fail")
	}
	if err := d.SetMany(map[string]string{"ok": "1", "": "x"}); err == nil {
		t.Fatal("SetMany with empty key should fail")
	}
	// The failed SetMany must not have written anything (transaction rolled back / validated first).
	all, err := d.All()
	if err != nil {
		t.Fatalf("All: %v", err)
	}
	if len(all) != 0 {
		t.Fatalf("All = %v, want empty after failed SetMany", all)
	}
}

func TestPersistenceAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ares.db")
	d, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := d.Set("provider", "openai"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if err := d.SetMany(map[string]string{"model": "m", "lang": "ru"}); err != nil {
		t.Fatalf("SetMany: %v", err)
	}
	if err := d.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	d2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer d2.Close()
	all, err := d2.All()
	if err != nil {
		t.Fatalf("All: %v", err)
	}
	if len(all) != 3 || all["provider"] != "openai" || all["model"] != "m" || all["lang"] != "ru" {
		t.Fatalf("All after reopen = %v", all)
	}
}

func TestConcurrentAccess(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ares.db")
	d, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer d.Close()
	// Second handle on the same file exercises busy_timeout as well.
	d2, err := Open(path)
	if err != nil {
		t.Fatalf("Open second: %v", err)
	}
	defer d2.Close()

	var wg sync.WaitGroup
	errCh := make(chan error, 64)
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				key := fmt.Sprintf("k%d-%d", g, i)
				target := d
				if i%2 == 1 {
					target = d2
				}
				if err := target.Set(key, fmt.Sprintf("v%d", i)); err != nil {
					errCh <- err
					return
				}
				if v, ok, err := target.Get(key); err != nil {
					errCh <- err
					return
				} else if !ok || v != fmt.Sprintf("v%d", i) {
					errCh <- fmt.Errorf("Get(%s) = %q,%v", key, v, ok)
					return
				}
			}
		}(g)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent access error: %v", err)
	}
	all, err := d.All()
	if err != nil {
		t.Fatalf("All: %v", err)
	}
	if len(all) != 8*20 {
		t.Fatalf("row count = %d, want %d", len(all), 8*20)
	}
}

func TestOpenEmptyPath(t *testing.T) {
	if _, err := Open(""); err == nil {
		t.Fatal("Open(\"\") should fail")
	}
}

func TestPathWithLiteralSpecialChars(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a#b%c")
	path := filepath.Join(dir, "ares.db")
	d, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer d.Close()
	if err := d.Set("k", "v"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if v, ok, err := d.Get("k"); err != nil || !ok || v != "v" {
		t.Fatalf("Get = %q,%v,%v", v, ok, err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if len(raw) < 16 || string(raw[:16]) != "SQLite format 3\x00" {
		t.Fatalf("file at %s is not a SQLite DB", path)
	}
	// No stray percent-escaped sibling file/dir created.
	entries, err := os.ReadDir(filepath.Dir(dir))
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	for _, e := range entries {
		if e.Name() != filepath.Base(dir) {
			t.Fatalf("unexpected entry %q beside %q", e.Name(), filepath.Base(dir))
		}
	}
}

func TestPathWithQuestionMarkRejected(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a?b.db")
	if _, err := Open(path); err == nil {
		t.Fatal("Open with '?' in path should fail")
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("path with '?' must not be created")
	}
}

func TestFilePermissionsUnix(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file permissions not enforced on Windows")
	}
	path := filepath.Join(t.TempDir(), "ares.db")
	d, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer d.Close()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("file perm = %o, want 600", perm)
	}
}

func TestOpenCorruptDB(t *testing.T) {
	path := filepath.Join(t.TempDir(), "corrupt.db")
	if err := os.WriteFile(path, []byte("this is definitely not a sqlite database file, just garbage bytes 1234567890"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	d, err := Open(path)
	if err == nil {
		_ = d.Close()
		t.Fatal("Open on corrupt DB should fail")
	}
}

func TestApply(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "ares.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer d.Close()
	if err := d.SetMany(map[string]string{"a": "1", "b": "2", "c": "3"}); err != nil {
		t.Fatalf("SetMany: %v", err)
	}
	// updates + deletes together; deleting a missing key is a no-op.
	if err := d.Apply(map[string]string{"a": "10", "d": "4"}, []string{"b", "missing"}); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	all, err := d.All()
	if err != nil {
		t.Fatalf("All: %v", err)
	}
	want := map[string]string{"a": "10", "c": "3", "d": "4"}
	if len(all) != len(want) {
		t.Fatalf("All = %v, want %v", all, want)
	}
	for k, v := range want {
		if all[k] != v {
			t.Fatalf("All[%q] = %q, want %q", k, all[k], v)
		}
	}

	// Failed validation (empty key in updates or deletes) leaves the DB unchanged.
	for _, tc := range []struct {
		name    string
		updates map[string]string
		deletes []string
	}{
		{"empty update key", map[string]string{"x": "1", "": "bad"}, []string{"c"}},
		{"empty delete key", map[string]string{"x": "1"}, []string{"c", ""}},
	} {
		if err := d.Apply(tc.updates, tc.deletes); err == nil {
			t.Fatalf("%s: Apply should fail", tc.name)
		}
		got, err := d.All()
		if err != nil {
			t.Fatalf("All: %v", err)
		}
		if len(got) != len(want) {
			t.Fatalf("%s: DB changed: %v, want %v", tc.name, got, want)
		}
		for k, v := range want {
			if got[k] != v {
				t.Fatalf("%s: DB changed: %v, want %v", tc.name, got, want)
			}
		}
	}

	// Precedence: deletes applied first, then updates — update of the same key wins.
	if err := d.Apply(map[string]string{"c": "new"}, []string{"c"}); err != nil {
		t.Fatalf("Apply delete+update: %v", err)
	}
	if v, ok, err := d.Get("c"); err != nil || !ok || v != "new" {
		t.Fatalf("Get(c) = %q,%v,%v, want new/true/nil", v, ok, err)
	}
}

func TestOpenEnablesWAL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ares.db")
	d, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer d.Close()
	var mode string
	if err := d.db.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil {
		t.Fatalf("PRAGMA journal_mode: %v", err)
	}
	if !strings.EqualFold(mode, "wal") {
		t.Fatalf("journal_mode = %q, want wal", mode)
	}
	var busy int
	if err := d.db.QueryRow(`PRAGMA busy_timeout`).Scan(&busy); err != nil {
		t.Fatalf("PRAGMA busy_timeout: %v", err)
	}
	if busy != 5000 {
		t.Fatalf("busy_timeout = %d, want 5000", busy)
	}
}

func TestTwoInstancesSeeFreshDataInWAL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ares.db")
	s1, err := Open(path)
	if err != nil {
		t.Fatalf("Open s1: %v", err)
	}
	defer s1.Close()
	s2, err := Open(path)
	if err != nil {
		t.Fatalf("Open s2: %v", err)
	}
	defer s2.Close()
	for i := 0; i < 20; i++ {
		k1 := fmt.Sprintf("s1-%d", i)
		if err := s1.Set(k1, "v1"); err != nil {
			t.Fatalf("s1.Set: %v", err)
		}
		if v, ok, err := s2.Get(k1); err != nil || !ok || v != "v1" {
			t.Fatalf("s2.Get(%s) = %q,%v,%v", k1, v, ok, err)
		}
		k2 := fmt.Sprintf("s2-%d", i)
		if err := s2.Set(k2, "v2"); err != nil {
			t.Fatalf("s2.Set: %v", err)
		}
		if v, ok, err := s1.Get(k2); err != nil || !ok || v != "v2" {
			t.Fatalf("s1.Get(%s) = %q,%v,%v", k2, v, ok, err)
		}
	}
	all, err := s1.All()
	if err != nil {
		t.Fatalf("All: %v", err)
	}
	if len(all) != 40 {
		t.Fatalf("rows = %d, want 40", len(all))
	}
	if err := s1.Close(); err != nil {
		t.Fatalf("s1.Close: %v", err)
	}
	if err := s2.Close(); err != nil {
		t.Fatalf("s2.Close: %v", err)
	}
}
