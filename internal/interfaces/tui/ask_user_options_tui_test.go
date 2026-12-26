package tui

import (
	"strings"
	"testing"

	"ares/internal/i18n"
	"ares/internal/term"
	"ares/internal/tools"
)

// askOptions — два варианта ответа для тестов ask_user с options.
func askOptions() []map[string]any {
	return []map[string]any{
		{"label": "Option A", "description": "first choice"},
		{"label": "Option B"},
	}
}

func newAskLLMWithOptions(opts []map[string]any) *askLLM {
	l := newAskLLM()
	l.options = opts
	return l
}

func ctrlEKey() term.Key {
	return term.Key{Kind: term.KeyCtrlE, Rune: 'e', Ctrl: true}
}

// TestAskUserOptionsPick: вопрос с вариантами в активной сессии открывает
// select-диалог (варианты + «Свой ответ…»); Enter на варианте сразу отвечает
// его label: канал получил ответ, ожидание сброшено, добавлен user-блок.
func TestAskUserOptionsPick(t *testing.T) {
	llmFake := newAskLLMWithOptions(askOptions())
	a, sa, _ := newParallelPair(t, llmFake)
	a.ed.SetText("go")
	a.submit()
	waitParallel(t, "A waiting with dialog", a, func() bool {
		return a.isWaitingSession(sa.ID) && a.dlg != nil
	})
	d := openSelectDialog(t, a)
	if d.Title() != "Q: go" {
		t.Errorf("dialog title = %q, want question text", d.Title())
	}
	if d.ItemCount() != 3 {
		t.Fatalf("dialog items = %d, want 3 (2 options + custom)", d.ItemCount())
	}
	if d.items[0].Label != "Option A" || d.items[0].Desc != "first choice" || d.items[0].Value != "0" {
		t.Errorf("item 0 = %+v", d.items[0])
	}
	if d.items[1].Label != "Option B" || d.items[1].Value != "1" {
		t.Errorf("item 1 = %+v", d.items[1])
	}
	if want := i18n.T("en", "tui.question.customOption"); d.items[2].Label != want || d.items[2].Value != questionCustomValue {
		t.Errorf("custom item = %+v, want label %q", d.items[2], want)
	}
	if want := i18n.T("en", "tui.dlg.hint.question"); d.hint != want {
		t.Errorf("dialog hint = %q, want %q", d.hint, want)
	}
	if len(a.qOptions) != 2 || a.qDlgDismissed {
		t.Errorf("q state: options=%d dismissed=%v", len(a.qOptions), a.qDlgDismissed)
	}
	// Блок вопроса в транскрипте перечисляет варианты.
	tr := transcriptText(a)
	for _, want := range []string{"? Agent asks: Q: go", "1) Option A — first choice", "2) Option B"} {
		if !strings.Contains(tr, want) {
			t.Errorf("transcript missing %q:\n%s", want, tr)
		}
	}

	// Фильтр вводом оставляет один вариант, Enter выбирает его.
	a.handleKey(term.Key{Kind: term.KeyRune, Rune: 'b'})
	if d.ItemCount() != 1 {
		t.Fatalf("filter 'b' matched %d items, want 1", d.ItemCount())
	}
	a.handleKey(kKind(term.KeyEnter))
	if a.dlg != nil {
		t.Fatalf("dialog not closed after pick: %T", a.dlg)
	}
	if a.qAwaiting || a.qText != "" || len(a.qOptions) != 0 || a.qDlgDismissed {
		t.Errorf("question state after pick: awaiting=%v text=%q options=%d dismissed=%v",
			a.qAwaiting, a.qText, len(a.qOptions), a.qDlgDismissed)
	}
	if a.status != "" {
		t.Errorf("status after pick = %q, want empty", a.status)
	}
	found := false
	for _, b := range a.blocks {
		if b.kind == blockUser && b.text == "Option B" {
			found = true
		}
	}
	if !found {
		t.Errorf("user block for picked option missing: %+v", a.blocks)
	}
	waitParallel(t, "A finished", a, func() bool { return !a.running && !a.isWaitingSession(sa.ID) })
	if results := llmFake.lastToolResults(); len(results) != 1 || results[0] != "Option B" {
		t.Errorf("ask_user results = %+v, want [Option B]", results)
	}
	if got := transcriptText(a); !strings.Contains(got, "answer=Option B") {
		t.Errorf("final text missing answer:\n%s", got)
	}
}

