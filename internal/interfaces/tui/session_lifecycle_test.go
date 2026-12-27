package tui

import (
	"bytes"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ares/internal/agent"
	"ares/internal/buildinfo"
	"ares/internal/i18n"
	"ares/internal/knowledge"
	"ares/internal/llm"
	"ares/internal/storage"
)

// TestDisplayVersionAndHeader: шапка не дублирует «v» (релизные теги уже с v),
// версия без ведущей v получает «v», dev/пустая — «dev»; EN и RU шаблоны.
func TestDisplayVersionAndHeader(t *testing.T) {
	old := buildinfo.Version
	t.Cleanup(func() { buildinfo.Version = old })
	for in, want := range map[string]string{
		"":           "dev",
		"   ":        "dev",
		"dev":        "dev",
		"1.2.3":      "v1.2.3",
		"v0.0.0.23":  "v0.0.0.23",
		"V1.0":       "V1.0",
		"  v0.0.1  ": "v0.0.1",
	} {
		if got := displayVersion(in); got != want {
			t.Errorf("displayVersion(%q) = %q, want %q", in, got, want)
		}
	}
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	s, err := a.rt.Storage.CreateSession("sess", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &s

	buildinfo.Version = "v0.0.0.23"
	en := a.headerLine(newRenderer(a.th, "en", 120))
	if !strings.Contains(en, "ARES v0.0.0.23") || strings.Contains(en, "ARES vv") {
		t.Errorf("EN шапка = %q", en)
	}
	a.lang = "ru"
	a.tr = func(key string, args ...any) string { return i18n.T("ru", key, args...) }
	ru := a.headerLine(newRenderer(a.th, "ru", 120))
	if !strings.Contains(ru, "АРЭС v0.0.0.23") || strings.Contains(ru, "АРЭС vv") {
		t.Errorf("RU шапка = %q", ru)
	}
	buildinfo.Version = "0.0.0.23"
	if got := a.headerLine(newRenderer(a.th, "ru", 120)); !strings.Contains(got, "АРЭС v0.0.0.23") {
		t.Errorf("RU шапка без v = %q", got)
	}
	buildinfo.Version = ""
	if got := a.headerLine(newRenderer(a.th, "ru", 120)); !strings.Contains(got, "АРЭС dev ") {
		t.Errorf("RU dev шапка = %q", got)
	}
}

// TestFullscreenHeaderVersionE2E: полноэкранная шапка показывает версию без
// двойного «v» (buildinfo.Version = тег релиза).
func TestFullscreenHeaderVersionE2E(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	old := buildinfo.Version
	t.Cleanup(func() { buildinfo.Version = old })
	buildinfo.Version = "v0.0.0.23"
	root, _, ws, env := setupTUIEnv(t, "en")
	pr, pw := io.Pipe()
	tr := &memTerminal{in: pr, w: 120, h: 30}
	codeCh := make(chan int, 1)
	errOut := &bytes.Buffer{}
	go func() {
		codeCh <- Run(Options{
			RootDir: root, Workspace: ws, Out: io.Discard, Err: errOut, Env: env,
			LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
			Terminal:   tr, Theme: "mono", TUI: "full",
		})
	}()
	waitOutput(t, tr, "ARES v0.0.0.23", 3*time.Second)
	if out := tr.out.String(); strings.Contains(out, "vv") {
		t.Errorf("в шапке двойное v: %q", out)
	}
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
}

// TestFullscreenStartupActiveSession: сессия активна с самого старта (видна в
// шапке), /name работает до первого сообщения, /clone на пустой сессии даёт
// локализованную ошибку, после сообщения — клонирует и показывает историю.
func TestFullscreenStartupActiveSession(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	llmFake := &fakeLLM{reply: "reply-ok"}
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 220, 30, llmFake)
	store := storage.New(dataDir)
	sessions, _ := store.ListSessions()
	if len(sessions) != 1 {
		t.Fatalf("стартовая сессия не создана: %+v", sessions)
	}
	startID := sessions[0].ID
	if !strings.Contains(tr.out.String(), "session: "+startID) {
		t.Errorf("шапка не показывает стартовую сессию %s:\n%s", startID, tr.out.String())
	}
	// /clone на пустой сессии — локализованная ошибка, без сырого текста хранилища.
	feed(t, pw, "/session clone\r")
	waitOutput(t, tr, "nothing to clone: the session has no messages yet", 3*time.Second)
	// /name до первого сообщения.
	feed(t, pw, "/session name foo\r")
	waitOutput(t, tr, "Session renamed: foo", 3*time.Second)
	if got, _ := store.GetSession(startID); got == nil || got.Title != "foo" {
		t.Fatalf("сессия после /name = %+v", got)
	}
	// После сообщения /clone клонирует и переключается на копию.
	mark := outputMark(tr)
	feed(t, pw, "hello\r")
	waitOutputAfter(t, tr, mark, "reply-ok", 5*time.Second)
	waitTurnDoneAfter(t, tr, mark, 1)
	feed(t, pw, "/session clone\r")
	waitOutput(t, tr, "Cloned session", 3*time.Second)
	sessions, _ = store.ListSessions()
	if len(sessions) != 2 {
		t.Fatalf("sessions = %+v", sessions)
	}
	var cloned *storage.Session
	for i := range sessions {
		if sessions[i].ID != startID {
			cloned = &sessions[i]
		}
	}
	if cloned == nil || cloned.Title != "foo (clone)" {
		t.Fatalf("clone = %+v", cloned)
	}
	// Транскрипт клона показывает скопированную переписку.
	waitOutput(t, tr, "hello", 3*time.Second)
	if msgs, _ := store.GetMessages(cloned.ID); len(msgs) != 2 || msgs[1].Content != "reply-ok" {
		t.Errorf("сообщения клона = %+v", msgs)
	}
	if !strings.Contains(tr.out.String(), "session: "+cloned.ID) {
		t.Errorf("шапка не обновилась на клон %s", cloned.ID)
	}
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
}

