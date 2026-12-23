package tui

import (
	"strings"
	"testing"
)

// TestScreenFirstFrameFullRedraw: первый кадр — полная перерисовка с очисткой экрана.
func TestScreenFirstFrameFullRedraw(t *testing.T) {
	s := NewScreen(10, 3)
	out := s.Render([]string{"a", "b", "c"})
	if !strings.HasPrefix(out, "\x1b[?2026h") {
		t.Errorf("кадр должен начинаться синхронным выводом: %q", out)
	}
	if !strings.HasSuffix(out, "\x1b[?2026l") {
		t.Errorf("кадр должен заканчиваться синхронным выводом: %q", out)
	}
	if !strings.Contains(out, "\x1b[2J\x1b[H") {
		t.Errorf("первый кадр должен чистить экран: %q", out)
	}
	for row := 1; row <= 3; row++ {
		if !strings.Contains(out, "\x1b["+itoa(row)+";1H") {
			t.Errorf("нет адресации строки %d: %q", row, out)
		}
	}
	// Строки дополнены пробелами ровно до ширины кадра.
	if !strings.Contains(out, "\x1b[1;1Ha         \x1b[0m") {
		t.Errorf("строка 1 не дополнена до 10 колонок: %q", out)
	}
}

// TestScreenDiffOnlyChangedRows: второй кадр выводит только изменившуюся строку.
func TestScreenDiffOnlyChangedRows(t *testing.T) {
	s := NewScreen(10, 3)
	s.Render([]string{"a", "b", "c"})
	out := s.Render([]string{"a", "B", "c"})
	if strings.Contains(out, "\x1b[2J") {
		t.Errorf("при дифф-рендере не должно быть очистки экрана: %q", out)
	}
	if !strings.Contains(out, "\x1b[2;1H") {
		t.Errorf("нет изменённой строки 2: %q", out)
	}
	if strings.Contains(out, "\x1b[1;1H") || strings.Contains(out, "\x1b[3;1H") {
		t.Errorf("неизменённые строки не должны выводиться: %q", out)
	}
	// Кадр без изменений — только синхронные маркеры.
	same := s.Render([]string{"a", "B", "c"})
	if same != "\x1b[?2026h\x1b[?2026l" {
		t.Errorf("кадр без изменений = %q", same)
	}
}

// TestScreenResizeFullRedraw: после Resize — полная перерисовка.
func TestScreenResizeFullRedraw(t *testing.T) {
	s := NewScreen(10, 3)
	s.Render([]string{"a", "b", "c"})
	s.Resize(12, 4)
	if w, h := s.Size(); w != 12 || h != 4 {
		t.Fatalf("Size = %d×%d", w, h)
	}
	out := s.Render([]string{"a", "b", "c", "d"})
	if !strings.Contains(out, "\x1b[2J\x1b[H") {
		t.Errorf("после изменения размера нужна полная перерисовка: %q", out)
	}
	if !strings.Contains(out, "\x1b[1;1Ha           \x1b[0m") {
		t.Errorf("строка не дополнена до новой ширины 12: %q", out)
	}
	if !strings.Contains(out, "\x1b[4;1H") {
		t.Errorf("нет новой 4-й строки: %q", out)
	}
}

// TestScreenInvalidate: Invalidate требует полной перерисовки.
func TestScreenInvalidate(t *testing.T) {
	s := NewScreen(5, 2)
	s.Render([]string{"a", "b"})
	s.Invalidate()
	out := s.Render([]string{"a", "b"})
	if !strings.Contains(out, "\x1b[2J") {
		t.Errorf("после Invalidate нужна полная перерисовка: %q", out)
	}
}

// TestScreenTruncatesLongLines: длинные строки усекаются до ширины кадра.
func TestScreenTruncatesLongLines(t *testing.T) {
	s := NewScreen(6, 1)
	out := s.Render([]string{"abcdefghij"})
	if !strings.Contains(out, "abcde…") {
		t.Errorf("строка не усечена с «…»: %q", out)
	}
	if strings.Contains(out, "abcdefghij") {
		t.Errorf("длинная строка попала в кадр целиком: %q", out)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [8]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
