package tui

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	"ares/internal/app"
	"ares/internal/security"
	"ares/internal/updater"
)

// envGetter возвращает значение из env map (если задан), иначе из окружения процесса.
func envGetter(env map[string]string) func(string) string {
	return func(key string) string {
		if env != nil {
			if v, ok := env[key]; ok {
				return v
			}
		}
		return os.Getenv(key)
	}
}

// checkStartupUpdate проверяет обновления на старте (с учётом кэша);
// ошибки игнорируются молча. Возвращает доступное обновление и репозиторий.
func checkStartupUpdate(rt *app.Runtime, env map[string]string, timeout time.Duration) (*updater.Update, string) {
	if rt == nil {
		return nil, ""
	}
	getenv := envGetter(env)
	if !updater.CheckEnabled(getenv) {
		return nil, ""
	}
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	repo, version := updater.CurrentRepoAndVersion(ctx, rt.RootDir)
	u, err := updater.CheckStartup(ctx, updater.Options{
		SettingsDir:    rt.SettingsDir,
		CurrentVersion: version,
		Repo:           repo,
		APIBase:        getenv("ARES_UPDATE_API_URL"),
	})
	if err != nil {
		return nil, repo
	}
	return u, repo
}

// updateCheckResult — итог фоновой стартовой проверки обновлений для главного цикла.
type updateCheckResult struct {
	u    *updater.Update
	repo string
}

// onStartupUpdateChecked принимает результат фоновой проверки: при доступном
// обновлении спрашивает пользователя, если слой диалога свободен и не идёт ход
// (иначе предложение покажется после закрытия диалога/завершения хода).
func (a *fsApp) onStartupUpdateChecked(ur updateCheckResult) {
	if ur.u == nil {
		return
	}
	a.pendingUpdate = ur.u
	a.updateRepo = ur.repo
	if a.dlg == nil && !a.running {
		a.promptUpdate()
	}
}

// updateAccepted: ответ y/yes/д/да (без учёта регистра и пробелов).
func updateAccepted(line string) bool {
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes", "д", "да":
		return true
	}
	return false
}

// promptUpdate открывает подтверждение обновления в полноэкранном TUI.
func (a *fsApp) promptUpdate() {
	u := a.pendingUpdate
	if u == nil {
		return
	}
	a.pendingUpdate = nil
	a.openConfirm(a.tr("tui.update.title"), a.tr("tui.update.available", u.Latest, u.Current), func(res DialogResult) {
		if res.Value == "yes" {
			a.startUpdate(u)
			return
		}
		_ = updater.MarkSkipped(a.rt.SettingsDir, a.updateRepo, u.Latest)
		a.status = a.tr("tui.update.declined")
	})
}

// startUpdate запускает асинхронную загрузку и замену бинарника.
func (a *fsApp) startUpdate(u *updater.Update) {
	if a.running {
		return
	}
	a.pendingUpdate = nil
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	a.running = true
	a.cancelled = false
	a.runQueue = nil
	a.status = a.tr("tui.update.downloading")
	replace := a.updateReplace
	sid := a.sessionID()
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		runCtx, runCancel := context.WithTimeout(ctx, 5*time.Minute)
		defer runCancel()
		err := updater.Install(runCtx, u, nil, replace)
		res := turnResult{update: &updateResult{latest: u.Latest, err: err}}
		select {
		case a.done <- sessionDone{sid: sid, res: res}:
		case <-a.quitCh:
		}
	}()
}

// finishUpdateFor показывает результат обновления в блоках сессии (активная
// также получает статус; фоновая — нет).
func (a *fsApp) finishUpdateFor(active, cancelled bool, st runState, res *updateResult) {
	if res.err != nil {
		if cancelled && (errors.Is(res.err, context.Canceled) || isCancelMessage(res.err.Error())) {
			*st.blocks = append(*st.blocks, block{kind: blockPlain, text: a.tr("tui.status.turnCancelled")})
			return
		}
		*st.blocks = append(*st.blocks, block{kind: blockError, text: a.tr("tui.update.failed", security.MaskURLs(security.Redact(res.err.Error())))})
		if active {
			a.status = ""
		}
		return
	}
	text := a.tr("tui.update.done", res.latest)
	*st.blocks = append(*st.blocks, block{kind: blockPlain, text: text})
	if active {
		a.status = text
	}
}
