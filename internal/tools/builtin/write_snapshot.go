package builtin

import (
	"os"
	"strings"

	"ares/internal/snapshots"
	"ares/internal/tools"
)

// snapshotEnabled — включена ли группа снапшотов для текущего хода (Run заполняет
// ToolContext.RootSessionID/TurnID/DataDir; ephemeral --no-session и прямые тесты — пусто).
func snapshotEnabled(tctx tools.ToolContext) bool {
	return strings.TrimSpace(tctx.RootSessionID) != "" &&
		strings.TrimSpace(tctx.TurnID) != "" &&
		strings.TrimSpace(tctx.DataDir) != ""
}

// readWritePreimage читает pre-image существующего файла (≤ MaxSnapshotFileBytes)
// ОДИН раз для снапшота и diff. Для слишком больших/нечитаемых файлов возвращает
// diffOK=false и (best-effort) помечает чекпоинт неполным — правка файла не блокируется.
func readWritePreimage(tctx tools.ToolContext, resolved ResolvedPath, info os.FileInfo, existed bool) (oldBytes []byte, diffOK bool) {
	if !existed || info == nil {
		return nil, true
	}
	if !info.Mode().IsRegular() || info.Size() > snapshots.MaxSnapshotFileBytes {
		if snapshotEnabled(tctx) {
			snapshots.GetStore(tctx.DataDir).MarkIncomplete(tctx.RootSessionID, tctx.TurnID, tctx.TurnBaseLeafID)
		}
		return nil, false
	}
	data, err := os.ReadFile(resolved.Abs)
	if err != nil {
		if snapshotEnabled(tctx) {
			snapshots.GetStore(tctx.DataDir).MarkIncomplete(tctx.RootSessionID, tctx.TurnID, tctx.TurnBaseLeafID)
		}
		return nil, false
	}
	return data, true
}

// recordWriteSnapshot сохраняет первое касание файла в чекпоинт хода (вызывается
// под per-path мьютексом ДО атомарной записи; guards уже проверены инструментом).
func recordWriteSnapshot(tctx tools.ToolContext, resolved ResolvedPath, perm os.FileMode, oldBytes []byte, existed bool) {
	if !snapshotEnabled(tctx) {
		return
	}
	snapshots.GetStore(tctx.DataDir).Capture(
		tctx.RootSessionID, tctx.TurnID, tctx.TurnBaseLeafID,
		resolved.Abs, resolved.Root, perm, oldBytes, existed,
	)
}

// emitWriteDiff отправляет UI-событие file_diff (вызывать ПОСЛЕ отпускания path-lock).
func emitWriteDiff(tctx tools.ToolContext, toolName, path, oldText, newText string) {
	if tctx.ReportDiff == nil {
		return
	}
	diff := buildDiffReport(oldText, newText)
	if diff == "" {
		return
	}
	tctx.ReportDiff(tools.FileDiffReport{Tool: toolName, Path: path, Diff: diff})
}
