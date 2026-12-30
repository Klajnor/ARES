package web

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ares/internal/agent"
	"ares/internal/i18n"
	"ares/internal/llm"
)

func waitHandlerDone(t *testing.T, done <-chan struct{}, timeout time.Duration) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(timeout):
		t.Fatalf("обработчик не завершился за %v", timeout)
	}
}

// TestDeleteSessionConflictDuringActiveTurn: DELETE во время активного web-хода этой сессии
// отклоняется 409 без удаления; после завершения хода повторный DELETE удаляет сессию.
func TestDeleteSessionConflictDuringActiveTurn(t *testing.T) {
	llmClient := &blockingLLM{started: make(chan struct{}, 10), release: make(chan struct{})}
	env := newTestEnvWithFactory(t, "en", func(agent.RoleName, string) agent.LlmLike { return llmClient })
	server := NewServer(env.rt)
	srv := httptest.NewServer(server.Handler())
	defer srv.Close()

	session, err := env.store.CreateSession("s", env.rt.Primary, "")
	if err != nil {
		t.Fatal(err)
	}
	postDone := make(chan int, 1)
	go func() {
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/sessions/"+session.ID+"/messages", strings.NewReader(`{"text":"hi"}`))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			postDone <- -1
			return
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		postDone <- resp.StatusCode
	}()
	select {
	case <-llmClient.started:
	case <-time.After(5 * time.Second):
		t.Fatal("ход не начался")
	}

	resp, body := doJSON(t, http.MethodDelete, srv.URL+"/api/sessions/"+session.ID, nil)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("DELETE во время хода: status=%d, body=%v", resp.StatusCode, body)
	}
	if msg, _ := body["error"].(string); !strings.Contains(msg, i18n.T("en", "web.error.turnActive")) {
		t.Errorf("error = %q, want локализованный web.error.turnActive", msg)
	}
	if got, err := env.store.GetSession(session.ID); err != nil || got == nil {
		t.Fatalf("сессия должна остаться жива: session=%v err=%v", got, err)
	}
	for _, name := range []string{session.ID + ".json", session.ID + ".jsonl"} {
		if _, err := os.Stat(filepath.Join(env.dataDir, "sessions", name)); err != nil {
			t.Errorf("файл сессии %s пропал: %v", name, err)
		}
	}

	close(llmClient.release)
	select {
	case code := <-postDone:
		if code != http.StatusOK {
			t.Fatalf("POST messages: status=%d", code)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("ход не завершился")
	}

	resp2, body2 := doJSON(t, http.MethodDelete, srv.URL+"/api/sessions/"+session.ID, nil)
	if resp2.StatusCode != http.StatusOK || body2["deleted"] != true {
		t.Fatalf("повторный DELETE: status=%d body=%v", resp2.StatusCode, body2)
	}
	if got, err := env.store.GetSession(session.ID); err != nil || got != nil {
		t.Fatalf("сессия должна быть удалена: session=%v err=%v", got, err)
	}
}

// TestDeleteSessionConflictWhenTurnLockHeldByOtherProcess: межпроцессный turn-lock занят
// (эмуляция другого процесса тем же API) → 409 и сессия не удаляется; после release → 200.
func TestDeleteSessionConflictWhenTurnLockHeldByOtherProcess(t *testing.T) {
	env := newTestEnv(t, "en", defaultScripts())
	server := NewServer(env.rt)
	srv := httptest.NewServer(server.Handler())
	defer srv.Close()

	session, err := env.store.CreateSession("s", env.rt.Primary, "")
	if err != nil {
		t.Fatal(err)
	}
	rel, err := env.store.AcquireSessionTurnLock(session.ID)
	if err != nil {
		t.Fatalf("AcquireSessionTurnLock: %v", err)
	}

	resp, body := doJSON(t, http.MethodDelete, srv.URL+"/api/sessions/"+session.ID, nil)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("DELETE при занятом turn-lock: status=%d, body=%v", resp.StatusCode, body)
	}
	if msg, _ := body["error"].(string); !strings.Contains(msg, i18n.T("en", "web.error.turnActive")) {
		t.Errorf("error = %q, want локализованный web.error.turnActive", msg)
	}
	if got, err := env.store.GetSession(session.ID); err != nil || got == nil {
		t.Fatalf("сессия должна остаться жива: session=%v err=%v", got, err)
	}
	server.mu.Lock()
	leaked := len(server.turnLocks)
	server.mu.Unlock()
	if leaked != 0 {
		t.Errorf("turnLocks протёк после 409: %d записей", leaked)
	}

	rel()
	resp2, body2 := doJSON(t, http.MethodDelete, srv.URL+"/api/sessions/"+session.ID, nil)
	if resp2.StatusCode != http.StatusOK || body2["deleted"] != true {
		t.Fatalf("DELETE после release: status=%d body=%v", resp2.StatusCode, body2)
	}
}

