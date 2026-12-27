package builtin

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"ares/internal/buildinfo"
	"ares/internal/selfupdate"
	"ares/internal/tools"
)

// freshGitCtx — контекст для откатных git-операций, независимый от отмены ctx хода.
func freshGitCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 30*time.Second)
}

func selfBranchTool() tools.Tool {
	return tools.Tool{
		Name:          "self_branch",
		ExecutionMode: "sequential",
		Description:   `Ветки git: action=current (текущая ветка), list (список локальных веток), create (создать и переключиться; name обязателен — короткое имя фичи, например evolution/tree-navigation; префикс evolution/ добавляется автоматически, если имя не начинается с evolution/), switch (переключиться на существующую, чистым деревом). Роли orchestrator_smart, orchestrator, reviewer и plan могут только current/list.`,
		Parameters:    []byte(`{"type":"object","properties":{"action":{"type":"string","enum":["current","list","create","switch"],"description":"Действие"},"name":{"type":"string","description":"Имя ветки; для create обязателен — короткое имя фичи, при отсутствии префикса evolution/ он добавляется автоматически ([A-Za-z0-9._/-], без ..)"}},"required":["action"]}`),
		Execute: func(ctx context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
			action, _ := tools.StringArg(args, "action")
			action = strings.TrimSpace(action)
			name, _ := tools.StringArg(args, "name")
			name = strings.TrimSpace(name)
			manager := selfupdate.New(tctx.RootDir)

			switch action {
			case "current":
				branch, err := manager.CurrentBranch(ctx)
				if err != nil {
					return "", err
				}
				return fmt.Sprintf("Текущая ветка: %s", branch), nil
			case "list":
				return manager.ListBranches(ctx)
			case "create", "switch":
			default:
				return "", fmt.Errorf("self_branch: неизвестное действие %q (доступны: current, list, create, switch)", action)
			}

			if tctx.Role == "orchestrator_smart" || tctx.Role == "orchestrator" || isReadOnlyRole(tctx.Role) {
				return "", fmt.Errorf("self_branch: действие %q недоступно роли %s (только current/list)", action, tctx.Role)
			}
			// create/switch меняют ветку (и при ошибке после частичной смены):
			// кэш git-данных buildinfo сбрасываем на любом выходе.
			defer buildinfo.ResetCache()
			if action == "create" {
				if name == "" {
					return "", errors.New("self_branch: для create требуется name — короткое имя фичи, например evolution/tree-navigation")
				}
				if !strings.HasPrefix(name, "evolution/") {
					name = "evolution/" + name
				}
				if err := selfupdate.ValidateBranchName(name); err != nil {
					return "", fmt.Errorf("self_branch: %w", err)
				}
				if err := manager.CreateBranch(ctx, name); err != nil {
					return "", err
				}
				return fmt.Sprintf("Создана и активна ветка: %s", name), nil
			}
			if name == "" {
				return "", errors.New("self_branch: для switch требуется name")
			}
			if err := selfupdate.ValidateBranchName(name); err != nil {
				return "", fmt.Errorf("self_branch: %w", err)
			}
			if err := manager.SwitchBranch(ctx, name); err != nil {
				return "", err
			}
			return fmt.Sprintf("Переключено на ветку: %s", name), nil
		},
	}
}

func selfPushTool() tools.Tool {
	return tools.Tool{
		Name:          "self_push",
		ExecutionMode: "sequential",
		Description:   `Запушить ветку (по умолчанию текущую) без force и без интерактивного ввода. target: "distribution" (репозиторий, из которого собран ARES), "origin", "owner/repo" (GitHub), полный git URL, file:// или существующий локальный путь. Требует чистого рабочего дерева. Прямой push веток main/master запрещён — для main/master используйте self_merge (проверки и явное согласие). Вызывайте только по явной просьбе/согласию пользователя.`,
		Parameters:    []byte(`{"type":"object","properties":{"target":{"type":"string","description":"Куда пушить: distribution | origin | owner/repo | git URL | локальный путь"},"branch":{"type":"string","description":"Ветка (по умолчанию текущая)"}},"required":["target"]}`),
		Execute: func(ctx context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
			target, _ := tools.StringArg(args, "target")
			branch, _ := tools.StringArg(args, "branch")
			effectiveBranch := strings.TrimSpace(branch)
			if effectiveBranch == "" {
				cur, err := selfupdate.New(tctx.RootDir).CurrentBranch(ctx)
				if err != nil {
					return "", fmt.Errorf("self_push: %w", err)
				}
				effectiveBranch = strings.TrimSpace(cur)
			}
			if effectiveBranch == "main" || effectiveBranch == "master" {
				return "", fmt.Errorf("self_push: пуш ветки %q напрямую запрещён — для main/master используйте self_merge (проверки и явное согласие)", effectiveBranch)
			}
			return selfupdate.Push(ctx, tctx.RootDir, target, effectiveBranch)
		},
	}
}

