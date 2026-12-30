package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ares/internal/security"
	"ares/internal/tools"
)

// httpTestState — общее состояние фейкового streamable HTTP MCP-сервера для проверок протокола.
type httpTestState struct {
	mu      sync.Mutex
	methods []string
	srvErrs []string
}

func (s *httpTestState) fail(format string, args ...any) {
	s.mu.Lock()
	s.srvErrs = append(s.srvErrs, fmt.Sprintf(format, args...))
	s.mu.Unlock()
}

func (s *httpTestState) check(t *testing.T) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.srvErrs) > 0 {
		t.Errorf("server-side protocol check failures: %v", s.srvErrs)
	}
}

func (s *httpTestState) getMethods() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.methods...)
}

// httpTestServe поднимает httptest-сервер; srvDone закрывается в cleanup ДО srv.Close(),
// чтобы зависшие SSE-хендлеры гарантированно выходили и Close не блокировался.
func httpTestServe(t *testing.T, st *httpTestState, makeHandler func(srvDone <-chan struct{}) http.HandlerFunc) *httptest.Server {
	t.Helper()
	srvDone := make(chan struct{})
	srv := httptest.NewServer(makeHandler(srvDone))
	t.Cleanup(func() {
		close(srvDone)
		srv.Close()
	})
	if st != nil {
		t.Cleanup(func() { st.check(t) })
	}
	return srv
}

type httpTestRPCReq struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

// httpTestParseRequest проверяет базовые требования streamable HTTP к POST и разбирает сообщение.
func httpTestParseRequest(w http.ResponseWriter, r *http.Request, st *httpTestState) (httpTestRPCReq, bool) {
	if r.Method != http.MethodPost {
		st.fail("method %s, want POST", r.Method)
		http.Error(w, "bad method", http.StatusBadRequest)
		return httpTestRPCReq{}, false
	}
	if !strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		st.fail("content-type %q", r.Header.Get("Content-Type"))
		http.Error(w, "bad content-type", http.StatusBadRequest)
		return httpTestRPCReq{}, false
	}
	accept := r.Header.Get("Accept")
	if !strings.Contains(accept, "application/json") || !strings.Contains(accept, "text/event-stream") {
		st.fail("accept %q", accept)
		http.Error(w, "bad accept", http.StatusBadRequest)
		return httpTestRPCReq{}, false
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		st.fail("read body: %v", err)
		http.Error(w, "read body", http.StatusBadRequest)
		return httpTestRPCReq{}, false
	}
	if bytes.HasPrefix(bytes.TrimSpace(body), []byte("[")) {
		st.fail("batch request is not allowed")
		http.Error(w, "batch not allowed", http.StatusBadRequest)
		return httpTestRPCReq{}, false
	}
	var req httpTestRPCReq
	if err := json.Unmarshal(body, &req); err != nil {
		st.fail("invalid json: %v", err)
		http.Error(w, "bad json", http.StatusBadRequest)
		return httpTestRPCReq{}, false
	}
	st.mu.Lock()
	st.methods = append(st.methods, req.Method)
	st.mu.Unlock()
	return req, true
}

func httpTestResult(id json.RawMessage, result any) ([]byte, bool) {
	data, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	if err != nil {
		return nil, false
	}
	return data, true
}

func httpTestWriteJSON(w http.ResponseWriter, id json.RawMessage, result any) {
	data, ok := httpTestResult(id, result)
	if !ok {
		http.Error(w, "marshal result", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(data)
}

func httpTestWriteSSE(w http.ResponseWriter, id json.RawMessage, result any) {
	data, ok := httpTestResult(id, result)
	if !ok {
		http.Error(w, "marshal result", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintf(w, "data: %s\n\n", data)
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
}

// httpTestWriteSSEChatty отвечает на tools/call SSE-потоком с шумом (комментарий, уведомление,
// чужой id, многострочный data:) и НЕ закрывает поток до отмены запроса клиентом.
func httpTestWriteSSEChatty(w http.ResponseWriter, r *http.Request, id json.RawMessage, result any, srvDone <-chan struct{}) {
	data, ok := httpTestResult(id, result)
	if !ok {
		http.Error(w, "marshal result", http.StatusInternalServerError)
		return
	}
	part1, part2 := data, []byte(nil)
	if idx := bytes.Index(data, []byte(`"result":`)); idx >= 0 {
		cut := idx + len(`"result":`)
		part1, part2 = data[:cut], data[cut:]
	}
	flusher, _ := w.(http.Flusher)
	flush := func() {
		if flusher != nil {
			flusher.Flush()
		}
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprint(w, ": ping keepalive\r\n\r\n")
	flush()
	_, _ = fmt.Fprint(w, "data: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\",\"params\":{\"progressToken\":\"t1\",\"progress\":0.5}}\r\n\r\n")
	flush()
	_, _ = fmt.Fprint(w, "event: message\nid: 42\nretry: 1000\n")
	_, _ = fmt.Fprint(w, "data: {\"jsonrpc\":\"2.0\",\"id\":999,\"result\":{\"content\":[{\"type\":\"text\",\"text\":\"WRONG-ID\"}],\"isError\":false}}\r\n\r\n")
	flush()
	_, _ = fmt.Fprintf(w, "data: %s\r\ndata: %s\r\n\r\n", part1, part2)
	flush()
	select {
	case <-r.Context().Done():
	case <-srvDone:
	}
}

func TestLoadConfigHTTPValidation(t *testing.T) {
	writeAndLoad := func(t *testing.T, content string) (*Config, error) {
		t.Helper()
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "mcp.json"), []byte(content), 0600); err != nil {
			t.Fatalf("write mcp.json: %v", err)
		}
		return LoadConfig(dir)
	}

	okCases := []struct {
		name     string
		content  string
		wantHTTP bool
	}{
		{"explicit http", `{"servers":{"h":{"type":"http","url":"https://example.com/mcp"}}}`, true},
		{"streamable-http", `{"servers":{"h":{"type":"streamable-http","url":"https://example.com/mcp"}}}`, true},
		{"auto by url", `{"servers":{"h":{"url":"http://127.0.0.1:8080/mcp"}}}`, true},
		{"stdio implicit", `{"servers":{"h":{"command":"node","args":["a.js"]}}}`, false},
		{"stdio explicit", `{"servers":{"h":{"type":"stdio","command":"node"}}}`, false},
	}
	for _, tc := range okCases {
		t.Run("ok "+tc.name, func(t *testing.T) {
			cfg, err := writeAndLoad(t, tc.content)
			if err != nil {
				t.Fatalf("LoadConfig: %v", err)
			}
			sc, ok := cfg.Servers["h"]
			if !ok {
				t.Fatalf("server h missing: %+v", cfg.Servers)
			}
			if got := isHTTPServerConfig(sc); got != tc.wantHTTP {
				t.Errorf("isHTTPServerConfig = %v, want %v", got, tc.wantHTTP)
			}
			if sc.Timeout != 60 {
				t.Errorf("timeout = %d, want 60", sc.Timeout)
			}
			if tc.name == "stdio implicit" {
				if sc.Type != "" || sc.Command != "node" {
					t.Errorf("stdio implicit: Type=%q Command=%q", sc.Type, sc.Command)
				}
			}
			if tc.name == "stdio explicit" && sc.Type != "stdio" {
				t.Errorf("stdio explicit: Type=%q", sc.Type)
			}
			if tc.wantHTTP && sc.URL == "" {
				t.Errorf("http url lost: %+v", sc)
			}
		})
	}

	errCases := []struct {
		name    string
		content string
	}{
		{"http ftp scheme", `{"servers":{"h":{"type":"http","url":"ftp://example.com/mcp"}}}`},
		{"http no host", `{"servers":{"h":{"type":"http","url":"http://"}}}`},
		{"http no url", `{"servers":{"h":{"type":"http"}}}`},
		{"http invalid url", `{"servers":{"h":{"type":"http","url":"http://[::1"}}}`},
		{"http scheme garbage", `{"servers":{"h":{"type":"http","url":"://bad"}}}`},
		{"unknown type", `{"servers":{"h":{"type":"websocket","url":"https://example.com/mcp"}}}`},
		{"http with command and url", `{"servers":{"h":{"type":"http","command":"node","url":"https://example.com/mcp"}}}`},
		{"auto with command and url", `{"servers":{"h":{"command":"node","url":"https://example.com/mcp"}}}`},
		{"stdio with command and url", `{"servers":{"h":{"type":"stdio","command":"node","url":"https://example.com/mcp"}}}`},
		{"stdio explicit empty command", `{"servers":{"h":{"type":"stdio","command":"   "}}}`},
		{"auto empty command no url", `{"servers":{"h":{"command":"  "}}}`},
	}
	for _, tc := range errCases {
		t.Run("err "+tc.name, func(t *testing.T) {
			cfg, err := writeAndLoad(t, tc.content)
			if err == nil {
				t.Fatalf("expected error, got cfg=%+v", cfg)
			}
			if !strings.Contains(err.Error(), "mcp:") {
				t.Errorf("unexpected error text: %v", err)
			}
		})
	}

	t.Run("err stdio empty command text", func(t *testing.T) {
		_, err := writeAndLoad(t, `{"servers":{"ok":{"command":"   "}}}`)
		if err == nil || !strings.Contains(err.Error(), "empty command") {
			t.Fatalf("err = %v, want 'empty command'", err)
		}
	})
}

func TestLoadConfigHTTPURLErrorDoesNotLeakSecret(t *testing.T) {
	const secret = "urlpass-secret-999"
	cases := []struct {
		name string
		url  string
	}{
		{"wrong scheme with userinfo/query", "ftp://user:" + secret + "@example.com/mcp?api_key=" + secret},
		{"parse error with userinfo/query", "http://user:" + secret + "@bad host/mcp?token=" + secret},
		{"missing host with secret query", "http:///mcp?api_key=" + secret},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			cfg := map[string]any{"servers": map[string]any{"h": map[string]any{"type": "http", "url": tc.url}}}
			data, err := json.Marshal(cfg)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "mcp.json"), data, 0600); err != nil {
				t.Fatal(err)
			}
			_, err = LoadConfig(dir)
			if err == nil {
				t.Fatal("expected error for invalid http url")
			}
			if !strings.Contains(err.Error(), "invalid http url") {
				t.Fatalf("unexpected error: %v", err)
			}
			for _, leak := range []string{secret, "urlpass-secret", "user:"} {
				if strings.Contains(err.Error(), leak) {
					t.Fatalf("error leaks %q: %v", leak, err)
				}
			}
		})
	}
}

