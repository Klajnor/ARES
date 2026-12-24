package builtin

import (
	"context"
	"fmt"
	"os"
	"strings"

	"ares/internal/fsutil"
	"ares/internal/skills"
	"ares/internal/tools"
)

// maxSkillContentRunes — предел текста SKILL.md в ответе тула (~64 КБ символов).
const maxSkillContentRunes = 64 * 1024

// SkillsTools возвращает skill_read.
func SkillsTools() []tools.Tool {
	return []tools.Tool{
		{
			Name:        "skill_read",
			Description: `Прочитать инструкции навыка (skills) по имени: содержимое SKILL.md и список вложенных файлов навыка (относительные пути от каталога навыка).`,
			Parameters:  []byte(`{"type":"object","properties":{"name":{"type":"string","description":"Skill name"}},"required":["name"]}`),
			Execute: func(_ context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
				name, _ := tools.StringArg(args, "name")
				settingsDir := strings.TrimSpace(tctx.SettingsDir)
				if settingsDir == "" {
					settingsDir = tctx.RootDir
				}
				workspace := strings.TrimSpace(tctx.WorkspaceDir)
				if workspace == "" {
					workspace = tctx.RootDir
				}
				list := skills.Discover(settingsDir, workspace)
				skill, ok := skills.Find(list, name)
				if !ok {
					if len(list) == 0 {
						return "", fmt.Errorf("навык %q не найден (навыки не найдены)", name)
					}
					names := make([]string, 0, len(list))
					for _, item := range list {
						names = append(names, item.Name)
					}
					return "", fmt.Errorf("навык %q не найден (доступны: %s)", name, strings.Join(names, ", "))
				}
				data, err := os.ReadFile(skill.Path)
				if err != nil {
					return "", err
				}
				content := string(data)
				if cut := fsutil.CutRunes(content, maxSkillContentRunes); cut != content {
					content = cut + "\n…"
				}
				var b strings.Builder
				fmt.Fprintf(&b, "skill: %s\npath: %s\n\n%s\n", skill.Name, skill.Path, content)
				files := skills.BundledFiles(skill, 100)
				if len(files) == 0 {
					b.WriteString("\nBundled files: (none)\n")
				} else {
					b.WriteString("\nBundled files:\n")
					for _, file := range files {
						b.WriteString("- " + file + "\n")
					}
				}
				return b.String(), nil
			},
		},
	}
}
