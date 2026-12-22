// Package term — определение терминала (реальный консольный ввод/вывод).
package term

import (
	"io"
	"os"
)

// IsReaderTerminal сообщает, что reader — терминал (os.File в консоли).
func IsReaderTerminal(r io.Reader) bool {
	f, ok := r.(*os.File)
	if !ok || f == nil {
		return false
	}
	return IsTerminal(f)
}

// IsWriterTerminal сообщает, что writer — терминал (os.File в консоли).
func IsWriterTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok || f == nil {
		return false
	}
	return IsTerminal(f)
}
