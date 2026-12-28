package permissions

import (
	"fmt"
	"sync"
	"testing"
)

func TestManagerGrantsAndPolicyCopy(t *testing.T) {
	p := Policy{Rules: []Rule{{Tool: "shell_exec", Action: ActionAsk}}}
	m := NewManager(p)
	args := map[string]any{"command": "go test ./..."}
	cmdKey := GrantKey("shell_exec", args)

	if got := m.Decide("shell_exec", "worker", "s1", args); got != ActionAsk {
		t.Fatalf("без гранта: %s, want ask", got)
	}
	m.GrantSession("s1", cmdKey)
	if got := m.Decide("shell_exec", "worker", "s1", args); got != ActionAllow {
		t.Errorf("с грантом s1: %s, want allow", got)
	}
	if got := m.Decide("shell_exec", "worker", "s2", args); got != ActionAsk {
		t.Errorf("другая сессия s2: %s, want ask (гранты изолированы)", got)
	}
	if got := m.Decide("shell_exec", "worker", "", args); got != ActionAsk {
		t.Errorf("пустая сессия: %s, want ask", got)
	}
	if got := m.Decide("shell_exec", "worker", "s1", map[string]any{"command": "rm -rf x"}); got != ActionAsk {
		t.Errorf("другая команда в s1: %s, want ask", got)
	}
	// Пустые значения — no-op.
	m.GrantSession("", cmdKey)
	m.GrantSession("s1", "")
	// Очистка одной сессии и всех.
	m.GrantSession("s2", cmdKey)
	m.ClearSessionGrants("s1")
	if got := m.Decide("shell_exec", "worker", "s1", args); got != ActionAsk {
		t.Errorf("после ClearSessionGrants(s1): %s, want ask", got)
	}
	if got := m.Decide("shell_exec", "worker", "s2", args); got != ActionAllow {
		t.Errorf("s2 должен сохранить грант: %s, want allow", got)
	}
	m.ClearSessionGrants("")
	if got := m.Decide("shell_exec", "worker", "s2", args); got != ActionAsk {
		t.Errorf("после ClearSessionGrants(\"\"): %s, want ask", got)
	}

	// Policy() возвращает копию: мутация снаружи не меняет менеджер.
	got := m.Policy()
	got.Rules[0].Action = ActionDeny
	if d := m.Policy().Rules[0].Action; d != ActionAsk {
		t.Errorf("Policy() вернул алиасинг слайса: %q", d)
	}
	// SetPolicy не сбрасывает гранты.
	m.SetPolicy(Policy{Rules: []Rule{{Tool: "shell_exec", Action: ActionAsk}}})
	m.GrantSession("s1", cmdKey)
	m.SetPolicy(Policy{Rules: []Rule{{Tool: "shell_exec", Action: ActionAsk}}})
	if got := m.Decide("shell_exec", "worker", "s1", args); got != ActionAllow {
		t.Errorf("грант должен пережить SetPolicy: %s, want allow", got)
	}
}

func TestManagerGrantNeverOverridesDeny(t *testing.T) {
	m := NewManager(Policy{Rules: []Rule{{Tool: "shell_exec", Action: ActionAsk}}})
	args := map[string]any{"command": "danger"}
	key := GrantKey("shell_exec", args)
	m.GrantSession("s1", key)
	if got := m.Decide("shell_exec", "worker", "s1", args); got != ActionAllow {
		t.Fatalf("грант при ask: %s, want allow", got)
	}
	// Политика ужесточилась до deny — грант не действует.
	m.SetPolicy(Policy{Rules: []Rule{{Tool: "shell_exec", Action: ActionDeny}}})
	if got := m.Decide("shell_exec", "worker", "s1", args); got != ActionDeny {
		t.Errorf("deny поверх гранта: %s, want deny", got)
	}
	// Явный deny-грант невозможен даже при пустой политике с грантом.
	m2 := NewManager(Policy{Rules: []Rule{{Tool: "self_reset", Action: ActionDeny}}})
	m2.GrantSession("s1", GrantKey("self_reset", nil))
	if got := m2.Decide("self_reset", "worker", "s1", nil); got != ActionDeny {
		t.Errorf("self_reset deny: %s, want deny", got)
	}
}

func TestManagerGrantCap(t *testing.T) {
	m := NewManager(Policy{Rules: []Rule{{Tool: "shell_exec", Action: ActionAsk}}})
	for i := 0; i < maxSessionGrants+50; i++ {
		args := map[string]any{"command": fmt.Sprintf("cmd-%d", i)}
		m.GrantSession("s1", GrantKey("shell_exec", args))
	}
	m.mu.RLock()
	n := len(m.grants["s1"])
	m.mu.RUnlock()
	if n != maxSessionGrants {
		t.Errorf("грантов в сессии = %d, want cap %d", n, maxSessionGrants)
	}
	// Сверх лимита новый грант не добавляется и не паникует.
	m.GrantSession("s1", "extra-key")
	m.mu.RLock()
	if m.grants["s1"]["extra-key"] {
		t.Error("грант сверх лимита не должен добавляться")
	}
	m.mu.RUnlock()
}

// TestManagerConcurrentDecideGrantSetPolicy: Decide из многих горутин параллельно с
// GrantSession/SetPolicy/ClearSessionGrants/Policies — для go test -race.
func TestManagerConcurrentDecideGrantSetPolicy(t *testing.T) {
	m := NewManager(Policy{Rules: []Rule{{Tool: "shell_exec", Action: ActionAsk}}})
	var wg sync.WaitGroup
	for g := 0; g < 10; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			args := map[string]any{"command": fmt.Sprintf("cmd-%d", id)}
			key := GrantKey("shell_exec", args)
			for i := 0; i < 200; i++ {
				_ = m.Decide("shell_exec", "worker", fmt.Sprintf("s%d", id%3), args)
				if i%7 == 0 {
					m.GrantSession(fmt.Sprintf("s%d", id%3), key)
				}
				if i%11 == 0 {
					m.SetPolicy(Policy{Rules: []Rule{{Tool: "shell_exec", Action: ActionAsk}}})
				}
				if i%13 == 0 {
					_ = m.Policy()
				}
				if i%17 == 0 {
					m.ClearSessionGrants(fmt.Sprintf("s%d", id%3))
				}
			}
		}(g)
	}
	wg.Wait()
}
