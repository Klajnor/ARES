package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"ares/internal/agent"
)

func TestPrintEventFileDiffQuietInTextMode(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	out := captureStdout(t, func() {
		printEvent(agent.AgentEvent{Type: agent.EventFileDiff, Role: "worker", Name: "a.go", Result: "+new line", OK: true})
	})
	if strings.TrimSpace(out) != "" {
		t.Errorf("file_diff in text mode must be quiet, got %q", out)
	}
}

func TestFileDiffEventJSONShape(t *testing.T) {
	var buf bytes.Buffer
	writeJSONLine(nil, &buf, agent.AgentEvent{Type: agent.EventFileDiff, Role: "worker", Name: "src/a.go", Result: "+new line", OK: true})
	var got map[string]any
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("JSON event invalid: %v (%s)", err, buf.String())
	}
	if got["type"] != "file_diff" || got["name"] != "src/a.go" || got["result"] != "+new line" || got["role"] != "worker" || got["ok"] != true {
		t.Errorf("file_diff JSON = %#v", got)
	}
}
