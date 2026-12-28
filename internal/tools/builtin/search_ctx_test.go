package builtin

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/tools"
)

// TestSearchMaxResultsExactNoFalseTruncation: пометка об усечении появляется ТОЛЬКО при
// реальном превышении max_results ((max_results+1)-е совпадение/файл), а не при ровно N.
func TestSearchMaxResultsExactNoFalseTruncation(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "two.txt"), "HIT one\nHIT two\n")
	ctx := defaultCtx(root)
	search := SearchTools()
	grep := findTool(t, search, "grep")
	glob := findTool(t, search, "glob")

	out, err := grep.Execute(context.Background(), map[string]any{"pattern": "HIT", "path": "two.txt", "max_results": 2.0}, ctx)
	if err != nil {
		t.Fatalf("grep ровно 2 совпадения: %v", err)
	}
	if !strings.Contains(out, "two.txt:1: HIT one") || !strings.Contains(out, "two.txt:2: HIT two") {
		t.Errorf("grep ровно 2 совпадения: %q", out)
	}
	if strings.Contains(out, "max_results") || strings.Contains(out, "сузьте") || strings.Contains(out, "…") {
		t.Errorf("grep при ровно max_results не должен ставить пометку усечения: %q", out)
	}

	writeTestFile(t, filepath.Join(root, "three.txt"), "HIT one\nHIT two\nHIT three\n")
	out, err = grep.Execute(context.Background(), map[string]any{"pattern": "HIT", "path": "three.txt", "max_results": 2.0}, ctx)
	if err != nil {
		t.Fatalf("grep 3 совпадения: %v", err)
	}
	lines := strings.Split(out, "\n")
	if len(lines) != 3 || !strings.Contains(lines[0], "three.txt:1:") || !strings.Contains(lines[1], "three.txt:2:") || !strings.Contains(lines[2], "max_results") {
		t.Errorf("grep 3 совпадения при max_results=2: %q", out)
	}
	if strings.Contains(out, "three.txt:3:") {
		t.Errorf("grep превысил max_results: %q", out)
	}

	writeTestFile(t, filepath.Join(root, "g1.go"), "x\n")
	writeTestFile(t, filepath.Join(root, "g2.go"), "x\n")
	out, err = glob.Execute(context.Background(), map[string]any{"pattern": "*.go", "max_results": 2.0}, ctx)
	if err != nil {
		t.Fatalf("glob ровно 2 файла: %v", err)
	}
	if out != "g1.go\ng2.go" {
		t.Errorf("glob ровно 2 файла = %q", out)
	}
	if strings.Contains(out, "max_results") || strings.Contains(out, "…") {
		t.Errorf("glob при ровно max_results не должен ставить пометку усечения: %q", out)
	}

	writeTestFile(t, filepath.Join(root, "g3.go"), "x\n")
	out, err = glob.Execute(context.Background(), map[string]any{"pattern": "*.go", "max_results": 2.0}, ctx)
	if err != nil {
		t.Fatalf("glob 3 файла: %v", err)
	}
	lines = strings.Split(out, "\n")
	if len(lines) != 3 || lines[0] != "g1.go" || lines[1] != "g2.go" || !strings.Contains(lines[2], "max_results") {
		t.Errorf("glob 3 файла при max_results=2: %q", out)
	}
	if strings.Contains(out, "g3.go") {
		t.Errorf("glob превысил max_results: %q", out)
	}
}

// TestSearchAndReadCanceledContext: отменённый ctx сразу возвращает context.Canceled из
// grep/glob/readFileTool и через Registry.Execute даёт "Error: context canceled".
func TestSearchAndReadCanceledContext(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "a.go"), "HIT\n")
	writeTestFile(t, filepath.Join(root, "b.txt"), "line1\nline2\n")
	ctx := defaultCtx(root)
	search := SearchTools()
	grep := findTool(t, search, "grep")
	glob := findTool(t, search, "glob")
	canceled, cancel := context.WithCancel(context.Background())
	cancel()

	if out, err := grep.Execute(canceled, map[string]any{"pattern": "HIT"}, ctx); err == nil || !errors.Is(err, context.Canceled) {
		t.Errorf("grep с отменённым ctx: out=%q err=%v, want context.Canceled", out, err)
	}
	if out, err := glob.Execute(canceled, map[string]any{"pattern": "*.go"}, ctx); err == nil || !errors.Is(err, context.Canceled) {
		t.Errorf("glob с отменённым ctx: out=%q err=%v, want context.Canceled", out, err)
	}
	resolved, err := ResolveInsideRoot(root, "b.txt")
	if err != nil {
		t.Fatalf("ResolveInsideRoot: %v", err)
	}
	if out, err := readFileTool(canceled, resolved, map[string]any{}); err == nil || !errors.Is(err, context.Canceled) {
		t.Errorf("readFileTool с отменённым ctx: out=%q err=%v, want context.Canceled", out, err)
	}
	read := findTool(t, SelfTools(), "self_read")
	if out, err := read.Execute(canceled, map[string]any{"path": "b.txt"}, ctx); err == nil || !errors.Is(err, context.Canceled) {
		t.Errorf("self_read с отменённым ctx: out=%q err=%v, want context.Canceled", out, err)
	}

	reg := tools.NewRegistry()
	for _, tool := range append(search, SelfTools()...) {
		if err := reg.Register(tool); err != nil {
			t.Fatalf("Register(%s): %v", tool.Name, err)
		}
	}
	if got := reg.Execute(canceled, "grep", map[string]any{"pattern": "HIT"}, ctx); !strings.Contains(got, "Error: context canceled") {
		t.Errorf("Registry.Execute(grep, canceled) = %q, want Error: context canceled", got)
	}
	if got := reg.Execute(canceled, "glob", map[string]any{"pattern": "*.go"}, ctx); !strings.Contains(got, "Error: context canceled") {
		t.Errorf("Registry.Execute(glob, canceled) = %q, want Error: context canceled", got)
	}
}
