package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// appMCPHelperConfigWithMarker — конфиг helper-MCP-сервера (TestMCPAppHelperProcess)
// с дополнительным env сервера; используется для маркера старта процесса.
func appMCPHelperConfigWithMarker(t *testing.T, extraEnv map[string]string) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	serverEnv := map[string]string{mcpAppHelperEnv: "1"}
	for k, v := range extraEnv {
		serverEnv[k] = v
	}
	cfg := map[string]any{"servers": map[string]any{"srv": map[string]any{
		"command": exe,
		"args":    []string{"-test.run=^TestMCPAppHelperProcess$"},
		"env":     serverEnv,
		"timeout": 10,
	}}}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// TestNewDisableMCP: Options.DisableMCP не запускает MCP-процессы из mcp.json (маркер
// старта helper-сервера не появляется), оставляет Runtime.MCP == nil, не добавляет mcp_*
// в Tools/ToolsForRole и MCP-записи в Warnings; контрольный New без DisableMCP реально
// подключает тот же helper и получает mcp_* тулы.
func TestNewDisableMCP(t *testing.T) {
	root := t.TempDir()
	settingsDir := t.TempDir()
	marker := filepath.Join(t.TempDir(), "mcp_started.marker")
	writeAppMCPConfig(t, settingsDir, appMCPHelperConfigWithMarker(t, map[string]string{"MCP_APP_START_MARKER": marker}))

	// Контроль не-вакуумности: без DisableMCP helper-сервер стартует и даёт mcp_* тулы.
	rtOn, err := New(Options{RootDir: root, Workspace: root, SettingsDir: settingsDir, Env: appMCPEnv(t, "en")})
	if err != nil {
		t.Fatalf("New (control): %v", err)
	}
	if rtOn.MCP == nil {
		t.Fatal("control: rt.MCP is nil without DisableMCP")
	}
	if !hasMCPTool(rtOn) || !hasToolNamed(rtOn, "mcp_srv_echo") {
		t.Fatal("control: helper MCP tool mcp_srv_echo is missing in rt.Tools")
	}
	rtOn.Close()
	markerData, err := os.ReadFile(marker)
	if err != nil || string(markerData) != "started" {
		t.Fatalf("control: helper MCP process did not write start marker: data=%q err=%v", markerData, err)
	}
	if err := os.Remove(marker); err != nil {
		t.Fatalf("remove control marker: %v", err)
	}

	// DisableMCP: процессы не запускаются, mcp_* нигде нет.
	rtOff, err := New(Options{RootDir: root, Workspace: root, SettingsDir: settingsDir, Env: appMCPEnv(t, "en"), DisableMCP: true})
	if err != nil {
		t.Fatalf("New (DisableMCP): %v", err)
	}
	if rtOff.MCP != nil {
		t.Error("DisableMCP: rt.MCP must be nil")
	}
	if hasMCPTool(rtOff) {
		t.Error("DisableMCP: rt.Tools contains mcp_* tools")
	}
	for _, role := range []string{"orchestrator_smart", "orchestrator", "worker", "reviewer", "worker-very-smart", "explore"} {
		for _, tl := range rtOff.Roles.ToolsForRole(role, rtOff.Tools) {
			if strings.HasPrefix(tl.Name, "mcp_") {
				t.Errorf("DisableMCP: role %q got MCP tool %q", role, tl.Name)
			}
		}
	}
	for _, w := range rtOff.Warnings {
		if strings.Contains(strings.ToLower(w), "mcp") {
			t.Errorf("DisableMCP: unexpected MCP warning: %q", w)
		}
	}
	if _, statErr := os.Stat(marker); !os.IsNotExist(statErr) {
		t.Errorf("DisableMCP: helper MCP process was started (marker exists), err=%v", statErr)
	}
	// Close при MCP == nil безопасен и идемпотентен.
	rtOff.Close()
	rtOff.Close()
}
