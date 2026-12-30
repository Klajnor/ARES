package roles

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSetAgentSystemPromptWritesPreservesAndResets: запись system сохраняет прочие
// поля/агентов и default_agent, нормализует CRLF→LF, пустой/пробельный текст удаляет
// override (и опустевшую запись), отсутствие файла — no-op на сброс и создание на запись.
func TestSetAgentSystemPromptWritesPreservesAndResets(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	dir := t.TempDir()
	path := writeAgents(t, dir, `{"default_agent":"orchestrator_smart","agents":{"worker":{"model":"deepseek/deepseek-chat","thinking":"high","description":"keep"},"reviewer":{"model":"deepseek/deepseek-chat"}}}`)

	if err := SetAgentSystemPrompt(path, "worker", "You are custom.\r\nBe brief."); err != nil {
		t.Fatalf("SetAgentSystemPrompt: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	for _, want := range []string{`"system": "You are custom.\nBe brief."`, `"thinking": "high"`, `"description": "keep"`, `"default_agent": "orchestrator_smart"`, `"reviewer"`, `"model": "deepseek/deepseek-chat"`} {
		if !strings.Contains(s, want) {
			t.Errorf("agents.json missing %s:\n%s", want, s)
		}
	}
	if strings.Contains(s, `\r`) {
		t.Errorf("CRLF not normalized:\n%s", s)
	}
	rc := load(t, dir, map[string]string{})
	if got := rc.Role("worker").SystemPrompt; got != "You are custom.\nBe brief." {
		t.Errorf("worker SystemPrompt = %q", got)
	}
	if rc.Primary != "orchestrator_smart" {
		t.Errorf("default_agent/Primary = %q", rc.Primary)
	}
	if rv := rc.Role("reviewer"); rv == nil || rv.SystemPrompt != "" || rv.Model != "deepseek-chat" {
		t.Errorf("reviewer changed: %+v", rv)
	}

	// Обновление: повторный вызов перезаписывает system, остальное сохранено.
	if err := SetAgentSystemPrompt(path, "worker", "Second custom prompt."); err != nil {
		t.Fatalf("SetAgentSystemPrompt update: %v", err)
	}
	raw, _ = os.ReadFile(path)
	s = string(raw)
	if !strings.Contains(s, `"system": "Second custom prompt."`) || strings.Contains(s, "You are custom.") {
		t.Errorf("system not updated:\n%s", s)
	}
	for _, want := range []string{`"thinking": "high"`, `"description": "keep"`} {
		if !strings.Contains(s, want) {
			t.Errorf("update lost %s:\n%s", want, s)
		}
	}
	if got := load(t, dir, map[string]string{}).Role("worker").SystemPrompt; got != "Second custom prompt." {
		t.Errorf("worker SystemPrompt after update = %q", got)
	}

	// Сброс пустой строкой: system удалён, остальные поля записи сохранены.
	if err := SetAgentSystemPrompt(path, "worker", ""); err != nil {
		t.Fatalf("SetAgentSystemPrompt reset: %v", err)
	}
	raw, _ = os.ReadFile(path)
	s = string(raw)
	if strings.Contains(s, `"system"`) {
		t.Errorf("worker system not removed:\n%s", s)
	}
	for _, want := range []string{`"model": "deepseek/deepseek-chat"`, `"thinking": "high"`, `"description": "keep"`} {
		if !strings.Contains(s, want) {
			t.Errorf("reset lost %s:\n%s", want, s)
		}
	}
	if got := load(t, dir, map[string]string{}).Role("worker").SystemPrompt; got != "" {
		t.Errorf("worker SystemPrompt after reset = %q", got)
	}

	// Запись только из system: пробельный сброс удаляет запись целиком.
	dir2 := t.TempDir()
	onlySystem := writeAgents(t, dir2, `{"agents":{}}`)
	if err := SetAgentSystemPrompt(onlySystem, "plan", "X"); err != nil {
		t.Fatalf("SetAgentSystemPrompt plan: %v", err)
	}
	raw, _ = os.ReadFile(onlySystem)
	s = string(raw)
	if !strings.Contains(s, `"plan"`) || !strings.Contains(s, `"system": "X"`) {
		t.Errorf("plan system not written:\n%s", s)
	}
	if err := SetAgentSystemPrompt(onlySystem, "plan", "   \n\t "); err != nil {
		t.Fatalf("SetAgentSystemPrompt plan whitespace reset: %v", err)
	}
	raw, _ = os.ReadFile(onlySystem)
	if strings.Contains(string(raw), `"plan"`) {
		t.Errorf("plan entry not removed on whitespace reset:\n%s", raw)
	}

	// Нет файла: сброс — no-op (файл не создаётся).
	missingDir := t.TempDir()
	missing := filepath.Join(missingDir, "agents.json")
	if err := SetAgentSystemPrompt(missing, "worker", ""); err != nil {
		t.Fatalf("SetAgentSystemPrompt missing reset: %v", err)
	}
	if _, err := os.Stat(missing); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing agents.json must not be created on reset: err=%v", err)
	}
	// Нет файла: запись создаёт файл (2-space) и валиден для Load.
	if err := SetAgentSystemPrompt(missing, "worker", "custom"); err != nil {
		t.Fatalf("SetAgentSystemPrompt missing set: %v", err)
	}
	raw, err = os.ReadFile(missing)
	if err != nil {
		t.Fatalf("agents.json not created: %v", err)
	}
	s = string(raw)
	if !strings.Contains(s, `"system": "custom"`) || !strings.Contains(s, "\n  \"agents\"") {
		t.Errorf("created agents.json content/format:\n%s", s)
	}
	rc = load(t, missingDir, map[string]string{})
	if got := rc.Role("worker").SystemPrompt; got != "custom" {
		t.Errorf("worker SystemPrompt after create = %q", got)
	}

	// Ошибки валидации: пустой path/agentID, битый JSON — файл не изменяется.
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		p    string
		id   string
		want string
	}{
		{"empty path", "  ", "worker", "empty agents.json path"},
		{"empty agent id", path, "  ", "empty agent id"},
	} {
		if err := SetAgentSystemPrompt(tc.p, tc.id, "x"); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want contains %q", tc.name, err, tc.want)
		}
	}
	brokenDir := t.TempDir()
	broken := writeAgents(t, brokenDir, `{"agents": {"worker": {`)
	if err := SetAgentSystemPrompt(broken, "worker", "custom"); err == nil {
		t.Error("expected error on broken JSON")
	}
	rawBroken, _ := os.ReadFile(broken)
	if string(rawBroken) != `{"agents": {"worker": {` {
		t.Errorf("broken agents.json modified:\n%s", rawBroken)
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Errorf("agents.json changed on validation errors:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

// TestAgentSystemPromptPreservedByModelAndFallbackEdits: правки model/fallback не
// затирают поле system (и наоборот).
func TestAgentSystemPromptPreservedByModelAndFallbackEdits(t *testing.T) {
	dir := t.TempDir()
	path := writeAgents(t, dir, `{"agents":{"worker":{"model":"openai/gpt-4o-mini","system":"old","thinking":"low","fallback":["deepseek/deepseek-flash"],"description":"d"}}}`)
	if err := SetAgentModel(path, "worker", "openai/gpt-4o", "high"); err != nil {
		t.Fatalf("SetAgentModel: %v", err)
	}
	if err := SetAgentFallback(path, "worker", []string{"deepseek/deepseek-flash"}); err != nil {
		t.Fatalf("SetAgentFallback: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Agents map[string]map[string]any `json:"agents"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("agents.json invalid: %v\n%s", err, raw)
	}
	worker := doc.Agents["worker"]
	if worker["system"] != "old" || worker["model"] != "openai/gpt-4o" || worker["thinking"] != "high" || worker["description"] != "d" {
		t.Errorf("worker entry after model/fallback edits = %v", worker)
	}
}
