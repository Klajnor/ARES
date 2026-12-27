package tui

import (
	"strings"
	"testing"

	"ares/internal/agent"
	"ares/internal/term"
)

// TestSanitizeText: в кадре остаются только SGR-последовательности, остальные
// escape-последовательности удаляются, управляющие символы заменяются пробелом.
func TestSanitizeText(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"обычный текст не меняется", "привет, мир", "привет, мир"},
		{"SGR сохраняется", "\x1b[31mred\x1b[0m", "\x1b[31mred\x1b[0m"},
		{"очистка экрана удаляется", "a\x1b[2Jb", "ab"},
		{"курсор домой удаляется", "a\x1b[Hb", "ab"},
		{"скрытие курсора удаляется", "a\x1b[?25lb", "ab"},
		{"синхронный вывод удаляется", "a\x1b[?2026hb", "ab"},
		{"OSC удаляется", "a\x1b]0;title\x07b", "ab"},
		{"двухбайтная ESC удаляется", "a\x1bcb", "ab"},
		{"BEL заменяется пробелом", "a\x07b", "a b"},
		{"CR и BS заменяются пробелом", "a\rb", "a b"},
		{"табуляция сохраняется", "a\tb", "a\tb"},
		{"перевод строки сохраняется", "a\nb", "a\nb"},
		{"C1 заменяется пробелом", "a\u009bb", "a b"},
	}
	for _, tc := range cases {
		if got := sanitizeText(tc.in); got != tc.want {
			t.Errorf("%s: sanitizeText(%q) = %q, ожидалось %q", tc.name, tc.in, got, tc.want)
		}
	}
}

// TestSanitizeInput: в редактор escape-последовательности не попадают вовсе.
func TestSanitizeInput(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"\x1b[31mabc\x1b[0m", "abc"},
		{"a\x1b[2Jb", "ab"},
		{"a\x07b", "a b"},
		{"a\x1b]0;title\x07b", "ab"},
		{"обычный текст", "обычный текст"},
	}
	for _, tc := range cases {
		if got := sanitizeInput(tc.in); got != tc.want {
			t.Errorf("sanitizeInput(%q) = %q, ожидалось %q", tc.in, got, tc.want)
		}
	}
}

// TestRenderSanitizesUntrustedText: чужой вывод (ответ модели, результат
// инструмента, событие ошибки) не попадает в кадр с управляющими
// последовательностями и не ломает ширину строк.
func TestRenderSanitizesUntrustedText(t *testing.T) {
	const w = 40
	r := newRenderer(NewTheme("mono", nil), "en", w)
	bad := "hi\x1b[2J\x1b[1;1H\x07!" + strings.Repeat("x", 10)

	lines := r.BlockLines(block{kind: blockAssistant, role: "worker", text: bad})
	joined := strings.Join(lines, "\n")
	for _, forbidden := range []string{"\x1b[2J", "\x1b[1;1H", "\x07"} {
		if strings.Contains(joined, forbidden) {
			t.Errorf("в кадре осталась запрещённая последовательность %q: %q", forbidden, joined)
		}
	}
	if !strings.Contains(joined, "hi") || !strings.Contains(joined, "!") {
		t.Errorf("текст ответа потерян: %q", joined)
	}
	for i, ln := range lines {
		if sw := StringWidth(ln); sw > w {
			t.Errorf("строка %d шире кадра: %d > %d", i, sw, w)
		}
	}
	// Результат инструмента чистится так же.
	res := strings.Join(r.BlockLines(block{kind: blockToolResult, text: "out\x1b[2J\x1b[?1049hput"}), "\n")
	if strings.Contains(res, "\x1b[2J") || strings.Contains(res, "\x1b[?1049h") {
		t.Errorf("в результате инструмента остались управляющие последовательности: %q", res)
	}
	// События (ошибки) тоже: чистятся текстовые поля, оформление темы остаётся.
	ev := strings.Join(r.BlockLines(block{kind: blockEvent, ev: agent.AgentEvent{
		Type: agent.EventError, Role: "worker", Message: "boom\x1b[2J\x07",
	}}), "\n")
	if strings.Contains(ev, "\x1b[2J") || strings.Contains(ev, "\x07") {
		t.Errorf("в событии остались управляющие последовательности: %q", ev)
	}
	dark := newRenderer(NewTheme("dark", map[string]string{}), "en", w)
	colored := strings.Join(dark.BlockLines(block{kind: blockError, text: "boom\x1b[2J"}), "\n")
	if strings.Contains(colored, "\x1b[2J") {
		t.Errorf("в ошибке осталась очистка экрана: %q", colored)
	}
	if !strings.Contains(colored, "\x1b[") {
		t.Errorf("потеряно оформление темы: %q", colored)
	}
}

// TestDialogsSanitizeText: содержимое диалогов (заметки, проекты, заголовки
// списков) чистится, а фильтр списка не принимает управляющие руны.
func TestDialogsSanitizeText(t *testing.T) {
	th := NewTheme("mono", nil)
	d := newInfoDialog("Note", "text\x1b[2J\x07more", th, "en")
	lines := d.Render(40)
	joined := strings.Join(stripAll(lines), "\n")
	if strings.Contains(joined, "\x1b[2J") || strings.Contains(joined, "\x07") {
		t.Errorf("в info-диалоге остались управляющие последовательности: %q", joined)
	}
	for i, ln := range lines {
		if sw := StringWidth(ln); sw != 40 {
			t.Errorf("строка %d шириной %d, ожидалось 40", i, sw)
		}
	}
	// Вставка с escape-последовательностью не оставляет ESC в фильтре.
	s := newSelectDialog("Pick", selectItems(2), th, "en")
	s.HandleKey(term.Key{Kind: term.KeyPaste, Paste: "a\x1b[2Jb\x07"})
	if f := s.Filter(); strings.ContainsAny(f, "\x1b\x07") {
		t.Errorf("в фильтре остались управляющие символы: %q", f)
	}
	filtered := strings.Join(stripAll(s.Render(40)), "\n")
	if strings.Contains(filtered, "\x1b[2J") {
		t.Errorf("очистка экрана попала в кадр списка: %q", filtered)
	}
}

// TestEditorSanitizesPaste: вставка из буфера обмена не приносит в редактор
// управляющие символы и escape-последовательности.
func TestEditorSanitizesPaste(t *testing.T) {
	e := NewEditor(NewTheme("mono", nil))
	e.InsertString("a\x1b[2Jb\x07c\tтаб")
	text := e.Text()
	if strings.ContainsAny(text, "\x1b\x07") {
		t.Errorf("в тексте редактора остались управляющие символы: %q", text)
	}
	for _, r := range text {
		if isControlRune(r) {
			t.Errorf("в тексте редактора управляющая руна %U: %q", r, text)
		}
	}
	if !strings.Contains(text, "таб") {
		t.Errorf("текст вставки потерян: %q", text)
	}
	e2 := NewEditor(NewTheme("mono", nil))
	e2.InsertRune(0x1b)
	e2.InsertRune(0x07)
	if got := e2.Text(); got != "  " {
		t.Errorf("управляющие руны не заменены пробелами: %q", got)
	}
}
