//go:build windows

package term

import (
	"errors"
	"os"
	"syscall"
	"unsafe"
)

// Флаги консольного режима (Win32).
const (
	enableProcessedInput = 0x0001 // ENABLE_PROCESSED_INPUT (ввод) / ENABLE_PROCESSED_OUTPUT (вывод)
	enableLineInput      = 0x0002 // ENABLE_LINE_INPUT
	enableEchoInput      = 0x0004 // ENABLE_ECHO_INPUT
	// ENABLE_VIRTUAL_TERMINAL_PROCESSING численно совпадает с ENABLE_ECHO_INPUT,
	// поэтому для ввода и вывода эти флаги включаются раздельно.
	enableVirtualTerminalProcessing = 0x0004
	enableVirtualTerminalInput      = 0x0200 // ENABLE_VIRTUAL_TERMINAL_INPUT
)

// State — сохранённый исходный режим одного консольного дескриптора.
type State struct {
	mode uint32
}

// MakeRaw переводит консольный дескриптор в raw-режим.
// Для потока ввода (stdin) снимаются построчный ввод, эхо и обработка Ctrl+C,
// включается ENABLE_VIRTUAL_TERMINAL_INPUT; для потока вывода (stdout/stderr)
// включается ENABLE_VIRTUAL_TERMINAL_PROCESSING. Состояние хранится для того
// дескриптора, который передан, поэтому Restore нужно вызывать с ним же.
func MakeRaw(f *os.File) (*State, error) {
	if f == nil {
		return nil, errors.New("term: nil file")
	}
	h := syscall.Handle(f.Fd())
	var orig uint32
	if err := syscall.GetConsoleMode(h, &orig); err != nil {
		return nil, err
	}
	mode := orig
	if f.Fd() == uintptr(syscall.Stdin) {
		mode &^= enableLineInput | enableEchoInput | enableProcessedInput
		mode |= enableVirtualTerminalInput
	} else {
		mode |= enableVirtualTerminalProcessing
	}
	if err := setConsoleMode(h, mode); err != nil {
		return nil, err
	}
	return &State{mode: orig}, nil
}

// Restore возвращает исходный режим консоли (s == nil → ничего не делаем).
func Restore(f *os.File, s *State) error {
	if s == nil {
		return nil
	}
	if f == nil {
		return errors.New("term: nil file")
	}
	return setConsoleMode(syscall.Handle(f.Fd()), s.mode)
}

var (
	kernel32                       = syscall.NewLazyDLL("kernel32.dll")
	procSetConsoleMode             = kernel32.NewProc("SetConsoleMode")
	procGetConsoleScreenBufferInfo = kernel32.NewProc("GetConsoleScreenBufferInfo")
)

// setConsoleMode — обёртка над SetConsoleMode (в пакете syscall её нет).
func setConsoleMode(h syscall.Handle, mode uint32) error {
	r1, _, callErr := procSetConsoleMode.Call(uintptr(h), uintptr(mode))
	if r1 == 0 {
		if callErr == nil {
			return errors.New("term: SetConsoleMode failed")
		}
		return callErr
	}
	return nil
}

type coord struct {
	X, Y int16
}

type smallRect struct {
	Left, Top, Right, Bottom int16
}

type consoleScreenBufferInfo struct {
	size              coord
	cursorPosition    coord
	attributes        uint16
	window            smallRect
	maximumWindowSize coord
}

// Size возвращает размер окна консоли в символах; при ошибке — 80x24 и ошибку.
func Size(f *os.File) (width, height int, err error) {
	const defW, defH = 80, 24
	if f == nil {
		return defW, defH, errors.New("term: nil file")
	}
	var info consoleScreenBufferInfo
	r1, _, callErr := procGetConsoleScreenBufferInfo.Call(
		uintptr(syscall.Handle(f.Fd())), uintptr(unsafe.Pointer(&info)))
	if r1 == 0 {
		if callErr == nil {
			callErr = errors.New("term: GetConsoleScreenBufferInfo failed")
		}
		return defW, defH, callErr
	}
	w := int(info.window.Right) - int(info.window.Left) + 1
	h := int(info.window.Bottom) - int(info.window.Top) + 1
	if w <= 0 || h <= 0 {
		// Буфер консоли ещё не инициализирован — отдаём размер по умолчанию.
		return defW, defH, nil
	}
	return w, h, nil
}
