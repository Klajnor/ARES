package agent

import (
	"strings"
	"sync"
)

// MessageQueue — потокобезопасная очередь сообщений для активного хода агента:
// steering вставляется в текущий ход после текущего ответа/инструментов,
// follow-up — когда агент уже готов завершить ход.
type MessageQueue struct {
	mu       sync.Mutex
	steering []string
	followUp []string
}

// NewMessageQueue создаёт пустую очередь.
func NewMessageQueue() *MessageQueue {
	return &MessageQueue{}
}

// Steer ставит steering-сообщение (пустой/пробельный текст игнорируется).
func (q *MessageQueue) Steer(text string) {
	if q == nil || strings.TrimSpace(text) == "" {
		return
	}
	q.mu.Lock()
	q.steering = append(q.steering, text)
	q.mu.Unlock()
}

// FollowUp ставит follow-up-сообщение (пустой/пробельный текст игнорируется).
func (q *MessageQueue) FollowUp(text string) {
	if q == nil || strings.TrimSpace(text) == "" {
		return
	}
	q.mu.Lock()
	q.followUp = append(q.followUp, text)
	q.mu.Unlock()
}

// Clear очищает обе очереди.
func (q *MessageQueue) Clear() {
	if q == nil {
		return
	}
	q.mu.Lock()
	q.steering = nil
	q.followUp = nil
	q.mu.Unlock()
}

// Pending возвращает число ожидающих steering и follow-up сообщений.
func (q *MessageQueue) Pending() (steering, followUp int) {
	if q == nil {
		return 0, 0
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.steering), len(q.followUp)
}

// Drain атомарно забирает все оставшиеся сообщения очереди (сначала steering,
// затем follow-up, FIFO внутри каждой очереди) и очищает очереди.
func (q *MessageQueue) Drain() []string {
	if q == nil {
		return nil
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]string, 0, len(q.steering)+len(q.followUp))
	out = append(out, q.steering...)
	out = append(out, q.followUp...)
	q.steering = nil
	q.followUp = nil
	return out
}

// takeSteering забирает все ожидающие steering-сообщения в порядке FIFO.
func (q *MessageQueue) takeSteering() []string {
	if q == nil {
		return nil
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	out := q.steering
	q.steering = nil
	return out
}

// takeFollowUp забирает все ожидающие follow-up-сообщения в порядке FIFO.
func (q *MessageQueue) takeFollowUp() []string {
	if q == nil {
		return nil
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	out := q.followUp
	q.followUp = nil
	return out
}

// takeSteeringOne забирает только первое ожидающее steering-сообщение (FIFO),
// остальные остаются в очереди до следующих опросов.
func (q *MessageQueue) takeSteeringOne() []string {
	if q == nil {
		return nil
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.steering) == 0 {
		return nil
	}
	text := q.steering[0]
	q.steering = q.steering[1:]
	if len(q.steering) == 0 {
		q.steering = nil
	}
	return []string{text}
}

// takeFollowUpOne забирает только первое ожидающее follow-up-сообщение (FIFO),
// остальные остаются в очереди до следующих опросов.
func (q *MessageQueue) takeFollowUpOne() []string {
	if q == nil {
		return nil
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.followUp) == 0 {
		return nil
	}
	text := q.followUp[0]
	q.followUp = q.followUp[1:]
	if len(q.followUp) == 0 {
		q.followUp = nil
	}
	return []string{text}
}
