package tui

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"ares/internal/agent"
	"ares/internal/i18n"
	"ares/internal/llm"
	"ares/internal/storage"
	"ares/internal/term"
	"ares/internal/trial"
)

// enableInteractiveLineInput включает чтение стартового выбора в line-режиме
// (в тестах ввод — strings.Reader, а не настоящий терминал).
func enableInteractiveLineInput(t *testing.T) {
	t.Helper()
	old := trialLineInteractiveFn
	trialLineInteractiveFn = func(io.Reader) bool { return true }
	t.Cleanup(func() { trialLineInteractiveFn = old })
}

func stubTrialStatus(t *testing.T, rep trial.Report) {
	t.Helper()
	old := trialStatusFn
	trialStatusFn = func(string) trial.Report { return rep }
	t.Cleanup(func() {
		trialStatusFn = old
		ConsumeRestart()
	})
}

func stubTrialAccept(t *testing.T, fn func(context.Context, string) (trial.Report, error)) {
	t.Helper()
	old := trialAcceptFn
	trialAcceptFn = fn
	t.Cleanup(func() { trialAcceptFn = old })
}

func stubTrialRework(t *testing.T, fn func(context.Context, string) (trial.Report, error)) {
	t.Helper()
	old := trialReworkFn
	trialReworkFn = fn
	t.Cleanup(func() { trialReworkFn = old })
}

func newTrialTestSession(t *testing.T, a *fsApp, title string) *storage.Session {
	t.Helper()
	s, err := a.rt.Storage.CreateSession(title, a.rt.Primary, "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &s
	return &s
}

func hasBlock(a *fsApp, kind blockKind, substr string) bool {
	for _, b := range a.blocks {
		if b.kind == kind && strings.Contains(b.text, substr) {
			return true
		}
	}
	return false
}

func trialBuiltReport(state trial.State) trial.Report {
	return trial.Report{RunningFrom: "trial", Phase: "built", State: state}
}

// waitTrialIdle крутит неблокирующий pollTrialAccept (как главный цикл TUI) до
// завершения фонового trial.Accept или дедлайна.
func waitTrialIdle(t *testing.T, a *fsApp) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for a.trialBusy && time.Now().Before(deadline) {
		a.pollTrialAccept()
		if a.trialBusy {
			time.Sleep(2 * time.Millisecond)
		}
	}
	a.pollTrialAccept()
	if a.trialBusy {
		t.Fatal("trial accept did not finish")
	}
}

// TestTrialStartupDialogAndTestChoice: диалог в пробной сборке, Esc = test,
// выбор test закрывает диалог и показывает подсказку без перезапуска.
func TestTrialStartupDialogAndTestChoice(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	a, _ := newMenuApp(t)
	newTrialTestSession(t, a, "cur")
	stubTrialStatus(t, trialBuiltReport(trial.State{Version: "0.0.0.7", Branch: "evolution/x", SessionID: "ses_ev"}))

	a.maybePromptTrialStartup()
	d := openSelectDialog(t, a)
	if d.Title() != "Trial build (v0.0.0.7, branch evolution/x)" {
		t.Fatalf("title = %q", d.Title())
	}
	if got := strings.Join(matchedValues(d), ","); got != "test,accept,rework" {
		t.Fatalf("values = %q", got)
	}
	if d.items[0].Label != "Test" || d.items[0].Desc == "" {
		t.Errorf("test item = %+v", d.items[0])
	}
	if d.items[1].Label != "Accept changes (merge & push, rebuild, restart)" || d.items[1].Desc == "" {
		t.Errorf("accept item = %+v", d.items[1])
	}
	if d.items[2].Label != "Send for rework" || d.items[2].Desc == "" {
		t.Errorf("rework item = %+v", d.items[2])
	}
	if d.matched[d.sel] != 0 {
		t.Errorf("default selection = matched[%d], want first item (Test)", d.sel)
	}

	// Esc = test.
	a.handleKey(kKind(term.KeyEsc))
	if a.dlg != nil {
		t.Fatalf("dialog not closed: %T", a.dlg)
	}
	hint := i18n.T("en", "tui.trial.testHint")
	if kind, text := lastBlockText(a); kind != blockPlain || text != hint {
		t.Errorf("test hint block = %v %q", kind, text)
	}
	if a.status != hint {
		t.Errorf("test hint status = %q", a.status)
	}
	if a.quit {
		t.Fatal("test choice must not quit")
	}
	if req := ConsumeRestart(); req != nil {
		t.Fatalf("test choice requested restart: %+v", req)
	}

	// Безопасный дефолт: Enter сразу выбирает Test (без вызова Accept и без перезапуска).
	acceptCalled := false
	stubTrialAccept(t, func(context.Context, string) (trial.Report, error) {
		acceptCalled = true
		return trial.Report{Action: "accept", OK: true, Phase: "accepted"}, nil
	})
	a.blocks = nil
	a.status = ""
	a.maybePromptTrialStartup()
	a.handleKey(kKind(term.KeyEnter))
	if acceptCalled {
		t.Fatal("Enter on default selection called trial.Accept")
	}
	if a.dlg != nil || a.quit {
		t.Fatalf("after Enter test: dlg=%T quit=%v", a.dlg, a.quit)
	}
	if kind, text := lastBlockText(a); kind != blockPlain || text != hint {
		t.Errorf("Enter test hint = %v %q", kind, text)
	}
	if req := ConsumeRestart(); req != nil {
		t.Fatalf("Enter test requested restart: %+v", req)
	}

	// Явный выбор Test.
	a.blocks = nil
	a.maybePromptTrialStartup()
	pickValue(t, a, "test")
	if a.dlg != nil || a.quit {
		t.Fatalf("after test choice dlg=%T quit=%v", a.dlg, a.quit)
	}
	if req := ConsumeRestart(); req != nil {
		t.Fatalf("test choice requested restart: %+v", req)
	}
}

