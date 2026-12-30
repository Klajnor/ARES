//go:build !windows

package tui

// listDriveRoots на не-Windows ОС отсутствует (корень файловой системы один: /).
func listDriveRoots() []string { return nil }
