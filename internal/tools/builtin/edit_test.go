package builtin

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"ares/internal/tools"
)

func editCtx(root, ws string) tools.ToolContext {
	return tools.ToolContext{
		RootDir:      root,
		DataDir:      filepath.Join(root, "data"),
		KnowledgeDir: filepath.Join(root, "data", "knowledge"),
		WorkspaceDir: ws,
	}
}

func runEdit(t *testing.T, tctx tools.ToolContext, args map[string]any) (string, error) {
	t.Helper()
	return findTool(t, []tools.Tool{EditTool()}, "edit").Execute(context.Background(), args, tctx)
}

func TestEditUniqueReplaceAndRootPriority(t *testing.T) {
	root := t.TempDir()
	ws := t.TempDir()
	ws2 := t.TempDir()
	writeTestFile(t, filepath.Join(root, "a.txt"), "root: hello world\n")
	writeTestFile(t, filepath.Join(ws, "a.txt"), "ws: hello world\n")
	writeTestFile(t, filepath.Join(root, "only.txt"), "root only: hello\n")
	writeTestFile(t, filepath.Join(ws2, "b.txt"), "second ws: hello\n")

	tctx := editCtx(root, ws)
	tctx.WorkspaceDirs = []string{ws, ws2}

	out, err := runEdit(t, tctx, map[string]any{"path": "a.txt", "old_string": "hello", "new_string": "bye"})
	if err != nil {
		t.Fatalf("edit a.txt: %v", err)
	}
	if !strings.Contains(out, "замен: 1") || !strings.Contains(out, "a.txt") {
		t.Errorf("edit результат = %q", out)
	}
	if got, _ := os.ReadFile(filepath.Join(ws, "a.txt")); string(got) != "ws: bye world\n" {
		t.Errorf("workspace a.txt = %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(root, "a.txt")); string(got) != "root: hello world\n" {
		t.Errorf("root a.txt не должен меняться при приоритете workspace: %q", got)
	}

	if _, err := runEdit(t, tctx, map[string]any{"path": "only.txt", "old_string": "hello", "new_string": "hi"}); err != nil {
		t.Fatalf("edit файла из RootDir: %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(root, "only.txt")); string(got) != "root only: hi\n" {
		t.Errorf("root only.txt = %q", got)
	}

	if _, err := runEdit(t, tctx, map[string]any{"path": "b.txt", "old_string": "hello", "new_string": "hi"}); err != nil {
		t.Fatalf("edit файла из второго workspace: %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(ws2, "b.txt")); string(got) != "second ws: hi\n" {
		t.Errorf("ws2 b.txt = %q", got)
	}
}

func TestEditCRLFAndLFPreserved(t *testing.T) {
	root := t.TempDir()
	ws := t.TempDir()
	tctx := editCtx(root, ws)

	crlfPath := filepath.Join(ws, "crlf.txt")
	writeTestFile(t, crlfPath, "line1\r\nline2\r\nline3\r\n")
	if _, err := runEdit(t, tctx, map[string]any{"path": "crlf.txt", "old_string": "line1\nline2", "new_string": "LINE1\nline2"}); err != nil {
		t.Fatalf("edit CRLF: %v", err)
	}
	got, _ := os.ReadFile(crlfPath)
	if string(got) != "LINE1\r\nline2\r\nline3\r\n" {
		t.Errorf("CRLF после edit = %q", got)
	}
	if strings.Contains(strings.ReplaceAll(string(got), "\r\n", ""), "\n") {
		t.Errorf("в CRLF-файле остались голые \\n: %q", got)
	}

	lfPath := filepath.Join(ws, "lf.txt")
	writeTestFile(t, lfPath, "line1\nline2\nline3\n")
	if _, err := runEdit(t, tctx, map[string]any{"path": "lf.txt", "old_string": "line1\nline2", "new_string": "LINE1\nline2"}); err != nil {
		t.Fatalf("edit LF: %v", err)
	}
	got, _ = os.ReadFile(lfPath)
	if string(got) != "LINE1\nline2\nline3\n" {
		t.Errorf("LF после edit = %q", got)
	}
	if strings.Contains(string(got), "\r") {
		t.Errorf("в LF-файле появился \\r: %q", got)
	}
}

func TestEditMixedLineEndingsPreserved(t *testing.T) {
	root := t.TempDir()
	ws := t.TempDir()
	tctx := editCtx(root, ws)
	cases := []struct {
		name    string
		content string
		old     string
		new     string
		all     bool
		want    string
	}{
		{"single line keeps neighbors", "a\r\nb\nc\r\nd\n", "b", "B", false, "a\r\nB\nc\r\nd\n"},
		{"fragment without EOL takes CRLF from next line", "a\r\nb\nc\r\nd\n", "c", "C1\nC2", false, "a\r\nb\nC1\r\nC2\r\nd\n"},
		{"multiline fragment uses its own first EOL", "a\r\nb\nc\r\nd\n", "b\nc", "B1\nB2", false, "a\r\nB1\nB2\r\nd\n"},
		{"CRLF inside fragment spreads to new lines", "a\r\nb\nc\r\nd\n", "a\nb", "X\nY", false, "X\r\nY\nc\r\nd\n"},
		{"replace_all mixed", "x=1\r\ny=1\n", "=1", "=2", true, "x=2\r\ny=2\n"},
		{"pure LF file absorbs CRLF in new_string", "a\nb\n", "a", "A1\r\nA2", false, "A1\nA2\nb\n"},
		{"file without EOLs uses LF", "abc", "b", "B1\nB2", false, "aB1\nB2c"},
		{"pure CRLF file", "a\r\nb\r\n", "a", "A1\nA2", false, "A1\r\nA2\r\nb\r\n"},
		{"deletion in mixed file keeps surrounding bytes", "a\r\nb\nc\r\n", "b\nc", "", false, "a\r\n\r\n"},
	}
	for i, tc := range cases {
		name := fmt.Sprintf("f%d.txt", i)
		writeTestFile(t, filepath.Join(ws, name), tc.content)
		args := map[string]any{"path": name, "old_string": tc.old, "new_string": tc.new}
		if tc.all {
			args["replace_all"] = true
		}
		if _, err := runEdit(t, tctx, args); err != nil {
			t.Fatalf("%s: edit: %v", tc.name, err)
		}
		got, err := os.ReadFile(filepath.Join(ws, name))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestEditErrorsAndNoChange(t *testing.T) {
	root := t.TempDir()
	ws := t.TempDir()
	tctx := editCtx(root, ws)

	path := filepath.Join(ws, "a.txt")
	writeTestFile(t, path, "alpha\nbeta\ngamma beta\n")
	before, _ := os.ReadFile(path)
	checkUnchanged := func(label string) {
		t.Helper()
		after, _ := os.ReadFile(path)
		if string(after) != string(before) {
			t.Errorf("%s: файл изменён: %q", label, after)
		}
	}

	if _, err := runEdit(t, tctx, map[string]any{"path": "a.txt", "old_string": "missing", "new_string": "x"}); err == nil {
		t.Error("old_string отсутствует — должна быть ошибка")
	}
	checkUnchanged("count==0")

	_, err := runEdit(t, tctx, map[string]any{"path": "a.txt", "old_string": "beta", "new_string": "B"})
	if err == nil || !strings.Contains(err.Error(), "2") {
		t.Errorf("count>1 без replace_all должен вернуть число вхождений: %v", err)
	}
	checkUnchanged("count>1")

	if _, err := runEdit(t, tctx, map[string]any{"path": "a.txt", "old_string": "beta", "new_string": "B", "replace_all": true}); err != nil {
		t.Fatalf("replace_all: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "alpha\nB\ngamma B\n" {
		t.Errorf("replace_all результат = %q", got)
	}
	before = []byte("alpha\nB\ngamma B\n")

	if _, err := runEdit(t, tctx, map[string]any{"path": "a.txt", "old_string": "B", "new_string": "B", "replace_all": true}); err == nil {
		t.Error("old_string == new_string должен быть ошибкой")
	}
	checkUnchanged("no-op")

	if _, err := runEdit(t, tctx, map[string]any{"path": "a.txt", "old_string": "alpha"}); err == nil {
		t.Error("отсутствующий new_string должен быть ошибкой (не путать с пустой строкой)")
	}
	checkUnchanged("missing new_string")

	if _, err := runEdit(t, tctx, map[string]any{"path": "a.txt", "old_string": "", "new_string": "x"}); err == nil {
		t.Error("пустой old_string должен быть ошибкой")
	}
	checkUnchanged("empty old_string")

	if _, err := runEdit(t, tctx, map[string]any{"path": "a.txt", "old_string": "alpha\n", "new_string": ""}); err != nil {
		t.Fatalf("new_string=\"\" (удаление): %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "B\ngamma B\n" {
		t.Errorf("удаление фрагмента = %q", got)
	}

	binPath := filepath.Join(ws, "bin.dat")
	if err := os.WriteFile(binPath, []byte("abc\x00def"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := runEdit(t, tctx, map[string]any{"path": "bin.dat", "old_string": "abc", "new_string": "xyz"}); err == nil || !strings.Contains(err.Error(), "бинарн") {
		t.Errorf("бинарный файл должен отклоняться: %v", err)
	}
	if got, _ := os.ReadFile(binPath); string(got) != "abc\x00def" {
		t.Errorf("бинарный файл изменён: %q", got)
	}
}

func TestEditGuards(t *testing.T) {
	root := t.TempDir()
	ws := t.TempDir()
	outside := t.TempDir()
	tctx := editCtx(root, ws)
	tctx.DataDir = filepath.Join(ws, "customdata")
	tctx.KnowledgeDir = filepath.Join(ws, "kbdir")

	escape := filepath.Join(outside, "escape.txt")
	writeTestFile(t, escape, "secret\n")
	if _, err := runEdit(t, tctx, map[string]any{"path": "../escape.txt", "old_string": "secret", "new_string": "pwned"}); err == nil {
		t.Error("../escape.txt должен быть запрещён")
	}
	if got, _ := os.ReadFile(escape); string(got) != "secret\n" {
		t.Errorf("файл вне корня изменён: %q", got)
	}

	// junction/symlink каталога наружу
	linkDir := filepath.Join(ws, "link_out")
	makeJunction(t, outside, linkDir)
	if _, err := runEdit(t, tctx, map[string]any{"path": "link_out/escape.txt", "old_string": "secret", "new_string": "pwned"}); err == nil {
		t.Error("путь через junction наружу должен быть запрещён")
	}
	if got, _ := os.ReadFile(escape); string(got) != "secret\n" {
		t.Errorf("файл через junction изменён: %q", got)
	}

	// symlink на файл внутри корня — запись в символическую ссылку запрещена
	target := filepath.Join(ws, "target.txt")
	writeTestFile(t, target, "target hello\n")
	if makeSymlink(t, target, filepath.Join(ws, "sym.txt")) {
		_, err := runEdit(t, tctx, map[string]any{"path": "sym.txt", "old_string": "hello", "new_string": "bye"})
		if err == nil || !strings.Contains(err.Error(), "символическую") {
			t.Errorf("запись в symlink должна быть запрещена: %v", err)
		}
		if got, _ := os.ReadFile(target); string(got) != "target hello\n" {
			t.Errorf("цель symlink изменена: %q", got)
		}
	}

	for _, forbidden := range []string{".git/config", ".env", ".env.local", "node_modules/a.js", "data/x.txt", "customdata/f.txt", "kbdir/k.md"} {
		p := filepath.Join(ws, filepath.FromSlash(forbidden))
		writeTestFile(t, p, "hello\n")
		if _, err := runEdit(t, tctx, map[string]any{"path": forbidden, "old_string": "hello", "new_string": "bye"}); err == nil {
			t.Errorf("запись в %s должна быть запрещена", forbidden)
		}
		if got, _ := os.ReadFile(p); string(got) != "hello\n" {
			t.Errorf("%s изменён: %q", forbidden, got)
		}
	}

	if _, err := runEdit(t, tctx, map[string]any{"path": "sub", "old_string": "a", "new_string": "b"}); err == nil {
		t.Error("каталог должен быть ошибкой")
	}
	if err := os.MkdirAll(filepath.Join(ws, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := runEdit(t, tctx, map[string]any{"path": "sub", "old_string": "a", "new_string": "b"}); err == nil || !strings.Contains(err.Error(), "каталог") {
		t.Errorf("каталог должен быть ошибкой: %v", err)
	}
	if _, err := runEdit(t, tctx, map[string]any{"path": "nope.txt", "old_string": "a", "new_string": "b"}); err == nil {
		t.Error("несуществующий файл должен быть ошибкой")
	}
	if _, err := os.Stat(filepath.Join(ws, "nope.txt")); !os.IsNotExist(err) {
		t.Error("edit не должен создавать файл")
	}
}

func TestEditReadOnlyRolesDenied(t *testing.T) {
	root := t.TempDir()
	ws := t.TempDir()
	path := filepath.Join(ws, "a.txt")
	writeTestFile(t, path, "hello\n")
	for _, role := range []string{"reviewer", "plan", "explore"} {
		tctx := editCtx(root, ws)
		tctx.Role = role
		if _, err := runEdit(t, tctx, map[string]any{"path": "a.txt", "old_string": "hello", "new_string": "bye"}); err == nil {
			t.Errorf("%s: edit должен быть запрещён", role)
		} else if !strings.Contains(err.Error(), "только для чтения") {
			t.Errorf("%s: неожиданная ошибка: %v", role, err)
		}
		if got, _ := os.ReadFile(path); string(got) != "hello\n" {
			t.Errorf("%s: файл изменён: %q", role, got)
		}
	}
}

func TestEditParallelFileLock(t *testing.T) {
	root := t.TempDir()
	ws := t.TempDir()
	tctx := editCtx(root, ws)

	// Разные файлы правятся параллельно.
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		name := fmt.Sprintf("file%d.txt", i)
		writeTestFile(t, filepath.Join(ws, name), "start\n")
		wg.Add(1)
		go func(name string) {
			defer wg.Done()
			if _, err := runEdit(t, tctx, map[string]any{"path": name, "old_string": "start", "new_string": "done"}); err != nil {
				t.Errorf("edit %s: %v", name, err)
			}
		}(name)
	}
	wg.Wait()
	for i := 0; i < 10; i++ {
		name := fmt.Sprintf("file%d.txt", i)
		if got, _ := os.ReadFile(filepath.Join(ws, name)); string(got) != "done\n" {
			t.Errorf("%s = %q", name, got)
		}
	}

	// Один файл: 20 параллельных замен по уникальным якорям — ни одна не теряется.
	var b strings.Builder
	for i := 1; i <= 20; i++ {
		fmt.Fprintf(&b, "ANCHOR_%02d\n", i)
	}
	shared := filepath.Join(ws, "shared.txt")
	writeTestFile(t, shared, b.String())
	errs := make(chan error, 20)
	for i := 1; i <= 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			oldS := fmt.Sprintf("ANCHOR_%02d", i)
			newS := fmt.Sprintf("DONE_%02d", i)
			_, err := runEdit(t, tctx, map[string]any{"path": "shared.txt", "old_string": oldS, "new_string": newS})
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("параллельный edit одного файла: %v", err)
		}
	}
	got, _ := os.ReadFile(shared)
	for i := 1; i <= 20; i++ {
		if !strings.Contains(string(got), fmt.Sprintf("DONE_%02d\n", i)) {
			t.Errorf("потеряна замена %d в общем файле: %q", i, got)
		}
	}
	if strings.Contains(string(got), "ANCHOR_") {
		t.Errorf("остались незаменённые якоря: %q", got)
	}
}

func TestEditPreservesFilePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("биты прав POSIX на Windows не проверяются")
	}
	root := t.TempDir()
	ws := t.TempDir()
	tctx := editCtx(root, ws)

	script := filepath.Join(ws, "run.sh")
	writeTestFile(t, script, "echo hello\n")
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := runEdit(t, tctx, map[string]any{"path": "run.sh", "old_string": "hello", "new_string": "bye"}); err != nil {
		t.Fatalf("edit: %v", err)
	}
	if info, err := os.Stat(script); err != nil || info.Mode().Perm()&0o111 == 0 {
		t.Errorf("edit сбросил +x: %v %v", info.Mode().Perm(), err)
	}

	// self_write и workspace_write существующего файла тоже сохраняют права.
	rootScript := filepath.Join(root, "tool.sh")
	writeTestFile(t, rootScript, "echo 1\n")
	if err := os.Chmod(rootScript, 0o755); err != nil {
		t.Fatal(err)
	}
	selfWrite := findTool(t, SelfTools(), "self_write")
	if _, err := selfWrite.Execute(context.Background(), map[string]any{"path": "tool.sh", "content": "echo 2\n"}, editCtx(root, ws)); err != nil {
		t.Fatalf("self_write: %v", err)
	}
	if info, err := os.Stat(rootScript); err != nil || info.Mode().Perm()&0o111 == 0 {
		t.Errorf("self_write сбросил +x: %v %v", info.Mode().Perm(), err)
	}
	wsScript := filepath.Join(ws, "ws.sh")
	writeTestFile(t, wsScript, "echo 1\n")
	if err := os.Chmod(wsScript, 0o755); err != nil {
		t.Fatal(err)
	}
	wsWrite := findTool(t, WorkspaceTools(), "workspace_write")
	if _, err := wsWrite.Execute(context.Background(), map[string]any{"path": "ws.sh", "content": "echo 2\n"}, editCtx(root, ws)); err != nil {
		t.Fatalf("workspace_write: %v", err)
	}
	if info, err := os.Stat(wsScript); err != nil || info.Mode().Perm()&0o111 == 0 {
		t.Errorf("workspace_write сбросил +x: %v %v", info.Mode().Perm(), err)
	}
}
