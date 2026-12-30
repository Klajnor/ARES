package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"ares/internal/agent"
	"ares/internal/app"
	"ares/internal/buildinfo"
	"ares/internal/config"
	"ares/internal/fsutil"
	"ares/internal/i18n"
	"ares/internal/knowledge"
	"ares/internal/llm"
	"ares/internal/prompttpl"
	"ares/internal/providers"
	"ares/internal/security"
	"ares/internal/sessionimport"
	"ares/internal/settings"
	"ares/internal/storage"
	"ares/internal/term"
	"ares/internal/tools"
	"ares/internal/updater"
)

// keyMsg — событие ввода: клавиша или конец потока.
type keyMsg struct {
	key term.Key
	err error
}

// turnResult — итог хода агента.
type turnResult struct {
	outcome      *agent.RunOutcome
	compact      *agent.CompactionResult
	branchSwitch *branchSwitchResult
	shell        *shellResult
	update       *updateResult
	err          error
	sawErr       bool
}

// updateResult — итог асинхронного обновления в полноэкранном TUI.
type updateResult struct {
	latest string
	err    error
}

// shellResult — итог асинхронной !команды в полноэкранном TUI.
type shellResult struct {
	command string
	text    string
	failed  bool
}

// branchSwitchResult — итог асинхронного переключения ветки (/tree).
type branchSwitchResult struct {
	sessionID string
	summary   string
	err       error
}

// fsApp — полноэкранное TUI-приложение в стиле pi.
// Кадр собирается слоями: шапка / транскрипт (viewport) / попап подсказок /
// редактор / строка контекста (опционально) / футер; модальный диалог (этап 2b)
// рисуется поверх готового кадра (см. overlayDialog) и захватывает всё
// клавиатурное управление.
type fsApp struct {
	rt     *app.Runtime
	term   Terminal
	th     *Theme
	lang   string
	errOut io.Writer
	tr     func(key string, args ...any) string

	scr *Screen
	ed  *Editor
	sg  *Suggest

	templates []prompttpl.Template

	blocks    []block
	lines     []string
	linesOff  []int // начальная строка каждого отрисованного блока в lines
	linesW    int
	linesN    int
	linesInit bool

	streamIdx    int  // 1-based индекс потокового блока ассистента; 0 — нет
	verboseTools bool // Ctrl+O: подробный вывод инструментов (полные аргументы/результаты)

	// Поиск по транскрипту (Ctrl+F, см. search.go).
	searchMode    bool   // строка поиска активна (фокус клавиатуры на ней)
	searchQuery   string // текущий запрос поиска
	searchMatches []int  // индексы строк transcriptLines с совпадением
	searchIdx     int    // индекс текущего совпадения в searchMatches

	dlg     Dialog             // открытый модальный диалог (nil — обычный режим)
	dlgDone func(DialogResult) // обработчик результата закрытого диалога
	dlgRect dialogRect         // прямоугольник диалога на экране (для мыши)

	// Контекстная справка по клавишам (F1 / Alt+7, см. help.go): при открытии
	// поверх диалога запоминает его и возвращает при закрытии.
	helpOpen     bool
	helpPrevDlg  Dialog
	helpPrevDone func(DialogResult)

	// Кэш размера терминала: на Unix term.Size — это fork+exec stty, а кадр
	// рисуется на каждое нажатие и на каждый тик спиннера (см. sizePollInterval).
	sizeW, sizeH int
	sizeAt       time.Time
	sizeInit     bool

	// Кэш меток активности других процессов (sidecar-файлы сессий): опрос не
	// чаще activityPollInterval (см. refreshExternalActivity).
	activityAt   time.Time
	activityInit bool
	activityExt  map[string]storage.ActivityInfo

	lastIdleEsc time.Time        // время последнего одиночного Esc в простое (для двойного Esc)
	nowFn       func() time.Time // часы; nil — time.Now (подменяются в тестах)

	startedAt          time.Time          // время запуска TUI (предложение новой пробной сборки)
	lastOfferedBuiltAt string             // BuiltAt уже предложенной пробной сборки
	trialPrompted      bool               // стартовый выбор пробной сборки уже проверен
	trialBusy          bool               // фоновый trial.Accept выполняется (UI не блокируется)
	trialAcceptCh      chan error         // результат фонового trial.Accept
	trialCancel        context.CancelFunc // отмена ctx фонового trial.Accept (выход/завершение)
	// Фоновая проба подключения провайдера (меню «Провайдеры»): канал с буфером 1,
	// seq-инвалидация отменённых/устаревших результатов; поля трогает только главная горутина.
	providerProbeCh     chan providerProbeOutcome
	providerProbeCancel context.CancelFunc
	providerProbeSeq    uint64
	// connectProbe — активная проба потока Connect (Providers → Connect): при успехе
	// сохраняет ключ/настройки, при ошибке не пишет ничего; nil — обычная проба.
	connectProbe *connectProbeRequest
	// fallbackAgent — агент, выбранный в экране /settings → Fallback (к нему применяются
	// действия fallback, в т.ч. в Providers → Models); "" — primary-агент.
	fallbackAgent string
	// Фоновое обновление каталога моделей провайдера (Providers → Models → Refresh):
	// канал с буфером 1; поля трогает только главная горутина.
	providerModelsRefreshCh     chan providerModelsRefreshOutcome
	providerModelsRefreshCancel context.CancelFunc
	// Фоновая синхронизация хранилища знаний (/settings → Knowledge sync):
	// канал с буфером 1; поля трогает только главная горутина.
	knowledgeSyncCh     chan knowledgeSyncOutcome
	knowledgeSyncCancel context.CancelFunc

	current   *storage.Session
	autoTitle bool // сессия создана автоматически и ещё не названа (первое сообщение задаст имя)
	status    string

	// Последние отправленные OSC-состояния терминала (заголовок окна, прогресс в табе).
	titleShown    string
	progressShown bool

	// Кэш статистики занятого контекста активной сессии (последняя usage-запись
	// сессии из персистентного usage-файла): обновляется по событиям хода, не на кадр.
	ctxSID    string
	ctxUsed   int
	ctxCache  int
	ctxWindow int // окно контекста модели; 0 — неизвестно/пересчитать в refreshContextStats
	// Кэш providerRef для шапки: headerLine рисуется на каждый кадр, поэтому
	// models.json читается один раз на пару api|baseURL.
	provRefKey string
	provRefVal string
	// Кэш эффективной модели выбранного агента сессии для шапки/меню (ключ session|role|leaf).
	effModelKey  string
	effModelRef  string
	effModelName string
	effModelSet  bool
	scroll       int
	bodyH        int
	running      bool
	cancel       context.CancelFunc
	cancelled    bool
	spin         int
	quit         bool
	// subagents — работающие субагенты текущего хода активной сессии
	// (статусная строка над футером, см. subagentsStatusText).
	subagents []activeSubagent

	// queueMode — режим отправки во время хода: queue (в очередь) | steer (дополнение агенту).
	queueMode string
	// runQueue — очередь активного хода агента (nil в простое или во время /compact).
	runQueue *agent.MessageQueue
	// pendingQueue — сообщения queue-режима, ожидающие следующего хода.
	pendingQueue []string
	// Вопрос ask_user активного хода: ожидание ответа пользователя.
	qAwaiting     bool
	qText         string
	qOptions      []tools.AskUserOption
	qDlgDismissed bool
	answerCh      chan string

	// Кэш файлов-кандидатов @-подсказок (ключ — список корней, TTL fileCandidateTTL).
	filesKey   string
	filesCache []string
	filesAt    time.Time

	// shellRunner — запуск !команды (nil — runShellCommand); подменяется в тестах.
	shellRunner func(ctx context.Context, command, cwd string) (string, error)
	// externalEditor — запуск внешнего редактора (nil — runExternalEditor с выходом из терминала); подменяется в тестах.
	externalEditor func(initial string) (string, error)

	// Обновление, найденное на старте (ожидает ответа в диалоге).
	pendingUpdate *updater.Update
	updateRepo    string
	// updateCh — результат фоновой стартовой проверки обновлений (буфер 1).
	updateCh chan updateCheckResult
	// updateReplace — замена бинарника при обновлении (nil — updater.ReplaceExecutable); подменяется в тестах.
	updateReplace func([]byte) error

	// runs — фоновые сессии (не активные): живой транскрипт, ход/очередь.
	// Активная сессия держит те же поля хода прямо в fsApp (зеркало).
	runs map[string]*sessionRuntime

	questions chan questionEvent
	keys      chan keyMsg
	events    chan sessionEvent
	done      chan sessionDone
	quitCh    chan struct{}

	// Запросы подтверждения инструментов (политика ask): канал принимается только в
	// главном select, очередь обслуживается по одному модальному диалогу.
	permRequests chan permissionEvent
	permQueue    []permissionEvent
	permDlg      *selectDialog
	permDlgSid   string
	// wg — горутины ходов/операций, которые пишут в хранилище; Run ждёт их
	// завершения после отмены, чтобы выход не гонялся с записью сессии.
	wg sync.WaitGroup

	dec        *term.Decoder // декодер ввода (читает терминал по требованию)
	keyPending bool          // запрос Next уже в полёте
}

// runFullscreen запускает полноэкранный TUI-чат. Возвращает код выхода.
// Leave() вызывается гарантированно (defer), код возврата — 0.
func runFullscreen(opts Options, rt *app.Runtime, lang string, env map[string]string, errOut io.Writer) int {
	t := opts.Terminal
	if t == nil {
		t = newRealTerminal()
	}
	th := NewTheme(opts.Theme, env)
	a := &fsApp{
		rt:           rt,
		term:         t,
		th:           th,
		lang:         lang,
		errOut:       errOut,
		tr:           func(key string, args ...any) string { return i18n.T(lang, key, args...) },
		sg:           NewSuggest(),
		queueMode:    config.NormalizeQueueMode(rt.Config.QueueMode),
		shellRunner:  opts.ShellRunner,
		nowFn:        time.Now,
		startedAt:    trialNowFn(),
		runs:         make(map[string]*sessionRuntime),
		questions:    make(chan questionEvent, 64),
		permRequests: make(chan permissionEvent, 32),
		keys:         make(chan keyMsg, 64),
		events:       make(chan sessionEvent, 1024),
		done:         make(chan sessionDone, 4),
		quitCh:       make(chan struct{}),
		updateCh:     make(chan updateCheckResult, 1),
	}
	a.ed = NewEditor(th)
	a.templates = loadTemplates(rt)
	a.sg.SetExtraCommands(templateSpecs(a.templates))
	w, h := t.Size()
	a.scr = NewScreen(w, h)
	a.updateReplace = opts.UpdateReplace
	if rt != nil {
		t.SetMouse(rt.Config.Mouse)
	}
	if err := t.Enter(); err != nil {
		fmt.Fprintf(errOut, "%s\n", a.tr("tui.error", security.Redact(err.Error())))
		return 1
	}
	defer t.Leave()
	// LIFO: при любом выходе сначала отменяем фоновый trial.Accept и ждём отката merge.
	defer a.shutdownTrialAccept()
	defer a.cancelProviderProbe()
	defer a.cancelProviderModelsRefresh()

	a.dec = term.NewDecoder(t.In())
	a.requestKey()

	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	// ARES_OPEN_SESSION — открыть указанную сессию (плавный перезапуск): как /sessions <id>.
	opened := false
	if id := strings.TrimSpace(env[OpenSessionEnv]); id != "" {
		opened = a.openSessionByID(id)
	}
	if !opened {
		if opts.Resume {
			// При --resume стартовую сессию не создаём до закрытия пикера:
			// выбранная сессия не должна соседствовать с лишней пустой.
			a.cmdSessions("")
		} else {
			// Активная сессия создаётся сразу при старте — до первого сообщения,
			// чтобы /session, /name, /clone, /tree и другие команды работали сразу.
			a.ensureSession()
		}
	}
	if a.current == nil && a.dlg == nil {
		a.ensureSession()
	}
	a.addBlock(block{kind: blockLogo})
	if a.status == "" {
		a.status = a.tr("tui.help.startupHint")
	}
	a.promptTrialStartupIfNeeded()
	a.draw()
	// Проверка обновлений — в фоне: вход в TUI и первый кадр не ждут сеть.
	if updater.CheckEnabled(envGetter(env)) {
		go func() {
			u, repo := checkStartupUpdate(rt, env, 10*time.Second)
			select {
			case a.updateCh <- updateCheckResult{u: u, repo: repo}:
			case <-a.quitCh:
			}
		}()
	}
	for !a.quit {
		select {
		case km := <-a.keys:
			a.consumeKey(km)
		case sev := <-a.events:
			a.handleSessionEvent(sev)
		case sd := <-a.done:
			a.flushEvents()
			a.finishSessionTurn(sd)
		case qe := <-a.questions:
			a.drainAgentEvents()
			a.handleQuestion(qe)
		case pe := <-a.permRequests:
			a.drainAgentEvents()
			a.handlePermissionEvent(pe)
		case ur := <-a.updateCh:
			a.onStartupUpdateChecked(ur)
		case <-ticker.C:
			activityChanged := a.refreshExternalActivity(false)
			if a.anyRunning() {
				a.spin++
				break // ход идёт хотя бы в одной сессии — обновляем спиннер и кадр
			}
			// В простое кадр не меняется, но размер окна мог измениться (опрос
			// не чаще sizePollInterval), появиться/пропасть метка активности
			// другого процесса (опрос не чаще activityPollInterval) или завершиться
			// фоновая проба провайдера (providerProbeCh != nil): перерисовываем
			// только при реальном изменении/активной пробе.
			if !a.pollSize() && !activityChanged && !a.trialBusy && a.providerProbeCh == nil && a.providerModelsRefreshCh == nil && a.knowledgeSyncCh == nil {
				continue
			}
		}
		a.pollTrialAccept()
		a.pollProviderProbe()
		a.pollProviderModelsRefresh()
		a.pollKnowledgeSync()
		a.drain()
		if a.quit {
			break
		}
		// Вопрос с вариантами, пришедший/ставший активным, пока слой диалога
		// был занят (например, пикером /sessions), открывает свой диалог здесь.
		a.maybeOpenQuestionDialog()
		a.pumpPermissionDialog()
		// При --resume стартовая сессия создаётся один раз после закрытия
		// пикера, если сессия так и не выбрана (ensureSession идемпотентна).
		if a.current == nil && a.dlg == nil {
			a.ensureSession()
		}
		// Стартовый выбор пробной сборки показываем, как только слой диалога
		// свободен (например, после закрытия пикера --resume).
		a.promptTrialStartupIfNeeded()
		// Отложенное обновление показываем, как только слой диалога свободен
		// (например, после закрытия пикера --resume) и не идёт ход/обновление.
		if a.pendingUpdate != nil && a.dlg == nil && !a.running {
			a.promptUpdate()
		}
		a.draw()
	}
	a.cancelAllTurns()
	close(a.quitCh)
	// Дожидаемся отменённых ходов/операций: они ещё дописывают сессию и usage.
	a.wg.Wait()
	return 0
}

// requestKey запускает чтение ровно одной клавиши, если запрос ещё не в
// полёте. Декодер читает терминал по требованию, поэтому пока обрабатывается
// текущая клавиша (в том числе пока работает внешний редактор), на входе
// терминала нет висящего Read.
func (a *fsApp) requestKey() {
	if a.quit || a.keyPending || a.dec == nil {
		return
	}
	a.keyPending = true
	dec := a.dec
	go func() {
		k, err := dec.Next()
		select {
		case a.keys <- keyMsg{key: k, err: err}:
		case <-a.quitCh:
		}
	}()
}

