package builtin

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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

	// ровно 10 редиректов разрешены, 11-й — ошибка
	chain := func(redirects int) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/r/"))
			if n < redirects {
				http.Redirect(w, r, fmt.Sprintf("/r/%d", n+1), http.StatusFound)
				return
			}
			_, _ = w.Write([]byte(fmt.Sprintf("final after %d redirects", redirects)))
		}))
	}
	ten := chain(10)
	defer ten.Close()
	out, err = WebFetchTool().Execute(context.Background(), map[string]any{"url": ten.URL + "/r/0"}, tools.ToolContext{})
	if err != nil || !strings.Contains(out, "final after 10 redirects") {
		t.Errorf("10 редиректов должны быть разрешены: %q, %v", out, err)
	}
	eleven := chain(11)
	defer eleven.Close()
	if _, err := WebFetchTool().Execute(context.Background(), map[string]any{"url": eleven.URL + "/r/0"}, tools.ToolContext{}); err == nil || !strings.Contains(err.Error(), "too many redirects") {
		t.Errorf("11-й редирект должен отклоняться: %v", err)
	}
}

func TestWebFetchMasksUserInfoInErrors(t *testing.T) {
	t.Parallel()
	tool := WebFetchTool()
	// недопустимая схема с userinfo
	_, err := tool.Execute(context.Background(), map[string]any{"url": "ftp://user:secretpass@host/x"}, tools.ToolContext{})
	if err == nil {
		t.Fatal("ftp должен быть отклонён")
	}
	if strings.Contains(err.Error(), "secretpass") || strings.Contains(err.Error(), "user:") {
		t.Errorf("userinfo утёк в ошибку недопустимой схемы: %v", err)
	}
	if !strings.Contains(err.Error(), "ftp://***@host/x") {
		t.Errorf("ожидался замаскированный URL: %v", err)
	}
	// нестандартные формы URL: без схемы, с пустым host, без схемы вовсе;
	// username-only токен при лишнем/недостающем слэше после схемы
	for bad, want := range map[string]string{
		"://user:secretpass@host/x":      "://***@host/x",
		"http:///user:secretpass@host/x": "http:///***@host/x",
		"user:secretpass@host/x":         "***@host/x",
		"http:///tokensecret@host/x":     "http:///***@host/x",
		"http:/tokensecret@host/x":       "http:/***@host/x",
		"ftp:///tokensecret@host/x":      "ftp:///***@host/x",
	} {
		_, err := tool.Execute(context.Background(), map[string]any{"url": bad}, tools.ToolContext{})
		if err == nil {
			t.Fatalf("url %q должен быть отклонён", bad)
		}
		if strings.Contains(err.Error(), "secretpass") || strings.Contains(err.Error(), "tokensecret") || strings.Contains(err.Error(), "user:") {
			t.Errorf("credentials утекли в ошибку для %q: %v", bad, err)
		}
		if !strings.Contains(err.Error(), want) {
			t.Errorf("для %q ожидался замаскированный URL %q: %v", bad, want, err)
		}
	}
	// ошибка соединения с токеном в username (Go маскирует только пароль — нужен весь userinfo)
	_, err = tool.Execute(context.Background(), map[string]any{"url": "http://token123@127.0.0.1:1/x"}, tools.ToolContext{})
	if err == nil {
		t.Fatal("ожидалась ошибка соединения")
	}
	if strings.Contains(err.Error(), "token123") {
		t.Errorf("username-токен утёк в ошибку соединения: %v", err)
	}
	if !strings.Contains(err.Error(), "http://***@127.0.0.1:1/x") {
		t.Errorf("ожидался замаскированный URL в ошибке: %v", err)
	}
}

func TestWebFetchMasksQueryValuesInErrors(t *testing.T) {
	t.Parallel()
	tool := WebFetchTool()
	// сетевая ошибка: значения query-параметров не должны попадать в текст ошибки
	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	deadURL := dead.URL
	dead.Close()
	_, err := tool.Execute(context.Background(), map[string]any{"url": deadURL + "/x?token=querysecret123&api_key=querysecret456"}, tools.ToolContext{})
	if err == nil {
		t.Fatal("ожидалась ошибка соединения")
	}
	if strings.Contains(err.Error(), "querysecret123") || strings.Contains(err.Error(), "querysecret456") {
		t.Errorf("query-секреты утекли в ошибку: %v", err)
	}
	if !strings.Contains(err.Error(), "token=***") {
		t.Errorf("ожидалось замаскированное значение query: %v", err)
	}
	// недопустимая схема с query-секретом
	_, err = tool.Execute(context.Background(), map[string]any{"url": "ftp://host/x?token=querysecret123"}, tools.ToolContext{})
	if err == nil {
		t.Fatal("ftp должен быть отклонён")
	}
	if strings.Contains(err.Error(), "querysecret123") {
		t.Errorf("query-секрет утёк в ошибку схемы: %v", err)
	}
	// в самом запросе query остаётся сырым (маскируется только вывод ошибок)
	var gotToken string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotToken = r.URL.Query().Get("token")
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	if _, err := tool.Execute(context.Background(), map[string]any{"url": srv.URL + "/x?token=querysecret123"}, tools.ToolContext{}); err != nil {
		t.Fatalf("запрос с query: %v", err)
	}
	if gotToken != "querysecret123" {
		t.Errorf("query-параметр изменён в запросе: %q", gotToken)
	}
}
