package tui

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"

	"ares/internal/agent"
	"ares/internal/llm"
	"ares/internal/restart"
	"ares/internal/storage"
)

func envListValue(env []string, key string) (string, int) {
	prefix := key + "="
	val := ""
	n := 0
	for _, kv := range env {
		if strings.HasPrefix(kv, prefix) {
			val = strings.TrimPrefix(kv, prefix)
			n++
		}
	}
	return val, n
}

func TestBuildRestartRequest(t *testing.T) {
	oldArgs := os.Args
	os.Args = []string{"ares", "tui", "--theme", "mono"}
	t.Cleanup(func() { os.Args = oldArgs })
	t.Setenv(OpenSessionEnv, "ses_old")

	req := buildRestartRequest("/path/to/ares", "ses_new")
	if req.Executable != "/path/to/ares" {
		t.Errorf("Executable = %q", req.Executable)
	}
	if strings.Join(req.Args, " ") != "tui --theme mono" {
		t.Errorf("Args = %v", req.Args)
	}
	if req.Dir == "" {
		t.Error("Dir пуст")
	}
	if v, n := envListValue(req.Env, OpenSessionEnv); v != "ses_new" || n != 1 {
		t.Errorf("Env %s = %q (n=%d), ожидалось ses_new (n=1)", OpenSessionEnv, v, n)
	}

	// Пустой sessionID убирает переменную из окружения.
	req2 := buildRestartRequest("/path/to/ares", "  ")
	if _, n := envListValue(req2.Env, OpenSessionEnv); n != 0 {
		t.Errorf("пустой sessionID: переменная осталась (%d)", n)
	}

	// Пустой exe — берётся текущий исполняемый файл.
	req3 := BuildRestartRequest("", "ses_x")
	if req3.Executable == "" {
		t.Error("BuildRestartRequest с пустым exe не определил исполняемый файл")
	}
	if v, _ := envListValue(req3.Env, OpenSessionEnv); v != "ses_x" {
		t.Errorf("BuildRestartRequest Env = %q", v)
	}
}

func TestRequestRestartConsume(t *testing.T) {
	_ = ConsumeRestart()
	t.Cleanup(func() { _ = ConsumeRestart() })

	if req := ConsumeRestart(); req != nil {
		t.Fatalf("ConsumeRestart без запроса = %+v", req)
	}
	RequestRestart(restart.Request{Executable: "ares-new", Args: []string{"tui"}})
	req := ConsumeRestart()
	if req == nil || req.Executable != "ares-new" || len(req.Args) != 1 || req.Args[0] != "tui" {
		t.Fatalf("ConsumeRestart = %+v", req)
	}
	if again := ConsumeRestart(); again != nil {
		t.Errorf("повторный ConsumeRestart = %+v", again)
	}
}

