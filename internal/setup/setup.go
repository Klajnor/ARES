// Package setup — мастер подключения LLM: интерактивные вопросы и запись/обновление .env в каталоге настроек (обычно ~/.ares).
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
	"ares/internal/fsutil"
	"ares/internal/i18n"
	"ares/internal/roles"
	"ares/internal/security"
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
	// Lang — язык ARES (en|ru); пусто = спросить (интерактивно) / из существующего .env / ARES_LANG / en.
	Lang string
	// Yes — не задавать вопросов: недостающее берётся из существующего .env или по умолчанию.
	Yes bool
}

// Answers — итоговые значения, записанные в .env.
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

// IsEmptyDotEnv: .env отсутствует, пуст (size 0) или не содержит ни одной пары KEY=VALUE
// (только комментарии/пробелы).
func IsEmptyDotEnv(rootDir string) (bool, error) {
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

func readExisting(rootDir string) map[string]string {
	data, err := os.ReadFile(dotEnvPath(rootDir))
	if err != nil {
		return map[string]string{}
	}
	return config.ParseDotEnv(string(data))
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

// Run проводит мастер (если interactive и не Yes) и записывает/обновляет .env в dir — каталоге настроек (обычно ~/.ares).
// Существующие строки .env, не относящиеся к настраиваемым ключам, сохраняются.
func Run(rootDir string, in io.Reader, out io.Writer, interactive bool, opts Options) (Answers, error) {
	baseLang := i18n.Lang()
	if strings.TrimSpace(rootDir) == "" {
		return Answers{}, errors.New(i18n.T(baseLang, "setup.error.root"))
	}
	existing := readExisting(rootDir)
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

	// Язык: флаг (неизвестный непустой флаг — ошибка) → существующий .env → ARES_LANG → en.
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

	if err := writeDotEnv(rootDir, existing, answers); err != nil {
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

// EnsureConfigured: если .env пуст/отсутствует — запускает интерактивный мастер (interactive=true)
// или возвращает понятную ошибку с подсказкой `ares setup` (неинтерактивный stdin).
// dir — каталог настроек (обычно ~/.ares): .env создаётся в нём (writeDotEnv делает MkdirAll).
func EnsureConfigured(rootDir string, in io.Reader, out io.Writer, interactive bool) error {
	empty, err := IsEmptyDotEnv(rootDir)
	if err != nil {
		return err
	}
	if !empty {
		return nil
	}
	if !interactive {
		return errors.New(i18n.T(i18n.Lang(), "setup.error.dotEnvEmpty"))
	}
	_, err = Run(rootDir, in, out, true, Options{})
	return err
}

// writeDotEnv создаёт .env с комментариями или обновляет нужные ключи в существующем файле,
// сохраняя остальные строки (включая чужие переменные и комментарии).
func writeDotEnv(rootDir string, existing map[string]string, answers Answers) error {
	path := dotEnvPath(rootDir)
	data, err := os.ReadFile(path)
	existed := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	updates := map[string]string{
		"ARES_PROVIDER": answers.Provider,
		"ARES_BASE_URL": answers.BaseURL,
		"ARES_MODEL":    answers.Model,
		"ARES_LANG":     i18n.Normalize(answers.Lang),
	}
	if answers.APIKey != "" || answers.ClearAPIKey {
		updates["AI_API_KEY"] = answers.APIKey
		// Алиас ARES_API_KEY обновляем/очищаем, только если он есть в файле,
		// иначе старый ключ «воскресает» через fallback config.LoadConfig.
		if _, ok := existing["ARES_API_KEY"]; ok {
			updates["ARES_API_KEY"] = answers.APIKey
		}
	}
	if answers.ReasoningEffort != "" || answers.ClearReasoningEffort {
		updates["ARES_REASONING_EFFORT"] = answers.ReasoningEffort
	}

	if !existed || len(strings.TrimSpace(string(data))) == 0 {
		lines := []string{
			"# ARES — local configuration (created by the ares setup wizard). Not tracked by git.",
			"# LLM provider: openai — OpenAI-compatible (DeepSeek/OpenAI/Ollama/other URL), anthropic — Anthropic Messages API",
			"ARES_PROVIDER=" + answers.Provider,
			"# LLM endpoint base URL",
			"ARES_BASE_URL=" + answers.BaseURL,
			"# Default model (for the primary role)",
			"ARES_MODEL=" + answers.Model,
			"# Interface/default prompt language: en | ru",
			"ARES_LANG=" + i18n.Normalize(answers.Lang),
			"# API key (optional: when empty requests go without authentication, e.g. to Ollama)",
		}
		if answers.APIKey != "" {
			lines = append(lines, "AI_API_KEY="+answers.APIKey)
		} else {
			lines = append(lines, "# AI_API_KEY=")
		}
		lines = append(lines, "# Reasoning effort: low | medium | high (optional)")
		if answers.ReasoningEffort != "" {
			lines = append(lines, "ARES_REASONING_EFFORT="+answers.ReasoningEffort)
		} else {
			lines = append(lines, "# ARES_REASONING_EFFORT=")
		}
		if err := os.MkdirAll(rootDir, 0o755); err != nil {
			return err
		}
		return fsutil.WriteFileAtomic(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600)
	}

	// Обновляем существующий файл: заменяем строки нужных ключей, остальные сохраняем.
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	replaced := map[string]bool{}
	for i, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		key, _, ok := strings.Cut(trimmed, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(key), "export "))
		if value, wanted := updates[key]; wanted {
			lines[i] = key + "=" + value
			replaced[key] = true
		}
	}
	order := []string{"ARES_PROVIDER", "ARES_BASE_URL", "ARES_MODEL", "ARES_LANG", "AI_API_KEY", "ARES_API_KEY", "ARES_REASONING_EFFORT"}
	for _, key := range order {
		if value, wanted := updates[key]; wanted && !replaced[key] {
			lines = append(lines, key+"="+value)
		}
	}
	return fsutil.WriteFileAtomic(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600)
}
