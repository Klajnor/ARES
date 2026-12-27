package tui

import (
	"strings"
	"testing"

	"ares/internal/i18n"
	"ares/internal/llm"
	"ares/internal/storage"
	"ares/internal/term"
)

func detailTestStats() *storage.UsageStats {
	return &storage.UsageStats{
		SessionID: "sess-detail",
		Sessions:  2,
		Models:    []string{"gpt-x", "claude-y"},
		ByModel: map[string]*storage.UsageAggregate{
			"gpt-x":    {Calls: 2, PromptTokens: 1000, CompletionTokens: 200, ReasoningTokens: 50, TotalTokens: 1200, CacheReadTokens: 300, CacheCreationTokens: 100, CostUSD: 0.0123, DurationMs: 2500},
			"claude-y": {Calls: 1, PromptTokens: 400, CompletionTokens: 100, TotalTokens: 500, CacheReadTokens: 50, DurationMs: 500},
		},
		Totals: storage.UsageAggregate{Calls: 3, PromptTokens: 1400, CompletionTokens: 300, ReasoningTokens: 50, TotalTokens: 1700, CacheReadTokens: 350, CacheCreationTokens: 100, CostUSD: 0.0123, DurationMs: 3000},
		ByRole: map[string]*storage.UsageAggregate{
			"orchestrator_smart": {Calls: 2, DurationMs: 2500},
			"worker":             {Calls: 1, DurationMs: 500},
		},
		ToolCalls:      2,
		ToolDurationMs: 600,
		Tools: []storage.ToolAggregate{
			{Name: "shell_exec", Calls: 1, DurationMs: 400},
			{Name: "read", Calls: 1, DurationMs: 200},
		},
	}
}

// TestFormatUsageSummaryExtended: строка-итог содержит кэш, время LLM, инструменты,
// цену (если > 0) и модели; без цены/инструментов лишние части не показываются.
func TestFormatUsageSummaryExtended(t *testing.T) {
	stats := detailTestStats()
	en := FormatUsageSummary(stats, "en")
	for _, want := range []string{
		"Usage: calls=3 prompt=1400 completion=300 reasoning=50 cache_read=350 total=1700 · LLM 3.0s",
		"cache_write=100",
		"tools: 2 · 0.6s",
		"cost: $0.0123",
		"models: gpt-x, claude-y",
	} {
		if !strings.Contains(en, want) {
			t.Errorf("EN summary не содержит %q:\n%s", want, en)
		}
	}
	ru := FormatUsageSummary(stats, "ru")
	for _, want := range []string{
		"Итог: вызовов=3", "cache_read=350", "LLM 3.0с", "инструменты: 2 · 0.6с", "цена: $0.0123", "модели: gpt-x, claude-y",
	} {
		if !strings.Contains(ru, want) {
			t.Errorf("RU summary не содержит %q:\n%s", want, ru)
		}
	}

	minimal := &storage.UsageStats{
		SessionID: "s",
		Models:    []string{"m"},
		Totals:    storage.UsageAggregate{Calls: 1, PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15, DurationMs: 200},
	}
	got := FormatUsageSummary(minimal, "en")
	if strings.Contains(got, "cost:") || strings.Contains(got, "tools:") || strings.Contains(got, "cache_write=") {
		t.Errorf("минимальная сводка содержит лишние части: %s", got)
	}
	if !strings.Contains(got, "cache_read=0") || !strings.Contains(got, "models: m") {
		t.Errorf("минимальная сводка неполная: %s", got)
	}
}

