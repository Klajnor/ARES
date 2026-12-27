package agent

import (
	"sync"
	"time"

	"ares/internal/storage"
)

// activityHeartbeatInterval — период обновления updated_at метки активности
// сессии, пока идёт ход (подменяется в тестах).
var activityHeartbeatInterval = 2 * time.Second

// startSessionActivity помечает сессию как "running" от имени текущего процесса
// и запускает heartbeat до вызова возвращаемой функции остановки. Останов
// дожидается горутины и снимает только свою метку (чужую не затирает).
func (s *AgentSystem) startSessionActivity(sessionID string) func() {
	if s.Storage == nil || sessionID == "" {
		return func() {}
	}
	_ = s.Storage.SetSessionActivity(sessionID, storage.ActivityRunning)
	stopped := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(activityHeartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stopped:
				return
			case <-ticker.C:
				// kind сохраняется: TUI мог выставить "waiting" для ask_user.
				_ = s.Storage.HeartbeatSessionActivity(sessionID)
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			close(stopped)
			<-done
			_ = s.Storage.ClearOwnSessionActivity(sessionID)
		})
	}
}
