package permissions

import (
	"strings"
	"testing"
)

// refWildcard — эталонная рекурсивная семантика wildcard с мемоизацией.
func refWildcard(p, s []rune, pi, si int, memo map[[2]int]bool) bool {
	key := [2]int{pi, si}
	if v, ok := memo[key]; ok {
		return v
	}
	var res bool
	switch {
	case pi == len(p):
		res = si == len(s)
	case p[pi] == '*':
		res = refWildcard(p, s, pi+1, si, memo) || (si < len(s) && refWildcard(p, s, pi, si+1, memo))
	case si < len(s) && (p[pi] == '?' || p[pi] == s[si]):
		res = refWildcard(p, s, pi+1, si+1, memo)
	}
	memo[key] = res
	return res
}

func refMatcher(pattern, s string) bool {
	return refWildcard([]rune(pattern), []rune(s), 0, 0, map[[2]int]bool{})
}

// TestWildcardMatchExhaustive сверяет жадный wildcard с эталонной рекурсивной
// семантикой на ВСЕХ паттернах длины 0..5 из {a,b,*,?} и строках длины 0..5 из {a,b}.
func TestWildcardMatchExhaustive(t *testing.T) {
	patAlphabet := []rune{'a', 'b', '*', '?'}
	strAlphabet := []rune{'a', 'b'}
	patterns := []string{""}
	for n := 1; n <= 5; n++ {
		next := make([]string, 0, len(patterns)*len(patAlphabet))
		for _, p := range patterns {
			if len([]rune(p)) != n-1 {
				continue
			}
			for _, r := range patAlphabet {
				next = append(next, p+string(r))
			}
		}
		patterns = append(patterns, next...)
	}
	strs := []string{""}
	for n := 1; n <= 5; n++ {
		next := make([]string, 0, len(strs)*len(strAlphabet))
		for _, s := range strs {
			if len([]rune(s)) != n-1 {
				continue
			}
			for _, r := range strAlphabet {
				next = append(next, s+string(r))
			}
		}
		strs = append(strs, next...)
	}
	pairs := 0
	for _, p := range patterns {
		for _, s := range strs {
			pairs++
			if got, want := wildcardMatch(p, s), refMatcher(p, s); got != want {
				t.Fatalf("wildcardMatch(%q, %q) = %v, want %v", p, s, got, want)
			}
		}
	}
	if pairs < 80000 {
		t.Fatalf("перебор слишком мал: %d пар (паттернов %d, строк %d)", pairs, len(patterns), len(strs))
	}
}

func TestWildcardMatchFeatures(t *testing.T) {
	cases := []struct {
		pat, s string
		want   bool
	}{
		{"*", "", true},
		{"*", "anything/with/slash", true},
		{"src*", "src/internal/agent", true}, // * захватывает /
		{"a**b*", "aXYbZZ", true},
		{"a*b?c", "aXXbYc", true},
		{"a*b?c", "aXXbYZc", false},
		{"?т", "ат", true}, // одна руна, не половина UTF-8
		{"?", "аб", false},
		{"", "", true},
		{"", "a", false},
		{"?", "", false},
	}
	for _, tc := range cases {
		if got := wildcardMatch(tc.pat, tc.s); got != tc.want {
			t.Errorf("wildcardMatch(%q, %q) = %v, want %v", tc.pat, tc.s, got, tc.want)
		}
	}
}

func TestPolicyValidate(t *testing.T) {
	if err := (Policy{}).Validate(); err != nil {
		t.Errorf("пустая политика должна быть валидной: %v", err)
	}
	if err := (Policy{Rules: []Rule{{Tool: " * ", Action: " ALLOW "}}, ReadOnlyShell: " Ask "}).Validate(); err != nil {
		t.Errorf("нормализуемая политика должна быть валидной: %v", err)
	}
	bad := []Policy{
		{Rules: []Rule{{Tool: "", Action: ActionAllow}}},
		{Rules: []Rule{{Tool: "x", Action: "maybe"}}},
		{Rules: []Rule{{Tool: "edit", Action: ActionAsk, SimpleOnly: true}}},
		{Rules: []Rule{{Tool: "*", Action: ActionAsk, SimpleOnly: true}}},
		{ReadOnlyShell: "maybe"},
	}
	for i, p := range bad {
		if err := p.Validate(); err == nil {
			t.Errorf("bad[%d]: expected validation error", i)
		}
	}
	many := Policy{Rules: make([]Rule, maxPolicyRules+1)}
	for i := range many.Rules {
		many.Rules[i] = Rule{Tool: "x", Action: ActionAllow}
	}
	if err := many.Validate(); err == nil {
		t.Error("ожидалась ошибка на >200 правилах")
	}
}

