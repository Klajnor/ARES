package tui

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"ares/internal/agent"
	"ares/internal/llm"
	"ares/internal/storage"
	"ares/internal/term"
)

// lastSessionEntry ищет последнюю запись заданного вида в активной ветке.
func lastSessionEntry(t *testing.T, store *storage.Store, sessionID, kind string) (storage.Entry, bool) {
	t.Helper()
	entries, err := store.GetBranchEntries(sessionID)
	if err != nil {
		t.Fatalf("GetBranchEntries: %v", err)
	}
	var last storage.Entry
	found := false
	for _, e := range entries {
		if e.Kind == kind {
			last, found = e, true
		}
	}
	return last, found
}

// sessionEntriesOfKind возвращает все записи вида в активной ветке.
func sessionEntriesOfKind(t *testing.T, store *storage.Store, sessionID, kind string) []storage.Entry {
	t.Helper()
	entries, err := store.GetBranchEntries(sessionID)
	if err != nil {
		t.Fatalf("GetBranchEntries: %v", err)
	}
	out := make([]storage.Entry, 0)
	for _, e := range entries {
		if e.Kind == kind {
			out = append(out, e)
		}
	}
	return out
}

func hasBlockKind(a *fsApp, from int, kind blockKind) bool {
	for _, b := range a.blocks[from:] {
		if b.kind == kind {
			return true
		}
	}
	return false
}

// TestModelChangeEntries: /model (аргумент, пикер, custom, line-режим)
// пишет model_change в активную ветку сессии с применёнными значениями;
// без сессии запись не создаётся; ошибка записи не откатывает настройки.
func TestModelChangeEntries(t *testing.T) {
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	store := a.rt.Storage
	s, err := store.CreateSession("sess", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}

	// Без активной сессии: настройки пишутся, записи в существующую сессию нет.
	a.current = nil
	a.runCommand(Command{Name: "model", Arg: "deepseek/deepseek-chat"})
	if a.rt.Config.Model != "deepseek-chat" {
		t.Fatalf("rt.Config.Model = %q", a.rt.Config.Model)
	}
	if entries, err := store.GetEntries(s.ID); err != nil || len(entries) != 0 {
		t.Fatalf("без активной сессии созданы записи: %+v err=%v", entries, err)
	}

	a.current = &s
	// Прямой аргумент с пресетом: провайдер, base URL и модель из пресета.
	a.runCommand(Command{Name: "model", Arg: "deepseek/deepseek-chat"})
	if v, ok := dbValue(t, dir, "ARES_MODEL"); !ok || v != "deepseek-chat" {
		t.Errorf("ARES_MODEL = %q, %v", v, ok)
	}
	ss, err := store.ActiveSessionSettings(s.ID)
	if err != nil || !ss.HasModel || ss.Provider != "openai" || ss.Model != "deepseek-chat" || ss.BaseURL != "https://api.deepseek.com" {
		t.Errorf("после /model пресета: %+v, %v", ss, err)
	}
	if e, ok := lastSessionEntry(t, store, s.ID, "model_change"); !ok || e.Provider != "openai" || e.Model != "deepseek-chat" || e.BaseURL != "https://api.deepseek.com" {
		t.Errorf("запись model_change = %+v, %v", e, ok)
	}

	// Свободная модель: провайдер и base URL прежние.
	a.runCommand(Command{Name: "model", Arg: "my-free-model"})
	ss, err = store.ActiveSessionSettings(s.ID)
	if err != nil || !ss.HasModel || ss.Provider != "openai" || ss.Model != "my-free-model" || ss.BaseURL != "https://api.deepseek.com" {
		t.Errorf("после /model free: %+v, %v", ss, err)
	}

	// Пикер: выбор пресета.
	a.runCommand(Command{Name: "model"})
	pickValue(t, a, "preset/anthropic/claude-haiku-4-5")
	if a.dlg != nil {
		t.Fatalf("пикер не закрыт: %T", a.dlg)
	}
	ss, _ = store.ActiveSessionSettings(s.ID)
	if !ss.HasModel || ss.Provider != "anthropic" || ss.Model != "claude-haiku-4-5" || ss.BaseURL != "https://api.anthropic.com" {
		t.Errorf("после пикера пресета: %+v", ss)
	}

	// Пикер «custom…»: только модель, провайдер/base URL не меняются.
	a.runCommand(Command{Name: "model"})
	pickValue(t, a, "custom")
	in := openInputDialog(t, a)
	in.HandleKey(kKind(term.KeyCtrlU))
	typeKeys(in, "free-picker-model")
	a.handleKey(kKind(term.KeyEnter))
	if a.dlg != nil {
		t.Fatalf("custom-диалог не закрыт: %T", a.dlg)
	}
	ss, _ = store.ActiveSessionSettings(s.ID)
	if !ss.HasModel || ss.Provider != "anthropic" || ss.Model != "free-picker-model" || ss.BaseURL != "https://api.anthropic.com" {
		t.Errorf("после пикера custom: %+v", ss)
	}
	if got := len(sessionEntriesOfKind(t, store, s.ID, "model_change")); got != 4 {
		t.Errorf("model_change записей = %d, want 4", got)
	}

	// Ошибка записи в сессию показывается, но глобальная настройка остаётся.
	a.current = &storage.Session{ID: "missing-session"}
	before := len(a.blocks)
	a.runCommand(Command{Name: "model", Arg: "deepseek/deepseek-v4-pro"})
	if a.rt.Config.Model != "deepseek-v4-pro" {
		t.Errorf("ошибка записи откатила настройку: %q", a.rt.Config.Model)
	}
	if !hasBlockKind(a, before, blockError) {
		t.Errorf("ошибка записи не показана: %+v", a.blocks[before:])
	}
}

