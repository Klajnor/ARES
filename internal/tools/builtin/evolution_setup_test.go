package builtin

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"ares/internal/tools"
)

// evolutionFixtureRepo — локальный git-репозиторий с go.mod (module ares) для клонирования.
func evolutionFixtureRepo(t *testing.T) string {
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

func TestEvolutionSetupToolStatusJSON(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	home := filepath.Join(t.TempDir(), "ares-home")
	t.Setenv("ARES_HOME", home)
	t.Setenv("ARES_SRC_DIR", "")
	t.Setenv("ARES_GO_SDK_DIR", "")
	t.Setenv("ARES_SRC_URL", "https://example.invalid/ares.git")
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tool := EvolutionSetupTool()
	if tool.Name != "evolution_setup" {
		t.Fatalf("Name = %q", tool.Name)
	}
	if !strings.Contains(tool.Description, "consent") {
		t.Error("описание тула должно требовать явного согласия пользователя на install")
	}
	ctx := context.Background()
	tctx := tools.ToolContext{RootDir: root, Role: "orchestrator"}
	out, err := tool.Execute(ctx, map[string]any{"action": "status"}, tctx)
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	var status struct {
		Ready   bool     `json:"ready"`
		Missing []string `json:"missing"`
		Sources struct {
			Dir      string `json:"dir"`
			Present  bool   `json:"present"`
			IsRepo   bool   `json:"is_repo"`
			URL      string `json:"url"`
			URLKnown bool   `json:"url_known"`
		} `json:"sources"`
		SDK struct {
			Found          bool   `json:"found"`
			Suitable       bool   `json:"suitable"`
			Path           string `json:"path"`
			Version        string `json:"version"`
			Source         string `json:"source"`
			Required       string `json:"required"`
			InstallDir     string `json:"install_dir"`
			SDKDir         string `json:"sdk_dir"`
			ExpectedBinary string `json:"expected_binary"`
		} `json:"sdk"`
	}
	if err := json.Unmarshal([]byte(out), &status); err != nil {
		t.Fatalf("status не JSON: %v\n%s", err, out)
	}
	if !status.Sources.Present {
		t.Errorf("sources.present = false для корня-репозитория ARES: %s", out)
	}
	if status.Sources.Dir != filepath.Join(home, "src") {
		t.Errorf("sources.dir = %q, want %q", status.Sources.Dir, filepath.Join(home, "src"))
	}
	if !status.Sources.URLKnown || status.Sources.URL != "https://example.invalid/ares.git" {
		t.Errorf("sources.url/url_known = %q/%v", status.Sources.URL, status.Sources.URLKnown)
	}
	if status.SDK.Required != "1.27" {
		t.Errorf("sdk.required = %q, want 1.27", status.SDK.Required)
	}
	if status.SDK.InstallDir != home || status.SDK.SDKDir != filepath.Join(home, "go") {
		t.Errorf("sdk.install_dir/sdk_dir = %q/%q, want %q/%q", status.SDK.InstallDir, status.SDK.SDKDir, home, filepath.Join(home, "go"))
	}
	if status.SDK.ExpectedBinary != filepath.Join(home, "go", "bin", map[bool]string{true: "go.exe", false: "go"}[runtime.GOOS == "windows"]) {
		t.Errorf("sdk.expected_binary = %q", status.SDK.ExpectedBinary)
	}
	if status.Missing == nil {
		t.Error("missing должен быть массивом (не nil)")
	}

	// reviewer/plan/explore могут status, но не install
	for _, role := range []string{"reviewer", "plan", "explore"} {
		ro := tctx
		ro.Role = role
		if _, err := tool.Execute(ctx, map[string]any{"action": "status"}, ro); err != nil {
			t.Errorf("%s status: %v", role, err)
		}
		if _, err := tool.Execute(ctx, map[string]any{"action": "install"}, ro); err == nil || !strings.Contains(err.Error(), role) {
			t.Errorf("%s install должен быть запрещён: %v", role, err)
		}
	}
	// неизвестное/пустое действие — ошибка
	if _, err := tool.Execute(ctx, map[string]any{"action": "explode"}, tctx); err == nil {
		t.Error("неизвестное действие должно быть ошибкой")
	}
	if _, err := tool.Execute(ctx, map[string]any{}, tctx); err == nil {
		t.Error("пустое действие должно быть ошибкой")
	}
}

func TestEvolutionSetupToolInstallSources(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	repo := evolutionFixtureRepo(t)
	home := filepath.Join(t.TempDir(), "ares-home")
	t.Setenv("ARES_HOME", home)
	t.Setenv("ARES_SRC_DIR", "")
	t.Setenv("ARES_GO_SDK_DIR", "")
	t.Setenv("ARES_SRC_URL", repo)
	root := t.TempDir() // вне репозитория ARES: исходников нет
	tool := EvolutionSetupTool()
	tctx := tools.ToolContext{RootDir: root, Role: "orchestrator"}
	out, err := tool.Execute(context.Background(), map[string]any{"action": "install", "component": "sources"}, tctx)
	if err != nil {
		t.Fatalf("install sources: %v", err)
	}
	var res struct {
		Component string `json:"component"`
		Status    string `json:"status"`
		Sources   *struct {
			Status string `json:"status"`
			Dir    string `json:"dir"`
		} `json:"sources"`
		Note string `json:"note"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("install ответ не JSON: %v\n%s", err, out)
	}
	if res.Component != "sources" || res.Status != "installed" || res.Sources == nil || res.Sources.Dir != filepath.Join(home, "src") {
		t.Errorf("install результат = %+v (%s)", res, out)
	}
	if res.Note == "" {
		t.Error("note о перезапуске должен быть заполнен")
	}
	// после установки status показывает исходники на месте
	out, err = tool.Execute(context.Background(), map[string]any{"action": "status"}, tctx)
	if err != nil {
		t.Fatalf("status после install: %v", err)
	}
	var st struct {
		Sources struct {
			Present bool `json:"present"`
			IsRepo  bool `json:"is_repo"`
		} `json:"sources"`
	}
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		t.Fatalf("status не JSON: %v", err)
	}
	if !st.Sources.Present || !st.Sources.IsRepo {
		t.Errorf("sources после install = %+v (%s)", st.Sources, out)
	}
}
