package builtin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"

	"ares/internal/i18n"
	"ares/internal/security"
	"ares/internal/tools"
)

const (
	webFetchTimeout         = 20 * time.Second
	webFetchMaxBytes        = 2 * 1024 * 1024
	webFetchDefaultMaxChars = 20000
	webFetchMaxRedirects    = 10
	webFetchDialTimeout     = 10 * time.Second
	webFetchTLSTimeout      = 10 * time.Second
)

// webFetchQueryRe маскирует значения query-параметров в тексте ошибок (?token=secret → ?token=***).
var webFetchQueryRe = regexp.MustCompile(`([?&][^=&\s"']+)=([^&\s"']+)`)

// webFetchBlockedPrefixes — IPv6-префиксы трансляции во встроенный IPv4: NAT64 (RFC 6052/8215),
// IPv4-translated (RFC 6052/6145 SIIT, ::ffff:0:0:0/96; адрес вида ::ffff:0:127.0.0.1) и
// IPv4-mapped (::ffff:0:0/96 — defense-in-depth, обычно снимается Unmap в webFetchAddrFromIP):
// через них можно обратиться к внутреннему IPv4-адресу, поэтому считаются не-публичными.
var webFetchBlockedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("::ffff:0:0:0/96"),
	netip.MustParsePrefix("::ffff:0:0/96"),
}

// Seam-переменные для тестов; в продакшене — настоящий резолвер, настоящий валидатор и настоящий
// dialer. Тесты подменяют их (и только они) через helper'ы, чтобы работать с httptest-серверами
// на loopback, не ослабляя прод-политику: по умолчанию любые не-публичные адреса блокируются.
var (
	webFetchLookupIP = func(ctx context.Context, host string) ([]net.IP, error) {
		return net.DefaultResolver.LookupIP(ctx, "ip", host)
	}
	webFetchBlockedIP   = isBlockedWebFetchIP
	webFetchDialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		return (&net.Dialer{Timeout: webFetchDialTimeout, KeepAlive: 30 * time.Second}).DialContext(ctx, network, addr)
	}
)

// webFetchError маскирует URL/query-секреты/зарегистрированные секреты в тексте ошибки.
func webFetchError(format string, args ...any) error {
	msg := security.MaskURLs(fmt.Sprintf(format, args...))
	msg = webFetchQueryRe.ReplaceAllString(msg, "${1}=***")
	return errors.New(security.Redact(msg))
}

// webFetchBlockedError — ошибка SSRF-политики web_fetch: возвращается модель/пользователю как есть
// (без обёртки "request failed"), чтобы причина отказа читалась однозначно.
type webFetchBlockedError struct{ msg string }

func (e *webFetchBlockedError) Error() string { return e.msg }

// webFetchBlocked собирает ошибку SSRF-политики через webFetchError (маскировка секретов).
func webFetchBlocked(format string, args ...any) error {
	return &webFetchBlockedError{msg: webFetchError(format, args...).Error()}
}

// webFetchAddrFromIP нормализует адрес к netip.Addr: IPv4-mapped (::ffff:a.b.c.d) снимается
// через Unmap, устаревшая IPv4-compatible форма (::a.b.c.d) приводится к встроенному IPv4.
func webFetchAddrFromIP(ip net.IP) (netip.Addr, bool) {
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return netip.Addr{}, false
	}
	if addr.Is4In6() {
		return addr.Unmap(), true
	}
	if !addr.Is4() {
		// ::/96 без ::ffff:-префикса — устаревшая IPv4-compatible запись (::127.0.0.1).
		if b := addr.As16(); b[0]|b[1]|b[2]|b[3]|b[4]|b[5]|b[6]|b[7]|b[8]|b[9]|b[10]|b[11] == 0 {
			if v4, ok := netip.AddrFromSlice(net.IP(b[12:])); ok {
				return v4, true
			}
		}
	}
	return addr, true
}

