package tui

import (
	"fmt"
	"strings"
	"testing"
)

// TestEditorInsertDelete — вставка и удаление символов (включая UTF-8).
func TestEditorInsertDelete(t *testing.T) {
	e := NewEditor(nil)
	for _, r := range "привет" {
		e.InsertRune(r)
	}
	if e.Text() != "привет" {
		t.Fatalf("Text = %q", e.Text())
	}
	e.Backspace()
	if e.Text() != "приве" {
		t.Errorf("после Backspace = %q", e.Text())
	}
	e.MoveLeft()
	e.MoveLeft()
	e.Delete()
	if e.Text() != "прие" {
		t.Errorf("после Delete = %q", e.Text())
	}
	if row, col := e.Cursor(); row != 0 || col != 3 {
		t.Errorf("курсор = (%d,%d), want (0,3)", row, col)
	}
	// Backspace в начале строки склеивает со предыдущей.
	e.SetText("abc\ndef")
	e.Home()
	e.Backspace()
	if got := e.Text(); got != "abcdef" {
		t.Errorf("склейка строк = %q", got)
	}
	// Delete в конце строки склеивает со следующей.
	e.SetText("abc\ndef")
	e.DocHome()
	e.End()
	e.Delete()
	if got := e.Text(); got != "abcdef" {
		t.Errorf("склейка Delete = %q", got)
	}
}

// TestEditorMoves — перемещение курсора, включая переходы через границы строк.
func TestEditorMoves(t *testing.T) {
	e := NewEditor(nil)
	e.SetText("abc\nde")
	if row, col := e.Cursor(); row != 1 || col != 2 {
		t.Fatalf("стартовый курсор = (%d,%d)", row, col)
	}
	e.Home()
	e.MoveLeft() // переход на предыдущую строку (в её конец)
	if row, col := e.Cursor(); row != 0 || col != 3 {
		t.Errorf("MoveLeft через границу = (%d,%d), want (0,3)", row, col)
	}
	e.MoveRight() // переход на следующую строку (в её начало)
	if row, col := e.Cursor(); row != 1 || col != 0 {
		t.Errorf("MoveRight через границу = (%d,%d), want (1,0)", row, col)
	}
	e.MoveRight()
	if row, col := e.Cursor(); row != 1 || col != 1 {
		t.Errorf("MoveRight = (%d,%d), want (1,1)", row, col)
	}
	e.DocHome()
	if row, col := e.Cursor(); row != 0 || col != 0 {
		t.Errorf("Ctrl+A = (%d,%d)", row, col)
	}
	e.DocEnd()
	if row, col := e.Cursor(); row != 1 || col != 2 {
		t.Errorf("Ctrl+E = (%d,%d)", row, col)
	}
	e.Home()
	e.End()
	if row, col := e.Cursor(); row != 1 || col != 2 {
		t.Errorf("Home/End = (%d,%d)", row, col)
	}
}

// TestEditorDesiredColumn: Up/Down помнят желаемую колонку.
func TestEditorDesiredColumn(t *testing.T) {
	e := NewEditor(nil)
	e.SetText("abcdef\nx\nabcdef")
	if row, col := e.Cursor(); row != 2 || col != 6 {
		t.Fatalf("курсор = (%d,%d)", row, col)
	}
	e.MoveUp() // на строку "x" → колонка 1, желаемая остаётся 6
	if row, col := e.Cursor(); row != 1 || col != 1 {
		t.Fatalf("после MoveUp = (%d,%d), want (1,1)", row, col)
	}
	e.MoveUp() // на "abcdef" → колонка 6
	if row, col := e.Cursor(); row != 0 || col != 6 {
		t.Errorf("желаемая колонка потеряна: (%d,%d), want (0,6)", row, col)
	}
	e.MoveDown()
	e.MoveDown()
	if row, col := e.Cursor(); row != 2 || col != 6 {
		t.Errorf("MoveDown = (%d,%d), want (2,6)", row, col)
	}
}

// TestEditorLineOperations — Ctrl+K, Ctrl+W, Ctrl+U.
func TestEditorLineOperations(t *testing.T) {
	e := NewEditor(nil)
	e.SetText("hello world")
	e.MoveLeft()
	e.MoveLeft() // перед "ld"... позиция 9
	e.DeleteToLineEnd()
	if got := e.Text(); got != "hello wor" {
		t.Errorf("Ctrl+K = %q", got)
	}
	e.SetText("one two three")
	e.DeleteWord()
	if got := e.Text(); got != "one two " {
		t.Errorf("Ctrl+W = %q", got)
	}
	e.ClearAll()
	if !e.Empty() {
		t.Errorf("Ctrl+U должен очищать текст: %q", e.Text())
	}
}

