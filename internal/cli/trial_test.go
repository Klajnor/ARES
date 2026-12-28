package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/i18n"
)

// trialT — локализованный текст для тестов (не зависит от i18n.Lang).
func trialT(lang, key string) string { return i18n.T(lang, key) }

func TestTrialHelpAndUsageExitCodes(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	t.Setenv("ARES_HOME", filepath.Join(t.TempDir(), "ares-home"))
	root := t.TempDir()

	var out bytes.Buffer
	if code := runTrialIn(root, []string{"--help"}, &out); code != 0 {
		t.Fatalf("trial --help exit = %d, want 0", code)
	}
	if strings.TrimSpace(out.String()) == "" {
		t.Error("trial --help должен печатать справку")
	}

	out.Reset()
	if code := runTrialIn(root, nil, &out); code != 1 {
		t.Fatalf("trial без подкоманды exit = %d, want 1", code)
	}
	if !strings.Contains(out.String(), "ares trial") {
		t.Errorf("trial без подкоманды должен печатать использование, получено: %q", out.String())
	}

	out.Reset()
	if code := runTrialIn(root, []string{"bogus"}, &out); code != 1 {
		t.Fatalf("trial bogus exit = %d, want 1", code)
	}

	out.Reset()
	if code := runTrialIn(root, []string{"status", "--bogus"}, &out); code != 1 {
		t.Fatalf("trial status --bogus exit = %d, want 1", code)
	}
}

func TestTrialStatusJSON(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root := t.TempDir()
	var out bytes.Buffer
	if code := runTrialIn(root, []string{"status", "--json"}, &out); code != 0 {
		t.Fatalf("trial status --json exit = %d, want 0 (out: %s)", code, out.String())
	}
	var doc struct {
		Action string `json:"action"`
		OK     bool   `json:"ok"`
		Phase  string `json:"phase"`
	}
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("trial status --json: невалидный JSON: %v (out: %s)", err, out.String())
	}
	if doc.Action != "status" || !doc.OK {
		t.Errorf("trial status --json: action=%q ok=%v, want status/true", doc.Action, doc.OK)
	}
	if doc.Phase != "none" {
		t.Errorf("trial status --json: phase = %q, want \"none\"", doc.Phase)
	}
}

func TestTrialStatusLocalizedText(t *testing.T) {
	root := t.TempDir()
	t.Setenv("ARES_HOME", filepath.Join(t.TempDir(), "ares-home"))

	for _, tc := range []struct{ lang, want string }{
		{"en", "Trial run of ARES: status"},
		{"ru", "Пробный запуск ARES: состояние"},
	} {
		t.Setenv("ARES_LANG", tc.lang)
		var out bytes.Buffer
		if code := runTrialIn(root, []string{"status"}, &out); code != 0 {
			t.Fatalf("trial status (%s) exit = %d, want 0", tc.lang, code)
		}
		text := out.String()
		if strings.TrimSpace(text) == "" {
			t.Fatalf("trial status (%s): пустой вывод", tc.lang)
		}
		if !strings.Contains(text, tc.want) {
			t.Errorf("trial status (%s): в выводе нет %q: %s", tc.lang, tc.want, text)
		}
	}
}

// TestTrialRunWrapper проверяет обёртку runTrial: корень берётся из trialRootDir,
// вывод идёт в trialOut (здесь — перехваченный stdout).
func TestTrialRunWrapper(t *testing.T) {
	root := t.TempDir()
	t.Setenv("ARES_LANG", "en")
	oldRoot := trialRootDir
	oldOut := trialOut
	defer func() {
		trialRootDir = oldRoot
		trialOut = oldOut
	}()
	trialRootDir = func() string { return root }
	var buf bytes.Buffer
	trialOut = &buf
	if code := runTrial([]string{"status", "--json"}); code != 0 {
		t.Fatalf("runTrial(status --json) exit = %d, want 0", code)
	}
	if !strings.Contains(buf.String(), `"phase": "none"`) {
		t.Errorf("runTrial(status --json): в выводе нет фазы none: %s", buf.String())
	}
}