// TestAskUserOptionsCustom: Enter на «Свой ответ…» закрывает диалог и
// оставляет свободный ввод в редакторе; диалог больше не всплывает.
func TestAskUserOptionsCustom(t *testing.T) {
	llmFake := newAskLLMWithOptions(askOptions())
	a, sa, _ := newParallelPair(t, llmFake)
	a.ed.SetText("go")
	a.submit()
	waitParallel(t, "A waiting with dialog", a, func() bool {
		return a.isWaitingSession(sa.ID) && a.dlg != nil
	})
	pickValue(t, a, questionCustomValue)
	if a.dlg != nil {
		t.Fatalf("dialog not closed on custom: %T", a.dlg)
	}
	if !a.qAwaiting || !a.qDlgDismissed {
		t.Fatalf("after custom: awaiting=%v dismissed=%v", a.qAwaiting, a.qDlgDismissed)
	}
	if a.status != i18n.T("en", "tui.question.answerHint") {
		t.Errorf("status after custom = %q", a.status)
	}
	a.maybeOpenQuestionDialog()
	if a.dlg != nil {
		t.Fatalf("dialog reopened after custom: %T", a.dlg)
	}
	a.ed.SetText("my own answer")
	a.submit()
	if a.qAwaiting {
		t.Fatal("free-form answer did not clear qAwaiting")
	}
	waitParallel(t, "A finished", a, func() bool { return !a.running && !a.isWaitingSession(sa.ID) })
	if results := llmFake.lastToolResults(); len(results) != 1 || results[0] != "my own answer" {
		t.Errorf("ask_user results = %+v, want [my own answer]", results)
	}
}

// TestAskUserOptionsEsc: Esc закрывает диалог, остаётся свободный ввод;
// переключение сессий туда-обратно диалог не переоткрывает.
func TestAskUserOptionsEsc(t *testing.T) {
	llmFake := newAskLLMWithOptions(askOptions())
	a, sa, sb := newParallelPair(t, llmFake)
	a.ed.SetText("go")
	a.submit()
	waitParallel(t, "A waiting with dialog", a, func() bool {
		return a.isWaitingSession(sa.ID) && a.dlg != nil
	})
	a.handleKey(kKind(term.KeyEsc))
	if a.dlg != nil {
		t.Fatalf("dialog not closed on Esc: %T", a.dlg)
	}
	if !a.qAwaiting || !a.qDlgDismissed {
		t.Fatalf("after Esc: awaiting=%v dismissed=%v", a.qAwaiting, a.qDlgDismissed)
	}
	if a.status != i18n.T("en", "tui.question.answerHint") {
		t.Errorf("status after Esc = %q", a.status)
	}

	// Переключение на B и обратно: вопрос и варианты сохранены, диалог не всплывает.
	a.useSession(sb.ID)
	a.useSession(sa.ID)
	if a.dlg != nil {
		t.Fatalf("dialog reopened after switching back: %T", a.dlg)
	}
	if !a.qAwaiting || len(a.qOptions) != 2 || !a.qDlgDismissed {
		t.Fatalf("question state after switch back: awaiting=%v options=%d dismissed=%v",
			a.qAwaiting, len(a.qOptions), a.qDlgDismissed)
	}
	a.ed.SetText("free after esc")
	a.submit()
	waitParallel(t, "A finished", a, func() bool { return !a.running && !a.isWaitingSession(sa.ID) })
	if results := llmFake.lastToolResults(); len(results) != 1 || results[0] != "free after esc" {
		t.Errorf("ask_user results = %+v, want [free after esc]", results)
	}
}

