package builtin

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestGrepMatchesSkipsAndFormat(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "a.go"), "package a\nfunc Foo() { MARKER }\n")
	writeTestFile(t, filepath.Join(root, "dir", "b.go"), "package b\n// MARKER line\nother\n")
	writeTestFile(t, filepath.Join(root, ".git", "config"), "MARKER in git\n")
	writeTestFile(t, filepath.Join(root, "node_modules", "x.js"), "MARKER in node_modules\n")
	if err := os.WriteFile(filepath.Join(root, "bin.dat"), []byte("MARKER\x00binary\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(root, "c.txt"), "marker lower\n")
	writeTestFile(t, filepath.Join(root, "tail.txt"), "first\nHIT_TAIL")
	writeTestFile(t, filepath.Join(root, "long.txt"), "start "+strings.Repeat("x", 600)+" HIT\nsecond HIT\n")
	writeTestFile(t, filepath.Join(root, "many.txt"), strings.Repeat("HIT\n", 10))
	ctx := defaultCtx(root)
	grep := findTool(t, SearchTools(), "grep")

	out, err := grep.Execute(context.Background(), map[string]any{"pattern": "MARKER"}, ctx)
	if err != nil {
		t.Fatalf("grep: %v", err)
	}
	lines := strings.Split(out, "\n")
	if len(lines) != 2 {
		t.Fatalf("grep MARKER = %q, want 2 совпадения", out)
	}
	if !strings.Contains(out, "a.go:2: func Foo() { MARKER }") || !strings.Contains(out, "dir/b.go:2: // MARKER line") {
		t.Errorf("grep формат/номера строк: %q", out)
	}
	if strings.Contains(out, ".git") || strings.Contains(out, "node_modules") || strings.Contains(out, "bin.dat") {
		t.Errorf("grep не должен заходить в .git/node_modules/бинарники: %q", out)
	}

	// path=файл: ищем только его, путь в выводе — имя файла.
	out, err = grep.Execute(context.Background(), map[string]any{"pattern": "MARKER", "path": "dir/b.go"}, ctx)
	if err != nil || out != "b.go:2: // MARKER line" {
		t.Errorf("grep по файлу = %q, %v", out, err)
	}
	// path=каталог.
	out, err = grep.Execute(context.Background(), map[string]any{"pattern": "MARKER", "path": "dir"}, ctx)
	if err != nil || out != "b.go:2: // MARKER line" {
		t.Errorf("grep по каталогу = %q, %v", out, err)
	}

	// glob-фильтр: "*.go" и путь с "/".
	out, err = grep.Execute(context.Background(), map[string]any{"pattern": "MARKER", "glob": "*.go"}, ctx)
	if err != nil || len(strings.Split(out, "\n")) != 2 || strings.Contains(out, "c.txt") {
		t.Errorf("grep glob *.go = %q, %v", out, err)
	}
	out, err = grep.Execute(context.Background(), map[string]any{"pattern": "MARKER", "glob": "dir/*.go"}, ctx)
	if err != nil || out != "dir/b.go:2: // MARKER line" {
		t.Errorf("grep glob dir/*.go = %q, %v", out, err)
	}
	// Явный файл ищется независимо от glob.
	out, err = grep.Execute(context.Background(), map[string]any{"pattern": "MARKER", "path": "dir/b.go", "glob": "*.txt"}, ctx)
	if err != nil || out != "b.go:2: // MARKER line" {
		t.Errorf("grep по явному файлу с glob = %q, %v", out, err)
	}

	// case_insensitive.
	out, err = grep.Execute(context.Background(), map[string]any{"pattern": "marker", "case_insensitive": true, "glob": "*.txt"}, ctx)
	if err != nil || !strings.Contains(out, "c.txt:1: marker lower") {
		t.Errorf("grep case_insensitive = %q, %v", out, err)
	}

	// max_results + пометка лимита.
	out, err = grep.Execute(context.Background(), map[string]any{"pattern": "HIT", "path": "many.txt", "max_results": 2.0}, ctx)
	if err != nil {
		t.Fatalf("grep max_results: %v", err)
	}
	mlines := strings.Split(out, "\n")
	if len(mlines) != 3 || !strings.Contains(mlines[0], "many.txt:1: HIT") || !strings.Contains(mlines[1], "many.txt:2: HIT") || !strings.Contains(mlines[2], "max_results") {
		t.Errorf("grep max_results = %q", out)
	}
	if strings.Contains(out, "many.txt:3:") {
		t.Errorf("grep max_results превышен: %q", out)
	}

	// Последняя строка без \n.
	out, err = grep.Execute(context.Background(), map[string]any{"pattern": "HIT_TAIL", "path": "tail.txt"}, ctx)
	if err != nil || out != "tail.txt:2: HIT_TAIL" {
		t.Errorf("grep последняя строка без \\n = %q, %v", out, err)
	}

	// Длинная строка режется до <= 320 рун и не ломает нумерацию следующих.
	out, err = grep.Execute(context.Background(), map[string]any{"pattern": "HIT", "path": "long.txt"}, ctx)
	if err != nil {
		t.Fatalf("grep long: %v", err)
	}
	ll := strings.Split(out, "\n")
	if len(ll) != 2 {
		t.Fatalf("grep long = %q", out)
	}
	if utf8.RuneCountInString(ll[0]) > 320 {
		t.Errorf("длинная строка не обрезана: %d рун", utf8.RuneCountInString(ll[0]))
	}
	if !strings.HasSuffix(ll[0], "…") || !strings.HasPrefix(ll[0], "long.txt:1: ") {
		t.Errorf("обрезка длинной строки = %q", ll[0])
	}
	if ll[1] != "long.txt:2: second HIT" {
		t.Errorf("нумерация после длинной строки сломана: %q", ll[1])
	}

	// 0 совпадений — не ошибка.
	out, err = grep.Execute(context.Background(), map[string]any{"pattern": "ZZZ_NOT_FOUND"}, ctx)
	if err != nil || !strings.Contains(out, "совпадений не найдено") {
		t.Errorf("grep 0 совпадений = %q, %v", out, err)
	}

	// Ошибки аргументов и выхода за корни.
	if _, err := grep.Execute(context.Background(), map[string]any{"pattern": "("}, ctx); err == nil || !strings.Contains(err.Error(), "regexp") {
		t.Errorf("невалидный regexp должен быть ошибкой: %v", err)
	}
	if _, err := grep.Execute(context.Background(), map[string]any{"pattern": "x", "glob": "["}, ctx); err == nil {
		t.Error("невалидный glob должен быть ошибкой")
	}
	if _, err := grep.Execute(context.Background(), map[string]any{}, ctx); err == nil {
		t.Error("пустой pattern должен быть ошибкой")
	}
	if _, err := grep.Execute(context.Background(), map[string]any{"pattern": "x", "path": "../"}, ctx); err == nil {
		t.Error("path ../ должен быть ошибкой")
	}
	outside := t.TempDir()
	if _, err := grep.Execute(context.Background(), map[string]any{"pattern": "x", "path": outside}, ctx); err == nil {
		t.Error("абсолютный путь вне корней должен быть ошибкой")
	}
}

func TestGlobPatternsAndLimits(t *testing.T) {
	root := t.TempDir()
	for _, rel := range []string{
		"a.go", "x/y/b.go", "a.md", "internal/a.go", "internal/sub/b.go",
		"sub/nested/d.txt", "note.txt", ".git/hook.go", "node_modules/z.go",
	} {
		writeTestFile(t, filepath.Join(root, filepath.FromSlash(rel)), "x\n")
	}
	ctx := defaultCtx(root)
	glob := findTool(t, SearchTools(), "glob")

	out, err := glob.Execute(context.Background(), map[string]any{"pattern": "**/*.go"}, ctx)
	if err != nil {
		t.Fatalf("glob **/*.go: %v", err)
	}
	got := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		got[line] = true
	}
	for _, want := range []string{"a.go", "x/y/b.go", "internal/a.go", "internal/sub/b.go"} {
		if !got[want] {
			t.Errorf("glob **/*.go: нет %q в %q", want, out)
		}
	}
	if got["a.md"] || got[".git/hook.go"] || got["node_modules/z.go"] {
		t.Errorf("glob **/*.go: лишние файлы в %q", out)
	}

	out, err = glob.Execute(context.Background(), map[string]any{"pattern": "internal/**/*.go"}, ctx)
	if err != nil {
		t.Fatalf("glob internal/**/*.go: %v", err)
	}
	if out != "internal/a.go\ninternal/sub/b.go" {
		t.Errorf("glob internal/**/*.go = %q", out)
	}

	out, err = glob.Execute(context.Background(), map[string]any{"pattern": "*.txt"}, ctx)
	if err != nil {
		t.Fatalf("glob *.txt: %v", err)
	}
	if out != "note.txt\nsub/nested/d.txt" {
		t.Errorf("glob *.txt (без слеша — по имени на любой глубине) = %q", out)
	}

	out, err = glob.Execute(context.Background(), map[string]any{"pattern": "*.go", "path": "internal"}, ctx)
	if err != nil || out != "a.go\nsub/b.go" {
		t.Errorf("glob с path=internal = %q, %v", out, err)
	}

	out, err = glob.Execute(context.Background(), map[string]any{"pattern": "*.go", "max_results": 1.0}, ctx)
	if err != nil {
		t.Fatalf("glob max_results: %v", err)
	}
	gl := strings.Split(out, "\n")
	if len(gl) != 2 || gl[0] != "a.go" || !strings.Contains(gl[1], "max_results") {
		t.Errorf("glob max_results = %q", out)
	}

	out, err = glob.Execute(context.Background(), map[string]any{"pattern": "*.zzz"}, ctx)
	if err != nil || !strings.Contains(out, "файлы не найдены") {
		t.Errorf("glob 0 файлов = %q, %v", out, err)
	}

	if _, err := glob.Execute(context.Background(), map[string]any{"pattern": "*.go", "path": "a.go"}, ctx); err == nil || !strings.Contains(err.Error(), "каталог") {
		t.Errorf("glob с path-файлом должен быть ошибкой: %v", err)
	}
	if _, err := glob.Execute(context.Background(), map[string]any{"pattern": "["}, ctx); err == nil {
		t.Error("невалидный glob должен быть ошибкой")
	}
	if _, err := glob.Execute(context.Background(), map[string]any{"pattern": "*.go", "path": "../"}, ctx); err == nil {
		t.Error("glob path ../ должен быть ошибкой")
	}
	outside := t.TempDir()
	if _, err := glob.Execute(context.Background(), map[string]any{"pattern": "*.go", "path": outside}, ctx); err == nil {
		t.Error("glob абсолютный путь вне корней должен быть ошибкой")
	}
}

func TestMatchGlobEdgeCases(t *testing.T) {
	cases := []struct {
		pattern string
		rel     string
		want    bool
	}{
		{"**/*.go", "a.go", true},
		{"**/*.go", "x/y/b.go", true},
		{"**/*.go", "a.md", false},
		{"internal/**/*.go", "internal/a.go", true},
		{"internal/**/*.go", "internal/sub/b.go", true},
		{"internal/**/*.go", "other/a.go", false},
		{"*.txt", "sub/nested/d.txt", true},
		{"./a.go", "a.go", true},
	}
	for _, c := range cases {
		if got := matchGlob(c.pattern, c.rel); got != c.want {
			t.Errorf("matchGlob(%q, %q) = %v, want %v", c.pattern, c.rel, got, c.want)
		}
	}
}