// consumeKey снимает флаг запроса, обрабатывает клавишу и запрашивает
// следующую (кроме ошибки/EOF и выхода).
func (a *fsApp) consumeKey(km keyMsg) {
	a.keyPending = false
	a.handleKeyMsg(km)
	if km.err == nil && !a.quit {
		a.requestKey()
	}
}

// drain забирает готовые события без блокировки (coalesce) — один рендер на пачку.
func (a *fsApp) drain() {
	for i := 0; i < 512; i++ {
		select {
		case km := <-a.keys:
			a.consumeKey(km)
		case sev := <-a.events:
			a.handleSessionEvent(sev)
		case sd := <-a.done:
			a.flushEvents()
			a.finishSessionTurn(sd)
		case qe := <-a.questions:
			a.drainAgentEvents()
			a.handleQuestion(qe)
		default:
			return
		}
		if a.quit {
			return
		}
	}
}

// drainAgentEvents забирает уже пришедшие события агента без блокировки
// (перед обработкой вопроса — чтобы сохранить хронологический порядок блоков).
func (a *fsApp) drainAgentEvents() {
	for {
		select {
		case sev := <-a.events:
			a.handleSessionEvent(sev)
		default:
			return
		}
	}
}

// flushEvents дописывает уже пришедшие события агента перед завершением хода.
func (a *fsApp) flushEvents() {
	for {
		a.drainAgentEvents()
		select {
		case qe := <-a.questions:
			a.drainAgentEvents()
			a.handleQuestion(qe)
		default:
			return
		}
	}
}

// ---------------- отрисовка ----------------

// newFrameRenderer создаёт рендерер кадра с текущими настройками отображения
// (включая подробный вывод инструментов Ctrl+O).
func (a *fsApp) newFrameRenderer(width int) *renderer {
	r := newRenderer(a.th, a.lang, width)
	r.verboseTools = a.verboseTools
	return r
}

// draw собирает кадр слоями и выводит его в терминал.
func (a *fsApp) draw() {
	a.syncTerminalTitle()
	a.syncTerminalProgress()
	w, h := a.termSize()
	a.scr.Resize(w, h)
	r := a.newFrameRenderer(w)

	// Высота редактора ограничена терминалом: шапка (1) + рамка редактора (2)
	// + строка контекста (ctxH) + строка субагентов (subH) + футер (1) + строки
	// ввода + запас под транскрипт и попап подсказок. Строка субагентов
	// включается, только если кадр с ней помещается (h >= 7+ctxH).
	ctxH := 0
	if a.statusContextVisible(h) {
		ctxH = 1
	}
	subText := ""
	subH := 0
	if h >= 7+ctxH {
		subText = a.subagentsStatusText()
		if subText != "" {
			subH = 1
		}
	}
	a.ed.SetMaxRows(clampInt(h-6-ctxH-subH, 1, editorMaxRows))

	edLines := a.ed.Render(w)
	popup := a.popupLines(w, h, len(edLines), ctxH+subH)
	bodyH := h - 1 - len(popup) - len(edLines) - ctxH - subH - 1
	if bodyH < 1 {
		bodyH = 1
	}
	a.bodyH = bodyH

	if a.searchMode && a.dlg == nil {
		// Новые блоки хода могли добавиться: обновляем совпадения без прыжка скролла.
		a.recomputeSearchMatches(false)
	}
	frame := make([]string, 0, h)
	frame = append(frame, a.headerLine(r))
	frame = append(frame, a.viewportLines(r, bodyH)...)
	frame = append(frame, popup...)
	frame = append(frame, edLines...)
	if ctxH > 0 {
		frame = append(frame, a.contextLine(w))
	}
	if subH > 0 {
		frame = append(frame, a.th.Style(Truncate(subText, w), RoleFooterHint))
	}
	if a.searchMode {
		frame = append(frame, a.searchBarLine(r, w))
	} else {
		frame = append(frame, a.footerLine(r, w))
	}
	if a.dlg != nil {
		frame = a.overlayDialog(frame, w, h)
	}
	if out := a.scr.Render(frame); out != "" {
		_, _ = io.WriteString(a.term.Out(), out)
	}
}

// sizePollInterval — как часто полноэкранный TUI опрашивает размер терминала.
// На Unix term.Size — это fork+exec stty, поэтому опрос идёт не чаще, чем раз
// в интервал (кадр рисуется на каждое нажатие и 10 раз/с во время хода).
const sizePollInterval = 400 * time.Millisecond

// pollSize опрашивает терминал (с учётом sizePollInterval) и сообщает, что
// размер изменился с прошлого раза.
func (a *fsApp) pollSize() bool {
	now := time.Now()
	if a.sizeInit && now.Sub(a.sizeAt) < sizePollInterval {
		return false
	}
	w, h := a.term.Size()
	a.sizeAt = now
	changed := !a.sizeInit || w != a.sizeW || h != a.sizeH
	a.sizeInit = true
	a.sizeW, a.sizeH = w, h
	return changed
}

// termSize возвращает размер терминала из кэша, обновляя его не чаще
// sizePollInterval (см. pollSize).
func (a *fsApp) termSize() (int, int) {
	a.pollSize()
	if !a.sizeInit {
		return defaultTermW, defaultTermH
	}
	return a.sizeW, a.sizeH
}

// clampInt ограничивает значение диапазоном [lo, hi].
func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// layoutDialog задаёт диалогу предел высоты, рендерит его для терминала w×h и
// вычисляет прямоугольник диалога на экране (центрирование как в overlayDialog).
func (a *fsApp) layoutDialog(w, h int) ([]string, dialogRect) {
	maxRows := overlayMaxRows(h)
	if rs, ok := a.dlg.(interface{ SetMaxRows(int) }); ok {
		rs.SetMaxRows(maxRows)
	}
	lines := a.dlg.Render(dialogWidth(w))
	if len(lines) > maxRows {
		lines = lines[:maxRows]
	}
	rect := dialogRect{}
	if len(lines) > 0 {
		dw := 0
		for _, ln := range lines {
			if lw := StringWidth(ln); lw > dw {
				dw = lw
			}
		}
		rect.w = dw
		rect.x = (w - dw) / 2
		if rect.x < 0 {
			rect.x = 0
		}
		rect.y = (h - len(lines)) / 2
		if rect.y < 0 {
			rect.y = 0
		}
		rect.h = len(lines)
		if rect.y+rect.h > h {
			rect.h = h - rect.y
		}
		rect.valid = rect.h > 0
	}
	return lines, rect
}

// dialogRect — прямоугольник диалога на экране в координатах 0-based.
type dialogRect struct {
	x, y, w, h int
	valid      bool
}

// overlayDialog рисует открытый диалог поверх кадра: по центру, максимум ~85%
// высоты терминала; остальная часть кадра остаётся видимой.
func (a *fsApp) overlayDialog(frame []string, w, h int) []string {
	lines, rect := a.layoutDialog(w, h)
	a.dlgRect = rect
	return overlayDialog(frame, lines, w, h, a.th)
}

// displayVersion приводит версию сборки к виду для шапки: пустая → "dev",
// с ведущей цифрой → "v"+v (release-теги уже с "v"), иначе как есть ("dev").
func displayVersion(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return "dev"
	}
	if v[0] >= '0' && v[0] <= '9' {
		return "v" + v
	}
	return v
}

// providerRefFor — идентификатор провайдера для шапки (см. providerRef) с кэшем по
// api|baseURL: headerLine рисуется на каждый кадр, поэтому models.json читается один раз.
// Ошибка загрузки models.json не показывается — берутся встроенные пресеты.
func (a *fsApp) providerRefFor(api, baseURL string) string {
	key := api + "|" + baseURL
	if a.provRefKey == key && a.provRefVal != "" {
		return a.provRefVal
	}
	list := providers.Presets()
	if a.rt != nil {
		if loaded, err := providers.Load(a.rt.SettingsDir); err == nil {
			list = loaded
		}
	}
	val := providerRef(list, api, baseURL)
	a.provRefKey, a.provRefVal = key, val
	return val
}

// headerLine — шапка: версия, провайдер/модель выбранного агента сессии, workspace, сессия.
func (a *fsApp) headerLine(r *renderer) string {
	session := a.tr("tui.fs.noSession")
	if a.current != nil {
		session = a.current.ID
	}
	version := displayVersion(buildinfo.Version)
	rs := a.rt.SnapshotSettings()
	provider, model := a.sessionEffectiveModel()
	if strings.TrimSpace(model) == "" {
		provider = a.providerRefFor(rs.Config.Provider, rs.Config.BaseURL)
		model = rs.Config.Model
	}
	return r.headerLine(version, provider, model, rs.Workspace, session)
}

// viewportLines — видимая часть транскрипта (прижата к низу) и, во время хода,
// строка-спиннер.
func (a *fsApp) viewportLines(r *renderer, height int) []string {
	lines := a.transcriptLines(r)
	rows := height
	spinner := ""
	// Строка-спиннер отнимает строку у транскрипта, но только если она есть:
	// при одной строке транскрипта (минимальный кадр) спиннер не рисуется,
	// иначе кадр вырос бы на строку и футер был бы обрезан.
	if a.running && height >= 2 {
		rows = height - 1
		spinner = r.spinnerLine(a.spin)
	}
	if rows < 1 {
		rows = 1
	}
	end := len(lines) - a.scroll
	if end > len(lines) {
		end = len(lines)
	}
	if end < 0 {
		end = 0
	}
	start := end - rows
	if start < 0 {
		start = 0
	}
	out := make([]string, 0, height)
	for i := end - start; i < rows; i++ {
		out = append(out, "")
	}
	out = append(out, lines[start:end]...)
	if spinner != "" {
		out = append(out, spinner)
	}
	return out
}

// popupLines — слой попапа подсказок (между транскриптом и редактором).
func (a *fsApp) popupLines(w, h, edHeight, ctxHeight int) []string {
	if !a.sg.Visible() {
		a.sg.SetRows(suggestRows)
		return nil
	}
	// Шапка (1) + футер (1) + строка контекста/субагентов (ctxHeight) + хотя бы одна
	// строка транскрипта (1).
	avail := h - 1 - edHeight - ctxHeight - 1 - 1
	if avail < 1 {
		// Кадр не помещается — попап скрываем: приоритет у рамок и транскрипта.
		a.sg.SetRows(suggestRows)
		return nil
	}
	rows := suggestRows
	if rows > avail {
		rows = avail
	}
	a.sg.SetRows(rows)
	return a.sg.Lines(w, a.th, a.lang)
}

// footerLine — выбранный агент, бейджи, статус и краткая подсказка по клавишам
// (или описание выбранной команды из попапа).
func (a *fsApp) footerLine(r *renderer, w int) string {
	hint := a.tr("tui.fs.hint")
	if pop := a.sg.FooterHint(a.lang); pop != "" {
		hint = pop
	}
	// Бейджи выполняющихся/ожидающих сессий, выбранный агент и статус идут первыми:
	// длинная подсказка может быть обрезана. Бейджи считают и локальные сессии, и
	// активность других процессов (кэш обновляется не чаще раза в секунду).
	a.refreshExternalActivity(false)
	parts := make([]string, 0, 5)
	if n := a.runningSessionCount() + a.externalActivityCount(storage.ActivityRunning); n > 0 {
		badge := a.tr("tui.sessions.runningBadge", n)
		if !a.running {
			// Активная сессия простаивает: анимируем бейдж фоновых ходов.
			badge = spinnerFrames[a.spin%len(spinnerFrames)] + " " + badge
		}
		parts = append(parts, badge)
	}
	if n := a.waitingSessionCount() + a.externalActivityCount(storage.ActivityWaiting); n > 0 {
		parts = append(parts, a.tr("tui.sessions.waitingBadge", n))
	}
	if role := a.footerAgentName(); role != "" {
		parts = append(parts, a.tr("tui.fs.agent", role))
	}
	if a.status != "" {
		parts = append(parts, a.status)
	}
	parts = append(parts, hint)
	return a.th.Style(Truncate(strings.Join(parts, " · "), w), RoleFooterHint)
}

// footerAgentName — выбранный агент активной сессии: Session.Role, иначе
// primary-агент по умолчанию; меняется с /agent и при смене сессии.
func (a *fsApp) footerAgentName() string {
	if a.rt == nil {
		if a.current != nil {
			return strings.TrimSpace(a.current.Role)
		}
		return ""
	}
	return strings.TrimSpace(currentSessionRole(a.rt, a.current))
}

// subagentsStatusText — строка статуса работающих субагентов текущего хода
// активной сессии ("subagents: worker: Fix X · explore: Аудит"; "" — никого).
// Не больше 4 позиций, дальше — «+N more»; описание режется до 40 рун.
func (a *fsApp) subagentsStatusText() string {
	if len(a.subagents) == 0 {
		return ""
	}
	const maxItems, maxDesc = 4, 40
	shown := a.subagents
	more := 0
	if len(shown) > maxItems {
		more = len(shown) - maxItems
		shown = shown[:maxItems]
	}
	items := make([]string, 0, len(shown))
	for _, sa := range shown {
		label := strings.TrimSpace(sa.Role)
		if label == "" {
			label = "?"
		}
		if d := strings.TrimSpace(cleanSingleLine(sa.Description)); d != "" {
			label += ": " + fsutil.CutRunes(d, maxDesc)
		}
		items = append(items, label)
	}
	text := strings.Join(items, " · ")
	if more > 0 {
		text += " · " + a.tr("tui.fs.subagentsMore", more)
	}
	return a.tr("tui.fs.subagents", text)
}

// queueModeLabel — локализованная метка текущего режима отправки.
func (a *fsApp) queueModeLabel() string {
	if a.queueMode == config.QueueModeSteer {
		return a.tr("tui.queue.modeSteer")
	}
	return a.tr("tui.queue.modeQueue")
}

// toggleQueueMode переключает queue/steer и сохраняет ARES_QUEUE_MODE в ares.db.
// Переключатель показывает новый режим в статусе футера, т.к. постоянной метки
// в футере больше нет.
func (a *fsApp) toggleQueueMode() {
	if a.queueMode == config.QueueModeSteer {
		a.queueMode = config.QueueModeQueue
	} else {
		a.queueMode = config.QueueModeSteer
	}
	a.status = a.queueModeLabel()
	if a.rt == nil || strings.TrimSpace(a.rt.SettingsDir) == "" {
		return
	}
	db, err := settings.Open(config.SettingsDBPath(a.rt.SettingsDir))
	if err != nil {
		return
	}
	_ = db.Set("ARES_QUEUE_MODE", a.queueMode)
	_ = db.Close()
}

// transcriptLines разворачивает блоки транскрипта в строки текущей ширины
// (кэш: переразворачиваются только новые блоки, при смене ширины — всё).
func (a *fsApp) transcriptLines(r *renderer) []string {
	if !a.linesInit || a.linesW != r.width || a.linesN > len(a.blocks) {
		a.lines = nil
		a.linesOff = a.linesOff[:0]
		a.linesN = 0
		a.linesInit = true
		a.linesW = r.width
	}
	for i := a.linesN; i < len(a.blocks); i++ {
		a.linesOff = append(a.linesOff, len(a.lines))
		a.lines = append(a.lines, r.BlockLines(a.blocks[i])...)
	}
	a.linesN = len(a.blocks)
	return a.lines
}

