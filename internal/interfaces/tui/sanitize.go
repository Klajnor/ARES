package tui

import (
	"strings"
	"unicode/utf8"
)

// Гигиена терминала полноэкранного TUI: в кадр попадает недоверенный текст
// (ответы модели, результаты инструментов, self_read/web_fetch, заметки знаний,
// вставка из буфера обмена). Чужие escape-последовательности (очистка экрана,
// перемещение курсора, OSC-заголовки) и C0/C1-управляющие символы в полноэкранном
// режиме ломают кадр, поэтому текст очищается на входе в рендер.

// sanitizeText вычищает управляющие последовательности из текста кадра:
// сохраняются только SGR-последовательности (\x1b[…m — цвета темы), остальные
// escape-последовательности удаляются целиком, а управляющие символы C0/C1
// (кроме перевода строки и табуляции) заменяются пробелом.
func sanitizeText(s string) string {
	if !needsSanitize(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] == 0x1b {
			seq := escSequence(s[i:])
			if isSGR(seq) {
				b.WriteString(seq)
			}
			i += len(seq)
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if isControlRune(r) {
			b.WriteByte(' ')
		} else {
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	return b.String()
}

// sanitizeInput вычищает текст, вставляемый в редактор: escape-последовательности
// удаляются целиком (редактор выводит руны как есть, SGR ему не нужен),
// управляющие символы заменяются пробелом.
func sanitizeInput(s string) string {
	if !needsSanitize(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] == 0x1b {
			i += len(escSequence(s[i:]))
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if isControlRune(r) {
			b.WriteByte(' ')
		} else {
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	return b.String()
}

// needsSanitize — быстрая проверка, есть ли в строке что чистить (обычный текст
// проходит её без аллокаций).
func needsSanitize(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == 0x1b || c == 0x7f:
			return true
		case c < 0x20 && c != '\n' && c != '\t':
			return true
		case c == 0xc2 && i+1 < len(s) && s[i+1] >= 0x80 && s[i+1] <= 0x9f:
			return true // C1-управляющие (U+0080..U+009F)
		}
	}
	return false
}

// isControlRune сообщает, что руна — управляющий символ C0/C1 (кроме \n и \t).
func isControlRune(r rune) bool {
	switch {
	case r == '\n' || r == '\t':
		return false
	case r < 0x20 || r == 0x7f:
		return true
	case r >= 0x80 && r < 0xa0:
		return true
	}
	return false
}

// printableRune сообщает, что руну можно вставлять в текст как есть: это не
// управляющий символ и не перевод строки/табуляция (фильтры диалогов, ввод).
func printableRune(r rune) bool {
	return r != '\n' && r != '\t' && !isControlRune(r)
}

// escSequence выделяет escape-последовательность из начала строки s (s[0] — ESC):
// CSI (\x1b[…финальный байт 0x40..0x7e), OSC (\x1b]…BEL или ST) или двухбайтную
// (\x1b + следующий байт).
func escSequence(s string) string {
	if len(s) < 2 {
		return s
	}
	switch s[1] {
	case '[':
		j := 2
		for j < len(s) && !(s[j] >= 0x40 && s[j] <= 0x7e) {
			j++
		}
		if j < len(s) {
			j++
		}
		return s[:j]
	case ']':
		j := 2
		for j < len(s) && s[j] != 0x07 && !(s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\') {
			j++
		}
		switch {
		case j < len(s) && s[j] == 0x07:
			j++
		case j+1 < len(s):
			j += 2
		}
		return s[:j]
	default:
		return s[:2]
	}
}

// isSGR сообщает, что последовательность — SGR (\x1b[<параметры>m): только такие
// escape-последовательности допустимы в кадре.
func isSGR(seq string) bool {
	if len(seq) < 3 || !strings.HasPrefix(seq, "\x1b[") || !strings.HasSuffix(seq, "m") {
		return false
	}
	for i := 2; i < len(seq)-1; i++ {
		c := seq[i]
		if (c < '0' || c > '9') && c != ';' && c != ':' {
			return false
		}
	}
	return true
}
