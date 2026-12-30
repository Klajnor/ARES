package config

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"ares/internal/settings"
)

// writeGoMod создаёт go.mod с указанным модулем в dir.
func writeGoMod(t *testing.T, dir, module string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "module " + module + "\n\ngo 1.24\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// makeLegacyRepo создаёт каталог-репозиторий ARES со старыми настройками.
func makeLegacyRepo(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "repo")
	writeGoMod(t, root, "ares")
	files := map[string]string{
		".env":                           "ARES_MODEL=from-root\n",
		"roles.json":                     `{"primary":"worker"}`,
		"data":                           "",
		filepath.Join("data", "top.txt"): "top",
		filepath.Join("data", "nested", "inner.txt"):         "inner",
		filepath.Join("data", "nested", "deeper", "leaf.md"): "leaf",
	}
	for rel, content := range files {
		path := filepath.Join(root, rel)
		if content == "" {
			if err := os.MkdirAll(path, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// assertNoAdoptResidue проверяет, что в dir не осталось временных путей переноса
// (.adopt-….tmp), которые могли бы выглядеть как перенесённый элемент.
func assertNoAdoptResidue(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return
		}
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.Contains(entry.Name(), ".adopt-") {
			t.Errorf("остался временный путь переноса: %s", filepath.Join(dir, entry.Name()))
		}
	}
}

func TestDefaultSettingsDirAresHome(t *testing.T) {
	abs := filepath.Join(t.TempDir(), "custom-home")
	if got := DefaultSettingsDir(map[string]string{"ARES_HOME": abs}); got != abs {
		t.Errorf("ARES_HOME (абсолютный): %q, want %q", got, abs)
	}
	// Пробелы вокруг значения игнорируются.
	if got := DefaultSettingsDir(map[string]string{"ARES_HOME": "  " + abs + "  "}); got != abs {
		t.Errorf("ARES_HOME с пробелами: %q, want %q", got, abs)
	}
	// Относительный путь приводится к абсолютному.
	want, err := filepath.Abs(filepath.Join("testdata", "rel-home"))
	if err != nil {
		t.Fatal(err)
	}
	got := DefaultSettingsDir(map[string]string{"ARES_HOME": filepath.Join("testdata", "rel-home")})
	if !filepath.IsAbs(got) {
		t.Errorf("относительный ARES_HOME должен стать абсолютным: %q", got)
	}
	if got != want {
		t.Errorf("относительный ARES_HOME: %q, want %q", got, want)
	}
}

func TestDefaultSettingsDirHomeFallback(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skip("домашний каталог недоступен")
	}
	want := filepath.Join(home, SettingsDirName)
	for _, env := range []map[string]string{
		nil,
		{},
		{"ARES_HOME": "   "},
	} {
		if got := DefaultSettingsDir(env); got != want {
			t.Errorf("DefaultSettingsDir(%v) = %q, want %q", env, got, want)
		}
	}
	// Функция чистая: состояние каталога настроек до/после вызова не меняется.
	_, beforeErr := os.Stat(want)
	_ = DefaultSettingsDir(nil)
	_, afterErr := os.Stat(want)
	if (beforeErr == nil) != (afterErr == nil) {
		t.Errorf("DefaultSettingsDir изменила состояние диска: %v → %v", beforeErr, afterErr)
	}
}

func TestDefaultSettingsDirDoesNotCreateDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "not-created", "ares-home")
	if got := DefaultSettingsDir(map[string]string{"ARES_HOME": dir}); got != dir {
		t.Fatalf("DefaultSettingsDir = %q, want %q", got, dir)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("DefaultSettingsDir не должна создавать каталог: err=%v", err)
	}
	if _, err := os.Stat(filepath.Dir(dir)); !os.IsNotExist(err) {
		t.Errorf("DefaultSettingsDir не должна создавать родительские каталоги: err=%v", err)
	}
}

func TestSettingsDirUsesDefault(t *testing.T) {
	root := filepath.Join(t.TempDir(), "repo")
	home := filepath.Join(t.TempDir(), "ares-home")
	env := map[string]string{"ARES_HOME": home}
	if got, want := SettingsDir(root, env), DefaultSettingsDir(env); got != want || got != home {
		t.Errorf("SettingsDir = %q, want %q (root %q)", got, want, root)
	}
	// Фолбэк на rootDir имеет смысл только когда домашний каталог не определяется.
	if DefaultSettingsDir(map[string]string{}) == "" {
		if got := SettingsDir(root, map[string]string{}); got != root {
			t.Errorf("фолбэк SettingsDir = %q, want %q", got, root)
		}
	}
}

func TestIsRepoDir(t *testing.T) {
	base := t.TempDir()
	aresRepo := filepath.Join(base, "ares-repo")
	writeGoMod(t, aresRepo, "ares")
	otherRepo := filepath.Join(base, "other-repo")
	writeGoMod(t, otherRepo, "example.com/other")
	noGoMod := filepath.Join(base, "empty")
	if err := os.MkdirAll(noGoMod, 0o755); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		dir  string
		want bool
	}{
		{"module ares", aresRepo, true},
		{"другой модуль", otherRepo, false},
		{"нет go.mod", noGoMod, false},
		{"нет каталога", filepath.Join(base, "missing"), false},
		{"пустой путь", "", false},
		{"пробелы", "   ", false},
	}
	for _, tc := range cases {
		if got := IsRepoDir(tc.dir); got != tc.want {
			t.Errorf("%s (%q): IsRepoDir = %v, want %v", tc.name, tc.dir, got, tc.want)
		}
	}
}

