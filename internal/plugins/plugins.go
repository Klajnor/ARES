package plugins

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"ares/internal/fsutil"
	"ares/internal/security"
	"ares/internal/tools"
)

const (
	maxToolNameLen     = 64
	maxResultRunes     = 30000
	defaultInputSchema = `{"type":"object","properties":{}}`
)

// ToolInfo — инструмент, объявленный плагином в tools/list.
type ToolInfo struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

// Info — описание загруженного плагина (для CLI `ares plugins` и диагностики).
type Info struct {
	ID          string   `json:"id"`
	Name        string   `json:"name,omitempty"`
	Version     string   `json:"version,omitempty"`
	Description string   `json:"description,omitempty"`
	Dir         string   `json:"dir"`
	Tools       []string `json:"tools"` // ARES-имена plugin_<id>_<tool>
	Prompt      bool     `json:"prompt"`
}

// Manager держит подключения всех загруженных плагинов.
type Manager struct {
	clients  []*Client
	tools    []tools.Tool
	prompts  []string
	infos    []Info
	warnings []string

	closeOnce sync.Once
	closeErr  error
}

// initMeta — опциональные метаданные из ответа initialize.
type initMeta struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
}

type pluginEntry struct {
	client *Client
	info   Info
	tools  []tools.Tool
	prompt string
}

// ConnectAll обнаруживает плагины в <settingsDir>/plugins и подключается к каждому
// в порядке id. Сбой отдельного плагина попадает в warnings (redacted-текст с
// префиксом "plugin <id>: ..."), остальные плагины продолжаются. Возвращаемый
// Manager всегда не-nil.
func ConnectAll(ctx context.Context, settingsDir, version string) (*Manager, []string) {
	if ctx == nil {
		ctx = context.Background()
	}
	m := &Manager{}
	found, warnings := discover(settingsDir)
	used := map[string]bool{}
	for _, d := range found {
		entry, err := connectPlugin(ctx, d, version, used)
		if err != nil {
			warnings = append(warnings, sanitize(err.Error()))
			continue
		}
		m.clients = append(m.clients, entry.client)
		m.infos = append(m.infos, entry.info)
		m.tools = append(m.tools, entry.tools...)
		if entry.prompt != "" {
			m.prompts = append(m.prompts, entry.prompt)
		}
	}
	for i, w := range warnings {
		warnings[i] = sanitize(w)
	}
	m.warnings = append([]string(nil), warnings...)
	return m, warnings
}

// Tools возвращает ARES-инструменты всех загруженных плагинов.
func (m *Manager) Tools() []tools.Tool {
	if m == nil {
		return nil
	}
	return append([]tools.Tool(nil), m.tools...)
}

// Prompts возвращает фрагменты промптов плагинов (redacted, ≤4000 рун) в порядке id.
func (m *Manager) Prompts() []string {
	if m == nil {
		return nil
	}
	out := make([]string, 0, len(m.prompts))
	for _, p := range m.prompts {
		if strings.TrimSpace(p) != "" {
			out = append(out, p)
		}
	}
	return out
}

// Warnings возвращает сырые предупреждения обнаружения/подключения (redacted,
// без префикса "Plugin: ").
func (m *Manager) Warnings() []string {
	if m == nil {
		return nil
	}
	return append([]string(nil), m.warnings...)
}

// Info возвращает описания загруженных плагинов в порядке id.
func (m *Manager) Info() []Info {
	if m == nil {
		return nil
	}
	out := make([]Info, 0, len(m.infos))
	for _, info := range m.infos {
		cp := info
		cp.Tools = append([]string(nil), info.Tools...)
		if cp.Tools == nil {
			cp.Tools = []string{}
		}
		out = append(out, cp)
	}
	return out
}