// TestCloneForkEmptyLocalized: пустые сессии — локализованные сообщения (EN/RU)
// для /clone и /fork; служебные записи (/name, /model, /thinking) не делают
// сессию непустой — нужны настоящие message-записи.
func TestCloneForkEmptyLocalized(t *testing.T) {
	for _, lang := range []string{"en", "ru"} {
		root, _, ws, env := setupTUIEnv(t, lang)
		a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
		a.lang = lang
		a.tr = func(key string, args ...any) string { return i18n.T(lang, key, args...) }
		s, err := a.rt.Storage.CreateSession("empty", "orchestrator_smart", "")
		if err != nil {
			t.Fatal(err)
		}
		a.current = &s
		// Метаданные без единственного сообщения.
		if _, err := a.rt.Storage.AddSessionInfo(s.ID, "foo"); err != nil {
			t.Fatal(err)
		}
		if _, err := a.rt.Storage.AddModelChange(s.ID, "openai", "m", "https://api.deepseek.com"); err != nil {
			t.Fatal(err)
		}
		if _, err := a.rt.Storage.AddThinkingLevelChange(s.ID, "high"); err != nil {
			t.Fatal(err)
		}
		a.runCommand(Command{Name: "session", Arg: "clone"})
		if kind, text := lastBlockText(a); kind != blockError || text != i18n.T(lang, "tui.clone.empty") {
			t.Errorf("%s /clone пустой после метаданных: %v %q", lang, kind, text)
		}
		a.runCommand(Command{Name: "session", Arg: "fork"})
		if kind, text := lastBlockText(a); kind != blockError || text != i18n.T(lang, "tui.fork.empty") {
			t.Errorf("%s /fork пустой после метаданных: %v %q", lang, kind, text)
		}
		// Настоящее сообщение — клон и ответвление снова доступны.
		if err := a.rt.Storage.AddMessage(a.current.ID, llm.Message{Role: "user", Content: "real message"}); err != nil {
			t.Fatal(err)
		}
		a.runCommand(Command{Name: "session", Arg: "clone"})
		if a.current == nil || a.current.ID == s.ID {
			t.Errorf("%s /clone после сообщения не создал клон: %+v", lang, a.current)
		}
		if a.current != nil && a.current.Title != "foo (clone)" {
			t.Errorf("%s клон = %+v", lang, a.current)
		}
	}
}

