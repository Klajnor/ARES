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
	// Первичная настройка: глобальная модель не задана — Connect спрашивает модель.
	env["ARES_MODEL"] = ""
	env["ARES_BASE_URL"] = ""
	t.Setenv("ARES_MODEL", "")
	t.Setenv("ARES_BASE_URL", "")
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
		// Ctrl+D завершает приложение из любого состояния (диалог/меню/основной экран).
		_, _ = pw.Write([]byte("\x04"))
		select {
		case <-codeCh:
		case <-time.After(10 * time.Second):
		}
	})

	// /settings → «Providers» (первый пункт) → «Connect» (первый пункт подменю).
	feed(t, pw, "/settings\r")
	waitOutput(t, tr, "connected 0 of", 3*time.Second)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Connect", 3*time.Second)
	feed(t, pw, "\r")
	waitOutput(t, tr, "— Not connected", 3*time.Second)
	// Фильтр по имени провайдера → единственный пункт → Enter → шаг ключа.
	feed(t, pw, "e2e")
	waitOutput(t, tr, "1/1", 3*time.Second)
	feed(t, pw, "\r")
	waitOutput(t, tr, "API key: Probe E2E", 3*time.Second)
	// Ключ пустой (локальный/без ключа) → Enter; Base URL предзаполнен → Enter.
	feed(t, pw, "\r")
	waitOutput(t, tr, "Base URL", 3*time.Second)
	feed(t, pw, "\r")
	waitOutput(t, tr, "probe-model-1", 3*time.Second)
	// Выбор модели (первый пункт — default/модель провайдера) → фоновая проба.
	feed(t, pw, "\r")
	waitOutput(t, tr, "Checking Probe E2E", 3*time.Second)

	// ВАЖНО: с этого момента никаких клавиш не отправляем — ждём, что главный
	// цикл сам заберёт результат из канала пробы и покажет подтверждение подключения.
	mark := outputMark(tr)
	waitUntil(t, "probe result shown without any key presses", 6*time.Second, func() bool {
		out := tr.out.String()
		if mark < 0 || mark > len(out) {
			return false
		}
		tail := out[mark:]
		return strings.Contains(tail, "Connected and verified") &&
			strings.Contains(tail, "Probe E2E") &&
			strings.Contains(tail, "probe-model-1")
	})
	mu.Lock()
	n := requests
	mu.Unlock()
	if n != 1 {
		t.Errorf("probe server requests = %d, want exactly 1", n)
	}

	// Штатное завершение: Ctrl+D (0x04) выходит из TUI независимо от открытого подменю
	// (handleDialogKey/handleKey) — без хрупкой цепочки Esc/Esc//quit; запас по времени
	// под нагрузкой полного прогона.
	feed(t, pw, "\x04")
	waitExitTimeout(t, codeCh, errOut, 15*time.Second)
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
