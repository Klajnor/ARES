package tui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ares/internal/agent"
	"ares/internal/config"
	"ares/internal/llm"
)

// TestFormatContextLine: формат строки контекста — нули без usage, занято/
// окно/процент, кэш только при >0, процент >100 показывается как есть,
// free не отрицательный, ru/en паритет.
func TestFormatContextLine(t *testing.T) {
	cases := []struct {
		name                string
		lang                string
		used, window, cache int
		want                string
	}{
		{"EN без usage", "en", 0, 128000, 0, "Context: 0 / 128 000 (0%) · free 128 000"},
		{"RU без usage", "ru", 0, 128000, 0, "Контекст: 0 / 128 000 (0%) · свободно 128 000"},
		{"EN с кэшем", "en", 71912, 128000, 71552, "Context: 71 912 / 128 000 (56%) · cache 71 552 · free 56 088"},
		{"RU с кэшем", "ru", 71912, 128000, 71552, "Контекст: 71 912 / 128 000 (56%) · кэш 71 552 · свободно 56 088"},
		{"EN >100%", "en", 200000, 128000, 0, "Context: 200 000 / 128 000 (156%) · free 0"},
		{"нулевое окно — окно по умолчанию", "en", 64000, 0, 0, "Context: 64 000 / 128 000 (50%) · free 64 000"},
		{"ровно в окно", "en", 128000, 128000, 0, "Context: 128 000 / 128 000 (100%) · free 0"},
	}
	for _, tc := range cases {
		if got := formatContextLine(tc.lang, tc.used, tc.window, tc.cache); got != tc.want {
			t.Errorf("%s: %q, ожидалось %q", tc.name, got, tc.want)
		}
	}
}

// TestFormatTokenCount: разделители разрядов пробелом.
func TestFormatTokenCount(t *testing.T) {
	cases := []struct {
		n    int
		want string
	}{
		{0, "0"},
		{999, "999"},
		{1000, "1 000"},
		{71912, "71 912"},
		{128000, "128 000"},
		{1234567, "1 234 567"},
	}
	for _, tc := range cases {
		if got := formatTokenCount(tc.n); got != tc.want {
			t.Errorf("formatTokenCount(%d) = %q, ожидалось %q", tc.n, got, tc.want)
		}
	}
}

// TestContextLineInFrame: в полноэкранном кадре строка контекста видна над
// футером по умолчанию, обновляется по usage-файлу, футер остаётся последней
// строкой; при ARES_STATUS_CONTEXT=off строки нет и раскладка не ломается.
func TestContextLineInFrame(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "pong"})
	if !a.rt.Config.StatusContext {
		t.Fatal("StatusContext должен быть включён по умолчанию")
	}
	a.ensureSession()
	sid := a.sessionID()
	if err := a.rt.Storage.AddUsage(sid, llm.UsageRecord{PromptTokens: 71912, CacheReadInputTokens: 71552}); err != nil {
		t.Fatalf("AddUsage: %v", err)
	}
	a.refreshContextStats()

	tr := a.term.(*memTerminal)
	check := func(on bool) {
		t.Helper()
		for _, h := range []int{7, 8, 10, 24, 30} {
			tr.h = h
			a.sizeInit = false
			a.scr.Resize(100, h)
			a.draw()
			frame := a.scr.prev
			if len(frame) != h {
				t.Fatalf("on=%v h=%d: строк кадра %d", on, h, len(frame))
			}
			for i, ln := range frame {
				if w := StringWidth(ln); w != 100 {
					t.Errorf("on=%v h=%d: строка %d шириной %d", on, h, i, w)
				}
			}
			wantFooter := strings.TrimRight(stripSGR(a.footerLine(newRenderer(a.th, "en", 100), 100)), " ")
			if got := strings.TrimRight(stripSGR(frame[h-1]), " "); got != wantFooter || got == "" {
				t.Errorf("on=%v h=%d: футер не последняя строка: %q, ожидалось %q", on, h, got, wantFooter)
			}
			ctxRow := strings.TrimRight(stripSGR(frame[h-2]), " ")
			if on {
				for _, want := range []string{"Context: 71 912 / 128 000 (56%)", "cache 71 552", "free 56 088"} {
					if !strings.Contains(ctxRow, want) {
						t.Errorf("h=%d: строка контекста %q без %q", h, ctxRow, want)
					}
				}
			} else if strings.Contains(ctxRow, "Context:") {
				t.Errorf("h=%d: строка контекста должна быть скрыта: %q", h, ctxRow)
			}
		}
	}
	check(true)

	// Отключение настройкой применяется на лету.
	a.rt.Config.StatusContext = false
	check(false)
}

