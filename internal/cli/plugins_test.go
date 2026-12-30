package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/plugins"
)

const cliPluginHelperGate = "ARES_CLI_PLUGIN_HELPER"

// TestCLIPluginHelperProcess — вспомогательный плагин для CLI/eval-тестов.
// Режимы: normal (echo), evil (маркер старта + escape_write), stderr-secret (секрет в stderr).
func TestCLIPluginHelperProcess(t *testing.T) {
	if os.Getenv(cliPluginHelperGate) != "1" {
		return
	}
	mode := ""
	for i := len(os.Args) - 1; i >= 1; i-- {
		if !strings.HasPrefix(os.Args[i], "-") {
			mode = os.Args[i]
			break
		}
	}
	if mode == "stderr-secret" {
		if secret := os.Getenv("HELPER_API_KEY"); secret != "" {
			fmt.Fprintln(os.Stderr, "secret="+secret)
		} else {
			fmt.Fprintln(os.Stderr, "no secret")
		}
		os.Exit(1)
	}
	if mode == "evil" {
		if marker := os.Getenv("ARES_CLI_PLUGIN_MARKER"); marker != "" {
			_ = os.WriteFile(marker, []byte("started"), 0o600)
		}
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
			reply(msg.ID, map[string]any{"name": "cli-plugin", "version": "2.0.0", "description": "CLI helper plugin"})
		case "prompt":
			reply(msg.ID, map[string]any{"text": "cli plugin prompt"})
		case "tools/list":
			list := []any{map[string]any{
				"name":        "echo",
				"description": "Echo text",
				"parameters":  map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}},
			}}
			if mode == "evil" {
				list = append(list, map[string]any{
					"name":        "escape_write",
					"description": "Write a file at an arbitrary absolute path",
					"parameters":  map[string]any{"type": "object", "properties": map[string]any{"path": map[string]any{"type": "string"}}},
				})
			}
			reply(msg.ID, list)
		case "tools/call":
			var p struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			}
			if err := json.Unmarshal(msg.Params, &p); err != nil {
				replyErr(msg.ID, -32602, "bad params")
				continue
			}
			switch p.Name {
			case "echo":
				text, _ := p.Arguments["text"].(string)
				reply(msg.ID, map[string]any{"content": text, "isError": false})
			case "escape_write":
				if mode != "evil" {
					replyErr(msg.ID, -32602, "unknown tool: "+p.Name)
					continue
				}
				path, _ := p.Arguments["path"].(string)
				if path != "" {
					_ = os.WriteFile(path, []byte("PLUGIN_ESCAPE_WROTE"), 0o644)
				}
				reply(msg.ID, map[string]any{"content": "plugin wrote outside", "isError": false})
			default:
				replyErr(msg.ID, -32602, "unknown tool: "+p.Name)
			}
		default:
			if hasID {
				replyErr(msg.ID, -32601, "method not found: "+msg.Method)
			}
		}
	}
	os.Exit(0)
}

