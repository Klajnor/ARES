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
	// SimpleOnly проверяет shell_exec без учёта регистра (согласовано с Evaluate).
	if err := (Policy{Rules: []Rule{{Tool: "SHELL_EXEC", Action: ActionAllow, SimpleOnly: true}}}).Validate(); err != nil {
		t.Errorf("SimpleOnly для SHELL_EXEC должен быть валиден: %v", err)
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
		{Tool: "edit", Match: "src/secret*", Role: "REVIEWER", Action: ActionDeny},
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
		{"edit", "reviewer", map[string]any{"path": "src/secret/a.go"}, ActionDeny}, // Role матчится без учёта регистра
		{"edit", "REVIEWER", map[string]any{"path": "src/secret/a.go"}, ActionDeny},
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
		"go test (evil)",
		"go test @(evil)",
		"go test { evil }",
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

// TestHasShellControlCharacters: каждый запрещённый символ по отдельности делает
// команду не-простой (SimpleOnly правило не срабатывает); легитимные флаги без них — простые.
func TestHasShellControlCharacters(t *testing.T) {
	controls := []struct {
		name string
		cmd  string
	}{
		{"semicolon", "go test ;"},
		{"pipe", "go test |"},
		{"ampersand", "go test &"},
		{"gt", "go test >"},
		{"lt", "go test <"},
		{"backtick", "go test `"},
		{"newline", "go test \n"},
		{"cr", "go test \r"},
		{"open_paren", "go test ("},
		{"close_paren", "go test )"},
		{"at", "go test @"},
		{"open_brace", "go test {"},
		{"close_brace", "go test }"},
		{"subshell", "go test $("},
	}
	for _, tc := range controls {
		if !hasShellControl(tc.cmd) {
			t.Errorf("hasShellControl(%q) = false, want true (%s)", tc.cmd, tc.name)
		}
		// Через Evaluate: правило allow с SimpleOnly не должно срабатывать.
		p := Policy{Rules: []Rule{
			{Tool: "shell_exec", Action: ActionAsk},
			{Tool: "shell_exec", Match: "go test*", Action: ActionAllow, SimpleOnly: true},
		}}
		if got := p.Evaluate("shell_exec", "worker", map[string]any{"command": tc.cmd}); got != ActionAsk {
			t.Errorf("SimpleOnly %q (%s): %s, want ask", tc.cmd, tc.name, got)
		}
	}
	plains := []string{
		"go test ./internal/permissions -run TestX -count=1",
		"git diff --stat HEAD~1",
		"go test -run TestExecGroup ./...",
		"go build ./cmd/...",
		"go test -exec cmd .", // запятые/дефисы не control; опасный флаг ловит SafePreset override
	}
	for _, cmd := range plains {
		if hasShellControl(cmd) {
			t.Errorf("hasShellControl(%q) = true, want false", cmd)
		}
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
	allow := []string{
		"go build ./...", "go vet ./...", "go test ./...", "go list ./...",
		"git status", "git diff --stat", "git log --oneline", "git show HEAD",
		"go test ./internal/permissions -run TestX -count=1",
		"go test -run TestExecGroup ./...",
		"go test -run TestExec ./...",
		"go build ./cmd/...",
		"git diff --stat HEAD~1",
	}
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
		"go test (Set-Content -Path marker.txt -Value pwned)",
		"go test @(Write-Output x)",
		"go test { Write-Output x }",
		"powershell Remove-Item x",
		"rm -rf src",
		// Опасные флаги запуска внешних программ — ask (override после auto-allow).
		"go test -exec cmd .",
		"go test -exec=cmd .",
		"go test --exec cmd .",
		"go test --exec=cmd .",
		"go test -toolexec wrapper .",
		"go build -toolexec=wrapper ./...",
		"go build --toolexec wrapper ./...",
		"go test\t-exec\tcmd .",
		"git diff --ext-diff .",
		"git log --ext-diff",
		"git show --textconv HEAD:file",
		"git diff\t--ext-diff",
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

// TestPolicyAgentViewHelpers: экспортируемые хелперы для экрана прав агента
// (AppliesToRole/AppliesToTool/Conditional/IsReadOnlyRole/EffectiveDecision).
func TestPolicyAgentViewHelpers(t *testing.T) {
	// AppliesToRole
	for _, tc := range []struct {
		ruleRole, role string
		want           bool
	}{
		{"", "worker", true},
		{"*", "worker", true},
		{"worker", "worker", true},
		{"worker", "Worker", true},
		{"work*", "worker", true},
		{"work*", "reviewer", false},
		{"reviewer", "worker", false},
	} {
		if got := (Rule{Role: tc.ruleRole}).AppliesToRole(tc.role); got != tc.want {
			t.Errorf("Rule{Role:%q}.AppliesToRole(%q) = %v, want %v", tc.ruleRole, tc.role, got, tc.want)
		}
	}
	// AppliesToTool
	for _, tc := range []struct {
		ruleTool, tool string
		want           bool
	}{
		{"*", "shell_exec", true},
		{"shell_exec", "shell_exec", true},
		{"shell_exec", "edit", false},
		{"mcp_*", "mcp_srv_tool", true},
		{"", "shell_exec", false},
	} {
		if got := (Rule{Tool: tc.ruleTool}).AppliesToTool(tc.tool); got != tc.want {
			t.Errorf("Rule{Tool:%q}.AppliesToTool(%q) = %v, want %v", tc.ruleTool, tc.tool, got, tc.want)
		}
	}
	// Conditional
	for _, tc := range []struct {
		rule      Rule
		shellTool bool
		want      bool
	}{
		{Rule{}, false, false},
		{Rule{Match: "*"}, false, false},
		{Rule{Match: "go test*"}, false, true},
		{Rule{SimpleOnly: true, Match: "*"}, true, true},
		{Rule{SimpleOnly: true, Match: "*"}, false, false},
	} {
		if got := tc.rule.Conditional(tc.shellTool); got != tc.want {
			t.Errorf("Rule{Tool:%q, Match:%q, SimpleOnly:%v}.Conditional(%v) = %v, want %v",
				tc.rule.Tool, tc.rule.Match, tc.rule.SimpleOnly, tc.shellTool, got, tc.want)
		}
	}
	// IsReadOnlyRole
	for _, name := range []string{"reviewer", "plan", "explore"} {
		if !IsReadOnlyRole(name) {
			t.Errorf("IsReadOnlyRole(%q) = false, want true", name)
		}
	}
	if IsReadOnlyRole("worker") {
		t.Error("IsReadOnlyRole(worker) = true, want false")
	}

	// EffectiveDecision
	p := Policy{Rules: []Rule{
		{Tool: "shell_exec", Action: ActionAsk},
		{Tool: "shell_exec", Match: "go test*", Action: ActionAllow, SimpleOnly: true},
		{Tool: "shell_exec", Role: "reviewer", Action: ActionDeny},
	}}
	if dec, cond := p.EffectiveDecision("shell_exec", "worker"); dec != ActionAsk || len(cond) != 1 || cond[0] != 2 {
		t.Errorf("worker/shell_exec = %q %v, want ask [2]", dec, cond)
	}
	if dec, cond := p.EffectiveDecision("shell_exec", "reviewer"); dec != ActionDeny || len(cond) != 1 || cond[0] != 2 {
		t.Errorf("reviewer/shell_exec = %q %v, want deny [2]", dec, cond)
	}
	if dec, cond := p.EffectiveDecision("edit", "worker"); dec != ActionAllow || len(cond) != 0 {
		t.Errorf("worker/edit = %q %v, want allow nil", dec, cond)
	}
	// Стартовое решение read-only роли (ReadOnlyShell) перекрывается правилом reviewer deny.
	ro := Policy{Rules: []Rule{{Tool: "shell_exec", Role: "reviewer", Action: ActionDeny}}, ReadOnlyShell: ActionAsk}
	if dec, _ := ro.EffectiveDecision("shell_exec", "reviewer"); dec != ActionDeny {
		t.Errorf("reviewer/shell_exec with ReadOnlyShell=ask + deny rule = %q, want deny", dec)
	}
	// Без правила reviewer deny действует стартовое read-only решение ask.
	roOnly := Policy{ReadOnlyShell: ActionAsk}
	if dec, cond := roOnly.EffectiveDecision("shell_exec", "reviewer"); dec != ActionAsk || len(cond) != 0 {
		t.Errorf("reviewer/shell_exec with ReadOnlyShell=ask = %q %v, want ask nil", dec, cond)
	}
}
