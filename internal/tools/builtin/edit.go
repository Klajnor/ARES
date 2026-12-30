package builtin

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"ares/internal/fsutil"
	"ares/internal/tools"
)

// maxEditFileBytes — предел размера файла для точечной правки через edit.
const maxEditFileBytes = 16 << 20

// normalizeNewlines возвращает raw с заменёнными на "\n" переводами строк "\r\n" и карту
// idx длины len(norm)+1: idx[j] — индекс в raw, соответствующий j-му символу norm
// (idx[len(norm)] == len(raw)); i-й символ "\n" в norm указывает на "\r" в raw.
func normalizeNewlines(raw string) (string, []int) {
	if !strings.Contains(raw, "\r\n") {
		idx := make([]int, len(raw)+1)
		for i := range idx {
			idx[i] = i
		}
		return raw, idx
	}
	var b strings.Builder
	b.Grow(len(raw))
	idx := make([]int, 0, len(raw)+1)
	for i := 0; i < len(raw); i++ {
		idx = append(idx, i)
		if raw[i] == '\r' && i+1 < len(raw) && raw[i+1] == '\n' {
			b.WriteByte('\n')
			i++
			continue
		}
		b.WriteByte(raw[i])
	}
	idx = append(idx, len(raw))
	return b.String(), idx
}

// eolStyle определяет стиль перевода строки для новых строк фрагмента raw[start:end]:
// (а) первый "\n" внутри фрагмента; (б) иначе первый "\n" после фрагмента; (в) иначе
// последний "\n" перед фрагментом; (г) иначе "\n" (в файле нет переводов строк).
// Одиночный "\r" (старый Mac) переводом строки не считается.
func eolStyle(raw string, start, end int) string {
	styleAt := func(nl int) string {
		if nl > 0 && raw[nl-1] == '\r' {
			return "\r\n"
		}
		return "\n"
	}
	if i := strings.IndexByte(raw[start:end], '\n'); i >= 0 {
		return styleAt(start + i)
	}
	if i := strings.IndexByte(raw[end:], '\n'); i >= 0 {
		return styleAt(end + i)
	}
	if i := strings.LastIndexByte(raw[:start], '\n'); i >= 0 {
		return styleAt(i)
	}
	return "\n"
}

// pathSearchRoots — порядок корней-кандидатов для путей тулов: workspace по умолчанию,
// остальные workspace-корни, затем корень ARES (без дублей; на Windows без учёта регистра).
func pathSearchRoots(tctx tools.ToolContext) []string {
	roots := make([]string, 0, len(tctx.WorkspaceDirs)+2)
	seen := map[string]bool{}
	add := func(raw string) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return
		}
		key := filepath.Clean(raw)
		if runtime.GOOS == "windows" {
			key = strings.ToLower(key)
		}
		if seen[key] {
			return
		}
		seen[key] = true
		roots = append(roots, raw)
	}
	add(workspaceDir(tctx))
	for _, root := range workspaceAllowedRoots(tctx) {
		add(root)
	}
	add(tctx.RootDir)
	return roots
}

// findExistingPath ищет существующий файл/каталог по корням pathSearchRoots:
// побеждает первый корень, где ResolveInsideRoot успешен и путь существует.
func findExistingPath(tctx tools.ToolContext, rawPath string) (ResolvedPath, error) {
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
		if _, statErr := os.Lstat(resolved.Abs); statErr == nil {
			return resolved, nil
		}
	}
	if !triedAny && firstErr != nil {
		return ResolvedPath{}, firstErr
	}
	return ResolvedPath{}, fmt.Errorf("Файл не найден: %s", rawPath)
}

