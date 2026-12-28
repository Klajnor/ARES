package builtin

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"ares/internal/fsutil"
	"ares/internal/tools"
)

const (
	maxSearchFileBytes = 8 << 20
	maxGrepLineRunes   = 300
)

// errSearchLimit — штатный ранний останов обхода при достижении max_results.
var errSearchLimit = errors.New("search limit reached")

// resolveSearchPath находит существующий путь (файл или каталог) по корням
// workspace → остальные workspace-корни → корень ARES. Пустой path = ".".
func resolveSearchPath(tctx tools.ToolContext, rawPath string) (ResolvedPath, error) {
	if strings.TrimSpace(rawPath) == "" {
		rawPath = "."
	}
	var firstErr error
	triedAny := false
	for _, root := range pathSearchRoots(tctx) {
		resolved, err := ResolveInsideRoot(root, rawPath)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		triedAny = true
		if _, statErr := os.Stat(resolved.Abs); statErr == nil {
			return resolved, nil
		}
	}
	if !triedAny && firstErr != nil {
		return ResolvedPath{}, firstErr
	}
	return ResolvedPath{}, fmt.Errorf("Путь не найден: %s", rawPath)
}

// skipSearchEntry — служебные каталоги, которые обход всегда пропускает.
func skipSearchEntry(name string) bool {
	return name == ".git" || name == "node_modules"
}

// truncateGrepLine обрезает одну строку вывода до max рун (одна строка = одна строка вывода).
func truncateGrepLine(line string, max int) string {
	if utf8.RuneCountInString(line) <= max {
		return line
	}
	r := []rune(line)
	return string(r[:max-1]) + "…"
}

// grepScanFile сканирует один файл построчно: NUL-бинарники и большие файлы пропускаются.
// Отмена ctx проверяется до открытия, каждые 64 строки и при попытке добавить совпадение сверх лимита.
// errSearchLimit возвращается только при РЕАЛЬНОМ превышении maxResults (есть (maxResults+1)-е совпадение),
// поэтому ровно maxResults совпадений не дают ложной пометки об усечении.
func grepScanFile(ctx context.Context, filePath, rel string, re *regexp.Regexp, matches *[]string, maxResults int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := os.Stat(filePath)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxSearchFileBytes {
		return nil
	}
	f, err := os.Open(filePath)
	if err != nil {
		return nil
	}
	defer f.Close()
	br := bufio.NewReaderSize(f, 64*1024)
	if peek, _ := br.Peek(8192); bytes.IndexByte(peek, 0) >= 0 {
		return nil
	}
	lineNo := 0
	for {
		raw, rerr := br.ReadString('\n')
		if rerr != nil && rerr != io.EOF {
			return nil
		}
		if rerr == io.EOF && len(raw) == 0 {
			break
		}
		lineNo++
		if lineNo&63 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		line := strings.TrimSuffix(raw, "\n")
		line = strings.TrimSuffix(line, "\r")
		if re.MatchString(line) {
			if len(*matches) >= maxResults {
				return errSearchLimit
			}
			*matches = append(*matches, fmt.Sprintf("%s:%d: %s", rel, lineNo, truncateGrepLine(line, maxGrepLineRunes)))
		}
		if rerr == io.EOF {
			break
		}
	}
	return nil
}

// validGlobSyntax проверяет синтаксис glob (путь или имя файла).
func validGlobSyntax(pattern string) error {
	norm := strings.ReplaceAll(pattern, "\\", "/")
	for strings.HasPrefix(norm, "./") {
		norm = norm[2:]
	}
	norm = strings.TrimPrefix(norm, "/")
	if norm == "" {
		return nil
	}
	for _, seg := range strings.Split(norm, "/") {
		if seg == "" || seg == "**" {
			continue
		}
		if _, err := path.Match(seg, "x"); err != nil {
			return err
		}
	}
	return nil
}

// grepMatchGlob: glob с "/" сопоставляется с относительным путём от корня поиска,
// без "/" — с базовым именем файла (на любой глубине).
func grepMatchGlob(globNorm, slashRel, base string) bool {
	if strings.Contains(globNorm, "/") {
		ok, err := path.Match(globNorm, slashRel)
		return err == nil && ok
	}
	ok, err := path.Match(globNorm, base)
	return err == nil && ok
}

