package builtin

import (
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

// workspaceDir возвращает рабочую папку задания по умолчанию (ToolContext.WorkspaceDir),
// иначе первый WorkspaceDirs, иначе корень ARES.
func workspaceDir(tctx tools.ToolContext) string {
	if strings.TrimSpace(tctx.WorkspaceDir) != "" {
		return tctx.WorkspaceDir
	}
	for _, raw := range tctx.WorkspaceDirs {
		if strings.TrimSpace(raw) != "" {
			return raw
		}
	}
	return tctx.RootDir
}

// workspaceAllowedRoots возвращает разрешённые рабочие корни: WorkspaceDirs, иначе []string{WorkspaceDir},
// иначе RootDir (без пустых и дублей).
func workspaceAllowedRoots(tctx tools.ToolContext) []string {
	roots := make([]string, 0, len(tctx.WorkspaceDirs)+1)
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
	for _, root := range tctx.WorkspaceDirs {
		add(root)
	}
	if len(roots) == 0 {
		add(workspaceDir(tctx))
	}
	return roots
}

// resolveWorkspacePath разрешает путь внутри любого разрешённого workspace-корня:
// относительные пути — от корня по умолчанию (workspaceDir), абсолютные — из любого корня.
func resolveWorkspacePath(tctx tools.ToolContext, rawPath string) (ResolvedPath, error) {
	defaultRoot := workspaceDir(tctx)
	resolved, err := ResolveInsideRoot(defaultRoot, rawPath)
	if err == nil {
		return resolved, nil
	}
	if strings.TrimSpace(rawPath) == "" || !filepath.IsAbs(rawPath) {
		return ResolvedPath{}, err
	}
	for _, root := range workspaceAllowedRoots(tctx) {
		if root == defaultRoot {
			continue
		}
		if candidate, rootErr := ResolveInsideRoot(root, rawPath); rootErr == nil {
			return candidate, nil
		}
	}
	return ResolvedPath{}, err
}

// isWorkspaceWriteForbidden: в workspace запрещена запись в .git (любой сегмент) и .env* (любое имя,
// начинающееся с .env). Каталоги данных проверяются отдельно по реальному пути (dataDir/knowledgeDir).
func isWorkspaceWriteForbidden(rel string) bool {
	parts := strings.FieldsFunc(rel, func(r rune) bool { return r == '/' || r == '\\' })
	if len(parts) == 0 {
		return true
	}
	for i := range parts {
		parts[i] = strings.ToLower(parts[i])
	}
	for _, part := range parts {
		if part == ".git" {
			return true
		}
	}
	return strings.HasPrefix(parts[len(parts)-1], ".env")
}

// IsWorkspaceWriteForbidden — экспортированная обёртка для согласования правил
// write-forbidden с откатом (те же пути, что запрещает workspace_write).
func IsWorkspaceWriteForbidden(rel string) bool { return isWorkspaceWriteForbidden(rel) }

// WorkspaceTools возвращает инструменты для папки задания: workspace_list/workspace_read/workspace_write.
// Все пути — только внутри разрешённых workspace-корней (WorkspaceDirs, иначе WorkspaceDir; лексически и по реальному пути: symlink/junction наружу запрещены).
func WorkspaceTools() []tools.Tool {
	return []tools.Tool{
		{
			Name:        "workspace_list",
			Description: `Показать содержимое каталога внутри workspace (рабочей папки задания; каталоги с "/"). Относительный путь — от workspace по умолчанию; абсолютный путь внутри любого разрешённого workspace-корня сессии тоже принимается.`,
			Parameters:  []byte(`{"type":"object","properties":{"path":{"type":"string","description":"Путь относительно workspace по умолчанию (по умолчанию \".\") или абсолютный путь внутри любого разрешённого workspace-корня сессии"}}}`),
			Execute: func(_ context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
				rel := "."
				if v, ok := tools.StringArg(args, "path"); ok && strings.TrimSpace(v) != "" {
					rel = v
				}
				resolved, err := resolveWorkspacePath(tctx, rel)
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
			Name:        "workspace_read",
			Description: `Прочитать файл внутри workspace (с нумерацией строк). Возвращает до 1000 строк / 30 000 символов за вызов; для продолжения передайте start_line; бинарные файлы (NUL-байты) отклоняются. Относительный путь — от workspace по умолчанию; абсолютный путь внутри любого разрешённого workspace-корня сессии тоже принимается.`,
			Parameters:  []byte(`{"type":"object","properties":{"path":{"type":"string","description":"Путь относительно workspace по умолчанию или абсолютный путь внутри любого разрешённого workspace-корня сессии"},"start_line":{"type":"integer","description":"Первая строка (с 1)"},"end_line":{"type":"integer","description":"Последняя строка (включительно)"}},"required":["path"]}`),
			Execute: func(ctx context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
				relPath, _ := tools.StringArg(args, "path")
				resolved, err := resolveWorkspacePath(tctx, relPath)
				if err != nil {
					return "", err
				}
				return readFileTool(ctx, resolved, args)
			},
		},
		{
			Name:        "workspace_write",
			Description: `Записать файл внутри workspace (создаёт каталоги, атомарно tmp+rename). Относительный путь — от workspace по умолчанию; абсолютный путь внутри любого разрешённого workspace-корня сессии тоже принимается. Запрещено: .git, .env*, фактические dataDir/knowledgeDir, symlink-цели, выход за пределы разрешённых workspace-корней.`,
			Parameters:  []byte(`{"type":"object","properties":{"path":{"type":"string","description":"Путь относительно workspace по умолчанию или абсолютный путь внутри любого разрешённого workspace-корня сессии"},"content":{"type":"string","description":"Полное новое содержимое файла"}},"required":["path","content"]}`),
			Execute: func(_ context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
				relPath, _ := tools.StringArg(args, "path")
				resolved, err := resolveWorkspacePath(tctx, relPath)
				if err != nil {
					return "", err
				}
				if resolved.Rel == "" {
					return "", errors.New("Нельзя записать в корень workspace")
				}
				if isWorkspaceWriteForbidden(resolved.Rel) {
					return "", fmt.Errorf("Запись запрещена: %s", resolved.Rel)
				}
				if isWorkspaceWriteForbidden(resolved.RealRel) {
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
					return "", errors.New("workspace_write: требуется content (строка)")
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
					emitWriteDiff(tctx, "workspace_write", diffPath, oldText, content)
				}
				return result, nil
			},
		},
	}
}
