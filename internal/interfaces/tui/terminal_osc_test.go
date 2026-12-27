package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	"ares/internal/storage"
)

// TestSanitizeTerminalTitle: управляющие символы и переводы строк вырезаются, пустой → "".
func TestSanitizeTerminalTitle(t *testing.T) {
	cases := map[string]string{
		"alpha":                      "alpha",
		"bad\x1b[31m\x07\nTitle\r\t": "bad[31mTitle",
		"\x00\x1b\u009b":             "",
		"  spaced  ":                 "spaced",
	}
	for in, want := range cases {
		if got := sanitizeTerminalTitle(in); got != want {
			t.Errorf("sanitizeTerminalTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestTerminalTitleFallbacks: заголовок окна — «ARES — название/id сессии», без сессии — «ARES».
func TestTerminalTitleFallbacks(t *testing.T) {
	a := &fsApp{}
	if got := a.terminalTitle(); got != "ARES" {
		t.Errorf("без сессии: %q, want ARES", got)
	}
	a.current = &storage.Session{ID: "ses_1"}
	if got := a.terminalTitle(); got != "ARES — ses_1" {
		t.Errorf("без названия: %q, want ARES — ses_1", got)
	}
	a.current.Title = "bad\x1b]0;hack\x07\nname"
	if got := a.terminalTitle(); got != "ARES — bad]0;hackname" {
		t.Errorf("санитизация: %q", got)
	}
}

// TestMemTerminalLeaveResetsOSC: Leave сбрасывает заголовок окна и прогресс в табе.
func TestMemTerminalLeaveResetsOSC(t *testing.T) {
	tr := newMemTerminal("", 80, 24)
	if err := tr.Enter(); err != nil {
		t.Fatal(err)
	}
	tr.Leave()
	if out := tr.out.String(); !strings.Contains(out, oscProgressIdle+oscTitleReset) {
		t.Fatalf("Leave без сброса OSC: %q", out)
	}
}

// TestFullscreenTerminalTitleAndProgress: OSC 0 при старте/переключении/переименовании
// сессии; OSC 9;4 по переходам (начало/конец хода), а не каждый кадр; сброс на выходе.
func TestFullscreenTerminalTitleAndProgress(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	other, err := store.CreateSession("alpha", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	llmFake := newGateLLM(1)
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 100, 30, llmFake)
	// Старт: заголовок окна с названием стартовой сессии.
	waitOutput(t, tr, oscTitlePrefix+"ARES — New session"+oscST, 3*time.Second)
	// Переключение на существующую сессию меняет заголовок.
	feed(t, pw, "/sessions "+other.ID+"\r")
	waitOutput(t, tr, oscTitlePrefix+"ARES — alpha"+oscST, 3*time.Second)

	mark := outputMark(tr)
	feed(t, pw, "hello\r")
	select {
	case <-llmFake.started:
	case <-time.After(5 * time.Second):
		t.Fatal("ход не начался")
	}
	waitOutput(t, tr, oscProgressBusy, 3*time.Second)
	// Несколько тиков спиннера: прогресс отправлен один раз, не на каждый кадр.
	time.Sleep(250 * time.Millisecond)
	if n := strings.Count(tr.out.String(), oscProgressBusy); n != 1 {
		t.Fatalf("OSC 9;4;3 отправлен %d раз, want 1", n)
	}
	close(llmFake.gates[0])
	waitOutputAfter(t, tr, mark, "reply-1", 5*time.Second)
	waitTurnDoneAfter(t, tr, mark, 1)
	waitOutput(t, tr, oscProgressIdle, 3*time.Second)
	if n := strings.Count(tr.out.String(), oscProgressIdle); n != 1 {
		t.Fatalf("OSC 9;4;0 до выхода отправлен %d раз, want 1", n)
	}
	// Переименование активной сессии сразу обновляет заголовок окна.
	feed(t, pw, "/session name beta\r")
	waitOutput(t, tr, "Session renamed: beta", 3*time.Second)
	waitOutput(t, tr, oscTitlePrefix+"ARES — beta"+oscST, 3*time.Second)
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
	if out := tr.out.String(); !strings.Contains(out, oscProgressIdle+oscTitleReset) {
		t.Errorf("Leave не сбросил заголовок/прогресс:\n%q", out)
	}
}

// stripOSC вырезает OSC-последовательности (`ESC ] ... BEL` и `ESC ] ... ESC \`).
func stripOSC(s string) string {
	var b strings.Builder
	for {
		i := strings.Index(s, "\x1b]")
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:i])
		rest := s[i+2:]
		j := strings.IndexByte(rest, oscBell[0])
		if k := strings.Index(rest, "\x1b\\"); k >= 0 && (j < 0 || k < j) {
			j = k + 1
		}
		if j < 0 {
			return b.String()
		}
		s = rest[j+1:]
	}
}

// bellCount — число звонков терминала: терминатор OSC (`\a`) звонком не считается,
// поэтому OSC-последовательности вырезаются перед подсчётом.
func bellCount(a *fsApp) int {
	tr, ok := a.term.(*memTerminal)
	if !ok {
		return 0
	}
	return strings.Count(stripOSC(tr.out.String()), oscBell)
}

// TestStripOSCForBellCount: `\a` внутри OSC (заголовок, прогресс) не считается звонком,
// реальные `\a` вне OSC — считаются.
func TestStripOSCForBellCount(t *testing.T) {
	cases := []struct {
		in   string
		want int
	}{
		{"plain", 0},
		{oscTitlePrefix + "ARES — x" + oscST, 0},
		{oscProgressBusy + oscProgressIdle, 0},
		{"a" + oscBell + "b", 1},
		{oscTitlePrefix + "ARES" + oscST + oscBell + oscProgressBusy + oscBell, 2},
		{"\x1b]0;title\x1b\\" + oscBell, 1},
	}
	for _, c := range cases {
		if got := strings.Count(stripOSC(c.in), oscBell); got != c.want {
			t.Errorf("звонков в %q = %d, want %d", c.in, got, c.want)
		}
	}
}

// TestBackgroundTurnBell: завершение/ошибка фоновой сессии звенят, активная — нет,
// отмена фоновой — без сигнала.
func TestBackgroundTurnBell(t *testing.T) {
	t.Run("active silent", func(t *testing.T) {
		llmFake := newGateLLM(1)
		a, sa, _ := newParallelPair(t, llmFake)
		a.current = &sa
		a.ed.SetText("active")
		a.submit()
		waitStartedCall(t, a, llmFake, 1)
		close(llmFake.gates[0])
		waitParallel(t, "active done", a, func() bool { return !a.running })
		if n := bellCount(a); n != 0 {
			t.Fatalf("активная сессия: звонков %d, want 0", n)
		}
	})
	t.Run("background done", func(t *testing.T) {
		llmFake := newGateLLM(1)
		a, sa, sb := newParallelPair(t, llmFake)
		a.current = &sa
		a.ed.SetText("bg")
		a.submit()
		waitStartedCall(t, a, llmFake, 1)
		a.switchToSession(&sb, false)
		close(llmFake.gates[0])
		waitParallel(t, "bg done", a, func() bool { return !a.isRunningSession(sa.ID) })
		if n := bellCount(a); n != 1 {
			t.Fatalf("фоновая сессия: звонков %d, want 1", n)
		}
	})
	t.Run("background error", func(t *testing.T) {
		llmFake := newGateLLM(1)
		llmFake.fail[1] = errors.New("boom")
		a, sa, sb := newParallelPair(t, llmFake)
		a.current = &sa
		a.ed.SetText("bg err")
		a.submit()
		waitStartedCall(t, a, llmFake, 1)
		a.switchToSession(&sb, false)
		close(llmFake.gates[0])
		waitParallel(t, "bg error done", a, func() bool { return !a.isRunningSession(sa.ID) })
		if n := bellCount(a); n != 1 {
			t.Fatalf("ошибка фоновой сессии: звонков %d, want 1", n)
		}
	})
	t.Run("background cancelled silent", func(t *testing.T) {
		llmFake := newGateLLM(1)
		a, sa, sb := newParallelPair(t, llmFake)
		a.current = &sa
		a.ed.SetText("bg cancel")
		a.submit()
		waitStartedCall(t, a, llmFake, 1)
		a.switchToSession(&sb, false)
		rt := a.runs[sa.ID]
		if rt == nil {
			t.Fatal("нет фонового runtime")
		}
		rt.cancelled = true
		rt.cancel()
		waitParallel(t, "bg cancelled", a, func() bool { return !a.isRunningSession(sa.ID) })
		if n := bellCount(a); n != 0 {
			t.Fatalf("отмена фоновой сессии: звонков %d, want 0", n)
		}
	})
}
