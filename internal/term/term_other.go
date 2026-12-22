//go:build !windows

package term

import "os"

// IsTerminal на Unix: символьное устройство.
func IsTerminal(f *os.File) bool {
	if f == nil {
		return false
	}
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