// TestContextStatsRefreshOnEventsAndSwitch: счётчик обновляется по событиям
// хода (usage пишется до tool_result/assistant_text/done), переживает
// «перезапуск» (новый fsApp читает usage-файл) и сбрасывается при переключении
// на сессию без usage.
func TestContextStatsRefreshOnEventsAndSwitch(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "pong"})
	a.ensureSession()
	sid := a.sessionID()

	used, cache, window := a.contextStats()
	if used != 0 || cache != 0 || window != config.DefaultContextWindow {
		t.Fatalf("без usage: used=%d cache=%d window=%d", used, cache, window)
	}

	if err := a.rt.Storage.AddUsage(sid, llm.UsageRecord{PromptTokens: 1000, CacheReadInputTokens: 600}); err != nil {
		t.Fatalf("AddUsage: %v", err)
	}
	a.handleEvent(agent.AgentEvent{Type: agent.EventToolResult, Name: "x", Result: "ok"})
	if used, cache, _ := a.contextStats(); used != 1000 || cache != 600 {
		t.Errorf("после tool_result: used=%d cache=%d, ожидалось 1000/600", used, cache)
	}

	if err := a.rt.Storage.AddUsage(sid, llm.UsageRecord{PromptTokens: 2000}); err != nil {
		t.Fatalf("AddUsage: %v", err)
	}
	a.handleEvent(agent.AgentEvent{Type: agent.EventAssistantDelta, Text: "…"})
	if used, _, _ := a.contextStats(); used != 1000 {
		t.Errorf("дельта не должна перечитывать usage: used=%d, ожидалось 1000", used)
	}
	a.handleEvent(agent.AgentEvent{Type: agent.EventAssistantText, Text: "ok"})
	if used, _, _ := a.contextStats(); used != 2000 {
		t.Errorf("после assistant_text: used=%d, ожидалось 2000", used)
	}

	// Перезапуск TUI: новый fsApp на том же хранилище видит usage из файла.
	a2 := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "pong"})
	found, err := a2.rt.Storage.GetSession(sid)
	if err != nil || found == nil {
		t.Fatalf("GetSession(%s): %v", sid, err)
	}
	a2.switchToSession(found, false)
	if used, _, _ := a2.contextStats(); used != 2000 {
		t.Errorf("после перезапуска/переключения: used=%d, ожидалось 2000", used)
	}

	// Сессия без usage: переключение сбрасывает счётчик.
	other, err := a2.rt.Storage.CreateSession("second", a2.rt.Primary, "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	a2.switchToSession(&other, false)
	if used, cache, _ := a2.contextStats(); used != 0 || cache != 0 {
		t.Errorf("сессия без usage: used=%d cache=%d, ожидалось 0/0", used, cache)
	}
}

