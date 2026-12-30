package tui

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	"ares/internal/agent"
	"ares/internal/app"
	"ares/internal/llm"
	"ares/internal/security"
	"ares/internal/storage"
	"ares/internal/tools"
)

// sessionEvent — событие агента с id сессии, к которой оно относится.
type sessionEvent struct {
	sid string
	ev  agent.AgentEvent
}

// sessionDone — итог асинхронного хода/операции с id сессии.
type sessionDone struct {
	sid string
	res turnResult
}

// activeSubagent — работающий субагент/агент текущего хода (для статусной строки
// над футером): ключ — id дочерней сессии, роль и краткое описание задачи.
type activeSubagent struct {
	ID          string
	Role        string
	Description string
}

// sessionRuntime — живое состояние фоновой (не активной) сессии: накопленные
// блоки транскрипта, запущенный ход/операция, очередь сообщений.
type sessionRuntime struct {
	blocks    []block
	streamIdx int
	running   bool
	cancel    context.CancelFunc
	cancelled bool
	queue     *agent.MessageQueue
	pending   []string
	autoTitle bool
	subagents []activeSubagent

	// Вопрос ask_user, ожидающий ответа пользователя (один на ход).
	qAwaiting     bool
	qText         string
	qOptions      []tools.AskUserOption
	qDlgDismissed bool
	answerCh      chan string
}

// runState — указатели на поля хода активной сессии (fsApp) или фонового runtime.
type runState struct {
	blocks        *[]block
	streamIdx     *int
	running       *bool
	cancel        *context.CancelFunc
	cancelled     *bool
	queue         **agent.MessageQueue
	pending       *[]string
	subagents     *[]activeSubagent
	qAwaiting     *bool
	qText         *string
	qOptions      *[]tools.AskUserOption
	qDlgDismissed *bool
	answerCh      *chan string
}

func (rt *sessionRuntime) state() runState {
	return runState{
		blocks:        &rt.blocks,
		streamIdx:     &rt.streamIdx,
		running:       &rt.running,
		cancel:        &rt.cancel,
		cancelled:     &rt.cancelled,
		queue:         &rt.queue,
		pending:       &rt.pending,
		subagents:     &rt.subagents,
		qAwaiting:     &rt.qAwaiting,
		qText:         &rt.qText,
		qOptions:      &rt.qOptions,
		qDlgDismissed: &rt.qDlgDismissed,
		answerCh:      &rt.answerCh,
	}
}

func (a *fsApp) activeRunState() runState {
	return runState{
		blocks:        &a.blocks,
		streamIdx:     &a.streamIdx,
		running:       &a.running,
		cancel:        &a.cancel,
		cancelled:     &a.cancelled,
		queue:         &a.runQueue,
		pending:       &a.pendingQueue,
		subagents:     &a.subagents,
		qAwaiting:     &a.qAwaiting,
		qText:         &a.qText,
		qOptions:      &a.qOptions,
		qDlgDismissed: &a.qDlgDismissed,
		answerCh:      &a.answerCh,
	}
}

func (a *fsApp) ensureRuns() {
	if a.runs == nil {
		a.runs = make(map[string]*sessionRuntime)
	}
}

// runtimeFor возвращает (создавая при необходимости) фоновый runtime сессии.
func (a *fsApp) runtimeFor(sid string) *sessionRuntime {
	a.ensureRuns()
	if rt := a.runs[sid]; rt != nil {
		return rt
	}
	rt := &sessionRuntime{}
	a.runs[sid] = rt
	return rt
}

// isRunningSession сообщает, выполняется ли ход/операция в сессии id
// (включая активную сессию).
func (a *fsApp) isRunningSession(id string) bool {
	if id == "" {
		return false
	}
	if id == a.sessionID() {
		return a.running
	}
	if rt := a.runs[id]; rt != nil {
		return rt.running
	}
	return false
}

// runningSessionCount — число сессий с выполняющимся ходом/операцией.
func (a *fsApp) runningSessionCount() int {
	n := 0
	if a.running {
		n++
	}
	for _, rt := range a.runs {
		if rt.running {
			n++
		}
	}
	return n
}

// anyRunning — идёт ли ход/операция хотя бы в одной сессии.
func (a *fsApp) anyRunning() bool {
	return a.runningSessionCount() > 0
}

