// Package setup — мастер подключения LLM: интерактивные вопросы и запись/обновление настроек
// в SQLite-базе ares.db в каталоге настроек (обычно ~/.ares).
package setup

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"ares/internal/config"
	"ares/internal/i18n"
	"ares/internal/providers"
	"ares/internal/roles"
	"ares/internal/security"
	"ares/internal/settings"
)

const (
	DefaultOpenAIBaseURL    = "https://api.deepseek.com"
	DefaultOpenAIModel      = "deepseek-flash"
	DefaultAnthropicBaseURL = roles.DefaultAnthropicBaseURL
	DefaultAnthropicModel   = roles.DefaultAnthropicModel
)

// Options — значения из флагов `ares setup` (пустые строки = не заданы).
type Options struct {
	Provider           string
	BaseURL            string
	Model              string
	APIKey             string
	HasAPIKey          bool
	ReasoningEffort    string
	HasReasoningEffort bool
	// Lang — язык ARES (en|ru); пусто = спросить (интерактивно) / из базы настроек / ARES_LANG / en.
	Lang string
	// Yes — не задавать вопросов: недостающее берётся из базы настроек или по умолчанию.
	Yes bool
}

// Answers — итоговые значения, записанные в базу настроек.
// ClearAPIKey/ClearReasoningEffort означают явную очистку: существующая строка ключа заменяется
// пустым значением (а не «не трогать»).
type Answers struct {
	Provider             string
	BaseURL              string
	Model                string
	APIKey               string
	ReasoningEffort      string
	Lang                 string
	ClearAPIKey          bool
	ClearReasoningEffort bool
}

func dotEnvPath(rootDir string) string {
	return filepath.Join(rootDir, ".env")
}

// IsEmptySettings: в базе настроек нет ни одной строки, а legacy .env отсутствует, пуст
// (size 0) или не содержит ни одной пары KEY=VALUE (только комментарии/пробелы).
func IsEmptySettings(rootDir string) (bool, error) {
	dbPath := config.SettingsDBPath(rootDir)
	if _, err := os.Stat(dbPath); err == nil {
		db, err := settings.Open(dbPath)
		if err != nil {
			return false, err
		}
		all, allErr := db.All()
		hasKeys, keyErr := db.HasProviderKeys("")
		_ = db.Close()
		if allErr != nil {
			return false, allErr
		}
		if keyErr != nil {
			return false, keyErr
		}
		if len(all) > 0 || hasKeys {
			return false, nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	path := dotEnvPath(rootDir)
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return true, nil
		}
		return false, err
	}
	if info.IsDir() {
		return false, errors.New(i18n.T(i18n.Lang(), "setup.error.dir", path))
	}
	if info.Size() == 0 {
		return true, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	return len(config.ParseDotEnv(string(data))) == 0, nil
}

func defaultBaseFor(provider string) string {
	if provider == config.ProviderAnthropic {
		return DefaultAnthropicBaseURL
	}
	return DefaultOpenAIBaseURL
}

func defaultModelFor(provider string) string {
	if provider == config.ProviderAnthropic {
		return DefaultAnthropicModel
	}
	return DefaultOpenAIModel
}

// readExisting читает сохранённые настройки из базы; если база пуста/отсутствует —
// фолбэк на legacy .env в каталоге настроек (он будет перенесён в базу при записи).
func readExisting(rootDir string) (map[string]string, error) {
	dbPath := config.SettingsDBPath(rootDir)
	if _, err := os.Stat(dbPath); err == nil {
		db, err := settings.Open(dbPath)
		if err != nil {
			return nil, err
		}
		all, allErr := db.All()
		_ = db.Close()
		if allErr != nil {
			return nil, allErr
		}
		if len(all) > 0 {
			return all, nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	data, err := os.ReadFile(dotEnvPath(rootDir))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]string{}, nil
		}
		return nil, err
	}
	return config.ParseDotEnv(string(data)), nil
}

// readStoredActiveKey возвращает активный сохранённый ключ provider_keys для
// provider/baseURL (пусто, если базы нет, ключей нет или ошибка чтения).
func readStoredActiveKey(rootDir, provider, baseURL string) string {
	dbPath := config.SettingsDBPath(rootDir)
	if _, err := os.Stat(dbPath); err != nil {
		return ""
	}
	list, err := providers.Load(rootDir)
	if err != nil {
		list = providers.Presets()
	}
	providerID := "custom"
	if p, ok := providers.MatchIn(list, provider, baseURL); ok {
		providerID = p.ID
	}
	db, err := settings.Open(dbPath)
	if err != nil {
		return ""
	}
	defer db.Close()
	secret, _, ok, err := db.ActiveProviderKey(providerID)
	if err != nil || !ok {
		return ""
	}
	return secret
}