// TestLineOpenSessionFromEnv: ARES_OPEN_SESSION открывает существующую
// primary-сессию в построчном режиме и не создаёт лишнюю пустую.
func TestLineOpenSessionFromEnv(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	t.Cleanup(func() { _ = ConsumeRestart() })

	t.Run("valid session", func(t *testing.T) {
		root, dataDir, ws, env := setupTUIEnv(t, "en")
		store := storage.New(dataDir)
		sess, err := store.CreateSession("previous evolution", "orchestrator_smart", "")
		if err != nil {
			t.Fatal(err)
		}
		env[OpenSessionEnv] = sess.ID
		var out, errOut bytes.Buffer
		code := Run(Options{
			RootDir: root, Workspace: ws, In: strings.NewReader("/quit\n"), Out: &out, Err: &errOut, Env: env,
			LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
		})
		if code != 0 {
			t.Fatalf("Run exit = %d, errOut=%s", code, errOut.String())
		}
		if !strings.Contains(out.String(), sess.ID) || !strings.Contains(out.String(), "Using session") {
			t.Errorf("вывод не содержит открытую сессию %s:\n%s", sess.ID, out.String())
		}
		// Приветствие показывает открытую сессию текущей (до строки Using session).
		welcome := "session: " + sess.ID
		wi := strings.Index(out.String(), welcome)
		li := strings.Index(out.String(), "Using session")
		if wi < 0 || li < 0 || wi > li {
			t.Errorf("приветствие не показывает открытую сессию текущей (welcome=%d, loaded=%d):\n%s", wi, li, out.String())
		}
		if sessions, _ := store.ListSessions(); len(sessions) != 1 {
			t.Errorf("создана лишняя сессия: %d вместо 1", len(sessions))
		}
	})

	t.Run("subagent session falls back", func(t *testing.T) {
		root, dataDir, ws, env := setupTUIEnv(t, "en")
		store := storage.New(dataDir)
		worker, err := store.CreateSession("worker session", "worker", "")
		if err != nil {
			t.Fatal(err)
		}
		env[OpenSessionEnv] = worker.ID
		var out, errOut bytes.Buffer
		code := Run(Options{
			RootDir: root, Workspace: ws, In: strings.NewReader("/quit\n"), Out: &out, Err: &errOut, Env: env,
			LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
		})
		if code != 0 {
			t.Fatalf("Run exit = %d, errOut=%s", code, errOut.String())
		}
		if strings.Contains(out.String(), "Using session") {
			t.Errorf("worker-сессия не должна открываться через ARES_OPEN_SESSION:\n%s", out.String())
		}
		if !strings.Contains(out.String(), "session: ") {
			t.Errorf("новая активная сессия не создана:\n%s", out.String())
		}
		sessions, _ := store.ListSessions()
		if len(sessions) != 2 {
			t.Fatalf("ожидались 2 сессии (worker + новая), получено %d", len(sessions))
		}
		hasPrimary := false
		for _, s := range sessions {
			if s.ID != worker.ID && s.Role == "orchestrator_smart" {
				hasPrimary = true
			}
		}
		if !hasPrimary {
			t.Errorf("новая primary-сессия не создана: %+v", sessions)
		}
	})

	t.Run("invalid session falls back", func(t *testing.T) {
		root, dataDir, ws, env := setupTUIEnv(t, "en")
		store := storage.New(dataDir)
		sess, err := store.CreateSession("previous evolution", "orchestrator_smart", "")
		if err != nil {
			t.Fatal(err)
		}
		env[OpenSessionEnv] = "ses_does_not_exist"
		var out, errOut bytes.Buffer
		code := Run(Options{
			RootDir: root, Workspace: ws, In: strings.NewReader("/quit\n"), Out: &out, Err: &errOut, Env: env,
			LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
		})
		if code != 0 {
			t.Fatalf("Run exit = %d, errOut=%s", code, errOut.String())
		}
		if sessions, _ := store.ListSessions(); len(sessions) != 2 {
			t.Errorf("при неверном ARES_OPEN_SESSION ожидалась новая сессия: sessions=%d", len(sessions))
		}
		_ = sess
	})
}

// TestFullscreenOpenSessionFromEnv: ARES_OPEN_SESSION открывает существующую
// сессию в полноэкранном режиме (транскрипт загружается, лишняя не создаётся).
func TestFullscreenOpenSessionFromEnv(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	t.Cleanup(func() { _ = ConsumeRestart() })

	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	sess, err := store.CreateSession("previous evolution", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: "previous evolution message"}); err != nil {
		t.Fatal(err)
	}
	env[OpenSessionEnv] = sess.ID

	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 100, 30, &scriptLLM{})
	waitOutput(t, tr, "previous evolution message", 3*time.Second)
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)

	sessions, _ := store.ListSessions()
	if len(sessions) != 1 || sessions[0].ID != sess.ID {
		t.Errorf("сессии после старта = %+v, ожидалась только %s", sessions, sess.ID)
	}
	if !strings.Contains(tr.out.String(), "session loaded") {
		t.Error("статус не содержит 'session loaded'")
	}
}

// TestFullscreenOpenSessionSubagentFallsBack: ARES_OPEN_SESSION на сессию
// субагента (worker) игнорируется — создаётся новая активная primary-сессия.
func TestFullscreenOpenSessionSubagentFallsBack(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	t.Cleanup(func() { _ = ConsumeRestart() })

	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	worker, err := store.CreateSession("worker session", "worker", "")
	if err != nil {
		t.Fatal(err)
	}
	env[OpenSessionEnv] = worker.ID

	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 100, 30, &scriptLLM{})
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)

	if strings.Contains(tr.out.String(), "Using session") {
		t.Error("worker-сессия не должна открываться через ARES_OPEN_SESSION")
	}
	sessions, _ := store.ListSessions()
	if len(sessions) != 2 {
		t.Fatalf("ожидались 2 сессии (worker + новая), получено %d", len(sessions))
	}
	hasPrimary := false
	for _, s := range sessions {
		if s.ID != worker.ID && s.Role == "orchestrator_smart" {
			hasPrimary = true
		}
	}
	if !hasPrimary {
		t.Errorf("новая primary-сессия не создана: %+v", sessions)
	}
}