// TestFormatUsageDetails: секции токенов/кэша, времени LLM и инструментов (с разбивкой
// по инструментам), моделей и цены; без цены секция цены не показывается.
func TestFormatUsageDetails(t *testing.T) {
	stats := detailTestStats()
	en := FormatUsageDetails(stats, "orchestrator_smart", "en")
	for _, want := range []string{
		"session: sess-detail · role: orchestrator_smart · sessions: 2",
		"models: gpt-x, claude-y",
		"Tokens", "LLM calls: 3",
		"prompt: 1400 (cache read 350 · cache write 100)",
		"completion: 300", "reasoning: 50", "total: 1700",
		"Time", "LLM: 3.0 s (avg 1.00 s per call)",
		"tools: 2 calls", "shell_exec: 1 calls", "read: 1 calls",
		"Models", "gpt-x: calls 2", "cost $0.0123",
		"Cost", "total: $0.0123", "gpt-x: $0.0123",
	} {
		if !strings.Contains(en, want) {
			t.Errorf("EN details не содержит %q:\n%s", want, en)
		}
	}
	if strings.Index(en, "shell_exec:") > strings.Index(en, "read:") {
		t.Errorf("инструменты должны идти по времени desc:\n%s", en)
	}
	ru := FormatUsageDetails(stats, "orchestrator_smart", "ru")
	for _, want := range []string{"сессия: sess-detail", "Токены", "Время", "инструменты: вызовов 2", "Модели", "Цена", "итого: $0.0123", "shell_exec: вызовов 1"} {
		if !strings.Contains(ru, want) {
			t.Errorf("RU details не содержит %q:\n%s", want, ru)
		}
	}

	noCost := detailTestStats()
	noCost.Totals.CostUSD = 0
	noCost.ByModel = map[string]*storage.UsageAggregate{"gpt-x": {Calls: 1, PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15, DurationMs: 100}}
	noCost.ToolCalls, noCost.ToolDurationMs, noCost.Tools = 0, 0, nil
	plain := FormatUsageDetails(noCost, "", "en")
	if strings.Contains(plain, "Cost") || strings.Contains(plain, "$") {
		t.Errorf("без цены секция Cost не должна показываться:\n%s", plain)
	}
	if !strings.Contains(plain, "role: —") || !strings.Contains(plain, "tools: no calls") {
		t.Errorf("details без роли/инструментов:\n%s", plain)
	}

	// Нет вызовов LLM и инструментов — вместо нулей строка noData.
	empty := &storage.UsageStats{SessionID: "sess-empty", Models: []string{"m"}}
	for _, lang := range []string{"en", "ru"} {
		if got, want := FormatUsageDetails(empty, "orchestrator", lang), i18n.T(lang, "tui.detail.noData"); got != want {
			t.Errorf("%s: пустые details = %q, want %q", lang, got, want)
		}
	}
}

// TestFormatCostTinyAmounts: суммы < $0.0001 показываются как "<$0.0001",
// а не "$0.0000"; в сводке и деталях используется тот же формат.
func TestFormatCostTinyAmounts(t *testing.T) {
	tiny := &storage.UsageStats{
		SessionID: "s",
		Models:    []string{"m"},
		ByModel:   map[string]*storage.UsageAggregate{"m": {Calls: 1, DurationMs: 100, CostUSD: 0.00005}},
		Totals:    storage.UsageAggregate{Calls: 1, DurationMs: 100, CostUSD: 0.00005},
	}
	summary := FormatUsageSummary(tiny, "en")
	if !strings.Contains(summary, "cost: <$0.0001") || strings.Contains(summary, "$0.0000") {
		t.Errorf("сводка для мелкой суммы: %s", summary)
	}
	details := FormatUsageDetails(tiny, "orchestrator", "en")
	if !strings.Contains(details, "total: <$0.0001") || !strings.Contains(details, "m: <$0.0001") {
		t.Errorf("детали для мелкой суммы:\n%s", details)
	}
	// Граница: ровно 0.0001 печатается как $0.0001.
	tiny.Totals.CostUSD = 0.0001
	tiny.ByModel["m"].CostUSD = 0.0001
	if got := FormatUsageSummary(tiny, "en"); !strings.Contains(got, "cost: $0.0001") || strings.Contains(got, "<$") {
		t.Errorf("сводка на границе 0.0001: %s", got)
	}
}

func addDetailUsage(t *testing.T, store *storage.Store, sid string) {
	t.Helper()
	recs := []llm.UsageRecord{
		{Role: "orchestrator_smart", Provider: "openai", Model: "gpt-x", PromptTokens: 1000, CompletionTokens: 200, ReasoningTokens: 50, TotalTokens: 1200, CacheReadInputTokens: 300, CacheCreationInputTokens: 100, CostUSD: 0.0123, DurationMs: 2500, Timestamp: "2026-01-01T00:00:01.000000000Z"},
		{Role: "orchestrator_smart", Kind: "tool", Tool: "shell_exec", DurationMs: 400, Timestamp: "2026-01-01T00:00:02.000000000Z"},
	}
	for _, rec := range recs {
		if err := store.AddUsage(sid, rec); err != nil {
			t.Fatalf("AddUsage: %v", err)
		}
	}
}

