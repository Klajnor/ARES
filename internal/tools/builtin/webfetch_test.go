package builtin

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ares/internal/tools"
)

// allowLoopbackWebFetch разрешает loopback (127.0.0.0/8) для тестовых httptest-серверов,
// сохраняя блокировку всех остальных не-публичных адресов. Подмена глобального seam-валидатора
// несовместима с t.Parallel, поэтому тесты с этим helper НЕ объявляют t.Parallel().
func allowLoopbackWebFetch(t *testing.T) {
	t.Helper()
	prev := webFetchBlockedIP
	webFetchBlockedIP = func(ip net.IP) bool {
		if v4 := ip.To4(); v4 != nil && v4.IsLoopback() {
			return false
		}
		return prev(ip)
	}
	t.Cleanup(func() { webFetchBlockedIP = prev })
}

// stubWebFetchLookup подменяет резолвер хоста на время теста (без t.Parallel).
func stubWebFetchLookup(t *testing.T, fn func(ctx context.Context, host string) ([]net.IP, error)) {
	t.Helper()
	prev := webFetchLookupIP
	webFetchLookupIP = fn
	t.Cleanup(func() { webFetchLookupIP = prev })
}

// stubWebFetchDial подменяет dial на время теста (без t.Parallel).
func stubWebFetchDial(t *testing.T, fn func(ctx context.Context, network, addr string) (net.Conn, error)) {
	t.Helper()
	prev := webFetchDialContext
	webFetchDialContext = fn
	t.Cleanup(func() { webFetchDialContext = prev })
}

// recordWebFetchDial подменяет dial, записывая адреса, к которым реально шло соединение,
// и соединяясь с настоящим адресом httptest-сервера.
func recordWebFetchDial(t *testing.T, realAddr string) func() []string {
	t.Helper()
	var mu sync.Mutex
	var dialed []string
	dl := &net.Dialer{Timeout: 5 * time.Second}
	stubWebFetchDial(t, func(ctx context.Context, network, addr string) (net.Conn, error) {
		mu.Lock()
		dialed = append(dialed, addr)
		mu.Unlock()
		return dl.DialContext(ctx, network, realAddr)
	})
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), dialed...)
	}
}

func TestWebFetchSuccessAndRedact(t *testing.T) {
	t.Setenv("AI_API_KEY", "sk-webfetch-secret-123")
	allowLoopbackWebFetch(t)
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
	allowLoopbackWebFetch(t)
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
	allowLoopbackWebFetch(t)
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
	allowLoopbackWebFetch(t)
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

// TestWebFetchRejectsUnsupportedSchemeRedirect: CheckRedirect по-прежнему отклоняет
// редирект на неподдерживаемую схему (единственная оставшаяся проверка схемы после
// удаления мёртвой из validateWebFetchURL).
func TestWebFetchRejectsUnsupportedSchemeRedirect(t *testing.T) {
	allowLoopbackWebFetch(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "ftp://example.com/x", http.StatusFound)
	}))
	defer srv.Close()
	_, err := WebFetchTool().Execute(context.Background(), map[string]any{"url": srv.URL}, tools.ToolContext{})
	if err == nil {
		t.Fatal("редирект на ftp должен отклоняться")
	}
	if !strings.Contains(err.Error(), "unsupported scheme") {
		t.Errorf("ожидалось 'unsupported scheme': %v", err)
	}
}

func TestWebFetchMasksUserInfoInErrors(t *testing.T) {
	allowLoopbackWebFetch(t)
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
	allowLoopbackWebFetch(t)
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

// TestWebFetchBlockedMessageLocalized — текст отказа локализован (en/ru паритет каталога).
func TestWebFetchBlockedMessageLocalized(t *testing.T) {
	tool := WebFetchTool()
	for lang, want := range map[string]string{"en": "is not public", "ru": "не является публичным"} {
		t.Setenv("ARES_LANG", lang)
		_, err := tool.Execute(context.Background(), map[string]any{"url": "http://127.0.0.1:5887/api/sessions"}, tools.ToolContext{})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ARES_LANG=%s: ожидалось %q в ошибке: %v", lang, want, err)
		}
	}
}

