package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/agent"
	"ares/internal/i18n"
	"ares/internal/llm"
	"ares/internal/storage"
	"ares/internal/term"
	"ares/internal/tools"
	"ares/internal/tools/builtin"
)

func newRevertTestFSApp(t *testing.T) (*fsApp, string, string, string, string) {
	t.Helper()
	t.Setenv("ARES_LANG", "en")
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ws := t.TempDir()
	env := map[string]string{
		"ARES_LANG":     "en",
		"ARES_HOME":     t.TempDir(),
		"ARES_DATA_DIR": t.TempDir(),
		"AI_API_KEY":    "sk-test",
	}
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	t.Cleanup(func() {
		if a.rt != nil {
			a.rt.Close()
		}
	})
	sess, err := a.rt.Storage.CreateSession("revert ui", "worker", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.rt.Storage.AddMessage(sess.ID, llm.Message{Role: "user", Content: "earlier question"}); err != nil {
		t.Fatal(err)
	}
	if err := a.rt.Storage.AddMessage(sess.ID, llm.Message{Role: "assistant", Content: "earlier answer"}); err != nil {
		t.Fatal(err)
	}
	before, err := a.rt.Storage.GetSession(sess.ID)
	if err != nil || before == nil {
		t.Fatalf("GetSession: %v", err)
	}
	baseLeaf := before.LeafID
	if err := a.rt.Storage.AddMessage(sess.ID, llm.Message{Role: "user", Content: "this turn request"}); err != nil {
		t.Fatal(err)
	}
	if err := a.rt.Storage.AddMessage(sess.ID, llm.Message{Role: "assistant", Content: "this turn answer"}); err != nil {
		t.Fatal(err)
	}
	cur, _ := a.rt.Storage.GetSession(sess.ID)
	a.current = cur
	return a, root, ws, sess.ID, baseLeaf
}

func addRevertCheckpoint(t *testing.T, a *fsApp, root, ws, sessionID, baseLeaf, turnID string) string {
	t.Helper()
	tctx := a.rt.Tctx
	tctx.RootDir = root
	tctx.WorkspaceDir = ws
	tctx.WorkspaceDirs = []string{ws}
	tctx.RootSessionID = sessionID
	tctx.TurnID = turnID
	tctx.TurnBaseLeafID = baseLeaf
	var tool tools.Tool
	for _, tl := range builtin.WorkspaceTools() {
		if tl.Name == "workspace_write" {
			tool = tl
			break
		}
	}
	if tool.Name == "" {
		t.Fatal("workspace_write not found")
	}
	if _, err := tool.Execute(context.Background(), map[string]any{"path": "a.txt", "content": "created in turn\n"}, tctx); err != nil {
		t.Fatalf("workspace_write: %v", err)
	}
	return filepath.Join(ws, "a.txt")
}

func lastBlock(t *testing.T, a *fsApp) block {
	t.Helper()
	if len(a.blocks) == 0 {
		t.Fatal("no blocks")
	}
	return a.blocks[len(a.blocks)-1]
}

func TestSessionMenuHasRevertAndNoCheckpointsMessage(t *testing.T) {
	a, _, _, sessionID, _ := newRevertTestFSApp(t)
	a.runSessionAction(sessionID, "revert")
	want := i18n.T("en", "tui.revert.noCheckpoints")
	if a.dlg != nil {
		t.Fatalf("empty revert must not open dialog, got %T", a.dlg)
	}
	if a.status != want {
		t.Errorf("status = %q, want %q", a.status, want)
	}
	if b := lastBlock(t, a); b.kind != blockPlain || b.text != want {
		t.Errorf("block = %+v, want plain %q", b, want)
	}
	// Пункт «Откатить правки файлов…» есть в меню действий /session.
	a.runCommand(Command{Name: "session"})
	d := openSelectDialog(t, a)
	if _, ok := findSelectItem(d.items, "revert"); !ok {
		t.Fatalf("session actions missing revert item: %v", itemLabels(d.items))
	}
	if _, ok := findSelectItem(d.items, "close"); !ok {
		t.Fatalf("session actions missing close item: %v", itemLabels(d.items))
	}
}

func TestRevertPickerConfirmEscCancelApply(t *testing.T) {
	a, root, ws, sessionID, baseLeaf := newRevertTestFSApp(t)
	turnID := "aaaaaaaaaaaaaaaa"
	filePath := addRevertCheckpoint(t, a, root, ws, sessionID, baseLeaf, turnID)
	if _, err := os.Stat(filePath); err != nil {
		t.Fatalf("checkpoint file missing before revert: %v", err)
	}

	// 1) Esc в диалоге подтверждения НИЧЕГО не меняет.
	a.runSessionAction(sessionID, "revert")
	picker := openSelectDialog(t, a)
	if picker.Title() != i18n.T("en", "tui.revert.pickerTitle") {
		t.Fatalf("picker title = %q", picker.Title())
	}
	if _, ok := findSelectItem(picker.items, turnID); !ok {
		t.Fatalf("picker missing checkpoint item: %v", itemLabels(picker.items))
	}
	if _, ok := findSelectItem(picker.items, "back"); !ok {
		t.Fatalf("picker missing back item: %v", itemLabels(picker.items))
	}
	pickValue(t, a, turnID)
	confirm := openSelectDialog(t, a)
	if _, ok := findSelectItem(confirm.items, "apply"); !ok {
		t.Fatalf("confirm missing apply: %v", itemLabels(confirm.items))
	}
	if _, ok := findSelectItem(confirm.items, "cancel"); !ok {
		t.Fatalf("confirm missing cancel: %v", itemLabels(confirm.items))
	}
	if len(confirm.bodyLines) == 0 {
		t.Fatal("confirm dialog bodyLines are empty")
	}
	// Кнопки и имена файлов видны на 80×24 (bodyLines не съедают список).
	confirm.SetMaxRows(overlayMaxRows(24))
	rendered := strings.Join(confirm.Render(80), "\n")
	plain := stripSGR(rendered)
	for _, want := range []string{i18n.T("en", "tui.revert.confirmApply"), i18n.T("en", "tui.revert.confirmCancel"), "a.txt"} {
		if !strings.Contains(plain, want) {
			t.Errorf("confirm dialog at 80x24 missing %q:\n%s", want, plain)
		}
	}
	if len(confirm.bodyLines) > 12 {
		t.Errorf("bodyLines = %d, want <= 12 to keep both buttons visible", len(confirm.bodyLines))
	}
	a.handleKey(kKind(term.KeyEsc))
	if a.dlg != nil {
		t.Fatalf("Esc must close confirm dialog, got %T", a.dlg)
	}
	if _, err := os.Stat(filePath); err != nil {
		t.Errorf("Esc in confirm reverted/removed file: %v", err)
	}
	if s, _ := a.rt.Storage.GetSession(sessionID); s == nil || s.LeafID != a.current.LeafID {
		t.Errorf("Esc in confirm changed session leaf: %+v", s)
	}

	// 2) Пункт cancel + Enter НИЧЕГО не меняет и возвращает в пикер.
	a.runSessionAction(sessionID, "revert")
	pickValue(t, a, turnID)
	confirm = openSelectDialog(t, a)
	confirm.HandleKey(kKind(term.KeyDown)) // cancel — второй пункт
	a.handleKey(kKind(term.KeyEnter))
	if _, ok := a.dlg.(*selectDialog); !ok {
		t.Fatalf("cancel should return to checkpoint picker, got %T", a.dlg)
	}
	if _, err := os.Stat(filePath); err != nil {
		t.Errorf("cancel in confirm reverted/removed file: %v", err)
	}
	if s, _ := a.rt.Storage.GetSession(sessionID); s == nil || s.LeafID == baseLeaf {
		t.Errorf("cancel must not move session leaf: %+v", s)
	}

	// 3) apply откатывает файлы и ветку.
	pickValue(t, a, turnID)
	confirm = openSelectDialog(t, a)
	pickValue(t, a, "apply")
	if a.dlg != nil {
		t.Fatalf("after apply dialog must be closed, got %T", a.dlg)
	}
	if _, err := os.Stat(filePath); !os.IsNotExist(err) {
		t.Errorf("created file must be removed by revert: %v", err)
	}
	if s, _ := a.rt.Storage.GetSession(sessionID); s == nil || s.LeafID != baseLeaf {
		t.Errorf("session leaf after revert = %+v, want %q", s, baseLeaf)
	}
	if a.current == nil || a.current.LeafID != baseLeaf {
		t.Errorf("a.current.LeafID = %+v, want %q", a.current, baseLeaf)
	}
	if a.dlgDone != nil {
		t.Error("dlgDone must be nil after confirm apply")
	}
	wantDone := i18n.T("en", "tui.revert.doneMsg", 0, 1, 0)
	if a.status != wantDone {
		t.Errorf("status = %q, want %q", a.status, wantDone)
	}
	if b := lastBlock(t, a); b.kind != blockPlain || !strings.Contains(b.text, wantDone) {
		t.Errorf("result block = %+v, want %q", b, wantDone)
	}
	msgs, _ := a.rt.Storage.GetMessages(sessionID)
	if len(msgs) != 2 || msgs[0].Content != "earlier question" || msgs[1].Content != "earlier answer" {
		t.Errorf("messages after UI revert = %+v", msgs)
	}
}

func TestTreeEntryRevertItemOnlyWithCheckpoint(t *testing.T) {
	a, root, ws, sessionID, baseLeaf := newRevertTestFSApp(t)
	turnID := "bbbbbbbbbbbbbbbb"
	addRevertCheckpoint(t, a, root, ws, sessionID, baseLeaf, turnID)
	entries, err := a.rt.Storage.GetEntries(sessionID)
	if err != nil {
		t.Fatal(err)
	}
	var turnEntry, earlierEntry storage.Entry
	for _, e := range entries {
		if e.Kind == "message" && e.Message.Role == "user" {
			if e.Message.Content == "this turn request" {
				turnEntry = e
			}
			if e.Message.Content == "earlier question" {
				earlierEntry = e
			}
		}
	}
	if turnEntry.ID == "" || earlierEntry.ID == "" {
		t.Fatalf("user entries not found: %+v", entries)
	}
	if turnEntry.ParentID != baseLeaf {
		t.Fatalf("turn user entry ParentID = %q, want BaseLeafID %q", turnEntry.ParentID, baseLeaf)
	}
	// Запись с чекпоинтом: пункт revert_turn есть.
	a.openTreeEntryAction(sessionID, turnEntry)
	d := openSelectDialog(t, a)
	if _, ok := findSelectItem(d.items, "revert_turn"); !ok {
		t.Fatalf("tree action missing revert_turn: %v", itemLabels(d.items))
	}
	if _, ok := findSelectItem(d.items, "edit"); !ok {
		t.Fatalf("tree action missing edit: %v", itemLabels(d.items))
	}
	pickValue(t, a, "revert_turn")
	// Открыт диалог подтверждения отката (apply/cancel + bodyLines).
	confirm := openSelectDialog(t, a)
	if _, ok := findSelectItem(confirm.items, "apply"); !ok {
		t.Fatalf("tree revert did not open confirm: %v", itemLabels(confirm.items))
	}
	// Esc — ничего не меняем.
	a.handleKey(kKind(term.KeyEsc))
	if _, err := os.Stat(filepath.Join(ws, "a.txt")); err != nil {
		t.Errorf("Esc from tree revert confirm removed file: %v", err)
	}
	// Запись без чекпоинта: пункта revert_turn НЕТ (прежние индексы сохранены).
	a.openTreeEntryAction(sessionID, earlierEntry)
	d = openSelectDialog(t, a)
	if _, ok := findSelectItem(d.items, "revert_turn"); ok {
		t.Errorf("tree action for entry without checkpoint must not have revert_turn: %v", itemLabels(d.items))
	}
}

func TestOpenRevertConfirmByIDNotFoundShowsStatus(t *testing.T) {
	a, root, ws, sessionID, baseLeaf := newRevertTestFSApp(t)
	turnID := "cccccccccccccccc"
	addRevertCheckpoint(t, a, root, ws, sessionID, baseLeaf, turnID)
	before, _ := a.rt.Storage.GetSession(sessionID)
	a.openRevertConfirmByID(sessionID, "ffffffffffffffff")
	want := i18n.T("en", "tui.revert.notFound")
	if a.status != want {
		t.Errorf("status = %q, want %q", a.status, want)
	}
	if a.dlg != nil {
		t.Fatalf("missing checkpoint must not open dialog, got %T", a.dlg)
	}
	// Откат не выполнялся: файл на месте, ветка не изменилась.
	if got, _ := os.ReadFile(filepath.Join(ws, "a.txt")); string(got) != "created in turn\n" {
		t.Errorf("file changed by missing-checkpoint call: %q", got)
	}
	after, _ := a.rt.Storage.GetSession(sessionID)
	if before == nil || after == nil || after.LeafID != before.LeafID {
		t.Errorf("session leaf changed: before=%+v after=%+v", before, after)
	}
}

func TestLoadSessionTranscriptDoesNotRebuildDiffBlocks(t *testing.T) {
	a, _, _, sessionID, _ := newRevertTestFSApp(t)
	// Diff-событие эфемерно: в Storage его нет, loadSessionTranscript строит блоки только из сообщений.
	a.current = &storage.Session{ID: sessionID, Role: "worker"}
	a.handleEvent(agent.AgentEvent{Type: agent.EventFileDiff, Role: "worker", Name: "x.txt", Result: "+secret line"})
	foundDiff := false
	for _, b := range a.blocks {
		if b.kind == blockDiff {
			foundDiff = true
		}
	}
	if !foundDiff {
		t.Fatalf("handleEvent(EventFileDiff) did not add blockDiff: %+v", a.blocks)
	}
	a.loadSessionTranscript(sessionID)
	msgs, _ := a.rt.Storage.GetMessages(sessionID)
	for _, m := range msgs {
		if strings.Contains(m.Content, "+secret line") {
			t.Fatalf("diff leaked into storage messages: %q", m.Content)
		}
	}
	for _, b := range a.blocks {
		if b.kind == blockDiff {
			t.Errorf("diff block must not be rebuilt from history: %+v", b)
		}
	}
}
