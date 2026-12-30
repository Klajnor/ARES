package plugins

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"ares/internal/security"
	"ares/internal/tools"
)

const pluginHelperGate = "GO_WANT_PLUGIN_HELPER"

var helperLongTool = strings.Repeat("x", 70)

// TestPluginHelperProcess — вспомогательный плагин поверх stdio (построчный JSON-RPC 2.0).
// Запускается тестами как: <test-exe> -test.run=^TestPluginHelperProcess$ <mode>.
func TestPluginHelperProcess(t *testing.T) {
	if os.Getenv(pluginHelperGate) != "1" {
		return
	}
	mode := ""
	for i := len(os.Args) - 1; i >= 1; i-- {
		if !strings.HasPrefix(os.Args[i], "-") {
			mode = os.Args[i]
			break
		}
	}
	switch mode {
	case "exit":
		os.Exit(1)
	case "stderr-secret":
		if secret := os.Getenv("HELPER_API_KEY"); secret != "" {
			fmt.Fprintln(os.Stderr, strings.Repeat("a", 480)+secret+strings.Repeat("b", 100))
		} else {
			fmt.Fprintln(os.Stderr, "helper stderr marker")
		}
		os.Exit(1)
	case "shutdown-marker":
		runPluginServer(mode, os.Getenv("HELPER_MARKER"))
		os.Exit(0)
	default:
		runPluginServer(mode, "")
		os.Exit(0)
	}
}

func runPluginServer(mode, marker string) {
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
	allTools := func() []any {
		return []any{
			map[string]any{"name": "echo", "description": "Echo text", "parameters": map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}}},
			map[string]any{"name": "fail", "description": "Always fails"},
			map[string]any{"name": "long", "description": "Long output"},
			map[string]any{"name": "secret", "description": "Secret value"},
			map[string]any{"name": "slow", "description": "Slow tool"},
			map[string]any{"name": "crash", "description": "Crashes"},
			map[string]any{"name": "weird.tool name", "description": "Weird"},
			map[string]any{"name": helperLongTool, "description": "Long name"},
			map[string]any{"name": "col.a", "description": "col dot"},
			map[string]any{"name": "col a", "description": "col space"},
		}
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
			// ответ на запрос плагин→ARES
		case "shutdown":
			if mode == "shutdown-marker" && marker != "" {
				_ = os.WriteFile(marker, []byte("shutdown"), 0o600)
				os.Exit(0)
			}
		case "initialize":
			switch mode {
			case "ignore-optional":
				continue
			case "no-optional":
				if hasID {
					replyErr(msg.ID, -32601, "method not found: initialize")
				}
				continue
			default:
				reply(msg.ID, map[string]any{"name": "helper-plugin", "version": "1.2.3", "description": "Helper plugin"})
			}
		case "prompt":
			switch mode {
			case "ignore-optional":
				continue
			case "no-optional":
				if hasID {
					replyErr(msg.ID, -32601, "method not found: prompt")
				}
				continue
			case "prompt-secret":
				reply(msg.ID, map[string]any{"text": "key=" + os.Getenv("HELPER_API_KEY")})
			case "longprompt":
				reply(msg.ID, map[string]any{"text": strings.Repeat("p", 5000)})
			default:
				reply(msg.ID, map[string]any{"text": "helper prompt text"})
			}
		case "tools/list":
			switch mode {
			case "badlist":
				reply(msg.ID, "nope")
			case "wrapped":
				reply(msg.ID, map[string]any{"tools": []any{
					map[string]any{"name": "echo", "description": "Echo text", "parameters": map[string]any{"type": "object"}},
				}})
			default:
				reply(msg.ID, allTools())
			}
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
			case "fail":
				reply(msg.ID, map[string]any{"content": "boom", "isError": true})
			case "long":
				reply(msg.ID, map[string]any{"content": strings.Repeat("x", 50000)})
			case "secret":
				reply(msg.ID, map[string]any{"content": os.Getenv("HELPER_API_KEY")})
			case "slow":
				time.Sleep(3 * time.Second)
				reply(msg.ID, map[string]any{"content": "late"})
			case "crash":
				os.Exit(1)
			case "weird.tool name":
				reply(msg.ID, map[string]any{"content": "weird"})
			case helperLongTool:
				reply(msg.ID, map[string]any{"content": "longname"})
			case "col.a":
				reply(msg.ID, map[string]any{"content": "dot"})
			case "col a":
				reply(msg.ID, map[string]any{"content": "space"})
			default:
				if hasID {
					replyErr(msg.ID, -32602, "unknown tool: "+p.Name)
				}
			}
		default:
			if hasID {
				replyErr(msg.ID, -32601, "method not found: "+msg.Method)
			}
		}
	}
}

