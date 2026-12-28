package tui

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ares/internal/agent"
	"ares/internal/config"
	"ares/internal/i18n"
	"ares/internal/llm"
	"ares/internal/settings"
	"ares/internal/storage"
	"ares/internal/term"
)

// TestFullscreenSessionsNewRowAndNewCommand: первая строка пикера /sessions
// «＋ New session…» и подкоманда /sessions new запускают старый /new
// (подтверждение → очистка транскрипта → новая активная сессия).
func TestFullscreenSessionsNewRowAndNewCommand(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 140, 30, &fakeLLM{reply: "pong"})
	store := storage.New(dataDir)
	mark := outputMark(tr)
	feed(t, pw, "hello\r")
	waitOutputAfter(t, tr, mark, "pong", 5*time.Second)
	waitTurnDoneAfter(t, tr, mark, 1)

	// Первая строка пикера — New session; Enter открывает подтверждение.
	feed(t, pw, "/sessions\r")
	waitOutput(t, tr, "╭─ Sessions", 3*time.Second)
	waitOutput(t, tr, "＋ New session…", 3*time.Second)
	feed(t, pw, "\r")
	waitOutput(t, tr, "Start a new session?", 3*time.Second)
	feed(t, pw, "y")
	waitOutput(t, tr, "new session: ", 3*time.Second)
	sessions, _ := store.ListSessions()
	if len(sessions) != 2 {
		t.Fatalf("после выбора New session sessions = %+v", sessions)
	}

	// /sessions new — то же самое (подтверждение и новая активная сессия).
	feed(t, pw, "/sessions new\r")
	waitOutputCount(t, tr, "Start a new session?", 2, 3*time.Second)
	feed(t, pw, "y")
	waitOutput(t, tr, "new session: ", 3*time.Second)
	waitUntil(t, "третья сессия создана", 3*time.Second, func() bool {
		s, _ := store.ListSessions()
		return len(s) == 3
	})
	// Новое сообщение уходит в свежую сессию. Вывод накопительный: в нём уже есть
	// «pong» и «Usage: calls=1» прошлой сессии, поэтому ждём только новый вывод.
	mark = outputMark(tr)
	feed(t, pw, "fresh message\r")
	waitOutputAfter(t, tr, mark, "pong", 5*time.Second)
	waitTurnDoneAfter(t, tr, mark, 1)
	waitUntil(t, "сообщение в новой сессии", 5*time.Second, func() bool {
		all, _ := store.ListSessions()
		for _, s := range all {
			msgs, _ := store.GetMessages(s.ID)
			if len(msgs) == 2 && msgs[0].Content == "fresh message" {
				return true
			}
		}
		return false
	})
	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
}

// TestLineSessionsNewAndImportUsage: line-режим /sessions new создаёт новую
// активную сессию; /sessions import без пути даёт usage /sessions import.
func TestLineSessionsNewAndImportUsage(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	input := "/sessions new\n/sessions import\n/quit\n"
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader(input), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, err=%s", code, errOut.String())
	}
	text := out.String()
	if !strings.Contains(text, "new session: ") {
		t.Errorf("нет сообщения о новой сессии:\n%s", text)
	}
	if !strings.Contains(text, "usage: /sessions import <path>") {
		t.Errorf("нет usage /sessions import:\n%s", text)
	}
	if sessions, _ := storage.New(dataDir).ListSessions(); len(sessions) != 2 {
		t.Errorf("sessions = %d, want 2 (стартовая + new)", len(sessions))
	}
}

