package builtin

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/tools"
)

func TestSelfTrialToolRegistered(t *testing.T) {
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
	if got := trialStartArgs(nil); len(got) != 1 || got[0] != "tui" {
		t.Errorf("без args: %v, want [tui]", got)
	}
	if got := trialStartArgs([]string{"", "  "}); len(got) != 1 || got[0] != "tui" {
		t.Errorf("пустые args: %v, want [tui]", got)
	}
	got := trialStartArgs([]string{"doctor", "--json"})
	if len(got) != 2 || got[0] != "doctor" || got[1] != "--json" {
		t.Errorf("args = %v, want [doctor --json]", got)
	}
}