// toggleVerboseTools переключает подробный вывод инструментов (Ctrl+O) и сбрасывает
// кэш транскрипта, чтобы все тул-блоки перерисовались в новом режиме.
func (a *fsApp) toggleVerboseTools() {
	a.verboseTools = !a.verboseTools
	a.lines = nil
	a.linesOff = a.linesOff[:0]
	a.linesN = 0
	a.linesInit = false
	if a.scr != nil {
		a.scr.Invalidate()
	}
	if a.verboseTools {
		a.status = a.tr("tui.fs.verboseOn")
	} else {
		a.status = a.tr("tui.fs.verboseOff")
	}
}

// invalidateFrom сбрасывает кэш транскрипта начиная с блока idx (например,
// потоковый блок ассистента обновился и должен переразвернуться).
func (a *fsApp) invalidateFrom(idx int) {
	if idx < 0 || idx >= a.linesN || idx >= len(a.linesOff) {
		return
	}
	a.lines = a.lines[:a.linesOff[idx]]
	a.linesOff = a.linesOff[:idx]
	a.linesN = idx
}

// ---------------- модальные диалоги ----------------

// openDialog открывает модальный диалог: пока он открыт, он забирает всё
// клавиатурное управление; done вызывается при закрытии (может быть nil).
func (a *fsApp) openDialog(d Dialog, done func(DialogResult)) {
	a.dlg = d
	a.dlgDone = done
	a.dlgRect = dialogRect{}
	a.sg.Reset()
}

// openConfirm открывает подтверждение «Да/Нет».
func (a *fsApp) openConfirm(title, question string, done func(DialogResult)) {
	a.openDialog(newConfirmDialog(title, question, a.th, a.lang), done)
}

// openInfo открывает info-диалог с прокручиваемым текстом.
func (a *fsApp) openInfo(title, content string) {
	a.openDialog(newInfoDialog(title, content, a.th, a.lang), nil)
}

// openSelect открывает список с фильтром; done получает выбранное значение.
func (a *fsApp) openSelect(title string, items []selectItem, done func(DialogResult)) {
	a.openDialog(newSelectDialog(title, items, a.th, a.lang), done)
}

// handleDialogKey отдаёт нажатие открытому диалогу. Ctrl+C в диалоге ведёт
// себя как Esc (закрыть диалог), Ctrl+D — выход из приложения (диалог
// закрывается без применения результата), как и в обычном режиме.
func (a *fsApp) handleDialogKey(k term.Key) {
	if k.Kind == term.KeyCtrlD {
		a.dlg = nil
		a.dlgDone = nil
		a.dlgRect = dialogRect{}
		a.quit = true
		return
	}
	if k.Kind == term.KeyCtrlC {
		k = term.Key{Kind: term.KeyEsc}
	}
	res := a.dlg.HandleKey(k)
	if !res.Closed {
		return
	}
	a.finishDialog(res)
}

// finishDialog закрывает открытый диалог с результатом res и вызывает его done.
func (a *fsApp) finishDialog(res DialogResult) {
	done := a.dlgDone
	a.dlg = nil
	a.dlgDone = nil
	a.dlgRect = dialogRect{}
	if done != nil {
		done(res)
	}
}

// mouseDialog — опциональная поддержка мыши диалогом: relCol/relRow — позиция
// курсора внутри прямоугольника диалога (0-based), w/h — размеры прямоугольника.
// Результат (закрытие/выбор) диалог отдаёт через takeMouseResult.
type mouseDialog interface {
	HandleMouse(k term.Key, relCol, relRow, w, h int) bool
}

// mouseResultDialog — диалог, у которого мышь может завершить диалог
// (повторный клик по выбранной строке, клик по кнопке confirm).
type mouseResultDialog interface {
	takeMouseResult() *DialogResult
}

// handleMouse обрабатывает событие мыши: при открытом диалоге — диалогу (внутри
// его прямоугольника), иначе — основному экрану. В обычные клавиши мышь не
// попадает (не пишется в редактор/фильтр/поиск).
func (a *fsApp) handleMouse(k term.Key) {
	if a.rt == nil || !a.rt.SnapshotSettings().Config.Mouse {
		return // ARES_MOUSE=0: мышиные события игнорируются полностью
	}
	if a.dlg != nil {
		a.handleDialogMouse(k)
		return
	}
	a.handleMainMouse(k)
}

// handleMainMouse — мышь на основном экране: колесо прокручивает транскрипт
// (по 3 строки); правая и левая кнопки — no-op (ПКМ не отменяет), отпускание
// кнопок игнорируется (drag не поддержан).
func (a *fsApp) handleMainMouse(k term.Key) {
	if k.MouseRelease {
		return
	}
	switch k.MouseButton {
	case term.MouseWheelUp:
		a.scrollBy(3)
	case term.MouseWheelDown:
		a.scrollBy(-3)
	}
}

// handleDialogMouse — мышь в открытом диалоге. Клик вне прямоугольника диалога
// игнорируется; ПКМ не отменяет диалог и диалогу не передаётся (no-op), как и
// прочие кнопки, которые диалог не обрабатывает; остальное отдаётся диалогу,
// если он поддерживает мышь.
func (a *fsApp) handleDialogMouse(k term.Key) {
	if k.MouseRelease {
		return
	}
	if k.MouseButton == term.MouseRight {
		return
	}
	rect := a.dlgRect
	if !rect.valid {
		w, h := a.termSize()
		_, rect = a.layoutDialog(w, h)
		a.dlgRect = rect
	}
	col, row := k.MouseCol-1, k.MouseRow-1
	if !rect.valid || col < rect.x || col >= rect.x+rect.w || row < rect.y || row >= rect.y+rect.h {
		return
	}
	if md, ok := a.dlg.(mouseDialog); ok {
		md.HandleMouse(k, col-rect.x, row-rect.y, rect.w, rect.h)
	}
	if mr, ok := a.dlg.(mouseResultDialog); ok {
		if res := mr.takeMouseResult(); res != nil {
			a.finishDialog(*res)
		}
	}
}

// ---------------- ввод ----------------

// handleKeyMsg обрабатывает событие ввода (клавишу или конец потока).
func (a *fsApp) handleKeyMsg(km keyMsg) {
	if km.err != nil {
		// Конец ввода (EOF) — штатный выход.
		a.quit = true
		return
	}
	a.handleKey(km.key)
}

// handleKey распределяет нажатие между диалогом, попапом, редактором и приложением.
func (a *fsApp) handleKey(k term.Key) {
	if k.Kind == term.KeyMouse {
		a.handleMouse(k)
		return
	}
	// F1 / Alt+7 — контекстная справка по клавишам в любом окне и в любой
	// момент (включая открытый диалог и строку поиска); до проверки a.dlg.
	if isHelpKey(k) {
		a.toggleContextHelp()
		return
	}
	if a.dlg != nil {
		a.handleDialogKey(k)
		return
	}
	// Строка поиска по транскрипту (Ctrl+F, только вне диалогов): перехватывает ввод
	// раньше глобальных клавиш (Esc/Ctrl+C/Ctrl+D закрывают поиск, а не ход/выход).
	if a.searchMode {
		a.handleSearchKey(k)
		return
	}
	// Ctrl+F — открыть поиск по транскрипту (работает и во время хода/вопроса; диалоги выше).
	if k.Ctrl && !k.Alt && (k.Rune == 'f' || k.Rune == 'F') {
		a.searchMode = true
		a.recomputeSearchMatches(false)
		if a.scr != nil {
			a.scr.Invalidate()
		}
		return
	}
	// Alt+S — переключатель сессий (только полноэкранный TUI; в диалогах и
	// line-режиме не обрабатывается). Доступен и во время активного хода/вопроса.
	if k.Alt && !k.Ctrl && (k.Rune == 's' || k.Rune == 'S') {
		a.openSessionSwitcher()
		return
	}
	// Alt+D — детали сессии (полноэкранный TUI; работает и во время хода/вопроса).
	if k.Alt && !k.Ctrl && (k.Rune == 'd' || k.Rune == 'D') {
		a.cmdDetail()
		return
	}
	// Ctrl+O — переключить подробный вывод инструментов (работает и во время хода/вопроса;
	// в диалогах не срабатывает — диалог обработал клавишу выше).
	if k.Kind == term.KeyCtrlO || (k.Ctrl && !k.Alt && (k.Rune == 'o' || k.Rune == 'O')) {
		a.toggleVerboseTools()
		return
	}
	switch k.Kind {
	case term.KeyCtrlC:
		if a.running {
			a.cancelTurn()
			return
		}
		if !a.ed.Empty() {
			a.ed.ClearAll()
			a.sg.Reset()
			return
		}
		// Пустой ввод и нет активного хода — подтверждение выхода.
		a.openConfirm(a.tr("tui.dlg.confirm.quit.title"), a.tr("tui.dlg.question.quit"), func(res DialogResult) {
			if res.Value == "yes" {
				a.quit = true
			}
		})
		return
	case term.KeyCtrlD:
		a.quit = true
		return
	case term.KeyCtrlG:
		a.openExternalEditor()
		return
	case term.KeyCtrlL:
		a.scr.Invalidate()
		return
	case term.KeyEsc:
		if a.sg.Visible() {
			a.sg.Reset()
			a.lastIdleEsc = time.Time{}
			return
		}
		if a.running {
			a.lastIdleEsc = time.Time{}
			a.cancelTurn()
			return
		}
		if !a.ed.Empty() {
			a.lastIdleEsc = time.Time{}
			return
		}
		now := a.now()
		if !a.lastIdleEsc.IsZero() && now.Sub(a.lastIdleEsc) <= doubleEscWindow {
			a.lastIdleEsc = time.Time{}
			a.cmdTree()
			return
		}
		a.lastIdleEsc = now
		return
	case term.KeyTab:
		if k.Shift {
			if a.running {
				a.status = a.tr("tui.fs.busy")
				return
			}
			a.openAgentDialog()
			return
		}
		if a.sg.Visible() {
			a.applySuggest()
		}
		return
	case term.KeyEnter:
		if k.Alt {
			// Alt+Enter не используется: на Windows он открывает полноэкранный терминал.
			return
		}
		if k.Ctrl {
			switch k.Rune {
			case 0:
				// kitty CSI u: Ctrl+Enter — переключение режима queue/steer.
				a.toggleQueueMode()
			case 'j', 'J':
				// Legacy LF / Ctrl+J — перенос строки.
				a.ed.InsertString("\n")
				a.updateSuggest()
			}
			return
		}
		if k.Shift {
			// Shift+Enter — перенос строки.
			a.ed.InsertString("\n")
			a.updateSuggest()
			return
		}
		if a.sg.Visible() {
			a.applySuggestEnter()
			return
		}
		a.submit()
		return
	case term.KeyPgUp:
		a.scrollBy(a.pageSize())
		return
	case term.KeyPgDn:
		a.scrollBy(-a.pageSize())
		return
	case term.KeyUp:
		if a.sg.Visible() {
			a.sg.Move(-1)
			return
		}
		if _, row := a.ed.Cursor(); row > 0 {
			a.ed.MoveUp()
			a.updateSuggest()
			return
		}
		a.ed.HistoryPrev()
		a.updateSuggest()
		return
	case term.KeyDown:
		if a.sg.Visible() {
			a.sg.Move(1)
			return
		}
		if _, row := a.ed.Cursor(); row < a.ed.RowCount()-1 {
			a.ed.MoveDown()
			a.updateSuggest()
			return
		}
		a.ed.HistoryNext()
		a.updateSuggest()
		return
	case term.KeyPaste:
		a.ed.InsertString(k.Paste)
		a.updateSuggest()
		return
	}
	if k.Ctrl {
		if k.Kind == term.KeyRune && (k.Rune == 'j' || k.Rune == 'J') {
			// kitty Ctrl+J — перенос строки.
			a.ed.InsertString("\n")
			a.updateSuggest()
			return
		}
		switch k.Kind {
		case term.KeyCtrlA:
			a.ed.DocHome()
		case term.KeyCtrlE:
			a.ed.DocEnd()
		case term.KeyCtrlU:
			a.ed.ClearAll()
		case term.KeyCtrlK:
			a.ed.DeleteToLineEnd()
		case term.KeyCtrlW:
			a.ed.DeleteWord()
		}
		a.updateSuggest()
		return
	}
	switch k.Kind {
	case term.KeyRune:
		a.ed.InsertRune(k.Rune)
	case term.KeyBackspace:
		a.ed.Backspace()
	case term.KeyDelete:
		a.ed.Delete()
	case term.KeyLeft:
		a.ed.MoveLeft()
	case term.KeyRight:
		a.ed.MoveRight()
	case term.KeyHome:
		a.ed.Home()
	case term.KeyEnd:
		a.ed.End()
	default:
		return
	}
	a.updateSuggest()
}

// doubleEscWindow — окно, в которое второй Esc в простое с пустым редактором
// открывает дерево сессии (как /tree).
const doubleEscWindow = 500 * time.Millisecond

// now возвращает текущее время (часы подменяются в тестах через nowFn).
func (a *fsApp) now() time.Time {
	if a.nowFn != nil {
		return a.nowFn()
	}
	return time.Now()
}

// pageSize — размер страницы прокрутки транскрипта.
func (a *fsApp) pageSize() int {
	if a.bodyH > 1 {
		return a.bodyH - 1
	}
	return 1
}

// scrollBy прокручивает транскрипт (delta > 0 — вверх); 0 = follow-tail.
func (a *fsApp) scrollBy(delta int) {
	maxScroll := len(a.lines)
	a.scroll += delta
	if a.scroll > maxScroll {
		a.scroll = maxScroll
	}
	if a.scroll < 0 {
		a.scroll = 0
	}
}

// updateSuggest пересчитывает попап подсказок по тексту и курсору редактора.
func (a *fsApp) updateSuggest() {
	a.sg.UpdateArgs(a.ed.Text(), a.ed.CursorOffset(), a.argCandidates, a.fileCandidates)
}

const (
	// fileCandidateTTL — сколько живёт кэш списка файлов @-подсказок.
	fileCandidateTTL = 3 * time.Second
	// fileCandidateCap — максимум собираемых файлов из всех корней.
	fileCandidateCap = 2000
)

// fileCandidates — файлы workspace для @-подсказок. Корни как у рантайма:
// явный workspace (--workspace/ARES_WORKSPACE) первым, затем effective
// workspaces сессии; без сессии — runtime workspace, затем RootDir. Файлы
// первого корня идут относительным путём с «/» (это и метка, и путь в @ссылке),
// файлы остальных корней — абсолютным путём с «/». Пропускаются .git,
// node_modules (без учёта регистра), симлинки и пути с пробельными/управляющими
// символами. Кэш по списку корней.
func (a *fsApp) fileCandidates() []string {
	if a.rt == nil {
		return nil
	}
	dirs := workspaceRoots(a.rt, a.current)
	key := strings.Join(dirs, "|")
	if a.filesKey == key && time.Since(a.filesAt) < fileCandidateTTL {
		return a.filesCache
	}
	out := make([]string, 0, 64)
	for i, root := range dirs {
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if len(out) >= fileCandidateCap {
				return fs.SkipAll
			}
			if d.IsDir() {
				if strings.EqualFold(d.Name(), ".git") || strings.EqualFold(d.Name(), "node_modules") {
					return fs.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return nil
			}
			label := filepath.ToSlash(rel)
			if hasSpaceOrControlRune(label) {
				return nil
			}
			if i > 0 {
				label = filepath.ToSlash(path)
			}
			out = append(out, label)
			return nil
		})
	}
	sort.Slice(out, func(i, j int) bool {
		li, lj := strings.ToLower(out[i]), strings.ToLower(out[j])
		if li != lj {
			return li < lj
		}
		return out[i] < out[j]
	})
	a.filesKey = key
	a.filesCache = out
	a.filesAt = time.Now()
	return out
}