func selfMergeTool() tools.Tool {
	return tools.Tool{
		Name:          "self_merge",
		ExecutionMode: "sequential",
		Description:   `Смерджить ветку эволюции в целевую (into? — main, иначе master): проверяет чистое дерево, переключается на into, выполняет git merge --no-ff --no-commit и запускает проверки (go build/vet/test) на смерженном дереве до создания merge-коммита и push; при конфликте или ошибке проверок мердж откатывается (merge --abort), в целевую ветку ничего не записывается и push не выполняется. Если задан push_target — после успешного merge-коммита пушит целевую ветку туда же (логика self_push). Без force. Только после явной приёмки reviewer и по просьбе/согласию пользователя.`,
		Parameters:    []byte(`{"type":"object","properties":{"branch":{"type":"string","description":"Ветка эволюции (источник)"},"into":{"type":"string","description":"Целевая ветка (по умолчанию main, иначе master)"},"push_target":{"type":"string","description":"Куда запушить целевую ветку после мерджа (distribution | origin | owner/repo | git URL | локальный путь)"}},"required":["branch"]}`),
		Execute: func(ctx context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
			branch, _ := tools.StringArg(args, "branch")
			into, _ := tools.StringArg(args, "into")
			pushTarget, _ := tools.StringArg(args, "push_target")
			branch = strings.TrimSpace(branch)
			into = strings.TrimSpace(into)
			pushTarget = strings.TrimSpace(pushTarget)

			if branch == "" {
				return "", errors.New("self_merge: требуется branch")
			}
			manager := selfupdate.New(tctx.RootDir)
			if err := manager.EnsureRepo(ctx); err != nil {
				return "", err
			}
			// self_merge переключает ветки/мерджит/откатывает: кэш git-данных
			// buildinfo сбрасываем на любом выходе (в т.ч. после restoreOriginal).
			defer buildinfo.ResetCache()
			if err := selfupdate.ValidateBranchName(branch); err != nil {
				return "", fmt.Errorf("self_merge: %w", err)
			}
			if into == "" {
				def, err := manager.DefaultBranch(ctx)
				if err != nil {
					return "", fmt.Errorf("self_merge: %w", err)
				}
				into = def
			}
			if err := selfupdate.ValidateBranchName(into); err != nil {
				return "", fmt.Errorf("self_merge: %w", err)
			}
			if branch == into {
				return "", fmt.Errorf("self_merge: ветка %q совпадает с целевой", branch)
			}
			clean, err := manager.IsClean(ctx)
			if err != nil {
				return "", err
			}
			if !clean {
				return "", errors.New("self_merge: рабочее дерево грязное — закоммитьте или откатите изменения")
			}
			if !manager.BranchExists(ctx, branch) {
				return "", fmt.Errorf("self_merge: ветка %q не найдена", branch)
			}
			if !manager.BranchExists(ctx, into) {
				return "", fmt.Errorf("self_merge: целевая ветка %q не найдена", into)
			}

			originalBranch, err := manager.CurrentBranch(ctx)
			if err != nil {
				return "", err
			}
			// Откатные операции всегда идут со свежим контекстом, независимым от отмены ctx
			// хода (Esc во время projectChecks не должен оставлять репозиторий в MERGE_HEAD).
			restoreOriginal := func() {
				if originalBranch != "" && originalBranch != into {
					rctx, cancel := freshGitCtx()
					defer cancel()
					_, _ = manager.Git(rctx, "checkout", originalBranch)
				}
			}
			abortMerge := func() {
				rctx, cancel := freshGitCtx()
				defer cancel()
				_, abortErr := manager.Git(rctx, "merge", "--abort")
				if abortErr == nil {
					if status, statusErr := manager.Git(rctx, "status", "--porcelain"); statusErr == nil && strings.TrimSpace(status) == "" {
						return
					}
				}
				// Проверки могли изменить tracked-файлы — merge --abort недостаточно; HEAD ещё до merge-коммита.
				_, _ = manager.Git(rctx, "reset", "--hard", "HEAD")
			}
			if originalBranch != into {
				if _, err := manager.Git(ctx, "checkout", into); err != nil {
					return "", fmt.Errorf("self_merge: не удалось переключиться на %s: %v", into, err)
				}
			}
			mergeMsg := "merge: evolution branch " + branch
			if _, err := manager.Git(ctx, "merge", "--no-ff", "--no-commit", "-m", mergeMsg, branch); err != nil {
				abortMerge()
				restoreOriginal()
				return "", fmt.Errorf("self_merge: не удалось смерджить %s в %s (мердж отменён, изменения в %s не внесены): %v", branch, into, into, err)
			}
			_, mergeHeadErr := manager.Git(ctx, "rev-parse", "--verify", "-q", "MERGE_HEAD")
			hasMerge := mergeHeadErr == nil
			result := ""
			head := ""
			if hasMerge {
				// Проверки на итоговом смерженном дереве до merge-коммита и push.
				ok, report, checkErr := projectChecks(ctx, tctx.RootDir)
				if checkErr != nil {
					abortMerge()
					restoreOriginal()
					return "", fmt.Errorf("self_merge: проверки после мерджа %s → %s не выполнены, мердж отменён, push не выполнялся: %w", branch, into, checkErr)
				}
				if !ok {
					abortMerge()
					restoreOriginal()
					return "", fmt.Errorf("self_merge: проверки после мерджа %s → %s не пройдены, мердж отменён, push не выполнялся:\n%s", branch, into, report)
				}
				// Отмена ctx во время проверок (даже если стаб отчитался ok) — не коммитим и не пушим.
				if ctxErr := ctx.Err(); ctxErr != nil {
					abortMerge()
					restoreOriginal()
					return "", fmt.Errorf("self_merge: проверки после мерджа %s → %s прерваны отменой, мердж отменён, push не выполнялся: %w", branch, into, ctxErr)
				}
				if _, err := manager.Git(ctx, "commit", "-m", mergeMsg); err != nil {
					abortMerge()
					restoreOriginal()
					return "", fmt.Errorf("self_merge: не удалось создать merge-коммит в %s (мердж отменён, push не выполнялся): %v", into, err)
				}
				if out, err := manager.Git(ctx, "rev-parse", "--short", "HEAD"); err == nil {
					head = strings.TrimSpace(out)
				}
				result = fmt.Sprintf("Смерджено: %s → %s (merge --no-ff, коммит %s; текущая ветка %s).", branch, into, head, into)
			} else {
				// Ветка уже влита (git merge вывел Already up to date): пустой merge-коммит не создаём.
				result = fmt.Sprintf("Уже влито: %s → %s (нет новых изменений для merge; текущая ветка %s).", branch, into, into)
			}
			if pushTarget == "" {
				return result + "\nPush не выполнялся (push_target не указан).", nil
			}
			pushOut, pushErr := selfupdate.Push(ctx, tctx.RootDir, pushTarget, into)
			if pushErr != nil {
				if !hasMerge {
					return "", fmt.Errorf("self_merge: изменений для merge не было (ветка %s уже влита в %s), но push в %q не удался: %v", branch, into, pushTarget, pushErr)
				}
				return "", fmt.Errorf("self_merge: мердж ветки %s в %s выполнен локально (коммит %s), но push в %q не удался: %v", branch, into, head, pushTarget, pushErr)
			}
			return result + "\n" + pushOut, nil
		},
	}
}
