package builtin

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"ares/internal/tools"
	"ares/internal/trial"
)

func TestSelfTrialToolRegistered(t *testing.T) {
	t.Parallel()
	tool := findTool(t, SelfTools(), "self_trial")
	if strings.TrimSpace(tool.Description) == "" {
		t.Error("self_trial: пустое описание")
	}
	var schema struct {
		Type       string `json:"type"`
		Required   []string
		Properties map[string]struct {
			Type  string   `json:"type"`
			Enum  []string `json:"enum"`
			Items struct {
				Type string `json:"type"`
			} `json:"items"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(tool.Parameters, &schema); err != nil {
		t.Fatalf("self_trial: схема не JSON: %v", err)
	}
	action, ok := schema.Properties["action"]
	if !ok {
		t.Fatal("self_trial: в схеме нет action")
	}
	for _, want := range []string{"status", "build", "start", "rollback"} {
		found := false
		for _, v := range action.Enum {
			if v == want {
				found = true
			}
		}
		if !found {
			t.Errorf("self_trial: в enum action нет %q (%v)", want, action.Enum)
		}
	}
	if len(schema.Required) != 1 || schema.Required[0] != "action" {
		t.Errorf("self_trial: required = %v, want [action]", schema.Required)
	}
	argsProp, ok := schema.Properties["args"]
	if !ok || argsProp.Type != "array" || argsProp.Items.Type != "string" {
		t.Errorf("self_trial: args в схеме = %+v", argsProp)
	}
}

func TestSelfTrialToolBadAction(t *testing.T) {
	t.Parallel()
	tool := findTool(t, SelfTools(), "self_trial")
	tctx := tools.ToolContext{RootDir: t.TempDir()}
	for _, action := range []any{nil, "", "  ", "bogus"} {
		args := map[string]any{}
		if action != nil {
			args["action"] = action
		}
		out, err := tool.Execute(context.Background(), args, tctx)
		if err == nil {
			t.Errorf("self_trial(%v): ожидалась ошибка, получено %q", action, out)
			continue
		}
		if !strings.Contains(err.Error(), "self_trial") {
			t.Errorf("self_trial(%v): ошибка без префикса: %v", action, err)
		}
	}
}

func TestSelfTrialToolStatus(t *testing.T) {
	t.Parallel()
	tool := findTool(t, SelfTools(), "self_trial")
	root := t.TempDir()
	out, err := tool.Execute(context.Background(), map[string]any{"action": "status"}, tools.ToolContext{RootDir: root})
	if err != nil {
		t.Fatalf("self_trial status: %v", err)
	}
	if strings.TrimSpace(out) == "" {
		t.Error("self_trial status: пустой вывод")
	}
	if _, err := os.Stat(filepath.Join(root, "bin")); !os.IsNotExist(err) {
		t.Errorf("status не должен создавать файлы в root: %v", err)
	}
}

func TestTrialStartArgs(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		args []string
		ws   string
		want []string
	}{
		{name: "nil_без_workspace", args: nil, ws: "", want: []string{"tui"}},
		{name: "nil_с_workspace", args: nil, ws: `C:\ws`, want: []string{"tui", "--workspace", `C:\ws`}},
		{name: "явные_args_не_меняются", args: []string{"doctor", "--json"}, ws: `C:\ws`,
			want: []string{"doctor", "--json"}},
		{name: "пустые_args_и_workspace", args: []string{"", "  "}, ws: `C:\ws`,
			want: []string{"tui", "--workspace", `C:\ws`}},
		{name: "пробельный_workspace", args: nil, ws: "   ", want: []string{"tui"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := trialStartArgs(tc.args, tc.ws)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("trialStartArgs(%v, %q) = %v, want %v", tc.args, tc.ws, got, tc.want)
			}
		})
	}
}

// TestSelfTrialToolRecordsSessionID: self_trial build записывает SessionID из
// ToolContext в состояние пробного запуска (минимальный модуль собирается go).
func TestSelfTrialToolRecordsSessionID(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"go.mod": "module ares\n\ngo 1.27\n",
		"cmd/ares/main.go": `package main

import (
	"encoding/json"
	"fmt"
	"os"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--version" {
		fmt.Println("ARES")
		fmt.Println("Version: test")
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "doctor" {
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"version": "test"})
		return
	}
}
`,
	}
	for rel, content := range files {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	tool := findTool(t, SelfTools(), "self_trial")
	ctx := tools.ToolContext{RootDir: root, WorkspaceDir: root, SessionID: "ses_tool"}
	out, err := tool.Execute(context.Background(), map[string]any{"action": "build"}, ctx)
	if err != nil {
		t.Fatalf("self_trial build: %v\nout: %s", err, out)
	}
	if loaded := trial.LoadState(root); loaded.SessionID != "ses_tool" {
		t.Errorf("SessionID в состоянии = %q, ожидалось ses_tool", loaded.SessionID)
	}
}
