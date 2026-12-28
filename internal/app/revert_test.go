package app

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/fsutil"
	"ares/internal/llm"
	"ares/internal/snapshots"
	"ares/internal/tools"
	"ares/internal/tools/builtin"
)

func newRevertTestRuntime(t *testing.T) (*Runtime, string, string) {
	t.Helper()
	rootDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(rootDir, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ws := t.TempDir()
	settingsDir := t.TempDir()
	env := map[string]string{
		"ARES_LANG":     "en",
		"ARES_HOME":     settingsDir,
		"ARES_DATA_DIR": filepath.Join(t.TempDir(), "data"),
	}
	rt, err := New(Options{RootDir: rootDir, Workspace: ws, SettingsDir: settingsDir, Env: env})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(rt.Close)
	return rt, rootDir, ws
}

func revertToolByName(t *testing.T, list []tools.Tool, name string) tools.Tool {
	t.Helper()
	for _, tl := range list {
		if tl.Name == name {
			return tl
		}
	}
	t.Fatalf("tool %q not found", name)
	return tools.Tool{}
}

func mustRevertTool(t *testing.T, tool tools.Tool, args map[string]any, tctx tools.ToolContext) string {
	t.Helper()
	out, err := tool.Execute(context.Background(), args, tctx)
	if err != nil {
		t.Fatalf("%s: %v", tool.Name, err)
	}
	return out
}

func TestRevertSessionCheckpointRestoresFilesAndBranch(t *testing.T) {
	rt, _, ws := newRevertTestRuntime(t)
	sess, err := rt.Storage.CreateSession("revert turn", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	// История до хода: baseLeaf — лист перед user-сообщением хода.
	if err := rt.Storage.AddMessage(sess.ID, llm.Message{Role: "user", Content: "earlier question"}); err != nil {
		t.Fatal(err)
	}
	if err := rt.Storage.AddMessage(sess.ID, llm.Message{Role: "assistant", Content: "earlier answer"}); err != nil {
		t.Fatal(err)
	}
	s, err := rt.Storage.GetSession(sess.ID)
	if err != nil || s == nil {
		t.Fatalf("GetSession: %v", err)
	}
	baseLeaf := s.LeafID
	if baseLeaf == "" {
		t.Fatal("baseLeaf is empty")
	}
	entriesBefore, err := rt.Storage.GetEntries(sess.ID)
	if err != nil {
		t.Fatal(err)
	}

	// Файл, который изменим дважды за ход (edit), и новый файл (self_write).
	existing := filepath.Join(ws, "a.txt")
	if err := os.WriteFile(existing, []byte("one\ntwo\nthree\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	turnID := "1111111111111111"
	tctx := rt.Tctx
	tctx.RootDir = ws
	tctx.WorkspaceDir = ws
	tctx.WorkspaceDirs = []string{ws}
	tctx.RootSessionID = sess.ID
	tctx.TurnID = turnID
	tctx.TurnBaseLeafID = baseLeaf
	// User-сообщение и ответ хода пишутся в историю ПОСЛЕ baseLeaf.
	if err := rt.Storage.AddMessage(sess.ID, llm.Message{Role: "user", Content: "this turn request"}); err != nil {
		t.Fatal(err)
	}
	if err := rt.Storage.AddMessage(sess.ID, llm.Message{Role: "assistant", Content: "this turn answer"}); err != nil {
		t.Fatal(err)
	}
	mustRevertTool(t, builtin.EditTool(), map[string]any{"path": "a.txt", "old_string": "one", "new_string": "ONE"}, tctx)
	mustRevertTool(t, builtin.EditTool(), map[string]any{"path": "a.txt", "old_string": "two", "new_string": "TWO"}, tctx)
	mustRevertTool(t, revertToolByName(t, builtin.SelfTools(), "self_write"), map[string]any{"path": "created.txt", "content": "created in turn\n"}, tctx)
	if got, _ := os.ReadFile(existing); string(got) != "ONE\nTWO\nthree\n" {
		t.Fatalf("pre-revert existing = %q", got)
	}
	if _, err := os.Stat(filepath.Join(ws, "created.txt")); err != nil {
		t.Fatalf("created file should exist before revert: %v", err)
	}

	// Первое касание: один чекпоинт, исходное состояние a.txt ДО первого edit.
	list, err := rt.ListSessionCheckpoints(sess.ID)
	if err != nil || len(list) != 1 {
		t.Fatalf("checkpoints = %+v, %v", list, err)
	}
	if list[0].BaseLeafID != baseLeaf || len(list[0].Files) != 2 {
		t.Fatalf("checkpoint = %+v", list[0])
	}
	latest, err := rt.LatestCheckpointByBaseLeaf(sess.ID, baseLeaf)
	if err != nil || latest == nil || latest.ID != turnID {
		t.Fatalf("LatestCheckpointByBaseLeaf = %+v, %v", latest, err)
	}
	if none, err := rt.LatestCheckpointByBaseLeaf(sess.ID, "no-such-leaf"); err != nil || none != nil {
		t.Errorf("LatestCheckpointByBaseLeaf(missing) = %+v, %v", none, err)
	}

	res, err := rt.RevertSessionCheckpoint(sess.ID, turnID)
	if err != nil {
		t.Fatalf("RevertSessionCheckpoint: %v", err)
	}
	if res.FilesRestored != 1 || res.FilesRemoved != 1 || len(res.Skipped) != 0 || res.CheckpointID != turnID || res.BaseLeafID != baseLeaf {
		t.Errorf("result = %+v", res)
	}
	// Два edit откатились к состоянию ДО хода (first-touch), созданный файл удалён.
	if got, _ := os.ReadFile(existing); string(got) != "one\ntwo\nthree\n" {
		t.Errorf("existing after revert = %q, want original pre-turn state", got)
	}
	if _, err := os.Stat(filepath.Join(ws, "created.txt")); !os.IsNotExist(err) {
		t.Errorf("created file must be removed by revert: %v", err)
	}
	// Активная ветка переключена на BaseLeafID, история в JSONL не удалена.
	after, _ := rt.Storage.GetSession(sess.ID)
	if after == nil || after.LeafID != baseLeaf {
		t.Errorf("LeafID after revert = %+v, want %q", after, baseLeaf)
	}
	msgs, err := rt.Storage.GetMessages(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 || msgs[0].Content != "earlier question" || msgs[1].Content != "earlier answer" {
		t.Errorf("messages after revert = %+v, want history before turn", msgs)
	}
	entriesAfter, err := rt.Storage.GetEntries(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(entriesAfter) != len(entriesBefore)+2 {
		t.Errorf("tree entries = %d, want %d (JSONL entries must be preserved)", len(entriesAfter), len(entriesBefore)+2)
	}
	// Повторный откат идемпотентен для файлов.
	res2, err := rt.RevertSessionCheckpoint(sess.ID, turnID)
	if err != nil {
		t.Fatalf("second revert: %v", err)
	}
	if res2.FilesRestored != 1 || res2.FilesRemoved != 0 {
		t.Errorf("second revert = %+v", res2)
	}
	if got, _ := os.ReadFile(existing); string(got) != "one\ntwo\nthree\n" {
		t.Errorf("existing after second revert = %q", got)
	}
}

func TestRevertTamperedMetaOutsideTrustedRootsRefused(t *testing.T) {
	rt, _, ws := newRevertTestRuntime(t)
	sess, err := rt.Storage.CreateSession("tamper", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	turnID := "2222222222222222"
	inside := filepath.Join(ws, "inside.txt")
	if err := os.WriteFile(inside, []byte("inside-orig"), 0o644); err != nil {
		t.Fatal(err)
	}
	store := snapshots.GetStore(rt.Tctx.DataDir)
	if !store.Capture(sess.ID, turnID, "", inside, ws, 0o644, []byte("inside-orig"), true) {
		t.Fatal("Capture failed")
	}
	if err := os.WriteFile(inside, []byte("inside-changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Внешний файл вне ВСЕХ доверенных корней (отдельная temp-папка, не workspace/root).
	outsideDir := t.TempDir()
	outside := filepath.Join(outsideDir, "victim.txt")
	if err := os.WriteFile(outside, []byte("keep-me"), 0o644); err != nil {
		t.Fatal(err)
	}
	metaPath := filepath.Join(rt.Tctx.DataDir, "snapshots", sess.ID, "turn-"+turnID, "meta.json")
	raw, err := os.ReadFile(metaPath)
	if err != nil {
		t.Fatal(err)
	}
	var meta snapshots.Meta
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatal(err)
	}
	// Подделываем и Root, и Abs на внешний файл (meta.Root не должен быть доверенным).
	meta.Files[0].Root = outsideDir
	meta.Files[0].Abs = outside
	tampered, _ := json.MarshalIndent(&meta, "", "  ")
	if err := os.WriteFile(metaPath, tampered, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = rt.RevertSessionCheckpoint(sess.ID, turnID)
	if err == nil {
		t.Fatal("revert with tampered meta must fail")
	}
	if got, _ := os.ReadFile(outside); string(got) != "keep-me" {
		t.Errorf("outside file was overwritten via tampered meta: %q", got)
	}
	if got, _ := os.ReadFile(inside); string(got) != "inside-changed" {
		t.Errorf("inside file must stay unchanged on refused revert: %q", got)
	}
	s, _ := rt.Storage.GetSession(sess.ID)
	if s == nil || s.LeafID != "" {
		t.Errorf("session leaf must not move on refused revert: %+v", s)
	}
}

func TestRevertWhileTurnLockBusyRefuses(t *testing.T) {
	rt, _, ws := newRevertTestRuntime(t)
	sess, err := rt.Storage.CreateSession("busy", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	turnID := "3333333333333333"
	f := filepath.Join(ws, "b.txt")
	if err := os.WriteFile(f, []byte("orig"), 0o644); err != nil {
		t.Fatal(err)
	}
	store := snapshots.GetStore(rt.Tctx.DataDir)
	if !store.Capture(sess.ID, turnID, "", f, ws, 0o644, []byte("orig"), true) {
		t.Fatal("Capture failed")
	}
	if err := os.WriteFile(f, []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	release, err := rt.Storage.AcquireSessionTurnLock(sess.ID)
	if err != nil {
		t.Fatalf("AcquireSessionTurnLock: %v", err)
	}
	_, rerr := rt.RevertSessionCheckpoint(sess.ID, turnID)
	if rerr == nil {
		release()
		t.Fatal("revert during busy turn lock must be refused")
	}
	if got, _ := os.ReadFile(f); string(got) != "changed" {
		t.Errorf("file changed during busy-lock revert: %q", got)
	}
	release()
	res, err := rt.RevertSessionCheckpoint(sess.ID, turnID)
	if err != nil {
		t.Fatalf("revert after release: %v", err)
	}
	if res.FilesRestored != 1 || res.FilesRemoved != 0 {
		t.Errorf("result = %+v", res)
	}
	if got, _ := os.ReadFile(f); string(got) != "orig" {
		t.Errorf("file after released-lock revert = %q, want orig", got)
	}
}

func TestRevertCorruptBlobRefusedBeforeAnyWrite(t *testing.T) {
	rt, _, ws := newRevertTestRuntime(t)
	sess, err := rt.Storage.CreateSession("corrupt", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	turnID := "4444444444444444"
	f1 := filepath.Join(ws, "f1.txt")
	f2 := filepath.Join(ws, "f2.txt")
	if err := os.WriteFile(f1, []byte("orig1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f2, []byte("orig2"), 0o644); err != nil {
		t.Fatal(err)
	}
	store := snapshots.GetStore(rt.Tctx.DataDir)
	if !store.Capture(sess.ID, turnID, "", f1, ws, 0o644, []byte("orig1"), true) {
		t.Fatal("Capture f1 failed")
	}
	if !store.Capture(sess.ID, turnID, "", f2, ws, 0o644, []byte("orig2"), true) {
		t.Fatal("Capture f2 failed")
	}
	if err := os.WriteFile(f1, []byte("new1-xx"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f2, []byte("new2-xx"), 0o644); err != nil {
		t.Fatal(err)
	}
	list, _ := store.List(sess.ID)
	meta := list[0]
	// Подменяем блоб f1 на другой gzip той же длины распаковки (5 байт), но с неверным sha256.
	for _, fm := range meta.Files {
		if fm.Rel == "f1.txt" {
			var buf bytes.Buffer
			gz := gzip.NewWriter(&buf)
			_, _ = gz.Write([]byte("wrong"))
			_ = gz.Close()
			blobPath := filepath.Join(rt.Tctx.DataDir, "snapshots", sess.ID, "turn-"+turnID, fm.Blob)
			if err := os.WriteFile(blobPath, buf.Bytes(), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	_, err = rt.RevertSessionCheckpoint(sess.ID, turnID)
	if err == nil {
		t.Fatal("revert with corrupted blob sha256 must fail")
	}
	// Второй файл НЕ должен быть тронут: все блобы проверяются до первой записи.
	if got, _ := os.ReadFile(f1); string(got) != "new1-xx" {
		t.Errorf("f1 changed on refused revert: %q", got)
	}
	if got, _ := os.ReadFile(f2); string(got) != "new2-xx" {
		t.Errorf("f2 changed before blob validation finished: %q", got)
	}
	after, _ := rt.Storage.GetSession(sess.ID)
	if after == nil || after.LeafID != "" {
		t.Errorf("session leaf moved on corrupt-blob revert: %+v", after)
	}
}

func TestRevertIncompleteCheckpointAndSkipsSymlinkDir(t *testing.T) {
	rt, _, ws := newRevertTestRuntime(t)
	sess, err := rt.Storage.CreateSession("incomplete", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	turnID := "5555555555555555"
	store := snapshots.GetStore(rt.Tctx.DataDir)
	// Неполный чекпоинт (например, крупный файл не снят).
	if !store.MarkIncomplete(sess.ID, turnID, "") {
		t.Fatal("MarkIncomplete failed")
	}
	// 1) обычный существовавший файл; 2) созданный ходом файл, ставший symlink/каталогом.
	existing := filepath.Join(ws, "ok.txt")
	if err := os.WriteFile(existing, []byte("ok-orig"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !store.Capture(sess.ID, turnID, "", existing, ws, 0o644, []byte("ok-orig"), true) {
		t.Fatal("Capture ok.txt failed")
	}
	if err := os.WriteFile(existing, []byte("ok-new"), 0o644); err != nil {
		t.Fatal(err)
	}
	createdDir := filepath.Join(ws, "made-dir")
	if !store.Capture(sess.ID, turnID, "", createdDir, ws, 0o644, nil, false) {
		t.Fatal("Capture created dir failed")
	}
	if err := os.MkdirAll(filepath.Join(createdDir, "child"), 0o755); err != nil {
		t.Fatal(err)
	}
	res, err := rt.RevertSessionCheckpoint(sess.ID, turnID)
	if err != nil {
		t.Fatalf("Revert: %v", err)
	}
	if !res.Incomplete {
		t.Error("result.Incomplete must be true for partial checkpoint")
	}
	if res.FilesRestored != 1 || res.FilesRemoved != 0 || len(res.Skipped) != 1 {
		t.Errorf("result = %+v, want restored=1 removed=0 skipped=1", res)
	}
	if !strings.Contains(res.Skipped[0], "made-dir") {
		t.Errorf("skipped = %v, want made-dir mention", res.Skipped)
	}
	if got, _ := os.ReadFile(existing); string(got) != "ok-orig" {
		t.Errorf("ok.txt = %q, want ok-orig", got)
	}
	if _, err := os.Stat(filepath.Join(createdDir, "child")); err != nil {
		t.Errorf("directory created during turn must not be removed: %v", err)
	}
}

func TestRevertRefusesForbiddenPathFromTamperedMeta(t *testing.T) {
	rt, _, ws := newRevertTestRuntime(t)
	sess, err := rt.Storage.CreateSession("forbidden", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	turnID := "6666666666666666"
	f := filepath.Join(ws, "g.txt")
	if err := os.WriteFile(f, []byte("orig"), 0o644); err != nil {
		t.Fatal(err)
	}
	store := snapshots.GetStore(rt.Tctx.DataDir)
	if !store.Capture(sess.ID, turnID, "", f, ws, 0o644, []byte("orig"), true) {
		t.Fatal("Capture failed")
	}
	metaPath := filepath.Join(rt.Tctx.DataDir, "snapshots", sess.ID, "turn-"+turnID, "meta.json")
	raw, _ := os.ReadFile(metaPath)
	var meta snapshots.Meta
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatal(err)
	}
	// Внутри доверенного workspace, но запрещённый путь .git/config.
	forbidden := filepath.Join(ws, ".git", "config")
	meta.Files[0].Abs = forbidden
	meta.Files[0].Rel = ".git/config"
	b, _ := json.MarshalIndent(&meta, "", "  ")
	if err := fsutil.WriteFileAtomic(metaPath, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.RevertSessionCheckpoint(sess.ID, turnID); err == nil {
		t.Fatal("revert into .git via tampered meta must be refused")
	}
	if _, err := os.Stat(forbidden); !os.IsNotExist(err) {
		t.Errorf("forbidden file must not be created: %v", err)
	}
}

func TestListCheckpointsEmptyAndInvalid(t *testing.T) {
	rt, _, _ := newRevertTestRuntime(t)
	list, err := rt.ListSessionCheckpoints("")
	if err != nil || len(list) != 0 {
		t.Fatalf("List(empty) = %v, %v", list, err)
	}
	if _, err := rt.ListSessionCheckpoints("../evil"); err == nil {
		t.Error("List(invalid id) must error")
	}
}
