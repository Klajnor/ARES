package tui

import (
	"context"
	"errors"
	"strings"
	"time"

	"ares/internal/knowledge"
	"ares/internal/security"
)

// knowledgeSyncOutcome — результат фоновой синхронизации vault (буферизованный канал).
type knowledgeSyncOutcome struct {
	action string
	res    knowledge.SyncResult
	err    error
	back   func()
}

// knowledgeDir возвращает каталог знаний текущего рантайма ("" — нет рантайма/каталога).
func (a *fsApp) knowledgeDir() string {
	if a.rt == nil {
		return ""
	}
	return strings.TrimSpace(a.rt.Config.KnowledgeDir)
}

// knowledgeSyncMenuDesc — краткая сводка состояния vault для пункта /settings:
// без сети (Status только читает локальный git), с таймаутом и безопасным fallback.
func (a *fsApp) knowledgeSyncMenuDesc() string {
	dir := a.knowledgeDir()
	if dir == "" {
		return a.tr("tui.knowledgeSync.descUnavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	st, err := knowledge.NewSyncer(dir, knowledge.SyncOptionsFromEnv()).Status(ctx)
	if err != nil {
		return a.tr("tui.knowledgeSync.descUnavailable")
	}
	if !st.Repo {
		return a.tr("tui.knowledgeSync.descNotInit")
	}
	if st.Remote == "" {
		return a.tr("tui.knowledgeSync.descNoRemote")
	}
	desc := a.tr("tui.knowledgeSync.descState", st.Branch, st.Remote)
	if st.Branch != "" && st.Tracking {
		desc += " · " + a.tr("tui.knowledgeSync.descTracking", st.Ahead, st.Behind)
	}
	return desc
}

// openKnowledgeSyncMenu — подменю «Knowledge sync» в /settings: Status (инфо-диалог),
// Pull/Push/Sync (фоном с отменой), Back.
func (a *fsApp) openKnowledgeSyncMenu(back func()) {
	backToMenu := func() {
		if back != nil {
			back()
		}
	}
	items := []selectItem{
		{Label: a.tr("tui.knowledgeSync.action.status"), Desc: a.tr("tui.knowledgeSync.action.statusDesc"), Value: "status"},
		{Label: a.tr("tui.knowledgeSync.action.pull"), Desc: a.tr("tui.knowledgeSync.action.pullDesc"), Value: "pull"},
		{Label: a.tr("tui.knowledgeSync.action.push"), Desc: a.tr("tui.knowledgeSync.action.pushDesc"), Value: "push"},
		{Label: a.tr("tui.knowledgeSync.action.sync"), Desc: a.tr("tui.knowledgeSync.action.syncDesc"), Value: "sync"},
		a.backItem(),
	}
	a.openSelect(a.tr("tui.knowledgeSync.title"), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			backToMenu()
			return
		}
		switch res.Value {
		case "status":
			a.showKnowledgeSyncStatus(back)
		case "pull", "push", "sync":
			a.startKnowledgeSync(res.Value, back)
		default:
			backToMenu()
		}
	})
}

// showKnowledgeSyncStatus показывает офлайн-состояние vault в info-диалоге.
func (a *fsApp) showKnowledgeSyncStatus(back func()) {
	dir := a.knowledgeDir()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	st, err := knowledge.NewSyncer(dir, knowledge.SyncOptionsFromEnv()).Status(ctx)
	if err != nil {
		msg := security.MaskURLSecrets(security.Redact(err.Error()))
		a.addError(errors.New(a.tr("tui.knowledgeSync.failed", msg)))
		if back != nil {
			back()
		}
		return
	}
	a.openInfo(a.tr("tui.knowledgeSync.title"), knowledge.FormatSyncState(st, a.lang))
}

// cancelKnowledgeSync отменяет активную синхронизацию и инвалидирует поздний результат.
func (a *fsApp) cancelKnowledgeSync() {
	if a.knowledgeSyncCancel != nil {
		a.knowledgeSyncCancel()
		a.knowledgeSyncCancel = nil
	}
	a.knowledgeSyncCh = nil
}

// startKnowledgeSync запускает pull/push/sync в фоне: горутина трогает только локальные
// копии (syncer, action, ch) и пишет в буферизованный канал; поля fsApp меняются только
// в главной горутине. Пока операция идёт, открыт модальный диалог с единственным «Cancel».
func (a *fsApp) startKnowledgeSync(action string, back func()) {
	a.cancelKnowledgeSync()
	dir := a.knowledgeDir()
	opts := knowledge.SyncOptionsFromEnv()
	syncer := knowledge.NewSyncer(dir, opts)
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan knowledgeSyncOutcome, 1)
	a.knowledgeSyncCh = ch
	a.knowledgeSyncCancel = cancel
	a.status = a.tr("tui.knowledgeSync.running", action)
	a.openSelect(a.tr("tui.knowledgeSync.title"),
		[]selectItem{{Label: a.tr("tui.knowledgeSync.cancel"), Desc: a.tr("tui.knowledgeSync.cancelDesc", action), Value: "cancel"}},
		func(res DialogResult) {
			if a.knowledgeSyncCh != nil {
				a.cancelKnowledgeSync()
				a.status = a.tr("tui.knowledgeSync.canceledStatus")
			}
			if back != nil {
				back()
			}
		})
	go func() {
		var res knowledge.SyncResult
		var err error
		switch action {
		case "pull":
			res, err = syncer.Pull(ctx)
		case "push":
			res, err = syncer.Push(ctx)
		case "sync":
			res, err = syncer.Sync(ctx)
		}
		ch <- knowledgeSyncOutcome{action: action, res: res, err: err, back: back}
	}()
}

// pollKnowledgeSync неблокирующе забирает результат фоновой синхронизации в главном цикле.
func (a *fsApp) pollKnowledgeSync() {
	ch := a.knowledgeSyncCh
	if ch == nil {
		return
	}
	select {
	case out := <-ch:
		if a.knowledgeSyncCh != ch {
			return
		}
		a.knowledgeSyncCh = nil
		if a.knowledgeSyncCancel != nil {
			a.knowledgeSyncCancel()
			a.knowledgeSyncCancel = nil
		}
		a.finishKnowledgeSync(out)
	default:
	}
}

// finishKnowledgeSync показывает результат/ошибку синхронизации.
func (a *fsApp) finishKnowledgeSync(out knowledgeSyncOutcome) {
	if out.err != nil {
		if errors.Is(out.err, context.Canceled) {
			return
		}
		msg := security.MaskURLSecrets(security.Redact(out.err.Error()))
		a.addError(errors.New(a.tr("tui.knowledgeSync.failed", msg)))
		a.status = a.tr("tui.knowledgeSync.failedStatus")
		if out.back != nil {
			out.back()
		}
		return
	}
	a.status = a.tr("tui.knowledgeSync.doneStatus")
	a.openInfo(a.tr("tui.knowledgeSync.title"), knowledge.FormatSyncResult(out.action, out.res, a.lang))
}
