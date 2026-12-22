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
	if _, ok := status["expected_dir"]; !ok {
		t.Errorf("нет expected_dir: %v", status)
	}
	if _, ok := status["expected_binary"]; !ok {
		t.Errorf("нет expected_binary: %v", status)
	}

	// reviewer может status, но не install
	revCtx := tctx
	revCtx.Role = "reviewer"
	if _, err := tool.Execute(ctx, map[string]any{"action": "status"}, revCtx); err != nil {
		t.Errorf("reviewer status: %v", err)
	}
	if _, err := tool.Execute(ctx, map[string]any{"action": "install"}, revCtx); err == nil || !strings.Contains(err.Error(), "reviewer") {
		t.Errorf("reviewer install должен быть запрещён: %v", err)
	}
	// неизвестное действие
	if _, err := tool.Execute(ctx, map[string]any{"action": "explode"}, tctx); err == nil {
		t.Error("неизвестное действие должно быть ошибкой")
	}
	if _, err := tool.Execute(ctx, map[string]any{}, tctx); err == nil {
		t.Error("пустое действие должно быть ошибкой")
	}

	// install при уже установленном Go → already_installed без сети
	if det.Found {
		out, err := tool.Execute(ctx, map[string]any{"action": "install"}, tctx)
		if err != nil {
			t.Fatalf("install (already installed): %v", err)
		}
		var res map[string]any
		if err := json.Unmarshal([]byte(out), &res); err != nil {
			t.Fatalf("install ответ не JSON: %v", err)
		}
		if res["status"] != "already_installed" || res["found"] != true {
			t.Errorf("install при наличии Go = %v", res)
		}
	}
}