// TestFullscreenAutoTitleAndExplicitName: первое сообщение задаёт имя
// автосозданной сессии; явное /name до него не перезаписывается.
func TestFullscreenAutoTitleAndExplicitName(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	// Авто-заголовок.
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 120, 30, &fakeLLM{reply: "pong"})
	mark := outputMark(tr)
	feed(t, pw, "hello world\r")
	waitOutputAfter(t, tr, mark, "pong", 5*time.Second)
	waitTurnDoneAfter(t, tr, mark, 1)
	store := storage.New(dataDir)
	sessions, _ := store.ListSessions()
	if len(sessions) != 1 || sessions[0].Title != "hello world" {
		t.Fatalf("авто-заголовок: %+v", sessions)
	}
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)

	// Явное /name до первого сообщения.
	root2, dataDir2, ws2, env2 := setupTUIEnv(t, "en")
	tr2, pw2, codeCh2, errOut2 := startFullscreen(t, root2, ws2, env2, 120, 30, &fakeLLM{reply: "pong"})
	feed(t, pw2, "/session name My custom name\r")
	waitOutput(t, tr2, "Session renamed: My custom name", 3*time.Second)
	mark2 := outputMark(tr2)
	feed(t, pw2, "hello world\r")
	waitOutputAfter(t, tr2, mark2, "pong", 5*time.Second)
	waitTurnDoneAfter(t, tr2, mark2, 1)
	sessions2, _ := storage.New(dataDir2).ListSessions()
	if len(sessions2) != 1 || sessions2[0].Title != "My custom name" {
		t.Fatalf("явное имя перезаписано: %+v", sessions2)
	}
	feed(t, pw2, "/quit\r")
	waitExit(t, codeCh2, errOut2)
}

// TestFullscreenNewCreatesActiveSession: /new создаёт новую активную сессию,
// очищает транскрипт; следующее сообщение уходит в новую сессию.
func TestFullscreenNewCreatesActiveSession(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	llmFake := &fakeLLM{reply: "pong"}
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 120, 30, llmFake)
	store := storage.New(dataDir)
	sessions, _ := store.ListSessions()
	if len(sessions) != 1 {
		t.Fatalf("стартовая сессия: %+v", sessions)
	}
	firstID := sessions[0].ID
	mark := outputMark(tr)
	feed(t, pw, "hello\r")
	waitOutputAfter(t, tr, mark, "pong", 5*time.Second)
	waitTurnDoneAfter(t, tr, mark, 1)
	feed(t, pw, "/sessions new\r")
	waitOutput(t, tr, "Start a new session?", 3*time.Second)
	feed(t, pw, "y")
	waitOutput(t, tr, "new session: ", 3*time.Second)
	sessions, _ = store.ListSessions()
	if len(sessions) != 2 {
		t.Fatalf("после /new sessions = %+v", sessions)
	}
	var secondID string
	for _, s := range sessions {
		if s.ID != firstID {
			secondID = s.ID
		}
	}
	if secondID == "" || !strings.Contains(tr.out.String(), secondID) {
		t.Fatalf("новая сессия не показана: second=%q\n%s", secondID, tr.out.String())
	}
	// Новая сессия: «pong» и «Usage: calls=1» уже есть в накопительном выводе
	// прошлой сессии, поэтому ждём только вывод после mark.
	mark = outputMark(tr)
	feed(t, pw, "second message\r")
	waitOutputAfter(t, tr, mark, "pong", 5*time.Second)
	waitTurnDoneAfter(t, tr, mark, 1)
	waitUntil(t, "второе сообщение во второй сессии", 5*time.Second, func() bool {
		msgs, _ := store.GetMessages(secondID)
		return len(msgs) == 2
	})
	if msgs, _ := store.GetMessages(firstID); len(msgs) != 2 {
		t.Errorf("первая сессия изменилась: %+v", msgs)
	}
	if got, _ := store.GetSession(secondID); got == nil || got.Title != "second message" {
		t.Errorf("новая сессия не авто-названа: %+v", got)
	}
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
}