// TestCmdDetailAndAltD: /detail и Alt+D открывают info-диалог с полной статистикой;
// работают и при активном ходе (a.running), и при ожидании ответа ask_user,
// не сбрасывая состояние вопроса.
func TestCmdDetailAndAltD(t *testing.T) {
	a, _ := newParallelApp(t, &fakeLLM{reply: "x"})
	store := a.rt.Storage
	sess, err := store.CreateSession("details", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &sess
	addDetailUsage(t, store, sess.ID)

	// /detail в простое.
	a.ed.SetText("/detail")
	a.submit()
	d, ok := a.dlg.(*infoDialog)
	if !ok {
		t.Fatalf("/detail не открыл info-диалог: %T", a.dlg)
	}
	if d.Title() != i18n.T("en", "tui.dlg.detail.title") {
		t.Errorf("title = %q", d.Title())
	}
	for _, want := range []string{
		"session: " + sess.ID, "role: orchestrator_smart", "LLM calls: 1", "cache read 300", "cache write 100",
		"LLM: 2.5 s", "shell_exec: 1 calls", "total: $0.0123", "models: gpt-x",
	} {
		if !strings.Contains(d.content, want) {
			t.Errorf("содержимое /detail не содержит %q:\n%s", want, d.content)
		}
	}
	a.dlg = nil

	// Alt+D (idle) открывает тот же диалог.
	a.handleKey(term.Key{Kind: term.KeyRune, Rune: 'd', Alt: true})
	if _, ok := a.dlg.(*infoDialog); !ok {
		t.Fatalf("Alt+D не открыл info-диалог: %T", a.dlg)
	}
	a.dlg = nil

	// Alt+D во время хода.
	a.running = true
	a.handleKey(term.Key{Kind: term.KeyRune, Rune: 'D', Alt: true})
	if _, ok := a.dlg.(*infoDialog); !ok {
		t.Fatalf("Alt+D при a.running не открыл info-диалог: %T", a.dlg)
	}
	a.handleKey(kKind(term.KeyEsc))
	if a.dlg != nil {
		t.Fatalf("Esc не закрыл диалог: %T", a.dlg)
	}

	// /detail во время хода (a.running) доступен.
	a.ed.SetText("/detail")
	a.submit()
	if _, ok := a.dlg.(*infoDialog); !ok {
		t.Fatalf("/detail при a.running не открыл info-диалог: %T (status=%q)", a.dlg, a.status)
	}
	a.dlg = nil
	if a.status == i18n.T("en", "tui.fs.busy") {
		t.Errorf("status = busy при /detail во время хода")
	}

	// /detail при ожидании ответа ask_user: открывается, вопрос сохраняется.
	a.running = false
	a.qAwaiting = true
	a.answerCh = make(chan string, 1)
	a.ed.SetText("/detail")
	a.submit()
	if _, ok := a.dlg.(*infoDialog); !ok {
		t.Fatalf("/detail при ожидании вопроса не открыл info-диалог: %T", a.dlg)
	}
	if !a.qAwaiting || a.answerCh == nil {
		t.Error("/detail сбросил состояние вопроса ask_user")
	}
	a.dlg = nil
	a.qAwaiting = false
	a.answerCh = nil
}

// TestContextStatsSkipsToolRecords: строка контекста берёт последнюю LLM-запись,
// даже если после неё в usage-файл дописаны tool-записи.
func TestContextStatsSkipsToolRecords(t *testing.T) {
	a, _ := newParallelApp(t, &fakeLLM{reply: "x"})
	store := a.rt.Storage
	sess, err := store.CreateSession("ctx", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &sess
	if err := store.AddUsage(sess.ID, llm.UsageRecord{PromptTokens: 500, CacheReadInputTokens: 300}); err != nil {
		t.Fatal(err)
	}
	if err := store.AddUsage(sess.ID, llm.UsageRecord{Kind: "tool", Tool: "read", DurationMs: 15}); err != nil {
		t.Fatal(err)
	}
	a.refreshContextStats()
	if a.ctxUsed != 500 || a.ctxCache != 300 {
		t.Errorf("context stats = used %d cache %d, want 500/300", a.ctxUsed, a.ctxCache)
	}
}

// TestSessionDetailsShowsCacheToolsCost: /session details содержит кэш, инструменты и цену.
func TestSessionDetailsShowsCacheToolsCost(t *testing.T) {
	a, _ := newParallelApp(t, &fakeLLM{reply: "x"})
	store := a.rt.Storage
	sess, err := store.CreateSession("details", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	addDetailUsage(t, store, sess.ID)
	got := FormatSessionDetails(store, sess, "en")
	for _, want := range []string{"LLM calls: 1", "tokens: prompt=1000", "cache: read=300 write=100", "tools: calls=1", "cost: $0.0123"} {
		if !strings.Contains(got, want) {
			t.Errorf("/session details не содержит %q:\n%s", want, got)
		}
	}
}
