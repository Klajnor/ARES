// Package builtin — встроенные инструменты ARES: self_*, knowledge_*, shell_exec.
package builtin

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"ares/internal/buildinfo"
	"ares/internal/fsutil"
	"ares/internal/security"
	"ares/internal/selfupdate"
	"ares/internal/tools"
)

const (
	maxOutput      = 6000
	maxReadChars   = 30000
	readLinesLimit = 1000
	// Раздельные таймауты проверок: полный go test ./... идёт дольше 5 минут (пакет tui ~4 минуты).
	buildCheckTimeout = 5 * time.Minute
	vetCheckTimeout   = 5 * time.Minute
	testCheckTimeout  = 20 * time.Minute
)

// ResolvedPath — результат проверки пути относительно корня ARES.
type ResolvedPath struct {
	// Abs — лексический путь внутри корня (для операций ФС).
	Abs string
	// Real — реальный путь с раскрытыми symlink/junction (для проверки границ и guard'ов).
	Real string
	// Rel — путь относительно корня с прямыми слэшами ("" для самого корня).
	Rel string
	// RealRel — реальный путь относительно реального корня (раскрывает junction/symlink внутри корня).
	RealRel string
	// Root — очищенный абсолютный корень, относительно которого вычислены Abs/Rel.
	Root string
}

// RealpathOfNearestExisting резолвит symlink/junction в существующих компонентах пути,
// а несуществующий остаток приклеивает лексически. На Windows дополнительно нормализует
// каждый компонент так, как его открывает Win32 (хвостовые пробелы/точки, 8.3 short names).
// Своя реализация вместо filepath.EvalSymlinks: на Windows EvalSymlinks не раскрывает junction.
func RealpathOfNearestExisting(abs string) (string, error) {
	return resolvePathLinks(filepath.Clean(abs), 0)
}

