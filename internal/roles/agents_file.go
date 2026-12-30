package roles

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"ares/internal/config"
	"ares/internal/fsutil"
	"ares/internal/i18n"
)

// AgentsFilePath возвращает путь к agents.json по правилам загрузки:
// ARES_AGENTS_FILE (обязан существовать; относительный — от settingsDir) →
// <settingsDir>/agents.json → <dataDir>/agents.json. Если файла нет, возвращает
// путь для создания <settingsDir>/agents.json и exists=false.
func AgentsFilePath(settingsDir, dataDir string, env map[string]string) (path string, exists bool, err error) {
	if raw := strings.TrimSpace(env["ARES_AGENTS_FILE"]); raw != "" {
		p := raw
		if !filepath.IsAbs(p) && strings.TrimSpace(settingsDir) != "" {
			p = filepath.Join(settingsDir, p)
		}
		info, statErr := os.Stat(p)
		if statErr != nil || info.IsDir() {
			return "", false, errors.New(i18n.T(i18n.FromEnv(env), "roles.error.agentsFileMissing", raw, p))
		}
		return p, true, nil
	}
	if strings.TrimSpace(settingsDir) != "" {
		p := filepath.Join(settingsDir, "agents.json")
		if info, statErr := os.Stat(p); statErr == nil && !info.IsDir() {
			return p, true, nil
		}
	}
	if strings.TrimSpace(dataDir) != "" {
		p := filepath.Join(dataDir, "agents.json")
		if info, statErr := os.Stat(p); statErr == nil && !info.IsDir() {
			return p, true, nil
		}
	}
	if strings.TrimSpace(settingsDir) == "" {
		if strings.TrimSpace(dataDir) == "" {
			return "", false, errors.New("roles: empty settings dir")
		}
		return filepath.Join(dataDir, "agents.json"), false, nil
	}
	return filepath.Join(settingsDir, "agents.json"), false, nil
}

func readAgentsFileMap(path string) (map[string]json.RawMessage, map[string]map[string]json.RawMessage, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]json.RawMessage{}, map[string]map[string]json.RawMessage{}, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, nil, err
	}
	if root == nil {
		root = map[string]json.RawMessage{}
	}
	agents := map[string]map[string]json.RawMessage{}
	if raw, ok := root["agents"]; ok && len(bytes.TrimSpace(raw)) > 0 && string(bytes.TrimSpace(raw)) != "null" {
		if err := json.Unmarshal(raw, &agents); err != nil {
			return nil, nil, err
		}
		if agents == nil {
			agents = map[string]map[string]json.RawMessage{}
		}
	}
	return root, agents, nil
}

func writeAgentsFileMap(path string, root map[string]json.RawMessage, agents map[string]map[string]json.RawMessage) error {
	rawAgents, err := json.Marshal(agents)
	if err != nil {
		return err
	}
	root["agents"] = rawAgents
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(root); err != nil {
		return err
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return fsutil.WriteFileAtomic(path, buf.Bytes(), 0o644)
}

// CanonicalAgentsContent перекодирует содержимое agents.json: отступ 2 пробела,
// без HTML-экранирования, с завершающим переводом строки.
func CanonicalAgentsContent(content []byte) ([]byte, error) {
	var doc any
	if err := json.Unmarshal(content, &doc); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// WriteAgentsContent канонически записывает agents.json атомарно (создаёт каталог назначения).
func WriteAgentsContent(path string, content []byte) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("roles: empty agents.json path")
	}
	canonical, err := CanonicalAgentsContent(content)
	if err != nil {
		return err
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return fsutil.WriteFileAtomic(path, canonical, 0o644)
}

// SetAgentModel записывает модели/усердие агента в agents.json, сохраняя
// остальные поля и записи. model — строка вида "preset/model"; effort пусто —
// поле thinking удаляется, иначе пишется значение уровня.
func SetAgentModel(path, agentID, model, effort string) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("roles: empty agents.json path")
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return errors.New("roles: empty agent id")
	}
	model = strings.TrimSpace(model)
	if model == "" {
		return errors.New("roles: empty model")
	}
	effort = strings.ToLower(strings.TrimSpace(effort))
	if effort != "" && !config.ValidReasoningEffort(effort) {
		return errors.New("roles: invalid reasoning effort " + effort)
	}
	root, agents, err := readAgentsFileMap(path)
	if err != nil {
		return err
	}
	entry := agents[agentID]
	if entry == nil {
		entry = map[string]json.RawMessage{}
	}
	rawModel, err := json.Marshal(model)
	if err != nil {
		return err
	}
	entry["model"] = rawModel
	if effort != "" {
		rawEffort, err := json.Marshal(effort)
		if err != nil {
			return err
		}
		entry["thinking"] = rawEffort
	} else {
		delete(entry, "thinking")
	}
	agents[agentID] = entry
	return writeAgentsFileMap(path, root, agents)
}

