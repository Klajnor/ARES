package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"

	"ares/internal/agent"
	"ares/internal/app"
	"ares/internal/config"
	"ares/internal/roles"
	"ares/internal/security"
	"ares/internal/setup"
)

// sessionHeader — первая строка JSON-потока `ares run --mode json`.
type sessionHeader struct {
	Type      string `json:"type"`
	ID        string `json:"id"`
	Title     string `json:"title"`
	Role      string `json:"role"`
	Timestamp string `json:"timestamp"`
}

// writeJSONLine пишет одну JSON-строку с LF; mu синхронизирует конкурентных писателей (RPC).
func writeJSONLine(mu *sync.Mutex, w io.Writer, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	if mu != nil {
		mu.Lock()
		defer mu.Unlock()
	}
	_, _ = w.Write(append(data, '\n'))
}

// jsonEventWriter возвращает колбэк событий для JSON-режима/RPC.
func jsonEventWriter(mu *sync.Mutex, w io.Writer) func(agent.AgentEvent) {
	return func(event agent.AgentEvent) {
		writeJSONLine(mu, w, event)
	}
}

// runtimeParams — общие для run/RPC параметры сборки рантайма.
type runtimeParams struct {
	Workspace    string
	Projects     []string
	Model        string
	Provider     string
	Tools        []string
	ScopedModels []string
	SessionsDir  string
	Stdin        io.Reader
	Stdout       io.Writer
	Stderr       io.Writer
	Interactive  bool
}

// parseToolsList разбирает список --tools через запятую: обрезает пробелы, убирает дубли;
// пустой список или пустой элемент — ошибка.
func parseToolsList(raw string) ([]string, error) {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	seen := make(map[string]bool, len(parts))
	for _, part := range parts {
		name := strings.TrimSpace(part)
		if name == "" {
			return nil, fmt.Errorf("%s", t("cli.error.flagValue", "--tools"))
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out, nil
}

// parseModelsList разбирает список --models через запятую (та же грамматика, что --tools):
// пустой список или пустой элемент — ошибка; дубли убираются без учёта регистра.
func parseModelsList(raw string) ([]string, error) {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		pat := strings.TrimSpace(part)
		if pat == "" {
			return nil, fmt.Errorf("%s", t("cli.error.flagValue", "--models"))
		}
		out = append(out, pat)
	}
	return config.ParseScopedModels(strings.Join(out, ",")), nil
}

// buildRuntime повторяет поток runHeadless: OfferProviderConnect → ares.db → app.New → --model/--provider.
// Мастеру подключения передаются stdin и выход из p; в неинтерактивных режимах (JSON/RPC) подсказка идёт в stderr, чтобы не портить stdout.
func buildRuntime(rootDir, settingsDir string, p runtimeParams) (*app.Runtime, *roles.RoleConfig, error) {
	rootDir, settingsDir = ensureSettings(rootDir, settingsDir)
	wizardOut := p.Stdout
	if !p.Interactive {
		wizardOut = p.Stderr
	}
	if err := setup.OfferProviderConnect(settingsDir, p.Stdin, wizardOut, p.Interactive); err != nil {
		return nil, nil, err
	}
	if err := config.LoadSettings(settingsDir, rootDir); err != nil {
		fmt.Fprintf(p.Stderr, t("cli.warn.prefix")+"\n", security.Redact(err.Error()))
	}
	env := config.OSEnv()
	rt, err := app.New(app.Options{RootDir: rootDir, SettingsDir: settingsDir, Workspace: p.Workspace, Projects: p.Projects, Env: env, Tools: p.Tools, ScopedModels: p.ScopedModels, SessionsDir: p.SessionsDir})
	if err != nil {
		return nil, nil, err
	}
	for _, w := range rt.Warnings {
		if p.Stderr != nil {
			fmt.Fprintln(p.Stderr, w)
		}
	}
	rs := rt.SnapshotSettings()
	primaryRole := rs.Roles.Role(rs.Primary)
	if p.Model != "" || p.Provider != "" {
		if err := applyPrimaryOverrides(rt, rs.Primary, primaryRole, p.Model, p.Provider); err != nil {
			rt.Close()
			return nil, nil, err
		}
	}
	return rt, primaryRole, nil
}
