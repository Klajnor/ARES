package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ares/internal/storage"
)

func waitStarted(t *testing.T, started <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatalf("timeout waiting for LLM start: %s", what)
	}
}

func isSessionBusyErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "another ARES process") || strings.Contains(msg, "другом процессе")
}

// Второй ход той же сессии из другого AgentSystem/Store отклоняется с sessionBusy и не вызывает LLM.
func TestRunTurnLockRejectsSecondRunSameSession(t *testing.T) {
	srv, started, release := blockingLLMServer(t)
	defer release()
	dir := t.TempDir()
	env := map[string]string{
		"ARES_PROVIDER": "openai",
		"ARES_MODEL":    "test-model",
		"ARES_BASE_URL": srv.URL,
	}
	sys1, store := newHTTPAgentSystem(t, dir, env)
	sys2, store2 := newHTTPAgentSystem(t, dir, env)
	sess, err := store.CreateSession("t", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := sys1.Run(context.Background(), RoleOrchestrator, "first", RunOptions{SessionID: sess.ID})
		done <- err
	}()
	waitStarted(t, started, "first run")

	// Пока первый ход идёт, лок сессии держится: внешний захват даёт busy.
	if _, err := store2.AcquireSessionTurnLock(sess.ID); err == nil {
		t.Fatal("turn lock must be held during Run")
	} else if !isSessionBusyErr(err) {
		t.Fatalf("turn lock busy error = %v", err)
	}

	// Второй Run той же сессии отклоняется неблокирующе, LLM не вызывается.
	start := time.Now()
	_, err = sys2.Run(context.Background(), RoleOrchestrator, "second", RunOptions{SessionID: sess.ID})
	if !isSessionBusyErr(err) {
		t.Fatalf("second Run error = %v, want sessionBusy", err)
	}
	if elapsed := time.Since(start); elapsed >= time.Second {
		t.Fatalf("second Run took %v, want fail-fast", elapsed)
	}
	select {
	case <-started:
		t.Fatal("second Run must not call LLM")
	case <-time.After(50 * time.Millisecond):
	}
	if kind, _, ok := store.SessionActivity(sess.ID); !ok || kind != storage.ActivityRunning {
		t.Fatalf("activity after rejected second run = %q, %v", kind, ok)
	}

	release()
	if err := <-done; err != nil {
		t.Fatalf("first Run: %v", err)
	}
	// После завершения хода лок свободен — второй ход той же сессии проходит.
	rel, err := store2.AcquireSessionTurnLock(sess.ID)
	if err != nil {
		t.Fatalf("turn lock must be released after Run: %v", err)
	}
	rel()
	if _, err := sys2.Run(context.Background(), RoleOrchestrator, "second", RunOptions{SessionID: sess.ID}); err != nil {
		t.Fatalf("second Run after completion: %v", err)
	}
}

// Параллельные ходы разных сессий не блокируют друг друга.
func TestRunTurnLockParallelDifferentSessions(t *testing.T) {
	srv, started, release := blockingLLMServer(t)
	defer release()
	dir := t.TempDir()
	sys, store := newHTTPAgentSystem(t, dir, map[string]string{
		"ARES_PROVIDER": "openai",
		"ARES_MODEL":    "test-model",
		"ARES_BASE_URL": srv.URL,
	})
	sa, err := store.CreateSession("A", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatal(err)
	}
	sb, err := store.CreateSession("B", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatal(err)
	}
	doneA, doneB := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := sys.Run(context.Background(), RoleOrchestrator, "a", RunOptions{SessionID: sa.ID})
		doneA <- err
	}()
	go func() {
		_, err := sys.Run(context.Background(), RoleOrchestrator, "b", RunOptions{SessionID: sb.ID})
		doneB <- err
	}()
	waitStarted(t, started, "session A")
	waitStarted(t, started, "session B")
	release()
	if err := <-doneA; err != nil {
		t.Fatalf("run A: %v", err)
	}
	if err := <-doneB; err != nil {
		t.Fatalf("run B: %v", err)
	}
}

// Ephemeral-ход не берёт turn-lock и не создаёт locks/turns; чужой лок ему не мешает.
func TestRunTurnLockEphemeralNoLockFiles(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`))
	}))
	defer srv.Close()
	dir := t.TempDir()
	sys, store := newHTTPAgentSystem(t, dir, map[string]string{
		"ARES_PROVIDER": "openai",
		"ARES_MODEL":    "test-model",
		"ARES_BASE_URL": srv.URL,
	})
	// Держим лок некоторой сессии — ephemeral-ход всё равно проходит.
	rel, err := store.AcquireSessionTurnLock("other_session")
	if err != nil {
		t.Fatalf("acquire other lock: %v", err)
	}
	defer rel()
	if _, err := sys.Run(context.Background(), RoleOrchestrator, "hi", RunOptions{Ephemeral: true}); err != nil {
		t.Fatalf("ephemeral Run: %v", err)
	}
	entries, err := os.ReadDir(filepath.Join(dir, "data", "locks", "turns"))
	if err != nil {
		t.Fatalf("ReadDir turns: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "other_session.lock" {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("turn lock files = %v, want only other_session.lock", names)
	}
}
