//go:build !windows

package fsutil

import "os"

// renameFileAtomic переименовывает tmp→target (на не-Windows — без ретраев).
func renameFileAtomic(oldpath, newpath string) error { return os.Rename(oldpath, newpath) }
