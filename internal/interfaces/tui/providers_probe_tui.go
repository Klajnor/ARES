package tui

import (
	"context"
	"errors"
	"strings"

	"ares/internal/app"
	"ares/internal/providers"
	"ares/internal/security"
)

// providerProbeOutcome — результат фоновой пробы (передаётся через буферизованный канал).
type providerProbeOutcome struct {
	seq      uint64
	provider providers.Provider
	model    string
	res      app.ProviderProbeResult
	err      error
}

// cancelProviderProbe отменяет активную пробу и инвалидирует поздний результат (seq++).
func (a *fsApp) cancelProviderProbe() {
	if a.providerProbeCancel != nil {
		a.providerProbeCancel()
	}
	a.providerProbeCancel = nil
	a.providerProbeCh = nil
	a.providerProbeSeq++
	a.connectProbe = nil
}

// openProviderProbeModelPicker предлагает выбрать модель провайдера и запустить пробу.
func (a *fsApp) openProviderProbeModelPicker(providerID string, back func()) {
	p, ok := findProvider(a.providerList(), providerID)
	if !ok {
		if back != nil {
			back()
		}
		return
	}
	defaultModel := strings.TrimSpace(p.DefaultModel)
	var modelIDs []string
	seen := map[string]bool{}
	if defaultModel != "" {
		modelIDs = append(modelIDs, defaultModel)
		seen[defaultModel] = true
	}
	for _, m := range providers.SortModelsByID(p.Models) {
		id := strings.TrimSpace(m.ID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		modelIDs = append(modelIDs, id)
	}
	if len(modelIDs) == 0 {
		a.addError(errors.New(a.tr("tui.providers.modelRequired", p.Name)))
		if back != nil {
			back()
		}
		return
	}
	items := make([]selectItem, 0, len(modelIDs)+1)
	for _, id := range modelIDs {
		desc := ""
		if id == defaultModel {
			desc = a.tr("tui.model.default")
		}
		if m, ok := findModel(p, id); ok {
			base := modelItemDesc(a.lang, p.Name, p, m, false)
			if desc != "" {
				base = desc + " · " + base
			}
			desc = base
		} else if desc == "" {
			desc = p.Name
		}
		items = append(items, selectItem{Label: id, Desc: desc, Value: id})
	}
	items = append(items, a.backItem())
	a.openSelect(a.tr("tui.providers.probePickModel", p.Name), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			if back != nil {
				back()
			}
			return
		}
		a.startProviderProbe(p, res.Value, back)
	})
}

// startProviderProbe запускает фоновую пробу, не блокируя UI: горутина трогает только
// локальные копии (rt, p.ID, model, ch) и пишет в буферизованный канал; все поля fsApp
// меняются только в главной горутине TUI.
func (a *fsApp) startProviderProbe(p providers.Provider, modelID string, back func()) {
	if a.rt == nil {
		if back != nil {
			back()
		}
		return
	}
	a.cancelProviderProbe()
	seq := a.providerProbeSeq
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan providerProbeOutcome, 1)
	a.providerProbeCh = ch
	a.providerProbeCancel = cancel
	rt := a.rt
	providerID := p.ID
	provider := p
	model := modelID
	a.openSelect(a.tr("tui.providers.probingTitle", p.Name),
		[]selectItem{{Label: a.tr("tui.providers.probeCancel"), Desc: a.tr("tui.providers.probeCancelDesc", modelID), Value: "cancel"}},
		func(res DialogResult) {
			a.cancelProviderProbe()
			if back != nil {
				back()
			}
		})
	go func() {
		res, err := rt.ProbeProvider(ctx, providerID, model)
		ch <- providerProbeOutcome{seq: seq, provider: provider, model: model, res: res, err: err}
	}()
}

// pollProviderProbe неблокирующе забирает результат фоновой пробы в главном цикле TUI.
func (a *fsApp) pollProviderProbe() {
	ch := a.providerProbeCh
	if ch == nil {
		return
	}
	select {
	case out := <-ch:
		if out.seq != a.providerProbeSeq || a.providerProbeCh != ch {
			return
		}
		a.providerProbeCh = nil
		if a.providerProbeCancel != nil {
			a.providerProbeCancel()
			a.providerProbeCancel = nil
		}
		if cs := a.connectProbe; cs != nil {
			a.connectProbe = nil
			a.finishConnectProbe(*cs, out)
			return
		}
		a.finishProviderProbe(out)
	default:
	}
}

func (a *fsApp) providerProbeKeyText(res app.ProviderProbeResult) string {
	switch res.KeySource {
	case "db":
		return a.tr("tui.providers.probeKeyDB", res.KeyName, res.KeyHint)
	case "env":
		return a.tr("tui.providers.probeKeyEnv", res.KeyName)
	case "local":
		return a.tr("tui.providers.probeKeyLocal")
	default:
		return a.tr("tui.providers.probeKeyNone")
	}
}

// finishProviderProbe показывает окно результата пробы (только безопасные поля).
func (a *fsApp) finishProviderProbe(out providerProbeOutcome) {
	name := out.provider.Name
	if strings.TrimSpace(name) == "" {
		name = out.provider.ID
	}
	res := out.res
	if out.err != nil {
		res.OK = false
		res.Error = security.MaskURLSecrets(security.Redact(out.err.Error()))
	}
	statusLine := a.tr("tui.providers.probeFailed")
	a.status = a.tr("tui.providers.probeStatusFailed", name)
	if res.OK {
		statusLine = a.tr("tui.providers.probeOK")
		a.status = a.tr("tui.providers.probeStatusOK", name, res.LatencyMs)
	}
	model := strings.TrimSpace(res.Model)
	if model == "" {
		model = strings.TrimSpace(out.model)
	}
	lines := []string{statusLine}
	if model != "" {
		lines = append(lines, a.tr("tui.providers.probeModelLine", model))
	}
	lines = append(lines, a.tr("tui.providers.probeLatencyLine", res.LatencyMs))
	if keyText := a.providerProbeKeyText(res); keyText != "" {
		lines = append(lines, a.tr("tui.providers.probeKeyLine", keyText))
	}
	if base := strings.TrimSpace(res.BaseURL); base != "" {
		lines = append(lines, a.tr("tui.providers.probeBaseURLLine", security.MaskURLSecrets(base)))
	}
	if !res.OK && strings.TrimSpace(res.Error) != "" {
		lines = append(lines, a.tr("tui.providers.probeErrorLine", security.MaskURLSecrets(res.Error)))
	}
	a.openInfo(a.tr("tui.providers.probeResultTitle", name), strings.Join(lines, "\n"))
	a.scr.Invalidate()
}
