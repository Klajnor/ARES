package tui

import (
	"bytes"
	"errors"
	"io"
	"os"
	"strings"
	"sync"

	"ares/internal/term"
)

// Terminal — абстракция терминала для полноэкранного TUI.
// В тестах используется memTerminal, в реальной работе — realTerminal.
type Terminal interface {
	// In — поток ввода (сырые байты клавиш в raw-режиме).
	In() io.Reader
	// Out — поток вывода кадров.
	Out() io.Writer
	// Size — размер окна в символах.
	Size() (int, int)
	// Enter переводит терминал в полноэкранный режим (raw, alt-screen, bracketed paste).
	Enter() error
	// SetMouse включает/выключает репортинг мыши в терминале (учитывается при Enter).
	SetMouse(on bool)
	// Leave возвращает терминал в исходное состояние; идемпотентна и безопасна при ошибках.
	Leave()
}

const (
	seqAltScreenOn  = "\x1b[?1049h"
	seqAltScreenOff = "\x1b[?1049l"
	seqCursorHide   = "\x1b[?25l"
	seqCursorShow   = "\x1b[?25h"
	seqBracketedOn  = "\x1b[?2004h"
	seqBracketedOff = "\x1b[?2004l"
	// Расширенный ввод: kitty keyboard protocol (disambiguate) и xterm modifyOtherKeys.
	// Терминалы без поддержки молча игнорируют эти последовательности.
	seqKeyProtoOn    = "\x1b[>1u"
	seqKeyProtoOff   = "\x1b[<u"
	seqModifyKeysOn  = "\x1b[>4;1m"
	seqModifyKeysOff = "\x1b[>4;0m"
	// Мышь: normal tracking + SGR-формат (координаты и кнопки в CSI < … M/m).
	// Терминалы без поддержки молча игнорируют эти последовательности.
	seqMouseOn   = "\x1b[?1000h\x1b[?1006h"
	seqMouseOff  = "\x1b[?1006l\x1b[?1000l"
	defaultTermW = 80
	defaultTermH = 24
)

// realTerminal — настоящий терминал: raw-режим через internal/term,
// alt-screen, скрытый курсор, bracketed paste и (на Windows) кодовая страница UTF-8.
type realTerminal struct {
	in  *os.File
	out *os.File

	mu          sync.Mutex
	entered     bool
	left        bool
	mouse       bool // включать репортинг мыши в Enter (ARES_MOUSE)
	mouseActive bool // репортинг мыши реально включён в Enter (снимается в Leave)
	inState     *term.State
	outState    *term.State
	restore     func()
}

// newRealTerminal создаёт терминал на стандартных потоках процесса.
func newRealTerminal() *realTerminal {
	return &realTerminal{in: os.Stdin, out: os.Stdout, mouse: true}
}

// SetMouse включает/выключает репортинг мыши (учитывается при следующем Enter).
func (t *realTerminal) SetMouse(on bool) {
	t.mu.Lock()
	t.mouse = on
	t.mu.Unlock()
}

// In — поток ввода терминала.
func (t *realTerminal) In() io.Reader { return t.in }

// Out — поток вывода терминала.
func (t *realTerminal) Out() io.Writer { return t.out }

// Size — размер окна консоли (80×24 при ошибке).
func (t *realTerminal) Size() (int, int) {
	w, h, err := term.Size(t.out)
	if err != nil || w <= 0 || h <= 0 {
		return defaultTermW, defaultTermH
	}
	return w, h
}

// Enter включает raw-режим, alt-screen, скрывает курсор и включает bracketed paste.
// Если не удалось переключить ни ввод, ни вывод — возвращает ошибку, ничего не меняя.
func (t *realTerminal) Enter() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.entered && !t.left {
		return nil
	}
	inState, inErr := term.MakeRaw(t.in)
	outState, outErr := t.makeRawOut()
	if inErr != nil && outErr != nil {
		return inErr
	}
	t.inState = inState
	t.outState = outState
	if t.restore == nil {
		// Windows: кодовая страница UTF-8 на время работы полноэкранного режима.
		t.restore = enableUTF8Console()
	}
	seq := seqAltScreenOn + seqCursorHide + seqBracketedOn + seqKeyProtoOn + seqModifyKeysOn
	if t.mouse {
		seq += seqMouseOn
	}
	if _, err := io.WriteString(t.out, seq); err != nil {
		t.restoreModes()
		return err
	}
	t.mouseActive = t.mouse
	t.left = false
	t.entered = true
	return nil
}