// TestThinkingChangeEntries: /thinking (пикер, аргумент, снятие) пишет
// thinking_level_change с эффективным уровнем ("" для снятого).
func TestThinkingChangeEntries(t *testing.T) {
	a, _ := newMenuApp(t)
	store := a.rt.Storage
	s, err := store.CreateSession("sess", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}

	// Без активной сессии — только настройка.
	a.current = nil
	a.runCommand(Command{Name: "thinking", Arg: "high"})
	if a.rt.Config.ReasoningEffort != "high" {
		t.Fatalf("effort = %q", a.rt.Config.ReasoningEffort)
	}
	if entries, err := store.GetEntries(s.ID); err != nil || len(entries) != 0 {
		t.Fatalf("без активной сессии созданы записи: %+v err=%v", entries, err)
	}

	a.current = &s
	a.runCommand(Command{Name: "thinking", Arg: "low"})
	ss, err := store.ActiveSessionSettings(s.ID)
	if err != nil || !ss.HasThinking || ss.ReasoningEffort != "low" {
		t.Errorf("после /thinking low: %+v, %v", ss, err)
	}
	a.runCommand(Command{Name: "thinking", Arg: "xhigh"})
	ss, err = store.ActiveSessionSettings(s.ID)
	if err != nil || !ss.HasThinking || ss.ReasoningEffort != "xhigh" {
		t.Errorf("после /thinking xhigh: %+v, %v", ss, err)
	}
	a.runCommand(Command{Name: "thinking", Arg: "off"})
	ss, err = store.ActiveSessionSettings(s.ID)
	if err != nil || !ss.HasThinking || ss.ReasoningEffort != "" {
		t.Errorf("после /thinking off: %+v, %v", ss, err)
	}
	a.runCommand(Command{Name: "thinking"})
	pickValue(t, a, "medium")
	if a.dlg != nil {
		t.Fatalf("пикер не закрыт: %T", a.dlg)
	}
	ss, _ = store.ActiveSessionSettings(s.ID)
	if !ss.HasThinking || ss.ReasoningEffort != "medium" {
		t.Errorf("после пикера medium: %+v", ss)
	}
	a.runCommand(Command{Name: "thinking"})
	pickValue(t, a, "none")
	ss, _ = store.ActiveSessionSettings(s.ID)
	if !ss.HasThinking || ss.ReasoningEffort != "" {
		t.Errorf("после пикера (unset): %+v", ss)
	}
	entries := sessionEntriesOfKind(t, store, s.ID, "thinking_level_change")
	want := []string{"low", "xhigh", "", "medium", ""}
	if len(entries) != len(want) {
		t.Fatalf("thinking_level_change = %d, want %d", len(entries), len(want))
	}
	for i, w := range want {
		if entries[i].Level != w {
			t.Errorf("entries[%d].Level = %q, want %q", i, entries[i].Level, w)
		}
	}
}

