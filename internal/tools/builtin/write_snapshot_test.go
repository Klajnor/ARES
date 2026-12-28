package builtin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/snapshots"
	"ares/internal/tools"
)

func runTool(t *testing.T, tool tools.Tool, args map[string]any, tctx tools.ToolContext) (string, error) {
	t.Helper()
	return tool.Execute(t.Context(), args, tctx)
}

func TestEditSnapshotFirstTouchAndDiff(t *testing.T) {
	root := t.TempDir()
	dataDir := t.TempDir()
	abs := filepath.Join(root, "a.txt")
	if err := os.WriteFile(abs, []byte("one\ntwo\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	origInfo, err := os.Stat(abs)
	if err != nil {
		t.Fatal(err)
	}
	wantPerm := uint32(origInfo.Mode().Perm())
	var reports []tools.FileDiffReport
	tctx := tools.ToolContext{
		RootDir: root, DataDir: dataDir,
		RootSessionID: "sess-1", TurnID: "0123456789abcdef", TurnBaseLeafID: "leafX",
		ReportDiff: func(rep tools.FileDiffReport) { reports = append(reports, rep) },
	}
	tool := EditTool()
	out1, err := runTool(t, tool, map[string]any{"path": "a.txt", "old_string": "one", "new_string": "ONE"}, tctx)
	if err != nil {
		t.Fatalf("edit 1: %v", err)
	}
	if !strings.HasPrefix(out1, "Изменено: a.txt (замен: 1") || strings.Contains(out1, "ONE") {
		t.Errorf("model result must stay the short old format: %q", out1)
	}
	out2, err := runTool(t, tool, map[string]any{"path": "a.txt", "old_string": "two", "new_string": "TWO"}, tctx)
	if err != nil {
		t.Fatalf("edit 2: %v", err)
	}
	if !strings.HasPrefix(out2, "Изменено: a.txt (замен: 1") {
		t.Errorf("edit 2 result = %q", out2)
	}
	// Первое касание сохранило состояние ДО хода, вторая правка его не затёрла.
	list, err := snapshots.GetStore(dataDir).List("sess-1")
	if err != nil || len(list) != 1 {
		t.Fatalf("List = %+v, %v", list, err)
	}
	meta := list[0]
	if meta.BaseLeafID != "leafX" || len(meta.Files) != 1 {
		t.Fatalf("meta = %+v, want 1 file and BaseLeafID leafX", meta)
	}
	fm := meta.Files[0]
	if !fm.Existed || fm.Rel != "a.txt" || fm.Perm != wantPerm || fm.Perm == 0 {
		t.Errorf("FileMeta = %+v, want Perm %d", fm, wantPerm)
	}
	data, err := snapshots.GetStore(dataDir).ReadBlobData("sess-1", meta.ID, fm)
	if err != nil {
		t.Fatalf("ReadBlobData: %v", err)
	}
	if string(data) != "one\ntwo\n" {
		t.Errorf("snapshot data = %q, want state before first edit", data)
	}
	if len(reports) != 2 {
		t.Fatalf("diff reports = %d, want 2: %+v", len(reports), reports)
	}
	if reports[0].Tool != "edit" || reports[0].Path != "a.txt" || !strings.Contains(reports[0].Diff, "-one") || !strings.Contains(reports[0].Diff, "+ONE") {
		t.Errorf("report[0] = %+v", reports[0])
	}
	if !strings.Contains(reports[1].Diff, "-two") || !strings.Contains(reports[1].Diff, "+TWO") {
		t.Errorf("report[1] diff should use pre-image of second edit: %+v", reports[1])
	}
}

func TestSelfWriteSnapshotsNewFileAndDiff(t *testing.T) {
	root := t.TempDir()
	dataDir := t.TempDir()
	var reports []tools.FileDiffReport
	tctx := tools.ToolContext{
		RootDir: root, DataDir: dataDir,
		RootSessionID: "sess-2", TurnID: "0123456789abcdff", TurnBaseLeafID: "",
		ReportDiff: func(rep tools.FileDiffReport) { reports = append(reports, rep) },
	}
	var tool tools.Tool
	for _, tl := range SelfTools() {
		if tl.Name == "self_write" {
			tool = tl
			break
		}
	}
	if tool.Name == "" {
		t.Fatal("self_write not found")
	}
	out, err := runTool(t, tool, map[string]any{"path": "new.txt", "content": "hello\nworld\n"}, tctx)
	if err != nil {
		t.Fatalf("self_write new: %v", err)
	}
	if out != "Записано: new.txt (12 байт)" {
		t.Errorf("model result changed: %q", out)
	}
	if _, err := runTool(t, tool, map[string]any{"path": "new.txt", "content": "hello\nWORLD\n"}, tctx); err != nil {
		t.Fatalf("self_write existing: %v", err)
	}
	list, err := snapshots.GetStore(dataDir).List("sess-2")
	if err != nil || len(list) != 1 {
		t.Fatalf("List = %+v, %v", list, err)
	}
	if len(list[0].Files) != 1 {
		t.Fatalf("Files = %+v, want exactly 1 first-touch entry", list[0].Files)
	}
	fm := list[0].Files[0]
	if fm.Existed || fm.Blob != "" || fm.Rel != "new.txt" || fm.Perm != 0o644 {
		t.Errorf("new file meta = %+v, want Existed=false", fm)
	}
	if len(reports) != 2 {
		t.Fatalf("reports = %+v, want 2", reports)
	}
	if reports[0].Tool != "self_write" || reports[0].Path != "new.txt" || !strings.Contains(reports[0].Diff, "+hello") {
		t.Errorf("report[0] = %+v", reports[0])
	}
	if !strings.Contains(reports[1].Diff, "-world") || !strings.Contains(reports[1].Diff, "+WORLD") {
		t.Errorf("report[1] = %+v", reports[1])
	}
}

func TestWorkspaceWriteSnapshotAndDiff(t *testing.T) {
	root := t.TempDir()
	ws := t.TempDir()
	dataDir := t.TempDir()
	abs := filepath.Join(ws, "w.txt")
	if err := os.WriteFile(abs, []byte("old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	origInfo, err := os.Stat(abs)
	if err != nil {
		t.Fatal(err)
	}
	wantPerm := uint32(origInfo.Mode().Perm())
	var reports []tools.FileDiffReport
	tctx := tools.ToolContext{
		RootDir: root, DataDir: dataDir, WorkspaceDir: ws, WorkspaceDirs: []string{ws},
		RootSessionID: "sess-3", TurnID: "0123456789abcdee", TurnBaseLeafID: "leaf0",
		ReportDiff: func(rep tools.FileDiffReport) { reports = append(reports, rep) },
	}
	var tool tools.Tool
	for _, tl := range WorkspaceTools() {
		if tl.Name == "workspace_write" {
			tool = tl
			break
		}
	}
	if tool.Name == "" {
		t.Fatal("workspace_write not found")
	}
	out, err := runTool(t, tool, map[string]any{"path": "w.txt", "content": "new\n"}, tctx)
	if err != nil {
		t.Fatalf("workspace_write: %v", err)
	}
	if out != "Записано: w.txt (4 байт)" {
		t.Errorf("model result changed: %q", out)
	}
	if _, err := runTool(t, tool, map[string]any{"path": "w.txt", "content": "newer\n"}, tctx); err != nil {
		t.Fatalf("workspace_write 2: %v", err)
	}
	list, err := snapshots.GetStore(dataDir).List("sess-3")
	if err != nil || len(list) != 1 || len(list[0].Files) != 1 {
		t.Fatalf("List = %+v, %v", list, err)
	}
	fm := list[0].Files[0]
	if !fm.Existed || fm.Perm != wantPerm || fm.Perm == 0 || fm.Rel != "w.txt" {
		t.Errorf("FileMeta = %+v, want Perm %d", fm, wantPerm)
	}
	data, err := snapshots.GetStore(dataDir).ReadBlobData("sess-3", list[0].ID, fm)
	if err != nil || string(data) != "old\n" {
		t.Errorf("blob = %q, %v; want old\\n", data, err)
	}
	if len(reports) != 2 || reports[0].Tool != "workspace_write" || !strings.Contains(reports[0].Diff, "-old") || !strings.Contains(reports[0].Diff, "+new") {
		t.Errorf("reports = %+v", reports)
	}
}

func TestToolsWithoutSnapshotFieldsDoNotCreateSnapshots(t *testing.T) {
	root := t.TempDir()
	dataDir := t.TempDir()
	tctx := tools.ToolContext{RootDir: root, DataDir: dataDir}
	var tool tools.Tool
	for _, tl := range SelfTools() {
		if tl.Name == "self_write" {
			tool = tl
			break
		}
	}
	if _, err := runTool(t, tool, map[string]any{"path": "x.txt", "content": "x"}, tctx); err != nil {
		t.Fatalf("self_write without snapshot fields: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "snapshots")); !os.IsNotExist(err) {
		t.Errorf("snapshots dir must not be created when snapshot fields are empty: %v", err)
	}
}

func TestEditOversizedFileMarksCheckpointIncomplete(t *testing.T) {
	root := t.TempDir()
	dataDir := t.TempDir()
	abs := filepath.Join(root, "big.txt")
	content := strings.Repeat("a", snapshots.MaxSnapshotFileBytes+64) + "\nTOKEN\n"
	if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	tctx := tools.ToolContext{
		RootDir: root, DataDir: dataDir,
		RootSessionID: "sess-big", TurnID: "0123456789abcddd", TurnBaseLeafID: "",
	}
	if _, err := runTool(t, EditTool(), map[string]any{"path": "big.txt", "old_string": "TOKEN", "new_string": "TOKEN2"}, tctx); err != nil {
		t.Fatalf("edit big: %v", err)
	}
	list, err := snapshots.GetStore(dataDir).List("sess-big")
	if err != nil || len(list) != 1 {
		t.Fatalf("List = %+v, %v", list, err)
	}
	if !list[0].Incomplete || len(list[0].Files) != 0 {
		t.Errorf("oversized edit meta = %+v, want Incomplete=true, Files=[]", list[0])
	}
}
