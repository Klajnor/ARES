package tui

import (
	"strings"
	"testing"

	"ares/internal/term"
)

// TestInputDialogTypingEditingCursor: печать, стрелки, Home/End, Backspace/
// Delete и Ctrl-операции над текстом.
func TestInputDialogTypingEditingCursor(t *testing.T) {
	d := newInputDialog("Title", "Prompt", "", false, nil, "en")
	typeKeys(d, "hello")
	if d.Value() != "hello" || d.Cursor() != 5 {
		t.Fatalf("после ввода: value=%q cursor=%d", d.Value(), d.Cursor())
	}
	d.HandleKey(kKind(term.KeyLeft))
	d.HandleKey(kKind(term.KeyLeft))
	d.HandleKey(kRune('X'))
	if d.Value() != "helXlo" || d.Cursor() != 4 {
		t.Fatalf("вставка в середину: value=%q cursor=%d", d.Value(), d.Cursor())
	}
	d.HandleKey(kKind(term.KeyHome))
	if d.Cursor() != 0 {
		t.Fatalf("Home: cursor=%d", d.Cursor())
	}
	d.HandleKey(kKind(term.KeyDelete))
	if d.Value() != "elXlo" {
		t.Fatalf("Delete: value=%q", d.Value())
	}
	d.HandleKey(kKind(term.KeyEnd))
	if d.Cursor() != 5 {
		t.Fatalf("End: cursor=%d", d.Cursor())
	}
	d.HandleKey(kKind(term.KeyBackspace))
	if d.Value() != "elXl" {
		t.Fatalf("Backspace: value=%q", d.Value())
	}
	// Ctrl+A / Ctrl+E.
	d.HandleKey(kKind(term.KeyCtrlE))
	if d.Cursor() != 4 {
		t.Fatalf("Ctrl+E: cursor=%d", d.Cursor())
	}
	d.HandleKey(kKind(term.KeyCtrlA))
	if d.Cursor() != 0 {
		t.Fatalf("Ctrl+A: cursor=%d", d.Cursor())
	}
	// Ctrl+K удаляет до конца строки.
	d.HandleKey(kKind(term.KeyRight))
	d.HandleKey(kKind(term.KeyCtrlK))
	if d.Value() != "e" {
		t.Fatalf("Ctrl+K: value=%q", d.Value())
	}
	// Ctrl+U очищает всё.
	d.HandleKey(kKind(term.KeyCtrlU))
	if d.Value() != "" || d.Cursor() != 0 {
		t.Fatalf("Ctrl+U: value=%q cursor=%d", d.Value(), d.Cursor())
	}
	// Ctrl+W удаляет слово слева от курсора.
	typeKeys(d, "one two")
	d.HandleKey(kKind(term.KeyCtrlW))
	if d.Value() != "one " {
		t.Fatalf("Ctrl+W: value=%q", d.Value())
	}
}

// TestInputDialogEnterEscCtrlC: Enter принимает значение, Esc и Ctrl+C отменяют.
func TestInputDialogEnterEscCtrlC(t *testing.T) {
	d := newInputDialog("Title", "Prompt", "abc", false, nil, "en")
	res := d.HandleKey(kKind(term.KeyEnter))
	if !res.Closed || !res.Accepted || res.Value != "abc" {
		t.Errorf("Enter: %+v", res)
	}
	for _, k := range []term.Key{kKind(term.KeyEsc), kKind(term.KeyCtrlC)} {
		d := newInputDialog("Title", "Prompt", "abc", false, nil, "en")
		res := d.HandleKey(k)
		if !res.Closed || res.Accepted || res.Value != "" {
			t.Errorf("%v: %+v, ожидалась отмена", k, res)
		}
	}
}

// TestInputDialogMasked: секрет не виден, звёзд столько же, сколько рун.
func TestInputDialogMasked(t *testing.T) {
	d := newInputDialog("API key", "Enter key", "", true, nil, "en")
	typeKeys(d, "s3cr3t")
	lines := stripAll(d.Render(40))
	joined := strings.Join(lines, "\n")
	if strings.Contains(joined, "s3cr3t") {
		t.Fatalf("секрет виден в кадре:\n%s", joined)
	}
	if got := strings.Count(joined, "*"); got != 6 {
		t.Fatalf("масок = %d, ожидалось 6:\n%s", got, joined)
	}
	for i, ln := range lines {
		if w := StringWidth(ln); w != 40 {
			t.Errorf("строка %d шириной %d, ожидалось 40", i, w)
		}
	}
}

// TestInputDialogPaste: вставка очищается до однострочного текста.
func TestInputDialogPaste(t *testing.T) {
	d := newInputDialog("Title", "Prompt", "", false, nil, "en")
	d.HandleKey(term.Key{Kind: term.KeyPaste, Paste: "a\r\nb\tc\x1b[31mX"})
	if got := d.Value(); got != "a b cX" {
		t.Fatalf("вставка = %q, ожидалось %q", got, "a b cX")
	}
	if strings.ContainsAny(d.Value(), "\n\r\t\x1b") {
		t.Fatalf("вставка содержит управляющие символы: %q", d.Value())
	}
	// Вставка в середину строки.
	d2 := newInputDialog("Title", "Prompt", "ab", false, nil, "en")
	d2.HandleKey(kKind(term.KeyLeft))
	d2.HandleKey(term.Key{Kind: term.KeyPaste, Paste: "XY"})
	if d2.Value() != "aXYb" {
		t.Errorf("вставка в середину = %q", d2.Value())
	}
}

// TestInputDialogNarrowWidth: на узкой ширине все строки ровно width, курсор
// и хвост длинного текста видны (горизонтальный скролл).
func TestInputDialogNarrowWidth(t *testing.T) {
	for _, width := range []int{20, 12, 8} {
		d := newInputDialog("Some long dialog title", "Long prompt text that wraps", "0123456789abcdef", false, nil, "en")
		lines := d.Render(width)
		for i, ln := range lines {
			if w := StringWidth(ln); w != width {
				t.Errorf("width=%d: строка %d шириной %d: %q", width, i, w, stripSGR(ln))
			}
		}
		flat := strings.Join(stripAll(lines), "\n")
		if !strings.Contains(flat, "ef") {
			t.Errorf("width=%d: хвост значения не виден:\n%s", width, flat)
		}
		last := lines[len(lines)-1]
		if !strings.Contains(last, "╰") || !strings.Contains(last, "╯") {
			t.Errorf("width=%d: нижняя рамка не видна:\n%s", width, flat)
		}
		if width >= 12 && !strings.Contains(flat, "Enter") {
			t.Errorf("width=%d: подсказка клавиш не видна:\n%s", width, flat)
		}
	}
	// На обычной ширине подсказка клавиш помещается целиком.
	wide := strings.Join(stripAll(newInputDialog("T", "P", "", false, nil, "en").Render(50)), "\n")
	if !strings.Contains(wide, "Esc") || !strings.Contains(wide, "Enter") {
		t.Errorf("подсказка клавиш не поместилась: %s", wide)
	}
	// В цветной теме курсор инвертирован.
	d := newInputDialog("Title", "Prompt", "abc", false, NewTheme("dark", map[string]string{}), "en")
	joined := strings.Join(d.Render(30), "\n")
	if !strings.Contains(joined, "\x1b[7m") {
		t.Errorf("курсор не инвертирован в цветной теме: %q", joined)
	}
}