// TestTrialStartupDeferredWhileDialogOpen: стартовый выбор не показывается поверх
// другого диалога и срабатывает один раз после его закрытия.
func TestTrialStartupDeferredWhileDialogOpen(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	a, _ := newMenuApp(t)
	newTrialTestSession(t, a, "cur")
	stubTrialStatus(t, trialBuiltReport(trial.State{Version: "0.0.0.7"}))

	a.openConfirm("Other", "Open?", nil)
	a.promptTrialStartupIfNeeded()
	if a.trialPrompted {
		t.Error("trialPrompted must stay false while a dialog is open")
	}
	if _, ok := a.dlg.(*confirmDialog); !ok {
		t.Fatalf("other dialog replaced: %T", a.dlg)
	}
	a.handleKey(kRune('n'))

	a.promptTrialStartupIfNeeded()
	if !a.trialPrompted {
		t.Error("trialPrompted not set after dialog closed")
	}
	d := openSelectDialog(t, a)
	if d.Title() != "Trial build (v0.0.0.7)" {
		t.Fatalf("deferred dialog title = %q", d.Title())
	}
	a.handleKey(kKind(term.KeyEsc))
	a.blocks = nil
	a.promptTrialStartupIfNeeded()
	if a.dlg != nil {
		t.Fatalf("startup prompt shown twice: %T", a.dlg)
	}
}

func TestTrialStartupNotShownInProductionOrNone(t *testing.T) {
	a, _ := newMenuApp(t)
	old := trialStatusFn
	t.Cleanup(func() {
		trialStatusFn = old
		ConsumeRestart()
	})
	cases := []trial.Report{
		{RunningFrom: "production", Phase: "built", State: trial.State{Version: "1"}},
		{RunningFrom: "trial", Phase: "none"},
		{RunningFrom: "trial", Phase: "accepted"},
	}
	for _, rep := range cases {
		trialStatusFn = func(string) trial.Report { return rep }
		a.maybePromptTrialStartup()
		if a.dlg != nil {
			t.Fatalf("dialog shown for %+v: %T", rep, a.dlg)
		}
	}
}

func TestTrialStartupAcceptSuccess(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	a, _ := newMenuApp(t)
	cur := newTrialTestSession(t, a, "cur")
	stubTrialStatus(t, trial.Report{RunningFrom: "trial", Phase: "running", State: trial.State{Version: "0.0.0.7", Branch: "evolution/x", SessionID: "ses_ev"}})
	called := false
	stubTrialAccept(t, func(_ context.Context, root string) (trial.Report, error) {
		called = true
		if root != a.rt.RootDir {
			t.Errorf("root = %q, want %q", root, a.rt.RootDir)
		}
		return trial.Report{Action: "accept", OK: true, Phase: "accepted"}, nil
	})
	a.maybePromptTrialStartup()
	pickValue(t, a, "accept")
	if !a.trialBusy {
		t.Fatal("accept must start asynchronously (trialBusy=true)")
	}
	waitTrialIdle(t, a)
	if !called {
		t.Fatal("trial.Accept not called")
	}
	if !a.quit {
		t.Fatal("accept must quit TUI for restart")
	}
	if a.dlg != nil {
		t.Fatalf("dialog not closed: %T", a.dlg)
	}
	req := ConsumeRestart()
	if req == nil {
		t.Fatal("no restart request")
	}
	if req.Executable != trial.ProductionBinaryPath(a.rt.RootDir) {
		t.Errorf("exe = %q, want %q", req.Executable, trial.ProductionBinaryPath(a.rt.RootDir))
	}
	if sid, n := envListValue(req.Env, OpenSessionEnv); sid != cur.ID || n != 1 {
		t.Errorf("env session = %q (%d), want %q", sid, n, cur.ID)
	}
	if !hasBlock(a, blockPlain, i18n.T("en", "tui.trial.applying")) {
		t.Error("applying block missing")
	}
}

func TestTrialStartupAcceptFailure(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	a, _ := newMenuApp(t)
	newTrialTestSession(t, a, "cur")
	stubTrialStatus(t, trialBuiltReport(trial.State{Version: "0.0.0.7"}))
	stubTrialAccept(t, func(context.Context, string) (trial.Report, error) {
		return trial.Report{}, errors.New("accept failed: boom")
	})
	a.maybePromptTrialStartup()
	pickValue(t, a, "accept")
	if !a.trialBusy {
		t.Fatal("accept must start asynchronously (trialBusy=true)")
	}
	waitTrialIdle(t, a)
	if a.quit {
		t.Fatal("failed accept must not quit")
	}
	if a.dlg != nil {
		t.Fatalf("dialog not closed: %T", a.dlg)
	}
	if req := ConsumeRestart(); req != nil {
		t.Fatalf("failed accept requested restart: %+v", req)
	}
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "boom") {
		t.Errorf("error block = %v %q", kind, text)
	}
}

