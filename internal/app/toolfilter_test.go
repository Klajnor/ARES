package app

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"ares/internal/llm"
	"ares/internal/tools"
)

func fakeMCPTool(name string) tools.Tool {
	return tools.Tool{
		Name: name,
		Execute: func(context.Context, map[string]any, tools.ToolContext) (string, error) {
			return "", nil
		},
	}
}

func filterOptions(t *testing.T, toolsList []string, extraEnv map[string]string) Options {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{
		"ARES_LANG":     "en",
		"ARES_DATA_DIR": filepath.Join(t.TempDir(), "data"),
	}
	for k, v := range extraEnv {
		env[k] = v
	}
	return Options{RootDir: root, Workspace: root, SettingsDir: t.TempDir(), Env: env, Tools: toolsList}
}

type toolNamesList []string

func toolNamesOf(list []tools.Tool) toolNamesList {
	out := make(toolNamesList, 0, len(list))
	for _, tool := range list {
		out = append(out, tool.Name)
	}
	return out
}

func hasTool(list toolNamesList, name string) bool {
	for _, n := range list {
		if n == name {
			return true
		}
	}
	return false
}

func TestRuntimeToolFilter(t *testing.T) {
	// --tools shell_exec: только он, даже если в реестре есть не-встроенный mcp_*
	rt, err := New(filterOptions(t, []string{"shell_exec"}, nil))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	primary := rt.Roles.PrimaryRole()
	if primary.ToolsWildcard {
		t.Error("primary.ToolsWildcard should be false")
	}
	if primary.CanDelegate {
		t.Error("primary.CanDelegate should be false without delegate in --tools")
	}
	if !primary.ToolsRestricted {
		t.Error("primary.ToolsRestricted should be true")
	}
	if !reflect.DeepEqual(primary.Tools, []string{"shell_exec"}) {
		t.Errorf("primary.Tools = %v", primary.Tools)
	}
	rt.Tools = append(rt.Tools, fakeMCPTool("mcp_a_b"))
	got := toolNamesOf(rt.Roles.ToolsForRole(rt.Primary, rt.Tools))
	if !reflect.DeepEqual(got, toolNamesList{"shell_exec"}) {
		t.Errorf("ToolsForRole(primary) = %v, want [shell_exec]", got)
	}

	// порядок = порядок в --tools (workspace_read раньше shell_exec, хотя в реестре наоборот)
	rtOrder, err := New(filterOptions(t, []string{"workspace_read", "shell_exec"}, nil))
	if err != nil {
		t.Fatalf("New(order): %v", err)
	}
	rtOrder.Tools = append(rtOrder.Tools, fakeMCPTool("mcp_a_b"))
	gotOrder := toolNamesOf(rtOrder.Roles.ToolsForRole(rtOrder.Primary, rtOrder.Tools))
	if !reflect.DeepEqual(gotOrder, toolNamesList{"workspace_read", "shell_exec"}) {
		t.Errorf("ToolsForRole(primary, ordered) = %v, want [workspace_read shell_exec]", gotOrder)
	}
	// не-primary роли не затронуты: worker по-прежнему видит mcp_a_b и свои встроенные
	worker := rtOrder.Roles.Role("worker")
	if worker.ToolsWildcard || worker.ToolsRestricted || !hasTool(toolNamesList(worker.Tools), "self_write") {
		t.Errorf("worker role must stay unchanged: %+v", worker)
	}
	workerTools := toolNamesOf(rtOrder.Roles.ToolsForRole("worker", rtOrder.Tools))
	if !hasTool(workerTools, "mcp_a_b") || !hasTool(workerTools, "self_write") {
		t.Errorf("ToolsForRole(worker) = %v, want mcp_a_b and builtins", workerTools)
	}

	// delegate в списке включает делегирование и не попадает в Tools
	rtDel, err := New(filterOptions(t, []string{"shell_exec", "delegate"}, nil))
	if err != nil {
		t.Fatalf("New(delegate): %v", err)
	}
	pDel := rtDel.Roles.PrimaryRole()
	if !pDel.CanDelegate {
		t.Error("primary.CanDelegate should be true when delegate listed")
	}
	if !reflect.DeepEqual(pDel.Tools, []string{"shell_exec"}) {
		t.Errorf("primary.Tools = %v, want [shell_exec]", pDel.Tools)
	}
	if got := toolNamesOf(rtDel.Roles.ToolsForRole(rtDel.Primary, rtDel.Tools)); hasTool(got, "delegate") {
		t.Errorf("ToolsForRole must not include delegate: %v", got)
	}

	// mcp_* допустимы и возвращаются, если инструмент реально есть в реестре
	rtMCP, err := New(filterOptions(t, []string{"shell_exec", "mcp_a_b"}, nil))
	if err != nil {
		t.Fatalf("New(mcp): %v", err)
	}
	rtMCP.Tools = append(rtMCP.Tools, fakeMCPTool("mcp_a_b"))
	if !reflect.DeepEqual(rtMCP.Roles.PrimaryRole().Tools, []string{"shell_exec", "mcp_a_b"}) {
		t.Errorf("primary.Tools = %v", rtMCP.Roles.PrimaryRole().Tools)
	}
	gotMCP := toolNamesOf(rtMCP.Roles.ToolsForRole(rtMCP.Primary, rtMCP.Tools))
	if !reflect.DeepEqual(gotMCP, toolNamesList{"shell_exec", "mcp_a_b"}) {
		t.Errorf("ToolsForRole(primary, mcp) = %v, want [shell_exec mcp_a_b]", gotMCP)
	}

	// неизвестное имя — ошибка с именем (en/ru)
	for _, tc := range []struct{ lang, want string }{{"en", "unknown tool"}, {"ru", "неизвестный инструмент"}} {
		_, err := New(filterOptions(t, []string{"no_such_tool"}, map[string]string{"ARES_LANG": tc.lang}))
		if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "no_such_tool") {
			t.Errorf("unknown tool (%s): err = %v", tc.lang, err)
		}
	}
}

