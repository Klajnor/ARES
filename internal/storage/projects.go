package storage

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"

	"ares/internal/fsutil"
	"ares/internal/i18n"
)

var projectNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// Project — зарегистрированный проект (набор папок с исходниками).
type Project struct {
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Paths       []string `json:"paths"`
	VCS         string   `json:"vcs,omitempty"` // git | svn | unknown
	CreatedAt   string   `json:"created_at"`
	UpdatedAt   string   `json:"updated_at"`
}

// ValidateProjectName проверяет имя проекта (id-слаг: a-z, 0-9, -, _).
func storageErr(key string, args ...any) error {
	return errors.New(i18n.T(i18n.Lang(), key, args...))
}

func ValidateProjectName(name string) error {
	if !projectNameRe.MatchString(name) {
		return storageErr("storage.project.badName", name)
	}
	return nil
}

func normalizeProjectPath(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", storageErr("storage.project.pathEmpty")
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		return "", storageErr("storage.project.pathAbs", raw, err)
	}
	abs = filepath.Clean(abs)
	info, err := os.Stat(abs)
	if err != nil {
		return "", storageErr("storage.project.pathMissing", abs, err)
	}
	if !info.IsDir() {
		return "", storageErr("storage.project.pathNotDir", abs)
	}
	return abs, nil
}

func detectVCS(paths []string) string {
	hasGit, hasSVN := false, false
	for _, path := range paths {
		if info, err := os.Stat(filepath.Join(path, ".git")); err == nil {
			_ = info
			hasGit = true
		}
		if info, err := os.Stat(filepath.Join(path, ".svn")); err == nil {
			_ = info
			hasSVN = true
		}
	}
	switch {
	case hasGit:
		return "git"
	case hasSVN:
		return "svn"
	default:
		return "unknown"
	}
}

func (s *Store) projectsFile() string {
	return filepath.Join(s.dataDir, "projects.json")
}

func (s *Store) loadProjectsLocked() ([]Project, error) {
	data, err := os.ReadFile(s.projectsFile())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil, nil
	}
	var projects []Project
	if err := json.Unmarshal(data, &projects); err != nil {
		return nil, storageErr("storage.project.corrupted", err)
	}
	return projects, nil
}

func (s *Store) saveProjectsLocked(projects []Project) error {
	if err := os.MkdirAll(s.dataDir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(projects, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(s.projectsFile(), append(data, '\n'), 0o644)
}

// ListProjects возвращает проекты, отсортированные по имени.
func (s *Store) ListProjects() ([]Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	projects, err := s.loadProjectsLocked()
	if err != nil {
		return nil, err
	}
	sort.SliceStable(projects, func(i, j int) bool { return projects[i].Name < projects[j].Name })
	if projects == nil {
		projects = []Project{}
	}
	return projects, nil
}

// GetProject возвращает проект по имени или nil.
func (s *Store) GetProject(name string) (*Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.getProjectLocked(name)
}

func (s *Store) getProjectLocked(name string) (*Project, error) {
	projects, err := s.loadProjectsLocked()
	if err != nil {
		return nil, err
	}
	for i := range projects {
		if projects[i].Name == name {
			p := projects[i]
			return &p, nil
		}
	}
	return nil, nil
}

func sameProjectPath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// AddProject добавляет проект: имя-слаг (уникальное), 1+ существующих папок (абсолютные, нормализованные).
func (s *Store) AddProject(project Project) (Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	name := strings.TrimSpace(project.Name)
	if err := ValidateProjectName(name); err != nil {
		return Project{}, err
	}
	if len(project.Paths) == 0 {
		return Project{}, storageErr("storage.project.pathsRequired")
	}
	paths := make([]string, 0, len(project.Paths))
	for _, raw := range project.Paths {
		abs, err := normalizeProjectPath(raw)
		if err != nil {
			return Project{}, err
		}
		duplicate := false
		for _, existing := range paths {
			if sameProjectPath(existing, abs) {
				duplicate = true
				break
			}
		}
		if !duplicate {
			paths = append(paths, abs)
		}
	}
	projects, err := s.loadProjectsLocked()
	if err != nil {
		return Project{}, err
	}
	for _, existing := range projects {
		if existing.Name == name {
			return Project{}, storageErr("storage.project.exists", name)
		}
	}
	now := nowStamp()
	vcs := strings.ToLower(strings.TrimSpace(project.VCS))
	if vcs == "" {
		vcs = detectVCS(paths)
	}
	created := Project{
		Name:        name,
		Description: strings.TrimSpace(project.Description),
		Paths:       paths,
		VCS:         vcs,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	projects = append(projects, created)
	sort.SliceStable(projects, func(i, j int) bool { return projects[i].Name < projects[j].Name })
	if err := s.saveProjectsLocked(projects); err != nil {
		return Project{}, err
	}
	return created, nil
}

// RemoveProject удаляет проект по имени. Задачи, ссылающиеся на него, не меняются (имя просто исчезает из реестра).
func (s *Store) RemoveProject(name string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	projects, err := s.loadProjectsLocked()
	if err != nil {
		return false, err
	}
	kept := make([]Project, 0, len(projects))
	removed := false
	for _, p := range projects {
		if p.Name == name {
			removed = true
			continue
		}
		kept = append(kept, p)
	}
	if !removed {
		return false, nil
	}
	if err := s.saveProjectsLocked(kept); err != nil {
		return false, err
	}
	return true, nil
}

// projectsExistLocked проверяет, что все имена проектов есть в реестре; возвращает список отсутствующих.
func (s *Store) projectsExistLocked(names []string) ([]string, error) {
	projects, err := s.loadProjectsLocked()
	if err != nil {
		return nil, err
	}
	known := make(map[string]bool, len(projects))
	for _, p := range projects {
		known[p.Name] = true
	}
	missing := []string{}
	for _, name := range names {
		if !known[name] {
			missing = append(missing, name)
		}
	}
	return missing, nil
}