func TestParseTrialArgs(t *testing.T) {
	type result struct {
		action string
		json   bool
		args   []string
		ok     bool
	}
	cases := []struct {
		name string
		in   []string
		want result
	}{
		{"no args", nil, result{ok: false}},
		{"unknown subcommand", []string{"bogus"}, result{ok: false}},
		{"unknown flag", []string{"status", "--bogus"}, result{ok: false}},
		{"help flag", []string{"--help"}, result{action: "help", ok: true}},
		{"help short", []string{"-h"}, result{action: "help", ok: true}},
		{"help word", []string{"help"}, result{action: "help", ok: true}},
		{"status", []string{"status"}, result{action: "status", ok: true}},
		{"status json", []string{"status", "--json"}, result{action: "status", json: true, ok: true}},
		{"json first", []string{"--json", "build"}, result{action: "build", json: true, ok: true}},
		{"rollback json", []string{"rollback", "--json"}, result{action: "rollback", json: true, ok: true}},
		{"two subcommands", []string{"status", "build"}, result{ok: false}},
		{"dash args for status", []string{"status", "--", "x"}, result{ok: false}},
		{"start default", []string{"start"}, result{action: "start", args: []string{"tui"}, ok: true}},
		{"start empty dash", []string{"start", "--"}, result{action: "start", args: []string{"tui"}, ok: true}},
		{
			"start with args after dash",
			[]string{"start", "--", "tui", "--workspace", "X"},
			result{action: "start", args: []string{"tui", "--workspace", "X"}, ok: true},
		},
		{
			"start json before dash",
			[]string{"start", "--json", "--", "run", "task"},
			result{action: "start", json: true, args: []string{"run", "task"}, ok: true},
		},
		{
			"json after dash belongs to launch args",
			[]string{"start", "--", "--json"},
			result{action: "start", args: []string{"--json"}, ok: true},
		},
		{"start json after dash keeps other args", []string{"start", "--json"},
			result{action: "start", json: true, args: []string{"tui"}, ok: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			action, jsonOut, args, ok := parseTrialArgs(tc.in)
			if ok != tc.want.ok {
				t.Fatalf("ok = %v, want %v", ok, tc.want.ok)
			}
			if !ok {
				return
			}
			if action != tc.want.action {
				t.Errorf("action = %q, want %q", action, tc.want.action)
			}
			if jsonOut != tc.want.json {
				t.Errorf("jsonOut = %v, want %v", jsonOut, tc.want.json)
			}
			if len(args) != len(tc.want.args) {
				t.Fatalf("args = %v, want %v", args, tc.want.args)
			}
			for i := range args {
				if args[i] != tc.want.args[i] {
					t.Errorf("args[%d] = %q, want %q", i, args[i], tc.want.args[i])
				}
			}
		})
	}
}

// TestTrialI18nUsage проверяет ключ trial.usage в обоих языках и строку в cli.help.
func TestTrialI18nUsage(t *testing.T) {
	for lang, want := range map[string][]string{
		"en": {"ares trial status", "ares trial build --json", "ares trial start -- tui", "ares trial rollback"},
		"ru": {"ares trial status", "ares trial build --json", "ares trial start -- tui", "ares trial rollback"},
	} {
		t.Setenv("ARES_LANG", lang)
		usage := trialT(lang, "trial.usage")
		if strings.TrimSpace(usage) == "" {
			t.Fatalf("trial.usage (%s) пуст", lang)
		}
		for _, needle := range want {
			if !strings.Contains(usage, needle) {
				t.Errorf("trial.usage (%s): нет %q", lang, needle)
			}
		}
		if !strings.Contains(trialT(lang, "cli.help"), "ares trial") {
			t.Errorf("cli.help (%s): нет строки про ares trial", lang)
		}
	}
}

// captureStderr перехватывает вывод в os.Stderr на время fn.
func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	defer func() { os.Stderr = old }()
	done := make(chan string, 1)
	go func() {
		data, _ := io.ReadAll(r)
		done <- string(data)
	}()
	fn()
	_ = w.Close()
	out := <-done
	_ = r.Close()
	return out
}

// TestTrialUnknownSubcommandStderr проверяет, что при неверной подкоманде ares trial
// сообщение об ошибке выводится без ошибок форматирования (без %!s(MISSING)),
// а текст использования печатается отдельной строкой.
func TestTrialUnknownSubcommandStderr(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	t.Setenv("ARES_HOME", filepath.Join(t.TempDir(), "ares-home"))
	root := t.TempDir()

	var out bytes.Buffer
	var code int
	stderr := captureStderr(t, func() {
		code = runTrialIn(root, []string{"bogus"}, &out)
	})
	if code != 1 {
		t.Fatalf("trial bogus exit = %d, want 1", code)
	}
	if strings.TrimSpace(stderr) == "" {
		t.Fatal("trial bogus должен печатать сообщение об ошибке в stderr")
	}
	if strings.Contains(stderr, "%!") {
		t.Errorf("stderr содержит ошибку форматирования: %q", stderr)
	}
	if !strings.Contains(stderr, "bogus") {
		t.Errorf("stderr должен упоминать неверный аргумент, получено: %q", stderr)
	}
	usage := i18n.T(i18n.Lang(), "trial.usage")
	if !strings.Contains(stderr, "\n"+usage) {
		t.Errorf("trial.usage должен выводиться отдельной строкой, stderr: %q", stderr)
	}
}
