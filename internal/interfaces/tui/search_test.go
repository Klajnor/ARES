package tui

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"ares/internal/agent"
	"ares/internal/i18n"
	"ares/internal/term"
)

// newSearchTestApp — минимальный fsApp с транскриптом > 120 строк и маркерами:
// needle_alpha в блоках 5, 30, 55; NEEDLE_ALPHA (верхний регистр) в блоке 31;
// needle_beta в блоке 3 (близко к верху — для проверки прокрутки к совпадению).
func newSearchTestApp(t *testing.T) *fsApp {
	t.Helper()
	a := newVerboseTestApp(t)
	a.term = &memTerminal{w: 100, h: 30}
	for i := 0; i < 60; i++ {
		lines := []string{
			"блок " + twoDigits(i) + ": обычный текст сообщения",
			"вторая строка блока " + twoDigits(i) + " без совпадений",
			"третья строка блока " + twoDigits(i) + " тоже чистая",
		}
		switch i {
		case 3:
			lines[0] = "блок 03: уникальный needle_beta маркер"
		case 5:
			lines[0] = "блок 05: ранний needle_alpha маркер"
		case 30:
			lines[1] = "блок 30: средний NEEDLE_ALPHA маркер"
		case 55:
			lines[2] = "блок 55: поздний needle_alpha маркер"
		}
		a.blocks = append(a.blocks, block{kind: blockAssistant, role: agent.RoleWorker, text: strings.Join(lines, "\n")})
	}
	return a
}

func twoDigits(n int) string {
	if n < 10 {
		return "0" + string(rune('0'+n))
	}
	return string([]rune{rune('0' + n/10), rune('0' + n%10)})
}

// plainSearchLine снимает SGR/escape-атомы независимым от прода способом (splitAtoms).
func plainSearchLine(s string) string {
	var b strings.Builder
	for _, at := range splitAtoms(s) {
		if at.kind != atomEsc {
			b.WriteString(at.text)
		}
	}
	return b.String()
}

func expectedSearchMatches(a *fsApp, query string) []int {
	w, _ := a.termSize()
	r := a.newFrameRenderer(w)
	lines := a.transcriptLines(r)
	q := strings.ToLower(query)
	var out []int
	for i, ln := range lines {
		if strings.Contains(strings.ToLower(plainSearchLine(ln)), q) {
			out = append(out, i)
		}
	}
	return out
}

func typeSearchRunes(a *fsApp, text string) {
	for _, r := range text {
		a.handleKey(term.Key{Kind: term.KeyRune, Rune: r})
	}
}

// viewportShowsLine сообщает, видна ли строка lineIdx транскрипта в реальном
// окне viewportLines (тем же методе, что рисует экран).
func viewportShowsLine(a *fsApp, lineIdx int) bool {
	w, _ := a.termSize()
	r := a.newFrameRenderer(w)
	lines := a.transcriptLines(r)
	if lineIdx < 0 || lineIdx >= len(lines) {
		return false
	}
	want := plainSearchLine(lines[lineIdx])
	for _, vp := range a.viewportLines(r, a.bodyH) {
		if plainSearchLine(vp) == want {
			return true
		}
	}
	return false
}

