//go:build windows

package tui

import "syscall"

var (
	kernel32               = syscall.NewLazyDLL("kernel32.dll")
	procGetConsoleOutputCP = kernel32.NewProc("GetConsoleOutputCP")
	procSetConsoleOutputCP = kernel32.NewProc("SetConsoleOutputCP")
)

// enableUTF8Console переключает кодовую страницу консоли вывода на UTF-8 (65001)
// и возвращает функцию восстановления прежней кодовой страницы. Если консоли нет
// (вывод перенаправлен), возвращает nil.
func enableUTF8Console() func() {
	prev, _, _ := procGetConsoleOutputCP.Call()
	if prev == 0 {
		return nil
	}
	if r1, _, _ := procSetConsoleOutputCP.Call(uintptr(65001)); r1 == 0 {
		return nil
	}
	if prev == 65001 {
		return func() {}
	}
	return func() {
		_, _, _ = procSetConsoleOutputCP.Call(prev)
	}
}
