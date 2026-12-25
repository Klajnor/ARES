package storage

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"ares/internal/llm"
)

func TestNewWithSessionsDir(t *testing.T) {
	base := t.TempDir()
	dataDir := filepath.Join(base, "data")
	sessionsDir := filepath.Join(base, "custom-sessions")
	store := NewWithSessionsDir(dataDir, sessionsDir)

	sess, err := store.CreateSession("t", "orchestrator", "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if _, err := os.Stat(filepath.Join(sessionsDir, sess.ID+".json")); err != nil {
		t.Fatalf("session meta not in custom dir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "sessions", sess.ID+".json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("session meta must not be in dataDir/sessions: %v", err)
	}
	if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: "hi"}); err != nil {
		t.Fatalf("AddMessage: %v", err)
	}
	if _, err := os.Stat(filepath.Join(sessionsDir, sess.ID+".jsonl")); err != nil {
		t.Errorf("messages not in custom dir: %v", err)
	}
	if err := store.AddUsage(sess.ID, llm.UsageRecord{Model: "m"}); err != nil {
		t.Fatalf("AddUsage: %v", err)
	}
	if _, err := os.Stat(filepath.Join(sessionsDir, sess.ID+".usage.jsonl")); err != nil {
		t.Errorf("usage not in custom dir: %v", err)
	}

	if _, err := store.AddProject(Project{Name: "p", Paths: []string{t.TempDir()}}); err != nil {
		t.Fatalf("AddProject: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "projects.json")); err != nil {
		t.Errorf("projects.json must stay in dataDir: %v", err)
	}
	task, err := store.CreateTask(Task{Title: "x"})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "tasks", task.ID+".json")); err != nil {
		t.Errorf("task must stay in dataDir/tasks: %v", err)
	}
	if _, err := os.Stat(filepath.Join(sessionsDir, "projects.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("projects.json must not be in sessions dir: %v", err)
	}

	// default New: sessions in dataDir/sessions
	defStore := New(dataDir)
	other, err := defStore.CreateSession("t2", "orchestrator", "")
	if err != nil {
		t.Fatalf("default CreateSession: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "sessions", fmt.Sprintf("%s.json", other.ID))); err != nil {
		t.Errorf("default sessions dir: %v", err)
	}
	// empty sessions dir falls back to default
	fallback := NewWithSessionsDir(dataDir, "")
	if fallback.dir != filepath.Join(dataDir, "sessions") {
		t.Errorf("empty sessionsDir fallback = %q", fallback.dir)
	}
}
