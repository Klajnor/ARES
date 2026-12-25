package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"ares/internal/term"
)

func fileLabels(s *Suggest) []string {
	out := make([]string, 0, len(s.Items()))
	for _, it := range s.Items() {
		out = append(out, it.Label)
	}
	return out
}

func writeWSFiles(t *testing.T, ws string) {
	t.Helper()
	files := map[string]string{
		"main.go":              "package main\n",
		"docs/readme.md":       "# readme\n",
		".git/config":          "[core]\n",
		"node_modules/x.js":    "1\n",
		"Node_Modules/keep.js": "1\n",
		"with space.txt":       "x\n",
	}
	for rel, content := range files {
		p := filepath.Join(ws, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestSuggestFilesTokens: @-токен определяется по курсору (начало, конец,
// середина, после пробела, многострочный текст); a@b и обычный текст — нет.
func TestSuggestFilesTokens(t *testing.T) {
	noArgs := func(string) []string { return nil }
	cands := []string{"main.go", "docs/readme.md", "with space.txt"}
	files := func() []string { return cands }
	s := NewSuggest()

	s.UpdateAt("@", 1, noArgs, files)
	if !s.Visible() || s.Mode() != suggestFiles {
		t.Fatalf("«@» должен открывать попап файлов: mode=%d visible=%v", s.Mode(), s.Visible())
	}
	if got := strings.Join(fileLabels(s), ","); got != "main.go,docs/readme.md" {
		t.Errorf("пустой запрос: %q (пути с пробелами и порядок провайдера)", got)
	}

	// Курсор в начале «@foo» — токена перед курсором нет.
	s.UpdateAt("@foo", 0, noArgs, files)
	if s.Visible() {
		t.Errorf("курсор в начале @foo не должен открывать попап: %+v", s.Items())
	}
	// Курсор сразу после «@» посреди токена — запрос пуст.
	s.UpdateAt("@foo", 1, noArgs, files)
	if !s.Visible() || strings.Join(fileLabels(s), ",") != "main.go,docs/readme.md" {
		t.Errorf("курсор после @: %+v", s.Items())
	}
	// Курсор после пробела / в середине текста.
	s.UpdateAt("look @ma here", 8, noArgs, files)
	if !s.Visible() || len(s.Items()) != 1 || s.Items()[0].Label != "main.go" {
		t.Fatalf("«look @ma| here»: %+v", s.Items())
	}
	if got, _ := s.Accept(); got != "look @main.go  here" {
		t.Errorf("Apply = %q", got)
	}
	// Многострочный текст: токен на второй строке.
	s.UpdateAt("line1\nlook @do", len([]rune("line1\nlook @do")), noArgs, files)
	if !s.Visible() || len(s.Items()) != 1 || s.Items()[0].Label != "docs/readme.md" {
		t.Fatalf("вторая строка: %+v", s.Items())
	}
	if got, _ := s.Accept(); got != "line1\nlook @docs/readme.md " {
		t.Errorf("Apply = %q", got)
	}
	// Токен с «@» в середине строки, за ним текст на следующей строке.
	text := "line1 @\nline2"
	s.UpdateAt(text, len([]rune("line1 @")), noArgs, files)
	if !s.Visible() || len(s.Items()) != 2 {
		t.Fatalf("«line1 @|\\nline2»: %+v", s.Items())
	}
	if got, _ := s.Accept(); got != "line1 @main.go \nline2" {
		t.Errorf("Apply = %q", got)
	}
	// Курсор вне диапазона — прижимается к концу.
	s.UpdateAt("@ma", 99, noArgs, files)
	if !s.Visible() || len(s.Items()) != 1 {
		t.Errorf("курсор за концом: %+v", s.Items())
	}
	// Email-подобные токены и обычный текст не открывают попап.
	for _, tc := range []struct {
		text   string
		cursor int
	}{
		{"user@host", 9},
		{"a@b", 3},
		{"plain text", 10},
		{"", 0},
	} {
		s.UpdateAt(tc.text, tc.cursor, noArgs, files)
		if s.Visible() {
			t.Errorf("%q не должен открывать попап: %+v", tc.text, s.Items())
		}
	}
	// Без провайдера файлов — попап не открывается.
	s.UpdateAt("@ma", 3, noArgs, nil)
	if s.Visible() {
		t.Errorf("nil-провайдер не должен открывать попап: %+v", s.Items())
	}
	// Нет совпадений — попап не виден.
	s.UpdateAt("@zzz", 4, noArgs, files)
	if s.Visible() || s.Mode() != suggestNone {
		t.Errorf("нет совпадений: mode=%d items=%+v", s.Mode(), s.Items())
	}
}

// TestSuggestFilesControlRunes: кандидаты с управляющими (ESC, C0, C1) или
// пробельными символами в пути в попап не попадают.
func TestSuggestFilesControlRunes(t *testing.T) {
	noArgs := func(string) []string { return nil }
	bad := []string{"bad\x1b[2J.txt", "bell\x07.txt", "c1\u0085x.txt", "tab\there.txt", "sp ace.txt"}
	s := NewSuggest()
	s.UpdateAt("@", 1, noArgs, func() []string { return bad })
	if s.Visible() {
		t.Errorf("управляющие/пробельные пути не должны попадать в попап: %+v", s.Items())
	}
	mixed := append([]string{"good.go"}, bad...)
	s.UpdateAt("@", 1, noArgs, func() []string { return mixed })
	if !s.Visible() || len(s.Items()) != 1 || s.Items()[0].Label != "good.go" {
		t.Errorf("должен остаться только good.go: %+v", s.Items())
	}
}

// TestSuggestFilesFilter: префикс важнее подпоследовательности, регистр не
// важен, короткие пути раньше, середины токена заменяются целиком.
func TestSuggestFilesFilter(t *testing.T) {
	noArgs := func(string) []string { return nil }
	cands := []string{"cmd/main_test.go", "Makefile", "main.go", "docs/readme.md", "a b.txt"}
	files := func() []string { return cands }
	s := NewSuggest()

	s.UpdateAt("@MA", 3, noArgs, files)
	got := strings.Join(fileLabels(s), ",")
	want := "main.go,Makefile,cmd/main_test.go"
	if got != want {
		t.Errorf("фильтр «MA» = %q, want %q", got, want)
	}

	// Курсор в середине токена: заменяется весь токен целиком.
	s.UpdateAt("look @mainX here", len([]rune("look @ma")), noArgs, files)
	if !s.Visible() || s.Items()[0].Label != "main.go" {
		t.Fatalf("середина токена: %+v", s.Items())
	}
	if got, _ := s.Accept(); got != "look @main.go  here" {
		t.Errorf("Apply в середине токена = %q", got)
	}

	// Лимит показываемых кандидатов.
	many := make([]string, 0, suggestFilesLimit+20)
	for i := 0; i < suggestFilesLimit+20; i++ {
		many = append(many, fmt.Sprintf("file%03d.txt", i))
	}
	s.UpdateAt("@", 1, noArgs, func() []string { return many })
	if len(s.Items()) != suggestFilesLimit {
		t.Errorf("лимит кандидатов = %d, want %d", len(s.Items()), suggestFilesLimit)
	}
}

// TestSuggestFilesSlashPriority: текст, начинающийся с «/», без переноса строки
// обрабатывается как команда/аргумент; с переносом — как файловый токен.
func TestSuggestFilesSlashPriority(t *testing.T) {
	files := func() []string { return []string{"main.go"} }
	argFn := func(cmd string) []string {
		if cmd == "sessions" {
			return []string{"s-1"}
		}
		return nil
	}
	s := NewSuggest()
	s.UpdateAt("/hel", 4, argFn, files)
	if !s.Visible() || s.Mode() != suggestCommands {
		t.Fatalf("«/hel» должен оставаться командой: mode=%d", s.Mode())
	}
	s.UpdateAt("/sessions ", 5, argFn, files)
	if !s.Visible() || s.Mode() != suggestArgs {
		t.Fatalf("«/use » должен оставаться аргументом: mode=%d", s.Mode())
	}
	// «/use @ma» — аргумент команды, не файл.
	s.UpdateAt("/sessions @ma", 8, argFn, files)
	if s.Mode() == suggestFiles {
		t.Errorf("«/use @ma» не должен открывать файловый попап")
	}
	// Перенос строки снимает приоритет команды.
	text := "/help\n@ma"
	s.UpdateAt(text, len([]rune(text)), argFn, files)
	if !s.Visible() || s.Mode() != suggestFiles {
		t.Fatalf("многострочный «/help\\n@ma»: mode=%d items=%+v", s.Mode(), s.Items())
	}
	if got, _ := s.Accept(); got != "/help\n@main.go " {
		t.Errorf("Apply = %q", got)
	}
}

// TestFileCandidates: относительные пути с «/» из первого корня, пропуск
// .git/node_modules/пробельных путей, кэш по ключу/TTL, несколько корней.
func TestFileCandidates(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	writeWSFiles(t, ws)
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})

	got := a.fileCandidates()
	if strings.Join(got, ",") != "docs/readme.md,main.go" {
		t.Fatalf("fileCandidates = %q", got)
	}

	// Кэш: новый файл не виден до истечения TTL.
	if err := os.WriteFile(filepath.Join(ws, "new.txt"), []byte("n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := a.fileCandidates(); strings.Join(got, ",") != "docs/readme.md,main.go" {
		t.Errorf("кэш должен отдавать прежний список: %q", got)
	}
	a.filesAt = time.Now().Add(-fileCandidateTTL - time.Second)
	if got := a.fileCandidates(); !strings.Contains(strings.Join(got, ","), "new.txt") {
		t.Errorf("после TTL список должен пересчитаться: %q", got)
	}

	// Без текущей сессии и без явного workspace — runtime workspace.
	ws2 := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws2, "other.txt"), []byte("o"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.rt.Tctx.WorkspaceExplicit = false
	a.rt.Workspace = ws2
	if got := a.fileCandidates(); strings.Join(got, ",") != "other.txt" {
		t.Errorf("fallback runtime workspace: %q", got)
	}

	// Несколько корней: явный workspace первым (относительные пути), плюс
	// effective workspaces сессии (абсолютные пути с «/»); дубли убраны.
	sess, err := a.rt.Storage.CreateSession("refs", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.rt.Storage.SetSessionWorkspaces(sess.ID, []string{ws2, ws}); err != nil {
		t.Fatal(err)
	}
	a.current = &sess
	a.rt.Tctx.WorkspaceExplicit = true
	a.rt.Workspace = ws
	got = a.fileCandidates()
	wantAbs := filepath.ToSlash(filepath.Join(ws2, "other.txt"))
	set := map[string]bool{}
	for _, c := range got {
		set[c] = true
	}
	for _, want := range []string{"docs/readme.md", "main.go", "new.txt", wantAbs} {
		if !set[want] {
			t.Errorf("нет кандидата %q в %q", want, got)
		}
	}
	if len(got) != 4 {
		t.Errorf("кандидатов = %d, want 4: %q", len(got), got)
	}
	for _, c := range got {
		if strings.Contains(c, ".git") || strings.Contains(strings.ToLower(c), "node_modules") || strings.Contains(c, " ") {
			t.Errorf("запрещённый кандидат %q", c)
		}
	}

	// Файлы с управляющими символами в имени (Unix) не попадают в кандидатов.
	if runtime.GOOS != "windows" {
		if err := os.WriteFile(filepath.Join(ws, "bad\x1b[2J.txt"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		a.filesAt = time.Now().Add(-fileCandidateTTL - time.Second)
		after := a.fileCandidates()
		if len(after) != 4 {
			t.Errorf("файл с управляющими символами не должен попадать в кандидаты: %q", after)
		}
		for _, c := range after {
			if hasSpaceOrControlRune(c) {
				t.Errorf("в кандидатах управляющий/пробельный путь %q", c)
			}
		}
	}
}

// TestApplySuggestSanitizesControlRunes: даже если в Apply попал путь с
// управляющими символами, в редактор он не попадает как есть.
func TestApplySuggestSanitizesControlRunes(t *testing.T) {
	th := NewTheme("mono", nil)
	a := &fsApp{th: th, sg: NewSuggest()}
	a.ed = NewEditor(th)
	a.sg.mode = suggestFiles
	a.sg.items = []SuggestItem{{Apply: "see @bad\x1b[2Jname.go ", Label: "badname.go"}}
	a.applySuggest()
	if got := a.ed.Text(); got != "see @badname.go " {
		t.Errorf("applySuggest: текст = %q, want %q", got, "see @badname.go ")
	}
	if strings.ContainsAny(a.ed.Text(), "\x1b") {
		t.Errorf("в редакторе остался управляющий символ: %q", a.ed.Text())
	}
}

// TestEditorCursorOffset: CursorOffset считает руны включая «\n» между строками.
func TestEditorCursorOffset(t *testing.T) {
	ed := NewEditor(nil)
	text := "привет\nemoji 😀 x"
	ed.SetText(text)
	wantEnd := len([]rune(text))
	if got := ed.CursorOffset(); got != wantEnd {
		t.Errorf("в конце: %d, want %d", got, wantEnd)
	}
	ed.MoveUp()
	if got, want := ed.CursorOffset(), len([]rune("привет")); got != want {
		t.Errorf("после MoveUp: %d, want %d", got, want)
	}
	ed.Home()
	if got := ed.CursorOffset(); got != 0 {
		t.Errorf("после Home: %d, want 0", got)
	}
	ed.MoveDown()
	if got, want := ed.CursorOffset(), len([]rune("привет\n")); got != want {
		t.Errorf("после MoveDown: %d, want %d", got, want)
	}
	ed.End()
	if got := ed.CursorOffset(); got != wantEnd {
		t.Errorf("после End: %d, want %d", got, wantEnd)
	}
	ed.MoveLeft()
	ed.MoveLeft()
	if got := ed.CursorOffset(); got != wantEnd-2 {
		t.Errorf("после MoveLeft x2: %d, want %d", got, wantEnd-2)
	}
}

// TestFullscreenFileRefs: попап @-ссылок в полноэкранном приложении — фильтр,
// Enter/Tab вставляют путь без отправки хода, Esc закрывает, Up/Down двигают
// выбор, токен в середине текста заменяется, email-токен попап не открывает.
func TestFullscreenFileRefs(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	writeWSFiles(t, ws)
	llmFake := &fakeLLM{reply: "x"}
	a := newTestFSApp(t, root, ws, env, llmFake)

	key := func(k term.Key) { a.handleKey(k) }
	typ := func(s string) {
		for _, r := range s {
			key(term.Key{Kind: term.KeyRune, Rune: r})
		}
	}

	// Ввод «see @» открывает попап только с ожидаемыми файлами.
	a.ed.Clear()
	typ("see @")
	if !a.sg.Visible() || a.sg.Mode() != suggestFiles {
		t.Fatalf("«see @»: visible=%v mode=%d", a.sg.Visible(), a.sg.Mode())
	}
	for _, it := range a.sg.Items() {
		if strings.Contains(it.Label, ".git") || strings.Contains(it.Label, "node_modules") || strings.Contains(it.Label, " ") {
			t.Errorf("недопустимый кандидат %q", it.Label)
		}
	}
	if len(a.sg.Items()) != 2 {
		t.Errorf("кандидатов = %d: %+v", len(a.sg.Items()), a.sg.Items())
	}

	// Уточнение запроса и Enter — подстановка пути, ход не отправляется.
	typ("ma")
	if len(a.sg.Items()) != 1 || a.sg.Items()[0].Label != "main.go" {
		t.Fatalf("«see @ma»: %+v", a.sg.Items())
	}
	key(term.Key{Kind: term.KeyEnter})
	if a.ed.Text() != "see @main.go " {
		t.Errorf("после Enter текст = %q", a.ed.Text())
	}
	if a.sg.Visible() || a.running || len(a.blocks) != 0 || llmFake.calls != 0 {
		t.Errorf("Enter по попапу не должен отправлять ход: visible=%v running=%v blocks=%d calls=%d",
			a.sg.Visible(), a.running, len(a.blocks), llmFake.calls)
	}

	// Tab подставляет путь.
	a.ed.Clear()
	typ("@do")
	if !a.sg.Visible() || len(a.sg.Items()) != 1 {
		t.Fatalf("«@do»: %+v", a.sg.Items())
	}
	key(term.Key{Kind: term.KeyTab})
	if a.ed.Text() != "@docs/readme.md " {
		t.Errorf("после Tab текст = %q", a.ed.Text())
	}

	// Esc закрывает попап и сохраняет текст.
	a.ed.Clear()
	a.ed.SetText("@ma")
	a.updateSuggest()
	if !a.sg.Visible() {
		t.Fatal("«@ma» должен открывать попап")
	}
	key(term.Key{Kind: term.KeyEsc})
	if a.sg.Visible() || a.ed.Text() != "@ma" {
		t.Errorf("после Esc: visible=%v text=%q", a.sg.Visible(), a.ed.Text())
	}

	// Up/Down двигают выбор по кругу, Enter применяет выбранный.
	a.ed.Clear()
	a.ed.SetText("@")
	a.updateSuggest()
	if len(a.sg.Items()) != 2 {
		t.Fatalf("«@»: %+v", a.sg.Items())
	}
	key(term.Key{Kind: term.KeyDown})
	if a.sg.SelectedIndex() != 1 {
		t.Errorf("после Down выбран %d", a.sg.SelectedIndex())
	}
	sel := a.sg.Items()[1].Label
	key(term.Key{Kind: term.KeyUp})
	if a.sg.SelectedIndex() != 0 {
		t.Errorf("после Up выбран %d", a.sg.SelectedIndex())
	}
	key(term.Key{Kind: term.KeyDown})
	key(term.Key{Kind: term.KeyEnter})
	if a.ed.Text() != "@"+sel+" " {
		t.Errorf("выбранный пункт %q: текст = %q", sel, a.ed.Text())
	}

	// Токен в середине текста заменяется, остальное сохраняется.
	a.ed.Clear()
	a.ed.SetText("see @do")
	a.updateSuggest()
	key(term.Key{Kind: term.KeyTab})
	if a.ed.Text() != "see @docs/readme.md " {
		t.Errorf("середина текста: %q", a.ed.Text())
	}

	// Вторая строка многострочного ввода: токен на ней тоже открывает попап.
	a.ed.Clear()
	a.ed.SetText("first line\nsee @ma")
	a.updateSuggest()
	if !a.sg.Visible() || len(a.sg.Items()) != 1 || a.sg.Items()[0].Label != "main.go" {
		t.Fatalf("вторая строка: %+v", a.sg.Items())
	}
	key(term.Key{Kind: term.KeyEnter})
	if a.ed.Text() != "first line\nsee @main.go " {
		t.Errorf("вторая строка после Enter: %q", a.ed.Text())
	}
	a.ed.Clear()
	a.ed.SetText("first line\nsee @do")
	a.updateSuggest()
	key(term.Key{Kind: term.KeyTab})
	if a.ed.Text() != "first line\nsee @docs/readme.md " {
		t.Errorf("вторая строка после Tab: %q", a.ed.Text())
	}

	// Email-подобный токен попап не открывает.
	a.ed.Clear()
	typ("user@host")
	if a.sg.Visible() {
		t.Errorf("«user@host» не должен открывать попап: %+v", a.sg.Items())
	}
	if llmFake.calls != 0 || len(a.blocks) != 0 {
		t.Errorf("ход не должен отправляться: calls=%d blocks=%d", llmFake.calls, len(a.blocks))
	}
}