// isBlockedWebFetchIP сообщает, что адрес НЕ является публичным и web_fetch не должен к нему
// обращаться (SSRF). Блокируются: loopback (127/8, ::1), приватные сети (10/8, 172.16/12,
// 192.168/16, fc00::/7), link-local и cloud metadata (169.254/16, fe80::/10), multicast
// (224/4, ff00::/8), broadcast и зарезервированные (240/4, 255.255.255.255), «this network»
// (0/8, ::), CGNAT (100.64/10), а также IPv4-mapped (::ffff:a.b.c.d), IPv4-compatible,
// IPv4-translated (::ffff:0:0:0/96), NAT64 (64:ff9b::/96, 64:ff9b:1::/48) и 6to4 (2002::/16)
// формы этих адресов.
// Нераспознанный адрес тоже считается заблокированным (fail-closed).
func isBlockedWebFetchIP(ip net.IP) bool {
	addr, ok := webFetchAddrFromIP(ip)
	if !ok {
		return true
	}
	if addr.Is4() {
		b := addr.As4()
		switch {
		case b[0] == 0: // 0.0.0.0/8 «this network»
			return true
		case b[0] == 10: // 10/8 private
			return true
		case b[0] == 127: // 127/8 loopback
			return true
		case b[0] == 100 && b[1] >= 64 && b[1] <= 127: // 100.64/10 CGNAT
			return true
		case b[0] == 169 && b[1] == 254: // 169.254/16 link-local (cloud metadata)
			return true
		case b[0] == 172 && b[1] >= 16 && b[1] <= 31: // 172.16/12 private
			return true
		case b[0] == 192 && b[1] == 168: // 192.168/16 private
			return true
		case b[0] >= 224: // 224/4 multicast + 240/4 reserved, включая 255.255.255.255
			return true
		}
		return false
	}
	// 6to4 (2002::/16) несёт встроенный IPv4 в битах 16..47 — проверяем его отдельно.
	if b := addr.As16(); b[0] == 0x20 && b[1] == 0x02 {
		return isBlockedWebFetchIP(net.IP(b[2:6]))
	}
	for _, p := range webFetchBlockedPrefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return addr.IsUnspecified() || addr.IsLoopback() || addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsMulticast()
}

// resolveWebFetchHost резолвит хост и проверяет КАЖДЫЙ полученный адрес: любой не-публичный
// адрес (или отсутствие адресов) — отказ, чтобы внутренний адрес нельзя было «спрятать»
// в ответе DNS рядом с публичным. Для IP-литерала резолв не требуется.
func resolveWebFetchHost(ctx context.Context, host string) ([]net.IP, error) {
	lang := i18n.Lang()
	blocked := webFetchBlockedIP
	if addr, err := netip.ParseAddr(host); err == nil {
		ip := net.IP(addr.Unmap().AsSlice())
		if blocked(ip) {
			return nil, webFetchBlocked("%s", i18n.T(lang, "webfetch.error.nonPublic", host, ip.String()))
		}
		return []net.IP{ip}, nil
	}
	ips, err := webFetchLookupIP(ctx, host)
	if err != nil {
		return nil, webFetchBlocked("%s", i18n.T(lang, "webfetch.error.resolve", host, err))
	}
	if len(ips) == 0 {
		return nil, webFetchBlocked("%s", i18n.T(lang, "webfetch.error.noAddresses", host))
	}
	for _, ip := range ips {
		if blocked(ip) {
			return nil, webFetchBlocked("%s", i18n.T(lang, "webfetch.error.nonPublic", host, ip.String()))
		}
	}
	return ips, nil
}

// validateWebFetchURL проверяет, что URL не nil, хост непустой и указывает на публичный адрес
// (SSRF-защита). Схему проверяют вызывающие (исходный URL в Execute и CheckRedirect).
func validateWebFetchURL(ctx context.Context, u *url.URL) error {
	if u == nil {
		return webFetchBlocked("%s", i18n.T(i18n.Lang(), "webfetch.error.hostEmpty"))
	}
	host := u.Hostname()
	if host == "" {
		return webFetchBlocked("%s", i18n.T(i18n.Lang(), "webfetch.error.hostEmpty"))
	}
	_, err := resolveWebFetchHost(ctx, host)
	return err
}

// webFetchTransport собирает http.Transport с dial-валидацией адреса: хост резолвится заново
// непосредственно перед соединением, проверяется КАЖДЫЙ полученный адрес, соединение идёт
// напрямую к разрешённому IP-адресу. Это закрывает DNS-rebinding (первая проверка URL видит
// публичный адрес, вторая — внутренний → отказ).
func webFetchTransport() *http.Transport {
	return &http.Transport{
		// Прокси из окружения (HTTP_PROXY/HTTPS_PROXY) намеренно не используются: политика
		// проверяет фактический адрес назначения, а не адрес прокси.
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := resolveWebFetchHost(ctx, host)
			if err != nil {
				return nil, err
			}
			var lastErr error
			for _, ip := range ips {
				conn, err := webFetchDialContext(ctx, network, net.JoinHostPort(ip.String(), port))
				if err == nil {
					return conn, nil
				}
				lastErr = err
			}
			if lastErr == nil {
				lastErr = errors.New("no dialable address")
			}
			return nil, lastErr
		},
		TLSHandshakeTimeout:   webFetchTLSTimeout,
		ResponseHeaderTimeout: webFetchTimeout,
		ExpectContinueTimeout: time.Second,
	}
}

