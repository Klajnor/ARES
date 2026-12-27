package tui

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"ares/internal/app"
	"ares/internal/i18n"
	"ares/internal/security"
	"ares/internal/storage"
	"ares/internal/trial"
)

// Точки инъекции для тестов: настоящие trial.Status/Accept/Rework не вызываются.
var (
	trialStatusFn = trial.Status
	trialAcceptFn = trial.Accept
	trialReworkFn = trial.Rework
	trialNowFn    = time.Now
	// trialLineInteractiveFn определяет, можно ли читать выбор в line-режиме
	// (только настоящий терминал; подменяется в тестах).
	trialLineInteractiveFn = isTerminalReader
)

// trialPending сообщает, что процесс запущен из пробной сборки в фазе built/running.
func trialPending(rep trial.Report) bool {
	return rep.RunningFrom == "trial" && (rep.Phase == "built" || rep.Phase == "running")
}

func trialBuildVersion(st trial.State) string {
	v := strings.TrimSpace(st.Version)
	if v == "" {
		return ""
	}
	return displayVersion(v)
}

// trialDetails — «vX, ветка Y» с пропуском отсутствующих частей.
func trialDetails(lang string, st trial.State) string {
	version, branch := trialBuildVersion(st), strings.TrimSpace(st.Branch)
	switch {
	case version != "" && branch != "":
		return i18n.T(lang, "tui.trial.details.versionBranch", version, branch)
	case version != "":
		return i18n.T(lang, "tui.trial.details.version", version)
	case branch != "":
		return i18n.T(lang, "tui.trial.details.branch", branch)
	}
	return ""
}

func trialDialogTitle(lang string, st trial.State) string {
	if d := trialDetails(lang, st); d != "" {
		return i18n.T(lang, "tui.dlg.trial.title", d)
	}
	return i18n.T(lang, "tui.dlg.trial.titlePlain")
}

func trialOfferQuestion(lang string, st trial.State) string {
	if d := trialDetails(lang, st); d != "" {
		return i18n.T(lang, "tui.restart.offer.question", d)
	}
	return i18n.T(lang, "tui.restart.offer.questionPlain")
}

func trialLineNotice(lang string, st trial.State) string {
	if d := trialDetails(lang, st); d != "" {
		return i18n.T(lang, "tui.restart.lineNotice", d)
	}
	return i18n.T(lang, "tui.restart.lineNoticePlain")
}

// takeNewTrialBuild сообщает, что есть новая готовая пробная сборка (фаза built,
// BuiltAt позже старта TUI, ещё не предложенная), и запоминает BuiltAt.
func takeNewTrialBuild(rep trial.Report, startedAt time.Time, lastOffered *string) (trial.State, bool) {
	if rep.RunningFrom == "trial" || rep.Phase != "built" {
		return trial.State{}, false
	}
	builtAt := strings.TrimSpace(rep.State.BuiltAt)
	if builtAt == "" || builtAt == *lastOffered {
		return trial.State{}, false
	}
	at, err := time.Parse(time.RFC3339, builtAt)
	if err != nil || !at.After(startedAt) {
		return trial.State{}, false
	}
	*lastOffered = builtAt
	return rep.State, true
}

func sessionIDOf(s *storage.Session) string {
	if s == nil {
		return ""
	}
	return s.ID
}

// ---------------- полноэкранный TUI ----------------

// promptTrialStartupIfNeeded один раз за запуск проверяет пробную сборку, когда
// слой диалога свободен.
func (a *fsApp) promptTrialStartupIfNeeded() {
	if a.trialPrompted || a.running || a.trialBusy || a.dlg != nil {
		return
	}
	a.trialPrompted = true
	a.maybePromptTrialStartup()
}

