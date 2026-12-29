package knowledge

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestConcurrentWriteSameTitleNoLoss: несколько горутин с собственными экземплярами
// Store (как реальные вызовы knowledge.New(dir) на каждый инструмент) одновременно
// создают заметки с одинаковым title без id — автогенерация id сериализуется,
// ни одна заметка не перезаписывается.
func TestConcurrentWriteSameTitleNoLoss(t *testing.T) {
	const n = 16
	dir := t.TempDir()
	type result struct {
		id  string
		err error
	}
	results := make(chan result, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			note, err := New(dir).Write(WriteInput{Title: "Same Title", Content: fmt.Sprintf("note-%d", i)})
			results <- result{id: note.ID, err: err}
		}(i)
	}
	wg.Wait()
	close(results)

	ids := make(map[string]bool, n)
	for res := range results {
		if res.err != nil {
			t.Fatalf("Write: %v", res.err)
		}
		if res.id == "" {
			t.Fatal("пустой id заметки")
		}
		if ids[res.id] {
			t.Fatalf("дублирующийся id %q (потеря заметки из-за гонки)", res.id)
		}
		ids[res.id] = true
	}
	if len(ids) != n {
		t.Fatalf("уникальных id = %d, want %d", len(ids), n)
	}
	list, err := New(dir).List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != n {
		t.Fatalf("List = %d заметок, want %d", len(list), n)
	}
	store := New(dir)
	contents := make(map[string]bool, n)
	for id := range ids {
		note, err := store.Read(id)
		if err != nil || note == nil {
			t.Fatalf("Read(%s) = %+v, %v", id, note, err)
		}
		contents[note.Content] = true
	}
	for i := 0; i < n; i++ {
		if !contents[fmt.Sprintf("note-%d", i)] {
			t.Fatalf("содержимое note-%d потеряно (записей %d)", i, len(contents))
		}
	}
}

// TestConcurrentWriteUpdatesKeepCreated: конкурентные обновления одной и той же
// заметки (свои New(dir)) не теряют Created.
func TestConcurrentWriteUpdatesKeepCreated(t *testing.T) {
	const n = 16
	dir := t.TempDir()
	first, err := New(dir).Write(WriteInput{ID: "note_1", Title: "A", Content: "init"})
	if err != nil {
		t.Fatalf("initial Write: %v", err)
	}
	created0 := first.Created
	errs := make(chan error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if _, err := New(dir).Write(WriteInput{ID: "note_1", Title: "A", Content: fmt.Sprintf("v-%d", i)}); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("Write: %v", err)
	}
	got, err := New(dir).Read("note_1")
	if err != nil || got == nil {
		t.Fatalf("Read = %+v, %v", got, err)
	}
	if got.Created != created0 {
		t.Fatalf("Created изменился: %q -> %q", created0, got.Created)
	}
	if got.Updated == "" {
		t.Fatal("Updated пуст")
	}
	if !strings.HasPrefix(got.Content, "v-") {
		t.Fatalf("Content = %q, want v-*", got.Content)
	}
}

// TestConcurrentWriteDifferentIDsKeepCreated: конкурентные обновления разных
// заметок сохраняют Created каждой.
func TestConcurrentWriteDifferentIDsKeepCreated(t *testing.T) {
	const n = 8
	dir := t.TempDir()
	created := make(map[string]string, n)
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("note_%d", i)
		note, err := New(dir).Write(WriteInput{ID: id, Title: id, Content: "init"})
		if err != nil {
			t.Fatalf("initial Write(%s): %v", id, err)
		}
		created[id] = note.Created
	}
	errs := make(chan error, n*n)
	var wg sync.WaitGroup
	for round := 0; round < n; round++ {
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func(i, round int) {
				defer wg.Done()
				id := fmt.Sprintf("note_%d", i)
				if _, err := New(dir).Write(WriteInput{ID: id, Title: id, Content: fmt.Sprintf("r%d", round)}); err != nil {
					errs <- err
				}
			}(i, round)
		}
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("Write: %v", err)
	}
	for id, want := range created {
		got, err := New(dir).Read(id)
		if err != nil || got == nil {
			t.Fatalf("Read(%s) = %+v, %v", id, got, err)
		}
		if got.Created != want {
			t.Fatalf("%s: Created изменился: %q -> %q", id, want, got.Created)
		}
	}
}

