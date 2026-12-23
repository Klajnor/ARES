package tui

import (
	"strconv"
	"strings"
)

// Screen — кадровый буфер: строки ровно в width колонок и дифференциальный
// рендер (вывод только изменившихся строк, полная перерисовка при изменении
// размера или по Invalidate).
type Screen struct {
	w, h int
	prev []string
	full bool
}

// NewScreen создаёт буфер кадра размера w×h.
func NewScreen(w, h int) *Screen {
	return &Screen{w: w, h: h, full: true}
}

// Size возвращает текущий размер кадра.
func (s *Screen) Size() (int, int) { return s.w, s.h }

// Resize меняет размер кадра; следующий Render будет полной перерисовкой.
func (s *Screen) Resize(w, h int) {
	if w == s.w && h == s.h {
		return
	}
	s.w, s.h = w, h
	s.full = true
	s.prev = nil
}

// Invalidate требует полную перерисовку (Ctrl+L, смена темы).
func (s *Screen) Invalidate() {
	s.full = true
	s.prev = nil
}

// buildFrame приводит строки к ровно h строкам ширины w (паддинг пробелами).
func (s *Screen) buildFrame(lines []string) []string {
	w, h := s.w, s.h
	if w <= 0 {
		w = 80
	}
	if h <= 0 {
		h = 24
	}
	frame := make([]string, h)
	for i := 0; i < h; i++ {
		line := ""
		if i < len(lines) {
			line = lines[i]
		}
		frame[i] = PadRight(Truncate(line, w), w)
	}
	return frame
}

// Render возвращает последовательность для вывода в терминал: кадр обёрнут в
// синхронный вывод (DEC 2026), при полной перерисовке — очистка экрана.
func (s *Screen) Render(lines []string) string {
	frame := s.buildFrame(lines)
	var b strings.Builder
	b.WriteString("\x1b[?2026h")
	if s.full || s.prev == nil || len(s.prev) != len(frame) {
		b.WriteString("\x1b[2J\x1b[H")
		for i, line := range frame {
			b.WriteString("\x1b[" + strconv.Itoa(i+1) + ";1H")
			b.WriteString(line)
			b.WriteString("\x1b[0m")
		}
	} else {
		for i, line := range frame {
			if line == s.prev[i] {
				continue
			}
			b.WriteString("\x1b[" + strconv.Itoa(i+1) + ";1H")
			b.WriteString(line)
			b.WriteString("\x1b[0m")
		}
	}
	b.WriteString("\x1b[?2026l")
	s.prev = frame
	s.full = false
	return b.String()
}
