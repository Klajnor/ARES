package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"ares/internal/fsutil"
	"ares/internal/security"
)

const (
	maxHTTPBodyBytes = 32 << 20 // суммарный предел тела/SSE потока одного ответа
	maxHTTPErrBody   = 64 << 10 // предел чтения тела HTTP-ошибки
	maxHTTPRedirects = 10
)

// errSessionExpired — внутренний сигнал rpc: 404 при активном Mcp-Session-Id; наружу не выходит.
var errSessionExpired = errors.New("mcp session expired")

// httpClient — MCP-клиент streamable HTTP (ревизия 2025-03-26): один POST на JSON-RPC сообщение,
// ответ application/json или text/event-stream, сессия через заголовок Mcp-Session-Id.
type httpClient struct {
	name         string
	version      string
	timeout      time.Duration
	endpoint     string
	safeEndpoint string // security.MaskURLSecrets(endpoint) — для текстов ошибок
	headers      map[string]string

	transport  *http.Transport
	httpClient *http.Client

	lifeCtx    context.Context
	lifeCancel context.CancelFunc

	mu         sync.Mutex
	sessionID  string
	sessionGen uint64
	nextID     int64
	closed     bool

	// initMu сериализует повторную инициализацию сессии; порядок локов: initMu → mu, никогда наоборот.
	initMu sync.Mutex
}

func (c *httpClient) errf(format string, args ...any) error {
	return redactedError("mcp %s: "+format, append([]any{c.name}, args...)...)
}

// ctxErr переводит ошибку контекста в общий формат (таймаут обёрнут в errTimeout, как у stdio).
func (c *httpClient) ctxErr(method string, ctxErr error) error {
	if errors.Is(ctxErr, context.DeadlineExceeded) {
		return fmt.Errorf("mcp %s: %w waiting for %s", c.name, errTimeout, method)
	}
	return c.errf("%s: %v", method, ctxErr)
}

func (c *httpClient) getSessionID() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sessionID
}

func (c *httpClient) getSessionGen() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sessionGen
}

func (c *httpClient) isClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

func (c *httpClient) allocID() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.nextID++
	return c.nextID
}

// setSessionAfterInit сохраняет выданный сервером Mcp-Session-Id и всегда растит поколение сессии
// (в том числе для бес-сессионных серверов), чтобы координировать реинициализацию.
func (c *httpClient) setSessionAfterInit(sid string) {
	c.mu.Lock()
	c.sessionID = sid
	c.sessionGen++
	c.mu.Unlock()
}

