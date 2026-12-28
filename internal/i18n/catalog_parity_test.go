package i18n

import (
	"reflect"
	"sort"
	"strings"
	"testing"
)

// formatVerbs возвращает последовательность %-глаголов строки (без %%):
// флаги/ширина/точность/индекс пропускаются, берётся буква глагола.
func formatVerbs(s string) []string {
	var verbs []string
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		if rs[i] != '%' {
			continue
		}
		if i+1 < len(rs) && rs[i+1] == '%' {
			i++
			continue
		}
		j := i + 1
		for j < len(rs) && strings.ContainsRune("+-# 0", rs[j]) {
			j++
		}
		for j < len(rs) && (rs[j] == '.' || rs[j] == '*' || rs[j] == '[' || rs[j] == ']' || (rs[j] >= '0' && rs[j] <= '9')) {
			j++
		}
		if j < len(rs) {
			verbs = append(verbs, string(rs[j]))
		} else {
			verbs = append(verbs, "!")
		}
	}
	return verbs
}

// TestCatalogParityENRU: постоянный CI-тест паритета i18n — одинаковые множества
// ключей en/ru и одинаковое число/порядок %-глаголов у каждого ключа.
func TestCatalogParityENRU(t *testing.T) {
	en, ok := catalogs[LangEN]
	if !ok {
		t.Fatal("catalogs[en] отсутствует")
	}
	ru, ok := catalogs[LangRU]
	if !ok {
		t.Fatal("catalogs[ru] отсутствует")
	}
	var onlyEN, onlyRU []string
	for k := range en {
		if _, ok := ru[k]; !ok {
			onlyEN = append(onlyEN, k)
		}
	}
	for k := range ru {
		if _, ok := en[k]; !ok {
			onlyRU = append(onlyRU, k)
		}
	}
	sort.Strings(onlyEN)
	sort.Strings(onlyRU)
	if len(onlyEN) > 0 {
		t.Errorf("ключи только в en (%d): %v", len(onlyEN), onlyEN)
	}
	if len(onlyRU) > 0 {
		t.Errorf("ключи только в ru (%d): %v", len(onlyRU), onlyRU)
	}
	keys := make([]string, 0, len(en))
	for k := range en {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		rv, ok := ru[k]
		if !ok {
			continue
		}
		ev := en[k]
		if strings.TrimSpace(ev) == "" || strings.TrimSpace(rv) == "" {
			t.Errorf("пустой перевод %q", k)
		}
		enVerbs, ruVerbs := formatVerbs(ev), formatVerbs(rv)
		if !reflect.DeepEqual(enVerbs, ruVerbs) {
			t.Errorf("%q: глаголы %v != %v\n en: %q\n ru: %q", k, enVerbs, ruVerbs, ev, rv)
		}
	}
}
