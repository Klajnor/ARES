package tui

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"ares/internal/agent"
	"ares/internal/app"
	"ares/internal/i18n"
	"ares/internal/llm"
	"ares/internal/storage"
	"ares/internal/term"
)

func newVerboseTestApp(t *testing.T) *fsApp {
	t.Helper()
	th := NewTheme("mono", nil)
	return &fsApp{
		th:     th,
		lang:   "en",
		ed:     NewEditor(th),
		sg:     NewSuggest(),
		scr:    NewScreen(100, 30),
		tr:     func(key string, args ...any) string { return i18n.T("en", key, args...) },
		nowFn:  time.Now,
		blocks: nil,
		lines:  nil,
	}
}

// transcriptFrame рендерит транскрипт тем же путём, что и draw (newFrameRenderer +
// кэш transcriptLines) — тест ловит несброшенный кэш строк при Ctrl+O.
func transcriptFrame(a *fsApp, width int) string {
	r := a.newFrameRenderer(width)
	return strings.Join(a.transcriptLines(r), "\n")
}

func TestVerboseToolsToggleCtrlO(t *testing.T) {
	a := newVerboseTestApp(t)
	// Маркеры в середине длинных полей: TruncateLang сохраняет начало и конец,
	// поэтому середина видна только в подробном режиме.
	argsContent := strings.Repeat("a", 300) + "ARGS_MID_MARKER" + strings.Repeat("b", 300)
	longResult := strings.Repeat("r", 400) + "RESULT_MID_MARKER" + strings.Repeat("r", 400)
	a.applyAgentEvent(&a.blocks, &a.streamIdx, false, agent.AgentEvent{
		Type: agent.EventToolStart, Role: agent.RoleWorker, Name: "self_write", Arguments: map[string]any{"path": "a.txt", "content": argsContent},
	})
	a.applyAgentEvent(&a.blocks, &a.streamIdx, false, agent.AgentEvent{
		Type: agent.EventToolResult, Role: agent.RoleWorker, Name: "self_write", Result: longResult,
	})

	// Свёрнутый режим по умолчанию: середина длинных аргументов/результата скрыта.
	if a.verboseTools {
		t.Fatal("verboseTools должен быть false по умолчанию")
	}
	collapsed := stripSGR(transcriptFrame(a, 100))
	if strings.Contains(collapsed, "RESULT_MID_MARKER") || strings.Contains(collapsed, "ARGS_MID_MARKER") {
		t.Errorf("свёрнутый режим показывает середину длинных тулов:\n%s", collapsed)
	}
	if !strings.Contains(collapsed, "truncated") {
		t.Errorf("свёрнутый режим без пометки усечения:\n%s", collapsed)
	}
	if !strings.Contains(collapsed, "[worker]") {
		t.Errorf("в свёрнутом режиме нет подписи роли [worker]:\n%s", collapsed)
	}

	// Ctrl+O через реальный handleKey: подробный режим, кэш сброшен, середина видна.
	a.handleKey(term.Key{Kind: term.KeyCtrlO, Rune: 'o', Ctrl: true})
	if !a.verboseTools {
		t.Fatal("Ctrl+O должен включить verboseTools")
	}
	if a.status != a.tr("tui.fs.verboseOn") {
		t.Errorf("status = %q, want verboseOn", a.status)
	}
	expanded := stripSGR(transcriptFrame(a, 100))
	if !strings.Contains(expanded, "RESULT_MID_MARKER") {
		t.Errorf("подробный режим скрывает середину результата:\n%s", expanded)
	}
	if !strings.Contains(expanded, "ARGS_MID_MARKER") {
		t.Errorf("подробный режим скрывает середину аргументов:\n%s", expanded)
	}
	if strings.Contains(expanded, "truncated") {
		t.Errorf("подробный режим усекает короткий результат/аргументы:\n%s", expanded)
	}
	if !strings.Contains(expanded, "[worker]") {
		t.Errorf("в подробном режиме нет подписи роли [worker]:\n%s", expanded)
	}

	// Повторный Ctrl+O — снова свёрнутый режим.
	a.handleKey(term.Key{Kind: term.KeyCtrlO, Rune: 'o', Ctrl: true})
	if a.verboseTools {
		t.Fatal("повторный Ctrl+O должен выключить verboseTools")
	}
	if a.status != a.tr("tui.fs.verboseOff") {
		t.Errorf("status = %q, want verboseOff", a.status)
	}
	again := stripSGR(transcriptFrame(a, 100))
	if strings.Contains(again, "RESULT_MID_MARKER") || strings.Contains(again, "ARGS_MID_MARKER") {
		t.Errorf("после выключения середина всё ещё видна:\n%s", again)
	}
}

