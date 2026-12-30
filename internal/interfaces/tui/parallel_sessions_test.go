package tui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ares/internal/agent"
	"ares/internal/config"
	"ares/internal/i18n"
	"ares/internal/llm"
	"ares/internal/storage"
	"ares/internal/term"
	"ares/internal/trial"
)

// gateLLM — fake с управляемыми «воротами» на каждый вызов Chat/ChatStream:
// вызов сообщает свой номер в started и ждёт закрытия gate (или отмены ctx).
type gateLLM struct {
	mu       sync.Mutex
	calls    int
	seen     [][]llm.Message
	gates    []chan struct{}
	fail     map[int]error
	started  chan int
	canceled int
}

func newGateLLM(n int) *gateLLM {
	g := &gateLLM{
		gates:   make([]chan struct{}, n),
		fail:    make(map[int]error),
		started: make(chan int, n+8),
	}
	for i := range g.gates {
		g.gates[i] = make(chan struct{})
	}
	return g
}

func (g *gateLLM) Chat(ctx context.Context, msgs []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	return g.call(ctx, msgs, nil)
}

func (g *gateLLM) ChatStream(ctx context.Context, msgs []llm.Message, _ llm.ChatOptions, onDelta func(llm.StreamDelta)) (*llm.ChatResponse, error) {
	return g.call(ctx, msgs, onDelta)
}

func (g *gateLLM) call(ctx context.Context, msgs []llm.Message, onDelta func(llm.StreamDelta)) (*llm.ChatResponse, error) {
	g.mu.Lock()
	g.calls++
	call := g.calls
	g.seen = append(g.seen, append([]llm.Message(nil), msgs...))
	var gate chan struct{}
	if call-1 < len(g.gates) {
		gate = g.gates[call-1]
	}
	failErr := g.fail[call]
	g.mu.Unlock()
	g.started <- call
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			g.mu.Lock()
			g.canceled++
			g.mu.Unlock()
			return nil, ctx.Err()
		}
	}
	if failErr != nil {
		return nil, failErr
	}
	if onDelta != nil {
		onDelta(llm.StreamDelta{Type: "text_delta", Text: fmt.Sprintf("stream-%d", call)})
	}
	return &llm.ChatResponse{
		Message:      llm.Message{Role: "assistant", Content: fmt.Sprintf("reply-%d", call)},
		FinishReason: "stop",
		Usage:        &llm.Usage{PromptTokens: 2, CompletionTokens: 2, TotalTokens: 4},
	}, nil
}

func (g *gateLLM) callCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.calls
}

func (g *gateLLM) canceledCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.canceled
}

func newParallelApp(t *testing.T, fake agent.LlmLike) (*fsApp, map[string]string) {
	t.Helper()
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	for _, k := range menuEnvKeys {
		t.Setenv(k, env[k])
	}
	a := newTestFSApp(t, root, ws, env, fake)
	a.lang = "en"
	a.tr = func(key string, args ...any) string { return i18n.T("en", key, args...) }
	a.queueMode = config.QueueModeQueue
	return a, env
}

