// Package permissions — потокобезопасная политика подтверждения вызовов инструментов:
// правила allow/ask/deny по инструменту/роли/предмету (команда или путь) и сессионные
// гранты в памяти. Зависит только от stdlib, поэтому пакет могут импортировать tools,
// agent, app и tui без циклов.
package permissions

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
)

// Действия политики.
const (
	ActionAllow = "allow"
	ActionAsk   = "ask"
	ActionDeny  = "deny"
)

// maxPolicyRules — защита от бесконечно больших конфигов в БД.
const maxPolicyRules = 200

// Rule — одно правило политики. Порядок правил важен: последнее подошедшее правило
// побеждает (last-match-wins), поэтому специфичные allow ставятся ПОСЛЕ общих ask.
type Rule struct {
	// Tool — обязательное имя инструмента или wildcard (*/?) по имени.
	Tool string `json:"tool"`
	// Role — необязательный wildcard по имени роли; пусто или * — любая роль.
	Role string `json:"role,omitempty"`
	// Match — необязательный wildcard по предмету вызова: command для shell_exec,
	// path для файловых тулов (любой тул с строковым path); пусто или * — любой.
	Match string `json:"match,omitempty"`
	// Action — allow | ask | deny.
	Action string `json:"action"`
	// SimpleOnly (только для shell_exec) — правило не матчит команды с shell-операторами
	// склейки/перенаправления/подстановки: ; | & > < ` переносы строк, ( ) @ { } (включая
	// PowerShell подвыражения (...)/@(...) и блоки { }).
	SimpleOnly bool `json:"simple_only,omitempty"`
}

// Policy — политика разрешений инструментов (хранится в settings как JSON).
type Policy struct {
	Rules []Rule `json:"rules"`
	// ReadOnlyShell — стартовое решение для shell_exec у ролей только для чтения
	// (reviewer, plan, explore): "" или "allow" (по умолчанию как раньше), "ask", "deny".
	// Пользовательские Rules применяются после него и могут уточнить решение.
	ReadOnlyShell string `json:"read_only_shell,omitempty"`
}

// Normalized возвращает копию политики с нормализованными полями и собственным слайсом
// Rules (без алиасинга с исходным).
func (p Policy) Normalized() Policy {
	out := Policy{ReadOnlyShell: normalizeReadOnlyShell(p.ReadOnlyShell)}
	if len(p.Rules) > 0 {
		out.Rules = make([]Rule, len(p.Rules))
		for i, r := range p.Rules {
			out.Rules[i] = Rule{
				Tool:       strings.TrimSpace(r.Tool),
				Role:       strings.TrimSpace(r.Role),
				Match:      r.Match,
				Action:     normalizeAction(r.Action),
				SimpleOnly: r.SimpleOnly,
			}
		}
	}
	return out
}

func normalizeAction(a string) string {
	return strings.ToLower(strings.TrimSpace(a))
}

func normalizeReadOnlyShell(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	if v == ActionAllow {
		return ""
	}
	return v
}

// Validate проверяет политику (после нормализации); ошибки на английском — внутренние,
// UI оборачивает их в локализованный шаблон.
func (p Policy) Validate() error {
	np := p.Normalized()
	if len(p.Rules) > maxPolicyRules {
		return fmt.Errorf("too many rules: %d (max %d)", len(p.Rules), maxPolicyRules)
	}
	for i, r := range np.Rules {
		if r.Tool == "" {
			return fmt.Errorf("rule %d: empty tool", i+1)
		}
		switch r.Action {
		case ActionAllow, ActionAsk, ActionDeny:
		default:
			return fmt.Errorf("rule %d: invalid action %q (want allow/ask/deny)", i+1, p.Rules[i].Action)
		}
		if r.SimpleOnly && !isShellExecTool(r.Tool) {
			return fmt.Errorf("rule %d: simple_only is only allowed for shell_exec", i+1)
		}
	}
	switch np.ReadOnlyShell {
	case "", ActionAsk, ActionDeny:
	default:
		return fmt.Errorf("invalid read_only_shell %q (want allow/ask/deny)", p.ReadOnlyShell)
	}
	return nil
}

