package cli

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"ares/internal/config"
	"ares/internal/providers"
	"ares/internal/sdk"
)

func stage2Root(t *testing.T, dotEnv string) string {
	t.Helper()
	// ARES_HOME изолирует каталог настроек от реального ~/.ares (иначе тест зависит от машины
	// и может писать в пользовательский профиль через ApplySettings).
	t.Setenv("ARES_HOME", filepath.Join(t.TempDir(), "ares-home"))
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if dotEnv != "" {
		if err := os.WriteFile(filepath.Join(root, ".env"), []byte(dotEnv), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestHelpContainsStage2Commands(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	text := helpText()
	for _, want := range []string{"ares [tui]", "ares web", "ares doctor", "ares setup-go", "ares setup-src", "go_sdk", "evolution_setup", "~/.ares/src", "~/.ares/go", "ares run", "ares roles"} {
		if !strings.Contains(text, want) {
			t.Errorf("help (en) не содержит %q", want)
		}
	}
	t.Setenv("ARES_LANG", "ru")
	ru := helpText()
	for _, want := range []string{"ares web", "ares doctor", "ares setup-go", "ares setup-src", "evolution_setup", "~/.ares/src", "~/.ares/go", "АРЭС"} {
		if !strings.Contains(ru, want) {
			t.Errorf("help (ru) не содержит %q", want)
		}
	}
	t.Setenv("ARES_LANG", "")
}

func TestDoctorJSONAndCriticalFailures(t *testing.T) {
	root := stage2Root(t, "AI_API_KEY=\nARES_LANG=en\n")
	t.Chdir(root)
	dataDir := filepath.Join(t.TempDir(), "data")
	t.Setenv("ARES_DATA_DIR", dataDir)
	t.Setenv("ARES_LANG", "en")
	t.Setenv("ARES_BASE_URL", "https://user:supersecret@example.com/v1")
	t.Setenv("ARES_PROVIDER", "openai")
	t.Setenv("ARES_MODEL", "deepseek-flash")
	t.Setenv("AI_API_KEY", "")

	var stdout string
	code := 0
	stdout = captureStdout(t, func() { code = Run([]string{"doctor", "--json"}) })
	if code != 0 {
		t.Fatalf("doctor --json exit = %d (Go и git должны быть найдены)\n%s", code, stdout)
	}
	if strings.Contains(stdout, "supersecret") {
		t.Errorf("doctor JSON раскрыл userinfo base_url:\n%s", stdout)
	}
	var rep doctorReport
	if err := json.Unmarshal([]byte(stdout), &rep); err != nil {
		t.Fatalf("doctor JSON невалиден: %v\n%s", err, stdout)
	}
	if !rep.OK || rep.Critical || len(rep.Issues) != 0 {
		t.Errorf("ожидался OK: %+v", rep)
	}
	if !rep.GoSDK.Found || rep.GoSDK.Path == "" || !rep.Git.Found || !rep.Roles.OK || rep.Roles.Primary != "orchestrator_smart" {
		t.Errorf("неполный отчёт: %+v", rep)
	}
	if rep.GoSDKExpectedDir != sdk.DefaultInstallDir() {
		t.Errorf("GoSDKExpectedDir = %q, want %q", rep.GoSDKExpectedDir, sdk.DefaultInstallDir())
	}
	// без --dir ожидаемый бинарник — BinaryPath(DefaultInstallDir()), а не .../go/go/bin/go
	t.Setenv("ARES_GO_SDK_DIR", filepath.Join(t.TempDir(), "custom-sdk"))
	stdout = captureStdout(t, func() { code = Run([]string{"doctor", "--json"}) })
	var custom doctorReport
	if err := json.Unmarshal([]byte(stdout), &custom); err != nil {
		t.Fatalf("doctor JSON: %v", err)
	}
	wantDir := filepath.Join(sdk.DefaultInstallDir())
	if custom.GoSDKExpectedDir != wantDir || sdk.BinaryPath(custom.GoSDKExpectedDir) != filepath.Join(wantDir, "go", "bin", map[bool]string{true: "go.exe", false: "go"}[runtime.GOOS == "windows"]) {
		t.Errorf("ARES_GO_SDK_DIR: expected_dir=%q binary=%q", custom.GoSDKExpectedDir, sdk.BinaryPath(custom.GoSDKExpectedDir))
	}
	t.Setenv("ARES_GO_SDK_DIR", "")
	if rep.Config.Provider != "openai" || rep.Config.Model != "deepseek-flash" || rep.Config.Lang != "en" || rep.Config.HasAPIKey {
		t.Errorf("config = %+v", rep.Config)
	}
	if rep.Config.SettingsDB != config.SettingsDBPath(rep.SettingsDir) || filepath.Base(rep.Config.SettingsDB) != config.SettingsDBName {
		t.Errorf("settings_db = %q (settings_dir = %q)", rep.Config.SettingsDB, rep.SettingsDir)
	}
	if !strings.Contains(rep.Config.BaseURL, "***@example.com") {
		t.Errorf("base_url должен быть замаскирован: %q", rep.Config.BaseURL)
	}

	// текстовая версия
	stdout = captureStdout(t, func() { code = Run([]string{"doctor"}) })
	if code != 0 || !strings.Contains(stdout, "Go SDK") || !strings.Contains(stdout, "git") || !strings.Contains(stdout, "Config:") {
		t.Errorf("doctor text exit=%d:\n%s", code, stdout)
	}
	// русская локализация
	t.Setenv("ARES_LANG", "ru")
	stdout = captureStdout(t, func() { code = Run([]string{"doctor"}) })
	if code != 0 || !strings.Contains(stdout, "Диагностика АРЭС") {
		t.Errorf("doctor ru exit=%d:\n%s", code, stdout)
	}
	t.Setenv("ARES_LANG", "en")

	// симуляция отсутствия Go и git → критично, exit 1, подсказка setup-go
	origGo, origGit := doctorDetectGo, doctorDetectGit
	defer func() { doctorDetectGo, doctorDetectGit = origGo, origGit }()
	doctorDetectGo = func(string) sdk.Detection { return sdk.Detection{} }
	doctorDetectGit = func() doctorGitInfo { return doctorGitInfo{} }
	stdout = captureStdout(t, func() { code = Run([]string{"doctor", "--json"}) })
	if code != 1 {
		t.Fatalf("doctor без Go/git должен вернуть 1, получено %d", code)
	}
	var bad doctorReport
	if err := json.Unmarshal([]byte(stdout), &bad); err != nil {
		t.Fatalf("doctor JSON: %v", err)
	}
	if bad.OK || !bad.Critical || bad.GoSDK.Found || bad.Git.Found {
		t.Errorf("ожидался критичный отчёт: %+v", bad)
	}
	if len(bad.Hints) == 0 || !strings.Contains(strings.Join(bad.Hints, " "), "ares setup-go") {
		t.Errorf("нет подсказки ares setup-go: %+v", bad.Hints)
	}
	if len(bad.Issues) < 2 {
		t.Errorf("ожидались проблемы Go+git: %v", bad.Issues)
	}
}

func buildStage2Archive(t *testing.T, version string) (filename string, data []byte) {
	t.Helper()
	entries := [][2]string{
		{"go/bin/" + map[bool]string{true: "go.exe", false: "go"}[runtime.GOOS == "windows"], "fake-go-" + version},
		{"go/VERSION", version + "\n"},
	}
	if runtime.GOOS == "windows" {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for _, e := range entries {
			w, err := zw.Create(e[0])
			if err != nil {
				t.Fatal(err)
			}
			_, _ = w.Write([]byte(e[1]))
		}
		_ = zw.Close()
		return version + "." + runtime.GOOS + "-" + runtime.GOARCH + ".zip", buf.Bytes()
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		_ = tw.WriteHeader(&tar.Header{Name: e[0], Mode: 0o755, Size: int64(len(e[1])), Typeflag: tar.TypeReg})
		_, _ = tw.Write([]byte(e[1]))
	}
	_ = tw.Close()
	_ = gz.Close()
	return version + "." + runtime.GOOS + "-" + runtime.GOARCH + ".tar.gz", buf.Bytes()
}

func TestSetupGoInstallWithFakeServer(t *testing.T) {
	t.Setenv("ARES_LANG", "en") // вывод setup-go зависит от языка окружения процесса
	root := stage2Root(t, "AI_API_KEY=\nARES_LANG=en\n")
	t.Chdir(root)
	if sdk.Detect().Found {
		// без --force существующий Go → сообщение и выход 0
		var out string
		code := 0
		out = captureStdout(t, func() { code = Run([]string{"setup-go"}) })
		if code != 0 || !strings.Contains(out, "already installed") {
			t.Errorf("setup-go при наличии Go: exit=%d out=%q", code, out)
		}
	}

	// Версия архива — go1.27.5: без явного --version setup-go ставит версию из go.mod (go 1.27).
	version := "go1.27.5"
	filename, archive := buildStage2Archive(t, version)
	sum := sha256.Sum256(archive)
	sha := hex.EncodeToString(sum[:])
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/"+filename) {
			_, _ = w.Write(archive)
			return
		}
		payload := []map[string]any{{
			"version": version, "stable": true,
			"files": []map[string]any{{
				"filename": filename, "os": runtime.GOOS, "arch": runtime.GOARCH,
				"version": version, "sha256": sha, "kind": "archive",
			}},
		}}
		_ = json.NewEncoder(w).Encode(payload)
	}))
	defer srv.Close()
	t.Setenv("ARES_GO_DL_URL", srv.URL)

	installDir := filepath.Join(t.TempDir(), "sdk")
	// без --yes и без терминала → ошибка подтверждения
	code := 0
	_ = captureStdout(t, func() { code = Run([]string{"setup-go", "--force", "--no-path", "--dir", installDir}) })
	if code == 0 {
		t.Error("без --yes в не-терминале setup-go должен требовать подтверждение")
	}

	// --force --yes --no-path --dir → установка из фейкового индекса
	var out string
	code = 0
	out = captureStdout(t, func() {
		code = Run([]string{"setup-go", "--force", "--yes", "--no-path", "--dir", installDir})
	})
	if code != 0 {
		t.Fatalf("setup-go установка exit=%d:\n%s", code, out)
	}
	goPath := sdk.BinaryPath(installDir)
	if data, err := os.ReadFile(goPath); err != nil || !strings.Contains(string(data), "fake-go-"+version) {
		t.Fatalf("go binaries не установлен в %s: %q, %v", goPath, data, err)
	}
	if !strings.Contains(out, "Go SDK installed") || !strings.Contains(out, goPath) || !strings.Contains(out, "--no-path") {
		t.Errorf("вывод setup-go:\n%s", out)
	}

	// несуществующая версия → exit 1
	code = 0
	out = captureStdout(t, func() {
		code = Run([]string{"setup-go", "--force", "--yes", "--no-path", "--dir", filepath.Join(t.TempDir(), "sdk2"), "--version", "1.0.0"})
	})
	if code == 0 {
		t.Errorf("несуществующая версия должна давать ошибку:\n%s", out)
	}
}

