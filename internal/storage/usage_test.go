package storage

import (
	"math"
	"testing"

	"ares/internal/llm"
)

// TestUsageStatsToolRecordsCacheCostAndRecursion: tool-записи (Kind="tool") не входят
// в LLM-агрегаты, но попадают в Tools/ToolCalls/ToolDurationMs; кэш и цена
// агрегируются; субагенты входят рекурсивно, чужая сессия — нет; старые LLM-записи
// без Kind считаются вызовами LLM.
func TestUsageStatsToolRecordsCacheCostAndRecursion(t *testing.T) {
	store := New(t.TempDir())
	parent, err := store.CreateSession("parent", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	child, err := store.CreateSession("child", "worker", parent.ID)
	if err != nil {
		t.Fatal(err)
	}
	grand, err := store.CreateSession("grand", "reviewer", child.ID)
	if err != nil {
		t.Fatal(err)
	}
	other, err := store.CreateSession("other", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}

	add := func(sessionID string, rec llm.UsageRecord) {
		t.Helper()
		if err := store.AddUsage(sessionID, rec); err != nil {
			t.Fatalf("AddUsage: %v", err)
		}
	}
	// LLM-вызовы (старый формат без Kind — тоже LLM).
	add(parent.ID, llm.UsageRecord{Role: "orchestrator_smart", Provider: "openai", Model: "m1", PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15, CacheReadInputTokens: 4, CacheCreationInputTokens: 2, CostUSD: 0.01, DurationMs: 100, Timestamp: "2026-01-01T00:00:01.000000000Z"})
	add(child.ID, llm.UsageRecord{Kind: "", Role: "worker", Provider: "anthropic", Model: "m1", PromptTokens: 4, CompletionTokens: 2, TotalTokens: 6, CacheReadInputTokens: 1, CostUSD: 0.02, DurationMs: 200, Timestamp: "2026-01-01T00:00:02.000000000Z"})
	add(other.ID, llm.UsageRecord{Role: "orchestrator_smart", Provider: "openai", Model: "m2", PromptTokens: 999, CompletionTokens: 999, TotalTokens: 1998, DurationMs: 999})

	// Записи инструментов в разных сессиях поддерева.
	add(parent.ID, llm.UsageRecord{Role: "orchestrator_smart", Kind: "tool", Tool: "shell_exec", DurationMs: 30})
	add(parent.ID, llm.UsageRecord{Role: "orchestrator_smart", Kind: "tool", Tool: "read", DurationMs: 50})
	add(grand.ID, llm.UsageRecord{Role: "reviewer", Kind: "tool", Tool: "read", DurationMs: 10})
	add(other.ID, llm.UsageRecord{Role: "orchestrator_smart", Kind: "tool", Tool: "write", DurationMs: 777})

	stats, err := store.UsageStats(parent.ID)
	if err != nil {
		t.Fatalf("UsageStats: %v", err)
	}
	if stats.Sessions != 3 {
		t.Errorf("Sessions = %d, want 3", stats.Sessions)
	}
	tt := stats.Totals
	if tt.Calls != 2 || tt.PromptTokens != 14 || tt.CompletionTokens != 7 || tt.ReasoningTokens != 0 || tt.TotalTokens != 21 || tt.DurationMs != 300 {
		t.Errorf("Totals = %+v", tt)
	}
	if tt.CacheReadTokens != 5 || tt.CacheCreationTokens != 2 {
		t.Errorf("Totals cache = read %d write %d, want 5/2", tt.CacheReadTokens, tt.CacheCreationTokens)
	}
	if math.Abs(tt.CostUSD-0.03) > 1e-9 {
		t.Errorf("Totals.CostUSD = %v, want 0.03", tt.CostUSD)
	}
	if len(stats.Models) != 1 || stats.Models[0] != "m1" {
		t.Errorf("Models = %v, want [m1]", stats.Models)
	}
	if stats.ByRole["worker"] == nil || stats.ByRole["worker"].Calls != 1 {
		t.Errorf("ByRole[worker] = %+v", stats.ByRole["worker"])
	}
	if stats.ByModel["m1"] == nil || stats.ByModel["m1"].Calls != 2 || math.Abs(stats.ByModel["m1"].CostUSD-0.03) > 1e-9 {
		t.Errorf("ByModel[m1] = %+v", stats.ByModel["m1"])
	}
	if stats.ByRole["reviewer"] != nil {
		t.Errorf("tool-only role попала в ByRole: %+v", stats.ByRole["reviewer"])
	}

	if stats.ToolCalls != 3 || stats.ToolDurationMs != 90 {
		t.Errorf("tool totals: calls=%d duration=%d, want 3/90", stats.ToolCalls, stats.ToolDurationMs)
	}
	if len(stats.Tools) != 2 {
		t.Fatalf("Tools = %+v, want 2", stats.Tools)
	}
	// Сортировка: DurationMs desc → read (60), shell_exec (30); чужие и пустые не входят.
	if stats.Tools[0].Name != "read" || stats.Tools[0].Calls != 2 || stats.Tools[0].DurationMs != 60 {
		t.Errorf("Tools[0] = %+v", stats.Tools[0])
	}
	if stats.Tools[1].Name != "shell_exec" || stats.Tools[1].Calls != 1 || stats.Tools[1].DurationMs != 30 {
		t.Errorf("Tools[1] = %+v", stats.Tools[1])
	}
}
