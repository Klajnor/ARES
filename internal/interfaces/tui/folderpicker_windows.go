//go:build windows

package tui

import "os"

// listDriveRoots возвращает существующие корни дисков (C:\, D:\, …).
func listDriveRoots() []string {
	roots := make([]string, 0, 4)
	for c := 'A'; c <= 'Z'; c++ {
		root := string(c) + `:\`
		info, err := os.Stat(root)
		if err != nil || info == nil || !info.IsDir() {
			continue
		}
		roots = append(roots, root)
	}
	return roots
}
