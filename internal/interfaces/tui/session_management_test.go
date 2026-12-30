package tui

import (
	"bytes"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"ares/internal/agent"
	"ares/internal/i18n"
	"ares/internal/storage"
	"ares/internal/term"
)

// TestFullscreenSessionManagement: /session — меню управления (сведения,
// переименование, проект, workspaces, закрыть) и подкоманды project/workspace.
func TestFullscreenSessionManagement(t *testing.T) {
	a, _ := newMenuApp(t)
	store := a.rt.Storage
	projectDir := t.TempDir()
	if _, err := store.AddProject(storage.Project{Name: "demo", Description: "demo project", Paths: []string{projectDir}}); err != nil {
		t.Fatal(err)
	}
	s, err := store.CreateSession("Original", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &s
	a.autoTitle = true

	// Меню действий /session.
	a.runCommand(Command{Name: "session"})
	d := openSelectDialog(t, a)
	if d.Title() != "Session management" {
		t.Errorf("заголовок меню /session = %q", d.Title())
	}
	wantLabels := []string{"Details", "Rename…", "Projects…", "Add workspace…", "Remove workspace…", "Link tracker task…", "Clone", "Fork…", "Compact", "Export", "Copy last answer", "Revert file edits…", "Close"}
	if len(d.items) != len(wantLabels) {
		t.Fatalf("пунктов = %d, want %d", len(d.items), len(wantLabels))
	}
	for i, want := range wantLabels {
		if d.items[i].Label != want {
			t.Errorf("items[%d] = %q, want %q", i, d.items[i].Label, want)
		}
	}
	// Details.
	pickValue(t, a, "details")
	info, ok := a.dlg.(*infoDialog)
	if !ok {
		t.Fatalf("ожидался info-диалог, получено %T", a.dlg)
	}
	for _, want := range []string{"id: " + s.ID, "title: Original", "role: orchestrator_smart", "messages: 0"} {
		if !strings.Contains(info.content, want) {
			t.Errorf("сведения без %q:\n%s", want, info.content)
		}
	}
	a.handleKey(kKind(term.KeyEsc))
	if a.dlg != nil {
		t.Fatalf("Esc не закрыл сведения: %T", a.dlg)
	}

	// Rename из меню /session.
	a.runCommand(Command{Name: "session"})
	pickValue(t, a, "rename")
	in := openInputDialog(t, a)
	if in.Value() != "Original" {
		t.Errorf("input предзаполнен %q", in.Value())
	}
	a.handleKey(kKind(term.KeyCtrlU))
	typeKeys(in, "Renamed via session")
	a.handleKey(kKind(term.KeyEnter))
	if a.current == nil || a.current.Title != "Renamed via session" || a.autoTitle {
		t.Errorf("после rename: %+v autoTitle=%v", a.current, a.autoTitle)
	}
	if stored, _ := store.GetSession(s.ID); stored == nil || stored.Title != "Renamed via session" {
		t.Errorf("сессия не переименована: %+v", stored)
	}
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Session renamed: Renamed via session" {
		t.Errorf("блок = %v %q", kind, text)
	}

	// Projects… → переключаемый список проектов.
	a.runCommand(Command{Name: "session"})
	pickValue(t, a, "project")
	if d := openSelectDialog(t, a); d.Title() != "Session projects" {
		t.Errorf("заголовок пикера проектов = %q", d.Title())
	}
	pickValue(t, a, "toggle:demo")
	if a.current == nil || a.current.Project != "demo" {
		t.Errorf("проект не привязан: %+v", a.current)
	}
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Session projects: demo" {
		t.Errorf("блок проекта = %v %q", kind, text)
	}
	// Пикер переоткрыт; закрываем и отвязываем через Detach all.
	a.handleKey(kKind(term.KeyEsc))
	a.runCommand(Command{Name: "session"})
	pickValue(t, a, "project")
	pickValue(t, a, "detach_all")
	if a.current == nil || a.current.Project != "" || len(a.current.Projects) != 0 {
		t.Errorf("проект не отвязан: %+v", a.current)
	}
	if kind, text := lastBlockText(a); kind != blockPlain || text != "All session projects detached" {
		t.Errorf("блок отвязки = %v %q", kind, text)
	}
	a.handleKey(kKind(term.KeyEsc))

	// Add workspace… (каталог существует) — файловый браузер.
	wsDir := t.TempDir()
	a.runCommand(Command{Name: "session"})
	pickValue(t, a, "add_ws")
	if d := openSelectDialog(t, a); d.Title() != "Add workspace" {
		t.Fatalf("add_ws picker title = %q", d.Title())
	}
	pickFolderManual(t, a, wsDir)
	if a.current == nil || len(a.current.Workspaces) != 1 || !strings.EqualFold(filepath.Clean(a.current.Workspaces[0]), filepath.Clean(wsDir)) {
		t.Fatalf("workspace не добавлен: %+v", a.current)
	}
	if kind, text := lastBlockText(a); kind != blockPlain || !strings.HasPrefix(text, "Workspace added: ") {
		t.Errorf("блок добавления = %v %q", kind, text)
	}
	attached := a.current.Workspaces[0]
	// Remove workspace… → выбор из явных workspaces.
	a.runCommand(Command{Name: "session"})
	pickValue(t, a, "rm_ws")
	pickValue(t, a, attached)
	if a.current == nil || len(a.current.Workspaces) != 0 {
		t.Errorf("workspace не удалён: %+v", a.current)
	}
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Workspace removed: "+attached {
		t.Errorf("блок удаления = %v %q", kind, text)
	}
	// Remove workspace… без явных workspaces — сообщение, не диалог.
	a.runCommand(Command{Name: "session"})
	pickValue(t, a, "rm_ws")
	if a.dlg != nil {
		t.Errorf("при пустых workspaces открылся диалог: %T", a.dlg)
	}
	if kind, text := lastBlockText(a); kind != blockPlain || text != "no explicit session workspaces" {
		t.Errorf("блок = %v %q", kind, text)
	}
	// Close — без изменений.
	before := len(a.blocks)
	a.runCommand(Command{Name: "session"})
	pickValue(t, a, "close")
	if a.dlg != nil || len(a.blocks) != before {
		t.Errorf("Close: dlg=%T blocks=%d→%d", a.dlg, before, len(a.blocks))
	}

	// Подкоманды /session project и /session workspace.
	a.runCommand(Command{Name: "session", Arg: "project demo"})
	if a.current == nil || a.current.Project != "demo" {
		t.Errorf("project subcommand: %+v", a.current)
	}
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Session projects: demo" {
		t.Errorf("блок project = %v %q", kind, text)
	}
	a.runCommand(Command{Name: "session", Arg: "project none"})
	if a.current == nil || a.current.Project != "" {
		t.Errorf("project none: %+v", a.current)
	}
	if kind, text := lastBlockText(a); kind != blockPlain || text != "All session projects detached" {
		t.Errorf("блок project none = %v %q", kind, text)
	}
	a.runCommand(Command{Name: "session", Arg: "project"})
	if d, ok := a.dlg.(*selectDialog); !ok || d.Title() != "Session projects" {
		t.Errorf("project без имени: ожидался пикер, получено %T", a.dlg)
	}
	a.handleKey(kKind(term.KeyEsc))
	a.runCommand(Command{Name: "session", Arg: "workspace add " + wsDir})
	if a.current == nil || len(a.current.Workspaces) != 1 {
		t.Errorf("workspace add: %+v", a.current)
	}
	a.runCommand(Command{Name: "session", Arg: "workspace rm " + wsDir})
	if a.current == nil || len(a.current.Workspaces) != 0 {
		t.Errorf("workspace rm: %+v", a.current)
	}
	a.runCommand(Command{Name: "session", Arg: "workspace rm " + wsDir})
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "Workspace not attached: ") {
		t.Errorf("workspace rm повторно: %v %q", kind, text)
	}
	for _, arg := range []string{"workspace", "workspace add", "workspace rm", "bogus"} {
		a.runCommand(Command{Name: "session", Arg: arg})
		if kind, text := lastBlockText(a); kind != blockError || text != i18n.T("en", "tui.session.usage") {
			t.Errorf("/session %s: %v %q", arg, kind, text)
		}
	}

	// Без активной сессии.
	a.current = nil
	for _, cmd := range []Command{{Name: "session"}, {Name: "session", Arg: "project demo"}} {
		a.runCommand(cmd)
		if kind, text := lastBlockText(a); kind != blockError || text != "No active session" {
			t.Errorf("%+v без сессии: %v %q", cmd, kind, text)
		}
		if a.dlg != nil {
			t.Errorf("%+v без сессии открыл диалог: %T", cmd, a.dlg)
		}
	}
}

