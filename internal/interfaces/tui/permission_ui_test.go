package tui

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"ares/internal/i18n"
	"ares/internal/permissions"
	"ares/internal/term"
	"ares/internal/tools"
)

// permAskResult — результат вызова makeAskPermission в горутине.
type permAskResult struct {
	dec tools.PermissionDecision
	err error
}

// startPermissionCall запускает AskPermission-колбэк в горутиной и возвращает канальный
// результат (буфер 1) — так тесты проверяют реальный путь через канал запросов TUI.
func startPermissionCall(a *fsApp, sid string, ctx context.Context) (chan permAskResult, func(req tools.PermissionRequest)) {
	res := make(chan permAskResult, 1)
	ask := a.makeAskPermission(sid)
	return res, func(req tools.PermissionRequest) {
		go func() {
			d, err := ask(ctx, req)
			res <- permAskResult{dec: d, err: err}
		}()
	}
}

func awaitPermEvent(t *testing.T, a *fsApp) permissionEvent {
	t.Helper()
	select {
	case pe := <-a.permRequests:
		return pe
	case <-time.After(2 * time.Second):
		t.Fatal("timeout: запрос разрешения не пришёл в permRequests")
		return permissionEvent{}
	}
}

func awaitPermResult(t *testing.T, res chan permAskResult) permAskResult {
	t.Helper()
	select {
	case r := <-res:
		return r
	case <-time.After(2 * time.Second):
		t.Fatal("timeout: AskPermission не вернул решение")
		return permAskResult{}
	}
}

func TestPermissionDialogEscIsDeny(t *testing.T) {
	a, sa, _ := newParallelPair(t, &fakeLLM{reply: "x"})
	a.running = true
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	res, call := startPermissionCall(a, sa.ID, ctx)
	call(tools.PermissionRequest{Tool: "shell_exec", Role: "orchestrator_smart", Summary: "go test ./..."})
	pe := awaitPermEvent(t, a)
	a.handlePermissionEvent(pe)
	if a.dlg == nil {
		t.Fatal("диалог разрешения не открылся")
	}
	a.handleKey(kKind(term.KeyEsc))
	r := awaitPermResult(t, res)
	if r.dec != tools.PermissionDeny || r.err != nil {
		t.Fatalf("Esc: dec=%q err=%v, want deny, nil", r.dec, r.err)
	}
	if a.dlg != nil || a.dlgDone != nil {
		t.Errorf("после Esc диалог не закрыт: dlg=%T dlgDone!=nil=%v", a.dlg, a.dlgDone != nil)
	}
	if len(a.permQueue) != 0 {
		t.Errorf("очередь разрешений не пуста: %d", len(a.permQueue))
	}
}

func TestPermissionDialogCtrlCIsDeny(t *testing.T) {
	a, sa, _ := newParallelPair(t, &fakeLLM{reply: "x"})
	a.running = true
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	res, call := startPermissionCall(a, sa.ID, ctx)
	call(tools.PermissionRequest{Tool: "shell_exec", Role: "worker", Summary: "rm -rf x"})
	a.handlePermissionEvent(awaitPermEvent(t, a))
	if a.dlg == nil {
		t.Fatal("диалог разрешения не открылся")
	}
	a.handleKey(kKind(term.KeyCtrlC))
	r := awaitPermResult(t, res)
	if r.dec != tools.PermissionDeny || r.err != nil {
		t.Fatalf("Ctrl+C: dec=%q err=%v, want deny, nil", r.dec, r.err)
	}
	if a.dlg != nil {
		t.Error("после Ctrl+C диалог не закрыт")
	}
}