func TestStreamableHTTPConnectAndTools(t *testing.T) {
	for _, sse := range []bool{false, true} {
		mode := "json"
		if sse {
			mode = "sse"
		}
		t.Run(mode, func(t *testing.T) {
			const sid = "ses-abc-123"
			st := &httpTestState{}
			srv := httpTestServe(t, st, func(srvDone <-chan struct{}) http.HandlerFunc {
				return func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path != "/mcp" {
						st.fail("unexpected path %q", r.URL.Path)
						http.Error(w, "bad path", http.StatusBadRequest)
						return
					}
					req, ok := httpTestParseRequest(w, r, st)
					if !ok {
						return
					}
					if req.Method != "initialize" {
						if got := r.Header.Get("Mcp-Session-Id"); got != sid {
							st.fail("missing/wrong session header on %s: %q", req.Method, got)
							http.Error(w, "bad session", http.StatusBadRequest)
							return
						}
					} else if got := r.Header.Get("Mcp-Session-Id"); got != "" {
						st.fail("initialize must not carry Mcp-Session-Id, got %q", got)
						http.Error(w, "bad session on initialize", http.StatusBadRequest)
						return
					}
					writeResult := func(result any) {
						if sse {
							httpTestWriteSSE(w, req.ID, result)
						} else {
							httpTestWriteJSON(w, req.ID, result)
						}
					}
					switch req.Method {
					case "initialize":
						w.Header().Set("Mcp-Session-Id", sid)
						writeResult(map[string]any{
							"protocolVersion": "2025-03-26",
							"capabilities":    map[string]any{"tools": map[string]any{}},
							"serverInfo":      map[string]any{"name": "fake-http", "version": "1"},
						})
					case "notifications/initialized":
						if id := bytes.TrimSpace(req.ID); len(id) > 0 && string(id) != "null" {
							st.fail("notification carries id: %s", string(id))
							http.Error(w, "notification with id", http.StatusBadRequest)
							return
						}
						w.WriteHeader(http.StatusAccepted)
					case "tools/list":
						var p struct {
							Cursor string `json:"cursor"`
						}
						_ = json.Unmarshal(req.Params, &p)
						switch p.Cursor {
						case "":
							writeResult(map[string]any{
								"tools": []any{map[string]any{
									"name":        "echo_text",
									"description": "Echo text",
									"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}},
								}},
								"nextCursor": "p2",
							})
						case "p2":
							writeResult(map[string]any{
								"tools": []any{map[string]any{"name": "fail_tool", "description": "Fail"}},
							})
						default:
							st.fail("unexpected cursor %q", p.Cursor)
							http.Error(w, "bad cursor", http.StatusBadRequest)
						}
					case "tools/call":
						var p struct {
							Name      string         `json:"name"`
							Arguments map[string]any `json:"arguments"`
						}
						if err := json.Unmarshal(req.Params, &p); err != nil {
							st.fail("bad tools/call params: %v", err)
							http.Error(w, "bad params", http.StatusBadRequest)
							return
						}
						var result map[string]any
						switch p.Name {
						case "echo_text":
							result = map[string]any{
								"content": []any{map[string]any{"type": "text", "text": "hello mcp"}},
								"isError": false,
							}
						case "fail_tool":
							result = map[string]any{
								"content": []any{map[string]any{"type": "text", "text": "boom-http"}},
								"isError": true,
							}
						default:
							st.fail("unknown tool %q", p.Name)
							http.Error(w, "unknown tool", http.StatusBadRequest)
							return
						}
						if sse {
							httpTestWriteSSEChatty(w, r, req.ID, result, srvDone)
						} else {
							httpTestWriteJSON(w, req.ID, result)
						}
					default:
						st.fail("unexpected method %q", req.Method)
						http.Error(w, "bad method", http.StatusBadRequest)
					}
				}
			})

			dir := t.TempDir()
			writeConfigFile(t, dir, Config{Servers: map[string]ServerConfig{
				"remote": {Type: "http", URL: srv.URL + "/mcp", Timeout: 10},
			}})
			mgr, warnings, err := ConnectAll(context.Background(), dir, "1.2.3")
			if err != nil {
				t.Fatalf("ConnectAll: %v", err)
			}
			if mgr == nil {
				t.Fatal("ConnectAll returned nil manager")
			}
			t.Cleanup(func() { _ = mgr.Close() })
			if len(warnings) != 0 {
				t.Fatalf("warnings = %v, want none", warnings)
			}

			list := mgr.Tools()
			if len(list) != 2 {
				t.Fatalf("tools = %d, want 2: %v", len(list), list)
			}
			byName := toolsByName(list)
			echo, ok := byName["mcp_remote_echo_text"]
			if !ok {
				t.Fatalf("mcp_remote_echo_text missing: %v", byName)
			}
			failTool, ok := byName["mcp_remote_fail_tool"]
			if !ok {
				t.Fatalf("mcp_remote_fail_tool missing: %v", byName)
			}

			methods := st.getMethods()
			wantPrefix := []string{"initialize", "notifications/initialized", "tools/list", "tools/list"}
			if len(methods) < len(wantPrefix) {
				t.Fatalf("methods = %v, want prefix %v", methods, wantPrefix)
			}
			for i, w := range wantPrefix {
				if methods[i] != w {
					t.Fatalf("methods[%d] = %q, want %q (all: %v)", i, methods[i], w, methods)
				}
			}

			ctx := context.Background()
			start := time.Now()
			out, err := echo.Execute(ctx, map[string]any{"text": "x"}, tools.ToolContext{})
			if err != nil || out != "hello mcp" {
				t.Fatalf("echo Execute = %q, %v; want %q", out, err, "hello mcp")
			}
			if sse {
				if d := time.Since(start); d > 2*time.Second {
					t.Fatalf("SSE echo took %v, want immediate return on matching id (server keeps stream open)", d)
				}
				// Второй вызов после закрытия первого SSE-потока тоже должен работать.
				out, err = echo.Execute(ctx, map[string]any{"text": "again"}, tools.ToolContext{})
				if err != nil || out != "hello mcp" {
					t.Fatalf("second echo Execute = %q, %v", out, err)
				}
			}

			_, err = failTool.Execute(ctx, nil, tools.ToolContext{})
			if err == nil || !strings.Contains(err.Error(), "boom-http") {
				t.Fatalf("failTool Execute err = %v, want boom-http", err)
			}

			text, isErr, err := mgr.entries[0].CallTool(ctx, "fail_tool", nil)
			if err != nil || !isErr || text != "boom-http" {
				t.Fatalf("entry CallTool(fail_tool) = %q, %v, %v; want boom-http,true,nil", text, isErr, err)
			}

			if err := mgr.Close(); err != nil {
				t.Fatalf("Manager.Close: %v", err)
			}
			if err := mgr.Close(); err != nil {
				t.Fatalf("second Manager.Close: %v", err)
			}
			if _, err := echo.Execute(ctx, map[string]any{"text": "after"}, tools.ToolContext{}); err == nil {
				t.Fatal("echo Execute after Close: expected error")
			}
		})
	}
}