// isWaitingSession сообщает, ждёт ли сессия id ответа пользователя (ask_user).
func (a *fsApp) isWaitingSession(id string) bool {
	if id == "" {
		return false
	}
	if id == a.sessionID() {
		return a.qAwaiting
	}
	if rt := a.runs[id]; rt != nil {
		return rt.qAwaiting
	}
	return false
}

// waitingSessionCount — число сессий, ожидающих ответа пользователя.
func (a *fsApp) waitingSessionCount() int {
	n := 0
	if a.qAwaiting {
		n++
	}
	for _, rt := range a.runs {
		if rt.qAwaiting {
			n++
		}
	}
	return n
}

// questionText возвращает текст вопроса, ожидающего ответа в сессии id.
func (a *fsApp) questionText(id string) string {
	if id == "" {
		return ""
	}
	if id == a.sessionID() {
		return a.qText
	}
	if rt := a.runs[id]; rt != nil {
		return rt.qText
	}
	return ""
}

// sessionActivityKind — вид активности сессии для отображения: ""|"running"|"waiting".
// Локальное состояние приоритетнее sidecar-метки (локальное ожидание > локальный
// ход > метка из файла, в т.ч. от другого процесса).
func (a *fsApp) sessionActivityKind(id string) string {
	if id == "" {
		return ""
	}
	if a.isWaitingSession(id) {
		return storage.ActivityWaiting
	}
	if a.isRunningSession(id) {
		return storage.ActivityRunning
	}
	if a.rt != nil && a.rt.Storage != nil {
		if kind, _, ok := a.rt.Storage.SessionActivity(id); ok {
			return kind
		}
	}
	return ""
}

// activityPollInterval — как часто в простое опрашиваются sidecar-метки
// активности других процессов (чтобы чужие ходы были видны без нажатий).
const activityPollInterval = time.Second

// refreshExternalActivity обновляет кэш меток активности других процессов (не
// чаще activityPollInterval, force — сразу) и сообщает, изменился ли он.
// Не входят: метки текущего pid (активность своего процесса уже отражена
// локальными runtime; метки своего pid вне TUI — субагенты), локально активные
// сессии (running/waiting — уже учтены локальными счётчиками) и не-primary
// сессии (субагенты другого процесса). Открытая, но простаивающая сессия
// (активная или оставшаяся в runs с running=false) с живой чужой меткой входит.
func (a *fsApp) refreshExternalActivity(force bool) bool {
	if a.rt == nil || a.rt.Storage == nil {
		return false
	}
	now := time.Now()
	if a.activityInit && !force && now.Sub(a.activityAt) < activityPollInterval {
		return false
	}
	a.activityAt = now
	a.activityInit = true
	own := os.Getpid()
	all := a.rt.Storage.ListSessionActivity()
	next := make(map[string]storage.ActivityInfo, len(all))
	for id, info := range all {
		if info.PID == own || a.isRunningSession(id) || a.isWaitingSession(id) {
			continue
		}
		// В бейджи попадают только primary-capable сессии (как в списках/переключателе).
		if a.rt.Roles == nil {
			continue
		}
		sess, err := a.rt.Storage.GetSession(id)
		if err != nil || sess == nil || !a.rt.Roles.IsPrimaryRole(sess.Role) {
			continue
		}
		next[id] = info
	}
	changed := len(next) != len(a.activityExt)
	if !changed {
		for id, info := range next {
			if a.activityExt[id] != info {
				changed = true
				break
			}
		}
	}
	a.activityExt = next
	return changed
}

// externalActivityCount — число внешних (других процессов) сессий с данным видом активности.
func (a *fsApp) externalActivityCount(kind string) int {
	n := 0
	for _, info := range a.activityExt {
		if info.Kind == kind {
			n++
		}
	}
	return n
}

// foreignBusyPID сообщает pid другого процесса, который сейчас выполняет ход
// в сессии id (живая метка активности с чужим pid); протухшие метки не считаются.
func (a *fsApp) foreignBusyPID(id string) (int, bool) {
	if id == "" || a.rt == nil || a.rt.Storage == nil {
		return 0, false
	}
	_, pid, ok := a.rt.Storage.SessionActivity(id)
	if !ok || pid <= 0 || pid == os.Getpid() {
		return 0, false
	}
	return pid, true
}

