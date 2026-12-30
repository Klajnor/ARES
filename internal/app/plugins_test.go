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

	"ares/internal/config"
	"ares/internal/tools"
)

const appPluginHelperGate = "ARES_APP_PLUGIN_HELPER"

// TestAppPluginHelperProcess — минимальный плагин ARES для тестов app.New:
// initialize/tools/list/prompt/tools/call + уведомление shutdown.
func TestAppPluginHelperProcess(t *testing.T) {
	if os.Getenv(appPluginHelperGate) != "1" {
		return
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
		case "shutdown":
			os.Exit(0)
		case "initialize":
			reply(msg.ID, map[string]any{"name": "app-helper-plugin", "version": "0.2.0", "description": "App helper plugin"})
		case "prompt":
			reply(msg.ID, map[string]any{"text": "PLUGIN_PROMPT_FRAGMENT"})
		case "tools/list":
			reply(msg.ID, []any{map[string]any{
				"name":        "echo",
				"description": "Echo text",
				"parameters":  map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}},
			}})
		case "tools/call":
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
			reply(msg.ID, map[string]any{"content": text, "isError": false})
		default:
			if hasID {
				replyErr(msg.ID, -32601, "method not found: "+msg.Method)
			}
		}
	}
	os.Exit(0)
}

func appLinkOrCopy(t *testing.T, src, dst string) {
	t.Helper()
	if err := os.Link(src, dst); err == nil {
		return
	}
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read test exe: %v", err)
	}
	if err := os.WriteFile(dst, data, 0o755); err != nil {
		t.Fatalf("copy test exe: %v", err)
	}
}

// installAppPlugin создаёт <settingsDir>/plugins/<id>/ с копией тестового бинарника и
// манифестом, запускающим TestAppPluginHelperProcess.
func installAppPlugin(t *testing.T, settingsDir, id string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	dir := filepath.Join(settingsDir, "plugins", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	name := filepath.Base(exe)
	appLinkOrCopy(t, exe, filepath.Join(dir, name))
	manifest := map[string]any{
		"command": name,
		"args":    []string{"-test.run=^TestAppPluginHelperProcess$"},
		"env":     map[string]string{appPluginHelperGate: "1"},
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func findTool(list []tools.Tool, name string) (tools.Tool, bool) {
	for _, tl := range list {
		if tl.Name == name {
			return tl, true
		}
	}
	return tools.Tool{}, false
}

func TestAppPluginsIntegration(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	t.Setenv("ARES_HOME", t.TempDir())
	t.Setenv("ARES_DATA_DIR", filepath.Join(t.TempDir(), "data"))
	settingsDir := t.TempDir()
	rootDir := t.TempDir()
	installAppPlugin(t, settingsDir, "hello")

	rt, err := New(Options{RootDir: rootDir, SettingsDir: settingsDir, Env: config.OSEnv()})
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	if rt.Plugins == nil {
		t.Fatal("rt.Plugins is nil")
	}
	if len(rt.Warnings) != 0 {
		t.Errorf("warnings = %v", rt.Warnings)
	}
	tool, ok := findTool(rt.Tools, "plugin_hello_echo")
	if !ok {
		t.Fatalf("plugin_hello_echo missing in rt.Tools")
	}
	if tool.ExecutionMode != "" {
		t.Errorf("plugin tool ExecutionMode = %q, want empty", tool.ExecutionMode)
	}
	foundPrompt := false
	for _, p := range rt.extraPrompts {
		if strings.Contains(p, "PLUGIN_PROMPT_FRAGMENT") {
			foundPrompt = true
		}
	}
	if !foundPrompt {
		t.Errorf("plugin prompt missing in extraPrompts: %v", rt.extraPrompts)
	}
	_, workerHas := findTool(rt.Roles.ToolsForRole("worker", rt.Tools), "plugin_hello_echo")
	if !workerHas {
		t.Error("worker must get plugin_hello_echo")
	}
	_, exploreHas := findTool(rt.Roles.ToolsForRole("explore", rt.Tools), "plugin_hello_echo")
	if exploreHas {
		t.Error("explore must never get plugin_hello_echo")
	}
	out, err := tool.Execute(context.Background(), map[string]any{"text": "hi"}, tools.ToolContext{})
	if err != nil || out != "hi" {
		t.Fatalf("plugin tool = %q, %v", out, err)
	}

	rt.Close()
	if _, err := tool.Execute(context.Background(), map[string]any{"text": "x"}, tools.ToolContext{}); err == nil {
		t.Error("plugin tool after Close: expected error")
	}
	// Повторный Close безопасен.
	rt.Close()
}

func TestAppPluginsWarningsPrefix(t *testing.T) {
	for _, lang := range []string{"en", "ru"} {
		t.Run(lang, func(t *testing.T) {
			t.Setenv("ARES_LANG", lang)
			t.Setenv("ARES_HOME", t.TempDir())
			t.Setenv("ARES_DATA_DIR", filepath.Join(t.TempDir(), "data"))
			settingsDir := t.TempDir()
			dir := filepath.Join(settingsDir, "plugins", "broken")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(`{"command":"missing.exe"}`), 0o600); err != nil {
				t.Fatal(err)
			}
			rt, err := New(Options{RootDir: t.TempDir(), SettingsDir: settingsDir, Env: config.OSEnv()})
			if err != nil {
				t.Fatalf("app.New: %v", err)
			}
			defer rt.Close()
			found := false
			for _, w := range rt.Warnings {
				if strings.HasPrefix(w, "Plugin: ") && strings.Contains(w, "command not found") {
					found = true
				}
			}
			if !found {
				t.Errorf("warnings = %v, want 'Plugin: ... command not found'", rt.Warnings)
			}
		})
	}
}

func TestAppPluginsDisabled(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	t.Setenv("ARES_HOME", t.TempDir())
	t.Setenv("ARES_DATA_DIR", filepath.Join(t.TempDir(), "data"))
	settingsDir := t.TempDir()
	dir := filepath.Join(settingsDir, "plugins", "broken")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(`{"command":"missing.exe"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	rt, err := New(Options{RootDir: t.TempDir(), SettingsDir: settingsDir, Env: config.OSEnv(), DisablePlugins: true})
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	defer rt.Close()
	if rt.Plugins != nil {
		t.Error("DisablePlugins: rt.Plugins must be nil")
	}
	for _, tl := range rt.Tools {
		if strings.HasPrefix(tl.Name, "plugin_") {
			t.Errorf("DisablePlugins: plugin tool in rt.Tools: %q", tl.Name)
		}
	}
	for _, w := range rt.Warnings {
		if strings.HasPrefix(w, "Plugin: ") {
			t.Errorf("DisablePlugins: plugin warning present: %q", w)
		}
	}
}
