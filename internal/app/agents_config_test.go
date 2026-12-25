package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"ares/internal/agent"
	"ares/internal/llm"
)

type recordingLLM struct {
	role  agent.RoleName
	model string
}

func (l *recordingLLM) Chat(_ context.Context, _ []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	return &llm.ChatResponse{
		Message:      llm.Message{Role: "assistant", Content: "ok " + string(l.role) + " " + l.model},
		FinishReason: "stop",
	}, nil
}

func TestPrepareRunAcceptsLegacyOrchestratorSession(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var gotModels []string
	rt, err := New(Options{
		RootDir:     root,
		Workspace:   root,
		SettingsDir: t.TempDir(),
		Env: map[string]string{
			"ARES_LANG":     "en",
			"ARES_DATA_DIR": filepath.Join(t.TempDir(), "data"),
		},
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike {
			gotModels = append(gotModels, string(role)+"="+model)
			return &recordingLLM{role: role, model: model}
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if rt.Primary != "orchestrator_smart" {
		t.Fatalf("default primary = %q", rt.Primary)
	}
	legacy, err := rt.Storage.CreateSession("Legacy", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	prep, err := rt.PrepareRun(legacy.ID, "continue legacy", "manual", "", "", nil)
	if err != nil {
		t.Fatalf("PrepareRun legacy orchestrator: %v", err)
	}
	if prep.Session.ID != legacy.ID || prep.Session.Role != "orchestrator" {
		t.Errorf("prepared session = %+v", prep.Session)
	}
	system, err := rt.NewAgentSystem(nil)
	if err != nil {
		t.Fatalf("NewAgentSystem: %v", err)
	}
	out, err := system.Run(context.Background(), agent.RoleName(prep.Session.Role), prep.Input, agent.RunOptions{SessionID: prep.Session.ID})
	if err != nil {
		t.Fatalf("Run legacy orchestrator: %v", err)
	}
	if out.Text != "ok orchestrator deepseek-flash" {
		t.Errorf("outcome = %+v", out)
	}
	if len(gotModels) == 0 || gotModels[0] != "orchestrator=deepseek-flash" {
		t.Errorf("LLMFactory models = %v", gotModels)
	}
	workerSess, err := rt.Storage.CreateSession("Worker", "worker", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rt.PrepareRun(workerSess.ID, "nope", "manual", "", "", nil); err == nil {
		t.Error("PrepareRun must reject subagent-only worker session")
	}
	// новая сессия по-прежнему создаётся для primary
	prepNew, err := rt.PrepareRun("", "new task", "manual", "", "", nil)
	if err != nil {
		t.Fatalf("PrepareRun new: %v", err)
	}
	if prepNew.Session.Role != "orchestrator_smart" {
		t.Errorf("new session role = %q, want orchestrator_smart", prepNew.Session.Role)
	}
}

func TestRuntimeAppliesAgentsJSONModelAndEffort(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	settings := t.TempDir()
	agentsJSON := `{
		"default_agent": "coder",
		"agents": {
			"orchestrator_smart": {"model": "opencode-go/kimi-k3#high"},
			"worker": {"model": {"preset": "opencode-go", "model": "glm-5.3", "thinking": "low"}},
			"coder": {
				"system": "You are coder.",
				"tools": ["self_read", "self_write"],
				"model": "anthropic/claude-sonnet-4-5#medium"
			}
		}
	}`
	if err := os.WriteFile(filepath.Join(settings, "agents.json"), []byte(agentsJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	var gotModels []string
	rt, err := New(Options{
		RootDir:     root,
		Workspace:   root,
		SettingsDir: settings,
		Env: map[string]string{
			"ARES_LANG":     "en",
			"ARES_DATA_DIR": filepath.Join(t.TempDir(), "data"),
		},
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike {
			gotModels = append(gotModels, string(role)+"="+model)
			return &recordingLLM{role: role, model: model}
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if rt.Primary != "coder" {
		t.Fatalf("Primary = %q, want coder", rt.Primary)
	}
	smart := rt.Roles.Role("orchestrator_smart")
	if smart.Provider != "openai" || smart.Model != "kimi-k3" || smart.BaseURL != "https://opencode.ai/inference/go/openai/v1" || smart.ReasoningEffort != "high" {
		t.Errorf("orchestrator_smart resolved = %+v", smart)
	}
	worker := rt.Roles.Role("worker")
	if worker.Provider != "openai" || worker.Model != "glm-5.3" || worker.BaseURL != "https://opencode.ai/inference/go/openai/v1" || worker.ReasoningEffort != "low" {
		t.Errorf("worker resolved = %+v", worker)
	}
	coder := rt.Roles.Role("coder")
	if coder.Provider != "anthropic" || coder.Model != "claude-sonnet-4-5" || coder.BaseURL != "https://api.anthropic.com" || coder.ReasoningEffort != "medium" {
		t.Errorf("coder resolved = %+v", coder)
	}

	system, err := rt.NewAgentSystem(nil)
	if err != nil {
		t.Fatalf("NewAgentSystem: %v", err)
	}
	out, err := system.Run(context.Background(), "coder", "hi", agent.RunOptions{})
	if err != nil {
		t.Fatalf("Run coder: %v", err)
	}
	if out.Text != "ok coder claude-sonnet-4-5" {
		t.Errorf("outcome = %+v", out)
	}
	if len(gotModels) == 0 || gotModels[0] != "coder=claude-sonnet-4-5" {
		t.Errorf("LLMFactory models = %v", gotModels)
	}

	// env-переопределение модели агента важнее agents.json (в т.ч. для кастомного имени)
	rt2, err := New(Options{
		RootDir:     root,
		Workspace:   root,
		SettingsDir: settings,
		Env: map[string]string{
			"ARES_LANG":                     "en",
			"ARES_DATA_DIR":                 filepath.Join(t.TempDir(), "data"),
			"ARES_ORCHESTRATOR_SMART_MODEL": "env-smart-model",
			"ARES_CODER_MODEL":              "env-coder-model",
		},
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike {
			return &recordingLLM{role: role, model: model}
		},
	})
	if err != nil {
		t.Fatalf("New with env: %v", err)
	}
	if got := rt2.Roles.Role("orchestrator_smart").Model; got != "env-smart-model" {
		t.Errorf("ARES_ORCHESTRATOR_SMART_MODEL = %q", got)
	}
	if got := rt2.Roles.Role("coder").Model; got != "env-coder-model" {
		t.Errorf("ARES_CODER_MODEL = %q", got)
	}
}
