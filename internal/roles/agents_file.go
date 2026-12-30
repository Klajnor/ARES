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