type prompter struct {
	reader *bufio.Reader
	out    io.Writer
}

// ask печатает вопрос и читает строку; EOF трактуется как пустой ответ (значение по умолчанию).
func (p *prompter) ask(prompt string) string {
	_, _ = fmt.Fprint(p.out, prompt)
	line, err := p.reader.ReadString('\n')
	if err != nil && line == "" {
		return ""
	}
	return strings.TrimSpace(line)
}

func normalizeProvider(value string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(value))
	if v == "1" {
		v = config.ProviderOpenAI
	}
	if v == "2" {
		v = config.ProviderAnthropic
	}
	if v == "" {
		return "", nil
	}
	if !config.ValidProvider(v) {
		return "", fmt.Errorf("%s", i18n.T(i18n.Lang(), "setup.error.provider", value))
	}
	return v, nil
}

func normalizeLanguage(value string) (string, bool) {
	v := strings.ToLower(strings.TrimSpace(value))
	switch {
	case v == "en" || strings.HasPrefix(v, "en-") || strings.HasPrefix(v, "en_"):
		return i18n.LangEN, true
	case v == "ru" || strings.HasPrefix(v, "ru-") || strings.HasPrefix(v, "ru_"):
		return i18n.LangRU, true
	}
	return "", false
}

// Run проводит мастер (если interactive и не Yes) и записывает/обновляет настройки в базе ares.db
// в dir — каталоге настроек (обычно ~/.ares). Существующие ключи базы, не относящиеся к
// настраиваемым, сохраняются; legacy .env в dir при пустой базе переносится в неё.
func Run(rootDir string, in io.Reader, out io.Writer, interactive bool, opts Options) (Answers, error) {
	baseLang := i18n.Lang()
	if strings.TrimSpace(rootDir) == "" {
		return Answers{}, errors.New(i18n.T(baseLang, "setup.error.root"))
	}
	existing, err := readExisting(rootDir)
	if err != nil {
		return Answers{}, err
	}
	existingProvider, err := normalizeProvider(existing["ARES_PROVIDER"])
	if err != nil || existingProvider == "" {
		existingProvider = config.ProviderOpenAI
	}
	existingBase := strings.TrimSpace(existing["ARES_BASE_URL"])
	existingModel := strings.TrimSpace(existing["ARES_MODEL"])
	existingKey := strings.TrimSpace(existing["AI_API_KEY"])
	if existingKey == "" {
		existingKey = strings.TrimSpace(existing["ARES_API_KEY"])
	}
	existingEffort := strings.ToLower(strings.TrimSpace(existing["ARES_REASONING_EFFORT"]))

	// Язык: флаг (неизвестный непустой флаг — ошибка) → сохранённые настройки (база/legacy .env) → ARES_LANG → en.
	lang := i18n.LangEN
	if rawLang := strings.TrimSpace(opts.Lang); rawLang != "" {
		l, ok := normalizeLanguage(rawLang)
		if !ok {
			return Answers{}, errors.New(i18n.T(baseLang, "setup.error.lang", opts.Lang))
		}
		lang = l
	} else if l, ok := normalizeLanguage(existing["ARES_LANG"]); ok {
		lang = l
	} else {
		lang = i18n.Lang()
	}

	flagProvider, err := normalizeProvider(opts.Provider)
	if err != nil {
		return Answers{}, errors.New(i18n.T(lang, "setup.error.provider", opts.Provider))
	}
	flagEffort := strings.ToLower(strings.TrimSpace(opts.ReasoningEffort))
	if opts.HasReasoningEffort && !config.ValidReasoningEffort(flagEffort) {
		return Answers{}, errors.New(i18n.T(lang, "setup.error.effort", opts.ReasoningEffort))
	}

	// При смене провайдера флагом не тащим дефолтные base/model старого провайдера.
	if flagProvider != "" && !strings.EqualFold(flagProvider, existingProvider) {
		if existingBase == defaultBaseFor(existingProvider) {
			existingBase = ""
		}
		if existingModel == defaultModelFor(existingProvider) {
			existingModel = ""
		}
	}

	answers := Answers{Lang: lang}
	answers.Provider = flagProvider
	if answers.Provider == "" {
		answers.Provider = existingProvider
	}
	answers.BaseURL = strings.TrimSpace(opts.BaseURL)
	if answers.BaseURL == "" {
		answers.BaseURL = existingBase
	}
	if answers.BaseURL == "" {
		answers.BaseURL = defaultBaseFor(answers.Provider)
	}
	answers.Model = strings.TrimSpace(opts.Model)
	if answers.Model == "" {
		answers.Model = existingModel
	}
	if answers.Model == "" {
		answers.Model = defaultModelFor(answers.Provider)
	}
	if existingKey == "" {
		existingKey = readStoredActiveKey(rootDir, answers.Provider, answers.BaseURL)
	}
	answers.APIKey = existingKey
	if opts.HasAPIKey {
		answers.APIKey = strings.TrimSpace(opts.APIKey)
		answers.ClearAPIKey = answers.APIKey == ""
	}
	answers.ReasoningEffort = existingEffort
	if opts.HasReasoningEffort {
		answers.ReasoningEffort = flagEffort
		answers.ClearReasoningEffort = flagEffort == ""
	}

	if interactive && !opts.Yes {
		p := &prompter{reader: bufio.NewReader(in), out: out}
		// Вопрос про язык — всегда двуязычный; от ответа зависит язык остальных вопросов.
		if opts.Lang == "" {
			for attempt := 0; attempt < 5; attempt++ {
				ans := strings.TrimSpace(p.ask(i18n.T(i18n.LangEN, "setup.ask.language", lang)))
				if ans == "" {
					break
				}
				if l, ok := normalizeLanguage(ans); ok {
					lang = l
					answers.Lang = l
					break
				}
				_, _ = fmt.Fprint(p.out, i18n.T(lang, "setup.ask.languageInvalid", ans))
			}
		}
		tr := func(key string, args ...any) string { return i18n.T(lang, key, args...) }

		currentProvider := answers.Provider
		defaultChoice := "1"
		if currentProvider == config.ProviderAnthropic {
			defaultChoice = "2"
		}
		for attempt := 0; attempt < 5; attempt++ {
			ans := p.ask(tr("setup.ask.provider", defaultChoice))
			if ans == "" {
				break
			}
			normalized, ok := parseProviderChoice(ans)
			if !ok {
				_, _ = fmt.Fprint(p.out, tr("setup.ask.providerInvalid", ans))
				continue
			}
			if normalized != currentProvider {
				if existingBase == "" || existingBase == defaultBaseFor(existingProvider) {
					answers.BaseURL = defaultBaseFor(normalized)
				}
				if existingModel == "" || existingModel == defaultModelFor(existingProvider) {
					answers.Model = defaultModelFor(normalized)
				}
			}
			answers.Provider = normalized
			currentProvider = normalized
			break
		}

		if ans := p.ask(tr("setup.ask.baseURL", security.MaskURL(answers.BaseURL))); ans != "" {
			answers.BaseURL = ans
		}
		if ans := p.ask(tr("setup.ask.model", answers.Model)); ans != "" {
			answers.Model = ans
		}
		keyKey := "setup.ask.apiKeyNone"
		if answers.APIKey != "" {
			keyKey = "setup.ask.apiKeyKeep"
		}
		if ans := p.ask(tr(keyKey)); ans != "" {
			if ans == "-" {
				// Явная очистка существующего ключа (Enter по-прежнему «оставить»).
				answers.APIKey = ""
				answers.ClearAPIKey = true
			} else {
				answers.APIKey = ans
				answers.ClearAPIKey = false
			}
		}
		// Enter на reasoning effort — явно «не задан»: существующее значение очищается.
		if ans := strings.ToLower(strings.TrimSpace(p.ask(tr("setup.ask.effort")))); ans != "" {
			if !config.ValidReasoningEffort(ans) {
				_, _ = fmt.Fprint(p.out, tr("setup.ask.effortInvalid", ans))
				answers.ReasoningEffort = ""
				answers.ClearReasoningEffort = true
			} else {
				answers.ReasoningEffort = ans
				answers.ClearReasoningEffort = false
			}
		} else {
			answers.ReasoningEffort = ""
			answers.ClearReasoningEffort = true
		}
	}

	if !config.ValidProvider(answers.Provider) {
		return Answers{}, errors.New(i18n.T(lang, "setup.error.provider", answers.Provider))
	}
	if !config.ValidReasoningEffort(answers.ReasoningEffort) {
		return Answers{}, errors.New(i18n.T(lang, "setup.error.effort", answers.ReasoningEffort))
	}
	answers.Lang = i18n.Normalize(answers.Lang)
	answers.BaseURL = strings.TrimRight(strings.TrimSpace(answers.BaseURL), "/")
	answers.Model = strings.TrimSpace(answers.Model)

	if err := writeSettingsDB(rootDir, existing, answers); err != nil {
		return Answers{}, err
	}
	return answers, nil
}