func isSecretHeaderName(name string) bool {
	lower := strings.ToLower(name)
	for _, marker := range []string{"auth", "key", "token", "secret", "password", "cookie"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// authSchemeToken возвращает голый токен после префикса Bearer/Basic.
func authSchemeToken(v string) (string, bool) {
	trimmed := strings.TrimSpace(v)
	lower := strings.ToLower(trimmed)
	for _, prefix := range []string{"bearer ", "basic "} {
		if strings.HasPrefix(lower, prefix) {
			rest := strings.TrimSpace(trimmed[len(prefix):])
			if rest != "" {
				return rest, true
			}
		}
	}
	return "", false
}

// expandHeaderEnv раскрывает в значении заголовка ссылки ${NAME} (NAME — имя переменной
// окружения: [A-Za-z_][A-Za-z0-9_]*); значения читаются из окружения процесса на каждый
// запрос и регистрируются как секреты (RegisterSecret). Любой другой '$' (литеральный $,
// $1, $$, $NAME без фигурных скобок, незакрытая ${) остаётся как есть: os.Expand портил
// токены с '$' (например "Bearer ab$cd12" превращался в "Bearer ab").
func expandHeaderEnv(raw string) string {
	if !strings.Contains(raw, "${") {
		return raw
	}
	var b strings.Builder
	b.Grow(len(raw))
	for i := 0; i < len(raw); {
		if raw[i] == '$' && i+1 < len(raw) && raw[i+1] == '{' {
			rest := raw[i+2:]
			if closeRel := strings.IndexByte(rest, '}'); closeRel >= 0 {
				name := rest[:closeRel]
				if isHeaderEnvName(name) {
					ev := os.Getenv(name)
					if strings.TrimSpace(ev) != "" {
						security.RegisterSecret(strings.TrimSpace(ev))
					}
					b.WriteString(ev)
					i += 2 + closeRel + 1
					continue
				}
			}
		}
		b.WriteByte(raw[i])
		i++
	}
	return b.String()
}

// isHeaderEnvName сообщает, является ли name корректным именем переменной окружения.
func isHeaderEnvName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c == '_':
		case c >= '0' && c <= '9':
			if i == 0 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// applyHeaders раскрывает `${ENV}` (только фигурные скобки; прочие `$` — буквально) в
// пользовательских заголовках, регистрирует секреты (значения упомянутых env, секретных
// заголовков и токены после Bearer/Basic) и выставляет протокольные заголовки ПОСЛЕ
// пользовательских, переопределяя одноимённые.
func (c *httpClient) applyHeaders(req *http.Request) {
	keys := make([]string, 0, len(c.headers))
	for k := range c.headers {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if strings.TrimSpace(k) == "" {
			continue
		}
		v := expandHeaderEnv(c.headers[k])
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			if isSecretHeaderName(k) {
				security.RegisterSecret(trimmed)
			}
			if tok, ok := authSchemeToken(trimmed); ok {
				security.RegisterSecret(tok)
			}
		}
		req.Header.Set(k, v)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("User-Agent", "ares/"+c.version)
	if sid := c.getSessionID(); sid != "" {
		req.Header.Set("Mcp-Session-Id", sid)
	} else {
		req.Header.Del("Mcp-Session-Id")
	}
}

// unwrapURLError убирает *url.Error: его URL может содержать секретный query/редирект.
func unwrapURLError(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err != nil {
		return ue.Err
	}
	return err
}

func (c *httpClient) checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= maxHTTPRedirects {
		return errors.New("redirect limit exceeded")
	}
	orig := via[0].URL
	if !strings.EqualFold(req.URL.Scheme, orig.Scheme) || !strings.EqualFold(req.URL.Host, orig.Host) ||
		(req.URL.Scheme != "http" && req.URL.Scheme != "https") {
		return errors.New("redirect to another origin is not allowed")
	}
	return nil
}

func (c *httpClient) doOnce(ctx context.Context, method string, params any, allowReinitSignal bool) (json.RawMessage, error) {
	if c.isClosed() {
		return nil, c.errf("client closed")
	}
	isNotification := strings.HasPrefix(method, "notifications/")
	payload := map[string]any{"jsonrpc": "2.0", "method": method}
	if params != nil {
		payload["params"] = params
	}
	var wantID int64
	if !isNotification {
		wantID = c.allocID()
		payload["id"] = wantID
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, c.errf("%s: marshal: %v", method, err)
	}
	// bytes.Reader даёт http.NewRequest готовый GetBody: 307/308 повторяют POST с тем же телом.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, c.errf("%s: build request: %v", method, security.MaskURLSecrets(fmt.Sprint(unwrapURLError(err))))
	}
	c.applyHeaders(req)
	if method == "initialize" {
		// initialize всегда уходит без Mcp-Session-Id (старая сессия могла протухнуть),
		// при этом поле sessionID не очищается — параллельные вызовы не теряют её из виду.
		req.Header.Del("Mcp-Session-Id")
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		if c.isClosed() {
			return nil, c.errf("client closed")
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, c.ctxErr(method, ctxErr)
		}
		return nil, c.errf("%s: %v", method, security.MaskURLSecrets(fmt.Sprint(unwrapURLError(err))))
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		rawBody, _ := io.ReadAll(io.LimitReader(resp.Body, maxHTTPErrBody))
		if allowReinitSignal && resp.StatusCode == http.StatusNotFound && method != "initialize" &&
			!isNotification && c.getSessionID() != "" {
			return nil, errSessionExpired
		}
		// Сначала маскируем весь буфер, потом обрезаем: иначе секрет на границе 500 рун не маскируется.
		excerpt := fsutil.CutRunes(strings.TrimSpace(security.Redact(security.MaskURLs(string(rawBody)))), 500)
		if excerpt != "" {
			return nil, c.errf("%s: http %d from %s: %s", method, resp.StatusCode, c.safeEndpoint, excerpt)
		}
		return nil, c.errf("%s: http %d from %s", method, resp.StatusCode, c.safeEndpoint)
	}
	if isNotification {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxHTTPErrBody))
		return nil, nil
	}
	if method == "initialize" {
		c.setSessionAfterInit(strings.TrimSpace(resp.Header.Get("Mcp-Session-Id")))
	}
	return c.readResponse(ctx, resp, method, wantID)
}

func (c *httpClient) readResponse(ctx context.Context, resp *http.Response, method string, wantID int64) (json.RawMessage, error) {
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ct, "text/event-stream") {
		return c.readSSE(ctx, resp.Body, method, wantID)
	}
	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxHTTPBodyBytes))
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, c.ctxErr(method, ctxErr)
		}
		return nil, c.errf("%s: read body: %v", method, security.MaskURLSecrets(fmt.Sprint(unwrapURLError(err))))
	}
	trimmed := bytes.TrimSpace(bodyBytes)
	if len(trimmed) == 0 {
		return nil, c.errf("%s: empty response body", method)
	}
	var msg rpcMessage
	if err := json.Unmarshal(trimmed, &msg); err != nil {
		return nil, c.errf("%s: invalid json response: %v", method, err)
	}
	if msg.Method != "" || !rpcIDMatches(msg.ID, wantID) {
		return nil, c.errf("%s: unexpected response id", method)
	}
	if msg.Error != nil {
		text := msg.Error.Message
		if text == "" {
			text = fmt.Sprintf("error %d", msg.Error.Code)
		}
		return nil, c.errf("%s", text)
	}
	return msg.Result, nil
}

