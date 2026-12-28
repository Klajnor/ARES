package builtin

import (
	"slices"
	"strings"
	"unicode/utf8"

	"ares/internal/fsutil"
)

const (
	diffReportMaxLines  = 120
	diffReportMaxRunes  = 12000
	diffMaxLCSCells     = 400000
	diffContextLines    = 2
	diffMaxLineRunes    = 300
	diffHunkMarker      = "@@ ... @@"
	diffTruncatedMarker = "... (diff truncated)"
)

type diffOp struct {
	kind byte // ' ', '-', '+'
	text string
}

// buildLineDiff строит компактный построчный diff oldText → newText:
//   - CRLF нормализуется в LF до разбиения (иначе Windows-файл выглядит изменённым целиком);
//   - общий префикс/суффикс строк отрезаются, для середины считается LCS при
//     len(oldMid)*len(newMid) <= 400000 ячеек, иначе — вся середина как - затем +;
//   - длинные неизменённые серии (> 5 строк) сворачиваются до 2 строк контекста
//     с каждой стороны и маркера "@@ ... @@";
//   - формат строк: "-" удалено, "+" добавлено, " " контекст, "@@ ... @@" разрыв;
//   - строгие лимиты maxLines/maxRunes (включая маркер "... (diff truncated)"),
//     гигантские строки обрезаются до 300 рун + "…".
func buildLineDiff(oldText, newText string, maxLines, maxRunes int) string {
	if maxLines <= 0 {
		maxLines = diffReportMaxLines
	}
	if maxRunes <= 0 {
		maxRunes = diffReportMaxRunes
	}
	oldText = strings.ReplaceAll(oldText, "\r\n", "\n")
	newText = strings.ReplaceAll(newText, "\r\n", "\n")
	oldLines := splitDiffLines(oldText)
	newLines := splitDiffLines(newText)
	if slices.Equal(oldLines, newLines) {
		return ""
	}

	limit := len(oldLines)
	if len(newLines) < limit {
		limit = len(newLines)
	}
	prefix := 0
	for prefix < limit && oldLines[prefix] == newLines[prefix] {
		prefix++
	}
	maxSuffix := limit - prefix
	suffix := 0
	for suffix < maxSuffix &&
		oldLines[len(oldLines)-1-suffix] == newLines[len(newLines)-1-suffix] {
		suffix++
	}
	oldMid := oldLines[prefix : len(oldLines)-suffix]
	newMid := newLines[prefix : len(newLines)-suffix]

	ops := make([]diffOp, 0, len(oldMid)+len(newMid)+2*diffContextLines)
	ctxPre := diffMinInt(prefix, diffContextLines)
	for k := prefix - ctxPre; k < prefix; k++ {
		ops = append(ops, diffOp{kind: ' ', text: oldLines[k]})
	}
	if int64(len(oldMid))*int64(len(newMid)) <= diffMaxLCSCells {
		ops = append(ops, lcsMidOps(oldMid, newMid)...)
	} else {
		// Огромная перезапись: не строим квадратичную таблицу — вся середина - затем +.
		for _, ln := range oldMid {
			ops = append(ops, diffOp{kind: '-', text: ln})
		}
		for _, ln := range newMid {
			ops = append(ops, diffOp{kind: '+', text: ln})
		}
	}
	ctxPost := diffMinInt(suffix, diffContextLines)
	for k := 0; k < ctxPost; k++ {
		ops = append(ops, diffOp{kind: ' ', text: oldLines[len(oldLines)-suffix+k]})
	}

	w := &diffWriter{maxLines: maxLines, maxRunes: maxRunes}
	i := 0
	for i < len(ops) && !w.stopped {
		if ops[i].kind != ' ' {
			w.accept(formatDiffOp(ops[i]))
			i++
			continue
		}
		j := i
		for j < len(ops) && ops[j].kind == ' ' {
			j++
		}
		n := j - i
		if n > 2*diffContextLines+1 {
			for k := 0; k < diffContextLines; k++ {
				w.accept(formatDiffOp(ops[i+k]))
			}
			w.accept(diffHunkMarker)
			for k := 0; k < diffContextLines; k++ {
				w.accept(formatDiffOp(ops[j-diffContextLines+k]))
			}
		} else {
			for k := i; k < j; k++ {
				w.accept(formatDiffOp(ops[k]))
			}
		}
		i = j
	}
	return w.finish()
}

func diffMinInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func splitDiffLines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

func formatDiffOp(op diffOp) string {
	text := op.text
	if utf8.RuneCountInString(text) > diffMaxLineRunes {
		text = fsutil.CutRunes(text, diffMaxLineRunes) + "…"
	}
	return string(op.kind) + text
}

func lcsMidOps(oldMid, newMid []string) []diffOp {
	rows, cols := len(oldMid)+1, len(newMid)+1
	dp := make([][]int, rows)
	for i := range dp {
		dp[i] = make([]int, cols)
	}
	for i := len(oldMid) - 1; i >= 0; i-- {
		for j := len(newMid) - 1; j >= 0; j-- {
			switch {
			case oldMid[i] == newMid[j]:
				dp[i][j] = dp[i+1][j+1] + 1
			case dp[i+1][j] >= dp[i][j+1]:
				dp[i][j] = dp[i+1][j]
			default:
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	ops := make([]diffOp, 0, len(oldMid)+len(newMid))
	i, j := 0, 0
	for i < len(oldMid) && j < len(newMid) {
		switch {
		case oldMid[i] == newMid[j]:
			ops = append(ops, diffOp{kind: ' ', text: oldMid[i]})
			i++
			j++
		case dp[i+1][j] >= dp[i][j+1]:
			ops = append(ops, diffOp{kind: '-', text: oldMid[i]})
			i++
		default:
			ops = append(ops, diffOp{kind: '+', text: newMid[j]})
			j++
		}
	}
	for ; i < len(oldMid); i++ {
		ops = append(ops, diffOp{kind: '-', text: oldMid[i]})
	}
	for ; j < len(newMid); j++ {
		ops = append(ops, diffOp{kind: '+', text: newMid[j]})
	}
	return ops
}

// diffWriter накапливает строки diff со строгими лимитами maxLines/maxRunes,
// всегда оставляя место под маркер усечения, если остались невыданные строки.
type diffWriter struct {
	maxLines  int
	maxRunes  int
	lines     []string
	usedRunes int
	pending   string
	hasPend   bool
	stopped   bool
}

func (w *diffWriter) room(line string, reserveMarker bool) bool {
	if len(w.lines)+1 > w.maxLines {
		return false
	}
	need := utf8.RuneCountInString(line)
	if len(w.lines) > 0 {
		need++ // '\n'
	}
	if reserveMarker {
		if len(w.lines)+2 > w.maxLines {
			return false
		}
		need += 1 + utf8.RuneCountInString(diffTruncatedMarker)
	}
	return w.usedRunes+need <= w.maxRunes
}

func (w *diffWriter) push(line string) {
	if len(w.lines) > 0 {
		w.usedRunes++ // '\n'
	}
	w.lines = append(w.lines, line)
	w.usedRunes += utf8.RuneCountInString(line)
}

func (w *diffWriter) accept(line string) {
	if w.stopped {
		return
	}
	if w.hasPend {
		// pending — не последняя строка: оставляем место под маркер усечения.
		if w.room(w.pending, true) {
			w.push(w.pending)
		} else {
			w.stopped = true
			return
		}
	}
	w.pending = line
	w.hasPend = true
}

func (w *diffWriter) finish() string {
	if w.hasPend && !w.stopped {
		if w.room(w.pending, false) {
			w.push(w.pending)
		} else {
			w.stopped = true
		}
	}
	if w.stopped {
		if w.room(diffTruncatedMarker, false) {
			w.push(diffTruncatedMarker)
		}
	}
	return strings.Join(w.lines, "\n")
}

// buildDiffReport — хелпер для инструментов: diff с лимитами по умолчанию.
func buildDiffReport(oldText, newText string) string {
	return buildLineDiff(oldText, newText, diffReportMaxLines, diffReportMaxRunes)
}
