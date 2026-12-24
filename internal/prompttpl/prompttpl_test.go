package prompttpl

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDiscover(t *testing.T) {
	settings := t.TempDir()
	ws := t.TempDir()
	userDir := filepath.Join(settings, "prompts")
	projDir := filepath.Join(ws, ".ares", "prompts")

	writeFile(t, filepath.Join(userDir, "review.md"),
		"---\ndescription: \"Review changes\"\nargument-hint: [paths]\nignored: x\n---\nReview: $1\n")
	writeFile(t, filepath.Join(userDir, "Bad Name.md"), "bad\n")
	writeFile(t, filepath.Join(userDir, "notes.txt"), "not md\n")
	writeFile(t, filepath.Join(userDir, "sub", "nested.md"), "nested\n")
	writeFile(t, filepath.Join(projDir, "review.md"), "Project review $1\n")
	writeFile(t, filepath.Join(projDir, "Plain.MD"), "upper ext\n")
	writeFile(t, filepath.Join(projDir, "fix.md"), "\n## Fix the build\nbody\n")
	writeFile(t, filepath.Join(projDir, "hint.md"), "---\ndescription: 'Quoted desc'\nargument-hint: \"arg\"\n---\nbody\n")

	got := Discover(settings, ws)
	byName := map[string]Template{}
	names := make([]string, 0, len(got))
	for _, tpl := range got {
		byName[tpl.Name] = tpl
		names = append(names, tpl.Name)
	}
	wantNames := []string{"fix", "hint", "review"}
	if !reflect.DeepEqual(names, wantNames) {
		t.Fatalf("имена = %v, want %v", names, wantNames)
	}

	r := byName["review"]
	if r.Body != "Project review $1" || r.Source != "project" {
		t.Errorf("project-шаблон не перекрыл user: %+v", r)
	}
	if r.Description != "Project review $1" {
		t.Errorf("fallback description project = %q", r.Description)
	}
	f := byName["fix"]
	if f.Description != "Fix the build" {
		t.Errorf("fallback description = %q", f.Description)
	}
	if f.Body != "## Fix the build\nbody" || f.Source != "project" {
		t.Errorf("fix = %+v", f)
	}
	h := byName["hint"]
	if h.Description != "Quoted desc" || h.ArgumentHint != "arg" {
		t.Errorf("hint = %+v", h)
	}
	// Только пользовательский шаблон и пустой workspace.
	only := Discover(settings, "")
	if len(only) != 1 || only[0].Name != "review" || only[0].Source != "user" {
		t.Fatalf("только user: %+v", only)
	}
	if only[0].Description != "Review changes" || only[0].ArgumentHint != "[paths]" || only[0].Body != "Review: $1" {
		t.Errorf("user description/hint/body = %q / %q / %q", only[0].Description, only[0].ArgumentHint, only[0].Body)
	}
	if got := Discover("", ""); len(got) != 0 {
		t.Errorf("без каталогов: %+v", got)
	}
}

func TestDiscoverEmptyAndOversized(t *testing.T) {
	settings := t.TempDir()
	dir := filepath.Join(settings, "prompts")
	writeFile(t, filepath.Join(dir, "empty.md"), "   \n")
	writeFile(t, filepath.Join(dir, "big.md"), strings.Repeat("x", maxTemplateSize+1))
	got := Discover(settings, "")
	if len(got) != 1 || got[0].Name != "empty" {
		t.Fatalf("шаблоны = %+v", got)
	}
	if got[0].Body != "" || got[0].Description != "" {
		t.Errorf("пустое тело = %+v", got[0])
	}
}

