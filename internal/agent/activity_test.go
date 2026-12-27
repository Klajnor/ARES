package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ares/internal/storage"
)

// blockingLLMServer отвечает после закрытия release; started получает сигнал на каждый запрос.
func blockingLLMServer(t *testing.T) (srv *httptest.Server, started chan struct{}, release func()) {
	t.Helper()
	started = make(chan struct{}, 4)
	releaseCh := make(chan struct{})
	var once sync.Once
	release = func() { once.Do(func() { close(releaseCh) }) }
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case started <- struct{}{}:
		default:
		}
		select {
		case <-releaseCh:
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	}))
	t.Cleanup(srv.Close)
	return srv, started, release
}

type rawActivity struct {
	PID       int    `json:"pid"`
	Kind      string `json:"kind"`
	UpdatedAt string `json:"updated_at"`
}

func activityPath(dir, id string) string {
	return filepath.Join(dir, "data", "sessions", id+".activity.json")
}

func readActivityRaw(dir, id string) (rawActivity, bool) {
	data, err := os.ReadFile(activityPath(dir, id))
	if err != nil {
		return rawActivity{}, false
	}
	var raw rawActivity
	if err := json.Unmarshal(data, &raw); err != nil {
		return rawActivity{}, false
	}
	return raw, true
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout: %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestRunSessionActivityLifecycleAndHeartbeat(t *testing.T) {
	orig := activityHeartbeatInterval
	activityHeartbeatInterval = 20 * time.Millisecond
	t.Cleanup(func() { activityHeartbeatInterval = orig })

	srv, started, release := blockingLLMServer(t)
	defer release()
	dir := t.TempDir()
	sys, store := newHTTPAgentSystem(t, dir, map[string]string{
		"ARES_PROVIDER": "openai",
		"ARES_MODEL":    "test-model",
		"ARES_BASE_URL": srv.URL,
	})
	sess, err := store.CreateSession("act", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := sys.Run(context.Background(), RoleOrchestrator, "hi", RunOptions{SessionID: sess.ID})
		done <- err
	}()
	<-started

	// Во время хода: sidecar с pid=os.Getpid(), kind=running.
	kind, pid, ok := store.SessionActivity(sess.ID)
	if !ok || kind != storage.ActivityRunning || pid != os.Getpid() {
		t.Fatalf("activity during run = %q, %d, %v", kind, pid, ok)
	}
	first, ok := readActivityRaw(dir, sess.ID)
	if !ok || first.Kind != storage.ActivityRunning || first.PID != os.Getpid() {
		t.Fatalf("raw activity = %+v, %v", first, ok)
	}

	// TUI выставил "waiting" (ask_user): heartbeat обновляет updated_at и сохраняет kind.
	if err := store.SetSessionActivity(sess.ID, storage.ActivityWaiting); err != nil {
		t.Fatal(err)
	}
	waitingRaw, ok := readActivityRaw(dir, sess.ID)
	if !ok || waitingRaw.Kind != storage.ActivityWaiting {
		t.Fatalf("raw после waiting = %+v, %v", waitingRaw, ok)
	}
	waitFor(t, "heartbeat обновляет updated_at при waiting", func() bool {
		raw, ok := readActivityRaw(dir, sess.ID)
		return ok && raw.Kind == storage.ActivityWaiting && raw.UpdatedAt != waitingRaw.UpdatedAt
	})

	// Завершение хода: метка удалена.
	release()
	if err := <-done; err != nil {
		t.Fatalf("Run: %v", err)
	}
	if _, _, ok := store.SessionActivity(sess.ID); ok {
		t.Fatal("метка активности должна быть удалена после Run")
	}
	if _, statErr := os.Stat(activityPath(dir, sess.ID)); !os.IsNotExist(statErr) {
		t.Fatalf("sidecar остался после Run: %v", statErr)
	}
}

func TestRunSessionActivityEphemeralNotWritten(t *testing.T) {
	t.Parallel()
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
	if _, err := sys.Run(context.Background(), RoleOrchestrator, "hi", RunOptions{Ephemeral: true}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got := store.ListSessionActivity(); len(got) != 0 {
		t.Fatalf("ephemeral run оставил метки активности: %+v", got)
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "data", "sessions"))
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".activity.json") {
			t.Fatalf("ephemeral run создал sidecar %s", e.Name())
		}
	}
}

func TestRunSessionActivityParallelSessions(t *testing.T) {
	t.Parallel()
	srv, started, release := blockingLLMServer(t)
	defer release()
	dir := t.TempDir()
	sys, store := newHTTPAgentSystem(t, dir, map[string]string{
		"ARES_PROVIDER": "openai",
		"ARES_MODEL":    "test-model",
		"ARES_BASE_URL": srv.URL,
	})
	sa, _ := store.CreateSession("A", string(RoleOrchestrator), "")
	sb, _ := store.CreateSession("B", string(RoleOrchestrator), "")
	doneA, doneB := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := sys.Run(context.Background(), RoleOrchestrator, "a", RunOptions{SessionID: sa.ID})
		doneA <- err
	}()
	go func() {
		_, err := sys.Run(context.Background(), RoleOrchestrator, "b", RunOptions{SessionID: sb.ID})
		doneB <- err
	}()
	<-started
	<-started
	for _, id := range []string{sa.ID, sb.ID} {
		kind, pid, ok := store.SessionActivity(id)
		if !ok || kind != storage.ActivityRunning || pid != os.Getpid() {
			t.Fatalf("activity %s = %q, %d, %v", id, kind, pid, ok)
		}
	}
	active := store.ListSessionActivity()
	if len(active) != 2 {
		t.Fatalf("active = %+v, want 2", active)
	}
	release()
	if err := <-doneA; err != nil {
		t.Fatal(err)
	}
	if err := <-doneB; err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{sa.ID, sb.ID} {
		if _, _, ok := store.SessionActivity(id); ok {
			t.Fatalf("метка %s не удалена", id)
		}
	}
}
