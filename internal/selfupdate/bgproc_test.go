package selfupdate

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

// bgSleepCommand — долгоживущая команда (30 с) для тестов фонового менеджера.
func bgSleepCommand() (string, []string) {
	if runtime.GOOS == "windows" {
		return "powershell", []string{"-NoProfile", "-NonInteractive", "-Command", "Start-Sleep -Seconds 30"}
	}
	return "sh", []string{"-c", "sleep 30"}
}

func TestBgRingBuffer(t *testing.T) {
	const capBytes = 64

	// 1) Мелкие куски меньше ёмкости: хвост равен всему записанному.
	rb := newBgRingBuffer(capBytes)
	full := ""
	for _, n := range []int{1, 3, 7, 2, 5, 9, 4} {
		chunk := strings.Repeat("a", n)
		if _, err := rb.Write([]byte(chunk)); err != nil {
			t.Fatalf("Write: %v", err)
		}
		full += chunk
		if got := string(rb.TailBytes()); got != full {
			t.Fatalf("после +%d байт TailBytes=%q, want %q", n, got, full)
		}
		if len(rb.buf) != capBytes {
			t.Fatalf("буфер изменил размер: %d", len(rb.buf))
		}
	}

	// 2) Больше ёмкости разными кусками: сохраняются ровно последние 64 байта в порядке записи.
	rb = newBgRingBuffer(capBytes)
	var sb strings.Builder
	for i := 0; i < 1000; i++ {
		sb.WriteByte(byte('0' + i%10))
	}
	all := sb.String()
	for i := 0; i < len(all); {
		n := 1 + i%13
		if i+n > len(all) {
			n = len(all) - i
		}
		if got, err := rb.Write([]byte(all[i : i+n])); err != nil || got != n {
			t.Fatalf("Write chunk: got=%d err=%v", got, err)
		}
		i += n
		if len(rb.buf) != capBytes {
			t.Fatalf("буфер изменил размер: %d", len(rb.buf))
		}
	}
	wantTail := all[len(all)-capBytes:]
	if got := string(rb.TailBytes()); got != wantTail {
		t.Fatalf("кольцевой хвост = %q, want %q", got, wantTail)
	}
	if len(rb.TailBytes()) != capBytes {
		t.Fatalf("длина хвоста = %d, want %d", len(rb.TailBytes()), capBytes)
	}

	// 3) Кусок больше всего кольца: остаются последние capBytes байт.
	huge := strings.Repeat("Z", 100) + "0123456789"
	if _, err := rb.Write([]byte(huge)); err != nil {
		t.Fatalf("Write huge: %v", err)
	}
	if got := string(rb.TailBytes()); got != huge[len(huge)-capBytes:] {
		t.Fatalf("после огромного куска TailBytes=%q", got)
	}
	if len(rb.buf) != capBytes {
		t.Fatalf("после огромного куска размер буфера %d", len(rb.buf))
	}

	// 4) Параллельная запись из 8 горутин: без паник/гонок, размер фиксирован, хвост ≤ cap.
	rb = newBgRingBuffer(capBytes)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			chunk := []byte(strings.Repeat(fmt.Sprintf("%d", g), 37))
			for i := 0; i < 2000; i++ {
				_, _ = rb.Write(chunk)
			}
		}(g)
	}
	wg.Wait()
	if got := len(rb.TailBytes()); got != capBytes {
		t.Fatalf("после параллельной записи длина хвоста %d, want %d", got, capBytes)
	}
	if len(rb.buf) != capBytes {
		t.Fatalf("после параллельной записи размер буфера %d, want %d", len(rb.buf), capBytes)
	}
}

