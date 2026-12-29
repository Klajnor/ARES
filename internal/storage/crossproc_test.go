package storage

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ares/internal/llm"
)

const crossProcTestTimeout = 20 * time.Second

// TestCrossProcLockHelper — дочерний процесс для межпроцессных тестов ниже.
// Режим задаётся ARES_TEST_STORAGE_HELPER; без него тест пропускается.
func TestCrossProcLockHelper(t *testing.T) {
	mode := os.Getenv("ARES_TEST_STORAGE_HELPER")
	if mode == "" {
		t.Skip("helper process only")
	}
	dataDir := os.Getenv("ARES_TEST_STORAGE_DIR")
	sessionID := os.Getenv("ARES_TEST_STORAGE_SESSION")
	switch mode {
	case "hold-storage-lock":
		release, err := acquireBlockingFileLock(filepath.Join(dataDir, "locks", "storage.lock"), fileLockTimeout)
		if err != nil {
			t.Fatalf("acquire storage lock: %v", err)
		}
		_, _ = fmt.Fprintln(os.Stdout, "READY")
		_, _ = io.Copy(io.Discard, os.Stdin)
		release()
	case "hold-turn-lock":
		release, err := New(dataDir).AcquireSessionTurnLock(sessionID)
		if err != nil {
			t.Fatalf("AcquireSessionTurnLock: %v", err)
		}
		_, _ = fmt.Fprintln(os.Stdout, "READY")
		_, _ = io.Copy(io.Discard, os.Stdin)
		release()
	case "add-favorites":
		root := os.Getenv("ARES_TEST_STORAGE_ROOT")
		count := 0
		_, _ = fmt.Sscanf(os.Getenv("ARES_TEST_STORAGE_COUNT"), "%d", &count)
		st := New(dataDir)
		_, _ = fmt.Fprintln(os.Stdout, "READY")
		_, _ = io.Copy(io.Discard, os.Stdin)
		for i := 0; i < count; i++ {
			path := filepath.Join(root, fmt.Sprintf("helper-%d", i))
			if _, err := st.AddFavorite(path); err != nil {
				t.Fatalf("helper AddFavorite %d: %v", i, err)
			}
		}
	case "append-messages":
		count := 0
		_, _ = fmt.Sscanf(os.Getenv("ARES_TEST_STORAGE_COUNT"), "%d", &count)
		tag := os.Getenv("ARES_TEST_STORAGE_TAG")
		st := New(dataDir)
		_, _ = fmt.Fprintln(os.Stdout, "READY")
		_, _ = io.Copy(io.Discard, os.Stdin)
		for i := 0; i < count; i++ {
			msg := llm.Message{Role: "user", Content: fmt.Sprintf("helper %s #%d", tag, i)}
			if err := st.AddMessage(sessionID, msg); err != nil {
				t.Fatalf("helper AddMessage %d: %v", i, err)
			}
		}
	default:
		t.Fatalf("unknown helper mode %q", mode)
	}
}

// startCrossProcHelper запускает дочерний тест-бинарник в заданном режиме и ждёт READY.
func startCrossProcHelper(t *testing.T, mode string, extraEnv ...string) (cmd *exec.Cmd, stdin io.WriteCloser, wait func() error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), crossProcTestTimeout)
	t.Cleanup(cancel)
	cmd = exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCrossProcLockHelper$", "-test.v")
	cmd.Env = append(os.Environ(), append([]string{"ARES_TEST_STORAGE_HELPER=" + mode}, extraEnv...)...)
	stdinPipe, err := cmd.StdinPipe()
	if err != nil {
		t.Fatalf("StdinPipe: %v", err)
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("StdoutPipe: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start helper: %v", err)
	}
	exited := false
	t.Cleanup(func() {
		if !exited && cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	})
	ready := make(chan error, 1)
	go func() {
		reader := bufio.NewReader(stdoutPipe)
		for {
			line, err := reader.ReadString('\n')
			if strings.TrimSpace(line) == "READY" {
				ready <- nil
				// Дренируем остаток вывода, чтобы helper не блокировался на пайпе.
				_, _ = io.Copy(io.Discard, reader)
				return
			}
			if err != nil {
				ready <- fmt.Errorf("helper exited before READY: %v", err)
				return
			}
		}
	}()
	select {
	case err := <-ready:
		if err != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			exited = true
			t.Fatalf("%v", err)
		}
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		exited = true
		t.Fatal("timeout waiting for helper READY")
	}
	wait = func() error {
		err := cmd.Wait()
		exited = true
		return err
	}
	return cmd, stdinPipe, wait
}

