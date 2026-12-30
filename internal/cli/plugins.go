package cli

import (
	"context"
	"fmt"
	"os"
	"strings"

	"ares/internal/buildinfo"
	"ares/internal/config"
	"ares/internal/plugins"
	"ares/internal/security"
)

// runPlugins — `ares plugins [list] [--json]`: обнаружение плагинов из
// <settingsDir>/plugins, их инструменты (plugin_*) и предупреждения. Код выхода 0
// даже при предупреждениях; 1 — только на неизвестный аргумент.
func runPlugins(args []string, rootDir, settingsDir string) int {
	rootDir, settingsDir = ensureSettings(rootDir, settingsDir)
	if err := config.LoadSettings(settingsDir, rootDir); err != nil {
		fmt.Fprintf(os.Stderr, t("cli.warn.prefix")+"\n", security.Redact(err.Error()))
	}
	asJSON := false
	listed := false
	for _, arg := range args {
		switch arg {
		case "--help", "-h", "help":
			fmt.Println(t("plugins.usage"))
			return 0
		case "--json":
			asJSON = true
		case "list":
			if listed {
				fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", t("cli.error.unknownArg", arg, t("plugins.usage")))
				return 1
			}
			listed = true
		default:
			fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", t("cli.error.unknownArg", arg, t("plugins.usage")))
			return 1
		}
	}
	// Пустой список аргументов (и только флаги) — это list.

	mgr, warnings := plugins.ConnectAll(context.Background(), settingsDir, buildinfo.Version)
	defer mgr.Close()
	infos := mgr.Info()
	formatted := make([]string, 0, len(warnings))
	for _, w := range warnings {
		formatted = append(formatted, t("plugin.warn.plugin", security.Redact(security.MaskURLSecrets(w))))
	}

	if asJSON {
		if infos == nil {
			infos = []plugins.Info{}
		}
		out := struct {
			Plugins  []plugins.Info `json:"plugins"`
			Warnings []string       `json:"warnings"`
		}{Plugins: infos, Warnings: formatted}
		if out.Warnings == nil {
			out.Warnings = []string{}
		}
		if err := printJSONCLI(out); err != nil {
			fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", security.Redact(err.Error()))
			return 1
		}
		return 0
	}

	pluginsDir := plugins.Dir(settingsDir)
	if pluginsDir == "" {
		pluginsDir = "plugins"
	}
	if len(infos) == 0 {
		fmt.Println(t("plugins.empty", pluginsDir))
	} else {
		fmt.Println(t("plugins.header", len(infos)))
		for _, info := range infos {
			line := "- " + info.ID
			if info.Name != "" && info.Name != info.ID {
				line += " — " + info.Name
			}
			if info.Version != "" {
				line += " " + info.Version
			}
			if info.Description != "" {
				line += ": " + info.Description
			}
			fmt.Println(line)
			toolList := strings.Join(info.Tools, ", ")
			if toolList == "" {
				toolList = "—"
			}
			fmt.Println(t("plugins.tools", len(info.Tools), toolList))
			if info.Prompt {
				fmt.Println(t("plugins.prompt"))
			}
		}
	}
	if len(formatted) > 0 {
		fmt.Println(t("plugins.warnings"))
		for _, w := range formatted {
			fmt.Println("- " + w)
		}
	}
	return 0
}
