package builtin

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"ares/internal/sdk"
	"ares/internal/tools"
)

func TestGoSDKToolStatusAndRoleChecks(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	tool := GoSDKTool()
	ctx := context.Background()
	tctx := tools.ToolContext{RootDir: t.TempDir(), Role: "orchestrator"}

	out, err := tool.Execute(ctx, map[string]any{"action": "status"}, tctx)
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	var status map[string]any
	if err := json.Unmarshal([]byte(out), &status); err != nil {
		t.Fatalf("status не JSON: %v\n%s", err, out)
	}
	det := sdk.Detect()
	if status["found"] != det.Found {
		t.Errorf("found = %v, want %v", status["found"], det.Found)
	}
	if status["expected_dir"] != sdk.DefaultInstallDir() {
		t.Errorf("expected_dir = %v, want %v", status["expected_dir"], sdk.DefaultInstallDir())
	}
	if status["expected_binary"] != sdk.BinaryPath(sdk.DefaultInstallDir()) {
		t.Errorf("expected_binary = %v, want %v", status["expected_binary"], sdk.BinaryPath(sdk.DefaultInstallDir()))
	}
	if status["expected_sdk_dir"] != sdk.DefaultSDKDir() {
		t.Errorf("expected_sdk_dir = %v, want %v", status["expected_sdk_dir"], sdk.DefaultSDKDir())
	}
	if _, ok := status["suitable"]; !ok {
		t.Errorf("status без поля suitable: %v", status)
	}
	if _, ok := status["required"]; !ok {
		t.Errorf("status без поля required: %v", status)
	}

	// reviewer/plan/explore могут status, но не install
	for _, role := range []string{"reviewer", "plan", "explore"} {
		roCtx := tctx
		roCtx.Role = role
		if _, err := tool.Execute(ctx, map[string]any{"action": "status"}, roCtx); err != nil {
			t.Errorf("%s status: %v", role, err)
		}
		if _, err := tool.Execute(ctx, map[string]any{"action": "install"}, roCtx); err == nil || !strings.Contains(err.Error(), role) {
			t.Errorf("%s install должен быть запрещён: %v", role, err)
		}
	}
	// неизвестное действие
	if _, err := tool.Execute(ctx, map[string]any{"action": "explode"}, tctx); err == nil {
		t.Error("неизвестное действие должно быть ошибкой")
	}
	if _, err := tool.Execute(ctx, map[string]any{}, tctx); err == nil {
		t.Error("пустое действие должно быть ошибкой")
	}

	// install при подходящем уже установленном Go → already_installed без сети
	if det.Found && det.Suitable {
		out, err := tool.Execute(ctx, map[string]any{"action": "install"}, tctx)
		if err != nil {
			t.Fatalf("install (already installed): %v", err)
		}
		var res map[string]any
		if err := json.Unmarshal([]byte(out), &res); err != nil {
			t.Fatalf("install ответ не JSON: %v", err)
		}
		if res["status"] != "already_installed" || res["found"] != true || res["suitable"] != true {
			t.Errorf("install при наличии Go = %v", res)
		}
	}
}
