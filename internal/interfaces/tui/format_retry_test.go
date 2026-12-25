package tui

import (
	"strings"
	"testing"

	"ares/internal/agent"
)

func TestFormatEventRetry(t *testing.T) {
	ev := agent.AgentEvent{Type: agent.EventRetry, Role: agent.RoleOrchestrator, Attempt: 2, Message: "http 503"}
	en := FormatEvent(ev, "en", false)
	for _, want := range []string{"[orchestrator]", "retry #2", "http 503"} {
		if !strings.Contains(en, want) {
			t.Errorf("en retry = %q, want %q", en, want)
		}
	}
	ru := FormatEvent(ev, "ru", false)
	for _, want := range []string{"[orchestrator]", "повтор #2", "http 503"} {
		if !strings.Contains(ru, want) {
			t.Errorf("ru retry = %q, want %q", ru, want)
		}
	}

	dirty := FormatEvent(agent.AgentEvent{Type: agent.EventRetry, Role: agent.RoleWorker, Attempt: 1, Message: "boom\x1b[2J\x07\nnext"}, "en", false)
	if strings.Contains(dirty, "\x1b[") || strings.Contains(dirty, "\x07") || strings.Count(dirty, "\n") != 1 {
		t.Errorf("retry message must be cleaned to a single line: %q", dirty)
	}
}