func TestPermissionDialogEnterOnceAndDownEnterSession(t *testing.T) {
	a, sa, _ := newParallelPair(t, &fakeLLM{reply: "x"})
	a.running = true
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Enter на первом пункте (по умолчанию) = Allow once.
	res, call := startPermissionCall(a, sa.ID, ctx)
	call(tools.PermissionRequest{Tool: "shell_exec", Role: "worker", Summary: "go vet ./..."})
	a.handlePermissionEvent(awaitPermEvent(t, a))
	if a.dlg == nil {
		t.Fatal("диалог разрешения не открылся (once)")
	}
	a.handleKey(kKind(term.KeyEnter))
	r := awaitPermResult(t, res)
	if r.dec != tools.PermissionOnce || r.err != nil {
		t.Fatalf("Enter: dec=%q err=%v, want once, nil", r.dec, r.err)
	}
	if a.dlg != nil || a.dlgDone != nil {
		t.Error("после выбора once диалог не закрыт/диалог-хвост остался")
	}

	// Down + Enter = Allow on session.
	res2, call2 := startPermissionCall(a, sa.ID, ctx)
	call2(tools.PermissionRequest{Tool: "shell_exec", Role: "worker", Summary: "go test ./..."})
	a.handlePermissionEvent(awaitPermEvent(t, a))
	if a.dlg == nil {
		t.Fatal("диалог разрешения не открылся (session)")
	}
	a.handleKey(kKind(term.KeyDown))
	a.handleKey(kKind(term.KeyEnter))
	r2 := awaitPermResult(t, res2)
	if r2.dec != tools.PermissionSession || r2.err != nil {
		t.Fatalf("Down+Enter: dec=%q err=%v, want session, nil", r2.dec, r2.err)
	}
	if want := i18n.T("en", "tui.perm.statusAllowedSession", "shell_exec"); a.status != want {
		t.Errorf("статус после session = %q, want %q", a.status, want)
	}
}

func TestPermissionDialogSummarySanitizedAndVisible(t *testing.T) {
	a, sa, _ := newParallelPair(t, &fakeLLM{reply: "x"})
	a.running = true
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	res, call := startPermissionCall(a, sa.ID, ctx)
	summary := "go test ./... \x1b[2J\n" + strings.Repeat("token=abc ", 40) + "ENDMARK"
	call(tools.PermissionRequest{Tool: "shell_exec", Role: "worker", Summary: summary})
	a.handlePermissionEvent(awaitPermEvent(t, a))
	d := openSelectDialog(t, a)
	lines := strings.Join(d.Render(100), "\n")
	if strings.Contains(lines, "\x1b[2J") || strings.Contains(lines, "\x1b") {
		t.Errorf("в отрисованном диалоге остались управляющие ESC-последовательности: %q", lines)
	}
	if !strings.Contains(lines, "go test ./...") {
		t.Errorf("сводка команды не видна в диалоге: %q", lines)
	}
	if !strings.Contains(lines, "Allow once") || !strings.Contains(lines, "Allow on this session") || !strings.Contains(lines, "Deny") {
		t.Errorf("пункты разрешения не видны: %q", lines)
	}
	if len(d.bodyLines) == 0 || len(d.bodyLines) > 8 {
		t.Errorf("bodyLines = %d, want 1..8 (перенос и лимит строк)", len(d.bodyLines))
	}
	a.handleKey(kKind(term.KeyEsc))
	_ = awaitPermResult(t, res)
}

