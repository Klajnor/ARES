package cli

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestRunExitCodeOnBudgetLimit: ares run при ARES_MAX_COST_USD возвращает exit 2 (как при
// лимите шагов) и печатает локализованную строку event.doneBudget, а не обычный финал.
func TestRunExitCodeOnBudgetLimit(t *testing.T) {
	_, _, _ = setupAutomationTest(t)
	t.Setenv("ARES_LANG", "en")
	t.Setenv("ARES_MODEL_CONTEXT_DETECT", "0")
	t.Setenv("ARES_MAX_COST_USD", "0.05")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"","tool_calls":[{"id":"call_x","type":"function","function":{"name":"no_such_tool","arguments":"{}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":10,"completion_tokens":2,"total_tokens":12,"cost":0.02}}`))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("ARES_BASE_URL", srv.URL)
	t.Setenv("ARES_MODEL", "test-model")

	var code int
	out := captureStdout(t, func() {
		code = Run([]string{"run", "--no-session", "endless tools"})
	})
	if code != 2 {
		t.Fatalf("exit = %d, ожидалось 2 (StopBudget)\n%s", code, out)
	}
	if !strings.Contains(out, "cost budget limit") {
		t.Errorf("stdout без локализованной строки бюджета:\n%s", out)
	}
	if strings.Contains(out, "event.doneBudget") || strings.Contains(out, "done: final answer") {
		t.Errorf("stdout содержит сырой ключ или строку обычного финала:\n%s", out)
	}
}