// EditTool возвращает инструмент edit — точечную замену фрагмента в существующем файле.
// Не создаёт новые файлы; параллельный (мьютекс на путь файла).
func EditTool() tools.Tool {
	return tools.Tool{
		Name:        "edit",
		Description: `Точечная замена точного фрагмента в существующем файле (не перезаписывайте весь файл ради пары строк — используйте edit; для новых файлов и полной перезаписи есть self_write/workspace_write). old_string должен встречаться в файле ровно один раз, иначе верните больше контекста или задайте replace_all=true. \n и \r\n в old_string совпадают с любым переводом строки; байты вне заменяемого фрагмента не меняются (смешанные переводы строк сохраняются), новые строки new_string получают стиль перевода строки заменяемого фрагмента (или ближайшей строки файла); права доступа сохраняются. Файл обязан уже существовать. Пути относительные: сначала workspace по умолчанию, затем остальные workspace-корни, затем корень ARES; абсолютные — внутри разрешённых корней.`,
		Parameters:  []byte(`{"type":"object","properties":{"path":{"type":"string","description":"Путь к существующему файлу (относительно workspace или корня ARES)"},"old_string":{"type":"string","description":"Точный существующий фрагмент текста для замены (непустой)"},"new_string":{"type":"string","description":"Новый текст; может быть пустой строкой для удаления фрагмента"},"replace_all":{"type":"boolean","description":"Заменить все вхождения old_string (по умолчанию false — только уникальное вхождение)"}},"required":["path","old_string","new_string"]}`),
		Execute: func(_ context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
			rawPath, _ := tools.StringArg(args, "path")
			resolved, err := findExistingPath(tctx, rawPath)
			if err != nil {
				return "", err
			}
			oldString, ok := tools.StringArg(args, "old_string")
			if !ok || oldString == "" {
				return "", errors.New("edit: требуется непустой old_string")
			}
			newString, ok := tools.StringArg(args, "new_string")
			if !ok {
				return "", errors.New("edit: требуется new_string (строка; пустая строка удаляет фрагмент)")
			}
			replaceAll := false
			if v, ok := args["replace_all"].(bool); ok {
				replaceAll = v
			}

			// Общий per-path мьютекс (edit/self_write/workspace_write): все проверки,
			// чтение pre-image, снапшот первого касания и запись — под ним.
			var result, oldText, newText, diffPath string
			err = withPathWriteLock(resolved.Abs, func() error {
				if isReadOnlyRole(tctx.Role) {
					return fmt.Errorf("edit запрещён для роли только для чтения: %s", tctx.Role)
				}
				if resolved.Rel == "" {
					return errors.New("edit: нельзя изменить корень")
				}
				if IsWriteForbidden(resolved.Rel) {
					return fmt.Errorf("Запись запрещена: %s", resolved.Rel)
				}
				if IsWriteForbidden(resolved.RealRel) {
					if resolved.RealRel == resolved.Rel {
						return fmt.Errorf("Запись запрещена: %s", resolved.Rel)
					}
					return fmt.Errorf("Запись запрещена: %s (реальный путь: %s)", resolved.Rel, resolved.RealRel)
				}
				for _, dir := range []string{tctx.DataDir, tctx.KnowledgeDir} {
					if IsInsideDir(resolved.Real, dir) {
						return fmt.Errorf("Запись запрещена (каталог данных): %s", resolved.Rel)
					}
				}
				existing, err := os.Lstat(resolved.Abs)
				if err != nil {
					return fmt.Errorf("Файл не найден: %s", rawPath)
				}
				if existing.Mode()&os.ModeSymlink != 0 {
					return fmt.Errorf("Запись в символическую ссылку запрещена: %s", resolved.Rel)
				}
				if existing.IsDir() {
					return fmt.Errorf("Это каталог: %s", resolved.Rel)
				}
				if existing.Size() > maxEditFileBytes {
					return fmt.Errorf("Файл слишком большой для edit (%d байт, максимум %d): %s", existing.Size(), int64(maxEditFileBytes), resolved.Rel)
				}
				rawBytes, err := os.ReadFile(resolved.Abs)
				if err != nil {
					return err
				}
				head := rawBytes
				if len(head) > 8192 {
					head = head[:8192]
				}
				if bytes.IndexByte(head, 0) >= 0 {
					return fmt.Errorf("Файл бинарный (содержит NUL-байты): %s", resolved.Rel)
				}
				raw := string(rawBytes)
				norm, idx := normalizeNewlines(raw)
				oldS := strings.ReplaceAll(oldString, "\r\n", "\n")
				newS := strings.ReplaceAll(newString, "\r\n", "\n")
				if oldS == "" {
					return errors.New("edit: требуется непустой old_string")
				}
				if oldS == newS {
					return errors.New("edit: old_string и new_string совпадают — нечего менять")
				}
				var positions []int
				for from := 0; from <= len(norm)-len(oldS); {
					pos := strings.Index(norm[from:], oldS)
					if pos < 0 {
						break
					}
					positions = append(positions, from+pos)
					from += pos + len(oldS)
				}
				count := len(positions)
				if count == 0 {
					return fmt.Errorf("Фрагмент не найден в %s: проверьте точный текст и отступы через self_read/workspace_read", resolved.Rel)
				}
				if count > 1 && !replaceAll {
					return fmt.Errorf("Фрагмент встречается %d раз(а) в %s: добавьте контекст для уникальности или задайте replace_all=true", count, resolved.Rel)
				}
				n := 1
				used := positions[:1]
				if replaceAll {
					n = count
					used = positions
				}
				// Байт-точная замена: конвертируются только байты заменяемых фрагментов,
				// остальной файл (включая смешанные переводы строк) остаётся как был.
				var out strings.Builder
				last := 0
				for _, pos := range used {
					rawStart := idx[pos]
					rawEnd := idx[pos+len(oldS)]
					eol := eolStyle(raw, rawStart, rawEnd)
					newText := newS
					if eol != "\n" {
						newText = strings.ReplaceAll(newS, "\n", eol)
					}
					out.WriteString(raw[last:rawStart])
					out.WriteString(newText)
					last = rawEnd
				}
				out.WriteString(raw[last:])
				outStr := out.String()
				perm := existing.Mode().Perm()
				if perm == 0 {
					perm = 0o644
				}
				// Первое касание файла за ход: rawBytes уже прочитан выше (повторного
				// чтения с диска нет), guards проверены — можно снимать снапшот ДО записи.
				recordWriteSnapshot(tctx, resolved, perm, rawBytes, true)
				if err := fsutil.WriteFileAtomic(resolved.Abs, []byte(outStr), perm); err != nil {
					return err
				}
				result = fmt.Sprintf("Изменено: %s (замен: %d, байт: %d)", resolved.Rel, n, len(outStr))
				oldText, newText, diffPath = raw, outStr, resolved.Rel
				return nil
			})
			if err != nil {
				return "", err
			}
			// Событие diff — после отпускания файлового лока (колбэк не держит path-lock).
			emitWriteDiff(tctx, "edit", diffPath, oldText, newText)
			return result, nil
		},
	}
}
