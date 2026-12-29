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

// MaskURLSecrets — безопасный для показа в ошибках/логах URL: маскирует userinfo (MaskURL),
// значения секретных query- и fragment-параметров (key/api_key/apikey/api-key/token/access_token/
// auth_token/authorization/password/secret/sig/signature → ***) во всех сегментах текста,
// начинающихся с '?' или '#', включая вложенные '?' внутри fragment (hash-router вида
// #/callback?access_token=...) и значения параметров, а также перенос строки с продолжением
// через '&' (URL, перенесённый по строке в тексте ошибки/превью). Результат прогоняется через
// Redact (зарегистрированные секреты и env-ключи). Никогда не возвращает сырые секреты и не
// паникует. Порядок, кодировка и пробельные символы несекретных параметров (api-version и т.п.)
// сохраняются байт-в-байт; сегменты без секретных параметров остаются без изменений.
func MaskURLSecrets(raw string) string {
	return Redact(maskURLQuerySecrets(MaskURL(raw)))
}

func isQueryWhitespace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v'
}

// maskURLQuerySecrets маскирует секретные параметры во всех query/fragment-сегментах текста.
// Явный сканер (без regexp): на каждом '?'/'#' вычисляется конец сегмента, сегмент
// маскируется; неизменённые куски текста копируются байт-в-байт. Если ничего не изменилось,
// возвращается исходная строка.
func maskURLQuerySecrets(text string) string {
	if !strings.ContainsAny(text, "?#") {
		return text
	}
	var b strings.Builder
	changed := false
	last := 0
	for i := 0; i < len(text); {
		c := text[i]
		if c != '?' && c != '#' {
			i++
			continue
		}
		end := querySegmentEnd(text, i)
		seg := text[i:end]
		masked := maskQuerySegment(seg)
		if masked != seg {
			if !changed {
				b.Grow(len(text))
				changed = true
			}
			b.WriteString(text[last:i])
			b.WriteString(masked)
			last = end
		}
		if end <= i {
			end = i + 1 // страховка от зацикливания (не должна срабатывать)
		}
		i = end
	}
	if !changed {
		return text
	}
	b.WriteString(text[last:])
	return b.String()
}

// querySegmentEnd возвращает конец сегмента, начинающегося с '?'/'#' в позиции start.
// Сегмент заканчивается на кавычке/угловой скобке или на пробельном прогоне; исключение —
// пробельный прогон с переводом строки (\n/\r), за которым сразу идёт '&': это перенесённый
// по строке URL, сегмент продолжается (включая '&'). Вложенные '?'/'#' не прерывают сегмент:
// они обрабатываются внутри maskQueryBody/maskQuerySegment.
func querySegmentEnd(text string, start int) int {
	i := start + 1
	for i < len(text) {
		c := text[i]
		if c == '"' || c == '\'' || c == '<' || c == '>' {
			return i
		}
		if isQueryWhitespace(c) {
			j := i
			hasNewline := false
			for j < len(text) && isQueryWhitespace(text[j]) {
				if text[j] == '\n' || text[j] == '\r' {
					hasNewline = true
				}
				j++
			}
			if hasNewline && j < len(text) && text[j] == '&' {
				i = j + 1
				continue
			}
			return i
		}
		i++
	}
	return len(text)
}

// maskQuerySegment маскирует значения секретных параметров одного сегмента (ведущий '?'/'#'
// и содержимое до конца сегмента). Сегмент может состоять из нескольких чанков, разделённых
// пробельными прогонами (перенесённый URL: "?a=1\n&token=x"); прогоны сохраняются байт-в-байт,
// каждый следующий чанк начинается с '&'. Внутри чанка '#' отделяет fragment, '?' внутри
// fragment/значения (hash-router, вложенные URL) обрабатывается рекурсивно. Аргумент рекурсии
// каждый раз строго короче, поэтому зацикливание невозможно.
func maskQuerySegment(seg string) string {
	if len(seg) == 0 || (seg[0] != '?' && seg[0] != '#') {
		return seg
	}
	var b strings.Builder
	changed := false
	last := 0
	i := 0
	first := true
	for i < len(seg) {
		chunkStart := i
		for i < len(seg) && !isQueryWhitespace(seg[i]) {
			i++
		}
		chunk := seg[chunkStart:i]
		masked := chunk
		switch {
		case first && len(chunk) > 0 && (chunk[0] == '?' || chunk[0] == '#'):
			masked = chunk[:1] + maskQueryBody(chunk[1:])
		case !first && len(chunk) > 0 && chunk[0] == '&':
			masked = "&" + maskQueryBody(chunk[1:])
		}
		if masked != chunk {
			if !changed {
				b.Grow(len(seg))
				changed = true
			}
			b.WriteString(seg[last:chunkStart])
			b.WriteString(masked)
			last = i
		}
		first = false
		for i < len(seg) && isQueryWhitespace(seg[i]) {
			i++
		}
	}
	if !changed {
		return seg
	}
	b.WriteString(seg[last:])
	return b.String()
}

// maskQueryBody маскирует тело чанка (без ведущего '?'/'#'/ '&'): сначала отделяет fragment
// по первому '#', затем query по первому '?' в остатке. Каждая часть обрабатывается
// maskQueryParams / maskQuerySegment; рекурсия идёт на строго более короткой подстроке.
func maskQueryBody(body string) string {
	if body == "" {
		return body
	}
	frag := ""
	if j := strings.IndexByte(body, '#'); j >= 0 {
		body, frag = body[:j], body[j:]
	}
	query := ""
	if j := strings.IndexByte(body, '?'); j >= 0 {
		body, query = body[:j], body[j:]
	}
	out := maskQueryParams(body)
	if query != "" {
		out += maskQuerySegment(query)
	}
	if frag != "" {
		out += maskQuerySegment(frag)
	}
	return out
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