func TestParseWebArgs(t *testing.T) {
	res, err := parseWebArgs([]string{"--port", "8080", "--host", "127.0.0.1", "--workspace", "ws", "--project", "p1", "--project=p2"})
	if err != nil {
		t.Fatal(err)
	}
	if res.port != 8080 || res.host != "127.0.0.1" || res.workspace != "ws" || strings.Join(res.projects, ",") != "p1,p2" {
		t.Errorf("parsed = %+v", res)
	}
	res, err = parseWebArgs(nil)
	if err != nil || res.port != -1 || res.host != "" {
		t.Errorf("defaults = %+v, %v", res, err)
	}
	res, err = parseWebArgs([]string{"--port=0"})
	if err != nil || res.port != 0 {
		t.Errorf("--port=0 = %+v, %v", res, err)
	}
	for _, bad := range [][]string{
		{"--port", "abc"}, {"--port", "70000"}, {"--port=-1"}, {"--port"}, {"--host=", "--port", "1"},
		{"--workspace="}, {"--project="}, {"--what"},
	} {
		if _, err := parseWebArgs(bad); err == nil {
			t.Errorf("parseWebArgs(%v) должен вернуть ошибку", bad)
		}
	}
	res, err = parseWebArgs([]string{"--help"})
	if err != nil || !res.help {
		t.Errorf("--help = %+v, %v", res, err)
	}
}