// GrepTool возвращает инструмент grep — поиск по регулярному выражению (Go regexp/RE2).
func GrepTool() tools.Tool {
	return tools.Tool{
		Name:        "grep",
		Description: `Поиск по файлам без shell/rg: Go-регулярное выражение (RE2, синтаксис regexp) построчно. Формат результата: "путь:номер_строки: текст" (путь относительно базы поиска; строки длиннее 300 символов обрезаются). Обход пропускает каталоги .git и node_modules, бинарные файлы (NUL) и файлы больше 8 МиБ. path — файл или каталог (по умолчанию "."); glob — фильтр имён ("*.go") или путей с "/" ("internal/**/*.go"); 0 совпадений — не ошибка. Используйте вместо findstr/Select-String через shell_exec.`,
		Parameters:  []byte(`{"type":"object","properties":{"pattern":{"type":"string","description":"Go regexp (RE2) для поиска в строках файлов"},"path":{"type":"string","description":"Файл или каталог для поиска (относительно workspace или корня ARES; по умолчанию \".\")"},"glob":{"type":"string","description":"Фильтр файлов: \"*.go\" (имя файла) или \"dir/*.go\" / \"**/*.go\" (путь с /)"},"max_results":{"type":"integer","description":"Максимум совпадений (по умолчанию 100, от 1 до 500)"},"case_insensitive":{"type":"boolean","description":"Игнорировать регистр"}},"required":["pattern"]}`),
		Execute: func(ctx context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
			pattern, ok := tools.StringArg(args, "pattern")
			if !ok || pattern == "" {
				return "", errors.New("grep: требуется pattern (Go regexp)")
			}
			if err := ctx.Err(); err != nil {
				return "", err
			}
			caseInsensitive := false
			if v, ok := args["case_insensitive"].(bool); ok {
				caseInsensitive = v
			}
			if caseInsensitive && !strings.HasPrefix(pattern, "(?i") {
				pattern = "(?i)" + pattern
			}
			re, err := regexp.Compile(pattern)
			if err != nil {
				return "", fmt.Errorf("grep: некорректный regexp: %v", err)
			}
			globNorm := ""
			if rawGlob, ok := tools.StringArg(args, "glob"); ok && strings.TrimSpace(rawGlob) != "" {
				globNorm = strings.ReplaceAll(strings.TrimSpace(rawGlob), "\\", "/")
				if err := validGlobSyntax(globNorm); err != nil {
					return "", fmt.Errorf("grep: некорректный glob %q: %v", rawGlob, err)
				}
			}
			maxResults := 100
			if v, ok := tools.IntArg(args, "max_results"); ok {
				maxResults = v
			}
			if maxResults < 1 {
				maxResults = 1
			}
			if maxResults > 500 {
				maxResults = 500
			}
			rawPath, _ := tools.StringArg(args, "path")
			resolved, err := resolveSearchPath(tctx, rawPath)
			if err != nil {
				return "", err
			}
			info, err := os.Stat(resolved.Abs)
			if err != nil {
				return "", fmt.Errorf("Путь не найден: %s", rawPath)
			}
			matches := make([]string, 0, maxResults)
			var walkErr error
			if !info.IsDir() {
				walkErr = grepScanFile(ctx, resolved.Abs, filepath.Base(resolved.Abs), re, &matches, maxResults)
			} else {
				walkErr = filepath.WalkDir(resolved.Abs, func(p string, d fs.DirEntry, werr error) error {
					if err := ctx.Err(); err != nil {
						return err
					}
					if werr != nil {
						return nil
					}
					if d.IsDir() {
						if p != resolved.Abs && skipSearchEntry(d.Name()) {
							return filepath.SkipDir
						}
						return nil
					}
					if !d.Type().IsRegular() {
						return nil
					}
					rel, relErr := filepath.Rel(resolved.Abs, p)
					if relErr != nil {
						return nil
					}
					slashRel := filepath.ToSlash(rel)
					if globNorm != "" && !grepMatchGlob(globNorm, slashRel, d.Name()) {
						return nil
					}
					return grepScanFile(ctx, p, slashRel, re, &matches, maxResults)
				})
			}
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			limitReached := errors.Is(walkErr, errSearchLimit)
			if walkErr != nil && !limitReached {
				return "", walkErr
			}
			if len(matches) == 0 {
				return "(совпадений не найдено)", nil
			}
			out := strings.Join(matches, "\n")
			if limitReached {
				out += fmt.Sprintf("\n… (показаны первые %d совпадений; сузьте pattern/path или увеличьте max_results)", len(matches))
			}
			return fsutil.Truncate(out, maxReadChars), nil
		},
	}
}

