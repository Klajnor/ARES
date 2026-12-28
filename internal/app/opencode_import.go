package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"ares/internal/fsutil"
	"ares/internal/i18n"
	"ares/internal/providers"
	"ares/internal/security"
)

const maxOpenCodeFileSize = 8 << 20

var (
	ocKeyEnvRe = regexp.MustCompile(`^\{env:([A-Za-z_][A-Za-z0-9_]*)\}$`)
	ocEnvAnyRe = regexp.MustCompile(`\{env:([A-Za-z_][A-Za-z0-9_]*)\}`)
	// Шаблоны-подстановки в значениях заголовков: ${VAR} (формат ARES) и {env:VAR}
	// (формат OpenCode, на случай проверки до конвертации).
	ocHeaderTemplateRe = regexp.MustCompile(`\$\{[^}]*\}|\{env:[^}]*\}`)
)

// ocAuthSchemeWords — общеизвестные префиксы схем авторизации: сами по себе не являются
// литеральным секретом рядом с шаблоном ("Bearer ${TOKEN}" — чистый шаблон).
var ocAuthSchemeWords = map[string]bool{
	"bearer": true, "basic": true, "token": true,
	"digest": true, "negotiate": true, "ntlm": true,
}

// ocSecretHeaderMarkers — подстроки имён заголовков, которые могут нести литеральный
// секрет (authorization/proxy-authorization, x-api-key/x-goog-api-key, x-auth-token,
// cookie, password, client-secret, private-key и т.п.).
var ocSecretHeaderMarkers = []string{
	"authorization", "api-key", "api_key", "apikey", "token", "secret",
	"cookie", "password", "private-key", "privatekey",
	"subscription-key", "functions-key", "rapidapi-key",
}

// headerValueHasLiteralSecret сообщает, остался ли в значении заголовка после вырезания
// шаблонов (${...}, {env:...}, {apiKey}) и отбрасывания пробелов/разделителей и
// общеизвестных префиксов схем авторизации (Bearer/Basic/Token/Digest/Negotiate/NTLM)
// хоть один непустой фрагмент. Любой такой остаток — явный литерал (в т.ч. короткий
// "sk-short" в "Bearer ${TOKEN} sk-short").
func headerValueHasLiteralSecret(val string) bool {
	rest := ocHeaderTemplateRe.ReplaceAllString(val, "")
	rest = strings.ReplaceAll(rest, "{apiKey}", "")
	for _, tok := range strings.FieldsFunc(rest, func(r rune) bool {
		return unicode.IsSpace(r) || r == ':' || r == '=' || r == ',' || r == ';'
	}) {
		if tok == "" || ocAuthSchemeWords[strings.ToLower(tok)] {
			continue
		}
		return true
	}
	return false
}

// headerValueIsPureTemplate: значение содержит шаблон и после его вырезания не остаётся
// ничего кроме пробелов/разделителей и префиксов схем авторизации. Значение без
// шаблонов чистым шаблоном не считается (даже короткий литерал в секретном заголовке
// не пишется в models.json).
func headerValueIsPureTemplate(val string) bool {
	if !strings.Contains(val, "${") && !strings.Contains(val, "{apiKey}") && !strings.Contains(val, "{env:") {
		return false
	}
	return !headerValueHasLiteralSecret(val)
}

// isSecretHeaderName сообщает, похоже ли имя заголовка на носитель секрета.
// Шаблонные значения (${VAR}/{apiKey}) разрешены; литеральные — не пишутся в models.json.
func isSecretHeaderName(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	if n == "" {
		return false
	}
	for _, marker := range ocSecretHeaderMarkers {
		if strings.Contains(n, marker) {
			return true
		}
	}
	return false
}