func TestVerboseToolsCtrlODuringRunAndLegacyKey(t *testing.T) {
	a := newVerboseTestApp(t)
	a.running = true
	a.ed.InsertString("draft")
	// Legacy Ctrl+O приходит как Rune 'o' с Ctrl (без Kind KeyCtrlO).
	a.handleKey(term.Key{Rune: 'o', Ctrl: true})
	if !a.verboseTools {
		t.Fatal("Ctrl+O во время хода должен переключать verboseTools")
	}
	if got := a.ed.Text(); got != "draft" {
		t.Errorf("Ctrl+O не должен печатать 'o' в редактор: %q", got)
	}
}

func TestVerboseToolsCtrlOIgnoredInDialog(t *testing.T) {
	a := newVerboseTestApp(t)
	a.openSelect("title", []selectItem{{Value: "a", Label: "a"}}, nil)
	if a.dlg == nil {
		t.Fatal("диалог не открыт")
	}
	a.handleKey(term.Key{Kind: term.KeyCtrlO, Rune: 'o', Ctrl: true})
	if a.verboseTools {
		t.Error("Ctrl+O в диалоге не должен переключать verboseTools (клавиша уходит диалогу)")
	}
}

func TestToolBlocksShowRoleTags(t *testing.T) {
	for _, verbose := range []bool{false, true} {
		r := newRenderer(NewTheme("dark", map[string]string{}), "en", 100)
		r.verboseTools = verbose
		for _, role := range []agent.RoleName{"worker", "reviewer"} {
			start := stripSGR(strings.Join(r.BlockLines(block{kind: blockToolStart, role: role, name: "grep", args: `{"pattern":"x"}`}), "\n"))
			if !strings.Contains(start, "["+string(role)+"]") || !strings.Contains(start, "● grep") {
				t.Errorf("verbose=%v start(%s) = %q", verbose, role, start)
			}
			res := stripSGR(strings.Join(r.BlockLines(block{kind: blockToolResult, role: role, name: "grep", text: "out"}), "\n"))
			if !strings.Contains(res, "["+string(role)+"]") || !strings.Contains(res, "↳ out") {
				t.Errorf("verbose=%v result(%s) = %q", verbose, role, res)
			}
		}
	}
}

func TestVerboseToolResultSanitizesANSI(t *testing.T) {
	r := newRenderer(NewTheme("dark", map[string]string{}), "en", 100)
	r.verboseTools = true
	lines := strings.Join(r.BlockLines(block{kind: blockToolResult, role: "worker", text: "out\x1b[2J\x1b[?1049hput"}), "\n")
	plain := stripSGR(lines)
	if strings.Contains(plain, "\x1b[2J") || strings.Contains(plain, "\x1b[?1049h") {
		t.Errorf("verbose-режим пропустил управляющие последовательности: %q", plain)
	}
	if !strings.Contains(plain, "output") {
		t.Errorf("текст результата потерян: %q", plain)
	}
}

