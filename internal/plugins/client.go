package plugins

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"ares/internal/fsutil"
	"ares/internal/security"
)

const (
	// initTimeout — предел на рукопожатие и tools/list одного плагина.
	initTimeout = 10 * time.Second
	// closeGrace — сколько ждём самостоятельного выхода процесса после stdin EOF.
	closeGrace = time.Second
	// killWait — сколько ждём cmd.Wait после Kill.
	killWait = 5 * time.Second
	// maxStderrBytes — ограничение буфера stderr плагина.
	maxStderrBytes = 4096
	// maxMessageBytes — предел одной строки JSON-RPC сообщения от плагина (4 MiB).
	maxMessageBytes = 4 * 1024 * 1024
	// stderrWait — сколько readLoop ждёт выхода процесса после EOF stdout,
	// чтобы stderr-буфер успел наполниться до формирования ошибки.
	stderrWait = 2 * time.Second
)

// optionalTimeout — общий бюджет ожидания опциональных ответов initialize и prompt
// после получения tools/list. Переменная (не const), чтобы тесты могли её уменьшить.
var optionalTimeout = time.Second

// errTimeout — текст ошибки таймаута RPC.
const errTimeout = "timeout"

// clientError — ошибка клиента плагина: санитизированный текст + исходная причина
// (для errors.Is(err, context.Canceled/DeadlineExceeded)).
type clientError struct {
	msg   string
	cause error
}

func (e *clientError) Error() string { return e.msg }
func (e *clientError) Unwrap() error { return e.cause }

// sanitize маскирует секреты и секретные части URL в тексте.
func sanitize(s string) string {
	return security.MaskURLSecrets(security.Redact(s))
}

// rpcMessage — одно JSON-RPC 2.0 сообщение (одна строка stdin/stdout).
type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	result json.RawMessage
	err    error
}

// pendingReq — отправленный запрос, ожидающий ответа по каналу ch.
type pendingReq struct {
	id int64
	ch chan rpcResponse
}

// stderrBuf — ограниченный буфер stderr плагина.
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
	s := strings.TrimSpace(sanitize(b.buf.String()))
	return fsutil.CutRunes(s, 500)
}

// Client — запущенный процесс плагина и JSON-RPC 2.0 поверх его stdio.
type Client struct {
	id      string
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

// startClient запускает процесс плагина с stdio-пайпами и горутинами чтения/ожидания.
func startClient(d discovered) (*Client, error) {
	id := d.ID
	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		return nil, redactedErr("plugin %s: stdin pipe: %v", id, err)
	}
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		_ = stdinR.Close()
		_ = stdinW.Close()
		return nil, redactedErr("plugin %s: stdout pipe: %v", id, err)
	}
	stderr := &stderrBuf{}
	cmd := exec.Command(d.ExePath, d.Manifest.Args...)
	cmd.Stdin = stdinR
	cmd.Stdout = stdoutW
	cmd.Stderr = stderr
	cmd.WaitDelay = 2 * time.Second
	cmd.Dir = d.Dir
	if len(d.Manifest.Env) > 0 {
		keys := make([]string, 0, len(d.Manifest.Env))
		for k := range d.Manifest.Env {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		env := os.Environ()
		for _, k := range keys {
			env = append(env, k+"="+d.Manifest.Env[k])
		}
		cmd.Env = env
	}
	if err := cmd.Start(); err != nil {
		for _, f := range []*os.File{stdinR, stdinW, stdoutR, stdoutW} {
			_ = f.Close()
		}
		return nil, redactedErr("plugin %s: start: %v", id, err)
	}
	_ = stdinR.Close()
	_ = stdoutW.Close()

	c := &Client{
		id:      id,
		timeout: time.Duration(d.TimeoutMS) * time.Millisecond,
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
	return c, nil
}

// redactedErr — ошибка вне конкретного клиента (запуск/пайпы): "plugin <id>: ...".
func redactedErr(format string, args ...any) error {
	return errors.New(sanitize(fmt.Sprintf(format, args...)))
}

func (c *Client) erf(format string, args ...any) error {
	all := append([]any{c.id}, args...)
	return &clientError{msg: sanitize(fmt.Sprintf("plugin %s: "+format, all...))}
}

func (c *Client) erfCause(cause error, format string, args ...any) error {
	all := append([]any{c.id}, args...)
	return &clientError{msg: sanitize(fmt.Sprintf("plugin %s: "+format, all...)), cause: cause}
}

func (c *Client) stderrDetail() string {
	if s := c.stderr.String(); s != "" {
		return ": " + s
	}
	return ""
}

func idPresent(raw json.RawMessage) bool {
	t := bytes.TrimSpace(raw)
	return len(t) > 0 && string(t) != "null"
}

func (c *Client) readLoop(stdout *os.File) {
	defer stdout.Close()
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), maxMessageBytes)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var msg rpcMessage
		if err := json.Unmarshal(line, &msg); err != nil {
			c.failAll(c.erf("bad message: %v", err))
			return
		}
		if msg.Method != "" {
			// Запрос/уведомление от плагина: уведомления игнорируем, на запрос отвечаем -32601.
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
			text = fsutil.CutRunes(sanitize(text), 500)
			select {
			case ch <- rpcResponse{err: c.erf("%s", text)}:
			default:
			}
			continue
		}
		select {
		case ch <- rpcResponse{result: msg.Result}:
		default:
		}
	}
	if err := scanner.Err(); err != nil {
		c.failAll(c.erf("bad message: %v", err))
		return
	}
	// EOF stdout: ждём выхода процесса, чтобы stderr-буфер успел наполниться.
	select {
	case <-c.waitCh:
	case <-time.After(stderrWait):
	}
	c.failAll(c.erf("connection closed%s", c.stderrDetail()))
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