// argCandidates — провайдер аргументов команд: сессии основной роли для
// /sessions <id> и заметки для /knowledge с меткой (id — название) и описанием.
// При пустом аргументе (и для флагов --…) подсказок нет: Enter выполняет саму
// команду (/sessions открывает пикер, /knowledge — список).
func (a *fsApp) argCandidates(cmd, arg string) []ArgItem {
	trimmed := strings.TrimSpace(arg)
	switch cmd {
	case "sessions":
		lower := strings.ToLower(trimmed)
		first, _, _ := strings.Cut(lower, " ")
		// Пусто/флаги/точные подкоманды new|import — без подсказок id сессий:
		// Enter выполняет саму подкоманду, а не подставляет первую сессию. Частичные
		// префиксы (n, i, ne, im) ищут сессии как обычный фильтр.
		if trimmed == "" || strings.HasPrefix(trimmed, "--") || first == "new" || first == "import" {
			return nil
		}
		sessions, err := a.rt.Storage.ListSessions()
		if err != nil {
			return nil
		}
		primary := make([]storage.Session, 0, len(sessions))
		rsSessions := a.rt.SnapshotSettings()
		for _, s := range sessions {
			if rsSessions.Roles.IsPrimaryRole(s.Role) {
				primary = append(primary, s)
			}
		}
		primary = a.orderSessionsForPicker(primary)
		out := make([]ArgItem, 0, len(primary))
		for _, s := range primary {
			out = append(out, a.sessionArgItem(s))
		}
		return out
	case "knowledge":
		if trimmed == "" {
			return nil
		}
		store := knowledge.New(a.rt.SnapshotSettings().Config.KnowledgeDir)
		notes, err := store.List()
		if err != nil {
			return nil
		}
		out := make([]ArgItem, 0, len(notes))
		for _, n := range notes {
			parts := make([]string, 0, 2)
			if tags := strings.Join(n.Tags, ", "); tags != "" {
				parts = append(parts, tags)
			}
			if updated := strings.TrimSpace(n.Updated); updated != "" {
				parts = append(parts, updated)
			}
			out = append(out, ArgItem{
				Value: n.ID,
				Label: n.ID + " — " + n.Title,
				Desc:  strings.Join(parts, " · "),
			})
		}
		return out
	}
	return nil
}

// applySuggest подставляет выбранную подсказку в редактор. Текст очищается
// перед SetText: путь из @-подсказки мог прийти из файловой системы с
// управляющими символами, а редактор выводит руны в кадр как есть.
func (a *fsApp) applySuggest() {
	text, ok := a.sg.Accept()
	if !ok {
		return
	}
	a.ed.SetText(sanitizeInput(text))
	a.updateSuggest()
}

// applySuggestEnter — Enter при открытом попапе: немедленные команды
// (SuggestItem.Immediate) выполняются сразу через обычный submit (история,
// busy-статус во время хода, очистка редактора/попапа, runCommand/диалог);
// остальные подсказки (аргументы, файлы, шаблоны, команды с обязательным
// аргументом) лишь подставляются в редактор.
func (a *fsApp) applySuggestEnter() {
	item, ok := a.sg.Selected()
	if !ok {
		return
	}
	if item.Immediate {
		a.ed.SetText(sanitizeInput(strings.TrimSpace(item.Apply)))
		a.updateSuggest()
		a.submit()
		return
	}
	a.applySuggest()
}

// submit отправляет сообщение или выполняет слеш-команду.
func (a *fsApp) submit() {
	text := strings.TrimSpace(a.ed.Text())
	if text == "" {
		return
	}
	// Идёт фоновый trial.Accept (merge/проверки/сборка): не запускаем ход или
	// команду в рабочем дереве; переключение сессий /sessions и /detail разрешены.
	if a.trialBusy {
		if cmd, isCmd := ParseCommand(text); isCmd && (cmd.Name == "sessions" || cmd.Name == "detail") {
			a.ed.PushHistory(text)
			a.ed.Clear()
			a.sg.Reset()
			a.runCommand(cmd)
			return
		}
		a.status = a.tr("tui.fs.busy")
		return
	}
	// Ожидание ответа ask_user активной сессии: как и при обычном активном ходе,
	// из встроенных команд доступен только /sessions; остальные встроенные
	// команды — busy (ввод остаётся в редакторе, вопрос продолжает ждать), а
	// любой другой непустой ввод (включая !shell, шаблоны и невстроенные
	// /команды) — литеральный ответ на вопрос.
	if a.qAwaiting && a.answerCh != nil {
		if cmd, isCmd := ParseCommand(text); isCmd && isBuiltinCommandName(cmd.Name) {
			if cmd.Name == "sessions" || cmd.Name == "detail" {
				a.ed.PushHistory(text)
				a.ed.Clear()
				a.sg.Reset()
				a.runCommand(cmd)
				return
			}
			a.status = a.tr("tui.fs.busy")
			return
		}
		a.answerActiveQuestion(text, false)
		return
	}
	if strings.HasPrefix(text, `\!`) {
		// Экранированный «!» — обычное сообщение без ведущего обратного слэша.
		text = text[1:]
	} else if strings.HasPrefix(text, "!") {
		a.submitShell(text[1:])
		return
	}
	if a.running {
		if cmd, isCmd := ParseCommand(text); isCmd && (cmd.Name == "sessions" || cmd.Name == "detail") {
			// Переключение сессий и /detail (только читает usage-файл) доступны во время
			// любого активного хода/операции (агент, !-shell, compact, update, branch switch):
			// ход продолжается в фоне.
			a.ed.PushHistory(text)
			a.ed.Clear()
			a.sg.Reset()
			a.runCommand(cmd)
			return
		}
		// shortcut: queued messages do not attach images, scan @refs on enqueue if needed
		if a.runQueue == nil {
			// Идёт /compact или другой ход без очереди: отправлять нечего.
			a.status = a.tr("tui.fs.busy")
			return
		}
		if cmd, isCmd := ParseCommand(text); isCmd {
			if isBuiltinCommandName(cmd.Name) {
				// Встроенные команды не отправляются агенту как текст; ввод остаётся в редакторе.
				a.status = a.tr("tui.fs.busy")
				return
			}
		}
		a.ed.PushHistory(text)
		a.ed.Clear()
		a.sg.Reset()
		a.addBlock(block{kind: blockUser, text: text})
		if a.queueMode == config.QueueModeSteer {
			a.runQueue.Steer(text)
			a.status = a.tr("tui.queue.sentSteer")
			return
		}
		a.pendingQueue = append(a.pendingQueue, text)
		a.status = a.tr("tui.queue.queued", len(a.pendingQueue))
		return
	}
	clearInput := func() {
		a.ed.PushHistory(text)
		a.ed.Clear()
		a.sg.Reset()
	}
	if cmd, isCmd := ParseCommand(text); isCmd {
		if _, builtin := FindCommand(cmd.Name); builtin {
			clearInput()
			a.runCommand(cmd)
			return
		}
		if tpl, ok := findTemplate(a.templates, cmd.Name); ok {
			expanded := prompttpl.Expand(tpl.Body, prompttpl.ParseArgs(cmd.Arg))
			if strings.TrimSpace(expanded) == "" {
				clearInput()
				a.addBlock(block{kind: blockError, text: a.tr("tui.template.empty", tpl.Name)})
				return
			}
			// Сессию выполняет другой процесс — ход не запускаем, ввод остаётся в редакторе.
			if a.blockIfForeignBusy() {
				return
			}
			// Сканируем @-изображения до очистки ввода: при ошибке текст остаётся в редакторе.
			images, names, err := scanImages(a.rt, a.current, expanded, a.lang)
			if err != nil {
				a.addError(err)
				return
			}
			clearInput()
			a.startTurn(expanded, images, names)
			return
		}
		clearInput()
		a.runCommand(cmd)
		return
	}
	// Сессию выполняет другой процесс — ход не запускаем, ввод остаётся в редакторе.
	if a.blockIfForeignBusy() {
		return
	}
	images, names, err := scanImages(a.rt, a.current, text, a.lang)
	if err != nil {
		a.addError(err)
		return
	}
	clearInput()
	a.startTurn(text, images, names)
}

// submitShell выполняет !команду оболочки в workspace без хода агента.
// Пока идёт ход, ввод остаётся в редакторе (статус «идёт ход»).
func (a *fsApp) submitShell(raw string) {
	if a.running || a.trialBusy {
		a.status = a.tr("tui.fs.busy")
		return
	}
	command := strings.TrimSpace(raw)
	if command == "" {
		a.ed.PushHistory("!")
		a.ed.Clear()
		a.sg.Reset()
		a.addBlock(block{kind: blockError, text: a.tr("tui.shell.usage")})
		return
	}
	a.ed.PushHistory("!" + command)
	a.ed.Clear()
	a.sg.Reset()
	a.addBlock(block{kind: blockPlain, text: "$ " + command})
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	a.running = true
	a.cancelled = false
	a.scroll = 0
	a.runQueue = nil
	runner := a.shellRunnerFor()
	cwd := a.shellCwd()
	lang := a.lang
	sid := a.sessionID()
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		out, err := runner(ctx, command, cwd)
		res := turnResult{shell: &shellResult{
			command: command,
			text:    formatShellResult(out, err, lang),
			failed:  err != nil && strings.TrimSpace(out) == "",
		}}
		select {
		case a.done <- sessionDone{sid: sid, res: res}:
		case <-a.quitCh:
		}
	}()
}

// isBuiltinCommandName сообщает, что имя — встроенная команда (включая алиас exit).
func isBuiltinCommandName(name string) bool {
	if _, builtin := FindCommand(name); builtin {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(name), "exit")
}

// reservedTemplateName: имена, занятые встроенными командами, их алиасами,
// перенесёнными командами (их подсказка не должна перекрываться шаблоном).
func reservedTemplateName(name string) bool {
	if isBuiltinCommandName(name) {
		return true
	}
	_, moved := movedCommandUsage(name)
	return moved
}

// loadTemplates загружает шаблоны промптов; встроенные команды имеют приоритет.
func loadTemplates(rt *app.Runtime) []prompttpl.Template {
	all := prompttpl.Discover(rt.SettingsDir, rt.Workspace)
	out := make([]prompttpl.Template, 0, len(all))
	for _, tpl := range all {
		if reservedTemplateName(tpl.Name) {
			continue
		}
		out = append(out, tpl)
	}
	return out
}

// findTemplate ищет шаблон по имени команды (без учёта регистра).
func findTemplate(tpls []prompttpl.Template, name string) (prompttpl.Template, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	for _, tpl := range tpls {
		if tpl.Name == name {
			return tpl, true
		}
	}
	return prompttpl.Template{}, false
}

// templateSpecs превращает шаблоны в описания слеш-команд для попапа и /help.
// Immediate=false: шаблон может требовать аргументы — выбор из попапа лишь
// подставляет текст.
func templateSpecs(tpls []prompttpl.Template) []CommandSpec {
	out := make([]CommandSpec, 0, len(tpls))
	for _, tpl := range tpls {
		usage := "/" + tpl.Name
		if tpl.ArgumentHint != "" {
			usage += " <" + tpl.ArgumentHint + ">"
		}
		out = append(out, CommandSpec{Name: tpl.Name, Usage: usage, Desc: tpl.Description})
	}
	return out
}

// ---------------- команды и ход агента ----------------

// sessionID — id текущей сессии ("" — новой).
func (a *fsApp) sessionID() string {
	if a.current == nil {
		return ""
	}
	return a.current.ID
}

// createActiveSession создаёт новую пустую сессию основной роли с
// локализованным названием по умолчанию и привязкой начального workspace.
func createActiveSession(rt *app.Runtime, lang string) (*storage.Session, error) {
	rs := rt.SnapshotSettings()
	created, err := rt.Storage.CreateSession(i18n.T(lang, "tui.session.defaultTitle"), rs.Primary, "")
	if err != nil {
		return nil, err
	}
	s := created
	if strings.TrimSpace(rs.Workspace) != "" {
		linked, linkErr := rt.Storage.SetSessionWorkspaces(s.ID, []string{rs.Workspace})
		if linkErr != nil {
			return nil, linkErr
		}
		if linked != nil {
			s = *linked
		}
	}
	return &s, nil
}

// sessionHasMessages сообщает, есть ли в активной ветке сессии хотя бы одно
// настоящее сообщение (служебные записи session_info/model_change и т.п. не
// считаются — пустая сессия после /name или /model всё ещё пуста для /clone).
func sessionHasMessages(store *storage.Store, sessionID string) (bool, error) {
	entries, err := store.GetBranchEntries(sessionID)
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		if e.Kind == "message" {
			return true, nil
		}
	}
	return false, nil
}

// ensureSession создаёт активную сессию, если её ещё нет (старт TUI, /new).
func (a *fsApp) ensureSession() {
	if a.current != nil {
		return
	}
	s, err := createActiveSession(a.rt, a.lang)
	if err != nil {
		a.addError(err)
		return
	}
	a.current = s
	a.autoTitle = true
	a.refreshContextStats()
}

// clearTranscript очищает транскрипт полноэкранного TUI и его кэш строк.
func (a *fsApp) clearTranscript() {
	a.blocks = nil
	a.lines = nil
	a.linesOff = nil
	a.linesW = 0
	a.linesN = 0
	a.linesInit = false
	a.streamIdx = 0
	a.scroll = 0
}

// loadSessionTranscript перестраивает транскрипт полноэкранного TUI из
// сообщений сессии (после /use, /resume, /fork, /clone, /import).
func (a *fsApp) loadSessionTranscript(sessionID string) {
	msgs, err := a.rt.Storage.GetMessages(sessionID)
	if err != nil {
		a.addError(err)
		return
	}
	role := agent.RoleName(a.rt.SnapshotSettings().Primary)
	if found, err := a.rt.Storage.GetSession(sessionID); err == nil && found != nil && found.Role != "" {
		role = agent.RoleName(found.Role)
	}
	blocks := make([]block, 0, len(msgs))
	for _, m := range msgs {
		if strings.TrimSpace(m.Content) == "" {
			continue
		}
		switch m.Role {
		case "user":
			blocks = append(blocks, block{kind: blockUser, text: m.Content})
		case "assistant":
			blocks = append(blocks, block{kind: blockAssistant, role: role, text: m.Content})
		case "tool":
			blocks = append(blocks, block{kind: blockToolResult, role: role, text: m.Content})
		}
	}
	a.clearTranscript()
	a.blocks = blocks
	a.scr.Invalidate()
}

// addBlock добавляет блок в транскрипт.
func (a *fsApp) addBlock(b block) {
	a.blocks = append(a.blocks, b)
}

// addError добавляет блок ошибки (приложение продолжает работу).
func (a *fsApp) addError(err error) {
	a.addBlock(block{kind: blockError, text: a.tr("tui.error", security.MaskURLs(security.Redact(err.Error())))})
}

