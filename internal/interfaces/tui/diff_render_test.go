package tui

import (
	"fmt"
	"strings"
	"testing"

	"ares/internal/agent"
	"ares/internal/llm"
)

func TestDiffBlockRenderColorsAndNoModelHistory(t *testing.T) {
	a, _, _, sid, _ := newRevertTestFSApp(t)
	if err := a.rt.Storage.AddMessage(sid, llm.Message{Role: "tool", Content: "Записано: src/a.go (10 байт)"}); err != nil {
		t.Fatal(err)
	}
	a.handleEvent(agent.AgentEvent{
		Type:   agent.EventFileDiff,
		Role:   agent.RoleWorker,
		Name:   "src/a.go",
		Result: "@@ ... @@\n- old line\n+ new line\n  ctx",
	})
	if len(a.blocks) == 0 {
		t.Fatal("no blocks")
	}
	b := a.blocks[len(a.blocks)-1]
	if b.kind != blockDiff {
		t.Fatalf("last block kind = %v, want blockDiff", b.kind)
	}
	if b.name != "src/a.go" || b.role != agent.RoleWorker {
		t.Errorf("diff block = %+v", b)
	}
	th := NewTheme("dark", nil)
	r := newRenderer(th, "en", 100)
	lines := r.BlockLines(b)
	plain := stripSGR(strings.Join(lines, "\n"))
	for _, want := range []string{"src/a.go", "@@ ... @@", "- old line", "+ new line", "ctx"} {
		if !strings.Contains(plain, want) {
			t.Errorf("rendered diff missing %q:\n%s", want, plain)
		}
	}
	plusStyled := "  " + th.Style("+ new line", RoleSuccess)
	minusStyled := "  " + th.Style("- old line", RoleError)
	sawPlus, sawMinus := false, false
	for _, ln := range lines {
		if ln == plusStyled {
			sawPlus = true
		}
		if ln == minusStyled {
			sawMinus = true
		}
	}
	if !sawPlus || !sawMinus {
		t.Errorf("+/- lines not styled with RoleSuccess/RoleError (plus=%v minus=%v)\n%q", sawPlus, sawMinus, lines)
	}
	// Diff не попадает в сообщения модели/Storage.
	msgs, err := a.rt.Storage.GetMessages(sid)
	if err != nil {
		t.Fatal(err)
	}
	sawTool := false
	for _, m := range msgs {
		if strings.Contains(m.Content, "+ new line") || strings.Contains(m.Content, "- old line") {
			t.Errorf("diff content leaked into Storage messages: %+v", m)
		}
		if strings.Contains(m.Content, "Записано: src/a.go") {
			sawTool = true
		}
	}
	if !sawTool {
		t.Errorf("tool result message missing: %+v", msgs)
	}
}

func TestDiffBlockCollapsed40AndVerboseCtrlO(t *testing.T) {
	var sb strings.Builder
	for i := 0; i < 100; i++ {
		fmt.Fprintf(&sb, "+ line %02d\n", i)
	}
	b := block{kind: blockDiff, role: agent.RoleWorker, name: "big.go", text: sb.String()}
	r := newRenderer(NewTheme("mono", nil), "en", 100)
	plain := stripSGR(strings.Join(r.BlockLines(b), "\n"))
	if !strings.Contains(plain, "+ line 00") || !strings.Contains(plain, "+ line 39") {
		t.Errorf("collapsed diff must show first 40 lines:\n%s", plain)
	}
	if strings.Contains(plain, "+ line 40") || strings.Contains(plain, "+ line 60") || strings.Contains(plain, "+ line 99") {
		t.Errorf("collapsed diff must not show lines after 40:\n%s", plain)
	}
	if !strings.Contains(plain, "60 more diff lines") || !strings.Contains(plain, "Ctrl+O") {
		t.Errorf("collapsed diff missing localized 'more' marker:\n%s", plain)
	}
	r.verboseTools = true
	full := stripSGR(strings.Join(r.BlockLines(b), "\n"))
	if !strings.Contains(full, "+ line 99") {
		t.Errorf("verbose (Ctrl+O) diff must show all lines:\n%s", full)
	}
	if strings.Contains(full, "more diff lines") {
		t.Errorf("verbose diff must not show 'more' marker:\n%s", full)
	}
	// В line TUI событие file_diff не печатается (пустая строка).
	if got := FormatEvent(agent.AgentEvent{Type: agent.EventFileDiff, Role: agent.RoleWorker, Name: "a.go", Result: "+x"}, "en", false); got != "" {
		t.Errorf("FormatEvent(EventFileDiff) = %q, want empty for line TUI", got)
	}
}

func TestDiffBlockSanitizesHostileControlSequences(t *testing.T) {
	b := block{kind: blockDiff, role: agent.RoleWorker, name: "evil.go", text: "+ ok\x1b[2J\n- bad\x07line"}
	r := newRenderer(NewTheme("mono", nil), "en", 100)
	out := strings.Join(r.BlockLines(b), "\n")
	if strings.Contains(out, "\x1b[2J") || strings.Contains(out, "\x07") {
		t.Errorf("hostile control sequences not removed from rendered diff: %q", out)
	}
}