// TestLineModeSessionManagement: line-режим /session (сведения + usage) и
// подкоманды project/workspace.
func TestLineModeSessionManagement(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	if _, err := store.AddProject(storage.Project{Name: "demo", Paths: []string{ws}}); err != nil {
		t.Fatal(err)
	}
	wsDir := t.TempDir()
	input := strings.Join([]string{
		"/session",
		"/session project demo",
		"/session project none",
		"/session project",
		"/session workspace add " + wsDir,
		"/session workspace rm " + wsDir,
		"/session workspace rm " + wsDir,
		"/session workspace add",
		"/session workspace rm",
		"/session bogus",
		"/quit",
	}, "\n") + "\n"
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader(input), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, err=%s", code, errOut.String())
	}
	sessions, _ := store.ListSessions()
	if len(sessions) != 1 {
		t.Fatalf("sessions = %+v", sessions)
	}
	sid := sessions[0].ID
	text := out.String()
	usage := i18n.T("en", "tui.session.usage")
	for _, want := range []string{
		"id: " + sid,
		"title: New session",
		usage,
		"Session projects: demo",
		"All session projects detached",
		"Effective projects (",
		"Workspace added: " + wsDir,
		"Workspace removed: " + wsDir,
		"Workspace not attached: " + wsDir,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("вывод line-режима без %q:\n%s", want, text)
		}
	}
	usageErr := "Error: " + usage
	if got := strings.Count(text, usageErr); got != 3 {
		t.Errorf("ошибок usage /session = %d, want 3 (workspace add, workspace rm, bogus):\n%s", got, text)
	}
	if strings.Contains(text, "usage: /workspace") {
		t.Errorf("/session workspace без <dir> не должен печатать usage /workspace:\n%s", text)
	}
	stored, _ := store.GetSession(sid)
	if stored == nil || stored.Project != "" {
		t.Errorf("проект после /session project none = %+v", stored)
	}
	for _, w := range stored.Workspaces {
		if strings.EqualFold(filepath.Clean(w), filepath.Clean(wsDir)) {
			t.Errorf("workspace не удалён: %v", stored.Workspaces)
		}
	}
}