// TestAskUserOptionsCtrlE: Ctrl+E на выделенном варианте открывает input с
// предзаполненным label (курсор в конце); дописанный текст уходит ответом.
// Esc в input возвращает к select-диалогу с прежним выделением.
func TestAskUserOptionsCtrlE(t *testing.T) {
	t.Run("append and send", func(t *testing.T) {
		llmFake := newAskLLMWithOptions(askOptions())
		a, sa, _ := newParallelPair(t, llmFake)
		a.ed.SetText("go")
		a.submit()
		waitParallel(t, "A waiting with dialog", a, func() bool {
			return a.isWaitingSession(sa.ID) && a.dlg != nil
		})
		a.handleKey(kKind(term.KeyDown))
		a.handleKey(ctrlEKey())
		in := openInputDialog(t, a)
		if in.Value() != "Option B" {
			t.Fatalf("input initial = %q, want Option B", in.Value())
		}
		if in.Cursor() != len([]rune("Option B")) {
			t.Errorf("cursor = %d, want end of label", in.Cursor())
		}
		in.insertString(" (details)")
		a.handleKey(kKind(term.KeyEnter))
		if a.dlg != nil {
			t.Fatalf("dialog not closed after edited answer: %T", a.dlg)
		}
		if a.qAwaiting {
			t.Fatal("edited answer did not clear qAwaiting")
		}
		waitParallel(t, "A finished", a, func() bool { return !a.running && !a.isWaitingSession(sa.ID) })
		if results := llmFake.lastToolResults(); len(results) != 1 || results[0] != "Option B (details)" {
			t.Errorf("ask_user results = %+v, want [Option B (details)]", results)
		}
		if got := transcriptText(a); !strings.Contains(got, "answer=Option B (details)") {
			t.Errorf("final text missing edited answer:\n%s", got)
		}
	})

	t.Run("esc returns to select", func(t *testing.T) {
		llmFake := newAskLLMWithOptions(askOptions())
		a, sa, _ := newParallelPair(t, llmFake)
		a.ed.SetText("go")
		a.submit()
		waitParallel(t, "A waiting with dialog", a, func() bool {
			return a.isWaitingSession(sa.ID) && a.dlg != nil
		})
		a.handleKey(kKind(term.KeyDown))
		a.handleKey(ctrlEKey())
		openInputDialog(t, a)
		a.handleKey(kKind(term.KeyEsc))
		d := openSelectDialog(t, a)
		if d.SelectedIndex() != 1 {
			t.Errorf("selection after input Esc = %d, want 1 (Option B kept)", d.SelectedIndex())
		}
		// Далее Esc в select — свободный ввод, как обычно.
		a.handleKey(kKind(term.KeyEsc))
		if a.dlg != nil || !a.qAwaiting {
			t.Fatalf("after select Esc: dlg=%T awaiting=%v", a.dlg, a.qAwaiting)
		}
		a.ed.SetText("plain")
		a.submit()
		waitParallel(t, "A finished", a, func() bool { return !a.running && !a.isWaitingSession(sa.ID) })
		if results := llmFake.lastToolResults(); len(results) != 1 || results[0] != "plain" {
			t.Errorf("ask_user results = %+v, want [plain]", results)
		}
	})

	t.Run("ctrl+e on custom does nothing", func(t *testing.T) {
		llmFake := newAskLLMWithOptions(askOptions())
		a, sa, _ := newParallelPair(t, llmFake)
		a.ed.SetText("go")
		a.submit()
		waitParallel(t, "A waiting with dialog", a, func() bool {
			return a.isWaitingSession(sa.ID) && a.dlg != nil
		})
		d := openSelectDialog(t, a)
		for i := 0; i < 2; i++ {
			d.HandleKey(kKind(term.KeyDown))
		}
		a.handleKey(ctrlEKey())
		if d2, ok := a.dlg.(*selectDialog); !ok || d2 != d || d2.SelectedIndex() != 2 {
			t.Fatalf("Ctrl+E on custom: dlg=%T", a.dlg)
		}
		a.handleKey(kKind(term.KeyEsc))
		a.ed.SetText("custom after ctrl+e")
		a.submit()
		waitParallel(t, "A finished", a, func() bool { return !a.running && !a.isWaitingSession(sa.ID) })
		if results := llmFake.lastToolResults(); len(results) != 1 || results[0] != "custom after ctrl+e" {
			t.Errorf("ask_user results = %+v, want [custom after ctrl+e]", results)
		}
	})
}

