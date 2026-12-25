package storage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSessionSettingsEntriesRoundTrip(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	s, err := store.CreateSession("Настройки", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	mustAddMessage(t, store, s.ID, "m1")

	mc, err := store.AddModelChange(s.ID, " OpenAI ", " gpt-4o ", " https://api.example.com ")
	if err != nil {
		t.Fatal(err)
	}
	if mc.Kind != "model_change" || mc.Provider != "openai" || mc.Model != "gpt-4o" ||
		mc.BaseURL != "https://api.example.com" || mc.ID == "" || mc.Timestamp == "" {
		t.Fatalf("model_change = %+v", mc)
	}
	tc, err := store.AddThinkingLevelChange(s.ID, " HIGH ")
	if err != nil {
		t.Fatal(err)
	}
	if tc.Kind != "thinking_level_change" || tc.Level != "high" {
		t.Fatalf("thinking_level_change = %+v", tc)
	}
	si, err := store.AddSessionInfo(s.ID, "  Сессия с именем  ")
	if err != nil {
		t.Fatal(err)
	}
	if si.Kind != "session_info" || si.Name != "Сессия с именем" {
		t.Fatalf("session_info = %+v", si)
	}
	if si.ParentID != tc.ID || mc.ParentID == "" {
		t.Fatalf("цепочка parent: mc=%q tc=%q si=%q", mc.ParentID, tc.ParentID, si.ParentID)
	}

	// сырой JSONL содержит поля всех трёх видов
	raw, _ := os.ReadFile(store.messagesFile(s.ID))
	text := string(raw)
	for _, want := range []string{
		`"type":"model_change"`,
		`"provider":"openai"`,
		`"model":"gpt-4o"`,
		`"base_url":"https://api.example.com"`,
		`"type":"thinking_level_change"`,
		`"level":"high"`,
		`"type":"session_info"`,
		`"name":"Сессия с именем"`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("сырой JSONL без %s:\n%s", want, text)
		}
	}

	all, err := store.GetEntries(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 4 {
		t.Fatalf("entries = %+v", all)
	}
	if all[1].Kind != "model_change" || all[1].Provider != "openai" || all[1].Model != "gpt-4o" ||
		all[1].BaseURL != "https://api.example.com" || all[1].ID != mc.ID || all[1].ParentID != all[0].ID {
		t.Fatalf("entry model_change = %+v", all[1])
	}
	if all[2].Kind != "thinking_level_change" || all[2].Level != "high" || all[2].ParentID != mc.ID {
		t.Fatalf("entry thinking = %+v", all[2])
	}
	if all[3].Kind != "session_info" || all[3].Name != "Сессия с именем" || all[3].ParentID != tc.ID {
		t.Fatalf("entry session_info = %+v", all[3])
	}
	branch, err := store.GetBranchEntries(s.ID)
	if err != nil || len(branch) != 4 || branch[1].Kind != "model_change" ||
		branch[2].Kind != "thinking_level_change" || branch[3].Kind != "session_info" {
		t.Fatalf("branch = %+v, %v", branch, err)
	}

	// проекция игнорирует новые виды записей
	msgs, err := store.GetMessages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if contents := messageContents(msgs); len(contents) != 1 || contents[0] != "m1" {
		t.Fatalf("messages = %v", contents)
	}

	// сообщение после новых записей цепляется к последней записи
	mustAddMessage(t, store, s.ID, "m2")
	all, _ = store.GetEntries(s.ID)
	if last := all[len(all)-1]; last.Kind != "message" || last.ParentID != si.ID {
		t.Fatalf("entries после m2 = %+v", all)
	}
	msgs, err = store.GetMessages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if contents := messageContents(msgs); len(contents) != 2 || contents[0] != "m1" || contents[1] != "m2" {
		t.Fatalf("messages после m2 = %v", contents)
	}

	// метки на новых записях работают
	if _, err := store.SetEntryLabel(s.ID, mc.ID, "модель"); err != nil {
		t.Fatal(err)
	}
	stored, _ := store.GetSession(s.ID)
	if stored.Labels[mc.ID] != "модель" {
		t.Fatalf("labels = %+v", stored.Labels)
	}
}

func TestActiveSessionSettingsBranchLocalAndLatest(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	s, err := store.CreateSession("Ветки настроек", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	mustAddMessage(t, store, s.ID, "m1")
	all, _ := store.GetEntries(s.ID)
	m1 := all[0]

	if _, err := store.AddModelChange(s.ID, "openai", "model-a", "https://a.example"); err != nil {
		t.Fatal(err)
	}
	thA, err := store.AddThinkingLevelChange(s.ID, "high")
	if err != nil {
		t.Fatal(err)
	}

	settings, err := store.ActiveSessionSettings(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !settings.HasModel || settings.Provider != "openai" || settings.Model != "model-a" ||
		settings.BaseURL != "https://a.example" || !settings.HasThinking || settings.ReasoningEffort != "high" {
		t.Fatalf("settings(A) = %+v", settings)
	}

	// ветка B от m1: другая модель и другой уровень
	if _, err := store.SetSessionLeaf(s.ID, m1.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddModelChange(s.ID, "anthropic", "model-b", "https://b.example"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddThinkingLevelChange(s.ID, "low"); err != nil {
		t.Fatal(err)
	}
	settings, err = store.ActiveSessionSettings(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !settings.HasModel || settings.Provider != "anthropic" || settings.Model != "model-b" ||
		settings.BaseURL != "https://b.example" || !settings.HasThinking || settings.ReasoningEffort != "low" {
		t.Fatalf("settings(B) = %+v", settings)
	}

	// возврат на ветку A
	if _, err := store.SetSessionLeaf(s.ID, thA.ID); err != nil {
		t.Fatal(err)
	}
	settings, err = store.ActiveSessionSettings(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if settings.Model != "model-a" || settings.ReasoningEffort != "high" || settings.Provider != "openai" {
		t.Fatalf("settings(A again) = %+v", settings)
	}

	// несколько изменений на одной ветке — побеждает последнее, включая сброс thinking в ""
	if _, err := store.AddModelChange(s.ID, "openai", "model-a2", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddThinkingLevelChange(s.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddModelChange(s.ID, "anthropic", "model-a3", "https://a3.example"); err != nil {
		t.Fatal(err)
	}
	settings, err = store.ActiveSessionSettings(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if settings.Model != "model-a3" || settings.Provider != "anthropic" ||
		settings.BaseURL != "https://a3.example" || !settings.HasThinking || settings.ReasoningEffort != "" {
		t.Fatalf("settings(last) = %+v", settings)
	}

	// ветка с единственным thinking "" — HasThinking=true, ReasoningEffort=""
	if _, err := store.SetSessionLeaf(s.ID, m1.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddThinkingLevelChange(s.ID, ""); err != nil {
		t.Fatal(err)
	}
	settings, err = store.ActiveSessionSettings(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if settings.HasModel || !settings.HasThinking || settings.ReasoningEffort != "" {
		t.Fatalf("settings(unset thinking) = %+v", settings)
	}
}

func TestSessionSettingsValidation(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	s, err := store.CreateSession("Проверка", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := store.AddModelChange(s.ID, "gemini", "m", ""); err == nil {
		t.Fatal("ожидалась ошибка для неизвестного провайдера")
	}
	if _, err := store.AddModelChange(s.ID, "openai", "   ", ""); err == nil {
		t.Fatal("ожидалась ошибка для пустой модели")
	}
	for _, bad := range []string{"ultra", "off", "none", "unset"} {
		if _, err := store.AddThinkingLevelChange(s.ID, bad); err == nil {
			t.Fatalf("ожидалась ошибка для недопустимого уровня %q", bad)
		}
	}
	for _, level := range []string{"minimal", "low", "medium", "high", "xhigh", "max"} {
		if _, err := store.AddThinkingLevelChange(s.ID, level); err != nil {
			t.Fatalf("уровень %q должен приниматься: %v", level, err)
		}
	}
	if _, err := store.AddSessionInfo(s.ID, "   "); err == nil {
		t.Fatal("ожидалась ошибка для пустого имени")
	}
	if _, err := store.AddSessionInfo(s.ID, strings.Repeat("я", 201)); err == nil {
		t.Fatal("ожидалась ошибка для слишком длинного имени")
	}
	longOK := strings.Repeat("я", 200)
	if _, err := store.AddSessionInfo(s.ID, longOK); err != nil {
		t.Fatalf("имя из 200 рун должно приниматься: %v", err)
	}
	stored, _ := store.GetSession(s.ID)
	if stored.Title != longOK {
		t.Fatalf("title = %q", stored.Title)
	}

	for name, fn := range map[string]func() error{
		"model": func() error { _, err := store.AddModelChange("missing", "openai", "m", ""); return err },
		"think": func() error { _, err := store.AddThinkingLevelChange("missing", "low"); return err },
		"info":  func() error { _, err := store.AddSessionInfo("missing", "x"); return err },
	} {
		if err := fn(); err == nil {
			t.Fatalf("%s: ожидалась ошибка для несуществующей сессии", name)
		}
	}
	settings, err := store.ActiveSessionSettings("missing")
	if err != nil || settings != (SessionSettings{}) {
		t.Fatalf("ActiveSessionSettings(missing) = %+v, %v", settings, err)
	}

	// AddSessionInfo обновляет Title сессии; base_url обрезается
	if _, err := store.AddSessionInfo(s.ID, "  Имя  "); err != nil {
		t.Fatal(err)
	}
	stored, _ = store.GetSession(s.ID)
	if stored.Title != "Имя" {
		t.Fatalf("title = %q", stored.Title)
	}
	mc, err := store.AddModelChange(s.ID, " Anthropic ", " claude ", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if mc.Provider != "anthropic" || mc.Model != "claude" || mc.BaseURL != "" {
		t.Fatalf("model_change = %+v", mc)
	}
}

func TestSessionSettingsForkClone(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	s, err := store.CreateSession("Исходная", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	mustAddMessage(t, store, s.ID, "m1")
	mc, err := store.AddModelChange(s.ID, "openai", "gpt-4o", "https://api.example.com")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddThinkingLevelChange(s.ID, "medium"); err != nil {
		t.Fatal(err)
	}
	si, err := store.AddSessionInfo(s.ID, "Переименована")
	if err != nil {
		t.Fatal(err)
	}
	mustAddMessage(t, store, s.ID, "m2")

	clone, err := store.CloneSession(s.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	cloneBranch, err := store.GetBranchEntries(clone.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(cloneBranch) != 5 {
		t.Fatalf("clone branch = %+v", cloneBranch)
	}
	if cloneBranch[1].Kind != "model_change" || cloneBranch[1].Provider != "openai" ||
		cloneBranch[1].Model != "gpt-4o" || cloneBranch[1].BaseURL != "https://api.example.com" {
		t.Fatalf("clone model_change = %+v", cloneBranch[1])
	}
	if cloneBranch[2].Kind != "thinking_level_change" || cloneBranch[2].Level != "medium" {
		t.Fatalf("clone thinking = %+v", cloneBranch[2])
	}
	if cloneBranch[3].Kind != "session_info" || cloneBranch[3].Name != "Переименована" {
		t.Fatalf("clone session_info = %+v", cloneBranch[3])
	}
	cs, err := store.ActiveSessionSettings(clone.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !cs.HasModel || cs.Provider != "openai" || cs.Model != "gpt-4o" ||
		cs.BaseURL != "https://api.example.com" || !cs.HasThinking || cs.ReasoningEffort != "medium" {
		t.Fatalf("clone settings = %+v", cs)
	}

	// fork до model_change: копируется только модель
	fork, err := store.ForkSession(s.ID, mc.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	forkBranch, err := store.GetBranchEntries(fork.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(forkBranch) != 2 || forkBranch[1].Kind != "model_change" || forkBranch[1].ID != mc.ID ||
		forkBranch[1].Provider != "openai" || forkBranch[1].Model != "gpt-4o" || forkBranch[1].BaseURL != "https://api.example.com" {
		t.Fatalf("fork branch = %+v", forkBranch)
	}
	fs, err := store.ActiveSessionSettings(fork.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !fs.HasModel || fs.Model != "gpt-4o" || fs.HasThinking {
		t.Fatalf("fork settings = %+v", fs)
	}

	// fork до session_info сохраняет имя в записи
	forkInfo, err := store.ForkSession(s.ID, si.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	fiBranch, _ := store.GetBranchEntries(forkInfo.ID)
	if len(fiBranch) != 4 || fiBranch[3].Kind != "session_info" || fiBranch[3].Name != "Переименована" {
		t.Fatalf("fork info branch = %+v", fiBranch)
	}
}
