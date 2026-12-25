package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"ares/internal/security"
)

// ServerConfig — один MCP-сервер (stdio).
type ServerConfig struct {
	Command string            `json:"command"` // required, non-empty
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`     // extra env for the child
	Cwd     string            `json:"cwd,omitempty"`     // relative → from settings dir
	Timeout int               `json:"timeout,omitempty"` // per tool call, seconds (default 60; 1..600)
}

// Config — содержимое <settingsDir>/mcp.json.
type Config struct {
	Servers map[string]ServerConfig `json:"servers"`
}

const (
	defaultTimeoutSec = 60
	minTimeoutSec     = 1
	maxTimeoutSec     = 600
)

var validServerName = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,32}$`)

// LoadConfig читает <settingsDir>/mcp.json ({"servers": {name: {...}}}).
// Пустой settingsDir, отсутствие файла или пустой servers → пустой Config, nil.
// Невалидный JSON или невалидный сервер (имя не ^[a-zA-Z0-9_-]{1,32}$, пустой command) → ошибка.
func LoadConfig(settingsDir string) (*Config, error) {
	cfg := &Config{Servers: map[string]ServerConfig{}}
	if strings.TrimSpace(settingsDir) == "" {
		return cfg, nil
	}
	data, err := os.ReadFile(filepath.Join(settingsDir, "mcp.json"))
	if errors.Is(err, os.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return nil, redactedError("mcp: read mcp.json: %v", err)
	}
	var raw Config
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, redactedError("mcp: invalid mcp.json: %v", err)
	}
	names := make([]string, 0, len(raw.Servers))
	for name := range raw.Servers {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if !validServerName.MatchString(name) {
			return nil, redactedError("mcp: invalid server name %q in mcp.json", name)
		}
		sc := raw.Servers[name]
		if strings.TrimSpace(sc.Command) == "" {
			return nil, redactedError("mcp: server %q: empty command", name)
		}
		sc.Timeout = normalizeTimeout(sc.Timeout)
		cfg.Servers[name] = sc
	}
	return cfg, nil
}

func normalizeTimeout(sec int) int {
	switch {
	case sec == 0:
		return defaultTimeoutSec
	case sec < minTimeoutSec:
		return minTimeoutSec
	case sec > maxTimeoutSec:
		return maxTimeoutSec
	default:
		return sec
	}
}

func redactedError(format string, args ...any) error {
	return errors.New(security.Redact(fmt.Sprintf(format, args...)))
}
