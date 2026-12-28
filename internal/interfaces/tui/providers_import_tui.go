package tui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"ares/internal/app"
	"ares/internal/security"
)

// defaultOpenCodeImportPath — первый существующий кандидат opencode.json
// (workspace, rootDir, ~/.config/opencode) либо "opencode.json".
func (a *fsApp) defaultOpenCodeImportPath() string {
	var candidates []string
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p != "" {
			candidates = append(candidates, p)
		}
	}
	if a.rt != nil {
		add(filepath.Join(a.rt.Workspace, "opencode.json"))
		add(filepath.Join(a.rt.RootDir, "opencode.json"))
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		add(filepath.Join(home, ".config", "opencode", "opencode.json"))
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c
		}
	}
	if len(candidates) > 0 {
		return candidates[len(candidates)-1]
	}
	return "opencode.json"
}

// openOpenCodeImportPath запрашивает путь к opencode.json и открывает превью импорта.
func (a *fsApp) openOpenCodeImportPath(back func()) {
	initial := a.defaultOpenCodeImportPath()
	a.openDialog(newInputDialog(a.tr("tui.providers.importPathTitle"), a.tr("tui.providers.importPathPrompt"), initial, false, a.th, a.lang), func(res DialogResult) {
		if !res.Accepted {
			if back != nil {
				back()
			}
			return
		}
		path := strings.TrimSpace(res.Value)
		if path == "" {
			if back != nil {
				back()
			}
			return
		}
		plan, err := a.rt.PreviewOpenCodeImport(path)
		if err != nil {
			a.addError(errors.New(security.MaskURLSecrets(security.Redact(err.Error()))))
			if back != nil {
				back()
			}
			return
		}
		if len(plan.Providers) == 0 {
			msg := a.tr("tui.providers.importNoProvidersReady")
			if len(plan.Warnings) > 0 {
				msg += "\n" + strings.Join(plan.Warnings, "\n")
			}
			a.addError(errors.New(security.MaskURLSecrets(security.Redact(msg))))
			if back != nil {
				back()
			}
			return
		}
		a.openOpenCodeImportPreview(plan, back)
	})
}

func (a *fsApp) openCodeImportKeyLabel(p app.OpenCodeImportProviderInfo) string {
	switch p.KeyKind {
	case "db":
		return a.tr("tui.providers.importKeyDB")
	case "env":
		return a.tr("tui.providers.importKeyEnv", p.KeyEnvName)
	case "existing":
		return a.tr("tui.providers.importKeyExisting")
	default:
		return a.tr("tui.providers.importKeyNone")
	}
}

// openOpenCodeImportPreview показывает безопасное превью плана (без секретов) с
// действиями «Импортировать» / «Отмена»; выбор информационной строки переоткрывает превью.
func (a *fsApp) openOpenCodeImportPreview(plan *app.OpenCodeImportPlan, back func()) {
	// openSelect усекает строку по ширине диалога; самые важные части (имя
	// провайдера/заголовка и суть) — в начале Label, Desc не используется, чтобы
	// длинный текст не обрезался на узкой колонке описания.
	items := make([]selectItem, 0, len(plan.Providers)+len(plan.Warnings)+3)
	summary := a.tr("tui.providers.importSummary", len(plan.Providers), plan.KeyStoreCount(), len(plan.Warnings))
	items = append(items, selectItem{
		Label: a.tr("tui.providers.importApply") + " · " + summary,
		Value: "apply",
	})
	for _, p := range plan.Providers {
		line := a.tr("tui.providers.importProviderLine", p.Name, p.TargetID, p.ModelCount, a.openCodeImportKeyLabel(p))
		if p.IsNew {
			line = a.tr("tui.providers.importProviderLineNew", p.Name, p.TargetID, p.ModelCount, a.openCodeImportKeyLabel(p))
		}
		if strings.TrimSpace(p.Note) != "" {
			line += " · " + p.Note
		}
		items = append(items, selectItem{Label: security.MaskURLSecrets(line), Value: "info"})
	}
	if len(plan.Warnings) > 0 {
		items = append(items, selectItem{Label: a.tr("tui.providers.importWarningsHeader"), Value: "info"})
		for _, w := range plan.Warnings {
			items = append(items, selectItem{Label: "! " + security.MaskURLSecrets(w), Value: "info"})
		}
	}
	items = append(items, selectItem{Label: a.tr("tui.providers.importCancel"), Value: "cancel"})
	a.openSelect(a.tr("tui.providers.importPreviewTitle"), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "cancel" {
			if back != nil {
				back()
			}
			return
		}
		if res.Value == "info" {
			a.openOpenCodeImportPreview(plan, back)
			return
		}
		if res.Value != "apply" {
			if back != nil {
				back()
			}
			return
		}
		result, err := a.rt.ApplyOpenCodeImport(plan)
		if err != nil {
			a.addError(errors.New(security.MaskURLSecrets(security.Redact(err.Error()))))
			if back != nil {
				back()
			}
			return
		}
		a.status = a.tr("tui.providers.importDone", result.Imported, result.KeyStoredCount)
		a.refreshContextStats()
		if back != nil {
			back()
		} else {
			a.openProvidersList(nil)
		}
	})
}
