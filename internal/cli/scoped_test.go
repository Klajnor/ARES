package cli

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseModelsList(t *testing.T) {
	got, err := parseModelsList(" OpenAI/GPT-4o* , gpt-4o, openai/gpt-4o* , deepseek* ")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"OpenAI/GPT-4o*", "gpt-4o", "deepseek*"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseModelsList = %v, want %v", got, want)
	}
	for _, bad := range []string{"", "  ", "a,,b", "a,", ",a"} {
		if _, err := parseModelsList(bad); err == nil || !strings.Contains(err.Error(), "--models") {
			t.Errorf("parseModelsList(%q) err = %v, want --models error", bad, err)
		}
	}
}

func TestRunScopedModelsFlag(t *testing.T) {
	_, _, _ = setupAutomationTest(t)
	t.Setenv("ARES_SCOPED_MODELS", "")
	startFakeLLM(t, "scoped models ok")

	for _, args := range [][]string{
		{"run", "--mode", "json", "--models", "deepseek*,openrouter/*", "hello scoped"},
		{"run", "--mode=json", "--models=OpenAI/gpt-4o*", "hello scoped eq"},
	} {
		var code int
		out := captureStdout(t, func() { code = Run(args) })
		if code != 0 {
			t.Fatalf("run %v exit = %d\n%s", args, code, out)
		}
		records := parseJSONLines(t, out)
		if id, _ := records[0]["id"].(string); id == "" {
			t.Errorf("run %v: no session header: %#v", args, records[0])
		}
	}
}

func TestRunScopedModelsFlagErrors(t *testing.T) {
	setupAutomationTest(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"run", "--models", "", "task"}, "--models"},
		{[]string{"run", "--models=", "task"}, "--models"},
		{[]string{"run", "--models", "a,,b", "task"}, "--models"},
		{[]string{"run", "--models"}, "--models"},
	} {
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

func TestParseWebArgsScopedModels(t *testing.T) {
	res, err := parseWebArgs([]string{"--models", "deepseek*, openrouter/*"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(res.models, ",") != "deepseek*,openrouter/*" {
		t.Errorf("parsed = %+v", res)
	}
	res, err = parseWebArgs([]string{"--models=OpenAI/GPT-4o*"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(res.models, ",") != "OpenAI/GPT-4o*" {
		t.Errorf("parsed = %+v", res)
	}
	for _, bad := range [][]string{
		{"--models="}, {"--models"}, {"--models", "a,,b"}, {"--models", "a,"},
	} {
		if _, err := parseWebArgs(bad); err == nil || !strings.Contains(err.Error(), "--models") {
			t.Errorf("parseWebArgs(%v) err = %v, want --models error", bad, err)
		}
	}
}

func TestRPCExtraFlagsScopedModels(t *testing.T) {
	_, settingsDir, _ := setupAutomationTest(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--models="}, "--models"},
		{[]string{"--models"}, "--models"},
		{[]string{"--models", "a,,b"}, "--models"},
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
	// valid --models is accepted (shutdown right away)
	var out, errOut strings.Builder
	in := strings.NewReader(`{"id":"1","type":"shutdown"}` + "\n")
	if code := runRPCWith([]string{"--models", "deepseek*,openrouter/*"}, "", settingsDir, in, &out, &errOut); code != 0 {
		t.Errorf("rpc --models exit = %d, stderr = %s", code, errOut.String())
	}
}

func TestTUIExtraFlagsScopedModelsErrors(t *testing.T) {
	root := stage2Root(t, "AI_API_KEY=\nARES_LANG=en\n")
	t.Chdir(root)
	t.Setenv("ARES_DATA_DIR", filepath.Join(t.TempDir(), "data"))
	t.Setenv("ARES_LANG", "en")

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"tui", "--models=", "--line"}, "--models"},
		{[]string{"tui", "--models", "a,,b", "--line"}, "--models"},
		{[]string{"tui", "--line", "--models"}, "--models"},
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
