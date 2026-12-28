package tui

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"ares/internal/agent"
	"ares/internal/i18n"
	"ares/internal/term"
)

var (
	helpKeyF1   = term.Key{Kind: term.KeyF1}
	helpKeyAlt7 = term.Key{Kind: term.KeyRune, Rune: '7', Alt: true}
)

// helpInfoDialog возвращает открытый info-диалог справки и его содержимое.
func helpInfoDialog(t *testing.T, a *fsApp) (*infoDialog, string) {
	t.Helper()
	d, ok := a.dlg.(*infoDialog)
	if !ok {
		t.Fatalf("F1/Alt+7 не открыл info-диалог: dlg=%T", a.dlg)
	}
	return d, d.content
}

// TestHelpKeyOpensContextHelpEverywhere: F1 и Alt+7 открывают контекстную
// справку в основном экране (idle/running), в любом диалоге и в строке поиска;
// Esc/повторный F1 закрывают её и возвращают предыдущее состояние (включая тот
// же объект диалога с сохранённым фильтром/вводом).
func TestHelpKeyOpensContextHelpEverywhere(t *testing.T) {
	root, _, ws, env := setupTUIEnv(t, "en")

	openAndCheck := func(t *testing.T, a *fsApp, key term.Key, wants ...string) {
		t.Helper()
		a.handleKey(key)
		d, content := helpInfoDialog(t, a)
		for _, want := range wants {
			if !strings.Contains(content, want) {
				t.Errorf("справка не содержит %q:\n%s", want, content)
			}
		}
		if !a.helpOpen {
			t.Error("helpOpen должен быть true")
		}
		for _, ln := range d.Render(80) {
			if strings.Contains(ln, "%!") {
				t.Errorf("формат справки сломан: %q", ln)
			}
		}
	}

	t.Run("main idle", func(t *testing.T) {
		a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
		openAndCheck(t, a, helpKeyF1, "Now: main screen", "Ctrl+O", "Alt+S", "F1 / Alt+7 or Esc — close help")
		// Повторный F1 закрывает справку и возвращает основной экран.
		a.handleKey(helpKeyF1)
		if a.dlg != nil || a.helpOpen {
			t.Errorf("после повторного F1 dlg=%T helpOpen=%v", a.dlg, a.helpOpen)
		}
		openAndCheck(t, a, helpKeyAlt7, "Now: main screen")
		a.handleKey(term.Key{Kind: term.KeyEsc})
		if a.dlg != nil || a.helpOpen {
			t.Errorf("после Esc dlg=%T helpOpen=%v", a.dlg, a.helpOpen)
		}
	})

	t.Run("main running", func(t *testing.T) {
		a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
		a.running = true
		openAndCheck(t, a, helpKeyF1, "Now: main screen (turn is running)", "cancel the running turn")
		a.handleKey(term.Key{Kind: term.KeyEsc})
		if a.dlg != nil || !a.running {
			t.Errorf("после закрытия справки dlg=%T running=%v", a.dlg, a.running)
		}
	})

	t.Run("select dialog restores filter", func(t *testing.T) {
		a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
		a.openSelect("Pick", []selectItem{{Label: "alpha", Value: "a"}, {Label: "beta", Value: "b"}}, nil)
		a.handleKey(term.Key{Kind: term.KeyRune, Rune: 'a'})
		a.handleKey(term.Key{Kind: term.KeyRune, Rune: 'l'})
		sel, ok := a.dlg.(*selectDialog)
		if !ok || sel.Filter() != "al" {
			t.Fatalf("подготовка select: dlg=%T filter=%q", a.dlg, sel.Filter())
		}
		openAndCheck(t, a, helpKeyF1, "Now: list dialog", "type — filter", "Esc — close")
		// Закрытие справки Esc возвращает тот же select с фильтром.
		a.handleKey(term.Key{Kind: term.KeyEsc})
		if a.dlg != sel || a.helpOpen {
			t.Fatalf("select не восстановлен: dlg=%T helpOpen=%v", a.dlg, a.helpOpen)
		}
		if sel.Filter() != "al" {
			t.Errorf("фильтр потерян: %q", sel.Filter())
		}
		// Alt+7 поверх select и повторный Alt+7 тоже возвращают select.
		a.handleKey(helpKeyAlt7)
		helpInfoDialog(t, a)
		a.handleKey(helpKeyAlt7)
		if a.dlg != sel || a.helpOpen {
			t.Errorf("после Alt+7/Alt+7 select не восстановлен: dlg=%T", a.dlg)
		}
		// Выход из select по Esc снова работает.
		a.handleKey(term.Key{Kind: term.KeyEsc})
		if a.dlg != nil {
			t.Errorf("select не закрылся по Esc: dlg=%T", a.dlg)
		}
	})

	t.Run("confirm dialog not answered by help", func(t *testing.T) {
		a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
		answered := false
		a.openConfirm("Confirm", "Proceed?", func(DialogResult) { answered = true })
		conf, ok := a.dlg.(*confirmDialog)
		if !ok {
			t.Fatalf("dlg=%T", a.dlg)
		}
		openAndCheck(t, a, helpKeyF1, "Now: confirm dialog", "y/n — quick answer", "Esc — cancel")
		if answered {
			t.Fatal("справка не должна отвечать за confirm")
		}
		// Esc закрывает справку, а не confirm.
		a.handleKey(term.Key{Kind: term.KeyEsc})
		if a.dlg != conf || answered || a.helpOpen {
			t.Fatalf("confirm не восстановлен: dlg=%T answered=%v helpOpen=%v", a.dlg, answered, a.helpOpen)
		}
		// Confirm по-прежнему ждёт ответа: y отвечает yes.
		a.handleKey(term.Key{Kind: term.KeyRune, Rune: 'y'})
		if !answered || a.dlg != nil {
			t.Errorf("confirm не сработал после справки: answered=%v dlg=%T", answered, a.dlg)
		}
	})

	t.Run("input dialog restores text", func(t *testing.T) {
		a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
		a.openDialog(newInputDialog("Title", "Prompt", "ab", false, a.th, "en"), nil)
		a.handleKey(term.Key{Kind: term.KeyRune, Rune: 'c'})
		in, ok := a.dlg.(*inputDialog)
		if !ok || string(in.text) != "abc" {
			t.Fatalf("подготовка input: dlg=%T text=%q", a.dlg, in.text)
		}
		openAndCheck(t, a, helpKeyF1, "Now: input dialog", "Backspace/Delete — delete character", "Enter — OK")
		a.handleKey(term.Key{Kind: term.KeyEsc})
		if a.dlg != in || string(in.text) != "abc" || a.helpOpen {
			t.Errorf("input не восстановлен: dlg=%T text=%q helpOpen=%v", a.dlg, in.text, a.helpOpen)
		}
	})

	t.Run("info dialog", func(t *testing.T) {
		a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
		a.openInfo("Note", "line1\nline2")
		inf, ok := a.dlg.(*infoDialog)
		if !ok {
			t.Fatalf("dlg=%T", a.dlg)
		}
		openAndCheck(t, a, helpKeyF1, "Now: info dialog", "PgUp/PgDn", "Enter/Esc — close")
		a.handleKey(term.Key{Kind: term.KeyEnter})
		if a.dlg != inf || a.helpOpen {
			t.Errorf("info не восстановлен: dlg=%T helpOpen=%v", a.dlg, a.helpOpen)
		}
	})

	t.Run("tree dialog", func(t *testing.T) {
		a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
		a.openDialog(newTreeDialog(nil, nil, nil, "", "Tree", a.th, "en"), nil)
		tree, ok := a.dlg.(*treeDialog)
		if !ok {
			t.Fatalf("dlg=%T", a.dlg)
		}
		openAndCheck(t, a, helpKeyF1, "Now: session tree", "Ctrl+O — cycle filter", "Esc — clear search, then close")
		a.handleKey(term.Key{Kind: term.KeyEsc})
		if a.dlg != tree || a.helpOpen {
			t.Errorf("tree не восстановлен: dlg=%T helpOpen=%v", a.dlg, a.helpOpen)
		}
	})

	t.Run("search mode", func(t *testing.T) {
		a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
		a.handleKey(term.Key{Kind: term.KeyRune, Rune: 'f', Ctrl: true})
		if !a.searchMode {
			t.Fatal("Ctrl+F не открыл строку поиска")
		}
		a.handleKey(term.Key{Kind: term.KeyRune, Rune: 'x'})
		a.handleKey(term.Key{Kind: term.KeyRune, Rune: 'y'})
		openAndCheck(t, a, helpKeyF1, "Now: transcript search (Ctrl+F)", "Ctrl+U — clear query", "Backspace — delete last character")
		a.handleKey(term.Key{Kind: term.KeyEsc})
		if a.dlg != nil || !a.searchMode || a.searchQuery != "xy" || a.helpOpen {
			t.Errorf("поиск не восстановлен: dlg=%T searchMode=%v query=%q helpOpen=%v", a.dlg, a.searchMode, a.searchQuery, a.helpOpen)
		}
		openAndCheck(t, a, helpKeyAlt7, "Now: transcript search (Ctrl+F)")
		a.handleKey(helpKeyAlt7)
		if a.dlg != nil || !a.searchMode || a.searchQuery != "xy" {
			t.Errorf("после Alt+7/Alt+7 поиск не восстановлен: dlg=%T searchMode=%v query=%q", a.dlg, a.searchMode, a.searchQuery)
		}
	})
}

