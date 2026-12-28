package cli

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestReadTaskFromStdin(t *testing.T) {
	got, err := readTaskFromStdin(strings.NewReader("  line1\r\nline2\r\n  "), 16<<20)
	if err != nil {
		t.Fatalf("readTaskFromStdin: %v", err)
	}
	if got != "line1\r\nline2" {
		t.Errorf("readTaskFromStdin = %q, want %q", got, "line1\r\nline2")
	}
	if got, err := readTaskFromStdin(strings.NewReader(" \n\t \n"), 16<<20); err != nil || got != "" {
		t.Errorf("пустой stdin = %q, %v; want \"\", nil", got, err)
	}
	if _, err := readTaskFromStdin(strings.NewReader("0123456789ABCDEF"), 8); !errors.Is(err, errStdinTaskTooLarge) {
		t.Errorf("превышение лимита: err = %v, want errStdinTaskTooLarge", err)
	}
	if got, err := readTaskFromStdin(strings.NewReader("12345678"), 8); err != nil || got != "12345678" {
		t.Errorf("ровно лимит = %q, %v; want 12345678, nil", got, err)
	}
	if _, err := readTaskFromStdin(errReader{}, 16<<20); err == nil {
		t.Error("ошибка чтения должна пробрасываться")
	}
	if got, err := readTaskFromStdin(nil, 16<<20); err != nil || got != "" {
		t.Errorf("nil reader = %q, %v; want \"\", nil", got, err)
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("stdin boom") }

func TestRunHeadlessStdinTask(t *testing.T) {
	root, settingsDir, _ := setupAutomationTest(t)
	var mu sync.Mutex
	var calls int
	userTexts := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		calls++
		for _, m := range body.Messages {
			if m.Role == "user" {
				userTexts = append(userTexts, m.Content)
			}
		}
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	}))
	defer srv.Close()
	t.Setenv("ARES_BASE_URL", srv.URL)
	t.Setenv("ARES_MODEL", "test-model")
	t.Setenv("ARES_MODEL_CONTEXT_DETECT", "0")

	const task = "задача из stdin pipe: ответь ok"
	runStdinReader = strings.NewReader(task + "\n")
	t.Cleanup(func() { runStdinReader = nil })
	if code := runHeadless([]string{"-", "--no-session"}, root, settingsDir); code != 0 {
		t.Fatalf("runHeadless - exit = %d, want 0", code)
	}
	mu.Lock()
	defer mu.Unlock()
	if calls != 1 {
		t.Fatalf("LLM calls = %d, want 1", calls)
	}
	found := false
	for _, text := range userTexts {
		if strings.Contains(text, task) {
			found = true
		}
	}
	if !found {
		t.Errorf("LLM не получил задачу из stdin; user messages = %q", userTexts)
	}
}

func TestRunHeadlessStdinEmptyAndMissingTask(t *testing.T) {
	root, settingsDir, _ := setupAutomationTest(t)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`))
	}))
	defer srv.Close()
	t.Setenv("ARES_BASE_URL", srv.URL)
	t.Setenv("ARES_MODEL", "test-model")
	t.Setenv("ARES_MODEL_CONTEXT_DETECT", "0")

	runStdinReader = strings.NewReader("   \n\t ")
	t.Cleanup(func() { runStdinReader = nil })
	if code := runHeadless([]string{"-", "--no-session"}, root, settingsDir); code != 1 {
		t.Errorf("runHeadless '-' с пустым stdin exit = %d, want 1", code)
	}
	if n := calls.Load(); n != 0 {
		t.Errorf("пустой stdin не должен доходить до LLM: calls=%d", n)
	}

	// Обратная совместимость: без позиционной задачи и без --task-file — ошибка taskRequired.
	if code := runHeadless([]string{"--no-session"}, root, settingsDir); code != 1 {
		t.Errorf("runHeadless без задачи exit = %d, want 1", code)
	}
	if n := calls.Load(); n != 0 {
		t.Errorf("без задачи LLM не должен вызываться: calls=%d", n)
	}
}
