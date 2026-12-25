package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunExtraFlagsToolsAndSessionDir(t *testing.T) {
	_, _, dataDir := setupAutomationTest(t)
	startFakeLLM(t, "extra flags ok")
	sessionDir := filepath.Join(t.TempDir(), "custom-sessions")

	var code int
	out := captureStdout(t, func() {
		code = Run([]string{"run", "--mode", "json", "--tools", "shell_exec, workspace_read", "--session-dir", sessionDir, "hello extra flags"})
	})
	if code != 0 {
		t.Fatalf("run --tools --session-dir exit = %d\n%s", code, out)
	}
	records := parseJSONLines(t, out)
	sessionID, _ := records[0]["id"].(string)
	if sessionID == "" {
		t.Fatalf("no session header: %#v", records[0])
	}
	if _, err := os.Stat(filepath.Join(sessionDir, sessionID+".json")); err != nil {
		t.Errorf("session file not in --session-dir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "sessions", sessionID+".json")); !os.IsNotExist(err) {
		t.Errorf("session file must not be in default sessions dir: %v", err)
	}

	// формы --flag=value, дубли в --tools допустимы
	sessionDir2 := filepath.Join(t.TempDir(), "custom2")
	out2 := captureStdout(t, func() {
		code = Run([]string{"run", "--mode=json", "--tools=shell_exec,shell_exec", "--session-dir=" + sessionDir2, "second extra flags"})
	})
	if code != 0 {
		t.Fatalf("run --tools= --session-dir= exit = %d\n%s", code, out2)
	}
	recs2 := parseJSONLines(t, out2)
	id2, _ := recs2[0]["id"].(string)
	if _, err := os.Stat(filepath.Join(sessionDir2, id2+".json")); err != nil {
		t.Errorf("session file not in --session-dir=: %v", err)
	}
}

func TestRunExtraFlagsToolsErrors(t *testing.T) {
	setupAutomationTest(t)
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"run", "--tools", "no_such_tool", "task"}, "no_such_tool"},
		{[]string{"run", "--tools=no_such_tool", "task"}, "no_such_tool"},
		{[]string{"run", "--tools", "", "task"}, "--tools"},
		{[]string{"run", "--tools=", "task"}, "--tools"},
		{[]string{"run", "--tools", "shell_exec,", "task"}, "--tools"},
		{[]string{"run", "--session-dir=", "task"}, "--session-dir"},
		{[]string{"run", "--session-dir", "", "task"}, "--session-dir"},
	}
	for _, tc := range cases {
		code := 0
		stderr := captureStderr(t, func() {
			_ = captureStdout(t, func() { code = Run(tc.args) })
		})
		if code == 0 {
			t.Errorf("%v: expected non-zero exit", tc.args)
		}
		if !strings.Contains(stderr, tc.want) {
			t.Errorf("%v: stderr = %q, want %q", tc.args, stderr, tc.want)
		}
	}
}

func TestParseWebArgsExtraFlags(t *testing.T) {
	res, err := parseWebArgs([]string{"--tools", "shell_exec, workspace_read", "--session-dir", "sd"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(res.tools, ",") != "shell_exec,workspace_read" || res.sessionDir != "sd" {
		t.Errorf("parsed = %+v", res)
	}
	res, err = parseWebArgs([]string{"--tools=shell_exec", "--session-dir=sd2"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(res.tools, ",") != "shell_exec" || res.sessionDir != "sd2" {
		t.Errorf("parsed = %+v", res)
	}
	for _, bad := range [][]string{
		{"--tools="}, {"--tools"}, {"--tools", "a,,b"}, {"--tools", "a,"},
		{"--session-dir="}, {"--session-dir"},
	} {
		if _, err := parseWebArgs(bad); err == nil {
			t.Errorf("parseWebArgs(%v) должен вернуть ошибку", bad)
		}
	}
}

func TestRPCExtraFlagsToolsAndSessionDir(t *testing.T) {
	_, settingsDir, _ := setupAutomationTest(t)
	sessionDir := filepath.Join(t.TempDir(), "rpc-sessions")
	h := startRPCHarness(t, settingsDir, []string{"--tools", "shell_exec,workspace_read", "--session-dir", sessionDir})
	h.in.send(rpcLine(t, map[string]any{"id": "1", "type": "new_session", "title": "custom"}))
	recs := h.waitID("1")
	resp := findResponse(recs, "1")
	if resp == nil || resp["success"] != true {
		t.Fatalf("new_session response = %#v\nstderr: %s", resp, h.errOut.String())
	}
	data, _ := resp["data"].(map[string]any)
	sessionID, _ := data["session_id"].(string)
	if sessionID == "" {
		t.Fatalf("no session_id: %#v", resp)
	}
	if _, err := os.Stat(filepath.Join(sessionDir, sessionID+".json")); err != nil {
		t.Errorf("session file not in --session-dir: %v", err)
	}
	h.in.send(rpcLine(t, map[string]any{"id": "2", "type": "shutdown"}))
	h.waitID("2")
	h.in.close()
	if code := h.waitExit(); code != 0 {
		t.Errorf("rpc exit = %d", code)
	}

	// неизвестный инструмент и пустые значения — ошибка до запуска цикла
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--tools", "no_such_tool"}, "no_such_tool"},
		{[]string{"--tools="}, "--tools"},
		{[]string{"--session-dir="}, "--session-dir"},
	} {
		var out, errOut strings.Builder
		code := runRPCWith(tc.args, "", settingsDir, strings.NewReader(""), &out, &errOut)
		if code != 1 {
			t.Errorf("rpc %v: exit = %d, want 1", tc.args, code)
		}
		if !strings.Contains(errOut.String(), tc.want) {
			t.Errorf("rpc %v: stderr = %q, want %q", tc.args, errOut.String(), tc.want)
		}
	}
}

func TestTUIExtraFlagsErrors(t *testing.T) {
	root := stage2Root(t, "AI_API_KEY=\nARES_LANG=en\n")
	t.Chdir(root)
	t.Setenv("ARES_DATA_DIR", filepath.Join(t.TempDir(), "data"))
	t.Setenv("ARES_LANG", "en")

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"tui", "--tools=", "--line"}, "--tools"},
		{[]string{"tui", "--tools", "a,,b", "--line"}, "--tools"},
		{[]string{"tui", "--session-dir=", "--line"}, "--session-dir"},
		{[]string{"tui", "--line", "--tools", "no_such_tool"}, "no_such_tool"},
	} {
		code := 0
		stderr := captureStderr(t, func() {
			_ = captureStdout(t, func() { code = Run(tc.args) })
		})
		if code != 1 {
			t.Errorf("%v: exit = %d, want 1", tc.args, code)
		}
		if !strings.Contains(stderr, tc.want) {
			t.Errorf("%v: stderr = %q, want %q", tc.args, stderr, tc.want)
		}
	}
}