func newParallelPair(t *testing.T, fake agent.LlmLike) (*fsApp, storage.Session, storage.Session) {
	t.Helper()
	a, _ := newParallelApp(t, fake)
	store := a.rt.Storage
	sa, err := store.CreateSession("A", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	sb, err := store.CreateSession("B", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &sa
	return a, sa, sb
}

// drainParallel обрабатывает готовые события/итоги (как drain главного цикла).
func drainParallel(t *testing.T, a *fsApp) {
	t.Helper()
	for {
		select {
		case sev := <-a.events:
			a.handleSessionEvent(sev)
		case qe := <-a.questions:
			a.drainAgentEvents()
			a.handleQuestion(qe)
		case sd := <-a.done:
			a.flushEvents()
			a.finishSessionTurn(sd)
		default:
			return
		}
	}
}

func waitParallel(t *testing.T, what string, a *fsApp, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		drainParallel(t, a)
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timeout: %s (running=%v count=%d)", what, a.running, a.runningSessionCount())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func waitStartedCall(t *testing.T, a *fsApp, g *gateLLM, want int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		drainParallel(t, a)
		select {
		case got := <-g.started:
			if got == want {
				return
			}
		default:
			if time.Now().After(deadline) {
				t.Fatalf("LLM call %d not started", want)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
}

func blocksContain(blocks []block, substr string) bool {
	for _, b := range blocks {
		if strings.Contains(b.text, substr) {
			return true
		}
		if b.kind == blockEvent && strings.Contains(b.ev.Message, substr) {
			return true
		}
	}
	return false
}

func blocksHaveKind(blocks []block, kind blockKind) bool {
	for _, b := range blocks {
		if b.kind == kind {
			return true
		}
	}
	return false
}

func msgTexts(msgs []llm.Message) []string {
	out := make([]string, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, m.Content)
	}
	return out
}

// TestParallelTwoSessionsConcurrent: A и B выполняются одновременно; смена
// сессии не ставит в очередь и не блокирует активную; фон не трогает активный
// экран/статус; usage и storage корректны.
func TestParallelTwoSessionsConcurrent(t *testing.T) {
	llmFake := newGateLLM(2)
	a, sa, sb := newParallelPair(t, llmFake)
	store := a.rt.Storage

	a.ed.SetText("alpha")
	a.submit()
	waitStartedCall(t, a, llmFake, 1)
	if !a.running || !a.isRunningSession(sa.ID) || a.runningSessionCount() != 1 {
		t.Fatalf("A must be running: running=%v count=%d", a.running, a.runningSessionCount())
	}
	if !blocksContain(a.blocks, "alpha") {
		t.Fatalf("active A blocks = %+v", a.blocks)
	}

	// Переключение на B: A продолжает в фоне, B активна и простаивает.
	a.useSession(sb.ID)
	if a.current == nil || a.current.ID != sb.ID {
		t.Fatalf("current = %+v, want B", a.current)
	}
	if a.running {
		t.Fatal("active B must be idle after switch")
	}
	if !a.isRunningSession(sa.ID) || a.runningSessionCount() != 1 {
		t.Fatalf("A must stay running in background: count=%d", a.runningSessionCount())
	}
	if blocksContain(a.blocks, "alpha") || blocksContain(a.blocks, "reply-1") {
		t.Fatalf("active B blocks polluted by A: %+v", a.blocks)
	}

	// /help работает при простаивающей активной сессии и фоновом ходе A.
	a.runCommand(Command{Name: "help"})
	if _, ok := a.dlg.(*infoDialog); !ok {
		t.Fatalf("help dialog = %T, want info dialog", a.dlg)
	}
	a.handleKey(kKind(term.KeyEsc))
	if a.dlg != nil {
		t.Fatalf("help dialog not closed: %T", a.dlg)
	}

	// B стартует сразу, без busy/очереди.
	a.ed.SetText("beta")
	a.submit()
	waitStartedCall(t, a, llmFake, 2)
	if !a.running || !a.isRunningSession(sb.ID) || a.runningSessionCount() != 2 {
		t.Fatalf("B must start while A runs: running=%v count=%d", a.running, a.runningSessionCount())
	}
	if len(a.pendingQueue) != 0 {
		t.Fatalf("B message queued instead of starting: %+v", a.pendingQueue)
	}
	if !blocksContain(a.blocks, "beta") || blocksContain(a.blocks, "alpha") {
		t.Fatalf("active B blocks = %+v", a.blocks)
	}

	// Завершаем A в фоне: активная B (статус и блоки) не меняется.
	statusBefore := a.status
	blocksBefore := append([]block(nil), a.blocks...)
	close(llmFake.gates[0])
	waitParallel(t, "A finished in background", a, func() bool { return !a.isRunningSession(sa.ID) })
	if !a.running || !a.isRunningSession(sb.ID) {
		t.Fatal("B must continue running after A finished in background")
	}
	if a.status != statusBefore {
		t.Errorf("background finish changed active status: %q -> %q", statusBefore, a.status)
	}
	if len(a.blocks) != len(blocksBefore) {
		t.Errorf("background finish changed active blocks: %d -> %d", len(blocksBefore), len(a.blocks))
	}
	rtA := a.runs[sa.ID]
	if rtA == nil {
		t.Fatal("finished background runtime must remain for viewing")
	}
	if !blocksContain(rtA.blocks, "reply-1") || !blocksHaveKind(rtA.blocks, blockUsage) {
		t.Errorf("A runtime blocks missing reply/usage: %+v", rtA.blocks)
	}
	if blocksContain(a.blocks, "reply-1") {
		t.Error("A reply leaked into active B blocks")
	}

	// Завершаем активную B.
	close(llmFake.gates[1])
	waitParallel(t, "B finished", a, func() bool { return !a.running && a.runningSessionCount() == 0 })
	if !blocksContain(a.blocks, "reply-2") || !blocksHaveKind(a.blocks, blockUsage) {
		t.Errorf("active B blocks after finish = %+v", a.blocks)
	}
	msgsA, _ := store.GetMessages(sa.ID)
	msgsB, _ := store.GetMessages(sb.ID)
	if got := strings.Join(msgTexts(msgsA), ","); got != "alpha,reply-1" {
		t.Errorf("A messages = %q", got)
	}
	if got := strings.Join(msgTexts(msgsB), ","); got != "beta,reply-2" {
		t.Errorf("B messages = %q", got)
	}

	// Переключение на завершённую фоновую A показывает финальный транскрипт с usage.
	a.useSession(sa.ID)
	if !blocksContain(a.blocks, "reply-1") || !blocksHaveKind(a.blocks, blockUsage) {
		t.Errorf("switching to finished A lost final transcript/usage: %+v", a.blocks)
	}
	// После ухода и возврата простаивающей сессии транскрипт грузится из storage.
	a.useSession(sb.ID)
	a.useSession(sa.ID)
	if !blocksContain(a.blocks, "reply-1") {
		t.Errorf("reloaded A transcript missing reply-1: %+v", a.blocks)
	}
	if blocksHaveKind(a.blocks, blockUsage) {
		t.Error("usage block should not survive idle runtime drop/reload")
	}
}

// TestParallelStreamingDeltasBackground: дельты фоновой A копятся в её runtime,
// не задевая активную B; возврат к A показывает накопленный поток и продолжает его.
func TestParallelStreamingDeltasBackground(t *testing.T) {
	llmFake := newGateLLM(1)
	a, sa, sb := newParallelPair(t, llmFake)
	a.ed.SetText("alpha")
	a.submit()
	waitStartedCall(t, a, llmFake, 1)

	a.useSession(sb.ID)
	delta := func(text string) agent.AgentEvent {
		return agent.AgentEvent{Type: agent.EventAssistantDelta, Role: agent.RoleOrchestrator, Text: text}
	}
	a.handleSessionEvent(sessionEvent{sid: sa.ID, ev: delta("Hel")})
	a.handleSessionEvent(sessionEvent{sid: sa.ID, ev: delta("lo")})
	if blocksContain(a.blocks, "Hello") {
		t.Fatal("background delta leaked into active B")
	}
	rtA := a.runs[sa.ID]
	if rtA == nil || rtA.streamIdx == 0 || !blocksContain(rtA.blocks, "Hello") {
		t.Fatalf("A runtime = %+v", rtA)
	}

	a.useSession(sa.ID)
	if a.current == nil || a.current.ID != sa.ID || !a.running {
		t.Fatalf("A active state: current=%+v running=%v", a.current, a.running)
	}
	if !blocksContain(a.blocks, "Hello") || a.streamIdx == 0 {
		t.Fatalf("switch to running A lost stream: blocks=%+v streamIdx=%d", a.blocks, a.streamIdx)
	}
	a.handleSessionEvent(sessionEvent{sid: sa.ID, ev: delta("!")})
	if !blocksContain(a.blocks, "Hello!") {
		t.Fatalf("active stream did not continue: %+v", a.blocks)
	}

	// Туда-обратно во время потока: транскрипт сохраняется.
	a.useSession(sb.ID)
	a.useSession(sa.ID)
	if !blocksContain(a.blocks, "Hello!") || a.streamIdx == 0 {
		t.Fatalf("stream lost after switching back and forth: %+v (idx=%d)", a.blocks, a.streamIdx)
	}

	close(llmFake.gates[0])
	waitParallel(t, "A finished", a, func() bool { return !a.running })
	if !blocksContain(a.blocks, "reply-1") {
		t.Errorf("final reply missing: %+v", a.blocks)
	}
	_ = sb
}

// TestParallelBadgeAndSessionsPickerMarkers: бейдж в шапке и маркер «●» в
// /sessions для выполняющихся сессий; исчезают после завершения (EN + RU).
func TestParallelBadgeAndSessionsPickerMarkers(t *testing.T) {
	llmFake := newGateLLM(2)
	a, sa, sb := newParallelPair(t, llmFake)
	a.ed.SetText("alpha")
	a.submit()
	waitStartedCall(t, a, llmFake, 1)

	footer := stripSGR(a.footerLine(newRenderer(a.th, a.lang, 120), 120))
	if !strings.Contains(footer, "● 1 running") {
		t.Errorf("EN footer badge missing: %q", footer)
	}
	if a.runningSessionCount() != 1 {
		t.Errorf("runningSessionCount = %d, want 1", a.runningSessionCount())
	}
	a.runCommand(Command{Name: "sessions"})
	d := openSelectDialog(t, a)
	if it := findItemByValue(d, sa.ID); !strings.HasPrefix(it.Label, "● ") || !strings.Contains(itemText(it), "running") {
		t.Errorf("running A picker item = %+v", it)
	}
	if it := findItemByValue(d, sb.ID); strings.HasPrefix(it.Label, "● ") || strings.Contains(itemText(it), "running") {
		t.Errorf("idle B picker item marked running: %+v", it)
	}
	a.handleKey(kKind(term.KeyEsc))

	// Переключение на B: маркер остаётся у фоновой A, бейдж показывает 1.
	a.useSession(sb.ID)
	footer = stripSGR(a.footerLine(newRenderer(a.th, a.lang, 120), 120))
	if !strings.Contains(footer, "● 1 running") {
		t.Errorf("footer badge after switch: %q", footer)
	}
	a.runCommand(Command{Name: "sessions"})
	d = openSelectDialog(t, a)
	if it := findItemByValue(d, sa.ID); !strings.HasPrefix(it.Label, "● ") {
		t.Errorf("background running A picker item = %+v", it)
	}
	if it := findItemByValue(d, sb.ID); strings.HasPrefix(it.Label, "● ") {
		t.Errorf("active idle B picker item marked: %+v", it)
	}
	a.handleKey(kKind(term.KeyEsc))

	close(llmFake.gates[0])
	waitParallel(t, "A finished", a, func() bool { return a.runningSessionCount() == 0 })
	footer = stripSGR(a.footerLine(newRenderer(a.th, a.lang, 120), 120))
	if strings.Contains(footer, "●") {
		t.Errorf("badge must disappear after finish: %q", footer)
	}
	a.runCommand(Command{Name: "sessions"})
	d = openSelectDialog(t, a)
	if it := findItemByValue(d, sa.ID); strings.HasPrefix(it.Label, "● ") || strings.Contains(itemText(it), "running") {
		t.Errorf("finished A still marked running: %+v", it)
	}
	a.handleKey(kKind(term.KeyEsc))

	// RU локализация бейджа и маркера.
	a.lang = "ru"
	a.tr = func(key string, args ...any) string { return i18n.T("ru", key, args...) }
	a.current = &sb
	a.ed.SetText("beta")
	a.submit()
	waitStartedCall(t, a, llmFake, 2)
	footer = stripSGR(a.footerLine(newRenderer(a.th, a.lang, 120), 120))
	if !strings.Contains(footer, "● 1 в работе") {
		t.Errorf("RU footer badge missing: %q", footer)
	}
	a.runCommand(Command{Name: "sessions"})
	d = openSelectDialog(t, a)
	if it := findItemByValue(d, sb.ID); !strings.HasPrefix(it.Label, "● ") || !strings.Contains(itemText(it), "выполняется") {
		t.Errorf("RU running picker item = %+v", it)
	}
	a.handleKey(kKind(term.KeyEsc))
	close(llmFake.gates[1])
	waitParallel(t, "B finished", a, func() bool { return a.runningSessionCount() == 0 })
}

func findItemByValue(d *selectDialog, value string) selectItem {
	for _, it := range d.items {
		if it.Value == value {
			return it
		}
	}
	return selectItem{}
}

// itemText — полный текст элемента списка (Label, Desc и строки Sub).
func itemText(it selectItem) string {
	parts := []string{it.Label}
	if it.Desc != "" {
		parts = append(parts, it.Desc)
	}
	parts = append(parts, it.Sub...)
	return strings.Join(parts, " ")
}

// TestParallelCancelActiveKeepsBackground: Ctrl+C/Esc отменяют только активную
// сессию; фоновая продолжает и завершается нормально.
func TestParallelCancelActiveKeepsBackground(t *testing.T) {
	for _, tc := range []struct {
		name string
		key  term.Key
	}{
		{"ctrl+c", kKind(term.KeyCtrlC)},
		{"esc", kKind(term.KeyEsc)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			llmFake := newGateLLM(2)
			a, sa, sb := newParallelPair(t, llmFake)
			a.ed.SetText("alpha")
			a.submit()
			waitStartedCall(t, a, llmFake, 1)
			a.useSession(sb.ID)
			a.ed.SetText("beta")
			a.submit()
			waitStartedCall(t, a, llmFake, 2)

			a.handleKey(tc.key)
			waitParallel(t, "active B cancelled", a, func() bool { return !a.running })
			if a.isRunningSession(sb.ID) {
				t.Error("active B still running after cancel")
			}
			if !a.isRunningSession(sa.ID) {
				t.Fatal("background A must continue after active cancel")
			}
			if !blocksContain(a.blocks, i18n.T("en", "tui.status.turnCancelled")) {
				t.Errorf("active B blocks missing cancel message: %+v", a.blocks)
			}
			rtA := a.runs[sa.ID]
			if rtA == nil || blocksContain(rtA.blocks, i18n.T("en", "tui.status.turnCancelled")) {
				t.Errorf("background A must not get active cancel message: %+v", rtA)
			}

			// A завершается обычным путём.
			close(llmFake.gates[0])
			waitParallel(t, "A finished", a, func() bool { return !a.isRunningSession(sa.ID) })
			msgsA, _ := a.rt.Storage.GetMessages(sa.ID)
			if got := strings.Join(msgTexts(msgsA), ","); got != "alpha,reply-1" {
				t.Errorf("A messages = %q", got)
			}
			msgsB, _ := a.rt.Storage.GetMessages(sb.ID)
			for _, m := range msgsB {
				if m.Content == "reply-2" {
					t.Errorf("cancelled B got reply: %+v", msgsB)
				}
			}
			ConsumeRestart()
		})
	}
}

// TestParallelCancelAllTurnsBackgroundMessage: отмена всех ходов (выход)
// помечает фоновую сессию сообщением отмены в её блоках, не задевая активную.
func TestParallelCancelAllTurnsBackgroundMessage(t *testing.T) {
	llmFake := newGateLLM(1)
	a, sa, sb := newParallelPair(t, llmFake)
	a.ed.SetText("alpha")
	a.submit()
	waitStartedCall(t, a, llmFake, 1)
	a.useSession(sb.ID)
	statusBefore := a.status
	blocksBefore := append([]block(nil), a.blocks...)

	a.cancelAllTurns()
	waitParallel(t, "background A cancelled", a, func() bool { return !a.isRunningSession(sa.ID) })
	if a.status != statusBefore {
		t.Errorf("cancelAllTurns changed active status: %q -> %q", statusBefore, a.status)
	}
	if len(a.blocks) != len(blocksBefore) {
		t.Errorf("cancelAllTurns changed active blocks: %d -> %d", len(blocksBefore), len(a.blocks))
	}
	rtA := a.runs[sa.ID]
	if rtA == nil || !blocksContain(rtA.blocks, i18n.T("en", "tui.status.turnCancelled")) {
		t.Errorf("background A blocks missing cancel message: %+v", rtA)
	}
	if llmFake.canceledCount() != 1 {
		t.Errorf("cancelled LLM calls = %d, want 1", llmFake.canceledCount())
	}
}

// TestParallelQueueDrainsInBackground: сообщение, поставленное в очередь A,
// после завершения первого хода A запускает второй ход в фоне (B активна и
// не затрагивается) и завершается.
func TestParallelQueueDrainsInBackground(t *testing.T) {
	llmFake := newGateLLM(2)
	a, sa, sb := newParallelPair(t, llmFake)
	a.ed.SetText("alpha")
	a.submit()
	waitStartedCall(t, a, llmFake, 1)

	a.ed.SetText("queued")
	a.submit()
	if len(a.pendingQueue) != 1 || a.pendingQueue[0] != "queued" {
		t.Fatalf("pendingQueue = %+v", a.pendingQueue)
	}
	if !blocksContain(a.blocks, "queued") {
		t.Fatalf("queued user block missing: %+v", a.blocks)
	}

	a.useSession(sb.ID)
	if len(a.pendingQueue) != 0 {
		t.Errorf("active B inherited A pending queue: %+v", a.pendingQueue)
	}
	rtA := a.runs[sa.ID]
	if rtA == nil || len(rtA.pending) != 1 || rtA.pending[0] != "queued" {
		t.Fatalf("A runtime pending = %+v", rtA)
	}
	blocksB := append([]block(nil), a.blocks...)
	statusB := a.status

	close(llmFake.gates[0])
	waitStartedCall(t, a, llmFake, 2)
	if !a.isRunningSession(sa.ID) || a.isRunningSession(sb.ID) {
		t.Fatalf("A second turn must run in background: A=%v B=%v", a.isRunningSession(sa.ID), a.isRunningSession(sb.ID))
	}
	if len(a.blocks) != len(blocksB) || a.status != statusB {
		t.Errorf("A queued turn touched active B: blocks %d->%d status %q->%q", len(blocksB), len(a.blocks), statusB, a.status)
	}

	close(llmFake.gates[1])
	waitParallel(t, "A queued turn finished", a, func() bool { return !a.isRunningSession(sa.ID) })
	if len(a.blocks) != len(blocksB) || a.status != statusB {
		t.Errorf("A background completion touched active B: blocks %d->%d status %q->%q", len(blocksB), len(a.blocks), statusB, a.status)
	}
	rtA = a.runs[sa.ID]
	if rtA == nil {
		t.Fatal("A runtime missing after queued turn")
	}
	for _, want := range []string{"alpha", "reply-1", "queued", "reply-2"} {
		if !blocksContain(rtA.blocks, want) {
			t.Errorf("A runtime blocks missing %q: %+v", want, rtA.blocks)
		}
	}
	if !blocksHaveKind(rtA.blocks, blockUsage) {
		t.Error("A runtime missing usage block")
	}
	msgsA, _ := a.rt.Storage.GetMessages(sa.ID)
	if got := strings.Join(msgTexts(msgsA), ","); got != "alpha,reply-1,queued,reply-2" {
		t.Errorf("A messages = %q", got)
	}
}

func waitStartedChannel(t *testing.T, g *gateLLM, want int) {
	t.Helper()
	select {
	case got := <-g.started:
		if got != want {
			t.Fatalf("LLM call = %d, want %d", got, want)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("LLM call %d not started", want)
	}
}

// TestParallelQuitCancelsAllFullscreen: /quit при активной простаивающей
// сессии и Ctrl+D при активном ходе отменяют все фоновые/активные ходы и выходят.
func TestParallelQuitCancelsAllFullscreen(t *testing.T) {
	t.Run("quit idle active", func(t *testing.T) {
		t.Setenv("ARES_LANG", "en")
		llmFake := newGateLLM(1)
		root, dataDir, ws, env := setupTUIEnv(t, "en")
		store := storage.New(dataDir)
		sb, err := store.CreateSession("B", "orchestrator_smart", "")
		if err != nil {
			t.Fatal(err)
		}
		tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 120, 30, llmFake)
		feed(t, pw, "alpha\r")
		waitStartedChannel(t, llmFake, 1)
		feed(t, pw, "/sessions "+sb.ID+"\r")
		waitOutput(t, tr, "Using session "+sb.ID, 3*time.Second)
		feed(t, pw, "/quit\r")
		waitExit(t, codeCh, errOut)
		waitUntil(t, "background LLM canceled on /quit", 3*time.Second, func() bool {
			return llmFake.canceledCount() == 1
		})
	})
	t.Run("ctrl+d active and background", func(t *testing.T) {
		t.Setenv("ARES_LANG", "en")
		llmFake := newGateLLM(2)
		root, dataDir, ws, env := setupTUIEnv(t, "en")
		store := storage.New(dataDir)
		sb, err := store.CreateSession("B", "orchestrator_smart", "")
		if err != nil {
			t.Fatal(err)
		}
		tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 120, 30, llmFake)
		feed(t, pw, "alpha\r")
		waitStartedChannel(t, llmFake, 1)
		feed(t, pw, "/sessions "+sb.ID+"\r")
		waitOutput(t, tr, "Using session "+sb.ID, 3*time.Second)
		feed(t, pw, "beta\r")
		waitStartedChannel(t, llmFake, 2)
		feed(t, pw, "\x04")
		waitExit(t, codeCh, errOut)
		waitUntil(t, "all LLM calls canceled on Ctrl+D", 3*time.Second, func() bool {
			return llmFake.canceledCount() == 2
		})
	})
}

// TestParallelSessionsPickerUseAndNewWhileRunning: выбор сессии в пикере
// (/sessions → Use) и /sessions new во время активного хода сохраняют ход в фоне.
func TestParallelSessionsPickerUseAndNewWhileRunning(t *testing.T) {
	llmFake := newGateLLM(1)
	a, sa, sb := newParallelPair(t, llmFake)
	a.ed.SetText("alpha")
	a.submit()
	waitStartedCall(t, a, llmFake, 1)

	// Пикер /sessions: выбрать B → Use.
	a.runCommand(Command{Name: "sessions"})
	d := openSelectDialog(t, a)
	if it := findItemByValue(d, sa.ID); !strings.HasPrefix(it.Label, "● ") {
		t.Errorf("running A picker item = %+v", it)
	}
	pickValue(t, a, sb.ID)
	pickValue(t, a, "use")
	if a.current == nil || a.current.ID != sb.ID {
		t.Fatalf("picker Use did not switch to B: %+v", a.current)
	}
	if a.running || !a.isRunningSession(sa.ID) {
		t.Fatalf("after picker Use: active running=%v A running=%v", a.running, a.isRunningSession(sa.ID))
	}

	// /sessions new (через подтверждение) при фоновой A: создаёт новую активную.
	a.runCommand(Command{Name: "sessions", Arg: "new"})
	if _, ok := a.dlg.(*confirmDialog); !ok {
		t.Fatalf("new session dialog = %T", a.dlg)
	}
	a.handleKey(kRune('y'))
	if a.current == nil || a.current.ID == sb.ID || a.current.ID == sa.ID {
		t.Fatalf("new session not created: %+v", a.current)
	}
	if a.running || !a.isRunningSession(sa.ID) {
		t.Fatalf("after /sessions new: active running=%v A running=%v", a.running, a.isRunningSession(sa.ID))
	}
	close(llmFake.gates[0])
	waitParallel(t, "background A finished", a, func() bool { return !a.isRunningSession(sa.ID) })
}

// TestParallelBackgroundErrorMessages: ошибки фоновой сессии (событием и
// реальным провалом LLM-хода) остаются в её runtime, не затрагивая активную.
func TestParallelBackgroundErrorMessages(t *testing.T) {
	llmFake := newGateLLM(1)
	llmFake.fail[1] = errors.New("bg llm boom")
	a, sa, sb := newParallelPair(t, llmFake)
	a.ed.SetText("alpha")
	a.submit()
	waitStartedCall(t, a, llmFake, 1)
	a.useSession(sb.ID)
	blocksB := append([]block(nil), a.blocks...)
	statusB := a.status

	a.handleSessionEvent(sessionEvent{sid: sa.ID, ev: agent.AgentEvent{
		Type: agent.EventError, Role: agent.RoleOrchestrator, Message: "bg event boom",
	}})
	rtA := a.runs[sa.ID]
	if rtA == nil || !blocksContain(rtA.blocks, "bg event boom") {
		t.Errorf("A runtime missing background error event: %+v", rtA)
	}
	if blocksContain(a.blocks, "bg event boom") || len(a.blocks) != len(blocksB) {
		t.Errorf("background error event leaked into active B: %+v", a.blocks)
	}

	// Реальный провал фонового хода (LLM вернул ошибку): done/events
	// маршрутизируются в runtime A, активная B не меняется.
	close(llmFake.gates[0])
	waitParallel(t, "background A failed", a, func() bool { return !a.isRunningSession(sa.ID) })
	rtA = a.runs[sa.ID]
	if rtA == nil || !blocksContain(rtA.blocks, "bg llm boom") {
		t.Errorf("A runtime missing real error block: %+v", rtA)
	}
	if blocksContain(a.blocks, "bg llm boom") || len(a.blocks) != len(blocksB) || a.status != statusB {
		t.Errorf("background error leaked into active B: blocks %d->%d status %q->%q", len(blocksB), len(a.blocks), statusB, a.status)
	}
	if a.running {
		t.Error("background error finish must not set active running")
	}
	// Не осталось необработанных событий/итогов от фонового хода.
	drainParallel(t, a)
	select {
	case sev := <-a.events:
		t.Fatalf("leftover event after background error: %+v", sev)
	case sd := <-a.done:
		t.Fatalf("leftover done after background error: %+v", sd)
	default:
	}
}

// TestParallelDeletedSessionWhileRunning: удаление сессии во время фонового
// хода с очередью не роняет TUI; ошибка PrepareRun остаётся в её runtime.
func TestParallelDeletedSessionWhileRunning(t *testing.T) {
	llmFake := newGateLLM(2)
	a, sa, sb := newParallelPair(t, llmFake)
	a.ed.SetText("alpha")
	a.submit()
	waitStartedCall(t, a, llmFake, 1)
	a.ed.SetText("queued")
	a.submit()
	a.useSession(sb.ID)
	if _, err := a.rt.Storage.DeleteSession(sa.ID); err != nil {
		t.Fatal(err)
	}
	blocksB := append([]block(nil), a.blocks...)

	close(llmFake.gates[0])
	waitParallel(t, "deleted A finished", a, func() bool { return !a.isRunningSession(sa.ID) })
	if len(a.blocks) != len(blocksB) {
		t.Errorf("deleted background session touched active B: %+v", a.blocks)
	}
	rtA := a.runs[sa.ID]
	if rtA == nil || !blocksHaveKind(rtA.blocks, blockError) {
		t.Errorf("deleted A runtime missing PrepareRun error block: %+v", rtA)
	}
	if llmFake.callCount() != 1 {
		t.Errorf("LLM calls = %d, want 1 (queued turn must fail PrepareRun)", llmFake.callCount())
	}
}

// TestParallelDeleteActiveSessionWhileRunning: удаление активной сессии во
// время хода отменяет её, сбрасывает на новую и не роняет приложение.
func TestParallelDeleteActiveSessionWhileRunning(t *testing.T) {
	llmFake := newGateLLM(1)
	a, sa, _ := newParallelPair(t, llmFake)
	a.ed.SetText("alpha")
	a.submit()
	waitStartedCall(t, a, llmFake, 1)

	a.deleteSession(sa.ID)
	if a.current == nil || a.current.ID == sa.ID {
		t.Fatalf("current after deleting running session = %+v", a.current)
	}
	if a.running {
		t.Error("new active session must be idle after deleting running one")
	}
	if a.isRunningSession(sa.ID) {
		t.Error("deleted session still marked running")
	}
	// Завершение отменённого хода удалённой сессии безопасно игнорируется.
	waitParallel(t, "cancelled deleted session done drained", a, func() bool {
		return llmFake.canceledCount() == 1
	})
	if a.running || a.anyRunning() {
		t.Errorf("state after drain: running=%v count=%d", a.running, a.runningSessionCount())
	}
}

// TestParallelSessionsWhileShellRunning: /sessions открывает пикер и
// переключает сессию во время !-shell (runQueue == nil); /help по-прежнему busy.
func TestParallelSessionsWhileShellRunning(t *testing.T) {
	a, sa, sb := newParallelPair(t, &fakeLLM{reply: "x"})
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	a.shellRunner = func(ctx context.Context, command, cwd string) (string, error) {
		select {
		case started <- struct{}{}:
		default:
		}
		select {
		case <-release:
			return "shell ok", nil
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	a.ed.SetText("!echo hi")
	a.submit()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("shell command not started")
	}
	if !a.running || a.runQueue != nil {
		t.Fatalf("shell state: running=%v runQueue=%v", a.running, a.runQueue)
	}

	// /help во время shell — busy, ввод остаётся в редакторе.
	a.ed.SetText("/help")
	a.submit()
	if a.status != i18n.T("en", "tui.fs.busy") {
		t.Errorf("/help status = %q, want busy", a.status)
	}
	if a.ed.Text() != "/help" || a.dlg != nil {
		t.Errorf("/help while shell: text=%q dlg=%T", a.ed.Text(), a.dlg)
	}

	// /sessions открывает пикер.
	a.ed.SetText("/sessions")
	a.submit()
	if _, ok := a.dlg.(*selectDialog); !ok {
		t.Fatalf("/sessions while shell: dlg=%T, want select dialog", a.dlg)
	}
	if !a.running || !a.isRunningSession(sa.ID) {
		t.Fatal("shell stopped after opening /sessions picker")
	}
	a.handleKey(kKind(term.KeyEsc))
	if a.dlg != nil {
		t.Fatalf("picker not closed: %T", a.dlg)
	}

	// /sessions <id> переключает на B, shell продолжается в фоне A.
	a.ed.SetText("/sessions " + sb.ID)
	a.submit()
	if a.current == nil || a.current.ID != sb.ID {
		t.Fatalf("current = %+v, want B", a.current)
	}
	if a.running || !a.isRunningSession(sa.ID) {
		t.Fatalf("after switch: active running=%v A running=%v", a.running, a.isRunningSession(sa.ID))
	}
	blocksB := append([]block(nil), a.blocks...)
	close(release)
	waitParallel(t, "shell finished in background", a, func() bool { return !a.isRunningSession(sa.ID) })
	rtA := a.runs[sa.ID]
	if rtA == nil || !blocksContain(rtA.blocks, "shell ok") {
		t.Errorf("A runtime missing shell result: %+v", rtA)
	}
	if len(a.blocks) != len(blocksB) {
		t.Errorf("shell result leaked into active B: %+v", a.blocks)
	}
	msgs, _ := a.rt.Storage.GetMessages(sa.ID)
	if len(msgs) != 1 || !strings.Contains(msgs[0].Content, "shell ok") {
		t.Errorf("A storage messages = %+v", msgs)
	}
}

// TestParallelCascadeDeleteStopsRuns: каскадное удаление родителя удаляет
// активную и фоновую дочерние сессии — их ходы отменяются, runtime убираются.
func TestParallelCascadeDeleteStopsRuns(t *testing.T) {
	llmFake := newGateLLM(2)
	a, _ := newParallelApp(t, llmFake)
	store := a.rt.Storage
	parent, err := store.CreateSession("P", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	childActive, err := store.CreateSession("C", "orchestrator_smart", parent.ID)
	if err != nil {
		t.Fatal(err)
	}
	childBg, err := store.CreateSession("D", "orchestrator_smart", parent.ID)
	if err != nil {
		t.Fatal(err)
	}
	a.current = &childBg
	a.ed.SetText("delta")
	a.submit()
	waitStartedCall(t, a, llmFake, 1)
	a.useSession(childActive.ID)
	a.ed.SetText("charlie")
	a.submit()
	waitStartedCall(t, a, llmFake, 2)
	if !a.running || !a.isRunningSession(childBg.ID) {
		t.Fatalf("precondition: active=%v bg=%v", a.running, a.isRunningSession(childBg.ID))
	}

	// Удаляем родителя — каскад убирает и C, и D.
	a.deleteSession(parent.ID)
	if a.current == nil || a.current.ID == childActive.ID || a.current.ID == childBg.ID {
		t.Fatalf("current after cascade delete = %+v", a.current)
	}
	if a.runs[childActive.ID] != nil || a.runs[childBg.ID] != nil {
		t.Errorf("runtime left for cascade-deleted sessions: %+v", a.runs)
	}
	if a.running || a.anyRunning() {
		t.Errorf("turns still running after cascade delete: running=%v count=%d", a.running, a.runningSessionCount())
	}
	waitParallel(t, "both cascade-deleted LLM calls canceled", a, func() bool {
		return llmFake.canceledCount() == 2
	})
	for _, id := range []string{parent.ID, childActive.ID, childBg.ID} {
		if found, _ := store.GetSession(id); found != nil {
			t.Errorf("session %s still exists after cascade delete", id)
		}
	}
	drainParallel(t, a)
	select {
	case sev := <-a.events:
		t.Fatalf("leftover event after cascade delete: %+v", sev)
	case sd := <-a.done:
		t.Fatalf("leftover done after cascade delete: %+v", sd)
	default:
	}
}

// TestParallelBackgroundAutoTitle: фоновая сессия с autoTitle получает
// название из первого сообщения в storage.
func TestParallelBackgroundAutoTitle(t *testing.T) {
	a, _ := newParallelApp(t, &fakeLLM{reply: "x"})
	created, err := createActiveSession(a.rt, a.lang)
	if err != nil {
		t.Fatal(err)
	}
	a.runs[created.ID] = &sessionRuntime{autoTitle: true}
	if !a.startBackgroundTurn(created.ID, "Make a background title", true, nil, nil) {
		t.Fatal("startBackgroundTurn failed")
	}
	waitParallel(t, "background auto-title turn finished", a, func() bool {
		return a.runs[created.ID] != nil && !a.runs[created.ID].running
	})
	found, err := a.rt.Storage.GetSession(created.ID)
	if err != nil || found == nil {
		t.Fatalf("GetSession: %v %+v", err, found)
	}
	if found.Title == i18n.T("en", "tui.session.defaultTitle") || !strings.Contains(found.Title, "Make a background title") {
		t.Errorf("background auto-title not applied: %q", found.Title)
	}
}

// TestParallelBackgroundFinishNoTrialOffer: завершение фонового хода не
// открывает trial-предложение о новой пробной сборке.
func TestParallelBackgroundFinishNoTrialOffer(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	a, _ := newParallelApp(t, &fakeLLM{reply: "x"})
	t0 := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	a.startedAt = t0
	stubTrialStatus(t, trial.Report{RunningFrom: "production", Phase: "built", State: trial.State{
		Version: "0.0.0.9", BuiltAt: t0.Add(time.Minute).Format(time.RFC3339),
	}})
	sa, err := a.rt.Storage.CreateSession("A", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	sb, err := a.rt.Storage.CreateSession("B", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &sb // A — фоновая, B — активная
	a.runs[sa.ID] = &sessionRuntime{running: true}
	a.finishSessionTurn(sessionDone{sid: sa.ID, res: turnResult{outcome: &agent.RunOutcome{}}})
	if a.dlg != nil {
		t.Fatalf("background finish opened dialog: %T", a.dlg)
	}
	if len(a.blocks) != 0 {
		t.Errorf("background finish touched active blocks: %+v", a.blocks)
	}
}

// TestParallelSwitchOperationsKeepBackgroundRun: /new, clone, fork, import и
// /evolution не останавливают фоновый ход и не теряют его результат.
func TestParallelSwitchOperationsKeepBackgroundRun(t *testing.T) {
	ops := []struct {
		name string
		// prep (необязательно) подготавливает активную простаивающую сессию,
		// пока A выполняется в фоне; возвращает её id как oldID.
		prep func(t *testing.T, a *fsApp) string
		run  func(t *testing.T, a *fsApp)
	}{
		{"new", nil, func(t *testing.T, a *fsApp) {
			a.resetSession()
		}},
		{"clone", nil, func(t *testing.T, a *fsApp) {
			a.cmdClone()
		}},
		{"fork", nil, func(t *testing.T, a *fsApp) {
			a.cmdFork()
			d := openSelectDialog(t, a)
			if len(d.items) == 0 {
				t.Fatal("fork dialog has no items")
			}
			val := d.items[0].Value
			pickValue(t, a, val)
		}},
		{"import", nil, func(t *testing.T, a *fsApp) {
			path := filepath.Join(t.TempDir(), "imp.jsonl")
			writeImportFile(t, path, "Imported", "orchestrator_smart", []llm.Message{{Role: "user", Content: "hi"}})
			a.cmdImport(path)
		}},
		{"evolution", func(t *testing.T, a *fsApp) string {
			// /evolution занят при активном ходе (busy), поэтому активна
			// простаивающая сессия, а A выполняется в фоне.
			active, err := a.rt.Storage.CreateSession("Active", "orchestrator_smart", "")
			if err != nil {
				t.Fatal(err)
			}
			a.useSession(active.ID)
			return active.ID
		}, func(t *testing.T, a *fsApp) {
			old := trialStatusFn
			trialStatusFn = func(string) trial.Report { return trial.Report{RunningFrom: "production", Phase: "none"} }
			t.Cleanup(func() {
				trialStatusFn = old
				ConsumeRestart()
			})
			a.runCommand(Command{Name: "evolution"})
		}},
	}
	for _, op := range ops {
		t.Run(op.name, func(t *testing.T) {
			llmFake := newGateLLM(1)
			a, sa, _ := newParallelPair(t, llmFake)
			// Сообщение в A, чтобы clone/fork могли сработать.
			if err := a.rt.Storage.AddMessage(sa.ID, llm.Message{Role: "user", Content: "seed"}); err != nil {
				t.Fatal(err)
			}
			a.ed.SetText("alpha")
			a.submit()
			waitStartedCall(t, a, llmFake, 1)

			oldID := a.current.ID
			if op.prep != nil {
				oldID = op.prep(t, a)
			}
			op.run(t, a)
			if a.current == nil {
				t.Fatal("current is nil after operation")
			}
			if a.current.ID == oldID {
				t.Fatalf("operation %s did not switch session", op.name)
			}
			if !a.isRunningSession(sa.ID) {
				t.Fatalf("%s stopped background A", op.name)
			}

			close(llmFake.gates[0])
			waitParallel(t, "background A finished", a, func() bool { return !a.isRunningSession(sa.ID) })
			rtA := a.runs[sa.ID]
			if rtA == nil || !blocksContain(rtA.blocks, "reply-1") {
				t.Errorf("%s: A runtime after finish = %+v", op.name, rtA)
			}
			msgs, _ := a.rt.Storage.GetMessages(sa.ID)
			if got := strings.Join(msgTexts(msgs), ","); !strings.HasSuffix(got, "reply-1") {
				t.Errorf("%s: A storage messages = %q", op.name, got)
			}
		})
	}
}