// TestTrialAcceptDoesNotBlockUI: фоновый trial.Accept не блокирует UI-поток;
// повторный запуск и старт хода во время операции заблокированы.
func TestTrialAcceptDoesNotBlockUI(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	a, _ := newMenuApp(t)
	newTrialTestSession(t, a, "cur")
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	releaseFn := func() { once.Do(func() { close(release) }) }
	t.Cleanup(releaseFn) // страховка: горутина стаба не зависнет при фейле теста
	calls := 0
	stubTrialAccept(t, func(context.Context, string) (trial.Report, error) {
		calls++
		close(started)
		<-release
		return trial.Report{Action: "accept", OK: true, Phase: "accepted"}, nil
	})

	a.trialAccept()
	if !a.trialBusy || a.quit {
		t.Fatalf("после запуска: busy=%v quit=%v, want busy=true quit=false", a.trialBusy, a.quit)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("фоновая операция не стартовала")
	}
	// Повторный trialAccept во время операции игнорируется.
	a.trialAccept()
	// Запуск хода во время Accept заблокирован (статус busy, ход не начат).
	a.ed.SetText("hello")
	a.submit()
	if a.running {
		t.Error("ход запущен во время trial.Accept")
	}
	if a.status != a.tr("tui.fs.busy") {
		t.Errorf("status = %q, want busy", a.status)
	}
	releaseFn()
	waitTrialIdle(t, a)
	if calls != 1 {
		t.Errorf("trialAcceptFn вызван %d раз, want 1", calls)
	}
	if !a.quit {
		t.Fatal("успешный accept должен завершить TUI для перезапуска")
	}
	if a.trialCancel != nil || a.trialAcceptCh != nil {
		t.Errorf("после pollTrialAccept: cancel=%v ch=%v, want nil/nil", a.trialCancel != nil, a.trialAcceptCh != nil)
	}
	req := ConsumeRestart()
	if req == nil || req.Executable != trial.ProductionBinaryPath(a.rt.RootDir) {
		t.Errorf("restart request = %+v", req)
	}
}

// TestShutdownTrialAcceptWaitsForRollback: выход из TUI отменяет ctx фонового
// trial.Accept и дожидается завершения отката до выхода из процесса.
// Барьер allowFinish детерминированно ловит «shutdown не ждёт откат».
func TestShutdownTrialAcceptWaitsForRollback(t *testing.T) {
	a, _ := newMenuApp(t)
	started := make(chan struct{})
	ctxDoneSeen := make(chan struct{})
	rolledBack := make(chan struct{})
	allowFinish := make(chan struct{})
	var allowOnce sync.Once
	allow := func() { allowOnce.Do(func() { close(allowFinish) }) }
	t.Cleanup(allow) // страховка: стаб не зависнет при фейле теста
	stubTrialAccept(t, func(ctx context.Context, _ string) (trial.Report, error) {
		close(started)
		<-ctx.Done()
		close(ctxDoneSeen)
		<-allowFinish
		close(rolledBack)
		return trial.Report{}, ctx.Err()
	})
	a.trialAccept()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("фоновая операция не стартовала")
	}

	shutdownDone := make(chan struct{})
	go func() {
		a.shutdownTrialAccept()
		close(shutdownDone)
	}()
	select {
	case <-ctxDoneSeen:
	case <-time.After(2 * time.Second):
		t.Fatal("shutdownTrialAccept не отменил ctx фоновой операции")
	}
	// Стаб ещё держит allowFinish: правильный shutdown обязан ждать результата.
	select {
	case <-shutdownDone:
		t.Fatal("shutdownTrialAccept вернулся до завершения отката стаба")
	case <-time.After(100 * time.Millisecond):
	}

	allow()
	select {
	case <-shutdownDone:
	case <-time.After(3 * time.Second):
		t.Fatal("shutdownTrialAccept не дождался завершения стаба")
	}
	select {
	case <-rolledBack:
	default:
		t.Fatal("shutdownTrialAccept вернулся ДО выполнения отката стабом")
	}
	if a.trialBusy || a.trialAcceptCh != nil || a.trialCancel != nil {
		t.Errorf("после shutdown: busy=%v ch=%v cancel=%v, want false/nil/nil", a.trialBusy, a.trialAcceptCh != nil, a.trialCancel != nil)
	}
}

// TestPollTrialAcceptCancelsContext: после получения результата pollTrialAccept
// отменяет ctx фоновой операции (даже при успешном завершении).
func TestPollTrialAcceptCancelsContext(t *testing.T) {
	a, _ := newMenuApp(t)
	newTrialTestSession(t, a, "cur")
	started := make(chan struct{})
	var acceptCtx context.Context
	stubTrialAccept(t, func(ctx context.Context, _ string) (trial.Report, error) {
		acceptCtx = ctx
		close(started)
		return trial.Report{Action: "accept", OK: true, Phase: "accepted"}, nil
	})
	a.trialAccept()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("фоновая операция не стартовала")
	}
	if acceptCtx.Err() != nil {
		t.Fatal("ctx отменён до получения результата")
	}
	waitTrialIdle(t, a)
	if acceptCtx.Err() == nil {
		t.Error("pollTrialAccept должен отменить ctx после получения результата")
	}
	if a.trialCancel != nil {
		t.Error("trialCancel должен быть сброшен")
	}
	ConsumeRestart()
}

func TestTrialStartupReworkSuccess(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	a, _ := newMenuApp(t)
	newTrialTestSession(t, a, "cur")
	stubTrialStatus(t, trialBuiltReport(trial.State{Version: "0.0.0.7", Branch: "evolution/x", SessionID: "ses_ev"}))
	called := false
	stubTrialRework(t, func(_ context.Context, root string) (trial.Report, error) {
		called = true
		if root != a.rt.RootDir {
			t.Errorf("root = %q", root)
		}
		return trial.Report{Action: "rework", OK: true, Phase: "reworked", State: trial.State{SessionID: "ses_ev"}}, nil
	})
	a.maybePromptTrialStartup()
	pickValue(t, a, "rework")
	if !called {
		t.Fatal("trial.Rework not called")
	}
	if !a.quit {
		t.Fatal("rework must quit TUI for restart")
	}
	req := ConsumeRestart()
	if req == nil {
		t.Fatal("no restart request")
	}
	if req.Executable != trial.ProductionBinaryPath(a.rt.RootDir) {
		t.Errorf("exe = %q", req.Executable)
	}
	if sid, n := envListValue(req.Env, OpenSessionEnv); sid != "ses_ev" || n != 1 {
		t.Errorf("env session = %q (%d), want ses_ev", sid, n)
	}
}

