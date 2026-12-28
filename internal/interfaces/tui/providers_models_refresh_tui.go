package tui

import (
	"context"
	"errors"
	"strings"

	"ares/internal/app"
	"ares/internal/providers"
	"ares/internal/security"
)

// providerModelsRefreshOutcome — результат фонового запроса /models (буферизованный канал).
type providerModelsRefreshOutcome struct {
	providerID   string
	providerName string
	onDone       func() // переоткрыть экран видимости моделей (главная горутина)
	refresh      app.ProviderModelsRefresh
	err          error
}

// cancelProviderModelsRefresh отменяет фоновый запрос и инвалидирует поздний результат.
func (a *fsApp) cancelProviderModelsRefresh() {
	if a.providerModelsRefreshCancel != nil {
		a.providerModelsRefreshCancel()
		a.providerModelsRefreshCancel = nil
	}
	a.providerModelsRefreshCh = nil
}

// startProviderModelsRefresh запускает фоновый запрос списка моделей провайдера: горутина
// трогает только локальные копии (rt, providerID, baseURL, ch), все поля fsApp и запись
// models.json — только в главной горутине после подтверждения.
func (a *fsApp) startProviderModelsRefresh(p providers.Provider, onDone func()) {
	if a.rt == nil {
		if onDone != nil {
			onDone()
		}
		return
	}
	a.cancelProviderModelsRefresh()
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan providerModelsRefreshOutcome, 1)
	a.providerModelsRefreshCh = ch
	a.providerModelsRefreshCancel = cancel
	a.status = a.tr("tui.providers.modelsRefreshing", p.Name)
	rt := a.rt
	providerID := p.ID
	baseURL := p.BaseURL
	name := p.Name
	go func() {
		refresh, err := rt.RefreshProviderModels(ctx, providerID, baseURL)
		ch <- providerModelsRefreshOutcome{providerID: providerID, providerName: name, onDone: onDone, refresh: refresh, err: err}
	}()
}

// pollProviderModelsRefresh неблокирующе забирает результат фонового запроса в главном цикле.
func (a *fsApp) pollProviderModelsRefresh() {
	ch := a.providerModelsRefreshCh
	if ch == nil {
		return
	}
	select {
	case out := <-ch:
		if a.providerModelsRefreshCh != ch {
			return
		}
		a.providerModelsRefreshCh = nil
		if a.providerModelsRefreshCancel != nil {
			a.providerModelsRefreshCancel()
			a.providerModelsRefreshCancel = nil
		}
		a.finishProviderModelsRefresh(out)
	default:
	}
}

// finishProviderModelsRefresh показывает сводку и спрашивает подтверждение записи
// models.json; ошибка/отказ ничего не пишут и переоткрывают экран видимости моделей.
func (a *fsApp) finishProviderModelsRefresh(out providerModelsRefreshOutcome) {
	name := strings.TrimSpace(out.providerName)
	if name == "" {
		name = out.providerID
	}
	reopen := func() {
		if out.onDone != nil {
			out.onDone()
		}
	}
	if out.err != nil {
		msg := security.MaskURLSecrets(security.Redact(out.err.Error()))
		a.addError(errors.New(a.tr("tui.providers.modelsRefreshFailed", name, msg)))
		a.status = a.tr("tui.providers.modelsRefreshFail", name)
		reopen()
		return
	}
	r := out.refresh
	summary := a.tr("tui.providers.modelsRefreshSummary", len(r.Fetched), len(r.Added), len(r.Updated), len(r.Missing))
	a.openConfirm(a.tr("tui.providers.modelsRefreshTitle", name), summary, func(res DialogResult) {
		if res.Value != "yes" {
			reopen()
			return
		}
		added, updated, err := a.rt.ApplyProviderModelsRefresh(r.ProviderID, r.Fetched)
		if err != nil {
			a.addError(err)
			reopen()
			return
		}
		a.refreshContextStats()
		a.status = a.tr("tui.providers.modelsRefreshed", added, updated)
		reopen()
	})
}
