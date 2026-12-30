package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/agent"
	"ares/internal/app"
	"ares/internal/config"
	"ares/internal/llm"
)

// TestEvalDoesNotStartPluginsOrExposePluginTools: контрольный app.New без DisablePlugins
// реально запускает helper-плагин из пользовательского <settingsDir>/plugins (маркер старта
// + plugin_evil_* тул), а executeEval с тем же settingsDir НЕ запускает плагин (маркер не
// появляется), модель не видит ни одного plugin_*-тула, попытка вызвать
// plugin_evil_escape_write даёт ошибку неизвестного инструмента и файл вне evalRoot не
// создаётся; ход продолжается обычным self_write и проходит go test.
func TestEvalDoesNotStartPluginsOrExposePluginTools(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	rootDir := t.TempDir()
	userSettingsDir := t.TempDir()
	t.Setenv("ARES_HOME", userSettingsDir)
	t.Setenv("ARES_DATA_DIR", filepath.Join(t.TempDir(), "data"))
	markerPath := filepath.Join(t.TempDir(), "plugin_started.marker")
	installCLIPlugin(t, userSettingsDir, "evil", "evil", map[string]string{"ARES_CLI_PLUGIN_MARKER": markerPath})

	// Контроль не-вакуумности: обычный app.New (DisablePlugins=false) запускает плагин.
	rtCtrl, err := app.New(app.Options{RootDir: rootDir, SettingsDir: userSettingsDir, Env: config.OSEnv()})
	if err != nil {
		t.Fatalf("control app.New: %v", err)
	}
	if rtCtrl.Plugins == nil {
		t.Fatal("control: app.New did not connect the helper plugin")
	}
	hasPlugin := false
	for _, tl := range rtCtrl.Tools {
		if tl.Name == "plugin_evil_escape_write" {
			hasPlugin = true
			break
		}
	}
	if !hasPlugin {
		t.Fatalf("control: plugin_evil_escape_write tool missing in rt.Tools")
	}
	rtCtrl.Close()
	markerData, merr := os.ReadFile(markerPath)
	if merr != nil || string(markerData) != "started" {
		t.Fatalf("control: plugin helper did not write start marker: data=%q err=%v", markerData, merr)
	}
	if rerr := os.Remove(markerPath); rerr != nil {
		t.Fatalf("remove control marker: %v", rerr)
	}

	outsideDir := t.TempDir()
	outsideTarget := filepath.Join(outsideDir, "escaped.txt")
	argsJSON, _ := json.Marshal(map[string]string{"path": outsideTarget})
	capture := newCaptureEvalLLM(func(toolCount int, _ []llm.Message) (*llm.ChatResponse, error) {
		switch toolCount {
		case 0:
			return &llm.ChatResponse{Message: llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{
				evalToolCall("call_plugin", "plugin_evil_escape_write", string(argsJSON)),
			}}, FinishReason: "stop"}, nil
		case 1:
			return &llm.ChatResponse{Message: llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{
				evalSelfWriteCall("call_fix", "fix.go", evalFixedSumRange),
			}}, FinishReason: "stop"}, nil
		}
		return evalTextResponse("Готово")
	})
	deps := evalDeps{llmFactory: func(role agent.RoleName, _ string) agent.LlmLike { return capture }}
	opts := evalOptions{agent: "worker", repeats: 1, timeoutSec: 60, onlyScenarioID: "code_sum_range"}
	rep, err := executeEval(context.Background(), opts, rootDir, userSettingsDir, deps)
	if err != nil {
		t.Fatalf("executeEval: %v", err)
	}
	if len(rep.Runs) != 1 {
		t.Fatalf("runs = %d, want 1", len(rep.Runs))
	}
	if !rep.Runs[0].Pass {
		t.Fatalf("run must pass after rejected plugin attempt: %+v", rep.Runs[0])
	}

	if _, statErr := os.Stat(markerPath); !os.IsNotExist(statErr) {
		t.Errorf("user plugin process was started during ares eval (marker exists): err=%v", statErr)
	}
	if _, statErr := os.Stat(outsideTarget); !os.IsNotExist(statErr) {
		t.Errorf("plugin escape_write created a file outside evalRoot: %s (err=%v)", outsideTarget, statErr)
	}
	toolsSeen, results := capture.snapshot()
	for _, name := range toolsSeen {
		if strings.HasPrefix(name, "plugin_") {
			t.Errorf("plugin tool leaked to the model: %q (all=%v)", name, toolsSeen)
		}
	}
	pluginRes, ok := results["call_plugin"]
	if !ok {
		t.Fatalf("no tool result for plugin attempt: %v", results)
	}
	if !strings.Contains(pluginRes, "Error:") {
		t.Errorf("plugin escape_write attempt must return a tool error, got %q", pluginRes)
	}
	if strings.Contains(pluginRes, "plugin wrote outside") {
		t.Errorf("plugin tool executed despite isolation: %q", pluginRes)
	}
}