func TestVerboseToolResultLimitInVerboseMode(t *testing.T) {
	r := newRenderer(NewTheme("mono", nil), "en", 100)
	r.verboseTools = true
	text := "START_MARK " + strings.Repeat("z", verboseToolBlockLimit+5000) + " END_MARK"
	lines := r.BlockLines(block{kind: blockToolResult, role: "worker", text: text})
	joined := stripSGR(strings.Join(lines, "\n"))
	if !strings.Contains(joined, "START_MARK") || !strings.Contains(joined, "END_MARK") {
		t.Errorf("verbose-блок потерял начало/конец при усечении")
	}
	if len(lines) > 600 {
		t.Errorf("verbose-блок слишком высокий: %d строк", len(lines))
	}
}

func TestLoadSessionTranscriptFullToolTextAndVerbose(t *testing.T) {
	dataDir := t.TempDir()
	store := storage.New(dataDir)
	session, err := store.CreateSession("s", "worker", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AddMessage(session.ID, llm.Message{Role: "user", Content: "hi"}); err != nil {
		t.Fatal(err)
	}
	longTool := strings.Repeat("t", 400) + "DB_MID_MARKER" + strings.Repeat("t", 400)
	if err := store.AddMessage(session.ID, llm.Message{Role: "tool", Content: longTool}); err != nil {
		t.Fatal(err)
	}
	a := newVerboseTestApp(t)
	a.rt = &app.Runtime{Storage: store, Primary: "worker"}
	a.loadSessionTranscript(session.ID)

	collapsed := stripSGR(transcriptFrame(a, 100))
	if strings.Contains(collapsed, "DB_MID_MARKER") {
		t.Errorf("свёрнутый режим после загрузки сессии показывает середину длинного tool-сообщения")
	}
	if !strings.Contains(collapsed, "[worker]") {
		t.Errorf("после загрузки сессии у tool-блока нет подписи роли:\n%s", collapsed)
	}
	a.handleKey(term.Key{Kind: term.KeyCtrlO, Rune: 'o', Ctrl: true})
	expanded := stripSGR(transcriptFrame(a, 100))
	if !strings.Contains(expanded, "DB_MID_MARKER") {
		t.Errorf("Ctrl+O после загрузки сессии не показывает полный tool-текст из БД")
	}
}

func TestRunWithSignalCancel(t *testing.T) {
	// 1) Сигнал во время работы отменяет контекст хода.
	sigCh := make(chan os.Signal, 1)
	err := runWithSignalCancel(context.Background(), sigCh, func(ctx context.Context) error {
		sigCh <- os.Interrupt
		<-ctx.Done()
		return ctx.Err()
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("сигнал во время хода: err = %v, want context.Canceled", err)
	}

	// 2) Без сигнала ход выполняется и возвращает свой результат.
	ran := false
	err = runWithSignalCancel(context.Background(), make(chan os.Signal, 1), func(ctx context.Context) error {
		ran = true
		if ctx.Err() != nil {
			t.Errorf("контекст отменён без сигнала: %v", ctx.Err())
		}
		return nil
	})
	if err != nil || !ran {
		t.Fatalf("обычный ход: err=%v ran=%v", err, ran)
	}

	// 3) Сигнал уже в буфере до старта — ход отменяется сразу.
	sigCh2 := make(chan os.Signal, 1)
	sigCh2 <- os.Interrupt
	err = runWithSignalCancel(context.Background(), sigCh2, func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("предзаполненный сигнал: err = %v, want context.Canceled", err)
	}
}

func TestRunTurnWithSignalsNormalTurn(t *testing.T) {
	for i := 0; i < 2; i++ {
		called := false
		err := runTurnWithSignals(context.Background(), func(ctx context.Context) error {
			called = true
			if ctx.Err() != nil {
				t.Errorf("ход %d: контекст уже отменён: %v", i, ctx.Err())
			}
			return nil
		})
		if err != nil || !called {
			t.Fatalf("ход %d: err=%v called=%v", i, err, called)
		}
	}
}
