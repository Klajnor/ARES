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

// GoSDKTool возвращает тул go_sdk: status (все роли) и install (кроме reviewer и plan).
// install скачивает и настраивает Go SDK тем же кодом, что и `ares setup-go`.
// Если найденный Go не подходит по версии из go.mod ARES (корень — tctx.RootDir),
// install ставит подходящую версию в ~/.ares/go (sdk.DefaultInstallDir()).
func GoSDKTool() tools.Tool {
	return tools.Tool{
		Name:          "go_sdk",
		ExecutionMode: "sequential",
		Description:   `Manage the Go SDK used for ARES self-evolution. action "status": JSON {found, suitable, required, path, version, source, expected_dir, expected_sdk_dir, expected_binary}. action "install": download and configure the Go SDK from go.dev/dl with SHA256 verification and add it to the user PATH (optional "version", e.g. "1.27.5"; default — the version required by go.mod). IMPORTANT: get the user's explicit consent before calling "install" (the agent suggests it; the user agrees). Read-only roles (reviewer, plan, explore) may only use "status".`,
		Parameters:    []byte(`{"type":"object","properties":{"action":{"type":"string","enum":["status","install"],"description":"status or install"},"version":{"type":"string","description":"Go version to install (optional, default latest stable or the version required by go.mod)"}},"required":["action"]}`),
		Execute: func(ctx context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
			lang := i18n.Lang()
			action, _ := tools.StringArg(args, "action")
			action = strings.ToLower(strings.TrimSpace(action))
			switch action {
			case "status":
				det := sdk.DetectFor(tctx.RootDir)
				expectedDir := sdk.DefaultInstallDir()
				data, err := json.Marshal(map[string]any{
					"found":            det.Found,
					"suitable":         det.Suitable,
					"required":         det.Required,
					"path":             det.Path,
					"version":          det.Version,
					"source":           det.Source,
					"expected_dir":     expectedDir,
					"expected_sdk_dir": sdk.DefaultSDKDir(),
					"expected_binary":  sdk.BinaryPath(expectedDir),
				})
				if err != nil {
					return "", err
				}
				return string(data), nil
			case "install":
				if isReadOnlyRole(tctx.Role) {
					return "", errors.New(i18n.T(lang, "go_sdk.error.readOnly", tctx.Role))
				}
				version, _ := tools.StringArg(args, "version")
				if ctx == nil {
					ctx = context.Background()
				}
				if strings.TrimSpace(version) == "" {
					version = sdk.RequiredVersion(tctx.RootDir)
				}
				// Уже установленный Go, не подходящий по версии из go.mod, не считается готовым:
				// подходящая версия ставится в ~/.ares/go (DefaultInstallDir).
				if det := sdk.DetectFor(tctx.RootDir); det.Found && det.Suitable {
					data, _ := json.Marshal(map[string]any{
						"status":           "already_installed",
						"found":            true,
						"suitable":         true,
						"required":         det.Required,
						"path":             det.Path,
						"version":          det.Version,
						"source":           det.Source,
						"expected_dir":     sdk.DefaultInstallDir(),
						"expected_sdk_dir": sdk.DefaultSDKDir(),
						"expected_binary":  sdk.BinaryPath(sdk.DefaultInstallDir()),
					})
					return string(data), nil
				}
				res, err := sdk.Install(ctx, sdk.InstallOptions{
					Version: strings.TrimSpace(version),
					Dir:     sdk.DefaultInstallDir(),
					RootDir: tctx.RootDir,
					AddPath: !envFlagSet("ARES_GO_NO_PATH"),
					BaseURL: os.Getenv("ARES_GO_DL_URL"),
				})
				if err != nil {
					return "", err
				}
				data, err := json.Marshal(map[string]any{
					"status":           "installed",
					"found":            true,
					"suitable":         true,
					"required":         sdk.RequiredVersion(tctx.RootDir),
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
