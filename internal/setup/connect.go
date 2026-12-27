package setup

import (
	"bufio"
	"io"
	"os"
	"strings"

	"ares/internal/config"
	"ares/internal/i18n"
	"ares/internal/providers"
	"ares/internal/settings"
)

// AnyProviderConnected сообщает, подключён ли хотя бы один LLM-провайдер:
// есть ключ в provider_keys (ares.db), либо в окружении задана переменная KeyEnv/KeyEnvs
// любого пресета, либо задан AI_API_KEY/ARES_API_KEY. env == nil → окружение процесса.
// Любая ошибка чтения трактуется как «не подключён»; файл базы только читается.
func AnyProviderConnected(settingsDir string, env map[string]string) bool {
	if env == nil {
		env = config.OSEnv()
	}
	if strings.TrimSpace(env["AI_API_KEY"]) != "" || strings.TrimSpace(env["ARES_API_KEY"]) != "" {
		return true
	}
	list, err := providers.Load(settingsDir)
	if err != nil {
		list = providers.Presets()
	}
	for _, p := range list {
		for _, name := range p.KeyEnvList() {
			if strings.TrimSpace(env[name]) != "" {
				return true
			}
		}
	}
	if strings.TrimSpace(settingsDir) == "" {
		return false
	}
	dbPath := config.SettingsDBPath(settingsDir)
	if _, err := os.Stat(dbPath); err != nil {
		return false
	}
	db, err := settings.Open(dbPath)
	if err != nil {
		return false
	}
	has, err := db.HasProviderKeys("")
	_ = db.Close()
	return err == nil && has
}

// OfferProviderConnect — необязательный шаг первого запуска: если ни один провайдер не
// подключён, предложить подключить его (выбор провайдера, модели, ключа) через мастер Run.
// Интерактивный отказ и неинтерактивный режим не считаются ошибкой.
func OfferProviderConnect(settingsDir string, in io.Reader, out io.Writer, interactive bool) error {
	if strings.TrimSpace(settingsDir) == "" {
		return nil
	}
	if AnyProviderConnected(settingsDir, nil) {
		return nil
	}
	lang := i18n.Lang()
	if !interactive {
		_, _ = io.WriteString(out, i18n.T(lang, "setup.connect.nonInteractive"))
		return nil
	}
	br := bufio.NewReader(in)
	_, _ = io.WriteString(out, i18n.T(lang, "setup.connect.none")+"\n")
	_, _ = io.WriteString(out, i18n.T(lang, "setup.connect.offer"))
	line, _ := br.ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes", "д", "да":
		// Мастер получает тот же буфер, что и вопрос выше: иначе первая строка потеряется.
		_, err := Run(settingsDir, br, out, true, Options{Lang: lang})
		return err
	}
	_, _ = io.WriteString(out, i18n.T(lang, "setup.connect.hint")+"\n")
	return nil
}
