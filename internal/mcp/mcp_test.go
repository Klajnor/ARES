package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"ares/internal/security"
	"ares/internal/tools"
)

const (
	helperGateEnv  = "GO_WANT_MCP_HELPER"
	helperWeirdTop = "weird.tool name"
	helperColDot   = "col.a"
	helperColSpace = "col a"
)

var helperLongTool = strings.Repeat("x", 70)

func helperConfig(t *testing.T, mode string, timeout int) ServerConfig {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	return ServerConfig{
		Command: exe,
		Args:    []string{"-test.run=^TestMCPHelperProcess$", mode},
		Env:     map[string]string{helperGateEnv: "1"},
		Timeout: timeout,
	}
}

func helperOptions(t *testing.T, name, mode string, timeout int) Options {
	t.Helper()
	return Options{Name: name, Config: helperConfig(t, mode, timeout), SettingsDir: t.TempDir(), Version: "9.9.9"}
}

func writeConfigFile(t *testing.T, dir string, cfg Config) {
	t.Helper()
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mcp.json"), data, 0600); err != nil {
		t.Fatalf("write mcp.json: %v", err)
	}
}

// TestMCPHelperProcess — вспомогательный MCP-сервер поверх stdio.
// Запускается тестами как: <test-exe> -test.run=^TestMCPHelperProcess$ normal
func TestMCPHelperProcess(t *testing.T) {
	if os.Getenv(helperGateEnv) != "1" {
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
	case "stderr-exit":
		// Дожидаемся initialize, пишем в stderr и падаем без ответа.
		in := bufio.NewScanner(os.Stdin)
		in.Scan()
		if secret := os.Getenv("ARES_TEST_API_KEY"); secret != "" {
			fmt.Fprintln(os.Stderr, strings.Repeat("a", 480)+secret+strings.Repeat("b", 100))
		} else {
			fmt.Fprintln(os.Stderr, "helper stderr marker")
		}
		os.Exit(1)
	case "normal":
		runHelperServer()
		os.Exit(0)
	default:
		os.Exit(2)
	}
}