// TestHelpKeysMultilineOneHotkeyPerLine: tui.help.keys (en/ru) многострочный,
// одна строка — не больше одного хоткея (« — »), ключевые подстроки на месте.
func TestHelpKeysMultilineOneHotkeyPerLine(t *testing.T) {
	for _, lang := range []string{"en", "ru"} {
		s := i18n.T(lang, "tui.help.keys")
		if !strings.Contains(s, "\n") {
			t.Fatalf("%s: tui.help.keys не многострочный", lang)
		}
		for i, ln := range strings.Split(s, "\n") {
			if strings.Count(ln, " — ") > 1 {
				t.Errorf("%s строка %d: больше одного хоткея: %q", lang, i, ln)
			}
			if strings.Contains(ln, " · ") {
				t.Errorf("%s строка %d: несколько хоткеев через «·»: %q", lang, i, ln)
			}
		}
	}
	en := i18n.T("en", "tui.help.keys")
	for _, want := range []string{
		"Alt+S — session switcher",
		"Ctrl+F — search/filter in dialogs",
		"Enter — send",
		"Ctrl+O — toggle full tool args/results",
		"Esc Esc — open the session tree dialog",
		"F1 / Alt+7 — context help",
		"select dialog:",
		"confirm dialog:",
		"input dialog:",
		"info dialog:",
	} {
		if !strings.Contains(en, want) {
			t.Errorf("en tui.help.keys без %q", want)
		}
	}
	ru := i18n.T("ru", "tui.help.keys")
	for _, want := range []string{
		"Alt+S — переключатель сессий",
		"Ctrl+F — поиск/фильтр в диалогах",
		"Enter — отправить",
		"F1 / Alt+7 — контекстная справка",
	} {
		if !strings.Contains(ru, want) {
			t.Errorf("ru tui.help.keys без %q", want)
		}
	}
}

// TestStartupHelpHintShown: подсказка о справке видна при старте в обоих TUI.
func TestStartupHelpHintShown(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")

	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 100, 30, &fakeLLM{reply: "x"})
	waitOutput(t, tr, "Press F1 or Alt+7 for key help", 3*time.Second)
	_ = pw.Close()
	waitExit(t, codeCh, errOut)

	// Строковый TUI: подсказка про /help и контекстную справку F1/Alt+7.
	var out, errOut2 bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader("/quit\n"), Out: &out, Err: &errOut2, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, err=%s", code, errOut2.String())
	}
	if !strings.Contains(out.String(), "Press /help for commands and keys") {
		t.Errorf("line TUI без стартовой подсказки:\n%s", out.String())
	}
}
