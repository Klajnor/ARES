package tui

import (
	"context"
	"io"
	"strconv"
	"strings"

	"ares/internal/storage"
	"ares/internal/tools"
)

// questionCustomValue — Value пункта «Свой ответ…» в диалоге вопроса.
const questionCustomValue = "custom"

// questionEvent — вопрос ask_user от хода сессии sid, ожидающий ответа.
// answer — канал ответа этого хода (буфер 1, никогда не закрывается).
type questionEvent struct {
	sid      string
	question string
	options  []tools.AskUserOption
	answer   chan string
}

// makeAskUser создаёт callback ask_user для хода сессии sid: отправляет вопрос
// в главный цикл и ждёт ответа, отмены контекста или выхода из TUI.
func (a *fsApp) makeAskUser(sid string, answerCh chan string) func(context.Context, tools.AskUserRequest) (string, error) {
	return func(ctx context.Context, req tools.AskUserRequest) (string, error) {
		qe := questionEvent{
			sid:      sid,
			question: strings.TrimSpace(req.Question),
			options:  append([]tools.AskUserOption(nil), req.Options...),
			answer:   answerCh,
		}
		select {
		case a.questions <- qe:
		case <-ctx.Done():
			return "", ctx.Err()
		case <-a.quitCh:
			return "", context.Canceled
		}
		select {
		case ans := <-answerCh:
			return ans, nil
		case <-ctx.Done():
			return "", ctx.Err()
		case <-a.quitCh:
			return "", context.Canceled
		}
	}
}

// handleQuestion регистрирует вопрос ask_user: будит бейдж/подсказку, добавляет
// блок вопроса в транскрипт сессии (активной или фоновой). Для активной сессии
// вопрос с вариантами сразу открывает select-диалог.
func (a *fsApp) handleQuestion(qe questionEvent) {
	sid := qe.sid
	active := sid == a.sessionID()
	var st runState
	if active {
		st = a.activeRunState()
	} else {
		rt := a.runs[sid]
		if rt == nil {
			return
		}
		st = rt.state()
	}
	// Вопрос устаревшего/завершённого хода игнорируем (nil-канал не совпадает
	// с каналом вопроса; канал хода остаётся тем же до конца хода).
	if !*st.running || *st.answerCh != qe.answer {
		return
	}
	*st.qAwaiting = true
	*st.qText = qe.question
	*st.qOptions = append([]tools.AskUserOption(nil), qe.options...)
	*st.qDlgDismissed = false
	*st.answerCh = qe.answer
	*st.blocks = append(*st.blocks, block{kind: blockQuestion, text: qe.question, options: qe.options})
	// Другим процессам видно, что сессия ждёт ответа пользователя.
	a.markSessionActivity(sid, storage.ActivityWaiting)
	if active {
		a.status = a.tr("tui.question.answerHint")
		a.maybeOpenQuestionDialog()
	}
	a.notifyQuestion()
}

// maybeOpenQuestionDialog открывает select-диалог с вариантами ответа, если
// активная сессия ждёт ответа с вариантами, диалог ещё не отклонён и слой
// диалога свободен. Вопрос без вариантов идёт прежним путём (ввод в редакторе).
func (a *fsApp) maybeOpenQuestionDialog() {
	if !a.qAwaiting || a.dlg != nil || a.qDlgDismissed || len(a.qOptions) == 0 {
		return
	}
	items := make([]selectItem, 0, len(a.qOptions)+1)
	for i, opt := range a.qOptions {
		items = append(items, selectItem{Label: opt.Label, Desc: opt.Description, Value: strconv.Itoa(i)})
	}
	items = append(items, selectItem{Label: a.tr("tui.question.customOption"), Value: questionCustomValue})
	d := newSelectDialog(a.qText, items, a.th, a.lang)
	d.hint = a.tr("tui.dlg.hint.question")
	d.onCtrlE = a.onQuestionCtrlE
	a.openDialog(d, a.onQuestionPicked)
}

