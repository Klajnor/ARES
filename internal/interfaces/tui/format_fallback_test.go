package tui

import (
	"strings"
	"testing"

	"ares/internal/agent"
)

func TestFormatEventFallback(t *testing.T) {
	ev := agent.AgentEvent{Type: agent.EventFallback, Role: agent.RoleWorker, Message: "alibaba/qwen4-max"}
	for _, lang := range []string{"en", "ru"} {
		out := FormatEvent(ev, lang, false)
		if !strings.Contains(out, "[worker]") || !strings.Contains(out, "alibaba/qwen4-max") {
			t.Errorf("%s fallback = %q", lang, out)
		}
	}
	dirty := FormatEvent(agent.AgentEvent{Type: agent.EventFallback, Role: agent.RoleWorker, Message: "boom\x1b[2J\x07\nnext"}, "en", false)
	if strings.Contains(dirty, "\x1b[") || strings.Contains(dirty, "\x07") || strings.Count(dirty, "\n") != 1 {
		t.Errorf("fallback message must be cleaned to a single line: %q", dirty)
	}
}
