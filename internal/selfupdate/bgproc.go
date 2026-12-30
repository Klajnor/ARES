package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"

	"ares/internal/fsutil"
	"ares/internal/security"
)

// Фоновые shell-процессы (shell_exec с background:true + инструмент shell_process):
// общий на Runtime BgManager держит процессы в мапе по id, копит общий stdout+stderr
// в кольцевом буфере фиксированной ёмкости и останавливает процессы с деревом/группой.
const (
	defaultBgMaxRunning  = 16
	maxBgRetainedEntries = 128
	bgRingCapacity       = 4 << 20
	bgMaxOutputRunes     = 30000
	bgStopWaitTimeout    = 10 * time.Second
)

// bgRingBuffer — потокобезопасный кольцевой буфер фиксированной ёмкости: пишут
// горутины io.Copy от stdout и stderr, память не растёт никогда.
type bgRingBuffer struct {
	mu     sync.Mutex
	buf    []byte
	pos    int // позиция следующей записи в кольце
	filled int // сколько байт заполнено (0..len(buf))
}

func newBgRingBuffer(capBytes int) *bgRingBuffer {
	if capBytes < 1 {
		capBytes = 1
	}
	return &bgRingBuffer{buf: make([]byte, capBytes)}
}

// Write всегда возвращает (len(p), nil), чтобы io.Copy не прерывался.
func (b *bgRingBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if n == 0 {
		return 0, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	capacity := len(b.buf)
	if n >= capacity {
		// Кусок больше всего кольца: в буфере остаются только последние capacity байт.
		copy(b.buf, p[n-capacity:])
		b.pos = 0
		b.filled = capacity
		return n, nil
	}
	first := capacity - b.pos
	if first > n {
		first = n
	}
	copy(b.buf[b.pos:], p[:first])
	if rest := n - first; rest > 0 {
		copy(b.buf, p[first:])
	}
	b.pos = (b.pos + n) % capacity
	if b.filled < capacity {
		b.filled += n
		if b.filled > capacity {
			b.filled = capacity
		}
	}
	return n, nil
}

// TailBytes возвращает свежую копию содержимого кольца в хронологическом порядке
// (вызывающий может использовать её без блокировок).
func (b *bgRingBuffer) TailBytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]byte, b.filled)
	if b.filled == 0 {
		return out
	}
	capacity := len(b.buf)
	start := (b.pos - b.filled + capacity) % capacity
	n := copy(out, b.buf[start:])
	if n < b.filled {
		copy(out[n:], b.buf[:b.filled-n])
	}
	return out
}

// bgProc — один фоновый процесс. exited/exitCode читаются и пишутся только под mu;
// done закрывается горутиной cmd.Wait() после записи exited под mu (happens-before).
type bgProc struct {
	id   string
	seq  uint64
	cmd  *exec.Cmd
	ring *bgRingBuffer
	done chan struct{}

	mu       sync.Mutex
	exited   bool
	exitCode int
}

func (p *bgProc) isExited() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.exited
}

// formatOutput — первая строка статуса и хвост общего лога (секреты,
// userinfo и query/fragment-секреты URL маскируются MaskURLSecrets до
// усечения, усечение делает вызывающий).
func (p *bgProc) formatOutput() string {
	p.mu.Lock()
	exited, code := p.exited, p.exitCode
	p.mu.Unlock()
	status := "status: running"
	if exited {
		status = fmt.Sprintf("status: exited (exit code: %d)", code)
	}
	tail := string(p.ring.TailBytes())
	body := strings.TrimSpace(security.MaskURLSecrets(tail))
	if body == "" {
		body = "(нет вывода)"
	}
	return status + "\n" + body
}

// BgManager — менеджер фоновых процессов одного Runtime.
// Порядок локов: m.mu → p.mu (в evictLocked); p.mu и ring.mu берутся отдельно,
// ring.mu никогда не берётся под m.mu/p.mu, а p.mu никогда не берётся под ring.mu.
type BgManager struct {
	mu         sync.Mutex
	procs      map[string]*bgProc
	maxRunning int
	nextSeq    uint64
	closed     bool
	closeOnce  sync.Once
}

// NewBgManager создаёт менеджер фоновых процессов; maxRunning <= 0 → 16.
func NewBgManager(maxRunning int) *BgManager {
	if maxRunning <= 0 {
		maxRunning = defaultBgMaxRunning
	}
	return &BgManager{procs: make(map[string]*bgProc), maxRunning: maxRunning}
}

