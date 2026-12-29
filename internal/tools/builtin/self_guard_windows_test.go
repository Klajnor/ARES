//go:build windows

package builtin

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"ares/internal/tools"
)

// winShortPathPrefixed возвращает 8.3-форму пути через GetShortPathNameW, передавая
// длинный путь с префиксом `\\?\` (контракт Win32 для путей > MAX_PATH); префикс с
// результата снимается.
func winShortPathPrefixed(t *testing.T, p string) string {
	t.Helper()
	arg := p
	if !strings.HasPrefix(arg, `\\?\`) && !strings.HasPrefix(arg, `\\.\`) && !strings.HasPrefix(arg, `\??\`) {
		if len(arg) >= 248 && filepath.IsAbs(arg) {
			if strings.HasPrefix(arg, `\\`) {
				arg = `\\?\UNC\` + arg[2:]
			} else {
				arg = `\\?\` + arg
			}
		}
	}
	ptr, err := syscall.UTF16PtrFromString(arg)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]uint16, 32768)
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("GetShortPathNameW")
	n, _, _ := proc.Call(uintptr(unsafe.Pointer(ptr)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 || int(n) >= len(buf) {
		t.Skip("GetShortPathNameW unavailable for this path")
	}
	s := syscall.UTF16ToString(buf[:n])
	for _, prefix := range []string{`\\?\UNC\`, `\\.\UNC\`, `\??\UNC\`} {
		if len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix) {
			s = `\\` + s[len(prefix):]
			break
		}
	}
	for _, prefix := range []string{`\\?\`, `\\.\`, `\??\`} {
		if strings.HasPrefix(s, prefix) {
			s = s[len(prefix):]
			break
		}
	}
	return s
}

// winShortPath возвращает путь в формате 8.3 (если для тома включены 8.3 имена), иначе скипает тест.
func winShortPath(t *testing.T, p string) string {
	t.Helper()
	ptr, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]uint16, 32768)
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("GetShortPathNameW")
	n, _, _ := proc.Call(uintptr(unsafe.Pointer(ptr)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 || int(n) >= len(buf) {
		t.Skip("GetShortPathNameW unavailable for this path")
	}
	return syscall.UTF16ToString(buf[:n])
}

// TestSelfWriteGuardsWin32PathNormalization: Win32 отбрасывает хвостовые пробелы и точки в каждом
// компоненте пути (".git " открывает ".git"), поэтому guard'ы обязаны сравнивать нормализованный
// реальный путь, а не буквальную запись.
func TestSelfWriteGuardsWin32PathNormalization(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	ctx := defaultCtx(root)
	// нестандартные фактические dataDir/knowledgeDir из конфига
	ctx.DataDir = filepath.Join(root, "store")
	ctx.KnowledgeDir = filepath.Join(root, "kb")
	for _, dir := range []string{".git", filepath.Join(".git", "hooks"), "node_modules", "data", "store", "kb", "src"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeTestFile(t, filepath.Join(root, ".git", "config"), "orig\n")

	// нормализованный RealRel действительно указывает на защищённый каталог
	resolved, err := ResolveInsideRoot(root, ".git /hooks/pre-commit")
	if err != nil {
		t.Fatalf("ResolveInsideRoot(.git /hooks/pre-commit): %v", err)
	}
	if resolved.Rel != ".git /hooks/pre-commit" {
		t.Errorf("Rel = %q, want %q", resolved.Rel, ".git /hooks/pre-commit")
	}
	if !strings.EqualFold(resolved.RealRel, ".git/hooks/pre-commit") {
		t.Errorf("RealRel = %q, want .git/hooks/pre-commit", resolved.RealRel)
	}

	write := findTool(t, SelfTools(), "self_write")
	forbidden := []string{
		".git /newfile", ".git./newfile", ".GIT ./newfile", ".git /hooks/pre-commit",
		"node_modules /a.js", "node_modules./a.js",
		"data /x.txt", "data./x.txt",
		"store /x.txt", "store./nested/new.txt",
		"kb /note.md",
	}
	for _, rel := range forbidden {
		if _, err := write.Execute(context.Background(), map[string]any{"path": rel, "content": "x"}, ctx); err == nil {
			t.Errorf("self_write(%q) должен быть запрещён", rel)
		}
	}
	for _, p := range []string{
		filepath.Join(root, ".git", "newfile"),
		filepath.Join(root, ".git", "hooks", "pre-commit"),
		filepath.Join(root, "node_modules", "a.js"),
		filepath.Join(root, "data", "x.txt"),
		filepath.Join(root, "store", "x.txt"),
		filepath.Join(root, "store", "nested", "new.txt"),
		filepath.Join(root, "kb", "note.md"),
	} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("файл %s не должен существовать (err=%v)", p, err)
		}
	}

	// edit того же файла через имя с хвостовым пробелом тоже запрещён
	edit := findTool(t, []tools.Tool{EditTool()}, "edit")
	if out, err := edit.Execute(context.Background(), map[string]any{"path": ".git /config", "old_string": "orig", "new_string": "hacked"}, ctx); err == nil {
		t.Errorf("edit(.git /config) должен быть запрещён, вывод: %q", out)
	}
	if got, err := os.ReadFile(filepath.Join(root, ".git", "config")); err != nil || string(got) != "orig\n" {
		t.Errorf(".git/config изменён: %q, %v", got, err)
	}

	// легитимные пути (в т.ч. имя с пробелом внутри) по-прежнему разрешены
	for _, rel := range []string{"src/a.txt", "data2/x.txt", ".gitignore", ".github/workflows/ci.yml", "my notes/file name.txt", "node_modules_backup/x.txt"} {
		if _, err := write.Execute(context.Background(), map[string]any{"path": rel, "content": "ok " + rel}, ctx); err != nil {
			t.Errorf("self_write(%q) должен быть разрешён: %v", rel, err)
		}
	}
}

// TestWorkspaceWriteGuardWin32PathNormalization: те же нормализации Win32 в workspace-корне.
func TestWorkspaceWriteGuardWin32PathNormalization(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	ws := t.TempDir()
	ctx := tools.ToolContext{
		RootDir:       root,
		WorkspaceDir:  ws,
		WorkspaceDirs: []string{ws},
		DataDir:       filepath.Join(ws, "store"),
		KnowledgeDir:  filepath.Join(ws, "kb"),
	}
	for _, dir := range []string{".git", "node_modules", "store", "kb"} {
		if err := os.MkdirAll(filepath.Join(ws, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeTestFile(t, filepath.Join(ws, ".git", "config"), "orig\n")

	write := findTool(t, WorkspaceTools(), "workspace_write")
	for _, rel := range []string{".git /config", ".git./config", ".git /hooks/x", "store /x.txt", "store./x.txt", "kb /note.md"} {
		if _, err := write.Execute(context.Background(), map[string]any{"path": rel, "content": "x"}, ctx); err == nil {
			t.Errorf("workspace_write(%q) должен быть запрещён", rel)
		}
	}
	for _, p := range []string{
		filepath.Join(ws, ".git", "hooks", "x"),
		filepath.Join(ws, "store", "x.txt"),
		filepath.Join(ws, "kb", "note.md"),
	} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("файл %s не должен существовать (err=%v)", p, err)
		}
	}
	if got, err := os.ReadFile(filepath.Join(ws, ".git", "config")); err != nil || string(got) != "orig\n" {
		t.Errorf(".git/config изменён: %q, %v", got, err)
	}
	for _, rel := range []string{"src/a.txt", "node_modules_backup/x.js", "my notes/file name.txt"} {
		if _, err := write.Execute(context.Background(), map[string]any{"path": rel, "content": "ok " + rel}, ctx); err != nil {
			t.Errorf("workspace_write(%q) должен быть разрешён: %v", rel, err)
		}
	}
}

// TestSelfWriteGuardShortNames: 8.3 short names (NODE_M~1 → node_modules) не обходят guard.
func TestSelfWriteGuardShortNames(t *testing.T) {
	root := t.TempDir()
	ctx := defaultCtx(root)
	if err := os.MkdirAll(filepath.Join(root, "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	short := winShortPath(t, filepath.Join(root, "node_modules"))
	base := filepath.Base(short)
	if base == "node_modules" || !strings.Contains(base, "~") {
		t.Skipf("8.3 short names недоступны для node_modules: %q", short)
	}
	relShort := base + "/x.js"

	resolved, err := ResolveInsideRoot(root, relShort)
	if err != nil {
		t.Fatalf("ResolveInsideRoot(%q): %v", relShort, err)
	}
	if !strings.EqualFold(resolved.RealRel, "node_modules/x.js") {
		t.Errorf("RealRel(%q) = %q, want node_modules/x.js", relShort, resolved.RealRel)
	}

	write := findTool(t, SelfTools(), "self_write")
	if _, err := write.Execute(context.Background(), map[string]any{"path": relShort, "content": "x"}, ctx); err == nil {
		t.Errorf("self_write(%q) через 8.3 short name должен быть запрещён", relShort)
	}
	if _, err := os.Stat(filepath.Join(root, "node_modules", "x.js")); !os.IsNotExist(err) {
		t.Error("файл в node_modules через 8.3 short name создан")
	}
}

// TestSelfWriteGuardsLongPathShortNames: на длинном пути (> MAX_PATH, > 260 символов)
// 8.3 short names в глубоких сегментах всё равно раскрываются (Win32-вызовы идут с
// префиксом `\\?\`), поэтому guard'ы отклоняют запись в node_modules/.git/dataDir
// через короткие имена, а легитимная запись по длинному пути разрешена.
func TestSelfWriteGuardsLongPathShortNames(t *testing.T) {
	root := t.TempDir()
	ctx := defaultCtx(root)
	deep := root
	for i := 0; len(filepath.Join(deep, "node_modules", "LongFileName.txt")) <= 300; i++ {
		if i > 40 {
			t.Fatalf("не удалось построить путь длиннее 300 символов: %q", deep)
		}
		deep = filepath.Join(deep, fmt.Sprintf("LongDirectorySegment%02d", i))
	}
	if len(deep) <= 260 {
		t.Fatalf("длина тестового каталога %d <= 260: %q", len(deep), deep)
	}
	deepAbs := deep
	for _, sub := range []string{"node_modules", ".git", "LongDataDirectory"} {
		if err := os.MkdirAll(`\\?\`+filepath.Join(deepAbs, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(`\\?\`+filepath.Join(deepAbs, "node_modules", "config.txt"), []byte("orig\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(`\\?\` + deepAbs) })

	nmShort := filepath.Base(winShortPathPrefixed(t, filepath.Join(deepAbs, "node_modules")))
	if nmShort == "node_modules" || !strings.Contains(nmShort, "~") {
		t.Skipf("8.3 short names недоступны для node_modules: %q", nmShort)
	}
	storeShort := filepath.Base(winShortPathPrefixed(t, filepath.Join(deepAbs, "LongDataDirectory")))
	if storeShort == "LongDataDirectory" || !strings.Contains(storeShort, "~") {
		t.Skipf("8.3 short names недоступны для LongDataDirectory: %q", storeShort)
	}
	shortRoot := winShortPathPrefixed(t, root)
	shortDeep := winShortPathPrefixed(t, deepAbs)
	if !strings.Contains(filepath.Base(shortDeep), "~") {
		t.Skipf("8.3 short names недоступны для длинного каталога: %q", shortDeep)
	}
	shortRel, err := filepath.Rel(shortRoot, shortDeep)
	if err != nil || strings.HasPrefix(shortRel, "..") {
		t.Fatalf("короткий относительный путь от %q к %q: %q, %v", shortRoot, shortDeep, shortRel, err)
	}
	longRel, err := filepath.Rel(root, deepAbs)
	if err != nil {
		t.Fatalf("длинный относительный путь: %v", err)
	}

	// нормализация раскрывает 8.3 short name на длинном пути
	resolved, err := ResolveInsideRoot(root, filepath.Join(shortRel, nmShort, "x.js"))
	if err != nil {
		t.Fatalf("ResolveInsideRoot(%q): %v", filepath.Join(shortRel, nmShort, "x.js"), err)
	}
	if !strings.EqualFold(filepath.ToSlash(resolved.RealRel), filepath.ToSlash(filepath.Join(longRel, "node_modules", "x.js"))) {
		t.Errorf("RealRel(%q) = %q, want %q", filepath.Join(shortRel, nmShort, "x.js"), resolved.RealRel, filepath.Join(longRel, "node_modules", "x.js"))
	}

	write := findTool(t, SelfTools(), "self_write")
	forbidden := []string{
		filepath.Join(shortRel, nmShort, "evil.js"),
		filepath.Join(longRel, ".git ", "evil.js"),
		filepath.Join(longRel, ".git.", "evil.js"),
	}
	for _, rel := range forbidden {
		if _, err := write.Execute(context.Background(), map[string]any{"path": rel, "content": "x"}, ctx); err == nil {
			t.Errorf("self_write(%q) должен быть запрещён", rel)
		}
	}
	for _, p := range []string{
		`\\?\` + filepath.Join(deepAbs, "node_modules", "evil.js"),
		`\\?\` + filepath.Join(deepAbs, ".git", "evil.js"),
	} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("файл %s не должен существовать (err=%v)", p, err)
		}
	}

	// edit существующего файла через 8.3 short name длинного пути запрещён
	edit := findTool(t, []tools.Tool{EditTool()}, "edit")
	if out, err := edit.Execute(context.Background(), map[string]any{
		"path": filepath.Join(shortRel, nmShort, "config.txt"), "old_string": "orig", "new_string": "hacked",
	}, ctx); err == nil {
		t.Errorf("edit через 8.3 short name длинного пути должен быть запрещён, вывод: %q", out)
	}
	if got, err := os.ReadFile(`\\?\` + filepath.Join(deepAbs, "node_modules", "config.txt")); err != nil || string(got) != "orig\n" {
		t.Errorf("node_modules/config.txt изменён: %q, %v", got, err)
	}

	// легитимный длинный путь по-прежнему разрешён
	if _, err := write.Execute(context.Background(), map[string]any{
		"path": filepath.Join(longRel, "src", "ok.txt"), "content": "ok",
	}, ctx); err != nil {
		t.Errorf("self_write по легитимному длинному пути должен быть разрешён: %v", err)
	}
	if _, err := os.Stat(`\\?\` + filepath.Join(deepAbs, "src", "ok.txt")); err != nil {
		t.Errorf("легитимный файл не создан: %v", err)
	}

	// workspace_write: 8.3 short name длинного пути не обходит guard данных (.git / dataDir);
	// node_modules в workspace_write не запрещён по дизайну (см. isWorkspaceWriteForbidden).
	wsCtx := ctx
	wsCtx.WorkspaceDir = root
	wsCtx.WorkspaceDirs = []string{root}
	wsCtx.DataDir = filepath.Join(deepAbs, "LongDataDirectory")
	wsWrite := findTool(t, WorkspaceTools(), "workspace_write")
	for _, rel := range []string{
		filepath.Join(shortRel, storeShort, "evil.js"),
		filepath.Join(longRel, ".git ", "evil-ws.js"),
		filepath.Join(longRel, ".git.", "evil-ws.js"),
	} {
		if _, err := wsWrite.Execute(context.Background(), map[string]any{"path": rel, "content": "x"}, wsCtx); err == nil {
			t.Errorf("workspace_write(%q) должен быть запрещён", rel)
		}
	}
	if _, err := os.Stat(`\\?\` + filepath.Join(deepAbs, "LongDataDirectory", "evil.js")); !os.IsNotExist(err) {
		t.Error("файл в dataDir через 8.3 short name создан")
	}
	if _, err := wsWrite.Execute(context.Background(), map[string]any{
		"path": filepath.Join(longRel, "src", "ok-ws.txt"), "content": "ok",
	}, wsCtx); err != nil {
		t.Errorf("workspace_write по легитимному длинному пути должен быть разрешён: %v", err)
	}
}
