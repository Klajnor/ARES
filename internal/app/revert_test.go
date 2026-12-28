package app

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"ares/internal/agent"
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
	if len(meta.Files) != 2 || meta.Files[0].Rel != "f1.txt" || meta.Files[1].Rel != "f2.txt" {
		t.Fatalf("meta.Files order = %+v, want [f1.txt, f2.txt]", meta.Files)
	}
	// Портим блоб ВТОРОГО файла: первый валиден и уже изменён на диске, но не должен
	// быть восстановлен, пока не проверены все блобы.
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	_, _ = gz.Write([]byte("wrong"))
	_ = gz.Close()
	blobPath := filepath.Join(rt.Tctx.DataDir, "snapshots", sess.ID, "turn-"+turnID, meta.Files[1].Blob)
	if err := os.WriteFile(blobPath, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = rt.RevertSessionCheckpoint(sess.ID, turnID)
	if err == nil {
		t.Fatal("revert with corrupted second blob sha256 must fail")
	}
	// Первый файл НЕ должен быть тронут: все блобы проверяются до первой записи.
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

// workspace_write разрешает <workspace>/data/note.txt (первый сегмент data — не запрет
// для workspace_write), поэтому и откат обязан его принимать; .git и реальный dataDir —
// по-прежнему запрещены.
func TestRevertWorkspaceDataSubfolderAndForbiddenAgreement(t *testing.T) {
	rt, _, ws := newRevertTestRuntime(t)
	sess, err := rt.Storage.CreateSession("ws data sub", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	turnID := "7777777777777777"
	tctx := rt.Tctx
	tctx.RootDir = ws
	tctx.WorkspaceDir = ws
	tctx.WorkspaceDirs = []string{ws}
	tctx.RootSessionID = sess.ID
	tctx.TurnID = turnID

	note := filepath.Join(ws, "data", "note.txt")
	if err := os.MkdirAll(filepath.Dir(note), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(note, []byte("before\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wsWrite := revertToolByName(t, builtin.WorkspaceTools(), "workspace_write")
	mustRevertTool(t, wsWrite, map[string]any{"path": "data/note.txt", "content": "mid\n"}, tctx)
	if err := os.WriteFile(note, []byte("after\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	list, err := rt.ListSessionCheckpoints(sess.ID)
	if err != nil || len(list) != 1 || len(list[0].Files) != 1 || list[0].Files[0].Rel != "data/note.txt" || !list[0].Files[0].Existed {
		t.Fatalf("checkpoints = %+v, %v", list, err)
	}
	res, err := rt.RevertSessionCheckpoint(sess.ID, turnID)
	if err != nil {
		t.Fatalf("Revert(data/note.txt): %v", err)
	}
	if res.FilesRestored != 1 || res.FilesRemoved != 0 {
		t.Errorf("result = %+v", res)
	}
	if got, _ := os.ReadFile(note); string(got) != "before\n" {
		t.Errorf("note.txt = %q, want before", got)
	}

	// .git/config в подделанной мете по-прежнему отвергается.
	metaPath := filepath.Join(rt.Tctx.DataDir, "snapshots", sess.ID, "turn-"+turnID, "meta.json")
	raw, err := os.ReadFile(metaPath)
	if err != nil {
		t.Fatal(err)
	}
	var meta snapshots.Meta
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatal(err)
	}
	gitCfg := filepath.Join(ws, ".git", "config")
	meta.Files[0].Abs = gitCfg
	meta.Files[0].Rel = ".git/config"
	b, _ := json.MarshalIndent(&meta, "", "  ")
	if err := fsutil.WriteFileAtomic(metaPath, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.RevertSessionCheckpoint(sess.ID, turnID); err == nil {
		t.Fatal("revert into .git/config via tampered meta must be refused")
	}
	if _, err := os.Stat(gitCfg); !os.IsNotExist(err) {
		t.Errorf(".git/config must not be created: %v", err)
	}
}

// Реальный dataDir (даже с именем, не равным "data", и внутри workspace) защищён
// отдельной проверкой IsInsideDir и откатом по-прежнему отвергается.
func TestRevertRefusesRealDataDirInsideWorkspace(t *testing.T) {
	rootDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(rootDir, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ws := t.TempDir()
	dataDir := filepath.Join(ws, "mydata")
	settingsDir := t.TempDir()
	env := map[string]string{"ARES_LANG": "en", "ARES_HOME": settingsDir, "ARES_DATA_DIR": dataDir}
	rt, err := New(Options{RootDir: rootDir, Workspace: ws, SettingsDir: settingsDir, Env: env})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(rt.Close)
	sess, err := rt.Storage.CreateSession("real data dir", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	turnID := "8888888888888888"
	victim := filepath.Join(dataDir, "victim.txt")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(victim, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	store := snapshots.GetStore(rt.Tctx.DataDir)
	if !store.Capture(sess.ID, turnID, "", victim, ws, 0o644, []byte("orig"), true) {
		t.Fatal("Capture failed")
	}
	_, err = rt.RevertSessionCheckpoint(sess.ID, turnID)
	if err == nil {
		t.Fatal("revert into real dataDir must be refused")
	}
	if !strings.Contains(err.Error(), "data") {
		t.Errorf("error = %v, want dataPath refusal", err)
	}
	if got, _ := os.ReadFile(victim); string(got) != "keep" {
		t.Errorf("victim changed: %q", got)
	}
}

func TestRevertBadBaseLeafRefusedBeforeAnyWrite(t *testing.T) {
	rt, _, ws := newRevertTestRuntime(t)
	sess, err := rt.Storage.CreateSession("bad base leaf", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Storage.AddMessage(sess.ID, llm.Message{Role: "user", Content: "q"}); err != nil {
		t.Fatal(err)
	}
	if err := rt.Storage.AddMessage(sess.ID, llm.Message{Role: "assistant", Content: "a"}); err != nil {
		t.Fatal(err)
	}
	before, _ := rt.Storage.GetSession(sess.ID)
	baseLeaf := before.LeafID
	if baseLeaf == "" {
		t.Fatal("base leaf empty")
	}
	turnID := "9999999999999999"
	f := filepath.Join(ws, "x.txt")
	if err := os.WriteFile(f, []byte("orig"), 0o644); err != nil {
		t.Fatal(err)
	}
	tctx := rt.Tctx
	tctx.RootDir = ws
	tctx.WorkspaceDir = ws
	tctx.WorkspaceDirs = []string{ws}
	tctx.RootSessionID = sess.ID
	tctx.TurnID = turnID
	tctx.TurnBaseLeafID = baseLeaf
	wsWrite := revertToolByName(t, builtin.WorkspaceTools(), "workspace_write")
	mustRevertTool(t, wsWrite, map[string]any{"path": "x.txt", "content": "new"}, tctx)

	metaPath := filepath.Join(rt.Tctx.DataDir, "snapshots", sess.ID, "turn-"+turnID, "meta.json")
	raw, err := os.ReadFile(metaPath)
	if err != nil {
		t.Fatal(err)
	}
	var meta snapshots.Meta
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatal(err)
	}
	meta.BaseLeafID = "no-such-entry-id"
	b, _ := json.MarshalIndent(&meta, "", "  ")
	if err := fsutil.WriteFileAtomic(metaPath, b, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = rt.RevertSessionCheckpoint(sess.ID, turnID)
	if err == nil {
		t.Fatal("revert with unknown BaseLeafID must fail")
	}
	if strings.Contains(err.Error(), "no-such-entry-id") {
		t.Errorf("error should not expose forged entry id: %v", err)
	}
	// Файл на диске не тронут, ветка сессии прежняя.
	if got, _ := os.ReadFile(f); string(got) != "new" {
		t.Errorf("x.txt changed on bad base leaf revert: %q", got)
	}
	after, _ := rt.Storage.GetSession(sess.ID)
	if after == nil || after.LeafID != baseLeaf {
		t.Errorf("session leaf = %+v, want %q", after, baseLeaf)
	}
}

type revertScriptedLLM struct {
	role agent.RoleName
	mu   sync.Mutex
	step int
}

func (l *revertScriptedLLM) Chat(_ context.Context, _ []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	l.mu.Lock()
	step := l.step
	l.step++
	l.mu.Unlock()
	if l.role == agent.RoleBuild && step == 0 {
		return &llm.ChatResponse{
			Message: llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{
				{ID: "w1", Type: "function", Function: llm.FunctionCall{Name: "self_write", Arguments: `{"path":"A.txt","content":"newA\n"}`}},
				{ID: "w2", Type: "function", Function: llm.FunctionCall{Name: "self_write", Arguments: `{"path":"B.txt","content":"newB\n"}`}},
			}},
			FinishReason: "stop",
		}, nil
	}
	return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: "done"}, FinishReason: "stop"}, nil
}

// Откат первого хода новой сессии (BaseLeafID == ""): end-to-end Run → снапшот → Revert.
func TestRevertFirstTurnNewSessionEndToEnd(t *testing.T) {
	rootDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(rootDir, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	settingsDir := t.TempDir()
	env := map[string]string{
		"ARES_LANG":      "en",
		"ARES_HOME":      settingsDir,
		"ARES_DATA_DIR":  filepath.Join(t.TempDir(), "data"),
		"AI_API_KEY":     "sk-test",
		"ARES_MAX_STEPS": "10",
	}
	rt, err := New(Options{
		RootDir: rootDir, Workspace: rootDir, SettingsDir: settingsDir, Env: env,
		LLMFactory: func(role agent.RoleName, _ string) agent.LlmLike { return &revertScriptedLLM{role: role} },
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(rt.Close)
	sess, err := rt.Storage.CreateSession("first turn", "build", "")
	if err != nil {
		t.Fatal(err)
	}
	if sess.LeafID != "" {
		t.Fatalf("new session leaf = %q, want empty", sess.LeafID)
	}
	aPath := filepath.Join(rootDir, "A.txt")
	if err := os.WriteFile(aPath, []byte("origA\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bPath := filepath.Join(rootDir, "B.txt")
	sys, err := rt.NewAgentSystem(nil)
	if err != nil {
		t.Fatalf("NewAgentSystem: %v", err)
	}
	out, err := sys.Run(context.Background(), agent.RoleBuild, "change files", agent.RunOptions{SessionID: sess.ID})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out == nil || out.Text != "done" {
		t.Fatalf("outcome = %+v", out)
	}
	if got, _ := os.ReadFile(aPath); string(got) != "newA\n" {
		t.Fatalf("A.txt after run = %q", got)
	}
	if got, _ := os.ReadFile(bPath); string(got) != "newB\n" {
		t.Fatalf("B.txt after run = %q", got)
	}
	list, err := rt.ListSessionCheckpoints(sess.ID)
	if err != nil || len(list) != 1 {
		t.Fatalf("checkpoints = %+v, %v", list, err)
	}
	cp := list[0]
	if cp.BaseLeafID != "" || len(cp.Files) != 2 {
		t.Fatalf("checkpoint = %+v", cp)
	}
	entriesBefore, err := rt.Storage.GetEntries(sess.ID)
	if err != nil || len(entriesBefore) == 0 {
		t.Fatalf("entries before revert = %d, %v", len(entriesBefore), err)
	}

	res, err := rt.RevertSessionCheckpoint(sess.ID, cp.ID)
	if err != nil {
		t.Fatalf("Revert: %v", err)
	}
	if res.BaseLeafID != "" || res.FilesRestored != 1 || res.FilesRemoved != 1 {
		t.Errorf("result = %+v", res)
	}
	if got, _ := os.ReadFile(aPath); string(got) != "origA\n" {
		t.Errorf("A.txt after revert = %q, want origA", got)
	}
	if _, err := os.Stat(bPath); !os.IsNotExist(err) {
		t.Errorf("B.txt must be removed after revert: %v", err)
	}
	after, _ := rt.Storage.GetSession(sess.ID)
	if after == nil || after.LeafID != "" || !after.LeafCleared {
		t.Errorf("session after revert = %+v, want LeafID=\"\" LeafCleared=true", after)
	}
	msgs, err := rt.Storage.GetMessages(sess.ID)
	if err != nil || len(msgs) != 0 {
		t.Errorf("messages after revert = %d, %v; want 0", len(msgs), err)
	}
	entriesAfter, err := rt.Storage.GetEntries(sess.ID)
	if err != nil || len(entriesAfter) != len(entriesBefore) {
		t.Errorf("entries after revert = %d, want %d preserved", len(entriesAfter), len(entriesBefore))
	}
	found, err := rt.LatestCheckpointByBaseLeaf(sess.ID, "")
	if err != nil || found == nil || found.ID != cp.ID {
		t.Errorf("LatestCheckpointByBaseLeaf(\"\") = %+v, %v; want %s", found, err, cp.ID)
	}
}
