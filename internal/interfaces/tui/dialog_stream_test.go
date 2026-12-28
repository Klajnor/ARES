package tui

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"ares/internal/agent"
	"ares/internal/app"
	"ares/internal/config"
	"ares/internal/i18n"
	"ares/internal/term"
)

// vtScreen — минимальный эмулятор терминала для регрессионных тестов кадра:
// понимает CUP (ESC[row;colH), очистку экрана (ESC[2J), игнорирует SGR/OSC и
// прочие CSI-последовательности, широкие руны раскладывает по колонкам.
type vtScreen struct {
	w, h   int
	rows   [][]rune // 0 — вторая половина широкой руны
	row, c int      // курсор 0-based
}

func newVTScreen(w, h int) *vtScreen {
	s := &vtScreen{w: w, h: h, rows: make([][]rune, h)}
	for i := range s.rows {
		s.rows[i] = make([]rune, w)
		for j := range s.rows[i] {
			s.rows[i][j] = ' '
		}
	}
	return s
}

func (s *vtScreen) clear() {
	for i := range s.rows {
		for j := range s.rows[i] {
			s.rows[i][j] = ' '
		}
	}
}

func (s *vtScreen) put(r rune, width int) {
	if s.row < 0 || s.row >= s.h || s.c < 0 || s.c >= s.w {
		return
	}
	if width < 1 {
		width = 1
	}
	if s.c+width > s.w {
		return
	}
	s.rows[s.row][s.c] = r
	for k := 1; k < width; k++ {
		s.rows[s.row][s.c+k] = 0
	}
	s.c += width
}

// apply применяет вывод терминала (последовательности Screen.Render + OSC).
func (s *vtScreen) apply(out string) {
	rs := []rune(out)
	for i := 0; i < len(rs); {
		r := rs[i]
		if r == 0x1b {
			if i+1 < len(rs) && rs[i+1] == '[' {
				j := i + 2
				for j < len(rs) && !(rs[j] >= 0x40 && rs[j] <= 0x7e) {
					j++
				}
				if j >= len(rs) {
					return
				}
				params := string(rs[i+2 : j])
				final := rs[j]
				switch final {
				case 'H':
					row, col := 1, 1
					parts := strings.Split(params, ";")
					if len(parts) > 0 && parts[0] != "" {
						if n, err := strconv.Atoi(parts[0]); err == nil && n > 0 {
							row = n
						}
					}
					if len(parts) > 1 && parts[1] != "" {
						if n, err := strconv.Atoi(parts[1]); err == nil && n > 0 {
							col = n
						}
					}
					s.row, s.c = row-1, col-1
				case 'J':
					if params == "2" || params == "" {
						s.clear()
						s.row, s.c = 0, 0
					}
				}
				i = j + 1
				continue
			}
			if i+1 < len(rs) && rs[i+1] == ']' {
				j := i + 2
				for j < len(rs) {
					if rs[j] == 0x07 {
						j++
						break
					}
					if rs[j] == 0x1b && j+1 < len(rs) && rs[j+1] == '\\' {
						j += 2
						break
					}
					j++
				}
				i = j
				continue
			}
			i++
			continue
		}
		if r < 0x20 {
			i++
			continue
		}
		s.put(r, RuneWidth(r))
		i++
	}
}