func TestRuntimeToolFilterPersistsAfterPersistSettings(t *testing.T) {
	isolateProcessEnv(t,
		"AI_API_KEY", "ARES_API_KEY", "ARES_PROVIDER", "ARES_MODEL",
		"ARES_BASE_URL", "ARES_REASONING_EFFORT", "ARES_LANG", "ARES_DATA_DIR",
	)
	dataDir := filepath.Join(t.TempDir(), "data")
	t.Setenv("ARES_DATA_DIR", dataDir)
	opts := filterOptions(t, []string{"workspace_read", "shell_exec"}, map[string]string{"ARES_DATA_DIR": dataDir})
	rt, err := New(opts)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	rt.Tools = append(rt.Tools, fakeMCPTool("mcp_a_b"))
	if err := rt.PersistSettings(map[string]string{"ARES_MODEL": "gpt-4o-mini"}, nil); err != nil {
		t.Fatalf("PersistSettings: %v", err)
	}
	primary := rt.Roles.PrimaryRole()
	if primary.ToolsWildcard || primary.CanDelegate || !primary.ToolsRestricted {
		t.Errorf("filter lost after PersistSettings: %+v", primary)
	}
	if !reflect.DeepEqual(primary.Tools, []string{"workspace_read", "shell_exec"}) {
		t.Errorf("primary.Tools after PersistSettings = %v", primary.Tools)
	}
	if got := toolNamesOf(rt.Roles.ToolsForRole(rt.Primary, rt.Tools)); !reflect.DeepEqual(got, toolNamesList{"workspace_read", "shell_exec"}) {
		t.Errorf("ToolsForRole after PersistSettings = %v, want [workspace_read shell_exec]", got)
	}
}

func TestRuntimeSessionsDir(t *testing.T) {
	opts := filterOptions(t, nil, nil)
	base := t.TempDir()
	custom := filepath.Join(base, "custom-sessions")
	opts.SessionsDir = custom
	dataDir := opts.Env["ARES_DATA_DIR"]
	rt, err := New(opts)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	sess, err := rt.Storage.CreateSession("custom dir", "orchestrator", "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if _, err := os.Stat(filepath.Join(custom, sess.ID+".json")); err != nil {
		t.Errorf("session file not in SessionsDir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "sessions", sess.ID+".json")); !os.IsNotExist(err) {
		t.Errorf("session file must not be in dataDir/sessions: %v", err)
	}
}

func TestUsageStatsToolUsesSessionsDir(t *testing.T) {
	for _, custom := range []bool{false, true} {
		opts := filterOptions(t, nil, nil)
		wantDir := filepath.Join(opts.Env["ARES_DATA_DIR"], "sessions")
		if custom {
			wantDir = filepath.Join(t.TempDir(), "custom-sessions")
			opts.SessionsDir = wantDir
		}
		rt, err := New(opts)
		if err != nil {
			t.Fatalf("New(custom=%v): %v", custom, err)
		}
		if !SamePath(rt.Tctx.SessionsDir, wantDir) {
			t.Errorf("Tctx.SessionsDir(custom=%v) = %q, want %q", custom, rt.Tctx.SessionsDir, wantDir)
		}
		sess, err := rt.Storage.CreateSession("usage", "orchestrator", "")
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
		if err := rt.Storage.AddUsage(sess.ID, llm.UsageRecord{
			Role: "orchestrator", Model: "test-model", PromptTokens: 2, CompletionTokens: 3, TotalTokens: 5,
		}); err != nil {
			t.Fatalf("AddUsage: %v", err)
		}
		var usageTool *tools.Tool
		for i := range rt.Tools {
			if rt.Tools[i].Name == "usage_stats" {
				usageTool = &rt.Tools[i]
				break
			}
		}
		if usageTool == nil {
			t.Fatal("usage_stats tool not found")
		}
		tctx := rt.Tctx
		tctx.SessionID = sess.ID
		out, err := usageTool.Execute(context.Background(), map[string]any{}, tctx)
		if err != nil {
			t.Fatalf("usage_stats(custom=%v): %v", custom, err)
		}
		if !strings.Contains(out, `"calls":1`) || !strings.Contains(out, `"total_tokens":5`) {
			t.Errorf("usage_stats(custom=%v) = %s", custom, out)
		}
	}
}