// Close закрывает все подключения плагинов параллельно; идемпотентно.
func (m *Manager) Close() error {
	if m == nil {
		return nil
	}
	m.closeOnce.Do(func() {
		errs := make([]error, len(m.clients))
		var wg sync.WaitGroup
		for i, c := range m.clients {
			wg.Add(1)
			go func() {
				defer wg.Done()
				errs[i] = c.close()
			}()
		}
		wg.Wait()
		m.closeErr = errors.Join(errs...)
	})
	return m.closeErr
}

// connectPlugin запускает плагин, шлёт initialize, tools/list, prompt и собирает
// инструменты/метаданные. При ошибке процесс закрывается.
func connectPlugin(ctx context.Context, d discovered, version string, used map[string]bool) (*pluginEntry, error) {
	c, err := startClient(d)
	if err != nil {
		return nil, err
	}
	initCtx, cancel := context.WithTimeout(ctx, initTimeout)
	defer cancel()

	v := strings.TrimSpace(version)
	if v == "" {
		v = "dev"
	}
	initReq, err := c.beginRequest("initialize", map[string]any{"client": "ares", "version": v})
	if err != nil {
		_ = c.close()
		return nil, err
	}
	listReq, err := c.beginRequest("tools/list", map[string]any{})
	if err != nil {
		_ = c.close()
		return nil, err
	}
	promptReq, err := c.beginRequest("prompt", map[string]any{})
	if err != nil {
		_ = c.close()
		return nil, err
	}

	raw, err := c.waitRequest(initCtx, "tools/list", listReq)
	if err != nil {
		_ = c.close()
		return nil, err
	}
	infos, err := parseToolsList(c, raw)
	if err != nil {
		_ = c.close()
		return nil, err
	}
	if rerr := c.readError(); rerr != nil {
		_ = c.close()
		return nil, rerr
	}

	// Опциональные ответы initialize и prompt ждём с общим бюджетом optionalTimeout.
	deadline := time.Now().Add(optionalTimeout)
	waitOpt := func(ch chan rpcResponse) (rpcResponse, bool) {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return rpcResponse{}, false
		}
		timer := time.NewTimer(remaining)
		defer timer.Stop()
		select {
		case resp := <-ch:
			return resp, true
		case <-timer.C:
			return rpcResponse{}, false
		}
	}
	var meta initMeta
	if resp, ok := waitOpt(initReq.ch); ok && resp.err == nil {
		_ = json.Unmarshal(resp.result, &meta)
	}
	var promptText string
	if resp, ok := waitOpt(promptReq.ch); ok && resp.err == nil {
		var pr struct {
			Text string `json:"text"`
		}
		if json.Unmarshal(resp.result, &pr) == nil {
			promptText = pr.Text
		}
	}
	c.removePending(initReq.id)
	c.removePending(promptReq.id)
	if rerr := c.readError(); rerr != nil {
		_ = c.close()
		return nil, rerr
	}

	promptText = strings.TrimSpace(fsutil.CutRunes(security.Redact(promptText), MaxPromptRunes))

	name := strings.TrimSpace(meta.Name)
	if name == "" {
		name = strings.TrimSpace(d.Manifest.Name)
	}
	if name == "" {
		name = d.ID
	}
	ver := strings.TrimSpace(meta.Version)
	if ver == "" {
		ver = strings.TrimSpace(d.Manifest.Version)
	}
	desc := strings.TrimSpace(meta.Description)
	if desc == "" {
		desc = strings.TrimSpace(d.Manifest.Description)
	}

	entry := &pluginEntry{client: c, prompt: promptText}
	toolNames := make([]string, 0, len(infos))
	for _, info := range infos {
		tl := convertTool(c, d.ID, info, used)
		entry.tools = append(entry.tools, tl)
		toolNames = append(toolNames, tl.Name)
	}
	entry.info = Info{
		ID:          d.ID,
		Name:        security.Redact(name),
		Version:     security.Redact(ver),
		Description: security.Redact(desc),
		Dir:         d.Dir,
		Tools:       toolNames,
		Prompt:      promptText != "",
	}
	return entry, nil
}

