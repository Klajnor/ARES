package web

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// sseWriteTimeout — таймаут одной записи SSE-события в http.ResponseWriter (write-deadline
// через http.ResponseController.SetWriteDeadline перед каждой записью). Переменная, а не
// константа, чтобы тесты могли уменьшить таймаут.
var sseWriteTimeout = 10 * time.Second

// sseMaxQueuedEvents — размер буфера очереди событий SSE-потока. Медленный или зависший
// клиент не блокирует агент: события кладутся в буфер неблокирующе, при переполнении
// поток разрывается и ход отменяется (breakStream).
const sseMaxQueuedEvents = 256

// sseStream — асинхронная запись SSE-событий отдельной writer-горутиной: колбэк событий
// агента (вызывается под внутренним eventMu AgentSystem) только кладёт готовый JSON в
// буфер и никогда не блокируется на сетевой записи.
type sseStream struct {
	ctx        context.Context
	w          http.ResponseWriter
	flusher    http.Flusher
	cancel     context.CancelFunc
	ch         chan []byte
	done       chan struct{}
	writerDone chan struct{}
	closeOnce  sync.Once
	mu         sync.Mutex
	closed     bool
}

// newSSEStream создаёт поток и запускает writer-горутину. cancel отменяет контекст хода
// (runCtx) при разрыве потока (переполнение буфера/ошибка записи).
func newSSEStream(ctx context.Context, w http.ResponseWriter, flusher http.Flusher, cancel context.CancelFunc) *sseStream {
	s := &sseStream{
		ctx:        ctx,
		w:          w,
		flusher:    flusher,
		cancel:     cancel,
		ch:         make(chan []byte, sseMaxQueuedEvents),
		done:       make(chan struct{}),
		writerDone: make(chan struct{}),
	}
	go s.writer()
	return s
}

// writer — единственный, кто пишет в http.ResponseWriter: каждая запись ограничена
// write-deadline sseWriteTimeout; ошибка записи разрывает поток (отменяет ход).
// После выхода best-effort сбрасывает write-deadline (net/http Go 1.27 и сам сбрасывает
// его после возврата обработчика, но сброс здесь делает поведение независимым от этого).
func (s *sseStream) writer() {
	defer close(s.writerDone)
	rc := http.NewResponseController(s.w)
	defer func() { _ = rc.SetWriteDeadline(time.Time{}) }()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-s.done:
			return
		default:
		}
		select {
		case <-s.ctx.Done():
			return
		case <-s.done:
			return
		case data, ok := <-s.ch:
			if !ok {
				return
			}
			// Ошибку SetWriteDeadline игнорируем: httptest.ResponseRecorder и кастомные
			// writer'ы без поддержки дедлайна возвращают ErrNotSupported.
			_ = rc.SetWriteDeadline(time.Now().Add(sseWriteTimeout))
			if _, err := fmt.Fprintf(s.w, "data: %s\n\n", data); err != nil {
				s.breakStream()
				return
			}
			s.flusher.Flush()
		}
	}
}

// Enqueue неблокирующе ставит событие в очередь; при переполнении буфера или уже
// разорванном/закрытом потоке ничего не блокирует и не паникует.
func (s *sseStream) Enqueue(data []byte) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	select {
	case <-s.done:
		s.mu.Unlock()
		return
	case <-s.ctx.Done():
		s.mu.Unlock()
		return
	default:
	}
	select {
	case s.ch <- data:
		s.mu.Unlock()
	default:
		// Буфер полон — медленный клиент: разрываем поток (закрытие — в breakStream).
		s.mu.Unlock()
		s.breakStream()
	}
}

// breakStream идемпотентно разрывает поток: закрывает done и отменяет контекст хода
// (LLM/тулы отменяются, обработчик завершается).
func (s *sseStream) breakStream() {
	s.closeOnce.Do(func() {
		close(s.done)
		if s.cancel != nil {
			s.cancel()
		}
	})
}

// CloseAndWait закрывает очередь (под тем же s.mu, что и Enqueue, чтобы не отправить в
// закрытый канал) и ждёт завершения writer-горутины не дольше timeout (по умолчанию
// sseWriteTimeout+2s). При таймауте разрывает поток и возвращается, не зависая.
func (s *sseStream) CloseAndWait(timeout time.Duration) {
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		close(s.ch)
	}
	s.mu.Unlock()
	if timeout <= 0 {
		timeout = sseWriteTimeout + 2*time.Second
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-s.writerDone:
	case <-timer.C:
		s.breakStream()
	}
}
