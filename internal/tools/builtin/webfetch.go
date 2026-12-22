package builtin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"ares/internal/security"
	"ares/internal/tools"
)

const (
	webFetchTimeout         = 20 * time.Second
	webFetchMaxBytes        = 2 * 1024 * 1024
	webFetchDefaultMaxChars = 20000
	webFetchMaxRedirects    = 10
)

// webFetchQueryRe маскирует значения query-параметров в тексте ошибок (?token=secret → ?token=***).
var webFetchQueryRe = regexp.MustCompile(`([?&][^=&\s"']+)=([^&\s"']+)`)

// WebFetchTool возвращает тул web_fetch: HTTP(S) GET с таймаутом, лимитом редиректов и размера ответа.
func webFetchError(format string, args ...any) error {
	msg := security.MaskURLs(fmt.Sprintf(format, args...))
	msg = webFetchQueryRe.ReplaceAllString(msg, "${1}=***")
	return errors.New(security.Redact(msg))
}

func WebFetchTool() tools.Tool {
	return tools.Tool{
		Name:        "web_fetch",
		Description: `Fetch an HTTP(S) URL with GET (timeout 20 s, up to 10 redirects, response body capped at ~2 MB). Returns status, content-type and text truncated to max_chars (default 20000). Secrets are redacted.`,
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

			client := &http.Client{
				Timeout: webFetchTimeout,
				CheckRedirect: func(req *http.Request, via []*http.Request) error {
					// via содержит уже выполненные запросы: для N-го редиректа len(via) == N,
					// поэтому ровно 10 редиректов разрешены, 11-й отклоняется.
					if len(via) > webFetchMaxRedirects {
						return fmt.Errorf("too many redirects (max %d)", webFetchMaxRedirects)
					}
					if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
						return fmt.Errorf("redirect to unsupported scheme %q", req.URL.Scheme)
					}
					return nil
				},
			}
			req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, parsed.String(), nil)
			if err != nil {
				return "", webFetchError("web_fetch: %v", err)
			}
			req.Header.Set("User-Agent", "ARES/0.1 (web_fetch)")
			resp, err := client.Do(req)
			if err != nil {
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
