package tui

import (
	"bytes"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"ares/internal/agent"
	"ares/internal/i18n"
	"ares/internal/term"
)

func mapLookup(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func ctrlGKey() term.Key {
	return term.Key{Kind: term.KeyCtrlG, Rune: 'g', Ctrl: true}
}

func TestEditorCommandFromEnv(t *testing.T) {
	cases := []struct {
		name     string
		env      map[string]string
		wantName string
		wantArgs []string
		wantErr  bool
	}{
		{"visual wins", map[string]string{"VISUAL": "code --wait", "EDITOR": "vim"}, "code", []string{"--wait"}, false},
		{"editor only", map[string]string{"EDITOR": "nano"}, "nano", nil, false},
		{"whitespace visual falls back", map[string]string{"VISUAL": "   ", "EDITOR": "vim -f"}, "vim", []string{"-f"}, false},
		{"both empty", map[string]string{}, "", nil, true},
		{"both whitespace", map[string]string{"VISUAL": " \t ", "EDITOR": "  "}, "", nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			name, args, err := editorCommandFromEnv(mapLookup(tc.env))
			if tc.wantErr {
				if !errors.Is(err, errNoExternalEditor) {
					t.Fatalf("ожидалась errNoExternalEditor, получили %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("ошибка: %v", err)
			}
			if name != tc.wantName {
				t.Errorf("name = %q, want %q", name, tc.wantName)
			}
			if strings.Join(args, " ") != strings.Join(tc.wantArgs, " ") {
				t.Errorf("args = %v, want %v", args, tc.wantArgs)
			}
		})
	}
}

// TestExternalEditorHelperProcess — вспомогательный процесс-«редактор»:
// дописывает строку в переданный файл. Запускается из TestRunExternalEditorFakeEditor.
func TestExternalEditorHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}
	if len(os.Args) < 2 {
		t.Fatal("нет пути файла")
	}
	if os.Getenv("ARES_TEST_EDITOR_DELAY") != "" {
		// Окно для проверки, что во время работы редактора нет Read терминала.
		time.Sleep(500 * time.Millisecond)
	}
	path := os.Args[len(os.Args)-1]
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(data, []byte("\n# edited")...), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestRunExternalEditorFakeEditor(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Skipf("os.Executable: %v", err)
	}
	if strings.ContainsAny(exe, " \t") {
		t.Skip("путь тестового бинарника содержит пробел")
	}
	t.Setenv("GO_WANT_HELPER_PROCESS", "1")
	lookup := mapLookup(map[string]string{
		"VISUAL": exe + " -test.run=^TestExternalEditorHelperProcess$",
	})
	got, err := runExternalEditor("hello", lookup)
	if err != nil {
		t.Fatalf("runExternalEditor: %v", err)
	}
	if got != "hello\n# edited" {
		t.Fatalf("содержимое = %q", got)
	}
}

func TestRunExternalEditorErrors(t *testing.T) {
	if _, err := runExternalEditor("x", mapLookup(nil)); !errors.Is(err, errNoExternalEditor) {
		t.Fatalf("без редактора ожидалась errNoExternalEditor, получили %v", err)
	}
	lookup := mapLookup(map[string]string{"EDITOR": "ares-no-such-editor-xyz-123"})
	_, err := runExternalEditor("secret-content", lookup)
	if err == nil {
		t.Fatal("ожидалась ошибка запуска редактора")
	}
	if !strings.Contains(err.Error(), "ares-no-such-editor-xyz-123") {
		t.Errorf("ошибка без имени редактора: %v", err)
	}
	if strings.Contains(err.Error(), "secret-content") {
		t.Errorf("ошибка содержит текст сообщения: %v", err)
	}
}

func TestEnvLookupCaseInsensitive(t *testing.T) {
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "")
	lookup := envLookup(map[string]string{"editor": "code --wait"})
	name, args, err := editorCommandFromEnv(lookup)
	if err != nil {
		t.Fatalf("ошибка: %v", err)
	}
	if name != "code" || strings.Join(args, " ") != "--wait" {
		t.Fatalf("name=%q args=%v", name, args)
	}
	// Process env is the fallback when the map has no value.
	t.Setenv("EDITOR", "nano")
	name, _, err = editorCommandFromEnv(envLookup(map[string]string{}))
	if err != nil || name != "nano" {
		t.Fatalf("fallback: name=%q err=%v", name, err)
	}
}