// TestIsBlockedWebFetchIP — табличный тест настоящего валидатора (без seam-подмен).
func TestIsBlockedWebFetchIP(t *testing.T) {
	blocked := []string{
		"127.0.0.1", "127.1.2.3", "::1", // loopback
		"10.0.0.1", "172.16.0.1", "172.31.255.255", "192.168.1.1", // private (RFC 1918)
		"169.254.169.254", "fe80::1", // link-local / cloud metadata
		"fc00::1", "fd12::1", // unique local (fc00::/7)
		"0.0.0.0", "::", "0.1.2.3", // unspecified / «this network» 0/8
		"100.64.0.1", "100.127.255.255", // CGNAT 100.64/10
		"224.0.0.1", "ff02::1", "255.255.255.255", // multicast / broadcast
		"::ffff:127.0.0.1", "::ffff:10.0.0.1", "::ffff:169.254.169.254", // IPv4-mapped IPv6
		"::127.0.0.1", "::10.0.0.1", // IPv4-compatible (устаревшая форма)
		"2002:7f00:1::1", "2002:a00:1::1", // 6to4 со встроенным 127.0.0.1 / 10.0.0.1
		"64:ff9b::7f00:1", "64:ff9b::a00:1", // NAT64 со встроенным 127.0.0.1 / 10.0.0.1
		// IPv4-translated (RFC 6052/6145 SIIT, ::ffff:0:0:0/96): весь префикс не публичный
		"::ffff:0:127.0.0.1", "::ffff:0:10.0.0.1", "::ffff:0:169.254.169.254", "::ffff:0:8.8.8.8",
	}
	for _, s := range blocked {
		ip := net.ParseIP(s)
		if ip == nil {
			t.Fatalf("не разобран IP %q", s)
		}
		if !isBlockedWebFetchIP(ip) {
			t.Errorf("%s должен быть заблокирован", s)
		}
	}
	allowed := []string{
		"8.8.8.8", "1.1.1.1", "93.184.216.34", "2606:4700:4700::1111",
		"172.32.0.1",     // вне 172.16/12
		"100.128.0.1",    // вне CGNAT 100.64/10
		"172.15.255.255", // перед 172.16/12
	}
	for _, s := range allowed {
		ip := net.ParseIP(s)
		if ip == nil {
			t.Fatalf("не разобран IP %q", s)
		}
		if isBlockedWebFetchIP(ip) {
			t.Errorf("%s должен быть разрешён", s)
		}
	}
	// нераспознанный/пустой адрес — отказ (fail-closed)
	if !isBlockedWebFetchIP(nil) || !isBlockedWebFetchIP(net.IP{1, 2, 3}) {
		t.Error("невалидный адрес должен считаться заблокированным")
	}
}