// Пустой .env и пустая база настроек больше не жёсткая ошибка: подключение провайдера —
// необязательный шаг. В не-терминале печатается подсказка в stderr (stdout JSON-режима
// остаётся чистым), а запуск не падает из-за настроек. web/tui в не-терминале теперь
// стартуют и в тесте висели бы, поэтому проверяется неблокирующий путь run --mode json.
func TestEmptyDotEnvNonInteractiveHint(t *testing.T) {
	root := stage2Root(t, "") // .env отсутствует
	t.Chdir(root)
	t.Setenv("ARES_LANG", "en")
	// ARES_HOME изолирует каталог настроек от реального ~/.ares (иначе тест зависит от машины).
	t.Setenv("ARES_HOME", filepath.Join(t.TempDir(), "ares-home"))
	t.Setenv("ARES_DATA_DIR", filepath.Join(t.TempDir(), "data"))
	t.Setenv("AI_API_KEY", "")
	t.Setenv("ARES_API_KEY", "")
	for _, preset := range providers.Presets() {
		for _, name := range preset.KeyEnvList() {
			t.Setenv(name, "")
		}
	}
	var out, errOut string
	code := 0
	out = captureStdout(t, func() {
		errOut = captureStderr(t, func() {
			code = Run([]string{"run", "--mode", "json", "--session", "missing-session", "task"})
		})
	})
	if code != 1 {
		t.Fatalf("exit = %d, ожидалась ошибка несуществующей сессии:\n%s\n%s", code, out, errOut)
	}
	recs := parseJSONLines(t, out)
	if len(recs) == 0 || recs[len(recs)-1]["type"] != "error" {
		t.Errorf("в stdout ожидалась error-запись (и никакого текста подсказки): %#v", recs)
	}
	if !strings.Contains(errOut, "ares setup") {
		t.Errorf("в stderr ожидалась подсказка про подключение провайдера:\n%s", errOut)
	}
}