// blockIfForeignBusy блокирует запуск хода в активной сессии, которую сейчас
// выполняет другой процесс: показывает статус с pid и оставляет ввод в редакторе.
func (a *fsApp) blockIfForeignBusy() bool {
	if pid, busy := a.foreignBusyPID(a.sessionID()); busy {
		a.status = a.tr("tui.sessions.busyOtherProcess", pid)
		return true
	}
	return false
}

// markSessionActivity выставляет sidecar-метку активности своей сессии
// (best-effort): "waiting" при ожидании ответа ask_user, "running" после ответа.
func (a *fsApp) markSessionActivity(sid, kind string) {
	if sid == "" || a.rt == nil || a.rt.Storage == nil {
		return
	}
	_ = a.rt.Storage.SetSessionActivity(sid, kind)
}

// sessionPickItem — карточка списка /sessions с маркером ожидания/выполнения
// (локальное состояние или живая метка другого процесса); пояснение-слово
// добавляется в конец последней строки карточки.
func (a *fsApp) sessionPickItem(s storage.Session) selectItem {
	it := sessionItem(a.rt.Storage, s)
	switch a.sessionActivityKind(s.ID) {
	case storage.ActivityWaiting:
		// Ожидание ответа важнее «выполняется»: маркер «?».
		it.Label = a.tr("tui.sessions.waitingLabel", it.Label)
		it = appendItemLine(it, a.tr("tui.sessions.waitingDesc"))
	case storage.ActivityRunning:
		it.Label = a.tr("tui.sessions.runningLabel", it.Label)
		it = appendItemLine(it, a.tr("tui.sessions.runningDesc"))
	}
	return it
}

// detachActiveRun сохраняет живое состояние активной сессии в runs (если идёт
// ход или есть очередь) и сбрасывает активные поля хода перед переключением.
func (a *fsApp) detachActiveRun() {
	sid := a.sessionID()
	if a.running || a.runQueue != nil || len(a.pendingQueue) > 0 {
		a.ensureRuns()
		a.runs[sid] = &sessionRuntime{
			blocks:        a.blocks,
			streamIdx:     a.streamIdx,
			running:       a.running,
			cancel:        a.cancel,
			cancelled:     a.cancelled,
			queue:         a.runQueue,
			pending:       a.pendingQueue,
			autoTitle:     a.autoTitle,
			subagents:     a.subagents,
			qAwaiting:     a.qAwaiting,
			qText:         a.qText,
			qOptions:      a.qOptions,
			qDlgDismissed: a.qDlgDismissed,
			answerCh:      a.answerCh,
		}
	} else if sid != "" {
		delete(a.runs, sid)
	}
	a.running = false
	a.cancel = nil
	a.cancelled = false
	a.runQueue = nil
	a.pendingQueue = nil
	a.streamIdx = 0
	a.subagents = nil
	a.qAwaiting = false
	a.qText = ""
	a.qOptions = nil
	a.qDlgDismissed = false
	a.answerCh = nil
}

// attachSessionState загружает в активное представление живое состояние
// фоновой сессии (если есть) или перестраивает транскрипт из хранилища.
func (a *fsApp) attachSessionState(sid string) {
	if rt := a.runs[sid]; rt != nil {
		delete(a.runs, sid)
		a.clearTranscript()
		a.blocks = rt.blocks
		a.streamIdx = rt.streamIdx
		a.running = rt.running
		a.cancel = rt.cancel
		a.cancelled = rt.cancelled
		a.runQueue = rt.queue
		a.pendingQueue = rt.pending
		a.autoTitle = rt.autoTitle
		a.subagents = rt.subagents
		a.qAwaiting = rt.qAwaiting
		a.qText = rt.qText
		a.qOptions = rt.qOptions
		a.qDlgDismissed = rt.qDlgDismissed
		a.answerCh = rt.answerCh
		if a.qAwaiting {
			a.status = a.tr("tui.question.answerHint")
		}
		a.scr.Invalidate()
		a.maybeOpenQuestionDialog()
		return
	}
	a.running = false
	a.cancel = nil
	a.cancelled = false
	a.runQueue = nil
	a.pendingQueue = nil
	a.streamIdx = 0
	a.subagents = nil
	a.qAwaiting = false
	a.qText = ""
	a.qOptions = nil
	a.qDlgDismissed = false
	a.answerCh = nil
	a.loadSessionTranscript(sid)
}

