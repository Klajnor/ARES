package tui

import (
	"strings"
	"testing"
	"time"

	"ares/internal/i18n"
	"ares/internal/prompttpl"
)

// TestImmediateCommandFlags: Immediate=true только у видимых команд, чей вызов
// без аргументов открывает диалог/меню/info; quit — false; шаблоны и подсказки
// аргументов — не Immediate; сборка попапа переносит флаг.
func TestImmediateCommandFlags(t *testing.T) {
	wantImmediate := map[string]bool{
		"help": true, "sessions": true, "session": true, "detail": true, "tree": true,
		"project": true, "workspace": true, "knowledge": true, "model": true,
		"thinking": true, "agent": true, "evolution": true, "settings": true, "quit": false,
	}
	specs := CommandSpecs()
	if len(specs) != len(wantImmediate) {
		t.Fatalf("команд в реестре %d, want %d", len(specs), len(wantImmediate))
	}
	for _, spec := range specs {
		want, ok := wantImmediate[spec.Name]
		if !ok {
			t.Errorf("неизвестная команда /%s", spec.Name)
			continue
		}
		if spec.Immediate != want {
			t.Errorf("/%s Immediate=%v, want %v", spec.Name, spec.Immediate, want)
		}
	}

	// buildCommandItems копирует Immediate из спецификации.
	s := NewSuggest()
	noArgs := func(string) []string { return nil }
	s.Update("/", noArgs)
	if !s.Visible() || s.Mode() != suggestCommands {
		t.Fatalf("попап команд не открыт: mode=%d", s.Mode())
	}
	seen := 0
	for _, it := range s.Items() {
		name := strings.TrimPrefix(it.Label, "/")
		want, ok := wantImmediate[name]
		if !ok {
			continue
		}
		seen++
		if it.Immediate != want {
			t.Errorf("пункт %s Immediate=%v, want %v", it.Label, it.Immediate, want)
		}
	}
	if seen != len(specs) {
		t.Errorf("пунктов команд = %d, want %d", seen, len(specs))
	}

	// Шаблоны промптов не Immediate (им может понадобиться аргумент).
	for _, spec := range templateSpecs([]prompttpl.Template{{Name: "review", Description: "Review changes"}}) {
		if spec.Immediate {
			t.Errorf("шаблон /%s не должен быть Immediate", spec.Name)
		}
	}
	// Подсказки аргументов не Immediate.
	s2 := NewSuggest()
	s2.UpdateArgs("/sessions alpha", 15, func(cmd, arg string) []ArgItem {
		return []ArgItem{{Value: "s-1", Label: "s-1 — Alpha task", Desc: "orchestrator_smart"}}
	}, nil)
	if !s2.Visible() {
		t.Fatal("попап аргументов не открыт")
	}
	for _, it := range s2.Items() {
		if it.Immediate {
			t.Errorf("подсказка аргумента Immediate: %+v", it)
		}
	}
}

// TestFullscreenInstantCommandsEnter: Enter на подсказке Immediate-команды
// сразу выполняет её (диалог открывается с одного Enter).
func TestFullscreenInstantCommandsEnter(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 120, 30, &fakeLLM{reply: "x"})

	// «/» + Enter: первая подсказка (/help) выполняется сразу — info-диалог.
	feed(t, pw, "/")
	waitOutput(t, tr, "show this help", 3*time.Second)
	feed(t, pw, "\r")
	waitOutput(t, tr, "╭─ Help", 3*time.Second)
	feedEsc(t, pw)

	// Полностью набранная команда (попап скрыт) — один Enter, как и раньше.
	feed(t, pw, "/settings\r")
	waitOutput(t, tr, "╭─ Settings", 3*time.Second)
	feedEsc(t, pw)

	// Префикс /sett: подсказка /settings, Enter открывает меню сразу.
	mark := len(tr.out.String())
	feed(t, pw, "/sett")
	waitUntil(t, "подсказка /settings", 3*time.Second, func() bool {
		out := tr.out.String()
		return len(out) > mark && strings.Contains(out[mark:], "settings menu: provider, model, thinking, keys, limits, projects, workspaces, logout")
	})
	feed(t, pw, "\r")
	waitOutputCount(t, tr, "╭─ Settings", 2, 3*time.Second)
	feedEsc(t, pw)

	// /sess + Enter: первая подсказка /session открывает меню управления сессией.
	mark = len(tr.out.String())
	feed(t, pw, "/sess")
	waitUntil(t, "подсказка /session", 3*time.Second, func() bool {
		out := tr.out.String()
		return len(out) > mark && strings.Contains(out[mark:], "session details and management")
	})
	feed(t, pw, "\r")
	waitOutput(t, tr, "╭─ Session management", 3*time.Second)
	feedEsc(t, pw)
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
}

