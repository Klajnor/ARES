//go:build !windows

package fsutil

func longPathName(p string) string { return p }