// Тест A: пока другой процесс держит storage.lock, RMW-запись ждёт его освобождения.
func TestCrossProcStorageLockBlocksWrite(t *testing.T) {
	dir := t.TempDir()
	st := New(dir)
	favDir := filepath.Join(dir, "fav")
	if err := os.MkdirAll(favDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_, stdin, wait := startCrossProcHelper(t, "hold-storage-lock", "ARES_TEST_STORAGE_DIR="+dir)

	done := make(chan error, 1)
	go func() {
		_, err := st.AddFavorite(favDir)
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("AddFavorite completed while another process held storage.lock (err=%v)", err)
	case <-time.After(150 * time.Millisecond):
	}

	if err := stdin.Close(); err != nil {
		t.Fatalf("close helper stdin: %v", err)
	}
	if err := wait(); err != nil {
		t.Fatalf("helper exit: %v", err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("AddFavorite: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timeout waiting for AddFavorite after helper released lock")
	}
	favs, err := st.ListFavorites()
	if err != nil {
		t.Fatalf("ListFavorites: %v", err)
	}
	found := false
	for _, f := range favs {
		if strings.EqualFold(f, favDir) {
			found = true
		}
	}
	if !found {
		t.Fatalf("favorites %v missing %s", favs, favDir)
	}
}

// Тест B: конкурентный RMW двух процессов не теряет записи.
func TestCrossProcFavoritesNoLostUpdates(t *testing.T) {
	const n = 40
	dir := t.TempDir()
	root := t.TempDir()
	st := New(dir)
	for i := 0; i < n; i++ {
		for _, prefix := range []string{"main", "helper"} {
			if err := os.MkdirAll(filepath.Join(root, fmt.Sprintf("%s-%d", prefix, i)), 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}
	_, stdin, wait := startCrossProcHelper(t, "add-favorites",
		"ARES_TEST_STORAGE_DIR="+dir,
		"ARES_TEST_STORAGE_ROOT="+root,
		fmt.Sprintf("ARES_TEST_STORAGE_COUNT=%d", n),
	)
	mainErr := make(chan error, 1)
	go func() {
		var firstErr error
		for i := 0; i < n; i++ {
			if _, err := st.AddFavorite(filepath.Join(root, fmt.Sprintf("main-%d", i))); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		mainErr <- firstErr
	}()
	// Закрытие stdin — общий стартовый барьер для helper-процесса.
	_ = stdin.Close()
	if err := wait(); err != nil {
		t.Fatalf("helper exit: %v", err)
	}
	if err := <-mainErr; err != nil {
		t.Fatalf("main AddFavorite: %v", err)
	}
	favs, err := st.ListFavorites()
	if err != nil {
		t.Fatalf("ListFavorites: %v", err)
	}
	unique := map[string]bool{}
	for _, f := range favs {
		unique[strings.ToLower(filepath.Clean(f))] = true
	}
	if len(favs) != 2*n || len(unique) != 2*n {
		t.Fatalf("favorites = %d (unique %d), want %d unique entries", len(favs), len(unique), 2*n)
	}
}

// TestCrossProcAddMessageNoLostUpdates: несколько процессов одновременно дописывают
// сообщения в одну сессию через быстрый листовой append (общий storage.lock сериализует):
// ни одно сообщение не теряется, строки JSONL не склеиваются, цепочка ParentID линейна.
func TestCrossProcAddMessageNoLostUpdates(t *testing.T) {
	const helpers = 3
	const perHelper = 20
	dir := t.TempDir()
	st := New(dir)
	sess, err := st.CreateSession("cross", "orchestrator", "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if err := st.AddMessage(sess.ID, llm.Message{Role: "user", Content: "start"}); err != nil {
		t.Fatalf("AddMessage start: %v", err)
	}
	type helperProc struct {
		stdin io.WriteCloser
		wait  func() error
	}
	procs := make([]helperProc, 0, helpers)
	for i := 0; i < helpers; i++ {
		_, stdin, wait := startCrossProcHelper(t, "append-messages",
			"ARES_TEST_STORAGE_DIR="+dir,
			"ARES_TEST_STORAGE_SESSION="+sess.ID,
			fmt.Sprintf("ARES_TEST_STORAGE_COUNT=%d", perHelper),
			fmt.Sprintf("ARES_TEST_STORAGE_TAG=h%d", i),
		)
		procs = append(procs, helperProc{stdin: stdin, wait: wait})
	}
	for _, p := range procs {
		_ = p.stdin.Close()
	}
	for i, p := range procs {
		if err := p.wait(); err != nil {
			t.Fatalf("helper %d exit: %v", i, err)
		}
	}
	want := 1 + helpers*perHelper
	entries, err := st.GetEntries(sess.ID)
	if err != nil {
		t.Fatalf("GetEntries: %v", err)
	}
	if len(entries) != want {
		t.Fatalf("entries = %d, want %d (ни одно сообщение не потеряно)", len(entries), want)
	}
	seen := make(map[string]bool, want)
	for i, e := range entries {
		if e.ID == "" || seen[e.ID] {
			t.Fatalf("entry[%d]: пустой или дублирующийся id %q", i, e.ID)
		}
		seen[e.ID] = true
		if e.Kind != "message" {
			t.Fatalf("entry[%d]: kind = %q, want message", i, e.Kind)
		}
		wantParent := ""
		if i > 0 {
			wantParent = entries[i-1].ID
		}
		if e.ParentID != wantParent {
			t.Fatalf("entry[%d]: ParentID = %q, want %q (линейная цепочка без потерь)", i, e.ParentID, wantParent)
		}
	}
	branch, err := st.GetBranchEntries(sess.ID)
	if err != nil {
		t.Fatalf("GetBranchEntries: %v", err)
	}
	if len(branch) != want {
		t.Fatalf("branch = %d, want %d", len(branch), want)
	}
	msgs, err := st.GetMessages(sess.ID)
	if err != nil {
		t.Fatalf("GetMessages: %v", err)
	}
	if len(msgs) != want {
		t.Fatalf("messages = %d, want %d", len(msgs), want)
	}
	// Сырой JSONL: каждая непустая строка — самостоятельный валидный JSON (ничего не склеено).
	raw, err := os.ReadFile(st.messagesFile(sess.ID))
	if err != nil {
		t.Fatalf("ReadFile jsonl: %v", err)
	}
	lines := 0
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		lines++
		if !json.Valid([]byte(line)) {
			t.Fatalf("строка %d в .jsonl — не валидный JSON (склеены записи?): %.120q", lines, line)
		}
	}
	if lines != want {
		t.Fatalf("строк в .jsonl = %d, want %d", lines, want)
	}
}

// Чтения не создают ни каталога locks, ни lock-файлов.
func TestReadPathsCreateNoFiles(t *testing.T) {
	dir := t.TempDir()
	st := New(dir)
	if _, err := st.GetSession("missing"); err != nil {
		t.Fatalf("GetSession: %v", err)
	}
	if _, err := st.GetMessages("missing"); err != nil {
		t.Fatalf("GetMessages: %v", err)
	}
	if _, err := st.ListFavorites(); err != nil {
		t.Fatalf("ListFavorites: %v", err)
	}
	if _, err := st.ListProjects(); err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	if _, err := st.ListSessions(); err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 0 {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("read paths created files: %v", names)
	}
}

func TestAcquireSessionTurnLockSameProcess(t *testing.T) {
	dir := t.TempDir()
	s1 := New(dir)
	s2 := New(dir)
	release, err := s1.AcquireSessionTurnLock("sess_turn_1")
	if err != nil {
		t.Fatalf("first acquire: %v", err)
	}
	if _, err := s2.AcquireSessionTurnLock("sess_turn_1"); err == nil {
		t.Fatal("second acquire on same session should fail")
	} else if !errors.Is(err, ErrSessionBusy) {
		t.Fatalf("busy error must wrap ErrSessionBusy: %v", err)
	} else if !strings.Contains(err.Error(), "another ARES process") && !strings.Contains(err.Error(), "другом процессе") {
		t.Fatalf("busy error = %v", err)
	}
	release()
	release() // повторный release безопасен (sync.Once)
	release2, err := s2.AcquireSessionTurnLock("sess_turn_1")
	if err != nil {
		t.Fatalf("acquire after release: %v", err)
	}
	release2()
	if _, err := os.Stat(filepath.Join(dir, "locks", "turns", "sess_turn_1.lock")); err != nil {
		t.Fatalf("lock file must remain after release: %v", err)
	}
	if _, err := s1.AcquireSessionTurnLock("../bad"); err == nil {
		t.Fatal("invalid session id must be rejected")
	}
}

func TestCrossProcTurnLockBusyAndKilledProcessReleases(t *testing.T) {
	dir := t.TempDir()
	st := New(dir)
	const sessionID = "sess_cross_proc"
	cmd, _, wait := startCrossProcHelper(t, "hold-turn-lock",
		"ARES_TEST_STORAGE_DIR="+dir,
		"ARES_TEST_STORAGE_SESSION="+sessionID,
	)
	start := time.Now()
	if _, err := st.AcquireSessionTurnLock(sessionID); err == nil {
		t.Fatal("acquire while helper holds turn lock should fail")
	} else if !errors.Is(err, ErrSessionBusy) {
		t.Fatalf("busy error must wrap ErrSessionBusy: %v", err)
	} else if !strings.Contains(err.Error(), "another ARES process") && !strings.Contains(err.Error(), "другом процессе") {
		t.Fatalf("busy error = %v", err)
	}
	if elapsed := time.Since(start); elapsed >= time.Second {
		t.Fatalf("busy acquire took %v, want non-blocking", elapsed)
	}
	// Жёсткое убийство процесса без release: ОС должна снять блокировку.
	if err := cmd.Process.Kill(); err != nil {
		t.Fatalf("Kill: %v", err)
	}
	_ = wait()
	deadline := time.Now().Add(2 * time.Second)
	var release func()
	var err error
	for {
		release, err = st.AcquireSessionTurnLock(sessionID)
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("lock not released after helper death: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	release()
}

func TestAcquireBlockingFileLockTimeout(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "locks", "storage.lock")
	release, err := acquireBlockingFileLock(path, 5*time.Second)
	if err != nil {
		t.Fatalf("first lock: %v", err)
	}
	defer release()
	// Второй handle в этом же процессе конфликтует с первым: должен истечь таймаут.
	_, err = acquireBlockingFileLock(path, 100*time.Millisecond)
	if err == nil {
		t.Fatal("second blocking lock should time out")
	}
	if !strings.Contains(err.Error(), "storage lock") && !strings.Contains(err.Error(), "блокировка хранилища") {
		t.Fatalf("timeout error = %v", err)
	}
	if errors.Is(err, errFileLockBusy) {
		t.Fatalf("blocking timeout must not be errFileLockBusy: %v", err)
	}
}