// TestFSResetSessionClearsTranscript: resetSession очищает блоки старой сессии
// и делает активной новую.
func TestFSResetSessionClearsTranscript(t *testing.T) {
	root, _, ws, env := setupTUIEnv(t, "en")
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	a.blocks = []block{{kind: blockUser, text: "old message"}, {kind: blockAssistant, text: "old answer"}}
	a.status = "old"
	a.resetSession()
	if a.current == nil {
		t.Fatal("resetSession не создал активную сессию")
	}
	if a.current.Title != "New session" {
		t.Errorf("название новой сессии = %q", a.current.Title)
	}
	for _, b := range a.blocks {
		if strings.Contains(b.text, "old") {
			t.Errorf("старый блок остался после /new: %+v", a.blocks)
		}
	}
	if len(a.blocks) != 1 || a.blocks[0].kind != blockPlain || !strings.Contains(a.blocks[0].text, a.current.ID) {
		t.Errorf("блоки после /new = %+v", a.blocks)
	}
	if a.status != a.tr("tui.status.newSession") {
		t.Errorf("status = %q", a.status)
	}
}

// TestSuggestArgItems: кандидаты аргументов с меткой/описанием, фильтр по
// названию, скрытие попапа при точном значении и подстановка с пробелом.
func TestSuggestArgItems(t *testing.T) {
	items := []ArgItem{
		{Value: "s-1", Label: "s-1 — Alpha task", Desc: "orchestrator · 2026-01-01"},
		{Value: "s-2", Label: "s-2 — Beta task", Desc: "orchestrator · 2026-01-02"},
	}
	argFn := func(cmd, arg string) []ArgItem {
		if cmd != "sessions" {
			return nil
		}
		return items
	}
	s := NewSuggest()
	s.UpdateArgs("/sessions ", 10, argFn, nil)
	if !s.Visible() || s.Mode() != suggestArgs || len(s.Items()) != 2 {
		t.Fatalf("попап /sessions: mode=%d items=%+v", s.Mode(), s.Items())
	}
	it := s.Items()[0]
	if it.Label != "s-1 — Alpha task" || it.Desc != "orchestrator · 2026-01-01" {
		t.Errorf("пункт попапа = %+v", it)
	}
	if apply, _ := s.Accept(); apply != "/sessions s-1 " {
		t.Errorf("Apply = %q", apply)
	}
	// Фильтр по названию, а не только по id.
	s.UpdateArgs("/sessions alpha", 15, argFn, nil)
	if !s.Visible() || len(s.Items()) != 1 || s.Items()[0].Label != "s-1 — Alpha task" {
		t.Errorf("фильтр по названию: %+v", s.Items())
	}
	// Точное значение (без/с хвостовым пробелом) скрывает попап.
	for _, text := range []string{"/sessions s-1", "/sessions s-1 "} {
		s.UpdateArgs(text, len([]rune(text)), argFn, nil)
		if s.Visible() {
			t.Errorf("%q: точное значение не должно показывать попап: %+v", text, s.Items())
		}
	}
}

// TestFullscreenUsePopupAndTranscriptReload: /use показывает сессии с названиями
// и описаниями; ввод полного id скрывает попап и Enter выполняет команду;
// транскрипт, шапка и следующее сообщение переключаются на выбранную сессию.
func TestFullscreenUsePopupAndTranscriptReload(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	target, err := store.CreateSession("Alpha task", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	addSessionMessages(t, store, target.ID,
		llm.Message{Role: "user", Content: "old question"},
		llm.Message{Role: "assistant", Content: "old answer"},
	)
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 220, 40, &fakeLLM{reply: "new reply"})
	// Попап аргументов при непустом префиксе: метка «id — название» и описание.
	feed(t, pw, "/sessions Alpha")
	waitOutput(t, tr, target.ID+" — Alpha task", 3*time.Second)
	waitOutput(t, tr, "orchestrator_smart", 3*time.Second)
	// Полный id скрывает попап — Enter выполняет /use, а не подставляет подсказку.
	feed(t, pw, "\x15")
	feed(t, pw, "/sessions "+target.ID)
	waitOutput(t, tr, "› /sessions "+target.ID, 3*time.Second)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Using session "+target.ID, 3*time.Second)
	// Транскрипт перестроен из сообщений сессии, шапка обновилась.
	waitOutput(t, tr, "old question", 3*time.Second)
	waitOutput(t, tr, "old answer", 3*time.Second)
	waitOutput(t, tr, "session: "+target.ID, 3*time.Second)
	// Следующее сообщение уходит в выбранную сессию.
	// Вывод накопительный: старый «Usage: calls=1» уже мог быть в буфере, поэтому
	// ждём именно новый usage после mark (барьер store.GetMessages — не барьер конца хода).
	mark := outputMark(tr)
	feed(t, pw, "follow up\r")
	waitOutputAfter(t, tr, mark, "new reply", 5*time.Second)
	waitTurnDoneAfter(t, tr, mark, 1)
	waitUntil(t, "сообщения в выбранной сессии", 5*time.Second, func() bool {
		msgs, _ := store.GetMessages(target.ID)
		return len(msgs) == 4
	})
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
}

