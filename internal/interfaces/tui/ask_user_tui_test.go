package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"ares/internal/agent"
	"ares/internal/config"
	"ares/internal/i18n"
	"ares/internal/llm"
	"ares/internal/prompttpl"
	"ares/internal/term"
)

// askLLM — скриптовый fake для ask_user: пока в текущем ходе нет tool-результата,
// возвращает вызов ask_user с вопросом по последнему user-сообщению; после
// ответа — финальный текст «answer=<tool result>».
type askLLM struct {
	mu      sync.Mutex
	calls   int
	seen    [][]llm.Message
	started chan int
	maxAsks int              // сколько раз спрашивать ask_user в одном ходе (0/1 => один)
	options []map[string]any // варианты ответа ask_user (nil — без options)
}

func newAskLLM() *askLLM {
	return &askLLM{started: make(chan int, 32)}
}

func (l *askLLM) Chat(ctx context.Context, msgs []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}
	l.mu.Lock()
	l.calls++
	call := l.calls
	l.seen = append(l.seen, append([]llm.Message(nil), msgs...))
	l.mu.Unlock()
	select {
	case l.started <- call:
	default:
	}
	lastUser := -1
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "user" {
			lastUser = i
			break
		}
	}
	var toolResults []string
	for i := lastUser + 1; i < len(msgs); i++ {
		if msgs[i].Role == "tool" {
			toolResults = append(toolResults, strings.TrimSpace(msgs[i].Content))
		}
	}
	asks := l.maxAsks
	if asks <= 0 {
		asks = 1
	}
	if len(toolResults) < asks {
		userText := ""
		if lastUser >= 0 {
			userText = strings.TrimSpace(msgs[lastUser].Content)
		}
		question := "Proceed?"
		if userText != "" {
			question = "Q: " + userText
			if len(toolResults) > 0 {
				question = fmt.Sprintf("Q%d: %s", len(toolResults)+1, userText)
			}
		}
		argsMap := map[string]any{"question": question}
		if l.options != nil {
			argsMap["options"] = l.options
		}
		args, _ := json.Marshal(argsMap)
		return &llm.ChatResponse{
			Message: llm.Message{
				Role: "assistant",
				ToolCalls: []llm.ToolCall{{
					ID:       fmt.Sprintf("call_ask_%d", len(toolResults)+1),
					Type:     "function",
					Function: llm.FunctionCall{Name: "ask_user", Arguments: string(args)},
				}},
			},
			FinishReason: "stop",
			Usage:        &llm.Usage{PromptTokens: 1, CompletionTokens: 1, TotalTokens: 2},
		}, nil
	}
	return &llm.ChatResponse{
		Message:      llm.Message{Role: "assistant", Content: "answer=" + strings.Join(toolResults, "|")},
		FinishReason: "stop",
		Usage:        &llm.Usage{PromptTokens: 1, CompletionTokens: 1, TotalTokens: 2},
	}, nil
}

// lastToolResults — tool-результаты в последнем запросе к LLM.
func (l *askLLM) lastToolResults() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.seen) == 0 {
		return nil
	}
	var out []string
	for _, m := range l.seen[len(l.seen)-1] {
		if m.Role == "tool" {
			out = append(out, m.Content)
		}
	}
	return out
}

func (l *askLLM) toolResults() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for _, msgs := range l.seen {
		for _, m := range msgs {
			if m.Role == "tool" {
				out = append(out, m.Content)
			}
		}
	}
	return out
}

func (l *askLLM) callCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.calls
}

func transcriptText(a *fsApp) string {
	return strings.Join(a.transcriptLines(newRenderer(a.th, a.lang, 120)), "\n")
}

