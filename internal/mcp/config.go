package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"ares/internal/security"
)

// ServerConfig — один MCP-сервер (stdio или streamable HTTP).
type ServerConfig struct {
	Type    string            `json:"type,omitempty"` // stdio | http | streamable-http (empty = auto by url)
	Command string            `json:"command"`        // required for stdio, mutually exclusive with URL
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`     // extra env for the child (stdio only)
	Cwd     string            `json:"cwd,omitempty"`     // relative → from settings dir (stdio only)
	URL     string            `json:"url,omitempty"`     // absolute http/https endpoint (HTTP only)
	Headers map[string]string `json:"headers,omitempty"` // extra headers (HTTP only; ${ENV}/$ENV per request)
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
// Невалидный JSON или невалидный сервер (имя не ^[a-zA-Z0-9_-]{1,32}$, пустой command,
// неизвестный type, command+url вместе, url не http/https или без хоста) → ошибка.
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
		typ := strings.ToLower(strings.TrimSpace(sc.Type))
		cmdTrim := strings.TrimSpace(sc.Command)
		urlTrim := strings.TrimSpace(sc.URL)
		if typ != "" && typ != "stdio" && typ != "http" && typ != "streamable-http" {
			return nil, redactedError("mcp: server %q: unknown type %q (expected stdio, http or streamable-http)", name, sc.Type)
		}
		if isHTTPServerConfig(sc) {
			if cmdTrim != "" {
				return nil, redactedError("mcp: server %q: command and url are mutually exclusive", name)
			}
			u, uerr := url.Parse(urlTrim)
			// Сырой URL/url.Parse-ошибку не печатаем: там могут быть userinfo/query секреты.
			if uerr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				return nil, redactedError("mcp: server %q: invalid http url (absolute http/https URL with host required)", name)
			}
		} else {
			if urlTrim != "" {
				return nil, redactedError("mcp: server %q: url is only allowed for http transport (type %q)", name, sc.Type)
			}
			if cmdTrim == "" {
				return nil, redactedError("mcp: server %q: empty command", name)
			}
		}
		sc.Timeout = normalizeTimeout(sc.Timeout)
		cfg.Servers[name] = sc
	}
	return cfg, nil
}

// isHTTPServerConfig — true для streamable HTTP сервера: явный type http/streamable-http
// или type не задан и указан непустой url.
func isHTTPServerConfig(sc ServerConfig) bool {
	switch strings.ToLower(strings.TrimSpace(sc.Type)) {
	case "http", "streamable-http":
		return true
	case "stdio":
		return false
	}
	return strings.TrimSpace(sc.URL) != ""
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