func TestTranscriptSearchCtrlFOpenTypeCounterAndDraftKept(t *testing.T) {
	a := newSearchTestApp(t)
	a.bodyH = 10
	a.ed.SetText("draft-keep")
	if a.searchMode {
		t.Fatal("searchMode должен быть false по умолчанию")
	}

	// Ctrl+F открывает строку поиска; черновик редактора остаётся нетронутым.
	a.handleKey(term.Key{Kind: term.KeyRune, Rune: 'f', Ctrl: true})
	if !a.searchMode {
		t.Fatal("Ctrl+F должен открыть строку поиска")
	}
	if a.ed.Text() != "draft-keep" {
		t.Fatalf("черновик редактора изменён при открытии поиска: %q", a.ed.Text())
	}

	typeSearchRunes(a, "needle_alpha")
	if a.searchQuery != "needle_alpha" {
		t.Fatalf("searchQuery = %q, want needle_alpha", a.searchQuery)
	}
	if a.ed.Text() != "draft-keep" {
		t.Fatalf("ввод в строке поиска попал в редактор: %q", a.ed.Text())
	}
	want := expectedSearchMatches(a, "needle_alpha")
	if len(want) != 3 {
		t.Fatalf("ожидалось 3 строки с needle_alpha, получено %d: %v", len(want), want)
	}
	if !reflect.DeepEqual(a.searchMatches, want) {
		t.Fatalf("searchMatches = %v, want %v", a.searchMatches, want)
	}
	if a.searchIdx != 0 {
		t.Fatalf("searchIdx = %d, want 0 (первое совпадение сверху)", a.searchIdx)
	}

	w, _ := a.termSize()
	r := a.newFrameRenderer(w)
	bar := a.searchBarLine(r, w)
	if !strings.Contains(bar, "Search: needle_alpha (1/3)") {
		t.Errorf("searchBarLine без запроса/счётчика: %q", bar)
	}
	if !strings.Contains(bar, "RoleFooterHint") && bar == "" {
		t.Errorf("пустая строка поиска")
	}

	// Повторный Ctrl+F в строке поиска — следующее совпадение, 'f' в запрос не попадает.
	a.handleKey(term.Key{Kind: term.KeyOther, Rune: 'f', Ctrl: true})
	if a.searchQuery != "needle_alpha" {
		t.Fatalf("повторный Ctrl+F изменил запрос: %q", a.searchQuery)
	}
	if a.searchIdx != 1 {
		t.Fatalf("повторный Ctrl+F: searchIdx = %d, want 1", a.searchIdx)
	}
	if b := a.searchBarLine(r, w); !strings.Contains(b, "(2/3)") {
		t.Errorf("счётчик после следующего совпадения: %q", b)
	}
}

func TestTranscriptSearchNavigationAndViewport(t *testing.T) {
	a := newSearchTestApp(t)
	a.bodyH = 10
	a.handleKey(term.Key{Kind: term.KeyOther, Rune: 'F', Ctrl: true})
	if !a.searchMode {
		t.Fatal("Ctrl+F (KeyOther) должен открыть строку поиска")
	}
	typeSearchRunes(a, "needle_alpha")
	w, _ := a.termSize()
	r := a.newFrameRenderer(w)
	checkIdx := func(want int, label string) {
		t.Helper()
		if a.searchIdx != want {
			t.Fatalf("%s: searchIdx = %d, want %d", label, a.searchIdx, want)
		}
		if !viewportShowsLine(a, a.searchMatches[a.searchIdx]) {
			t.Errorf("%s: строка совпадения %d не видна в viewportLines (scroll=%d, bodyH=%d)", label, a.searchMatches[a.searchIdx], a.scroll, a.bodyH)
		}
		b := a.searchBarLine(r, w)
		wantCounter := "(" + string(rune('1'+want)) + "/3)"
		if !strings.Contains(b, wantCounter) {
			t.Errorf("%s: счётчик %q не найден в %q", label, wantCounter, b)
		}
	}
	checkIdx(0, "старт")
	a.handleKey(term.Key{Kind: term.KeyEnter}) // следующее
	checkIdx(1, "Enter")
	a.handleKey(term.Key{Kind: term.KeyEnter})
	checkIdx(2, "Enter2")
	a.handleKey(term.Key{Kind: term.KeyEnter}) // циклически на первое
	checkIdx(0, "Enter wrap")
	a.handleKey(term.Key{Kind: term.KeyUp}) // предыдущее циклически → последнее
	checkIdx(2, "Up wrap")
	a.handleKey(term.Key{Kind: term.KeyEnter, Shift: true}) // Shift+Enter — предыдущее
	checkIdx(1, "Shift+Enter")
	a.handleKey(term.Key{Kind: term.KeyDown}) // Down — следующее
	checkIdx(2, "Down")
	if !a.searchMode {
		t.Error("навигация не должна закрывать строку поиска")
	}
}