// TestAskUserActiveFlow: активный ход спрашивает → блок вопроса + подсказка
// статуса; встроенные команды работают; ответ уходит в ask_user и НЕ создаёт
// новый ход/задачу; финальный ответ содержит ответ пользователя.
func TestAskUserActiveFlow(t *testing.T) {
	llmFake := newAskLLM()
	a, sa, _ := newParallelPair(t, llmFake)
	a.ed.SetText("go")
	a.submit()
	waitParallel(t, "A waiting for answer", a, func() bool { return a.isWaitingSession(sa.ID) })

	if !a.qAwaiting || a.qText == "" || a.answerCh == nil {
		t.Fatalf("question state: awaiting=%v text=%q ch=%v", a.qAwaiting, a.qText, a.answerCh)
	}
	if a.qText != "Q: go" {
		t.Errorf("qText = %q, want Q: go", a.qText)
	}
	if kind, text := lastBlockText(a); kind != blockQuestion || text != "Q: go" {
		t.Errorf("question block = %v %q", kind, text)
	}
	if got := transcriptText(a); !strings.Contains(got, "? Agent asks: Q: go") {
		t.Errorf("transcript missing localized question prefix:\n%s", got)
	}
	hint := i18n.T("en", "tui.question.answerHint")
	if a.status != hint {
		t.Errorf("status = %q, want answer hint", a.status)
	}
	if a.waitingSessionCount() != 1 {
		t.Errorf("waitingSessionCount = %d", a.waitingSessionCount())
	}
	footer := stripSGR(a.footerLine(newRenderer(a.th, a.lang, 160), 160))
	if !strings.Contains(footer, "● 1 running") || !strings.Contains(footer, "? 1 waiting") {
		t.Errorf("footer badges = %q", footer)
	}

	// Остальные встроенные команды во время активного хода (и ожидания ответа)
	// недоступны: busy, ввод остаётся в редакторе, вопрос продолжает ждать.
	for _, cmdText := range []string{"/help", "/session compact", "/tree", "/quit"} {
		a.ed.SetText(cmdText)
		a.submit()
		if a.status != i18n.T("en", "tui.fs.busy") {
			t.Errorf("%s while question pending: status=%q, want busy", cmdText, a.status)
		}
		if a.ed.Text() != cmdText || a.dlg != nil || a.quit {
			t.Errorf("%s while question pending: text=%q dlg=%T quit=%v", cmdText, a.ed.Text(), a.dlg, a.quit)
		}
		if !a.qAwaiting || a.answerCh == nil {
			t.Fatalf("%s cleared question state", cmdText)
		}
	}
	a.ed.Clear()
	// /sessions разрешён во время хода: открывает пикер, вопрос сохраняется.
	a.ed.SetText("/sessions")
	a.submit()
	if _, ok := a.dlg.(*selectDialog); !ok {
		t.Fatalf("/sessions while question pending: dlg=%T", a.dlg)
	}
	if !a.qAwaiting || a.answerCh == nil {
		t.Fatal("/sessions cleared question state")
	}
	a.handleKey(kKind(term.KeyEsc))
	if a.dlg != nil {
		t.Fatalf("sessions picker not closed: %T", a.dlg)
	}

	// Ответ: user-блок, ожидание очищено, канал хода сохранён до конца хода,
	// новый ход не создаётся.
	answerCh := a.answerCh
	a.ed.SetText("yes please")
	a.submit()
	if a.qAwaiting || a.qText != "" {
		t.Fatalf("question state after answer: awaiting=%v text=%q", a.qAwaiting, a.qText)
	}
	if a.answerCh != answerCh {
		t.Errorf("answerCh must be kept for the rest of the turn after answer")
	}
	if a.status != "" {
		t.Errorf("status after answer = %q, want empty", a.status)
	}
	if !a.ed.Empty() {
		t.Errorf("editor not cleared: %q", a.ed.Text())
	}
	foundAnswer := false
	for _, b := range a.blocks {
		if b.kind == blockUser && b.text == "yes please" {
			foundAnswer = true
		}
	}
	if !foundAnswer {
		t.Errorf("answer user block missing: %+v", a.blocks)
	}

	waitParallel(t, "A finished", a, func() bool { return !a.running && !a.isWaitingSession(sa.ID) })
	if a.answerCh != nil || a.qAwaiting || a.qText != "" {
		t.Errorf("question state not cleared after finish: awaiting=%v text=%q ch=%v", a.qAwaiting, a.qText, a.answerCh)
	}
	if got := transcriptText(a); !strings.Contains(got, "answer=yes please") {
		t.Errorf("final assistant text missing answer:\n%s", got)
	}
	results := llmFake.toolResults()
	if len(results) != 1 || results[0] != "yes please" {
		t.Errorf("ask_user tool results = %+v, want [yes please]", results)
	}
	store := a.rt.Storage
	msgs, _ := store.GetMessages(sa.ID)
	userMsgs := 0
	seenTool := false
	for _, m := range msgs {
		if m.Role == "user" {
			userMsgs++
		}
		if m.Role == "tool" && m.Content == "yes please" {
			seenTool = true
		}
	}
	if userMsgs != 1 {
		t.Errorf("user messages in storage = %d, want 1 (answer must not start a new turn): %+v", userMsgs, msgs)
	}
	if !seenTool {
		t.Errorf("tool result answer missing in storage messages: %+v", msgs)
	}
	if tasks, _ := store.ListTasks(); len(tasks) != 1 {
		t.Errorf("tasks = %d, want 1 (answer must not create a new task)", len(tasks))
	}
	if a.isWaitingSession(sa.ID) || a.waitingSessionCount() != 0 {
		t.Error("waiting state not cleared after finish")
	}
	footer = stripSGR(a.footerLine(newRenderer(a.th, a.lang, 160), 160))
	if strings.Contains(footer, "waiting") || strings.Contains(footer, "running") {
		t.Errorf("badges not cleared after finish: %q", footer)
	}
}