// onQuestionPicked — итог select-диалога вопроса: вариант — сразу ответ
// (его label), «Свой ответ…» и Esc — свободный ввод в редакторе (диалог
// больше не всплывает до нового вопроса).
func (a *fsApp) onQuestionPicked(res DialogResult) {
	if !res.Accepted || res.Value == questionCustomValue {
		a.qDlgDismissed = true
		return
	}
	i, err := strconv.Atoi(res.Value)
	if err != nil || i < 0 || i >= len(a.qOptions) {
		return
	}
	a.answerActiveQuestion(a.qOptions[i].Label, true)
}

// onQuestionCtrlE открывает inputDialog, предзаполненный label выбранного
// варианта: пользователь дописывает/правит текст, Enter отправляет его
// ответом. Esc (или пустой ввод) возвращает к select-диалогу с прежним
// выделением; на пункте «Свой ответ…» Ctrl+E ничего не делает.
func (a *fsApp) onQuestionCtrlE(d *selectDialog) {
	it, ok := d.Selected()
	if !ok || it.Value == questionCustomValue {
		return
	}
	i, err := strconv.Atoi(it.Value)
	if err != nil || i < 0 || i >= len(a.qOptions) {
		return
	}
	label := a.qOptions[i].Label
	prev := d
	in := newInputDialog(a.tr("tui.question.editTitle"), a.tr("tui.question.editPrompt"), label, false, a.th, a.lang)
	a.openDialog(in, func(res DialogResult) {
		text := strings.TrimSpace(res.Value)
		if !res.Accepted || text == "" {
			a.openDialog(prev, a.onQuestionPicked)
			return
		}
		a.answerActiveQuestion(text, true)
	})
}

// notifyQuestion — best-effort звонок терминала (бейдж обновится при отрисовке).
func (a *fsApp) notifyQuestion() {
	if a.term == nil {
		return
	}
	if w := a.term.Out(); w != nil {
		_, _ = io.WriteString(w, "\a")
	}
}

// answerActiveQuestion отправляет ответ в ожидающий ask_user активной сессии.
// Новый ход/очередь не запускаются; ответ виден в транскрипте как user-блок.
// Канал ответа хода сохраняется: в том же ходе может быть ещё один ask_user;
// окончательно answerCh очищается при завершении/отмене хода. keepDraft
// сохраняет черновик редактора (ответ выбран в диалоге вариантов); при
// свободном вводе из редактора (false) редактор очищается.
func (a *fsApp) answerActiveQuestion(text string, keepDraft bool) {
	ch := a.answerCh
	a.qAwaiting = false
	a.qText = ""
	a.qOptions = nil
	a.qDlgDismissed = false
	a.status = ""
	// Ответ дан: если ход ещё идёт, для других процессов сессия снова "running".
	if a.running {
		a.markSessionActivity(a.sessionID(), storage.ActivityRunning)
	}
	if ch != nil {
		select {
		case ch <- text:
		default:
		}
	}
	a.ed.PushHistory(text)
	if !keepDraft {
		a.ed.Clear()
		a.sg.Reset()
	}
	a.addBlock(block{kind: blockUser, text: text})
}

// clearActiveQuestion сбрасывает ожидание ответа активной сессии.
func (a *fsApp) clearActiveQuestion() {
	a.qAwaiting = false
	a.qText = ""
	a.qOptions = nil
	a.qDlgDismissed = false
	a.answerCh = nil
	// При отмене хода метку не перезаписываем: AgentSystem сам снимет её по завершении.
	if a.running && !a.cancelled {
		a.markSessionActivity(a.sessionID(), storage.ActivityRunning)
	}
}

// statusAfterSwitch выставляет статус переключения сессии, но сохраняет
// подсказку ответа, если открытая сессия ждёт ответа ask_user.
func (a *fsApp) statusAfterSwitch(defaultKey string) {
	if a.qAwaiting {
		a.status = a.tr("tui.question.answerHint")
		return
	}
	a.status = a.tr(defaultKey)
}
