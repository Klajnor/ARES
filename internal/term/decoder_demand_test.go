package term

import (
	"io"
	"sync"
	"testing"
	"time"
)

// blockingReader — управляемый читатель для тестов: байты подаются из теста,
// учитывается число активных и всего выполненных Read.
type blockingReader struct {
	mu      sync.Mutex
	ch      chan byte
	active  int
	reads   int
	started chan struct{}
}

func newBlockingReader() *blockingReader {
	return &blockingReader{
		ch:      make(chan byte, 16),
		started: make(chan struct{}, 64),
	}
}

func (r *blockingReader) push(b byte) { r.ch <- b }

func (r *blockingReader) close() { close(r.ch) }

func (r *blockingReader) Read(p []byte) (int, error) {
	r.mu.Lock()
	r.active++
	r.reads++
	r.mu.Unlock()
	select {
	case r.started <- struct{}{}:
	default:
	}
	defer func() {
		r.mu.Lock()
		r.active--
		r.mu.Unlock()
	}()
	if len(p) == 0 {
		return 0, nil
	}
	b, ok := <-r.ch
	if !ok {
		return 0, io.EOF
	}
	p[0] = b
	n := 1
	for n < len(p) {
		select {
		case b, ok := <-r.ch:
			if !ok {
				return n, io.EOF
			}
			p[n] = b
			n++
		default:
			return n, nil
		}
	}
	return n, nil
}

func (r *blockingReader) activeReads() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.active
}

func (r *blockingReader) readCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.reads
}

func (r *blockingReader) drainStarted() {
	for {
		select {
		case <-r.started:
		default:
			return
		}
	}
}

// TestDecoderNoReadWhileIdle: после выдачи клавиши в полёте нет Read,
// и новый Read не начинается, пока не запрошена следующая клавиша.
func TestDecoderNoReadWhileIdle(t *testing.T) {
	r := newBlockingReader()
	defer r.close()
	d := NewDecoder(r)
	r.push(0x07)
	k, err := d.Next()
	if err != nil {
		t.Fatalf("Next: %v", err)
	}
	if k != (Key{Kind: KeyCtrlG, Rune: 'g', Ctrl: true}) {
		t.Fatalf("получили %+v, ожидали KeyCtrlG", k)
	}
	if got := r.activeReads(); got != 0 {
		t.Fatalf("активных Read после клавиши: %d", got)
	}
	reads := r.readCount()
	r.drainStarted()
	select {
	case <-r.started:
		t.Fatal("новый Read начался в простое")
	case <-time.After(100 * time.Millisecond):
	}
	if got := r.activeReads(); got != 0 || r.readCount() != reads {
		t.Fatalf("в простое: active=%d reads=%d, ожидалось 0/%d", got, r.readCount(), reads)
	}

	r.push('a')
	k, err = d.Next()
	if err != nil {
		t.Fatalf("Next: %v", err)
	}
	if k != (Key{Kind: KeyRune, Rune: 'a'}) {
		t.Fatalf("получили %+v, ожидали 'a'", k)
	}
	if got := r.readCount(); got != reads+1 {
		t.Fatalf("reads=%d, ожидалось %d", got, reads+1)
	}
	if got := r.activeReads(); got != 0 {
		t.Fatalf("активных Read после 'a': %d", got)
	}
}

// eofOnceReader отдаёт все данные одним Read вместе с io.EOF.
type eofOnceReader struct {
	mu    sync.Mutex
	data  []byte
	calls int
}

func (r *eofOnceReader) Read(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.data)
	r.data = r.data[n:]
	return n, io.EOF
}

// TestDecoderStickyEOFAfterBufferedBytes: байты, пришедшие вместе с ошибкой,
// отдаются по одному, затем возвращается ошибка; лишних Read нет.
func TestDecoderStickyEOFAfterBufferedBytes(t *testing.T) {
	r := &eofOnceReader{data: []byte("ab")}
	d := NewDecoder(r)
	for _, want := range []Key{{Kind: KeyRune, Rune: 'a'}, {Kind: KeyRune, Rune: 'b'}} {
		k, err := d.Next()
		if err != nil || k != want {
			t.Fatalf("получили %+v, %v; ожидали %+v", k, err, want)
		}
	}
	if _, err := d.Next(); err != io.EOF {
		t.Fatalf("ожидался io.EOF, получили %v", err)
	}
	if _, err := d.Next(); err != io.EOF {
		t.Fatalf("повторно ожидался io.EOF, получили %v", err)
	}
	r.mu.Lock()
	calls := r.calls
	r.mu.Unlock()
	if calls != 1 {
		t.Fatalf("Read вызывался %d раз, ожидался 1", calls)
	}
}

// TestDecoderEscPeekPendingReadBelongsToNextKey: после одиночного Esc начатый
// peek-Read остаётся в полёте и отдаёт следующую клавишу без лишних Read.
func TestDecoderEscPeekPendingReadBelongsToNextKey(t *testing.T) {
	r := newBlockingReader()
	defer r.close()
	d := NewDecoder(r)
	r.push(0x1b)
	k, err := d.Next()
	if err != nil || k != (Key{Kind: KeyEsc}) {
		t.Fatalf("получили %+v, %v; ожидали KeyEsc", k, err)
	}
	if got := r.activeReads(); got != 1 {
		t.Fatalf("после Esc ожидался один висящий peek-Read, active=%d", got)
	}
	reads := r.readCount()
	r.push('x')
	k, err = d.Next()
	if err != nil || k != (Key{Kind: KeyRune, Rune: 'x'}) {
		t.Fatalf("получили %+v, %v; ожидали 'x'", k, err)
	}
	if got := r.readCount(); got != reads {
		t.Fatalf("лишний Read для следующей клавиши: reads=%d, ожидалось %d", got, reads)
	}
	if got := r.activeReads(); got != 0 {
		t.Fatalf("активных Read после 'x': %d", got)
	}
}

// zeroThenReader первый Read возвращает (0, nil), затем отдаёт данные.
type zeroThenReader struct {
	calls int
}

func (r *zeroThenReader) Read(p []byte) (int, error) {
	r.calls++
	if r.calls == 1 {
		return 0, nil
	}
	if len(p) == 0 {
		return 0, nil
	}
	p[0] = 'z'
	return 1, io.EOF
}

// TestDecoderZeroByteRead: Read с (0, nil) не завершает декодирование —
// запускается следующий Read.
func TestDecoderZeroByteRead(t *testing.T) {
	r := &zeroThenReader{}
	d := NewDecoder(r)
	k, err := d.Next()
	if err != nil || k != (Key{Kind: KeyRune, Rune: 'z'}) {
		t.Fatalf("получили %+v, %v; ожидали 'z'", k, err)
	}
	if r.calls != 2 {
		t.Fatalf("Read вызывался %d раз, ожидалось 2", r.calls)
	}
}
