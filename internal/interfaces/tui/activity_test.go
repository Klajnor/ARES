package tui

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"ares/internal/i18n"
	"ares/internal/storage"
)

// foreignLivePID запускает вспомогательный живой процесс и возвращает его pid
// (для тестов «чужого» процесса: pid != os.Getpid() и processAlive(pid) == true).
func foreignLivePID(t *testing.T) int {
	t.Helper()
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd", "/c", "ping", "-n", "60", "127.0.0.1")
	} else {
		cmd = exec.Command("sleep", "60")
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("не удалось запустить вспомогательный процесс: %v", err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	})
	return cmd.Process.Pid
}

func writeActivitySidecar(t *testing.T, env map[string]string, id string, raw map[string]any) {
	t.Helper()
	path := filepath.Join(env["ARES_DATA_DIR"], "sessions", id+".activity.json")
	data, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeForeignActivity(t *testing.T, env map[string]string, id string, pid int, kind string) {
	t.Helper()
	writeActivitySidecar(t, env, id, map[string]any{
		"pid":        pid,
		"kind":       kind,
		"updated_at": time.Now().UTC().Format(time.RFC3339Nano),
	})
}

func TestSessionActivityExternalVisibilityAndOrdering(t *testing.T) {
	a, env := newParallelApp(t, &fakeLLM{reply: "x"})
	store := a.rt.Storage
	sWait := switcherSession(t, store, "ext-wait", "2026-01-01T00:00:01Z")
	sRun := switcherSession(t, store, "ext-run", "2026-01-01T00:00:02Z")
	sIdle := switcherSession(t, store, "idle-new", "2026-01-01T00:00:09Z")
	a.current = &sIdle
	pid := foreignLivePID(t)
	writeForeignActivity(t, env, sWait.ID, pid, storage.ActivityWaiting)
	writeForeignActivity(t, env, sRun.ID, pid, storage.ActivityRunning)

	// Локальные хелперы не меняют семантику: внешние метки не считаются локальными.
	if a.isWaitingSession(sWait.ID) || a.isRunningSession(sRun.ID) {
		t.Fatalf("внешние метки не должны считаться локальными")
	}
	if a.runningSessionCount() != 0 || a.waitingSessionCount() != 0 || a.anyRunning() {
		t.Fatalf("локальные счётчики изменились: run=%d wait=%d any=%v", a.runningSessionCount(), a.waitingSessionCount(), a.anyRunning())
	}

	if got := a.sessionActivityKind(sWait.ID); got != storage.ActivityWaiting {
		t.Errorf("sessionActivityKind(wait) = %q", got)
	}
	if got := a.sessionActivityKind(sRun.ID); got != storage.ActivityRunning {
		t.Errorf("sessionActivityKind(run) = %q", got)
	}
	if got := a.sessionActivityKind(sIdle.ID); got != "" {
		t.Errorf("sessionActivityKind(idle) = %q", got)
	}

	// Маркеры пикера.
	if it := a.sessionPickItem(sWait); !strings.HasPrefix(it.Label, "? ") || !strings.Contains(itemText(it), "waiting for answer") {
		t.Errorf("pick item wait = %+v", it)
	}
	if it := a.sessionPickItem(sRun); !strings.HasPrefix(it.Label, "● ") || !strings.Contains(itemText(it), "running") {
		t.Errorf("pick item run = %+v", it)
	}
	if it := a.sessionPickItem(sIdle); strings.HasPrefix(it.Label, "? ") || strings.HasPrefix(it.Label, "● ") {
		t.Errorf("pick item idle = %+v", it)
	}

	// Порядок: waiting → running → остальные, затем UpdatedAt desc.
	order := a.orderSessionsForPicker([]storage.Session{sIdle, sRun, sWait})
	if len(order) != 3 || order[0].ID != sWait.ID || order[1].ID != sRun.ID || order[2].ID != sIdle.ID {
		t.Fatalf("order = %v", []string{order[0].ID, order[1].ID, order[2].ID})
	}

	// Переключатель Alt+S (scope all) видит те же маркеры и порядок.
	title, items, err := a.switcherData(sessionSwitcherScope{all: true})
	if err != nil {
		t.Fatal(err)
	}
	if title == "" || len(items) != 3 {
		t.Fatalf("switcherData = %q, %d items", title, len(items))
	}
	if items[0].Value != sWait.ID || items[1].Value != sRun.ID || items[2].Value != sIdle.ID {
		t.Fatalf("switcher order = %v", itemValues(items))
	}
	if !strings.HasPrefix(items[0].Label, "? ") || !strings.HasPrefix(items[1].Label, "● ") {
		t.Errorf("switcher markers = %+v", items)
	}

	// Подсказки <id> у /sessions используют тот же порядок и маркеры.
	args := a.argCandidates("sessions", "e")
	if len(args) != 3 || args[0].Value != sWait.ID || args[1].Value != sRun.ID {
		t.Fatalf("argCandidates = %+v", args)
	}
	if !strings.HasPrefix(args[0].Label, "? ") || !strings.HasPrefix(args[1].Label, "● ") {
		t.Errorf("argCandidates markers = %+v", args)
	}

	// Локальное состояние приоритетнее внешнего: локальное ожидание важнее внешнего running.
	a.runs[sRun.ID] = &sessionRuntime{running: true, qAwaiting: true}
	if got := a.sessionActivityKind(sRun.ID); got != storage.ActivityWaiting {
		t.Errorf("local waiting must win: %q", got)
	}
	delete(a.runs, sRun.ID)

	// Бейджи футера: локальные + внешние без дублей.
	a.refreshExternalActivity(true)
	a.running = false
	line := stripSGR(a.footerLine(newRenderer(a.th, a.lang, 200), 200))
	if !strings.Contains(line, "● 1 running") || !strings.Contains(line, "? 1 waiting") {
		t.Fatalf("footer badges = %q", line)
	}
	// Локальная сессия, совпадающая с внешней меткой, не задваивается.
	a.runs[sRun.ID] = &sessionRuntime{running: true}
	a.refreshExternalActivity(true)
	line = stripSGR(a.footerLine(newRenderer(a.th, a.lang, 200), 200))
	if !strings.Contains(line, "● 1 running") || strings.Contains(line, "● 2 running") {
		t.Fatalf("footer badges с локальной сессией = %q", line)
	}
	delete(a.runs, sRun.ID)

	// Собственный pid в sidecar (не отслеживаемый локально) не считается внешним.
	writeForeignActivity(t, env, sRun.ID, os.Getpid(), storage.ActivityRunning)
	// Метка протухла — не считается и удаляется.
	writeActivitySidecar(t, env, sWait.ID, map[string]any{
		"pid":        pid,
		"kind":       storage.ActivityWaiting,
		"updated_at": time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano),
	})
	if changed := a.refreshExternalActivity(true); !changed {
		t.Errorf("refreshExternalActivity должен заметить исчезновение внешних меток")
	}
	if a.externalActivityCount(storage.ActivityRunning) != 0 || a.externalActivityCount(storage.ActivityWaiting) != 0 {
		t.Fatalf("внешние метки: run=%d wait=%d, want 0/0", a.externalActivityCount(storage.ActivityRunning), a.externalActivityCount(storage.ActivityWaiting))
	}
	line = stripSGR(a.footerLine(newRenderer(a.th, a.lang, 200), 200))
	if strings.Contains(line, "● ") || strings.Contains(line, "waiting") {
		t.Fatalf("бейджи не должны показываться: %q", line)
	}
}

