package cli

import (
	"encoding/json"
	"fmt"
	"io"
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
	Workspace   string
	Projects    []string
	Model       string
	Provider    string
	Stdin       io.Reader
	Stdout      io.Writer
	Stderr      io.Writer
	Interactive bool
}

// buildRuntime повторяет поток runHeadless: EnsureConfigured → ares.db → app.New → --model/--provider.
// Мастеру подключения передаются stdin/stdout из p (для JSON/RPC — stderr, чтобы не портить stdout).
func buildRuntime(rootDir, settingsDir string, p runtimeParams) (*app.Runtime, *roles.RoleConfig, error) {
	rootDir, settingsDir = ensureSettings(rootDir, settingsDir)
	if err := setup.EnsureConfigured(settingsDir, p.Stdin, p.Stdout, p.Interactive); err != nil {
		return nil, nil, err
	}
	if err := config.LoadSettings(settingsDir, rootDir); err != nil {
		fmt.Fprintf(p.Stderr, t("cli.warn.prefix")+"\n", security.Redact(err.Error()))
	}
	env := config.OSEnv()
	rt, err := app.New(app.Options{RootDir: rootDir, SettingsDir: settingsDir, Workspace: p.Workspace, Projects: p.Projects, Env: env})
	if err != nil {
		return nil, nil, err
	}
	for _, w := range rt.Warnings {
		if p.Stderr != nil {
			fmt.Fprintln(p.Stderr, w)
		}
	}
	primaryRole := rt.Roles.Role(rt.Primary)
	if p.Model != "" || p.Provider != "" {
		if err := applyPrimaryOverrides(primaryRole, p.Model, p.Provider); err != nil {
			rt.Close()
			return nil, nil, err
		}
	}
	return rt, primaryRole, nil
}