// TestInvalidWriteCreatesNoLockDir: валидация входа идёт до захвата OS-лока,
// поэтому отклонённая запись не создаёт каталог заметок и <dir>/locks.
func TestInvalidWriteCreatesNoLockDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "knowledge")
	store := New(dir)
	if _, err := store.Write(WriteInput{Title: "   ", Content: "c"}); err == nil {
		t.Fatal("пустой title должен быть отклонён")
	}
	if _, err := store.Write(WriteInput{ID: "Bad ID", Title: "T", Content: "c"}); err == nil {
		t.Fatal("некорректный id должен быть отклонён")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("отклонённая запись создала каталог %s (stat err=%v)", dir, err)
	}
}

const knowledgeHelperTimeout = 20 * time.Second

// TestKnowledgeLockHelperProcess — дочерний процесс для межпроцессного теста:
// держит <dir>/locks/knowledge.lock до закрытия stdin.
func TestKnowledgeLockHelperProcess(t *testing.T) {
	if os.Getenv("ARES_TEST_KNOWLEDGE_HELPER") != "hold-knowledge-lock" {
		t.Skip("helper process only")
	}
	dir := os.Getenv("ARES_TEST_KNOWLEDGE_DIR")
	release, err := acquireDirWriteLock(dir)
	if err != nil {
		t.Fatalf("acquire knowledge lock: %v", err)
	}
	_, _ = fmt.Fprintln(os.Stdout, "READY")
	_, _ = io.Copy(io.Discard, os.Stdin)
	release()
}

func startKnowledgeLockHelper(t *testing.T, extraEnv ...string) (stdin io.WriteCloser, wait func() error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), knowledgeHelperTimeout)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestKnowledgeLockHelperProcess$", "-test.v")
	cmd.Env = append(os.Environ(), append([]string{"ARES_TEST_KNOWLEDGE_HELPER=hold-knowledge-lock"}, extraEnv...)...)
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
	return stdinPipe, wait
}

// TestCrossProcKnowledgeLockBlocksWriteNotReads: пока другой процесс держит
// knowledge.lock, Write ждёт освобождения, а чтения (List/Read) выполняются —
// они не берут OS-лок.
func TestCrossProcKnowledgeLockBlocksWriteNotReads(t *testing.T) {
	dir := t.TempDir()
	store := New(dir)
	if _, err := store.Write(WriteInput{ID: "existing", Title: "Existing", Content: "seed"}); err != nil {
		t.Fatalf("seed Write: %v", err)
	}
	stdin, wait := startKnowledgeLockHelper(t, "ARES_TEST_KNOWLEDGE_DIR="+dir)

	// Чтения не берут OS-лок: завершаются, пока helper держит knowledge.lock.
	readDone := make(chan error, 1)
	go func() {
		reader := New(dir)
		list, err := reader.List()
		if err != nil {
			readDone <- err
			return
		}
		note, err := reader.Read("existing")
		if err != nil {
			readDone <- err
			return
		}
		if note == nil || note.ID != "existing" {
			readDone <- fmt.Errorf("Read(existing) = %+v", note)
			return
		}
		if len(list) != 1 || list[0].ID != "existing" {
			readDone <- fmt.Errorf("List = %+v", list)
			return
		}
		readDone <- nil
	}()
	select {
	case err := <-readDone:
		if err != nil {
			t.Fatalf("чтения под чужим OS-локом: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("чтения заблокированы чужим OS-локом knowledge.lock")
	}

	// Write ждёт освобождения knowledge.lock.
	writeDone := make(chan error, 1)
	var written Note
	go func() {
		note, err := New(dir).Write(WriteInput{Title: "Совместная заметка", Content: "body"})
		written = note
		writeDone <- err
	}()
	select {
	case err := <-writeDone:
		t.Fatalf("Write завершился, пока другой процесс держал knowledge.lock (err=%v)", err)
	case <-time.After(250 * time.Millisecond):
	}
	_ = stdin.Close()
	if err := wait(); err != nil {
		t.Fatalf("helper exit: %v", err)
	}
	select {
	case err := <-writeDone:
		if err != nil {
			t.Fatalf("Write: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timeout waiting for Write after helper released knowledge.lock")
	}
	if written.ID == "" {
		t.Fatal("пустой id записанной заметки")
	}
	got, err := store.Read(written.ID)
	if err != nil || got == nil {
		t.Fatalf("Read(%s) = %+v, %v", written.ID, got, err)
	}
	if got.Content != "body" {
		t.Fatalf("Content = %q, want body", got.Content)
	}
}
