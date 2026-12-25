package tui

import (
	"strings"
	"testing"

	"ares/internal/agent"
)

// assertWidth проверяет, что все строки не шире width колонок.
func assertWidth(t *testing.T, lines []string, width int) {
	t.Helper()
	for i, ln := range lines {
		if w := StringWidth(ln); w > width {
			t.Errorf("строка %d шире %d (%d): %q", i, width, w, ln)
		}
	}
}

// TestRenderHeader: шапка содержит версию, провайдера/модель, workspace и сессию.
func TestRenderHeader(t *testing.T) {
	r := newRenderer(NewTheme("mono", nil), "en", 100)
	line := r.headerLine("v1.2.3", "openai", "test-model", "/work/ws", "sess-1")
	for _, want := range []string{"ARES v1.2.3", "openai/test-model", "workspace: /work/ws", "session: sess-1"} {
		if !strings.Contains(line, want) {
			t.Errorf("шапка без %q: %q", want, line)
		}
	}
	if w := StringWidth(line); w != 100 {
		t.Errorf("ширина шапки = %d, want 100", w)
	}
	ru := newRenderer(NewTheme("mono", nil), "ru", 80).headerLine("v1.2.3", "openai", "m", "/ws", "новая")
	if !strings.Contains(ru, "АРЭС v1.2.3") || !strings.Contains(ru, "сессия: новая") {
		t.Errorf("шапка (ru) = %q", ru)
	}
	// dev-версия и версия без ведущей v (через displayVersion).
	dev := newRenderer(NewTheme("mono", nil), "en", 100).headerLine(displayVersion(""), "openai", "m", "/ws", "s")
	if !strings.Contains(dev, "ARES dev ") || strings.Contains(dev, "ARES vdev") {
		t.Errorf("шапка dev = %q", dev)
	}
	if got := displayVersion("1.2.3"); got != "v1.2.3" {
		t.Errorf("displayVersion(1.2.3) = %q", got)
	}
	if got := displayVersion("v0.0.0.23"); got != "v0.0.0.23" {
		t.Errorf("displayVersion(v0.0.0.23) = %q", got)
	}
	if got := displayVersion("  dev  "); got != "dev" {
		t.Errorf("displayVersion(dev) = %q", got)
	}
	// Длинная шапка усекается по ширине.
	narrow := newRenderer(NewTheme("mono", nil), "en", 30).headerLine("v1.2.3", "openai", "test-model", "/work/ws", "sess-1")
	if w := StringWidth(narrow); w != 30 {
		t.Errorf("узкая шапка шириной %d: %q", w, narrow)
	}
	if !strings.Contains(narrow, "…") {
		t.Errorf("узкая шапка без усечения: %q", narrow)
	}
}

// TestRenderUserBlock: полоса «▌» и фон userBg, перенос по ширине.
func TestRenderUserBlock(t *testing.T) {
	th := NewTheme("dark", map[string]string{})
	r := newRenderer(th, "en", 30)
	lines := r.BlockLines(block{kind: blockUser, text: "hello world, this is a rather long user message"})
	if len(lines) < 2 {
		t.Fatalf("ожидался перенос: %q", lines)
	}
	assertWidth(t, lines, 30)
	for i, ln := range lines[:len(lines)-1] {
		if !strings.Contains(ln, "▌") {
			t.Errorf("строка %d без полосы: %q", i, ln)
		}
		if !strings.Contains(ln, "48;5;24") && !strings.Contains(ln, "48;2;") {
			t.Errorf("строка %d без фона userBg: %q", i, ln)
		}
	}
	mono := newRenderer(NewTheme("mono", nil), "en", 30)
	for _, ln := range mono.BlockLines(block{kind: blockUser, text: "привет"}) {
		if strings.Contains(ln, "\x1b[") {
			t.Errorf("mono-блок с SGR: %q", ln)
		}
	}
	if got := mono.BlockLines(block{kind: blockUser, text: "привет"}); !strings.Contains(got[0], "▌ привет") {
		t.Errorf("user-блок = %q", got[0])
	}
}

// TestRenderAssistantMarkdown: метка роли и markdown-минимум.
func TestRenderAssistantMarkdown(t *testing.T) {
	mono := newRenderer(NewTheme("mono", nil), "en", 60)
	text := "# Заголовок\nобычный текст с `код` и **жирным**\n- пункт один\n* пункт два\n```\ncode line\n```"
	lines := mono.BlockLines(block{kind: blockAssistant, role: agent.RoleOrchestrator, text: text})
	joined := strings.Join(lines, "\n")
	if !strings.Contains(lines[0], "[orchestrator]") {
		t.Errorf("нет метки роли: %q", lines[0])
	}
	if !strings.Contains(joined, "Заголовок") {
		t.Errorf("заголовок потерян:\n%s", joined)
	}
	if strings.Contains(joined, "# Заголовок") {
		t.Errorf("заголовок не оформлен:\n%s", joined)
	}
	if !strings.Contains(joined, "• пункт один") || !strings.Contains(joined, "• пункт два") {
		t.Errorf("список не оформлен:\n%s", joined)
	}
	if strings.Contains(joined, "`") || strings.Contains(joined, "**") {
		t.Errorf("инлайн-разметка не убрана:\n%s", joined)
	}
	if !strings.Contains(joined, "│ code line") {
		t.Errorf("блок кода не оформлен:\n%s", joined)
	}
	assertWidth(t, lines, 60)

	// С цветом: заголовок, инлайн-код и блок кода содержат SGR.
	dark := newRenderer(NewTheme("dark", map[string]string{}), "en", 60)
	colored := strings.Join(dark.BlockLines(block{kind: blockAssistant, role: agent.RoleWorker, text: text}), "\n")
	if !strings.Contains(colored, "\x1b[") {
		t.Errorf("цветной markdown без SGR:\n%s", colored)
	}
	if !strings.Contains(colored, "1m") {
		t.Errorf("**жирный** не стал жирным:\n%s", colored)
	}
}

