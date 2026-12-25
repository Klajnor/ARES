package roles

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readAgentsJSONMap(t *testing.T, path string) map[string]json.RawMessage {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatalf("agents.json invalid: %v\n%s", err, data)
	}
	return root
}

func decodeAgentEntry(t *testing.T, root map[string]json.RawMessage, id string) map[string]any {
	t.Helper()
	var agents map[string]map[string]any
	if err := json.Unmarshal(root["agents"], &agents); err != nil {
		t.Fatalf("agents map: %v", err)
	}
	return agents[id]
}

func TestAgentsFilePathLookup(t *testing.T) {
	settingsDir, dataDir := t.TempDir(), t.TempDir()
	path, exists, err := AgentsFilePath(settingsDir, dataDir, map[string]string{})
	if err != nil || exists || path != filepath.Join(settingsDir, "agents.json") {
		t.Fatalf("default path = %q exists=%v err=%v", path, exists, err)
	}

	// dataDir fallback, затем settingsDir имеет приоритет.
	dataFile := filepath.Join(dataDir, "agents.json")
	if err := os.WriteFile(dataFile, []byte(`{"agents":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	path, exists, err = AgentsFilePath(settingsDir, dataDir, map[string]string{})
	if err != nil || !exists || path != dataFile {
		t.Fatalf("dataDir fallback = %q exists=%v err=%v", path, exists, err)
	}
	settingsFile := filepath.Join(settingsDir, "agents.json")
	if err := os.WriteFile(settingsFile, []byte(`{"agents":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	path, exists, err = AgentsFilePath(settingsDir, dataDir, map[string]string{})
	if err != nil || !exists || path != settingsFile {
		t.Fatalf("settingsDir precedence = %q exists=%v err=%v", path, exists, err)
	}

	// Относительный ARES_AGENTS_FILE разрешается от settingsDir и обязан существовать.
	sub := filepath.Join(settingsDir, "configs")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	custom := filepath.Join(sub, "custom.json")
	if err := os.WriteFile(custom, []byte(`{"agents":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	path, exists, err = AgentsFilePath(settingsDir, dataDir, map[string]string{"ARES_AGENTS_FILE": filepath.Join("configs", "custom.json")})
	if err != nil || !exists || path != custom {
		t.Fatalf("ARES_AGENTS_FILE relative = %q exists=%v err=%v", path, exists, err)
	}
	if _, _, err := AgentsFilePath(settingsDir, dataDir, map[string]string{"ARES_AGENTS_FILE": "missing.json"}); err == nil || !strings.Contains(err.Error(), "ARES_AGENTS_FILE") {
		t.Fatalf("missing ARES_AGENTS_FILE err = %v", err)
	}
}

func TestCanonicalAndWriteAgentsContent(t *testing.T) {
	canonical, err := CanonicalAgentsContent([]byte(`{"default_agent":"coder","agents":{"coder":{"system":"You are <coder>.","tools":["self_read"]}}}`))
	if err != nil {
		t.Fatalf("CanonicalAgentsContent: %v", err)
	}
	text := string(canonical)
	if !strings.Contains(text, "\n  \"agents\"") {
		t.Errorf("not 2-space indented:\n%s", text)
	}
	if !strings.Contains(text, "<coder>") || strings.Contains(text, `\u003c`) {
		t.Errorf("HTML escaping not disabled:\n%s", text)
	}
	if !strings.HasSuffix(text, "}\n") {
		t.Errorf("missing trailing newline: %q", text)
	}
	var parsed any
	if err := json.Unmarshal(canonical, &parsed); err != nil {
		t.Errorf("canonical content invalid JSON: %v", err)
	}
	if _, err := CanonicalAgentsContent([]byte(`{"agents":`)); err == nil {
		t.Error("invalid content must be rejected")
	}

	path := filepath.Join(t.TempDir(), "nested", "agents.json")
	if err := WriteAgentsContent(path, []byte(`{"agents":{}}`)); err != nil {
		t.Fatalf("WriteAgentsContent: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read written file: %v", err)
	}
	if string(data) != "{\n  \"agents\": {}\n}\n" {
		t.Errorf("written content = %q", string(data))
	}
	invalidPath := filepath.Join(t.TempDir(), "agents.json")
	if err := WriteAgentsContent(invalidPath, []byte(`{"agents":`)); err == nil {
		t.Error("WriteAgentsContent must reject invalid content")
	}
	if _, err := os.Stat(invalidPath); !os.IsNotExist(err) {
		t.Errorf("invalid content must not create file (err=%v)", err)
	}
}

func TestValidateAgentsContent(t *testing.T) {
	dir := t.TempDir()
	configs := filepath.Join(dir, "configs")
	if err := os.MkdirAll(configs, 0o755); err != nil {
		t.Fatal(err)
	}
	customPath := filepath.Join(configs, "custom.json")
	if err := os.WriteFile(customPath, []byte(`{"agents":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"ARES_AGENTS_FILE": filepath.Join("configs", "custom.json")}
	cfg := testCfg(dir, env)
	rc, err := ValidateAgentsContent(cfg, dir, env, allToolNames(), []byte(`{"default_agent":"coder","agents":{"coder":{"system":"You are coder.","tools":["self_read","self_config"],"model":"cand-model"}}}`))
	if err != nil {
		t.Fatalf("ValidateAgentsContent: %v", err)
	}
	if rc.Primary != "coder" || rc.Role("coder") == nil || rc.Role("coder").Model != "cand-model" {
		t.Errorf("candidate config = primary %q coder %+v", rc.Primary, rc.Role("coder"))
	}
	if rc.Source != customPath {
		t.Errorf("Source = %q, want %q", rc.Source, customPath)
	}

	missingEnv := map[string]string{"ARES_AGENTS_FILE": "missing.json"}
	missingCfg := testCfg(dir, missingEnv)
	if _, err := ValidateAgentsContent(missingCfg, dir, missingEnv, allToolNames(), []byte(`{"agents":{}}`)); err == nil || !strings.Contains(err.Error(), "ARES_AGENTS_FILE") {
		t.Errorf("missing ARES_AGENTS_FILE err = %v", err)
	}

	envNoFile := map[string]string{}
	cfgNoFile := testCfg(dir, envNoFile)
	for name, content := range map[string]string{
		"unknown field":   `{"agents":{"worker":{"bogus":1}}}`,
		"unknown tool":    `{"agents":{"worker":{"tools":["no_such_tool"]}}}`,
		"bad mode":        `{"agents":{"worker":{"mode":"boss"}}}`,
		"unknown default": `{"default_agent":"ghost"}`,
	} {
		if _, err := ValidateAgentsContent(cfgNoFile, dir, envNoFile, allToolNames(), []byte(content)); err == nil {
			t.Errorf("%s: expected validation error", name)
		}
	}
}

func TestSetAndResetAgentModelPreservingFields(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "agents.json")
	initial := `{
  "default_agent": "build",
  "custom_top": {"keep": true},
  "agents": {
    "worker": {
      "description": "Worker desc",
      "system": "Worker system",
      "model": "old/model",
      "thinking": "low"
    },
    "plan": {
      "mode": "primary",
      "tools": ["self_read"]
    }
  }
}`
	if err := os.WriteFile(path, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SetAgentModel(path, "worker", "openai/gpt-4o-mini", "high"); err != nil {
		t.Fatalf("SetAgentModel: %v", err)
	}
	root := readAgentsJSONMap(t, path)
	if string(root["default_agent"]) != `"build"` {
		t.Errorf("default_agent not preserved: %s", root["default_agent"])
	}
	var customTop map[string]any
	if err := json.Unmarshal(root["custom_top"], &customTop); err != nil || customTop["keep"] != true {
		t.Errorf("custom_top not preserved: %s, %v", root["custom_top"], err)
	}
	worker := decodeAgentEntry(t, root, "worker")
	if worker["model"] != "openai/gpt-4o-mini" || worker["thinking"] != "high" {
		t.Errorf("worker after set = %v", worker)
	}
	if worker["description"] != "Worker desc" || worker["system"] != "Worker system" {
		t.Errorf("worker fields lost: %v", worker)
	}
	if plan := decodeAgentEntry(t, root, "plan"); plan["mode"] != "primary" {
		t.Errorf("plan entry changed: %v", plan)
	}

	// Effort пустой — thinking удаляется, model остаётся.
	if err := SetAgentModel(path, "worker", "openai/gpt-4o-mini", ""); err != nil {
		t.Fatalf("SetAgentModel no effort: %v", err)
	}
	root = readAgentsJSONMap(t, path)
	worker = decodeAgentEntry(t, root, "worker")
	if worker["model"] != "openai/gpt-4o-mini" {
		t.Errorf("worker model after no-effort = %v", worker["model"])
	}
	if _, ok := worker["thinking"]; ok {
		t.Errorf("thinking must be removed: %v", worker)
	}

	// Reset удаляет model/thinking, сохраняя остальные поля и запись агента.
	if err := SetAgentModel(path, "worker", "openai/gpt-4o-mini", "high"); err != nil {
		t.Fatal(err)
	}
	if err := ResetAgentModel(path, "worker"); err != nil {
		t.Fatalf("ResetAgentModel: %v", err)
	}
	root = readAgentsJSONMap(t, path)
	worker = decodeAgentEntry(t, root, "worker")
	if _, ok := worker["model"]; ok {
		t.Errorf("model must be removed: %v", worker)
	}
	if _, ok := worker["thinking"]; ok {
		t.Errorf("thinking must be removed: %v", worker)
	}
	if worker["description"] != "Worker desc" || worker["system"] != "Worker system" {
		t.Errorf("worker fields lost on reset: %v", worker)
	}
	// Reset агента, у которого были только model/thinking, удаляет запись из agents.
	if err := SetAgentModel(path, "onlymodel", "openai/gpt-4o-mini", "high"); err != nil {
		t.Fatal(err)
	}
	if err := ResetAgentModel(path, "onlymodel"); err != nil {
		t.Fatalf("reset onlymodel: %v", err)
	}
	root = readAgentsJSONMap(t, path)
	if entry := decodeAgentEntry(t, root, "onlymodel"); entry != nil {
		t.Errorf("empty agent entry must be removed: %v", entry)
	}
	// Reset отсутствующего агента/файла — no-op.
	if err := ResetAgentModel(path, "ghost"); err != nil {
		t.Errorf("reset ghost: %v", err)
	}
	missing := filepath.Join(t.TempDir(), "agents.json")
	if err := ResetAgentModel(missing, "worker"); err != nil {
		t.Errorf("reset missing file: %v", err)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Errorf("reset missing file must not create it: %v", err)
	}
}

func TestSetAgentModelCreatesFileAndRejectsInvalid(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "agents.json")
	if err := SetAgentModel(path, "build", "openai/gpt-4o-mini", "medium"); err != nil {
		t.Fatalf("SetAgentModel new file: %v", err)
	}
	root := readAgentsJSONMap(t, path)
	build := decodeAgentEntry(t, root, "build")
	if build["model"] != "openai/gpt-4o-mini" || build["thinking"] != "medium" {
		t.Errorf("build entry = %v", build)
	}

	if err := SetAgentModel("", "build", "openai/x", ""); err == nil {
		t.Error("empty path must fail")
	}
	if err := ResetAgentModel("", "build"); err == nil {
		t.Error("reset empty path must fail")
	}
	if err := SetAgentModel(path, "", "openai/x", ""); err == nil {
		t.Error("empty agent id must fail")
	}
	if err := SetAgentModel(path, "build", "", ""); err == nil {
		t.Error("empty model must fail")
	}
	if err := SetAgentModel(path, "build", "openai/x", "extreme"); err == nil {
		t.Error("invalid effort must fail")
	}

	bad := filepath.Join(t.TempDir(), "agents.json")
	if err := os.WriteFile(bad, []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SetAgentModel(bad, "worker", "openai/x", ""); err == nil {
		t.Error("invalid JSON must fail on set")
	}
	if err := ResetAgentModel(bad, "worker"); err == nil {
		t.Error("invalid JSON must fail on reset")
	}
	if data, _ := os.ReadFile(bad); string(data) != "{broken" {
		t.Errorf("invalid file was modified: %q", data)
	}
}