// TestLineModeSessionsSwitch: line-режим /sessions <id> переключает только на
// сессию основной роли; /sessions без аргумента и с фильтром работают как список.
func TestLineModeSessionsSwitch(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	prim, err := store.CreateSession("Prim", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	work, err := store.CreateSession("Work", "worker", "")
	if err != nil {
		t.Fatal(err)
	}
	input := strings.Join([]string{
		"/sessions " + prim.ID,
		"/sessions " + work.ID,
		"/sessions",
		"/sessions --project nomatch",
		"/sessions --bogus x",
		"/quit",
	}, "\n") + "\n"
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader(input), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, err=%s", code, errOut.String())
	}
	text := out.String()
	for _, want := range []string{
		"Using session " + prim.ID + " — Prim",
		"not found or not a orchestrator_smart session",
		"Sessions (3):",
		"No sessions match the filter.",
		"unknown argument",
		"usage: /sessions",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("вывод line-режима без %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "Using session "+work.ID) {
		t.Errorf("переключение на сессию не основной роли:\n%s", text)
	}
}

// TestFullscreenSessionsEmptyArgOpensPicker: `/sessions ` с пустым аргументом не
// показывает попап подсказок — Enter открывает пикер; префикс показывает
// кандидата, точный id скрывает попап и Enter переключает сессию.
func TestFullscreenSessionsEmptyArgOpensPicker(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	other, err := store.CreateSession("Other", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 140, 40, &fakeLLM{reply: "x"})
	// Пробел после команды + Enter: подсказок нет, открывается пикер.
	feed(t, pw, "/sessions \r")
	waitOutput(t, tr, "╭─ Sessions", 3*time.Second)
	waitOutput(t, tr, other.ID, 3*time.Second)
	waitOutput(t, tr, "Other", 3*time.Second)
	feedEsc(t, pw)
	// Префикс аргумента показывает подсказку с названием (только в новом выводе).
	mark := len(tr.out.String())
	feed(t, pw, "/sessions Oth")
	waitUntil(t, "подсказка /sessions по префиксу", 3*time.Second, func() bool {
		out := tr.out.String()
		return len(out) > mark && strings.Contains(out[mark:], other.ID+" — Other")
	})
	feed(t, pw, "\x15") // Ctrl+U
	// Полный id: попап скрыт, Enter сразу переключает (без пикера).
	feed(t, pw, "/sessions "+other.ID)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Using session "+other.ID, 3*time.Second)
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
}

// TestSessionsMultiWordArgIsFilter: многословный аргумент без «--» — не id
// сессии, а аргументы фильтра (usage-ошибка разбора, не sessionNotFound).
func TestSessionsMultiWordArgIsFilter(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	// Fullscreen.
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	s, err := a.rt.Storage.CreateSession("keep", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &s
	a.runCommand(Command{Name: "sessions", Arg: "foo bar"})
	kind, text := lastBlockText(a)
	if kind != blockError || !strings.Contains(text, "unknown argument") || strings.Contains(text, "not found") {
		t.Errorf("fullscreen /sessions foo bar: %v %q", kind, text)
	}
	if a.dlg != nil {
		t.Errorf("fullscreen /sessions foo bar открыл диалог: %T", a.dlg)
	}
	// Line.
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader("/sessions foo bar\n/quit\n"), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, err=%s", code, errOut.String())
	}
	lineOut := out.String()
	if !strings.Contains(lineOut, "unknown argument") {
		t.Errorf("line /sessions foo bar без ошибки разбора:\n%s", lineOut)
	}
	if strings.Contains(lineOut, "not found") {
		t.Errorf("line /sessions foo bar принят за id сессии:\n%s", lineOut)
	}
}

// sortedMovedNames возвращает имена перенесённых команд в стабильном порядке.
func sortedMovedNames() []string {
	names := make([]string, 0, len(movedCommands))
	for name := range movedCommands {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// TestRemovedCommandsReservedTemplateNames: шаблоны с именами всех перенесённых
// команд (включая use/resume) не загружаются и не перекрывают подсказку moved.
func TestRemovedCommandsReservedTemplateNames(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	promptsDir := filepath.Join(env["ARES_HOME"], "prompts")
	if err := os.MkdirAll(promptsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	names := sortedMovedNames()
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(promptsDir, name+".md"), []byte("BODY_"+name+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(promptsDir, "ok.md"), []byte("OK_TEMPLATE_BODY\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// loadTemplates отфильтровывает перенесённые имена, остальные шаблоны остаются.
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	loaded := map[string]bool{}
	for _, tpl := range loadTemplates(a.rt) {
		loaded[tpl.Name] = true
	}
	for _, name := range names {
		if loaded[name] {
			t.Errorf("шаблон %q не зарезервирован: %v", name, loaded)
		}
	}
	if !loaded["ok"] {
		t.Errorf("обычный шаблон потерян: %v", loaded)
	}
	// Line: каждая перенесённая команда печатает подсказку, а не тело шаблона.
	var input strings.Builder
	for _, name := range names {
		input.WriteString("/" + name + "\n")
	}
	input.WriteString("/quit\n")
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader(input.String()), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, err=%s", code, errOut.String())
	}
	text := out.String()
	for _, name := range names {
		want := i18n.T("en", "tui.cmdMoved", name, movedCommands[name])
		if got := strings.Count(text, want); got != 1 {
			t.Errorf("подсказка для /%s (%q) встречается %d раз, want 1:\n%s", name, want, got, text)
		}
		if strings.Contains(text, "BODY_"+name) {
			t.Errorf("шаблон %q перекрыл подсказку:\n%s", name, text)
		}
	}
}

// TestRemovedCommandsMovedHints: все 16 перенесённых имён (14 + use/resume) в
// обоих режимах дают локализованную подсказку с новым использованием и ничего
// не выполняют; EN и RU.
func TestRemovedCommandsMovedHints(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	names := sortedMovedNames()
	if len(names) != 16 {
		t.Fatalf("перенесённых команд = %d, want 16: %v", len(names), names)
	}
	var input strings.Builder
	for _, name := range names {
		input.WriteString("/" + name + " arg\n")
	}
	input.WriteString("/quit\n")
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader(input.String()), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, err=%s", code, errOut.String())
	}
	text := out.String()
	for _, name := range names {
		want := i18n.T("en", "tui.cmdMoved", name, movedCommands[name])
		if !strings.Contains(text, want) {
			t.Errorf("line /%s без подсказки %q:\n%s", name, want, text)
		}
	}
	if strings.Contains(text, "Unknown command") || strings.Contains(text, "Using session") {
		t.Errorf("удалённые команды не должны выполняться/считаться неизвестными:\n%s", text)
	}

	// Fullscreen: ошибка-блок с подсказкой, текущая сессия не меняется.
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	cur, err := a.rt.Storage.CreateSession("current", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &cur
	for _, name := range names {
		a.runCommand(Command{Name: name, Arg: "arg"})
		want := i18n.T("en", "tui.cmdMoved", name, movedCommands[name])
		if kind, text := lastBlockText(a); kind != blockError || text != want {
			t.Errorf("fullscreen /%s: %v %q, want %q", name, kind, text, want)
		}
	}
	if a.current == nil || a.current.ID != cur.ID {
		t.Errorf("удалённая команда переключила сессию: %+v", a.current)
	}

	// RU-локализация в line-режиме (use + login для примера).
	t.Setenv("ARES_LANG", "ru")
	rootRu, _, wsRu, envRu := setupTUIEnv(t, "ru")
	var outRu, errRu bytes.Buffer
	code = Run(Options{
		RootDir: rootRu, Workspace: wsRu, In: strings.NewReader("/use x\n/login\n/quit\n"), Out: &outRu, Err: &errRu, Env: envRu,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, err=%s", code, errRu.String())
	}
	for _, name := range []string{"use", "login"} {
		want := i18n.T("ru", "tui.cmdMoved", name, movedCommands[name])
		if !strings.Contains(outRu.String(), want) {
			t.Errorf("RU /%s без подсказки %q:\n%s", name, want, outRu.String())
		}
	}
}

// TestSessionsArgCandidates: подсказки /sessions <id> — только сессии основной
// роли, с меткой «id — название» и описанием.
func TestSessionsArgCandidates(t *testing.T) {
	root, _, ws, env := setupTUIEnv(t, "en")
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	prim, err := a.rt.Storage.CreateSession("Alpha", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	work, err := a.rt.Storage.CreateSession("Child", "worker", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := a.argCandidates("sessions", "  "); len(got) != 0 {
		t.Errorf("пустой аргумент /sessions не должен давать подсказок: %+v", got)
	}
	if got := a.argCandidates("sessions", "--project demo"); len(got) != 0 {
		t.Errorf("флаги /sessions не должны давать подсказок: %+v", got)
	}
	for _, sub := range []string{"new", "import", "import x", "new foo"} {
		if got := a.argCandidates("sessions", sub); len(got) != 0 {
			t.Errorf("подкоманда %q не должна давать подсказок id: %+v", sub, got)
		}
	}
	for _, prefix := range []string{"n", "i", "ne", "im"} {
		if got := a.argCandidates("sessions", prefix); len(got) == 0 {
			t.Errorf("частичный префикс %q должен показывать id сессий", prefix)
		}
	}
	items := a.argCandidates("sessions", "Al")
	if len(items) != 1 {
		t.Fatalf("кандидатов = %d, want 1: %+v", len(items), items)
	}
	it := items[0]
	if it.Value != prim.ID || it.Label != prim.ID+" — Alpha" || !strings.Contains(it.Desc, "orchestrator_smart") {
		t.Errorf("кандидат = %+v", it)
	}
	if it.Value == work.ID {
		t.Errorf("сессия не основной роли попала в подсказки /sessions")
	}
}

// TestFullscreenSessionsRenameDeleteE2E: /sessions → фильтр → меню действий →
// Rename (список обновляется) и Delete (подтверждение по умолчанию «Нет», затем y).
func TestFullscreenSessionsRenameDeleteE2E(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	victim, err := store.CreateSession("victim", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 140, 40, &fakeLLM{reply: "x"})

	// Rename через меню действий.
	feed(t, pw, "/sessions\r")
	waitOutput(t, tr, "╭─ Sessions", 3*time.Second)
	feed(t, pw, "victim")
	waitOutput(t, tr, "1/1", 3*time.Second)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Session: victim ("+victim.ID+")", 3*time.Second)
	feed(t, pw, "\x1b[B") // Rename…
	waitOutput(t, tr, "Rename…", 3*time.Second)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Rename session", 3*time.Second)
	feed(t, pw, "\x15") // Ctrl+U
	feed(t, pw, "renamed one\r")
	waitOutput(t, tr, "Session renamed: renamed one", 3*time.Second)
	if got, _ := store.GetSession(victim.ID); got == nil || got.Title != "renamed one" {
		t.Fatalf("сессия не переименована: %+v", got)
	}

	// Список показывает новое название.
	feed(t, pw, "/sessions\r")
	waitOutputCount(t, tr, "╭─ Sessions", 2, 3*time.Second)
	feed(t, pw, "renamed one")
	waitOutput(t, tr, "1/1", 3*time.Second)
	waitOutput(t, tr, "renamed one", 3*time.Second)
	waitOutput(t, tr, victim.ID, 3*time.Second)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Session: renamed one ("+victim.ID+")", 3*time.Second)
	// Delete → подтверждение по умолчанию No: Enter не удаляет.
	feed(t, pw, "\x1b[B")
	feed(t, pw, "\x1b[B")
	feed(t, pw, "\r")
	waitOutput(t, tr, "Delete session", 3*time.Second)
	feed(t, pw, "\r") // No (по умолчанию)
	time.Sleep(80 * time.Millisecond)
	if got, _ := store.GetSession(victim.ID); got == nil {
		t.Fatal("подтверждение No удалило сессию")
	}
	// Повторно Delete → y удаляет (текущая стартовая сессия остаётся активной).
	feed(t, pw, "/sessions\r")
	waitOutputCount(t, tr, "╭─ Sessions", 3, 3*time.Second)
	feed(t, pw, "renamed one")
	waitOutput(t, tr, "1/1", 3*time.Second)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Session: renamed one ("+victim.ID+")", 3*time.Second)
	feed(t, pw, "\x1b[B")
	feed(t, pw, "\x1b[B")
	feed(t, pw, "\r")
	waitOutput(t, tr, "Delete session", 3*time.Second)
	feed(t, pw, "y")
	waitOutput(t, tr, "Session deleted: "+victim.ID, 3*time.Second)
	if got, _ := store.GetSession(victim.ID); got != nil {
		t.Errorf("сессия не удалена: %+v", got)
	}
	// Активная сессия осталась (стартовая).
	feed(t, pw, "/session\r")
	waitOutput(t, tr, "Session management", 3*time.Second)
	feedEsc(t, pw)
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
}
