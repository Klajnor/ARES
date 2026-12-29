package sdk

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestRequiredVersionFromGoMod(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\r\n\r\ngo 1.27\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := RequiredVersion(root); got != "1.27" {
		t.Errorf("RequiredVersion = %q, want 1.27", got)
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27.5\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := RequiredVersion(root); got != "1.27.5" {
		t.Errorf("RequiredVersion = %q, want 1.27.5", got)
	}
	// без директивы go
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := RequiredVersion(root); got != "" {
		t.Errorf("RequiredVersion без директивы go = %q, want \"\"", got)
	}
	// нет go.mod — пусто, не паника
	if got := RequiredVersion(t.TempDir()); got != "" {
		t.Errorf("RequiredVersion без go.mod = %q, want \"\"", got)
	}
	if got := RequiredVersion(""); got != "" {
		t.Errorf("RequiredVersion(\"\") = %q, want \"\"", got)
	}
}

func TestVersionAtLeast(t *testing.T) {
	cases := []struct {
		have, want string
		ok         bool
	}{
		{"go1.27.5", "1.27", true},
		{"go1.27.5", "1.27.5", true},
		{"go1.27.5", "1.27.6", false},
		{"go1.27.5", "1.28", false},
		{"go1.28", "1.27", true},
		{"go1.27", "1.27", true},
		{"go1.27rc1", "1.27", true},
		{"go1.26.9", "1.27", false},
		{"go1.27.5", "", true},        // требования нет
		{"", "1.27", false},           // версия не определена
		{"devel +abc", "1.27", false}, // нечисловая версия
		{"go1.100.0", "1.27", true},   // числовое, а не строковое сравнение
		{"go1.9.9", "1.27", false},    // 9 < 27 (строковое сравнение ошиблось бы)
		{"1.27.5", "1.27.5", true},
		{"go1.27.5", "go1.27", true},
		{"go1.27.5", "1.27.5.1", false},
	}
	for _, tc := range cases {
		if got := VersionAtLeast(tc.have, tc.want); got != tc.ok {
			t.Errorf("VersionAtLeast(%q, %q) = %v, want %v", tc.have, tc.want, got, tc.ok)
		}
	}
}

func releaseFixture(version string, stable bool, osName, arch string) downloadRelease {
	ext := ".tar.gz"
	if osName == "windows" {
		ext = ".zip"
	}
	filename := version + "." + osName + "-" + arch + ext
	return downloadRelease{
		Version: version,
		Stable:  stable,
		Files: []downloadFile{{
			Filename: filename, OS: osName, Arch: arch, Version: version, SHA256: "x", Kind: "archive",
		}},
	}
}

func TestSelectReleasePrefixVersion(t *testing.T) {
	osName, arch := runtime.GOOS, runtime.GOARCH
	releases := []downloadRelease{
		releaseFixture("go1.28.0", true, osName, arch),
		releaseFixture("go1.270.1", true, osName, arch), // не должен матчиться префиксом go1.27
		releaseFixture("go1.27.4", true, osName, arch),
		releaseFixture("go1.27.5", true, osName, arch),
		releaseFixture("go1.27rc1", false, osName, arch),
		releaseFixture("go1.26.9", true, osName, arch),
	}
	// префикс "1.27" / "go1.27" → самый старший стабильный go1.27.x
	for _, want := range []string{"1.27", "go1.27"} {
		rel, file, err := selectRelease(releases, want, osName, arch)
		if err != nil {
			t.Fatalf("selectRelease(%q): %v", want, err)
		}
		if rel.Version != "go1.27.5" || file == nil || file.Version != "go1.27.5" {
			t.Errorf("selectRelease(%q) = %s, want go1.27.5", want, rel.Version)
		}
	}
	// точное совпадение версии — как раньше
	if rel, _, err := selectRelease(releases, "1.27.4", osName, arch); err != nil || rel.Version != "go1.27.4" {
		t.Errorf("точная версия: %v, %v", rel, err)
	}
	// пустая версия — первый стабильный релиз
	if rel, _, err := selectRelease(releases, "", osName, arch); err != nil || rel.Version != "go1.28.0" {
		t.Errorf("последний стабильный: %v, %v", rel, err)
	}
	// несуществующая ветка — ошибка
	if _, _, err := selectRelease(releases, "1.99", osName, arch); err == nil {
		t.Error("несуществующая ветка должна быть ошибкой")
	}
}

// isolateGoEnv изолирует поиск Go SDK от реального HOME, PATH и системных мест установки:
// candidates — подменённый список стандартных мест (обычно один фейковый путь).
func isolateGoEnv(t *testing.T, home string, candidates ...string) string {
	t.Helper()
	t.Setenv("ARES_HOME", "")
	t.Setenv("ARES_GO_SDK_DIR", "")
	t.Setenv("GOROOT", "")
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	t.Setenv("PATH", t.TempDir()) // убираем настоящий go из PATH
	if resolved, err := os.UserHomeDir(); err != nil || resolved == "" {
		t.Skip("нет домашнего каталога")
	}
	orig := standardCandidatesFn
	standardCandidatesFn = func() []string { return candidates }
	t.Cleanup(func() { standardCandidatesFn = orig })
	return home
}

// legacyGoPath — прежнее место установки Go SDK (там лежит «старый» Go в тестах).
func legacyGoPath(home string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(home, "sdk", "go", "bin", "go.exe")
	}
	return filepath.Join(home, ".ares", "sdk", "go", "bin", "go")
}

