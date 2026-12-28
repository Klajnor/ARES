package builtin

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func diffLineCounts(d string) (plus, minus, ctx, marker int) {
	for _, ln := range strings.Split(d, "\n") {
		switch {
		case ln == "":
		case ln == diffHunkMarker:
			marker++
		case strings.HasPrefix(ln, "+"):
			plus++
		case strings.HasPrefix(ln, "-"):
			minus++
		case strings.HasPrefix(ln, " "):
			ctx++
		}
	}
	return
}

func TestBuildLineDiffEmptyAndEqualEOL(t *testing.T) {
	if got := buildLineDiff("", "", 120, 12000); got != "" {
		t.Errorf("empty vs empty = %q, want empty", got)
	}
	// Главный тест против CRLF-ложного diff: те же строки, разные переводы строк.
	oldText := "line1\r\nline2\r\nline3\r\n"
	newText := "line1\nline2\nline3\n"
	if got := buildLineDiff(oldText, newText, 120, 12000); got != "" {
		t.Errorf("CRLF old vs LF new identical lines = %q, want empty diff", got)
	}
	if got := buildLineDiff("same", "same", 120, 12000); got != "" {
		t.Errorf("identical text = %q, want empty", got)
	}
}

func TestBuildLineDiffSimpleReplaceWithContext(t *testing.T) {
	oldText := "a\nb\nc\nd\ne\nf\n"
	newText := "a\nb\nc\nD\ne\nf\n"
	got := buildLineDiff(oldText, newText, 120, 12000)
	if got == "" {
		t.Fatal("expected non-empty diff")
	}
	plus, minus, ctx, _ := diffLineCounts(got)
	if plus != 1 || minus != 1 {
		t.Errorf("plus=%d minus=%d, want 1/1\ndiff:\n%s", plus, minus, got)
	}
	if ctx == 0 {
		t.Errorf("expected context lines with leading space\ndiff:\n%s", got)
	}
	if !strings.Contains(got, "-d\n") || !strings.Contains(got, "+D\n") {
		t.Errorf("missing -d/+D lines:\n%s", got)
	}
}

func TestBuildLineDiffTwoHunksCollapseLongUnchangedRun(t *testing.T) {
	var oldLines, newLines []string
	for i := 1; i <= 40; i++ {
		oldLines = append(oldLines, fmt.Sprintf("line %02d", i))
		newLines = append(newLines, fmt.Sprintf("line %02d", i))
	}
	oldLines[1] = "changed one"
	newLines[1] = "CHANGED one"
	oldLines[35] = "changed two"
	newLines[35] = "CHANGED two"
	got := buildLineDiff(strings.Join(oldLines, "\n")+"\n", strings.Join(newLines, "\n")+"\n", 120, 12000)
	lines := strings.Split(got, "\n")
	if len(lines) >= 20 {
		t.Errorf("expected compact two-hunk diff (<20 lines), got %d:\n%s", len(lines), got)
	}
	if !strings.Contains(got, diffHunkMarker) {
		t.Errorf("missing hunk separator %q:\n%s", diffHunkMarker, got)
	}
	if strings.Contains(got, "line 20") || strings.Contains(got, "line 18") {
		t.Errorf("middle unchanged lines must be collapsed:\n%s", got)
	}
	plus, minus, _, _ := diffLineCounts(got)
	if plus != 2 || minus != 2 {
		t.Errorf("plus=%d minus=%d, want 2/2\ndiff:\n%s", plus, minus, got)
	}
}

func TestBuildLineDiffLimitsStrictWithMarker(t *testing.T) {
	var sb strings.Builder
	for i := 0; i < 300; i++ {
		fmt.Fprintf(&sb, "new line %03d\n", i)
	}
	const maxLines = 12
	const maxRunes = 260
	got := buildLineDiff("", sb.String(), maxLines, maxRunes)
	lines := strings.Split(got, "\n")
	if len(lines) > maxLines {
		t.Errorf("lines = %d, want <= %d\n%s", len(lines), maxLines, got)
	}
	if utf8.RuneCountInString(got) > maxRunes {
		t.Errorf("runes = %d, want <= %d\n%s", utf8.RuneCountInString(got), maxRunes, got)
	}
	if !strings.Contains(got, diffTruncatedMarker) {
		t.Errorf("truncated diff must include marker %q:\n%s", diffTruncatedMarker, got)
	}
	if !strings.HasPrefix(lines[0], "+new line 000") {
		t.Errorf("first line = %q, want +new line 000", lines[0])
	}
}

func TestBuildLineDiffDeleteAll(t *testing.T) {
	got := buildLineDiff("a\nb\nc\n", "", 120, 12000)
	plus, minus, _, _ := diffLineCounts(got)
	if plus != 0 || minus != 3 {
		t.Errorf("delete all: plus=%d minus=%d, want 0/3\ndiff:\n%s", plus, minus, got)
	}
}

func TestBuildLineDiffHugeMiddleFallbackIsFastAndBounded(t *testing.T) {
	var oldB, newB strings.Builder
	for i := 0; i < 5000; i++ {
		line := strings.Repeat("x", 100)
		if i >= 100 && i < 4900 {
			fmt.Fprintf(&oldB, "old-%04d-%s\n", i, line)
			fmt.Fprintf(&newB, "new-%04d-%s\n", i, line)
		} else {
			fmt.Fprintf(&oldB, "same-%04d-%s\n", i, line)
			fmt.Fprintf(&newB, "same-%04d-%s\n", i, line)
		}
	}
	start := time.Now()
	got := buildLineDiff(oldB.String(), newB.String(), diffReportMaxLines, diffReportMaxRunes)
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("huge diff took %v, want fast fallback (<2s)", elapsed)
	}
	lines := strings.Split(got, "\n")
	if len(lines) > diffReportMaxLines {
		t.Errorf("lines = %d, want <= %d", len(lines), diffReportMaxLines)
	}
	if utf8.RuneCountInString(got) > diffReportMaxRunes {
		t.Errorf("runes = %d, want <= %d", utf8.RuneCountInString(got), diffReportMaxRunes)
	}
	if !strings.Contains(got, diffTruncatedMarker) {
		t.Errorf("expected truncation marker in huge diff")
	}
	_, minus, _, _ := diffLineCounts(got)
	if minus == 0 {
		t.Errorf("fallback diff should contain deletions: minus=%d", minus)
	}
}

func TestBuildLineDiffGiantLineTruncated(t *testing.T) {
	giant := strings.Repeat("y", 50000)
	got := buildLineDiff("small\n"+giant+"\n", "small\nchanged\n", 120, 12000)
	for i, ln := range strings.Split(got, "\n") {
		if utf8.RuneCountInString(ln) > diffMaxLineRunes+2 {
			t.Errorf("output line %d too long: %d runes", i, utf8.RuneCountInString(ln))
		}
	}
	if !strings.Contains(got, "…") {
		t.Errorf("giant line must be truncated with ellipsis")
	}
	if utf8.RuneCountInString(got) > 12000 {
		t.Errorf("runes = %d, want <= 12000", utf8.RuneCountInString(got))
	}
}
