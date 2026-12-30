// Package skills — обнаружение и чтение навыков (SKILL.md) в стиле Pi / Agent Skills.
// Только стандартная библиотека: пакет не зависит от остальных внутренних пакетов ARES.
package skills

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	// FileName — имя файла описания навыка в его каталоге.
	FileName = "SKILL.md"
	// SourceUser — навык из каталога настроек пользователя.
	SourceUser = "user"
	// SourcePlugin — навык из каталога плагина (<settingsDir>/plugins/<id>/skills).
	SourcePlugin = "plugin"
	// SourceProject — навык из workspace проекта.
	SourceProject = "project"

	maxDepth        = 6
	maxBundledFiles = 100
)

// Skill — найденный навык.
type Skill struct {
	Name        string
	Description string
	// Dir — каталог навыка (относительные пути вложенных файлов считаются от него).
	Dir string
	// Path — путь к SKILL.md.
	Path string
	// Source — "user" | "project".
	Source string
}

// Discover находит навыки: пользовательские в <settingsDir>/skills, плагинные в
// <settingsDir>/plugins/<id>/skills и проектные в <workspaceDir>/.ares/skills и
// <workspaceDir>/.agents/skills (рекурсивно, без symlink). Приоритет по имени:
// user → plugin → project (позже перекрывает). Результат отсортирован по имени.
func Discover(settingsDir, workspaceDir string) []Skill {
	byName := map[string]Skill{}
	order := []string{}
	add := func(skill Skill) {
		key := strings.ToLower(skill.Name)
		if _, exists := byName[key]; !exists {
			order = append(order, key)
		}
		byName[key] = skill
	}
	if strings.TrimSpace(settingsDir) != "" {
		discoverRoot(filepath.Join(settingsDir, "skills"), SourceUser, add)
		discoverPluginSkills(settingsDir, add)
	}
	if strings.TrimSpace(workspaceDir) != "" {
		// Промежуточный компонент (.ares/.agents) тоже не должен быть symlink/junction.
		if !isLink(filepath.Join(workspaceDir, ".ares")) {
			discoverRoot(filepath.Join(workspaceDir, ".ares", "skills"), SourceProject, add)
		}
		if !isLink(filepath.Join(workspaceDir, ".agents")) {
			discoverRoot(filepath.Join(workspaceDir, ".agents", "skills"), SourceProject, add)
		}
	}
	out := make([]Skill, 0, len(order))
	for _, key := range order {
		out = append(out, byName[key])
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		if a != b {
			return a < b
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// Find ищет навык по имени без учёта регистра.
func Find(list []Skill, name string) (Skill, bool) {
	want := strings.ToLower(strings.TrimSpace(name))
	if want == "" {
		return Skill{}, false
	}
	for _, skill := range list {
		if strings.ToLower(skill.Name) == want {
			return skill, true
		}
	}
	return Skill{}, false
}

// BundledFiles возвращает относительные пути (через слэш) файлов каталога навыка,
// кроме SKILL.md, отсортированные и ограниченные limit (по умолчанию и максимум — 100).
func BundledFiles(skill Skill, limit int) []string {
	if limit <= 0 || limit > maxBundledFiles {
		limit = maxBundledFiles
	}
	files := []string{}
	if isLink(skill.Dir) {
		return files
	}
	var walk func(dir, prefix string)
	walk = func(dir, prefix string) {
		if len(files) >= limit {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, entry := range entries {
			if len(files) >= limit {
				return
			}
			name := entry.Name()
			rel := name
			if prefix != "" {
				rel = prefix + "/" + name
			}
			full := filepath.Join(dir, name)
			if isLink(full) {
				continue
			}
			info, err := os.Lstat(full)
			if err != nil {
				continue
			}
			if info.IsDir() {
				if name == ".git" || name == "node_modules" {
					continue
				}
				walk(full, rel)
				continue
			}
			if rel == FileName {
				continue
			}
			files = append(files, rel)
		}
	}
	walk(skill.Dir, "")
	sort.Strings(files)
	if len(files) > limit {
		files = files[:limit]
	}
	return files
}

// isLink — symlink или Windows junction; Lstat не всегда выставляет ModeSymlink для junction,
// а os.Readlink читает его (как в internal/sdk/extract.go).
func isLink(path string) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return true
	}
	if _, err := os.Readlink(path); err == nil {
		return true
	}
	return false
}

func discoverRoot(root, source string, add func(Skill)) {
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || isLink(root) {
		return
	}
	walkDirs(root, 0, source, add)
}

// discoverPluginSkills сканирует навыки плагинов: <settingsDir>/plugins/<plugin-dir>/skills/**/SKILL.md.
// Каталог plugins, каждый каталог плагина и его skills не должны быть symlink/junction;
// обход и правила SKILL.md — как у пользовательских навыков (SourcePlugin).
func discoverPluginSkills(settingsDir string, add func(Skill)) {
	pluginsRoot := filepath.Join(settingsDir, "plugins")
	if isLink(pluginsRoot) {
		return
	}
	if info, err := os.Lstat(pluginsRoot); err != nil || !info.IsDir() {
		return
	}
	entries, err := os.ReadDir(pluginsRoot)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if name == ".git" || name == "node_modules" {
			continue
		}
		pluginDir := filepath.Join(pluginsRoot, name)
		if isLink(pluginDir) {
			continue
		}
		if info, err := os.Lstat(pluginDir); err != nil || !info.IsDir() {
			continue
		}
		skillsDir := filepath.Join(pluginDir, "skills")
		if isLink(skillsDir) {
			continue
		}
		discoverRoot(skillsDir, SourcePlugin, add)
	}
}

func walkDirs(dir string, depth int, source string, add func(Skill)) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if name == ".git" || name == "node_modules" {
			continue
		}
		child := filepath.Join(dir, name)
		if isLink(child) {
			continue
		}
		info, err := os.Lstat(child)
		if err != nil || !info.IsDir() {
			continue
		}
		skillPath := filepath.Join(child, FileName)
		if info, err := os.Lstat(skillPath); err == nil && info.Mode().IsRegular() && !isLink(skillPath) {
			if skill, ok := loadSkill(child, skillPath, source); ok {
				add(skill)
				continue
			}
		}
		if depth+1 < maxDepth {
			walkDirs(child, depth+1, source, add)
		}
	}
}

