// Package prompttpl — шаблоны промптов из Markdown-файлов (в стиле pi):
// найденные файлы становятся слеш-командами TUI с подстановкой аргументов.
package prompttpl

import (
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

const (
	// maxTemplateSize — предел размера файла шаблона (более крупные пропускаются).
	maxTemplateSize = 256 << 10
	// maxExpandDepth — предел вложенности раскрытия default-значений ${N:-...}.
	maxExpandDepth = 16
)

// Template — один шаблон промпта. Source — "user" или "project".
type Template struct {
	Name         string
	Description  string
	ArgumentHint string
	Body         string
	Path         string
	Source       string
}

// validName проверяет имя команды: только [a-z0-9_-]+.
func validName(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			continue
		}
		return false
	}
	return true
}

// Discover ищет шаблоны в <settingsDir>/prompts/*.md (user) и
// <workspaceDir>/.ares/prompts/*.md (project). Только прямые .md-файлы;
// project перекрывает user по имени команды; результат отсортирован по имени.
func Discover(settingsDir, workspaceDir string) []Template {
	byName := map[string]Template{}
	load := func(dir, source string) {
		if strings.TrimSpace(dir) == "" {
			return
		}
		promptsDir := filepath.Join(dir, "prompts")
		if !realDir(promptsDir) {
			return
		}
		entries, err := os.ReadDir(promptsDir)
		if err != nil {
			return
		}
		for _, e := range entries {
			if e.IsDir() || e.Type()&os.ModeSymlink != 0 {
				continue
			}
			file := e.Name()
			if !strings.HasSuffix(file, ".md") {
				continue
			}
			name := strings.ToLower(strings.TrimSuffix(file, ".md"))
			if !validName(name) {
				continue
			}
			path := filepath.Join(promptsDir, file)
			if !regularFile(path) {
				continue
			}
			f, err := os.Open(path)
			if err != nil {
				continue
			}
			data, readErr := io.ReadAll(io.LimitReader(f, maxTemplateSize+1))
			_ = f.Close()
			if readErr != nil || len(data) > maxTemplateSize {
				continue
			}
			desc, hint, body := parseFile(string(data))
			byName[name] = Template{
				Name:         name,
				Description:  desc,
				ArgumentHint: hint,
				Body:         body,
				Path:         path,
				Source:       source,
			}
		}
	}
	load(settingsDir, "user")
	if strings.TrimSpace(workspaceDir) != "" {
		// Промежуточный компонент .ares тоже не должен быть симлинком/junction.
		aresDir := filepath.Join(workspaceDir, ".ares")
		if realDir(aresDir) {
			load(aresDir, "project")
		}
	}

	out := make([]Template, 0, len(byName))
	for _, t := range byName {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

// isLinkOrJunction сообщает, что путь — симлинк или junction (как в internal/sdk:
// на Windows Lstat может не выставлять ModeSymlink, но Readlink его читает).
func isLinkOrJunction(path string) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return true
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return true
	}
	_, err = os.Readlink(path)
	return err == nil
}

// realDir проверяет, что путь — настоящий каталог, а не симлинк/junction.
func realDir(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || isLinkOrJunction(path) {
		return false
	}
	return true
}

// regularFile проверяет, что путь — обычный файл, а не симлинк/junction.
func regularFile(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || isLinkOrJunction(path) {
		return false
	}
	return true
}

// parseFile разбирает файл шаблона: необязательный frontmatter с ---,
// ключи description/argument-hint, тело шаблона.
func parseFile(content string) (desc, hint, body string) {
	text := strings.ReplaceAll(content, "\r\n", "\n")
	text = strings.TrimPrefix(text, "\ufeff")
	lines := strings.Split(text, "\n")
	bodyStart := 0
	if len(lines) > 0 && strings.TrimSpace(lines[0]) == "---" {
		for i := 1; i < len(lines); i++ {
			line := lines[i]
			if strings.TrimSpace(line) == "---" {
				for _, fl := range lines[1:i] {
					key, val, ok := strings.Cut(fl, ":")
					if !ok {
						continue
					}
					key = strings.ToLower(strings.TrimSpace(key))
					val = unquote(strings.TrimSpace(val))
					switch key {
					case "description":
						desc = val
					case "argument-hint":
						hint = val
					}
				}
				bodyStart = i + 1
				break
			}
		}
	}
	body = strings.TrimSpace(strings.Join(lines[bodyStart:], "\n"))
	if desc == "" {
		desc = fallbackDescription(body)
	}
	return desc, hint, body
}

// unquote снимает парные кавычки вокруг значения frontmatter.
func unquote(s string) string {
	if len(s) >= 2 {
		if (s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'') {
			return s[1 : len(s)-1]
		}
	}
	return s
}

// fallbackDescription — первая непустая строка тела без markdown-заголовков.
func fallbackDescription(body string) string {
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		line = strings.TrimSpace(strings.TrimLeft(line, "#"))
		if line != "" {
			return line
		}
	}
	return ""
}

