package builtin

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ares/internal/tools"
)

func TestWebFetchSuccessAndRedact(t *testing.T) {
	t.Setenv("AI_API_KEY", "sk-webfetch-secret-123")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("метод = %s, want GET", r.Method)
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = fmt.Fprintf(w, "hello page token=%s", "sk-webfetch-secret-123")
	}))
	defer srv.Close()

	out, err := WebFetchTool().Execute(context.Background(), map[string]any{"url": srv.URL}, tools.ToolContext{})
	if err != nil {
		t.Fatalf("web_fetch: %v", err)
	}
	if !strings.Contains(out, "status: 200") || !strings.Contains(out, "content-type: text/plain") || !strings.Contains(out, "hello page") {
		t.Errorf("вывод = %q", out)
	}
	if strings.Contains(out, "sk-webfetch-secret-123") || !strings.Contains(out, "token=***") {
		t.Errorf("секрет не замаскирован: %q", out)
	}
}

func TestWebFetchTruncation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("я", 100)))
	}))
	defer srv.Close()

	out, err := WebFetchTool().Execute(context.Background(), map[string]any{"url": srv.URL, "max_chars": 10.0}, tools.ToolContext{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "text: truncated to 10 chars") {
		t.Errorf("нет пометки об усечении: %q", out)
	}
	body := out[strings.Index(out, "\n\n")+2:]
	if len([]rune(body)) != 10 {
		t.Errorf("текст не усечён до 10 рун: %d", len([]rune(body)))
	}

	// большой ответ (~2 МБ) режется по байтам
	big := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("a", webFetchMaxBytes+5000)))
	}))
	defer big.Close()
	out, err = WebFetchTool().Execute(context.Background(), map[string]any{"url": big.URL, "max_chars": 100.0}, tools.ToolContext{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, fmt.Sprintf("body: truncated to %d bytes", webFetchMaxBytes)) {
		t.Errorf("нет пометки об усечении тела по байтам: %q", out[:200])
	}
}

func TestWebFetchValidationAndErrors(t *testing.T) {
	tool := WebFetchTool()
	for _, bad := range []string{"", "file:///etc/passwd", "ftp://example.com/x", "javascript:alert(1)", "not a url"} {
		if _, err := tool.Execute(context.Background(), map[string]any{"url": bad}, tools.ToolContext{}); err == nil {
			t.Errorf("url %q должен быть отклонён", bad)
		}
	}
	// ошибка соединения
	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	deadURL := dead.URL
	dead.Close()
	if _, err := tool.Execute(context.Background(), map[string]any{"url": deadURL}, tools.ToolContext{}); err == nil || !strings.Contains(err.Error(), "web_fetch") {
		t.Errorf("ошибка соединения: %v", err)
	}

	// таймаут (через контекст с коротким дедлайном)
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer slow.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	begin := time.Now()
	_, err := tool.Execute(ctx, map[string]any{"url": slow.URL}, tools.ToolContext{})
	if err == nil || !strings.Contains(err.Error(), "timeout") {
		t.Errorf("таймаут: %v", err)
	}
	if time.Since(begin) > 2*time.Second {
		t.Errorf("таймаут сработал слишком поздно: %v", time.Since(begin))
	}
}

func TestWebFetchRedirects(t *testing.T) {
	final := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("final page"))
	}))
	defer final.Close()
	// цепочка из двух редиректов
	hop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, final.URL, http.StatusFound)
	}))
	defer hop.Close()
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, hop.URL, http.StatusMovedPermanently)
	}))
	defer first.Close()
	out, err := WebFetchTool().Execute(context.Background(), map[string]any{"url": first.URL}, tools.ToolContext{})
	if err != nil || !strings.Contains(out, "final page") {
		t.Fatalf("редиректы: %q, %v", out, err)
	}

	// бесконечный редирект → лимит 10
	var loop *httptest.Server
	loop = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, loop.URL+"/next", http.StatusFound)
	}))
	defer loop.Close()
	if _, err := WebFetchTool().Execute(context.Background(), map[string]any{"url": loop.URL}, tools.ToolContext{}); err == nil || !strings.Contains(err.Error(), "too many redirects") {
		t.Errorf("лимит редиректов: %v", err)
	}
}