// OpenCodeImportProviderInfo — безопасное описание импортируемого провайдера (без секретов).
type OpenCodeImportProviderInfo struct {
	SourceID   string // ID в opencode.json
	TargetID   string // ID провайдера в ARES (models.json / provider_keys)
	Name       string // отображаемое имя
	API        string // openai / anthropic
	BaseURL    string // маскированный URL для показа
	ModelCount int
	IsNew      bool   // новый для ARES (нет ни встроенного пресета, ни текущего models.json)
	KeyKind    string // "db" | "env" | "existing" | "none"
	KeyEnvName string // имя env-переменной (безопасно)
	Note       string // локализованная заметка (без секретов)
}

// OpenCodeImportPlan — результат PreviewOpenCodeImport: публичное превью без секретов
// + приватные патчи и ключи для ApplyOpenCodeImport.
type OpenCodeImportPlan struct {
	SourcePath string
	Providers  []OpenCodeImportProviderInfo
	Warnings   []string

	sourceSHA256    string
	providerPatches map[string]map[string]any
	dbKeys          map[string]string
}

// KeyStoreCount возвращает число литеральных ключей плана, которые будут сохранены
// в зашифрованный provider_keys при Apply (сами ключи в плане не экспортируются).
func (p *OpenCodeImportPlan) KeyStoreCount() int {
	if p == nil {
		return 0
	}
	return len(p.dbKeys)
}

// String — безопасное представление для %v/%+v: приватные dbKeys не печатаются.
func (p *OpenCodeImportPlan) String() string {
	if p == nil {
		return "OpenCodeImportPlan(nil)"
	}
	return fmt.Sprintf("OpenCodeImportPlan{source:%q, providers:%d, keys:%d, warnings:%d}",
		p.SourcePath, len(p.Providers), len(p.dbKeys), len(p.Warnings))
}

// GoString — безопасное представление для %#v: приватные dbKeys не печатаются.
func (p *OpenCodeImportPlan) GoString() string {
	return p.String()
}

// OpenCodeImportResult — итог ApplyOpenCodeImport (без секретов).
type OpenCodeImportResult struct {
	Imported       int      `json:"imported"`
	ProviderIDs    []string `json:"provider_ids"`
	KeyStoredCount int      `json:"key_stored_count"`
}

type ocFile struct {
	Provider map[string]ocProvider `json:"provider"`
	Model    string                `json:"model"`
}

type ocProvider struct {
	Name     string             `json:"name"`
	NPM      string             `json:"npm"`
	Disabled bool               `json:"disabled"`
	Options  ocProviderOptions  `json:"options"`
	APIKey   string             `json:"apiKey"`
	Models   map[string]ocModel `json:"models"`
}

type ocProviderOptions struct {
	BaseURL    string            `json:"baseURL"`
	BaseURLAlt string            `json:"baseUrl"`
	APIKey     string            `json:"apiKey"`
	Headers    map[string]string `json:"headers"`
}

type ocModel struct {
	Name  string `json:"name"`
	Limit *struct {
		Context int `json:"context"`
		Output  int `json:"output"`
	} `json:"limit"`
	Cost *struct {
		Input           float64  `json:"input"`
		Output          float64  `json:"output"`
		CacheRead       *float64 `json:"cache_read"`
		CacheReadCamel  *float64 `json:"cacheRead"`
		CacheWrite      *float64 `json:"cache_write"`
		CacheWriteCamel *float64 `json:"cacheWrite"`
	} `json:"cost"`
}

