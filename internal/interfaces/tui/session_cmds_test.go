package tui

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ares/internal/agent"
	"ares/internal/app"
	"ares/internal/i18n"
	"ares/internal/llm"
	"ares/internal/storage"
	"ares/internal/term"
)

// newSessionFSApp создаёт fsApp с изолированным окружением; explicit=false —
// рантайм без явного workspace (как запуск без --workspace).
func newSessionFSApp(t *testing.T, explicit bool) (*fsApp, string) {
	t.Helper()
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	for _, k := range menuEnvKeys {
		t.Setenv(k, env[k])
	}
	opts := app.Options{
		RootDir: root, Env: env, SettingsDir: env["ARES_HOME"],
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
	}
	if explicit {
		opts.Workspace = ws
	}
	rt, err := app.New(opts)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	th := NewTheme("mono", nil)
	a := &fsApp{
		rt: rt, term: &memTerminal{w: 100, h: 30}, th: th, lang: "en",
		tr:        func(key string, args ...any) string { return i18n.T("en", key, args...) },
		sg:        NewSuggest(),
		queueMode: "queue",
		runs:      make(map[string]*sessionRuntime),
		questions: make(chan questionEvent, 64),
		keys:      make(chan keyMsg, 64),
		events:    make(chan sessionEvent, 1024),
		done:      make(chan sessionDone, 4),
		quitCh:    make(chan struct{}),
	}
	a.ed = NewEditor(th)
	a.scr = NewScreen(100, 30)
	return a, ws
}