func TestTrialStartupReworkFallbackSessionAndFailure(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	a, _ := newMenuApp(t)
	cur := newTrialTestSession(t, a, "cur")
	stubTrialStatus(t, trialBuiltReport(trial.State{}))
	stubTrialRework(t, func(context.Context, string) (trial.Report, error) {
		return trial.Report{Action: "rework", OK: true, Phase: "reworked"}, nil
	})
	a.maybePromptTrialStartup()
	pickValue(t, a, "rework")
	req := ConsumeRestart()
	if req == nil {
		t.Fatal("no restart request")
	}
	if sid, _ := envListValue(req.Env, OpenSessionEnv); sid != cur.ID {
		t.Errorf("fallback session = %q, want %q", sid, cur.ID)
	}

	// Ошибка rework: ошибка в транскрипте, без перезапуска.
	a2, _ := newMenuApp(t)
	newTrialTestSession(t, a2, "cur")
	stubTrialStatus(t, trialBuiltReport(trial.State{}))
	stubTrialRework(t, func(context.Context, string) (trial.Report, error) {
		return trial.Report{}, errors.New("rework failed: nope")
	})
	a2.maybePromptTrialStartup()
	pickValue(t, a2, "rework")
	if a2.quit {
		t.Fatal("failed rework must not quit")
	}
	if req := ConsumeRestart(); req != nil {
		t.Fatalf("failed rework requested restart: %+v", req)
	}
	if kind, text := lastBlockText(a2); kind != blockError || !strings.Contains(text, "nope") {
		t.Errorf("rework error block = %v %q", kind, text)
	}
}

func TestFullscreenTrialStartupEndToEnd(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	stubTrialStatus(t, trialBuiltReport(trial.State{Version: "0.0.0.9", Branch: "evolution/x", SessionID: "ses_ev"}))
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 120, 30, &fakeLLM{reply: "x"})
	waitOutput(t, tr, "╭─ Trial build (v0.0.0.9, branch evolution/x)", 3*time.Second)
	waitOutput(t, tr, "Accept changes", 3*time.Second)
	feedEsc(t, pw) // Esc = test
	waitOutput(t, tr, "Trial mode:", 3*time.Second)
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
	if req := ConsumeRestart(); req != nil {
		t.Fatalf("unexpected restart: %+v", req)
	}
}

// TestFullscreenTrialStartupDeferredAfterResumePicker: при --resume сначала
// открывается пикер сессий, стартовый выбор пробной сборки — после его закрытия.
func TestFullscreenTrialStartupDeferredAfterResumePicker(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	stubTrialStatus(t, trialBuiltReport(trial.State{Version: "0.0.0.7"}))
	tr, pw, codeCh, errOut := startFullscreenUpdateResume(t, root, ws, env, nil)
	waitOutput(t, tr, "╭─ Sessions", 3*time.Second)
	if strings.Contains(tr.out.String(), "╭─ Trial build") {
		t.Fatalf("trial dialog shown over resume picker:\n%s", tr.out.String())
	}
	feedEsc(t, pw) // закрыть пикер сессий
	waitOutput(t, tr, "╭─ Trial build (v0.0.0.7)", 3*time.Second)
	feedEsc(t, pw) // Esc = Test
	waitOutput(t, tr, "Trial mode:", 3*time.Second)
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
}

// TestTrialTitlesPartialAndPlain: заголовок/вопрос/уведомление без версии или ветки.
func TestTrialTitlesPartialAndPlain(t *testing.T) {
	cases := []struct {
		name     string
		st       trial.State
		title    string
		question string
		details  string
	}{
		{
			name:     "plain",
			st:       trial.State{},
			title:    "Trial build",
			question: "A trial build of the new version is ready. Restart into trial?",
			details:  "A trial build of the new version is ready;",
		},
		{
			name:     "version only",
			st:       trial.State{Version: "0.0.0.7"},
			title:    "Trial build (v0.0.0.7)",
			question: "A trial build of the new version is ready (v0.0.0.7). Restart into trial?",
			details:  "(v0.0.0.7)",
		},
		{
			name:     "branch only",
			st:       trial.State{Branch: "evolution/x"},
			title:    "Trial build (branch evolution/x)",
			question: "A trial build of the new version is ready (branch evolution/x). Restart into trial?",
			details:  "(branch evolution/x)",
		},
		{
			name:     "version and branch",
			st:       trial.State{Version: "v1.2.3", Branch: "evolution/x"},
			title:    "Trial build (v1.2.3, branch evolution/x)",
			question: "A trial build of the new version is ready (v1.2.3, branch evolution/x). Restart into trial?",
			details:  "(v1.2.3, branch evolution/x)",
		},
	}
	for _, tc := range cases {
		if got := trialDialogTitle("en", tc.st); got != tc.title {
			t.Errorf("%s: title = %q, want %q", tc.name, got, tc.title)
		}
		if got := trialOfferQuestion("en", tc.st); got != tc.question {
			t.Errorf("%s: question = %q, want %q", tc.name, got, tc.question)
		}
		if got := trialLineNotice("en", tc.st); !strings.Contains(got, tc.details) {
			t.Errorf("%s: line notice = %q, missing %q", tc.name, got, tc.details)
		}
	}
}

func TestTrialStartupDialogRussian(t *testing.T) {
	t.Setenv("ARES_LANG", "ru")
	a, _ := newMenuApp(t)
	a.lang = "ru"
	a.tr = func(key string, args ...any) string { return i18n.T("ru", key, args...) }
	newTrialTestSession(t, a, "cur")
	stubTrialStatus(t, trialBuiltReport(trial.State{Version: "0.0.0.7", Branch: "evolution/x"}))
	a.maybePromptTrialStartup()
	d := openSelectDialog(t, a)
	if d.Title() != "Пробная сборка (v0.0.0.7, ветка evolution/x)" {
		t.Fatalf("RU title = %q", d.Title())
	}
	if d.items[0].Label != "Тестировать" ||
		d.items[1].Label != "Принять изменения (merge и push, пересборка, перезапуск)" ||
		d.items[2].Label != "Отправить на доработку" {
		t.Errorf("RU items = %+v", d.items)
	}
	pickValue(t, a, "test")
	if kind, text := lastBlockText(a); kind != blockPlain || text != i18n.T("ru", "tui.trial.testHint") {
		t.Errorf("RU test hint = %v %q", kind, text)
	}
}