// TestTranscriptReloadOnUseCloneImport: /use, /clone и /import перестраивают
// транскрипт полноэкранного TUI из сохранённых сообщений.
func TestTranscriptReloadOnUseCloneImport(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	store := a.rt.Storage
	orig, err := store.CreateSession("origin", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	addSessionMessages(t, store, orig.ID,
		llm.Message{Role: "user", Content: "q-orig"},
		llm.Message{Role: "assistant", Content: "a-orig"},
	)

	// /use
	a.blocks = []block{{kind: blockPlain, text: "stale"}}
	a.useSession(orig.ID)
	texts := blockTexts(a)
	if !containsString(texts, "q-orig") || !containsString(texts, "a-orig") || containsString(texts, "stale") {
		t.Errorf("после /use блоки = %v", texts)
	}
	if kind, text := lastBlockText(a); kind != blockPlain || !strings.Contains(text, "Using session "+orig.ID) {
		t.Errorf("последний блок = %v %q", kind, text)
	}

	// /clone — транскрипт клона.
	a.blocks = nil
	a.runCommand(Command{Name: "session", Arg: "clone"})
	cloneID := a.current.ID
	if cloneID == orig.ID {
		t.Fatal("clone не переключил сессию")
	}
	texts = blockTexts(a)
	if !containsString(texts, "q-orig") || !containsString(texts, "a-orig") {
		t.Errorf("после /clone блоки = %v", texts)
	}

	// /import — транскрипт импортированной сессии.
	writeImportFile(t, filepath.Join(ws, "life.jsonl"), "Imported", "orchestrator_smart", []llm.Message{
		{Role: "user", Content: "q-import"},
		{Role: "assistant", Content: "a-import"},
	})
	a.blocks = nil
	a.runCommand(Command{Name: "sessions", Arg: "import " + "life.jsonl"})
	if a.current == nil || a.current.Title != "Imported" {
		t.Fatalf("a.current после import = %+v", a.current)
	}
	texts = blockTexts(a)
	if !containsString(texts, "q-import") || !containsString(texts, "a-import") {
		t.Errorf("после /import блоки = %v", texts)
	}
	if kind, text := lastBlockText(a); kind != blockPlain || !strings.Contains(text, "Imported session: Imported (") {
		t.Errorf("последний блок после import = %v %q", kind, text)
	}

	// /fork — транскрипт ответвлённой сессии (ветка до выбранного сообщения).
	a.current = &orig
	a.blocks = nil
	entries, err := store.GetBranchEntries(orig.ID)
	if err != nil {
		t.Fatal(err)
	}
	var userEntryID string
	for _, e := range entries {
		if e.Kind == "message" && e.Message.Role == "user" {
			userEntryID = e.ID
		}
	}
	if userEntryID == "" {
		t.Fatal("в ветке нет user-записи")
	}
	a.onForkPicked(DialogResult{Accepted: true, Value: userEntryID})
	if a.current == nil || a.current.Title != "origin (fork)" {
		t.Fatalf("a.current после fork = %+v", a.current)
	}
	texts = blockTexts(a)
	if !containsString(texts, "q-orig") || containsString(texts, "stale") {
		t.Errorf("после /fork блоки = %v", texts)
	}
}

// TestFullscreenUseSuggestionAccept: Tab принимает подсказку аргумента
// («/use <id> » с пробелом), попап скрыт, Enter выполняет /use.
func TestFullscreenUseSuggestionAccept(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	target, err := store.CreateSession("Beta session", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	addSessionMessages(t, store, target.ID, llm.Message{Role: "user", Content: "beta question"})
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 200, 40, &fakeLLM{reply: "x"})
	feed(t, pw, "/sessions Beta")
	waitOutput(t, tr, target.ID+" — Beta session", 3*time.Second)
	// Префикс оставляет одного кандидата; Tab принимает подстановку.
	feed(t, pw, "\t")
	waitOutput(t, tr, "› /sessions "+target.ID, 3*time.Second)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Using session "+target.ID, 3*time.Second)
	waitOutput(t, tr, "beta question", 3*time.Second)
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
}

func blockTexts(a *fsApp) []string {
	out := make([]string, 0, len(a.blocks))
	for _, b := range a.blocks {
		out = append(out, b.text)
	}
	return out
}

func containsString(list []string, want string) bool {
	for _, s := range list {
		if strings.Contains(s, want) {
			return true
		}
	}
	return false
}

// TestLineModeSessionLifecycle: line-режим — активная сессия со старта,
// /name до сообщения, пустой /clone → локализованная ошибка, /clone после
// сообщения, /new создаёт новую активную сессию с авто-заголовком.
func TestLineModeSessionLifecycle(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	input := strings.Join([]string{
		"/session",
		"/session clone",
		"/session name FirstName",
		"/session name",
		"hello line",
		"/session clone",
		"/sessions new",
		"second line",
		"/session clone",
		"/quit",
	}, "\n") + "\n"
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader(input), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "pong"} },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, err=%s", code, errOut.String())
	}
	text := out.String()
	for _, want := range []string{
		"title: New session",
		"Session renamed: FirstName",
		"Session title: FirstName",
		"nothing to clone: the session has no messages yet",
		"Cloned session",
		"new session: ",
		"pong",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("вывод line-режима без %q:\n%s", want, text)
		}
	}
	sessions, _ := storage.New(dataDir).ListSessions()
	if len(sessions) != 4 { // FirstName, FirstName (clone), second line, second line (clone)
		t.Fatalf("sessions = %+v", sessions)
	}
	titles := map[string]int{}
	for _, s := range sessions {
		titles[s.Title]++
	}
	for _, want := range []string{"FirstName", "FirstName (clone)", "second line", "second line (clone)"} {
		if titles[want] != 1 {
			t.Errorf("titles = %v, want %q", titles, want)
		}
	}
}