// switchToSession переключает активное представление на существующую сессию,
// сохраняя фоновые ходы предыдущей и не останавливая их.
func (a *fsApp) switchToSession(found *storage.Session, autoTitle bool) {
	if found == nil {
		return
	}
	// Переключение на другую сессию сбрасывает открытый поиск по транскрипту.
	a.resetSearch()
	a.detachActiveRun()
	a.current = found
	a.autoTitle = autoTitle
	a.attachSessionState(found.ID)
	a.refreshContextStats()
}

// handleSessionEvent маршрутизирует событие активной сессии в её представление,
// фоновой — в её runtime (без влияния на активный экран/статус).
func (a *fsApp) handleSessionEvent(sev sessionEvent) {
	if sev.sid == a.sessionID() {
		idx := a.applyAgentEvent(&a.blocks, &a.streamIdx, a.cancelled, sev.ev)
		a.subagents = trackSubagentEvent(a.subagents, sev.ev)
		if idx >= 0 {
			a.invalidateFrom(idx)
		}
		// Usage пишется до EventAssistantText/EventToolResult/EventDone — обновляем
		// строку контекста по этим событиям (не на каждом тике спиннера/дельте).
		if sev.ev.Type != agent.EventAssistantDelta {
			a.refreshContextStats()
		}
		return
	}
	rt := a.runs[sev.sid]
	if rt == nil {
		return
	}
	a.applyAgentEvent(&rt.blocks, &rt.streamIdx, rt.cancelled, sev.ev)
	rt.subagents = trackSubagentEvent(rt.subagents, sev.ev)
}

// trackSubagentEvent обновляет список работающих субагентов по событиям
// subagent_start/subagent_end (ключ — id дочерней сессии; без id — роль+описание).
func trackSubagentEvent(list []activeSubagent, ev agent.AgentEvent) []activeSubagent {
	key := ev.SessionID
	if key == "" {
		key = string(ev.Agent) + "|" + ev.Description
	}
	switch ev.Type {
	case agent.EventSubagentStart:
		for i := range list {
			if list[i].ID == key {
				list[i].Role = string(ev.Agent)
				list[i].Description = ev.Description
				return list
			}
		}
		return append(list, activeSubagent{ID: key, Role: string(ev.Agent), Description: ev.Description})
	case agent.EventSubagentEnd:
		kept := list[:0]
		for _, sa := range list {
			if sa.ID != key {
				kept = append(kept, sa)
			}
		}
		if len(kept) == 0 {
			return nil
		}
		return kept
	}
	return list
}

// handleEvent — обёртка для тестов/старых вызовов: событие активной сессии.
func (a *fsApp) handleEvent(ev agent.AgentEvent) {
	a.handleSessionEvent(sessionEvent{sid: a.sessionID(), ev: ev})
}

