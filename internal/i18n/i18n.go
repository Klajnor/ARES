// Package i18n — сообщения ARES на английском (по умолчанию) и русском языках.
// Язык задаётся ARES_LANG (en|ru); неизвестное значение → en.
package i18n

import (
	"fmt"
	"os"
	"strings"
)

const (
	LangEN = "en"
	LangRU = "ru"
)

// Normalize приводит язык к "en" или "ru": ru/ru-RU/ru_* → ru, всё остальное → en.
func Normalize(lang string) string {
	l := strings.ToLower(strings.TrimSpace(lang))
	if l == LangRU || strings.HasPrefix(l, "ru-") || strings.HasPrefix(l, "ru_") {
		return LangRU
	}
	return LangEN
}

// FromEnv возвращает язык из map-окружения (ARES_LANG).
func FromEnv(env map[string]string) string {
	if env == nil {
		return LangEN
	}
	return Normalize(env["ARES_LANG"])
}

// Lang возвращает язык из текущего окружения процесса (ARES_LANG), по умолчанию en.
func Lang() string {
	return Normalize(os.Getenv("ARES_LANG"))
}

// T возвращает перевод ключа для языка lang (fallback: ru/en → en → сам ключ).
// Если переданы args, сообщение форматируется через fmt.Sprintf.
func T(lang, key string, args ...any) string {
	l := Normalize(lang)
	msg, ok := catalogs[l][key]
	if !ok {
		msg, ok = catalogs[LangEN][key]
	}
	if !ok {
		return key
	}
	if len(args) > 0 {
		return fmt.Sprintf(msg, args...)
	}
	return msg
}
