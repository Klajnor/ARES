package builtin

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"ares/internal/fsutil"
	"ares/internal/tools"
)

func defaultCtx(root string) tools.ToolContext {
	return tools.ToolContext{
		RootDir:      root,
		DataDir:      filepath.Join(root, "data"),
		KnowledgeDir: filepath.Join(root, "data", "knowledge"),
	}
}

func TestToolExecutionModes(t *testing.T) {
	all := append(SelfTools(), KnowledgeTools()...)
	wantSequential := map[string]bool{
		"self_write": true, "self_checks": true, "self_commit": true, "self_reset": true,
		"self_branch": true, "self_push": true, "self_merge": true, "self_trial": true,
		"knowledge_write": true, "knowledge_sync": true,
	}
	for _, tool := range all {
		got := strings.EqualFold(strings.TrimSpace(tool.ExecutionMode), "sequential")
		if want := wantSequential[tool.Name]; got != want {
			t.Errorf("%s: sequential=%v, want %v", tool.Name, got, want)
		}
	}
	// read-only self_* и остальные knowledge_* остаются параллельными
	for _, name := range []string{"self_list", "self_read", "self_log", "self_diff", "knowledge_read", "knowledge_search", "knowledge_list"} {
		if wantSequential[name] {
			t.Fatalf("bad test table for %s", name)
		}
		tool := findTool(t, all, name)
		if tool.ExecutionMode != "" && !strings.EqualFold(tool.ExecutionMode, "parallel") {
			t.Errorf("%s: ExecutionMode = %q, want parallel/empty", name, tool.ExecutionMode)
		}
	}
}

func TestRunChecksSequenceFailFastAndReport(t *testing.T) {
	cases := []struct {
		name      string
		failAt    int
		wantSteps int
		wantOK    bool
	}{
		{"build fail", 0, 1, false},
		{"vet fail", 1, 2, false},
		{"all green", -1, 3, true},
	}
	labels := []string{"build", "vet", "test"}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			called := 0
			steps := make([]func() checkOutcome, len(labels))
			for i, label := range labels {
				idx := i
				lbl := label
				steps[i] = func() checkOutcome {
					called++
					if idx == tc.failAt {
						return checkOutcome{ok: false, summary: lbl + ": FAIL", output: lbl + " boom"}
					}
					return checkOutcome{ok: true, summary: lbl + ": OK", output: lbl + " fine"}
				}
			}
			checks := runChecksSequence(steps)
			if called != tc.wantSteps {
				t.Fatalf("выполнено шагов = %d, want %d", called, tc.wantSteps)
			}
			ok, report := formatProjectChecksReport(checks)
			if ok != tc.wantOK {
				t.Errorf("ok = %v, want %v", ok, tc.wantOK)
			}
			if !tc.wantOK && !strings.Contains(report, "ПРОВЕРКИ НЕ ПРОЙДЕНЫ") {
				t.Errorf("нет заголовка провала: %q", report)
			}
			if tc.wantOK && !strings.Contains(report, "ВСЁ ЗЕЛЁНОЕ") {
				t.Errorf("нет заголовка успеха: %q", report)
			}
			for i, label := range labels {
				ran := i < tc.wantSteps
				has := strings.Contains(report, "["+label+": ")
				if ran && !has {
					t.Errorf("в отчёте нет секции выполненного шага %s: %q", label, report)
				}
				if !ran && has {
					t.Errorf("в отчёте есть секция незапущенного шага %s: %q", label, report)
				}
			}
		})
	}
}

