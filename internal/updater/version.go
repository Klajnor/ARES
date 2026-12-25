package updater

import (
	"strconv"
	"strings"
)

// ParseVersion разбирает версию вида "v0.0.0.21" в кортеж из 4 чисел.
// Допустимы 2–4 числовых компонента через точку и необязательная ведущая v/V;
// недостающие компоненты дополняются нулями.
func ParseVersion(v string) ([]int, bool) {
	s := strings.TrimSpace(v)
	if s == "" {
		return nil, false
	}
	if s[0] == 'v' || s[0] == 'V' {
		s = s[1:]
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 || len(parts) > 4 {
		return nil, false
	}
	out := make([]int, 4)
	for i, p := range parts {
		if p == "" {
			return nil, false
		}
		for _, r := range p {
			if r < '0' || r > '9' {
				return nil, false
			}
		}
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil, false
		}
		out[i] = n
	}
	return out, true
}

// IsNewer сообщает, что latest новее current по числовому сравнению версий.
// Пустая/неразобранная текущая версия (включая "dev") или неразобранная latest → false.
func IsNewer(latest, current string) bool {
	if isDevVersion(current) {
		return false
	}
	l, ok := ParseVersion(latest)
	if !ok {
		return false
	}
	c, ok := ParseVersion(current)
	if !ok {
		return false
	}
	for i := range l {
		if l[i] != c[i] {
			return l[i] > c[i]
		}
	}
	return false
}

func isDevVersion(v string) bool {
	s := strings.TrimSpace(v)
	return s == "" || strings.EqualFold(s, "dev")
}

// AssetName возвращает имя ассета релиза: ares-<tag>-<goos>-<goarch>[.exe].
func AssetName(tag, goos, goarch string) string {
	name := "ares-" + tag + "-" + goos + "-" + goarch
	if goos == "windows" {
		name += ".exe"
	}
	return name
}
