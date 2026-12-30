// Package fsutil — общие файловые помощники: атомарная запись, случайные id, усечение текста.
package fsutil

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"unicode/utf8"

	"ares/internal/i18n"
)

// RandomHex возвращает n случайных байт в hex (2n символов).
func RandomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand на практике не падает; иначе это фатальная проблема среды.
		panic("crypto/rand: " + err.Error())
	}
	return hex.EncodeToString(b)
}

// WriteFileAtomic пишет файл через временный файл в том же каталоге и rename.
// Каталог назначения должен существовать (или создаётся? нет — вызывающий создаёт явно).
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	tmp := fmt.Sprintf("%s.tmp-%s", path, RandomHex(4))
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, perm)
	if err != nil {
		return err
	}
	if _, werr := f.Write(data); werr != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return werr
	}
	if serr := f.Sync(); serr != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return serr
	}
	if cerr := f.Close(); cerr != nil {
		_ = os.Remove(tmp)
		return cerr
	}
	if rerr := renameFileAtomic(tmp, path); rerr != nil {
		_ = os.Remove(tmp)
		return rerr
	}
	return nil
}

// Truncate оставляет начало и конец текста, вырезая середину;
// пометка об усечении локализуется по ARES_LANG (util.truncated: en/ru).
func Truncate(text string, max int) string {
	return TruncateLang(text, max, i18n.Lang())
}

// TruncateLang — как Truncate, но с явным языком пометки (en/ru).
func TruncateLang(text string, max int, lang string) string {
	runes := []rune(text)
	if max <= 0 || len(runes) <= max {
		return text
	}
	head := max * 25 / 100
	tail := max - head
	cut := len(runes) - max
	return string(runes[:head]) + "\n" + i18n.T(lang, "util.truncated", cut) + "\n" + string(runes[len(runes)-tail:])
}

// CutRunes обрезает строку до max рун без многоточия.
func CutRunes(text string, max int) string {
	if max <= 0 {
		return ""
	}
	if utf8.RuneCountInString(text) <= max {
		return text
	}
	return string([]rune(text)[:max])
}

// FormatCostUSD форматирует стоимость в долларах: положительные суммы меньше
// $0.0001 показываются как "<$0.0001" (иначе округление давало бы "$0.0000").
func FormatCostUSD(c float64) string {
	if c > 0 && c < 0.0001 {
		return "<$0.0001"
	}
	return fmt.Sprintf("$%.4f", c)
}

// HeadRunes возвращает первые max рун строки.
func HeadRunes(text string, max int) string {
	return CutRunes(text, max)
}
