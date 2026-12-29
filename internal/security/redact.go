// Package security маскирует секреты (API-ключи) в выводе тулов, событиях и сохраняемых сообщениях.
package security

import (
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
)

var (
	secretEnvRe = regexp.MustCompile(`^[A-Z][A-Z0-9_]*_API_KEY$`)
	tokenEnvRe  = regexp.MustCompile(`^[A-Z][A-Z0-9_]*_TOKEN$`)
)

const (
	minSecretLength = 4
	// _TOKEN прячется только от 12 символов и с буквой: иначе BUILD_TOKEN=20261227 маскировал бы числа.
	minTokenLength = 12
	mask           = "***"
)

func hasASCIILetter(s string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i]; (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
			return true
		}
	}
	return false
}

// envSecretValue возвращает значение секретной env-переменной, если имя и значение подходят под правила маскировки.
func envSecretValue(name, value string) (string, bool) {
	secret := strings.TrimSpace(value)
	if secretEnvRe.MatchString(name) {
		if len(secret) >= minSecretLength {
			return secret, true
		}
		return "", false
	}
	if tokenEnvRe.MatchString(name) && len(secret) >= minTokenLength && hasASCIILetter(secret) {
		return secret, true
	}
	return "", false
}

var (
	registeredSecretsMu sync.RWMutex
	registeredSecrets   = map[string]struct{}{}
)

// RegisterSecret запоминает секрет (например, расшифрованный из provider_keys),
// чтобы Redact/SecretValues маскировали его в выводе. Пустые значения и короче minSecretLength игнорируются.
func RegisterSecret(secret string) {
	if len(strings.TrimSpace(secret)) < minSecretLength {
		return
	}
	registeredSecretsMu.Lock()
	registeredSecrets[secret] = struct{}{}
	registeredSecretsMu.Unlock()
}

func registeredSecretValues() []string {
	registeredSecretsMu.RLock()
	out := make([]string, 0, len(registeredSecrets))
	for s := range registeredSecrets {
		out = append(out, s)
	}
	registeredSecretsMu.RUnlock()
	return out
}

func sortSecrets(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, v := range values {
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool {
		if len(out[i]) != len(out[j]) {
			return len(out[i]) > len(out[j])
		}
		return out[i] < out[j]
	})
	return out
}

// SecretValues возвращает значения ключей из окружения процесса: *_API_KEY (от 4 символов),
// *_TOKEN (от 12 символов и с буквой), а также зарегистрированные через RegisterSecret секреты.
func SecretValues() []string {
	values := append(SecretValuesFrom(os.Environ()), registeredSecretValues()...)
	return sortSecrets(values)
}

// SecretValuesFrom — то же по срезу вида "KEY=VALUE" (для тестов).
// Длинные значения идут раньше коротких, чтобы не оставить хвост вложенного секрета.
func SecretValuesFrom(environ []string) []string {
	seen := map[string]struct{}{}
	for _, kv := range environ {
		name, value, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		// На Windows имена переменных окружения могут прийти в нижнем/смешанном регистре.
		if secret, ok := envSecretValue(strings.ToUpper(name), value); ok {
			seen[secret] = struct{}{}
		}
	}
	out := make([]string, 0, len(seen))
	for v := range seen {
		out = append(out, v)
	}
	return sortSecrets(out)
}

// RedactWith маскирует переданные секреты в тексте.
func RedactWith(text string, secrets []string) string {
	for _, secret := range secrets {
		if secret != "" {
			text = strings.ReplaceAll(text, secret, mask)
		}
	}
	return text
}

// Redact маскирует секреты из текущего окружения.
func Redact(text string) string {
	return RedactWith(text, SecretValues())
}

