package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var branchNameRe = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)

// ValidateBranchName проверяет имя ветки: [A-Za-z0-9._/-], без "..", пробелов и опасных конструкций.
func ValidateBranchName(name string) error {
	if name == "" {
		return errors.New("имя ветки пустое")
	}
	if len(name) > 200 {
		return fmt.Errorf("имя ветки слишком длинное (%d симв.)", len(name))
	}
	if !branchNameRe.MatchString(name) {
		return fmt.Errorf("некорректное имя ветки %q: допустимы [A-Za-z0-9._/-]", name)
	}
	if strings.Contains(name, "..") || strings.Contains(name, "//") ||
		strings.HasPrefix(name, "/") || strings.HasSuffix(name, "/") ||
		strings.HasPrefix(name, "-") || strings.HasPrefix(name, ".") ||
		strings.HasSuffix(name, ".") || strings.HasPrefix(name, "refs/") || name == "@" {
		return fmt.Errorf("некорректное имя ветки %q", name)
	}
	for _, segment := range strings.Split(name, "/") {
		if segment == "" || segment == "." || segment == ".." || strings.HasPrefix(segment, ".") || strings.HasSuffix(segment, ".lock") || strings.HasSuffix(segment, ".") {
			return fmt.Errorf("некорректное имя ветки %q", name)
		}
	}
	return nil
}

// CurrentBranch возвращает текущую ветку (в т.ч. на ещё не закоммиченной ветке); detached HEAD — ошибка.
func (m *Manager) CurrentBranch(ctx context.Context) (string, error) {
	if err := m.EnsureRepo(ctx); err != nil {
		return "", err
	}
	if out, err := m.Git(ctx, "symbolic-ref", "--short", "HEAD"); err == nil {
		if branch := strings.TrimSpace(out); branch != "" {
			return branch, nil
		}
	}
	out, err := m.Git(ctx, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return "", err
	}
	branch := strings.TrimSpace(out)
	if branch == "" || branch == "HEAD" {
		return "", errors.New("текущая ветка не определена (detached HEAD)")
	}
	return branch, nil
}

// BranchExists сообщает, есть ли локальная ветка name.
func (m *Manager) BranchExists(ctx context.Context, name string) bool {
	if ValidateBranchName(name) != nil {
		return false
	}
	_, err := m.Git(ctx, "rev-parse", "--verify", "--quiet", "refs/heads/"+name)
	return err == nil
}

// DefaultBranch возвращает главную ветку: main, если существует, иначе master.
func (m *Manager) DefaultBranch(ctx context.Context) (string, error) {
	if err := m.EnsureRepo(ctx); err != nil {
		return "", err
	}
	for _, name := range []string{"main", "master"} {
		if m.BranchExists(ctx, name) {
			return name, nil
		}
	}
	return "", errors.New("не удалось определить главную ветку: в репозитории нет ни main, ни master")
}

// IsClean сообщает, что рабочее дерево чистое (git status --porcelain пуст).
func (m *Manager) IsClean(ctx context.Context) (bool, error) {
	if err := m.EnsureRepo(ctx); err != nil {
		return false, err
	}
	out, err := m.Git(ctx, "status", "--porcelain")
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(out) == "", nil
}

// ListBranches возвращает локальные ветки (текущая помечена "*").
func (m *Manager) ListBranches(ctx context.Context) (string, error) {
	if err := m.EnsureRepo(ctx); err != nil {
		return "", err
	}
	out, err := m.Git(ctx, "branch", "--format=%(HEAD) %(refname:short)")
	if err != nil {
		return "", err
	}
	trimmed := strings.TrimRight(out, "\r\n")
	if strings.TrimSpace(trimmed) == "" {
		return "(веток нет)", nil
	}
	return trimmed, nil
}

// CreateBranch создаёт ветку и переключается на неё.
func (m *Manager) CreateBranch(ctx context.Context, name string) error {
	if err := m.EnsureRepo(ctx); err != nil {
		return err
	}
	if err := ValidateBranchName(name); err != nil {
		return err
	}
	if m.BranchExists(ctx, name) {
		return fmt.Errorf("ветка %q уже существует", name)
	}
	_, err := m.Git(ctx, "checkout", "-b", name)
	return err
}

// SwitchBranch переключается на существующую ветку; рабочее дерево должно быть чистым.
func (m *Manager) SwitchBranch(ctx context.Context, name string) error {
	if err := m.EnsureRepo(ctx); err != nil {
		return err
	}
	if err := ValidateBranchName(name); err != nil {
		return err
	}
	clean, err := m.IsClean(ctx)
	if err != nil {
		return err
	}
	if !clean {
		return errors.New("рабочее дерево грязное: закоммитьте или откатите изменения перед переключением ветки")
	}
	if !m.BranchExists(ctx, name) {
		return fmt.Errorf("ветка %q не найдена", name)
	}
	_, err = m.Git(ctx, "checkout", name)
	return err
}
