package agent

import (
	"context"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestRunEphemeralNoStorageWrites(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ephemeral ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`))
	}))
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	sys, store := newHTTPAgentSystem(t, dir, map[string]string{
		"ARES_PROVIDER": "openai",
		"ARES_MODEL":    "test-model",
		"ARES_BASE_URL": srv.URL,
	})
	var events []AgentEvent
	out, err := sys.Run(context.Background(), RoleOrchestrator, "ephemeral task", RunOptions{
		Ephemeral: true,
		OnEvent:   func(e AgentEvent) { events = append(events, e) },
	})
	if err != nil {
		t.Fatalf("Run ephemeral: %v", err)
	}
	if out.SessionID != "" || out.StopReason != StopFinal || out.Text != "ephemeral ok" {
		t.Errorf("outcome = %+v", out)
	}
	sawDone := false
	for _, e := range events {
		if e.Type == EventDone && e.Role == RoleOrchestrator {
			sawDone = true
		}
	}
	if !sawDone {
		t.Errorf("no done event: %+v", events)
	}
	sessions, err := store.ListSessions()
	if err != nil || len(sessions) != 0 {
		t.Errorf("sessions = %+v, %v; want none", sessions, err)
	}
	tasks, err := store.ListTasks()
	if err != nil || len(tasks) != 0 {
		t.Errorf("tasks = %+v, %v; want none", tasks, err)
	}
	// В каталоге данных не должно появиться ни одного файла (сессии/сообщения/usage).
	dataDir := filepath.Join(dir, "data")
	files := []string{}
	if _, statErr := os.Stat(dataDir); statErr == nil {
		if walkErr := filepath.WalkDir(dataDir, func(path string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				files = append(files, path)
			}
			return err
		}); walkErr != nil {
			t.Fatalf("WalkDir: %v", walkErr)
		}
	}
	if len(files) != 0 {
		t.Errorf("ephemeral run wrote files: %v", files)
	}
}