// TestFullscreenSessionSubcommands: /session details/name/task/clone/fork/
// compact/export/copy и пункты меню /session.
func TestFullscreenSessionSubcommands(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	env["ARES_COMPACT_KEEP_TOKENS"] = "1"
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "compact summary"})
	store := a.rt.Storage
	s, err := store.CreateSession("Original", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AddMessage(s.ID, llm.Message{Role: "user", Content: "q-one"}); err != nil {
		t.Fatal(err)
	}
	if err := store.AddMessage(s.ID, llm.Message{Role: "assistant", Content: "a-one"}); err != nil {
		t.Fatal(err)
	}
	a.current = &s
	a.autoTitle = true

	// name: показать и переименовать.
	a.runCommand(Command{Name: "session", Arg: "name"})
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Session title: Original" {
		t.Errorf("/session name: %v %q", kind, text)
	}
	a.runCommand(Command{Name: "session", Arg: "name New Name"})
	if a.current == nil || a.current.Title != "New Name" || a.autoTitle {
		t.Errorf("/session name rename: %+v autoTitle=%v", a.current, a.autoTitle)
	}
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Session renamed: New Name" {
		t.Errorf("блок rename: %v %q", kind, text)
	}

	// details.
	a.runCommand(Command{Name: "session", Arg: "details"})
	info, ok := a.dlg.(*infoDialog)
	if !ok {
		t.Fatalf("details: ожидался info-диалог, получено %T", a.dlg)
	}
	if !strings.Contains(info.content, "title: New Name") || !strings.Contains(info.content, "messages: 2") {
		t.Errorf("details:\n%s", info.content)
	}
	a.handleKey(kKind(term.KeyEsc))

	// task: привязка, none, ошибки usage/короткого аргумента.
	a.runCommand(Command{Name: "session", Arg: "task redmine #7 Bug title"})
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Tracker task linked: redmine:#7 — Bug title" {
		t.Errorf("task link: %v %q", kind, text)
	}
	if got, _ := store.GetSession(s.ID); got == nil || got.TaskID == "" {
		t.Errorf("задача не привязана: %+v", got)
	}
	a.runCommand(Command{Name: "session", Arg: "task none"})
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Tracker task detached" {
		t.Errorf("task none: %v %q", kind, text)
	}
	for _, arg := range []string{"task", "task onlyone"} {
		a.runCommand(Command{Name: "session", Arg: arg})
		if kind, text := lastBlockText(a); kind != blockError || text != i18n.T("en", "tui.task.usage") {
			t.Errorf("/session %s: %v %q", arg, kind, text)
		}
	}

	// copy: ответ ассистента → буфер; ошибка без ответа.
	oldClip := clipboardWrite
	defer func() { clipboardWrite = oldClip }()
	var copied []string
	clipboardWrite = func(text string) error { copied = append(copied, text); return nil }
	a.runCommand(Command{Name: "session", Arg: "copy"})
	if len(copied) != 1 || copied[0] != "a-one" {
		t.Errorf("copy: %+v", copied)
	}
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Copied to clipboard" {
		t.Errorf("блок copy: %v %q", kind, text)
	}

	// export.
	a.runCommand(Command{Name: "session", Arg: "export"})
	exportPath := filepath.Join(ws, s.ID+".html")
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Session exported: "+exportPath {
		t.Errorf("export: %v %q", kind, text)
	}
	if _, err := os.Stat(exportPath); err != nil {
		t.Errorf("HTML-экспорт не создан: %v", err)
	}

	// clone: копия с сообщениями, переключение и перезагрузка транскрипта.
	a.runCommand(Command{Name: "session", Arg: "clone"})
	if a.current == nil || a.current.ID == s.ID || a.current.Title != "New Name (clone)" {
		t.Fatalf("clone: %+v", a.current)
	}
	cloneID := a.current.ID
	if kind, text := lastBlockText(a); kind != blockPlain || !strings.Contains(text, "Cloned session") {
		t.Errorf("блок clone: %v %q", kind, text)
	}

	// fork: меню выбора сообщения пользователя (Esc отменяет без изменений).
	a.runCommand(Command{Name: "session", Arg: "fork"})
	d := openSelectDialog(t, a)
	if d.Title() != "Fork from message" {
		t.Errorf("fork dialog = %q", d.Title())
	}
	a.handleKey(kKind(term.KeyEsc))
	if a.current.ID != cloneID {
		t.Errorf("Esc в fork изменил сессию: %+v", a.current)
	}

	// compact: асинхронное сжатие (fakeLLM выдаёт сводку).
	a.runCommand(Command{Name: "session", Arg: "compact"})
	if !a.running {
		t.Fatal("compact не запустился")
	}
	a.finishTurn(awaitTurnDone(t, a))
	if kind, text := lastBlockText(a); kind != blockPlain || !strings.Contains(text, "Context compacted:") {
		t.Errorf("блок compact: %v %q", kind, text)
	}

	// Пункты меню /session: Link tracker task…, Clone, Fork…, Export, Copy, Compact.
	a.runCommand(Command{Name: "session"})
	pickValue(t, a, "task")
	in := openInputDialog(t, a)
	typeKeys(in, "jira PROJ-1 Menu task")
	a.handleKey(kKind(term.KeyEnter))
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Tracker task linked: jira:PROJ-1 — Menu task" {
		t.Errorf("меню task: %v %q", kind, text)
	}

	a.runCommand(Command{Name: "session"})
	pickValue(t, a, "clone")
	if a.current == nil || a.current.ID == cloneID {
		t.Fatalf("меню clone не создал копию: %+v", a.current)
	}
	menuCloneID := a.current.ID

	a.runCommand(Command{Name: "session"})
	pickValue(t, a, "fork")
	if d := openSelectDialog(t, a); d.Title() != "Fork from message" {
		t.Errorf("меню fork: %q", d.Title())
	}
	a.handleKey(kKind(term.KeyEsc))

	a.runCommand(Command{Name: "session"})
	pickValue(t, a, "export")
	if kind, text := lastBlockText(a); kind != blockPlain || !strings.HasPrefix(text, "Session exported: ") {
		t.Errorf("меню export: %v %q", kind, text)
	}

	a.runCommand(Command{Name: "session"})
	pickValue(t, a, "copy")
	if kind, text := lastBlockText(a); kind != blockPlain || text != "Copied to clipboard" {
		t.Errorf("меню copy: %v %q", kind, text)
	}
	if a.current == nil || a.current.ID != menuCloneID {
		t.Errorf("меню copy/fork/export сменили сессию: %+v, want %s", a.current, menuCloneID)
	}

	// Меню Compact на свежей сессии с историей (после прежнего сжатия в клоне
	// старой истории уже нет).
	fresh, err := store.CreateSession("fresh", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []llm.Message{{Role: "user", Content: "fq"}, {Role: "assistant", Content: "fa"}} {
		if err := store.AddMessage(fresh.ID, m); err != nil {
			t.Fatal(err)
		}
	}
	a.current = &fresh
	a.runCommand(Command{Name: "session"})
	pickValue(t, a, "compact")
	if !a.running {
		t.Fatal("меню compact не запустился")
	}
	a.finishTurn(awaitTurnDone(t, a))
	if kind, text := lastBlockText(a); kind != blockPlain || !strings.Contains(text, "Context compacted:") {
		t.Errorf("меню compact: %v %q", kind, text)
	}

	// Без сессии подкоманда разбирается: clone/fork/compact/copy/task дают
	// прежние специфичные ошибки, остальные — общий tui.session.noSession.
	a.current = nil
	noSession := map[string]string{
		"clone":         "tui.clone.noSession",
		"fork":          "tui.fork.noSession",
		"compact":       "tui.compact.noSession",
		"copy":          "tui.copy.noSession",
		"task a b":      "tui.task.noSession",
		"name x":        "tui.session.noSession",
		"project demo":  "tui.session.noSession",
		"workspace add": "tui.session.noSession",
		"details":       "tui.session.noSession",
		"export":        "tui.session.noSession",
		"bogus":         "tui.session.noSession",
	}
	for arg, key := range noSession {
		a.runCommand(Command{Name: "session", Arg: arg})
		if kind, text := lastBlockText(a); kind != blockError || text != i18n.T("en", key) {
			t.Errorf("/session %s без сессии: %v %q, want error %q", arg, kind, text, i18n.T("en", key))
		}
	}
	a.runCommand(Command{Name: "session"})
	if kind, text := lastBlockText(a); kind != blockError || text != i18n.T("en", "tui.session.noSession") {
		t.Errorf("/session без аргумента и сессии: %v %q", kind, text)
	}
}