func TestResolveInsideRootGuard(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	outside := t.TempDir()
	resolved, err := ResolveInsideRoot(root, "a/b.txt")
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Rel != "a/b.txt" || resolved.RealRel != "a/b.txt" {
		t.Fatalf("resolved = %+v", resolved)
	}
	for _, bad := range []string{"../escape.txt", "sub/../../escape.txt", filepath.Join(outside, "x.txt"), "", "   "} {
		if _, err := ResolveInsideRoot(root, bad); err == nil {
			t.Errorf("путь %q должен быть отклонён", bad)
		}
	}
	if runtime.GOOS == "windows" {
		// регистр в пути корня не должен ломать проверку
		resolved, err = ResolveInsideRoot(strings.ToUpper(root), "A/B.TXT")
		if err != nil {
			t.Errorf("регистр пути корня: %v", err)
		}
		if !strings.EqualFold(resolved.Rel, "a/b.txt") {
			t.Errorf("Rel = %q", resolved.Rel)
		}
	}

	// junction наружу
	outsideTarget := filepath.Join(outside, "target")
	if err := os.MkdirAll(outsideTarget, 0o755); err != nil {
		t.Fatal(err)
	}
	makeJunction(t, outsideTarget, filepath.Join(root, "escape"))
	if _, err := ResolveInsideRoot(root, "escape/x.txt"); err == nil {
		t.Error("путь через junction наружу должен быть отклонён")
	}
}

func TestWriteForbidden(t *testing.T) {
	t.Parallel()
	forbidden := []string{
		".git/config", ".GIT/config", "sub/.Git/HEAD", "node_modules/a.js", "sub/node_modules/x",
		"data/x", "Data/X.txt", "DATA/sub/file", ".env", ".ENV", ".env.local", ".Env.production",
		"sub/.env", "sub/.env.example", ".envrc", "sub/.envrc", ".environment", "", "/",
	}
	for _, rel := range forbidden {
		if !IsWriteForbidden(rel) {
			t.Errorf("IsWriteForbidden(%q) = false, want true", rel)
		}
	}
	allowed := []string{"src/a.go", "integrations/x.go", "data2/x", "meta/data/x", ".gitignore", ".github/workflows/ci.yml", "envrc", "node_modules_backup/x"}
	for _, rel := range allowed {
		if IsWriteForbidden(rel) {
			t.Errorf("IsWriteForbidden(%q) = true, want false", rel)
		}
	}
}

