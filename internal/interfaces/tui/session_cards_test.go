package tui

import (
	"strings"
	"testing"

	"ares/internal/storage"
)

// TestSessionsPickerCards: /sessions показывает сессии карточками из 3 строк
// (заголовок и время; связи; id и роль), фильтр ищет по id/строкам карточки,
// подсказка упоминает Ctrl+E.
func TestSessionsPickerCards(t *testing.T) {
	a, _ := newSessionFSApp(t, true)
	store := a.rt.Storage
	projectDir := t.TempDir()
	wsDir := t.TempDir()
	explicitDir := t.TempDir()
	if _, err := store.AddProject(storage.Project{Name: "demo", Paths: []string{projectDir}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkspace(storage.Workspace{Name: "ws1", Path: wsDir}); err != nil {
		t.Fatal(err)
	}
	main, err := store.CreateSession("alpha", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSessionProject(main.ID, "demo"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddSessionWorkspaceName(main.ID, "ws1"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddSessionWorkspace(main.ID, explicitDir); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateSession("beta", "orchestrator_smart", ""); err != nil {
		t.Fatal(err)
	}
	updated, err := store.GetSession(main.ID)
	if err != nil || updated == nil {
		t.Fatalf("GetSession: %+v err=%v", updated, err)
	}

	a.runCommand(Command{Name: "sessions"})
	d := openSelectDialog(t, a)
	if !strings.Contains(d.hint, "Ctrl+E") {
		t.Errorf("подсказка пикера без Ctrl+E: %q", d.hint)
	}
	it := selectItemByValue(t, a, main.ID)
	wantLabel := "alpha · " + sessionTimeLabel(updated.UpdatedAt)
	if it.Label != wantLabel {
		t.Errorf("Label = %q, want %q", it.Label, wantLabel)
	}
	if it.Desc != "" {
		t.Errorf("Desc = %q, want пусто", it.Desc)
	}
	if len(it.Sub) != 2 {
		t.Fatalf("len(Sub) = %d, want 2: %+v", len(it.Sub), it.Sub)
	}
	for _, want := range []string{"project: demo", "workspace: ws1", "paths: ", projectDir, wsDir, explicitDir} {
		if !strings.Contains(it.Sub[0], want) {
			t.Errorf("Sub[0] без %q: %q", want, it.Sub[0])
		}
	}
	if want := "id: " + main.ID + " · orchestrator_smart"; it.Sub[1] != want {
		t.Errorf("Sub[1] = %q, want %q", it.Sub[1], want)
	}
	// Сессия без связей — «—» во второй строке.
	var betaID string
	for _, s := range mustSessions(t, store) {
		if s.Title == "beta" {
			betaID = s.ID
		}
	}
	betaItem := selectItemByValue(t, a, betaID)
	if len(betaItem.Sub) != 2 || betaItem.Sub[0] != "—" {
		t.Errorf("карточка без связей = %+v, want Sub[0] = «—»", betaItem)
	}

	// Рендер: три строки карточки идут подряд.
	flat := stripAll(d.Render(100))
	found := false
	for i := 0; i+2 < len(flat); i++ {
		if strings.Contains(flat[i], "alpha · ") &&
			strings.Contains(flat[i+1], "project: demo") &&
			strings.Contains(flat[i+2], "id: "+main.ID) {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("в рендере нет 3 строк карточки подряд:\n%s", strings.Join(flat, "\n"))
	}

	// Фильтр находит сессию по id (строка 3 карточки).
	typeKeys(d, main.ID)
	if d.ItemCount() != 1 {
		t.Errorf("фильтр по id: ItemCount = %d, want 1 (filter=%q)", d.ItemCount(), d.Filter())
	}
}

// TestSessionItemEmptyUpdatedAt: без UpdatedAt в заголовке карточки нет
// висячего разделителя « · ».
func TestSessionItemEmptyUpdatedAt(t *testing.T) {
	it := sessionItem(nil, storage.Session{ID: "x", Title: "T", Role: "worker"})
	if it.Label != "T" {
		t.Errorf("Label = %q, want %q", it.Label, "T")
	}
	if it.Value != "x" {
		t.Errorf("Value = %q, want %q", it.Value, "x")
	}
	if len(it.Sub) != 2 || it.Sub[1] != "id: x · worker" {
		t.Errorf("Sub = %+v, want Sub[1] = %q", it.Sub, "id: x · worker")
	}
}

// mustSessions возвращает список сессий или валит тест.
func mustSessions(t *testing.T, store *storage.Store) []storage.Session {
	t.Helper()
	sessions, err := store.ListSessions()
	if err != nil {
		t.Fatal(err)
	}
	return sessions
}
