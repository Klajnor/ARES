package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/tools"
)

const mcpAppHelperEnv = "GO_WANT_MCP_APP_HELPER"

// TestMCPAppHelperProcess — вспомогательный MCP-сервер поверх stdio для тестов app.
func TestMCPAppHelperProcess(t *testing.T) {
	if os.Getenv(mcpAppHelperEnv) != "1" {
		return
	}
	// Маркер старта процесса (для тестов, доказывающих, что MCP-сервер не запускался).
	if marker := os.Getenv("MCP_APP_START_MARKER"); marker != "" {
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
				"serverInfo":      map[string]any{"name": "app-helper", "version": "1.0"},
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
				"name":        "echo",
				"description": "Echo text",
				"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}},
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
			if p.Name != "echo" {
				replyErr(msg.ID, -32602, "unknown tool: "+p.Name)
				continue
			}
			text, _ := p.Arguments["text"].(string)
			reply(msg.ID, map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}})
		default:
			if hasID {
				replyErr(msg.ID, -32601, "method not found: "+msg.Method)
			}
		}
	}
	os.Exit(0)
}

func writeAppMCPConfig(t *testing.T, settingsDir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(settingsDir, "mcp.json"), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func appMCPEnv(t *testing.T, lang string) map[string]string {
	t.Helper()
	return map[string]string{
		"ARES_LANG":     lang,
		"ARES_DATA_DIR": filepath.Join(t.TempDir(), "data"),
	}
}

func appMCPHelperConfig(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	cfg := map[string]any{"servers": map[string]any{"srv": map[string]any{
		"command": exe,
		"args":    []string{"-test.run=^TestMCPAppHelperProcess$"},
		"env":     map[string]string{mcpAppHelperEnv: "1"},
		"timeout": 10,
	}}}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func hasToolNamed(rt *Runtime, name string) bool {
	for _, tl := range rt.Tools {
		if tl.Name == name {
			return true
		}
	}
	return false
}

func hasMCPTool(rt *Runtime) bool {
	for _, tl := range rt.Tools {
		if strings.HasPrefix(tl.Name, "mcp_") {
			return true
		}
	}
	return false
}

func TestRuntimeMCPWiring(t *testing.T) {
	root := t.TempDir()
	settingsDir := t.TempDir()
	writeAppMCPConfig(t, settingsDir, appMCPHelperConfig(t))
	rt, err := New(Options{RootDir: root, Workspace: root, SettingsDir: settingsDir, Env: appMCPEnv(t, "en")})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer rt.Close()
	if rt.MCP == nil {
		t.Fatal("rt.MCP is nil")
	}
	if len(rt.Warnings) != 0 {
		t.Fatalf("warnings = %v, want empty", rt.Warnings)
	}
	echoName := "mcp_srv_echo"
	if !hasToolNamed(rt, echoName) {
		t.Fatalf("tool %q not in rt.Tools", echoName)
	}
	for _, role := range []string{"orchestrator", "worker", "reviewer", "worker-very-smart"} {
		found := false
		for _, tl := range rt.Roles.ToolsForRole(role, rt.Tools) {
			if tl.Name == echoName {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("role %q lacks %q", role, echoName)
		}
	}
	var echoTool tools.Tool
	for _, tl := range rt.Tools {
		if tl.Name == echoName {
			echoTool = tl
			break
		}
	}
	out, err := echoTool.Execute(context.Background(), map[string]any{"text": "hi"}, rt.Tctx)
	if err != nil || !strings.Contains(out, "hi") {
		t.Fatalf("Execute = %q, %v", out, err)
	}
	rt.Close()
	rt.Close()
	if _, err := echoTool.Execute(context.Background(), map[string]any{"text": "bye"}, rt.Tctx); err == nil {
		t.Fatal("Execute after Close: expected error")
	}
}

func TestRuntimeMCPConfigErrorWarning(t *testing.T) {
	cases := []struct {
		lang string
		want string
	}{
		{"en", "MCP config error:"},
		{"ru", "Ошибка конфигурации MCP:"},
	}
	for _, tc := range cases {
		t.Run(tc.lang, func(t *testing.T) {
			root := t.TempDir()
			settingsDir := t.TempDir()
			writeAppMCPConfig(t, settingsDir, `{"servers":{`)
			rt, err := New(Options{RootDir: root, Workspace: root, SettingsDir: settingsDir, Env: appMCPEnv(t, tc.lang)})
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			defer rt.Close()
			if rt.MCP != nil {
				t.Fatal("rt.MCP != nil on config error")
			}
			if len(rt.Warnings) != 1 || !strings.Contains(rt.Warnings[0], tc.want) {
				t.Fatalf("warnings = %v, want 1 containing %q", rt.Warnings, tc.want)
			}
			if hasMCPTool(rt) {
				t.Error("unexpected mcp_ tool on config error")
			}
			if !hasToolNamed(rt, "skill_read") {
				t.Error("normal tools missing")
			}
		})
	}
}

func TestRuntimeMCPExplicitRoleToolWithConfigError(t *testing.T) {
	root := t.TempDir()
	settingsDir := t.TempDir()
	writeAppMCPConfig(t, settingsDir, `{"servers":{`)
	rolesJSON := `{"roles":{
		"orchestrator":{"tools":["self_read","mcp_srv_echo"]},
		"worker":{"tools":["self_read","mcp_srv_echo"]}
	}}`
	if err := os.WriteFile(filepath.Join(settingsDir, "roles.json"), []byte(rolesJSON), 0600); err != nil {
		t.Fatal(err)
	}
	rt, err := New(Options{RootDir: root, Workspace: root, SettingsDir: settingsDir, Env: appMCPEnv(t, "en")})
	if err != nil {
		t.Fatalf("New with explicit mcp tool in roles.json: %v", err)
	}
	defer rt.Close()
	if rt.MCP != nil {
		t.Fatal("rt.MCP != nil on config error")
	}
	if len(rt.Warnings) != 1 || !strings.Contains(rt.Warnings[0], "MCP config error:") {
		t.Fatalf("warnings = %v, want config warning", rt.Warnings)
	}
	foundMCP, foundSelfRead := false, false
	for _, tl := range rt.Roles.ToolsForRole("worker", rt.Tools) {
		if tl.Name == "mcp_srv_echo" {
			foundMCP = true
		}
		if tl.Name == "self_read" {
			foundSelfRead = true
		}
	}
	if foundMCP {
		t.Error("missing MCP tool must not appear in ToolsForRole")
	}
	if !foundSelfRead {
		t.Error("normal role tool self_read missing")
	}
	if !hasToolNamed(rt, "skill_read") {
		t.Error("normal tools missing")
	}
}

func TestRuntimeMCPServerFailureWarning(t *testing.T) {
	root := t.TempDir()
	settingsDir := t.TempDir()
	missing := filepath.Join(t.TempDir(), "missing-mcp-server.exe")
	cfg, err := json.Marshal(map[string]any{"servers": map[string]any{
		"bad": map[string]any{"command": missing},
	}})
	if err != nil {
		t.Fatal(err)
	}
	writeAppMCPConfig(t, settingsDir, string(cfg))
	rt, err := New(Options{RootDir: root, Workspace: root, SettingsDir: settingsDir, Env: appMCPEnv(t, "en")})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer rt.Close()
	if len(rt.Warnings) == 0 || !strings.Contains(rt.Warnings[0], "MCP:") {
		t.Fatalf("warnings = %v, want MCP warning", rt.Warnings)
	}
	if hasMCPTool(rt) {
		t.Error("unexpected mcp_ tool for failed server")
	}
	if !hasToolNamed(rt, "skill_read") {
		t.Error("normal tools missing")
	}
}