func TestSubmitBlockedByForeignProcess(t *testing.T) {
	fake := &fakeLLM{reply: "reply"}
	a, env := newParallelApp(t, fake)
	store := a.rt.Storage
	sess := switcherSession(t, store, "busy", "2026-01-01T00:00:00Z")
	a.current = &sess
	pid := foreignLivePID(t)
	writeForeignActivity(t, env, sess.ID, pid, storage.ActivityRunning)

	a.ed.SetText("important text")
	a.submit()
	if a.running {
		t.Fatal("ход не должен запускаться в чужой занятой сессии")
	}
	wantStatus := i18n.T("en", "tui.sessions.busyOtherProcess", pid)
	if a.status != wantStatus {
		t.Fatalf("status = %q, want %q", a.status, wantStatus)
	}
	if a.ed.Text() != "important text" {
		t.Fatalf("текст в редакторе потерян: %q", a.ed.Text())
	}
	if fake.calls != 0 {
		t.Fatalf("LLM вызван вопреки чужой метке: %d", fake.calls)
	}

	// Протухшая внешняя метка не блокирует.
	writeActivitySidecar(t, env, sess.ID, map[string]any{
		"pid":        pid,
		"kind":       storage.ActivityRunning,
		"updated_at": time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano),
	})
	a.ed.SetText("go")
	a.submit()
	if !a.running {
		t.Fatalf("протухшая метка не должна блокировать (status=%q)", a.status)
	}
	if a.ed.Text() != "" {
		t.Fatalf("редактор должен очиститься после запуска: %q", a.ed.Text())
	}
	// Дожидаемся завершения хода: AgentSystem снимает метку, редактор не затронут.
	sd := awaitTurnDone(t, a)
	a.finishTurn(sd)
	if kind, _, ok := store.SessionActivity(sess.ID); ok {
		t.Fatalf("после завершения метка осталась: %q", kind)
	}

	// Собственный pid не блокирует (это не «другой процесс»).
	writeForeignActivity(t, env, sess.ID, os.Getpid(), storage.ActivityRunning)
	a.ed.SetText("own")
	a.submit()
	if !a.running {
		t.Fatalf("своя метка не должна блокировать (status=%q)", a.status)
	}
	sd = awaitTurnDone(t, a)
	a.finishTurn(sd)
}