// Evaluate возвращает решение чистой политики (без сессионных грантов): allow | ask | deny.
// Порядок: стартовое решение (ReadOnlyShell для shell_exec у read-only ролей, иначе allow),
// затем Rules по порядку — каждое подошедшее правило перекрывает решение (last-match-wins).
func (p Policy) Evaluate(toolName, role string, args map[string]any) string {
	decision := ActionAllow
	shellTool := isShellExecTool(toolName)
	if shellTool && isReadOnlyRole(strings.ToLower(strings.TrimSpace(role))) {
		if ro := normalizeReadOnlyShell(p.ReadOnlyShell); ro != "" {
			decision = ro
		}
	}
	subject := subjectFromArgs(toolName, args)
	for _, r := range p.Rules {
		if !r.AppliesToTool(toolName) || !r.AppliesToRole(role) {
			continue
		}
		matchPat := strings.TrimSpace(r.Match)
		matchOK := true
		if matchPat != "" && matchPat != "*" {
			matchOK = wildcardMatch(matchPat, subject)
		}
		// SimpleOnly не должен обходиться через Match="*": проверка отдельная и обязательная.
		simpleOK := true
		if r.SimpleOnly && shellTool {
			simpleOK = !hasShellControl(subject)
		}
		if !matchOK || !simpleOK {
			continue
		}
		act := normalizeAction(r.Action)
		if act == ActionAllow || act == ActionAsk || act == ActionDeny {
			decision = act
		}
	}
	return decision
}

// AppliesToRole сообщает, что правило применимо к роли: пустой Role или "*" — любая роль,
// иначе wildcard по имени роли (без учёта регистра, как в Evaluate).
func (r Rule) AppliesToRole(role string) bool {
	rolePat := strings.ToLower(strings.TrimSpace(r.Role))
	if rolePat == "" || rolePat == "*" {
		return true
	}
	return wildcardMatch(rolePat, strings.ToLower(strings.TrimSpace(role)))
}

// AppliesToTool сообщает, что правило покрывает инструмент (wildcard по имени Tool;
// пустой Tool не покрывает ничего).
func (r Rule) AppliesToTool(toolName string) bool {
	toolPat := strings.TrimSpace(r.Tool)
	return toolPat != "" && wildcardMatch(toolPat, toolName)
}

// Conditional сообщает, что результат правила зависит от аргументов вызова: непустой Match
// (не "*") или SimpleOnly для shell_exec — без аргументов такое правило может не сработать.
func (r Rule) Conditional(shellTool bool) bool {
	if m := strings.TrimSpace(r.Match); m != "" && m != "*" {
		return true
	}
	return r.SimpleOnly && shellTool
}

// IsReadOnlyRole сообщает, что роль только для чтения (reviewer, plan, explore).
func IsReadOnlyRole(role string) bool {
	return isReadOnlyRole(strings.ToLower(strings.TrimSpace(role)))
}

// EffectiveDecision возвращает базовое решение политики для инструмента без аргументов
// (стартовое решение ReadOnlyShell для shell_exec у read-only ролей, затем безусловные
// правила, last-match-wins — то же, что Evaluate(toolName, role, nil)) и номера (1-based,
// в порядке применения) применимых условных правил (AppliesToRole && AppliesToTool &&
// Conditional) — они могут изменить решение в зависимости от аргументов вызова.
func (p Policy) EffectiveDecision(toolName, role string) (decision string, conditionalRules []int) {
	decision = p.Evaluate(toolName, role, nil)
	shellTool := isShellExecTool(toolName)
	for i, r := range p.Rules {
		if r.AppliesToTool(toolName) && r.AppliesToRole(role) && r.Conditional(shellTool) {
			conditionalRules = append(conditionalRules, i+1)
		}
	}
	return decision, conditionalRules
}

func isReadOnlyRole(role string) bool {
	return role == "reviewer" || role == "plan" || role == "explore"
}

// subjectFromArgs извлекает предмет вызова для Match: command у shell_exec,
// path у остальных тулов с строковым path.
func subjectFromArgs(toolName string, args map[string]any) string {
	if len(args) == 0 {
		return ""
	}
	if isShellExecTool(toolName) {
		s, _ := args["command"].(string)
		return s
	}
	if p, ok := args["path"].(string); ok {
		return p
	}
	return ""
}

