package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"ares/internal/tools"
)

func TestRuntimeMCPHTTPWiringAndClose(t *testing.T) {
	for _, tc := range []struct {
		name     string
		typField string
	}{
		{"explicit_type", `"type":"http",`},
		{"auto_type", ``},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const sid = "app-ses-1"
			var mu sync.Mutex
			var srvErrs []string
			fail := func(format string, args ...any) {
				mu.Lock()
				srvErrs = append(srvErrs, fmt.Sprintf(format, args...))
				mu.Unlock()
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost {
					fail("method %s, want POST", r.Method)
					http.Error(w, "bad method", http.StatusBadRequest)
					return
				}
				if !strings.Contains(r.Header.Get("Content-Type"), "application/json") {
					fail("content-type %q", r.Header.Get("Content-Type"))
					http.Error(w, "bad content-type", http.StatusBadRequest)
					return
				}
				accept := r.Header.Get("Accept")
				if !strings.Contains(accept, "application/json") || !strings.Contains(accept, "text/event-stream") {
					fail("accept %q", accept)
					http.Error(w, "bad accept", http.StatusBadRequest)
					return
				}
				var req struct {
					ID     json.RawMessage `json:"id"`
					Method string          `json:"method"`
					Params json.RawMessage `json:"params"`
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					fail("decode: %v", err)
					http.Error(w, "bad json", http.StatusBadRequest)
					return
				}
				reply := func(result any) {
					data, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
					if err != nil {
						fail("marshal: %v", err)
						http.Error(w, "marshal", http.StatusInternalServerError)
						return
					}
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write(data)
				}
				if req.Method != "initialize" {
					if got := r.Header.Get("Mcp-Session-Id"); got != sid {
						fail("session header on %s = %q, want %q", req.Method, got, sid)
						http.Error(w, "bad session", http.StatusBadRequest)
						return
					}
				}
				switch req.Method {
				case "initialize":
					w.Header().Set("Mcp-Session-Id", sid)
					reply(map[string]any{
						"protocolVersion": "2025-03-26",
						"capabilities":    map[string]any{"tools": map[string]any{}},
						"serverInfo":      map[string]any{"name": "app-http", "version": "1"},
					})
				case "notifications/initialized":
					w.WriteHeader(http.StatusAccepted)
				case "tools/list":
					reply(map[string]any{"tools": []any{map[string]any{
						"name":        "echo_text",
						"description": "Echo text",
						"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}},
					}}})
				case "tools/call":
					var p struct {
						Name      string         `json:"name"`
						Arguments map[string]any `json:"arguments"`
					}
					if err := json.Unmarshal(req.Params, &p); err != nil || p.Name != "echo_text" {
						fail("bad tools/call: name=%q err=%v", p.Name, err)
						http.Error(w, "bad call", http.StatusBadRequest)
						return
					}
					text, _ := p.Arguments["text"].(string)
					reply(map[string]any{
						"content": []any{map[string]any{"type": "text", "text": "http:" + text}},
						"isError": false,
					})
				default:
					fail("unexpected method %q", req.Method)
					http.Error(w, "bad method", http.StatusBadRequest)
				}
			}))
			t.Cleanup(func() {
				srv.Close()
				mu.Lock()
				defer mu.Unlock()
				if len(srvErrs) > 0 {
					t.Errorf("server-side protocol failures: %v", srvErrs)
				}
			})

			root := t.TempDir()
			settingsDir := t.TempDir()
			content := fmt.Sprintf(`{"servers":{"rem":{%s"url":%q,"timeout":10}}}`, tc.typField, srv.URL+"/mcp")
			writeAppMCPConfig(t, settingsDir, content)
			rt, err := New(Options{RootDir: root, Workspace: root, SettingsDir: settingsDir, Env: appMCPEnv(t, "en")})
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			t.Cleanup(func() { rt.Close() })
			if rt.MCP == nil {
				t.Fatal("rt.MCP is nil")
			}
			if len(rt.Warnings) != 0 {
				t.Fatalf("warnings = %v, want empty", rt.Warnings)
			}
			const echoName = "mcp_rem_echo_text"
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
			out, err := echoTool.Execute(context.Background(), map[string]any{"text": "hi-http"}, rt.Tctx)
			if err != nil || out != "http:hi-http" {
				t.Fatalf("Execute = %q, %v; want http:hi-http", out, err)
			}
			rt.Close()
			rt.Close()
			if _, err := echoTool.Execute(context.Background(), map[string]any{"text": "bye"}, rt.Tctx); err == nil {
				t.Fatal("Execute after Close: expected error")
			}
			// После rt.Close HTTP-клиенты закрыты: сервер должен закрыться быстро (без висящих keep-alive).
			closed := make(chan struct{})
			start := time.Now()
			go func() {
				srv.Close()
				close(closed)
			}()
			select {
			case <-closed:
				if d := time.Since(start); d > 3*time.Second {
					t.Fatalf("srv.Close after rt.Close took %v", d)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("srv.Close hung after rt.Close (HTTP clients not closed?)")
			}
		})
	}
}

