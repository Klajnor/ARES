package roles

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAgentsJSONMaxCostUSD: max_cost_usd читается Load и ValidateAgentsContent одинаково,
// отрицательное/нечисловое значение отклоняется, поле сохраняется при SetAgentModel.
func TestAgentsJSONMaxCostUSD(t *testing.T) {
	dir := t.TempDir()
	content := `{"agents": {"orchestrator_smart": {"max_cost_usd": 0.25, "model": "deepseek/deepseek-flash"}, "worker": {"max_cost_usd": 0}}}`
	writeAgents(t, dir, content)

	rc := load(t, dir, map[string]string{})
	if got := rc.Role("orchestrator_smart").MaxCostUSD; math.Abs(got-0.25) > 1e-9 {
		t.Errorf("orchestrator_smart MaxCostUSD = %v, want 0.25", got)
	}
	if got := rc.Role("worker").MaxCostUSD; got != 0 {
		t.Errorf("worker MaxCostUSD = %v, want 0", got)
	}
	if got := rc.Role("reviewer").MaxCostUSD; got != 0 {
		t.Errorf("reviewer MaxCostUSD = %v, want 0 (по умолчанию без лимита)", got)
	}

	cfg := testCfg(dir, map[string]string{})
	vrc, err := ValidateAgentsContent(cfg, dir, map[string]string{}, allToolNames(), []byte(content))
	if err != nil {
		t.Fatalf("ValidateAgentsContent с max_cost_usd: %v", err)
	}
	if got := vrc.Role("orchestrator_smart").MaxCostUSD; math.Abs(got-0.25) > 1e-9 {
		t.Errorf("ValidateAgentsContent MaxCostUSD = %v, want 0.25", got)
	}

	// Отрицательное/нечисловое — ошибка в обоих путях, с локализованным ключом.
	for _, bad := range []string{
		`{"agents": {"worker": {"max_cost_usd": -0.5}}}`,
		`{"agents": {"worker": {"max_cost_usd": "abc"}}}`,
		`{"agents": {"worker": {"max_cost_usd": {}}}}`,
	} {
		writeAgents(t, dir, bad)
		if _, err := Load(cfg, dir, map[string]string{}, allToolNames()); err == nil {
			t.Errorf("Load(%s): ожидалась ошибка", bad)
		}
		if _, err := ValidateAgentsContent(cfg, dir, map[string]string{}, allToolNames(), []byte(bad)); err == nil {
			t.Errorf("ValidateAgentsContent(%s): ожидалась ошибка", bad)
		}
	}
	writeAgents(t, dir, `{"agents": {"worker": {"max_cost_usd": -0.5}}}`)
	if _, err := Load(cfg, dir, map[string]string{"ARES_LANG": "en"}, allToolNames()); err == nil || !strings.Contains(err.Error(), "max_cost_usd") {
		t.Errorf("max_cost_usd=-0.5: err = %v, want max_cost_usd validation error", err)
	}

	// Round-trip: SetAgentModel/ResetAgentModel сохраняют max_cost_usd.
	path := filepath.Join(t.TempDir(), "agents.json")
	if err := os.WriteFile(path, []byte(`{"default_agent":"worker","agents":{"worker":{"model":"old/model","max_cost_usd":0.25,"system":"You are worker.","tools":["self_read"]}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SetAgentModel(path, "worker", "openai/gpt-4o-mini", "high"); err != nil {
		t.Fatalf("SetAgentModel: %v", err)
	}
	root := readAgentsJSONMap(t, path)
	worker := decodeAgentEntry(t, root, "worker")
	if v, ok := worker["max_cost_usd"].(float64); !ok || math.Abs(v-0.25) > 1e-9 {
		t.Errorf("max_cost_usd lost after SetAgentModel: %v", worker["max_cost_usd"])
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Agents map[string]fileAgent `json:"agents"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("agents.json invalid after SetAgentModel: %v", err)
	}
	if fa := parsed.Agents["worker"]; fa.MaxCostUSD == nil || math.Abs(*fa.MaxCostUSD-0.25) > 1e-9 {
		t.Errorf("decoded max_cost_usd = %v, want 0.25", fa.MaxCostUSD)
	}
	if err := ResetAgentModel(path, "worker"); err != nil {
		t.Fatalf("ResetAgentModel: %v", err)
	}
	root = readAgentsJSONMap(t, path)
	worker = decodeAgentEntry(t, root, "worker")
	if v, ok := worker["max_cost_usd"].(float64); !ok || math.Abs(v-0.25) > 1e-9 {
		t.Errorf("max_cost_usd lost after ResetAgentModel: %v", worker["max_cost_usd"])
	}
}