// TestSessionsNewExtraArgsUsage: /sessions new с лишними аргументами даёт
// usage-ошибку в обоих режимах, новую сессию не создаёт.
func TestSessionsNewExtraArgsUsage(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	a.runCommand(Command{Name: "sessions", Arg: "new foo"})
	if kind, text := lastBlockText(a); kind != blockError || text != i18n.T("en", "tui.sessions.newUsage") {
		t.Errorf("fullscreen /sessions new foo: %v %q", kind, text)
	}
	if sessions, _ := a.rt.Storage.ListSessions(); len(sessions) != 0 {
		t.Errorf("fullscreen /sessions new foo создал сессии: %+v", sessions)
	}

	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader("/sessions new foo\n/quit\n"), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, err=%s", code, errOut.String())
	}
	if want := "Error: " + i18n.T("en", "tui.sessions.newUsage"); !strings.Contains(out.String(), want) {
		t.Errorf("line /sessions new foo без %q:\n%s", want, out.String())
	}
	if sessions, _ := storage.New(dataDir).ListSessions(); len(sessions) != 1 {
		t.Errorf("line /sessions new foo: sessions = %+v, want только стартовая", sessions)
	}
	// RU-локализация usage-ключа.
	if ru := i18n.T("ru", "tui.sessions.newUsage"); ru != "использование: /sessions new" {
		t.Errorf("RU tui.sessions.newUsage = %q", ru)
	}
}

