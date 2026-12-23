//go:build !windows

package tui

// enableUTF8Console на Unix ничего не делает: локаль терминала задаёт кодировку.
func enableUTF8Console() func() { return nil }