func TestDoctorSourcesAndGoSDKFields(t *testing.T) {
	root := stage2Root(t, "AI_API_KEY=\nARES_LANG=en\n")
	t.Chdir(root)
	t.Setenv("ARES_LANG", "en")
	t.Setenv("ARES_DATA_DIR", filepath.Join(t.TempDir(), "data"))
	t.Setenv("ARES_SRC_DIR", "")
	t.Setenv("ARES_GO_SDK_DIR", "")
	var stdout string
	code := 0
	stdout = captureStdout(t, func() { code = Run([]string{"doctor", "--json"}) })
	if code != 0 {
		t.Fatalf("doctor --json exit = %d\n%s", code, stdout)
	}
	var rep doctorReport
	if err := json.Unmarshal([]byte(stdout), &rep); err != nil {
		t.Fatalf("doctor JSON невалиден: %v\n%s", err, stdout)
	}
	wantSrc := config.SrcDir(config.OSEnv())
	if rep.Sources.Dir != wantSrc || !rep.Sources.Present {
		t.Errorf("sources = %+v, want dir %q present=true (корень — репозиторий ARES)", rep.Sources, wantSrc)
	}
	// go_sdk расширен: required/suitable/sdk_dir/expected_binary; старые ключи сохранены
	if rep.GoSDK.Required != "1.27" {
		t.Errorf("go_sdk.required = %q, want 1.27 (из go.mod)", rep.GoSDK.Required)
	}
	if rep.GoSDK.Suitable != (rep.GoSDK.Found && sdk.VersionAtLeast(rep.GoSDK.Version, "1.27")) {
		t.Errorf("go_sdk.suitable = %v (found=%v version=%q)", rep.GoSDK.Suitable, rep.GoSDK.Found, rep.GoSDK.Version)
	}
	if rep.GoSDK.InstallDir != sdk.DefaultInstallDir() || rep.GoSDK.SDKDir != sdk.DefaultSDKDir() {
		t.Errorf("go_sdk install_dir/sdk_dir = %q/%q, want %q/%q", rep.GoSDK.InstallDir, rep.GoSDK.SDKDir, sdk.DefaultInstallDir(), sdk.DefaultSDKDir())
	}
	if rep.GoSDK.ExpectedBinary != sdk.BinaryPath(sdk.DefaultInstallDir()) {
		t.Errorf("go_sdk.expected_binary = %q", rep.GoSDK.ExpectedBinary)
	}
	// текстовая версия: строка об исходниках и требование версии Go
	stdout = captureStdout(t, func() { code = Run([]string{"doctor"}) })
	if code != 0 {
		t.Fatalf("doctor exit = %d\n%s", code, stdout)
	}
	if !strings.Contains(stdout, "Sources:") || !strings.Contains(stdout, "Go >= 1.27") {
		t.Errorf("текстовый отчёт без строки об исходниках/требовании Go:\n%s", stdout)
	}
	if !strings.Contains(stdout, "Settings DB:") || !strings.Contains(stdout, config.SettingsDBName) {
		t.Errorf("текстовый отчёт без строки о базе настроек:\n%s", stdout)
	}
}