func TestPolicyEvaluateRulesLastWins(t *testing.T) {
	p := Policy{Rules: []Rule{
		{Tool: "shell_exec", Match: "*", Action: ActionAsk},
		{Tool: "shell_exec", Role: "worker*", Action: ActionDeny},
		{Tool: "shell_exec", Match: "go test*", Action: ActionAllow},
		{Tool: "edit", Match: "src/*", Role: "build", Action: ActionAsk},
		{Tool: "mcp_*", Action: ActionDeny},
		{Tool: "mcp_github_*", Action: ActionAllow},
	}}
	cases := []struct {
		tool, role string
		args       map[string]any
		want       string
	}{
		{"shell_exec", "orchestrator", map[string]any{"command": "go test ./..."}, ActionAllow}, // узкое allow позже широкого ask
		{"shell_exec", "orchestrator", map[string]any{"command": "ls"}, ActionAsk},
		{"shell_exec", "worker-1", map[string]any{"command": "go test ./..."}, ActionAllow}, // allow позже deny role тоже побеждает
		{"shell_exec", "worker-1", map[string]any{"command": "ls"}, ActionDeny},
		{"edit", "build", map[string]any{"path": "src/a.go"}, ActionAsk},
		{"edit", "worker", map[string]any{"path": "src/a.go"}, ActionAllow},
		{"edit", "build", map[string]any{"path": "other/a.go"}, ActionAllow},
		{"mcp_github_list", "worker", nil, ActionAllow},
		{"mcp_other_x", "worker", nil, ActionDeny},
		{"self_write", "worker", map[string]any{"path": ".env"}, ActionAllow}, // нет правил — allow
	}
	for _, tc := range cases {
		if got := p.Evaluate(tc.tool, tc.role, tc.args); got != tc.want {
			t.Errorf("Evaluate(%s, %s, %v) = %s, want %s", tc.tool, tc.role, tc.args, got, tc.want)
		}
	}
}

func TestPolicyEvaluateSimpleOnly(t *testing.T) {
	p := Policy{Rules: []Rule{
		{Tool: "shell_exec", Action: ActionAsk},
		{Tool: "shell_exec", Match: "go test*", Action: ActionAllow, SimpleOnly: true},
		{Tool: "shell_exec", Match: "git status*", Action: ActionAllow, SimpleOnly: true},
		{Tool: "shell_exec", Match: "*", Action: ActionAllow, SimpleOnly: true},
	}}
	if got := p.Evaluate("shell_exec", "worker", map[string]any{"command": "go test ./..."}); got != ActionAllow {
		t.Errorf("простая команда: %s, want allow", got)
	}
	controls := []string{
		"go test ./...; Remove-Item x",
		"go test ./... | more",
		"go test ./... && evil",
		"go test ./... > out.txt",
		"go test ./... < in.txt",
		"go test `evil`",
		"go test $(evil)",
		"go test ./...\nevil",
		"go test ./...\revil",
	}
	for _, cmd := range controls {
		if got := p.Evaluate("shell_exec", "worker", map[string]any{"command": cmd}); got != ActionAsk {
			t.Errorf("команда с shell-оператором %q: %s, want ask", cmd, got)
		}
	}
	// SimpleOnly с Match="*" тоже обязан проверять shell-операторы.
	if got := p.Evaluate("shell_exec", "worker", map[string]any{"command": "anything; evil"}); got != ActionAsk {
		t.Errorf("Match=* + SimpleOnly с ';': %s, want ask", got)
	}
	// Без SimpleOnly пользовательское правило сравнивает сырую строку.
	p2 := Policy{Rules: []Rule{{Tool: "shell_exec", Match: "go test*", Action: ActionAllow}}}
	if got := p2.Evaluate("shell_exec", "worker", map[string]any{"command": "go test ./...; rm -rf x"}); got != ActionAllow {
		t.Errorf("SimpleOnly=false: %s, want allow (пользователь явно разрешил шаблон)", got)
	}
}

func TestPolicyEvaluateReadOnlyShell(t *testing.T) {
	p := Policy{ReadOnlyShell: "ask"}
	if got := p.Evaluate("shell_exec", "reviewer", map[string]any{"command": "ls"}); got != ActionAsk {
		t.Errorf("reviewer shell_exec: %s, want ask", got)
	}
	if got := p.Evaluate("shell_exec", "plan", map[string]any{"command": "ls"}); got != ActionAsk {
		t.Errorf("plan shell_exec: %s, want ask", got)
	}
	if got := p.Evaluate("shell_exec", "worker", map[string]any{"command": "ls"}); got != ActionAllow {
		t.Errorf("worker shell_exec: %s, want allow", got)
	}
	if got := p.Evaluate("edit", "reviewer", map[string]any{"path": "a"}); got != ActionAllow {
		t.Errorf("read_only_shell не влияет на edit: %s", got)
	}
	// Явное правило перекрывает стартовое решение read_only_shell.
	p2 := Policy{ReadOnlyShell: "deny", Rules: []Rule{
		{Tool: "shell_exec", Role: "plan", Match: "ls*", Action: ActionAllow},
	}}
	if got := p2.Evaluate("shell_exec", "reviewer", map[string]any{"command": "ls"}); got != ActionDeny {
		t.Errorf("reviewer: %s, want deny", got)
	}
	if got := p2.Evaluate("shell_exec", "plan", map[string]any{"command": "ls -la"}); got != ActionAllow {
		t.Errorf("plan: %s, want allow (правило перекрыло старт)", got)
	}
	// "allow" нормализуется в дефолт (allow) и не ломает другие роли.
	p3 := Policy{ReadOnlyShell: " ALLOW "}
	if got := p3.Evaluate("shell_exec", "reviewer", map[string]any{"command": "ls"}); got != ActionAllow {
		t.Errorf("read_only_shell=allow: %s, want allow", got)
	}
}