// runCommand выполняет слеш-команду. Команды-диалоги (/help, /sessions, /use
// без аргумента, /knowledge, /projects, /new при активной сессии) открывают
// модальные диалоги; ошибки и уведомления идут в транскрипт, как раньше.
func (a *fsApp) runCommand(cmd Command) {
	switch cmd.Name {
	case "quit", "exit":
		a.quit = true
	case "help":
		a.cmdHelp()
	case "sessions":
		a.cmdSessions(cmd.Arg)
	case "session":
		a.cmdSession(cmd.Arg)
	case "detail":
		a.cmdDetail()
	case "tree":
		a.cmdTree()
	case "project":
		a.cmdProject(cmd.Arg)
	case "workspace":
		a.cmdWorkspace(cmd.Arg)
	case "knowledge":
		a.cmdKnowledge(cmd.Arg)
	case "model":
		a.cmdModel(cmd.Arg)
	case "thinking":
		a.cmdThinking(cmd.Arg)
	case "agent":
		a.cmdAgent(cmd.Arg)
	case "evolution":
		a.cmdEvolution()
	case "settings":
		a.cmdSettings()
	default:
		if usage, ok := movedCommandUsage(cmd.Name); ok {
			a.addBlock(block{kind: blockError, text: a.tr("tui.cmdMoved", cmd.Name, usage)})
			return
		}
		a.addBlock(block{kind: blockError, text: a.tr("tui.unknownCommand", cmd.Name)})
	}
}

// stampNow — метка времени сессии в формате storage.nowStamp (UTC).
func stampNow() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05.000000000Z")
}

// cmdHelp открывает справку по командам в info-диалоге.
func (a *fsApp) cmdHelp() {
	specs := append(CommandSpecs(), templateSpecs(a.templates)...)
	lines := []string{a.tr("tui.help.title")}
	lines = append(lines, helpLines(specs, a.lang)...)
	lines = append(lines, "", a.tr("tui.help.keys"))
	a.openInfo(a.tr("tui.dlg.help.title"), strings.Join(lines, "\n"))
}

// cmdNew начинает новую сессию; при активной сессии спрашивает подтверждение.
func (a *fsApp) cmdNew() {
	if a.current == nil {
		a.resetSession()
		return
	}
	a.openConfirm(a.tr("tui.dlg.confirm.title"), a.tr("tui.dlg.question.newSession"), func(res DialogResult) {
		if res.Value != "yes" {
			return
		}
		a.resetSession()
	})
}

// resetSession начинает новую активную сессию (как /new без подтверждения):
// очищает транскрипт, создаёт свежую сессию и сразу делает её активной.
func (a *fsApp) resetSession() {
	a.detachActiveRun()
	a.current = nil
	a.autoTitle = false
	a.clearTranscript()
	a.scr.Invalidate()
	a.ensureSession()
	a.status = a.tr("tui.status.newSession")
	if a.current != nil {
		a.addBlock(block{kind: blockPlain, text: a.tr("tui.session.newInfo", a.current.ID, a.current.Title)})
	}
}

// cmdFork предлагает выбрать сообщение пользователя и ответвляет сессию от него.
func (a *fsApp) cmdFork() {
	if a.current == nil {
		a.addBlock(block{kind: blockError, text: a.tr("tui.fork.noSession")})
		return
	}
	entries, err := a.rt.Storage.GetBranchEntries(a.current.ID)
	if err != nil {
		a.addError(err)
		return
	}
	hasMessage := false
	for _, e := range entries {
		if e.Kind == "message" {
			hasMessage = true
			break
		}
	}
	if !hasMessage {
		a.addBlock(block{kind: blockError, text: a.tr("tui.fork.empty")})
		return
	}
	items := make([]selectItem, 0)
	for _, e := range entries {
		if e.Kind != "message" || e.Message.Role != "user" {
			continue
		}
		text := strings.TrimSpace(e.Message.Content)
		if text == "" {
			continue
		}
		if i := strings.IndexByte(text, '\n'); i >= 0 {
			text = strings.TrimSpace(text[:i])
		}
		items = append(items, selectItem{
			Label: fsutil.CutRunes(text, 60),
			Desc:  e.Timestamp,
			Value: e.ID,
		})
	}
	if len(items) == 0 {
		a.addBlock(block{kind: blockPlain, text: a.tr("tui.fork.noMessages")})
		return
	}
	a.openSelect(a.tr("tui.dlg.fork.title"), items, a.onForkPicked)
}

// onForkPicked создаёт ответвление сессии от выбранной записи.
func (a *fsApp) onForkPicked(res DialogResult) {
	if res.Value == "" || a.current == nil {
		return
	}
	forked, err := a.rt.Storage.ForkSession(a.current.ID, res.Value, "")
	if err != nil {
		a.addError(err)
		return
	}
	a.switchToSession(forked, false)
	a.status = a.tr("tui.status.sessionForked")
	a.addBlock(block{kind: blockPlain, text: a.tr("tui.sessionForked", forked.ID, forked.Title)})
}

// cmdClone клонирует текущую сессию и переключается на копию.
func (a *fsApp) cmdClone() {
	if a.current == nil {
		a.addBlock(block{kind: blockError, text: a.tr("tui.clone.noSession")})
		return
	}
	hasMessages, err := sessionHasMessages(a.rt.Storage, a.current.ID)
	if err != nil {
		a.addError(err)
		return
	}
	if !hasMessages {
		a.addBlock(block{kind: blockError, text: a.tr("tui.clone.empty")})
		return
	}
	cloned, err := a.rt.Storage.CloneSession(a.current.ID, "")
	if err != nil {
		a.addError(err)
		return
	}
	a.switchToSession(cloned, false)
	a.status = a.tr("tui.status.sessionCloned")
	a.addBlock(block{kind: blockPlain, text: a.tr("tui.sessionCloned", cloned.ID, cloned.Title)})
}

// cmdCompact запускает сжатие истории сессии в горутине (ход не блокируется).
func (a *fsApp) cmdCompact(instructions string) {
	if a.current == nil {
		a.addBlock(block{kind: blockError, text: a.tr("tui.compact.noSession")})
		return
	}
	system, err := a.rt.NewAgentSystem(nil)
	if err != nil {
		a.addError(err)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	a.running = true
	a.cancelled = false
	a.scroll = 0
	a.runQueue = nil
	sid := a.current.ID
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		result, err := system.CompactSession(ctx, sid, instructions)
		res := turnResult{compact: result, err: err}
		select {
		case a.done <- sessionDone{sid: sid, res: res}:
		case <-a.quitCh:
		}
	}()
}

// cmdDetail открывает полную статистику активной сессии в info-диалоге
// (/detail и Alt+D). Читает usage-файл на диске, поэтому работает и для
// сессии, которая прямо сейчас выполняет ход.
func (a *fsApp) cmdDetail() {
	id, ok := a.requireSession("tui.session.noSession")
	if !ok {
		return
	}
	if a.rt == nil || a.rt.Storage == nil {
		return
	}
	stats, err := a.rt.Storage.UsageStats(id)
	if err != nil {
		a.addError(err)
		return
	}
	role := ""
	if a.current != nil {
		role = a.current.Role
	}
	a.openInfo(a.tr("tui.dlg.detail.title"), FormatUsageDetails(stats, role, a.lang))
}

// cmdTree открывает дерево сессии в полноэкранном диалоге дерева.
func (a *fsApp) cmdTree() {
	id, ok := a.requireSession("tui.tree.noSession")
	if !ok {
		return
	}
	entries, err := a.rt.Storage.GetEntries(id)
	if err != nil {
		a.addError(err)
		return
	}
	if len(entries) == 0 {
		a.addBlock(block{kind: blockPlain, text: a.tr("tui.tree.empty")})
		return
	}
	branch, err := a.rt.Storage.GetBranchEntries(id)
	if err != nil {
		a.addError(err)
		return
	}
	active := make(map[string]bool, len(branch))
	for _, e := range branch {
		active[e.ID] = true
	}
	var labels map[string]string
	leafID := ""
	if a.current != nil {
		labels = a.current.Labels
		leafID = a.current.LeafID
	}
	byID := make(map[string]storage.Entry, len(entries))
	for _, e := range entries {
		byID[e.ID] = e
	}
	d := newTreeDialog(entries, active, labels, leafID, a.tr("tui.tree.dlg.title"), a.th, a.lang)
	a.openDialog(d, func(res DialogResult) {
		if !res.Accepted || res.Value == "" {
			return
		}
		e, found := byID[res.Value]
		if !found {
			return
		}
		a.openTreeEntryAction(id, e)
	})
}

// openTreeEntryAction открывает действия для выбранной записи дерева.
func (a *fsApp) openTreeEntryAction(sid string, entry storage.Entry) {
	items := make([]selectItem, 0, 6)
	revertCpID := ""
	if entry.Kind == "message" && entry.Message.Role == "user" {
		items = append(items, selectItem{Label: a.tr("tui.tree.action.edit"), Value: "edit"})
		// Пункт отката появляется ТОЛЬКО если для хода этого user-сообщения есть
		// чекпоинт (BaseLeafID == ParentID записи): у записей без снапшота список
		// действий и индексы остаются прежними.
		if cp, err := a.rt.LatestCheckpointByBaseLeaf(sid, entry.ParentID); err == nil && cp != nil {
			revertCpID = cp.ID
			items = append(items, selectItem{Label: a.tr("tui.tree.action.revert"), Value: "revert_turn"})
		}
	}
	items = append(items,
		selectItem{Label: a.tr("tui.tree.action.switch"), Value: "switch"},
		selectItem{Label: a.tr("tui.tree.action.summarize"), Value: "summarize"},
		selectItem{Label: a.tr("tui.tree.action.label"), Value: "label"},
		selectItem{Label: a.tr("tui.tree.action.cancel"), Value: "cancel"},
	)
	title := a.tr("tui.tree.dlg.actionTitle", treeEntryPreview(entry, a.lang))
	a.openSelect(title, items, func(res DialogResult) {
		if !res.Accepted {
			return
		}
		switch res.Value {
		case "edit":
			a.treeEditEntry(sid, entry)
		case "revert_turn":
			if revertCpID != "" {
				a.openRevertConfirmByID(sid, revertCpID)
			}
		case "switch":
			a.treeSwitchLeaf(sid, entry.ID)
		case "summarize":
			a.switchBranch(sid, entry.ID)
		case "label":
			a.treeSetLabel(sid, entry.ID)
		}
	})
}

// treeSwitchLeaf делает запись листом активной ветки.
func (a *fsApp) treeSwitchLeaf(sid, entryID string) {
	updated, err := a.rt.Storage.SetSessionLeaf(sid, entryID)
	if err != nil {
		a.addError(err)
		return
	}
	if updated != nil {
		a.current = updated
	}
	text := a.tr("tui.tree.switched")
	a.status = text
	a.addBlock(block{kind: blockPlain, text: text})
}

// treeEditEntry переключает ветку на родителя user-сообщения и кладёт его текст в редактор.
func (a *fsApp) treeEditEntry(sid string, entry storage.Entry) {
	updated, err := a.rt.Storage.SetSessionLeaf(sid, entry.ParentID)
	if err != nil {
		a.addError(err)
		return
	}
	if updated != nil {
		a.current = updated
	}
	// Как вставка из буфера: чистит ESC/управляющие символы и нормализует переводы строк.
	a.ed.Clear()
	a.ed.InsertString(entry.Message.Content)
	a.updateSuggest()
	text := a.tr("tui.tree.edited")
	a.status = text
	a.addBlock(block{kind: blockPlain, text: text})
}

// treeSetLabel открывает ввод метки записи (пустая метка удаляет её).
func (a *fsApp) treeSetLabel(sid, entryID string) {
	initial := ""
	if a.current != nil {
		initial = a.current.Labels[entryID]
	}
	a.openDialog(newInputDialog(
		a.tr("tui.tree.labelTitle"), a.tr("tui.tree.labelHint"), initial, false, a.th, a.lang,
	), func(res DialogResult) {
		if !res.Accepted {
			return
		}
		label := strings.TrimSpace(res.Value)
		updated, err := a.rt.Storage.SetEntryLabel(sid, entryID, label)
		if err != nil {
			a.addError(err)
			return
		}
		if updated != nil {
			a.current = updated
		}
		text := a.tr("tui.tree.labelCleared")
		if label != "" {
			text = a.tr("tui.tree.labelSet", label)
		}
		a.status = text
		a.addBlock(block{kind: blockPlain, text: text})
	})
}

// switchBranch асинхронно переключает ветку с суммированием покинутой (как /compact).
func (a *fsApp) switchBranch(sid, entryID string) {
	system, err := a.rt.NewAgentSystem(nil)
	if err != nil {
		a.addError(err)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	a.running = true
	a.cancelled = false
	a.scroll = 0
	a.runQueue = nil
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		summary, err := system.SwitchBranch(ctx, sid, entryID, true)
		res := turnResult{branchSwitch: &branchSwitchResult{sessionID: sid, summary: summary, err: err}}
		select {
		case a.done <- sessionDone{sid: sid, res: res}:
		case <-a.quitCh:
		}
	}()
}

// finishBranchSwitchFor завершает асинхронное переключение ветки: обновляет
// сессию (только активную) и показывает статус/сводку покинутой ветки.
func (a *fsApp) finishBranchSwitchFor(active, cancelled bool, st runState, res *branchSwitchResult) {
	if res.err != nil {
		if cancelled && (errors.Is(res.err, context.Canceled) || isCancelMessage(res.err.Error())) {
			*st.blocks = append(*st.blocks, block{kind: blockPlain, text: a.tr("tui.status.turnCancelled")})
			return
		}
		a.appendErrorBlock(st.blocks, res.err)
		return
	}
	if active {
		if updated, err := a.rt.Storage.GetSession(res.sessionID); err == nil && updated != nil {
			a.current = updated
		}
	}
	summary := strings.TrimSpace(res.summary)
	text := a.tr("tui.tree.switched")
	if summary != "" {
		text = a.tr("tui.tree.switchedSummarized")
	}
	if active {
		a.status = text
	}
	*st.blocks = append(*st.blocks, block{kind: blockPlain, text: text})
	if summary != "" {
		*st.blocks = append(*st.blocks, block{kind: blockPlain, text: a.tr("tui.tree.summaryNote", summary)})
	}
}

// sessionFilterError — ошибка разбора фильтра /sessions (токен и признак пропущенного значения).
type sessionFilterError struct {
	token        string
	missingValue bool
}

func (e *sessionFilterError) Error() string { return e.token }

// formatSessionFilterError — локализованный текст ошибки фильтра /sessions.
func formatSessionFilterError(err error, lang string) string {
	usage := i18n.T(lang, "tui.sessions.usage")
	var fe *sessionFilterError
	if errors.As(err, &fe) && fe.missingValue {
		return i18n.T(lang, "tui.sessions.error.value", fe.token, usage)
	}
	return i18n.T(lang, "tui.sessions.error.flag", err.Error(), usage)
}

// parseSessionFilter разбирает аргументы фильтра /sessions:
// пары --workspace/--project/--task (через пробел или «=»).
func parseSessionFilter(arg string) (storage.SessionFilter, error) {
	var f storage.SessionFilter
	fields := strings.Fields(arg)
	for i := 0; i < len(fields); i++ {
		tok := fields[i]
		name, value, has := strings.Cut(tok, "=")
		switch name {
		case "--workspace", "--project", "--task":
			if !has {
				if i+1 >= len(fields) {
					return f, &sessionFilterError{token: tok, missingValue: true}
				}
				next := fields[i+1]
				if strings.TrimSpace(next) == "" || strings.HasPrefix(next, "--") {
					return f, &sessionFilterError{token: tok, missingValue: true}
				}
				i++
				value = next
			}
			if strings.TrimSpace(value) == "" {
				return f, &sessionFilterError{token: tok, missingValue: true}
			}
			switch name {
			case "--workspace":
				f.Workspace = value
			case "--project":
				f.Project = value
			case "--task":
				f.Task = value
			}
		default:
			return f, &sessionFilterError{token: tok}
		}
	}
	return f, nil
}