func TestDoctorWithoutSourcesIsNotCritical(t *testing.T) {
	t.Setenv("ARES_HOME", filepath.Join(t.TempDir(), "ares-home"))
	t.Setenv("ARES_SRC_DIR", "")
	t.Setenv("ARES_LANG", "en")
	t.Setenv("ARES_DATA_DIR", filepath.Join(t.TempDir(), "data"))
	t.Setenv("AI_API_KEY", "")
	t.Chdir(t.TempDir()) // вне репозитория ARES, исходников нет
	var stdout string
	code := 0
	stdout = captureStdout(t, func() { code = Run([]string{"doctor", "--json"}) })
	var rep doctorReport
	if err := json.Unmarshal([]byte(stdout), &rep); err != nil {
		t.Fatalf("doctor JSON невалиден: %v\n%s", err, stdout)
	}
	if rep.Sources.Present {
		t.Errorf("sources должны отсутствовать: %+v", rep.Sources)
	}
	if !strings.Contains(strings.Join(rep.Hints, " "), "ares setup-src") {
		t.Errorf("нет подсказки ares setup-src: %v", rep.Hints)
	}
	for _, issue := range rep.Issues {
		if strings.Contains(issue, "setup-src") || strings.Contains(issue, "Sources") {
			t.Errorf("отсутствие исходников не должно попадать в issues: %v", rep.Issues)
		}
	}
	if rep.GoSDK.Suitable && (code != 0 || rep.Critical || !rep.OK) {
		t.Errorf("отсутствие исходников не должно быть критичным: code=%d critical=%v ok=%v", code, rep.Critical, rep.OK)
	}
}

func TestSetupSrcClonesFixtureRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git недоступен в окружении теста")
	}
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init"}, {"add", "-A"}, {"commit", "-m", "fixture"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=ARES Test", "GIT_AUTHOR_EMAIL=ares@example.invalid",
			"GIT_COMMITTER_NAME=ARES Test", "GIT_COMMITTER_EMAIL=ares@example.invalid",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Skipf("git %v: %v (%s)", args, err, out)
		}
	}
	t.Setenv("ARES_LANG", "en")
	t.Setenv("ARES_HOME", filepath.Join(t.TempDir(), "ares-home"))
	t.Setenv("ARES_SRC_DIR", "")
	t.Setenv("ARES_SRC_URL", repo)
	t.Setenv("ARES_DATA_DIR", filepath.Join(t.TempDir(), "data"))
	t.Chdir(t.TempDir())

	dir := filepath.Join(t.TempDir(), "src")
	var out string
	code := 0
	out = captureStdout(t, func() { code = Run([]string{"setup-src", "--dir", dir}) })
	if code != 0 {
		t.Fatalf("setup-src exit = %d:\n%s", code, out)
	}
	if !strings.Contains(out, "ARES sources cloned") || !strings.Contains(out, dir) {
		t.Errorf("вывод setup-src:\n%s", out)
	}
	if !config.IsRepoDir(dir) {
		t.Errorf("исходники не склонированы в %s", dir)
	}
	// повторный запуск — already present
	code = 0
	out = captureStdout(t, func() { code = Run([]string{"setup-src", "--dir", dir}) })
	if code != 0 || !strings.Contains(out, "already present") {
		t.Errorf("повторный setup-src exit=%d:\n%s", code, out)
	}
	// плохой URL — код 1 и каталог не остаётся
	t.Setenv("ARES_SRC_URL", filepath.Join(t.TempDir(), "no-such-repo"))
	badDir := filepath.Join(t.TempDir(), "src2")
	code = 0
	_ = captureStdout(t, func() { code = Run([]string{"setup-src", "--dir", badDir}) })
	if code != 1 {
		t.Errorf("setup-src с плохим URL: exit = %d, want 1", code)
	}
	if _, err := os.Stat(badDir); err == nil {
		t.Errorf("каталог %s не должен оставаться после ошибки", badDir)
	}
	// неизвестный аргумент — код 1
	code = 0
	_ = captureStdout(t, func() { code = Run([]string{"setup-src", "--what"}) })
	if code != 1 {
		t.Errorf("неизвестный аргумент setup-src: exit = %d, want 1", code)
	}
}

// TestDoctorGoDetectionUsesDetectFor — doctor берёт Go через DetectFor(rootDir) (та же логика, что
// evolve.Check/go_sdk/evolution_setup) и критичен только когда подходящего Go нет:
// подходящий Go (выбранный DetectFor из ~/.ares/go, а не старый из PATH) → OK и exit 0.
func TestDoctorGoDetectionUsesDetectFor(t *testing.T) {
	root := stage2Root(t, "AI_API_KEY=\nARES_LANG=en\n")
	t.Chdir(root)
	t.Setenv("ARES_LANG", "en")
	t.Setenv("ARES_SRC_DIR", "")
	t.Setenv("ARES_DATA_DIR", filepath.Join(t.TempDir(), "data"))

	origGo, origGit := doctorDetectGo, doctorDetectGit
	defer func() { doctorDetectGo, doctorDetectGit = origGo, origGit }()
	doctorDetectGit = func() doctorGitInfo { return doctorGitInfo{Found: true, Path: "git", Version: "git version 2"} }

	// подходящий Go найден (например, в ~/.ares/go) при старом Go в PATH
	var gotRoot string
	doctorDetectGo = func(rootDir string) sdk.Detection {
		gotRoot = rootDir
		return sdk.Detection{
			Found: true, Suitable: true, Source: "standard", Version: "go1.27.5", Required: "1.27",
			Path: filepath.Join(sdk.DefaultSDKDir(), "bin", "go"),
		}
	}
	var stdout string
	code := 0
	stdout = captureStdout(t, func() { code = Run([]string{"doctor", "--json"}) })
	if code != 0 {
		t.Fatalf("doctor с подходящим Go должен вернуть 0, получено %d:\n%s", code, stdout)
	}
	var good doctorReport
	if err := json.Unmarshal([]byte(stdout), &good); err != nil {
		t.Fatalf("doctor JSON невалиден: %v\n%s", err, stdout)
	}
	if gotRoot != root {
		t.Errorf("doctorDetectGo вызван с rootDir=%q, ожидался %q (нужен DetectFor(rootDir))", gotRoot, root)
	}
	if !good.OK || good.Critical || !good.GoSDK.Found || !good.GoSDK.Suitable {
		t.Errorf("ожидался OK с подходящим Go: %+v", good)
	}
	if good.GoSDK.Version != "go1.27.5" || good.GoSDK.Path == "" {
		t.Errorf("doctor должен показывать подходящий Go: %+v", good.GoSDK)
	}

	// есть только неподходящий Go → critical и exit 1
	doctorDetectGo = func(string) sdk.Detection {
		return sdk.Detection{Found: true, Suitable: false, Source: "PATH", Version: "go1.26.9", Required: "1.27", Path: "/usr/local/go/bin/go"}
	}
	stdout = captureStdout(t, func() { code = Run([]string{"doctor", "--json"}) })
	if code != 1 {
		t.Fatalf("doctor с неподходящим Go должен вернуть 1, получено %d:\n%s", code, stdout)
	}
	var bad doctorReport
	if err := json.Unmarshal([]byte(stdout), &bad); err != nil {
		t.Fatalf("doctor JSON: %v", err)
	}
	if !bad.Critical || bad.OK || bad.GoSDK.Suitable || !bad.GoSDK.Found {
		t.Errorf("ожидался критичный отчёт: %+v", bad)
	}
	if !strings.Contains(strings.Join(bad.Issues, " "), "Go >= 1.27") {
		t.Errorf("в issues нет требуемой версии Go: %v", bad.Issues)
	}
	stdout = captureStdout(t, func() { code = Run([]string{"doctor"}) })
	if code != 1 || !strings.Contains(stdout, "go1.26.9") || !strings.Contains(stdout, "Go >= 1.27") {
		t.Errorf("текстовый doctor exit=%d:\n%s", code, stdout)
	}
}