func TestSelfWriteGuardAndAtomicity(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	outside := t.TempDir()
	ctx := defaultCtx(root)
	// нестандартные фактические dataDir/knowledgeDir из конфига
	ctx.DataDir = filepath.Join(root, "store")
	ctx.KnowledgeDir = filepath.Join(root, "kb")
	for _, dir := range []string{".git", "node_modules", "data", "sub/node_modules", "store", "kb", "src"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeTestFile(t, filepath.Join(root, ".git", "HEAD"), "ref: refs/heads/main\n")
	// junction внутри корня на защищённые каталоги
	makeJunction(t, filepath.Join(root, ".git"), filepath.Join(root, "innocent-git"))
	makeJunction(t, filepath.Join(root, "store"), filepath.Join(root, "storelink"))
	makeJunction(t, filepath.Join(root, "kb"), filepath.Join(root, "kblink"))
	makeJunction(t, filepath.Join(root, "data"), filepath.Join(root, "datalink"))
	// junction наружу
	outsideTarget := filepath.Join(outside, "out")
	if err := os.MkdirAll(outsideTarget, 0o755); err != nil {
		t.Fatal(err)
	}
	makeJunction(t, outsideTarget, filepath.Join(root, "escape"))
	// symlink на файл наружу (на Windows без привилегии может быть недоступен)
	outsideFile := filepath.Join(outside, "secret.txt")
	writeTestFile(t, outsideFile, "secret\n")
	hasFileSymlink := makeSymlink(t, outsideFile, filepath.Join(root, "linkfile.txt"))

	write := findTool(t, SelfTools(), "self_write")
	read := findTool(t, SelfTools(), "self_read")
	list := findTool(t, SelfTools(), "self_list")

	forbidden := []string{
		"data/x.txt", "Data/X.txt", ".GIT/config", ".git/config", "node_modules/a.js", "sub/node_modules/x",
		".env", ".ENV", ".env.local", "sub/.env.example", ".envrc", "sub/.envrc",
		"store/x.txt", "store/nested/new.txt", "kb/x.txt", "kb/new/file.txt",
		"storelink/x.txt", "kblink/x.txt", "datalink/x.txt", "innocent-git/config", "innocent-git/dir/x",
		"../escape.txt", "sub/../../escape.txt", filepath.Join(outside, "evil.txt"),
		"escape/x.txt", "",
	}
	if hasFileSymlink {
		forbidden = append(forbidden, "linkfile.txt")
	}
	for _, rel := range forbidden {
		_, err := write.Execute(context.Background(), map[string]any{"path": rel, "content": "x"}, ctx)
		if err == nil {
			t.Errorf("self_write(%q) должен быть запрещён", rel)
		}
	}
	if _, err := os.Stat(filepath.Join(outside, "evil.txt")); !os.IsNotExist(err) {
		t.Error("файл записан за пределы корня")
	}
	if _, err := os.Stat(filepath.Join(root, ".git", "config")); !os.IsNotExist(err) {
		t.Error("запись в .git через junction прошла")
	}
	if _, err := os.Stat(filepath.Join(root, "store", "x.txt")); !os.IsNotExist(err) {
		t.Error("запись в dataDir прошла")
	}

	// разрешённые пути
	for _, rel := range []string{"src/a.txt", "integrations/new.go", ".github/workflows/ci.yml", "data2/x.txt", "notes/envrc.txt"} {
		out, err := write.Execute(context.Background(), map[string]any{"path": rel, "content": "hello " + rel}, ctx)
		if err != nil {
			t.Errorf("self_write(%q): %v", rel, err)
			continue
		}
		if !strings.HasPrefix(out, "Записано: "+strings.ReplaceAll(rel, `\`, "/")) {
			t.Errorf("self_write(%q) = %q", rel, out)
		}
		got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil || string(got) != "hello "+rel {
			t.Errorf("содержимое %q = %q, %v", rel, got, err)
		}
	}
	// атомарность: временных файлов не осталось
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.Contains(d.Name(), ".tmp-") {
			t.Errorf("остался временный файл %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// перезапись
	if _, err := write.Execute(context.Background(), map[string]any{"path": "src/a.txt", "content": "v2"}, ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(root, "src", "a.txt")); string(got) != "v2" {
		t.Errorf("перезапись = %q", got)
	}
	if _, err := write.Execute(context.Background(), map[string]any{"path": "src/a.txt"}, ctx); err == nil {
		t.Error("self_write без content должен быть ошибкой")
	}
	if _, err := write.Execute(context.Background(), map[string]any{"path": "src/a.txt", "content": 123}, ctx); err == nil {
		t.Error("self_write с не-строковым content должен быть ошибкой")
	}

	// чтение .git и data разрешено, в т.ч. через junction внутри корня
	if _, err := read.Execute(context.Background(), map[string]any{"path": ".git/HEAD"}, ctx); err != nil {
		t.Errorf("self_read .git: %v", err)
	}
	writeTestFile(t, filepath.Join(root, "data", "note.txt"), "данные\n")
	out, err := read.Execute(context.Background(), map[string]any{"path": "data/note.txt"}, ctx)
	if err != nil || !strings.Contains(out, "1: данные") {
		t.Errorf("self_read data = %q, %v", out, err)
	}
	if _, err := read.Execute(context.Background(), map[string]any{"path": "escape/secret.txt"}, ctx); err == nil {
		t.Error("self_read через junction наружу должен быть запрещён")
	}
	if _, err := list.Execute(context.Background(), map[string]any{"path": "escape"}, ctx); err == nil {
		t.Error("self_list через junction наружу должен быть запрещён")
	}
	if _, err := write.Execute(context.Background(), map[string]any{"path": "src", "content": "x"}, ctx); err == nil {
		t.Error("запись в каталог должна быть ошибкой")
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// TestSelfReadBinaryLongLineAndBigFile: NUL-бинарники отклоняются, гигантская строка
// обрезается, большой файл (20 МБ) отдаёт первую страницу потоково.
func TestSelfReadBinaryLongLineAndBigFile(t *testing.T) {
	root := t.TempDir()
	ctx := defaultCtx(root)
	read := findTool(t, SelfTools(), "self_read")

	if err := os.WriteFile(filepath.Join(root, "bin.dat"), []byte("abc\x00def"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := read.Execute(context.Background(), map[string]any{"path": "bin.dat"}, ctx); err == nil || !strings.Contains(err.Error(), "бинарн") {
		t.Errorf("бинарный файл должен отклоняться: %v", err)
	}

	// Одна очень длинная строка без \n обрезается до ~2000 рун с «…».
	longLine := strings.Repeat("я", 5000)
	writeTestFile(t, filepath.Join(root, "long.txt"), longLine)
	out, err := read.Execute(context.Background(), map[string]any{"path": "long.txt"}, ctx)
	if err != nil {
		t.Fatalf("self_read длинной строки: %v", err)
	}
	if !strings.Contains(out, "1: я") || !strings.Contains(out, "…") {
		t.Errorf("длинная строка не обрезана: %q", out[:minInt(len(out), 80)])
	}
	var firstLine string
	if idx := strings.Index(out, "\n"); idx >= 0 {
		firstLine = out[idx+1:]
	}
	if n := len([]rune(firstLine)); n > 2100 {
		t.Errorf("строка вывода не ограничена: %d рун", n)
	}

	// Файл 20 МБ: первая страница — ровно 1000 строк + подсказка, без чтения хвоста в выдачу.
	bigPath := filepath.Join(root, "huge.txt")
	f, err := os.Create(bigPath)
	if err != nil {
		t.Fatal(err)
	}
	line := strings.Repeat("x", 19999) + "\n" // ~20 КБ × 1000 = 20 МБ
	for i := 0; i < 1000; i++ {
		if _, err := f.WriteString(line); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	out, err = read.Execute(context.Background(), map[string]any{"path": "huge.txt"}, ctx)
	if err != nil {
		t.Fatalf("self_read большого файла: %v", err)
	}
	if !strings.Contains(out, "huge.txt (строки 1-") || !strings.Contains(out, "продолжение: start_line=") {
		t.Errorf("большой файл: нет пометки продолжения: %q", out[:minInt(len(out), 120)])
	}
	if strings.Count(out, "\n") > 1002 {
		t.Errorf("большой файл: слишком много строк в выдаче: %d", strings.Count(out, "\n"))
	}
	if n := len([]rune(out)); n > maxReadChars+500 {
		t.Errorf("большой файл: выдача %d рун > лимита %d", n, maxReadChars)
	}
	_ = longLine
}

func TestSelfReadAndList(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	ctx := defaultCtx(root)
	writeTestFile(t, filepath.Join(root, "a.txt"), "l1\r\nl2\nl3\nl4")
	writeTestFile(t, filepath.Join(root, "big.txt"), strings.Repeat("x\n", 1500))
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "zeta"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(root, "alpha.txt"), "a")

	read := findTool(t, SelfTools(), "self_read")
	out, err := read.Execute(context.Background(), map[string]any{"path": "a.txt"}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "a.txt (строки 1-4 из 4)") || !strings.Contains(out, "1: l1\n2: l2\n3: l3\n4: l4") {
		t.Errorf("self_read = %q", out)
	}
	out, err = read.Execute(context.Background(), map[string]any{"path": "a.txt", "start_line": 2.0, "end_line": 3.0}, ctx)
	if err != nil || !strings.Contains(out, "2: l2\n3: l3") || strings.Contains(out, "1: l1") {
		t.Errorf("self_read range = %q, %v", out, err)
	}
	out, err = read.Execute(context.Background(), map[string]any{"path": "a.txt", "start_line": 10.0}, ctx)
	if err != nil || !strings.Contains(out, "(пусто)") {
		t.Errorf("self_read вне диапазона = %q, %v", out, err)
	}
	// big.txt (1500 строк): потоковая пагинация вместо ошибки «диапазон слишком большой».
	out, err = read.Execute(context.Background(), map[string]any{"path": "big.txt"}, ctx)
	if err != nil {
		t.Fatalf("self_read страницы 1 big.txt: %v", err)
	}
	if !strings.Contains(out, "1: x") || !strings.Contains(out, "1000: x") || strings.Contains(out, "\n1001: x") {
		t.Errorf("self_read страница 1 big.txt неожиданна: %q", out[:minInt(len(out), 200)])
	}
	if !strings.Contains(out, "start_line=1001") {
		t.Errorf("self_read страница 1 big.txt без подсказки продолжения: %q", out[len(out)-120:])
	}
	out, err = read.Execute(context.Background(), map[string]any{"path": "big.txt", "start_line": 1001.0}, ctx)
	if err != nil {
		t.Fatalf("self_read страницы 2 big.txt: %v", err)
	}
	if !strings.Contains(out, "big.txt (строки 1001-1500 из 1500)") || !strings.Contains(out, "1001: x") || !strings.Contains(out, "1500: x") {
		t.Errorf("self_read страница 2 big.txt = %.200q", out)
	}
	out, err = read.Execute(context.Background(), map[string]any{"path": "big.txt", "start_line": 1.0, "end_line": 1500.0}, ctx)
	if err != nil {
		t.Fatalf("self_read явного широкого диапазона: %v", err)
	}
	if !strings.Contains(out, "1000: x") || strings.Contains(out, "\n1001: x") || !strings.Contains(out, "start_line=1001") {
		t.Errorf("self_read end_line=1500 должен вернуть максимум 1000 строк: %.200q", out)
	}
	if _, err := read.Execute(context.Background(), map[string]any{"path": "missing.txt"}, ctx); err == nil {
		t.Error("self_read отсутствующего файла должен быть ошибкой")
	}
	if _, err := read.Execute(context.Background(), map[string]any{"path": "zeta"}, ctx); err == nil {
		t.Error("self_read каталога должен быть ошибкой")
	}
	if _, err := read.Execute(context.Background(), map[string]any{"path": "../x"}, ctx); err == nil {
		t.Error("self_read вне корня должен быть ошибкой")
	}

	list := findTool(t, SelfTools(), "self_list")
	out, err = list.Execute(context.Background(), map[string]any{}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, ".git") || strings.Contains(out, "node_modules") {
		t.Errorf("self_list показывает скрытые каталоги: %q", out)
	}
	lines := strings.Split(out, "\n")
	if len(lines) != 4 || lines[0] != "zeta/" || lines[1] != "a.txt" || lines[2] != "alpha.txt" || lines[3] != "big.txt" {
		t.Errorf("self_list порядок/содержимое = %q", out)
	}
	emptyDir := filepath.Join(root, "empty")
	if err := os.MkdirAll(emptyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	out, err = list.Execute(context.Background(), map[string]any{"path": "empty"}, ctx)
	if err != nil || !strings.Contains(out, "(пусто)") {
		t.Errorf("self_list пустого = %q, %v", out, err)
	}
}

func TestSelfChecksGoModule(t *testing.T) {
	if _, err := os.Stat(`C:\Program Files\Go\bin\go.exe`); err != nil {
		if runtime.GOOS == "windows" {
			// Go может быть просто в PATH
		}
	}
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "go.mod"), "module example\n\ngo 1.27\n")
	writeTestFile(t, filepath.Join(root, "main.go"), "package main\n\nfunc main() {}\n")
	writeTestFile(t, filepath.Join(root, "main_test.go"), "package main\n\nimport \"testing\"\n\nfunc TestOK(t *testing.T) {}\n")
	ctx := defaultCtx(root)
	checks := findTool(t, SelfTools(), "self_checks")

	// Единственный настоящий go build/vet/test в этом пакете: проверяем реальную сборку,
	// vet и прогон тестов на крошечном модуле.
	out, err := checks.Execute(context.Background(), map[string]any{}, ctx)
	if err != nil {
		t.Fatalf("self_checks: %v", err)
	}
	for _, want := range []string{"ВСЁ ЗЕЛЁНОЕ", "[build: OK]", "[vet: OK]", "[test: OK]"} {
		if !strings.Contains(out, want) {
			t.Errorf("self_checks не содержит %q:\n%s", want, out)
		}
	}

	// Красные проверки: стаб возвращает отчёт как от runProjectChecks — проверяем,
	// что self_checks доносит красный результат и хвост вывода.
	stubProjectChecks(t, func(context.Context, string) (bool, string, error) {
		return false, "РЕЗУЛЬТАТ: ПРОВЕРКИ НЕ ПРОЙДЕНЫ\n\n[build: OK]\n\n[vet: OK]\n\n[test: FAIL (код 1)]\nboom", nil
	})
	writeTestFile(t, filepath.Join(root, "main_test.go"), "package main\n\nimport \"testing\"\n\nfunc TestBad(t *testing.T) { t.Fatal(\"boom\") }\n")
	out, err = checks.Execute(context.Background(), map[string]any{}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "ПРОВЕРКИ НЕ ПРОЙДЕНЫ") || !strings.Contains(out, "test: FAIL") || !strings.Contains(out, "boom") {
		t.Errorf("красный тест не отражён:\n%s", out)
	}

	// красная сборка
	stubProjectChecks(t, func(context.Context, string) (bool, string, error) {
		return false, "РЕЗУЛЬТАТ: ПРОВЕРКИ НЕ ПРОЙДЕНЫ\n\n[build: FAIL (код 1)]\nundefined()", nil
	})
	writeTestFile(t, filepath.Join(root, "main_test.go"), "package main\n\nimport \"testing\"\n\nfunc TestOK(t *testing.T) {}\n")
	writeTestFile(t, filepath.Join(root, "main.go"), "package main\n\nfunc main() { undefined() }\n")
	out, err = checks.Execute(context.Background(), map[string]any{}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "ПРОВЕРКИ НЕ ПРОЙДЕНЫ") || !strings.Contains(out, "build: FAIL") {
		t.Errorf("красная сборка не отражена:\n%s", out)
	}
}

func TestRunGoCheckTimeout(t *testing.T) {
	t.Parallel()
	goBin := findGoBinary()
	if goBin == "" {
		t.Skip("Go не найден")
	}
	outcome := runGoCheck(context.Background(), goBin, "test", []string{"version"}, t.TempDir(), time.Nanosecond)
	if outcome.ok || outcome.summary != "test: TIMEOUT" {
		t.Errorf("runGoCheck с истёкшим таймаутом = %+v, want test: TIMEOUT", outcome)
	}
	if buildCheckTimeout != 5*time.Minute || vetCheckTimeout != 5*time.Minute || testCheckTimeout != 20*time.Minute {
		t.Errorf("таймауты проверок = %v/%v/%v, want 5m/5m/20m", buildCheckTimeout, vetCheckTimeout, testCheckTimeout)
	}
}

func TestTruncate(t *testing.T) {
	t.Parallel()
	short := "abc"
	if got := fsutil.Truncate(short, 10); got != short {
		t.Errorf("short = %q", got)
	}
	long := strings.Repeat("я", 100)
	gotRU := fsutil.TruncateLang(long, 20, "ru")
	if len([]rune(gotRU)) > 20+40 || !strings.Contains(gotRU, "усечено") {
		t.Errorf("truncate ru = %q", gotRU)
	}
	gotEN := fsutil.TruncateLang(long, 20, "en")
	if len([]rune(gotEN)) > 20+40 || !strings.Contains(gotEN, "truncated") || strings.Contains(gotEN, "усечено") {
		t.Errorf("truncate en = %q", gotEN)
	}
	if got := fsutil.Truncate(long, 20); len([]rune(got)) > 20+40 {
		t.Errorf("truncate = %q", got)
	}
}