// TestAskUserSecondQuestionSameTurn: два ask_user в одном ходе — канал ответа
// хода сохраняется после первого ответа; второй вопрос снова показывает блок
// и подсказку; оба ответа доходят до LLM.
func TestAskUserSecondQuestionSameTurn(t *testing.T) {
	llmFake := newAskLLM()
	llmFake.maxAsks = 2
	a, sa, _ := newParallelPair(t, llmFake)
	a.ed.SetText("go")
	a.submit()
	waitParallel(t, "first question", a, func() bool {
		return a.isWaitingSession(sa.ID) && a.qText == "Q: go"
	})
	ch := a.answerCh
	if ch == nil {
		t.Fatal("answerCh is nil on first question")
	}

	a.ed.SetText("first")
	a.submit()
	if a.qAwaiting || a.qText != "" {
		t.Fatalf("question state after first answer: awaiting=%v text=%q", a.qAwaiting, a.qText)
	}
	if a.answerCh != ch {
		t.Fatal("answerCh changed/nil after first answer (second ask_user would hang)")
	}

	waitParallel(t, "second question", a, func() bool {
		return a.isWaitingSession(sa.ID) && a.qText == "Q2: go"
	})
	if a.answerCh != ch {
		t.Errorf("second question must reuse the turn answerCh")
	}
	if a.status != i18n.T("en", "tui.question.answerHint") {
		t.Errorf("status on second question = %q", a.status)
	}
	questions := 0
	for _, b := range a.blocks {
		if b.kind == blockQuestion {
			questions++
		}
	}
	if questions != 2 {
		t.Errorf("question blocks = %d, want 2: %+v", questions, a.blocks)
	}

	a.ed.SetText("second")
	a.submit()
	waitParallel(t, "turn finished", a, func() bool { return !a.running && !a.isWaitingSession(sa.ID) })
	if a.answerCh != nil || a.qAwaiting {
		t.Errorf("question state not cleared after turn end: awaiting=%v ch=%v", a.qAwaiting, a.answerCh)
	}
	last := llmFake.lastToolResults()
	if len(last) != 2 || last[0] != "first" || last[1] != "second" {
		t.Errorf("tool results in final LLM request = %+v, want [first second]", last)
	}
	if got := transcriptText(a); !strings.Contains(got, "answer=first|second") {
		t.Errorf("final text missing both answers:\n%s", got)
	}
	msgs, _ := a.rt.Storage.GetMessages(sa.ID)
	userMsgs := 0
	var toolMsgs []string
	for _, m := range msgs {
		if m.Role == "user" {
			userMsgs++
		}
		if m.Role == "tool" {
			toolMsgs = append(toolMsgs, m.Content)
		}
	}
	if userMsgs != 1 {
		t.Errorf("storage user messages = %d, want 1", userMsgs)
	}
	if len(toolMsgs) != 2 || toolMsgs[0] != "first" || toolMsgs[1] != "second" {
		t.Errorf("storage tool results = %+v, want [first second]", toolMsgs)
	}
}

