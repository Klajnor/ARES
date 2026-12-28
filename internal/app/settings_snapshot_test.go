package app

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"ares/internal/tools"
)

// TestSnapshotSettingsIsolatedFromPersist: снимок RuntimeSettingsSnapshot изолирован от
// последующих PersistSettings (Config копируется по значению, Env — новой map-копией),
// а новый снимок видит обновлённые значения.
func TestSnapshotSettingsIsolatedFromPersist(t *testing.T) {
	scIsolateEnv(t)
	probe := newSCProbeServer(t, nil)
	rt := newSCRuntime(t, t.TempDir(), probe.srv.URL)

	snap1 := rt.SnapshotSettings()
	if snap1.Config.Model != "m-default" || snap1.Config.ReasoningEffort != "" {
		t.Fatalf("snap1.Config = %+v", snap1.Config)
	}
	if got := snap1.Env["ARES_MODEL"]; got != "m-default" {
		t.Fatalf("snap1.Env[ARES_MODEL] = %q, want m-default (копия до изменения)", got)
	}
	if _, ok := snap1.Env["ARES_REASONING_EFFORT"]; ok {
		t.Fatalf("snap1.Env неожиданно содержит ARES_REASONING_EFFORT=%q до PersistSettings", snap1.Env["ARES_REASONING_EFFORT"])
	}

	if err := rt.PersistSettings(map[string]string{
		"ARES_MODEL":            "m-snap-new",
		"ARES_REASONING_EFFORT": "low",
	}, nil); err != nil {
		t.Fatalf("PersistSettings: %v", err)
	}

	// Старый снимок не изменился ни в Config, ни в Env.
	if snap1.Config.Model != "m-default" || snap1.Config.ReasoningEffort != "" {
		t.Errorf("snap1.Config изменился после PersistSettings: %+v", snap1.Config)
	}
	if got := snap1.Env["ARES_MODEL"]; got != "m-default" {
		t.Errorf("snap1.Env[ARES_MODEL] = %q после PersistSettings, want m-default (копия map)", got)
	}
	if _, ok := snap1.Env["ARES_REASONING_EFFORT"]; ok {
		t.Errorf("snap1.Env получил ARES_REASONING_EFFORT после PersistSettings: %q", snap1.Env["ARES_REASONING_EFFORT"])
	}

	// Новый снимок видит обновлённые значения.
	snap2 := rt.SnapshotSettings()
	if snap2.Config.Model != "m-snap-new" || snap2.Config.ReasoningEffort != "low" {
		t.Errorf("snap2.Config = %+v, want m-snap-new/low", snap2.Config)
	}
	if snap2.Env["ARES_MODEL"] != "m-snap-new" || snap2.Env["ARES_REASONING_EFFORT"] != "low" {
		t.Errorf("snap2.Env = model=%q effort=%q, want m-snap-new/low", snap2.Env["ARES_MODEL"], snap2.Env["ARES_REASONING_EFFORT"])
	}
}

// TestNewAgentSystemIsolatedFromPersist: NewAgentSystem получает собственную копию Config
// (не &r.Config) и копию map Env — последующий PersistSettings/self_config apply не меняет
// конфиг уже созданного AgentSystem.
func TestNewAgentSystemIsolatedFromPersist(t *testing.T) {
	scIsolateEnv(t)
	probe := newSCProbeServer(t, nil)
	rt := newSCRuntime(t, t.TempDir(), probe.srv.URL)

	sys, err := rt.NewAgentSystem(nil)
	if err != nil {
		t.Fatalf("NewAgentSystem: %v", err)
	}
	if sys.Config == nil {
		t.Fatal("sys.Config == nil")
	}
	if sys.Config == &rt.Config {
		t.Fatal("NewAgentSystem передал &r.Config: конфиг AgentSystem алиасит живой Runtime.Config")
	}
	if sys.Config.Model != "m-default" || sys.Config.Provider != "openai" {
		t.Fatalf("sys.Config = %+v", sys.Config)
	}

	if err := rt.PersistSettings(map[string]string{
		"ARES_MODEL":            "m-after-sys",
		"ARES_REASONING_EFFORT": "high",
	}, nil); err != nil {
		t.Fatalf("PersistSettings: %v", err)
	}
	if sys.Config.Model != "m-default" || sys.Config.ReasoningEffort != "" {
		t.Errorf("sys.Config изменился после PersistSettings: %+v", sys.Config)
	}
	if rt.Config.Model != "m-after-sys" || rt.Config.ReasoningEffort != "high" {
		t.Errorf("rt.Config = %+v, want m-after-sys/high", rt.Config)
	}
}

