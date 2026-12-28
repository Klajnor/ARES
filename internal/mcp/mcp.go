package mcp

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	"ares/internal/fsutil"
	"ares/internal/security"
	"ares/internal/tools"
)

const (
	maxToolNameLen     = 64
	maxResultChars     = 16000
	defaultInputSchema = `{"type":"object","properties":{}}`
)

// mcpConn — общее подключение к MCP-серверу (stdio *Client или HTTP *httpClient).
type mcpConn interface {
	CallTool(ctx context.Context, name string, args map[string]any) (string, bool, error)
	Close() error
}

// connectServer выбирает транспорт по ServerConfig (stdio или streamable HTTP).
func connectServer(ctx context.Context, opts Options) (mcpConn, []ToolInfo, error) {
	if isHTTPServerConfig(opts.Config) {
		return connectHTTP(ctx, opts)
	}
	return Connect(ctx, opts)
}

// Manager держит подключения всех серверов из mcp.json.
type Manager struct {
	entries   []mcpConn
	tools     []tools.Tool
	closeOnce sync.Once
	closeErr  error
}

// ConnectAll читает конфигурацию из settingsDir и подключается ко всем серверам
// в детерминированном порядке имён. Ошибка возвращается только на ошибку конфигурации;
// сбой отдельного сервера попадает в warnings (сырой redacted-текст с именем сервера),
// остальные серверы подключаются дальше.
func ConnectAll(ctx context.Context, settingsDir, version string) (*Manager, []string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cfg, err := LoadConfig(settingsDir)
	if err != nil {
		return nil, nil, err
	}
	names := make([]string, 0, len(cfg.Servers))
	for name := range cfg.Servers {
		names = append(names, name)
	}
	sort.Strings(names)
	m := &Manager{}
	var warnings []string
	used := map[string]bool{}
	for _, name := range names {
		client, infos, err := connectServer(ctx, Options{
			Name:        name,
			Config:      cfg.Servers[name],
			SettingsDir: settingsDir,
			Version:     version,
		})
		if err != nil {
			warnings = append(warnings, security.Redact(err.Error()))
			continue
		}
		m.entries = append(m.entries, client)
		for _, info := range infos {
			if strings.TrimSpace(info.Name) == "" {
				continue
			}
			m.tools = append(m.tools, convertTool(client, name, info, used))
		}
	}
	return m, warnings, nil
}

// Tools возвращает ARES-инструменты всех подключённых серверов.
func (m *Manager) Tools() []tools.Tool {
	return append([]tools.Tool(nil), m.tools...)
}

// Close закрывает все подключения; идемпотентно.
func (m *Manager) Close() error {
	m.closeOnce.Do(func() {
		errs := make([]error, len(m.entries))
		var wg sync.WaitGroup
		for i, c := range m.entries {
			wg.Add(1)
			go func() {
				defer wg.Done()
				errs[i] = c.Close()
			}()
		}
		wg.Wait()
		m.closeErr = errors.Join(errs...)
	})
	return m.closeErr
}

func convertTool(client mcpConn, server string, info ToolInfo, used map[string]bool) tools.Tool {
	desc := strings.TrimSpace(info.Description)
	if desc == "" {
		desc = fmt.Sprintf("MCP tool %s/%s", server, info.Name)
	}
	schema := json.RawMessage(bytes.TrimSpace(info.InputSchema))
	if len(schema) == 0 || !json.Valid(schema) {
		schema = json.RawMessage(defaultInputSchema)
	}
	return tools.Tool{
		Name:        mcpToolName(server, info.Name, used),
		Description: desc,
		Parameters:  schema,
		Execute: func(ctx context.Context, args map[string]any, _ tools.ToolContext) (string, error) {
			text, isErr, err := client.CallTool(ctx, info.Name, args)
			if err != nil {
				return "", err
			}
			text = fsutil.Truncate(security.Redact(text), maxResultChars)
			if isErr {
				if text == "" {
					text = "tool returned an error"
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

// mcpToolName строит уникальное имя mcp_<server>_<tool> длиной ≤ 64:
// недопустимые символы → '_', длинное имя обрезается с суффиксом _<sha1[:6]>,
// коллизия в рамках Manager получает такой же детерминированный суффикс/счётчик.
func mcpToolName(server, toolName string, used map[string]bool) string {
	base := "mcp_" + sanitizeName(server) + "_" + sanitizeName(toolName)
	hash := shortHash(server + "/" + toolName)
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