// TestDeleteSessionWithoutTurnStillWorks: обычное удаление без хода работает; несуществующая
// сессия → 404 и lock-файл для неё не создаётся.
func TestDeleteSessionWithoutTurnStillWorks(t *testing.T) {
	env := newTestEnv(t, "en", defaultScripts())
	srv := httptest.NewServer(NewServer(env.rt).Handler())
	defer srv.Close()

	missing := "missing_session_id"
	resp, _ := doJSON(t, http.MethodDelete, srv.URL+"/api/sessions/"+missing, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("DELETE несуществующей сессии: status=%d, want 404", resp.StatusCode)
	}
	lockPath := filepath.Join(env.dataDir, "locks", "turns", missing+".lock")
	if _, err := os.Stat(lockPath); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("lock-файл для несуществующей сессии не должен создаваться: err=%v", err)
	}

	session, err := env.store.CreateSession("s", env.rt.Primary, "")
	if err != nil {
		t.Fatal(err)
	}
	resp2, body2 := doJSON(t, http.MethodDelete, srv.URL+"/api/sessions/"+session.ID, nil)
	if resp2.StatusCode != http.StatusOK || body2["deleted"] != true {
		t.Fatalf("обычный DELETE: status=%d body=%v", resp2.StatusCode, body2)
	}
	if got, err := env.store.GetSession(session.ID); err != nil || got != nil {
		t.Fatalf("сессия должна быть удалена: session=%v err=%v", got, err)
	}
}

// blockingSSEWriter — кастомный ResponseWriter: Write блокируется до close(unblock).
type blockingSSEWriter struct {
	hdr         http.Header
	unblock     chan struct{}
	deadlineErr error
	mu          sync.Mutex
	buf         bytes.Buffer
	writeCount  int
}

func (b *blockingSSEWriter) Header() http.Header {
	if b.hdr == nil {
		b.hdr = make(http.Header)
	}
	return b.hdr
}
func (b *blockingSSEWriter) WriteHeader(int) {}
func (b *blockingSSEWriter) Flush()          {}
func (b *blockingSSEWriter) SetWriteDeadline(time.Time) error {
	return b.deadlineErr
}
func (b *blockingSSEWriter) Write(p []byte) (int, error) {
	<-b.unblock
	b.mu.Lock()
	defer b.mu.Unlock()
	b.writeCount++
	return b.buf.Write(p)
}
func (b *blockingSSEWriter) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// TestSSESlowClientDoesNotBlockTurn: зависший в Write клиент не блокирует агент — ход
// завершается и сообщение сохраняется, пока writer заблокирован; после разблокировки все
// события дописываются в прежнем порядке.
func TestSSESlowClientDoesNotBlockTurn(t *testing.T) {
	client := &streamingLLM{steps: []streamingStep{{deltas: []string{"Hel", "lo"}, text: "Hello"}}}
	env := newTestEnvWithFactory(t, "en", func(agent.RoleName, string) agent.LlmLike { return client })
	handler := NewServer(env.rt).Handler()
	session, err := env.store.CreateSession("s", env.rt.Primary, "")
	if err != nil {
		t.Fatal(err)
	}

	writer := &blockingSSEWriter{unblock: make(chan struct{})}
	req := loopbackRequest(http.MethodPost, "/api/sessions/"+session.ID+"/messages", strings.NewReader(`{"text":"hi"}`))
	done := make(chan struct{})
	go func() {
		handler.ServeHTTP(writer, req)
		close(done)
	}()

	// Ход должен завершиться и сохранить ответ, пока writer заблокирован.
	deadline := time.Now().Add(3 * time.Second)
	var msgs []llm.Message
	for {
		msgs, _ = env.store.GetMessages(session.ID)
		if len(msgs) > 0 && msgs[len(msgs)-1].Role == "assistant" && msgs[len(msgs)-1].Content == "Hello" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("ход заблокирован медленным клиентом: messages=%+v", msgs)
		}
		time.Sleep(10 * time.Millisecond)
	}

	close(writer.unblock)
	waitHandlerDone(t, done, 5*time.Second)

	events := parseSSE(t, writer.String())
	var deltas []string
	lastDeltaIdx, textIdx, doneIdx := -1, -1, -1
	for i, ev := range events {
		switch ev["type"] {
		case "assistant_delta":
			deltas = append(deltas, fmt.Sprint(ev["text"]))
			lastDeltaIdx = i
		case "assistant_text":
			if ev["text"] == "Hello" {
				textIdx = i
			}
		case "done":
			doneIdx = i
		}
	}
	if len(deltas) != 2 || deltas[0] != "Hel" || deltas[1] != "lo" {
		t.Errorf("assistant_delta = %v, want [Hel lo]\n%s", deltas, writer.String())
	}
	if lastDeltaIdx < 0 || textIdx < 0 || doneIdx < 0 || !(lastDeltaIdx < textIdx && textIdx < doneIdx) {
		t.Errorf("порядок событий: delta=%d text=%d done=%d\n%s", lastDeltaIdx, textIdx, doneIdx, writer.String())
	}
}

