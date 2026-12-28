package permissions

import "sync"

// maxSessionGrants — защита от неограниченного роста сессионных грантов в памяти
// за дни работы (лимит на одну сессию; старые не вытесняются, новые сверх лимита
// игнорируются — пользователь может очистить гранты в меню «Разрешения»).
const maxSessionGrants = 2000

// Manager — потокобезопасная обёртка над политикой с сессионными грантами в памяти.
// Один Manager разделяется всеми AgentSystem одного Runtime, поэтому выданные на
// сессию разрешения переживают создание нового AgentSystem на следующий ход.
type Manager struct {
	mu     sync.RWMutex
	policy Policy
	grants map[string]map[string]bool
}

// NewManager создаёт менеджер с копией политики и пустыми грантами.
func NewManager(p Policy) *Manager {
	return &Manager{policy: p.Normalized(), grants: map[string]map[string]bool{}}
}

// SetPolicy нормализует и заменяет политику (гранты сессий не сбрасываются; deny
// всё равно сильнее любого гранта, т.к. Decide проверяет грант только для ask).
func (m *Manager) SetPolicy(p Policy) {
	if m == nil {
		return
	}
	np := p.Normalized()
	m.mu.Lock()
	m.policy = np
	m.mu.Unlock()
}

// Policy возвращает глубокую копию текущей политики.
func (m *Manager) Policy() Policy {
	if m == nil {
		return Policy{}
	}
	m.mu.RLock()
	p := m.policy.Normalized()
	m.mu.RUnlock()
	return p
}

// Decide возвращает allow | ask | deny с учётом сессионных грантов.
// deny (и allow) возвращаются как есть: грант снимает только ask и никогда
// не перекрывает запрет политики.
func (m *Manager) Decide(toolName, role, sessionID string, args map[string]any) string {
	if m == nil {
		return ActionAllow
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	act := m.policy.Evaluate(toolName, role, args)
	if act != ActionAsk {
		return act
	}
	if sessionID != "" {
		if g := m.grants[sessionID]; g != nil && g[GrantKey(toolName, args)] {
			return ActionAllow
		}
	}
	return ActionAsk
}

// GrantSession запоминает точный вызов (GrantKey) на сессию в памяти до перезапуска.
// Пустой sessionID/key или превышение лимита на сессию — no-op.
func (m *Manager) GrantSession(sessionID, key string) {
	if m == nil || sessionID == "" || key == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	g := m.grants[sessionID]
	if g == nil {
		g = map[string]bool{}
		m.grants[sessionID] = g
	}
	if len(g) >= maxSessionGrants {
		return
	}
	g[key] = true
}

// ClearSessionGrants очищает гранты одной сессии; пустой sessionID — все сессии.
func (m *Manager) ClearSessionGrants(sessionID string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if sessionID == "" {
		m.grants = map[string]map[string]bool{}
		return
	}
	delete(m.grants, sessionID)
}