// stripJSONC удаляет // и /* */ комментарии и висячие запятые вне строк, сохраняя
// длину/переводы строк (комментарии заменяются пробелами), строки не меняются.
func stripJSONC(input []byte) []byte {
	out := append([]byte(nil), input...)
	// Проход 1: комментарии → пробелы (переводы строк сохраняются).
	inString := false
	escaped := false
	for i := 0; i < len(out); i++ {
		b := out[i]
		if inString {
			if escaped {
				escaped = false
			} else if b == '\\' {
				escaped = true
			} else if b == '"' {
				inString = false
			}
			continue
		}
		if b == '"' {
			inString = true
			continue
		}
		if b == '/' && i+1 < len(out) {
			switch out[i+1] {
			case '/':
				j := i + 2
				for j < len(out) && out[j] != '\n' && out[j] != '\r' {
					out[j] = ' '
					j++
				}
				out[i], out[i+1] = ' ', ' '
				i++
				continue
			case '*':
				out[i], out[i+1] = ' ', ' '
				j := i + 2
				closed := false
				for j < len(out) {
					if out[j] == '*' && j+1 < len(out) && out[j+1] == '/' {
						out[j], out[j+1] = ' ', ' '
						j += 2
						closed = true
						break
					}
					if out[j] != '\n' && out[j] != '\r' {
						out[j] = ' '
					}
					j++
				}
				if !closed {
					return out
				}
				i = j - 1
				continue
			}
		}
	}
	// Проход 2: висячие запятые перед } или ] → пробел.
	inString = false
	escaped = false
	for i := 0; i < len(out); i++ {
		b := out[i]
		if inString {
			if escaped {
				escaped = false
			} else if b == '\\' {
				escaped = true
			} else if b == '"' {
				inString = false
			}
			continue
		}
		if b == '"' {
			inString = true
			continue
		}
		if b == ',' {
			j := i + 1
			for j < len(out) && (out[j] == ' ' || out[j] == '\t' || out[j] == '\n' || out[j] == '\r') {
				j++
			}
			if j < len(out) && (out[j] == '}' || out[j] == ']') {
				out[i] = ' '
			}
		}
	}
	return out
}

func openCodeLang(r *Runtime) string {
	lang := i18n.Normalize(r.Config.Lang)
	if lang == "" {
		lang = i18n.Lang()
	}
	return lang
}

func sanitizeImportError(err error) error {
	if err == nil {
		return nil
	}
	return errors.New(security.MaskURLSecrets(security.Redact(err.Error())))
}

