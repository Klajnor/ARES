// Package mcp реализует MCP-клиент (Model Context Protocol) поверх stdio и streamable HTTP:
// подключение к серверам из mcp.json и экспорт их инструментов как tools.Tool.
package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"ares/internal/fsutil"
	"ares/internal/security"
)

const (
	protocolVersion = "2025-03-26"
	initTimeout     = 20 * time.Second
	closeGrace      = time.Second
	killWait        = 5 * time.Second
	maxStderrBytes  = 4096
	// stderrWait — сколько readLoop ждёт выхода процесса после EOF stdout,
	// чтобы stderr-копировщик cmd.Wait успел дописать буфер до формирования ошибки.
	stderrWait = 2 * time.Second
)

var errTimeout = errors.New("timeout")

// ToolInfo — инструмент, объявленный MCP-сервером в tools/list.
type ToolInfo struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

// Options — параметры подключения к одному MCP-серверу.
type Options struct {
	Name        string
	Config      ServerConfig
	SettingsDir string
	Version     string // версия ARES для clientInfo
}

// Client — подключение к запущенному MCP-серверу.
type Client struct {
	name    string
	version string
	timeout time.Duration

	cmd     *exec.Cmd
	stdin   *os.File
	stdout  *os.File
	stderr  *stderrBuf
	waitCh  chan struct{}
	writeMu sync.Mutex

	mu      sync.Mutex
	closed  bool
	nextID  int64
	pending map[int64]chan rpcResponse
	readErr error
}

type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

type rpcResponse struct {
	result json.RawMessage
	err    error
}

type stderrBuf struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *stderrBuf) Write(p []byte) (int, error) {
	n := len(p)
	b.mu.Lock()
	defer b.mu.Unlock()
	if rem := maxStderrBytes - b.buf.Len(); rem > 0 {
		if len(p) > rem {
			p = p[:rem]
		}
		b.buf.Write(p)
	}
	return n, nil
}

func (b *stderrBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	// Сначала redact по всему буферу, потом обрезка: иначе секрет на границе 500 не маскируется.
	s := strings.TrimSpace(security.Redact(b.buf.String()))
	return fsutil.CutRunes(s, 500)
}

// Connect запускает процесс сервера, выполняет initialize + notifications/initialized
// и собирает tools/list со всех страниц (nextCursor). Таймаут инициализации — 20с;
// при ошибке процесс убивается и ошибка возвращается.
func Connect(ctx context.Context, opts Options) (*Client, []ToolInfo, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	name := strings.TrimSpace(opts.Name)
	if name == "" {
		name = "server"
	}
	fail := func(format string, args ...any) error {
		return redactedError("mcp %s: "+format, append([]any{name}, args...)...)
	}
	command := strings.TrimSpace(opts.Config.Command)
	if command == "" {
		return nil, nil, fail("empty command")
	}
	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		return nil, nil, fail("stdin pipe: %v", err)
	}
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		_ = stdinR.Close()
		_ = stdinW.Close()
		return nil, nil, fail("stdout pipe: %v", err)
	}
	stderr := &stderrBuf{}
	cmd := exec.Command(command, opts.Config.Args...)
	cmd.Stdin = stdinR
	cmd.Stdout = stdoutW
	cmd.Stderr = stderr
	// Если после убийства остались внуки, держащие пайпы, не ждём их бесконечно.
	cmd.WaitDelay = 2 * time.Second
	if dir := resolveCwd(opts.Config.Cwd, opts.SettingsDir); dir != "" {
		cmd.Dir = dir
	}
	if len(opts.Config.Env) > 0 {
		keys := make([]string, 0, len(opts.Config.Env))
		for k := range opts.Config.Env {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		env := os.Environ()
		for _, k := range keys {
			v := opts.Config.Env[k]
			if isSecretEnvKey(k) {
				security.RegisterSecret(strings.TrimSpace(v))
			}
			env = append(env, k+"="+v)
		}
		cmd.Env = env
	}
	if err := cmd.Start(); err != nil {
		for _, f := range []*os.File{stdinR, stdinW, stdoutR, stdoutW} {
			_ = f.Close()
		}
		return nil, nil, fail("start: %v", err)
	}
	_ = stdinR.Close()
	_ = stdoutW.Close()

	version := strings.TrimSpace(opts.Version)
	if version == "" {
		version = "dev"
	}
	c := &Client{
		name:    name,
		version: version,
		timeout: time.Duration(normalizeTimeout(opts.Config.Timeout)) * time.Second,
		cmd:     cmd,
		stdin:   stdinW,
		stdout:  stdoutR,
		stderr:  stderr,
		waitCh:  make(chan struct{}),
		pending: map[int64]chan rpcResponse{},
	}
	go func() {
		_ = cmd.Wait()
		close(c.waitCh)
	}()
	go c.readLoop(stdoutR)

	initCtx, cancel := context.WithTimeout(ctx, initTimeout)
	defer cancel()
	if err := c.initialize(initCtx); err != nil {
		_ = c.Close()
		return nil, nil, err
	}
	infos, err := c.listTools(initCtx)
	if err != nil {
		_ = c.Close()
		return nil, nil, err
	}
	return c, infos, nil
}