// newSessionPickerValue — служебное значение первой строки пикера /sessions.
const newSessionPickerValue = "__new__"

// cmdSessions: подкоманды new (новая сессия) и import <path> (импорт JSONL);
// с голым одиночным аргументом (не --флагом) — переключиться на сессию по id;
// без аргумента или с фильтрами — открыть список сессий, выбор в котором
// открывает меню действий (открыть, переименовать, удалить, отмена); в
// нефильтрованном списке первая строка — «＋ New session…».
func (a *fsApp) cmdSessions(arg string) {
	trimmed := strings.TrimSpace(arg)
	first, rest, _ := strings.Cut(trimmed, " ")
	rest = strings.TrimSpace(rest)
	switch strings.ToLower(first) {
	case "new":
		if rest == "" {
			a.cmdNew()
			return
		}
		a.addBlock(block{kind: blockError, text: a.tr("tui.sessions.newUsage")})
		return
	case "import":
		a.cmdImport(rest)
		return
	}
	// Голый одиночный токен — id сессии для переключения; многословный ввод
	// (например, «foo bar») уходит в разбор фильтров и даёт usage-ошибку.
	if trimmed != "" && !strings.HasPrefix(trimmed, "--") && !strings.ContainsAny(trimmed, " \t") {
		a.useSession(trimmed)
		return
	}
	var sessions []storage.Session
	var err error
	filtered := trimmed != ""
	if filtered {
		filter, perr := parseSessionFilter(trimmed)
		if perr != nil {
			a.addBlock(block{kind: blockError, text: formatSessionFilterError(perr, a.lang)})
			return
		}
		sessions, err = a.rt.Storage.SearchSessions(filter)
	} else {
		sessions, err = a.rt.Storage.ListSessions()
	}
	if err != nil {
		a.addError(err)
		return
	}
	if filtered && len(sessions) == 0 {
		a.addBlock(block{kind: blockPlain, text: a.tr("tui.sessionsNotFound")})
		return
	}
	// Та же сортировка, что в переключателе Alt+S: waiting → running → остальные.
	sessions = a.orderSessionsForPicker(sessions)
	items := make([]selectItem, 0, len(sessions)+1)
	if !filtered {
		items = append(items, selectItem{
			Label: a.tr("tui.sessions.newRow"),
			Desc:  a.tr("tui.sessions.newRowDesc"),
			Value: newSessionPickerValue,
		})
	}
	for _, s := range sessions {
		items = append(items, a.sessionPickItem(s))
	}
	d := newSelectDialog(a.tr("tui.dlg.sessions.title"), items, a.th, a.lang)
	d.hint = a.tr("tui.sessions.pickerHint")
	d.searchHint = a.tr("tui.sessions.searchHint")
	d.onCtrlE = func(d *selectDialog) {
		it, ok := d.Selected()
		if !ok || it.Value == newSessionPickerValue || strings.TrimSpace(it.Value) == "" {
			return
		}
		a.openSessionDataMenu(it.Value, func() { a.cmdSessions(trimmed) })
	}
	a.openDialog(d, a.onSessionPicked)
}

// sessionTimeLabel — локальное время последней активности сессии «2006-01-02 15:04».
func sessionTimeLabel(ts string) string { return revertTimeLabel(ts) }

// sessionCardLinks — строка связей сессии для карточки: project / workspace /
// paths (эффективные пути сессии) / task; пусто — «—».
func sessionCardLinks(store *storage.Store, s storage.Session) string {
	parts := make([]string, 0, 4)
	if projects := sessionLinkedProjects(s); len(projects) > 0 {
		parts = append(parts, "project: "+strings.Join(projects, ", "))
	}
	if len(s.WorkspaceNames) > 0 {
		parts = append(parts, "workspace: "+strings.Join(s.WorkspaceNames, ", "))
	}
	paths := s.Workspaces
	if store != nil {
		if eff, err := store.EffectiveWorkspaces(s.ID); err == nil && len(eff) > 0 {
			paths = eff
		}
	}
	if len(paths) > 0 {
		parts = append(parts, "paths: "+strings.Join(paths, "; "))
	}
	var linkedTask *storage.Task
	if store != nil {
		if task, _, err := store.TaskForSession(s.ID); err == nil {
			linkedTask = task
		}
	}
	if s.TaskID != "" || linkedTask != nil {
		label := s.TaskID
		if linkedTask != nil {
			if linkedTask.Title != "" {
				label = linkedTask.Title
			} else {
				label = linkedTask.ID
			}
			if linkedTask.Source != "" {
				ref := linkedTask.Source
				if linkedTask.SourceRef != "" {
					ref += ":" + linkedTask.SourceRef
				}
				label = ref + " " + label
			}
		}
		parts = append(parts, "task: "+label)
	}
	if len(parts) == 0 {
		return "—"
	}
	return cleanSingleLine(strings.Join(parts, " · "))
}

// appendItemLine добавляет « · extra» в конец последней дополнительной строки
// элемента (Sub), либо в Desc, если Sub пуст.
func appendItemLine(it selectItem, extra string) selectItem {
	extra = strings.TrimSpace(extra)
	if extra == "" {
		return it
	}
	if len(it.Sub) > 0 {
		sub := append([]string(nil), it.Sub...)
		last := strings.TrimSpace(sub[len(sub)-1])
		if last != "" {
			last += " · "
		}
		sub[len(sub)-1] = last + extra
		it.Sub = sub
		return it
	}
	desc := strings.TrimSpace(it.Desc)
	if desc != "" {
		desc += " · "
	}
	it.Desc = desc + extra
	return it
}

// sessionArgItem — элемент попапа аргументов /sessions <id>: прежний
// однострочный вид «[маркер] <id> — <title>» с описанием (роль, время, связи).
func (a *fsApp) sessionArgItem(s storage.Session) ArgItem {
	label := s.ID + " — " + s.Title
	desc := fmt.Sprintf("%s · %s", s.Role, s.UpdatedAt)
	if links := sessionLinksText(a.rt.Storage, s); links != "" {
		desc += " · " + links
	}
	switch a.sessionActivityKind(s.ID) {
	case storage.ActivityWaiting:
		label = a.tr("tui.sessions.waitingLabel", label)
		desc += " · " + a.tr("tui.sessions.waitingDesc")
	case storage.ActivityRunning:
		label = a.tr("tui.sessions.runningLabel", label)
		desc += " · " + a.tr("tui.sessions.runningDesc")
	}
	return ArgItem{Value: s.ID, Label: label, Desc: desc}
}

// sessionItem — карточка сессии (3 строки): заголовок и время последней
// активности; связи (проект/workspace/пути/задача); id и роль.
func sessionItem(store *storage.Store, s storage.Session) selectItem {
	title := s.Title
	if strings.TrimSpace(title) == "" {
		title = s.ID
	}
	label := title
	if ts := sessionTimeLabel(s.UpdatedAt); ts != "" {
		label += " · " + ts
	}
	return selectItem{
		Label: label,
		Value: s.ID,
		Sub: []string{
			sessionCardLinks(store, s),
			fmt.Sprintf("id: %s · %s", s.ID, s.Role),
		},
	}
}

// requireSession возвращает id активной сессии или добавляет ошибку об отсутствии сессии.
func (a *fsApp) requireSession(key string) (string, bool) {
	if a.current == nil {
		a.addBlock(block{kind: blockError, text: a.tr(key)})
		return "", false
	}
	return a.current.ID, true
}

// cmdProject: без аргумента — переключаемый список проектов сессии; с
// аргументом list | <name> | rm <name> | none (-).
func (a *fsApp) cmdProject(arg string) {
	id, ok := a.requireSession("tui.project.noSession")
	if !ok {
		return
	}
	arg = strings.TrimSpace(arg)
	if arg == "" {
		a.openProjectTogglePicker(id)
		return
	}
	a.applyProjectCommand(id, arg)
}

// applyProjectCommand разбирает аргументы /project и /session project.
func (a *fsApp) applyProjectCommand(id, arg string) {
	arg = strings.TrimSpace(arg)
	sub, rest, _ := strings.Cut(arg, " ")
	rest = strings.TrimSpace(rest)
	switch {
	case strings.EqualFold(arg, "list"):
		a.showProjectLinks(id)
	case strings.EqualFold(arg, "none") || arg == "-":
		a.detachAllSessionProjects(id)
	case strings.EqualFold(sub, "rm"):
		if rest == "" {
			a.addBlock(block{kind: blockError, text: a.tr("tui.project.usage")})
			return
		}
		a.removeSessionProject(id, rest)
	default:
		a.attachSessionProject(id, arg)
	}
}

func (a *fsApp) projectStatusOK(text string) {
	a.status = text
	a.addBlock(block{kind: blockPlain, text: text})
}

func (a *fsApp) attachSessionProject(id, name string) {
	updated, err := a.rt.Storage.AddSessionProject(id, name)
	if err != nil {
		a.addError(err)
		return
	}
	if updated != nil {
		a.current = updated
	}
	linked := name
	if updated != nil {
		linked = strings.Join(sessionLinkedProjects(*updated), ", ")
	}
	a.projectStatusOK(a.tr("tui.project.selected", linked))
}

func (a *fsApp) removeSessionProject(id, name string) {
	updated, removed, err := a.rt.Storage.RemoveSessionProject(id, name)
	if err != nil {
		a.addError(err)
		return
	}
	if updated != nil {
		a.current = updated
	}
	if !removed {
		a.addBlock(block{kind: blockError, text: a.tr("tui.project.notLinked", name)})
		return
	}
	a.projectStatusOK(a.tr("tui.project.removed", name))
}

func (a *fsApp) detachAllSessionProjects(id string) {
	updated, err := a.rt.Storage.SetSessionProjects(id, nil)
	if err != nil {
		a.addError(err)
		return
	}
	if updated != nil {
		a.current = updated
	}
	a.projectStatusOK(a.tr("tui.project.detachedAll"))
}

func (a *fsApp) showProjectLinks(id string) {
	s, err := a.rt.Storage.GetSession(id)
	if err != nil {
		a.addError(err)
		return
	}
	if s == nil {
		a.addError(fmt.Errorf("%s", a.tr("tui.sessionNotFound", id, a.rt.SnapshotSettings().Primary)))
		return
	}
	a.current = s
	a.openInfo(a.tr("tui.dlg.project.select.title"), FormatProjectLinks(a.rt.Storage, *s, a.lang))
}

// openProjectTogglePicker открывает список проектов сессии с маркерами [x]/[ ]
// и повторно открывает его после каждого изменения.
func (a *fsApp) openProjectTogglePicker(id string) {
	s, err := a.rt.Storage.GetSession(id)
	if err != nil {
		a.addError(err)
		return
	}
	if s == nil {
		a.addError(fmt.Errorf("%s", a.tr("tui.sessionNotFound", id, a.rt.SnapshotSettings().Primary)))
		return
	}
	a.current = s
	choices := sessionProjectChoices(a.rt.Storage, *s)
	if len(choices) == 0 {
		a.addBlock(block{kind: blockPlain, text: a.tr("tui.project.emptyHint")})
		return
	}
	linked := sessionLinkedProjects(*s)
	linkedSet := make(map[string]bool, len(linked))
	for _, name := range linked {
		linkedSet[strings.ToLower(name)] = true
	}
	items := make([]selectItem, 0, len(choices)+2)
	for _, p := range choices {
		mark := "[ ]"
		if linkedSet[strings.ToLower(p.Name)] {
			mark = "[x]"
		}
		items = append(items, selectItem{
			Label: mark + " " + p.Name,
			Desc:  projectDescWithArchived(p, a.lang),
			Value: "toggle:" + p.Name,
		})
	}
	items = append(items,
		selectItem{Label: a.tr("tui.project.detachAll"), Desc: a.tr("tui.project.detachAllDesc"), Value: "detach_all"},
		selectItem{Label: a.tr("tui.session.action.close"), Desc: a.tr("tui.session.action.closeDesc"), Value: ""},
	)
	a.openSelect(a.tr("tui.dlg.project.select.title"), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" {
			return
		}
		if res.Value == "detach_all" {
			a.detachAllSessionProjects(id)
			a.openProjectTogglePicker(id)
			return
		}
		name, ok := strings.CutPrefix(res.Value, "toggle:")
		if !ok {
			return
		}
		if linkedSet[strings.ToLower(name)] {
			updated, removed, err := a.rt.Storage.RemoveSessionProject(id, name)
			if err != nil {
				a.addError(err)
				a.openProjectTogglePicker(id)
				return
			}
			if updated != nil {
				a.current = updated
			}
			if removed {
				a.projectStatusOK(a.tr("tui.project.removed", name))
			}
		} else {
			updated, err := a.rt.Storage.AddSessionProject(id, name)
			if err != nil {
				a.addError(err)
				a.openProjectTogglePicker(id)
				return
			}
			if updated != nil {
				a.current = updated
				a.projectStatusOK(a.tr("tui.project.selected", strings.Join(sessionLinkedProjects(*updated), ", ")))
			}
		}
		a.openProjectTogglePicker(id)
	})
}

// normalizeWorkspaceDisplay возвращает абсолютный очищенный путь для показа в статусе.
func normalizeWorkspaceDisplay(raw string) string {
	raw = strings.TrimSpace(raw)
	if abs, err := filepath.Abs(raw); err == nil {
		return filepath.Clean(abs)
	}
	return raw
}

// cmdWorkspace: без аргумента — переключаемый список named workspaces сессии;
// с аргументом list | add <name|dir> | rm <name|dir> | favorite add|rm|list.
func (a *fsApp) cmdWorkspace(arg string) {
	arg = strings.TrimSpace(arg)
	if arg != "" && !strings.EqualFold(arg, "list") {
		sub, rest, _ := strings.Cut(arg, " ")
		if strings.EqualFold(sub, "favorite") || strings.EqualFold(sub, "favorites") {
			a.cmdFavorite(strings.TrimSpace(rest))
			return
		}
	}
	id, ok := a.requireSession("tui.workspace.noSession")
	if !ok {
		return
	}
	if arg == "" {
		a.openWorkspaceTogglePicker(id)
		return
	}
	if strings.EqualFold(arg, "list") {
		a.showWorkspaceInfo(id)
		return
	}
	sub, rest, _ := strings.Cut(arg, " ")
	rest = strings.TrimSpace(rest)
	switch strings.ToLower(sub) {
	case "add":
		if rest == "" {
			a.addBlock(block{kind: blockError, text: a.tr("tui.workspace.usage")})
			return
		}
		a.addSessionWorkspaceArg(id, rest)
	case "rm":
		if rest == "" {
			a.addBlock(block{kind: blockError, text: a.tr("tui.workspace.usage")})
			return
		}
		a.removeSessionWorkspaceArg(id, rest)
	default:
		a.addBlock(block{kind: blockError, text: a.tr("tui.workspace.usage")})
	}
}

func (a *fsApp) workspaceStatusOK(text string) {
	a.status = text
	a.addBlock(block{kind: blockPlain, text: text})
}