// TestDefaultExternalEditorHookNoEditorKeepsTerminal: без $VISUAL/$EDITOR
// стандартный хук возвращает errNoExternalEditor, не трогая терминал (без
// Leave/alt-screen-off).
func TestDefaultExternalEditorHookNoEditorKeepsTerminal(t *testing.T) {
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "")
	root, _, ws, env := setupTUIEnv(t, "en")
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	hook := a.externalEditorFor()
	if _, err := hook("hello"); !errors.Is(err, errNoExternalEditor) {
		t.Fatalf("ожидалась errNoExternalEditor, получили %v", err)
	}
	mt, ok := a.term.(*memTerminal)
	if !ok {
		t.Fatalf("терминал: %T", a.term)
	}
	if mt.left || mt.entered {
		t.Errorf("терминал тронут: left=%v entered=%v", mt.left, mt.entered)
	}
	if strings.Contains(mt.out.String(), seqAltScreenOff) {
		t.Errorf("выведена последовательность выхода из alt-screen: %q", mt.out.String())
	}
}

func TestFullscreenExternalEditor(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	llmFake := &fakeLLM{reply: "x"}
	a := newTestFSApp(t, root, ws, env, llmFake)
	var gotInitial string
	calls := 0
	a.externalEditor = func(initial string) (string, error) {
		calls++
		gotInitial = initial
		return "world", nil
	}

	a.ed.SetText("hello")
	a.handleKey(ctrlGKey())
	if calls != 1 || gotInitial != "hello" {
		t.Fatalf("hook: calls=%d initial=%q", calls, gotInitial)
	}
	if a.ed.Text() != "world" {
		t.Errorf("текст редактора = %q", a.ed.Text())
	}
	if llmFake.calls != 0 {
		t.Errorf("LLM не должен вызываться: %d", llmFake.calls)
	}
	if a.status != i18n.T("en", "tui.editor.done") {
		t.Errorf("status = %q", a.status)
	}
}

func TestFullscreenExternalEditorMultilineAndSanitize(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	a.externalEditor = func(string) (string, error) { return "line1\nline2", nil }

	a.handleKey(ctrlGKey())
	if a.ed.Text() != "line1\nline2" {
		t.Errorf("многострочный текст = %q", a.ed.Text())
	}

	a.externalEditor = func(initial string) (string, error) {
		if initial != "line1\nline2" {
			t.Errorf("начальный текст = %q", initial)
		}
		return "a\x1b[2Jb", nil
	}
	a.handleKey(ctrlGKey())
	if a.ed.Text() != "ab" {
		t.Errorf("escape-последовательность не очищена: %q", a.ed.Text())
	}
}

func TestFullscreenExternalEditorEmptyEditor(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	var gotInitial string
	a.externalEditor = func(initial string) (string, error) {
		gotInitial = initial
		return "inserted", nil
	}
	if !a.ed.Empty() {
		t.Fatal("редактор должен быть пуст")
	}
	a.handleKey(ctrlGKey())
	if gotInitial != "" {
		t.Errorf("начальный текст = %q, want empty", gotInitial)
	}
	if a.ed.Text() != "inserted" {
		t.Errorf("текст = %q", a.ed.Text())
	}
}

func TestFullscreenExternalEditorErrors(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	a.ed.SetText("keep")
	a.externalEditor = func(string) (string, error) { return "", errNoExternalEditor }

	a.handleKey(ctrlGKey())
	if kind, text := lastBlockText(a); kind != blockError || text != i18n.T("en", "tui.editor.notConfigured") {
		t.Errorf("блок ошибки: %v %q", kind, text)
	}
	if a.ed.Text() != "keep" {
		t.Errorf("текст изменился: %q", a.ed.Text())
	}

	a.externalEditor = func(string) (string, error) { return "", errors.New("boom") }
	a.handleKey(ctrlGKey())
	if kind, text := lastBlockText(a); kind != blockError || text != i18n.T("en", "tui.editor.failed", "boom") {
		t.Errorf("блок ошибки: %v %q", kind, text)
	}
	if a.ed.Text() != "keep" {
		t.Errorf("текст изменился: %q", a.ed.Text())
	}

	// RU-локализация.
	a.tr = func(key string, args ...any) string { return i18n.T("ru", key, args...) }
	a.lang = "ru"
	a.externalEditor = func(string) (string, error) { return "", errNoExternalEditor }
	a.handleKey(ctrlGKey())
	if _, text := lastBlockText(a); text != i18n.T("ru", "tui.editor.notConfigured") {
		t.Errorf("RU no editor: %q", text)
	}
	a.externalEditor = func(string) (string, error) { return "", errors.New("boom") }
	a.handleKey(ctrlGKey())
	if _, text := lastBlockText(a); text != i18n.T("ru", "tui.editor.failed", "boom") {
		t.Errorf("RU failed: %q", text)
	}
}