func TestTranscriptSearchBackspaceCyrillicAndNarrowing(t *testing.T) {
	a := newSearchTestApp(t)
	a.bodyH = 10
	a.handleKey(term.Key{Kind: term.KeyRune, Rune: 'f', Ctrl: true})

	// Кириллица + Backspace по руне (валидный UTF-8).
	typeSearchRunes(a, "я")
	if a.searchQuery != "я" {
		t.Fatalf("searchQuery = %q, want я", a.searchQuery)
	}
	a.handleKey(term.Key{Kind: term.KeyBackspace})
	if a.searchQuery != "" || !utf8.ValidString(a.searchQuery) {
		t.Fatalf("после Backspace: query=%q valid=%v", a.searchQuery, utf8.ValidString(a.searchQuery))
	}

	// Сужение до уникального маркера: 1 совпадение, скролл уходит от 0 к верху.
	typeSearchRunes(a, "needle_alpha")
	if len(a.searchMatches) != 3 {
		t.Fatalf("needle_alpha: %d совпадений, want 3", len(a.searchMatches))
	}
	scrollBefore := a.scroll
	a.handleKey(term.Key{Kind: term.KeyCtrlU})
	if a.searchQuery != "" || len(a.searchMatches) != 0 {
		t.Fatalf("Ctrl+U: query=%q matches=%v", a.searchQuery, a.searchMatches)
	}
	if !a.searchMode {
		t.Fatal("Ctrl+U должен оставлять строку поиска открытой")
	}
	if a.scroll != scrollBefore {
		t.Fatalf("после Ctrl+U (пустой запрос) scroll=%d, want %d (скролл не двигается)", a.scroll, scrollBefore)
	}
	typeSearchRunes(a, "needle_beta")
	want := expectedSearchMatches(a, "needle_beta")
	if len(want) != 1 || !reflect.DeepEqual(a.searchMatches, want) {
		t.Fatalf("needle_beta: matches=%v, want %v", a.searchMatches, want)
	}
	w, _ := a.termSize()
	r := a.newFrameRenderer(w)
	if b := a.searchBarLine(r, w); !strings.Contains(b, "(1/1)") {
		t.Errorf("счётчик уникального совпадения: %q", b)
	}
	if a.scroll == 0 {
		t.Errorf("совпадение needle_beta близко к верху транскрипта — scroll должен стать > 0, получено 0")
	}
	if !viewportShowsLine(a, a.searchMatches[0]) {
		t.Errorf("строка needle_beta не видна в viewportLines (scroll=%d)", a.scroll)
	}
	// Backspace укорачивает запрос и пересчитывает совпадения.
	a.handleKey(term.Key{Kind: term.KeyBackspace})
	if a.searchQuery != "needle_bet" {
		t.Fatalf("Backspace: query=%q, want needle_bet", a.searchQuery)
	}
}

func TestTranscriptSearchEmptyResultAndNoScrollChange(t *testing.T) {
	a := newSearchTestApp(t)
	a.bodyH = 10
	a.handleKey(term.Key{Kind: term.KeyRune, Rune: 'f', Ctrl: true})
	typeSearchRunes(a, "zzz_absent_token_999")
	if len(a.searchMatches) != 0 || a.searchIdx != 0 {
		t.Fatalf("пустой результат: matches=%v idx=%d", a.searchMatches, a.searchIdx)
	}
	w, _ := a.termSize()
	r := a.newFrameRenderer(w)
	if b := a.searchBarLine(r, w); !strings.Contains(b, "(0/0)") {
		t.Errorf("счётчик пустого результата: %q", b)
	}
	a.scroll = 3
	for _, k := range []term.Key{
		{Kind: term.KeyEnter}, {Kind: term.KeyUp}, {Kind: term.KeyDown}, {Kind: term.KeyEnter, Shift: true},
	} {
		a.handleKey(k)
	}
	if a.scroll != 3 {
		t.Errorf("навигация при пустом результате изменила scroll: %d, want 3", a.scroll)
	}
	if a.searchQuery != "zzz_absent_token_999" {
		t.Errorf("навигация изменила запрос: %q", a.searchQuery)
	}
}