// TestAskUserLiteralAnswers: пока активный ход ждёт ответа, !shell, шаблоны и
// невстроенные /команды не исполняются, а уходят литеральным ответом.
func TestAskUserLiteralAnswers(t *testing.T) {
	cases := []struct {
		name  string
		input string
		setup func(a *fsApp, shellCalls *int)
		check func(t *testing.T, a *fsApp)
	}{
		{
			name:  "shell literal",
			input: "!echo hi",
			setup: func(a *fsApp, shellCalls *int) {
				a.shellRunner = func(context.Context, string, string) (string, error) {
					*shellCalls++
					return "shell ran", nil
				}
			},
			check: func(t *testing.T, a *fsApp) {
				if a.shellRunner == nil {
					t.Fatal("shellRunner not set")
				}
			},
		},
		{
			name:  "unknown slash literal",
			input: "/unknown",
			check: func(t *testing.T, a *fsApp) {
				if blocksContain(a.blocks, "Unknown command") || blocksContain(a.blocks, "Неизвестная команда") {
					t.Errorf("literal /unknown executed as command: %+v", a.blocks)
				}
			},
		},
		{
			name:  "template literal",
			input: "/note hi",
			setup: func(a *fsApp, shellCalls *int) {
				a.templates = []prompttpl.Template{{Name: "note", Body: "EXPANDED_TEMPLATE_BODY\n"}}
			},
			check: func(t *testing.T, a *fsApp) {
				if blocksContain(a.blocks, "EXPANDED_TEMPLATE_BODY") {
					t.Errorf("template executed instead of literal answer: %+v", a.blocks)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			llmFake := newAskLLM()
			a, sa, _ := newParallelPair(t, llmFake)
			shellCalls := 0
			if tc.setup != nil {
				tc.setup(a, &shellCalls)
			}
			a.ed.SetText("go")
			a.submit()
			waitParallel(t, "waiting", a, func() bool {
				return a.isWaitingSession(sa.ID) && a.qText == "Q: go"
			})

			a.ed.SetText(tc.input)
			a.submit()
			if a.qAwaiting {
				t.Fatalf("literal input %q did not answer the question", tc.input)
			}
			if shellCalls != 0 {
				t.Errorf("!shell executed while awaiting answer: %d calls", shellCalls)
			}
			waitParallel(t, "finished", a, func() bool {
				return !a.running && !a.isWaitingSession(sa.ID)
			})
			results := llmFake.lastToolResults()
			if len(results) != 1 || results[0] != tc.input {
				t.Errorf("tool result = %+v, want literal %q", results, tc.input)
			}
			if got := transcriptText(a); !strings.Contains(got, "answer="+tc.input) {
				t.Errorf("final text missing literal answer %q:\n%s", tc.input, got)
			}
			// Литеральный ответ показан user-блоком и не создал новый ход/задачу.
			if tc.check != nil {
				tc.check(t, a)
			}
			msgs, _ := a.rt.Storage.GetMessages(sa.ID)
			userMsgs := 0
			for _, m := range msgs {
				if m.Role == "user" {
					userMsgs++
				}
			}
			if userMsgs != 1 {
				t.Errorf("storage user messages = %d, want 1: %+v", userMsgs, msgs)
			}
		})
	}
}

// TestAskUserAnswerBypassesSteerQueue: ответ при queueMode=steer не попадает в
// очередь агента (steer/follow-up), а доставляется в ask_user.
func TestAskUserAnswerBypassesSteerQueue(t *testing.T) {
	llmFake := newAskLLM()
	a, sa, _ := newParallelPair(t, llmFake)
	a.queueMode = config.QueueModeSteer
	a.ed.SetText("go")
	a.submit()
	waitParallel(t, "waiting", a, func() bool {
		return a.isWaitingSession(sa.ID) && a.qText == "Q: go"
	})
	if a.runQueue == nil {
		t.Fatal("running turn has no agent queue")
	}

	a.ed.SetText("steer-answer")
	a.submit()
	if a.qAwaiting {
		t.Fatal("answer did not clear qAwaiting")
	}
	if a.runQueue == nil {
		t.Fatal("runQueue unexpectedly nil")
	}
	if steering, followUp := a.runQueue.Pending(); steering != 0 || followUp != 0 {
		t.Errorf("answer was queued to agent: steering=%d followUp=%d", steering, followUp)
	}
	if len(a.pendingQueue) != 0 {
		t.Errorf("answer landed in pendingQueue: %+v", a.pendingQueue)
	}
	waitParallel(t, "finished", a, func() bool { return !a.running && !a.isWaitingSession(sa.ID) })
	results := llmFake.lastToolResults()
	if len(results) != 1 || results[0] != "steer-answer" {
		t.Errorf("tool results = %+v, want [steer-answer]", results)
	}
	if got := transcriptText(a); !strings.Contains(got, "answer=steer-answer") {
		t.Errorf("final text missing answer:\n%s", got)
	}
}

// TestAskUserBackgroundFlow: A спрашивает и уходит в фон (через /sessions <id>),
// активная B не затронута; бейдж/маркер «?»; возврат к A восстанавливает вопрос
// и подсказку; ответ завершает A, маркеры исчезают.
func TestAskUserBackgroundFlow(t *testing.T) {
	llmFake := newAskLLM()
	a, sa, sb := newParallelPair(t, llmFake)
	a.ed.SetText("goA")
	a.submit()
	waitParallel(t, "A waiting", a, func() bool { return a.isWaitingSession(sa.ID) })

	// Переключение встроенной командой /sessions во время ожидания вопроса.
	a.ed.SetText("/sessions " + sb.ID)
	a.submit()
	if a.current == nil || a.current.ID != sb.ID {
		t.Fatalf("current = %+v, want B", a.current)
	}
	if a.qAwaiting || !a.runs[sa.ID].qAwaiting {
		t.Fatalf("question state after switch: active=%v bg=%v", a.qAwaiting, a.runs[sa.ID].qAwaiting)
	}
	if a.status != i18n.T("en", "tui.status.sessionLoaded") {
		t.Errorf("active B status = %q, want sessionLoaded (not answer hint)", a.status)
	}
	if blocksContain(a.blocks, "Q: goA") || strings.Contains(transcriptText(a), "Agent asks") {
		t.Errorf("background question leaked into active B: %+v", a.blocks)
	}
	if a.waitingSessionCount() != 1 || !a.isWaitingSession(sa.ID) || a.questionText(sa.ID) != "Q: goA" {
		t.Errorf("waiting helpers: count=%d isWaiting=%v text=%q", a.waitingSessionCount(), a.isWaitingSession(sa.ID), a.questionText(sa.ID))
	}
	footer := stripSGR(a.footerLine(newRenderer(a.th, a.lang, 160), 160))
	if !strings.Contains(footer, "● 1 running") || !strings.Contains(footer, "? 1 waiting") {
		t.Errorf("background footer badges = %q", footer)
	}

	// Пикер /sessions: у A маркер «?» и waiting desc, у B маркеров нет.
	a.runCommand(Command{Name: "sessions"})
	d := openSelectDialog(t, a)
	if it := findItemByValue(d, sa.ID); !strings.HasPrefix(it.Label, "? ") || !strings.Contains(itemText(it), "waiting for answer") {
		t.Errorf("waiting A picker item = %+v", it)
	}
	if it := findItemByValue(d, sb.ID); strings.HasPrefix(it.Label, "? ") || strings.Contains(itemText(it), "waiting") {
		t.Errorf("idle B picker item marked waiting: %+v", it)
	}
	a.handleKey(kKind(term.KeyEsc))

	// Возврат к A: вопрос и подсказка восстановлены.
	a.ed.SetText("/sessions " + sa.ID)
	a.submit()
	if a.current == nil || a.current.ID != sa.ID {
		t.Fatalf("current = %+v, want A", a.current)
	}
	if !a.qAwaiting || a.qText != "Q: goA" || a.answerCh == nil {
		t.Fatalf("question state after switching back: awaiting=%v text=%q ch=%v", a.qAwaiting, a.qText, a.answerCh)
	}
	if a.status != i18n.T("en", "tui.question.answerHint") {
		t.Errorf("status after returning to waiting A = %q", a.status)
	}
	if got := transcriptText(a); !strings.Contains(got, "? Agent asks: Q: goA") {
		t.Errorf("question block lost after switching back:\n%s", got)
	}

	// Ответ завершает A; маркеры исчезают.
	a.ed.SetText("A-answer")
	a.submit()
	waitParallel(t, "A finished", a, func() bool { return !a.running && !a.isWaitingSession(sa.ID) })
	if got := transcriptText(a); !strings.Contains(got, "answer=A-answer") {
		t.Errorf("A final answer missing:\n%s", got)
	}
	if a.waitingSessionCount() != 0 {
		t.Errorf("waitingSessionCount after answer = %d", a.waitingSessionCount())
	}
	a.runCommand(Command{Name: "sessions"})
	d = openSelectDialog(t, a)
	if it := findItemByValue(d, sa.ID); strings.HasPrefix(it.Label, "? ") || strings.Contains(itemText(it), "waiting") {
		t.Errorf("finished A still marked waiting: %+v", it)
	}
	a.handleKey(kKind(term.KeyEsc))
}

// TestAskUserTwoWaitingSessions: два ожидающих вопроса -> «? 2 waiting»;
// ответ в активной уменьшает до «? 1 waiting»; вторую отвечаем после возврата.
func TestAskUserTwoWaitingSessions(t *testing.T) {
	llmFake := newAskLLM()
	a, sa, sb := newParallelPair(t, llmFake)
	a.ed.SetText("goA")
	a.submit()
	waitParallel(t, "A waiting", a, func() bool { return a.isWaitingSession(sa.ID) })

	a.useSession(sb.ID)
	a.ed.SetText("goB")
	a.submit()
	waitParallel(t, "B waiting", a, func() bool { return a.isWaitingSession(sb.ID) })
	if a.waitingSessionCount() != 2 || !a.isWaitingSession(sa.ID) || !a.isWaitingSession(sb.ID) {
		t.Fatalf("waiting state: count=%d A=%v B=%v", a.waitingSessionCount(), a.isWaitingSession(sa.ID), a.isWaitingSession(sb.ID))
	}
	footer := stripSGR(a.footerLine(newRenderer(a.th, a.lang, 180), 180))
	if !strings.Contains(footer, "● 2 running") || !strings.Contains(footer, "? 2 waiting") {
		t.Errorf("two waiting footer = %q", footer)
	}

	// Отвечаем активной B: счётчик ожидания уменьшается сразу.
	a.ed.SetText("ansB")
	a.submit()
	if a.waitingSessionCount() != 1 {
		t.Errorf("waitingSessionCount after answering B = %d, want 1", a.waitingSessionCount())
	}
	footer = stripSGR(a.footerLine(newRenderer(a.th, a.lang, 180), 180))
	if !strings.Contains(footer, "? 1 waiting") {
		t.Errorf("footer after answering B = %q", footer)
	}
	a.runCommand(Command{Name: "sessions"})
	d := openSelectDialog(t, a)
	if it := findItemByValue(d, sb.ID); strings.HasPrefix(it.Label, "? ") || strings.Contains(itemText(it), "waiting") {
		t.Errorf("answered B still waiting marker: %+v", it)
	}
	if it := findItemByValue(d, sa.ID); !strings.HasPrefix(it.Label, "? ") {
		t.Errorf("A waiting marker lost: %+v", it)
	}
	a.handleKey(kKind(term.KeyEsc))

	waitParallel(t, "B finished", a, func() bool { return !a.running && !a.isWaitingSession(sb.ID) })
	if a.waitingSessionCount() != 1 {
		t.Errorf("waitingSessionCount after B finished = %d, want 1", a.waitingSessionCount())
	}

	// Возвращаемся к A и отвечаем.
	a.useSession(sa.ID)
	if !a.qAwaiting || a.status != i18n.T("en", "tui.question.answerHint") {
		t.Fatalf("A state: awaiting=%v status=%q", a.qAwaiting, a.status)
	}
	a.ed.SetText("ansA")
	a.submit()
	waitParallel(t, "both finished", a, func() bool {
		return !a.running && !a.isWaitingSession(sa.ID) && !a.isWaitingSession(sb.ID)
	})
	if got := transcriptText(a); !strings.Contains(got, "answer=ansA") {
		t.Errorf("A final missing answer: %s", got)
	}
	msgsB, _ := a.rt.Storage.GetMessages(sb.ID)
	foundB := false
	for _, m := range msgsB {
		if m.Role == "assistant" && strings.Contains(m.Content, "answer=ansB") {
			foundB = true
		}
	}
	if !foundB {
		t.Errorf("B final missing answer in storage: %+v", msgsB)
	}
	footer = stripSGR(a.footerLine(newRenderer(a.th, a.lang, 180), 180))
	if strings.Contains(footer, "waiting") {
		t.Errorf("footer still has waiting badge: %q", footer)
	}
}

// TestAskUserCancelActiveKeepsBackground: Ctrl+C/Esc при ожидании ответа
// отменяют только активный ход; его вопрос очищен; фоновая ожидающая сессия
// продолжает ждать и отвечает после возврата.
func TestAskUserCancelActiveKeepsBackground(t *testing.T) {
	for _, tc := range []struct {
		name string
		key  term.Key
	}{
		{"ctrl+c", kKind(term.KeyCtrlC)},
		{"esc", kKind(term.KeyEsc)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			llmFake := newAskLLM()
			a, sa, sb := newParallelPair(t, llmFake)
			a.ed.SetText("goA")
			a.submit()
			waitParallel(t, "A waiting", a, func() bool { return a.isWaitingSession(sa.ID) })
			a.useSession(sb.ID)
			a.ed.SetText("goB")
			a.submit()
			waitParallel(t, "B waiting", a, func() bool { return a.isWaitingSession(sb.ID) })
			if a.waitingSessionCount() != 2 {
				t.Fatalf("waitingSessionCount = %d, want 2", a.waitingSessionCount())
			}

			a.handleKey(tc.key)
			waitParallel(t, "active B cancelled", a, func() bool {
				return !a.running && !a.isWaitingSession(sb.ID)
			})
			if a.qAwaiting || a.qText != "" || a.answerCh != nil {
				t.Errorf("active question state not cleared: awaiting=%v text=%q ch=%v", a.qAwaiting, a.qText, a.answerCh)
			}
			if !blocksContain(a.blocks, i18n.T("en", "tui.status.turnCancelled")) {
				t.Errorf("active B cancel block missing: %+v", a.blocks)
			}
			if a.status != "" {
				t.Errorf("active status after cancel = %q, want empty", a.status)
			}
			if a.waitingSessionCount() != 1 || !a.isWaitingSession(sa.ID) {
				t.Errorf("background A waiting state lost: count=%d waiting=%v", a.waitingSessionCount(), a.isWaitingSession(sa.ID))
			}
			footer := stripSGR(a.footerLine(newRenderer(a.th, a.lang, 180), 180))
			if !strings.Contains(footer, "? 1 waiting") {
				t.Errorf("footer after active cancel = %q", footer)
			}

			// Возврат к A: ждёт ответа, отвечаем и завершаем.
			a.useSession(sa.ID)
			if !a.qAwaiting || a.status != i18n.T("en", "tui.question.answerHint") {
				t.Fatalf("A state after return: awaiting=%v status=%q", a.qAwaiting, a.status)
			}
			a.ed.SetText("ansA")
			a.submit()
			waitParallel(t, "A finished", a, func() bool { return !a.running && !a.isWaitingSession(sa.ID) })
			if got := transcriptText(a); !strings.Contains(got, "answer=ansA") {
				t.Errorf("A final missing answer: %s", got)
			}
			ConsumeRestart()
		})
	}
}

