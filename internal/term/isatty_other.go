//go:build !windows && !linux && !darwin && !freebsd && !openbsd && !netbsd && !dragonfly

package term

import "os"

// IsTerminal на прочих ОС: символьное устройство (запасной вариант).
func IsTerminal(f *os.File) bool {
	if f == nil {
		return false
	}
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
