package tui

import (
	"strings"
	"testing"

	"ares/internal/agent"
	"ares/internal/i18n"
	"ares/internal/term"
)

// footerPlain — текст футера активной сессии без SGR (ширина 200, чтобы ничего не обрезалось).
func footerPlain(a *fsApp) string {
	return stripSGR(a.footerLine(newRenderer(a.th, a.lang, 200), 200))
}

// drawFrame рисует кадр заданного размера и возвращает его строки (a.scr.prev).
func drawFrame(t *testing.T, a *fsApp, w, h int) []string {
	t.Helper()
	if mt, ok := a.term.(*memTerminal); ok {
		mt.w, mt.h = w, h
	}
	a.sizeInit = false
	a.scr.Resize(w, h)
	a.draw()
	frame := a.scr.prev
	if len(frame) != h {
		t.Fatalf("строк кадра = %d, want %d", len(frame), h)
	}
	for i, ln := range frame {
		if lw := StringWidth(ln); lw != w {
			t.Errorf("строка %d кадра шириной %d, want %d", i, lw, w)
		}
	}
	return frame
}

// TestFooterMinimalHintAndAgent: футер сокращён до трёх подсказок, показывает
// выбранного агента сессии; остальные хоткеи остались в help.keys.
func TestFooterMinimalHintAndAgent(t *testing.T) {
	const enHint = "Enter send · Shift+Enter newline · Ctrl+Enter queue/steer mode"
	const ruHint = "Enter отправить · Shift+Enter новая строка · Ctrl+Enter очередь/steer"
	if h := i18n.T("en", "tui.fs.hint"); h != enHint {
		t.Errorf("EN tui.fs.hint = %q, want %q", h, enHint)
	}
	if h := i18n.T("ru", "tui.fs.hint"); h != ruHint {
		t.Errorf("RU tui.fs.hint = %q, want %q", h, ruHint)
	}
	// Остальные хоткеи по-прежнему перечислены в справке F1/help.keys.
	for _, want := range []string{"Alt+S", "Alt+D", "Ctrl+O", "Ctrl+F", "Shift+Tab"} {
		if h := i18n.T("en", "tui.help.keys"); !strings.Contains(h, want) {
			t.Errorf("EN tui.help.keys без %q", want)
		}
	}

	a, _ := newMenuApp(t)
	footer := footerPlain(a)
	if !strings.Contains(footer, enHint) {
		t.Errorf("футер без подсказки %q: %q", enHint, footer)
	}
	if !strings.Contains(footer, "agent: orchestrator_smart") {
		t.Errorf("футер без выбранного агента: %q", footer)
	}
	for _, bad := range []string{
		"Alt+S", "Alt+D", "Ctrl+O", "Ctrl+F", "PgUp/PgDn", "Shift+Tab",
		"Tab complete", "mode: queue", "mode: steer", "working…",
	} {
		if strings.Contains(footer, bad) {
			t.Errorf("футер не должен содержать %q: %q", bad, footer)
		}
	}

	// RU-локализация футера.
	a.lang = "ru"
	a.tr = func(k string, args ...any) string { return i18n.T("ru", k, args...) }
	ruFooter := footerPlain(a)
	if !strings.Contains(ruFooter, "агент: orchestrator_smart") {
		t.Errorf("RU-футер без агента: %q", ruFooter)
	}
	if !strings.Contains(ruFooter, ruHint) {
		t.Errorf("RU-футер без подсказки %q: %q", ruHint, ruFooter)
	}
	a.lang = "en"
	a.tr = func(k string, args ...any) string { return i18n.T("en", k, args...) }

	// Сессия с ролью: футер показывает Session.Role, а не агента по умолчанию.
	s, err := a.rt.Storage.CreateSession("footer-role", "build", "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	a.current = &s
	footer = footerPlain(a)
	if !strings.Contains(footer, "agent: build") || strings.Contains(footer, "orchestrator_smart") {
		t.Errorf("футер сессии build: %q", footer)
	}
	// /agent (switchSessionAgent) сразу обновляет агента в футере.
	if !a.switchSessionAgent("plan") {
		t.Fatal("switchSessionAgent(plan) = false")
	}
	footer = footerPlain(a)
	if !strings.Contains(footer, "agent: plan") {
		t.Errorf("футер после /agent plan: %q", footer)
	}

	// Смена сессии: агент берётся из новой сессии.
	other, err := a.rt.Storage.CreateSession("footer-other", "build", "")
	if err != nil {
		t.Fatalf("CreateSession(other): %v", err)
	}
	a.useSession(other.ID)
	footer = footerPlain(a)
	if !strings.Contains(footer, "agent: build") || strings.Contains(footer, "agent: plan") {
		t.Errorf("футер после смены сессии: %q", footer)
	}
}

// TestFooterSubagentStatusLine: статусная строка работающих субагентов текущего
// хода активной сессии над футером, лимиты, очистка и сохранение при смене сессии.
func TestFooterSubagentStatusLine(t *testing.T) {
	a, _ := newMenuApp(t)
	s, err := a.rt.Storage.CreateSession("active", "orchestrator_smart", "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	a.current = &s
	a.running = true

	start := func(role agent.RoleName, desc, sid string) {
		a.handleEvent(agent.AgentEvent{
			Type: agent.EventSubagentStart, Role: agent.RoleOrchestratorSmart,
			Agent: role, Description: desc, SessionID: sid,
		})
	}
	end := func(role agent.RoleName, desc, sid string) {
		a.handleEvent(agent.AgentEvent{
			Type: agent.EventSubagentEnd, Role: agent.RoleOrchestratorSmart,
			Agent: role, Description: desc, SessionID: sid, OK: true,
		})
	}

	start(agent.RoleWorker, "Fix X", "child-1")
	if got := a.subagentsStatusText(); got != "subagents: worker: Fix X" {
		t.Fatalf("статус субагентов = %q", got)
	}
	frame := drawFrame(t, a, 100, 30)
	if f := stripSGR(frame[len(frame)-1]); !strings.Contains(f, "agent: orchestrator_smart") {
		t.Errorf("последняя строка не футер: %q", f)
	}
	if row := stripSGR(frame[len(frame)-2]); !strings.Contains(row, "subagents: worker: Fix X") {
		t.Errorf("строка над футером без статуса субагентов: %q", row)
	}
	bodyWithSub := a.bodyH

	// Второй параллельный субагент.
	start(agent.RoleExplore, "Аудит", "child-2")
	if got := a.subagentsStatusText(); got != "subagents: worker: Fix X · explore: Аудит" {
		t.Fatalf("статус двух субагентов = %q", got)
	}
	end(agent.RoleWorker, "Fix X", "child-1")
	if got := a.subagentsStatusText(); got != "subagents: explore: Аудит" {
		t.Fatalf("статус после завершения worker = %q", got)
	}
	// Завершение последнего субагента убирает строку и освобождает строку кадра.
	end(agent.RoleExplore, "Аудит", "child-2")
	if got := a.subagentsStatusText(); got != "" {
		t.Fatalf("статус после завершения всех = %q", got)
	}
	frame = drawFrame(t, a, 100, 30)
	if row := stripSGR(frame[len(frame)-2]); strings.Contains(row, "subagents:") {
		t.Errorf("строка субагентов осталась в кадре: %q", row)
	}
	if a.bodyH != bodyWithSub+1 {
		t.Errorf("bodyH после снятия строки субагентов = %d, want %d", a.bodyH, bodyWithSub+1)
	}

	// Лимит: не больше 4 позиций, остальные — «+N more».
	for i := 1; i <= 6; i++ {
		start(agent.RoleWorker, "d"+string(rune('0'+i)), "c"+string(rune('0'+i)))
	}
	wantLimit := "subagents: worker: d1 · worker: d2 · worker: d3 · worker: d4 · +2 more"
	if got := a.subagentsStatusText(); got != wantLimit {
		t.Fatalf("статус при 6 субагентах = %q, want %q", got, wantLimit)
	}
	for i := 1; i <= 6; i++ {
		end(agent.RoleWorker, "d"+string(rune('0'+i)), "c"+string(rune('0'+i)))
	}
	if got := a.subagentsStatusText(); got != "" {
		t.Fatalf("статус после завершения 6 = %q", got)
	}

	// Длинное описание режется до 40 рун.
	long := strings.Repeat("я", 60)
	start(agent.RoleWorker, long, "long-1")
	got := a.subagentsStatusText()
	if !strings.Contains(got, strings.Repeat("я", 40)) {
		t.Errorf("статус без обрезанного до 40 рун описания: %q", got)
	}
	if strings.Contains(got, strings.Repeat("я", 41)) {
		t.Errorf("описание не обрезано до 40 рун: %q", got)
	}
	end(agent.RoleWorker, long, "long-1")

	// Отмена активного хода сразу убирает строку субагентов.
	start(agent.RoleWorker, "Cancel me", "cancel-1")
	if a.subagentsStatusText() == "" {
		t.Fatal("статус субагентов пуст до отмены")
	}
	a.cancel = func() {}
	a.running = true
	a.cancelTurn()
	if got := a.subagentsStatusText(); got != "" {
		t.Errorf("после отмены хода статус субагентов = %q", got)
	}

	// Завершение хода очищает строку субагентов.
	a.cancel = func() {}
	a.running = true
	start(agent.RoleWorker, "Finish me", "finish-1")
	if a.subagentsStatusText() == "" {
		t.Fatal("статус субагентов пуст до завершения хода")
	}
	a.finishSessionTurn(sessionDone{sid: a.sessionID(), res: turnResult{}})
	if got := a.subagentsStatusText(); got != "" {
		t.Errorf("после завершения хода статус субагентов = %q", got)
	}

	// Смена сессии: статус сохраняется в фоновом runtime и восстанавливается.
	other, err := a.rt.Storage.CreateSession("other", "orchestrator_smart", "")
	if err != nil {
		t.Fatalf("CreateSession(other): %v", err)
	}
	activeID := a.sessionID()
	a.running = true
	a.cancel = func() {}
	start(agent.RoleWorker, "Keep me", "keep-1")
	a.useSession(other.ID)
	if got := a.subagentsStatusText(); got != "" {
		t.Errorf("в другой сессии статус субагентов = %q", got)
	}
	frame = drawFrame(t, a, 100, 30)
	if row := stripSGR(frame[len(frame)-2]); strings.Contains(row, "subagents:") {
		t.Errorf("в другой сессии строка субагентов осталась: %q", row)
	}
	a.useSession(activeID)
	if got := a.subagentsStatusText(); got != "subagents: worker: Keep me" {
		t.Errorf("после возврата статус субагентов = %q", got)
	}

	// Диалог поверх кадра со строкой субагентов не ломает раскладку.
	a.openSelect("Pick", []selectItem{{Label: "x", Value: "x"}}, nil)
	frame = drawFrame(t, a, 100, 30)
	if len(frame) != 30 {
		t.Fatalf("кадр с диалогом: строк %d", len(frame))
	}
	if row := stripSGR(frame[len(frame)-2]); !strings.Contains(row, "subagents: worker: Keep me") {
		t.Errorf("строка субагентов под диалогом: %q", row)
	}
	a.handleKey(kKind(term.KeyEsc))
	if a.dlg != nil {
		t.Errorf("диалог не закрыт: %T", a.dlg)
	}

	// Фоновая сессия: её субагенты живут в runs[sid] и не попадают в активную строку.
	bgID := other.ID
	rt := a.runtimeFor(bgID)
	a.handleSessionEvent(sessionEvent{sid: bgID, ev: agent.AgentEvent{
		Type: agent.EventSubagentStart, Agent: agent.RoleWorker, Description: "bg", SessionID: "bg1",
	}})
	if len(rt.subagents) != 1 || rt.subagents[0].ID != "bg1" {
		t.Errorf("субагенты фоновой сессии = %+v", rt.subagents)
	}
	if got := a.subagentsStatusText(); got != "subagents: worker: Keep me" {
		t.Errorf("активная строка изменилась от фонового события: %q", got)
	}
	a.handleSessionEvent(sessionEvent{sid: bgID, ev: agent.AgentEvent{
		Type: agent.EventSubagentEnd, Agent: agent.RoleWorker, Description: "bg", SessionID: "bg1", OK: true,
	}})
	if len(rt.subagents) != 0 {
		t.Errorf("после завершения фонового субагента: %+v", rt.subagents)
	}

	// Короткие кадры: строка субагентов показывается, только когда кадр с ней
	// помещается (h >= 7+ctxH), иначе футер остаётся последней строкой кадра.
	end(agent.RoleWorker, "Keep me", "keep-1")
	start(agent.RoleWorker, "Short", "short-1")
	if got := a.subagentsStatusText(); got != "subagents: worker: Short" {
		t.Fatalf("статус субагентов перед короткими кадрами = %q", got)
	}
	hasSubagentRow := func(frame []string) bool {
		for _, ln := range frame {
			if strings.Contains(stripSGR(ln), "subagents:") {
				return true
			}
		}
		return false
	}

	// h=6: строки контекста и субагентов нет, футер виден и не обрезан.
	frame = drawFrame(t, a, 80, 6)
	if l := len(frame); l != 6 {
		t.Fatalf("кадр 80x6: строк %d", l)
	}
	if last := stripSGR(frame[5]); !strings.Contains(last, "agent: orchestrator_smart") {
		t.Errorf("кадр 80x6: последняя строка не футер: %q", last)
	}
	if hasSubagentRow(frame) {
		t.Errorf("кадр 80x6: строка субагентов не должна показываться: %q", frame)
	}
	if a.bodyH < 1 {
		t.Errorf("кадр 80x6: bodyH = %d, want >= 1", a.bodyH)
	}

	// h=7: строка контекста есть (ctxH=1), строка субагентов не помещается.
	frame = drawFrame(t, a, 80, 7)
	if last := stripSGR(frame[6]); !strings.Contains(last, "agent: orchestrator_smart") {
		t.Errorf("кадр 80x7: последняя строка не футер: %q", last)
	}
	if hasSubagentRow(frame) {
		t.Errorf("кадр 80x7: строка субагентов не должна показываться: %q", frame)
	}
	if row := stripSGR(frame[5]); !strings.Contains(row, "Context:") {
		t.Errorf("кадр 80x7: строка контекста не над футером: %q", row)
	}

	// h=8: ctxH=1 + subH=1 помещаются, строка субагентов над футером.
	frame = drawFrame(t, a, 80, 8)
	if row := stripSGR(frame[6]); !strings.Contains(row, "subagents: worker: Short") {
		t.Errorf("кадр 80x8: строка субагентов не над футером: %q", row)
	}
	if last := stripSGR(frame[7]); !strings.Contains(last, "agent: orchestrator_smart") {
		t.Errorf("кадр 80x8: последняя строка не футер: %q", last)
	}
	end(agent.RoleWorker, "Short", "short-1")
}