// ParseArgs разбирает строку аргументов по правилам pi: кавычка открывает
// строку только в начале аргумента, незакрытая кавычка остаётся текстом,
// \" внутри строки в кавычках даёт саму кавычку, прочие \ — как набраны.
func ParseArgs(s string) []string {
	rs := []rune(s)
	var args []string
	var cur strings.Builder
	started := false
	flush := func() {
		if started {
			args = append(args, cur.String())
			cur.Reset()
			started = false
		}
	}
	for i := 0; i < len(rs); {
		r := rs[i]
		if unicode.IsSpace(r) {
			flush()
			i++
			continue
		}
		if !started && (r == '"' || r == '\'') {
			if end := findClosingQuote(rs, i+1, r); end >= 0 {
				for j := i + 1; j < end; {
					if rs[j] == '\\' && j+1 < end && rs[j+1] == r {
						cur.WriteRune(r)
						j += 2
						continue
					}
					cur.WriteRune(rs[j])
					j++
				}
				started = true
				i = end + 1
				continue
			}
			// Незакрытая кавычка — обычный текст.
			cur.WriteRune(r)
			started = true
			i++
			continue
		}
		cur.WriteRune(r)
		started = true
		i++
	}
	flush()
	return args
}

// findClosingQuote ищет закрывающую кавычку q, начиная с позиции start;
// \" (обратный слеш перед той же кавычкой) закрывающей не считается.
func findClosingQuote(rs []rune, start int, q rune) int {
	for j := start; j < len(rs); j++ {
		if rs[j] == '\\' && j+1 < len(rs) && rs[j+1] == q {
			j++
			continue
		}
		if rs[j] == q {
			return j
		}
	}
	return -1
}

// Expand подставляет аргументы в тело шаблона: $1.., $@, $ARGUMENTS,
// ${N:-default}, ${@:-default}, ${@:N}, ${@:N:L}. Неизвестные и битые
// плейсхолдеры остаются как есть; $$ не имеет особого смысла.
func Expand(body string, args []string) string {
	return expand(body, args, 0)
}

func expand(body string, args []string, depth int) string {
	if depth > maxExpandDepth {
		// Предел вложенности: остаток возвращается как есть.
		return body
	}
	var b strings.Builder
	joined := strings.Join(args, " ")
	noBraceFrom := -1 // после первой неудачи поиска '}' его уже нет в остатке
	for i := 0; i < len(body); {
		if body[i] != '$' {
			b.WriteByte(body[i])
			i++
			continue
		}
		if i+1 >= len(body) {
			b.WriteByte('$')
			i++
			continue
		}
		next := body[i+1]
		switch {
		case next >= '0' && next <= '9':
			j := i + 1
			for j < len(body) && body[j] >= '0' && body[j] <= '9' {
				j++
			}
			n, _ := strconv.Atoi(body[i+1 : j])
			if n < 1 {
				b.WriteString(body[i:j])
			} else if n <= len(args) {
				b.WriteString(args[n-1])
			}
			i = j
		case next == '@':
			b.WriteString(joined)
			i += 2
		case strings.HasPrefix(body[i:], "$ARGUMENTS"):
			b.WriteString(joined)
			i += len("$ARGUMENTS")
		case next == '{':
			end := -1
			if noBraceFrom < 0 || i+2 < noBraceFrom {
				end = strings.IndexByte(body[i+2:], '}')
				if end < 0 {
					noBraceFrom = i + 2
				}
			}
			if end < 0 {
				b.WriteByte('$')
				i++
				continue
			}
			stop := i + 2 + end + 1
			inner := body[i+2 : i+2+end]
			if repl, ok := expandBraced(inner, args, depth); ok {
				b.WriteString(repl)
			} else {
				b.WriteString(body[i:stop])
			}
			i = stop
		default:
			b.WriteByte('$')
			i++
		}
	}
	return b.String()
}

// expandBraced разбирает содержимое ${...}.
func expandBraced(inner string, args []string, depth int) (string, bool) {
	joined := strings.Join(args, " ")
	if strings.HasPrefix(inner, "@") {
		rest := inner[1:]
		if strings.HasPrefix(rest, ":-") {
			if joined == "" {
				return expand(rest[2:], args, depth+1), true
			}
			return joined, true
		}
		if !strings.HasPrefix(rest, ":") {
			return "", false
		}
		parts := strings.Split(rest[1:], ":")
		if len(parts) > 2 {
			return "", false
		}
		n, ok := parseNonNeg(parts[0])
		if !ok {
			return "", false
		}
		start := n - 1
		if start < 0 {
			start = 0
		}
		if start > len(args) {
			start = len(args)
		}
		end := len(args)
		if len(parts) == 2 {
			l, ok := parseNonNeg(parts[1])
			if !ok {
				return "", false
			}
			end = start + l
			if end > len(args) {
				end = len(args)
			}
		}
		return strings.Join(args[start:end], " "), true
	}
	// Позиционный ${N} или ${N:-default}.
	j := 0
	for j < len(inner) && inner[j] >= '0' && inner[j] <= '9' {
		j++
	}
	if j == 0 {
		return "", false
	}
	n, err := strconv.Atoi(inner[:j])
	if err != nil || n < 1 {
		return "", false
	}
	rest := inner[j:]
	switch {
	case rest == "":
		if n <= len(args) {
			return args[n-1], true
		}
		return "", true
	case strings.HasPrefix(rest, ":-"):
		if n <= len(args) && args[n-1] != "" {
			return args[n-1], true
		}
		return expand(rest[2:], args, depth+1), true
	default:
		return "", false
	}
}

// parseNonNeg разбирает неотрицательное целое.
func parseNonNeg(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, false
	}
	return n, true
}