// TestConnectRecordsModelChange: Connect с активной сессией пишет model_change
// с провайдером, base URL и моделью после успешной пробы.
func TestConnectRecordsModelChange(t *testing.T) {
	a, env := newMenuAppFresh(t)
	store := a.rt.Storage
	s, err := store.CreateSession("sess", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &s
	srv, _ := newUIChatServer(t, nil)
	writeTUImodelsJSON(t, env["ARES_HOME"], `{"providers": {"localprov": {
		"name": "Local Prov", "api": "openai", "baseUrl": `+jsonQuoteTUI(srv.URL)+`, "needsKey": false, "defaultModel": "lm", "models": [{"id": "lm"}]
	}}}`)
	uiStartConnect(t, a, "localprov")
	a.handleKey(kKind(term.KeyEnter)) // ключ пусто
	a.handleKey(kKind(term.KeyEnter)) // base URL из models.json
	pickValue(t, a, "m:lm")
	waitUIProbe(t, a, 5*time.Second)
	// После успеха открыто подменю Providers; Esc → Settings, Esc закрывает.
	if title := openSelectDialog(t, a).Title(); title != "Providers" {
		t.Fatalf("после connect ожидалось подменю Providers, получено %q", title)
	}
	a.handleKey(kKind(term.KeyEsc))
	if title := openSelectDialog(t, a).Title(); title != "Settings" {
		t.Fatalf("после connect ожидалось меню настроек, получено %q", title)
	}
	a.handleKey(kKind(term.KeyEsc))
	if a.dlg != nil {
		t.Fatalf("диалог не закрыт: %T", a.dlg)
	}
	ss, err := store.ActiveSessionSettings(s.ID)
	if err != nil || !ss.HasModel || ss.Provider != "openai" || ss.Model != "lm" || ss.BaseURL != srv.URL {
		t.Errorf("после connect: %+v, %v", ss, err)
	}
	e, ok := lastSessionEntry(t, store, s.ID, "model_change")
	if !ok || e.Provider != "openai" || e.Model != "lm" || e.BaseURL != srv.URL {
		t.Errorf("запись model_change = %+v, %v", e, ok)
	}
}

// TestNameSessionInfoEntry: /name пишет session_info и обновляет заголовок.
func TestNameSessionInfoEntry(t *testing.T) {
	a, _ := newMenuApp(t)
	store := a.rt.Storage
	s, err := store.CreateSession("Old", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &s
	a.runCommand(Command{Name: "session", Arg: "name " + "New Title"})
	if a.current == nil || a.current.Title != "New Title" {
		t.Fatalf("a.current = %+v", a.current)
	}
	stored, _ := store.GetSession(s.ID)
	if stored == nil || stored.Title != "New Title" {
		t.Errorf("заголовок сессии = %+v", stored)
	}
	e, ok := lastSessionEntry(t, store, s.ID, "session_info")
	if !ok || e.Name != "New Title" {
		t.Errorf("запись session_info = %+v, %v", e, ok)
	}
}

// TestSessionInfoShowsSessionSettings: /session показывает переопределения
// модели/размышлений сессии (с маскировкой base URL) и опускает их без них.
func TestSessionInfoShowsSessionSettings(t *testing.T) {
	a, _ := newMenuApp(t)
	store := a.rt.Storage
	s, err := store.CreateSession("sess", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &s
	openSessionInfo := func() string {
		t.Helper()
		a.runCommand(Command{Name: "session"})
		pickValue(t, a, "details")
		info, ok := a.dlg.(*infoDialog)
		if !ok {
			t.Fatalf("ожидался info-диалог, получено %T", a.dlg)
		}
		content := info.content
		a.handleKey(kKind(term.KeyEsc))
		return content
	}

	content := openSessionInfo()
	if strings.Contains(content, "session model") || strings.Contains(content, "session thinking") {
		t.Errorf("без переопределений не должно быть строк сессии:\n%s", content)
	}

	a.runCommand(Command{Name: "model", Arg: "deepseek/deepseek-chat"})
	a.runCommand(Command{Name: "thinking", Arg: "high"})
	content = openSessionInfo()
	for _, want := range []string{
		"session model: deepseek/deepseek-chat · https://api.deepseek.com",
		"session thinking: high",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("сведения о сессии без %q:\n%s", want, content)
		}
	}

	a.runCommand(Command{Name: "thinking", Arg: "off"})
	content = openSessionInfo()
	if !strings.Contains(content, "session thinking: (unset)") {
		t.Errorf("снятый уровень не показан:\n%s", content)
	}

	// Учётные данные base URL маскируются.
	if _, err := store.AddModelChange(s.ID, "openai", "secret-model", "https://user:pass@host/v1"); err != nil {
		t.Fatal(err)
	}
	content = openSessionInfo()
	if strings.Contains(content, "pass") || strings.Contains(content, "user") {
		t.Errorf("секрет base URL в сведениях:\n%s", content)
	}
	if !strings.Contains(content, "session model: openai/secret-model · https://***@host/v1") {
		t.Errorf("маскированный base URL не показан:\n%s", content)
	}

	// Русская локализация.
	ru := FormatSessionDetails(store, *a.current, "ru")
	if !strings.Contains(ru, "модель сессии: openai/secret-model") || !strings.Contains(ru, "размышления сессии: (не задано)") {
		t.Errorf("ru сведения о сессии:\n%s", ru)
	}
}

// TestTreeSessionEntryPreviews: /tree показывает записи model_change,
// thinking_level_change и session_info (полноэкранный диалог и line-режим).
func TestTreeSessionEntryPreviews(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	s, err := store.CreateSession("sess", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AddMessage(s.ID, llm.Message{Role: "user", Content: "hi"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddModelChange(s.ID, "openai", "gpt-4o", "https://api.example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddThinkingLevelChange(s.ID, "high"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddThinkingLevelChange(s.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddSessionInfo(s.ID, "Named session"); err != nil {
		t.Fatal(err)
	}
	entries, err := store.GetEntries(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	branch, err := store.GetBranchEntries(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	active := make(map[string]bool, len(branch))
	for _, e := range branch {
		active[e.ID] = true
	}
	text := FormatSessionTree(entries, active, nil, "", "en")
	for _, want := range []string{
		"model: openai/gpt-4o",
		"thinking: high",
		"thinking: (unset)",
		"session: Named session",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("line /tree без %q:\n%s", want, text)
		}
	}
	ru := FormatSessionTree(entries, active, nil, "", "ru")
	for _, want := range []string{
		"модель: openai/gpt-4o",
		"размышления: high",
		"размышления: (не задано)",
		"сессия: Named session",
	} {
		if !strings.Contains(ru, want) {
			t.Errorf("ru /tree без %q:\n%s", want, ru)
		}
	}

	// Полноэкранный диалог /tree: превью и роли в строках, время в правой колонке.
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	setTreeCurrent(t, a, store, s.ID)
	a.runCommand(Command{Name: "tree"})
	d := openTreeDialog(t, a)
	for _, row := range d.rows {
		if treeEntryRight(row.node.entry, d.labels) == "" {
			t.Errorf("пустая правая колонка у записи %q", row.node.entry.ID)
		}
	}
	allLabels := strings.Join(treePlainRows(d, 100), "\n")
	for _, want := range []string{
		"model: openai/gpt-4o",
		"thinking: high",
		"thinking: (unset)",
		"session: Named session",
	} {
		if !strings.Contains(allLabels, want) {
			t.Errorf("диалог /tree без %q:\n%s", want, allLabels)
		}
	}
	a.handleKey(kKind(term.KeyEsc))
}

// TestLineModeSessionEntries: line-режим /model, /thinking, /name пишет записи
// сессии; /tree и /session показывают их.
func TestLineModeSessionEntries(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	for _, k := range menuEnvKeys {
		t.Setenv(k, env[k])
	}
	input := strings.Join([]string{
		"hello",
		"/model deepseek/deepseek-chat",
		"/thinking high",
		"/thinking xhigh",
		"/session name Line Title",
		"/tree",
		"/thinking off",
		"/model my-line-model",
		"/session",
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
	store := storage.New(dataDir)
	sessions, _ := store.ListSessions()
	if len(sessions) != 1 {
		t.Fatalf("sessions = %+v", sessions)
	}
	sid := sessions[0].ID
	stored, _ := store.GetSession(sid)
	if stored == nil || stored.Title != "Line Title" {
		t.Errorf("сессия не переименована: %+v", stored)
	}
	ss, err := store.ActiveSessionSettings(sid)
	if err != nil || !ss.HasModel || ss.Provider != "openai" || ss.Model != "my-line-model" || ss.BaseURL != "https://api.deepseek.com" || !ss.HasThinking || ss.ReasoningEffort != "" {
		t.Errorf("ActiveSessionSettings = %+v, %v", ss, err)
	}
	models := sessionEntriesOfKind(t, store, sid, "model_change")
	if len(models) != 2 || models[0].Model != "deepseek-chat" || models[1].Model != "my-line-model" {
		t.Errorf("model_change = %+v", models)
	}
	thinking := sessionEntriesOfKind(t, store, sid, "thinking_level_change")
	if len(thinking) != 3 || thinking[0].Level != "high" || thinking[1].Level != "xhigh" || thinking[2].Level != "" {
		t.Errorf("thinking_level_change = %+v", thinking)
	}
	if e, ok := lastSessionEntry(t, store, sid, "session_info"); !ok || e.Name != "Line Title" {
		t.Errorf("session_info = %+v, %v", e, ok)
	}
	text := out.String()
	for _, want := range []string{
		"model: openai/deepseek-chat",
		"thinking: high",
		"thinking: xhigh",
		"session: Line Title",
		"session model: deepseek/my-line-model · https://api.deepseek.com",
		"session thinking: (unset)",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("вывод line-режима без %q:\n%s", want, text)
		}
	}
}

// TestRecordModelChangeUsesResolvedRoleBaseURL: без ARES_BASE_URL и при
// ARES_PROVIDER=anthropic /model пишет в model_change эффективный base URL роли
// (https://api.anthropic.com), а не дефолт Config.BaseURL (deepseek).
func TestRecordModelChangeUsesResolvedRoleBaseURL(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	delete(env, "ARES_BASE_URL")
	env["ARES_PROVIDER"] = "anthropic"
	for _, k := range menuEnvKeys {
		t.Setenv(k, env[k])
	}
	t.Setenv("ARES_PROVIDER", "anthropic")
	t.Setenv("ARES_ORCHESTRATOR_PROVIDER", "")
	t.Setenv("ARES_ORCHESTRATOR_BASE_URL", "")
	t.Setenv("ARES_ORCHESTRATOR_MODEL", "")
	t.Setenv("ARES_ORCHESTRATOR_SMART_PROVIDER", "")
	t.Setenv("ARES_ORCHESTRATOR_SMART_BASE_URL", "")
	t.Setenv("ARES_ORCHESTRATOR_SMART_MODEL", "")
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "pong"})

	if a.rt.Config.BaseURL != "https://api.deepseek.com" {
		t.Fatalf("Config.BaseURL = %q (ожидался дефолт deepseek)", a.rt.Config.BaseURL)
	}
	if pc := a.rt.Roles.PrimaryRole(); pc == nil || pc.Provider != "anthropic" || pc.BaseURL != "https://api.anthropic.com" {
		t.Fatalf("PrimaryRole = %+v", pc)
	}

	s, err := a.rt.Storage.CreateSession("sess", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &s
	a.runCommand(Command{Name: "model", Arg: "my-new-model"})
	ss, err := a.rt.Storage.ActiveSessionSettings(s.ID)
	if err != nil || !ss.HasModel || ss.Provider != "anthropic" || ss.Model != "my-new-model" || ss.BaseURL != "https://api.anthropic.com" {
		t.Errorf("ActiveSessionSettings = %+v, err=%v", ss, err)
	}
	if e, ok := lastSessionEntry(t, a.rt.Storage, s.ID, "model_change"); !ok || e.Provider != "anthropic" || e.Model != "my-new-model" || e.BaseURL != "https://api.anthropic.com" {
		t.Errorf("model_change = %+v, %v", e, ok)
	}
}

// TestLineModeModelChangeUsesResolvedRoleBaseURL: line-режим /model при
// ARES_PROVIDER=anthropic без ARES_BASE_URL пишет в model_change эффективный
// base URL роли (https://api.anthropic.com), а не дефолт Config.BaseURL.
func TestLineModeModelChangeUsesResolvedRoleBaseURL(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	delete(env, "ARES_BASE_URL")
	env["ARES_PROVIDER"] = "anthropic"
	for _, k := range menuEnvKeys {
		t.Setenv(k, env[k])
	}
	t.Setenv("ARES_PROVIDER", "anthropic")
	t.Setenv("ARES_ORCHESTRATOR_PROVIDER", "")
	t.Setenv("ARES_ORCHESTRATOR_BASE_URL", "")
	t.Setenv("ARES_ORCHESTRATOR_MODEL", "")
	t.Setenv("ARES_ORCHESTRATOR_SMART_PROVIDER", "")
	t.Setenv("ARES_ORCHESTRATOR_SMART_BASE_URL", "")
	t.Setenv("ARES_ORCHESTRATOR_SMART_MODEL", "")

	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader("hello\n/model my-line-model\n/quit\n"),
		Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "pong"} },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, errOut=%s", code, errOut.String())
	}
	store := storage.New(dataDir)
	sessions, _ := store.ListSessions()
	if len(sessions) != 1 {
		t.Fatalf("sessions = %+v", sessions)
	}
	sid := sessions[0].ID
	ss, err := store.ActiveSessionSettings(sid)
	if err != nil || !ss.HasModel || ss.Provider != "anthropic" || ss.Model != "my-line-model" || ss.BaseURL != "https://api.anthropic.com" {
		t.Errorf("ActiveSessionSettings = %+v, err=%v", ss, err)
	}
	models := sessionEntriesOfKind(t, store, sid, "model_change")
	if len(models) != 1 || models[0].Provider != "anthropic" || models[0].Model != "my-line-model" || models[0].BaseURL != "https://api.anthropic.com" {
		t.Errorf("model_change = %+v", models)
	}
}