func parseProviderChoice(ans string) (string, bool) {
	v := strings.ToLower(strings.TrimSpace(ans))
	switch v {
	case "1", "openai":
		return config.ProviderOpenAI, true
	case "2", "anthropic":
		return config.ProviderAnthropic, true
	}
	return "", false
}

// EnsureConfigured: если база настроек пуста и legacy .env отсутствует/пуст — запускает
// интерактивный мастер (interactive=true) или возвращает понятную ошибку с подсказкой `ares setup`
// (неинтерактивный stdin). Legacy .env с парами при пустой базе импортируется в неё.
// dir — каталог настроек (обычно ~/.ares).
func EnsureConfigured(rootDir string, in io.Reader, out io.Writer, interactive bool) error {
	empty, err := IsEmptySettings(rootDir)
	if err != nil {
		return err
	}
	if !empty {
		return importLegacyDotEnv(rootDir)
	}
	if !interactive {
		return errors.New(i18n.T(i18n.Lang(), "setup.error.dotEnvEmpty"))
	}
	_, err = Run(rootDir, in, out, true, Options{})
	return err
}

// importLegacyDotEnv переносит пары legacy .env в пустую базу настроек (если база уже не пуста — no-op).
func importLegacyDotEnv(dir string) error {
	data, err := os.ReadFile(dotEnvPath(dir))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	legacy := config.ParseDotEnv(string(data))
	if len(legacy) == 0 {
		return nil
	}
	db, err := settings.Open(config.SettingsDBPath(dir))
	if err != nil {
		return err
	}
	defer db.Close()
	all, err := db.All()
	if err != nil {
		return err
	}
	hasKeys, err := db.HasProviderKeys("")
	if err != nil {
		return err
	}
	if len(all) > 0 || hasKeys {
		return nil
	}
	return db.SetMany(legacy)
}