// TestDoctorTextWithoutGoRequirement — когда требование Go неопределено (нет go.mod ни в корне, ни
// в каталоге исходников), текст не должен содержать «Go >= not determined» / «Go >= не определено».
func TestDoctorTextWithoutGoRequirement(t *testing.T) {
	t.Setenv("ARES_HOME", filepath.Join(t.TempDir(), "ares-home"))
	t.Setenv("ARES_SRC_DIR", "")
	t.Setenv("ARES_GO_SDK_DIR", "")
	t.Setenv("ARES_DATA_DIR", filepath.Join(t.TempDir(), "data"))
	t.Setenv("AI_API_KEY", "")
	t.Chdir(t.TempDir()) // вне репозитория ARES и без скачанных исходников

	origGo, origGit := doctorDetectGo, doctorDetectGit
	defer func() { doctorDetectGo, doctorDetectGit = origGo, origGit }()
	doctorDetectGo = func(string) sdk.Detection { return sdk.Detection{} } // Go не найден
	doctorDetectGit = func() doctorGitInfo { return doctorGitInfo{Found: true, Path: "git", Version: "git version 2"} }

	for lang, unwanted := range map[string]string{"en": "not determined", "ru": "не определено"} {
		t.Setenv("ARES_LANG", lang)
		var stdout string
		code := 0
		stdout = captureStdout(t, func() { code = Run([]string{"doctor"}) })
		if code != 1 {
			t.Errorf("doctor (lang=%s) без подходящего Go должен вернуть 1, получено %d:\n%s", lang, code, stdout)
		}
		if strings.Contains(stdout, unwanted) {
			t.Errorf("doctor (%s) не должен содержать %q:\n%s", lang, unwanted, stdout)
		}
		if strings.Contains(stdout, "Go >= ") {
			t.Errorf("doctor (%s) не должен ссылаться на Go >= без требования:\n%s", lang, stdout)
		}
		if !strings.Contains(stdout, "ares setup-go") {
			t.Errorf("doctor (%s) должен подсказывать ares setup-go:\n%s", lang, stdout)
		}
	}
}
