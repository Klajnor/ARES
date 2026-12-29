package tui

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"time"

	"ares/internal/agent"
	"ares/internal/i18n"
	"ares/internal/storage"
)

// TestFullscreenLogoStartupBanner: при старте полноэкранного TUI в транскрипте
// есть ASCII-лого ARES с tagline и версией; баннер не пишется в Storage.
func TestFullscreenLogoStartupBanner(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	pr, pw := io.Pipe()
	tr := &memTerminal{in: pr, w: 100, h: 40}
	codeCh := make(chan int, 1)
	errOut := &bytes.Buffer{}
	go func() {
		codeCh <- Run(Options{
			RootDir: root, Workspace: ws, Out: io.Discard, Err: errOut, Env: env,
			LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
			Terminal:   tr, Theme: "mono", TUI: "full",
		})
	}()
	waitOutput(t, tr, "ARES dev", 3*time.Second)
	waitOutput(t, tr, "███████╗", 3*time.Second)
	waitOutput(t, tr, "Autonomous Recursive Evolving System · dev", 3*time.Second)
	_ = pw.Close()
	waitExit(t, codeCh, errOut)

	// Баннер — только UI-блок: в сессии нет сообщений.
	store := storage.New(dataDir)
	sessions, err := store.ListSessions()
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	if len(sessions) != 1 {
		t.Fatalf("sessions = %d, want 1", len(sessions))
	}
	msgs, err := store.GetMessages(sessions[0].ID)
	if err != nil {
		t.Fatalf("GetMessages: %v", err)
	}
	if len(msgs) != 0 {
		t.Errorf("лого попало в Storage: %d сообщений", len(msgs))
	}
}

// TestLogoNarrowAndWideRendering: на узком терминале (w=30) лого компактное и
// строки не шире ширины кадра; на обычном — блочный арт.
func TestLogoNarrowAndWideRendering(t *testing.T) {
	th := NewTheme("mono", nil)
	narrow := newRenderer(th, "en", 30).BlockLines(block{kind: blockLogo})
	joinedNarrow := strings.Join(narrow, "\n")
	if !strings.Contains(joinedNarrow, "ARES") {
		t.Errorf("узкое лого без ARES:\n%s", joinedNarrow)
	}
	if strings.Contains(joinedNarrow, "███████╗") {
		t.Errorf("на w=30 должен быть компактный вариант:\n%s", joinedNarrow)
	}
	for i, ln := range narrow {
		if w := StringWidth(ln); w > 30 {
			t.Errorf("узкая строка %d шириной %d > 30: %q", i, w, ln)
		}
	}
	wide := newRenderer(th, "en", 100).BlockLines(block{kind: blockLogo})
	joinedWide := strings.Join(wide, "\n")
	if !strings.Contains(joinedWide, "███████╗") || !strings.Contains(joinedWide, "Autonomous Recursive Evolving System") {
		t.Errorf("широкое лого неполное:\n%s", joinedWide)
	}
	for i, ln := range wide {
		if w := StringWidth(ln); w > 100 {
			t.Errorf("широкая строка %d шириной %d > 100: %q", i, w, ln)
		}
	}
}

// TestFullscreenLogoNarrowTerminal: на терминале 30×20 полноэкранный TUI
// стартует, кадр не ломается (компактное лого), выход штатный.
func TestFullscreenLogoNarrowTerminal(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 30, 20, &fakeLLM{reply: "x"})
	if strings.Contains(tr.out.String(), "███████╗") {
		t.Errorf("на w=30 в кадр попало широкое лого")
	}
	_ = pw.Close()
	waitExit(t, codeCh, errOut)
}

// TestLogoRUTagline: в русской локали tagline баннера — «Автономная рекурсивная
// эволюционирующая система» (и в каталоге i18n, и в отрендеренном лого).
func TestLogoRUTagline(t *testing.T) {
	const want = "Автономная рекурсивная эволюционирующая система"
	if got := i18n.T(i18n.LangRU, "tui.logo.tagline"); got != want {
		t.Fatalf("i18n.T(ru, tui.logo.tagline) = %q, want %q", got, want)
	}
	th := NewTheme("mono", nil)
	joined := strings.Join(newRenderer(th, "ru", 120).BlockLines(block{kind: blockLogo}), "\n")
	if !strings.Contains(joined, want) {
		t.Errorf("RU-лого без tagline %q:\n%s", want, joined)
	}
}

// TestLineLogoAndWelcome: строковый TUI печатает лого ARES, tagline и welcome.
func TestLineLogoAndWelcome(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader("/quit\n"), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, err=%s", code, errOut.String())
	}
	text := out.String()
	for _, want := range []string{"███████╗", "Autonomous Recursive Evolving System", "ARES TUI"} {
		if !strings.Contains(text, want) {
			t.Errorf("line TUI вывод без %q:\n%s", want, text)
		}
	}
}