// TestLineSessionNoSessionErrors: line-режим без активной сессии печатает
// специфичные ошибки clone/fork/compact/copy/task и общую для остальных.
func TestLineSessionNoSessionErrors(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	// Ломаем каталог сессий файлом: стартовая сессия не создаётся, current == nil.
	sessionsPath := filepath.Join(dataDir, "sessions")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(sessionsPath); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sessionsPath, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	input := strings.Join([]string{
		"/session clone",
		"/session fork",
		"/session compact",
		"/session copy",
		"/session task a b",
		"/session name x",
		"/session project demo",
		"/session workspace add x",
		"/session details",
		"/session export",
		"/session bogus",
		"/session",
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
	// Общий текст "Error: No active session" делят copy/task/name/project/
	// workspace/details/export/bogus/bare — считаем строки целиком, чтобы
	// специфичные clone/fork/compact не попадали в счёт.
	for want, n := range map[string]int{
		"Error: " + i18n.T("en", "tui.clone.noSession") + "\n":   1,
		"Error: " + i18n.T("en", "tui.fork.noSession") + "\n":    1,
		"Error: " + i18n.T("en", "tui.compact.noSession") + "\n": 1,
		"Error: " + i18n.T("en", "tui.session.noSession") + "\n": 9,
	} {
		if got := strings.Count(text, want); got != n {
			t.Errorf("%q встречается %d раз, want %d:\n%s", want, got, n, text)
		}
	}
}

// TestLineModeSessionSubcommands: line-режим /session name/task/clone/fork/
// compact/export/copy/details.
func TestLineModeSessionSubcommands(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	env["ARES_COMPACT_KEEP_TOKENS"] = "1"
	oldClip := clipboardWrite
	defer func() { clipboardWrite = oldClip }()
	var copied []string
	clipboardWrite = func(text string) error { copied = append(copied, text); return nil }
	input := strings.Join([]string{
		"/session name Line Sub",
		"/session name",
		"/session details",
		"/session task redmine #7 Bug title",
		"/session task none",
		"/session task",
		"/session task onlyone",
		"/session fork",
		"/session clone",
		"hello",
		"/session clone",
		"/session copy",
		"/session export",
		"/session compact",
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
		"Session renamed: Line Sub",
		"Session title: Line Sub",
		"title: Line Sub",
		"Tracker task linked: redmine:#7 — Bug title",
		"Tracker task detached",
		"usage: /session task <source> <ref> [title...] | none",
		"/fork is available only in the fullscreen TUI",
		"nothing to clone: the session has no messages yet",
		"pong",
		"Cloned session",
		"Copied to clipboard",
		"Session exported: ",
		"Context compacted:",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("вывод line-режима без %q:\n%s", want, text)
		}
	}
	if len(copied) != 1 || copied[0] != "pong" {
		t.Errorf("clipboard = %v", copied)
	}
	sessions, _ := storage.New(dataDir).ListSessions()
	if len(sessions) != 2 { // стартовая + клон
		t.Errorf("sessions = %d: %+v", len(sessions), sessions)
	}
	if _, err := os.Stat(filepath.Join(ws, sessions[0].ID+".html")); err != nil {
		if _, err2 := os.Stat(filepath.Join(ws, sessions[1].ID+".html")); err2 != nil {
			t.Errorf("HTML-экспорт не создан: %v / %v", err, err2)
		}
	}
}

// TestLineModeProjectListAndWorkspaceFavorites: line /project без аргумента
// печатает проекты + usage; /workspace favorite add|rm|list и /workspace
// включают избранное.
func TestLineModeProjectListAndWorkspaceFavorites(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	if _, err := store.AddProject(storage.Project{Name: "demo", Description: "demo desc", Paths: []string{ws}}); err != nil {
		t.Fatal(err)
	}
	favDir := t.TempDir()
	input := strings.Join([]string{
		"/project",
		"/workspace favorite add " + favDir,
		"/workspace favorite",
		"/workspace favorite list",
		"/workspace",
		"/workspace favorite rm " + favDir,
		"/workspace favorite rm " + favDir,
		"/workspace favorite add",
		"/workspace favorite bogus",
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
		"Projects (1):",
		"[ ] demo",
		"usage: /project [list | <name> | rm <name> | none]",
		"Favorite added:",
		"Favorites (1):",
		favDir,
		"Favorite removed:",
		"not in favorites",
		"usage: /workspace favorite [add <dir> | rm <dir> | list]",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("вывод line-режима без %q:\n%s", want, text)
		}
	}
	if favs, _ := store.ListFavorites(); len(favs) != 0 {
		t.Errorf("favorites = %v", favs)
	}
}

// TestFullscreenWorkspaceFavorites: /workspace favorite add/rm/list, info-dialog
// /workspace включает избранное; favorite работает без активной сессии.
func TestFullscreenWorkspaceFavorites(t *testing.T) {
	a, _ := newMenuApp(t)
	favDir := t.TempDir()
	a.current = nil
	a.runCommand(Command{Name: "workspace", Arg: "favorite add " + favDir})
	if kind, text := lastBlockText(a); kind != blockPlain || !strings.HasPrefix(text, "Favorite added: ") {
		t.Errorf("favorite add без сессии: %v %q", kind, text)
	}
	a.runCommand(Command{Name: "workspace", Arg: "favorite"})
	info, ok := a.dlg.(*infoDialog)
	if !ok {
		t.Fatalf("favorite list: ожидался info-диалог, получено %T", a.dlg)
	}
	if info.Title() != "Favorites" || !strings.Contains(info.content, "Favorites (1):") || !strings.Contains(info.content, favDir) {
		t.Errorf("favorites info: %q\n%s", info.Title(), info.content)
	}
	a.handleKey(kKind(term.KeyEsc))

	// /workspace без аргумента: пикер named workspaces; /workspace list — сведения + избранное.
	s, err := a.rt.Storage.CreateSession("ws-sess", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &s
	a.runCommand(Command{Name: "workspace"})
	if d, isSelect := a.dlg.(*selectDialog); !isSelect || d.Title() != "Workspaces" {
		t.Fatalf("/workspace: ожидался select-пикер Workspaces, получено %T", a.dlg)
	}
	a.handleKey(kKind(term.KeyEsc))
	a.runCommand(Command{Name: "workspace", Arg: "list"})
	info, ok = a.dlg.(*infoDialog)
	if !ok {
		t.Fatalf("/workspace list: ожидался info-диалог, получено %T", a.dlg)
	}
	if !strings.Contains(info.content, "Session workspaces (") || !strings.Contains(info.content, "Linked workspaces (") || !strings.Contains(info.content, "Favorites (1):") || !strings.Contains(info.content, favDir) {
		t.Errorf("/workspace info без избранного:\n%s", info.content)
	}
	a.handleKey(kKind(term.KeyEsc))

	a.runCommand(Command{Name: "workspace", Arg: "favorites rm " + favDir})
	if kind, text := lastBlockText(a); kind != blockPlain || !strings.HasPrefix(text, "Favorite removed: ") {
		t.Errorf("favorite rm: %v %q", kind, text)
	}
	a.runCommand(Command{Name: "workspace", Arg: "favorite rm " + favDir})
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "not in favorites") {
		t.Errorf("favorite rm повторно: %v %q", kind, text)
	}
	a.runCommand(Command{Name: "workspace", Arg: "favorite add"})
	if kind, text := lastBlockText(a); kind != blockError || text != i18n.T("en", "tui.favorite.usage") {
		t.Errorf("favorite add без пути: %v %q", kind, text)
	}
	a.runCommand(Command{Name: "workspace", Arg: "bogus"})
	if kind, text := lastBlockText(a); kind != blockError || text != i18n.T("en", "tui.workspace.usage") {
		t.Errorf("workspace bogus: %v %q", kind, text)
	}
}

// TestSettingsMenuHasNoLogoutItem: пункта «Log out» в /settings больше нет;
// отключение провайдера — через Providers → List → действия → Disconnect (подтверждение).
func TestSettingsMenuHasNoLogoutItem(t *testing.T) {
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	db, err := settings.Open(config.SettingsDBPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.AddProviderKey("deepseek", "default", "sk-old-1111"); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	_ = db.Close()
	a.runCommand(Command{Name: "settings"})
	d := openSelectDialog(t, a)
	if _, ok := findSelectItem(d.items, "logout"); ok {
		t.Errorf("settings menu still has logout item: %v", matchedValues(d))
	}
	pickValue(t, a, "providers")
	pickValue(t, a, "list")
	pickValue(t, a, "lp:deepseek")
	pickValue(t, a, "logout")
	cd, ok := a.dlg.(*confirmDialog)
	if !ok || cd.Title() != "Disconnect provider" || cd.Selected() != "no" {
		t.Fatalf("confirm logout: %T", a.dlg)
	}
	a.handleKey(kRune('y'))
	if keys, _ := a.rt.ProviderKeySummaries("deepseek"); len(keys) != 0 {
		t.Errorf("deepseek keys after disconnect = %d", len(keys))
	}
	if !strings.Contains(a.status, "Provider disconnected: DeepSeek") {
		t.Errorf("статус = %q", a.status)
	}
}

// TestFullscreenMovedHintRussian: русская подсказка moved в полноэкранном режиме.
func TestFullscreenMovedHintRussian(t *testing.T) {
	t.Setenv("ARES_LANG", "ru")
	root, _, ws, env := setupTUIEnv(t, "ru")
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	a.lang = "ru"
	a.tr = func(key string, args ...any) string { return i18n.T("ru", key, args...) }
	a.runCommand(Command{Name: "clone"})
	want := i18n.T("ru", "tui.cmdMoved", "clone", "/session clone")
	if kind, text := lastBlockText(a); kind != blockError || text != want {
		t.Errorf("RU fullscreen /clone: %v %q, want %q", kind, text, want)
	}
}