// newDetectedWindowServer — httptest-провайдер со списком моделей (big-model → 1 000 000).
func newDetectedWindowServer(t *testing.T, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestContextLineUsesDetectedModelWindow: без явного ARES_CONTEXT_WINDOW строка контекста
// берёт закэшированное (без сети) окно модели провайдера: 71 912 / 1 000 000 (7%).
func TestContextLineUsesDetectedModelWindow(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	llm.ResetModelContextCache()
	t.Cleanup(llm.ResetModelContextCache)

	srv := newDetectedWindowServer(t, `{"data":[{"id":"big-model","context_length":1000000}]}`)
	root, _, ws, env := setupTUIEnv(t, "en")
	env["ARES_MODEL"] = "big-model"
	env["ARES_BASE_URL"] = srv.URL
	if w, ok := llm.DetectModelContextWindow(context.Background(), srv.Client(), "openai", srv.URL, "", "big-model", 2*time.Second); !ok || w != 1000000 {
		t.Fatalf("DetectModelContextWindow = (%d,%v), want (1000000,true)", w, ok)
	}

	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "pong"})
	a.ensureSession()
	sid := a.sessionID()
	if err := a.rt.Storage.AddUsage(sid, llm.UsageRecord{PromptTokens: 71912, CacheReadInputTokens: 71552}); err != nil {
		t.Fatalf("AddUsage: %v", err)
	}
	a.refreshContextStats()

	used, cache, window := a.contextStats()
	if used != 71912 || cache != 71552 || window != 1000000 {
		t.Fatalf("contextStats = (%d,%d,%d), want (71912,71552,1000000)", used, cache, window)
	}
	line := formatContextLine("en", used, window, cache)
	want := "Context: 71 912 / 1 000 000 (7%) · cache 71 552 · free 928 088"
	if line != want {
		t.Errorf("contextLine = %q, want %q", line, want)
	}
}

// TestContextStatsDetectedWindowOverridesExplicit: закэшированное окно модели провайдера
// главнее явного ARES_CONTEXT_WINDOW=64000.
func TestContextStatsDetectedWindowOverridesExplicit(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	llm.ResetModelContextCache()
	t.Cleanup(llm.ResetModelContextCache)

	srv := newDetectedWindowServer(t, `{"data":[{"id":"big-model","context_length":1000000}]}`)
	root, _, ws, env := setupTUIEnv(t, "en")
	env["ARES_MODEL"] = "big-model"
	env["ARES_BASE_URL"] = srv.URL
	env["ARES_CONTEXT_WINDOW"] = "64000"
	if w, ok := llm.DetectModelContextWindow(context.Background(), srv.Client(), "openai", srv.URL, "", "big-model", 2*time.Second); !ok || w != 1000000 {
		t.Fatalf("DetectModelContextWindow = (%d,%v)", w, ok)
	}

	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "pong"})
	a.ensureSession()
	if used, cache, window := a.contextStats(); used != 0 || cache != 0 || window != 1000000 {
		t.Errorf("contextStats = (%d,%d,%d), want window 1000000 (provider)", used, cache, window)
	}
}

// TestContextStatsExplicitWindowWithoutCache: без кэша провайдера используется явный
// ARES_CONTEXT_WINDOW=64000.
func TestContextStatsExplicitWindowWithoutCache(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	llm.ResetModelContextCache()
	t.Cleanup(llm.ResetModelContextCache)

	root, _, ws, env := setupTUIEnv(t, "en")
	env["ARES_MODEL"] = "uncached-model"
	env["ARES_CONTEXT_WINDOW"] = "64000"
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "pong"})
	a.ensureSession()
	if _, _, window := a.contextStats(); window != 64000 {
		t.Errorf("без кэша: window=%d, want 64000 (explicit)", window)
	}
}

// TestContextStatsDetectDisabledUsesExplicit: при ARES_MODEL_CONTEXT_DETECT=0 окно модели
// провайдера не используется — берётся Config.ContextWindow (явный 64000).
func TestContextStatsDetectDisabledUsesExplicit(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	llm.ResetModelContextCache()
	t.Cleanup(llm.ResetModelContextCache)

	srv := newDetectedWindowServer(t, `{"data":[{"id":"big-model","context_length":1000000}]}`)
	root, _, ws, env := setupTUIEnv(t, "en")
	env["ARES_MODEL"] = "big-model"
	env["ARES_BASE_URL"] = srv.URL
	env["ARES_CONTEXT_WINDOW"] = "64000"
	env["ARES_MODEL_CONTEXT_DETECT"] = "0"
	if w, ok := llm.DetectModelContextWindow(context.Background(), srv.Client(), "openai", srv.URL, "", "big-model", 2*time.Second); !ok || w != 1000000 {
		t.Fatalf("DetectModelContextWindow = (%d,%v)", w, ok)
	}

	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "pong"})
	a.ensureSession()
	if _, _, window := a.contextStats(); window != 64000 {
		t.Errorf("detect off: window=%d, want 64000 (explicit)", window)
	}
}