func resolvePathLinks(abs string, depth int) (string, error) {
	if depth > 40 {
		return "", fmt.Errorf("слишком много вложенных символических ссылок: %s", abs)
	}
	abs = filepath.Clean(abs)
	volume := filepath.VolumeName(abs)
	rest := strings.TrimLeft(strings.TrimPrefix(abs, volume), `\/`)
	sep := string(filepath.Separator)
	current := volume + sep
	if volume == "" {
		current = sep
	}
	if rest == "" {
		return current, nil
	}
	for _, part := range strings.Split(rest, sep) {
		if part == "" || part == "." {
			continue
		}
		next := filepath.Join(current, part)
		if target, err := os.Readlink(next); err == nil {
			target = strings.TrimPrefix(target, `\\?\`)
			target = strings.TrimPrefix(target, `\??\`)
			if !filepath.IsAbs(target) {
				target = filepath.Join(current, target)
			}
			resolved, err := resolvePathLinks(target, depth+1)
			if err != nil {
				return "", err
			}
			current = resolved
			continue
		}
		if runtime.GOOS == "windows" {
			next = normalizeWindowsComponent(current, part, next)
		}
		current = next
	}
	return current, nil
}

// normalizeWindowsComponent приводит компонент пути к тому имени, которое реально
// откроет Win32: снимает хвостовые пробелы и точки каждого компонента (`.git ` → `.git`,
// `data.` → `data`) и для существующего компонента раскрывает 8.3 short name
// (NODE_M~1 → node_modules) через fsutil.CanonicalPath. Без этого guard'ы
// (IsWriteForbidden, isWorkspaceWriteForbidden, IsInsideDir) сравнивали бы буквальную
// запись пути и пропускали запись в защищённые каталоги.
// Только для Windows: на остальных ОС имена файлов сравниваются буквально.
func normalizeWindowsComponent(current, part, next string) string {
	if part != "." && part != ".." {
		if trimmed := strings.TrimRight(part, " ."); trimmed != "" && trimmed != part {
			next = filepath.Join(current, trimmed)
		}
	}
	if _, err := os.Lstat(next); err != nil {
		return next
	}
	if canonical := fsutil.CanonicalPath(next); canonical != "" {
		return canonical
	}
	return next
}

// IsOutside сообщает, что target вне base (с учётом регистра на Windows).
func IsOutside(base, target string) bool {
	if runtime.GOOS == "windows" {
		base = strings.ToLower(base)
		target = strings.ToLower(target)
	}
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return true
	}
	return rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel)
}

// ResolveInsideRoot разрешает путь относительно корня ARES и запрещает выход за его пределы —
// и лексически, и по реальному пути (symlink/junction наружу).
func ResolveInsideRoot(rootDir, relPath string) (ResolvedPath, error) {
	if strings.TrimSpace(relPath) == "" {
		return ResolvedPath{}, errors.New("требуется path")
	}
	rootAbs, err := filepath.Abs(rootDir)
	if err != nil {
		return ResolvedPath{}, err
	}
	rootAbs = filepath.Clean(rootAbs)

	var abs string
	switch {
	case filepath.IsAbs(relPath):
		abs = filepath.Clean(relPath)
	case strings.HasPrefix(relPath, "/") || strings.HasPrefix(relPath, `\`):
		// Корневой путь без буквы диска: считаем от диска корня, как path.resolve.
		abs = filepath.Clean(filepath.VolumeName(rootAbs) + relPath)
	default:
		abs = filepath.Join(rootAbs, relPath)
	}
	if IsOutside(rootAbs, abs) {
		return ResolvedPath{}, fmt.Errorf("Путь выходит за пределы ARES: %s", relPath)
	}
	realRoot, err := RealpathOfNearestExisting(rootAbs)
	if err != nil {
		return ResolvedPath{}, err
	}
	realTarget, err := RealpathOfNearestExisting(abs)
	if err != nil {
		return ResolvedPath{}, err
	}
	if IsOutside(realRoot, realTarget) {
		return ResolvedPath{}, fmt.Errorf("Путь выходит за пределы ARES: %s", relPath)
	}
	rel, err := filepath.Rel(rootAbs, abs)
	if err != nil {
		return ResolvedPath{}, err
	}
	realRel, err := filepath.Rel(realRoot, realTarget)
	if err != nil {
		return ResolvedPath{}, err
	}
	if rel == "." {
		rel = ""
	}
	if realRel == "." {
		realRel = ""
	}
	return ResolvedPath{
		Abs:     abs,
		Real:    realTarget,
		Rel:     filepath.ToSlash(rel),
		RealRel: filepath.ToSlash(realRel),
		Root:    rootAbs,
	}, nil
}

// IsWriteForbidden: запись запрещена в .git, node_modules, data/ (первый сегмент), .env/.env.*
// — регистронезависимо, в любом месте дерева.
func IsWriteForbidden(rel string) bool {
	parts := strings.FieldsFunc(rel, func(r rune) bool { return r == '/' || r == '\\' })
	if len(parts) == 0 {
		return true
	}
	for i := range parts {
		parts[i] = strings.ToLower(parts[i])
	}
	for _, part := range parts {
		if part == ".git" || part == "node_modules" {
			return true
		}
	}
	if parts[0] == "data" {
		return true
	}
	base := parts[len(parts)-1]
	// запрещаем все имена, начинающиеся с .env (.env, .env.local, .envrc, .environment и т.п.)
	return strings.HasPrefix(base, ".env")
}

// IsInsideDir сообщает, что реальный путь targetReal находится внутри каталога dir
// (или совпадает с ним), с учётом ещё не существующих вложенных путей и symlink/junction.
func IsInsideDir(targetReal, dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return false
	}
	dirAbs, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	realDir, err := RealpathOfNearestExisting(dirAbs)
	if err != nil {
		return false
	}
	return !IsOutside(realDir, targetReal)
}

func dirsFirstEntries(dir string) ([]os.DirEntry, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	filtered := make([]os.DirEntry, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if name == ".git" || name == "node_modules" {
			continue
		}
		filtered = append(filtered, entry)
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		di, dj := filtered[i].IsDir(), filtered[j].IsDir()
		if di != dj {
			return di
		}
		ni, nj := strings.ToLower(filtered[i].Name()), strings.ToLower(filtered[j].Name())
		if ni != nj {
			return ni < nj
		}
		return filtered[i].Name() < filtered[j].Name()
	})
	return filtered, nil
}

// findGoBinary ищет бинарник go (делегирует в selfupdate → internal/gobin).
func findGoBinary() string {
	return selfupdate.FindGoBinary()
}

type checkOutcome struct {
	ok      bool
	summary string
	output  string
}

func runGoCheck(ctx context.Context, goBin string, label string, args []string, rootDir string, timeout time.Duration) checkOutcome {
	checkCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	res, err := selfupdate.RunProcess(checkCtx, goBin, append([]string{label}, args...), rootDir, timeout)
	output := strings.TrimSpace(res.Stdout + res.Stderr)
	if err == nil {
		return checkOutcome{ok: true, summary: label + ": OK", output: output}
	}
	if output == "" {
		output = err.Error()
	}
	if errors.Is(err, selfupdate.ErrTimeout) || errors.Is(checkCtx.Err(), context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return checkOutcome{ok: false, summary: label + ": TIMEOUT", output: output}
	}
	var exitErr *selfupdate.ExitError
	if errors.As(err, &exitErr) {
		return checkOutcome{ok: false, summary: fmt.Sprintf("%s: FAIL (код %d)", label, exitErr.Code), output: output}
	}
	return checkOutcome{ok: false, summary: label + ": FAIL (ошибка запуска)", output: output}
}

// projectChecks — хук runProjectChecks для self_checks/self_merge; в тестах подменяется стабом.
var projectChecks = runProjectChecks

// runChecksSequence выполняет шаги проверок по порядку и останавливается на первом упавшем.
func runChecksSequence(steps []func() checkOutcome) []checkOutcome {
	out := make([]checkOutcome, 0, len(steps))
	for _, step := range steps {
		check := step()
		out = append(out, check)
		if !check.ok {
			break
		}
	}
	return out
}

// runProjectChecks запускает go build/vet/test в rootDir и возвращает ok и готовый отчёт.
// При отсутствии Go возвращает ошибку с подсказкой. Шаги fail-fast: после упавшего проверки не запускаются.
func runProjectChecks(ctx context.Context, rootDir string) (bool, string, error) {
	goBin := findGoBinary()
	if goBin == "" {
		return false, "", errors.New("Go not found (go build/vet/test are impossible). Install Go (on this machine: C:\\Program Files\\Go\\bin) or run `ares setup-go` (or the go_sdk tool, action \"install\")")
	}
	checks := runChecksSequence([]func() checkOutcome{
		func() checkOutcome {
			return runGoCheck(ctx, goBin, "build", []string{"./..."}, rootDir, buildCheckTimeout)
		},
		func() checkOutcome { return runGoCheck(ctx, goBin, "vet", []string{"./..."}, rootDir, vetCheckTimeout) },
		func() checkOutcome {
			return runGoCheck(ctx, goBin, "test", []string{"./..."}, rootDir, testCheckTimeout)
		},
	})
	ok, report := formatProjectChecksReport(checks)
	return ok, report, nil
}

// formatProjectChecksReport собирает отчёт только по выполненным шагам проверок.
func formatProjectChecksReport(checks []checkOutcome) (bool, string) {
	failed := len(checks) > 0 && !checks[len(checks)-1].ok
	var b strings.Builder
	if failed {
		b.WriteString("РЕЗУЛЬТАТ: ПРОВЕРКИ НЕ ПРОЙДЕНЫ")
	} else {
		b.WriteString("РЕЗУЛЬТАТ: ВСЁ ЗЕЛЁНОЕ")
	}
	for _, check := range checks {
		b.WriteString(fmt.Sprintf("\n\n[%s]", check.summary))
		if check.output != "" {
			b.WriteString("\n")
			b.WriteString(fsutil.Truncate(check.output, 4000))
		}
	}
	return !failed, fsutil.Truncate(b.String(), 12000)
}

// readFileTool читает файл с нумерацией строк (общая логика self_read и workspace_read).
// Потоковое чтение: за вызов отдаётся до readLinesLimit строк и maxReadChars рун тела;
// хвост файла после набранной страницы не читается, продолжение — через start_line.
// Долгое чтение/пропуск строк отменяется по ctx (проверка каждые 64 строки); nil ctx → Background.
func readFileTool(ctx context.Context, resolved ResolvedPath, args map[string]any) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	info, err := os.Stat(resolved.Abs)
	if err != nil {
		return "", fmt.Errorf("Файл не найден: %s", resolved.Rel)
	}
	if info.IsDir() {
		return "", fmt.Errorf("Это каталог: %s", resolved.Rel)
	}
	f, err := os.Open(resolved.Abs)
	if err != nil {
		return "", err
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 64*1024)
	if peek, _ := r.Peek(8192); bytes.IndexByte(peek, 0) >= 0 {
		return "", fmt.Errorf("Файл выглядит как бинарный (содержит NUL-байты): %s", resolved.Rel)
	}
	start := 1
	if v, ok := tools.IntArg(args, "start_line"); ok && v > 1 {
		start = v
	}
	explicitEnd, explicitEndSet := 0, false
	if v, ok := tools.IntArg(args, "end_line"); ok && v >= 1 {
		explicitEnd, explicitEndSet = v, true
	}
	if explicitEndSet && start > explicitEnd {
		return fmt.Sprintf("(пусто) %s: строки %d-%d вне файла", resolved.Rel, start, explicitEnd), nil
	}
	body := make([]string, 0, 64)
	lineNo := 0
	lastShown := 0
	bodyRunes := 0
	eofReached := false
	hasMoreData := false
	nextStart := 0
	for {
		rawLine, rerr := r.ReadString('\n')
		if rerr != nil && rerr != io.EOF {
			return "", rerr
		}
		atEOF := rerr == io.EOF
		if atEOF && len(rawLine) == 0 {
			eofReached = true
			break
		}
		s := strings.TrimSuffix(rawLine, "\n")
		s = strings.TrimSuffix(s, "\r")
		lineNo++
		if lineNo&63 == 0 {
			if err := ctx.Err(); err != nil {
				return "", err
			}
		}
		if lineNo < start {
			if atEOF {
				eofReached = true
				break
			}
			continue
		}
		if explicitEndSet && lineNo > explicitEnd {
			hasMoreData = true
			nextStart = lineNo
			break
		}
		lineText := s
		if utf8.RuneCountInString(lineText) > 2000 {
			lineText = string([]rune(lineText)[:1999]) + "…"
		}
		lineStr := fmt.Sprintf("%d: %s", lineNo, lineText)
		lineRunes := utf8.RuneCountInString(lineStr) + 1
		if len(body) > 0 && (len(body) >= readLinesLimit || bodyRunes+lineRunes > maxReadChars) {
			// Эта строка — первая не показанная: останавливаемся на границе целой строки.
			hasMoreData = true
			nextStart = lineNo
			break
		}
		body = append(body, lineStr)
		bodyRunes += lineRunes
		lastShown = lineNo
		if atEOF {
			eofReached = true
			break
		}
		if explicitEndSet && lineNo == explicitEnd {
			if p, _ := r.Peek(1); len(p) > 0 {
				hasMoreData = true
				nextStart = lineNo + 1
			} else {
				eofReached = true
			}
			break
		}
	}
	if lastShown == 0 {
		if eofReached {
			endShown := lineNo
			if explicitEndSet && explicitEnd < endShown {
				endShown = explicitEnd
			}
			return fmt.Sprintf("(пусто) %s: строки %d-%d вне файла (всего %d)", resolved.Rel, start, endShown, lineNo), nil
		}
		return fmt.Sprintf("(пусто) %s: строки %d-%d вне файла", resolved.Rel, start, start), nil
	}
	var b strings.Builder
	if eofReached {
		b.WriteString(fmt.Sprintf("%s (строки %d-%d из %d)\n", resolved.Rel, start, lastShown, lineNo))
	} else {
		b.WriteString(fmt.Sprintf("%s (строки %d-%d)\n", resolved.Rel, start, lastShown))
	}
	b.WriteString(strings.Join(body, "\n"))
	if hasMoreData {
		b.WriteString(fmt.Sprintf("\n… (показаны строки %d-%d; продолжение: start_line=%d)", start, lastShown, nextStart))
	}
	return b.String(), nil
}

// SelfTools возвращает инструменты self_* (self_list, self_read, self_write, self_checks, self_commit,
// self_reset, self_log, self_diff, self_branch, self_push, self_merge).
func SelfTools() []tools.Tool {
	base := []tools.Tool{
		{
			Name:        "self_list",
			Description: `Показать содержимое каталога внутри корня ARES (каталоги с "/").`,
			Parameters:  []byte(`{"type":"object","properties":{"path":{"type":"string","description":"Путь относительно корня ARES (по умолчанию \".\")"}}}`),
			Execute: func(_ context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
				rel := "."
				if v, ok := tools.StringArg(args, "path"); ok && strings.TrimSpace(v) != "" {
					rel = v
				}
				resolved, err := ResolveInsideRoot(tctx.RootDir, rel)
				if err != nil {
					return "", err
				}
				info, err := os.Stat(resolved.Abs)
				if err != nil {
					return "", fmt.Errorf("Путь не найден: %s", rel)
				}
				if !info.IsDir() {
					return "", fmt.Errorf("Не каталог: %s", rel)
				}
				entries, err := dirsFirstEntries(resolved.Abs)
				if err != nil {
					return "", err
				}
				if len(entries) == 0 {
					shown := resolved.Rel
					if shown == "" {
						shown = "."
					}
					return fmt.Sprintf("(пусто) %s", shown), nil
				}
				lines := make([]string, 0, len(entries))
				for _, entry := range entries {
					name := entry.Name()
					if entry.IsDir() {
						name += "/"
					}
					lines = append(lines, name)
				}
				return strings.Join(lines, "\n"), nil
			},
		},
		{
			Name:        "self_read",
			Description: `Прочитать файл внутри корня ARES (с нумерацией строк). Возвращает до 1000 строк / 30 000 символов за вызов; для продолжения передайте start_line; бинарные файлы (NUL-байты) отклоняются.`,
			Parameters:  []byte(`{"type":"object","properties":{"path":{"type":"string","description":"Путь относительно корня ARES"},"start_line":{"type":"integer","description":"Первая строка (с 1)"},"end_line":{"type":"integer","description":"Последняя строка (включительно)"}},"required":["path"]}`),
			Execute: func(ctx context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
				relPath, _ := tools.StringArg(args, "path")
				resolved, err := ResolveInsideRoot(tctx.RootDir, relPath)
				if err != nil {
					return "", err
				}
				return readFileTool(ctx, resolved, args)
			},
		},
		{
			Name:          "self_write",
			Description:   `Записать файл внутри корня ARES (создаёт каталоги). Запрещено: .git, node_modules, data/ (и фактические dataDir/knowledgeDir), .env*, symlink-цели, выход за корень. Можно писать в cmd/, internal/, integrations/ и т.д.`,
			ExecutionMode: "sequential",
			Parameters:    []byte(`{"type":"object","properties":{"path":{"type":"string","description":"Путь относительно корня ARES"},"content":{"type":"string","description":"Полное новое содержимое файла"}},"required":["path","content"]}`),
			Execute: func(_ context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
				relPath, _ := tools.StringArg(args, "path")
				resolved, err := ResolveInsideRoot(tctx.RootDir, relPath)
				if err != nil {
					return "", err
				}
				if resolved.Rel == "" {
					return "", errors.New("Нельзя записать в корень ARES")
				}
				// Проверяем и лексический путь, и реальный: junction/symlink внутри корня
				// (например innocent → .git) не должен открывать запись в защищённый каталог.
				if IsWriteForbidden(resolved.Rel) {
					return "", fmt.Errorf("Запись запрещена: %s", resolved.Rel)
				}
				if IsWriteForbidden(resolved.RealRel) {
					if resolved.RealRel == resolved.Rel {
						return "", fmt.Errorf("Запись запрещена: %s", resolved.Rel)
					}
					return "", fmt.Errorf("Запись запрещена: %s (реальный путь: %s)", resolved.Rel, resolved.RealRel)
				}
				for _, dir := range []string{tctx.DataDir, tctx.KnowledgeDir} {
					if IsInsideDir(resolved.Real, dir) {
						return "", fmt.Errorf("Запись запрещена (каталог данных): %s", resolved.Rel)
					}
				}
				content, ok := tools.StringArg(args, "content")
				if !ok {
					return "", errors.New("self_write: требуется content (строка)")
				}
				var result, oldText, diffPath string
				diffOK := true
				err = withPathWriteLock(resolved.Abs, func() error {
					perm := os.FileMode(0o644)
					existed := false
					var info os.FileInfo
					if existing, statErr := os.Lstat(resolved.Abs); statErr == nil {
						if existing.Mode()&os.ModeSymlink != 0 {
							return fmt.Errorf("Запись в символическую ссылку запрещена: %s", resolved.Rel)
						}
						if existing.IsDir() {
							return fmt.Errorf("Это каталог: %s", resolved.Rel)
						}
						existed = true
						info = existing
						if p := existing.Mode().Perm(); p != 0 {
							perm = p
						}
					} else if !os.IsNotExist(statErr) {
						return statErr
					}
					var oldBytes []byte
					if existed {
						oldBytes, diffOK = readWritePreimage(tctx, resolved, info, true)
					}
					recordWriteSnapshot(tctx, resolved, perm, oldBytes, existed)
					if err := os.MkdirAll(filepath.Dir(resolved.Abs), 0o755); err != nil {
						return err
					}
					if err := fsutil.WriteFileAtomic(resolved.Abs, []byte(content), perm); err != nil {
						return err
					}
					result = fmt.Sprintf("Записано: %s (%d байт)", resolved.Rel, len(content))
					oldText, diffPath = string(oldBytes), resolved.Rel
					return nil
				})
				if err != nil {
					return "", err
				}
				if diffOK {
					emitWriteDiff(tctx, "self_write", diffPath, oldText, content)
				}
				return result, nil
			},
		},
		{
			Name:          "self_checks",
			Description:   `Проверить проект ARES: go build ./... + go vet ./... + go test ./... в корне. Возвращает статус и (усечённый) вывод. Запускайте перед self_commit.`,
			ExecutionMode: "sequential",
			Parameters:    []byte(`{"type":"object","properties":{}}`),
			Execute: func(ctx context.Context, _ map[string]any, tctx tools.ToolContext) (string, error) {
				_, report, err := projectChecks(ctx, tctx.RootDir)
				if err != nil {
					return "", err
				}
				return report, nil
			},
		},
		{
			Name:          "self_commit",
			Description:   `Закоммитить все текущие изменения в git-репозитории ARES (git add -A + git commit). Прямой коммит в main/master запрещён — создайте ветку evolution/<name> через self_branch. Вызывайте только после зелёных self_checks.`,
			ExecutionMode: "sequential",
			Parameters:    []byte(`{"type":"object","properties":{"message":{"type":"string","description":"Сообщение коммита"}},"required":["message"]}`),
			Execute: func(ctx context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
				message, _ := tools.StringArg(args, "message")
				out, err := selfupdate.New(tctx.RootDir).Commit(ctx, message)
				if err != nil {
					return "", err
				}
				buildinfo.ResetCache() // новый HEAD → свежие Commit/Version в Resolve
				if strings.TrimSpace(out) == "" {
					return "Коммит создан", nil
				}
				return out, nil
			},
		},
		{
			Name:          "self_reset",
			Description:   `Откатить все незакоммиченные изменения (git reset --hard HEAD + git clean -fd) — например, если правки не прошли проверки. Запрещён на ветках main/master (откатывайтесь только в ветке эволюции).`,
			ExecutionMode: "sequential",
			Parameters:    []byte(`{"type":"object","properties":{}}`),
			Execute: func(ctx context.Context, _ map[string]any, tctx tools.ToolContext) (string, error) {
				out, err := selfupdate.New(tctx.RootDir).Reset(ctx)
				buildinfo.ResetCache() // reset --hard мог изменить HEAD (ветка/коммит)
				return out, err
			},
		},
		{
			Name:        "self_log",
			Description: `Показать последние коммиты ARES (git log --oneline).`,
			Parameters:  []byte(`{"type":"object","properties":{"limit":{"type":"integer","description":"Сколько коммитов (по умолчанию 10)"}}}`),
			Execute: func(ctx context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
				limit := 10
				if v, ok := tools.IntArg(args, "limit"); ok {
					limit = v
				}
				if limit < 1 {
					limit = 1
				}
				if limit > 100 {
					limit = 100
				}
				out, err := selfupdate.New(tctx.RootDir).Log(ctx, limit)
				if err != nil {
					return "", err
				}
				return security.Redact(security.MaskURLs(out)), nil
			},
		},
		{
			Name:        "self_diff",
			Description: `Показать текущие изменения ARES: git status --short и git diff HEAD.`,
			Parameters:  []byte(`{"type":"object","properties":{}}`),
			Execute: func(ctx context.Context, _ map[string]any, tctx tools.ToolContext) (string, error) {
				manager := selfupdate.New(tctx.RootDir)
				status, err := manager.Status(ctx)
				if err != nil {
					return "", err
				}
				diff, err := manager.Diff(ctx)
				if err != nil {
					return "", err
				}
				if diff == "" {
					diff = "(нет изменений)"
				}
				return fsutil.Truncate(security.Redact(security.MaskURLs(fmt.Sprintf("status:\n%s\n\ndiff:\n%s", status, diff))), maxOutput), nil
			},
		},
	}
	return append(base,
		selfBranchTool(),
		selfPushTool(),
		selfMergeTool(),
		selfTrialTool(),
	)
}
