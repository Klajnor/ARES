package tui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestProviderProbeResultAppearsWithoutKeysInFullscreen: настоящий главный цикл
// runFullscreen. После выбора модели в диалоге ожидания пробы НИ ОДНА клавиша не
// нажимается; результат обязан появиться сам на тике тикера (раньше idle-ветка
// уходила в continue до pollProviderProbe, и результат висел в канале).
func TestProviderProbeResultAppearsWithoutKeysInFullscreen(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	const probeDelay = 150 * time.Millisecond
	var mu sync.Mutex
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.Copy(io.Discard, r.Body)
		mu.Lock()
		requests++
		mu.Unlock()
		select {
		case <-time.After(probeDelay):
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}]}`)
	}))
	defer srv.Close()
	writeTUImodelsJSON(t, env["ARES_HOME"], `{"providers": {
		"probe-e2e": {"name": "Probe E2E", "api": "openai", "baseUrl": `+jsonQuoteTUI(srv.URL)+`, "defaultModel": "probe-model-1",
			"models": [{"id": "probe-model-1", "context": 4096}]}
	}}`)
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 100, 40, &fakeLLM{reply: "x"})
	exited := false
	t.Cleanup(func() {
		if exited {
			return
		}
		_, _ = pw.Write([]byte("\x1b"))
		time.Sleep(10 * time.Millisecond)
		_, _ = pw.Write([]byte("/quit\r"))
		select {
		case <-codeCh:
		case <-time.After(2 * time.Second):
		}
	})

	// /settings → «Providers» (второй пункт: Down, Enter).
	feed(t, pw, "/settings\r")
	waitOutput(t, tr, "Provider connection", 3*time.Second)
	feed(t, pw, "\x1b[B")
	feed(t, pw, "\r")
	waitOutput(t, tr, "Providers", 3*time.Second)
	// Фильтр по имени провайдера → единственный пункт → Enter.
	feed(t, pw, "e2e")
	waitOutput(t, tr, "1/1", 3*time.Second)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Provider: Probe E2E", 3*time.Second)
	// Действия провайдера: «Connect / change key» (первый), «Check connection:» (второй).
	feed(t, pw, "\x1b[B")
	feed(t, pw, "\r")
	waitOutput(t, tr, "Check model: Probe E2E", 3*time.Second)
	// Выбор модели (первый пункт — default/модель провайдера).
	feed(t, pw, "\r")
	waitOutput(t, tr, "Checking Probe E2E", 3*time.Second)

	// ВАЖНО: с этого момента никаких клавиш не отправляем — ждём, что главный
	// цикл сам заберёт результат из канала пробы и перерисует кадр с openInfo.
	mark := outputMark(tr)
	waitUntil(t, "probe result shown without any key presses", 6*time.Second, func() bool {
		out := tr.out.String()
		if mark < 0 || mark > len(out) {
			return false
		}
		tail := out[mark:]
		return strings.Contains(tail, "Provider check: Probe E2E") &&
			strings.Contains(tail, "Connection OK") &&
			strings.Contains(tail, "Model: probe-model-1") &&
			strings.Contains(tail, "Latency:") &&
			strings.Contains(tail, "ms")
	})
	mu.Lock()
	n := requests
	mu.Unlock()
	if n != 1 {
		t.Errorf("probe server requests = %d, want exactly 1", n)
	}

	// Штатное завершение: Esc закрывает окно результата, /quit выходит из TUI.
	feedEsc(t, pw)
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
	exited = true
}

// TestOpenCodeImportPreviewReadableAtWidth100: строки превью импорта содержат
// имена провайдеров/заголовков и суть предупреждений в видимой части диалога
// на ширине 100 колонок (раньше длинный Desc обрезался, имя заголовка терялось).
func TestOpenCodeImportPreviewReadableAtWidth100(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	a, _ := newMenuApp(t)
	const (
		googSecret   = "literal-goog-secret-444"
		proxySecret  = "secret-555"
		cookieSecret = "session=secret-666"
		tokenSecret  = "tok-secret-777"
		lowerSecret  = "lower-secret-888"
	)
	ocPath := filepath.Join(t.TempDir(), "opencode.json")
	content := `{"provider": {
		"alpha-prov": {
			"name": "Alpha Import", "options": {"baseURL": "https://alpha.example/v1",
				"headers": {"X-Goog-Api-Key": "` + googSecret + `"}},
			"models": {"a1": {}, "a2": {}}
		},
		"beta-prov": {
			"name": "Beta Import", "options": {"baseURL": "https://beta.example/v1",
				"headers": {"proxy-authorization": "Basic ` + proxySecret + `"}},
			"models": {"b1": {}}
		},
		"gamma-prov": {
			"name": "Gamma Import", "options": {"baseURL": "https://gamma.example/v1",
				"headers": {"Cookie": "` + cookieSecret + `", "X-Auth-Token": "` + tokenSecret + `", "authorization": "Basic ` + lowerSecret + `"}},
			"models": {"g1": {}}
		},
		"disabled-prov": {"disabled": true, "options": {"baseURL": "https://disabled.example/v1"}, "models": {"d1": {}}}
	}}`
	if err := os.WriteFile(ocPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	plan, err := a.rt.PreviewOpenCodeImport(ocPath)
	if err != nil {
		t.Fatalf("PreviewOpenCodeImport: %v", err)
	}
	a.openOpenCodeImportPreview(plan, func() {})
	d := openSelectDialog(t, a)
	lines := d.Render(100)
	for i, ln := range lines {
		lines[i] = stripSGR(ln)
	}
	rendered := strings.Join(lines, "\n")
	for _, want := range []string{
		"Import", "Providers:", "Warnings:",
		"Alpha Import", "Beta Import", "Gamma Import",
		"X-Goog-Api-Key", "proxy-authorization", "Cookie", "X-Auth-Token",
		"literal header secret skipped",
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("rendered preview missing %q:\n%s", want, rendered)
		}
	}
	for _, secret := range []string{googSecret, proxySecret, cookieSecret, tokenSecret, lowerSecret} {
		if strings.Contains(rendered, secret) {
			t.Errorf("rendered preview leaks secret %q:\n%s", secret, rendered)
		}
	}
}