// addSessionWorkspaceArg привязывает named workspace (если имя есть в registry)
// или сырой каталог; общая логика /workspace add и /session workspace add.
func (a *fsApp) addSessionWorkspaceArg(id, arg string) {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		a.addBlock(block{kind: blockError, text: a.tr("tui.workspace.usage")})
		return
	}
	ws, err := a.rt.Storage.GetWorkspace(arg)
	if err != nil {
		a.addError(err)
		return
	}
	if ws != nil {
		updated, err := a.rt.Storage.AddSessionWorkspaceName(id, arg)
		if err != nil {
			a.addError(err)
			return
		}
		if updated != nil {
			a.current = updated
		}
		a.workspaceStatusOK(a.tr("tui.workspace.nameAdded", arg))
		return
	}
	updated, err := a.rt.Storage.AddSessionWorkspace(id, arg)
	if err != nil {
		a.addError(err)
		return
	}
	if updated != nil {
		a.current = updated
	}
	a.workspaceStatusOK(a.tr("tui.workspace.added", normalizeWorkspaceDisplay(arg)))
}

// removeSessionWorkspaceArg отвязывает named workspace (если он привязан) или
// сырой каталог; общая логика /workspace rm и /session workspace rm.
func (a *fsApp) removeSessionWorkspaceArg(id, arg string) {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		a.addBlock(block{kind: blockError, text: a.tr("tui.workspace.usage")})
		return
	}
	session, err := a.rt.Storage.GetSession(id)
	if err != nil {
		a.addError(err)
		return
	}
	if session != nil && containsName(session.WorkspaceNames, arg) {
		updated, removed, err := a.rt.Storage.RemoveSessionWorkspaceName(id, arg)
		if err != nil {
			a.addError(err)
			return
		}
		if updated != nil {
			a.current = updated
		}
		if !removed {
			a.addBlock(block{kind: blockError, text: a.tr("tui.workspace.notAttached", arg)})
			return
		}
		a.workspaceStatusOK(a.tr("tui.workspace.nameRemoved", arg))
		return
	}
	updated, removed, err := a.rt.Storage.RemoveSessionWorkspace(id, arg)
	if err != nil {
		a.addError(err)
		return
	}
	if updated != nil {
		a.current = updated
	}
	if !removed {
		a.addBlock(block{kind: blockError, text: a.tr("tui.workspace.notAttached", arg)})
		return
	}
	a.workspaceStatusOK(a.tr("tui.workspace.removed", arg))
}

// containsName проверяет наличие имени в списке без учёта регистра (имена проектов/workspace).
func containsName(list []string, name string) bool {
	for _, item := range list {
		if strings.EqualFold(item, name) {
			return true
		}
	}
	return false
}

func (a *fsApp) detachAllSessionWorkspaces(id string) {
	if _, err := a.rt.Storage.SetSessionWorkspaces(id, nil); err != nil {
		a.addError(err)
		return
	}
	updated, err := a.rt.Storage.SetSessionWorkspaceNames(id, nil)
	if err != nil {
		a.addError(err)
		return
	}
	if updated != nil {
		a.current = updated
	}
	a.workspaceStatusOK(a.tr("tui.workspace.detachedAll"))
}

// openWorkspaceTogglePicker открывает переключаемый список named workspaces
// сессии; после каждого изменения список переоткрывается.
func (a *fsApp) openWorkspaceTogglePicker(id string) {
	session, err := a.rt.Storage.GetSession(id)
	if err != nil {
		a.addError(err)
		return
	}
	if session == nil {
		a.addError(fmt.Errorf("%s", a.tr("tui.sessionNotFound", id, a.rt.SnapshotSettings().Primary)))
		return
	}
	a.current = session
	choices := sessionWorkspaceChoices(a.rt.Storage, *session)
	linked := make(map[string]bool, len(session.WorkspaceNames))
	for _, name := range session.WorkspaceNames {
		linked[strings.ToLower(name)] = true
	}
	items := make([]selectItem, 0, len(choices)+4)
	for _, ws := range choices {
		mark := "[ ]"
		if linked[strings.ToLower(ws.Name)] {
			mark = "[x]"
		}
		desc := cleanSingleLine(ws.Path)
		if ws.Archived {
			desc += a.tr("tui.manage.archivedSuffix")
		}
		items = append(items, selectItem{
			Label: mark + " " + ws.Name,
			Desc:  desc,
			Value: "toggle:" + ws.Name,
		})
	}
	items = append(items,
		selectItem{Label: a.tr("tui.workspace.addDir"), Desc: a.tr("tui.workspace.addDirDesc"), Value: "add_dir"},
		selectItem{Label: a.tr("tui.workspace.detachAll"), Desc: a.tr("tui.workspace.detachAllDesc"), Value: "detach_all"},
		selectItem{Label: a.tr("tui.workspace.details"), Desc: a.tr("tui.workspace.detailsDesc"), Value: "details"},
		selectItem{Label: a.tr("tui.session.action.close"), Desc: a.tr("tui.session.action.closeDesc"), Value: ""},
	)
	a.openSelect(a.tr("tui.dlg.workspace.title"), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" {
			return
		}
		switch {
		case res.Value == "add_dir":
			a.openFolderPicker(a.tr("tui.workspace.addDirTitle"), a.workspacePickerStart(),
				func(picked string) {
					updated, err := a.rt.Storage.AddSessionWorkspace(id, picked)
					if err != nil {
						a.addError(err)
						a.openWorkspaceTogglePicker(id)
						return
					}
					if updated != nil {
						a.current = updated
					}
					a.workspaceStatusOK(a.tr("tui.workspace.added", normalizeWorkspaceDisplay(picked)))
					a.openWorkspaceTogglePicker(id)
				}, func() { a.openWorkspaceTogglePicker(id) })
		case res.Value == "detach_all":
			a.detachAllSessionWorkspaces(id)
			a.openWorkspaceTogglePicker(id)
		case res.Value == "details":
			a.showWorkspaceInfo(id)
		case strings.HasPrefix(res.Value, "toggle:"):
			name := strings.TrimPrefix(res.Value, "toggle:")
			if linked[strings.ToLower(name)] {
				updated, removed, err := a.rt.Storage.RemoveSessionWorkspaceName(id, name)
				if err != nil {
					a.addError(err)
					a.openWorkspaceTogglePicker(id)
					return
				}
				if updated != nil {
					a.current = updated
				}
				if removed {
					a.workspaceStatusOK(a.tr("tui.workspace.nameRemoved", name))
				}
			} else {
				updated, err := a.rt.Storage.AddSessionWorkspaceName(id, name)
				if err != nil {
					a.addError(err)
					a.openWorkspaceTogglePicker(id)
					return
				}
				if updated != nil {
					a.current = updated
				}
				a.workspaceStatusOK(a.tr("tui.workspace.nameAdded", name))
			}
			a.openWorkspaceTogglePicker(id)
		}
	})
}

func (a *fsApp) showWorkspaceInfo(id string) {
	session, err := a.rt.Storage.GetSession(id)
	if err != nil {
		a.addError(err)
		return
	}
	if session != nil {
		a.current = session
	}
	explicit := []string{}
	var names []string
	if a.current != nil {
		explicit = a.current.Workspaces
		names = a.current.WorkspaceNames
	}
	named := linkedWorkspaceEntries(a.rt.Storage, names)
	effective, err := a.rt.Storage.EffectiveWorkspaces(id)
	if err != nil {
		a.addError(err)
		return
	}
	content := FormatWorkspaces(explicit, named, effective, a.lang)
	if favs, ferr := a.rt.Storage.ListFavorites(); ferr == nil {
		content += "\n\n" + FormatFavorites(favs, a.lang)
	}
	a.openInfo(a.tr("tui.dlg.workspace.details.title"), content)
}

// cmdFavorite показывает избранные каталоги, добавляет или удаляет их (сессия не нужна).
func (a *fsApp) cmdFavorite(arg string) {
	arg = strings.TrimSpace(arg)
	if arg == "" || strings.EqualFold(arg, "list") {
		favs, err := a.rt.Storage.ListFavorites()
		if err != nil {
			a.addError(err)
			return
		}
		a.openInfo(a.tr("tui.dlg.favorite.title"), FormatFavorites(favs, a.lang))
		return
	}
	sub, rest, _ := strings.Cut(arg, " ")
	rest = strings.TrimSpace(rest)
	switch strings.ToLower(sub) {
	case "add":
		if rest == "" {
			a.addBlock(block{kind: blockError, text: a.tr("tui.favorite.usage")})
			return
		}
		added, err := a.rt.Storage.AddFavorite(rest)
		if err != nil {
			a.addError(err)
			return
		}
		text := a.tr("tui.favorite.added", added)
		a.status = text
		a.addBlock(block{kind: blockPlain, text: text})
	case "rm":
		if rest == "" {
			a.addBlock(block{kind: blockError, text: a.tr("tui.favorite.usage")})
			return
		}
		removed, err := a.rt.Storage.RemoveFavorite(rest)
		if err != nil {
			a.addError(err)
			return
		}
		if !removed {
			a.addBlock(block{kind: blockError, text: a.tr("tui.favorite.notFound", rest)})
			return
		}
		text := a.tr("tui.favorite.removed", rest)
		a.status = text
		a.addBlock(block{kind: blockPlain, text: text})
	default:
		a.addBlock(block{kind: blockError, text: a.tr("tui.favorite.usage")})
	}
}

// cmdTask привязывает задачу трекера (/task <source> <ref> [title...]) или отвязывает (/task none).
func (a *fsApp) cmdTask(arg string) {
	id, ok := a.requireSession("tui.task.noSession")
	if !ok {
		return
	}
	arg = strings.TrimSpace(arg)
	if arg == "" {
		a.addBlock(block{kind: blockError, text: a.tr("tui.task.usage")})
		return
	}
	if strings.EqualFold(arg, "none") {
		updated, err := a.rt.Storage.SetSessionTask(id, "")
		if err != nil {
			a.addError(err)
			return
		}
		if updated != nil {
			a.current = updated
		}
		text := a.tr("tui.task.detached")
		a.status = text
		a.addBlock(block{kind: blockPlain, text: text})
		return
	}
	fields := strings.Fields(arg)
	if len(fields) < 2 {
		a.addBlock(block{kind: blockError, text: a.tr("tui.task.usage")})
		return
	}
	source, ref := fields[0], fields[1]
	title := strings.Join(fields[2:], " ")
	task, err := a.rt.Storage.SetSessionTrackerTask(id, source, ref, title, "")
	if err != nil {
		a.addError(err)
		return
	}
	if updated, err := a.rt.Storage.GetSession(id); err == nil && updated != nil {
		a.current = updated
	}
	text := a.tr("tui.task.linked", task.Source, task.SourceRef, task.Title)
	a.status = text
	a.addBlock(block{kind: blockPlain, text: text})
}

// onSessionPicked: строка «＋ New session…» запускает старый /new (подтверждение
// и новая активная сессия), иначе открывает меню действий выбранной сессии.
func (a *fsApp) onSessionPicked(res DialogResult) {
	if !res.Accepted || res.Value == "" {
		return
	}
	if res.Value == newSessionPickerValue {
		a.cmdNew()
		return
	}
	a.openSessionActions(res.Value)
}

// openSessionByID переключает текущую сессию на существующую primary-сессию
// без сообщения об ошибке; false — сессия не найдена или не primary.
func (a *fsApp) openSessionByID(id string) bool {
	found := lookupPrimarySession(a.rt, id)
	if found == nil {
		return false
	}
	a.switchToSession(found, false)
	a.statusAfterSwitch("tui.status.sessionLoaded")
	a.addBlock(block{kind: blockPlain, text: a.tr("tui.sessionLoaded", found.ID, found.Title)})
	return true
}

// useSession переключает текущую сессию по id (проверка роли, перезагрузка
// транскрипта, текст в транскрипт/статус).
func (a *fsApp) useSession(id string) {
	found, err := a.rt.Storage.GetSession(id)
	if err != nil {
		a.addError(err)
		return
	}
	rs := a.rt.SnapshotSettings()
	if found == nil || rs.Roles == nil || !rs.Roles.IsPrimaryRole(found.Role) {
		a.addError(fmt.Errorf("%s", a.tr("tui.sessionNotFound", id, rs.Primary)))
		return
	}
	a.switchToSession(found, false)
	a.statusAfterSwitch("tui.status.sessionLoaded")
	a.addBlock(block{kind: blockPlain, text: a.tr("tui.sessionLoaded", found.ID, found.Title)})
}

// openSessionActions показывает действия для сессии из списка /sessions:
// использовать, переименовать, удалить, отмена.
func (a *fsApp) openSessionActions(id string) {
	found, err := a.rt.Storage.GetSession(id)
	if err != nil {
		a.addError(err)
		return
	}
	if found == nil {
		a.addError(fmt.Errorf("%s", a.tr("tui.sessionNotFound", id, a.rt.SnapshotSettings().Primary)))
		return
	}
	title := a.tr("tui.dlg.resume.actions.title", found.Title, found.ID)
	items := []selectItem{
		{Label: a.tr("tui.resume.action.use"), Desc: a.tr("tui.resume.action.useDesc"), Value: "use"},
		{Label: a.tr("tui.resume.action.rename"), Desc: a.tr("tui.resume.action.renameDesc"), Value: "rename"},
		{Label: a.tr("tui.resume.action.delete"), Desc: a.tr("tui.resume.action.deleteDesc"), Value: "delete"},
		{Label: a.tr("tui.resume.action.cancel"), Desc: a.tr("tui.resume.action.cancelDesc"), Value: "cancel"},
	}
	a.openSelect(title, items, func(res DialogResult) {
		if !res.Accepted {
			return
		}
		switch res.Value {
		case "use":
			a.useSession(id)
		case "rename":
			a.promptRenameSession(*found)
		case "delete":
			a.confirmDeleteSession(id)
		}
	})
}

// promptRenameSession запрашивает новое название сессии.
func (a *fsApp) promptRenameSession(s storage.Session) {
	a.openDialog(newInputDialog(
		a.tr("tui.dlg.resume.rename.title"), a.tr("tui.resume.rename.prompt"), s.Title, false, a.th, a.lang,
	), func(res DialogResult) {
		if !res.Accepted {
			return
		}
		a.renameSession(s.ID, res.Value)
	})
}

// renameSession очищает название и сохраняет его в хранилище.
func (a *fsApp) renameSession(id, raw string) {
	title := sanitizeSessionTitle(raw)
	if title == "" {
		text := a.tr("tui.name.empty")
		a.status = text
		a.addBlock(block{kind: blockError, text: text})
		return
	}
	if err := a.rt.Storage.RenameSession(id, title); err != nil {
		a.addError(err)
		return
	}
	if a.current != nil && a.current.ID == id {
		a.current.Title = title
		a.autoTitle = false
	}
	text := a.tr("tui.name.renamed", title)
	a.status = text
	a.addBlock(block{kind: blockPlain, text: text})
}

// confirmDeleteSession спрашивает подтверждение удаления (по умолчанию «Нет»).
func (a *fsApp) confirmDeleteSession(id string) {
	a.openConfirm(a.tr("tui.dlg.resume.delete.title"), a.tr("tui.resume.delete.question", id), func(res DialogResult) {
		if res.Value != "yes" {
			return
		}
		a.deleteSession(id)
	})
}