func TestPermissionQueueTwoSessionsNoCrossTalk(t *testing.T) {
	a, sa, sb := newParallelPair(t, &fakeLLM{reply: "x"})
	a.running = true
	a.ensureRuns()
	a.runs[sb.ID] = &sessionRuntime{running: true}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	resA, callA := startPermissionCall(a, sa.ID, ctx)
	resB, callB := startPermissionCall(a, sb.ID, ctx)
	callA(tools.PermissionRequest{Tool: "shell_exec", Role: "orchestrator_smart", Summary: "echo A"})
	callB(tools.PermissionRequest{Tool: "shell_exec", Role: "orchestrator_smart", Summary: "echo B"})
	// События могут прийти в любом порядке — разложим по sid.
	evA, evB := awaitPermEventsBySID(t, a, 2)
	a.handlePermissionEvent(evA)
	a.handlePermissionEvent(evB)
	if len(a.permQueue) != 1 {
		t.Fatalf("очередь: want 1 ожидающий, got %d", len(a.permQueue))
	}
	// Первый открытый диалог — evA (порядок handlePermissionEvent), ответим session.
	if a.dlg == nil {
		t.Fatal("первый диалог не открыт")
	}
	a.handleKey(kKind(term.KeyDown))
	a.handleKey(kKind(term.KeyEnter))
	ra := awaitPermResult(t, resA)
	if ra.dec != tools.PermissionSession {
		t.Fatalf("A: dec=%q, want session", ra.dec)
	}
	// Автоматически открылся второй диалог (evB) — отвечаем deny.
	if a.dlg == nil {
		t.Fatal("второй диалог не открылся автоматически из очереди")
	}
	a.handleKey(kKind(term.KeyDown))
	a.handleKey(kKind(term.KeyDown))
	a.handleKey(kKind(term.KeyEnter))
	rb := awaitPermResult(t, resB)
	if rb.dec != tools.PermissionDeny {
		t.Fatalf("B: dec=%q, want deny", rb.dec)
	}
	if a.dlg != nil || len(a.permQueue) != 0 {
		t.Errorf("после обоих ответов: dlg=%T queue=%d", a.dlg, len(a.permQueue))
	}
}

// awaitPermEventsBySID забирает два события из permRequests и возвращает их по sid.
func awaitPermEventsBySID(t *testing.T, a *fsApp, n int) (permissionEvent, permissionEvent) {
	t.Helper()
	var evA, evB permissionEvent
	for i := 0; i < n; i++ {
		pe := awaitPermEvent(t, a)
		if strings.HasSuffix(pe.req.Summary, "A") {
			evA = pe
		} else if strings.HasSuffix(pe.req.Summary, "B") {
			evB = pe
		}
	}
	if evA.answer == nil || evB.answer == nil {
		t.Fatal("не получили оба события A/B")
	}
	return evA, evB
}

func TestPermissionStaleRequestDeniedWithoutDialog(t *testing.T) {
	a, sa, _ := newParallelPair(t, &fakeLLM{reply: "x"})
	// Сессия не running — запрос устаревшего/завершённого хода.
	a.current = &sa
	a.running = false
	answer := make(chan tools.PermissionDecision, 1)
	a.handlePermissionEvent(permissionEvent{sid: sa.ID, req: tools.PermissionRequest{Tool: "shell_exec"}, answer: answer})
	if a.dlg != nil {
		t.Errorf("устаревший запрос открыл диалог: %T", a.dlg)
	}
	if len(a.permQueue) != 0 {
		t.Errorf("устаревший запрос попал в очередь: %d", len(a.permQueue))
	}
	select {
	case d := <-answer:
		if d != tools.PermissionDeny {
			t.Errorf("устаревший запрос получил %q, want deny", d)
		}
	default:
		t.Error("устаревший запрос не получил немедленный deny")
	}
	// Несуществующая сессия — тоже deny без диалога.
	answer2 := make(chan tools.PermissionDecision, 1)
	a.handlePermissionEvent(permissionEvent{sid: "no-such-session", answer: answer2})
	select {
	case d := <-answer2:
		if d != tools.PermissionDeny {
			t.Errorf("несуществующая сессия получила %q, want deny", d)
		}
	default:
		t.Error("несуществующая сессия не получила немедленный deny")
	}
	if a.dlg != nil {
		t.Error("несуществующая сессия открыла диалог")
	}
}

