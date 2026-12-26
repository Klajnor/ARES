package tui

import (
	"context"
	"io"
	"strings"
)

// questionEvent — вопрос ask_user от хода сессии sid, ожидающий ответа.
// answer — канал ответа этого хода (буфер 1, никогда не закрывается).
type questionEvent struct {
	sid      string
	question string
	answer   chan string
}

// makeAskUser создаёт callback ask_user для хода сессии sid: отправляет вопрос
// в главный цикл и ждёт ответа, отмены контекста или выхода из TUI.
func (a *fsApp) makeAskUser(sid string, answerCh chan string) func(context.Context, string) (string, error) {
	return func(ctx context.Context, question string) (string, error) {
		qe := questionEvent{sid: sid, question: strings.TrimSpace(question), answer: answerCh}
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
// блок вопроса в транскрипт сессии (активной или фоновой).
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
	*st.answerCh = qe.answer
	*st.blocks = append(*st.blocks, block{kind: blockQuestion, text: qe.question})
	if active {
		a.status = a.tr("tui.question.answerHint")
	}
	a.notifyQuestion()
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
// окончательно answerCh очищается при завершении/отмене хода.
func (a *fsApp) answerActiveQuestion(text string) {
	ch := a.answerCh
	a.qAwaiting = false
	a.qText = ""
	a.status = ""
	if ch != nil {
		select {
		case ch <- text:
		default:
		}
	}
	a.ed.PushHistory(text)
	a.ed.Clear()
	a.sg.Reset()
	a.addBlock(block{kind: blockUser, text: text})
}

// clearActiveQuestion сбрасывает ожидание ответа активной сессии.
func (a *fsApp) clearActiveQuestion() {
	a.qAwaiting = false
	a.qText = ""
	a.answerCh = nil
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
