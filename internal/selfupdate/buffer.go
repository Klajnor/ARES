package selfupdate

import (
	"fmt"
	"sync"
)

const (
	// maxRunProcessStreamBytes — суммарный лимит памяти на один поток (stdout/stderr) процесса.
	maxRunProcessStreamBytes = 4 << 20
	// runProcessHeadCap — сколько байт начала потока хранится как есть.
	runProcessHeadCap = 512 << 10
	// runProcessTailCap — сколько байт конца потока хранится в кольцевом буфере.
	runProcessTailCap = maxRunProcessStreamBytes - runProcessHeadCap
)

// boundedStreamBuffer — потокобезопасный io.Writer с фиксированной памятью:
// хранит первые runProcessHeadCap байт и последние runProcessTailCap байт, считая
// общий объём записанного. Write всегда возвращает (len(p), nil), чтобы не рвать
// pipe дочернего процесса и не давать ему упасть с broken pipe.
type boundedStreamBuffer struct {
	mu         sync.Mutex
	head       []byte
	tail       []byte // кольцевой буфер ёмкости runProcessTailCap (выделяется по мере надобности)
	tailStart  int
	tailLen    int
	totalBytes int64
}

// Write реализует io.Writer; всегда сообщает о полной записи.
func (b *boundedStreamBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := len(p)
	b.totalBytes += int64(n)
	if len(b.head) < runProcessHeadCap {
		take := runProcessHeadCap - len(b.head)
		if take > len(p) {
			take = len(p)
		}
		b.head = append(b.head, p[:take]...)
		p = p[take:]
	}
	if len(p) == 0 {
		return n, nil
	}
	if b.tail == nil {
		b.tail = make([]byte, runProcessTailCap)
	}
	capN := len(b.tail)
	if len(p) >= capN {
		copy(b.tail, p[len(p)-capN:])
		b.tailStart = 0
		b.tailLen = capN
		return n, nil
	}
	end := (b.tailStart + b.tailLen) % capN
	first := copy(b.tail[end:], p)
	if first < len(p) {
		copy(b.tail, p[first:])
	}
	newLen := b.tailLen + len(p)
	if newLen <= capN {
		b.tailLen = newLen
	} else {
		b.tailStart = (b.tailStart + (newLen - capN)) % capN
		b.tailLen = capN
	}
	return n, nil
}

func (b *boundedStreamBuffer) tailStringLocked() string {
	if b.tailLen == 0 {
		return ""
	}
	if b.tailLen < len(b.tail) {
		return string(b.tail[:b.tailLen])
	}
	out := make([]byte, 0, b.tailLen)
	out = append(out, b.tail[b.tailStart:]...)
	out = append(out, b.tail[:b.tailStart]...)
	return string(out)
}

// String возвращает накопленный текст; при превышении лимита — начало, пометку и конец.
func (b *boundedStreamBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.totalBytes <= maxRunProcessStreamBytes {
		if b.totalBytes <= int64(len(b.head)) {
			return string(b.head)
		}
		return string(b.head) + b.tailStringLocked()
	}
	tail := b.tailStringLocked()
	return string(b.head) + fmt.Sprintf("\n… (output buffer truncated: %d bytes total, showing first %d and last %d bytes) …\n", b.totalBytes, len(b.head), len(tail)) + tail
}