func TestExternalActivityCountsActiveAndIdleRuns(t *testing.T) {
	a, env := newParallelApp(t, &fakeLLM{reply: "x"})
	store := a.rt.Storage
	sActive := switcherSession(t, store, "active-idle", "2026-01-01T00:00:03Z")
	sRunIdle := switcherSession(t, store, "runs-idle", "2026-01-01T00:00:02Z")
	// Сессия-субагент (не primary) и сиротская метка без сессии в бейджи не входят.
	sSub, err := store.CreateSession("sub", "worker", "")
	if err != nil {
		t.Fatal(err)
	}
	pid := foreignLivePID(t)
	a.current = &sActive
	a.runs[sRunIdle.ID] = &sessionRuntime{running: false}
	writeForeignActivity(t, env, sActive.ID, pid, storage.ActivityWaiting)
	writeForeignActivity(t, env, sRunIdle.ID, pid, storage.ActivityRunning)
	writeForeignActivity(t, env, sSub.ID, pid, storage.ActivityRunning)
	writeForeignActivity(t, env, "ghost-orphan", pid, storage.ActivityRunning)

	if changed := a.refreshExternalActivity(true); !changed {
		t.Fatal("refreshExternalActivity должен вернуть true при появлении внешних меток")
	}
	if len(a.activityExt) != 2 || a.activityExt[sActive.ID].Kind != storage.ActivityWaiting || a.activityExt[sRunIdle.ID].Kind != storage.ActivityRunning {
		t.Fatalf("activityExt = %+v", a.activityExt)
	}
	if _, ok := a.activityExt[sSub.ID]; ok {
		t.Errorf("субагентская сессия попала во внешние метки")
	}
	line := stripSGR(a.footerLine(newRenderer(a.th, a.lang, 200), 200))
	if !strings.Contains(line, "● 1 running") || !strings.Contains(line, "? 1 waiting") {
		t.Fatalf("footer badges = %q, want ● 1 running и ? 1 waiting", line)
	}
}