func linkOrCopy(t *testing.T, src, dst string) {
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

// installPlugin создаёт <settingsDir>/plugins/<id>/ с копией тестового бинарника и
// манифестом, запускающим helper-процесс в режиме mode.
func installPlugin(t *testing.T, settingsDir, id, mode string, extraEnv map[string]string, modify func(m map[string]any)) {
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
	linkOrCopy(t, exe, filepath.Join(dir, name))
	env := map[string]string{pluginHelperGate: "1"}
	for k, v := range extraEnv {
		env[k] = v
	}
	m := map[string]any{
		"command": name,
		"args":    []string{"-test.run=^TestPluginHelperProcess$", mode},
		"env":     env,
	}
	if modify != nil {
		modify(m)
	}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeRawManifest(t *testing.T, settingsDir, id, content string) {
	t.Helper()
	dir := filepath.Join(settingsDir, "plugins", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func toolsByName(list []tools.Tool) map[string]tools.Tool {
	out := make(map[string]tools.Tool, len(list))
	for _, tl := range list {
		out[tl.Name] = tl
	}
	return out
}

func TestDiscover(t *testing.T) {
	settings := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	exeName := filepath.Base(exe)
	mkPlugin := func(id, manifest string, withExe bool) {
		dir := filepath.Join(settings, "plugins", id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if withExe {
			linkOrCopy(t, exe, filepath.Join(dir, exeName))
		}
		if manifest != "" {
			if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(manifest), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}

	mkPlugin("alpha", `{"command":"`+exeName+`","name":"Alpha","timeout_ms":0}`, true)
	mkPlugin("beta", `{"command":"`+exeName+`","enabled":false}`, true)
	mkPlugin("no-manifest", "", false)
	mkPlugin("bad-json", `{"command":`, false)
	mkPlugin("empty-cmd", `{"command":"   "}`, false)
	mkPlugin("abs-cmd", `{"command":"C:\\Windows\\cmd.exe"}`, false)
	mkPlugin("dotdot-cmd", `{"command":"../x.exe"}`, false)
	mkPlugin("missing-cmd", `{"command":"missing.exe"}`, false)
	mkPlugin("timeout-low", `{"command":"`+exeName+`","timeout_ms":10}`, true)
	mkPlugin("timeout-high", `{"command":"`+exeName+`","timeout_ms":9999999}`, true)
	mkPlugin("BadID", `{"command":"x"}`, false)
	mkPlugin("BadID2", "", false)
	// не-каталог внутри plugins — пропускается
	if err := os.WriteFile(filepath.Join(settings, "plugins", "stray.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	found, warnings := discover(settings)
	ids := make([]string, 0, len(found))
	byID := map[string]discovered{}
	for _, d := range found {
		ids = append(ids, d.ID)
		byID[d.ID] = d
	}
	want := []string{"alpha", "timeout-high", "timeout-low"}
	if strings.Join(ids, ",") != strings.Join(want, ",") {
		t.Errorf("discovered ids = %v, want %v", ids, want)
	}
	if byID["alpha"].TimeoutMS != DefaultTimeoutMS {
		t.Errorf("alpha timeout = %d, want %d", byID["alpha"].TimeoutMS, DefaultTimeoutMS)
	}
	if byID["timeout-low"].TimeoutMS != MinTimeoutMS {
		t.Errorf("timeout-low = %d, want %d", byID["timeout-low"].TimeoutMS, MinTimeoutMS)
	}
	if byID["timeout-high"].TimeoutMS != MaxTimeoutMS {
		t.Errorf("timeout-high = %d, want %d", byID["timeout-high"].TimeoutMS, MaxTimeoutMS)
	}
	if len(warnings) != 7 {
		t.Fatalf("warnings = %d, want 7: %v", len(warnings), warnings)
	}
	joined := strings.Join(warnings, "\n")
	for _, want := range []string{
		"plugin BadID: invalid plugin id (allowed: a-z, 0-9, _, -)",
		"plugin abs-cmd: command must be relative to the plugin directory",
		"plugin bad-json: invalid plugin.json:",
		"plugin dotdot-cmd: command must be relative to the plugin directory",
		"plugin empty-cmd: command is required",
		"plugin missing-cmd: command not found: missing.exe",
		"plugin no-manifest: plugin.json not found",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing warning %q in:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "beta") || strings.Contains(joined, "BadID2") {
		t.Errorf("disabled/invalid-without-manifest plugins must be skipped silently: %v", warnings)
	}
}

func TestDiscoverEmptyAndMissingDir(t *testing.T) {
	if found, warns := discover(""); len(found) != 0 || len(warns) != 0 {
		t.Errorf("empty settingsDir: found=%v warns=%v", found, warns)
	}
	if found, warns := discover(t.TempDir()); len(found) != 0 || len(warns) != 0 {
		t.Errorf("missing plugins dir: found=%v warns=%v", found, warns)
	}
}

func TestDiscoverRegistersSecretEnv(t *testing.T) {
	const secret = "plugin-reg-secret-7f3a9c2e"
	settings := t.TempDir()
	installPlugin(t, settings, "alpha", "normal", map[string]string{"HELPER_API_KEY": secret}, nil)
	if _, warnings := discover(settings); len(warnings) != 0 {
		t.Fatalf("warnings = %v", warnings)
	}
	if got := security.Redact("key=" + secret); got != "key=***" {
		t.Errorf("секрет из env плагина не замаскирован: %q", got)
	}
}

func TestConnectNormalAndTools(t *testing.T) {
	settings := t.TempDir()
	const secret = "plugin-secret-value-123456"
	installPlugin(t, settings, "alpha", "normal", map[string]string{"HELPER_API_KEY": secret}, nil)
	mgr, warnings := ConnectAll(context.Background(), settings, "9.9.9")
	if len(warnings) != 0 {
		t.Fatalf("warnings = %v", warnings)
	}
	t.Cleanup(func() { _ = mgr.Close() })

	infos := mgr.Info()
	if len(infos) != 1 {
		t.Fatalf("infos = %d, want 1", len(infos))
	}
	info := infos[0]
	if info.ID != "alpha" || info.Name != "helper-plugin" || info.Version != "1.2.3" || info.Description != "Helper plugin" {
		t.Errorf("info = %+v", info)
	}
	if !info.Prompt {
		t.Error("info.Prompt must be true")
	}
	if prompts := mgr.Prompts(); len(prompts) != 1 || prompts[0] != "helper prompt text" {
		t.Errorf("prompts = %v", prompts)
	}

	byName := toolsByName(mgr.Tools())
	for _, name := range []string{
		"plugin_alpha_echo", "plugin_alpha_fail", "plugin_alpha_long", "plugin_alpha_secret",
		"plugin_alpha_slow", "plugin_alpha_crash", "plugin_alpha_weird_tool_name",
	} {
		if _, ok := byName[name]; !ok {
			t.Errorf("missing tool %q in %v", name, keysOf(byName))
		}
	}
	// Длинное имя ≤ 64 с суффиксом-хэшем.
	longRe := regexp.MustCompile(`^plugin_alpha_x{44}_[0-9a-f]{6}$`)
	foundLong := false
	colCount := 0
	for _, tl := range mgr.Tools() {
		if strings.HasPrefix(tl.Name, "plugin_alpha_xxx") {
			foundLong = true
			if len(tl.Name) != 64 || !longRe.MatchString(tl.Name) {
				t.Errorf("long tool name = %q (len %d)", tl.Name, len(tl.Name))
			}
		}
		if strings.HasPrefix(tl.Name, "plugin_alpha_col_a") {
			colCount++
		}
		if tl.ExecutionMode != "" {
			t.Errorf("plugin tool %q ExecutionMode = %q, want empty (parallel)", tl.Name, tl.ExecutionMode)
		}
	}
	if !foundLong {
		t.Error("long tool not found")
	}
	if colCount != 2 {
		t.Errorf("col_a collision tools = %d, want 2", colCount)
	}
	if desc := byName["plugin_alpha_fail"].Description; desc != "Always fails" {
		t.Errorf("fail description = %q", desc)
	}
	// Тул без parameters получает дефолтную схему.
	if got := string(byName["plugin_alpha_fail"].Parameters); got != defaultInputSchema {
		t.Errorf("fail parameters = %s, want %s", got, defaultInputSchema)
	}
	if !json.Valid(byName["plugin_alpha_echo"].Parameters) || !strings.Contains(string(byName["plugin_alpha_echo"].Parameters), `"text"`) {
		t.Errorf("echo parameters = %s", byName["plugin_alpha_echo"].Parameters)
	}

	ctx := context.Background()
	out, err := byName["plugin_alpha_echo"].Execute(ctx, map[string]any{"text": "hello"}, tools.ToolContext{})
	if err != nil || out != "hello" {
		t.Fatalf("echo = %q, %v", out, err)
	}
	out, err = byName["plugin_alpha_echo"].Execute(ctx, map[string]any{}, tools.ToolContext{})
	if err != nil || out != "(no output)" {
		t.Fatalf("empty echo = %q, %v", out, err)
	}
	out, err = byName["plugin_alpha_fail"].Execute(ctx, nil, tools.ToolContext{})
	if err == nil || out != "" || err.Error() != "boom" {
		t.Fatalf("fail = %q, %v", out, err)
	}
	out, err = byName["plugin_alpha_long"].Execute(ctx, nil, tools.ToolContext{})
	if err != nil {
		t.Fatalf("long: %v", err)
	}
	if len([]rune(out)) != 30000 {
		t.Errorf("long output runes = %d, want 30000", len([]rune(out)))
	}
	out, err = byName["plugin_alpha_secret"].Execute(ctx, nil, tools.ToolContext{})
	if err != nil {
		t.Fatalf("secret: %v", err)
	}
	if out != "***" {
		t.Errorf("secret output = %q, want ***", out)
	}
	out, err = byName["plugin_alpha_weird_tool_name"].Execute(ctx, nil, tools.ToolContext{})
	if err != nil || out != "weird" {
		t.Fatalf("weird = %q, %v", out, err)
	}
}

func keysOf(m map[string]tools.Tool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestCallToolCrashAndRPCError(t *testing.T) {
	settings := t.TempDir()
	installPlugin(t, settings, "alpha", "normal", nil, nil)
	mgr, warnings := ConnectAll(context.Background(), settings, "1.0")
	if len(warnings) != 0 {
		t.Fatalf("warnings = %v", warnings)
	}
	t.Cleanup(func() { _ = mgr.Close() })
	byName := toolsByName(mgr.Tools())
	ctx := context.Background()

	// RPC-ошибка неизвестного тула (вызываем напрямую через клиент).
	client := mgr.clients[0]
	if _, _, err := client.CallTool(ctx, "nope", nil); err == nil || !strings.Contains(err.Error(), "plugin alpha:") || !strings.Contains(err.Error(), "unknown tool") {
		t.Fatalf("unknown tool err = %v", err)
	}

	// Падение процесса: ошибка соединения, затем любой вызов — снова ошибка.
	if _, err := byName["plugin_alpha_crash"].Execute(ctx, nil, tools.ToolContext{}); err == nil {
		t.Fatal("crash: expected error")
	}
	if _, err := byName["plugin_alpha_echo"].Execute(ctx, map[string]any{"text": "x"}, tools.ToolContext{}); err == nil || !strings.Contains(err.Error(), "plugin alpha:") {
		t.Fatalf("echo after crash = %v", err)
	}
}

func TestCallToolTimeout(t *testing.T) {
	settings := t.TempDir()
	installPlugin(t, settings, "slowpoke", "normal", nil, func(m map[string]any) {
		m["timeout_ms"] = 1000
	})
	mgr, warnings := ConnectAll(context.Background(), settings, "1.0")
	if len(warnings) != 0 {
		t.Fatalf("warnings = %v", warnings)
	}
	t.Cleanup(func() { _ = mgr.Close() })
	byName := toolsByName(mgr.Tools())
	start := time.Now()
	_, err := byName["plugin_slowpoke_slow"].Execute(context.Background(), nil, tools.ToolContext{})
	if err == nil {
		t.Fatal("slow: expected timeout error")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "timeout") {
		t.Errorf("slow err = %v, want timeout", err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("timeout error must wrap context.DeadlineExceeded: %v", err)
	}
	if d := time.Since(start); d < 500*time.Millisecond || d > 3*time.Second {
		t.Errorf("slow elapsed = %v, want ~1s", d)
	}
}

func TestCallToolConcurrent(t *testing.T) {
	settings := t.TempDir()
	installPlugin(t, settings, "alpha", "normal", nil, nil)
	mgr, warnings := ConnectAll(context.Background(), settings, "1.0")
	if len(warnings) != 0 {
		t.Fatalf("warnings = %v", warnings)
	}
	t.Cleanup(func() { _ = mgr.Close() })
	byName := toolsByName(mgr.Tools())
	echo := byName["plugin_alpha_echo"]

	const n = 4
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			want := fmt.Sprintf("text-%d", i)
			out, err := echo.Execute(context.Background(), map[string]any{"text": want}, tools.ToolContext{})
			if err != nil {
				errs <- err
				return
			}
			if out != want {
				errs <- fmt.Errorf("echo(%d) = %q, want %q", i, out, want)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

func TestOptionalMethods(t *testing.T) {
	prev := optionalTimeout
	optionalTimeout = 100 * time.Millisecond
	t.Cleanup(func() { optionalTimeout = prev })

	// no-optional: initialize/prompt отвечают -32601 → метаданные из манифеста, без промпта.
	settings := t.TempDir()
	installPlugin(t, settings, "noopt", "no-optional", nil, func(m map[string]any) {
		m["name"] = "manifest-name"
		m["version"] = "0.1.0"
		m["description"] = "manifest desc"
	})
	mgr, warnings := ConnectAll(context.Background(), settings, "1.0")
	if len(warnings) != 0 {
		t.Fatalf("no-optional warnings = %v", warnings)
	}
	infos := mgr.Info()
	if len(infos) != 1 || infos[0].Name != "manifest-name" || infos[0].Version != "0.1.0" || infos[0].Description != "manifest desc" {
		t.Errorf("no-optional info = %+v", infos)
	}
	if infos[0].Prompt || len(mgr.Prompts()) != 0 {
		t.Errorf("no-optional must have no prompt: %+v", infos[0])
	}
	_ = mgr.Close()

	// ignore-optional: initialize/prompt молчат → ждём ограниченно, без промпта.
	settings2 := t.TempDir()
	installPlugin(t, settings2, "ignore", "ignore-optional", nil, nil)
	start := time.Now()
	mgr2, warnings2 := ConnectAll(context.Background(), settings2, "1.0")
	elapsed := time.Since(start)
	if len(warnings2) != 0 {
		t.Fatalf("ignore-optional warnings = %v", warnings2)
	}
	if elapsed > 3*time.Second {
		t.Errorf("ignore-optional connect too slow: %v", elapsed)
	}
	if mgr2.Info()[0].Prompt || len(mgr2.Prompts()) != 0 {
		t.Errorf("ignore-optional must have no prompt")
	}
	// Тул всё равно работает.
	byName := toolsByName(mgr2.Tools())
	if out, err := byName["plugin_ignore_echo"].Execute(context.Background(), map[string]any{"text": "ok"}, tools.ToolContext{}); err != nil || out != "ok" {
		t.Fatalf("ignore-optional echo = %q, %v", out, err)
	}
	_ = mgr2.Close()
}

func TestPromptRedactionAndCap(t *testing.T) {
	const secret = "prompt-secret-value-abcdef"
	settings := t.TempDir()
	installPlugin(t, settings, "sec", "prompt-secret", map[string]string{"HELPER_API_KEY": secret}, nil)
	mgr, warnings := ConnectAll(context.Background(), settings, "1.0")
	if len(warnings) != 0 {
		t.Fatalf("warnings = %v", warnings)
	}
	prompts := mgr.Prompts()
	if len(prompts) != 1 || strings.Contains(prompts[0], secret) || prompts[0] != "key=***" {
		t.Errorf("secret prompt not redacted: %v", prompts)
	}
	_ = mgr.Close()

	settings2 := t.TempDir()
	installPlugin(t, settings2, "long", "longprompt", nil, nil)
	mgr2, warnings2 := ConnectAll(context.Background(), settings2, "1.0")
	if len(warnings2) != 0 {
		t.Fatalf("warnings = %v", warnings2)
	}
	p2 := mgr2.Prompts()
	if len(p2) != 1 || len([]rune(p2[0])) != MaxPromptRunes {
		t.Errorf("long prompt runes = %d, want %d", func() int {
			if len(p2) == 0 {
				return 0
			}
			return len([]rune(p2[0]))
		}(), MaxPromptRunes)
	}
	_ = mgr2.Close()
}

func TestWarningsAndGoodPlugin(t *testing.T) {
	const secret = "stderr-secret-value-9876543210"
	settings := t.TempDir()
	installPlugin(t, settings, "bad", "exit", nil, nil)
	installPlugin(t, settings, "stderry", "stderr-secret", map[string]string{"HELPER_API_KEY": secret}, nil)
	installPlugin(t, settings, "badlist", "badlist", nil, nil)
	installPlugin(t, settings, "good", "normal", nil, nil)

	mgr, warnings := ConnectAll(context.Background(), settings, "1.0")
	t.Cleanup(func() { _ = mgr.Close() })
	if len(warnings) != 3 {
		t.Fatalf("warnings = %d, want 3: %v", len(warnings), warnings)
	}
	joined := strings.Join(warnings, "\n")
	for _, want := range []string{"plugin bad:", "plugin stderry:", "plugin badlist:"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing warning prefix %q in:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, secret) {
		t.Errorf("warnings leak secret: %v", warnings)
	}
	if infos := mgr.Info(); len(infos) != 1 || infos[0].ID != "good" {
		t.Errorf("loaded infos = %+v, want good only", infos)
	}
	byName := toolsByName(mgr.Tools())
	if out, err := byName["plugin_good_echo"].Execute(context.Background(), map[string]any{"text": "alive"}, tools.ToolContext{}); err != nil || out != "alive" {
		t.Fatalf("good echo = %q, %v", out, err)
	}
	if mgrWarn := mgr.Warnings(); len(mgrWarn) != 3 {
		t.Errorf("Manager.Warnings() = %v, want 3", mgrWarn)
	}
}

func TestWrappedToolsList(t *testing.T) {
	settings := t.TempDir()
	installPlugin(t, settings, "wrapped", "wrapped", nil, nil)
	mgr, warnings := ConnectAll(context.Background(), settings, "1.0")
	if len(warnings) != 0 {
		t.Fatalf("warnings = %v", warnings)
	}
	t.Cleanup(func() { _ = mgr.Close() })
	byName := toolsByName(mgr.Tools())
	if _, ok := byName["plugin_wrapped_echo"]; !ok {
		t.Fatalf("wrapped tools/list not accepted: %v", keysOf(byName))
	}
}

func TestCloseIdempotentAndShutdown(t *testing.T) {
	settings := t.TempDir()
	marker := filepath.Join(t.TempDir(), "shutdown.marker")
	installPlugin(t, settings, "shut", "shutdown-marker", map[string]string{"HELPER_MARKER": marker}, nil)
	mgr, warnings := ConnectAll(context.Background(), settings, "1.0")
	if len(warnings) != 0 {
		t.Fatalf("warnings = %v", warnings)
	}
	byName := toolsByName(mgr.Tools())
	if err := mgr.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := mgr.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	// Процесс вышел сам после уведомления shutdown (маркер записан), waitCh закрыт.
	if _, err := os.Stat(marker); err != nil {
		t.Errorf("shutdown marker not written: %v", err)
	}
	if len(mgr.clients) == 0 {
		t.Fatal("no clients")
	}
	select {
	case <-mgr.clients[0].waitCh:
	default:
		t.Error("plugin process was not waited/closed after Close")
	}
	if _, err := byName["plugin_shut_echo"].Execute(context.Background(), map[string]any{"text": "x"}, tools.ToolContext{}); err == nil {
		t.Error("Execute after Close: expected error")
	}
}

func TestCallToolCanceledContext(t *testing.T) {
	settings := t.TempDir()
	installPlugin(t, settings, "alpha", "normal", nil, nil)
	mgr, warnings := ConnectAll(context.Background(), settings, "1.0")
	if len(warnings) != 0 {
		t.Fatalf("warnings = %v", warnings)
	}
	t.Cleanup(func() { _ = mgr.Close() })
	byName := toolsByName(mgr.Tools())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := byName["plugin_alpha_echo"].Execute(ctx, map[string]any{"text": "x"}, tools.ToolContext{})
	if err == nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled ctx error = %v, want context.Canceled", err)
	}
}

func TestPluginToolNameCollisions(t *testing.T) {
	used := map[string]bool{}
	a := pluginToolName("p", "a", used)
	b := pluginToolName("p", "a", used)
	c := pluginToolName("p", "a", used)
	if a != "plugin_p_a" {
		t.Errorf("first name = %q, want plugin_p_a", a)
	}
	if b == a || c == a || b == c {
		t.Errorf("collision names not unique: %q %q %q", a, b, c)
	}
	re := regexp.MustCompile(`^plugin_p_a_[0-9a-f]{6}(_\d+)?$`)
	for _, n := range []string{b, c} {
		if !re.MatchString(n) || len(n) > 64 {
			t.Errorf("collision name = %q", n)
		}
	}
}