// rowText возвращает видимый текст строки (row 0-based): широкие руны один раз,
// вторая половина (0) пропускается.
func (s *vtScreen) rowText(row int) string {
	if row < 0 || row >= s.h {
		return ""
	}
	var b strings.Builder
	for _, r := range s.rows[row] {
		if r != 0 {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// colText возвращает видимые символы в колонках [from, to) строки row.
func (s *vtScreen) colText(row, from, to int) string {
	if row < 0 || row >= s.h {
		return ""
	}
	if from < 0 {
		from = 0
	}
	if to > s.w {
		to = s.w
	}
	var b strings.Builder
	for j := from; j < to && j < s.w; j++ {
		if r := s.rows[row][j]; r != 0 {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// cupRows вытаскивает номера строк (1-based) из CUP-последовательностей вывода.
func cupRows(out string) []int {
	var rows []int
	rs := []rune(out)
	for i := 0; i < len(rs); i++ {
		if rs[i] != 0x1b || i+1 >= len(rs) || rs[i+1] != '[' {
			continue
		}
		j := i + 2
		for j < len(rs) && !(rs[j] >= 0x40 && rs[j] <= 0x7e) {
			j++
		}
		if j >= len(rs) {
			break
		}
		if rs[j] == 'H' {
			params := string(rs[i+2 : j])
			if semi := strings.IndexByte(params, ';'); semi >= 0 {
				params = params[:semi]
			}
			if n, err := strconv.Atoi(params); err == nil && n > 0 {
				rows = append(rows, n)
			}
		}
		i = j
	}
	return rows
}

// TestDialogRowsStableWhileTranscriptStreams: пока диалог открыт поверх
// активного хода (дельты, события инструментов, тик спиннера, растущий
// транскрипт), строки диалога на экране не меняются и не переотправляются
// (нет CUP на их строки), прямоугольник диалога стабилен; после закрытия
// фон восстанавливается.
func TestDialogRowsStableWhileTranscriptStreams(t *testing.T) {
	th := NewTheme("mono", nil)
	tr := &memTerminal{w: 100, h: 30, mouse: true}
	a := &fsApp{
		rt:    &app.Runtime{Config: config.Config{Provider: "deepseek", Model: "deepseek-flash", Mouse: true}},
		term:  tr,
		th:    th,
		lang:  "en",
		tr:    func(key string, args ...any) string { return i18n.T("en", key, args...) },
		sg:    NewSuggest(),
		nowFn: time.Now,
	}
	a.scr = NewScreen(100, 30)
	a.ed = NewEditor(th)

	// Транскрипт заметно длиннее экрана (> 30 строк), чтобы кадр под диалогом
	// заполнялся строками транскрипта, которые сдвигаются при росте.
	var text strings.Builder
	for i := 0; i < 60; i++ {
		text.WriteString("transcript line ")
		text.WriteString(strconv.Itoa(i))
		text.WriteString(strings.Repeat(" x", 6))
		text.WriteString("\n")
	}
	a.blocks = []block{{kind: blockPlain, text: text.String()}}
	a.running = true
	a.openConfirm("Confirm", "Continue running?", nil)

	vt := newVTScreen(100, 30)

	// drawStep рисует кадр и возвращает только новый вывод + его CUP-строки.
	drawStep := func() (string, []int) {
		mark := len(tr.out.String())
		a.draw()
		out := tr.out.String()[mark:]
		vt.apply(out)
		return out, cupRows(out)
	}

	// checkDialog сверяет прямоугольник/содержимое диалога на виртуальном экране;
	// changed=true — диалог только что изменился (CUP на его строки допустим).
	checkDialog := func(step string, rows []int, changed bool) {
		t.Helper()
		rect := a.dlgRect
		if !rect.valid || rect.h <= 0 {
			t.Fatalf("%s: прямоугольник диалога невалиден: %+v", step, rect)
		}
		wantLines := a.dlg.Render(dialogWidth(100))
		if len(wantLines) > rect.h {
			wantLines = wantLines[:rect.h]
		}
		if len(wantLines) != rect.h {
			t.Fatalf("%s: высота диалога %d, строк %d", step, rect.h, len(wantLines))
		}
		if rect.x+rect.w > 100 || rect.y+rect.h > 30 {
			t.Fatalf("%s: прямоугольник диалога вне экрана: %+v", step, rect)
		}
		for i, dl := range wantLines {
			row := rect.y + i
			if got, want := vt.colText(row, rect.x, rect.x+rect.w), stripSGR(dl); got != want {
				t.Errorf("%s: строка диалога %d не совпала на экране:\n получено: %q\n ожидалось: %q", step, i, got, want)
			}
			if left := strings.TrimSpace(vt.colText(row, 0, rect.x)); left != "" {
				t.Errorf("%s: строка %d слева от диалога не пуста: %q", step, row, left)
			}
			if right := strings.TrimSpace(vt.colText(row, rect.x+rect.w, 100)); right != "" {
				t.Errorf("%s: строка %d справа от диалога не пуста: %q", step, row, right)
			}
		}
		if !changed {
			for _, r := range rows {
				if r-1 >= rect.y && r-1 < rect.y+rect.h {
					t.Errorf("%s: переотправлена строка %d, занятая неизменным диалогом (y=%d..%d)", step, r-1, rect.y, rect.y+rect.h-1)
				}
			}
		}
	}

	// Первый кадр — полная перерисовка (диалог появляется впервые).
	drawStep()
	rect0 := a.dlgRect
	checkDialog("initial", nil, true)

	beforeRow0 := vt.rowText(0)
	beforeSnap := make([]string, 30)
	for i := range beforeSnap {
		beforeSnap[i] = vt.rowText(i)
	}

	delta := func(step, text string) {
		t.Helper()
		a.handleEvent(agent.AgentEvent{Type: agent.EventAssistantDelta, Role: agent.RoleOrchestrator, Text: text})
		_, rows := drawStep()
		if a.dlgRect != rect0 {
			t.Fatalf("%s: прямоугольник диалога сдвинулся: %+v -> %+v", step, rect0, a.dlgRect)
		}
		checkDialog(step, rows, false)
	}
	// Дельты с переводами строк растят транскрипт — фон под диалогом меняется.
	delta("delta-1", "\nstream line A1\nstream line A2")
	delta("delta-2", "\nstream line B1\nstream line B2\nstream line B3")
	delta("delta-3", "\nstream line C1")

	// Тик спиннера (100 мс в рантайме) — фон меняется, диалог нет.
	a.spin++
	_, rows := drawStep()
	if a.dlgRect != rect0 {
		t.Fatalf("spin: прямоугольник диалога сдвинулся: %+v -> %+v", rect0, a.dlgRect)
	}
	checkDialog("spin", rows, false)

	// Событие старта инструмента добавляет блок в транскрипт.
	a.handleEvent(agent.AgentEvent{Type: agent.EventToolStart, Role: agent.RoleOrchestrator, Name: "grep", Arguments: json.RawMessage(`{"pattern":"x"}`)})
	_, rows = drawStep()
	if a.dlgRect != rect0 {
		t.Fatalf("tool-start: прямоугольник диалога сдвинулся: %+v -> %+v", rect0, a.dlgRect)
	}
	checkDialog("tool-start", rows, false)

	// Финальный assistant_text заменяет потоковый блок многострочным текстом.
	a.handleEvent(agent.AgentEvent{Type: agent.EventAssistantText, Role: agent.RoleOrchestrator, Text: "final line 1\nfinal line 2\nfinal line 3"})
	_, rows = drawStep()
	if a.dlgRect != rect0 {
		t.Fatalf("assistant-text: прямоугольник диалога сдвинулся: %+v -> %+v", rect0, a.dlgRect)
	}
	checkDialog("assistant-text", rows, false)

	// Тест не должен быть пустым: фон (вне диалога) реально изменился.
	changedBg := false
	for i := 0; i < 30; i++ {
		if a.dlgRect.y <= i && i < a.dlgRect.y+a.dlgRect.h {
			continue
		}
		if vt.rowText(i) != beforeSnap[i] {
			changedBg = true
			break
		}
	}
	if !changedBg && vt.rowText(0) == beforeRow0 {
		t.Fatal("фон под диалогом не менялся — тест не проверяет стабильность")
	}

	// Закрытие диалога: строки фона восстанавливаются (рамки диалога на экране нет).
	a.handleKey(kKind(term.KeyEsc))
	if a.dlg != nil {
		t.Fatalf("Esc не закрыл confirm: %T", a.dlg)
	}
	_, rows = drawStep()
	for i := 0; i < 30; i++ {
		row := vt.rowText(i)
		if strings.Contains(row, "─ Confirm") || strings.Contains(row, "Continue running?") {
			t.Errorf("после закрытия диалога строка %d всё ещё содержит диалог: %q", i, row)
		}
	}
	// Строки бывшего диалога переотправлены (фон вернулся).
	restored := false
	for _, r := range rows {
		if r-1 >= rect0.y && r-1 < rect0.y+rect0.h {
			restored = true
			break
		}
	}
	if !restored {
		t.Error("после закрытия диалога строки под ним не перерисованы")
	}
}