func (c *Client) readError() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.readErr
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

// beginRequest регистрирует pending-запись и сразу пишет запрос в stdin (под writeMu,
// поэтому порядок beginRequest сохраняется в порядке байтов stdin).
func (c *Client) beginRequest(method string, params any) (*pendingReq, error) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, c.erf("client closed")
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
		return nil, c.erf("write %s: %v", method, err)
	}
	return &pendingReq{id: id, ch: ch}, nil
}

// waitRequest ждёт ответ на отправленный запрос с учётом ctx.
func (c *Client) waitRequest(ctx context.Context, method string, p *pendingReq) (json.RawMessage, error) {
	select {
	case resp := <-p.ch:
		if resp.err != nil {
			return nil, resp.err
		}
		return resp.result, nil
	case <-ctx.Done():
		c.removePending(p.id)
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, c.erfCause(context.DeadlineExceeded, "%s: %s", method, errTimeout)
		}
		return nil, c.erfCause(ctx.Err(), "%s: %v", method, ctx.Err())
	}
}

func (c *Client) request(ctx context.Context, method string, params any) (json.RawMessage, error) {
	p, err := c.beginRequest(method, params)
	if err != nil {
		return nil, err
	}
	return c.waitRequest(ctx, method, p)
}

// CallTool вызывает tools/call {name, arguments} и разбирает {content, isError}.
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
		if errors.Is(err, context.DeadlineExceeded) {
			return "", false, c.erfCause(context.DeadlineExceeded, "timeout calling %s", name)
		}
		return "", false, err
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return "", false, nil
	}
	var res struct {
		Content *string `json:"content"`
		IsError bool    `json:"isError"`
	}
	if err := json.Unmarshal(trimmed, &res); err != nil {
		return "", false, c.erf("tools/call: invalid result: %v", err)
	}
	if res.Content == nil {
		return "", false, c.erf("tools/call: invalid result: content is not a string")
	}
	return *res.Content, res.IsError, nil
}

// close останавливает процесс плагина: шлёт уведомление shutdown, закрывает stdin,
// коротко ждёт выхода, затем убивает процесс. Идемпотентно.
func (c *Client) close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	c.mu.Unlock()
	c.failAll(c.erf("client closed"))
	// Best-effort уведомление shutdown (без id), ошибки записи игнорируются.
	_ = c.write(map[string]any{"jsonrpc": "2.0", "method": "shutdown"})
	_ = c.stdin.Close()
	select {
	case <-c.waitCh:
	case <-time.After(closeGrace):
		if c.cmd.Process != nil {
			_ = c.cmd.Process.Kill()
		}
		select {
		case <-c.waitCh:
		case <-time.After(killWait):
		}
	}
	_ = c.stdout.Close()
	return nil
}