// trackingInput — управляемый ввод терминала для теста: байты подаются из
// теста, считается число активных и всего выполненных Read.
type trackingInput struct {
	mu     sync.Mutex
	ch     chan byte
	active int
	reads  int
}

func newTrackingInput() *trackingInput {
	return &trackingInput{ch: make(chan byte, 16)}
}

func (r *trackingInput) push(b byte) { r.ch <- b }

func (r *trackingInput) close() { close(r.ch) }

func (r *trackingInput) Read(p []byte) (int, error) {
	r.mu.Lock()
	r.active++
	r.reads++
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		r.active--
		r.mu.Unlock()
	}()
	if len(p) == 0 {
		return 0, nil
	}
	b, ok := <-r.ch
	if !ok {
		return 0, io.EOF
	}
	p[0] = b
	n := 1
	for n < len(p) {
		select {
		case b, ok := <-r.ch:
			if !ok {
				return n, io.EOF
			}
			p[n] = b
			n++
		default:
			return n, nil
		}
	}
	return n, nil
}

func (r *trackingInput) activeReads() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.active
}

func (r *trackingInput) readCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.reads
}

// TestFullscreenExternalEditorNoReadWhileEditing: на время работы внешнего
// редактора (стандартный хук: Leave → runExternalEditor → Enter) на входе
// терминала нет висящего Read; после возврата следующая клавиша читается.
func TestFullscreenExternalEditorNoReadWhileEditing(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	exe, err := os.Executable()
	if err != nil {
		t.Skipf("os.Executable: %v", err)
	}
	if strings.ContainsAny(exe, " \t") {
		t.Skip("путь тестового бинарника содержит пробел")
	}
	t.Setenv("GO_WANT_HELPER_PROCESS", "1")
	t.Setenv("ARES_TEST_EDITOR_DELAY", "1")
	root, _, ws, env := setupTUIEnv(t, "en")
	env["VISUAL"] = exe + " -test.run=^TestExternalEditorHelperProcess$"
	r := newTrackingInput()
	defer r.close()
	tr := &memTerminal{in: r, w: 100, h: 30}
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

	r.push(0x07) // Ctrl+G
	waitOutput(t, tr, seqAltScreenOff, 3*time.Second)
	if got := r.activeReads(); got != 0 {
		t.Fatalf("во время редактора активных Read: %d", got)
	}
	reads := r.readCount()
	time.Sleep(60 * time.Millisecond)
	if got := r.activeReads(); got != 0 || r.readCount() != reads {
		t.Fatalf("во время редактора: active=%d reads=%d, ожидалось 0/%d", got, r.readCount(), reads)
	}
	waitOutput(t, tr, "# edited", 10*time.Second)

	r.push('x')
	waitOutput(t, tr, "# editedx", 5*time.Second)

	r.push(0x04) // Ctrl+D — выход
	select {
	case code := <-codeCh:
		if code != 0 {
			t.Fatalf("код выхода = %d, errOut=%s", code, errOut.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("приложение не завершилось")
	}
}

func TestFullscreenExternalEditorBusyAndDialog(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	calls := 0
	a.externalEditor = func(string) (string, error) {
		calls++
		return "changed", nil
	}
	a.ed.SetText("keep")

	a.running = true
	a.handleKey(ctrlGKey())
	if calls != 0 {
		t.Errorf("во время хода редактор не должен запускаться: calls=%d", calls)
	}
	if a.status != i18n.T("en", "tui.fs.busy") {
		t.Errorf("status = %q, want busy", a.status)
	}
	if a.ed.Text() != "keep" {
		t.Errorf("текст изменился: %q", a.ed.Text())
	}
	a.running = false

	a.openInfo("title", "info")
	a.handleKey(ctrlGKey())
	if calls != 0 {
		t.Errorf("при открытом диалоге редактор не должен запускаться: calls=%d", calls)
	}
	if a.dlg == nil {
		t.Error("диалог должен остаться открытым")
	}
	if a.ed.Text() != "keep" {
		t.Errorf("текст изменился: %q", a.ed.Text())
	}
}
