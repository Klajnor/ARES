package tui

import (
	"bytes"
	"strings"
	"testing"

	"ares/internal/agent"
	"ares/internal/storage"
)

func TestLegacyOrchestratorSessionListAndUse(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	legacy, err := store.CreateSession("Legacy task", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	input := strings.Join([]string{
		"/sessions " + legacy.ID,
		"/sessions",
		"/quit",
	}, "\n") + "\n"
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader(input), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, err=%s", code, errOut.String())
	}
	text := out.String()
	if !strings.Contains(text, "Using session "+legacy.ID) {
		t.Errorf("legacy orchestrator session not switched in line mode:\n%s", text)
	}
	if !strings.Contains(text, "Legacy task [orchestrator]") {
		t.Errorf("legacy orchestrator session missing in /sessions list:\n%s", text)
	}

	// fullscreen useSession принимает legacy orchestrator-сессию и argCandidates её предлагает
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	items := a.argCandidates("sessions", "Legacy")
	found := false
	for _, it := range items {
		if it.Value == legacy.ID {
			found = true
		}
	}
	if !found {
		t.Errorf("argCandidates missing legacy orchestrator session: %+v", items)
	}
	a.useSession(legacy.ID)
	if a.current == nil || a.current.ID != legacy.ID || a.current.Role != "orchestrator" {
		t.Errorf("useSession legacy orchestrator = %+v", a.current)
	}
	// subagent-only роль по-прежнему отклоняется
	workerSess, err := store.CreateSession("Worker", "worker", "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = nil
	a.useSession(workerSess.ID)
	if a.current != nil {
		t.Errorf("useSession must reject worker session: %+v", a.current)
	}
}
