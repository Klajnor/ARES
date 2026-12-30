package storage

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// MaxDisplayNameRunes — максимальная длина человекочитаемого имени проекта и workspace.
const MaxDisplayNameRunes = 100

// displayNameRe — единое правило имён проектов и именованных workspace: первый символ —
// буква или цифра любого алфавита; далее буквы, цифры, пробел и спецсимволы _ . - ( ) + , & '.
var displayNameRe = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} _.\-()+,&']*$`)

// normalizeDisplayName обрезает края и схлопывает внутренние серии пробельных символов в один пробел.
func normalizeDisplayName(raw string) string {
	return strings.Join(strings.Fields(raw), " ")
}

// validateDisplayName проверяет нормализованное имя: 1..100 рун, допустимые символы, без "..".
func validateDisplayName(name string) bool {
	if utf8.RuneCountInString(name) > MaxDisplayNameRunes {
		return false
	}
	return displayNameRe.MatchString(name) && !strings.Contains(name, "..")
}

// foldName — ключ сравнения имён без учёта регистра.
func foldName(name string) string { return strings.ToLower(name) }

// containsNameFold сообщает, есть ли name в списке без учёта регистра.
func containsNameFold(list []string, name string) bool {
	for _, item := range list {
		if strings.EqualFold(item, name) {
			return true
		}
	}
	return false
}
