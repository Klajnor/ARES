package roles

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAddAgentAndDeleteAgent: AddAgent пишет каноническую запись agents.<id> (CRLF→LF в
// system, прочие поля сохраняются), валидирует id/mode/system/tools/model; DeleteAgent
// удаляет запись, builtin не удаляет (no-op при отсутствии файла/записи).
func TestAddAgentAndDeleteAgent(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	dir := t.TempDir()
	path := filepath.Join(dir, "agents.json")

	if err := AddAgent(path, AddAgentInput{
		ID:          "helper",
		Description: "Helper agent",
		Mode:        ModeSubagent,
		Model:       "deepseek/deepseek-flash",
		System:      "You are helper.\r\nBe brief.",
		Tools:       []string{"grep", "glob"},
	}); err != nil {
		t.Fatalf("AddAgent helper: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	for _, want := range []string{
		`"mode": "subagent"`,
		`"description": "Helper agent"`,
		`"model": "deepseek/deepseek-flash"`,
		`"system": "You are helper.\nBe brief."`,
		`"tools"`,
		`"grep"`,
		`"glob"`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("agents.json missing %s:\n%s", want, s)
		}
	}
	if strings.Contains(s, `\r`) {
		t.Errorf("CRLF not normalized in system:\n%s", s)
	}
	rc := load(t, dir, map[string]string{})
	h := rc.Role("helper")
	if h == nil {
		t.Fatalf("helper not loaded: %v", rc.Order)
	}
	if h.Mode != ModeSubagent || h.Builtin || h.CanDelegate {
		t.Errorf("helper mode/builtin/canDelegate = %q/%v/%v", h.Mode, h.Builtin, h.CanDelegate)
	}
	if h.SystemPrompt != "You are helper.\nBe brief." {
		t.Errorf("helper SystemPrompt = %q", h.SystemPrompt)
	}
	if h.Model != "deepseek-flash" {
		t.Errorf("helper Model = %q", h.Model)
	}
	if strings.Join(h.Tools, ",") != "grep,glob" {
		t.Errorf("helper Tools = %v", h.Tools)
	}

	// can_delegate true + mode all + ["*"]
	if err := AddAgent(path, AddAgentInput{
		ID: "boss", Mode: ModeAll, System: "You are boss.", Tools: []string{WildcardTools}, CanDelegate: true,
	}); err != nil {
		t.Fatalf("AddAgent boss: %v", err)
	}
	raw, _ = os.ReadFile(path)
	s = string(raw)
	for _, want := range []string{`"can_delegate": true`, `"mode": "all"`, `"*"`} {
		if !strings.Contains(s, want) {
			t.Errorf("agents.json missing %s:\n%s", want, s)
		}
	}
	rc = load(t, dir, map[string]string{})
	boss := rc.Role("boss")
	if boss == nil || !boss.CanDelegate || !boss.ToolsWildcard {
		t.Fatalf("boss = %+v", boss)
	}
	foundWorker := false
	for _, name := range boss.DelegateTo {
		if name == "worker" {
			foundWorker = true
		}
	}
	if !foundWorker {
		t.Errorf("boss DelegateTo = %v, want worker", boss.DelegateTo)
	}

	// Ошибки валидации; файл после них не изменяется.
	beforeRaw, _ := os.ReadFile(path)
	cases := []struct {
		name string
		in   AddAgentInput
		want string
	}{
		{"builtin id", AddAgentInput{ID: "worker", Mode: ModePrimary, System: "S", Tools: []string{"*"}}, "built-in"},
		{"duplicate id", AddAgentInput{ID: "helper", Mode: ModePrimary, System: "S", Tools: []string{"*"}}, "already exists"},
		{"empty id", AddAgentInput{ID: "", Mode: ModePrimary, System: "S", Tools: []string{"*"}}, "invalid agent name"},
		{"space id", AddAgentInput{ID: "bad id", Mode: ModePrimary, System: "S", Tools: []string{"*"}}, "invalid agent name"},
		{"slash id", AddAgentInput{ID: "a/b", Mode: ModePrimary, System: "S", Tools: []string{"*"}}, "invalid agent name"},
		{"bad mode", AddAgentInput{ID: "fresh", Mode: "weird", System: "S", Tools: []string{"*"}}, "invalid mode"},
		{"empty system", AddAgentInput{ID: "fresh", Mode: ModePrimary, System: "  \n", Tools: []string{"*"}}, "system is required"},
		{"nil tools", AddAgentInput{ID: "fresh", Mode: ModePrimary, System: "S"}, "tools is required"},
		{"empty tools", AddAgentInput{ID: "fresh", Mode: ModePrimary, System: "S", Tools: []string{}}, "tools is required"},
		{"empty tool name", AddAgentInput{ID: "fresh", Mode: ModePrimary, System: "S", Tools: []string{""}}, "empty tool"},
		{"delegate in tools", AddAgentInput{ID: "fresh", Mode: ModePrimary, System: "S", Tools: []string{"delegate"}}, "must not be listed in tools"},
	}
	for _, tc := range cases {
		err := AddAgent(path, tc.in)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want contains %q", tc.name, err, tc.want)
		}
	}
	if err := AddAgent("", AddAgentInput{ID: "fresh", Mode: ModePrimary, System: "S", Tools: []string{"*"}}); err == nil || !strings.Contains(err.Error(), "empty agents.json path") {
		t.Errorf("empty path err = %v", err)
	}
	afterRaw, _ := os.ReadFile(path)
	if string(afterRaw) != string(beforeRaw) {
		t.Errorf("failed AddAgent calls changed agents.json:\n%s", afterRaw)
	}

	// Прочие данные сохраняются: default_agent и чужие поля/агенты.
	dir2 := t.TempDir()
	path2 := writeAgents(t, dir2, `{"default_agent":"orchestrator_smart","agents":{"other":{"mode":"subagent","system":"S","tools":["*"],"description":"keep"}}}`)
	if err := AddAgent(path2, AddAgentInput{ID: "third", Mode: ModePrimary, System: "You are third.", Tools: []string{"self_read"}}); err != nil {
		t.Fatalf("AddAgent third: %v", err)
	}
	raw2, _ := os.ReadFile(path2)
	s2 := string(raw2)
	for _, want := range []string{`"default_agent": "orchestrator_smart"`, `"other"`, `"description": "keep"`, `"third"`, `"You are third."`} {
		if !strings.Contains(s2, want) {
			t.Errorf("agents.json missing %s:\n%s", want, s2)
		}
	}
	rc2 := load(t, dir2, map[string]string{})
	if rc2.Role("other") == nil || rc2.Role("third") == nil {
		t.Errorf("agents after AddAgent: %v", rc2.Order)
	}

	// DeleteAgent: удаление (true, nil), no-op повторно/без файла (false, nil),
	// builtin/пустые аргументы запрещены (false, err).
	if deleted, err := DeleteAgent(path, "helper"); err != nil || !deleted {
		t.Fatalf("DeleteAgent helper = %v, %v", deleted, err)
	}
	raw, _ = os.ReadFile(path)
	s = string(raw)
	if strings.Contains(s, "helper") {
		t.Errorf("helper not removed:\n%s", s)
	}
	if !strings.Contains(s, `"boss"`) {
		t.Errorf("boss removed with helper:\n%s", s)
	}
	if deleted, err := DeleteAgent(path, "helper"); err != nil || deleted {
		t.Errorf("repeat DeleteAgent = %v, %v (want false, nil)", deleted, err)
	}
	missing := filepath.Join(t.TempDir(), "agents.json")
	if deleted, err := DeleteAgent(missing, "ghost"); err != nil || deleted {
		t.Errorf("DeleteAgent missing file = %v, %v (want false, nil)", deleted, err)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Errorf("DeleteAgent created agents.json: %v", err)
	}
	if deleted, err := DeleteAgent(path, "worker"); err == nil || deleted || !strings.Contains(err.Error(), "cannot be deleted") {
		t.Errorf("DeleteAgent builtin = %v, %v", deleted, err)
	}
	if deleted, err := DeleteAgent(path, ""); err == nil || deleted || !strings.Contains(err.Error(), "empty agent id") {
		t.Errorf("DeleteAgent empty id = %v, %v", deleted, err)
	}
	if deleted, err := DeleteAgent("", "x"); err == nil || deleted || !strings.Contains(err.Error(), "empty agents.json path") {
		t.Errorf("DeleteAgent empty path = %v, %v", deleted, err)
	}
	rc = load(t, dir, map[string]string{})
	if rc.Role("helper") != nil || rc.Role("boss") == nil {
		t.Errorf("roles after delete: %v", rc.Order)
	}

	// RU-локализация ошибок.
	t.Setenv("ARES_LANG", "ru")
	if err := AddAgent(path, AddAgentInput{ID: "worker", Mode: ModePrimary, System: "S", Tools: []string{"*"}}); err == nil || !strings.Contains(err.Error(), "встроенный") {
		t.Errorf("RU builtin AddAgent err = %v", err)
	}
	if deleted, err := DeleteAgent(path, "worker"); err == nil || deleted || !strings.Contains(err.Error(), "нельзя удалить") {
		t.Errorf("RU DeleteAgent builtin = %v, %v", deleted, err)
	}
}

