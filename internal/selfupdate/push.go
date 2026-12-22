package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ares/internal/buildinfo"
	"ares/internal/security"
)

const pushTimeout = 120 * time.Second

// ResolvePushTarget превращает target self_push в remote для git push:
// "distribution" → репозиторий, из которого собран ARES (buildinfo/ARES_GITHUB_REPO → origin);
// "origin" → remote origin;
// "owner/repo" → https://github.com/owner/repo.git;
// полный git URL / file:// / существующий локальный путь → как есть.
func ResolvePushTarget(ctx context.Context, rootDir, target string) (string, error) {
	t := strings.TrimSpace(target)
	if t == "" {
		return "", errors.New(`self_push: требуется target ("distribution", "origin", "owner/repo", git URL или локальный путь)`)
	}
	switch t {
	case "origin":
		return "origin", nil
	case "distribution":
		info := buildinfo.Resolve(ctx, rootDir)
		if strings.TrimSpace(info.Distribution) == "" {
			return "", errors.New("self_push: не удалось определить репозиторий дистрибутива (buildinfo.Repository, ARES_GITHUB_REPO, remote origin); укажите target явно")
		}
		return buildinfo.GitHubURL(info.Distribution), nil
	}
	lower := strings.ToLower(t)
	if strings.HasPrefix(lower, "file://") || strings.Contains(lower, "://") || strings.HasPrefix(lower, "git@") {
		if strings.ContainsAny(t, " \t\r\n") {
			return "", fmt.Errorf("self_push: некорректный target %q", security.MaskURL(t))
		}
		if strings.Contains(lower, "://") {
			if u, err := url.Parse(t); err != nil || u.Scheme == "" {
				return "", fmt.Errorf("self_push: некорректный URL %q", security.MaskURL(t))
			}
		}
		return t, nil
	}
	// локальный путь: абсолютный или существующий относительно rootDir
	path := t
	if !filepath.IsAbs(path) {
		if abs, err := filepath.Abs(filepath.Join(rootDir, path)); err == nil {
			path = abs
		}
	}
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		return path, nil
	}
	if normalized := buildinfo.NormalizeGitHubRepo(t); normalized != "" {
		return "https://github.com/" + normalized + ".git", nil
	}
	return "", fmt.Errorf("self_push: неизвестный target %q (ожидается distribution, origin, owner/repo, git URL или существующий локальный путь)", security.MaskURL(t))
}

func pushErrorHint(text string) string {
	lower := strings.ToLower(text)
	for _, marker := range []string{"authentication failed", "could not read username", "could not read password", "permission denied", "access denied", "unauthorized", " 401", " 403"} {
		if strings.Contains(lower, marker) {
			return "\nПохоже на ошибку аутентификации: проверьте git credential manager или SSH-ключ."
		}
	}
	for _, marker := range []string{"non-fast-forward", "fetch first", "rejected"} {
		if strings.Contains(lower, marker) {
			return "\nУдалённая ветка ушла вперёд или отклонила обновление: подтяните изменения (git pull); force-push запрещён."
		}
	}
	for _, marker := range []string{"could not resolve host", "connection refused", "connection timed out", "timed out", "unable to access", "network is unreachable", "failed to connect"} {
		if strings.Contains(lower, marker) {
			return "\nПохоже на ошибку сети: проверьте подключение и доступность remote."
		}
	}
	return ""
}

// Push пушит ветку (по умолчанию текущую) в target без force и без интерактивного ввода.
// Требует чистого рабочего дерева. Если задан branch, пушится именно эта локальная ветка.
func Push(ctx context.Context, rootDir, target, branch string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	m := New(rootDir)
	if err := m.EnsureRepo(ctx); err != nil {
		return "", err
	}
	remote, err := ResolvePushTarget(ctx, rootDir, target)
	if err != nil {
		return "", err
	}
	clean, err := m.IsClean(ctx)
	if err != nil {
		return "", err
	}
	if !clean {
		return "", errors.New("self_push: рабочее дерево грязное — сначала self_commit (или self_reset)")
	}
	branch = strings.TrimSpace(branch)
	if branch == "" {
		branch, err = m.CurrentBranch(ctx)
		if err != nil {
			return "", fmt.Errorf("self_push: %w", err)
		}
	}
	if err := ValidateBranchName(branch); err != nil {
		return "", fmt.Errorf("self_push: %w", err)
	}
	if !m.BranchExists(ctx, branch) {
		return "", fmt.Errorf("self_push: ветка %q не найдена", branch)
	}

	res, runErr := RunProcessEnv(ctx, "git", []string{"push", remote, branch}, rootDir, pushTimeout, []string{"GIT_TERMINAL_PROMPT=0"})
	rawOutput := strings.TrimSpace(res.Stdout + res.Stderr)
	output := security.Redact(security.MaskURLs(rawOutput))
	maskedRemote := security.MaskURL(remote)
	if runErr != nil {
		detail := output
		if detail == "" {
			detail = security.Redact(security.MaskURLs(runErr.Error()))
		}
		return "", fmt.Errorf("self_push: не удалось запушить ветку %s в %s: %s%s", branch, maskedRemote, detail, pushErrorHint(rawOutput+" "+runErr.Error()))
	}
	msg := fmt.Sprintf("Запушено: %s → %s", branch, maskedRemote)
	if output != "" {
		msg += "\n" + output
	}
	return msg, nil
}
