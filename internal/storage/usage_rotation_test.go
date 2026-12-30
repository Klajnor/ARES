package storage

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"ares/internal/llm"
)

// TestAddUsageCapsFileSizeAndKeepsNewest: <session>.usage.jsonl не растёт бесконечно:
// при превышении maxUsageFileBytes старые записи вытесняются, свежие сохраняются;
// чтение и UsageStats согласованы после ротации.
func TestAddUsageCapsFileSizeAndKeepsNewest(t *testing.T) {
	store := New(t.TempDir())
	session, err := store.CreateSession("usage rotation", "worker", "")
	if err != nil {
		t.Fatal(err)
	}
	usagePath := store.usageFile(session.ID)
	for i := 0; i < 12; i++ {
		model := fmt.Sprintf("big-%02d", i) + strings.Repeat("m", 100000)
		if err := store.AddUsage(session.ID, llm.UsageRecord{Role: "worker", Model: model, PromptTokens: i}); err != nil {
			t.Fatalf("AddUsage(%d): %v", i, err)
		}
		info, serr := os.Stat(usagePath)
		if serr != nil {
			t.Fatalf("Stat: %v", serr)
		}
		if info.Size() > maxUsageFileBytes {
			t.Fatalf("после записи %d размер файла = %d > %d", i, info.Size(), maxUsageFileBytes)
		}
	}
	recs, err := store.GetUsage(session.ID)
	if err != nil {
		t.Fatalf("GetUsage: %v", err)
	}
	if len(recs) < 1 || len(recs) > 12 {
		t.Fatalf("len(recs) = %d, want 1..12", len(recs))
	}
	if !strings.HasPrefix(recs[len(recs)-1].Model, "big-11") {
		t.Errorf("последняя запись = %q, want big-11...", recs[len(recs)-1].Model)
	}
	if strings.HasPrefix(recs[0].Model, "big-00") {
		t.Errorf("самая старая запись big-00 не должна сохраняться: %q", recs[0].Model)
	}
	for _, name := range []string{"fresh-1", "fresh-2", "fresh-3"} {
		if err := store.AddUsage(session.ID, llm.UsageRecord{Role: "worker", Model: name, PromptTokens: 1}); err != nil {
			t.Fatalf("AddUsage(%s): %v", name, err)
		}
	}
	info, err := os.Stat(usagePath)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if info.Size() > maxUsageFileBytes {
		t.Errorf("размер файла после маленьких записей = %d > %d", info.Size(), maxUsageFileBytes)
	}
	recs, err = store.GetUsage(session.ID)
	if err != nil {
		t.Fatalf("GetUsage: %v", err)
	}
	if len(recs) < 3 {
		t.Fatalf("len(recs) = %d, want >= 3", len(recs))
	}
	for i, want := range []string{"fresh-1", "fresh-2", "fresh-3"} {
		if got := recs[len(recs)-3+i].Model; got != want {
			t.Errorf("recs[-3+%d].Model = %q, want %q", i, got, want)
		}
	}
	stats, err := store.UsageStats(session.ID)
	if err != nil {
		t.Fatalf("UsageStats: %v", err)
	}
	llmCalls := 0
	for _, rec := range recs {
		if rec.Kind == "" {
			llmCalls++
		}
	}
	if stats.Totals.Calls != llmCalls {
		t.Errorf("Totals.Calls = %d, want %d (согласованность после ротации)", stats.Totals.Calls, llmCalls)
	}
}

// TestReadUsageCapsLegacyOversizedFile: legacy-файл больше 1 MiB читается не целиком
// (только последний 1 MiB, первая частичная строка пропускается); оборванный хвост
// без перевода строки игнорируется; следующий AddUsage подрезает файл ротацией.
func TestReadUsageCapsLegacyOversizedFile(t *testing.T) {
	store := New(t.TempDir())
	session, err := store.CreateSession("legacy usage", "worker", "")
	if err != nil {
		t.Fatal(err)
	}
	usagePath := store.usageFile(session.ID)
	var buf []byte
	for i := 0; i < 20; i++ {
		rec := llm.UsageRecord{Role: "worker", Model: fmt.Sprintf("legacy-%02d", i) + strings.Repeat("m", 100000), PromptTokens: i}
		line, merr := json.Marshal(rec)
		if merr != nil {
			t.Fatalf("Marshal: %v", merr)
		}
		buf = append(buf, line...)
		buf = append(buf, '\n')
	}
	// Оборванный хвост без перевода строки.
	buf = append(buf, []byte(`{"session_id":"x","model":"trun`)...)
	if len(buf) <= maxUsageFileBytes {
		t.Fatalf("тестовый файл %d байт должен превышать %d", len(buf), maxUsageFileBytes)
	}
	if err := os.WriteFile(usagePath, buf, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	recs, err := store.GetUsage(session.ID)
	if err != nil {
		t.Fatalf("GetUsage: %v", err)
	}
	if len(recs) == 0 || len(recs) >= 20 {
		t.Fatalf("len(recs) = %d, want 1..19 (чтение ограничено хвостом 1 MiB)", len(recs))
	}
	if strings.HasPrefix(recs[0].Model, "legacy-00") {
		t.Errorf("первая запись не должна быть legacy-00: %q", recs[0].Model)
	}
	for _, rec := range recs {
		if !strings.HasPrefix(rec.Model, "legacy-") {
			t.Errorf("неожиданная запись (оборванный хвост не должен парситься): %q", rec.Model)
		}
	}
	if !strings.HasPrefix(recs[len(recs)-1].Model, "legacy-19") {
		t.Errorf("последняя запись = %q, want legacy-19...", recs[len(recs)-1].Model)
	}
	if err := store.AddUsage(session.ID, llm.UsageRecord{Role: "worker", Model: "small-new", PromptTokens: 1}); err != nil {
		t.Fatalf("AddUsage: %v", err)
	}
	info, err := os.Stat(usagePath)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if info.Size() > maxUsageFileBytes {
		t.Errorf("размер файла после ротации = %d > %d", info.Size(), maxUsageFileBytes)
	}
	recs, err = store.GetUsage(session.ID)
	if err != nil {
		t.Fatalf("GetUsage after rotation: %v", err)
	}
	if len(recs) == 0 || recs[len(recs)-1].Model != "small-new" {
		t.Errorf("новая запись должна быть последней: %+v", recs)
	}
}
