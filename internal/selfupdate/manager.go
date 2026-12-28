// Package selfupdate — git-обёртки для самообновления ARES и запуск процессов.
package selfupdate

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"ares/internal/fsutil"
)

// gitTimeout — таймаут одной git-команды (если у контекста нет своего дедлайна).
const gitTimeout = 60 * time.Second

// Manager выполняет git-команды в корне репозитория ARES.
type Manager struct {
	RootDir string
}

// New создаёт менеджер для rootDir.
func New(rootDir string) *Manager {
	return &Manager{RootDir: rootDir}
}

// Git запускает git с аргументами в RootDir и возвращает stdout (или stderr, если stdout пуст).
func (m *Manager) Git(ctx context.Context, args ...string) (string, error) {
	res, err := RunProcess(ctx, "git", args, m.RootDir, gitTimeout)
	if err != nil {
		detail := strings.TrimSpace(res.Stderr)
		if detail == "" {
			detail = strings.TrimSpace(res.Stdout)
		}
		if detail == "" {
			detail = err.Error()
		}
		name := "git"
		if len(args) > 0 {
			name = "git " + args[0]
		}
		return "", fmt.Errorf("%s: %s", name, detail)
	}
	if res.Stdout != "" {
		return res.Stdout, nil
	}
	return res.Stderr, nil
}

func samePath(a, b string) bool {
	return fsutil.SamePath(a, b)
}

// IsRepo сообщает, что RootDir — корень git-репозитория.
func (m *Manager) IsRepo(ctx context.Context) bool {
	if m.RootDir == "" {
		return false
	}
	if _, err := os.Stat(m.RootDir); err != nil {
		return false
	}
	inside, err := m.Git(ctx, "rev-parse", "--is-inside-work-tree")
	if err != nil || strings.TrimSpace(inside) != "true" {
		return false
	}
	top, err := m.Git(ctx, "rev-parse", "--show-toplevel")
	if err != nil {
		return false
	}
	return samePath(strings.TrimSpace(top), m.RootDir)
}

// EnsureRepo возвращает ошибку, если RootDir не является корнем git-репозитория.
func (m *Manager) EnsureRepo(ctx context.Context) error {
	if !m.IsRepo(ctx) {
		return fmt.Errorf("каталог %s не является корнем git-репозитория", m.RootDir)
	}
	return nil
}

// Status возвращает git status --short.
func (m *Manager) Status(ctx context.Context) (string, error) {
	if err := m.EnsureRepo(ctx); err != nil {
		return "", err
	}
	out, err := m.Git(ctx, "status", "--short")
	if err != nil {
		return "", err
	}
	if trimmed := strings.TrimRight(out, "\r\n"); trimmed != "" {
		return trimmed, nil
	}
	return "Рабочее дерево чистое", nil
}

// Diff возвращает git diff HEAD; для репозитория без коммитов (unborn HEAD) — git diff --cached.
func (m *Manager) Diff(ctx context.Context) (string, error) {
	if err := m.EnsureRepo(ctx); err != nil {
		return "", err
	}
	if out, err := m.Git(ctx, "diff", "HEAD"); err == nil {
		return strings.TrimRight(out, "\r\n"), nil
	}
	if out, err := m.Git(ctx, "diff", "--cached"); err == nil {
		return strings.TrimRight(out, "\r\n"), nil
	}
	return "", nil
}

// Log возвращает последние limit коммитов (git log --oneline).
func (m *Manager) Log(ctx context.Context, limit int) (string, error) {
	if err := m.EnsureRepo(ctx); err != nil {
		return "", err
	}
	if limit < 1 {
		limit = 1
	}
	out, err := m.Git(ctx, "log", "--oneline", "-n", fmt.Sprintf("%d", limit))
	if err != nil {
		return "Коммитов ещё нет", nil
	}
	trimmed := strings.TrimRight(out, "\r\n")
	if trimmed == "" {
		return "Коммитов ещё нет", nil
	}
	return trimmed, nil
}

// Commit выполняет git add -A + git commit -m message.
func (m *Manager) Commit(ctx context.Context, message string) (string, error) {
	if err := m.EnsureRepo(ctx); err != nil {
		return "", err
	}
	msg := strings.TrimSpace(message)
	if msg == "" {
		return "", fmt.Errorf("self_commit: требуется непустое сообщение коммита")
	}
	// Detached HEAD не блокируем: запрещены только явные main/master.
	if branch, branchErr := m.CurrentBranch(ctx); branchErr == nil && (branch == "main" || branch == "master") {
		return "", fmt.Errorf("self_commit: прямой коммит в %q запрещён; создайте ветку через self_branch (evolution/<name>)", branch)
	}
	status, err := m.Git(ctx, "status", "--porcelain")
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(status) == "" {
		return "Нечего коммитить: рабочее дерево чистое", nil
	}
	if _, err := m.Git(ctx, "add", "-A"); err != nil {
		return "", err
	}
	out, err := m.Git(ctx, "commit", "-m", msg)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// Reset откатывает незакоммиченные изменения к HEAD (git reset --hard HEAD + git clean -fd).
// Игнорируемые файлы не трогаются.
func (m *Manager) Reset(ctx context.Context) (string, error) {
	if err := m.EnsureRepo(ctx); err != nil {
		return "", err
	}
	// Detached HEAD не блокируем: запрещены только явные main/master.
	if branch, branchErr := m.CurrentBranch(ctx); branchErr == nil && (branch == "main" || branch == "master") {
		return "", fmt.Errorf("self_reset: откат в %q запрещён (main/master); переключитесь на ветку evolution/<name>", branch)
	}
	out1, err := m.Git(ctx, "reset", "--hard", "HEAD")
	if err != nil {
		return "", err
	}
	out2, err := m.Git(ctx, "clean", "-fd")
	if err != nil {
		return "", err
	}
	parts := []string{}
	if s := strings.TrimSpace(out1); s != "" {
		parts = append(parts, s)
	}
	if s := strings.TrimSpace(out2); s != "" {
		parts = append(parts, s)
	}
	if len(parts) == 0 {
		return "Откат выполнен", nil
	}
	return strings.Join(parts, "\n"), nil
}