// SetAgentFallback записывает цепочку резервных моделей агента в agents.json
// ("preset/model" / "model" / с "#effort"), сохраняя остальные поля и записи.
// Валидация: непустые спецификации, без дублей, не больше 8. Пустой список удаляет
// поле fallback (и пустую запись агента); если файла нет — no-op (файл не создаётся).
func SetAgentFallback(path, agentID string, fallback []string) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("roles: empty agents.json path")
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return errors.New("roles: empty agent id")
	}
	lang := i18n.Lang()
	clean := make([]string, 0, len(fallback))
	seen := make(map[string]bool, len(fallback))
	for _, spec := range fallback {
		spec = strings.TrimSpace(spec)
		if spec == "" {
			return errors.New(i18n.T(lang, "roles.error.modelSpec", agentID))
		}
		if seen[spec] {
			return errors.New(i18n.T(lang, "roles.error.agentFallbackDuplicate", agentID, spec))
		}
		seen[spec] = true
		clean = append(clean, spec)
	}
	if len(clean) > 8 {
		return errors.New(i18n.T(lang, "roles.error.agentFallbackTooLong", agentID, len(clean)))
	}
	if len(clean) == 0 {
		if _, err := os.Stat(path); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		root, agents, err := readAgentsFileMap(path)
		if err != nil {
			return err
		}
		entry, ok := agents[agentID]
		if !ok {
			return nil
		}
		if _, has := entry["fallback"]; !has {
			return nil
		}
		delete(entry, "fallback")
		if len(entry) == 0 {
			delete(agents, agentID)
		} else {
			agents[agentID] = entry
		}
		return writeAgentsFileMap(path, root, agents)
	}
	root, agents, err := readAgentsFileMap(path)
	if err != nil {
		return err
	}
	entry := agents[agentID]
	if entry == nil {
		entry = map[string]json.RawMessage{}
	}
	rawFallback, err := json.Marshal(clean)
	if err != nil {
		return err
	}
	entry["fallback"] = rawFallback
	agents[agentID] = entry
	return writeAgentsFileMap(path, root, agents)
}

// ResetAgentModel удаляет явные model и thinking агента из agents.json,
// сохраняя остальные поля/агенты. Если файла нет или записей не было — no-op.
func ResetAgentModel(path, agentID string) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("roles: empty agents.json path")
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return errors.New("roles: empty agent id")
	}
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	root, agents, err := readAgentsFileMap(path)
	if err != nil {
		return err
	}
	entry, ok := agents[agentID]
	if !ok {
		return nil
	}
	changed := false
	if _, ok := entry["model"]; ok {
		delete(entry, "model")
		changed = true
	}
	if _, ok := entry["thinking"]; ok {
		delete(entry, "thinking")
		changed = true
	}
	if !changed {
		return nil
	}
	if len(entry) == 0 {
		delete(agents, agentID)
	} else {
		agents[agentID] = entry
	}
	return writeAgentsFileMap(path, root, agents)
}

