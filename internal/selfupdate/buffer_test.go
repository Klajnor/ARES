package selfupdate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestBoundedStreamBufferDirect(t *testing.T) {
	// Малый объём — содержимое как есть.
	var small boundedStreamBuffer
	part := []byte("hello world")
	if n, err := small.Write(part); n != len(part) || err != nil {
		t.Fatalf("Write = %d, %v", n, err)
	}
	if got := small.String(); got != "hello world" {
		t.Errorf("small.String() = %q", got)
	}

	// Ровно на границе лимита — без пометки усечения.
	var exact boundedStreamBuffer
	chunk := bytes.Repeat([]byte("b"), 64*1024)
	for i := 0; i < maxRunProcessStreamBytes/len(chunk); i++ {
		if n, err := exact.Write(chunk); n != len(chunk) || err != nil {
			t.Fatalf("exact Write = %d, %v", n, err)
		}
	}
	if exact.totalBytes != maxRunProcessStreamBytes {
		t.Fatalf("totalBytes = %d", exact.totalBytes)
	}
	if got := exact.String(); len(got) != maxRunProcessStreamBytes || strings.Contains(got, "truncated") {
		t.Errorf("ровно на лимите: len=%d contains truncated=%v", len(got), strings.Contains(got, "truncated"))
	}

	// Больше лимита, кусками разного размера: начало и конец сохранены, середина отброшена.
	var big boundedStreamBuffer
	write := func(s string) {
		t.Helper()
		if n, err := big.Write([]byte(s)); n != len(s) || err != nil {
			t.Fatalf("Write(%d) = %d, %v", len(s), n, err)
		}
	}
	write("BEGIN_MARK")
	for i := 0; i < 100; i++ {
		write(fmt.Sprintf("MIDDLE_%03d_", i) + strings.Repeat("x", 100*1024))
	}
	write("END_MARK")
	got := big.String()
	if len(got) > maxRunProcessStreamBytes+4096 {
		t.Errorf("len(String()) = %d > лимита", len(got))
	}
	if !strings.HasPrefix(got, "BEGIN_MARK") || !strings.Contains(got, "END_MARK") || !strings.Contains(got, "truncated") {
		t.Errorf("голова/хвост/пометка потеряны: prefix=%q suffix=%q", got[:minIntTest(len(got), 40)], got[maxIntTest(0, len(got)-40):])
	}
	if strings.Contains(got, "MIDDLE_050_") {
		t.Error("середина не должна сохраняться")
	}

	// Кольцевой буфер: запись очень большим куском (> ёмкости хвоста).
	var huge boundedStreamBuffer
	hugeBytes := append([]byte("HEAD"), bytes.Repeat([]byte("m"), 5*1024*1024)...)
	hugeBytes = append(hugeBytes, []byte("TAIL")...)
	if n, err := huge.Write(hugeBytes); n != len(hugeBytes) || err != nil {
		t.Fatalf("huge Write = %d, %v", n, err)
	}
	hgot := huge.String()
	if !bytes.HasPrefix([]byte(hgot), []byte("HEAD")) || !bytes.HasSuffix([]byte(hgot), []byte("TAIL")) || !strings.Contains(hgot, "truncated") {
		t.Errorf("huge String(): len=%d", len(hgot))
	}
}

func minIntTest(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxIntTest(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// TestRunProcessHelperProcess — хелпер-подпроцесс: печатает ~8 МиБ с маркерами начала и конца.
func TestRunProcessHelperProcess(t *testing.T) {
	if os.Getenv("ARES_RUNPROCESS_HELPER") != "1" {
		return
	}
	out := os.Stdout
	fmt.Fprint(out, "BEGIN_MARKER_RUNPROCESS\n")
	chunk := bytes.Repeat([]byte("A"), 64*1024)
	for i := 0; i < 128; i++ {
		if _, err := out.Write(chunk); err != nil {
			os.Exit(2)
		}
	}
	fmt.Fprint(out, "\nEND_MARKER_RUNPROCESS\n")
	os.Exit(0)
}

func TestRunProcessBoundedOutput(t *testing.T) {
	res, err := RunProcessEnv(context.Background(), os.Args[0], []string{"-test.run=TestRunProcessHelperProcess"}, t.TempDir(), 30*time.Second, []string{"ARES_RUNPROCESS_HELPER=1"})
	if err != nil {
		t.Fatalf("RunProcess helper: %v (stderr=%q)", err, res.Stderr)
	}
	if len(res.Stdout) > maxRunProcessStreamBytes+4096 {
		t.Errorf("Stdout не ограничен: %d байт", len(res.Stdout))
	}
	if !strings.Contains(res.Stdout, "BEGIN_MARKER_RUNPROCESS") || !strings.Contains(res.Stdout, "END_MARKER_RUNPROCESS") {
		t.Errorf("маркеры начала/конца потеряны: len=%d", len(res.Stdout))
	}
	if !strings.Contains(res.Stdout, "truncated") {
		t.Errorf("нет пометки усечения буфера: len=%d", len(res.Stdout))
	}
}

// TestRunProcessTimeoutKillsUnixProcessGroup: на Unix таймаут убивает всю группу процессов
// (внук sleep 30 не держит pipe до WaitDelay 5 с).
func TestRunProcessTimeoutKillsUnixProcessGroup(t *testing.T) {
	if runtimeIsWindows() {
		t.Skip("Unix process group test")
	}
	begin := time.Now()
	res, err := RunProcess(context.Background(), "sh", []string{"-c", "sleep 30 & wait"}, t.TempDir(), 700*time.Millisecond)
	if !errors.Is(err, ErrTimeout) || !res.TimedOut {
		t.Fatalf("err=%v res=%+v, want ErrTimeout/TimedOut", err, res)
	}
	if elapsed := time.Since(begin); elapsed > 4*time.Second {
		t.Fatalf("группа процессов не убита за <4 c: %v", elapsed)
	}
}
