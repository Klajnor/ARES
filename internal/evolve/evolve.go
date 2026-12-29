// Package evolve — единая проверка готовности АРЭС к пересборке (самоэволюции):
// исходники ARES (~/.ares/src) и Go SDK (~/.ares/go, версия >= требования из go.mod).
//
// Пакет ничего не скачивает сам по себе: готовность видна агенту в runtime-строке системного
// промпта (PromptLine) и через тул evolution_setup; скачивание (Install) выполняется только
// после явного согласия пользователя.
package evolve

import (
	"context"
	"errors"
	"os"
	"strings"

	"ares/internal/config"
	"ares/internal/i18n"
	"ares/internal/sdk"
	"ares/internal/security"
	"ares/internal/srcfetch"
)

// Компоненты, которые можно скачать/подготовить (Install / тул evolution_setup).
const (
	ComponentSources = "sources"
	ComponentSDK     = "sdk"
	ComponentAll     = "all"
)

// Пункты Missing в Status.
const (
	MissingSources = "sources"
	MissingSDK     = "sdk"
)

func evolveErr(key string, args ...any) error {
	return errors.New(i18n.T(i18n.Lang(), key, args...))
}

// SourcesStatus — состояние исходников ARES.
type SourcesStatus struct {
	// Dir — каталог исходников (config.SrcDir: ARES_SRC_DIR → ~/.ares/src).
	Dir string `json:"dir"`
	// Present — исходники «на месте»: АРЭС уже работает из репозитория ARES (rootDir) или
	// каталог исходников содержит исходники ARES (go.mod с module ares).
	Present bool `json:"present"`
	// IsRepo — каталог исходников является корнем git-репозитория.
	IsRepo bool `json:"is_repo"`
	// URL — git-URL дистрибутива (userinfo замаскирован); заполняется, если URL известен.
	URL string `json:"url,omitempty"`
	// URLKnown — удалось ли определить URL дистрибутива для скачивания.
	URLKnown bool `json:"url_known"`
}

// Status — готовность АРЭС к пересборке.
type Status struct {
	Ready   bool          `json:"ready"`
	Missing []string      `json:"missing"`
	Sources SourcesStatus `json:"sources"`
	SDK     sdk.SDKStatus `json:"sdk"`
}

// Check проверяет готовность к пересборке: исходники ARES и подходящий Go SDK.
// rootDir — текущий корень АРЭС (если он уже репозиторий ARES, исходники считаются на месте).
func Check(ctx context.Context, rootDir string) Status {
	if ctx == nil {
		ctx = context.Background()
	}
	env := config.OSEnv()
	srcDir := config.SrcDir(env)
	srcInfo := srcfetch.Status(ctx, srcDir)
	url, urlErr := srcfetch.DistributionURL(ctx, rootDir)
	urlKnown := urlErr == nil && strings.TrimSpace(url) != ""
	sources := SourcesStatus{Dir: srcDir, IsRepo: srcInfo.IsRepo, URLKnown: urlKnown}
	if urlKnown {
		sources.URL = security.MaskURL(url)
	}
	sources.Present = config.IsRepoDir(rootDir) || srcInfo.ModuleOK

	sdkStatus := sdk.StatusCtx(ctx, rootDir)
	st := Status{Missing: []string{}, Sources: sources, SDK: sdkStatus}
	if !sources.Present {
		st.Missing = append(st.Missing, MissingSources)
	}
	if !sdkStatus.Suitable {
		st.Missing = append(st.Missing, MissingSDK)
	}
	st.Ready = len(st.Missing) == 0
	return st
}