// PreviewOpenCodeImport читает и разбирает opencode.json (JSONC), строит план импорта
// и валидирует будущий models.json через providers.BuildMergedModelsJSON. Ничего не пишет
// ни на диск, ни в БД; в плане/предупреждениях нет секретов.
func (r *Runtime) PreviewOpenCodeImport(path string) (*OpenCodeImportPlan, error) {
	if r == nil {
		return nil, errors.New("app: нет рантайма")
	}
	lang := openCodeLang(r)
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, errors.New(i18n.T(lang, "tui.providers.importPathRequired"))
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, sanitizeImportError(err)
	}
	if info.IsDir() {
		return nil, errors.New(i18n.T(lang, "tui.providers.importNotFile", path))
	}
	if info.Size() > maxOpenCodeFileSize {
		return nil, errors.New(i18n.T(lang, "tui.providers.importTooLarge"))
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, sanitizeImportError(err)
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxOpenCodeFileSize+1))
	_ = f.Close()
	if err != nil {
		return nil, sanitizeImportError(err)
	}
	if len(raw) > maxOpenCodeFileSize {
		return nil, errors.New(i18n.T(lang, "tui.providers.importTooLarge"))
	}
	cleaned := stripJSONC(raw)
	var oc ocFile
	if err := json.Unmarshal(cleaned, &oc); err != nil {
		return nil, errors.New(i18n.T(lang, "tui.providers.importParseError", security.MaskURLSecrets(err.Error())))
	}
	if len(oc.Provider) == 0 {
		return nil, errors.New(i18n.T(lang, "tui.providers.importNoProviders"))
	}

	effectiveList, err := providers.Load(r.SettingsDir)
	if err != nil {
		return nil, sanitizeImportError(err)
	}
	effectiveByID := map[string]providers.Provider{}
	for _, p := range effectiveList {
		effectiveByID[p.ID] = p
	}
	builtinByID := map[string]providers.Provider{}
	for _, p := range providers.Presets() {
		builtinByID[p.ID] = p
	}

	sum := sha256.Sum256(raw)
	plan := &OpenCodeImportPlan{
		SourcePath:      path,
		sourceSHA256:    hex.EncodeToString(sum[:]),
		providerPatches: map[string]map[string]any{},
		dbKeys:          map[string]string{},
	}
	usedIDs := map[string]bool{}
	sourceIDs := make([]string, 0, len(oc.Provider))
	for id := range oc.Provider {
		sourceIDs = append(sourceIDs, id)
	}
	sort.Strings(sourceIDs)

	for _, ocID := range sourceIDs {
		entry := oc.Provider[ocID]
		if entry.Disabled {
			plan.Warnings = append(plan.Warnings, i18n.T(lang, "tui.providers.importWarnDisabled", ocID))
			continue
		}
		targetID := uniqueImportProviderID(importProviderID(ocID), usedIDs)
		if targetID == "" {
			plan.Warnings = append(plan.Warnings, i18n.T(lang, "tui.providers.importWarnBadID", ocID))
			continue
		}
		npmLower := strings.ToLower(strings.TrimSpace(entry.NPM))
		api := "openai"
		if strings.Contains(npmLower, "anthropic") || strings.EqualFold(strings.TrimSpace(ocID), "anthropic") || targetID == "anthropic" {
			api = "anthropic"
		}
		baseURL := strings.TrimSpace(entry.Options.BaseURL)
		if baseURL == "" {
			baseURL = strings.TrimSpace(entry.Options.BaseURLAlt)
		}
		if baseURL != "" {
			if !validImportBaseURL(baseURL) {
				plan.Warnings = append(plan.Warnings, i18n.T(lang, "tui.providers.importWarnBadBaseURL", ocID))
				continue
			}
		}
		existingFields, err := providers.ExistingProviderFields(r.SettingsDir, targetID)
		if err != nil {
			return nil, sanitizeImportError(err)
		}
		existingBase := ""
		if rawBase, ok := existingFields["baseUrl"]; ok {
			var s string
			if json.Unmarshal(rawBase, &s) == nil {
				existingBase = strings.TrimSpace(s)
			}
		}
		builtin, hasBuiltin := builtinByID[targetID]
		eff, hasEffective := effectiveByID[targetID]
		if baseURL == "" && !hasBuiltin && existingBase == "" {
			if !hasEffective || strings.TrimSpace(eff.BaseURL) == "" {
				plan.Warnings = append(plan.Warnings, i18n.T(lang, "tui.providers.importWarnNoBaseURL", ocID))
				continue
			}
		}
		patch := map[string]any{"api": api}
		if name := strings.TrimSpace(entry.Name); name != "" {
			patch["name"] = name
		}
		if baseURL != "" {
			patch["baseUrl"] = baseURL
		}

		// Заголовки: {env:VAR} → ${VAR} (формат ARES), литеральные секретные заголовки не пишем.
		headers := map[string]string{}
		headerNames := make([]string, 0, len(entry.Options.Headers))
		for name := range entry.Options.Headers {
			headerNames = append(headerNames, name)
		}
		sort.Strings(headerNames)
		for _, name := range headerNames {
			hname := strings.TrimSpace(name)
			if hname == "" || strings.ContainsAny(hname, " \t\r\n:") {
				continue
			}
			val := ocEnvAnyRe.ReplaceAllString(entry.Options.Headers[name], `${$1}`)
			if strings.ContainsAny(val, "\r\n") {
				continue
			}
			if strings.TrimSpace(val) == "" {
				continue
			}
			if isSecretHeaderName(hname) && !headerValueIsPureTemplate(val) {
				plan.Warnings = append(plan.Warnings, i18n.T(lang, "tui.providers.importWarnHeaderSecret", hname, ocID))
				continue
			}
			headers[hname] = val
		}
		if len(headers) > 0 {
			patch["headers"] = headers
		}

		// Ключ провайдера: литерал → только в provider_keys (dbKeys), {env:VAR} → keyEnvs.
		rawKey := strings.TrimSpace(entry.Options.APIKey)
		if rawKey == "" {
			rawKey = strings.TrimSpace(entry.APIKey)
		}
		envNames := map[string]bool{}
		if existing, ok := existingFields["keyEnvs"]; ok {
			var list []string
			if json.Unmarshal(existing, &list) == nil {
				for _, name := range list {
					if n := strings.TrimSpace(name); n != "" {
						envNames[n] = true
					}
				}
			}
		}
		addedEnv := false
		keyKind, keyEnvName := "", ""
		switch {
		case rawKey == "":
			// пусто — определим источник ниже (existing/env/none)
		case ocKeyEnvRe.MatchString(rawKey):
			name := ocKeyEnvRe.FindStringSubmatch(rawKey)[1]
			if !envNames[name] {
				envNames[name] = true
				addedEnv = true
			}
			keyKind, keyEnvName = "env", name
		case strings.HasPrefix(rawKey, "{") && strings.HasSuffix(rawKey, "}"):
			plan.Warnings = append(plan.Warnings, i18n.T(lang, "tui.providers.importWarnKeyRef", ocID))
		default:
			plan.dbKeys[targetID] = rawKey
			keyKind = "db"
		}
		if len(envNames) > 0 && (addedEnv || existingHasField(existingFields, "keyEnvs") == false) {
			list := make([]string, 0, len(envNames))
			for name := range envNames {
				list = append(list, name)
			}
			sort.Strings(list)
			patch["keyEnvs"] = list
		}
		if keyKind == "" {
			envList := make([]string, 0, 4)
			if hasEffective {
				envList = append(envList, eff.KeyEnvList()...)
			}
			if hasBuiltin {
				envList = append(envList, builtin.KeyEnvList()...)
			}
			envList = append(envList, sortedKeysOf(envNames)...)
			seenEnv := map[string]bool{}
			for _, n := range envList {
				n = strings.TrimSpace(n)
				if n == "" || seenEnv[n] {
					continue
				}
				seenEnv[n] = true
				if keyEnvName == "" {
					keyEnvName = n
				}
			}
			if keyEnvName != "" {
				keyKind = "env"
			} else if summaries, err := r.ProviderKeySummaries(targetID); err == nil && len(summaries) > 0 {
				keyKind = "existing"
			} else {
				keyKind = "none"
			}
		}

		// Модели: context/maxTokens/cost (USD за 1 млн токенов — единицы models.dev/OpenCode).
		modelIDs := make([]string, 0, len(entry.Models))
		for mid := range entry.Models {
			modelIDs = append(modelIDs, mid)
		}
		sort.Strings(modelIDs)
		models := make([]any, 0, len(modelIDs))
		for _, mid := range modelIDs {
			m := entry.Models[mid]
			id := strings.TrimSpace(mid)
			if id == "" {
				continue
			}
			item := map[string]any{"id": id}
			if desc := strings.TrimSpace(m.Name); desc != "" {
				item["desc"] = desc
			}
			if m.Limit != nil {
				if m.Limit.Context > 0 {
					item["context"] = m.Limit.Context
				}
				if m.Limit.Output > 0 {
					item["maxTokens"] = m.Limit.Output
				}
			}
			if m.Cost != nil {
				cost := map[string]any{}
				if m.Cost.Input > 0 {
					cost["input"] = m.Cost.Input
				}
				if m.Cost.Output > 0 {
					cost["output"] = m.Cost.Output
				}
				cacheRead := m.Cost.CacheRead
				if cacheRead == nil {
					cacheRead = m.Cost.CacheReadCamel
				}
				if cacheRead != nil && *cacheRead > 0 {
					cost["cacheRead"] = *cacheRead
				}
				cacheWrite := m.Cost.CacheWrite
				if cacheWrite == nil {
					cacheWrite = m.Cost.CacheWriteCamel
				}
				if cacheWrite != nil && *cacheWrite > 0 {
					cost["cacheWrite"] = *cacheWrite
				}
				if len(cost) > 0 {
					item["cost"] = cost
				}
			}
			models = append(models, item)
		}
		defaultModel := ""
		if top := strings.TrimSpace(oc.Model); top != "" {
			if prefix, rest, ok := strings.Cut(top, "/"); ok && strings.EqualFold(prefix, ocID) && strings.TrimSpace(rest) != "" {
				defaultModel = strings.TrimSpace(rest)
			}
		}
		if len(models) == 0 {
			if defaultModel == "" && hasEffective && strings.TrimSpace(eff.DefaultModel) != "" {
				defaultModel = strings.TrimSpace(eff.DefaultModel)
			}
			if defaultModel == "" && hasBuiltin && strings.TrimSpace(builtin.DefaultModel) != "" {
				defaultModel = strings.TrimSpace(builtin.DefaultModel)
			}
			if defaultModel != "" {
				models = append(models, map[string]any{"id": defaultModel})
			} else if !hasBuiltin && !hasEffective {
				plan.Warnings = append(plan.Warnings, i18n.T(lang, "tui.providers.importWarnNoModels", ocID))
				continue
			}
		} else if defaultModel == "" {
			if first, ok := models[0].(map[string]any); ok {
				if id, ok := first["id"].(string); ok {
					defaultModel = id
				}
			}
		}
		modelCount := len(models)
		if modelCount > 0 {
			patch["models"] = models
		} else if hasEffective {
			modelCount = len(eff.Models)
		} else if hasBuiltin {
			modelCount = len(builtin.Models)
		}
		if defaultModel != "" && modelCount > 0 {
			patch["defaultModel"] = defaultModel
		}
		usedIDs[targetID] = true
		plan.providerPatches[targetID] = patch

		displayBase := baseURL
		if displayBase == "" {
			if hasEffective {
				displayBase = eff.BaseURL
			} else if hasBuiltin {
				displayBase = builtin.BaseURL
			}
		}
		name := strings.TrimSpace(entry.Name)
		if name == "" {
			if hasEffective && strings.TrimSpace(eff.Name) != "" {
				name = eff.Name
			} else if hasBuiltin && strings.TrimSpace(builtin.Name) != "" {
				name = builtin.Name
			} else {
				name = targetID
			}
		}
		note := ""
		if keyKind == "none" {
			note = i18n.T(lang, "tui.providers.importNoteNoKey")
		}
		plan.Providers = append(plan.Providers, OpenCodeImportProviderInfo{
			SourceID:   ocID,
			TargetID:   targetID,
			Name:       name,
			API:        api,
			BaseURL:    security.MaskURLSecrets(displayBase),
			ModelCount: modelCount,
			IsNew:      !hasEffective,
			KeyKind:    keyKind,
			KeyEnvName: keyEnvName,
			Note:       note,
		})
	}
	sort.Slice(plan.Providers, func(i, j int) bool { return plan.Providers[i].TargetID < plan.Providers[j].TargetID })
	if len(plan.Providers) > 0 {
		if _, err := providers.BuildMergedModelsJSON(r.SettingsDir, plan.providerPatches); err != nil {
			return nil, sanitizeImportError(err)
		}
	}
	return plan, nil
}