func TestPolicyEmptyIsAllowAll(t *testing.T) {
	for _, tool := range []string{"shell_exec", "edit", "self_write", "self_reset", "mcp_x"} {
		if got := (Policy{}).Evaluate(tool, "worker", map[string]any{"command": "rm -rf /", "path": ".git"}); got != ActionAllow {
			t.Errorf("пустая политика %s: %s, want allow", tool, got)
		}
	}
}

func TestSafePreset(t *testing.T) {
	p := SafePreset()
	if err := p.Validate(); err != nil {
		t.Fatalf("SafePreset невалиден: %v", err)
	}
	if p.ReadOnlyShell != "" {
		t.Errorf("SafePreset.ReadOnlyShell = %q, want empty (auto-allow простых проверок работает для всех ролей)", p.ReadOnlyShell)
	}
	allow := []string{"go build ./...", "go vet ./...", "go test ./...", "go list ./...", "git status", "git diff --stat", "git log --oneline", "git show HEAD"}
	for _, cmd := range allow {
		for _, role := range []string{"orchestrator", "reviewer", "plan", "worker"} {
			if got := p.Evaluate("shell_exec", role, map[string]any{"command": cmd}); got != ActionAllow {
				t.Errorf("SafePreset shell_exec %q (%s) = %s, want allow", cmd, role, got)
			}
		}
	}
	ask := []string{
		"go test ./...; Remove-Item -Recurse foo",
		"git status && git push",
		"git status & touch marker.txt",
		"go test $(evil)",
		"powershell Remove-Item x",
		"rm -rf src",
	}
	for _, cmd := range ask {
		if got := p.Evaluate("shell_exec", "orchestrator", map[string]any{"command": cmd}); got != ActionAsk {
			t.Errorf("SafePreset shell_exec %q = %s, want ask", cmd, got)
		}
	}
	if got := p.Evaluate("self_reset", "worker", nil); got != ActionDeny {
		t.Errorf("SafePreset self_reset = %s, want deny", got)
	}
	for _, tool := range []string{"edit", "self_write", "workspace_write", "mcp_github_x"} {
		if got := p.Evaluate(tool, "worker", map[string]any{"path": "src/a.go"}); got != ActionAllow {
			t.Errorf("SafePreset %s = %s, want allow", tool, got)
		}
	}
	if got := SafePreset().Evaluate("shell_exec", "worker", map[string]any{"command": "ls"}); got != ActionAsk {
		t.Errorf("SafePreset ls = %s, want ask", got)
	}
	// Свежий слайс на каждый вызов.
	p1 := SafePreset()
	p1.Rules[0].Action = ActionAllow
	if got := SafePreset().Rules[0].Action; got != ActionDeny {
		t.Errorf("SafePreset делит слайс между вызовами: %q", got)
	}
}

func TestGrantKey(t *testing.T) {
	if a, b := GrantKey("shell_exec", map[string]any{"command": "  go test ./...  "}), GrantKey("shell_exec", map[string]any{"command": "go test ./..."}); a != b {
		t.Errorf("GrantKey shell_exec должен trim: %q != %q", a, b)
	}
	if a, b := GrantKey("shell_exec", map[string]any{"command": "go test ./..."}), GrantKey("shell_exec", map[string]any{"command": "go test ./a"}); a == b {
		t.Error("разные команды получили один GrantKey")
	}
	if a, b := GrantKey("edit", map[string]any{"path": "src/../src/a.go"}), GrantKey("edit", map[string]any{"path": "src/a.go"}); a != b {
		t.Errorf("GrantKey path должен Clean: %q != %q", a, b)
	}
	if a, b := GrantKey("edit", map[string]any{"path": "a.go"}), GrantKey("self_write", map[string]any{"path": "a.go"}); a == b {
		t.Error("GrantKey path должен различать инструменты")
	}
	k1 := GrantKey("task_set_status", map[string]any{"a": 1, "b": "x"})
	k2 := GrantKey("task_set_status", map[string]any{"b": "x", "a": 1})
	if k1 != k2 {
		t.Errorf("GrantKey args должен быть детерминирован: %q != %q", k1, k2)
	}
	if k1 == GrantKey("task_set_status", map[string]any{"a": 2, "b": "x"}) {
		t.Error("GrantKey args должен зависеть от аргументов")
	}
	if got := GrantKey("x", map[string]any{"path": "a/b/../c"}); !strings.HasPrefix(got, "path\x00x\x00") {
		t.Errorf("GrantKey path = %q", got)
	}
}