// ---------------- предложение пробной сборки после хода ----------------

func TestPostTurnOfferYesRestartsIntoTrial(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	a, _ := newMenuApp(t)
	cur := newTrialTestSession(t, a, "cur")
	t0 := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	a.startedAt = t0
	built := t0.Add(time.Minute).Format(time.RFC3339)
	stubTrialStatus(t, trial.Report{RunningFrom: "production", Phase: "built", State: trial.State{Version: "0.0.0.9", Branch: "evolution/x", BuiltAt: built}})

	a.finishTurn(turnResult{outcome: &agent.RunOutcome{}})
	cd, ok := a.dlg.(*confirmDialog)
	if !ok {
		t.Fatalf("expected confirm dialog, got %T", a.dlg)
	}
	if cd.title != i18n.T("en", "tui.restart.offer.title") {
		t.Errorf("offer title = %q", cd.title)
	}
	if !strings.Contains(cd.question, "v0.0.0.9") || !strings.Contains(cd.question, "branch evolution/x") {
		t.Errorf("offer question = %q", cd.question)
	}
	a.handleKey(kRune('y'))
	if a.dlg != nil {
		t.Fatalf("dialog not closed: %T", a.dlg)
	}
	if !a.quit {
		t.Fatal("offer Yes must quit TUI for restart")
	}
	req := ConsumeRestart()
	if req == nil {
		t.Fatal("no restart request")
	}
	if req.Executable != trial.TrialBinaryPath(a.rt.RootDir) {
		t.Errorf("exe = %q, want %q", req.Executable, trial.TrialBinaryPath(a.rt.RootDir))
	}
	if sid, n := envListValue(req.Env, OpenSessionEnv); sid != cur.ID || n != 1 {
		t.Errorf("env session = %q (%d), want %q", sid, n, cur.ID)
	}
}

func TestPostTurnOfferNoNoRepeat(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	a, _ := newMenuApp(t)
	newTrialTestSession(t, a, "cur")
	t0 := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	a.startedAt = t0
	built := t0.Add(time.Minute).Format(time.RFC3339)
	rep := trial.Report{RunningFrom: "production", Phase: "built", State: trial.State{BuiltAt: built, Version: "0.0.0.1"}}
	old := trialStatusFn
	trialStatusFn = func(string) trial.Report { return rep }
	t.Cleanup(func() {
		trialStatusFn = old
		ConsumeRestart()
	})

	a.finishTurn(turnResult{outcome: &agent.RunOutcome{}})
	if _, ok := a.dlg.(*confirmDialog); !ok {
		t.Fatalf("expected offer dialog, got %T", a.dlg)
	}
	a.handleKey(kRune('n'))
	if a.quit {
		t.Fatal("offer No must not quit")
	}
	if req := ConsumeRestart(); req != nil {
		t.Fatalf("offer No requested restart: %+v", req)
	}
	if a.dlg != nil {
		t.Fatalf("dialog not closed: %T", a.dlg)
	}
	// Тот же BuiltAt повторно не предлагается.
	a.finishTurn(turnResult{outcome: &agent.RunOutcome{}})
	if a.dlg != nil {
		t.Fatalf("same BuiltAt offered again: %T", a.dlg)
	}
	// Новый BuiltAt (новая сборка) предлагается снова.
	rep.State.BuiltAt = t0.Add(2 * time.Minute).Format(time.RFC3339)
	rep.State.Version = "0.0.0.2"
	a.finishTurn(turnResult{outcome: &agent.RunOutcome{}})
	cd, ok := a.dlg.(*confirmDialog)
	if !ok {
		t.Fatalf("new BuiltAt not offered again: %T", a.dlg)
	}
	if !strings.Contains(cd.question, "v0.0.0.2") {
		t.Errorf("re-offer question = %q", cd.question)
	}
}

func TestPostTurnOfferOldBuildAndTrialNoOffer(t *testing.T) {
	a, _ := newMenuApp(t)
	newTrialTestSession(t, a, "cur")
	t0 := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	a.startedAt = t0

	old := trialStatusFn
	t.Cleanup(func() {
		trialStatusFn = old
		ConsumeRestart()
	})
	cases := []trial.Report{
		{RunningFrom: "production", Phase: "built", State: trial.State{BuiltAt: t0.Format(time.RFC3339)}},
		{RunningFrom: "production", Phase: "built", State: trial.State{BuiltAt: t0.Add(-time.Minute).Format(time.RFC3339)}},
		{RunningFrom: "trial", Phase: "built", State: trial.State{BuiltAt: t0.Add(time.Minute).Format(time.RFC3339)}},
		{RunningFrom: "production", Phase: "running", State: trial.State{BuiltAt: t0.Add(time.Minute).Format(time.RFC3339)}},
		{RunningFrom: "production", Phase: "built", State: trial.State{BuiltAt: "not-a-time"}},
	}
	for _, rep := range cases {
		trialStatusFn = func(string) trial.Report { return rep }
		a.finishTurn(turnResult{outcome: &agent.RunOutcome{}})
		if a.dlg != nil {
			t.Fatalf("offer dialog shown for %+v: %T", rep, a.dlg)
		}
	}
}

// ---------------- /evolution ----------------