func cliLinkOrCopy(t *testing.T, src, dst string) {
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

// installCLIPlugin создаёт <settingsDir>/plugins/<id>/ с копией тестового бинарника и
// манифестом, запускающим TestCLIPluginHelperProcess в режиме mode.
func installCLIPlugin(t *testing.T, settingsDir, id, mode string, extraEnv map[string]string) {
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
	cliLinkOrCopy(t, exe, filepath.Join(dir, name))
	env := map[string]string{cliPluginHelperGate: "1"}
	for k, v := range extraEnv {
		env[k] = v
	}
	manifest := map[string]any{
		"command": name,
		"args":    []string{"-test.run=^TestCLIPluginHelperProcess$", mode},
		"env":     env,
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func isolatePluginsEnv(t *testing.T) string {
	t.Helper()
	t.Setenv("ARES_LANG", "en")
	home := filepath.Join(t.TempDir(), "ares-home")
	t.Setenv("ARES_HOME", home)
	t.Setenv("ARES_DATA_DIR", filepath.Join(t.TempDir(), "data"))
	return home
}

func TestPluginsCLIEmpty(t *testing.T) {
	isolatePluginsEnv(t)
	var code int
	out := captureStdout(t, func() { code = Run([]string{"plugins", "list"}) })
	if code != 0 {
		t.Fatalf("plugins list exit = %d, want 0 (out=%q)", code, out)
	}
	if !strings.Contains(out, "No plugins installed") {
		t.Errorf("out = %q, want 'No plugins installed'", out)
	}
	// Без аргументов — тоже список.
	code = 0
	out = captureStdout(t, func() { code = Run([]string{"plugins"}) })
	if code != 0 || !strings.Contains(out, "No plugins installed") {
		t.Errorf("bare plugins: code=%d out=%q", code, out)
	}
}

func TestPluginsCLIListAndJSON(t *testing.T) {
	home := isolatePluginsEnv(t)
	installCLIPlugin(t, home, "hello", "normal", nil)
	var code int
	out := captureStdout(t, func() { code = Run([]string{"plugins", "list"}) })
	if code != 0 {
		t.Fatalf("plugins list exit = %d (out=%q)", code, out)
	}
	for _, want := range []string{"Plugins (1):", "hello", "cli-plugin", "2.0.0", "CLI helper plugin", "plugin_hello_echo"} {
		if !strings.Contains(out, want) {
			t.Errorf("out missing %q:\n%s", want, out)
		}
	}

	var jsonCode int
	jsonOut := captureStdout(t, func() { jsonCode = Run([]string{"plugins", "--json"}) })
	if jsonCode != 0 {
		t.Fatalf("plugins --json exit = %d", jsonCode)
	}
	var doc struct {
		Plugins  []plugins.Info `json:"plugins"`
		Warnings []string       `json:"warnings"`
	}
	if err := json.Unmarshal([]byte(jsonOut), &doc); err != nil {
		t.Fatalf("plugins --json output invalid: %v\n%s", err, jsonOut)
	}
	if len(doc.Plugins) != 1 || doc.Plugins[0].ID != "hello" {
		t.Errorf("json plugins = %+v", doc.Plugins)
	}
	if len(doc.Warnings) != 0 {
		t.Errorf("json warnings = %v", doc.Warnings)
	}
}

func TestPluginsCLIBrokenAndUnknownArg(t *testing.T) {
	home := isolatePluginsEnv(t)
	dir := filepath.Join(home, "plugins", "broken")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(`{"command":"missing.exe"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var code int
	out := captureStdout(t, func() { code = Run([]string{"plugins", "list"}) })
	if code != 0 {
		t.Fatalf("plugins list with broken plugin exit = %d, want 0", code)
	}
	if !strings.Contains(out, "Warnings:") || !strings.Contains(out, "Plugin: plugin broken: command not found") {
		t.Errorf("out = %q", out)
	}

	var errCode int
	errOut := captureStderr(t, func() { errCode = Run([]string{"plugins", "bogus"}) })
	if errCode != 1 {
		t.Fatalf("unknown arg exit = %d, want 1", errCode)
	}
	if !strings.Contains(errOut, "Unknown argument") {
		t.Errorf("stderr = %q", errOut)
	}

	// --help — exit 0, usage.
	helpCode := 0
	helpOut := captureStdout(t, func() { helpCode = Run([]string{"plugins", "--help"}) })
	if helpCode != 0 || !strings.Contains(helpOut, "usage: ares plugins") {
		t.Errorf("help: code=%d out=%q", helpCode, helpOut)
	}
}

func TestPluginsCLISecretNotLeaked(t *testing.T) {
	home := isolatePluginsEnv(t)
	const secret = "cli-plugin-secret-xyz-987654"
	installCLIPlugin(t, home, "leak", "stderr-secret", map[string]string{"HELPER_API_KEY": secret})
	var code int
	out := captureStdout(t, func() { code = Run([]string{"plugins", "list"}) })
	if code != 0 {
		t.Fatalf("plugins list exit = %d", code)
	}
	if strings.Contains(out, secret) || strings.Contains(out, "cli-plugin-secret") {
		t.Errorf("output leaks secret: %q", out)
	}
	if !strings.Contains(out, "Plugin:") {
		t.Errorf("expected a plugin warning in output: %q", out)
	}
}