func TestBgManagerLimitStopAndClose(t *testing.T) {
	dir := t.TempDir()
	mgr := NewBgManager(2)
	t.Cleanup(mgr.CloseAll)
	name, args := bgSleepCommand()

	id1, err := mgr.Start(context.Background(), name, args, dir)
	if err != nil {
		t.Fatalf("Start 1: %v", err)
	}
	id2, err := mgr.Start(context.Background(), name, args, dir)
	if err != nil {
		t.Fatalf("Start 2: %v", err)
	}
	if id1 == "" || id2 == "" || id1 == id2 {
		t.Fatalf("id1=%q id2=%q", id1, id2)
	}
	// Третий процесс сверх лимита 2 — ошибка.
	if _, err := mgr.Start(context.Background(), name, args, dir); err == nil {
		t.Fatalf("третий Start сверх лимита 2 должен вернуть ошибку")
	}
	// Оба первых живы.
	for _, id := range []string{id1, id2} {
		out, err := mgr.Output(id)
		if err != nil {
			t.Fatalf("Output(%s): %v", id, err)
		}
		if !strings.Contains(out, "status: running") {
			t.Fatalf("Output(%s) = %q, want status: running", id, out)
		}
	}
	// Stop освобождает слот и возвращает итоговый статус.
	stopOut, err := mgr.Stop(id1)
	if err != nil {
		t.Fatalf("Stop(%s): %v", id1, err)
	}
	if !strings.Contains(stopOut, "status: exited") {
		t.Fatalf("Stop output = %q, want status: exited", stopOut)
	}
	// Идемпотентность: повторный Stop уже завершённого — успех.
	again, err := mgr.Stop(id1)
	if err != nil || !strings.Contains(again, "status: exited") {
		t.Fatalf("повторный Stop(%s) = %q, %v", id1, again, err)
	}
	// Слот свободен — новый Start успешен.
	id3, err := mgr.Start(context.Background(), name, args, dir)
	if err != nil {
		t.Fatalf("Start 3 после Stop: %v", err)
	}
	// CloseAll убивает живые процессы и закрывает менеджер.
	mgr.CloseAll()
	if out, err := mgr.Output(id2); err != nil || !strings.Contains(out, "status: exited") {
		t.Fatalf("после CloseAll Output(%s) = %q, %v; want status: exited", id2, out, err)
	}
	if out, err := mgr.Output(id3); err != nil || !strings.Contains(out, "status: exited") {
		t.Fatalf("после CloseAll Output(%s) = %q, %v; want status: exited", id3, out, err)
	}
	if _, err := mgr.Start(context.Background(), name, args, dir); err == nil {
		t.Fatalf("Start после CloseAll должен вернуть ошибку")
	}
	start := time.Now()
	mgr.CloseAll() // повторный CloseAll идемпотентен и мгновенен
	if d := time.Since(start); d > time.Second {
		t.Fatalf("повторный CloseAll занял %s", d)
	}
}

