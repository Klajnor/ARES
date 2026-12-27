package tui

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/agent"
	"ares/internal/llm"
	"ares/internal/storage"
)

// TestLineModelShowsSessionAgentModel: line `/model` без аргумента печатает
// эффективную модель выбранного агента сессии (роль orchestrator → alibaba/qwen4-max),
// а не глобальный ARES_MODEL.
func TestLineModelShowsSessionAgentModel(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	for _, k := range menuEnvKeys {
		t.Setenv(k, env[k])
	}
	env["ARES_MODEL"] = "global-model-Y"
	home := env["ARES_HOME"]
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	agentsJSON := `{"default_agent": "orchestrator_smart", "agents": {
		"orchestrator_smart": {"model": "deepseek/deepseek-chat"},
		"orchestrator": {"model": "alibaba/qwen4-max"}
	}}`
	if err := os.WriteFile(filepath.Join(home, "agents.json"), []byte(agentsJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	store := storage.New(dataDir)
	sess, err := store.CreateSession("s", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	env["ARES_OPEN_SESSION"] = sess.ID
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader("/model\n/quit\n"),
		Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "pong"} },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, errOut=%s", code, errOut.String())
	}
	text := out.String()
	if !strings.Contains(text, "qwen4-max") {
		t.Errorf("line /model не показал модель роли сессии:\n%s", text)
	}
	if strings.Contains(text, "global-model-Y") {
		t.Errorf("line /model показал глобальный cfg.Model вместо модели роли:\n%s", text)
	}
}

// TestFormatSessionTreeResetMarker: reset-маркер model_change (Reset: true) в /tree
// показывается локализованно («model: reset» / «модель: сброс»), а не «model: /».
func TestFormatSessionTreeResetMarker(t *testing.T) {
	store := storage.New(t.TempDir())
	s, err := store.CreateSession("s", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AddMessage(s.ID, llm.Message{Role: "user", Content: "hi"}); err != nil {
		t.Fatal(err)
	}
	if err := store.ResetSessionModelOverrides(s.ID); err != nil {
		t.Fatal(err)
	}
	entries, err := store.GetEntries(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	branch, err := store.GetBranchEntries(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	active := make(map[string]bool, len(branch))
	for _, e := range branch {
		active[e.ID] = true
	}
	en := FormatSessionTree(entries, active, nil, "", "en")
	if !strings.Contains(en, "model: reset") {
		t.Errorf("line /tree reset (en):\n%s", en)
	}
	if strings.Contains(en, "model: /") {
		t.Errorf("line /tree shows empty model: %q", en)
	}
	ru := FormatSessionTree(entries, active, nil, "", "ru")
	if !strings.Contains(ru, "модель: сброс") {
		t.Errorf("line /tree reset (ru):\n%s", ru)
	}
	if strings.Contains(ru, "модель: /") {
		t.Errorf("line /tree shows empty model (ru): %q", ru)
	}
}