func TestEvolutionReleaseCreatesSession(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	a, _ := newMenuApp(t)
	old := trialStatusFn
	trialStatusFn = func(string) trial.Report { return trial.Report{RunningFrom: "production", Phase: "none"} }
	t.Cleanup(func() {
		trialStatusFn = old
		ConsumeRestart()
	})
	newTrialTestSession(t, a, "old")
	a.blocks = []block{{kind: blockUser, text: "old message"}}

	a.runCommand(Command{Name: "evolution"})
	if a.current == nil {
		t.Fatal("no current session after /evolution")
	}
	if a.current.Title != "ARES evolution" || a.current.Role != a.rt.Primary {
		t.Errorf("evolution session = %+v (primary %q)", a.current, a.rt.Primary)
	}
	if a.autoTitle {
		t.Error("autoTitle must be false for evolution session")
	}
	if a.status != i18n.T("en", "tui.evolution.createdStatus") {
		t.Errorf("status = %q", a.status)
	}
	if kind, text := lastBlockText(a); kind != blockPlain || !strings.Contains(text, a.current.ID) {
		t.Errorf("created block = %v %q", kind, text)
	}
	for _, b := range a.blocks {
		if b.kind == blockUser || b.kind == blockAssistant {
			t.Errorf("transcript not cleared: %+v", b)
		}
	}
	sessions, err := a.rt.Storage.ListSessions()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, s := range sessions {
		if s.ID == a.current.ID {
			found = true
		}
	}
	if !found {
		t.Errorf("evolution session not in sessions list: %+v", sessions)
	}

	// Занятое приложение: команда только ставит busy-статус.
	prevID := a.current.ID
	a.running = true
	a.runCommand(Command{Name: "evolution"})
	a.running = false
	if a.status != i18n.T("en", "tui.fs.busy") || a.current.ID != prevID {
		t.Errorf("busy /evolution: status=%q current=%+v", a.status, a.current)
	}
}