// TestAskUserQuitWhileWaitingFullscreen: /quit во время активного хода (и
// ожидания ответа) busy; Ctrl+D завершает TUI без зависания, отменяя ход и
// callback ask_user.
func TestAskUserQuitWhileWaitingFullscreen(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	llmFake := newAskLLM()
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 120, 30, llmFake)
	feed(t, pw, "go\r")
	waitOutput(t, tr, "? Agent asks: Q: go", 5*time.Second)
	waitOutput(t, tr, "Waiting for your answer", 5*time.Second)
	feed(t, pw, "/quit\r")
	waitOutput(t, tr, "a turn is running", 3*time.Second)
	feed(t, pw, "\x04")
	waitExitTimeout(t, codeCh, errOut, 5*time.Second)
	if llmFake.callCount() != 1 {
		t.Errorf("LLM calls = %d, want 1 (no answer => no second call)", llmFake.callCount())
	}
}

// TestAskUserRussian: RU локализация блока вопроса, подсказки и маркеров.
func TestAskUserRussian(t *testing.T) {
	llmFake := newAskLLM()
	a, sa, _ := newParallelPair(t, llmFake)
	a.lang = "ru"
	a.tr = func(key string, args ...any) string { return i18n.T("ru", key, args...) }
	a.ed.SetText("привет")
	a.submit()
	waitParallel(t, "A waiting (ru)", a, func() bool { return a.isWaitingSession(sa.ID) })
	if a.status != i18n.T("ru", "tui.question.answerHint") {
		t.Errorf("RU status = %q", a.status)
	}
	if got := transcriptText(a); !strings.Contains(got, "? Агент спрашивает: Q: привет") {
		t.Errorf("RU question block missing:\n%s", got)
	}
	footer := stripSGR(a.footerLine(newRenderer(a.th, a.lang, 180), 180))
	if !strings.Contains(footer, "● 1 в работе") || !strings.Contains(footer, "? 1 в ожидании") {
		t.Errorf("RU footer badges = %q", footer)
	}
	a.runCommand(Command{Name: "sessions"})
	d := openSelectDialog(t, a)
	if it := findItemByValue(d, sa.ID); !strings.HasPrefix(it.Label, "? ") || !strings.Contains(itemText(it), "ждёт ответа") {
		t.Errorf("RU waiting picker item = %+v", it)
	}
	a.handleKey(kKind(term.KeyEsc))

	a.ed.SetText("да")
	a.submit()
	waitParallel(t, "A finished (ru)", a, func() bool { return !a.running && !a.isWaitingSession(sa.ID) })
	if got := transcriptText(a); !strings.Contains(got, "answer=да") {
		t.Errorf("RU final answer missing:\n%s", got)
	}
}

// TestAskUserLineModeNoInteractive: в line-режиме ask_user возвращает ошибку
// агенту (нет интерактивного пользователя), run завершается без зависания.
func TestAskUserLineModeNoInteractive(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	llmFake := newAskLLM()
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader("go\n/quit\n"), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return llmFake },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "no interactive user") {
		t.Errorf("line ask_user error not shown to LLM/final text:\n%s", out.String())
	}
	if llmFake.callCount() < 2 {
		t.Errorf("LLM calls = %d, want >=2 (tool error result -> final reply)", llmFake.callCount())
	}
}