func TestRuntimeMCPHTTPErrorsAndWarnings(t *testing.T) {
	t.Run("config_error_en_ru", func(t *testing.T) {
		const cfgSecret = "cfg-url-secret-1234"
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
				writeAppMCPConfig(t, settingsDir, `{"servers":{"bad":{"type":"http","url":"ftp://user:`+cfgSecret+`@127.0.0.1:1/x?api_key=`+cfgSecret+`"}}}`)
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
				if strings.Contains(strings.Join(rt.Warnings, "\n"), cfgSecret) {
					t.Fatalf("config warning leaks url secret: %v", rt.Warnings)
				}
				if hasMCPTool(rt) {
					t.Error("unexpected mcp_ tool on config error")
				}
				if !hasToolNamed(rt, "skill_read") {
					t.Error("normal tools missing")
				}
			})
		}
	})

	t.Run("partial_failure_http", func(t *testing.T) {
		const brokenSecret = "http401-app-secret-xyz-789012"
		t.Setenv("MCP_HTTP_BEARER2", brokenSecret)
		var mu sync.Mutex
		var brokenErrs []string
		goodSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
				Params json.RawMessage `json:"params"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			reply := func(result any) {
				data, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
				if err != nil {
					http.Error(w, "marshal", http.StatusInternalServerError)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write(data)
			}
			switch req.Method {
			case "initialize":
				reply(map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": "good", "version": "1"}})
			case "notifications/initialized":
				w.WriteHeader(http.StatusAccepted)
			case "tools/list":
				reply(map[string]any{"tools": []any{map[string]any{"name": "echo_text"}}})
			case "tools/call":
				var p struct {
					Arguments map[string]any `json:"arguments"`
				}
				_ = json.Unmarshal(req.Params, &p)
				text, _ := p.Arguments["text"].(string)
				reply(map[string]any{"content": []any{map[string]any{"type": "text", "text": "good:" + text}}, "isError": false})
			default:
				http.Error(w, "bad method", http.StatusBadRequest)
			}
		}))
		t.Cleanup(goodSrv.Close)
		brokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				Method string `json:"method"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if got := r.Header.Get("X-Custom-Auth"); got != "Bearer "+brokenSecret {
				mu.Lock()
				brokenErrs = append(brokenErrs, fmt.Sprintf("X-Custom-Auth on %s = %q", req.Method, got))
				mu.Unlock()
			}
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, "denied token="+brokenSecret+strings.Repeat("w", 700))
		}))
		t.Cleanup(func() {
			brokenSrv.Close()
			mu.Lock()
			defer mu.Unlock()
			if len(brokenErrs) > 0 {
				t.Errorf("broken server protocol failures: %v", brokenErrs)
			}
		})

		root := t.TempDir()
		settingsDir := t.TempDir()
		cfg, err := json.Marshal(map[string]any{"servers": map[string]any{
			"good": map[string]any{"type": "http", "url": goodSrv.URL + "/mcp", "timeout": 10},
			"broken": map[string]any{
				"type":    "http",
				"url":     brokenSrv.URL + "/mcp",
				"headers": map[string]string{"X-Custom-Auth": "Bearer ${MCP_HTTP_BEARER2}"},
				"timeout": 10,
			},
		}})
		if err != nil {
			t.Fatal(err)
		}
		writeAppMCPConfig(t, settingsDir, string(cfg))
		rt, err := New(Options{RootDir: root, Workspace: root, SettingsDir: settingsDir, Env: appMCPEnv(t, "en")})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		t.Cleanup(func() { rt.Close() })
		if rt.MCP == nil {
			t.Fatal("rt.MCP is nil, want runtime with working good server")
		}
		if !hasToolNamed(rt, "mcp_good_echo_text") {
			t.Fatalf("mcp_good_echo_text missing in %v", rt.Tools)
		}
		for _, tl := range rt.Tools {
			if strings.HasPrefix(tl.Name, "mcp_broken_") {
				t.Fatalf("tool from failed server present: %q", tl.Name)
			}
		}
		joined := strings.Join(rt.Warnings, "\n")
		if !strings.Contains(joined, "MCP:") || !strings.Contains(joined, "broken") {
			t.Fatalf("warnings = %v, want MCP warning for broken server", rt.Warnings)
		}
		if strings.Contains(joined, brokenSecret) || strings.Contains(joined, brokenSecret[:14]) {
			t.Fatalf("warnings leak header secret: %v", rt.Warnings)
		}
		if !hasToolNamed(rt, "skill_read") {
			t.Error("normal tools missing")
		}
		var goodTool tools.Tool
		for _, tl := range rt.Tools {
			if tl.Name == "mcp_good_echo_text" {
				goodTool = tl
				break
			}
		}
		out, err := goodTool.Execute(context.Background(), map[string]any{"text": "ok"}, rt.Tctx)
		if err != nil || out != "good:ok" {
			t.Fatalf("good Execute = %q, %v; want good:ok", out, err)
		}
	})
}