func TestAdoptLegacySettingsCopiesMissingItems(t *testing.T) {
	root := makeLegacyRepo(t)
	settingsDir := filepath.Join(t.TempDir(), "settings")

	adopted, err := AdoptLegacySettings(settingsDir, root)
	if err != nil {
		t.Fatalf("AdoptLegacySettings: %v", err)
	}
	if want := []string{".env", "roles.json", "data"}; !reflect.DeepEqual(adopted, want) {
		t.Fatalf("adopted = %v, want %v", adopted, want)
	}

	copied := map[string]string{
		".env":                           "ARES_MODEL=from-root\n",
		"roles.json":                     `{"primary":"worker"}`,
		filepath.Join("data", "top.txt"): "top",
		filepath.Join("data", "nested", "inner.txt"):         "inner",
		filepath.Join("data", "nested", "deeper", "leaf.md"): "leaf",
	}
	for rel, want := range copied {
		got, err := os.ReadFile(filepath.Join(settingsDir, rel))
		if err != nil {
			t.Errorf("не скопирован %s: %v", rel, err)
			continue
		}
		if string(got) != want {
			t.Errorf("%s = %q, want %q", rel, got, want)
		}
	}

	// Источник не изменяется и не удаляется.
	if _, err := os.ReadFile(filepath.Join(root, ".env")); err != nil {
		t.Errorf("исходный .env должен остаться: %v", err)
	}
	for _, rel := range []string{"roles.json", filepath.Join("data", "nested", "deeper", "leaf.md")} {
		if _, err := os.Stat(filepath.Join(root, rel)); err != nil {
			t.Errorf("исходный %s должен остаться: %v", rel, err)
		}
	}

	// .env содержит секреты → 0600 (на Windows права не проверяются).
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(settingsDir, ".env"))
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Errorf(".env mode = %o, want 600", perm)
		}
	}

	// Временных путей переноса в каталоге настроек не осталось.
	assertNoAdoptResidue(t, settingsDir)

	// Повторный вызов ничего не делает.
	again, err := AdoptLegacySettings(settingsDir, root)
	if err != nil {
		t.Fatalf("повторный AdoptLegacySettings: %v", err)
	}
	if len(again) != 0 {
		t.Errorf("повторный вызов перенёс %v, ожидалось ничего", again)
	}
}

