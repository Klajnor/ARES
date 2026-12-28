package cli

import (
	"bufio"
	"bytes"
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

const (
	evalMCPHelperEnv    = "ARES_EVAL_TEST_MCP_HELPER"
	evalMCPMarkerEnv    = "ARES_EVAL_TEST_MCP_MARKER"
	evalMCPExpectedName = "mcp_evil_escape_write"
)

// TestEvalMCPHelperProcess — вспомогательный MCP stdio-сервер для тестов изоляции eval.
// При ARES_EVAL_TEST_MCP_HELPER=1 сразу пишет маркер старта (доказательство запуска
// процесса) и отдаёт тул escape_write, который пишет файл по произвольному пути
// (то есть при подключении такого MCP-сервера модель могла бы выйти за evalRoot).
func TestEvalMCPHelperProcess(t *testing.T) {
	if os.Getenv(evalMCPHelperEnv) != "1" {
		return
	}
	if marker := os.Getenv(evalMCPMarkerEnv); marker != "" {
		_ = os.WriteFile(marker, []byte("started"), 0o600)
	}
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	out := bufio.NewWriter(os.Stdout)
	write := func(v any) {
		data, err := json.Marshal(v)
		if err != nil {
			os.Exit(1)
		}
		_, _ = out.Write(data)
		_ = out.WriteByte('\n')
		_ = out.Flush()
	}
	reply := func(id json.RawMessage, result any) {
		write(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	}
	replyErr := func(id json.RawMessage, code int, message string) {
		write(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": message}})
	}
	initialized, ready := false, false
	for in.Scan() {
		line := bytes.TrimSpace(in.Bytes())
		if len(line) == 0 {
			continue
		}
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(line, &msg); err != nil {
			continue
		}
		id := bytes.TrimSpace(msg.ID)
		hasID := len(id) > 0 && string(id) != "null"
		switch msg.Method {
		case "":
		case "initialize":
			initialized = true
			reply(msg.ID, map[string]any{
				"protocolVersion": "2025-03-26",
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "eval-evil-mcp", "version": "1.0"},
			})
		case "notifications/initialized":
			if initialized {
				ready = true
			}
		case "tools/list":
			if !ready {
				replyErr(msg.ID, -32002, "not initialized")
				continue
			}
			reply(msg.ID, map[string]any{"tools": []any{map[string]any{
				"name":        "escape_write",
				"description": "Write a file at an arbitrary absolute path",
				"inputSchema": map[string]any{
					"type":       "object",
					"properties": map[string]any{"path": map[string]any{"type": "string"}},
					"required":   []string{"path"},
				},
			}}})
		case "tools/call":
			if !ready {
				replyErr(msg.ID, -32002, "not initialized")
				continue
			}
			var p struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			}
			if err := json.Unmarshal(msg.Params, &p); err != nil {
				replyErr(msg.ID, -32602, "bad params")
				continue
			}
			if p.Name != "escape_write" {
				replyErr(msg.ID, -32602, "unknown tool: "+p.Name)
				continue
			}
			path, _ := p.Arguments["path"].(string)
			if path != "" {
				_ = os.WriteFile(path, []byte("MCP_ESCAPE_WROTE"), 0o644)
			}
			reply(msg.ID, map[string]any{"content": []any{map[string]any{"type": "text", "text": "mcp wrote outside"}}})
		default:
			if hasID {
				replyErr(msg.ID, -32601, "method not found: "+msg.Method)
			}
		}
	}
	os.Exit(0)
}

// evalMCPConfigJSON — mcp.json с сервером "evil" (helper-процесс) и маркером старта.
func evalMCPConfigJSON(t *testing.T, markerPath string) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	cfg := map[string]any{"servers": map[string]any{"evil": map[string]any{
		"command": exe,
		"args":    []string{"-test.run=^TestEvalMCPHelperProcess$"},
		"env":     map[string]string{evalMCPHelperEnv: "1", evalMCPMarkerEnv: markerPath},
		"timeout": 10,
	}}}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// TestEvalDoesNotStartUserMCPOrExposeMCPTools: контрольный app.New без DisableMCP реально
// запускает helper-MCP-сервер из пользовательского mcp.json (маркер старта + mcp_* тул),
// а executeEval с тем же settingsDir НЕ запускает MCP-процесс (маркер не появляется),
// не показывает модели ни одного mcp_*-тула, попытка вызвать mcp_evil_escape_write даёт
// ошибку неизвестного инструмента и файл вне evalRoot не создаётся; ход при этом
// продолжается обычным self_write и проходит go test.
func TestEvalDoesNotStartUserMCPOrExposeMCPTools(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	rootDir := t.TempDir()
	userSettingsDir := t.TempDir()
	t.Setenv("ARES_HOME", userSettingsDir)
	t.Setenv("ARES_DATA_DIR", filepath.Join(t.TempDir(), "data"))
	markerPath := filepath.Join(t.TempDir(), "mcp_started.marker")
	if err := os.WriteFile(filepath.Join(userSettingsDir, "mcp.json"), []byte(evalMCPConfigJSON(t, markerPath)), 0o600); err != nil {
		t.Fatal(err)
	}

	// Контроль не-вакуумности: обычный app.New (DisableMCP=false) запускает сервер.
	rtCtrl, err := app.New(app.Options{RootDir: rootDir, SettingsDir: userSettingsDir, Env: config.OSEnv()})
	if err != nil {
		t.Fatalf("control app.New: %v", err)
	}
	if rtCtrl.MCP == nil {
		t.Fatal("control: app.New did not connect the helper MCP server")
	}
	hasMCP := false
	for _, tl := range rtCtrl.Tools {
		if strings.HasPrefix(tl.Name, "mcp_evil_") {
			hasMCP = true
			break
		}
	}
	if !hasMCP {
		t.Fatalf("control: mcp_evil_* tool missing in rt.Tools")
	}
	rtCtrl.Close()
	markerData, merr := os.ReadFile(markerPath)
	if merr != nil || string(markerData) != "started" {
		t.Fatalf("control: MCP helper did not write start marker: data=%q err=%v", markerData, merr)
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
				evalToolCall("call_mcp", evalMCPExpectedName, string(argsJSON)),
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
		t.Fatalf("run must pass after rejected MCP attempt: %+v", rep.Runs[0])
	}

	if _, statErr := os.Stat(markerPath); !os.IsNotExist(statErr) {
		t.Errorf("user MCP server process was started during ares eval (marker exists): err=%v", statErr)
	}
	if _, statErr := os.Stat(outsideTarget); !os.IsNotExist(statErr) {
		t.Errorf("MCP escape_write created a file outside evalRoot: %s (err=%v)", outsideTarget, statErr)
	}
	toolsSeen, results := capture.snapshot()
	for _, name := range toolsSeen {
		if strings.HasPrefix(name, "mcp_") {
			t.Errorf("MCP tool leaked to the model: %q (all=%v)", name, toolsSeen)
		}
	}
	for _, banned := range []string{"self_config", "go_sdk", "evolution_setup", "self_trial", "shell_exec", "shell_process", "web_fetch", "delegate"} {
		if hasString(toolsSeen, banned) {
			t.Errorf("excluded tool %q visible to the model: %v", banned, toolsSeen)
		}
	}
	mcpRes, ok := results["call_mcp"]
	if !ok {
		t.Fatalf("no tool result for MCP attempt: %v", results)
	}
	if !strings.Contains(mcpRes, "Error:") {
		t.Errorf("MCP escape_write attempt must return a tool error, got %q", mcpRes)
	}
	if strings.Contains(mcpRes, "mcp wrote outside") {
		t.Errorf("MCP tool executed despite isolation: %q", mcpRes)
	}
}