// TestContextStatsDetectDisabledUsesModelCatalog: при ARES_MODEL_CONTEXT_DETECT=0 сетевой
// детект отключается, но справочник моделей продолжает работать: без явного
// ARES_CONTEXT_WINDOW для deepseek-flash (https://api.deepseek.com) окно = 1 000 000,
// а не дефолтные 128 000.
func TestContextStatsDetectDisabledUsesModelCatalog(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	llm.ResetModelContextCache()
	t.Cleanup(llm.ResetModelContextCache)

	root, _, ws, env := setupTUIEnv(t, "en")
	env["ARES_PROVIDER"] = "openai"
	env["ARES_BASE_URL"] = "https://api.deepseek.com"
	env["ARES_MODEL"] = "deepseek-flash"
	env["ARES_MODEL_CONTEXT_DETECT"] = "0"
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "pong"})
	if a.rt.Config.ModelContextDetect {
		t.Fatal("ARES_MODEL_CONTEXT_DETECT=0 не применился")
	}
	a.ensureSession()
	if _, _, window := a.contextStats(); window != 1000000 {
		t.Errorf("detect off: window=%d, want 1000000 (справочник моделей)", window)
	}
}

// TestContextStatsCatalogWindowWithoutCache: детект включён, но кэш окна модели пуст —
// окно всё равно берётся из справочника моделей (deepseek-flash → 1 000 000).
func TestContextStatsCatalogWindowWithoutCache(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	llm.ResetModelContextCache()
	t.Cleanup(llm.ResetModelContextCache)

	root, _, ws, env := setupTUIEnv(t, "en")
	env["ARES_PROVIDER"] = "openai"
	env["ARES_BASE_URL"] = "https://api.deepseek.com"
	env["ARES_MODEL"] = "deepseek-flash"
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "pong"})
	if !a.rt.Config.ModelContextDetect {
		t.Fatal("детект окна модели должен быть включён по умолчанию")
	}
	if w, ok := llm.CachedModelContextWindow("openai", "https://api.deepseek.com", "deepseek-flash"); ok {
		t.Fatalf("кэш окна модели должен быть пуст, получено %d", w)
	}
	a.ensureSession()
	if _, _, window := a.contextStats(); window != 1000000 {
		t.Errorf("detect on без кэша: window=%d, want 1000000 (справочник моделей)", window)
	}
}

// TestContextStatsUncachedWindowFallsBackToDefault: без кэша и без explicit — дефолт 128000
// (в т.ч. пока активной сессии нет — nil current).
func TestContextStatsUncachedWindowFallsBackToDefault(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	llm.ResetModelContextCache()
	t.Cleanup(llm.ResetModelContextCache)

	root, _, ws, env := setupTUIEnv(t, "en")
	env["ARES_MODEL"] = "uncached-model"
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "pong"})
	if _, _, window := a.contextStats(); window != config.DefaultContextWindow {
		t.Errorf("без активной сессии: window=%d, want %d", window, config.DefaultContextWindow)
	}
	a.ensureSession()
	if _, _, window := a.contextStats(); window != config.DefaultContextWindow {
		t.Errorf("без кэша: window=%d, want %d", window, config.DefaultContextWindow)
	}
}