// WebFetchTool возвращает тул web_fetch: HTTP(S) GET с таймаутом, лимитом редиректов, размера
// ответа и SSRF-защитой (только публичные адреса назначения).
func WebFetchTool() tools.Tool {
	return tools.Tool{
		Name:        "web_fetch",
		Description: `Fetch an HTTP(S) URL with GET (timeout 20 s, up to 10 redirects, response body capped at ~2 MB). Returns status, content-type and text truncated to max_chars (default 20000). Secrets are redacted. Only public destination addresses are allowed: loopback, private, link-local/metadata, CGNAT and multicast addresses are refused (also on redirects).`,
		Parameters:  []byte(`{"type":"object","properties":{"url":{"type":"string","description":"HTTP(S) URL to fetch"},"max_chars":{"type":"integer","description":"Maximum characters of text to return (default 20000)"}},"required":["url"]}`),
		Execute: func(ctx context.Context, args map[string]any, _ tools.ToolContext) (string, error) {
			rawURL, _ := tools.StringArg(args, "url")
			rawURL = strings.TrimSpace(rawURL)
			if rawURL == "" {
				return "", errors.New("web_fetch: url is required")
			}
			parsed, err := url.Parse(rawURL)
			if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
				return "", webFetchError("web_fetch: unsupported URL %q (only http/https are allowed)", security.MaskURL(rawURL))
			}
			maxChars := webFetchDefaultMaxChars
			if v, ok := tools.IntArg(args, "max_chars"); ok && v > 0 {
				maxChars = v
			}
			if ctx == nil {
				ctx = context.Background()
			}
			reqCtx, cancel := context.WithTimeout(ctx, webFetchTimeout)
			defer cancel()
			// SSRF-защита: до любого сетевого обращения проверяем, что хост ведёт на публичный адрес.
			if err := validateWebFetchURL(reqCtx, parsed); err != nil {
				return "", err
			}

			transport := webFetchTransport()
			defer transport.CloseIdleConnections()
			client := &http.Client{
				Timeout:   webFetchTimeout,
				Transport: transport,
				CheckRedirect: func(req *http.Request, via []*http.Request) error {
					// via содержит уже выполненные запросы: для N-го редиректа len(via) == N,
					// поэтому ровно 10 редиректов разрешены, 11-й отклоняется.
					if len(via) > webFetchMaxRedirects {
						return fmt.Errorf("too many redirects (max %d)", webFetchMaxRedirects)
					}
					if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
						return fmt.Errorf("redirect to unsupported scheme %q", req.URL.Scheme)
					}
					// Каждый редирект проверяется заново: внутренний адрес нельзя получить
					// через 302 с внешнего хоста.
					return validateWebFetchURL(req.Context(), req.URL)
				},
			}
			req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, parsed.String(), nil)
			if err != nil {
				return "", webFetchError("web_fetch: %v", err)
			}
			req.Header.Set("User-Agent", "ARES/0.1 (web_fetch)")
			resp, err := client.Do(req)
			if err != nil {
				var blocked *webFetchBlockedError
				if errors.As(err, &blocked) {
					return "", blocked
				}
				if errors.Is(reqCtx.Err(), context.DeadlineExceeded) {
					return "", webFetchError("web_fetch: timeout after %s", webFetchTimeout)
				}
				return "", webFetchError("web_fetch: request failed: %v", err)
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(io.LimitReader(resp.Body, webFetchMaxBytes+1))
			if err != nil {
				if errors.Is(reqCtx.Err(), context.DeadlineExceeded) {
					return "", webFetchError("web_fetch: timeout after %s", webFetchTimeout)
				}
				return "", webFetchError("web_fetch: failed to read response body: %v", err)
			}
			bytesTruncated := false
			if len(body) > webFetchMaxBytes {
				body = body[:webFetchMaxBytes]
				bytesTruncated = true
			}
			text := string(body)
			charsTruncated := false
			if runes := []rune(text); len(runes) > maxChars {
				text = string(runes[:maxChars])
				charsTruncated = true
			}

			var b strings.Builder
			fmt.Fprintf(&b, "status: %d %s\n", resp.StatusCode, http.StatusText(resp.StatusCode))
			if contentType := resp.Header.Get("Content-Type"); contentType != "" {
				fmt.Fprintf(&b, "content-type: %s\n", contentType)
			}
			if bytesTruncated {
				fmt.Fprintf(&b, "body: truncated to %d bytes\n", webFetchMaxBytes)
			}
			if charsTruncated {
				fmt.Fprintf(&b, "text: truncated to %d chars\n", maxChars)
			}
			b.WriteString("\n")
			b.WriteString(text)
			return security.Redact(b.String()), nil
		},
	}
}