// rpcIDMatches сравнивает JSON-RPC id ответа (число или строка с числом) с ожидаемым.
func rpcIDMatches(raw json.RawMessage, wantID int64) bool {
	if !idPresent(raw) {
		return false
	}
	s := strings.TrimSpace(string(raw))
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		unq, err := strconv.Unquote(s)
		if err != nil {
			return false
		}
		s = strings.TrimSpace(unq)
	}
	id, err := strconv.ParseInt(s, 10, 64)
	return err == nil && id == wantID
}

// readSSE читает text/event-stream ответ до кадра с нашим id и сразу возвращает его,
// не дожидаясь закрытия потока сервером.
func (c *httpClient) readSSE(ctx context.Context, body io.Reader, method string, wantID int64) (json.RawMessage, error) {
	br := bufio.NewReaderSize(io.LimitReader(body, maxHTTPBodyBytes), 64*1024)
	var dataLines []string
	for {
		if err := ctx.Err(); err != nil {
			return nil, c.ctxErr(method, err)
		}
		line, readErr := br.ReadString('\n')
		if len(line) > 0 {
			line = strings.TrimSuffix(line, "\n")
			line = strings.TrimSuffix(line, "\r")
			switch {
			case line == "":
				if len(dataLines) > 0 {
					payload := strings.Join(dataLines, "\n")
					dataLines = nil
					if res, matched, retErr := c.handleSSEData(payload, wantID); matched {
						return res, retErr
					}
				}
			case strings.HasPrefix(line, ":"):
				// комментарий/keep-alive — игнорируем
			case strings.HasPrefix(line, "data:"):
				val := strings.TrimPrefix(line, "data:")
				if strings.HasPrefix(val, " ") {
					val = val[1:]
				}
				dataLines = append(dataLines, val)
			}
		}
		if readErr != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, c.ctxErr(method, ctxErr)
			}
			if errors.Is(readErr, io.EOF) {
				if len(dataLines) > 0 {
					payload := strings.Join(dataLines, "\n")
					dataLines = nil
					if res, matched, retErr := c.handleSSEData(payload, wantID); matched {
						return res, retErr
					}
				}
				return nil, c.errf("%s: SSE stream ended before response", method)
			}
			return nil, c.errf("%s: read SSE: %v", method, security.MaskURLSecrets(fmt.Sprint(unwrapURLError(readErr))))
		}
	}
}

// handleSSEData разбирает склеенный data-кадр: не-JSON, уведомления/запросы сервера (method)
// и ответы с чужим id пропускаются; совпавший id возвращает результат или JSON-RPC ошибку.
func (c *httpClient) handleSSEData(payload string, wantID int64) (json.RawMessage, bool, error) {
	var msg rpcMessage
	if err := json.Unmarshal([]byte(payload), &msg); err != nil {
		return nil, false, nil
	}
	if msg.Method != "" || !rpcIDMatches(msg.ID, wantID) {
		return nil, false, nil
	}
	if msg.Error != nil {
		text := msg.Error.Message
		if text == "" {
			text = fmt.Sprintf("error %d", msg.Error.Code)
		}
		return nil, true, c.errf("%s", text)
	}
	return msg.Result, true, nil
}

// rpc — универсальный запрос httpClient (совпадает с сигнатурой для listAllTools):
// единственный retry при истёкшей сессии (HTTP 404 при активном Mcp-Session-Id) после одного
// переинициализирования под initMu; параллельные вызовы координируются поколением sessionGen.
func (c *httpClient) rpc(ctx context.Context, method string, params any) (json.RawMessage, error) {
	if c.isClosed() {
		return nil, c.errf("client closed")
	}
	genBefore := c.getSessionGen()
	raw, err := c.doOnce(ctx, method, params, true)
	if !errors.Is(err, errSessionExpired) {
		return raw, err
	}
	c.initMu.Lock()
	if c.isClosed() {
		c.initMu.Unlock()
		return nil, c.errf("client closed")
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		c.initMu.Unlock()
		return nil, c.ctxErr(method, ctxErr)
	}
	if c.getSessionGen() == genBefore {
		// Пока мы ждали initMu, сессию ещё никто не обновил — переинициализируем один раз за всех.
		initCtx, initCancel := context.WithTimeout(ctx, initTimeout)
		stopLife := context.AfterFunc(c.lifeCtx, initCancel)
		initErr := c.initialize(initCtx)
		stopLife()
		initCancel()
		if initErr != nil {
			c.initMu.Unlock()
			if errors.Is(initErr, errTimeout) {
				return nil, c.errf("timeout re-initializing session for %s", method)
			}
			return nil, initErr
		}
	}
	// Ретрай идёт без initMu: медленный повторный запрос не блокирует остальные вызовы;
	// шторм 404 ограничен проверкой sessionGen (реинициализация один раз за поколение).
	c.initMu.Unlock()
	return c.doOnce(ctx, method, params, false)
}