func TestPermissionCancelTurnClosesDialogAndRejectsQueue(t *testing.T) {
	a, sa, sb := newParallelPair(t, &fakeLLM{reply: "x"})
	ctx, cancel := context.WithCancel(context.Background())
	a.running = true
	a.cancel = cancel
	a.ensureRuns()
	a.runs[sb.ID] = &sessionRuntime{running: true}
	ctxB, cancelB := context.WithCancel(context.Background())
	defer cancelB()
	resA, callA := startPermissionCall(a, sa.ID, ctx)
	resB, callB := startPermissionCall(a, sb.ID, ctxB)
	callA(tools.PermissionRequest{Tool: "shell_exec", Role: "orchestrator_smart", Summary: "echo cancel-A"})
	callB(tools.PermissionRequest{Tool: "shell_exec", Role: "orchestrator_smart", Summary: "echo cancel-B"})
	evA, evB := awaitPermEventsBySID(t, a, 2)
	a.handlePermissionEvent(evA)
	a.handlePermissionEvent(evB)
	if a.dlg == nil || len(a.permQueue) != 1 {
		t.Fatalf("до отмены: dlg=%v queue=%d", a.dlg != nil, len(a.permQueue))
	}
	a.cancelTurn()
	if a.dlg != nil {
		t.Errorf("отмена хода не закрыла открытый диалог разрешения: %T", a.dlg)
	}
	// Очередь фоновой сессии B сохраняется (cancelTurn отменяет только активную A);
	// следующий виток главного цикла открывает её диалог.
	if len(a.permQueue) != 1 {
		t.Fatalf("очередь после отмены активной A: want 1 (фоновая B), got %d", len(a.permQueue))
	}
	ra := awaitPermResult(t, resA)
	if ra.dec == tools.PermissionOnce || ra.dec == tools.PermissionSession {
		t.Fatalf("отменённый ход A получил разрешение: %q", ra.dec)
	}
	a.pumpPermissionDialog()
	if a.dlg == nil {
		t.Fatal("после pumpPermissionDialog диалог фоновой B не открылся")
	}
	a.handleKey(kKind(term.KeyDown))
	a.handleKey(kKind(term.KeyDown))
	a.handleKey(kKind(term.KeyEnter))
	rb := awaitPermResult(t, resB)
	if rb.dec != tools.PermissionDeny {
		t.Fatalf("B из очереди: dec=%q err=%v, want deny", rb.dec, rb.err)
	}
	if rb.err != nil {
		t.Errorf("очередь B должна получить deny без ошибки, err=%v", rb.err)
	}
	if a.dlg != nil || len(a.permQueue) != 0 {
		t.Errorf("после ответа B: dlg=%v queue=%d", a.dlg != nil, len(a.permQueue))
	}
}