// TestLineModeAutoTitleFirstMessage: первое сообщение задаёт имя автосозданной сессии.
func TestLineModeAutoTitleFirstMessage(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader("auto title msg\n/quit\n"), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "pong"} },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, err=%s", code, errOut.String())
	}
	sessions, _ := storage.New(dataDir).ListSessions()
	if len(sessions) != 1 || sessions[0].Title != "auto title msg" {
		t.Fatalf("sessions = %+v", sessions)
	}
}

// TestLineModeEmptyCloneLocalized: пустая сессия (даже после /name) — локализованная
// ошибка /clone в EN и RU.
func TestLineModeEmptyCloneLocalized(t *testing.T) {
	for _, tc := range []struct{ lang, want string }{
		{"en", "nothing to clone: the session has no messages yet"},
		{"ru", "нечего клонировать: в сессии пока нет сообщений"},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			t.Setenv("ARES_LANG", tc.lang)
			root, _, ws, env := setupTUIEnv(t, tc.lang)
			var out, errOut bytes.Buffer
			code := Run(Options{
				RootDir: root, Workspace: ws, In: strings.NewReader("/session name foo\n/session clone\n/quit\n"), Out: &out, Err: &errOut, Env: env,
				LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
			})
			if code != 0 {
				t.Fatalf("Run exit = %d, err=%s", code, errOut.String())
			}
			if !strings.Contains(out.String(), tc.want) {
				t.Errorf("вывод без %q:\n%s", tc.want, out.String())
			}
		})
	}
}

