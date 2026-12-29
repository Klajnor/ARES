//go:build windows

package trial

import (
	"strings"
	"syscall"
	"unsafe"
)

// Флаги создания процесса Windows.
const (
	createNewConsole      = 0x00000010 // CREATE_NEW_CONSOLE
	createNewProcessGroup = 0x00000200 // CREATE_NEW_PROCESS_GROUP
)

// buildCommandLine собирает командную строку Windows из path и args,
// экранируя каждый элемент через syscall.EscapeArg (пустой args — только path).
func buildCommandLine(path string, args []string) string {
	var b strings.Builder
	b.WriteString(syscall.EscapeArg(path))
	for _, a := range args {
		b.WriteByte(' ')
		b.WriteString(syscall.EscapeArg(a))
	}
	return b.String()
}

// spawnDetachedProcess запускает бинарник отдельным процессом в новом окне
// консоли (чтобы TUI тестовой версии был интерактивным) и возвращает его PID.
//
// Используется syscall.CreateProcess, а не os/exec: os/exec всегда выставляет
// STARTF_USESTDHANDLES и при nil-Stdin/Stdout/Stderr подставляет NUL-хендлы
// (os.DevNull), из-за чего дочерний TUI теряет терминал (line-режим, мгновенный
// EOF и выход). Здесь StartupInfo без STARTF_USESTDHANDLES: консольная
// подсистема нового процесса сама инициализирует stdin/stdout/stderr хендлами
// только что созданной консоли (CREATE_NEW_CONSOLE), поэтому TUI стартует
// интерактивно. Хендлы родителя не наследуются, окружение — os.Environ()
// (env = nil в CreateProcess).
func spawnDetachedProcess(path string, args []string, dir string) (int, error) {
	appName, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	cmdLine, err := syscall.UTF16PtrFromString(buildCommandLine(path, args))
	if err != nil {
		return 0, err
	}
	var dirPtr *uint16
	if dir = strings.TrimSpace(dir); dir != "" {
		dirPtr, err = syscall.UTF16PtrFromString(dir)
		if err != nil {
			return 0, err
		}
	}

	var si syscall.StartupInfo
	si.Cb = uint32(unsafe.Sizeof(si))
	// Flags = 0: никакого STARTF_USESTDHANDLES (см. комментарий выше).
	var pi syscall.ProcessInformation
	if err := syscall.CreateProcess(appName, cmdLine, nil, nil, false,
		createNewConsole|createNewProcessGroup, nil, dirPtr, &si, &pi); err != nil {
		return 0, err
	}
	pid := int(pi.ProcessId)
	// Хендлы процесса/главного потока больше не нужны: процесс живёт сам по
	// себе (на Windows зомби нет), незакрытые хендлы текли бы.
	_ = syscall.CloseHandle(pi.Thread)
	_ = syscall.CloseHandle(pi.Process)
	return pid, nil
}