func TestFinishTurnQueueBlockedByForeignProcess(t *testing.T) {
	fake := &fakeLLM{reply: "x"}
	a, env := newParallelApp(t, fake)
	store := a.rt.Storage
	sess := switcherSession(t, store, "queued", "2026-01-01T00:00:00Z")
	a.current = &sess
	pid := foreignLivePID(t)
	writeForeignActivity(t, env, sess.ID, pid, storage.ActivityRunning)
	a.blocks = append(a.blocks, block{kind: blockUser, text: "queued msg"})
	a.pendingQueue = []string{"queued msg"}

	a.finishSessionTurn(sessionDone{sid: sess.ID, res: turnResult{}})
	if a.running {
		t.Fatal("ход из очереди не должен запускаться в чужой занятой сессии")
	}
	if len(a.pendingQueue) != 1 || a.pendingQueue[0] != "queued msg" {
		t.Fatalf("сообщение из очереди потеряно: %v", a.pendingQueue)
	}
	want := i18n.T("en", "tui.sessions.busyOtherProcess", pid)
	found := false
	for _, b := range a.blocks {
		if b.kind == blockError && b.text == want {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("в транскрипте нет блока ошибки с pid: %+v", a.blocks)
	}
	if a.status != want {
		t.Fatalf("status = %q, want %q", a.status, want)
	}
	if fake.calls != 0 {
		t.Fatalf("LLM вызван вопреки чужой метке: %d", fake.calls)
	}
}

func TestQuestionUpdatesActivityMarker(t *testing.T) {
	a, _ := newParallelApp(t, &fakeLLM{reply: "x"})
	store := a.rt.Storage
	sess := switcherSession(t, store, "ask", "2026-01-01T00:00:00Z")
	a.current = &sess
	a.running = true
	ch := make(chan string, 1)
	a.answerCh = ch
	a.handleQuestion(questionEvent{sid: sess.ID, question: "Q?", answer: ch})
	if kind, pid, ok := store.SessionActivity(sess.ID); !ok || kind != storage.ActivityWaiting || pid != os.Getpid() {
		t.Fatalf("после вопроса метка = %q, %d, %v; want waiting", kind, pid, ok)
	}
	a.answerActiveQuestion("answer", false)
	if kind, _, ok := store.SessionActivity(sess.ID); !ok || kind != storage.ActivityRunning {
		t.Fatalf("после ответа метка = %q, %v; want running", kind, ok)
	}
	// Сброс вопроса (без отмены хода) возвращает "running", пока ход идёт.
	a.answerCh = ch
	a.handleQuestion(questionEvent{sid: sess.ID, question: "Q2?", answer: ch})
	a.clearActiveQuestion()
	if kind, _, ok := store.SessionActivity(sess.ID); !ok || kind != storage.ActivityRunning {
		t.Fatalf("после сброса вопроса метка = %q, %v; want running", kind, ok)
	}
	a.running = false
	a.answerCh = nil
	if err := store.ClearSessionActivity(sess.ID); err != nil {
		t.Fatal(err)
	}
}

// TestCancelTurnDoesNotOverwriteActivityMarker: отмена хода не перезаписывает
// sidecar-метку в running (иначе она жила бы до TTL после снятия агентом).
func TestCancelTurnDoesNotOverwriteActivityMarker(t *testing.T) {
	a, _ := newParallelApp(t, &fakeLLM{reply: "x"})
	store := a.rt.Storage
	sess := switcherSession(t, store, "cancel-act", "2026-01-01T00:00:00Z")
	a.current = &sess
	a.running = true
	ch := make(chan string, 1)
	a.answerCh = ch
	a.handleQuestion(questionEvent{sid: sess.ID, question: "Q?", answer: ch})
	if kind, _, ok := store.SessionActivity(sess.ID); !ok || kind != storage.ActivityWaiting {
		t.Fatalf("после вопроса метка = %q, %v; want waiting", kind, ok)
	}
	cancelled := 0
	a.cancel = func() { cancelled++ }
	a.cancelTurn()
	if cancelled != 1 || !a.cancelled || a.qAwaiting {
		t.Fatalf("cancelTurn: cancelled=%d a.cancelled=%v qAwaiting=%v", cancelled, a.cancelled, a.qAwaiting)
	}
	if kind, _, ok := store.SessionActivity(sess.ID); !ok || kind != storage.ActivityWaiting {
		t.Fatalf("отмена перезаписала метку: kind=%q ok=%v, want waiting", kind, ok)
	}
	if err := store.ClearSessionActivity(sess.ID); err != nil {
		t.Fatal(err)
	}
}

// TestFinishTurnBackgroundQueueBlockedByForeignProcess: очередь фоновой сессии,
// занятой другим процессом, не запускается и не теряется (как у активной).
func TestFinishTurnBackgroundQueueBlockedByForeignProcess(t *testing.T) {
	fake := &fakeLLM{reply: "x"}
	a, env := newParallelApp(t, fake)
	store := a.rt.Storage
	active := switcherSession(t, store, "active", "2026-01-01T00:00:00Z")
	a.current = &active
	bg := switcherSession(t, store, "bg", "2026-01-01T00:00:01Z")
	rt := a.runtimeFor(bg.ID)
	rt.blocks = append(rt.blocks, block{kind: blockUser, text: "queued msg"})
	rt.pending = []string{"queued msg"}
	pid := foreignLivePID(t)
	writeForeignActivity(t, env, bg.ID, pid, storage.ActivityRunning)

	a.finishSessionTurn(sessionDone{sid: bg.ID, res: turnResult{}})
	if rt.running {
		t.Fatal("фоновый ход из очереди не должен запускаться в чужой занятой сессии")
	}
	if len(rt.pending) != 1 || rt.pending[0] != "queued msg" {
		t.Fatalf("сообщение из очереди потеряно: %v", rt.pending)
	}
	if fake.calls != 0 {
		t.Fatalf("LLM вызван вопреки чужой метке: %d", fake.calls)
	}
}