// SetAgentSystemPrompt записывает пользовательский системный промпт агента
// (agents.<id>.system) в agents.json, сохраняя остальные поля и записи. Переводы строк
// нормализуются в "\n". Пустая строка (или только пробелы) удаляет override (и запись
// агента, если она опустела); если файла нет — no-op (файл не создаётся).
func SetAgentSystemPrompt(path, agentID, prompt string) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("roles: empty agents.json path")
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return errors.New("roles: empty agent id")
	}
	prompt = strings.ReplaceAll(prompt, "\r\n", "\n")
	if strings.TrimSpace(prompt) == "" {
		if _, err := os.Stat(path); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		root, agents, err := readAgentsFileMap(path)
		if err != nil {
			return err
		}
		entry, ok := agents[agentID]
		if !ok {
			return nil
		}
		if _, has := entry["system"]; !has {
			return nil
		}
		delete(entry, "system")
		if len(entry) == 0 {
			delete(agents, agentID)
		} else {
			agents[agentID] = entry
		}
		return writeAgentsFileMap(path, root, agents)
	}
	root, agents, err := readAgentsFileMap(path)
	if err != nil {
		return err
	}
	entry := agents[agentID]
	if entry == nil {
		entry = map[string]json.RawMessage{}
	}
	rawPrompt, err := json.Marshal(prompt)
	if err != nil {
		return err
	}
	entry["system"] = rawPrompt
	agents[agentID] = entry
	return writeAgentsFileMap(path, root, agents)
}

// IsBuiltinAgent сообщает, что имя — встроенный агент (orchestrator_smart, orchestrator,
// build, plan, worker, reviewer, worker-very-smart, explore).
func IsBuiltinAgent(name string) bool {
	_, ok := builtinDefs()[strings.TrimSpace(name)]
	return ok
}

// ToolPreset — готовый набор тулов для нового агента (ID + имена тулов).
type ToolPreset struct {
	ID    string
	Tools []string
}

// ToolPresets возвращает готовые наборы тулов для мастера создания агента: "worker"
// (как worker), "reviewer" (как reviewer), "explore" (как explore), "all" (все тулы:
// ["*"]). Возвращаются копии списков (изменение результата не влияет на следующие вызовы).
func ToolPresets() []ToolPreset {
	return []ToolPreset{
		{ID: "worker", Tools: append([]string(nil), workerTools...)},
		{ID: "reviewer", Tools: append([]string(nil), reviewerTools...)},
		{ID: "explore", Tools: append([]string(nil), exploreTools...)},
		{ID: "all", Tools: []string{WildcardTools}},
	}
}

// ValidateNewAgentID проверяет id нового агента: непустой и без пробелов и «/\» (правила
// agents.json), не встроенный агент, ещё не занятый записью в agents.json. Ошибки
// локализованы (i18n.Lang()); пустой path — ошибка.
func ValidateNewAgentID(path, id string) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("roles: empty agents.json path")
	}
	id = strings.TrimSpace(id)
	lang := i18n.Lang()
	if id == "" || strings.ContainsAny(id, " \t\r\n/\\") {
		return errors.New(i18n.T(lang, "roles.error.agentName", id))
	}
	if IsBuiltinAgent(id) {
		return errors.New(i18n.T(lang, "roles.error.agentIDBuiltin", id))
	}
	_, agents, err := readAgentsFileMap(path)
	if err != nil {
		return err
	}
	if _, exists := agents[id]; exists {
		return errors.New(i18n.T(lang, "roles.error.agentIDExists", id))
	}
	return nil
}

// AddAgentInput — параметры нового агента для AddAgent.
type AddAgentInput struct {
	ID          string
	Description string
	Mode        string   // primary | subagent | all; пусто → primary
	Model       string   // "" — наследовать глобальную модель; иначе "preset/model" или "preset/model#effort"
	System      string   // обязателен (непустой)
	Tools       []string // обязателен: список имён тулов или ["*"]
	CanDelegate bool
	Hidden      bool
}