// maybePromptTrialStartup показывает стартовый выбор действия в пробной сборке.
func (a *fsApp) maybePromptTrialStartup() {
	if a.running || a.trialBusy || a.dlg != nil || a.rt == nil || strings.TrimSpace(a.rt.RootDir) == "" {
		return
	}
	rep := trialStatusFn(a.rt.RootDir)
	if !trialPending(rep) {
		return
	}
	// Test первым: sel=0 по умолчанию, Enter (и Enter после фильтра) — безопасный
	// выбор «остаться в пробной версии»; Accept только явной навигацией.
	items := []selectItem{
		{Label: a.tr("tui.trial.item.test"), Desc: a.tr("tui.trial.item.testDesc"), Value: "test"},
		{Label: a.tr("tui.trial.item.accept"), Desc: a.tr("tui.trial.item.acceptDesc"), Value: "accept"},
		{Label: a.tr("tui.trial.item.rework"), Desc: a.tr("tui.trial.item.reworkDesc"), Value: "rework"},
	}
	a.openSelect(trialDialogTitle(a.lang, rep.State), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "test" {
			a.trialTestHint()
			return
		}
		switch res.Value {
		case "accept":
			a.trialAccept()
		case "rework":
			a.trialRework()
		}
	})
}

func (a *fsApp) trialTestHint() {
	text := a.tr("tui.trial.testHint")
	a.status = text
	a.addBlock(block{kind: blockPlain, text: text})
}

// trialApplying показывает блок «Применяю изменения…» до долгой операции.
func (a *fsApp) trialApplying() {
	a.addBlock(block{kind: blockPlain, text: a.tr("tui.trial.applying")})
	a.draw()
}

// trialAccept запускает Accept в фоне (go build/vet/test могут идти минутами):
// UI не блокируется, результат забирает pollTrialAccept в главном цикле.
func (a *fsApp) trialAccept() {
	if a.trialBusy {
		return
	}
	a.trialBusy = true
	ch := make(chan error, 1) // буфер 1: горутина не зависнет, даже если TUI уже закрыт
	a.trialAcceptCh = ch
	ctx, cancel := context.WithCancel(context.Background())
	a.trialCancel = cancel
	a.trialApplying()
	rootDir := a.rt.RootDir
	go func() {
		_, err := trialAcceptFn(ctx, rootDir)
		ch <- err
	}()
}

// pollTrialAccept неблокирующе забирает результат фонового trialAccept (вызывается в главном цикле).
func (a *fsApp) pollTrialAccept() {
	if !a.trialBusy || a.trialAcceptCh == nil {
		return
	}
	select {
	case err := <-a.trialAcceptCh:
		a.trialBusy = false
		a.trialAcceptCh = nil
		if a.trialCancel != nil {
			a.trialCancel()
			a.trialCancel = nil
		}
		if err != nil {
			a.addError(err)
			return
		}
		a.restartInto(trial.ProductionBinaryPath(a.rt.RootDir), a.currentSessionID())
	default:
	}
}

// shutdownTrialAccept отменяет фоновый trial.Accept и ждёт завершения отката merge
// (не дольше 15 с), чтобы выход из TUI не оставил MERGE_HEAD на диске.
func (a *fsApp) shutdownTrialAccept() {
	if a.trialCancel != nil {
		a.trialCancel()
	}
	if !a.trialBusy || a.trialAcceptCh == nil {
		a.trialCancel = nil
		return
	}
	select {
	case <-a.trialAcceptCh:
	case <-time.After(15 * time.Second):
	}
	a.trialBusy = false
	a.trialAcceptCh = nil
	a.trialCancel = nil
}

func (a *fsApp) trialRework() {
	a.trialApplying()
	rep, err := trialReworkFn(context.Background(), a.rt.RootDir)
	if err != nil {
		a.addError(err)
		return
	}
	sid := strings.TrimSpace(rep.State.SessionID)
	if sid == "" {
		sid = a.currentSessionID()
	}
	a.restartInto(trial.ProductionBinaryPath(a.rt.RootDir), sid)
}

func (a *fsApp) currentSessionID() string {
	return sessionIDOf(a.current)
}

// restartInto запрашивает плавный перезапуск в exe с открытием sessionID и выходит из TUI.
func (a *fsApp) restartInto(exe, sessionID string) {
	RequestRestart(BuildRestartRequest(exe, sessionID))
	a.quit = true
}