func TestAdoptLegacySettingsSkipsExisting(t *testing.T) {
	root := makeLegacyRepo(t)
	settingsDir := filepath.Join(t.TempDir(), "settings")
	if err := os.MkdirAll(settingsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	existing := filepath.Join(settingsDir, "roles.json")
	if err := os.WriteFile(existing, []byte(`{"keep":true}`), 0o644); err != nil {
		t.Fatal(err)
	}

	adopted, err := AdoptLegacySettings(settingsDir, root)
	if err != nil {
		t.Fatalf("AdoptLegacySettings: %v", err)
	}
	if want := []string{".env", "data"}; !reflect.DeepEqual(adopted, want) {
		t.Fatalf("adopted = %v, want %v", adopted, want)
	}
	got, err := os.ReadFile(existing)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `{"keep":true}` {
		t.Errorf("существующий roles.json перезаписан: %q", got)
	}
}

func TestAdoptLegacySettingsNoop(t *testing.T) {
	root := makeLegacyRepo(t)

	// settingsDir == rootDir → ничего не делаем (файлы не дублируются).
	if adopted, err := AdoptLegacySettings(root, root); err != nil || len(adopted) != 0 {
		t.Errorf("совпадающие каталоги: adopted=%v err=%v", adopted, err)
	}
	// rootDir — не репозиторий ARES → ничего не копируем.
	notRepo := filepath.Join(t.TempDir(), "not-ares")
	writeGoMod(t, notRepo, "example.com/not-ares")
	if err := os.WriteFile(filepath.Join(notRepo, ".env"), []byte("X=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	settingsDir := filepath.Join(t.TempDir(), "settings")
	if adopted, err := AdoptLegacySettings(settingsDir, notRepo); err != nil || len(adopted) != 0 {
		t.Errorf("не-репозиторий ARES: adopted=%v err=%v", adopted, err)
	}
	if _, err := os.Stat(filepath.Join(settingsDir, ".env")); !os.IsNotExist(err) {
		t.Errorf("из не-репозитория ARES ничего не должно копироваться: err=%v", err)
	}
	// Пустые пути → no-op.
	if adopted, err := AdoptLegacySettings("", root); err != nil || len(adopted) != 0 {
		t.Errorf("пустой settingsDir: adopted=%v err=%v", adopted, err)
	}
	if adopted, err := AdoptLegacySettings(settingsDir, ""); err != nil || len(adopted) != 0 {
		t.Errorf("пустой rootDir: adopted=%v err=%v", adopted, err)
	}
}

func TestApplySettingsPreferred(t *testing.T) {
	root := makeLegacyRepo(t)
	preferred := filepath.Join(t.TempDir(), "preferred")
	unsetEnv(t, "ARES_MODEL")

	// ARES_HOME задан намеренно другим, чтобы проверить приоритет preferred.
	env := map[string]string{"ARES_HOME": filepath.Join(t.TempDir(), "other-home")}
	res := ApplySettings(root, env, preferred)
	if res.Target != preferred {
		t.Errorf("Target = %q, want %q", res.Target, preferred)
	}
	if res.SettingsDir != preferred {
		t.Errorf("SettingsDir = %q, want %q", res.SettingsDir, preferred)
	}
	if res.AdoptErr != nil {
		t.Errorf("AdoptErr = %v", res.AdoptErr)
	}
	if res.SettingsErr != nil {
		t.Errorf("SettingsErr = %v", res.SettingsErr)
	}
	if want := []string{".env", "roles.json", "data"}; !reflect.DeepEqual(res.Adopted, want) {
		t.Errorf("Adopted = %v, want %v", res.Adopted, want)
	}
	if got := os.Getenv("ARES_MODEL"); got != "from-root" {
		t.Errorf("ARES_MODEL = %q, want %q", got, "from-root")
	}
}

func TestApplySettingsAresHomeEnv(t *testing.T) {
	root := makeLegacyRepo(t)
	home := filepath.Join(t.TempDir(), "ares-home")
	unsetEnv(t, "ARES_MODEL")

	res := ApplySettings(root, map[string]string{"ARES_HOME": home}, "")
	if res.Target != home {
		t.Errorf("Target = %q, want %q", res.Target, home)
	}
	if res.SettingsDir != home {
		t.Errorf("SettingsDir = %q, want %q", res.SettingsDir, home)
	}
	if res.AdoptErr != nil || res.SettingsErr != nil {
		t.Errorf("AdoptErr=%v SettingsErr=%v", res.AdoptErr, res.SettingsErr)
	}
	if want := []string{".env", "roles.json", "data"}; !reflect.DeepEqual(res.Adopted, want) {
		t.Errorf("Adopted = %v, want %v", res.Adopted, want)
	}
	// Старые настройки реально оказались в каталоге настроек.
	if _, err := os.Stat(filepath.Join(home, "roles.json")); err != nil {
		t.Errorf("roles.json не перенесён: %v", err)
	}
	if got := os.Getenv("ARES_MODEL"); got != "from-root" {
		t.Errorf("ARES_MODEL = %q, want %q", got, "from-root")
	}
}

// TestApplySettingsAdoptErrorFallsBackToRoot: если перенос старых настроек невозможен
// (каталог настроек — обычный файл, поэтому mkdir/копирование падают на любой ОС),
// ApplySettings фолбэчится на корень репозитория, ничего не оставляет в каталоге настроек,
// а после устранения причины следующий запуск переносит настройки целиком.
func TestApplySettingsAdoptErrorFallsBackToRoot(t *testing.T) {
	root := makeLegacyRepo(t)
	unsetEnv(t, "ARES_MODEL")

	base := t.TempDir()
	settingsPath := filepath.Join(base, "settings")
	if err := os.WriteFile(settingsPath, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}

	res := ApplySettings(root, map[string]string{"ARES_HOME": settingsPath}, "")
	if res.AdoptErr == nil {
		t.Fatal("ожидалась ошибка переноса: каталог настроек — обычный файл")
	}
	if res.Target != settingsPath {
		t.Errorf("Target = %q, want %q", res.Target, settingsPath)
	}
	if res.SettingsDir != root {
		t.Errorf("SettingsDir = %q, want фолбэк на rootDir %q", res.SettingsDir, root)
	}
	if len(res.Adopted) != 0 {
		t.Errorf("Adopted = %v, want пусто", res.Adopted)
	}
	// Каталог настроек не тронут, временных путей переноса рядом нет.
	got, err := os.ReadFile(settingsPath)
	if err != nil || string(got) != "not a directory" {
		t.Errorf("файл на месте каталога настроек изменён: %q, err=%v", got, err)
	}
	assertNoAdoptResidue(t, base)
	// Фолбэк по-старому: .env из корня репозитория всё равно загружен.
	if got := os.Getenv("ARES_MODEL"); got != "from-root" {
		t.Errorf("ARES_MODEL = %q, want %q", got, "from-root")
	}

	// Причина ошибки устранена → следующий запуск переносит все элементы целиком.
	if err := os.Remove(settingsPath); err != nil {
		t.Fatal(err)
	}
	second := ApplySettings(root, map[string]string{"ARES_HOME": settingsPath}, "")
	if second.AdoptErr != nil {
		t.Fatalf("повторный перенос: %v", second.AdoptErr)
	}
	if want := []string{".env", "roles.json", "data"}; !reflect.DeepEqual(second.Adopted, want) {
		t.Errorf("повторный Adopted = %v, want %v", second.Adopted, want)
	}
	if second.SettingsDir != settingsPath {
		t.Errorf("SettingsDir = %q, want %q", second.SettingsDir, settingsPath)
	}
	for _, rel := range []string{".env", "roles.json", filepath.Join("data", "nested", "deeper", "leaf.md")} {
		if _, err := os.Stat(filepath.Join(settingsPath, rel)); err != nil {
			t.Errorf("после повтора не перенесён %s: %v", rel, err)
		}
	}
	assertNoAdoptResidue(t, settingsPath)
}

// TestAdoptLegacySettingsPartialCopyLeavesNoDestination: ошибка копирования в середине data
// не оставляет в каталоге настроек частично скопированный data — иначе следующий запуск счёл бы
// его уже перенесённым и работал бы с обрезанными данными.
func TestAdoptLegacySettingsPartialCopyLeavesNoDestination(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("на Windows права на каталог не запрещают чтение")
	}
	root := makeLegacyRepo(t)
	// Недоступный вложенный каталог источника: data скопируется частично.
	nested := filepath.Join(root, "data", "nested")
	if err := os.Chmod(nested, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(nested, 0o755) })
	if _, err := os.ReadDir(nested); err == nil {
		t.Skip("каталог остаётся читаемым (root?) — принудительная ошибка невозможна")
	}

	settingsDir := filepath.Join(t.TempDir(), "settings")
	adopted, err := AdoptLegacySettings(settingsDir, root)
	if err == nil {
		t.Fatal("ожидалась ошибка копирования data")
	}
	if want := []string{".env", "roles.json"}; !reflect.DeepEqual(adopted, want) {
		t.Errorf("adopted = %v, want %v", adopted, want)
	}
	// .env и roles.json перенесены целиком, data отсутствует — как и временные пути.
	if _, err := os.Stat(filepath.Join(settingsDir, ".env")); err != nil {
		t.Errorf(".env должен быть перенесён: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(settingsDir, "data")); !os.IsNotExist(err) {
		t.Errorf("частично скопированный data не должен оставаться: err=%v", err)
	}
	assertNoAdoptResidue(t, settingsDir)
}

func TestLoadSettingsLegacyImportPrecedence(t *testing.T) {
	base := t.TempDir()
	settingsDir := filepath.Join(base, "settings")
	rootDir := filepath.Join(base, "repo")
	for _, dir := range []string{settingsDir, rootDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	settingsEnv := "ARES_MODEL=from-settings\n" +
		"ARES_LANG=from-settings\n"
	rootEnv := "ARES_LANG=from-root\n" +
		"ARES_PROVIDER=from-root\n" +
		"ARES_CONTEXT_WINDOW=from-root\n" +
		"ARES_COMPACT_RESERVE=from-root\n" +
		"ARES_MAX_STEPS=33\n" +
		"ARES_THEME=light\n" +
		"UX_INTERNAL=from-root\n"
	if err := os.WriteFile(filepath.Join(settingsDir, ".env"), []byte(settingsEnv), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootDir, ".env"), []byte(rootEnv), 0o600); err != nil {
		t.Fatal(err)
	}
	unsetEnv(t, "ARES_MODEL")
	unsetEnv(t, "ARES_LANG")
	unsetEnv(t, "ARES_PROVIDER")
	unsetEnv(t, "ARES_CONTEXT_WINDOW")
	unsetEnv(t, "ARES_MAX_STEPS")
	unsetEnv(t, "ARES_THEME")
	unsetEnv(t, "UX_INTERNAL")
	t.Setenv("ARES_COMPACT_RESERVE", "from-env")

	if err := LoadSettings(settingsDir, rootDir); err != nil {
		t.Fatalf("LoadSettings: %v", err)
	}
	checks := map[string]string{
		"ARES_MODEL":           "from-settings", // только в settingsDir — экспортирован (whitelisted)
		"ARES_LANG":            "from-settings", // settingsDir важнее rootDir
		"ARES_PROVIDER":        "from-root",     // только в rootDir — подхватывается
		"ARES_CONTEXT_WINDOW":  "from-root",     // только в rootDir — подхватывается
		"ARES_COMPACT_RESERVE": "from-env",      // окружение процесса не перетирается
		"ARES_MAX_STEPS":       "33",            // глобальный ключ LoadConfig — экспортирован
		"ARES_THEME":           "light",         // глобальный ключ TUI — экспортирован
	}
	for key, want := range checks {
		if got := os.Getenv(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if _, ok := os.LookupEnv("UX_INTERNAL"); ok {
		t.Error("неизвестный ключ UX_INTERNAL не должен экспортироваться в env")
	}
	// Legacy .env импортирован в базу (включая ключ, перекрытый окружением, и неизвестный ключ) и не изменён.
	if _, err := os.Stat(SettingsDBPath(settingsDir)); err != nil {
		t.Fatalf("база настроек должна быть создана импортом legacy .env: %v", err)
	}
	db, err := settings.Open(SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	all, err := db.All()
	if err != nil {
		t.Fatal(err)
	}
	if all["ARES_MODEL"] != "from-settings" || all["ARES_LANG"] != "from-settings" ||
		all["ARES_PROVIDER"] != "from-root" || all["ARES_CONTEXT_WINDOW"] != "from-root" ||
		all["ARES_COMPACT_RESERVE"] != "from-root" || all["ARES_MAX_STEPS"] != "33" ||
		all["ARES_THEME"] != "light" || all["UX_INTERNAL"] != "from-root" {
		t.Errorf("импорт в базу = %v", all)
	}
	if data, err := os.ReadFile(filepath.Join(settingsDir, ".env")); err != nil || string(data) != settingsEnv {
		t.Errorf("legacy .env изменён: %q, %v", data, err)
	}
}

func TestLoadSettingsDBAndPrecedence(t *testing.T) {
	base := t.TempDir()
	settingsDir := filepath.Join(base, "settings")
	rootDir := filepath.Join(base, "repo")
	for _, dir := range []string{settingsDir, rootDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Непустая база: legacy .env игнорируется целиком.
	if err := os.WriteFile(filepath.Join(settingsDir, ".env"), []byte("ARES_MODEL=from-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootDir, ".env"), []byte("ARES_BASE_URL=from-root-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := settings.Open(SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetMany(map[string]string{
		"ARES_LLM_TIMEOUT":    "from-db",
		"ARES_CONTEXT_WINDOW": "from-db",
	}); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	unsetEnv(t, "ARES_LLM_TIMEOUT")
	unsetEnv(t, "ARES_MODEL")
	unsetEnv(t, "ARES_BASE_URL")
	t.Setenv("ARES_CONTEXT_WINDOW", "from-env")

	if err := LoadSettings(settingsDir, rootDir); err != nil {
		t.Fatalf("LoadSettings: %v", err)
	}
	if got := os.Getenv("ARES_LLM_TIMEOUT"); got != "from-db" {
		t.Errorf("ARES_LLM_TIMEOUT = %q, want from-db", got)
	}
	if got := os.Getenv("ARES_CONTEXT_WINDOW"); got != "from-env" {
		t.Errorf("окружение процесса должно быть важнее базы: %q", got)
	}
	if _, ok := os.LookupEnv("ARES_MODEL"); ok {
		t.Error("непустая база должна игнорировать legacy .env settingsDir")
	}
	if _, ok := os.LookupEnv("ARES_BASE_URL"); ok {
		t.Error("непустая база должна игнорировать legacy .env rootDir")
	}
	db, err = settings.Open(SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, ok, err := db.Get("ARES_MODEL"); err != nil || ok {
		t.Errorf("непустая база не должна импортировать ARES_MODEL из legacy .env: ok=%v err=%v", ok, err)
	}
	if _, ok, err := db.Get("ARES_BASE_URL"); err != nil || ok {
		t.Errorf("непустая база не должна импортировать ARES_BASE_URL из legacy .env: ok=%v err=%v", ok, err)
	}
}

func TestLoadSettingsMissing(t *testing.T) {
	base := t.TempDir()
	settingsDir := filepath.Join(base, "settings")
	rootDir := filepath.Join(base, "repo")
	for _, dir := range []string{settingsDir, rootDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := LoadSettings(settingsDir, rootDir); err != nil {
		t.Errorf("отсутствующие база и .env не ошибка: %v", err)
	}
	// Read-only команды не должны создавать базу (и каталоги) при пустых настройках.
	for _, dir := range []string{settingsDir, rootDir} {
		if _, err := os.Stat(SettingsDBPath(dir)); !os.IsNotExist(err) {
			t.Errorf("LoadSettings не должна создавать %s: err=%v", SettingsDBPath(dir), err)
		}
	}
	// Отсутствующий каталог настроек тоже не создаётся.
	missingDir := filepath.Join(base, "missing", "settings")
	if err := LoadSettings(missingDir, rootDir); err != nil {
		t.Errorf("отсутствующий каталог настроек: %v", err)
	}
	if _, err := os.Stat(filepath.Join(base, "missing")); !os.IsNotExist(err) {
		t.Errorf("LoadSettings не должна создавать каталог настроек: err=%v", err)
	}
	// Один и тот же каталог (rootDir == settingsDir) — тоже без ошибки.
	if err := LoadSettings(settingsDir, settingsDir); err != nil {
		t.Errorf("совпадающие каталоги: %v", err)
	}
	// Пустые каталоги.
	if err := LoadSettings("", ""); err != nil {
		t.Errorf("пустые пути: %v", err)
	}
	// Испорченная база (не SQLite) — ошибка открытия/чтения.
	corruptDir := filepath.Join(base, "corrupt")
	if err := os.MkdirAll(corruptDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(SettingsDBPath(corruptDir), []byte("not a sqlite database"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := LoadSettings(corruptDir, ""); err == nil {
		t.Error("испорченная база должна давать ошибку")
	}
	// .env — это каталог: ошибка чтения legacy .env возвращается.
	envDirSettings := filepath.Join(base, "envdir-settings")
	envDirRoot := filepath.Join(base, "envdir-root")
	for _, dir := range []string{envDirSettings, envDirRoot} {
		if err := os.MkdirAll(filepath.Join(dir, ".env"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := LoadSettings(envDirSettings, ""); err == nil {
		t.Error(".env-каталог в settingsDir должен давать ошибку")
	}
	if _, err := os.Stat(SettingsDBPath(envDirSettings)); !os.IsNotExist(err) {
		t.Error("при ошибке чтения .env база не должна создаваться")
	}
	if err := LoadSettings(envDirSettings, envDirRoot); err == nil {
		t.Error(".env-каталог в rootDir должен давать ошибку")
	}
}

func TestLoadSettingsMigratesLegacyAPIKey(t *testing.T) {
	unsetEnv(t, "AI_API_KEY")
	unsetEnv(t, "ARES_API_KEY")
	unsetEnv(t, "ARES_PROVIDER")
	unsetEnv(t, "ARES_BASE_URL")
	unsetEnv(t, "ARES_MODEL")

	settingsDir := filepath.Join(t.TempDir(), "settings")
	db, err := settings.Open(SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetMany(map[string]string{
		"AI_API_KEY":    "sk-legacy-deepseek-1234",
		"ARES_PROVIDER": "openai",
		"ARES_BASE_URL": "https://api.deepseek.com",
		"ARES_MODEL":    "deepseek-chat",
	}); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	if err := LoadSettings(settingsDir, ""); err != nil {
		t.Fatalf("LoadSettings: %v", err)
	}
	if _, ok := os.LookupEnv("AI_API_KEY"); ok {
		t.Error("migrated AI_API_KEY must not be set in process env")
	}
	if got := os.Getenv("ARES_MODEL"); got != "deepseek-chat" {
		t.Errorf("ARES_MODEL = %q, want deepseek-chat", got)
	}
	db, err = settings.Open(SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, ok, err := db.Get("AI_API_KEY"); err != nil || ok {
		t.Errorf("legacy AI_API_KEY row must be deleted: ok=%v err=%v", ok, err)
	}
	secret, name, ok, err := db.ActiveProviderKey("deepseek")
	if err != nil || !ok || name != "default" || secret != "sk-legacy-deepseek-1234" {
		t.Fatalf("ActiveProviderKey(deepseek) = %q, %q, %v, %v", secret, name, ok, err)
	}
	keys, err := db.ListProviderKeys("deepseek")
	if err != nil || len(keys) != 1 || !keys[0].Active || keys[0].Hint != "…1234" {
		t.Errorf("provider keys = %+v, %v", keys, err)
	}
}

func TestLoadSettingsMigrationProviderPresets(t *testing.T) {
	cases := []struct {
		name     string
		rows     map[string]string
		provider string
		secret   string
	}{
		{
			name:     "anthropic via ARES_API_KEY",
			rows:     map[string]string{"ARES_PROVIDER": "anthropic", "ARES_BASE_URL": "https://api.anthropic.com", "ARES_API_KEY": "sk-ant-legacy-2222"},
			provider: "anthropic",
			secret:   "sk-ant-legacy-2222",
		},
		{
			name:     "custom endpoint",
			rows:     map[string]string{"ARES_PROVIDER": "openai", "ARES_BASE_URL": "https://custom.example/v1", "AI_API_KEY": "sk-custom-legacy-3333"},
			provider: "custom",
			secret:   "sk-custom-legacy-3333",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			unsetEnv(t, "AI_API_KEY")
			unsetEnv(t, "ARES_API_KEY")
			unsetEnv(t, "ARES_PROVIDER")
			unsetEnv(t, "ARES_BASE_URL")
			settingsDir := filepath.Join(t.TempDir(), "settings")
			db, err := settings.Open(SettingsDBPath(settingsDir))
			if err != nil {
				t.Fatal(err)
			}
			if err := db.SetMany(tc.rows); err != nil {
				t.Fatal(err)
			}
			_ = db.Close()
			if err := LoadSettings(settingsDir, ""); err != nil {
				t.Fatalf("LoadSettings: %v", err)
			}
			if _, ok := os.LookupEnv("AI_API_KEY"); ok {
				t.Error("AI_API_KEY must not be in process env")
			}
			if _, ok := os.LookupEnv("ARES_API_KEY"); ok {
				t.Error("ARES_API_KEY must not be in process env")
			}
			db, err = settings.Open(SettingsDBPath(settingsDir))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			all, err := db.All()
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := all["AI_API_KEY"]; ok {
				t.Error("legacy AI_API_KEY row must be deleted")
			}
			if _, ok := all["ARES_API_KEY"]; ok {
				t.Error("legacy ARES_API_KEY row must be deleted")
			}
			secret, _, ok, err := db.ActiveProviderKey(tc.provider)
			if err != nil || !ok || secret != tc.secret {
				t.Errorf("ActiveProviderKey(%s) = %q, %v, %v; want %q", tc.provider, secret, ok, err, tc.secret)
			}
		})
	}
}

func TestLoadSettingsMigrationExistingProviderKeysNotOverwritten(t *testing.T) {
	unsetEnv(t, "AI_API_KEY")
	unsetEnv(t, "ARES_API_KEY")
	unsetEnv(t, "ARES_PROVIDER")
	unsetEnv(t, "ARES_BASE_URL")
	settingsDir := filepath.Join(t.TempDir(), "settings")
	db, err := settings.Open(SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.AddProviderKey("deepseek", "existing", "sk-existing-9999"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetMany(map[string]string{"AI_API_KEY": "sk-legacy-stale", "ARES_API_KEY": "sk-legacy-alias"}); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	if err := LoadSettings(settingsDir, ""); err != nil {
		t.Fatalf("LoadSettings: %v", err)
	}
	if _, ok := os.LookupEnv("AI_API_KEY"); ok {
		t.Error("AI_API_KEY must not be in process env")
	}
	db, err = settings.Open(SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	keys, err := db.ListProviderKeys("")
	if err != nil || len(keys) != 1 || keys[0].Name != "existing" {
		t.Fatalf("provider keys = %+v, %v; legacy key must not be imported over existing ones", keys, err)
	}
	secret, name, ok, err := db.ActiveProviderKey("deepseek")
	if err != nil || !ok || name != "existing" || secret != "sk-existing-9999" {
		t.Errorf("ActiveProviderKey = %q, %q, %v, %v", secret, name, ok, err)
	}
	all, err := db.All()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 0 {
		t.Errorf("legacy settings rows must be removed: %v", all)
	}
}

func TestLoadSettingsMigratesLegacyDotEnvAPIKeyOnce(t *testing.T) {
	unsetEnv(t, "AI_API_KEY")
	unsetEnv(t, "ARES_API_KEY")
	unsetEnv(t, "ARES_PROVIDER")
	unsetEnv(t, "ARES_BASE_URL")
	settingsDir := filepath.Join(t.TempDir(), "settings")
	if err := os.MkdirAll(settingsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(settingsDir, ".env"), []byte("AI_API_KEY=sk-dotenv-only-7777\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := LoadSettings(settingsDir, ""); err != nil {
		t.Fatalf("LoadSettings: %v", err)
	}
	if _, ok := os.LookupEnv("AI_API_KEY"); ok {
		t.Error("AI_API_KEY from legacy .env must not be set in process env after migration")
	}
	db, err := settings.Open(SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatal(err)
	}
	secret, _, ok, err := db.ActiveProviderKey("deepseek")
	if err != nil || !ok || secret != "sk-dotenv-only-7777" {
		t.Fatalf("ActiveProviderKey(deepseek) = %q, %v, %v", secret, ok, err)
	}
	all, _ := db.All()
	_ = db.Close()
	if len(all) != 0 {
		t.Fatalf("settings table should be empty after migration: %v", all)
	}
	// Повторная загрузка не импортирует .env заново (provider_keys уже есть).
	if err := LoadSettings(settingsDir, ""); err != nil {
		t.Fatalf("second LoadSettings: %v", err)
	}
	if _, ok := os.LookupEnv("AI_API_KEY"); ok {
		t.Error("second load must not re-import legacy .env AI_API_KEY")
	}
}

func TestLoadSettingsEmptyDBWithLegacyEnvImports(t *testing.T) {
	base := t.TempDir()
	settingsDir := filepath.Join(base, "settings")
	if err := os.MkdirAll(settingsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Пустая (0 строк) существующая база + legacy .env → импорт при загрузке.
	db, err := settings.Open(SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	if err := os.WriteFile(filepath.Join(settingsDir, ".env"), []byte("ARES_QUEUE_MODE=from-legacy\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	unsetEnv(t, "ARES_QUEUE_MODE")
	if err := LoadSettings(settingsDir, ""); err != nil {
		t.Fatalf("LoadSettings: %v", err)
	}
	if got := os.Getenv("ARES_QUEUE_MODE"); got != "from-legacy" {
		t.Errorf("ARES_QUEUE_MODE = %q, want from-legacy", got)
	}
	db, err = settings.Open(SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	all, err := db.All()
	if err != nil {
		t.Fatal(err)
	}
	if all["ARES_QUEUE_MODE"] != "from-legacy" {
		t.Errorf("импорт в пустую базу = %v", all)
	}
}

// TestLoadSettingsExportsOnlyKnownSettingsKeys: LoadSettings экспортирует в env процесса только
// известные конфигурационные ключи (whitelist settingsEnvKeys); служебные/UI-ключи БД
// (ui_hidden_models, permissions_policy) и неизвестные строки остаются в БД и в env не попадают.
func TestLoadSettingsExportsOnlyKnownSettingsKeys(t *testing.T) {
	settingsDir := filepath.Join(t.TempDir(), "settings")
	if err := os.MkdirAll(settingsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := settings.Open(SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetMany(map[string]string{
		"ARES_MODEL":          "db-model",
		"ARES_PROVIDER":       "openai",
		"ARES_LANG":           "ru",
		"ARES_LLM_TIMEOUT":    "77",
		"ARES_STATUS_CONTEXT": "off",
		"ui_hidden_models":    `["deepseek/x"]`,
		"permissions_policy":  `{"rules":[]}`,
		"SOME_UNKNOWN_KEY":    "1",
		"ARES_UNKNOWN_KEY":    "2",
	}); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	for _, key := range []string{
		"ARES_MODEL", "ARES_PROVIDER", "ARES_LANG", "ARES_LLM_TIMEOUT", "ARES_STATUS_CONTEXT",
		"ui_hidden_models", "permissions_policy", "SOME_UNKNOWN_KEY", "ARES_UNKNOWN_KEY",
	} {
		unsetEnv(t, key)
	}
	// Приоритет окружения над базой: ARES_PROVIDER остаётся из env.
	t.Setenv("ARES_PROVIDER", "from-env")

	if err := LoadSettings(settingsDir, ""); err != nil {
		t.Fatalf("LoadSettings: %v", err)
	}
	wantEnv := map[string]string{
		"ARES_PROVIDER":       "from-env", // env важнее БД
		"ARES_MODEL":          "db-model",
		"ARES_LANG":           "ru",
		"ARES_LLM_TIMEOUT":    "77",
		"ARES_STATUS_CONTEXT": "off",
	}
	for key, want := range wantEnv {
		if got := os.Getenv(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	for _, key := range []string{"ui_hidden_models", "permissions_policy", "SOME_UNKNOWN_KEY", "ARES_UNKNOWN_KEY"} {
		if value, ok := os.LookupEnv(key); ok {
			t.Errorf("%s must not be exported to env, got %q", key, value)
		}
	}
	// Служебные/UI-строки остаются в БД.
	db, err = settings.Open(SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if got, ok, err := db.Get("ui_hidden_models"); err != nil || !ok || got != `["deepseek/x"]` {
		t.Errorf("ui_hidden_models в БД = %q, %v, %v", got, ok, err)
	}
	if got, ok, err := db.Get("permissions_policy"); err != nil || !ok || got != `{"rules":[]}` {
		t.Errorf("permissions_policy в БД = %q, %v, %v", got, ok, err)
	}
}

// TestLoadSettingsExportsKnownConfigKeyForms: whitelist экспорта покрывает все формы
// известных конфиг-ключей: глобальные ARES_* (LoadConfig/роли/TUI/updater/evolve),
// роль-специфичные ARES_<PREFIX>_<SUFFIX> (встроенные и кастомные роли) и env-имена
// API-ключей провайдеров; служебные/UI-ключи и неизвестные строки остаются только в БД.
func TestLoadSettingsExportsKnownConfigKeyForms(t *testing.T) {
	settingsDir := filepath.Join(t.TempDir(), "settings")
	if err := os.MkdirAll(settingsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := settings.Open(SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetMany(map[string]string{
		"ARES_DATA_DIR":              `D:\ares-data`,
		"ARES_MAX_STEPS":             "42",
		"ARES_MAX_TOKENS":            "4096",
		"ARES_AGENTS_FILE":           "agents.json",
		"ARES_WORKER_MODEL":          "worker-model",
		"ARES_WORKER_API_KEY":        "sk-worker",
		"ARES_CODE_REVIEWER_API_KEY": "sk-custom",
		"ARES_THEME":                 "dark",
		"DEEPSEEK_API_KEY":           "sk-ds",
		"ui_hidden_models":           `["deepseek/x"]`,
		"permissions_policy":         `{"rules":[]}`,
		"ARES_UNKNOWN_KEY":           "2",
		"SOME_UNKNOWN_KEY":           "1",
	}); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	for _, key := range []string{
		"ARES_DATA_DIR", "ARES_MAX_STEPS", "ARES_MAX_TOKENS", "ARES_AGENTS_FILE",
		"ARES_WORKER_MODEL", "ARES_WORKER_API_KEY", "ARES_CODE_REVIEWER_API_KEY",
		"ARES_THEME", "DEEPSEEK_API_KEY",
		"ui_hidden_models", "permissions_policy", "ARES_UNKNOWN_KEY", "SOME_UNKNOWN_KEY",
	} {
		unsetEnv(t, key)
	}

	if err := LoadSettings(settingsDir, ""); err != nil {
		t.Fatalf("LoadSettings: %v", err)
	}
	wantEnv := map[string]string{
		"ARES_DATA_DIR":              `D:\ares-data`,
		"ARES_MAX_STEPS":             "42",
		"ARES_MAX_TOKENS":            "4096",
		"ARES_AGENTS_FILE":           "agents.json",
		"ARES_WORKER_MODEL":          "worker-model",
		"ARES_WORKER_API_KEY":        "sk-worker",
		"ARES_CODE_REVIEWER_API_KEY": "sk-custom",
		"ARES_THEME":                 "dark",
		"DEEPSEEK_API_KEY":           "sk-ds",
	}
	for key, want := range wantEnv {
		if got := os.Getenv(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	for _, key := range []string{"ui_hidden_models", "permissions_policy", "ARES_UNKNOWN_KEY", "SOME_UNKNOWN_KEY"} {
		if value, ok := os.LookupEnv(key); ok {
			t.Errorf("%s must not be exported to env, got %q", key, value)
		}
	}
	// Служебные/UI-строки остаются в БД.
	db, err = settings.Open(SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if got, ok, err := db.Get("ui_hidden_models"); err != nil || !ok || got != `["deepseek/x"]` {
		t.Errorf("ui_hidden_models в БД = %q, %v, %v", got, ok, err)
	}
	if got, ok, err := db.Get("permissions_policy"); err != nil || !ok || got != `{"rules":[]}` {
		t.Errorf("permissions_policy в БД = %q, %v, %v", got, ok, err)
	}
}

// TestLoadSettingsExportsModelsJSONKeyEnvs: env-имена API-ключей провайдеров берутся из
// providers.Presets() и providers.Load(settingsDir) (models.json keyEnv/keyEnvs); без
// models.json неизвестный ключ ACME_API_KEY из БД не экспортируется.
func TestLoadSettingsExportsModelsJSONKeyEnvs(t *testing.T) {
	unsetEnv(t, "ACME_API_KEY")
	unsetEnv(t, "MY_GO_KEY")

	// Без models.json ACME_API_KEY неизвестен и не экспортируется.
	plainDir := filepath.Join(t.TempDir(), "plain")
	db, err := settings.Open(SettingsDBPath(plainDir))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetMany(map[string]string{"ACME_API_KEY": "sk-acme"}); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	if err := LoadSettings(plainDir, ""); err != nil {
		t.Fatalf("LoadSettings(plain): %v", err)
	}
	if value, ok := os.LookupEnv("ACME_API_KEY"); ok {
		t.Errorf("ACME_API_KEY без models.json не должен экспортироваться, got %q", value)
	}

	// С models.json (новый провайдер + переопределение keyEnv встроенного) — оба экспортированы.
	settingsDir := filepath.Join(t.TempDir(), "models")
	if err := os.MkdirAll(settingsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	modelsJSON := `{"providers": {"acme": {"baseUrl": "https://acme.example/v1", "keyEnv": "ACME_API_KEY"}, "opencode-go": {"keyEnv": "MY_GO_KEY"}}}`
	if err := os.WriteFile(filepath.Join(settingsDir, "models.json"), []byte(modelsJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	db, err = settings.Open(SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetMany(map[string]string{"ACME_API_KEY": "sk-acme", "MY_GO_KEY": "sk-go"}); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	if err := LoadSettings(settingsDir, ""); err != nil {
		t.Fatalf("LoadSettings(models): %v", err)
	}
	if got := os.Getenv("ACME_API_KEY"); got != "sk-acme" {
		t.Errorf("ACME_API_KEY = %q, want sk-acme", got)
	}
	if got := os.Getenv("MY_GO_KEY"); got != "sk-go" {
		t.Errorf("MY_GO_KEY = %q, want sk-go", got)
	}
}
