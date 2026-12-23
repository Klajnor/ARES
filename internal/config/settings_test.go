package config

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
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
		".env":                           "ARES_TEST_SETTING_ENV=from-root\n",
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
		".env":                           "ARES_TEST_SETTING_ENV=from-root\n",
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
	unsetEnv(t, "ARES_TEST_SETTING_ENV")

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
	if res.DotEnvErr != nil {
		t.Errorf("DotEnvErr = %v", res.DotEnvErr)
	}
	if want := []string{".env", "roles.json", "data"}; !reflect.DeepEqual(res.Adopted, want) {
		t.Errorf("Adopted = %v, want %v", res.Adopted, want)
	}
	if got := os.Getenv("ARES_TEST_SETTING_ENV"); got != "from-root" {
		t.Errorf("ARES_TEST_SETTING_ENV = %q, want %q", got, "from-root")
	}
}

func TestApplySettingsAresHomeEnv(t *testing.T) {
	root := makeLegacyRepo(t)
	home := filepath.Join(t.TempDir(), "ares-home")
	unsetEnv(t, "ARES_TEST_SETTING_ENV")

	res := ApplySettings(root, map[string]string{"ARES_HOME": home}, "")
	if res.Target != home {
		t.Errorf("Target = %q, want %q", res.Target, home)
	}
	if res.SettingsDir != home {
		t.Errorf("SettingsDir = %q, want %q", res.SettingsDir, home)
	}
	if res.AdoptErr != nil || res.DotEnvErr != nil {
		t.Errorf("AdoptErr=%v DotEnvErr=%v", res.AdoptErr, res.DotEnvErr)
	}
	if want := []string{".env", "roles.json", "data"}; !reflect.DeepEqual(res.Adopted, want) {
		t.Errorf("Adopted = %v, want %v", res.Adopted, want)
	}
	// Старые настройки реально оказались в каталоге настроек.
	if _, err := os.Stat(filepath.Join(home, "roles.json")); err != nil {
		t.Errorf("roles.json не перенесён: %v", err)
	}
	if got := os.Getenv("ARES_TEST_SETTING_ENV"); got != "from-root" {
		t.Errorf("ARES_TEST_SETTING_ENV = %q, want %q", got, "from-root")
	}
}

// TestApplySettingsAdoptErrorFallsBackToRoot: если перенос старых настроек невозможен
// (каталог настроек — обычный файл, поэтому mkdir/копирование падают на любой ОС),
// ApplySettings фолбэчится на корень репозитория, ничего не оставляет в каталоге настроек,
// а после устранения причины следующий запуск переносит настройки целиком.
func TestApplySettingsAdoptErrorFallsBackToRoot(t *testing.T) {
	root := makeLegacyRepo(t)
	unsetEnv(t, "ARES_TEST_SETTING_ENV")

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
	if got := os.Getenv("ARES_TEST_SETTING_ENV"); got != "from-root" {
		t.Errorf("ARES_TEST_SETTING_ENV = %q, want %q", got, "from-root")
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

func TestLoadSettingsDotEnvPrecedence(t *testing.T) {
	base := t.TempDir()
	settingsDir := filepath.Join(base, "settings")
	rootDir := filepath.Join(base, "repo")
	for _, dir := range []string{settingsDir, rootDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	settingsEnv := "ARES_TEST_SETTING_A=from-settings\n" +
		"ARES_TEST_SETTING_WIN=from-settings\n"
	rootEnv := "ARES_TEST_SETTING_WIN=from-root\n" +
		"ARES_TEST_SETTING_B=from-root\n" +
		"ARES_TEST_SETTING_BLOCKED=from-root\n"
	if err := os.WriteFile(filepath.Join(settingsDir, ".env"), []byte(settingsEnv), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootDir, ".env"), []byte(rootEnv), 0o600); err != nil {
		t.Fatal(err)
	}
	unsetEnv(t, "ARES_TEST_SETTING_A")
	unsetEnv(t, "ARES_TEST_SETTING_WIN")
	unsetEnv(t, "ARES_TEST_SETTING_B")
	t.Setenv("ARES_TEST_SETTING_BLOCKED", "from-env")

	if err := LoadSettingsDotEnv(settingsDir, rootDir); err != nil {
		t.Fatalf("LoadSettingsDotEnv: %v", err)
	}
	checks := map[string]string{
		"ARES_TEST_SETTING_A":       "from-settings",
		"ARES_TEST_SETTING_WIN":     "from-settings", // settingsDir важнее rootDir
		"ARES_TEST_SETTING_B":       "from-root",     // только в rootDir — подхватывается
		"ARES_TEST_SETTING_BLOCKED": "from-env",      // окружение процесса не перетирается
	}
	for key, want := range checks {
		if got := os.Getenv(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
}

func TestLoadSettingsDotEnvMissingFiles(t *testing.T) {
	base := t.TempDir()
	settingsDir := filepath.Join(base, "settings")
	rootDir := filepath.Join(base, "repo")
	for _, dir := range []string{settingsDir, rootDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := LoadSettingsDotEnv(settingsDir, rootDir); err != nil {
		t.Errorf("отсутствующие .env не ошибка: %v", err)
	}
	// Один и тот же каталог (rootDir == settingsDir) — тоже без ошибки.
	if err := LoadSettingsDotEnv(settingsDir, settingsDir); err != nil {
		t.Errorf("совпадающие каталоги: %v", err)
	}
	// Пустые каталоги.
	if err := LoadSettingsDotEnv("", ""); err != nil {
		t.Errorf("пустые пути: %v", err)
	}
}