// applyAgentEvent применяет событие агента к срезу блоков сессии; возвращает
// индекс изменённого потокового блока (-1 — не требуется сброс кэша строк).
func (a *fsApp) applyAgentEvent(blocks *[]block, streamIdx *int, cancelled bool, ev agent.AgentEvent) int {
	inv := -1
	if ev.Type != agent.EventAssistantDelta && ev.Type != agent.EventAssistantText {
		// Потоковый блок не должен «залипать» до следующего шага LLM.
		*streamIdx = 0
	}
	switch ev.Type {
	case agent.EventAssistantDelta:
		if *streamIdx == 0 {
			*blocks = append(*blocks, block{kind: blockAssistant, role: ev.Role})
			*streamIdx = len(*blocks)
		}
		idx := *streamIdx - 1
		(*blocks)[idx].text += ev.Text
		inv = idx
	case agent.EventAssistantText:
		if *streamIdx != 0 {
			// Финал заменяет накопленные дельты (там уже отредактированные секреты).
			idx := *streamIdx - 1
			(*blocks)[idx].role = ev.Role
			(*blocks)[idx].text = ev.Text
			*streamIdx = 0
			return idx
		}
		*blocks = append(*blocks, block{kind: blockAssistant, role: ev.Role, text: ev.Text})
	case agent.EventToolStart:
		// Полные аргументы (без усечения) и роль: усечение — только на этапе отрисовки,
		// чтобы Ctrl+O мог показать подробности без потери данных.
		*blocks = append(*blocks, block{kind: blockToolStart, role: ev.Role, name: ev.Name, args: jsonArgs(ev.Arguments)})
	case agent.EventToolResult:
		// Полный результат (уже замаскирован security.Redact в loop.go) + роль.
		*blocks = append(*blocks, block{kind: blockToolResult, role: ev.Role, name: ev.Name, text: ev.Result})
	case agent.EventFileDiff:
		// Эфемерный UI-блок diff (в Storage/историю модели не пишется).
		*blocks = append(*blocks, block{kind: blockDiff, role: ev.Role, name: ev.Name, text: ev.Result})
	case agent.EventError:
		// Ошибку отменённого хода не показываем: вместо неё — сообщение об отмене.
		if cancelled && isCancelMessage(ev.Message) {
			return inv
		}
		*blocks = append(*blocks, block{kind: blockEvent, ev: ev})
	default:
		*blocks = append(*blocks, block{kind: blockEvent, ev: ev})
	}
	return inv
}

// hasUserBlockIn сообщает, есть ли в срезе блоков блок пользователя с этим текстом.
func hasUserBlockIn(blocks []block, text string) bool {
	for i := len(blocks) - 1; i >= 0; i-- {
		if blocks[i].kind == blockUser && blocks[i].text == text {
			return true
		}
	}
	return false
}

// appendErrorBlock добавляет блок ошибки в срез блоков (активной или фоновой сессии).
func (a *fsApp) appendErrorBlock(blocks *[]block, err error) {
	*blocks = append(*blocks, block{kind: blockError, text: a.tr("tui.error", security.MaskURLs(security.Redact(err.Error())))})
}

// launchAgentTurn запускает горутину хода агента для сессии sid; состояние хода
// выставляется через st (поля активной сессии или фонового runtime).
func (a *fsApp) launchAgentTurn(sid string, prep *app.Prepared, runRole agent.RoleName, images []llm.Image, st runState) error {
	sawErr := false
	emit := func(ev agent.AgentEvent) {
		if ev.Type == agent.EventError && (ev.Role == "" || ev.Role == runRole) {
			sawErr = true
		}
		select {
		case a.events <- sessionEvent{sid: sid, ev: ev}:
		case <-a.quitCh:
		}
	}
	system, err := a.rt.NewAgentSystem(emit)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	*st.cancel = cancel
	*st.running = true
	*st.cancelled = false
	answerCh := make(chan string, 1)
	*st.answerCh = answerCh
	*st.qAwaiting = false
	*st.qText = ""
	queue := agent.NewMessageQueue()
	*st.queue = queue
	input := prep.Input
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		outcome, runErr := system.Run(ctx, runRole, input, agent.RunOptions{
			SessionID:     sid,
			Queue:         queue,
			Images:        images,
			AskUser:       a.makeAskUser(sid, answerCh),
			AskPermission: a.makeAskPermission(sid),
		})
		res := turnResult{outcome: outcome, err: runErr, sawErr: sawErr}
		select {
		case a.done <- sessionDone{sid: sid, res: res}:
		case <-a.quitCh:
		}
	}()
	return nil
}