func writeImportFile(t *testing.T, path, title, role string, msgs []llm.Message) {
	t.Helper()
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	if err := enc.Encode(map[string]any{"type": "session", "title": title, "role": role}); err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		if err := enc.Encode(m); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func addSessionMessages(t *testing.T, store *storage.Store, id string, msgs ...llm.Message) {
	t.Helper()
	for _, m := range msgs {
		if err := store.AddMessage(id, m); err != nil {
			t.Fatal(err)
		}
	}
}

func TestResumePickerUseAndCancel(t *testing.T) {
	a, _ := newSessionFSApp(t, true)
	store := a.rt.Storage
	main, err := store.CreateSession("alpha-main", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	child, err := store.CreateSession("child-worker", "worker", "")
	if err != nil {
		t.Fatal(err)
	}

	a.runCommand(Command{Name: "sessions"})
	d := openSelectDialog(t, a)
	if d.Title() != "Sessions" {
		t.Errorf("заголовок пикера = %q", d.Title())
	}
	// Первая строка — «＋ New session…», далее сессии.
	if len(d.items) != 3 {
		t.Fatalf("элементов = %d, want 3 (New + 2 сессии)", len(d.items))
	}
	if d.items[0].Value != newSessionPickerValue || !strings.Contains(d.items[0].Label, "New session") {
		t.Errorf("первая строка = %+v", d.items[0])
	}
	seen := map[string]bool{}
	for _, it := range d.items {
		seen[it.Value] = true
		if it.Value == newSessionPickerValue {
			continue
		}
		if !strings.Contains(itemText(it), "orchestrator_smart") && !strings.Contains(itemText(it), "worker") {
			t.Errorf("текст без роли: %q", itemText(it))
		}
	}
	if !seen[main.ID] || !seen[child.ID] {
		t.Fatalf("в списке нет обеих сессий: %v", seen)
	}

	// Use session переключает на основную роль.
	pickValue(t, a, main.ID)
	ad := openSelectDialog(t, a)
	if !strings.Contains(ad.Title(), main.ID) || !strings.Contains(ad.Title(), "alpha-main") {
		t.Errorf("заголовок действий = %q", ad.Title())
	}
	for i, want := range []string{"Use session", "Rename…", "Delete", "Cancel"} {
		if ad.items[i].Label != want {
			t.Errorf("actions[%d] = %q, want %q", i, ad.items[i].Label, want)
		}
	}
	pickValue(t, a, "use")
	if a.current == nil || a.current.ID != main.ID {
		t.Fatalf("a.current = %+v", a.current)
	}
	if kind, text := lastBlockText(a); kind != blockPlain || !strings.Contains(text, "Using session "+main.ID) {
		t.Errorf("блок = %v %q", kind, text)
	}

	// Сессию не основной роли нельзя выбрать (как /use).
	a.runCommand(Command{Name: "sessions"})
	pickValue(t, a, child.ID)
	pickValue(t, a, "use")
	if a.current == nil || a.current.ID != main.ID {
		t.Errorf("a.current изменился на %+v", a.current)
	}
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "not found or not a") {
		t.Errorf("ошибка = %v %q", kind, text)
	}

	// Cancel в меню действий ничего не меняет.
	before := len(a.blocks)
	a.runCommand(Command{Name: "sessions"})
	pickValue(t, a, main.ID)
	pickValue(t, a, "cancel")
	if a.dlg != nil {
		t.Errorf("диалог не закрыт: %T", a.dlg)
	}
	if len(a.blocks) != before {
		t.Errorf("cancel добавил блоки: %d → %d", before, len(a.blocks))
	}

	// Esc в пикере — без изменений.
	a.runCommand(Command{Name: "sessions"})
	openSelectDialog(t, a)
	a.handleKey(kKind(term.KeyEsc))
	if a.dlg != nil || len(a.blocks) != before {
		t.Errorf("Esc в пикере: dlg=%T blocks=%d", a.dlg, len(a.blocks))
	}

	// Esc в меню действий — без изменений.
	a.runCommand(Command{Name: "sessions"})
	pickValue(t, a, main.ID)
	openSelectDialog(t, a)
	a.handleKey(kKind(term.KeyEsc))
	if a.dlg != nil || len(a.blocks) != before {
		t.Errorf("Esc в действиях: dlg=%T blocks=%d", a.dlg, len(a.blocks))
	}
}

func TestResumeRenameAndDelete(t *testing.T) {
	a, _ := newSessionFSApp(t, true)
	store := a.rt.Storage
	main, err := store.CreateSession("alpha", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	other, err := store.CreateSession("beta", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	child, err := store.CreateSession("child", "worker", other.ID)
	if err != nil {
		t.Fatal(err)
	}
	a.current = &main

	// Переименование текущей сессии: секрет вычищается, a.current обновляется.
	t.Setenv("AI_API_KEY", "supersecret123")
	a.runCommand(Command{Name: "sessions"})
	pickValue(t, a, main.ID)
	pickValue(t, a, "rename")
	in := openInputDialog(t, a)
	if in.Title() != "Rename session" || in.Value() != "alpha" {
		t.Fatalf("input-диалог: title=%q value=%q", in.Title(), in.Value())
	}
	a.handleKey(kKind(term.KeyCtrlU))
	typeKeys(in, "new supersecret123 title")
	a.handleKey(kKind(term.KeyEnter))
	stored, err := store.GetSession(main.ID)
	if err != nil || stored == nil {
		t.Fatalf("GetSession: %+v err=%v", stored, err)
	}
	if strings.Contains(stored.Title, "supersecret123") || !strings.Contains(stored.Title, "***") {
		t.Errorf("секрет не вычищен: %q", stored.Title)
	}
	if a.current == nil || a.current.Title != stored.Title {
		t.Errorf("a.current.Title = %+v", a.current)
	}
	if !strings.Contains(a.status, "Session renamed") {
		t.Errorf("статус = %q", a.status)
	}

	// Пустое название отклоняется.
	a.runCommand(Command{Name: "sessions"})
	pickValue(t, a, main.ID)
	pickValue(t, a, "rename")
	in = openInputDialog(t, a)
	a.handleKey(kKind(term.KeyCtrlU))
	a.handleKey(kKind(term.KeyEnter))
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "session title is empty") {
		t.Errorf("пустое имя: %v %q", kind, text)
	}
	if got, _ := store.GetSession(main.ID); got == nil || got.Title != stored.Title {
		t.Errorf("пустое имя изменило сессию: %+v", got)
	}

	// Переименование не текущей сессии не трогает a.current.
	a.runCommand(Command{Name: "sessions"})
	pickValue(t, a, other.ID)
	pickValue(t, a, "rename")
	in = openInputDialog(t, a)
	a.handleKey(kKind(term.KeyCtrlU))
	typeKeys(in, "beta renamed")
	a.handleKey(kKind(term.KeyEnter))
	if got, _ := store.GetSession(other.ID); got == nil || got.Title != "beta renamed" {
		t.Errorf("other title = %+v", got)
	}
	if a.current == nil || a.current.ID != main.ID {
		t.Errorf("a.current изменился: %+v", a.current)
	}

	// Удаление другой сессии: по умолчанию «Нет», 'n' — нет, Esc — нет, 'y' — каскад.
	for _, key := range []term.Key{kKind(term.KeyEnter), kRune('n'), kKind(term.KeyEsc)} {
		a.runCommand(Command{Name: "sessions"})
		pickValue(t, a, other.ID)
		pickValue(t, a, "delete")
		cd, ok := a.dlg.(*confirmDialog)
		if !ok {
			t.Fatalf("ожидался confirm-диалог, получено %T", a.dlg)
		}
		if cd.Title() != "Delete session" || cd.Selected() != "no" || !strings.Contains(cd.question, other.ID) {
			t.Errorf("confirm: title=%q selected=%q question=%q", cd.Title(), cd.Selected(), cd.question)
		}
		a.handleKey(key)
		if got, _ := store.GetSession(other.ID); got == nil {
			t.Fatalf("клавиша %+v удалила сессию", key)
		}
	}
	a.runCommand(Command{Name: "sessions"})
	pickValue(t, a, other.ID)
	pickValue(t, a, "delete")
	a.handleKey(kRune('y'))
	if got, _ := store.GetSession(other.ID); got != nil {
		t.Errorf("other не удалена: %+v", got)
	}
	if got, _ := store.GetSession(child.ID); got != nil {
		t.Errorf("дочерняя сессия не удалена: %+v", got)
	}
	if a.current == nil || a.current.ID != main.ID {
		t.Errorf("удаление другой сбросило текущую: %+v", a.current)
	}
	if !strings.Contains(a.status, "Session deleted") {
		t.Errorf("статус = %q", a.status)
	}

	// Удаление текущей сессии заменяет её новой активной.
	a.runCommand(Command{Name: "sessions"})
	pickValue(t, a, main.ID)
	pickValue(t, a, "delete")
	a.handleKey(kRune('y'))
	if a.current == nil || a.current.ID == main.ID {
		t.Errorf("a.current не переключён на новую сессию: %+v", a.current)
	}
	if got, _ := store.GetSession(main.ID); got != nil {
		t.Errorf("текущая сессия не удалена: %+v", got)
	}
	if !strings.Contains(a.status, "Session deleted") {
		t.Errorf("статус = %q", a.status)
	}
}

func TestResumeDeleteParentResetsChildCurrent(t *testing.T) {
	a, _ := newSessionFSApp(t, true)
	store := a.rt.Storage
	parent, err := store.CreateSession("parent", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	child, err := store.CreateSession("child", "worker", parent.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Текущая сессия — дочерняя; удаление родителя уносит её каскадом.
	a.current = &child
	a.runCommand(Command{Name: "sessions"})
	pickValue(t, a, parent.ID)
	pickValue(t, a, "delete")
	a.handleKey(kRune('y'))
	if a.current == nil || a.current.ID == parent.ID || a.current.ID == child.ID {
		t.Errorf("a.current не переключён на новую сессию после каскадного удаления: %+v", a.current)
	}
	if got, err := store.GetSession(child.ID); err != nil || got != nil {
		t.Errorf("дочерняя сессия не удалена: %+v err=%v", got, err)
	}
	if got, _ := store.GetSession(parent.ID); got != nil {
		t.Errorf("родительская сессия не удалена: %+v", got)
	}
	if !strings.Contains(a.status, "Session deleted") {
		t.Errorf("статус = %q", a.status)
	}
	sawNoSession := false
	for _, b := range a.blocks {
		if b.kind == blockPlain && strings.Contains(b.text, "new session") {
			sawNoSession = true
		}
	}
	if !sawNoSession {
		t.Errorf("resetSession не добавил блок новой сессии: %+v", a.blocks)
	}
}

func TestImportCommand(t *testing.T) {
	a, _ := newSessionFSApp(t, true)
	store := a.rt.Storage
	ws := a.rt.Workspace

	// Пустой аргумент — usage-ошибка.
	a.runCommand(Command{Name: "sessions", Arg: "import"})
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "usage: /sessions import <path>") {
		t.Errorf("пустой аргумент: %v %q", kind, text)
	}
	// Отсутствующий файл — ошибка чтения.
	a.runCommand(Command{Name: "sessions", Arg: "import " + "does-not-exist.jsonl"})
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "failed to read import file") {
		t.Errorf("нет файла: %v %q", kind, text)
	}
	if sessions, _ := store.ListSessions(); len(sessions) != 0 {
		t.Fatalf("сессии созданы при ошибках: %+v", sessions)
	}

	// Относительный путь — от workspace, основная роль становится текущей.
	writeImportFile(t, filepath.Join(ws, "rel.jsonl"), "Rel Import", "orchestrator_smart", []llm.Message{
		{Role: "user", Content: "hi"},
		{Role: "assistant", Content: "rel answer"},
	})
	a.runCommand(Command{Name: "sessions", Arg: "import " + "rel.jsonl"})
	kind, text := lastBlockText(a)
	if kind != blockPlain || !strings.Contains(text, "Imported session: Rel Import (") {
		t.Fatalf("относительный импорт: %v %q", kind, text)
	}
	if a.current == nil || a.current.Title != "Rel Import" {
		t.Fatalf("a.current = %+v", a.current)
	}
	msgs, err := store.GetMessages(a.current.ID)
	if err != nil || len(msgs) != 2 || msgs[1].Content != "rel answer" {
		t.Errorf("импортированные сообщения: %+v err=%v", msgs, err)
	}

	// Абсолютный путь, роль не основная — импортируется, но не переключается.
	absPath := filepath.Join(t.TempDir(), "abs.jsonl")
	writeImportFile(t, absPath, "Worker Import", "worker", []llm.Message{{Role: "user", Content: "x"}})
	a.runCommand(Command{Name: "sessions", Arg: "import " + absPath})
	kind, text = lastBlockText(a)
	if kind != blockPlain || !strings.Contains(text, "Imported session: Worker Import (") ||
		!strings.Contains(text, "worker") || !strings.Contains(text, "not switched") {
		t.Fatalf("импорт не основной роли: %v %q", kind, text)
	}
	if a.current == nil || a.current.Title != "Rel Import" {
		t.Errorf("не основная роль переключила текущую: %+v", a.current)
	}
	sessions, err := store.ListSessions()
	if err != nil || len(sessions) != 2 {
		t.Fatalf("sessions = %+v err=%v", sessions, err)
	}
	foundWorker := false
	for _, s := range sessions {
		if s.Title == "Worker Import" && s.Role == "worker" {
			foundWorker = true
		}
	}
	if !foundWorker {
		t.Errorf("сессия worker не сохранена: %+v", sessions)
	}

	// Без явного workspace относительный путь берётся из эффективного workspace сессии.
	b, _ := newSessionFSApp(t, false)
	effDir := t.TempDir()
	eff, err := b.rt.Storage.CreateSession("eff", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.rt.Storage.AddSessionWorkspace(eff.ID, effDir); err != nil {
		t.Fatal(err)
	}
	b.current = &eff
	writeImportFile(t, filepath.Join(effDir, "eff.jsonl"), "Effective Import", "orchestrator_smart", nil)
	b.runCommand(Command{Name: "sessions", Arg: "import " + "eff.jsonl"})
	if b.current == nil || b.current.Title != "Effective Import" {
		if kind, text := lastBlockText(b); kind != blockPlain {
			t.Fatalf("импорт из эффективного workspace: %v %q", kind, text)
		}
		t.Fatalf("a.current = %+v", b.current)
	}
}

func TestCopyCommand(t *testing.T) {
	a, _ := newSessionFSApp(t, true)
	store := a.rt.Storage
	old := clipboardWrite
	defer func() { clipboardWrite = old }()
	var got string
	calls := 0
	clipboardWrite = func(text string) error { calls++; got = text; return nil }

	// Без сессии — ошибка tui.copy.noSession, буфер не трогаем.
	a.runCommand(Command{Name: "session", Arg: "copy"})
	if kind, text := lastBlockText(a); kind != blockError || text != "No active session" {
		t.Errorf("без сессии: %v %q", kind, text)
	}
	if calls != 0 {
		t.Errorf("clipboard вызван %d раз", calls)
	}

	// Копируется последний непустой ответ ассистента.
	s, err := store.CreateSession("copy", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	addSessionMessages(t, store, s.ID,
		llm.Message{Role: "user", Content: "question"},
		llm.Message{Role: "assistant", Content: "first answer"},
		llm.Message{Role: "tool", Content: "tool output"},
		llm.Message{Role: "assistant", Content: "   "},
		llm.Message{Role: "user", Content: "again"},
		llm.Message{Role: "assistant", Content: "last answer"},
		llm.Message{Role: "tool", Content: "trailing tool"},
	)
	a.current = &s
	a.runCommand(Command{Name: "session", Arg: "copy"})
	if calls != 1 || got != "last answer" {
		t.Errorf("calls=%d copied=%q", calls, got)
	}
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Copied to clipboard" {
		t.Errorf("блок = %v %q", kind, text)
	}

	// Нет ответа ассистента — ошибка, буфер не трогаем.
	empty, err := store.CreateSession("empty", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	addSessionMessages(t, store, empty.ID,
		llm.Message{Role: "user", Content: "q"},
		llm.Message{Role: "tool", Content: "t"},
	)
	a.current = &empty
	a.runCommand(Command{Name: "session", Arg: "copy"})
	if calls != 1 {
		t.Errorf("clipboard вызван при отсутствии ответа: %d", calls)
	}
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "no assistant message to copy") {
		t.Errorf("нет ответа: %v %q", kind, text)
	}

	// Ошибка буфера — локализованная ошибка без текста сообщения.
	secretText := "do-not-leak-this-answer"
	clipboardWrite = func(string) error { return errors.New("clipboard failed") }
	clip, err := store.CreateSession("clip", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	addSessionMessages(t, store, clip.ID, llm.Message{Role: "assistant", Content: secretText})
	a.current = &clip
	a.runCommand(Command{Name: "session", Arg: "copy"})
	kind, text := lastBlockText(a)
	if kind != blockError || !strings.Contains(text, "clipboard copy failed: clipboard failed") || strings.Contains(text, secretText) {
		t.Errorf("ошибка буфера: %v %q", kind, text)
	}

	// Нет утилиты буфера — локализованная ошибка tui.copy.noUtility.
	clipboardWrite = func(string) error { return errNoClipboardUtility }
	a.runCommand(Command{Name: "session", Arg: "copy"})
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "no clipboard utility found") {
		t.Errorf("нет утилиты: %v %q", kind, text)
	}
}

func TestClipboardErrorLocalization(t *testing.T) {
	cases := []struct {
		err  error
		lang string
		want string
	}{
		{errNoClipboardUtility, "en", "no clipboard utility found"},
		{errNoClipboardUtility, "ru", "не найдена утилита буфера обмена"},
		{errors.New("boom"), "en", "clipboard copy failed: boom"},
		{errors.New("boom"), "ru", "не удалось скопировать в буфер: boom"},
	}
	for _, tc := range cases {
		if got := clipboardError(tc.err, tc.lang).Error(); got != tc.want {
			t.Errorf("clipboardError(%v, %q) = %q, want %q", tc.err, tc.lang, got, tc.want)
		}
	}
}

func TestLineModeCopyClipboardError(t *testing.T) {
	for _, tc := range []struct{ lang, want string }{
		{"en", "no clipboard utility found"},
		{"ru", "не найдена утилита буфера обмена"},
	} {
		t.Setenv("ARES_LANG", tc.lang)
		root, _, ws, env := setupTUIEnv(t, tc.lang)
		for _, k := range menuEnvKeys {
			t.Setenv(k, env[k])
		}
		old := clipboardWrite
		clipboardWrite = func(string) error { return errNoClipboardUtility }
		var out, errOut bytes.Buffer
		code := Run(Options{
			RootDir: root, Workspace: ws, In: strings.NewReader("hello\n/session copy\n/quit\n"), Out: &out, Err: &errOut, Env: env,
			LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "ANSWER-TEXT"} },
		})
		clipboardWrite = old
		if code != 0 {
			t.Fatalf("%s: Run exit = %d, errOut=%s", tc.lang, code, errOut.String())
		}
		found := false
		for _, line := range strings.Split(out.String(), "\n") {
			if strings.Contains(line, tc.want) {
				found = true
				if strings.Contains(line, "ANSWER-TEXT") {
					t.Errorf("%s: ошибка содержит текст сообщения: %q", tc.lang, line)
				}
			}
		}
		if !found {
			t.Errorf("%s: вывод без %q:\n%s", tc.lang, tc.want, out.String())
		}
	}
}

func TestLineModeSanitizesImportedText(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	for _, k := range menuEnvKeys {
		t.Setenv(k, env[k])
	}
	evilTitle := "EVIL\x1b[31mRED\x1b[0m\x07\x1b]0;pwn\x07\u009bCTRL end"
	writeImportFile(t, filepath.Join(ws, "evil.jsonl"), evilTitle, "orchestrator_smart", []llm.Message{{Role: "user", Content: "q"}})
	input := "/sessions import evil.jsonl\n/sessions\n/session name\n/session\n/session name New\x1b[31mTitle\x07\n/quit\n"
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader(input), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, errOut=%s", code, errOut.String())
	}
	text := out.String()
	for _, bad := range []rune{0x1b, 0x07, 0x9b} {
		if strings.ContainsRune(text, bad) {
			t.Errorf("вывод содержит управляющий символ %U:\n%q", bad, text)
		}
	}
	for _, want := range []string{"EVIL", "RED", "CTRL", "end", "Imported session:", "Sessions (2):", "title: ", "Session title: ", "Session renamed: ", "New"} {
		if !strings.Contains(text, want) {
			t.Errorf("вывод без %q:\n%s", want, text)
		}
	}
	// стартовая сессия + импортированная
	if sessions, _ := storage.New(dataDir).ListSessions(); len(sessions) != 2 {
		t.Errorf("sessions = %d, want 2", len(sessions))
	}

	// FormatSessions чистит и заголовок, и роль.
	raw := FormatSessions([]storage.Session{{ID: "id1", Title: "A\x1b[31mB\x07C", Role: "work\x1b[2Jer", UpdatedAt: "t"}}, "id1", "en")
	if strings.ContainsAny(raw, "\x1b\x07") || !strings.Contains(raw, "A") || !strings.Contains(raw, "C") {
		t.Errorf("FormatSessions не очищен: %q", raw)
	}
}