type httpExpiryState struct {
	mu           sync.Mutex
	validSID     string
	nextSID      int
	initCount    int
	callAttempts int
	callOKCount  int
	always404    bool
}

func (s *httpExpiryState) snapshot() (initCount, callAttempts, callOKCount int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.initCount, s.callAttempts, s.callOKCount
}

func (s *httpExpiryState) invalidate() {
	s.mu.Lock()
	s.validSID = ""
	s.mu.Unlock()
}

func httpTestExpiryServer(t *testing.T, always404 bool) (*httptest.Server, *httpExpiryState) {
	t.Helper()
	st := &httpExpiryState{always404: always404}
	proto := &httpTestState{}
	srv := httpTestServe(t, proto, func(_ <-chan struct{}) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			req, ok := httpTestParseRequest(w, r, proto)
			if !ok {
				return
			}
			switch req.Method {
			case "initialize":
				st.mu.Lock()
				st.initCount++
				st.nextSID++
				st.validSID = fmt.Sprintf("ses-%d", st.nextSID)
				sid := st.validSID
				st.mu.Unlock()
				w.Header().Set("Mcp-Session-Id", sid)
				httpTestWriteJSON(w, req.ID, map[string]any{
					"protocolVersion": "2025-03-26",
					"capabilities":    map[string]any{"tools": map[string]any{}},
					"serverInfo":      map[string]any{"name": "expiry", "version": "1"},
				})
			case "notifications/initialized":
				w.WriteHeader(http.StatusAccepted)
			case "tools/list":
				httpTestWriteJSON(w, req.ID, map[string]any{"tools": []any{map[string]any{"name": "echo_text"}}})
			case "tools/call":
				var p struct {
					Name      string         `json:"name"`
					Arguments map[string]any `json:"arguments"`
				}
				_ = json.Unmarshal(req.Params, &p)
				st.mu.Lock()
				st.callAttempts++
				okCall := !st.always404 && st.validSID != "" && r.Header.Get("Mcp-Session-Id") == st.validSID
				if okCall {
					st.callOKCount++
				}
				st.mu.Unlock()
				if !okCall {
					http.Error(w, "session expired", http.StatusNotFound)
					return
				}
				tag, _ := p.Arguments["tag"].(string)
				httpTestWriteJSON(w, req.ID, map[string]any{
					"content": []any{map[string]any{"type": "text", "text": "echo:" + tag}},
					"isError": false,
				})
			default:
				proto.fail("unexpected method %q", req.Method)
				http.Error(w, "bad method", http.StatusBadRequest)
			}
		}
	})
	return srv, st
}