// deadlineSSEWriter — ResponseWriter, в котором Write ждёт наступления deadline и затем
// возвращает ошибку (эмуляция таймаута записи в сеть).
type deadlineSSEWriter struct {
	hdr         http.Header
	blocked     chan struct{}
	blockedOnce sync.Once
	mu          sync.Mutex
	deadline    time.Time
	writes      int
}

func (d *deadlineSSEWriter) Header() http.Header {
	if d.hdr == nil {
		d.hdr = make(http.Header)
	}
	return d.hdr
}
func (d *deadlineSSEWriter) WriteHeader(int) {}
func (d *deadlineSSEWriter) Flush()          {}
func (d *deadlineSSEWriter) SetWriteDeadline(t time.Time) error {
	d.mu.Lock()
	d.deadline = t
	d.mu.Unlock()
	return nil
}
func (d *deadlineSSEWriter) Write(p []byte) (int, error) {
	d.blockedOnce.Do(func() { close(d.blocked) })
	for {
		d.mu.Lock()
		dl := d.deadline
		d.mu.Unlock()
		if dl.IsZero() {
			// Дедлайн не задан — запись проходит; это делает поле writes живым, а проверку
			// writeCount() == 0 в тесте осмысленной (запись после истёкшего дедлайна не проходит).
			d.mu.Lock()
			d.writes++
			d.mu.Unlock()
			return len(p), nil
		}
		if wait := time.Until(dl); wait > 0 {
			time.Sleep(wait)
			continue
		}
		return 0, errors.New("write deadline exceeded")
	}
}
func (d *deadlineSSEWriter) writeCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.writes
}

// cancelStreamLLM эмитит одну дельту и ждёт отмену ctx (или release).
type cancelStreamLLM struct {
	started    chan struct{}
	canceled   chan struct{}
	release    chan struct{}
	cancelOnce sync.Once
}

func (c *cancelStreamLLM) Chat(ctx context.Context, _ []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	return c.ChatStream(ctx, nil, llm.ChatOptions{}, func(llm.StreamDelta) {})
}
func (c *cancelStreamLLM) ChatStream(ctx context.Context, _ []llm.Message, _ llm.ChatOptions, onDelta func(llm.StreamDelta)) (*llm.ChatResponse, error) {
	onDelta(llm.StreamDelta{Type: "text_delta", Text: "Hel"})
	select {
	case c.started <- struct{}{}:
	default:
	}
	select {
	case <-ctx.Done():
		c.cancelOnce.Do(func() { close(c.canceled) })
		return nil, ctx.Err()
	case <-c.release:
		return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: "Hello"}, FinishReason: "stop"}, nil
	}
}