func runHelperServer() {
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
	textContent := func(text string) map[string]any {
		return map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}}
	}
	initialized := false
	ready := false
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
			write(map[string]any{"jsonrpc": "2.0", "id": nil, "error": map[string]any{"code": -32700, "message": "parse error"}})
			continue
		}
		id := bytes.TrimSpace(msg.ID)
		hasID := len(id) > 0 && string(id) != "null"
		switch msg.Method {
		case "":
			// ответ на запрос сервера — игнорируем
		case "initialize":
			initialized = true
			reply(msg.ID, map[string]any{
				"protocolVersion": "2025-03-26",
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "mcp-helper", "version": "1.0"},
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
			var p struct {
				Cursor string `json:"cursor"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			switch p.Cursor {
			case "":
				reply(msg.ID, map[string]any{"tools": page1Tools(), "nextCursor": "page2"})
			case "page2":
				reply(msg.ID, map[string]any{"tools": page2Tools()})
			default:
				reply(msg.ID, map[string]any{"tools": []any{}})
			}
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
			switch p.Name {
			case "echo":
				text, _ := p.Arguments["text"].(string)
				reply(msg.ID, textContent(text))
			case "fail":
				reply(msg.ID, map[string]any{
					"content": []any{map[string]any{"type": "text", "text": "boom"}},
					"isError": true,
				})
			case "blob":
				reply(msg.ID, map[string]any{"content": []any{
					map[string]any{"type": "image", "mimeType": "image/png", "data": "iVBORw0KGgo="},
					map[string]any{"type": "resource", "resource": map[string]any{"uri": "file:///tmp/a.txt", "mimeType": "text/plain", "text": "hi"}},
					map[string]any{"type": "audio"},
					map[string]any{"type": "text", "text": "tail"},
				}})
			case "slow":
				time.Sleep(2 * time.Second)
				reply(msg.ID, textContent("late"))
			case "notify":
				write(map[string]any{"jsonrpc": "2.0", "method": "notifications/message", "params": map[string]any{"level": "info", "data": "hi"}})
				reply(msg.ID, textContent("notified"))
			case "ask":
				// Запрос сервер→клиент: клиент должен ответить JSON-RPC error -32601.
				write(map[string]any{"jsonrpc": "2.0", "id": 4242, "method": "roots/list"})
				askCode := -1
				for in.Scan() {
					line := bytes.TrimSpace(in.Bytes())
					if len(line) == 0 {
						continue
					}
					var resp struct {
						ID    json.RawMessage `json:"id"`
						Error *struct {
							Code int `json:"code"`
						} `json:"error"`
					}
					if json.Unmarshal(line, &resp) != nil {
						continue
					}
					if string(bytes.TrimSpace(resp.ID)) == "4242" {
						if resp.Error != nil {
							askCode = resp.Error.Code
						}
						break
					}
				}
				reply(msg.ID, textContent(fmt.Sprintf("client code: %d", askCode)))
			case helperWeirdTop:
				reply(msg.ID, textContent("weird"))
			case helperColDot:
				reply(msg.ID, textContent("dot"))
			case helperColSpace:
				reply(msg.ID, textContent("space"))
			case helperLongTool:
				reply(msg.ID, textContent("long"))
			default:
				replyErr(msg.ID, -32602, "unknown tool: "+p.Name)
			}
		default:
			if hasID {
				replyErr(msg.ID, -32601, "method not found: "+msg.Method)
			}
		}
	}
}

func page1Tools() []any {
	return []any{
		map[string]any{
			"name":        "echo",
			"description": "Echo text",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}},
		},
		map[string]any{"name": "fail", "description": "Always fails"},
		map[string]any{"name": "blob"},
		map[string]any{"name": "slow", "description": "Sleeps", "inputSchema": map[string]any{"type": "object"}},
	}
}

func page2Tools() []any {
	return []any{
		map[string]any{"name": "notify", "description": "Notify first"},
		map[string]any{"name": helperWeirdTop, "description": "Weird"},
		map[string]any{"name": helperColDot, "description": "Colon"},
		map[string]any{"name": helperColSpace, "description": "Space"},
		map[string]any{"name": helperLongTool, "description": "Long"},
	}
}

func TestLoadConfig(t *testing.T) {
	cfg, err := LoadConfig("")
	if err != nil || cfg == nil || len(cfg.Servers) != 0 {
		t.Fatalf("empty settingsDir: cfg=%+v err=%v", cfg, err)
	}
	cfg, err = LoadConfig(t.TempDir())
	if err != nil || cfg == nil || len(cfg.Servers) != 0 {
		t.Fatalf("missing file: cfg=%+v err=%v", cfg, err)
	}

	cases := []struct {
		name    string
		content string
		wantErr bool
	}{
		{"empty object", `{}`, false},
		{"empty servers", `{"servers":{}}`, false},
		{"invalid json", `{"servers":{`, true},
		{"bad name space", `{"servers":{"bad name":{"command":"x"}}}`, true},
		{"bad name dot", `{"servers":{"bad.name":{"command":"x"}}}`, true},
		{"name too long", `{"servers":{"` + strings.Repeat("a", 33) + `":{"command":"x"}}}`, true},
		{"empty name", `{"servers":{"":{"command":"x"}}}`, true},
		{"empty command", `{"servers":{"ok":{"command":"   "}}}`, true},
		{"unknown fields ignored", `{"servers":{"ok":{"command":"x","extra":1,"timeout":5}},"top":true}`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "mcp.json"), []byte(tc.content), 0600); err != nil {
				t.Fatal(err)
			}
			cfg, err := LoadConfig(dir)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got cfg=%+v", cfg)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if cfg == nil {
				t.Fatal("nil config")
			}
		})
	}

	dir := t.TempDir()
	content := `{"servers":{
		"srv-1":{"command":"prog","args":["a","b"],"env":{"K":"V"},"cwd":"sub","timeout":0},
		"srv2":{"command":"p","timeout":9999},
		"srv3":{"command":"p","timeout":-3}
	}}`
	if err := os.WriteFile(filepath.Join(dir, "mcp.json"), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err = LoadConfig(dir)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if len(cfg.Servers) != 3 {
		t.Fatalf("servers = %d, want 3", len(cfg.Servers))
	}
	s1 := cfg.Servers["srv-1"]
	if s1.Timeout != 60 {
		t.Errorf("srv-1 timeout = %d, want 60", s1.Timeout)
	}
	if len(s1.Args) != 2 || s1.Args[0] != "a" || s1.Env["K"] != "V" || s1.Cwd != "sub" {
		t.Errorf("srv-1 = %+v", s1)
	}
	if cfg.Servers["srv2"].Timeout != 600 {
		t.Errorf("srv2 timeout = %d, want 600", cfg.Servers["srv2"].Timeout)
	}
	if cfg.Servers["srv3"].Timeout != 1 {
		t.Errorf("srv3 timeout = %d, want 1", cfg.Servers["srv3"].Timeout)
	}
}

func TestLoadConfigErrorRedactsSecret(t *testing.T) {
	const secret = "supersecretvalue123"
	t.Setenv("ARES_TEST_API_KEY", secret)
	dir := t.TempDir()
	content := `{"servers":{"bad.` + secret + `":{"command":"x"}}}`
	if err := os.WriteFile(filepath.Join(dir, "mcp.json"), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := LoadConfig(dir)
	if err == nil {
		t.Fatal("expected error for invalid server name")
	}
	if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), secret[:10]) {
		t.Fatalf("error leaks secret: %v", err)
	}
}

func TestConnectAndToolList(t *testing.T) {
	ctx := context.Background()
	c, infos, err := Connect(ctx, helperOptions(t, "test", "normal", 0))
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	if len(infos) != 9 {
		t.Fatalf("infos = %d, want 9 (two pages)", len(infos))
	}
	if infos[0].Name != "echo" || infos[0].Description != "Echo text" {
		t.Errorf("infos[0] = %+v", infos[0])
	}
	if infos[3].Name != "slow" || infos[4].Name != "notify" {
		t.Errorf("pagination order: infos[3]=%q infos[4]=%q", infos[3].Name, infos[4].Name)
	}
	if infos[len(infos)-1].Name != helperLongTool {
		t.Errorf("last tool = %q", infos[len(infos)-1].Name)
	}
	var schema struct {
		Type       string         `json:"type"`
		Properties map[string]any `json:"properties"`
	}
	if err := json.Unmarshal(infos[0].InputSchema, &schema); err != nil {
		t.Fatalf("echo schema: %v", err)
	}
	if schema.Type != "object" || schema.Properties["text"] == nil {
		t.Errorf("echo schema = %+v", schema)
	}
}

func TestConnectRegistersSecretEnvForRedaction(t *testing.T) {
	const secret = "mcp-reg-secret-7f3a9c2e"
	opts := helperOptions(t, "test", "normal", 0)
	opts.Config.Env["MY_API_KEY"] = secret
	opts.Config.Env["SHORT_SECRET"] = "abc" // короче 4 — не регистрируется
	c, _, err := Connect(context.Background(), opts)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	if got := security.Redact("key=" + secret); got != "key=***" {
		t.Errorf("секрет из mcp env не замаскирован: %q", got)
	}
	if got := security.Redact("short=abc"); got != "short=abc" {
		t.Errorf("короткое значение из mcp env не должно маскироваться: %q", got)
	}
}

func TestConnectErrors(t *testing.T) {
	ctx := context.Background()
	opts := helperOptions(t, "test", "normal", 0)
	opts.Config.Command = filepath.Join(t.TempDir(), "missing-mcp-server.exe")
	if _, _, err := Connect(ctx, opts); err == nil || !strings.Contains(err.Error(), "mcp test:") {
		t.Fatalf("missing command: err = %v", err)
	}
	if _, _, err := Connect(ctx, helperOptions(t, "test", "exit", 0)); err == nil || !strings.Contains(err.Error(), "mcp test:") {
		t.Fatalf("exiting server: err = %v", err)
	}
	opts = helperOptions(t, "test", "normal", 0)
	opts.Config.Command = ""
	if _, _, err := Connect(ctx, opts); err == nil {
		t.Fatal("empty command: expected error")
	}
}

func TestCallTool(t *testing.T) {
	ctx := context.Background()
	c, _, err := Connect(ctx, helperOptions(t, "test", "normal", 0))
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })

	text, isErr, err := c.CallTool(ctx, "echo", map[string]any{"text": "hello"})
	if err != nil || isErr || text != "hello" {
		t.Fatalf("echo = %q, %v, %v", text, isErr, err)
	}
	text, isErr, err = c.CallTool(ctx, "fail", nil)
	if err != nil || !isErr || text != "boom" {
		t.Fatalf("fail = %q, %v, %v", text, isErr, err)
	}
	text, isErr, err = c.CallTool(ctx, "blob", nil)
	if err != nil || isErr {
		t.Fatalf("blob err = %v, isErr=%v", err, isErr)
	}
	wantBlob := "[image image/png]\n[resource file:///tmp/a.txt text/plain]\n[audio]\ntail"
	if text != wantBlob {
		t.Errorf("blob = %q, want %q", text, wantBlob)
	}
	text, isErr, err = c.CallTool(ctx, "notify", nil)
	if err != nil || isErr || text != "notified" {
		t.Fatalf("notify = %q, %v, %v", text, isErr, err)
	}
	text, isErr, err = c.CallTool(ctx, "echo", map[string]any{"text": "after-notify"})
	if err != nil || isErr || text != "after-notify" {
		t.Fatalf("echo after notification = %q, %v, %v", text, isErr, err)
	}
	_, _, err = c.CallTool(ctx, "nope", nil)
	if err == nil || !strings.Contains(err.Error(), "mcp test:") || !strings.Contains(err.Error(), "unknown tool") {
		t.Fatalf("unknown tool err = %v", err)
	}
}

func TestCallToolServerRequest(t *testing.T) {
	ctx := context.Background()
	c, _, err := Connect(ctx, helperOptions(t, "test", "normal", 5))
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })

	text, isErr, err := c.CallTool(ctx, "ask", nil)
	if err != nil || isErr {
		t.Fatalf("ask = %q, %v, %v", text, isErr, err)
	}
	if text != "client code: -32601" {
		t.Fatalf("ask = %q, want client code: -32601", text)
	}
	text, isErr, err = c.CallTool(ctx, "echo", map[string]any{"text": "still-alive"})
	if err != nil || isErr || text != "still-alive" {
		t.Fatalf("echo after ask = %q, %v, %v", text, isErr, err)
	}
}

func TestCallToolConcurrent(t *testing.T) {
	ctx := context.Background()
	c, _, err := Connect(ctx, helperOptions(t, "test", "normal", 5))
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })

	type result struct {
		text  string
		isErr bool
		err   error
	}
	ch := make(chan result, 2)
	go func() {
		text, isErr, err := c.CallTool(ctx, "slow", nil)
		ch <- result{text: text, isErr: isErr, err: err}
	}()
	go func() {
		text, isErr, err := c.CallTool(ctx, "echo", map[string]any{"text": "parallel"})
		ch <- result{text: text, isErr: isErr, err: err}
	}()
	got := map[string]int{}
	deadline := time.After(10 * time.Second)
	for i := 0; i < 2; i++ {
		select {
		case r := <-ch:
			if r.err != nil || r.isErr {
				t.Fatalf("concurrent call %q, isErr=%v, err=%v", r.text, r.isErr, r.err)
			}
			got[r.text]++
		case <-deadline:
			t.Fatal("concurrent CallTool timed out")
		}
	}
	if got["late"] != 1 || got["parallel"] != 1 {
		t.Fatalf("results = %v, want one late and one parallel", got)
	}
}

func TestConnectStderrError(t *testing.T) {
	ctx := context.Background()
	_, _, err := Connect(ctx, helperOptions(t, "test", "stderr-exit", 0))
	if err == nil || !strings.Contains(err.Error(), "helper stderr marker") {
		t.Fatalf("stderr marker: err = %v", err)
	}

	const secret = "stderrsecretvalue1234567890"
	t.Setenv("ARES_TEST_API_KEY", secret)
	_, _, err = Connect(ctx, helperOptions(t, "test", "stderr-exit", 0))
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "aaaa") {
		t.Fatalf("stderr excerpt missing: %v", err)
	}
	if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), secret[:10]) {
		t.Fatalf("stderr excerpt leaks secret at 500-cut boundary: %v", err)
	}
}

func TestCallToolTimeoutAndClose(t *testing.T) {
	ctx := context.Background()
	c, _, err := Connect(ctx, helperOptions(t, "test", "normal", 1))
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	start := time.Now()
	text, isErr, err := c.CallTool(ctx, "slow", nil)
	if err == nil || text != "" || isErr {
		t.Fatalf("slow = %q, %v, %v", text, isErr, err)
	}
	if !strings.Contains(strings.ToLower(err.Error()), "timeout") {
		t.Fatalf("slow err = %v, want timeout", err)
	}
	if d := time.Since(start); d < 500*time.Millisecond || d > 3*time.Second {
		t.Errorf("slow elapsed = %v, want ~1s", d)
	}

	if err := c.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := c.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if c.cmd.ProcessState == nil {
		t.Fatal("process was not waited after Close")
	}
	if _, _, err := c.CallTool(ctx, "echo", map[string]any{"text": "x"}); err == nil {
		t.Fatal("CallTool after Close: expected error")
	}
}

func openManager(t *testing.T, servers map[string]ServerConfig) *Manager {
	t.Helper()
	dir := t.TempDir()
	writeConfigFile(t, dir, Config{Servers: servers})
	m, warnings, err := ConnectAll(context.Background(), dir, "1.0")
	if err != nil {
		t.Fatalf("ConnectAll: %v", err)
	}
	if len(warnings) != 0 {
		t.Fatalf("warnings = %v", warnings)
	}
	t.Cleanup(func() { _ = m.Close() })
	return m
}

func toolsByName(list []tools.Tool) map[string]tools.Tool {
	out := make(map[string]tools.Tool, len(list))
	for _, tl := range list {
		out[tl.Name] = tl
	}
	return out
}

func TestManagerConnectAll(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	cfg := Config{Servers: map[string]ServerConfig{
		"good": helperConfig(t, "normal", 0),
		"bad":  {Command: filepath.Join(dir, "missing-mcp-server.exe")},
	}}
	writeConfigFile(t, dir, cfg)
	m, warnings, err := ConnectAll(ctx, dir, "1.0")
	if err != nil {
		t.Fatalf("ConnectAll: %v", err)
	}
	t.Cleanup(func() { _ = m.Close() })
	if len(warnings) != 1 || !strings.Contains(warnings[0], "bad") {
		t.Fatalf("warnings = %v, want one for bad server", warnings)
	}

	list := m.Tools()
	if len(list) != 9 {
		t.Fatalf("tools = %d, want 9", len(list))
	}
	byName := toolsByName(list)
	validName := regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	seen := map[string]bool{}
	for _, tl := range list {
		if !validName.MatchString(tl.Name) {
			t.Errorf("invalid tool name %q", tl.Name)
		}
		if seen[tl.Name] {
			t.Errorf("duplicate tool name %q", tl.Name)
		}
		seen[tl.Name] = true
	}
	for _, name := range []string{
		"mcp_good_echo", "mcp_good_fail", "mcp_good_blob", "mcp_good_slow",
		"mcp_good_notify", "mcp_good_weird_tool_name", "mcp_good_col_a",
	} {
		if _, ok := byName[name]; !ok {
			t.Errorf("missing tool %q", name)
		}
	}
	colCount := 0
	for _, tl := range list {
		if strings.HasPrefix(tl.Name, "mcp_good_col_a") {
			colCount++
		}
	}
	if colCount != 2 {
		t.Errorf("col_a collision tools = %d, want 2", colCount)
	}
	longRe := regexp.MustCompile(`^mcp_good_x{48}_[0-9a-f]{6}$`)
	longFound := false
	for _, tl := range list {
		if strings.HasPrefix(tl.Name, "mcp_good_xxx") {
			longFound = true
			if len(tl.Name) != 64 || !longRe.MatchString(tl.Name) {
				t.Errorf("long tool name = %q (len %d)", tl.Name, len(tl.Name))
			}
		}
	}
	if !longFound {
		t.Error("long tool not found")
	}

	if desc := byName["mcp_good_blob"].Description; desc != "MCP tool good/blob" {
		t.Errorf("blob description = %q", desc)
	}
	if desc := byName["mcp_good_echo"].Description; desc != "Echo text" {
		t.Errorf("echo description = %q", desc)
	}
	if got := string(byName["mcp_good_fail"].Parameters); got != defaultInputSchema {
		t.Errorf("fail parameters = %s, want %s", got, defaultInputSchema)
	}
	if !json.Valid(byName["mcp_good_echo"].Parameters) || !strings.Contains(string(byName["mcp_good_echo"].Parameters), `"text"`) {
		t.Errorf("echo parameters = %s", byName["mcp_good_echo"].Parameters)
	}

	out, err := byName["mcp_good_echo"].Execute(ctx, map[string]any{"text": "hi"}, tools.ToolContext{})
	if err != nil || out != "hi" {
		t.Fatalf("echo Execute = %q, %v", out, err)
	}
	out, err = byName["mcp_good_echo"].Execute(ctx, map[string]any{}, tools.ToolContext{})
	if err != nil || out != "(no output)" {
		t.Fatalf("empty echo Execute = %q, %v", out, err)
	}
	out, err = byName["mcp_good_fail"].Execute(ctx, nil, tools.ToolContext{})
	if err == nil || out != "" || err.Error() != "boom" {
		t.Fatalf("fail Execute = %q, %v", out, err)
	}
	out, err = byName["mcp_good_blob"].Execute(ctx, nil, tools.ToolContext{})
	if err != nil || out != "[image image/png]\n[resource file:///tmp/a.txt text/plain]\n[audio]\ntail" {
		t.Fatalf("blob Execute = %q, %v", out, err)
	}
	out, err = byName["mcp_good_notify"].Execute(ctx, nil, tools.ToolContext{})
	if err != nil || out != "notified" {
		t.Fatalf("notify Execute = %q, %v", out, err)
	}

	reg := tools.NewRegistry()
	for _, tl := range list {
		if err := reg.Register(tl); err != nil {
			t.Fatalf("Register(%q): %v", tl.Name, err)
		}
	}
	if got := reg.Execute(ctx, "mcp_good_fail", nil, tools.ToolContext{}); got != "Error: boom" {
		t.Errorf("registry fail = %q", got)
	}

	if err := m.Close(); err != nil {
		t.Fatalf("Manager.Close: %v", err)
	}
	if err := m.Close(); err != nil {
		t.Fatalf("second Manager.Close: %v", err)
	}
}

func TestManagerExecuteRedactAndTruncate(t *testing.T) {
	t.Setenv("AI_API_KEY", "secret12345")
	ctx := context.Background()
	m := openManager(t, map[string]ServerConfig{"good": helperConfig(t, "normal", 0)})
	echo, ok := toolsByName(m.Tools())["mcp_good_echo"]
	if !ok {
		t.Fatal("mcp_good_echo not found")
	}

	out, err := echo.Execute(ctx, map[string]any{"text": "key=secret12345 end"}, tools.ToolContext{})
	if err != nil || out != "key=*** end" {
		t.Fatalf("redact Execute = %q, %v", out, err)
	}

	long := strings.Repeat("a", 20000) + "TAIL"
	out, err = echo.Execute(ctx, map[string]any{"text": long}, tools.ToolContext{})
	if err != nil {
		t.Fatalf("long Execute: %v", err)
	}
	if out == long || len(out) >= 17000 || !strings.HasPrefix(out, "aaaa") || !strings.Contains(out, "TAIL") {
		t.Fatalf("truncation failed: len(out)=%d prefix=%q tail=%q", len(out), out[:min(20, len(out))], out[max(0, len(out)-20):])
	}
}