func TestEvolutionTrialOpensRecordedSession(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	a, _ := newMenuApp(t)
	ev, err := a.rt.Storage.CreateSession("Evolution work", a.rt.Primary, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.rt.Storage.AddMessage(ev.ID, llm.Message{Role: "user", Content: "fix the bug"}); err != nil {
		t.Fatal(err)
	}
	other := newTrialTestSession(t, a, "other")
	stubTrialStatus(t, trial.Report{RunningFrom: "trial", Phase: "running", State: trial.State{SessionID: ev.ID}})
	a.autoTitle = true

	a.runCommand(Command{Name: "evolution"})
	if a.current == nil || a.current.ID != ev.ID {
		t.Fatalf("current = %+v, want %s (was %s)", a.current, ev.ID, other.ID)
	}
	if a.autoTitle {
		t.Error("autoTitle must be false after opening evolution session")
	}
	if a.status != i18n.T("en", "tui.evolution.openedStatus") {
		t.Errorf("status = %q", a.status)
	}
	foundMsg := false
	for _, b := range a.blocks {
		if b.kind == blockUser && b.text == "fix the bug" {
			foundMsg = true
		}
	}
	if !foundMsg {
		t.Errorf("transcript not loaded: %+v", a.blocks)
	}
	if kind, text := lastBlockText(a); kind != blockPlain || !strings.Contains(text, ev.ID) {
		t.Errorf("opened block = %v %q", kind, text)
	}

	// Пустой/несуществующий id: ошибка, новая сессия не создаётся.
	for _, sid := range []string{"", "ses_missing"} {
		stubTrialStatus(t, trial.Report{RunningFrom: "trial", Phase: "built", State: trial.State{SessionID: sid}})
		before, _ := a.rt.Storage.ListSessions()
		a.runCommand(Command{Name: "evolution"})
		kind, text := lastBlockText(a)
		if kind != blockError || text != i18n.T("en", "tui.evolution.noSession") {
			t.Errorf("invalid session %q: block = %v %q", sid, kind, text)
		}
		after, _ := a.rt.Storage.ListSessions()
		if len(after) != len(before) {
			t.Errorf("session created on invalid id %q: %d -> %d", sid, len(before), len(after))
		}
		if a.current == nil || a.current.ID != ev.ID {
			t.Errorf("current changed on invalid id %q: %+v", sid, a.current)
		}
	}
}

func TestEvolutionLineMode(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	t.Cleanup(func() { ConsumeRestart() })
	enableInteractiveLineInput(t)

	// Release: новая сессия с локализованным названием.
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	old := trialStatusFn
	trialStatusFn = func(string) trial.Report { return trial.Report{RunningFrom: "production", Phase: "none"} }
	defer func() { trialStatusFn = old }()
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader("/evolution\n/quit\n"), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
	})
	if code != 0 {
		t.Fatalf("release exit = %d, err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "Evolution session ") || !strings.Contains(out.String(), "ready") {
		t.Errorf("release /evolution output missing created text:\n%s", out.String())
	}
	sessions, _ := storage.New(dataDir).ListSessions()
	hasEvolution := false
	for _, s := range sessions {
		if s.Title == "ARES evolution" && s.Role == "orchestrator_smart" {
			hasEvolution = true
		}
	}
	if !hasEvolution {
		t.Errorf("no evolution session in %+v", sessions)
	}

	// Trial: переключение на сессию из состояния.
	root2, dataDir2, ws2, env2 := setupTUIEnv(t, "en")
	store2 := storage.New(dataDir2)
	ev, err := store2.CreateSession("ev work", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	trialStatusFn = func(string) trial.Report {
		return trial.Report{RunningFrom: "trial", Phase: "running", State: trial.State{SessionID: ev.ID}}
	}
	out.Reset()
	errOut.Reset()
	// Первая строка — стартовый выбор в пробной сборке (2 = тестировать).
	code = Run(Options{
		RootDir: root2, Workspace: ws2, In: strings.NewReader("2\n/evolution\n/quit\n"), Out: &out, Err: &errOut, Env: env2,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
	})
	if code != 0 {
		t.Fatalf("trial exit = %d, err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "Evolution session "+ev.ID+" opened") {
		t.Errorf("trial /evolution output missing opened text:\n%s", out.String())
	}
	// Стартовая пустая сессия + записанная ev; /evolution новых не создаёт.
	if sessions2, _ := store2.ListSessions(); len(sessions2) != 2 {
		t.Errorf("trial /evolution created extra session: %+v", sessions2)
	}

	// Trial без записанной сессии: ошибка.
	trialStatusFn = func(string) trial.Report {
		return trial.Report{RunningFrom: "trial", Phase: "built", State: trial.State{SessionID: "ses_missing"}}
	}
	out.Reset()
	errOut.Reset()
	code = Run(Options{
		RootDir: root2, Workspace: ws2, In: strings.NewReader("2\n/evolution\n/quit\n"), Out: &out, Err: &errOut, Env: env2,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
	})
	if code != 0 {
		t.Fatalf("missing session exit = %d, err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), i18n.T("en", "tui.evolution.noSession")) {
		t.Errorf("missing session error not shown:\n%s", out.String())
	}
}

// ---------------- line-режим: стартовый выбор в пробной сборке ----------------

func TestLineTrialStartupChoice(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	t.Cleanup(func() { ConsumeRestart() })
	enableInteractiveLineInput(t)

	resetStatus := func() {
		old := trialStatusFn
		t.Cleanup(func() { trialStatusFn = old })
	}

	// Test (по умолчанию / пустая строка): подсказка, продолжение цикла.
	resetStatus()
	trialStatusFn = func(string) trial.Report {
		return trialBuiltReport(trial.State{Version: "0.0.0.7", Branch: "evolution/x"})
	}
	root, _, ws, env := setupTUIEnv(t, "en")
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader("\n/quit\n"), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
	})
	if code != 0 {
		t.Fatalf("test choice exit = %d, err=%s", code, errOut.String())
	}
	text := out.String()
	for _, want := range []string{"Trial build (v0.0.0.7, branch evolution/x)", "[1] Accept changes", "[2] Test", "[3] Send for rework", "Trial mode:", "Bye."} {
		if !strings.Contains(text, want) {
			t.Errorf("line startup output missing %q:\n%s", want, text)
		}
	}
	if req := ConsumeRestart(); req != nil {
		t.Fatalf("test choice requested restart: %+v", req)
	}

	// Accept: вызов trial.Accept, запрос перезапуска, выход из runLine.
	resetStatus()
	trialStatusFn = func(string) trial.Report {
		return trialBuiltReport(trial.State{Version: "0.0.0.7", SessionID: "ses_ev"})
	}
	acceptCalled := false
	stubTrialAccept(t, func(_ context.Context, rootDir string) (trial.Report, error) {
		acceptCalled = true
		if rootDir != root {
			t.Errorf("accept root = %q", rootDir)
		}
		return trial.Report{Action: "accept", OK: true, Phase: "accepted"}, nil
	})
	out.Reset()
	errOut.Reset()
	code = Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader("1\n"), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
	})
	if code != 0 {
		t.Fatalf("accept exit = %d, err=%s", code, errOut.String())
	}
	if !acceptCalled {
		t.Fatal("line accept: trial.Accept not called")
	}
	req := ConsumeRestart()
	if req == nil {
		t.Fatal("line accept: no restart request")
	}
	if req.Executable != trial.ProductionBinaryPath(root) {
		t.Errorf("line accept exe = %q", req.Executable)
	}
	sessions, _ := storage.New(env["ARES_DATA_DIR"]).ListSessions()
	sidVal, n := envListValue(req.Env, OpenSessionEnv)
	sidFound := false
	for _, s := range sessions {
		if s.ID == sidVal {
			sidFound = true
		}
	}
	if sidVal == "" || n != 1 || !sidFound {
		t.Errorf("line accept session env = %q (%d), sessions = %+v", sidVal, n, sessions)
	}

	// Rework: вызов trial.Rework, ARES_OPEN_SESSION = сессия эволюции.
	resetStatus()
	trialStatusFn = func(string) trial.Report {
		return trialBuiltReport(trial.State{SessionID: "ses_ev"})
	}
	reworkCalled := false
	stubTrialRework(t, func(context.Context, string) (trial.Report, error) {
		reworkCalled = true
		return trial.Report{Action: "rework", OK: true, Phase: "reworked", State: trial.State{SessionID: "ses_ev"}}, nil
	})
	out.Reset()
	errOut.Reset()
	code = Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader("3\n"), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
	})
	if code != 0 {
		t.Fatalf("rework exit = %d, err=%s", code, errOut.String())
	}
	if !reworkCalled {
		t.Fatal("line rework: trial.Rework not called")
	}
	req = ConsumeRestart()
	if req == nil {
		t.Fatal("line rework: no restart request")
	}
	if req.Executable != trial.ProductionBinaryPath(root) {
		t.Errorf("line rework exe = %q", req.Executable)
	}
	if sid, _ := envListValue(req.Env, OpenSessionEnv); sid != "ses_ev" {
		t.Errorf("line rework session env = %q", sid)
	}

	// Ошибка accept: сообщение об ошибке, цикл продолжается (quit из ввода).
	resetStatus()
	trialStatusFn = func(string) trial.Report {
		return trialBuiltReport(trial.State{SessionID: "ses_ev"})
	}
	stubTrialAccept(t, func(context.Context, string) (trial.Report, error) {
		return trial.Report{}, errors.New("line accept boom")
	})
	out.Reset()
	errOut.Reset()
	code = Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader("1\n/quit\n"), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
	})
	if code != 0 {
		t.Fatalf("accept failure exit = %d, err=%s", code, errOut.String())
	}
	if !strings.Contains(errOut.String(), "line accept boom") {
		t.Errorf("line accept failure not reported: out=%s err=%s", out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "Bye.") {
		t.Errorf("line loop did not continue after accept failure:\n%s", out.String())
	}
	if req := ConsumeRestart(); req != nil {
		t.Fatalf("failed line accept requested restart: %+v", req)
	}

	// Ошибка rework: сообщение об ошибке, цикл продолжается.
	resetStatus()
	trialStatusFn = func(string) trial.Report {
		return trialBuiltReport(trial.State{SessionID: "ses_ev"})
	}
	stubTrialRework(t, func(context.Context, string) (trial.Report, error) {
		return trial.Report{}, errors.New("line rework boom")
	})
	out.Reset()
	errOut.Reset()
	code = Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader("3\n/quit\n"), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
	})
	if code != 0 {
		t.Fatalf("rework failure exit = %d, err=%s", code, errOut.String())
	}
	if !strings.Contains(errOut.String(), "line rework boom") {
		t.Errorf("line rework failure not reported: out=%s err=%s", out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "Bye.") {
		t.Errorf("line loop did not continue after rework failure:\n%s", out.String())
	}
	if req := ConsumeRestart(); req != nil {
		t.Fatalf("failed line rework requested restart: %+v", req)
	}
}