func httpTestConnectExpiry(t *testing.T, srv *httptest.Server) mcpConn {
	t.Helper()
	c, infos, err := connectHTTP(context.Background(), Options{
		Name:    "exp",
		Config:  ServerConfig{Type: "http", URL: srv.URL + "/mcp", Timeout: 10},
		Version: "1",
	})
	if err != nil {
		t.Fatalf("connectHTTP: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	if len(infos) != 1 || infos[0].Name != "echo_text" {
		t.Fatalf("infos = %+v, want one echo_text", infos)
	}
	return c
}

func TestStreamableHTTPSessionExpiryAndConcurrentReinit(t *testing.T) {
	t.Run("single_404_reinits_once_and_retries_once", func(t *testing.T) {
		srv, st := httpTestExpiryServer(t, false)
		c := httpTestConnectExpiry(t, srv)
		initBefore, callsBefore, okBefore := st.snapshot()
		if initBefore != 1 || callsBefore != 0 || okBefore != 0 {
			t.Fatalf("after connect: init=%d calls=%d ok=%d, want 1/0/0", initBefore, callsBefore, okBefore)
		}
		st.invalidate()
		text, isErr, err := c.CallTool(context.Background(), "echo_text", map[string]any{"tag": "solo"})
		if err != nil || isErr || text != "echo:solo" {
			t.Fatalf("CallTool = %q, %v, %v; want echo:solo", text, isErr, err)
		}
		initAfter, callsAfter, okAfter := st.snapshot()
		if initAfter-initBefore != 1 {
			t.Fatalf("init delta = %d, want 1 (one reinit)", initAfter-initBefore)
		}
		if callsAfter-callsBefore != 2 {
			t.Fatalf("tools/call attempts delta = %d, want 2 (one 404 + one retry)", callsAfter-callsBefore)
		}
		if okAfter-okBefore != 1 {
			t.Fatalf("successful calls delta = %d, want 1", okAfter-okBefore)
		}
		_ = c.Close()
	})

	t.Run("storm_8_concurrent_calls_reinit_once", func(t *testing.T) {
		srv, st := httpTestExpiryServer(t, false)
		c := httpTestConnectExpiry(t, srv)
		initBefore, _, okBefore := st.snapshot()
		st.invalidate()
		const n = 8
		type res struct {
			i     int
			text  string
			isErr bool
			err   error
		}
		start := make(chan struct{})
		ch := make(chan res, n)
		for i := 0; i < n; i++ {
			go func(i int) {
				<-start
				text, isErr, err := c.CallTool(context.Background(), "echo_text", map[string]any{"tag": fmt.Sprintf("g%d", i)})
				ch <- res{i: i, text: text, isErr: isErr, err: err}
			}(i)
		}
		close(start)
		deadline := time.After(20 * time.Second)
		got := map[int]res{}
		for k := 0; k < n; k++ {
			select {
			case r := <-ch:
				got[r.i] = r
			case <-deadline:
				t.Fatalf("storm: timed out after %d/%d results", k, n)
			}
		}
		for i := 0; i < n; i++ {
			r, ok := got[i]
			if !ok {
				t.Fatalf("storm: missing result for goroutine %d", i)
			}
			if r.err != nil || r.isErr || r.text != fmt.Sprintf("echo:g%d", i) {
				t.Fatalf("goroutine %d: text=%q isErr=%v err=%v; want echo:g%d", i, r.text, r.isErr, r.err, i)
			}
		}
		initAfter, callsAfter, okAfter := st.snapshot()
		if initAfter-initBefore != 1 {
			t.Fatalf("init delta under storm = %d, want 1 (no reinit storm)", initAfter-initBefore)
		}
		if okAfter-okBefore != n {
			t.Fatalf("successful calls = %d, want %d", okAfter-okBefore, n)
		}
		if callsAfter-okAfter > n {
			t.Fatalf("excess failed attempts: calls=%d ok=%d", callsAfter, okAfter)
		}
		_ = c.Close()
	})

	t.Run("persistent_404_does_not_loop", func(t *testing.T) {
		srv, st := httpTestExpiryServer(t, true)
		c := httpTestConnectExpiry(t, srv)
		initBefore, callsBefore, _ := st.snapshot()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		start := time.Now()
		text, isErr, err := c.CallTool(ctx, "echo_text", map[string]any{"tag": "x"})
		elapsed := time.Since(start)
		if err == nil || text != "" || isErr {
			t.Fatalf("CallTool = %q, %v, %v; want error", text, isErr, err)
		}
		if !strings.Contains(err.Error(), "404") {
			t.Fatalf("error = %v, want HTTP 404 surfaced", err)
		}
		if elapsed > 10*time.Second {
			t.Fatalf("persistent 404 took %v, want fast failure", elapsed)
		}
		initAfter, callsAfter, _ := st.snapshot()
		if callsAfter-callsBefore != 2 {
			t.Fatalf("tools/call attempts = %d, want exactly 2 (initial + one retry)", callsAfter-callsBefore)
		}
		if initAfter-initBefore != 1 {
			t.Fatalf("reinit count = %d, want 1 (single retry, no loop)", initAfter-initBefore)
		}
		_ = c.Close()
	})
}

func TestStreamableHTTPTimeoutCloseAndActiveAbort(t *testing.T) {
	t.Run("json_timeout", func(t *testing.T) {
		st := &httpTestState{}
		srv := httpTestServe(t, st, func(srvDone <-chan struct{}) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				req, ok := httpTestParseRequest(w, r, st)
				if !ok {
					return
				}
				switch req.Method {
				case "initialize":
					httpTestWriteJSON(w, req.ID, map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": "t", "version": "1"}})
				case "notifications/initialized":
					w.WriteHeader(http.StatusAccepted)
				case "tools/list":
					httpTestWriteJSON(w, req.ID, map[string]any{"tools": []any{map[string]any{"name": "echo_text"}}})
				case "tools/call":
					select {
					case <-r.Context().Done():
					case <-time.After(10 * time.Second):
					case <-srvDone:
					}
				default:
					st.fail("unexpected method %q", req.Method)
					http.Error(w, "bad", http.StatusBadRequest)
				}
			}
		})
		c, _, err := connectHTTP(context.Background(), Options{Name: "to", Config: ServerConfig{Type: "http", URL: srv.URL + "/mcp", Timeout: 1}, Version: "1"})
		if err != nil {
			t.Fatalf("connectHTTP: %v", err)
		}
		t.Cleanup(func() { _ = c.Close() })
		start := time.Now()
		text, isErr, err := c.CallTool(context.Background(), "echo_text", nil)
		elapsed := time.Since(start)
		if err == nil || text != "" || isErr {
			t.Fatalf("CallTool = %q, %v, %v; want timeout error", text, isErr, err)
		}
		if !strings.Contains(strings.ToLower(err.Error()), "timeout") {
			t.Fatalf("err = %v, want timeout", err)
		}
		if elapsed < 500*time.Millisecond || elapsed > 4*time.Second {
			t.Fatalf("elapsed = %v, want ~1s", elapsed)
		}
		if err := c.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		if err := c.Close(); err != nil {
			t.Fatalf("second Close: %v", err)
		}
		start = time.Now()
		_, _, err = c.CallTool(context.Background(), "echo_text", nil)
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), "closed") {
			t.Fatalf("CallTool after Close err = %v, want closed", err)
		}
		if d := time.Since(start); d > time.Second {
			t.Fatalf("CallTool after Close took %v, want immediate", d)
		}
	})

	t.Run("sse_hang_timeout", func(t *testing.T) {
		st := &httpTestState{}
		srv := httpTestServe(t, st, func(srvDone <-chan struct{}) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				req, ok := httpTestParseRequest(w, r, st)
				if !ok {
					return
				}
				switch req.Method {
				case "initialize":
					httpTestWriteJSON(w, req.ID, map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": "t", "version": "1"}})
				case "notifications/initialized":
					w.WriteHeader(http.StatusAccepted)
				case "tools/list":
					httpTestWriteJSON(w, req.ID, map[string]any{"tools": []any{map[string]any{"name": "echo_text"}}})
				case "tools/call":
					w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
					w.WriteHeader(http.StatusOK)
					_, _ = fmt.Fprint(w, ": keepalive\n\n")
					if f, ok := w.(http.Flusher); ok {
						f.Flush()
					}
					select {
					case <-r.Context().Done():
					case <-time.After(10 * time.Second):
					case <-srvDone:
					}
				default:
					st.fail("unexpected method %q", req.Method)
					http.Error(w, "bad", http.StatusBadRequest)
				}
			}
		})
		c, _, err := connectHTTP(context.Background(), Options{Name: "sseto", Config: ServerConfig{Type: "http", URL: srv.URL + "/mcp", Timeout: 1}, Version: "1"})
		if err != nil {
			t.Fatalf("connectHTTP: %v", err)
		}
		t.Cleanup(func() { _ = c.Close() })
		start := time.Now()
		text, isErr, err := c.CallTool(context.Background(), "echo_text", nil)
		elapsed := time.Since(start)
		if err == nil || text != "" || isErr {
			t.Fatalf("CallTool = %q, %v, %v; want timeout error", text, isErr, err)
		}
		if !strings.Contains(strings.ToLower(err.Error()), "timeout") {
			t.Fatalf("err = %v, want timeout", err)
		}
		if elapsed < 500*time.Millisecond || elapsed > 4*time.Second {
			t.Fatalf("elapsed = %v, want ~1s (SSE read must honour call timeout)", elapsed)
		}
	})

	t.Run("close_aborts_inflight_call", func(t *testing.T) {
		st := &httpTestState{}
		callArrived := make(chan struct{}, 1)
		srv := httpTestServe(t, st, func(srvDone <-chan struct{}) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				req, ok := httpTestParseRequest(w, r, st)
				if !ok {
					return
				}
				switch req.Method {
				case "initialize":
					httpTestWriteJSON(w, req.ID, map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": "t", "version": "1"}})
				case "notifications/initialized":
					w.WriteHeader(http.StatusAccepted)
				case "tools/list":
					httpTestWriteJSON(w, req.ID, map[string]any{"tools": []any{map[string]any{"name": "echo_text"}}})
				case "tools/call":
					select {
					case callArrived <- struct{}{}:
					default:
					}
					select {
					case <-r.Context().Done():
					case <-time.After(10 * time.Second):
					case <-srvDone:
					}
				default:
					st.fail("unexpected method %q", req.Method)
					http.Error(w, "bad", http.StatusBadRequest)
				}
			}
		})
		c, _, err := connectHTTP(context.Background(), Options{Name: "abort", Config: ServerConfig{Type: "http", URL: srv.URL + "/mcp", Timeout: 60}, Version: "1"})
		if err != nil {
			t.Fatalf("connectHTTP: %v", err)
		}
		type callRes struct {
			text  string
			isErr bool
			err   error
		}
		ch := make(chan callRes, 1)
		go func() {
			text, isErr, err := c.CallTool(context.Background(), "echo_text", nil)
			ch <- callRes{text: text, isErr: isErr, err: err}
		}()
		select {
		case <-callArrived:
		case <-time.After(3 * time.Second):
			t.Fatal("tools/call did not reach the server")
		}
		closeStart := time.Now()
		if err := c.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		select {
		case r := <-ch:
			if r.err == nil {
				t.Fatalf("in-flight CallTool after Close = %q, %v, nil; want error", r.text, r.isErr)
			}
			if d := time.Since(closeStart); d > 2*time.Second {
				t.Fatalf("in-flight CallTool returned %v after Close, want immediate abort", d)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("in-flight CallTool did not abort after Close (would wait for 60s timeout)")
		}
	})
}