// TestAskUserOptionsBackground: вопрос с вариантами у фоновой сессии диалог
// не открывает; при переключении на неё диалог открывается, выбор отвечает.
func TestAskUserOptionsBackground(t *testing.T) {
	llmFake := newAskLLM()
	a, sa, sb := newParallelPair(t, llmFake)
	a.useSession(sb.ID)
	rt := a.runtimeFor(sa.ID)
	rt.running = true
	ch := make(chan string, 1)
	rt.answerCh = ch
	opts := []tools.AskUserOption{{Label: "Yes", Description: "go on"}, {Label: "No"}}
	a.handleQuestion(questionEvent{sid: sa.ID, question: "Bg question?", options: opts, answer: ch})
	if a.dlg != nil {
		t.Fatalf("background question opened dialog: %T", a.dlg)
	}
	if !rt.qAwaiting || len(rt.qOptions) != 2 || rt.qDlgDismissed {
		t.Fatalf("background question state: awaiting=%v options=%d dismissed=%v",
			rt.qAwaiting, len(rt.qOptions), rt.qDlgDismissed)
	}
	if !a.isWaitingSession(sa.ID) || a.waitingSessionCount() != 1 {
		t.Fatalf("waiting helpers: isWaiting=%v count=%d", a.isWaitingSession(sa.ID), a.waitingSessionCount())
	}
	if !blocksContain(rt.blocks, "Bg question?") {
		t.Errorf("background question block missing: %+v", rt.blocks)
	}

	// Переключение на A открывает select-диалог с вариантами.
	a.useSession(sa.ID)
	d := openSelectDialog(t, a)
	if d.ItemCount() != 3 || d.Title() != "Bg question?" {
		t.Fatalf("dialog after switch: items=%d title=%q", d.ItemCount(), d.Title())
	}
	if !a.qAwaiting || a.status != i18n.T("en", "tui.question.answerHint") {
		t.Fatalf("active question state: awaiting=%v status=%q", a.qAwaiting, a.status)
	}
	a.handleKey(kKind(term.KeyEnter))
	if a.dlg != nil || a.qAwaiting {
		t.Fatalf("after pick: dlg=%T awaiting=%v", a.dlg, a.qAwaiting)
	}
	select {
	case got := <-ch:
		if got != "Yes" {
			t.Errorf("channel answer = %q, want Yes", got)
		}
	default:
		t.Error("answer channel did not receive the picked label")
	}
	a.cancelAllTurns()
}

// TestAskUserOptionsRussian: RU-подписи пункта «Свой ответ…» и подсказки.
func TestAskUserOptionsRussian(t *testing.T) {
	llmFake := newAskLLMWithOptions(askOptions())
	a, sa, _ := newParallelPair(t, llmFake)
	a.lang = "ru"
	a.tr = func(key string, args ...any) string { return i18n.T("ru", key, args...) }
	a.ed.SetText("привет")
	a.submit()
	waitParallel(t, "A waiting (ru)", a, func() bool {
		return a.isWaitingSession(sa.ID) && a.dlg != nil
	})
	d := openSelectDialog(t, a)
	if want := i18n.T("ru", "tui.question.customOption"); d.items[2].Label != want {
		t.Errorf("RU custom item = %q, want %q", d.items[2].Label, want)
	}
	if want := i18n.T("ru", "tui.dlg.hint.question"); d.hint != want {
		t.Errorf("RU hint = %q, want %q", d.hint, want)
	}
	if want := "✎ Свой ответ…"; d.items[2].Label != want {
		t.Errorf("RU custom label = %q, want %q", d.items[2].Label, want)
	}
	a.handleKey(kKind(term.KeyEnter))
	waitParallel(t, "A finished (ru)", a, func() bool { return !a.running && !a.isWaitingSession(sa.ID) })
	if results := llmFake.lastToolResults(); len(results) != 1 || results[0] != "Option A" {
		t.Errorf("ask_user results = %+v, want [Option A]", results)
	}
}

// TestAskUserNoOptionsNoDialog: вопрос без options диалог не открывает —
// прежний флоу (свободный ввод в редакторе).
func TestAskUserNoOptionsNoDialog(t *testing.T) {
	llmFake := newAskLLM()
	a, sa, _ := newParallelPair(t, llmFake)
	a.ed.SetText("go")
	a.submit()
	waitParallel(t, "A waiting", a, func() bool {
		return a.isWaitingSession(sa.ID) && a.qText == "Q: go"
	})
	a.maybeOpenQuestionDialog()
	if a.dlg != nil {
		t.Fatalf("question without options opened dialog: %T", a.dlg)
	}
	if len(a.qOptions) != 0 {
		t.Errorf("qOptions = %+v, want empty", a.qOptions)
	}
	a.ed.SetText("plain")
	a.submit()
	waitParallel(t, "A finished", a, func() bool { return !a.running && !a.isWaitingSession(sa.ID) })
	if results := llmFake.lastToolResults(); len(results) != 1 || results[0] != "plain" {
		t.Errorf("ask_user results = %+v, want [plain]", results)
	}
}