// startBackgroundTurn запускает очередной/фоновый ход сессии sid, не делая её
// активной: события и итог идут в runtime этой сессии.
func (a *fsApp) startBackgroundTurn(sid, text string, showUser bool, images []llm.Image, imageNames []string) bool {
	rt := a.runtimeFor(sid)
	rt.subagents = nil
	if showUser {
		display := text
		for _, name := range imageNames {
			display += "\n" + a.tr("tui.image.block", name)
		}
		rt.blocks = append(rt.blocks, block{kind: blockUser, text: display})
	}
	hadTask := false
	if found, err := a.rt.Storage.GetSession(sid); err == nil && found != nil {
		hadTask = strings.TrimSpace(found.TaskID) != ""
	}
	prep, err := a.rt.PrepareRun(sid, text, "manual", "", "", nil)
	if err != nil {
		a.appendErrorBlock(&rt.blocks, err)
		return false
	}
	if rt.autoTitle {
		if !hadTask && prep.Task != nil {
			if title := strings.TrimSpace(prep.Task.Title); title != "" {
				if renameErr := a.rt.Storage.RenameSession(sid, title); renameErr != nil {
					a.appendErrorBlock(&rt.blocks, renameErr)
				}
			}
		}
		rt.autoTitle = false
	}
	runRole := agent.RoleName(a.rt.Primary)
	if prep.Session != nil && prep.Session.Role != "" {
		runRole = agent.RoleName(prep.Session.Role)
	}
	if err := a.launchAgentTurn(sid, prep, runRole, images, rt.state()); err != nil {
		a.appendErrorBlock(&rt.blocks, err)
		return false
	}
	return true
}

// finishSessionTurn завершает ход/операцию сессии: активную — в её
// представлении/статусе, фоновую — только в её runtime (активный экран,
// статус и trial-предложение не затрагиваются).
func (a *fsApp) finishSessionTurn(sd sessionDone) {
	sid := sd.sid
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
	res := sd.res
	if *st.cancel != nil {
		(*st.cancel)()
		*st.cancel = nil
	}
	*st.running = false
	*st.streamIdx = 0
	*st.subagents = nil
	queue := *st.queue
	*st.queue = nil
	cancelled := *st.cancelled
	// Вопрос ask_user завершённого/отменённого хода больше не ждёт ответа.
	*st.qAwaiting = false
	*st.qText = ""
	*st.qOptions = nil
	*st.qDlgDismissed = false
	*st.answerCh = nil
	a.rejectSessionPermissions(sid)
	if res.shell != nil {
		a.finishShellFor(sid, active, st, res.shell)
	} else if res.update != nil {
		a.finishUpdateFor(active, cancelled, st, res.update)
	} else if res.branchSwitch != nil {
		a.finishBranchSwitchFor(active, cancelled, st, res.branchSwitch)
	} else if res.compact != nil {
		*st.blocks = append(*st.blocks, block{kind: blockPlain, text: a.tr("tui.compact.done",
			res.compact.TokensBefore, res.compact.TokensAfter,
			res.compact.KeptMessages, res.compact.RemovedMessages)})
	} else {
		switch {
		case cancelled && (res.err == nil || errors.Is(res.err, context.Canceled)):
			// Отмена по Esc/Ctrl+C — штатная ситуация, а не ошибка.
			*st.blocks = append(*st.blocks, block{kind: blockPlain, text: a.tr("tui.status.turnCancelled")})
		case res.err != nil && !res.sawErr:
			a.appendErrorBlock(st.blocks, res.err)
		}
	}
	if res.outcome != nil && sid != "" {
		if stats, err := a.rt.Storage.UsageStats(sid); err == nil {
			if summary := FormatUsageSummary(stats, a.lang); summary != "" {
				*st.blocks = append(*st.blocks, block{kind: blockUsage, text: summary})
			}
		}
	}
	if active && a.status != "" && (a.status == a.tr("tui.status.turnCancelled") ||
		a.status == a.tr("tui.fs.busy") || a.status == a.tr("tui.question.answerHint")) {
		// статус отмены уже показан в транскрипте; «идёт ход»/ожидание ответа после завершения не нужны
		a.status = ""
	}
	// Сообщения, не успевшие попасть в завершившийся ход, не теряются: они становятся
	// следующими ходами этой сессии. Блоки пользователя для них уже показаны
	// (добавляем только недостающие).
	if queue != nil {
		leftover := make([]string, 0, len(*st.pending))
		for _, msg := range queue.Drain() {
			if strings.TrimSpace(msg) == "" {
				continue
			}
			if !hasUserBlockIn(*st.blocks, msg) {
				*st.blocks = append(*st.blocks, block{kind: blockUser, text: msg})
			}
			leftover = append(leftover, msg)
		}
		if len(leftover) > 0 {
			*st.pending = append(leftover, (*st.pending)...)
		}
	}
	// Запускаем очередь сессии по одному: если очередной ход не стартовал (ошибка
	// уже показана в блоках сессии), пробуем следующий — каждый шаг снимает элемент.
	for !a.quit && len(*st.pending) > 0 {
		// Активную сессию выполняет другой процесс — ход не запускаем: сообщение
		// остаётся в очереди (не теряется), в транскрипт пишется явный блок с pid.
		// Фоновую занятую сессию ждём так же, без блока и статуса (её экран не активен).
		if active {
			if pid, busy := a.foreignBusyPID(a.sessionID()); busy {
				msg := a.tr("tui.sessions.busyOtherProcess", pid)
				*st.blocks = append(*st.blocks, block{kind: blockError, text: msg})
				a.status = msg
				break
			}
		} else if _, busy := a.foreignBusyPID(sid); busy {
			break
		}
		next := (*st.pending)[0]
		*st.pending = (*st.pending)[1:]
		if active {
			if len(*st.pending) > 0 {
				a.status = a.tr("tui.queue.queued", len(*st.pending))
			} else {
				a.status = ""
			}
		}
		started := false
		if active {
			started = a.startTurnWith(next, false, nil, nil)
		} else {
			started = a.startBackgroundTurn(sid, next, false, nil, nil)
		}
		if started {
			break
		}
	}
	if active {
		a.maybeOfferTrialRestart()
		a.refreshContextStats()
	} else if !cancelled {
		// Фоновая сессия завершилась (успех или ошибка) — сигнал сразу, не через кадр;
		// отмену по Ctrl+C/удалению сессии не озвучиваем.
		a.notifyBell()
	}
}

