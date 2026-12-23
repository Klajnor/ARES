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
	"path/filepath"
	"runtime"
	"strings"
	"testing"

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
	for _, want := range []string{"ares [tui]", "ares web", "ares doctor", "ares setup-go", "go_sdk", "ares run", "ares roles"} {
		if !strings.Contains(text, want) {
			t.Errorf("help (en) не содержит %q", want)
		}
	}
	t.Setenv("ARES_LANG", "ru")
	ru := helpText()
	for _, want := range []string{"ares web", "ares doctor", "ares setup-go", "АРЭС"} {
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
	if !rep.GoSDK.Found || rep.GoSDK.Path == "" || !rep.Git.Found || !rep.Roles.OK || rep.Roles.Primary != "orchestrator" {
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
	doctorDetectGo = func() sdk.Detection { return sdk.Detection{} }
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

	version := "go1.99.0"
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

func TestWebAndTUIEmptyDotEnvNonInteractive(t *testing.T) {
	root := stage2Root(t, "") // .env отсутствует
	t.Chdir(root)
	t.Setenv("ARES_LANG", "en")
	// ARES_HOME изолирует каталог настроек от реального ~/.ares (иначе тест зависит от машины).
	t.Setenv("ARES_HOME", filepath.Join(t.TempDir(), "ares-home"))
	t.Setenv("ARES_DATA_DIR", filepath.Join(t.TempDir(), "data"))
	var out string
	code := 0
	out = captureStdout(t, func() { code = Run([]string{"web", "--port", "0"}) })
	if code == 0 {
		t.Errorf("web с пустым .env в не-терминале должен вернуть ошибку:\n%s", out)
	}
	code = 0
	out = captureStdout(t, func() { code = Run([]string{"tui"}) })
	if code == 0 {
		t.Errorf("tui с пустым .env в не-терминале должен вернуть ошибку:\n%s", out)
	}
}