// AddAgent добавляет нового агента agents.<id> в agents.json (каноническая 2-space
// запись, атомарно, сохраняет прочие поля/агентов/default_agent; создаёт файл при
// отсутствии). Валидация до записи: id (ValidateNewAgentID), mode (ValidMode), непустой
// system (CRLF→LF), непустой tools (без пустых имён и без delegate), model
// (parseModelString при непустой).
//
// Контракт: существование пресета/модели AddAgent НЕ проверяет (только формат
// спецификации модели через parseModelString), как и существование имён тулов. Полную
// проверку результата (strict-схема agents.json, существование пресета/модели и тулов,
// слияние с builtin/legacy roles.json) выполняют roles.Load и ValidateAgentsContent
// (TUI вызывает ValidateAgentsContent до reload).
func AddAgent(path string, in AddAgentInput) error {
	if err := ValidateNewAgentID(path, in.ID); err != nil {
		return err
	}
	id := strings.TrimSpace(in.ID)
	lang := i18n.Lang()
	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	if mode == "" {
		mode = ModePrimary
	}
	if !ValidMode(mode) {
		return errors.New(i18n.T(lang, "roles.error.agentMode", id, mode))
	}
	system := strings.ReplaceAll(in.System, "\r\n", "\n")
	if strings.TrimSpace(system) == "" {
		return errors.New(i18n.T(lang, "roles.error.agentSystem", id))
	}
	if len(in.Tools) == 0 {
		return errors.New(i18n.T(lang, "roles.error.agentTools", id))
	}
	toolList := make([]string, 0, len(in.Tools))
	for _, name := range in.Tools {
		name = strings.TrimSpace(name)
		if name == "" {
			return errors.New(i18n.T(lang, "roles.error.emptyTool", id))
		}
		if name == DelegateToolName {
			return errors.New(i18n.T(lang, "roles.error.delegateInTools", id, DelegateToolName))
		}
		toolList = append(toolList, name)
	}
	model := strings.TrimSpace(in.Model)
	if model != "" {
		if _, err := parseModelString(model, id, lang); err != nil {
			return err
		}
	}
	root, agents, err := readAgentsFileMap(path)
	if err != nil {
		return err
	}
	rawString := func(v string) json.RawMessage {
		raw, _ := json.Marshal(v)
		return raw
	}
	entry := map[string]json.RawMessage{
		"mode":   rawString(mode),
		"system": rawString(system),
		"tools":  mustJSON(toolList),
	}
	if desc := strings.TrimSpace(in.Description); desc != "" {
		entry["description"] = rawString(desc)
	}
	if model != "" {
		entry["model"] = rawString(model)
	}
	if in.CanDelegate {
		entry["can_delegate"] = json.RawMessage("true")
	}
	if in.Hidden {
		entry["hidden"] = json.RawMessage("true")
	}
	agents[id] = entry
	return writeAgentsFileMap(path, root, agents)
}

// mustJSON кодирует значение в JSON-строку RawMessage (для списка тулов).
func mustJSON(v any) json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage("null")
	}
	return raw
}

// DeleteAgent удаляет запись агента agents.<id> из agents.json (прочие поля/агенты
// сохраняются) и сообщает, была ли запись реально удалена: true — запись удалена и файл
// перезаписан; false, nil — no-op (файла или записи нет, файл не создаётся/не меняется;
// так вызывающий отличает legacy-роль из roles.json, которой в agents.json нет).
// Встроенного агента удалить нельзя (roles.error.agentBuiltinDelete); ошибки (пустой
// path, пустой id, builtin, чтение/запись) возвращаются как прежде.
func DeleteAgent(path, agentID string) (bool, error) {
	if strings.TrimSpace(path) == "" {
		return false, errors.New("roles: empty agents.json path")
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return false, errors.New("roles: empty agent id")
	}
	if IsBuiltinAgent(agentID) {
		return false, errors.New(i18n.T(i18n.Lang(), "roles.error.agentBuiltinDelete", agentID))
	}
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	root, agents, err := readAgentsFileMap(path)
	if err != nil {
		return false, err
	}
	if _, ok := agents[agentID]; !ok {
		return false, nil
	}
	delete(agents, agentID)
	if err := writeAgentsFileMap(path, root, agents); err != nil {
		return false, err
	}
	return true, nil
}
