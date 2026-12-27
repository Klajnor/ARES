package storage

import (
	"errors"
	"strings"
	"testing"

	"ares/internal/llm"
)

// Строка JSONL > 32 МиБ (старый maxLineSize) не должна ломать чтение сессии:
// AddMessage пишет такие строки без лимита, и старый bufio.Scanner ронял сессию ErrTooLong.
func TestReadSessionWithEntryOver32MiB(t *testing.T) {
	st := New(t.TempDir())
	sess, err := st.CreateSession("big", "orchestrator", "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	big := strings.Repeat("x", 33<<20)
	if err := st.AddMessage(sess.ID, llm.Message{Role: "user", Content: big}); err != nil {
		t.Fatalf("AddMessage big: %v", err)
	}
	if err := st.AddMessage(sess.ID, llm.Message{Role: "assistant", Content: "after"}); err != nil {
		t.Fatalf("AddMessage after: %v", err)
	}
	msgs, err := st.GetMessages(sess.ID)
	if err != nil {
		t.Fatalf("GetMessages: %v", err)
	}
	if len(msgs) != 2 {
		t.Fatalf("messages = %d, want 2", len(msgs))
	}
	if len(msgs[0].Content) != 33<<20 || msgs[1].Content != "after" {
		t.Fatalf("messages content lengths = %d, %q; want %d, after", len(msgs[0].Content), msgs[1].Content, 33<<20)
	}
	entries, err := st.GetEntries(sess.ID)
	if err != nil {
		t.Fatalf("GetEntries: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(entries))
	}
}

func TestForEachLine(t *testing.T) {
	collect := func(input string) ([]string, error) {
		var lines []string
		err := forEachLine(strings.NewReader(input), func(line string) error {
			lines = append(lines, line)
			return nil
		})
		return lines, err
	}
	got, err := collect("a\n\nb\n")
	if err != nil {
		t.Fatalf("forEachLine: %v", err)
	}
	if strings.Join(got, "|") != "a||b" || len(got) != 3 {
		t.Fatalf("lines = %q", got)
	}
	// Последняя строка без '\n' обрабатывается.
	got, err = collect("a\nlast")
	if err != nil || len(got) != 2 || got[1] != "last" {
		t.Fatalf("no trailing newline: %q, %v", got, err)
	}
	// Пустой ввод — ноль вызовов.
	got, err = collect("")
	if err != nil || len(got) != 0 {
		t.Fatalf("empty: %q, %v", got, err)
	}
	// Длинная строка без '\n' не режется и не даёт ErrTooLong.
	long := strings.Repeat("y", 5<<20)
	got, err = collect(long)
	if err != nil || len(got) != 1 || len(got[0]) != len(long) {
		t.Fatalf("long line: n=%d len=%d err=%v", len(got), len(got[0]), err)
	}
	// Ошибка колбэка прерывает чтение.
	stop := errors.New("stop")
	calls := 0
	err = forEachLine(strings.NewReader("a\nb\nc\n"), func(string) error {
		calls++
		return stop
	})
	if !errors.Is(err, stop) || calls != 1 {
		t.Fatalf("callback error: calls=%d err=%v", calls, err)
	}
}
