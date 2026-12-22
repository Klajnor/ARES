// Package config загружает настройки ARES из окружения и .env.
package config

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// RoleModelConfig — модель, endpoint и ключ для роли.
type RoleModelConfig struct {
	Model   string
	BaseURL string
	APIKey  string
}

// Config — настройки ARES.
type Config struct {
	APIKey       string
	Model        string
	BaseURL      string
	DataDir      string
	KnowledgeDir string
	MaxSteps     int
	Port         int
	Host         string
	Roles        map[RoleName]RoleModelConfig
}

// OSEnv возвращает текущее окружение процесса как map.
func OSEnv() map[string]string {
	out := map[string]string{}
	for _, kv := range os.Environ() {
		if key, value, ok := strings.Cut(kv, "="); ok {
			out[key] = value
		}
	}
	return out
}

func positiveInt(value string, fallback int) int {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}
	n, err := strconv.Atoi(value)
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}

func stripTrailingSlash(url string) string {
	return strings.TrimRight(strings.TrimSpace(url), "/")
}

func resolvePath(baseDir, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(baseDir, p)
}

// LoadConfig собирает конфиг из env. Относительные пути считаются от baseDir (корня ARES).
func LoadConfig(env map[string]string, baseDir string) Config {
	base, err := filepath.Abs(baseDir)
	if err != nil {
		base = baseDir
	}
	dataDirRaw := env["ARES_DATA_DIR"]
	if strings.TrimSpace(dataDirRaw) == "" {
		dataDirRaw = "./data"
	}
	dataDir := resolvePath(base, dataDirRaw)
	knowledgeDir := filepath.Join(dataDir, "knowledge")
	if raw := strings.TrimSpace(env["ARES_KNOWLEDGE_DIR"]); raw != "" {
		knowledgeDir = resolvePath(base, raw)
	}

	apiKey := env["DEEPSEEK_API_KEY"]
	if apiKey == "" {
		apiKey = env["ARES_API_KEY"]
	}
	model := env["ARES_MODEL"]
	if model == "" {
		model = "deepseek-chat"
	}
	baseURL := stripTrailingSlash(env["ARES_BASE_URL"])
	if baseURL == "" {
		baseURL = "https://api.deepseek.com"
	}

	roles := make(map[RoleName]RoleModelConfig, len(RoleNames))
	for _, role := range RoleNames {
		prefix := RoleEnvPrefix(role)
		roleModel := env["ARES_"+prefix+"_MODEL"]
		if roleModel == "" {
			roleModel = model
		}
		roleBaseURL := stripTrailingSlash(env["ARES_"+prefix+"_BASE_URL"])
		if roleBaseURL == "" {
			roleBaseURL = baseURL
		}
		roleAPIKey := env["ARES_"+prefix+"_API_KEY"]
		if roleAPIKey == "" {
			roleAPIKey = apiKey
		}
		roles[role] = RoleModelConfig{Model: roleModel, BaseURL: roleBaseURL, APIKey: roleAPIKey}
	}

	host := env["ARES_HOST"]
	if host == "" {
		host = "127.0.0.1"
	}

	return Config{
		APIKey:       apiKey,
		Model:        model,
		BaseURL:      baseURL,
		DataDir:      dataDir,
		KnowledgeDir: knowledgeDir,
		MaxSteps:     positiveInt(env["ARES_MAX_STEPS"], 25),
		Port:         positiveInt(env["ARES_PORT"], 5887),
		Host:         host,
		Roles:        roles,
	}
}
