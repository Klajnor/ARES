//go:build windows

package tui

import "syscall"

var (
	kernel32               = syscall.NewLazyDLL("kernel32.dll")
	procGetConsoleCP       = kernel32.NewProc("GetConsoleCP")
	procSetConsoleCP       = kernel32.NewProc("SetConsoleCP")
	procGetConsoleOutputCP = kernel32.NewProc("GetConsoleOutputCP")
	procSetConsoleOutputCP = kernel32.NewProc("SetConsoleOutputCP")
)

// enableUTF8Console переключает выходную и входную кодовые страницы консоли на
// UTF-8 (65001) и возвращает функцию восстановления прежних кодовых страниц.
// Входная CP (GetConsoleCP/SetConsoleCP) нужна тоже: в conhost с CP 866 в
// raw-режиме иначе ломается ввод кириллицы. Если консоли вывода нет (вывод
// перенаправлен), возвращает nil.
func enableUTF8Console() func() {
	prevOut, _, _ := procGetConsoleOutputCP.Call()
	if prevOut == 0 {
		return nil
	}
	if r1, _, _ := procSetConsoleOutputCP.Call(uintptr(65001)); r1 == 0 {
		return nil
	}
	// Входная кодовая страница: prevIn == 0 означает, что переключать нечего
	// или нельзя (ввода нет, консоль недоступна) — тогда и восстанавливать
	// нечего. Если уже 65001, тоже нечего восстанавливать.
	prevIn, _, _ := procGetConsoleCP.Call()
	if prevIn == 65001 {
		prevIn = 0
	}
	if prevIn != 0 {
		if r1, _, _ := procSetConsoleCP.Call(uintptr(65001)); r1 == 0 {
			prevIn = 0
		}
	}
	return func() {
		if prevOut != 65001 {
			_, _, _ = procSetConsoleOutputCP.Call(prevOut)
		}
		if prevIn != 0 {
			_, _, _ = procSetConsoleCP.Call(prevIn)
		}
	}
}