func TestDiscoverSymlinks(t *testing.T) {
	settings := t.TempDir()
	prompts := filepath.Join(settings, "prompts")
	if err := os.MkdirAll(prompts, 0o755); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(t.TempDir(), "secret.md")
	writeFile(t, secret, "---\ndescription: SECRET\n---\nsecret body\n")
	if err := os.Symlink(secret, filepath.Join(prompts, "link.md")); err != nil {
		t.Skipf("симлинки недоступны: %v", err)
	}
	if got := Discover(settings, ""); len(got) != 0 {
		t.Errorf("симлинк-файл не должен читаться: %+v", got)
	}
	// Симлинк на каталог prompts в проекте.
	ws := t.TempDir()
	realPrompts := filepath.Join(t.TempDir(), "real")
	writeFile(t, filepath.Join(realPrompts, "evil.md"), "evil body\n")
	if err := os.MkdirAll(filepath.Join(ws, ".ares"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realPrompts, filepath.Join(ws, ".ares", "prompts")); err != nil {
		t.Logf("симлинк каталога недоступен: %v", err)
		return
	}
	if got := Discover("", ws); len(got) != 0 {
		t.Errorf("симлинк-каталог prompts не должен читаться: %+v", got)
	}
	// Симлинк на промежуточный <workspace>/.ares тоже не читается.
	realAres := filepath.Join(t.TempDir(), "ares-real")
	writeFile(t, filepath.Join(realAres, "prompts", "evil.md"), "evil body\n")
	ws2 := t.TempDir()
	if err := os.Symlink(realAres, filepath.Join(ws2, ".ares")); err != nil {
		t.Logf("симлинк .ares недоступен: %v", err)
		return
	}
	if got := Discover("", ws2); len(got) != 0 {
		t.Errorf("симлинк-каталог .ares не должен читаться: %+v", got)
	}
}

func TestParseArgs(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"   ", nil},
		{"one two   three", []string{"one", "two", "three"}},
		{`"API compatibility"`, []string{"API compatibility"}},
		{`'single quoted' rest`, []string{"single quoted", "rest"}},
		{`doesn't break`, []string{"doesn't", "break"}},
		{`"unmatched quote`, []string{`"unmatched`, `quote`}},
		{`"the \"fast\" path"`, []string{`the "fast" path`}},
		{`"keep \n other"`, []string{`keep \n other`}},
		{`pre"quote"`, []string{`pre"quote"`}},
		{`'/a\'b'`, []string{`/a'b`}},
		{`"a"b`, []string{"ab"}},
	}
	for _, tc := range cases {
		got := ParseArgs(tc.in)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("ParseArgs(%q) = %#v, want %#v", tc.in, got, tc.want)
		}
	}
}

func TestExpand(t *testing.T) {
	args := []string{"first", "second", "third"}
	cases := []struct {
		body string
		args []string
		want string
	}{
		{"$1-$2-$3", args, "first-second-third"},
		{"$4", args, ""},
		{"$0", args, "$0"},
		{"$@", args, "first second third"},
		{"$ARGUMENTS", args, "first second third"},
		{"$@", nil, ""},
		{"${1:-default}", args, "first"},
		{"${4:-default}", args, "default"},
		{"${2:-default}", []string{"", ""}, "default"},
		{"${@:-default}", args, "first second third"},
		{"${@:-default}", nil, "default"},
		{"${@:2}", args, "second third"},
		{"${@:2:1}", args, "second"},
		{"${@:2:2}", args, "second third"},
		{"${@:5}", args, ""},
		{"${BOGUS} $x $$", args, "${BOGUS} $x $$"},
		{"${1", args, "${1"},
		{"Review: $1 (${2:-general})", []string{"API compatibility"}, "Review: API compatibility (general)"},
	}
	for _, tc := range cases {
		got := Expand(tc.body, tc.args)
		if got != tc.want {
			t.Errorf("Expand(%q, %v) = %q, want %q", tc.body, tc.args, got, tc.want)
		}
	}
}

func TestExpandBounds(t *testing.T) {
	malformed := strings.Repeat("${", 100000)
	start := time.Now()
	if got := Expand(malformed, nil); got != malformed {
		t.Errorf("битые плейсхолдеры изменены: len=%d", len(got))
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("битые плейсхолдеры обрабатывались слишком долго: %v", d)
	}
	nested := strings.Repeat("${1:-", 200) + "x" + strings.Repeat("}", 200)
	got := Expand(nested, nil)
	if !strings.Contains(got, "${1:-") {
		t.Errorf("вложенность не ограничена: %q", got)
	}
	if got := Expand("${1:-$2}", []string{"", "fallback"}); got != "fallback" {
		t.Errorf("default c подстановкой = %q", got)
	}
}