// TestFullscreenResumeFlagDefersStartupSession: при --resume стартовая сессия не
// создаётся, пока открыт пикер; выбор существующей — лишней сессии нет; отмена
// пикера — создаётся ровно одна стартовая сессия.
func TestFullscreenResumeFlagDefersStartupSession(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	// A: выбор существующей сессии.
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	existing, err := store.CreateSession("existing", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	tr, pw, codeCh, errOut := startFullscreenResume(t, root, ws, env, &fakeLLM{reply: "pong"})
	waitOutput(t, tr, "╭─ Sessions", 3*time.Second)
	waitOutput(t, tr, existing.ID, 3*time.Second)
	if sessions, _ := store.ListSessions(); len(sessions) != 1 {
		t.Fatalf("стартовая сессия создана при открытом пикере --resume: %+v", sessions)
	}
	// Первая строка — «＋ New session…»; фильтр оставляет существующую сессию.
	waitOutput(t, tr, "New session", 3*time.Second)
	feed(t, pw, "existing")
	waitOutput(t, tr, "1/1", 3*time.Second)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Session: existing ("+existing.ID+")", 3*time.Second)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Using session "+existing.ID, 3*time.Second)
	if sessions, _ := store.ListSessions(); len(sessions) != 1 {
		t.Fatalf("выбор сессии в --resume создал лишнюю сессию: %+v", sessions)
	}
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)

	// B: отмена пикера — стартовая сессия создаётся после его закрытия.
	root2, dataDir2, ws2, env2 := setupTUIEnv(t, "en")
	store2 := storage.New(dataDir2)
	existing2, err := store2.CreateSession("existing", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	tr2, pw2, codeCh2, errOut2 := startFullscreenResume(t, root2, ws2, env2, &fakeLLM{reply: "pong"})
	waitOutput(t, tr2, "╭─ Sessions", 3*time.Second)
	waitOutput(t, tr2, existing2.ID, 3*time.Second)
	feedEsc(t, pw2)
	waitUntil(t, "стартовая сессия создана после отмены --resume", 3*time.Second, func() bool {
		sessions, _ := store2.ListSessions()
		return len(sessions) == 2
	})
	mark := outputMark(tr2)
	feed(t, pw2, "hello\r")
	waitOutputAfter(t, tr2, mark, "pong", 5*time.Second)
	waitTurnDoneAfter(t, tr2, mark, 1)
	sessions, _ := store2.ListSessions()
	if len(sessions) != 2 {
		t.Fatalf("после отмены --resume лишние сессии: %+v", sessions)
	}
	var started *storage.Session
	for i := range sessions {
		if sessions[i].ID != existing2.ID {
			started = &sessions[i]
		}
	}
	if started == nil || started.Title != "hello" {
		t.Errorf("стартовая сессия после отмены = %+v", started)
	}
	feed(t, pw2, "/quit\r")
	waitExit(t, codeCh2, errOut2)
}

// TestLineGreetingShowsSessionID: приветствие line-режима показывает id
// созданной стартовой сессии; с --resume список существующих сессий идёт до него.
func TestLineGreetingShowsSessionID(t *testing.T) {
	for _, lang := range []string{"en", "ru"} {
		t.Run(lang, func(t *testing.T) {
			t.Setenv("ARES_LANG", lang)
			root, dataDir, ws, env := setupTUIEnv(t, lang)
			var out, errOut bytes.Buffer
			code := Run(Options{
				RootDir: root, Workspace: ws, In: strings.NewReader("/quit\n"), Out: &out, Err: &errOut, Env: env,
				LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
			})
			if code != 0 {
				t.Fatalf("Run exit = %d, err=%s", code, errOut.String())
			}
			sessions, _ := storage.New(dataDir).ListSessions()
			if len(sessions) != 1 {
				t.Fatalf("sessions = %+v", sessions)
			}
			want := i18n.T(lang, "tui.session.startLine", sessions[0].ID, sessions[0].Title)
			if !strings.Contains(out.String(), want) {
				t.Errorf("приветствие без %q:\n%s", want, out.String())
			}
		})
	}
	// --resume: список существующих сессий печатается до приветствия с новой.
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	old, err := store.CreateSession("preexisting", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader("/quit\n"), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
		Resume:     true,
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, err=%s", code, errOut.String())
	}
	text := out.String()
	if !strings.Contains(text, "Sessions (1):") {
		t.Errorf("список --resume должен показывать только существующую сессию:\n%s", text)
	}
	sessions, _ := store.ListSessions()
	if len(sessions) != 2 {
		t.Fatalf("после старта с --resume sessions = %+v", sessions)
	}
	var created *storage.Session
	for i := range sessions {
		if sessions[i].ID != old.ID {
			created = &sessions[i]
		}
	}
	if created == nil {
		t.Fatal("стартовая сессия не найдена")
	}
	want := i18n.T("en", "tui.session.startLine", created.ID, created.Title)
	idxList := strings.Index(text, "Sessions (1):")
	idxLine := strings.Index(text, want)
	if idxLine < 0 {
		t.Fatalf("приветствие без %q:\n%s", want, text)
	}
	if idxList < 0 || idxList > idxLine {
		t.Errorf("список --resume должен быть до приветствия с новой сессией:\n%s", text)
	}
}