func loadSkill(dir, path, source string) (Skill, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Skill{}, false
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	name, description := parseFrontmatter(text)
	dirName := filepath.Base(dir)
	name = strings.TrimSpace(name)
	if name == "" {
		name = dirName
	}
	if name == "" {
		return Skill{}, false
	}
	return Skill{
		Name:        name,
		Description: strings.TrimSpace(description),
		Dir:         dir,
		Path:        path,
		Source:      source,
	}, true
}

// parseFrontmatter разбирает минимальный frontmatter между строками "---":
// берёт только name и description, остальные ключи игнорирует.
// Если description не задан — первая непустая не-заголовочная строка тела.
func parseFrontmatter(text string) (string, string) {
	lines := strings.Split(text, "\n")
	name, description := "", ""
	bodyStart := 0
	if len(lines) > 0 && strings.TrimSpace(lines[0]) == "---" {
		for i := 1; i < len(lines); i++ {
			if strings.TrimSpace(lines[i]) == "---" {
				for _, line := range lines[1:i] {
					key, value, ok := strings.Cut(line, ":")
					if !ok {
						continue
					}
					switch strings.ToLower(strings.TrimSpace(key)) {
					case "name":
						if name == "" {
							name = stripQuotes(value)
						}
					case "description":
						if description == "" {
							description = stripQuotes(value)
						}
					}
				}
				bodyStart = i + 1
				break
			}
		}
	}
	if strings.TrimSpace(description) == "" {
		for _, line := range lines[bodyStart:] {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" || trimmed == "---" || strings.HasPrefix(trimmed, "#") {
				continue
			}
			description = trimmed
			break
		}
	}
	return name, description
}

func stripQuotes(value string) string {
	v := strings.TrimSpace(value)
	if len(v) >= 2 {
		first, last := v[0], v[len(v)-1]
		if (first == '"' && last == '"') || (first == '\'' && last == '\'') {
			return strings.TrimSpace(v[1 : len(v)-1])
		}
	}
	return v
}