// TestWebFetchBlocksNonPublicTargets — реальный валидатор без seam: SSRF-цели отклоняются,
// запрос на loopback-сервер (локальный web-UI АРЭС) не уходит вовсе.
func TestWebFetchBlocksNonPublicTargets(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	tool := WebFetchTool()
	ctx := context.Background()

	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`{"sessions":["secret-history"]}`))
	}))
	defer srv.Close()
	_, err := tool.Execute(ctx, map[string]any{"url": srv.URL + "/api/sessions"}, tools.ToolContext{})
	if err == nil {
		t.Fatal("запрос к loopback обязан быть отклонён")
	}
	if !strings.Contains(err.Error(), "not public") {
		t.Errorf("ожидалось сообщение о не-публичном адресе: %v", err)
	}
	if n := hits.Load(); n != 0 {
		t.Errorf("на loopback-сервер ушло %d запросов, ожидалось 0", n)
	}

	for _, raw := range []string{
		"http://127.0.0.1:5887/api/sessions",
		"http://127.1.2.3/",
		"http://[::1]:5887/",
		"http://169.254.169.254/latest/meta-data/",
		"http://10.0.0.1/",
		"http://192.168.1.1/",
		"http://[::ffff:127.0.0.1]:5887/",
		"http://[::ffff:0:127.0.0.1]:5887/", // IPv4-translated
	} {
		_, err := tool.Execute(ctx, map[string]any{"url": raw}, tools.ToolContext{})
		if err == nil {
			t.Errorf("url %q должен быть отклонён", raw)
			continue
		}
		if !strings.Contains(err.Error(), "not public") {
			t.Errorf("url %q: ожидалось сообщение о не-публичном адресе: %v", raw, err)
		}
	}

	// userinfo не должен утекать в текст отказа
	_, err = tool.Execute(ctx, map[string]any{"url": "http://user:secretpass@127.0.0.1/api/sessions"}, tools.ToolContext{})
	if err == nil {
		t.Fatal("url с userinfo на loopback должен быть отклонён")
	}
	if strings.Contains(err.Error(), "secretpass") || strings.Contains(err.Error(), "user:") {
		t.Errorf("userinfo утёк в ошибку: %v", err)
	}

	// localhost резолвится в loopback (или не резолвится вовсе) — в любом случае отказ
	if _, err := tool.Execute(ctx, map[string]any{"url": "http://localhost:5887/"}, tools.ToolContext{}); err == nil {
		t.Error("http://localhost:5887/ должен быть отклонён")
	}
}

// TestWebFetchBlocksHostnameResolvingToNonPublicIP — любой не-публичный адрес в ответе DNS
// (даже рядом с публичным) и ошибки резолва отклоняют запрос.
func TestWebFetchBlocksHostnameResolvingToNonPublicIP(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	tool := WebFetchTool()
	ctx := context.Background()
	var mu sync.Mutex
	var dialed []string
	stubWebFetchDial(t, func(ctx context.Context, network, addr string) (net.Conn, error) {
		mu.Lock()
		dialed = append(dialed, addr)
		mu.Unlock()
		return nil, errors.New("dial must not happen")
	})
	stubWebFetchLookup(t, func(ctx context.Context, host string) ([]net.IP, error) {
		switch host {
		case "mixed.example.test":
			return []net.IP{net.ParseIP("8.8.8.8"), net.ParseIP("10.0.0.1")}, nil
		case "metadata.example.test":
			return []net.IP{net.ParseIP("169.254.169.254")}, nil
		case "empty.example.test":
			return nil, nil
		case "broken.example.test":
			return nil, errors.New("no such host")
		}
		return nil, fmt.Errorf("unexpected host %q", host)
	})

	_, err := tool.Execute(ctx, map[string]any{"url": "http://mixed.example.test/x"}, tools.ToolContext{})
	if err == nil || !strings.Contains(err.Error(), "not public") || !strings.Contains(err.Error(), "10.0.0.1") {
		t.Errorf("смешанный ответ DNS должен отклоняться (10.0.0.1): %v", err)
	}
	_, err = tool.Execute(ctx, map[string]any{"url": "http://metadata.example.test/x"}, tools.ToolContext{})
	if err == nil || !strings.Contains(err.Error(), "not public") {
		t.Errorf("metadata-имя должно отклоняться: %v", err)
	}
	_, err = tool.Execute(ctx, map[string]any{"url": "http://empty.example.test/x"}, tools.ToolContext{})
	if err == nil || !strings.Contains(err.Error(), "no IP addresses") {
		t.Errorf("пустой ответ DNS должен отклоняться: %v", err)
	}
	_, err = tool.Execute(ctx, map[string]any{"url": "http://broken.example.test/x"}, tools.ToolContext{})
	if err == nil || !strings.Contains(err.Error(), "cannot resolve host") {
		t.Errorf("ошибка резолва должна отклоняться: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(dialed) != 0 {
		t.Errorf("соединений быть не должно: %v", dialed)
	}
}

// TestWebFetchBlocksRedirectToNonPublicAddress — 302 с разрешённого хоста на metadata-адрес
// отклоняется, соединение с приватным адресом не устанавливается.
func TestWebFetchBlocksRedirectToNonPublicAddress(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	allowLoopbackWebFetch(t)
	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
	}))
	defer redir.Close()
	u, err := url.Parse(redir.URL)
	if err != nil {
		t.Fatal(err)
	}
	dialed := recordWebFetchDial(t, u.Host)

	_, err = WebFetchTool().Execute(context.Background(), map[string]any{"url": redir.URL + "/go"}, tools.ToolContext{})
	if err == nil {
		t.Fatal("редирект на metadata-адрес должен быть отклонён")
	}
	if !strings.Contains(err.Error(), "not public") {
		t.Errorf("ожидалось сообщение о не-публичном адресе: %v", err)
	}
	got := dialed()
	if len(got) == 0 {
		t.Error("начальный запрос к тестовому серверу не выполнялся")
	}
	for _, addr := range got {
		if !strings.HasPrefix(addr, u.Host) {
			t.Errorf("соединение с заблокированным адресом всё же произошло: %q", addr)
		}
		if strings.Contains(addr, "169.254.169.254") {
			t.Errorf("редирект на metadata-адрес был выполнен: %q", addr)
		}
	}
}