func TestLineModeResumeImportCopy(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	for _, k := range menuEnvKeys {
		t.Setenv(k, env[k])
	}
	old := clipboardWrite
	defer func() { clipboardWrite = old }()
	var clips []string
	clipboardWrite = func(text string) error { clips = append(clips, text); return nil }

	writeImportFile(t, filepath.Join(ws, "line-import.jsonl"), "Imported Line", "orchestrator_smart", []llm.Message{
		{Role: "user", Content: "imported q"},
		{Role: "assistant", Content: "imported reply"},
	})
	input := strings.Join([]string{
		"hello",
		"/session copy",
		"/sessions import line-import.jsonl",
		"/sessions import",
		"/sessions import missing.jsonl",
		"/session copy",
		"/sessions",
		"/quit",
	}, "\n") + "\n"
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader(input), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "pong"} },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, errOut=%s", code, errOut.String())
	}
	text := out.String()
	for _, want := range []string{
		"pong", "Copied to clipboard", "Imported session: Imported Line (",
		"usage: /sessions import <path>", "failed to read import file", "Sessions (2):",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("вывод line-режима без %q:\n%s", want, text)
		}
	}
	if len(clips) != 2 || clips[0] != "pong" || clips[1] != "imported reply" {
		t.Errorf("clipboard = %v", clips)
	}
	if sessions, _ := storage.New(dataDir).ListSessions(); len(sessions) != 2 {
		t.Errorf("sessions = %d, want 2", len(sessions))
	}
}

func TestFullscreenResumeDialog(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	older, err := store.CreateSession("older", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	newer, err := store.CreateSession("newer", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 100, 40, &fakeLLM{reply: "x"})
	feed(t, pw, "/sessions\r")
	waitOutput(t, tr, "╭─ Sessions", 3*time.Second)
	waitOutput(t, tr, older.ID, 3*time.Second)
	waitOutput(t, tr, newer.ID, 3*time.Second)
	// Первая строка — «＋ New session…»; фильтр по названию оставляет newer.
	waitOutput(t, tr, "New session", 3*time.Second)
	feed(t, pw, "newer")
	waitOutput(t, tr, "1/1", 3*time.Second)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Session: newer ("+newer.ID+")", 3*time.Second)
	waitOutput(t, tr, "Use session", 3*time.Second)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Using session "+newer.ID, 3*time.Second)
	// Esc закрывает пикер без изменений; /copy по сессии без сообщений — ошибка.
	feed(t, pw, "/sessions\r")
	waitOutputCount(t, tr, "╭─ Sessions", 2, 3*time.Second)
	feedEsc(t, pw)
	feed(t, pw, "/session copy\r")
	waitOutput(t, tr, "no assistant message to copy", 3*time.Second)
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
}