// parseToolsList разбирает result tools/list: JSON-массив ToolInfo или {"tools":[...]}.
// Валидирует имена/схемы, ограничивает число инструментов MaxToolsPerPlugin.
func parseToolsList(c *Client, raw json.RawMessage) ([]ToolInfo, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, c.erf("tools/list: invalid result: empty")
	}
	var list []ToolInfo
	switch trimmed[0] {
	case '[':
		if err := json.Unmarshal(trimmed, &list); err != nil {
			return nil, c.erf("tools/list: invalid result: %v", err)
		}
	case '{':
		var wrap struct {
			Tools []ToolInfo `json:"tools"`
		}
		if err := json.Unmarshal(trimmed, &wrap); err != nil {
			return nil, c.erf("tools/list: invalid result: %v", err)
		}
		list = wrap.Tools
	default:
		return nil, c.erf("tools/list: invalid result: expected an array or object")
	}
	out := make([]ToolInfo, 0, len(list))
	for _, info := range list {
		name := strings.TrimSpace(info.Name)
		if name == "" {
			continue
		}
		params := bytes.TrimSpace(info.Parameters)
		if len(params) == 0 || !json.Valid(params) || params[0] != '{' {
			params = []byte(defaultInputSchema)
		}
		out = append(out, ToolInfo{
			Name:        name,
			Description: info.Description,
			Parameters:  json.RawMessage(params),
		})
		if len(out) >= MaxToolsPerPlugin {
			break
		}
	}
	return out, nil
}

// convertTool превращает ToolInfo плагина в tools.Tool (режим по умолчанию — parallel).
func convertTool(client *Client, pluginID string, info ToolInfo, used map[string]bool) tools.Tool {
	desc := strings.TrimSpace(info.Description)
	if desc == "" {
		desc = fmt.Sprintf("Plugin %s tool %s", pluginID, info.Name)
	}
	schema := json.RawMessage(bytes.TrimSpace(info.Parameters))
	if len(schema) == 0 || !json.Valid(schema) || schema[0] != '{' {
		schema = json.RawMessage(defaultInputSchema)
	}
	toolName := info.Name
	return tools.Tool{
		Name:        pluginToolName(pluginID, toolName, used),
		Description: desc,
		Parameters:  schema,
		Execute: func(ctx context.Context, args map[string]any, _ tools.ToolContext) (string, error) {
			text, isErr, err := client.CallTool(ctx, toolName, args)
			if err != nil {
				return "", err
			}
			text = fsutil.CutRunes(security.Redact(text), maxResultRunes)
			if isErr {
				if text == "" {
					text = "plugin tool returned an error"
				}
				return "", errors.New(text)
			}
			if text == "" {
				return "(no output)", nil
			}
			return text, nil
		},
	}
}

func sanitizeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

func shortHash(s string) string {
	sum := sha1.Sum([]byte(s))
	return hex.EncodeToString(sum[:3])
}

// pluginToolName строит уникальное имя plugin_<id>_<tool> длиной ≤ 64:
// недопустимые символы → '_', длинное имя обрезается с суффиксом _<sha1[:6]>,
// коллизия в рамках Manager получает детерминированный суффикс/счётчик.
func pluginToolName(pluginID, toolName string, used map[string]bool) string {
	base := "plugin_" + sanitizeName(pluginID) + "_" + sanitizeName(toolName)
	hash := shortHash(pluginID + "/" + toolName)
	fit := func(suffix string) string {
		limit := maxToolNameLen - len(suffix)
		if len(base) > limit {
			return base[:limit] + suffix
		}
		return base + suffix
	}
	name := base
	if len(name) > maxToolNameLen {
		name = fit("_" + hash)
	}
	if used[name] {
		name = fit("_" + hash)
		for i := 2; used[name]; i++ {
			name = fit(fmt.Sprintf("_%s_%d", hash, i))
		}
	}
	used[name] = true
	return name
}