// TestRenderAssistantFirstLineWidth: первая строка ответа ассистента несёт метку
// роли, поэтому её текст переносится на ширину метки уже остальных строк. Все
// строки остаются в пределах окна, а текст абзаца не теряется (раньше первая
// строка вылезала за окно и кадр резал её с «…»).
func TestRenderAssistantFirstLineWidth(t *testing.T) {
	const words = 30
	text := strings.Repeat("word ", words)
	for _, width := range []int{80, 60, 40, 20, 12} {
		for _, th := range []*Theme{NewTheme("mono", nil), NewTheme("dark", map[string]string{})} {
			r := newRenderer(th, "en", width)
			lines := r.BlockLines(block{kind: blockAssistant, role: agent.RoleOrchestrator, text: text})
			assertWidth(t, lines, width)
			joined := stripSGR(strings.Join(lines, "\n"))
			if n := strings.Count(joined, "word"); n != words {
				t.Errorf("ширина %d (%s): текст ответа потерян, слов %d, want %d:\n%s",
					width, th.Name, n, words, joined)
			}
			if width < 20 {
				continue // слишком узко для метки: она выносится отдельной строкой
			}
			if !strings.Contains(lines[0], "[orchestrator]") {
				t.Errorf("ширина %d (%s): первая строка без метки роли: %q", width, th.Name, lines[0])
			}
			if strings.Contains(joined, "…") {
				t.Errorf("ширина %d (%s): строка не влезла в кадр и усечена:\n%s", width, th.Name, joined)
			}
		}
	}
}

// TestRenderToolBlocks: «● name args» и «  ↳ result».
func TestRenderToolBlocks(t *testing.T) {
	r := newRenderer(NewTheme("dark", map[string]string{}), "en", 60)
	start := r.BlockLines(block{kind: blockToolStart, name: "self_read", args: `{"path":"a.go"}`})
	if len(start) == 0 || !strings.HasPrefix(strings.TrimLeft(stripSGR(start[0]), " "), "● self_read") {
		t.Errorf("tool_start = %q", start)
	}
	if !strings.Contains(start[0], `{"path":"a.go"}`) {
		t.Errorf("аргументы не показаны: %q", start[0])
	}
	res := r.BlockLines(block{kind: blockToolResult, text: "line1\nline2"})
	if len(res) < 2 {
		t.Fatalf("tool_result = %q", res)
	}
	if !strings.Contains(stripSGR(res[0]), "↳ line1") {
		t.Errorf("первая строка результата = %q", res[0])
	}
	if !strings.Contains(stripSGR(res[1]), "line2") {
		t.Errorf("вторая строка результата = %q", res[1])
	}
	assertWidth(t, start, 60)
	assertWidth(t, res, 60)
	// Длинный результат усечён.
	long := r.BlockLines(block{kind: blockToolResult, text: strings.Repeat("x", 1000)})
	assertWidth(t, long, 60)
}