// TestKnowledgeArgCandidatesDesc: описание заметки в попапе /knowledge не
// начинается с « · » без тегов.
func TestKnowledgeArgCandidatesDesc(t *testing.T) {
	root, _, ws, env := setupTUIEnv(t, "en")
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	store := knowledge.New(a.rt.Config.KnowledgeDir)
	if _, err := store.Write(knowledge.WriteInput{ID: "plain", Title: "Plain note", Content: "no tags"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Write(knowledge.WriteInput{ID: "tagged", Title: "Tagged note", Content: "with tags", Tags: []string{"go", "tui"}}); err != nil {
		t.Fatal(err)
	}
	if got := a.argCandidates("knowledge", ""); len(got) != 0 {
		t.Errorf("пустой аргумент /knowledge не должен давать подсказок: %+v", got)
	}
	byValue := map[string]ArgItem{}
	for _, it := range a.argCandidates("knowledge", "note") {
		byValue[it.Value] = it
	}
	plain, ok := byValue["plain"]
	if !ok {
		t.Fatalf("нет кандидата plain: %+v", byValue)
	}
	if plain.Label != "plain — Plain note" {
		t.Errorf("Label = %q", plain.Label)
	}
	if strings.HasPrefix(plain.Desc, " · ") || strings.HasPrefix(plain.Desc, "· ") {
		t.Errorf("Desc без тегов начинается с разделителя: %q", plain.Desc)
	}
	if strings.Contains(plain.Desc, "  ") || strings.TrimSpace(plain.Desc) == "" {
		t.Errorf("Desc без тегов = %q", plain.Desc)
	}
	tagged, ok := byValue["tagged"]
	if !ok {
		t.Fatalf("нет кандидата tagged: %+v", byValue)
	}
	if !strings.HasPrefix(tagged.Desc, "go, tui · ") {
		t.Errorf("Desc с тегами = %q", tagged.Desc)
	}
}

// TestAllBuiltinCommandsImplemented: каждая встроенная команда обрабатывается
// в обоих режимах (нет «Unknown command» / «Неизвестная команда»).
func TestAllBuiltinCommandsImplemented(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	var lines []string
	for _, spec := range CommandSpecs() {
		if spec.Name == "quit" {
			continue
		}
		lines = append(lines, "/"+spec.Name)
	}
	lines = append(lines, "/quit")
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader(strings.Join(lines, "\n") + "\n"), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
	})
	if code != 0 {
		t.Fatalf("line Run exit = %d, err=%s", code, errOut.String())
	}
	if strings.Contains(out.String(), "Unknown command") {
		t.Errorf("line: неизвестная встроенная команда:\n%s", out.String())
	}

	// Полноэкранный режим: каждая команда обрабатывается runCommand (не default).
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	for _, spec := range CommandSpecs() {
		if spec.Name == "quit" {
			continue
		}
		before := len(a.blocks)
		a.runCommand(Command{Name: spec.Name})
		// Команда может очистить транскрипт (/evolution) — срез только по новым блокам.
		if before > len(a.blocks) {
			before = len(a.blocks)
		}
		for _, b := range a.blocks[before:] {
			if b.kind == blockError && strings.Contains(b.text, "Unknown command") {
				t.Errorf("fullscreen /%s: %q", spec.Name, b.text)
			}
		}
		a.dlg = nil
	}
}
