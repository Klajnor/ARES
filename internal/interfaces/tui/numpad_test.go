package tui

import (
	"testing"
	"time"
)

// TestFullscreenNumpadEnter: KP_ENTER в kitty keyboard protocol (CSI 57414u)
// отправляет сообщение, как обычный Enter, и не вставляет private-use руну.
func TestFullscreenNumpadEnter(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	llmFake := &scriptLLM{}
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 100, 30, llmFake)

	// Numpad Enter в пустом редакторе ничего не отправляет.
	feed(t, pw, "\x1b[57414u")
	time.Sleep(40 * time.Millisecond)
	if llmFake.callCount() != 0 {
		t.Fatal("KP_ENTER в пустом редакторе не должен отправлять сообщение")
	}

	mark := outputMark(tr)
	feed(t, pw, "hello")
	feed(t, pw, "\x1b[57414u")
	waitOutputAfter(t, tr, mark, "reply-1", 5*time.Second)
	waitTurnDoneAfter(t, tr, mark, 1)
	msgs := llmFake.messagesAt(0)
	if len(msgs) == 0 || msgs[len(msgs)-1].Content != "hello" {
		t.Fatalf("сообщение модели = %+v, ожидалось hello", msgs)
	}
	for _, r := range tr.out.String() {
		if r >= 0xE000 && r <= 0xF8FF {
			t.Fatalf("в выводе private-use руна U+%04X", r)
		}
	}

	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
}