func writeFakeGo(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("fake-old-go"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestDetectForOldGoIsUnsuitable(t *testing.T) {
	home := t.TempDir()
	legacy := legacyGoPath(home)
	writeFakeGo(t, legacy)
	isolateGoEnv(t, home, legacy)

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	det := DetectFor(root)
	if !det.Found || det.Suitable || det.Required != "1.27" {
		t.Fatalf("DetectFor = %+v, want found=true suitable=false required=1.27", det)
	}
	if normalizePathEntry(det.Path) != normalizePathEntry(legacy) {
		t.Errorf("DetectFor path = %q, want %q", det.Path, legacy)
	}
	st := Status(root)
	if st.Found != det.Found || st.Suitable || st.Required != "1.27" {
		t.Errorf("Status = %+v", st)
	}
	wantInstallDir := DefaultInstallDir()
	wantSDKDir := filepath.Join(wantInstallDir, "go")
	if normalizePathEntry(st.SDKDir) != normalizePathEntry(wantSDKDir) {
		t.Errorf("Status.SDKDir = %q, want %q", st.SDKDir, wantSDKDir)
	}
	if normalizePathEntry(st.InstallDir) != normalizePathEntry(wantInstallDir) {
		t.Errorf("Status.InstallDir = %q, want %q", st.InstallDir, wantInstallDir)
	}
	if normalizePathEntry(st.ExpectedBinary) != normalizePathEntry(BinaryPath(wantInstallDir)) {
		t.Errorf("Status.ExpectedBinary = %q, want %q", st.ExpectedBinary, BinaryPath(wantInstallDir))
	}
	// без go.mod требование не определено — найденный Go считается подходящим
	if det := DetectFor(t.TempDir()); !det.Found || !det.Suitable || det.Required != "" {
		t.Errorf("DetectFor без go.mod = %+v, want found=true suitable=true required=\"\"", det)
	}
}

func TestDetectForNoGoAtAll(t *testing.T) {
	isolateGoEnv(t, t.TempDir())
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	det := DetectFor(root)
	if det.Found || det.Suitable {
		t.Errorf("DetectFor без Go = %+v, want found=false", det)
	}
	if det.Required != "1.27" {
		t.Errorf("DetectFor без Go: Required = %q, want 1.27", det.Required)
	}
}

func TestEnsureInstallsRequiredVersionWhenFoundGoIsOld(t *testing.T) {
	home := t.TempDir()
	legacy := legacyGoPath(home)
	writeFakeGo(t, legacy)
	isolateGoEnv(t, home, legacy)

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	archive := fakeArchive(t, "go1.27.5")
	fake := newFakeGoServer(t, "go1.27.5", archive, runtime.GOARCH)
	res, det, err := Ensure(context.Background(), InstallOptions{BaseURL: fake.server.URL, RootDir: root}, false)
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if res.AlreadyInstalled {
		t.Errorf("неподходящий Go не должен считаться already_installed: %+v", res)
	}
	if res.Version != "go1.27.5" {
		t.Errorf("установлена версия %q, want go1.27.5 (из go 1.27)", res.Version)
	}
	wantDir := filepath.Join(home, ".ares")
	if normalizePathEntry(DefaultInstallDir()) != normalizePathEntry(wantDir) {
		t.Fatalf("DefaultInstallDir = %q, want %q", DefaultInstallDir(), wantDir)
	}
	if normalizePathEntry(res.Dir) != normalizePathEntry(wantDir) {
		t.Errorf("Res.Dir = %q, want %q (по умолчанию ~/.ares → ~/.ares/go)", res.Dir, wantDir)
	}
	if _, statErr := os.Stat(BinaryPath(wantDir)); statErr != nil {
		t.Errorf("go не установлен в ~/.ares/go: %v", statErr)
	}
	if !det.Found || !det.Suitable || det.Required != "1.27" {
		t.Errorf("Detection = %+v", det)
	}
}

// TestDetectForPrefersSuitableStandardCandidateOverPath — сценарий из ревью:
// в PATH лежит неподходящий Go (1.26), а в ~/.ares/go — подходящий (1.27.5).
// DetectFor должен вернуть подходящий (иначе setup-go говорит «already installed», а проверки — «нет Go»).
func TestDetectForPrefersSuitableStandardCandidateOverPath(t *testing.T) {
	home := t.TempDir()
	pathGo := filepath.Join(t.TempDir(), "old-go", "bin", goExeName())
	writeFakeGo(t, pathGo)
	// кандидат из ~/.ares/go (первый в списке стандартных мест)
	sdkGo := filepath.Join(home, ".ares", "go", "bin", goExeName())
	writeFakeGo(t, sdkGo)
	isolateGoEnv(t, home, sdkGo)
	t.Setenv("PATH", filepath.Dir(pathGo)) // уже после isolateGoEnv: в PATH только «старый» Go

	// фейковые go-бинарники не запускаются — подменяем определение версии
	origVersion := versionOfFn
	versionOfFn = func(_ context.Context, path string) string {
		switch normalizePathEntry(path) {
		case normalizePathEntry(pathGo):
			return "go1.26.9"
		case normalizePathEntry(sdkGo):
			return "go1.27.5"
		}
		return ""
	}
	t.Cleanup(func() { versionOfFn = origVersion })

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	det := DetectFor(root)
	if !det.Found || !det.Suitable || det.Required != "1.27" {
		t.Fatalf("DetectFor = %+v, want found+suitable (required 1.27)", det)
	}
	if normalizePathEntry(det.Path) != normalizePathEntry(sdkGo) {
		t.Errorf("DetectFor выбрал %q, ожидался подходящий %q", det.Path, sdkGo)
	}
	if det.Source != "standard" || det.Version != "go1.27.5" {
		t.Errorf("DetectFor = %+v, want source=standard version=go1.27.5", det)
	}
	// Status (используется evolve.Check/go_sdk/evolution_setup) согласован с DetectFor
	st := Status(root)
	if !st.Found || !st.Suitable || normalizePathEntry(st.Path) != normalizePathEntry(sdkGo) {
		t.Errorf("Status = %+v, want тот же подходящий Go", st)
	}
}

// TestStatusCtxCanceled: StatusCtx с отменённым ctx не зависает и не определяет версию
// (ctx доходит до versionOfFn до запуска `go version`), не паникует и возвращает
// согласованную сводку. Фейковый go-бинарник существует, поэтому detectForCtx реально
// доходит до versionOfFn: если ctx перестанет прокидываться, «медленная» подмена
// задержит тест на 3 c и тест упадёт по времени.
func TestStatusCtxCanceled(t *testing.T) {
	home := t.TempDir()
	sdkGo := filepath.Join(home, ".ares", "go", "bin", goExeName())
	writeFakeGo(t, sdkGo)
	isolateGoEnv(t, home, sdkGo)
	root := t.TempDir()

	origVersion := versionOfFn
	versionOfFn = func(ctx context.Context, _ string) string {
		select {
		case <-ctx.Done():
			return ""
		case <-time.After(3 * time.Second):
			return "go1.27.5"
		}
	}
	t.Cleanup(func() { versionOfFn = origVersion })

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	st := StatusCtx(canceled, root)
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("StatusCtx(canceled) занял %v, want < 2s (ctx не доходит до versionOfFn?)", elapsed)
	}
	if st.Version != "" {
		t.Errorf("StatusCtx(canceled).Version = %q, want \"\" (версия не определяется при отмене)", st.Version)
	}
	if !st.Found || normalizePathEntry(st.Path) != normalizePathEntry(sdkGo) {
		t.Errorf("StatusCtx(canceled) не нашёл фейковый go: %+v", st)
	}
	if st.SDKDir == "" || st.ExpectedBinary == "" {
		t.Errorf("StatusCtx вернул неполную сводку: %+v", st)
	}
}

// TestRequiredVersionForFallsBackToSrcDir — если в rootDir нет go.mod (АРЭС запущен
// бинарником вне репозитория), требование берётся из go.mod каталога исходников (~/.ares/src).
func TestRequiredVersionForFallsBackToSrcDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ARES_HOME", home)
	t.Setenv("ARES_SRC_DIR", "")
	root := t.TempDir() // без go.mod

	if got := RequiredVersionFor(root); got != "" {
		t.Errorf("RequiredVersionFor без go.mod в корне и без исходников = %q, want \"\"", got)
	}
	srcDir := filepath.Join(home, "src")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := RequiredVersionFor(root); got != "1.27" {
		t.Errorf("RequiredVersionFor = %q, want 1.27 из go.mod каталога исходников", got)
	}
	// собственный go.mod корня приоритетнее
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.26\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := RequiredVersionFor(root); got != "1.26" {
		t.Errorf("RequiredVersionFor = %q, want 1.26 (из go.mod rootDir)", got)
	}
}