// TestParallelSelfConfigApplyAndSnapshots — регрессия на гонку: живой инструмент self_config
// (action=apply, офлайн-проба через локальный httptest) пишет настройки Runtime, пока
// параллельные горутины читают SnapshotSettings/NewAgentSystem/runtimeEnv.
// Без t.Parallel(): self_config меняет process env и настройки runtime.
func TestParallelSelfConfigApplyAndSnapshots(t *testing.T) {
	scIsolateEnv(t)
	probe := newSCProbeServer(t, nil)
	rt := newSCRuntime(t, t.TempDir(), probe.srv.URL)
	tool := scTool(t, rt)

	const (
		writers    = 2
		writerIter = 4
		readers    = 4
		readerIter = 25
	)
	var okCount atomic.Int32
	var wg sync.WaitGroup
	errs := make(chan error, writers*writerIter+readers*readerIter)

	// Писатели: реальный self_config apply (валидация + офлайн-проба + PersistSettings).
	for w := 0; w < writers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for it := 0; it < writerIter; it++ {
				val := "high"
				if (w+it)%2 == 1 {
					val = "low"
				}
				out, err := tool.Execute(context.Background(), map[string]any{
					"action":   "apply",
					"settings": map[string]any{"ARES_REASONING_EFFORT": val},
				}, tools.ToolContext{Role: "orchestrator_smart"})
				if err != nil {
					errs <- fmt.Errorf("self_config apply (writer %d it %d): %w", w, it, err)
					continue
				}
				var res map[string]any
				if err := json.Unmarshal([]byte(out), &res); err != nil {
					errs <- fmt.Errorf("self_config apply: невалидный JSON: %v", err)
					continue
				}
				if ok, _ := res["ok"].(bool); !ok {
					errs <- fmt.Errorf("self_config apply вернул ok=false: %s", out)
					continue
				}
				okCount.Add(1)
			}
		}(w)
	}

	// Читатели: снимки, новый AgentSystem, runtimeEnv в цикле одновременно с apply.
	for r := 0; r < readers; r++ {
		wg.Add(1)
		go func(r int) {
			defer wg.Done()
			for it := 0; it < readerIter; it++ {
				snap := rt.SnapshotSettings()
				if snap.Config.Provider == "" || snap.Config.Model == "" {
					errs <- fmt.Errorf("reader %d: пустые поля Config в снимке: %+v", r, snap.Config)
				}
				if snap.Config.BaseURL == "" {
					errs <- fmt.Errorf("reader %d: пустой BaseURL в снимке", r)
				}
				if snap.Roles == nil || snap.Roles.PrimaryRole() == nil {
					errs <- fmt.Errorf("reader %d: нет ролей в снимке", r)
				}
				if eff := snap.Env["ARES_REASONING_EFFORT"]; eff != "" && eff != "high" && eff != "low" {
					errs <- fmt.Errorf("reader %d: неожиданный ARES_REASONING_EFFORT=%q в снимке", r, eff)
				}
				sys, err := rt.NewAgentSystem(nil)
				if err != nil || sys == nil || sys.Config == nil {
					errs <- fmt.Errorf("reader %d: NewAgentSystem: sys=%v err=%v", r, sys, err)
				} else if sys.Config.Model == "" {
					errs <- fmt.Errorf("reader %d: пустая модель в Config нового AgentSystem", r)
				}
				_ = rt.runtimeEnv()
			}
		}(r)
	}

	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if okCount.Load() == 0 {
		t.Fatal("self_config apply ни разу не завершился ok:true — тест не проверил мутацию настроек")
	}
	if probe.count() == 0 {
		t.Fatal("self_config apply не сделал офлайн-пробу модели (probe.count() == 0) — тест не вакуумный?")
	}
	final := rt.SnapshotSettings()
	if final.Config.ReasoningEffort != "high" && final.Config.ReasoningEffort != "low" {
		t.Errorf("итоговый ReasoningEffort = %q, want high/low", final.Config.ReasoningEffort)
	}
}