// TestContextStatsCacheDoesNotTouchSessionFileOnFrame: окно контекста кэшируется
// в refreshContextStats; кадр (contextStats/contextLine) не читает файл сессии —
// после порчи/удаления JSONL окно и usage остаются прежними.
func TestContextStatsCacheDoesNotTouchSessionFileOnFrame(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	llm.ResetModelContextCache()
	t.Cleanup(llm.ResetModelContextCache)

	srv := newDetectedWindowServer(t, `{"data":[{"id":"big-model","context_length":1000000}]}`)
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	env["ARES_MODEL"] = "big-model"
	env["ARES_BASE_URL"] = srv.URL
	if w, ok := llm.DetectModelContextWindow(context.Background(), srv.Client(), "openai", srv.URL, "", "big-model", 2*time.Second); !ok || w != 1000000 {
		t.Fatalf("DetectModelContextWindow = (%d,%v), want (1000000,true)", w, ok)
	}

	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "pong"})
	a.ensureSession()
	sid := a.sessionID()
	if err := a.rt.Storage.AddUsage(sid, llm.UsageRecord{PromptTokens: 71912, CacheReadInputTokens: 71552}); err != nil {
		t.Fatalf("AddUsage: %v", err)
	}
	a.refreshContextStats()

	path := filepath.Join(dataDir, "sessions", sid+".jsonl")
	if err := os.WriteFile(path, []byte("{broken"), 0o644); err != nil {
		t.Fatalf("corrupt session file: %v", err)
	}
	used, cache, window := a.contextStats()
	if used != 71912 || cache != 71552 || window != 1000000 {
		t.Errorf("contextStats = (%d,%d,%d), want (71912,71552,1000000)", used, cache, window)
	}
	if line := a.contextLine(200); !strings.Contains(line, "71 912 / 1 000 000") {
		t.Errorf("contextLine = %q", line)
	}
	if err := os.Remove(path); err != nil {
		t.Fatalf("remove session file: %v", err)
	}
	if _, _, window := a.contextStats(); window != 1000000 {
		t.Errorf("window after remove = %d, want 1000000", window)
	}
}

// TestContextWindowRefreshOnModelChange: model_change/refresh пересчитывает окно
// в refreshContextStats (кадр до пересчёта читает кэш), recordModelChange
// сбрасывает кэш и обновляет окно.
func TestContextWindowRefreshOnModelChange(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	llm.ResetModelContextCache()
	t.Cleanup(llm.ResetModelContextCache)

	srv := newDetectedWindowServer(t, `{"data":[{"id":"big-model","context_length":1000000},{"id":"small-model","context_length":64000}]}`)
	root, _, ws, env := setupTUIEnv(t, "en")
	env["ARES_MODEL"] = "big-model"
	env["ARES_BASE_URL"] = srv.URL
	for _, m := range []string{"big-model", "small-model"} {
		if _, ok := llm.DetectModelContextWindow(context.Background(), srv.Client(), "openai", srv.URL, "", m, 2*time.Second); !ok {
			t.Fatalf("DetectModelContextWindow(%s) failed", m)
		}
	}

	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "pong"})
	a.ensureSession()
	if _, _, window := a.contextStats(); window != 1000000 {
		t.Fatalf("initial window = %d, want 1000000", window)
	}
	if err := appendModelChangeEntry(a.rt.Storage, a.sessionID(), a.rt.Config.Provider, "small-model", ""); err != nil {
		t.Fatalf("appendModelChangeEntry: %v", err)
	}
	if _, _, window := a.contextStats(); window != 1000000 {
		t.Errorf("frame window before refresh = %d, want cached 1000000", window)
	}
	a.refreshContextStats()
	if _, _, window := a.contextStats(); window != 64000 {
		t.Errorf("window after model_change refresh = %d, want 64000", window)
	}

	a.rt.Roles.Role(string(agent.RoleName(a.rt.Primary))).Model = "big-model"
	a.recordModelChange()
	if _, _, window := a.contextStats(); window != 1000000 {
		t.Errorf("window after recordModelChange = %d, want 1000000", window)
	}
}