// writeSettingsDB обновляет настраиваемые ключи в базе настроек одной транзакцией (DB.Apply),
// сохраняя остальные строки. Если existing — legacy .env (база была пуста), его пары тоже
// попадают в базу. API-ключ хранится в provider_keys (default активный) для пресета
// provider/baseURL; legacy-строки AI_API_KEY/ARES_API_KEY удаляются.
func writeSettingsDB(rootDir string, existing map[string]string, answers Answers) error {
	db, err := settings.Open(config.SettingsDBPath(rootDir))
	if err != nil {
		return err
	}
	defer db.Close()

	managed := map[string]string{
		"ARES_PROVIDER": answers.Provider,
		"ARES_BASE_URL": answers.BaseURL,
		"ARES_MODEL":    answers.Model,
		"ARES_LANG":     i18n.Normalize(answers.Lang),
	}
	var deletes []string
	if answers.APIKey != "" || answers.ClearAPIKey {
		deletes = append(deletes, "AI_API_KEY", "ARES_API_KEY")
	}
	if answers.ReasoningEffort != "" || answers.ClearReasoningEffort {
		managed["ARES_REASONING_EFFORT"] = answers.ReasoningEffort
	}
	updates := map[string]string{}
	for key, value := range existing {
		updates[key] = value
	}
	for key, value := range managed {
		updates[key] = value
	}
	for _, key := range deletes {
		delete(updates, key)
	}
	if err := db.Apply(updates, deletes); err != nil {
		return err
	}
	if answers.APIKey == "" && !answers.ClearAPIKey {
		return nil
	}
	list, err := providers.Load(rootDir)
	if err != nil {
		list = providers.Presets()
	}
	providerID := "custom"
	if p, ok := providers.MatchIn(list, answers.Provider, answers.BaseURL); ok {
		providerID = p.ID
	}
	keys, err := db.ListProviderKeys(providerID)
	if err != nil {
		return err
	}
	if answers.APIKey == "" {
		for _, k := range keys {
			if _, err := db.DeleteProviderKey(providerID, k.Name); err != nil {
				return err
			}
		}
		return nil
	}
	hasDefault := false
	for _, k := range keys {
		if k.Name == "default" {
			hasDefault = true
			break
		}
	}
	if hasDefault {
		if _, err := db.UpdateProviderKey(providerID, "default", answers.APIKey); err != nil {
			return err
		}
	} else {
		if _, err := db.AddProviderKey(providerID, "default", answers.APIKey); err != nil {
			return err
		}
	}
	return db.SetActiveProviderKey(providerID, "default")
}