func TestTranscriptSearchEscCtrlCCtrlDCloseOnly(t *testing.T) {
	// a) простой режим: Esc закрывает поиск, печать снова идёт в редактор, /tree не открыт.
	t.Run("esc_idle_typing_and_no_tree", func(t *testing.T) {
		a := newSearchTestApp(t)
		a.bodyH = 10
		a.ed.SetText("draft-keep")
		a.handleKey(term.Key{Kind: term.KeyRune, Rune: 'f', Ctrl: true})
		typeSearchRunes(a, "needle")
		a.handleKey(term.Key{Kind: term.KeyEsc})
		if a.searchMode || a.searchQuery != "" || len(a.searchMatches) != 0 {
			t.Fatalf("Esc не закрыл поиск: mode=%v query=%q matches=%v", a.searchMode, a.searchQuery, a.searchMatches)
		}
		if a.dlg != nil {
			t.Fatalf("одиночный Esc в поиске не должен открывать диалог: %v", a.dlg)
		}
		a.handleKey(term.Key{Kind: term.KeyEsc}) // первый «холостой» Esc после поиска — не /tree
		if a.dlg != nil {
			t.Fatalf("Esc после закрытия поиска не должен открывать /tree: %v", a.dlg)
		}
		typeSearchRunes(a, "abc")
		if a.ed.Text() != "draft-keepabc" {
			t.Fatalf("после закрытия поиска буквы должны идти в редактор: %q", a.ed.Text())
		}
	})

	// b) идёт ход: каждая из клавиш Esc/Ctrl+C/Ctrl+D в строке поиска проверяется
	// независимо (свежий поиск), чтобы поломка одной не скрывала остальные.
	for _, tc := range []struct {
		name string
		key  term.Key
	}{
		{"esc_during_turn", term.Key{Kind: term.KeyEsc}},
		{"ctrl_c_during_turn", term.Key{Kind: term.KeyCtrlC}},
		{"ctrl_d_during_turn", term.Key{Kind: term.KeyCtrlD}},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			a := newSearchTestApp(t)
			a.bodyH = 10
			cancelCalls := 0
			a.running = true
			a.cancel = func() { cancelCalls++ }
			a.handleKey(term.Key{Kind: term.KeyRune, Rune: 'f', Ctrl: true})
			if !a.searchMode {
				t.Fatal("Ctrl+F должен работать во время хода")
			}
			typeSearchRunes(a, "needle")
			a.handleKey(tc.key)
			if a.searchMode {
				t.Errorf("%s не закрыл поиск", tc.name)
			}
			if a.searchQuery != "" || len(a.searchMatches) != 0 {
				t.Errorf("%s не сбросил запрос/совпадения: query=%q matches=%v", tc.name, a.searchQuery, a.searchMatches)
			}
			if a.cancelled || cancelCalls != 0 || !a.running {
				t.Errorf("%s в поиске отменил ход: cancelled=%v cancelCalls=%d running=%v", tc.name, a.cancelled, cancelCalls, a.running)
			}
			if a.quit {
				t.Errorf("%s в строке поиска завершил приложение (quit=true)", tc.name)
			}
		})
	}
}

func TestTranscriptSearchDialogKeepsOwnCtrlF(t *testing.T) {
	a, _ := newMenuApp(t)
	a.openSelect("Pick", []selectItem{{Label: "Alpha", Value: "a"}, {Label: "Beta", Value: "b"}}, nil)
	if a.dlg == nil {
		t.Fatal("диалог не открыт")
	}
	// Ctrl+F при открытом диалоге уходит диалогу, а не глобальному поиску.
	a.handleKey(term.Key{Kind: term.KeyRune, Rune: 'f', Ctrl: true})
	if a.searchMode {
		t.Fatal("Ctrl+F при открытом диалоге не должен включать поиск по транскрипту")
	}
	if a.dlg == nil {
		t.Fatal("диалог должен остаться открытым")
	}
	d, ok := a.dlg.(*selectDialog)
	if !ok {
		t.Fatalf("открытый диалог не selectDialog: %T", a.dlg)
	}
	if d.hint != i18n.T("en", "tui.dlg.hint.search") {
		t.Errorf("selectDialog не вошёл в свой режим поиска по Ctrl+F: hint=%q", d.hint)
	}
	typeSearchRunes(a, "al")
	if a.searchQuery != "" {
		t.Fatalf("буквы при открытом диалоге попали в строку поиска транскрипта: %q", a.searchQuery)
	}
	if a.searchMatches != nil {
		t.Fatalf("совпадения поиска транскрипта не должны считаться под диалогом: %v", a.searchMatches)
	}
	if d.Filter() != "al" || d.ItemCount() != 1 {
		t.Errorf("фильтр selectDialog: filter=%q items=%d, want al/1 (Alpha)", d.Filter(), d.ItemCount())
	}
	a.handleKey(term.Key{Kind: term.KeyEsc})
	if a.dlg != nil || a.searchMode {
		t.Fatalf("после Esc: dlg=%v searchMode=%v", a.dlg, a.searchMode)
	}
}

