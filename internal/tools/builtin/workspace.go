package builtin

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"ares/internal/fsutil"
	"ares/internal/tools"
)

// workspaceDir возвращает рабочую папку задания (ToolContext.WorkspaceDir), иначе корень ARES.
func workspaceDir(tctx tools.ToolContext) string {
	if strings.TrimSpace(tctx.WorkspaceDir) != "" {
		return tctx.WorkspaceDir
	}
	return tctx.RootDir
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

// WorkspaceTools возвращает инструменты для папки задания: workspace_list/workspace_read/workspace_write.
// Все пути — только внутри workspace (лексически и по реальному пути: symlink/junction наружу запрещены).
func WorkspaceTools() []tools.Tool {
	return []tools.Tool{
		{
			Name:        "workspace_list",
			Description: `Показать содержимое каталога внутри workspace (рабочей папки задания; каталоги с "/").`,
			Parameters:  []byte(`{"type":"object","properties":{"path":{"type":"string","description":"Путь относительно workspace (по умолчанию \".\")"}}}`),
			Execute: func(_ context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
				rel := "."
				if v, ok := tools.StringArg(args, "path"); ok && strings.TrimSpace(v) != "" {
					rel = v
				}
				resolved, err := ResolveInsideRoot(workspaceDir(tctx), rel)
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
			Description: `Прочитать файл внутри workspace (с нумерацией строк). Можно указать диапазон строк.`,
			Parameters:  []byte(`{"type":"object","properties":{"path":{"type":"string","description":"Путь относительно workspace"},"start_line":{"type":"integer","description":"Первая строка (с 1)"},"end_line":{"type":"integer","description":"Последняя строка (включительно)"}},"required":["path"]}`),
			Execute: func(_ context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
				relPath, _ := tools.StringArg(args, "path")
				resolved, err := ResolveInsideRoot(workspaceDir(tctx), relPath)
				if err != nil {
					return "", err
				}
				return readFileTool(resolved, args)
			},
		},
		{
			Name:        "workspace_write",
			Description: `Записать файл внутри workspace (создаёт каталоги, атомарно tmp+rename). Запрещено: .git, .env*, фактические dataDir/knowledgeDir, symlink-цели, выход за пределы workspace.`,
			Parameters:  []byte(`{"type":"object","properties":{"path":{"type":"string","description":"Путь относительно workspace"},"content":{"type":"string","description":"Полное новое содержимое файла"}},"required":["path","content"]}`),
			Execute: func(_ context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
				relPath, _ := tools.StringArg(args, "path")
				resolved, err := ResolveInsideRoot(workspaceDir(tctx), relPath)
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
				if existing, err := os.Lstat(resolved.Abs); err == nil {
					if existing.Mode()&os.ModeSymlink != 0 {
						return "", fmt.Errorf("Запись в символическую ссылку запрещена: %s", resolved.Rel)
					}
					if existing.IsDir() {
						return "", fmt.Errorf("Это каталог: %s", resolved.Rel)
					}
				}
				if err := os.MkdirAll(filepath.Dir(resolved.Abs), 0o755); err != nil {
					return "", err
				}
				if err := fsutil.WriteFileAtomic(resolved.Abs, []byte(content), 0o644); err != nil {
					return "", err
				}
				return fmt.Sprintf("Записано: %s (%d байт)", resolved.Rel, len(content)), nil
			},
		},
	}
}