// isSecretEnvKey — ключи env из mcp.json, значения которых регистрируются для Redact.
func isSecretEnvKey(key string) bool {
	upper := strings.ToUpper(key)
	for _, marker := range []string{"API_KEY", "TOKEN", "SECRET", "PASSWORD"} {
		if strings.Contains(upper, marker) {
			return true
		}
	}
	return false
}

func resolveCwd(cwd, settingsDir string) string {
	cwd = strings.TrimSpace(cwd)
	if cwd == "" {
		return ""
	}
	if filepath.IsAbs(cwd) || strings.TrimSpace(settingsDir) == "" {
		return cwd
	}
	return filepath.Join(settingsDir, cwd)
}

func (c *Client) initialize(ctx context.Context) error {
	params := map[string]any{
		"protocolVersion": protocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "ares", "version": c.version},
	}
	if _, err := c.request(ctx, "initialize", params); err != nil {
		return err
	}
	if err := c.write(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"}); err != nil {
		return c.errf("write notifications/initialized: %v", err)
	}
	return nil
}

func (c *Client) listTools(ctx context.Context) ([]ToolInfo, error) {
	return listAllTools(ctx, c.request, c.errf)
}

// listAllTools собирает tools/list со всех страниц nextCursor (общий для stdio и HTTP).
func listAllTools(ctx context.Context, request func(context.Context, string, any) (json.RawMessage, error), errf func(string, ...any) error) ([]ToolInfo, error) {
	var infos []ToolInfo
	cursor := ""
	seen := map[string]bool{}
	for {
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		raw, err := request(ctx, "tools/list", params)
		if err != nil {
			return nil, err
		}
		var res struct {
			Tools      []ToolInfo `json:"tools"`
			NextCursor string     `json:"nextCursor"`
		}
		if err := json.Unmarshal(raw, &res); err != nil {
			return nil, errf("tools/list: invalid result: %v", err)
		}
		infos = append(infos, res.Tools...)
		if res.NextCursor == "" {
			return infos, nil
		}
		if seen[res.NextCursor] {
			return nil, errf("tools/list: pagination cursor loop")
		}
		seen[res.NextCursor] = true
		cursor = res.NextCursor
	}
}

// CallTool вызывает tools/call {name, arguments}. Возвращает текст результата
// (content items: text → text, image → "[image <mime>]", resource → "[resource <uri> <mime>]",
// прочие → "[<type>]", склеенные через \n), isError и ошибку транспорта/протокола.
// Таймаут берётся из ServerConfig.Timeout (по умолчанию 60с).
func (c *Client) CallTool(ctx context.Context, name string, args map[string]any) (string, bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if args == nil {
		args = map[string]any{}
	}
	callCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	raw, err := c.request(callCtx, "tools/call", map[string]any{"name": name, "arguments": args})
	if err != nil {
		if errors.Is(err, errTimeout) {
			return "", false, c.errf("timeout calling %s", name)
		}
		return "", false, err
	}
	return parseCallToolResult(raw, c.errf)
}

// parseCallToolResult разбирает result ответа tools/call (общий для stdio и HTTP).
func parseCallToolResult(raw json.RawMessage, errf func(string, ...any) error) (string, bool, error) {
	var res struct {
		Content []contentItem `json:"content"`
		IsError bool          `json:"isError"`
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return "", false, nil
	}
	if err := json.Unmarshal(trimmed, &res); err != nil {
		return "", false, errf("tools/call: invalid result: %v", err)
	}
	return formatContent(res.Content), res.IsError, nil
}

type contentItem struct {
	Type     string `json:"type"`
	Text     string `json:"text"`
	URI      string `json:"uri"`
	MimeType string `json:"mimeType"`
	Resource *struct {
		URI      string `json:"uri"`
		MimeType string `json:"mimeType"`
	} `json:"resource"`
}

