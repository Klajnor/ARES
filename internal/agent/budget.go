package agent

import (
	"context"
	"sync"
)

// costTracker — общий счётчик стоимости хода (корневой агент + делегированные субагенты).
// Все поля только под mu (-race: параллельные субагенты и инструменты).
type costTracker struct {
	mu    sync.Mutex
	limit float64
	spent float64
}

// costTrackerCtxKey — ключ трекера в context.Context; вложенные RunAgent (субагенты)
// наследуют уже созданный трекер корневого хода и не переопределяют его лимит.
type costTrackerCtxKey struct{}

func (t *costTracker) add(c float64) {
	if t == nil || c <= 0 {
		return
	}
	t.mu.Lock()
	t.spent += c
	t.mu.Unlock()
}

func (t *costTracker) overBudget() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.limit > 0 && t.spent >= t.limit
}

func (t *costTracker) total() float64 {
	if t == nil {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.spent
}

func costTrackerFromContext(ctx context.Context) *costTracker {
	if ctx == nil {
		return nil
	}
	tr, _ := ctx.Value(costTrackerCtxKey{}).(*costTracker)
	return tr
}