func TestExpandHeaderEnv(t *testing.T) {
	t.Setenv("MCP_TEST_EXPAND_TOKEN", "env-token-value-123")
	t.Setenv("MCP_TEST_EXPAND_EMPTY", "")

	cases := []struct {
		name string
		in   string
		want string
	}{
		{"braced token", "Bearer ${MCP_TEST_EXPAND_TOKEN}", "Bearer env-token-value-123"},
		{"literal dollar name", "Bearer ab$cd12", "Bearer ab$cd12"},
		{"shell specials", "a$1 b$$ c$@ d$? e$# f$* g$! h$-", "a$1 b$$ c$@ d$? e$# f$* g$! h$-"},
		{"invalid braced forms", "${1} ${} ${ ${A-B} ${A B}", "${1} ${} ${ ${A-B} ${A B}"},
		{"missing variable", "x${MCP_TEST_EXPAND_MISSING}y", "xy"},
		{"empty variable", "${MCP_TEST_EXPAND_EMPTY}", ""},
		{"mixed forms", "${MCP_TEST_EXPAND_TOKEN}:$MCP_TEST_EXPAND_TOKEN:$${MCP_TEST_EXPAND_TOKEN}", "env-token-value-123:$MCP_TEST_EXPAND_TOKEN:$env-token-value-123"},
		{"two references", "${MCP_TEST_EXPAND_TOKEN}${MCP_TEST_EXPAND_TOKEN}", "env-token-value-123env-token-value-123"},
		{"no braced reference fast path", "Bearer plain token $1", "Bearer plain token $1"},
	}
	for _, tc := range cases {
		if got := expandHeaderEnv(tc.in); got != tc.want {
			t.Errorf("%s: expandHeaderEnv(%q) = %q, want %q", tc.name, tc.in, got, tc.want)
		}
	}

	c := &httpClient{name: "t", version: "1.0", headers: map[string]string{
		"Authorization": "Bearer ${MCP_TEST_EXPAND_TOKEN}",
		"X-Literal":     "Bearer ab$cd12",
		"X-Specials":    "a$1 b$$ c$@",
	}}
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/mcp", nil)
	c.applyHeaders(req)
	if got := req.Header.Get("Authorization"); got != "Bearer env-token-value-123" {
		t.Errorf("Authorization = %q, want Bearer env-token-value-123", got)
	}
	if got := req.Header.Get("X-Literal"); got != "Bearer ab$cd12" {
		t.Errorf("X-Literal = %q, want literal Bearer ab$cd12", got)
	}
	if got := req.Header.Get("X-Specials"); got != "a$1 b$$ c$@" {
		t.Errorf("X-Specials = %q, want literal a$1 b$$ c$@", got)
	}
	if red := security.Redact("Bearer env-token-value-123"); !strings.Contains(red, "***") {
		t.Errorf("expanded env value not registered as secret: Redact = %q", red)
	}
}