// urlUserInfoRe маскирует userinfo после схемы с одним и более слэшами:
// http://user:pass@, http:/token@, http:///token@. Схема ≥2 символов — буквы дисков (C:/) не задеваются.
var urlUserInfoRe = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]+:/+)([^/@\s]+)@`)

// urlSchemelessRe маскирует userinfo у URL без схемы ("://user:pass@host", ":/token@host").
// Граница перед ":" (не буква/цифра схемы) сохраняет пути вида C:/foo@bar и середину нормальных URL.
var urlSchemelessRe = regexp.MustCompile(`(^|[^A-Za-z0-9+.-])(:/+)([^/@\s]+)@`)

// urlCredRe маскирует пары user:pass@ без схемы и слэшей ("user:pass@host/x").
// Обычный email (без двоеточия перед @), mailto:-ссылки и пути Windows не задеваются.
var urlCredRe = regexp.MustCompile(`(?i)(mailto:)?[^/@\s:"\\]+:[^/@\s"\\]*@`)

// MaskURL маскирует credentials в URL (https://user:token@host/... → https://***@host/...).
func MaskURL(raw string) string {
	raw = urlUserInfoRe.ReplaceAllString(raw, "${1}***@")
	raw = urlSchemelessRe.ReplaceAllString(raw, "${1}${2}***@")
	return urlCredRe.ReplaceAllStringFunc(raw, func(m string) string {
		if strings.HasPrefix(strings.ToLower(m), "mailto:") {
			return m
		}
		return mask + "@"
	})
}

// MaskURLs маскирует credentials во всех URL внутри текста (вывод git и т.п.).
func MaskURLs(text string) string {
	return MaskURL(text)
}

// urlSecretQueryKeys — имена query-параметров URL, значения которых считаются секретами.
var urlSecretQueryKeys = map[string]bool{
	"key": true, "api_key": true, "apikey": true, "api-key": true, "token": true,
	"access_token": true, "auth_token": true, "authorization": true, "password": true,
	"secret": true, "sig": true, "signature": true,
}

// urlQuerySegmentRe находит query/fragment-сегменты текста: от '?' или '#' до разделителя
// (пробел, кавычки, угловые скобки). Позволяет обработать ВСЕ сегменты, а не только первый '?'.
var urlQuerySegmentRe = regexp.MustCompile(`[?#][^\s"'<>]*`)

// MaskURLSecrets — безопасный для показа в ошибках/логах URL: маскирует userinfo (MaskURL),
// значения секретных query- и fragment-параметров (key/api_key/apikey/api-key/token/access_token/
// auth_token/authorization/password/secret/sig/signature → ***) во всех сегментах текста,
// начинающихся с '?' или '#' (в том числе вложенных в значения параметров), и прогоняет
// результат через Redact (зарегистрированные секреты и env-ключи). Никогда не возвращает сырые
// секреты и не паникует. Порядок и кодировка несекретных параметров (api-version и т.п.)
// сохраняются; сегменты без секретных параметров остаются без изменений.
func MaskURLSecrets(raw string) string {
	return Redact(maskURLQuerySecrets(MaskURL(raw)))
}

// maskURLQuerySecrets маскирует секретные параметры во всех query/fragment-сегментах текста.
func maskURLQuerySecrets(text string) string {
	if !strings.ContainsAny(text, "?#") {
		return text
	}
	return urlQuerySegmentRe.ReplaceAllStringFunc(text, maskQuerySegment)
}

// maskQuerySegment маскирует значения секретных параметров одного сегмента (ведущий '?'/'#'
// и содержимое до разделителя). Следующий '#' внутри сегмента отделяет fragment и
// обрабатывается как отдельный сегмент (со своим '#'); значения с вложенным '?'
// (например ?next=https://a/?token=x) обрабатываются рекурсивно. Аргумент рекурсии каждый
// раз строго короче, поэтому зацикливание невозможно.
func maskQuerySegment(seg string) string {
	if len(seg) < 2 || (seg[0] != '?' && seg[0] != '#') {
		return seg
	}
	body, frag := seg[1:], ""
	if j := strings.IndexByte(body, '#'); j >= 0 {
		body, frag = body[:j], body[j:]
	}
	out := maskQueryParams(body)
	if frag != "" {
		out += maskQuerySegment(frag)
	}
	return seg[:1] + out
}

// maskQueryParams маскирует значения секретных параметров в списке "a=1&b=2" (без ведущего
// '?'/'#'). Порядок, кодировка имён и значения несекретных параметров сохраняются;
// значение со вложенным '?' (URL внутри параметра) обрабатывается рекурсивно.
func maskQueryParams(list string) string {
	if list == "" {
		return list
	}
	parts := strings.Split(list, "&")
	changed := false
	for idx, part := range parts {
		name, value, hasEq := strings.Cut(part, "=")
		decoded, err := url.QueryUnescape(name)
		if err != nil {
			decoded = name
		}
		if hasEq && strings.ContainsRune(value, '?') {
			if safe := maskURLQuerySecrets(value); safe != value {
				parts[idx] = name + "=" + safe
				changed = true
			}
		}
		if hasEq && urlSecretQueryKeys[strings.ToLower(decoded)] {
			parts[idx] = name + "=" + mask
			changed = true
		}
	}
	if !changed {
		return list
	}
	return strings.Join(parts, "&")
}

// RedactAny рекурсивно маскирует секреты в строках внутри JSON-подобных значений.
func RedactAny(value any) any {
	return RedactAnyWith(value, SecretValues())
}

// RedactAnyWith — то же с явным списком секретов.
func RedactAnyWith(value any, secrets []string) any {
	switch v := value.(type) {
	case string:
		return RedactWith(v, secrets)
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = RedactAnyWith(item, secrets)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			out[key] = RedactAnyWith(item, secrets)
		}
		return out
	default:
		return value
	}
}