// TestEditorPaste: многострочная вставка.
func TestEditorPaste(t *testing.T) {
	e := NewEditor(nil)
	e.InsertString("раз\r\nдва\nтри")
	if got := e.Text(); got != "раз\nдва\nтри" {
		t.Errorf("paste = %q", got)
	}
	if e.RowCount() != 3 {
		t.Errorf("строк = %d, want 3", e.RowCount())
	}
	if row, col := e.Cursor(); row != 2 || col != 3 {
		t.Errorf("курсор после paste = (%d,%d)", row, col)
	}
	e.ClearAll()
	e.InsertString("a\tb")
	if got := e.Text(); got != "a    b" {
		t.Errorf("табуляция в paste = %q", got)
	}
}

// TestEditorHistory: история с черновиком, без дублей, лимит 100.
func TestEditorHistory(t *testing.T) {
	e := NewEditor(nil)
	e.PushHistory("первое")
	e.PushHistory("второе")
	e.PushHistory("второе") // дубль подряд не добавляется
	if e.HistoryLen() != 2 {
		t.Fatalf("история = %d, want 2", e.HistoryLen())
	}
	e.InsertString("чернови")
	if !e.HistoryPrev() || e.Text() != "второе" {
		t.Fatalf("HistoryPrev = %q", e.Text())
	}
	if !e.HistoryPrev() || e.Text() != "первое" {
		t.Fatalf("HistoryPrev 2 = %q", e.Text())
	}
	if e.HistoryPrev() {
		t.Error("дальше истории быть не должно")
	}
	if !e.HistoryNext() || e.Text() != "второе" {
		t.Fatalf("HistoryNext = %q", e.Text())
	}
	if !e.HistoryNext() || e.Text() != "чернови" {
		t.Fatalf("черновик не восстановлен: %q", e.Text())
	}
	// Лимит истории.
	e2 := NewEditor(nil)
	for i := 0; i < 150; i++ {
		e2.PushHistory(fmt.Sprintf("msg-%d", i))
	}
	if e2.HistoryLen() != historyLimit {
		t.Errorf("история = %d, want %d", e2.HistoryLen(), historyLimit)
	}
	e2.HistoryPrev()
	if e2.Text() != "msg-149" {
		t.Errorf("последняя запись = %q", e2.Text())
	}
}

// TestEditorRender — рамка, prompt, высота 1..6, ширина.
func TestEditorRender(t *testing.T) {
	th := NewTheme("mono", nil)
	e := NewEditor(th)
	lines := e.Render(20)
	if len(lines) != 3 {
		t.Fatalf("пустой редактор: строк %d, want 3", len(lines))
	}
	if !strings.HasPrefix(lines[0], "╭") || !strings.HasSuffix(lines[0], "╮") {
		t.Errorf("верхняя рамка = %q", lines[0])
	}
	if !strings.HasPrefix(lines[2], "╰") || !strings.HasSuffix(lines[2], "╯") {
		t.Errorf("нижняя рамка = %q", lines[2])
	}
	if !strings.Contains(lines[1], "›") {
		t.Errorf("нет prompt: %q", lines[1])
	}
	for i, ln := range lines {
		if w := StringWidth(ln); w != 20 {
			t.Errorf("строка %d шириной %d, want 20: %q", i, w, ln)
		}
	}
	e.InsertString("привет")
	lines = e.Render(20)
	if !strings.Contains(lines[1], "привет") {
		t.Errorf("текст не отрисован: %q", lines[1])
	}
	// Высота растёт по содержимому, но не больше 6 строк.
	e.InsertString("\n1\n2\n3\n4\n5\n6\n7\n8")
	lines = e.Render(20)
	if len(lines) != editorMaxRows+2 {
		t.Errorf("высокий редактор: строк %d, want %d", len(lines), editorMaxRows+2)
	}
	// Горизонтальный сдвиг: длинная строка не ломает рамку.
	e.ClearAll()
	e.InsertString(strings.Repeat("ж", 60))
	lines = e.Render(20)
	for i, ln := range lines {
		if w := StringWidth(ln); w != 20 {
			t.Errorf("после сдвига строка %d шириной %d: %q", i, w, ln)
		}
	}
	if !strings.HasSuffix(lines[len(lines)-2], "│") {
		t.Errorf("нижняя строка контента без рамки: %q", lines[len(lines)-2])
	}
	// С цветной темой рамка содержит SGR.
	eCol := NewEditor(NewTheme("dark", map[string]string{}))
	if got := eCol.Render(20)[0]; !strings.Contains(got, "\x1b[") {
		t.Errorf("рамка без цвета: %q", got)
	}
}

// TestEditorRenderCursor: курсор отображается инверсией в цветной теме.
func TestEditorRenderCursor(t *testing.T) {
	e := NewEditor(NewTheme("dark", map[string]string{}))
	e.InsertString("abc")
	e.MoveLeft()
	lines := e.Render(20)
	if !strings.Contains(lines[1], "\x1b[7mc\x1b[0m") {
		t.Errorf("символ под курсором не инвертирован: %q", lines[1])
	}
	if w := StringWidth(lines[1]); w != 20 {
		t.Errorf("ширина строки с курсором = %d: %q", w, lines[1])
	}
}
