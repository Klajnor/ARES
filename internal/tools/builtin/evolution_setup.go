package builtin

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"ares/internal/evolve"
	"ares/internal/i18n"
	"ares/internal/tools"
)

// EvolutionSetupTool возвращает тул evolution_setup: проверка и подготовка пересборки ARES
// (исходники в ~/.ares/src и Go SDK в ~/.ares/go). action "status" — доступно всем ролям;
// action "install" — кроме reviewer и plan, и только после явного согласия пользователя.
func EvolutionSetupTool() tools.Tool {
	return tools.Tool{
		Name:          "evolution_setup",
		ExecutionMode: "sequential",
		Description:   `Check and prepare ARES rebuild (self-evolution): ARES sources in ~/.ares/src and the Go SDK in ~/.ares/go. action "status": readiness JSON {ready, missing, sources{dir,present,is_repo,url,url_known}, sdk{found,suitable,path,version,source,required,install_dir,sdk_dir,expected_binary}}. action "install": download sources (component "sources"), the Go SDK (component "sdk") or both ("all", default); the Go version comes from go.mod. IMPORTANT: get the user's explicit consent before calling "install" (the agent suggests it; the user agrees). Read-only roles (reviewer, plan, explore) may only use "status".`,
		Parameters:    []byte(`{"type":"object","properties":{"action":{"type":"string","enum":["status","install"],"description":"status or install"},"component":{"type":"string","enum":["sources","sdk","all"],"description":"what to install (default all): sources, sdk or all"}},"required":["action"]}`),
		Execute: func(ctx context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
			lang := i18n.Lang()
			action, _ := tools.StringArg(args, "action")
			action = strings.ToLower(strings.TrimSpace(action))
			switch action {
			case "status":
				data, err := json.Marshal(evolve.Check(ctx, tctx.RootDir))
				if err != nil {
					return "", err
				}
				return string(data), nil
			case "install":
				if isReadOnlyRole(tctx.Role) {
					return "", errors.New(i18n.T(lang, "evolution_setup.error.readOnly", tctx.Role))
				}
				component, _ := tools.StringArg(args, "component")
				res, err := evolve.Install(ctx, tctx.RootDir, component)
				if err != nil {
					return "", err
				}
				data, err := json.Marshal(res)
				if err != nil {
					return "", err
				}
				return string(data), nil
			default:
				return "", errors.New(i18n.T(lang, "evolution_setup.error.action"))
			}
		},
	}
}
