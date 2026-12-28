package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"ares/internal/agent"
	"ares/internal/config"
	"ares/internal/llm"
	"ares/internal/settings"
)

func TestResolveWorkspaceAndTaskFileUseEnvLang(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	missing := filepath.Join(t.TempDir(), "nope")
	_, err := ResolveWorkspace(missing, map[string]string{"ARES_LANG": "ru"})
	if err == nil || !strings.Contains(err.Error(), "не найден") {
		t.Errorf("ResolveWorkspace с env ARES_LANG=ru: %v", err)
	}
	_, err = ResolveTaskFile(missing, "", "ru")
	if err == nil || !strings.Contains(err.Error(), "не найден") {
		t.Errorf("ResolveTaskFile с lang=ru: %v", err)
	}
	// пустой lang — язык процесса
	_, err = ResolveTaskFile(missing, "", "")
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("ResolveTaskFile с ARES_LANG=en: %v", err)
	}
}

func TestBuildToolsIncludesSkillReadAndTctxSettingsDir(t *testing.T) {
	found := false
	for _, tool := range BuildTools() {
		if tool.Name == "skill_read" {
			found = true
		}
	}
	if !found {
		t.Error("BuildTools должен включать skill_read")
	}
	root := t.TempDir()
	settings := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rt, err := New(Options{
		RootDir:     root,
		Workspace:   root,
		SettingsDir: settings,
		Env: map[string]string{
			"ARES_LANG":     "en",
			"ARES_DATA_DIR": filepath.Join(t.TempDir(), "data"),
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if rt.Tctx.SettingsDir != settings {
		t.Errorf("Tctx.SettingsDir = %q, want %q", rt.Tctx.SettingsDir, settings)
	}
}

func TestPrepareRunPersistsInitialWorkspace(t *testing.T) {
	root := t.TempDir()
	ws := t.TempDir()
	other := t.TempDir()
	settings := t.TempDir()
	rt, err := New(Options{
		RootDir:     root,
		Workspace:   ws,
		SettingsDir: settings,
		Env: map[string]string{
			"ARES_LANG":     "en",
			"ARES_DATA_DIR": filepath.Join(t.TempDir(), "data"),
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	prepared, err := rt.PrepareRun("", "hello", "manual", "", "", nil)
	if err != nil {
		t.Fatalf("PrepareRun new: %v", err)
	}
	if len(prepared.Session.Workspaces) != 1 || !SamePath(prepared.Session.Workspaces[0], ws) {
		t.Errorf("prepared.Session.Workspaces = %v, want [%s]", prepared.Session.Workspaces, ws)
	}
	stored, err := rt.Storage.GetSession(prepared.Session.ID)
	if err != nil || stored == nil {
		t.Fatalf("GetSession: %v, %v", stored, err)
	}
	if len(stored.Workspaces) != 1 || !SamePath(stored.Workspaces[0], ws) {
		t.Errorf("stored.Workspaces = %v, want [%s]", stored.Workspaces, ws)
	}

	// существующая сессия сохраняет свои ссылки на workspace
	if _, err := rt.Storage.SetSessionWorkspaces(prepared.Session.ID, []string{other}); err != nil {
		t.Fatalf("SetSessionWorkspaces: %v", err)
	}
	again, err := rt.PrepareRun(prepared.Session.ID, "more", "manual", "", "", nil)
	if err != nil {
		t.Fatalf("PrepareRun existing: %v", err)
	}
	if len(again.Session.Workspaces) != 1 || !SamePath(again.Session.Workspaces[0], other) {
		t.Errorf("existing session Workspaces = %v, want [%s]", again.Session.Workspaces, other)
	}
	stored, _ = rt.Storage.GetSession(prepared.Session.ID)
	if stored == nil || len(stored.Workspaces) != 1 || !SamePath(stored.Workspaces[0], other) {
		t.Errorf("existing stored.Workspaces = %+v, want [%s]", stored, other)
	}
}

func TestNewWorkspaceExplicitFlag(t *testing.T) {
	root := t.TempDir()
	wsFlag := t.TempDir()
	wsEnv := t.TempDir()
	baseEnv := func(extra map[string]string) map[string]string {
		env := map[string]string{
			"ARES_LANG":     "en",
			"ARES_DATA_DIR": filepath.Join(t.TempDir(), "data"),
		}
		for k, v := range extra {
			env[k] = v
		}
		return env
	}
	// явный --workspace
	rt, err := New(Options{RootDir: root, Workspace: wsFlag, SettingsDir: t.TempDir(), Env: baseEnv(nil)})
	if err != nil {
		t.Fatalf("New(--workspace): %v", err)
	}
	if !rt.Tctx.WorkspaceExplicit {
		t.Error("Tctx.WorkspaceExplicit должен быть true при явном Options.Workspace")
	}
	if !SamePath(rt.Workspace, wsFlag) {
		t.Errorf("rt.Workspace = %q, want %q", rt.Workspace, wsFlag)
	}
	// явный ARES_WORKSPACE из env
	rt, err = New(Options{RootDir: root, SettingsDir: t.TempDir(), Env: baseEnv(map[string]string{"ARES_WORKSPACE": wsEnv})})
	if err != nil {
		t.Fatalf("New(ARES_WORKSPACE): %v", err)
	}
	if !rt.Tctx.WorkspaceExplicit {
		t.Error("Tctx.WorkspaceExplicit должен быть true при ARES_WORKSPACE в env")
	}
	if !SamePath(rt.Workspace, wsEnv) {
		t.Errorf("rt.Workspace = %q, want %q", rt.Workspace, wsEnv)
	}
	// неявный workspace (cwd)
	rt, err = New(Options{RootDir: root, SettingsDir: t.TempDir(), Env: baseEnv(nil)})
	if err != nil {
		t.Fatalf("New(default): %v", err)
	}
	if rt.Tctx.WorkspaceExplicit {
		t.Error("Tctx.WorkspaceExplicit должен быть false без --workspace/ARES_WORKSPACE")
	}
}

func isolateProcessEnv(t *testing.T, keys ...string) {
	t.Helper()
	keys = append(keys, "ARES_AGENTS_FILE")
	for _, k := range keys {
		t.Setenv(k, "")
		if err := os.Unsetenv(k); err != nil {
			t.Fatalf("Unsetenv(%s): %v", k, err)
		}
	}
}

func TestPersistSettingsUpdatesDBEnvAndRoles(t *testing.T) {
	isolateProcessEnv(t,
		"AI_API_KEY", "ARES_API_KEY", "ARES_PROVIDER", "ARES_MODEL",
		"ARES_BASE_URL", "ARES_REASONING_EFFORT", "ARES_LANG", "ARES_DATA_DIR",
		"ARES_AGENTS_FILE", "ARES_ROLES_FILE",
	)
	root := t.TempDir()
	ws := t.TempDir()
	settingsDir := t.TempDir()
	dataDir := filepath.Join(t.TempDir(), "data")
	t.Setenv("ARES_DATA_DIR", dataDir)
	rt, err := New(Options{
		RootDir:     root,
		Workspace:   ws,
		SettingsDir: settingsDir,
		Env:         map[string]string{"ARES_LANG": "en", "ARES_DATA_DIR": dataDir},
		LLMFactory:  func(agent.RoleName, string) agent.LlmLike { return nil },
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	origDataDir := rt.Tctx.DataDir
	updates := map[string]string{
		"ARES_MODEL":            "gpt-4o-mini",
		"ARES_PROVIDER":         "openai",
		"ARES_BASE_URL":         "https://api.openai.com/v1",
		"AI_API_KEY":            "sk-test",
		"ARES_REASONING_EFFORT": "high",
	}
	if err := rt.PersistSettings(updates, nil); err != nil {
		t.Fatalf("PersistSettings(updates): %v", err)
	}
	db, err := settings.Open(config.SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatalf("settings.Open: %v", err)
	}
	defer db.Close()
	for k, want := range updates {
		got, ok, err := db.Get(k)
		if err != nil || !ok || got != want {
			t.Errorf("DB[%s] = %q, ok=%v, err=%v; want %q", k, got, ok, err, want)
		}
		if got := os.Getenv(k); got != want {
			t.Errorf("os.Getenv(%s) = %q, want %q", k, got, want)
		}
		if got := config.OSEnv()[k]; got != want {
			t.Errorf("config.OSEnv()[%s] = %q, want %q", k, got, want)
		}
		if got := rt.Env[k]; got != want {
			t.Errorf("rt.Env[%s] = %q, want %q", k, got, want)
		}
	}
	if rt.Config.Model != "gpt-4o-mini" || rt.Config.Provider != "openai" ||
		rt.Config.BaseURL != "https://api.openai.com/v1" || rt.Config.APIKey != "sk-test" ||
		rt.Config.ReasoningEffort != "high" {
		t.Errorf("rt.Config = %+v", rt.Config)
	}
	primary := rt.Roles.PrimaryRole()
	if primary == nil {
		t.Fatal("PrimaryRole() = nil")
	}
	if primary.Provider != "openai" || primary.Model != "gpt-4o-mini" ||
		primary.BaseURL != "https://api.openai.com/v1" || primary.APIKey != "sk-test" ||
		primary.ReasoningEffort != "high" {
		t.Errorf("primary = %+v", primary)
	}
	if rt.Primary != rt.Roles.Primary {
		t.Errorf("rt.Primary = %q, want %q", rt.Primary, rt.Roles.Primary)
	}
	if rt.Tctx.DataDir != origDataDir {
		t.Errorf("Tctx.DataDir изменился: %q -> %q", origDataDir, rt.Tctx.DataDir)
	}
	if rt.llmFactory == nil {
		t.Error("llmFactory сброшен PersistSettings")
	}

	// Удаление: строки БД, env и значения ролей очищаются.
	if err := rt.PersistSettings(nil, []string{"ARES_REASONING_EFFORT", "ARES_MODEL"}); err != nil {
		t.Fatalf("PersistSettings(deletes): %v", err)
	}
	for _, k := range []string{"ARES_REASONING_EFFORT", "ARES_MODEL"} {
		if _, ok, err := db.Get(k); err != nil || ok {
			t.Errorf("DB[%s] после удаления: ok=%v err=%v", k, ok, err)
		}
		if _, exists := os.LookupEnv(k); exists {
			t.Errorf("env %s должен быть удалён", k)
		}
		if _, exists := rt.Env[k]; exists {
			t.Errorf("rt.Env[%s] должен быть удалён", k)
		}
	}
	if rt.Config.ReasoningEffort != "" || rt.Config.Model != "deepseek-flash" {
		t.Errorf("Config после удаления: effort=%q model=%q", rt.Config.ReasoningEffort, rt.Config.Model)
	}
	primary = rt.Roles.PrimaryRole()
	if primary.Model != "deepseek-flash" || primary.ReasoningEffort != "" {
		t.Errorf("primary после удаления: model=%q effort=%q", primary.Model, primary.ReasoningEffort)
	}
	// API-ключ остался в базе и роли.
	if rt.Config.APIKey != "sk-test" || primary.APIKey != "sk-test" {
		t.Errorf("APIKey после удаления других ключей: cfg=%q role=%q", rt.Config.APIKey, primary.APIKey)
	}
}

func TestPersistSettingsNilEnv(t *testing.T) {
	isolateProcessEnv(t, "ARES_MODEL")
	rt := &Runtime{SettingsDir: t.TempDir(), Tools: BuildTools()}
	if err := rt.PersistSettings(map[string]string{"ARES_MODEL": "m1"}, nil); err != nil {
		t.Fatalf("PersistSettings(update): %v", err)
	}
	if rt.Config.Model != "m1" {
		t.Errorf("Config.Model = %q, want m1", rt.Config.Model)
	}
	if rt.Env != nil {
		t.Errorf("Env должен остаться nil: %v", rt.Env)
	}
	if err := rt.PersistSettings(nil, []string{"ARES_MODEL"}); err != nil {
		t.Fatalf("PersistSettings(delete): %v", err)
	}
	if _, exists := os.LookupEnv("ARES_MODEL"); exists {
		t.Error("ARES_MODEL должен быть удалён из env")
	}
}

func TestPersistSettingsMergesCustomEnv(t *testing.T) {
	isolateProcessEnv(t,
		"ARES_LANG", "ARES_DATA_DIR", "ARES_MODEL", "ARES_PROVIDER",
		"ARES_BASE_URL", "AI_API_KEY", "ARES_REASONING_EFFORT",
		"ARES_AGENTS_FILE", "ARES_ROLES_FILE",
	)
	root := t.TempDir()
	ws := t.TempDir()
	settingsDir := t.TempDir()
	dataDir := filepath.Join(t.TempDir(), "data")
	rt, err := New(Options{
		RootDir:     root,
		Workspace:   ws,
		SettingsDir: settingsDir,
		Env:         map[string]string{"ARES_LANG": "ru", "ARES_DATA_DIR": dataDir},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if rt.Config.Lang != "ru" || rt.Config.DataDir != filepath.Clean(dataDir) {
		t.Fatalf("New: Lang=%q DataDir=%q", rt.Config.Lang, rt.Config.DataDir)
	}
	if err := rt.PersistSettings(map[string]string{"ARES_MODEL": "m-env"}, nil); err != nil {
		t.Fatalf("PersistSettings: %v", err)
	}
	if rt.Config.Lang != "ru" {
		t.Errorf("Lang после reload = %q, want ru (из r.Env)", rt.Config.Lang)
	}
	if rt.Config.DataDir != filepath.Clean(dataDir) {
		t.Errorf("DataDir после reload = %q, want %q", rt.Config.DataDir, filepath.Clean(dataDir))
	}
	if rt.Config.Model != "m-env" || rt.Roles.PrimaryRole().Model != "m-env" {
		t.Errorf("Model: cfg=%q primary=%q, want m-env", rt.Config.Model, rt.Roles.PrimaryRole().Model)
	}
	if _, exists := os.LookupEnv("ARES_LANG"); exists {
		t.Error("ARES_LANG из r.Env не должен экспортироваться в process env")
	}

	// process env важнее r.Env
	t.Setenv("ARES_LANG", "en")
	if err := rt.PersistSettings(map[string]string{"ARES_MODEL": "m2"}, nil); err != nil {
		t.Fatalf("PersistSettings(process wins): %v", err)
	}
	if rt.Config.Lang != "en" {
		t.Errorf("Lang = %q, want en (process env важнее r.Env)", rt.Config.Lang)
	}
}

func TestPersistSettingsEmptySettingsDir(t *testing.T) {
	isolateProcessEnv(t, "ARES_MODEL")
	dir := t.TempDir()
	t.Chdir(dir)
	for _, settingsDir := range []string{"", "   "} {
		rt := &Runtime{SettingsDir: settingsDir, Tools: BuildTools()}
		if err := rt.PersistSettings(map[string]string{"ARES_MODEL": "m1"}, nil); err == nil {
			t.Fatalf("PersistSettings(SettingsDir=%q) должен вернуть ошибку", settingsDir)
		}
		if _, err := os.Stat(filepath.Join(dir, "ares.db")); !os.IsNotExist(err) {
			t.Fatalf("ares.db не должен создаваться в cwd: %v", err)
		}
		if _, exists := os.LookupEnv("ARES_MODEL"); exists {
			t.Error("ARES_MODEL не должен меняться при ошибке")
		}
	}
}

func TestPersistSettingsInvalidRolesLeavesNoPartialState(t *testing.T) {
	isolateProcessEnv(t,
		"ARES_MODEL", "ARES_PROVIDER", "ARES_BASE_URL", "AI_API_KEY", "ARES_REASONING_EFFORT",
		"ARES_LANG", "ARES_DATA_DIR", "ARES_LLM_TIMEOUT", "ARES_ROLES_FILE", "ARES_AGENTS_FILE",
	)
	root := t.TempDir()
	ws := t.TempDir()
	settingsDir := t.TempDir()
	dataDir := filepath.Join(t.TempDir(), "data")
	rt, err := New(Options{
		RootDir:     root,
		Workspace:   ws,
		SettingsDir: settingsDir,
		Env:         map[string]string{"ARES_LANG": "en", "ARES_DATA_DIR": dataDir},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	cfgBefore := rt.Config
	rolesBefore := rt.Roles
	primaryBefore := rt.Primary
	envBefore := map[string]string{}
	for k, v := range rt.Env {
		envBefore[k] = v
	}

	// Невалидное значение из updates отсеивается до записи в БД/env.
	if err := rt.PersistSettings(map[string]string{"ARES_LLM_TIMEOUT": "bad"}, nil); err == nil {
		t.Fatal("PersistSettings с невалидным ARES_LLM_TIMEOUT должен вернуть ошибку")
	}
	if _, err := os.Stat(config.SettingsDBPath(settingsDir)); !os.IsNotExist(err) {
		t.Errorf("БД не должна создаваться при ошибке валидации: %v", err)
	}
	if _, exists := os.LookupEnv("ARES_LLM_TIMEOUT"); exists {
		t.Error("ARES_LLM_TIMEOUT не должен попасть в process env")
	}

	// Битый roles.json через ARES_ROLES_FILE в r.Env.
	broken := filepath.Join(t.TempDir(), "roles.json")
	if err := os.WriteFile(broken, []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	rt.Env["ARES_ROLES_FILE"] = broken
	secret := "sk-secret-value"
	err = rt.PersistSettings(map[string]string{"ARES_MODEL": "new-model", "AI_API_KEY": secret}, nil)
	if err == nil {
		t.Fatal("PersistSettings с битым roles.json должен вернуть ошибку")
	}
	if strings.Contains(err.Error(), secret) {
		t.Errorf("ошибка содержит API-ключ: %v", err)
	}
	if _, err := os.Stat(config.SettingsDBPath(settingsDir)); !os.IsNotExist(err) {
		t.Errorf("БД не должна создаваться при ошибке roles.Load: %v", err)
	}
	for _, k := range []string{"ARES_MODEL", "AI_API_KEY"} {
		if _, exists := os.LookupEnv(k); exists {
			t.Errorf("%s не должен попасть в process env при ошибке", k)
		}
	}
	if !reflect.DeepEqual(rt.Config, cfgBefore) {
		t.Errorf("Config изменился при ошибке: %+v -> %+v", cfgBefore, rt.Config)
	}
	if rt.Roles != rolesBefore || rt.Primary != primaryBefore {
		t.Errorf("Roles/Primary изменились при ошибке: %q -> %q", primaryBefore, rt.Primary)
	}
	for k, v := range envBefore {
		if got, ok := rt.Env[k]; !ok || got != v {
			t.Errorf("rt.Env[%s] изменился: %q -> %q (ok=%v)", k, v, got, ok)
		}
	}
	if _, exists := rt.Env["ARES_MODEL"]; exists {
		t.Error("rt.Env[ARES_MODEL] не должен меняться при ошибке")
	}
	if _, exists := rt.Env["AI_API_KEY"]; exists {
		t.Error("rt.Env[AI_API_KEY] не должен меняться при ошибке")
	}
}

func TestPersistSettingsRollsBackEnvOnDBError(t *testing.T) {
	isolateProcessEnv(t,
		"ARES_LANG", "ARES_DATA_DIR", "ARES_MODEL", "ARES_PROVIDER",
		"ARES_BASE_URL", "AI_API_KEY", "ARES_REASONING_EFFORT",
		"ARES_AGENTS_FILE", "ARES_ROLES_FILE",
	)
	t.Setenv("ARES_MODEL", "old-model")
	root := t.TempDir()
	ws := t.TempDir()
	settingsDir := t.TempDir()
	dataDir := filepath.Join(t.TempDir(), "data")
	rt, err := New(Options{
		RootDir:     root,
		Workspace:   ws,
		SettingsDir: settingsDir,
		Env: map[string]string{
			"ARES_LANG":     "en",
			"ARES_DATA_DIR": dataDir,
			"ARES_MODEL":    "old-model",
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	cfgBefore := rt.Config
	rolesBefore := rt.Roles
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	rt.SettingsDir = filepath.Join(blocker, "nested")
	if err := rt.PersistSettings(map[string]string{"ARES_MODEL": "new-model", "AI_API_KEY": "sk-new"}, nil); err == nil {
		t.Fatal("PersistSettings должен вернуть ошибку открытия БД")
	}
	if got := os.Getenv("ARES_MODEL"); got != "old-model" {
		t.Errorf("ARES_MODEL в process env = %q, want old-model (откат)", got)
	}
	if _, exists := os.LookupEnv("AI_API_KEY"); exists {
		t.Error("AI_API_KEY должен быть убран из process env при откате")
	}
	if got := rt.Env["ARES_MODEL"]; got != "old-model" {
		t.Errorf("rt.Env[ARES_MODEL] = %q, want old-model", got)
	}
	if _, exists := rt.Env["AI_API_KEY"]; exists {
		t.Error("rt.Env[AI_API_KEY] должен быть убран при откате")
	}
	if !reflect.DeepEqual(rt.Config, cfgBefore) {
		t.Errorf("Config изменился при ошибке БД: %+v -> %+v", cfgBefore, rt.Config)
	}
	if rt.Roles != rolesBefore {
		t.Error("Roles изменились при ошибке БД")
	}
}

func TestPersistSettingsUpdateWinsOverDelete(t *testing.T) {
	isolateProcessEnv(t, "ARES_LANG", "ARES_DATA_DIR", "ARES_MODEL")
	root := t.TempDir()
	ws := t.TempDir()
	settingsDir := t.TempDir()
	rt, err := New(Options{
		RootDir:     root,
		Workspace:   ws,
		SettingsDir: settingsDir,
		Env: map[string]string{
			"ARES_LANG":     "en",
			"ARES_DATA_DIR": filepath.Join(t.TempDir(), "data"),
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := rt.PersistSettings(map[string]string{"ARES_MODEL": "m-update"}, []string{"ARES_MODEL"}); err != nil {
		t.Fatalf("PersistSettings: %v", err)
	}
	db, err := settings.Open(config.SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if got, ok, err := db.Get("ARES_MODEL"); err != nil || !ok || got != "m-update" {
		t.Errorf("DB[ARES_MODEL] = %q, ok=%v, err=%v; want m-update", got, ok, err)
	}
	if got := os.Getenv("ARES_MODEL"); got != "m-update" {
		t.Errorf("os.Getenv(ARES_MODEL) = %q, want m-update", got)
	}
	if got := rt.Env["ARES_MODEL"]; got != "m-update" {
		t.Errorf("rt.Env[ARES_MODEL] = %q, want m-update", got)
	}
	if rt.Config.Model != "m-update" || rt.Roles.PrimaryRole().Model != "m-update" {
		t.Errorf("Model: cfg=%q primary=%q, want m-update", rt.Config.Model, rt.Roles.PrimaryRole().Model)
	}
}

func TestNewLocalizedErrorsUseConfigLang(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARES_LANG", "en")
	env := map[string]string{
		"ARES_LANG":     "ru",
		"ARES_DATA_DIR": filepath.Join(t.TempDir(), "data"),
	}
	_, err := New(Options{RootDir: root, Workspace: filepath.Join(t.TempDir(), "nope"), Env: env})
	if err == nil || !strings.Contains(err.Error(), "не найден") {
		t.Errorf("app.New должен использовать ARES_LANG из Env (ru): %v", err)
	}
}

// TestContextWindowForPriority: окно провайдера (кэш) > явный ARES_CONTEXT_WINDOW > 128000;
// при ARES_MODEL_CONTEXT_DETECT=0 кэш не используется.
func TestContextWindowForPriority(t *testing.T) {
	llm.ResetModelContextCache()
	t.Cleanup(llm.ResetModelContextCache)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"big-model","context_length":1000000}]}`))
	}))
	t.Cleanup(srv.Close)
	if w, ok := llm.DetectModelContextWindow(context.Background(), srv.Client(), "openai", srv.URL, "", "big-model", 2*time.Second); !ok || w != 1000000 {
		t.Fatalf("DetectModelContextWindow = (%d,%v)", w, ok)
	}

	newRT := func(t *testing.T, extra map[string]string) *Runtime {
		t.Helper()
		env := map[string]string{
			"ARES_LANG":     "en",
			"ARES_DATA_DIR": filepath.Join(t.TempDir(), "data"),
			"ARES_PROVIDER": "openai",
			"ARES_MODEL":    "big-model",
			"ARES_BASE_URL": srv.URL,
		}
		for k, v := range extra {
			env[k] = v
		}
		rt, err := New(Options{RootDir: t.TempDir(), Workspace: t.TempDir(), SettingsDir: t.TempDir(), Env: env})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		return rt
	}

	rt := newRT(t, map[string]string{"ARES_CONTEXT_WINDOW": "64000"})
	if w, ok := rt.ContextWindowFor(rt.Primary, ""); !ok || w != 1000000 {
		t.Errorf("provider + explicit: (%d,%v), want (1000000,true)", w, ok)
	}

	llm.ResetModelContextCache()
	if w, ok := rt.ContextWindowFor(rt.Primary, ""); !ok || w != 64000 {
		t.Errorf("no cache + explicit: (%d,%v), want (64000,true)", w, ok)
	}

	rtDefault := newRT(t, nil)
	if w, ok := rtDefault.ContextWindowFor(rtDefault.Primary, ""); !ok || w != config.DefaultContextWindow {
		t.Errorf("no cache + no explicit: (%d,%v), want (%d,true)", w, ok, config.DefaultContextWindow)
	}

	if w, ok := llm.DetectModelContextWindow(context.Background(), srv.Client(), "openai", srv.URL, "", "big-model", 2*time.Second); !ok || w != 1000000 {
		t.Fatalf("DetectModelContextWindow reseed = (%d,%v)", w, ok)
	}
	rtOff := newRT(t, map[string]string{"ARES_CONTEXT_WINDOW": "64000", "ARES_MODEL_CONTEXT_DETECT": "0"})
	if w, ok := rtOff.ContextWindowFor(rtOff.Primary, ""); !ok || w != 64000 {
		t.Errorf("detect off + explicit: (%d,%v), want (64000,true)", w, ok)
	}
}

// TestContextWindowForPresets: окно контекста из справочника моделей (встроенные пресеты +
// models.json), когда провайдер его не сообщает; явный ARES_CONTEXT_WINDOW и закэшированный
// детект важнее справочника; при ARES_MODEL_CONTEXT_DETECT=0 детект игнорируется, справочник работает.
func TestContextWindowForPresets(t *testing.T) {
	llm.ResetModelContextCache()
	t.Cleanup(llm.ResetModelContextCache)

	newRT := func(t *testing.T, extra map[string]string, modelsJSON string) *Runtime {
		t.Helper()
		settingsDir := t.TempDir()
		if modelsJSON != "" {
			if err := os.WriteFile(filepath.Join(settingsDir, "models.json"), []byte(modelsJSON), 0o600); err != nil {
				t.Fatalf("write models.json: %v", err)
			}
		}
		env := map[string]string{
			"ARES_LANG":     "en",
			"ARES_DATA_DIR": filepath.Join(t.TempDir(), "data"),
			"ARES_PROVIDER": "openai",
			"ARES_BASE_URL": "https://api.deepseek.com",
			"ARES_MODEL":    "deepseek-flash",
		}
		for k, v := range extra {
			env[k] = v
		}
		rt, err := New(Options{RootDir: t.TempDir(), Workspace: t.TempDir(), SettingsDir: settingsDir, Env: env})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		return rt
	}

	rt := newRT(t, nil, "")
	if want, ok := rt.PresetContextWindow("openai", "https://api.deepseek.com", "deepseek-flash"); !ok || want != 1048576 {
		t.Errorf("PresetContextWindow(deepseek-flash) = (%d,%v), want (1048576,true)", want, ok)
	}
	if want, ok := rt.PresetContextWindow("openai", "https://api.deepseek.com", "deepseek-v4-pro"); !ok || want != 1048576 {
		t.Errorf("PresetContextWindow(deepseek-v4-pro) = (%d,%v), want (1048576,true)", want, ok)
	}
	if w, ok := rt.ContextWindowFor(rt.Primary, ""); !ok || w != 1048576 {
		t.Errorf("пресет deepseek-flash: (%d,%v), want (1048576,true)", w, ok)
	}

	// Явный ARES_CONTEXT_WINDOW важнее справочника моделей.
	rtExplicit := newRT(t, map[string]string{"ARES_CONTEXT_WINDOW": "64000"}, "")
	if w, ok := rtExplicit.ContextWindowFor(rtExplicit.Primary, ""); !ok || w != 64000 {
		t.Errorf("явный ARES_CONTEXT_WINDOW: (%d,%v), want (64000,true)", w, ok)
	}

	// ARES_MODEL_CONTEXT_DETECT=0: провайдера не опрашиваем, но справочник работает.
	rtOff := newRT(t, map[string]string{"ARES_MODEL_CONTEXT_DETECT": "0"}, "")
	if w, ok := rtOff.ContextWindowFor(rtOff.Primary, ""); !ok || w != 1048576 {
		t.Errorf("detect off + пресет: (%d,%v), want (1048576,true)", w, ok)
	}

	// models.json: окно модели кастомного провайдера учитывается.
	rtCustom := newRT(t, map[string]string{
		"ARES_BASE_URL": "https://acme.example/v1",
		"ARES_MODEL":    "a1",
	}, `{"providers": {"acme": {"baseUrl": "https://acme.example/v1", "models": [{"id": "a1", "context": 777000}]}}}`)
	if w, ok := rtCustom.ContextWindowFor(rtCustom.Primary, ""); !ok || w != 777000 {
		t.Errorf("models.json context: (%d,%v), want (777000,true)", w, ok)
	}

	// Закэшированный детект провайдера важнее и явного ARES_CONTEXT_WINDOW, и справочника.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"x-model","context_length":2000000}]}`))
	}))
	t.Cleanup(srv.Close)
	modelsJSON := `{"providers": {"acme": {"baseUrl": "` + srv.URL + `", "models": [{"id": "x-model", "context": 500000}]}}}`
	rtDetect := newRT(t, map[string]string{
		"ARES_CONTEXT_WINDOW": "64000",
		"ARES_BASE_URL":       srv.URL,
		"ARES_MODEL":          "x-model",
	}, modelsJSON)
	if w, ok := rtDetect.ContextWindowFor(rtDetect.Primary, ""); !ok || w != 64000 {
		t.Errorf("без кэша детекта: (%d,%v), want (64000,true)", w, ok)
	}
	llm.ResetModelContextCache()
	if w, ok := llm.DetectModelContextWindow(context.Background(), srv.Client(), "openai", srv.URL, "", "x-model", 2*time.Second); !ok || w != 2000000 {
		t.Fatalf("DetectModelContextWindow = (%d,%v), want (2000000,true)", w, ok)
	}
	if w, ok := rtDetect.ContextWindowFor(rtDetect.Primary, ""); !ok || w != 2000000 {
		t.Errorf("кэш детекта важнее явного и справочника: (%d,%v), want (2000000,true)", w, ok)
	}
	rtDetectOff := newRT(t, map[string]string{
		"ARES_CONTEXT_WINDOW":       "64000",
		"ARES_MODEL_CONTEXT_DETECT": "0",
		"ARES_BASE_URL":             srv.URL,
		"ARES_MODEL":                "x-model",
	}, modelsJSON)
	if w, ok := rtDetectOff.ContextWindowFor(rtDetectOff.Primary, ""); !ok || w != 64000 {
		t.Errorf("detect off + явный: (%d,%v), want (64000,true)", w, ok)
	}
}