// maybeOfferTrialRestart после завершения хода предлагает перезапуск в новую пробную сборку.
func (a *fsApp) maybeOfferTrialRestart() {
	if a.running || a.trialBusy || a.dlg != nil || a.quit || a.rt == nil || strings.TrimSpace(a.rt.RootDir) == "" {
		return
	}
	st, ok := takeNewTrialBuild(trialStatusFn(a.rt.RootDir), a.startedAt, &a.lastOfferedBuiltAt)
	if !ok {
		return
	}
	a.openConfirm(a.tr("tui.restart.offer.title"), trialOfferQuestion(a.lang, st), func(res DialogResult) {
		if res.Value == "yes" {
			a.restartInto(trial.TrialBinaryPath(a.rt.RootDir), a.currentSessionID())
		}
	})
}

// cmdEvolution — /evolution: в release создаёт новую сессию эволюции АРЭС,
// в пробной сборке открывает сессию, из которой собрана пробная версия.
func (a *fsApp) cmdEvolution() {
	if a.running || a.trialBusy {
		a.status = a.tr("tui.fs.busy")
		return
	}
	rep := trialStatusFn(a.rt.RootDir)
	if rep.RunningFrom == "trial" {
		found := lookupPrimarySession(a.rt, rep.State.SessionID)
		if found == nil {
			a.addBlock(block{kind: blockError, text: a.tr("tui.evolution.noSession")})
			return
		}
		a.switchToSession(found, false)
		a.statusAfterSwitch("tui.evolution.openedStatus")
		a.addBlock(block{kind: blockPlain, text: a.tr("tui.evolution.opened", found.ID)})
		return
	}
	created, err := a.rt.Storage.CreateSession(a.tr("tui.evolution.sessionTitle"), a.rt.Primary, "")
	if err != nil {
		a.addError(err)
		return
	}
	a.switchToSession(&created, false)
	a.status = a.tr("tui.evolution.createdStatus")
	a.addBlock(block{kind: blockPlain, text: a.tr("tui.evolution.created", created.ID)})
}

// ---------------- line-режим ----------------

// lineTrialStartupChoice — стартовый выбор в пробной сборке (line-режим).
// true — запрошен перезапуск (runLine должен завершиться, cli запустит его).
// В неинтерактивном вводе (пайп/файл) строка не читается: печатаем подсказку.
func lineTrialStartupChoice(rt *app.Runtime, lang string, tr func(string, ...any) string, reader *bufio.Reader, out, errOut io.Writer, current *storage.Session, interactive bool) bool {
	rep := trialStatusFn(rt.RootDir)
	if !trialPending(rep) {
		return false
	}
	if !interactive {
		fmt.Fprintln(out, tr("tui.trial.testHint"))
		return false
	}
	fmt.Fprintln(out, trialDialogTitle(lang, rep.State))
	fmt.Fprintln(out, tr("tui.trial.lineOptions",
		tr("tui.trial.item.accept"), tr("tui.trial.item.test"), tr("tui.trial.item.rework")))
	fmt.Fprint(out, tr("tui.trial.linePrompt"))
	line, _ := reader.ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "1", "a", "accept":
		fmt.Fprintln(out, tr("tui.trial.applying"))
		if _, err := trialAcceptFn(context.Background(), rt.RootDir); err != nil {
			fmt.Fprintln(errOut, tr("tui.error", security.MaskURLs(security.Redact(err.Error()))))
			return false
		}
		RequestRestart(BuildRestartRequest(trial.ProductionBinaryPath(rt.RootDir), sessionIDOf(current)))
		return true
	case "3", "r", "rework":
		fmt.Fprintln(out, tr("tui.trial.applying"))
		rrep, err := trialReworkFn(context.Background(), rt.RootDir)
		if err != nil {
			fmt.Fprintln(errOut, tr("tui.error", security.MaskURLs(security.Redact(err.Error()))))
			return false
		}
		sid := strings.TrimSpace(rrep.State.SessionID)
		if sid == "" {
			sid = sessionIDOf(current)
		}
		RequestRestart(BuildRestartRequest(trial.ProductionBinaryPath(rt.RootDir), sid))
		return true
	default:
		fmt.Fprintln(out, tr("tui.trial.testHint"))
		return false
	}
}
