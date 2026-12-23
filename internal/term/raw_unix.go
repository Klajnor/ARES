//go:build !windows

package term

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// State — состояние терминала на Unix (stty восстанавливает его целиком).
type State struct{}

// MakeRaw переводит терминал в raw-режим через `stty raw -echo`.
func MakeRaw(f *os.File) (*State, error) {
	if f == nil {
		return nil, errors.New("term: nil file")
	}
	if err := runStty(f, "raw", "-echo"); err != nil {
		return nil, err
	}
	return &State{}, nil
}

// Restore возвращает терминал в обычный режим (s == nil → ничего не делаем).
func Restore(f *os.File, s *State) error {
	if s == nil {
		return nil
	}
	if f == nil {
		return errors.New("term: nil file")
	}
	return runStty(f, "sane")
}

// runStty запускает stty с указанным дескриптором на stdin.
func runStty(f *os.File, args ...string) error {
	cmd := exec.Command("stty", args...)
	cmd.Stdin = f
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("term: stty %s: %w: %s", strings.Join(args, " "), err,
			strings.TrimSpace(string(out)))
	}
	return nil
}

// Size возвращает размер окна (width, height): `stty size`, затем env
// COLUMNS/LINES, иначе 80x24.
func Size(f *os.File) (width, height int, err error) {
	const defW, defH = 80, 24
	if f != nil {
		cmd := exec.Command("stty", "size")
		cmd.Stdin = f
		if out, e := cmd.Output(); e == nil {
			fields := strings.Fields(string(out))
			if len(fields) == 2 {
				rows, er := strconv.Atoi(fields[0])
				cols, ec := strconv.Atoi(fields[1])
				if er == nil && ec == nil && rows > 0 && cols > 0 {
					return cols, rows, nil
				}
			}
		}
	}
	if w, h, ok := sizeFromEnv(); ok {
		return w, h, nil
	}
	return defW, defH, nil
}

// sizeFromEnv читает размер из COLUMNS/LINES.
func sizeFromEnv() (width, height int, ok bool) {
	w, errW := strconv.Atoi(os.Getenv("COLUMNS"))
	h, errH := strconv.Atoi(os.Getenv("LINES"))
	if errW == nil && errH == nil && w > 0 && h > 0 {
		return w, h, true
	}
	return 0, 0, false
}