// TestSSEWriteDeadlineCancelsTurn: ошибка записи по write-deadline разрывает поток и
// отменяет ход (LLM получает отмену), финальный ответ ассистента не сохраняется.
func TestSSEWriteDeadlineCancelsTurn(t *testing.T) {
	old := sseWriteTimeout
	sseWriteTimeout = 100 * time.Millisecond
	t.Cleanup(func() { sseWriteTimeout = old })

	client := &cancelStreamLLM{started: make(chan struct{}, 1), canceled: make(chan struct{}), release: make(chan struct{})}
	env := newTestEnvWithFactory(t, "en", func(agent.RoleName, string) agent.LlmLike { return client })
	handler := NewServer(env.rt).Handler()
	session, err := env.store.CreateSession("s", env.rt.Primary, "")
	if err != nil {
		t.Fatal(err)
	}

	writer := &deadlineSSEWriter{blocked: make(chan struct{})}
	req := loopbackRequest(http.MethodPost, "/api/sessions/"+session.ID+"/messages", strings.NewReader(`{"text":"hi"}`))
	done := make(chan struct{})
	start := time.Now()
	go func() {
		handler.ServeHTTP(writer, req)
		close(done)
	}()
	select {
	case <-client.started:
	case <-time.After(5 * time.Second):
		t.Fatal("LLM не вызван")
	}
	select {
	case <-writer.blocked:
	case <-time.After(3 * time.Second):
		t.Fatal("writer не начал запись")
	}
	waitHandlerDone(t, done, 3*time.Second)
	if elapsed := time.Since(start); elapsed >= 3*time.Second {
		t.Errorf("обработчик завершился слишком поздно: %v", elapsed)
	}
	select {
	case <-client.canceled:
	case <-time.After(time.Second):
		t.Fatal("LLM не получил отмену ctx после write-deadline")
	}
	// При отмене во время стрима сохраняется только уже полученный частичный текст
	// (см. RunAgent), но не финальный ответ ассистента.
	msgs, _ := env.store.GetMessages(session.ID)
	for _, m := range msgs {
		if m.Role == "assistant" && m.Content == "Hello" {
			t.Errorf("отменённый по дедлайну ход сохранил полный ответ ассистента: %+v", m)
		}
	}
	if n := writer.writeCount(); n != 0 {
		t.Errorf("запись по истёкшему дедлайну не должна проходить: writes=%d", n)
	}
}

// floodStreamLLM эмитит deltas дельт, затем ждёт отмену ctx.
type floodStreamLLM struct {
	deltas     int
	canceled   chan struct{}
	cancelOnce sync.Once
}

func (f *floodStreamLLM) Chat(ctx context.Context, _ []llm.Message, _ llm.ChatOptions) (*llm.ChatResponse, error) {
	return f.ChatStream(ctx, nil, llm.ChatOptions{}, func(llm.StreamDelta) {})
}
func (f *floodStreamLLM) ChatStream(ctx context.Context, _ []llm.Message, _ llm.ChatOptions, onDelta func(llm.StreamDelta)) (*llm.ChatResponse, error) {
	for i := 0; i < f.deltas; i++ {
		onDelta(llm.StreamDelta{Type: "text_delta", Text: "x"})
	}
	select {
	case <-ctx.Done():
		f.cancelOnce.Do(func() { close(f.canceled) })
		return nil, ctx.Err()
	case <-time.After(5 * time.Second):
		return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: "late"}, FinishReason: "stop"}, nil
	}
}

// TestSSEQueueOverflowBreaksStreamWithoutBlocking: переполнение буфера (256 событий) при
// writer'е без поддержки write-deadline разрывает поток и отменяет ход, не блокируя агент;
// CloseAndWait ограничен таймаутом и не зависает.
func TestSSEQueueOverflowBreaksStreamWithoutBlocking(t *testing.T) {
	old := sseWriteTimeout
	sseWriteTimeout = 50 * time.Millisecond
	t.Cleanup(func() { sseWriteTimeout = old })

	client := &floodStreamLLM{deltas: sseMaxQueuedEvents + 44, canceled: make(chan struct{})}
	env := newTestEnvWithFactory(t, "en", func(agent.RoleName, string) agent.LlmLike { return client })
	handler := NewServer(env.rt).Handler()
	session, err := env.store.CreateSession("s", env.rt.Primary, "")
	if err != nil {
		t.Fatal(err)
	}

	writer := &blockingSSEWriter{unblock: make(chan struct{}), deadlineErr: http.ErrNotSupported}
	req := loopbackRequest(http.MethodPost, "/api/sessions/"+session.ID+"/messages", strings.NewReader(`{"text":"hi"}`))
	done := make(chan struct{})
	go func() {
		handler.ServeHTTP(writer, req)
		close(done)
	}()
	waitHandlerDone(t, done, 4*time.Second)
	close(writer.unblock)
	// Дожидаемся, что writer-горутина реально выполнила отложенную запись (breakStream уже
	// закрыл done, поэтому после Write цикл writer'а завершается на select по done без новых
	// чтений sseWriteTimeout). Запись в blockingSSEWriter идёт под его мьютексом, а
	// writer.String() берёт тот же мьютекс — это даёт happens-before между последним чтением
	// sseWriteTimeout (sse.go:80) и восстановлением переменной в t.Cleanup, устраняя DATA RACE
	// под -race.
	deadline := time.Now().Add(3 * time.Second)
	for writer.String() == "" {
		if time.Now().After(deadline) {
			t.Fatal("writer не выполнил отложенную запись после разблокировки")
		}
		time.Sleep(5 * time.Millisecond)
	}
	select {
	case <-client.canceled:
	case <-time.After(time.Second):
		t.Fatal("ход не отменён после переполнения SSE-очереди")
	}
}