// TestWebFetchPublicHostViaSeams — публичный хост разрешается (реальный валидатор), соединение
// идёт на проверенный IP-литерал (в тесте — через подменённый dial на локальный сервер).
func TestWebFetchPublicHostViaSeams(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "public.example.test" {
			t.Errorf("Host = %q, want public.example.test", r.Host)
		}
		_, _ = w.Write([]byte("public page"))
	}))
	defer srv.Close()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	stubWebFetchLookup(t, func(ctx context.Context, host string) ([]net.IP, error) {
		if host != "public.example.test" {
			return nil, fmt.Errorf("unexpected host %q", host)
		}
		return []net.IP{net.ParseIP("93.184.216.34")}, nil
	})
	dialed := recordWebFetchDial(t, u.Host)

	out, err := WebFetchTool().Execute(context.Background(), map[string]any{"url": "http://public.example.test/"}, tools.ToolContext{})
	if err != nil {
		t.Fatalf("публичный хост должен быть разрешён: %v", err)
	}
	if !strings.Contains(out, "status: 200") || !strings.Contains(out, "public page") {
		t.Errorf("вывод = %q", out)
	}
	got := dialed()
	if len(got) == 0 || got[0] != "93.184.216.34:80" {
		t.Errorf("соединение должно идти на проверенный IP-литерал 93.184.216.34:80, получено %v", got)
	}
}

// TestWebFetchBlocksDNSRebindingAtDial — первая проверка URL видит публичный адрес, а повторный
// резолв на этапе dial (подмена DNS) — приватный: соединение не устанавливается.
func TestWebFetchBlocksDNSRebindingAtDial(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	var calls atomic.Int64
	stubWebFetchLookup(t, func(ctx context.Context, host string) ([]net.IP, error) {
		if calls.Add(1) == 1 {
			return []net.IP{net.ParseIP("93.184.216.34")}, nil
		}
		return []net.IP{net.ParseIP("10.0.0.7")}, nil
	})
	var mu sync.Mutex
	var dialed []string
	stubWebFetchDial(t, func(ctx context.Context, network, addr string) (net.Conn, error) {
		mu.Lock()
		dialed = append(dialed, addr)
		mu.Unlock()
		return nil, errors.New("dial must not happen")
	})

	_, err := WebFetchTool().Execute(context.Background(), map[string]any{"url": "http://rebind.example.test/"}, tools.ToolContext{})
	if err == nil {
		t.Fatal("DNS-rebinding на приватный адрес должен быть отклонён")
	}
	if !strings.Contains(err.Error(), "not public") || !strings.Contains(err.Error(), "10.0.0.7") {
		t.Errorf("ожидалось сообщение о не-публичном адресе 10.0.0.7: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(dialed) != 0 {
		t.Errorf("соединение с подменённым адресом произошло: %v", dialed)
	}
}