// TestFullscreenMovedOldCommandsHint: старые имена (/task, /import, /name, ...)
// в полноэкранном режиме дают блок-подсказку с новым использованием, а не
// usage-ошибку и не unknown command.
func TestFullscreenMovedOldCommandsHint(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 140, 30, &fakeLLM{reply: "x"})

	feed(t, pw, "/task a b\r")
	waitOutput(t, tr, i18n.T("en", "tui.cmdMoved", "task", "/session task <source> <ref> [title...]"), 3*time.Second)
	feed(t, pw, "/import x.jsonl\r")
	waitOutput(t, tr, i18n.T("en", "tui.cmdMoved", "import", "/sessions import <path>"), 3*time.Second)
	feed(t, pw, "/name foo\r")
	waitOutput(t, tr, i18n.T("en", "tui.cmdMoved", "name", "/session name <title>"), 3*time.Second)
	if strings.Contains(tr.out.String(), "Unknown command") {
		t.Errorf("удалённые команды не должны считаться неизвестными:\n%s", tr.out.String())
	}
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
}

// TestFullscreenInstantCommandTab: Tab по-прежнему только подставляет текст
// («/settings ») без выполнения; Enter после этого открывает диалог.
func TestFullscreenInstantCommandTab(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 120, 30, &fakeLLM{reply: "x"})
	mark := len(tr.out.String())
	feed(t, pw, "/sett")
	waitUntil(t, "подсказка /settings", 3*time.Second, func() bool {
		out := tr.out.String()
		return len(out) > mark && strings.Contains(out[mark:], "settings menu: provider, model, thinking, keys, limits, projects, workspaces, logout")
	})
	feed(t, pw, "\t")
	// Появление «› /settings » в кадре уже доказывает подстановку текста:
	// при немедленном выполнении редактор очистился бы, а открылся диалог.
	waitOutput(t, tr, "› /settings ", 3*time.Second)
	if strings.Contains(tr.out.String(), "╭─ Settings") {
		t.Error("Tab выполнил команду вместо подстановки текста")
	}
	feed(t, pw, "\r")
	waitOutput(t, tr, "╭─ Settings", 3*time.Second)
	feedEsc(t, pw)
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
}

// TestFullscreenInstantCommandBusyWhileRunning: во время хода Enter на
// Immediate-подсказке даёт busy-статус, сохраняет ввод и не открывает диалог.
func TestFullscreenInstantCommandBusyWhileRunning(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	llmBlock := &blockingLLM{started: make(chan struct{}, 1)}
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 120, 30, llmBlock)
	feed(t, pw, "hello\r")
	select {
	case <-llmBlock.started:
	case <-time.After(5 * time.Second):
		t.Fatal("ход не начался")
	}
	waitOutput(t, tr, "working", 3*time.Second)

	mark := len(tr.out.String())
	feed(t, pw, "/sett")
	waitUntil(t, "подсказка /settings во время хода", 3*time.Second, func() bool {
		out := tr.out.String()
		return len(out) > mark && strings.Contains(out[mark:], "settings menu: provider, model, thinking, keys, limits, projects, workspaces, logout")
	})
	feed(t, pw, "\r")
	waitUntil(t, "busy-статус", 3*time.Second, func() bool {
		out := tr.out.String()
		return len(out) > mark && strings.Contains(out[mark:], "a turn is running")
	})
	if strings.Contains(tr.out.String(), "╭─ Settings") {
		t.Error("во время хода открылся диалог настроек")
	}
	waitUntil(t, "ввод сохранён в редакторе", 3*time.Second, func() bool {
		out := tr.out.String()
		return len(out) > mark && strings.Contains(out[mark:], "› /settings")
	})

	// Отменяем ход, дожидаемся простоя, очищаем ввод и выходим.
	feedEsc(t, pw)
	waitOutput(t, tr, "turn cancelled", 5*time.Second)
	waitIdleAfterCancel(t, tr)
	feed(t, pw, "\x15")
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
}

// TestFullscreenQuitSuggestionInsertsOnly: /qu — единственная видимая
// не-Immediate команда: первый Enter только подставляет «/quit », приложение
// живо; второй Enter завершает его.
func TestFullscreenQuitSuggestionInsertsOnly(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 120, 30, &fakeLLM{reply: "x"})
	mark := len(tr.out.String())
	feed(t, pw, "/qu")
	waitUntil(t, "подсказка /quit", 3*time.Second, func() bool {
		out := tr.out.String()
		return len(out) > mark && strings.Contains(out[mark:], "exit")
	})
	feed(t, pw, "\r")
	waitUntil(t, "подстановка /quit", 3*time.Second, func() bool {
		out := tr.out.String()
		return len(out) > mark && strings.Contains(out[mark:], "› /quit ")
	})
	select {
	case code := <-codeCh:
		t.Fatalf("/quit выполнился с первого Enter (код %d)", code)
	default:
	}
	feed(t, pw, "\r")
	waitExit(t, codeCh, errOut)
}