// PromptLine — компактная строка (строки) о готовности к пересборке для runtime-блока
// системного промпта (RU/EN). Если чего-то не хватает, добавляется требование проверить
// готовность и спросить у пользователя разрешение на скачивание.
func (s Status) PromptLine(lang string) string {
	ru := i18n.Normalize(lang) == i18n.LangRU
	var b strings.Builder
	if ru {
		b.WriteString("Пересборка (эволюция): исходники — ")
		b.WriteString(orDash(s.Sources.Dir))
		if s.Sources.Present {
			b.WriteString(" (на месте)")
		} else {
			b.WriteString(" (не найдены)")
		}
		if s.SDK.Found {
			b.WriteString("; Go SDK — ")
			b.WriteString(orDash(s.SDK.Version))
			b.WriteString(" (")
			b.WriteString(orDash(s.SDK.Path))
			b.WriteString(")")
			if !s.SDK.Suitable {
				b.WriteString(" — не подходит")
			}
		} else {
			b.WriteString("; Go SDK не найден")
		}
		if s.SDK.Required != "" {
			b.WriteString("; требуется Go >= ")
			b.WriteString(s.SDK.Required)
		}
		b.WriteString("; SDK ставится в ")
		b.WriteString(orDash(s.SDK.SDKDir))
		b.WriteString(".")
		if !s.Ready {
			b.WriteString("\n- Перед первой эволюцией проверь готовность (тул evolution_setup, action \"status\"); если исходников или Go SDK нет — спроси у пользователя разрешение скачать их и только после явного согласия вызывай evolution_setup (action \"install\") или `ares setup-src` / `ares setup-go`. Без согласия ничего не скачивай.")
		}
		return "- " + b.String()
	}
	b.WriteString("Rebuild (evolution): sources — ")
	b.WriteString(orDash(s.Sources.Dir))
	if s.Sources.Present {
		b.WriteString(" (present)")
	} else {
		b.WriteString(" (missing)")
	}
	if s.SDK.Found {
		b.WriteString("; Go SDK — ")
		b.WriteString(orDash(s.SDK.Version))
		b.WriteString(" (")
		b.WriteString(orDash(s.SDK.Path))
		b.WriteString(")")
		if !s.SDK.Suitable {
			b.WriteString(" — unsuitable")
		}
	} else {
		b.WriteString("; Go SDK not found")
	}
	if s.SDK.Required != "" {
		b.WriteString("; Go >= ")
		b.WriteString(s.SDK.Required)
		b.WriteString(" required")
	}
	b.WriteString("; the SDK is installed into ")
	b.WriteString(orDash(s.SDK.SDKDir))
	b.WriteString(".")
	if !s.Ready {
		b.WriteString("\n- Before the first evolution check readiness (tool evolution_setup, action \"status\"); if the sources or the Go SDK are missing, ask the user for permission to download them and only after explicit consent call evolution_setup (action \"install\") or `ares setup-src` / `ares setup-go`. Never download anything without consent.")
	}
	return "- " + b.String()
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}

// InstallResult — результат подготовки к пересборке.
type InstallResult struct {
	// Component — что устанавливали: sources | sdk | all.
	Component string `json:"component"`
	// Status — installed (что-то скачано) или already_present (всё уже было на месте).
	Status  string             `json:"status"`
	Sources *srcfetch.Result   `json:"sources,omitempty"`
	SDK     *sdk.InstallResult `json:"sdk,omitempty"`
	// Note — локализованное примечание (например, о перезапуске после скачивания исходников).
	Note string `json:"note,omitempty"`
}

// Install скачивает недостающие компоненты для пересборки: component = "sources" | "sdk" | "all"
// (пусто = all). Вызывать только после явного согласия пользователя.
//
// Исходники клонируются в config.SrcDir (~/.ares/src); Go SDK ставится в sdk.DefaultInstallDir()
// (~/.ares → ~/.ares/go) версией из go.mod (sdk.RequiredVersionFor: go.mod корня ARES → go.mod
// каталога исходников) или последней стабильной, если требование не
// определено. Уже подходящий Go SDK не переустанавливается.
func Install(ctx context.Context, rootDir string, component string) (InstallResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	comp := strings.ToLower(strings.TrimSpace(component))
	if comp == "" {
		comp = ComponentAll
	}
	switch comp {
	case ComponentSources, ComponentSDK, ComponentAll:
	default:
		return InstallResult{}, evolveErr("evolve.error.component", component)
	}
	res := InstallResult{Component: comp}
	if comp == ComponentSources || comp == ComponentAll {
		srcRes, err := srcfetch.Install(ctx, srcfetch.InstallOptions{
			Dir:     config.SrcDir(config.OSEnv()),
			RootDir: rootDir,
		})
		if err != nil {
			return res, err
		}
		res.Sources = &srcRes
	}
	if comp == ComponentSDK || comp == ComponentAll {
		sdkRes, _, err := sdk.Ensure(ctx, sdk.InstallOptions{
			Version: sdk.RequiredVersionFor(rootDir),
			Dir:     sdk.DefaultInstallDir(),
			RootDir: rootDir,
			AddPath: !envFlagSet("ARES_GO_NO_PATH"),
			BaseURL: os.Getenv("ARES_GO_DL_URL"),
		}, false)
		if err != nil {
			return res, err
		}
		res.SDK = &sdkRes
	}
	installed := false
	if res.Sources != nil && res.Sources.Status == srcfetch.StatusInstalled {
		installed = true
	}
	if res.SDK != nil && !res.SDK.AlreadyInstalled {
		installed = true
	}
	res.Status = "already_present"
	if installed {
		res.Status = "installed"
	}
	if res.Sources != nil && res.Sources.Status == srcfetch.StatusInstalled {
		res.Note = i18n.T(i18n.Lang(), "evolve.note.restart", res.Sources.Dir, rootDir)
	}
	return res, nil
}

// envFlagSet — истинностное значение env-флага ("1"/"true"/"yes").
func envFlagSet(name string) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(name)))
	return v == "1" || v == "true" || v == "yes"
}