// deleteSession удаляет сессию с каскадом субагент-сессий; текущая сбрасывается,
// если удалена она сама или её удалил каскад (текущая больше не существует).
func (a *fsApp) deleteSession(id string) {
	deleted, err := a.rt.Storage.DeleteSession(id)
	if err != nil {
		a.addError(err)
		if !deleted {
			return
		}
	}
	if !deleted {
		a.addError(fmt.Errorf("%s", a.tr("tui.sessionNotFound", id, a.rt.SnapshotSettings().Primary)))
		return
	}
	// Удалённая сессия не должна продолжать работать в фоне.
	if rt := a.runs[id]; rt != nil {
		if rt.running && rt.cancel != nil {
			rt.cancelled = true
			rt.cancel()
		}
		delete(a.runs, id)
	}
	// Каскадно удалённые сессии: отменяем и убираем их фоновые runtime.
	a.purgeDeletedRuns()
	if a.current != nil {
		if a.current.ID == id {
			a.dropActiveRunForDeleted()
			a.resetSession()
		} else if found, getErr := a.rt.Storage.GetSession(a.current.ID); getErr != nil || found == nil {
			// Текущая сессия удалена каскадом: отменяем активный ход и не
			// сохраняем её runtime в runs при сбросе.
			a.dropActiveRunForDeleted()
			a.resetSession()
		}
	}
	text := a.tr("tui.resume.deleted", id)
	a.status = text
	a.addBlock(block{kind: blockPlain, text: text})
}

// defaultImportDir — каталог для относительного пути /import: как у /export,
// эффективный workspace сессии, если runtime workspace не задан явно, иначе runtime workspace.
func defaultImportDir(store *storage.Store, s *storage.Session, workspace string, workspaceExplicit bool) string {
	dir := strings.TrimSpace(workspace)
	if !workspaceExplicit && s != nil {
		if effective, err := store.EffectiveWorkspaces(s.ID); err == nil && len(effective) > 0 && strings.TrimSpace(effective[0]) != "" {
			dir = effective[0]
		}
	}
	if dir == "" && s != nil {
		if effective, err := store.EffectiveWorkspaces(s.ID); err == nil && len(effective) > 0 {
			dir = strings.TrimSpace(effective[0])
		}
	}
	if dir == "" {
		dir = strings.TrimSpace(workspace)
	}
	return dir
}

// resolveImportPath выбирает путь JSONL-импорта: абсолютный — как есть, относительный — от defaultImportDir.
func resolveImportPath(store *storage.Store, s *storage.Session, workspace string, workspaceExplicit bool, arg, lang string) (string, error) {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return "", errors.New(i18n.T(lang, "tui.import.usage"))
	}
	if filepath.IsAbs(arg) {
		return filepath.Clean(arg), nil
	}
	dir := defaultImportDir(store, s, workspace, workspaceExplicit)
	if dir == "" {
		return "", errors.New(i18n.T(lang, "tui.import.noWorkspace"))
	}
	return filepath.Join(dir, arg), nil
}

// importSessionFile импортирует сессию из ARES JSONL или внешнего формата (Pi JSONL,
// каталог Pi-сессий, OpenCode SQLite только чтение); возвращает импортированную
// сессию (только для основной роли и ровно одну — для переключения) и текст статуса.
func importSessionFile(rt *app.Runtime, current *storage.Session, arg, lang string) (*storage.Session, string, error) {
	path, err := resolveImportPath(rt.Storage, current, rt.Workspace, rt.Tctx.WorkspaceExplicit, arg, lang)
	if err != nil {
		return nil, "", err
	}
	if _, sessions, perr := sessionimport.ParseFile(path); perr == nil {
		return importExternalSessions(rt, sessions, lang)
	} else if !errors.Is(perr, sessionimport.ErrNotExternal) && !errors.Is(perr, fs.ErrNotExist) {
		return nil, "", perr
	}
	// ARES JSONL (прежний путь) — и для отсутствующего файла, чтобы сохранить текст ошибки чтения.
	imported, err := rt.Storage.ImportSessionFromJSONL(path)
	if err != nil {
		return nil, "", err
	}
	title := cleanSingleLine(imported.Title)
	importedID := cleanSingleLine(imported.ID)
	if rt.SnapshotSettings().Roles.IsPrimaryRole(imported.Role) {
		return imported, i18n.T(lang, "tui.import.done", title, importedID), nil
	}
	return nil, i18n.T(lang, "tui.import.doneOtherRole", title, importedID, cleanSingleLine(imported.Role)), nil
}

// importExternalSessions записывает разобранные внешние сессии через
// storage.ImportSessionData: роль — primary-роль ARES (default из Runtime.Primary или
// подсказка RoleHint, если это существующая primary-роль). Одна сессия → переключаемся;
// несколько → статус со списком без переключения.
func importExternalSessions(rt *app.Runtime, sessions []sessionimport.Session, lang string) (*storage.Session, string, error) {
	if len(sessions) == 0 {
		return nil, "", errors.New(i18n.T(lang, "tui.import.empty"))
	}
	rs := rt.SnapshotSettings()
	defaultRole := strings.TrimSpace(rs.Primary)
	if defaultRole == "" {
		defaultRole = "orchestrator_smart"
	}
	imported := make([]*storage.Session, 0, len(sessions))
	for _, sess := range sessions {
		role := defaultRole
		if hint := strings.TrimSpace(sess.RoleHint); hint != "" && rs.Roles != nil && rs.Roles.IsPrimaryRole(hint) {
			role = hint
		}
		header := storage.ImportHeader{Title: sess.Title, Role: role, Workspaces: sess.Workspaces}
		if !sess.CreatedAt.IsZero() {
			header.CreatedAt = sess.CreatedAt.UTC().Format(time.RFC3339Nano)
		}
		got, err := rt.Storage.ImportSessionData(header, sess.Messages)
		if err != nil {
			return nil, "", err
		}
		imported = append(imported, got)
	}
	if len(imported) == 1 {
		got := imported[0]
		title := cleanSingleLine(got.Title)
		importedID := cleanSingleLine(got.ID)
		if rs.Roles == nil || rs.Roles.IsPrimaryRole(got.Role) {
			return got, i18n.T(lang, "tui.import.done", title, importedID), nil
		}
		return nil, i18n.T(lang, "tui.import.doneOtherRole", title, importedID, cleanSingleLine(got.Role)), nil
	}
	lines := []string{i18n.T(lang, "tui.import.multiDone", len(imported))}
	for i, got := range imported {
		if i >= 5 {
			break
		}
		lines = append(lines, "  "+cleanSingleLine(got.ID)+" — "+cleanSingleLine(got.Title))
	}
	return nil, strings.Join(lines, "\n"), nil
}

// cmdImport импортирует сессию из JSONL-файла (ARES, Pi) или OpenCode DB; основная роль становится текущей.
func (a *fsApp) cmdImport(arg string) {
	imported, text, err := importSessionFile(a.rt, a.current, arg, a.lang)
	if err != nil {
		a.addError(err)
		return
	}
	if imported != nil {
		a.switchToSession(imported, false)
	}
	a.status = text
	a.addBlock(block{kind: blockPlain, text: text})
}

// clipboardWrite пишет текст в системный буфер обмена (подменяется в тестах).
var clipboardWrite = writeClipboard

// errNoClipboardUtility — платформенная утилита для буфера обмена не найдена.
var errNoClipboardUtility = errors.New("no clipboard utility found")

// clipboardError переводит ошибку записи в буфер в локализованный текст
// (без текста копируемого сообщения).
func clipboardError(err error, lang string) error {
	if errors.Is(err, errNoClipboardUtility) {
		return errors.New(i18n.T(lang, "tui.copy.noUtility"))
	}
	return fmt.Errorf("%s", i18n.T(lang, "tui.copy.failed", security.Redact(err.Error())))
}

// writeClipboard копирует текст в буфер обмена через платформенную утилиту.
func writeClipboard(text string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("cmd", "/c", "clip")
	case "darwin":
		cmd = exec.Command("pbcopy")
	default:
		for _, c := range []struct {
			name string
			args []string
		}{
			{"wl-copy", nil},
			{"xclip", []string{"-selection", "clipboard"}},
			{"xsel", []string{"--clipboard", "--input"}},
		} {
			if _, err := exec.LookPath(c.name); err == nil {
				cmd = exec.Command(c.name, c.args...)
				break
			}
		}
	}
	if cmd == nil {
		return errNoClipboardUtility
	}
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}

// lastAssistantMessage возвращает последний непустой ответ ассистента.
func lastAssistantMessage(msgs []llm.Message) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "assistant" && strings.TrimSpace(msgs[i].Content) != "" {
			return msgs[i].Content
		}
	}
	return ""
}

// cmdCopy копирует последний ответ ассистента текущей сессии в буфер обмена.
func (a *fsApp) cmdCopy() {
	id, ok := a.requireSession("tui.copy.noSession")
	if !ok {
		return
	}
	msgs, err := a.rt.Storage.GetMessages(id)
	if err != nil {
		a.addError(err)
		return
	}
	content := lastAssistantMessage(msgs)
	if content == "" {
		text := a.tr("tui.copy.empty")
		a.status = text
		a.addBlock(block{kind: blockError, text: text})
		return
	}
	if err := clipboardWrite(content); err != nil {
		a.addError(clipboardError(err, a.lang))
		return
	}
	note := a.tr("tui.copy.done")
	a.status = note
	a.addBlock(block{kind: blockPlain, text: note})
}

// cmdKnowledge открывает список заметок или результаты поиска в select-диалоге.
func (a *fsApp) cmdKnowledge(arg string) {
	store := knowledge.New(a.rt.SnapshotSettings().Config.KnowledgeDir)
	if arg == "" {
		notes, err := store.List()
		if err != nil {
			a.addError(err)
			return
		}
		if len(notes) == 0 {
			a.addBlock(block{kind: blockPlain, text: a.tr("tui.knowledgeEmpty")})
			return
		}
		items := make([]selectItem, 0, len(notes))
		for _, n := range notes {
			items = append(items, selectItem{
				Label: n.ID + " — " + n.Title,
				Desc:  strings.Join(n.Tags, ", ") + " · " + n.Updated,
				Value: n.ID,
			})
		}
		a.openSelect(a.tr("tui.dlg.knowledge.title"), items, a.onNotePicked)
		return
	}
	found, err := store.Search(arg, 10)
	if err != nil {
		a.addError(err)
		return
	}
	if len(found) == 0 {
		a.addBlock(block{kind: blockPlain, text: a.tr("tui.knowledgeNothing")})
		return
	}
	items := make([]selectItem, 0, len(found))
	for _, n := range found {
		items = append(items, selectItem{
			Label: n.ID + " — " + n.Title,
			Desc:  strings.Join(n.Tags, ", "),
			Value: n.ID,
		})
	}
	a.openSelect(a.tr("tui.dlg.knowledge.title"), items, a.onNotePicked)
}

// onNotePicked открывает выбранную заметку в info-диалоге.
func (a *fsApp) onNotePicked(res DialogResult) {
	if res.Value == "" {
		return
	}
	store := knowledge.New(a.rt.SnapshotSettings().Config.KnowledgeDir)
	note, err := store.Read(res.Value)
	if err != nil {
		a.addError(err)
		return
	}
	if note == nil {
		a.addBlock(block{kind: blockPlain, text: a.tr("tui.knowledgeNothing")})
		return
	}
	a.openInfo(a.tr("tui.dlg.note.title"), FormatNoteDetails(*note))
}

// startTurn запускает ход агента с блоком пользователя в транскрипте.
func (a *fsApp) startTurn(text string, images []llm.Image, imageNames []string) {
	a.startTurnWith(text, true, images, imageNames)
}

// startTurnWith запускает ход агента в отдельной горутине; события идут в канал.
// showUser=false — для очередного хода: блок пользователя уже добавлен при постановке в очередь.
// Возвращает false, если ход не удалось запустить (ошибка уже добавлена в транскрипт).
func (a *fsApp) startTurnWith(text string, showUser bool, images []llm.Image, imageNames []string) bool {
	if showUser {
		display := text
		for _, name := range imageNames {
			display += "\n" + a.tr("tui.image.block", name)
		}
		a.addBlock(block{kind: blockUser, text: display})
	}
	a.ensureSession()
	sessionID := a.sessionID()
	hadTask := a.current != nil && strings.TrimSpace(a.current.TaskID) != ""
	prep, err := a.rt.PrepareRun(sessionID, text, "manual", "", "", nil)
	if err != nil {
		a.addError(err)
		return false
	}
	if sessionID == "" {
		a.current = prep.Session
		a.status = a.tr("tui.status.sessionCreated")
		a.addBlock(block{kind: blockPlain, text: a.tr("tui.sessionCreated", prep.Session.ID, prep.Session.Title, prep.Task.ID)})
	} else {
		a.current = prep.Session
	}
	// Автосозданная сессия получает название из первой задачи (первого сообщения);
	// явное /name до первого сообщения снимает autoTitle и не перезаписывается.
	if a.autoTitle {
		if !hadTask && prep.Task != nil {
			if title := strings.TrimSpace(prep.Task.Title); title != "" {
				if renameErr := a.rt.Storage.RenameSession(prep.Session.ID, title); renameErr != nil {
					a.addError(renameErr)
				} else {
					prep.Session.Title = title
					a.current.Title = title
				}
			}
		}
		a.autoTitle = false
	}
	runRole := agent.RoleName(a.rt.SnapshotSettings().Primary)
	if a.current != nil && a.current.Role != "" {
		runRole = agent.RoleName(a.current.Role)
	}
	sid := a.current.ID
	a.scroll = 0
	a.subagents = nil
	a.refreshContextStats()
	if err := a.launchAgentTurn(sid, prep, runRole, images, a.activeRunState()); err != nil {
		a.addError(err)
		return false
	}
	return true
}

// isCancelMessage сообщает, что текст ошибки — отмена контекста.
func isCancelMessage(msg string) bool {
	m := strings.ToLower(msg)
	return strings.Contains(m, "context canceled") ||
		strings.Contains(m, "context cancelled") ||
		strings.Contains(m, "context deadline exceeded")
}

// finishShellFor показывает результат !команды в блоках сессии и дописывает его
// в активную сессию (сессия не создаётся, если её нет).
func (a *fsApp) finishShellFor(sid string, active bool, st runState, res *shellResult) {
	kind := blockToolResult
	if res.failed {
		kind = blockError
	}
	*st.blocks = append(*st.blocks, block{kind: kind, text: res.text})
	if sid == "" || a.rt == nil || a.rt.Storage == nil {
		return
	}
	content := "$ " + res.command + "\n\n" + res.text
	if err := a.rt.Storage.AddMessage(sid, llm.Message{Role: "user", Content: content}); err != nil {
		a.appendErrorBlock(st.blocks, err)
		return
	}
	if active {
		a.reloadCurrent()
	}
}

// hasUserBlock сообщает, что в транскрипте уже есть блок пользователя с этим текстом.
func (a *fsApp) hasUserBlock(text string) bool {
	return hasUserBlockIn(a.blocks, text)
}

// cancelTurn отменяет текущий ход АКТИВНОЙ сессии (Esc/Ctrl+C во время хода);
// фоновые сессии продолжают работу.
func (a *fsApp) cancelTurn() {
	if !a.running || a.cancel == nil {
		return
	}
	a.cancelled = true
	a.cancel()
	a.subagents = nil
	a.clearActiveQuestion()
	a.rejectSessionPermissions(a.sessionID())
	a.status = a.tr("tui.status.turnCancelled")
}