func TestTranscriptSearchResetsOnSwitchToSession(t *testing.T) {
	a, sa, sb := newParallelPair(t, &fakeLLM{reply: "x"})
	a.bodyH = 10
	a.blocks = append(a.blocks, block{kind: blockAssistant, role: agent.RoleWorker, text: "needle_alpha здесь"})
	a.handleKey(term.Key{Kind: term.KeyRune, Rune: 'f', Ctrl: true})
	typeSearchRunes(a, "needle_alpha")
	if !a.searchMode || a.searchQuery == "" || len(a.searchMatches) == 0 {
		t.Fatalf("поиск не активен перед переключением: mode=%v query=%q matches=%v", a.searchMode, a.searchQuery, a.searchMatches)
	}
	a.switchToSession(&sb, false)
	if a.searchMode || a.searchQuery != "" || a.searchMatches != nil || a.searchIdx != 0 {
		t.Fatalf("переключение сессии не сбросило поиск: mode=%v query=%q matches=%v idx=%d", a.searchMode, a.searchQuery, a.searchMatches, a.searchIdx)
	}
	// После сброса буквы снова идут в редактор, а не в поиск.
	a.ed.SetText("")
	typeSearchRunes(a, "q")
	if a.searchQuery != "" || a.ed.Text() != "q" {
		t.Fatalf("после переключения: searchQuery=%q ed=%q", a.searchQuery, a.ed.Text())
	}
	_ = sa
}

func TestTranscriptSearchLiveUpdateAndDraw(t *testing.T) {
	a := newSearchTestApp(t)
	a.bodyH = 10
	a.ed.SetText("draft")
	a.draw() // реальный кадр: bodyH/кэш строк выставлены как в приложении
	if a.bodyH < 1 {
		t.Fatalf("bodyH после draw = %d", a.bodyH)
	}
	a.handleKey(term.Key{Kind: term.KeyRune, Rune: 'f', Ctrl: true})
	typeSearchRunes(a, "needle_alpha")
	if len(a.searchMatches) != 3 {
		t.Fatalf("matches=%v, want 3", a.searchMatches)
	}
	a.handleKey(term.Key{Kind: term.KeyEnter}) // idx = 1
	if a.searchIdx != 1 {
		t.Fatalf("searchIdx=%d, want 1", a.searchIdx)
	}
	before := a.searchMatches[a.searchIdx]
	// Новый блок с ещё одним вхождением маркера: совпадения обновляются, позиция остаётся.
	a.blocks = append(a.blocks, block{kind: blockAssistant, role: agent.RoleWorker, text: "новый блок: ещё needle_alpha"})
	a.recomputeSearchMatches(false)
	if len(a.searchMatches) != 4 {
		t.Fatalf("после нового блока matches=%v, want 4", a.searchMatches)
	}
	if a.searchIdx != 1 || a.searchMatches[a.searchIdx] != before {
		t.Fatalf("позиция пользователя сброшена при обновлении: idx=%d line=%d (want idx=1 line=%d)", a.searchIdx, a.searchMatches[a.searchIdx], before)
	}
	// draw в режиме поиска рисует строку поиска вместо футера и не падает.
	prevOut := a.term.(*memTerminal).out.String()
	a.draw()
	out := a.term.(*memTerminal).out.String()[len(prevOut):]
	if !strings.Contains(out, "(2/4)") {
		t.Errorf("кадр draw в режиме поиска не содержит счётчик (2/4): %q", out)
	}
	// draw с новым блоком сам обновляет совпадения без сброса позиции.
	a.blocks = append(a.blocks, block{kind: blockAssistant, role: agent.RoleWorker, text: "ещё один: needle_alpha"})
	a.draw()
	if len(a.searchMatches) != 5 || a.searchIdx != 1 {
		t.Errorf("draw не обновил совпадения корректно: len=%d idx=%d", len(a.searchMatches), a.searchIdx)
	}
}