// TestValidateNewAgentIDAndToolPresets: валидация id (формат/builtin/занятость) и
// готовые наборы тулов (копии срезов).
func TestValidateNewAgentIDAndToolPresets(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	dir := t.TempDir()
	path := filepath.Join(dir, "agents.json")
	if err := ValidateNewAgentID(path, "cool"); err != nil {
		t.Errorf("ValidateNewAgentID cool: %v", err)
	}
	if err := ValidateNewAgentID(path, "worker"); err == nil || !strings.Contains(err.Error(), "built-in") {
		t.Errorf("ValidateNewAgentID worker err = %v", err)
	}
	if err := AddAgent(path, AddAgentInput{ID: "cool", Mode: ModeSubagent, System: "You are cool.", Tools: []string{"*"}}); err != nil {
		t.Fatalf("AddAgent cool: %v", err)
	}
	if err := ValidateNewAgentID(path, "cool"); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("ValidateNewAgentID existing err = %v", err)
	}
	if !IsBuiltinAgent("worker") || !IsBuiltinAgent("explore") || IsBuiltinAgent("cool") {
		t.Errorf("IsBuiltinAgent mismatch")
	}

	presets := ToolPresets()
	var ids []string
	byID := map[string][]string{}
	for _, p := range presets {
		ids = append(ids, p.ID)
		byID[p.ID] = p.Tools
	}
	if strings.Join(ids, ",") != "worker,reviewer,explore,all" {
		t.Errorf("ToolPresets ids = %v", ids)
	}
	if len(byID["all"]) != 1 || byID["all"][0] != WildcardTools {
		t.Errorf("all preset = %v", byID["all"])
	}
	hasEdit, hasShell := false, false
	for _, name := range byID["worker"] {
		if name == "edit" {
			hasEdit = true
		}
		if name == "shell_exec" {
			hasShell = true
		}
	}
	if !hasEdit || !hasShell {
		t.Errorf("worker preset missing edit/shell_exec: %v", byID["worker"])
	}
	if got := strings.Join(byID["explore"], ","); got != "grep,glob,self_list,self_read,workspace_list,workspace_read,self_log,self_diff" {
		t.Errorf("explore preset = %q", got)
	}
	// Мутация возвращённого среза не влияет на следующие вызовы.
	byID["worker"][0] = "mutated"
	byID["explore"][0] = "mutated"
	again := ToolPresets()
	for _, p := range again {
		if p.ID == "worker" && p.Tools[0] == "mutated" {
			t.Errorf("ToolPresets shares worker slice")
		}
		if p.ID == "explore" && p.Tools[0] == "mutated" {
			t.Errorf("ToolPresets shares explore slice")
		}
	}
}
