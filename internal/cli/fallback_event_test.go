package cli

import (
	"strings"
	"testing"

	"ares/internal/agent"
)

func TestPrintEventFallback(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	out := captureStdout(t, func() {
		printEvent(agent.AgentEvent{Type: agent.EventFallback, Role: "worker", Message: "alibaba/qwen4-max"})
	})
	if !strings.Contains(out, "[worker]") || !strings.Contains(out, "alibaba/qwen4-max") {
		t.Fatalf("fallback event output = %q", out)
	}
}
