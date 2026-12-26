package tui

import (
	"strings"
	"testing"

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