// Start запускает name с args в cwd в фоне и возвращает id процесса.
// Процесс не привязан к ctx хода: ctx проверяется только на входе, а команда
// создаётся через exec.Command (не exec.CommandContext), поэтому отмена хода
// его не убивает — процесс живёт до Stop или CloseAll.
func (m *BgManager) Start(ctx context.Context, name string, args []string, cwd string) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", errors.New("bg shell: пустое имя программы")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return "", errors.New("bg shell: менеджер фоновых процессов закрыт")
	}
	running := 0
	for _, p := range m.procs {
		if !p.isExited() {
			running++
		}
	}
	if running >= m.maxRunning {
		return "", fmt.Errorf("bg shell: слишком много одновременно работающих фоновых процессов (максимум %d) — остановите часть через shell_process action \"stop\"", m.maxRunning)
	}
	cmd := exec.Command(name, args...)
	if cwd != "" {
		cmd.Dir = cwd
	}
	setProcessGroupAttr(cmd)
	cmd.WaitDelay = 5 * time.Second
	// Один общий кольцевой буфер для stdout и stderr (оба пишут под его мьютексом).
	ring := newBgRingBuffer(bgRingCapacity)
	cmd.Stdout = ring
	cmd.Stderr = ring
	// Проверка лимита и cmd.Start() атомарны под m.mu: параллельные Start не обойдут лимит.
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("bg shell: start: %w", err)
	}
	id := ""
	for {
		id = fsutil.RandomHex(8)
		if _, exists := m.procs[id]; !exists {
			break
		}
	}
	m.nextSeq++
	p := &bgProc{id: id, seq: m.nextSeq, cmd: cmd, ring: ring, done: make(chan struct{})}
	m.procs[id] = p
	// Единственный cmd.Wait() за всю жизнь процесса.
	go func() {
		waitErr := cmd.Wait()
		code := 0
		if waitErr != nil {
			var exitErr *exec.ExitError
			switch {
			case errors.As(waitErr, &exitErr):
				code = exitErr.ExitCode()
			case cmd.ProcessState != nil:
				// exec.ErrWaitDelay: процесс уже вышел (например, внук держит пайп) —
				// берём код возврата из ProcessState, а не -1 (на Unix сигнал → -1).
				code = cmd.ProcessState.ExitCode()
			default:
				code = -1
			}
		}
		p.mu.Lock()
		p.exitCode = code
		p.exited = true
		p.mu.Unlock()
		close(p.done)
	}()
	m.evictLocked()
	return id, nil
}

// evictLocked удаляет самые старые уже завершённые записи сверх maxBgRetainedEntries;
// живые процессы из мапы не удаляются никогда. Вызывается под m.mu.
func (m *BgManager) evictLocked() {
	for len(m.procs) > maxBgRetainedEntries {
		var oldest *bgProc
		for _, p := range m.procs {
			if !p.isExited() {
				continue
			}
			if oldest == nil || p.seq < oldest.seq {
				oldest = p
			}
		}
		if oldest == nil {
			return
		}
		delete(m.procs, oldest.id)
	}
}

func (m *BgManager) find(id string) (*bgProc, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, errors.New("shell_process: требуется непустой id фонового процесса")
	}
	m.mu.Lock()
	p := m.procs[id]
	m.mu.Unlock()
	if p == nil {
		return nil, fmt.Errorf("shell_process: фоновый процесс с id %q не найден (завершённые записи хранятся ограниченное время)", security.Redact(id))
	}
	return p, nil
}

// Output возвращает статус и хвост лога процесса по id (успешный вызов и для
// работающего, и для завершённого процесса, включая ненулевой exit code).
func (m *BgManager) Output(id string) (string, error) {
	p, err := m.find(id)
	if err != nil {
		return "", err
	}
	return fsutil.Truncate(p.formatOutput(), bgMaxOutputRunes), nil
}

// Stop останавливает процесс и его дерево/группу по id (идемпотентно для уже
// завершённого) и возвращает итоговый статус с хвостом лога.
func (m *BgManager) Stop(id string) (string, error) {
	p, err := m.find(id)
	if err != nil {
		return "", err
	}
	if !p.isExited() {
		_ = killProcessTree(p.cmd.Process)
		select {
		case <-p.done:
		case <-time.After(bgStopWaitTimeout):
		}
	}
	if !p.isExited() {
		return "", fmt.Errorf("shell_process: не удалось дождаться остановки процесса %s за %s", p.id, bgStopWaitTimeout)
	}
	return fsutil.Truncate(p.formatOutput(), bgMaxOutputRunes), nil
}

// CloseAll идемпотентно закрывает менеджер для новых Start и параллельно убивает
// все живые фоновые процессы (дерево/группу), ожидая их завершения с общим таймаутом.
func (m *BgManager) CloseAll() {
	m.closeOnce.Do(func() {
		m.mu.Lock()
		m.closed = true
		all := make([]*bgProc, 0, len(m.procs))
		for _, p := range m.procs {
			all = append(all, p)
		}
		m.mu.Unlock()
		timedOut := make(chan struct{})
		timer := time.AfterFunc(bgStopWaitTimeout, func() { close(timedOut) })
		defer timer.Stop()
		var wg sync.WaitGroup
		for _, p := range all {
			if p.isExited() {
				continue
			}
			wg.Add(1)
			go func(p *bgProc) {
				defer wg.Done()
				_ = killProcessTree(p.cmd.Process)
				select {
				case <-p.done:
				case <-timedOut:
				}
			}(p)
		}
		wg.Wait()
	})
}