// TestLineTrialStartupNonInteractiveDoesNotConsumeInput: при пайпе/файле стартовый
// выбор не читает строку и не съедает первое сообщение; печатается подсказка.
func TestLineTrialStartupNonInteractiveDoesNotConsumeInput(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	stubTrialStatus(t, trialBuiltReport(trial.State{Version: "0.0.0.7", Branch: "evolution/x"}))
	llmFake := &fakeLLM{reply: "pong from assistant"}
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader("hello world\n/quit\n"), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return llmFake },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, err=%s", code, errOut.String())
	}
	text := out.String()
	if !strings.Contains(text, i18n.T("en", "tui.trial.testHint")) {
		t.Errorf("non-interactive hint missing:\n%s", text)
	}
	if strings.Contains(text, "Choice [2]:") {
		t.Errorf("interactive prompt shown for non-tty input:\n%s", text)
	}
	if llmFake.calls != 1 {
		t.Errorf("LLM calls = %d, want 1 (first line must reach the agent)", llmFake.calls)
	}
	if req := ConsumeRestart(); req != nil {
		t.Fatalf("non-interactive startup requested restart: %+v", req)
	}
	sessions, _ := storage.New(dataDir).ListSessions()
	if len(sessions) != 1 {
		t.Fatalf("sessions = %+v", sessions)
	}
	msgs, _ := storage.New(dataDir).GetMessages(sessions[0].ID)
	if len(msgs) != 2 || msgs[0].Content != "hello world" {
		t.Errorf("messages = %+v", msgs)
	}
}

// ---------------- line-режим: уведомление о новой пробной сборке ----------------

type trialOfferLLM struct {
	reply  string
	calls  int
	onChat func(call int)
}

func (l *trialOfferLLM) Chat(_ context.Context, _ []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	l.calls++
	if l.onChat != nil {
		l.onChat(l.calls)
	}
	return &llm.ChatResponse{
		Message:      llm.Message{Role: "assistant", Content: l.reply},
		FinishReason: "stop",
		Usage:        &llm.Usage{PromptTokens: 1, CompletionTokens: 1, TotalTokens: 2},
	}, nil
}

func TestLinePostTurnTrialNotice(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	t.Cleanup(func() { ConsumeRestart() })
	oldNow := trialNowFn
	t0 := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	trialNowFn = func() time.Time { return t0 }
	t.Cleanup(func() { trialNowFn = oldNow })
	oldStatus := trialStatusFn
	t.Cleanup(func() { trialStatusFn = oldStatus })
	built := t0.Add(time.Minute).Format(time.RFC3339)
	trialStatusFn = func(string) trial.Report {
		return trial.Report{RunningFrom: "production", Phase: "built", State: trial.State{Version: "0.0.0.9", Branch: "evolution/x", BuiltAt: built}}
	}
	root, _, ws, env := setupTUIEnv(t, "en")
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader("hi\nhi again\n/quit\n"), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
	})
	if code != 0 {
		t.Fatalf("exit = %d, err=%s", code, errOut.String())
	}
	notice := trialLineNotice("en", trial.State{Version: "0.0.0.9", Branch: "evolution/x"})
	if n := strings.Count(out.String(), notice); n != 1 {
		t.Errorf("notice count = %d, want 1:\n%s", n, out.String())
	}
}

// TestLinePostTurnOfferNewBuiltAtAgain: новый BuiltAt после уже показанного
// уведомления печатается снова, тот же — нет.
func TestLinePostTurnOfferNewBuiltAtAgain(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	t.Cleanup(func() { ConsumeRestart() })
	oldNow := trialNowFn
	t0 := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	trialNowFn = func() time.Time { return t0 }
	t.Cleanup(func() { trialNowFn = oldNow })
	oldStatus := trialStatusFn
	t.Cleanup(func() { trialStatusFn = oldStatus })
	rep := trial.Report{RunningFrom: "production", Phase: "built", State: trial.State{
		Version: "0.0.0.1",
		BuiltAt: t0.Add(time.Minute).Format(time.RFC3339),
	}}
	trialStatusFn = func(string) trial.Report { return rep }
	llmFake := &trialOfferLLM{reply: "x"}
	llmFake.onChat = func(call int) {
		if call == 2 {
			rep.State.Version = "0.0.0.2"
			rep.State.BuiltAt = t0.Add(2 * time.Minute).Format(time.RFC3339)
		}
	}
	root, _, ws, env := setupTUIEnv(t, "en")
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader("one\ntwo\nthree\n/quit\n"), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return llmFake },
	})
	if code != 0 {
		t.Fatalf("exit = %d, err=%s", code, errOut.String())
	}
	text := out.String()
	n1 := trialLineNotice("en", trial.State{Version: "0.0.0.1"})
	n2 := trialLineNotice("en", trial.State{Version: "0.0.0.2"})
	if strings.Count(text, n1) != 1 || strings.Count(text, n2) != 1 {
		t.Errorf("notices: first=%d second=%d, want 1 each:\n%s", strings.Count(text, n1), strings.Count(text, n2), text)
	}
}