// TestRenderEvents: subagent/done/error через i18n и цвета темы.
func TestRenderEvents(t *testing.T) {
	cases := []struct {
		name string
		lang string
		ev   agent.AgentEvent
		want []string
	}{
		{"done en", "en", agent.AgentEvent{Type: agent.EventDone, Role: agent.RoleOrchestrator, Steps: 2, StopReason: agent.StopFinal}, []string{"[orchestrator]", "done", "2"}},
		{"done ru", "ru", agent.AgentEvent{Type: agent.EventDone, Role: agent.RoleOrchestrator, Steps: 2, StopReason: agent.StopFinal}, []string{"[orchestrator]", "готово", "2"}},
		{"limit ru", "ru", agent.AgentEvent{Type: agent.EventDone, Role: agent.RoleWorker, Steps: 3, StopReason: agent.StopMaxSteps}, []string{"лимит шагов", "3"}},
		{"error en", "en", agent.AgentEvent{Type: agent.EventError, Role: agent.RoleWorker, Message: "boom"}, []string{"boom", "Error"}},
		{"subagent start", "en", agent.AgentEvent{Type: agent.EventSubagentStart, Role: agent.RoleOrchestrator, Agent: agent.RoleWorker, Description: "task", SessionID: "s1"}, []string{"delegate", "worker", "s1"}},
		{"subagent end", "en", agent.AgentEvent{Type: agent.EventSubagentEnd, Role: agent.RoleOrchestrator, Agent: agent.RoleReviewer, OK: true, StopReason: agent.StopFinal, SessionID: "s2"}, []string{"reviewer", "done", "s2"}},
		{"subagent error", "ru", agent.AgentEvent{Type: agent.EventSubagentEnd, Role: agent.RoleOrchestrator, Agent: agent.RoleWorker, OK: false, SessionID: "s3"}, []string{"ошибка", "неизвестно", "s3"}},
	}
	for _, tc := range cases {
		for _, th := range []*Theme{NewTheme("mono", nil), NewTheme("dark", map[string]string{})} {
			r := newRenderer(th, tc.lang, 80)
			lines := r.BlockLines(block{kind: blockEvent, ev: tc.ev})
			joined := stripSGR(strings.Join(lines, "\n"))
			for _, w := range tc.want {
				if !strings.Contains(joined, w) {
					t.Errorf("%s (%s): %q не содержит %q", tc.name, th.Name, joined, w)
				}
			}
			assertWidth(t, lines, 80)
			if th.Mono && strings.Contains(strings.Join(lines, ""), "\x1b[") {
				t.Errorf("%s: mono без SGR ожидался: %q", tc.name, joined)
			}
		}
	}
}

// TestRenderEventSanitized: собранный текст события чистится от чужих
// escape-последовательностей (защита в глубину: eventText подмешивает поля и
// аргументы события, пришедшие извне).
func TestRenderEventSanitized(t *testing.T) {
	for _, th := range []*Theme{NewTheme("mono", nil), NewTheme("dark", map[string]string{})} {
		r := newRenderer(th, "en", 80)
		ev := agent.AgentEvent{Type: agent.EventError, Role: agent.RoleWorker, Message: "boom\x1b[2J\x1b[H!"}
		lines := r.eventLines(ev)
		joined := strings.Join(lines, "")
		if strings.Contains(joined, "\x1b[2J") || strings.Contains(joined, "\x1b[H") {
			t.Errorf("%s: escape-последовательность события осталась в кадре: %q", th.Name, joined)
		}
		text := stripSGR(joined)
		if !strings.Contains(text, "boom") || !strings.Contains(text, "!") {
			t.Errorf("%s: текст события потерян: %q", th.Name, text)
		}
		assertWidth(t, lines, 80)
	}
}

// TestRenderErrorAndSpinner: красный блок ошибки и строка-спиннер.
func TestRenderErrorAndSpinner(t *testing.T) {
	th := NewTheme("dark", map[string]string{})
	r := newRenderer(th, "ru", 40)
	lines := r.BlockLines(block{kind: blockError, text: "Ошибка: " + strings.Repeat("очень длинный текст ", 5)})
	if len(lines) < 2 {
		t.Fatalf("ошибка не перенесена: %q", lines)
	}
	assertWidth(t, lines, 40)
	if !strings.Contains(stripSGR(lines[0]), "Ошибка") {
		t.Errorf("блок ошибки = %q", lines[0])
	}
	if !strings.Contains(lines[0], "\x1b[") {
		t.Errorf("блок ошибки без цвета: %q", lines[0])
	}
	// Спиннер: кадры чередуются, текст из tui.thinking.
	mono := newRenderer(NewTheme("mono", nil), "ru", 40)
	for i, frame := range []string{"|", "/", "-", `\`} {
		got := mono.spinnerLine(i)
		if !strings.HasPrefix(got, frame+" ") {
			t.Errorf("кадр спиннера %d = %q", i, got)
		}
		if !strings.Contains(got, "выполняется") {
			t.Errorf("спиннер без tui.thinking: %q", got)
		}
	}
	if got := mono.spinnerLine(len(spinnerFrames)); got != mono.spinnerLine(0) {
		t.Errorf("спиннер не зациклен: %q", got)
	}
}

// TestRenderUsageAndPlain: сводка usage и вывод команд идут в транскрипт.
func TestRenderUsageAndPlain(t *testing.T) {
	r := newRenderer(NewTheme("mono", nil), "en", 50)
	lines := r.BlockLines(block{kind: blockUsage, text: "Usage: calls=1 prompt=3 completion=2 reasoning=0 total=5 time=0.1s · models: m"})
	if len(lines) < 2 {
		t.Errorf("длинная сводка не перенесена: %q", lines)
	}
	assertWidth(t, lines, 50)
	plain := r.BlockLines(block{kind: blockPlain, text: "No projects registered."})
	if len(plain) != 1 || !strings.Contains(plain[0], "No projects registered.") {
		t.Errorf("plain = %q", plain)
	}
}

// stripSGR удаляет SGR-последовательности (для проверки текста).
func stripSGR(s string) string {
	var b strings.Builder
	for _, a := range splitAtoms(s) {
		if a.kind != atomEsc {
			b.WriteString(a.text)
		}
	}
	return b.String()
}