func existingHasField(fields map[string]json.RawMessage, name string) bool {
	raw, ok := fields[name]
	return ok && len(raw) > 0 && string(raw) != "null"
}

func sortedKeysOf(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func validImportBaseURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	return (scheme == "http" || scheme == "https") && strings.TrimSpace(u.Host) != ""
}

// importProviderID нормализует ID OpenCode в validProviderID slug.
func importProviderID(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	lastDash := false
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_':
			b.WriteRune(r)
			lastDash = false
		default:
			if !lastDash && b.Len() > 0 {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	out := strings.Trim(b.String(), "-_")
	if len(out) > 64 {
		out = strings.Trim(out[:64], "-_")
	}
	if out == "custom" {
		out = "custom-import"
	}
	if !providers.ValidProviderID(out) {
		return ""
	}
	return out
}

func uniqueImportProviderID(base string, used map[string]bool) string {
	if base == "" {
		return ""
	}
	if !used[base] {
		return base
	}
	for n := 2; ; n++ {
		suffix := fmt.Sprintf("-%d", n)
		head := base
		if len(head)+len(suffix) > 64 {
			head = strings.TrimRight(head[:64-len(suffix)], "-_")
		}
		candidate := head + suffix
		if !providers.ValidProviderID(candidate) {
			continue
		}
		if !used[candidate] {
			return candidate
		}
	}
}

// ApplyOpenCodeImport применяет план: проверяет неизменность исходного файла (sha256),
// пересобирает и валидирует merged models.json, атомарно пишет его (0600, откат при
// ошибке), сохраняет литеральные ключи в зашифрованный provider_keys (SaveProviderKey)
// и живо обновляет ключи ролей (RefreshProviderKeys). Литеральные ключи никогда не
// попадают в models.json/результат.
func (r *Runtime) ApplyOpenCodeImport(plan *OpenCodeImportPlan) (*OpenCodeImportResult, error) {
	if r == nil {
		return nil, errors.New("app: нет рантайма")
	}
	lang := openCodeLang(r)
	if plan == nil {
		return nil, errors.New(i18n.T(lang, "tui.providers.importNothing"))
	}
	if len(plan.Providers) == 0 || len(plan.providerPatches) == 0 {
		return nil, errors.New(i18n.T(lang, "tui.providers.importNothing"))
	}
	raw, err := os.ReadFile(plan.SourcePath)
	if err != nil {
		return nil, sanitizeImportError(err)
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != plan.sourceSHA256 {
		return nil, errors.New(i18n.T(lang, "tui.providers.importChanged"))
	}
	merged, err := providers.BuildMergedModelsJSON(r.SettingsDir, plan.providerPatches)
	if err != nil {
		return nil, sanitizeImportError(err)
	}
	if err := os.MkdirAll(r.SettingsDir, 0o755); err != nil {
		return nil, sanitizeImportError(err)
	}
	modelsPath := filepath.Join(r.SettingsDir, "models.json")
	oldBytes, readErr := os.ReadFile(modelsPath)
	oldExisted := readErr == nil
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		return nil, sanitizeImportError(readErr)
	}
	restoreModels := func() {
		if oldExisted {
			_ = fsutil.WriteFileAtomic(modelsPath, oldBytes, 0o600)
		} else {
			_ = os.Remove(modelsPath)
		}
	}
	if err := fsutil.WriteFileAtomic(modelsPath, merged, 0o600); err != nil {
		return nil, sanitizeImportError(err)
	}
	if _, err := providers.Load(r.SettingsDir); err != nil {
		restoreModels()
		return nil, sanitizeImportError(err)
	}
	keyIDs := make([]string, 0, len(plan.dbKeys))
	for id := range plan.dbKeys {
		keyIDs = append(keyIDs, id)
	}
	sort.Strings(keyIDs)
	stored := 0
	for _, id := range keyIDs {
		secret := strings.TrimSpace(plan.dbKeys[id])
		if secret == "" {
			continue
		}
		security.RegisterSecret(secret)
		if _, err := r.SaveProviderKey(id, "", secret); err != nil {
			restoreModels()
			_ = r.RefreshProviderKeys()
			return nil, sanitizeImportError(err)
		}
		stored++
	}
	if err := r.RefreshProviderKeys(); err != nil {
		restoreModels()
		_ = r.RefreshProviderKeys()
		return nil, sanitizeImportError(err)
	}
	ids := make([]string, 0, len(plan.Providers))
	for _, p := range plan.Providers {
		ids = append(ids, p.TargetID)
	}
	sort.Strings(ids)
	return &OpenCodeImportResult{Imported: len(plan.Providers), ProviderIDs: ids, KeyStoredCount: stored}, nil
}