// makeRawOut переводит поток вывода в режим обработки VT-последовательностей.
func (t *realTerminal) makeRawOut() (*term.State, error) {
	if t.out == nil {
		return nil, errors.New("tui: no output file")
	}
	if t.out == t.in {
		return nil, nil
	}
	return term.MakeRaw(t.out)
}

// restoreModes возвращает сохранённые режимы ввода/вывода (без вывода в поток).
func (t *realTerminal) restoreModes() {
	if t.outState != nil && t.out != nil {
		_ = term.Restore(t.out, t.outState)
		t.outState = nil
	}
	if t.inState != nil && t.in != nil {
		_ = term.Restore(t.in, t.inState)
		t.inState = nil
	}
	if t.restore != nil {
		t.restore()
		t.restore = nil
	}
}

// Leave возвращает терминал в исходное состояние. Идемпотентна и не паникует.
func (t *realTerminal) Leave() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.left {
		return
	}
	t.left = true
	if t.out != nil {
		// Ошибка записи (поток уже закрыт) не мешает восстановлению режимов.
		seq := ""
		if t.mouseActive {
			seq = seqMouseOff
			t.mouseActive = false
		}
		_, _ = io.WriteString(t.out, oscProgressIdle+oscTitleReset+seq+seqCursorShow+seqBracketedOff+seqModifyKeysOff+seqKeyProtoOff+seqAltScreenOff)
	}
	t.restoreModes()
	t.entered = false
}

// lockedBuffer — потокобезопасный буфер вывода тестового терминала
// (пишет горутина приложения, читает тест).
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

// Write дописывает данные в буфер.
func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

// String возвращает накопленный вывод.
func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// memTerminal — терминал для тестов: скриптованный ввод, буфер вывода,
// фиксированный размер; Enter/Leave выставляют флаги и пишут те же
// escape-последовательности alt-screen, что и realTerminal.
type memTerminal struct {
	in   io.Reader
	out  lockedBuffer
	w, h int

	entered     bool
	left        bool
	mouse       bool
	mouseActive bool // репортинг мыши реально включён в Enter
}

// newMemTerminal создаёт тестовый терминал с заданным вводом и размером.
func newMemTerminal(input string, w, h int) *memTerminal {
	return &memTerminal{in: strings.NewReader(input), w: w, h: h, mouse: true}
}

// SetMouse включает/выключает репортинг мыши.
func (t *memTerminal) SetMouse(on bool) { t.mouse = on }

// In — скриптованный ввод.
func (t *memTerminal) In() io.Reader { return t.in }

// Out — буфер вывода.
func (t *memTerminal) Out() io.Writer { return &t.out }

// Size — фиксированный размер.
func (t *memTerminal) Size() (int, int) { return t.w, t.h }

// Enter выставляет флаг входа в полноэкранный режим и «включает» alt-screen.
func (t *memTerminal) Enter() error {
	t.entered = true
	seq := seqAltScreenOn + seqCursorHide + seqBracketedOn
	if t.mouse {
		seq += seqMouseOn
	}
	_, _ = io.WriteString(&t.out, seq)
	t.mouseActive = t.mouse
	return nil
}

// Leave выставляет флаг выхода и «выключает» alt-screen.
func (t *memTerminal) Leave() {
	t.left = true
	seq := ""
	if t.mouseActive {
		seq = seqMouseOff
		t.mouseActive = false
	}
	_, _ = io.WriteString(&t.out, oscProgressIdle+oscTitleReset+seq+seqCursorShow+seqBracketedOff+seqAltScreenOff)
}