func (c *httpClient) initialize(ctx context.Context) error {
	params := map[string]any{
		"protocolVersion": protocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "ares", "version": c.version},
	}
	if _, err := c.doOnce(ctx, "initialize", params, false); err != nil {
		return err
	}
	if _, err := c.doOnce(ctx, "notifications/initialized", nil, false); err != nil {
		return err
	}
	return nil
}

func (c *httpClient) listTools(ctx context.Context) ([]ToolInfo, error) {
	return listAllTools(ctx, c.rpc, c.errf)
}

// CallTool вызывает tools/call с таймаутом ServerConfig.Timeout (как stdio *Client).
func (c *httpClient) CallTool(ctx context.Context, name string, args map[string]any) (string, bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if args == nil {
		args = map[string]any{}
	}
	if c.isClosed() {
		return "", false, c.errf("client closed")
	}
	callCtx, cancel := context.WithTimeout(ctx, c.timeout)
	// Close() отменяет lifeCtx → cancel() обрывает активный запрос/чтение SSE.
	stopLife := context.AfterFunc(c.lifeCtx, cancel)
	defer func() {
		stopLife()
		cancel()
	}()
	raw, err := c.rpc(callCtx, "tools/call", map[string]any{"name": name, "arguments": args})
	if err != nil {
		if errors.Is(err, errTimeout) || (errors.Is(callCtx.Err(), context.DeadlineExceeded) && !c.isClosed()) {
			return "", false, c.errf("timeout calling %s", name)
		}
		return "", false, err
	}
	return parseCallToolResult(raw, c.errf)
}

// Close идемпотентно закрывает HTTP-клиент: обрывает активные запросы и idle keep-alive соединения.
func (c *httpClient) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	c.mu.Unlock()
	c.lifeCancel()
	c.httpClient.CloseIdleConnections()
	return nil
}

// connectHTTP подключается к streamable HTTP MCP-серверу: initialize → Mcp-Session-Id →
// notifications/initialized → tools/list (в пределах initTimeout).
func connectHTTP(ctx context.Context, opts Options) (mcpConn, []ToolInfo, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	name := strings.TrimSpace(opts.Name)
	if name == "" {
		name = "server"
	}
	version := strings.TrimSpace(opts.Version)
	if version == "" {
		version = "dev"
	}
	endpoint := strings.TrimSpace(opts.Config.URL)
	u, uerr := url.Parse(endpoint)
	if uerr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, nil, redactedError("mcp %s: invalid http url (absolute http/https URL with host required)", name)
	}
	headers := make(map[string]string, len(opts.Config.Headers))
	for k, v := range opts.Config.Headers {
		headers[k] = v
	}
	var transport *http.Transport
	if dt, ok := http.DefaultTransport.(*http.Transport); ok {
		transport = dt.Clone()
	} else {
		transport = &http.Transport{}
	}
	// lifeCtx не привязан к ctx подключения: клиент живёт до Close, как и stdio-процесс.
	lifeCtx, lifeCancel := context.WithCancel(context.Background())
	c := &httpClient{
		name:         name,
		version:      version,
		timeout:      time.Duration(normalizeTimeout(opts.Config.Timeout)) * time.Second,
		endpoint:     endpoint,
		safeEndpoint: security.MaskURLSecrets(endpoint),
		headers:      headers,
		transport:    transport,
		lifeCtx:      lifeCtx,
		lifeCancel:   lifeCancel,
	}
	c.httpClient = &http.Client{Transport: transport, CheckRedirect: c.checkRedirect}

	initCtx, initCancel := context.WithTimeout(ctx, initTimeout)
	stopLife := context.AfterFunc(c.lifeCtx, initCancel)
	initErr := c.initialize(initCtx)
	var infos []ToolInfo
	if initErr == nil {
		infos, initErr = c.listTools(initCtx)
	}
	stopLife()
	initCancel()
	if initErr != nil {
		_ = c.Close()
		return nil, nil, initErr
	}
	return c, infos, nil
}