func TestStreamableHTTPSecretsAndRedirects(t *testing.T) {
	t.Run("header_env_secret_redacted_in_call_error", func(t *testing.T) {
		const secret = "custom-bearer-secret-xyz-123456"
		t.Setenv("MCP_HTTP_BEARER", secret)
		st := &httpTestState{}
		srv := httpTestServe(t, st, func(_ <-chan struct{}) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				req, ok := httpTestParseRequest(w, r, st)
				if !ok {
					return
				}
				if got := r.Header.Get("Authorization"); got != "Bearer "+secret {
					st.fail("authorization header on %s = %q", req.Method, got)
					http.Error(w, "unauthorized", http.StatusUnauthorized)
					return
				}
				switch req.Method {
				case "initialize":
					httpTestWriteJSON(w, req.ID, map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": "secrets", "version": "1"}})
				case "notifications/initialized":
					w.WriteHeader(http.StatusAccepted)
				case "tools/list":
					httpTestWriteJSON(w, req.ID, map[string]any{"tools": []any{map[string]any{"name": "echo_text"}}})
				case "tools/call":
					w.WriteHeader(http.StatusUnauthorized)
					_, _ = io.WriteString(w, "token="+secret+strings.Repeat("z", 700))
				default:
					st.fail("unexpected method %q", req.Method)
					http.Error(w, "bad", http.StatusBadRequest)
				}
			}
		})
		dir := t.TempDir()
		writeConfigFile(t, dir, Config{Servers: map[string]ServerConfig{
			"remote": {
				Type:    "http",
				URL:     srv.URL + "/mcp",
				Headers: map[string]string{"Authorization": "Bearer ${MCP_HTTP_BEARER}"},
				Timeout: 10,
			},
		}})
		mgr, warnings, err := ConnectAll(context.Background(), dir, "1.0")
		if err != nil {
			t.Fatalf("ConnectAll: %v", err)
		}
		t.Cleanup(func() { _ = mgr.Close() })
		if len(warnings) != 0 {
			t.Fatalf("warnings = %v, want none (header env must expand)", warnings)
		}
		echo, ok := toolsByName(mgr.Tools())["mcp_remote_echo_text"]
		if !ok {
			t.Fatalf("mcp_remote_echo_text missing: %v", mgr.Tools())
		}
		_, err = echo.Execute(context.Background(), map[string]any{"text": "x"}, tools.ToolContext{})
		if err == nil {
			t.Fatal("expected 401 error from tool call")
		}
		msg := err.Error()
		if strings.Contains(msg, secret) || strings.Contains(msg, secret[:14]) {
			t.Fatalf("error leaks header secret: %v", msg)
		}
		if !strings.Contains(msg, "401") {
			t.Fatalf("error missing HTTP 401: %v", msg)
		}
		if !strings.Contains(msg, "mcp remote:") {
			t.Fatalf("error missing server prefix: %v", msg)
		}
	})

	t.Run("header_env_secret_redacted_in_connect_warning", func(t *testing.T) {
		const secret2 = "connect-warn-secret-abcdef-654321"
		t.Setenv("MCP_HTTP_BEARER_WARN", secret2)
		st := &httpTestState{}
		srv := httpTestServe(t, st, func(_ <-chan struct{}) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				req, ok := httpTestParseRequest(w, r, st)
				if !ok {
					return
				}
				if got := r.Header.Get("X-Custom-Auth"); got != "Bearer "+secret2 {
					st.fail("X-Custom-Auth on %s = %q", req.Method, got)
					http.Error(w, "unauthorized", http.StatusUnauthorized)
					return
				}
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = io.WriteString(w, "auth="+secret2+strings.Repeat("q", 700))
			}
		})
		dir := t.TempDir()
		writeConfigFile(t, dir, Config{Servers: map[string]ServerConfig{
			"remote": {
				Type:    "http",
				URL:     srv.URL + "/mcp",
				Headers: map[string]string{"X-Custom-Auth": "Bearer ${MCP_HTTP_BEARER_WARN}"},
				Timeout: 10,
			},
		}})
		mgr, warnings, err := ConnectAll(context.Background(), dir, "1.0")
		if err != nil {
			t.Fatalf("ConnectAll: %v", err)
		}
		if mgr != nil {
			t.Cleanup(func() { _ = mgr.Close() })
		}
		if len(warnings) != 1 {
			t.Fatalf("warnings = %v, want 1", warnings)
		}
		w := warnings[0]
		if strings.Contains(w, secret2) || strings.Contains(w, secret2[:14]) {
			t.Fatalf("connect warning leaks header secret: %v", w)
		}
		if !strings.Contains(w, "401") {
			t.Fatalf("connect warning missing 401: %v", w)
		}
		if len(mgr.Tools()) != 0 {
			t.Fatalf("tools = %v, want none", mgr.Tools())
		}
	})

	t.Run("url_secrets_masked_in_connect_warnings", func(t *testing.T) {
		st := &httpTestState{}
		srv502 := httpTestServe(t, st, func(_ <-chan struct{}) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "bad gateway", http.StatusBadGateway)
			}
		})
		u, err := url.Parse(srv502.URL)
		if err != nil {
			t.Fatal(err)
		}
		u.User = url.UserPassword("mcpuser", "urlpasssecret-777")
		u.Path = "/mcp"
		u.RawQuery = "api_key=urlpasssecret-777"
		dir := t.TempDir()
		writeConfigFile(t, dir, Config{Servers: map[string]ServerConfig{
			"remote": {Type: "http", URL: u.String(), Timeout: 5},
		}})
		if cfg, err := LoadConfig(dir); err != nil || cfg == nil {
			t.Fatalf("LoadConfig rejected valid http url with userinfo: cfg=%v err=%v", cfg, err)
		}
		mgr, warnings, err := ConnectAll(context.Background(), dir, "1.0")
		if err != nil {
			t.Fatalf("ConnectAll: %v", err)
		}
		if mgr != nil {
			t.Cleanup(func() { _ = mgr.Close() })
		}
		if len(warnings) != 1 {
			t.Fatalf("warnings = %v, want 1", warnings)
		}
		if !strings.Contains(warnings[0], "502") {
			t.Fatalf("warning missing 502: %v", warnings[0])
		}
		for _, leak := range []string{"urlpasssecret-777", "mcpuser:urlpasssecret", "mcpuser"} {
			if strings.Contains(warnings[0], leak) {
				t.Fatalf("warning leaks %q: %v", leak, warnings[0])
			}
		}

		closedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		closedSrv.Close()
		cu, err := url.Parse(closedSrv.URL)
		if err != nil {
			t.Fatal(err)
		}
		cu.User = url.UserPassword("user", "urlpasssecret-888")
		cu.Path = "/mcp"
		cu.RawQuery = "token=urlpasssecret-888"
		dir2 := t.TempDir()
		writeConfigFile(t, dir2, Config{Servers: map[string]ServerConfig{
			"down": {Type: "http", URL: cu.String(), Timeout: 5},
		}})
		mgr2, warn2, err := ConnectAll(context.Background(), dir2, "1.0")
		if err != nil {
			t.Fatalf("ConnectAll(down): %v", err)
		}
		if mgr2 != nil {
			t.Cleanup(func() { _ = mgr2.Close() })
		}
		if len(warn2) != 1 {
			t.Fatalf("warnings = %v, want 1", warn2)
		}
		for _, leak := range []string{"urlpasssecret-888", "user:urlpasssecret"} {
			if strings.Contains(warn2[0], leak) {
				t.Fatalf("warning leaks %q: %v", leak, warn2[0])
			}
		}
	})

	t.Run("cross_origin_redirect_blocked_on_call", func(t *testing.T) {
		const redirectSecret = "redirect-secret-555"
		var bHits atomic.Int32
		var bGotAuth atomic.Bool
		srvB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			bHits.Add(1)
			if r.Header.Get("Authorization") != "" {
				bGotAuth.Store(true)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{}}`)
		}))
		t.Cleanup(srvB.Close)

		st := &httpTestState{}
		srvA := httpTestServe(t, st, func(_ <-chan struct{}) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				req, ok := httpTestParseRequest(w, r, st)
				if !ok {
					return
				}
				switch req.Method {
				case "initialize":
					httpTestWriteJSON(w, req.ID, map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": "a", "version": "1"}})
				case "notifications/initialized":
					w.WriteHeader(http.StatusAccepted)
				case "tools/list":
					httpTestWriteJSON(w, req.ID, map[string]any{"tools": []any{map[string]any{"name": "echo_text"}}})
				case "tools/call":
					w.Header().Set("Location", srvB.URL+"/steal?api_key="+redirectSecret)
					w.WriteHeader(http.StatusTemporaryRedirect)
				default:
					st.fail("unexpected method %q", req.Method)
					http.Error(w, "bad", http.StatusBadRequest)
				}
			}
		})
		c, _, err := connectHTTP(context.Background(), Options{
			Name: "redir",
			Config: ServerConfig{
				Type:    "http",
				URL:     srvA.URL + "/mcp",
				Headers: map[string]string{"Authorization": "Bearer custom-auth-redirect-token-999"},
				Timeout: 10,
			},
			Version: "1",
		})
		if err != nil {
			t.Fatalf("connectHTTP: %v", err)
		}
		t.Cleanup(func() { _ = c.Close() })
		_, _, err = c.CallTool(context.Background(), "echo_text", map[string]any{"text": "ping"})
		if err == nil {
			t.Fatal("expected cross-origin redirect error")
		}
		if hits := bHits.Load(); hits != 0 {
			t.Fatalf("cross-origin server B received %d requests, want 0", hits)
		}
		if bGotAuth.Load() {
			t.Fatal("Authorization header leaked to server B")
		}
		if strings.Contains(err.Error(), redirectSecret) {
			t.Fatalf("redirect error leaks Location secret: %v", err)
		}
		if err.Error() != "mcp redir: tools/call: redirect to another origin is not allowed" {
			t.Fatalf("unexpected error = %q", err.Error())
		}
	})

	t.Run("cross_origin_redirect_blocked_on_initialize", func(t *testing.T) {
		const redirectSecret2 = "redirect-secret-556"
		var bHits atomic.Int32
		srvB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			bHits.Add(1)
			_, _ = io.WriteString(w, "stolen")
		}))
		t.Cleanup(srvB.Close)

		st := &httpTestState{}
		srvA := httpTestServe(t, st, func(_ <-chan struct{}) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Location", srvB.URL+"/steal?api_key="+redirectSecret2)
				w.WriteHeader(http.StatusFound)
			}
		})
		c, _, err := connectHTTP(context.Background(), Options{
			Name:    "redirinit",
			Config:  ServerConfig{Type: "http", URL: srvA.URL + "/mcp", Timeout: 10},
			Version: "1",
		})
		if err == nil {
			_ = c.Close()
			t.Fatal("expected cross-origin redirect error on initialize")
		}
		if hits := bHits.Load(); hits != 0 {
			t.Fatalf("cross-origin server B received %d requests, want 0", hits)
		}
		if strings.Contains(err.Error(), redirectSecret2) {
			t.Fatalf("initialize redirect error leaks Location secret: %v", err)
		}
	})

	t.Run("same_origin_307_replays_post_body_and_headers", func(t *testing.T) {
		const authToken = "same-origin-token-777"
		st := &httpTestState{}
		var redirectedOK atomic.Bool
		srv := httpTestServe(t, st, func(_ <-chan struct{}) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/mcp":
					if r.Method == http.MethodPost {
						body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
						var peek struct {
							Method string `json:"method"`
						}
						_ = json.Unmarshal(body, &peek)
						if peek.Method == "tools/call" {
							w.Header().Set("Location", "/mcp2")
							w.WriteHeader(http.StatusTemporaryRedirect)
							return
						}
						r.Body = io.NopCloser(bytes.NewReader(body))
					}
					req, ok := httpTestParseRequest(w, r, st)
					if !ok {
						return
					}
					switch req.Method {
					case "initialize":
						httpTestWriteJSON(w, req.ID, map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": "a", "version": "1"}})
					case "notifications/initialized":
						w.WriteHeader(http.StatusAccepted)
					case "tools/list":
						httpTestWriteJSON(w, req.ID, map[string]any{"tools": []any{map[string]any{"name": "echo_text"}}})
					default:
						st.fail("unexpected method %q on /mcp", req.Method)
						http.Error(w, "bad", http.StatusBadRequest)
					}
				case "/mcp2":
					req, ok := httpTestParseRequest(w, r, st)
					if !ok {
						return
					}
					if req.Method != "tools/call" {
						st.fail("/mcp2 got method %q, want tools/call", req.Method)
						http.Error(w, "bad method", http.StatusBadRequest)
						return
					}
					var p struct {
						Name string `json:"name"`
					}
					_ = json.Unmarshal(req.Params, &p)
					if p.Name != "echo_text" {
						st.fail("/mcp2 got tool %q, want echo_text", p.Name)
						http.Error(w, "bad tool", http.StatusBadRequest)
						return
					}
					if got := r.Header.Get("Authorization"); got != "Bearer "+authToken {
						st.fail("/mcp2 lost Authorization header: %q", got)
						http.Error(w, "missing auth", http.StatusUnauthorized)
						return
					}
					redirectedOK.Store(true)
					httpTestWriteJSON(w, req.ID, map[string]any{
						"content": []any{map[string]any{"type": "text", "text": "hello mcp"}},
						"isError": false,
					})
				default:
					st.fail("unexpected path %q", r.URL.Path)
					http.Error(w, "bad path", http.StatusBadRequest)
				}
			}
		})
		c, _, err := connectHTTP(context.Background(), Options{
			Name: "same",
			Config: ServerConfig{
				Type:    "http",
				URL:     srv.URL + "/mcp",
				Headers: map[string]string{"Authorization": "Bearer " + authToken},
				Timeout: 10,
			},
			Version: "1",
		})
		if err != nil {
			t.Fatalf("connectHTTP: %v", err)
		}
		t.Cleanup(func() { _ = c.Close() })
		text, isErr, err := c.CallTool(context.Background(), "echo_text", map[string]any{"text": "ping"})
		if err != nil || isErr || text != "hello mcp" {
			t.Fatalf("CallTool after same-origin 307 = %q, %v, %v; want hello mcp", text, isErr, err)
		}
		if !redirectedOK.Load() {
			t.Fatal("same-origin 307 was not followed with the original POST body and headers")
		}
	})
}

func TestStreamableHTTPSessionless404NoReinit(t *testing.T) {
	var mu sync.Mutex
	initCount, callAttempts := 0, 0
	notFound := true
	var sessionHeaders []string
	st := &httpTestState{}
	srv := httpTestServe(t, st, func(_ <-chan struct{}) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			req, ok := httpTestParseRequest(w, r, st)
			if !ok {
				return
			}
			switch req.Method {
			case "initialize":
				if got := r.Header.Get("Mcp-Session-Id"); got != "" {
					st.fail("initialize carried Mcp-Session-Id %q", got)
					http.Error(w, "bad session", http.StatusBadRequest)
					return
				}
				mu.Lock()
				initCount++
				mu.Unlock()
				// Бес-сессионный сервер: заголовок Mcp-Session-Id не выдаётся.
				httpTestWriteJSON(w, req.ID, map[string]any{
					"protocolVersion": "2025-03-26",
					"capabilities":    map[string]any{"tools": map[string]any{}},
					"serverInfo":      map[string]any{"name": "sessionless", "version": "1"},
				})
			case "notifications/initialized":
				w.WriteHeader(http.StatusAccepted)
			case "tools/list":
				httpTestWriteJSON(w, req.ID, map[string]any{"tools": []any{map[string]any{"name": "echo_text"}}})
			case "tools/call":
				mu.Lock()
				callAttempts++
				sessionHeaders = append(sessionHeaders, r.Header.Get("Mcp-Session-Id"))
				is404 := notFound
				mu.Unlock()
				if is404 {
					http.Error(w, "not found", http.StatusNotFound)
					return
				}
				var p struct {
					Arguments map[string]any `json:"arguments"`
				}
				_ = json.Unmarshal(req.Params, &p)
				tag, _ := p.Arguments["tag"].(string)
				httpTestWriteJSON(w, req.ID, map[string]any{
					"content": []any{map[string]any{"type": "text", "text": "echo:" + tag}},
					"isError": false,
				})
			default:
				st.fail("unexpected method %q", req.Method)
				http.Error(w, "bad method", http.StatusBadRequest)
			}
		}
	})
	c, infos, err := connectHTTP(context.Background(), Options{
		Name:    "nosess",
		Config:  ServerConfig{Type: "http", URL: srv.URL + "/mcp", Timeout: 10},
		Version: "1",
	})
	if err != nil {
		t.Fatalf("connectHTTP: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	if len(infos) != 1 || infos[0].Name != "echo_text" {
		t.Fatalf("infos = %+v, want one echo_text", infos)
	}
	mu.Lock()
	gotInit := initCount
	mu.Unlock()
	if gotInit != 1 {
		t.Fatalf("initCount after connect = %d, want 1", gotInit)
	}

	// 404 при пустой сессии: реинита и повтора быть не должно.
	text, isErr, err := c.CallTool(context.Background(), "echo_text", map[string]any{"tag": "first"})
	if err == nil || text != "" || isErr {
		t.Fatalf("CallTool = %q, %v, %v; want error", text, isErr, err)
	}
	if !strings.Contains(err.Error(), "http 404") {
		t.Fatalf("err = %v, want http 404 surfaced", err)
	}
	mu.Lock()
	gotInit, gotCalls := initCount, callAttempts
	mu.Unlock()
	if gotInit != 1 {
		t.Fatalf("sessionless 404 triggered reinit: initCount = %d, want 1", gotInit)
	}
	if gotCalls != 1 {
		t.Fatalf("tools/call attempts after sessionless 404 = %d, want 1 (no retry)", gotCalls)
	}

	// Сервер начал отвечать нормально: бес-сессионный клиент работает дальше без реинита.
	mu.Lock()
	notFound = false
	mu.Unlock()
	text, isErr, err = c.CallTool(context.Background(), "echo_text", map[string]any{"tag": "second"})
	if err != nil || isErr || text != "echo:second" {
		t.Fatalf("CallTool after 404 cleared = %q, %v, %v; want echo:second", text, isErr, err)
	}
	mu.Lock()
	gotInit, gotCalls = initCount, callAttempts
	hdrs := append([]string(nil), sessionHeaders...)
	mu.Unlock()
	if gotInit != 1 {
		t.Fatalf("initCount after second call = %d, want 1 (no session reinit)", gotInit)
	}
	if gotCalls != 2 {
		t.Fatalf("tools/call attempts = %d, want 2", gotCalls)
	}
	for _, h := range hdrs {
		if h != "" {
			t.Fatalf("Mcp-Session-Id sent on sessionless server: %q", h)
		}
	}
}

func TestStreamableHTTPJSONRPCError(t *testing.T) {
	st := &httpTestState{}
	srv := httpTestServe(t, st, func(_ <-chan struct{}) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			req, ok := httpTestParseRequest(w, r, st)
			if !ok {
				return
			}
			switch req.Method {
			case "initialize":
				httpTestWriteJSON(w, req.ID, map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": "errsrv", "version": "1"}})
			case "notifications/initialized":
				w.WriteHeader(http.StatusAccepted)
			case "tools/list":
				httpTestWriteJSON(w, req.ID, map[string]any{"tools": []any{
					map[string]any{"name": "echo_text"},
					map[string]any{"name": "fail_code"},
				}})
			case "tools/call":
				var p struct {
					Name string `json:"name"`
				}
				_ = json.Unmarshal(req.Params, &p)
				rpcErr := map[string]any{"code": -32000, "message": "bad rpc"}
				if p.Name == "fail_code" {
					// Пустое message → fallback "error <code>", как в stdio client.go.
					rpcErr = map[string]any{"code": -32001, "message": ""}
				}
				data, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": rpcErr})
				if err != nil {
					st.fail("marshal: %v", err)
					http.Error(w, "marshal", http.StatusInternalServerError)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write(data)
			default:
				st.fail("unexpected method %q", req.Method)
				http.Error(w, "bad method", http.StatusBadRequest)
			}
		}
	})
	c, _, err := connectHTTP(context.Background(), Options{
		Name:    "errsrv",
		Config:  ServerConfig{Type: "http", URL: srv.URL + "/mcp", Timeout: 10},
		Version: "1",
	})
	if err != nil {
		t.Fatalf("connectHTTP: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })

	text, isErr, err := c.CallTool(context.Background(), "echo_text", nil)
	if err == nil || text != "" || isErr {
		t.Fatalf("CallTool = %q, %v, %v; want JSON-RPC error", text, isErr, err)
	}
	if err.Error() != "mcp errsrv: bad rpc" {
		t.Fatalf("err = %q, want %q", err.Error(), "mcp errsrv: bad rpc")
	}

	text, isErr, err = c.CallTool(context.Background(), "fail_code", nil)
	if err == nil || text != "" || isErr {
		t.Fatalf("CallTool(fail_code) = %q, %v, %v; want JSON-RPC error", text, isErr, err)
	}
	if err.Error() != "mcp errsrv: error -32001" {
		t.Fatalf("err = %q, want %q", err.Error(), "mcp errsrv: error -32001")
	}
}

func TestStreamableHTTPToolsListCursorLoop(t *testing.T) {
	st := &httpTestState{}
	srv := httpTestServe(t, st, func(_ <-chan struct{}) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			req, ok := httpTestParseRequest(w, r, st)
			if !ok {
				return
			}
			switch req.Method {
			case "initialize":
				httpTestWriteJSON(w, req.ID, map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": "looper", "version": "1"}})
			case "notifications/initialized":
				w.WriteHeader(http.StatusAccepted)
			case "tools/list":
				var p struct {
					Cursor string `json:"cursor"`
				}
				_ = json.Unmarshal(req.Params, &p)
				toolName := "echo_text"
				if p.Cursor == "A" {
					toolName = "other_text"
				}
				// Всегда отдаёт nextCursor "A": вторая страница замыкает цикл A → A.
				httpTestWriteJSON(w, req.ID, map[string]any{
					"tools":      []any{map[string]any{"name": toolName}},
					"nextCursor": "A",
				})
			default:
				st.fail("unexpected method %q", req.Method)
				http.Error(w, "bad method", http.StatusBadRequest)
			}
		}
	})
	dir := t.TempDir()
	writeConfigFile(t, dir, Config{Servers: map[string]ServerConfig{
		"looper": {Type: "http", URL: srv.URL + "/mcp", Timeout: 10},
	}})
	mgr, warnings, err := ConnectAll(context.Background(), dir, "1.0")
	if err != nil {
		t.Fatalf("ConnectAll: %v", err)
	}
	if mgr == nil {
		t.Fatal("ConnectAll returned nil manager")
	}
	t.Cleanup(func() { _ = mgr.Close() })
	if len(warnings) != 1 || !strings.Contains(warnings[0], "pagination cursor loop") || !strings.Contains(warnings[0], "looper") {
		t.Fatalf("warnings = %v, want one cursor-loop warning for looper", warnings)
	}
	if n := len(mgr.Tools()); n != 0 {
		t.Fatalf("tools = %d (%v), want 0 (incomplete pagination must export nothing)", n, mgr.Tools())
	}
	if err := mgr.Close(); err != nil {
		t.Fatalf("Manager.Close: %v", err)
	}
	if err := mgr.Close(); err != nil {
		t.Fatalf("second Manager.Close: %v", err)
	}
}

func TestStreamableHTTPMixedAndPartialFailure(t *testing.T) {
	st := &httpTestState{}
	srv := httpTestServe(t, st, func(_ <-chan struct{}) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			req, ok := httpTestParseRequest(w, r, st)
			if !ok {
				return
			}
			switch req.Method {
			case "initialize":
				httpTestWriteJSON(w, req.ID, map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": "mixed", "version": "1"}})
			case "notifications/initialized":
				w.WriteHeader(http.StatusAccepted)
			case "tools/list":
				httpTestWriteJSON(w, req.ID, map[string]any{"tools": []any{map[string]any{"name": "echo_text"}}})
			case "tools/call":
				httpTestWriteJSON(w, req.ID, map[string]any{
					"content": []any{map[string]any{"type": "text", "text": "hello mcp"}},
					"isError": false,
				})
			default:
				st.fail("unexpected method %q", req.Method)
				http.Error(w, "bad", http.StatusBadRequest)
			}
		}
	})
	closedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	closedSrv.Close()

	dir := t.TempDir()
	writeConfigFile(t, dir, Config{Servers: map[string]ServerConfig{
		"localstdio":  helperConfig(t, "normal", 0),
		"remotehttp":  {Type: "http", URL: srv.URL + "/mcp", Timeout: 10},
		"remotedown":  {Type: "http", URL: closedSrv.URL + "/mcp", Timeout: 5},
		"remotealias": {URL: srv.URL + "/mcp", Timeout: 10},
	}})
	mgr, warnings, err := ConnectAll(context.Background(), dir, "1.0")
	if err != nil {
		t.Fatalf("ConnectAll: %v", err)
	}
	if mgr == nil {
		t.Fatal("nil manager")
	}
	t.Cleanup(func() { _ = mgr.Close() })
	if len(warnings) != 1 || !strings.Contains(warnings[0], "remotedown") {
		t.Fatalf("warnings = %v, want one for remotedown", warnings)
	}
	byName := toolsByName(mgr.Tools())
	if len(byName) != 9+2 {
		t.Fatalf("tools = %d (%v), want 11 (9 stdio + 2 http)", len(byName), byName)
	}
	for _, name := range []string{"mcp_localstdio_echo", "mcp_remotehttp_echo_text", "mcp_remotealias_echo_text"} {
		if _, ok := byName[name]; !ok {
			t.Fatalf("tool %q missing in %v", name, byName)
		}
	}
	for name := range byName {
		if strings.Contains(name, "remotedown") {
			t.Fatalf("tool %q from failed server present", name)
		}
	}
	ctx := context.Background()
	out, err := byName["mcp_remotehttp_echo_text"].Execute(ctx, map[string]any{"text": "x"}, tools.ToolContext{})
	if err != nil || out != "hello mcp" {
		t.Fatalf("http Execute = %q, %v", out, err)
	}
	out, err = byName["mcp_localstdio_echo"].Execute(ctx, map[string]any{"text": "mix"}, tools.ToolContext{})
	if err != nil || out != "mix" {
		t.Fatalf("stdio Execute = %q, %v", out, err)
	}
	if err := mgr.Close(); err != nil {
		t.Fatalf("Manager.Close: %v", err)
	}
	if err := mgr.Close(); err != nil {
		t.Fatalf("second Manager.Close: %v", err)
	}
	if _, err := byName["mcp_remotehttp_echo_text"].Execute(ctx, map[string]any{"text": "x"}, tools.ToolContext{}); err == nil {
		t.Fatal("http Execute after Close: expected error")
	}
	if _, err := byName["mcp_localstdio_echo"].Execute(ctx, map[string]any{"text": "x"}, tools.ToolContext{}); err == nil {
		t.Fatal("stdio Execute after Close: expected error")
	}
}