func formatContent(items []contentItem) string {
	parts := make([]string, 0, len(items))
	for _, it := range items {
		switch it.Type {
		case "text":
			parts = append(parts, it.Text)
		case "image":
			if it.MimeType != "" {
				parts = append(parts, "[image "+it.MimeType+"]")
			} else {
				parts = append(parts, "[image]")
			}
		case "resource":
			uri, mime := it.URI, it.MimeType
			if it.Resource != nil {
				if uri == "" {
					uri = it.Resource.URI
				}
				if mime == "" {
					mime = it.Resource.MimeType
				}
			}
			s := "[resource"
			if uri != "" {
				s += " " + uri
			}
			if mime != "" {
				s += " " + mime
			}
			parts = append(parts, s+"]")
		default:
			t := it.Type
			if t == "" {
				t = "unknown"
			}
			parts = append(parts, "["+t+"]")
		}
	}
	return strings.Join(parts, "\n")
}

func (c *Client) readLoop(stdout *os.File) {
	defer stdout.Close()
	dec := json.NewDecoder(stdout)
	for {
		var msg rpcMessage
		if err := dec.Decode(&msg); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				// stdout закрылся раньше, чем cmd.Wait дождался копировщика stderr:
				// ждём выход процесса, иначе stderr-маркер теряется в ошибке.
				select {
				case <-c.waitCh:
				case <-time.After(stderrWait):
				}
				c.failAll(c.errf("connection closed%s", c.stderrDetail()))
			} else {
				c.failAll(c.errf("bad message from server: %v", err))
			}
			return
		}
		if msg.Method != "" {
			// Запрос или уведомление от сервера: на запрос отвечаем ошибкой, уведомления игнорируем.
			if idPresent(msg.ID) {
				_ = c.write(map[string]any{
					"jsonrpc": "2.0",
					"id":      msg.ID,
					"error":   map[string]any{"code": -32601, "message": "method not supported: " + msg.Method},
				})
			}
			continue
		}
		idRaw := bytes.TrimSpace(msg.ID)
		if len(idRaw) == 0 {
			continue
		}
		id, err := strconv.ParseInt(string(idRaw), 10, 64)
		if err != nil {
			continue
		}
		c.mu.Lock()
		ch := c.pending[id]
		delete(c.pending, id)
		c.mu.Unlock()
		if ch == nil {
			continue
		}
		if msg.Error != nil {
			text := msg.Error.Message
			if text == "" {
				text = fmt.Sprintf("error %d", msg.Error.Code)
			}
			select {
			case ch <- rpcResponse{err: c.errf("%s", text)}:
			default:
			}
			continue
		}
		select {
		case ch <- rpcResponse{result: msg.Result}:
		default:
		}
	}
}

func idPresent(raw json.RawMessage) bool {
	t := bytes.TrimSpace(raw)
	return len(t) > 0 && string(t) != "null"
}

func (c *Client) stderrDetail() string {
	if s := c.stderr.String(); s != "" {
		return ": " + s
	}
	return ""
}

func (c *Client) failAll(err error) {
	c.mu.Lock()
	if c.readErr == nil {
		c.readErr = err
	}
	pending := c.pending
	c.pending = map[int64]chan rpcResponse{}
	c.mu.Unlock()
	for _, ch := range pending {
		select {
		case ch <- rpcResponse{err: err}:
		default:
		}
	}
}

func (c *Client) removePending(id int64) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

func (c *Client) write(msg any) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err = c.stdin.Write(data)
	return err
}

func (c *Client) request(ctx context.Context, method string, params any) (json.RawMessage, error) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, c.errf("client closed")
	}
	if c.readErr != nil {
		err := c.readErr
		c.mu.Unlock()
		return nil, err
	}
	c.nextID++
	id := c.nextID
	ch := make(chan rpcResponse, 1)
	c.pending[id] = ch
	c.mu.Unlock()

	payload := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		payload["params"] = params
	}
	if err := c.write(payload); err != nil {
		c.removePending(id)
		return nil, c.errf("write %s: %v", method, err)
	}
	select {
	case resp := <-ch:
		if resp.err != nil {
			return nil, resp.err
		}
		return resp.result, nil
	case <-ctx.Done():
		c.removePending(id)
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("mcp %s: %w waiting for %s", c.name, errTimeout, method)
		}
		return nil, c.errf("%s: %v", method, ctx.Err())
	}
}

// Close останавливает сервер: закрывает stdin, коротко ждёт выхода, затем убивает процесс.
// Идемпотентно; после Close вызовы возвращают ошибку.
func (c *Client) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	c.mu.Unlock()
	c.failAll(c.errf("client closed"))
	_ = c.stdin.Close()
	select {
	case <-c.waitCh:
	case <-time.After(closeGrace):
		_ = c.cmd.Process.Kill()
		select {
		case <-c.waitCh:
		case <-time.After(killWait):
		}
	}
	_ = c.stdout.Close()
	return nil
}

func (c *Client) errf(format string, args ...any) error {
	return redactedError("mcp %s: "+format, append([]any{c.name}, args...)...)
}
