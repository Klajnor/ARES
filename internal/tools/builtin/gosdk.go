package builtin

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"

	"ares/internal/i18n"
	"ares/internal/sdk"
	"ares/internal/tools"
)

func envFlagSet(name string) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(name)))
	return v == "1" || v == "true" || v == "yes"
}

// GoSDKTool возвращает тул go_sdk: status (все роли) и install (кроме reviewer).
// install скачивает и настраивает Go SDK тем же кодом, что и `ares setup-go`.
func GoSDKTool() tools.Tool {
	return tools.Tool{
		Name:        "go_sdk",
		Description: `Manage the Go SDK used for ARES self-evolution. action "status": JSON {found, path, version, source, expected_dir, expected_binary}. action "install": download and configure the Go SDK from go.dev/dl with SHA256 verification and add it to the user PATH (optional "version", e.g. "1.27.5"). IMPORTANT: get the user's explicit consent before calling "install" (the agent suggests it; the user agrees). Reviewer role may only use "status".`,
		Parameters:  []byte(`{"type":"object","properties":{"action":{"type":"string","enum":["status","install"],"description":"status or install"},"version":{"type":"string","description":"Go version to install (optional, default latest stable)"}},"required":["action"]}`),
		Execute: func(ctx context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
			lang := i18n.Lang()
			action, _ := tools.StringArg(args, "action")
			action = strings.ToLower(strings.TrimSpace(action))
			switch action {
			case "status":
				det := sdk.Detect()
				expectedDir := sdk.DefaultInstallDir()
				data, err := json.Marshal(map[string]any{
					"found":           det.Found,
					"path":            det.Path,
					"version":         det.Version,
					"source":          det.Source,
					"expected_dir":    expectedDir,
					"expected_binary": sdk.BinaryPath(expectedDir),
				})
				if err != nil {
					return "", err
				}
				return string(data), nil
			case "install":
				if tctx.Role == "reviewer" {
					return "", errors.New(i18n.T(lang, "go_sdk.error.reviewer"))
				}
				version, _ := tools.StringArg(args, "version")
				if det := sdk.Detect(); det.Found {
					data, _ := json.Marshal(map[string]any{
						"status":       "already_installed",
						"found":        true,
						"path":         det.Path,
						"version":      det.Version,
						"source":       det.Source,
						"expected_dir": sdk.DefaultInstallDir(),
					})
					return string(data), nil
				}
				if ctx == nil {
					ctx = context.Background()
				}
				res, err := sdk.Install(ctx, sdk.InstallOptions{
					Version: strings.TrimSpace(version),
					Dir:     sdk.DefaultInstallDir(),
					AddPath: !envFlagSet("ARES_GO_NO_PATH"),
					BaseURL: os.Getenv("ARES_GO_DL_URL"),
				})
				if err != nil {
					return "", err
				}
				data, err := json.Marshal(map[string]any{
					"status":           "installed",
					"found":            true,
					"path":             res.GoPath,
					"version":          res.Version,
					"dir":              res.Dir,
					"added_path":       res.AddedPath,
					"path_instruction": res.PathInstruction,
				})
				if err != nil {
					return "", err
				}
				return string(data), nil
			default:
				return "", errors.New(i18n.T(lang, "go_sdk.error.action"))
			}
		},
	}
}