// TestAskUserOptionsPreserveEditorDraft: ответ, выбранный в диалоге вариантов
// (Enter на опции или Ctrl+E), не стирает черновик редактора; свободный ответ
// из редактора по-прежнему очищает его.
func TestAskUserOptionsPreserveEditorDraft(t *testing.T) {
	t.Run("pick option keeps draft", func(t *testing.T) {
		llmFake := newAskLLMWithOptions(askOptions())
		a, sa, _ := newParallelPair(t, llmFake)
		a.ed.SetText("go")
		a.submit()
		waitParallel(t, "A waiting with dialog", a, func() bool {
			return a.isWaitingSession(sa.ID) && a.dlg != nil
		})
		a.ed.SetText("my draft")
		a.handleKey(kKind(term.KeyEnter))
		if a.dlg != nil || a.qAwaiting {
			t.Fatalf("after pick: dlg=%T awaiting=%v", a.dlg, a.qAwaiting)
		}
		if got := a.ed.Text(); got != "my draft" {
			t.Errorf("черновик редактора потерян: %q, want %q", got, "my draft")
		}
		waitParallel(t, "A finished", a, func() bool { return !a.running && !a.isWaitingSession(sa.ID) })
		if results := llmFake.lastToolResults(); len(results) != 1 || results[0] != "Option A" {
			t.Errorf("ask_user results = %+v, want [Option A]", results)
		}
	})

	t.Run("ctrl+e keeps draft", func(t *testing.T) {
		llmFake := newAskLLMWithOptions(askOptions())
		a, sa, _ := newParallelPair(t, llmFake)
		a.ed.SetText("go")
		a.submit()
		waitParallel(t, "A waiting with dialog", a, func() bool {
			return a.isWaitingSession(sa.ID) && a.dlg != nil
		})
		a.ed.SetText("keep me")
		a.handleKey(ctrlEKey())
		in := openInputDialog(t, a)
		in.insertString("!")
		a.handleKey(kKind(term.KeyEnter))
		if a.dlg != nil || a.qAwaiting {
			t.Fatalf("after ctrl+e: dlg=%T awaiting=%v", a.dlg, a.qAwaiting)
		}
		if got := a.ed.Text(); got != "keep me" {
			t.Errorf("черновик редактора потерян: %q, want %q", got, "keep me")
		}
		waitParallel(t, "A finished", a, func() bool { return !a.running && !a.isWaitingSession(sa.ID) })
		if results := llmFake.lastToolResults(); len(results) != 1 || results[0] != "Option A!" {
			t.Errorf("ask_user results = %+v, want [Option A!]", results)
		}
	})

	t.Run("free-form clears editor", func(t *testing.T) {
		llmFake := newAskLLMWithOptions(askOptions())
		a, sa, _ := newParallelPair(t, llmFake)
		a.ed.SetText("go")
		a.submit()
		waitParallel(t, "A waiting with dialog", a, func() bool {
			return a.isWaitingSession(sa.ID) && a.dlg != nil
		})
		a.handleKey(kKind(term.KeyEsc)) // свободный ввод
		a.ed.SetText("typed answer")
		a.submit()
		if a.qAwaiting {
			t.Fatal("свободный ответ не снял qAwaiting")
		}
		if got := a.ed.Text(); got != "" {
			t.Errorf("редактор не очищен после свободного ответа: %q", got)
		}
		waitParallel(t, "A finished", a, func() bool { return !a.running && !a.isWaitingSession(sa.ID) })
		if results := llmFake.lastToolResults(); len(results) != 1 || results[0] != "typed answer" {
			t.Errorf("ask_user results = %+v, want [typed answer]", results)
		}
	})
}

// TestFinishSessionTurnClearsQuestionOptions: завершение/отмена фонового хода
// с ожидающим вопросом сбрасывает и варианты/флаг отклонённого диалога.
func TestFinishSessionTurnClearsQuestionOptions(t *testing.T) {
	a, sa, sb := newParallelPair(t, newAskLLM())
	a.current = &sb
	ch := make(chan string, 1)
	a.runs[sa.ID] = &sessionRuntime{
		running:       true,
		qAwaiting:     true,
		qText:         "Q?",
		qOptions:      []tools.AskUserOption{{Label: "Yes"}},
		qDlgDismissed: true,
		answerCh:      ch,
	}
	a.finishSessionTurn(sessionDone{sid: sa.ID, res: turnResult{}})
	rt := a.runs[sa.ID]
	if rt == nil {
		t.Fatal("runtime удалён")
	}
	if rt.qAwaiting || rt.qText != "" || len(rt.qOptions) != 0 || rt.qDlgDismissed || rt.answerCh != nil {
		t.Errorf("q-состояние не сброшено: awaiting=%v text=%q options=%d dismissed=%v ch=%v",
			rt.qAwaiting, rt.qText, len(rt.qOptions), rt.qDlgDismissed, rt.answerCh != nil)
	}
}