func TestBgManagerLargeOutputAndRedaction(t *testing.T) {
	dir := t.TempDir()
	mgr := NewBgManager(16)
	t.Cleanup(mgr.CloseAll)
	t.Setenv("BG_TEST_SECRET_API_KEY", "bg-secret-key-value-123456")

	largeCmd := `$s = 'x' * 4000; for ($i = 0; $i -lt 1600; $i++) { Write-Output $s }; Write-Output $env:BG_TEST_SECRET_API_KEY`
	largeArgs := []string{"-NoProfile", "-NonInteractive", "-Command", "[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; $ProgressPreference='SilentlyContinue'; " + largeCmd}
	name, args := "powershell", largeArgs
	if runtime.GOOS != "windows" {
		name = "sh"
		args = []string{"-c", `i=0; while [ $i -lt 1600 ]; do printf '%04000d\n' 0; i=$((i+1)); done; printf '%s\n' "$BG_TEST_SECRET_API_KEY"`}
	}
	id, err := mgr.Start(context.Background(), name, args, dir)
	if err != nil {
		t.Fatalf("Start large: %v", err)
	}
	var out string
	deadline := time.Now().Add(40 * time.Second)
	for {
		o, oerr := mgr.Output(id)
		if oerr != nil {
			t.Fatalf("Output: %v", oerr)
		}
		out = o
		if strings.Contains(out, "status: exited") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("большой вывод не завершился за 40 с: %q", out)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !strings.Contains(out, "status: exited (exit code: 0)") {
		t.Errorf("статус большого вывода: %q", out[:minInt(len(out), 120)])
	}
	if n := utf8.RuneCountInString(out); n > bgMaxOutputRunes+200 {
		t.Errorf("длина Output = %d рун, want <= %d (усечение)", n, bgMaxOutputRunes+200)
	}
	if strings.Contains(out, "bg-secret-key-value-123456") {
		t.Errorf("секрет в выводе фонового процесса не замаскирован")
	}
	if !strings.Contains(out, "***") {
		t.Errorf("в выводе нет маскировки секрета (***)")
	}

	// Быстрый процесс: секрет маскируется, чтение завершённого — успех.
	quickCmd := `Write-Output $env:BG_TEST_SECRET_API_KEY`
	qargs := []string{"-NoProfile", "-NonInteractive", "-Command", "[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; $ProgressPreference='SilentlyContinue'; " + quickCmd}
	qname := "powershell"
	if runtime.GOOS != "windows" {
		qname = "sh"
		qargs = []string{"-c", `printf '%s\n' "$BG_TEST_SECRET_API_KEY"`}
	}
	qid, err := mgr.Start(context.Background(), qname, qargs, dir)
	if err != nil {
		t.Fatalf("Start quick: %v", err)
	}
	qout := ""
	qdeadline := time.Now().Add(30 * time.Second)
	for {
		o, oerr := mgr.Output(qid)
		if oerr != nil {
			t.Fatalf("Output quick: %v", oerr)
		}
		qout = o
		if strings.Contains(qout, "status: exited") {
			break
		}
		if time.Now().After(qdeadline) {
			t.Fatalf("быстрый процесс не завершился за 30 с: %q", qout)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(qout, "status: exited (exit code: 0)") {
		t.Errorf("быстрый процесс: %q", qout)
	}
	if strings.Contains(qout, "bg-secret-key-value-123456") || !strings.Contains(qout, "***") {
		t.Errorf("секрет быстрого процесса не замаскирован: %q", qout)
	}
}

// TestBgManagerEvictRetainedEntries: сверх maxBgRetainedEntries удаляются самые
// старые уже завершённые записи; живые записи не удаляются никогда.
func TestBgManagerEvictRetainedEntries(t *testing.T) {
	m := NewBgManager(16)
	for i := 1; i <= maxBgRetainedEntries-5; i++ {
		p := &bgProc{id: fmt.Sprintf("done-%03d", i), seq: uint64(i), exited: true}
		m.procs[p.id] = p
	}
	// Живые записи с маленькими seq (не должны удаляться, хотя они «старые»).
	for i := 1; i <= 5; i++ {
		p := &bgProc{id: fmt.Sprintf("live-%d", i), seq: uint64(i), exited: false}
		m.procs[p.id] = p
	}
	// Одна новая завершённая запись → переполнение на 5.
	for i := 1; i <= 5; i++ {
		p := &bgProc{id: fmt.Sprintf("new-%d", i), seq: uint64(1000 + i), exited: true}
		m.procs[p.id] = p
	}
	m.evictLocked()
	if len(m.procs) != maxBgRetainedEntries {
		t.Fatalf("после очистки записей %d, want %d", len(m.procs), maxBgRetainedEntries)
	}
	for i := 1; i <= 5; i++ {
		if m.procs[fmt.Sprintf("live-%d", i)] == nil {
			t.Errorf("живая запись live-%d удалена", i)
		}
	}
	// Удалены ровно самые старые завершённые (done-001..done-005).
	for i := 1; i <= 5; i++ {
		if m.procs[fmt.Sprintf("done-%03d", i)] != nil {
			t.Errorf("самая старая завершённая запись done-%03d не удалена", i)
		}
	}
	if m.procs["done-006"] == nil {
		t.Errorf("done-006 удалена преждевременно")
	}
	if known := m.maxRunning; known != 16 {
		t.Errorf("maxRunning = %d, want 16", known)
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