// isShellExecTool — сравнение имени shell_exec без учёта регистра (согласовано между
// Validate для SimpleOnly и Evaluate/выбором предмета command).
func isShellExecTool(name string) bool {
	return strings.EqualFold(strings.TrimSpace(name), "shell_exec")
}

// shellControlChars — символы, запрещённые в простой команде для правил SimpleOnly:
// shell-склейка/перенаправление/подстановка ; | & > < ` переносы строк, а также
// скобки ( ) (PowerShell выполняет pipeline внутри (...)/@(...) в позиции аргумента
// даже у нативных программ, поэтому $( и (...) блокируются), @ (array subexpression /
// splatting) и { } (script blocks) — fail-closed.
const shellControlChars = ";|&><`\n\r()@{}"

// hasShellControl сообщает, есть ли в команде shell-операторы/подвыражения. Простая
// команда без них — false.
func hasShellControl(cmd string) bool {
	return strings.ContainsAny(cmd, shellControlChars)
}

// wildcardMatch — жадный wildcard: * — любая последовательность (включая / и \),
// ? — одна руна. O(len(pattern)+len(s)), без рекурсивного бэктрекинга.
func wildcardMatch(pattern, s string) bool {
	p := []rune(pattern)
	r := []rune(s)
	i, j := 0, 0
	star := -1
	matchPos := 0
	for i < len(r) {
		switch {
		case j < len(p) && (p[j] == '?' || p[j] == r[i]):
			i++
			j++
		case j < len(p) && p[j] == '*':
			star = j
			matchPos = i
			j++
		case star != -1:
			j = star + 1
			matchPos++
			i = matchPos
		default:
			return false
		}
	}
	for j < len(p) && p[j] == '*' {
		j++
	}
	return j == len(p)
}

// SafePreset возвращает готовый безопасный пресет (свежий слайс на каждый вызов):
// self_reset запрещён; shell_exec по умолчанию спрашивает; простые проверочные команды
// (go build/vet/test/list, git status/diff/log/show) без shell-операторов разрешены;
// файловые тулы (path-guarded) и mcp_* остаются allow.
func SafePreset() Policy {
	rules := []Rule{
		{Tool: "self_reset", Action: ActionDeny},
		{Tool: "shell_exec", Match: "*", Action: ActionAsk},
	}
	for _, pat := range []string{
		"go build*", "go vet*", "go test*", "go list*",
		"git status*", "git diff*", "git log*", "git show*",
	} {
		rules = append(rules, Rule{Tool: "shell_exec", Match: pat, Action: ActionAllow, SimpleOnly: true})
	}
	// Опасные флаги, запускающие внешние программы (go -exec/-toolexec, git --ext-diff/
	// --textconv), идут ПОСЛЕ auto-allow и перекрывают их в ask (last-match-wins); ловим
	// и одно-, и двухдефисные варианты Go flag, и разделитель пробелом или табуляцией.
	for _, flag := range []string{"-exec", "-toolexec", "--exec", "--toolexec", "--ext-diff", "--textconv"} {
		for _, sep := range []string{" ", "\t"} {
			rules = append(rules, Rule{Tool: "shell_exec", Match: "*" + sep + flag + "*", Action: ActionAsk})
		}
	}
	return Policy{Rules: rules}
}

// GrantKey — ключ сессионного гранта для вызова: точная команда shell_exec,
// точный путь для тула с path, иначе точные аргументы (json.Marshal детерминирован
// по ключам map).
func GrantKey(toolName string, args map[string]any) string {
	if toolName == "shell_exec" {
		cmd, _ := args["command"].(string)
		return "cmd\x00" + strings.TrimSpace(cmd)
	}
	if p, ok := args["path"].(string); ok {
		return "path\x00" + toolName + "\x00" + filepath.Clean(p)
	}
	data, err := json.Marshal(args)
	if err != nil {
		return "args\x00" + toolName
	}
	return "args\x00" + toolName + "\x00" + string(data)
}