// matchGlob сопоставляет glob с относительным slash-путём: "*.go" без "/" — по базовому
// имени на любой глубине; с "/" — посегментно, "**" матчит 0 и более сегментов.
func matchGlob(pattern, relSlash string) bool {
	pattern = strings.ReplaceAll(pattern, "\\", "/")
	for strings.HasPrefix(pattern, "./") {
		pattern = pattern[2:]
	}
	pattern = strings.TrimPrefix(pattern, "/")
	if !strings.Contains(pattern, "/") {
		ok, err := path.Match(pattern, path.Base(relSlash))
		return err == nil && ok
	}
	pSegs := splitNonEmptySegments(pattern)
	sSegs := splitNonEmptySegments(relSlash)
	type key struct{ i, j int }
	failed := map[key]bool{}
	var rec func(i, j int) bool
	rec = func(i, j int) bool {
		if failed[key{i, j}] {
			return false
		}
		res := false
		switch {
		case i == len(pSegs):
			res = j == len(sSegs)
		case pSegs[i] == "**":
			rest := i + 1
			for rest < len(pSegs) && pSegs[rest] == "**" {
				rest++
			}
			res = rec(rest, j) || (j < len(sSegs) && rec(i, j+1))
		case j == len(sSegs):
			res = false
		default:
			ok, err := path.Match(pSegs[i], sSegs[j])
			res = err == nil && ok && rec(i+1, j+1)
		}
		if !res {
			failed[key{i, j}] = true
		}
		return res
	}
	return rec(0, 0)
}

func splitNonEmptySegments(s string) []string {
	parts := strings.Split(s, "/")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

// GlobTool возвращает инструмент glob — поиск файлов по шаблону (с поддержкой "**").
func GlobTool() tools.Tool {
	return tools.Tool{
		Name:        "glob",
		Description: `Поиск путей файлов по glob-шаблону (не каталогов): "*.go" — имя файла на любой глубине; "internal/**/*.go" — с "/" и "**" (0 или более сегментов). Обход пропускает .git и node_modules; порядок лексический; 0 файлов — не ошибка. Используйте вместо поиска файлов через shell_exec.`,
		Parameters:  []byte(`{"type":"object","properties":{"pattern":{"type":"string","description":"Glob-шаблон, например \"*.go\", \"internal/**/*.go\", \"**/*_test.go\""},"path":{"type":"string","description":"Базовый каталог поиска (относительно workspace или корня ARES; по умолчанию \".\")"},"max_results":{"type":"integer","description":"Максимум файлов (по умолчанию 200, от 1 до 1000)"}},"required":["pattern"]}`),
		Execute: func(ctx context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
			pattern, ok := tools.StringArg(args, "pattern")
			if !ok || strings.TrimSpace(pattern) == "" {
				return "", errors.New("glob: требуется pattern")
			}
			if err := ctx.Err(); err != nil {
				return "", err
			}
			pattern = strings.TrimSpace(pattern)
			if err := validGlobSyntax(pattern); err != nil {
				return "", fmt.Errorf("glob: некорректный шаблон %q: %v", pattern, err)
			}
			maxResults := 200
			if v, ok := tools.IntArg(args, "max_results"); ok {
				maxResults = v
			}
			if maxResults < 1 {
				maxResults = 1
			}
			if maxResults > 1000 {
				maxResults = 1000
			}
			rawPath, _ := tools.StringArg(args, "path")
			resolved, err := resolveSearchPath(tctx, rawPath)
			if err != nil {
				return "", err
			}
			info, err := os.Stat(resolved.Abs)
			if err != nil {
				return "", fmt.Errorf("Путь не найден: %s", rawPath)
			}
			if !info.IsDir() {
				return "", fmt.Errorf("glob: не каталог: %s", rawPath)
			}
			matches := make([]string, 0, maxResults)
			walkErr := filepath.WalkDir(resolved.Abs, func(p string, d fs.DirEntry, werr error) error {
				if err := ctx.Err(); err != nil {
					return err
				}
				if werr != nil {
					return nil
				}
				if d.IsDir() {
					if p != resolved.Abs && skipSearchEntry(d.Name()) {
						return filepath.SkipDir
					}
					return nil
				}
				if !d.Type().IsRegular() {
					return nil
				}
				rel, relErr := filepath.Rel(resolved.Abs, p)
				if relErr != nil {
					return nil
				}
				slashRel := filepath.ToSlash(rel)
				if !matchGlob(pattern, slashRel) {
					return nil
				}
				// errSearchLimit — только если есть (maxResults+1)-й файл (реальное превышение),
				// а не сразу после добавления ровно maxResults-го.
				if len(matches) >= maxResults {
					if err := ctx.Err(); err != nil {
						return err
					}
					return errSearchLimit
				}
				matches = append(matches, slashRel)
				return nil
			})
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			limitReached := errors.Is(walkErr, errSearchLimit)
			if walkErr != nil && !limitReached {
				return "", walkErr
			}
			if len(matches) == 0 {
				return "(файлы не найдены)", nil
			}
			out := strings.Join(matches, "\n")
			if limitReached {
				out += fmt.Sprintf("\n… (показаны первые %d файлов; сузьте pattern/path или увеличьте max_results)", len(matches))
			}
			return fsutil.Truncate(out, maxReadChars), nil
		},
	}
}

// SearchTools возвращает инструменты поиска по коду: grep и glob (только чтение).
func SearchTools() []tools.Tool {
	return []tools.Tool{GrepTool(), GlobTool()}
}