// finishTurn — обёртка для тестов/старых вызовов: завершение хода активной сессии.
func (a *fsApp) finishTurn(res turnResult) {
	a.finishSessionTurn(sessionDone{sid: a.sessionID(), res: res})
}

// purgeDeletedRuns отменяет и удаляет фоновые runtime сессий, которых больше
// нет в хранилище (например, после каскадного удаления).
func (a *fsApp) purgeDeletedRuns() {
	for id, rt := range a.runs {
		found, err := a.rt.Storage.GetSession(id)
		if err != nil || found != nil {
			continue
		}
		if rt.running && rt.cancel != nil {
			rt.cancelled = true
			rt.cancel()
		}
		delete(a.runs, id)
	}
}

// dropActiveRunForDeleted отменяет активный ход удалённой сессии и сбрасывает
// поля активного хода, чтобы detachActiveRun не сохранил её runtime в runs.
func (a *fsApp) dropActiveRunForDeleted() {
	if a.running && a.cancel != nil {
		a.cancelled = true
		a.cancel()
	}
	a.running = false
	a.cancel = nil
	a.cancelled = false
	a.runQueue = nil
	a.pendingQueue = nil
	a.subagents = nil
	a.qAwaiting = false
	a.qText = ""
	a.qOptions = nil
	a.qDlgDismissed = false
	a.answerCh = nil
}

// clearOwnActivity снимает свои sidecar-метки активности отслеживаемых сессий
// (например, при выходе из TUI, не дожидаясь отмены горутин ходов).
func (a *fsApp) clearOwnActivity() {
	if a.rt == nil || a.rt.Storage == nil {
		return
	}
	if sid := a.sessionID(); sid != "" {
		_ = a.rt.Storage.ClearOwnSessionActivity(sid)
	}
	for sid := range a.runs {
		if sid != "" {
			_ = a.rt.Storage.ClearOwnSessionActivity(sid)
		}
	}
}

// cancelAllTurns отменяет ходы/операции всех сессий (выход из TUI).
func (a *fsApp) cancelAllTurns() {
	a.clearOwnActivity()
	if a.running {
		a.cancelled = true
		if a.cancel != nil {
			a.cancel()
		}
	}
	a.qAwaiting = false
	a.qText = ""
	a.qOptions = nil
	a.qDlgDismissed = false
	a.answerCh = nil
	a.subagents = nil
	for _, rt := range a.runs {
		if rt.running {
			rt.cancelled = true
			if rt.cancel != nil {
				rt.cancel()
			}
		}
		rt.subagents = nil
		rt.qAwaiting = false
		rt.qText = ""
		rt.qOptions = nil
		rt.qDlgDismissed = false
		rt.answerCh = nil
	}
}