func TestPermissionSettingsMenuSafePresetAndReadOnlyShell(t *testing.T) {
	a, _, _ := newParallelPair(t, &fakeLLM{reply: "x"})
	a.openSettingsMenu()
	d := openSelectDialog(t, a)
	found := false
	for _, it := range d.items {
		if it.Value == "permissions" {
			found = true
			if it.Label != i18n.T("en", "tui.settings.item.permissions") {
				t.Errorf("label permissions = %q", it.Label)
			}
		}
	}
	if !found {
		t.Fatal("в /settings нет пункта permissions")
	}
	// Выбираем пункт -> открывается меню «Разрешения».
	a.settingsPick("permissions")
	d = openSelectDialog(t, a)
	if d.Title() != i18n.T("en", "tui.perm.menuTitle") {
		t.Fatalf("заголовок меню разрешений = %q", d.Title())
	}
	if len(d.items) == 0 || d.items[0].Value != "safe_preset" {
		t.Fatalf("первый пункт меню = %+v, want safe_preset", d.items)
	}
	// Enter на safe_preset -> сохранение + живое применение + возврат в меню.
	a.handleKey(kKind(term.KeyEnter))
	if a.status != i18n.T("en", "tui.perm.saved") {
		t.Errorf("статус после пресета = %q", a.status)
	}
	p, err := a.rt.LoadPermissionsPolicy()
	if err != nil {
		t.Fatalf("LoadPermissionsPolicy: %v", err)
	}
	wantPreset := permissions.SafePreset().Normalized()
	if !reflect.DeepEqual(p, wantPreset) {
		t.Fatalf("сохранённая политика = %+v, want точный SafePreset %+v", p, wantPreset)
	}
	if got := a.rt.PermissionManager().Decide("self_reset", "worker", "s1", nil); got != permissions.ActionDeny {
		t.Errorf("safe preset не применился живо: self_reset=%s, want deny", got)
	}
	// Сейчас открыто обновлённое меню разрешений (после сохранения).
	if a.dlg == nil {
		t.Fatal("меню разрешений не открылось заново после сохранения")
	}
	// reset_default (индекс 1): Down, Enter -> пустая политика.
	a.handleKey(kKind(term.KeyDown))
	a.handleKey(kKind(term.KeyEnter))
	p, err = a.rt.LoadPermissionsPolicy()
	if err != nil {
		t.Fatalf("LoadPermissionsPolicy 2: %v", err)
	}
	if len(p.Rules) != 0 || p.ReadOnlyShell != "" {
		t.Errorf("после reset_default политика не пуста: %+v", p)
	}
	if got := a.rt.PermissionManager().Decide("shell_exec", "reviewer", "", map[string]any{"command": "ls"}); got != permissions.ActionAllow {
		t.Errorf("после reset_default reviewer shell = %s, want allow", got)
	}
	// ro_shell — третий пункт (индекс 2): Down, Down, Enter.
	a.handleKey(kKind(term.KeyDown))
	a.handleKey(kKind(term.KeyDown))
	a.handleKey(kKind(term.KeyEnter))
	ro := openSelectDialog(t, a)
	if ro.Title() != i18n.T("en", "tui.perm.roTitle") {
		t.Fatalf("заголовок read-only shell = %q", ro.Title())
	}
	// deny — третий пункт (индекс 2).
	a.handleKey(kKind(term.KeyDown))
	a.handleKey(kKind(term.KeyDown))
	a.handleKey(kKind(term.KeyEnter))
	p, err = a.rt.LoadPermissionsPolicy()
	if err != nil {
		t.Fatalf("LoadPermissionsPolicy 3: %v", err)
	}
	if p.ReadOnlyShell != permissions.ActionDeny {
		t.Fatalf("ReadOnlyShell = %q, want deny", p.ReadOnlyShell)
	}
	if got := a.rt.PermissionManager().Decide("shell_exec", "reviewer", "", map[string]any{"command": "ls"}); got != permissions.ActionDeny {
		t.Errorf("read_only_shell=deny не применился живо: %s", got)
	}
	if got := a.rt.PermissionManager().Decide("shell_exec", "worker", "", map[string]any{"command": "ls"}); got != permissions.ActionAllow {
		t.Errorf("read_only_shell=deny не должен влиять на worker: %s", got)
	}
}

func TestPermissionClearGrantsMenuItem(t *testing.T) {
	a, sa, _ := newParallelPair(t, &fakeLLM{reply: "x"})
	a.running = true
	if err := a.rt.SavePermissionsPolicy(permissions.Policy{Rules: []permissions.Rule{{Tool: "shell_exec", Action: permissions.ActionAsk}}}); err != nil {
		t.Fatalf("SavePermissionsPolicy: %v", err)
	}
	a.rt.PermissionManager().GrantSession(sa.ID, permissions.GrantKey("shell_exec", map[string]any{"command": "ls"}))
	if got := a.rt.PermissionManager().Decide("shell_exec", "worker", sa.ID, map[string]any{"command": "ls"}); got != permissions.ActionAllow {
		t.Fatalf("до сброса грант не действует: %s", got)
	}
	a.openPermissionsMenu(func() {})
	// clear_grants — 4-й пункт (индекс 3): Down x3 + Enter.
	for i := 0; i < 3; i++ {
		a.handleKey(kKind(term.KeyDown))
	}
	a.handleKey(kKind(term.KeyEnter))
	if got := a.rt.PermissionManager().Decide("shell_exec", "worker", sa.ID, map[string]any{"command": "ls"}); got != permissions.ActionAsk {
		t.Errorf("после clear_grants: %s, want ask", got)
	}
	if a.status != i18n.T("en", "tui.perm.grantsCleared") {
		t.Errorf("статус clear_grants = %q", a.status)
	}
}
