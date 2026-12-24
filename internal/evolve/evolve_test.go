package evolve

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/sdk"
)

// fixtureRepo создаёт локальный git-репозиторий с go.mod (module ares) для клонирования.
func fixtureRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git недоступен в окружении теста")
	}
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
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
	run("init")
	run("add", "-A")
	run("commit", "-m", "fixture")
	return repo
}

func writeGoMod(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCheckSourcesPresentInRepoRoot(t *testing.T) {
	home := filepath.Join(t.TempDir(), "ares-home")
	t.Setenv("ARES_HOME", home)
	t.Setenv("ARES_SRC_DIR", "")
	t.Setenv("ARES_GO_SDK_DIR", "")
	root := t.TempDir()
	writeGoMod(t, root, "module ares\n\ngo 1.27\n")

	st := Check(context.Background(), root)
	if !st.Sources.Present {
		t.Errorf("Sources.Present = false: АРЭС уже работает из репозитория ARES (%+v)", st.Sources)
	}
	if st.Sources.Dir != filepath.Join(home, "src") {
		t.Errorf("Sources.Dir = %q, want %q", st.Sources.Dir, filepath.Join(home, "src"))
	}
	if st.SDK.Required != "1.27" {
		t.Errorf("SDK.Required = %q, want 1.27", st.SDK.Required)
	}
	for _, m := range st.Missing {
		if m == MissingSources {
			t.Errorf("sources не должны попадать в Missing: %v", st.Missing)
		}
	}
	if got := strings.Join(st.Missing, ","); st.Ready != (got == "") {
		t.Errorf("Ready = %v не согласован с Missing = %v", st.Ready, st.Missing)
	}
}

func TestCheckMissingSDKForImpossibleRequirement(t *testing.T) {
	home := filepath.Join(t.TempDir(), "ares-home")
	t.Setenv("ARES_HOME", home)
	t.Setenv("ARES_SRC_DIR", "")
	t.Setenv("ARES_GO_SDK_DIR", "")
	root := t.TempDir()
	// требуем заведомо несуществующую версию Go — найденный SDK не подходит
	writeGoMod(t, root, "module ares\n\ngo 1.99\n")

	st := Check(context.Background(), root)
	if st.Ready {
		t.Errorf("Ready должен быть false при недостижимом требовании: %+v", st)
	}
	if st.SDK.Suitable {
		t.Errorf("SDK.Suitable должен быть false: %+v", st.SDK)
	}
	if len(st.Missing) != 1 || st.Missing[0] != MissingSDK {
		t.Errorf("Missing = %v, want [sdk]", st.Missing)
	}
	if st.SDK.SDKDir != filepath.Join(home, "go") {
		t.Errorf("SDK.SDKDir = %q, want %q", st.SDK.SDKDir, filepath.Join(home, "go"))
	}
	if st.SDK.InstallDir != home {
		t.Errorf("SDK.InstallDir = %q, want %q", st.SDK.InstallDir, home)
	}
}

func TestCheckSourcesFromSrcDirOutsideRepo(t *testing.T) {
	home := filepath.Join(t.TempDir(), "ares-home")
	t.Setenv("ARES_HOME", home)
	t.Setenv("ARES_SRC_DIR", "")
	t.Setenv("ARES_GO_SDK_DIR", "")
	writeGoMod(t, filepath.Join(home, "src"), "module ares\n\ngo 1.27\n")
	root := t.TempDir() // вне репозитория ARES

	st := Check(context.Background(), root)
	if !st.Sources.Present {
		t.Errorf("Sources.Present = false, want true (в ~/.ares/src есть исходники ARES): %+v", st.Sources)
	}
	for _, m := range st.Missing {
		if m == MissingSources {
			t.Errorf("sources не должны попадать в Missing: %v", st.Missing)
		}
	}
	// без go.mod в rootDir требование берётся из go.mod каталога исходников (~/.ares/src)
	if st.SDK.Required != "1.27" {
		t.Errorf("SDK.Required = %q, want 1.27 (из go.mod каталога исходников)", st.SDK.Required)
	}
	if st.SDK.Suitable != (st.SDK.Found && sdk.VersionAtLeast(st.SDK.Version, "1.27")) {
		t.Errorf("SDK.Suitable = %v не согласован с требованием 1.27: %+v", st.SDK.Suitable, st.SDK)
	}
}

func TestCheckNothingAvailable(t *testing.T) {
	home := filepath.Join(t.TempDir(), "ares-home")
	t.Setenv("ARES_HOME", home)
	t.Setenv("ARES_SRC_DIR", "")
	t.Setenv("ARES_GO_SDK_DIR", "")
	st := Check(context.Background(), t.TempDir())
	if st.Sources.Present {
		t.Errorf("Sources.Present = true без исходников: %+v", st.Sources)
	}
	found := false
	for _, m := range st.Missing {
		if m == MissingSources {
			found = true
		}
	}
	if !found {
		t.Errorf("Missing = %v, want sources", st.Missing)
	}
	if st.Ready {
		t.Error("Ready должен быть false")
	}
}

func TestPromptLineReadyAndNotReady(t *testing.T) {
	ready := Status{
		Ready:   true,
		Missing: []string{},
		Sources: SourcesStatus{Dir: `C:\Users\u\.ares\src`, Present: true},
		SDK: sdk.SDKStatus{
			Found: true, Suitable: true, Path: `C:\Users\u\.ares\go\bin\go.exe`, Version: "go1.27.5",
			Required: "1.27", InstallDir: `C:\Users\u\.ares`, SDKDir: `C:\Users\u\.ares\go`,
			ExpectedBinary: `C:\Users\u\.ares\go\bin\go.exe`,
		},
	}
	ru := ready.PromptLine("ru")
	for _, want := range []string{"Пересборка", "исходники", "Go SDK", "go1.27.5", "требуется Go >= 1.27", "SDK ставится в", `C:\Users\u\.ares\go`} {
		if !strings.Contains(ru, want) {
			t.Errorf("RU готовая строка не содержит %q:\n%s", want, ru)
		}
	}
	if strings.Contains(ru, "эволюцией проверь готовность") || strings.Contains(ru, "разрешение скачать") {
		t.Errorf("RU готовая строка не должна содержать инструкцию про согласие:\n%s", ru)
	}
	if strings.Count(ru, "\n") != 0 {
		t.Errorf("готовая строка должна быть одной строкой:\n%s", ru)
	}
	en := ready.PromptLine("en")
	for _, want := range []string{"Rebuild (evolution)", "sources", "Go SDK", "go1.27.5", "Go >= 1.27 required", "installed into"} {
		if !strings.Contains(en, want) {
			t.Errorf("EN готовая строка не содержит %q:\n%s", want, en)
		}
	}

	notReady := Status{
		Ready:   false,
		Missing: []string{MissingSources, MissingSDK},
		Sources: SourcesStatus{Dir: "/home/u/.ares/src", Present: false},
		SDK:     sdk.SDKStatus{Found: false, Suitable: false, Required: "1.27", SDKDir: "/home/u/.ares/go"},
	}
	ru2 := notReady.PromptLine("ru")
	for _, want := range []string{"не найдены", "Go SDK не найден", "evolution_setup", "разрешение скачать", "ares setup-src", "ares setup-go", "Без согласия ничего не скачивай"} {
		if !strings.Contains(ru2, want) {
			t.Errorf("RU строка «не готово» не содержит %q:\n%s", want, ru2)
		}
	}
	en2 := notReady.PromptLine("en")
	for _, want := range []string{"missing", "Go SDK not found", "evolution_setup", "permission to download", "ares setup-src", "ares setup-go", "Never download anything without consent"} {
		if !strings.Contains(en2, want) {
			t.Errorf("EN строка «not ready» не содержит %q:\n%s", want, en2)
		}
	}
}

func TestInstallSourcesAndCheck(t *testing.T) {
	repo := fixtureRepo(t)
	home := filepath.Join(t.TempDir(), "ares-home")
	t.Setenv("ARES_HOME", home)
	t.Setenv("ARES_SRC_DIR", "")
	t.Setenv("ARES_GO_SDK_DIR", "")
	t.Setenv("ARES_SRC_URL", repo)
	root := t.TempDir() // АРЭС запущен вне репозитория

	res, err := Install(context.Background(), root, ComponentSources)
	if err != nil {
		t.Fatalf("Install(sources): %v", err)
	}
	if res.Component != ComponentSources || res.Status != "installed" {
		t.Errorf("InstallResult = %+v", res)
	}
	if res.Sources == nil || res.Sources.Dir != filepath.Join(home, "src") {
		t.Errorf("Sources = %+v, want dir %q", res.Sources, filepath.Join(home, "src"))
	}
	if res.Note == "" {
		t.Error("Note о перезапуске после скачивания исходников должен быть заполнен")
	}
	if res.SDK != nil {
		t.Errorf("component sources не должен трогать SDK: %+v", res.SDK)
	}
	st := Check(context.Background(), root)
	if !st.Sources.Present || !st.Sources.IsRepo {
		t.Errorf("после Install источники должны быть на месте: %+v", st.Sources)
	}
	// повторная установка — already_present
	res2, err := Install(context.Background(), root, ComponentSources)
	if err != nil {
		t.Fatalf("повторный Install(sources): %v", err)
	}
	if res2.Status != "already_present" {
		t.Errorf("повторный Install status = %q, want already_present", res2.Status)
	}
	if res2.Note != "" {
		t.Errorf("Note не должен заполняться, когда ничего не скачивалось: %q", res2.Note)
	}
}

func TestInstallUnknownComponent(t *testing.T) {
	t.Setenv("ARES_HOME", filepath.Join(t.TempDir(), "ares-home"))
	t.Setenv("ARES_SRC_DIR", "")
	t.Setenv("ARES_GO_SDK_DIR", "")
	if _, err := Install(context.Background(), t.TempDir(), "bogus"); err == nil {
		t.Error("неизвестный компонент должен быть ошибкой")
	}
}

// TestCheckOutsideRepoUsesSourcesRequirement — вне репозитория (rootDir без go.mod), но с уже
// скачанными исходниками в ~/.ares/src, требование Go берётся из go.mod исходников:
// недостижимое требование → SDK не считается подходящим, Ready=false.
func TestCheckOutsideRepoUsesSourcesRequirement(t *testing.T) {
	home := filepath.Join(t.TempDir(), "ares-home")
	t.Setenv("ARES_HOME", home)
	t.Setenv("ARES_SRC_DIR", "")
	t.Setenv("ARES_GO_SDK_DIR", "")
	writeGoMod(t, filepath.Join(home, "src"), "module ares\n\ngo 1.99\n")
	root := t.TempDir() // вне репозитория АРЭС

	st := Check(context.Background(), root)
	if st.SDK.Required != "1.99" {
		t.Errorf("SDK.Required = %q, want 1.99 (из go.mod каталога исходников)", st.SDK.Required)
	}
	if st.SDK.Suitable {
		t.Errorf("при требовании 1.99 SDK не может быть suitable: %+v", st.SDK)
	}
	if st.Ready || len(st.Missing) != 1 || st.Missing[0] != MissingSDK {
		t.Errorf("Missing = %v, Ready = %v, want [sdk] и false", st.Missing, st.Ready)
	}
}
